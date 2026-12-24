package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Allocate the implicit alias last. Existing offers keep their names and
// a model without tools never receives its first tool implicitly.
func (l *agentLoop) addThreadTask() {
	if len(l.byName) == 0 || l.in.mode == agentModeJudge {
		return
	}
	taken := make(map[string]bool, len(l.byName))
	for name, tool := range l.byName {
		if tool.builtin == vocabulary.AgentToolThreadTask {
			return
		}
		taken[name] = true
	}
	fn, err := l.ds.registry().ResolveFunction(vocabulary.HostFunctionThreadTask)
	if err != nil || !fn.IsHost() {
		return
	}
	name := uniqueModelToolName(vocabulary.AgentToolThreadTask, taken)
	l.byName[name] = agentTool{fn: fn, builtin: vocabulary.AgentToolThreadTask}
	l.defs = slices.Insert(l.defs, len(l.ag.Tools), llm.Tool{Name: name, Description: fn.Description, Parameters: fn.Input})
}

func (l *agentLoop) dispatchThreadTask(ctx context.Context, fn *vocabulary.Function, args map[string]any) (string, bool) {
	if err := vocabulary.CheckValue(fn.Input, args); err != nil {
		return toolError(err.Error()), false
	}
	if l.threadID == "" {
		return toolError("a task needs a conversation"), false
	}
	if err := l.ds.heldReads(ctx, vocabulary.KindLLMTask, vocabulary.KindLLMArtifact); err != nil {
		return toolError(err.Error()), false
	}
	op, _ := args["op"].(string)
	if _, ok := args["steps"]; ok && op != "plan" {
		return toolError("steps belong to a plan"), false
	}
	if op == "skill" {
		id, _ := args["name"].(string)
		return l.readSkill(ctx, id)
	}
	if op == "list" {
		out, err := l.threadTasks(ctx)
		if err != nil {
			return toolError(err.Error()), false
		}
		return l.capToolResult(toolJSON(map[string]any{"tasks": out})), true
	}
	if op != "save" && op != "plan" {
		return toolError("choose list, plan, save or skill"), false
	}
	name, _ := args["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 96 {
		return toolError("give the task a name of 1 to 96 bytes"), false
	}
	wasOpen := false
	for k, v := range args {
		if k == "steps" {
			continue
		}
		if s, ok := v.(string); !ok || len(s) > 4096 || strings.ContainsRune(s, 0) {
			return toolError("task fields must be text of at most 4096 bytes"), false
		}
	}
	// A plan and a free-form checkpoint can share a name. Neither may
	// overwrite the other or a workspace receipt.
	operation := vocabulary.AgentToolThreadTask
	if op == "plan" {
		operation = "plan"
	}
	key, _ := json.Marshal([]string{operation, l.threadID, l.ag.Identity(), name})
	id := fmt.Sprintf("%x", sha256.Sum256(key))
	props := map[string]any{
		"thread": l.threadID, "agent": l.ag.Identity(), "name": name, "operation": operation,
	}
	if goal, ok := args["goal"].(string); ok {
		if op == "plan" && strings.TrimSpace(goal) == "" {
			return toolError("give the task a goal"), false
		}
		props["goal"] = goal
	}
	if op == "plan" {
		phase, err := threadPlanPhase(args)
		if err != nil {
			return toolError(err.Error()), false
		}
		props["steps"], props["phase"] = args["steps"], phase
	} else if v, ok := args["phase"]; ok {
		props["phase"] = v
	}
	for _, k := range planRemarks {
		// A plan is one snapshot: what it no longer says is cleared.
		if v, ok := args[k]; ok || op == "plan" {
			props[k] = v
		}
	}
	err := l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		old, err := t.loadRow(eref{Kind: vocabulary.KindLLMTask, ID: id}, false)
		if err != nil {
			return err
		}
		// A tool result can suggest different steps but cannot silently
		// retarget an existing plan. Keep the original for inspection.
		if old != nil && old.DeletedAt == nil && op == "plan" {
			if goal, ok := props["goal"].(string); ok && goal != propString(old, "goal") {
				return errors.New("a plan keeps its original goal. Leave goal out to go on with the same request. " +
					"Use another plan name for a different request. If the goal was wrong, cancel this plan first and then use another name")
			}
		}
		wasOpen = old != nil && old.DeletedAt == nil && openPhase(propString(old, "phase"))
		if old == nil || old.DeletedAt != nil {
			goal, _ := props["goal"].(string)
			if strings.TrimSpace(goal) == "" {
				return errors.New("a new task needs a goal. To update a plan use op plan with the same name and all steps")
			}
			if props["phase"] == nil {
				props["phase"] = "active"
			}
		}
		// A write of the values a row holds leaves the row's own time as it
		// was, and a plan saved as it stands was saved all the same (openPlan).
		// A repository whose upgrade has not declared the property keeps none.
		ty, err := t.resolveType(vocabulary.KindLLMTask)
		if err != nil {
			return err
		}
		if ty.Props["savedAt"] != nil {
			props["savedAt"] = nowUTC().Format(time.RFC3339Nano)
		}
		if output, _ := args["artifact"].(string); output != "" {
			aid, err := newID()
			if err != nil {
				return err
			}
			if err := t.putTaskArtifact(aid, id, vocabulary.AgentToolThreadTask, output, output, false, nil); err != nil {
				return err
			}
			props["result"] = aid
		}
		_, err = t.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: id, Properties: props})
		return err
	})
	if err != nil {
		return toolError(err.Error()), false
	}
	saved := map[string]any{"saved": name, "id": id}
	// A save that only moves an open plan along says nothing of the others.
	if op == "plan" && (!wasOpen || !openPhase(props["phase"])) {
		if others := l.otherPlans(ctx, name); len(others) > 0 {
			saved["unfinished"], saved["note"] = others, unfinishedPlans
		}
	}
	return toolJSON(saved), true
}

const unfinishedPlans = "These other plans of this conversation are still open. Leave one that has work left or waits for somebody. " +
	"Close one whose work is over or that another plan replaced: save it under its own name with all its steps (op list shows them) " +
	"and phase " + threadTaskCanceled + ", or with every step done or skipped."

// otherPlans names the thread's unfinished plans beside name. A plan the
// agent leaves for another one would otherwise stay open before its person.
func (l *agentLoop) otherPlans(ctx context.Context, name string) []string {
	tasks, err := l.threadTasks(ctx)
	if err != nil {
		// The save has landed, and its answer says so all the same.
		l.ds.svc.log.Warn("substrate: the other plans of a conversation were not read", "thread", l.threadID, "error", err)
	}
	var others []string
	for _, task := range tasks {
		if other, _ := task["name"].(string); other != name && task["operation"] == "plan" && openPhase(task["phase"]) {
			others = append(others, other)
		}
	}
	return others
}

// openPhase reports whether a plan in this phase is unfinished.
func openPhase(phase any) bool { return phase == "active" || phase == "blocked" }

const threadTaskCanceled = "cancelled" //nolint:misspell // Spelling in the existing threadtask phase enum.

// A plan replaces its ordered steps as a single snapshot. Only cancellation
// is independent of their statuses. Several helpers may work in parallel.
func threadPlanPhase(args map[string]any) (string, error) {
	if _, ok := args["artifact"]; ok {
		return "", errors.New("use save for an artifact")
	}
	steps, _ := args["steps"].([]any)
	if len(steps) < 1 || len(steps) > 20 {
		return "", errors.New("send all 1 to 20 plan steps. When a plan outgrows them, fold finished steps into one")
	}
	var working, blocked, outstanding bool
	for i, raw := range steps {
		step, _ := raw.(map[string]any)
		if step["label"] == nil || step["status"] == nil {
			return "", fmt.Errorf("step %d needs a label and status", i+1)
		}
		for field, value := range step {
			var limit int
			switch field {
			case "label":
				limit = 200
			case "status", "owner":
				limit = 96
			case "detail", "evidence":
				limit = 512
			default:
				return "", fmt.Errorf("unknown field %q in step %d", field, i+1)
			}
			s, ok := value.(string)
			if !ok || strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) || len(s) > limit {
				return "", fmt.Errorf("step %d %s must be non-empty text of at most %d bytes", i+1, field, limit)
			}
		}
		switch step["status"] {
		case "pending", "waiting":
			outstanding = true
		case "working":
			working = true
		case "blocked":
			blocked = true
		case "done", "skipped":
		default:
			return "", fmt.Errorf("unknown status in step %d", i+1)
		}
	}
	if data, err := json.Marshal(steps); err != nil || len(data) > 8192 {
		return "", errors.New("keep plan steps within 8192 bytes. Shorten them or fold finished steps into one")
	}
	phase := "active"
	switch {
	case args["phase"] == threadTaskCanceled:
		return threadTaskCanceled, nil
	case blocked && !working:
		phase = "blocked"
	case !working && !blocked && !outstanding:
		phase = "completed"
	}
	if supplied, ok := args["phase"]; ok && supplied != phase {
		return "", fmt.Errorf("omit phase, the steps indicate %s", phase)
	}
	return phase, nil
}

// The thread and agent come from the invocation, never the model. The
// bounded list can reconstruct a plan after compaction or a restart.
func (l *agentLoop) threadTasks(ctx context.Context) ([]map[string]any, error) {
	b := &builder{}
	thread, err := threadRecordsWhere(ctx, l.ds.db, b, "t", []string{vocabulary.KindLLMTask}, l.threadID)
	if err != nil {
		return nil, err
	}
	agent := b.arg(vocabulary.RecordPath(kindAgent, l.ag.Identity()))
	task := b.arg(vocabulary.KindLLMTask)
	artifact := b.arg(vocabulary.KindLLMArtifact)
	rows, err := l.ds.db.QueryContext(ctx, `
		SELECT t.id,t.props,a.props->>'output',a.props->>'truncated',a.props->>'exitCode' FROM records t
		LEFT JOIN records a ON a.kind = `+artifact+` AND a.deleted_at IS NULL
			AND a.id = substr(t.props->'result'->>'ref', length(`+artifact+`) + 2)
			AND t.props->'result'->>'ref' = a.kind || '/' || a.id
			AND a.props->'task'->>'ref' = t.kind || '/' || t.id
		WHERE t.kind = `+task+` AND t.deleted_at IS NULL AND `+thread+`
			AND t.props->'agent'->>'ref' = `+agent+`
		ORDER BY CASE WHEN t.props->>'operation' = 'plan' AND t.props->>'phase' IN ('active', 'blocked')
			THEN 0 ELSE 1 END, t.updated_at DESC, t.id LIMIT 20`, b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []map[string]any{}
	for rows.Next() {
		var id string
		var raw []byte
		var output *string
		var truncated *bool
		var exit *int
		if err := rows.Scan(&id, &raw, &output, &truncated, &exit); err != nil {
			return nil, err
		}
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		delete(p, "agent")
		delete(p, "thread")
		p["id"] = id
		if p["phase"] == "checking" || p["phase"] == "interrupted" {
			delete(p, "result")
			out = append(out, p)
			continue
		}
		if output != nil {
			p["artifact"] = *output
		}
		if truncated != nil {
			p["truncated"] = *truncated
		}
		if exit != nil {
			p["exitCode"] = *exit
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// offersThreadTask reports whether the run's model may keep a plan.
func (l *agentLoop) offersThreadTask() bool {
	for _, tool := range l.byName {
		if tool.builtin == vocabulary.AgentToolThreadTask {
			return true
		}
	}
	return false
}

// currentPlans are the thread's unfinished plans as they stand, the newest
// first, without artifact contents.
func (l *agentLoop) currentPlans(ctx context.Context) ([]map[string]any, error) {
	if l.threadID == "" || l.in.mode == agentModeJudge || !l.takesInstructions() || !l.offersThreadTask() {
		return nil, nil
	}
	if err := l.ds.heldReads(ctx, vocabulary.KindLLMTask, vocabulary.KindLLMArtifact); err != nil {
		// Prompt context has no authority to cross the same read boundary the
		// threadtask tool observes. The turn can still proceed without it.
		return nil, nil
	}
	tasks, err := l.threadTasks(ctx)
	if err != nil {
		return nil, err
	}
	var plans []map[string]any
	for _, task := range tasks {
		if task["operation"] == "plan" && openPhase(task["phase"]) {
			plan := map[string]any{"name": task["name"], "goal": task["goal"], "phase": task["phase"], "steps": task["steps"]}
			for _, k := range planRemarks {
				if v, ok := task[k]; ok {
					plan[k] = v
				}
			}
			plans = append(plans, plan)
		}
	}
	return plans, nil
}

// planRemarks are what a plan says of the work beside its steps. Where it is
// too long for the model they go in this order, before any step.
var planRemarks = []string{"evidence", "completed", "next"}

// maxPlanContext fits the longest goal and steps a plan may have.
const maxPlanContext = 16 << 10

// planContext is what the model reads of plans, bounded: "" for none.
func planContext(plans []map[string]any) (string, error) {
	var block strings.Builder
	cut := false
	for _, plan := range plans {
		data, err := json.Marshal(plan)
		plan = maps.Clone(plan)
		for _, remark := range planRemarks {
			if err != nil || block.Len()+len(data) <= maxPlanContext {
				break
			}
			cut = true
			delete(plan, remark)
			data, err = json.Marshal(plan)
		}
		if err != nil {
			return "", err
		}
		if block.Len()+len(data) > maxPlanContext {
			continue
		}
		block.Write(data)
		block.WriteByte('\n')
	}
	if cut {
		block.WriteString("Use the task list to read the remaining plan details.\n")
	}
	if block.Len() == 0 {
		return "", nil
	}
	return "<current_conversation_plans>\n" + block.String() + "</current_conversation_plans>", nil
}

// showPlans puts the thread's unfinished plans before the model, once. They
// stay out of the system prompt: a plan moves in every run, and a provider's
// cached prefix ends where a request first differs from the last one. A run
// nobody wrote a message for reads them last. Any other finds each plan's
// last save in the replayed history, or, where a compaction took one away,
// the block after that history.
func (l *agentLoop) showPlans(messages []llm.Message) []llm.Message {
	if l.planBlock == "" {
		return messages
	}
	at := l.historyLen
	if (l.in.resume || l.in.continued) && !l.in.unanswered {
		at = len(messages)
	} else if l.plansShown(messages) {
		return messages
	}
	block := llm.Message{Role: llm.RoleUser, Content: l.planBlock}
	l.planBlock = ""
	l.stored = min(l.stored, at)
	return slices.Insert(messages, at, block)
}

// plansShown reports whether messages hold every plan's last save: one of
// this run's own, or one that says what the plan said when the run began.
func (l *agentLoop) plansShown(messages []llm.Message) bool {
	left := make(map[any]any, len(l.plans))
	for _, plan := range l.plans {
		left[plan["name"]] = plan["steps"]
	}
	for i := len(messages) - 1; i >= 0 && len(left) > 0; i-- {
		for _, call := range messages[i].ToolCalls {
			var args map[string]any
			if l.byName[call.Name].builtin != vocabulary.AgentToolThreadTask || json.Unmarshal([]byte(call.Arguments), &args) != nil || args["op"] != "plan" {
				continue
			}
			name, _ := args["name"].(string)
			steps, open := left[strings.TrimSpace(name)]
			if !open {
				continue
			}
			if i < l.historyLen && !reflect.DeepEqual(steps, args["steps"]) {
				return false
			}
			delete(left, strings.TrimSpace(name))
		}
	}
	return len(left) == 0
}

func (t *txn) putTaskArtifact(id, task, operation, content, output string, truncated bool, exit *int) error {
	output = strings.ReplaceAll(output, "\x00", "�")
	preview := utf8Prefix(output, 4096)
	art := map[string]any{"task": task, "operation": operation, "digest": fmt.Sprintf("%x", sha256.Sum256([]byte(content))), "truncated": truncated || len(preview) < len(output)}
	if preview != "" {
		art["output"] = preview
	}
	if exit != nil {
		art["exitCode"] = *exit
	}
	_, err := t.put(substrate.PutInput{Kind: vocabulary.KindLLMArtifact, ID: id, Properties: art})
	return err
}
