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

// buildAnswers is a service whose list index builds end as the test lists
// them.
type buildAnswers struct {
	substrate.Service
	left  []error
	calls int
}

func (b *buildAnswers) BuildListIndexes(context.Context) error {
	err := b.left[b.calls]
	b.calls++
	return err
}

// A build that fails is tried again until the database has the indexes, and
// then never again. One the shutdown cut off is no fault and no second try.
func TestTheListIndexBuildIsTriedUntilItWorks(t *testing.T) {
	var logs syncWriter
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	full := errors.New("no space left on device")
	svc := &buildAnswers{left: []error{full, full, nil, full}}
	buildListIndexes(context.Background(), svc, time.Millisecond)
	if svc.calls != 3 {
		t.Fatalf("built %d times, want 3: two that failed and the one that worked", svc.calls)
	}
	if n := strings.Count(logs.String(), full.Error()); n != 2 {
		t.Fatalf("said %d failures, want 2:\n%s", n, logs.String())
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	svc = &buildAnswers{left: []error{context.Canceled, nil}}
	buildListIndexes(stopped, svc, time.Millisecond)
	if svc.calls != 1 || strings.Contains(logs.String(), context.Canceled.Error()) {
		t.Fatalf("a build the shutdown cut off ran %d times:\n%s", svc.calls, logs.String())
	}
}
