package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/machinelink"
)

// startWait is how long the agent's socket waits for the environments that were
// there before. Docker may not answer.
const startWait = 2 * time.Second

// The agent keeps the environments that a Substrate server asks for ready on
// this machine. The server reaches it over a channel that is authenticated
// already, a Unix socket that only this user can open or a connection that the
// agent made with its own token.

const agentUsage = "use `substrate-sandbox agent --state DIR` with --socket PATH, or with --connect URL and --token-file FILE"

// maxTokenFile is more than any token of a machine has.
const maxTokenFile = 4 << 10

// runAgent is the command `agent`. It returns when a signal ends it.
func runAgent(args []string) error {
	flags := flag.NewFlagSet("agent", flag.ContinueOnError)
	state := flags.String("state", "", "folder for the environments, their drafts and their repositories")
	socket := flags.String("socket", "", "Unix socket to serve on")
	server := flags.String("connect", "", "address of the server to connect to")
	tokenFile := flags.String("token-file", "", "file with the token for --connect")
	proxy := flags.String("stdio-proxy", "", "Unix socket of a running agent to join to the standard streams, for the server")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *proxy != "" {
		if flags.NFlag() != 1 || flags.NArg() != 0 {
			return errors.New("--stdio-proxy goes with nothing else")
		}
		return machinelink.ProxyStdio(context.Background(), *proxy, os.Stdin, os.Stdout)
	}
	if flags.NArg() != 0 || *state == "" || (*socket == "") == (*server == "") || (*server == "") != (*tokenFile == "") {
		return errors.New(agentUsage)
	}
	if os.Geteuid() == 0 {
		return errors.New("run the agent as an ordinary user, not as root")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := newAgent(*state)
	if err != nil {
		return err
	}
	defer a.close()
	a.start()
	if *server != "" {
		return connectAgent(ctx, *server, *tokenFile, a.handler())
	}
	return serveSocket(ctx, *socket, a.handler())
}

// connectAgent keeps a connection to the server open and serves the handler on
// it until ctx ends or the server refuses the token.
func connectAgent(ctx context.Context, server, tokenFile string, handler http.Handler) error {
	file, err := os.Open(tokenFile)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxTokenFile))
	_ = file.Close()
	if err != nil {
		return err
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return fmt.Errorf("%s holds no token", tokenFile)
	}
	return machinelink.Connect(ctx, server, token, handler)
}

func serveSocket(ctx context.Context, path string, handler http.Handler) error {
	listener, err := listenPrivately(ctx, path)
	if err != nil {
		return err
	}
	srv := machinelink.NewServer(handler)
	srv.MaxHeaderBytes = maxAgentHeader
	defer os.Remove(path)
	end := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer end()
	slog.Info("the agent is ready", "socket", path)
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// listenPrivately opens a Unix socket that only this user can open. It takes
// the place of a socket that nobody listens on.
func listenPrivately(ctx context.Context, path string) (net.Listener, error) {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode().Type() != fs.ModeSocket {
			return nil, fmt.Errorf("%s is there already and is no socket", path)
		}
		if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", path); err == nil {
			_ = c.Close()
			return nil, fmt.Errorf("another program listens on %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// Nobody else may reach the socket before it has its permissions, so it is
	// made in a folder that only this user can enter.
	dir, err := os.MkdirTemp(filepath.Dir(path), ".agent-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	made := filepath.Join(dir, "s")
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", made)
	if err != nil {
		return nil, err
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := errors.Join(os.Chmod(made, 0o600), os.Rename(made, path)); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

type agent struct {
	dir  string // holds a folder for each environment
	lock *os.File
	ctx  context.Context
	stop context.CancelFunc
	// bearer is what the agent's own handler passes on to an environment's
	// tools, which ask for one.
	bearer    string
	images    *machineImages
	network   *machineNetwork
	preparing chan struct{} // the one preparation that runs at a time

	docker dockerCLI
	every  time.Duration                  // between two looks at an environment
	remote func(repository string) string // where a repository is fetched from
	tune   func(*workspaceStore)          // a test's hold on each new store
	tools  clusterTools

	mu           sync.Mutex
	environments map[string]*hosted
	turns        map[string]*sync.Mutex
	clusters     map[string]*clusterFacts // by the name of a kubeconfig's context
	space        string                   // the agent's own atespace, once it has a name
	work         sync.WaitGroup
	used         sharedRoom // by the commands in containers and on the machine itself
	size         struct {
		sync.Mutex
		asked      time.Time
		processors int // none until Docker answered
		memory     uint64
	}
}

// newAgent takes the state folder for itself. No two agents share one.
func newAgent(state string) (*agent, error) {
	state, err := filepath.Abs(state)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(state, "environments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(state, 0o700); err != nil {
		return nil, err
	}
	// The names of containers and images come from the path.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(state, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("another agent uses %s", state)
	}
	a := &agent{
		dir: dir, lock: lock, bearer: rand.Text() + rand.Text(), docker: runDocker, every: time.Minute, remote: checkoutURL,
		environments: map[string]*hosted{}, turns: map[string]*sync.Mutex{},
		clusters: map[string]*clusterFacts{}, tools: defaultClusterTools(),
	}
	a.ctx, a.stop = context.WithCancel(context.Background())
	owner, docker := digest([]byte(dir))[:12], func() dockerCLI { return a.docker }
	a.network = &machineNetwork{owner: owner, docker: docker, route: routePacketSize}
	a.images = &machineImages{recipe: defaultRecipe(), owner: owner, docker: docker, bridge: a.network.name, turn: make(chan struct{}, 1)}
	a.preparing = make(chan struct{}, 1)
	return a, nil
}

// start offers the environments that an earlier run of the agent had.
func (a *agent) start() {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		slog.Error("cannot read the environments", "error", err)
		return
	}
	var hosts []*hosted
	for _, entry := range entries {
		dir := filepath.Join(a.dir, entry.Name())
		raw, err := os.ReadFile(filepath.Join(dir, environmentFile))
		if errors.Is(err, fs.ErrNotExist) {
			if n, err := openDrafts(filepath.Join(dir, tasksFolder), time.Now()); err != nil || n > 0 {
				slog.Error("an environment has drafts but no settings, the server has to send it again", "folder", entry.Name(), "drafts", n)
				continue
			}
			// Its removal was cut off.
			_ = os.RemoveAll(dir)
			continue
		}
		var saved savedEnvironment
		if err == nil {
			err = json.Unmarshal(raw, &saved)
		}
		if err != nil || environmentFolder(saved.ID) != entry.Name() || validateEnvironment(saved.Environment) != nil {
			slog.Error("cannot read an environment, the server has to send it again", "folder", entry.Name(), "error", err)
			continue
		}
		h := a.host(saved, given{})
		h.resumed, h.bare = true, false // Nobody said yet whether a token reads it.
		hosts = append(hosts, h)
	}
	// Whatever does not answer, the server has to reach the agent to read so.
	var begun sync.WaitGroup
	for _, h := range hosts {
		begun.Add(1)
		h.work.Go(func() {
			defer begun.Done()
			h.begin()
		})
	}
	all := make(chan struct{})
	go func() {
		begun.Wait()
		close(all)
	}()
	select {
	case <-all:
	case <-time.After(startWait):
	}
	a.work.Go(func() { a.tidyImages(a.ctx) })
}

// host puts an environment on the list. Its begin is next.
func (a *agent) host(saved savedEnvironment, g given) *hosted {
	h := newHosted(a, saved, g)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.environments[saved.ID] = h
	return h
}

func (a *agent) get(id string) *hosted {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.environments[id]
}

func (a *agent) all() []*hosted {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]*hosted, 0, len(a.environments))
	for _, id := range slices.Sorted(maps.Keys(a.environments)) {
		out = append(out, a.environments[id])
	}
	return out
}

// turn admits one change of an environment at a time.
func (a *agent) turn(id string) (done func()) {
	a.mu.Lock()
	t := a.turns[id]
	if t == nil {
		t = &sync.Mutex{}
		a.turns[id] = t
	}
	a.mu.Unlock()
	t.Lock()
	return t.Unlock
}

// remove takes an environment away. With onlyEmpty it leaves one with open
// drafts as it is and says how many there are.
func (a *agent) remove(ctx context.Context, h *hosted, onlyEmpty bool) (drafts int, err error) {
	if drafts, err = h.remove(ctx, onlyEmpty); err != nil || drafts != 0 {
		return drafts, err
	}
	a.mu.Lock()
	delete(a.environments, h.id)
	a.mu.Unlock()
	if onHost(h.want()) {
		// Docker has no part in this removal, and may not answer.
		a.work.Go(func() { a.tidyImages(a.ctx) })
	} else {
		a.tidyImages(ctx)
	}
	return 0, nil
}

// tidyImages removes the images that the agent made for environments that are
// gone or changed. The default one stays while an environment names none.
func (a *agent) tidyImages(ctx context.Context) {
	if !slices.ContainsFunc(a.all(), func(h *hosted) bool { return !onHost(h.want()) }) {
		defer a.network.remove(ctx)
	}
	current := defaultImagePrefix + a.images.recipe[:32]
	a.images.tidy(ctx, func(tag, id string) bool {
		return slices.ContainsFunc(a.all(), func(h *hosted) bool {
			e := h.want()
			return h.uses(id) || tag == current && !onHost(e) && e.Image == ""
		})
	})
}

// close ends what runs. Drafts stay, and go on with the next start.
func (a *agent) close() {
	a.stop()
	var all sync.WaitGroup
	for _, h := range a.all() {
		all.Go(h.end)
	}
	all.Wait()
	a.work.Wait()
	// A process that was started a moment ago may hold the file open too.
	_ = syscall.Flock(int(a.lock.Fd()), syscall.LOCK_UN)
	_ = a.lock.Close()
}

// environmentFolder is the name of an environment's folder. An id can hold
// characters that a folder cannot, and some file systems do not tell upper
// from lower case.
func environmentFolder(id string) string {
	if len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.'
	}) {
		return id
	}
	return "_" + digest([]byte(id))[:32]
}

// limits are the processors and the memory of a command. An environment
// never gets more than there is, and half of it where it does not say. In
// Agent Substrate that is what one worker has.
func (a *agent) limits(ctx context.Context, e machine.Environment) (cpus, memory string) {
	processors, total := machineSize()
	if onHost(e) {
		return sharedLimits(e, float64(processors), total)
	}
	if inCluster(e) {
		if n, size := a.clusterSize(ctx, e); n != 0 {
			return sharedLimits(e, n, size)
		}
	}
	processors, total = a.containerSize(ctx)
	return sharedLimits(e, float64(processors), total)
}

// places is what an environment may run at once: one command always, and more as
// long as the machine has room for them beside everything that runs there, by
// the limits of each.
func (a *agent) places(ctx context.Context, e machine.Environment) allowance {
	c := &worktreeConfig{}
	c.CPUs, c.Memory = a.limits(ctx, e)
	cpus, memory, err := c.size()
	if err != nil {
		return allowance{most: 1}
	}
	if inCluster(e) {
		return a.clusterPlaces(ctx, e, cpus, memory)
	}
	most := maxTasks
	if onHost(e) {
		// All its checkouts take turns at one path, which build caches hold,
		// and share the home folder and the machine's ports.
		most = 1
	}
	processors, total := a.containerSize(ctx)
	return allowance{
		most: most, one: load{cpus: cpus, memory: memory},
		has: []load{{cpus: int64(processors) * 1000, memory: int64(total)}}, in: &a.used,
	}
}

// containerSize is what there is for containers. Docker may run in a virtual
// machine that is smaller.
func (a *agent) containerSize(ctx context.Context) (processors int, memory uint64) {
	if n, size := a.dockerSize(ctx); n != 0 {
		return n, size
	}
	return machineSize()
}

// dockerSize is what Docker answered last. All environments share one question
// a minute, as Docker can take long to answer.
func (a *agent) dockerSize(ctx context.Context) (processors int, memory uint64) {
	a.size.Lock()
	defer a.size.Unlock()
	if time.Since(a.size.asked) >= time.Minute {
		ctx, cancel := context.WithTimeout(ctx, dockerPatience)
		defer cancel()
		n, size, err := dockerSize(ctx, a.docker)
		if err == nil {
			a.size.processors, a.size.memory = n, size
		}
		if ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			a.size.asked = time.Now()
		}
	}
	return a.size.processors, a.size.memory
}

func sharedLimits(e machine.Environment, all float64, total uint64) (cpus, memory string) {
	mib := int(total >> 20)
	share := max(all/2, min(all, 2))
	if e.CPUs > 0 {
		share = min(e.CPUs, all)
	}
	room := max(mib/2, min(mib*3/4, 2048), 256)
	if e.MemoryGiB > 0 {
		room = max(min(e.MemoryGiB<<10, mib), 256)
	}
	return fmt.Sprintf("%g", share), fmt.Sprintf("%dm", room)
}
