package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// impatient lets a call wait a second for its command.
func (f *guestFixture) impatient() {
	f.t.Helper()
	f.room(1)
	f.look()
	f.store.config.Worktree.TimeoutSeconds = 1
}

// foreground starts a command or, without one, the check, in a call that waits.
func (f *guestFixture) foreground(ctx context.Context, scope string, cp checkpoint, command string, keep bool) (map[string]any, error) {
	name, args := "workspace_exec", workspaceArgs{Scope: scope, Task: cp.Task, Revision: cp.Revision, Command: command, Keep: keep}
	if command == "" {
		name, args.Command, args.Image = "workspace_check", f.store.config.Check, f.store.image
	}
	raw, err := f.store.call(ctx, name, args)
	if err != nil {
		return nil, err
	}
	return plainAnswer(raw), nil
}

// times is how often a command started.
func (b blocker) times() int {
	b.t.Helper()
	raw, err := os.ReadFile(b.begun)
	if err != nil {
		b.t.Fatal(err)
	}
	return strings.Count(string(raw), "\n")
}

// atRest holds what nothing that runs leaves behind.
func (f *guestFixture) atRest() {
	f.t.Helper()
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if len(f.store.placed)+len(f.store.inFlight)+len(f.store.jobs) != 0 {
		f.t.Fatalf("without a run there are places %v, calls %v and runs %v", f.store.placed, f.store.inFlight, f.store.jobs)
	}
}

func TestALongCommandGoesOnInTheBackground(t *testing.T) {
	t.Parallel()
	for _, runtime := range []string{runtimeDocker, runtimeActor, runtimeHost} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			var f *guestFixture
			switch runtime {
			case runtimeDocker:
				f = newGuestFixture(t, ".", preparation{Command: preparedTools})
			case runtimeActor:
				f = newActorFixture(t, preparation{Command: preparedTools})
			default:
				f, _ = newHostFixture(t, preparation{Command: "true"})
			}
			f.impatient()
			a, b := scopeOf(0), scopeOf(1)
			long, checks := newBlocker(t), newBlocker(t)
			cp, other := f.opened(a), f.opened(b)
			cp = f.edit(a, cp, "src/check.sh", checks.command("echo checked"))

			answer, err := f.foreground(t.Context(), a, cp, long.command("echo '// next' >> src/app.go"), true)
			if err != nil {
				t.Fatal(err)
			}
			limit := int((f.store.backgroundTimeout() + time.Minute).Seconds())
			left, _ := answer["limitSeconds"].(int)
			said, _ := answer["background"].(string)
			if answer["task"] != cp.Task || answer["revision"] != cp.Revision+1 || answer["running"] != true || left >= limit || left < limit-30 ||
				!strings.HasPrefix(said, "This command takes longer than a call can wait. It goes on in the background, ") {
				t.Fatalf("a command that takes long answered %v", answer)
			}
			cp.Revision++

			// The draft is as busy, and the place as taken, as with any other run.
			if !f.running(a) {
				t.Fatal("the status knows of no run")
			}
			if _, err := f.call(a, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "note.txt", Content: new("x\n")}); err == nil || !strings.HasPrefix(err.Error(), "check in progress") {
				t.Fatalf("an edit meanwhile: %v", err)
			}
			if _, err := f.foreground(t.Context(), b, other, "true", false); err == nil || !strings.HasPrefix(err.Error(), "a command of another draft is running") {
				t.Fatalf("a command of another draft meanwhile: %v", err)
			}
			long.end()
			waitFor(t, func() bool { return !f.running(a) })
			status := f.status(a)
			if last := status.LastExec; last == nil || last.ExitCode != 0 || last.Output != "[sandbox] Taken into the draft: src/app.go.\n" {
				t.Fatalf("the command left %+v", last)
			}
			if got := status.Checkpoint; got.Phase != "edited" || got.Revision != cp.Revision {
				t.Fatalf("the draft is %+v, and the answer had revision %d", got, cp.Revision)
			}
			if executions, _ := f.attempts(a); executions != 1 || long.times() != 1 {
				t.Fatalf("one command counts %d times and started %d times", executions, long.times())
			}
			waitFor(t, func() bool { return f.store.commands() == 0 })
			f.atRest()

			// The check does the same.
			if answer, err = f.foreground(t.Context(), a, cp, "", false); err != nil {
				t.Fatal(err)
			}
			if said, _ = answer["background"].(string); answer["running"] != true || answer["verified"] != nil || !strings.HasPrefix(said, "This check takes longer ") {
				t.Fatalf("a check that takes long answered %v", answer)
			}
			cp.Revision = answer["revision"].(int)
			checks.end()
			waitFor(t, func() bool { return !f.running(a) })
			if w, err := f.store.load(a); err != nil || !w.Verified || w.Checks != 1 || w.Revision != cp.Revision || w.LastCheck.Output != "checked\n" || checks.times() != 1 {
				t.Fatalf("the check left %+v, %v", w, err)
			}
			waitFor(t, func() bool { return f.store.commands() == 0 })
			f.atRest()
		})
	}
}

func TestALongCommandIsCanceled(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.impatient()
	scope, long := scopeOf(0), newBlocker(t)
	cp := f.opened(scope)
	answer, err := f.foreground(t.Context(), scope, cp, long.command("echo done"), false)
	if err != nil || answer["running"] != true {
		t.Fatalf("a command that takes long answered %v, %v", answer, err)
	}
	cp.Revision = answer["revision"].(int)
	raw, err := f.call(scope, "workspace_cancel", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil || raw.(map[string]any)["canceled"] != true || raw.(map[string]any)["running"] != false {
		t.Fatalf("cancel answered %v, %v", raw, err)
	}
	if w, err := f.store.load(scope); err != nil || w.Phase != "interrupted" || w.LastExec != nil {
		t.Fatalf("a canceled command left %+v, %v", w, err)
	}
	f.atRest()
	if got := f.must(scope, &cp, "echo again"); got != "again\n" {
		t.Fatalf("the next command answered %q", got)
	}
	f.atRest()
}

// A command stops with its caller, also with one that leaves in the moment in
// which the time of the call is over.
func TestACommandStopsWithItsCaller(t *testing.T) {
	t.Parallel()
	for name, late := range map[string]bool{"before the limit": false, "at the limit": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newGuestFixture(t, ".", preparation{Command: preparedTools})
			f.impatient()
			if !late {
				f.store.config.Worktree.TimeoutSeconds = 60
			}
			scope, long := scopeOf(0), newBlocker(t)
			cp := f.opened(scope)
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			done := make(chan error, 1)
			go func() {
				answer, err := f.foreground(ctx, scope, cp, long.command("true"), false)
				if err == nil {
					t.Errorf("a call without its caller answered %v", answer)
				}
				done <- err
			}()
			long.runs()
			if late {
				f.store.mu.Lock()
				time.Sleep(1500 * time.Millisecond)
				leave()
				f.store.mu.Unlock()
			} else {
				leave()
			}
			left := time.Now()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Errorf("the call ended with %v", err)
			}
			if time.Since(left) > 30*time.Second {
				t.Error("the command stopped long after its caller had left")
			}
			f.atRest()
			f.docker.mu.Lock()
			running := f.docker.containers[f.store.guests.name(scope)].running
			f.docker.mu.Unlock()
			if running {
				t.Error("the command runs on")
			}
			cp.Revision++
			if got := f.must(scope, &cp, "echo again"); got != "again\n" {
				t.Fatalf("the next command answered %q", got)
			}
		})
	}
}

// The draft stays in the call's hands until the call returns. Another one
// could come in before otherwise.
func TestACallKeepsItsDraftToTheEnd(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(1)
	f.look()
	scope, s := scopeOf(0), f.store
	f.opened(scope)
	s.mu.Lock()
	w, _, err := s.loadUnlockedCheck(scope)
	if err != nil || !s.placeLocked(scope, allowance{most: 1}, 0) {
		t.Fatal(err)
	}
	s.setInFlight(scope, true)
	job := &pendingCheck{scope: scope, done: make(chan struct{}), isExec: true, command: "echo done", attended: true}
	s.launchLocked(t.Context(), job, w)
	s.mu.Unlock()
	if n := s.commands(); n != 1 {
		t.Errorf("one command counts as %d", n)
	}
	<-job.done
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, has := s.placed[scope]; !has || !s.inFlight[scope] || s.running(scope) {
		t.Errorf("before the call returned, its place is %t, its mark %t, its run %t", has, s.inFlight[scope], s.running(scope))
	}
	if job.err != nil || plainAnswer(job.answer)["output"] != "done\n" {
		t.Errorf("the call learns %v, %v", job.answer, job.err)
	}
}

func TestWhichCommandsOutlastTheirCall(t *testing.T) {
	t.Parallel()
	one := func(context.Context) allowance { return allowance{most: 1} }
	for name, c := range map[string]struct {
		worktree *worktreeConfig
		guests   *preparedGuests
		capacity func(context.Context) allowance
		want     bool
	}{
		"a machine or a catalog":     {&worktreeConfig{}, &preparedGuests{}, one, true},
		"a worker for one project":   {&worktreeConfig{}, &preparedGuests{}, nil, false},
		"without a prepared sandbox": {&worktreeConfig{}, nil, one, false},
		"with no more time there":    {&worktreeConfig{BackgroundSeconds: 90}, &preparedGuests{}, one, false},
		"a baked checkout":           {&worktreeConfig{Actor: &actorConfig{}}, &preparedGuests{}, one, false},
		"an actor":                   {nil, nil, one, false},
	} {
		s := &workspaceStore{config: project{Worktree: c.worktree, AllowExec: true}, guests: c.guests, capacity: c.capacity}
		if s.outlastsCall() != c.want {
			t.Errorf("%s: %t", name, !c.want)
		}
		if c.guests == nil {
			continue
		}
		for _, tool := range s.tools() {
			if says := strings.Contains(tool.Description, "goes on in the background by itself"); (tool.Name == "workspace_exec" || tool.Name == "workspace_check") && says != c.want {
				t.Errorf("%s: %s is told of it: %t", name, tool.Name, says)
			}
		}
	}
}

func TestACallLearnsWhyItsResultIsGone(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		spoil func(*guestFixture, string) error
		want  string
	}{
		"the draft is gone":         {func(f *guestFixture, scope string) error { return f.store.disk.Remove(scope + ".task") }, errStale.Error()},
		"the draft cannot be saved": {func(f *guestFixture, scope string) error { return f.store.disk.MkdirAll(scope+".pending/x", 0o700) }, "cannot create workspace checkpoint"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newGuestFixture(t, ".", preparation{Command: preparedTools})
			f.impatient()
			f.store.config.Worktree.TimeoutSeconds = 60
			scope, long := scopeOf(0), newBlocker(t)
			cp := f.opened(scope)
			done := make(chan error, 1)
			go func() {
				_, err := f.foreground(t.Context(), scope, cp, long.command("true"), false)
				done <- err
			}()
			long.runs()
			if err := c.spoil(f, scope); err != nil {
				t.Fatal(err)
			}
			long.end()
			if err := <-done; err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Fatalf("the call ended with %v", err)
			}
			f.atRest()
		})
	}
}
