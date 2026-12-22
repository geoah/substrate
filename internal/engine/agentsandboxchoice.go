package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A person may name a conversation's sandbox when it opens. In one that names
// none, the agent opens the sandbox a request turns out to need
// (decision record 0345). Admission is the person's own: the same model,
// connection, destination and grant checks, and only in a turn a person
// started. The choice grants nothing, and each call in the sandbox keeps the
// review it has.
const (
	chooseSandboxBuiltin = "choose_sandbox"
	// The card costs every turn of a conversation that has not chosen.
	maxSandboxOptions = 16
)

// sandboxOption is one environment as the card names it.
type sandboxOption struct {
	ID         string `json:"id"`
	Label      string `json:"label,omitempty"`
	Repository string `json:"repository,omitempty"`
	Base       string `json:"base,omitempty"`
	// Directory is the only part of the repository a draft there can change.
	Directory string `json:"directory,omitempty"`
	// PullRequests is whether the agent holds the tool that publishes.
	PullRequests bool `json:"pullRequests"`
}

func (l *agentLoop) mayChooseSandbox(ctx context.Context) bool {
	return l.in.mode == agentModeChat && l.in.parent == "" && l.in.environment == "" &&
		len(l.ag.MCPFrom) > 0 && l.personalTurn(ctx)
}

func (l *agentLoop) addSandboxChoice(ctx context.Context) error {
	if !l.mayChooseSandbox(ctx) {
		return nil
	}
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMEnvironment)
	if err != nil {
		return err
	}
	// One order for one set of environments keeps the cached prefix.
	slices.SortFunc(rows, func(a, b *erow) int { return cmp.Compare(a.ID, b.ID) })
	access := &connectionCatalog{grants: make(map[bool][]*erow)}
	var options, ids []any
	for _, env := range rows {
		_, tools, err := l.admitSandbox(ctx, env.ID, access)
		if errors.Is(err, substrate.ErrValidation) || errors.Is(err, substrate.ErrForbidden) || errors.Is(err, substrate.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if len(tools) == 0 {
			continue
		}
		if len(options) == maxSandboxOptions {
			l.ds.svc.log.Warn("substrate: an agent's sandbox choice was cut short", "agent", l.ag.Identity(), "max", maxSandboxOptions)
			break
		}
		options = append(options, describeSandbox(env, tools))
		ids = append(ids, env.ID)
	}
	if len(options) == 0 {
		return nil
	}
	lines := make([]string, len(options))
	for i, option := range options {
		lines[i] = toolJSON(option)
	}
	taken := make(map[string]bool, len(l.byName))
	for name := range l.byName {
		taken[name] = true
	}
	name := uniqueModelToolName(chooseSandboxBuiltin, taken)
	l.byName[name] = agentTool{builtin: chooseSandboxBuiltin}
	l.defs = append(l.defs, llm.Tool{
		Name: name,
		Description: "Open the sandbox this conversation works in when a request needs one: to change a repository, " +
			"run its commands or tests, or open a pull request. Its tools become callable on your next turn. " +
			"A conversation keeps one sandbox, so match the repository and check that directory covers the change. " +
			"Do not open one to answer a question your other tools answer. Sandboxes:\n" + strings.Join(lines, "\n"),
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"sandbox": map[string]any{"type": "string", "enum": ids, "description": "the id of the sandbox to open"},
			},
			"required": []any{"sandbox"},
		},
	})
	return nil
}

func describeSandbox(env *erow, tools []*resolvedMCPTool) sandboxOption {
	return sandboxOption{
		ID: env.ID, Label: propString(env, "label"), Repository: propString(env, "repository"),
		Base: propString(env, "base"), Directory: propString(env, "directory"),
		PullRequests: slices.ContainsFunc(tools, func(t *resolvedMCPTool) bool { return t.remoteName == "workspace_publish" }),
	}
}

// admitSandbox answers the destination this conversation would be bound to in
// one environment, and the tools the agent would hold there.
func (l *agentLoop) admitSandbox(ctx context.Context, id string, access *connectionCatalog) (string, []*resolvedMCPTool, error) {
	in := l.in
	in.environment, in.environmentBinding = id, ""
	binding, err := l.ds.sandboxAdmission(ctx, in, l.ag, l.provider.id, l.model)
	if err != nil {
		return "", nil, err
	}
	in.environmentBinding = binding
	row, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: id})
	if err != nil {
		return "", nil, err
	}
	if row == nil {
		return "", nil, fmt.Errorf("%w: sandbox connection unavailable", substrate.ErrValidation)
	}
	chosen := &agentLoop{ds: l.ds, ag: l.ag, in: in, actor: l.actor, threadID: l.threadID}
	server, err := chosen.executionServer(ctx, row, l.ag, access)
	if err != nil {
		return "", nil, err
	}
	var tools []*resolvedMCPTool
	for _, rt := range mcpDiscoveredToolsOf(row) {
		if tool := server.resolve(rt); tool != nil {
			tools = append(tools, tool)
		}
	}
	return binding, tools, nil
}

// chooseSandbox binds the conversation to one environment. The calls after
// this one in the same response are already held to it. The tools change once
// the response's calls have all answered (publishSandboxChoice).
func (l *agentLoop) chooseSandbox(ctx context.Context, args map[string]any) (string, bool) {
	if id := l.in.environment; id != "" {
		return toolError(fmt.Sprintf("this conversation already works in sandbox %s and keeps it", id)), false
	}
	if !l.mayChooseSandbox(ctx) {
		return toolError("only a person's own conversation can open a sandbox"), false
	}
	id, _ := args["sandbox"].(string)
	if !vocabulary.ValidID(id) {
		return toolError("name one of the sandboxes this tool lists"), false
	}
	binding, tools, err := l.admitSandbox(ctx, id, nil)
	if err != nil {
		return toolError(err.Error()), false
	}
	if len(tools) == 0 {
		return toolError("this agent holds no tools in that sandbox"), false
	}
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: id})
	if err != nil {
		return toolError(err.Error()), false
	}
	if env == nil {
		return toolError("that sandbox is gone"), false
	}
	block := l.pinnedBlock
	l.in.environment, l.in.environmentBinding = id, binding
	props := map[string]any{"environmentBinding": binding}
	pinEnvironment(props, id)
	// The owner's instructions for this sandbox and its checkout notes
	// belong to the conversation from here on. A snapshot that could not be
	// taken whole is cleared, and the next run takes it again.
	props[propThreadPinned] = l.openPinned(ctx)
	if err := l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		t.causedBy = l.in.causedBy
		_, err := t.patch(eref{Kind: typeThread, ID: l.threadID}, substrate.PatchInput{Properties: props})
		return err
	}); err != nil {
		l.in.environment, l.in.environmentBinding, l.pinnedBlock = "", "", block
		return toolError(err.Error()), false
	}
	l.sandboxChosen = true
	return toolJSON(map[string]any{
		"opened": describeSandbox(env, tools),
		"next":   "Its tools are callable from your next turn, and the owner's notes for it are in your instructions.",
	}), true
}

// publishSandboxChoice swaps the connected tools for the ones the chosen
// environment leaves this agent. It runs between model requests, and a
// background job may still hold the previous table.
func (l *agentLoop) publishSandboxChoice(ctx context.Context) error {
	if !l.sandboxChosen {
		return nil
	}
	l.sandboxChosen = false
	var kept []*resolvedMCPTool
	if l.mcpSearch != nil {
		kept = slices.DeleteFunc(slices.Clone(l.mcpSearch.selected), func(t *resolvedMCPTool) bool { return t.sandbox })
		l.mcpSearch = nil
	}
	l.byName = maps.Clone(l.byName)
	l.defs = slices.DeleteFunc(slices.Clone(l.defs), func(def llm.Tool) bool {
		t := l.byName[def.Name]
		if t.mcp == nil && t.builtin != mcpSearchBuiltin && t.builtin != chooseSandboxBuiltin {
			return false
		}
		delete(l.byName, def.Name)
		return true
	})
	if err := l.addMCPTools(ctx); err != nil {
		return err
	}
	if l.mcpSearch != nil {
		l.mcpSearch.keep(kept)
	}
	return l.composeSystemPrompt(ctx)
}

// keep carries the tools an earlier search loaded into a rebuilt catalog, as
// many as fit beside what is already selected.
func (s *mcpToolSearch) keep(tools []*resolvedMCPTool) {
	for _, old := range tools {
		i := slices.IndexFunc(s.catalog, func(t *resolvedMCPTool) bool {
			return t.serverID == old.serverID && t.remoteName == old.remoteName
		})
		if i < 0 || len(s.selected) >= vocabulary.MaxAgentMCPTools || slices.Contains(s.selected, s.catalog[i]) {
			continue
		}
		s.selected = append(s.selected, s.catalog[i])
		s.dirty = true
	}
}
