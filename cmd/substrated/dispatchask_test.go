package main

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// A COMMIT'S ASK STARTS A PASS NOW. The tick here is an hour, so every pass is
// one a commit asked for: a record write used to wait for the tick.

// askedDispatcher runs a dispatcher over svc whose first tick is an hour away.
func askedDispatcher(t *testing.T, svc *dispatchService) (*triggerDispatcher, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	d := newTriggerDispatcher(svc, &wg)
	wg.Go(func() { d.run(ctx, time.Hour) })
	stop := sync.OnceFunc(func() { cancel(); wg.Wait() })
	t.Cleanup(stop)
	return d, stop
}

func TestACommitsAskStartsOnePassOfItsRepository(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		none := func(context.Context) {}
		a, b := &dispatchDataset{id: "a.localhost", process: none}, &dispatchDataset{id: "b.localhost", process: none}
		d, _ := askedDispatcher(t, &dispatchService{datasets: []*dispatchDataset{a, b}})
		began := time.Now()
		d.ask("a.localhost")
		synctest.Wait()
		if a.recordCalls() != 1 || a.calls() != 0 || b.recordCalls()+b.calls() != 0 {
			t.Fatalf("one ask ran %d record passes and %d whole ones of its repository, and %d of the other, want 1, 0 and 0",
				a.recordCalls(), a.calls(), b.recordCalls()+b.calls())
		}
		if waited := time.Since(began); waited != 0 {
			t.Fatalf("the pass waited %s", waited)
		}
	})
}

// A thousand commits in ten seconds are a pass each quarter of a second and
// not a thousand, and the last commit still has a pass after it.
func TestAsksOfABurstCoalesce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var last time.Time
		ds := &dispatchDataset{id: "a.localhost", process: func(context.Context) { last = time.Now() }}
		d, stop := askedDispatcher(t, &dispatchService{datasets: []*dispatchDataset{ds}})
		var asked time.Time
		for range 1000 {
			asked = time.Now()
			d.ask("a.localhost")
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(time.Second)
		stop()
		if n, most := ds.recordCalls(), int(10*time.Second/askedPassGap)+1; n > most || n < most/2 {
			t.Fatalf("1000 asks in 10 s ran %d passes, want about %d", n, most)
		}
		if last.Before(asked) {
			t.Fatal("no pass started after the last ask")
		}
	})
}

// An ask during a pass is one more pass when it ends, never one beside it: the
// pass may have read the changelog before the commit.
func TestAnAskDuringAPassRunsOneMoreWhenItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, high := 0, 0
		var mu sync.Mutex
		ds := &dispatchDataset{id: "a.localhost", process: func(context.Context) {
			mu.Lock()
			running++
			high = max(high, running)
			mu.Unlock()
			time.Sleep(time.Minute)
			mu.Lock()
			running--
			mu.Unlock()
		}}
		d, stop := askedDispatcher(t, &dispatchService{datasets: []*dispatchDataset{ds}})
		d.ask("a.localhost")
		time.Sleep(time.Second)
		for range 50 {
			d.ask("a.localhost")
		}
		time.Sleep(30 * time.Second)
		if n := ds.recordCalls(); n != 1 {
			t.Fatalf("%d passes started while the first ran, want 1", n)
		}
		time.Sleep(3 * time.Minute)
		stop()
		if n := ds.recordCalls(); n != 2 || high != 1 {
			t.Fatalf("%d passes ran, %d at once, want 2 and 1", n, high)
		}
	})
}

// A commit's pass runs the record triggers alone, so the tick that finds one
// running has its own pass right behind it: a repository that is written to
// all the time keeps its schedules. A tick's pass still at work is the next
// tick's as well, so from the start of one to the start of the next lies at
// most the pass, a tick, and the commit's pass that tick finds.
func TestATickBehindAnAskedPassRunsItsOwn(t *testing.T) {
	const tick, took = 5 * time.Second, 3 * time.Second
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		last, longest, whole := began, time.Duration(0), 0
		ds := &dispatchDataset{id: "a.localhost"}
		ds.process = func(context.Context) {
			if n := ds.calls(); n != whole {
				longest, last, whole = max(longest, time.Since(last)), time.Now(), n
			}
			time.Sleep(took)
		}
		ctx, cancel := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		d := newTriggerDispatcher(&dispatchService{datasets: []*dispatchDataset{ds}}, &wg)
		wg.Go(func() { d.run(ctx, tick) })
		wg.Go(func() {
			for ctx.Err() == nil {
				d.ask("a.localhost")
				time.Sleep(100 * time.Millisecond)
			}
		})
		time.Sleep(10 * time.Minute)
		cancel()
		wg.Wait()
		longest = max(longest, time.Since(last)-took)
		if most := took + tick + took; longest > most {
			t.Fatalf("a repository written to all the time went %s without a tick's pass, want at most %s (%d ran)", longest, most, whole)
		}
		if ds.recordCalls() == 0 {
			t.Fatal("no commit's pass ran beside them")
		}
	})
}

// A commit that lands while the server stops starts nothing the barrier does
// not know of.
func TestAnAskAfterTheStopStartsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ds := &dispatchDataset{id: "a.localhost", process: func(context.Context) {}}
		d, stop := askedDispatcher(t, &dispatchService{datasets: []*dispatchDataset{ds}})
		stop()
		d.ask("a.localhost")
		synctest.Wait()
		if n := ds.recordCalls(); n != 0 {
			t.Fatalf("an ask after the stop ran %d passes", n)
		}
	})
}
