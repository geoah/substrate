package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const voiceToolTimeout = 15 * time.Second

func (vs *voiceSession) dispatchLiveToolCall(call live.ToolCall, saved <-chan struct{}) {
	var run func(context.Context, live.ToolCall)
	switch call.Name {
	case "ask_moss":
		if vs.vcfg.mode == vocabulary.AgentVoiceModeDualBrain {
			run = vs.runAskMoss
		}
	case "query":
		run = vs.runLiveQuery
	case "neighborhood":
		run = vs.runLiveNeighborhood
	case "list_pending_approvals":
		run = vs.runListPendingApprovals
	default:
		if vs.hasClientTool(call.Name) {
			run = vs.runClientTool
		}
	}
	if run == nil {
		_ = vs.sendUpstreamToolResponse(vs.sessionCtx, live.ToolResponse{
			CallID:     call.ID,
			Name:       call.Name,
			Scheduling: live.ScheduleWhenIdle,
			Output:     map[string]any{"error": fmt.Sprintf("unknown tool %q", call.Name)},
		})
		return
	}
	ctx, cancel := context.WithCancel(vs.sessionCtx)
	if call.ID != "" {
		vs.clientCallsMu.Lock()
		if vs.toolCancels[call.ID] != nil {
			vs.clientCallsMu.Unlock()
			cancel()
			return
		}
		vs.toolCancels[call.ID] = cancel
		vs.clientCallsMu.Unlock()
	}
	vs.wg.Add(1)
	go func() {
		defer vs.wg.Done()
		defer cancel()
		if call.ID != "" {
			defer func() {
				vs.clientCallsMu.Lock()
				delete(vs.toolCancels, call.ID)
				vs.clientCallsMu.Unlock()
			}()
		}
		if saved != nil {
			select {
			case <-saved:
			case <-ctx.Done():
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		if call.Name != "ask_moss" {
			progress := func(state string) {
				vs.emitClientJSON(map[string]any{"type": "moss.progress", "callId": call.ID, "threadId": vs.threadID, "tool": call.Name, "state": state})
			}
			progress("started")
			defer progress("finished")
		}
		run(ctx, call)
	}()
}

func (vs *voiceSession) runAskMoss(ctx context.Context, call live.ToolCall) {
	task, _ := call.Args["task"].(string)
	if strings.TrimSpace(task) == "" {
		task, _ = call.Args["prompt"].(string)
	}
	if strings.TrimSpace(task) == "" {
		_ = vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
			CallID:     call.ID,
			Name:       call.Name,
			Scheduling: live.ScheduleWhenIdle,
			Output:     map[string]any{"error": "ask_moss requires a non-empty task description"},
		})
		return
	}

	summary, _ := call.Args["summary"].(string)
	if strings.TrimSpace(summary) == "" {
		summary = summarizeShort(task, 80)
	}

	vs.emitClientJSON(map[string]any{
		"type":     "moss.working",
		"threadId": vs.threadID,
		"callId":   call.ID,
		"summary":  summary,
	})

	msgID, err := newID()
	if err != nil {
		msgID = fmt.Sprintf("voice-ask-%d", time.Now().UnixNano())
	}

	// Continue an unanswered voice user turn directly when one is waiting
	// so Moss runs under that single bubble without writing a duplicate user row;
	// fall back to ChatAgent when no unanswered user turn is at the tail.
	emit := func(ev substrate.AgentEvent) {
		switch ev.Kind {
		case substrate.AgentEventToolStarted:
			vs.emitClientJSON(map[string]any{
				"type":     "moss.progress",
				"threadId": vs.threadID,
				"callId":   call.ID,
				"tool":     ev.Tool,
				"state":    "started",
			})
		case substrate.AgentEventToolFinished:
			ok := ev.OK != nil && *ev.OK
			vs.emitClientJSON(map[string]any{
				"type":     "moss.progress",
				"threadId": vs.threadID,
				"callId":   call.ID,
				"tool":     ev.Tool,
				"state":    "finished",
				"ok":       ok,
			})
		}
	}

	res, err := vs.ds.ContinueAgentTurn(ctx, vs.personActor, vs.threadID, emit)
	if errors.Is(err, substrate.ErrNothingToContinue) {
		res, err = vs.ds.ChatAgent(ctx, vs.personActor, vs.ag.Identity(), substrate.ChatInput{
			Thread:    vs.threadID,
			Message:   task,
			MessageID: "voice-" + msgID,
			Timezone:  vs.timezone,
		}, emit)
	}

	// Rescan thread items in case ChatAgent paused for an approval/interaction.
	vs.scanThreadAttentionItems(ctx)

	out := map[string]any{"threadId": vs.threadID}
	status := threadOK
	if err != nil {
		status = threadError
		out["status"] = threadError
		out["error"] = err.Error()
	} else if res != nil {
		status = res.Status
		out["status"] = res.Status
		out["reply"] = res.Reply
		if res.Reason != "" {
			out["reason"] = res.Reason
		}
	}
	vs.emitClientJSON(map[string]any{
		"type":     "moss.done",
		"threadId": vs.threadID,
		"callId":   call.ID,
		"status":   status,
	})

	_ = vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     out,
	})
}

func ensureVoiceCallID(call live.ToolCall) string {
	if strings.TrimSpace(call.ID) != "" {
		return call.ID
	}
	if id, err := newID(); err == nil {
		return "voice-tc-" + id
	}
	return fmt.Sprintf("voice-tc-%d", time.Now().UnixNano())
}

func (vs *voiceSession) voiceToolTx(fn func(ctx context.Context, t *txn, threadPath string, turn int64) error) error {
	bgCtx, cancel := context.WithTimeout(context.WithoutCancel(vs.sessionCtx), 5*time.Second)
	defer cancel()
	txCtx := substrate.WithoutScopes(bgCtx)
	if vs.personActor != "" {
		txCtx = substrate.WithOnBehalfOf(txCtx, vs.personActor)
	}
	threadPath := vocabulary.RecordPath(typeThread, vs.threadID)
	return vs.ds.runRecordTx(txCtx, vs.agentActor, exemptConversation, func(t *txn) error {
		turn, err := t.nextThreadTurn(vs.threadID)
		if err != nil {
			return err
		}
		return fn(t.ctx, t, threadPath, turn)
	})
}

func (vs *voiceSession) persistVoiceToolStart(callID, name, callable string, args map[string]any) error {
	argsJSON := "{}"
	if len(args) > 0 {
		if b, err := json.Marshal(args); err == nil {
			argsJSON = string(b)
		}
	}
	callObj := map[string]any{
		"id":        callID,
		"name":      name,
		"arguments": argsJSON,
	}
	if callable != "" {
		callObj["callable"] = callable
	}
	msgID, err := newID()
	if err != nil {
		return err
	}
	return vs.voiceToolTx(func(_ context.Context, t *txn, threadPath string, turn int64) error {
		msgProps := map[string]any{
			"role":      msgRoleAssistant,
			"turn":      turn,
			"thread":    threadPath,
			"modality":  "voice",
			"toolCalls": []any{callObj},
		}
		if _, err := t.put(substrate.PutInput{Kind: typeMessage, ID: msgID, Properties: msgProps}); err != nil {
			return err
		}
		row, err := t.loadRow(eref{Kind: typeThread, ID: vs.threadID}, true)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		existingCalls, _ := anyFloat(row.Props["toolCalls"])
		patchProps := map[string]any{"toolCalls": int(existingCalls) + 1}
		if status, _ := row.Props["status"].(string); status != threadRunning {
			patchProps["status"] = threadOK
		}
		_, err = t.patch(eref{Kind: typeThread, ID: vs.threadID}, substrate.PatchInput{Properties: patchProps})
		return err
	})
}

func (vs *voiceSession) persistVoiceToolResult(callID, name, callable, content string, ok bool, startedAt, finishedAt time.Time) error {
	if strings.TrimSpace(content) == "" {
		content = "{}"
	}
	msgID, err := newID()
	if err != nil {
		return err
	}
	return vs.voiceToolTx(func(_ context.Context, t *txn, threadPath string, turn int64) error {
		msgProps := map[string]any{
			"role":       "tool",
			"turn":       turn,
			"thread":     threadPath,
			"modality":   "voice",
			"toolCallId": callID,
			"name":       name,
			"ok":         ok,
			"content":    content,
			"ran": map[string]any{
				"startedAt":  startedAt.UTC().Format(time.RFC3339Nano),
				"finishedAt": finishedAt.UTC().Format(time.RFC3339Nano),
			},
		}
		if callable != "" {
			msgProps["callable"] = callable
		}
		if _, err := t.put(substrate.PutInput{Kind: typeMessage, ID: msgID, Properties: msgProps}); err != nil {
			return err
		}
		row, err := t.loadRow(eref{Kind: typeThread, ID: vs.threadID}, true)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		if status, _ := row.Props["status"].(string); status != threadRunning {
			_, err = t.patch(eref{Kind: typeThread, ID: vs.threadID}, substrate.PatchInput{Properties: map[string]any{"status": threadOK}})
		}
		return err
	})
}

func encodeVoiceJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (vs *voiceSession) runLiveQuery(ctx context.Context, call live.ToolCall) {
	if call.Args["id"] == nil && !argSet(call.Args["aggregate"]) && call.Args["count"] != true {
		if n, ok := anyFloat(call.Args["first"]); !ok || n > 5 || n <= 0 {
			args := map[string]any{}
			maps.Copy(args, call.Args)
			args["first"] = 5
			call.Args = args
		}
	}
	storedID := ensureVoiceCallID(call)
	callable := vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionQuery)
	_ = vs.persistVoiceToolStart(storedID, call.Name, callable, call.Args)
	startedAt := vs.ds.svc.now()
	queryCtx, cancel := context.WithTimeout(ctx, voiceToolTimeout)
	defer cancel()
	raw, ok, _ := vs.ds.runQueryTool(queryCtx, vs.readScope, call.Args)
	finishedAt := vs.ds.svc.now()
	_ = vs.persistVoiceToolResult(storedID, call.Name, callable, raw, ok, startedAt, finishedAt)
	_ = vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     decodeToolOutput(raw, ok),
	})
}

func (vs *voiceSession) runLiveNeighborhood(ctx context.Context, call live.ToolCall) {
	storedID := ensureVoiceCallID(call)
	callable := vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionNeighborhood)
	_ = vs.persistVoiceToolStart(storedID, call.Name, callable, call.Args)
	startedAt := vs.ds.svc.now()
	queryCtx, cancel := context.WithTimeout(ctx, voiceToolTimeout)
	defer cancel()
	raw, ok, _ := vs.ds.runNeighborhoodTool(queryCtx, vs.readScope, call.Args)
	finishedAt := vs.ds.svc.now()
	_ = vs.persistVoiceToolResult(storedID, call.Name, callable, raw, ok, startedAt, finishedAt)
	_ = vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     decodeToolOutput(raw, ok),
	})
}

func (vs *voiceSession) runListPendingApprovals(ctx context.Context, call live.ToolCall) {
	storedID := ensureVoiceCallID(call)
	_ = vs.persistVoiceToolStart(storedID, call.Name, "", call.Args)
	startedAt := vs.ds.svc.now()
	vs.scanThreadAttentionItems(ctx)
	items := vs.gate.list()
	list := make([]map[string]any, 0, len(items))
	for _, it := range items {
		list = append(list, map[string]any{
			"id":        it.id,
			"kind":      it.kind,
			"version":   it.version,
			"tool":      it.tool,
			"summary":   it.summary,
			"announced": it.announced,
		})
	}
	out := map[string]any{"pending": list}
	finishedAt := vs.ds.svc.now()
	_ = vs.persistVoiceToolResult(storedID, call.Name, "", encodeVoiceJSON(out), true, startedAt, finishedAt)
	_ = vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     out,
	})
}

func (vs *voiceSession) runClientTool(ctx context.Context, call live.ToolCall) {
	storedID := ensureVoiceCallID(call)
	_ = vs.persistVoiceToolStart(storedID, call.Name, "", call.Args)
	startedAt := vs.ds.svc.now()

	ch := make(chan map[string]any, 1)
	vs.clientCallsMu.Lock()
	vs.clientCalls[call.ID] = ch
	vs.clientCallsMu.Unlock()
	defer func() {
		vs.clientCallsMu.Lock()
		delete(vs.clientCalls, call.ID)
		vs.clientCallsMu.Unlock()
	}()

	vs.emitClientJSON(map[string]any{
		"type":      "tool.call",
		"callId":    call.ID,
		"name":      call.Name,
		"arguments": call.Args,
	})

	timer := time.NewTimer(voiceToolTimeout)
	defer timer.Stop()

	var output map[string]any
	select {
	case res := <-ch:
		output = res
	case <-timer.C:
		output = map[string]any{"error": fmt.Sprintf("client tool %q timed out", call.Name)}
	case <-ctx.Done():
		output = map[string]any{"error": "voice tool canceled"}
	}
	finishedAt := vs.ds.svc.now()
	toolOK := output["error"] == nil
	_ = vs.persistVoiceToolResult(storedID, call.Name, "", encodeVoiceJSON(output), toolOK, startedAt, finishedAt)
	_ = vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     output,
	})
}

func decodeToolOutput(raw string, ok bool) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err == nil && m != nil {
		if !ok {
			m["ok"] = false
		}
		return m
	}
	return map[string]any{"ok": ok, "result": raw}
}

// watchThreadAndHub listens to database changelog ticks and voiceHub control
// events while the session is open, surfacing newly created pending approvals,
// pending interactions, finished background jobs, and proactive prompts.
func (vs *voiceSession) watchThreadAndHub() {
	defer vs.wg.Done()
	sigCh := vs.ds.WatchSignal(vs.sessionCtx)
	var hubCh <-chan substrate.VoiceControlEvent
	var hubCancel func()
	if vs.ds.svc.voiceHub != nil {
		hubCh, hubCancel = vs.ds.svc.voiceHub.subscribe(vs.ds.scope.Repository, actorID(vs.personActor))
		defer hubCancel()
	}

	// Initial scan at session open so already-pending approvals are ready.
	vs.scanThreadAttentionItems(vs.sessionCtx)

	for {
		select {
		case <-vs.sessionCtx.Done():
			return
		case _, ok := <-sigCh:
			if !ok {
				sigCh = nil
				continue
			}
			vs.scanThreadAttentionItems(vs.sessionCtx)
		case ev, ok := <-hubCh:
			if !ok {
				hubCh = nil
				continue
			}
			vs.handleControlHubEvent(ev)
		}
	}
}

func (vs *voiceSession) handleControlHubEvent(ev substrate.VoiceControlEvent) {
	if ev.ThreadID == vs.threadID {
		vs.scanThreadAttentionItems(vs.sessionCtx)
		return
	}
	if !vs.ag.Voice.Proactive {
		return
	}
	switch ev.Type {
	case "approval.pending", "interaction.pending":
		if vs.alreadyNotified(ev.Type + ":" + ev.ID) {
			return
		}
		vs.gate.upsert(pendingVoiceItem{
			kind:    ev.Kind,
			id:      ev.ID,
			version: ev.Version,
			tool:    ev.Tool,
			summary: ev.Summary,
		})
		vs.emitClientJSON(map[string]any{
			"type":     ev.Type,
			"kind":     ev.Kind,
			"id":       ev.ID,
			"version":  ev.Version,
			"threadId": ev.ThreadID,
			"tool":     ev.Tool,
			"summary":  ev.Summary,
		})
		vs.gate.markAnnounced(ev.ID)
		_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
			"[System alert from another thread %s: %s (id %s). Inform the owner concisely and ask whether to approve or deny.]",
			ev.ThreadID, ev.Summary, ev.ID,
		))
	case "proactive.prompt", "job.completed":
		key := ev.Type + ":" + ev.ID + ":" + ev.ThreadID
		if vs.alreadyNotified(key) {
			return
		}
		vs.emitClientJSON(map[string]any{
			"type":     ev.Type,
			"id":       ev.ID,
			"threadId": ev.ThreadID,
			"summary":  ev.Summary,
		})
		_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
			"[System proactive update: %s. Mention this concisely when appropriate.]",
			ev.Summary,
		))
	}
}

func (vs *voiceSession) scanThreadAttentionItems(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	threadPath := vocabulary.RecordPath(typeThread, vs.threadID)
	pendingIDs := map[string]bool{}
	maps.Copy(pendingIDs, vs.scanPendingKind(ctx, vocabulary.KindLLMApproval, threadPath, "approval.pending"))
	maps.Copy(pendingIDs, vs.scanPendingKind(ctx, vocabulary.KindLLMInteraction, threadPath, "interaction.pending"))
	vs.reconcileResolvedGateItems(ctx, pendingIDs)
	vs.scanCompletedJobs(ctx)
}

func (vs *voiceSession) reconcileResolvedGateItems(ctx context.Context, pendingIDs map[string]bool) {
	for _, it := range vs.gate.list() {
		if pendingIDs[it.id] {
			continue
		}
		row, err := vs.ds.loadRowDB(ctx, eref{Kind: it.kind, ID: it.id})
		if err != nil {
			continue
		}
		state := ""
		approvedVia := ""
		switch {
		case row == nil || row.DeletedAt != nil:
			state = "canceled"
		case it.kind == vocabulary.KindLLMApproval:
			state = row.States[propApprovalState]
			approvedVia, _ = row.Props["approvedVia"].(string)
		default:
			state = row.States["state"]
			if state == "" {
				state, _ = row.Props["state"].(string)
			}
		}
		if state == "pending" {
			continue
		}
		if state == "" {
			state = "resolved"
		}
		vs.gate.remove(it.id)
		if approvedVia != "voice" && !vs.alreadyNotified("resolved:"+it.id) {
			vs.emitClientJSON(map[string]any{
				"type": "approval.resolved",
				"kind": it.kind,
				"id":   it.id,
				"via":  "ui",
				"to":   state,
			})
			_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
				"[System update: %s %s has been %s by the owner via UI.]",
				it.kind, it.id, state,
			))
		}
	}
}

func (vs *voiceSession) scanPendingKind(ctx context.Context, kind, threadPath, evType string) map[string]bool {
	seenIDs := map[string]bool{}
	rows, err := vs.ds.db.QueryContext(ctx, `
		SELECT id, version, props FROM records
		 WHERE kind = $1 AND deleted_at IS NULL
		   AND states->>'state' = 'pending'
		   AND props->'thread'->>'ref' = $2
		 ORDER BY created_at, id`,
		kind, threadPath)
	if err != nil {
		return seenIDs
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id string
		var version int64
		var raw []byte
		if err := rows.Scan(&id, &version, &raw); err != nil {
			continue
		}
		seenIDs[id] = true
		var props map[string]any
		_ = json.Unmarshal(raw, &props)
		tool, _ := props["tool"].(string)
		summary := formatApprovalSummary(&substrate.Record{ID: id, Kind: kind, Version: version, Properties: props})
		if kind == vocabulary.KindLLMInteraction {
			qs := objectRows(props["questions"])
			if len(qs) > 0 {
				if p, _ := qs[0]["prompt"].(string); p != "" {
					summary = p
				}
			}
		}
		key := fmt.Sprintf("pending:%s:%s:%d", kind, id, version)
		if vs.alreadyNotified(key) {
			vs.gate.upsert(pendingVoiceItem{kind: kind, id: id, version: version, tool: tool, summary: summary, announced: true})
			continue
		}
		vs.gate.upsert(pendingVoiceItem{kind: kind, id: id, version: version, tool: tool, summary: summary})
		vs.emitClientJSON(map[string]any{
			"type":     evType,
			"kind":     kind,
			"id":       id,
			"version":  version,
			"threadId": vs.threadID,
			"tool":     tool,
			"summary":  summary,
		})
		vs.gate.markAnnounced(id)
		if kind == vocabulary.KindLLMApproval {
			_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
				"[System approval request %s: %s. Briefly read this request aloud to the owner and ask for an explicit yes to approve or no to deny.]",
				id, summary,
			))
		} else {
			_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
				"[System question %s: %s. Ask the owner concisely.]",
				id, summary,
			))
		}
	}
	if rerr := rows.Err(); rerr != nil {
		return seenIDs
	}
	return seenIDs
}

func (vs *voiceSession) scanCompletedJobs(ctx context.Context) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, vs.ds.db, b, "e", vs.threadID)
	if err != nil {
		return
	}
	rows, err := vs.ds.db.QueryContext(ctx, `
  SELECT e.id, e.props->>'name', e.props->'job'->>'state'
    FROM records e
   WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
     AND e.props->'job'->>'state' IN ('completed', 'failed', 'canceled')
   ORDER BY e.created_at, e.id`, b.args...)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id, name, state string
		if err := rows.Scan(&id, &name, &state); err != nil {
			continue
		}
		key := "job:" + id + ":" + state
		if vs.alreadyNotified(key) {
			continue
		}
		vs.emitClientJSON(map[string]any{
			"type":     "job.completed",
			"id":       id,
			"threadId": vs.threadID,
			"tool":     name,
			"status":   state,
		})
		_ = vs.sendUpstreamSystemNote(fmt.Sprintf(
			"[System update: background task %s (%s) finished with state %s.]",
			name, id, state,
		))
	}
	if rerr := rows.Err(); rerr != nil {
		return
	}
}
