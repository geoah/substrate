package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/providersecret"
	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// THE ONE LOOP. Every agent invocation
// — a trigger delivery, the call API, a sub-agent call, an interactive chat
// turn — runs this loop: completions through internal/llm against the
// provider row's wire, tool schemas from function manifests, tool calls dispatched
// through the existing callable machinery with effects held to the AGENT's
// emit and applied under `agent:<authority>:<name>`, and the transcript + tally
// written as thread/message records AS THE LOOP RUNS. Streaming and mid-run
// input are transport concerns of the API surface (api/agents.go), never a
// second runtime. Sub-agents are child invocations: their OWN budgets, an
// `agentDepth` counter separate from causal depth (cap ≤ 3), a child thread
// naming its caller in `parent`, and a token/cost tally that rolls up onto the
// ROOT thread. The loop terminates on a final tool-free reply, any budget,
// or its deadline — over-budget is a SETTLED outcome, not a failure.

// The data kinds the loop reads and writes. The agent runtime is part of the
// substrate, so its vocabulary is SEEDED like the rest of the machinery, in
// the second seeded package `substrate.reamde.dev/llm` (record 0077) rather
// than in core, which was becoming everything. The `agent` kind stays core's:
// it is a manifest document kind.
const (
	typeProvider  = "substrate.reamde.dev/llm/provider"
	typeThread    = "substrate.reamde.dev/llm/thread"
	typeMessage   = "substrate.reamde.dev/llm/message"
	msgRelThread  = "thread"
	threadRelPare = "parent"
)

// Thread statuses. `running` settles to exactly one of the others.
// `stopped` is a detached chat turn a client stopped or a shutdown ended.
const (
	threadRunning    = "running"
	threadOK         = "ok"
	threadOverBudget = "overbudget"
	threadError      = "error"
	threadStopped    = "stopped"
)

// errResumeStopped refuses an automatic resume of a thread its owner
// stopped: a stopped thread holds until the owner writes again.
var errResumeStopped = errors.New("a stopped thread is not resumed until its owner writes again")

// stoppedByShutdown is a thread the server's own stop ended, which nobody
// asked to hold: what resumes a settled thread resumes it too.
func stoppedByShutdown(row *erow) bool {
	return propString(row, "status") == threadStopped && propString(row, propThreadCause) == substrate.CauseShutdown
}

// reasonShutdown is the reason a detached chat turn the server's shutdown
// ended settles with; reasonStoppedBy says which type of actor stopped one,
// in words: a reason is prose, and an actor is named by a link, never by a
// spelling (decision 0270).
const reasonShutdown = "stopped: the server shut down during the turn"

func reasonStoppedBy(actor substrate.Actor) string {
	return stoppedByPhrase(substrate.ActorTypeOf(actor))
}

// stoppedByPhrase is the stop reason for an actor of one type.
func stoppedByPhrase(actorType string) string {
	switch actorType {
	case substrate.ActorTypePerson:
		return "stopped by its owner"
	case substrate.ActorTypeApp:
		return "stopped by an app"
	case substrate.ActorTypeAgent:
		return "stopped by an agent"
	case substrate.ActorTypeFunction:
		return "stopped by a function"
	}
	return "stopped by the substrate"
}

// stoppedCall is the result of a call a stop or the shutdown cut off, in
// place of the bare "context canceled" its dispatch failed with. The owner
// reads it under the call, and the model reads it when the owner's next
// message replays the thread, so it says what happened and that nothing came
// back. The shutdown's says "restarted": whoever reads the row reads it from
// a server that came back.
func stoppedCall(reason string) string {
	if reason == reasonShutdown {
		return toolError("the server restarted before this call finished, so it returned nothing; run it again if it is still needed")
	}
	return toolError("the turn was stopped before this call finished, so it returned nothing")
}

// agentSettleTimeout bounds a detached turn's last writes, which run on a
// context its stop and its shutdown do not cancel.
const agentSettleTimeout = 30 * time.Second

// agentChatWriteTimeout also covers the failure settle. A reply can already
// have streamed, or a tool already have acted, when a long changelog write
// blocks its record. Wait for that write without replaying the call.
const agentChatWriteTimeout = 2 * time.Minute

// The two `reason`s of an overbudget thread the deadline ended. The second
// says the run had its final phase: the nudge is sent and never stored, so
// the reason is the thread's one record that the last turn ran under it.
const (
	reasonDeadline         = "deadline exceeded"
	reasonDeadlineLastTurn = "deadline exceeded after a last turn"
)

// reasonMaxToolCalls opens the reason of a run its tool-call budget ended,
// which settledCause reads the cause from.
const reasonMaxToolCalls = "max tool calls reached"

const reasonOutputLimit = "the model reached its limit before writing a reply"

// continueNudge is the user message a continued turn's request ends with
// when the stored rows end on the assistant's own text (a reply a stop or a
// limit cut short). It is never stored, as finalTurnNudge is not: a provider
// refuses, or answers nothing to, a conversation that ends on the
// assistant's turn, and the transcript must not hold words the person did
// not write.
const continueNudge = "Your last reply was cut off before it was finished. " +
	"Continue it from exactly where it stops, without repeating what is already written."

// finalTurnNudge is the user message that opens the final phase. It rides
// that turn's request and is never stored: replay and compaction read the
// stored rows, and a stored nudge would reach every later run of the thread
// as a standing order to stop. It says that no tool result from the turn
// will come back, because a model that expects to read the result of its
// write before replying would otherwise spend the turn on a lookup.
const finalTurnNudge = "The run's deadline is near and this is your last turn. " +
	"Record the work you have so far now, with your tools where you have them. " +
	"The run ends after this turn, and no tool result from it will reach you."

// deadlineReserve is how much of a run's window is left when the loop enters
// its final phase: a fifth of the window, so a short window keeps most of its
// time for work, and at most a minute, so a long window does not spend more
// than a minute on its last turn.
func deadlineReserve(window time.Duration) time.Duration {
	return min(time.Minute, window/5)
}

// subagentDeadline reserves the caller's final-turn window so a synchronous
// sub-agent running up to its caller-bound deadline still leaves the caller a
// synthesis turn to report what happened instead of immediately timing out.
func subagentDeadline(parentDeadline, now time.Time) time.Time {
	left := parentDeadline.Sub(now)
	if left <= 0 {
		return parentDeadline
	}
	reserve := deadlineReserve(left)
	if left <= reserve {
		return parentDeadline
	}
	return parentDeadline.Add(-reserve)
}

// deadlineReason is the reason a deadline settles with, naming the final
// phase when the run had one.
func deadlineReason(final bool) string {
	if final {
		return reasonDeadlineLastTurn
	}
	return reasonDeadline
}

// The two modes only the loop mints (the rest are the runner's).
const (
	agentModeChat     = "chat"
	agentModeSubagent = "subagent"
)

// listDefaultFirst bounds a query tool's list/search page when the model
// asks for nothing specific.
const listDefaultFirst = 20

// agentInvocation is one loop entry: who is asked what, under which
// delivery, how deep, and where the events stream.
type agentInvocation struct {
	// Tool review is inherited by child agents, independently of their budgets.
	autonomy string
	mode     string
	// user is the first user message: the delivery envelope (JSON) on
	// triggered runs, the human's text on chat, the caller's input on call
	// and sub-agent invocations.
	user   string
	images []string
	// turnContext is the block the user row carries after its text
	// (agentturncontext.go); empty on the entries that render none.
	turnContext turnContext
	// userActor attributes the user message row; empty means the agent's
	// own actor (triggered runs — the envelope is the machinery talking).
	userActor substrate.Actor
	// systemSuffix is the ENGINE's own paragraph under the agent's system
	// prompt, for a run whose REPLY the engine parses: the judge's reply
	// contract (judge.go judgeReplyContract). It rides the invocation and not
	// the declaration, because the contract belongs to the run the engine
	// asked for and a judge is an ordinary agent everywhere else.
	systemSuffix string
	// messageID is the id a chat client chose for its message (decision
	// 0312): the user row is written under it, in the transaction that
	// claims or opens the thread, so a record with the id exists exactly
	// when the turn was admitted. Empty mints an id, in a write of its own.
	messageID string
	// repliesTo is the interaction the message answers in the person's own
	// words (decision record 0327): the transaction that writes the user
	// row moves it to `replied`. Only with messageID.
	repliesTo string
	// threadID continues an existing thread (chat); empty mints one.
	threadID string
	// continued marks the person's own Continue (decision 0312): a
	// continuation with no user message, which takes up a stopped thread
	// and is refused on one whose last turn finished.
	continued bool
	// parent is the calling agent's thread, on sub-agent invocations.
	parent string
	// root is the call chain's root thread, on sub-agent invocations: the
	// conversation an approval a child needs is asked in (approvals.go).
	// Empty at the root, whose own thread it is.
	root string
	// depth is the agentDepth: 0 at the root, +1 per sub-agent hop. A
	// separate counter from causalDepth on purpose.
	depth int
	// complete, when set, runs inside the transaction that settles the
	// thread on the loop's returning path (settle): a trigger delivery's
	// completion (functions.go settlement.complete), so the thread's terminal
	// status, the claim's retirement, the delivery entry and the run record
	// are one commit. The loop's tool writes before it are their own
	// transactions and stay at-least-once (decision 0064).
	complete func(t *txn, res *substrate.AgentResult) error
	// onThread, when set, runs inside the transaction that creates the
	// thread row: a direct call's idempotency reservation binds itself to
	// the thread there (idempotency.go attachThread), before any tool effect
	// can commit.
	onThread func(t *txn, threadID string) error
	// causedBy stamps every row the loop writes; 0 on direct invocations.
	causedBy int64
	// causalDepth rides into function-tool sub-calls so the changelog chain
	// cap keeps holding through an agent hop.
	causalDepth int
	// callStack is the host-Call stack of the function chain that ran this
	// agent, empty on every other entry; runAgent adds the agent itself. The
	// loop's function tools start from it, so a body that runs an agent
	// whose tool calls that body back is refused as recursion (record 0121).
	callStack []string
	// notAfter, when set, is the calling body's or the parent loop's own
	// deadline: the loop's deadline is the earlier of it and the agent's
	// budget, so the loop settles its thread before its caller gives up on
	// it.
	notAfter time.Time
	// outcome, on a sub-agent invocation, is where the run leaves its window
	// and its last failed call for the call that ran it
	// (agentsubagentstop.go).
	outcome *subagentOutcome
	// emit streams loop events; nil disables streaming.
	emit func(substrate.AgentEvent)
	// tally is the shared root roll-up; nil at the root.
	tally *agentTally
	// emitCeiling carries the CALLER chain's effective emit set into a
	// sub-agent invocation; ceilinged distinguishes an empty ceiling (the
	// caller may write NOTHING, so neither may any child) from the root's
	// absent one. Every child hop intersects, so no delegation can widen
	// what the chain's narrowest ancestor allowed.
	emitCeiling []string
	ceilinged   bool
	// hub, set by ChatAgent alone, makes the run a detached chat turn: emit
	// is the hub's publish, and attaches and stops reach the loop through it.
	hub *turnHub
	// resume marks a continuation the engine started on its own (a
	// resolution's resume): it never claims a thread its owner stopped.
	// reportsSince is when the system rows it is the first to read begin, as
	// its starter read them and held it to their holders (heldToWaiting).
	resume       bool
	reportsSince time.Time
	// unanswered marks the turn that messages sent while the last one ran
	// start (agentqueue.go): it claims the thread only while its newest
	// turn is still a person's message, so a turn that read them meanwhile
	// is not followed by one with nothing to answer. startsFrom are those
	// messages as the turn's starter read them, to whose senders it is held:
	// the claim finds the same ones waiting, or runs nothing.
	unanswered bool
	startsFrom []string
	// stopHub is the detached chat turn this run belongs to: the root's own
	// hub, and the same hub on every sub-agent run under it. A run that has
	// one is stopped with it, and writes and settles on bounded contexts its
	// stop and the shutdown do not cancel.
	stopHub *turnHub
	// delivery is the stable delivery identity (repository/trigger/seq or fire
	// id; per-call ids for direct invocations): tool idempotency keys derive
	// from it plus the call path and ordinal, so a RETRIED delivery hands an
	// external deduper the same keys. Thread ids are trace-only.
	delivery string
	// Optional session configuration selected when opening or continuing a thread.
	modelRecord        string
	reasoningEffort    string
	environment        string
	environmentBinding string
	accounts           []string
	accountsRestricted bool
	handoffFrom        string
	// namedModel and namedReasoning say the request chose modelRecord and
	// reasoningEffort itself. A value read off the thread is never written
	// back: a person may have chosen another since the run was prepared.
	namedModel     bool
	namedReasoning bool
}

// agentTally is the root roll-up: one number answers "what did this chain
// cost", so every loop on the chain adds to the same tally. mu guards every
// field but spend: sub-agents that run concurrently charge it from their own
// goroutines.
type agentTally struct {
	mu         sync.Mutex
	prompt     int
	completion int
	cacheRead  int
	cacheWrite int
	cost       float64
	effects    map[string]int
	// spend is the root run's spend, keyed by the root thread (spend.go):
	// every charge on the chain counts against the root agent's cap while
	// the chain runs. nil until the root's thread opens.
	spend *spendRun
	// changes is every changelog entry a dispatch on the chain committed, in
	// commit order: exactly the entries the chain's tool rows stamp as
	// `changes`, appended where each row is stamped. A sub-agent call
	// summarizes the stretch its child chain appended (dispatchSubAgent), so
	// the parent row's `subagentWrites` and the child rows' `changes` are one
	// list read twice and cannot disagree.
	changes []changeEntry
}

func (t *agentTally) effectsTotal() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, c := range t.effects {
		n += c
	}
	return n
}

func (t *agentTally) addEffect(action string) {
	t.mu.Lock()
	t.effects[action]++
	t.mu.Unlock()
}

func (t *agentTally) addChanges(entries []changeEntry) {
	if len(entries) == 0 {
		return
	}
	t.mu.Lock()
	t.changes = append(t.changes, entries...)
	t.mu.Unlock()
}

// changesMark is where the entries a dispatch starting now will cause begin.
func (t *agentTally) changesMark() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.changes)
}

func (t *agentTally) changesSince(mark int) []changeEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.changes[mark:])
}

// usage is the chain's token and cost totals so far.
func (t *agentTally) usage() (prompt, completion, cacheRead, cacheWrite int, cost float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.prompt, t.completion, t.cacheRead, t.cacheWrite, t.cost
}

// subagentWritesKinds caps the kinds a `subagentWrites` summary lists: the
// row is one message, and a chain may write any number of kinds. The rest
// are counted in `moreKinds`.
const subagentWritesKinds = 20

// subagentWrites is the `subagentWrites` summary of the entries a child chain
// committed: how many distinct records they wrote and which kinds, in the
// order the chain first wrote each, capped. It never copies the entries,
// which the child thread's own rows already stamp, so a compaction of the
// parent thread reads no child obligation as its own
// (agentcompaction.go rowObligations reads `changes` alone).
func subagentWrites(thread string, entries []changeEntry) map[string]any {
	records := map[eref]bool{}
	seenKind := map[string]bool{}
	kinds := []any{}
	more := 0
	for _, e := range entries {
		records[eref{Kind: e.kind, ID: e.id}] = true
		if seenKind[e.kind] {
			continue
		}
		seenKind[e.kind] = true
		if len(kinds) < subagentWritesKinds {
			kinds = append(kinds, e.kind)
		} else {
			more++
		}
	}
	out := map[string]any{"thread": thread, "records": len(records)}
	if len(kinds) > 0 {
		out["kinds"] = kinds
	}
	if more > 0 {
		out["moreKinds"] = more
	}
	return out
}

// providerConfig is one llm/provider row resolved against the host's gateway
// fallbacks: WHERE completions are bought. The apiKey property is
// secret-typed, so this reads the RAW row — the redacting read surface never
// sees the key.
type providerConfig struct {
	defaultModelRecord string
	id                 string
	wire               llm.Wire
	cfg                llm.Config
	defaults           map[string]any
	// pricing is USD per 1M tokens keyed by model id; a model absent from the
	// table costs 0 and only the token tally is authoritative.
	pricing map[string]modelPrice
	// windows are the context windows of models an llm/model record
	// describes without pricing them (llmmodels.go contextWindow).
	windows map[string]int
	// titleModel is the model chat threads are titled by; empty means each
	// thread's own (agenttitle.go).
	titleModel string
	// cacheTTL is the row's cache.ttl as the wire spells it; empty leaves it
	// to the run's mode (agentLoop.cache).
	cacheTTL string
	// operator is the operator entry serving the row (operatorprovider.go),
	// nil for a row the person keyed. Every field above then came from it,
	// and every call goes through the allowance gate (operatorspend.go).
	operator *operatordefaults.LLM
	// key is the key every call carries, as the refused-key table names it
	// (keyrefusals.go): the operator entry's, or the row's own.
	key keyID
	// name is the row's vendor as a refusal names it (vendorName).
	name string
	// Live audio wire/endpoint fields (inferable when absent on gemini/openai).
	liveWire       string
	liveBaseURL    string
	maxLiveSeconds int
}

// providerCacheTTLs maps the declared cache.ttl words onto the wire's TTLs:
// an enum value is a lowercase word, so the declaration cannot carry `1h`.
var providerCacheTTLs = map[string]string{
	"fiveminutes": llm.CacheTTL5m,
	"onehour":     llm.CacheTTL1h,
}

type modelPrice struct {
	inPer1M  float64
	outPer1M float64
	// inAudioPer1M and outAudioPer1M price live voice audio tokens; 0 falls
	// back to inPer1M / outPer1M.
	inAudioPer1M  float64
	outAudioPer1M float64
	// cacheReadPer1M and cacheWritePer1M price the prompt tokens the provider
	// served from, and wrote to, its cache (decision 0181).
	cacheReadPer1M  float64
	cacheWritePer1M float64
	// writeStated is whether the row named cacheWritePer1M; one that did not
	// is charged the write rate of the TTL the run asked for (forTTL).
	writeStated bool
	// contextWindow is the model's window in tokens; 0 means unknown, and a
	// model with no window never compacts.
	contextWindow int
}

// The cache rates a pricing row that states none is charged, as a factor of
// its inputPer1M: Anthropic's list ratios for a cache read and a 5-minute
// cache write. A model whose ratio differs (Opus 5.5 and GPT-6.2 Sol read at
// 0.05x, gpt-4o at 0.5x, a 1-hour cache writes at 2x) needs its rate on the
// row.
const (
	defaultCacheReadFactor    = 0.1
	defaultCacheWriteFactor   = 1.25
	defaultCacheWrite1hFactor = 2
)

// forTTL is the price of a call that asked for cache entries of the given
// TTL: an hour-long entry costs twice the input rate to write, where the
// default write factor is the five-minute one. A stated write rate stands.
func (p modelPrice) forTTL(ttl string) modelPrice {
	if ttl == llm.CacheTTL1h && !p.writeStated {
		p.cacheWritePer1M = p.inPer1M * defaultCacheWrite1hFactor
	}
	return p
}

// cost prices one completion's usage in USD: the uncached prompt at the
// input rate, cache reads and writes at theirs, the completion at the output
// rate. An unpriced model costs 0.
func (p modelPrice) cost(u *llm.Usage) float64 {
	if u == nil {
		return 0
	}
	return (float64(u.UncachedPromptTokens())*p.inPer1M +
		float64(u.CacheReadTokens)*p.cacheReadPer1M +
		float64(u.CacheWriteTokens)*p.cacheWritePer1M +
		float64(u.CompletionTokens)*p.outPer1M) / 1e6
}

// pricingRow reads one row of a provider's pricing table. An absent or
// unreadable cache rate takes the default ratio of the input rate; a stated
// "0" is a free cache.
func pricingRow(entry map[string]any) modelPrice {
	in, _ := priceFloat(entry["inputPer1M"])
	out, _ := priceFloat(entry["outputPer1M"])
	window, _ := anyFloat(entry["contextWindow"])
	read, ok := priceFloat(entry["cacheReadPer1M"])
	if !ok {
		read = in * defaultCacheReadFactor
	}
	write, stated := priceFloat(entry["cacheWritePer1M"])
	if !stated {
		write = in * defaultCacheWriteFactor
	}
	inAudio, okInAudio := priceFloat(entry["inputAudioPer1M"])
	if !okInAudio {
		inAudio = in
	}
	outAudio, okOutAudio := priceFloat(entry["outputAudioPer1M"])
	if !okOutAudio {
		outAudio = out
	}
	return modelPrice{
		inPer1M: in, outPer1M: out, inAudioPer1M: inAudio, outAudioPer1M: outAudio,
		cacheReadPer1M: read, cacheWritePer1M: write,
		writeStated: stated, contextWindow: int(window),
	}
}

func (ds *dataset) resolveProvider(ctx context.Context, id string) (*providerConfig, error) {
	ds.mu.RLock()
	before := ds.beforeProviderRead
	ds.mu.RUnlock()
	if before != nil {
		before(id)
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		// The seeded rows are KEYLESS until the owner writes apiKey: a
		// missing row is still the wrong diagnosis when they deleted one.
		return nil, fmt.Errorf("%w: llm/provider row %q does not resolve — create it, or key one of the seeded rows (openai, anthropic, gemini)",
			substrate.ErrValidation, id)
	}
	// apiKey is secret-typed: the stored value is a ref into the sealed
	// store, resolved here, at the one read that pays with it. An empty one
	// on a row the operator lists is the operator's transport, taken whole:
	// nothing else on the row is read (decision 0235).
	storedKey, err := ds.valueRefOf(ctx, ds.db, row, "apiKey")
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: open llm/provider %q apiKey: %w", id, err)
	}
	name := vendorName(propString(row, "label"), id)
	if entry := ds.operatorEntryFor(id, storedKey); entry != nil {
		pc := operatorProviderConfig(entry)
		pc.name = name
		return pc, nil
	}
	// The key is named by the very value this read returned, so what the
	// vendor answers is recorded against the key the calls carry, whatever
	// the row stores by then (keyrefusals.go).
	pc := &providerConfig{
		id: id, pricing: map[string]modelPrice{},
		key: ownKeyID(ds.info.ID, id, storedKey), name: name,
	}
	wire, _ := row.Props["wire"].(string)
	pc.wire = llm.Wire(wire)
	pc.cfg.BaseURL, _ = row.Props["baseURL"].(string)
	pc.cfg.APIKey, err = ds.openSecretValue(ctx, storedKey)
	if err = namedSecretError(row.Props["apiKeyFrom"], err); err != nil {
		return nil, fmt.Errorf("substrate/engine: open llm/provider %q apiKey: %w", id, err)
	}
	// headers and pricing are REPEATED OBJECTS: the substrate has no map
	// datatype, so a keyed table is a list whose key is a declared field
	// (`name`, `model`). Coercion has already checked the fields; a later row
	// for the same key wins, which is what a table means.
	for _, entry := range objectRows(row.Props["headers"]) {
		name, _ := entry["name"].(string)
		if name == "" {
			continue
		}
		if pc.cfg.Headers == nil {
			pc.cfg.Headers = map[string]string{}
		}
		pc.cfg.Headers[name] = fmt.Sprint(entry["value"])
	}
	pc.defaults, _ = row.Props["defaults"].(map[string]any)
	pc.titleModel, _ = row.Props["titleModel"].(string)
	pc.liveWire, _ = row.Props["liveWire"].(string)
	pc.liveBaseURL, _ = row.Props["liveBaseURL"].(string)
	if cache, ok := row.Props["cache"].(map[string]any); ok {
		ttl, _ := cache["ttl"].(string)
		pc.cacheTTL = providerCacheTTLs[ttl]
		pc.cfg.CacheKey, _ = cache["key"].(bool)
		pc.cfg.CacheBreakpoints, _ = cache["breakpoints"].(bool)
	}
	// The row's own entries price first, as they did before llm/model
	// records existed; the records price what no entry names (decision
	// record 0242).
	entries := map[string]bool{}
	for _, entry := range objectRows(row.Props["pricing"]) {
		model, _ := entry["model"].(string)
		if model == "" {
			continue
		}
		pc.pricing[model] = pricingRow(entry)
		entries[model] = true
	}
	records, err := modelRecordsOf(ctx, ds.db, id)
	if err != nil {
		return nil, err
	}
	pc.priceFromRecords(records, entries)

	// What each wire needs from a row is internal/llm's own fact (llm.Wire.Policy);
	// what the engine owns is the host-gateway pairing and the wording.
	policy, known := pc.wire.Policy()
	if !known {
		if pc.wire == "" {
			return nil, fmt.Errorf("%w: llm/provider row %q declares no wire — one of %s",
				substrate.ErrValidation, id, llm.WireNames())
		}
		return nil, fmt.Errorf("%w: llm/provider row %q declares wire %q — one of %s",
			substrate.ErrValidation, id, wire, llm.WireNames())
	}
	// Every row carries its own endpoint and its own key. There is nothing
	// host-wide to fall back to, which is the point: a host bearer that could
	// fall into a row would travel to whatever endpoint that row names.
	if policy.RequiresBaseURL && pc.cfg.BaseURL == "" {
		return nil, fmt.Errorf("%w: llm/provider row %q declares no baseURL — the %s wire has no endpoint of its own, so the row names one",
			substrate.ErrValidation, id, pc.wire)
	}
	if policy.RequiresAPIKey && pc.cfg.APIKey == "" {
		return nil, substrate.WithReason(fmt.Errorf("%w: llm/provider row %q declares no apiKey: a row carries the key for the endpoint it names, and %s supplies no key for a row of this id",
			substrate.ErrValidation, id, ds.siteName()), substrate.ReasonProviderKeyMissing)
	}
	return pc, nil
}

// mergeParams folds the provider row's defaults UNDER the agent's own params —
// the agent wins on every key it names — and runs the result through the
// LOADER's own validator, so a provider row is held to exactly the rules an
// agent manifest is and neither can carry a knob the loop would drop.
func mergeParams(providerID string, defaults, own map[string]any) (llm.Params, error) {
	if _, ok := defaults[vocabulary.AgentParamEngineGuidance]; ok {
		return llm.Params{}, fmt.Errorf("%w: llm/provider row %q: defaults.%s is the agent's own, not a request param",
			substrate.ErrValidation, providerID, vocabulary.AgentParamEngineGuidance)
	}
	// Sized to one half: a summed capacity hint is an overflowable
	// allocation size to the scanner, and the other half grows the map.
	merged := make(map[string]any, len(defaults))
	for k, v := range defaults {
		merged[k] = v
	}
	for k, v := range own {
		merged[k] = v
	}
	p, err := vocabulary.ParseAgentParams(merged)
	if err != nil {
		// The agent's own params were validated at LOAD, so whatever the
		// merged map fails on came from the row's defaults — and the row id is
		// the only thing in the message that finds it again.
		return llm.Params{}, fmt.Errorf("%w: llm/provider row %q: defaults.%w",
			substrate.ErrValidation, providerID, err)
	}
	return llm.Params{
		Temperature:      p.Temperature,
		MaxTokens:        p.MaxTokens,
		ReasoningEffort:  p.ReasoningEffort,
		ReasoningSummary: p.ReasoningSummary,
	}, nil
}

// objectRows reads a repeated-object property's stored value: a list of
// mappings, each already coerced against the declared fields. Anything else
// (an absent property, a legacy map from before the shape was declared) reads
// as no rows rather than a panic — the boot upgrade is what refuses the old
// shape, not a dispatch.
func objectRows(v any) []map[string]any {
	items, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if entry, ok := item.(map[string]any); ok {
			out = append(out, entry)
		}
	}
	return out
}

func anyFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// priceFloat reads a stored price. The declaration is `decimal` (a string of
// exact digits), and the cost STAMP this feeds is float math by design — an
// estimate, not a ledger. A bare number is still read: a repository the
// upgrade guard held at version 3 keeps float rows, and its costs should not
// silently become zero.
func priceFloat(v any) (float64, bool) {
	if s, ok := v.(string); ok {
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}
	return anyFloat(v)
}

// agentTool is one dispatchable tool: a sub-agent, or a function — and on a
// function, `builtin` names which host implementation runs it. A host function's
// fn is the DECLARATION (the card the model was shown); its body is this loop.
type agentTool struct {
	builtin string
	fn      *vocabulary.Function
	sub     *vocabulary.Agent
	mcp     *resolvedMCPTool
	// background is the `tools:` entry's own `background: true`
	// (agentjobs.go runsInBackground reads it beside the function's).
	background bool
}

// callable is the tool's identity as the message rows stamp it: the record
// path of the agent or the function behind the alias (decision 0270), so
// rows written under different aliases join on one string. A host function
// takes its own record's path although its writes land under the calling
// agent. The zero tool, a name the agent does not carry, has none.
func (t agentTool) callable() string {
	switch {
	case t.sub != nil:
		return vocabulary.RecordPath(kindAgent, t.sub.Identity())
	case t.fn != nil:
		return vocabulary.RecordPath(kindFunction, t.fn.Identity())
	case t.mcp != nil:
		return "mcp:" + t.mcp.serverID + "/" + t.mcp.remoteName
	}
	return ""
}

// agentLoop is one running invocation's state.
type agentLoop struct {
	ds *dataset
	ag *vocabulary.Agent
	// provider is WHERE this run buys completions; model is WHAT it asks for,
	// the agent's own word, sent verbatim.
	provider *providerConfig
	model    string
	params   llm.Params
	client   llm.Client
	in       agentInvocation
	actor    substrate.Actor

	threadID string
	// runCtx is the context run received, below the loop's own deadline: a
	// sub-agent's cancellation hangs off it, because a context's error is
	// fixed once set and the deadline's would hide a later stop.
	runCtx context.Context
	// turn is the next message ordinal on the thread. turnMu guards it,
	// because a resolution written into the thread while the loop runs
	// draws its ordinal here too (nextThreadTurn), so no two rows share one.
	turnMu sync.Mutex
	turn   int
	// replyTurn is the ordinal reserved for the current completion's
	// assistant row, -1 when none is reserved: its streamed deltas carry it
	// before the row exists.
	replyTurn int
	// queued are the messages a person sent while this turn runs, oldest
	// first, and queueClosed is set once the turn's settle stopped taking
	// them (agentqueue.go). Both under turnMu, with the ordinals.
	queued      []*queuedMessage
	queueClosed bool
	// unread are the queued messages the run never handed a model call, as
	// its last settle found them, and unreadReport the system row the next run
	// starts from: the first this run never read, or the one that settle wrote
	// for work that goes on.
	unread       []string
	unreadReport string
	// unreadFrom bounds unreadReport in a run that has not read its thread's
	// rows: since when the thread held rows no run had read as it was claimed.
	// Zero once the run has read them.
	unreadFrom time.Time
	// replied is set by the transaction that wrote the turn's user row when
	// that message answered a question in words (in.repliesTo) which still
	// waited: the row's block then says so.
	replied bool
	// openedAt is when this invocation loaded (or minted) its thread.
	openedAt time.Time
	// raised are the records this turn raised that wait on a person, noted
	// as each raise commits (pushsignals.go signalWaiting): its settle
	// pushes them and no reply, and names the message they are read at.
	raisedMu sync.Mutex
	raised   []substrate.PushItem

	// emit is the EFFECTIVE emit set: the agent's own, intersected with the
	// inherited ceiling on sub-agent invocations. Every write gate in the
	// loop — function-tool effects and propose — holds to this, never to the
	// agent's declared emit alone.
	emit []string

	defs   []llm.Tool
	byName map[string]agentTool
	// offers are the tools the run takes from packages and connected servers,
	// and waiting those of them whose cards wait, nil where none does
	// (agenttoolcards.go).
	offers   []toolOffer
	waiting  *waitingTools
	evidence *mcpEvidence
	// choice is the run's choose_sandbox, nil where it has none. sandboxChosen
	// is set once this run bound its conversation to a sandbox and until the
	// sandbox's tools replaced the cards (agentsandboxchoice.go).
	choice        *sandboxChoice
	sandboxChosen bool
	// systemPrompt is what system() sends, composed once per run after the
	// thread opens (composeSystemPrompt): the kinds list is tens of
	// kilobytes, and one composition per run keeps every turn's prompt the
	// same bytes. catalogue is the kinds list buildTools renders.
	systemPrompt string
	catalogue    string
	// pinnedBlock is the thread's pinned context (agentpinned.go), and
	// pinnedStored what the claimed thread row held for it.
	pinnedBlock  string
	pinnedStored any
	// plans are the thread's unfinished plans as this run found them, and
	// planBlock what the model has yet to read of them (agenttask.go
	// showPlans).
	plans     []map[string]any
	planBlock string
	// limits are the run's own: the agent's budgets, raised once its chat
	// works in a sandbox (sandboxLimits).
	limits vocabulary.AgentBudgets
	// warnedAt is the turn warnBudget last wrote a notice of the run's end
	// for, and promised the next run its last turn kept the tools for.
	// askedForPlan is set once the run was asked for its request's plan.
	warnedAt     int
	promised     *nextRun
	askedForPlan bool

	// gateOrdinal counts the writes the policy door GATED across this
	// invocation: it rides the request-id derivation, so two gated writes in
	// one tool call convert to two requests while a retried delivery
	// reproduces both ids.
	gateOrdinal int
	// jobInbox holds the toolCompleted rows of jobs that finished while the
	// run goes, for its next batch, and consumed every system row the run
	// replayed or handed the model since: its settle leaves the others unread.
	// Both under jobMu: a job's end posts from its own goroutine.
	jobMu      sync.Mutex
	jobInbox   []jobDelivery
	consumed   []string
	jobsClosed bool
	// jobRow is the tool row of the background job this loop dispatches, ""
	// in a run.
	jobRow string

	// rows are the thread's message rows this run replays from: those it
	// loaded at open, plus any summary it wrote since (agentcompaction.go).
	// origin maps each replayed message to its row, and historyLen is how
	// many leading messages of the run's list are that replay rather than the
	// run's own turns.
	rows       []threadRow
	origin     []int
	historyLen int
	// stored is how many leading messages of the run's list a later run of the
	// thread replays as they are, ahead of anything this run added without a
	// row (cacheEnds).
	stored   int
	pressure toolPressure
	// planBehind says that the run did or was told something since it last
	// saved a plan (agentplansettle.go).
	planBehind bool
	// plansSaved are the names of the plans the run saved.
	plansSaved []string
	// leaseAt is the lease this run last wrote on the thread row.
	leaseAt time.Time
	// spend is the root run's spend (spend.go), set on the root loop alone:
	// a settle of this loop that commits the thread row tells it so at once.
	spend *spendRun
	// mentions are the final reply's record links, as its row stores them.
	mentions []substrate.AgentMention

	// reasoning is the current completion's thinking, as streamed or as the
	// one-shot result carried it; reset by each complete.
	reasoning turnReasoning

	// own counters (the thread row's); the tally aggregates across the chain
	turns      int
	toolCalls  int
	prompt     int
	completion int
	cacheRead  int
	cacheWrite int
	cost       float64
	// readCalls is spent in call order, before a `query` call launches.
	// readRows is what finished `query` calls read, and readReserved what the
	// ones still running may read: readMu guards both, because concurrent
	// calls settle them from their own goroutines.
	readCalls    int
	readMu       sync.Mutex
	readRows     int
	readReserved int
	// refusedReads holds the errors of this run's `query` calls refused for
	// their arguments alone, keyed by those arguments, so an exact repeat is
	// answered without reading (agentrefused.go). refusedMu guards it: calls
	// record from their own goroutines while the launcher prepares the next.
	refusedMu    sync.Mutex
	refusedReads map[string]string

	// hub is in.hub: a detached chat turn's fan-out, nil on every other
	// entry. partial is the current completion's streamed text, kept so a
	// stopped turn's assistant row carries what the client already saw.
	hub     *turnHub
	partial strings.Builder
	// opening is the history openThread returned, which run starts from.
	opening []llm.Message
	// sent is set once the claim's own transaction wrote the turn's user row
	// under the id its client chose (putSentMessage).
	sent bool
	// turnStreamed is set once the completion holding replyTurn streamed a
	// piece: its events carry positions under that ordinal.
	turnStreamed bool
	// settledStatus and settledReason are what the last settle committed,
	// which a stop arriving during it may have turned into `stopped`, and
	// settledCause the cause it wrote beside them.
	settledStatus, settledReason string
	settledCause                 turnFailure
	// failure is why the run is settling `error`.
	failure turnFailure
	// next is what the run leaves to the one its work goes on in
	// (agentnextrun.go), nil when it ends here. goingOn is set once the
	// settle wrote the row that run starts from.
	next    *nextRun
	goingOn bool
}

func (l *agentLoop) turnHub() *turnHub { return l.hub }
func (l *agentLoop) isExternal() bool  { return false }

// runAgent is the loop's one entry. Everything the loop writes lands
// incrementally — thread first, each turn as it settles — so a crash or a
// budget leaves a readable trace; the delivery machinery around it stays
// at-least-once (a retried delivery is a fresh thread).
func (ds *dataset) runAgent(ctx context.Context, ag *vocabulary.Agent, in agentInvocation) (*substrate.AgentResult, error) {
	ctx, l, err := ds.prepareAgentRun(ctx, ag, in)
	if err != nil {
		return nil, err
	}
	return l.run(ctx)
}

// prepareAgentRun is the first half of a run: admission, the provider, the
// tools, the thread opened or claimed, and the thread event. Every refusal
// a caller must see as its own status happens here, before anything runs.
// On success the loop is in runningThreads and the caller must call run on
// the returned context, which carries the spend admission.
func (ds *dataset) prepareAgentRun(ctx context.Context, ag *vocabulary.Agent, in agentInvocation) (_ context.Context, _ *agentLoop, err error) {
	if err := ds.checkRunTokens(ctx); err != nil {
		return nil, nil, err
	}
	in.namedModel, in.namedReasoning = in.modelRecord != "", in.reasoningEffort != ""
	if in.threadID != "" {
		threadRow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: in.threadID})
		if err != nil {
			return nil, nil, err
		}
		if threadRow == nil || threadRow.DeletedAt != nil || threadRow.Kind != typeThread {
			return nil, nil, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, in.threadID)
		}
		storedModel := propString(threadRow, "modelRecord")
		storedReasoning := propString(threadRow, "reasoningEffort")
		storedEnv := threadEnvironment(threadRow)
		storedAccounts := normalizeAccounts(anyStrings(threadRow.Props["accounts"]))
		if in.handoffFrom != "" {
			return nil, nil, fmt.Errorf("%w: handoffFrom only opens a new thread", substrate.ErrValidation)
		}
		if in.environment != "" && in.environment != storedEnv {
			return nil, nil, fmt.Errorf("%w: thread %s keeps its pinned environment; start a new thread to change environments", substrate.ErrValidation, in.threadID)
		}
		if in.accountsRestricted && (len(storedAccounts) == 0 || !slices.Equal(in.accounts, storedAccounts)) {
			return nil, nil, fmt.Errorf("%w: thread %s keeps its pinned accounts; start a new thread to change accounts", substrate.ErrValidation, in.threadID)
		}
		if in.modelRecord == "" {
			in.modelRecord = storedModel
		}
		if in.reasoningEffort == "" {
			in.reasoningEffort = storedReasoning
		}
		in.environment = storedEnv
		if stored := propString(threadRow, "environmentBinding"); stored != "" {
			if in.environmentBinding != "" && in.environmentBinding != stored {
				return nil, nil, fmt.Errorf("%w: helper belongs to another sandbox", substrate.ErrForbidden)
			}
			in.environmentBinding = stored
		}
		in.accounts = storedAccounts
		in.accountsRestricted = len(storedAccounts) > 0
	}
	ctx = withModelOverride(ctx, in.modelRecord)
	if in.parent != "" && in.environment != "" {
		in.turnContext = in.turnContext.appendXML(ds.sessionEnvironmentBlock(ctx, in.environment))
	}
	root := in.tally == nil
	// A root run the dispatcher or a hand's entry did not already check meets
	// the spend caps here, before a thread opens (spend.go): a sub-agent runs
	// under its root's cap, which its caller was admitted against.
	if root && !spendAdmitted(ctx, ag) {
		if ctx, err = ds.refuseAtSpendCap(ctx, ag, in.threadID); err != nil {
			return nil, nil, err
		}
	}
	// Counted for the whole loop, the model's turns and the tools it calls,
	// so the background digest of a changelog yields to it
	// (segmentdigest.go). run ends the count; a refusal here ends it now.
	ds.svc.invocationStarted()
	defer func() {
		if err != nil {
			ds.svc.invocationEnded()
		}
	}()
	provider, model, err := ds.resolveAgentProvider(ctx, ag, in.threadID)
	if err != nil {
		return nil, nil, err
	}
	admitted, err := ds.sandboxAdmission(ctx, in, ag, provider.id, model)
	if err != nil {
		return nil, nil, ds.namedRefusal(ctx, in, ag, err)
	}
	in.environmentBinding = admitted
	params, err := mergeParams(provider.id, provider.defaults, ag.Params)
	if err != nil {
		return nil, nil, err
	}
	if in.reasoningEffort != "" {
		if !slices.Contains(vocabulary.AgentReasoningEfforts, in.reasoningEffort) {
			return nil, nil, fmt.Errorf("%w: unsupported reasoningEffort %q", substrate.ErrValidation, in.reasoningEffort)
		}
		params.ReasoningEffort = in.reasoningEffort
	}
	client, err := llm.New(provider.wire, provider.cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: agent %s: %w", substrate.ErrValidation, ag.Identity(), err)
	}
	ds.mu.RLock()
	wrap := ds.wrapLLMClient
	ds.mu.RUnlock()
	if wrap != nil {
		client = wrap(provider.wire, client)
	}
	// Every call the loop makes on this client (its turns, compaction and
	// the thread title) tells the refused-key table what the vendor said.
	client = &keyWatchClient{ds: ds, key: provider.key, inner: client}
	if provider.operator != nil {
		// Every admitted call reserves before reaching the provider.
		client = newOperatorLLMClient(ds, provider, client)
	}
	if ds.svc.tokenMaxAge > 0 {
		client = tokenCheckedClient{ds: ds, inner: client}
	}
	if root {
		in.tally = &agentTally{effects: map[string]int{}}
	}
	in.callStack = append(slices.Clone(in.callStack), agentStackKey(ag.Identity()))
	if in.delivery == "" {
		// Direct invocations mint a per-call identity — two manual runs are
		// two operations to any external deduper (the CallFunction precedent).
		id, err := newID()
		if err != nil {
			return nil, nil, err
		}
		in.delivery = fmt.Sprintf("%s/agentrun/%s", ds.info.ID, id)
	}
	if in.hub != nil {
		in.emit = in.hub.publish
		in.stopHub = in.hub
	}
	l := &agentLoop{
		ds: ds, ag: ag, provider: provider, model: model, params: params, in: in,
		client:    client,
		actor:     substrate.Actor(ag.Actor()),
		emit:      effectiveEmit(ag.Emit, in.emitCeiling, in.ceilinged),
		hub:       in.hub,
		replyTurn: -1,
	}
	if err := l.buildTools(ctx); err != nil {
		return nil, nil, err
	}
	defer func() {
		// openThread registers the loop as soon as it holds the thread.
		if err != nil && l.threadID != "" {
			ds.runningThreads.CompareAndDelete(l.threadID, l)
		}
	}()
	octx := ctx
	if in.hub == nil && in.stopHub != nil {
		// A sub-agent of a detached turn opens its thread past a stop that
		// lands meanwhile, so a thread row never stays without its settle.
		var done context.CancelFunc
		octx, done = l.writeContext(ctx)
		defer done()
	}
	l.opening, err = l.openThread(octx)
	if err != nil {
		return nil, nil, err
	}
	if in.resume && !in.unanswered && startedByItself(l.rows) {
		if l.ag, err = chatEffort(l.ag, "high"); err != nil {
			return nil, nil, err
		}
	}
	l.limits = l.ag.Budgets
	l.sandboxLimits()
	l.placeOffers()
	l.composeSystemPrompt()
	if l.plans, err = l.currentPlans(ctx); err != nil {
		return nil, nil, err
	}
	if l.planBlock, err = planContext(l.plans); err != nil {
		return nil, nil, err
	}
	// The turn that messages sent while the last one ran start says which
	// it reads; it was held to their senders before it read anything
	// (continueThreadFrom).
	var starts []threadRow
	if in.unanswered {
		starts = unansweredRows(l.rows)
	}
	if root {
		// The run's charges count against the caps from its first one. A
		// settle that commits the thread row moves them onto it (settle);
		// when the loop returns by any other path, a panic included, they
		// stay counted for the window, because no row will carry them
		// (spend.go). run finishes it.
		l.spend = ds.spend.open(ag.Identity(), l.threadID)
		l.in.tally.spend = l.spend
	}
	l.event(substrate.AgentEvent{Kind: substrate.AgentEventThread, Thread: l.threadID})
	for _, r := range starts {
		// A client that still shows one of them as waiting is told.
		turn, _ := anyFloat(r.props["turn"])
		l.event(substrate.AgentEvent{Kind: substrate.AgentEventMessageTaken, ID: r.id, Turn: int(turn)})
	}
	return ctx, l, nil
}

// run is the second half of a run: the loop, the settle and the done event.
// It owns what prepareAgentRun left open: the spend run, the runningThreads
// entry and the invocation count. A detached chat turn (l.hub set) runs on a
// context its stop and the service shutdown cancel; its writes outlive that
// cancellation, so it settles `stopped` instead of leaving the thread
// `running` under its lease.
func (l *agentLoop) run(ctx context.Context) (res *substrate.AgentResult, err error) {
	ds, ag := l.ds, l.ag
	defer ds.svc.invocationEnded()
	defer func() { l.countRun(res, err) }()
	if l.spend != nil {
		defer ds.spend.finish(l.spend)
	}
	// The call that waits for this thread looks at what the run left.
	defer ds.jobs.tell(l.threadID)
	defer ds.runningThreads.CompareAndDelete(l.threadID, l)
	// Whatever path the run ends by, a job that ends after it resumes the
	// thread itself (agentjobs.go deliverJob).
	defer l.closeJobs()
	defer ds.jobs.letGo(l.threadID)
	l.runCtx = ctx
	// Whoever sends a message the turn reads joins it (agentqueue.go): set
	// before anything derives a context from this one.
	ctx, joiners := withRunJoiners(ctx)
	messages := l.compactAtOpen(ctx, l.opening)
	l.stored = len(messages)
	// What started a run by itself is news, and Continue takes up a run that
	// never came to its plan.
	l.planBehind = l.in.resume || l.in.continued
	answerOnly := l.in.continued && cutReplyAfterTools(l.rows)
	if n := len(messages); (l.in.continued || l.in.resume) && n > 0 && messages[n-1].Role == llm.RoleAssistant && len(messages[n-1].ToolCalls) == 0 {
		messages = append(messages, llm.Message{Role: llm.RoleUser, Content: continueNudge})
	}
	messages = l.showPlans(messages)

	started := nowUTC()
	deadline := started.Add(time.Duration(ag.Budgets.DeadlineSeconds) * time.Second)
	callerBound := !l.in.notAfter.IsZero() && l.in.notAfter.Before(deadline)
	if callerBound {
		deadline = l.in.notAfter
	}
	if o := l.in.outcome; o != nil {
		o.window, o.callerBound = deadline.Sub(started), callerBound
	}
	lctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	// The reserve is taken from the run's own window, not from
	// deadlineSeconds alone: a calling body's deadline can shorten the window
	// below the reserve the budget implies, and the run would then spend its
	// first turn as its last.
	reserve := deadlineReserve(deadline.Sub(started))
	handover := nextRunReserve(deadline.Sub(started))

	status, reason, reply := threadOverBudget, "", ""
	var cutBy string
	// overflowRetried spends the one compact-and-retry a run gets when the
	// provider refuses the context: a second refusal settles the thread.
	overflowRetried := false
	// final is set when the loop enters its final phase: the deadline is
	// inside the reserve, the model has been told this is its last turn, and
	// the loop settles after that turn whatever the model did.
	final := false
	// The last turn under a deadline may save the run's work with a call past
	// its limit, which this grants.
	granted := 0
loop:
	for {
		left := deadline.Sub(nowUTC())
		if left <= 0 {
			reason = deadlineReason(final)
			break
		}
		if left < handover && !final && !answerOnly {
			if next, _ := l.goesOn(lctx); next != nil {
				// The next run has the time this one would spend on its
				// last turn.
				reason = deadlineReason(final)
				break
			}
		}
		// An overflow retry comes back here with final already set: the
		// nudge is in its tail and its turn was handed back.
		entersFinal := false
		if !final {
			// An explicit effort is a hard ceiling even in the deadline
			// reserve. An ordinary run keeps its last chance to save work.
			bounded := l.in.turnContext.effort != ""
			if bounded && l.turns >= l.limits.MaxTurns {
				break
			}
			if left < reserve {
				// The last turn is the run's one chance to record its work,
				// so a turn and a tool-call budget already spent would refuse
				// the very write the phase exists for: each grants one past
				// its counter here, and only here.
				final, entersFinal = true, true
				if !bounded {
					granted = l.toolCalls + 1
				}
			} else if l.turns >= l.limits.MaxTurns {
				break
			}
		}
		// What a person sent while the run went is read here: before a call
		// the run was making anyway, after the last call's tool results
		// (decision 0318). Every call reads it, the run's last turn under a
		// deadline too: a reply written past a message's ordinal is one that
		// read it, and nothing else tells a later reader of the rows so.
		sent, qerr := l.takeQueued(lctx)
		if qerr != nil {
			// A message whose write was left in doubt could not be read: a
			// reply written now would stand past a message it may not have
			// read, so the run ends here, as it does when its rows cannot be
			// read.
			fail := turnFailure{cause: substrate.CauseInternal}
			said := l.sayable("reading a message sent to the turn", qerr)
			if serr := l.settleAfterFailure(ctx, fail, said.Error(), reply); serr != nil {
				l.ds.svc.log.Warn("substrate: settling a thread whose queued message could not be read", "thread", l.threadID, "error", serr)
			}
			return nil, failed(fail, said)
		}
		for _, m := range sent {
			// A new request can use tools in its own right.
			answerOnly = false
			l.planBehind = true
			messages = append(messages, m.message)
			// The sender continued the run: the rest of it is held to
			// them too (run.go).
			joiners.add(m.persons, m.tokens...)
			l.event(substrate.AgentEvent{Kind: substrate.AgentEventMessageTaken, ID: m.id, Turn: m.turn})
		}
		if entersFinal && !answerOnly {
			// After what the person sent, so the turn's last word is that
			// it is the last.
			nudge := finalTurnNudge
			if _, planless := l.goesOn(lctx); planless {
				nudge += " " + savePlanNudge
			}
			messages = append(messages, llm.Message{Role: llm.RoleUser, Content: nudge})
		}
		l.turns++
		var lastTurn bool
		messages, lastTurn = l.warnBudget(lctx, messages, final || answerOnly)
		l.markLoaded(messages)
		request := l.fitToolResults(messages)
		req := l.turnRequest(request, answerOnly || lastTurn)
		res, err := l.complete(lctx, req)
		if res != nil {
			// A failed call may carry the usage the endpoint reported beside
			// it (a reply with no choices, a stream cut off after its input
			// count): the endpoint billed it, so the thread and the cap count
			// it like a success's.
			l.charge(res.Usage)
		}
		if err != nil {
			if stopped, why := l.stopReason(ctx); stopped {
				// A stop or a shutdown ended the call: what streamed so far
				// is the turn's reply, written before the settle.
				status, reason = threadStopped, why
				reply, cutBy = l.keepPartial(ctx, cutByStop)
				break
			}
			if ctx.Err() == nil && errors.Is(lctx.Err(), context.DeadlineExceeded) {
				// The loop's own deadline ended the call, not a server stop
				// (the outer context is live). It settles like the other two
				// deadline sites, on this thread and with its spend so far: an
				// error here would retry the delivery on a fresh thread with a
				// fresh deadline, buying the same overrun again. What the call
				// had streamed is the turn's reply, as a stop's is.
				reason = deadlineReason(final)
				reply, cutBy = l.keepPartial(ctx, cutByStop)
				break
			}
			if errors.Is(err, llm.ErrContextTooLong) && !overflowRetried {
				overflowRetried = true
				// The retry runs on the compacted history and the same in-run
				// tail. The refused call is handed back its turn: the provider
				// generated nothing for it, and charging it would end a run on
				// its last allowed turn as overbudget with the compacted request
				// never sent.
				next, cerr := l.compactOnOverflow(ctx, messages)
				if cerr == nil {
					messages = l.showPlans(next)
					l.turns--
					continue
				}
				l.ds.svc.log.Warn("substrate: agent thread overflowed its context and could not compact",
					"thread", l.threadID, "error", cerr)
			}
			if errors.Is(err, llm.ErrThinkingRefused) && l.dropThinking(messages) {
				// The run changed what came before its own thinking: it took a
				// sandbox, compacted, or left out older results. It goes on
				// without that thinking, and the refused call is handed back
				// its turn.
				l.turns--
				continue
			}
			if status := providersecret.KeyRefusal(err); status != 0 {
				// The vendor refused the row's key: the thread and the caller
				// get the plain refusal and what to do, and the vendor's own
				// words go to the log.
				l.ds.svc.log.Warn("substrate: the vendor refused an llm/provider row's key",
					"repository", l.ds.info.ID, "provider", l.provider.id, "status", status, "error", err.Error())
				refusal := l.ds.keyRefusal(l.provider, status)
				fail := turnFailure{cause: substrate.CauseProviderKeyRefused}
				if serr := l.settleAfterFailure(ctx, fail, refusal.Error(), reply); serr != nil {
					return nil, failed(fail, errors.Join(refusal, serr))
				}
				return nil, failed(fail, refusal)
			}
			// The cause is the wire's own sorting of the failure, and the
			// reason the words the thread may keep (agentcause.go). What the
			// call streamed before it failed is kept as the turn's reply,
			// written before the settle: a provider that drops the
			// connection after three paragraphs costs the fourth, not all.
			fail, words := l.modelFailure(err)
			reply, _ = l.keepPartial(ctx, cutByFailure)
			serr := l.settleAfterFailure(ctx, fail, words, reply)
			fail.continues = l.goingOn
			if isAllowance(err) {
				// The allowance's own refusal, whose sentinel the entries
				// answer by.
				return nil, failed(fail, errors.Join(err, serr))
			}
			if l.provider.operator != nil {
				// The endpoint's answer stays out of the error too.
				return nil, failed(fail, errors.Join(fmt.Errorf("agent %s: llm: %s", l.ag.Identity(), words), serr))
			}
			return nil, failed(fail, errors.Join(fmt.Errorf("agent %s: llm: %w", l.ag.Identity(), err), serr))
		}
		content, calls, usage := res.Content, res.ToolCalls, res.Usage
		l.measureContext(request, usage)
		l.reasoning.settle(res.Reasoning)
		if len(calls) == 0 {
			// Keep even an empty cut row. Its ordinal says which messages
			// the call read, and a continue can reuse the completed tools.
			cutBy = cutOf(res.Stop)
			props := map[string]any{"role": "assistant", "content": content}
			l.stampCut(props, cutBy)
			l.mentions = l.stampMentions(ctx, props, content, messages)
			if err := l.putReply(ctx, l.reasoning.stamp(props)); err != nil {
				return nil, l.failWrite(ctx, err)
			}
			status, reply = threadOK, content
			messages = append(messages, llm.Message{
				Role: llm.RoleAssistant, Content: content, Reasoning: res.Reasoning, ReasoningBlocks: res.ReasoningBlocks,
			})
			// A completed call may have spent its whole allowance before
			// producing any visible text. Settle with its tally and effects:
			// returning a transport error could retry work already done.
			if strings.TrimSpace(content) == "" {
				switch cutBy {
				case cutByLength:
					status, reason = threadOverBudget, reasonOutputLimit
				case cutByFilter:
					status, reason = threadError, "the provider withheld the entire reply"
					l.failure = turnFailure{cause: substrate.CauseOutputFiltered}
				}
			}
			break
		}
		callsJSON := make([]any, 0, len(calls))
		lines := make([]substrate.ToolLine, len(calls))
		for i, tc := range calls {
			lines[i] = l.lineOf(tc)
			call := map[string]any{"id": tc.ID, "name": tc.Name, "arguments": tc.Arguments, "line": lineProps(lines[i])}
			if callable := l.byName[tc.Name].callable(); callable != "" {
				call["callable"] = callable
			}
			callsJSON = append(callsJSON, call)
		}
		props := map[string]any{"role": "assistant", "toolCalls": callsJSON}
		if content != "" {
			props["content"] = content
		}
		l.stampCut(props, cutOf(res.Stop))
		if err := l.putReply(ctx, l.reasoning.stamp(props)); err != nil {
			return nil, l.failWrite(ctx, err)
		}
		// The signed or unsigned thinking rides this run's tail alone, never the
		// row: the next request needs it beside the tool results, and no later
		// run replays it.
		messages = append(messages, llm.Message{
			Role: llm.RoleAssistant, Content: content, ToolCalls: calls,
			Reasoning: res.Reasoning, ReasoningBlocks: res.ReasoningBlocks,
		})
		// Every row's ordinal is reserved in call order before anything
		// dispatches, so the tool rows and their events read in the order the
		// model asked, whatever finishes first.
		batch := make([]*toolRun, len(calls))
		for i, tc := range calls {
			batch[i] = &toolRun{call: tc, line: lines[i], turn: l.takeTurn()}
		}
		// handsOver is set where the batch spends the last tool call of a run
		// whose work goes on.
		handsOver := false
		for _, span := range partitionCalls(l.concurrentSafe(calls)) {
			run := batch[span[0]:span[1]]
			// The budget is charged in call order before the run launches, so
			// which calls it refuses never depends on which finished first.
			for _, c := range run {
				if req.DisableTools {
					// A provider may ignore tool_choice. Pair the call
					// with a refusal without dispatching it.
					if answerOnly {
						reason = reasonMaxToolCalls + " (only the reply can continue after the tools ran)"
						c.out = toolError("continuing a cut reply cannot run tools again")
					} else {
						c.out = toolError("the chat reached its turn limit before this call could run")
					}
					c.refused = true
					continue
				}
				if l.toolCalls >= max(l.limits.MaxToolCalls, granted) {
					// The v4 lesson: refuse with a synthetic result the model
					// SEES, so it can land a final reply instead of a silent
					// truncation. MaxTurns and the deadline still bound a model
					// that ignores the signal.
					c.out, c.ok = toolError(fmt.Sprintf("tool-call budget exhausted (max %d) — stop calling tools and write your final reply", l.limits.MaxToolCalls)), false
					c.refused = true
					if reason == "" {
						reason = fmt.Sprintf("%s (%d)", reasonMaxToolCalls, l.limits.MaxToolCalls)
						next, _ := l.goesOn(lctx)
						handsOver = next != nil
					}
					if handsOver {
						c.out = toolError("this run's tool calls are used up. The work goes on by itself in a new run: make this call there if it is still needed")
					}
					continue
				}
				l.toolCalls++
				c.seq = l.toolCalls
			}
			l.dispatchRun(lctx, run)
			for _, c := range run {
				// `ok` is stored, not inferred: a replayed transcript otherwise has
				// to sniff the failure envelope out of the payload, and a
				// successful result carrying an `error` key would counterfeit it.
				toolProps := map[string]any{
					"role": "tool", "content": c.out, "toolCallId": c.call.ID, "name": c.call.Name, "ok": c.ok,
				}
				var images []string
				if c.ok && c.tool.mcp != nil {
					images = resultImages(c.out)
					stampImages(toolProps, images)
				}
				if callable := l.byName[c.call.Name].callable(); callable != "" {
					toolProps["callable"] = callable
				}
				// The dispatch's committed writes, as changelog addresses: what a
				// reader resolves instead of parsing the payload. Only committed
				// entries land here (inTx flushes the sink after commit), so a
				// failed call stamps nothing. The same entries join the chain's
				// tally before the row is written, so a caller's summary counts
				// them even where this row fails to land.
				l.in.tally.addChanges(c.changes)
				if len(c.changes) > 0 {
					toolProps["changes"] = changeProps(c.changes)
				}
				if c.writes != nil {
					toolProps["subagentWrites"] = c.writes
				}
				toolProps["ran"] = map[string]any{
					"startedAt": c.startedAt.Format(time.RFC3339Nano), "finishedAt": c.finishedAt.Format(time.RFC3339Nano),
				}
				jobStarted := nowUTC()
				if c.job != nil {
					toolProps["job"] = jobProps(jobWorking, jobStarted, time.Time{})
				}
				wctx, done := l.writeContext(ctx)
				row, err := l.putMessageTurn(wctx, l.actor, c.turn, toolProps)
				done()
				if err != nil {
					return nil, l.failWrite(ctx, err)
				}
				if c.job != nil {
					l.startJob(c, row, jobStarted)
				}
				messages = append(messages, llm.Message{
					Role: llm.RoleTool, ToolCallID: c.call.ID, ToolName: c.call.Name, Content: c.out, ImageDigests: images,
					Failed: !c.ok,
				})
			}
		}
		if err := l.publishSandboxChoice(lctx); err != nil && lctx.Err() == nil {
			// The conversation is bound to its sandbox and the run has none
			// of its tools: the next run builds them from the stored choice.
			return nil, l.failWrite(ctx, err)
		}
		l.publishEvidenceReader()
		// Jobs that finished meanwhile follow the batch's results.
		read := len(messages)
		messages = l.deliverJobs(messages)
		l.markPlan(batch, len(messages) > read)
		if stopped, why := l.stopReason(ctx); stopped {
			status, reason = threadStopped, why
			break loop
		}
		if req.DisableTools || handsOver {
			break loop
		}
		if l.warnedAt == l.turns {
			// Told that no turn with tools follows, the agent saved the plan
			// its work lacked: the next run takes it from here.
			if next, _ := l.goesOn(lctx); next != nil {
				break loop
			}
		}
		if lctx.Err() != nil || final {
			reason = deadlineReason(final)
			break loop
		}
	}
	if status == threadOverBudget && reason == "" {
		reason = fmt.Sprintf("max turns reached (%d)", l.limits.MaxTurns)
	}
	if status == threadOverBudget && !answerOnly && reason != reasonOutputLimit {
		if l.next, _ = l.goesOn(ctx); l.next == nil && l.promised != nil {
			// The last turn left its plan no step to do, and the request no
			// reply: the next run gives it.
			l.next = &nextRun{plan: l.promised.plan, planSteps: l.promised.planSteps, continuation: l.promised.continuation}
		}
	}
	if status == threadOK && cutBy == "" && strings.TrimSpace(reply) != "" && l.stopRequested() == "" {
		l.savePlanAtSettle(ctx, messages)
	}
	if (status == threadOK || l.next != nil) && l.stopRequested() == "" {
		// Before the result and the settle, so the summarizer's tokens land
		// in the same tally.
		l.compactAtSettle(ctx, reply)
	}
	// The stop decision is made here, after the last step before the settle
	// writes the terminal status: a stop that came while the turn finished
	// on its own (its last write, the settle-time compaction) still decides
	// it, so the thread settles `stopped`, keeping the reply it got.
	if why := l.stopRequested(); why != "" && status != threadStopped {
		status, reason = threadStopped, why
	}
	res = &substrate.AgentResult{
		Reply: reply, CutBy: cutBy, Thread: l.threadID, Status: status, Reason: reason,
		Turns: l.turns, ToolCalls: l.toolCalls,
		Effects: l.in.tally.effectsTotal(), Mentions: l.mentions,
	}
	// The result's tally is the ROOT roll-up when this loop is the root, its
	// own spend when it is a sub-agent (the parent keeps rolling).
	if l.in.parent == "" && l.in.mode != agentModeSubagent {
		res.PromptTokens, res.CompletionTokens, _, _, res.CostUSD = l.in.tally.usage()
		res.EffectsByAction = l.in.tally.effects
	} else {
		res.PromptTokens, res.CompletionTokens = l.prompt, l.completion
		res.CostUSD = l.cost
	}
	res.TotalTokens = res.PromptTokens + res.CompletionTokens
	// The delivery's completion rides the thread's settling transaction.
	// It is handed what the settle writes: a stop that lands during the
	// settle changes the status, and the outcome the completion stores (a
	// direct call's idempotent answer) is the one the thread settled with.
	var complete func(t *txn, status, reason string, cause turnFailure) error
	if l.in.complete != nil {
		complete = func(t *txn, status, reason string, cause turnFailure) error {
			res.Status, res.Reason, res.Cause, res.RetryAfter = status, reason, cause.cause, cause.retryAfter
			res.AllowanceLimit = cause.limit
			return l.in.complete(t, res)
		}
	}
	sctx, cancelSettle := l.settleContext(ctx)
	defer cancelSettle()
	if status == threadStopped && reason == reasonShutdown && !answerOnly {
		l.next, _ = l.goesOn(sctx)
	}
	held, err := l.settle(sctx, status, reason, reply, complete)
	if err != nil {
		// The terminal patch rolled back with the completion: settle the
		// thread as an error in a transaction of its own, on a budget of its
		// own (the first may have spent it), so it does not stay `running`
		// under its lease.
		fail := turnFailure{cause: substrate.CauseWriteFailed}
		said := l.sayable("the settle", err)
		if serr := l.settleAfterFailure(ctx, fail, said.Error(), reply); serr != nil {
			l.ds.svc.log.Warn("substrate: settling a thread whose completion failed", "thread", l.threadID, "error", serr)
		}
		return nil, failed(fail, said)
	}
	status, res.Status, res.Reason = l.settledStatus, l.settledStatus, l.settledReason
	res.Cause, res.RetryAfter = l.settledCause.cause, l.settledCause.retryAfter
	res.AllowanceLimit = l.settledCause.limit
	res.Continues = l.goingOn
	// The settle-time re-check: a resolution that landed MID-turn lost the
	// lease to this very run, so its resume was dropped. The rows are right
	// there — pick them up with a fresh continuation instead of waiting for
	// the sweep (agentdecision.go). A stopped or failed thread leaves any
	// unread messages for the person's next word. A settle that lost its
	// lease leaves the thread to the run that claimed it.
	if held && (status == threadOK || status == threadOverBudget) && l.stopRequested() == "" {
		if len(l.unread) > 0 {
			// Messages the run never read start the next turn, which replays
			// every row, a resolution that landed meanwhile among them. It
			// is given a moment to take the thread before this turn's
			// clients are told it is done, so their next attach finds it.
			select {
			case <-l.ds.startQueuedTurn(l.threadID, l.unread[0]):
			case <-time.After(queuedTurnOpenWait):
			}
		} else if opened := l.recheckResolutions(); l.goingOn {
			select {
			case <-opened:
			case <-time.After(queuedTurnOpenWait):
			}
		}
	}
	l.event(substrate.AgentEvent{Kind: substrate.AgentEventDone, Result: res})
	l.titleAfterFirstTurn(status, reply)
	return res, nil
}

// stopReason reports whether the detached turn this run belongs to was
// stopped or ended by the shutdown, and the reason it settles with: the
// actor that stopped it, or the shutdown. A run outside a detached turn is
// never stopped; its context ending is the caller's.
func (l *agentLoop) stopReason(ctx context.Context) (bool, string) {
	h := l.in.stopHub
	if h == nil || ctx.Err() == nil || !h.ended() {
		return false, ""
	}
	if actor := h.stopper(); actor != "" {
		return true, reasonStoppedBy(actor)
	}
	return true, reasonShutdown
}

// stopRequested is the reason a stop of the detached turn this run belongs
// to settles with, or "" when nobody asked for one. Unlike stopReason it
// does not need the run's context to have ended: a stop that lands while the
// turn writes its last row still decides how it settles.
func (l *agentLoop) stopRequested() string {
	if h := l.in.stopHub; h != nil {
		if actor := h.stopper(); actor != "" {
			return reasonStoppedBy(actor)
		}
	}
	return ""
}

// failWrite settles the thread `error` after one of the loop's own message
// writes failed, so the thread does not stay `running` under its lease and a
// stop does not answer that nothing runs.
func (l *agentLoop) failWrite(ctx context.Context, err error) error {
	fail := turnFailure{cause: substrate.CauseWriteFailed}
	said := l.sayable("a message write", err)
	if serr := l.settleAfterFailure(ctx, fail, "message write failed: "+said.Error(), ""); serr != nil {
		l.ds.svc.log.Warn("substrate: settling a thread after a failed message write", "thread", l.threadID, "error", serr)
	}
	return failed(fail, said)
}

// settleAfterFailure settles the thread `error` with reason, and with fail's
// cause, after a write, a read or a model call of the run failed. Like every settle, it leaves the
// status of a thread another run claimed since alone (settle). A settle that
// fails anyway leaves reason for settleLostThreads, which otherwise could
// only say that the run was lost.
//
// A detached turn settles on a context of its own: its run context may have
// ended and a failed write's budget is spent. That settle goes ahead of
// queued background writers and waits up to agentChatWriteTimeout,
// because the usual cause is a burst of background writes on the changelog
// lock. A call or a triggered run keeps its settle on its caller's context
// (decision 0169; 0151 owns what a shutdown leaves of those).
func (l *agentLoop) settleAfterFailure(ctx context.Context, fail turnFailure, reason, reply string) error {
	l.failure = fail
	sctx := ctx
	if l.in.stopHub != nil {
		timeout := l.ds.failedSettleTimeout
		if timeout <= 0 {
			timeout = agentChatWriteTimeout
		}
		var cancel context.CancelFunc
		sctx, cancel = context.WithTimeout(withForegroundWrites(context.WithoutCancel(ctx)), timeout)
		defer cancel()
	}
	if unfinished(threadError, fail.cause) && time.Duration(fail.retryAfter)*time.Second < nextRunWindow {
		l.next, _ = l.goesOn(sctx)
	}
	_, err := l.settle(sctx, threadError, reason, reply, nil)
	if errors.Is(err, errHandGone) {
		// The run's own hand writes nothing once its code is gone (a
		// publish or an uninstall while it ran), so the engine settles its
		// thread, and the person reads why at once rather than at the
		// reaper's sweep.
		hand := l.actor
		l.actor, l.next = substrate.ActorSystem, nil
		_, err = l.settle(sctx, threadError, reason, reply, nil)
		l.actor = hand
	}
	if err != nil {
		l.ds.noteLostRun(l, reason)
	}
	return err
}

// writeContext is the context one of the loop's own writes runs on. A
// detached turn's writes run past its stop and the shutdown, each within
// its own budget, so a stop mid-turn still leaves a settled thread and a
// stuck write cannot hold the turn for good. Every other run writes on ctx,
// as before (decision 0151 owns what a shutdown leaves of those).
func (l *agentLoop) writeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if l.in.stopHub == nil {
		return ctx, func() {}
	}
	ctx = context.WithoutCancel(ctx)
	timeout := agentSettleTimeout
	// Only the interactive root writes on behalf of a waiting person. Keep
	// helper runs, automatic resumes and the tools themselves in the queue.
	if l.in.hub != nil && !l.in.resume {
		ctx = withForegroundWrites(ctx)
		// Keep the usual stop/settle grace, but never extend it past the
		// turn lease just to give a fresh reply the full two minutes.
		timeout = max(timeout, min(agentChatWriteTimeout, time.Until(l.leaseAt)))
	}
	if l.ds.agentWriteTimeout > 0 {
		timeout = l.ds.agentWriteTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

// settleContext is the context a run's settle writes on: writeContext, so a
// detached turn's settle never runs on a canceled context.
func (l *agentLoop) settleContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return l.writeContext(ctx)
}

// The ways a reply is cut short, as an assistant row's `cutBy` says them
// (decision 0317). A row with none is a reply the model finished.
const (
	propCutBy = "cutBy"
	// cutByLength is the model's output limit, or its context window.
	cutByLength = "length"
	// cutByFilter is the provider withholding the rest.
	cutByFilter = "filter"
	// cutByStop is the run ending the call: a hand's stop, a shutdown, or
	// the run's own deadline.
	cutByStop = "stop"
	// cutByFailure is the call failing after it had streamed text.
	cutByFailure = "failure"
)

// cutOf is the `cutBy` of a reply the model's call returned with the wire's
// stop reason: "" for one it finished, or ended to call tools.
func cutOf(stop string) string {
	switch stop {
	case llm.StopLength:
		return cutByLength
	case llm.StopFilter:
		return cutByFilter
	}
	return ""
}

// A continue of a cut answer after tools may finish the prose, but must
// not repeat the work. Inspect the rows even when replayTools omits the
// exchanges from the model's history. A later user or resolution row
// starts new work, and a summary never does.
func cutReplyAfterTools(rows []threadRow) bool {
	cut := false
	for _, row := range slices.Backward(rows) {
		switch row.role() {
		case msgRoleSummary:
			continue
		case "assistant":
			// A tool request refused during a previous continue must
			// not restore tool access on the next one.
			if row.props["toolCalls"] != nil {
				continue
			}
			switch row.props[propCutBy] {
			case cutByLength, cutByFilter:
				cut = true
			case nil:
				return false
			}
		case "tool":
			if cut {
				return true
			}
		default:
			return false
		}
	}
	return false
}

// stampCut writes how a reply was cut short into its row's properties. A
// repository whose stored message kind predates the property (a shipped
// upgrade that has not landed) writes the row without it: the reply must
// land whatever the declaration says.
func (l *agentLoop) stampCut(props map[string]any, cut string) {
	if cut == "" {
		return
	}
	ty, ok := l.ds.registry().ByIdentity(typeMessage)
	if !ok {
		return
	}
	if _, declared := ty.Prop(propCutBy); declared {
		props[propCutBy] = cut
	}
}

// keepPartial writes what the current completion streamed before it was cut
// short as the turn's assistant row, at the ordinal its deltas carried, and
// answers that text and its cut, both empty when nothing streamed. A
// failed write is logged and the caller still settles the thread.
func (l *agentLoop) keepPartial(ctx context.Context, cut string) (string, string) {
	text := l.partial.String()
	// Nothing but whitespace is no reply: a provider refuses an assistant
	// message of it when the thread is next replayed.
	if strings.TrimSpace(text) == "" {
		return "", ""
	}
	props := l.reasoning.stamp(map[string]any{"role": "assistant", "content": text})
	l.stampCut(props, cut)
	if err := l.putReply(ctx, props); err != nil {
		l.ds.svc.log.Warn("substrate: a chat turn's partial reply was not written",
			"thread", l.threadID, "cutBy", cut, "error", err)
	}
	// Written once: a later path of the same run must not write it again.
	l.partial.Reset()
	return text, cut
}

// putReply writes the current completion's assistant row at the ordinal its
// deltas carried, then releases the reservation.
func (l *agentLoop) putReply(ctx context.Context, props map[string]any) error {
	wctx, done := l.writeContext(ctx)
	defer done()
	turn := l.reserveReplyTurn()
	l.replyTurn, l.turnStreamed = -1, false
	return l.putMessageAt(wctx, l.actor, turn, props)
}

// takeTurn draws the next message ordinal.
func (l *agentLoop) takeTurn() int {
	l.turnMu.Lock()
	defer l.turnMu.Unlock()
	n := l.turn
	l.turn++
	return n
}

// reserveReplyTurn is the current completion's ordinal, drawn on first use.
func (l *agentLoop) reserveReplyTurn() int {
	if l.replyTurn < 0 {
		l.replyTurn = l.takeTurn()
	}
	return l.replyTurn
}

// reserveTurnAfter draws an ordinal for a row another writer puts on the
// running loop's thread: at least next (what the stored rows imply), and
// past every ordinal the loop has drawn, so the loop's later rows follow it.
func (l *agentLoop) reserveTurnAfter(next int) int {
	l.turnMu.Lock()
	defer l.turnMu.Unlock()
	n := max(next, l.turn)
	l.turn = n + 1
	return n
}

// effectiveEmit intersects an agent's declared emit with the inherited
// ceiling: a sub-agent may never write a type its calling chain could not.
//
// Both sides may be globs (record 0080), so the intersection is by
// SUBSUMPTION rather than string equality: the patterns form a prefix
// lattice, so one entry meets another as the narrower of the two, and as
// nothing at all when neither covers the other. Keeping it symbolic is what
// lets the ceiling hold without enumerating the registry — and what keeps it
// right for a kind that does not exist yet.
func effectiveEmit(own, ceiling []string, ceilinged bool) []string {
	if !ceilinged {
		return own
	}
	out := make([]string, 0, len(own))
	seen := map[string]bool{}
	for _, o := range own {
		for _, c := range ceiling {
			narrower := ""
			switch {
			case vocabulary.GrantSubsumes(c, o):
				narrower = o
			case vocabulary.GrantSubsumes(o, c):
				narrower = c
			default:
				continue
			}
			if !seen[narrower] {
				seen[narrower] = true
				out = append(out, narrower)
			}
		}
	}
	return out
}

// emitAllows holds a type to the loop's EFFECTIVE emit set.
func (l *agentLoop) emitAllows(ident string) bool {
	for _, t := range l.emit {
		if vocabulary.GrantMatches(t, ident) {
			return true
		}
	}
	return false
}

// charge adds one completion's usage to the thread's counters and the root
// tally, priced at the provider row's rate for the model. A Partial usage
// adds the counts it carries.
func (l *agentLoop) charge(usage *llm.Usage) {
	if usage == nil {
		return
	}
	turnCost := l.provider.pricing[l.model].forTTL(l.cache().TTL).cost(usage)
	l.prompt += usage.PromptTokens
	l.completion += usage.CompletionTokens
	l.cacheRead += usage.CacheReadTokens
	l.cacheWrite += usage.CacheWriteTokens
	l.cost += turnCost
	l.countUsage(usage, turnCost)
	t := l.in.tally
	t.mu.Lock()
	t.prompt += usage.PromptTokens
	t.completion += usage.CompletionTokens
	t.cacheRead += usage.CacheReadTokens
	t.cacheWrite += usage.CacheWriteTokens
	t.cost += turnCost
	t.mu.Unlock()
	l.ds.spend.charge(l.in.tally.spend, turnCost)
}

func (l *agentLoop) event(ev substrate.AgentEvent) {
	if l.in.emit != nil {
		l.in.emit(ev)
	}
}

// toolStarted emits a call's start, stamped with the server's clock: a
// client times a running call from it, and a replay to a late attacher
// carries the same instant. The call ID rides both sides of the lifecycle: a
// turn may dispatch one tool several times, so a client pairing by NAME
// settles the wrong card.
func (l *agentLoop) toolStarted(c *toolRun) {
	if l.in.emit == nil {
		return
	}
	at := nowUTC()
	l.in.emit(substrate.AgentEvent{
		Kind: substrate.AgentEventToolStarted, ID: c.call.ID, Tool: c.call.Name, Callable: l.byName[c.call.Name].callable(),
		Args: c.call.Arguments, Line: &c.line, Turn: c.turn, StartedAt: &at,
	})
}

// toolFinished emits a call's end, with the instants its own dispatch
// started and ended: the event goes out in call order once every call
// before it settled too, so its own arrival times nothing. job is the state
// of a background job the call started, `working`, or empty.
func (l *agentLoop) toolFinished(c *toolRun, job string) {
	if l.in.emit == nil {
		return
	}
	ok := c.ok
	started, finished := c.startedAt, c.finishedAt
	l.in.emit(substrate.AgentEvent{
		Kind: substrate.AgentEventToolFinished, ID: c.call.ID, Tool: c.call.Name, Callable: l.byName[c.call.Name].callable(),
		OK: &ok, Output: c.out, Line: &c.line, Turn: c.turn, Job: job, StartedAt: &started, FinishedAt: &finished,
	})
}

// --- thread + message rows -------------------------------------------------------

// openThread mints (or continues) the thread and returns the chat history —
// prior user/assistant turns on a continued thread, and the new user message,
// whose row lands before the first completion. The system prompt is not a
// message: it rides llm.Request.System, and each wire places it.
func (l *agentLoop) openThread(ctx context.Context) ([]llm.Message, error) {
	l.openedAt = nowUTC()
	var messages []llm.Message
	if l.in.threadID != "" {
		// The lease FIRST: a second active turn is rejected before anything
		// lands on the thread.
		if err := l.claimThread(ctx); err != nil {
			return nil, err
		}
		// Registered before the rows are read: a resolution written into
		// the thread from here on draws its ordinal from this loop.
		l.ds.runningThreads.Store(l.threadID, l)
		l.ds.clearLostRun(l.threadID)
		if err := l.continuePinned(ctx, l.pinnedStored); err != nil {
			return nil, l.failWrite(ctx, err)
		}
		rows, err := l.loadThreadRows(ctx)
		if err == nil && l.in.resume {
			// A report may have landed since the starter read what waits.
			err = l.ds.joinWaiting(ctx, l.threadID, l.in.reportsSince)
		}
		if err != nil {
			fail := turnFailure{cause: substrate.CauseInternal}
			said := l.sayable("reading the thread", err)
			if serr := l.settleAfterFailure(ctx, fail, "reading the thread failed: "+said.Error(), ""); serr != nil {
				l.ds.svc.log.Warn("substrate: settling a thread whose rows could not be read", "thread", l.threadID, "error", serr)
			}
			return nil, failed(fail, said)
		}
		if l.sent {
			// The claim wrote this turn's user row, which is the run's own
			// turn below and not history it replays.
			rows = slices.DeleteFunc(rows, func(r threadRow) bool { return r.id == l.in.messageID })
		}
		// Nor is a message sent since the loop was registered: it is in the
		// queue, and the first call reads it from there (agentqueue.go).
		if queued := l.queuedIDs(); len(queued) > 0 {
			rows = slices.DeleteFunc(rows, func(r threadRow) bool { return slices.Contains(queued, r.id) })
		}
		for _, r := range rows {
			if r.role() == msgRoleSystem {
				l.consume(r.id)
			}
		}
		l.unreadFrom = time.Time{}
		history, origin, maxTurn := replayView(rows, l.replaysTools(), l.ds.svc.log)
		messages = append(messages, history...)
		l.rows, l.origin, l.historyLen = rows, origin, len(history)
		l.turnMu.Lock()
		l.turn = max(l.turn, maxTurn+1)
		l.turnMu.Unlock()
	} else {
		id, err := newID()
		if err != nil {
			return nil, err
		}
		l.threadID = id
		l.leaseAt = l.leaseUntil()
		props := map[string]any{
			// `agent` and `parent` are REFERENCES: a bare id, which each `kind:`
			// pin completes to the kind it pins.
			"agent": l.ag.Identity(), "provider": l.provider.id, "model": l.model, "mode": l.in.mode,
			"status": threadRunning, "agentDepth": l.in.depth,
			"startedAt":  nowUTC().Format(time.RFC3339Nano),
			"leaseUntil": l.leaseAt.Format(time.RFC3339Nano),
		}
		if l.in.parent == "" {
			l.in.autonomy = l.in.turnContext.autonomy
			if l.in.autonomy == "" && l.in.mode == agentModeChat {
				if l.in.autonomy, err = l.ds.startingReview(ctx, l.ag.Identity(), l.personalTurn(ctx)); err != nil {
					return nil, err
				}
			}
		}
		if l.in.autonomy != "" {
			props["autonomy"] = l.in.autonomy
		}
		l.in.storeWriteLimit(props)
		if l.in.parent != "" {
			props[threadRelPare] = l.in.parent
		}
		if l.provider.defaultModelRecord != "" {
			props["defaultModelRecord"] = l.provider.defaultModelRecord
		}
		if l.in.modelRecord != "" {
			props["modelRecord"] = l.in.modelRecord
		}
		if l.in.reasoningEffort != "" {
			props["reasoningEffort"] = l.in.reasoningEffort
		}
		pinEnvironment(props, l.in.environment)
		if l.in.environmentBinding != "" {
			props["environmentBinding"] = l.in.environmentBinding
		}
		if l.in.accountsRestricted && len(l.in.accounts) > 0 {
			accounts := make([]any, len(l.in.accounts))
			for i, a := range l.in.accounts {
				accounts[i] = a
			}
			props["accounts"] = accounts
		}
		if l.in.handoffFrom != "" {
			props["handedOffFrom"] = l.in.handoffFrom
		}
		if subject := l.provisionalSubject(); subject != "" {
			props[propThreadSubject] = subject
		}
		if pinned := l.openPinned(ctx); pinned != nil {
			props[propThreadPinned] = pinned
		}
		in := substrate.PutInput{Kind: typeThread, ID: id, Properties: props}
		if err := l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
			t.causedBy = l.in.causedBy
			if _, err := t.put(in); err != nil {
				return err
			}
			if l.in.onThread != nil {
				if err := l.in.onThread(t, id); err != nil {
					return err
				}
			}
			return l.putSentMessage(t)
		}); err != nil {
			return nil, err
		}
		l.ds.runningThreads.Store(l.threadID, l)
	}
	// A decision resume continues with NO new user turn: the system row the
	// decision wrote is already the thread's last message, replayed above.
	if l.in.user != "" || len(l.in.images) > 0 {
		userActor := l.in.userActor
		if userActor == "" {
			userActor = l.actor
		}
		if !l.sent {
			if err := l.putMessage(ctx, userActor, l.userRowProps()); err != nil {
				return nil, l.failWrite(ctx, err)
			}
		}
		messages = append(messages, llm.Message{Role: llm.RoleUser, Content: l.in.user, ImageDigests: l.in.images, Context: l.userContext().text})
	}
	return messages, nil
}

// userRowProps are the properties of the turn's user row, before its
// ordinal and its thread.
func (l *agentLoop) userRowProps() map[string]any {
	props := map[string]any{"role": "user", "content": l.in.user}
	stampImages(props, l.in.images)
	l.userContext().stamp(props)
	return props
}

// userContext is the block the turn's user row carries: the one the
// invocation rendered, saying so where the message answered a question in
// the person's own words (putSentMessage).
func (l *agentLoop) userContext() turnContext {
	if l.replied {
		return l.in.turnContext.answering(l.in.repliesTo)
	}
	return l.in.turnContext
}

// putSentMessage writes the user row of a message that names its own id
// (in.messageID), inside the transaction that claims or opens the thread: a
// record with the id then exists exactly when the turn was admitted, which
// is what lets a repeat of the request be told from a first send whatever
// happened in between (decision 0312). The write creates and never
// replaces: an id some record already holds fails the whole transaction,
// the claim with it. A turn with no chosen id writes its row after the
// claim, as before.
func (l *agentLoop) putSentMessage(t *txn) error {
	if l.in.messageID == "" || (l.in.user == "" && len(l.in.images) == 0) {
		return nil
	}
	// A message that names the question it answers resolves it here, with
	// its own row (decision record 0327). Whether the question still waits
	// is read first, under its lock, because the row says so to the model.
	l.replied = false
	var asked *int64
	if l.in.repliesTo != "" {
		var err error
		if asked, err = t.pendingQuestion(l.threadID, l.in.repliesTo); err != nil {
			return err
		}
		l.replied = asked != nil
	}
	turn, err := t.nextThreadTurn(l.threadID)
	if err != nil {
		return err
	}
	props := l.userRowProps()
	if hook := l.ds.agentRowWrite; hook != nil {
		if err := hook(t.ctx, props); err != nil {
			return err
		}
	}
	props["turn"] = turn
	props[msgRelThread] = l.threadID
	userActor := l.in.userActor
	if userActor == "" {
		userActor = l.actor
	}
	var unwritten int64
	if err := t.asActor(userActor, func() error {
		_, err := t.put(substrate.PutInput{Kind: typeMessage, ID: l.in.messageID, Properties: props, IfVersion: &unwritten})
		return err
	}); err != nil {
		return err
	}
	if l.replied {
		if err := t.replyToInteraction(l.in.repliesTo, l.in.messageID, asked, userActor); err != nil {
			return err
		}
	}
	l.turnMu.Lock()
	l.turn = max(l.turn, int(turn)+1)
	l.turnMu.Unlock()
	l.sent = true
	return nil
}

// recheckResolutions spawns a continuation when the settle found a system row
// this run never read: it landed after the run read its thread, and its resume
// lost the lease to this run. So it does from the row the settle wrote for work
// that goes on. The continuation goes through the same admission every resume
// does (budget, opt-out), so a settled thread with nothing new stays settled.
// The channel closes once the continuation holds the thread, or will not for
// now; nil is none.
func (l *agentLoop) recheckResolutions() <-chan struct{} {
	// A job's end posted after the settle is in the inbox, and one after the
	// close resumes the thread itself.
	first := l.closeJobs()
	if l.unreadReport != "" {
		first = l.unreadReport
	}
	if first == "" {
		return nil
	}
	return l.ds.resumeNotifiedThread(l.threadID, "", first)
}

// agentLeaseSlack pads the turn lease past the loop deadline, so only a
// crashed continuation's lease ever expires while its loop could still run.
const agentLeaseSlack = 30 * time.Second

func (l *agentLoop) leaseUntil() time.Time {
	return nowUTC().Add(time.Duration(l.ag.Budgets.DeadlineSeconds)*time.Second + agentLeaseSlack)
}

// claimThread takes the per-thread turn lease for a CONTINUED thread: the
// whole continuation runs under it, and a second concurrent turn is rejected
// — never interleaved. The row lock serializes two claimants; the loser sees
// `running` with a live lease and refuses. A stale lease (a crashed
// continuation past its deadline plus slack) is taken over.
func (l *agentLoop) claimThread(ctx context.Context) error {
	return l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		t.causedBy = l.in.causedBy
		// The shared registry-dependency lock before the row lock below, the
		// order every put takes (changelog < registry-dep < subject-type <
		// record, stated at rows.go changelogLockKey; inTx has taken the first):
		// the patch this transaction ends in takes it too, but only after the
		// row is held, and a vocabulary apply holding the exclusive side while
		// waiting on this row would deadlock against a transaction queueing for
		// the shared side with the row in hand.
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		claimRoot := l.in.root
		if claimRoot == "" {
			claimRoot = l.in.threadID
		}
		if _, closing := l.ds.closingWorkspaces.Load(claimRoot); closing {
			return fmt.Errorf("%w: a sandbox in this thread is closing", substrate.ErrConflict)
		}
		if err := t.lockRecord(eref{Kind: typeThread, ID: l.in.threadID}); err != nil {
			return err
		}
		row, err := t.loadRow(eref{Kind: typeThread, ID: l.in.threadID}, true)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil || row.Kind != typeThread {
			return fmt.Errorf("%w: thread %s", substrate.ErrNotFound, l.in.threadID)
		}
		// `agent` is a reference — a {kind, id} pair — so the ownership check
		// reads the id it names, not the value's spelling.
		if agent := referenceID(row.Props["agent"]); agent != l.ag.Identity() {
			return fmt.Errorf("%w: thread %s belongs to agent %q — open a new thread", substrate.ErrValidation, l.in.threadID, agent)
		}
		if threadEnvironment(row) != l.in.environment ||
			!slices.Equal(normalizeAccounts(anyStrings(row.Props["accounts"])), l.in.accounts) {
			return fmt.Errorf("%w: thread %s session configuration changed", substrate.ErrValidation, l.in.threadID)
		}
		// Checked under the row lock, so a resume admitted just before a
		// stop settled still finds the stop.
		status, _ := row.Props["status"].(string)
		if status == threadStopped && l.in.resume && !stoppedByShutdown(row) {
			return fmt.Errorf("%w: thread %s", errResumeStopped, l.in.threadID)
		}
		if status == threadRunning {
			if until, _ := row.Props["leaseUntil"].(string); until != "" {
				if at, perr := time.Parse(time.RFC3339Nano, until); perr == nil && nowUTC().Before(at) {
					return fmt.Errorf("%w: %w: thread %s already has a running turn — wait for it to settle", substrate.ErrConflict, substrate.ErrThreadBusy, l.in.threadID)
				}
			}
			// No lease, or an expired one: a crashed turn — take over.
		}
		// Under the row lock too: a continue takes up unfinished work, and a
		// thread whose last turn finished has none, unless its reply was cut
		// short with some text, which still settles `ok`.
		// Or one that holds a message nothing answered: one sent while the
		// last turn ran, whose own turn never started (decision 0318).
		if l.in.continued && status == threadOK || l.in.unanswered {
			waiting, err := t.unansweredMessages(l.in.threadID)
			if err != nil {
				return err
			}
			// The turn those messages start is the one a settle that left
			// them asked for: the thread is as that settle left it, and
			// holds the very messages whose senders the turn is held to.
			// Anything else is another turn's doing, and that turn's settle
			// starts what its own messages ask for.
			if l.in.unanswered && (status != threadOK && status != threadOverBudget || !slices.Equal(waiting, l.in.startsFrom)) {
				return errNothingUnanswered
			}
			if l.in.continued && len(waiting) == 0 {
				cut, err := t.lastReplyCut(l.in.threadID)
				if err != nil {
					return err
				}
				if !cut {
					return fmt.Errorf("%w: %w: thread %s: send a message to go on", substrate.ErrConflict, substrate.ErrNothingToContinue, l.in.threadID)
				}
			}
		}
		l.threadID = l.in.threadID
		l.leaseAt = l.leaseUntil()
		l.pinnedStored = row.Props[propThreadPinned]
		t.claiming = true
		props := map[string]any{"status": threadRunning, "leaseUntil": l.leaseAt.Format(time.RFC3339Nano)}
		if stored := propString(row, "environmentBinding"); stored != "" && stored != l.in.environmentBinding {
			return fmt.Errorf("%w: sandbox destination changed", substrate.ErrForbidden)
		} else if stored == "" && l.in.environmentBinding != "" {
			props["environmentBinding"] = l.in.environmentBinding
		}
		// The thread names what it runs on: the record, and its row and model.
		if l.in.namedModel {
			props["modelRecord"], props["provider"], props["model"] = l.in.modelRecord, l.provider.id, l.model
		}
		if l.in.namedReasoning && l.in.reasoningEffort != propString(row, "reasoningEffort") {
			props["reasoningEffort"] = l.in.reasoningEffort
		}
		l.unreadFrom, _ = unreadSince(row)
		l.holdToThread(row)
		if err := l.claimToolReview(t, row, props); err != nil {
			return err
		}
		if _, err = t.patch(eref{Kind: typeThread, ID: l.threadID}, substrate.PatchInput{Properties: props}); err != nil {
			return err
		}
		// The claim is that one patch: a later write of the thread in this
		// transaction (the count of what waits on a person, where the
		// message answers a question) is not it.
		t.claiming = false
		return l.putSentMessage(t)
	})
}

// errNothingUnanswered ends the turn that messages sent while the last one
// ran would start, where the thread no longer holds those messages
// unanswered as its starter read them: another turn read them first, or
// left others.
var errNothingUnanswered = errors.New("the thread does not hold the messages this turn was started for, waiting for an answer")

// unansweredMessages are the ids of the thread's messages of a person that
// no reply came after, oldest first: the user rows whose ordinal is past
// every assistant row's (unansweredRows reads the same off loaded rows). By
// ordinal, never by creation: a message sent while a reply streamed was
// created before the reply's row and is the later turn, and the results of
// calls under way when it was sent come after it.
func (t *txn) unansweredMessages(threadID string) ([]string, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(t.ctx, t.tx, b, "e", threadID)
	if err != nil {
		return nil, err
	}
	replies, err := threadMessagesWhere(t.ctx, t.tx, b, "a", threadID)
	if err != nil {
		return nil, err
	}
	rows, err := t.query(`
		SELECT e.id FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' = 'user'
		  AND (e.props->>'turn')::bigint > (
		    SELECT coalesce(max((a.props->>'turn')::bigint), -1) FROM records a
		    WHERE a.kind = `+kind+` AND a.deleted_at IS NULL AND `+replies+`
		      AND a.props->>'role' = 'assistant')
		ORDER BY (e.props->>'turn')::bigint, e.created_at, e.id`,
		b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// lastReplyCut reports whether the thread's newest turn is an assistant
// reply that was cut short (`cutBy`). The engine's own rows, a summary and a
// resolution's system row, are not turns of the conversation and are passed
// over.
func (t *txn) lastReplyCut(threadID string) (bool, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(t.ctx, t.tx, b, "e", threadID)
	if err != nil {
		return false, err
	}
	var role, cut string
	err = t.row(`
		SELECT coalesce(e.props->>'role', ''), coalesce(e.props->>'`+propCutBy+`', '') FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND coalesce(e.props->>'role', '') NOT IN (`+b.arg(msgRoleSystem)+`, `+b.arg(msgRoleSummary)+`)
		ORDER BY (e.props->>'turn')::bigint DESC, e.created_at DESC LIMIT 1`,
		b.args...).Scan(&role, &cut)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return role == "assistant" && cut != "", nil
}

// loadThreadRows reads a continued thread's message rows in the order the
// model read them (creation order, but for a message sent while a turn ran:
// replayOrder), every role included: replay (replayView) and compaction
// planning both work from them.
func (l *agentLoop) loadThreadRows(ctx context.Context) ([]threadRow, error) {
	return l.ds.threadRows(ctx, l.threadID)
}

// threadRows is loadThreadRows for the thread threadID.
func (ds *dataset) threadRows(ctx context.Context, threadID string) ([]threadRow, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, ds.db, b, "e", threadID)
	if err != nil {
		return nil, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT e.id, e.props FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		ORDER BY e.created_at, e.id`,
		b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []threadRow
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var props map[string]any
		if err := json.Unmarshal(raw, &props); err != nil {
			return nil, err
		}
		// A notice that the chat waits is for the owner, not the model.
		if isResumeNotice(props) {
			continue
		}
		out = append(out, threadRow{id: id, props: props})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	replayOrder(out)
	return out, nil
}

// threadMessagesWhere renders, into b, the predicate selecting one thread's
// message rows from the records table aliased `alias`. It reads the thread
// through refs (refsAtSiteSQL): under row level security a containment probe
// of `props` reads every message the repository keeps, once per read, and
// nextThreadTurn runs it inside a write, under the changelog lock. While a
// re-derivation still owes the message kind's `thread` refs rows, the row's
// own properties decide, as condReference falls back.
func threadMessagesWhere(ctx context.Context, x dbx, b *builder, alias, threadID string) (string, error) {
	return threadRecordsWhere(ctx, x, b, alias, []string{typeMessage}, threadID)
}

func (l *agentLoop) putMessage(ctx context.Context, actor substrate.Actor, props map[string]any) error {
	_, err := l.putMessageID(ctx, actor, props)
	return err
}

// putMessageID is putMessage returning the minted row id.
func (l *agentLoop) putMessageID(ctx context.Context, actor substrate.Actor, props map[string]any) (string, error) {
	return l.putMessageTurn(ctx, actor, l.takeTurn(), props)
}

// putMessageAt writes a message row at an ordinal already drawn.
func (l *agentLoop) putMessageAt(ctx context.Context, actor substrate.Actor, turn int, props map[string]any) error {
	_, err := l.putMessageTurn(ctx, actor, turn, props)
	return err
}

func (l *agentLoop) putMessageTurn(ctx context.Context, actor substrate.Actor, turn int, props map[string]any) (string, error) {
	id, err := newID()
	if err != nil {
		return "", err
	}
	if hook := l.ds.agentRowWrite; hook != nil {
		if err := hook(ctx, props); err != nil {
			return "", err
		}
	}
	props["turn"] = turn
	// The thread is a REFERENCE: a bare id, which the `kind:` pin completes.
	props[msgRelThread] = l.threadID
	return id, l.putRow(ctx, actor, substrate.PutInput{
		Kind: typeMessage, ID: id, Properties: props,
	})
}

// propThreadLastReply is the thread's preview of its last reply, cut to
// lastReplyRunes. A settle with no reply text leaves the previous one.
const (
	propThreadLastReply = "lastReply"
	lastReplyRunes      = 240
)

// lastReplyOf is the preview a settle writes: the reply's text with its
// whitespace collapsed, cut to lastReplyRunes; empty when there is none.
func lastReplyOf(reply string) string {
	return cutRunes(strings.Join(strings.Fields(reply), " "), lastReplyRunes)
}

// settle writes the thread's final shape. Counters ACCUMULATE onto whatever
// the row already carries, so a continued chat thread keeps one running
// total; the root thread additionally absorbs the whole chain's tally (cost
// rolls up — children settled before their caller's loop continues). The
// read-and-add runs under the row lock in ONE transaction, so no concurrent
// settle can lose an increment. `then` runs after the patch, in the same
// transaction: the delivery's completion on the returning path, nil
// otherwise.
//
// A row this run's lease no longer holds (holdsLease) takes the counters
// alone: another run claimed the thread after the lease expired, and its
// status, lease, reason and reply are that run's. The spend still lands, so
// the thread's cost counts every run that paid for it. held reports whether
// the row was this run's and took the terminal shape.
func (l *agentLoop) settle(ctx context.Context, status, reason, reply string, then func(t *txn, status, reason string, cause turnFailure) error) (held bool, err error) {
	prompt, completion, cost := l.prompt, l.completion, l.cost
	cacheRead, cacheWrite := l.cacheRead, l.cacheWrite
	if l.in.parent == "" && l.in.mode != agentModeSubagent {
		prompt, completion, cacheRead, cacheWrite, cost = l.in.tally.usage()
	}
	// What the row carries once this commits, for the root's spend: only a
	// patch that committed puts the chain's cost on a row (spend.go).
	var patched, goingOn bool
	var total float64
	var cause turnFailure
	var finishedAt string
	err = l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		patched, held, goingOn, l.unreadReport = false, false, false, ""
		t.causedBy = l.in.causedBy
		// The last word on a stop: one that came after the run's own check
		// still turns a natural end into `stopped`, here, in the transaction
		// that writes the terminal status.
		if status == threadOK || status == threadOverBudget || l.failure.cause == substrate.CauseOutputFiltered {
			if why := l.stopRequested(); why != "" {
				status, reason = threadStopped, why
			}
		}
		// The shared registry-dependency lock before the row lock below, the
		// order every put takes (changelog < registry-dep < subject-type <
		// record, stated at rows.go changelogLockKey; inTx has taken the first):
		// the patch this transaction ends in takes it too, but only after the
		// row is held, and a vocabulary apply holding the exclusive side while
		// waiting on this row would deadlock against a transaction queueing for
		// the shared side with the row in hand.
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		if err := t.lockRecord(eref{Kind: typeThread, ID: l.threadID}); err != nil {
			return err
		}
		// With the row held: a message sent to this turn is in its queue by
		// now, or finds the thread settled (agentqueue.go).
		unread, cerr := l.closeQueue(t)
		if cerr != nil {
			return cerr
		}
		l.unread = unread
		row, err := t.loadRow(eref{Kind: typeThread, ID: l.threadID}, true)
		if err != nil {
			return err
		}
		base := func(key string) int {
			if row == nil {
				return 0
			}
			v, _ := anyFloat(row.Props[key])
			return int(v)
		}
		baseCost := 0.0
		if row != nil {
			baseCost, _ = anyFloat(row.Props["costUSD"])
		}
		cause = settledCause(status, reason, l.failure)
		props := map[string]any{
			"turns":        base("turns") + l.turns,
			"toolCalls":    base("toolCalls") + l.toolCalls,
			"promptTokens": base("promptTokens") + prompt, "completionTokens": base("completionTokens") + completion,
			"totalTokens":     base("totalTokens") + prompt + completion,
			"cacheReadTokens": base("cacheReadTokens") + cacheRead, "cacheWriteTokens": base("cacheWriteTokens") + cacheWrite,
			"costUSD": baseCost + cost,
		}
		switch {
		case row == nil || row.DeletedAt != nil:
		case !l.holdsLease(row):
			l.ds.svc.log.Warn("substrate: a thread's settle wrote its counters alone, the row no longer carries this run's lease",
				"thread", l.threadID, "status", status)
		default:
			held = true
			props["status"] = status
			props["finishedAt"] = nowUTC().Format(time.RFC3339Nano)
			// A settle with no reason clears an older one: a continued thread
			// that ends ok must not keep the reason its last run died with.
			props["reason"] = nil
			// The lease is the running turn's alone: a settled thread that kept
			// one reads to any client as a turn still holding it.
			props["leaseUntil"] = nil
			if reason != "" {
				props["reason"] = reason
			}
			l.ds.stampCause(props, cause)
			if preview := lastReplyOf(reply); preview != "" {
				props[propThreadLastReply] = preview
			}
			// No other write commits between this read and this settle (inTx):
			// a report not found here finds the thread settled.
			first, written, err := t.firstResolution(l.threadID, l.unreadFrom, l.consumedRows())
			if err != nil {
				return err
			}
			if first != "" {
				l.unreadReport, t.unread = first, written.Add(-time.Microsecond)
			}
			// A message the run never read, or a stop that came meanwhile,
			// decides what the thread does next.
			if l.next != nil && len(unread) == 0 && l.stopRequested() == "" && unfinished(status, cause.cause) {
				work := holdersOf(t.ctx, l.actor)
				if substrate.IsPerson(work.onBehalfOf) {
					work.onBehalfOf = l.ds.personActorFor(t.ctx, work.onBehalfOf)
				}
				goesOn, settled, err := t.continueWork(l.threadID, l.next, cause.cause, work.value())
				if err != nil {
					return err
				}
				if first == "" {
					l.unreadReport = goesOn
				}
				props["finishedAt"], goingOn = settled.Format(time.RFC3339Nano), true
			}
		}
		// A thread deleted while the turn ran takes no settle: a tombstone
		// refuses the patch, a collected row is absent, and what `then`
		// settles still has to run.
		if row != nil && row.DeletedAt == nil {
			// Read before the patch, which may write into the row it loads.
			wasLast := referenceTargetOf(row, propThreadLastMessage)
			if _, err := t.patch(eref{Kind: typeThread, ID: l.threadID}, substrate.PatchInput{Properties: props}); err != nil {
				return err
			}
			t.unread = time.Time{}
			patched, total = true, baseCost+cost
			finishedAt, _ = props["finishedAt"].(string)
			// What a push says of the settle (pushsignals.go), read from
			// the row the patch left. Work that goes on has ended nothing.
			if held && (!goingOn || len(l.raisedItems()) > 0) {
				if err := t.signalSettle(l.threadID, status, wasLast, l.openedAt, l.raisedItems()); err != nil {
					return err
				}
			}
		}
		if then != nil {
			return then(t, status, reason, cause)
		}
		return nil
	})
	if err == nil && patched {
		// At once, before the resolution re-check and the done event, so no
		// check reads a committed thread as a run still going.
		l.ds.spend.commit(l.spend, total)
	}
	if err == nil {
		l.settledStatus, l.settledReason, l.settledCause, l.goingOn = status, reason, cause, goingOn
		if o := l.in.outcome; o != nil {
			o.finishedAt = finishedAt
		}
	}
	return held, err
}

// holdsLease reports whether row is this run's claim: `running` and
// carrying the lease value the run last wrote. Any other row was settled, or
// claimed again after the lease expired (claimThread).
func (l *agentLoop) holdsLease(row *erow) bool {
	if row == nil || row.DeletedAt != nil {
		return false
	}
	if status, _ := row.Props["status"].(string); status != threadRunning {
		return false
	}
	lease, _ := row.Props["leaseUntil"].(string)
	at, err := time.Parse(time.RFC3339Nano, lease)
	return err == nil && at.Equal(l.leaseAt)
}

func (l *agentLoop) putRow(ctx context.Context, actor substrate.Actor, in substrate.PutInput) error {
	return l.ds.runRecordTx(ctx, actor, exemptConversation, func(t *txn) error {
		t.causedBy = l.in.causedBy
		_, err := t.put(in)
		return err
	})
}

// --- tools ---------------------------------------------------------------------

// buildTools compiles the model-facing tool cards: one per `tools:` entry
// (description from the resolved function's declaration, alias from the agent's
// entry), one per sub-agent, then choose_sandbox and threadtask. Definition
// order is declaration order, so the on-wire schema stays stable across turns.
// It also takes what `toolsFrom` reaches, whose cards placeOffers adds once the
// thread is open.
//
// THE BUILT-INS TAKE THE SAME PATH AS EVERY OTHER CALLABLE, because they are
// function records: a built-in's card is the `description` and the
// `arguments:` of one of the four `runtime: host` declarations core ships,
// never a Go literal here. Only WHERE the body lives differs (a host function
// dispatches in this loop, anything else goes to the runner), which is what
// agentTool.builtin carries.
func (l *agentLoop) buildTools(ctx context.Context) error {
	l.byName = map[string]agentTool{}
	add := func(name, description string, params any, t agentTool) {
		l.byName[name] = t
		l.defs = append(l.defs, llm.Tool{Name: name, Description: description, Parameters: params})
	}
	openObject := map[string]any{"type": "object"}
	if l.in.mode == agentModeJudge {
		return nil
	}
	for _, t := range l.ag.Tools {
		fn, err := l.ds.registry().ResolveFunction(t.Callable)
		if err != nil {
			return fmt.Errorf("%w: agent %s: tool %s: %w", substrate.ErrValidation, l.ag.Identity(), t.Name, err)
		}
		// A host function this build has no arm for would reach the runner and trip
		// the backstop mid-conversation. It can only happen by shipping a fifth
		// `runtime: host` declaration without wiring the loop, so it refuses here
		// instead — at the build, where the message can say which.
		if fn.IsHost() && t.Builtin == "" {
			return fmt.Errorf("%w: agent %s: tool %s: %s is a host function this build does not implement",
				substrate.ErrValidation, l.ag.Identity(), t.Name, fn.Identity())
		}
		description := t.Description
		if description == "" {
			description = fn.Description
		}
		var params any = openObject
		if fn.Input != nil {
			params = fn.Input
		}
		// A new package lives under the repository's local namespace, and
		// nothing else the model sees says so.
		if t.Builtin == vocabulary.AgentToolVocabulary {
			description += " The owner's own packages live under `~`, this repository's namespace: declare `~/<package>` and kinds `~/<package>/<name>`."
		}
		if t.Builtin == vocabulary.AgentToolQuery {
			description += " " + l.queryLimits(ctx)
			if l.ag.Reads != nil {
				l.catalogue = kindsCatalogue(l.ds.registry().Kinds(), l.ag.Reads.Kinds, true)
			}
		}
		if t.Builtin == vocabulary.AgentToolNeighborhood && l.ag.Reads != nil && l.catalogue == "" {
			l.catalogue = kindsCatalogue(l.ds.registry().Kinds(), l.ag.Reads.Kinds, false)
		}
		tool := agentTool{fn: fn, builtin: t.Builtin, background: t.Background}
		add(t.Name, description, params, tool)
	}
	for _, ident := range l.ag.Subagents {
		sub, err := l.ds.registry().ResolveAgent(ident)
		if err != nil {
			return fmt.Errorf("%w: agent %s: sub-agent %s: %w", substrate.ErrValidation, l.ag.Identity(), ident, err)
		}
		add(sub.Name, sub.Description,
			map[string]any{"type": "object", "properties": map[string]any{
				"input":  map[string]any{"type": "string", "description": "the task for the sub-agent"},
				"thread": map[string]any{"type": "string", "description": "to go on from an earlier call, the thread it answered with"},
			}, "required": []any{"input"}}, agentTool{sub: sub})
	}
	if err := l.addOfferedTools(ctx); err != nil {
		return err
	}
	if err := l.addMCPTools(ctx); err != nil {
		return err
	}
	if err := l.addSandboxChoice(ctx); err != nil {
		return err
	}
	l.addThreadTask()
	if len(l.ag.MCPFrom) != 0 {
		l.evidence = newMCPEvidence(l.byName)
	}
	return nil
}

// queryLimits is the line the engine appends to the `query` card, alias or
// not: the limits in force for THIS agent and repository, read from the values
// that enforce them, so the card cannot drift from them. The declaration's
// card stays the static grammar (and sits at its 1000-character cap); what
// differs per agent or per repository is written here, and so are the
// aggregate's groups, read from substrate.AggregateGroupBy: a card that named
// groupBy without its words had a model guess `kind`, which the read refuses.
// The other tools carry no such line: a timeout or a truncation answers with
// an error or an envelope that says what happened and what to do, in band.
func (l *agentLoop) queryLimits(ctx context.Context) string {
	svc := l.ds.svc
	words := "Search with one or two distinctive words (a name, a code, a number, a place), never a list of common words: " +
		"common words match most of the repository, and the lexical ranking reads words, not meaning. "
	semantic := ""
	// The pair is what the ranked read resolves (search.go): no row
	// declaring embedModel and no operator embeddings entry is a repository
	// whose ranked reads are lexical.
	if pair, err := l.ds.embedPair(ctx, l.ds.db); err == nil {
		if pair == nil {
			semantic = "This repository has no embeddings provider, so q matches words only: semantic and hybrid fall back to lexical. "
		} else {
			semantic = "This repository has an embeddings provider, so hybrid (the default) also ranks by meaning. "
		}
	}
	groups := "aggregate reduces measured values, or a declared number of filter.kinds, and groups by " +
		strings.Join(substrate.AggregateGroupBy, ", ") + ", never by kind. " +
		"To count records, list each kind with first 1 and count true. "
	limits := fmt.Sprintf("Limits: a search stops at %s or at the newest %d matching records, and then answers \"capped\": true with a \"note\"; "+
		"a query call stops after %ds with the error \"tool call timed out…\"; a result over %s is replaced by "+
		"{\"truncated\": true, \"bytes\", \"limit\", \"head\", \"note\"}. "+
		"When one hits, narrow once (rarer words, filter.kinds, a smaller first), then answer from what you have.",
		svc.searchBudget, svc.searchReadMax, ceilSeconds(toolBound(l.ag.Budgets.ToolTimeoutSeconds, svc.queryToolTimeout, nil, time.Time{}, time.Time{})),
		formatBytes(l.toolResultCap()))
	return words + semantic + groups + limits
}

// toolError shapes a failure the model sees — the structured `error` key v4
// converged on; an empty tool result makes most models loop.
func toolError(msg string) string {
	out, _ := json.Marshal(map[string]any{"error": msg})
	return string(out)
}

// invalidCallNote rides a refusal of a call's arguments alone. Without it a
// model read the refusal as a hiccup and sent the identical call again.
const invalidCallNote = "this call was refused for its arguments alone, before anything stored was read: sent again unchanged, it fails the same way whatever the repository holds. " +
	"Change what the error names, or answer from what you have"

// toolInvalid is a refusal parseQueryCall answered from the call's arguments
// alone, before anything stored was read: no write can lift it, and
// `invalid` says so to the model and to the loop, which answers an exact
// repeat without running it (agentrefused.go). A refusal of anything stored
// is a plain toolError.
func toolInvalid(msg string) string {
	out, _ := json.Marshal(map[string]any{"error": msg, "invalid": true, "note": invalidCallNote})
	return string(out)
}

func toolJSON(v any) string {
	out, err := json.Marshal(v)
	if err != nil {
		return toolError("marshal result: " + err.Error())
	}
	return string(out)
}

// toolContext bounds one `query` (fn nil) or function tool call by toolBound
// and answers the bound with it, for the timeout error to name. ctx carries
// the loop's deadline, so a call never outlives the run. Sub-agents run on
// budgets of their own, and `propose`, `write` and `ask` write, where cutting
// a call mid-transaction would only trade a slow answer for an unclear one.
func (l *agentLoop) toolContext(ctx context.Context, fn *vocabulary.Function) (context.Context, context.CancelFunc, time.Duration) {
	deadline, _ := ctx.Deadline()
	bound := toolBound(l.ag.Budgets.ToolTimeoutSeconds, l.ds.svc.queryToolTimeout, fn, deadline, time.Now())
	cctx, cancel := context.WithTimeout(ctx, bound)
	return cctx, cancel, bound
}

// functionToolStartGrace is added to a function's declared timeout when the
// agent sets no toolTimeoutSeconds. The runner starts the declared clock only
// once the process is up, and its own "invocation exceeded" error names the
// function's timeout, which tells the model more than the tool error does; a
// bound equal to the declared timeout would end the call first every time.
const functionToolStartGrace = 5 * time.Second

// toolBound is one tool call's wall clock. An agent's toolTimeoutSeconds
// bounds both a `query` (fn nil) and a function call, a function below its
// declared timeout too. Without one, a `query` takes queryDefault
// (DefaultAgentToolTimeoutSec when not positive), and a function its declared
// timeout plus functionToolStartGrace, never less than the `query` default:
// a function allowed 50 s is not cut at 30 s, and one allowed 5 s keeps the
// 30 s a cold start may need. A non-zero deadline shortens the bound to the
// time left before it.
func toolBound(explicitSec int, queryDefault time.Duration, fn *vocabulary.Function, deadline, now time.Time) time.Duration {
	if queryDefault <= 0 {
		queryDefault = vocabulary.DefaultAgentToolTimeoutSec * time.Second
	}
	bound := queryDefault
	switch {
	case explicitSec > 0:
		bound = time.Duration(explicitSec) * time.Second
	case fn != nil:
		declared := fn.Timeout
		if declared <= 0 {
			declared = vocabulary.DefaultRunTimeout
		}
		bound = max(declared+functionToolStartGrace, queryDefault)
	}
	if !deadline.IsZero() {
		bound = min(bound, deadline.Sub(now))
	}
	return bound
}

// toolTimedOut answers the tool error of a call its own timeout ended, and
// false when it did not: a call the loop's deadline or a stop ended is the
// loop's to settle, and its context is done too.
func toolTimedOut(loop, call context.Context, bound time.Duration) (string, bool) {
	if loop.Err() != nil || !errors.Is(call.Err(), context.DeadlineExceeded) {
		return "", false
	}
	return toolError(fmt.Sprintf(toolTimeoutMessage, ceilSeconds(bound))), true
}

// ceilSeconds rounds up: a declared timeout may be fractional (PT0.25S), and
// the error must not name less time than the call had.
func ceilSeconds(d time.Duration) int {
	return int((d + time.Second - 1) / time.Second)
}

// toolTimeoutMessage is the error a call past its timeout answers; %d is the
// timeout in seconds.
const toolTimeoutMessage = "tool call timed out after %ds — narrow the call (fewer words, a filter, a smaller window) or answer from what you have"

// capToolResult holds one tool result to the agent's
// budgets.maxToolResultBytes. A result over it is replaced by a JSON envelope
// carrying its head, cut on a UTF-8 boundary, and the envelope itself fits
// the cap: it is what the model reads, what the tool row stores and what the
// stream carries, so a thread that replays it stays small. A 1.7 MB result
// replayed on every later turn of one run cost 730k input tokens a turn.
func (l *agentLoop) capToolResult(out string) string {
	return capToolResult(out, l.toolResultCap())
}

func (l *agentLoop) toolResultCap() int {
	if n := l.ag.Budgets.MaxToolResultBytes; n > 0 {
		return n
	}
	return vocabulary.DefaultAgentToolResultBytes
}

// toolResultCapNote is the truncation envelope's `note`; %s is the cap.
const toolResultCapNote = "result exceeded the %s tool-result cap; ask for fewer rows, a filter or a smaller window"

func capToolResult(out string, limit int) string {
	if len(out) <= limit {
		return out
	}
	note := fmt.Sprintf(toolResultCapNote, formatBytes(limit))
	// The head is escaped into a JSON string, which can grow it: start from
	// the cap less the envelope's fixed part and shrink until it fits.
	head := limit - 256
	for head > 0 {
		cut := utf8Prefix(out, head)
		env := map[string]any{"truncated": true, "bytes": len(out), "limit": limit, "head": cut, "note": note}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(env); err == nil {
			if b := bytes.TrimRight(buf.Bytes(), "\n"); len(b) <= limit {
				return string(b)
			}
		}
		head -= max((buf.Len()-limit)+16, head/8)
	}
	b, _ := json.Marshal(map[string]any{"truncated": true, "bytes": len(out), "limit": limit, "head": "", "note": note})
	return string(b)
}

// utf8Prefix is s cut to at most n bytes, never inside a rune.
func utf8Prefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// formatBytes spells a byte count the way the note reads it: whole KiB where
// it divides, bytes otherwise.
func formatBytes(n int) string {
	if n%1024 == 0 {
		return strconv.Itoa(n/1024) + " KiB"
	}
	return strconv.Itoa(n) + " bytes"
}

// dispatch runs one tool call prepareCall left unsettled. A tool failure is
// a RESULT the model sees and steers around, never a delivery failure — only
// the LLM transport itself fails the loop.
func (l *agentLoop) dispatch(ctx context.Context, c *toolRun) (string, bool) {
	if err := l.ds.checkRunTokens(ctx); err != nil {
		return toolError(err.Error()), false
	}
	tool, args := c.tool, c.args
	// Also enforce the restriction on calls invented by a model or replayed
	// from an earlier turn with a wider catalog.
	if l.in.autonomy == autonomyPlan && !isReadBuiltin(tool.builtin) &&
		!(tool.builtin == vocabulary.AgentToolThreadTask && (args["op"] == "list" || args["op"] == "plan" || args["op"] == "skill")) {
		return toolError("Plan only. Read records and maintain the plan. Wait for the owner to enable execution."), false
	}
	if l.reviewLocalCall(c) {
		out, ok := l.dispatchApproval(ctx, c, tool.fn, args)
		if !ok && c.readShare > 0 {
			l.settleRead(c, 0)
		}
		return out, ok
	}
	switch {
	case tool.builtin == vocabulary.AgentToolQuery:
		return l.dispatchQuery(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolNeighborhood:
		return l.dispatchNeighborhood(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolPropose:
		return l.dispatchPropose(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolWrite:
		return l.dispatchWrite(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolAsk:
		return l.dispatchAsk(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolWait:
		return l.dispatchWait(ctx, args)
	case tool.builtin == vocabulary.AgentToolVocabulary:
		return l.dispatchVocabulary(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolEdit:
		return l.dispatchEdit(ctx, c, args)
	case tool.builtin == vocabulary.AgentToolThreadTask:
		return l.dispatchThreadTask(ctx, tool.fn, args)
	case tool.builtin == vocabulary.AgentToolSchedule:
		return l.dispatchSchedule(ctx, c, args)
	case tool.builtin == loadToolsBuiltin:
		return l.loadTools(args)
	case tool.builtin == chooseSandboxBuiltin:
		return l.chooseSandbox(ctx, args)
	case tool.builtin == mcpEvidenceBuiltin:
		return l.readEvidence(ctx, args)
	case tool.mcp != nil:
		return l.dispatchMCPTool(ctx, c, tool.mcp, args)
	case tool.fn != nil && tool.fn.RequiresApproval():
		// Before the background branch: a call that waits for the owner
		// starts nothing, foreground or background, until it is approved.
		return l.dispatchApproval(ctx, c, tool.fn, args)
	case tool.runsInBackground(l.ag):
		return l.dispatchBackground(c)
	case tool.sub != nil:
		return l.dispatchSubAgent(ctx, c, tool.sub, args)
	default:
		return l.dispatchFunction(ctx, c, tool.fn, args)
	}
}

// --- the query built-in ----------------------------------------------------------

// dispatchQuery is the capability-scoped read: the agent's `reads:` is the
// allowlist and the budget, enforced exactly like a function's — a get
// outside the allowlist answers like an absent id, list/search clamp to the
// remaining row budget, and a blown budget is a tool error the model sees.
//
// The loop owns the BUDGET; runQueryTool owns the reading. The split exists
// because `substrate.reamde.dev/core/query` is also callable directly, where the
// caller is a token that owns the whole repository and there is no loop to
// account against. The calls and the rows this call may spend were taken
// before it launched (prepareCall).
func (l *agentLoop) dispatchQuery(ctx context.Context, c *toolRun, args map[string]any) (string, bool) {
	return l.dispatchReadBuiltin(ctx, c, func(qctx context.Context, scope queryScope) (string, bool, int) {
		return l.ds.runQueryTool(qctx, scope, args)
	})
}

func (l *agentLoop) dispatchNeighborhood(ctx context.Context, c *toolRun, args map[string]any) (string, bool) {
	return l.dispatchReadBuiltin(ctx, c, func(qctx context.Context, scope queryScope) (string, bool, int) {
		return l.ds.runNeighborhoodTool(qctx, scope, args)
	})
}

func (l *agentLoop) dispatchReadBuiltin(ctx context.Context, c *toolRun, run func(context.Context, queryScope) (string, bool, int)) (string, bool) {
	qctx, cancel, bound := l.toolContext(ctx, nil)
	defer cancel()
	scope, err := l.ds.heldScope(qctx, queryScope{kinds: l.ag.Reads.Kinds, rows: c.readShare, requireKinds: true})
	if err != nil {
		return toolError(err.Error()), false
	}
	out, ok, rows := run(qctx, scope)
	l.settleRead(c, rows)
	if late, timedOut := toolTimedOut(ctx, qctx, bound); timedOut {
		// A read the timeout cut may still answer ok: a search whose rows
		// failed to load skips them, so what it returned is not the answer.
		return late, false
	}
	if !ok {
		l.noteRefusal(c, out)
	}
	return out, ok
}

// queryScope bounds one `query` call: the kind allowlist every read is held to,
// and the rows it may still spend. Every kind is `all`, said in so many words:
// what a token holds, and never what an agent's `reads:` grants. A scope that
// is not `all` reads the kinds `kinds` lists and none where it lists none, so
// an allowlist the run's holders emptied reads nothing.
type queryScope struct {
	all   bool
	kinds []string
	rows  int
	// requireKinds refuses a ranked read that names no kinds, and answers a
	// get of a kind out of reach with the readable kinds of its name: an
	// agent's query tool sets it (record 0172), a function body's host query
	// does not.
	requireKinds bool
	// held is what the persons and the apps the run works for read now
	// (run.go heldScope), nil where nothing holds the read beyond kinds.
	held func(kind string) bool
}

// heldScope is s held to what the work in ctx may read (run.go runReads):
// every kind it allows is read only where the run's persons and apps read it
// too, and a scope over the whole repository becomes the list of the kinds
// they read.
func (ds *dataset) heldScope(ctx context.Context, s queryScope) (queryScope, error) {
	held, err := ds.runReads(ctx)
	if err != nil || held == nil {
		return s, err
	}
	s.held = held
	if s.all {
		s.all = false
		s.kinds = []string{}
		for _, k := range ds.registry().Kinds() {
			if held(k.Identity) {
				s.kinds = append(s.kinds, k.Identity)
			}
		}
	}
	return s, nil
}

func (s queryScope) allows(ident string) bool {
	if s.held != nil && !s.held(ident) {
		return false
	}
	if s.all {
		return true
	}
	for _, t := range s.kinds {
		if vocabulary.GrantMatches(t, ident) {
			return true
		}
	}
	return false
}

// links holds the inbound mapping-owned links of a record to the allowlist:
// each names a record of ANOTHER kind and carries its title, so a grant on
// `person` alone must not hand back the mirrors pointing at it. Nil rather
// than empty, so absence reads the way a kind no mapping targets reads.
func (s queryScope) links(links []substrate.LinkedRecord) []substrate.LinkedRecord {
	if s.all {
		return links
	}
	var out []substrate.LinkedRecord
	for _, l := range links {
		if s.allows(l.Kind) {
			out = append(out, l)
		}
	}
	return out
}

// marks holds the marks to the allowlist the same way: a source record
// names a record of another kind (record 0094), so where that kind is not
// granted the link is left out and the offer's value and stamp stay.
func (s queryScope) marks(marks map[string]substrate.PropertyMark) map[string]substrate.PropertyMark {
	if s.all {
		return marks
	}
	return substrate.MarksWithinKinds(marks, func(path string) bool {
		kind, _, ok := vocabulary.SplitRecordPath(path)
		return ok && s.allows(kind)
	})
}

// scopeKinds is the allowlist as a list of KINDS, which is what a call naming
// none is answered with. It is a copy, because the caller rewrites each entry
// to its identity and the allowlist is the agent's. Nil for an `all` scope,
// which lists the whole repository for a token; a scope that is not `all`
// answers a list, empty where it reads nothing, which the caller answers
// with nothing (emptyScope) rather than pass on, since a read naming no kind
// is a read of every kind.
//
// A glob is expanded here against the registry rather than passed down
// (record 0080): `filter.kinds` takes kind references, so a pattern would only
// fail to resolve. Expansion is what the gate would admit anyway, auth kinds
// included in neither.
func (ds *dataset) scopeKinds(scope queryScope) []string {
	if scope.all {
		return nil
	}
	globbed := false
	for _, t := range scope.kinds {
		if vocabulary.IsTypeGlob(t) {
			globbed = true
			break
		}
	}
	if !globbed {
		out := make([]string, 0, len(scope.kinds))
		for _, k := range scope.kinds {
			if scope.held == nil || scope.held(k) {
				out = append(out, k)
			}
		}
		return out
	}
	var out []string
	for _, k := range ds.registry().Kinds() {
		if scope.allows(k.Identity) {
			out = append(out, k.Identity)
		}
	}
	return out
}

// readableNamesakes are the kinds in scope that share a reference's last word,
// in full: what a call that put a kind under the wrong package meant.
func (ds *dataset) readableNamesakes(scope queryScope, ref string) []string {
	name := ref[strings.LastIndexByte(ref, '/')+1:]
	var out []string
	for _, k := range ds.registry().Kinds() {
		if k.Name == name && scope.allows(k.Identity) {
			out = append(out, k.Identity)
		}
	}
	return out
}

// runQueryTool executes one `query` call and reports the rows it read, so the
// caller's budget (the loop's, when there is one) stays the caller's business.
//
// The tool speaks the records route's grammar: `id` + `kind` reads one record,
// `q` ranks, and otherwise `filter`/`orderBy`/`first`/`after`/`expand`/`count`
// list.
// The allowlist holds every arm: a list that names no kinds lists the
// allowlist, a kind outside it is refused by name, and an expanded referent
// of a kind outside it is dropped from `included`.
//
// parseQueryCall checks the arguments first, and only its refusals are
// invalid: every refusal after it reads the repository, the budget or the
// zone database, and a write, the next call or a zone file can lift it.
func (ds *dataset) runQueryTool(ctx context.Context, scope queryScope, args map[string]any) (string, bool, int) {
	call, msg := parseQueryCall(scope, args)
	if msg != "" {
		return toolInvalid(msg), false, 0
	}
	if call.agg != nil {
		return ds.runAggregateTool(ctx, scope, *call.agg)
	}
	if call.id != "" {
		// A get names the FULL identity: type + id. The type is
		// checked against the allowlist BEFORE the read, and a disallowed or
		// unknown type answers exactly like an absent id — never an oracle.
		// An agent that can read a kind of that name hears which, in the same
		// words for both.
		typ := call.kind
		if ty, err := ds.resolveType(typ); err != nil || !scope.allows(ty.Identity) {
			if names := ds.readableNamesakes(scope, typ); scope.requireKinds && len(names) > 0 {
				return toolError(fmt.Sprintf("%q is no kind you can read; of that name you can read %s", typ, strings.Join(names, ", "))), false, 1
			}
			return toolJSON(map[string]any{"record": nil}), true, 1
		}
		e, err := ds.Get(ctx, typ, call.id)
		if errors.Is(err, substrate.ErrNotFound) || errors.Is(err, substrate.ErrValidation) {
			return toolJSON(map[string]any{"record": nil}), true, 1
		}
		if err != nil {
			return toolError(err.Error()), false, 1
		}
		if !scope.allows(e.Kind) {
			// The uniform absence answer: a disallowed get is never an
			// existence oracle.
			return toolJSON(map[string]any{"record": nil}), true, 1
		}
		e.LinkedFrom = scope.links(e.LinkedFrom)
		e.Marks = scope.marks(e.Marks)
		return toolJSON(map[string]any{"record": e}), true, 1
	}
	q := call.q
	if call.text != "" {
		in := substrate.SearchInput{Q: call.text, K: min(q.First, scope.rows), Purposes: q.Filter.Purposes, Mode: call.mode}
		if len(q.Filter.Kinds) == 0 && len(in.Purposes) == 0 {
			// Only the direct call reaches here (an agent named a kind).
			// A search that names nothing skips machinery, as the console's
			// everyday search does (record 0136); naming a kind or a purpose
			// reaches it.
			in.Purposes = []string{vocabulary.PurposePrimary, vocabulary.PurposeSupporting}
		}
		for _, ident := range q.Filter.Kinds {
			ty, err := ds.resolveType(ident)
			if err != nil {
				return toolError(err.Error()), false, 0
			}
			if !scope.allows(ty.Identity) {
				return toolError(ident + " is not in the reads allowlist"), false, 0
			}
			in.Kinds = append(in.Kinds, ty.Identity)
		}
		if len(in.Kinds) == 0 {
			in.Kinds = ds.scopeKinds(scope)
			if !scope.all && len(in.Kinds) == 0 {
				return toolJSON(substrate.Ranked(substrate.SearchResult{Hits: []substrate.Hit{}})), true, 0
			}
		}
		res, err := ds.Search(ctx, in)
		if err != nil {
			return toolError(err.Error()), false, 0
		}
		res.Hits = slices.DeleteFunc(res.Hits, func(h substrate.Hit) bool { return h.Record == nil || !scope.allows(h.Record.Kind) })
		return toolJSON(substrate.Ranked(res)), true, len(res.Hits)
	}
	if len(q.Filter.Kinds) == 0 {
		// The allowlist IS the list when the call names no kinds: nil for a
		// token, which lists the repository, and nothing for a scope that
		// reads nothing.
		q.Filter.Kinds = ds.scopeKinds(scope)
		if !scope.all && len(q.Filter.Kinds) == 0 {
			return toolJSON(&substrate.Page{Records: []*substrate.Record{}}), true, 0
		}
	}
	for i, ident := range q.Filter.Kinds {
		ty, err := ds.resolveType(ident)
		if err != nil {
			return toolError(err.Error()), false, 0
		}
		if !scope.allows(ty.Identity) {
			return toolError(ident + " is not in the reads allowlist"), false, 0
		}
		q.Filter.Kinds[i] = ty.Identity
	}
	if msg := ds.allowReferencing(scope, "filter.referencing", q.Filter.Referencing); msg != "" {
		return toolError(msg), false, 0
	}
	q.First = min(q.First, scope.rows)
	page, err := ds.readList(ctx, q)
	if err != nil {
		return toolError(err.Error()), false, 0
	}
	for path, e := range page.Included {
		if !scope.allows(e.Kind) {
			delete(page.Included, path)
		}
	}
	rows := len(page.Records) + len(page.Included)
	if rows > scope.rows {
		// The budget is rows returned, and an expansion is rows: a page that
		// fits with referents that do not is refused whole rather than served
		// past the ceiling or silently cut to a dangling graph.
		return toolError(fmt.Sprintf("expand would return %d rows against a budget of %d; lower first or expand fewer properties",
			rows, scope.rows)), false, 0
	}
	return toolJSON(page), true, rows
}

// queryCall is one `query` call's arguments as parseQueryCall decoded them.
type queryCall struct {
	// id and kind are a get's record.
	id, kind string
	// text is a ranked read's `q`, and mode its mode.
	text string
	mode substrate.SearchMode
	// q is a ranked read's or a list's filter and page, with `kind` folded
	// into the filter's kinds where the arm takes the shorthand.
	q substrate.Query
	// agg is an aggregate read, nil on every other arm.
	agg *substrate.AggregateQuery
}

// parseQueryCall decodes a `query` call's arguments and answers what they
// refuse alone, or "". It is no method of the dataset, so it reads nothing
// stored: a call it refuses is refused the same way whatever the repository
// holds, which is what lets the loop answer an exact repeat from the refusal.
// What it reads beside the arguments is the scope's allowlist being set and
// requireKinds, both fixed for an agent's run. A kind, metric or record that
// is not there, a kind outside the allowlist, the rows left, a time zone the
// server cannot load and a read that fails are the run stage's to refuse.
func parseQueryCall(scope queryScope, args map[string]any) (queryCall, string) {
	if argSet(args["aggregate"]) {
		// The aggregate read takes none of the other arms' arguments, refused
		// by name as the records route refuses them (decision 0161), so a
		// model never reads an answer to a question it did not ask.
		for _, name := range aggregateRefuses {
			if argSet(args[name]) {
				return queryCall{}, name + " is refused beside aggregate: the aggregate read takes filter, kind and downsample beside it"
			}
		}
		return parseAggregateCall(scope, args)
	}
	if argSet(args["downsample"]) {
		return queryCall{}, "downsample cuts an aggregate read's range into columns; send it beside aggregate"
	}
	call := queryCall{}
	call.kind, _ = args["kind"].(string)
	if id, _ := args["id"].(string); id != "" {
		if call.kind == "" {
			return queryCall{}, "get needs a kind — records are addressed by (kind, id)"
		}
		call.id = id
		return call, ""
	}
	q := substrate.Query{First: listDefaultFirst}
	// The SAME strict decode the REST route uses. A plain Unmarshal dropped a
	// key it did not know, so a model that guessed the shape — `{"at":
	// {"gte": …}}` instead of `{"properties": {"at": …}}` — got the whole
	// collection back as if it had asked for it, and answered from it. A
	// refusal naming the keys is the only honest answer.
	if msg := decodeFilterArgument(args, &q.Filter); msg != "" {
		return queryCall{}, msg
	}
	if first, ok := anyFloat(args["first"]); ok && int(first) > 0 {
		q.First = int(first)
	}
	if text, _ := args["q"].(string); text != "" {
		// The ranked arm is the route's: `q`, `mode`, `first` and
		// `filter.kinds` alone, every other filter arm refused by name, since
		// both ranking arms cap candidates before hydration and a predicate
		// applied afterwards would not produce the filtered top-k.
		if arm := rankedFilterArm(q.Filter); arm != "" {
			return queryCall{}, "filter." + arm + " is not supported with q: a ranked read narrows by filter.kinds and filter.purposes alone. To filter by other fields, omit q and put the search words in filter.search instead"
		}
		if argSet(args["count"]) {
			return queryCall{}, "count is not supported with q: a ranking has no set to count; list with filter.search and count instead"
		}
		if scope.requireKinds {
			// The direct call keeps reading `q` without the shorthand.
			if call.kind != "" && len(q.Filter.Kinds) == 0 {
				q.Filter.Kinds = []string{call.kind}
			}
			if len(q.Filter.Kinds) == 0 {
				return queryCall{}, errSearchNeedsKinds("q")
			}
		}
		call.text, call.q = text, q
		if m, _ := args["mode"].(string); m != "" {
			call.mode = substrate.SearchMode(m)
		}
		return call, ""
	}
	// `kind` is the one-kind shorthand for filter.kinds.
	if call.kind != "" && len(q.Filter.Kinds) == 0 {
		q.Filter.Kinds = []string{call.kind}
	}
	if scope.requireKinds && len(q.Filter.Kinds) == 0 && q.Filter.Search != "" {
		return queryCall{}, errSearchNeedsKinds("filter.search")
	}
	buf, err := jsonArgument(args, "orderBy")
	if err == nil && buf != nil {
		err = strictjson.DecodeBytes(buf, &q.OrderBy, false)
	}
	if err != nil {
		return queryCall{}, fmt.Sprintf("orderBy: %v. orderBy is a list of {property, desc}", err)
	}
	q.After, _ = args["after"].(string)
	q.Count = argSet(args["count"])
	if names, _ := args["expand"].([]any); len(names) > 0 {
		for _, n := range names {
			q.Expand = append(q.Expand, fmt.Sprint(n))
		}
	}
	call.q = q
	return call, ""
}

// aggregateRefuses are the query tool's arguments the aggregate read takes
// no part of: the get's id and the ranked and list arms' own.
var aggregateRefuses = []string{"id", "q", "mode", "first", "after", "orderBy", "expand", "count"}

// argSet reports whether a tool argument carries a value: a model filling
// every optional argument sends null, "", 0, false or an empty list or object
// for the ones it does not mean.
func argSet(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case json.Number:
		return x != "0"
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// jsonArgument reads one json-typed tool argument as JSON bytes: an object
// or a list as the model sent it, or the same encoded as a JSON string,
// which models send for long values. Absent is nil; anything else is refused,
// never dropped, because a dropped filter widens the read.
func jsonArgument(args map[string]any, name string) ([]byte, error) {
	switch v := args[name].(type) {
	case nil:
		return nil, nil
	case string:
		if v == "" {
			return nil, nil
		}
		return []byte(v), nil
	case map[string]any, []any:
		return json.Marshal(v)
	default:
		return nil, fmt.Errorf("%s is JSON: an object or a list, or the same encoded as a JSON string, not %T", name, v)
	}
}

// decodeFilterArgument decodes the `filter` argument strictly into f, and
// answers the refusal, or "".
func decodeFilterArgument(args map[string]any, f *substrate.Filter) string {
	buf, err := jsonArgument(args, "filter")
	if err == nil && buf != nil {
		err = strictjson.DecodeBytes(buf, f, false)
	}
	if err != nil {
		return fmt.Sprintf("filter: %v. filter takes %s", err, strings.Join(strictjson.Keys(substrate.Filter{}), ", "))
	}
	return ""
}

// allowReferencing holds every target of a reverse read to the allowlist:
// resolving it walks the target kind's former-id trail, and which ids became
// which is a fact about that kind an agent without the grant may not learn.
// It answers the refusal, or "".
func (ds *dataset) allowReferencing(scope queryScope, at string, ref *substrate.Referencing) string {
	if ref == nil {
		return ""
	}
	targets, err := ref.Targets()
	if err != nil {
		return err.Error()
	}
	for _, target := range targets {
		kind, _, ok := vocabulary.SplitRecordPath(target)
		if !ok {
			return at + ": " + strconv.Quote(target) + " is not a record path \"<kind>/<id>\""
		}
		if msg := ds.allowKind(scope, kind); msg != "" {
			return msg
		}
	}
	return ""
}

// allowKind answers the refusal of a kind outside the allowlist, or "".
func (ds *dataset) allowKind(scope queryScope, kind string) string {
	ty, err := ds.resolveType(kind)
	if err != nil {
		return err.Error()
	}
	if !scope.allows(ty.Identity) {
		return kind + " is not in the reads allowlist"
	}
	return ""
}

// parseAggregateCall is parseQueryCall's aggregate arm: the records route's
// `aggregate` parameter as an argument, with `filter`, `kind` and
// `downsample` beside it, and the body checked by the read's own plan
// (checkAggregate), which reads nothing stored either. The plan loads the
// zones a bucket names, and a zone it cannot load is the read's to refuse
// (unloadedZone): a zone file can appear within the run.
func parseAggregateCall(scope queryScope, args map[string]any) (queryCall, string) {
	q := substrate.AggregateQuery{Aggregate: &substrate.Aggregate{}}
	buf, err := jsonArgument(args, "aggregate")
	if err == nil {
		err = strictjson.DecodeBytes(buf, q.Aggregate, false)
	}
	if err != nil {
		return queryCall{}, fmt.Sprintf("aggregate: %v. aggregate takes %s",
			err, strings.Join(strictjson.Keys(substrate.Aggregate{}), ", "))
	}
	if msg := decodeFilterArgument(args, &q.Filter); msg != "" {
		return queryCall{}, msg
	}
	if argSet(args["downsample"]) {
		buf, err := jsonArgument(args, "downsample")
		q.Downsample = &substrate.Downsample{}
		if err == nil {
			err = strictjson.DecodeBytes(buf, q.Downsample, false)
		}
		if err != nil {
			return queryCall{}, fmt.Sprintf("downsample: %v. downsample takes %s",
				err, strings.Join(strictjson.Keys(substrate.Downsample{}), ", "))
		}
	}
	if ident, _ := args["kind"].(string); ident != "" && len(q.Filter.Kinds) == 0 {
		q.Filter.Kinds = []string{ident}
	}
	if len(q.Filter.Kinds) == 0 && q.Aggregate.Property != nil {
		return queryCall{}, "filter.kinds: a property read names the kinds whose property it reduces, in filter.kinds or kind"
	}
	if b := q.Aggregate.Bucket; b != nil && b.Records != nil && len(b.Records.Filter.Kinds) == 0 && !scope.all {
		return queryCall{}, "aggregate.bucket.records.filter: name the kinds whose records are the buckets"
	}
	// The run stage fills the kinds a read names none of and lowers the
	// budget to the rows left, and the plan reads neither the kinds nor a
	// budget it lowers, so its verdict here is the read's.
	if err := checkAggregate(q); err != nil && !errors.As(err, new(unloadedZone)) {
		return queryCall{}, err.Error()
	}
	return queryCall{agg: &q}, ""
}

// runAggregateTool is the query tool's aggregate read, parsed by
// parseAggregateCall. Every kind it reads is held to the allowlist as a
// list's are: the filter's kinds and reverse-read targets, a records
// bucket's, and the kind of every metric it names, whose record the read
// looks up. A filter naming no kinds reads the allowlist's observed kinds, as
// a list naming none lists the grant: record 0172 requires kinds of a text
// search alone, and a metric read refuses filter.search while a property read
// and a records bucket name their kinds. Its budget is lowered to the rows
// left before it runs, and its rows count against the row budget.
func (ds *dataset) runAggregateTool(ctx context.Context, scope queryScope, q substrate.AggregateQuery) (string, bool, int) {
	check := func(kinds []string) ([]string, string) {
		for i, ident := range kinds {
			ty, err := ds.resolveType(ident)
			if err != nil {
				return nil, err.Error()
			}
			if !scope.allows(ty.Identity) {
				return nil, ident + " is not in the reads allowlist"
			}
			kinds[i] = ty.Identity
		}
		return kinds, ""
	}
	if len(q.Filter.Kinds) == 0 {
		// The allowlist's observed kinds, where a read names none: a metric
		// read reaches no kind the agent may not read.
		for _, ident := range ds.scopeKinds(scope) {
			if ty, err := ds.resolveType(ident); err == nil && bindsObserved(ty) {
				q.Filter.Kinds = append(q.Filter.Kinds, ty.Identity)
			}
		}
		if scope.all {
			q.Filter.Kinds = nil
		} else if len(q.Filter.Kinds) == 0 {
			return toolError("aggregate: no kind in the reads allowlist binds " + vocabulary.TraitObservedCore +
				", so a metric read has nothing to reduce; a property read names its kinds in filter.kinds"), false, 0
		}
	}
	var msg string
	if q.Filter.Kinds, msg = check(q.Filter.Kinds); msg != "" {
		return toolError(msg), false, 0
	}
	if b := q.Aggregate.Bucket; b != nil && b.Records != nil {
		if b.Records.Filter.Kinds, msg = check(b.Records.Filter.Kinds); msg != "" {
			return toolError(msg), false, 0
		}
	}
	named, err := q.RecordsNamed()
	if err != nil {
		return toolError(err.Error()), false, 0
	}
	for _, n := range named {
		kind, _, ok := vocabulary.SplitRecordPath(n.Path)
		switch {
		case !ok && n.At != "aggregate.metric.ref" && !strings.HasPrefix(n.At, "aggregate.metrics["):
			return toolError(n.At + ": " + strconv.Quote(n.Path) + " is not a record path \"<kind>/<id>\""), false, 0
		case !ok || scope.all:
			// A malformed metric ref is the read's to refuse by name.
		default:
			if msg := ds.allowKind(scope, kind); msg != "" {
				return toolError(msg), false, 0
			}
		}
	}
	if !scope.all {
		for _, pin := range ds.rankingSourceKinds(q) {
			if pin == "" {
				return toolError("aggregate.sources: with no order, the read ranks the sources by their records' priorities, and the selected kinds' source reference pins no kind; name aggregate.sources.order"), false, 0
			}
			if msg := ds.allowKind(scope, pin); msg != "" {
				return toolError(msg + ": with no aggregate.sources.order the read ranks the sources by their records' priorities; name the order, or read with that kind granted"), false, 0
			}
		}
		for _, kind := range ds.sourceLinkKinds(q) {
			if msg := ds.allowKind(scope, kind); msg != "" {
				return toolError(msg + ": under the priority policy the read takes which sources are one device from these records; read with that kind granted, or under the separate policy"), false, 0
			}
		}
	}
	lowered := q.LimitRows(scope.rows)
	res, err := ds.Aggregate(ctx, q)
	if substrate.AggregateRowsRefused(err, lowered) {
		// The read's own refusal is left out: its advice to raise maxBuckets
		// cannot help, since the row budget lowers it again.
		return toolError(fmt.Sprintf("the aggregate could answer more rows than the %d left of the read budget, which lowers %s to %d, so a larger value does not help; "+
			"widen the bucket, narrow the range, narrow the filter or group by fewer keys",
			scope.rows, strings.Join(lowered, " and "), scope.rows)), false, 0
	}
	if err != nil {
		return toolError(err.Error()), false, 0
	}
	if len(res.Rows) > scope.rows {
		return toolError(fmt.Sprintf("the aggregate answers %d rows against a budget of %d; widen the bucket or narrow the range",
			len(res.Rows), scope.rows)), false, 0
	}
	return toolJSON(res), true, len(res.Rows)
}

// errSearchNeedsKinds is an agent's refusal of a text search that names no
// kinds (record 0172): a search over the whole grant ranks every message and
// link in the repository, the slowest and noisiest read there is.
func errSearchNeedsKinds(arm string) string {
	return arm + " needs filter.kinds (or kind): name one or more kinds that would hold the answer, " +
		"from the kinds listed under \"Kinds you can read\" in your system prompt, where your grant has any. " +
		"filter.purposes alone is not enough."
}

// rankedFilterArm names the first filter arm set beside `kinds` and
// `purposes`, or "": the ranked arm admits those two alone.
func rankedFilterArm(f substrate.Filter) string {
	switch {
	case f.Search != "":
		return "search"
	case f.Implements != "":
		return "implements"
	case len(f.IDs) > 0:
		return "ids"
	case len(f.Properties) > 0:
		return "properties"
	case len(f.Labels) > 0:
		return "labels"
	case f.Deleted != nil:
		return "deleted"
	case f.Referencing != nil:
		return "referencing"
	case f.ReferencedBy != nil:
		return "referencedBy"
	}
	return ""
}

// --- the propose built-in ---------------------------------------------------------

// dispatchPropose lands one recordpatchrequest: the polite write. Gated by
// the agent's emit naming the request type (checked at load, held again
// here), applied under the agent's actor like every other effect. The op
// selects patch (change an existing target), create (mint a new record on
// accept) or delete (tombstone one) — a create proposal drops the
// target-must-exist guard. The diff is validated and normalised
// against the target type at PROPOSE time, so a malformed proposal
// (a wrapper-less diff, an immutable or unknown key) is a tool error the model
// sees and never reaches the inbox. The check is kept HERE, ahead of the write,
// only for that error: the write path runs the same normalizeDiff at admission
// (admitRequestDiff), so every other door is held to it too.
func (l *agentLoop) dispatchPropose(ctx context.Context, c *toolRun, args map[string]any) (string, bool) {
	if !l.emitAllows(vocabulary.KindRecordPatchRequest) {
		return toolError(vocabulary.KindRecordPatchRequest + " is not in the agent's effective emit allowlist"), false
	}
	op, _ := args["op"].(string)
	if op == "" {
		op = opPatch
	}
	rationale, _ := args["rationale"].(string)
	diff, _ := args["diff"].(map[string]any)

	props := map[string]any{"op": op}
	if rationale != "" {
		props["rationale"] = rationale
	}
	// The target is one of the request's own properties now, so it travels in
	// `props` with the rest. targetPath is kept beside it for the policy lookup
	// below, which needs the kind and not the pointer.
	targetPath := ""

	switch op {
	case opPatch:
		target, _ := args["target"].(string)
		targetKind, _ := args["kind"].(string)
		if target == "" || targetKind == "" {
			return toolError("propose patch needs kind + target — records are addressed by (kind, id)"), false
		}
		ty, err := l.ds.resolveType(targetKind)
		if err != nil {
			return toolError(err.Error()), false
		}
		// Whether the target exists is a read: held to the agent's reads and
		// to what its run may read (readsAllow), as `query` is, so a proposal
		// probes nothing it could not read.
		if ok, err := l.readsAllow(ctx, ty.Identity); err != nil {
			return toolError(err.Error()), false
		} else if !ok {
			return toolError(ty.Identity + " is not in the reads allowlist"), false
		}
		row, err := l.ds.loadRowDB(ctx, eref{Kind: ty.Identity, ID: target})
		if err != nil {
			return toolError(err.Error()), false
		}
		if row == nil || row.DeletedAt != nil {
			return toolError("target " + target + " does not exist"), false
		}
		norm, err := normalizeDiff(l.ds.coercer(), ty, diff, opPatch)
		if err != nil {
			return toolError(err.Error()), false
		}
		props["diff"] = norm
		targetPath = vocabulary.RecordPath(row.Kind, row.ID)
		props[propTarget] = targetPath

	case opCreate:
		typeIdent, _ := args["kind"].(string)
		newTargetID, _ := args["id"].(string)
		if typeIdent == "" {
			return toolError("propose create needs kind (a kind reference)"), false
		}
		// No id: the accept mints the record under one minted now, so the
		// request names it from the start (decision 0228).
		if newTargetID == "" {
			minted, err := newID()
			if err != nil {
				return toolError(err.Error()), false
			}
			newTargetID = minted
		}
		ty, err := l.ds.resolveType(typeIdent)
		if err != nil {
			return toolError(err.Error()), false
		}
		norm, err := normalizeDiff(l.ds.coercer(), ty, diff, opCreate)
		if err != nil {
			return toolError(err.Error()), false
		}
		props["diff"] = norm
		props["targetKind"] = ty.Identity
		props["targetId"] = newTargetID

	case opDelete:
		target, _ := args["target"].(string)
		targetKind, _ := args["kind"].(string)
		if target == "" || targetKind == "" {
			return toolError("propose delete needs kind + target — records are addressed by (kind, id)"), false
		}
		// A delete proposes no values. Dropping the model's diff silently would
		// leave it believing a change it wrote is under review, so say so — on
		// PRESENCE, not content, because an empty diff is a claim about the
		// proposal too (and the engine's admission refuses it either way).
		if raw, named := args["diff"]; named && raw != nil {
			return toolError("propose delete proposes no values — drop the diff, or propose a patch"), false
		}
		ty, err := l.ds.resolveType(targetKind)
		if err != nil {
			return toolError(err.Error()), false
		}
		// Whether the target exists is a read: held to the agent's reads and
		// to what its run may read (readsAllow), as `query` is, so a proposal
		// probes nothing it could not read.
		if ok, err := l.readsAllow(ctx, ty.Identity); err != nil {
			return toolError(err.Error()), false
		} else if !ok {
			return toolError(ty.Identity + " is not in the reads allowlist"), false
		}
		row, err := l.ds.loadRowDB(ctx, eref{Kind: ty.Identity, ID: target})
		if err != nil {
			return toolError(err.Error()), false
		}
		if row == nil || row.DeletedAt != nil {
			return toolError("target " + target + " does not exist"), false
		}
		targetPath = vocabulary.RecordPath(row.Kind, row.ID)
		props[propTarget] = targetPath

	default:
		return toolError("propose op must be one of create, patch, delete"), false
	}

	id, err := newID()
	if err != nil {
		return toolError(err.Error()), false
	}
	// The proposing thread rides the request: it is where the decision
	// reports back and what it resumes (agentdecision.go). Stamped HERE, by
	// the loop — a human's or a function's request carries none.
	props[msgRelThread] = l.threadID
	err = l.ds.inTx(ctx, l.actor, false, func(t *txn) error {
		t.causedBy = l.in.causedBy
		t.changeSink = &c.changes
		_, err := t.put(substrate.PutInput{
			Kind: vocabulary.KindRecordPatchRequest, ID: id, Properties: props,
		})
		return err
	})
	if err != nil {
		return toolError(err.Error()), false
	}
	l.in.tally.addEffect("propose")
	// A voluntary proposal a judge-bearing GATE policy matches is judged
	// too: the owner asked for a judge on exactly these writes, and a
	// propose is the same want through the polite door.
	proposeOp := policyOpPatch
	switch op {
	case opCreate:
		proposeOp = policyOpPut
	case opDelete:
		proposeOp = policyOpDelete
	}
	if targetKind, ok := props["targetKind"].(string); ok || targetPath != "" {
		kindForPolicy := targetKind
		if kindForPolicy == "" {
			kindForPolicy, _, _ = vocabulary.SplitRecordPath(targetPath)
		}
		if verdict, rule, perr := l.ds.policyVerdict(ctx, kindForPolicy, proposeOp, l.ag.Identity()); perr == nil &&
			verdict == policyGate {
			l.ds.maybeJudge(id, rule)
		}
	}
	return toolJSON(map[string]any{"id": id}), true
}

// --- function tools ---------------------------------------------------------------

// dispatchFunction runs one callable through the existing machinery — the
// same runner invoke a host Call uses — then holds every returned effect to
// the AGENT's emit and applies under the agent's actor. Both envelopes gate:
// the function's own capabilities bounded the decode inside runCallable, and
// the agent's emit bounds what this agent may let land.
func (l *agentLoop) dispatchFunction(ctx context.Context, c *toolRun, fn *vocabulary.Function, args map[string]any) (string, bool) {
	var input any
	if args != nil {
		input = args
	}
	if fn.Input != nil {
		if err := vocabulary.CheckValue(fn.Input, input); err != nil {
			return toolError("input: " + err.Error()), false
		}
	}
	// The function tool re-checks the callee's bundle lifecycle under the
	// agent root's already-held fence: an agent cannot invoke — or
	// commit effects from — a disabled bundle's function. No re-acquire; the
	// lease rides ctx from the agent's root admission.
	if _, _, err := l.ds.admitCallable(ctx, fn.Package, fn.Identity()); err != nil {
		return toolError(err.Error()), false
	}
	// The tool key derives from the STABLE delivery identity plus the call
	// path and ordinal — never the thread id, which is minted fresh per
	// attempt: a retried delivery hands an external deduper the SAME key,
	// so an effectful tool that honors idempotency keys never double-fires.
	key := fmt.Sprintf("%s/agent/%s/%d", l.in.delivery, l.ag.Identity(), c.seq)
	// The loop's effective emit rides the origin: an agent the function
	// body runs starts under it, as a sub-agent does (record 0121).
	fctx := withCallOrigin(ctx, withCallOriginAccounts(callOrigin{
		causedBy: l.in.causedBy, stack: l.in.callStack,
		emitCeiling: l.emit, ceilinged: true,
		// An agent the body runs is part of this detached turn: a stop
		// reaches it as it reaches a sub-agent.
		stopHub: l.in.stopHub,
	}, l.in.accountsRestricted, l.in.accounts))
	// The timeout bounds the body alone: the effects below apply under the
	// loop's context, so a call cut short applies none of them.
	rctx, cancel, bound := l.toolContext(fctx, fn)
	effects, output, err := l.ds.runCallable(rctx, fn, runner.Input{
		Mode: runner.ModeCall, Args: input,
		CausalDepth:    l.in.causalDepth,
		IdempotencyKey: key,
	})
	late, timedOut := toolTimedOut(ctx, rctx, bound)
	cancel()
	if timedOut {
		return late, false
	}
	if err != nil {
		// The model reads what the body said. The traceback under it names the
		// server's own files and stays in the server log, which carries the
		// whole error under this call's key (callBackend.failed).
		return toolError(failureText(err.Error())), false
	}
	if fn.Output != nil {
		if err := vocabulary.CheckValue(fn.Output, output); err != nil {
			return toolError("output: " + err.Error()), false
		}
	}
	if err := l.effectsAllowed(effects); err != nil {
		return toolError(err.Error()), false
	}
	// The policy door, per effect, matched on this agent and on the function
	// whose body returned the effect, plus the declaration's own floor
	// (`confirmation: always` gates whatever any policy says). Effects are
	// all-or-nothing, so ONE gated or refused effect holds the whole batch:
	// half-applying around a gate would lie about what the function did. A
	// refused one leaves nothing behind. Otherwise EVERY gated effect becomes a
	// request, since accepting one applies that one alone, and the message
	// names them all.
	rules, err := l.ds.loadPolicies(ctx)
	if err != nil {
		return toolError(err.Error()), false
	}
	var held []*gatedWrite
	kept := make([]effect, 0, len(effects))
	for i, ef := range effects {
		verdict, rule, err := effectVerdict(rules, fn, ef, l.ag.Identity())
		if err != nil {
			return toolError(err.Error()), false
		}
		op := doorOp(ef.Action)
		if op == "" {
			kept = append(kept, ef)
			continue
		}
		ty, err := l.ds.resolveType(ef.Type)
		if err != nil {
			return toolError(err.Error()), false
		}
		policyID, policyVersion := "", int64(0)
		if rule != nil {
			policyID, policyVersion = rule.id, rule.version
		}
		switch verdict {
		case policyRefuse:
			return toolError(fmt.Sprintf("policy %s refuses %s %s for agent %s — nothing applied",
				policyID, op, ty.Identity, l.ag.Identity())), false
		case policyGate:
			l.gateOrdinal++
			held = append(held, &gatedWrite{
				op: op, kind: ty, id: ef.ID, props: ef.Properties,
				ifVersion: ef.IfVersion, ifAbsent: ef.IfAbsent,
				key:      fmt.Sprintf("%s/effect/%d/gate/%d", key, i, l.gateOrdinal),
				policyID: policyID, policyVersion: policyVersion,
				thread:   l.threadID,
				function: callableIdentity(ef.by),
				rule:     rule,
			})
		default:
			kept = append(kept, ef)
		}
	}
	if len(held) > 0 {
		if err := l.ds.convertToRequests(ctx, l.actor, l.in.causedBy, &c.changes, held); err != nil {
			return toolError(err.Error()), false
		}
		var requests, what []string
		for _, gw := range held {
			if gw.requestID == "" {
				// A create-only put of a live target: the no-op it would
				// have been, so it neither applies nor holds the batch.
				continue
			}
			l.in.tally.addEffect("gate")
			l.ds.maybeJudge(gw.requestID, gw.rule)
			requests = append(requests, gw.requestID)
			if one := gw.op + " " + gw.kind.Identity; !slices.Contains(what, one) {
				what = append(what, one)
			}
		}
		if len(requests) > 0 {
			subject := "effect " + what[0] + " is held"
			if len(requests) > 1 {
				subject = fmt.Sprintf("%d effects (%s) are held, each as a request of its own,", len(requests), strings.Join(what, ", "))
			}
			return toolError(heldForReview(subject+" and the batch did not apply — effects are all-or-nothing", requests...).Error()), false
		}
	}
	effects = kept
	if len(effects) > 0 {
		err = l.ds.inTx(ctx, l.actor, false, func(t *txn) error {
			t.causedBy = l.in.causedBy
			t.changeSink = &c.changes
			return t.applyEffects(l.emit, effects)
		})
		if err != nil {
			return toolError(err.Error()), false
		}
		for _, ef := range effects {
			l.in.tally.addEffect(ef.Action)
		}
	}
	return toolJSON(map[string]any{"output": output, "effects": len(effects)}), true
}

// effectsAllowed holds the effects of a function this agent ran to the
// agent's own grants, as its own writes are: every kind in its effective
// emit, and the machinery and the instructions only where its own writes name
// them (namedOnly). A function's body is not a way around the agent that
// called it, in a call or in a background job. The one exception is an
// internal kind the function's own package declares (a cache, a cursor): that
// is the package's machinery, not the substrate's, and its body is the one
// writer the package means for it (decision 0338). A declaration kind, a
// trigger and an instruction are core's and llm's, which ship no function
// body, so the exception never reaches them.
func (l *agentLoop) effectsAllowed(effects []effect) error {
	for _, ef := range effects {
		if !l.emitAllows(ef.Type) {
			return fmt.Errorf("effect %s %s: %s is not in agent %s's effective emit allowlist — nothing applied",
				ef.Action, ef.ID, ef.Type, l.ag.Identity())
		}
		ty, err := l.ds.resolveType(ef.Type)
		if err != nil {
			return err
		}
		if ownMachinery(ef.by, ty) {
			continue
		}
		if err := l.namedOnly(ty); err != nil {
			return fmt.Errorf("effect %s %s: %w", ef.Action, ef.ID, err)
		}
	}
	return nil
}

// ownMachinery reports whether ty is an internal kind of the package that
// declares fn, the function whose body returned the effect.
func ownMachinery(fn *vocabulary.Function, ty *vocabulary.Kind) bool {
	if fn == nil || fn.Package == "" || fn.Package != ty.Package || ty.Purpose != vocabulary.PurposeInternal {
		return false
	}
	_, held := namedOnlyData[ty.Identity]
	return !held && !isDeclarationKind(ty.Identity)
}

// --- sub-agents ------------------------------------------------------------------

// dispatchSubAgent is the child invocation: its OWN budgets, agentDepth+1
// against the CALLER's depth cap, a child thread naming its parent,
// the shared tally rolling cost onto the root. Synchronous — the child
// settles before the caller's loop continues.
func (l *agentLoop) dispatchSubAgent(ctx context.Context, c *toolRun, sub *vocabulary.Agent, args map[string]any) (string, bool) {
	// The lifecycle gate holds on the child hop too, re-checked under the
	// root's held fence: a disabled or uninstalled bundle's agent
	// refuses even when a live parent asks. No re-acquire; the lease rides ctx.
	if _, _, err := l.ds.admitCallable(ctx, sub.Package, sub.Identity()); err != nil {
		return toolError(err.Error()), false
	}
	depth := l.in.depth + 1
	if depth > l.ag.Budgets.Depth {
		return toolError(fmt.Sprintf("agent depth cap: %s would run at depth %d (cap %d)", sub.Identity(), depth, l.ag.Budgets.Depth)), false
	}
	input, _ := args["input"].(string)
	if input == "" {
		return toolError("input is required — the task for the sub-agent"), false
	}
	continued, _ := args["thread"].(string)
	if continued != "" {
		if err := l.continuedChild(ctx, sub, continued); err != nil {
			return toolError(err.Error()), false
		}
	}
	// The child chain's writes are the tally's entries past this mark: the
	// child and every grandchild append theirs to the one shared tally as
	// their own tool rows are stamped, and nothing on the child's run writes
	// after runAgent returns, so the stretch is complete whatever status the
	// child ended in, an error path that skipped its settle included.
	mark := l.in.tally.changesMark()
	// ctx carries this loop's deadline. The child takes it as its own minus
	// the parent's final-turn reserve instead of running up to the parent's
	// exact deadline: a slow child then leaves
	// the caller time to synthesize what happened instead of settling with no
	// reply. A cancellation still reaches the child through the run's own
	// context, which the deadline never ends (decision 0169).
	notAfter, hasDeadline := ctx.Deadline()
	if hasDeadline {
		notAfter = subagentDeadline(notAfter, nowUTC())
	}
	cctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(l.runCtx, cancel)()
	child := continued
	// An agent that never resumes is not followed: what it asked for is
	// reported to its conversation.
	var followed *followedChild
	follows := sub.Resume != vocabulary.AgentResumeNever
	if continued != "" && follows {
		if followed = l.ds.jobs.follow(continued, l.threadID, l.jobRow != ""); followed == nil {
			return toolError(errStillFollowed(continued).Error()), false
		}
	}
	since := nowUTC()
	outcome := &subagentOutcome{}
	res, err := l.ds.runAgent(cctx, sub, agentInvocation{
		mode: agentModeSubagent, autonomy: l.in.autonomy, user: input, notAfter: notAfter, outcome: outcome,
		parent: l.threadID, root: l.rootThread(), depth: depth, threadID: continued,
		environment: l.in.environment, environmentBinding: l.in.environmentBinding, accounts: l.in.accounts, accountsRestricted: l.in.accountsRestricted,
		// A stop of the detached turn stops the child with it, and the
		// child settles `stopped` on its own bounded writes.
		stopHub:  l.in.stopHub,
		causedBy: l.in.causedBy, causalDepth: l.in.causalDepth,
		tally: l.in.tally, callStack: l.in.callStack,
		// The child's ceiling is THIS loop's effective emit: intersection at
		// every hop, so delegation can only narrow, never widen.
		emitCeiling: l.emit, ceilinged: true,
		// The child's delivery identity extends the caller's by the stable
		// call path (this agent, this tool ordinal) — retries reproduce it.
		delivery: fmt.Sprintf("%s/agent/%s/%d", l.in.delivery, l.ag.Identity(), c.seq),
		// After commit, so a thread row that rolled back is never named.
		onThread: func(t *txn, id string) error {
			t.afterCommit = append(t.afterCommit, func() {
				child = id
				if follows {
					followed = l.ds.jobs.follow(id, l.threadID, l.jobRow != "")
				}
			})
			if l.jobRow == "" {
				return nil
			}
			// A restart finds the sub-agent of a working job by this.
			_, err := t.patch(eref{Kind: typeMessage, ID: l.jobRow}, substrate.PatchInput{Properties: map[string]any{"subagentWrites": subagentWrites(id, nil)}})
			return err
		},
	})
	if child != "" {
		// A child thread that never opened wrote nothing, and there is no
		// thread to name.
		c.writes = subagentWrites(child, l.in.tally.changesSince(mark))
	}
	if err != nil {
		l.ds.jobs.unfollow(followed)
		return toolError(err.Error()), false
	}
	if followed != nil {
		sctx, done := context.WithTimeout(context.WithoutCancel(ctx), agentChatWriteTimeout)
		stands, err := l.ds.childStands(sctx, child)
		done()
		if err != nil {
			l.ds.jobs.unfollow(followed)
			return toolJSON(map[string]any{"error": err.Error(), "thread": child}), false
		}
		if stands.goesOnByItself(res.Status) {
			c.job = &pendingJob{
				tool: c.tool, args: args, caller: l.threadID, root: l.rootThread(),
				run:   &toolRun{call: c.call, turn: c.turn, seq: c.seq, tool: c.tool, args: args, writes: c.writes},
				child: followed, sub: sub, since: since, last: res, outcome: outcome,
			}
			return toolJSON(waitingResult(sub, res, stands, c.writes)), true
		}
		l.ds.jobs.unfollow(followed)
	}
	return toolJSON(subagentResult(sub, res, outcome, c.writes)), res.Status != threadError
}

// continuedChild admits a sub-agent call that continues an earlier thread:
// one this caller's own thread opened for this same sub-agent. So a call
// resumes the conversation it started, with what the sub-agent already read
// and decided, and never takes over another agent's thread or reaches into
// another conversation's.
func (l *agentLoop) continuedChild(ctx context.Context, sub *vocabulary.Agent, id string) error {
	row, err := l.ds.Get(ctx, typeThread, id)
	if errors.Is(err, substrate.ErrNotFound) {
		return fmt.Errorf("thread %s: no such thread; leave thread out to start a fresh one", id)
	}
	if err != nil {
		return err
	}
	if agent := referenceID(row.Properties["agent"]); agent != sub.Identity() {
		return fmt.Errorf("thread %s is %s's, not %s's: continue a thread only with the sub-agent that answered it", id, agent, sub.Name)
	}
	if parent := referenceID(row.Properties[threadRelPare]); parent != l.threadID {
		return fmt.Errorf("thread %s was not opened from this conversation: leave thread out to start a fresh one", id)
	}
	if l.ds.jobs.follows(id) {
		return errStillFollowed(id)
	}
	return nil
}

// --- the completion transport ------------------------------------------------------

// system is the system prompt this run sends: the agent's own, then the
// kinds list where the agent holds `query`, then the engine's suffix where
// the invocation carries one. The declaration is never rewritten to carry
// either.
func (l *agentLoop) system() string { return l.systemPrompt }

// composeSystemPrompt lays the system prompt out once the thread is open:
// what moves least first, so a provider's cached prefix covers the most. The
// agent's prompt, the kinds list, the tools it can load, the engine's
// guidance, the pinned context the thread keeps, then the engine's suffix for
// a run whose reply it parses.
func (l *agentLoop) composeSystemPrompt() {
	waiting := ""
	if l.in.autonomy != autonomyPlan {
		// A run that only plans is not sent the tool that loads them.
		waiting = l.waiting.list()
	}
	l.systemPrompt = composeSystem(l.ag.Prompt, l.catalogue, waiting, l.guidance(), l.pinnedBlock, l.in.systemSuffix)
}

// cache is what a turn of the run asks the provider to keep: the tool cards,
// the system prompt and the conversation so far, keyed by the thread. A chat
// thread waits on a person between turns, often past five minutes, so it keeps
// its prefix an hour; every other run calls again as soon as a tool answers.
// The row's cache.ttl overrides both.
func (l *agentLoop) cache() *llm.Cache {
	ttl := l.provider.cacheTTL
	if ttl == "" {
		ttl = llm.CacheTTL5m
		if l.in.mode == agentModeChat {
			ttl = llm.CacheTTL1h
		}
	}
	return &llm.Cache{Key: l.threadID, TTL: ttl}
}

// cacheEnds are the messages a later request repeats the conversation up to.
// The next call of the run repeats all of it. The next run repeats what is
// stored: it drops this run's thinking, and what the run was shown without a
// row, such as its plan. So the last stored message is marked throughout, and
// beside it the tail, once the run has turns of its own. Before that the place
// goes to the message the run before set out from. Its entry is the one to
// read, and a breakpoint finds an entry no more than twenty blocks before it.
func (l *agentLoop) cacheEnds(messages []llm.Message) []int {
	if slices.ContainsFunc(messages[l.stored:], func(m llm.Message) bool { return m.Role == llm.RoleAssistant }) {
		return []int{l.stored - 1, len(messages) - 1}
	}
	return []int{previousStart(messages), l.stored - 1}
}

// previousStart is the message that the run before the one messages open set
// out from, or -1: the last of those between two runs, after the reply that
// ended one and before the first turn of the other. Work that goes on ends a
// run without a reply, and the row the next one starts from says so. A run
// that a stop or a failure cut off before its reply reads as part of the one
// before it, and the run after it writes its turns to the cache once more.
func previousStart(messages []llm.Message) int {
	i := len(messages) - 1
	for i >= 0 && messages[i].Role == llm.RoleUser {
		i--
	}
	start := -1
	for ; i >= 0; i-- {
		switch m := messages[i]; {
		case m.Role == llm.RoleUser:
			start = max(start, i)
			if _, ok := workContinuedRow(msgRoleSystem, m.Content); ok {
				return start
			}
		case start >= 0 && m.Role == llm.RoleAssistant:
			return start
		default:
			// Those before came to a run that was going.
			start = -1
		}
	}
	return start
}

const (
	chatBudgetNudge = "This is your last chance to use tools. Only one reply without tools remains after this. Answer now if you can."
	chatAnswerNudge = "This is your last turn. Answer now using what you have. Tools are unavailable. Say what remains uncertain or unfinished and ask for a useful missing detail if needed."
)

// planAfterTurns is the turn at which a request without a plan is long enough
// to need one.
const planAfterTurns = 8

const askForPlan = "This request has taken several steps and no plan was saved since its person's last message. If more than a step or two is left, save the plan now, " +
	"with every step and its status, and then go on. The person follows the work there, and work past this run's limits goes on by itself only with a plan."

// moreTurns takes back chatBudgetNudge from a run that chose a sandbox with
// the tools it had left.
const moreTurns = "The sandbox gives this run more turns, and it was not your last chance to use tools. Go on with the work."

// warnBudget tells a chat's run that its next to last turn is the last with
// tools, and that its last, which last reports, has none. bounded is a turn
// told so already. A run whose work goes on in a next one keeps its tools to
// the end and is told nothing. One that is far from its limits and saved no
// plan is asked for it once.
//
// A notice stays in the run's messages, and out of every later run's: a
// provider refuses or drops an earlier turn's signed thinking where what came
// before that turn is no longer sent.
func (l *agentLoop) warnBudget(ctx context.Context, messages []llm.Message, bounded bool) (warned []llm.Message, last bool) {
	left := l.limits.MaxTurns - l.turns
	if l.in.mode != agentModeChat || bounded || l.limits.MaxTurns < 2 {
		return messages, false
	}
	if left > 1 {
		if l.warnedAt != 0 {
			l.warnedAt = 0
			return append(messages, llm.Message{Role: llm.RoleUser, Content: moreTurns}), false
		}
		if l.turns != planAfterTurns || l.askedForPlan {
			return messages, false
		}
		if _, planless := l.goesOn(ctx); !planless {
			return messages, false
		}
		l.askedForPlan = true
		return append(messages, llm.Message{Role: llm.RoleUser, Content: askForPlan}), false
	}
	next, planless := l.goesOn(ctx)
	if next != nil {
		if left == 0 {
			l.promised = next
		}
		return messages, false
	}
	notice := ""
	switch left {
	case 1:
		if len(l.defs) > 0 {
			notice = chatBudgetNudge
			if planless {
				notice += " " + savePlanNudge
			}
		}
	case 0:
		last, notice = true, chatAnswerNudge
	}
	if notice == "" || l.warnedAt == l.turns {
		// A turn an overflow handed back holds its notice already.
		return messages, last
	}
	l.warnedAt = l.turns
	return append(messages, llm.Message{Role: llm.RoleUser, Content: notice}), last
}

// turnRequest is the model call one turn makes. A deadline's last turn keeps
// its tools: it can still save work.
func (l *agentLoop) turnRequest(messages []llm.Message, withoutTools bool) llm.Request {
	req := llm.Request{
		Model: l.model, System: l.system(), Messages: messages,
		Tools: l.cards(), Params: l.params, Cache: l.cache(), DisableTools: withoutTools,
	}
	req.Cache.Ends = l.cacheEnds(messages)
	if l.in.autonomy == autonomyPlan {
		req.System += "\nPlan only. Read relevant records and maintain a conversation plan. Do not execute, delegate or mark proposed actions done. Wait for the owner to switch to execution."
		req.Tools = slices.DeleteFunc(slices.Clone(req.Tools), func(tool llm.Tool) bool {
			b := l.byName[tool.Name].builtin
			return b != vocabulary.AgentToolThreadTask && !isReadBuiltin(b)
		})
	}
	// Moss's declared ceiling also covers one-shot calls and wires that
	// require it. Clear it only on this chat request, after provider defaults
	// have merged. Operator-paid requests keep the ceiling admission priced.
	if l.in.mode == agentModeChat && l.provider.operator == nil && l.ag.Identity() == vocabulary.PackageAssistant+"/moss" {
		if policy, _ := l.provider.wire.Policy(); policy.CanOmitMaxTokens {
			req.Params.MaxTokens = 0
		}
	}
	return req
}

// admitted fails once the conversation's sandbox no longer lets it go to this
// model.
func (l *agentLoop) admitted(ctx context.Context) error {
	if l.in.environmentBinding == "" {
		return nil
	}
	if _, err := l.ds.sandboxAdmission(ctx, l.in, l.ag, l.provider.id, l.model); err != nil {
		return l.ds.namedRefusal(ctx, l.in, l.ag, err)
	}
	return nil
}

// complete runs one model turn through the provider's wire adapter:
// streaming (deltas through emit) when a client is attached, one-shot
// otherwise. The wire lives in internal/llm; the loop only ever sees the
// neutral request and result.
func (l *agentLoop) complete(ctx context.Context, req llm.Request) (*llm.Result, error) {
	if err := l.admitted(ctx); err != nil {
		return nil, err
	}
	l.reasoning = turnReasoning{}
	l.partial.Reset()
	var onDelta func(llm.Delta)
	if l.in.emit != nil {
		// A turn's text is never restarted: a call made again for a turn that
		// already streamed (the retry after a context overflow) streams under
		// a new ordinal, so a piece's position always counts from the first
		// piece its `turn` ever carried. The abandoned ordinal names no row.
		if l.replyTurn >= 0 && l.turnStreamed {
			l.replyTurn = -1
		}
		l.turnStreamed = false
		turn := l.reserveReplyTurn()
		// Each piece says how many code points of its kind this turn streamed
		// before it (decision 0317): text and reasoning count apart, and both
		// start at 0 with the turn.
		textAt, reasoningAt := 0, 0
		onDelta = func(d llm.Delta) {
			switch {
			case d.Reasoning != "":
				at := reasoningAt
				reasoningAt += utf8.RuneCountInString(d.Reasoning)
				l.turnStreamed = true
				l.reasoning.add(d.Reasoning, time.Now())
				l.event(substrate.AgentEvent{Kind: substrate.AgentEventReasoning, Text: d.Reasoning, Turn: turn, At: &at})
			case d.Text != "":
				at := textAt
				textAt += utf8.RuneCountInString(d.Text)
				l.turnStreamed = true
				l.partial.WriteString(d.Text)
				l.event(substrate.AgentEvent{Kind: substrate.AgentEventDelta, Text: d.Text, Turn: turn, At: &at})
			}
		}
	}
	if err := l.ds.loadChatImages(ctx, &req); err != nil {
		return nil, err
	}
	return l.client.Complete(ctx, req, onDelta)
}

// dropThinking takes the signed thinking out of messages and reports whether
// they held any. Its text goes too, or the openai wire would send that in its
// place.
func (l *agentLoop) dropThinking(messages []llm.Message) bool {
	dropped := 0
	for i := range messages {
		if len(messages[i].ReasoningBlocks) > 0 {
			messages[i].Reasoning, messages[i].ReasoningBlocks = "", nil
			dropped++
		}
	}
	if dropped > 0 {
		l.ds.svc.log.Info("substrate: a run goes on without the thinking its model refused", "thread", l.threadID, "replies", dropped)
	}
	return dropped > 0
}

// agentReasoningRunes bounds the reasoning an assistant row keeps: the row is
// a transcript people read, and the whole chain is thousands of tokens a
// turn that nothing replays (decision 0171). The first runes are kept.
const agentReasoningRunes = 4000

// turnReasoning is one completion's thinking: the bounded text the assistant
// row keeps, and how long the model thought. The time runs from the first
// streamed piece of reasoning to the last, the console's live count measures
// the same span, and a one-shot completion streams none and records no time.
type turnReasoning struct {
	text     strings.Builder
	runes    int
	start    time.Time
	last     time.Time
	streamed bool
}

// add takes one streamed piece, arrived at now.
func (r *turnReasoning) add(piece string, now time.Time) {
	r.last = now
	if !r.streamed {
		r.streamed, r.start = true, now
	}
	r.keep(piece)
}

// settle takes the result's reasoning when nothing streamed: a one-shot
// completion carries it whole on the result alone.
func (r *turnReasoning) settle(whole string) {
	if !r.streamed {
		r.keep(whole)
	}
}

func (r *turnReasoning) keep(piece string) {
	for _, c := range piece {
		if r.runes >= agentReasoningRunes {
			return
		}
		r.text.WriteRune(c)
		r.runes++
	}
}

// stamp adds the reasoning to an assistant row's properties. A model that
// thought without exposing the text (Anthropic's omitted display) leaves the
// row as it was.
func (r *turnReasoning) stamp(props map[string]any) map[string]any {
	if strings.TrimSpace(r.text.String()) == "" {
		return props
	}
	props["reasoning"] = r.text.String()
	if r.streamed {
		props["reasoningMillis"] = max(0, r.last.Sub(r.start).Milliseconds())
	}
	return props
}

// noteRaised records a record this turn raised that waits on a person.
func (l *agentLoop) noteRaised(item substrate.PushItem) {
	l.raisedMu.Lock()
	defer l.raisedMu.Unlock()
	l.raised = append(l.raised, item)
}

// raisedItems are the records this turn raised so far.
func (l *agentLoop) raisedItems() []substrate.PushItem {
	l.raisedMu.Lock()
	defer l.raisedMu.Unlock()
	return append([]substrate.PushItem(nil), l.raised...)
}
