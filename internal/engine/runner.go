package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/internal/window"
)

// The engine's half of the run contract: build the level-triggered envelope,
// evaluate the compiled `when:` guard (CEL — the guard dialect and nothing
// more), hand the body to the shared runner child process, and decode the
// returned effects against the capability envelope (effects.go). A body may
// host-Call other functions: the callee runs to completion inside the
// caller's invocation, its effects accumulate — decoded against the
// CALLEE's envelope — and everything applies together in the CALLER's
// delivery transaction. Nothing here can crash the dispatcher — every error
// is a delivery error the caller retries and parks.

// deliveryEnvelope assembles the envelope for one delivery. The record is
// loaded OUTSIDE any transaction and without the changelog append lock: the
// change row is a hint, current state is what the callable sees.
func (ds *dataset) deliveryEnvelope(ctx context.Context, ch substrate.Change) (map[string]any, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: ch.Kind, ID: ch.RecordID})
	if err != nil {
		return nil, err
	}
	var e *substrate.Record
	if row != nil && row.DeletedAt == nil {
		if e, err = ds.hydrate(ctx, ds.db, row, false); err != nil {
			return nil, err
		}
	}
	envelope := runner.Envelope(ch, e, ds.Repository().Authority)
	return withActorFacts(envelope, actorKeyIn(ctx, ds.db, ch.Actor)), nil
}

// withActorFacts adds to a delivery's change what its actor is, beside the
// link to its record: its type, and the package whose code or installs it
// is, so a guard can tell a package's own writes from everyone else's
// without a spelling (decision 0270).
func withActorFacts(envelope map[string]any, key substrate.Actor) map[string]any {
	change, _ := envelope["change"].(map[string]any)
	if change == nil {
		return envelope
	}
	if typ := substrate.ActorTypeOf(key); typ != "" {
		change["actorType"] = typ
	}
	if pkg := actorPackageOf(key); pkg != "" {
		change["actorPackage"] = pkg
	}
	return envelope
}

// loadRowDB reads one record row by its full (type, id) identity, outside
// any transaction.
func (ds *dataset) loadRowDB(ctx context.Context, ref eref) (*erow, error) {
	return ds.loadRowOn(ctx, ds.db, ref)
}

// loadRowOn is loadRowDB read through q: the pool, or a transaction the
// caller holds, which must read through it rather than take a second
// connection from the shared pool.
func (ds *dataset) loadRowOn(ctx context.Context, q dbx, ref eref) (*erow, error) {
	row, err := scanRecord(q.QueryRowContext(ctx,
		`SELECT `+recordCols+` FROM records WHERE kind = $1 AND id = $2`, ref.Kind, ref.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

// evalWhenProgram runs one compiled guard against the envelope's bindings.
//
// A guard that indexes a property not yet on the record — tokenStatus before
// OAuth lands, any writer-gated optional before its writer has run — raises
// CEL's "no such key". That absence is a normal NON-MATCH, not an
// infrastructure failure: the delivery SKIPS (and its cursor advances) instead
// of parking-and-retrying an account that will never satisfy the guard until a
// later write anyway. Authors should still reach for the `"k" in map` idiom
// (it short-circuits and reads cleaner); this keeps a missing guard from
// bricking a pre-write record behind a parked delivery. Every other eval error
// (a real type error, an interrupt, a cost-limit trip) still surfaces.
func evalWhenProgram(ctx context.Context, prog cel.Program, envelope map[string]any) (bool, error) {
	out, _, err := prog.ContextEval(ctx, envelope)
	if err != nil {
		if isMissingKeyErr(err) {
			return false, nil
		}
		return false, fmt.Errorf("when: %w", err)
	}
	b, ok := out.(types.Bool)
	if !ok {
		return false, fmt.Errorf("when: returned %s, not a boolean", out.Type().TypeName())
	}
	return bool(b), nil
}

// isMissingKeyErr reports whether a CEL eval error is the map-index miss on an
// absent key — "no such key: <k>", CEL's stable message for indexing a map
// with a key it does not hold.
func isMissingKeyErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such key")
}

// runnerSpec flattens one function's body and capabilities for the runner,
// pinned to this repository. Both runners key installations on repository
// id and function identity. A rename leaves the installation in place.
func (ds *dataset) runnerSpec(fn *vocabulary.Function) runner.Spec {
	return ds.runnerSpecIn(fn, ds.registry())
}

// runnerSpecIn is runnerSpec against an EXPLICIT registry — the candidate at
// admission time, where a bundle's shared modules must resolve BEFORE the new
// registry publishes (registration prepares bodies before activation, so the
// live registry does not yet carry the bundle).
func (ds *dataset) runnerSpecIn(fn *vocabulary.Function, reg *vocabulary.Registry) runner.Spec {
	spec := runner.Spec{
		Repository: ds.info.ID, Function: fn.Identity(),
		Runtime: fn.Runtime, Source: fn.Source, TimeoutMs: int(fn.Timeout / time.Millisecond),
		// The runner gates the union; the engine reads which list names the
		// target to tell a function from an agent (callBackend.Call).
		CallTargets: slices.Concat(fn.Caps.Call, fn.Caps.Agents),
		// The network declaration reaches the runner so the sandbox can
		// enforce its EMPTINESS: a body that declared no egress gets no
		// sockets. Before this it stopped at the manifest.
		Network: fn.Caps.Network,
	}
	if fn.Caps.Reads != nil {
		spec.ReadTypes = fn.Caps.Reads.Kinds
		spec.ReadCalls = fn.Caps.Reads.Calls
		spec.ReadRows = fn.Caps.Reads.Rows
	}
	// A bundled function sees its bundle's shared library modules on the import
	// path (PYTHONPATH for python, the vendored `lib` package for go). The
	// module set re-keys the installation, so changing one re-registers or
	// rebuilds the body exactly like editing it.
	if b, ok := reg.BundleOf(fn.Package); ok && len(b.Modules) > 0 {
		spec.Modules = b.Modules
	}
	if ds.usesFunctionWorker() {
		// Every worker uses the declared-host filter. Its installation
		// key must track a host change even for a shipped package.
		spec.Outside = true
		if pkg, ok := reg.PackageByName(fn.Package); ok && pkg.Source == vocabulary.SourcePublished {
			switch spec.Function {
			case "providers.substrate.reamde.dev/beeper/messagessync", "providers.substrate.reamde.dev/beeper/sendmessage":
				spec.Beeper = true
			}
		}
		spec.Grant, spec.Refusal = workerGrant(fn, reg, spec)
	}
	return spec
}

// runCallable executes one function body and returns EVERY effect to apply —
// sub-call effects first, in call order, then the body's own — plus the
// output value. The body runs BEFORE the effects transaction opens. It
// discards any paged-checkpoint continuation: the single-shot callers
// (manual run, host Call, the call API, the agent loop) never page.
func (ds *dataset) runCallable(ctx context.Context, fn *vocabulary.Function, in runner.Input) ([]effect, any, error) {
	effects, output, _, _, err := ds.runCallableRaw(ctx, fn, in)
	return effects, output, err
}

// runCallableRaw is runCallable with the paged-checkpoint continuation
// surfaced: a non-nil *runner.Continuation means the body finished a PAGE and
// wants re-invoking (the drain loop in functions.go). The delivery paths use
// this; everyone else takes runCallable and ignores paging. refused is
// every list of the run the substrate refused that the body caught, at any
// depth: what fails after the reply carries them, as a failed run does
// (refusedContinuation).
func (ds *dataset) runCallableRaw(ctx context.Context, fn *vocabulary.Function, in runner.Input) (_ []effect, _ any, _ *runner.Continuation, refused []runner.RefusedCursor, err error) {
	// THE BACKSTOP. A host function has no body to invoke: the engine implements
	// it, under the grants of whoever called it. Every door that can reach one
	// branches before here (CallFunction, the agent loop, trigger admission), so
	// arriving is a bug in this file's callers and not a user's mistake — an
	// internal error rather than a validation refusal.
	if fn.IsHost() {
		return nil, nil, nil, nil, fmt.Errorf("substrate/engine: host function %s reached the runner — the engine is its body, and every caller branches before this",
			fn.Identity())
	}
	spec := ds.outsideSpec(ctx, ds.runnerSpec(fn), fn.Package)
	if spec.Refusal != nil {
		return nil, nil, nil, nil, spec.Refusal
	}
	origin := callOriginOf(ctx)
	if slices.Contains(origin.stack, fn.Identity()) {
		return nil, nil, nil, nil, fmt.Errorf("call: %s is already on the call stack: recursion is refused", fn.Identity())
	}
	inv := &invocation{
		ds: ds, stack: append(slices.Clone(origin.stack), fn.Identity()),
		causedBy: origin.causedBy, threads: origin.threads, scrub: newScrubber(),
		emitCeiling: origin.emitCeiling, ceilinged: origin.ceilinged,
		stopHub:            origin.stopHub,
		accountsRestricted: origin.accountsRestricted,
		allowedAccounts:    origin.allowedAccounts,
	}
	// The runner's `config` field, resolved per invocation (invocationconfig.go):
	// a bundle function receives its bundle's `inject: functions` inputs,
	// each resolved to one record — secrets resolved, keyed by input name —
	// and its account records, live tokens injected. The
	// injected values arm the invocation SCRUBBER: nothing that leaves the
	// runner boundary (logs, error text — and so run rows and parked
	// failures — outputs, and so tool transcripts and API responses) may
	// carry them verbatim.
	// An operator-paid call (operatorfunction.go) settles once: at its price
	// when the body may have started, at nothing when it never did.
	var charge *operatorCharge
	ran := false
	defer func() { charge.settle(ctx, ds, ran) }()
	if in.Config == nil {
		cfg, secrets, ch, err := ds.resolveFunctionConfig(ctx, fn)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("run: config: %w", unstartedAtAllowance(err))
		}
		in.Config, charge = cfg, ch
		inv.scrub.add(secrets...)
	}
	if hook := ds.svc.testInvokeHook; hook != nil {
		hook(fn.Identity())
	}
	backend, err := newCallBackend(inv, fn, in.IdempotencyKey, in.CausalDepth)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	backend.bindWorkerRequest(charge, in.Args)
	// Counted while the body runs, so the background digest of a changelog
	// yields to it (segmentdigest.go); deferred, so a panic a recoverer
	// upstream contains does not leave the count raised and every digest
	// paused for the life of the process.
	started := time.Now()
	res, err := func() (*runner.Result, error) {
		ds.svc.invocationStarted()
		defer ds.svc.invocationEnded()
		// Started until the runner says otherwise: a panic in between settles
		// at the price, never at nothing.
		ran = true
		res, err := ds.functionRunner().Invoke(ctx, spec, in, backend)
		ran = !errors.Is(err, runner.ErrNotStarted)
		return res, err
	}()
	// Counted with the outcome the caller gets, so a body whose effects are
	// refused below counts as the failure it is.
	if ran {
		elapsed := time.Since(started)
		defer func() { ds.countInvocation(fn, in.Mode, elapsed, err) }()
	}
	if err != nil {
		err = inv.scrub.err(fmt.Errorf("run: %w", err))
		backend.failed(err)
		return nil, nil, nil, nil, err
	}
	// The returned effects are ADDRESSED data the outbound scrubber cannot
	// redact in place: an injected secret copied into a property value, id or
	// relation would persist verbatim. Reject the whole invocation
	// before decode — nothing applies — rather than write the redaction marker
	// as user data. The scrubber holds every value injected anywhere under this
	// root (config + each sub-call's), so a sub-call's secret is caught too.
	if inv.scrub.found(res.Effects) {
		return nil, nil, nil, nil, withRefusals(fmt.Errorf("run: %w", errSecretInEffects), res.Refused)
	}
	// The paged-checkpoint continuation is the OTHER value that leaves the
	// runner boundary un-scrubbed: the host stores `more.cursor` verbatim in
	// paged_cursors. It is opaque — redacting it would corrupt
	// resume — so a secret copied into it rejects the whole invocation, exactly
	// like a secret-bearing effect, before any page or cursor commits. The
	// scrubber holds every value injected anywhere under this root.
	if res.More != nil && inv.scrub.found(res.More) {
		return nil, nil, nil, nil, withRefusals(fmt.Errorf("run: %w", errSecretInContinuation), res.Refused)
	}
	own, err := ds.decodeEffects(fn, res.Effects)
	if err != nil {
		return nil, nil, nil, nil, withRefusals(inv.scrub.err(fmt.Errorf("run: %w", err)), res.Refused)
	}
	return append(inv.effects, own...), inv.scrub.value(res.Output), res.More, res.Refused, nil
}

// withRefusals is err carrying the lists a run that answered had refused
// (runner.Result.Refused): what fails after the reply is decided as a failed
// run carrying them is (refusedContinuation).
func withRefusals(err error, refused []runner.RefusedCursor) error {
	var carried *runner.RefusedCursorError
	if err == nil || len(refused) == 0 || errors.As(err, &carried) {
		return err
	}
	return &runner.RefusedCursorError{Refused: refused, Err: err}
}

// invocation is the per-delivery state one root invocation and its nested
// Calls share: the identity stack (recursion refusal), the accumulated
// sub-call effects and the call ordinal.
type invocation struct {
	ds *dataset
	// stack holds the callables from the root down, inclusive: function
	// identities, and agents under agentStackKey. A Call to anything already
	// on it is refused — direct and mutual recursion both, so a cycle can
	// never exhaust the python host slots. It starts from the callOrigin, so
	// a chain that passes through an agent keeps it.
	stack []string
	// causedBy is the change the root invocation answers, 0 off a record
	// delivery: an agent a body runs stamps it on every row it writes, so
	// the causal-depth walk still sees the chain.
	causedBy int64
	// threads records the first agent thread a body under this root opened,
	// nil when nobody asked: the caller that set it on the callOrigin reads
	// it after a failure (agentThreads).
	threads *agentThreads
	// emitCeiling is the calling agent loop's effective emit when this root
	// runs as that agent's function tool; ceilinged tells an empty ceiling
	// from none. An agent a body under this root runs starts under it, so
	// a function tool never widens its caller's writes (record 0121).
	emitCeiling []string
	ceilinged   bool
	// stopHub is the detached chat turn whose function tool this root runs
	// as, nil otherwise: an agent a body under it runs is stopped with it.
	stopHub *turnHub
	// accountsRestricted and allowedAccounts enforce the calling thread's
	// first-party provider account allowlist across host calls and agents.
	accountsRestricted bool
	allowedAccounts    map[string]bool
	// effects accumulates the sub-calls' decoded effects, in call order.
	// They apply in the CALLER's delivery transaction, before the caller's
	// own — each decoded against ITS function's capability envelope. A
	// FAILED sub-call contributes nothing: Call checkpoints the length and
	// truncates back on any target error, so a caller that catches a
	// callee's failure never smuggles the callee's descendants' effects
	// into its own success.
	effects []effect
	// calls counts the host Calls issued under this root invocation, in
	// order. The ordinal rides each child idempotency key, so two calls to
	// the SAME callee in one body are two distinct operations to any
	// external deduper.
	calls int
	// scrub accumulates every secret injected ANYWHERE under this root
	// invocation (the root's config and each sub-call's), and every outbound
	// surface passes through it. Exact-value scrubbing is containment only —
	// transformed or body-side network exfiltration needs opaque credential
	// handles instead of raw values (a recorded follow-up).
	scrub *scrubber
}

// callBackend serves one function invocation's host calls: the capability-
// scoped reads from the dataset's ordinary read surface — the same
// projection the wire shows, secrets redacted, canonical ids resolved,
// never a wider view — and Call, the function-to-function invocation.
type callBackend struct {
	operatorRequest func(context.Context) (any, error)
	inv             *invocation
	fn              *vocabulary.Function
	key             string
	causalDepth     int
	// id names this one invocation in the server log: a delivery's key is
	// shared by every page of a paged chain and every retry, and the lines
	// of two of them must not read as one.
	id string
}

// newCallBackend is the backend for one invocation of fn, under a fresh
// invocation id.
func newCallBackend(inv *invocation, fn *vocabulary.Function, key string, causalDepth int) (*callBackend, error) {
	id, err := newID()
	if err != nil {
		return nil, err
	}
	return &callBackend{inv: inv, fn: fn, key: key, causalDepth: causalDepth, id: id}, nil
}

// Log writes one line of the body's log to the server log as the runner reads
// it, with the function and the invocation it came from, and scrubbed of
// every value the invocation injected. A body the runner kills at its timeout
// has already said, here, where it was.
func (b *callBackend) Log(line string) {
	b.inv.ds.svc.log.Info("substrate: function log", "function", b.fn.Identity(),
		"invocation", b.id, "delivery", b.key, "line", b.inv.scrub.text(line))
}

// failed records that the invocation ended in err, under the same invocation
// id as its log lines, so the last of them is followed by why it stopped.
func (b *callBackend) failed(err error) {
	b.inv.ds.svc.log.Warn("substrate: function invocation failed", "function", b.fn.Identity(),
		"invocation", b.id, "delivery", b.key, "error", err)
}

// Units is the repository's unit graph, read at its current revision in one
// snapshot.
func (b *callBackend) Units(ctx context.Context) (*vocabulary.UnitGraph, error) {
	ds := b.inv.ds
	tx, err := ds.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	at, err := ds.unitGraph(ctx, tx)
	if err != nil {
		return nil, err
	}
	return at.graph, nil
}

func (b *callBackend) Get(ctx context.Context, typ, id string) (*substrate.Record, error) {
	if err := b.hostReadsHeld(ctx, typ); err != nil {
		return nil, err
	}
	e, err := b.inv.ds.Get(ctx, typ, id)
	if errors.Is(err, substrate.ErrNotFound) {
		// Absence is a normal answer: existence probes ask exactly this.
		return nil, nil
	}
	return e, err
}

func (b *callBackend) List(ctx context.Context, q substrate.Query) (*substrate.Page, error) {
	if err := b.hostReadsHeld(ctx, q.Filter.Kinds...); err != nil {
		return nil, err
	}
	page, err := b.inv.ds.readList(ctx, q)
	if err != nil {
		return nil, err
	}
	held, err := b.inv.ds.runReads(ctx)
	if err != nil {
		return nil, err
	}
	for path, e := range page.Included {
		if held != nil && !held(e.Kind) {
			delete(page.Included, path)
		}
	}
	return page, nil
}

// hostReadsHeld refuses a read of kinds the persons and the apps this invocation
// works for do not read (run.go), as the runner refuses one outside the
// function's own allowlist.
func (b *callBackend) hostReadsHeld(ctx context.Context, kinds ...string) error {
	resolved := make([]string, len(kinds))
	for i, k := range kinds {
		resolved[i] = b.ResolveKind(k)
	}
	if err := b.inv.ds.heldReads(ctx, resolved...); err != nil {
		return fmt.Errorf("%w: %w", runner.ErrReadForbidden, err)
	}
	return nil
}

// readList is a function body's or an agent's list read. A filter bounding
// `at` on both ends is the window read the records route answers, computed
// occurrences and all (internal/window, decision 0111), so no body carries
// its own recurrence expander; any other filter is the plain list.
func (ds *dataset) readList(ctx context.Context, q substrate.Query) (*substrate.Page, error) {
	// The callers here hold a read to an allowlist of kinds by filter.kinds,
	// and this arm names a kind beside them (referencedby.go).
	if q.Filter.ReferencedBy != nil {
		return nil, errReferencedByList()
	}
	from, to, bounded, err := window.Bounds(q.Filter)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	if !bounded {
		return ds.List(ctx, q)
	}
	return window.Read(ctx, ds, q, from, to)
}

// Aggregate is a function body's aggregate read, the records route's. The
// runner held the kinds and the records the request names to the reads
// allowlist; a read that ranks its sources by their records' priorities
// reads those records too, and a priority read reads the source links, so
// their kinds are held here, where the declarations are, and a kind outside
// the allowlist trips.
func (b *callBackend) Aggregate(ctx context.Context, q substrate.AggregateQuery) (*substrate.AggregateResult, error) {
	if len(q.Filter.Kinds) == 0 {
		return nil, fmt.Errorf("%w: aggregate names no kinds", runner.ErrReadForbidden)
	}
	for _, k := range q.Filter.Kinds {
		if !b.grants(k) {
			return nil, fmt.Errorf("%w: aggregate reads %s", runner.ErrReadForbidden, k)
		}
	}
	var bucketKinds, recordSourceKinds []string
	if a := q.Aggregate; a != nil && a.Bucket != nil && a.Bucket.Records != nil {
		bucketKinds = a.Bucket.Records.Filter.Kinds
		if len(bucketKinds) == 0 {
			return nil, fmt.Errorf("%w: aggregate's records bucket names no kinds", runner.ErrReadForbidden)
		}
		for _, k := range bucketKinds {
			if !b.grants(k) {
				return nil, fmt.Errorf("%w: aggregate's records bucket reads %s", runner.ErrReadForbidden, k)
			}
		}
		ks, err := b.checkRecordSources(bucketKinds, a.Bucket.Records.Sources, "aggregate.bucket.records.sources")
		if err != nil {
			return nil, err
		}
		recordSourceKinds = append(recordSourceKinds, ks...)
	}
	if a := q.Aggregate; a != nil && a.Property != nil {
		ks, err := b.checkRecordSources(q.Filter.Kinds, a.Property.Sources, "aggregate.property.sources")
		if err != nil {
			return nil, err
		}
		recordSourceKinds = append(recordSourceKinds, ks...)
	}
	named, err := q.RecordsNamed()
	if err != nil {
		return nil, err
	}
	var namedKinds []string
	for _, n := range named {
		if kind, _, ok := vocabulary.SplitRecordPath(n.Path); ok {
			namedKinds = append(namedKinds, kind)
		}
	}
	ranking := b.inv.ds.rankingSourceKinds(q)
	links := b.inv.ds.sourceLinkKinds(q)
	kinds := slices.Concat(q.Filter.Kinds, bucketKinds, namedKinds, recordSourceKinds, ranking, links)
	if err := b.hostReadsHeld(ctx, slices.DeleteFunc(kinds, func(k string) bool { return k == "" })...); err != nil {
		return nil, err
	}
	for _, pin := range ranking {
		if pin == "" {
			return nil, fmt.Errorf("%w: aggregate ranks its sources by their records' priorities, and the selected kinds' source reference pins no kind; name aggregate.sources.order",
				runner.ErrReadForbidden)
		}
		if !b.grants(pin) {
			return nil, fmt.Errorf("%w: aggregate ranks its sources by the priorities of %s records; name aggregate.sources.order, or grant %s",
				runner.ErrReadForbidden, pin, pin)
		}
	}
	for _, kind := range links {
		if !b.grants(kind) {
			return nil, fmt.Errorf("%w: under the priority policy aggregate reads the %s records that say which sources are one device; grant %s, or read under the separate policy",
				runner.ErrReadForbidden, kind, kind)
		}
	}
	return b.inv.ds.Aggregate(ctx, q)
}

// checkRecordSources holds a records source policy's order to reference targets
// of kinds in the function's reads allowlist.
func (b *callBackend) checkRecordSources(kinds []string, src *substrate.AggregateRecordSources, path string) ([]string, error) {
	if src == nil || len(src.Order) == 0 || src.Property == "" {
		return nil, nil
	}
	var out []string
	for _, k := range kinds {
		ty, err := b.inv.ds.resolveType(k)
		if err != nil || ty == nil {
			continue
		}
		prop, ok := ty.Prop(src.Property)
		if !ok || prop.Datatype != vocabulary.DatatypeReference {
			continue
		}
		pin := prop.To
		if pin == vocabulary.ToAny {
			pin = ""
		}
		for _, o := range src.Order {
			target := pin
			if rk, _, ok := vocabulary.SplitRecordPath(o); ok {
				target = rk
			}
			if target == "" {
				return nil, fmt.Errorf("%w: %s ranks %s by an unpinned reference without a record path; grant or specify the kind",
					runner.ErrReadForbidden, path, src.Property)
			}
			if !b.grants(target) {
				return nil, fmt.Errorf("%w: %s ranks %s by %s records; grant %s",
					runner.ErrReadForbidden, path, src.Property, target, target)
			}
			out = append(out, target)
		}
	}
	return out, nil
}

// grants reports whether the function's reads allowlist covers a kind.
func (b *callBackend) grants(kind string) bool {
	if b.fn.Caps.Reads == nil {
		return false
	}
	ident := b.ResolveKind(kind)
	for _, g := range b.fn.Caps.Reads.Kinds {
		if vocabulary.GrantMatches(g, ident) {
			return true
		}
	}
	return false
}

func (b *callBackend) Search(ctx context.Context, in substrate.SearchInput) (substrate.SearchResult, error) {
	if err := b.hostReadsHeld(ctx, in.Kinds...); err != nil {
		return substrate.SearchResult{}, err
	}
	res, err := b.inv.ds.Search(ctx, in)
	if err != nil {
		return res, err
	}
	// A search naming no kinds ranks across them: a hit of a kind this
	// invocation's persons and apps do not read is dropped.
	held, err := b.inv.ds.runReads(ctx)
	if err != nil || held == nil {
		return res, err
	}
	res.Hits = slices.DeleteFunc(res.Hits, func(h substrate.Hit) bool { return h.Record == nil || !held(h.Record.Kind) })
	return res, nil
}

// ResolveKind answers the runner's reads gate in the repository's own
// vocabulary: bare `task` and `samples.substrate.reamde.dev/tasks/task` are one kind, and the
// allowlist is written in identities. A name the registry does not know comes
// back unchanged and is refused there.
func (b *callBackend) ResolveKind(name string) string {
	ty, err := b.inv.ds.resolveType(name)
	if err != nil || ty == nil {
		return name
	}
	return ty.Identity
}

// ResolveCallable is a function or agent identity as the registry keys it:
// the repository's full name folded into `~`. Whether anything is declared
// there is the call's to find out.
func (b *callBackend) ResolveCallable(name string) string {
	return b.inv.ds.registry().Localize(name)
}

// Call runs another function to completion inside this invocation, or an
// agent the caller names under `permissions.agents` (callAgent). The runner
// already gated the union of the two allowlists and charged its call budget; the engine's half gates depth, recursion and the
// callee's declared input/output shapes. The callee's effects accumulate on
// the shared invocation — they apply in the ROOT delivery's transaction —
// and its output returns to the calling body. The lists the callee's body
// refused, caught, come back beside its output, so they join the calling
// run's (runner.Result.Refused); a callee that failed carries its own on its
// error.
func (b *callBackend) Call(ctx context.Context, ident string, args any) (any, []runner.RefusedCursor, error) {
	var refused []runner.RefusedCursor
	out, err := b.call(ctx, ident, args, &refused)
	return out, refused, err
}

func (b *callBackend) call(ctx context.Context, ident string, args any, refused *[]runner.RefusedCursor) (any, error) {
	ds := b.inv.ds
	// Which list names the target is read in the identity the lists are
	// written in (decision record 0259).
	ident = b.ResolveCallable(ident)
	if slices.Contains(b.fn.Caps.Agents, ident) {
		return b.callAgent(ctx, ident, args)
	}
	target, err := ds.registry().ResolveFunction(ident)
	if err != nil {
		return nil, fmt.Errorf("call: %w", err)
	}
	// A HOST FUNCTION IS NOT SUB-CALLABLE: the engine runs one under a CALLER's
	// grants and a body has none to lend. The `call:` allowlist cannot name one
	// (resolveFunction refuses that at load), so this is the door held shut for a
	// body that reached the identity another way — and it answers the BODY, which
	// the load-time refusal cannot.
	if target.IsHost() {
		return nil, fmt.Errorf("call: %s is a built-in — the engine runs it under a caller's grants, and a function body has none to lend", target.Identity())
	}
	// A call that waits for the owner's approval waits when an agent's call
	// reaches it through another body too: inside an agent's tool call the
	// body is the agent's hand, and a host call is no way around the card.
	if target.RequiresApproval() && b.inv.ceilinged {
		return nil, fmt.Errorf("call: %s waits for the owner's approval when an agent reaches it — an agent calls it as its own tool, where the owner is asked", target.Identity())
	}
	// Nested admission re-checks the callee's bundle lifecycle under the
	// root's already-held fence: a live bundle cannot invoke a
	// disabled bundle's function, and — because the fence is held for the
	// whole tree — cannot commit that callee's effects after its lifecycle
	// verb returns. No re-acquire (the lease is inherited via ctx).
	if _, _, err := ds.admitCallable(ctx, target.Package, target.Identity()); err != nil {
		return nil, fmt.Errorf("call: %w", err)
	}
	for _, on := range b.inv.stack {
		if on == target.Identity() {
			return nil, fmt.Errorf("call: %s is already on the call stack — recursion is refused", target.Identity())
		}
	}
	// Sub-calls ride the causal-depth cap: a delivery at depth D nests at
	// most cap−D calls, so a runaway chain stops with the same distinct
	// error whether it loops through the changelog or through Call.
	depth := b.causalDepth + 1
	if depth >= causalDepthCap {
		return nil, fmt.Errorf("%w: call to %s at depth %d (cap %d)", errCausalDepth, target.Identity(), depth, causalDepthCap)
	}
	if target.Input != nil {
		if err := vocabulary.CheckValue(target.Input, args); err != nil {
			return nil, fmt.Errorf("call %s: input: %w", target.Identity(), err)
		}
	}
	b.inv.stack = append(b.inv.stack, target.Identity())
	defer func() { b.inv.stack = b.inv.stack[:len(b.inv.stack)-1] }()
	// The child key extends the caller's — the stack path — plus the shared
	// invocation's call ordinal: two calls to the same callee are two
	// distinct operations, and the path+ordinal pair survives across
	// runtimes because the key is composed here, never inside a body.
	b.inv.calls++
	key := fmt.Sprintf("%s/call/%d/%s", b.key, b.inv.calls, target.Identity())
	// Checkpoint the shared effect list BEFORE the callee runs: its own
	// effects and its descendants' apply only if the whole call settles
	// clean. On any failure below — target error, effect decode error,
	// output validation error — the list truncates back, so a caller that
	// CATCHES the failure cannot commit a half-finished callee's effects.
	mark := len(b.inv.effects)
	// The callee resolves ITS OWN config — a caller's bundle never leaks
	// into another bundle's function. Its secrets join the SHARED invocation
	// scrubber: whatever bubbles back up through the root's boundary is
	// held to the whole tree's injected values.
	spec := ds.outsideSpec(ctx, ds.runnerSpec(target), target.Package)
	if spec.Refusal != nil {
		return nil, fmt.Errorf("call %s: %w", target.Identity(), spec.Refusal)
	}
	cfg, secrets, charge, err := ds.resolveFunctionConfig(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("call %s: config: %w", target.Identity(), err)
	}
	ran := false
	defer func() { charge.settle(ctx, ds, ran) }()
	b.inv.scrub.add(secrets...)
	callee, err := newCallBackend(b.inv, target, key, depth)
	if err != nil {
		b.inv.effects = b.inv.effects[:mark]
		return nil, err
	}
	callee.bindWorkerRequest(charge, args)
	ran = true
	res, err := ds.functionRunner().Invoke(ctx, spec, runner.Input{
		Mode:           runner.ModeCall,
		Args:           args,
		Config:         cfg,
		CausalDepth:    depth,
		CallDepth:      len(b.inv.stack) - 1,
		IdempotencyKey: key,
	}, callee)
	ran = !errors.Is(err, runner.ErrNotStarted)
	if err != nil {
		b.inv.effects = b.inv.effects[:mark]
		err = b.inv.scrub.err(fmt.Errorf("call %s: %w", target.Identity(), err))
		callee.failed(err)
		return nil, err
	}
	*refused = res.Refused
	// The callee's effects face the same addressed-data gate as the root's
	//: a secret copied into an id, relation or property value is
	// rejected before decode. Truncate the callee's accumulated effects back
	// first, so a caller that catches this cannot commit them.
	if b.inv.scrub.found(res.Effects) {
		b.inv.effects = b.inv.effects[:mark]
		return nil, fmt.Errorf("call %s: %w", target.Identity(), errSecretInEffects)
	}
	effects, err := ds.decodeEffects(target, res.Effects)
	if err != nil {
		b.inv.effects = b.inv.effects[:mark]
		return nil, b.inv.scrub.err(fmt.Errorf("call %s: %w", target.Identity(), err))
	}
	// A declared Output validates even a nil answer: omitting `output` or
	// returning JSON null is a shape violation unless the schema is `any`.
	if target.Output != nil {
		if err := vocabulary.CheckValue(target.Output, res.Output); err != nil {
			b.inv.effects = b.inv.effects[:mark]
			return nil, b.inv.scrub.err(fmt.Errorf("call %s: output: %w", target.Identity(), err))
		}
	}
	b.inv.effects = append(b.inv.effects, effects...)
	// The callee's output returns RAW to the calling BODY (both sit inside
	// the runner boundary); the root's boundary scrub covers whatever the
	// caller re-emits.
	return res.Output, nil
}

// callAgent runs an agent the body names under `permissions.agents` to
// settlement and hands the body its reply (record 0121). The gates are a
// function Call's: the runner already checked the allowlist and charged the
// call budget, and here the callee's bundle lifecycle, the call stack and
// the causal-depth cap hold. What differs is where the writes land: the loop
// commits its thread, its messages and its tools' effects as it runs, under
// the AGENT's actor and emit, so they do not wait for the caller's delivery
// transaction and a caller that fails afterwards does not roll them back.
func (b *callBackend) callAgent(ctx context.Context, ident string, args any) (any, error) {
	ds := b.inv.ds
	ag, err := ds.registry().ResolveAgent(ident)
	if err != nil {
		return nil, fmt.Errorf("call: %w", err)
	}
	if _, _, err := ds.admitCallable(ctx, ag.Package, ag.Identity()); err != nil {
		return nil, fmt.Errorf("call: %w", err)
	}
	if slices.Contains(b.inv.stack, agentStackKey(ag.Identity())) {
		return nil, fmt.Errorf("call: agent %s is already on the call stack: recursion is refused", ag.Identity())
	}
	depth := b.causalDepth + 1
	if depth >= causalDepthCap {
		return nil, fmt.Errorf("%w: call to %s at depth %d (cap %d)", errCausalDepth, ag.Identity(), depth, causalDepthCap)
	}
	// The input becomes the thread's first message, which commits to the
	// changelog and goes to the LLM provider: a surface the scrubber cannot
	// redact in place without changing what the agent is asked, so a secret
	// in it refuses the call, as a secret in a returned effect does.
	if b.inv.scrub.found(args) {
		return nil, fmt.Errorf("call %s: %w", ag.Identity(), errSecretInAgentInput)
	}
	user, err := agentUserContent(args)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", ag.Identity(), err)
	}
	b.inv.calls++
	key := fmt.Sprintf("%s/call/%d/%s", b.key, b.inv.calls, ag.Identity())
	// The body's runner waits for this call, and its timeout cancels ctx.
	// The loop's writes must still land when that deadline passes, so the
	// loop runs uncancelled and takes the deadline as its own instead: it
	// settles its thread rather than leaving it running under its lease.
	notAfter, _ := ctx.Deadline()
	rctx := context.WithoutCancel(ctx)
	if hub := b.inv.stopHub; hub != nil {
		// Under a detached chat turn the stop still reaches the run: its
		// writes are bounded and outlive it (agentloop.go writeContext).
		var cancel context.CancelFunc
		rctx, cancel = context.WithCancel(rctx)
		defer cancel()
		defer context.AfterFunc(hub.runContext(), cancel)()
	}
	res, err := ds.runAgent(rctx, ag, agentInvocation{
		stopHub: b.inv.stopHub,
		mode:    "call", user: user, notAfter: notAfter,
		// The first message is the calling function's, so the thread says
		// who asked.
		userActor: substrate.Actor(b.fn.Actor()),
		causedBy:  b.inv.causedBy, causalDepth: depth,
		// The first thread binds the caller's retry state to it: a keyed
		// call's reservation, a delivery's retries (agentThreads).
		onThread: b.inv.threads.bind,
		// The agent's function tools and sub-agents keep this chain's stack,
		// so a tool that names a function already running is refused.
		callStack: slices.Clone(b.inv.stack),
		delivery:  key,
		// An agent loop's function tool passes that loop's effective emit
		// down, so the agent this body runs writes no kind its calling
		// agent could not. A delivery or call-API root carries none.
		emitCeiling: slices.Clone(b.inv.emitCeiling), ceilinged: b.inv.ceilinged,
		accounts:           sortedKeys(b.inv.allowedAccounts),
		accountsRestricted: b.inv.accountsRestricted,
	})
	if err != nil {
		return nil, b.inv.scrub.err(fmt.Errorf("call %s: %w", ag.Identity(), err))
	}
	return map[string]any{"reply": res.Reply, "thread": res.Thread, "status": res.Status}, nil
}

// agentStackKey is an agent's entry on a call stack: the agent kind's record
// path, so an agent never matches a function that shares its identity.
func agentStackKey(identity string) string {
	return vocabulary.CoreKind(vocabulary.DocAgent) + "/" + identity
}

// callOrigin is what a function invocation inherits from the chain that
// started it: the change it answers, the callables already running, where
// to record an agent thread the body opens, and the calling agent's emit
// ceiling when an agent loop runs the function as a tool.
type callOrigin struct {
	causedBy           int64
	stack              []string
	threads            *agentThreads
	emitCeiling        []string
	ceilinged          bool
	stopHub            *turnHub
	accountsRestricted bool
	allowedAccounts    map[string]bool
}

// agentThreads records the first agent thread a function body opened
// (record 0121). An agent commits its thread, messages and tool effects as
// it runs, so once a thread exists a retry of the body would repeat those
// writes. A keyed function call binds its Idempotency-Key reservation to the
// thread, so a repeat is 409 naming the thread, as it is for an agent call.
// A trigger delivery claims itself in the thread's transaction
// (settlement.claim), as an agent trigger does before its loop: the cursor
// or fire state moves there, a second dispatch of the same delivery finds
// the claim and runs no agent, a crash leaves the claim in flight for a
// hand, and the body's final transaction completes the claim rather than
// acknowledging. A failure after the thread parks at once
// (errAgentThreadOpened). A nil *agentThreads records nothing.
type agentThreads struct {
	call *idempotentCall
	// settle is the delivery the body answers, nil off a trigger delivery.
	settle *settlement
	// claimErr is the claim's refusal: another dispatch holds the delivery,
	// or its cursor already moved. The delivery is declined with it.
	claimErr error
	first    string
}

// bind runs inside the transaction that creates an agent's thread. Only the
// first thread binds; a later one under the same body finds it set.
func (a *agentThreads) bind(t *txn, threadID string) error {
	if a == nil || a.first != "" {
		return nil
	}
	if err := a.call.attachThread(t, threadID); err != nil {
		return err
	}
	var claim int64
	if s := a.settle; s != nil {
		if s.retire == 0 && s.claimed == 0 {
			// A hold whose claim transaction rolled back names no claim.
			s.release()
		}
		id, err := s.claim(t)
		if err != nil {
			a.claimErr = err
			return err
		}
		claim = id
	}
	t.afterCommit = append(t.afterCommit, func() {
		a.first = threadID
		if s := a.settle; s != nil {
			if s.retire == 0 {
				s.claimed = claim
			}
			// A pending webhook request's row now reads as in flight
			// (claimAgentDelivery).
			s.pending = nil
		}
	})
	return nil
}

// opened is the first thread's id, empty when no agent ran.
func (a *agentThreads) opened() string {
	if a == nil {
		return ""
	}
	return a.first
}

// errAgentThreadOpened marks a delivery attempt that failed after its body
// opened an agent thread: the retry loop parks it at once, because a retry
// would run the agent and its committed writes again.
var errAgentThreadOpened = errors.New("the body ran an agent before it failed, so the delivery parks instead of retrying")

// agentRetryGate turns a failed delivery attempt whose body opened an agent
// thread into a parking error that names the thread, and one whose agent
// lost the delivery's claim into that claim's refusal, which declines it.
func agentRetryGate(threads *agentThreads, err error) error {
	if err == nil || errors.Is(err, errAgentThreadOpened) {
		return err
	}
	if threads != nil && threads.claimErr != nil && threads.opened() == "" {
		return threads.claimErr
	}
	if threads.opened() == "" {
		return err
	}
	return fmt.Errorf("%w (thread %s): %w", errAgentThreadOpened, threads.opened(), err)
}

// parkContext is the context a delivery parks on: once an agent thread
// opened, the park must land even when the dispatcher is stopping, or the
// next boot redelivers the change and the agent runs again.
func parkContext(ctx context.Context, threads *agentThreads) context.Context {
	if threads.opened() != "" {
		return context.WithoutCancel(ctx)
	}
	return ctx
}

type callOriginKey struct{}

// withCallOrigin hands runCallable the chain a body runs under: a record
// delivery's change, or an agent loop's stack and cause for its function
// tools.
func withCallOrigin(ctx context.Context, o callOrigin) context.Context {
	return context.WithValue(ctx, callOriginKey{}, o)
}

func callOriginOf(ctx context.Context) callOrigin {
	o, _ := ctx.Value(callOriginKey{}).(callOrigin)
	return o
}

func withCallOriginAccounts(o callOrigin, restricted bool, accounts []string) callOrigin {
	o.accountsRestricted = restricted
	if restricted {
		o.allowedAccounts = make(map[string]bool, len(accounts))
		for _, a := range accounts {
			o.allowedAccounts[a] = true
		}
	}
	return o
}

func allowedAccountsFrom(ctx context.Context) (map[string]bool, bool) {
	o := callOriginOf(ctx)
	return o.allowedAccounts, o.accountsRestricted
}

// CallFunction is the callable invocation API (`mode: call`): arbitrary
// input, validated against the manifest's `arguments:` schema when one is
// declared; no cursor motion; effects — the body's and its sub-calls' —
// applied in one transaction under the FUNCTION's actor. It returns the
// output (checked against `returns:` when declared) and how many effects
// applied. A function that declares `permissions.network`, or reaches one
// through `permissions.call`, also writes a call run naming caller, the door
// the request came through (callrun.go).
func (ds *dataset) CallFunction(ctx context.Context, caller substrate.Actor, name string, args any) (any, int, error) {
	// The request's Idempotency-Key first, before the function is resolved,
	// admitted or its input checked (idempotency.go): a stored outcome
	// answers a repeat even after the function was disabled, uninstalled or
	// its input narrowed, because the first attempt ran. A refused attempt
	// releases the reservation below, so it burns no key.
	call, stored, err := ds.beginIdempotent(ctx, idemFunctionCall, functionCallInput{Name: name, Args: args})
	if err != nil {
		return nil, 0, err
	}
	if stored != nil {
		var replayed substrate.FunctionCalled
		if err := json.Unmarshal(stored, &replayed); err != nil {
			return nil, 0, fmt.Errorf("decode the stored outcome: %w", err)
		}
		return replayed.Output, replayed.Effects, nil
	}
	// The key is consumed: the body, its host calls and its effects run
	// without one.
	ctx = substrate.WithoutIdempotencyKey(ctx)
	// An agent the body runs binds the reservation to its thread.
	ctx = withCallOrigin(ctx, callOrigin{threads: &agentThreads{call: call}})
	output, effects, err := ds.callFunctionOnce(ctx, caller, name, args, call)
	if err != nil {
		// The body's own effects did not commit. The reservation goes so the
		// retry runs again, unless an agent the body ran opened a thread:
		// its writes may have committed, and release leaves a thread-bound
		// row in place (attachThread).
		call.release(ctx)
		return nil, 0, err
	}
	return output, effects, nil
}

// functionCallInput is what a function call's idempotency fingerprint covers:
// the callable addressed and the arguments as decoded.
type functionCallInput struct {
	Name string `json:"name"`
	Args any    `json:"args"`
}

// callableRefusal is the error a call door wraps an unresolved callable in: a
// bare word is a malformed reference and a validation refusal (decision
// record 0101), a full identity nothing declares is not found.
func callableRefusal(name string) error {
	if !vocabulary.Qualified(name) {
		return substrate.ErrValidation
	}
	return substrate.ErrNotFound
}

// callFunctionOnce is CallFunction's one attempt: admission, the body, the
// output check and the effects, with the idempotency reservation settled in
// the transaction that applies the effects (or in one of its own when there
// are none), so the stored outcome commits with the effect and never without
// it.
func (ds *dataset) callFunctionOnce(ctx context.Context, caller substrate.Actor, name string, args any, call *idempotentCall) (any, int, error) {
	fn, err := ds.registry().ResolveFunction(name)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", callableRefusal(name), err)
	}
	// Admission under the bundle lifecycle fence, held until the effects
	// commit: a concurrent disable/uninstall/purge waits this invocation out
	// instead of racing effects in behind it (bundles.go). The leased context
	// flows into runCallable so nested host Calls inherit it.
	ctx, release, err := ds.admitCallable(ctx, fn.Package, fn.Identity())
	if err != nil {
		return nil, 0, err
	}
	defer release()
	if fn.Input != nil {
		if err := vocabulary.CheckValue(fn.Input, args); err != nil {
			return nil, 0, fmt.Errorf("%w: input: %w", substrate.ErrValidation, err)
		}
	}
	// The reservation's lease follows the body's own clock from here, plus
	// the provisioning a PEP 723 body may need first: a uv cache evicted
	// since the last run re-resolves for up to runner's uvProvisionTimeout
	// before fn.Timeout starts counting, and a lease that lapsed in that
	// window would let a retry run the body a second time.
	if err := call.extendLease(ctx, nowUTC().Add(fn.Timeout+idempotencyProvisionBudget)); err != nil {
		return nil, 0, err
	}
	if fn.IsHost() {
		output, effects, err := ds.callHostFunction(ctx, fn, args)
		if err != nil {
			return nil, 0, err
		}
		return output, effects, call.settle(ctx, substrate.FunctionCalled{Output: output, Effects: effects})
	}
	// The key the body hands its external effects. Under a client key it
	// derives from (repository, function, client key), so an attempt that
	// completed an external request and died before settling is retried
	// under the SAME downstream key and a provider that honors it performs
	// the effect once. Without one it is unique per call: a manual
	// invocation is not a delivery, so nothing external dedupes two of them.
	downstream := call.downstreamKey(fn.Identity())
	if downstream == "" {
		callID, err := newID()
		if err != nil {
			return nil, 0, err
		}
		downstream = fmt.Sprintf("%s/%s/call/%s", ds.info.ID, fn.Identity(), callID)
	}
	// A networked function's call is audited from here on: the body is about
	// to run, and what it sends out leaves no other trace (callrun.go).
	audit := ds.auditsCall(fn)
	run := newCallRun(ctx, fn, caller)
	failed := func(err error) (any, int, error) {
		if audit {
			ds.putFailedCallRun(ctx, run, err)
		}
		return nil, 0, err
	}
	effects, output, err := ds.runCallable(ctx, fn, runner.Input{
		Mode:           runner.ModeCall,
		Args:           args,
		IdempotencyKey: downstream,
	})
	if err != nil {
		// The body ran and faulted (a raise, a bad effect, a failed sub-call).
		// That is a server-side execution fault, NOT the caller's input failing
		// the declared schema, which is checked above and stays ErrValidation.
		return failed(fmt.Errorf("%w: %w", substrate.ErrFunctionFault, err))
	}
	// A declared Output validates even a nil answer (`any` stays open): the
	// shape contract holds before any effect commits.
	if fn.Output != nil {
		if err := vocabulary.CheckValue(fn.Output, output); err != nil {
			return failed(fmt.Errorf("%w: output: %w", substrate.ErrValidation, err))
		}
	}
	// The policy door holds what it gates as requests.
	effects, err = ds.holdEffects(ctx, fn, effects, downstream)
	if err != nil {
		return failed(err)
	}
	if len(effects) == 0 && !audit {
		return output, 0, call.settle(ctx, substrate.FunctionCalled{Output: output})
	}
	// An audited call with no effects still commits: its run row. The body
	// has run, so the request's cancellation no longer applies, as in settle.
	txCtx := ctx
	if len(effects) == 0 {
		txCtx = context.WithoutCancel(ctx)
	}
	actor := substrate.Actor(fn.Actor())
	var outcome substrate.FunctionCalled
	err = ds.inTx(txCtx, actor, false, func(t *txn) error {
		if err := t.applyEffects(fn.Caps.Emit, effects); err != nil {
			return err
		}
		// Counted after the apply, which is what settles each held effect: a
		// held one is a request, not among the applied effects the reply
		// reports.
		applied := 0
		for _, ef := range effects {
			if !ef.held() {
				applied++
			}
		}
		outcome = substrate.FunctionCalled{Output: output, Effects: applied}
		if audit {
			if err := t.putSystemRun(run.succeeded(output, effects), false); err != nil {
				return err
			}
		}
		return call.settleIn(t, outcome)
	})
	if err != nil {
		return failed(err)
	}
	ds.judgeHeld(effects)
	return output, outcome.Effects, nil
}

// callHostFunction answers a direct call to a host function. One of them is
// callable here and the writes are not, and the line is the GRANT each one is
// scoped by:
//
//   - `query` is a read, and the caller is a token that owns the whole
//     repository. There is nothing narrower to hold it to, so it runs in
//     process against this dataset: the same executor the loop uses, with the
//     agent's kind allowlist and row budget replaced by the token's full reach.
//   - `propose` and `write` are writes bounded by the CALLING AGENT's effective
//     emit. A direct call has no calling agent, so there is no ceiling to apply —
//     and inventing one (the token's full reach) would turn the reviewed write
//     into an unreviewed one. Refused, naming where the tool works.
//
// The output is the tool's own JSON, decoded, so a caller reads a real object
// rather than a string holding one. No effect ever applies: the callable arm
// is a read.
func (ds *dataset) callHostFunction(ctx context.Context, fn *vocabulary.Function, args any) (any, int, error) {
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return nil, 0, fmt.Errorf("%w: %s is a built-in host function and cannot be called directly under a scoped token; use the records or neighborhood endpoints",
			substrate.ErrForbidden, fn.Identity())
	}
	m, _ := args.(map[string]any)
	var out string
	var ok bool
	switch fn.Identity() {
	case vocabulary.HostFunctionQuery:
		// One call, the default row budget: a token needs no kind allowlist,
		// so the scope is every kind, said as such, but a list still answers a
		// page rather than the repository.
		scope, err := ds.heldScope(ctx, queryScope{all: true, rows: vocabulary.DefaultReadRows})
		if err != nil {
			return nil, 0, err
		}
		out, ok, _ = ds.runQueryTool(ctx, scope, m)
	case vocabulary.HostFunctionNeighborhood:
		scope, err := ds.heldScope(ctx, queryScope{all: true, rows: vocabulary.DefaultReadRows})
		if err != nil {
			return nil, 0, err
		}
		out, ok, _ = ds.runNeighborhoodTool(ctx, scope, m)
	case vocabulary.HostFunctionWait:
		return nil, 0, fmt.Errorf("%w: %s waits on the background jobs of the CALLING AGENT's thread, and a direct call has none: declare an agent carrying %s as a tool and call the agent",
			substrate.ErrForbidden, fn.Identity(), fn.Identity())
	default:
		return nil, 0, fmt.Errorf("%w: %s is scoped by the CALLING AGENT's grants — its writes are held to that agent's effective emit, and a direct call has none: declare an agent carrying %s as a tool and call the agent",
			substrate.ErrForbidden, fn.Identity(), fn.Identity())
	}
	var v any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, 0, fmt.Errorf("%w: %s: %w", substrate.ErrValidation, fn.Identity(), err)
	}
	if !ok {
		return nil, 0, fmt.Errorf("%w: %s: %s", substrate.ErrValidation, fn.Identity(), out)
	}
	return v, 0, nil
}

const (
	// maxPrepareBatch caps how many function bodies ONE admission batch warms.
	// The 32 MiB schema request can carry hundreds of small dependency-declaring
	// bodies; without a count cap a single apply could serialize an unbounded
	// number of cold uv resolves under the schema-write lock (finding #13).
	maxPrepareBatch = 64
	// prepareBatchBudget is the AGGREGATE wall-clock a whole preparation phase
	// may take, independent of body count. A single cold uv resolve is bounded
	// by uvProvisionTimeout (120s); this bounds the SUM across the batch, so
	// many stalling PEP 723 bodies cannot hold schema-write serialization for
	// N × 120s. It comfortably exceeds a single provision floor, so a batch with
	// one legitimate cold resolve plus cached bodies still admits.
	prepareBatchBudget = 5 * time.Minute
)

// prepareFunctions compiles and registers the given bodies SYNCHRONOUSLY —
// the admission half of "bodies prepare at registration": schema apply calls
// it for every ADDED or CHANGED body before activation, and the first body
// that cannot compile or load fails the whole batch. The installer hears the
// build or registration error instead of parking the first delivery.
//
// Two batch-wide admission bounds guard the shared schema-write serialization
// (finding #13): a count cap on functions-per-batch, and an aggregate deadline
// over the WHOLE phase. Preparation runs SEQUENTIALLY, so at most one uv
// provision (network + resolve) is ever in flight per batch — the concurrent-
// uv-process cap the smallest fix asks for is satisfied by construction.
func (ds *dataset) prepareFunctions(ctx context.Context, reg *vocabulary.Registry, fns []*vocabulary.Function) error {
	// A host function has nothing to compile or register — the engine is its
	// body — so it drops out BEFORE the count cap: the bound exists to stop
	// serialized uv resolves, and a declaration that starts none is not one.
	bodies := hostFunctionsRemoved(fns)
	if len(bodies) > maxPrepareBatch {
		return fmt.Errorf("%w: an admission batch prepares at most %d function bodies, got %d — split the apply into smaller batches",
			substrate.ErrValidation, maxPrepareBatch, len(bodies))
	}
	ctx, cancel := context.WithTimeout(ctx, prepareBatchBudget)
	defer cancel()
	for _, fn := range bodies {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%w: function preparation exceeded the %s admission budget before %s",
				substrate.ErrValidation, prepareBatchBudget, fn.Identity())
		}
		if err := ds.functionRunner().Warm(ctx, ds.outsideSpec(ctx, ds.runnerSpecIn(fn, reg), fn.Package)); err != nil {
			return fmt.Errorf("%w: function %s: body failed to prepare: %w",
				substrate.ErrValidation, fn.Identity(), err)
		}
	}
	return nil
}

// warmFunctions prepares every registered body at repository open, ahead of its
// first delivery. Registration already prepared these synchronously, so this
// is a cache warm-up — but a persisted body that no longer prepares (a
// toolchain change, a corrupted cache) is a real outage in the making, so a
// failure surfaces as an ERROR naming what will park, not a shrug.
func (ds *dataset) warmFunctions() {
	// An offline operator can open every restored repository before its
	// functions have been reviewed. Never prepare their bodies on that path.
	if ds.svc.readOnly || ds.svc.operator {
		return
	}
	fns := hostFunctionsRemoved(ds.registry().Functions())
	if len(fns) == 0 && !ds.usesFunctionWorker() {
		return
	}
	ds.spawn("warm functions", func(ctx context.Context) {
		if ds.usesFunctionWorker() {
			// A failed probe is one repository's outage. It cannot hold up
			// the server's boot or change where any body executes.
			if err := ds.svc.workers.client.Check(ctx, ds.info.ID); err != nil {
				if ctx.Err() != nil {
					return
				}
				ds.svc.log.Error("substrate: function worker failed its readiness check", "repository", ds.info.ID, "error", err)
			} else {
				ds.svc.log.Info("substrate: function worker ready", "repository", ds.info.ID)
			}
		}
		for _, fn := range fns {
			if err := ds.functionRunner().Warm(ctx, ds.outsideSpec(ctx, ds.runnerSpec(fn), fn.Package)); err != nil {
				// A canceled context is the shutdown taking the warm down, not
				// a body that no longer prepares: the next open runs it again.
				if ctx.Err() != nil {
					return
				}
				ds.svc.log.Error("substrate: function body failed to prepare at repository open — its deliveries will park until the body or toolchain is fixed",
					"repository", ds.info.ID, "function", fn.Identity(), "error", err)
			}
		}
	})
}

// reconcileRunner retires runner state no live registration references — the
// registry-publish hook: the process holding a removed or superseded body's
// registration stops, and its module namespace, descriptors and scratch go with
// it. An uninstalled bundle's functions are
// gone from the registry (uninstall tears the authority down), so they drop
// out here with everything else the last apply removed. A DISABLED
// bundle's functions stay registered — disable only refuses invocation.
// A host function is absent from the live set for the same reason it is absent
// from warm and prepare: it never registered anything, so there is no state of
// its own to retire — and including it would name a spec with no body, which
// Reconcile would then have to keep alive.
func (ds *dataset) reconcileRunner(ctx context.Context) {
	if ds.usesFunctionWorker() {
		// The publish committed. Losing the request now must not turn
		// every provenance lookup into a refusal and cancel unrelated work.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), commitBudget)
		defer cancel()
	}
	fns := hostFunctionsRemoved(ds.registry().Functions())
	live := make([]runner.Spec, 0, len(fns))
	for _, fn := range fns {
		live = append(live, ds.outsideSpec(ctx, ds.runnerSpec(fn), fn.Package))
	}
	ds.functionRunner().Reconcile(ctx, ds.info.ID, live)
}

// hostFunctionsRemoved keeps the functions that HAVE a body: the three runner
// surfaces (prepare, warm, reconcile) all speak in runner specs, and a host
// function has nothing to put in one.
func hostFunctionsRemoved(fns []*vocabulary.Function) []*vocabulary.Function {
	out := make([]*vocabulary.Function, 0, len(fns))
	for _, fn := range fns {
		if !fn.IsHost() {
			out = append(out, fn)
		}
	}
	return out
}
