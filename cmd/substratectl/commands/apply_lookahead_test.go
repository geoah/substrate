package commands

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// gate wraps the fake's handler to count the record reads and writes apply
// has in flight at once. A read waits, up to a deadline, until wantReads are
// in flight together, so a run that reads one document at a time is seen
// reading one at a time.
type gate struct {
	mu                    sync.Mutex
	reads, writes         int
	maxReads, maxWrites   int
	wantReads             int
	full                  chan struct{}
	once                  sync.Once
	refuse                string // the id whose write answers 422
	limitOnce             string // the id whose first write answers 429
	limited               bool
	writesAfterRefusal    []string
	refused               bool
	next                  http.Handler
	readsDeadline         time.Duration
	writeAttemptsByRecord map[string]int
}

func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, isTask := strings.CutPrefix(r.URL.Path, tasksPath+"/")
	if !isTask {
		g.next.ServeHTTP(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		g.mu.Lock()
		g.reads++
		g.maxReads = max(g.maxReads, g.reads)
		if g.reads >= g.wantReads {
			g.once.Do(func() { close(g.full) })
		}
		g.mu.Unlock()
		select {
		case <-g.full:
		case <-time.After(g.readsDeadline):
			g.once.Do(func() { close(g.full) })
		}
		g.next.ServeHTTP(w, r)
		g.mu.Lock()
		g.reads--
		g.mu.Unlock()
	case http.MethodPut:
		g.mu.Lock()
		g.writes++
		g.maxWrites = max(g.maxWrites, g.writes)
		g.writeAttemptsByRecord[id]++
		if g.refused {
			g.writesAfterRefusal = append(g.writesAfterRefusal, id)
		}
		refuse := id == g.refuse
		if refuse {
			g.refused = true
		}
		limit := id == g.limitOnce && !g.limited
		if limit {
			g.limited = true
		}
		g.mu.Unlock()
		// Held a moment, so a second write sent beside this one overlaps it.
		time.Sleep(5 * time.Millisecond)
		switch {
		case refuse:
			writeValidation(w, []string{"name: must be a string"})
		case limit:
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"too many requests"}}`))
		default:
			g.next.ServeHTTP(w, r)
		}
		g.mu.Lock()
		g.writes--
		g.mu.Unlock()
	default:
		g.next.ServeHTTP(w, r)
	}
}

// gatedHarness is a harness whose context points at the fake through a gate.
func gatedHarness(t *testing.T, wantReads int) (*harness, *gate) {
	t.Helper()
	h := newHarness(t)
	g := &gate{next: h.fake.handler(), wantReads: wantReads, full: make(chan struct{}), readsDeadline: 2 * time.Second, writeAttemptsByRecord: map[string]int{}}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	h.server = srv.URL
	h.writeConfig()
	return h, g
}

func taskDocuments(ids ...string) string {
	var b strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&b, "---\nkind: samples.substrate.reamde.dev/tasks/task\nmetadata:\n  id: %s\ndata:\n  properties:\n    title: Task %s\n", id, id)
	}
	return b.String()
}

func taskIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("t%02d", i+1)
	}
	return ids
}

// The read before each write, which tells unchanged from updated, is sent
// ahead of the writes in front of it, applyLookahead at once, while the
// writes go one at a time and print in file order.
func TestApplyReadsAheadAndWritesOneAtATime(t *testing.T) {
	h, g := gatedHarness(t, applyLookahead)
	ids := taskIDs(3 * applyLookahead)
	h.stdin.WriteString(taskDocuments(ids...))
	out, _ := h.mustRun("apply", "-f", "-")

	var want strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&want, "samples.substrate.reamde.dev/tasks/task/%s created\n", id)
	}
	if out != want.String() {
		t.Fatalf("apply printed:\n%s\nwant:\n%s", out, want.String())
	}
	if g.maxReads != applyLookahead {
		t.Fatalf("%d reads were in flight at once, want %d", g.maxReads, applyLookahead)
	}
	if g.maxWrites != 1 {
		t.Fatalf("%d writes were in flight at once, want 1", g.maxWrites)
	}
}

// A refused write stops the run, and no document after it is written: the
// documents after a failure are not sent, as when every document went one at
// a time.
func TestApplyWritesNothingAfterARefusedDocument(t *testing.T) {
	h, g := gatedHarness(t, applyLookahead)
	ids := taskIDs(2 * applyLookahead)
	g.refuse = ids[2]
	h.stdin.WriteString(taskDocuments(ids...))
	out, _, err := h.run("apply", "-f", "-")
	if err == nil || !strings.Contains(err.Error(), "must be a string") {
		t.Fatalf("err = %v, want the refusal", err)
	}
	want := "samples.substrate.reamde.dev/tasks/task/t01 created\nsamples.substrate.reamde.dev/tasks/task/t02 created\n"
	if out != want {
		t.Fatalf("apply printed:\n%s\nwant:\n%s", out, want)
	}
	if len(g.writesAfterRefusal) != 0 {
		t.Fatalf("written after the refusal: %v", g.writesAfterRefusal)
	}
	for _, id := range ids[3:] {
		if h.fake.record(id) != nil {
			t.Fatalf("%s was stored after the refusal", id)
		}
	}
}

// Two documents for one record: the second reads after the first is
// written, so the same document twice prints created, then unchanged.
func TestApplyReadsARecordTheInputWroteAfterThatWrite(t *testing.T) {
	h, _ := gatedHarness(t, 1)
	h.stdin.WriteString(taskDocuments("t01", "t02", "t01"))
	out, _ := h.mustRun("apply", "-f", "-")
	want := "samples.substrate.reamde.dev/tasks/task/t01 created\n" +
		"samples.substrate.reamde.dev/tasks/task/t02 created\n" +
		"samples.substrate.reamde.dev/tasks/task/t01 unchanged\n"
	if out != want {
		t.Fatalf("apply printed:\n%s\nwant:\n%s", out, want)
	}
}

// A write the person's request rate refused is sent again after the
// Retry-After, and the run goes on.
func TestApplySendsAWriteAgainAfterA429(t *testing.T) {
	h, g := gatedHarness(t, 1)
	g.limitOnce = "t02"
	h.stdin.WriteString(taskDocuments("t01", "t02", "t03"))
	out, _ := h.mustRun("apply", "-f", "-")
	want := "samples.substrate.reamde.dev/tasks/task/t01 created\n" +
		"samples.substrate.reamde.dev/tasks/task/t02 created\n" +
		"samples.substrate.reamde.dev/tasks/task/t03 created\n"
	if out != want {
		t.Fatalf("apply printed:\n%s\nwant:\n%s", out, want)
	}
	if got := g.writeAttemptsByRecord["t02"]; got != 2 {
		t.Fatalf("t02 was sent %d times, want 2", got)
	}
}

// A run canceled before its reads are sent ends, though the reads that were
// never started have no answer to wait for. Which of a free slot and the
// cancellation the sender takes is random, so the run is repeated.
func TestApplyEndsWhenCanceledBeforeItsReads(t *testing.T) {
	const ref = "samples.substrate.reamde.dev/tasks/task"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	docs := make([]*document, 3)
	for i := range docs {
		docs[i] = &document{Kind: ref}
		docs[i].Metadata.ID = fmt.Sprintf("t%02d", i+1)
	}
	for range 50 {
		a := newApp("test")
		a.typeCache = []substrate.KindInfo{{Authority: "samples.substrate.reamde.dev", Package: "tasks", Name: "task", Identity: ref}}
		done := make(chan error, 1)
		go func() {
			done <- a.applyRecordDocuments(ctx, newClient("http://127.0.0.1:0", "t", nil), docs)
		}()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want the cancellation", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a canceled apply never ended")
		}
	}
}
