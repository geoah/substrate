package live

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

const (
	sonioxMaxAudioChunkBytes          = 32768
	sonioxMaxInstructionsAndToolsRune = 31500
	sonioxMaxTools                    = 64
	sonioxMaxToolNameRunes            = 64
	sonioxMaxToolDescRunes            = 1024
	sonioxMaxToolParamsRunes          = 12000
	sonioxMaxHistoryItems             = 500
	sonioxMaxHistoryRunes             = 48000
	sonioxMaxTextBytes                = 4000
	sonioxMaxToolResultBytes          = 65000
	sonioxMaxClientRefRunes           = 256
	sonioxMinDurationMs               = 1000
	sonioxMaxDurationMs               = 7200000
	sonioxPositionTickEvery           = 250 * time.Millisecond
	sonioxSilenceKeepalive            = 300 * time.Millisecond
	sonioxSilenceChunkMs              = 100
)

var sonioxToolNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

type sonioxOutputTracker struct {
	outputIndex     int
	totalAudioBytes int
	startedAt       time.Time
	ended           bool
	canceled        bool
	doneSent        bool
	lastReportedSec float64
	clientPlayedMs  int
	hasClientPlayed bool
}

func (o *sonioxOutputTracker) durationSec(outputRate int) float64 {
	if o.totalAudioBytes <= 0 || outputRate <= 0 {
		return 0
	}
	return float64(o.totalAudioBytes) / float64(outputRate*2)
}

type sonioxSession struct {
	conn       *websocket.Conn
	cfg        Config
	events     chan Event
	writeMu    sync.Mutex
	trackMu    sync.Mutex
	closeOnce  sync.Once
	done       chan struct{}
	inputRate  int
	outputRate int
	now        func() time.Time

	outputs          []*sonioxOutputTracker
	canceledIDs      map[int]bool
	lastAudioSentAt  time.Time
	hasActiveHearing bool
}

func dialSoniox(ctx context.Context, cfg Config) (*sonioxSession, error) {
	endpoint := strings.TrimSpace(cfg.BaseURL)
	if endpoint == "" {
		endpoint = DefaultSonioxOmnioURL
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
		return nil, fmt.Errorf("llm/live: dial soniox: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
	}

	s := &sonioxSession{
		conn:            conn,
		cfg:             cfg,
		events:          make(chan Event, 128),
		done:            make(chan struct{}),
		inputRate:       cfg.InputSampleRate,
		outputRate:      cfg.OutputSampleRate,
		now:             time.Now,
		canceledIDs:     map[int]bool{},
		lastAudioSentAt: time.Now(),
	}

	var initMsg map[string]any
	if strings.TrimSpace(cfg.ResumeHandle) != "" {
		initMsg = s.buildResumeMessage()
	} else {
		initMsg = s.buildCreateMessage()
	}
	if err := s.writeJSON(initMsg); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("llm/live: send soniox setup: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
	}
	if err := s.awaitInteractionReady(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}

	go s.readLoop()
	go s.tickerLoop()
	return s, nil
}

func (s *sonioxSession) buildCreateMessage() map[string]any {
	model := cmp.Or(strings.TrimSpace(s.cfg.Model), DefaultSonioxOmnioModel)
	voice := cmp.Or(strings.TrimSpace(s.cfg.Voice), DefaultSonioxOmnioVoice)

	tools := buildSonioxTools(s.cfg.Tools)
	toolRunes := 0
	if len(tools) > 0 {
		if b, err := json.Marshal(tools); err == nil {
			toolRunes = utf8.RuneCount(b)
		}
	}
	instrBudget := sonioxMaxInstructionsAndToolsRune - toolRunes
	if instrBudget < 500 {
		instrBudget = 500
	}
	instructions := strings.TrimSpace(s.cfg.SystemPrompt)
	if instructions == "" {
		instructions = "You are a helpful voice assistant."
	}
	instructions = truncateHeadTailRunes(instructions, instrBudget)

	msg := map[string]any{
		"type":                  "create",
		"model":                 model,
		"voice":                 voice,
		"instructions":          instructions,
		"opening":               map[string]any{"mode": "user"},
		"typing_enabled":        true,
		"system_events_enabled": true,
		"input_audio_format":    "pcm_s16le",
		"input_sample_rate":     s.inputRate,
		"input_num_channels":    1,
		"output_audio_format":   "pcm_s16le",
		"output_sample_rate":    s.outputRate,
	}
	if len(tools) > 0 {
		msg["tools"] = tools
	}
	if tz := cleanSonioxTimezone(s.cfg.Timezone); tz != "" {
		msg["timezone"] = tz
	}
	if ms := clampSonioxDurationMs(s.cfg.MaxDuration); ms > 0 {
		msg["max_duration_ms"] = ms
	}
	if ref := strings.TrimSpace(s.cfg.ClientReferenceID); ref != "" {
		msg["client_reference_id"] = truncateRunes(ref, sonioxMaxClientRefRunes)
	}
	if hist := buildSonioxHistory(s.cfg.History); len(hist) > 0 {
		msg["history"] = hist
	}
	return msg
}

func (s *sonioxSession) buildResumeMessage() map[string]any {
	msg := map[string]any{
		"type":           "resume",
		"interaction_id": strings.TrimSpace(s.cfg.ResumeHandle),
		"opening":        map[string]any{"mode": "user"},
	}
	if tz := cleanSonioxTimezone(s.cfg.Timezone); tz != "" {
		msg["timezone"] = tz
	}
	if ms := clampSonioxDurationMs(s.cfg.MaxDuration); ms > 0 {
		msg["max_duration_ms"] = ms
	}
	if ref := strings.TrimSpace(s.cfg.ClientReferenceID); ref != "" {
		msg["client_reference_id"] = truncateRunes(ref, sonioxMaxClientRefRunes)
	}
	return msg
}

func buildSonioxTools(decls []ToolDecl) []map[string]any {
	if len(decls) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, min(len(decls), sonioxMaxTools))
	for _, t := range decls {
		if len(out) >= sonioxMaxTools {
			break
		}
		name := strings.TrimSpace(t.Name)
		if name == "" || !sonioxToolNameRe.MatchString(name) || strings.HasPrefix(strings.ToLower(name), "snx_") {
			continue
		}
		name = truncateRunes(name, sonioxMaxToolNameRunes)
		desc := truncateRunes(strings.TrimSpace(t.Description), sonioxMaxToolDescRunes)
		if desc == "" {
			desc = name
		}
		params := t.Parameters
		if len(params) == 0 {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		if b, err := json.Marshal(params); err != nil || utf8.RuneCount(b) > sonioxMaxToolParamsRunes {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		timeoutSec := 60
		if name == "ask_moss" {
			timeoutSec = 300
		}
		out = append(out, map[string]any{
			"type":            "function",
			"name":            name,
			"description":     desc,
			"parameters":      params,
			"timeout_seconds": timeoutSec,
		})
	}
	return out
}

func buildSonioxHistory(turns []HistoryTurn) []map[string]any {
	if len(turns) == 0 {
		return nil
	}
	var out []map[string]any
	remaining := sonioxMaxHistoryRunes
	for i := len(turns) - 1; i >= 0 && len(out) < sonioxMaxHistoryItems; i-- {
		t := turns[i]
		text := strings.TrimSpace(t.Text)
		if text == "" {
			continue
		}
		if remaining <= 0 {
			break
		}
		text = truncateRunes(text, remaining)
		remaining -= utf8.RuneCountInString(text)
		switch t.Role {
		case "user":
			out = append(out, map[string]any{
				"type":  "user_input",
				"text":  text,
				"typed": false,
			})
		case "assistant", "model":
			out = append(out, map[string]any{
				"type": "agent_output",
				"text": text,
			})
		}
	}
	slices.Reverse(out)
	return out
}

func (s *sonioxSession) awaitInteractionReady(ctx context.Context) error {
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
			return fmt.Errorf("llm/live: await soniox interaction_ready: %s", providersecret.Scrub(s.cfg.APIKey, err.Error()))
		}
		var env sonioxInbound
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		switch env.Type {
		case "error":
			return formatSonioxError(s.cfg.APIKey, &env)
		case "interaction_ready":
			_ = s.conn.SetReadDeadline(time.Time{})
			if env.InputSampleRate != nil && *env.InputSampleRate > 0 {
				s.inputRate = *env.InputSampleRate
			}
			if env.OutputSampleRate != nil && *env.OutputSampleRate > 0 {
				s.outputRate = *env.OutputSampleRate
			}
			if env.InteractionID != "" {
				s.emit(Event{
					Kind:         EventSessionResumption,
					ResumeHandle: env.InteractionID,
					Resumable:    true,
				})
			}
			s.emit(Event{Kind: EventReady, ResumeHandle: env.InteractionID})
			return nil
		}
	}
}

func (s *sonioxSession) writeJSON(v any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteJSON(v)
}

func (s *sonioxSession) writeBinary(payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteMessage(websocket.BinaryMessage, payload)
}

func (s *sonioxSession) SendAudio(ctx context.Context, pcm16 []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(pcm16) == 0 {
		return nil
	}
	for off := 0; off < len(pcm16); off += sonioxMaxAudioChunkBytes {
		end := min(off+sonioxMaxAudioChunkBytes, len(pcm16))
		if err := s.writeBinary(pcm16[off:end]); err != nil {
			return err
		}
	}
	s.trackMu.Lock()
	s.lastAudioSentAt = s.now()
	s.trackMu.Unlock()
	return nil
}

func (s *sonioxSession) SendAudioEnd(ctx context.Context) error {
	return ctx.Err()
}

func (s *sonioxSession) SendText(ctx context.Context, text string, _ bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text = truncateUTF8Bytes(strings.TrimSpace(text), sonioxMaxTextBytes)
	if text == "" {
		return nil
	}
	return s.writeJSON(map[string]any{
		"type": "user_text",
		"text": text,
	})
}

func (s *sonioxSession) SendSystemEvent(ctx context.Context, content string, urgent bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	content = truncateUTF8Bytes(strings.TrimSpace(content), sonioxMaxTextBytes)
	if content == "" {
		return nil
	}
	return s.writeJSON(map[string]any{
		"type":                    "event",
		"source":                  "system",
		"content":                 content,
		"allow_interrupting_user": urgent,
	})
}

func (s *sonioxSession) SendToolResponse(ctx context.Context, resp ToolResponse) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errMsg, onlyErr := sonioxErrorOutput(resp.Output); onlyErr {
		return s.writeJSON(map[string]any{
			"type":    "tool_result",
			"call_id": resp.CallID,
			"error":   truncateUTF8Bytes(errMsg, sonioxMaxToolResultBytes),
		})
	}
	raw, err := json.Marshal(resp.Output)
	if err != nil {
		return s.writeJSON(map[string]any{
			"type":    "tool_result",
			"call_id": resp.CallID,
			"error":   truncateUTF8Bytes(err.Error(), sonioxMaxToolResultBytes),
		})
	}
	return s.writeJSON(map[string]any{
		"type":    "tool_result",
		"call_id": resp.CallID,
		"result":  truncateUTF8Bytes(string(raw), sonioxMaxToolResultBytes),
	})
}

func sonioxErrorOutput(out map[string]any) (string, bool) {
	if len(out) != 1 {
		return "", false
	}
	errVal, ok := out["error"]
	if !ok {
		return "", false
	}
	errStr := strings.TrimSpace(fmt.Sprint(errVal))
	if errStr == "" {
		return "", false
	}
	return errStr, true
}

func (s *sonioxSession) StopAgentOutput(ctx context.Context, playedMs int) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if playedMs < 0 {
		playedMs = 0
	}
	s.trackMu.Lock()
	remainingMs := playedMs
	for _, o := range s.outputs {
		if o.doneSent || o.canceled {
			continue
		}
		durMs := int(o.durationSec(s.outputRate) * 1000)
		if durMs > 0 && remainingMs > durMs && len(s.outputs) > 1 {
			o.clientPlayedMs = durMs
			o.hasClientPlayed = true
			remainingMs -= durMs
			continue
		}
		o.clientPlayedMs = remainingMs
		o.hasClientPlayed = true
		break
	}
	s.trackMu.Unlock()

	return s.writeJSON(map[string]any{"type": "stop_agent_output"})
}

func (s *sonioxSession) ReportPlaybackPosition(ctx context.Context, playedMs int, playing bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if playedMs < 0 {
		playedMs = 0
	}
	now := s.now()
	var positions []map[string]any

	s.trackMu.Lock()
	for len(s.outputs) > 0 {
		head := s.outputs[0]
		if head.doneSent || head.canceled {
			s.outputs = s.outputs[1:]
			continue
		}
		if head.totalAudioBytes == 0 {
			if head.ended {
				head.doneSent = true
				positions = append(positions, map[string]any{
					"type":         "position",
					"output_index": head.outputIndex,
					"played_s":     0.0,
					"done":         true,
				})
				s.outputs = s.outputs[1:]
				continue
			}
			break
		}
		durSec := head.durationSec(s.outputRate)
		playedSec := float64(playedMs) / 1000.0
		if playedSec > durSec {
			playedSec = durSec
		}
		if !head.startedAt.IsZero() || playedMs > 0 {
			head.startedAt = now.Add(-time.Duration(playedSec * float64(time.Second)))
		}
		if head.ended && (!playing || playedSec >= durSec) {
			finalSec := durSec
			if !playing && playedSec > 0 && playedSec < durSec {
				finalSec = playedSec
			}
			head.doneSent = true
			head.lastReportedSec = finalSec
			positions = append(positions, map[string]any{
				"type":         "position",
				"output_index": head.outputIndex,
				"played_s":     finalSec,
				"done":         true,
			})
			s.outputs = s.outputs[1:]
			if len(s.outputs) > 0 && s.outputs[0].totalAudioBytes > 0 && s.outputs[0].startedAt.IsZero() {
				s.outputs[0].startedAt = now
			}
			durMs := int(durSec * 1000)
			if playedMs >= durMs {
				playedMs -= durMs
			} else {
				playedMs = 0
			}
			continue
		}
		if playedSec > head.lastReportedSec {
			head.lastReportedSec = playedSec
			positions = append(positions, map[string]any{
				"type":         "position",
				"output_index": head.outputIndex,
				"played_s":     playedSec,
				"done":         false,
			})
		}
		break
	}
	s.trackMu.Unlock()

	for _, pos := range positions {
		if err := s.writeJSON(pos); err != nil {
			return err
		}
	}
	return nil
}

func (s *sonioxSession) Events() <-chan Event {
	return s.events
}

func (s *sonioxSession) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		close(s.done)
		s.writeMu.Lock()
		_ = s.conn.SetWriteDeadline(time.Now().Add(time.Second))
		_ = s.conn.WriteJSON(map[string]any{"type": "stop"})
		_ = s.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		s.writeMu.Unlock()
		closeErr = s.conn.Close()
	})
	return closeErr
}

func (s *sonioxSession) emit(ev Event) {
	select {
	case s.events <- ev:
	case <-s.done:
	}
}

func (s *sonioxSession) tickerLoop() {
	tick := time.NewTicker(sonioxPositionTickEvery)
	defer tick.Stop()
	silence := make([]byte, max(2, (s.inputRate*2*sonioxSilenceChunkMs)/1000))
	for {
		select {
		case <-s.done:
			return
		case now := <-tick.C:
			s.flushPositionsAndKeepalive(now, silence)
		}
	}
}

func (s *sonioxSession) flushPositionsAndKeepalive(now time.Time, silence []byte) {
	var positions []map[string]any
	var sendSilence bool

	s.trackMu.Lock()
	for len(s.outputs) > 0 {
		head := s.outputs[0]
		if head.doneSent || head.canceled {
			s.outputs = s.outputs[1:]
			continue
		}
		if head.totalAudioBytes == 0 {
			if head.ended {
				head.doneSent = true
				positions = append(positions, map[string]any{
					"type":         "position",
					"output_index": head.outputIndex,
					"played_s":     0.0,
					"done":         true,
				})
				s.outputs = s.outputs[1:]
				continue
			}
			break
		}
		if head.startedAt.IsZero() {
			head.startedAt = now
			break
		}
		durSec := head.durationSec(s.outputRate)
		elapsed := now.Sub(head.startedAt).Seconds()
		if elapsed > durSec {
			elapsed = durSec
		}
		if head.ended && elapsed >= durSec {
			head.doneSent = true
			head.lastReportedSec = durSec
			positions = append(positions, map[string]any{
				"type":         "position",
				"output_index": head.outputIndex,
				"played_s":     durSec,
				"done":         true,
			})
			s.outputs = s.outputs[1:]
			if len(s.outputs) > 0 && s.outputs[0].totalAudioBytes > 0 && s.outputs[0].startedAt.IsZero() {
				s.outputs[0].startedAt = now
			}
			continue
		}
		if elapsed > head.lastReportedSec {
			head.lastReportedSec = elapsed
			positions = append(positions, map[string]any{
				"type":         "position",
				"output_index": head.outputIndex,
				"played_s":     elapsed,
				"done":         false,
			})
		}
		break
	}
	if now.Sub(s.lastAudioSentAt) >= sonioxSilenceKeepalive {
		sendSilence = true
		s.lastAudioSentAt = now
	}
	s.trackMu.Unlock()

	for _, pos := range positions {
		_ = s.writeJSON(pos)
	}
	if sendSilence {
		_ = s.writeBinary(silence)
	}
}

func (s *sonioxSession) readLoop() {
	defer close(s.events)
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			s.emit(Event{
				Kind:  EventError,
				Err:   errors.New(providersecret.Scrub(s.cfg.APIKey, err.Error())),
				Fatal: true,
			})
			return
		}
		var env sonioxInbound
		if err := json.Unmarshal(data, &env); err != nil {
			s.emit(Event{Kind: EventError, Err: fmt.Errorf("decode soniox message: %w", err)})
			continue
		}
		if stop := s.dispatchInbound(&env); stop {
			return
		}
	}
}

func (s *sonioxSession) dispatchInbound(env *sonioxInbound) (stop bool) {
	switch env.Type {
	case "user_hearing":
		text := env.Final + env.Nonfinal
		if text == "" {
			if !s.hasActiveHearing {
				return false
			}
			s.hasActiveHearing = false
		} else {
			s.hasActiveHearing = true
		}
		s.emit(Event{
			Kind:    EventInputTranscript,
			Text:    text,
			Final:   false,
			Replace: true,
		})

	case "user_input":
		wasHearing := s.hasActiveHearing
		s.hasActiveHearing = false
		if env.Typed {
			// The session stored the message when it was sent. Its echo in
			// user_hearing would stay open and be stored again as speech.
			if wasHearing {
				s.emit(Event{Kind: EventInputTranscript, Replace: true})
			}
			return false
		}
		text := strings.TrimSpace(env.Text)
		if text == "" {
			return false
		}
		s.emit(Event{
			Kind:    EventInputTranscript,
			Text:    text,
			Final:   true,
			Replace: true,
		})

	case "agent_output_start":
		s.trackMu.Lock()
		delete(s.canceledIDs, env.OutputIndex)
		s.outputs = append(s.outputs, &sonioxOutputTracker{outputIndex: env.OutputIndex})
		s.trackMu.Unlock()

	case "agent_output_text":
		if env.Text == "" || s.isOutputCanceled(env.OutputIndex) {
			return false
		}
		s.emit(Event{
			Kind:  EventOutputTranscript,
			Text:  env.Text,
			Final: false,
		})

	case "agent_output_text_end":
		if env.Text == "" || s.isOutputCanceled(env.OutputIndex) {
			return false
		}
		s.emit(Event{
			Kind:    EventOutputTranscript,
			Text:    env.Text,
			Final:   false,
			Replace: true,
		})

	case "agent_output_audio":
		if env.Audio == "" || s.isOutputCanceled(env.OutputIndex) {
			return false
		}
		pcm, err := base64.StdEncoding.DecodeString(env.Audio)
		if err != nil || len(pcm) == 0 {
			return false
		}
		now := s.now()
		s.trackMu.Lock()
		if o := s.findOutputLocked(env.OutputIndex); o != nil {
			o.totalAudioBytes += len(pcm)
			if len(s.outputs) > 0 && s.outputs[0] == o && o.startedAt.IsZero() {
				o.startedAt = now
			}
		}
		s.trackMu.Unlock()
		s.emit(Event{
			Kind:       EventAudioOut,
			PCM:        pcm,
			SampleRate: s.outputRate,
		})

	case "agent_output_end":
		var pos map[string]any
		s.trackMu.Lock()
		if o := s.findOutputLocked(env.OutputIndex); o != nil {
			o.ended = true
			if o.totalAudioBytes == 0 && !o.doneSent && len(s.outputs) > 0 && s.outputs[0] == o {
				o.doneSent = true
				pos = map[string]any{
					"type":         "position",
					"output_index": o.outputIndex,
					"played_s":     0.0,
					"done":         true,
				}
				s.outputs = s.outputs[1:]
			}
		}
		s.trackMu.Unlock()
		if pos != nil {
			_ = s.writeJSON(pos)
		}
		if !s.isOutputCanceled(env.OutputIndex) {
			s.emit(Event{Kind: EventTurnComplete, GenerationComplete: true})
		}

	case "agent_output_cancel":
		var pos map[string]any
		playedMs := 0
		hasPlayed := false
		now := s.now()
		s.trackMu.Lock()
		s.canceledIDs[env.OutputIndex] = true
		if o := s.findOutputLocked(env.OutputIndex); o != nil {
			o.canceled = true
			if !o.doneSent {
				playedSec := o.lastReportedSec
				durSec := o.durationSec(s.outputRate)
				if o.hasClientPlayed {
					playedSec = float64(o.clientPlayedMs) / 1000.0
				} else if !o.startedAt.IsZero() {
					playedSec = now.Sub(o.startedAt).Seconds()
				}
				if playedSec < 0 {
					playedSec = 0
				}
				if durSec > 0 && playedSec > durSec {
					playedSec = durSec
				}
				o.doneSent = true
				playedMs = int(playedSec * 1000)
				hasPlayed = true
				pos = map[string]any{
					"type":         "position",
					"output_index": o.outputIndex,
					"played_s":     playedSec,
					"done":         true,
				}
			}
			// Do not remove yet so agent_output_heard can tell whether agent_output_end already fired.
		}
		s.trackMu.Unlock()
		if pos != nil {
			_ = s.writeJSON(pos)
		}
		if env.Cause != "shutdown" && env.Cause != "app" {
			s.emit(Event{
				Kind:        EventInterrupted,
				PlayedMs:    playedMs,
				HasPlayedMs: hasPlayed,
			})
		}

	case "agent_output_heard":
		var emitTurnEnd bool
		s.trackMu.Lock()
		for i, o := range s.outputs {
			if o.outputIndex == env.OutputIndex {
				emitTurnEnd = !o.ended
				s.outputs = append(s.outputs[:i], s.outputs[i+1:]...)
				break
			}
		}
		delete(s.canceledIDs, env.OutputIndex)
		s.trackMu.Unlock()
		if emitTurnEnd {
			s.emit(Event{Kind: EventTurnComplete, GenerationComplete: false})
		}

	case "tool_call":
		args := map[string]any{}
		if strings.TrimSpace(env.Arguments) != "" {
			if err := json.Unmarshal([]byte(env.Arguments), &args); err != nil || args == nil {
				args = map[string]any{}
			}
		}
		s.emit(Event{
			Kind: EventToolCall,
			Calls: []ToolCall{{
				ID:   env.CallID,
				Name: env.Name,
				Args: args,
			}},
		})

	case "tool_cancel":
		if env.CallID != "" {
			s.emit(Event{
				Kind:      EventToolCallCancel,
				CancelIDs: []string{env.CallID},
			})
		}

	case "tool_start", "tool_pending", "tool_result", "event_recorded":
		// Informational lifecycle frames; client execution uses tool_call/tool_cancel.

	case "message_rejected", "user_text_rejected", "event_rejected", "state_rejected":
		var msg string
		if env.Message != nil {
			msg = *env.Message
		}
		s.emit(Event{
			Kind:  EventError,
			Err:   fmt.Errorf("soniox %s (%s): %s", env.Type, env.Reason, providersecret.Scrub(s.cfg.APIKey, msg)),
			Fatal: false,
		})

	case "interaction_ended":
		switch env.Reason {
		case "max_duration", "server_shutdown", "server_error":
			s.emit(Event{Kind: EventGoAway})
			return true
		case "client_stop":
			return true
		default:
			msg := env.Reason
			if env.Message != nil && *env.Message != "" {
				msg += ": " + *env.Message
			}
			s.emit(Event{
				Kind:  EventError,
				Err:   fmt.Errorf("soniox interaction ended (%s)", providersecret.Scrub(s.cfg.APIKey, msg)),
				Fatal: true,
			})
			return true
		}

	case "error":
		s.emit(Event{
			Kind:  EventError,
			Err:   formatSonioxError(s.cfg.APIKey, env),
			Fatal: true,
		})
		return true
	}
	return false
}

func (s *sonioxSession) findOutputLocked(outputIndex int) *sonioxOutputTracker {
	for _, o := range s.outputs {
		if o.outputIndex == outputIndex {
			return o
		}
	}
	return nil
}

func (s *sonioxSession) isOutputCanceled(outputIndex int) bool {
	s.trackMu.Lock()
	defer s.trackMu.Unlock()
	return s.canceledIDs[outputIndex]
}

func formatSonioxError(apiKey string, env *sonioxInbound) error {
	msg := providersecret.Scrub(apiKey, env.ErrorMessage)
	if len(env.ValidationErrors) > 0 {
		ve := env.ValidationErrors[0]
		if ve.Location != "" || ve.Message != "" {
			msg = fmt.Sprintf("%s (%s: %s)", msg, ve.Location, providersecret.Scrub(apiKey, ve.Message))
		}
	}
	return fmt.Errorf("llm/live: soniox error (%d %s): %s", env.ErrorCode, env.ErrorType, msg)
}

func cleanSonioxTimezone(tz string) string {
	tz = strings.TrimSpace(tz)
	if tz == "" || strings.EqualFold(tz, "Local") {
		return ""
	}
	return truncateRunes(tz, 64)
}

func clampSonioxDurationMs(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	ms := int(d.Milliseconds())
	if ms < sonioxMinDurationMs {
		return sonioxMinDurationMs
	}
	if ms > sonioxMaxDurationMs {
		return sonioxMaxDurationMs
	}
	return ms
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes])
}

func truncateHeadTailRunes(s string, maxRunes int) string {
	r := []rune(s)
	if maxRunes <= 0 || len(r) <= maxRunes {
		return s
	}
	sep := []rune("\n...\n")
	if maxRunes <= len(sep)+2 {
		return string(r[:maxRunes])
	}
	avail := maxRunes - len(sep)
	head := avail / 2
	tail := avail - head
	return string(r[:head]) + string(sep) + string(r[len(r)-tail:])
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// --- Soniox wire structs ----------------------------------------------------

type sonioxInbound struct {
	Type             string                  `json:"type"`
	InteractionID    string                  `json:"interaction_id"`
	InputFormat      string                  `json:"input_format"`
	InputSampleRate  *int                    `json:"input_sample_rate"`
	InputNumChannels *int                    `json:"input_num_channels"`
	OutputFormat     string                  `json:"output_format"`
	OutputSampleRate *int                    `json:"output_sample_rate"`
	Reason           string                  `json:"reason"`
	Message          *string                 `json:"message"`
	ErrorCode        int                     `json:"error_code"`
	ErrorType        string                  `json:"error_type"`
	ErrorMessage     string                  `json:"error_message"`
	ValidationErrors []sonioxValidationError `json:"validation_errors"`
	Final            string                  `json:"final"`
	Nonfinal         string                  `json:"nonfinal"`
	Text             string                  `json:"text"`
	Typed            bool                    `json:"typed"`
	OutputIndex      int                     `json:"output_index"`
	Audio            string                  `json:"audio"`
	Cause            string                  `json:"cause"`
	CallID           string                  `json:"call_id"`
	Name             string                  `json:"name"`
	Arguments        string                  `json:"arguments"`
}

type sonioxValidationError struct {
	ErrorType string `json:"error_type"`
	Location  string `json:"location"`
	Message   string `json:"message"`
}
