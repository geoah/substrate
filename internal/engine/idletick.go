package engine

import (
	"sync/atomic"
	"time"
)

// IDLE TICKS (decision 0380). A tick's pass reads a repository's triggers,
// cursors, fire states, parks, watches, scheduled actions and alerts, and on a
// repository nothing happens in it finds the same nothing at every tick. So
// each part of the pass says what it left: nothing to do before a commit, or
// nothing before a time. A tick at which every part still says so is skipped,
// without a statement (SkipIdleTick).
//
// A part says it only of what it read whole. One that failed, found work, or
// left work to something that runs says nothing, and the next tick runs the
// pass as if there were no gate. All that the parts read is this process's to
// change (decision 0083) and changes in a transaction that appends to the
// changelog, so the commits this process counts stand for "it may have
// changed" (passedCommit). What changes otherwise is asked at the tick itself.

// idlePart is one part of a tick's pass.
type idlePart int

const (
	idleWatches  idlePart = iota // ProcessWorkspaceWatches
	idleActions                  // ProcessScheduledActions
	idlePaged                    // sweepPagedCursors
	idleWebhooks                 // runPendingWebhooks
	idleRetries                  // runDueRetries
	idleTriggers                 // the two lanes, and the agents behind them
	idleHealth                   // raiseFailingAlerts
	idleParts
)

// idleTicksMax is how many ticks in a row an idle repository skips before a
// pass runs all the same: five minutes of the default tick. No work is known
// to need it.
const idleTicksMax = 60

// idleGate is what the parts of a repository's last passes left.
type idleGate struct {
	// commits counts the transactions of this process that may have changed
	// what a pass reads.
	commits atomic.Uint64
	// turns numbers the holders of the changelog lock. A COMMIT whose answer
	// was lost may land after everything read since, and is known to have
	// ended once a later holder committed: proved past doubted.
	turns, doubted, proved atomic.Uint64

	parts [idleParts]atomic.Pointer[idleLook]
	// reached are the triggers the last whole look of the lanes reached.
	reached atomic.Pointer[[]string]
	skipped atomic.Int32
}

// idleLook is one part's read of the repository.
type idleLook struct {
	gate    *idleGate
	part    idlePart
	commits uint64
	// clock is what the part reads its due times by, seen what it said when
	// the look began, and due the first time from which the part has
	// something to do, zero for none.
	clock     func() time.Time
	seen, due time.Time
}

// lookForWork begins a part's look, before its first read. Until nothingLeft
// the part says nothing, so one that returns early has the next tick run.
func (ds *dataset) lookForWork(part idlePart, clock func() time.Time) *idleLook {
	ds.idle.parts[part].Store(nil)
	// Without the monotonic reading: a wall clock that is set moves the due
	// times with it.
	return &idleLook{gate: &ds.idle, part: part, commits: ds.idle.commits.Load(), clock: clock, seen: clock().Round(0)}
}

// until says that the part has something to do from due on.
func (l *idleLook) until(due time.Time) {
	if l.due.IsZero() || due.Before(l.due) {
		l.due = due.Round(0)
	}
}

// nothingLeft ends a look that left nothing but what it said until of.
func (l *idleLook) nothingLeft() { l.gate.parts[l.part].Store(l) }

// holds reports whether the look still stands, and will for another every: a
// pass reads its clock some time after its tick, so what falls due before the
// next tick may be this one's.
func (l *idleLook) holds(every time.Duration) bool {
	if l == nil || l.commits != l.gate.commits.Load() {
		return false
	}
	if l.due.IsZero() {
		return true
	}
	now := l.clock().Round(0)
	return !now.Before(l.seen) && now.Add(every).Before(l.due)
}

// passedCommit follows a COMMIT of a transaction that held the changelog lock
// as holder turn.
func (g *idleGate) passedCommit(turn uint64, inDoubt bool) {
	last := &g.proved
	if inDoubt {
		last = &g.doubted
	}
	for {
		was := last.Load()
		if was >= turn || last.CompareAndSwap(was, turn) {
			break
		}
	}
	g.commits.Add(1)
}

// changed says that what a pass reads may have changed otherwise.
func (g *idleGate) changed() { g.commits.Add(1) }

// SkipIdleTick implements substrate.Service.
func (s *service) SkipIdleTick(repository string, every time.Duration) bool {
	s.mu.Lock()
	ds := s.datasets[repository]
	s.mu.Unlock()
	return ds != nil && ds.skipIdleTick(every)
}

func (ds *dataset) skipIdleTick(every time.Duration) bool {
	g := &ds.idle
	if !ds.tickIsIdle(every) || g.skipped.Add(1) > idleTicksMax {
		g.skipped.Store(0)
		return false
	}
	// What a pass does with no statement: a chat meets the spend caps as the
	// last tick read them, and a trigger's status says when the dispatcher
	// last looked at it.
	ds.spend.expire()
	if reached := g.reached.Load(); reached != nil {
		ds.markPassed(*reached...)
	}
	return true
}

func (ds *dataset) tickIsIdle(every time.Duration) bool {
	g := &ds.idle
	if doubted := g.doubted.Load(); doubted > 0 && g.proved.Load() < doubted {
		return false
	}
	if ds.interruptedRerun.Load() != rerunWalked || !ds.spoolIsEmpty() {
		return false
	}
	for i := range g.parts {
		if !g.parts[i].Load().holds(every) {
			return false
		}
	}
	return true
}

// restingTriggers reports whether none of the triggers a pass runs had
// anything to do when it began, and says when the next schedule fires. A
// trigger held at a spend cap or an allowance has: its cursor or its fire
// state stands behind.
func (ds *dataset) restingTriggers(look *idleLook, pass *passStart, schedules, records []loadedTrigger) bool {
	reached := make([]string, 0, len(schedules)+len(records))
	for _, lt := range records {
		if !pass.idleRecord(lt.ID) {
			return false
		}
		reached = append(reached, lt.ID)
	}
	for _, lt := range schedules {
		at, known := pass.firedAt(lt.ID)
		if !known {
			return false
		}
		owes, next, err := ds.nextAfter(lt.ID, lt.Schedule, lt.CreatedAt, at, ds.scheduleNow())
		if err != nil || owes {
			return false
		}
		if !next.IsZero() {
			look.until(next)
		}
		reached = append(reached, lt.ID)
	}
	ds.idle.reached.Store(&reached)
	return true
}
