package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// blocker is a command that runs until it is let go.
type blocker struct {
	t           *testing.T
	begun, exit string
}

func newBlocker(t *testing.T) blocker {
	dir := t.TempDir()
	return blocker{t, filepath.Join(dir, "begun"), filepath.Join(dir, "go")}
}

// awaits is a shell loop that ends when a file is there. It also ends when the
// test is over and has removed the file's folder, and after some minutes, as a
// test that is stopped removes nothing.
func awaits(file string) string {
	return "tries=0; until test -e " + file + " || ! test -d " + filepath.Dir(file) + " || test $((tries += 1)) -gt 9000; do sleep 0.02; done; "
}

func (b blocker) command(then string) string {
	return "echo begun >> " + b.begun + "; " + awaits(b.exit) + then
}

func (b blocker) runs() {
	b.t.Helper()
	waitFor(b.t, func() bool { _, err := os.Stat(b.begun); return err == nil })
}

func (b blocker) end() {
	b.t.Helper()
	if err := os.WriteFile(b.exit, nil, 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func scopeOf(i int) string { return strings.Repeat(string(rune('a'+i)), 64) }

func (f *guestFixture) room(places int) {
	f.store.capacity = func(context.Context) allowance { return allowance{most: places} }
}

// background starts a command or, without one, the check.
func (f *guestFixture) background(scope string, cp *checkpoint, command string) error {
	name, args := "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command, Background: true}
	if command == "" {
		name, args.Command, args.Image = "workspace_check", f.store.config.Check, f.store.image
	}
	raw, err := f.call(scope, name, args)
	if err == nil {
		cp.Revision = raw.(map[string]any)["revision"].(int)
	}
	return err
}

func (f *guestFixture) running(scope string) bool {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		f.t.Fatal(err)
	}
	return plainAnswer(raw)["checkRunning"] == true
}

// howMany commands of an environment run at once if nothing else does.
func howMany(a allowance) (n int) {
	s := &workspaceStore{}
	for a.take(place{s, fmt.Sprint(n)}, n, 0) {
		n++
	}
	for i := range n {
		a.in.leave(place{s, fmt.Sprint(i)})
	}
	return n
}

func TestDraftsRunCommandsAtOnce(t *testing.T) {
	t.Parallel()
	for _, runtime := range []string{runtimeDocker, runtimeActor} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			f := newGuestFixture(t, ".", preparation{Command: preparedTools})
			if runtime == runtimeActor {
				f = newActorFixture(t, preparation{Command: preparedTools})
			}
			f.room(2)
			f.look()
			a, b, c := scopeOf(0), scopeOf(1), scopeOf(2)
			first, long := f.opened(a), newBlocker(t)
			if err := f.background(a, &first, long.command("echo first")); err != nil {
				t.Fatal(err)
			}
			long.runs()

			// Another draft opens, runs a command and passes its check meanwhile.
			second := f.opened(b)
			if got := f.must(b, &second, "cat cache/tools"); got != "ready\n" {
				t.Fatalf("beside another command one answered %q", got)
			}
			second = f.check(b, second)
			if !f.running(a) || f.running(b) {
				t.Fatal("the status of the drafts mixes up who runs")
			}
			// One draft still runs one thing after the other.
			for _, command := range []string{"true", ""} {
				if err := f.background(a, &first, command); err == nil || !strings.HasPrefix(err.Error(), "check in progress") {
					t.Fatalf("a second run of one draft: %v", err)
				}
			}
			next := newBlocker(t)
			if err := f.background(b, &second, next.command("echo second")); err != nil {
				t.Fatal(err)
			}
			next.runs()

			// With all places taken a draft opens and changes, and is told the rest.
			third := f.opened(c)
			third = f.edit(c, third, "note.txt", "three\n")
			if err := f.background(a, &first, "true"); err == nil || !strings.HasPrefix(err.Error(), "check in progress") {
				t.Fatalf("a second run of one draft, with all places taken: %v", err)
			}
			began := time.Now()
			want := "commands of 2 other drafts are running, and there is no room for one more. Pass background=true: the command then waits in line, starts by itself, and you are told when it ends"
			if _, err := f.call(c, "workspace_exec", workspaceArgs{Task: third.Task, Revision: third.Revision, Command: "true"}); err == nil || err.Error() != want {
				t.Fatalf("a command without a place: %v", err)
			}
			if time.Since(began) >= placePatience {
				t.Error("a command waited for a place")
			}
			if w, err := f.store.load(c); err != nil || w.Executions != 0 || w.Revision != third.Revision {
				t.Fatalf("a refused command counts: %+v, %v", w.checkpoint, err)
			}
			long.end()
			waitFor(t, func() bool { return !f.running(a) })
			if got := f.must(c, &third, "cat note.txt"); got != "three\n" {
				t.Fatalf("after a place got free the command answered %q", got)
			}
			next.end()
			waitFor(t, func() bool { return !f.running(b) })
			for scope, want := range map[string]string{a: "first\n", b: "second\n"} {
				if last := f.status(scope).LastExec; last == nil || last.Output != want {
					t.Errorf("a command left %+v, want %q", last, want)
				}
			}
			if n := len(f.store.placed); n != 0 {
				t.Errorf("%d places stay taken", n)
			}
		})
	}
}

// Each check has a room of its own, which goes with it.
func TestChecksRunAtOnce(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(2)
	f.look()
	var points [2]checkpoint
	var holds [2]blocker
	for i := range points {
		holds[i] = newBlocker(t)
		points[i] = f.edit(scopeOf(i), f.opened(scopeOf(i)), "src/check.sh", holds[i].command(fmt.Sprintf("echo %d; exit %d", i, i)))
		if err := f.background(scopeOf(i), &points[i], ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range holds {
		h.runs()
	}
	if got := f.docker.names(); len(got) != 2 {
		t.Fatalf("two checks run in %v", got)
	}
	for i, h := range holds {
		h.end()
		waitFor(t, func() bool { return !f.running(scopeOf(i)) })
		w, err := f.store.load(scopeOf(i))
		if err != nil || w.LastCheck == nil || w.LastCheck.ExitCode != i || w.LastCheck.Output != fmt.Sprintf("%d\n", i) || w.Verified != (i == 0) {
			t.Fatalf("check %d left %+v, %v", i, w, err)
		}
	}
	if got := f.docker.names(); len(got) != 0 {
		t.Fatalf("after the checks there are %v", got)
	}
}

// What a command uses outlives a newer image, a full disk and other drafts.
func TestTidyingSparesWhatRuns(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(3)
	f.look()
	g := f.store.guests
	resting := f.opened(scopeOf(0))
	f.must(scopeOf(0), &resting, "true")
	used := g.uses(g.name(scopeOf(0)), g.images[0].id)
	g.clear(t.Context())
	if got := f.docker.names(); len(got) != 1 {
		t.Fatalf("making space left %v of a command that runs", got)
	}
	used()
	g.clear(t.Context())
	if got := f.docker.names(); len(got) != 0 {
		t.Fatalf("making space left %v", got)
	}
	f.must(scopeOf(0), &resting, "true")
	run, check := newBlocker(t), newBlocker(t)
	ran := f.opened(scopeOf(1))
	if err := f.background(scopeOf(1), &ran, run.command("cat cache/tools")); err != nil {
		t.Fatal(err)
	}
	checked := f.edit(scopeOf(2), f.opened(scopeOf(2)), "src/check.sh", check.command("cat cache/tools"))
	if err := f.background(scopeOf(2), &checked, ""); err != nil {
		t.Fatal(err)
	}
	run.runs()
	check.runs()
	inUse := slices.Sorted(slices.Values([]string{g.name(scopeOf(1)), g.checkName(scopeOf(2))}))

	g.mu.Lock()
	g.profile().Command = "mkdir -p cache && echo second > cache/tools"
	g.mu.Unlock()
	f.look()
	if got := f.docker.names(); !slices.Equal(got, inUse) || len(g.images) != 2 {
		t.Fatalf("beside two commands there are %v and %d images", got, len(g.images))
	}
	f.free.Store(prepareFloor - 1)
	g.tidy(t.Context())
	if got := f.docker.names(); !slices.Equal(got, inUse) {
		t.Fatalf("on a full disk there are %v", got)
	}
	run.end()
	check.end()
	waitFor(t, func() bool { return !f.running(scopeOf(1)) && !f.running(scopeOf(2)) })
	if last := f.status(scopeOf(1)).LastExec; last == nil || last.Output != "ready\n" {
		t.Fatalf("the command over the change left %+v", last)
	}
	if w, err := f.store.load(scopeOf(2)); err != nil || !w.Verified {
		t.Fatalf("the check over the change left %+v, %v", w, err)
	}
	// So does the image that a command picked and has no room of yet.
	started := g.uses(g.name(scopeOf(3)), g.images[1].id)
	g.tidy(t.Context())
	if len(g.images) != 2 {
		t.Fatalf("under a command that starts %d images are left", len(g.images))
	}
	started()
	g.tidy(t.Context())
	if got := f.docker.names(); len(got) != 0 || len(g.images) != 1 || len(g.inUse) != 0 {
		t.Fatalf("after the commands there are %v, %d images and %v in use", got, len(g.images), g.inUse)
	}
}

// On the machine itself all checkouts take turns at one path.
func TestHostPreparationWaitsForACommand(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: "true"})
	scope, hold := scopeOf(0), newBlocker(t)
	cp := f.ready(scope)
	if err := f.background(scope, &cp, hold.command("true")); err != nil {
		t.Fatal(err)
	}
	hold.runs()
	g := f.store.guests
	g.mu.Lock()
	g.profile().Command = "touch ~/prepared"
	g.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- g.update(t.Context(), false) }()
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until) && !t.Failed(); time.Sleep(10 * time.Millisecond) {
		g.mu.Lock()
		if !g.making.IsZero() {
			t.Error("a preparation began beside a command")
		}
		g.mu.Unlock()
	}
	hold.end()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "prepared")); err != nil {
		t.Error("the preparation did not run after the command")
	}
}

// Drafts open from a base that moves, refresh and run commands, all at once.
func TestDraftsOpenWhileOthersRun(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(maxTasks)
	f.look()
	var wg sync.WaitGroup
	fail := make(chan error, 100)
	for i := range 6 {
		wg.Go(func() {
			scope := scopeOf(i)
			call := func(name string, a workspaceArgs) (raw any) {
				raw, err := f.call(scope, name, a)
				if err != nil {
					fail <- fmt.Errorf("%s of draft %d: %w", name, i, err)
				}
				return raw
			}
			opened := call("workspace_open", workspaceArgs{Goal: "Goal", Criteria: "Criteria"})
			if opened == nil {
				return
			}
			cp := openedCheckpoint(opened)
			for n := range 4 {
				content := fmt.Sprintf("%d %d\n", i, n)
				edited := call("workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "note.txt", Content: &content})
				if edited == nil {
					return
				}
				cp = edited.(checkpoint)
				raw := call("workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "cat note.txt && git log --oneline >/dev/null"})
				if raw == nil {
					return
				}
				out := plainAnswer(raw)
				if out["output"] != content {
					fail <- fmt.Errorf("draft %d found %v", i, out)
				}
				cp.Revision = out["revision"].(int)
			}
		})
	}
	wg.Go(func() {
		for range 8 {
			f.advance("moves.txt", time.Now().String())
			if _, err := f.store.liveBase(t.Context()); err != nil {
				fail <- err
			}
			f.store.tend(t.Context())
		}
	})
	wg.Wait()
	close(fail)
	for err := range fail {
		t.Error(err)
	}
}

func TestInterruptEndsEveryRun(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(2)
	f.look()
	for i := range 2 {
		cp, b := f.opened(scopeOf(i)), newBlocker(t)
		if err := f.background(scopeOf(i), &cp, b.command("true")); err != nil {
			t.Fatal(err)
		}
		b.runs()
	}
	if n := f.store.commands(); n != 2 {
		t.Fatalf("%d commands run", n)
	}
	f.store.interrupt()
	if n := f.store.commands(); n != 0 {
		t.Fatalf("%d commands run after their end", n)
	}
	for i := range 2 {
		if w, err := f.store.load(scopeOf(i)); err != nil || w.Phase != "interrupted" {
			t.Fatalf("draft %d is %+v, %v", i, w.checkpoint, err)
		}
	}
}

func TestWaitingForAPlace(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &workspaceStore{}
		take := func(ctx context.Context, scope string, wait bool) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			taken, err := s.takePlaceLocked(ctx, scope, allowance{most: 1}, wait)
			if taken != (err == nil) {
				t.Errorf("%s: taken %t with %v", scope[:1], taken, err)
			}
			return err
		}
		leave := func(scope string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.leavePlaceLocked(scope)
		}
		one := "a command of another draft is running, and only one runs at a time. Read and edit this draft meanwhile, and try again in a few minutes"
		if err := take(t.Context(), scopeOf(0), false); err != nil {
			t.Fatal(err)
		}
		if err := take(t.Context(), scopeOf(1), false); err == nil || err.Error() != one {
			t.Fatalf("a call that does not wait: %v", err)
		}
		// A wait that is in vain leaves a call the time to say so.
		began := time.Now()
		if err := take(t.Context(), scopeOf(1), true); err == nil || err.Error() != one || time.Since(began) != placePatience {
			t.Fatalf("after %s: %v", time.Since(began), err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		canceled := make(chan error, 1)
		go func() { canceled <- take(ctx, scopeOf(1), true) }()
		synctest.Wait()
		cancel()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("a canceled wait: %v", err)
		}

		done := make(chan string, maxWaiting)
		for i := range maxWaiting {
			go func() {
				if err := take(t.Context(), scopeOf(i+1), true); err != nil {
					t.Error(err)
				}
				done <- scopeOf(i + 1)
			}()
		}
		synctest.Wait()
		began = time.Now()
		if err := take(t.Context(), scopeOf(maxWaiting+1), true); err == nil || err.Error() != one || time.Since(began) != 0 {
			t.Fatalf("one more than may wait: %v after %s", err, time.Since(began))
		}
		leave(scopeOf(0))
		for range maxWaiting {
			scope := <-done
			synctest.Wait()
			if got := slices.Collect(maps.Keys(s.placed)); !slices.Equal(got, []string{scope}) {
				t.Fatalf("the one place has %d drafts", len(got))
			}
			leave(scope)
		}

		// Nobody waits for the end of a hold.
		if err := take(t.Context(), scopeOf(0), false); err != nil {
			t.Fatal(err)
		}
		held := make(chan error, 1)
		go func() { held <- take(t.Context(), scopeOf(1), true) }()
		synctest.Wait()
		s.hold(true)
		settle := "new settings of this environment apply as soon as the commands that run have ended, and no new one starts until then. Read and edit this draft meanwhile, and try again in a few minutes"
		if err := <-held; err == nil || err.Error() != settle {
			t.Fatalf("a wait that a hold ends: %v", err)
		}
		leave(scopeOf(0))
		if err := take(t.Context(), scopeOf(1), false); err == nil || err.Error() != settle {
			t.Fatalf("a command during a hold: %v", err)
		}
		s.hold(false)
		if err := take(t.Context(), scopeOf(1), false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPlacesFollowTheMachine(t *testing.T) {
	t.Parallel()
	f, _, _ := newClusterFixture(t) // Docker has 4 processors and 8 GiB.
	workers := func(list ...string) string {
		var all []string
		for _, w := range list {
			all = append(all, strings.TrimSuffix(strings.TrimPrefix(w, `{"workers":[`), "]}"))
		}
		return `{"workers":[` + strings.Join(all, ",") + "]}"
	}
	for _, c := range []struct {
		name    string
		runtime machine.Runtime
		cpus    float64
		memory  int
		workers string
		want    int
	}{
		{name: "half of the machine", runtime: machine.RuntimeDocker, want: 2},
		{name: "processors decide", runtime: machine.RuntimeDocker, cpus: 1.5, memory: 1, want: 2},
		{name: "memory decides", runtime: machine.RuntimeDocker, cpus: 0.5, memory: 3, want: 2},
		{name: "the whole machine", runtime: machine.RuntimeDocker, cpus: 4, memory: 8, want: 1},
		{name: "small commands", runtime: machine.RuntimeDocker, cpus: 0.1, memory: 1, want: 8},
		{name: "the machine itself", runtime: machine.RuntimeHost, cpus: 0.1, memory: 1, want: 1},
		{name: "half of a worker", runtime: machine.RuntimeAgentSubstrate, workers: oneWorker(4000, 5120), want: 2},
		{name: "two workers", runtime: machine.RuntimeAgentSubstrate, cpus: 2, memory: 4, workers: workers(oneWorker(4000, 5120), oneWorker(4000, 8192)), want: 2},
		{name: "workers that say nothing of their size", runtime: machine.RuntimeAgentSubstrate, workers: oneWorker(0, 0), want: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f.agent.close()
			f.cluster.mu.Lock()
			f.cluster.workers = c.workers
			f.cluster.mu.Unlock()
			f.start()
			e := demoEnvironment()
			e.Runtime, e.CPUs, e.MemoryGiB = c.runtime, c.cpus, c.memory
			if got := howMany(f.agent.places(t.Context(), e)); got != c.want {
				t.Errorf("%d places, want %d", got, c.want)
			}
		})
	}
	counted := func(r machine.Runtime) *sharedRoom {
		e := demoEnvironment()
		e.Runtime = r
		return f.agent.places(t.Context(), e).in
	}
	docker, cluster := counted(machine.RuntimeDocker), counted(machine.RuntimeAgentSubstrate)
	if docker == nil || cluster == nil || docker == cluster || counted(machine.RuntimeHost) != docker ||
		counted(machine.RuntimeDocker) != docker || counted(machine.RuntimeAgentSubstrate) != cluster {
		t.Error("the environments of a machine or of a cluster do not count together")
	}
	if got := howMany(allowance{most: maxTasks, one: load{cpus: 1, memory: 1}, has: []load{{cpus: 1 << 40, memory: 1 << 60}}, in: &sharedRoom{}}); got != maxTasks {
		t.Errorf("%d places for %d drafts", got, maxTasks)
	}
}

func TestCatalogPlaces(t *testing.T) {
	t.Parallel()
	size, used := func() (int, uint64) { return 8, 32 << 30 }, &sharedRoom{}
	root := t.TempDir()
	mirror, drafts := filepath.Join(root, "one.git"), filepath.Join(root, "one")
	runTestGit(t, root, "init", "--bare", mirror)
	if err := os.Mkdir(drafts, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		e    workerEnvironment
		want int
	}{
		{"by its limits", workerEnvironment{CPUs: "2", Memory: "4g"}, 4},
		{"by the default limits", workerEnvironment{}, 4},
		{"no more than it says", workerEnvironment{CPUs: "2", Memory: "4g", Commands: 3}, 3},
		{"no more than fit", workerEnvironment{CPUs: "2", Memory: "16g", Commands: 3}, 2},
		{"larger than the machine", workerEnvironment{CPUs: "16", Memory: "4g"}, 1},
		{"on the machine itself", workerEnvironment{CPUs: "1", Memory: "1g", Runtime: runtimeHost, Commands: 3}, 1},
		{"in a template", workerEnvironment{CPUs: "1", Memory: "1g", Actor: &actorConfig{CLI: "/bin/cli", TokenFile: "/run/api", Context: "private", Space: "builds", Template: "go"}, Commands: 3}, 1},
	} {
		c.e.Realm, c.e.Repositories = "personal", []string{"team/one"}
		image := "sha256:" + strings.Repeat("d", 64)
		p := repositoryProfile{Realm: "personal", Base: "main", Scope: ".", Check: "true", Setup: "None", Instructions: "None", Review: "None", Environments: []string{"go"}}
		switch {
		case c.e.Runtime == runtimeHost:
			p.Prepare = &preparation{Command: "true"}
		case c.e.Actor != nil:
			c.e.Actor.Image = image
			fallthrough
		default:
			c.e.Image = image
		}
		b := workerBinding{Environment: "go", Repository: "team/one", Directory: drafts, Mirror: mirror, TokenFile: filepath.Join(root, "token")}
		all := workspaceCatalog{
			Environments: map[string]workerEnvironment{"go": c.e}, Repositories: map[string]repositoryProfile{"team/one": p},
			Bindings: map[string]workerBinding{"one": b},
		}
		cfg, image, err := all.resolve("personal", "one")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		s, err := all.store(b, cfg, image, size, used)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		_ = s.disk.Close()
		allow := s.allowed(t.Context())
		if c.e.Actor == nil && allow.in != used {
			t.Errorf("%s: a binding counts for itself", c.name)
		}
		if got := howMany(allow); got != c.want {
			t.Errorf("%s: %d places, want %d", c.name, got, c.want)
		}
	}
}

// Over an environment's endpoint, too, two drafts run at once, and a change of
// its settings gets its turn although one draft follows the other.
func TestAgentRunsDraftsAtOnce(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	open := func(scope string) workspaceArgs {
		draft := f.must("demo", "workspace_open", workspaceArgs{Scope: scope, Goal: "g", Criteria: "c"})
		return workspaceArgs{Scope: scope, Task: draft["task"].(string), Revision: 1}
	}
	long, a, b := newBlocker(t), open(scopeOf(0)), open(scopeOf(1))
	a.Command = long.command("true")
	done := make(chan error, 1)
	go func() { _, err := f.tool("demo", "workspace_exec", a); done <- err }()
	long.runs()
	b.Command = "cat cache/setup"
	if out := f.must("demo", "workspace_exec", b); out["output"] != "first\n" {
		t.Fatalf("beside a command one answered %v", out)
	}
	b.Revision++
	long.end()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	long = newBlocker(t)
	a.Revision, a.Background, a.Command = 2, true, long.command("true")
	f.must("demo", "workspace_exec", a)
	e.Setup = "mkdir -p cache && echo second > cache/setup"
	f.put("demo", e)
	waitFor(t, func() bool { return f.status("demo").Detail == "The new settings apply when the running commands end." })
	if _, err := f.tool("demo", "workspace_exec", b); err == nil || !strings.HasPrefix(err.Error(), "new settings of this environment apply as soon as") || !strings.Contains(err.Error(), "background=true") {
		t.Fatalf("a command while new settings wait: %v", err)
	}
	// Taken back, the change keeps nobody waiting.
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	if out := f.must("demo", "workspace_exec", b); out["output"] != "first\n" {
		t.Fatalf("after the change was taken back a command answered %v", out)
	}
	b.Revision++
	f.put("demo", e)
	waitFor(t, func() bool { return f.status("demo").Detail == "The new settings apply when the running commands end." })
	long.end()
	f.until("demo", machine.StateReady)
	if out := f.must("demo", "workspace_exec", b); out["output"] != "second\n" {
		t.Fatalf("after the change a command answered %v", out)
	}
}

// The first command of an environment runs whatever others do, and a further one
// only in what all of them leave.
func TestRoomIsShared(t *testing.T) {
	t.Parallel()
	const gib = 1 << 30
	half := load{cpus: 2000, memory: 4 * gib}
	machine := []load{{cpus: 4000, memory: 8 * gib}}
	in, a, b, c := &sharedRoom{}, &workspaceStore{}, &workspaceStore{}, &workspaceStore{}
	take := func(s *workspaceStore, i, mine int, one load, want bool) {
		t.Helper()
		allow := allowance{most: maxTasks, one: one, has: machine, in: in}
		if got := allow.take(place{s, scopeOf(i)}, mine, 0); got != want {
			t.Fatalf("beside %d commands one starts: %t", len(in.running), got)
		}
	}
	take(a, 0, 0, half, true)
	take(b, 0, 0, half, true)
	take(a, 1, 1, half, false)
	take(b, 1, 1, load{cpus: 100, memory: gib}, false)
	take(c, 0, 0, half, true) // More than there is, as before.
	ended := in.changes()
	in.leave(place{c, scopeOf(0)})
	select {
	case <-ended:
	default:
		t.Fatal("nobody hears of the end of a command")
	}
	take(a, 1, 1, half, false)
	in.leave(place{b, scopeOf(0)})
	take(a, 1, 1, half, true)

	// With somebody ahead there has to be room for both.
	allow := allowance{most: maxTasks, one: half, has: []load{{cpus: 6000, memory: 12 * gib}}, in: in}
	if allow.take(place{b, scopeOf(0)}, 0, 1) {
		t.Fatal("a command takes the room of the one before it")
	}
	in.leave(place{a, scopeOf(1)})
	if !allow.take(place{b, scopeOf(0)}, 0, 1) {
		t.Fatal("with room for both the second has to wait")
	}

	small, large := map[string]string{"pool": "small"}, map[string]string{"pool": "large"}
	workers := []load{{cpus: 4000, memory: 4 * gib, labels: small}, {cpus: 8000, memory: 9 * gib, labels: large}}
	for _, c := range []struct {
		name    string
		running []load
		one     load
		want    int
	}{
		{"an empty cluster", nil, half, 3},
		{"processors decide", nil, load{cpus: 4000, memory: gib}, 3},
		{"memory decides", nil, load{cpus: 100, memory: 4 * gib}, 3},
		{"one of its pools", nil, load{half.cpus, half.memory, large}, 2},
		{"beside an actor in the other pool", []load{{half.cpus, half.memory, small}}, load{half.cpus, half.memory, large}, 2},
		{"beside an actor in the same pool", []load{{half.cpus, half.memory, large}}, load{half.cpus, half.memory, large}, 1},
		{"the largest first", []load{{100, gib, nil}, {100, 4 * gib, nil}}, load{cpus: 100, memory: 4 * gib}, 2},
		{"beside more than there is", []load{{100, 20 * gib, large}, {100, 20 * gib, small}}, load{cpus: 100, memory: gib}, 0},
		{"a pool that nobody has", nil, load{half.cpus, half.memory, map[string]string{"pool": "none"}}, 0},
	} {
		if got := roomFor(workers, c.running, c.one); got != c.want {
			t.Errorf("%s has room for %d, want %d", c.name, got, c.want)
		}
	}
}

// Two stores that look at the last room at once do not both get it.
func TestTheLastRoomGoesToOne(t *testing.T) {
	t.Parallel()
	one := load{cpus: 1000, memory: 1 << 30}
	for range 200 {
		allow := allowance{most: maxTasks, one: one, has: []load{{cpus: 9000, memory: 9 << 30}}, in: &sharedRoom{}}
		var got atomic.Int32
		var wg sync.WaitGroup
		begin := make(chan struct{})
		for range 8 {
			s := &workspaceStore{}
			if !allow.take(place{s, scopeOf(0)}, 0, 0) {
				t.Fatal("a first command was refused")
			}
			wg.Go(func() {
				<-begin
				if allow.take(place{s, scopeOf(1)}, 1, 0) {
					got.Add(1)
				}
			})
		}
		close(begin)
		wg.Wait()
		if got.Load() != 1 {
			t.Fatalf("%d commands got the room for one", got.Load())
		}
	}
}

// The environments of a machine count together, and a check that waits hears of
// a command that ends in another one.
func TestAgentEnvironmentsShareTheMachine(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t)) // 4 processors and 8 GiB, so two of the default size.
	scopes := map[string]int{"one": 0, "two": 0}
	open := func(id string) workspaceArgs {
		scope := scopeOf(scopes[id])
		scopes[id]++
		draft := f.must(id, "workspace_open", workspaceArgs{Scope: scope, Goal: "g", Criteria: "c"})
		return workspaceArgs{Scope: scope, Task: draft["task"].(string), Revision: 1}
	}
	for id := range scopes {
		f.put(id, demoEnvironment())
	}
	first, second := newBlocker(t), newBlocker(t)
	for id, b := range map[string]blocker{"one": first, "two": second} {
		f.until(id, machine.StateReady)
		a := open(id)
		a.Background, a.Command = true, b.command("true")
		f.must(id, "workspace_exec", a)
		b.runs()
	}
	more := open("one")
	more.Command = "true"
	want := "a command of another draft is running, and there is no room for one more. Pass background=true: the command then waits in line, starts by itself, and you are told when it ends"
	if _, err := f.tool("one", "workspace_exec", more); err == nil || err.Error() != want {
		t.Fatalf("a further command beside another environment's: %v", err)
	}
	status := f.must("one", "workspace_status", workspaceArgs{Scope: more.Scope})
	more.Command, more.Image = demoEnvironment().Check, status["image"].(string)
	done := make(chan error, 1)
	go func() { _, err := f.tool("one", "workspace_check", more); done <- err }()
	waitFor(t, func() bool {
		s := f.agent.get("one").store
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.line) == 1
	})
	second.end()
	if err := <-done; err != nil {
		t.Fatalf("a check that waited for another environment: %v", err)
	}
	first.end()
}

// The mark that a draft is busy can be gone while its command runs.
func TestOneDraftRunsOneCommand(t *testing.T) {
	t.Parallel()
	for places, want := range map[int]string{0: "already in progress", 2: "check in progress"} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			f := newGuestFixture(t, ".", preparation{Command: preparedTools})
			if places > 0 {
				f.room(places)
			}
			f.look()
			scope, busy := scopeOf(0), newBlocker(t)
			cp := f.opened(scope)
			args := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: busy.command("echo one")}
			type reply struct {
				raw any
				err error
			}
			done := make(chan reply, 1)
			go func() { raw, err := f.call(scope, "workspace_exec", args); done <- reply{raw, err} }()
			busy.runs()
			f.store.mu.Lock()
			f.store.setInFlight(scope, false) // As the end of an earlier cancel does.
			f.store.mu.Unlock()
			args.Revision, args.Command = args.Revision+1, "echo two"
			if raw, err := f.call(scope, "workspace_exec", args); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("a second command of a draft: %v, %v", raw, err)
			}
			busy.end()
			if r := <-done; r.err != nil || r.raw.(map[string]any)["output"] != "one\n" {
				t.Fatalf("the first command: %v, %v", r.raw, r.err)
			}
		})
	}
}
