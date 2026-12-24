package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
)

// agentDocker adds to fakeDocker what the agent does with images. A name in
// refs is one that a registry has.
type agentDocker struct {
	*fakeDocker
	refs  map[string]string
	lacks string // what the images from the registry need for a sandbox
	down  atomic.Bool
	hangs atomic.Bool                   // it takes calls and never answers
	fails *failedBuild                  // of the default image, held by mu
	hold  atomic.Pointer[chan struct{}] // a preparation waits for it to close
}

type failedBuild struct {
	said string
	exit fakeExit
}

func newAgentDocker(t *testing.T) *agentDocker {
	id := "sha256:" + strings.Repeat("d", 64)
	return &agentDocker{fakeDocker: newFakeDocker(t, id), refs: map[string]string{defaultFrom: id, "registry.example.com/tools:1": id}}
}

func (d *agentDocker) docker(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	if d.hangs.Load() {
		<-ctx.Done()
		return ctx.Err()
	}
	if d.down.Load() {
		fmt.Fprintln(stderr, "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?")
		return fakeExit(1)
	}
	last := args[len(args)-1]
	if args[0] == "exec" {
		if hold := d.hold.Load(); hold != nil && (strings.Contains(last, "setup") || last == "true") {
			select {
			case <-*hold:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return d.fakeDocker.docker(ctx, env, stdin, stdout, stderr, args...)
	}
	d.mu.Lock()
	id := last
	if ref := d.refs[last]; ref != "" {
		id = ref
	}
	mine := true
	var err error
	switch {
	case args[0] == "version":
		fmt.Fprintln(stdout, "29.0.0")
	case args[0] == "info" && strings.Contains(last, "NCPU"):
		fmt.Fprintln(stdout, "4 8589934592")
	case args[0] == "pull":
		if d.refs[last] == "" {
			fmt.Fprintln(stderr, "Error response from daemon: manifest unknown")
			err = fakeExit(1)
		}
	case args[0] == "image" && args[1] == "inspect" && args[2] == "--format={{.Id}}":
		if d.images[id] == nil {
			err = fakeExit(1)
			break
		}
		fmt.Fprintln(stdout, id)
	case args[0] == "image" && args[1] == "ls" && strings.HasPrefix(flagValues(args, "--filter")[0], "reference="):
		for _, ref := range slices.Sorted(maps.Keys(d.refs)) {
			if !slices.ContainsFunc(flagValues(args, "--filter"), func(filter string) bool {
				ok, _ := path.Match(strings.TrimPrefix(filter, "reference="), ref)
				return ok
			}) {
				continue
			}
			if slices.Contains(args, "--quiet") {
				fmt.Fprintln(stdout, d.refs[ref])
			} else {
				fmt.Fprintln(stdout, d.refs[ref], ref)
			}
		}
	case args[0] == "network" && args[1] == "ls":
	case args[0] == "tag":
		d.refs[last] = args[1]
	case args[0] == "image" && args[1] == "rm" && d.refs[last] != "":
		image := d.refs[last]
		if delete(d.refs, last); !slices.Contains(slices.Collect(maps.Values(d.refs)), image) {
			delete(d.images, image)
		}
	case args[0] == "run" && slices.Contains(args, "--rm"):
		lacks := " " + d.lacks
		if d.lacks == "" || d.images[args[len(args)-3]].labels["built"] != "" {
			lacks = ""
		}
		fmt.Fprintln(stdout, "needs:"+lacks)
	case args[0] == "run" && slices.Contains(args, defaultBuild):
		at := slices.Index(args, defaultBuild)
		if d.fails != nil {
			fmt.Fprintln(stderr, d.fails.said)
			err = d.fails.exit
			break
		}
		d.containers[flagValues(args, "--name")[0]] = &fakeGuest{dir: d.copy(d.images[args[at-2]]), labels: map[string]string{"built": "default"}}
	case args[0] == "run" && slices.Contains(args, imageBuild):
		at := slices.Index(args, imageBuild)
		for _, name := range args[at+2:] {
			if strings.HasPrefix(name, "no-such-") {
				fmt.Fprintln(stdout, "package-failed: "+name)
				err = fakeExit(92)
			}
		}
		if err == nil {
			d.containers[flagValues(args, "--name")[0]] = &fakeGuest{dir: d.copy(d.images[args[at-2]]), labels: map[string]string{"built": strings.Join(args[at+2:], " ")}}
		}
	case args[0] == "commit" && (strings.HasPrefix(last, baseImagePrefix) || strings.HasPrefix(last, defaultImagePrefix)):
		c := d.containers[args[len(args)-2]]
		id := fmt.Sprintf("sha256:%064x", 1<<20+d.made)
		d.images[id] = &fakeGuest{dir: d.copy(c), labels: maps.Clone(c.labels)}
		d.refs[last] = id
		fmt.Fprintln(stdout, id)
	default:
		mine = false
	}
	if mine {
		d.calls = append(d.calls, args)
	}
	d.mu.Unlock()
	if mine {
		return err
	}
	return d.fakeDocker.docker(ctx, env, stdin, stdout, stderr, args...)
}

type agentFixture struct {
	t      *testing.T
	repo   *worktreeFixture // its remote
	state  string
	docker *agentDocker // nil runs the real one
	// agentDocker, where it is set, answers the agent itself in its place.
	agentDocker dockerCLI
	// patience is how long until waits.
	patience time.Duration
	// recipe, where it is set, is the one of another version of the agent.
	recipe string
	free   atomic.Uint64
	home   string       // of the user whose commands run on the machine
	ssh    *sshEndpoint // where a fetch with a key goes
	// cluster, where it is set, is the Agent Substrate that the machine reaches.
	cluster *fakeCluster
	// networks, where it is set, is Docker with networks, and route the packet
	// size of the machine's way out.
	networks *networks
	route    int
	ahead    atomic.Int64 // of the machine's clock, for the drafts and preparations
	agent    *agent
	http     http.Handler
}

func newAgentFixture(t *testing.T, docker *agentDocker, change ...func(*agentFixture)) *agentFixture {
	t.Helper()
	f := &agentFixture{t: t, repo: newWorktreeFixture(t, true, "."), docker: docker, state: filepath.Join(t.TempDir(), "agent"), patience: 3 * time.Minute}
	f.home = t.TempDir()
	if docker == nil {
		f.patience = 15 * time.Minute
	}
	f.free.Store(100 << 30)
	f.repo.commit(map[string]string{".gitignore": "/cache/\n", "src/check.sh": "cat cache/setup && test -s src/app.go\n"})
	for _, c := range change {
		c(f)
	}
	f.start()
	t.Cleanup(func() { f.agent.close() })
	return f
}

func (f *agentFixture) start() {
	f.t.Helper()
	a, err := newAgent(f.state)
	if err != nil {
		f.t.Fatal(err)
	}
	a.every = time.Second
	a.remote = func(string) string { return f.repo.remote }
	if f.ssh != nil {
		a.remote = checkoutURL // A key is for GitHub alone.
	}
	if f.docker != nil {
		a.every = 20 * time.Millisecond
		a.docker = f.docker.docker
	}
	if f.networks != nil {
		a.docker = f.networks.docker
	}
	if f.agentDocker != nil {
		a.docker = f.agentDocker
	}
	a.network.route = func() int { return f.route }
	a.tools.system = "linux"
	a.tools.ate = func(*actorCluster) ateCLI {
		if f.cluster != nil {
			return f.cluster.ate
		}
		return func(context.Context, io.Reader, ...string) ([]byte, error) { return nil, exec.ErrNotFound }
	}
	a.tools.registry = func(context.Context, *actorCluster) string { return f.cluster.registry }
	a.images.recipe = cmp.Or(f.recipe, a.images.recipe)
	a.tune = func(s *workspaceStore) {
		s.config.Worktree.endpoint = f.ssh
		s.now = func() time.Time { return time.Now().UTC().Add(time.Duration(f.ahead.Load())) }
		s.guests.free = func(dir string) (uint64, error) {
			if dir == containerdRoot || dir == fakeDockerRoot {
				return 0, fs.ErrNotExist
			}
			return f.free.Load(), nil
		}
		switch r := s.guests.rooms.(type) {
		case *dockerRooms:
			if f.docker != nil {
				r.docker = f.docker.docker
			}
		case *actorRooms:
			f.cluster.serve(r)
		case *hostRooms:
			r.login = func(context.Context) []string { return []string{"HOME=" + f.home, "PATH=" + os.Getenv("PATH")} }
		}
	}
	f.agent, f.http = a, a.handler()
	a.start()
}

// restart ends the agent and starts another on the same folder.
func (f *agentFixture) restart() {
	f.t.Helper()
	f.agent.close()
	f.start()
}

func (f *agentFixture) do(method, path string, body any, headers ...string) (int, string) {
	f.t.Helper()
	var in io.Reader = http.NoBody
	if text, ok := body.(string); ok {
		in = strings.NewReader(text)
	} else if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
		in = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, path, in)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	f.http.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (f *agentFixture) decode(text string, into any) {
	f.t.Helper()
	if err := json.Unmarshal([]byte(text), into); err != nil {
		f.t.Fatalf("%v: %s", err, text)
	}
}

func (f *agentFixture) put(id string, e machine.Environment, headers ...string) (st machine.Status) {
	f.t.Helper()
	code, text := f.do(http.MethodPut, machine.PathEnvironments+"/"+id, e, headers...)
	if code != http.StatusOK {
		f.t.Fatalf("PUT answered %d %s", code, text)
	}
	f.decode(text, &st)
	return st
}

func (f *agentFixture) status(id string) (st machine.Status) {
	f.t.Helper()
	code, text := f.do(http.MethodGet, machine.PathEnvironments+"/"+id, nil)
	if code != http.StatusOK {
		f.t.Fatalf("GET answered %d %s", code, text)
	}
	f.decode(text, &st)
	return st
}

// until waits for a state that is about the environment as it was sent last.
func (f *agentFixture) until(id string, state machine.State) (st machine.Status) {
	f.t.Helper()
	for deadline := time.Now().Add(f.patience); ; time.Sleep(10 * time.Millisecond) {
		if st = f.status(id); st.State == state {
			return st
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("waited for %s, it is %+v", state, st)
		}
	}
}

// tool calls a tool of an environment and answers with its result.
func (f *agentFixture) tool(id, name string, args workspaceArgs, headers ...string) (map[string]any, error) {
	f.t.Helper()
	args.Scope = cmpScope(args.Scope)
	code, text := f.do(http.MethodPost, machine.PathEnvironments+"/"+id+machine.PathMCP,
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}, headers...)
	if code != http.StatusOK {
		return nil, fmt.Errorf("%d %s", code, strings.TrimSpace(text))
	}
	var reply struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	f.decode(text, &reply)
	if len(reply.Result.Content) == 0 {
		f.t.Fatalf("%s answered %s", name, text)
	}
	said := reply.Result.Content[0].Text
	if reply.Result.IsError {
		return nil, fmt.Errorf("%s", said)
	}
	out := map[string]any{}
	f.decode(said, &out)
	return out, nil
}

func cmpScope(scope string) string {
	if scope == "" {
		return strings.Repeat("a", 64)
	}
	return scope
}

func (f *agentFixture) must(id, name string, args workspaceArgs) map[string]any {
	f.t.Helper()
	out, err := f.tool(id, name, args)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return out
}

// run calls a tool in the background, as a loaded machine can need longer than
// one call has, and answers with the result and the status after it.
func (f *agentFixture) run(id, name string, args workspaceArgs) (last, status map[string]any) {
	f.t.Helper()
	args.Background = true
	f.must(id, name, args)
	for deadline := time.Now().Add(f.patience); ; time.Sleep(10 * time.Millisecond) {
		status = f.must(id, "workspace_status", workspaceArgs{})
		if status["checkRunning"] != true {
			break
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("%s goes on: %v", name, status)
		}
	}
	key := map[string]string{"workspace_exec": "lastExec", "workspace_check": "lastCheck"}[name]
	last, ok := status[key].(map[string]any)
	if !ok {
		f.t.Fatalf("after %s the status is %v", name, status)
	}
	return last, status
}

func demoEnvironment() machine.Environment {
	return machine.Environment{
		Runtime: machine.RuntimeDocker, Repository: "team/project", Base: "main", Directory: ".",
		Setup: "mkdir -p cache && echo first > cache/setup && echo the setup ran", Check: "sh src/check.sh",
		Guidance: "Run make.", Instructions: "Keep it short.",
	}
}

// walk is an environment's whole life: made, used, over a restart of the
// agent, changed under a draft, and removed.
func walk(t *testing.T, f *agentFixture, e machine.Environment, tool string) {
	if st := f.put("demo", e); st.ID != "demo" || st.Revision != e.Revision() || st.State != machine.StatePreparing || st.Detail == "" {
		t.Fatalf("PUT answered %+v", st)
	}
	st := f.until("demo", machine.StateReady)
	if st.Commit == "" || st.PreparedAt == nil || !strings.Contains(st.Log, "the setup ran") || st.Drafts != 0 || st.Detail != "" {
		t.Fatalf("a ready environment is %+v", st)
	}
	// The server uses no environment whose worker names another runtime. One
	// that names none is Docker's.
	for _, tool := range f.agent.get("demo").store.tools() {
		if tool.Name != "workspace_preflight" {
			continue
		}
		checkout, _ := tool.Input["x-substrate-checkout"].(map[string]any)
		if got, named := checkout["runtime"]; named != (e.Runtime != machine.RuntimeDocker) || named && got != string(e.Runtime) {
			t.Fatalf("an environment in %q tells the server %v", e.Runtime, checkout)
		}
	}
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "a goal", Criteria: "some criteria"})
	if draft["instructions"] != e.Instructions || draft["setup"] != e.Guidance || draft["backgroundCheckSeconds"] != 3600.0 {
		t.Fatalf("workspace_open answered %v", draft)
	}
	if ends, err := time.Parse(time.RFC3339, draft["expiresAt"].(string)); err != nil || time.Until(ends) < 13*24*time.Hour {
		t.Fatalf("the draft ends at %v", draft["expiresAt"])
	}
	at := func(answer map[string]any) workspaceArgs {
		return workspaceArgs{Task: draft["task"].(string), Revision: int(answer["revision"].(float64))}
	}
	args := at(draft)
	args.Path, args.Content = "src/app.go", strPtr("package src // edited\n")
	last := f.must("demo", "workspace_edit", args)
	args = at(last)
	args.Command = "cat cache/setup src/app.go; " + tool
	last, _ = f.run("demo", "workspace_exec", args)
	if last["exitCode"] != 0.0 || !strings.HasPrefix(last["output"].(string), "first\npackage src // edited\n") {
		t.Fatalf("the command answered %v", last)
	}
	check := func() (saved map[string]any) {
		t.Helper()
		args = at(f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any))
		args.Command, args.Image = e.Check, f.must("demo", "workspace_status", workspaceArgs{})["image"].(string)
		_, status := f.run("demo", "workspace_check", args)
		return status["checkpoint"].(map[string]any)
	}
	if last = check(); last["verified"] != true {
		t.Fatalf("the check answered %v", last)
	}

	// A command is running when the agent ends.
	args = at(last)
	args.Command, args.Background = "sleep 600", true
	f.must("demo", "workspace_exec", args)
	if _, text := f.do(http.MethodGet, machine.PathInfo, nil); !strings.Contains(text, `"commands":1`) {
		t.Fatalf("while a command runs the agent reports %s", text)
	}
	f.restart()
	if again := f.until("demo", machine.StateReady); again.Commit != st.Commit || !again.PreparedAt.Equal(*st.PreparedAt) || again.Drafts != 1 {
		t.Fatalf("after a restart the environment is %+v", again)
	}
	saved := f.must("demo", "workspace_status", workspaceArgs{})
	if phase := saved["checkpoint"].(map[string]any)["phase"]; phase != "interrupted" {
		t.Fatalf("the command that was cut off left the phase %v", phase)
	}
	if last = check(); last["verified"] != true {
		t.Fatalf("the check after the restart answered %v", last)
	}

	// Another setup, and the draft goes on. The preparations of an environment
	// are never made in the same second.
	f.ahead.Add(int64(time.Minute))
	e.Setup = "mkdir -p cache && echo second > cache/setup"
	if st = f.put("demo", e); st.State != machine.StatePreparing || st.Revision != e.Revision() || st.Drafts != 1 {
		t.Fatalf("a changed environment is %+v", st)
	}
	if st = f.until("demo", machine.StateReady); st.Drafts != 1 {
		t.Fatalf("a changed environment became %+v", st)
	}
	args = at(f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any))
	args.Command = "cat cache/setup src/app.go"
	if last, _ = f.run("demo", "workspace_exec", args); last["output"] != "second\npackage src // edited\n" {
		t.Fatalf("after another setup the command answered %v", last)
	}

	// Another branch would lose the draft.
	other := e
	other.Base = "next"
	if code, text := f.do(http.MethodPut, machine.PathEnvironments+"/demo", other); code != http.StatusConflict || !strings.HasPrefix(text, "1 draft is open, ") {
		t.Fatalf("another branch answered %d %s", code, text)
	}
	args = at(f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any))
	args.Command = "cat cache/setup"
	if last, _ = f.run("demo", "workspace_exec", args); last["output"] != "second\n" {
		t.Fatalf("after a change that was refused the command answered %v", last)
	}
	if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusNoContent {
		t.Fatalf("DELETE answered %d %s", code, text)
	}
	if left, _ := os.ReadDir(filepath.Join(f.state, "environments")); len(left) != 0 {
		t.Fatalf("files stay: %v", left)
	}
	if code, _ := f.do(http.MethodGet, machine.PathEnvironments+"/demo", nil); code != http.StatusNotFound {
		t.Fatalf("a removed environment answered %d", code)
	}
}

func TestAgentEnvironmentLife(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	walk(t, newAgentFixture(t, d), demoEnvironment(), "true")
	if names := d.names(); len(names) != 0 || len(d.images) != 1 {
		t.Fatalf("after the removal Docker holds %v and %d images", names, len(d.images))
	}
}

// The same life directly on the machine, which has no Docker.
func TestAgentHostEnvironmentLife(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	e.Runtime, e.Setup = machine.RuntimeHost, e.Setup+` && echo kept > ~/tool`
	walk(t, f, e, `grep -q kept ~/tool && test "$(pwd -P)" != /workspace`)
	// The agent looks for what it left in Docker, and puts nothing there.
	d.mu.Lock()
	defer d.mu.Unlock()
	if slices.ContainsFunc(d.calls, func(args []string) bool {
		return args[0] != "version" && args[0] != "ps" && args[0] != "info" && args[1] != "ls"
	}) {
		t.Fatalf("an environment on the machine asked Docker for %q", d.calls)
	}
	// The packages are for the machine's own package manager.
	e.Packages = []string{"make", "gcc", "make"}
	if p := setupOf(e); !slices.Equal(p.Packages, []string{"gcc", "make"}) {
		t.Fatalf("the setup installs %q", p.Packages)
	}
	h := &hosted{saved: savedEnvironment{Environment: e}}
	if detail, log := h.setupFailure("the packages could not be installed. `apt-get install gcc` ended with exit code 100: E: no gcc", "before"); log != "E: no gcc" ||
		detail != "The packages could not be installed. `apt-get install gcc` ended with exit code 100." {
		t.Fatalf("a failed package becomes %q with %q", detail, log)
	}
}

func TestAgentChangesTheRuntime(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
	revision := draft["revision"]
	shows := func(runtime machine.Runtime) {
		t.Helper()
		last, status := f.run("demo", "workspace_exec", workspaceArgs{Task: draft["task"].(string), Revision: int(revision.(float64)), Command: "cat cache/setup"})
		if last["output"] != "first\n" || f.agent.get("demo").store.config.Worktree.Runtime != string(runtime) {
			t.Fatalf("with %s the command answered %v", runtime, last)
		}
		revision = status["checkpoint"].(map[string]any)["revision"]
	}
	shows(machine.RuntimeDocker)
	e.Runtime = machine.RuntimeHost
	f.put("demo", e)
	if st := f.until("demo", machine.StateReady); st.Drafts != 1 {
		t.Fatalf("on the machine the environment is %+v", st)
	}
	shows(machine.RuntimeHost)
	if names := d.names(); len(names) != 0 || len(d.images) != 1 {
		t.Fatalf("Docker still holds %v and %d images", names, len(d.images))
	}
	f.restart()
	f.until("demo", machine.StateReady)
	shows(machine.RuntimeHost)
	e.Runtime = machine.RuntimeDocker
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	shows(machine.RuntimeDocker)
	if left, _ := os.ReadDir(filepath.Join(f.state, "environments", "demo", "tasks", "host", "images")); len(left) != 0 {
		t.Fatalf("prepared checkouts stay: %v", left)
	}
}

func TestAgentPutChangesOnlyWhatDiffers(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	e.Image = "registry.example.com/tools:1"
	f.put("demo", e)
	first := f.until("demo", machine.StateReady)
	if st := f.put("demo", e); st.State != machine.StateReady || !st.PreparedAt.Equal(*first.PreparedAt) {
		t.Fatalf("the same environment became %+v", st)
	}
	e.CPUs, e.Network = 1, true
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	cfg := f.agent.get("demo").store.config.Worktree
	if cfg.CPUs != "1" || cfg.Memory != "4096m" || !cfg.CommandNetwork {
		t.Fatalf("the limits became %+v", cfg)
	}
	for _, tool := range f.agent.get("demo").store.tools() {
		run := tool.Name == "workspace_exec" || tool.Name == "workspace_check"
		if strings.Contains(tool.Description, "offline") || run && !strings.Contains(tool.Description, "with network access") {
			t.Errorf("with network %s says %s", tool.Name, tool.Description)
		}
	}
	if d.count("commit") != 1 {
		t.Fatal("other limits do not call for another preparation")
	}

	// Asked for by hand, everything is made anew.
	if code, text := f.do(http.MethodPost, machine.PathEnvironments+"/demo"+machine.PathPrepare, nil); code != http.StatusOK || !strings.Contains(text, `"state":"preparing"`) {
		t.Fatalf("prepare answered %d %s", code, text)
	}
	if st := f.until("demo", machine.StateReady); st.PreparedAt.Before(*first.PreparedAt) || d.count("commit") != 2 || d.count("pull") != 2 {
		t.Fatalf("a preparation by hand left %+v", st)
	}

	// Without drafts another branch is a new start.
	runTestGit(t, f.repo.remote, "branch", "next")
	e.Base = "next"
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	if got := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"}); got["base"] != "next" {
		t.Fatalf("workspace_open answered %v", got)
	}
}

func TestAgentPackages(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	d.lacks = "git user workspace"
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	e.Packages = []string{"make", "no-such-tool", "gcc"}
	f.put("demo", e)
	st := f.until("demo", machine.StateFailed)
	if st.Detail != "The system package no-such-tool cannot be installed. Check its name for Ubuntu 24.04. The agent tries again 15 minutes after this." || !strings.Contains(st.Log, "no-such-tool") {
		t.Fatalf("a wrong package gives %+v", st)
	}
	// Reading and editing work, and a command says why it cannot.
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
	args := workspaceArgs{Task: draft["task"].(string), Revision: 1, Command: "true"}
	if _, err := f.tool("demo", "workspace_exec", args); err == nil || !strings.Contains(err.Error(), "no-such-tool") {
		t.Fatalf("a command answered %v", err)
	}
	e.Packages = []string{"make", "gcc", "make"}
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	image := f.agent.get("demo").saved.Image
	if built := d.images[image].labels["built"]; built != "gcc make" {
		t.Fatalf("the image has %q", built)
	}
	// Another environment with the same packages shares the image.
	f.put("other", e)
	f.until("other", machine.StateReady)
	if got := f.agent.get("other").saved.Image; got != image {
		t.Fatalf("two images for the same packages: %s and %s", got, image)
	}
	for _, id := range []string{"demo", "other"} {
		if d.images[image] == nil {
			t.Fatal("an image went that an environment uses")
		}
		if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/"+id, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE answered %d %s", code, text)
		}
	}
	if d.images[image] != nil {
		t.Fatal("an image stays that nothing uses")
	}
}

// Environments that name no image share one, which is built once.
func TestAgentDefaultImage(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	builds := func(script string) (n int) {
		d.mu.Lock()
		defer d.mu.Unlock()
		for _, args := range d.calls {
			if args[0] == "run" && slices.Contains(args, script) {
				n++
			}
		}
		return n
	}
	d.fails = &failedBuild{"curl: (6) Could not resolve host: github.com", 96}
	e := demoEnvironment()
	f.put("one", e)
	for name, c := range map[string]struct {
		fails failedBuild
		want  string
	}{
		"no network":        {failedBuild{"curl: (6) Could not resolve host: github.com", 96}, "The image could not be built, as mise cannot be downloaded."},
		"no mirror":         {failedBuild{"E: Failed to fetch", 90}, "The image could not be built, as its system packages cannot be downloaded."},
		"other file":        {failedBuild{"", 97}, "The image could not be built: the download of mise is not the file that was expected."},
		"no space for APT":  {failedBuild{"E: You don't have enough free space in /var/cache/apt/archives/.", 95}, "The machine's disk is nearly full."},
		"no space for curl": {failedBuild{"curl: (23) Failure writing output to destination", 99}, "The machine's disk is nearly full."},
		"no space":          {failedBuild{"cannot copy: No space left on device", 95}, "The machine's disk is nearly full."},
	} {
		d.mu.Lock()
		d.fails = &c.fails
		d.mu.Unlock()
		if code, text := f.do(http.MethodPost, machine.PathEnvironments+"/one"+machine.PathPrepare, nil); code != http.StatusOK {
			t.Fatalf("prepare answered %d %s", code, text)
		}
		if st := f.until("one", machine.StateFailed); !strings.HasPrefix(st.Detail, c.want) {
			t.Errorf("%s gives %q", name, st.Detail)
		}
	}
	d.mu.Lock()
	d.fails = nil
	d.mu.Unlock()
	failed := builds(defaultBuild)

	// Three are set up at the same time, two of them with packages.
	e.CPUs = 1
	with := e
	with.Packages = []string{"make"}
	f.put("one", e)
	f.put("two", with)
	f.put("three", with)
	for _, id := range []string{"one", "two", "three"} {
		f.until(id, machine.StateReady)
	}
	d.mu.Lock()
	for _, args := range d.calls {
		if args[0] != "commit" {
			continue
		}
		for _, name := range proxyVariables {
			if strings.Contains(args[len(args)-1], "-base:") || strings.Contains(args[len(args)-1], "-default:") {
				if !slices.Contains(args, "--change=ENV "+name+"=") {
					t.Errorf("an image keeps the container's %s: %q", name, args)
				}
			}
		}
	}
	d.mu.Unlock()
	if n, m := builds(defaultBuild)-failed, builds(imageBuild); n != 1 || m != 1 {
		t.Errorf("the image was built %d times and its packages %d times", n, m)
	}
	tag := defaultImagePrefix + defaultRecipe()[:32] + "-" + f.agent.images.owner
	d.mu.Lock()
	if d.refs[tag] != f.agent.get("one").saved.Image {
		t.Errorf("an environment without an image has %s", f.agent.get("one").saved.Image)
	}
	// One of an earlier recipe, and one that another agent uses too.
	d.refs[defaultImagePrefix+"old-"+f.agent.images.owner] = d.refs[tag]
	other := defaultImagePrefix + defaultRecipe()[:32] + "-other"
	d.refs[other] = d.refs[tag]
	d.mu.Unlock()
	for _, id := range []string{"one", "two", "three"} {
		if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/"+id, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE answered %d %s", code, text)
		}
	}
	d.mu.Lock()
	if left := slices.Sorted(maps.Keys(d.refs)); len(left) != 3 || !slices.Contains(left, other) {
		t.Errorf("Docker has the images %q", left)
	}
	d.mu.Unlock()

	// What the other agent built serves this one.
	f.put("four", e)
	f.until("four", machine.StateReady)
	if n := builds(defaultBuild) - failed; n != 1 {
		t.Errorf("an image that is there was built %d times", n)
	}
}

func TestAgentSaysWhyAnEnvironmentIsNotReady(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	e.Setup = "echo looking; echo the compiler is missing >&2; exit 3"
	f.put("setup", e)
	st := f.until("setup", machine.StateFailed)
	if st.Detail != "The setup command ended with exit code 3. The agent tries again 15 minutes after this." || st.Log != "looking\nthe compiler is missing" {
		t.Fatalf("a failed setup gives %+v", st)
	}

	e.Setup = "echo building; kill -9 $$"
	f.put("killed", e)
	if st = f.until("killed", machine.StateFailed); !strings.HasPrefix(st.Detail, "The setup command was killed, most likely for using more than ") ||
		!strings.HasSuffix(st.Detail, " of memory. Give it more memory, or let it do less at once. The agent tries again 15 minutes after this.") || st.Log != "building" {
		t.Fatalf("a setup that was killed gives %+v", st)
	}

	e = demoEnvironment()
	e.Image = "registry.example.com/none:1"
	f.put("image", e)
	if st = f.until("image", machine.StateFailed); !strings.HasPrefix(st.Detail, "The container image registry.example.com/none:1 cannot be downloaded: ") {
		t.Fatalf("a missing image gives %+v", st)
	}

	// It says so before it makes an image, which takes minutes.
	e = demoEnvironment()
	e.Base, e.Packages = "nowhere", []string{"gcc"}
	f.put("branch", e)
	if st = f.until("branch", machine.StateFailed); !strings.HasPrefix(st.Detail, unreadRepository+": team/project, branch nowhere. It has no such branch.") {
		t.Fatalf("a missing branch gives %+v", st)
	}
	packages := func() int {
		d.mu.Lock()
		defer d.mu.Unlock()
		n := 0
		for _, args := range d.calls {
			if args[0] == "run" && slices.Contains(args, "gcc") {
				n++
			}
		}
		return n
	}
	if n := packages(); n != 0 {
		t.Errorf("for a missing branch %d images were made", n)
	}
	e.Base = "nowhere-else"
	f.put("branch", e)
	waitFor(t, func() bool {
		st = f.status("branch")
		return st.State == machine.StateFailed && strings.Contains(st.Detail, "nowhere-else")
	})
	if n := packages(); n != 0 {
		t.Errorf("for another missing branch %d images were made", n)
	}
	e.Base = "main"
	f.put("branch", e)
	f.until("branch", machine.StateReady)
	if n := packages(); n != 1 {
		t.Errorf("for a branch that is there %d images were made", n)
	}

	f.free.Store(1 << 30)
	f.put("disk", demoEnvironment())
	if st = f.until("disk", machine.StateFailed); !strings.HasPrefix(st.Detail, "The machine's disk is nearly full.") {
		t.Fatalf("a full disk gives %+v", st)
	}
	f.free.Store(100 << 30)

	d.down.Store(true)
	f.put("docker", demoEnvironment())
	if st = f.until("docker", machine.StateFailed); st.Detail != "Docker is installed, but it is not running. Start it." {
		t.Fatalf("Docker that is not running gives %+v", st)
	}
	d.down.Store(false)
	f.until("docker", machine.StateReady)
}

// The owner learns what of the setup's work commands do not see.
func TestAgentSaysWhatOfASetupIsUndone(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	e.Setup += " && mkdir .venv && echo tool > .venv/tool && echo changed >> src/check.sh"
	f.put("demo", e)
	if st := f.until("demo", machine.StateReady); st.Detail != "The setup changed files that Git tracks. They are again as they are on the branch: src/check.sh." {
		t.Fatalf("the environment is %+v", st)
	}
	failed := preparationFailure{at: time.Now()}
	for count, want := range map[int]string{1: "15 minutes", 2: "30 minutes", 3: "an hour", 4: "2 hours", 9: "6 hours"} {
		if failed.count = count; failed.again() != " The agent tries again "+want+" after this." {
			t.Errorf("failure %d says %q", count, failed.again())
		}
	}
}

// A failed preparation after a good one leaves the environment usable.
func TestAgentKeepsTheLastPreparation(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	broken := filepath.Join(t.TempDir(), "broken")
	e.Setup += "; test ! -e " + broken
	f.put("demo", e)
	first := f.until("demo", machine.StateReady)
	if err := os.WriteFile(broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.do(http.MethodPost, machine.PathEnvironments+"/demo"+machine.PathPrepare, nil)
	st := f.until("demo", machine.StateReady)
	if !st.PreparedAt.Equal(*first.PreparedAt) || st.Detail != "The last preparation failed, and the one before it is in use. The setup command ended with exit code 1." {
		t.Fatalf("after a failed preparation by hand the environment is %+v", st)
	}

	// Other settings that fail leave no preparation for new work, and the
	// drafts keep theirs.
	const goesOn = " Open drafts go on in the last preparation that worked."
	e.Setup += " # again"
	f.put("demo", e)
	if st = f.until("demo", machine.StateFailed); st.Detail != "The setup command ended with exit code 1. The agent tries again 15 minutes after this." {
		t.Fatalf("without a draft the environment is %+v", st)
	}
	args := workspaceArgs{Task: f.open("demo"), Revision: 1, Command: "cat cache/setup"}
	if st = f.status("demo"); st.State != machine.StateFailed || !strings.HasSuffix(st.Detail, " after this."+goesOn) {
		t.Fatalf("with a draft the environment is %+v", st)
	}
	if last, _ := f.run("demo", "workspace_exec", args); last["exitCode"] != 0.0 || !strings.HasPrefix(last["output"].(string), "first\n") {
		t.Fatalf("the draft does not go on: %v", last)
	}
	e.Packages = []string{"no-such-compiler"}
	f.put("demo", e)
	waitFor(t, func() bool {
		st = f.status("demo")
		return st.State == machine.StateFailed && strings.Contains(st.Detail, "no-such-compiler") && strings.HasSuffix(st.Detail, goesOn)
	})
}

func TestAgentChangeWaitsForACommand(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
	done := filepath.Join(t.TempDir(), "done")
	args := workspaceArgs{Task: draft["task"].(string), Revision: 1, Background: true, Command: awaits(done) + "cat cache/setup"}
	// The server names an address for the end of each run in the background. The
	// machine needs no way to it.
	args.CallbackURL, args.CallbackToken = "http://substrate.invalid/webhooks/sandbox/r1/w1", strings.Repeat("a", 32)
	f.must("demo", "workspace_exec", args)
	e.Setup = "mkdir -p cache && echo second > cache/setup"
	f.put("demo", e)
	waitFor(t, func() bool { return f.status("demo").Detail == "The new settings apply when the running commands end." })
	if err := os.WriteFile(done, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.until("demo", machine.StateReady)
	saved := f.must("demo", "workspace_status", workspaceArgs{})
	if out := saved["lastExec"].(map[string]any); out["output"] != "first\n" {
		t.Fatalf("the command that ran over the change answered %v", out)
	}
}

func TestAgentPreparationStops(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	hold := make(chan struct{})
	d.hold.Store(&hold)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	f.put("demo", e)
	waitFor(t, func() bool { return strings.HasPrefix(f.status("demo").Detail, "The setup is running. ") })
	// Other settings do not wait for the end of a setup that is of no use.
	e.Setup = "mkdir -p cache && echo quick > cache/tools"
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	e = demoEnvironment()
	f.put("demo", e)
	waitFor(t, func() bool { return strings.HasPrefix(f.status("demo").Detail, "The setup is running. ") })
	if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusNoContent {
		t.Fatalf("DELETE during a preparation answered %d %s", code, text)
	}
	if names := d.names(); len(names) != 0 || len(d.images) != 1 {
		t.Fatalf("Docker holds %v and %d images", names, len(d.images))
	}
}

// A new version of the agent brings another default image.
func TestAgentMovesToAnotherDefaultImage(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	f.agent.close()
	f.recipe = strings.Repeat("e", 64)
	f.start()
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	f.open("demo")
	tags := func() (all []string) {
		d.mu.Lock()
		defer d.mu.Unlock()
		for ref := range d.refs {
			if strings.HasPrefix(ref, defaultImagePrefix) {
				all = append(all, strings.TrimPrefix(ref, defaultImagePrefix))
			}
		}
		return all
	}
	if got := tags(); len(got) != 1 || !strings.HasPrefix(got[0], f.recipe[:32]) {
		t.Fatalf("Docker has the default images %q", got)
	}
	f.agent.close()
	f.recipe = ""
	f.start()
	waitFor(t, func() bool {
		got := tags()
		return len(got) == 1 && strings.HasPrefix(got[0], defaultRecipe()[:32])
	})
	if st := f.until("demo", machine.StateReady); st.Drafts != 1 {
		t.Errorf("the environment is %+v", st)
	}
}

// A removal that Docker does not allow goes on with the next request.
func TestAgentRemovalGoesOn(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	d.down.Store(true)
	if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusInternalServerError || !strings.HasPrefix(text, "the environment could not be removed.") {
		t.Fatalf("DELETE without Docker answered %d %s", code, text)
	}
	if _, err := f.tool("demo", "workspace_status", workspaceArgs{}); err == nil {
		t.Fatal("an environment answers while it is removed")
	}
	d.down.Store(false)
	if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusNoContent {
		t.Fatalf("the second DELETE answered %d %s", code, text)
	}
	if code, _ := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusNoContent {
		t.Fatal("DELETE of nothing fails")
	}
	if len(d.images) != 1 {
		t.Fatalf("Docker holds %d images", len(d.images))
	}
}

func TestAgentKeepsVariablesInMemory(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	header := func(list ...machine.Variable) string {
		raw, err := json.Marshal(list)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(raw)
	}
	secret := header(machine.Variable{Name: "REGISTRY_TOKEN", Value: "invented-value", Secret: true})
	hold := make(chan struct{})
	d.hold.Store(&hold)
	f.put("demo", demoEnvironment(), machine.VariablesHeader, secret)
	raw, err := os.ReadFile(filepath.Join(f.state, "environments", "demo", environmentFile))
	if err != nil || !strings.Contains(string(raw), "REGISTRY_TOKEN") || strings.Contains(string(raw), "invented-value") {
		t.Fatalf("the environment's file holds %s, %v", raw, err)
	}
	// Without the values the setup would fail for a reason that is not its own.
	f.restart()
	waitFor(t, func() bool {
		return f.status("demo").Detail == "Waiting for the server to send the environment's variables again."
	})
	close(hold)
	f.put("demo", demoEnvironment(), machine.VariablesHeader, secret)
	f.until("demo", machine.StateReady)
	for _, bad := range []string{"%", header(machine.Variable{Name: "A B"}), header(machine.Variable{Name: "A"}, machine.Variable{Name: "A"}), header(machine.Variable{Name: "A", Value: "\x00"})} {
		if code, _ := f.do(http.MethodPut, machine.PathEnvironments+"/demo", demoEnvironment(), machine.VariablesHeader, bad); code != http.StatusBadRequest {
			t.Errorf("variables %q answered %d", bad, code)
		}
	}
}

func TestAgentRefusals(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	path := machine.PathEnvironments + "/demo"
	for name, change := range map[string]func(*machine.Environment){
		"a runtime from the future": func(e *machine.Environment) { e.Runtime = "moon" },
		"no repository":             func(e *machine.Environment) { e.Repository = "" },
		"a branch with a flag":      func(e *machine.Environment) { e.Base = "--upload-pack=x" },
		"a branch of another kind":  func(e *machine.Environment) { e.Base = "main:refs/heads/other" },
		"a branch outside":          func(e *machine.Environment) { e.Base = "../../config" },
		"a branch with a line":      func(e *machine.Environment) { e.Base = "main\n--all" },
		"a repository with a flag":  func(e *machine.Environment) { e.Repository = "--upload-pack=x/project" },
		"a repository elsewhere":    func(e *machine.Environment) { e.Repository = "ext::sh -c id/project" },
		"a repository outside":      func(e *machine.Environment) { e.Repository = "team/.." },
		"a repository with a line":  func(e *machine.Environment) { e.Repository = "team/project\n" },
		"a folder outside":          func(e *machine.Environment) { e.Directory = "../other" },
		"a folder with a command":   func(e *machine.Environment) { e.Directory = ":(exclude)src" },
		"a folder of Git's":         func(e *machine.Environment) { e.Directory = ".git/hooks" },
		"a package to remove":       func(e *machine.Environment) { e.Packages = []string{"make-"} },
		"a machine's one to remove": func(e *machine.Environment) { e.Runtime, e.Packages = machine.RuntimeHost, []string{"make-"} },
		"a machine's with a flag":   func(e *machine.Environment) { e.Runtime, e.Packages = machine.RuntimeHost, []string{"--root=/"} },
		"an image with a flag":      func(e *machine.Environment) { e.Image = "--privileged" },
		"a package with a flag":     func(e *machine.Environment) { e.Packages = []string{"-y"} },
		"a package with a command":  func(e *machine.Environment) { e.Packages = []string{"make;id"} },
		"too many packages":         func(e *machine.Environment) { e.Packages = slices.Repeat([]string{"make"}, 101) },
		"an input outside":          func(e *machine.Environment) { e.SetupInputs = []string{"/etc/passwd"} },
		"a long setup":              func(e *machine.Environment) { e.Setup = strings.Repeat("a", 8<<10+1) },
		"a day of setup":            func(e *machine.Environment) { e.SetupMinutes = 1440 },
		"negative memory":           func(e *machine.Environment) { e.MemoryGiB = -1 },
	} {
		e := demoEnvironment()
		change(&e)
		if code, text := f.do(http.MethodPut, path, e); code != http.StatusBadRequest || strings.TrimSpace(text) == "" {
			t.Errorf("%s answered %d %q", name, code, text)
		}
	}
	long := strings.Repeat("a", 4<<10+1)
	for name, change := range map[string]func(*machine.Environment){
		"setup command is too long. It has 8193 bytes, and 8192": func(e *machine.Environment) { e.Setup = strings.Repeat("a", 8<<10+1) },
		"start command is too long. It has 4097 bytes, and 4096": func(e *machine.Environment) { e.Start = long },
		"check command is too long. It has 4097 bytes, and 4096": func(e *machine.Environment) { e.Check = long },
	} {
		e := demoEnvironment()
		change(&e)
		if _, text := f.do(http.MethodPut, path, e); text != "The "+name+" are the most. Put it into a script in the repository and run that.\n" {
			t.Errorf("a long command answered %q", text)
		}
	}
	for name, body := range map[string]string{"an unknown field": `{"runtime":"docker","privileged":true}`, "two values": `{} {}`, "a large body": `{"setup":"` + strings.Repeat("a", maxAgentBody) + `"}`} {
		if code, _ := f.do(http.MethodPut, path, body); code != http.StatusBadRequest {
			t.Errorf("%s answered %d", name, code)
		}
	}
	if code, _ := f.do(http.MethodPut, machine.PathEnvironments+"/-x", demoEnvironment()); code != http.StatusBadRequest {
		t.Errorf("a wrong id answered %d", code)
	}
	if code, _ := f.do(http.MethodPut, path, demoEnvironment(), "Origin", "https://example.com"); code != http.StatusForbidden {
		t.Errorf("a browser's request answered %d", code)
	}
	pin := agentgithub.CheckoutPin("team/other", "main", ".")
	if code, _ := f.do(http.MethodPut, path, demoEnvironment(), checkoutHeader, "an-invented-token", checkoutPinHeader, pin); code != http.StatusBadRequest {
		t.Errorf("a token for another repository answered %d", code)
	}
	if code, text := f.do(http.MethodGet, machine.PathEnvironments, nil); code != http.StatusOK || strings.TrimSpace(text) != "[]" {
		t.Errorf("after refusals the list is %d %s", code, text)
	}
	id := url.PathEscape("A/b") // It is no name of a folder.
	f.put(id, demoEnvironment())
	f.until(id, machine.StateReady)
	f.restart()
	if st := f.until(id, machine.StateReady); st.ID != "A/b" {
		t.Errorf("the environment came back as %s", st.ID)
	}
}

// Names that a repository may have and that read like options stay names.
func TestAgentTakesNoNameForAnOption(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	const folder = "--output=pwned"
	f.repo.commit(map[string]string{folder + "/-rf": "one\n", folder + "/--exec=id": "two\n"})
	runTestGit(t, f.repo.remote, "branch", "_--upload-pack")
	e := demoEnvironment()
	e.Base, e.Directory, e.SetupInputs = "_--upload-pack", folder, []string{folder + "/-rf", "--stdin"}
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
	args := workspaceArgs{Task: draft["task"].(string), Revision: 1, Path: folder + "/-rf", Content: strPtr("three\n")}
	edited := f.must("demo", "workspace_edit", args)
	args = workspaceArgs{Task: args.Task, Revision: int(edited["revision"].(float64)), Query: "--files-with-matches"}
	if found, err := f.tool("demo", "workspace_search", args); err != nil || strings.Contains(fmt.Sprint(found), "pwned") {
		t.Errorf("a search answered %v, %v", found, err)
	}
	args.Query, args.Command = "", "cat -- "+folder+"/*"
	if last, _ := f.run("demo", "workspace_exec", args); last["output"] != "two\nthree\n" {
		t.Errorf("a command answered %v", last)
	}
	err := filepath.WalkDir(f.state, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Name() == "pwned" {
			t.Errorf("a name was taken for an option and made %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("pwned"); err == nil {
		t.Error("a name was taken for an option and made a file")
	}
}

func TestAgentInfo(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	code, text := f.do(http.MethodGet, machine.PathInfo, nil)
	var info machine.Info
	f.decode(text, &info)
	if code != http.StatusOK || info.Protocol != machine.Protocol || info.Version == "" || info.CPUs < 1 || info.MemoryBytes == 0 || info.DiskFreeBytes == 0 ||
		info.Runtimes[machine.RuntimeDocker] != (machine.RuntimeState{Available: true, Version: "29.0.0"}) ||
		!info.Runtimes[machine.RuntimeHost].Available || info.Runtimes[machine.RuntimeAgentSubstrate].Detail != "Agent Substrate's command line tool, kubectl-ate, is not installed on this machine." {
		t.Fatalf("Info is %d %s", code, text)
	}
	for said, want := range map[string]string{
		"permission denied while trying to connect to the docker API at unix:///var/run/docker.sock": "Docker is installed, but this user may not use it. Add it to the docker group.",
		"Cannot connect to the Docker daemon at unix:///var/run/docker.sock.":                        "Docker is installed, but it is not running. Start it.",
		"first\nsomething new": "Docker is installed, but it does not work: something new",
	} {
		got := dockerState(t.Context(), func(_ context.Context, _ []string, _ io.Reader, _, stderr io.Writer, _ ...string) error {
			fmt.Fprintln(stderr, said)
			return fakeExit(1)
		})
		if got.Available || got.Detail != want {
			t.Errorf("%q becomes %+v", said, got)
		}
	}
	if got := dockerState(t.Context(), func(context.Context, []string, io.Reader, io.Writer, io.Writer, ...string) error {
		return &exec.Error{Name: "docker", Err: exec.ErrNotFound}
	}); got.Detail != "Docker is not installed on this machine." {
		t.Errorf("no docker program becomes %+v", got)
	}
}

func TestSharedLimits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cpus      float64
		memory    int
		has       float64
		total     uint64
		wantCPUs  string
		wantBytes string
	}{
		{0, 0, 8, 32 << 30, "4", "16384m"},
		{0, 0, 2, 4 << 30, "2", "2048m"},
		{0, 0, 1, 2 << 30, "1", "1536m"},
		{2.5, 6, 8, 32 << 30, "2.5", "6144m"},
		{64, 512, 8, 32 << 30, "8", "32768m"},
		{0, 0, 0.5, 2 << 30, "0.5", "1536m"},
	} {
		cpus, memory := sharedLimits(machine.Environment{CPUs: c.cpus, MemoryGiB: c.memory}, c.has, c.total)
		if cpus != c.wantCPUs || memory != c.wantBytes {
			t.Errorf("%+v gives %s and %s", c, cpus, memory)
		}
	}
}

func TestAgentHoldsItsFolderAndSocket(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	a, err := newAgent(state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newAgent(state); err == nil {
		t.Fatal("two agents share a folder")
	}
	a.close()
	if a, err = newAgent(state); err != nil {
		t.Fatal(err)
	}
	defer a.close()

	// Sockets have short paths.
	dir, err := os.MkdirTemp("/tmp", "sbm-c-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "s")
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- serveSocket(ctx, path, a.handler()) }()
	waitFor(t, func() bool { _, err := os.Stat(path); return err == nil })
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the socket is %v, %v", info.Mode(), err)
	}
	if _, err := listenPrivately(t.Context(), path); err == nil {
		t.Fatal("two agents share a socket")
	}
	cancel()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenPrivately(t.Context(), file); err == nil {
		t.Fatal("a file was taken for a socket")
	}
}

func TestAgentArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{},
		{"--state", "x"},
		{"--socket", "x"},
		{"--state", "x", "--socket", "y", "--connect", "https://example.com", "--token-file", "z"},
		{"--state", "x", "--connect", "https://example.com"},
		{"--state", "x", "--socket", "y", "--token-file", "z"},
		{"--state", "x", "--socket", "y", "extra"},
	} {
		if err := runAgent(args); err == nil || err.Error() != agentUsage {
			t.Errorf("%q gives %v", args, err)
		}
	}
}

// TestAgentDocker walks through an environment's life on a real Docker daemon,
// with the default image, a package on top of it, a tool from mise and network.
func TestAgentDocker(t *testing.T) {
	if os.Getenv("SUBSTRATE_TEST_AGENT_DOCKER") == "" {
		t.Skip("set SUBSTRATE_TEST_AGENT_DOCKER to use the local Docker daemon and its network")
	}
	f := newAgentFixture(t, nil)
	list := func(kind ...string) string {
		var out bytes.Buffer
		if err := runDocker(t.Context(), nil, nil, &out, io.Discard, kind...); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	// Other agents on this machine have containers too.
	tasks := filepath.Join(f.agent.dir, environmentFolder("demo"), tasksFolder)
	left := func() string {
		return list("ps", "--all", "--quiet", "--filter=label="+guestWorkerLabel+"="+guestsID(tasks)) +
			list("ps", "--all", "--quiet", "--filter=label="+baseAgentLabel+"="+f.agent.images.owner)
	}
	e := demoEnvironment()
	e.Packages = []string{"tree", "no-such-package-here"}
	f.put("demo", e)
	if st := f.until("demo", machine.StateFailed); !strings.Contains(st.Detail, "The system package no-such-package-here cannot be installed") {
		t.Fatalf("a wrong package gives %+v", st)
	}
	e.Packages = []string{"tree"}
	e.Setup += ` && printf '[tools]\nshfmt = "3.12.0"\n' > cache/mise.toml && cd cache && mise install`
	began := time.Now()
	walk(t, f, e, `test "$(id -u):$(id -g)" = 65532:65532 && tree --version && (cd cache && shfmt --version) &&
		cc --version && python3 -m venv ~/venv && ~/venv/bin/pip --version && echo '{"a":1}' | jq .a && rg --version &&
		! ls /sys/class/net | grep -q eth`)
	t.Logf("the walk took %s", time.Since(began).Round(time.Second))
	if after := left(); after != "" {
		t.Errorf("containers stay:\n%s", after)
	}
}
