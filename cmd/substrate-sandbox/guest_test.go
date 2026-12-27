package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

// fakeDocker stands in for the docker command. A container is a folder with a
// home and a workspace, an image is a copy of such a folder, and what runs in a
// container runs on the test's host, with its shell and its Git.
type fakeDocker struct {
	t   *testing.T
	dir string

	mu         sync.Mutex
	made       int
	images     map[string]*fakeGuest
	containers map[string]*fakeGuest
	calls      [][]string
	refuse     func(args []string) error // a test sets it to break a call
}

type fakeGuest struct {
	dir     string
	image   string
	labels  map[string]string
	running bool
}

// fakeExit is a command's exit code, as os/exec gives it.
type fakeExit int

func (e fakeExit) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e fakeExit) ExitCode() int { return int(e) }

func newFakeDocker(t *testing.T, image string) *fakeDocker {
	t.Helper()
	d := &fakeDocker{t: t, dir: t.TempDir(), images: map[string]*fakeGuest{}, containers: map[string]*fakeGuest{}}
	base := d.folder()
	for _, name := range []string{"home", "workspace"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d.images[image] = &fakeGuest{dir: base, labels: map[string]string{}}
	return d
}

func (d *fakeDocker) folder() string {
	d.made++
	return filepath.Join(d.dir, strconv.Itoa(d.made))
}

func (d *fakeDocker) copy(from *fakeGuest) string {
	to := d.folder()
	if out, err := exec.CommandContext(context.Background(), "cp", "-Rp", from.dir, to).CombinedOutput(); err != nil {
		d.t.Errorf("copy a container: %v: %s", err, out)
	}
	return to
}

func flagValues(args []string, flag string) []string {
	var out []string
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, flag+"="); ok {
			out = append(out, v)
		}
	}
	return out
}

func (d *fakeDocker) docker(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	d.calls = append(d.calls, args)
	refuse := d.refuse
	d.mu.Unlock()
	if refuse != nil {
		if err := refuse(args); err != nil {
			return err
		}
	}
	if args[0] == "exec" {
		return d.exec(ctx, env, stdin, stdout, stderr, args[1:])
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	last := args[len(args)-1]
	labeled := func(guests map[string]*fakeGuest) []string {
		key, value, _ := strings.Cut(strings.TrimPrefix(flagValues(args, "--filter")[0], "label="), "=")
		var out []string
		for _, name := range slices.Sorted(maps.Keys(guests)) {
			if guests[name].labels[key] == value {
				out = append(out, name)
			}
		}
		return out
	}
	switch strings.Join(args[:min(len(args), 2)], " ") {
	case "version --format={{.Server.Version}}":
		fmt.Fprintln(stdout, "29.0.0")
		return nil
	case "image ls":
		for _, id := range labeled(d.images) {
			fmt.Fprintln(stdout, id)
		}
		return nil
	case "image inspect":
		if d.images[last] == nil {
			return fakeExit(1)
		}
		return json.NewEncoder(stdout).Encode(d.images[last].labels)
	case "image rm":
		for _, c := range d.containers {
			if c.image == last {
				return fakeExit(1)
			}
		}
		if d.images[last] == nil {
			return fakeExit(1)
		}
		_ = os.RemoveAll(d.images[last].dir)
		delete(d.images, last)
		return nil
	case "container inspect":
		if d.containers[last] == nil {
			return fakeExit(1)
		}
		fmt.Fprintln(stdout, d.containers[last].labels[guestImageLabel])
		return nil
	}
	switch args[0] {
	case "info":
		fmt.Fprintln(stdout, fakeDockerRoot)
		return nil
	case "run":
		name, image := flagValues(args, "--name")[0], d.images[args[len(args)-2]]
		if image == nil || d.containers[name] != nil {
			return fakeExit(125)
		}
		c := &fakeGuest{dir: d.copy(image), image: args[len(args)-2], labels: maps.Clone(image.labels), running: true}
		for _, label := range flagValues(args, "--label") {
			key, value, _ := strings.Cut(label, "=")
			c.labels[key] = value
		}
		d.containers[name] = c
		return nil
	case "ps":
		for _, name := range labeled(d.containers) {
			c := d.containers[name]
			fmt.Fprintln(stdout, name, c.labels[guestScopeLabel], c.labels[guestImageLabel])
		}
		return nil
	case "commit":
		c := d.containers[args[len(args)-2]]
		if c == nil {
			return fakeExit(1)
		}
		image := &fakeGuest{dir: d.copy(c), labels: maps.Clone(c.labels)}
		for _, change := range flagValues(args, "--change") {
			key, value, _ := strings.Cut(strings.TrimPrefix(change, "LABEL "), "=")
			image.labels[key] = value
		}
		id := fmt.Sprintf("sha256:%064x", d.made)
		d.images[id] = image
		fmt.Fprintln(stdout, id)
		return nil
	case "start", "kill", "rm":
		c := d.containers[last]
		if c == nil {
			return fakeExit(1)
		}
		c.running = args[0] == "start"
		if args[0] == "rm" {
			_ = os.RemoveAll(c.dir)
			delete(d.containers, last)
		}
		return nil
	}
	d.t.Errorf("unexpected docker call: %q", args)
	return fakeExit(1)
}

func (d *fakeDocker) exec(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args []string) error {
	if args[0] == "--interactive" {
		args = args[1:]
	}
	var given []string
	for strings.HasPrefix(args[0], "--env=") {
		name := strings.TrimPrefix(args[0], "--env=")
		i := slices.IndexFunc(env, func(pair string) bool { return strings.HasPrefix(pair, name+"=") })
		if i < 0 {
			d.t.Errorf("the docker program does not have %s", name)
			return fakeExit(125)
		}
		given, args = append(given, env[i]), args[1:]
	}
	d.mu.Lock()
	c := d.containers[args[0]]
	up := c != nil && c.running
	d.mu.Unlock()
	if !up {
		fmt.Fprintln(stderr, "container is not running")
		return fakeExit(1)
	}
	args = args[1:]
	inner := ctx
	if args[0] == "/usr/bin/timeout" {
		seconds, err := strconv.Atoi(args[3])
		if err != nil {
			d.t.Errorf("unexpected time limit: %q", args)
		}
		var cancel context.CancelFunc
		inner, cancel = context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
		defer cancel()
		args = args[4:]
	}
	cmd := exec.CommandContext(inner, args[0], args[1:]...)
	cmd.Dir = filepath.Join(c.dir, "workspace")
	cmd.Env = []string{
		"HOME=" + filepath.Join(c.dir, "home"), "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir(),
		"LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	}
	cmd.Env = append(cmd.Env, given...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	// The end of a container ends all that runs in it. A busy machine has the
	// time to read the rest of the output, and a program that ends while
	// something that it left keeps the output open fails, as in the worker.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	err := cmd.Run()
	// A shell and the timeout command both tell of a kill this way.
	if killed := cmd.ProcessState != nil && cmd.ProcessState.ExitCode() < 0; ctx.Err() == nil && (killed || inner.Err() != nil) {
		return fakeExit(128 + 9)
	}
	return err
}

// count tells how many calls began with these words.
func (d *fakeDocker) count(words ...string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, call := range d.calls {
		if len(call) >= len(words) && slices.Equal(call[:len(words)], words) {
			n++
		}
	}
	return n
}

func (d *fakeDocker) names() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Sorted(maps.Keys(d.containers))
}

type guestFixture struct {
	*worktreeFixture
	docker     *fakeDocker                    // nil runs the real one
	cluster    *fakeCluster                   // where commands run in actors
	guest      string                         // the program for real actors
	login      func(context.Context) []string // of the user, where commands run on the machine
	systemdRun string                         // in the place of the machine's own, if set
	free       atomic.Uint64
	dockerFree atomic.Uint64 // on the disk where Docker keeps its containers
	looks      atomic.Int64  // above 0, the disk is full at that many looks from now
}

const (
	preparedTools  = "mkdir -p cache && echo ready > cache/tools"
	fakeDockerRoot = "/fake/docker"
)

// newGuestFixture is a worker whose profile prepares an image. The base ignores
// /cache/, where the tests keep build output, and its check is a script that a
// draft can change.
func newGuestFixture(t *testing.T, scope string, p preparation) *guestFixture {
	t.Helper()
	f := &guestFixture{worktreeFixture: newWorktreeFixture(t, true, scope)}
	f.docker = newFakeDocker(t, f.image)
	f.prepare(p)
	t.Cleanup(f.rest)
	return f
}

// rest waits for the background runs that a test let end by themselves. They
// write into its folders, which are removed after it.
func (f *guestFixture) rest() {
	atWork := func() bool {
		f.store.mu.Lock()
		defer f.store.mu.Unlock()
		return len(f.store.jobs) > 0
	}
	for until := time.Now().Add(10 * time.Second); atWork() && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *guestFixture) prepare(p preparation) {
	f.t.Helper()
	f.free.Store(100 << 30)
	f.dockerFree.Store(100 << 30)
	f.baseSHA = f.commit(map[string]string{".gitignore": "/cache/\n", "src/check.sh": "true\n"})
	f.configure(func(cfg *project) {
		cfg.Check, cfg.Worktree.Prepare = "sh src/check.sh", &p
	})
}

// configure restarts the worker with other settings.
func (f *guestFixture) configure(change func(*project)) {
	f.t.Helper()
	raw, err := os.ReadFile(f.configPath)
	if err != nil {
		f.t.Fatal(err)
	}
	var cfg project
	if err := json.Unmarshal(raw, &cfg); err != nil {
		f.t.Fatal(err)
	}
	change(&cfg)
	if raw, err = json.Marshal(cfg); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.configPath, raw, 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.restart()
}

func (f *guestFixture) restart() {
	f.t.Helper()
	f.worktreeFixture.restart()
	if g := f.store.guests; g != nil {
		if a, ok := g.rooms.(*actorRooms); ok {
			if f.cluster != nil {
				f.cluster.serve(a)
			} else {
				a.program = func() (string, error) { return f.guest, nil }
			}
		} else if f.docker != nil {
			g.rooms.(*dockerRooms).docker = f.docker.docker
		}
		if h, ok := g.rooms.(*hostRooms); ok {
			h.login = f.login
			h.systemdRun = cmp.Or(f.systemdRun, h.systemdRun)
			// Folders come and go in the background, and the test's own go at its end.
			f.t.Cleanup(h.behind.Wait)
		}
		g.look, g.free = 10*time.Millisecond, func(dir string) (uint64, error) {
			switch dir {
			case f.stateDir:
				if f.looks.Add(-1) == 0 {
					f.free.Store(0)
				}
				return f.free.Load(), nil
			case fakeDockerRoot:
				return f.dockerFree.Load(), nil
			}
			return 0, fs.ErrNotExist
		}
		g.adopt(f.t.Context())
	}
}

// look is the worker's look at the base branch, a minute after the last.
func (f *guestFixture) look() {
	f.t.Helper()
	f.now = f.now.Add(time.Minute)
	if err := f.store.guests.update(f.t.Context(), true); err != nil {
		f.t.Fatal(err)
	}
}

// ready opens a draft in a prepared sandbox.
func (f *guestFixture) ready(scope string) checkpoint {
	f.t.Helper()
	f.look()
	return openGoal(f.t, f.worktreeFixture, scope).checkpoint
}

func plainAnswer(raw any) map[string]any {
	if large, ok := raw.(mcp.LargeResult); ok {
		raw = large.Value
	}
	return raw.(map[string]any)
}

// run runs a command over the draft and answers with its exit code and output.
func (f *guestFixture) run(scope string, cp *checkpoint, command string, keep bool) (int, string) {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command, Keep: keep})
	if err != nil {
		f.t.Fatalf("%s: %v", command, err)
	}
	out := plainAnswer(raw)
	cp.Revision = out["revision"].(int)
	return out["exitCode"].(int), out["output"].(string)
}

// must runs a command that has to pass.
func (f *guestFixture) must(scope string, cp *checkpoint, command string) string {
	f.t.Helper()
	code, out := f.run(scope, cp, command, false)
	if code != 0 {
		f.t.Fatalf("%s ended with %d: %s", command, code, out)
	}
	return out
}

// delta is what the draft would publish.
func (f *guestFixture) delta(scope string) agentgithub.Delta {
	f.t.Helper()
	w, err := f.store.load(scope)
	if err != nil {
		f.t.Fatal(err)
	}
	d, err := f.store.worktreeDelta(f.t.Context(), scope, w)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

// guestStatus is what the tests read of a status answer.
type guestStatus struct {
	Checkpoint checkpoint      `json:"checkpoint"`
	LastExec   *result         `json:"lastExec"`
	Prepared   *preparedStatus `json:"prepared"`
}

func (f *guestFixture) status(scope string) (status guestStatus) {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		f.t.Fatal(err)
	}
	if large, ok := raw.(mcp.LargeResult); ok {
		raw = large.Value
	}
	text, err := json.Marshal(raw)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := json.Unmarshal(text, &status); err != nil {
		f.t.Fatal(err)
	}
	return status
}

func TestPreparedCommandSeesAnOrdinaryCheckout(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if got := f.must(scope, &cp, "git status --porcelain --branch"); got != "## substrate/draft\n" {
		t.Fatalf("a draft without edits differs from its base: %q", got)
	}
	cp = f.edit(scope, cp, "src/app.go", "package src // next\n")
	cp = f.edit(scope, cp, "src/a \"new\" file.go", "package src\n")
	cp = f.edit(scope, cp, "cache/pinned", "tracked although ignored\n")
	raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md", Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	cp = raw.(checkpoint)
	got := f.must(scope, &cp, `git status --porcelain
git rev-parse HEAD origin/main "$(git merge-base HEAD origin/main)"
git symbolic-ref HEAD
git diff --cached --name-only origin/main | wc -l | tr -d ' '
cat cache/tools
test -x src/run.sh && test ! -x src/app.go && test -L LINK.md && test -s big.bin && test -f .github/workflows/ci.yml`)
	want := "D  README.md\nA  cache/pinned\nA  \"src/a \\\"new\\\" file.go\"\nM  src/app.go\n" + strings.Repeat(f.baseSHA+"\n", 3) + "refs/heads/substrate/draft\n4\nready\n"
	if got != want {
		t.Fatalf("the checkout is not the draft on its base:\n%s\nwant:\n%s", got, want)
	}
	// The draft reached the container through its input alone.
	runs := 0
	for _, call := range f.docker.calls {
		if call[0] != "run" || flagValues(call, "--label")[1] == guestScopeLabel+"="+prepareScope {
			continue
		}
		runs++
		for _, flag := range []string{"--network=none", "--init", "--user=65532:65532", "--cap-drop=ALL", "--cap-add=SYS_PTRACE", "--security-opt=no-new-privileges", "--pull=never", "--memory=1g", "--memory-swap=1g", "--shm-size=1g", "--cpus=2", "--pids-limit=128", "--env=HTTPS_PROXY=", "--entrypoint=/bin/sleep"} {
			if !slices.Contains(call, flag) {
				t.Errorf("a draft's container lacks %s: %q", flag, call)
			}
		}
		if joined := strings.Join(call, " "); strings.Contains(joined, "--mount") || strings.Contains(joined, "--volume") || strings.Contains(joined, " -v") || strings.Contains(joined, f.dir) {
			t.Errorf("a draft's container sees the host: %q", call)
		}
		// It outlasts the longest command, which has two minutes here.
		if life := call[len(call)-1]; life != "720" {
			t.Errorf("a draft's container lives for %s seconds", life)
		}
	}
	if runs != 1 {
		t.Fatalf("two commands of one draft made %d containers", runs)
	}
	if f.docker.containers[f.store.guests.name(scope)].running {
		t.Fatal("the container runs on between two commands")
	}
	if left, _ := filepath.Glob(filepath.Join(f.stateDir, runPrefix+"*")); len(left) != 0 {
		t.Fatalf("copies of the draft were left behind: %v", left)
	}
	// The same draft is the same commit, whenever it is copied.
	d := f.delta(scope)
	_, one, err := f.store.guests.commitDraft(t.Context(), t.TempDir(), d)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, two, err := f.store.guests.commitDraft(t.Context(), t.TempDir(), d); err != nil || one != two || one == d.SHA {
		t.Fatalf("one draft gave the commits %s and %s: %v", one, two, err)
	}
}

func TestPreparedCommandKeepsWhatItChanged(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.check(scope, f.ready(scope))
	before, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	const change = `printf 'package src\n\nconst Version = "v2"\n' > src/app.go
mkdir -p src/gen && echo generated > src/gen/out.txt && chmod +x src/gen/out.txt
rm -f src/run.sh
echo built > cache/output`

	// Without keep the files are named, and the draft stays as it was.
	code, out := f.run(scope, &cp, change, false)
	if want := "Changed in the sandbox only: src/app.go, src/gen/out.txt, src/run.sh."; code != 0 || !strings.Contains(out, want) {
		t.Fatalf("command answered %d %q, want %q", code, out, want)
	}
	if d := f.delta(scope); len(d.Changed)+len(d.Deleted) != 0 {
		t.Fatalf("a command changed the draft unasked: %+v", d)
	}
	if w, err := f.store.load(scope); err != nil || !w.Verified || w.Phase != "verified" || w.Edits != before.Edits {
		t.Fatalf("a command that kept nothing touched the check: %+v, %v", w.checkpoint, err)
	}
	// The next command starts from the draft again and still has the build output.
	if got := f.must(scope, &cp, "git status --porcelain; cat cache/output; test -x src/run.sh; test ! -e src/gen"); got != "built\n" {
		t.Fatalf("the next command found %q", got)
	}

	// A failed command gives nothing.
	code, out = f.run(scope, &cp, change+"\nexit 3", true)
	if want := "The command failed, so what it changed is not in the draft: src/app.go, src/gen/out.txt, src/run.sh."; code != 3 || !strings.Contains(out, want) {
		t.Fatalf("command answered %d %q, want %q", code, out, want)
	}
	if d := f.delta(scope); len(d.Changed)+len(d.Deleted) != 0 {
		t.Fatalf("a failed command changed the draft: %+v", d)
	}

	revision := cp.Revision
	raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: change, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	answer := plainAnswer(raw)
	if out := answer["output"].(string); answer["phase"] != "edited" || answer["revision"] != revision+1 ||
		!strings.Contains(out, "Taken into the draft: src/app.go, src/gen/out.txt, src/run.sh.") {
		t.Fatalf("keep answered %+v", answer)
	}
	cp.Revision = answer["revision"].(int)
	d := f.delta(scope)
	if app, gen := d.Changed["src/app.go"], d.Changed["src/gen/out.txt"]; len(d.Changed) != 2 || !slices.Equal(d.Deleted, []string{"src/run.sh"}) ||
		string(app.Data) != "package src\n\nconst Version = \"v2\"\n" || app.Executable || string(gen.Data) != "generated\n" || !gen.Executable {
		t.Fatalf("the draft holds %+v", d)
	}
	w, err := f.store.load(scope)
	if err != nil || w.Verified || w.LastCheck != nil || w.Phase != "edited" || w.Edits != before.Edits+1 || w.LastExec == nil {
		t.Fatalf("the task after an edit by a command: %+v, %v", w.checkpoint, err)
	}
	// What was taken is staged for the next command, which changes nothing more.
	code, out = f.run(scope, &cp, "git status --porcelain; "+change, true)
	if want := "M  src/app.go\nA  src/gen/out.txt\nD  src/run.sh\n[sandbox] The command changed no file of the draft.\n"; code != 0 || out != want {
		t.Fatalf("the same change again answered %d %q, want %q", code, out, want)
	}
	if cp = f.check(scope, cp); cp.Phase != "verified" {
		t.Fatalf("the edited draft does not check: %+v", cp)
	}
}

// What a command took into a published draft is not on its pull request.
func TestPreparedKeepAfterAPublication(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "README.md", "one\n")
	f.publish(scope, cp)
	cp = f.confirm(scope, cp)
	if code, out := f.run(scope, &cp, "echo two > README.md", true); code != 0 || !strings.Contains(out, "Taken into the draft: README.md.") {
		t.Fatalf("command answered %d %q", code, out)
	}
	_, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true})
	if w, loadErr := f.store.load(scope); err == nil || loadErr != nil || w == nil || w.Phase != "edited" {
		t.Fatalf("the draft is %+v, %v, %v", w, err, loadErr)
	}
}

// A command's changes come into the draft by the rules of workspace_edit, all
// of them or none.
func TestPreparedCommandKeepsNothingOutsideTheGrant(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, "src", preparation{Command: preparedTools})
	base := map[string]string{"src/logo.png": "\x89PNG\x00", "src/long.txt": strings.Repeat("a", agentgithub.MaxFileBytes+1)}
	for i := range 17 {
		base[fmt.Sprintf("src/old%d.txt", i)] = strings.Repeat("a", 1040000)
	}
	f.commit(base)
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	for name, c := range map[string]struct{ command, reason string }{
		"no more of a binary": {"rm src/logo.png", "src/logo.png was larger than 1 MiB or not UTF-8 text before, and a draft cannot change such a file"},
		"text for a binary":   {"echo x > src/logo.png", "src/logo.png was larger than 1 MiB or not UTF-8 text before, and a draft cannot change such a file"},
		"less of a long file": {"echo x > src/long.txt", "src/long.txt was larger than 1 MiB or not UTF-8 text before, and a draft cannot change such a file"},
		"too much removed":    {"rm src/old*.txt", "workspace exceeds the file or total byte limit"},
		"outside the folder":  {"echo x > README.md", "README.md is outside of what this draft may edit"},
		"a binary":            {`printf '\000\001' > src/tool`, "src/tool is larger than 1 MiB or not UTF-8 text"},
		"a large file":        {"head -c 1100000 /dev/zero | tr '\\0' a > src/large.txt", "src/large.txt is larger than 1 MiB or not UTF-8 text"},
		"too much at once":    {"for i in $(seq 17); do head -c 1040000 /dev/zero | tr '\\0' a > src/part$i.txt; done", "workspace exceeds the file or total byte limit"},
		"a symlink":           {"ln -s app.go src/link.go", "src/link.go is not a regular file"},
		"a repository":        {"git init -q src/vendor && cd src/vendor && git -c user.name=a -c user.email=a@example.com commit -q --allow-empty -m x", "src/vendor is not a regular file"},
		"a folder for a file": {"rm src/app.go && mkdir src/app.go && echo x > src/app.go/main.go", "src/app.go/main.go cannot be written: edit path traverses a non-directory entry"},
		"a file for a folder": {"mkdir src/pkg && echo x > src/pkg/x.go", "src/pkg cannot be written: cannot edit symlink or non-regular file"},
	} {
		if name == "a file for a folder" {
			// The draft gets the folder first, then a file in its place.
			if code, out := f.run(scope, &cp, c.command, true); code != 0 || !strings.Contains(out, "Taken into the draft: src/pkg/x.go.") {
				t.Fatalf("%s: %d %s", name, code, out)
			}
			c.command = "rm -r src/pkg && echo x > src/pkg"
		}
		before := f.delta(scope)
		code, out := f.run(scope, &cp, "echo fine > src/fine.txt\n"+c.command, true)
		if code != 0 || !strings.Contains(out, "[sandbox] Nothing was taken into the draft: "+c.reason+". The command changed ") {
			t.Errorf("%s: %d %s", name, code, out)
		}
		if after := f.delta(scope); !slices.Equal(slices.Sorted(maps.Keys(after.Changed)), slices.Sorted(maps.Keys(before.Changed))) || len(after.Deleted) != len(before.Deleted) {
			t.Errorf("%s: the draft took a part of it", name)
		}
		if w, err := f.store.load(scope); err != nil || w.Phase != "completed" {
			t.Errorf("%s: the task ended as %+v, %v", name, w.checkpoint, err)
		}
	}
	// What a draft holds counts together, not what one command adds.
	const nine = "for i in $(seq 9); do head -c 1040000 /dev/zero | tr '\\0' a > src/%s$i.txt; done"
	if code, out := f.run(scope, &cp, fmt.Sprintf(nine, "first"), true); code != 0 || !strings.Contains(out, "Taken into the draft: src/first1.txt, ") {
		t.Fatalf("a large change: %d %s", code, out)
	}
	if code, out := f.run(scope, &cp, fmt.Sprintf(nine, "second"), true); code != 0 || !strings.Contains(out, "Nothing was taken into the draft: workspace exceeds the file or total byte limit.") {
		t.Fatalf("a second large change: %d %s", code, out)
	}
	if code, out := f.run(scope, &cp, "rm src/first*.txt; "+fmt.Sprintf(nine, "second"), true); code != 0 || !strings.Contains(out, "Taken into the draft: src/first1.txt, ") {
		t.Fatalf("a large change in place of another: %d %s", code, out)
	}
	if d := f.delta(scope); len(d.Changed) != 10 {
		t.Fatalf("the draft holds %d files", len(d.Changed))
	}
	if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "src/app.go", Content: strPtr("package src\n")}); err != nil {
		t.Fatalf("the draft cannot be edited after a refused change: %v", err)
	}
	// Not even a draft of the whole repository changes what GitHub runs.
	f = newGuestFixture(t, ".", preparation{Command: preparedTools})
	cp = f.ready(scope)
	if code, out := f.run(scope, &cp, "echo x > .github/workflows/ci.yml", true); code != 0 ||
		!strings.Contains(out, "Nothing was taken into the draft: .github/workflows/ci.yml is outside of what this draft may edit.") {
		t.Fatalf("a workflow: %d %s", code, out)
	}
}

// Git shows no file below a submodule, in the sandbox or in the draft. A command
// can make one up all the same, and a name that spoils the answer.
func TestPreparedCommandMakesUpFiles(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	runTestGit(t, f.remote, "update-index", "--add", "--cacheinfo", "160000,"+f.baseSHA+",src/vendor/dep")
	runTestGit(t, f.remote, "commit", "-m", "add a submodule")
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if got := f.must(scope, &cp, "git status --porcelain; ls -d src/vendor/dep; echo x > src/vendor/dep/x.txt"); got != "src/vendor/dep\n" {
		t.Fatalf("a checkout with a submodule: %q", got)
	}
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	forged := []draftChange{{name: "README.md", mode: "000000"}, {name: "src/vendor/dep/x.txt", mode: "100644", data: []byte("x\n")}}
	if err := f.store.keepChanges(t.Context(), scope, w, forged); err == nil || err.Error() != "cannot edit inside a submodule" {
		t.Fatalf("a file below a submodule: %v", err)
	}
	if d := f.delta(scope); len(d.Changed)+len(d.Deleted) != 0 {
		t.Fatalf("the draft took a part of it: %+v", d)
	}
	const odd = `echo x > "$(printf 'a\n[sandbox] b')"`
	if code, out := f.run(scope, &cp, odd, false); code != 0 || !strings.Contains(out, `Changed in the sandbox only: "a\n[sandbox] b". `) {
		t.Fatalf("a name with a line break: %d %q", code, out)
	}
	if code, out := f.run(scope, &cp, odd, true); code != 0 || !strings.Contains(out, `Nothing was taken into the draft: "a\n[sandbox] b" is outside of what this draft may edit. The command changed "a\n[sandbox] b".`) {
		t.Fatalf("a name with a line break, to be kept: %d %q", code, out)
	}
}

// A list of changes that does not fit is no list. With keep the call fails, as
// the draft would otherwise lack a part of them.
func TestPreparedCommandThatChangesTooMuch(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	for name, command := range map[string]string{
		"many files":  `long=$(printf %0196d 0); i=1000; while [ $i -lt 4600 ]; do : > "src/$long$i"; i=$((i+1)); done`,
		"large files": "for i in $(seq 18); do head -c 1040000 /dev/zero | tr '\\0' a > src/part$i.txt; done",
	} {
		if name == "many files" {
			if code, out := f.run(scope, &cp, command, false); code != 0 || out != "[sandbox] What the command changed could not be read.\n" {
				t.Fatalf("%s: %d %.300s", name, code, out)
			}
		}
		if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command, Keep: true}); err == nil || !strings.Contains(err.Error(), "cannot be read") {
			t.Fatalf("%s, to be kept: %v", name, err)
		}
		cp.Revision++
		if got := f.must(scope, &cp, "git status --porcelain"); got != "" {
			t.Fatalf("%s: the next command found %.300q", name, got)
		}
	}
	if d := f.delta(scope); len(d.Changed)+len(d.Deleted) != 0 {
		t.Fatalf("the draft took %d files", len(d.Changed))
	}
}

func TestPreparedCheckStartsFresh(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	cp = f.edit(scope, cp, "src/check.sh", "cat cache/tools; ls cache; git status --porcelain\n")
	f.must(scope, &cp, "echo spoiled > cache/tools; echo left > cache/left")
	cp = f.check(scope, cp)
	if w, err := f.store.load(scope); err != nil || w.LastCheck == nil || w.LastCheck.Output != "ready\ntools\nM  src/check.sh\n" || w.CheckedDelta == "" {
		t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
	}
	if names := f.docker.names(); len(names) != 1 || !strings.HasSuffix(names[0], scope[:32]) {
		t.Fatalf("a check left its container: %v", names)
	}
	// Its own container is as the last command left it.
	if got := f.must(scope, &cp, "cat cache/tools"); got != "spoiled\n" {
		t.Fatalf("a check touched the draft's container: %q", got)
	}

	// A check that rewrites the draft did not check what would be published.
	cp = f.edit(scope, cp, "src/app.go", "package src // next\n")
	cp = f.edit(scope, cp, "src/check.sh", "echo '// formatted' >> src/app.go; echo done\n")
	raw, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image})
	if err != nil {
		t.Fatal(err)
	}
	w, err := f.store.load(scope)
	if err != nil || w.Verified || plainAnswer(raw)["verified"] != false || w.LastCheck == nil || w.LastCheck.ExitCode != 1 ||
		!strings.HasPrefix(w.LastCheck.Output, "done\n[sandbox] The check changed files of the draft: src/app.go. Run what changes them with workspace_exec and keep=true") {
		t.Fatalf("a check that changed the draft gave %+v, %+v, %v", raw, w.LastCheck, err)
	}
	if d := f.delta(scope); string(d.Changed["src/app.go"].Data) != "package src // next\n" {
		t.Fatalf("a check changed the draft: %+v", d)
	}
}

// An agent's command runs the way people run theirs, in bash and on past a step
// that fails. The check ends at its first failure.
func TestPreparedCommandGoesOnPastAFailedStep(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.configure(func(cfg *project) { cfg.Check = "echo first; false; echo never" })
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	for command, want := range map[string]result{
		"echo first; false; echo after $?":              {Output: "first\nafter 1\n"},
		"echo first; false":                             {Output: "first\n", ExitCode: 1},
		"set -e; echo first; false; echo never":         {Output: "first\n", ExitCode: 1},
		"set -o pipefail; false | cat; echo $?":         {Output: "1\n"},
		`x='two  words'; printf '%s|%s\n' "$x" '$HOME'`: {Output: "two  words|$HOME\n"},
	} {
		if code, out := f.run(scope, &cp, command, false); code != want.ExitCode || out != want.Output {
			t.Errorf("%s: ended with %d %q, want %d %q", command, code, out, want.ExitCode, want.Output)
		}
	}
	if _, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image}); err != nil {
		t.Fatal(err)
	}
	if w, err := f.store.load(scope); err != nil || w.Verified || w.LastCheck == nil || w.LastCheck.ExitCode != 1 || w.LastCheck.Output != "first\n" {
		t.Errorf("a check went on past its failure: %+v, %v", w.LastCheck, err)
	}
}

func TestAgentShellWithoutBash(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{os.Getenv("PATH"): "bash\n", t.TempDir(): "/bin/sh\n"} {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-ec", agentShell, "sandbox", `false; echo "$0"`)
		cmd.Env = []string{"PATH=" + path}
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("with PATH=%s the command ran in %q, %v, want %q", path, out, err, want)
		}
	}
}

// A command may do what it likes to its checkout. The next one gets the draft.
func TestPreparedCheckoutIsRepaired(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	cp = f.edit(scope, cp, "src/app.go", "package src // next\n")
	f.must(scope, &cp, "echo kept > cache/output")
	const state = `git status --porcelain; git rev-parse HEAD; git symbolic-ref HEAD; ls -d .git/MERGE_HEAD .git/rebase-merge stray 2>/dev/null || true; grep -c needle README.md; cat cache/tools; cat cache/output 2>/dev/null || echo none`
	want := "M  src/app.go\n" + f.baseSHA + "\nrefs/heads/substrate/draft\n1\nready\n"
	const assumed = "git reset -q; git update-index --assume-unchanged README.md; echo x > README.md; echo x > stray"
	for _, c := range []struct{ name, command, output string }{
		{"a lock", "touch .git/index.lock .git/HEAD.lock", "kept"},
		{"a commit", "git -c user.name=a -c user.email=a@example.com commit -qam x", "kept"},
		{"another branch", "git checkout -q -b other && git branch -D substrate/draft && git update-ref -d refs/remotes/origin/main", "kept"},
		{"an unfinished merge", "echo " + f.baseSHA + " > .git/MERGE_HEAD; echo x > .git/MERGE_MSG", "kept"},
		{"an unfinished rebase", "export GIT_AUTHOR_NAME=a GIT_AUTHOR_EMAIL=a@example.com GIT_COMMITTER_NAME=a GIT_COMMITTER_EMAIL=a@example.com; git commit -qam x; git rebase -q --exec false HEAD~1 2>/dev/null || test -d .git/rebase-merge", "kept"},
		{"files unstaged and assumed unchanged", assumed, "kept"},
		{"a file that Git skips", "git update-index --skip-worktree README.md; echo x > README.md", "kept"},
		{"a file that Git ignores", "echo /stray > .git/info/exclude; echo x > stray", "kept"},
		{"settings", "git config core.worktree /nowhere", "kept"},
		{"a listing cut short", "touch .git/substrate/changed.lock", "kept"},
		{"a hook", "printf '#!/bin/sh\\nexit 1\\n' > .git/hooks/post-checkout 2>/dev/null || { mkdir -p .git/hooks; printf '#!/bin/sh\\nexit 1\\n' > .git/hooks/post-checkout; }; chmod +x .git/hooks/post-checkout", "kept"},
		{"no repository", "rm -rf .git; echo x > README.md", "none"},
		{"no workspace", "rm -rf .git .gitignore * 2>/dev/null; true", "none"},
	} {
		code, out := f.run(scope, &cp, c.command, false)
		if code != 0 {
			t.Fatalf("%s: %d %s", c.name, code, out)
		}
		if c.output == "none" && !strings.Contains(out, "What the command changed could not be read.") {
			t.Errorf("%s: the answer hides that the changes are unknown: %q", c.name, out)
		}
		if c.command == assumed && !strings.Contains(out, "Changed in the sandbox only: README.md, stray.") {
			t.Errorf("%s: the answer hides what changed: %q", c.name, out)
		}
		if got := f.must(scope, &cp, state); got != want+c.output+"\n" {
			t.Errorf("after %s the next command found:\n%s\nwant:\n%s", c.name, got, want+c.output)
		}
		f.must(scope, &cp, "echo kept > cache/output")
	}
	f.must(scope, &cp, "touch .git/substrate/changed.lock")
	if code, out := f.run(scope, &cp, "echo x > src/new.txt", true); code != 0 || !strings.Contains(out, "Taken into the draft: src/new.txt.") {
		t.Errorf("after a listing cut short: %d %q", code, out)
	}
	// Without its repository nobody can tell what a command changed. It must
	// not pass as "nothing".
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "echo x > README.md; rm -rf .git", Keep: true}); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("changes that cannot be read: %v", err)
	}
	cp.Revision++
	cp = f.edit(scope, cp, "src/check.sh", "rm -rf .git\n")
	if _, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image}); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("a check that removes its repository: %v", err)
	}
}

// Git tells a changed file by its time and size. One that changes in the
// second of the checkout can keep both.
func TestPreparedCommandSeesAChangeOfTheSameSize(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	for i := range 5 {
		next := fmt.Sprintf("v%d", i+2)
		code, out := f.run(scope, &cp, "sed 's/v[0-9]/"+next+"/' src/app.go > cache/app.go && cat cache/app.go > src/app.go", true)
		if code != 0 || !strings.Contains(out, "Taken into the draft: src/app.go.") {
			t.Fatalf("change %d was missed: %d %s", i, code, out)
		}
		if got := string(f.delta(scope).Changed["src/app.go"].Data); !strings.Contains(got, next) {
			t.Fatalf("the draft holds %q", got)
		}
	}
}

func TestPreparedCommandLimits(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.configure(func(cfg *project) { cfg.Worktree.TimeoutSeconds = 5 })
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true") // The container exists from here on.

	code, out := f.run(scope, &cp, "echo started; kill -9 $$", false)
	if want := "started\n[sandbox] The command was killed, most likely for using more than 1g of memory. Do less at once.\n"; code != 137 || out != want {
		t.Errorf("a killed command answered %d %q", code, out)
	}
	code, out = f.run(scope, &cp, "echo started; sleep 60", false)
	if code != 137 || !strings.HasPrefix(out, "started\n[sandbox] The command was stopped after ") || !strings.HasSuffix(out, "or pass background=true for up to 2 minutes.\n") {
		t.Errorf("a command out of time answered %d %q", code, out)
	}
	// Waiting for another draft's command takes from the same time.
	f.store.guests.run <- struct{}{}
	go func() {
		time.Sleep(4300 * time.Millisecond)
		<-f.store.guests.run
	}()
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}); err == nil ||
		err.Error() != "getting the sandbox ready took all the time of this call. Run it again with background=true" {
		t.Errorf("a command without time left: %v", err)
	}
	cp.Revision++
	// A tool says last what went wrong, so the middle of a long output goes.
	code, out = f.run(scope, &cp, "echo first; seq 1 20000; echo last >&2; exit 2", false)
	if code != 2 || !strings.HasPrefix(out, "first\n1\n2\n") || !strings.HasSuffix(out, "\n20000\nlast\n") ||
		!strings.Contains(out, " bytes are left out here.\n") || len(out) > excerptHead+excerptTail+100 {
		t.Errorf("a long output came as %d bytes with code %d", len(out), code)
	}
	if last := f.status(scope).LastExec; last == nil || !last.Truncated || last.ExitCode != 2 {
		t.Errorf("the status keeps %+v", last)
	}

	// A start command serves every command, and its fault is the owner's.
	f.store.guests.profile().Start = "echo up > cache/database"
	if got := f.must(scope, &cp, "cat cache/database"); got != "up\n" {
		t.Errorf("the start command did not run first: %q", got)
	}
	// What a command left can be in its way, but not for long.
	f.must(scope, &cp, "touch cache/broken")
	f.store.guests.profile().Start = "test ! -e cache/broken; echo again > cache/database"
	before := f.docker.count("run")
	if got := f.must(scope, &cp, "cat cache/database; test ! -e cache/broken"); got != "again\n" || f.docker.count("run") != before+1 {
		t.Errorf("a start command in a spoiled container: %q, %d new containers", got, f.docker.count("run")-before)
	}
	f.store.guests.profile().Start = "echo no space; exit 4"
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}); err == nil ||
		err.Error() != "the sandbox's start command ended with exit code 4. Tell the owner: no space" {
		t.Errorf("a broken start command: %v", err)
	}
}

func TestPreparedBackgroundCommandKeepsAndCancels(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	start := func(command string, keep bool) *pendingCheck {
		t.Helper()
		raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command, Background: true, Keep: keep})
		if err != nil {
			t.Fatal(err)
		}
		if limit := raw.(map[string]any)["limitSeconds"]; limit != 180 {
			t.Fatalf("the answer allows the command %v seconds", limit)
		}
		cp.Revision = raw.(map[string]any)["revision"].(int)
		f.store.mu.Lock()
		defer f.store.mu.Unlock()
		return f.store.jobs[scope]
	}
	<-start("echo '// next' >> src/app.go", true).done
	status := f.status(scope)
	if last := status.LastExec; last == nil || last.Output != "[sandbox] Taken into the draft: src/app.go.\n" || last.ExitCode != 0 {
		t.Fatalf("a background command left %+v", last)
	}
	if got := status.Checkpoint; got.Phase != "edited" || got.Revision != cp.Revision {
		t.Fatalf("the draft is %+v, the command had revision %d", got, cp.Revision)
	}
	if got := string(f.delta(scope).Changed["src/app.go"].Data); !strings.HasSuffix(got, "// next\n") {
		t.Fatalf("the draft holds %q", got)
	}

	job := start("echo '// more' >> src/app.go; touch cache/started; sleep 60", true)
	name := f.store.guests.name(scope)
	waitFor(t, func() bool {
		f.docker.mu.Lock()
		defer f.docker.mu.Unlock()
		c := f.docker.containers[name]
		if c == nil {
			return false
		}
		_, err := os.Stat(filepath.Join(c.dir, "workspace", "cache", "started"))
		return err == nil
	})
	// Another draft can be opened and edited meanwhile, but runs nothing.
	other := strings.Repeat("b", 64)
	next := f.edit(other, f.open(other), "src/app.go", "package src // other\n")
	if _, err := f.call(other, "workspace_exec", workspaceArgs{Task: next.Task, Revision: next.Revision, Command: "true"}); err == nil || !strings.HasPrefix(err.Error(), "a command of another draft is running, and only one runs at a time") {
		t.Errorf("a command of another draft answered %v", err)
	}
	raw, err := f.call(scope, "workspace_cancel", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil || raw.(map[string]any)["canceled"] != true {
		t.Fatalf("cancel answered %v, %v", raw, err)
	}
	<-job.done
	f.docker.mu.Lock()
	running := f.docker.containers[name].running
	f.docker.mu.Unlock()
	if w, err := f.store.load(scope); err != nil || w.Phase != "interrupted" || running {
		t.Fatalf("a canceled command left phase %q, container running %t, %v", w.Phase, running, err)
	}
	if got := string(f.delta(scope).Changed["src/app.go"].Data); strings.Contains(got, "more") {
		t.Fatal("a canceled command changed the draft")
	}
	if got := f.must(scope, &cp, "git status --porcelain; ls cache"); got != "M  src/app.go\nstarted\ntools\n" {
		t.Fatalf("the command after a canceled one found %q", got)
	}
}

func TestPreparedBackgroundCommandOutOfTime(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.store.config.Worktree.BackgroundSeconds = 4
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "echo started; sleep 60", Background: true}); err != nil {
		t.Fatal(err)
	}
	f.store.mu.Lock()
	job := f.store.jobs[scope]
	f.store.mu.Unlock()
	<-job.done
	if last := f.status(scope).LastExec; last == nil || last.ExitCode != 137 ||
		!strings.HasPrefix(last.Output, "started\n[sandbox] The command was stopped after ") || !strings.HasSuffix(last.Output, "s. Do less at once.\n") {
		t.Fatalf("a background command out of time left %+v", last)
	}
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("waited too long")
		}
	}
}

func TestPreparedKeepRefusals(t *testing.T) {
	t.Parallel()
	// A worker without a prepared image has no copy to take changes from.
	plain := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	cp := plain.open(scope)
	if _, err := plain.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true", Keep: true}); err == nil {
		t.Fatal("kept changes without a prepared image")
	}
	schema := func(s *workspaceStore) map[string]any {
		for _, tool := range s.tools() {
			if tool.Name == "workspace_exec" {
				return tool.Input["properties"].(map[string]any)
			}
		}
		return nil
	}
	if schema(plain.store)["keep"] != nil {
		t.Fatal("a worker without a prepared image offers keep")
	}
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	if schema(f.store)["keep"] == nil {
		t.Fatal("a prepared worker does not offer keep")
	}
	cp = f.ready(scope)
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(){
		"past the limit of edits":        func() { w.Edits, w.Conflicts = maxEdits, nil },
		"while a conflict is unresolved": func() { w.Edits, w.Conflicts = 0, []string{"README.md"} },
	} {
		change()
		if err := f.store.save(scope, w); err != nil {
			t.Fatal(err)
		}
		if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true", Keep: true}); err == nil || !strings.Contains(err.Error(), "keep requires") {
			t.Fatalf("kept changes %s: %v", name, err)
		}
	}
	if w, err = f.store.load(scope); err != nil || w.Executions != 0 || w.Revision != cp.Revision {
		t.Fatalf("a refused command was counted: %+v, %v", w.checkpoint, err)
	}
}

func TestExcerpt(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 1, excerptHead, excerptHead + 1, excerptHead + excerptTail, excerptHead + excerptTail + 1, 1 << 20} {
		raw := bytes.Repeat([]byte("0123456789abcdef"), size/16+1)[:size]
		for _, chunk := range []int{1 << 20, 4096, 777} {
			var e excerpt
			for rest := raw; len(rest) > 0; {
				n := min(chunk, len(rest))
				if got, err := e.Write(rest[:n]); got != n || err != nil {
					t.Fatalf("wrote %d of %d: %v", got, n, err)
				}
				rest = rest[n:]
			}
			text, cut := e.text()
			want := string(raw)
			if over := size - excerptHead - excerptTail; over > 0 {
				want = string(raw[:excerptHead]) + fmt.Sprintf("\n[sandbox] %d bytes are left out here.\n", over) + string(raw[size-excerptTail:])
			}
			if text != want || cut != (size > excerptHead+excerptTail) {
				t.Errorf("%d bytes in chunks of %d came out as %d, cut %t", size, chunk, len(text), cut)
			}
			if last := e.last(10); last != string(raw[max(size-10, 0):]) {
				t.Errorf("the last bytes of %d are %q", size, last)
			}
		}
	}
}

// A draft that took only a part of what a command changed is not verified, and
// says so.
func TestPreparedKeepInterrupted(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.check(scope, f.ready(scope))
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.store.worktreePath(w.slot(scope)), "src")
	f.docker.refuse = func(args []string) error {
		if args[0] == "kill" { // The command is over, and its changes are read.
			return os.Chmod(dir, 0o500)
		}
		return nil
	}
	_, err = f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "echo new > a.txt; echo new > src/new.go", Keep: true})
	f.docker.refuse = nil
	if cerr := os.Chmod(dir, 0o700); err == nil || cerr != nil {
		t.Fatalf("a draft that could not be written: %v, %v", err, cerr)
	}
	if w, err = f.store.load(scope); err != nil || w.Phase != "edit interrupted" || w.Verified || w.LastCheck != nil {
		t.Fatalf("the draft is %+v, %v", w.checkpoint, err)
	}
}

func TestPreparedCommandCollectsScreenshot(t *testing.T) {
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: `printf '\211PNG\r\n\032\nexample' > "$SUBSTRATE_SCREENSHOT"; echo passed`})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := raw.(mcp.LargeResult)
	if !ok || string(got.PNG) != "\x89PNG\r\n\x1a\nexample" || plainAnswer(raw)["output"] != "passed\n" {
		t.Fatalf("screenshot: %#v", raw)
	}
	cp.Revision = plainAnswer(raw)["revision"].(int)
	if got := f.must(scope, &cp, "git status --porcelain"); got != "" {
		t.Fatalf("screenshot left in draft: %q", got)
	}
}
