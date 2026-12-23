package substrate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// SlotVoice is the allowance slot operator-paid live bidirectional voice
// sessions reserve and settle against.
const SlotVoice = "voice"

// Voice wire protocol names matching llm/provider.liveWire.
const (
	VoiceWireGeminiLive     = "geminilive"
	VoiceWireSonioxOmnio    = "sonioxomnio"
	VoiceWireOpenAIRealtime = "openairealtime"
	VoiceWireOpenAILive     = "openailive"
)

// Binary voice WebSocket frame codec bytes ([1B kind][4B uint32 BE epoch][payload]).
const (
	FrameKindPCM16 byte = 0x01
	FrameKindADPCM byte = 0x02

	voiceFrameHeaderLen = 5
)

// EncodeVoiceFrame serializes one binary voice audio frame with its epoch fence.
func EncodeVoiceFrame(kind byte, epoch uint32, payload []byte) []byte {
	frame := make([]byte, voiceFrameHeaderLen+len(payload))
	frame[0] = kind
	binary.BigEndian.PutUint32(frame[1:voiceFrameHeaderLen], epoch)
	copy(frame[voiceFrameHeaderLen:], payload)
	return frame
}

// DecodeVoiceFrame validates and slices one binary voice audio frame.
func DecodeVoiceFrame(frame []byte) (kind byte, epoch uint32, payload []byte, err error) {
	if len(frame) < voiceFrameHeaderLen {
		return 0, 0, nil, fmt.Errorf("%w: binary voice frame too short (%d bytes)", ErrValidation, len(frame))
	}
	kind = frame[0]
	switch kind {
	case FrameKindPCM16, FrameKindADPCM:
	default:
		return 0, 0, nil, fmt.Errorf("%w: unknown binary voice frame codec 0x%02x", ErrValidation, kind)
	}
	epoch = binary.BigEndian.Uint32(frame[1:voiceFrameHeaderLen])
	return kind, epoch, frame[voiceFrameHeaderLen:], nil
}

// VoiceServerFrame is one outbound frame emitted by an active VoiceSession:
// either an epoch-fenced binary audio packet or a marshaled JSON control object.
type VoiceServerFrame struct {
	Binary  bool
	Codec   byte
	Epoch   uint32
	Payload []byte
	JSON    []byte
}

// VoiceSession is a bidirectional live audio+control session opened on a
// repository dataset.
type VoiceSession interface {
	Ready() VoiceSessionReady
	SendAudio(codec byte, payload []byte) error
	SendControl(msg map[string]any) error
	Events() <-chan VoiceServerFrame
	Close() error
}

// ErrVoiceSessionClosed reports writes sent after a VoiceSession has closed.
var ErrVoiceSessionClosed = errors.New("voice session closed")

// VoiceCapabilities is answered by `GET /api/v1/voice`: which voice-capable
// agents exist, whether their live provider key resolves (owner or operator),
// the live-capable providers configured in the repository, and the runtime
// defaults for opening a live session.
type VoiceCapabilities struct {
	Agents    []VoiceAgentCapability    `json:"agents"`
	Providers []VoiceProviderCapability `json:"providers,omitempty"`
}

// VoiceProviderCapability describes one configured live-voice provider row.
type VoiceProviderCapability struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Wire         string   `json:"wire"`
	DefaultModel string   `json:"defaultModel,omitempty"`
	DefaultVoice string   `json:"defaultVoice,omitempty"`
	Models       []string `json:"models,omitempty"`
	// Voices are the voice names the wire is known to take, default first;
	// absent means the wire publishes no list.
	Voices  []string `json:"voices,omitempty"`
	Source  string   `json:"source"`
	Ready   bool     `json:"ready"`
	Problem string   `json:"problem,omitempty"`
}

// VoiceAgentCapability describes one voice-capable agent.
type VoiceAgentCapability struct {
	Agent              string `json:"agent"`
	Name               string `json:"name"`
	Provider           string `json:"provider"`
	Wire               string `json:"wire,omitempty"`
	Model              string `json:"model"`
	Voice              string `json:"voice"`
	Mode               string `json:"mode"`
	Source             string `json:"source"`
	Ready              bool   `json:"ready"`
	Problem            string `json:"problem,omitempty"`
	IdleTimeoutSeconds int    `json:"idleTimeoutSeconds"`
	MaxSessionSeconds  int    `json:"maxSessionSeconds"`
	Proactive          bool   `json:"proactive"`
	StoreAudio         bool   `json:"storeAudio"`
}

// VoiceTicket is a single-use short-lived WebSocket authentication ticket
// returned by `POST /api/v1/voice/tickets` so browser clients do not put bearer
// secrets into WebSocket query parameters.
type VoiceTicket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// VoiceClientTool is an ephemeral capability advertised by the connected voice
// client in `session.start`.
type VoiceClientTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// VoiceSessionRequest is sent in the first JSON frame (`session.start`) on
// `GET /api/v1/substrate.reamde.dev/core/agent/{name}/voice` or when dialing
// OpenVoiceSession programmatically.
type VoiceSessionRequest struct {
	// Unsolicited speech requires both the agent's permission and the
	// listening device's opt-in for this connection.
	ProactiveSpeech bool              `json:"proactiveSpeech,omitempty"`
	ThreadID        string            `json:"threadId,omitempty"`
	NewThread       bool              `json:"newThread,omitempty"`
	Environment     string            `json:"environment,omitempty"`
	Timezone        string            `json:"timezone,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	Model           string            `json:"model,omitempty"`
	Voice           string            `json:"voice,omitempty"`
	Codec           string            `json:"codec,omitempty"`
	DeviceID        string            `json:"deviceId,omitempty"`
	ClientTools     []VoiceClientTool `json:"clientTools,omitempty"`
	Context         map[string]any    `json:"context,omitempty"`
}

// VoiceSessionReady is emitted by the server as `session.ready` once the
// daily/requested thread is opened and the upstream live session is ready.
type VoiceSessionReady struct {
	Proactive       bool   `json:"proactive"`
	ProactiveSpeech bool   `json:"proactiveSpeech"`
	SessionID       string `json:"sessionId"`
	ThreadID        string `json:"threadId"`
	Agent           string `json:"agent"`
	Provider        string `json:"provider,omitempty"`
	Wire            string `json:"wire,omitempty"`
	Model           string `json:"model,omitempty"`
	Voice           string `json:"voice"`
	Codec           string `json:"codec"`
	SampleRateIn    int    `json:"sampleRateIn"`
	SampleRateOut   int    `json:"sampleRateOut"`
	Resumed         bool   `json:"resumed"`
}

// VoiceControlEvent is delivered on idle `GET /api/v1/voice/control` sockets
// and active voice sessions when an approval, interaction, or background job
// asks for the owner's attention.
type VoiceControlEvent struct {
	Type     string    `json:"type"`
	Kind     string    `json:"kind,omitempty"`
	ID       string    `json:"id,omitempty"`
	Version  int64     `json:"version,omitempty"`
	ThreadID string    `json:"threadId,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Summary  string    `json:"summary"`
	Urgency  string    `json:"urgency,omitempty"`
	At       time.Time `json:"at"`
}
