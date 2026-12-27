package engine

import (
	"bytes"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// TRIGGER WORK. A commit that appends a change a record trigger may deliver
// asks the host for a dispatcher pass of its repository now (WithTriggerWork),
// where the change waited for the host's next tick before. The ask is a hint
// and never the delivery: the cursor and the pass decide what runs, so an ask
// too many costs a pass that finds nothing, and one too few (a commit in
// doubt, a process that dies here, a walk that holds the trigger) costs the
// wait for the tick, which stays.

// triggerWork is what the last pass loaded of the triggers a commit asks a
// pass for. It is replaced whole and never changed.
type triggerWork struct {
	kinds map[string][]workSource // by exact kind
	globs []workSource
}

// workSource is one trigger's record source, with the actors whose writes it
// never delivers (trigger.selfActors).
type workSource struct {
	source *recordSource
	self   map[string]bool
}

// waitsForTick reports a record trigger no commit asks a pass for. One that
// coalesces and runs an agent has its changes collapse until the tick, since
// each run it makes sooner is another run of a model that is paid for.
func (lt loadedTrigger) waitsForTick() bool {
	return lt.Record.Coalesce && (lt.Agent != nil || lt.Callable != nil && len(lt.Callable.Caps.Agents) > 0)
}

// publishTriggerWork makes the triggers a pass loaded what commits are held
// against. The caller publishes before it reads the changelog's head.
func (ds *dataset) publishTriggerWork(triggers []loadedTrigger) {
	if ds.svc.onTriggerWork == nil {
		return
	}
	reg := ds.registry()
	work := &triggerWork{kinds: map[string][]workSource{}}
	_, records := ds.dispatchable(triggers, false)
	for _, lt := range records {
		if lt.waitsForTick() {
			continue
		}
		s := workSource{source: lt.Record, self: lt.selfActors(reg)}
		for _, pat := range lt.Record.Kinds {
			if pat == "*" || strings.HasSuffix(pat, "/*") {
				work.globs = append(work.globs, s)
			} else {
				work.kinds[pat] = append(work.kinds[pat], s)
			}
		}
	}
	ds.triggerWork.Store(work)
}

// askTriggerPass asks the host for a pass when the committed transaction
// appended something a pass has to do now.
func (ds *dataset) askTriggerPass(t *txn) {
	if ds.svc.onTriggerWork != nil && ds.asksTriggerPass(t) {
		ds.svc.onTriggerWork(ds.scope.Repository)
	}
}

func (ds *dataset) asksTriggerPass(t *txn) bool {
	if t.replaying || t.migrating || len(t.pending) == 0 {
		return false
	}
	// A declaration or a trigger row may change which triggers there are and
	// give one a backlog, so a pass loads them again.
	if t.publishReg != nil || slices.ContainsFunc(t.pending, func(e pendingEntry) bool {
		return e.Op != string(substrate.OpDelivery) && (e.Kind == typeTrigger || vocabulary.IsDeclarationRef(e.Kind))
	}) {
		return true
	}
	// What the engine writes by itself waits for the tick. No change is
	// named as its cause, so the causal depth cap does not end a loop
	// through it: a failing `*` trigger raises an alert, which it matches.
	if t.actor == substrate.ActorSystem && t.causedBy == 0 {
		return false
	}
	work := ds.triggerWork.Load()
	// Before the first pass nothing is known, and that pass finds out.
	return work == nil || slices.ContainsFunc(t.pending, work.matches)
}

// matches reports whether a trigger may deliver the entry. It answers yes
// where matchChanges says no for what only the payload tells apart, and never
// the other way.
func (w *triggerWork) matches(e pendingEntry) bool {
	if e.Kind == typeTriggerRun || e.Op == string(substrate.OpDelivery) {
		return false
	}
	may := func(s workSource) bool { return !s.self[e.Actor] && s.source.mayTakeOp(e) }
	return slices.ContainsFunc(w.kinds[e.Kind], may) ||
		slices.ContainsFunc(w.globs, func(s workSource) bool {
			return may(s) && slices.ContainsFunc(s.source.Kinds, func(pat string) bool {
				return vocabulary.MatchTypeGlob(pat, e.Kind)
			})
		})
}

// createdMark is how Postgres renders the payload key that makes a put a
// create (runner.OpOf). The bytes may also stand in a record's own text, so
// they say a put may be a create, and only their absence says it is none.
var createdMark = []byte(`"created": true`)

// mayTakeOp reports whether the source's ops may name the entry's change.
func (s *recordSource) mayTakeOp(e pendingEntry) bool {
	switch substrate.Op(e.Op) {
	case substrate.OpDelete, substrate.OpGC:
		return slices.Contains(s.Ops, vocabulary.FunctionOpDelete)
	case substrate.OpPut:
		return slices.Contains(s.Ops, vocabulary.FunctionOpUpdate) ||
			slices.Contains(s.Ops, vocabulary.FunctionOpCreate) && bytes.Contains(e.PayloadText, createdMark)
	default:
		return slices.Contains(s.Ops, vocabulary.FunctionOpUpdate)
	}
}
