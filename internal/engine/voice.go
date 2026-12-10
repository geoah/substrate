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

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	defaultGeminiLiveAudioModel = "gemini-2.5-flash-native-audio-latest"
	defaultLiveInputSampleRate  = 16000
	defaultLiveOutputSampleRate = 24000
	voiceEventChannelBuffer     = 128
	voiceHistoryReplayLimit     = 20
	voiceFallbackCentsPerMinute = 5.0
)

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

func (ds *dataset) resolveVoiceConfig(ctx context.Context, ag *vocabulary.Agent) (resolvedVoiceConfig, error) {
	if ag == nil || ag.Voice == nil {
		return resolvedVoiceConfig{}, fmt.Errorf("%w: agent has no voice declaration", substrate.ErrValidation)
	}
	v := ag.Voice
	provID := cmp.Or(strings.TrimSpace(v.Provider), "gemini")
	mode := cmp.Or(strings.TrimSpace(v.Mode), vocabulary.AgentVoiceModeDualBrain)
	voiceName := cmp.Or(strings.TrimSpace(v.Voice), vocabulary.DefaultAgentVoiceName)
	idleSec := cmp.Or(v.IdleTimeoutSeconds, vocabulary.DefaultAgentVoiceIdleTimeout)
	maxSec := cmp.Or(v.MaxSessionSeconds, vocabulary.DefaultAgentVoiceMaxSessionSec)

	out := resolvedVoiceConfig{
		providerID:  provID,
		model:       strings.TrimSpace(v.Model),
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

	wire := strings.TrimSpace(pc.liveWire)
	if wire == "" {
		switch provID {
		case "gemini":
			wire = substrate.VoiceWireGeminiLive
		case "openai":
			wire = substrate.VoiceWireOpenAIRealtime
		default:
			wire = string(pc.wire)
		}
	}
	out.wire = wire
	if (out.model == "" || out.model == "gemini-2.5-flash-native-audio-preview") && wire == substrate.VoiceWireGeminiLive {
		out.model = defaultGeminiLiveAudioModel
	}

	switch {
	case wire != substrate.VoiceWireGeminiLive:
		out.problem = fmt.Sprintf("live wire %q is not active in this build (gemini live supported)", wire)
	case pc.operator == nil && pc.cfg.APIKey == "":
		out.problem = fmt.Sprintf("llm/provider row %q has no apiKey and no operator default", provID)
	default:
		out.ready = true
	}
	return out, nil
}

// VoiceCapabilities lists every voice-enabled agent in this repository and
// whether its live provider resolves cleanly.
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
	return substrate.VoiceCapabilities{Agents: out}, nil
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

	if actor == "" {
		actor = substrate.ActorPerson
	}
	personActor := substrate.OnBehalfOfFrom(ctx)
	if personActor == "" {
		if substrate.IsPerson(actor) || actor == substrate.ActorPerson {
			personActor = ds.personActorFor(ctx, actor)
		} else {
			personActor = actor
		}
	}

	loc, tzName, err := ds.resolveVoiceLocation(ctx, req.Timezone)
	if err != nil {
		return nil, err
	}

	vcfg, err := ds.resolveVoiceConfig(ctx, ag)
	if err != nil {
		return nil, err
	}
	if !vcfg.ready {
		return nil, fmt.Errorf("%w: %s", substrate.ErrValidation, vcfg.problem)
	}
	if reqVoice := strings.TrimSpace(req.Voice); reqVoice != "" {
		vcfg.voice = reqVoice
	}

	if _, err := ds.refuseAtSpendCap(ctx, ag, req.ThreadID); err != nil {
		return nil, err
	}
	if err := ds.checkAgentVoiceMinutesLimit(ctx, ag); err != nil {
		return nil, err
	}

	var opRes *operatorReservation
	var maxCeilingCents float64
	if vcfg.provider.operator != nil {
		maxCeilingCents = estimateVoiceCeilingCents(vcfg.provider.pricing[vcfg.model], vcfg.maxSession)
		opRes, err = ds.reserveOperator(ctx, substrate.SlotVoice, maxCeilingCents)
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
	if personActor != "" && (substrate.IsPerson(personActor) || personActor == substrate.ActorPerson) {
		writeCtx = substrate.WithOnBehalfOf(writeCtx, personActor)
	}

	threadID, resumed, err := ds.resolveOrCreateVoiceThread(writeCtx, actor, ag, vcfg, req, loc)
	if err != nil {
		settleReservation(0)
		return nil, err
	}

	history, maxTurn, err := ds.loadVoiceHistory(writeCtx, threadID)
	if err != nil {
		settleReservation(0)
		return nil, err
	}

	prompt, err := ds.buildVoiceSystemPrompt(ctx, ag, req)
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
		if name == "query" || name == "neighborhood" || name == "ask_moss" || name == "list_pending_approvals" {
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
		Wire:             live.Wire(vcfg.wire),
		BaseURL:          vcfg.baseURL,
		APIKey:           vcfg.provider.cfg.APIKey,
		Model:            vcfg.model,
		Voice:            vcfg.voice,
		SystemPrompt:     prompt,
		Tools:            decls,
		History:          history,
		InputSampleRate:  defaultLiveInputSampleRate,
		OutputSampleRate: defaultLiveOutputSampleRate,
		Headers:          maps.Clone(vcfg.provider.cfg.Headers),
	}

	upstream, err := live.NewReconnectable(sessionCtx, liveCfg, dialer)
	if err != nil {
		cancelSession()
		settleReservation(0)
		return nil, fmt.Errorf("connect live voice session: %w", err)
	}

	vs := &voiceSession{
		ds:              ds,
		ag:              ag,
		vcfg:            vcfg,
		personActor:     personActor,
		agentActor:      substrate.Actor(ag.Actor()),
		threadID:        threadID,
		sessionID:       sessionID,
		timezone:        tzName,
		inCodec:         inCodec,
		readScope:       readScope,
		clientTools:     clientTools,
		clientCalls:     map[string]chan map[string]any{},
		upstream:        upstream,
		gate:            newVoiceApprovalGate(),
		notified:        map[string]bool{},
		adpcmDec:        &live.ADPCMDecoder{},
		events:          make(chan substrate.VoiceServerFrame, voiceEventChannelBuffer),
		sessionCtx:      sessionCtx,
		cancelSession:   cancelSession,
		nextTurn:        maxTurn + 1,
		startedAt:       ds.svc.now(),
		lastActivityAt:  ds.svc.now(),
		opRes:           opRes,
		maxCeilingCents: maxCeilingCents,
		ready: substrate.VoiceSessionReady{
			SessionID:     sessionID,
			ThreadID:      threadID,
			Agent:         ag.Identity(),
			Voice:         vcfg.voice,
			Codec:         codecName(inCodec),
			SampleRateIn:  defaultLiveInputSampleRate,
			SampleRateOut: defaultLiveOutputSampleRate,
			Resumed:       resumed,
		},
	}
	vs.epoch.Store(1)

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
	personActor substrate.Actor
	agentActor  substrate.Actor
	threadID    string
	sessionID   string
	timezone    string
	inCodec     byte
	readScope   queryScope
	clientTools map[string]substrate.VoiceClientTool
	ready       substrate.VoiceSessionReady

	clientCallsMu sync.Mutex
	clientCalls   map[string]chan map[string]any

	upstream live.Session
	gate     *voiceApprovalGate

	notifiedMu sync.Mutex
	notified   map[string]bool

	adpcmMu  sync.Mutex
	adpcmDec *live.ADPCMDecoder

	events chan substrate.VoiceServerFrame

	sessionCtx    context.Context
	cancelSession context.CancelFunc
	wg            sync.WaitGroup
	closeOnce     sync.Once
	closed        atomic.Bool
	epoch         atomic.Uint32

	turnStateMu      sync.Mutex
	userTranscript   strings.Builder
	modelTranscript  strings.Builder
	modelAudioBytes  int
	modelAudioBuf    []byte
	modelInterrupted bool
	lastTurnEpoch    uint32
	pendingCostUSD   float64
	totalCostUSD     float64
	nextTurn         int
	startedAt        time.Time
	lastActivityAt   time.Time

	opRes           *operatorReservation
	maxCeilingCents float64
}

func (vs *voiceSession) Ready() substrate.VoiceSessionReady {
	return vs.ready
}

func (vs *voiceSession) Events() <-chan substrate.VoiceServerFrame {
	return vs.events
}

func (vs *voiceSession) SendAudio(codec byte, payload []byte) error {
	if vs.closed.Load() {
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
	if vs.closed.Load() {
		return substrate.ErrVoiceSessionClosed
	}
	vs.touchActivity()
	typ, _ := msg["type"].(string)
	switch typ {
	case "ping":
		vs.emitClientJSON(map[string]any{"type": "pong", "at": time.Now().UTC()})
		return nil
	case "barge_in":
		playedMs := voiceAnyInt(msg["playedMs"])
		vs.handleBargeIn(playedMs)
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
			vs.turnStateMu.Lock()
			vs.userTranscript.Reset()
			vs.userTranscript.WriteString(text)
			vs.turnStateMu.Unlock()
			vs.flushUserTurnLocked()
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
		var state string
		if kind == vocabulary.KindLLMApproval {
			if err := vs.ds.decideApprovalFromVoice(vs.sessionCtx, vs.personActor, id, approve); err != nil {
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
			state, resolved, err = vs.ds.resolveInteractionFromVoice(vs.sessionCtx, vs.personActor, id, utter)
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
		vs.flushUserTurnLocked()
		vs.flushAssistantTurnLocked(false, 0)
		vs.cancelSession()
		if vs.upstream != nil {
			_ = vs.upstream.Close()
		}
		vs.wg.Wait()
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
	vs.ds.settleOperator(context.Background(), vs.opRes, cents)
	vs.opRes = nil
}

func (vs *voiceSession) pumpUpstream() {
	defer vs.wg.Done()
	upCh := vs.upstream.Events()
	for {
		select {
		case <-vs.sessionCtx.Done():
			return
		case ev, ok := <-upCh:
			if !ok {
				vs.emitClientJSON(map[string]any{"type": "session.ended"})
				return
			}
			vs.handleUpstreamEvent(ev)
		}
	}
}

func (vs *voiceSession) handleUpstreamEvent(ev live.Event) {
	vs.touchActivity()
	switch ev.Kind {
	case live.EventInputTranscript:
		if ev.Text == "" {
			return
		}
		vs.turnStateMu.Lock()
		appendTranscriptChunk(&vs.userTranscript, ev.Text)
		full := vs.userTranscript.String()
		vs.turnStateMu.Unlock()
		vs.emitClientJSON(map[string]any{
			"type":  "transcript.user",
			"text":  full,
			"final": ev.Final,
		})
		if ev.Final {
			vs.flushUserTurnLocked()
		}

	case live.EventOutputTranscript:
		if ev.Text == "" {
			return
		}
		vs.turnStateMu.Lock()
		// Start of a new assistant response clears prior interruption marker.
		vs.modelInterrupted = false
		appendTranscriptChunk(&vs.modelTranscript, ev.Text)
		full := vs.modelTranscript.String()
		vs.turnStateMu.Unlock()
		vs.emitClientJSON(map[string]any{
			"type":  "transcript.assistant",
			"text":  full,
			"final": ev.Final,
			"epoch": vs.epoch.Load(),
		})

	case live.EventAudioOut:
		if len(ev.PCM) == 0 {
			return
		}
		vs.flushUserTurnLocked()
		ep := vs.epoch.Load()
		vs.turnStateMu.Lock()
		vs.modelInterrupted = false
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

	case live.EventInterrupted:
		vs.turnStateMu.Lock()
		emittedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
		vs.turnStateMu.Unlock()
		vs.handleBargeIn(emittedMs)

	case live.EventTurnComplete:
		vs.flushUserTurnLocked()
		vs.turnStateMu.Lock()
		alreadyInterrupted := vs.modelInterrupted
		emittedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
		vs.turnStateMu.Unlock()
		if !alreadyInterrupted {
			vs.flushAssistantTurnLocked(false, emittedMs)
		}
		vs.emitClientJSON(map[string]any{
			"type":  "turn.complete",
			"epoch": vs.epoch.Load(),
		})

	case live.EventToolCall:
		vs.flushUserTurnLocked()
		for _, call := range ev.Calls {
			vs.dispatchLiveToolCall(call)
		}

	case live.EventToolCallCancel:
		if len(ev.CancelIDs) > 0 {
			vs.emitClientJSON(map[string]any{
				"type":    "tool.cancel",
				"callIds": ev.CancelIDs,
			})
		}

	case live.EventUsage:
		if ev.Usage != nil {
			cost := liveCostUSD(vs.vcfg.provider.pricing[vs.vcfg.model], ev.Usage)
			if cost > 0 {
				vs.turnStateMu.Lock()
				vs.pendingCostUSD += cost
				vs.totalCostUSD += cost
				vs.turnStateMu.Unlock()
			}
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

func (vs *voiceSession) handleBargeIn(playedMs int) {
	vs.flushUserTurnLocked()

	vs.turnStateMu.Lock()
	curEpoch := vs.epoch.Load()
	if vs.modelInterrupted && vs.lastTurnEpoch == curEpoch {
		vs.turnStateMu.Unlock()
		return
	}
	newEpoch := vs.epoch.Add(1)
	vs.modelInterrupted = true
	vs.lastTurnEpoch = newEpoch
	emittedMs := live.PCM16DurationMs(vs.modelAudioBytes, defaultLiveOutputSampleRate)
	if playedMs < 0 {
		playedMs = 0
	}
	if emittedMs > 0 && playedMs > emittedMs {
		playedMs = emittedMs
	}
	vs.turnStateMu.Unlock()

	vs.emitClientJSON(map[string]any{
		"type":     "turn.interrupted",
		"epoch":    newEpoch,
		"playedMs": playedMs,
	})
	vs.flushAssistantTurnLocked(true, playedMs)
}

func (vs *voiceSession) flushUserTurnLocked() {
	vs.turnStateMu.Lock()
	text := strings.TrimSpace(vs.userTranscript.String())
	vs.userTranscript.Reset()
	vs.turnStateMu.Unlock()

	if text == "" {
		return
	}
	msgID, _ := vs.persistVoiceMessage(vs.personActor, roleUserName, text, 0, false, nil)
	ev := map[string]any{
		"type":  "transcript.user",
		"text":  text,
		"final": true,
	}
	if msgID != "" {
		ev["messageId"] = msgID
	}
	vs.emitClientJSON(ev)

	// Deterministic server-side spoken confirmation check.
	if item, state, ok, err := vs.ds.resolveFromUtterance(vs.sessionCtx, vs.personActor, vs.gate, text); err == nil && ok {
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
	vs.turnStateMu.Unlock()

	if text == "" && !interrupted {
		return
	}
	if interrupted && text != "" {
		text = live.SliceTranscriptByRatio(text, spokenMs, emittedMs)
	}
	if !interrupted && spokenMs == 0 {
		spokenMs = emittedMs
	}
	if text == "" && len(audioBuf) == 0 {
		return
	}
	var rawAudio []byte
	if vs.vcfg.storeAudio {
		rawAudio = audioBuf
	}
	msgID, _ := vs.persistVoiceMessage(vs.agentActor, msgRoleAssistant, text, spokenMs, interrupted, rawAudio)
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

func (vs *voiceSession) persistVoiceMessage(writer substrate.Actor, role, content string, spokenMs int, cutBargeIn bool, rawAudio []byte) (string, error) {
	var blobRef map[string]any
	if vs.vcfg.storeAudio && len(rawAudio) > 0 {
		if info, err := vs.ds.PutBlob(vs.sessionCtx, writer, substrate.BlobUpload{MediaType: "audio/pcm"}, rawAudio, ""); err == nil && info != nil {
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
	txCtx := substrate.WithoutScopes(vs.sessionCtx)
	if vs.personActor != "" {
		txCtx = substrate.WithOnBehalfOf(txCtx, vs.personActor)
	}
	err = vs.ds.runRecordTx(txCtx, writer, exemptConversation, func(t *txn) error {
		var turn int
		if err := t.tx.QueryRowContext(t.ctx, `
			SELECT coalesce(max((props->>'turn')::int), -1) + 1
			  FROM records
			 WHERE kind = $1 AND deleted_at IS NULL AND props->'thread'->>'ref' = $2`,
			typeMessage, threadPath).Scan(&turn); err != nil {
			return err
		}
		vs.turnStateMu.Lock()
		if turn < vs.nextTurn {
			turn = vs.nextTurn
		}
		vs.nextTurn = turn + 1
		vs.turnStateMu.Unlock()

		msgProps := map[string]any{
			"role":     role,
			"turn":     turn,
			"thread":   threadPath,
			"modality": "voice",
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
		var foundID string
		err := ds.db.QueryRowContext(ctx, `
			SELECT id FROM records
			 WHERE kind = $1 AND deleted_at IS NULL
			   AND props->'agent'->>'ref' = $2
			   AND props->>'mode' = $3
			   AND props->>'voiceDate' = $4
			 ORDER BY created_at DESC, id DESC LIMIT 1`,
			typeThread, agentPath, agentModeChat, voiceDate).Scan(&foundID)
		if err == nil && foundID != "" {
			if merr := ds.mayContinue(ctx, actor, foundID, false); merr == nil {
				threadID = foundID
				resumed = true
			} else if !errors.Is(merr, substrate.ErrForbidden) {
				return "", false, merr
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
	primaryProv, primaryModel := ds.resolvePrimaryProviderModel(ctx, ag, vcfg)
	id, err := newID()
	if err != nil {
		return "", false, err
	}
	err = ds.runRecordTx(ctx, substrate.Actor(ag.Actor()), exemptConversation, func(t *txn) error {
		_, err := t.put(substrate.PutInput{
			Kind: typeThread,
			ID:   id,
			Properties: map[string]any{
				"agent":        ag.Identity(),
				"provider":     primaryProv,
				"model":        primaryModel,
				"liveProvider": vcfg.providerID,
				"liveModel":    vcfg.model,
				"liveVoice":    vcfg.voice,
				"voiceDate":    voiceDate,
				"mode":         agentModeChat,
				"status":       threadOK,
				"subject":      "Voice · " + voiceDate,
				"agentDepth":   0,
				"startedAt":    now.UTC().Format(time.RFC3339Nano),
			},
		})
		return err
	})
	if err != nil {
		return "", false, err
	}
	return id, false, nil
}

func (ds *dataset) resolvePrimaryProviderModel(ctx context.Context, ag *vocabulary.Agent, vcfg resolvedVoiceConfig) (string, string) {
	if pc, model, err := ds.resolveAgentProvider(ctx, ag, ""); err == nil && pc != nil && model != "" {
		return pc.id, model
	}
	if ag.Provider != "" && ag.Model != "" {
		return ag.Provider, ag.Model
	}
	if len(ag.Models) > 0 && ag.ProviderInput != "" {
		return vcfg.providerID, ag.Models[0]
	}
	return vcfg.providerID, vcfg.model
}

func (ds *dataset) loadVoiceHistory(ctx context.Context, threadID string) ([]live.HistoryTurn, int, error) {
	rows, err := ds.threadRows(ctx, threadID)
	if err != nil {
		return nil, 0, err
	}
	msgs, _, maxTurn := replayView(rows, false, ds.svc.log)
	var turns []live.HistoryTurn
	for _, m := range msgs {
		if m.Content == "" {
			continue
		}
		switch m.Role {
		case roleUserName:
			turns = append(turns, live.HistoryTurn{Role: "user", Text: m.Content})
		case msgRoleAssistant:
			turns = append(turns, live.HistoryTurn{Role: "model", Text: m.Content})
		}
	}
	if len(turns) > voiceHistoryReplayLimit {
		turns = turns[len(turns)-voiceHistoryReplayLimit:]
	}
	return turns, maxTurn, nil
}

func (ds *dataset) buildVoiceSystemPrompt(ctx context.Context, ag *vocabulary.Agent, req substrate.VoiceSessionRequest) (string, error) {
	var b strings.Builder
	if ag.Prompt != "" {
		b.WriteString(strings.TrimSpace(ag.Prompt))
		b.WriteString("\n\n")
	}
	if inst, err := ds.takeInstructions(ctx, ag); err == nil && strings.TrimSpace(inst) != "" {
		b.WriteString(strings.TrimSpace(inst))
		b.WriteString("\n\n")
	}
	if pinned, _, _ := ds.takePinned(ctx, ag); strings.TrimSpace(pinned) != "" {
		b.WriteString(strings.TrimSpace(pinned))
		b.WriteString("\n\n")
	}
	b.WriteString("You are in a live voice conversation with your owner.\n")
	b.WriteString("- Keep spoken replies crisp, warm, natural, and brief unless the owner asks for detail.\n")
	b.WriteString("- Never read raw JSON, UUIDs, record paths, or markdown links aloud unless specifically requested.\n")
	if cmp.Or(ag.Voice.Mode, vocabulary.AgentVoiceModeDualBrain) == vocabulary.AgentVoiceModeDualBrain {
		b.WriteString("- For fast lookups, use `query` or `neighborhood`. For multi-step reasoning, writing/editing records, calling external providers, or deeper analysis, invoke `ask_moss` (non-blocking) and continue chatting naturally while it runs.\n")
	}
	b.WriteString("- Approvals and consent actions require the owner's explicit spoken confirmation after you summarize the requested action clearly. Never assume approval silently.\n")
	if req.DeviceID != "" {
		b.WriteString(fmt.Sprintf("- Connected device id: %s.\n", req.DeviceID))
	}
	return strings.TrimSpace(b.String()), nil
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
	var raw []byte
	err := ds.db.QueryRowContext(ctx, `
		SELECT props FROM records
		 WHERE kind = $1 AND deleted_at IS NULL AND props->$2->>$3 = $4
		 ORDER BY id LIMIT 1`,
		vocabulary.KindLLMAgentBudget, propAgentBudgetAgent, vocabulary.ReferenceValueKey, agentPath).Scan(&raw)
	if err != nil {
		return nil
	}
	var props map[string]any
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil
	}
	limitMin := voiceAnyInt(props["voiceMinutesPerDay"])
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
	return vs.upstream.SendText(vs.sessionCtx, text, true)
}

func (vs *voiceSession) sendUpstreamToolResponse(resp live.ToolResponse) error {
	if vs.closed.Load() || vs.upstream == nil {
		return nil
	}
	return vs.upstream.SendToolResponse(vs.sessionCtx, resp)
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
			vs.turnStateMu.Unlock()
			if vs.vcfg.maxSession > 0 && now.Sub(started) >= vs.vcfg.maxSession {
				vs.emitClientJSON(map[string]any{
					"type":   "error",
					"reason": "max_session_duration",
					"fatal":  true,
				})
				vs.cancelSession()
				return
			}
			if vs.vcfg.idleTimeout > 0 && now.Sub(last) >= vs.vcfg.idleTimeout {
				vs.emitClientJSON(map[string]any{
					"type":   "error",
					"reason": "idle_timeout",
					"fatal":  true,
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
				Description: "Fast read-only lookup across permitted Substrate records (get one record, search by text, or filter/list records).",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":   map[string]any{"type": "string", "description": "Full kind reference"},
						"id":     map[string]any{"type": "string", "description": "Record id when reading one record"},
						"q":      map[string]any{"type": "string", "description": "Full-text/semantic search query"},
						"filter": map[string]any{"type": "object", "description": "Optional query filter"},
						"first":  map[string]any{"type": "integer", "description": "Maximum rows to return"},
					},
				},
			},
			live.ToolDecl{
				Name:        "neighborhood",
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
		Name:        "list_pending_approvals",
		Description: "List any actions or questions currently awaiting the owner's spoken approval.",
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

func estimateVoiceCeilingCents(p modelPrice, maxSession time.Duration) float64 {
	mins := maxSession.Minutes()
	if mins <= 0 {
		mins = 30
	}
	// Audio rates: ~1,500 tokens/min in + ~1,500 tokens/min out is a conservative
	// ceiling per minute of continuous voice audio.
	usd := mins * ((1500*p.inAudioPer1M + 1500*p.outAudioPer1M) / 1e6)
	cents := usd * 100.0
	fallback := mins * voiceFallbackCentsPerMinute
	if cents < fallback {
		return fallback
	}
	return cents
}

func appendTranscriptChunk(b *strings.Builder, chunk string) {
	if chunk == "" {
		return
	}
	cur := b.String()
	// Providers vary between cumulative transcripts and incremental deltas.
	if cur != "" && strings.HasPrefix(chunk, cur) {
		b.Reset()
		b.WriteString(chunk)
		return
	}
	if cur != "" && !strings.HasSuffix(cur, " ") && !strings.HasPrefix(chunk, " ") && !isPunctuationPrefix(chunk) {
		b.WriteByte(' ')
	}
	b.WriteString(chunk)
}

func isPunctuationPrefix(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case '.', ',', '!', '?', ';', ':', '\'', '"':
		return true
	default:
		return false
	}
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
