package substrate

// The agent loop's wire shapes: what the call API returns
// and what the chat stream carries. Conversation state itself is llm/thread +
// llm/message RECORDS in substrate.reamde.dev/llm — these types are only the live
// transport around one invocation.
//
// EXPERIMENTAL (StabilityExperimental, stability.go). The agent kind, the
// agent-loop vocabulary (llm/provider, llm/thread, llm/message) and the agent
// call and chat routes may change or go in any release. That is a weaker
// promise than the one the features discovery labels stable or beta carry,
// and the `agents` entry of that list (internal/api/features.go) is where a
// client reads it. Everything an agent does is layerable over the
// function+trigger+effect core, so the loop is shipped host-side for the
// streaming path and is the first thing that would be dropped.

import "time"

// WorkspaceCloseResult confirms the worker discarded the private draft.
type WorkspaceCloseResult struct {
	Discarded bool `json:"discarded"`
}

// AgentResult is one settled agent invocation: the final reply, the thread
// that recorded it, and the rolled-up tally (sub-agents included).
type AgentResult struct {
	AllowanceLimit
	// Reply is the assistant's final tool-free turn, possibly partial or empty.
	Reply string `json:"reply"`
	// CutBy matches the final reply's assistant row (length, filter or
	// stop). A visible partial reply can have status ok. An earlier tool
	// call's stop reason never describes the final reply.
	CutBy string `json:"cutBy,omitempty"`
	// Thread is the root thread record's id.
	Thread string `json:"thread"`
	// Status is ok, overbudget, error or stopped: the thread row's settled
	// status. A chat turn a client stopped, or one a server shutdown ended,
	// settles stopped.
	Status string `json:"status"`
	// Reason describes why a run did not finish.
	Reason string `json:"reason,omitempty"`
	// Cause is the thread row's settled cause (AgentCauses, decision 0315).
	// A client acts on it and shows Reason under details. Absent on an ok run.
	Cause string `json:"cause,omitempty"`
	// RetryAfter is the whole seconds a provider asked to wait, where the
	// cause is one that names a wait.
	RetryAfter int `json:"retryAfter,omitempty"`
	// Continues says the run ended before its work did and the work goes on by
	// itself: the thread's next run starts without a message or a continue
	// (decision 0346).
	Continues bool `json:"continues,omitempty"`
	// Effects counts the writes the run applied, tool calls included;
	// EffectsByAction breaks the count down for the run ledger (root only).
	Effects         int            `json:"effects"`
	EffectsByAction map[string]int `json:"effectsByAction,omitempty"`
	// Turns and ToolCalls are the root loop's own counters.
	Turns     int `json:"turns"`
	ToolCalls int `json:"toolCalls"`
	// The token tally, sub-agents rolled up.
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	TotalTokens      int `json:"totalTokens"`
	// CostUSD is the run's estimated cost in US dollars: the row's prices
	// applied to the tallies, sub-agents included (decision 0316).
	CostUSD float64 `json:"costUSD"`
	// Mentions are the records the final reply links, as the assistant row
	// stores them; absent when it links none.
	Mentions []AgentMention `json:"mentions,omitempty"`
}

// The causes a run settles with, beside its status (decision 0315): which
// failure ended an `error` run, which budget an `overbudget` one, what
// stopped a `stopped` one. A thread row carries it as `cause`, a `done`
// event's result and an `error` event carry the same value. The set is
// closed, so a client switches on it, and one it does not know reads as its
// status alone.
const (
	// An `error` run. The provider_* causes are the vendor's answer, sorted
	// by the wire (internal/llm FailureOf).
	CauseProviderKeyRefused  = "provider_key_refused"
	CauseProviderRateLimited = "provider_rate_limited"
	CauseProviderBilling     = "provider_billing"
	CauseProviderOverloaded  = "provider_overloaded"
	CauseProviderUnavailable = "provider_unavailable"
	CauseProviderRejected    = "provider_rejected"
	CauseModelUnavailable    = "model_unavailable"
	CauseContextTooLong      = "context_too_long"
	// CauseOutputFiltered means the provider withheld the entire reply.
	CauseOutputFiltered = "output_filtered"
	// CauseAllowanceSpent is the operator's daily allowance used up
	// (ErrAllowance).
	CauseAllowanceSpent = "allowance_spent"
	// CauseInterrupted is a run the server stopped serving before it
	// settled: a restart, or a lease that expired with no loop behind it.
	CauseInterrupted = "interrupted"
	// CauseWriteFailed is a write of the run's own rows that failed.
	CauseWriteFailed = "write_failed"
	// CauseInternal is every other failure.
	CauseInternal = "internal"

	// An `overbudget` run: the budget that ended it.
	CauseTurnLimit     = "turn_limit"
	CauseToolCallLimit = "tool_call_limit"
	CauseDeadline      = "deadline"
	// CauseOutputLimit means the model reached its limit before any reply text.
	CauseOutputLimit = "output_limit"

	// A `stopped` run: a hand asked (a person, an app, an agent or a
	// function; Reason says which type), or the server shut down.
	CauseRequested = "requested"
	CauseShutdown  = "shutdown"
)

// AgentCauses is the closed set of causes: every Cause constant above and
// nothing else. The console's union and docs/agents.md are held to it.
var AgentCauses = []string{
	CauseAllowanceSpent,
	CauseContextTooLong,
	CauseDeadline,
	CauseInternal,
	CauseInterrupted,
	CauseModelUnavailable,
	CauseOutputFiltered,
	CauseOutputLimit,
	CauseProviderBilling,
	CauseProviderKeyRefused,
	CauseProviderOverloaded,
	CauseProviderRateLimited,
	CauseProviderRejected,
	CauseProviderUnavailable,
	CauseRequested,
	CauseShutdown,
	CauseToolCallLimit,
	CauseTurnLimit,
	CauseWriteFailed,
}

// AgentFailure is a run that failed after its thread opened: the error, with
// the cause the thread settled with, the wait a provider named, and whether
// the run's work goes on in a next one by itself. The sentinels the engine
// classified it under (ErrKeyRefused, ErrAllowance) still match through it,
// and the API reads the cause off it for the stream's error event and for the
// call route's refusal.
type AgentFailure struct {
	Cause      string
	RetryAfter int
	Continues  bool
	Err        error
}

func (e *AgentFailure) Error() string { return e.Err.Error() }
func (e *AgentFailure) Unwrap() error { return e.Err }

// AgentMention is one record a reply links as
// `[text](substrate://<kind>/<id>)`, read by the engine when the run settles.
type AgentMention struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// Text is the link's label as the model wrote it.
	Text string `json:"text"`
	// Missing is set when no live record has that kind and id: the model
	// named a record that does not exist, and a client shows the label alone.
	// It is never set on a kind outside the agent's reads.
	Missing bool `json:"missing,omitempty"`
	// Unread is set when nothing in the run's context carried that record:
	// no tool result and no message. The link is still rendered.
	Unread bool `json:"unread,omitempty"`
}

// The AgentEvent kinds a streaming client sees, in arrival order: deltas
// while an assistant turn streams, tool lifecycle around each dispatch, and
// one done event carrying the AgentResult.
const (
	AgentEventThread       = "thread"
	AgentEventDelta        = "delta"
	AgentEventToolStarted  = "toolStarted"
	AgentEventToolFinished = "toolFinished"
	// AgentEventCompacted reports a summary row the loop wrote over older
	// history: the thread, the context size that triggered it, and how many
	// message rows it replaces in replay.
	AgentEventCompacted = "compacted"
	// AgentEventTruncated marks where an attach's replay lost events: the
	// running turn emitted more than its replay buffer holds, so the events
	// after this line are live and the dropped ones are read from the
	// thread's `llm/message` rows.
	AgentEventTruncated = "truncated"
	// AgentEventIdle is an attach's whole answer when no detached turn runs
	// on the thread: the thread and its row's status, then the stream ends.
	AgentEventIdle = "idle"
	AgentEventDone = "done"
	// AgentEventError terminates a stream that already sent its 200: the loop
	// failed after the status line was gone, so the failure travels as its own
	// event rather than masquerading as a done with no result.
	AgentEventError = "error"

	// AgentEventReasoning is a streamed piece of the model's thinking, in Text,
	// ahead of the turn's deltas; only from a model and wire that expose it.
	AgentEventReasoning = "reasoning"

	// AgentEventLagged ends an attach whose client read slower than the turn
	// wrote (decision 0317): the stream stops, the turn runs on, and the
	// client attaches again. It is not a failure of the turn, so it is not an
	// error event.
	AgentEventLagged = "lagged"

	// AgentEventMessageQueued and AgentEventMessageTaken follow a message a
	// person sent while the turn ran (decision 0318). Queued says its row is
	// written: ID is the message record's id, Turn the row's ordinal and Text
	// what it says, so every client attached to the turn can show it.
	// Taken says the model is now being called with it. A message that gets
	// no taken event before the stream ends was not read by this run.
	AgentEventMessageQueued = "messageQueued"
	AgentEventMessageTaken  = "messageTaken"
)

// AgentEvent is one streamed loop event (the chat transport; ndjson on the
// wire, one object per line like the changes feed).
type AgentEvent struct {
	AllowanceLimit
	Kind string `json:"kind"`
	// Thread rides the first event: the thread id, minted or continued.
	Thread string `json:"thread,omitempty"`
	// Text is a streamed content delta, a reasoning piece, or on a
	// messageQueued event what the message says.
	Text string `json:"text,omitempty"`
	// Images names the queued message's attachments for other open windows.
	Images []string `json:"images,omitempty"`
	// Tool/Args/OK shape the tool lifecycle events, and ID is the tool call
	// they belong to: a turn may dispatch the same tool twice, so the NAME
	// cannot pair a started event with its finished one — only the id can.
	// It is the same id the `llm/message` transcript keys its tool rows by
	// (`toolCallId`), so a live card and its replayed row are the same card.
	// On messageQueued and messageTaken it is the message record's id.
	ID   string `json:"id,omitempty"`
	Tool string `json:"tool,omitempty"`
	// Callable rides both tool events: the identity behind the Tool alias, in
	// the actor spelling the `llm/message` rows carry as `callable`, so a live
	// card resolves what ran and not what the alias means on the agent now.
	// Empty for a name the agent carries no tool for.
	Callable string `json:"callable,omitempty"`
	Args     string `json:"args,omitempty"`
	// Line rides both tool events, the same on both: how the call reads to a
	// person, from the call's arguments and never from its result, so a
	// finished event reads without the arguments of its started one. The
	// `llm/message` row carries it on the call's `toolCalls` entry.
	Line *ToolLine `json:"line,omitempty"`
	OK   *bool     `json:"ok,omitempty"`
	// Output rides the finished event: the dispatched call's result payload,
	// verbatim, as the tool row stores it. Named apart from Result because
	// that one is the whole run's tally.
	Output string `json:"output,omitempty"`
	// Result rides the done event.
	Result *AgentResult `json:"result,omitempty"`
	// Error rides the error event: a post-200 loop failure the client routes to
	// its error path instead of settling a blank assistant turn.
	Error string `json:"error,omitempty"`
	// Code rides an error event the stream itself ends with: the error's code
	// from the closed set, `auth` where the stream's token no longer stands,
	// so a client signs in again rather than retrying.
	Code string `json:"code,omitempty"`
	// Cause rides the error event of a turn that failed: the cause its thread
	// settled with (AgentCauses). An error event without one is the stream's
	// own end (a token that no longer stands, roles that changed, a fault of
	// the server), and says nothing about the turn. RetryAfter is
	// the whole seconds a provider asked to wait, beside a cause that names
	// a wait. Continues says that the turn's work goes on in a next run by
	// itself, as AgentResult.Continues does of a turn that ended with a
	// result.
	Cause      string `json:"cause,omitempty"`
	RetryAfter int    `json:"retryAfter,omitempty"`
	Continues  bool   `json:"continues,omitempty"`
	// TokensBefore and Covered ride the compacted event: the context size in
	// tokens that triggered the compaction, and the number of message rows
	// the new summary row covers.
	TokensBefore int `json:"tokensBefore,omitempty"`
	Covered      int `json:"covered,omitempty"`
	// Turn rides delta, reasoning, toolStarted, toolFinished, messageQueued
	// and messageTaken: the `turn` ordinal the `llm/message` row for the
	// event carries or will carry. A client that attaches after reading the
	// rows drops each replayed delta, reasoning piece and tool event whose
	// ordinal a row it holds carries.
	Turn int `json:"turn,omitempty"`
	// At rides delta and reasoning (decision 0317): how many Unicode code
	// points of this turn's text of that kind came before this piece, so a
	// client writes the piece where it belongs and a replay is safe to apply
	// twice. Text and reasoning count apart, each from 0 with its `turn`. A
	// pointer, because the first piece's 0 is written.
	At *int `json:"at,omitempty"`
	// Status rides the idle event: the thread row's status.
	Status string `json:"status,omitempty"`
	// Job rides a toolFinished event of a background call (decision record
	// 0200): `working` on the one its handle answers, then `completed`,
	// `failed` or `canceled` on a second toolFinished, under the same ID,
	// that the job's end publishes while a turn streams on the thread. The
	// tool row's `job.state` says the same.
	Job string `json:"job,omitempty"`
	// StartedAt rides both tool events, by the server's clock, and
	// FinishedAt the finished one: when the call's own dispatch started and
	// ended, the tool row's `ran`, so a client times a running call and says
	// how long a finished one took without its own clock, and a replay to a
	// late attacher says the same instants. On toolStarted it is when the
	// event went out, which is when the call started unless it waited for a
	// slot of `maxParallelTools`. On a background job's second toolFinished
	// they are the job's own, its row's `job.startedAt` and `job.finishedAt`.
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// MaxChatContextRecords bounds a chat turn's Context: each record is read
// and rendered into the turn, so the list is what a person points at, not a
// query.
const MaxChatContextRecords = 8

// MaxChatImages limits the number of attachments on one message.
const MaxChatImages = 4

// ChatInput is one chat turn as a client sends it (decision 0196): the
// message, the thread it continues, and the turn context the engine renders
// after the message, the clock in the owner's zone and the records the
// message is about.
// ExternalChatInput selects a target, model, mode and opaque options when
// chatting with a runtime:external agent.
type ExternalChatInput struct {
	Target  string         `json:"target,omitempty"`
	Model   string         `json:"model,omitempty"`
	Mode    string         `json:"mode,omitempty"`
	Options map[string]any `json:"options,omitempty"`
}

// BridgeToken is the answer of POST /api/v1/bridges/{id}/token, the only
// response that carries the cleartext bridge bearer token.
type BridgeToken struct {
	Bridge string `json:"bridge"`
	Token  string `json:"token"`
}

// ChatInput is the body of POST /api/v1/.../chat.
type ChatInput struct {
	// Thread continues an existing thread; empty or absent opens one.
	Thread  string   `json:"thread,omitempty"`
	Message string   `json:"message"`
	Images  []string `json:"images,omitempty"`
	// Effort selects the work budget of a new chat run (low, medium or
	// high). Omitted keeps the declared limits. A queued message cannot
	// change the budget of the run it joins.
	Effort string `json:"effort,omitempty"`
	// Autonomy sets the thread's review preference. Omit to keep the current one.
	Autonomy string `json:"autonomy,omitempty"`
	// MessageID is the id the client chooses for this message (decision
	// 0312): the engine writes the user row under it, and a request that
	// repeats it writes nothing and runs nothing, so a send whose answer was
	// lost is sent again as it was. Any legal record id; absent, the server
	// mints one and the send cannot be repeated safely. Only a message that
	// names its id is admitted to a thread a chat turn runs on (decision
	// 0318); one without is refused as busy.
	MessageID string `json:"messageId,omitempty"`
	// RepliesTo is the id of the `llm/interaction` this message answers in
	// the person's own words (decision 0327): a pending question asked in
	// Thread. The transaction that writes the message moves the interaction
	// to `replied` and links the message, so the turn that reads the message
	// is the one continuation. It needs Thread and MessageID. An interaction
	// resolved since is left as it is and the message is sent as any other.
	RepliesTo string `json:"repliesTo,omitempty"`
	// Timezone is the client's IANA zone (`Europe/London`). Empty falls
	// back to the repository's `substrate.reamde.dev/llm/timezone` setting,
	// then UTC.
	Timezone string `json:"timezone,omitempty"`
	// Context is the record paths (`<kind>/<id>`) the message is about, at
	// most MaxChatContextRecords. Each is read under the agent's `reads`
	// grant, and one the grant does not reach refuses the turn.
	Context []string `json:"context,omitempty"`
	// Model names an optional llm/model record id to pin for a new chat thread.
	Model string `json:"model,omitempty"`
	// ReasoningEffort overrides params.reasoningEffort for this turn and is
	// carried forward on the thread.
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	// Environment pins one llm/environment id, "@none" excludes sandboxes,
	// and omission keeps the agent's grants.
	Environment string `json:"environment,omitempty"`
	// Accounts optionally restricts a new chat thread to specific first-party
	// provider account record paths (<kind>/<id>).
	Accounts []string `json:"accounts,omitempty"`
	// HandoffFrom optionally names a source llm/thread whose context seeds a
	// new chat thread on the target agent.
	HandoffFrom string `json:"handoffFrom,omitempty"`
	// External selects target, model, mode and opaque options for a
	// runtime:external agent. Refused for native agents.
	External *ExternalChatInput `json:"external,omitempty"`
}
