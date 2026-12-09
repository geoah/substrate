package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const voiceToolTimeout = 15 * time.Second

func (vs *voiceSession) dispatchLiveToolCall(call live.ToolCall) {
	switch call.Name {
	case "ask_moss":
		vs.wg.Add(1)
		go func() {
			defer vs.wg.Done()
			vs.runAskMoss(call)
		}()
	case "query":
		vs.wg.Add(1)
		go func() {
			defer vs.wg.Done()
			vs.runLiveQuery(call)
		}()
	case "neighborhood":
		vs.wg.Add(1)
		go func() {
			defer vs.wg.Done()
			vs.runLiveNeighborhood(call)
		}()
	case "list_pending_approvals":
		vs.wg.Add(1)
		go func() {
			defer vs.wg.Done()
			vs.runListPendingApprovals(call)
		}()
	default:
		if vs.hasClientTool(call.Name) {
			vs.wg.Add(1)
			go func() {
				defer vs.wg.Done()
				vs.runClientTool(call)
			}()
			return
		}
		_ = vs.sendUpstreamToolResponse(live.ToolResponse{
			CallID:     call.ID,
			Name:       call.Name,
			Scheduling: live.ScheduleWhenIdle,
			Output:     map[string]any{"error": fmt.Sprintf("unknown tool %q", call.Name)},
		})
	}
}

func (vs *voiceSession) runAskMoss(call live.ToolCall) {
	task, _ := call.Args["task"].(string)
	if strings.TrimSpace(task) == "" {
		task, _ = call.Args["prompt"].(string)
	}
	if strings.TrimSpace(task) == "" {
		_ = vs.sendUpstreamToolResponse(live.ToolResponse{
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

	// Ensure ask_moss uses a fresh context derived from the voice session
	// while carrying the person's identity and timezone.
	ctx := vs.sessionCtx
	res, err := vs.ds.ChatAgent(ctx, vs.personActor, vs.ag.Identity(), substrate.ChatInput{
		Thread:    vs.threadID,
		Message:   task,
		MessageID: "voice-" + msgID,
		Timezone:  vs.timezone,
	}, func(ev substrate.AgentEvent) {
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
	})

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

	_ = vs.sendUpstreamToolResponse(live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     out,
	})
}

func (vs *voiceSession) runLiveQuery(call live.ToolCall) {
	ctx, cancel := context.WithTimeout(vs.sessionCtx, voiceToolTimeout)
	defer cancel()
	raw, ok, _ := vs.ds.runQueryTool(ctx, vs.readScope, call.Args)
	_ = vs.sendUpstreamToolResponse(live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     decodeToolOutput(raw, ok),
	})
}

func (vs *voiceSession) runLiveNeighborhood(call live.ToolCall) {
	ctx, cancel := context.WithTimeout(vs.sessionCtx, voiceToolTimeout)
	defer cancel()
	raw, ok, _ := vs.ds.runNeighborhoodTool(ctx, vs.readScope, call.Args)
	_ = vs.sendUpstreamToolResponse(live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     decodeToolOutput(raw, ok),
	})
}

func (vs *voiceSession) runListPendingApprovals(call live.ToolCall) {
	vs.scanThreadAttentionItems(vs.sessionCtx)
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
	_ = vs.sendUpstreamToolResponse(live.ToolResponse{
		CallID:     call.ID,
		Name:       call.Name,
		Scheduling: live.ScheduleWhenIdle,
		Output:     map[string]any{"pending": list},
	})
}

func (vs *voiceSession) runClientTool(call live.ToolCall) {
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
	case <-vs.sessionCtx.Done():
		output = map[string]any{"error": "voice session closed"}
	}
	_ = vs.sendUpstreamToolResponse(live.ToolResponse{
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
		hubCh, hubCancel = vs.ds.svc.voiceHub.subscribe(vs.ds.scope.Repository)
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
	vs.scanPendingKind(ctx, vocabulary.KindLLMApproval, threadPath, "approval.pending")
	vs.scanPendingKind(ctx, vocabulary.KindLLMInteraction, threadPath, "interaction.pending")
	vs.scanCompletedJobs(ctx)
}

func (vs *voiceSession) scanPendingKind(ctx context.Context, kind, threadPath, evType string) {
	rows, err := vs.ds.db.QueryContext(ctx, `
		SELECT id, version, props FROM records
		 WHERE kind = $1 AND deleted_at IS NULL
		   AND states->>'state' = 'pending'
		   AND props->'thread'->>'ref' = $2
		 ORDER BY created_at, id`,
		kind, threadPath)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id string
		var version int64
		var raw []byte
		if err := rows.Scan(&id, &version, &raw); err != nil {
			continue
		}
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
		return
	}
}

func (vs *voiceSession) scanCompletedJobs(ctx context.Context) {
	threadPath := vocabulary.RecordPath(typeThread, vs.threadID)
	rows, err := vs.ds.db.QueryContext(ctx, `
		SELECT id, props->>'name', props->'job'->>'state'
		  FROM records
		 WHERE kind = $1 AND deleted_at IS NULL
		   AND props->'thread'->>'ref' = $2
		   AND props->'job'->>'state' IN ('completed', 'failed', 'canceled')
		 ORDER BY created_at, id`,
		typeMessage, threadPath)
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
