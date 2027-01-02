// Package runner is the function runner: a child process of the substrate
// (same host, same container, NEVER in-process) for every installed function
// body. ONE PROCESS PER INSTALLATION, always: a python body gets its own
// interpreter with the source exec'd into it. Live runner state is keyed by
// repository + function identity + content hash, so nothing is ever shared
// across repositories or functions. The child speaks a JSON-lines protocol
// (protocol.go documents the frames), pinned so moving to Connect
// Describe/Invoke on a local socket, or moving a bundle into its own
// container, is a placement change, not a contract change.
//
// WHY ONE PROCESS PER INSTALLATION. A module namespace is not a boundary, so
// bodies sharing one interpreter share everything: a body reads a neighbor's
// globals straight off `sys.modules['__main__']`, monkeypatches `json` or
// `urllib` to intercept what another function was handed, including the live
// provider tokens the connector bundles receive on their config, and reaches
// the protocol's own file descriptors to forge frames at the parent. A shared
// interpreter leaks across REPOSITORIES, not merely across functions. The
// cost of one interpreter per live installation is bounded by the idle reaper
// below.
//
// Every child is CONFINED (internal/sandbox): Landlock for the filesystem,
// seccomp for the syscall surface and the network capability, rlimits for the
// cheap ceilings. That is what makes the env allowlist below a boundary rather
// than a gesture: without it a body reads the substrate's own environment out
// of /proc and helps itself to the credential key.
//
// Supervision is lazy: a crashed or timed-out process is killed — the whole
// process GROUP, so spawned descendants die with it — and the next
// invocation restarts it. The per-invocation timeout comes from the manifest
// and bounds the WHOLE delivery, from the invoke frame on, as a context
// deadline threaded through every host call; the restart a delivery may need
// first has its own bound (registerBound). The dispatcher's ordinary
// retry-then-park absorbs either failure.
package runner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/sandbox"
	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Spec is one function body as the runner needs it, flattened off the
// manifest so this package needs no registry.
type Spec struct {
	Outside           bool
	UnconfinedOutside bool
	Refusal           error
	// Repository and Function pin the INSTALLATION identity: live runner state
	// (an interpreter and its module namespace) never crosses repositories or
	// functions, even for byte-identical source.
	//
	// Repository is the repository's ID, never its name. The id is the
	// identity; a name is a lookup key, and two DIFFERENT repositories can
	// carry the same one — every test schema in a test binary calls its
	// repository "geoah", and keying on that made them share interpreters and
	// retire each other's mid-delivery through Reconcile.
	Repository string
	Function   string // "<authority>/<name>"

	Runtime string // vocabulary.RuntimePython
	Source  string
	// TimeoutMs is the wall-clock bound in milliseconds. The declaration's
	// source of truth is the `duration` property the loader parses and caps
	// (vocabulary.Function.Timeout); the engine converts it to ms here.
	TimeoutMs int
	// The read capability: the allowlist and budget every host call is held
	// to. Empty ReadTypes means the body declared no reads: list and search
	// trip, and get answers as though the record were absent — the allowlist
	// is never an existence oracle.
	ReadTypes []string
	ReadCalls int
	ReadRows  int
	// CallTargets is the host-Call allowlist: the function identities under
	// `permissions.call` and the agent identities under `permissions.agents`,
	// joined. The engine tells the two apart. Empty means every sub-call
	// trips.
	CallTargets []string
	// Network is the declared egress. Empty denies internet sockets. Outside
	// bodies reach only these hosts through their per-body proxy; binary-shipped
	// bodies retain the deployment-address rules.
	Network []string
	// Modules are the SHARED bundle library modules this function's bundle
	// ships, filename → source. The `.py` files land on a bundle-scoped
	// PYTHONPATH dir the isolated Python process imports. Nil for a standalone
	// function. Modules re-key the installation (contentHash), so changing one
	// re-registers, exactly like changing the body.
	Modules map[string]string
}

// Key is the LIVE state identity: repository, function and the content hash. Two
// installations of identical source get separate registrations and separate
// processes, sharing nothing.
func (s Spec) Key() string {
	return s.Repository + "|" + s.Function + "|" + s.contentHash()
}

// contentHash fingerprints the body, its shared modules AND the part of the
// capability envelope the sandbox enforces at process start: a change to any
// of them re-keys the installation, so a new process is started and registered
// against the new inputs.
//
// The network state has to be in here. The sandbox policy is applied ONCE, when
// the process starts, so a manifest that drops `permissions.network` without
// touching a line of source would otherwise leave the running process,
// started when egress was granted, serving deliveries with its sockets
// intact. A
// capability that is only withdrawn on the next unrelated edit is not withdrawn.
func (s Spec) contentHash() string {
	h := sha256.New()
	// A field separator alone lets a source suffix double as the start
	// of a host grant. Bind both the role and byte length of each field.
	field := func(tag, value string) {
		h.Write([]byte(tag))
		h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(value))))
		h.Write([]byte(value))
	}
	field("runtime", s.Runtime)
	field("source", s.Source)
	if s.Outside {
		field("outside", "")
		for _, host := range s.Network {
			field("host", host)
		}
		if s.UnconfinedOutside {
			field("unconfined", "")
		}
	}
	for _, name := range sortedKeys(s.Modules) {
		field("module", name)
		field("body", s.Modules[name])
	}
	if len(s.Network) > 0 {
		field("network", "")
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// wheelCacheID stays stable across restarts of the same installation.
func (s Spec) wheelCacheID() string {
	h := sha256.Sum256([]byte(s.Key()))
	return hex.EncodeToString(h[:16])
}

// pep723 returns the body's PEP 723 script block if it declares one — the
// signal that uv has to provision an environment before the body can run.
func (s Spec) pep723() (string, bool) {
	if s.Runtime != vocabulary.RuntimePython {
		return "", false
	}
	return pep723Block(s.Source)
}

// pythonModules is the shared modules that belong on the Python import path.
func (s Spec) pythonModules() map[string]string {
	return modulesWithExt(s.Modules, ".py")
}

func modulesWithExt(mods map[string]string, ext string) map[string]string {
	var out map[string]string
	for name, src := range mods {
		if strings.HasSuffix(name, ext) {
			if out == nil {
				out = map[string]string{}
			}
			out[name] = src
		}
	}
	return out
}

// sortedKeys returns a map's keys in a stable order — for hashing.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s Spec) timeout() time.Duration {
	ms := s.TimeoutMs
	if ms <= 0 {
		return vocabulary.DefaultRunTimeout
	}
	return time.Duration(ms) * time.Millisecond
}

// Runner manages the child processes. Safe for concurrent use; invocations
// against one process serialize.
type Runner struct {
	mu sync.Mutex
	// pys holds the live processes, one per INSTALLATION (Spec.Key). There is
	// no per-call-level pool any more and none is needed:
	// a body N host-Calls deep is by definition a DIFFERENT function: the
	// engine refuses direct and mutual recursion before the call reaches here
	// (engine/runner.go, the identity stack), so a nested invocation never
	// queues on the process its caller is blocking.
	pys map[string]*proc
	// starts holds repositories with cold starts in progress or queued.
	// The same lock covers checking pys and reserving a start.
	starts map[string]*pythonStarts
	// retired holds the installation keys Reconcile retired and nothing has
	// re-admitted since: a start under the key (the engine asking for the
	// body again) or a later Reconcile listing it live clears the mark. It is
	// what lets Invoke's retry tell a swept process, which restarts, from a
	// retired one, which must not: the registry no longer has that body.
	retired map[string]struct{}
	// sandbox confines every child. Built once, because it probes the kernel.
	sandbox *sandbox.Confiner
	// reaping is set once the idle sweeper is running. It starts with the
	// first process rather than with the runner, so a substrate that never
	// runs a function never has the goroutine.
	reaping bool
	// afterLookup, when set, runs in Invoke between the process lookup and
	// the roundtrip: the window a sweep or a Reconcile can kill in. A test
	// seam for forcing that interleaving; nil in every production runner.
	afterLookup func(p *proc)
	// bodyEgress is ConfineBodyEgress's prefixes, every body policy's
	// EgressOnly; guarded by mu. Nil in every production runner.
	bodyEgress []netip.Prefix
	// wheels is WheelsFrom's uv cache; guarded by mu. Empty in every
	// production runner, where each installation keeps its own.
	wheels string
	// meter measures what each repository's processes use (usage.go).
	meter meter
}

// Shared is the process-wide runner every dataset dispatches through.
var Shared = New()

// New returns an empty runner; processes start on first use. The sandbox mode
// comes from SUBSTRATE_SANDBOX here rather than from a caller, so a test
// binary and the server confine bodies identically: an isolation property
// that only holds in production is not one worth having.
func New() *Runner {
	mode, err := sandbox.ParseMode(os.Getenv("SUBSTRATE_SANDBOX"))
	if err != nil {
		// An unreadable setting must not silently mean "off".
		mode = sandbox.ModeEnforce
	}
	return &Runner{
		pys: map[string]*proc{}, starts: map[string]*pythonStarts{}, retired: map[string]struct{}{},
		sandbox: sandbox.New(mode),
	}
}

// Sandbox is the confiner every child goes through, for the boot log, which
// is where an operator learns whether the deployment's kernel actually offers
// what the mode claims.
func (r *Runner) Sandbox() *sandbox.Confiner { return r.sandbox }

// WheelsFrom has every environment this runner provisions from now on take its
// packages from the uv cache at dir, with no request to an index. It is a test
// binary's call, made before its first body starts, so that the suites that
// install provider bodies run where there is no network.
func (r *Runner) WheelsFrom(dir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wheels = dir
}

// ConfineBodyEgress holds every body this runner starts from now on to
// prefixes: its connects reach those addresses and nothing else, whatever
// `permissions.network` and SUBSTRATE_SANDBOX_EGRESS_ALLOW say, and a host
// that cannot filter a body's connects refuses to start it. It is a test
// binary's call, made before its first body starts, so a regression that
// points a body at a real API fails at connect(2) instead of reaching it.
// The live processes are closed, so none started before the call serves
// again. A dependency resolve is not a body and keeps its own policy.
//
// With no prefixes it lifts the confinement again, for a test of a body that
// needs a datagram socket, which a confined one does not get. Such a test runs
// beside no other.
func (r *Runner) ConfineBodyEgress(prefixes ...netip.Prefix) {
	r.mu.Lock()
	r.bodyEgress = slices.Clone(prefixes)
	stop := make([]*proc, 0, len(r.pys))
	for key, p := range r.pys {
		delete(r.pys, key)
		stop = append(stop, p)
	}
	r.mu.Unlock()
	for _, p := range stop {
		p.mu.Lock()
		p.kill()
		p.mu.Unlock()
	}
}

// BodyEgressConfined answers why a network body this runner starts is not
// held to ConfineBodyEgress's prefixes, or nil when it is: none were set, or
// the host cannot enforce them. A test that relies on the confinement fails
// on the answer rather than reaching a real API.
func (r *Runner) BodyEgressConfined() error {
	r.mu.Lock()
	set := len(r.bodyEgress) > 0
	r.mu.Unlock()
	if !set {
		return errors.New("runner: ConfineBodyEgress was not called, so a network body reaches the public internet")
	}
	return r.sandbox.EgressConfinable(true)
}

// bodyEgressOnly is the EgressOnly every body policy carries.
func (r *Runner) bodyEgressOnly() []netip.Prefix {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bodyEgress
}

// Usage is what one repository's function processes use, as last sampled.
func (r *Runner) Usage(repository string) Usage { return r.meter.usage(repository) }

// Warm prepares a body ahead of its first delivery — the registration-time
// half of "bodies prepare at registration". Build and registration errors
// surface to the caller, which is what lets schema admission fail on a body
// that cannot compile or load.
func (r *Runner) Warm(ctx context.Context, spec Spec) error {
	if spec.Refusal != nil {
		return spec.Refusal
	}
	switch spec.Runtime {
	case vocabulary.RuntimePython:
		// Provision at registration, where a slow cold uv resolve belongs,
		// not on the first delivery's timeout, and register the body, so a
		// syntax error or a missing declared dependency fails schema admission
		// instead of parking the first delivery.
		_, err := r.pythonProc(ctx, spec)
		return err
	default:
		return fmt.Errorf("runner: unknown runtime %q", spec.Runtime)
	}
}

// Reconcile retires live runner state the repository no longer references,
// the registry-publish hook: the process serving a removed or superseded
// installation stops. With one process per installation there is nothing to
// deregister any more; retiring a body is closing its process, which takes its
// module namespace, its open descriptors and its scratch with it.
func (r *Runner) Reconcile(_ context.Context, repository string, live []Spec) {
	keep := map[string]bool{}
	for _, s := range live {
		keep[s.Key()] = true
	}
	prefix := repository + "|"

	r.mu.Lock()
	var stop []*proc
	if starts := r.starts[repository]; starts != nil {
		for key, start := range starts.pending {
			if !keep[key] {
				start.retired = true
				start.cancel(ErrRetired)
			}
		}
	}
	for key, p := range r.pys {
		if strings.HasPrefix(key, prefix) && !keep[key] {
			delete(r.pys, key)
			r.retired[key] = struct{}{}
			stop = append(stop, p)
		}
	}
	for key := range keep {
		delete(r.retired, key)
	}
	r.mu.Unlock()

	// Each kill takes the process's OWN lock first, so a retirement never lands
	// in the middle of a delivery: roundtrip holds that lock for the whole
	// exchange, and waiting for it turns "killed mid-request" into "the last
	// request finished, then the process closed". The wait is bounded by the
	// invocation timeout the delivery is already under.
	//
	// Unlike the idle sweep this WAITS rather than skipping a busy process. A
	// swept process is merely idle and will be swept again; a reconciled one
	// belongs to an installation the registry no longer has, and leaving it
	// alive because it happened to be busy would leave a retired body serving.
	for _, p := range stop {
		p.mu.Lock()
		p.kill()
		p.mu.Unlock()
	}
}

// Invoke runs one delivery to completion: input in, output/effects/logs out,
// host calls served from backend under the spec's read capability. The
// manifest timeout is a context deadline over the WHOLE invocation —
// including every backend call, so a stuck read cannot outlive it. A
// deterministic capability trip (allowlist, budget) surfaces as its sentinel
// error even when the body swallowed the failed read — after a trip, nothing
// applies.
func (r *Runner) Invoke(ctx context.Context, spec Spec, in Input, backend Backend) (*Result, error) {
	if spec.Refusal != nil {
		return nil, notStarted(spec.Refusal)
	}
	if spec.ReadCalls > 0 || spec.ReadRows > 0 {
		in.Budgets = &Budgets{Calls: spec.ReadCalls, Rows: spec.ReadRows}
	}
	// The lookup and the write are two steps under two locks, and a kill can
	// land between them: the idle sweep, a Reconcile retiring the installation
	// (another dataset of the same repository closing, in a test binary), or a
	// sibling roundtrip's timeout on the same process. The process that came
	// out of the map is then dead before this frame reaches it. That is not a
	// failed delivery, the body never saw the frame, so it is retried ONCE
	// against a fresh process through the same lookup, which sees the dead
	// entry and restarts. Once, not until it works: a second loss in a row
	// means something is killing the installation faster than it starts, and
	// the dispatcher's retry-then-park is the right place for that.
	//
	// The one kill that must NOT restart is Reconcile's: the registry no
	// longer has this installation (removed, or replaced under a new content
	// hash), and a restart would run the retired body under its former
	// sandbox policy until the next sweep. The retry re-checks admission the
	// way the lookup did, under r.mu, and answers ErrRetired instead.
	res, err := r.invokeOnce(ctx, spec, in, backend)
	if !errors.Is(err, errChildGone) {
		return res, err
	}
	r.mu.Lock()
	_, retired := r.retired[spec.Key()]
	r.mu.Unlock()
	if retired {
		return nil, notStarted(fmt.Errorf("%w: %s", ErrRetired, spec.Function))
	}
	return r.invokeOnce(ctx, spec, in, backend)
}

// ErrNotStarted marks an invocation that failed before its invoke frame
// reached the body: the spec's refusal, a process that could not be
// provisioned, confined, started or registered within its bound, an
// installation retired under it, or a child gone before the frame was
// written. The body was never handed its input or config. A timeout, a
// child that died mid-request and every failure after the frame left are
// not this: the body may have used what it was given.
var ErrNotStarted = errors.New("runner: the body was not started")

// notStartedError is an error marked ErrNotStarted, its text unchanged.
type notStartedError struct{ err error }

func (e *notStartedError) Error() string        { return e.err.Error() }
func (e *notStartedError) Unwrap() error        { return e.err }
func (e *notStartedError) Is(target error) bool { return target == ErrNotStarted }

// notStarted marks err ErrNotStarted.
func notStarted(err error) error {
	if err == nil || errors.Is(err, ErrNotStarted) {
		return err
	}
	return &notStartedError{err: err}
}

// invokeOnce is one attempt: the process start it needs (a reaped, crashed or
// timed-out child) runs under registerBound, and the manifest deadline starts
// after it. Under the body's own `timeout`, a restart that outlasts it fails
// and kills the half-started process, so every later attempt starts cold and
// fails the same way. Both bounds are paid by the attempt that needed them,
// never out of the retry's budget.
//
// Each deadline carries its message as the context cause: a register that
// runs out under a caller's context reports the caller's cause
// (pythonProc), and a nested Call's host-call context is this invocation's.
func (r *Runner) invokeOnce(ctx context.Context, spec Spec, in Input, backend Backend) (*Result, error) {
	start := registerBound(spec)
	sctx, scancel := context.WithTimeoutCause(ctx, start,
		fmt.Errorf("runner: process start exceeded %s", start))
	p, err := r.proc(sctx, spec)
	scancel()
	if err != nil {
		return nil, notStarted(err)
	}
	if r.afterLookup != nil {
		r.afterLookup(p)
	}
	ictx, cancel := context.WithTimeoutCause(ctx, spec.timeout(),
		fmt.Errorf("runner: invocation exceeded %s", spec.timeout()))
	defer cancel()
	state := &readState{spec: spec, backend: backend}
	state.deliveredKind, state.deliveredID = deliveredRecord(in)
	resp, err := p.roundtrip(ictx, allowance{timeout: spec.timeout(), until: time.Now().Add(spec.timeout())},
		frame{Op: "invoke", ID: spec.Key(), Input: &in}, state)
	// Every line the body wrote has reached the backend already, through
	// state.log, whichever way the exchange ended. The lists the substrate
	// refused travel with every way the run fails (RefusedCursorError): the
	// run's own record, never the failure's words.
	fail := func(err error) (*Result, error) {
		if len(state.refused) > 0 {
			return nil, &RefusedCursorError{Refused: state.refused, Err: err}
		}
		return nil, err
	}
	if state.tripped != nil {
		return fail(state.tripped)
	}
	if errors.Is(err, errChildGone) {
		// The frame went nowhere: Invoke retries once, and a second loss
		// reaches the caller as a body that never started.
		return fail(notStarted(err))
	}
	if err != nil {
		return fail(err)
	}
	if !resp.OK {
		if resp.Temporary {
			return fail(&temporaryError{msg: "runner: " + resp.Error})
		}
		return fail(fmt.Errorf("runner: %s", resp.Error))
	}
	// A run that caught a refusal and answers with the refused cursor as
	// its continuation would have the next run send it again.
	if resp.More != nil && refusedIn(resp.More.Cursor, state.refused) {
		return fail(errors.New("runner: the body answered with a continuation that holds a list cursor the substrate refused in this run"))
	}
	return &Result{Output: resp.Output, Effects: resp.Effects, Logs: state.logs, More: resp.More, Refused: state.refused}, nil
}

// refusedIn reports whether a refused list's cursor is a value of v,
// wherever it sits in it.
func refusedIn(v any, refused []RefusedCursor) bool {
	switch x := v.(type) {
	case string:
		for _, r := range refused {
			if r.Cursor != "" && r.Cursor == x {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if refusedIn(e, refused) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if refusedIn(e, refused) {
				return true
			}
		}
	}
	return false
}

// proc returns the live process for one installation, starting it if needed.
func (r *Runner) proc(ctx context.Context, spec Spec) (*proc, error) {
	if spec.Refusal != nil {
		return nil, spec.Refusal
	}
	switch spec.Runtime {
	case vocabulary.RuntimePython:
		// One process per installation, serving this body alone: a nested Call
		// is a different function, so it lands on a different process and can
		// never queue behind the caller that is blocking on it.
		return r.pythonProc(ctx, spec)
	default:
		return nil, fmt.Errorf("runner: unknown runtime %q", spec.Runtime)
	}
}

//go:embed host.py
var hostPy string

// --- frames -------------------------------------------------------------------

// The child→parent frame kinds (protocol.go).
const (
	frameKindResponse = "response"
	frameKindCall     = "call"
	frameKindReply    = "reply"
	frameKindLog      = "log"
)

// frame is one parent → child request line.
type frame struct {
	Op     string `json:"op"`
	ReqID  uint64 `json:"reqId"`
	ID     string `json:"id,omitempty"`
	Source string `json:"source,omitempty"`
	Input  *Input `json:"input,omitempty"`
}

// response is a child's final line for one request.
type response struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	// Temporary, on a failure, says a later attempt may not meet it.
	Temporary bool  `json:"temporary"`
	Output    any   `json:"output"`
	Effects   []any `json:"effects"`
	// More, present, is the paged-checkpoint continuation (protocol.go): this
	// page is done, re-invoke with More.Cursor. Absent means drained.
	More *Continuation `json:"more"`
}

// hostCall is a child's interleaved read request.
type hostCall struct {
	Host   string          `json:"host"`
	Params json.RawMessage `json:"params"`
}

// --- the process --------------------------------------------------------------

const (
	// maxScanBytes is the parent's frame ceiling. Children cap their own
	// frames well below it (host.py's MAX_FRAME_BYTES = 8 MiB); a
	// line over the ceiling is a scanner error that KILLS the child instead
	// of leaving it blocked on its pipe.
	maxScanBytes = 16 << 20
	// stderrCap bounds the retained child stderr — the capped changelog the
	// redirected body output lands in, surfaced on failures.
	stderrCap = 32 << 10
)

// proc is one supervised child: stdio pipes plus the line channel its reader
// goroutine feeds, so a roundtrip can time out without blocking on a read.
type proc struct {
	mu    sync.Mutex // serializes roundtrips — the protocol is one frame in flight
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan []byte
	// dead closes when the reader goroutine finishes; waited when the child
	// is reaped — kill() blocks on neither, but Wait always completes.
	dead   chan struct{}
	waited chan struct{}
	// gone closes the moment the parent gives up on the child, unblocking a
	// reader stuck delivering unsolicited lines.
	gone     chan struct{}
	goneOnce sync.Once
	// killed is set the moment the parent gives up on the child — the pipe
	// EOF that closes dead lags the kill, and alive() must not say yes in
	// between.
	killed atomic.Bool
	// reqID numbers this process's requests; children echo it on every frame.
	reqID atomic.Uint64
	// registered marks the source keys THIS python process holds; guarded by
	// Runner.mu. A dead generation's map dies with it.
	registered map[string]bool
	// lastUsed is the reaper's clock: unix nanos of the last roundtrip.
	lastUsed atomic.Int64
	// stderr retains the tail of the child's stderr — where redirected body
	// prints land — for diagnostics.
	stderr *capBuf
	// gate services the connect-destination filter for a network body. Closed on
	// every teardown; the closer is idempotent, so kill and the reader's
	// post-Wait cleanup can both call it.
	gate atomic.Pointer[gateRef]
}

// gateRef boxes the connect gate so it can be published atomically.
type gateRef struct{ g sandbox.Gate }

// setGate publishes the connect gate. If the process was already killed (the
// reader raced ahead), it closes the gate at once rather than leaving it
// serving a dead body.
func (p *proc) setGate(g sandbox.Gate) {
	if g == nil {
		return
	}
	p.gate.Store(&gateRef{g})
	if p.killed.Load() {
		p.closeGate()
	}
}

// closeGate stops the connect gate. Safe to call more than once and before the
// gate is set: the closer is idempotent and a missing gate is a no-op.
func (p *proc) closeGate() {
	if r := p.gate.Load(); r != nil {
		_ = r.g.Close()
	}
}

// refusalMark is the connect gate's refusal sequence so far, zero with no
// gate. A closed gate still answers: its record outlives the body.
func (p *proc) refusalMark() uint64 {
	if r := p.gate.Load(); r != nil {
		return r.g.RefusalMark()
	}
	return 0
}

// refusalNote is the connect gate's policy refusals after mark, as the text a
// failed exchange's error carries, or "" when there were none. The body only
// sees EACCES, so this note is where the operator learns which variable to
// set.
func (p *proc) refusalNote(mark uint64) string {
	r := p.gate.Load()
	if r == nil {
		return ""
	}
	var b strings.Builder
	for _, ref := range r.g.RefusedSince(mark) {
		b.WriteString("; ")
		b.WriteString(ref.String())
	}
	return b.String()
}

// onFirstLine puts note at the end of msg's first line. A body's error is its
// exception's last line followed by the traceback, and the sync status and
// parked views show the first line alone.
func onFirstLine(msg, note string) string {
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		return msg[:i] + note + msg[i:]
	}
	return msg + note
}

// refusedError is an exchange's error with the connect gate's refusals on its
// first line. It unwraps to the original, so errChildGone and a context error
// still match errors.Is.
type refusedError struct {
	err  error
	note string
}

func (e *refusedError) Error() string { return onFirstLine(e.err.Error(), e.note) }
func (e *refusedError) Unwrap() error { return e.err }

// capBuf is a concurrency-safe ring buffer keeping the LAST cap bytes.
type capBuf struct {
	mu  sync.Mutex
	cap int
	buf []byte
}

func (c *capBuf) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf = append(c.buf, p...)
	if len(c.buf) > c.cap {
		c.buf = c.buf[len(c.buf)-c.cap:]
	}
	return len(p), nil
}

func (c *capBuf) tail() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.TrimSpace(string(c.buf))
}

// touch records that this process was just used, for the idle reaper.
func (p *proc) touch() { p.lastUsed.Store(time.Now().UnixNano()) }

// idleFor reports how long the process has gone unused.
func (p *proc) idleFor(now time.Time) time.Duration {
	return now.Sub(time.Unix(0, p.lastUsed.Load()))
}

// The reaper's dials. One process per installation is the right isolation
// boundary but the wrong steady state for a substrate with many bundles
// installed: an interpreter is tens of megabytes of RSS whether or not its
// trigger ever fires again. So an idle body is closed and restarted on
// demand: the cost of a restart is one register roundtrip, and for a uv body
// its installation's wheel cache is already warm.
const (
	idleTTL      = 10 * time.Minute
	reapInterval = time.Minute
)

// reap starts the idle sweeper once. Callers hold r.mu.
func (r *Runner) reap() {
	if r.reaping {
		return
	}
	r.reaping = true
	go func() {
		for {
			time.Sleep(reapInterval)
			r.sweep(time.Now())
		}
	}()
}

// sweep closes every process idle past the TTL. A process mid-invocation is
// skipped rather than waited on: roundtrip holds proc.mu for the whole
// exchange, so a failed TryLock means busy, and busy means recently used
// anyway.
//
// The kill happens while proc.mu is still HELD, not after releasing it, so a
// caller that is ALREADY inside roundtrip finishes first: that lock is held for
// the whole exchange.
//
// It does not make lookup-and-use atomic. A caller can take a pointer out of
// the map, lose the race to this sweep (or to Reconcile, which kills under the
// same lock), and only then take proc.mu. Every kill closes stdin before it
// releases the lock, so that caller finds the process not alive, or its first
// write fails with os.ErrClosed. roundtrip turns both into errChildGone, and
// Invoke restarts the process and retries once (or, after a Reconcile, refuses
// with ErrRetired), so the window never parks a delivery on the closed pipe. A
// kill MUST keep taking proc.mu around itself: that is what guarantees the
// frame either reached a live child or never left.
func (r *Runner) sweep(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, p := range r.pys {
		if !p.alive() {
			delete(r.pys, key)
			continue
		}
		if p.idleFor(now) < idleTTL {
			continue
		}
		if !p.mu.TryLock() {
			continue
		}
		delete(r.pys, key)
		p.kill()
		p.mu.Unlock()
	}
}

// startCmd wires stdio, supervision and the SANDBOX onto a command. Every
// runner child goes through here, which is the point: one place decides what a
// body may touch, so a new exec path cannot forget to be confined.
func (r *Runner) startCmd(cmd *exec.Cmd, policy sandbox.Policy) (*proc, error) {
	if err := r.sandbox.Wrap(cmd, policy); err != nil {
		return nil, err
	}
	p, err := startCmd(cmd)
	if err != nil {
		r.sandbox.Cancel(cmd)
		return nil, err
	}
	// Serve the connect gate, if the policy declared network. It must run after
	// Start: the stub sends the seccomp listener back during startup. A gate
	// that cannot be received is fatal to this process — a network body with no
	// supervisor blocks on its first connect — so kill and fail.
	gate, err := r.sandbox.Serve(cmd)
	if err != nil {
		p.kill()
		return nil, gateFailure(p, err, gateDiagnosticWait)
	}
	p.setGate(gate)
	return p, nil
}

// gateDiagnosticWait bounds how long a failed gate waits for the child's
// stderr. The child is already killed, so its pipe closes at once; the bound
// only keeps a stuck reap from holding the caller.
const gateDiagnosticWait = 2 * time.Second

// gateFailure is startCmd's error when the connect gate could not be served.
// The usual cause is the sandbox stub refusing to start the body (a syscall
// filter the host would not install, say) after writing why to stderr and
// exiting before it sent the listener, so Serve only sees the listener never
// arrive. The stderr copy completes with the reap, which the reader goroutine
// runs; waiting for it, within a bound, puts the stub's reason in the error.
func gateFailure(p *proc, err error, wait time.Duration) error {
	select {
	case <-p.waited:
	case <-time.After(wait):
	}
	return fmt.Errorf("runner: connect gate: %w%s", err, p.stderrTail())
}

// runGatedCmd runs a Wrapped command to completion with its connect gate
// serviced. The provision and build steps are synchronous (they do not become a
// supervised proc), so they cannot go through startCmd, but a resolve declares
// network and its destinations must be filtered all the same. The caller sets
// cmd.Stdout/Stderr before calling. What the command uses counts toward
// repository, where one is named.
func (r *Runner) runGatedCmd(cmd *exec.Cmd, repository string) error {
	if err := cmd.Start(); err != nil {
		r.sandbox.Cancel(cmd)
		return err
	}
	measured := r.meter.start(repository, cmd.Process.Pid, "")
	defer func() { r.meter.ended(measured, cmd.ProcessState) }()
	gate, err := r.sandbox.Serve(cmd)
	if err != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return fmt.Errorf("connect gate: %w", err)
	}
	werr := cmd.Wait()
	_ = gate.Close()
	return werr
}

// childEnv is the MINIMAL environment every runner child is started with, built
// DEFAULT-DENY: an explicit allowlist of names copied from the host env, NEVER
// os.Environ(). A bundle body is arbitrary third-party code running as the same
// container user, so if it inherited the substrate's environment it could read
// the master secrets — SUBSTRATE_CREDENTIAL_KEY (unseals every repository's OAuth
// tokens and client secrets), DATABASE_URL (direct Postgres as the app role,
// past all repository isolation), SUBSTRATE_OPERATOR_OTP (mint operator tokens),
// SUBSTRATE_OAUTH_STATE_KEY. Filtering os.Environ()
// to drop those would be a standing regression: the next secret added to the
// host env would leak until someone remembered to deny it. A named allowlist
// default-denies whatever it does not list, so a new host secret is safe by
// construction; callers add only their own KEY=VALUE plumbing via `extra`.
//
// The base is the platform basics a child legitimately needs: PATH (to find an
// interpreter it may shell out to), HOME (uv and python both read it), TMPDIR
// (scratch), and the locale so text handling is stable.
func childEnv(extra ...string) []string {
	base := passEnv(
		"PATH", "HOME", "TMPDIR",
		"LANG", "LC_ALL", "LC_CTYPE",
	)
	return append(base, extra...)
}

// passEnv copies the named variables from the host env, in the given order,
// skipping any that are unset — so the child env carries no empty ghosts and
// nothing but the names asked for.
func passEnv(names ...string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if v, ok := os.LookupEnv(name); ok {
			out = append(out, name+"="+v)
		}
	}
	return out
}

// startCmd wires stdio pipes, the reader goroutine and process-authority
// supervision onto an already-built command — so an isolated python host can
// carry its own Dir/Env (PYTHONPATH, UV_CACHE_DIR) and still be supervised
// exactly like every other child.
func startCmd(cmd *exec.Cmd) (*proc, error) {
	stderr := &capBuf{cap: stderrCap}
	cmd.Stderr = stderr
	// Default-deny env: unless the caller already built a minimal, explicit env
	// (the isolated python host does, with its own plumbing),
	// start the child with the minimal allowlisted base — NEVER the substrate's
	// os.Environ(), which carries the master secrets a bundle body could
	// otherwise read straight out of its own process environment.
	if cmd.Env == nil {
		cmd.Env = childEnv()
	}
	// Its own process group, so a kill reaps the body's descendants too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &proc{
		cmd: cmd, stdin: stdin, lines: make(chan []byte, 4),
		dead: make(chan struct{}), waited: make(chan struct{}),
		gone: make(chan struct{}), registered: map[string]bool{}, stderr: stderr,
	}
	p.touch()
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), maxScanBytes)
		for sc.Scan() {
			line := make([]byte, len(sc.Bytes()))
			copy(line, sc.Bytes())
			// Cancellation-aware: an unsolicited flood never wedges the
			// reader — once the parent gives up, lines drop on the floor and
			// the loop drains to EOF.
			select {
			case p.lines <- line:
			case <-p.gone:
			}
		}
		if sc.Err() != nil {
			// An oversized or torn frame: the stream is unusable and the
			// child may be blocked mid-write on its pipe — kill it.
			p.kill()
		}
		close(p.dead)
		// The reader owns the reap: it runs after EOF, so Wait never races
		// the pipe reads and always completes.
		_ = cmd.Wait()
		// The body is gone: stop its connect gate even if nobody called kill
		// (a body that crashed on its own).
		p.closeGate()
		close(p.waited)
	}()
	return p, nil
}

func (p *proc) alive() bool {
	if p.killed.Load() {
		return false
	}
	select {
	case <-p.dead:
		return false
	default:
		return true
	}
}

// kill tears the child down — the WHOLE process group, so descendants a body
// spawned die with it; the next invocation restarts it.
func (p *proc) kill() {
	p.killed.Store(true)
	p.goneOnce.Do(func() { close(p.gone) })
	p.closeGate()
	_ = p.stdin.Close()
	if p.cmd.Process != nil {
		// Setpgid above makes the child its own process-group leader.
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		_ = p.cmd.Process.Kill()
	}
}

// stderrTail formats the retained child stderr for an error message.
func (p *proc) stderrTail() string {
	tail := p.stderr.tail()
	if tail == "" {
		return ""
	}
	return " (stderr: " + tail + ")"
}

// errChildGone is roundtrip's answer when the child was dead before the
// request frame reached it: killed between the caller's map lookup and its
// turn on proc.mu (the idle sweep, Reconcile, a sibling roundtrip's timeout),
// or exited on its own. Nothing was delivered, so the body did not run and a
// caller may start a fresh process and send the same frame again without
// double-running anything. Any failure AFTER the first write is not this
// error: the child may have acted on the frame.
var errChildGone = errors.New("runner: child gone before the request was written")

// roundtrip sends one frame and reads to its final response, serving
// interleaved host calls from state. Frames are matched by kind and request
// id: a stale response, a stray line or an undecodable frame is a protocol
// desync that kills the process — its state is unknowable — as does the
// context deadline (the invocation timeout) or a torn pipe. The error rides
// the dispatcher's ordinary retry-then-park, except errChildGone, which
// Invoke absorbs with one restart.
//
// A failed exchange carries the connect gate's policy refusals the body process
// drew during the exchange. The gate serves every exchange the process runs, so
// the mark is taken under proc.mu, which leaves out a refusal recorded before
// the exchange began. proc.mu serializes exchanges, not the body's threads: a
// thread an earlier invocation left running that is refused during this
// exchange lands in this exchange's note.
func (p *proc) roundtrip(ctx context.Context, own allowance, f frame, state *readState) (*response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	mark := p.refusalMark()
	resp, err := p.exchange(ctx, f, state)
	err = own.ended(err)
	if note := p.refusalNote(mark); note != "" {
		switch {
		case err != nil:
			err = &refusedError{err: err, note: note}
		case !resp.OK:
			resp.Error = onFirstLine(resp.Error, note)
		}
	}
	return resp, err
}

// allowance is an exchange's own time: its timeout and when it runs out. The
// context it runs under may end sooner, at a caller's deadline or a
// cancellation, which is the caller's end and not this one.
type allowance struct {
	timeout time.Duration
	until   time.Time
}

// ended is how an exchange that failed answers once its own allowance has run
// out: the one temporary invocationExceeded, whichever exit found it (the
// child exiting, a reply the child no longer reads, a frame that went
// nowhere). Before then, the exchange's own error stands, a caller's end
// included.
func (a allowance) ended(err error) error {
	if err == nil || Temporary(err) || time.Now().Before(a.until) {
		return err
	}
	return invocationExceeded(a.timeout)
}

// invocationExceeded is an invocation that ran out of its own time, wherever
// the exchange found it. Temporary: a body that ran out of time may finish
// when the provider it waits on answers sooner.
func invocationExceeded(timeout time.Duration) error {
	return &temporaryError{msg: fmt.Sprintf("runner: invocation exceeded %s", timeout)}
}

// pastDeadline reports whether ctx's deadline has passed, whether or not its
// timer has fired yet.
func pastDeadline(ctx context.Context) bool {
	d, ok := ctx.Deadline()
	return ok && !time.Now().Before(d)
}

// exchange is roundtrip's body, run under proc.mu.
func (p *proc) exchange(ctx context.Context, f frame, state *readState) (*response, error) {
	// The sweep, Reconcile and a sibling roundtrip all kill under proc.mu, so
	// a process that is alive here is not retired by any of them until this
	// exchange ends. One that is not alive was retired in the lookup-and-use
	// window. The reader goroutine's kill on a torn frame takes no lock; the
	// write below catches that one.
	if !p.alive() {
		return nil, errChildGone
	}
	p.touch()
	f.ReqID = p.reqID.Add(1)

	raw, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	if _, err := p.stdin.Write(append(raw, '\n')); err != nil {
		// A closed pipe (a kill that raced the alive check) or a broken one (a
		// child that exited on its own): either way the frame went nowhere.
		p.kill()
		return nil, fmt.Errorf("%w: %w", errChildGone, err)
	}
	for {
		select {
		case <-ctx.Done():
			// The invocation's own allowance running out is the temporary
			// timeout (allowance.ended); a caller's deadline or cancellation
			// is the caller's own error.
			p.kill()
			return nil, ctx.Err()
		case <-p.dead:
			return nil, fmt.Errorf("runner: child exited mid-request%s", p.stderrTail())
		case line := <-p.lines:
			var head struct {
				Kind  string `json:"kind"`
				ReqID uint64 `json:"reqId"`
			}
			if err := json.Unmarshal(line, &head); err != nil {
				p.kill()
				return nil, fmt.Errorf("runner: undecodable frame from child: %w", err)
			}
			if head.ReqID != f.ReqID || (head.Kind != frameKindResponse && head.Kind != frameKindCall && head.Kind != frameKindLog) {
				// A response for a request nobody is waiting on, or a frame
				// with no kind: the stream is desynchronized and anything
				// read from here on could pair with the wrong delivery.
				p.kill()
				return nil, fmt.Errorf("runner: protocol desync: kind %q reqId %d during request %d",
					head.Kind, head.ReqID, f.ReqID)
			}
			if head.Kind == frameKindLog {
				var entry struct {
					Line string `json:"line"`
				}
				if err := json.Unmarshal(line, &entry); err != nil {
					p.kill()
					return nil, fmt.Errorf("runner: undecodable log frame from child: %w", err)
				}
				if err := state.log(entry.Line); err != nil {
					p.kill()
					return nil, err
				}
				continue
			}
			if head.Kind == frameKindCall {
				var call hostCall
				if err := json.Unmarshal(line, &call); err != nil {
					p.kill()
					return nil, err
				}
				reply := state.serve(ctx, call)
				// A call that returns past the deadline ends the invocation
				// here, not at the next select: under load the deadline's
				// timer can fire after the child has already answered, and
				// a body would then finish late as a success. An agent the
				// body runs settles at this same deadline, so its reply
				// always comes back at or after it.
				if pastDeadline(ctx) {
					p.kill()
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					return nil, context.DeadlineExceeded
				}
				reply["kind"] = frameKindReply
				reply["reqId"] = f.ReqID
				rawReply, err := json.Marshal(reply)
				if err != nil {
					p.kill()
					return nil, err
				}
				if _, err := p.stdin.Write(append(rawReply, '\n')); err != nil {
					p.kill()
					return nil, fmt.Errorf("runner: reply to child: %w", err)
				}
				continue
			}
			var resp response
			if err := json.Unmarshal(line, &resp); err != nil {
				p.kill()
				return nil, fmt.Errorf("runner: undecodable response from child: %w", err)
			}
			// Re-decode ONLY the effects with UseNumber so an ifVersion
			// concurrency token survives as json.Number rather than float64: a
			// version past 2^53 would otherwise round to a neighboring integer
			// in transit and be accepted as a different precondition. The engine's
			// asInt64 reads json.Number through Int64; property coercion reads it
			// through asFloat. Output/More stay ordinary float64 — only a
			// precondition token needs the exact-integer guarantee.
			if len(resp.Effects) > 0 {
				var raw struct {
					Effects json.RawMessage `json:"effects"`
				}
				if err := json.Unmarshal(line, &raw); err == nil && len(raw.Effects) > 0 {
					dec := json.NewDecoder(bytes.NewReader(raw.Effects))
					dec.UseNumber()
					var effs []any
					if err := dec.Decode(&effs); err != nil {
						p.kill()
						return nil, fmt.Errorf("runner: undecodable effects from child: %w", err)
					}
					resp.Effects = effs
				}
			}
			return &resp, nil
		}
	}
}

// --- the capability-scoped reads ------------------------------------------------

// readState meters one invocation's host calls and remembers the first trip:
// the trip decides the delivery whatever the body does with the error. Calls
// are charged BEFORE they execute — a failed call is never free — and list,
// search and aggregate are clamped to the remaining row budget before they
// run, so an over-budget request never performs the work first.
type readState struct {
	spec    Spec
	backend Backend
	calls   int
	rows    int
	tripped error
	// logs is every line the body has written so far, in order.
	logs []string
	// deliveredKind and deliveredID name the record a record delivery's
	// envelope carries, empty for any other input (deliveredRecord).
	deliveredKind, deliveredID string
	// units is the repository's unit graph, loaded at the invocation's first
	// unit call (units.go).
	units       *vocabulary.UnitGraph
	unitsLoaded bool
	// refused is every list of this invocation the substrate refused
	// because it can no longer resume the cursor the list sent
	// (substrate.ErrStaleHistory), in order: what a failed run carries
	// (RefusedCursorError). A list is the one host call that sends a cursor.
	refused []RefusedCursor
}

// Match host.py's Logs.add and Logs.close. The host clips ordinary lines
// and sends one final count if it discarded any. Enforce the bounds here
// too, before retaining a line or passing it to the backend.
func (s *readState) log(line string) error {
	const (
		maxLines = 200
		maxChars = 4096
		suffix   = "...[truncated]"
	)
	if s == nil {
		return errors.New("runner: unexpected log frame during registration")
	}
	if len(s.logs) >= maxLines+1 {
		return errors.New("runner: too many log frames from child")
	}
	if len(line) > maxChars*utf8.UTFMax+len(suffix) || utf8.RuneCountInString(strings.TrimSuffix(line, suffix)) > maxChars {
		return errors.New("runner: log line from child too long")
	}
	s.logs = append(s.logs, line)
	if s.backend != nil {
		s.backend.Log(line)
	}
	return nil
}

// serve answers one host call. Every failure becomes an error frame the body
// surfaces as its own error; a nil state (a register roundtrip) refuses.
func (s *readState) serve(ctx context.Context, call hostCall) map[string]any {
	if s == nil || s.backend == nil {
		return map[string]any{"ok": false, "error": "runner: no host calls outside an invocation"}
	}
	out, err := s.handle(ctx, call)
	if err != nil {
		reply := map[string]any{"ok": false, "error": err.Error()}
		if errors.Is(err, substrate.ErrStaleHistory) {
			reply["compacted"] = true
		}
		return reply
	}
	return map[string]any{"ok": true, "result": out}
}

func (s *readState) handle(ctx context.Context, call hostCall) (any, error) {
	// The unit calls answer from the repository's unit graph, ungated and
	// charged one call each (units.go).
	if out, handled, err := s.serveUnitCall(ctx, call); handled {
		return out, err
	}
	switch call.Host {
	case "get":
		var in struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
			// TimeoutMs is the body's own bound on this one read (bounded).
			TimeoutMs int64 `json:"timeoutMs"`
		}
		if err := json.Unmarshal(call.Params, &in); err != nil {
			return nil, fmt.Errorf("get: %w", err)
		}
		if in.Kind == "" {
			return nil, fmt.Errorf("get: kind is required — records are addressed by (kind, id)")
		}
		if err := s.chargeCall(); err != nil {
			return nil, s.trip(err)
		}
		var e *substrate.Record
		if err := bounded(ctx, in.TimeoutMs, "get: "+in.Kind+"/"+in.ID, func(ctx context.Context) (err error) {
			e, err = s.backend.Get(ctx, in.Kind, in.ID)
			return err
		}); err != nil {
			return nil, err
		}
		// A resolved record outside the allowlist answers exactly like an
		// absent one — same shape, same budget charge — so a disallowed get
		// is never an existence or type oracle.
		if e != nil && !s.allowed(e.Kind) {
			e = nil
		}
		if e != nil {
			// The inbound mapping-owned links name records of OTHER kinds and
			// carry their titles, so the allowlist decides each one the same
			// way it decided the record: a body granted `person` alone learns
			// nothing about the mirrors that point at it.
			e.LinkedFrom = s.allowedLinks(e.LinkedFrom)
			e.Marks = substrate.MarksWithinKinds(e.Marks, func(path string) bool {
				kind, _, ok := vocabulary.SplitRecordPath(path)
				return ok && s.allowed(kind)
			})
			if err := s.chargeRows(1); err != nil {
				return nil, s.trip(err)
			}
		}
		return map[string]any{"record": e}, nil
	case "list":
		q, timeoutMs, err := parseListQuery(call.Params)
		if err != nil {
			return nil, fmt.Errorf("list: %w", err)
		}
		if err := s.requireTypes(q.Filter.Kinds, "list"); err != nil {
			return nil, err
		}
		named, err := q.Filter.Referencing.Named("filter.referencing")
		if err != nil {
			return nil, fmt.Errorf("list: %w", err)
		}
		if err := s.requireNamed(named, "list"); err != nil {
			return nil, err
		}
		if err := s.chargeCall(); err != nil {
			return nil, s.trip(err)
		}
		rem, err := s.remainingRows()
		if err != nil {
			return nil, s.trip(err)
		}
		if q.First <= 0 || q.First > rem {
			q.First = rem
		}
		var page *substrate.Page
		if err := bounded(ctx, timeoutMs, "list: "+strings.Join(q.Filter.Kinds, ", "), func(ctx context.Context) (err error) {
			page, err = s.backend.List(ctx, q)
			return err
		}); err != nil {
			if errors.Is(err, substrate.ErrStaleHistory) {
				s.refused = append(s.refused, RefusedCursor{Refusal: err, Cursor: q.After})
			}
			return nil, err
		}
		if err := s.chargeRows(len(page.Records)); err != nil {
			return nil, s.trip(err)
		}
		return map[string]any{"page": page}, nil
	case "search":
		var in substrate.SearchInput
		if err := json.Unmarshal(call.Params, &in); err != nil {
			return nil, fmt.Errorf("search: %w", err)
		}
		if err := s.requireTypes(in.Kinds, "search"); err != nil {
			return nil, err
		}
		if err := s.chargeCall(); err != nil {
			return nil, s.trip(err)
		}
		rem, err := s.remainingRows()
		if err != nil {
			return nil, s.trip(err)
		}
		if in.K <= 0 || in.K > rem {
			in.K = rem
		}
		res, err := s.backend.Search(ctx, in)
		if err != nil {
			return nil, err
		}
		if err := s.chargeRows(len(res.Hits)); err != nil {
			return nil, s.trip(err)
		}
		// `pending` rides beside the hits: how many properties the drain has
		// yet to buy vectors for, so a body can tell a partial semantic index
		// from a full one. The SDKs' typed readers take `hits` alone.
		return map[string]any{"hits": res.Hits, "pending": res.Pending}, nil
	case "aggregate":
		// The aggregate read pays like a list: one call, and its rows against
		// the row budget. Every kind it reads is named and held to the
		// allowlist: the streams' kinds in filter.kinds, in the records time
		// mode the kinds whose records are the buckets, the targets of either
		// filter's referencing, and the kind of every metric it names, whose
		// record it looks up; the backend holds the kind whose records'
		// priorities rank the sources. Its own budget is lowered to the rows
		// left before it runs, so a read past the row budget is refused before
		// it takes a point, and that refusal trips.
		var q substrate.AggregateQuery
		if err := strictjson.DecodeBytes(call.Params, &q, false); err != nil {
			return nil, fmt.Errorf("aggregate: %w", err)
		}
		if err := s.requireTypes(q.Filter.Kinds, "aggregate"); err != nil {
			return nil, err
		}
		if a := q.Aggregate; a != nil && a.Bucket != nil && a.Bucket.Records != nil {
			if err := s.requireTypes(a.Bucket.Records.Filter.Kinds, "aggregate's records bucket"); err != nil {
				return nil, err
			}
		}
		named, err := q.RecordsNamed()
		if err != nil {
			return nil, fmt.Errorf("aggregate: %w", err)
		}
		if err := s.requireNamed(named, "aggregate"); err != nil {
			return nil, err
		}
		if err := s.chargeCall(); err != nil {
			return nil, s.trip(err)
		}
		rem, err := s.remainingRows()
		if err != nil {
			return nil, s.trip(err)
		}
		lowered := q.LimitRows(rem)
		res, err := s.backend.Aggregate(ctx, q)
		if errors.Is(err, ErrReadForbidden) {
			return nil, s.trip(err)
		}
		if substrate.AggregateRowsRefused(err, lowered) {
			// The read's refusal is left out: it is a ValidationError, which in
			// the trip's chain would answer the caller 422 on a field the caller
			// never sent, and its advice to raise maxBuckets cannot help, since
			// the row budget lowers it again.
			return nil, s.trip(fmt.Errorf("%w: aggregate could answer more rows than the %d left, which lowers %s to %d, so a larger value does not help; "+
				"raise permissions.reads.budgets.rows or make the read answer fewer rows", ErrReadBudget, rem, strings.Join(lowered, " and "), rem))
		}
		if err != nil {
			return nil, err
		}
		if err := s.chargeRows(len(res.Rows)); err != nil {
			return nil, s.trip(err)
		}
		return map[string]any{"result": res}, nil
	case "call":
		var in struct {
			Function string `json:"function"`
			Input    any    `json:"input"`
		}
		if err := json.Unmarshal(call.Params, &in); err != nil {
			return nil, fmt.Errorf("call: %w", err)
		}
		if in.Function == "" {
			return nil, fmt.Errorf("call: function is required")
		}
		// The allowlist is checked before the budget charges: an ungranted
		// call is a deterministic trip that decides the delivery. It is held
		// to the identity the allowlist is written in, as a read is.
		if s.backend != nil {
			in.Function = s.backend.ResolveCallable(in.Function)
		}
		if !s.callAllowed(in.Function) {
			return nil, s.trip(fmt.Errorf("%w: %s calls %s", ErrCallForbidden, s.spec.Function, in.Function))
		}
		if err := s.chargeCall(); err != nil {
			return nil, s.trip(err)
		}
		out, nested, err := s.backend.Call(ctx, in.Function, in.Input)
		// A nested run's refused lists are this run's too, at every depth:
		// a body that hands its cursor to a helper meets the helper's
		// refusal as its own.
		s.refused = append(s.refused, nested...)
		var refused *RefusedCursorError
		if errors.As(err, &refused) {
			s.refused = append(s.refused, refused.Refused...)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"output": out}, nil
	default:
		return nil, fmt.Errorf("unknown host call %q", call.Host)
	}
}

// bounded runs one read under the body's own bound, in milliseconds, where it
// gave one (host.py Records.get and Records.list). A read that outlasts it is
// told so and the body goes on. The invocation's deadline passing is the
// caller's to judge (exchange), so its error is left as it came.
func bounded(ctx context.Context, ms int64, what string, read func(context.Context) error) error {
	if ms <= 0 {
		return read(ctx)
	}
	limit := time.Duration(ms) * time.Millisecond
	readCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := read(readCtx)
	if err != nil && readCtx.Err() != nil && ctx.Err() == nil {
		return fmt.Errorf("%s was not read within %s", what, limit)
	}
	return err
}

// listParams is the `list` host call's wire shape: a substrate.Query with the
// body's bound on the read, and with `orderBy` held raw, so either spelling the
// records route takes parses here too. The shallower field shadows the embedded Query's own `orderBy` for the
// decode, which is what keeps the wire type the console mirrors untouched.
type listParams struct {
	substrate.Query
	OrderBy   json.RawMessage `json:"orderBy,omitempty"`
	TimeoutMs int64           `json:"timeoutMs"`
}

// parseListQuery decodes a `list` host call. `orderBy` takes the compact
// string ("at:desc,createdAt") as well as the array of orders, through the one
// grammar substrate.ParseOrderBy holds both doors to: the SDK forwards
// whatever a body passed as `order`, and a body that sorts the way a URL does
// was failing the whole invocation on the spelling alone.
func parseListQuery(params json.RawMessage) (substrate.Query, int64, error) {
	var p listParams
	if err := json.Unmarshal(params, &p); err != nil {
		return substrate.Query{}, 0, err
	}
	q := p.Query
	orders, err := parseHostOrderBy(p.OrderBy)
	if err != nil {
		return q, 0, err
	}
	q.OrderBy = orders
	return q, p.TimeoutMs, nil
}

// parseHostOrderBy hands ParseOrderBy the text of either spelling: a JSON
// string is unquoted first, so its escapes are honored, and an array is passed
// as written, which ParseOrderBy recognizes by its leading bracket.
func parseHostOrderBy(raw json.RawMessage) ([]substrate.Order, error) {
	spec := strings.TrimSpace(string(raw))
	if spec == "" || spec == "null" {
		return nil, nil
	}
	if spec[0] == '"' {
		if err := json.Unmarshal([]byte(spec), &spec); err != nil {
			return nil, fmt.Errorf("orderBy: %w", err)
		}
	}
	return substrate.ParseOrderBy(spec)
}

// callAllowed reports whether a function identity is in the call allowlist.
func (s *readState) callAllowed(ident string) bool {
	for _, t := range s.spec.CallTargets {
		if t == ident {
			return true
		}
	}
	return false
}

// allowed reports whether the reads allowlist covers a full type identity,
// by name or by glob (record 0080).
func (s *readState) allowed(ident string) bool {
	for _, t := range s.spec.ReadTypes {
		if vocabulary.GrantMatches(t, ident) {
			return true
		}
	}
	return false
}

// allowedLinks drops every inbound link whose source kind the allowlist does
// not cover, and answers nil rather than an empty slice so a body reads the
// same absence a kind no mapping targets gives it.
func (s *readState) allowedLinks(links []substrate.LinkedRecord) []substrate.LinkedRecord {
	var out []substrate.LinkedRecord
	for _, l := range links {
		if s.allowed(l.Kind) {
			out = append(out, l)
		}
	}
	return out
}

// requireTypes holds a list/search to the allowlist: the request must name
// kinds and every one must be declared — an unscoped read would see
// everything, so naming no kinds is itself a violation.
//
// Each name is RESOLVED first, because a kind has two spellings and a body is
// entitled to use either: `get` has always been held to the resolved kind of
// the record it found, and a list naming `task` against a capability declaring
// `samples.substrate.reamde.dev/tasks/task` is the same read, so it cannot be a different answer.
func (s *readState) requireTypes(types []string, what string) error {
	if len(types) == 0 {
		return s.trip(fmt.Errorf("%w: %s names no kinds", ErrReadForbidden, what))
	}
	for _, t := range types {
		if !s.allowed(s.resolved(t)) {
			return s.trip(fmt.Errorf("%w: %s reads %s", ErrReadForbidden, what, t))
		}
	}
	return nil
}

// requireNamed holds the kind of each record a read names beyond its kinds
// (a referencing target, a metric) to the allowlist: a reverse read reveals
// which records point at the target, and a metric read takes the metric
// record's unit. A path that is not a record path is the
// backend's to refuse by name.
//
// The record the delivery's envelope carries is exempt: the body was handed
// it, and the reverse read from it is how a body finds what it produced from
// that record before (host.observed.reconcile's stored side). A trigger fires
// a body on kinds its reads never grant, so holding that read to the
// allowlist parks every such delivery.
func (s *readState) requireNamed(named []substrate.NamedRecord, what string) error {
	for _, n := range named {
		kind, id, ok := vocabulary.SplitRecordPath(n.Path)
		if !ok {
			continue
		}
		ident := s.resolved(kind)
		if s.allowed(ident) || s.isDelivered(ident, id) {
			continue
		}
		return s.trip(fmt.Errorf("%w: %s reads %s through %s", ErrReadForbidden, what, kind, n.At))
	}
	return nil
}

// isDelivered reports whether a resolved kind and an id name the record this
// delivery's envelope carries.
func (s *readState) isDelivered(ident, id string) bool {
	return s.deliveredID != "" && id == s.deliveredID && ident == s.resolved(s.deliveredKind)
}

// deliveredRecord answers the kind and id of the record a delivery's envelope
// names: its change, which a delete keeps after the record is gone. Only the
// engine writes an envelope, so a body never names this record itself; a fire
// carries no change and a call no envelope, and both name none.
func deliveredRecord(in Input) (kind, id string) {
	change, _ := in.Envelope["change"].(map[string]any)
	kind, _ = change["kind"].(string)
	id, _ = change["id"].(string)
	if kind == "" || id == "" {
		return "", ""
	}
	return kind, id
}

// resolved asks the backend for a kind reference's identity, leaving anything
// it cannot answer for alone — an unknown kind then fails the allowlist, which
// is the same answer a body gets for one it may not read.
func (s *readState) resolved(name string) string {
	if s.backend == nil {
		return name
	}
	if ident := s.backend.ResolveKind(name); ident != "" {
		return ident
	}
	return name
}

// budgets resolves the effective call and row budgets.
func (s *readState) budgets() (calls, rows int) {
	calls, rows = s.spec.ReadCalls, s.spec.ReadRows
	if calls <= 0 {
		calls = vocabulary.DefaultReadCalls
	}
	if rows <= 0 {
		rows = vocabulary.DefaultReadRows
	}
	return calls, rows
}

// chargeCall meters one call BEFORE it executes: a call past the budget
// trips without doing any work, and a failed call is never free.
func (s *readState) chargeCall() error {
	calls, _ := s.budgets()
	s.calls++
	if s.calls > calls {
		return fmt.Errorf("%w: call %d of %d", ErrReadBudget, s.calls, calls)
	}
	return nil
}

// remainingRows is the row headroom a list/search may still return; zero
// headroom is itself a budget trip — the call could not return anything.
func (s *readState) remainingRows() (int, error) {
	_, maxRows := s.budgets()
	rem := maxRows - s.rows
	if rem <= 0 {
		return 0, fmt.Errorf("%w: %d rows of %d already read", ErrReadBudget, s.rows, maxRows)
	}
	return rem, nil
}

// chargeRows meters returned rows.
func (s *readState) chargeRows(n int) error {
	_, maxRows := s.budgets()
	s.rows += n
	if s.rows > maxRows {
		return fmt.Errorf("%w: %d rows of %d", ErrReadBudget, s.rows, maxRows)
	}
	return nil
}

// trip records the first deterministic violation.
func (s *readState) trip(err error) error {
	if s.tripped == nil {
		s.tripped = err
	}
	return err
}
