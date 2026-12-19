package runner

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/geoah/substrate/internal/vocabulary"
)

// Worker is the API end of a collection of private Unix sockets. Only the
// server opens connections. No worker gets a token, a callback URL, or a way
// to choose the dataset or grants behind the other end of a connection.
type Worker struct {
	Directory string

	mu     sync.Mutex
	active map[string]map[*workerLease]struct{}
}

type workerLease struct {
	spec   Spec
	cancel context.CancelCauseFunc
}

const workerSocket = "worker.sock"

// The worker identifies itself BEFORE the server sends even source. The
// operator mounts only this repository's socket directory in the worker.
// The mount authenticates the peer. This greeting catches miswiring.
type workerHello struct {
	Version    int
	Protocol   int
	Repository string
}

// workerRequest contains no invocation data or backend authority. The
// original child protocol starts only after successful registration.
type workerRequest struct {
	Op         string
	Repository string
	Function   string
	Source     string
	Modules    map[string]string
	Network    []string
	TimeoutMs  int
	Beeper     bool
	Keep       []string
}

func (q workerRequest) spec() Spec {
	return Spec{
		Repository: q.Repository, Function: q.Function, Runtime: vocabulary.RuntimePython,
		Source: q.Source, Modules: q.Modules, Network: q.Network, TimeoutMs: q.TimeoutMs,
		// Every worker installation keys on the entire list of hosts.
		Outside: true, Beeper: q.Beeper,
	}
}

func workerBody(op string, s Spec) workerRequest {
	return workerRequest{
		Op: op, Repository: s.Repository, Function: s.Function, Source: s.Source,
		Modules: s.Modules, Network: s.Network, TimeoutMs: s.TimeoutMs, Beeper: s.Beeper,
	}
}

type workerAck struct {
	Ready bool
	Error string
}

type workerStream struct {
	net.Conn
	sc   *bufio.Scanner
	stop func() bool
}

func (s *workerStream) close() {
	s.stop()
	_ = s.Close()
}

func (s *workerStream) next() ([]byte, error) {
	if s.sc.Scan() {
		return s.sc.Bytes(), nil
	}
	if err := s.sc.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}

func (s *workerStream) read(v any) error {
	b, err := s.next()
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// A peer can queue another frame while the first waits for a host reply.
// Bound read-ahead to one frame and check for hangup even when backpressure
// prevents reading to EOF.
func (s *workerStream) deliver(ctx context.Context, lines chan<- []byte, line []byte) error {
	select {
	case lines <- line:
		return nil
	default:
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case lines <- line:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			raw, err := s.Conn.(*net.UnixConn).SyscallConn()
			if err != nil {
				return err
			}
			var hungup bool
			err = raw.Control(func(fd uintptr) {
				fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
				n, _ := unix.Poll(fds, 0)
				hungup = n > 0 && fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0
			})
			if err != nil || hungup {
				return io.ErrUnexpectedEOF
			}
		}
	}
}

// A lost worker is retryable. Only failures before sending the invoke frame
// can assert that an operator-paid body never got its input.
func workerFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return fmt.Errorf("runner: function worker: %w: %w", ErrTemporary, err)
}

func openWorker(ctx context.Context, path string, q workerRequest, bound time.Duration) (*workerStream, error) {
	until := time.Now().Add(bound)
	dialer := net.Dialer{Deadline: until}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, workerFailure(ctx, err)
	}
	stream := &workerStream{Conn: conn, sc: bufio.NewScanner(conn)}
	stream.sc.Buffer(nil, maxScanBytes)
	stream.stop = context.AfterFunc(ctx, func() { _ = conn.Close() })
	ok := false
	defer func() {
		if !ok {
			stream.close()
		}
	}()
	if err := conn.SetDeadline(until); err != nil {
		return nil, workerFailure(ctx, err)
	}
	var hello workerHello
	if err := stream.read(&hello); err != nil {
		return nil, workerFailure(ctx, err)
	}
	if hello != (workerHello{1, ProtocolVersion, q.Repository}) {
		return nil, workerFailure(ctx, errors.New("wrong repository or protocol"))
	}
	if err := json.NewEncoder(conn).Encode(q); err != nil {
		return nil, workerFailure(ctx, err)
	}
	var ack workerAck
	if err := stream.read(&ack); err != nil {
		return nil, workerFailure(ctx, err)
	}
	if !ack.Ready {
		return nil, fmt.Errorf("runner: worker preparation: %s", ack.Error)
	}
	ok = true
	return stream, nil
}

func (w *Worker) open(ctx context.Context, q workerRequest, bound time.Duration) (*workerStream, error) {
	if !filepath.IsAbs(w.Directory) || !vocabulary.ValidRepositoryID(q.Repository) {
		return nil, errors.New("runner: invalid worker directory or repository id")
	}
	return openWorker(ctx, filepath.Join(w.Directory, q.Repository, workerSocket), q, bound)
}

// Check verifies routing, worker readiness and protocol compatibility.
func (w *Worker) Check(ctx context.Context, repository string) error {
	return w.control(ctx, workerRequest{Op: "check", Repository: repository})
}

func (w *Worker) control(ctx context.Context, q workerRequest) error {
	s, err := w.open(ctx, q, 2*time.Second)
	if err == nil {
		s.close()
	}
	return err
}

func (w *Worker) prepare(ctx context.Context, op string, spec Spec) (*workerStream, error) {
	if spec.Refusal != nil {
		return nil, spec.Refusal
	}
	if spec.Runtime != vocabulary.RuntimePython {
		return nil, fmt.Errorf("runner: unknown runtime %q", spec.Runtime)
	}
	return w.open(ctx, workerBody(op, spec), registerBound(spec))
}

// Warm verifies imports and prepares wheels in the repository's own cgroup.
func (w *Worker) Warm(ctx context.Context, spec Spec) error {
	s, err := w.prepare(ctx, "warm", spec)
	if err == nil {
		s.close()
	}
	return err
}

// Invoke binds one connection to one invocation. Backend calls, logs,
// refusal tracking, deadlines and effect decoding all stay on the API side.
func (w *Worker) Invoke(ctx context.Context, spec Spec, in Input, backend Backend) (*Result, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	lease := &workerLease{spec, cancel}
	w.mu.Lock()
	if w.active == nil {
		w.active = make(map[string]map[*workerLease]struct{})
	}
	active := w.active[spec.Repository]
	if active == nil {
		active = make(map[*workerLease]struct{})
		w.active[spec.Repository] = active
	}
	// Bound open streams on the API side too. Allow two full 16-deep call
	// chains. Waiting for a slot here would deadlock nested invocations.
	if len(active) >= 32 {
		w.mu.Unlock()
		cancel(nil)
		return nil, notStarted(fmt.Errorf("%w: repository function worker is busy", ErrTemporary))
	}
	active[lease] = struct{}{}
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(active, lease)
		if len(active) == 0 {
			delete(w.active, spec.Repository)
		}
		w.mu.Unlock()
		cancel(nil)
	}()

	// A publish between the engine's lookup and installing the lease would
	// otherwise miss the invocation when it revokes the old grant.
	if checker, ok := backend.(interface{ CheckWorkerGrant(Spec) error }); ok {
		if err := checker.CheckWorkerGrant(spec); err != nil {
			return nil, notStarted(err)
		}
	}
	s, err := w.prepare(ctx, "invoke", spec)
	if err != nil {
		return nil, notStarted(err)
	}
	defer s.close()
	if ctx.Err() != nil {
		return nil, notStarted(context.Cause(ctx))
	}
	timeout := spec.timeout()
	own := allowance{timeout: timeout, until: time.Now().Add(timeout)}
	ictx, stop := context.WithDeadline(ctx, own.until)
	defer stop()
	if err := s.SetDeadline(own.until); err != nil {
		return nil, notStarted(workerFailure(ctx, err))
	}
	if spec.ReadCalls > 0 || spec.ReadRows > 0 {
		in.Budgets = &Budgets{Calls: spec.ReadCalls, Rows: spec.ReadRows}
	}
	state := &readState{spec: spec, backend: backend}
	state.deliveredKind, state.deliveredID = deliveredRecord(in)
	// A line queued by module initialization cannot answer a future request.
	var nonce [8]byte
	rand.Read(nonce[:])
	reqID := binary.BigEndian.Uint64(nonce[:])
	f := frame{Op: "invoke", ReqID: reqID, ID: workerBody("", spec).spec().Key(), Input: &in}
	if err := json.NewEncoder(s).Encode(f); err != nil {
		return nil, own.ended(workerFailure(ctx, err))
	}
	// Keep watching the socket while a host call is in progress. Worker
	// death cancels reads and nested calls through the same context.
	streamCtx, disconnect := context.WithCancelCause(ictx)
	defer disconnect(nil)
	lines := make(chan []byte)
	go func() {
		for {
			line, err := s.next()
			if err != nil {
				disconnect(workerFailure(ctx, err))
				return
			}
			if err := s.deliver(streamCtx, lines, slices.Clone(line)); err != nil {
				disconnect(workerFailure(ctx, err))
				return
			}
		}
	}()
	// Even malformed or unknown host requests count against the stream.
	// Leave room for the SDK's log lines, a budget trip, and the result.
	calls, _ := state.budgets()
	remaining := calls + 203
	next := func() ([]byte, error) {
		select {
		case line := <-lines:
			remaining--
			if remaining < 0 {
				return nil, ErrReadBudget
			}
			return line, nil
		case <-streamCtx.Done():
			return nil, context.Cause(streamCtx)
		}
	}
	resp, err := state.receive(streamCtx, reqID, next, s)
	var netErr net.Error
	if streamCtx.Err() != nil {
		err = context.Cause(streamCtx)
	} else if errors.As(err, &netErr) || errors.Is(err, net.ErrClosed) {
		err = workerFailure(ctx, err)
	}
	return state.result(resp, own.ended(err))
}

func (l *workerLease) current(s Spec) bool {
	old := l.spec
	return s.Refusal == nil && s.Grant == old.Grant && s.Key() == old.Key() && s.TimeoutMs == old.TimeoutMs &&
		s.ReadCalls == old.ReadCalls && s.ReadRows == old.ReadRows &&
		slices.Equal(s.Network, old.Network) && slices.Equal(s.ReadTypes, old.ReadTypes) &&
		slices.Equal(s.CallTargets, old.CallTargets)
}

// Reconcile cuts off retired grants on the server even when the worker is
// unreachable. Worker-side retirement merely reclaims cached files.
func (w *Worker) Reconcile(ctx context.Context, repository string, live []Spec) {
	q := workerRequest{Op: "reconcile", Repository: repository}
	byName := make(map[string]Spec, len(live))
	for _, spec := range live {
		if spec.Repository == repository && spec.Refusal == nil {
			byName[spec.Function] = spec
			q.Keep = append(q.Keep, workerBody("", spec).spec().workID())
		}
	}
	// A grant comparison can hash megabytes of modules. Keep it and
	// cancellation outside the lock shared by unrelated repositories.
	// Calls registered later check the published grant before dialing.
	w.mu.Lock()
	leases := slices.Collect(maps.Keys(w.active[repository]))
	w.mu.Unlock()
	for _, l := range leases {
		if !l.current(byName[l.spec.Function]) {
			l.cancel(ErrRetired)
		}
	}
	if err := w.control(ctx, q); err != nil {
		slog.Warn("function worker cache reconciliation failed", "repository", repository, "error", err)
	}
}
