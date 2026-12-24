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
	autonomyPlan = "plan"
	autonomyAsk  = "ask"
	autonomyRead = "read"
	autonomyAuto = "auto"
)

func (ds *dataset) validateAutonomy(ctx context.Context, actor substrate.Actor, choice string) error {
	switch choice {
	case "":
		return nil
	case "default", autonomyPlan, autonomyAsk, autonomyRead, autonomyAuto:
		if !ds.personalControl(ctx, ds.db, actor) {
			return fmt.Errorf("%w: a person chooses tool review in chat", substrate.ErrForbidden)
		}
		return nil
	default:
		return fmt.Errorf("%w: autonomy must be default, plan, ask, read or auto", substrate.ErrValidation)
	}
}

// startingReview is the review a new chat takes when its first message names
// none: the owner's choice for the agent. Standing consent is the person's
// own, so a chat an app opens does not start with it.
func (ds *dataset) startingReview(ctx context.Context, agent string, personal bool) (string, error) {
	row, err := ds.agentOverride(ctx, agent)
	if err != nil || row == nil {
		return "", err
	}
	review := propString(row, "autonomy")
	if review == autonomyAuto && !personal {
		return "", nil
	}
	return review, nil
}

// A question or background job can resume a child without a live parent
// invocation. Recover the conversation from its persisted chain under the
// claim transaction. An approval must still land in the original chat and
// use the owner's current choice, even if that choice changed while idle.
func (l *agentLoop) claimToolReview(t *txn, row *erow, props map[string]any) error {
	choice := l.in.turnContext.autonomy
	parent := propRefID(row.Props[threadRelPare])
	if parent == "" {
		if l.in.parent != "" || propString(row, "mode") == agentModeSubagent {
			return fmt.Errorf("%w: missing parent conversation", substrate.ErrForbidden)
		}
		l.in.autonomy = propString(row, "autonomy")
		if choice != "" {
			l.in.autonomy = choice
			props["autonomy"] = choice
		}
		return nil
	}
	if l.in.parent != "" && l.in.parent != parent {
		return fmt.Errorf("%w: wrong parent conversation", substrate.ErrForbidden)
	}
	if err := l.inheritReview(parent, func(id string) (*erow, error) {
		return t.loadRow(eref{Kind: typeThread, ID: id}, false)
	}); err != nil {
		return err
	}
	if choice != "" && choice != l.in.autonomy {
		return fmt.Errorf("%w: change tool review in the root conversation", substrate.ErrForbidden)
	}
	if l.in.autonomy != propString(row, "autonomy") {
		props["autonomy"] = l.in.autonomy
	}
	return nil
}

func (l *agentLoop) inheritReview(parent string, load func(string) (*erow, error)) error {
	child := l.ag.Identity()
	depth := 0
	for parent != "" {
		depth++
		if depth > vocabulary.MaxAgentDepth {
			return fmt.Errorf("%w: invalid conversation ancestry", substrate.ErrForbidden)
		}
		caller, err := load(parent)
		if err != nil {
			return err
		}
		if caller == nil || caller.DeletedAt != nil {
			return fmt.Errorf("%w: parent conversation unavailable", substrate.ErrForbidden)
		}
		ag, err := l.ds.registry().ResolveAgent(propRefID(caller.Props["agent"]))
		if err != nil || !slices.Contains(ag.Subagents, child) {
			return fmt.Errorf("%w: parent no longer delegates to this agent", substrate.ErrForbidden)
		}
		l.emit = effectiveEmit(l.emit, ag.Emit, true)
		l.holdToThread(caller)
		child = ag.Identity()
		l.in.root = parent
		l.in.autonomy = propString(caller, "autonomy")
		parent = propRefID(caller.Props[threadRelPare])
	}
	l.in.depth = depth
	return nil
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
		read = c.args["op"] == "list" || t.builtin == vocabulary.AgentToolThreadTask && c.args["op"] == "skill"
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
	if l.in.autonomy == autonomyAuto && tool.automatic && l.personalTurn(ctx) {
		required = false
	}
	return needsReview(l.in.autonomy, tool.effect == vocabulary.FunctionEffectRead, required)
}

// Standing consent belongs to a person. An app acts on their behalf and
// can have full access with no scopes. Check the sender and the tokens that
// follow a turn through joins, delegation and background resumes.
func (l *agentLoop) personalTurn(ctx context.Context) bool {
	return !substrate.IsAppActor(l.in.userActor) && l.ds.personalControl(ctx, l.ds.db, substrate.OnBehalfOfFrom(ctx))
}

// Full-access OAuth clients share the person's actor and have no scopes.
// Their token, and any it minted, still identifies the client, including on a
// resumed turn.
func (ds *dataset) personalControl(ctx context.Context, q dbx, actor substrate.Actor) bool {
	if _, scoped := substrate.ScopesFrom(ctx); scoped || !substrate.IsPerson(actor) {
		return false
	}
	for _, id := range runTokens(ctx) {
		token, err := ds.loadRowOn(ctx, q, eref{Kind: kindToken, ID: id})
		if err != nil || token == nil || token.DeletedAt != nil || appHeldToken(token.Props) || len(anyStrings(token.Props["scopes"])) != 0 {
			return false
		}
	}
	return true
}

// Host tools run on the same code path as inline calls. Recheck the live
// alias and grants and spend only the read share reserved before the card.
func (l *agentLoop) runReviewedBuiltin(ctx context.Context, row *erow, tool agentTool, args map[string]any) (string, bool, []changeEntry) {
	l.runCtx = ctx
	c := &toolRun{tool: tool, call: llm.ToolCall{Name: propString(row, "tool"), ID: propString(row, "toolCallId")}, args: args}
	if isReadBuiltin(tool.builtin) {
		share, _ := anyFloat(row.Props["readShare"])
		if l.ag.Reads == nil || share < 1 {
			return toolError("read grant or reservation unavailable"), false, nil
		}
		c.readShare = min(int(share), l.ag.Reads.Rows)
		l.readReserved = c.readShare
	}
	out, ok := l.dispatch(ctx, c)
	if ok {
		out = l.capToolResult(toolJSON(map[string]any{"output": json.RawMessage(out)}))
	}
	return out, ok, c.changes
}

// Only explicitly named, isolated operations may use standing consent.
// Publishing, disposal of work and computer use always need their own
// decision. A draft that holds nothing is no work (closeEmptyDraft).
func eligibleAutomatic(name string) bool {
	return name == "run_script" || name == "workspace_open" || name == "workspace_check" || name == "workspace_exec"
}

func (s agentMCPServer) automatic(name string) bool {
	if s.environment == nil || !eligibleAutomatic(name) || s.grant == nil || !slices.Contains(anyStrings(s.grant.Props["automatic"]), name) {
		return false
	}
	return !s.alwaysReviewed(name)
}

// alwaysReviewed says whether the connection's policy asks for a review of
// this tool by name, which no standing consent overrides.
func (s agentMCPServer) alwaysReviewed(name string) bool {
	return slices.ContainsFunc(mcpAnySlice(s.policy["toolOverrides"]), func(item any) bool {
		ov, _ := item.(map[string]any)
		return ov["tool"] == name && ov["approval"] == vocabulary.FunctionApprovalRequired
	})
}

// closesEmpty says whether standing consent covers the end of a draft that
// holds nothing: it does where the agent may open one without asking.
func (s agentMCPServer) closesEmpty() bool {
	rt, ok := findDiscoveredMCPTool(s.row, "workspace_open")
	if !ok || s.alwaysReviewed("workspace_close") {
		return false
	}
	open := s.resolve(rt)
	return open != nil && open.automatic
}
