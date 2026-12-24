package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// workspaceTake brings the draft of a helper into its caller's.
const workspaceTake = "workspace_take"

// takenScope is the draft that a workspace_take is for. The model names the
// helper's thread, and only one that this conversation's own thread opened
// counts. The scope is made as the helper's own calls have it, from this person
// and this connection, so no draft of another one can come out.
func (l *agentLoop) takenScope(ctx context.Context, row *erow, args map[string]any) (thread *erow, scope string, err error) {
	if l.ag.Identity() == helperAgent {
		return nil, "", errors.New("a helper works on its own draft. The agent that called it takes it from there")
	}
	id, _ := args["thread"].(string)
	if id == "" {
		return nil, "", errors.New("name the thread of the helper, as its result has it")
	}
	thread, err = l.ds.loadRowDB(ctx, eref{Kind: typeThread, ID: id})
	if err != nil {
		return nil, "", err
	}
	if thread == nil || thread.DeletedAt != nil || l.threadID == "" || propRefID(thread.Props[threadRelPare]) != l.threadID {
		return nil, "", fmt.Errorf("thread %s was not opened from this conversation, and only the draft of a helper that was can be taken", id)
	}
	if agent := propRefID(thread.Props["agent"]); agent != helperAgent {
		return nil, "", fmt.Errorf("thread %s is %s's, and only a helper has a draft of its own to take", id, cmp.Or(agent, "nobody"))
	}
	held, ok := storedHoldersOf(thread.Props[propHeldTo])
	if !ok || held.onBehalfOf != actorID(substrate.OnBehalfOfFrom(ctx)) {
		return nil, "", fmt.Errorf("thread %s works for somebody else", id)
	}
	if env := threadEnvironment(thread); env != "" && env != row.ID {
		return nil, "", fmt.Errorf("thread %s worked in another sandbox", id)
	}
	return thread, l.draftScope(ctx, row, thread.ID, helperAgent), nil
}

// takeArgs puts the helper's draft into the worker's arguments, in place of the
// thread, which no worker is told.
func (l *agentLoop) takeArgs(ctx context.Context, row *erow, args map[string]any) error {
	thread, scope, err := l.takenScope(ctx, row, args)
	if err != nil {
		return err
	}
	if l.ds.jobs.follows(thread.ID) {
		// Its draft would end under the work it goes on with.
		return fmt.Errorf("the helper in thread %s is not done: it works, or waits for the owner's decision and then goes on by itself. Take its draft when its result has come", thread.ID)
	}
	if _, running := l.ds.runningThreads.Load(thread.ID); running || propString(thread, "status") == threadRunning {
		return fmt.Errorf("thread %s is still running. Take its draft when it has answered", thread.ID)
	}
	delete(args, "thread")
	args["_from"] = scope
	return nil
}

// endTakenDraft notes in the history that a helper's draft ended.
func (t *txn) endTakenDraft(scope, remote string) error {
	if !workerDraftID.MatchString(remote) {
		return nil
	}
	ref := eref{Kind: vocabulary.KindLLMTask, ID: workerTaskID(workerWorkspaceID(scope), remote)}
	draft, err := t.loadRow(ref, false)
	if err != nil || draft == nil || draft.DeletedAt != nil || draftGone(draft) {
		return err
	}
	_, err = t.patch(ref, substrate.PatchInput{Properties: map[string]any{"phase": draftClosed}})
	return err
}
