package runner

import (
	"context"
	"errors"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The invoke protocol (version 6), pinned so a later transport swap (Connect
// Describe/Invoke on a local socket) is mechanical — the frames below map
// 1:1 onto RPCs and the host-call frames onto a bidirectional stream.
//
// Every parent→child request carries a monotonically increasing `reqId`;
// every child→parent frame carries an explicit `kind` and echoes the request
// id it belongs to. Anything else on the protocol stream — a missing kind, a
// stale or mismatched reqId, an undecodable line — is a desync: the parent
// KILLS the child (its state is unknowable) and the delivery rides the
// dispatcher's ordinary retry-then-park.
//
//	parent → child   {"op": "register", "reqId": N, "id": <key>, "source": <body>}   (python host only)
//	                 {"op": "deregister", "reqId": N, "id": <key>}                   (python host only)
//	                 {"op": "describe", "reqId": N}
//	                 {"op": "invoke", "reqId": N, "id": <key>, "input": Input}
//	child → parent   {"kind": "response", "reqId": N, "ok": true, "output": ..., "effects": [...], "more": {"cursor": ...}?}
//	                 {"kind": "response", "reqId": N, "ok": false, "error": "...", "temporary": true?}
//	                 {"kind": "response", "reqId": N, "ok": true, "functions": [...], "protocol": 7}   (describe)
//	                 {"kind": "log", "reqId": N, "line": "..."}   (during an invoke, unanswered)
//
// A body's log lines travel as `log` frames, one per line, written the moment
// the body writes the line, and the parent hands each to Backend.Log as it
// reads it. Version 5 carried them on the response, so a body the runner
// killed at its timeout lost every line it had written, and with them the
// only account of where its time went.
//
// A failed response's optional `temporary` says a later attempt may not meet
// the failure: the body raised host.Temporary, or let a network error or a
// server's "try later" answer escape (host.py _temporary). Version 6 had no
// such word, and every failure rode the same three quick attempts.
//
// A failed reply's optional `compacted` says the host call was refused
// because the substrate cannot resume its cursor (substrate.ErrStaleHistory),
// and the child raises host.Compacted for it alone, never for an error's
// words. Version 7 had no such word.
//
// A response's optional `more` is the PAGED-CHECKPOINT continuation: it means
// "this page is done — commit its effects, then re-invoke me with this
// cursor". The host commits the page's effects and the opaque `more.cursor`
// together, then re-invokes the SAME body OFF THE CAUSAL CHAIN (the same
// causalDepth, no self-emit) with the cursor echoed back on the next
// invoke's `resume` field, draining until a response omits `more`. Backfill
// paging without spending the causal-depth budget; incremental deliveries
// (no `more`) are untouched.
//
// While an invoke is in flight the child may interleave HOST CALLS — the
// capability-scoped read API plus `call`, the function-to-function
// invocation — each carrying the invoke's reqId and answered by the
// parent's next line:
//
//	child → parent   {"kind": "call", "reqId": N, "host": "get"|"list"|"search"|"aggregate", "params": {...}}
//	child → parent   {"kind": "call", "reqId": N, "host": "call", "params": {"function": "<identity>", "input": ...}}
//	child → parent   {"kind": "call", "reqId": N, "host": "units.convert"|"units.canonical"|"units.converts", "params": {...}}
//	parent → child   {"kind": "reply", "reqId": N, "ok": true, "result": {...}} / {"kind": "reply", "reqId": N, "ok": false, "error": "...", "compacted": true?}
//
// The three `units.*` calls answer from the repository's unit graph
// (units.go): no grant gates them, and each charges one call.
//
// A `get` call's optional `timeoutMs` is that one read's own bound: a read
// that has not answered by then is answered `ok: false`, and the body goes
// on inside its invocation's deadline. Version 8 had no such bound, so a
// read a body could do without ended the body when it outlasted the
// invocation, whatever the body had already done.
//
// A `call` runs the target function to completion INSIDE the caller's
// invocation: the parent gates it on `permissions.call` and
// `permissions.agents` together, charges the caller's call budget, runs the
// target body (its effects accumulate into the CALLER's delivery
// transaction) and replies with the target's output. A target on
// `permissions.agents` is an agent instead: the engine runs it to
// settlement and replies with its result (engine record 0121).
//
// One frame per line, JSON. The protocol stream is the child's ORIGINAL
// stdout, which the host detaches from user code before any body runs: it dups
// fd 1 for itself and rebinds sys.stdout into the invocation's capped logs (and
// sys.stdin to /dev/null). A body's print therefore lands in logs, never raw on the
// wire. Child stderr is captured by the parent into a capped ring buffer
// surfaced on failures. The child caps its response frames and changelog lines
// below the parent's scanner ceiling; a frame over the ceiling is a scanner
// error that kills the child rather than wedging it.

// ProtocolVersion pins the wire contract above, and host.py answers a describe
// with the same number. NOTHING AT RUNTIME COMPARES THE TWO: the parent
// negotiated a version when a compiled artifact could outlive the binary that
// built it, and one SDK shipping inside this binary cannot. hostpy_test.go is
// what refuses them drifting, so the frames a reader trusts stay the frames
// the child serves.
const ProtocolVersion = 9

// The invocation modes.
const (
	// ModeRecord is a dispatched record delivery (moves the trigger cursor).
	ModeRecord = "record"
	// ModeSchedule is a due RRULE fire (advances the trigger's fire state,
	// no changelog row underneath).
	ModeSchedule = "schedule"
	// ModeWebhook is a webhook trigger's delivery: a public POST, whose
	// request rides the envelope under `request`, or an authenticated wake,
	// which carries none. Mints nothing durable but a run row.
	ModeWebhook = "webhook"
	// ModeManual is an owner's run or a parked retry (no cursor motion).
	ModeManual = "manual"
	// ModeCall is a direct invocation with arbitrary input — the HTTP call
	// API or another function's host Call. No cursor, no envelope.
	ModeCall = "call"
)

// Input is one invocation, exactly what the runtime contract pins: mode, the
// level-triggered envelope, the args (a call's, or a schedule trigger's
// `arguments`), config (nil for now), the read budgets, the causal depth and
// the idempotency key.
type Input struct {
	Mode string `json:"mode"`
	// Envelope carries change/record/repository — the same three bindings the
	// trigger's `when:` guard evaluates (Envelope below builds it). Schedule
	// and webhook deliveries carry fire/repository instead; call mode carries no
	// envelope at all.
	Envelope map[string]any `json:"envelope,omitempty"`
	// Args is call mode's input, or the `arguments` of the schedule trigger
	// that fired, validated against the function's declared `arguments:`.
	Args any `json:"args,omitempty"`
	// Config is the callable's resolved configuration, as the engine resolves
	// it from the bundle's injected inputs and account rows
	// (engine/invocationconfig.go); nil for a callable outside any bundle.
	Config map[string]any `json:"config,omitempty"`
	// Resume is the PAGED-CHECKPOINT cursor: the opaque `more.cursor` the
	// previous page of THIS invocation chain returned, handed straight back so
	// the body picks up where it left off. Nil on a fresh delivery and on
	// every non-paged one — a body that never returns `more` never sees it.
	Resume any `json:"resume,omitempty"`
	// Budgets mirrors the manifest's read budgets, informational — the host
	// enforces them per call.
	Budgets *Budgets `json:"budgets,omitempty"`
	// CausalDepth is how many caused_by hops sit under the triggering
	// change, sub-calls included — each host Call hands the callee its
	// caller's depth plus one; the cap is the dispatcher's.
	CausalDepth int `json:"causalDepth"`
	// CallDepth is how many host Calls deep this invocation sits: 0 for a
	// delivery or a top-level call, +1 per nested Call. It also selects the
	// python host slot, so a nested python body never waits on the process
	// its caller is blocking.
	CallDepth int `json:"callDepth,omitempty"`
	// IdempotencyKey identifies the delivery ("<repository>/<trigger>/<seq or
	// fire id>", repository-qualified because per-repository changelog sequences
	// collide): a body that talks to the outside world can dedupe on it.
	IdempotencyKey string `json:"idempotencyKey"`
}

// Budgets is the per-invocation read budget.
type Budgets struct {
	Calls int `json:"calls"`
	Rows  int `json:"rows"`
}

// Result is a completed invocation: the output value, the raw effect values
// (the engine decodes them against the capability envelope), the body's log
// lines (each already handed to Backend.Log as it arrived) and — for a paged
// body — the continuation.
type Result struct {
	Output  any
	Effects []any
	Logs    []string
	// More, non-nil, is the paged-checkpoint continuation: this page is done
	// but the body has more work. The host commits this page's effects and
	// More.Cursor together, then re-invokes the body OFF THE CAUSAL CHAIN with
	// Resume set to More.Cursor. Nil means drained — the ordinary single-shot
	// completion.
	More *Continuation
	// Refused is every list of the run the substrate refused, the body
	// having caught each (and those of every call it made, at any depth):
	// the run answered, and what fails after it (its effects refused, its
	// page's commit) is decided as a failed run carrying them is
	// (RefusedCursorError).
	Refused []RefusedCursor
}

// Continuation is a paged body's "not done yet": an opaque resume cursor the
// host persists and hands back verbatim. The host never interprets it — a
// seq, a page token, a provider cursor, whatever the body needs to resume.
type Continuation struct {
	Cursor any `json:"cursor,omitempty"`
}

// Backend is where the host calls land. Get addresses one record by its
// FULL identity — the (type, id) pair; a bare id names nothing — and returns
// nil (no error) when no record of that type has the id: absence is a normal
// answer. Call runs another function to completion under the CALLER's
// delivery (the engine gates depth, recursion and input shape; the runner
// gates the allowlist and budget) and returns its output.
// ResolveKind turns a kind REFERENCE — bare (`task`) or authority-qualified
// (`samples.substrate.reamde.dev/tasks/task`) — into the identity the store and the reads
// allowlist are written in. It is the one thing the runner cannot answer for
// itself: the registry lives on the other side of this interface, and without
// it a reads capability declared in one spelling would refuse a body that asks
// in the other. An unknown name comes back unchanged, so it fails the
// allowlist exactly as an undeclared kind does. ResolveCallable is the same
// for a function or agent identity: the call allowlist is written in the
// identity the registry keys, and a body may name a callable in any spelling
// the registry accepts (the repository's full name for `~`).
// Log takes one line of the body's log as the runner reads it, while the body
// is still running, so whatever it records survives a body that never
// returns.
type Backend interface {
	Get(ctx context.Context, typ, id string) (*substrate.Record, error)
	List(ctx context.Context, q substrate.Query) (*substrate.Page, error)
	Search(ctx context.Context, in substrate.SearchInput) (substrate.SearchResult, error)
	// Aggregate is the aggregate read (substrate.Dataset.Aggregate).
	Aggregate(ctx context.Context, q substrate.AggregateQuery) (*substrate.AggregateResult, error)
	// Call's refusals are those of the nested run that answered, at every
	// depth; a nested run that failed carries its own on its error
	// (RefusedCursorError). Both join the calling run's.
	Call(ctx context.Context, function string, args any) (any, []RefusedCursor, error)
	ResolveKind(name string) string
	ResolveCallable(name string) string
	Log(line string)
	// Units is the repository's unit graph the unit host calls convert
	// through (decision 0186).
	Units(ctx context.Context) (*vocabulary.UnitGraph, error)
}

// The deterministic trip reasons: retrying reproduces them, so the
// dispatcher parks immediately instead of burning attempts.
var (
	ErrReadForbidden = errors.New("read outside the reads allowlist")
	ErrReadBudget    = errors.New("read budget exhausted")
	ErrCallForbidden = errors.New("call outside the call allowlist")
	// ErrRetired: Reconcile retired the installation between the delivery's
	// process lookup and its write, so the registry no longer has this body.
	// Deterministic, because a dispatcher retry carries the same spec and
	// would start the retired body again; parking is the honest outcome, and
	// the trigger's next delivery loads whatever replaced it.
	ErrRetired = errors.New("installation retired mid-delivery")
)

// ErrTemporary marks a failure a later attempt may not meet: the body said so
// (`temporary` on its response) or ran out of time. The engine retries such
// a delivery over minutes rather than setting it aside (decision 0266).
var ErrTemporary = errors.New("temporary failure")

// Temporary reports whether the error is a temporary failure.
func Temporary(err error) bool { return errors.Is(err, ErrTemporary) }

// RefusedCursor is one list of a run the substrate refused because it can no
// longer resume the cursor the list sent (substrate.ErrStaleHistory, the
// reply marked `compacted`): the refusal as the backend returned it, and the
// exact `after` that list sent.
type RefusedCursor struct {
	Refusal error
	Cursor  string
}

// RefusedCursorError is a failed run in which the substrate refused one or
// more of the body's lists: Refused is every such refusal, in order, as the
// runner recorded each while it answered the call, so nothing reads them
// from the failure's words. Err is the run's failure as it would be without
// them, whichever way the run failed (the body's error, a body that caught a
// refusal and failed or hung, a lost child, a broken exchange, a tripped
// limit), and reads through, so a temporary failure stays one. A paged drain
// resumed from its saved continuation reads them (engine functions.go
// refusedContinuation): where the continuation holds one of the cursors, a
// retry would send the refused position again.
type RefusedCursorError struct {
	Refused []RefusedCursor
	Err     error
}

func (e *RefusedCursorError) Error() string { return e.Err.Error() }

func (e *RefusedCursorError) Unwrap() error { return e.Err }

// temporaryError is a failure's own text marked temporary: what a reader of
// the parked row sees is the text alone.
type temporaryError struct{ msg string }

func (e *temporaryError) Error() string { return e.msg }

func (e *temporaryError) Is(target error) bool { return target == ErrTemporary }

// Deterministic reports whether the error is a trip a retry would reproduce.
func Deterministic(err error) bool {
	return errors.Is(err, ErrReadForbidden) || errors.Is(err, ErrReadBudget) ||
		errors.Is(err, ErrCallForbidden) || errors.Is(err, ErrRetired)
}

// Envelope assembles the level-triggered envelope for one delivery: the
// change (op, changed property names), the record's CURRENT state — nil
// after a delete — and the repository, named by its `authority`, which is the
// one name it has. Only the record's trimmed shape crosses: id, kind
// reference, VERSION and properties. The `when:` guard binds this map
// directly; the runner marshals it to the body.
//
// `version` is the record's edit counter as the delivery read it, which is
// what a body stamps a guarded write with (`host.effects.patch(…,
// if_version=host.version(envelope["record"]))`). It rides the envelope rather
// than costing a host read because a delivery has already loaded the row, and
// because a read a moment later is a different version from the one the
// delivery is about (decision 0093).
func Envelope(ch substrate.Change, e *substrate.Record, repositoryAuthority string) map[string]any {
	change := map[string]any{
		"seq":   ch.Seq,
		"op":    OpOf(ch),
		"kind":  ch.Kind,
		"id":    ch.RecordID,
		"actor": ch.Actor,
	}
	if ch.OnBehalfOf != "" {
		change["onBehalfOf"] = ch.OnBehalfOf
	}
	// The changed-property names, when the payload carries them: the
	// level-triggered contract names what moved, never the old values.
	if names, ok := ch.Payload["properties"].([]any); ok && len(names) > 0 {
		change["changed"] = names
	}
	// A put that brought a deleted record back is an update whose `changed` is
	// how it differs from the record that was deleted, which may be nothing. So
	// the return is said by itself, or no guard could wait for it.
	if restored, _ := ch.Payload["restored"].(bool); restored {
		change["restored"] = true
	}
	envelope := map[string]any{
		"change":     change,
		"record":     nil,
		"repository": map[string]any{"authority": repositoryAuthority},
	}
	if e == nil {
		return envelope
	}
	envelope["record"] = map[string]any{
		"id":         e.ID,
		"kind":       e.Kind,
		"version":    e.Version,
		"properties": e.Properties,
	}
	return envelope
}

// FireEnvelope assembles the envelope for a schedule or webhook delivery:
// no change, no record — just the fire's identity and the repository. A
// public webhook delivery adds `request` beside them (engine/webhooks.go):
//
//	request:
//	  method: POST
//	  contentType: application/json        # the media type, parameters stripped
//	  headers: {x-github-event: push, …}   # lowercased; the body's plus source.webhook.headers
//	  query: {a: [b]}
//	  body: {text: "…"} | {base64: "…"}    # byte-exact; absent for multipart
//	  parts:                               # multipart/form-data only
//	    - {name: transcription, value: "…"}
//	    - {name: audio, filename: rec.m4a, mediaType: audio/mp4, size: 4194304,
//	       blob: blob-sha256-…}             # a file part, stored before the fire
//
// `at` keeps its fraction of a second: a webhook's is the instant the door
// received the request, and a stored request's signature timestamp, which
// may be in milliseconds, is measured against it on a retry.
func FireEnvelope(fireID string, at time.Time, repositoryAuthority string) map[string]any {
	return map[string]any{
		"fire": map[string]any{
			"id": fireID,
			"at": at.UTC().Format(time.RFC3339Nano),
		},
		"repository": map[string]any{"authority": repositoryAuthority},
	}
}

// OpOf maps a changelog row onto the create/update/delete vocabulary
// trigger sources declare: a put whose payload says `created` is a create, delete
// and gc are deletes, everything else — patch, merge, split,
// a restoring put — is an update.
func OpOf(ch substrate.Change) string {
	switch ch.Op {
	case substrate.OpPut:
		if created, _ := ch.Payload["created"].(bool); created {
			return vocabulary.FunctionOpCreate
		}
		return vocabulary.FunctionOpUpdate
	case substrate.OpDelete, substrate.OpGC:
		return vocabulary.FunctionOpDelete
	default:
		return vocabulary.FunctionOpUpdate
	}
}
