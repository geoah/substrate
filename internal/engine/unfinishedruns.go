package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Runs that a limit ends. An agent's run that used up its turns, its tool
// calls, its time or its model's output settles `overbudget`, and its delivery
// settles ok: it applied what it applied, and running it again would do that
// twice. A trigger whose agent ends so every time parks nothing, so its alert,
// `trigger.unfinished/<trigger id>`, goes by the threads of its runs.
//
// A thread is read as it stands now. One that a person continued, or that an
// approval resumed, and that then finished is a run that finished.

const alertKeyTriggerUnfinished = "trigger.unfinished/"

func unfinishedAlertKey(triggerID string) string { return alertKeyTriggerUnfinished + triggerID }

// unfinishedStreak is how many runs in a row a limit ends before the owner
// hears of it. One long run among others is no fault of the job. A job that
// runs less than three times a week has fewer (unfinishedStreakOf): the third
// run of a weekly one is two weeks after the first.
const unfinishedStreak = 3

const week = 7 * 24 * time.Hour

// unfinishedStreakOf is the trigger's streak: the times its schedule fires in
// the week after from, at least one and at most unfinishedStreak. A schedule
// with no fire left keeps unfinishedStreak, since no later run could close the
// alert, and so does a trigger with no schedule.
func unfinishedStreakOf(tr *trigger, from time.Time) (int64, error) {
	if tr.Schedule == nil {
		return unfinishedStreak, nil
	}
	// The rule is anchored at from: how often it fires does not depend on
	// where it started, and a walk from its own anchor may be years long.
	s := *tr.Schedule
	s.StartsAt = &from
	rule, err := s.rule(from)
	if err != nil {
		return 0, err
	}
	next, streak := rule.Iterator(), int64(0)
	for streak < unfinishedStreak {
		at, ok := next()
		if ok && !at.After(from) {
			continue
		}
		if !ok && streak == 0 {
			return unfinishedStreak, nil
		}
		if !ok || at.After(from.Add(week)) {
			break
		}
		streak++
	}
	return max(streak, 1), nil
}

// unfinishedRead is the newest runs of one trigger that a limit ended.
type unfinishedRead struct {
	open    bool
	updated time.Time // when the alert was last written, zero without one
	streak  int64     // the runs in a row that raise it, unfinishedStreakOf
	count   int64
	// finished reports that the streak ended at a run that finished, or that
	// tells nothing about the agent of today.
	finished       bool
	oldest, newest time.Time
	thread, cause  string // of the newest
}

func (r unfinishedRead) due(now time.Time) bool {
	return r.count >= r.streak &&
		(!r.open || r.newest.After(r.updated) && now.Sub(r.updated) >= alertRepeatInterval)
}

func (r unfinishedRead) over() bool { return r.open && r.finished && r.count < r.streak }

// readUnfinished reads the streak of a trigger that runs an agent. An alert
// that was resolved, by hand too, starts the count anew.
func readUnfinished(ctx context.Context, q dbx, tr *trigger) (unfinishedRead, error) {
	var r unfinishedRead
	var state sql.NullString
	var updated, deleted sql.NullTime
	streak, err := unfinishedStreakOf(tr, nowUTC())
	if err != nil {
		return r, err
	}
	r.streak = streak
	err = q.QueryRowContext(ctx, `SELECT props->>'state', updated_at, deleted_at FROM records WHERE kind = $1 AND id = $2`,
		kindAlert, alertID(unfinishedAlertKey(tr.ID))).Scan(&state, &updated, &deleted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	r.updated, r.open = updated.Time, state.String == alertStateOpen && !deleted.Valid
	viaRefs, err := runsViaRefs(ctx, q)
	if err != nil {
		return r, err
	}
	args := []any{typeTriggerRun, vocabulary.RecordPath(typeTrigger, tr.ID), runStatusOK, typeThread, runRetention}
	if viaRefs {
		args[1] = tr.ID
		args = append(args, typeTrigger)
	}
	rows, err := q.QueryContext(ctx, `
		SELECT r.at, r.callable, coalesce(r.thread, ''), coalesce(th.props->>'status', ''), coalesce(th.props->>'cause', '')
		FROM (
			SELECT (run.props->>'finishedAt')::timestamptz AS at, run.props->>'callable' AS callable,
			       `+referencePathSQL("run.props", "thread")+` AS thread
			`+triggerRunsSQL(viaRefs, "$1", "$6", "$2", "$2")+` AND run.props->>'status' = $3
			ORDER BY at DESC LIMIT $5
		) r
		LEFT JOIN records th ON th.kind = $4 AND th.id = substr(r.thread, length($4) + 2) AND th.deleted_at IS NULL
		ORDER BY r.at DESC`, args...)
	if err != nil {
		return r, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var at time.Time
		var callable, thread, status, cause string
		if err := rows.Scan(&at, &callable, &thread, &status, &cause); err != nil {
			return r, err
		}
		if thread == "" || callable != tr.CallableID || status == threadOK {
			r.finished = true
			break
		}
		if !r.open && !at.After(r.updated) {
			break
		}
		// One that runs again, was stopped or is gone says neither.
		if status != threadOverBudget {
			continue
		}
		if r.count++; r.count == 1 {
			r.newest, r.thread, r.cause = at, thread, cause
		}
		r.oldest = at
	}
	return r, rows.Err()
}

// settleUnfinishedAlerts raises and resolves these alerts at a pass's end.
// active holds the enabled triggers whose callables resolve.
func (ds *dataset) settleUnfinishedAlerts(ctx context.Context, active map[string]*trigger, enabled map[string]bool) error {
	open, err := ds.alertsOpen(ctx, alertKeyTriggerUnfinished)
	if err != nil {
		return err
	}
	var errs []error
	for id := range open {
		// A gone one is resolveGoneTriggerAlerts's.
		if on, loaded := enabled[id]; loaded && (!on || active[id] != nil && active[id].Agent == nil) {
			errs = append(errs, ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
				tr, err := t.alertTrigger(id)
				if err != nil || tr != nil && tr.Enabled && tr.CallableKind == callableKindAgent {
					return err
				}
				return t.resolveUnfinishedAlert(id)
			}))
		}
	}
	for id, tr := range active {
		if ctx.Err() != nil {
			break
		}
		if tr.Agent == nil {
			continue
		}
		r, err := ds.unfinished(ctx, tr)
		if err == nil && (r.due(nowUTC()) || r.over()) {
			err = ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
				// Again under the changelog lock, which every settle takes.
				r, err := readUnfinished(t.ctx, t.tx, tr)
				switch {
				case err != nil:
					return err
				case r.over():
					return t.resolveUnfinishedAlert(id)
				case r.due(t.now):
					return t.raiseUnfinishedAlert(tr, r)
				}
				return nil
			})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("trigger %s: %w", id, err))
		}
		if errors.Is(err, errSweepStopped) {
			break
		}
	}
	return errors.Join(errs...)
}

// unfinished is readUnfinished outside any transaction.
func (ds *dataset) unfinished(ctx context.Context, tr *trigger) (unfinishedRead, error) {
	return sweepRead(ctx, ds, "unfinished run sweep", func(q dbx) (unfinishedRead, error) { return readUnfinished(ctx, q, tr) })
}

func (t *txn) resolveUnfinishedAlert(triggerID string) error {
	actor, err := t.alertActorOfTrigger(triggerID)
	if err != nil {
		return err
	}
	return t.resolveAlert(actor, unfinishedAlertKey(triggerID), nil)
}

func (t *txn) raiseUnfinishedAlert(tr *trigger, r unfinishedRead) error {
	return t.raiseAlert(alertActorOf(tr), alertRaise{
		key:     unfinishedAlertKey(tr.ID),
		level:   alertLevelError,
		summary: unfinishedSummary(tr, r.count),
		detail:  unfinishedAdvice(r.cause, tr.Agent.Budgets) + " This alert closes when a run finishes.",
		about:   []string{vocabulary.RecordPath(typeTrigger, tr.ID), tr.callablePath(), r.thread},
		count:   r.count,
		since:   r.oldest,
	})
}

func unfinishedSummary(tr *trigger, runs int64) string {
	if runs == 1 {
		return fmt.Sprintf("Trigger %s: the last run of agent %s ended before its work was finished", tr.ID, tr.CallableID)
	}
	return fmt.Sprintf("Trigger %s: the last %d runs of agent %s ended before their work was finished", tr.ID, runs, tr.CallableID)
}

// unfinishedAdvice says which limit ended a run and what the owner can change.
func unfinishedAdvice(cause string, b vocabulary.AgentBudgets) string {
	limit := func(what, name string) string {
		return fmt.Sprintf("The newest run used up %s. Raise `%s` in the agent's budgets, or give each run less to do.", what, name)
	}
	switch cause {
	case substrate.CauseDeadline:
		return limit(fmt.Sprintf("its time, %s", windowText(time.Duration(b.DeadlineSeconds)*time.Second)), "deadlineSeconds")
	case substrate.CauseToolCallLimit:
		return limit(fmt.Sprintf("its %d tool calls", b.MaxToolCalls), "maxToolCalls")
	case substrate.CauseOutputLimit:
		return "The newest run's model reached its output limit before it wrote a reply. Choose another model for the agent, or give each run less to write."
	}
	return limit(fmt.Sprintf("its %d turns", b.MaxTurns), "maxTurns")
}
