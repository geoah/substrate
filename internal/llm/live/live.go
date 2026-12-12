// Package live implements provider-neutral bidirectional realtime voice
// sessions (Gemini Live, OpenAI Realtime). Like internal/llm, it is a pure
// protocol package with zero database or engine dependencies.
package live

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// Wire names the realtime bidirectional audio wire protocol.
type Wire string

const (
	WireGeminiLive     Wire = "geminilive"
	WireOpenAIRealtime Wire = "openairealtime"

	DefaultGeminiModel   = "gemini-4-live"
	DefaultGeminiLiveURL = "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"
)

// Scheduling controls when the live model integrates an asynchronous
// NON_BLOCKING tool response into speech.
type Scheduling string

const (
	ScheduleSilent    Scheduling = "SILENT"
	ScheduleWhenIdle  Scheduling = "WHEN_IDLE"
	ScheduleInterrupt Scheduling = "INTERRUPT"
)

// ToolDecl describes one function exposed directly to the live voice model.
type ToolDecl struct {
	Name        string
	Description string
	Parameters  map[string]any
	NonBlocking bool
}

// HistoryTurn seeds the live session with prior conversation turns.
type HistoryTurn struct {
	Role string // "user" or "model" / "assistant"
	Text string
}

// Config configures a Dial call to a live voice endpoint.
type Config struct {
	Wire             Wire
	BaseURL          string
	APIKey           string
	Model            string
	Voice            string
	SystemPrompt     string
	Tools            []ToolDecl
	History          []HistoryTurn
	InputSampleRate  int
	OutputSampleRate int
	ResumeHandle     string
	Headers          map[string]string
	Dialer           *websocket.Dialer
}

// ToolCall is one function invocation requested by the live model.
type ToolCall struct {
	ID   string
	Name string
	Args map[string]any
}

// ToolResponse returns the result of executing one live ToolCall.
type ToolResponse struct {
	CallID     string
	Name       string
	Output     map[string]any
	Scheduling Scheduling
}

// Usage reports token accounting emitted by the live provider.
type Usage struct {
	InputTokens       int
	OutputTokens      int
	InputAudioTokens  int
	OutputAudioTokens int
	TotalTokens       int
}

// EventKind identifies one event received from a live session.
type EventKind int

const (
	EventReady EventKind = iota + 1
	EventAudioOut
	EventInputTranscript
	EventOutputTranscript
	EventTurnComplete
	EventInterrupted
	EventToolCall
	EventToolCallCancel
	EventUsage
	EventSessionResumption
	EventGoAway
	EventError
)

// Event carries one decoded message from an upstream live session.
type Event struct {
	Kind               EventKind
	PCM                []byte
	SampleRate         int
	Text               string
	Final              bool
	GenerationComplete bool
	Calls              []ToolCall
	CancelIDs          []string
	Usage              *Usage
	ResumeHandle       string
	Resumable          bool
	TimeLeft           time.Duration
	Err                error
	Fatal              bool
}

// Session is a bidirectional live audio/control conversation with a provider.
type Session interface {
	SendAudio(ctx context.Context, pcm16 []byte) error
	SendAudioEnd(ctx context.Context) error
	SendText(ctx context.Context, text string, turnComplete bool) error
	SendToolResponse(ctx context.Context, resp ToolResponse) error
	Events() <-chan Event
	Close() error
}

// Dial connects to the upstream live voice WebSocket endpoint for cfg.Wire.
func Dial(ctx context.Context, cfg Config) (Session, error) {
	if cfg.InputSampleRate <= 0 {
		cfg.InputSampleRate = 16000
	}
	if cfg.OutputSampleRate <= 0 {
		cfg.OutputSampleRate = 24000
	}
	switch cfg.Wire {
	case WireGeminiLive:
		return dialGemini(ctx, cfg)
	case WireOpenAIRealtime:
		return nil, fmt.Errorf("llm/live: wire %q is declared for future use; only %q is implemented in this build", cfg.Wire, WireGeminiLive)
	default:
		return nil, fmt.Errorf("llm/live: unknown wire %q", cfg.Wire)
	}
}

// DialFactory connects a live session; overridden in tests with a fake upstream.
type DialFactory func(ctx context.Context, cfg Config) (Session, error)

// normalizeGeminiModel ensures a bare model id carries the `models/` prefix
// expected by BidiGenerateContent, and upgrades the retired preview name.
func normalizeGeminiModel(model string) string {
	model = strings.TrimSpace(model)
	switch model {
	case "":
		return "models/" + DefaultGeminiModel
	case "gemini-2.5-flash-native-audio-preview", "models/gemini-2.5-flash-native-audio-preview":
		return "models/gemini-2.5-flash-native-audio-latest"
	}
	if strings.HasPrefix(model, "models/") {
		return model
	}
	return "models/" + model
}
