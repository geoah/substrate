package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// A pass pauses for the agents in flight with its snapshot held, and an index
// build waits out that snapshot, so a pass never pauses while a build runs,
// and a pause a build starts during ends at the next poll: an agent's
// declaration whose build waited on the pass, while the pass waited on the
// agent, ended at the agent's deadline with nothing applied (#1496).
func TestAnArchivePassDoesNotPauseWhileAnIndexBuildRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		s := &service{archiveYieldAt: 1, archiveYieldMax: time.Hour}
		s.invocationStarted()
		p := s.newArchivePacer("r")

		s.indexBuildStarted()
		if err := p.yield(ctx); err != nil {
			t.Fatalf("yield beside a build: %v", err)
		}
		if p.paused != 0 {
			t.Fatalf("the pass paused %s while a build ran", p.paused)
		}
		s.indexBuildEnded()

		done := make(chan error, 1)
		go func() { done <- p.yield(ctx) }()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("yield returned (%v) while an agent ran and no build did", err)
		default:
		}

		// A build starts while the pass pauses: the pause ends at the next
		// poll, one poll after it began.
		s.indexBuildStarted()
		defer s.indexBuildEnded()
		time.Sleep(archiveYieldPoll)
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("yield: %v", err)
			}
		default:
			t.Fatal("a pause went on past the poll after a build started")
		}
		if p.paused != archiveYieldPoll {
			t.Fatalf("the pass paused %s, want one poll, %s", p.paused, archiveYieldPoll)
		}
	})
}

// A pass takes one core at most, so what pauses it is an invocation for every
// four cores: any at all where a body beside the pass meets it, and more where
// cores are free. A pass that paused for every one fell hours behind a server
// whose bodies ran back to back.
func TestAnArchivePassGoesOnWhileCoresAreFree(t *testing.T) {
	for cores, want := range map[int]int64{1: 1, 4: 1, 7: 1, 8: 2, 32: 8} {
		if got := archiveYieldAt(cores); got != want {
			t.Errorf("on %d cores %d invocations pause a pass, want %d", cores, got, want)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		s := &service{archiveYieldAt: 2, archiveYieldMax: time.Hour}
		p := s.newArchivePacer("r")
		s.invocationStarted()
		if err := p.yield(t.Context()); err != nil {
			t.Fatalf("yield beside one invocation: %v", err)
		}
		if p.paused != 0 {
			t.Fatalf("the pass paused %s with a core to spare", p.paused)
		}

		s.invocationStarted()
		done := make(chan error, 1)
		go func() { done <- p.yield(t.Context()) }()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("yield returned (%v) while invocations wanted the cores", err)
		default:
		}

		// One of the two ends: the pass goes on beside the other.
		s.invocationEnded()
		time.Sleep(archiveYieldPoll)
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("yield: %v", err)
			}
		default:
			t.Fatal("the pass waited for the last invocation")
		}
		if p.paused != archiveYieldPoll {
			t.Fatalf("the pass paused %s, want one poll, %s", p.paused, archiveYieldPoll)
		}
	})
}
