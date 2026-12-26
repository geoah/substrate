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
	// scheduleMaxFollowups is how many follow-ups of a repository are under
	// way at once. The others wait for a later pass.
	scheduleMaxFollowups = 4
	eventScheduledAction = "scheduledActionCompleted"
	// eventScheduledFollowup is the row a follow-up that asked for its chat
	// leaves there: the schedule saying something, with its label.
	eventScheduledFollowup = "scheduledFollowup"

	schedOutcomeAuthRevoked = "authRevoked"
	// schedOutcomeRerun stands on an action whose run was cut short and is
	// made again, schedOutcomeInterrupted on one whose second was too.
	schedOutcomeRerun       = "rerun"
	schedOutcomeInterrupted = "interrupted"
)

// ProcessScheduledActions is one pass over the due core/scheduledaction rows,
// the oldest first: it writes the patches and starts the follow-ups, and
// answers how many of both. The follow-ups run behind the pass, because a
// repository's triggers wait for it and an agent may work for longer than one
// may take.
func (ds *dataset) ProcessScheduledActions(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, schedulePassBudget)
	defer cancel()

	look := ds.lookForWork(idleActions, nowUTC)
	left := false
	if err := ds.recoverStaleScheduledActions(ctx); err != nil {
		left = true
		ds.svc.log.Warn("substrate: recover stale scheduled actions", "error", err)
	}

	rows, err := ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil {
		return 0, err
	}
	if !ds.resolveEndedScheduleAlerts(ctx) {
		left = true
	}
	now := nowUTC()
	var due []*erow
	for _, row := range rows {
		if row.States["state"] == schedStateRunning {
			// Nobody may be at it once its run is lost.
			left = true
		}
		if row.States["state"] != schedStateScheduled {
			continue
		}
		if enabled, ok := row.Props["enabled"].(bool); ok && !enabled {
			continue
		}
		runAt, err := parseScheduleTime(row.Props["runAt"])
		if err != nil {
			continue
		}
		if runAt.After(now) {
			look.until(runAt)
			continue
		}
		due = append(due, row)
	}
	if !left && len(due) == 0 {
		look.nothingLeft()
	}
	sort.Slice(due, func(i, j int) bool {
		ti, _ := parseScheduleTime(due[i].Props["runAt"])
		tj, _ := parseScheduleTime(due[j].Props["runAt"])
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return due[i].ID < due[j].ID
	})

	followups := 0
	ds.runningScheduled.Range(func(any, any) bool {
		followups++
		return true
	})
	processed := 0
	for _, row := range due {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		if processed == schedulePassMaxItems {
			break
		}
		act, _ := row.Props["action"].(map[string]any)
		followup := act["patch"] == nil && act["followup"] != nil
		if followup && followups >= scheduleMaxFollowups {
			continue
		}
		if _, underWay := ds.runningScheduled.LoadOrStore(row.ID, struct{}{}); underWay {
			continue
		}
		if !followup {
			if ds.runScheduledAction(ctx, row.ID) {
				processed++
			}
			continue
		}
		if !ds.spawn("scheduled follow-up", func(bg context.Context) { ds.runScheduledFollowup(bg, row.ID) }) {
			// The server stops. The action is still due at its next start.
			ds.runningScheduled.Delete(row.ID)
			break
		}
		followups++
		processed++
	}
	return processed, nil
}

// runScheduledFollowup runs a due follow-up behind the pass. It holds one of
// the process's AgentSlots. While it waits for one the action is only due: a
// pause or a stop still keeps it from running, and a restart finds it as it
// was.
func (ds *dataset) runScheduledFollowup(ctx context.Context, id string) {
	release, err := takeSlot(ctx, ds.svc.agentSlots, nil)
	if err != nil {
		ds.runningScheduled.Delete(id)
		return
	}
	defer release()
	ds.runScheduledAction(ctx, id)
}

// recoverStaleScheduledActions takes up the actions that stand as running with
// nobody at them, because the server stopped or their run was lost in it.
// Such a run is made again once, as an agent's delivery is (decision 0151).
// One that is cut short again has failed, and a repeating action goes on with
// its next time.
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
		if propString(row, "lastOutcome") == schedOutcomeRerun {
			ds.settleScheduledAction(ctx, row, nowUTC(), schedOutcome{
				nextState: schedStateFailed, outcome: schedOutcomeInterrupted, failed: true, countRun: true,
				errMsg: "cut short twice, most likely by restarts of the server",
			})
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
			ver := cur.Version
			_, err = t.patch(ref, substrate.PatchInput{
				IfVersion: &ver,
				Properties: map[string]any{
					"state":       schedStateScheduled,
					"lastOutcome": schedOutcomeRerun,
					"lastError":   nil,
				},
			})
			return err
		}); err != nil {
			ds.svc.log.Warn("substrate: take up an interrupted scheduled action", "action", row.ID, "error", err)
		}
	}
	return nil
}

// claimScheduledAction marks an action as running and answers its row, nil for
// one that is no longer due.
func (ds *dataset) claimScheduledAction(ctx context.Context, id string, now time.Time) (*erow, error) {
	ref := eref{Kind: vocabulary.KindCoreScheduledAction, ID: id}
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
	if err != nil {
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
	// told says the run already told its chat itself, by the row that woke
	// it, so a success is not reported there a second time.
	told       bool
	rawChanges []changeEntry
}

// runScheduledAction runs one due action and answers whether it still was due.
// Its caller put the id into runningScheduled, which holds it until the end of
// the run is on the record.
func (ds *dataset) runScheduledAction(ctx context.Context, id string) bool {
	defer ds.runningScheduled.Delete(id)

	now := nowUTC()
	row, err := ds.claimScheduledAction(ctx, id, now)
	if err != nil {
		ds.svc.log.Warn("substrate: claim scheduled action", "action", id, "error", err)
	}
	if row == nil {
		return false
	}
	out := ds.executeScheduledAction(ctx, row, now)
	if out.failed && ctx.Err() != nil {
		// The server stops, or the pass is out of time. The row stays
		// `running`, and the next pass takes it up.
		return true
	}
	ds.settleScheduledAction(ctx, row, now, out)
	return true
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
		if lerr != nil {
			return schedOutcome{nextState: schedStateFailed, outcome: "loadFailed", errMsg: lerr.Error(), failed: true, countRun: true}
		}
		if subjRow == nil || subjRow.DeletedAt != nil {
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

	// A follow-up that asked for its own chat goes back to it the way an
	// approval's outcome or a finished job does, not as a run of its own.
	if same, _ := fm["sameThread"].(bool); same {
		return ds.wakeScheduledChat(ctx, row, fm, runs)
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

// wakeScheduledChat is a follow-up that asked for the chat it came from. It
// goes back as an approval's outcome does: a system row in the chat, written
// in one transaction under a name of this run's, then handed to the turn that
// is running there, or to a resume of the chat. The resume is held to the
// people behind the schedule and to those behind anything still unanswered in
// the chat, and a chat the owner stopped, or woken too often this hour, waits
// as for any other continuation. The chat is the action's originThread, which
// only the engine writes.
func (ds *dataset) wakeScheduledChat(ctx context.Context, row *erow, fm map[string]any, runs int) schedOutcome {
	lost := func(outcome, msg string) schedOutcome {
		return schedOutcome{nextState: schedStateFailed, outcome: outcome, errMsg: msg, terminal: true, failed: true, countRun: true}
	}
	prompt, _ := fm["prompt"].(string)
	threadID := propRefID(row.Props["originThread"])
	if threadID == "" {
		return lost("chatMissing", "this follow-up has no chat to go back to")
	}
	thread, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "loadFailed", errMsg: err.Error(), failed: true, countRun: true}
	}
	if thread == nil || thread.DeletedAt != nil {
		return lost("chatDeleted", "the chat this follow-up was scheduled in has been deleted")
	}
	agentIdent := propRefID(row.Props["createdByAgent"])
	if propRefID(thread.Props["agent"]) != agentIdent {
		return lost("chatMissing", "the chat this follow-up was scheduled in is not this agent's")
	}

	env := map[string]any{
		"event":           eventScheduledFollowup,
		"scheduledAction": vocabulary.RecordPath(vocabulary.KindCoreScheduledAction, row.ID),
		"label":           propString(row, "label"),
		"prompt":          prompt,
		"run":             runs,
	}
	// The prompt stays as the agent wrote it; the context and the subject
	// are fields of their own, so a client shows the prompt alone and the
	// model still reads all three.
	if ctxObj, ok := fm["context"].(map[string]any); ok && len(ctxObj) > 0 {
		env["context"] = ctxObj
	}
	if subj := storedReferencePath(row.Props["subject"]); subj != "" {
		env["subject"] = subj
	}
	// A schedule without holders is refused before it runs
	// (verifyScheduledHolders), so the row always names whom it is held to.
	held := heldOf(row.Props[propHeldTo])
	// The row's name is this run's, so a run made again after a restart finds
	// the row it wrote and writes none.
	id := derivedMintedID("scheduled-followup", row.ID, fmt.Sprint(runs))
	actor := substrate.Actor(agentActorOf(ds, agentIdent))
	var wrote bool
	if err := ds.runRecordTx(ctx, actor, exemptConversation, func(t *txn) error {
		wrote = false
		if cur, err := t.loadRow(eref{Kind: typeMessage, ID: id}, false); err != nil || cur != nil {
			return err
		}
		if _, err := t.putThreadSystemRowAs(threadID, id, env, nil, held); err != nil {
			return err
		}
		wrote = true
		return nil
	}); err != nil {
		return schedOutcome{nextState: schedStateFailed, outcome: "followupFailed", errMsg: err.Error(), failed: true, countRun: true, lastThread: threadID}
	}
	// A row found already written was handed over then: a resume lost since
	// is the resolution sweep's, and handing it over again could answer twice.
	if wrote {
		ds.deliverSystemRow(threadID, id, toolJSON(env))
	}
	return schedOutcome{nextState: schedStateDone, outcome: "done", countRun: true, lastThread: threadID, told: true}
}

// afterScheduledRun is what a run that ended in out leaves on its action, whose
// row is cur: the state it goes to and what changes with it.
func afterScheduledRun(cur *erow, now time.Time, out schedOutcome) (nextState string, props map[string]any) {
	runs := intFrom(cur.Props["runs"])
	if out.countRun {
		runs++
	}
	props = map[string]any{
		"runs":        runs,
		"lastRunAt":   now.UTC().Format(time.RFC3339Nano),
		"lastOutcome": out.outcome,
		"lastError":   nil,
	}
	if out.errMsg != "" {
		props["lastError"] = out.errMsg
	}
	if out.lastThread != "" {
		props["lastThread"] = vocabulary.RecordPath(typeThread, out.lastThread)
	}
	if out.lastChanges != nil {
		props["lastChanges"] = out.lastChanges
	}
	if cur.States["state"] == schedStateCanceled {
		return schedStateCanceled, props
	}

	nextState = out.nextState
	enabled := false
	if out.held {
		nextState = schedStateScheduled
	} else if recMap, ok := cur.Props["recurrence"].(map[string]any); ok && !out.terminal {
		prevRunAt, _ := parseScheduleTime(cur.Props["runAt"])
		if parsed, err := parseScheduledRecurrence(recMap, prevRunAt); err == nil {
			nextState = schedStateDone
			if nextAt, hasNext := nextOccurrenceAfter(parsed, prevRunAt, now); hasNext && runs < parsed.MaxRuns && (parsed.Until == nil || !nextAt.After(*parsed.Until)) {
				nextState = schedStateScheduled
				// Paused while it ran, it stays so.
				enabled = cur.Props["enabled"] != false
				props["runAt"] = nextAt.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	props["state"], props["enabled"] = nextState, enabled
	return nextState, props
}

func (ds *dataset) settleScheduledAction(ctx context.Context, row *erow, now time.Time, out schedOutcome) {
	// What a run did is recorded although the server stops meanwhile.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentSettleTimeout)
	defer cancel()
	ref := eref{Kind: vocabulary.KindCoreScheduledAction, ID: row.ID}
	var nextState string
	var runs any
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		nextState = ""
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		cur, err := t.loadRow(ref, true)
		if err != nil || cur == nil || cur.DeletedAt != nil {
			return err
		}
		switch state := cur.States["state"]; {
		case state == schedStateRunning:
		case state == schedStateCanceled && out.outcome != schedOutcomeInterrupted:
			// Stopped while this run was under way, which still ends on its
			// record.
		default:
			return nil // Settled already.
		}
		next, props := afterScheduledRun(cur, now, out)
		if _, err = t.patch(ref, substrate.PatchInput{Properties: props}); err != nil {
			return err
		}
		nextState, runs = next, props["runs"]
		return t.settleScheduleAlert(row, nextState, out)
	}); err != nil {
		ds.svc.log.Warn("substrate: settle scheduled action", "action", row.ID, "error", err)
	}

	notifyPolicy := propString(row, "notifyPolicy")
	shouldNotify := notifyPolicy == "always" || (notifyPolicy != "silent" && out.failed)
	originThread := propRefID(row.Props["originThread"])
	if nextState == "" || !shouldNotify || originThread == "" || (out.told && !out.failed) {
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
