package engine

import (
	"context"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

func TestDetachedChatWritePriorityAndBudget(t *testing.T) {
	t.Parallel()
	ds, fake := openAgentDataset(t)
	lock := newChangelogHolder(t, ds)
	var foreground bool
	var budget time.Duration
	ds.agentRowWrite = func(ctx context.Context, props map[string]any) error {
		if props["role"] == "assistant" {
			deadline, _ := ctx.Deadline()
			budget = time.Until(deadline)
			foreground = ds.personFirst(ctx, substrate.ActorSystem, true)
			lock.hold()
			lock.releaseAfter(100 * time.Millisecond)
		}
		return nil
	}
	fake.script("chat", fakeTurn{content: "only once"})
	turn, log := chatInBackground(ds, "chatter", "hi")
	if err := waitTurn(t, turn); err != nil {
		t.Fatal(err)
	}
	if !foreground || budget <= agentSettleTimeout || budget > 2*time.Minute {
		t.Fatalf("chat reply foreground=%v, budget=%v", foreground, budget)
	}
	thread := log.thread()
	if rows := assistantRows(t, ds, thread); len(rows) != 1 || rows[0]["content"] != "only once" {
		t.Fatal("expected one saved reply")
	}
	if got := threadProps(t, ds, thread)["status"]; got != "ok" {
		t.Fatalf("status %v", got)
	}
}

func TestChatWriteScope(t *testing.T) {
	t.Parallel()
	hub := &turnHub{}
	for _, tt := range []struct {
		name   string
		in     agentInvocation
		person bool
		budget time.Duration
	}{
		{"detached", agentInvocation{hub: hub, stopHub: hub}, true, agentChatWriteTimeout},
		{"resume", agentInvocation{hub: hub, stopHub: hub, resume: true}, false, agentSettleTimeout},
		{"helper", agentInvocation{stopHub: hub}, false, agentSettleTimeout},
		{"attached", agentInvocation{}, false, 0},
	} {
		l := agentLoop{in: tt.in, ds: &dataset{}, leaseAt: time.Now().Add(5 * time.Minute)}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		w, done := l.writeContext(ctx)
		deadline, ok := w.Deadline()
		got := l.ds.personFirst(w, substrate.ActorSystem, true)
		if tt.person != got || tt.budget == 0 && (ok || w.Err() == nil) || tt.budget > 0 && (!ok || w.Err() != nil || time.Until(deadline) > tt.budget || time.Until(deadline) < tt.budget-time.Second) {
			t.Errorf("%s: foreground=%v, deadline=%v, err=%v", tt.name, got, deadline, w.Err())
		}
		done()
	}
}
