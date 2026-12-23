package live

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

// OpenAILiveVoices are the voice names OpenAI's Live sessions take, default
// first. The service also accepts names it adds later, so this list offers
// choices and refuses nothing.
var OpenAILiveVoices = []string{
	"marin",
	"yomna", "nader", "pearl", "quartz", "ripple", "halo", "vesper", "aabha",
	"willow", "stone", "gleam", "meridian", "bossa", "tempo", "beacon", "delta",
	"cinder", "calandria", "compas", "hornero", "luciernaga", "destello", "senda",
	"lino", "nuri", "juni", "flitz", "brise", "sillage", "nira", "harema",
	"shida", "noeul", "sandeul", "bailin", "tanyang", "yaz", "orkun",
}

const (
	// Live sessions take one PCM format for both directions, fixed at start.
	openAILiveRate = 24000
	// Chunks under this peak carry no speech: they never open a turn, and
	// they do not hold one open.
	openAILiveSilencePeak = 300
	// An appended context is at most 500 tokens.
	openAILiveMaxContextRunes = 1800
	// session.input holds at most 128 messages and 8,192 tokens.
	openAILiveMaxHistoryItems = 128
	openAILiveMaxHistoryRunes = 24000
	// instructions hold at most 16,384 tokens.
	openAILiveMaxInstructionRunes = 56000
	// The tool name a delegation stands for. Without it the session has no
	// backend, and a delegation is answered in place.
	openAILiveDelegateTool = "ask_moss"
	// The session's clock runs on the audio it is sent, and it answers
	// nothing while the clock stands: a muted caller who types would wait
	// for good. Past openAILiveSilenceAfter without audio, silence is sent
	// at the pace of speech. The wait is longer than a late packet, so
	// silence rarely lands inside a word.
	openAILiveSilenceAfter = 300 * time.Millisecond
	openAILiveSilenceEvery = 100 * time.Millisecond
)

// openAILiveTurnGap is how long speech must stop arriving before a turn
// ends: the model sends no turn boundary. A variable so tests can shorten it.
var openAILiveTurnGap = 900 * time.Millisecond

// openAILiveSession speaks OpenAI's Live sessions WebSocket. The live model
// calls no functions: it asks its client for help with a delegation, which
// names no task. A delegation is surfaced as one call of the session's
// delegate tool with what the owner said since the previous one, and that
// call's result is appended as speakable commentary.
type openAILiveSession struct {
	conn      *websocket.Conn
	cfg       Config
	events    chan Event
	writeMu   sync.Mutex
	closeOnce sync.Once
	done      chan struct{}
	readDone  chan struct{}
	delegates bool

	mu         sync.Mutex
	audioAt    time.Time
	heard      strings.Builder
	speaking   bool
	cut        bool
	turnGen    uint64
	turnTimer  *time.Timer
	delegation map[string]bool
	billed     int
	closing    bool
	turnGap    time.Duration
}

func dialOpenAILive(ctx context.Context, cfg Config) (*openAILiveSession, error) {
	endpoint := strings.TrimSpace(cfg.BaseURL)
	if endpoint == "" {
		endpoint = DefaultOpenAILiveURL
	}
	dialer := cfg.Dialer
	if dialer == nil {
		dialer = &websocket.Dialer{
			NetDialContext:   egress.Transport().DialContext,
			HandshakeTimeout: 15 * time.Second,
		}
	}
	headers := http.Header{}
	if cfg.APIKey != "" {
		headers.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	for k, v := range cfg.Headers {
		headers.Set(k, v)
	}
	conn, resp, err := dialer.DialContext(ctx, endpoint, headers)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, fmt.Errorf("llm/live: dial openai live: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
	}
	s := &openAILiveSession{
		conn:       conn,
		cfg:        cfg,
		events:     make(chan Event, 128),
		done:       make(chan struct{}),
		readDone:   make(chan struct{}),
		delegation: map[string]bool{},
		turnGap:    openAILiveTurnGap,
		audioAt:    time.Now(),
	}
	for _, t := range cfg.Tools {
		if t.Name == openAILiveDelegateTool {
			s.delegates = true
		}
	}
	if err := s.writeJSON(s.startMessage()); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("llm/live: send openai live session.start: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
	}
	if err := s.awaitStarted(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go s.readLoop()
	go s.fillSilence()
	return s, nil
}

func (s *openAILiveSession) startMessage() map[string]any {
	voice := strings.ToLower(strings.TrimSpace(s.cfg.Voice))
	if voice == "" {
		voice = DefaultOpenAILiveVoice
	}
	model := strings.TrimSpace(s.cfg.Model)
	if model == "" {
		model = DefaultOpenAILiveModel
	}
	session := map[string]any{
		"model": model,
		"audio": map[string]any{
			"format": map[string]any{"type": "audio/pcm", "rate": openAILiveRate},
			"output": map[string]any{"voice": voice},
		},
		"delegation": map[string]any{"type": "client"},
	}
	if instructions := clipRunes(strings.TrimSpace(s.cfg.SystemPrompt), openAILiveMaxInstructionRunes); instructions != "" {
		session["instructions"] = instructions
	}
	if input := openAILiveHistory(s.cfg.History); len(input) > 0 {
		session["input"] = input
	}
	return map[string]any{"type": "session.start", "session": session}
}

// openAILiveHistory keeps the newest turns that fit session.input.
func openAILiveHistory(history []HistoryTurn) []map[string]any {
	var kept []map[string]any
	runes := 0
	for i := len(history) - 1; i >= 0 && len(kept) < openAILiveMaxHistoryItems; i-- {
		text := strings.TrimSpace(history[i].Text)
		if text == "" {
			continue
		}
		n := utf8.RuneCountInString(text)
		if runes+n > openAILiveMaxHistoryRunes {
			break
		}
		runes += n
		role, part := "user", "input_text"
		if history[i].Role == "assistant" || history[i].Role == "model" {
			role, part = "assistant", "output_text"
		}
		kept = append(kept, map[string]any{
			"type":    "message",
			"role":    role,
			"content": []map[string]any{{"type": part, "text": text}},
		})
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return kept
}

func (s *openAILiveSession) awaitStarted(ctx context.Context) error {
	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(waitCtx, func() { _ = s.conn.Close() })
	defer stop()
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("llm/live: await openai live session.started: %s", providersecret.Scrub(s.cfg.APIKey, err.Error()))
		}
		var env openAILiveInbound
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		switch env.Type {
		case "error":
			return fmt.Errorf("llm/live: openai live refused the session: %s", s.describeError(env.Error))
		case "session.closed":
			return fmt.Errorf("llm/live: openai live closed the session before it started (%s)", env.Reason)
		case "session.started":
			s.emit(Event{Kind: EventReady})
			return nil
		}
	}
}

func (s *openAILiveSession) writeJSON(v any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteJSON(v)
}

func (s *openAILiveSession) SendAudio(ctx context.Context, pcm16 []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	pcm := ResamplePCM16(pcm16, s.cfg.InputSampleRate, openAILiveRate)
	pcm = pcm[:len(pcm)&^1]
	if len(pcm) == 0 {
		return nil
	}
	s.mu.Lock()
	s.audioAt = time.Now()
	s.mu.Unlock()
	return s.appendAudio(pcm)
}

func (s *openAILiveSession) appendAudio(pcm []byte) error {
	return s.writeJSON(map[string]any{
		"type":  "session.input_audio.append",
		"audio": base64.StdEncoding.EncodeToString(pcm),
	})
}

// fillSilence keeps the session's clock running while its caller sends no
// audio.
func (s *openAILiveSession) fillSilence() {
	tick := time.NewTicker(openAILiveSilenceEvery)
	defer tick.Stop()
	silence := make([]byte, 2*openAILiveRate*int(openAILiveSilenceEvery/time.Millisecond)/1000)
	for {
		select {
		case <-s.done:
			return
		case <-s.readDone:
			return
		case <-tick.C:
		}
		s.mu.Lock()
		due := !s.closing && time.Since(s.audioAt) >= openAILiveSilenceAfter
		s.mu.Unlock()
		if !due {
			continue
		}
		if err := s.appendAudio(silence); err != nil {
			return
		}
	}
}

// SendAudioEnd has nothing to send: the service decides turns from the
// audio itself and takes no commit.
func (s *openAILiveSession) SendAudioEnd(ctx context.Context) error {
	return ctx.Err()
}

// SendText delivers a typed turn the way the service asks for one in client
// delegation: as context with a request to answer it aloud.
func (s *openAILiveSession) SendText(ctx context.Context, text string, turnComplete bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	// A delegation names no task, so what was typed is part of the next one.
	s.mu.Lock()
	s.heard.WriteString("\n" + text + "\n")
	s.mu.Unlock()
	// Leave room for the words around it, which a long text would push out.
	content := fmt.Sprintf("The owner typed: %q.", clipRunes(text, openAILiveMaxContextRunes-200))
	if turnComplete {
		content += " Reply aloud now."
	}
	return s.appendContext(ctx, "session.thinking.append", nil, content)
}

// SendSystemEvent appends an update for the model to say, in its own words.
func (s *openAILiveSession) SendSystemEvent(ctx context.Context, content string, _ bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.appendContext(ctx, "session.commentary.append", nil, content)
}

func (s *openAILiveSession) SendToolResponse(ctx context.Context, resp ToolResponse) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	known := s.delegation[resp.CallID]
	delete(s.delegation, resp.CallID)
	s.mu.Unlock()
	content := openAILiveResultText(resp.Output)
	if !known {
		// Only delegations reach this wire; anything else is context.
		return s.appendContext(ctx, "session.thinking.append", nil, content)
	}
	kind := "session.commentary.append"
	if resp.Scheduling == ScheduleSilent {
		kind = "session.thinking.append"
	}
	id := resp.CallID
	return s.appendContext(ctx, kind, &id, content)
}

// openAILiveResultText turns a tool result into words the model can speak.
func openAILiveResultText(out map[string]any) string {
	str := func(key string) string {
		v, _ := out[key].(string)
		return strings.TrimSpace(v)
	}
	var parts []string
	if reply := str("reply"); reply != "" {
		parts = append(parts, reply)
	}
	if errText := str("error"); errText != "" {
		parts = append(parts, "That did not work: "+errText)
	}
	if reason := str("reason"); reason != "" {
		parts = append(parts, reason)
	}
	if len(parts) == 0 {
		raw, err := json.Marshal(out)
		if err != nil || len(out) == 0 {
			return "Done."
		}
		return string(raw)
	}
	return strings.Join(parts, " ")
}

func (s *openAILiveSession) appendContext(_ context.Context, kind string, delegationID *string, content string) error {
	msg := map[string]any{
		"type":    kind,
		"content": clipRunes(strings.TrimSpace(content), openAILiveMaxContextRunes),
	}
	if delegationID != nil {
		msg["delegation_id"] = *delegationID
	} else {
		msg["delegation_id"] = nil
	}
	return s.writeJSON(msg)
}

// StopAgentOutput ends the turn the listener cut off. The service takes no
// truncation, so whatever it says next is a new turn.
func (s *openAILiveSession) StopAgentOutput(ctx context.Context, _ int) error {
	s.mu.Lock()
	if s.speaking {
		s.speaking = false
		s.cut = true
		s.turnGen++
		s.stopTimerLocked()
	}
	s.mu.Unlock()
	return ctx.Err()
}

// ReportPlaybackPosition has no counterpart on this wire.
func (s *openAILiveSession) ReportPlaybackPosition(ctx context.Context, _ int, _ bool) error {
	return ctx.Err()
}

func (s *openAILiveSession) Events() <-chan Event {
	return s.events
}

// Close asks the service to end the session and waits briefly for its
// session.closed, which carries the final billed duration.
func (s *openAILiveSession) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closing = true
		s.stopTimerLocked()
		s.mu.Unlock()
		if err := s.writeJSON(map[string]any{"type": "session.close"}); err == nil {
			select {
			case <-s.readDone:
			case <-time.After(1500 * time.Millisecond):
			}
		}
		close(s.done)
		s.writeMu.Lock()
		_ = s.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		s.writeMu.Unlock()
		closeErr = s.conn.Close()
	})
	return closeErr
}

func (s *openAILiveSession) emit(ev Event) {
	select {
	case <-s.done:
		return
	default:
	}
	select {
	case s.events <- ev:
	case <-s.done:
	}
}

func (s *openAILiveSession) stopTimerLocked() {
	if s.turnTimer != nil {
		s.turnTimer.Stop()
		s.turnTimer = nil
	}
}

func (s *openAILiveSession) readLoop() {
	defer close(s.events)
	defer close(s.readDone)
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			s.mu.Lock()
			closing := s.closing
			s.stopTimerLocked()
			s.mu.Unlock()
			select {
			case <-s.done:
				return
			default:
			}
			if closing {
				return
			}
			s.emit(Event{
				Kind:  EventError,
				Err:   errors.New(providersecret.Scrub(s.cfg.APIKey, err.Error())),
				Fatal: true,
			})
			return
		}
		var env openAILiveInbound
		if err := json.Unmarshal(data, &env); err != nil {
			s.emit(Event{Kind: EventError, Err: fmt.Errorf("decode openai live message: %w", err)})
			continue
		}
		if stop := s.dispatch(&env); stop {
			s.mu.Lock()
			s.stopTimerLocked()
			s.mu.Unlock()
			return
		}
	}
}

func (s *openAILiveSession) dispatch(env *openAILiveInbound) (stop bool) {
	switch env.Type {
	case "session.output_audio.delta":
		pcm, err := base64.StdEncoding.DecodeString(env.Delta)
		if err != nil || len(pcm) == 0 {
			return false
		}
		if !s.speech(pcmPeak(pcm) >= openAILiveSilencePeak) {
			return false
		}
		if s.cfg.OutputSampleRate > 0 && s.cfg.OutputSampleRate != openAILiveRate {
			pcm = ResamplePCM16(pcm, openAILiveRate, s.cfg.OutputSampleRate)
		}
		s.emit(Event{Kind: EventAudioOut, PCM: pcm, SampleRate: cmpRate(s.cfg.OutputSampleRate)})

	case "session.output_transcript.delta":
		if env.Delta == "" {
			return false
		}
		s.speech(true)
		s.emit(Event{Kind: EventOutputTranscript, Text: env.Delta})

	case "session.input_transcript.delta":
		if env.Delta == "" {
			return false
		}
		s.mu.Lock()
		s.heard.WriteString(env.Delta)
		s.mu.Unlock()
		s.emit(Event{Kind: EventInputTranscript, Text: env.Delta})

	case "session.delegation.created":
		if env.Delegation == nil || env.Delegation.ID == "" || env.Delegation.Target != "client" {
			return false
		}
		s.mu.Lock()
		task := strings.TrimSpace(s.heard.String())
		s.heard.Reset()
		if s.delegates {
			s.delegation[env.Delegation.ID] = true
		}
		s.mu.Unlock()
		if !s.delegates {
			id := env.Delegation.ID
			_ = s.appendContext(context.Background(), "session.thinking.append", &id,
				"No deeper help is available in this session. Answer from the conversation so far, or say plainly that you cannot do this here.")
			return false
		}
		if task == "" {
			task = "Continue with the owner's latest request in this conversation."
		}
		s.emit(Event{Kind: EventToolCall, Calls: []ToolCall{{
			ID:   env.Delegation.ID,
			Name: openAILiveDelegateTool,
			Args: map[string]any{"task": task},
		}}})

	case "session.usage.updated":
		s.billUsage(env.Usage)

	case "session.closed":
		s.billUsage(env.Usage)
		s.mu.Lock()
		closing := s.closing
		s.mu.Unlock()
		switch {
		case closing || env.Reason == "close_requested":
		case env.Reason == "expired":
			s.emit(Event{Kind: EventGoAway})
		default:
			msg := "the session ended"
			if env.Reason == "content" {
				msg = "the session was ended by content moderation"
			}
			s.emit(Event{
				Kind:  EventError,
				Err:   fmt.Errorf("openai live: %s (%s)", msg, env.Reason),
				Fatal: true,
			})
		}
		return true

	case "error":
		s.emit(Event{Kind: EventError, Err: fmt.Errorf("openai live: %s", s.describeError(env.Error))})
	}
	return false
}

// speech records output that carries speech (or a silent chunk inside an
// open turn) and says whether the chunk belongs to a turn. It opens a turn on
// the first speech and arms the gap that closes it.
func (s *openAILiveSession) speech(audible bool) bool {
	s.mu.Lock()
	if !s.speaking && !audible {
		s.mu.Unlock()
		return false
	}
	wasCut := s.cut
	s.cut = false
	s.speaking = true
	if audible {
		s.turnGen++
		gen := s.turnGen
		s.stopTimerLocked()
		if !s.closing {
			s.turnTimer = time.AfterFunc(s.turnGap, func() { s.endTurn(gen) })
		}
	}
	s.mu.Unlock()
	if wasCut {
		s.emit(Event{Kind: EventTurnComplete})
	}
	return true
}

func (s *openAILiveSession) endTurn(gen uint64) {
	s.mu.Lock()
	if !s.speaking || s.turnGen != gen || s.closing {
		s.mu.Unlock()
		return
	}
	s.speaking = false
	s.turnTimer = nil
	s.mu.Unlock()
	s.emit(Event{Kind: EventTurnComplete, GenerationComplete: true})
}

func (s *openAILiveSession) billUsage(u *openAILiveUsage) {
	if u == nil {
		return
	}
	s.mu.Lock()
	delta := u.Seconds - s.billed
	if delta > 0 {
		s.billed = u.Seconds
	}
	s.mu.Unlock()
	if delta > 0 {
		s.emit(Event{Kind: EventUsage, Usage: &Usage{Seconds: delta}})
	}
}

func (s *openAILiveSession) describeError(e *openAILiveError) string {
	if e == nil {
		return "unknown error"
	}
	msg := e.Message
	if e.Code != "" {
		msg = e.Code + ": " + msg
	}
	return providersecret.Scrub(s.cfg.APIKey, msg)
}

func cmpRate(rate int) int {
	if rate > 0 {
		return rate
	}
	return openAILiveRate
}

// pcmPeak is the largest sample magnitude in 16-bit little-endian PCM.
func pcmPeak(pcm []byte) int {
	peak := 0
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int(int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8))
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	return peak
}

// clipRunes shortens s to maxRunes, marking the cut.
func clipRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:maxRunes-1])) + "…"
}

// --- OpenAI Live wire structs ------------------------------------------------

type openAILiveInbound struct {
	Type       string               `json:"type"`
	Delta      string               `json:"delta"`
	Reason     string               `json:"reason"`
	Delegation *openAILiveDelegated `json:"delegation"`
	Usage      *openAILiveUsage     `json:"usage"`
	Error      *openAILiveError     `json:"error"`
}

type openAILiveDelegated struct {
	ID     string `json:"id"`
	Target string `json:"target"`
}

type openAILiveUsage struct {
	Seconds int `json:"seconds"`
}

type openAILiveError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}
