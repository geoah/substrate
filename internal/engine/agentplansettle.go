package engine

// THE PLAN AFTER THE REPLY (decision record 0352). An agent's person follows
// its work in the plan it keeps (agenttask.go). An agent that has finished
// writes its report and forgets the plan, whose steps then wait for nothing.
// So a run that ends with a reply is asked for its plan once more before it
// settles, where it did or was told anything since it saved one. A message to
// an idle conversation that it only answers is no such news: its person would
// pay for the call after every word on something else.
//
// A step the run itself saved as `working` is behind too: the reply was the
// work, and a run that ended works on nothing. One that an earlier run left so
// is not, for the same price, and `waiting`, `blocked` and `pending` can be true
// after a reply.
//
// The call and its answer are no part of the conversation: the reply stays its
// last word, and a later run is shown the plan as it stands (showPlans).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// planAllowance bounds the call for the plan, as compactionAllowance does the
// summarizer's.
const planAllowance = time.Minute

// planAfterReply asks for a plan, by its name, why it is asked for and what
// holds where there is nothing to change.
const planAfterReply = "Your reply has reached the person, who follows this work in the plan %q. %s " +
	"Save that one once more now, under the same name and with every step as it stands: `done` with its evidence, `skipped` where it is no longer needed, " +
	"`waiting` or `blocked` where something else has to happen first. %s " +
	"Make this one call, which is allowed whatever you were told of your tools, and no other. Nobody reads what you write beside it."

// planQuestion asks for a plan the work moved on from, or, with working, for
// one whose last save says that the run still works on a step.
func planQuestion(plan string, working bool) string {
	if working {
		return fmt.Sprintf(planAfterReply, plan, "You saved it with a step at `working`, and with your reply this run has ended.",
			"No step is `working` any more.")
	}
	return fmt.Sprintf(planAfterReply, plan, "You did or were told more since you last saved a plan.", "Where nothing changed, save it as it is.")
}

// markPlan keeps planBehind and plansSaved after a batch of calls, told saying that the run
// was told something beside their answers. A save knows nothing of what the
// rest of its batch answered, and one that failed had something to say.
func (l *agentLoop) markPlan(batch []*toolRun, told bool) {
	saved := false
	for _, c := range batch {
		switch {
		case c.tool.builtin != vocabulary.AgentToolThreadTask || !c.ok:
			told = true
		case c.args["op"] == "plan":
			saved = true
			name, _ := c.args["name"].(string)
			l.plansSaved = append(l.plansSaved, strings.TrimSpace(name))
		}
	}
	l.planBehind = told || l.planBehind && !saved
}

// savePlanAtSettle asks for the plan the run's work has left behind, where
// messages end with the run's reply. The thread settles whatever comes of it.
func (l *agentLoop) savePlanAtSettle(ctx context.Context, messages []llm.Message) {
	plan, working, err := l.planLeftBehind(ctx)
	if err == nil && plan != "" {
		err = l.askForPlanAgain(ctx, plan, append(messages, llm.Message{Role: llm.RoleUser, Content: planQuestion(plan, working)}))
	}
	if err != nil && l.stopRequested() == "" {
		l.ds.svc.log.Warn("substrate: a plan was not saved after the reply", "thread", l.threadID, "error", err)
	}
}

// askForPlanAgain makes the call and carries out the save of that plan in its
// answer, and nothing else the answer asks for.
func (l *agentLoop) askForPlanAgain(ctx context.Context, plan string, messages []llm.Message) error {
	if err := l.admitted(ctx); err != nil {
		return err
	}
	if err := l.extendLease(ctx, planAllowance); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, planAllowance)
	defer cancel()
	// The run's own request otherwise, so that it is read from the cache. It
	// streams to nobody: a provider may refuse a long answer in one piece.
	var res *llm.Result
	for {
		var err error
		res, err = l.client.Complete(ctx, l.turnRequest(l.fitToolResults(messages), false), func(llm.Delta) {})
		if res != nil {
			// Usage beside a failure was billed all the same.
			l.charge(res.Usage)
		}
		if err == nil {
			break
		}
		if !errors.Is(err, llm.ErrThinkingRefused) || !l.dropThinking(messages) {
			return err
		}
	}
	for _, call := range res.ToolCalls {
		c := &toolRun{call: call, tool: l.byName[call.Name]}
		if c.tool.builtin != vocabulary.AgentToolThreadTask || json.Unmarshal([]byte(call.Arguments), &c.args) != nil {
			continue
		}
		if name, _ := c.args["name"].(string); c.args["op"] != "plan" || strings.TrimSpace(name) != plan {
			continue
		}
		if out, ok := l.dispatch(ctx, c); !ok {
			return errors.New(out)
		}
		return nil
	}
	return errors.New("the agent did not save it")
}

// planLeftBehind is the name of the newest plan that is not finished, where
// the run left it behind, or else, with working, of the newest one the run
// saved with a step it works on. It is "" for none, and where another run is
// about to start.
func (l *agentLoop) planLeftBehind(ctx context.Context) (name string, working bool, err error) {
	// A review that holds every write would ask the person for this one too.
	if !l.planBehind && len(l.plansSaved) == 0 || l.in.mode != agentModeChat || l.in.autonomy == autonomyPlan ||
		needsReview(l.in.autonomy, false, false) || l.waitsInQueue() {
		return "", false, nil
	}
	plans, err := l.currentPlans(ctx)
	if err != nil {
		return "", false, err
	}
	working = !l.planBehind
	at := slices.IndexFunc(plans, func(plan map[string]any) bool {
		name, _ = plan["name"].(string)
		return !working || slices.Contains(l.plansSaved, name) && worksOnStep(plan["steps"])
	})
	if at < 0 {
		return "", false, nil
	}
	if soon, err := l.wakesSoon(ctx); err != nil || soon {
		return "", false, err
	}
	return name, working, nil
}

// worksOnStep reports whether one of a plan's steps is `working`.
func worksOnStep(steps any) bool {
	list, _ := steps.([]any)
	return slices.ContainsFunc(list, func(raw any) bool {
		step, _ := raw.(map[string]any)
		return step["status"] == "working"
	})
}

// wakesSoon reports whether something starts the thread's next run before
// long, which can then save the plan: a job, a report this run has not read,
// something it put to its person that is still open, or what a sandbox runs. A
// followed pull request does not, since it can take days, and neither does
// what an earlier run left open.
func (l *agentLoop) wakesSoon(ctx context.Context) (soon bool, err error) {
	if l.ag.Resume == vocabulary.AgentResumeNever {
		return false, nil
	}
	// First, since a job stops working once its report is written.
	if l.ds.jobs.working(l.threadID) {
		return true, nil
	}
	err = l.ds.pushRead(ctx, func(t *txn) error {
		// As the settle finds the report it starts the next run from.
		unread, _, err := t.firstResolution(l.threadID, l.unreadFrom, l.consumedRows())
		if soon = unread != ""; soon || err != nil {
			return err
		}
		for _, item := range l.raisedItems() {
			if soon, err = t.stillOpen(item); soon || err != nil {
				return err
			}
		}
		watches, err := l.ds.liveRowsOn(ctx, t.tx, vocabulary.KindLLMWatch)
		soon = slices.ContainsFunc(watches, func(w *erow) bool {
			return propRefID(w.Props["thread"]) == l.threadID && propString(w, "state") == watchStateActive && propString(w, "kind") != watchKindGitHubCI
		})
		return err
	})
	return soon, err
}

// stillOpen reports whether what a run put to its person has yet to report
// back, as an approval has until its call ended.
func (t *txn) stillOpen(item substrate.PushItem) (bool, error) {
	row, err := t.loadRow(eref{Kind: item.Kind, ID: item.ID}, false)
	if err != nil || row == nil || row.DeletedAt != nil {
		return false, err
	}
	if item.Kind == vocabulary.KindLLMApproval {
		return propString(row, "reportedAt") == "", nil
	}
	w := waitingKinds[item.Kind]
	return row.States[w.machine] == w.state, nil
}
