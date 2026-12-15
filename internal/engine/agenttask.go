package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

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
	if args["op"] == "list" {
		out, err := l.threadTasks(ctx)
		if err != nil {
			return toolError(err.Error()), false
		}
		return l.capToolResult(toolJSON(map[string]any{"tasks": out})), true
	}
	if args["op"] != "save" {
		return toolError("choose list or save"), false
	}
	name, _ := args["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 96 {
		return toolError("give the task a name of 1 to 96 bytes"), false
	}
	for _, v := range args {
		if s, ok := v.(string); !ok || len(s) > 4096 || strings.ContainsRune(s, 0) {
			return toolError("task fields must be text of at most 4096 bytes"), false
		}
	}
	key, _ := json.Marshal([]string{"threadtask", l.threadID, l.ag.Identity(), name})
	id := fmt.Sprintf("%x", sha256.Sum256(key))
	props := map[string]any{"thread": l.threadID, "agent": l.ag.Identity(), "name": name, "operation": vocabulary.AgentToolThreadTask}
	for _, k := range []string{"goal", "phase", "completed", "next", "evidence"} {
		if v, ok := args[k]; ok {
			props[k] = v
		}
	}
	err := l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		old, err := t.loadRow(eref{Kind: vocabulary.KindLLMTask, ID: id}, false)
		if err != nil {
			return err
		}
		if old == nil || old.DeletedAt != nil {
			goal, _ := props["goal"].(string)
			if strings.TrimSpace(goal) == "" {
				return errors.New("a new task needs a goal")
			}
			if props["phase"] == nil {
				props["phase"] = "active"
			}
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
	return toolJSON(map[string]any{"saved": name, "id": id}), true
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
		ORDER BY t.updated_at DESC, t.id LIMIT 20`, b.args...)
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
