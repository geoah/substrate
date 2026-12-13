package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	autonomyAsk  = "ask"
	autonomyRead = "read"
	autonomyAuto = "auto"
)

func validateAutonomy(ctx context.Context, actor substrate.Actor, choice string) error {
	switch choice {
	case "":
		return nil
	case "default", autonomyAsk, autonomyRead, autonomyAuto:
		if _, scoped := substrate.ScopesFrom(ctx); scoped || !substrate.IsPerson(actor) {
			return fmt.Errorf("%w: a person chooses tool review in chat", substrate.ErrForbidden)
		}
		return nil
	default:
		return fmt.Errorf("%w: autonomy must be default, ask, read or auto", substrate.ErrValidation)
	}
}

// Review is independent of admission. This decision never adds a tool to the
// catalog or weakens a required review. A future evaluator can add a review
// here without changing a provider, the model loop or the approval executor.
func needsReview(choice string, read, required bool) bool {
	return required || choice == autonomyAsk || choice == autonomyRead && !read
}

func (l *agentLoop) reviewLocalCall(c *toolRun) bool {
	t := c.tool
	// Questions, waiting, catalog navigation and the current run's evidence
	// reader are conversation mechanics. Children inherit the same choice.
	if t.fn == nil || t.builtin == vocabulary.AgentToolAsk || t.builtin == vocabulary.AgentToolWait {
		return false
	}
	var read bool
	switch t.builtin {
	case "":
		read = localFunctionRead(t.fn)
	case vocabulary.AgentToolQuery, vocabulary.AgentToolNeighborhood:
		read = true
	case vocabulary.AgentToolEdit:
		read = c.args["op"] == "view"
	case vocabulary.AgentToolSchedule, vocabulary.AgentToolThreadTask:
		read = c.args["op"] == "list"
	case vocabulary.AgentToolVocabulary:
		read = c.args["plan"] == true
	}
	return needsReview(l.in.autonomy, read, false)
}

func (l *agentLoop) reviewRemoteCall(ctx context.Context, tool *resolvedMCPTool) bool {
	required := tool.approval == vocabulary.FunctionApprovalRequired
	if tool.sandbox && tool.remoteName == "desktop_stop" {
		return required
	}
	if l.in.autonomy == autonomyAuto && tool.automatic {
		if _, scoped := substrate.ScopesFrom(ctx); !scoped && substrate.IsPerson(substrate.OnBehalfOfFrom(ctx)) {
			required = false
		}
	}
	return needsReview(l.in.autonomy, tool.effect == vocabulary.FunctionEffectRead, required)
}

// Host tools run on the same code path as inline calls. Recheck the live
// alias and grants and spend only the read share reserved before the card.
func (l *agentLoop) runReviewedBuiltin(ctx context.Context, row *erow, fn *vocabulary.Function, args map[string]any) (string, bool, []changeEntry) {
	l.runCtx = ctx
	name := propString(row, "tool")
	for _, t := range l.threadTools() {
		if t.Name != name || t.Callable != fn.Identity() || t.Builtin == "" {
			continue
		}
		c := &toolRun{tool: agentTool{fn: fn, builtin: t.Builtin}, call: llm.ToolCall{Name: name, ID: propString(row, "toolCallId")}, args: args}
		if isReadBuiltin(t.Builtin) {
			share, _ := anyFloat(row.Props["readShare"])
			if l.ag.Reads == nil || share < 1 {
				return toolError("read grant or reservation unavailable"), false, nil
			}
			c.readShare = min(int(share), l.ag.Reads.Rows)
			l.readReserved = c.readShare
		}
		l.emit = effectiveEmit(l.ag.Emit, l.emit, true)
		out, ok := l.dispatch(ctx, c)
		// Host tools return their value directly. The decision message expects
		// the same output envelope as a function or MCP call.
		if ok {
			out = l.capToolResult(toolJSON(map[string]any{"output": json.RawMessage(out)}))
		}
		return out, ok, c.changes
	}
	return toolError("the agent no longer has this tool"), false, nil
}

// Only explicitly named, isolated operations may use standing consent.
// Publishing, disposal and computer use always need their own decision.
func eligibleAutomatic(name string) bool {
	return name == "run_script" || name == "workspace_open" || name == "workspace_check"
}

func (s agentMCPServer) automatic(name string) bool {
	if s.environment == nil || !eligibleAutomatic(name) || s.grant == nil || !slices.Contains(anyStrings(s.grant.Props["automatic"]), name) {
		return false
	}
	for _, item := range mcpAnySlice(s.policy["toolOverrides"]) {
		ov, _ := item.(map[string]any)
		if ov["tool"] == name && ov["approval"] == vocabulary.FunctionApprovalRequired {
			return false
		}
	}
	return true
}
