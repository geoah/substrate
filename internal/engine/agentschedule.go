package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	rrule "github.com/teambition/rrule-go"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	schedStateScheduled = "scheduled"
	schedStateRunning   = "running"
	schedStateDone      = "done"
	schedStateSkipped   = "skipped"
	schedStateFailed    = "failed"
	schedStateCanceled  = "canceled"

	scheduleMaxActivePerAgent = 25
	scheduleMaxActivePerRepo  = 200
	scheduleMaxHorizon        = 365 * 24 * time.Hour
	scheduleMaxRunsCap        = 60
	scheduleDefaultRuns       = 20
	scheduleMaxListLimit      = 50
	scheduleDefaultListLimit  = 20
	scheduleMaxPromptBytes    = 16 << 10
)

var (
	scheduleCreateArgKeys = map[string]bool{
		"op": true, "label": true, "runAt": true, "recurrence": true,
		"subject": true, "stopWhen": true, "patch": true, "followup": true,
		"notifyPolicy": true,
	}
	scheduleRecurrenceKeys = map[string]bool{
		"rrule": true, "timezone": true, "until": true, "maxRuns": true, "missed": true,
	}
	scheduleStopWhenKeys = map[string]bool{
		"subjectClosed": true,
	}
	schedulePatchKeys = map[string]bool{
		"target": true, "op": true, "diff": true, "preconditions": true, "rationale": true,
	}
	scheduleFollowupKeys = map[string]bool{
		"agent": true, "prompt": true, "context": true, "preconditions": true,
		"sameThread": true,
	}
	scheduleAllowedNotify = map[string]bool{
		"onfailure": true, "always": true, "silent": true,
	}
)

// admitScheduledAction guards creates on core/scheduledaction: only the
// core/schedule host function or the engine itself may mint one, and keeps the
// temporal trait's hot `at` column synchronized with `runAt`.
func (t *txn) admitScheduledAction(sp *applySpec) error {
	if !t.scheduleTool && !t.systemDecides() {
		return fmt.Errorf("%w: %s records are created through the core/schedule tool",
			substrate.ErrForbidden, vocabulary.KindCoreScheduledAction)
	}
	if want, ok := sp.states["state"]; ok && want != schedStateScheduled {
		return fmt.Errorf("%w: scheduled action is born scheduled, not %q", substrate.ErrValidation, want)
	}
	if rawRunAt, ok := sp.props["runAt"]; ok && rawRunAt != nil {
		ts, err := hotTime("runAt", rawRunAt)
		if err != nil {
			return err
		}
		sp.at = ts
	} else if sp.at != nil {
		sp.props["runAt"] = sp.at.UTC().Format(time.RFC3339Nano)
	}
	return nil
}

// guardScheduledAction guards updates to existing core/scheduledaction rows:
// owners may pause/reschedule/cancel via REST, core/schedule may cancel, while
// system properties and scheduler-only states stay locked to the engine.
func (t *txn) guardScheduledAction(sp *applySpec) error {
	if !t.scheduleTool && !t.systemDecides() && t.installedCode() {
		return fmt.Errorf("%w: agents and functions must use core/schedule rather than writing %s directly",
			substrate.ErrForbidden, vocabulary.KindCoreScheduledAction)
	}
	if rawRunAt, ok := sp.props["runAt"]; ok && rawRunAt != nil {
		ts, err := hotTime("runAt", rawRunAt)
		if err != nil {
			return err
		}
		sp.at = ts
	} else if sp.at != nil {
		sp.props["runAt"] = sp.at.UTC().Format(time.RFC3339Nano)
	}
	if rawRec, named := sp.props["recurrence"]; named && rawRec != nil {
		recMap, ok := rawRec.(map[string]any)
		if !ok {
			return fmt.Errorf("%w: recurrence must be an object", substrate.ErrValidation)
		}
		anchor := t.now
		if sp.at != nil {
			anchor = *sp.at
		} else if ts, err := parseScheduleTime(sp.existing.Props["runAt"]); err == nil {
			anchor = ts
		}
		if _, err := admitScheduledRecurrence(recMap, anchor); err != nil {
			return fmt.Errorf("%w: recurrence: %w", substrate.ErrValidation, err)
		}
	}
	targetState, transitioning := sp.states["state"]
	curState := sp.existing.States["state"]
	if transitioning && targetState != curState && !t.systemDecides() {
		if targetState != schedStateCanceled {
			return fmt.Errorf("%w: state transition %s -> %s is reserved for the scheduler; owners may set canceled",
				substrate.ErrForbidden, curState, targetState)
		}
	}
	return nil
}

// dispatchSchedule implements the `substrate.reamde.dev/core/schedule` host
// tool (`create`, `list`, `cancel`).
func (l *agentLoop) dispatchSchedule(ctx context.Context, c *toolRun, args map[string]any) (string, bool) {
	op, _ := args["op"].(string)
	switch op {
	case "create":
		return l.dispatchScheduleCreate(ctx, c, args)
	case "list":
		return l.dispatchScheduleList(ctx, args)
	case "cancel":
		return l.dispatchScheduleCancel(ctx, c, args)
	default:
		return toolError(fmt.Sprintf("schedule: unknown op %q (want create, list, or cancel)", op)), false
	}
}

func (l *agentLoop) dispatchScheduleList(ctx context.Context, args map[string]any) (string, bool) {
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil {
		return toolError(err.Error()), false
	}
	stateFilter, _ := args["state"].(string)
	agentIdent := l.ag.Identity()

	var matched []*erow
	for _, row := range rows {
		if propRefID(row.Props["createdByAgent"]) != agentIdent && propRefID(row.Props["originThread"]) != l.rootThread() {
			continue
		}
		if stateFilter != "" && row.States["state"] != stateFilter {
			continue
		}
		matched = append(matched, row)
	}
	sort.Slice(matched, func(i, j int) bool {
		ti, _ := parseScheduleTime(matched[i].Props["runAt"])
		tj, _ := parseScheduleTime(matched[j].Props["runAt"])
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return matched[i].ID < matched[j].ID
	})
	limit := scheduleDefaultListLimit
	if len(matched) > scheduleMaxListLimit {
		limit = scheduleMaxListLimit
	}
	if len(matched) > limit {
		matched = matched[:limit]
	}

	items := make([]map[string]any, 0, len(matched))
	for _, row := range matched {
		item := map[string]any{
			"id":           row.ID,
			"label":        propString(row, "label"),
			"state":        row.States["state"],
			"enabled":      row.Props["enabled"],
			"runAt":        propString(row, "runAt"),
			"runs":         intFrom(row.Props["runs"]),
			"notifyPolicy": propString(row, "notifyPolicy"),
		}
		if sub := storedReferencePath(row.Props["subject"]); sub != "" {
			item["subject"] = sub
		}
		if rec := row.Props["recurrence"]; rec != nil {
			item["recurrence"] = rec
		}
		if lo := propString(row, "lastOutcome"); lo != "" {
			item["lastOutcome"] = lo
		}
		if le := propString(row, "lastError"); le != "" {
			item["lastError"] = le
		}
		if act, ok := row.Props["action"].(map[string]any); ok {
			if p, ok := act["patch"].(map[string]any); ok {
				item["kind"] = "patch"
				item["target"] = p["target"]
			} else if f, ok := act["followup"].(map[string]any); ok {
				item["kind"] = "followup"
				item["targetAgent"] = f["agent"]
			}
		}
		items = append(items, item)
	}
	return toolJSON(map[string]any{"actions": items, "count": len(items)}), true
}

func (l *agentLoop) dispatchScheduleCancel(ctx context.Context, c *toolRun, args map[string]any) (string, bool) {
	actionID, _ := args["actionId"].(string)
	actionID = strings.TrimSpace(actionID)
	if actionID == "" {
		return toolError("schedule cancel requires actionId"), false
	}
	canonical, err := l.ds.canonicalOf(ctx, l.ds.db, eref{Kind: vocabulary.KindCoreScheduledAction, ID: actionID})
	if err != nil {
		return toolError(err.Error()), false
	}
	row, err := l.ds.loadRowDB(ctx, canonical)
	if err != nil {
		return toolError(err.Error()), false
	}
	if row == nil || row.DeletedAt != nil {
		return toolError(fmt.Sprintf("scheduled action %s does not exist", actionID)), false
	}
	if propRefID(row.Props["createdByAgent"]) != l.ag.Identity() && propRefID(row.Props["originThread"]) != l.rootThread() {
		return toolError(fmt.Sprintf("scheduled action %s belongs to another agent", row.ID)), false
	}
	curState := row.States["state"]
	switch curState {
	case schedStateDone, schedStateSkipped, schedStateFailed, schedStateCanceled:
		return toolJSON(map[string]any{
			"id":     row.ID,
			"state":  curState,
			"status": "already " + curState,
		}), true
	}

	err = l.ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		t.causedBy = l.in.causedBy
		t.changeSink = &c.changes
		t.scheduleTool = true
		_, err := t.patch(canonical, substrate.PatchInput{
			Properties: map[string]any{
				"state":   schedStateCanceled,
				"enabled": false,
			},
		})
		return err
	})
	if err != nil {
		return toolError(err.Error()), false
	}
	l.in.tally.addEffect("schedule")
	return toolJSON(map[string]any{
		"id":      row.ID,
		"state":   schedStateCanceled,
		"enabled": false,
	}), true
}

func (l *agentLoop) dispatchScheduleCreate(ctx context.Context, c *toolRun, args map[string]any) (string, bool) {
	for k := range args {
		if !scheduleCreateArgKeys[k] {
			return toolError(fmt.Sprintf("schedule create: unknown argument %q", k)), false
		}
	}
	if err := l.checkScheduleQuotas(ctx); err != nil {
		return toolError(err.Error()), false
	}

	runAtRaw, _ := args["runAt"].(string)
	runAt, err := parseScheduleTime(runAtRaw)
	if err != nil {
		return toolError("schedule create requires a valid RFC 3339 runAt: " + err.Error()), false
	}
	now := nowUTC()
	if runAt.Before(now.Add(-10 * time.Second)) {
		return toolError("schedule create: runAt must not be in the past"), false
	}
	if runAt.After(now.Add(scheduleMaxHorizon)) {
		return toolError("schedule create: runAt exceeds 365-day maximum horizon"), false
	}

	var recProp map[string]any
	if rawRec, ok := args["recurrence"]; ok && rawRec != nil {
		recIn, isMap := rawRec.(map[string]any)
		if !isMap {
			return toolError("schedule create: recurrence must be an object"), false
		}
		for k := range recIn {
			if !scheduleRecurrenceKeys[k] {
				return toolError(fmt.Sprintf("schedule create: unknown recurrence key %q", k)), false
			}
		}
		parsedRec, err := admitScheduledRecurrence(recIn, runAt)
		if err != nil {
			return toolError("schedule create: recurrence: " + err.Error()), false
		}
		recProp = parsedRec.toMap()
	}

	notifyPolicy, _ := args["notifyPolicy"].(string)
	if notifyPolicy == "" {
		notifyPolicy = "onfailure"
	}
	if !scheduleAllowedNotify[notifyPolicy] {
		return toolError(fmt.Sprintf("schedule create: notifyPolicy %q must be onfailure, always, or silent", notifyPolicy)), false
	}

	var subjectPath string
	if rawSubj, ok := args["subject"]; ok && rawSubj != nil {
		subjStr, ok := rawSubj.(string)
		if !ok || strings.TrimSpace(subjStr) == "" {
			return toolError("schedule create: subject must be a non-empty '<kind>/<id>' record path"), false
		}
		resolved, err := l.validateScheduleTargetRead(ctx, subjStr)
		if err != nil {
			return toolError("schedule create: subject: " + err.Error()), false
		}
		subjectPath = resolved
	}

	patchRaw, hasPatch := args["patch"]
	hasPatch = hasPatch && patchRaw != nil
	followupRaw, hasFollowup := args["followup"]
	hasFollowup = hasFollowup && followupRaw != nil
	if hasPatch == hasFollowup {
		return toolError("schedule create: provide exactly one of patch or followup"), false
	}

	var actionMap map[string]any
	if hasPatch {
		pm, ok := patchRaw.(map[string]any)
		if !ok {
			return toolError("schedule create: patch must be an object"), false
		}
		validatedPatch, targetPath, err := l.validateScheduledPatch(ctx, pm)
		if err != nil {
			return toolError("schedule create: " + err.Error()), false
		}
		if subjectPath == "" {
			subjectPath = targetPath
		}
		actionMap = map[string]any{"patch": validatedPatch}
	} else {
		fm, ok := followupRaw.(map[string]any)
		if !ok {
			return toolError("schedule create: followup must be an object"), false
		}
		validatedFollowup, err := l.validateScheduledFollowup(ctx, fm)
		if err != nil {
			return toolError("schedule create: " + err.Error()), false
		}
		actionMap = map[string]any{"followup": validatedFollowup}
	}

	var stopWhenProp map[string]any
	if rawStop, ok := args["stopWhen"]; ok && rawStop != nil {
		sm, isMap := rawStop.(map[string]any)
		if !isMap {
			return toolError("schedule create: stopWhen must be an object"), false
		}
		for k := range sm {
			if !scheduleStopWhenKeys[k] {
				return toolError(fmt.Sprintf("schedule create: unknown stopWhen key %q", k)), false
			}
		}
		sc, _ := sm["subjectClosed"].(bool)
		if sc && subjectPath == "" {
			return toolError("schedule create: stopWhen.subjectClosed requires subject (or a patch target)"), false
		}
		stopWhenProp = map[string]any{"subjectClosed": sc}
	}

	label, _ := args["label"].(string)
	label = strings.TrimSpace(label)

	id, err := newID()
	if err != nil {
		return toolError(err.Error()), false
	}
	held := holdersOf(ctx, l.actor)
	if substrate.IsPerson(held.onBehalfOf) {
		held.onBehalfOf = l.ds.personActorFor(ctx, held.onBehalfOf)
	}

	props := map[string]any{
		"state":          schedStateScheduled,
		"enabled":        true,
		"runAt":          runAt.UTC().Format(time.RFC3339Nano),
		"notifyPolicy":   notifyPolicy,
		"action":         actionMap,
		"createdByAgent": l.ag.Identity(),
		"writes":         stringsToAny(l.emit),
		"heldTo":         held.value(),
		"runs":           0,
	}
	if label != "" {
		props["label"] = label
	}
	if root := l.rootThread(); root != "" {
		props["originThread"] = root
	}
	if recProp != nil {
		props["recurrence"] = recProp
	}
	if subjectPath != "" {
		props["subject"] = subjectPath
	}
	if stopWhenProp != nil {
		props["stopWhen"] = stopWhenProp
	}

	// Uses ActorSystem + internal: true because scheduledaction.action,
	// createdByAgent, writes, heldTo, originThread, runs are writer: system.
	// Agent admission + caller write grants are validated explicitly above.
	err = l.ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		t.causedBy = l.in.causedBy
		t.changeSink = &c.changes
		t.scheduleTool = true
		_, err := t.put(substrate.PutInput{
			Kind:       vocabulary.KindCoreScheduledAction,
			ID:         id,
			Properties: props,
		})
		return err
	})
	if err != nil {
		return toolError(err.Error()), false
	}
	l.in.tally.addEffect("schedule")

	resp := map[string]any{
		"id":      id,
		"state":   schedStateScheduled,
		"runAt":   runAt.UTC().Format(time.RFC3339Nano),
		"enabled": true,
	}
	if subjectPath != "" {
		resp["subject"] = subjectPath
	}
	if recProp != nil {
		// With what it left out: maxRuns says after how many runs it ends.
		resp["recurrence"] = recProp
	}
	return toolJSON(resp), true
}

func (l *agentLoop) checkScheduleQuotas(ctx context.Context) error {
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil {
		return err
	}
	totalActive := 0
	agentActive := 0
	me := l.ag.Identity()
	for _, row := range rows {
		st := row.States["state"]
		if st != schedStateScheduled && st != schedStateRunning {
			continue
		}
		totalActive++
		if propRefID(row.Props["createdByAgent"]) == me {
			agentActive++
		}
	}
	if agentActive >= scheduleMaxActivePerAgent {
		return fmt.Errorf("agent %s already has %d active scheduled actions (cap %d)", me, agentActive, scheduleMaxActivePerAgent)
	}
	if totalActive >= scheduleMaxActivePerRepo {
		return fmt.Errorf("repository has %d active scheduled actions (cap %d)", totalActive, scheduleMaxActivePerRepo)
	}
	return nil
}

func (l *agentLoop) validateScheduleTargetRead(ctx context.Context, path string) (string, error) {
	kind, id, ok := vocabulary.SplitRecordPath(strings.TrimSpace(path))
	if !ok {
		return "", fmt.Errorf("expected '<kind>/<id>' path, got %q", path)
	}
	ty, err := l.ds.resolveType(kind)
	if err != nil {
		return "", err
	}
	allowed, err := l.readsAllow(ctx, ty.Identity)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", fmt.Errorf("%s is not in agent %s's reads allowlist", ty.Identity, l.ag.Identity())
	}
	canonical, err := l.ds.canonicalOf(ctx, l.ds.db, eref{Kind: ty.Identity, ID: id})
	if err != nil {
		return "", err
	}
	row, err := l.ds.loadRowDB(ctx, canonical)
	if err != nil {
		return "", err
	}
	if row == nil || row.DeletedAt != nil {
		return "", fmt.Errorf("record %s/%s does not exist", ty.Identity, id)
	}
	return vocabulary.RecordPath(row.Kind, row.ID), nil
}

func (l *agentLoop) validateScheduledPatch(ctx context.Context, pm map[string]any) (map[string]any, string, error) {
	for k := range pm {
		if !schedulePatchKeys[k] {
			return nil, "", fmt.Errorf("unknown patch key %q", k)
		}
	}
	targetRaw, _ := pm["target"].(string)
	kind, id, ok := vocabulary.SplitRecordPath(strings.TrimSpace(targetRaw))
	if !ok {
		return nil, "", fmt.Errorf("patch.target must be '<kind>/<id>', got %q", targetRaw)
	}
	ty, err := l.ds.resolveType(kind)
	if err != nil {
		return nil, "", err
	}
	if !l.emitAllows(ty.Identity) {
		return nil, "", fmt.Errorf("%w: %s is not in agent %s's effective permissions.writes allowlist",
			substrate.ErrForbidden, ty.Identity, l.ag.Identity())
	}
	if l.ds.isControlOrAuthKind(ty) {
		return nil, "", fmt.Errorf("%w: %s cannot be mutated by a scheduled patch", substrate.ErrForbidden, ty.Identity)
	}
	if err := l.namedOnly(ty); err != nil {
		return nil, "", err
	}
	if allowed, err := l.readsAllow(ctx, ty.Identity); err != nil {
		return nil, "", err
	} else if !allowed {
		return nil, "", fmt.Errorf("%w: %s is not in agent %s's reads allowlist", substrate.ErrForbidden, ty.Identity, l.ag.Identity())
	}
	canonical, err := l.ds.canonicalOf(ctx, l.ds.db, eref{Kind: ty.Identity, ID: id})
	if err != nil {
		return nil, "", err
	}
	row, err := l.ds.loadRowDB(ctx, canonical)
	if err != nil {
		return nil, "", err
	}
	if row == nil || row.DeletedAt != nil {
		return nil, "", fmt.Errorf("patch.target %s/%s does not exist", ty.Identity, id)
	}

	patchOp, _ := pm["op"].(string)
	if patchOp == "" {
		patchOp = opPatch
	}
	if patchOp != opPatch && patchOp != opDelete {
		return nil, "", fmt.Errorf("patch.op %q must be patch or delete", patchOp)
	}
	var normDiff map[string]any
	if patchOp == opPatch {
		diffMap, _ := pm["diff"].(map[string]any)
		if len(diffMap) == 0 {
			return nil, "", fmt.Errorf("patch.diff is required for op patch")
		}
		norm, err := normalizeDiff(l.ds.coercer(), ty, diffMap, opPatch)
		if err != nil {
			return nil, "", err
		}
		normDiff = norm
	} else {
		if raw, present := pm["diff"]; present && raw != nil {
			return nil, "", fmt.Errorf("patch.op delete takes no diff")
		}
	}

	verdict, rule, err := l.ds.policyVerdict(ctx, ty.Identity, patchOp, l.ag.Identity())
	if err != nil {
		return nil, "", err
	}
	if verdict == policyRefuse {
		return nil, "", fmt.Errorf("%w: policy %s refuses %s %s for agent %s",
			substrate.ErrForbidden, rule.id, patchOp, ty.Identity, l.ag.Identity())
	}

	if pre := pm["preconditions"]; pre != nil {
		if err := validatePreconditions(pre); err != nil {
			return nil, "", fmt.Errorf("patch.preconditions: %w", err)
		}
	}

	targetPath := vocabulary.RecordPath(row.Kind, row.ID)
	out := map[string]any{
		"target": targetPath,
		"op":     patchOp,
	}
	if normDiff != nil {
		out["diff"] = normDiff
	}
	if pre := pm["preconditions"]; pre != nil {
		out["preconditions"] = pre
	}
	if rat, _ := pm["rationale"].(string); rat != "" {
		out["rationale"] = rat
	}
	return out, targetPath, nil
}

// requireChatThread refuses a call that was not made in a chat. It reads the
// stored thread, not the loop's invocation, because a call the owner approved
// runs in a loop built for it that has no mode: the thread it was asked in is
// a chat when its own row says so and it is the root of its conversation.
func (l *agentLoop) requireChatThread(ctx context.Context) error {
	refused := fmt.Errorf("followup.sameThread can only be asked for in a chat, not in a helper's or a trigger's thread")
	if l.threadID == "" || l.rootThread() != l.threadID {
		return refused
	}
	row, err := l.ds.loadRowDB(ctx, eref{Kind: typeThread, ID: l.threadID})
	if err != nil {
		return fmt.Errorf("cannot read the thread: %w", err)
	}
	if row == nil || row.DeletedAt != nil || propString(row, "mode") != agentModeChat {
		return refused
	}
	return nil
}

func (l *agentLoop) validateScheduledFollowup(ctx context.Context, fm map[string]any) (map[string]any, error) {
	for k := range fm {
		if !scheduleFollowupKeys[k] {
			return nil, fmt.Errorf("unknown followup key %q", k)
		}
	}
	prompt, _ := fm["prompt"].(string)
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, fmt.Errorf("followup.prompt is required")
	}
	if len(prompt) > scheduleMaxPromptBytes {
		return nil, fmt.Errorf("followup.prompt exceeds %d bytes", scheduleMaxPromptBytes)
	}

	agentIdent, _ := fm["agent"].(string)
	if strings.TrimSpace(agentIdent) == "" {
		agentIdent = l.ag.Identity()
	}
	targetAg, err := l.ds.registry().ResolveAgent(agentIdent)
	if err != nil {
		return nil, err
	}
	if err := l.authorizeScheduledFollowupAgent(targetAg); err != nil {
		return nil, err
	}

	if pre := fm["preconditions"]; pre != nil {
		if err := validatePreconditions(pre); err != nil {
			return nil, fmt.Errorf("followup.preconditions: %w", err)
		}
	}
	if rawCtx, ok := fm["context"]; ok && rawCtx != nil {
		if _, isMap := rawCtx.(map[string]any); !isMap {
			return nil, fmt.Errorf("followup.context must be an object")
		}
	}

	out := map[string]any{
		"agent":  targetAg.Identity(),
		"prompt": prompt,
	}
	if ctxObj, ok := fm["context"].(map[string]any); ok && len(ctxObj) > 0 {
		out["context"] = maps.Clone(ctxObj)
	}
	if pre := fm["preconditions"]; pre != nil {
		out["preconditions"] = pre
	}
	if raw, ok := fm["sameThread"]; ok && raw != nil {
		same, isBool := raw.(bool)
		if !isBool {
			return nil, fmt.Errorf("followup.sameThread must be true or false")
		}
		if same {
			// Only a chat has a conversation to go back to: a helper's thread
			// or a trigger's has none. The chat is the schedule's originThread,
			// which the engine writes; the follow-up stores no thread id.
			if targetAg.Identity() != l.ag.Identity() {
				return nil, fmt.Errorf("followup.sameThread needs agent to be this agent")
			}
			if err := l.requireChatThread(ctx); err != nil {
				return nil, err
			}
			out["sameThread"] = true
		}
	}
	return out, nil
}

// authorizeScheduledFollowupAgent restricts scheduled follow-ups to the caller
// itself, its declared sub-agents, or non-privileged non-internal agents that
// reach nothing the caller does not: writes within its effective writes, and
// reads, functions and MCP servers within its own or its sub-agents'.
func (l *agentLoop) authorizeScheduledFollowupAgent(target *vocabulary.Agent) error {
	return authorizeFollowup(l.ds.registry(), l.ag, l.emit, target)
}

// authorizeFollowup is authorizeScheduledFollowupAgent for any caller whose
// effective writes are emit: the fire asks it again of the agent that
// scheduled the follow-up (scheduleLapseOf).
func authorizeFollowup(reg *vocabulary.Registry, caller *vocabulary.Agent, emit []string, target *vocabulary.Agent) error {
	if target.Identity() == caller.Identity() {
		return nil
	}
	if slices.Contains(caller.Subagents, target.Identity()) {
		return nil
	}
	if target.Purpose == vocabulary.PurposeInternal {
		return fmt.Errorf("%w: agent %s is internal and cannot be scheduled as a follow-up target",
			substrate.ErrForbidden, target.Identity())
	}
	for _, t := range target.Tools {
		fn, err := reg.ResolveFunction(t.Callable)
		if err != nil {
			return fmt.Errorf("%w: agent %s tool %s failed to resolve", substrate.ErrForbidden, target.Identity(), t.Callable)
		}
		if fn.RequiresApproval() {
			return fmt.Errorf("%w: agent %s requires owner approval on tool %s and is neither self nor a declared sub-agent",
				substrate.ErrForbidden, target.Identity(), t.Name)
		}
		if t.Builtin == vocabulary.AgentToolVocabulary || t.Builtin == vocabulary.AgentToolEdit || t.Builtin == vocabulary.AgentToolPropose {
			return fmt.Errorf("%w: agent %s carries privileged tool %s and is neither self nor a declared sub-agent",
				substrate.ErrForbidden, target.Identity(), t.Name)
		}
	}
	if !writesSubsetOf(target.Emit, emit) {
		return fmt.Errorf("%w: agent %s write grants exceed caller %s's effective writes",
			substrate.ErrForbidden, target.Identity(), caller.Identity())
	}
	if beyond := agentReachOf(reg, caller).lacks(agentReachOf(reg, target)); beyond != "" {
		return fmt.Errorf("%w: agent %s %s, which agent %s and its sub-agents do not: declare it as a sub-agent of %s to schedule it",
			substrate.ErrForbidden, target.Identity(), beyond, caller.Identity(), caller.Identity())
	}
	return nil
}

// agentReach is what an agent's declaration lets it get at, itself or by
// calling the sub-agents it declares. Writes are not in it: a run's ceiling
// holds those down the whole chain, where a sub-agent reads and calls under
// its own grants.
type agentReach struct {
	// reads are `permissions.reads` patterns, functions the identities under
	// `tools:` and the patterns under `toolsFrom:`.
	reads, functions []string
	// privileged are the host functions a run is refused for holding, by
	// identity: no `toolsFrom` pattern takes a host function.
	privileged []string
	mcp        []vocabulary.MCPToolsFrom
}

func agentReachOf(reg *vocabulary.Registry, ag *vocabulary.Agent) agentReach {
	var out agentReach
	seen := map[string]bool{}
	var visit func(ag *vocabulary.Agent)
	visit = func(ag *vocabulary.Agent) {
		if seen[ag.Identity()] {
			return
		}
		seen[ag.Identity()] = true
		if ag.Reads != nil {
			out.reads = append(out.reads, ag.Reads.Kinds...)
		}
		for _, t := range ag.Tools {
			switch t.Builtin {
			case "":
				out.functions = append(out.functions, t.Callable)
			case vocabulary.AgentToolVocabulary, vocabulary.AgentToolEdit, vocabulary.AgentToolPropose:
				out.privileged = append(out.privileged, t.Callable)
			}
		}
		out.functions = append(out.functions, ag.ToolsFrom...)
		out.mcp = append(out.mcp, ag.MCPFrom...)
		for _, ident := range ag.Subagents {
			// One that does not resolve reaches nothing: a run that would call
			// it fails before its first turn (buildTools).
			if sub, err := reg.ResolveAgent(ident); err == nil {
				visit(sub)
			}
		}
	}
	visit(ag)
	return out
}

// lacks says what of other r does not cover, as the words after the other
// agent's name, or "" when it covers all of it. A `toolsFrom` pattern covers
// every function it matches, one that is not offered included: whoever wrote
// the pattern trusted the packages it names.
func (r agentReach) lacks(other agentReach) string {
	covers := func(patterns []string, want string) bool {
		return slices.ContainsFunc(patterns, func(p string) bool { return vocabulary.GrantSubsumes(p, want) })
	}
	for _, k := range other.reads {
		if !covers(r.reads, k) {
			return "reads " + k
		}
	}
	for _, f := range other.functions {
		if !covers(r.functions, f) {
			return "calls " + f
		}
	}
	for _, f := range other.privileged {
		if !slices.Contains(r.privileged, f) {
			return "calls " + f + " through a sub-agent"
		}
	}
	for _, m := range other.mcp {
		if !slices.ContainsFunc(r.mcp, func(own vocabulary.MCPToolsFrom) bool { return mcpEntryCovers(own, m) }) {
			return "uses tools of the MCP server " + m.MCP
		}
	}
	return ""
}

// mcpEntryCovers reports whether every remote tool inner can take, outer can.
// An entry with no `tools` takes every tool, and one with no `effect` has no
// effect ceiling.
func mcpEntryCovers(outer, inner vocabulary.MCPToolsFrom) bool {
	narrower := func(outer, inner []string) bool {
		if len(outer) == 0 {
			return true
		}
		return len(inner) > 0 && !slices.ContainsFunc(inner, func(v string) bool { return !slices.Contains(outer, v) })
	}
	server := outer.MCP == inner.MCP
	if prefix, ok := strings.CutSuffix(outer.MCP, "*"); ok {
		server = strings.HasPrefix(inner.MCP, prefix)
	}
	return server && narrower(outer.Tools, inner.Tools) && narrower(outer.Effect, inner.Effect)
}

func writesSubsetOf(childWrites, callerWrites []string) bool {
	if len(childWrites) == 0 {
		return true
	}
	if len(callerWrites) == 0 {
		return false
	}
	for _, cw := range childWrites {
		covered := false
		for _, pw := range callerWrites {
			if pw == cw || (!vocabulary.IsTypeGlob(cw) && vocabulary.MatchTypeGlob(pw, cw)) || pw == "*" {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

type parsedRecurrence struct {
	RRule    string
	Timezone string
	Until    *time.Time
	MaxRuns  int
	Missed   string
	loc      *time.Location
	// counted is how many runs it asks for, MaxRuns how many it gets.
	counted int
}

func (p parsedRecurrence) toMap() map[string]any {
	m := map[string]any{
		"rrule":   p.RRule,
		"maxRuns": p.MaxRuns,
		"missed":  p.Missed,
	}
	if p.Timezone != "" {
		m["timezone"] = p.Timezone
	}
	if p.Until != nil {
		m["until"] = p.Until.UTC().Format(time.RFC3339Nano)
	}
	return m
}

// admitScheduledRecurrence reads a recurrence that is being written. A rule
// that counts more runs than a schedule may have is refused here, while one
// stored before that check runs as often as it may.
func admitScheduledRecurrence(m map[string]any, anchor time.Time) (parsedRecurrence, error) {
	parsed, err := parseScheduledRecurrence(m, anchor)
	if err == nil && parsed.counted > scheduleMaxRunsCap {
		err = fmt.Errorf("COUNT must be between 1 and %d", scheduleMaxRunsCap)
	}
	return parsed, err
}

func parseScheduledRecurrence(m map[string]any, anchor time.Time) (parsedRecurrence, error) {
	ruleStr, _ := m["rrule"].(string)
	ruleStr = strings.TrimSpace(ruleStr)
	if ruleStr == "" {
		return parsedRecurrence{}, fmt.Errorf("rrule is required")
	}
	opt, err := rrule.StrToROption(ruleStr)
	if err != nil {
		return parsedRecurrence{}, err
	}
	if opt.Freq == rrule.SECONDLY {
		return parsedRecurrence{}, fmt.Errorf("SECONDLY frequency is not supported; use MINUTELY or coarser")
	}

	tz, _ := m["timezone"].(string)
	loc := time.UTC
	if tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil {
			return parsedRecurrence{}, fmt.Errorf("timezone %q: %w", tz, err)
		}
		loc = l
	}
	opt.Dtstart = anchor.In(loc)
	if _, err := rrule.NewRRule(*opt); err != nil {
		return parsedRecurrence{}, err
	}

	var untilPtr *time.Time
	if untilRaw, ok := m["until"]; ok && untilRaw != nil {
		s, ok := untilRaw.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return parsedRecurrence{}, fmt.Errorf("until must be an RFC 3339 string")
		}
		u, err := parseScheduleTime(s)
		if err != nil {
			return parsedRecurrence{}, fmt.Errorf("until: %w", err)
		}
		if !u.After(anchor) {
			return parsedRecurrence{}, fmt.Errorf("until must be after runAt")
		}
		untilPtr = &u
	}

	// COUNT says how often it runs, as maxRuns does, and the smaller holds.
	maxRuns := scheduleDefaultRuns
	if opt.Count > 0 {
		maxRuns = opt.Count
	}
	if mrRaw, ok := m["maxRuns"]; ok && mrRaw != nil {
		n := intFrom(mrRaw)
		if n < 1 || n > scheduleMaxRunsCap {
			return parsedRecurrence{}, fmt.Errorf("maxRuns must be between 1 and %d", scheduleMaxRunsCap)
		}
		if opt.Count <= 0 || n < opt.Count {
			maxRuns = n
		}
	}
	missed, _ := m["missed"].(string)
	if missed == "" {
		missed = "latest"
	}
	if missed != "latest" && missed != "skip" {
		return parsedRecurrence{}, fmt.Errorf("missed %q must be latest or skip", missed)
	}

	return parsedRecurrence{
		RRule:    ruleStr,
		Timezone: tz,
		Until:    untilPtr,
		MaxRuns:  min(maxRuns, scheduleMaxRunsCap),
		Missed:   missed,
		loc:      loc,
		counted:  maxRuns,
	}, nil
}

func validatePreconditions(v any) error {
	switch p := v.(type) {
	case map[string]any:
		for k, val := range p {
			switch k {
			case "states", "properties":
				if _, ok := val.(map[string]any); !ok {
					return fmt.Errorf("%s must be an object", k)
				}
			case "targetMustExist":
				if _, ok := val.(bool); !ok {
					return fmt.Errorf("targetMustExist must be a boolean")
				}
			case "property", "state":
				if s, ok := val.(string); !ok || strings.TrimSpace(s) == "" {
					return fmt.Errorf("%s must be a non-empty string", k)
				}
			case "equals", "notEquals":
			default:
				return fmt.Errorf("unknown precondition key %q", k)
			}
		}
		return nil
	case []any:
		for i, item := range p {
			m, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("item %d must be an object", i)
			}
			if err := validatePreconditions(m); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("preconditions must be an object or array")
	}
}

func (ds *dataset) isControlOrAuthKind(ty *vocabulary.Kind) bool {
	b, hasBundle := ds.registry().BundleOf(ty.Package)
	isBundleInput := hasBundle && bundleInputKind(b, ty.Identity)
	return vocabulary.ControlClassOf(ty, isBundleInput) != "" ||
		vocabulary.SignInMaterial(ty.Identity) ||
		ty.Identity == vocabulary.KindRecordPatchPolicy ||
		ty.Identity == vocabulary.KindCoreScheduledAction
}

func parseScheduleTime(v any) (time.Time, error) {
	s, ok := v.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("expected timestamp string, got %T", v)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid RFC 3339 timestamp %q", s)
}
