package engine

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/metrics"
	"github.com/geoah/substrate/internal/substrate"
)

// A dispatcher pass ends with its last delivery, and an agent works for
// minutes where a function takes seconds. So the triggers of agents take their
// turns behind the pass (decision 0353): it queues each one that has something
// to do and goes on, and a later pass finds it waiting or at work.

// AgentSlots is how many agents the triggers and the scheduled follow-ups of
// every repository of the process keep at work at once. They hold these and
// none of the TriggerDeliverySlots, so agents at work never keep a pass
// waiting.
const AgentSlots = 16

// agentLanes holds the agent triggers of a repository that wait for their turn
// or have it. As in a pass, schedules do not wait for records (decision 0147).
type agentLanes struct {
	mu                 sync.Mutex
	held               map[string]bool // by trigger
	records, schedules agentLane
}

// agentLane runs up to laneWorkers turns at once.
type agentLane struct {
	waiting []agentTurn // the longest wait first
	busy    map[string]bool
	workers int
}

// agentTurn is one trigger's turn. alone is what has no second turn beside
// this one: the agent of a record trigger, since two of its triggers often
// tell of one thing, and a schedule trigger itself.
type agentTurn struct{ trigger, alone string }

func turnOf(tr *trigger) agentTurn {
	if tr.Schedule != nil {
		return agentTurn{trigger: tr.ID, alone: tr.ID}
	}
	return agentTurn{trigger: tr.ID, alone: tr.CallableID}
}

func (l *agentLanes) holds(triggerID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held[triggerID]
}

// take answers the next turn of the lane. Without one the worker that asked
// ends: a turn that has to wait for another goes to the worker of that one.
func (l *agentLanes) take(lane *agentLane) (agentTurn, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := slices.IndexFunc(lane.waiting, func(t agentTurn) bool { return !lane.busy[t.alone] })
	if i < 0 {
		lane.workers--
		return agentTurn{}, false
	}
	turn := lane.waiting[i]
	lane.waiting = slices.Delete(lane.waiting, i, i+1)
	lane.busy[turn.alone] = true
	return turn, true
}

func (l *agentLanes) done(lane *agentLane, turn agentTurn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(lane.busy, turn.alone)
	delete(l.held, turn.trigger)
}

// queueAgents gives the triggers of agents that have something to do a place
// behind the pass, and answers the triggers that the pass runs itself. The
// agents work until ctx ends, which is the dispatcher's.
func (ds *dataset) queueAgents(ctx context.Context, triggers []loadedTrigger, pass *passStart) []loadedTrigger {
	var rest []loadedTrigger
	for _, lt := range triggers {
		switch {
		case ds.agentLanes.holds(lt.ID):
			// Whatever has become of the trigger, its turn comes to an end
			// first.
		case lt.Agent == nil:
			rest = append(rest, lt)
		case ds.idleAt(ctx, lt, pass):
			ds.markPassed(lt.ID)
		default:
			ds.queueAgent(ctx, lt)
		}
	}
	return rest
}

// idleAt reports whether the trigger has nothing to do. A schedule that the
// pass began with as due may have had its turn since, so its row says.
func (ds *dataset) idleAt(ctx context.Context, lt loadedTrigger, pass *passStart) bool {
	if lt.Schedule == nil {
		return pass.idleRecord(lt.ID)
	}
	at, known := pass.firedAt(lt.ID)
	if !known {
		return false
	}
	owes, err := ds.owesAfter(lt.ID, lt.Schedule, lt.CreatedAt, at, ds.scheduleNow())
	if err == nil && owes {
		if at, err = ds.ensureScheduleState(ctx, lt.ID); err == nil {
			owes, err = ds.owesAfter(lt.ID, lt.Schedule, lt.CreatedAt, at, ds.scheduleNow())
		}
	}
	return err == nil && !owes
}

func (ds *dataset) queueAgent(ctx context.Context, lt loadedTrigger) {
	l := &ds.agentLanes
	lane := &l.records
	if lt.Schedule != nil {
		lane = &l.schedules
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held == nil {
		l.held, l.records.busy, l.schedules.busy = map[string]bool{}, map[string]bool{}, map[string]bool{}
	}
	l.held[lt.ID] = true
	lane.waiting = append(lane.waiting, turnOf(lt.trigger))
	if lane.workers < ds.svc.laneWorkers && ds.spawn("agent triggers", func(work context.Context) {
		// The dispatcher stops before the service does, and its agents with
		// it: a turn that has yet to begin then ends at once.
		work, cancel := context.WithCancel(work)
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()
		for {
			turn, ok := l.take(lane)
			if !ok {
				return
			}
			if ctx.Err() == nil { // work ends a moment after ctx.
				ds.runAgentTrigger(work, turn)
			}
			l.done(lane, turn)
		}
	}) {
		lane.workers++
	}
}

// runAgentTrigger is an agent trigger's turn, with the budget and the rules of
// a turn in a pass.
func (ds *dataset) runAgentTrigger(ctx context.Context, turn agentTurn) {
	id := turn.trigger
	release, err := takeSlot(ctx, ds.svc.agentSlots, nil)
	if err != nil {
		return // The server stops, and the trigger's work is still there.
	}
	defer release()
	defer func() {
		if r := recover(); r != nil {
			ds.svc.log.Error("substrate: an agent trigger's turn panicked and was contained",
				"repository", ds.info.ID, "trigger", id, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	start, ran := time.Now(), 0
	// It may have waited, so it runs as its record stands now. A later pass
	// finds it again where it names another agent, whose turns it then has to
	// wait for, and once its package is no longer disabled.
	tr, createdAt, err := ds.triggerByID(ctx, id)
	switch {
	case errors.Is(err, substrate.ErrNotFound):
		return
	case err != nil:
	case !tr.Enabled, !tr.runnable(), turnOf(tr) != turn:
		return
	case tr.Schedule != nil:
		ds.markPassed(id)
		ran, _, err = ds.processScheduleTrigger(ctx, loadedTrigger{trigger: tr, CreatedAt: createdAt}, newPassDeadline(), scheduleDrainPerPass, &passStart{})
	case tr.Record != nil:
		ran, err = ds.passRecordTrigger(ctx, tr, &passStart{})
	}
	if ran > 0 {
		metrics.TriggerDeliveries.WithLabelValues(id).Add(float64(ran))
		ds.svc.log.Info("substrate: agent trigger ran",
			"repository", ds.info.ID, "trigger", id, "ran", ran, "took", time.Since(start).Round(time.Millisecond))
	}
	if err != nil && ctx.Err() == nil {
		ds.svc.log.Error("substrate: agent trigger failed", "repository", ds.info.ID, "trigger", id, "error", err)
	}
}
