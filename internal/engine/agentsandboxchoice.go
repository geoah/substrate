package engine

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/machine"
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
	// Beside them it names a few that cannot be opened yet, in short words.
	maxWaitingSandboxes = 5
	maxWaitingWords     = 160
	// propSandboxByAgent marks a thread whose sandbox the agent opened. The
	// message that started it named none, and a repeat of that message must
	// still be recognized.
	propSandboxByAgent = "sandboxByAgent"
)

// What a sandbox's tool works on. Its others, run_script and sandbox_info, work
// on nothing that stays.
const (
	onDraft = iota + 1
	onImage
	onDesktop
)

// worksOn is what a sandbox's tool works on, or 0. sandboxPermission is the
// closed list of these names.
func (o toolOffer) worksOn() int {
	if o.tool.mcp == nil || !o.tool.mcp.sandbox {
		return 0
	}
	switch name := o.tool.mcp.remoteName; {
	case name == "workspace_source" || name == "workspace_run" || name == "workspace_cloud":
		return onImage
	case strings.HasPrefix(name, "workspace_"):
		return onDraft
	case strings.HasPrefix(name, "desktop_"):
		return onDesktop
	}
	return 0
}

// sandboxChoice is a run's choose_sandbox: its name on the run's cards and the
// environments it opens.
type sandboxChoice struct {
	name      string
	sandboxes []string
	// labels are what their owner calls them, by id.
	labels map[string]string
	// brings are the waiting tools for a draft in those environments. The model
	// gets their cards by choosing, and in no other way.
	brings map[string]bool
}

// opens reports whether the choice is there and opens the environment. An
// environment and its connection share one id.
func (c *sandboxChoice) opens(id string) bool {
	return c != nil && slices.Contains(c.sandboxes, id)
}

// label is what the owner calls an environment the choice opens, or "".
func (c *sandboxChoice) label(id string) string {
	if c == nil {
		return ""
	}
	return c.labels[id]
}

func (c *sandboxChoice) bringsTool(name string) bool {
	return c != nil && c.brings[name]
}

// first is what the model reads when it asks for tools the choice brings.
func (c *sandboxChoice) first(names ...string) string {
	return fmt.Sprintf("For %s call %s first. It opens a sandbox and brings its tools, callable from your next turn on.", strings.Join(names, " and "), c.name)
}

// note tells a model that looks through its waiting tools what is not among
// them, or "".
func (c *sandboxChoice) note() string {
	if c == nil || len(c.brings) == 0 {
		return ""
	}
	return fmt.Sprintf("The tools for working on a repository in a sandbox are not listed. `%s` opens the sandbox a request needs and brings them.", c.name)
}

// sandboxOption is one environment as the card names it.
type sandboxOption struct {
	ID         string `json:"id"`
	Label      string `json:"label,omitempty"`
	Repository string `json:"repository,omitempty"`
	Base       string `json:"base,omitempty"`
	// Directory is the only part of the repository a draft there can change.
	Directory string `json:"directory,omitempty"`
	// PullRequests is whether the agent holds the tool that publishes, and the
	// environment has what it needs.
	PullRequests bool `json:"pullRequests"`
	// CommandsRun and Machine tell two environments of one repository apart.
	CommandsRun string `json:"commandsRun,omitempty"`
	Machine     string `json:"machine,omitempty"`
}

// commandsRun is an environment's runtime in words.
var commandsRun = map[string]string{
	string(machine.RuntimeDocker):         "in a Docker container",
	string(machine.RuntimeHost):           "directly on the machine, without a container",
	string(machine.RuntimeAgentSubstrate): "in an Agent Substrate actor",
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
	inUse, err := l.sandboxesInUse(ctx, l.in.threadID)
	if err != nil {
		return err
	}
	// One order for one set of environments keeps the cached prefix.
	slices.SortFunc(rows, func(a, b *erow) int { return cmp.Compare(a.ID, b.ID) })
	access := &connectionCatalog{grants: make(map[bool][]*erow)}
	var options, ids []any
	choice := &sandboxChoice{labels: map[string]string{}, brings: map[string]bool{}}
	cut := false
	providers, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMEnvironmentProvider)
	if err != nil {
		return err
	}
	var waiting []string
	resumes, others := false, false // whether a wait can end by itself, and whether some are left out
	for _, env := range rows {
		if keepsAnotherSandbox(inUse, env.ID) {
			continue
		}
		_, tools, err := l.admitSandbox(ctx, env.ID, access)
		refused := errors.Is(err, substrate.ErrValidation) || errors.Is(err, substrate.ErrForbidden) || errors.Is(err, substrate.ErrNotFound)
		if err != nil && !refused {
			return err
		}
		admitted := !refused && len(tools) > 0
		why, passes, err := l.sandboxWaits(ctx, env, providers, admitted, access)
		if err != nil {
			return err
		}
		if why != "" {
			resumes = resumes || passes
			if len(waiting) == maxWaitingSandboxes {
				others = true
				continue
			}
			waiting = append(waiting, fmt.Sprintf("%q (%s) %s", truncateRunes(rowLabel(env), maxWaitingWords), propString(env, "repository"), why))
			continue
		}
		if !admitted {
			continue
		}
		if len(options) == maxSandboxOptions {
			cut = true
			break
		}
		option, err := l.describeSandbox(ctx, env, tools)
		if err != nil {
			return err
		}
		options = append(options, option)
		ids = append(ids, env.ID)
		choice.sandboxes = append(choice.sandboxes, env.ID)
		choice.labels[env.ID] = propString(env, "label")
	}
	if len(options) == 0 && len(waiting) == 0 {
		return nil
	}
	sandbox := map[string]any{"type": "string", "description": "the id of the sandbox to open"}
	if len(ids) > 0 {
		sandbox["enum"] = ids
	}
	lines := make([]string, len(options), len(options)+3)
	for i, option := range options {
		lines[i] = toolJSON(option)
	}
	if cut {
		lines = append(lines, "There are more. For a repository missing here, ask the owner to choose its sandbox when starting a chat.")
	}
	if len(options) == 0 {
		lines = append(lines, "None can be opened now.")
	}
	if len(waiting) > 0 {
		if others {
			waiting = append(waiting, "and others")
		}
		lines = append(lines, l.waitingWords(waiting, resumes))
	}
	taken := make(map[string]bool, len(l.byName))
	for name := range l.byName {
		taken[name] = true
	}
	choice.name = uniqueModelToolName(chooseSandboxBuiltin, taken)
	l.choice = choice
	l.byName[choice.name] = agentTool{builtin: chooseSandboxBuiltin}
	l.defs = append(l.defs, llm.Tool{
		Name: choice.name,
		Description: "Open the sandbox this conversation works in when a request needs one: to change a repository, " +
			"run its commands or tests, or open a pull request. Do this before opening a draft, also when you hold " +
			"workspace tools that serve another repository or directory. Its tools become callable on your next turn. " +
			"A conversation keeps one sandbox, so match the repository and check that directory covers the change. " +
			"Do not open one to answer a question your other tools answer. Sandboxes:\n" + strings.Join(lines, "\n"),
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"sandbox": sandbox,
			},
			"required": []any{"sandbox"},
		},
	})
	return nil
}

// waitingWords tells the model what to say about the sandboxes that cannot be
// opened yet.
func (l *agentLoop) waitingWords(waiting []string, resumes bool) string {
	words := "Not open to you now: " + strings.Join(waiting, "; ") +
		". When a request needs one of these, do not call its repository out of reach: name it to the owner and say why it has to wait."
	if !resumes {
		return words
	}
	words += " Where it is being prepared or its machine is away, say that you go on once it is ready"
	for _, tool := range l.byName {
		if tool.builtin == vocabulary.AgentToolSchedule {
			return words + ", and offer to look again later with a follow-up in this chat (sameThread: true), which can open it then."
		}
	}
	return words + " and the owner writes here again."
}

// sandboxWaits says in words why an environment this agent may use cannot be
// opened yet, "" for any other one, and whether that can pass without the
// owner. An admitted one waits only for its machine.
func (l *agentLoop) sandboxWaits(ctx context.Context, env *erow, providers []*erow, admitted bool, access *connectionCatalog) (why string, passes bool, err error) {
	var provider *erow
	if i := slices.IndexFunc(providers, func(p *erow) bool { return p.ID == propRefID(env.Props["environmentProvider"]) }); i >= 0 {
		provider = providers[i]
	}
	status := propString(env, "status")
	switch {
	case env.Props["enabled"] != true || provider != nil && provider.Props["enabled"] != true:
		why = "is paused"
	case !isMachine(provider):
	case propString(provider, "status") != machineConnected || status == environmentUnreachable:
		why, passes = "waits: its machine is not connected", true
	case admitted:
	case reviewToken(env) != nil:
		why = "waits for the owner to save the SSH key or token for its repository again"
	case status == string(machine.StateFailed):
		why = "could not be prepared"
		if detail := firstSentence(firstLine(propString(env, "statusDetail")), maxWaitingWords); detail != "" {
			why += fmt.Sprintf(": %q", detail)
		}
	case status != string(machine.StateReady):
		why, passes = "is being prepared", true
	}
	if admitted || why == "" && (!isMachine(provider) || status != string(machine.StateReady)) {
		return why, passes, nil
	}
	server, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
	if err != nil || server == nil || server.DeletedAt != nil {
		return "", false, err
	}
	if why == "" {
		if propString(server, "status") == mcpStatusConnected {
			return "", false, nil
		}
		why, passes = "is being prepared", true // its tools are not read yet
	}
	granted, err := l.grantedSandbox(ctx, env, server, access)
	if err != nil || !granted {
		return "", false, err
	}
	return why, passes, nil
}

// grantedSandbox reports whether the owner lets this agent, on this model,
// work in an environment, whatever state the environment is in.
func (l *agentLoop) grantedSandbox(ctx context.Context, env, server *erow, access *connectionCatalog) (bool, error) {
	if len(mcpServerForAgent(server, l.ag).entries) == 0 || propRefID(env.Props["provider"]) != env.ID || propString(env, "lifecycle") != "ondemand" {
		return false, nil
	}
	if models := anyStrings(env.Props["allowedModels"]); len(models) > 0 && !slices.Contains(models, l.provider.id+":"+l.model) {
		return false, nil
	}
	grants, err := l.readConnectionGrants(ctx, []string{vocabulary.KindLLMGrant, vocabulary.KindLLMMCPServer, vocabulary.KindLLMEnvironment}, access)
	if errors.Is(err, substrate.ErrForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	binding := propString(server, "grantBinding")
	return binding != "" && slices.ContainsFunc(grants, func(g *erow) bool {
		return propRefID(g.Props["provider"]) == env.ID && propRefID(g.Props["agent"]) == l.ag.Identity() && propString(g, "binding") == binding
	}), nil
}

// sandboxesInUse are the sandboxes an unbound conversation has unfinished work
// in: a draft, or a call that waits for approval or still runs. A conversation
// bound to another sandbox can reach neither.
func (l *agentLoop) sandboxesInUse(ctx context.Context, thread string) ([]string, error) {
	if thread == "" {
		return nil, nil
	}
	b := &builder{}
	workspaces, err := threadRecordsWhere(ctx, l.ds.db, b, "w", []string{vocabulary.KindLLMWorkspace}, thread)
	if err != nil {
		return nil, err
	}
	approvals, err := threadRecordsWhere(ctx, l.ds.db, b, "a", []string{vocabulary.KindLLMApproval}, thread)
	if err != nil {
		return nil, err
	}
	places, err := l.ds.pathPairs(ctx, `
		SELECT w.kind || '/' || w.id, `+referencePathSQL("w.props", "environment")+` FROM records w
		WHERE w.kind = `+b.arg(vocabulary.KindLLMWorkspace)+` AND w.deleted_at IS NULL AND `+workspaces+`
		UNION ALL
		SELECT a.kind || '/' || a.id, `+referencePathSQL("(a.props->'mcp')", "server")+` FROM records a
		WHERE a.kind = `+b.arg(vocabulary.KindLLMApproval)+` AND a.deleted_at IS NULL AND `+approvals+`
			AND a.props->'mcp'->>'sandbox' = 'true'
			AND a.states->>'`+propApprovalState+`' = ANY(`+b.textArray([]string{approvalPending, approvalApproved, approvalRunning})+`)`, b.args)
	if err != nil {
		return nil, err
	}
	var drafts []string
	for path := range places {
		if kind, _, _ := vocabulary.SplitRecordPath(path); kind == vocabulary.KindLLMWorkspace {
			drafts = append(drafts, path)
		}
	}
	// A workspace outlives its drafts, so most conversations stop here.
	if len(drafts) > 0 {
		b = &builder{}
		open, err := l.ds.pathPairs(ctx, `
			SELECT DISTINCT `+referencePathSQL("t.props", "workspace")+`, '' FROM records t
			WHERE t.kind = `+b.arg(vocabulary.KindLLMTask)+` AND t.deleted_at IS NULL
				AND `+referencePathSQL("t.props", "workspace")+` = ANY(`+b.textArray(drafts)+`)
				AND t.props->>'operation' = 'workspace_open'
				AND NOT t.props->>'phase' = ANY(`+b.textArray(goneDrafts)+`)
				AND coalesce((t.props->>'expiresAt')::timestamptz > `+b.arg(nowUTC())+`, true)`, b.args)
		if err != nil {
			return nil, err
		}
		for _, path := range drafts {
			if _, held := open[path]; !held {
				delete(places, path)
			}
		}
	}
	var ids []string
	for _, path := range places {
		if _, id, ok := vocabulary.SplitRecordPath(path); ok && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// pathPairs reads a query's rows of two record paths, the first one unique.
func (ds *dataset) pathPairs(ctx context.Context, query string, args []any) (map[string]string, error) {
	rows, err := ds.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	pairs := make(map[string]string)
	for rows.Next() {
		var from, to sql.NullString
		if err := rows.Scan(&from, &to); err != nil {
			return nil, err
		}
		pairs[from.String] = to.String
	}
	return pairs, rows.Err()
}

// keepsAnotherSandbox reports whether binding the conversation to id would
// leave work behind in another sandbox.
func keepsAnotherSandbox(inUse []string, id string) bool {
	return slices.ContainsFunc(inUse, func(other string) bool { return other != id })
}

func (l *agentLoop) describeSandbox(ctx context.Context, env *erow, tools []*resolvedMCPTool) (sandboxOption, error) {
	option := sandboxOption{
		ID: env.ID, Label: propString(env, "label"), Repository: propString(env, "repository"),
		Base: propString(env, "base"), Directory: propString(env, "directory"),
		CommandsRun: commandsRun[propString(env, "runtime")],
	}
	if slices.ContainsFunc(tools, func(t *resolvedMCPTool) bool { return t.remoteName == "workspace_publish" }) {
		server, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
		if err != nil {
			return option, err
		}
		option.PullRequests = server != nil && l.publishRefusal(ctx, server) == nil
	}
	provider, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])})
	if err != nil {
		return option, err
	}
	if isMachine(provider) {
		option.Machine = rowLabel(provider)
	}
	return option, nil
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
	inUse, err := l.sandboxesInUse(ctx, l.threadID)
	if err != nil {
		return toolError(err.Error()), false
	}
	if keepsAnotherSandbox(inUse, id) {
		return toolError("this conversation has an open draft or a call waiting for approval in sandbox " + strings.Join(inUse, " and ") +
			" and could not reach it from another sandbox. Finish or close it first, or ask the owner to start a new chat"), false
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
	opened, err := l.describeSandbox(ctx, env, tools)
	if err != nil {
		return toolError(err.Error()), false
	}
	block := l.pinnedBlock
	l.in.environment, l.in.environmentBinding = id, binding
	props := map[string]any{"environmentBinding": binding, propSandboxByAgent: true}
	pinEnvironment(props, id)
	// The owner's instructions for this sandbox and its checkout notes
	// belong to the conversation from here on. A snapshot that could not be
	// taken whole is cleared, and the next run takes it again.
	props[propThreadPinned] = l.openPinned(ctx)
	if err := l.storeSandboxChoice(ctx, props); err != nil {
		// The answer to a write that landed can be lost.
		row, rerr := l.ds.loadRowDB(ctx, eref{Kind: typeThread, ID: l.threadID})
		if rerr != nil || row == nil || threadEnvironment(row) != id || propString(row, "environmentBinding") != binding {
			l.in.environment, l.in.environmentBinding, l.pinnedBlock = "", "", block
			return toolError(err.Error()), false
		}
	}
	l.sandboxChosen = true
	return toolJSON(map[string]any{
		"opened": opened,
		"next":   "Its tools are callable from your next turn. How to work with them and the owner's notes for this sandbox are in your instructions from then on.",
	}), true
}

// storeSandboxChoice binds the thread under its row lock, so a second write
// can never move a conversation that already has its sandbox.
func (l *agentLoop) storeSandboxChoice(ctx context.Context, props map[string]any) error {
	ref := eref{Kind: typeThread, ID: l.threadID}
	return l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		t.causedBy = l.in.causedBy
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		row, err := t.loadRow(ref, true)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return fmt.Errorf("%w: thread %s", substrate.ErrNotFound, l.threadID)
		}
		if stored := threadEnvironment(row); stored != "" {
			return fmt.Errorf("%w: this conversation already works in sandbox %s and keeps it", substrate.ErrConflict, stored)
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: props})
		return err
	})
}

// publishSandboxChoice swaps the connected tools for the ones the chosen
// environment leaves this agent. It runs between model requests, and a
// background job may still hold the previous table.
func (l *agentLoop) publishSandboxChoice(ctx context.Context) error {
	if !l.sandboxChosen {
		return nil
	}
	l.sandboxChosen, l.choice = false, nil
	l.byName = maps.Clone(l.byName)
	offered := map[string]bool{}
	for _, o := range l.offers {
		offered[o.def.Name] = true
	}
	replaced := func(t agentTool) bool {
		return t.mcp != nil || t.builtin == loadToolsBuiltin || t.builtin == chooseSandboxBuiltin
	}
	// The functions' cards are placed again too. They share their room with the
	// connected servers' cards, and a server that now has to wait beside the
	// sandbox leaves its part to them.
	l.defs = slices.DeleteFunc(slices.Clone(l.defs), func(def llm.Tool) bool {
		return offered[def.Name] || replaced(l.byName[def.Name])
	})
	maps.DeleteFunc(l.byName, func(_ string, t agentTool) bool { return replaced(t) })
	l.offers = slices.DeleteFunc(slices.Clone(l.offers), func(o toolOffer) bool { return o.tool.mcp != nil })
	if err := l.addMCPTools(ctx); err != nil {
		return err
	}
	l.placeOffers()
	l.sandboxLimits()
	l.composeSystemPrompt()
	return nil
}
