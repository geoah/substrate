package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// passAnswers is a service whose passes over the indexes end as the test
// lists them, and the last of which ends the server.
type passAnswers struct {
	substrate.Service
	asked chan struct{}
	left  []error
	calls int
	stop  context.CancelFunc
}

func (p *passAnswers) KeepIndexes(context.Context) error {
	err := p.left[p.calls]
	p.calls++
	if p.calls == len(p.left) {
		p.stop()
	}
	return err
}

func (p *passAnswers) IndexesAsked() <-chan struct{} { return p.asked }

// The passes go on for as long as the server does: one that failed is tried
// again, a kind that grew is seen by a later one, and an apply that asks has
// one at once. A pass the shutdown cut off is no fault.
func TestTheIndexesAreKeptForAsLongAsTheServerRuns(t *testing.T) {
	var logs syncWriter
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	keep := func(every, retry time.Duration, asks int, left ...error) *passAnswers {
		t.Helper()
		ctx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		svc := &passAnswers{asked: make(chan struct{}, asks+1), left: left, stop: stop}
		for range asks {
			svc.asked <- struct{}{}
		}
		keepIndexes(ctx, svc, every, retry)
		return svc
	}

	full := errors.New("no space left on device")
	if svc := keep(time.Millisecond, time.Millisecond, 0, full, full, nil, nil); svc.calls != 4 {
		t.Fatalf("%d passes, want 4: two that failed, the one that worked and the next look", svc.calls)
	}
	if n := strings.Count(logs.String(), full.Error()); n != 2 {
		t.Fatalf("said %d failures, want 2:\n%s", n, logs.String())
	}
	if svc := keep(time.Hour, time.Hour, 1, nil, nil); svc.calls != 2 {
		t.Fatalf("an apply that asked got %d passes, want the second at once", svc.calls)
	}
	if svc := keep(time.Hour, time.Hour, 0, context.Canceled); svc.calls != 1 || strings.Contains(logs.String(), context.Canceled.Error()) {
		t.Fatalf("a pass the shutdown cut off ran %d times:\n%s", svc.calls, logs.String())
	}
}
