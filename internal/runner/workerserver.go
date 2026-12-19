package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/geoah/substrate/internal/sandbox"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/internal/workerlimits"
)

// The socket mount is the only shared path. It is unique to this repository
// and is absent from every child filesystem policy, including uv's.
const workerPath = "/run/substrate/worker.sock"

// CheckWorker probes a worker from inside its own container.
func CheckWorker(ctx context.Context, repository string) error {
	s, err := openWorker(ctx, workerPath, workerRequest{Op: "check", Repository: repository}, 2*time.Second)
	if err == nil {
		s.close()
	}
	return err
}

// An offline worker has only loopback. On a routed network the operator
// must identify the deployment's publicly addressed services as well.
func checkWorkerNetwork() error {
	deny, err := sandbox.WorkerEgressDeny()
	if err != nil || len(deny) > 0 {
		return err
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback == 0 {
			return errors.New("networked worker needs SUBSTRATE_WORKER_EGRESS_DENY for public infrastructure")
		}
	}
	return nil
}

// ServeWorker accepts work for one immutable repository id for the life of
// the container. No setting of SUBSTRATE_SANDBOX relaxes this path.
func ServeWorker(repository string) error {
	if !vocabulary.ValidRepositoryID(repository) {
		return errors.New("worker needs a repository id")
	}
	if err := workerlimits.Check(); err != nil {
		return err
	}
	if err := checkWorkerNetwork(); err != nil {
		return err
	}
	routes, err := parseWorkerRoutes(os.Getenv("SUBSTRATE_WORKER_ROUTES"))
	if err != nil {
		return err
	}
	r := &Runner{worker: true, routes: routes, sandbox: sandbox.New(sandbox.ModeEnforce)}
	if report := r.sandbox.Report(); report.Degraded(sandbox.ModeEnforce) || !report.SignalScope() {
		return fmt.Errorf("worker needs enforced confinement with signal scoping: %s", report)
	}
	if _, err := pythonInterpreter(context.Background()); err != nil {
		return err
	}
	if _, err := exec.LookPath("uv"); err != nil {
		return err
	}
	// A restart may reclaim a stale socket, never an active worker's.
	dir, err := os.Open(filepath.Dir(workerPath))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("worker socket directory already in use: %w", err)
	}
	// A stopped container leaves its socket on the private volume.
	if info, err := os.Lstat(workerPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("worker socket path occupied")
		}
		if err := os.Remove(workerPath); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	ln, err := net.Listen("unix", workerPath)
	if err != nil {
		return err
	}
	defer ln.Close()
	if err := os.Chmod(workerPath, 0o600); err != nil {
		return err
	}
	slog.Info("function worker listening", "repository", repository, "protocol", ProtocolVersion)
	s := &workerServer{runner: r, repository: repository, installs: make(map[string]*installation)}
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go s.handle(c)
	}
}

type workerServer struct {
	runner     *Runner
	repository string

	mu       sync.Mutex
	installs map[string]*installation
}

// One cold resolve per installation. Concurrent invocations share only the
// resulting read-only files, never a writable working directory or process.
type installation struct {
	ready   chan struct{}
	files   *pythonFiles
	err     error
	users   int
	retired bool
}

func (s *workerServer) acquire(ctx context.Context, spec Spec) (*pythonFiles, func(), error) {
	id := spec.workID()
	s.mu.Lock()
	i := s.installs[id]
	first := i == nil
	if first {
		i = &installation{ready: make(chan struct{})}
		s.installs[id] = i
	}
	i.users++
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		i.users--
		if i.users == 0 && (i.retired || i.err != nil) {
			s.remove(id)
		}
	}
	if first {
		i.files, i.err = s.runner.preparePython(ctx, spec)
		close(i.ready)
	}
	select {
	case <-ctx.Done():
		return nil, release, ctx.Err()
	case <-i.ready:
		return i.files, release, i.err
	}
}

// Called with mu held so a new installation cannot reuse the paths partway
// through removal. No directory name comes from the reconcile request.
func (s *workerServer) remove(id string) {
	delete(s.installs, id)
	base, err := s.runner.pyDir()
	if err != nil {
		slog.Warn("worker cache unavailable", "error", err)
		return
	}
	for _, path := range []string{id, id + "-uv"} {
		if err := os.RemoveAll(filepath.Join(base, path)); err != nil {
			slog.Warn("worker cache removal failed", "error", err)
		}
	}
}

func (s *workerServer) reconcile(keep []string) {
	live := make(map[string]bool, len(keep))
	for _, id := range keep {
		live[id] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, i := range s.installs {
		i.retired = !live[id]
		if i.retired && i.users == 0 {
			s.remove(id)
		}
	}
}

func (s *workerServer) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(registerTimeout))
	out := json.NewEncoder(c)
	if out.Encode(workerHello{1, ProtocolVersion, s.repository}) != nil {
		return
	}
	sc := bufio.NewScanner(c)
	// A request may carry the source and every module of a 32 MiB bundle.
	sc.Buffer(nil, 64<<20)
	var q workerRequest
	if !sc.Scan() || json.Unmarshal(sc.Bytes(), &q) != nil || q.Repository != s.repository {
		return
	}
	switch q.Op {
	case "check":
		// A live listener can still be unable to launch a confined body.
		s.run(c, Spec{
			Repository: s.repository, Function: "health", Runtime: vocabulary.RuntimePython,
			Source: "def main(input, host): return {}",
		}, false)
	case "reconcile":
		s.reconcile(q.Keep)
		_ = out.Encode(workerAck{Ready: true})
	case "warm", "invoke":
		if q.TimeoutMs < 0 || q.TimeoutMs > int(vocabulary.MaxRunTimeout/time.Millisecond) {
			return
		}
		for name := range q.Modules {
			if !filepath.IsLocal(name) || name != filepath.Base(name) {
				return
			}
		}
		s.run(c, q.spec(), q.Op == "invoke")
	}
}

func (s *workerServer) run(c net.Conn, spec Spec, invoke bool) {
	// Start watching for disconnect during preparation too. The API waits
	// for ready before sending any input. A canceled resolve must not linger
	// for the whole provisioning allowance.
	ctx, cancel := context.WithTimeout(context.Background(), registerBound(spec)+spec.timeout())
	defer cancel()
	until, _ := ctx.Deadline()
	_ = c.SetDeadline(until)
	// Read whole frames independently of writes to the child's pipe.
	// A child that stops reading cannot hide the server's disconnect.
	input := make(chan []byte, 1)
	go func() {
		defer cancel()
		sc := bufio.NewScanner(c)
		sc.Buffer(nil, 64<<20)
		for sc.Scan() {
			select {
			case input <- append(bytes.Clone(sc.Bytes()), '\n'):
			case <-ctx.Done():
				return
			}
		}
	}()

	out := json.NewEncoder(c)
	fail := func(err error) { _ = out.Encode(workerAck{Error: err.Error()}) }
	files, release, err := s.acquire(ctx, spec)
	defer release()
	if err != nil {
		fail(err)
		return
	}
	dir, err := os.MkdirTemp("", "invocation-")
	if err != nil {
		fail(err)
		return
	}
	defer func() {
		if err := removeScriptWork(dir); err != nil {
			slog.Warn("worker scratch removal failed", "error", err)
		}
	}()
	p, err := s.runner.launchPython(ctx, spec, files, dir, dir)
	if err != nil {
		fail(err)
		return
	}
	defer p.kill()
	// The initial write can block before the register roundtrip starts
	// reading. Keep the kill independent of all protocol I/O.
	stop := context.AfterFunc(ctx, p.kill)
	defer stop()
	if err := p.registerPython(ctx, spec); err != nil {
		fail(err)
		return
	}
	if out.Encode(workerAck{Ready: true}) != nil || !invoke {
		return
	}

	// Relay the original protocol verbatim. The worker has no read backend.
	// Closing the socket on completion, revocation or timeout kills the
	// interpreter and its whole group, including background descendants.
	deadline := time.Now().Add(spec.timeout())
	_ = c.SetDeadline(deadline)
	timer := time.AfterFunc(spec.timeout(), cancel)
	defer timer.Stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case line := <-input:
				if _, err := p.stdin.Write(line); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.dead:
			return
		case line := <-p.lines:
			if _, err := c.Write(append(line, '\n')); err != nil {
				return
			}
		}
	}
}
