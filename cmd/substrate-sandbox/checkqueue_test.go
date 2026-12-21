package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Signal exactly when the worker starts listening for cancellation, so the
// test can change a draft or cancel a queued check without racing a timer.
type waitingCheckContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *waitingCheckContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestHelperCheckAfterBackgroundDispatch(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	first, second := strings.Repeat("a", 64), strings.Repeat("b", 64)
	draft := func(scope string) checkpoint { return f.edit(scope, f.open(scope), "README.md", scope+"\n") }
	third := strings.Repeat("c", 64)
	a, b, other := draft(first), draft(second), draft(third)
	started, release := make(chan struct{}), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	f.execFn = func(ctx context.Context, _, _ string, background bool) (result, error) {
		if background {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return result{}, ctx.Err()
			}
		}
		return result{}, nil
	}
	args := func(cp checkpoint) workspaceArgs {
		return workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image}
	}
	bg := args(a)
	bg.Background = true
	if _, err := f.call(first, "workspace_check", bg); err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := f.call(first, "workspace_check", bg); err == nil || !strings.Contains(err.Error(), "check in progress") {
		t.Fatalf("duplicate check on active draft: %v", err)
	}
	queue := func(ctx context.Context, scope string, cp checkpoint) <-chan error {
		t.Helper()
		c := &waitingCheckContext{Context: ctx, waiting: make(chan struct{})}
		done := make(chan error, 1)
		next := args(cp)
		next.Scope = scope
		go func() { _, err := f.store.call(c, "workspace_check", next); done <- err }()
		select {
		case <-c.waiting:
		case err := <-done:
			t.Fatalf("check did not wait: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("timeout waiting for check to queue")
		}
		return done
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	canceled := queue(ctx, second, b)
	cancel()
	if err := <-canceled; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check: %v", err)
	}
	stale := queue(t.Context(), third, other)
	other = f.edit(third, other, "README.md", "updated while queued\n")
	next := queue(t.Context(), second, b)
	finish()
	if err := <-stale; !errors.Is(err, errStale) {
		t.Fatalf("changed draft: %v", err)
	}
	if err := <-next; err != nil {
		t.Fatal(err)
	}
	if w, err := f.store.load(third); err != nil || w.Checks != 0 || w.Revision != other.Revision {
		t.Fatalf("charged stale check: %+v %v", w, err)
	}
	for scope, cp := range map[string]checkpoint{first: a, second: b} {
		w, err := f.store.load(scope)
		if err != nil || !w.Verified || w.Checks != 1 || w.Revision != cp.Revision+1 {
			t.Fatalf("missing or repeated check: %+v %v", w, err)
		}
	}
}
