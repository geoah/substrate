package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A schedule keeps the permission it was made with: the writes of the agent
// that made it, and the agent it runs. What the owner takes from that agent
// later is read here at each fire. Under `report` a lapse only raises an
// alert; under `enforce` it also holds the action.

const alertKeySchedulePermission = "schedule.permission/"

// scheduleLapse is what a schedule was allowed when it was made and would not
// be now, in words its owner reads.
type scheduleLapse struct {
	problem, remedy string
	// holds says the action may not run at all. One that only lost writes
	// runs with those it has left.
	holds  bool
	writes []string
}

// scheduleLapseOf compares a stored action with its creating agent's
// declaration now. A patch's writes are not here: executeScheduledPatch
// already holds them to the agent's current ones, while it resolves.
func (ds *dataset) scheduleLapseOf(row *erow) *scheduleLapse {
	reg := ds.registry()
	ident := propRefID(row.Props["createdByAgent"])
	creator, err := reg.ResolveAgent(ident)
	if err != nil {
		return &scheduleLapse{
			holds:   true,
			problem: fmt.Sprintf("the agent that made it, %s, is no longer in this repository", ident),
			remedy:  "Bring the agent back and enable the schedule, or cancel it and ask another agent to make it again",
		}
	}
	act, _ := row.Props["action"].(map[string]any)
	fm, _ := act["followup"].(map[string]any)
	if fm == nil {
		return nil
	}
	targetIdent, _ := fm["agent"].(string)
	target, err := reg.ResolveAgent(targetIdent)
	if err != nil || target.Identity() == creator.Identity() {
		// The arm itself refuses a target that is gone, and an agent's own
		// run is held to its current declaration.
		return nil
	}
	stored := anyStrings(row.Props["writes"])
	writes := effectiveEmit(creator.Emit, stored, true)
	if err := authorizeFollowup(reg, creator, writes, target); err != nil {
		return &scheduleLapse{
			holds:   true,
			problem: fmt.Sprintf("%s may no longer run %s: %s", creator.Identity(), target.Identity(), strings.TrimPrefix(err.Error(), substrate.ErrForbidden.Error()+": ")),
			remedy:  fmt.Sprintf("Add %s to the subagents of %s and enable the schedule, or cancel it", target.Identity(), creator.Identity()),
		}
	}
	var lost []string
	for _, k := range effectiveEmit(target.Emit, stored, true) {
		if !writesAllow(writes, k) {
			lost = append(lost, k)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return &scheduleLapse{
		writes:  writes,
		problem: fmt.Sprintf("%s may no longer write %s, which this schedule still lets %s write", creator.Identity(), strings.Join(lost, ", "), target.Identity()),
		remedy:  fmt.Sprintf("Give %s that write again, or cancel the schedule and have it made again", creator.Identity()),
	}
}

func writesAllow(writes []string, kind string) bool {
	for _, w := range writes {
		if vocabulary.GrantSubsumes(w, kind) {
			return true
		}
	}
	return false
}

// settleScheduleAlert raises, or resolves, the action's permission alert in
// the transaction that settles its fire. A chat notice cannot be the only
// word: `notifyPolicy: silent` sends none, an action made outside a chat has
// no thread, and the thread of an agent that is gone never resumes. An action
// with nothing left to run raises none.
func (t *txn) settleScheduleAlert(row *erow, nextState string, out schedOutcome) error {
	ident := propRefID(row.Props["createdByAgent"])
	actor := substrate.Actor(agentActorOf(t.ds, ident))
	about := []string{vocabulary.RecordPath(vocabulary.KindCoreScheduledAction, row.ID)}
	if _, err := t.declarations().ResolveAgent(ident); err == nil {
		// The console opens an alert at the agent it names, so one that is
		// gone is left out.
		about = append(about, vocabulary.RecordPath(kindAgent, ident))
	}
	label := propString(row, "label")
	if label == "" {
		label = row.ID
	}
	raise := alertRaise{key: alertKeySchedulePermission + row.ID, level: alertLevelError, about: about, count: 1}
	switch {
	case out.outcome == schedOutcomeAuthRevoked:
		raise.summary = fmt.Sprintf("Schedule %q stopped: the access of the sign-in or app it runs for was not confirmed", label)
		raise.detail = out.errMsg + ". If that access ended, sign in or approve the app again and ask for the schedule again"
	case out.lapse == nil:
		if !out.checked {
			return nil
		}
		return t.resolveAlert(actor, raise.key, nil)
	case nextState == schedStateDone || nextState == schedStateSkipped || nextState == schedStateCanceled:
		return nil
	case out.held:
		raise.summary = fmt.Sprintf("Schedule %q is paused: %s", label, out.lapse.problem)
		raise.detail = out.lapse.problem + ". " + out.lapse.remedy
	default:
		raise.level = alertLevelWarning
		raise.summary = fmt.Sprintf("Schedule %q outlived a permission: %s", label, out.lapse.problem)
		raise.detail = out.lapse.problem + ". " + out.lapse.remedy
		switch {
		case !t.ds.svc.enforceSchedulePermissions:
			raise.detail += ". It still runs. A server set to enforce schedule permissions would stop it"
		default:
			raise.detail += ". It runs without that write"
		}
	}
	t.ds.svc.log.Warn("substrate: a schedule outlived its permission", "action", row.ID, "agent", ident, "held", out.held, "outcome", out.outcome)
	return t.raiseAlert(actor, raise)
}

// resolveEndedScheduleAlerts resolves the alerts of actions that were
// canceled, deleted or ran out: nothing of theirs waits for the owner. It
// reports whether it could.
func (ds *dataset) resolveEndedScheduleAlerts(ctx context.Context) bool {
	keys, err := ds.openScheduleAlerts(ctx)
	if err != nil {
		ds.svc.log.Warn("substrate: read the open schedule alerts", "error", err)
		return false
	}
	ok := true
	for _, key := range keys {
		id := strings.TrimPrefix(key, alertKeySchedulePermission)
		row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindCoreScheduledAction, ID: id})
		if err == nil && row != nil && row.DeletedAt == nil {
			if s := row.States["state"]; s != schedStateCanceled && s != schedStateDone && s != schedStateSkipped {
				continue
			}
		}
		if err == nil {
			err = ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
				return t.resolveAlert(substrate.ActorSystem, key, nil)
			})
		}
		if err != nil {
			ds.svc.log.Warn("substrate: resolve a schedule's alert", "action", id, "error", err)
			ok = false
		}
	}
	return ok
}

func (ds *dataset) openScheduleAlerts(ctx context.Context) ([]string, error) {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT props->>'key' FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND props->>'state' = $2 AND starts_with(props->>'key', $3)`,
		kindAlert, alertStateOpen, alertKeySchedulePermission)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}
