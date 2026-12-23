package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	rrule "github.com/teambition/rrule-go"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	schedulePassBudget   = 2 * time.Minute
	schedulePassMaxItems = 50
	eventScheduledAction = "scheduledActionCompleted"

	schedOutcomeAuthRevoked = "authRevoked"
)

// ProcessScheduledActions claims due core/scheduledaction rows, checks
// stopWhen/heldTo/preconditions, dispatches zero-LLM patches or budgeted
// follow-up turns, emits notifications per notifyPolicy, and advances
// recurrences.
func (ds *dataset) ProcessScheduledActions(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, schedulePassBudget)
	defer cancel()

	if err := ds.recoverStaleScheduledActions(ctx); err != nil {
		ds.svc.log.Warn("substrate: recover stale scheduled actions", "error", err)
	}

	rows, err := ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil {
		return 0, err
	}
	ds.resolveEndedScheduleAlerts(ctx)
	now := nowUTC()
	var due []*erow
	for _, row := range rows {
		if row.States["state"] != schedStateScheduled {
			continue
		}
		if enabled, ok := row.Props["enabled"].(bool); ok && !enabled {
			continue
		}
		runAt, err := parseScheduleTime(row.Props["runAt"])
		if err != nil || runAt.After(now) {
			continue
		}
		due = append(due, row)
	}
	sort.Slice(due, func(i, j int) bool {
		ti, _ := parseScheduleTime(due[i].Props["runAt"])
		tj, _ := parseScheduleTime(due[j].Props["runAt"])
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return due[i].ID < due[j].ID
	})
	if len(due) > schedulePassMaxItems {
		due = due[:schedulePassMaxItems]
	}

	processed := 0
	for _, row := range due {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		claimed, err := ds.claimScheduledAction(ctx, row, now)
		if err != nil {
			ds.svc.log.Warn("substrate: claim scheduled action", "action", row.ID, "error", err)
			continue
		}
		if claimed == nil {
			continue
		}
		processed++
		ds.runClaimedScheduledAction(ctx, claimed)
	}
	return processed, nil
}

func (ds *dataset) recoverStaleScheduledActions(ctx context.Context) error {
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.States["state"] != schedStateRunning {
			continue
		}
		if _, active := ds.runningScheduled.Load(row.ID); active {
			continue
		}
		ref := eref{Kind: vocabulary.KindCoreScheduledAction, ID: row.ID}
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
			if err := t.lockRecord(ref); err != nil {
				return err
			}
			cur, err := t.loadRow(ref, true)
			if err != nil || cur == nil || cur.DeletedAt != nil || cur.States["state"] != schedStateRunning {
				return err
			}
			if _, active := ds.runningScheduled.Load(row.ID); active {
				return nil
			}
			ver := cur.Version
			_, err = t.patch(ref, substrate.PatchInput{
				IfVersion: &ver,
				Properties: map[string]any{
					"state":       schedStateFailed,
					"enabled":     false,
					"lastOutcome": "interrupted",
					"lastError":   "interrupted by server restart while running",
				},
			})
			return err
		}); err != nil {
			ds.svc.log.Warn("substrate: mark interrupted scheduled action failed", "action", row.ID, "error", err)
		}
	}
	return nil
}

func (ds *dataset) claimScheduledAction(ctx context.Context, row *erow, now time.Time) (*erow, error) {
	ref := eref{Kind: vocabulary.KindCoreScheduledAction, ID: row.ID}
	if _, loaded := ds.runningScheduled.LoadOrStore(row.ID, struct{}{}); loaded {
		return nil, nil
	}
	var claimed *erow
	err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		cur, err := t.loadRow(ref, true)
		if err != nil || cur == nil || cur.DeletedAt != nil {
			return err
		}
		if cur.States["state"] != schedStateScheduled {
			return nil
		}
		if enabled, ok := cur.Props["enabled"].(bool); ok && !enabled {
			return nil
		}
		runAt, err := parseScheduleTime(cur.Props["runAt"])
		if err != nil || runAt.After(now) {
			return nil
		}
		ver := cur.Version
		_, err = t.patch(ref, substrate.PatchInput{
			IfVersion: &ver,
			Properties: map[string]any{
				"state": schedStateRunning,
			},
		})
		if err != nil {
			return err
		}
		reloaded, err := t.loadRow(ref, false)
		if err != nil {
			return err
		}
		claimed = reloaded
		return nil
	})
	if err != nil || claimed == nil {
		ds.runningScheduled.Delete(row.ID)
		return nil, err
	}
	return claimed, nil
}

type schedOutcome struct {
	nextState string
	outcome   string
	errMsg    string
	terminal  bool
	countRun  bool
	failed    bool
	// held pauses the action instead of ending it: it stays scheduled and
	// disabled, and enabling it runs it.
	held bool
	// checked says the action's permission was read, lapse what it has lost
	// since it was scheduled, nil for nothing.
	checked     bool
	lapse       *scheduleLapse
	lastThread  string
	lastChanges []any
	rawChanges  []changeEntry
}

func (ds *dataset) runClaimedScheduledAction(ctx context.Context, row *erow) {
	defer ds.runningScheduled.Delete(row.ID)

	now := nowUTC()
	out := ds.executeScheduledAction(ctx, row, now)
	ds.settleScheduledAction(ctx, row, now, out)
}

func (ds *dataset) executeScheduledAction(ctx context.Context, row *erow, now time.Time) schedOutcome {
	// 1. Check stopWhen.subjectClosed before doing any work.
	if closed, reason, err := ds.checkScheduledStopWhen(ctx, row); err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "stopWhenError", errMsg: err.Error(), terminal: true, failed: true, countRun: true}
	} else if closed {
		return schedOutcome{nextState: schedStateSkipped, outcome: reason, terminal: true, countRun: false}
	}

	// 2. If recurring with missed: skip and superseded by another occurrence before now, skip this firing.
	if recMap, ok := row.Props["recurrence"].(map[string]any); ok {
		prevRunAt, _ := parseScheduleTime(row.Props["runAt"])
		if parsed, err := parseScheduledRecurrence(recMap, prevRunAt); err == nil && parsed.Missed == "skip" {
			if nextRule, hasNext := nextOccurrenceAfter(parsed, prevRunAt, prevRunAt); hasNext && !nextRule.After(now) {
				return schedOutcome{nextState: schedStateScheduled, outcome: "missedSkipped", terminal: false, countRun: false}
			}
		}
	}

	// 3. Re-check heldTo holders and token/actor validity.
	heldCtx, err := ds.heldBy(ctx, vocabulary.KindCoreScheduledAction, row.ID)
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: schedOutcomeAuthRevoked, errMsg: err.Error(), terminal: true, failed: true, countRun: true}
	}
	if err := ds.verifyScheduledHolders(ctx, row.Props[propHeldTo]); err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: schedOutcomeAuthRevoked, errMsg: err.Error(), terminal: true, failed: true, countRun: true}
	}

	// 4. Read what the agent that scheduled it may still do.
	lapse := ds.scheduleLapseOf(row)
	writes := anyStrings(row.Props["writes"])
	if lapse != nil && ds.svc.enforceSchedulePermissions {
		if lapse.holds {
			return schedOutcome{outcome: "permissionHeld", errMsg: lapse.problem + ". " + lapse.remedy, failed: true, held: true, checked: true, lapse: lapse}
		}
		writes = lapse.writes
	}

	// 5. Execute arm.
	out := ds.executeScheduledArm(heldCtx, row, writes)
	out.checked, out.lapse = true, lapse
	return out
}

func (ds *dataset) executeScheduledArm(heldCtx context.Context, row *erow, writes []string) schedOutcome {
	act, _ := row.Props["action"].(map[string]any)
	switch {
	case act["patch"] != nil:
		pm, _ := act["patch"].(map[string]any)
		return ds.executeScheduledPatch(heldCtx, row, pm)
	case act["followup"] != nil:
		fm, _ := act["followup"].(map[string]any)
		return ds.executeScheduledFollowup(heldCtx, row, fm, writes)
	default:
		return schedOutcome{nextState: schedStateFailed, outcome: "invalidAction", errMsg: "scheduled action has neither patch nor followup", terminal: true, failed: true, countRun: true}
	}
}

func (ds *dataset) checkScheduledStopWhen(ctx context.Context, row *erow) (bool, string, error) {
	sw, _ := row.Props["stopWhen"].(map[string]any)
	sc, _ := sw["subjectClosed"].(bool)
	if !sc {
		return false, "", nil
	}
	subjPath := storedReferencePath(row.Props["subject"])
	if subjPath == "" {
		return false, "", nil
	}
	kind, id, ok := vocabulary.SplitRecordPath(subjPath)
	if !ok {
		return false, "", nil
	}
	canonical, err := ds.canonicalOf(ctx, ds.db, eref{Kind: kind, ID: id})
	if err != nil {
		return false, "", err
	}
	subj, err := ds.loadRowDB(ctx, canonical)
	if err != nil {
		return false, "", err
	}
	if subj == nil || subj.DeletedAt != nil {
		return true, "subjectDeleted", nil
	}
	if isSubjectClosedRow(subj) {
		return true, "subjectClosed", nil
	}
	return false, "", nil
}

func isSubjectClosedRow(row *erow) bool {
	if row == nil {
		return false
	}
	for _, k := range []string{"status", "state"} {
		s := strings.ToLower(row.States[k])
		switch s {
		case "done", "dropped", "completed", "closed", "canceled", "abandoned", "archived", "rejected", "resolved":
			return true
		}
		// Third-party calendar providers (for example Google) record British spelling.
		if s == "cancel"+"led" {
			return true
		}
	}
	return false
}

func (ds *dataset) verifyScheduledHolders(ctx context.Context, v any) error {
	held, ok := storedHoldersOf(v)
	if !ok {
		return errAskAgain
	}
	for _, tokID := range held.tokens {
		row, err := ds.loadRowDB(ctx, eref{Kind: kindToken, ID: tokID})
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return fmt.Errorf("%w: token %s has been revoked or deleted", substrate.ErrForbidden, tokID)
		}
		// The default keeps a schedule's existing authorization until
		// revocation. A server age policy also bounds the work it started.
		if ds.svc.tokenMaxAge > 0 {
			if _, err := ds.svc.liveTokenExpiry(row); err != nil {
				return fmt.Errorf("%w: token %s has expired", substrate.ErrForbidden, tokID)
			}
		}
	}
	for _, aid := range append([]string{held.onBehalfOf}, held.continuedBy...) {
		if aid == "" || aid == actorID(substrate.ActorPerson) {
			continue
		}
		if _, isBuiltin := vocabulary.ActorKeyOf(aid); isBuiltin {
			continue
		}
		var disabled bool
		var deletedAt sql.NullTime
		var rawProps []byte
		err := ds.db.QueryRowContext(ctx,
			`SELECT deleted_at, props FROM records WHERE kind = $1 AND id = $2`,
			kindActor, aid).Scan(&deletedAt, &rawProps)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if deletedAt.Valid {
			return fmt.Errorf("%w: actor %s is deleted", substrate.ErrForbidden, aid)
		}
		var props map[string]any
		if json.Unmarshal(rawProps, &props) == nil {
			disabled, _ = props["disabled"].(bool)
		}
		if disabled {
			return fmt.Errorf("%w: actor %s is disabled", substrate.ErrForbidden, aid)
		}
	}
	return nil
}

func (ds *dataset) executeScheduledPatch(ctx context.Context, row *erow, pm map[string]any) schedOutcome {
	targetPath, _ := pm["target"].(string)
	kind, id, ok := vocabulary.SplitRecordPath(targetPath)
	if !ok {
		return schedOutcome{nextState: schedStateFailed, outcome: "invalidTarget", errMsg: "invalid patch target path", terminal: true, failed: true, countRun: true}
	}
	ty, err := ds.resolveType(kind)
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "unknownKind", errMsg: err.Error(), terminal: true, failed: true, countRun: true}
	}
	if ds.isControlOrAuthKind(ty) {
		return schedOutcome{nextState: schedStateFailed, outcome: "forbiddenKind", errMsg: ty.Identity + " cannot be written by scheduled patch", terminal: true, failed: true, countRun: true}
	}

	canonical, err := ds.canonicalOf(ctx, ds.db, eref{Kind: ty.Identity, ID: id})
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "loadFailed", errMsg: err.Error(), terminal: false, failed: true, countRun: true}
	}
	targetRow, err := ds.loadRowDB(ctx, canonical)
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "loadFailed", errMsg: err.Error(), terminal: false, failed: true, countRun: true}
	}
	if targetRow == nil || targetRow.DeletedAt != nil {
		return schedOutcome{nextState: schedStateSkipped, outcome: "targetGone", errMsg: "target record no longer exists", terminal: true, countRun: true}
	}

	if pre := pm["preconditions"]; pre != nil {
		okPre, reason, err := evalPreconditions(targetRow, pre)
		if err != nil {
			return schedOutcome{nextState: schedStateFailed, outcome: "preconditionError", errMsg: err.Error(), terminal: true, failed: true, countRun: true}
		}
		if !okPre {
			return schedOutcome{nextState: schedStateSkipped, outcome: "preconditionUnmet", errMsg: reason, countRun: true}
		}
	}

	storedWrites := anyStrings(row.Props["writes"])
	agentIdent := propRefID(row.Props["createdByAgent"])
	effectiveWrites := storedWrites
	if ag, err := ds.registry().ResolveAgent(agentIdent); err == nil {
		effectiveWrites = intersectWrites(storedWrites, ag.Emit)
	}
	if !writesAllowKind(effectiveWrites, ty.Identity) {
		return schedOutcome{nextState: schedStateFailed, outcome: "permissionDenied", errMsg: ty.Identity + " is not in effective writes", terminal: true, failed: true, countRun: true}
	}

	patchOp, _ := pm["op"].(string)
	if patchOp == "" {
		patchOp = opPatch
	}
	agentActor := substrate.Actor(agentActorOf(ds, agentIdent))

	var props map[string]any
	if patchOp == opPatch {
		diffMap, _ := pm["diff"].(map[string]any)
		norm, err := normalizeDiff(ds.coercer(), ty, diffMap, opPatch)
		if err != nil {
			return schedOutcome{nextState: schedStateFailed, outcome: "invalidDiff", errMsg: err.Error(), terminal: true, failed: true, countRun: true}
		}
		rawProps, _ := norm["properties"].(map[string]any)
		props = rawProps
	}

	verdict, rule, err := ds.policyVerdict(ctx, ty.Identity, patchOp, agentIdent)
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "policyError", errMsg: err.Error(), terminal: false, failed: true, countRun: true}
	}
	switch verdict {
	case policyRefuse:
		return schedOutcome{
			nextState: schedStateFailed,
			outcome:   "policyRefused",
			errMsg:    fmt.Sprintf("policy %s refuses %s %s for agent %s", rule.id, patchOp, ty.Identity, agentIdent),
			terminal:  true,
			failed:    true,
			countRun:  true,
		}
	case policyGate:
		var changes []changeEntry
		runs := intFrom(row.Props["runs"]) + 1
		gw := &gatedWrite{
			op:            patchOp,
			kind:          ty,
			id:            canonical.ID,
			props:         props,
			key:           fmt.Sprintf("sched/%s/%d/gate", row.ID, runs),
			policyID:      rule.id,
			policyVersion: rule.version,
			thread:        propRefID(row.Props["originThread"]),
		}
		reqID, gerr := ds.convertToRequest(ctx, agentActor, 0, &changes, gw)
		if gerr != nil {
			return schedOutcome{nextState: schedStateFailed, outcome: "gateFailed", errMsg: gerr.Error(), failed: true, countRun: true}
		}
		ds.maybeJudge(reqID, rule)
		return schedOutcome{
			nextState:   schedStateDone,
			outcome:     "gated:" + reqID,
			countRun:    true,
			lastChanges: changeSummaryList(changes),
			rawChanges:  changes,
		}
	}

	var changes []changeEntry
	ceiling := &effectCeiling{emit: effectiveWrites, changes: &changes}
	if patchOp == opDelete {
		_, err = ds.deleteBounded(ctx, agentActor, ty.Identity, canonical.ID, substrate.DeleteInput{}, ceiling)
	} else {
		_, err = ds.patchBounded(ctx, agentActor, ty.Identity, canonical.ID, substrate.PatchInput{Properties: props}, ceiling)
	}
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "patchFailed", errMsg: err.Error(), failed: true, countRun: true}
	}

	return schedOutcome{
		nextState:   schedStateDone,
		outcome:     "done",
		countRun:    true,
		lastChanges: changeSummaryList(changes),
		rawChanges:  changes,
	}
}

func (ds *dataset) executeScheduledFollowup(ctx context.Context, row *erow, fm map[string]any, writes []string) schedOutcome {
	agentIdent, _ := fm["agent"].(string)
	prompt, _ := fm["prompt"].(string)
	if agentIdent == "" || prompt == "" {
		return schedOutcome{nextState: schedStateFailed, outcome: "invalidFollowup", errMsg: "followup missing agent or prompt", terminal: true, failed: true, countRun: true}
	}
	ag, err := ds.registry().ResolveAgent(agentIdent)
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "agentMissing", errMsg: err.Error(), terminal: true, failed: true, countRun: true}
	}

	// Re-check preconditions on subject if specified.
	if pre := fm["preconditions"]; pre != nil {
		subjPath := storedReferencePath(row.Props["subject"])
		if subjPath == "" {
			return schedOutcome{nextState: schedStateFailed, outcome: "preconditionError", errMsg: "followup.preconditions set without subject", terminal: true, failed: true, countRun: true}
		}
		kind, id, _ := vocabulary.SplitRecordPath(subjPath)
		canonical, cerr := ds.canonicalOf(ctx, ds.db, eref{Kind: kind, ID: id})
		if cerr != nil {
			return schedOutcome{nextState: schedStateFailed, outcome: "loadFailed", errMsg: cerr.Error(), failed: true, countRun: true}
		}
		subjRow, lerr := ds.loadRowDB(ctx, canonical)
		if lerr != nil || subjRow == nil || subjRow.DeletedAt != nil {
			return schedOutcome{nextState: schedStateSkipped, outcome: "subjectGone", countRun: true}
		}
		okPre, reason, err := evalPreconditions(subjRow, pre)
		if err != nil {
			return schedOutcome{nextState: schedStateFailed, outcome: "preconditionError", errMsg: err.Error(), terminal: true, failed: true, countRun: true}
		}
		if !okPre {
			return schedOutcome{nextState: schedStateSkipped, outcome: "preconditionUnmet", errMsg: reason, countRun: true}
		}
	}

	runs := intFrom(row.Props["runs"]) + 1
	inputText := prompt
	if ctxObj, ok := fm["context"].(map[string]any); ok && len(ctxObj) > 0 {
		if b, err := json.Marshal(ctxObj); err == nil {
			inputText += "\n\nScheduled context:\n" + string(b)
		}
	}
	if subj := storedReferencePath(row.Props["subject"]); subj != "" {
		inputText += "\n\nSubject record: " + subj
	}

	var openedThread string
	res, err := ds.runAgent(ctx, ag, agentInvocation{
		mode:        "schedule",
		user:        inputText,
		emitCeiling: writes,
		ceilinged:   true,
		delivery:    fmt.Sprintf("sched/%s/%d", row.ID, runs),
		onThread: func(t *txn, id string) error {
			t.afterCommit = append(t.afterCommit, func() { openedThread = id })
			return nil
		},
	})
	threadID := openedThread
	if res != nil && res.Thread != "" {
		threadID = res.Thread
	}
	if err != nil {
		return schedOutcome{
			nextState:  schedStateFailed,
			outcome:    "followupFailed",
			errMsg:     err.Error(),
			failed:     true,
			countRun:   true,
			lastThread: threadID,
		}
	}
	if res != nil && res.Status != threadOK {
		return schedOutcome{
			nextState:  schedStateFailed,
			outcome:    "followup_" + res.Status,
			errMsg:     res.Reason,
			failed:     true,
			countRun:   true,
			lastThread: threadID,
		}
	}
	return schedOutcome{
		nextState:  schedStateDone,
		outcome:    "done",
		countRun:   true,
		lastThread: threadID,
	}
}

func (ds *dataset) settleScheduledAction(ctx context.Context, row *erow, now time.Time, out schedOutcome) {
	ref := eref{Kind: vocabulary.KindCoreScheduledAction, ID: row.ID}
	runs := intFrom(row.Props["runs"])
	if out.countRun {
		runs++
	}

	nextState := out.nextState
	enabled := false
	nextRunAt := propString(row, "runAt")

	if out.held {
		nextState = schedStateScheduled
	} else if !out.terminal {
		if recMap, ok := row.Props["recurrence"].(map[string]any); ok {
			prevRunAt, _ := parseScheduleTime(row.Props["runAt"])
			if parsed, err := parseScheduledRecurrence(recMap, prevRunAt); err == nil {
				if parsed.MaxRuns > 0 && runs >= parsed.MaxRuns {
					nextState = schedStateDone
					enabled = false
				} else if nextAt, hasNext := nextOccurrenceAfter(parsed, prevRunAt, now); hasNext && (parsed.Until == nil || !nextAt.After(*parsed.Until)) {
					nextState = schedStateScheduled
					enabled = true
					nextRunAt = nextAt.UTC().Format(time.RFC3339Nano)
				} else {
					nextState = schedStateDone
					enabled = false
				}
			}
		}
	}

	patchProps := map[string]any{
		"state":       nextState,
		"enabled":     enabled,
		"runAt":       nextRunAt,
		"runs":        runs,
		"lastRunAt":   now.UTC().Format(time.RFC3339Nano),
		"lastOutcome": out.outcome,
	}
	if out.errMsg != "" {
		patchProps["lastError"] = out.errMsg
	} else {
		patchProps["lastError"] = nil
	}
	if out.lastThread != "" {
		patchProps["lastThread"] = vocabulary.RecordPath(typeThread, out.lastThread)
	}
	if out.lastChanges != nil {
		patchProps["lastChanges"] = out.lastChanges
	}

	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		cur, err := t.loadRow(ref, true)
		if err != nil || cur == nil || cur.DeletedAt != nil {
			return err
		}
		if cur.States["state"] == schedStateCanceled {
			// Stopped while this run was under way: the run is still on its
			// record, and is the last.
			nextState = schedStateCanceled
			delete(patchProps, "state")
			delete(patchProps, "enabled")
			delete(patchProps, "runAt")
		}
		if _, err = t.patch(ref, substrate.PatchInput{Properties: patchProps}); err != nil {
			return err
		}
		return t.settleScheduleAlert(row, nextState, out)
	}); err != nil {
		ds.svc.log.Warn("substrate: settle scheduled action", "action", row.ID, "error", err)
	}

	notifyPolicy := propString(row, "notifyPolicy")
	shouldNotify := notifyPolicy == "always" || (notifyPolicy != "silent" && out.failed)
	originThread := propRefID(row.Props["originThread"])
	if !shouldNotify || originThread == "" {
		return
	}

	thRow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: originThread})
	if err != nil || thRow == nil || thRow.DeletedAt != nil {
		return
	}
	env := map[string]any{
		"event":           eventScheduledAction,
		"scheduledAction": vocabulary.RecordPath(vocabulary.KindCoreScheduledAction, row.ID),
		"label":           propString(row, "label"),
		"state":           nextState,
		"outcome":         out.outcome,
		"ok":              !out.failed,
		"runs":            runs,
	}
	if out.errMsg != "" {
		env["error"] = out.errMsg
	}
	if out.lastThread != "" {
		env["thread"] = vocabulary.RecordPath(typeThread, out.lastThread)
	}

	actor := substrate.Actor(agentActorOf(ds, propRefID(row.Props["createdByAgent"])))
	var sysRowID string
	if err := ds.runRecordTx(ctx, actor, exemptConversation, func(t *txn) error {
		var err error
		sysRowID, err = t.putThreadSystemRowID(originThread, env, out.rawChanges, heldOf(row.Props[propHeldTo]))
		return err
	}); err != nil {
		ds.svc.log.Warn("substrate: notify originThread for scheduled action", "action", row.ID, "thread", originThread, "error", err)
		return
	}
	if v, ok := ds.runningThreads.Load(originThread); ok {
		if l, _ := v.(*agentLoop); l != nil {
			l.postJob(jobDelivery{row: sysRowID, content: toolJSON(env)})
		}
	}
}

func nextOccurrenceAfter(rec parsedRecurrence, anchor, after time.Time) (time.Time, bool) {
	loc := rec.loc
	if loc == nil {
		loc = time.UTC
	}
	opt, err := rrule.StrToROption(rec.RRule)
	if err != nil {
		return time.Time{}, false
	}
	opt.Dtstart = anchor.In(loc)
	// The runs are counted on the action. A COUNT read here starts over at
	// every run, and one that is late would find no run left.
	opt.Count = 0
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return time.Time{}, false
	}
	next := r.After(after.In(loc), false)
	if next.IsZero() {
		return time.Time{}, false
	}
	return next.UTC(), true
}

func evalPreconditions(row *erow, pre any) (bool, string, error) {
	switch p := pre.(type) {
	case map[string]any:
		if wantExist, has := p["targetMustExist"].(bool); has && wantExist && (row == nil || row.DeletedAt != nil) {
			return false, "target does not exist", nil
		}
		if statesMap, ok := p["states"].(map[string]any); ok {
			for k, want := range statesMap {
				if fmt.Sprint(row.States[k]) != fmt.Sprint(want) {
					return false, fmt.Sprintf("state %s is %q, expected %v", k, row.States[k], want), nil
				}
			}
		}
		if propsMap, ok := p["properties"].(map[string]any); ok {
			for k, want := range propsMap {
				if !jsonEqual(row.Props[k], want) {
					return false, fmt.Sprintf("property %s is %v, expected %v", k, row.Props[k], want), nil
				}
			}
		}
		if propName, ok := p["property"].(string); ok && propName != "" {
			got := row.Props[propName]
			if eq, hasEq := p["equals"]; hasEq && !jsonEqual(got, eq) {
				return false, fmt.Sprintf("property %s does not equal %v", propName, eq), nil
			}
			if neq, hasNeq := p["notEquals"]; hasNeq && jsonEqual(got, neq) {
				return false, fmt.Sprintf("property %s equals disallowed %v", propName, neq), nil
			}
		}
		if stateName, ok := p["state"].(string); ok && stateName != "" {
			got := row.States[stateName]
			if eq, hasEq := p["equals"]; hasEq && fmt.Sprint(got) != fmt.Sprint(eq) {
				return false, fmt.Sprintf("state %s is %q, expected %v", stateName, got, eq), nil
			}
			if neq, hasNeq := p["notEquals"]; hasNeq && fmt.Sprint(got) == fmt.Sprint(neq) {
				return false, fmt.Sprintf("state %s equals disallowed %v", stateName, neq), nil
			}
		}
		return true, "", nil
	case []any:
		for _, item := range p {
			ok, reason, err := evalPreconditions(row, item)
			if err != nil || !ok {
				return ok, reason, err
			}
		}
		return true, "", nil
	default:
		return false, "", fmt.Errorf("invalid preconditions type %T", pre)
	}
}

func intersectWrites(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out []string
	for _, x := range a {
		if writesAllowKind(b, x) {
			out = append(out, x)
		} else if vocabulary.IsTypeGlob(x) {
			for _, y := range b {
				if vocabulary.MatchTypeGlob(x, y) && !slices.Contains(out, y) {
					out = append(out, y)
				}
			}
		}
	}
	return out
}

func writesAllowKind(writes []string, kind string) bool {
	for _, pat := range writes {
		if pat == "*" || pat == kind || (!vocabulary.IsTypeGlob(kind) && vocabulary.MatchTypeGlob(pat, kind)) {
			return true
		}
	}
	return false
}

func changeSummaryList(changes []changeEntry) []any {
	if len(changes) == 0 {
		return nil
	}
	out := make([]any, 0, len(changes))
	for _, ch := range changes {
		out = append(out, map[string]any{
			"op":   ch.op,
			"kind": ch.kind,
			"id":   ch.id,
		})
	}
	return out
}
