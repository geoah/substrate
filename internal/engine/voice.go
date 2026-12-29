package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	defaultGeminiLiveAudioModel = live.DefaultGeminiModel
	defaultSonioxOmnioModel     = live.DefaultSonioxOmnioModel
	defaultSonioxOmnioVoice     = live.DefaultSonioxOmnioVoice
	defaultOpenAILiveModel      = live.DefaultOpenAILiveModel
	defaultOpenAILiveVoice      = live.DefaultOpenAILiveVoice
	defaultLiveInputSampleRate  = 16000
	defaultLiveOutputSampleRate = 24000
	voiceEventChannelBuffer     = 128
	voiceHistoryReplayRunes     = 32000
	voiceFallbackCentsPerMinute = 5.0
	sonioxCentsPerMinute        = 4.0
	// OpenAI bills a Live session by the second, the same rate for every
	// gpt-live model with audio alone.
	openAILiveCentsPerMinute = 5.0
)

// liveWireActive is whether this build speaks wire.
func liveWireActive(wire string) bool {
	switch wire {
	case substrate.VoiceWireGeminiLive, substrate.VoiceWireSonioxOmnio, substrate.VoiceWireOpenAILive:
		return true
	}
	return false
}

// liveVoicesForWire are the voices a wire is known to take, default first.
func liveVoicesForWire(wire string) []string {
	if wire == substrate.VoiceWireOpenAILive {
		return slices.Clone(live.OpenAILiveVoices)
	}
	return nil
}

func defaultModelForWire(wire string) string {
	switch wire {
	case substrate.VoiceWireSonioxOmnio:
		return defaultSonioxOmnioModel
	case substrate.VoiceWireOpenAILive:
		return defaultOpenAILiveModel
	}
	return defaultGeminiLiveAudioModel
}

type resolvedVoiceConfig struct {
	provider      *providerConfig
	providerID    string
	wire          string
	baseURL       string
	model         string
	voice         string
	mode          string
	source        string
	ready         bool
	problem       string
	idleTimeout   time.Duration
	maxSession    time.Duration
	proactive     bool
	storeAudio    bool
	maxLiveCapSec int
}

func inferLiveWire(provID, explicitLiveWire, textWire string) string {
	if wire := strings.TrimSpace(explicitLiveWire); wire != "" {
		return wire
	}
	switch provID {
	case "gemini":
		return substrate.VoiceWireGeminiLive
	case "soniox":
		return substrate.VoiceWireSonioxOmnio
	case "openai":
		return substrate.VoiceWireOpenAILive
	default:
		return strings.TrimSpace(textWire)
	}
}

func defaultVoiceForWire(wire string) string {
	switch wire {
	case substrate.VoiceWireSonioxOmnio:
		return defaultSonioxOmnioVoice
	case substrate.VoiceWireOpenAILive:
		return defaultOpenAILiveVoice
	}
	return vocabulary.DefaultAgentVoiceName
}

func (ds *dataset) resolveVoiceConfig(ctx context.Context, ag *vocabulary.Agent) (resolvedVoiceConfig, error) {
	return ds.resolveVoiceConfigWithOverrides(ctx, ag, "", "", "")
}

func (ds *dataset) resolveVoiceConfigWithOverrides(ctx context.Context, ag *vocabulary.Agent, reqProvider, reqModel, reqVoice string) (resolvedVoiceConfig, error) {
	if ag == nil || ag.Voice == nil {
		return resolvedVoiceConfig{}, fmt.Errorf("%w: agent has no voice declaration", substrate.ErrValidation)
	}
	v := ag.Voice
	provID := cmp.Or(strings.TrimSpace(v.Provider), "gemini")
	model := strings.TrimSpace(v.Model)
	voiceName := cmp.Or(strings.TrimSpace(v.Voice), vocabulary.DefaultAgentVoiceName)
	mode := cmp.Or(strings.TrimSpace(v.Mode), vocabulary.AgentVoiceModeDualBrain)
	idleSec := cmp.Or(v.IdleTimeoutSeconds, vocabulary.DefaultAgentVoiceIdleTimeout)
	maxSec := cmp.Or(v.MaxSessionSeconds, vocabulary.DefaultAgentVoiceMaxSessionSec)

	ov, err := ds.loadAgentVoiceOverride(ctx, ag.Identity())
	if err != nil {
		return resolvedVoiceConfig{}, err
	}
	if ovProv := strings.TrimSpace(ov.provider); ovProv != "" {
		if ovProv != provID {
			model = ""
			voiceName = ""
		}
		provID = ovProv
	}
	if ovModel := strings.TrimSpace(ov.model); ovModel != "" {
		model = ovModel
	}
	if ovVoice := strings.TrimSpace(ov.voice); ovVoice != "" {
		voiceName = ovVoice
	}
	if ovMode := strings.TrimSpace(ov.mode); ovMode != "" {
		mode = ovMode
	}

	if rp := strings.TrimSpace(reqProvider); rp != "" {
		if rp != provID {
			model = ""
			voiceName = ""
		}
		provID = rp
	}
	if rm := strings.TrimSpace(reqModel); rm != "" {
		model = rm
	}
	if rv := strings.TrimSpace(reqVoice); rv != "" {
		voiceName = rv
	}

	out := resolvedVoiceConfig{
		providerID:  provID,
		model:       model,
		voice:       voiceName,
		mode:        mode,
		idleTimeout: time.Duration(idleSec) * time.Second,
		maxSession:  time.Duration(maxSec) * time.Second,
		proactive:   v.Proactive,
		storeAudio:  v.StoreAudio,
	}

	pc, err := ds.resolveProvider(ctx, provID)
	if err != nil {
		out.problem = err.Error()
		return out, err
	}
	out.provider = pc
	out.baseURL = pc.liveBaseURL
	out.maxLiveCapSec = pc.maxLiveSeconds
	if pc.maxLiveSeconds > 0 && time.Duration(pc.maxLiveSeconds)*time.Second < out.maxSession {
		out.maxSession = time.Duration(pc.maxLiveSeconds) * time.Second
	}
	if pc.operator != nil {
		out.source = "operator"
		if out.model == "" {
			for _, m := range pc.operator.Models {
				if m.Live {
					out.model = m.Model
					break
				}
			}
		}
	} else {
		out.source = "owner"
	}

	wire := inferLiveWire(provID, pc.liveWire, string(pc.wire))
	out.wire = wire
	switch wire {
	case substrate.VoiceWireGeminiLive:
		switch out.model {
		case "":
			out.model = defaultGeminiLiveAudioModel
		case "gemini-2.5-flash-native-audio-preview":
			out.model = "gemini-2.5-flash-native-audio-latest"
		}
		if out.voice == "" {
			out.voice = vocabulary.DefaultAgentVoiceName
		}
	case substrate.VoiceWireSonioxOmnio:
		if out.model == "" {
			out.model = defaultSonioxOmnioModel
		}
		if out.voice == "" || (strings.TrimSpace(ov.voice) == "" && strings.TrimSpace(reqVoice) == "" && out.voice == vocabulary.DefaultAgentVoiceName) {
			out.voice = defaultSonioxOmnioVoice
		}
	case substrate.VoiceWireOpenAILive:
		if out.model == "" {
			out.model = defaultOpenAILiveModel
		}
		// A voice the declaration left to Gemini's default is no OpenAI voice.
		if out.voice == "" || (strings.TrimSpace(ov.voice) == "" && strings.TrimSpace(reqVoice) == "" && out.voice == vocabulary.DefaultAgentVoiceName) {
			out.voice = defaultOpenAILiveVoice
		}
		out.voice = strings.ToLower(out.voice)
	}

	switch {
	case !liveWireActive(wire):
		out.problem = fmt.Sprintf("live wire %q is not active in this build (geminilive, sonioxomnio and openailive supported)", wire)
	case pc.operator != nil:
		m, allowed := pc.operator.Model(out.model)
		// The seeded agent upgrades at boot. An operator who only offers
		// the former Moss model can keep using it until they add Gemini 4.
		if (!allowed || !m.Live) && ag.Identity() == vocabulary.PackageAssistant+"/moss" && wire == substrate.VoiceWireGeminiLive && out.model == defaultGeminiLiveAudioModel {
			if prior, ok := pc.operator.Model("gemini-2.5-flash-native-audio-latest"); ok && prior.Live {
				out.model = prior.Model
				out.ready = true
				break
			}
		}
		if !allowed || !m.Live {
			out.problem = fmt.Sprintf("operator provider %q does not offer live model %q", provID, out.model)
		} else {
			out.ready = true
		}
	case pc.cfg.APIKey == "":
		out.problem = fmt.Sprintf("llm/provider row %q has no apiKey and no operator default", provID)
	default:
		out.ready = true
	}
	return out, nil
}

// VoiceCapabilities lists every voice-enabled agent and live-capable provider
// in this repository and whether each resolves cleanly.
func (ds *dataset) VoiceCapabilities(ctx context.Context) (substrate.VoiceCapabilities, error) {
	agents := ds.registry().Agents()
	slices.SortFunc(agents, func(a, b *vocabulary.Agent) int {
		return strings.Compare(a.Identity(), b.Identity())
	})
	var out []substrate.VoiceAgentCapability
	for _, ag := range agents {
		if ag.Voice == nil || ag.HiddenFromChat {
			continue
		}
		cfg, _ := ds.resolveVoiceConfig(ctx, ag)
		out = append(out, substrate.VoiceAgentCapability{
			Agent:              ag.Identity(),
			Name:               ag.Name,
			Provider:           cfg.providerID,
			Wire:               cfg.wire,
			Model:              cfg.model,
			Voice:              cfg.voice,
			Mode:               cfg.mode,
			Source:             cfg.source,
			Ready:              cfg.ready,
			Problem:            cfg.problem,
			IdleTimeoutSeconds: int(cfg.idleTimeout.Seconds()),
			MaxSessionSeconds:  int(cfg.maxSession.Seconds()),
			Proactive:          cfg.proactive,
			StoreAudio:         cfg.storeAudio,
		})
	}
	providers, err := ds.voiceProviderCapabilities(ctx)
	if err != nil {
		return substrate.VoiceCapabilities{}, err
	}
	return substrate.VoiceCapabilities{Agents: out, Providers: providers}, nil
}

func (ds *dataset) voiceProviderCapabilities(ctx context.Context) ([]substrate.VoiceProviderCapability, error) {
	rows, err := ds.db.QueryContext(ctx,
		`SELECT `+recordCols+` FROM records WHERE kind = $1 AND deleted_at IS NULL ORDER BY id`,
		typeProvider)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: read llm/provider rows: %w", err)
	}
	var provRows []*erow
	for rows.Next() {
		row, rerr := scanRecord(rows)
		if rerr != nil {
			_ = rows.Close()
			return nil, rerr
		}
		provRows = append(provRows, row)
	}
	if rerr := rows.Err(); rerr != nil {
		_ = rows.Close()
		return nil, rerr
	}
	_ = rows.Close()

	modelRows, err := queryModelRecords(ctx, ds.db, "", typeModel)
	if err != nil {
		return nil, err
	}
	liveModelsByProv := map[string][]string{}
	for _, m := range modelRows {
		if m.live && m.model != "" {
			liveModelsByProv[m.provider] = append(liveModelsByProv[m.provider], m.model)
		}
	}

	var out []substrate.VoiceProviderCapability
	for _, row := range provRows {
		pc, rerr := ds.resolveProvider(ctx, row.ID)
		liveWireProp, _ := row.Props["liveWire"].(string)
		textWireProp, _ := row.Props["wire"].(string)
		wire := inferLiveWire(row.ID, liveWireProp, textWireProp)
		if pc != nil {
			wire = inferLiveWire(row.ID, pc.liveWire, string(pc.wire))
		}
		if !liveWireActive(wire) {
			continue
		}

		defaultModel := defaultModelForWire(wire)
		defaultVoice := defaultVoiceForWire(wire)

		capItem := substrate.VoiceProviderCapability{
			ID:           row.ID,
			Label:        vendorName(propString(row, "label"), row.ID),
			Wire:         wire,
			DefaultModel: defaultModel,
			DefaultVoice: defaultVoice,
			Voices:       liveVoicesForWire(wire),
			Source:       "owner",
		}

		if pc != nil && pc.operator != nil {
			capItem.Source = "operator"
			for _, m := range pc.operator.Models {
				if m.Live {
					capItem.Models = append(capItem.Models, m.Model)
				}
			}
			if len(capItem.Models) > 0 {
				capItem.Ready = true
				if !slices.Contains(capItem.Models, capItem.DefaultModel) {
					capItem.DefaultModel = capItem.Models[0]
				}
			} else {
				capItem.Problem = fmt.Sprintf("operator provider %q offers no live voice models", row.ID)
			}
		} else {
			capItem.Models = append([]string(nil), liveModelsByProv[row.ID]...)
			if len(capItem.Models) == 0 && defaultModel != "" {
				capItem.Models = []string{defaultModel}
			} else if len(capItem.Models) > 0 && !slices.Contains(capItem.Models, capItem.DefaultModel) {
				capItem.DefaultModel = capItem.Models[0]
			}
			if rerr != nil {
				capItem.Problem = rerr.Error()
			} else if pc != nil && pc.cfg.APIKey == "" {
				capItem.Problem = fmt.Sprintf("llm/provider row %q has no apiKey and no operator default", row.ID)
			} else if pc != nil {
				capItem.Ready = true
			}
		}
		out = append(out, capItem)
	}
	return out, nil
}

// OpenVoiceSession validates agent, credentials, spend/voice budgets, resolves
// or creates the shared chat thread, dials the upstream realtime model, and
// returns a bidirectional VoiceSession handle.
func (ds *dataset) OpenVoiceSession(ctx context.Context, actor substrate.Actor, agentName string, req substrate.VoiceSessionRequest) (substrate.VoiceSession, error) {
	ag, err := ds.registry().ResolveAgent(agentName)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", callableRefusal(agentName), err)
	}
	if ag.HiddenFromChat {
		return nil, fmt.Errorf("%w: agent %s is hidden from chat", substrate.ErrValidation, ag.Identity())
	}
	if ag.Voice == nil {
		return nil, fmt.Errorf("%w: agent %s does not declare voice configuration", substrate.ErrValidation, ag.Identity())
	}

	callerActor, onBehalfOf := ds.resolveVoiceActors(ctx, actor)
	isAdmin := false
	if substrate.IsPerson(callerActor) {
		roles, rerr := ds.rolesIn(ctx, ds.db, callerActor)
		if rerr != nil {
			return nil, rerr
		}
		isAdmin = roles.Admin()
	}

	loc, tzName, err := ds.resolveVoiceLocation(ctx, req.Timezone)
	if err != nil {
		return nil, err
	}

	vcfg, err := ds.resolveVoiceConfigWithOverrides(ctx, ag, req.Provider, req.Model, req.Voice)
	if err != nil {
		return nil, err
	}
	if !vcfg.ready {
		return nil, fmt.Errorf("%w: %s", substrate.ErrValidation, vcfg.problem)
	}

	// The voice provider can use a different key from the agent's text
	// provider. Check the person's caps here and reserve the resolved
	// voice session below. A later text call has its own allowance check.
	ds.spend.expireCap()
	hold, err := ds.personSpendHold(ctx, ag)
	if err != nil {
		return nil, err
	}
	if err := hold.refusal(); err != nil {
		return nil, err
	}
	if err := ds.checkAgentVoiceMinutesLimit(ctx, ag); err != nil {
		return nil, err
	}

	var opRes *operatorReservation
	var maxCeilingCents float64
	if vcfg.provider.operator != nil {
		maxCeilingCents = estimateVoiceCeilingCents(vcfg.wire, vcfg.provider.pricing[vcfg.model], vcfg.maxSession)
		opRes, err = ds.reserveUsage(ctx, substrate.SlotVoice, operatorUsage{
			cents: maxCeilingCents, tokens: int64(math.Ceil(2 * voiceTokensPerMinute * voiceMinutes(vcfg.maxSession))),
		})
		if err != nil {
			return nil, err
		}
	}
	settleReservation := func(cents float64) {
		if opRes != nil {
			ds.settleOperator(ctx, opRes, cents)
			opRes = nil
		}
	}

	writeCtx := substrate.WithoutScopes(ctx)
	if onBehalfOf != "" {
		writeCtx = substrate.WithOnBehalfOf(writeCtx, onBehalfOf)
	}

	threadID, resumed, err := ds.resolveOrCreateVoiceThread(writeCtx, callerActor, ag, vcfg, req, loc)
	if err != nil {
		settleReservation(0)
		return nil, err
	}

	prompt, err := ds.buildVoiceSystemPrompt(writeCtx, ag, threadID, loc, vcfg)
	if err != nil {
		settleReservation(0)
		return nil, err
	}

	maxReads := 50
	var readKinds []string
	if ag.Reads != nil {
		readKinds = ag.Reads.Kinds
		if ag.Reads.Rows > 0 {
			maxReads = ag.Reads.Rows
		}
	}
	readScope, err := ds.heldScope(writeCtx, queryScope{
		kinds:        readKinds,
		rows:         maxReads,
		requireKinds: true,
	})
	if err != nil {
		settleReservation(0)
		return nil, err
	}

	clientTools := map[string]substrate.VoiceClientTool{}
	var decls []live.ToolDecl
	decls = append(decls, defaultVoiceToolDecls(readScope.allowsAny(), vcfg.mode)...)
	for _, ct := range req.ClientTools {
		name := strings.TrimSpace(ct.Name)
		if name == "" {
			continue
		}
		if name == "query" || name == "neighborhood" || name == "ask_moss" || name == "list_pending_approvals" || name == "end_session" {
			continue
		}
		clientTools[name] = ct
		decls = append(decls, live.ToolDecl{
			Name:        name,
			Description: ct.Description,
			Parameters:  ct.Parameters,
			NonBlocking: true,
		})
	}

	inCodec := substrate.FrameKindPCM16
	if strings.EqualFold(strings.TrimSpace(req.Codec), "adpcm") {
		inCodec = substrate.FrameKindADPCM
	}

	sessionID, err := newID()
	if err != nil {
		settleReservation(0)
		return nil, err
	}

	sessionCtx, cancelSession := context.WithCancel(writeCtx)

	dialer := ds.svc.testLiveDialer
	if dialer == nil {
		dialer = live.Dial
	}

	liveCfg := live.Config{
		Wire:              live.Wire(vcfg.wire),
		BaseURL:           vcfg.baseURL,
		APIKey:            vcfg.provider.cfg.APIKey,
		Model:             vcfg.model,
		Voice:             vcfg.voice,
		SystemPrompt:      prompt,
		Tools:             decls,
		InputSampleRate:   defaultLiveInputSampleRate,
		OutputSampleRate:  defaultLiveOutputSampleRate,
		Timezone:          tzName,
		MaxDuration:       vcfg.maxSession,
		ClientReferenceID: sessionID,
		Headers:           maps.Clone(vcfg.provider.cfg.Headers),
	}

	// A fresh connection without a resumption handle needs the thread as it
	// stands now, including turns committed since this session first opened.
	upstream, err := live.NewReconnectable(sessionCtx, liveCfg, func(ctx context.Context, cfg live.Config) (live.Session, error) {
		if cfg.ResumeHandle == "" {
			history, err := ds.loadVoiceHistory(ctx, threadID)
			if err != nil {
				return nil, err
			}
			cfg.History = history
		}
		return dialer(ctx, cfg)
	})
	if err != nil {
		cancelSession()
		settleReservation(0)
		return nil, fmt.Errorf("connect live voice session: %w", err)
	}

	vs := &voiceSession{
		ds:              ds,
		ag:              ag,
		vcfg:            vcfg,
		callerActor:     callerActor,
		onBehalfOf:      onBehalfOf,
		isAdmin:         isAdmin,
		agentActor:      substrate.Actor(ag.Actor()),
		threadID:        threadID,
		sessionID:       sessionID,
		timezone:        tzName,
		location:        loc,
		inCodec:         inCodec,
		readScope:       readScope,
		clientTools:     clientTools,
		clientCalls:     map[string]chan map[string]any{},
		toolCancels:     map[string]context.CancelFunc{},
		upstream:        upstream,
		gate:            newVoiceApprovalGate(ds.svc.now),
		notified:        map[string]bool{},
		adpcmDec:        &live.ADPCMDecoder{},
		events:          make(chan substrate.VoiceServerFrame, voiceEventChannelBuffer),
		sessionCtx:      sessionCtx,
		cancelSession:   cancelSession,
		startedAt:       ds.svc.now(),
		lastActivityAt:  ds.svc.now(),
		opRes:           opRes,
		maxCeilingCents: maxCeilingCents,
		ready: substrate.VoiceSessionReady{
			Proactive:       vcfg.proactive,
			ProactiveSpeech: vcfg.proactive && req.ProactiveSpeech,
			SessionID:       sessionID,
			ThreadID:        threadID,
			Agent:           ag.Identity(),
			Provider:        vcfg.providerID,
			Wire:            vcfg.wire,
			Model:           vcfg.model,
			Voice:           vcfg.voice,
			Codec:           codecName(inCodec),
			SampleRateIn:    defaultLiveInputSampleRate,
			SampleRateOut:   defaultLiveOutputSampleRate,
			Resumed:         resumed,
		},
	}
	vs.epoch.Store(1)
	vs.proactiveSpeech.Store(vs.ready.ProactiveSpeech)

	vs.wg.Add(3)
	go vs.pumpUpstream()
	go vs.watchThreadAndHub()
	go vs.enforceTimeouts()

	return vs, nil
}

type voiceSession struct {
	ds          *dataset
	ag          *vocabulary.Agent
	vcfg        resolvedVoiceConfig
	callerActor substrate.Actor
	onBehalfOf  substrate.Actor
	isAdmin     bool
	agentActor  substrate.Actor
	threadID    string
	sessionID   string
	timezone    string
	location    *time.Location
	inCodec     byte
	readScope   queryScope
	clientTools map[string]substrate.VoiceClientTool
	ready       substrate.VoiceSessionReady

	clientCallsMu sync.Mutex
	clientCalls   map[string]chan map[string]any
	toolCancels   map[string]context.CancelFunc

	upstream live.Session
	gate     *voiceApprovalGate

	notifiedMu sync.Mutex
	notified   map[string]bool

	adpcmMu  sync.Mutex
	adpcmDec *live.ADPCMDecoder

	events chan substrate.VoiceServerFrame

	sessionCtx      context.Context
	cancelSession   context.CancelFunc
	wg              sync.WaitGroup
	closeOnce       sync.Once
	closed          atomic.Bool
	ending          atomic.Bool
	proactiveSpeech atomic.Bool
	// named is set once this session has tried to name its thread.
	named atomic.Bool
	epoch atomic.Uint32

	turnBoundaryMu sync.Mutex
	turnStateMu    sync.Mutex
	userTarget     pendingVoiceItem
	userTranscript strings.Builder
	// userOver says that the open words began during the reply in flight, so
	// they follow it. held are the turns that ended before that reply did.
	userOver bool
	held     []voiceTurn
	// asked says that the reply in flight already has its question. A wire that
	// transcribes late can still bring one that has not.
	asked bool
	// lastWrite closes when every turn written so far is stored.
	lastWrite        <-chan struct{}
	modelTranscript  strings.Builder
	modelAudioBytes  int
	modelAudioBuf    []byte
	modelInterrupted bool
	lastTurnEpoch    uint32
	pendingCostUSD   float64
	totalCostUSD     float64
	totalTokens      int64
	startedAt        time.Time
	lastActivityAt   time.Time
	// playsUntil is when the audio sent so far has been heard: a provider
	// sends an answer faster than it is spoken, and only some clients report
	// what they play.
	playsUntil time.Time

	opRes           *operatorReservation
	maxCeilingCents float64
}

// voiceTurn is something the person said or typed that is complete.
type voiceTurn struct {
	text, modality string
	target         pendingVoiceItem
}

func (vs *voiceSession) Ready() substrate.VoiceSessionReady {
	return vs.ready
}

func (vs *voiceSession) Events() <-chan substrate.VoiceServerFrame {
	return vs.events
}

func (vs *voiceSession) SendAudio(codec byte, payload []byte) error {
	if vs.closed.Load() || vs.ending.Load() {
		return substrate.ErrVoiceSessionClosed
	}
	vs.touchActivity()
	var pcm []byte
	switch codec {
	case substrate.FrameKindPCM16:
		pcm = payload
	case substrate.FrameKindADPCM:
		vs.adpcmMu.Lock()
		pcm = vs.adpcmDec.Decode(payload)
		vs.adpcmMu.Unlock()
	default:
		return fmt.Errorf("%w: unsupported audio codec 0x%02x", substrate.ErrValidation, codec)
	}
	if len(pcm) == 0 {
		return nil
	}
	return vs.upstream.SendAudio(vs.sessionCtx, pcm)
}

func (vs *voiceSession) SendControl(msg map[string]any) error {
	if vs.closed.Load() || vs.ending.Load() {
		return substrate.ErrVoiceSessionClosed
	}
	vs.touchActivity()
	typ, _ := msg["type"].(string)
	switch typ {
	case "ping":
		vs.emitClientJSON(map[string]any{"type": "pong", "at": time.Now().UTC()})
		return nil
	case "session.preferences":
		enabled, ok := msg["proactiveSpeech"].(bool)
		if !ok {
			return fmt.Errorf("%w: session.preferences requires a boolean proactiveSpeech", substrate.ErrValidation)
		}
		enabled = enabled && vs.vcfg.proactive
		vs.proactiveSpeech.Store(enabled)
		vs.emitClientJSON(map[string]any{"type": "session.preferences", "proactiveSpeech": enabled})
		return nil
	case "barge_in":
		vs.handleBargeIn(voiceAnyInt(msg["playedMs"]), voiceAnyInt(msg["epoch"]), true)
		return nil
	case "playback.position":
		if ctrl, ok := vs.upstream.(live.OutputController); ok {
			playing, _ := msg["playing"].(bool)
			_ = ctrl.ReportPlaybackPosition(vs.sessionCtx, voiceAnyInt(msg["playedMs"]), playing)
		}
		return nil
	case "audio.end":
		return vs.upstream.SendAudioEnd(vs.sessionCtx)
	case "text":
		text, _ := msg["text"].(string)
		turnComplete := true
		if tc, ok := msg["turnComplete"].(bool); ok {
			turnComplete = tc
		}
		if strings.TrimSpace(text) != "" {
			vs.typedTurn(strings.TrimSpace(text))
		}
		return vs.upstream.SendText(vs.sessionCtx, text, turnComplete)
	case "tool.result":
		callID, _ := msg["callId"].(string)
		if callID == "" {
			return fmt.Errorf("%w: tool.result requires callId", substrate.ErrValidation)
		}
		out, _ := msg["output"].(map[string]any)
		if out == nil {
			out = map[string]any{}
			if errStr, _ := msg["error"].(string); errStr != "" {
				out["error"] = errStr
			} else if res, ok := msg["result"]; ok {
				out["result"] = res
			}
		}
		vs.clientCallsMu.Lock()
		ch := vs.clientCalls[callID]
		vs.clientCallsMu.Unlock()
		if ch != nil {
			select {
			case ch <- out:
			default:
			}
		}
		return nil
	case "approval.decide":
		id, _ := msg["id"].(string)
		kind, _ := msg["kind"].(string)
		decision, _ := msg["decision"].(string)
		if id == "" {
			return fmt.Errorf("%w: approval.decide requires id", substrate.ErrValidation)
		}
		approve := strings.EqualFold(decision, "approve") || strings.EqualFold(decision, "approved") || strings.EqualFold(decision, "yes")
		deny := strings.EqualFold(decision, "deny") || strings.EqualFold(decision, "denied") || strings.EqualFold(decision, "no") || strings.EqualFold(decision, "dismiss")
		if !approve && !deny {
			return fmt.Errorf("%w: approval.decide invalid decision %q", substrate.ErrValidation, decision)
		}
		if kind == "" {
			kind = vocabulary.KindLLMApproval
		}
		// The control socket may have mentioned an item from a different
		// conversation. Only act on requests offered in this thread.
		if !slices.ContainsFunc(vs.gate.list(), func(item pendingVoiceItem) bool {
			return item.id == id && item.kind == kind
		}) {
			return fmt.Errorf("%w: this request is not pending in this conversation", substrate.ErrConflict)
		}
		var state string
		if kind == vocabulary.KindLLMApproval {
			if err := vs.ds.decideApprovalFromVoice(vs.sessionCtx, vs.callerActor, id, approve); err != nil {
				return err
			}
			state = approvalDenied
			if approve {
				state = approvalApproved
			}
		} else if kind == vocabulary.KindLLMInteraction {
			utter := "no"
			if approve {
				utter = "yes"
			}
			var resolved bool
			var err error
			state, resolved, err = vs.ds.resolveInteractionFromVoice(vs.sessionCtx, vs.callerActor, id, utter)
			if err != nil {
				return err
			}
			if !resolved {
				return fmt.Errorf("%w: could not resolve interaction %s", substrate.ErrValidation, id)
			}
		}
		vs.gate.remove(id)
		_ = vs.alreadyNotified("resolved:" + id)
		vs.emitClientJSON(map[string]any{
			"type": "approval.resolved",
			"kind": kind,
			"id":   id,
			"via":  "voice",
			"to":   state,
		})
		return nil
	default:
		return nil
	}
}

func (vs *voiceSession) Close() error {
	vs.closeOnce.Do(func() {
		vs.closed.Store(true)
		vs.cancelSession()
		if vs.upstream != nil {
			_ = vs.upstream.Close()
		}
		vs.wg.Wait()
		vs.finishTurns()
		vs.settleOperatorUsage()
		close(vs.events)
	})
	return nil
}

func (vs *voiceSession) settleOperatorUsage() {
	if vs.opRes == nil {
		return
	}
	vs.turnStateMu.Lock()
	costUSD := vs.totalCostUSD
	tokens := vs.totalTokens
	started := vs.startedAt
	vs.turnStateMu.Unlock()

	cents := costUSD * 100.0
	if cents <= 0 {
		elapsed := vs.ds.svc.now().Sub(started)
		if elapsed > 0 && vs.vcfg.maxSession > 0 {
			ratio := math.Min(1, elapsed.Seconds()/vs.vcfg.maxSession.Seconds())
			cents = math.Max(0.01, vs.maxCeilingCents*ratio)
		}
	}
	// Live usage events need not cover the whole session. Keep the
	// reservation where the reports fall short, even on a free model.
	vs.ds.settleUsage(context.Background(), vs.opRes, operatorUsage{
		cents: cents, tokens: max(tokens, vs.opRes.ceiling.tokens),
	})
	vs.opRes = nil
}

func (vs *voiceSession) pumpUpstream() {
	// Close waits for the pump, so release its slot before closing.
	defer func() { _ = vs.Close() }()
	defer vs.wg.Done()
	upCh := vs.upstream.Events()
	var deadline <-chan time.Time
loop:
	for {
		select {
		case <-vs.sessionCtx.Done():
			return
		case <-deadline:
			break loop
		case ev, ok := <-upCh:
			if !ok {
				break loop
			}
			if ev.Kind == live.EventToolCall {
				if deadline != nil {
					continue
				}
				if slices.ContainsFunc(ev.Calls, func(c live.ToolCall) bool { return c.Name == "end_session" }) {
					// Stop input now. The last audio and transcript may still
					// follow the call. Bound the wait if no turn boundary comes.
					vs.ending.Store(true)
					deadline = time.After(2 * time.Second)
					continue
				}
			}
			vs.handleUpstreamEvent(ev)
			if deadline != nil && ev.Kind == live.EventTurnComplete {
				break loop
			}
		}
	}
	// A client can read the thread as soon as it sees session.ended.
	vs.finishTurns()
	vs.emitClientJSON(map[string]any{"type": "session.ended"})
}

func (vs *voiceSession) handleUpstreamEvent(ev live.Event) {
	// A session priced by time reports its usage while nobody is there.
	if ev.Kind != live.EventUsage {
		vs.touchActivity()
	}
	switch ev.Kind {
	case live.EventInputTranscript:
		if ev.Text == "" && !ev.Final && !ev.Replace {
			return
		}
		vs.turnStateMu.Lock()
		if vs.userTranscript.Len() == 0 {
			vs.userTarget, _ = vs.gate.newestAnnounced()
			vs.userOver = vs.replyingLocked() && (vs.asked || vs.finishesUserTurns())
		}
		if ev.Replace {
			vs.userTranscript.Reset()
		}
		vs.userTranscript.WriteString(ev.Text)
		full := vs.captionLocked()
		vs.turnStateMu.Unlock()
		if ev.Final {
			vs.queueUserTurn(true)
			return
		}
		vs.emitClientJSON(map[string]any{
			"type":  "transcript.user",
			"text":  full,
			"final": false,
		})

	case live.EventOutputTranscript:
		if ev.Text == "" {
			return
		}
		vs.turnStateMu.Lock()
		if vs.modelInterrupted {
			vs.turnStateMu.Unlock()
			return
		}
		if !vs.replyingLocked() {
			vs.gate.replyBegan()
		}
		if ev.Replace {
			vs.modelTranscript.Reset()
		}
		vs.modelTranscript.WriteString(ev.Text)
		// Gemini can stream words before sound. Hold the provisional text
		// until playback starts, then send the complete transcript so far.
		full, started, ep := vs.modelTranscript.String(), vs.modelAudioBytes > 0, vs.epoch.Load()
		vs.turnStateMu.Unlock()
		if started {
			vs.emitAssistantPreview(full, ep)
		}

	case live.EventAudioOut:
		if len(ev.PCM) == 0 {
			return
		}
		vs.turnStateMu.Lock()
		if vs.modelInterrupted {
			vs.turnStateMu.Unlock()
			return
		}
		ep := vs.epoch.Load()
		if !vs.replyingLocked() {
			vs.gate.replyBegan()
		}
		var preview string
		if vs.modelAudioBytes == 0 {
			preview = vs.modelTranscript.String()
		}
		vs.modelAudioBytes += len(ev.PCM)
		if vs.vcfg.storeAudio {
			vs.modelAudioBuf = append(vs.modelAudioBuf, ev.PCM...)
		}
		vs.turnStateMu.Unlock()

		vs.emitFrame(substrate.VoiceServerFrame{
			Binary:  true,
			Codec:   substrate.FrameKindPCM16,
			Epoch:   ep,
			Payload: ev.PCM,
		})
		// A backed-up output channel delays the start of playback. A cut
		// while this frame was waiting has already discarded its audio.
		vs.turnStateMu.Lock()
		if ep == vs.epoch.Load() {
			if now := vs.ds.svc.now(); vs.playsUntil.Before(now) {
				vs.playsUntil = now
			}
			vs.playsUntil = vs.playsUntil.Add(time.Duration(len(ev.PCM)/2) * time.Second / defaultLiveOutputSampleRate)
		}
		vs.turnStateMu.Unlock()
		if preview != "" {
			vs.emitAssistantPreview(preview, ep)
		}

	case live.EventInterrupted:
		vs.turnStateMu.Lock()
		playedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
		if ev.HasPlayedMs {
			playedMs = ev.PlayedMs
		}
		vs.turnStateMu.Unlock()
		vs.handleBargeIn(playedMs, 0, false)

	case live.EventTurnComplete:
		// A client interruption and a provider turn boundary may arrive on
		// separate sockets. Only one can consume the pending assistant audio.
		vs.turnBoundaryMu.Lock()
		defer vs.turnBoundaryMu.Unlock()
		vs.turnStateMu.Lock()
		alreadyInterrupted := vs.modelInterrupted
		vs.modelInterrupted = false
		if !alreadyInterrupted && vs.modelAudioBytes > 0 {
			vs.gate.replyEnded(vs.playsUntil)
		}
		emittedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
		vs.turnStateMu.Unlock()
		// The end of a reply that was cut says nothing about the words that cut
		// it. They may still go on.
		if !alreadyInterrupted {
			vs.flushUserTurnLocked()
			vs.flushAssistantTurnLocked(false, emittedMs)
		}
		vs.emitClientJSON(map[string]any{
			"type":  "turn.complete",
			"epoch": vs.epoch.Load(),
		})

	case live.EventToolCall:
		// The work starts from the thread, so what was asked goes there first.
		vs.turnStateMu.Lock()
		vs.releaseHeldLocked()
		if !vs.finishesUserTurns() {
			// Nothing will say later that these words were complete.
			vs.userOver = false
		}
		vs.turnStateMu.Unlock()
		saved := vs.queueUserTurn(false)
		for _, call := range ev.Calls {
			vs.dispatchLiveToolCall(call, saved)
		}

	case live.EventToolCallCancel:
		if len(ev.CancelIDs) > 0 {
			vs.clientCallsMu.Lock()
			for _, id := range ev.CancelIDs {
				if cancel := vs.toolCancels[id]; cancel != nil {
					cancel()
				}
			}
			vs.clientCallsMu.Unlock()
			vs.emitClientJSON(map[string]any{
				"type":    "tool.cancel",
				"callIds": ev.CancelIDs,
			})
		}

	case live.EventUsage:
		if ev.Usage != nil {
			u := ev.Usage
			cost := liveCostUSD(vs.vcfg.provider.pricing[vs.vcfg.model], u)
			if perMinute, ok := liveCentsPerMinute(vs.vcfg.wire); ok && u.Seconds > 0 {
				cost += float64(u.Seconds) / 60 * perMinute / 100
			}
			tokens := max(u.TotalTokens, u.InputTokens+u.OutputTokens, u.InputAudioTokens+u.OutputAudioTokens, 0)
			vs.turnStateMu.Lock()
			vs.totalTokens += int64(tokens)
			if cost > 0 {
				vs.pendingCostUSD += cost
				vs.totalCostUSD += cost
			}
			vs.turnStateMu.Unlock()
		}

	case live.EventError:
		if ev.Err != nil {
			vs.emitClientJSON(map[string]any{
				"type":    "error",
				"message": ev.Err.Error(),
				"fatal":   ev.Fatal,
			})
			if ev.Fatal {
				vs.cancelSession()
			}
		}
	}
}

func (vs *voiceSession) emitAssistantPreview(text string, epoch uint32) {
	// Keep provisional bubbles in order even when audio overtakes storage.
	vs.turnStateMu.Lock()
	saved := vs.lastWrite
	vs.turnStateMu.Unlock()
	if saved != nil {
		select {
		case <-saved:
		default:
			return
		}
	}
	vs.emitClientJSON(map[string]any{"type": "transcript.assistant", "text": text, "final": false, "epoch": epoch})
}

func (vs *voiceSession) handleBargeIn(playedMs, expectedEpoch int, fromClient bool) {
	cutAt := vs.ds.svc.now()
	vs.turnBoundaryMu.Lock()
	defer vs.turnBoundaryMu.Unlock()
	vs.turnStateMu.Lock()
	curEpoch := vs.epoch.Load()
	// A delayed stop from another input (gesture, microphone or button)
	// must not cut off the next reply. Older clients omit the epoch.
	if (expectedEpoch != 0 && expectedEpoch != int(curEpoch)) || (vs.modelInterrupted && vs.lastTurnEpoch == curEpoch) {
		vs.turnStateMu.Unlock()
		return
	}
	newEpoch := vs.epoch.Add(1)
	// The client can still have audio buffered after turnComplete. In
	// that case there is no more provider output to fence off.
	vs.modelInterrupted = vs.modelAudioBytes > 0 || vs.modelTranscript.Len() > 0
	hasOutput := vs.modelInterrupted
	vs.lastTurnEpoch = newEpoch
	repeat := vs.gate.interrupted(cutAt)
	vs.playsUntil = time.Time{}
	emittedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
	if playedMs < 0 {
		playedMs = 0
	}
	if emittedMs > 0 && playedMs > emittedMs {
		playedMs = emittedMs
	}
	vs.turnStateMu.Unlock()

	if fromClient && vs.upstream != nil {
		if ctrl, ok := vs.upstream.(live.OutputController); ok {
			_ = ctrl.StopAgentOutput(vs.sessionCtx, playedMs)
		}
	}

	vs.emitClientJSON(map[string]any{
		"type":     "turn.interrupted",
		"epoch":    newEpoch,
		"playedMs": playedMs,
	})
	if hasOutput {
		vs.flushUserTurnLocked()
		vs.flushAssistantTurnLocked(true, playedMs)
	}
	// Let the watcher repeat the request only after the provider has been
	// told to stop the previous reply. Never hold up playback on a send.
	if repeat {
		select {
		case vs.gate.repeat <- struct{}{}:
		default:
		}
	}
}

// finishesUserTurns says that the provider marks where each spoken turn ends.
// Its open words are then never a turn, except when the session ends.
func (vs *voiceSession) finishesUserTurns() bool {
	return vs.vcfg.wire == substrate.VoiceWireSonioxOmnio
}

// replyingLocked says that a reply has begun and is not written yet.
func (vs *voiceSession) replyingLocked() bool {
	return vs.modelTranscript.Len() > 0 || vs.modelAudioBytes > 0
}

// captionLocked is what the person has said and no final caption shows yet: the
// spoken turns that wait for the reply, then the open words.
func (vs *voiceSession) captionLocked() string {
	var said []string
	for _, turn := range vs.held {
		if turn.modality == "voice" {
			said = append(said, turn.text)
		}
	}
	if len(said) == 0 {
		return vs.userTranscript.String()
	}
	return strings.TrimSpace(strings.Join(append(said, vs.userTranscript.String()), " "))
}

// takeUserTurnLocked empties the open words. A forced end can fall on a
// fragment such as "yes" before the speaker finishes, so only a completed
// utterance can decide a request.
func (vs *voiceSession) takeUserTurnLocked(final bool) voiceTurn {
	turn := voiceTurn{text: strings.TrimSpace(vs.userTranscript.String()), modality: "voice"}
	if final {
		turn.target = vs.userTarget
	}
	vs.userTranscript.Reset()
	vs.userTarget = pendingVoiceItem{}
	vs.userOver = false
	return turn
}

// queueUserTurn takes the transcript before the next delta. Audio can flow
// while the row commits. Tool calls and turn boundaries wait for that same
// commit, so a handoff always sees the spoken question in the thread. Words
// that began during a reply wait for it, or the thread would show them first.
func (vs *voiceSession) queueUserTurn(final bool) <-chan struct{} {
	vs.turnStateMu.Lock()
	defer vs.turnStateMu.Unlock()
	if !final && (vs.userOver || vs.finishesUserTurns()) {
		return vs.lastWrite
	}
	over := vs.userOver && vs.replyingLocked()
	turn := vs.takeUserTurnLocked(final)
	switch {
	case turn.text == "":
	case over && !turn.target.announced:
		vs.held = append(vs.held, turn)
	default:
		vs.writeUserTurnLocked(turn)
	}
	return vs.lastWrite
}

// typedTurn keeps the spoken words that came before a typed message, then the
// message, which interrupts a reply as speech does.
func (vs *voiceSession) typedTurn(text string) {
	vs.queueUserTurn(false)
	turn := voiceTurn{text: text, modality: "text"}
	vs.turnStateMu.Lock()
	if vs.replyingLocked() {
		vs.held = append(vs.held, turn)
		vs.turnStateMu.Unlock()
		return
	}
	vs.writeUserTurnLocked(turn)
	done := vs.lastWrite
	vs.turnStateMu.Unlock()
	<-done
}

// writeUserTurnLocked stores a turn after every one before it.
func (vs *voiceSession) writeUserTurnLocked(turn voiceTurn) {
	previous, done := vs.nextWriteLocked()
	vs.asked = true
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		vs.saveUserTurn(turn.text, turn.modality, turn.target)
	}()
}

// nextWriteLocked takes the next place in the thread. Its owner waits for
// previous and closes done.
func (vs *voiceSession) nextWriteLocked() (previous <-chan struct{}, done chan struct{}) {
	previous, done = vs.lastWrite, make(chan struct{})
	vs.lastWrite = done
	return previous, done
}

func (vs *voiceSession) releaseHeldLocked() {
	for _, turn := range vs.held {
		vs.writeUserTurnLocked(turn)
	}
	vs.held = nil
}

func (vs *voiceSession) flushUserTurnLocked() {
	if done := vs.queueUserTurn(false); done != nil {
		<-done
	}
}

// finishTurns stores everything at the end of a session, when open words have
// no other end to wait for.
func (vs *voiceSession) finishTurns() {
	vs.turnBoundaryMu.Lock()
	defer vs.turnBoundaryMu.Unlock()
	vs.flushUserTurnLocked()
	vs.flushAssistantTurnLocked(false, 0)
	vs.turnStateMu.Lock()
	if turn := vs.takeUserTurnLocked(false); turn.text != "" {
		vs.writeUserTurnLocked(turn)
	}
	done := vs.lastWrite
	vs.turnStateMu.Unlock()
	if done != nil {
		<-done
	}
}

func (vs *voiceSession) saveUserTurn(text, modality string, target pendingVoiceItem) {
	msgID, err := vs.persistVoiceMessage(vs.callerActor, roleUserName, text, modality, 0, false, nil)
	if err != nil {
		// A handoff must never run against an older unanswered question.
		vs.emitClientJSON(map[string]any{"type": "error", "fatal": true, "message": "Could not save voice transcript: " + err.Error()})
		vs.cancelSession()
		return
	}
	vs.nameThread(text)
	ev := map[string]any{
		"type":  "transcript.user",
		"text":  text,
		"final": true,
	}
	if msgID != "" {
		ev["messageId"] = msgID
	}
	vs.emitClientJSON(ev)

	if !target.announced || vs.sessionCtx.Err() != nil {
		return
	}
	// Deterministic server-side spoken confirmation check.
	if item, state, ok, err := vs.ds.resolveFromUtterance(vs.sessionCtx, vs.callerActor, vs.gate, target, text); err == nil && ok {
		_ = vs.alreadyNotified("resolved:" + item.id)
		vs.emitClientJSON(map[string]any{
			"type": "approval.resolved",
			"kind": item.kind,
			"id":   item.id,
			"via":  "voice",
			"to":   state,
		})
		_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
			"[System update: %s %s has been %s by the owner via voice.]",
			item.kind, item.id, state,
		))
	} else if err != nil {
		vs.emitClientJSON(map[string]any{
			"type":    "error",
			"message": err.Error(),
		})
	}
}

func (vs *voiceSession) flushAssistantTurnLocked(interrupted bool, spokenMs int) {
	vs.turnStateMu.Lock()
	text := strings.TrimSpace(vs.modelTranscript.String())
	emittedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
	audioBuf := vs.modelAudioBuf
	vs.modelTranscript.Reset()
	vs.modelAudioBytes = 0
	vs.modelAudioBuf = nil
	if interrupted && text != "" {
		text = live.SliceTranscriptByRatio(text, spokenMs, emittedMs)
	}
	if !interrupted && spokenMs == 0 {
		spokenMs = emittedMs
	}
	empty := text == "" && len(audioBuf) == 0 && spokenMs == 0
	var previous <-chan struct{}
	if !empty {
		var done chan struct{}
		previous, done = vs.nextWriteLocked()
		defer close(done)
	}
	// What was said during this reply comes right after it.
	vs.userOver, vs.asked = false, false
	vs.releaseHeldLocked()
	vs.turnStateMu.Unlock()

	if empty {
		return
	}
	if previous != nil {
		<-previous
	}
	var rawAudio []byte
	if vs.vcfg.storeAudio {
		rawAudio = audioBuf
	}
	msgID, err := vs.persistVoiceMessage(vs.agentActor, msgRoleAssistant, text, "voice", spokenMs, interrupted, rawAudio)
	if err != nil {
		vs.emitClientJSON(map[string]any{"type": "error", "message": "Could not save voice transcript: " + err.Error()})
	}
	if text == "" && spokenMs > 0 {
		vs.emitClientJSON(map[string]any{"type": "error", "message": "Audio played, but no transcript was available."})
	}
	if text != "" {
		ev := map[string]any{
			"type":        "transcript.assistant",
			"text":        text,
			"final":       true,
			"interrupted": interrupted,
			"spokenMs":    spokenMs,
		}
		if msgID != "" {
			ev["messageId"] = msgID
		}
		vs.emitClientJSON(ev)
	}
}

const roleUserName = "user"

// voiceSubjectPrefix opens the subject a voice thread holds until something
// is said in it.
const voiceSubjectPrefix = "Voice · "

// nameThread gives a voice thread the subject a typed one opens with, the
// first thing said (decision record 0170). It replaces the placeholder alone,
// as the agent, whose mark a later rename moves: a name the owner gave holds.
// A failure leaves the placeholder.
func (vs *voiceSession) nameThread(said string) {
	subject := firstLineSubject(said)
	if subject == "" || !vs.named.CompareAndSwap(false, true) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(vs.sessionCtx), 5*time.Second)
	defer cancel()
	ctx = substrate.WithoutScopes(ctx)
	if vs.onBehalfOf != "" {
		ctx = substrate.WithOnBehalfOf(ctx, vs.onBehalfOf)
	}
	err := vs.ds.runRecordTx(ctx, vs.agentActor, exemptConversation, func(t *txn) error {
		// The order every put takes (claimThread says why).
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		ref := eref{Kind: typeThread, ID: vs.threadID}
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		row, err := t.loadRow(ref, true)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		if held, _ := row.Props[propThreadSubject].(string); !strings.HasPrefix(held, voiceSubjectPrefix) {
			return nil
		}
		marks, err := t.marksOf(ref)
		if err != nil {
			return err
		}
		if m, ok := marks[propThreadSubject]; !ok || m.SetBy != actorID(vs.agentActor) {
			return nil
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: map[string]any{propThreadSubject: subject}})
		return err
	})
	if err != nil {
		vs.ds.svc.log.Warn("substrate: voice thread not named", "thread", vs.threadID, "error", err)
	}
}

func (vs *voiceSession) persistVoiceMessage(writer substrate.Actor, role, content, modality string, spokenMs int, cutBargeIn bool, rawAudio []byte) (string, error) {
	// Client disconnect cancels the socket before Close drains its last turn.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(vs.sessionCtx), 5*time.Second)
	defer cancel()
	var blobRef map[string]any
	if vs.vcfg.storeAudio && len(rawAudio) > 0 {
		if info, err := vs.ds.PutBlob(ctx, writer, substrate.BlobUpload{MediaType: "audio/pcm"}, rawAudio, ""); err == nil && info != nil {
			blobRef = map[string]any{
				"digest":    info.Digest,
				"size":      info.Size,
				"mediaType": info.MediaType,
			}
		}
	}

	vs.turnStateMu.Lock()
	deltaCost := vs.pendingCostUSD
	vs.pendingCostUSD = 0
	vs.turnStateMu.Unlock()

	msgID, err := newID()
	if err != nil {
		return "", err
	}
	threadPath := vocabulary.RecordPath(typeThread, vs.threadID)
	txCtx := substrate.WithoutScopes(ctx)
	if vs.onBehalfOf != "" {
		txCtx = substrate.WithOnBehalfOf(txCtx, vs.onBehalfOf)
	}
	err = vs.ds.runRecordTx(txCtx, writer, exemptConversation, func(t *txn) error {
		turn, err := t.nextThreadTurn(vs.threadID)
		if err != nil {
			return err
		}
		msgProps := map[string]any{
			"role":     role,
			"turn":     turn,
			"thread":   threadPath,
			"modality": modality,
		}
		if role == roleUserName {
			renderTurnContext(vs.ds.svc.now(), vs.location, nil).stamp(msgProps)
		}
		if content != "" {
			msgProps["content"] = content
		}
		if spokenMs > 0 {
			msgProps["spokenMs"] = spokenMs
		}
		if cutBargeIn {
			msgProps["cutBy"] = "bargein"
		}
		if blobRef != nil {
			msgProps["audioBlob"] = blobRef
		}
		if _, err := t.put(substrate.PutInput{Kind: typeMessage, ID: msgID, Properties: msgProps}); err != nil {
			return err
		}

		// Update thread summary/cost/lastMessage without clobbering `status: running`
		// if ask_moss is actively executing on this same thread, and never touching
		// primary `provider`/`model`.
		row, err := t.loadRow(eref{Kind: typeThread, ID: vs.threadID}, true)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		patchProps := map[string]any{}
		if status, _ := row.Props["status"].(string); status != threadRunning {
			patchProps["status"] = threadOK
			patchProps["finishedAt"] = vs.ds.svc.now().UTC().Format(time.RFC3339Nano)
		}
		if role == msgRoleAssistant && content != "" {
			patchProps["lastReply"] = summarizeShort(content, 160)
		}
		if deltaCost > 0 {
			existingCost, _ := anyFloat(row.Props["costUSD"])
			patchProps["costUSD"] = existingCost + deltaCost
		}
		if len(patchProps) > 0 {
			_, err = t.patch(eref{Kind: typeThread, ID: vs.threadID}, substrate.PatchInput{Properties: patchProps})
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return msgID, nil
}

func (ds *dataset) resolveOrCreateVoiceThread(ctx context.Context, actor substrate.Actor, ag *vocabulary.Agent, vcfg resolvedVoiceConfig, req substrate.VoiceSessionRequest, loc *time.Location) (string, bool, error) {
	now := ds.svc.now()
	voiceDate := now.In(loc).Format("2006-01-02")
	agentPath := vocabulary.RecordPath(kindAgent, ag.Identity())

	var threadID string
	var resumed bool

	if req.Environment != "" {
		if req.ThreadID != "" {
			return "", false, fmt.Errorf("%w: a voice session keeps the thread environment", substrate.ErrValidation)
		}
		if _, err := ds.validateSessionChat(ctx, actor, ag, substrate.ChatInput{Environment: req.Environment}); err != nil {
			return "", false, err
		}
		req.NewThread = true
	}
	switch {
	case req.ThreadID != "":
		if err := ds.mayContinue(ctx, actor, req.ThreadID, false); err != nil {
			return "", false, err
		}
		row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: req.ThreadID})
		if err != nil {
			return "", false, err
		}
		if row == nil || row.DeletedAt != nil {
			return "", false, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, req.ThreadID)
		}
		if mode, _ := row.Props["mode"].(string); mode != agentModeChat {
			return "", false, fmt.Errorf("%w: thread %s is mode %q, not chat", substrate.ErrValidation, req.ThreadID, mode)
		}
		if referenceID(row.Props["agent"]) != ag.Identity() {
			return "", false, fmt.Errorf("%w: thread %s belongs to another agent", substrate.ErrValidation, req.ThreadID)
		}
		threadID = req.ThreadID
		resumed = true

	case !req.NewThread:
		var matchHeld func(held storedHolders) (bool, error)
		var personPath string
		switch {
		case substrate.IsPerson(actor):
			personPath = vocabulary.RecordPath(kindActor, actorID(actor))
			matchHeld = func(held storedHolders) (bool, error) {
				hasApp, herr := ds.threadHasAppToken(ctx, held)
				return !hasApp, herr
			}
		case substrate.IsAppActor(actor):
			tokID := substrate.PrincipalFrom(ctx)
			behalf := substrate.OnBehalfOfFrom(ctx)
			if tokID != "" && substrate.IsPerson(behalf) {
				personPath = vocabulary.RecordPath(kindActor, actorID(ds.personActorFor(ctx, behalf)))
				matchHeld = func(held storedHolders) (bool, error) {
					return slices.Contains(held.tokens, tokID), nil
				}
			}
		}
		if matchHeld != nil {
			cands, qerr := ds.loadDailyVoiceThreadCandidates(ctx, agentPath, voiceDate, personPath)
			if qerr != nil {
				return "", false, qerr
			}
			for _, c := range cands {
				var heldVal any
				if len(c.held) == 0 || json.Unmarshal(c.held, &heldVal) != nil {
					continue
				}
				held, ok := storedHoldersOf(heldVal)
				if !ok {
					continue
				}
				matched, merr := matchHeld(held)
				if merr != nil {
					return "", false, merr
				}
				if !matched {
					continue
				}
				if cerr := ds.mayContinue(ctx, actor, c.id, false); cerr == nil {
					threadID = c.id
					resumed = true
					break
				} else if !errors.Is(cerr, substrate.ErrForbidden) {
					return "", false, cerr
				}
			}
		}
	}

	if threadID != "" {
		err := ds.runRecordTx(ctx, substrate.Actor(ag.Actor()), exemptConversation, func(t *txn) error {
			_, err := t.patch(eref{Kind: typeThread, ID: threadID}, substrate.PatchInput{
				Properties: map[string]any{
					"liveProvider": vcfg.providerID,
					"liveModel":    vcfg.model,
					"liveVoice":    vcfg.voice,
				},
			})
			return err
		})
		return threadID, resumed, err
	}

	// New thread: preserve the agent's own primary text provider/model so
	// subsequent typed turns on the same thread run on the text model (e.g.
	// claude-opus-5-5), not the realtime audio model.
	primaryProv, primaryModel, pin := ds.resolvePrimaryProviderModel(ctx, ag, vcfg)
	id, err := newID()
	if err != nil {
		return "", false, err
	}
	newProps := map[string]any{
		"agent":        ag.Identity(),
		"provider":     primaryProv,
		"model":        primaryModel,
		"liveProvider": vcfg.providerID,
		"liveModel":    vcfg.model,
		"liveVoice":    vcfg.voice,
		"mode":         agentModeChat,
		"status":       threadOK,
		"subject":      voiceSubjectPrefix + voiceDate,
		"agentDepth":   0,
		"startedAt":    now.UTC().Format(time.RFC3339Nano),
	}
	if substrate.IsPerson(actor) || (substrate.IsAppActor(actor) && substrate.PrincipalFrom(ctx) != "") {
		newProps["voiceDate"] = voiceDate
	}
	review, err := ds.startingReview(ctx, ag.Identity(), !substrate.IsAppActor(actor) && ds.personalControl(ctx, ds.db, actor))
	if err != nil {
		return "", false, err
	}
	if review != "" {
		newProps["autonomy"] = review
	}
	pinEnvironment(newProps, req.Environment)
	if pin != "" {
		newProps["defaultModelRecord"] = pin
	}
	err = ds.runRecordTx(ctx, substrate.Actor(ag.Actor()), exemptConversation, func(t *txn) error {
		_, err := t.put(substrate.PutInput{
			Kind:       typeThread,
			ID:         id,
			Properties: newProps,
		})
		return err
	})
	if err != nil {
		return "", false, err
	}
	return id, false, nil
}

// resolveVoiceActors preserves the authenticated caller actor (keeping
// app:<host> for app tokens and resolving ActorPerson via IdentityFrom(ctx)
// for members) and separately resolves the authorizing person actor (if any)
// for onBehalfOf.
func (ds *dataset) resolveVoiceActors(ctx context.Context, actor substrate.Actor) (caller, onBehalfOf substrate.Actor) {
	if actor == "" {
		actor = substrate.ActorPerson
	}
	caller = actor
	if substrate.IsPerson(caller) {
		caller = ds.personActorFor(ctx, caller)
		return caller, caller
	}
	if behalf := substrate.OnBehalfOfFrom(ctx); substrate.IsPerson(behalf) {
		onBehalfOf = ds.personActorFor(ctx, behalf)
	} else if substrate.IdentityFrom(ctx) != "" {
		onBehalfOf = ds.personActorFor(ctx, substrate.ActorPerson)
	}
	return caller, onBehalfOf
}

type voiceThreadCand struct {
	id   string
	held []byte
}

func (ds *dataset) loadDailyVoiceThreadCandidates(ctx context.Context, agentPath, voiceDate, personPath string) ([]voiceThreadCand, error) {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT id, props->'heldTo' FROM records
		 WHERE kind = $1 AND deleted_at IS NULL
		   AND props->'agent'->>'ref' = $2
		   AND props->>'mode' = $3
		   AND props->>'voiceDate' = $4
		   AND props->'heldTo'->'onBehalfOf'->>'ref' = $5
		 ORDER BY created_at DESC, id DESC`,
		typeThread, agentPath, agentModeChat, voiceDate, personPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var cands []voiceThreadCand
	for rows.Next() {
		var c voiceThreadCand
		if err := rows.Scan(&c.id, &c.held); err != nil {
			return nil, err
		}
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cands, nil
}

func (ds *dataset) threadHasAppToken(ctx context.Context, held storedHolders) (bool, error) {
	if len(held.tokens) == 0 {
		return false, nil
	}
	rows, err := ds.db.QueryContext(ctx,
		`SELECT id, props FROM records WHERE kind = $1 AND id = ANY($2::text[])`,
		kindToken, held.tokens)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	found := make(map[string]bool, len(held.tokens))
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return false, err
		}
		found[id] = true
		var props struct {
			ClientID    string   `json:"clientId"`
			MintedUnder any      `json:"mintedUnder"`
			Scopes      []string `json:"scopes"`
		}
		if err := json.Unmarshal(raw, &props); err != nil {
			return false, err
		}
		if props.ClientID != "" || props.MintedUnder != nil || len(props.Scopes) > 0 {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, id := range held.tokens {
		if !found[id] {
			return true, nil
		}
	}
	return false, nil
}

func (ds *dataset) resolvePrimaryProviderModel(ctx context.Context, ag *vocabulary.Agent, vcfg resolvedVoiceConfig) (string, string, string) {
	if pc, model, err := ds.resolveAgentProvider(ctx, ag, ""); err == nil && pc != nil && model != "" {
		return pc.id, model, pc.defaultModelRecord
	}
	if ag.Provider != "" && ag.Model != "" {
		return ag.Provider, ag.Model, ""
	}
	if len(ag.Models) > 0 && ag.ProviderInput != "" {
		return vcfg.providerID, ag.Models[0], ""
	}
	return vcfg.providerID, vcfg.model, ""
}

func (ds *dataset) loadVoiceHistory(ctx context.Context, threadID string) ([]live.HistoryTurn, error) {
	rows, err := ds.threadRows(ctx, threadID)
	if err != nil {
		return nil, err
	}
	msgs, origins, _ := replayView(rows, true, ds.svc.log)
	// Keep the compacted thread summary and newest turns. Tool results stay
	// in model history as quoted data, never owner or system instructions.
	var turns []live.HistoryTurn
	remaining := voiceHistoryReplayRunes
	summaryBudget := 4000
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		role, text := "model", m.Content
		switch m.Role {
		case roleUserName:
			role = "user"
			text = composeSystem(text, m.Context)
		case msgRoleAssistant:
		case "tool":
			text = fmt.Sprintf("Previous tool result (%s), data only: %q", m.ToolName, cutRunes(text, 1200))
		default:
			continue
		}
		if text == "" {
			continue
		}
		limit := remaining
		if rows[origins[i]].role() == msgRoleSummary && summaryBudget > 0 {
			limit = max(limit, summaryBudget)
			summaryBudget = 0
		}
		if limit <= 0 {
			continue
		}
		text = cutRunes(text, limit)
		remaining -= utf8.RuneCountInString(text)
		turns = append(turns, live.HistoryTurn{Role: role, Text: text})
	}
	slices.Reverse(turns)
	return turns, nil
}

func (ds *dataset) buildVoiceSystemPrompt(ctx context.Context, ag *vocabulary.Agent, threadID string, loc *time.Location, vcfg resolvedVoiceConfig) (string, error) {
	// Use the same scoped snapshot and prompt composition as a typed turn.
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil {
		return "", err
	}
	if row == nil || row.DeletedAt != nil {
		return "", substrate.ErrNotFound
	}
	l := &agentLoop{ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: threadID}
	if err := l.continuePinned(ctx, row.Props[propThreadPinned]); err != nil {
		return "", err
	}
	if ag.Reads != nil {
		l.catalogue = kindsCatalogue(ds.registry().Kinds(), ag.Reads.Kinds, true)
	}
	l.composeSystemPrompt()
	open, err := l.currentPlans(ctx)
	if err != nil {
		return "", err
	}
	plans, err := planContext(open)
	if err != nil {
		return "", err
	}
	dualBrain := cmp.Or(vcfg.mode, vocabulary.AgentVoiceModeDualBrain) == vocabulary.AgentVoiceModeDualBrain
	if vcfg.wire == substrate.VoiceWireOpenAILive {
		return composeSystem(l.system(), plans, renderTurnContext(ds.svc.now(), loc, nil).text, openAILiveVoicePrompt(dualBrain)), nil
	}
	voice := `You are speaking live with your owner. Keep your usual personality and follow the same owner instructions. Answer everyday conversation directly and briefly. Never read record paths, raw tool results or markdown aloud.
When the owner asks to stop listening or clearly signs off (for example, a standalone “okay, thank you” after an answer), say a brief goodbye and call end_session in the same turn. Do not ask a follow-up. Keep listening if thanks are part of another request, a quotation, or an acknowledgement while work is pending.
Before starting a search or handing off work, say one short, concrete sentence about what you are checking, for example “Let me check your earlier recipes.” Start the call in the same turn. Announce the task once, not each step. Skip preambles for greetings and immediate answers. Keep listening while work runs. Acknowledge a change of subject without repeating the previous request. When the result arrives, give the answer or explain what failed. Never claim success before the result. Approval requires explicit owner confirmation of the specific action.`
	if dualBrain {
		voice += "\nUse query or neighborhood for a single small lookup. Hand off multi-step searches, earlier conversations, uncertain lookups, writes, proposals, external services and longer work to ask_moss immediately. The full Moss agent can use your other tools on this thread. After one inconclusive lookup, delegate instead of chaining searches. Send the complete request once and do not repeat the handoff while it runs."
	}
	return composeSystem(l.system(), plans, renderTurnContext(ds.svc.now(), loc, nil).text, voice), nil
}

// openAILiveVoicePrompt is the live voice guidance for a model that calls no
// functions: it delegates, and the result comes back as context to speak.
func openAILiveVoicePrompt(dualBrain bool) string {
	voice := `You are speaking live with your owner. Keep your usual personality and follow the same owner instructions. Answer everyday conversation directly and briefly. Never read record paths, raw results or markdown aloud.
When the owner signs off, say a brief goodbye. Do not ask a follow-up.
Approval requires explicit owner confirmation of the specific action.`
	if dualBrain {
		voice += "\nYou cannot look anything up or act yourself. Delegate anything that needs the owner's data, earlier conversations, a lookup, a write, a proposal, an outside service or careful thought: the full Moss agent takes it on this same chat thread. Before delegating, say one short, concrete sentence about what you are checking. Delegate once per request and keep listening while it runs. When the result arrives, give the answer or explain what failed. Never claim success before the result."
	} else {
		voice += "\nNo deeper help is available in this session: answer from the conversation, and say plainly when something needs the chat instead."
	}
	return voice
}

func (ds *dataset) resolveVoiceLocation(ctx context.Context, tz string) (*time.Location, string, error) {
	tz = strings.TrimSpace(tz)
	if tz != "" {
		loc, err := loadZone(tz)
		if err != nil {
			return nil, "", fmt.Errorf("%w: timezone %q: %w", substrate.ErrValidation, tz, err)
		}
		return loc, loc.String(), nil
	}
	loc := ds.repositoryZone(ctx)
	return loc, loc.String(), nil
}

func (ds *dataset) checkAgentVoiceMinutesLimit(ctx context.Context, ag *vocabulary.Agent) error {
	agentPath := vocabulary.RecordPath(kindAgent, ag.Identity())
	row, err := ds.agentOverride(ctx, ag.Identity())
	if err != nil || row == nil {
		return err
	}
	limitMin := voiceAnyInt(row.Props["voiceMinutesPerDay"])
	if limitMin <= 0 {
		return nil
	}
	since := ds.svc.now().Add(-24 * time.Hour)
	var spokenMs float64
	if err := ds.db.QueryRowContext(ctx, `
		SELECT coalesce(sum(coalesce((m.props->>'spokenMs')::float8, 0)), 0)::float8
		  FROM records m
		  JOIN records t ON t.kind = $1 AND t.deleted_at IS NULL
		   AND m.props->'thread'->>'ref' = ($1 || '/' || t.id)
		 WHERE m.kind = $2 AND m.deleted_at IS NULL
		   AND m.props->>'modality' = 'voice'
		   AND t.props->'agent'->>'ref' = $3
		   AND m.created_at >= $4`,
		typeThread, typeMessage, agentPath, since).Scan(&spokenMs); err != nil {
		return err
	}
	usedMinutes := spokenMs / 60000.0
	if usedMinutes >= float64(limitMin) {
		return fmt.Errorf("%w: daily voice limit of %d minutes reached for %s (used %.1f min)",
			substrate.ErrGuard, limitMin, ag.Identity(), usedMinutes)
	}
	return nil
}

func (vs *voiceSession) alreadyNotified(key string) bool {
	vs.notifiedMu.Lock()
	defer vs.notifiedMu.Unlock()
	if vs.notified[key] {
		return true
	}
	vs.notified[key] = true
	return false
}

func (vs *voiceSession) hasClientTool(name string) bool {
	_, ok := vs.clientTools[name]
	return ok
}

func (vs *voiceSession) sendUpstreamSystemNote(text string) error {
	if vs.closed.Load() || vs.upstream == nil {
		return nil
	}
	if sender, ok := vs.upstream.(live.SystemEventSender); ok {
		return sender.SendSystemEvent(vs.sessionCtx, text, false)
	}
	return vs.upstream.SendText(vs.sessionCtx, text, true)
}

func (vs *voiceSession) sendUpstreamToolResponse(ctx context.Context, resp live.ToolResponse) error {
	if ctx.Err() != nil || vs.closed.Load() || vs.upstream == nil {
		return nil
	}
	return vs.upstream.SendToolResponse(ctx, resp)
}

func (vs *voiceSession) emitClientJSON(payload map[string]any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	vs.emitFrame(substrate.VoiceServerFrame{Binary: false, JSON: b})
}

func (vs *voiceSession) emitFrame(f substrate.VoiceServerFrame) {
	if vs.closed.Load() {
		return
	}
	defer func() {
		// Defensive guard against racing Close().
		_ = recover()
	}()
	select {
	case vs.events <- f:
	case <-vs.sessionCtx.Done():
	}
}

func (vs *voiceSession) touchActivity() {
	vs.turnStateMu.Lock()
	vs.lastActivityAt = vs.ds.svc.now()
	vs.turnStateMu.Unlock()
}

func (vs *voiceSession) toolsRunning() bool {
	vs.clientCallsMu.Lock()
	defer vs.clientCallsMu.Unlock()
	return len(vs.toolCancels) > 0
}

func (vs *voiceSession) enforceTimeouts() {
	defer vs.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-vs.sessionCtx.Done():
			return
		case now := <-tick.C:
			vs.turnStateMu.Lock()
			started := vs.startedAt
			last := vs.lastActivityAt
			if vs.playsUntil.After(last) {
				last = vs.playsUntil
			}
			vs.turnStateMu.Unlock()
			if vs.vcfg.maxSession > 0 && now.Sub(started) >= vs.vcfg.maxSession {
				vs.emitClientJSON(map[string]any{
					"type":    "error",
					"reason":  "max_session_duration",
					"message": "The call ended because it reached its longest time.",
					"fatal":   true,
				})
				vs.cancelSession()
				return
			}
			// A muted caller sends nothing while the agent works on what they
			// asked for, and a wire may be as quiet. Work bounds itself, and
			// the longest session bounds that.
			if vs.toolsRunning() {
				vs.touchActivity()
				continue
			}
			if vs.vcfg.idleTimeout > 0 && now.Sub(last) >= vs.vcfg.idleTimeout {
				vs.emitClientJSON(map[string]any{
					"type":    "error",
					"reason":  "idle_timeout",
					"message": "The call ended because nothing was said or typed for a while.",
					"fatal":   true,
				})
				vs.cancelSession()
				return
			}
		}
	}
}

func (s queryScope) allowsAny() bool {
	return s.all || len(s.kinds) > 0
}

func defaultVoiceToolDecls(canRead bool, mode string) []live.ToolDecl {
	var decls []live.ToolDecl
	if canRead {
		decls = append(decls,
			live.ToolDecl{
				Name:        "query",
				NonBlocking: true,
				Description: "Fast read-only lookup across permitted Substrate records (get one record, search by text, or filter/list records).",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":   map[string]any{"type": "string", "description": "Full kind reference"},
						"id":     map[string]any{"type": "string", "description": "Record id when reading one record"},
						"q":      map[string]any{"type": "string", "description": "Full-text/semantic search query"},
						"filter": map[string]any{"type": "object", "description": "Optional query filter"},
						"first":  map[string]any{"type": "integer", "description": "Return up to five rows for a quick lookup"},
					},
				},
			},
			live.ToolDecl{
				Name:        "neighborhood",
				NonBlocking: true,
				Description: "Traverse 1-hop or 2-hop graph neighborhood links around a known record.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":  map[string]any{"type": "string"},
						"id":    map[string]any{"type": "string"},
						"depth": map[string]any{"type": "integer"},
					},
					"required": []string{"kind", "id"},
				},
			},
		)
	}
	if cmp.Or(mode, vocabulary.AgentVoiceModeDualBrain) == vocabulary.AgentVoiceModeDualBrain {
		decls = append(decls, live.ToolDecl{
			Name:        "ask_moss",
			Description: "Delegate deeper reasoning, multi-step analysis, writes, edits, proposals, or external integration work asynchronously to Moss's full agent loop on this same thread.",
			NonBlocking: true,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"task":    map[string]any{"type": "string", "description": "Full instructions for Moss to execute"},
					"summary": map[string]any{"type": "string", "description": "Short 3-6 word spoken progress label"},
				},
				"required": []string{"task"},
			},
		})
	}
	decls = append(decls, live.ToolDecl{
		Name:        "end_session",
		NonBlocking: true,
		Description: "End this live voice session after the owner's goodbye or request to stop listening. The thread remains available.",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	}, live.ToolDecl{
		Name:        "list_pending_approvals",
		NonBlocking: true,
		Description: "List pending actions and questions. Some actions require review in chat.",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	})
	return decls
}

func liveCostUSD(p modelPrice, u *live.Usage) float64 {
	if u == nil {
		return 0
	}
	inAudio := u.InputAudioTokens
	inText := max(0, u.InputTokens-inAudio)
	outAudio := u.OutputAudioTokens
	outText := max(0, u.OutputTokens-outAudio)
	return (float64(inText)*p.inPer1M +
		float64(inAudio)*p.inAudioPer1M +
		float64(outText)*p.outPer1M +
		float64(outAudio)*p.outAudioPer1M) / 1e6
}

// Continuous audio in each direction, including wires priced by duration.
const voiceTokensPerMinute = 1500

func voiceMinutes(maxSession time.Duration) float64 {
	if maxSession <= 0 {
		return 30
	}
	return maxSession.Minutes()
}

func estimateVoiceCeilingCents(wire string, p modelPrice, maxSession time.Duration) float64 {
	mins := voiceMinutes(maxSession)
	usd := mins * voiceTokensPerMinute * (p.inAudioPer1M + p.outAudioPer1M) / 1e6
	cents := usd * 100.0
	fallback := mins * voiceFallbackCentsPerMinute
	if perMinute, ok := liveCentsPerMinute(wire); ok {
		fallback = mins * perMinute
	}
	if cents < fallback {
		return fallback
	}
	return cents
}

// liveCentsPerMinute is the rate of a wire priced by duration, not tokens.
func liveCentsPerMinute(wire string) (float64, bool) {
	switch wire {
	case substrate.VoiceWireSonioxOmnio:
		return sonioxCentsPerMinute, true
	case substrate.VoiceWireOpenAILive:
		return openAILiveCentsPerMinute, true
	}
	return 0, false
}

func summarizeShort(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}

func codecName(c byte) string {
	if c == substrate.FrameKindADPCM {
		return "adpcm"
	}
	return "pcm16"
}

func voiceAnyInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		i, _ := x.Int64()
		return int(i)
	default:
		return 0
	}
}
