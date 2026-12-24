package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// enqueue starts a command or, without one, the check, which has to wait.
func (f *guestFixture) enqueue(scope string, cp *checkpoint, command string) map[string]any {
	f.t.Helper()
	name, args := "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command, Background: true}
	if command == "" {
		name, args.Command, args.Image = "workspace_check", f.store.config.Check, f.store.image
	}
	raw, err := f.call(scope, name, args)
	if err != nil {
		f.t.Fatal(err)
	}
	out := raw.(map[string]any)
	cp.Revision = out["revision"].(int)
	if out["running"] != true || out["waiting"] == nil {
		f.t.Fatalf("a run without a place answered %v", out)
	}
	return out
}

// lookAt is the whole of a draft's status.
func (f *guestFixture) lookAt(scope string) map[string]any {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		f.t.Fatal(err)
	}
	return plainAnswer(raw)
}

func (f *guestFixture) attempts(scope string) (executions, checks int) {
	f.t.Helper()
	w, err := f.store.load(scope)
	if err != nil || w == nil {
		f.t.Fatalf("the draft is %v, %v", w, err)
	}
	return w.Executions, w.Checks
}

// didNotRun holds what a server finds after a run that never started: no exit
// code, and the reason as the output.
func (f *guestFixture) didNotRun(scope, key, reason string) {
	f.t.Helper()
	status := f.lookAt(scope)
	last, _ := status[key].(map[string]any)
	output, _ := last["output"].(string)
	if _, exit := last["exitCode"]; exit || status["checkRunning"] != false || status["waiting"] != nil || !strings.Contains(output, " did not run. "+reason) {
		f.t.Fatalf("after a run that did not start the status is %v", status)
	}
	if executions, checks := f.attempts(scope); executions != 0 || checks != 0 {
		f.t.Fatalf("a run that did not start counts: %d executions, %d checks", executions, checks)
	}
}

func lineFixture(t *testing.T) (*guestFixture, blocker) {
	t.Helper()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(1)
	f.look()
	cp, busy := f.opened(scopeOf(5)), newBlocker(t)
	if err := f.background(scopeOf(5), &cp, busy.command("true")); err != nil {
		t.Fatal(err)
	}
	busy.runs()
	return f, busy
}

// lineLooked waits until the next look at the line is lineLook away, unless a
// place gets free.
func (f *guestFixture) lineLooked() {
	f.t.Helper()
	waitFor(f.t, func() bool {
		f.store.mu.Lock()
		defer f.store.mu.Unlock()
		return f.store.freed != nil
	})
}

func TestRunsWaitInLine(t *testing.T) {
	t.Parallel()
	for _, runtime := range []string{runtimeDocker, runtimeHost} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			var f *guestFixture
			if runtime == runtimeHost {
				f, _ = newHostFixture(t, preparation{Command: "true"})
			} else {
				f = newGuestFixture(t, ".", preparation{Command: preparedTools})
			}
			f.room(1)
			f.look()
			a, b, c := scopeOf(0), scopeOf(1), scopeOf(2)
			busy, second, third := newBlocker(t), newBlocker(t), newBlocker(t)
			first := f.opened(a)
			if err := f.background(a, &first, busy.command("true")); err != nil {
				t.Fatal(err)
			}
			busy.runs()

			checked := f.edit(b, f.opened(b), "src/check.sh", second.command("cat note.txt 2>/dev/null; echo checked"))
			accepted := checked.Revision + 1
			one := f.enqueue(b, &checked, "")
			limit := int((linePatience + f.store.backgroundTimeout() + time.Minute).Seconds())
			if checked.Revision != accepted || one["limitSeconds"] != limit || !strings.HasPrefix(one["waiting"].(string), "This check waits in line for a place. It is the next one. ") {
				t.Fatalf("the first in line was told %v", one)
			}
			ran := f.edit(c, f.opened(c), "note.txt", "three\n")
			two := f.enqueue(c, &ran, third.command("cat note.txt"))
			if !strings.HasPrefix(two["waiting"].(string), "This command waits in line for a place. 1 other waits before it. ") {
				t.Fatalf("the second in line was told %v", two)
			}
			if status := f.lookAt(c); status["checkRunning"] != true || status["waiting"] != two["waiting"] {
				t.Fatalf("while it waits the status is %v", status)
			}
			for _, scope := range []string{b, c} {
				if executions, checks := f.attempts(scope); executions != 0 || checks != 0 {
					t.Fatalf("a run in line counts already: %d executions, %d checks", executions, checks)
				}
			}

			// The draft is as busy as with a run.
			for name, args := range map[string]workspaceArgs{
				"workspace_exec":       {Command: "true"},
				"workspace_check":      {Command: f.store.config.Check, Image: f.store.image, Background: true},
				"workspace_edit":       {Path: "note.txt", Content: strPtr("four\n")},
				"workspace_checkpoint": {Completed: "a", Next: "b", Evidence: "c"},
				"workspace_publish":    {Title: "t", Body: "b"},
			} {
				args.Task, args.Revision = ran.Task, ran.Revision
				if _, err := f.call(c, name, args); err == nil || !strings.HasPrefix(err.Error(), "check in progress") {
					t.Errorf("%s of a draft in line: %v", name, err)
				}
			}
			if _, err := f.call(c, "workspace_close", workspaceArgs{Task: ran.Task, Revision: ran.Revision, IdleOnly: true}); err == nil {
				t.Fatal("a draft in line counts as idle")
			}
			if _, err := f.call(c, "workspace_read", workspaceArgs{Task: ran.Task, Revision: ran.Revision, Path: "note.txt"}); err != nil {
				t.Fatal(err)
			}

			// Each starts by itself, in the order that they came.
			busy.end()
			second.runs()
			if status := f.lookAt(c); !strings.Contains(status["waiting"].(string), "It is the next one.") {
				t.Fatalf("the last in line is told %v", status["waiting"])
			}
			if status := f.lookAt(b); status["checkRunning"] != true || status["waiting"] != nil {
				t.Fatalf("a run that started says %v", status)
			}
			if _, err := os.Stat(third.begun); err == nil {
				t.Fatal("two run where there is one place")
			}
			second.end()
			third.runs()
			third.end()
			waitFor(t, func() bool { return !f.running(b) && !f.running(c) })
			w, err := f.store.load(b)
			if err != nil || !w.Verified || w.Revision != checked.Revision || w.Checks != 1 || w.LastCheck == nil || w.LastCheck.Output != "checked\n" {
				t.Fatalf("the check left %+v, %v", w, err)
			}
			w, err = f.store.load(c)
			if err != nil || w.Revision != ran.Revision || w.Executions != 1 || w.LastExec == nil || w.LastExec.Output != "three\n" || w.Phase != "completed" {
				t.Fatalf("the command left %+v, %v", w, err)
			}
			f.store.mu.Lock()
			defer f.store.mu.Unlock()
			if len(f.store.line) != 0 || len(f.store.placed) != 0 || len(f.store.jobs) != 0 {
				t.Errorf("%d wait, %d have a place and %d jobs are left", len(f.store.line), len(f.store.placed), len(f.store.jobs))
			}
		})
	}
}

// What a draft was before is what it is after a run that did not start.
func TestLeavingTheLine(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	a, b, c := scopeOf(0), scopeOf(1), scopeOf(2)
	points := map[string]*checkpoint{}
	for _, scope := range []string{a, b, c} {
		cp := f.opened(scope)
		points[scope] = &cp
	}
	f.enqueue(a, points[a], "true")
	f.enqueue(b, points[b], "")
	last := newBlocker(t)
	f.lineLooked()
	f.store.mu.Lock()
	told := f.store.freed
	f.store.mu.Unlock()
	f.enqueue(c, points[c], last.command("echo last"))
	select {
	case <-told:
	default:
		t.Error("nobody looks at a run that joins the line")
	}

	raw, err := f.call(a, "workspace_cancel", workspaceArgs{Task: points[a].Task, Revision: points[a].Revision})
	if out, _ := raw.(map[string]any); err != nil || out["canceled"] != true || out["running"] != false || out["phase"] != "opened" {
		t.Fatalf("a run in line was canceled: %v, %v", raw, err)
	}
	f.didNotRun(a, "lastExec", lineCanceled)
	*points[a] = f.edit(a, *points[a], "note.txt", "more\n")

	if _, err := f.call(b, "workspace_close", workspaceArgs{Task: points[b].Task, Revision: points[b].Revision}); err != nil {
		t.Fatal(err)
	}
	if w, err := f.store.load(b); err != nil || w != nil {
		t.Fatalf("a closed draft is %v, %v", w, err)
	}
	if _, err := os.Stat(f.store.worktreePath(b)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the checkout of a closed draft: %v", err)
	}
	if !strings.Contains(f.lookAt(c)["waiting"].(string), "It is the next one.") {
		t.Fatal("those that left the line still count")
	}
	busy.end()
	last.runs()
	last.end()
	waitFor(t, func() bool { return !f.running(c) })
	if got := f.must(a, points[a], "cat note.txt"); got != "more\n" {
		t.Fatalf("after its run was canceled a draft answers %q", got)
	}
	if _, found := f.lookAt(a)["lastExec"].(*result); !found {
		t.Fatal("a later command leaves the word of the one that did not run")
	}

	// New settings can take away what an earlier check proved.
	w := &workspace{Queued: &queuedRun{Phase: "verified"}}
	if w.notStarted(lineCanceled); w.Phase != "edited" {
		t.Fatalf("a draft without a passed check is %s", w.Phase)
	}
}

func TestTheLineIsShort(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	for i := range maxWaiting {
		cp := f.opened(scopeOf(i))
		f.enqueue(scopeOf(i), &cp, fmt.Sprintf("echo %d", i))
	}
	scope := scopeOf(maxWaiting)
	cp := f.opened(scope)
	want := "4 commands of other drafts wait in line already, and no more can. Read and edit this draft meanwhile, and try again in a few minutes"
	if err := f.background(scope, &cp, "true"); err == nil || err.Error() != want {
		t.Fatalf("one more than may wait: %v", err)
	}
	if w, err := f.store.load(scope); err != nil || w.Executions != 0 || w.Revision != cp.Revision || w.Phase != "opened" {
		t.Fatalf("a refused command left %+v, %v", w, err)
	}
	busy.end()
	for i := range maxWaiting {
		waitFor(t, func() bool { return !f.running(scopeOf(i)) })
		if last := f.status(scopeOf(i)).LastExec; last == nil || last.Output != fmt.Sprintf("%d\n", i) {
			t.Errorf("number %d in line left %+v", i, last)
		}
	}
}

// A run that waited too long ends, and the callback says so like any other end.
func TestARunWaitsAnHourAtMost(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	calls := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls <- string(body)
	}))
	defer srv.Close()
	scope := scopeOf(0)
	cp := f.opened(scope)
	raw, err := f.call(scope, "workspace_check", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.store.image,
		Background: true, CallbackURL: srv.URL, CallbackToken: strings.Repeat("t", 32),
	})
	if err != nil || raw.(map[string]any)["waiting"] == nil {
		t.Fatalf("the check answered %v, %v", raw, err)
	}
	from := f.now
	at := func(later time.Duration) {
		f.store.mu.Lock()
		defer f.store.mu.Unlock()
		f.now = from.Add(later)
		f.store.advanceLocked(t.Context(), allowance{most: 1}, nil)
	}
	at(linePatience - time.Second)
	if !f.running(scope) {
		t.Fatal("a run left the line before its hour was over")
	}
	at(linePatience)
	select {
	case body := <-calls:
		if !strings.Contains(body, `"phase":"opened"`) || !strings.Contains(body, cp.Task) {
			t.Fatalf("the callback says %s", body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nobody was told of a run that did not start")
	}
	f.didNotRun(scope, "lastCheck", "It waited in line for an hour, and no place got free.")
	busy.end()
}

// A draft that ends while its run waits takes the run along, whether somebody
// asks for it or not.
func TestTheLineEndsWithTheDraft(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	a, b := scopeOf(0), scopeOf(1)
	at := func(now time.Time) {
		f.store.mu.Lock()
		defer f.store.mu.Unlock()
		f.now = now
	}
	first, second := f.opened(a), f.opened(b)
	at(first.ExpiresAt.Add(-10 * time.Minute))
	for scope, cp := range map[string]*checkpoint{a: &first, b: &second} {
		if out := f.enqueue(scope, cp, "true"); out["limitSeconds"] != 600 {
			t.Fatalf("ten minutes before the end of its draft a run answered %v", out)
		}
	}
	f.store.mu.Lock()
	f.now = first.ExpiresAt
	if w, _, err := f.store.loadUnlockedCheck(a); err != nil || w != nil || f.store.running(a) || len(f.store.line) != 1 {
		t.Errorf("a draft that is over is %v, %v, and %d wait", w, err, len(f.store.line))
	}
	f.store.advanceLocked(t.Context(), allowance{most: 1}, nil)
	if len(f.store.line) != 0 || f.store.running(b) {
		t.Error("the run of a draft that is over still waits")
	}
	f.store.mu.Unlock()
	if _, err := f.store.disk.Stat(b + ".task"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a draft that is over stays: %v", err)
	}
	busy.end()
}

// The line ends with the program, and no draft is lost with it.
func TestARestartEmptiesTheLine(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(1)
	f.look()
	a, b, c := scopeOf(0), scopeOf(1), scopeOf(2)
	first, second := f.opened(a), f.edit(b, f.opened(b), "note.txt", "kept\n")
	second = f.check(b, second)
	holds, busy := f.opened(c), newBlocker(t)
	if err := f.background(c, &holds, busy.command("true")); err != nil {
		t.Fatal(err)
	}
	busy.runs()
	f.enqueue(a, &first, "true")
	f.enqueue(b, &second, "")
	before := f.store
	before.takeLine() // A program that is gone starts nothing.
	f.restart()
	f.room(1)
	f.look()
	f.didNotRun(a, "lastExec", lineRestarted)
	w, err := f.store.load(b)
	if err != nil {
		t.Fatal(err)
	}
	status := f.lookAt(b)
	if cp := status["checkpoint"].(checkpoint); !cp.Verified || cp.Phase != "verified" || cp.Checks != 1 || cp.Revision != second.Revision || w.Checks != 1 {
		t.Fatalf("a check that did not run left %+v", cp)
	}
	if got := f.must(b, &second, "cat note.txt"); got != "kept\n" {
		t.Fatalf("after the restart the draft holds %q", got)
	}
	busy.end()
	before.interrupt()
}

// The place that gets free goes to who waited, not to a call that comes later.
func TestCallsComeAfterTheLine(t *testing.T) {
	t.Parallel()
	s := &workspaceStore{line: []*waiter{{job: &pendingCheck{waiting: true}}}}
	s.mu.Lock()
	defer s.mu.Unlock()
	if taken, err := s.takePlaceLocked(t.Context(), scopeOf(0), allowance{most: 1}, false); taken || err == nil || !strings.HasPrefix(err.Error(), "commands of other drafts wait in line") {
		t.Fatalf("a call before the line: %t, %v", taken, err)
	}
	if taken, err := s.takePlaceLocked(t.Context(), scopeOf(0), allowance{most: 2}, false); !taken || err != nil {
		t.Fatalf("with room for both: %t, %v", taken, err)
	}
}

// A run in line starts as soon as the command of another environment leaves it
// room, and not before.
func TestTheLineSeesOtherEnvironments(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	half, in, other := load{cpus: 1000, memory: 1 << 30}, &sharedRoom{}, place{&workspaceStore{}, scopeOf(5)}
	allow := allowance{most: maxTasks, one: half, has: []load{{cpus: 2000, memory: 2 << 30}}, in: in}
	f.store.capacity = func(context.Context) allowance { return allow }
	f.look()
	a, b, first, second := scopeOf(0), scopeOf(1), newBlocker(t), newBlocker(t)
	mine, waits := f.opened(a), f.opened(b)
	if err := f.background(a, &mine, first.command("true")); err != nil {
		t.Fatal(err)
	}
	first.runs()
	if !allow.take(other, 0, 0) {
		t.Fatal("no room for the first command of another environment")
	}
	f.enqueue(b, &waits, second.command("true"))
	f.store.mu.Lock()
	f.store.advanceLocked(t.Context(), allow, nil)
	if len(f.store.line) != 1 || len(in.running) != 2 {
		t.Errorf("without room %d wait and %d run", len(f.store.line), len(in.running))
	}
	f.store.mu.Unlock()
	f.lineLooked()
	left := time.Now()
	in.leave(other)
	second.runs()
	if took := time.Since(left); took >= lineLook-time.Second {
		t.Fatalf("the line looked after %s", took)
	}
	first.end()
	second.end()
	waitFor(t, func() bool { return !f.running(a) && !f.running(b) })
	in.mu.Lock()
	defer in.mu.Unlock()
	if len(in.running) != 0 {
		t.Fatalf("%d commands still count", len(in.running))
	}
}

// Two calls for one draft at once: the one that waits in its call finds the
// draft busy when the other has put a run in line.
func TestACallMeetsTheLineOfItsDraft(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope := scopeOf(0)
	cp := f.opened(scope)
	check := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.store.image}
	done := make(chan error, 1)
	go func() { _, err := f.call(scope, "workspace_check", check); done <- err }()
	waitFor(t, func() bool {
		f.store.mu.Lock()
		defer f.store.mu.Unlock()
		return len(f.store.line) == 1
	})
	hold := newBlocker(t)
	f.enqueue(scope, &cp, hold.command("true"))
	busy.end()
	if err := <-done; err == nil || !strings.HasPrefix(err.Error(), "check in progress") {
		t.Fatalf("the check beside a run in line: %v", err)
	}
	hold.runs()
	hold.end()
	waitFor(t, func() bool { return !f.running(scope) })
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if len(f.store.placed) != 0 {
		t.Fatal("the place of a call that was refused is not free")
	}
}

// The end of a command is what starts the next one.
func TestTheLineMovesAtOnce(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope, next := scopeOf(0), newBlocker(t)
	cp := f.opened(scope)
	f.enqueue(scope, &cp, next.command("true"))
	f.lineLooked()
	left := time.Now()
	busy.end()
	next.runs()
	if took := time.Since(left); took >= lineLook-time.Second {
		t.Fatalf("the line looked after %s", took)
	}
	next.end()
	waitFor(t, func() bool { return !f.running(scope) })
}

// A run whose start cannot be written down does not run, and leaves its place.
func TestARunInLineNeedsItsRecord(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope := scopeOf(0)
	cp := f.opened(scope)
	f.enqueue(scope, &cp, "true")
	s, inTheWay := f.store, scope+".pending"
	s.mu.Lock()
	if err := s.disk.MkdirAll(inTheWay+"/file", 0o700); err != nil {
		t.Error(err)
	}
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	if len(s.line) != 0 || s.running(scope) || len(s.placed) != 1 {
		t.Errorf("%d wait and %d have a place", len(s.line), len(s.placed))
	}
	if err := s.disk.RemoveAll(inTheWay); err != nil {
		t.Error(err)
	}
	s.mu.Unlock()
	f.didNotRun(scope, "lastExec", "The draft could not be saved: ")
	busy.end()
	waitFor(t, func() bool { return !f.running(scopeOf(5)) })
	if got := f.must(scope, &cp, "echo again"); got != "again\n" {
		t.Fatalf("afterwards a command answered %q", got)
	}
}

// A run that waits for the preparation after a change of settings keeps no
// command of another draft from the place, and starts when it is there.
func TestARunThatCannotStartKeepsNobodyWaiting(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope, other := scopeOf(0), scopeOf(1)
	cp, second := f.opened(scope), f.opened(other)
	s, g, hold := f.store, f.store.guests, newBlocker(t)
	f.enqueue(scope, &cp, hold.command("true"))
	g.mu.Lock()
	g.profile().Command += " && true"
	g.mu.Unlock()
	s.adoptLine(s.takeLine())
	done := make(chan error, 1)
	go func() {
		_, err := f.call(other, "workspace_check", workspaceArgs{Task: second.Task, Revision: second.Revision, Command: s.config.Check, Image: s.image})
		done <- err
	}()
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.line) == 2
	})
	busy.end()
	if err := <-done; err != nil {
		t.Fatalf("a check beside a run that cannot start: %v", err)
	}
	second.Revision++
	if got := f.must(other, &second, "echo two"); !strings.HasPrefix(got, "two\n") {
		t.Fatalf("a command beside a run that cannot start answered %q", got)
	}
	if !strings.Contains(f.lookAt(scope)["waiting"].(string), "It is the next one.") {
		t.Fatal("the run did not wait for the new preparation")
	}
	if err := g.update(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	hold.runs()
	hold.end()
	waitFor(t, func() bool { return !f.running(scope) })
}

func TestWhoIsAheadInLine(t *testing.T) {
	t.Parallel()
	later := &workspaceStore{following: true}
	later.adoptLine([]*pendingCheck{{scope: scopeOf(0), waiting: true}})
	if n := later.aheadLocked(nil); n != 0 {
		t.Errorf("before a look at the new settings %d are ahead", n)
	}

	f, busy := lineFixture(t)
	cp := f.opened(scopeOf(0))
	f.enqueue(scopeOf(0), &cp, "true")
	s, g := f.store, f.store.guests
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[scopeOf(0)]
	if n := s.aheadLocked(nil); n != 1 || s.aheadLocked(s.line[0]) != 0 {
		t.Errorf("%d are ahead of a later one, want the run", n)
	}
	g.mu.Lock()
	g.profile().Command += " && true"
	g.mu.Unlock()
	job.adopted = true
	told := s.freedLocked()
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	select {
	case <-told:
	default:
		t.Error("those who wait do not hear that a run cannot start")
	}
	s.advanceLocked(t.Context(), allowance{most: 1}, nil)
	if job.blocked == nil || s.aheadLocked(nil) != 0 {
		t.Error("a run that cannot start is ahead again while the place is taken")
	}
	job.adopted, s.held = false, true
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	if !job.waiting || job.blocked != nil || s.aheadLocked(nil) != 1 {
		t.Error("a run started during a hold, or nobody noticed that it can")
	}
	s.held = false
	busy.end()
}

// And a run comes after a call that was there first and waits.
func TestARunComesAfterAnEarlierCall(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope := scopeOf(0)
	cp := f.opened(scope)
	f.enqueue(scope, &cp, "true")
	s, call := f.store, &waiter{}
	s.mu.Lock()
	s.line = slices.Insert(s.line, 0, call)
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	if job := s.jobs[scope]; job == nil || !job.waiting {
		t.Error("a run took the place of a call before it")
	}
	s.leaveLineLocked(call)
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	if job := s.jobs[scope]; job != nil && job.waiting {
		t.Error("a run waits although there is a place")
	}
	s.mu.Unlock()
	busy.end()
	waitFor(t, func() bool { return !f.running(scope) })
}

// Without a place at hand only a worker that says how many it has lines up.
func TestOneProjectHasNoLine(t *testing.T) {
	t.Parallel()
	one := func(context.Context) allowance { return allowance{most: 1} }
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.look()
	cp, other, busy := f.opened(scopeOf(0)), f.opened(scopeOf(1)), newBlocker(t)
	if err := f.background(scopeOf(0), &cp, busy.command("true")); err != nil {
		t.Fatal(err)
	}
	busy.runs()
	want := "a command of another draft is running, and only one runs at a time. Read and edit this draft meanwhile, and try again in a few minutes"
	if err := f.background(scopeOf(1), &other, "true"); err == nil || err.Error() != want {
		t.Fatalf("a second command: %v", err)
	}
	busy.end()
	for _, c := range []struct {
		worktree *worktreeConfig
		capacity func(context.Context) allowance
		want     bool
	}{
		{&worktreeConfig{}, one, true},
		{&worktreeConfig{}, nil, false},
		{&worktreeConfig{Actor: &actorConfig{}}, one, false},
		{nil, one, false},
	} {
		s := &workspaceStore{config: project{Worktree: c.worktree}, capacity: c.capacity}
		if s.linesUp() != c.want {
			t.Errorf("%+v lines up: %t", c.worktree, !c.want)
		}
	}
}

// A run whose sandbox is not ready stays in line and lets the next one pass.
func TestTheLineWaitsForTheSandbox(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope := scopeOf(0)
	cp := f.opened(scope)
	f.enqueue(scope, &cp, "cat cache/tools")
	g, s := f.store.guests, f.store
	s.mu.Lock()
	g.mu.Lock()
	images := g.images
	g.images = nil
	g.mu.Unlock()
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	if job := s.jobs[scope]; job == nil || !job.waiting || job.blocked == nil {
		t.Error("a run without a sandbox left the line")
	}
	g.mu.Lock()
	g.images = images
	g.mu.Unlock()
	s.advanceLocked(t.Context(), allowance{most: 2}, errors.New("Docker is away"))
	if job := s.jobs[scope]; job == nil || !job.waiting || job.blocked == nil {
		t.Error("a run without Docker left the line")
	}
	job := s.jobs[scope]
	job.until = f.now
	s.advanceLocked(t.Context(), allowance{most: 2}, nil)
	s.mu.Unlock()
	f.didNotRun(scope, "lastExec", "It waited in line for an hour, and at the end the sandbox could not take it: Docker is away.")
	busy.end()
}

// Runs in line outlive a change of the settings and start with the new ones,
// and a restart of the agent tells of those that did not start.
func TestAgentKeepsTheLine(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	e.CPUs = 4 // All that Docker has.
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	open := func(i int) workspaceArgs {
		draft := f.must("demo", "workspace_open", workspaceArgs{Scope: scopeOf(i), Goal: "g", Criteria: "c"})
		return workspaceArgs{Scope: scopeOf(i), Task: draft["task"].(string), Revision: 1, Background: true}
	}
	status := func(i int) map[string]any {
		return f.must("demo", "workspace_status", workspaceArgs{Scope: scopeOf(i)})
	}
	output := func(i int) string {
		waitFor(t, func() bool { return status(i)["checkRunning"] == false })
		last, _ := status(i)["lastExec"].(map[string]any)
		out, _ := last["output"].(string)
		return out
	}
	busy, a, b, c := newBlocker(t), open(0), open(1), open(2)
	a.Command, b.Command, c.Command = busy.command("true"), "cat cache/setup", "cat cache/setup"
	f.must("demo", "workspace_exec", a)
	busy.runs()
	if out := f.must("demo", "workspace_exec", b); out["waiting"] == nil {
		t.Fatalf("without a place the answer is %v", out)
	}
	e.Setup = "mkdir -p cache && echo second > cache/setup"
	f.put("demo", e)
	waitFor(t, func() bool { return f.status("demo").Detail == "The new settings apply when the running commands end." })
	// Also one that comes while the settings wait.
	if out := f.must("demo", "workspace_exec", c); out["waiting"] == nil {
		t.Fatalf("while new settings wait the answer is %v", out)
	}
	busy.end()
	for _, i := range []int{1, 2} {
		if got := output(i); got != "second\n" {
			t.Fatalf("draft %d ran with other settings than the new ones: %q", i, got)
		}
	}

	f.until("demo", machine.StateReady)
	busy = newBlocker(t)
	a.Revision, a.Command, b.Revision = 2, busy.command("true"), 2
	f.must("demo", "workspace_exec", a)
	busy.runs()
	f.must("demo", "workspace_exec", b)
	f.restart()
	f.until("demo", machine.StateReady)
	if got := output(1); !strings.HasPrefix(got, "This command did not run. "+lineRestarted) {
		t.Fatalf("after a restart the run in line says %q", got)
	}
	if cp := status(1)["checkpoint"].(map[string]any); cp["executions"] != float64(1) || cp["phase"] != "completed" {
		t.Fatalf("a run that did not start left %v", cp)
	}
}

// A run in line has the variables of its call, also after a change, and its
// output is kept clean of them. Secrets reach no other commands than they were
// opened for.
func TestARunInLineKeepsItsVariables(t *testing.T) {
	t.Parallel()
	setup := func(e *machine.Environment) { e.Setup = "mkdir -p cache && echo second > cache/setup" }
	for name, c := range map[string]struct {
		secret bool
		change func(*machine.Environment)
		want   string // how the output ends, nothing for a run that did not start
	}{
		"a secret and another setup":      {true, setup, ""},
		"a secret and another start":      {true, func(e *machine.Environment) { e.Start = "true" }, ""},
		"a secret and another size":       {true, func(e *machine.Environment) { e.CPUs = 3 }, "first\n"},
		"a plain value and another setup": {false, setup, "second\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAgentFixture(t, newAgentDocker(t))
			e := demoEnvironment()
			e.CPUs = 4
			before := variablesHeader(t, machine.Variable{Name: "WIDGET", Value: "a-widget-from-before", Secret: c.secret})
			after := variablesHeader(t, machine.Variable{Name: "WIDGET", Value: "a-new-widget", Secret: c.secret})
			f.put("demo", e, machine.VariablesHeader, before)
			f.until("demo", machine.StateReady)
			start := func(i int, command string) map[string]any {
				draft := f.must("demo", "workspace_open", workspaceArgs{Scope: scopeOf(i), Goal: "g", Criteria: "c"})
				out, err := f.tool("demo", "workspace_exec", workspaceArgs{Scope: scopeOf(i), Task: draft["task"].(string), Revision: 1, Background: true, Command: command}, machine.VariablesHeader, before)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			busy := newBlocker(t)
			start(0, busy.command("true"))
			busy.runs()
			if out := start(1, `echo "${#WIDGET} $WIDGET"; cat cache/setup`); out["waiting"] == nil {
				t.Fatalf("without a place the answer is %v", out)
			}
			c.change(&e)
			f.put("demo", e, machine.VariablesHeader, after)
			busy.end()
			var status map[string]any
			waitFor(t, func() bool {
				status = f.must("demo", "workspace_status", workspaceArgs{Scope: scopeOf(1)})
				return status["checkRunning"] == false
			})
			last, _ := status["lastExec"].(map[string]any)
			output, _ := last["output"].(string)
			if c.want == "" {
				if last["notRun"] != true || !strings.Contains(output, lineChanged) {
					t.Fatalf("the run in line left %v", last)
				}
				return
			}
			if !strings.HasPrefix(output, "20 ") || strings.Contains(output, "widget") == c.secret || !strings.HasSuffix(output, c.want) {
				t.Fatalf("the run in line left %v", last)
			}
		})
	}
}

func TestSettingsWaitForNoLine(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	cp := f.opened(scopeOf(0))
	f.enqueue(scopeOf(0), &cp, "true")
	if f.store.idle() || f.store.rest() {
		t.Fatal("a store counts as idle beside a command")
	}
	if n := f.store.commands(); n != 2 {
		t.Fatalf("%d commands, want the one that runs and the one in line", n)
	}
	f.store.hold(true)
	busy.end()
	waitFor(t, f.store.idle)
	if !f.store.rest() || !f.running(scopeOf(0)) {
		t.Fatal("a run in line keeps new settings away, or starts before them")
	}
	if s := (&workspaceStore{}); !s.rest() || !s.held {
		t.Error("a store at rest can start what waits")
	}
	jobs := f.store.takeLine()
	if len(jobs) != 1 || f.store.commands() != 0 || slices.ContainsFunc(jobs, func(j *pendingCheck) bool { return !j.waiting }) {
		t.Fatalf("the line hands over %d", len(jobs))
	}
}
