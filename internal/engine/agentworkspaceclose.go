package engine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

var workerDraftID = regexp.MustCompile(`^[a-f0-9]{32}$`)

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
	if err := draft.discard(ctx, ds); err != nil {
		return err
	}

	// Once the worker confirms disposal the result belongs in history even
	// if the requesting browser disconnects before the patch commits.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return ds.runRecordTx(recordCtx, actor, exemptConversation, func(t *txn) error {
		_, err := t.patch(eref{Kind: vocabulary.KindLLMTask, ID: taskID}, substrate.PatchInput{
			IfVersion: &ifVersion, Properties: map[string]any{"phase": "closed"},
		})
		return err
	})
}

type workspaceClose struct {
	task, thread *erow
	root, env    string
	reserved     bool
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
	if err := checkCAS(task, &version); err != nil {
		return err
	}
	remote := propString(task, "remoteId")
	wid := propRefID(task.Props["workspace"])
	if propString(task, "operation") != "workspace_open" || intFrom(task.Props["revision"]) < 1 ||
		!workerDraftID.MatchString(remote) || workerTaskID(wid, remote) != task.ID {
		return fmt.Errorf("%w: select the original sandbox draft", substrate.ErrValidation)
	}
	switch propString(task, "phase") {
	case "opened", "edited", "checked", "verified", "failed", "interrupted", "check interrupted", "check failed", "base changed", "completed":
	default:
		return fmt.Errorf("%w: only idle unpublished drafts can be discarded", substrate.ErrConflict)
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

func (d workspaceClose) discard(ctx context.Context, ds *dataset) error {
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
	server, status, err := l.liveMCPTool(ctx, d.env, "workspace_status")
	if err != nil || !status.sandbox || !status.registered || status.approval != mcpApprovalNone || status.effect != vocabulary.FunctionEffectRead {
		return fmt.Errorf("%w: sandbox access changed", substrate.ErrForbidden)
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
	remote, found := findDiscoveredMCPTool(server, "workspace_close")
	properties, _ := remote.InputSchema["properties"].(map[string]any)
	idle, _ := properties["idleOnly"].(map[string]any)
	if !found || idle["type"] != "boolean" {
		return fmt.Errorf("%w: update the sandbox worker and refresh its tools", substrate.ErrConflict)
	}
	owner := mcpServerForAgent(server, ag)
	if ag.Identity() == vocabulary.PackageAssistant+"/helper" && d.thread.ID != d.root {
		// Helpers deliberately cannot request disposal. This selector lives
		// in this owner's request only, and still applies the worker policy.
		owner.entries = []vocabulary.MCPToolsFrom{{Tools: []string{"workspace_close"}, Effect: []string{vocabulary.FunctionEffectExternal}}}
	}
	tool := owner.resolve(remote)
	if tool == nil || tool.approval != vocabulary.FunctionApprovalRequired {
		return fmt.Errorf("%w: sandbox disposal blocked by policy", substrate.ErrForbidden)
	}
	// The worker checks task, revision, active commands and publication
	// under one lock. A separate status poll could race a new command.
	raw, _, ok := l.invokeRawMCPTool(ctx, server, tool, map[string]any{
		"task": propString(d.task, "remoteId"), "revision": intFrom(d.task.Props["revision"]), "idleOnly": true,
	})
	body, _, _ := decodeWorkspaceResult(raw)
	if !ok || body["discarded"] != true || body["actorCleanupPending"] == true {
		return fmt.Errorf("%w: sandbox disposal was not confirmed, check the current draft", substrate.ErrConflict)
	}
	return nil
}
