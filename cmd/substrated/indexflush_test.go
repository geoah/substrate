package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// flushAnswers is a service whose index flushes end as the test lists them.
type flushAnswers struct {
	substrate.Service
	left []error
}

func (f *flushAnswers) FlushIndexes(context.Context) (int64, error) {
	err := f.left[0]
	f.left = f.left[1:]
	return 0, err
}

// The passes are seconds apart, so a fault that lasts is said when it begins
// and when it ends. A pass the shutdown cut off is no fault.
func TestTheIndexFlushSaysWhenItBeginsToFailAndWhenItWorksAgain(t *testing.T) {
	var logs syncWriter
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	broken := errors.New("must be owner of index")
	svc := &flushAnswers{left: []error{nil, broken, broken, nil, nil, broken, context.Canceled}}
	flush := newIndexFlush(svc)
	var said []int
	for range 6 {
		flush(context.Background())
		said = append(said, strings.Count(logs.String(), "\n"))
	}
	for i, want := range []int{0, 1, 1, 2, 2, 3} {
		if said[i] != want {
			t.Fatalf("lines after each pass: %v, want 0, 1, 1, 2, 2, 3\n%s", said, logs.String())
		}
	}
	if out := logs.String(); strings.Count(out, "index flush failed") != 2 || strings.Count(out, "index flush works again") != 1 ||
		!strings.Contains(out, broken.Error()) {
		t.Fatalf("the log does not say the two faults, their reason and the one end:\n%s", out)
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	newIndexFlush(svc)(stopped)
	if n := strings.Count(logs.String(), "\n"); n != 3 {
		t.Fatalf("a pass the shutdown cut off was said:\n%s", logs.String())
	}
}
