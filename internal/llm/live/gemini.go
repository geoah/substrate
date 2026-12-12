package live

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

type geminiSession struct {
	conn       *websocket.Conn
	cfg        Config
	events     chan Event
	writeMu    sync.Mutex
	closeOnce  sync.Once
	done       chan struct{}
	inputRate  int
	outputRate int
}

func dialGemini(ctx context.Context, cfg Config) (*geminiSession, error) {
	endpoint := strings.TrimSpace(cfg.BaseURL)
	if endpoint == "" {
		endpoint = DefaultGeminiLiveURL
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
		// Pass credential in header so URL logs never leak the secret.
		headers.Set("x-goog-api-key", cfg.APIKey)
	}
	for k, v := range cfg.Headers {
		headers.Set(k, v)
	}
	conn, resp, err := dialer.DialContext(ctx, endpoint, headers)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, fmt.Errorf("llm/live: dial gemini: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
	}
	s := &geminiSession{
		conn:       conn,
		cfg:        cfg,
		events:     make(chan Event, 128),
		done:       make(chan struct{}),
		inputRate:  cfg.InputSampleRate,
		outputRate: cfg.OutputSampleRate,
	}
	// Opt in only when a complete history frame follows setup. Otherwise
	// Gemini waits for history instead of processing the first audio packet.
	history := geminiHistory(cfg)
	initialHistory := len(history) > 0 && s.usesRealtimeText()
	if err := s.sendSetup(initialHistory); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("llm/live: send gemini setup: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
	}
	if err := s.awaitSetupComplete(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if len(history) > 0 {
		if err := s.writeJSON(map[string]any{"clientContent": map[string]any{
			"turns": history, "turnComplete": initialHistory,
		}}); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("llm/live: seed gemini history: %s", providersecret.Scrub(cfg.APIKey, err.Error()))
		}
	}
	go s.readLoop()
	return s, nil
}

func (s *geminiSession) writeJSON(v any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteJSON(v)
}

func (s *geminiSession) sendSetup(initialHistory bool) error {
	voiceName := strings.TrimSpace(s.cfg.Voice)
	if voiceName == "" {
		voiceName = "Aoede"
	}
	setup := map[string]any{
		"model": normalizeGeminiModel(s.cfg.Model),
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig": map[string]any{
				"voiceConfig": map[string]any{
					"prebuiltVoiceConfig": map[string]any{
						"voiceName": voiceName,
					},
				},
			},
		},
		"inputAudioTranscription":  map[string]any{},
		"outputAudioTranscription": map[string]any{},
		"contextWindowCompression": map[string]any{
			"slidingWindow": map[string]any{},
		},
	}
	if setup["model"] == "models/"+DefaultGeminiModel {
		setup["realtimeInputConfig"] = map[string]any{
			"activityHandling":           "START_OF_ACTIVITY_INTERRUPTS",
			"automaticActivityDetection": map[string]any{"silenceDurationMs": 400, "prefixPaddingMs": 120},
		}
	}
	if initialHistory {
		setup["historyConfig"] = map[string]any{"initialHistoryInClientContent": true}
	}
	if s.cfg.ResumeHandle != "" {
		setup["sessionResumption"] = map[string]any{"handle": s.cfg.ResumeHandle}
	} else {
		setup["sessionResumption"] = map[string]any{}
	}
	if strings.TrimSpace(s.cfg.SystemPrompt) != "" {
		setup["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": s.cfg.SystemPrompt}},
		}
	}
	if len(s.cfg.Tools) > 0 {
		decls := make([]map[string]any, 0, len(s.cfg.Tools))
		for _, t := range s.cfg.Tools {
			decl := map[string]any{
				"name":        t.Name,
				"description": t.Description,
			}
			if len(t.Parameters) > 0 {
				decl["parameters"] = t.Parameters
			}
			if t.NonBlocking {
				decl["behavior"] = "NON_BLOCKING"
			}
			decls = append(decls, decl)
		}
		setup["tools"] = []map[string]any{
			{"functionDeclarations": decls},
		}
	}
	return s.writeJSON(map[string]any{"setup": setup})
}

func (s *geminiSession) awaitSetupComplete(ctx context.Context) error {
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
			return fmt.Errorf("llm/live: await gemini setupComplete: %s", providersecret.Scrub(s.cfg.APIKey, err.Error()))
		}
		var env geminiInbound
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if env.Error != nil {
			return fmt.Errorf("llm/live: gemini setup error (%d %s): %s",
				env.Error.Code, env.Error.Status, providersecret.Scrub(s.cfg.APIKey, env.Error.Message))
		}
		if env.SetupComplete != nil {
			_ = s.conn.SetReadDeadline(time.Time{})
			s.emit(Event{Kind: EventReady, ResumeHandle: s.cfg.ResumeHandle})
			return nil
		}
	}
}

func geminiHistory(cfg Config) []map[string]any {
	if cfg.ResumeHandle != "" {
		return nil
	}
	turns := make([]map[string]any, 0, len(cfg.History))
	for _, h := range cfg.History {
		role := "user"
		if h.Role == "assistant" || h.Role == "model" {
			role = "model"
		}
		if strings.TrimSpace(h.Text) == "" {
			continue
		}
		turns = append(turns, map[string]any{
			"role":  role,
			"parts": []map[string]any{{"text": h.Text}},
		})
	}
	return turns
}

func (s *geminiSession) SendAudio(ctx context.Context, pcm16 []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(pcm16) == 0 {
		return nil
	}
	return s.writeJSON(map[string]any{
		"realtimeInput": map[string]any{
			"audio": map[string]any{
				"mimeType": fmt.Sprintf("audio/pcm;rate=%d", s.inputRate),
				"data":     base64.StdEncoding.EncodeToString(pcm16),
			},
		},
	})
}

func (s *geminiSession) SendAudioEnd(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.writeJSON(map[string]any{
		"realtimeInput": map[string]any{
			"audioStreamEnd": true,
		},
	})
}

func (s *geminiSession) usesRealtimeText() bool {
	return normalizeGeminiModel(s.cfg.Model) == "models/"+DefaultGeminiModel
}

func (s *geminiSession) SendText(ctx context.Context, text string, turnComplete bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Once initial history closes, a typed turn belongs on the same
	// realtime stream as the microphone. Keep the explicit partial-turn
	// contract for callers that are still assembling context.
	if turnComplete && s.usesRealtimeText() {
		return s.writeJSON(map[string]any{"realtimeInput": map[string]any{"text": text}})
	}
	return s.writeJSON(map[string]any{
		"clientContent": map[string]any{
			"turns": []map[string]any{{
				"role":  "user",
				"parts": []map[string]any{{"text": text}},
			}},
			"turnComplete": turnComplete,
		},
	})
}

func (s *geminiSession) SendToolResponse(ctx context.Context, resp ToolResponse) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	fnResp := map[string]any{
		"id":       resp.CallID,
		"name":     resp.Name,
		"response": resp.Output,
	}
	if resp.Scheduling != "" {
		fnResp["scheduling"] = string(resp.Scheduling)
	}
	return s.writeJSON(map[string]any{
		"toolResponse": map[string]any{
			"functionResponses": []map[string]any{fnResp},
		},
	})
}

func (s *geminiSession) Events() <-chan Event {
	return s.events
}

func (s *geminiSession) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		close(s.done)
		s.writeMu.Lock()
		_ = s.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		s.writeMu.Unlock()
		closeErr = s.conn.Close()
	})
	return closeErr
}

func (s *geminiSession) emit(ev Event) {
	select {
	case s.events <- ev:
	case <-s.done:
	}
}

func (s *geminiSession) readLoop() {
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
		var env geminiInbound
		if err := json.Unmarshal(data, &env); err != nil {
			s.emit(Event{Kind: EventError, Err: fmt.Errorf("decode gemini message: %w", err)})
			continue
		}
		s.dispatchInbound(&env)
	}
}

func (s *geminiSession) dispatchInbound(env *geminiInbound) {
	if env.Error != nil {
		s.emit(Event{
			Kind:  EventError,
			Err:   fmt.Errorf("gemini error (%d %s): %s", env.Error.Code, env.Error.Status, providersecret.Scrub(s.cfg.APIKey, env.Error.Message)),
			Fatal: env.Error.Code >= 400 && env.Error.Code < 500,
		})
	}
	if env.ServerContent != nil {
		sc := env.ServerContent
		if sc.Interrupted {
			s.emit(Event{Kind: EventInterrupted})
		}
		if sc.InputTranscription != nil && (sc.InputTranscription.Text != "" || sc.InputTranscription.Finished) {
			s.emit(Event{Kind: EventInputTranscript, Text: sc.InputTranscription.Text, Final: sc.InputTranscription.Finished})
		}
		if sc.ModelTurn != nil {
			for _, part := range sc.ModelTurn.Parts {
				if part.InlineData != nil && part.InlineData.Data != "" && strings.HasPrefix(part.InlineData.MimeType, "audio/") {
					raw, err := base64.StdEncoding.DecodeString(part.InlineData.Data)
					if err == nil && len(raw) > 0 {
						s.emit(Event{Kind: EventAudioOut, PCM: raw, SampleRate: s.outputRate})
					}
				}
			}
		}
		if sc.OutputTranscription != nil && sc.OutputTranscription.Text != "" {
			s.emit(Event{Kind: EventOutputTranscript, Text: sc.OutputTranscription.Text, Final: sc.OutputTranscription.Finished})
		}
		// Generation can finish before the last transcript and playback boundary.
		if sc.TurnComplete {
			s.emit(Event{Kind: EventTurnComplete, GenerationComplete: sc.GenerationComplete})
		}
	}
	if env.ToolCall != nil && len(env.ToolCall.FunctionCalls) > 0 {
		calls := make([]ToolCall, 0, len(env.ToolCall.FunctionCalls))
		for _, fc := range env.ToolCall.FunctionCalls {
			calls = append(calls, ToolCall{ID: fc.ID, Name: fc.Name, Args: fc.Args})
		}
		s.emit(Event{Kind: EventToolCall, Calls: calls})
	}
	if env.ToolCallCancellation != nil && len(env.ToolCallCancellation.IDs) > 0 {
		s.emit(Event{Kind: EventToolCallCancel, CancelIDs: env.ToolCallCancellation.IDs})
	}
	if env.SessionResumptionUpdate != nil && env.SessionResumptionUpdate.NewHandle != "" {
		s.emit(Event{
			Kind:         EventSessionResumption,
			ResumeHandle: env.SessionResumptionUpdate.NewHandle,
			Resumable:    env.SessionResumptionUpdate.Resumable,
		})
	}
	if env.GoAway != nil {
		s.emit(Event{Kind: EventGoAway, TimeLeft: parseGeminiDuration(env.GoAway.TimeLeft)})
	}
	if env.UsageMetadata != nil {
		u := &Usage{
			InputTokens:  env.UsageMetadata.PromptTokenCount,
			OutputTokens: env.UsageMetadata.ResponseTokenCount,
			TotalTokens:  env.UsageMetadata.TotalTokenCount,
		}
		for _, d := range env.UsageMetadata.PromptTokensDetails {
			if strings.EqualFold(d.Modality, "AUDIO") {
				u.InputAudioTokens += d.TokenCount
			}
		}
		for _, d := range env.UsageMetadata.ResponseTokensDetails {
			if strings.EqualFold(d.Modality, "AUDIO") {
				u.OutputAudioTokens += d.TokenCount
			}
		}
		s.emit(Event{Kind: EventUsage, Usage: u})
	}
}

func parseGeminiDuration(s string) time.Duration {
	if s == "" {
		return 0
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d
	}
	if strings.HasSuffix(s, "s") {
		if sec, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64); err == nil {
			return time.Duration(sec * float64(time.Second))
		}
	}
	return 0
}

// --- Gemini wire structs ----------------------------------------------------

type geminiInbound struct {
	SetupComplete           map[string]any           `json:"setupComplete"`
	ServerContent           *geminiServerContent     `json:"serverContent"`
	ToolCall                *geminiToolCall          `json:"toolCall"`
	ToolCallCancellation    *geminiToolCancel        `json:"toolCallCancellation"`
	UsageMetadata           *geminiUsageMetadata     `json:"usageMetadata"`
	SessionResumptionUpdate *geminiSessionResumption `json:"sessionResumptionUpdate"`
	GoAway                  *geminiGoAway            `json:"goAway"`
	Error                   *geminiError             `json:"error"`
}

type geminiServerContent struct {
	ModelTurn           *geminiModelTurn     `json:"modelTurn"`
	InputTranscription  *geminiTranscription `json:"inputTranscription"`
	OutputTranscription *geminiTranscription `json:"outputTranscription"`
	Interrupted         bool                 `json:"interrupted"`
	TurnComplete        bool                 `json:"turnComplete"`
	GenerationComplete  bool                 `json:"generationComplete"`
}

type geminiModelTurn struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text       string            `json:"text"`
	InlineData *geminiInlineData `json:"inlineData"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiTranscription struct {
	Text     string `json:"text"`
	Finished bool   `json:"finished"`
}

type geminiToolCall struct {
	FunctionCalls []struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"functionCalls"`
}

type geminiToolCancel struct {
	IDs []string `json:"ids"`
}

type geminiSessionResumption struct {
	NewHandle string `json:"newHandle"`
	Resumable bool   `json:"resumable"`
}

type geminiGoAway struct {
	TimeLeft string `json:"timeLeft"`
}

type geminiUsageMetadata struct {
	PromptTokenCount      int                   `json:"promptTokenCount"`
	ResponseTokenCount    int                   `json:"responseTokenCount"`
	TotalTokenCount       int                   `json:"totalTokenCount"`
	PromptTokensDetails   []geminiModalityCount `json:"promptTokensDetails"`
	ResponseTokensDetails []geminiModalityCount `json:"responseTokensDetails"`
}

type geminiModalityCount struct {
	Modality   string `json:"modality"`
	TokenCount int    `json:"tokenCount"`
}

type geminiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}
