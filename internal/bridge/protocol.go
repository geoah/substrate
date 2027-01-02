package bridge

import (
	"context"
	"encoding/json"
	"time"
)

// ProtocolVersion is the current External Agent Protocol wire version.
const ProtocolVersion = 1

// Control ops sent from Substrate to the bridge over the WebSocket link.
const (
	OpInfo    = "info"
	OpStart   = "start"
	OpSend    = "send"
	OpStop    = "stop"
	OpRespond = "respond"
)

// Envelope bounds for sync and ephemeral live events.
const (
	MaxSyncThreads      = 100
	MaxSyncMessages     = 200
	MaxSyncInteractions = 100
	MaxSyncBodyBytes    = 4 << 20
	MaxEventsBatch      = 128
	MaxEventsBodyBytes  = 256 << 10
)

// Request is one server-to-bridge JSON control command.
type Request struct {
	ID      string          `json:"id"`
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Response is one bridge-to-server JSON control acknowledgement.
type Response struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}

// RPCError describes a failed control command.
type RPCError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" {
		return e.Code + ": " + e.Message
	}
	return e.Message
}

// Conn is the server's handle to a connected bridge WebSocket session.
type Conn interface {
	Call(ctx context.Context, op string, payload, out any) error
	Done() <-chan struct{}
	Close() error
}

// Model describes a model advertised by a bridge.
type Model struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Provider      string `json:"provider,omitempty"`
	ProviderLabel string `json:"providerLabel,omitempty"`
	Default       bool   `json:"default,omitempty"`
	Options       string `json:"options,omitempty"` // opaque JSON descriptor
}

// Mode describes an opaque session mode advertised by a bridge or target.
type Mode struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Default bool   `json:"default,omitempty"`
}

// Target describes one selectable repo/workspace/environment advertised by a bridge.
type Target struct {
	ExternalID       string `json:"externalId"`
	Label            string `json:"label"`
	EnvironmentLabel string `json:"environmentLabel,omitempty"`
	Repository       string `json:"repository,omitempty"`
	WorkspaceRoot    string `json:"workspaceRoot,omitempty"`
	DefaultBranch    string `json:"defaultBranch,omitempty"`
	DefaultMode      string `json:"defaultMode,omitempty"`
	DefaultModel     string `json:"defaultModel,omitempty"`
	Modes            []Mode `json:"modes,omitempty"`
	Pinned           bool   `json:"pinned,omitempty"`
}

// InfoResult is returned by OpInfo.
type InfoResult struct {
	ProtocolVersion int      `json:"protocolVersion"`
	Version         string   `json:"version,omitempty"`
	Harness         string   `json:"harness,omitempty"`
	Capabilities    []string `json:"capabilities,omitempty"`
	Models          []Model  `json:"models,omitempty"`
	Modes           []Mode   `json:"modes,omitempty"`
	Targets         []Target `json:"targets,omitempty"`
}

// CatalogPayload is sent by the bridge to POST /api/v1/bridges/catalog.
type CatalogPayload struct {
	ProtocolVersion int      `json:"protocolVersion"`
	BridgeVersion   string   `json:"bridgeVersion,omitempty"`
	Capabilities    []string `json:"capabilities,omitempty"`
	Models          []Model  `json:"models,omitempty"`
	Modes           []Mode   `json:"modes,omitempty"`
	Targets         []Target `json:"targets"`
}

// StartCommand asks the bridge to start a new session in targetExternalId.
// The bridge must return a fast acknowledgement; transcripts arrive via sync.
type StartCommand struct {
	SubstrateThreadID string         `json:"substrateThreadId"`
	ClientRequestID   string         `json:"clientRequestId"`
	MessageID         string         `json:"messageId"`
	TargetExternalID  string         `json:"targetExternalId"`
	Message           string         `json:"message"`
	Model             string         `json:"model,omitempty"`
	Mode              string         `json:"mode,omitempty"`
	Options           map[string]any `json:"options,omitempty"`
	Title             string         `json:"title,omitempty"`
}

// StartResult acknowledges OpStart.
type StartResult struct {
	ExternalSessionID string `json:"externalSessionId"`
	URL               string `json:"url,omitempty"`
	Branch            string `json:"branch,omitempty"`
	Workspace         string `json:"workspace,omitempty"`
	Provider          string `json:"provider,omitempty"`
	Model             string `json:"model,omitempty"`
	Status            string `json:"status,omitempty"`
}

// SendCommand asks the bridge to deliver a message into an existing session.
type SendCommand struct {
	SubstrateThreadID string `json:"substrateThreadId"`
	ExternalSessionID string `json:"externalSessionId"`
	ClientRequestID   string `json:"clientRequestId"`
	MessageID         string `json:"messageId"`
	Message           string `json:"message"`
	RepliesTo         string `json:"repliesTo,omitempty"` // externalRequestId when answering in words
}

// SendResult acknowledges OpSend.
type SendResult struct {
	Accepted          bool   `json:"accepted"`
	Status            string `json:"status,omitempty"`
	ExternalMessageID string `json:"externalMessageId,omitempty"`
}

// StopCommand asks the bridge to interrupt the active run in a session.
type StopCommand struct {
	ExternalSessionID string `json:"externalSessionId"`
	Reason            string `json:"reason,omitempty"`
}

// StopResult acknowledges OpStop.
type StopResult struct {
	Stopped bool   `json:"stopped"`
	Status  string `json:"status,omitempty"`
}

// InteractionAnswer mirrors Substrate's llm/interaction answer item shape.
type InteractionAnswer struct {
	Question string   `json:"question"`
	Selected []string `json:"selected"`
}

// RespondCommand forwards an owner's interaction resolution to the bridge.
type RespondCommand struct {
	ExternalSessionID string              `json:"externalSessionId"`
	ExternalRequestID string              `json:"externalRequestId"`
	State             string              `json:"state"` // answered or dismissed
	Answers           []InteractionAnswer `json:"answers,omitempty"`
}

// RespondResult acknowledges OpRespond.
type RespondResult struct {
	OK              bool `json:"ok"`
	AlreadyResolved bool `json:"alreadyResolved,omitempty"`
}

// Waiting describes a non-interaction external wait state (e.g. approval).
type Waiting struct {
	Kind  string `json:"kind"` // question, approval, other
	Label string `json:"label,omitempty"`
}

// SyncThread represents one root, fork, or subagent thread in /bridges/sync.
type SyncThread struct {
	SubstrateThreadID string     `json:"substrateThreadId,omitempty"`
	ExternalSessionID string     `json:"externalSessionId"`
	ParentSessionID   string     `json:"parentSessionId,omitempty"`
	TargetExternalID  string     `json:"targetExternalId,omitempty"`
	Relationship      string     `json:"relationship,omitempty"` // root, subagent, fork
	Subject           string     `json:"subject,omitempty"`
	Provider          string     `json:"provider,omitempty"`
	Model             string     `json:"model,omitempty"`
	Status            string     `json:"status"` // running, ok, error, stopped
	Cause             string     `json:"cause,omitempty"`
	Reason            string     `json:"reason,omitempty"`
	LastReply         string     `json:"lastReply,omitempty"`
	URL               string     `json:"url,omitempty"`
	Branch            string     `json:"branch,omitempty"`
	Workspace         string     `json:"workspace,omitempty"`
	Waiting           *Waiting   `json:"waiting,omitempty"`
	StartedAt         *time.Time `json:"startedAt,omitempty"`
	FinishedAt        *time.Time `json:"finishedAt,omitempty"`
	SettledAt         *time.Time `json:"settledAt,omitempty"`
	Origin            string     `json:"origin,omitempty"`   // substrate or external
	Metadata          string     `json:"metadata,omitempty"` // opaque JSON string
	Digest            string     `json:"digest,omitempty"`
}

// ToolLine describes a human-readable summary of a tool or subagent call.
type ToolLine struct {
	Icon   string `json:"icon,omitempty"`
	Action string `json:"action,omitempty"`
	Doing  string `json:"doing,omitempty"`
	Done   string `json:"done,omitempty"`
}

// ToolCall mirrors one entry in llm/message.toolCalls.
type ToolCall struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Callable  string    `json:"callable,omitempty"`
	Arguments string    `json:"arguments,omitempty"`
	Line      *ToolLine `json:"line,omitempty"`
}

// JobMeta mirrors llm/message.job for background/subagent tool rows.
type JobMeta struct {
	State      string     `json:"state,omitempty"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// SyncMessage represents one settled (or checkpointed) message in /bridges/sync.
// Substrate assigns the monotonic `turn` ordinal once per (threadId, externalItemId).
type SyncMessage struct {
	ExternalSessionID string     `json:"externalSessionId"`
	ExternalItemID    string     `json:"externalItemId"`
	SubstrateMsgID    string     `json:"substrateMessageId,omitempty"`
	Role              string     `json:"role"` // user, assistant, tool, system
	Content           string     `json:"content,omitempty"`
	Reasoning         string     `json:"reasoning,omitempty"`
	ToolCalls         []ToolCall `json:"toolCalls,omitempty"`
	ToolCallID        string     `json:"toolCallId,omitempty"`
	Name              string     `json:"name,omitempty"`
	Callable          string     `json:"callable,omitempty"`
	OK                *bool      `json:"ok,omitempty"`
	ChildSessionID    string     `json:"childSessionId,omitempty"`
	Job               *JobMeta   `json:"job,omitempty"`
	CutBy             string     `json:"cutBy,omitempty"`
	CreatedAt         *time.Time `json:"createdAt,omitempty"`
	Digest            string     `json:"digest,omitempty"`
	// Author distinguishes human vs agent-authored user-role messages.
	Author string `json:"author,omitempty"`
}

// InteractionOption mirrors one option in llm/interaction.questions[].options[].
type InteractionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
}

// InteractionQuestion mirrors one question in llm/interaction.questions[].
type InteractionQuestion struct {
	ID      string              `json:"id"`
	Prompt  string              `json:"prompt"`
	Multi   bool                `json:"multi,omitempty"`
	Options []InteractionOption `json:"options,omitempty"`
}

// SyncInteraction represents one harness-originated question batch.
type SyncInteraction struct {
	ExternalSessionID string                `json:"externalSessionId"`
	ExternalRequestID string                `json:"externalRequestId"`
	State             string                `json:"state"` // pending, answered, dismissed
	Questions         []InteractionQuestion `json:"questions"`
	Answers           []InteractionAnswer   `json:"answers,omitempty"`
	CreatedAt         *time.Time            `json:"createdAt,omitempty"`
}

// SyncPayload is sent by the bridge to POST /api/v1/bridges/sync.
type SyncPayload struct {
	Backfill         bool              `json:"backfill,omitempty"`
	ActiveSessionIDs *[]string         `json:"activeSessionIds,omitempty"`
	Threads          []SyncThread      `json:"threads,omitempty"`
	Messages         []SyncMessage     `json:"messages,omitempty"`
	Interactions     []SyncInteraction `json:"interactions,omitempty"`
}

// ThreadMapping maps a harness session id to its Substrate llm/thread id.
type ThreadMapping struct {
	ExternalSessionID string `json:"externalSessionId"`
	ThreadID          string `json:"threadId"`
}

// SyncResult is returned by POST /api/v1/bridges/sync.
type SyncResult struct {
	Accepted int             `json:"accepted"`
	Skipped  int             `json:"skipped"`
	Settled  int             `json:"settled,omitempty"`
	Mappings []ThreadMapping `json:"mappings,omitempty"`
}

// EventKind enumerates ephemeral live events forwarded to turnHub.
const (
	EventDelta     = "delta"
	EventReasoning = "reasoning"
	EventToolStart = "toolStart"
	EventToolEnd   = "toolEnd"
	EventStatus    = "status"
	EventDone      = "done"
	EventError     = "error"
)

// LiveEvent is one ephemeral event in POST /api/v1/bridges/events.
type LiveEvent struct {
	Seq      int64     `json:"seq"`
	Kind     string    `json:"kind"`
	Turn     int       `json:"turn,omitempty"`
	At       int       `json:"at,omitempty"`
	Text     string    `json:"text,omitempty"`
	ID       string    `json:"id,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Callable string    `json:"callable,omitempty"`
	Args     string    `json:"args,omitempty"`
	Line     *ToolLine `json:"line,omitempty"`
	OK       *bool     `json:"ok,omitempty"`
	Output   string    `json:"output,omitempty"`
	Status   string    `json:"status,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Error    string    `json:"error,omitempty"`
	Code     string    `json:"code,omitempty"`
	Cause    string    `json:"cause,omitempty"`
}

// EventsPayload pushes ephemeral events for one active external run.
type EventsPayload struct {
	ExternalSessionID string      `json:"externalSessionId"`
	RunID             string      `json:"runId"`
	Events            []LiveEvent `json:"events"`
}
