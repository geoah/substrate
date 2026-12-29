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
	// The same id follows a direct call through progress, cancellation,
	// the client round trip and both rows of the saved transcript.
	call.ID = ensureVoiceCallID(call)
	ctx, cancel := context.WithCancel(vs.sessionCtx)
	vs.clientCallsMu.Lock()
	if vs.toolCancels[call.ID] != nil {
		vs.clientCallsMu.Unlock()
		cancel()
		return
	}
	vs.toolCancels[call.ID] = cancel
	vs.clientCallsMu.Unlock()

	vs.wg.Add(1)
	go func() {
		defer vs.wg.Done()
		defer cancel()
		defer func() {
			vs.clientCallsMu.Lock()
			delete(vs.toolCancels, call.ID)
			vs.clientCallsMu.Unlock()
		}()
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
		var out map[string]any
		switch {
		case call.Name == "ask_moss" && vs.vcfg.mode == vocabulary.AgentVoiceModeDualBrain:
			out = vs.runAskMoss(ctx, call)
		case call.Name == "query", call.Name == "neighborhood", call.Name == "list_pending_approvals", vs.hasClientTool(call.Name):
			out = vs.runDirectVoiceTool(ctx, call)
		default:
			out = map[string]any{"error": fmt.Sprintf("unknown tool %q", call.Name)}
		}
		if err := vs.sendUpstreamToolResponse(ctx, live.ToolResponse{
			CallID: call.ID, Name: call.Name, Scheduling: live.ScheduleWhenIdle, Output: out,
		}); err != nil && ctx.Err() == nil {
			vs.emitClientJSON(map[string]any{"type": "error", "fatal": true, "message": "Could not deliver the tool result to the voice session."})
			vs.cancelSession()
		}
	}()
}

// callId groups a handoff. toolCallId identifies one actual invocation,
// including two concurrent uses of the same tool inside that handoff.
// Raw arguments and results stay in the ordinary thread. The status feed
// carries the call's line, which shows only what its tool places.
func (vs *voiceSession) emitToolProgress(parent string, ev substrate.AgentEvent) {
	frame := map[string]any{
		"type": "moss.progress", "threadId": vs.threadID, "callId": parent,
		"toolCallId": ev.ID, "tool": ev.Tool, "state": "started",
	}
	if ev.Callable != "" {
		frame["callable"] = ev.Callable
	}
	if ev.Line != nil {
		frame["line"] = ev.Line
	}
	switch ev.Kind {
	case substrate.AgentEventToolStarted:
	case substrate.AgentEventToolFinished:
		frame["state"] = "finished"
		frame["ok"] = ev.OK != nil && *ev.OK
	default:
		return
	}
	vs.emitClientJSON(frame)
}

func (vs *voiceSession) runAskMoss(ctx context.Context, call live.ToolCall) map[string]any {
	task, _ := call.Args["task"].(string)
	if strings.TrimSpace(task) == "" {
		task, _ = call.Args["prompt"].(string)
	}
	if strings.TrimSpace(task) == "" {
		return map[string]any{"error": "ask_moss requires a non-empty task description"}
	}

	summary, _ := call.Args["summary"].(string)
	// Only the public summary belongs on a device display. The full
	// handoff can contain private context and instructions for Moss.
	summary = summarizeShort(summary, 120)
	if summary == "" {
		summary = "Working on your request"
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
		if ctx.Err() == nil {
			vs.emitToolProgress(call.ID, ev)
		}
	}

	res, err := vs.ds.ContinueAgentTurn(ctx, vs.callerActor, vs.threadID, emit)
	if errors.Is(err, substrate.ErrNothingToContinue) {
		res, err = vs.ds.ChatAgent(ctx, vs.callerActor, vs.ag.Identity(), substrate.ChatInput{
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
	var failure *substrate.AgentFailure
	continues := errors.As(err, &failure) && failure.Continues
	if res != nil {
		status, continues = res.Status, res.Continues
		out["reply"] = res.Reply
		if res.Reason != "" {
			out["reason"] = res.Reason
		}
	}
	switch {
	case continues:
		status = threadRunning
		out["reason"] = "The work is not finished. It goes on by itself in this chat, which will show the answer."
	case err != nil:
		status = threadError
		out["error"] = err.Error()
	}
	out["status"] = status
	vs.emitClientJSON(map[string]any{
		"type":     "moss.done",
		"threadId": vs.threadID,
		"callId":   call.ID,
		"status":   status,
	})

	return out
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
	if vs.onBehalfOf != "" {
		txCtx = substrate.WithOnBehalfOf(txCtx, vs.onBehalfOf)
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

var errVoiceToolReview = errors.New("this thread requires review in chat")

func (vs *voiceSession) persistVoiceToolStart(callID, name, callable, arguments string, line substrate.ToolLine) error {
	callObj := map[string]any{
		"id":        callID,
		"name":      name,
		"arguments": arguments,
		"line":      lineProps(line),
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
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return substrate.ErrNotFound
		}
		// Fast voice reads and device actions bypass the main loop.
		// Where review is due, roll back this start and use the ordinary
		// chat path. Keep the person's pending decisions accessible.
		read := name == "query" || name == "neighborhood"
		if name != "list_pending_approvals" && needsReview(propString(row, "autonomy"), read, false) {
			return errVoiceToolReview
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

// voiceLine is how a call of the voice session's own tools reads: the two host
// functions as in a chat, a tool of the device plainly.
func (vs *voiceSession) voiceLine(name, callable, arguments string) substrate.ToolLine {
	call := vocabulary.LineCall{Name: name, Callable: callable, Arguments: arguments}
	switch name {
	case "query", "neighborhood":
		if fn, err := vs.ds.registry().ResolveFunction(vocabulary.PackageCore + "/" + name); err == nil {
			return functionLine(fn, call, vs.ds.kindLabel)
		}
	case "list_pending_approvals":
		return approvalsLine()
	default:
		call.Input = vs.clientTools[name].Parameters
	}
	return vocabulary.PlainLine(call)
}

// All short tools, including device tools, follow exactly one lifecycle.
// Never start an unrecorded action or report success for an unsaved result.
func (vs *voiceSession) runDirectVoiceTool(ctx context.Context, call live.ToolCall) map[string]any {
	var callable string
	switch call.Name {
	case "query":
		callable = vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionQuery)
		if call.Args["id"] == nil && !argSet(call.Args["aggregate"]) && call.Args["count"] != true {
			if n, ok := anyFloat(call.Args["first"]); !ok || n > 5 || n <= 0 {
				args := map[string]any{}
				maps.Copy(args, call.Args)
				args["first"] = 5
				call.Args = args
			}
		}
	case "neighborhood":
		callable = vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionNeighborhood)
	}

	arguments := "{}"
	if len(call.Args) > 0 {
		arguments = encodeVoiceJSON(call.Args)
	}
	line := vs.voiceLine(call.Name, callable, arguments)
	ev := substrate.AgentEvent{Kind: substrate.AgentEventToolStarted, ID: call.ID, Tool: call.Name, Callable: callable, Line: &line}
	vs.emitToolProgress(call.ID, ev)
	ok := false
	defer func() {
		ev.Kind = substrate.AgentEventToolFinished
		ev.OK = &ok
		vs.emitToolProgress(call.ID, ev)
	}()
	if err := vs.persistVoiceToolStart(call.ID, call.Name, callable, arguments, line); err != nil {
		if errors.Is(err, errVoiceToolReview) {
			return map[string]any{"error": "This chat requires tool review. The tool did not run. Use ask_moss if available or continue in chat."}
		}
		return map[string]any{"error": "Could not save the tool request. The tool did not run."}
	}
	start := vs.ds.svc.now()
	toolCtx, cancel := context.WithTimeout(ctx, voiceToolTimeout)
	defer cancel()
	var raw string
	if toolCtx.Err() == nil {
		switch call.Name {
		case "query":
			raw, ok, _ = vs.ds.runQueryTool(toolCtx, vs.readScope, call.Args)
		case "neighborhood":
			raw, ok, _ = vs.ds.runNeighborhoodTool(toolCtx, vs.readScope, call.Args)
		case "list_pending_approvals":
			raw, ok = encodeVoiceJSON(vs.listPendingApprovals(toolCtx)), true
		default:
			output := vs.runClientTool(toolCtx, call)
			raw, ok = encodeVoiceJSON(output), output["error"] == nil
		}
	}
	if errors.Is(toolCtx.Err(), context.DeadlineExceeded) {
		raw, ok = toolError("voice tool timed out"), false
	} else if toolCtx.Err() != nil {
		raw, ok = toolError("voice tool canceled"), false
	}
	if err := vs.persistVoiceToolResult(call.ID, call.Name, callable, raw, ok, start, vs.ds.svc.now()); err != nil {
		ok = false
		return map[string]any{"error": "The tool ran but its result could not be saved. Do not retry automatically."}
	}
	return decodeToolOutput(raw, ok)
}

func (vs *voiceSession) listPendingApprovals(ctx context.Context) map[string]any {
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
	return map[string]any{"pending": list}
}

func (vs *voiceSession) runClientTool(ctx context.Context, call live.ToolCall) map[string]any {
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

	select {
	case res := <-ch:
		return res
	case <-ctx.Done():
		return nil
	}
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
		sub := voiceControlSubscriber{
			callerActorID: actorID(vs.callerActor),
			personActorID: actorID(vs.onBehalfOf),
			isApp:         substrate.IsAppActor(vs.callerActor),
			isAdmin:       vs.isAdmin,
		}
		hubCh, hubCancel = vs.ds.svc.voiceHub.subscribe(vs.ds.scope.Repository, sub)
		defer hubCancel()
	}

	// Initial scan at session open so already-pending approvals are ready.
	vs.scanThreadAttentionItems(vs.sessionCtx)

	for {
		select {
		case <-vs.sessionCtx.Done():
			return
		case <-vs.gate.repeat:
			for _, item := range vs.gate.list() {
				if item.repeat {
					vs.announceRequest(item)
				}
			}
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
	if !vs.vcfg.proactive {
		return
	}
	if !vs.ds.canObserveVoiceControlEvent(vs.sessionCtx, vs.callerActor, substrate.IsAppActor(vs.callerActor), vs.isAdmin, ev) {
		return
	}
	// A different thread can invite the owner to switch. Its private
	// contents and approval targets never enter the current conversation.
	var summary string
	switch ev.Type {
	case "approval.pending":
		summary = "Another conversation needs your approval."
	case "interaction.pending":
		summary = "Another conversation has a question for you."
	case "proactive.prompt", "job.completed":
		summary = "Another conversation has an update."
	default:
		return
	}
	if vs.alreadyNotified(ev.Type + ":" + ev.ID + ":" + ev.ThreadID) {
		return
	}
	vs.emitClientJSON(map[string]any{
		"type": "proactive.prompt", "id": ev.ID, "threadId": ev.ThreadID, "summary": summary,
	})
	vs.announceUpdate(summary)
}

func (vs *voiceSession) announceUpdate(summary string) {
	if !vs.proactiveSpeech.Load() {
		return
	}
	_ = vs.sendUpstreamSystemNote("[System update: " + summary + " Mention it briefly. Do not ask for a decision or take action.]")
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
			if !it.told {
				continue
			}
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
		SELECT id, version, props, created_at FROM records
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
		var created time.Time
		if err := rows.Scan(&id, &version, &raw, &created); err != nil {
			continue
		}
		seenIDs[id] = true
		var props map[string]any
		_ = json.Unmarshal(raw, &props)
		tool, _ := props["tool"].(string)
		summary, card := describeApproval(props)
		if kind == vocabulary.KindLLMInteraction {
			card = false
			qs := objectRows(props["questions"])
			if len(qs) > 0 {
				if p, _ := qs[0]["prompt"].(string); p != "" {
					summary = p
				}
			}
		}
		key := fmt.Sprintf("pending:%s:%s:%d", kind, id, version)
		if vs.alreadyNotified(key) {
			continue
		}
		item := pendingVoiceItem{kind: kind, id: id, version: version, tool: tool, summary: summary, card: card}
		vs.gate.upsert(item)
		vs.emitClientJSON(map[string]any{
			"type":     evType,
			"kind":     kind,
			"id":       id,
			"version":  version,
			"threadId": vs.threadID,
			"tool":     tool,
			"summary":  summary,
		})
		// Reopening a thread must not solicit a decision from an old
		// request. It remains visible and actionable in the thread.
		if created.Before(vs.startedAt) {
			continue
		}
		vs.announceRequest(item)
	}
	if rerr := rows.Err(); rerr != nil {
		return seenIDs
	}
	return seenIDs
}

func (vs *voiceSession) announceRequest(item pendingVoiceItem) {
	note := "[System question %s: %s. Ask the owner concisely.]"
	if item.kind == vocabulary.KindLLMApproval {
		if item.card {
			note = "[System approval request %s: %s Direct the owner to the card. Do not ask for spoken approval.]"
		} else {
			note = "[System approval request %s: %s. Tell the owner who or what it goes to and what it says, leave nothing out, and ask for an explicit yes to approve or no to deny.]"
		}
	}
	if err := vs.sendUpstreamSystemNote(fmt.Sprintf(note, item.id, item.summary)); err == nil {
		vs.gate.tell(item)
	}
}

func (vs *voiceSession) scanCompletedJobs(ctx context.Context) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, vs.ds.db, b, "e", vs.threadID)
	if err != nil {
		return
	}
	rows, err := vs.ds.db.QueryContext(ctx, `
  SELECT e.id, e.props->>'name', e.props->'job'->>'state', e.props->'job'->>'finishedAt'
    FROM records e
   WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
     AND e.updated_at >= `+b.arg(vs.startedAt)+`
     AND e.props->'job'->>'state' IN ('completed', 'failed', 'canceled')
   ORDER BY e.created_at, e.id`, b.args...)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id, name, state, finishedAt string
		if err := rows.Scan(&id, &name, &state, &finishedAt); err != nil {
			continue
		}
		// A later edit to the message can advance updated_at long after
		// the actual job ended. Only announce completions in this session.
		finished, err := time.Parse(time.RFC3339Nano, finishedAt)
		if err != nil || finished.Before(vs.startedAt) {
			continue
		}
		key := "job:" + id + ":" + state
		if vs.alreadyNotified(key) {
			continue
		}
		summary := "A background task was canceled."
		switch state {
		case jobCompleted:
			summary = "A background task finished."
		case jobFailed:
			summary = "A background task failed."
		}
		vs.emitClientJSON(map[string]any{
			"type":     "job.completed",
			"summary":  summary,
			"id":       id,
			"threadId": vs.threadID,
			"tool":     name,
			"status":   state,
		})
		vs.announceUpdate(summary)
	}
	if rerr := rows.Err(); rerr != nil {
		return
	}
}
