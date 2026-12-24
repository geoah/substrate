package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

var workerDraftID = regexp.MustCompile(`^[a-f0-9]{32}$`)

// The phases of a draft that is gone.
const (
	draftClosed = "closed" // discarded
	draftMerged = "merged" // ended with its pull request
	draftTaken  = "taken"  // ended when the helper's caller took its changes
)

var goneDrafts = []string{draftClosed, draftMerged, draftTaken}

func draftGone(draft *erow) bool {
	return slices.Contains(goneDrafts, propString(draft, "phase"))
}

func workerWorkspaceID(scope string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("workspace/"+scope)))
}

func workerTaskID(workspaceID, taskKey string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(workspaceID+"/"+taskKey)))
}

// The owner confirms the saved task version. No caller can supply the
// private scope, change the worker, or substitute a revision for that task.
func (ds *dataset) CloseAgentWorkspace(ctx context.Context, actor substrate.Actor, taskID string, ifVersion int64) error {
	if ifVersion < 1 || !vocabulary.ValidID(taskID) {
		return fmt.Errorf("%w: choose a task and its current version", substrate.ErrValidation)
	}
	var draft workspaceClose
	defer func() {
		if draft.reserved {
			ds.closingWorkspaces.Delete(draft.root)
		}
	}()
	// Turn claims take the same repository write lock. Keep the reservation
	// across the call, but release the lock before contacting the worker.
	if err := ds.inTx(ctx, actor, false, func(t *txn) error {
		if !t.personalAgentDecision() || t.actor != ds.personActorFor(ctx, t.onBehalfOf) {
			return fmt.Errorf("%w: ending a sandbox requires its owner", substrate.ErrForbidden)
		}
		return draft.reserve(t, taskID, ifVersion)
	}); err != nil {
		return err
	}
	refused := draft.discard(ctx, ds)
	now := map[string]any{"phase": draftClosed}
	if refused != nil {
		if draft.unseen == 0 {
			return refused
		}
		// The owner sees what the refusal is about, and can decide again.
		now = map[string]any{"phase": "edited", "revision": draft.unseen}
	}

	// Once the worker confirms disposal the result belongs in history even
	// if the requesting browser disconnects before the patch commits.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := ds.runRecordTx(recordCtx, actor, exemptConversation, func(t *txn) error {
		_, err := t.patch(eref{Kind: vocabulary.KindLLMTask, ID: taskID}, substrate.PatchInput{IfVersion: &ifVersion, Properties: now})
		return err
	}); err != nil {
		return err
	}
	return refused
}

type workspaceClose struct {
	task, thread *erow
	root, env    string
	reserved     bool
	unseen       int // the worker's revision, where its files may differ from the recorded one's
}

func (d *workspaceClose) reserve(t *txn, taskID string, version int64) error {
	load := func(kind, id string) (*erow, error) {
		row, err := t.loadRow(eref{Kind: kind, ID: id}, false)
		if err != nil {
			return nil, err
		}
		if row == nil || row.DeletedAt != nil {
			return nil, fmt.Errorf("%w: sandbox record unavailable", substrate.ErrNotFound)
		}
		return row, nil
	}
	task, err := load(vocabulary.KindLLMTask, taskID)
	if err != nil {
		return err
	}
	if checkCAS(task, &version) != nil {
		return fmt.Errorf("%w: the draft changed since you looked at it. Look at it again, then decide", substrate.ErrConflict)
	}
	remote := propString(task, "remoteId")
	wid := propRefID(task.Props["workspace"])
	if propString(task, "operation") != "workspace_open" || intFrom(task.Props["revision"]) < 1 ||
		!workerDraftID.MatchString(remote) || workerTaskID(wid, remote) != task.ID {
		return fmt.Errorf("%w: select the original sandbox draft", substrate.ErrValidation)
	}
	switch propString(task, "phase") {
	case "opened", "edited", "checked", "verified", "failed", "interrupted", "check interrupted", "check failed", "base changed", "completed", "published":
	default:
		return fmt.Errorf("%w: only idle drafts can be discarded", substrate.ErrConflict)
	}
	if expiry, exists := task.Props["expiresAt"]; exists {
		if deadline, ok := parseWatchTime(expiry); !ok || !t.now.Before(deadline) {
			return fmt.Errorf("%w: the sandbox draft expired", substrate.ErrConflict)
		}
	}
	workspace, err := load(vocabulary.KindLLMWorkspace, wid)
	if err != nil {
		return err
	}
	thread, err := load(typeThread, propRefID(task.Props[msgRelThread]))
	if err != nil {
		return err
	}
	root, err := load(typeThread, propRefID(workspace.Props[msgRelThread]))
	if err != nil {
		return err
	}
	agent := propRefID(task.Props["agent"])
	d.env = propRefID(workspace.Props["environment"])
	if d.env == "" || agent == "" || agent != propRefID(workspace.Props["agent"]) || agent != propRefID(thread.Props["agent"]) ||
		propString(root, "mode") != agentModeChat || propRefID(root.Props[threadRelPare]) != "" ||
		(thread.ID != root.ID && (propString(thread, "mode") != agentModeSubagent || propRefID(thread.Props[threadRelPare]) != root.ID)) {
		return fmt.Errorf("%w: sandbox ownership changed", substrate.ErrForbidden)
	}
	for _, row := range []*erow{thread, root} {
		held, ok := storedHoldersOf(row.Props[propHeldTo])
		if !ok || held.onBehalfOf != actorID(t.actor) || threadEnvironment(row) != d.env ||
			propString(row, "environmentBinding") == "" || propString(row, "environmentBinding") != propString(root, "environmentBinding") {
			return fmt.Errorf("%w: only the original owner can close a bound sandbox", substrate.ErrForbidden)
		}
		if _, running := t.ds.runningThreads.Load(row.ID); running || propString(row, "status") == threadRunning {
			return fmt.Errorf("%w: wait for the thread to stop", substrate.ErrConflict)
		}
	}
	if _, busy := t.ds.closingWorkspaces.LoadOrStore(root.ID, struct{}{}); busy {
		return fmt.Errorf("%w: a sandbox in this thread is closing", substrate.ErrConflict)
	}
	d.task, d.thread, d.root, d.reserved = task, thread, root.ID, true
	return nil
}

func (d *workspaceClose) discard(ctx context.Context, ds *dataset) error {
	// An approved operation can outlive the turn that requested it.
	for _, filter := range []substrate.Filter{
		{Kinds: []string{vocabulary.KindLLMApproval}, Properties: map[string]substrate.Cond{
			msgRelThread:      {Eq: vocabulary.RecordPath(typeThread, d.root)},
			propApprovalState: {In: []any{approvalPending, approvalApproved, approvalRunning}},
		}},
		// A pull request is followed without its sandbox.
		{Kinds: []string{vocabulary.KindLLMWatch}, Properties: map[string]substrate.Cond{
			"rootThread": {Eq: vocabulary.RecordPath(typeThread, d.root)}, "state": {Eq: watchStateActive},
			"kind": {In: []any{watchKindSandboxCheck, watchKindSandboxExec}},
		}},
	} {
		page, err := ds.List(ctx, substrate.Query{Filter: filter, First: 1})
		if err != nil {
			return err
		}
		if len(page.Records) != 0 {
			return fmt.Errorf("%w: settle approvals and watches in this thread first", substrate.ErrConflict)
		}
	}
	ctx, err := ds.heldBy(ctx, typeThread, d.thread.ID)
	if err != nil {
		return err
	}
	ag, err := ds.registry().ResolveAgent(propRefID(d.task.Props["agent"]))
	if err != nil {
		return err
	}
	l := &agentLoop{ds: ds, ag: ag, threadID: d.thread.ID, in: agentInvocation{
		root: d.root, environment: d.env, environmentBinding: propString(d.thread, "environmentBinding"),
	}}
	server, err := d.connection(ctx, l)
	if err != nil {
		return err
	}
	scope, err := l.workerScope(ctx, server)
	if err != nil {
		return err
	}
	if workerWorkspaceID(scope) != propRefID(d.task.Props["workspace"]) {
		return fmt.Errorf("%w: sandbox scope changed", substrate.ErrForbidden)
	}
	// Disposal here is the owner's decision. Keep the connection's policy
	// without requiring permission for the model to request disposal.
	if !closesOnlyIdle(server) {
		return fmt.Errorf("%w: update the sandbox worker and refresh its tools", substrate.ErrConflict)
	}
	remote, _ := findDiscoveredMCPTool(server, "workspace_close")
	tool := mcpServerForAgent(server, ag).resolve(remote)
	if ag.Identity() == helperAgent && d.thread.ID != d.root {
		tool = ownersTool(server, "workspace_close") // Helpers deliberately cannot request disposal.
	}
	if tool == nil || tool.approval != vocabulary.FunctionApprovalRequired {
		return fmt.Errorf("%w: sandbox disposal blocked by policy", substrate.ErrForbidden)
	}
	revision, err := d.currentRevision(ctx, l, server)
	if err != nil {
		return err
	}
	if _, closed := l.closeIdle(ctx, server, tool, propString(d.task, "remoteId"), revision); !closed {
		return fmt.Errorf("%w: sandbox disposal was not confirmed, check the current draft", substrate.ErrConflict)
	}
	return nil
}

// ownersTool is a sandbox's tool for what its owner decided, whatever the agent
// may ask for. The connection's policy still applies.
func ownersTool(server *erow, name string) *resolvedMCPTool {
	remote, found := findDiscoveredMCPTool(server, name)
	if !found {
		return nil
	}
	return agentMCPServer{
		row: server, prefix: mcpServerPrefix(server), policy: mcpPolicyMap(server),
		entries: []vocabulary.MCPToolsFrom{{Tools: []string{name}}},
	}.resolve(remote)
}

// currentRevision is the revision to discard the draft at. A run that was cut
// off leaves the worker at a later one than the record. The worker answers a
// read at an earlier revision only while the files are the same, so anything
// else may be an edit that the owner was never shown, and is refused once.
func (d *workspaceClose) currentRevision(ctx context.Context, l *agentLoop, server *erow) (int, error) {
	task, known := propString(d.task, "remoteId"), intFrom(d.task.Props["revision"])
	status, read := ownersTool(server, "workspace_status"), ownersTool(server, "workspace_read")
	if status == nil {
		return known, nil
	}
	raw, _, ok := l.invokeRawMCPTool(ctx, server, status, map[string]any{})
	answer, _, _ := decodeWorkspaceResult(raw)
	draft, _ := answer["checkpoint"].(map[string]any)
	current := intFrom(draft["revision"])
	if !ok || draft["task"] != task || current <= known {
		return known, nil // The worker decides.
	}
	if answer["checkRunning"] == true {
		return 0, fmt.Errorf("%w: a check or command still runs in this draft. Stop it or wait for its end, then try again", substrate.ErrConflict)
	}
	if read != nil {
		if _, _, same := l.invokeRawMCPTool(ctx, server, read, map[string]any{"task": task, "revision": known}); same {
			return current, nil
		}
	}
	d.unseen = current
	return 0, fmt.Errorf("%w: nothing was discarded. The draft may hold changes that this page did not show. To discard them too, end the sandbox again", substrate.ErrConflict)
}

// connection is where the draft is discarded. A machine knows a draft by its
// conversation, so its owner can end one that a new command, key or user of
// the same machine, or another runtime, parted from its conversation.
// Elsewhere the agent still has to have its access.
func (d workspaceClose) connection(ctx context.Context, l *agentLoop) (*erow, error) {
	denied := fmt.Errorf("%w: sandbox access changed", substrate.ErrForbidden)
	_, _, on := boundTo(l.in.environmentBinding)
	if on == "" {
		server, status, err := l.liveMCPTool(ctx, d.env, "workspace_status")
		if err != nil || !status.sandbox || !status.registered || status.approval != mcpApprovalNone || status.effect != vocabulary.FunctionEffectRead {
			return nil, denied
		}
		return server, nil
	}
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: d.env})
	if err != nil {
		return nil, err
	}
	if env == nil || env.DeletedAt != nil || propRefID(env.Props["environmentProvider"]) != on {
		return nil, denied
	}
	server, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: d.env})
	if err != nil {
		return nil, err
	}
	if server == nil || server.DeletedAt != nil || propString(server, "url") != machine.URL(d.env) || propString(server, "preset") != "sandbox" {
		return nil, denied
	}
	_, err = l.ds.machineLink(ctx, d.env)
	return server, err
}

// closesOnlyIdle says whether a worker knows idleOnly: one that does not would
// discard a draft in use.
func closesOnlyIdle(server *erow) bool {
	tool, found := findDiscoveredMCPTool(server, "workspace_close")
	properties, _ := tool.InputSchema["properties"].(map[string]any)
	idle, _ := properties["idleOnly"].(map[string]any)
	return found && idle["type"] == "boolean"
}

// closeIdle has the worker discard a draft that nothing uses, and answers what
// the worker said and whether the draft is gone. The worker checks task, revision, active commands and
// publication under one lock: a separate status poll could race a new command.
func (l *agentLoop) closeIdle(ctx context.Context, server *erow, tool *resolvedMCPTool, task string, revision int) (string, bool) {
	raw, _, ok := l.invokeRawMCPTool(ctx, server, tool, map[string]any{"task": task, "revision": revision, "idleOnly": true})
	body, _, _ := decodeWorkspaceResult(raw)
	return raw, ok && body["discarded"] == true && body["actorCleanupPending"] != true
}

// closeEmptyDraft runs a workspace_close that asks for no approval, because a
// person's conversation in Auto ends a draft that holds nothing. closed is
// false for every other call, which then waits for the owner as before.
//
// The worker counts every edit in the checkpoint, a kept change of a command
// and a refreshed base included, and every one advances the revision. So the
// close, held to the revision that the count was read at, finds the draft as it
// was. idleOnly has the worker refuse one in use or with an unconfirmed
// publication.
func (l *agentLoop) closeEmptyDraft(ctx context.Context, row *erow, tool *resolvedMCPTool, args map[string]any) (out string, ok, closed bool) {
	if !tool.closesEmpty || l.in.autonomy != autonomyAuto || !l.personalTurn(ctx) || !closesOnlyIdle(row) {
		return "", false, false
	}
	_, status, err := l.liveMCPTool(ctx, row.ID, "workspace_status")
	if err != nil || status.approval != mcpApprovalNone || status.effect != vocabulary.FunctionEffectRead {
		return "", false, false
	}
	raw, _, answered := l.invokeRawMCPTool(ctx, row, status, map[string]any{})
	if !answered {
		return "", false, false
	}
	answer, _, _ := decodeWorkspaceResult(raw)
	draft, _ := answer["checkpoint"].(map[string]any)
	task, _ := draft["task"].(string)
	revision := intFrom(draft["revision"])
	if task == "" || revision < 1 || args["task"] != task || args["revision"] != draft["revision"] ||
		draft["edits"] != 0.0 || draft["pullRequest"] != nil || draft["publishAttempts"] != nil ||
		answer["publishedHead"] != nil || answer["checkRunning"] == true {
		return "", false, false
	}
	if raw, closed = l.closeIdle(ctx, row, tool, task, revision); !closed {
		return "", false, false
	}
	out, ok = l.settleMCPCall(ctx, row, tool, args, raw, false, nil)
	return out, ok, true
}

// What a conversation is told of the draft whose pull request was merged.
const (
	mergeEndedDraft = "Its draft ended with it: workspace_open starts one for a next change."
	mergeKeptDraft  = "Its draft is still there and may hold changes that were not merged: compare workspace_diff with the pull request, and tell the owner of any. " +
		"It ends by itself, so ask to discard it only when a next change needs a new one."
)

// endMergedDraft discards the draft of a pull request that was merged at a
// commit, and answers what to tell the conversation of it. It takes no
// approval, because a draft with anything the merge lacks stays: the worker
// refuses one that has more than its last publication, and the merge has to
// have that publication, which may have arrived too late for it.
func (l *agentLoop) endMergedDraft(ctx context.Context, watch *erow, merged string) string {
	serverID, task := propRefID(watch.Props["server"]), propString(watch, "remoteTask")
	server, tool, err := l.liveMCPTool(ctx, serverID, "workspace_close")
	if err != nil || !closesOnlyIdle(server) {
		return mergeKeptDraft
	}
	_, status, err := l.liveMCPTool(ctx, serverID, "workspace_status")
	if err != nil {
		return mergeKeptDraft
	}
	raw, _, ok := l.invokeRawMCPTool(ctx, server, status, map[string]any{})
	if !ok {
		return mergeKeptDraft
	}
	answer, _, _ := decodeWorkspaceResult(raw)
	draft, _ := answer["checkpoint"].(map[string]any)
	if draft["task"] != task {
		return "" // It ended before.
	}
	pr, _ := draft["pullRequest"].(map[string]any)
	published, _ := pr["commit"].(string)
	if !l.mergeHas(ctx, server, merged, published) {
		return mergeKeptDraft
	}
	if _, closed := l.closeIdle(ctx, server, tool, task, intFrom(draft["revision"])); !closed {
		return mergeKeptDraft
	}
	if id := propRefID(watch.Props["task"]); id != "" {
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := l.ds.runRecordTx(recordCtx, l.actor, exemptConversation, func(t *txn) error {
			_, err := t.patch(eref{Kind: vocabulary.KindLLMTask, ID: id}, substrate.PatchInput{Properties: map[string]any{"phase": draftMerged}})
			return err
		}); err != nil {
			l.ds.svc.log.Warn("substrate: the end of a merged draft was not recorded", "watch", watch.ID, "error", err)
		}
	}
	return mergeEndedDraft
}

// mergedDraftCI answers workspace_ci for a draft that ended when its pull
// request was merged, or "" for any other draft, which its worker answers for.
// The draft's record is found by the scope its worker knew it by, so nobody
// reads a pull request here that the worker would not have named to them.
func (l *agentLoop) mergedDraftCI(ctx context.Context, server *erow, args map[string]any) (string, error) {
	scope, _ := args["_scope"].(string)
	task, _ := args["task"].(string)
	if scope == "" || !workerDraftID.MatchString(task) {
		return "", nil
	}
	id := workerTaskID(workerWorkspaceID(scope), task)
	draft, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMTask, ID: id})
	if err != nil {
		return "", err
	}
	if draft == nil || draft.DeletedAt != nil || propString(draft, "phase") != draftMerged {
		return "", nil
	}
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return "", err
	}
	var watch *erow
	for _, row := range rows {
		last, _ := row.Props["lastChecks"].(map[string]any)
		if propRefID(row.Props["task"]) == id && propRefID(row.Props["server"]) == server.ID &&
			propString(row, "kind") == watchKindGitHubCI && last["merged"] == true {
			watch = row
		}
	}
	if watch == nil {
		return "", nil
	}
	answer, err := l.readMergedPull(ctx, server, watch, args["includeReviews"] == true)
	if err != nil {
		return "", fmt.Errorf("the draft ended when its pull request was merged. What was last read of it is %q, and it cannot be read again: %w. Tell the owner that, and do not read GitHub by hand", propString(watch, "lastSummary"), err)
	}
	answer["note"] = "The draft ended when this pull request was merged. " +
		"Tell the owner how its checks stand, and do not look for the cause of one that has nothing to do with the change. " +
		"workspace_open starts a draft for a next change."
	return toolJSON(answer), nil
}

// readMergedPull reads the pull request that a watch followed to its merge, in
// the repository it was followed in.
func (l *agentLoop) readMergedPull(ctx context.Context, server, watch *erow, reviews bool) (map[string]any, error) {
	if _, err := l.workerScope(ctx, server); err != nil {
		return nil, err
	}
	grant := l.githubGrant(ctx, server)
	if grant == nil {
		return nil, errAccountUnavailable
	}
	if grant.Project != propString(watch, "repository") {
		return nil, errors.New("the sandbox is bound to another repository now")
	}
	base := propString(watch, "baseSha")
	if base == "" {
		return nil, errors.New("only the draft's sandbox knew what it was published on")
	}
	client, err := l.githubReader(ctx, server)
	if err != nil {
		return nil, err
	}
	read, err := client.ChecksDetailed(ctx, propString(watch, "remoteTask"), base, agentgithub.Detail{Reviews: reviews, Logs: true})
	if err != nil {
		return nil, err
	}
	answer, _ := read.(map[string]any)
	if pr, _ := answer["pullRequest"].(agentgithub.PullRequest); pr.Number != intFrom(watch.Props["prNumber"]) {
		return nil, errors.New("GitHub did not answer with this pull request")
	}
	return answer, nil
}

// mergeHas says whether what was merged has the published commit. Somebody may
// have added to the branch, as GitHub's button that updates it does.
func (l *agentLoop) mergeHas(ctx context.Context, server *erow, merged, published string) bool {
	if published == merged {
		return true
	}
	client, err := l.githubReader(ctx, server)
	return err == nil && client.Contains(ctx, merged, published)
}
