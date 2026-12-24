package main

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const testRegistry = "registry.example.com/sandboxes"

// fakeCluster stands in for Agent Substrate and its registry. An actor is a
// folder as one of fakeDocker's, and a guest that runs its commands there.
type fakeCluster struct {
	t      *testing.T
	docker *fakeDocker
	// under is Docker without a registry, docker unless it is set.
	under    dockerCLI
	registry string // the one that the cluster names itself
	workers  string // in JSON

	mu        sync.Mutex
	spaces    []string
	pushed    map[string]string // image IDs by reference
	templates map[string]*actorTemplate
	actors    map[string]*fakeActor
	calls     []string // the arguments and the input of every call
	refuse    func(args []string) error
	// after can fail a call that did its work.
	after   func(args []string) error
	binary  string      // the agent's program, for its user alone
	program *tar.Header // the same in the container
	// cut makes the way to a guest end every connection at this many answers.
	cut  int64
	dial func(ctx context.Context, address string) (net.Conn, error)
}

type fakeActor struct {
	dir, template string
	state, crash  string
	guest         *roomGuest
	server        *httptest.Server
}

func newActorFixture(t *testing.T, p preparation) *guestFixture {
	t.Helper()
	f := &guestFixture{worktreeFixture: newWorktreeFixture(t, true, ".")}
	f.docker = newFakeDocker(t, f.image)
	f.cluster = &fakeCluster{
		t: t, docker: f.docker, pushed: map[string]string{}, templates: map[string]*actorTemplate{}, actors: map[string]*fakeActor{}, dial: dialPublic,
		binary: privateProgram(t),
	}
	t.Cleanup(func() {
		if rooms, ok := f.store.guests.rooms.(*actorRooms); ok {
			for _, name := range f.cluster.names() {
				rooms.know(context.Background(), name)
			}
		}
		f.cluster.mu.Lock()
		defer f.cluster.mu.Unlock()
		for _, a := range f.cluster.actors {
			a.halt()
		}
	})
	f.free.Store(100 << 30)
	f.dockerFree.Store(100 << 30)
	f.baseSHA = f.commit(map[string]string{".gitignore": "/cache/\n", "src/check.sh": "true\n"})
	f.configure(func(cfg *project) {
		cfg.Check, cfg.Worktree.Prepare, cfg.Worktree.Runtime = "sh src/check.sh", &p, runtimeActor
		cfg.Worktree.Cluster = &actorCluster{Space: "sandboxes", Registry: testRegistry, Workers: "workload=sandbox"}
	})
	return f
}

func (c *fakeCluster) serve(a *actorRooms) {
	a.made.docker, a.ate, a.tunnel = c.docked, c.ate, c.tunnel
	a.program = func() (string, error) { return c.binary, nil }
	a.dial = func(ctx context.Context, address string) (net.Conn, error) { return c.dial(ctx, address) }
}

// docked is Docker with a registry.
func (c *fakeCluster) docked(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	last := args[len(args)-1]
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case args[0] == "cp":
		if !slices.Equal(args[1:3], []string{"--quiet", "-"}) || !strings.HasSuffix(last, ":/") {
			c.t.Errorf("the guest is copied by %q", args)
		}
		var err error
		in := tar.NewReader(stdin)
		if c.program, err = in.Next(); err == nil {
			_, err = io.Copy(io.Discard, in)
		}
		return err
	case args[0] == "push":
		if c.refuse != nil {
			return c.refuse(args)
		}
		return nil
	case args[0] == "commit" && strings.HasPrefix(last, cmp.Or(c.registry, testRegistry)):
		var id bytes.Buffer
		err := c.docker.docker(ctx, env, stdin, &id, stderr, args...)
		c.pushed[last] = strings.TrimSpace(id.String())
		return err
	case slices.Contains(args, "--format={{json .RepoDigests}}"):
		return json.NewEncoder(stdout).Encode([]string{"mirror.example.com/other@" + c.pushed[last], last[:strings.LastIndex(last, ":")] + "@" + c.pushed[last]})
	case args[0] == "image" && args[1] == "rm":
		return nil
	}
	c.mu.Unlock()
	defer c.mu.Lock()
	if c.under != nil {
		return c.under(ctx, env, stdin, stdout, stderr, args...)
	}
	return c.docker.docker(ctx, env, stdin, stdout, stderr, args...)
}

func (c *fakeCluster) names() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for name := range c.actors {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func (c *fakeCluster) actor(name string) *fakeActor {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.actors[name]
}

func (c *fakeCluster) ate(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	out, err := c.do(ctx, stdin, args...)
	c.mu.Lock()
	after := c.after
	c.mu.Unlock()
	if err == nil && after != nil {
		err = after(args)
	}
	return out, err
}

func (c *fakeCluster) do(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var in []byte
	if stdin != nil {
		in, _ = io.ReadAll(stdin)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, strings.Join(args, " ")+" "+string(in))
	if c.refuse != nil {
		if err := c.refuse(args); err != nil {
			return nil, err
		}
	}
	missing := errors.New("rpc error: code = NotFound desc = not found")
	if args[0] == "--version" {
		return []byte("kubectl-ate version example.com/ate.Version=v1.0.1 commit=1 linux/amd64\n"), nil
	}
	switch strings.Join(args[:2], " ") {
	case "get workers":
		return []byte(c.workers), nil
	case "get atespace":
		if !slices.Contains(c.spaces, args[2]) {
			return nil, missing
		}
	case "create atespace":
		c.spaces = append(c.spaces, args[2])
	case "delete atespace":
		if len(c.templates)+len(c.actors) != 0 {
			return nil, errors.New("rpc error: code = FailedPrecondition desc = not empty")
		}
		c.spaces = slices.DeleteFunc(c.spaces, func(name string) bool { return name == args[2] })
	case "create actor-template":
		t := &actorTemplate{}
		if err := json.Unmarshal(in, t); err != nil {
			return nil, err
		}
		t.Status = &actorTemplateStatus{}
		t.Status.Golden.Tag.Name = "golden"
		c.templates[t.Metadata.Name] = t
	case "get actor-template":
		if c.templates[args[2]] == nil {
			return nil, missing
		}
		return json.Marshal(c.templates[args[2]])
	case "get actor-templates":
		all := []*actorTemplate{}
		for _, t := range c.templates {
			all = append(all, t)
		}
		return json.Marshal(map[string]any{"actorTemplates": all})
	case "delete actor-template":
		delete(c.templates, args[2])
	case "create actor":
		template := strings.TrimPrefix(args[3], "--template=")
		if c.actors[args[2]] != nil || c.templates[template] == nil {
			return nil, errors.New("rpc error: code = AlreadyExists desc = exists")
		}
		_, digest, _ := strings.Cut(c.templates[template].Containers[0].Image, "@")
		c.docker.mu.Lock()
		dir := c.docker.copy(c.docker.images[digest])
		c.docker.mu.Unlock()
		c.actors[args[2]] = &fakeActor{dir: dir, template: template, state: "ACTOR_STATE_SUSPENDED"}
	case "resume actor":
		a := c.actors[args[2]]
		if a != nil && a.state == "ACTOR_STATE_RUNNING" {
			break
		}
		if a == nil || a.state != "ACTOR_STATE_SUSPENDED" {
			return nil, errors.New("rpc error: code = FailedPrecondition desc = not suspended")
		}
		a.state = "ACTOR_STATE_RUNNING"
		a.start(c.cut)
	case "suspend actor":
		if a := c.actors[args[2]]; a != nil && a.state == "ACTOR_STATE_RUNNING" {
			a.state = "ACTOR_STATE_SUSPENDED"
			a.halt()
		}
	case "delete actor":
		if c.actors[args[2]] == nil {
			return nil, missing
		}
		c.actors[args[2]].halt()
		delete(c.actors, args[2])
	case "get actor":
		if c.actors[args[2]] == nil {
			return nil, missing
		}
		return json.Marshal(c.actors[args[2]].record(args[2]))
	case "get actors":
		all := []actorRecord{}
		for name, a := range c.actors {
			all = append(all, a.record(name))
		}
		return json.Marshal(map[string]any{"actors": all})
	default:
		c.t.Errorf("unexpected call of the tool: %q", args)
	}
	return nil, nil
}

func (a *fakeActor) record(name string) (r actorRecord) {
	r.Metadata.Name, r.Template.Name, r.Status.State, r.Status.Crash.Message = name, a.template, a.state, a.crash
	return r
}

// start serves the guest behind a way that ends connections like Agent
// Substrate's router: in the middle of an answer.
func (a *fakeActor) start(cut int64) {
	a.guest = testGuest(filepath.Join(a.dir, "workspace"), filepath.Join(a.dir, "home"))
	inner := a.guest.handler()
	var answers atomic.Int64
	a.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if cut > 0 && req.Method == http.MethodGet && answers.Add(1)%cut == 0 {
			held := httptest.NewRecorder()
			inner.ServeHTTP(held, req)
			w.Header().Set("Content-Length", "1000000000")
			_, _ = w.Write(held.Body.Bytes()[:held.Body.Len()/2])
			panic(http.ErrAbortHandler)
		}
		inner.ServeHTTP(w, req)
	}))
	a.server.Config.ErrorLog = nil
	proxy := httptest.NewServer(http.HandlerFunc(a.guest.forward))
	a.guest.proxy = strings.TrimPrefix(proxy.URL, "http://")
}

func (a *fakeActor) halt() {
	if a.server != nil {
		a.guest.endAll()
		a.server.CloseClientConnections()
		a.server.Close()
		a.server = nil
	}
}

// testGuest ends the sessions of its commands, as it shares its machine.
func testGuest(dir, home string) *roomGuest {
	var g *roomGuest
	g = newRoomGuest(func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, r := range g.runs {
			r.mu.Lock()
			if r.pid > 0 {
				_ = syscall.Kill(-r.pid, syscall.SIGKILL)
			}
			r.mu.Unlock()
		}
	})
	g.dir = dir
	g.env = []string{
		"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir(), "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	}
	return g
}

func (c *fakeCluster) tunnel(_ context.Context, name string) (*actorTunnel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.actors[name]
	if a == nil || a.server == nil {
		return nil, errors.New("this actor does not run")
	}
	return &actorTunnel{base: a.server.URL, done: make(chan struct{}), stop: func() {}, client: &http.Client{Transport: &http.Transport{}}}, nil
}

func (f *guestFixture) actorRooms() *actorRooms { return f.store.guests.rooms.(*actorRooms) }

func TestActorSandboxWorksOnADraft(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools + "; echo tool > ~/tool", Start: "echo started >> cache/starts"})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "src/app.go", "package src // next\n")
	// The agent's program is for its user alone, and the sandbox has another.
	if p := f.cluster.program; "/"+p.Name != guestProgram || p.Mode != 0o755 || p.Uid != 0 {
		t.Fatalf("the guest in the container is %+v", p)
	}
	if got := f.must(scope, &cp, "git status --porcelain; cat cache/tools ~/tool cache/starts; echo mine > ~/mine"); got != "M  src/app.go\nready\ntool\nstarted\n" {
		t.Fatalf("the first command found %q", got)
	}
	if code, out := f.run(scope, &cp, "cat ~/mine cache/starts; echo '// more' >> src/app.go", true); code != 0 || out != "mine\nstarted\nstarted\n[sandbox] Taken into the draft: src/app.go.\n" {
		t.Fatalf("the second command answered %d %q", code, out)
	}
	cp = f.edit(scope, cp, "src/check.sh", "test ! -e ~/mine && cat cache/tools\n")
	cp = f.check(scope, cp)
	if w, err := f.store.load(scope); err != nil || w.LastCheck == nil || w.LastCheck.Output != "ready\n" {
		t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
	}
	if code, _ := f.run(scope, &cp, "exit 7", false); code != 7 {
		t.Errorf("exit code 7 came back as %d", code)
	}

	name := f.store.guests.name(scope)
	rooms := f.actorRooms()
	rooms.know(t.Context(), name)
	if names := f.cluster.names(); !slices.Equal(names, []string{name}) || f.cluster.actor(name).state != "ACTOR_STATE_SUSPENDED" {
		t.Fatalf("between commands there are the actors %q", names)
	}
	images, err := rooms.images(t.Context())
	if err != nil || len(images) != 1 || images[0].commit != f.baseSHA {
		t.Fatalf("the images are %+v, %v", images, err)
	}
	made := f.cluster.templates[images[0].id]
	if c := made.Containers[0]; !strings.HasPrefix(c.Image, testRegistry+"/substrate-"+f.store.guests.id+"@sha256:") ||
		made.Resources.Limits != (actorLimits{CPU: 2000, Memory: 1<<30 + guestReserve}) || made.Workers.Labels["workload"] != "sandbox" ||
		made.Snapshot.Fidelity != "SNAPSHOT_FIDELITY_ROOTFS" {
		t.Errorf("the template is %+v", made)
	}

	// A new run of the worker has the image, and drafts get other actors. One
	// that still comes to rest cannot go at once.
	busy := 1
	f.cluster.refuse = func(args []string) error {
		if args[0] == "delete" && args[1] == "actor" && busy > 0 {
			busy--
			return errors.New("rpc error: code = Aborted desc = another operation is in progress for this actor")
		}
		return nil
	}
	f.restart()
	if names := f.cluster.names(); len(names) != 0 {
		t.Errorf("after a restart the actors %q stay", names)
	}
	if got := f.must(scope, &cp, "cat ~/mine 2>/dev/null || echo fresh"); got != "fresh\n" {
		t.Errorf("after a restart a command found %q", got)
	}

	// Another setup makes another template, and the first one goes.
	f.configure(func(cfg *project) { cfg.Worktree.Prepare.Command = preparedTools + "; echo other > ~/tool" })
	f.look()
	if got := f.must(scope, &cp, "cat ~/tool"); got != "other\n" {
		t.Errorf("after a changed setup a command found %q", got)
	}
	f.store.guests.tidy(t.Context())
	if len(f.cluster.templates) != 1 || f.cluster.templates[images[0].id] != nil {
		t.Errorf("%d templates stay", len(f.cluster.templates))
	}
	// So does another size, which a template holds.
	f.configure(func(cfg *project) { cfg.Worktree.Memory = "2g" })
	f.now = f.now.Add(time.Minute)
	other := strings.Repeat("b", 64)
	cp = f.ready(other)
	f.must(other, &cp, "true")
	if made = f.cluster.templates[f.cluster.actor(f.store.guests.name(other)).template]; made.Resources.Limits.Memory != 2<<30+guestReserve {
		t.Errorf("after a changed size an actor has %d bytes of memory", made.Resources.Limits.Memory)
	}
}

// What a command prints arrives once and in order, whatever happens to the
// connections, and its variables are in no argument and no template.
func TestActorRoomSurvivesLostConnections(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	f.cluster.cut = 2
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	rooms, name := f.actorRooms(), f.store.guests.name(scope)
	if there, _ := rooms.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the actor does not start again")
	}
	const secret = "one line\nand 'another' $HOME"
	var out, said bytes.Buffer
	in := bytes.Repeat([]byte("0123456789abcde\n"), 1<<20/2)
	err := rooms.exec(t.Context(), name, roomCommand{
		env: []string{"API_TOKEN=" + secret}, limit: time.Minute, stdin: bytes.NewReader(in), stdout: &out, stderr: &said,
		argv: []string{"/bin/sh", "-c", `cat; printf '%s|%s' "$API_TOKEN" "$1" >&2; exit 3`, "sandbox", "word"},
	})
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || said.String() != secret+"|word" {
		t.Errorf("the command answered %q, %v", said.String(), err)
	}
	if !bytes.Equal(out.Bytes(), in) {
		t.Errorf("%d bytes went in and %d came out", len(in), out.Len())
	}
	for _, call := range f.cluster.calls {
		if strings.Contains(call, "another") {
			t.Errorf("a value is in the call %q", call)
		}
	}
	if err := rooms.exec(t.Context(), name, roomCommand{env: []string{"A;id=b"}, argv: []string{"true"}}); err == nil {
		t.Error("a name that is a command of the shell was taken")
	}
	rooms.kill(t.Context(), name)
}

func TestActorRoomLimits(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	f.configure(func(cfg *project) { cfg.Worktree.TimeoutSeconds = 5 })
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	code, out := f.run(scope, &cp, "echo started; echo $$ > cache/pid; sleep 60 & sleep 60", false)
	if code != 137 || !strings.HasPrefix(out, "started\n[sandbox] The command was stopped after ") {
		t.Errorf("a command out of time answered %d %q", code, out)
	}
	name := f.store.guests.name(scope)
	if _, up := alive(t, filepath.Join(f.cluster.actor(name).dir, "workspace/cache/pid")); up {
		t.Error("it runs on")
	}
	// A server that holds the output does not hold up the answer.
	began := time.Now()
	if code, out = f.run(scope, &cp, "sleep 60 & echo up", false); code != 0 || out != "up\n" || time.Since(began) > 5*time.Second {
		t.Errorf("a command with a server answered %d %q after %s", code, out, time.Since(began))
	}

	rooms := f.actorRooms()
	if there, _ := rooms.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the actor does not start again")
	}
	ctx, cancel := context.WithCancel(t.Context())
	pid := filepath.Join(f.cluster.actor(name).dir, "workspace/cache/pid")
	_ = os.Remove(pid)
	go func() {
		for ctx.Err() == nil {
			if raw, err := os.ReadFile(pid); err == nil && len(raw) > 1 {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	err := rooms.exec(ctx, name, roomCommand{argv: []string{"/bin/sh", "-c", "echo $$ > cache/pid; sleep 600"}})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled command answered %v", err)
	}
	waitFor(t, func() bool { _, up := alive(t, pid); return !up })
	rooms.kill(t.Context(), name)
}

// An actor that ends by itself loses the files of its room, and only them.
func TestActorRoomCrash(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "src/app.go", "package src // next\n")
	f.must(scope, &cp, "echo mine > ~/mine")
	name := f.store.guests.name(scope)
	a := f.cluster.actor(name)
	go func() {
		for {
			if _, err := os.Stat(filepath.Join(a.dir, "workspace/cache/now")); err == nil {
				f.cluster.mu.Lock()
				defer f.cluster.mu.Unlock()
				a.state, a.crash = "ACTOR_STATE_CRASHED", "killed for exceeding its memory limit"
				a.halt()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	code, out := f.run(scope, &cp, "touch cache/now; sleep 60", false)
	if code != 137 || !strings.Contains(out, "most likely for using more than 1g of memory") {
		t.Errorf("a command whose actor ended answered %d %q", code, out)
	}
	if got := f.must(scope, &cp, "test ! -e ~/mine; git status --porcelain"); got != "M  src/app.go\n" {
		t.Errorf("the next command found %q", got)
	}
	// Somebody removed the actor.
	f.actorRooms().know(t.Context(), name)
	f.cluster.mu.Lock()
	delete(f.cluster.actors, name)
	f.cluster.mu.Unlock()
	if got := f.must(scope, &cp, "git status --porcelain"); got != "M  src/app.go\n" {
		t.Errorf("a command without its actor found %q", got)
	}
}

// fail sets what the cluster refuses, and what goes wrong after it was done.
func (c *fakeCluster) fail(refuse, after func(args []string) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refuse, c.after = refuse, after
}

func privateProgram(t *testing.T) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(name, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return name
}

func onCall(name string, err error) func(args []string) error {
	return func(args []string) error {
		if strings.HasPrefix(strings.Join(args, " "), name) {
			return err
		}
		return nil
	}
}

// What a draft built is worth keeping when its actor cannot start just now.
func TestActorRoomWaitsForItsCluster(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "echo mine > ~/mine")
	f.actorRooms().know(t.Context(), f.store.guests.name(scope))
	f.actorRooms().limit = 100 * time.Millisecond
	for want, err := range map[string]error{
		"Its files are kept, so try again": errors.New("rpc error: code = Unavailable desc = connection refused"),
		"has room for one more actor":      errors.New("rpc error: code = ResourceExhausted desc = no worker has room"),
	} {
		f.cluster.fail(onCall("resume actor", err), nil)
		if _, err := f.store.guests.command(t.Context(), guestCall{scope: scope, draft: f.delta(scope), command: "true"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a cluster that answers %q makes %v", want, err)
		}
	}
	f.cluster.fail(nil, nil)
	f.actorRooms().know(t.Context(), f.store.guests.name(scope))
	f.actorRooms().limit = roomLimit
	if got := f.must(scope, &cp, "cat ~/mine"); got != "mine\n" {
		t.Errorf("after it the draft has %q", got)
	}
}

// Only an answer of the cluster can say that the files of an actor are lost. A
// question without one, a call that ends early and a time limit do not.
func TestActorRoomKeepsItsFiles(t *testing.T) {
	t.Parallel()
	type draft struct {
		*guestFixture
		rooms       *actorRooms
		name, image string
		run         func(ctx context.Context) error
	}
	outage := func(err error) func(*testing.T, draft) {
		return func(t *testing.T, d draft) {
			d.rooms.limit = 100 * time.Millisecond
			d.cluster.fail(func(args []string) error {
				if args[1] != "actor" || args[0] == "resume" {
					return nil
				}
				return err
			}, nil)
			if err := d.run(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	// held keeps the actor from its rest until the test let go of it.
	held := func(d draft, at func()) (letGo func()) {
		hold, ate := make(chan struct{}), d.rooms.ate
		d.rooms.ate = func(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
			if args[0] == "suspend" {
				at()
				<-hold
			}
			return ate(ctx, in, args...)
		}
		return func() { close(hold) }
	}
	canceled := func(t *testing.T, d draft, ctx context.Context) {
		t.Helper()
		if there, err := d.rooms.resume(ctx, d.name, d.image); there || !errors.Is(err, context.Canceled) {
			t.Errorf("a canceled call found %v, %v", there, err)
		}
	}
	for name, meet := range map[string]func(*testing.T, draft){
		"the cluster is away after a command": outage(errors.New("rpc error: code = Unavailable desc = connection refused")),
		"the tool does not find the cluster":  outage(errors.New(`failed to connect to ate-api-server: services "api" not found`)),
		"the actor takes too long to rest": func(t *testing.T, d draft) {
			d.rooms.limit = 50 * time.Millisecond
			ate := d.rooms.ate
			d.rooms.ate = func(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
				if args[0] == "suspend" {
					<-ctx.Done()
					return nil, context.Cause(ctx)
				}
				return ate(ctx, in, args...)
			}
			if err := d.run(t.Context()); err != nil {
				t.Fatal(err)
			}
		},
		"the actor rests and the answer comes too late": func(t *testing.T, d draft) {
			d.rooms.limit = 50 * time.Millisecond
			ate := d.rooms.ate
			d.rooms.ate = func(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
				out, err := ate(ctx, in, args...)
				if args[0] == "suspend" {
					<-ctx.Done()
					err = context.Cause(ctx)
				}
				return out, err
			}
			if err := d.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			if r := d.rooms.know(t.Context(), d.name); r.late {
				t.Error("it counts as awake")
			}
		},
		"a call ends while the actor of the last one comes to rest": func(t *testing.T, d draft) {
			letGo := held(d, func() {})
			defer letGo()
			if err := d.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			canceled(t, d, ctx)
		},
		"a call ends while it brings the actor to rest": func(t *testing.T, d draft) {
			if there, err := d.rooms.resume(t.Context(), d.name, d.image); !there || err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer held(d, cancel)()
			canceled(t, d, ctx)
		},
		"a call ends before it removes the actor": func(t *testing.T, d draft) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			d.rooms.remove(ctx, d.name)
		},
		"a call ends while it copies the draft": func(t *testing.T, d draft) {
			ctx, cancel := context.WithCancel(t.Context())
			d.rooms.tunnel = func(context.Context, string) (*actorTunnel, error) {
				cancel()
				return nil, context.Canceled
			}
			if err := d.run(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("the call answered %v", err)
			}
		},
		"the actor cannot be reached": func(t *testing.T, d draft) {
			d.rooms.tunnel = func(context.Context, string) (*actorTunnel, error) {
				return nil, errors.New("the proxy to an actor did not start in time")
			}
			d.rooms.lost = time.Millisecond
			if err := d.run(t.Context()); !errors.Is(err, errSandbox) {
				t.Errorf("the call answered %v", err)
			}
		},
		"a request to the actor is lost": func(t *testing.T, d draft) {
			d.rooms.tunnel = func(context.Context, string) (*actorTunnel, error) {
				return &actorTunnel{base: "http://127.0.0.1:1", done: make(chan struct{}), stop: func() {}, client: &http.Client{}}, nil
			}
			if err := d.run(t.Context()); !errors.Is(err, errSandbox) {
				t.Errorf("the call answered %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newActorFixture(t, preparation{Command: preparedTools})
			scope := strings.Repeat("a", 64)
			cp := f.ready(scope)
			f.must(scope, &cp, "echo mine > ~/mine")
			d := draft{guestFixture: f, rooms: f.actorRooms(), name: f.store.guests.name(scope), image: f.store.guests.images[0].id}
			d.run = func(ctx context.Context) error {
				_, err := f.store.guests.command(ctx, guestCall{scope: scope, draft: f.delta(scope), command: "true"})
				return err
			}
			rest := func() { d.rooms.know(context.Background(), d.name) }
			rest()
			ate, tunnel, lost, limit := d.rooms.ate, d.rooms.tunnel, d.rooms.lost, d.rooms.limit
			meet(t, d)
			rest()
			d.rooms.ate, d.rooms.tunnel, d.rooms.lost, d.rooms.limit = ate, tunnel, lost, limit
			f.cluster.fail(nil, nil)
			if got := f.must(scope, &cp, "cat ~/mine 2>&1"); got != "mine\n" {
				t.Errorf("after it the draft has %q", got)
			}
		})
	}
}

// No actor keeps a worker that nobody uses.
func TestActorRoomComesToRest(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	rooms, name, image := f.actorRooms(), f.store.guests.name(scope), f.store.guests.images[0].id
	rooms.know(t.Context(), name)

	// The start did its work, and the answer got lost.
	f.cluster.fail(nil, onCall("resume actor", errors.New("the connection was cut")))
	if there, err := rooms.resume(t.Context(), name, image); there || err == nil {
		t.Fatalf("a start without an answer is %v, %v", there, err)
	}
	f.cluster.fail(nil, nil)
	rooms.kill(t.Context(), name)
	rooms.know(t.Context(), name)
	if a := f.cluster.actor(name); a == nil || a.state != stateRest {
		t.Fatalf("the actor runs on: %+v", a)
	}

	// What an earlier command left running ends before the next.
	if there, err := rooms.resume(t.Context(), name, image); !there || err != nil {
		t.Fatalf("the actor does not start: %v", err)
	}
	guest := f.cluster.actor(name).guest
	if there, err := rooms.resume(t.Context(), name, image); !there || err != nil || f.cluster.actor(name).guest == guest {
		t.Fatalf("the actor did not rest before it started again: %v", err)
	}

	// One that cannot rest runs no other command, and rests at a later look.
	rooms.limit = 100 * time.Millisecond
	f.cluster.fail(onCall("suspend actor", errors.New("rpc error: code = Internal desc = no snapshot")), nil)
	if there, err := rooms.resume(t.Context(), name, image); there || !errors.Is(err, errAsleep) || f.cluster.actor(name).state != "ACTOR_STATE_RUNNING" {
		t.Fatalf("an actor that cannot rest is %v, %v", there, err)
	}
	f.cluster.fail(nil, nil)
	rooms.limit = roomLimit
	if _, err := rooms.images(t.Context()); err != nil {
		t.Fatal(err)
	}
	rooms.know(t.Context(), name)
	if a := f.cluster.actor(name); a == nil || a.state != stateRest {
		t.Fatalf("after another look the actor is %+v", a)
	}
	f.must(scope, &cp, "true")
	rooms.know(t.Context(), name)
	rooms.mu.Lock()
	rooms.rooms[name].broken = true
	rooms.mu.Unlock()
	f.store.guests.tidy(t.Context())
	if a := f.cluster.actor(name); a != nil {
		t.Errorf("tidy kept a broken actor: %+v", a)
	}
}

// A command whose request is sent twice runs once.
func TestGuestRunsACommandOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	g := testGuest(dir, t.TempDir())
	server := httptest.NewServer(g.handler())
	defer server.Close()
	for _, want := range []int{http.StatusNoContent, http.StatusConflict} {
		body := `{"argv":["/bin/sh","-c","echo ran >> ran"]}` + "\n"
		res, err := http.Post(server.URL+"/runs/one", "", strings.NewReader(body)) //nolint:noctx // A test's own server.
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("the request answered %s, not %d", res.Status, want)
		}
	}
	g.mu.Lock()
	run := g.runs["one"]
	g.mu.Unlock()
	waitFor(t, run.ended)
	if raw, err := os.ReadFile(filepath.Join(dir, "ran")); err != nil || string(raw) != "ran\n" {
		t.Errorf("the command left %q, %v", raw, err)
	}
}

// A command that is stopped at the moment of its start does not go on.
func TestGuestEndsACommandThatJustStarts(t *testing.T) {
	t.Parallel()
	g := testGuest(t.TempDir(), t.TempDir())
	defer g.endAll()
	early := newGuestRun()
	early.finish(137)
	g.runs["early"] = early
	if stdin := g.run(early, roomRun{Argv: []string{"/bin/sleep", "600"}}); stdin != nil || early.pid != 0 {
		t.Fatal("a command that was stopped before its start runs")
	}
	ask := func(method, id, body string) {
		g.handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, "/runs/"+id, strings.NewReader(body)))
	}
	for i := range 200 {
		id := fmt.Sprint(i)
		var start sync.WaitGroup
		start.Go(func() { ask(http.MethodPost, id, `{"argv":["/bin/sleep","600"]}`+"\n") })
		time.Sleep(time.Duration(i) * 20 * time.Microsecond)
		ask(http.MethodDelete, id, "")
		start.Wait()
		g.mu.Lock()
		r := g.runs[id]
		g.mu.Unlock()
		r.mu.Lock()
		pid := r.pid
		r.mu.Unlock()
		if !r.ended() {
			t.Fatalf("command %d was stopped and goes on", i)
		}
		waitFor(t, func() bool { return pid == 0 || syscall.Kill(pid, 0) != nil })
	}
}

func TestGuestEndsAnAbandonedCommand(t *testing.T) {
	t.Parallel()
	g := testGuest(t.TempDir(), t.TempDir())
	g.left = time.Second
	r := newGuestRun()
	g.runs["one"] = r
	stdin := g.run(r, roomRun{Argv: []string{"/bin/sh", "-c", "sleep 60"}})
	defer stdin.Close()
	waitFor(t, r.ended)
	if r.code != 137 {
		t.Errorf("the command ended with %d", r.code)
	}
}

// Output that nobody reads has a bound in memory, also in short lines.
func TestGuestHoldsLittleOutput(t *testing.T) {
	t.Parallel()
	g := testGuest(t.TempDir(), t.TempDir())
	r := newGuestRun()
	g.runs["one"] = r
	stdin := g.run(r, roomRun{Argv: []string{"/bin/sh", "-c", `i=0; while [ $i -lt 100000 ]; do echo $i; i=$((i+1)); done`}})
	defer stdin.Close()
	full := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.unread >= maxUnread || r.done
	}
	waitFor(t, full)
	r.mu.Lock()
	defer func() {
		r.mu.Unlock()
		g.endAll()
		r.finish(137)
	}()
	held := 0
	for _, c := range r.chunks {
		held += cap(c.Data) + 32
	}
	if held > 2*maxUnread {
		t.Errorf("%d pieces of output hold %d bytes", len(r.chunks), held)
	}
}

func TestGuestWatchesItsMemory(t *testing.T) {
	t.Parallel()
	g := testGuest(t.TempDir(), t.TempDir())
	r := newGuestRun()
	g.runs["one"] = r
	stdin := g.run(r, roomRun{Argv: []string{"/bin/sh", "-c", "sleep 60"}})
	defer stdin.Close()
	file := filepath.Join(t.TempDir(), "meminfo")
	write := func(available int) {
		if err := os.WriteFile(file, fmt.Appendf(nil, "MemTotal: 2097152 kB\nMemFree: 1 kB\nMemAvailable: %d kB\n", available), 0o600); err != nil {
			t.Error(err)
		}
	}
	write(1 << 20)
	go g.watchMemory(file, time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if r.ended() {
		t.Fatal("a command with enough memory ended")
	}
	write(100 << 10)
	waitFor(t, r.ended)
	if r.code != 137 {
		t.Errorf("the command ended with %d", r.code)
	}
}

// A command with network reaches the internet through its worker, which
// connects to public addresses alone.
func TestActorRoomNetwork(t *testing.T) {
	t.Parallel()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { fmt.Fprint(w, "hello from ", req.Host, "\n") }))
	defer site.Close()
	f := newActorFixture(t, preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	rooms, name := f.actorRooms(), f.store.guests.name(scope)
	rooms.know(t.Context(), name)
	rooms.mu.Lock()
	rooms.rooms[name].network = true
	rooms.mu.Unlock()
	if there, _ := rooms.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the actor does not start again")
	}
	defer rooms.kill(context.Background(), name)
	get := func(url string) string {
		var out excerpt
		err := rooms.exec(t.Context(), name, roomCommand{limit: 30 * time.Second, stdout: &out, stderr: &out, argv: []string{
			"/bin/sh", "-c", `curl -s -o - -w '%{http_code}' "$1"; curl -s -p -o - -w ' %{http_connect}' "$1"`, "sandbox", url,
		}})
		said, _ := out.text()
		if err != nil {
			said += " " + err.Error()
		}
		return said
	}
	var asked atomic.Int64
	f.cluster.dial = func(ctx context.Context, address string) (net.Conn, error) {
		if address == "10.0.0.1:80" {
			asked.Add(1)
		}
		return dialPublic(ctx, address)
	}
	// Both answers are the proxy's: curl has no status of a site or of a tunnel
	// that it never asked. Its versions end with different exit statuses.
	if got := get("http://10.0.0.1/"); !strings.HasPrefix(got, "502 502 exit status ") || asked.Load() != 2 {
		t.Errorf("an address that nobody may reach answered %q, and the proxy was asked %d times", got, asked.Load())
	}
	f.cluster.dial = func(ctx context.Context, address string) (net.Conn, error) {
		if address != "shop.example.com:80" {
			return nil, errors.New("unexpected address " + address)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", strings.TrimPrefix(site.URL, "http://"))
	}
	if got := get("http://shop.example.com/"); got != "hello from shop.example.com\n200hello from shop.example.com\n 200" {
		t.Errorf("a public address answered %q", got)
	}
}

func TestDialPublic(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"127.0.0.1:80", "localhost:80", "10.0.0.1:443", "169.254.169.254:80", "[::1]:80", "[fd00::1]:80", "100.64.0.1:80"} {
		if c, err := dialPublic(t.Context(), address); err == nil || !strings.Contains(err.Error(), "not a public address") {
			if c != nil {
				_ = c.Close()
			}
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestIsOwn(t *testing.T) {
	t.Parallel()
	_, v4, _ := net.ParseCIDR("198.51.100.0/24")
	v4.IP = net.ParseIP("198.51.100.7")
	own := []net.Addr{v4, &net.IPNet{IP: net.ParseIP("2001:db8::7"), Mask: net.CIDRMask(64, 128)}}
	for address, want := range map[string]bool{"198.51.100.7": true, "::ffff:198.51.100.7": true, "2001:db8::7": true, "198.51.100.8": false, "2001:db8::8": false} {
		if got := isOwn(own, netip.MustParseAddr(address)); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

func TestActorPreparationFails(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	f.cluster.refuse = func(args []string) error {
		if args[0] == "push" {
			return errors.New("exit status 1")
		}
		return nil
	}
	if err := f.store.guests.update(t.Context(), true); err == nil || !strings.Contains(err.Error(), "cannot be put into the registry "+testRegistry) {
		t.Errorf("a registry that refuses: %v", err)
	}
	// A template that a cut-off commit left goes with the next one.
	left := &actorTemplate{Metadata: actorMetadata{Name: f.actorRooms().prefix() + "20200101000000"}}
	other := &actorTemplate{Metadata: actorMetadata{Name: "somebody-elses"}}
	f.cluster.mu.Lock()
	f.cluster.refuse = nil
	f.cluster.templates[left.Metadata.Name], f.cluster.templates[other.Metadata.Name] = left, other
	f.cluster.mu.Unlock()
	f.now = f.now.Add(24 * time.Hour)
	f.look()
	if len(f.cluster.templates) != 2 || f.cluster.templates[left.Metadata.Name] != nil || f.cluster.templates[other.Metadata.Name] == nil {
		t.Errorf("the templates are %v", f.cluster.templates)
	}
}

// The registry keeps an image only as long as a template may need it.
func TestActorTemplateWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	var forgotten atomic.Int64
	registry := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			forgotten.Add(1)
		}
	}))
	defer registry.Close()
	f := newActorFixture(t, preparation{Command: preparedTools})
	f.cluster.registry = strings.TrimPrefix(registry.URL, "http://")
	f.configure(func(cfg *project) { cfg.Worktree.Cluster.Registry = f.cluster.registry })
	lost := errors.New("the connection was cut")
	for _, c := range []struct {
		name              string
		refuse, after     func([]string) error
		templates, images int
	}{
		{"was refused", onCall("create actor-template", errors.New("rpc error: code = InvalidArgument desc = no")), nil, 0, 1},
		{"is there", nil, onCall("create actor-template", lost), 0, 1},
		{"may be there", onCall("get actor-template ", lost), onCall("create actor-template", lost), 1, 0},
	} {
		forgotten.Store(0)
		f.cluster.fail(c.refuse, c.after)
		err := f.store.guests.update(t.Context(), true)
		f.cluster.mu.Lock()
		templates := len(f.cluster.templates)
		f.cluster.mu.Unlock()
		if err == nil || templates != c.templates || int(forgotten.Load()) != c.images {
			t.Errorf("a template that %s: %v, %d templates stay, and the registry forgot %d images", c.name, err, templates, forgotten.Load())
		}
		f.now = f.now.Add(24 * time.Hour)
	}
}

func TestActorClusterSettings(t *testing.T) {
	t.Parallel()
	f := newActorFixture(t, preparation{Command: preparedTools})
	for name, change := range map[string]func(*worktreeConfig){
		"no cluster":     func(c *worktreeConfig) { c.Cluster = nil },
		"no space":       func(c *worktreeConfig) { c.Cluster.Space = "" },
		"a flag":         func(c *worktreeConfig) { c.Cluster.Space = "--all" },
		"no registry":    func(c *worktreeConfig) { c.Cluster.Registry = "" },
		"an address":     func(c *worktreeConfig) { c.Cluster.Registry = "https://registry.example.com" },
		"Docker Hub":     func(c *worktreeConfig) { c.Cluster.Registry = "docker.io/team" },
		"no host":        func(c *worktreeConfig) { c.Cluster.Registry = "registry/sandboxes" },
		"a context":      func(c *worktreeConfig) { c.Cluster.Context = "--token-file=x" },
		"labels":         func(c *worktreeConfig) { c.Cluster.Workers = "sandbox" },
		"packages":       func(c *worktreeConfig) { c.Prepare.Packages = []string{"ripgrep"} },
		"no preparation": func(c *worktreeConfig) { c.Prepare = nil },
		"other runtime":  func(c *worktreeConfig) { c.Runtime = runtimeDocker },
	} {
		c := *f.store.config.Worktree
		cluster, prepare := *c.Cluster, *c.Prepare
		c.Cluster, c.Prepare = &cluster, &prepare
		if err := c.validateRuntime(); err != nil {
			t.Fatal(err)
		}
		change(&c)
		if err := c.validateRuntime(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func oneWorker(cpu, mib int) string {
	return fmt.Sprintf(`{"workers":[{"labels":{"workload":"sandbox"},"status":{"state":"WORKER_STATE_ACTIVE","capacity":{"cpuMillicores":"%d","memoryBytes":"%d"}}}]}`, cpu, mib<<20)
}

func TestClusterState(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, system, workers string
		fail                  map[string]error
		want                  string
	}{
		{"ready", "linux", oneWorker(4000, 8192), nil, ""},
		{"a Mac", "darwin", "", nil, "only from a Linux machine"},
		{"no tool", "linux", "", map[string]error{"--version": exec.ErrNotFound}, "kubectl-ate, is not installed"},
		{"a broken tool", "linux", "", map[string]error{"--version": errors.New("exec format error")}, "kubectl-ate, does not work: exec format error."},
		{"no cluster", "linux", "", map[string]error{"get workers": errors.New("connection refused")}, "does not answer: connection refused."},
		{"no worker", "linux", `{}`, nil, "No worker is ready"},
		{"another version", "linux", `[]`, nil, "Use version 1.0"},
		{"workers are none of its business", "linux", "", map[string]error{"get workers": errors.New("rpc error: code = PermissionDenied")}, ""},
	} {
		got, _ := clusterState(t.Context(), c.system, func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
			for call, err := range c.fail {
				if strings.HasPrefix(strings.Join(args, " "), call) {
					return nil, err
				}
			}
			if args[0] == "--version" {
				return []byte("kubectl-ate version example.com/ate.Version=v1.0.1 commit=1 linux/amd64\n"), nil
			}
			return []byte(c.workers), nil
		})
		if got.Available != (c.want == "") || !strings.Contains(got.Detail, c.want) || got.Available && got.Version != "v1.0.1" {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
