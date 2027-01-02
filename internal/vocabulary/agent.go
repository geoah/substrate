package vocabulary

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/geoah/substrate/internal/substrate"
)

// An agent is a manifest kind: a callable whose body is an LLM loop. The row
// IS the prompt store (the changelog is its version history) and everything
// else on it is references: one `provider` data-record id plus the `model` it
// asks that provider for, `tools:` (callable functions, the four host
// built-ins among them, each optionally aliased for the agent's own prompt
// context), `subagents:` (sub-agents), `budgets:` and `permissions:`. Agents
// dispatch exactly like
// functions — triggers, the call API, sub-agent calls — under their own actor,
// `agent:<authority>:<name>`; the loop itself is host-side
// (engine/agentloop.go).

// The built-in agent tools, by the LOCAL NAME of the host function record that
// declares each one. `query` is the capability-scoped read (gated by the agent's
// `permissions.reads`); `propose` emits `recordpatchrequest` records (gated by
// `permissions.writes` naming the request type); `write` puts, patches and
// deletes, each written kind held to the agent's effective emit (so it needs
// a non-empty `permissions.writes`); `ask` lands one interaction.
//
// A `tools:` entry names ONE of them the way it names any other function: by
// identity, under `function:`. There is no second arm — see agentBuiltinByIdentity.
const (
	AgentToolQuery      = "query"
	AgentToolPropose    = "propose"
	AgentToolWrite      = "write"
	AgentToolAsk        = "ask"
	AgentToolWait       = "wait"
	AgentToolThreadTask = "threadtask"
	// AgentToolVocabulary declares or changes kinds: a batch of declaration
	// documents, every one held to the agent's writes.
	AgentToolVocabulary = "vocabulary"
	// AgentToolEdit views and replaces text inside one property.
	AgentToolEdit = "edit"
	// AgentToolNeighborhood reads a 1- or 2-hop temporal subgraph from seeds or search.
	AgentToolNeighborhood = "neighborhood"
	// AgentToolSchedule schedules a deferred or recurring patch or follow-up.
	AgentToolSchedule = "schedule"
)

// agentBuiltinByIdentity maps a host function's IDENTITY onto the built-in the
// loop dispatches. It is what makes `{function: substrate.reamde.dev/core/query}`
// carry the same grant check and the same dispatch as the retired `{builtin:
// query}` arm: the four are ordinary function records the registry ships, so
// they resolve like any callable, and this is the only place that knows which of
// them the engine implements in the loop rather than the runner.
var agentBuiltinByIdentity = map[string]string{
	HostFunctionQuery:      AgentToolQuery,
	HostFunctionPropose:    AgentToolPropose,
	HostFunctionWrite:      AgentToolWrite,
	HostFunctionAsk:        AgentToolAsk,
	HostFunctionWait:       AgentToolWait,
	HostFunctionThreadTask: AgentToolThreadTask,

	HostFunctionVocabulary:   AgentToolVocabulary,
	HostFunctionEdit:         AgentToolEdit,
	HostFunctionNeighborhood: AgentToolNeighborhood,
	HostFunctionSchedule:     AgentToolSchedule,
}

// The request params an agent may name in `params:`. The set is closed on
// purpose: a param the loop cannot pass to every dialect is a knob that
// silently does nothing, so an unrecognized key is a load error. A provider
// row's `defaults` is validated against the same set at dispatch.
const (
	AgentParamTemperature     = "temperature"
	AgentParamMaxTokens       = "maxTokens"
	AgentParamReasoningEffort = "reasoningEffort"
	// AgentParamReasoningSummary asks the model for a readable summary of
	// its thinking. Anthropic's current models think with the text omitted
	// unless a request asks, so an effort alone streams no reasoning.
	AgentParamReasoningSummary = "reasoningSummary"
	// AgentParamEngineGuidance is the one param that never reaches a wire:
	// false drops the engine's guidance block from the system prompt, for an
	// agent whose reply has a strict shape. It is the agent's own, so a
	// provider row's defaults may not carry it.
	AgentParamEngineGuidance = "engineGuidance"
)

// agentParamKeys is `params:`'s closed key set: the request knobs a
// manifest, and a provider row's defaults under it, may name.
var agentParamKeys = map[string]bool{
	AgentParamEngineGuidance: true, AgentParamMaxTokens: true, AgentParamReasoningEffort: true,
	AgentParamReasoningSummary: true, AgentParamTemperature: true,
}

// AgentParamKeys is the recognized set, in the order the errors name it.
var AgentParamKeys = slices.Sorted(maps.Keys(agentParamKeys))

// AgentReasoningEfforts is the reasoning-effort set, weakest first — the UNION
// of what the wires accept, because one declaration serves all of them and no
// authored word may be refused here that some wire would have honored. Neither
// wire takes all seven ("none" and "minimal" are openai's, "max" anthropic's),
// so the endpoint is what refuses a value its model does not know, exactly as
// it refuses a temperature it does not accept. The kinds declare this same set
// as an enum (core/agent.yaml `params`, llm/provider.yaml `defaults`), so a
// value is refused at the write as well as at the load.
var AgentReasoningEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// KindRecordPatchRequest is the request type `propose` emits — the one
// `*request` vocabulary the built-in speaks in this build.
const KindRecordPatchRequest = "substrate.reamde.dev/core/recordpatchrequest"

// KindLLMThread is the thread kind a `notifies:` transition reports into.
const KindLLMThread = "substrate.reamde.dev/llm/thread"

// KindLLMMessage is one message of a thread: what a reply push names.
const KindLLMMessage = "substrate.reamde.dev/llm/message"

// KindLLMThreadMark is how far one person has read one thread (decision
// record 0313): the one kind the shipped `viewer` role writes.
const KindLLMThreadMark = "substrate.reamde.dev/llm/threadmark"

// The two kinds' pre-move identities (record 0077). The boot upgrade never
// prunes, so a repository seeded by an older binary still declares them and
// still declares what points at them; the loader accepts both spellings so
// this binary can parse a closure it did not write, long enough to move it.
const (
	kindLLMThreadPreMove      = "substrate.reamde.dev/core/llmthread"
	kindLLMInteractionPreMove = "substrate.reamde.dev/core/llminteraction"
)

// KindLLMInteraction is the batch-of-questions kind the `ask` built-in emits.
const KindLLMInteraction = "substrate.reamde.dev/llm/interaction"

// KindLLMApproval is the record an agent's call of a function declaring
// `approval: required` lands instead of running (decision record 0254): what
// would run and with what, waiting for the owner.
const KindLLMApproval = "substrate.reamde.dev/llm/approval"

// KindLLMMCPServer is one remote MCP server configured for agent tools.
const KindLLMMCPServer = "substrate.reamde.dev/llm/mcpserver"

// KindCoreScheduledAction is a deferred or recurring patch or follow-up.
const KindCoreScheduledAction = "substrate.reamde.dev/core/scheduledaction"

// KindRecordPatchPolicy is the owner's door rules for agent writes.
const KindRecordPatchPolicy = "substrate.reamde.dev/core/recordpatchpolicy"

// The declared `resume:` values: whether a resolution resumes the agent's
// thread. Absent means always.
const (
	AgentResumeAlways = "always"
	AgentResumeNever  = "never"
)

// The declared `compaction.replayTools` values: whether a continued thread
// replays its earlier tool exchanges (decision 0201). Absent means all.
const (
	AgentReplayToolsAll  = "all"
	AgentReplayToolsNone = "none"
)

// The budget bounds. Depth is the sub-agent chain cap — a separate counter
// from causal depth, hard-capped at 3.
const (
	DefaultAgentTurns       = 8
	MaxAgentTurns           = 64
	DefaultAgentToolCalls   = 32
	MaxAgentToolCalls       = 256
	DefaultAgentDeadlineSec = 120
	MaxAgentDeadlineSec     = 600
	DefaultAgentDepth       = 3
	MaxAgentDepth           = 3
	// DefaultAgentToolTimeoutSec bounds one `query` call when the agent sets
	// no toolTimeoutSeconds; the loop's own deadline still ends it sooner. A
	// function call is not held to it: the function declares its own timeout.
	DefaultAgentToolTimeoutSec = 30
	MaxAgentToolTimeoutSec     = 600
	// DefaultAgentToolResultBytes caps one tool result as the model sees it
	// and the thread stores it: every later turn replays it, so one
	// megabyte result is paid for on every completion after it.
	DefaultAgentToolResultBytes = 48 << 10
	MinAgentToolResultBytes     = 1 << 10
	MaxAgentToolResultBytes     = 1 << 20
	// DefaultAgentParallelTools is how many concurrent-safe tool calls of
	// one response run at once when the agent sets no maxParallelTools.
	DefaultAgentParallelTools = 4
	MaxAgentParallelTools     = 16
	// MaxAgentSpendCentsPerDay is the largest whole number an `int` property
	// holds exactly (decision 0012).
	MaxAgentSpendCentsPerDay = 1<<53 - 1
	// AgentPromptMaxBytes bounds the inline prompt, like a function's source.
	AgentPromptMaxBytes = 64 << 10

	AgentVoiceModeDualBrain        = "dualbrain"
	AgentVoiceModeDirect           = "direct"
	DefaultAgentVoiceName          = "Aoede"
	DefaultAgentVoiceIdleTimeout   = 60
	MinAgentVoiceIdleTimeout       = 5
	MaxAgentVoiceIdleTimeout       = 600
	DefaultAgentVoiceMaxSessionSec = 1800
	MinAgentVoiceMaxSessionSec     = 30
	MaxAgentVoiceMaxSessionSec     = 7200
)

// AgentVoice is `data.voice` parsed: live bidirectional voice session configuration.
type AgentVoice struct {
	Provider           string
	Model              string
	Voice              string
	Mode               string
	IdleTimeoutSeconds int
	MaxSessionSeconds  int
	StoreAudio         bool
	Proactive          bool
	FastTools          []string
}

// The compaction bounds. ReserveTokens is the headroom kept free under the
// model's context window for the next reply, KeepRecentTokens the newest
// history a compaction leaves verbatim. Both are token counts, so one cap
// fits both.
const (
	DefaultAgentReserveTokens    = 16384
	DefaultAgentKeepRecentTokens = 20000
	MaxAgentCompactionTokens     = 1000000
)

// AgentRuntime values declare where an agent's loop executes.
const (
	AgentRuntimeNative   = "native"
	AgentRuntimeExternal = "external"
)

// Agent is one parsed agent: the loop's declaration, nothing more.
type Agent struct {
	Name string
	// Package is the identity of the package that declares it.
	Package string
	// Runtime is "native" (default when omitted) or "external".
	Runtime string
	// Description is model-facing and REQUIRED: the agent is its own tool
	// card wherever it appears as a sub-agent.
	Description string
	// Prompt is the system prompt; the row is the prompt store.
	Prompt string
	// Provider is an llm/provider data-record id (`openai` or a custom row):
	// WHERE the loop buys completions. Data rows are runtime state, so the
	// reference resolves at dispatch, never at load.
	Provider      string
	ProviderInput string
	Models        []string
	// Model is WHAT the loop asks that provider for, sent verbatim on every
	// completion.
	Model string
	// RunsOn is the third way to say both at once: llm/model record ids,
	// best first, each naming its row and its model id (decision record
	// 0242). Like Provider it resolves at dispatch, never at load.
	RunsOn []string
	// Params are this agent's request knobs (temperature, maxTokens,
	// reasoningEffort); the provider row's defaults sit under them at dispatch.
	Params map[string]any
	// Tools lists what the model may call, in declaration order.
	Tools []AgentTool
	// ToolsFrom is `toolsFrom:` parsed: the patterns over function
	// identities whose offered functions the loop takes as tools besides
	// Tools (record 0198). Resolution is the run's, never the loader's.
	ToolsFrom []string
	// MCPFrom is the `mcp:` entries of `toolsFrom:`, naming remote MCP
	// servers, optional tool filters, and effect ceilings.
	MCPFrom []MCPToolsFrom
	// Subagents lists sub-agent identities the loop exposes as tools.
	Subagents []string
	// BackgroundSubagents holds the identities on Subagents whose entry sets
	// `background: true`: a call of one runs as a job the loop does not wait
	// for (decision record 0200).
	BackgroundSubagents map[string]bool
	// Budgets bounds one invocation.
	Budgets AgentBudgets
	// Compaction says when a thread's replayed history is folded into a
	// summary, and how much of it stays verbatim.
	Compaction AgentCompaction
	// Voice configures live bidirectional audio sessions for this agent; nil
	// means no explicit live voice declaration.
	Voice *AgentVoice
	// Emit is `permissions.writes` parsed: every tool-call effect is held to it,
	// and it names which request types `propose` may emit. Empty means the agent
	// writes nothing.
	Emit []string
	// Reads is `permissions.reads` parsed, scoping the `query` built-in exactly
	// like a function's; nil means `query` is not granted.
	Reads *FunctionReads
	// HiddenFromChat withholds the agent from the interactive chat surface: the
	// console keeps it off the chat list and ChatAgent refuses it. Everything
	// else still dispatches it: sub-agent calls (the point, an llm-as-judge
	// exists to be called by other agents), the call API, and triggers.
	HiddenFromChat bool
	// Resume says whether a resolution on this agent's thread-borne records
	// (a decided proposal, an answered interaction) RESUMES the thread —
	// "never" records the resolution row and stops there; "always" (and
	// absent, today's behavior) continues the thread. A resume is a paid
	// agent turn, so this is the declaration's own cost knob (issue #69).
	Resume string
	// Purpose is why the agent exists, in the three words a kind's `purpose`
	// uses (decision record 0139): primary, supporting or internal, "" when
	// the declaration says nothing, which a reader takes as primary. Clients
	// read it to decide what they list; nothing here acts on it.
	Purpose string
	// Line is how a call of the agent by another one reads to a person, nil
	// when it declares none and reads "Ask Helper: " and what it is asked
	// (record 0381).
	Line *Line
	// Context is `data.context` parsed: the reads pinned into the system
	// prompt when a thread opens (agentcontext.go).
	Context AgentContext

	// Definition is the declaration's own data map, exactly as authored — what
	// the row stores as its properties.
	Definition map[string]any
}

// AgentTool is one `tools:` entry: the FUNCTION it names, with an optional
// per-agent alias (name/description override the prompt-facing card; the
// function declaration stays the canonical source).
type AgentTool struct {
	// Builtin is DERIVED, never authored: the built-in word when Callable names
	// one of the four host functions, empty otherwise. The grant checks and the
	// loop's dispatch switch read it: one lookup on the identity the entry
	// already carries.
	Builtin string
	// Callable is the identity `function:` names — always set, built-ins
	// included. The authored key is `function` because an entry admits nothing
	// else: a sub-agent is named on `subagents:`, and `callable` is the TRIGGER's
	// word, where a target really may be either.
	Callable string
	// Name is the model-facing tool name: the alias when declared, else the
	// function's local name.
	Name string
	// Description is the alias when declared; empty means the canonical
	// description (the function manifest's) is the card.
	Description string
	// Background is the entry's `background: true`: every call of the tool
	// runs as a job the loop does not wait for, whatever the function's own
	// `execution` says. A host function never takes it.
	Background bool
}

// MaxAgentOfferedTools caps how many offered functions one run takes through
// `toolsFrom`. Past it the run keeps the first by identity and logs the rest:
// a tool block the size of every installed bundle costs every turn of every
// run, and a model picks worse from a longer list.
const MaxAgentOfferedTools = 64

// MaxAgentMCPTools caps how many remote MCP tools a run's requests carry
// without the model asking for them, separate from MaxAgentOfferedTools. The
// rest wait to be loaded (decision record 0350).
const MaxAgentMCPTools = 32

// MCPToolsFrom is one `toolsFrom` entry sourcing remote MCP tools.
type MCPToolsFrom struct {
	MCP    string
	Tools  []string
	Effect []string
}

var reMCPPattern = regexp.MustCompile(`^(\*|[a-zA-Z0-9][a-zA-Z0-9_.*-]{0,63})$`)

// ValidMCPPattern reports whether pat is a legal `toolsFrom.mcp` selector.
func ValidMCPPattern(pat string) bool {
	return reMCPPattern.MatchString(pat)
}

// MatchMCPPattern reports whether pat matches server selector s (server id,
// preset, or tool prefix).
func MatchMCPPattern(pat, s string) bool {
	if pat == "*" {
		return true
	}
	if strings.HasSuffix(pat, "*") {
		return strings.HasPrefix(s, strings.TrimSuffix(pat, "*"))
	}
	return pat == s
}

// TakesOffered reports whether the agent's `toolsFrom` covers a function
// identity: `*`, `<authority>/*`, `<authority>/<package>/*` or the identity
// itself, the shapes a kind grant takes (record 0080).
func (a *Agent) TakesOffered(fnIdent string) bool {
	for _, pat := range a.ToolsFrom {
		if MatchTypeGlob(pat, fnIdent) {
			return true
		}
	}
	return false
}

// NamesOffered reports whether the agent's `toolsFrom` asks for a function, or
// for its package, by name, rather than reaching it through `*` or
// `<authority>/*` alone.
func (a *Agent) NamesOffered(fnIdent string) bool {
	return slices.ContainsFunc(a.ToolsFrom, func(pat string) bool {
		return strings.Count(pat, "/") > 1 && MatchTypeGlob(pat, fnIdent)
	})
}

// AgentBudgets bounds one agent invocation. Sub-agents carry their OWN
// budgets; only Depth constrains the chain below a caller.
type AgentBudgets struct {
	MaxTurns        int
	MaxToolCalls    int
	DeadlineSeconds int
	Depth           int
	// Optional higher ceilings apply only to an explicit high-effort chat.
	HighEffortMaxTurns     int
	HighEffortMaxToolCalls int
	// ToolTimeoutSeconds bounds one `query` or function tool call; a call
	// past it is a tool error the model sees, never a failed run. A
	// background function call ignores it (decision record 0200). Zero is
	// absent, which is not the same bound for both: a `query` call takes
	// DefaultAgentToolTimeoutSec, and a function call the function's own
	// timeout plus 5 s for starting the body, never less than
	// DefaultAgentToolTimeoutSec, so a function declaring more than the
	// default is not cut short and one declaring less loses nothing.
	ToolTimeoutSeconds int
	// MaxToolResultBytes caps one tool result: a larger one is replaced by
	// a truncation envelope carrying its head.
	MaxToolResultBytes int
	// MaxParallelTools bounds how many concurrent-safe calls of one response
	// run at once; 1 runs every call in turn.
	MaxParallelTools int
	// SpendCentsPerDay caps what the agent's root runs may spend in a rolling
	// 24 hours, in US cents (decision 0149); nil is no cap and 0 holds every
	// run. It is not a bound on one invocation: the engine holds the next
	// run once the window's spend reaches it.
	SpendCentsPerDay *int
}

// AgentCompaction is `data.compaction` parsed. A thread compacts when its
// context would leave less than ReserveTokens of the model's window free; the
// newest KeepRecentTokens of history stay verbatim. A model whose provider row
// declares no contextWindow never compacts, whatever this says. ReplayTools
// is AgentReplayToolsAll or AgentReplayToolsNone, and holds whether or not
// the thread ever compacts.
type AgentCompaction struct {
	Enabled          bool
	ReserveTokens    int
	KeepRecentTokens int
	ReplayTools      string
}

// IsExternal reports whether this agent's execution loop runs outside the
// substrate server behind an external agent bridge.
func (a *Agent) IsExternal() bool { return a != nil && a.Runtime == AgentRuntimeExternal }

// Identity is "<authority>/<package>/<name>".
func (a *Agent) Identity() string { return a.Package + "/" + a.Name }

// Actor is the agent's own writing hand: `agent:<authority>:<name>`, the
// actor its writes are attributed to and the one trigger self-exclusion keys
// on. It carries the declaring authority, so two bundles declaring an agent of
// one name stay two actors, and it carries its own prefix, so an agent and a
// function of one name under one authority do too (record 0025).
func (a *Agent) Actor() string {
	authority, pkg := SplitPackageRef(a.Package)
	return string(substrate.AgentActor(authority, pkg, a.Name))
}

// EmitAllows reports whether the agent's write allowlist covers a type, by
// name or by glob (record 0080).
func (a *Agent) EmitAllows(ident string) bool {
	for _, t := range a.Emit {
		if GrantMatches(t, ident) {
			return true
		}
	}
	return false
}

// reToolName is the model-facing tool name charset (the OpenAI function-name
// contract, restricted to what our aliases need).
var reToolName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

// --- the loader's half ---------------------------------------------------------

var agentDataKeys = map[string]bool{
	"authority": true, "package": true, "description": true, "prompt": true,
	"provider": true, "model": true, "providerInput": true, "models": true, "runsOn": true, "params": true,
	"tools": true, "toolsFrom": true, "subagents": true, "budgets": true, "permissions": true,
	"hiddenFromChat": true, "resume": true, "purpose": true, "compaction": true,
	"context": true, "voice": true, "line": true, "runtime": true,
}

// externalDisallowedAgentKeys are native-loop keys forbidden when runtime is external.
var externalDisallowedAgentKeys = []string{
	"prompt", "provider", "model", "providerInput", "models", "runsOn",
	"params", "tools", "toolsFrom", "subagents", "budgets", "compaction",
	"permissions", "resume", "context", "voice",
}

var agentVoiceKeys = map[string]bool{
	"provider": true, "model": true, "voice": true, "mode": true,
	"idleTimeoutSeconds": true, "maxSessionSeconds": true,
	"storeAudio": true, "proactive": true, "fastTools": true,
}

// agentLineInput is what an agent's `line` may place: what it is asked. The
// other argument of its tool is the id of a thread.
var agentLineInput = map[string]any{
	"properties": map[string]any{"input": map[string]any{"type": "string"}},
	"required":   []any{"input"},
}

// deletedAgentKeys are the removed keys, each naming what replaced it. An
// agent's two grants group under `permissions:` with a function's five, and the
// permission to write is named for writing: a bare `emit:` said nothing about
// being a grant at all. No compatibility shim, and nothing translates a row
// written that way, so the store it comes from is refused at open.
var deletedAgentKeys = map[string]string{
	"emit":   "permissions.writes: the grants group under `permissions:`, and the permission to write is named for writing",
	"reads":  "permissions.reads: the grants group under `permissions:`",
	"agents": "subagents: an agent names its sub-agents under `subagents`, the spelling the rest of the subagent vocabulary uses",
}

// agentPermissionKeys is the agent's grant object: a function's five minus the
// three an LLM loop has no body to spend (call, network, mutations).
var agentPermissionKeys = map[string]bool{"reads": true, "writes": true}

var agentBudgetKeys = map[string]bool{
	"maxTurns": true, "maxToolCalls": true, "deadlineSeconds": true, "depth": true,
	"spendCentsPerDay": true, "toolTimeoutSeconds": true, "maxToolResultBytes": true,
	"maxParallelTools": true, "highEffortMaxTurns": true, "highEffortMaxToolCalls": true,
}

var agentCompactionKeys = map[string]bool{
	"enabled": true, "reserveTokens": true, "keepRecentTokens": true, "replayTools": true,
}

// agentToolKeys is a tool entry's key set: `function` names the tool, `name` and
// `description` alias its card for this agent.
var agentToolKeys = map[string]bool{
	"function": true, "name": true, "description": true, "background": true,
}

// agentToolsFromKeys is a `toolsFrom` entry's key set: either `functions`
// (offered repository functions) or `mcp` (remote MCP servers with optional
// `tools` and `effect` filters).
var agentToolsFromKeys = map[string]bool{"functions": true, "mcp": true, "tools": true, "effect": true}

// deletedAgentToolKeys are the retired keys of a tool ENTRY, each naming its
// replacement. `callable` said the entry might name something other than a
// function, and it never could: a sub-agent is named on `subagents:`, and the word
// belongs to a trigger, whose target really is a function OR an agent.
var deletedAgentToolKeys = map[string]string{
	"callable": "function — a tool entry names a function, and only a function",
}

// agentBuiltinIdentities lists the host functions in the order the
// errors name them.
var agentBuiltinIdentities = []string{
	HostFunctionQuery, HostFunctionPropose, HostFunctionWrite, HostFunctionAsk, HostFunctionWait,
	HostFunctionVocabulary, HostFunctionEdit, HostFunctionNeighborhood,
	HostFunctionSchedule, HostFunctionThreadTask,
}

// buildPackageAgents parses one authority's agent documents — load.go's one-line
// seam, kept here with the kind it builds.
func (l *loader) buildPackageAgents(gd *packageDocs, g *Package) {
	sortDocs(gd.agents)
	for _, d := range gd.agents {
		a := l.parseAgent(d)
		if a == nil {
			continue
		}
		if _, dup := g.Agents[a.Name]; dup {
			l.errf("%s %s: declared twice", DocAgent, d.ID)
			continue
		}
		g.Agents[a.Name] = a
		g.AgentOrder = append(g.AgentOrder, a.Name)
	}
	sort.Strings(g.AgentOrder)
}

// parseAgent parses one agent document. The permissions, tool functions and
// sub-agents resolve against the registry in Finalize/Install, like a
// function's grant; the provider reference is a DATA row and resolves at
// dispatch instead.
func (l *loader) parseAgent(d Document) *Agent {
	g := l.pkg
	where := DocAgent + " " + d.ID
	for k := range d.Data {
		if replacement, gone := deletedAgentKeys[k]; gone {
			l.errf("%s: key %q is deleted — %s", where, k, replacement)
			return nil
		}
	}
	l.checkKeys(where, d.Data, agentDataKeys)
	local, ok := l.localName(where, d.ID, g.Identity)
	if !ok {
		return nil
	}
	a := &Agent{
		Name: local, Package: g.Identity,
		Description: l.parseDescription(where+": data", d.Data),
		Definition:  d.Data,
	}
	if a.Description == "" {
		l.errf("%s: data.description is required — the agent is its own tool card", where)
		return nil
	}
	if raw, has := d.Data["runtime"]; has {
		rt, ok := raw.(string)
		if !ok || (rt != AgentRuntimeNative && rt != AgentRuntimeExternal) {
			l.errf("%s: data.runtime: %v — %q or %q (absent means %q)", where, raw, AgentRuntimeNative, AgentRuntimeExternal, AgentRuntimeNative)
			return nil
		}
		a.Runtime = rt
	}
	if a.IsExternal() {
		for _, k := range externalDisallowedAgentKeys {
			if _, present := d.Data[k]; present {
				l.errf("%s: data.%s is not allowed when data.runtime is %q", where, k, AgentRuntimeExternal)
				return nil
			}
		}
		a.HiddenFromChat = mbool(d.Data, "hiddenFromChat")
		if !l.parseAgentPurpose(where, d.Data, a) {
			return nil
		}
		if a.Line, ok = l.parseLine(where, d.Data, agentLineInput); !ok {
			return nil
		}
		return a
	}
	a.Prompt = mstr(d.Data, "prompt")
	if strings.TrimSpace(a.Prompt) == "" {
		l.errf("%s: data.prompt is required — the row is the prompt store", where)
		return nil
	}
	if len(a.Prompt) > AgentPromptMaxBytes {
		l.errf("%s: data.prompt is %d bytes — the cap is %d", where, len(a.Prompt), AgentPromptMaxBytes)
		return nil
	}
	// `provider` is a REFERENCE at llm/provider: a manifest authors the bare
	// record id and the row stores the full path, and the loop resolves the id.
	if !l.parseAgentProvider(where, d.Data, a) {
		return nil
	}
	a.HiddenFromChat = mbool(d.Data, "hiddenFromChat")
	a.Resume = mstr(d.Data, "resume")
	if a.Resume != "" && a.Resume != AgentResumeAlways && a.Resume != AgentResumeNever {
		l.errf("%s: data.resume: %q — \"always\" or \"never\" (absent means always)", where, a.Resume)
		return nil
	}
	if !l.parseAgentPurpose(where, d.Data, a) {
		return nil
	}
	if a.Line, ok = l.parseLine(where, d.Data, agentLineInput); !ok {
		return nil
	}
	if !l.parseAgentParams(where, d.Data, a) {
		return nil
	}

	if !l.parseAgentTools(where, d.Data, a) {
		return nil
	}
	if !l.parseAgentToolsFrom(where, d.Data, a) {
		return nil
	}
	// Sub-agents surface as tools under their LOCAL name, so the name space
	// is one: a collision with a tool (or another sub-agent) is a load
	// error, not a silent shadow at dispatch.
	toolNames := map[string]bool{}
	for _, t := range a.Tools {
		toolNames[t.Name] = true
	}
	for i, ident := range ReferentIDs(mslice(d.Data, "subagents"), CoreKind(DocAgent)) {
		if !Qualified(ident) || strings.Contains(ident, "*") {
			l.errf("%s: data.subagents[%d]: %q — sub-agents are full agent identities, no globs", where, i, ident)
			continue
		}
		if ident == d.ID {
			l.errf("%s: data.subagents[%d]: an agent may not name itself — the depth cap is not a recursion license", where, i)
			continue
		}
		local := KindName(ident)
		if toolNames[local] {
			l.errf("%s: data.subagents[%d]: %q collides with tool name %q — alias the tool", where, i, ident, local)
			continue
		}
		toolNames[local] = true
		a.Subagents = append(a.Subagents, ident)
		if entry, isMap := mslice(d.Data, "subagents")[i].(map[string]any); isMap {
			if bg, declared := entry["background"]; declared {
				on, isBool := bg.(bool)
				if !isBool {
					l.errf("%s: data.subagents[%d].background: true or false", where, i)
					continue
				}
				if on {
					if a.BackgroundSubagents == nil {
						a.BackgroundSubagents = map[string]bool{}
					}
					a.BackgroundSubagents[ident] = true
				}
			}
		}
	}
	perms, ok := l.permissionsObject(where, d.Data, agentPermissionKeys)
	if !ok {
		return nil
	}
	for i, t := range ReferentIDs(mslice(perms, "writes"), CoreKind(DocKind)) {
		if problem := writesEntryProblem(t); problem != "" {
			l.errf("%s: data.permissions.writes[%d]: %q %s", where, i, t, problem)
			continue
		}
		a.Emit = append(a.Emit, t)
	}
	if !l.parseAgentBudgets(where, d.Data, a) {
		return nil
	}
	if !l.parseAgentCompaction(where, d.Data, a) {
		return nil
	}
	// `permissions.reads` reuses the function grant's shape verbatim.
	fn := &Function{}
	if !l.parseReads(where, perms, fn) {
		return nil
	}
	a.Reads = fn.Caps.Reads
	if !l.parseAgentContext(where, d.Data, a) {
		return nil
	}
	if !l.parseAgentVoice(where, d.Data, a) {
		return nil
	}

	// The built-ins' grants are load errors, not dispatch surprises.
	for _, t := range a.Tools {
		switch t.Builtin {
		case AgentToolQuery:
			if a.Reads == nil {
				l.errf("%s: data.tools: query needs data.permissions.reads, since the built-in is capability-scoped like a function's reads", where)
				return nil
			}
		case AgentToolNeighborhood:
			if a.Reads == nil {
				l.errf("%s: data.tools: neighborhood needs data.permissions.reads, since traversal is held to the agent's reads grant", where)
				return nil
			}
		case AgentToolPropose:
			if !a.EmitAllows(KindRecordPatchRequest) {
				l.errf("%s: data.tools: propose needs %s in data.permissions.writes, which names the request kinds the agent may create", where, KindRecordPatchRequest)
				return nil
			}
		case AgentToolWrite:
			if len(a.Emit) == 0 {
				l.errf("%s: data.tools: write needs data.permissions.writes, which names the kinds the agent may create or change", where)
				return nil
			}
		case AgentToolEdit:
			if a.Reads == nil || len(a.Emit) == 0 {
				l.errf("%s: data.tools: edit needs data.permissions.reads and data.permissions.writes, since it reads the text it changes", where)
				return nil
			}
		case AgentToolVocabulary:
			// Named, not globbed: a glob never reaches a declaration kind.
			if !slices.Contains(a.Emit, CoreKind(DocKind)) {
				l.errf("%s: data.tools: vocabulary needs %s named in data.permissions.writes, which names the declaration kinds the agent may write; a glob never reaches one", where, CoreKind(DocKind))
				return nil
			}
		case AgentToolAsk:
			// EITHER interaction kind. A repository seeded before record 0077
			// holds stored agent declarations whose grant names the old one,
			// and those are PARSED at open, before the upgrade that moves the
			// kind can rewrite them; accepting only the new spelling would
			// quarantine every sample package with an ask agent on the boot
			// that was supposed to migrate it. The move rewrites the grant
			// (engine/move.go repointGrants), so the legacy spelling is
			// transitional and nothing new can declare it: the old kind is
			// declared nowhere a fresh repository can see.
			if !a.EmitAllows(KindLLMInteraction) && !a.EmitAllows(kindLLMInteractionPreMove) {
				l.errf("%s: data.tools: ask needs %s in data.permissions.writes, which names the interaction kind the agent may create", where, KindLLMInteraction)
				return nil
			}
		}
	}
	return a
}

// AgentParams are the parsed request knobs. Temperature is a pointer because
// current models differ on whether a sampling param is even accepted: nil
// means "do not send one", which is not the same as sending zero.
type AgentParams struct {
	Temperature      *float32
	MaxTokens        int
	ReasoningEffort  string
	ReasoningSummary bool
	// EngineGuidance is nil when the params do not name it, which reads as on.
	EngineGuidance *bool
}

// ParseAgentParams validates a request-param map and parses it. The set is
// closed on purpose: a param the loop cannot pass to every dialect is a knob
// that silently does nothing, so an unrecognized key is a refusal. ONE
// validator serves both callers — the loader holding an agent manifest and the
// dispatcher holding a provider row's defaults merged under it — so a provider
// row can never accept a value a manifest could not. The error leads with the
// offending KEY, and each caller prefixes its own position.
func ParseAgentParams(params map[string]any) (AgentParams, error) {
	var out AgentParams
	for _, k := range sortedKeys(params) {
		if !agentParamKeys[k] {
			return AgentParams{}, fmt.Errorf("%s is not a request param — one of %s",
				k, strings.Join(AgentParamKeys, ", "))
		}
		switch k {
		case AgentParamTemperature:
			f, ok := mfloat(params, k)
			if !ok {
				return AgentParams{}, fmt.Errorf("%s: %v — a number", k, params[k])
			}
			// The kind declares min 0, max 2 (agent.yaml, llm/provider.yaml
			// defaults), and min/max never reach the upgrade narrowing check, so
			// a value the loader waved through would project a record the kind
			// refuses. 2 is the widest the wires accept (OpenAI and Azure 0..2,
			// Anthropic 0..1), so the manifest and the provider defaults are held
			// to it here, where one validator serves both.
			if f < 0 || f > 2 {
				return AgentParams{}, fmt.Errorf("%s: %v: a number from 0 to 2", k, params[k])
			}
			t := float32(f)
			out.Temperature = &t
		case AgentParamMaxTokens:
			f, ok := mfloat(params, k)
			if !ok || f != float64(int(f)) || int(f) < 1 {
				return AgentParams{}, fmt.Errorf("%s: %v — a positive whole number", k, params[k])
			}
			out.MaxTokens = int(f)
		case AgentParamReasoningEffort:
			s, ok := params[k].(string)
			if !ok || !slices.Contains(AgentReasoningEfforts, s) {
				return AgentParams{}, fmt.Errorf("%s: %v — one of %s", k, params[k],
					strings.Join(AgentReasoningEfforts, ", "))
			}
			out.ReasoningEffort = s
		case AgentParamReasoningSummary:
			b, ok := params[k].(bool)
			if !ok {
				return AgentParams{}, fmt.Errorf("%s: %v — true or false", k, params[k])
			}
			out.ReasoningSummary = b
		case AgentParamEngineGuidance:
			b, ok := params[k].(bool)
			if !ok {
				return AgentParams{}, fmt.Errorf("%s: %v — true or false", k, params[k])
			}
			out.EngineGuidance = &b
		}
	}
	return out, nil
}

// EngineGuidance reports whether the engine's guidance block rides this
// agent's system prompt: on unless `params.engineGuidance` is false.
func (a *Agent) EngineGuidance() bool {
	b, ok := a.Params[AgentParamEngineGuidance].(bool)
	return !ok || b
}

// parseAgentParams reads `params:` — the agent's own request knobs, which the
// provider row's defaults sit under at dispatch. The manifest keeps the RAW
// map (the dispatcher merges maps, not parsed structs); validating it here is
// what makes a knob the loop would silently drop a refusal at load instead.
func (l *loader) parseAgentParams(where string, data map[string]any, a *Agent) bool {
	params := mmap(data, "params")
	if len(params) == 0 {
		return true
	}
	if _, err := ParseAgentParams(params); err != nil {
		l.errf("%s: data.params.%s", where, err)
		return false
	}
	for k := range params {
		l.noteKey(agentParamKeys, k)
	}
	a.Params = params
	return true
}

// parseAgentTools reads the `tools:` list. An entry names ONE tool, ONE way:
// `function:` plus a function identity, optionally aliased for this agent's
// prompt context with `name`/`description`. The four built-ins are function
// records like any other (`substrate.reamde.dev/core/query`, …), so they are
// named here exactly like a bundle's function is.
//
// THREE OLDER SPELLINGS ARE REFUSED, each naming what replaced it. A bare STRING
// named the arm by its value — a built-in if the word happened to be one, a
// function otherwise — so one shape held two kinds of thing and a typo in a
// built-in's name silently became a function nothing declares. `{builtin: x}`
// was the interim arm that split the union explicitly: it was a design miss,
// because it made the built-ins the ONE thing an agent could name that no record
// declared, and it is gone now that they are records. And `{callable: x}` said
// the entry might name something other than a function; it never could, since a
// sub-agent is named on `subagents:`. Nothing translates a stored row written any
// of those ways, so the store it comes from is refused at open.
func (l *loader) parseAgentTools(where string, data map[string]any, a *Agent) bool {
	seen := map[string]bool{}
	add := func(i int, t AgentTool) bool {
		if !reToolName.MatchString(t.Name) {
			l.errf("%s: data.tools[%d]: tool name %q — letters, digits, _ and -, at most 64", where, i, t.Name)
			return false
		}
		if seen[t.Name] {
			l.errf("%s: data.tools[%d]: tool name %q is declared twice — alias one of them", where, i, t.Name)
			return false
		}
		seen[t.Name] = true
		a.Tools = append(a.Tools, t)
		return true
	}
	for i, tv := range mslice(data, "tools") {
		switch entry := tv.(type) {
		case string:
			l.errf("%s: data.tools[%d]: %q is a bare string — an entry names its function: {function: %s}",
				where, i, entry, toolFunctionHint(entry))
			return false
		case map[string]any:
			twhere := fmt.Sprintf("%s: data.tools[%d]", where, i)
			if builtin := mstr(entry, "builtin"); builtin != "" {
				// THE TOMBSTONE. The built-ins are records, so the union has one arm.
				l.errf("%s: builtin %q is deleted — the built-ins are function records: {function: %s}",
					twhere, builtin, toolFunctionHint(builtin))
				return false
			}
			for k := range entry {
				if replacement, gone := deletedAgentToolKeys[k]; gone {
					l.errf("%s: key %q is deleted — %s", twhere, k, replacement)
					return false
				}
			}
			l.checkKeys(twhere, entry, agentToolKeys)
			fnIdent := ReferentID(entry["function"], CoreKind(DocFunction))
			if fnIdent == "" {
				l.errf("%s: no function — an entry names one function identity (a built-in is one of %s)",
					twhere, strings.Join(agentBuiltinIdentities, ", "))
				return false
			}
			if !Qualified(fnIdent) || strings.Contains(fnIdent, "*") {
				l.errf("%s: function %q — a full function identity, no globs", twhere, fnIdent)
				return false
			}
			name := mstr(entry, "name")
			if name == "" {
				name = KindName(fnIdent)
			}
			// A built-in is aliasable exactly like any other function: the loop
			// reads the tool's name and description off the entry when it carries
			// them and off the resolved function record otherwise, which is the
			// same rule for all four arms of the old union and for every bundle
			// function.
			background := false
			if bg, declared := entry["background"]; declared {
				on, isBool := bg.(bool)
				if !isBool {
					l.errf("%s: background: true or false", twhere)
					return false
				}
				background = on
			}
			builtin := agentBuiltinByIdentity[fnIdent]
			if background && builtin != "" {
				l.errf("%s: background: %s is a host function, which runs inside the loop under its grants and cannot run as a background job", twhere, fnIdent)
				return false
			}
			if !add(i, AgentTool{
				Callable: fnIdent, Name: name, Builtin: builtin,
				Description: l.parseDescription(twhere, entry),
				Background:  background,
			}) {
				return false
			}
		default:
			l.errf("%s: data.tools[%d]: a tool is a {function, name, description} map, got %T", where, i, tv)
			return false
		}
	}
	return true
}

// parseAgentToolsFrom reads `toolsFrom:`, each entry naming either `functions`
// (offered function patterns) or `mcp` (remote MCP server selectors, with optional
// `tools` and `effect` filters). Patterns are resolved at run start.
func (l *loader) parseAgentToolsFrom(where string, data map[string]any, a *Agent) bool {
	for i, ev := range mslice(data, "toolsFrom") {
		ewhere := fmt.Sprintf("%s: data.toolsFrom[%d]", where, i)
		entry, isMap := ev.(map[string]any)
		if !isMap {
			l.errf("%s: an entry is a {functions: <pattern>} or {mcp: <selector>} map, got %T", ewhere, ev)
			return false
		}
		l.checkKeys(ewhere, entry, agentToolsFromKeys)
		fnPat := mstr(entry, "functions")
		mcpPat := mstr(entry, "mcp")
		_, hasFn := entry["functions"]
		_, hasMCP := entry["mcp"]
		if hasFn && hasMCP {
			l.errf("%s: name one of functions or mcp, not both", ewhere)
			return false
		}
		if !hasFn && !hasMCP {
			l.errf("%s: name one of functions or mcp", ewhere)
			return false
		}
		if hasFn {
			if _, ok := entry["tools"]; ok {
				l.errf("%s: tools applies only to an mcp entry", ewhere)
				return false
			}
			if _, ok := entry["effect"]; ok {
				l.errf("%s: effect applies only to an mcp entry", ewhere)
				return false
			}
			if !validFunctionPattern(fnPat) {
				l.errf("%s: functions %q — *, <authority>/*, <authority>/<package>/* or a full function identity", ewhere, fnPat)
				return false
			}
			a.ToolsFrom = append(a.ToolsFrom, fnPat)
			continue
		}
		if !ValidMCPPattern(mcpPat) {
			l.errf("%s: mcp %q — *, <server> or <prefix>*", ewhere, mcpPat)
			return false
		}
		var tools []string
		if raw, ok := entry["tools"]; ok {
			list, isList := raw.([]any)
			if !isList {
				l.errf("%s.tools: must be a list of tool names, got %T", ewhere, raw)
				return false
			}
			for j, v := range list {
				name, isStr := v.(string)
				if !isStr || strings.TrimSpace(name) == "" || strings.ContainsAny(name, " \t\n\r") {
					l.errf("%s.tools[%d]: must be a non-empty tool name", ewhere, j)
					return false
				}
				tools = append(tools, name)
			}
		}
		var effects []string
		if raw, ok := entry["effect"]; ok {
			list, isList := raw.([]any)
			if !isList {
				l.errf("%s.effect: must be a list of effects (read, write, external, irreversible), got %T", ewhere, raw)
				return false
			}
			for j, v := range list {
				eff, isStr := v.(string)
				if !isStr || (eff != FunctionEffectRead && eff != FunctionEffectWrite && eff != FunctionEffectExternal && eff != FunctionEffectIrreversible) {
					l.errf("%s.effect[%d]: %q — read, write, external or irreversible", ewhere, j, v)
					return false
				}
				effects = append(effects, eff)
			}
		}
		a.MCPFrom = append(a.MCPFrom, MCPToolsFrom{MCP: mcpPat, Tools: tools, Effect: effects})
	}
	return true
}

// validFunctionPattern is ValidTypeGlob held to full identities: a bare name
// in a pattern would mean a function in whichever package declares the agent,
// which is the bare naming decision 0101 refuses.
func validFunctionPattern(pat string) bool {
	if pat == "" || !ValidTypeGlob(pat) {
		return false
	}
	return IsTypeGlob(pat) || Qualified(pat)
}

// toolFunctionHint spells the identity a retired entry meant, so a refusal names
// the exact replacement: a built-in's bare word becomes its core identity, and
// anything else was already an identity.
func toolFunctionHint(named string) string {
	for ident, word := range agentBuiltinByIdentity {
		if word == named {
			return ident
		}
	}
	return named
}

func (l *loader) parseAgentBudgets(where string, data map[string]any, a *Agent) bool {
	budgets := mmap(data, "budgets")
	l.checkKeys(where+": data.budgets", budgets, agentBudgetKeys)
	var ok bool
	if a.Budgets.MaxTurns, ok = l.boundedInt(where+": data.budgets.maxTurns", budgets, "maxTurns",
		DefaultAgentTurns, MaxAgentTurns); !ok {
		return false
	}
	if a.Budgets.MaxToolCalls, ok = l.boundedInt(where+": data.budgets.maxToolCalls", budgets, "maxToolCalls",
		DefaultAgentToolCalls, MaxAgentToolCalls); !ok {
		return false
	}
	if a.Budgets.HighEffortMaxTurns, ok = l.boundedIntFrom(where+": data.budgets.highEffortMaxTurns", budgets,
		"highEffortMaxTurns", 0, a.Budgets.MaxTurns, MaxAgentTurns); !ok {
		return false
	}
	if a.Budgets.HighEffortMaxToolCalls, ok = l.boundedIntFrom(where+": data.budgets.highEffortMaxToolCalls", budgets,
		"highEffortMaxToolCalls", 0, a.Budgets.MaxToolCalls, MaxAgentToolCalls); !ok {
		return false
	}
	if a.Budgets.DeadlineSeconds, ok = l.boundedInt(where+": data.budgets.deadlineSeconds", budgets, "deadlineSeconds",
		DefaultAgentDeadlineSec, MaxAgentDeadlineSec); !ok {
		return false
	}
	if a.Budgets.Depth, ok = l.boundedInt(where+": data.budgets.depth", budgets, "depth",
		DefaultAgentDepth, MaxAgentDepth); !ok {
		return false
	}
	if a.Budgets.ToolTimeoutSeconds, ok = l.boundedInt(where+": data.budgets.toolTimeoutSeconds", budgets, "toolTimeoutSeconds",
		0, MaxAgentToolTimeoutSec); !ok {
		return false
	}
	if a.Budgets.MaxToolResultBytes, ok = l.boundedIntFrom(where+": data.budgets.maxToolResultBytes", budgets, "maxToolResultBytes",
		DefaultAgentToolResultBytes, MinAgentToolResultBytes, MaxAgentToolResultBytes); !ok {
		return false
	}
	if a.Budgets.MaxParallelTools, ok = l.boundedInt(where+": data.budgets.maxParallelTools", budgets, "maxParallelTools",
		DefaultAgentParallelTools, MaxAgentParallelTools); !ok {
		return false
	}
	// Absent is no cap, which is not the same as 0: a zero cap holds every run.
	if v, capped := budgets["spendCentsPerDay"]; capped && v != nil {
		cents, ok := l.boundedIntFrom(where+": data.budgets.spendCentsPerDay", budgets, "spendCentsPerDay",
			0, 0, MaxAgentSpendCentsPerDay)
		if !ok {
			return false
		}
		a.Budgets.SpendCentsPerDay = &cents
	}
	return true
}

// parseAgentCompaction reads `data.compaction`. Absent, or `enabled` absent,
// means on: a model without a declared context window never compacts anyway,
// so the default costs nothing where it cannot act. keepRecentTokens may be
// 0, which summarizes everything up to the newest run.
func (l *loader) parseAgentCompaction(where string, data map[string]any, a *Agent) bool {
	c := mmap(data, "compaction")
	l.checkKeys(where+": data.compaction", c, agentCompactionKeys)
	a.Compaction.Enabled = true
	if v, has := c["enabled"]; has {
		b, isBool := v.(bool)
		if !isBool {
			l.errf("%s: data.compaction.enabled: %v is not a bool", where, v)
			return false
		}
		a.Compaction.Enabled = b
	}
	var ok bool
	if a.Compaction.ReserveTokens, ok = l.boundedInt(where+": data.compaction.reserveTokens", c, "reserveTokens",
		DefaultAgentReserveTokens, MaxAgentCompactionTokens); !ok {
		return false
	}
	if a.Compaction.KeepRecentTokens, ok = l.boundedIntFrom(where+": data.compaction.keepRecentTokens", c, "keepRecentTokens",
		DefaultAgentKeepRecentTokens, 0, MaxAgentCompactionTokens); !ok {
		return false
	}
	a.Compaction.ReplayTools = AgentReplayToolsAll
	if v, has := c["replayTools"]; has {
		s, _ := v.(string)
		if s != AgentReplayToolsAll && s != AgentReplayToolsNone {
			l.errf("%s: data.compaction.replayTools: %v — \"all\" or \"none\" (absent means all)", where, v)
			return false
		}
		a.Compaction.ReplayTools = s
	}
	return true
}

func (l *loader) parseAgentVoice(where string, data map[string]any, a *Agent) bool {
	raw, present := data["voice"]
	if !present || raw == nil {
		return true
	}
	vc, ok := raw.(map[string]any)
	if !ok {
		l.errf("%s: data.voice: %v is not an object", where, raw)
		return false
	}
	l.checkKeys(where+": data.voice", vc, agentVoiceKeys)
	v := &AgentVoice{
		Provider: mstr(vc, "provider"),
		Model:    mstr(vc, "model"),
		Voice:    mstr(vc, "voice"),
		Mode:     mstr(vc, "mode"),
	}
	if v.Voice == "" {
		v.Voice = DefaultAgentVoiceName
	}
	if v.Mode == "" {
		v.Mode = AgentVoiceModeDualBrain
	}
	if v.Mode != AgentVoiceModeDualBrain && v.Mode != AgentVoiceModeDirect {
		l.errf("%s: data.voice.mode: %q — \"dualbrain\" or \"direct\"", where, v.Mode)
		return false
	}
	if v.IdleTimeoutSeconds, ok = l.boundedIntFrom(where+": data.voice.idleTimeoutSeconds", vc, "idleTimeoutSeconds",
		DefaultAgentVoiceIdleTimeout, MinAgentVoiceIdleTimeout, MaxAgentVoiceIdleTimeout); !ok {
		return false
	}
	if v.MaxSessionSeconds, ok = l.boundedIntFrom(where+": data.voice.maxSessionSeconds", vc, "maxSessionSeconds",
		DefaultAgentVoiceMaxSessionSec, MinAgentVoiceMaxSessionSec, MaxAgentVoiceMaxSessionSec); !ok {
		return false
	}
	if bRaw, has := vc["storeAudio"]; has {
		b, isBool := bRaw.(bool)
		if !isBool {
			l.errf("%s: data.voice.storeAudio: %v is not a bool", where, bRaw)
			return false
		}
		v.StoreAudio = b
	}
	if pRaw, has := vc["proactive"]; has {
		b, isBool := pRaw.(bool)
		if !isBool {
			l.errf("%s: data.voice.proactive: %v is not a bool", where, pRaw)
			return false
		}
		v.Proactive = b
	}
	for i, ft := range mslice(vc, "fastTools") {
		s, isStr := ft.(string)
		if !isStr || strings.TrimSpace(s) == "" {
			l.errf("%s: data.voice.fastTools[%d]: must be a non-empty tool name", where, i)
			return false
		}
		v.FastTools = append(v.FastTools, s)
	}
	a.Voice = v
	return true
}

// resolvePackageAgents validates an authority's agents against the loaded registry:
// every written and read type must exist, every tool must name a
// registered function, and every sub-agent must be a registered agent —
// same-batch installs count, like a function's call targets.
func (r *Registry) resolvePackageAgents(g *Package) []string {
	var problems []string
	for _, an := range g.AgentOrder {
		a := g.Agents[an]
		where := DocAgent + " " + a.Identity()
		if a.ProviderInput != "" {
			if g.Bundle == nil || g.Bundle.Inputs[a.ProviderInput].Kind != LLMKind("provider") {
				problems = append(problems, fmt.Sprintf("%s: data.providerInput must name an llm/provider input of its own bundle", where))
			}
		}
		for _, t := range a.Emit {
			// A glob resolves to nothing on purpose (record 0080).
			if IsTypeGlob(t) {
				continue
			}
			if _, ok := r.ByIdentity(t); !ok {
				problems = append(problems, fmt.Sprintf("%s: data.permissions.writes: unknown type %q", where, t))
			}
		}
		if a.Reads != nil {
			for _, t := range a.Reads.Kinds {
				if IsTypeGlob(t) {
					continue
				}
				if _, ok := r.ByIdentity(t); !ok {
					problems = append(problems, fmt.Sprintf("%s: data.permissions.reads.kinds: unknown type %q", where, t))
				}
			}
		}
		// EVERY tool resolves the same way, built-ins included: they are function
		// records the registry ships, so there is no arm here that skips the
		// existence check.
		for _, t := range a.Tools {
			if _, err := r.ResolveFunction(t.Callable); err != nil {
				problems = append(problems, fmt.Sprintf("%s: data.tools.function: unknown function %q", where, t.Callable))
			}
		}
		for _, ident := range a.Subagents {
			sub, err := r.ResolveAgent(ident)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: data.subagents: unknown agent %q", where, ident))
			} else if sub.IsExternal() {
				problems = append(problems, fmt.Sprintf("%s: data.subagents: external agent %q cannot be called as a native sub-agent", where, ident))
			}
		}
		problems = append(problems, r.resolveAgentContext(a)...)
	}
	return problems
}

// --- registry lookups ----------------------------------------------------------

// Agents lists every loaded agent, ordered by identity.
func (r *Registry) Agents() []*Agent {
	var out []*Agent
	for _, g := range r.PackageList() {
		for _, n := range g.AgentOrder {
			out = append(out, g.Agents[n])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Identity() < out[j].Identity() })
	return out
}

// ResolveAgent looks an agent up by its full identity. A bare name is refused
// naming every agent the repository declares under the word (decision record
// 0101), on the call and chat routes, on a trigger and in a `subagents` list
// alike.
func (r *Registry) ResolveAgent(nameOrIdentity string) (*Agent, error) {
	// Other tools give an agent back as its record path; accept that spelling
	// beside the identity.
	nameOrIdentity = strings.TrimPrefix(nameOrIdentity, CoreKind(DocAgent)+"/")
	nameOrIdentity = r.Localize(nameOrIdentity)
	var names []string
	for _, a := range r.Agents() {
		if a.Identity() == nameOrIdentity {
			return a, nil
		}
		if a.Name == nameOrIdentity {
			names = append(names, a.Identity())
		}
	}
	if !Qualified(nameOrIdentity) {
		sort.Strings(names)
		return nil, errors.New(bareNameProblem("", "agent", nameOrIdentity, names))
	}
	return nil, fmt.Errorf("unknown agent %q", nameOrIdentity)
}

// AgentManifest renders an agent document: the identity derives from the name
// and the package so a caller cannot spell them inconsistently.
func AgentManifest(pkg, name string, data map[string]any) map[string]any {
	authority, pkgName := SplitPackageRef(pkg)
	full := map[string]any{"authority": authority, "package": pkgName}
	for _, k := range sortedKeys(data) {
		full[k] = data[k]
	}
	return map[string]any{
		"kind":     CoreKind(DocAgent),
		"metadata": map[string]any{"id": pkg + "/" + name},
		"data":     full,
	}
}

// parseAgentPurpose reads an agent's `purpose:`, the same closed value set a
// kind's takes. The raw value is asserted rather than read through mstr, which
// would turn a number or a list into "" and so into the default.
func (l *loader) parseAgentPurpose(where string, d map[string]any, a *Agent) bool {
	raw, present := d["purpose"]
	if !present {
		return true
	}
	if v, ok := raw.(string); ok && IsPurpose(v) {
		a.Purpose = v
		return true
	}
	l.errf("%s: data.purpose: %v is not a purpose: %q (someone chats with it), %q (it works for another agent or a trigger) or %q (machinery); drop the key and the agent reads as %q",
		where, raw, PurposePrimary, PurposeSupporting, PurposeInternal, PurposePrimary)
	return false
}
