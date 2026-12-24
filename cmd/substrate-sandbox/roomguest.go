package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The guest is this program as the start command of an actor. It runs the
// commands of the worker, which reaches it through Agent Substrate's proxy.
//
// That proxy ends every connection after some minutes, so a command does not
// depend on one: the worker starts it with a request, asks for its output in
// further ones until it has all of it, and can ask for a part again.
const (
	guestProgram  = "/substrate-room"
	guestArgument = "room"
	guestServe    = "serve"
	guestVersion  = "1" // changes when a worker cannot talk to an older guest

	// The settings of a template that its guest or its worker read back. No
	// command sees them.
	guestVariable        = "SUBSTRATE_ROOM_"
	guestVersionVariable = guestVariable + "VERSION"
	guestKeyVariable     = guestVariable + "KEY"
	guestCommitVariable  = guestVariable + "COMMIT"
	guestAtVariable      = guestVariable + "PREPARED_AT"

	guestPoll    = 20 * time.Second // the longest that a question waits for an answer
	guestArrival = 5 * time.Second  // how long a question can be ahead of its command
	guestAbandon = 2 * time.Minute  // after which a command ends that nobody asks about
	guestQuiet   = time.Second      // what a service left behind may hold a command's output for

	// guestReserve is what an actor has on top of a command's memory.
	guestReserve = 256 << 20

	// roomUpgrade is the one name under which Agent Substrate's proxy passes a
	// connection on.
	roomUpgrade = "websocket"

	maxGuestRequest = 8 << 20
	maxUnread       = 4 << 20 // a command waits while this much of its output is unread
)

// roomRun starts a command. In a request it is one line of JSON, and what
// follows is the command's input. The values of Env exist nowhere else.
type roomRun struct {
	Argv    []string      `json:"argv"`
	Env     []string      `json:"env,omitempty"`
	Limit   time.Duration `json:"limit,omitempty"`
	Network bool          `json:"network,omitempty"`
}

// roomOutput is what a command printed since the chunk that was asked for.
type roomOutput struct {
	Chunks []roomChunk `json:"chunks,omitempty"`
	Done   bool        `json:"done,omitempty"`
	Code   int         `json:"code,omitempty"`
}

type roomChunk struct {
	Error bool   `json:"error,omitempty"`
	Data  []byte `json:"data"`
}

// size is what a chunk takes in memory, which for a short line is not the line.
func (c roomChunk) size() int { return len(c.Data) + 128 }

// roomDial is a connection that a command wants the worker to make.
type roomDial struct {
	ID      string `json:"id"`
	Address string `json:"address"`
}

// runRoomGuest is the command `room`. The first process of the actor does
// nothing but start the guest and collect what commands leave behind.
func runRoomGuest(args []string) error {
	if len(args) == 1 && args[0] == guestServe {
		// No signal of this process may ever reach a machine's own processes.
		if os.Getppid() != 1 {
			return errors.New("the guest runs only as the start command of an actor")
		}
		g := newRoomGuest(func() { _ = syscall.Kill(-1, syscall.SIGKILL) })
		go g.watchMemory("/proc/meminfo", 100*time.Millisecond)
		proxy, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		g.proxy = proxy.Addr().String()
		//nolint:gosec // G114: only the commands of this actor reach it, and a download has no limit.
		go func() { _ = http.Serve(proxy, http.HandlerFunc(g.forward)) }()
		srv := &http.Server{Addr: ":80", Handler: g.handler(), ReadHeaderTimeout: 10 * time.Second}
		return srv.ListenAndServe()
	}
	if len(args) != 0 || os.Getpid() != 1 {
		return errors.New("the guest runs only as the start command of an actor")
	}
	cmd := exec.Command(guestProgram, guestArgument, guestServe)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	for {
		var status syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &status, 0, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return err
		case pid == cmd.Process.Pid:
			return fmt.Errorf("the guest ended with exit code %d", status.ExitStatus())
		}
	}
}

type roomGuest struct {
	// endAll ends every process that a command started.
	endAll func()
	dir    string        // where commands run, the guest's own folder unless set
	env    []string      // what every command finds
	left   time.Duration // after which a command ends that nobody asks about
	proxy  string        // address of the proxy that a command with network gets

	mu    sync.Mutex // guards the rest
	runs  map[string]*guestRun
	calls map[string]chan net.Conn // connections that the worker is asked for
	asks  chan roomDial
}

func newRoomGuest(endAll func()) *roomGuest {
	return &roomGuest{endAll: endAll, env: guestEnvironment(os.Environ()), left: guestAbandon, runs: map[string]*guestRun{}, calls: map[string]chan net.Conn{}, asks: make(chan roomDial, 256)}
}

func (g *roomGuest) handler() http.Handler {
	mux := http.NewServeMux()
	// Agent Substrate asks this before it calls an actor ready.
	mux.HandleFunc("GET /wakeup", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /runs/{id}", g.start)
	mux.HandleFunc("GET /runs/{id}", g.output)
	mux.HandleFunc("DELETE /runs/{id}", g.end)
	mux.HandleFunc("GET /dials", g.dials)
	mux.HandleFunc("POST /dials/{id}", g.answer)
	mux.HandleFunc("DELETE /dials/{id}", g.refuse)
	return mux
}

// guestRun is a command and its output that the worker has not confirmed.
type guestRun struct {
	mu      sync.Mutex
	changed chan struct{} // closed and replaced at each change
	first   int           // the number of chunks[0]
	chunks  []roomChunk
	unread  int
	done    bool
	code    int
	pid     int
	asked   time.Time
	wrote   time.Time
}

func newGuestRun() *guestRun {
	return &guestRun{changed: make(chan struct{}), asked: time.Now(), wrote: time.Now()}
}

func (r *guestRun) signalLocked() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// add waits while too much is unread, and with it the command.
func (r *guestRun) add(c roomChunk) {
	r.mu.Lock()
	for r.unread >= maxUnread && !r.done {
		changed := r.changed
		r.mu.Unlock()
		<-changed
		r.mu.Lock()
	}
	r.chunks, r.unread, r.wrote = append(r.chunks, c), r.unread+c.size(), time.Now()
	r.signalLocked()
	r.mu.Unlock()
}

func (r *guestRun) finish(code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.done {
		r.done, r.code = true, code
		r.signalLocked()
	}
}

func (r *guestRun) ended() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done
}

// quiet tells whether nothing came for a while though there is room for it.
func (r *guestRun) quiet() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.unread < maxUnread && time.Since(r.wrote) > guestQuiet
}

func (g *roomGuest) start(w http.ResponseWriter, req *http.Request) {
	body := bufio.NewReaderSize(req.Body, 64<<10)
	var c roomRun
	raw, err := readLine(body, maxGuestRequest)
	if err != nil || json.Unmarshal(raw, &c) != nil || len(c.Argv) == 0 {
		http.Error(w, "invalid command", http.StatusBadRequest)
		return
	}
	id, run := req.PathValue("id"), newGuestRun()
	g.mu.Lock()
	if g.runs[id] != nil {
		g.mu.Unlock()
		http.Error(w, "this command ran already", http.StatusConflict)
		return
	}
	maps.DeleteFunc(g.runs, func(_ string, old *guestRun) bool { return old.ended() })
	g.runs[id] = run
	g.mu.Unlock()
	stdin := g.run(run, c)
	if stdin != nil {
		_, _ = io.Copy(stdin, body)
		_ = stdin.Close()
	}
	// A command need not read its input.
	_, _ = io.Copy(io.Discard, body)
	w.WriteHeader(http.StatusNoContent)
}

// readLine reads up to a line's end that comes within limit bytes.
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		line = append(line, part...)
		switch {
		case len(line) > limit:
			return nil, errors.New("the line is too long")
		case err == nil:
			return line, nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return nil, err
		}
	}
}

// run starts a command and answers with its input, or with nil if it does not
// start.
func (g *roomGuest) run(r *guestRun, c roomRun) io.WriteCloser {
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...) //nolint:gosec // G204: running what the worker sends is the guest's work, in an actor of its own.
	cmd.Dir, cmd.Env = g.dir, slices.Clone(g.env)
	if c.Network {
		cmd.Env = append(cmd.Env, proxyEnvironment(g.proxy)...)
	}
	cmd.Env = append(cmd.Env, c.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	failed := func(err error) io.WriteCloser {
		r.add(roomChunk{Error: true, Data: []byte(err.Error() + "\n")})
		r.finish(127)
		return nil
	}
	var files []*os.File
	closeAll := func() {
		for _, f := range files {
			_ = f.Close()
		}
	}
	for range 3 {
		read, write, err := os.Pipe()
		if err != nil {
			closeAll()
			return failed(err)
		}
		files = append(files, read, write)
	}
	stdin, stdout, stderr := files[1], files[2], files[4]
	cmd.Stdin, cmd.Stdout, cmd.Stderr = files[0], files[3], files[5]
	// One that was ended before it started does not start. One that is ended now
	// has a process to end once the lock is free.
	r.mu.Lock()
	if r.done {
		r.mu.Unlock()
		closeAll()
		return nil
	}
	err := cmd.Start()
	if err == nil {
		r.pid = cmd.Process.Pid
	}
	r.mu.Unlock()
	if err != nil {
		closeAll()
		return failed(err)
	}
	for _, given := range []*os.File{files[0], files[3], files[5]} {
		_ = given.Close()
	}

	var copies sync.WaitGroup
	for from, isError := range map[*os.File]bool{stdout: false, stderr: true} {
		copies.Go(func() {
			buf := make([]byte, 32<<10)
			for {
				n, err := from.Read(buf)
				if n > 0 {
					r.add(roomChunk{Error: isError, Data: bytes.Clone(buf[:n])})
				}
				if err != nil {
					return
				}
			}
		})
	}
	copied, ended := make(chan struct{}), make(chan struct{})
	go func() { copies.Wait(); close(copied) }()
	go g.guard(r, c.Limit, ended)
	go func() {
		err := cmd.Wait()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for open := true; open; {
			select {
			case <-copied:
				open = false
			case <-tick.C:
				if r.quiet() {
					_, _ = stdout.Close(), stderr.Close()
				}
			}
		}
		close(ended)
		_ = stdin.Close()
		code := cmd.ProcessState.ExitCode()
		if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			code = 128 + int(status.Signal())
		}
		if err != nil && code < 1 {
			code = 1
		}
		r.finish(code)
	}()
	return stdin
}

// guard ends a command at its limit, or when the worker does not ask for it
// any more.
func (g *roomGuest) guard(r *guestRun, limit time.Duration, ended <-chan struct{}) {
	var over <-chan time.Time
	if limit > 0 {
		over = time.After(limit)
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ended:
			return
		case <-over:
		case <-tick.C:
			r.mu.Lock()
			wanted := time.Since(r.asked) < g.left
			r.mu.Unlock()
			if wanted {
				continue
			}
		}
		r.finish(128 + int(syscall.SIGKILL))
		g.endAll()
		return
	}
}

func (g *roomGuest) output(w http.ResponseWriter, req *http.Request) {
	from, err := strconv.Atoi(req.URL.Query().Get("from"))
	if err != nil || from < 0 {
		http.Error(w, "invalid chunk", http.StatusBadRequest)
		return
	}
	r := g.find(req.Context(), req.PathValue("id"))
	if r == nil {
		http.Error(w, "no such command", http.StatusNotFound)
		return
	}
	wait := time.After(guestPoll)
	r.mu.Lock()
	for {
		r.asked = time.Now()
		if n := min(from-r.first, len(r.chunks)); n > 0 {
			for _, c := range r.chunks[:n] {
				r.unread -= c.size()
			}
			r.chunks, r.first = slices.Delete(r.chunks, 0, n), r.first+n
			r.signalLocked()
		}
		if from < r.first {
			r.mu.Unlock()
			http.Error(w, "this output was confirmed", http.StatusGone)
			return
		}
		if len(r.chunks) > 0 || r.done {
			break
		}
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-changed:
			r.mu.Lock()
			continue
		case <-wait:
		case <-req.Context().Done():
		}
		r.mu.Lock()
		break
	}
	out := roomOutput{Chunks: slices.Clone(r.chunks), Done: r.done, Code: r.code}
	r.mu.Unlock()
	writeJSON(w, out)
}

// find waits a moment for a command whose request is still on its way.
func (g *roomGuest) find(ctx context.Context, id string) *guestRun {
	for until := time.Now().Add(guestArrival); ; {
		g.mu.Lock()
		r := g.runs[id]
		g.mu.Unlock()
		if r != nil || time.Now().After(until) || ctx.Err() != nil {
			return r
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// end also holds for a command whose request is still on its way.
func (g *roomGuest) end(w http.ResponseWriter, req *http.Request) {
	id := req.PathValue("id")
	g.mu.Lock()
	r := g.runs[id]
	known := r != nil
	if !known {
		r = newGuestRun()
		g.runs[id] = r
	}
	g.mu.Unlock()
	r.finish(128 + int(syscall.SIGKILL))
	if known {
		g.endAll()
	}
	w.WriteHeader(http.StatusNoContent)
}

// watchMemory ends the commands before they use up the actor's memory. Agent
// Substrate would end the whole actor, and its files would be lost.
func (g *roomGuest) watchMemory(file string, every time.Duration) {
	for range time.Tick(every) {
		total, available, ok := readMemory(file)
		if !ok || available >= guestReserve/2 || total <= guestReserve {
			continue
		}
		g.mu.Lock()
		runs := slices.Collect(maps.Values(g.runs))
		g.mu.Unlock()
		for _, r := range runs {
			r.finish(128 + int(syscall.SIGKILL))
		}
		g.endAll()
	}
}

func readMemory(file string) (total, available uint64, ok bool) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return 0, 0, false
	}
	found := 0
	for line := range strings.Lines(string(raw)) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, err := strconv.ParseUint(f[1], 10, 54)
		if err != nil {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total, found = n<<10, found+1
		case "MemAvailable:":
			available, found = n<<10, found+1
		}
	}
	return total, available, found == 2
}

// guestEnvironment is what a command finds: the image's own variables, and the
// home folder that the image gives its user.
func guestEnvironment(own []string) []string {
	env := slices.DeleteFunc(slices.Clone(own), func(pair string) bool { return strings.HasPrefix(pair, guestVariable) })
	if !slices.ContainsFunc(env, func(pair string) bool { return strings.HasPrefix(pair, "HOME=") }) {
		if u, err := user.Current(); err == nil && u.HomeDir != "" {
			env = append(env, "HOME="+u.HomeDir)
		}
	}
	return env
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("an answer did not arrive", "error", err)
	}
}

// An actor has no network. A command that may have one gets a proxy, whose
// connections the worker makes: it knows which addresses are public, which the
// cluster's own gateway does not check.

func proxyEnvironment(address string) []string {
	var env []string
	for name, value := range map[string]string{
		"HTTP_PROXY": "http://" + address, "HTTPS_PROXY": "http://" + address, "NO_PROXY": "localhost,127.0.0.1,::1",
	} {
		env = append(env, name+"="+value, strings.ToLower(name)+"="+value)
	}
	// Node reads the others only if this is set.
	return append(env, "NODE_USE_ENV_PROXY=1")
}

func (g *roomGuest) forward(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodConnect {
		if req.URL.Scheme != "http" || req.URL.Host == "" {
			http.Error(w, "this is a proxy", http.StatusBadRequest)
			return
		}
		proxy := httputil.ReverseProxy{
			Rewrite:       func(*httputil.ProxyRequest) {},
			FlushInterval: -1,
			Transport: &http.Transport{
				Proxy:             func(*http.Request) (*url.URL, error) { return nil, nil }, //nolint:nilnil // The type's way to say none.
				DisableKeepAlives: true,
				DialContext:       func(ctx context.Context, _, address string) (net.Conn, error) { return g.dial(ctx, address) },
			},
		}
		proxy.ServeHTTP(w, req)
		return
	}
	far, err := g.dial(req.Context(), req.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer far.Close()
	near, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer near.Close()
	if _, err := io.WriteString(near, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	join(near, buffered, far)
}

// join copies both ways until the far side is done. What the near side sent
// last may still get an answer, for a while.
func join(near io.Writer, fromNear io.Reader, far io.ReadWriteCloser) {
	go func() {
		_, _ = io.Copy(far, fromNear)
		if c, ok := far.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		}
		time.AfterFunc(time.Minute, func() { _ = far.Close() })
	}()
	_, _ = io.Copy(near, far)
}

func (g *roomGuest) dial(ctx context.Context, address string) (net.Conn, error) {
	call := roomDial{ID: rand.Text(), Address: address}
	arrived := make(chan net.Conn, 1)
	g.mu.Lock()
	g.calls[call.ID] = arrived
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.calls, call.ID)
		g.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	select {
	case g.asks <- call:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case c := <-arrived:
		if c == nil {
			return nil, errors.New("only public addresses can be reached from here, and this one could not")
		}
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *roomGuest) dials(w http.ResponseWriter, req *http.Request) {
	var out []roomDial
	select {
	case call := <-g.asks:
		out = append(out, call)
		for more := true; more; {
			select {
			case call := <-g.asks:
				out = append(out, call)
			default:
				more = false
			}
		}
	case <-time.After(guestPoll):
	case <-req.Context().Done():
	}
	writeJSON(w, out)
}

func (g *roomGuest) take(id string) chan net.Conn {
	g.mu.Lock()
	defer g.mu.Unlock()
	call := g.calls[id]
	delete(g.calls, id)
	return call
}

// answer turns the worker's request into the connection that a command waits
// for. The proxy on the way lets such a request through only by this name.
func (g *roomGuest) answer(w http.ResponseWriter, req *http.Request) {
	call := g.take(req.PathValue("id"))
	if call == nil {
		http.Error(w, "nobody waits for this connection", http.StatusNotFound)
		return
	}
	conn, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		call <- nil
		return
	}
	if _, err := io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+roomUpgrade+"\r\n\r\n"); err != nil {
		_ = conn.Close()
		call <- nil
		return
	}
	call <- &bufferedConn{Conn: conn, from: buffered.Reader}
}

func (g *roomGuest) refuse(w http.ResponseWriter, req *http.Request) {
	if call := g.take(req.PathValue("id")); call != nil {
		call <- nil
	}
	w.WriteHeader(http.StatusNoContent)
}

// bufferedConn reads first what the HTTP server had read already.
type bufferedConn struct {
	net.Conn
	from *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.from.Read(p) }
