package engine

// THE PLAN AFTER THE REPLY (decision record 0352). An agent's person follows
// its work in the plan it keeps (agenttask.go). An agent that has finished
// writes its report and forgets the plan, whose steps then wait for nothing.
// So a run that ends with a reply is asked for its plan once more before it
// settles, where it did or was told anything since it saved one.
//
// The call and its answer are no part of the conversation: the reply stays its
// last word, and a later run is shown the plan as it stands (showPlans).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/vocabulary"
)

// planAllowance bounds the call for the plan, as compactionAllowance does the
// summarizer's.
const planAllowance = time.Minute

const planAfterReply = "Your reply has reached the person, who follows this work in the plan %q. You did or were told more since you last saved a plan. " +
	"Save that one once more now, under the same name and with every step as it stands: `done` with its evidence, `skipped` where it is no longer needed, " +
	"`waiting` or `blocked` where something else has to happen first. Where nothing changed, save it as it is. " +
	"Make only this call: nobody reads what you write beside it."

// markPlan keeps planBehind after a batch of calls, told saying that the run
// was told something beside their answers. A save knows nothing of what the
// rest of its batch answered.
func (l *agentLoop) markPlan(batch []*toolRun, told bool) {
	saved := false
	for _, c := range batch {
		switch {
		case c.tool.builtin != vocabulary.AgentToolThreadTask:
			told = true
		case c.ok && c.args["op"] == "plan":
			saved = true
		}
	}
	l.planBehind = told || l.planBehind && !saved
}

// savePlanAtSettle asks for the plan the run's work has left behind, where
// messages end with the run's reply. The thread settles whatever comes of it.
func (l *agentLoop) savePlanAtSettle(ctx context.Context, messages []llm.Message) {
	plan, err := l.planLeftBehind(ctx)
	if err == nil && plan != "" {
		err = l.askForPlanAgain(ctx, append(messages, llm.Message{Role: llm.RoleUser, Content: fmt.Sprintf(planAfterReply, plan)}))
	}
	if err != nil && l.stopRequested() == "" {
		l.ds.svc.log.Warn("substrate: a plan was not saved after the reply", "thread", l.threadID, "error", err)
	}
}

// askForPlanAgain makes the call and carries out the save in its answer, and
// nothing else the answer asks for.
func (l *agentLoop) askForPlanAgain(ctx context.Context, messages []llm.Message) error {
	if err := l.admitted(ctx); err != nil {
		return err
	}
	if err := l.extendLease(ctx, planAllowance); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, planAllowance)
	defer cancel()
	// The run's own request otherwise, so that it is read from the cache.
	res, err := l.client.Complete(ctx, l.turnRequest(l.fitToolResults(messages), false), nil)
	if res != nil {
		// Usage beside a failure was billed all the same.
		l.charge(res.Usage)
	}
	if err != nil {
		return err
	}
	for _, call := range res.ToolCalls {
		c := &toolRun{call: call, tool: l.byName[call.Name]}
		if c.tool.builtin != vocabulary.AgentToolThreadTask || json.Unmarshal([]byte(call.Arguments), &c.args) != nil || c.args["op"] != "plan" {
			continue
		}
		if out, ok := l.dispatch(ctx, c); !ok {
			return errors.New(out)
		}
		return nil
	}
	return errors.New("the agent did not save it")
}

// planLeftBehind is the name of the unfinished plan saved last, where the run
// left it behind and no other run is about to start, or "".
func (l *agentLoop) planLeftBehind(ctx context.Context) (string, error) {
	// A review that holds every write would ask the person for this one too.
	if !l.planBehind || l.in.mode != agentModeChat || l.in.autonomy == autonomyPlan ||
		needsReview(l.in.autonomy, false, false) || len(l.queuedIDs()) > 0 {
		return "", nil
	}
	plans, err := l.currentPlans(ctx)
	if err != nil || len(plans) == 0 {
		return "", err
	}
	if soon, err := l.ds.wakesSoon(ctx, l.threadID); err != nil || soon {
		return "", err
	}
	name, _ := plans[0]["name"].(string)
	return name, nil
}

// wakesSoon reports whether the thread waits for something that starts its
// next run before long: a person's decision or answer, a job, or what a
// sandbox runs. That run can save the plan. A followed pull request is no such
// thing, since it can take days.
func (ds *dataset) wakesSoon(ctx context.Context, threadID string) (bool, error) {
	if ds.jobs.working(threadID) {
		return true, nil
	}
	thread, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil || thread == nil {
		return false, err
	}
	if n, _ := anyFloat(thread.Props[propThreadWaiting]); n > 0 {
		return true, nil
	}
	watches, err := ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	return slices.ContainsFunc(watches, func(w *erow) bool {
		return propRefID(w.Props["thread"]) == threadID && propString(w, "state") == watchStateActive && propString(w, "kind") != watchKindGitHubCI
	}), err
}
