package engine

// An archive pass holds its snapshot for as long as the store takes, and
// writes on the repositories' shared connections meanwhile. On one pool, as
// many passes as it has connections each wait for one only another of them
// can release, and every request of every repository waits behind them
// (issue #1458, decision 0379).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

// heldStore answers no put of a history piece until open is closed: a store
// that hangs while the pass that sent the put is inside its snapshot. held
// receives once for each put that waits.
type heldStore struct {
	archive.Store
	held chan struct{}
	open chan struct{}
}

func (s *heldStore) Put(ctx context.Context, key string, body io.ReadSeeker, size int64) error {
	if strings.Contains(key, "/"+changelogfile.ChangelogSubdir+"/") {
		select {
		case <-s.open:
		case s.held <- struct{}{}:
			select {
			case <-s.open:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return s.Store.Put(ctx, key, body, size)
}

// More repositories archive at once than the shared pool has connections, at
// the smallest pool Open accepts, against a store that hangs. A request to a
// repository is answered, a write included; a pass that waits for its turn
// holds nothing of its repository and ends with its context; and every pass
// ends once the store answers.
func TestArchivePassesOfManyRepositoriesLeaveTheSharedPoolToRequests(t *testing.T) {
	t.Parallel()
	const waiting = 2
	const passes = max(MinRepositoryConnections, ArchiveConnections) + waiting
	dir, err := archive.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := &heldStore{Store: dir, held: make(chan struct{}), open: make(chan struct{})}
	answer := sync.OnceFunc(func() { close(store.open) })
	opened, err := OpenForTest(t, context.Background(), MigratedDSN(t), WithDataRoot(t.TempDir()),
		WithRepositoryConnections(MinRepositoryConnections), WithArchive(store), WithArchiveInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		answer()
		_ = opened.Close()
	})
	svc := opened.(*service)
	// The bound of a failing run alone: a run that passes waits for no clock.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	datasets := make([]*dataset, passes)
	for i := range datasets {
		name := fmt.Sprintf("p%02d-%s", i, testdb.Repository(t))
		if _, err := svc.CreateRepository(ctx, name); err != nil {
			t.Fatalf("create repository %s: %v", name, err)
		}
		ds, err := svc.Dataset(ctx, name)
		if err != nil {
			t.Fatalf("open repository %s: %v", name, err)
		}
		datasets[i] = ds.(*dataset)
	}
	stop, stopWaiting := context.WithCancel(ctx)
	defer stopWaiting()

	done := make(chan error, passes)
	pass := func(ctx context.Context, ds *dataset) { done <- ds.ArchivePass(ctx) }
	for _, ds := range datasets[:ArchiveConnections] {
		go pass(ctx, ds)
	}
	for i := range ArchiveConnections {
		select {
		case <-store.held:
		case <-time.After(20 * time.Second):
			st := svc.repoPool.Stat()
			t.Fatalf("%d of %d passes reached the store; the shared pool has %d of %d connections out: the passes wait for one another",
				i, ArchiveConnections, st.AcquiredConns(), st.MaxConns())
		}
	}
	// No pass inside its snapshot keeps a shared connection between two
	// statements. The pool resets one after its statement returned it, so the
	// count is waited for.
	for svc.repoPool.Stat().AcquiredConns() != 0 {
		if ctx.Err() != nil {
			t.Fatalf("%d passes inside their snapshot keep %d shared connections, want none", ArchiveConnections, svc.repoPool.Stat().AcquiredConns())
		}
		time.Sleep(time.Millisecond)
	}

	waiters := datasets[ArchiveConnections:]
	for _, ds := range waiters {
		go pass(stop, ds)
	}
	// A pass that waits has its own lock and has let the state's go.
	for _, ds := range waiters {
		for ds.archive.passing.TryLock() {
			ds.archive.passing.Unlock()
			if ctx.Err() != nil {
				t.Fatal("a pass did not start")
			}
			time.Sleep(time.Millisecond)
		}
	}
	for _, ds := range waiters {
		// The state, which a retake of the lease resets while every write
		// is refused; the spool's cut, which a compaction takes; and the
		// blobs, which a collection deletes. known is set before the wait.
		for known := false; !known; {
			if ctx.Err() != nil {
				t.Fatal("a pass that waits for its connection keeps its repository's archive state")
			}
			if ds.archive.mu.TryLock() {
				known = ds.archive.known
				ds.archive.mu.Unlock()
			}
			time.Sleep(time.Millisecond)
		}
		cut, err := ds.spoolCopy.hold(ctx)
		if err != nil {
			t.Fatalf("a pass that waits for its connection keeps compactions out: %v", err)
		}
		cut()
		if ds.blobHeld("sha256:any") {
			t.Error("a pass that waits for its connection holds its repository's blobs")
		}
	}

	// Every repository answers a write and a read: one whose pass is held,
	// and one whose pass waits.
	for i, ds := range datasets {
		rec, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: "substrate.reamde.dev/llm/memory", Properties: map[string]any{"text": "written while the store hangs"},
		})
		if err != nil {
			t.Fatalf("repository %d refused a write while %d passes are held: %v", i, ArchiveConnections, err)
		}
		if _, err := ds.Get(ctx, "substrate.reamde.dev/llm/memory", rec.ID); err != nil {
			t.Fatalf("repository %d refused a read while %d passes are held: %v", i, ArchiveConnections, err)
		}
	}

	// A server that stops ends a pass that waits.
	stopWaiting()
	for range waiters {
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("a pass whose server stops ended with %v, want its context's end", err)
			}
		case <-ctx.Done():
			t.Fatal("a pass that waits for its connection outlived its context")
		}
	}

	answer()
	for range ArchiveConnections {
		if err := <-done; err != nil {
			t.Fatalf("a pass the store held up: %v", err)
		}
	}
	for i, ds := range datasets {
		if err := ds.ArchivePass(ctx); err != nil {
			t.Fatalf("repository %d's next pass: %v", i, err)
		}
		head, err := ds.Head(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if ds.archive.mark != head.Seq {
			t.Errorf("repository %d's archive is at %d, its head is %d", i, ds.archive.mark, head.Seq)
		}
	}
}

// A retake of the writer lease that resets the archive's state while a pass
// waits for its connection ends that pass: what it read of the record is of
// the lease before. The next pass reads the record again.
func TestAPassResetWhileItWaitsForItsConnectionStops(t *testing.T) {
	t.Parallel()
	d := openInternalDataset(t, WithArchiveInterval(time.Hour))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var giveBack []func()
	for range ArchiveConnections {
		_, back, err := d.svc.archiveConn(ctx, d.scope)
		if err != nil {
			t.Fatal(err)
		}
		defer back()
		giveBack = append(giveBack, back)
	}
	done := make(chan error, 1)
	go func() { done <- d.ArchivePass(ctx) }()
	for reset := false; !reset; {
		if ctx.Err() != nil {
			t.Fatal("the pass never waited for its connection")
		}
		if d.archive.mu.TryLock() {
			reset, d.archive.known = d.archive.known, false
			d.archive.mu.Unlock()
		}
		time.Sleep(time.Millisecond)
	}
	for _, back := range giveBack {
		back()
	}
	if err := <-done; !errors.Is(err, errArchiveReset) {
		t.Fatalf("a pass reset while it waited ended with %v, want errArchiveReset", err)
	}
	if err := d.ArchivePass(ctx); err != nil {
		t.Fatalf("the next pass: %v", err)
	}
}

// While a repository waits for its turn, the delay the metrics report goes on
// growing: other repositories' long copies may hold every archive connection
// for an hour, and an alert on the delay must fire meanwhile.
func TestTheArchiveDelayGrowsWhileAPassWaitsForItsConnection(t *testing.T) {
	t.Parallel()
	d := openInternalDataset(t, WithArchiveInterval(10*time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for range ArchiveConnections {
		_, back, err := d.svc.archiveConn(ctx, d.scope)
		if err != nil {
			t.Fatal(err)
		}
		defer back()
	}
	if _, err := d.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: "substrate.reamde.dev/llm/memory", Properties: map[string]any{"text": "written while the pass waits"},
	}); err != nil {
		t.Fatal(err)
	}
	for d.archive.stats().Pending == 0 {
		if ctx.Err() != nil {
			t.Fatal("the archive reports no delay while its pass waits for a connection")
		}
		time.Sleep(time.Millisecond)
	}
}
