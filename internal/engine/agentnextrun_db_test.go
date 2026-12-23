package engine

// Work larger than one chat run goes on by itself (decision 0346,
// agentnextrun.go): a run that reaches a limit while its plan has open steps
// ends without a last reply, and the thread resumes in a next run, until the
// plan is done, stops moving, or its person says otherwise.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const planner = shopPackage + "/buyer"

// openPlannerDataset is an agent that keeps plans, under these budgets.
func openPlannerDataset(t *testing.T, budgets map[string]any) (*dataset, *fakeLLM) {
	t.Helper()
	ds, fake := openThreadTaskDataset(t)
	mustPatchInternal(t, ds, kindAgent, planner, map[string]any{"budgets": budgets})
	return ds, fake
}

// savesPlan is a model turn that saves the dinner plan with these statuses.
func savesPlan(statuses ...string) fakeTurn {
	steps := make([]any, len(statuses))
	for i, status := range statuses {
		steps[i] = map[string]any{"label": fmt.Sprintf("Step %d", i+1), "status": status}
	}
	return fakeTurn{calls: []fakeCall{{"threadtask", toolJSON(map[string]any{"op": "plan", "name": "dinner", "goal": "Plan dinner", "steps": steps})}}}
}

// saysNext is the turn with a word on what comes next in its save.
func saysNext(turn fakeTurn, next string) fakeTurn {
	args := strings.TrimSuffix(turn.calls[0].args, "}") + `,"next":` + toolJSON(next) + "}"
	return fakeTurn{calls: []fakeCall{{turn.calls[0].name, args}}}
}

// readsPlans is a model turn that works and moves no plan.
var readsPlans = fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"list"}`}}}

// nextRuns are the thread's rows that started a run by themselves.
func nextRuns(t *testing.T, ds *dataset, thread string) []*nextRun {
	t.Helper()
	var out []*nextRun
	for _, m := range systemMessages(t, ds, thread) {
		if next, ok := workContinuedRow(msgRoleSystem, m["content"].(string)); ok {
			out = append(out, next)
		}
	}
	return out
}

// settledOn waits until the thread's last run settled with status and reply.
func settledOn(t *testing.T, ds *dataset, thread, status, reply string) {
	t.Helper()
	waitUntil(t, fmt.Sprintf("the thread to settle %s on %q", status, reply), func() bool {
		_, live := ds.runningThreads.Load(thread)
		props := threadProps(t, ds, thread)
		said, _ := props[propThreadLastReply].(string)
		return !live && props["status"] == status && said == reply
	})
}

// extends fails unless the later call's messages begin with all of the
// earlier's: the prefix a provider serves from its cache.
func extends(t *testing.T, earlier, later map[string]any) {
	t.Helper()
	a, b := requestMessages(earlier), requestMessages(later)
	if len(a) >= len(b) {
		t.Fatalf("a call of %d messages does not extend one of %d", len(b), len(a))
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			t.Fatalf("message %d changed between two calls:\n%s\n%s", i, toolJSON(a[i]), toolJSON(b[i]))
		}
	}
}

// noSlot has the person run as many chat turns as they may, so that work
// that goes on waits until a slot is given back.
func noSlot(ds *dataset) (giveBack func()) {
	person := ds.turnPerson(substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson))
	for range ds.svc.chatTurnsPerPerson {
		ds.chatTurns.take(person, 2*ds.svc.chatTurnsPerPerson)
	}
	return func() { ds.resumeWaiting(ds.chatTurns.give(person)) }
}

// tellThread writes the row that a job of the thread ended, as its end does.
func tellThread(t *testing.T, ds *dataset, thread string) {
	t.Helper()
	if _, err := putReport(ds, thread, heldOf(threadProps(t, ds, thread)[propHeldTo])); err != nil {
		t.Fatal(err)
	}
}

// putReport writes the row that a job ended whose work was held to held.
func putReport(ds *dataset, thread string, held map[string]any) (id string, err error) {
	err = ds.runRecordTx(context.Background(), substrate.ActorSystem, exemptConversation, func(tx *txn) (err error) {
		id, err = tx.putThreadSystemRowID(thread, map[string]any{"event": "toolCompleted", "output": "done"}, nil, held)
		return err
	})
	return id, err
}

// settledAs has the thread read as if it settled so, that long ago.
func settledAs(t *testing.T, ds *dataset, thread string, ago time.Duration, props map[string]any) {
	t.Helper()
	settled := map[string]any{"finishedAt": nowUTC().Add(-ago).Format(time.RFC3339Nano)}
	maps.Copy(settled, props)
	if _, err := ds.db.ExecContext(t.Context(), `
		UPDATE records SET props = props - 'cause' - 'reason' - 'retryAfter' || $3::jsonb WHERE kind = $1 AND id = $2`,
		typeThread, thread, toolJSON(settled)); err != nil {
		t.Fatal(err)
	}
}

// goesOnAfter reports whether a failed run's error says its work goes on.
func goesOnAfter(err error) bool {
	var failure *substrate.AgentFailure
	return errors.As(err, &failure) && failure.Continues
}

func lastMessageText(req map[string]any) string {
	msgs := requestMessages(req)
	return strings.Join(messageParts(msgs[len(msgs)-1]), "\n")
}

// The run that reaches its turn limit keeps its tools to the end and says
// nothing. The next one starts by itself, reads why and where the plan
// stands, takes the agent's high-effort limits, and gives the reply.
func TestWorkGoesOnPastARunsTurnLimit(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3, "highEffortMaxTurns": 4})
	fake.script("cbuyer", savesPlan("working", "waiting"), readsPlans, readsPlans, readsPlans, savesPlan("done", "done"), fakeTurn{content: "Dinner is planned."})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || res.Status != threadOverBudget || res.Cause != substrate.CauseTurnLimit || !res.Continues || res.Reply != "" || res.Turns != 3 {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
	reqs := fake.requestsOf("cbuyer")
	if len(reqs) != 6 {
		t.Fatalf("%d model calls, want 6", len(reqs))
	}
	for i, req := range reqs[:5] {
		// No run is told of its end while its work goes on.
		if last := lastMessageText(req); req["tool_choice"] != nil || strings.HasPrefix(last, chatBudgetNudge) || last == chatAnswerNudge {
			t.Fatalf("call %d: tool_choice %v after %q", i, req["tool_choice"], last)
		}
	}
	// The next run has the limits of high effort, so its third turn is not its
	// last: it is told that one more follows.
	if last := reqs[5]; last["tool_choice"] != nil || lastMessageText(last) != chatBudgetNudge {
		t.Fatalf("the next run's third turn: tool_choice %v after %q", last["tool_choice"], lastMessageText(last))
	}
	went := nextRuns(t, ds, res.Thread)
	if len(went) != 1 || went[0].cause != substrate.CauseTurnLimit || went[0].continuation != 1 || went[0].openSteps != 2 ||
		!strings.HasPrefix(went[0].plan, vocabulary.KindLLMTask+"/") || went[0].planSteps == "" {
		t.Fatalf("the rows that started a run = %s", toolJSON(systemMessages(t, ds, res.Thread)))
	}
	if !requestCarries(reqs[3], nextRunAfterLimit+nextRunWork) {
		t.Fatalf("the next run opened with %q", lastMessageText(reqs[3]))
	}
	if at := planBlocks(reqs[3]); !slices.Equal(at, []int{len(requestMessages(reqs[3])) - 1}) {
		t.Fatalf("the next run's first call shows the plan at %v", at)
	}
	// Both runs extend one prefix, and every call the ones before it in its
	// run: nothing the provider cached or signed moved.
	for _, pair := range [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}} {
		extends(t, reqs[pair[0]], reqs[pair[1]])
	}
	if got := rolesByTurn(t, ds, res.Thread); !slices.Equal(got, []string{
		"user:Plan dinner", "assistant", "tool", "assistant", "tool", "assistant", "tool", msgRoleSystem, "assistant", "tool", "assistant", "tool", "assistant",
	}) {
		t.Fatalf("the thread's rows = %v", got)
	}
}

// Told that no turn with tools follows, a run that saves its plan has done
// what it was asked and ends there. On one more turn it would still read the
// notice, and might reply in the place of the work.
func TestARunToldToSaveItsPlanEndsOnceItHas(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	fake.script("cbuyer", readsPlans, savesPlan("working"), savesPlan("done"), fakeTurn{content: "Dinner is planned."})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || res.Status != threadOverBudget || res.Cause != substrate.CauseTurnLimit || !res.Continues || res.Reply != "" || res.Turns != 2 {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
	reqs := fake.requestsOf("cbuyer")
	if len(reqs) != 4 {
		t.Fatalf("%d model calls, want 4", len(reqs))
	}
	if got := lastMessageText(reqs[1]); got != chatBudgetNudge+" "+savePlanNudge {
		t.Fatalf("the notice = %q", got)
	}
	if requestCarries(reqs[2], chatBudgetNudge) {
		t.Fatalf("the next run reads the notice of the last: %v", conversation(t, reqs[2]))
	}
	if went := nextRuns(t, ds, res.Thread); len(went) != 1 || went[0].openSteps != 1 {
		t.Fatalf("the rows that started a run = %+v", went)
	}
}

// A request that grows long without a plan is asked for one while the run
// still has turns to follow it, once, and goes on in the same run.
func TestALongRequestIsAskedForItsPlanOnce(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 16})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	turns := func(n int) []fakeTurn { return slices.Repeat([]fakeTurn{readsPlans}, n) }
	run := func(thread string, script ...fakeTurn) (*substrate.AgentResult, []int) {
		t.Helper()
		before := len(fake.requestsOf("cbuyer"))
		fake.script("cbuyer", append(script, fakeTurn{content: "Dinner is planned."})...)
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Thread: thread, Message: "Plan dinner"}, nil)
		if err != nil || res.Status != threadOK || res.Reply != "Dinner is planned." {
			t.Fatalf("the run = %+v, %v", res, err)
		}
		var asked []int
		for i, req := range fake.requestsOf("cbuyer")[before:] {
			if lastMessageText(req) == askForPlan {
				asked = append(asked, i+1)
			}
		}
		return res, asked
	}

	// The work goes on past the notice, with a plan or without.
	res, asked := run("", append(turns(planAfterTurns), savesPlan("done"), readsPlans)...)
	if !slices.Equal(asked, []int{planAfterTurns}) || res.Turns != planAfterTurns+3 {
		t.Fatalf("asked on calls %v of %d turns", asked, res.Turns)
	}
	reqs := fake.requestsOf("cbuyer")
	extends(t, reqs[planAfterTurns-1], reqs[planAfterTurns])
	if _, asked = run("", turns(planAfterTurns+4)...); !slices.Equal(asked, []int{planAfterTurns}) {
		t.Fatalf("an agent that did not answer it was asked on calls %v", asked)
	}
	// A plan saved for an earlier request is not this one's.
	if _, asked = run(res.Thread, turns(planAfterTurns)...); !slices.Equal(asked, []int{planAfterTurns}) {
		t.Fatalf("the next request was asked on calls %v", asked)
	}
	if last := fake.requestsOf("cbuyer"); requestCarries(last[len(last)-planAfterTurns-1], askForPlan) {
		t.Fatal("a later run reads the notice of an earlier one")
	}

	for name, script := range map[string][]fakeTurn{
		"a short request": turns(planAfterTurns - 2),
		"one with a plan": append([]fakeTurn{savesPlan("working")}, turns(planAfterTurns+2)...),
	} {
		if _, asked := run("", script...); len(asked) != 0 {
			t.Fatalf("%s was asked for a plan on calls %v", name, asked)
		}
	}
}

// The last turn keeps its tools while the plan has a step to do. Where it
// does the last of them, or finds that only the person can go on, the request
// has no reply yet: the next run gives it.
func TestAPlanThatEndsOnTheLastTurnGetsItsReply(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		last fakeTurn
		// A plan that is still open is saved once more after the reply.
		calls int
	}{
		"finished": {savesPlan("done", "done"), 4},
		"blocked":  {savesPlan("done", "blocked"), 5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
			fake.script("cbuyer", savesPlan("done", "working"), readsPlans, tc.last, fakeTurn{content: "This is where it stands."}, tc.last)
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
			if err != nil || res.Status != threadOverBudget || !res.Continues || res.Reply != "" || res.Turns != 3 {
				t.Fatalf("the first run = %+v, %v", res, err)
			}
			settledOn(t, ds, res.Thread, threadOK, "This is where it stands.")
			if went := nextRuns(t, ds, res.Thread); len(went) != 1 || went[0].openSteps != 0 || went[0].plan == "" {
				t.Fatalf("the rows that started a run = %+v", went)
			}
			reqs := fake.requestsOf("cbuyer")
			if len(reqs) != tc.calls {
				t.Fatalf("%d model calls, want %d", len(reqs), tc.calls)
			}
			if !requestCarries(reqs[3], nextRunAfterLimit+nextRunReply) || requestCarries(reqs[3], nextRunWork) {
				t.Fatalf("the run that only replies opened with %v", conversation(t, reqs[3]))
			}
		})
	}
}

// A run that spends its tool calls or its time hands its work over the same
// way. A call past the last one is refused with where to make it.
func TestWorkGoesOnPastARunsToolCallsAndDeadline(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		budgets map[string]any
		turns   []fakeTurn
		cause   string
		refused bool
	}{
		"tool calls": {
			budgets: map[string]any{"maxToolCalls": 2},
			turns:   []fakeTurn{savesPlan("working"), {calls: append(slices.Clone(readsPlans.calls), readsPlans.calls...)}},
			cause:   substrate.CauseToolCallLimit, refused: true,
		},
		"deadline": {
			budgets: map[string]any{"deadlineSeconds": 8},
			turns:   []fakeTurn{savesPlan("working")},
			cause:   substrate.CauseDeadline,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openPlannerDataset(t, tc.budgets)
			if tc.cause == substrate.CauseDeadline {
				// Released with less than a quarter of the window left.
				held, release := heldTurn(t)
				arrived := make(chan struct{})
				tc.turns[0].arrived, tc.turns[0].release = arrived, held
				go func() {
					<-arrived
					time.AfterFunc(6300*time.Millisecond, release)
				}()
			}
			fake.script("cbuyer", append(tc.turns, fakeTurn{content: "Dinner is planned."}, savesPlan("done"))...)
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
			if err != nil || res.Status != threadOverBudget || res.Cause != tc.cause || !res.Continues {
				t.Fatalf("the first run = %+v, %v", res, err)
			}
			settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
			if got := len(fake.requestsOf("cbuyer")); got != len(tc.turns)+2 {
				t.Fatalf("%d model calls, want %d", got, len(tc.turns)+2)
			}
			rows := toolRowsOf(t, ds, res.Thread)
			last := rows[len(rows)-1]
			if said := strings.Contains(last["content"].(string), "in a new run: make this call there"); said != tc.refused || (last["ok"] == false) != tc.refused {
				t.Fatalf("the last call's result = %s", toolJSON(last))
			}
		})
	}
}

// What a run has nothing to go on with ends it as before: with a last reply,
// and with a word on the plan only where one would help.
func TestWorkThatDoesNotGoOnGetsItsLastReply(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		in    substrate.ChatInput
		agent map[string]any
		first fakeTurn
		nudge bool
	}{
		"no plan":             {first: readsPlans, nudge: true},
		"low effort":          {in: substrate.ChatInput{Effort: "low"}, first: savesPlan("working")},
		"medium effort":       {in: substrate.ChatInput{Effort: "medium"}, first: savesPlan("working")},
		"plan review mode":    {in: substrate.ChatInput{Autonomy: autonomyPlan}, first: savesPlan("working")},
		"agent never resumes": {agent: map[string]any{"resume": vocabulary.AgentResumeNever}, first: savesPlan("working")},
		"waits for others":    {first: savesPlan("done", "waiting")},
		"blocked":             {first: savesPlan("blocked", "pending")},
		"done":                {first: savesPlan("done", "skipped")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
			if tc.agent != nil {
				mustPatchInternal(t, ds, kindAgent, planner, tc.agent)
			}
			fake.script("cbuyer", tc.first, readsPlans, fakeTurn{content: "This is as far as I got."})
			tc.in.Message = "Plan dinner"
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, tc.in, nil)
			if err != nil || res.Status != threadOK || res.Continues || res.Reply != "This is as far as I got." {
				t.Fatalf("the run = %+v, %v", res, err)
			}
			reqs := fake.requestsOf("cbuyer")
			want := chatBudgetNudge
			if tc.nudge {
				want += " " + savePlanNudge
			}
			if got := lastMessageText(reqs[1]); got != want {
				t.Fatalf("the notice = %q, want %q", got, want)
			}
			if reqs[2]["tool_choice"] != "none" || lastMessageText(reqs[2]) != chatAnswerNudge {
				t.Fatalf("the last call kept its tools: %q", lastMessageText(reqs[2]))
			}
			if went := nextRuns(t, ds, res.Thread); len(went) != 0 {
				t.Fatalf("the work went on: %+v", went)
			}
		})
	}
}

// The plan of an earlier request does not carry the next one: its person
// asked for something else. Saved again since, it does, changed or not.
func TestAnEarlierRequestsPlanDoesNotKeepWorkGoing(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script("cbuyer", savesPlan("working", "pending"), fakeTurn{content: "Shall I go on?"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || res.Status != threadOK || res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	fake.script("cbuyer", readsPlans, fakeTurn{content: "It rains."})
	res, err = ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Thread: res.Thread, Message: "What is the weather?"}, nil)
	if err != nil || res.Reply != "It rains." || res.Continues {
		t.Fatalf("the unrelated request = %+v, %v", res, err)
	}
	if got := lastMessageText(fake.requestsOf("cbuyer")[3]); got != chatBudgetNudge+" "+savePlanNudge {
		t.Fatalf("the notice = %q", got)
	}
	fake.script("cbuyer", savesPlan("working", "pending"), readsPlans, readsPlans, fakeTurn{content: "Dinner is planned."})
	res, err = ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Thread: res.Thread, Message: "Yes, go on"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the work taken up again = %+v, %v", res, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
}

// Three runs in a row that leave the plan as it was end the work for its
// person, whose Continue starts the count again.
func TestWorkWhosePlanStandsStillStops(t *testing.T) {
	t.Parallel()
	saves := savesPlan("working", "pending")
	for name, idle := range map[string][]fakeTurn{
		"a plan nobody touches": slices.Repeat([]fakeTurn{readsPlans}, 6),
		// New words for the same steps move nothing.
		"a plan that says it anew": {
			readsPlans, saysNext(saves, "Look again"), readsPlans, saysNext(saves, "Look once more"), readsPlans, saysNext(saves, "Look closer"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			workStandsStill(t, append([]fakeTurn{saves}, idle...))
		})
	}
}

func workStandsStill(t *testing.T, script []fakeTurn) {
	t.Helper()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 2})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	// The run of the save, two idle runs, and the third, whose model makes
	// a call on the turn that takes none.
	fake.script("cbuyer", script...)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	counts := func() []int {
		var out []int
		for _, next := range nextRuns(t, ds, res.Thread) {
			out = append(out, next.continuation)
		}
		return out
	}
	waitUntil(t, "the third idle run", func() bool {
		_, live := ds.runningThreads.Load(res.Thread)
		return !live && len(fake.requestsOf("cbuyer")) == 7
	})
	holdFor(t, "work that no longer moves", func() bool { return len(fake.requestsOf("cbuyer")) == 7 })
	if got := counts(); !slices.Equal(got, []int{1, 2, 3}) || threadProps(t, ds, res.Thread)["status"] != threadOverBudget {
		t.Fatalf("the work went on %v times, thread %v", got, threadProps(t, ds, res.Thread))
	}
	if req := fake.requestsOf("cbuyer")[6]; req["tool_choice"] != "none" {
		t.Fatal("the last idle run kept its tools")
	}
	fake.script("cbuyer", readsPlans, readsPlans, savesPlan("done", "done"), fakeTurn{content: "Dinner is planned."})
	again, err := ds.ContinueAgentTurn(ctx, substrate.ActorPerson, res.Thread, nil)
	if err != nil || !again.Continues {
		t.Fatalf("the person's Continue = %+v, %v", again, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
	if got := counts(); !slices.Equal(got, []int{1, 2, 3, 1}) {
		t.Fatalf("the work went on %v times", got)
	}
}

// One message of the person carries the work maxContinuations runs further,
// however much its plan moves.
func TestWorkGoesOnABoundedNumberOfTimes(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 1})
	var turns []fakeTurn
	for i := range maxContinuations + 3 {
		turns = append(turns, savesPlan(slices.Repeat([]string{"pending"}, i+1)...))
	}
	fake.script("cbuyer", turns...)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	done := func() bool {
		_, live := ds.runningThreads.Load(res.Thread)
		return !live && len(fake.requestsOf("cbuyer")) == maxContinuations+1
	}
	waitUntil(t, "the last run", done)
	holdFor(t, "work at its bound", done)
	if went := nextRuns(t, ds, res.Thread); len(went) != maxContinuations || went[maxContinuations-1].continuation != maxContinuations {
		t.Fatalf("the work went on %d times", len(went))
	}
}

// A message sent during the last turn decides what comes next: its own turn,
// and no row that says the work goes on.
func TestAMessageDuringTheLastTurnComesFirst(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	held, release := heldTurn(t)
	arrived := make(chan struct{})
	last := readsPlans
	last.arrived, last.release = arrived, held
	fake.script("cbuyer", savesPlan("working"), readsPlans, last, fakeTurn{content: "Fish it is."})
	turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner", MessageID: "m0"})
	waitArrived(t, arrived, "the first run")
	thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
	queue(t, ds, planner, thread, "q1", "No meat, please")
	release()
	if res, err := turn.wait(t); err != nil || res.Status != threadOverBudget || res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	settledOn(t, ds, thread, threadOK, "Fish it is.")
	if went := nextRuns(t, ds, thread); len(went) != 0 {
		t.Fatalf("the work also went on by itself: %+v", went)
	}
	if !requestCarries(fake.requestsOf("cbuyer")[3], "No meat, please") {
		t.Fatal("the next turn did not read the message")
	}
}

// A stop holds the work: during the last turn, as the run settles, between
// two runs whatever else the thread was told, and once the next run began.
func TestAStopEndsWorkThatGoesOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	run := func(t *testing.T) (ds *dataset, fake *fakeLLM, turn *chatRun, thread string, release func()) {
		t.Helper()
		ds, fake = openPlannerDataset(t, map[string]any{"maxTurns": 3})
		held, release := heldTurn(t)
		arrived := make(chan struct{})
		last := readsPlans
		last.arrived, last.release = arrived, held
		fake.script("cbuyer", savesPlan("working"), readsPlans, last)
		turn = startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
		waitArrived(t, arrived, "the first run")
		return ds, fake, turn, turn.log.waitFor(t, substrate.AgentEventThread).Thread, release
	}
	stopped := func(t *testing.T, ds *dataset, fake *fakeLLM, thread string, calls int) {
		t.Helper()
		if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 {
			t.Fatalf("a sweep resumed %d stopped threads, %v", n, err)
		}
		holdFor(t, "the stopped work", func() bool {
			props := threadProps(t, ds, thread)
			return props["status"] == threadStopped && props[propThreadCause] == substrate.CauseRequested && len(fake.requestsOf("cbuyer")) == calls
		})
		// Nothing the thread holds says that a next run is coming.
		if waits, err := ds.awaitsNextRun(ctx, thread); err != nil || waits {
			t.Fatalf("the stopped work awaits its next run: %v, %v", waits, err)
		}
	}
	t.Run("during the last turn", func(t *testing.T) {
		t.Parallel()
		ds, fake, turn, thread, _ := run(t)
		if res, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, thread); err != nil || res.Status != threadStopped || res.Continues {
			t.Fatalf("the stop = %+v, %v", res, err)
		}
		if _, err := turn.wait(t); err != nil {
			t.Fatal(err)
		}
		if went := nextRuns(t, ds, thread); len(went) != 0 {
			t.Fatalf("the stopped work went on: %+v", went)
		}
		stopped(t, ds, fake, thread, 3)
	})
	t.Run("as the run settles", func(t *testing.T) {
		t.Parallel()
		ds, fake, turn, thread, release := run(t)
		// Held before it takes its slot, the next run keeps this one waiting:
		// settled, and still the thread's running turn.
		ds.chatTurns.mu.Lock()
		letIn := sync.OnceFunc(ds.chatTurns.mu.Unlock)
		defer letIn()
		release()
		waitUntil(t, "the settle", func() bool { return threadProps(t, ds, thread)["status"] == threadOverBudget })
		if _, err := ds.runningTurn(ctx, thread); err != nil {
			t.Fatalf("the settled run is over already: %v", err)
		}
		if res, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, thread); err != nil || res.Status != threadStopped || res.Cause != substrate.CauseRequested {
			t.Fatalf("the stop = %+v, %v", res, err)
		}
		letIn()
		if _, err := turn.wait(t); err != nil {
			t.Fatal(err)
		}
		stopped(t, ds, fake, thread, 3)
	})
	for name, told := range map[string]bool{"between two runs": false, "between two runs, with a job's end since": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, turn, thread, release := run(t)
			giveBack := noSlot(ds)
			release()
			if res, err := turn.wait(t); err != nil || !res.Continues {
				t.Fatalf("the first run = %+v, %v", res, err)
			}
			if told {
				tellThread(t, ds, thread)
			}
			if res, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, thread); err != nil || res.Status != threadStopped || res.Cause != substrate.CauseRequested {
				t.Fatalf("the stop = %+v, %v", res, err)
			}
			giveBack()
			stopped(t, ds, fake, thread, 3)
		})
	}
	t.Run("once the next run began", func(t *testing.T) {
		t.Parallel()
		ds, fake, turn, thread, release := run(t)
		held, _ := heldTurn(t)
		arrived := make(chan struct{})
		next := readsPlans
		next.arrived, next.release = arrived, held
		fake.script("cbuyer", next)
		release()
		if res, err := turn.wait(t); err != nil || !res.Continues {
			t.Fatalf("the first run = %+v, %v", res, err)
		}
		waitArrived(t, arrived, "the next run")
		// As a stop finds it that read the thread between the two runs.
		if res, took, err := ds.stopNextRun(ctx, substrate.ActorPerson, thread); err != nil || !took || res.Status != threadStopped {
			t.Fatalf("the stop = %+v, %v, %v", res, took, err)
		}
		stopped(t, ds, fake, thread, 4)
	})
	t.Run("with nothing to stop", func(t *testing.T) {
		t.Parallel()
		ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 2})
		fake.script("cbuyer", fakeTurn{content: "Hello."})
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Hi"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, res.Thread); !errors.Is(err, substrate.ErrNoRunningTurn) {
			t.Fatalf("a stop of a finished thread = %v", err)
		}
	})
}

// The server's restart ends a run, not its work: the next process's sweep
// starts the run that goes on with it, after a shutdown and after a crash. A
// second crash in a row waits for the person.
func TestWorkGoesOnAfterARestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const model = "cbuyer"
	open := func(t *testing.T) (*dataset, *fakeLLM, func() *dataset) {
		t.Helper()
		ds, restart := restartableDataset(t)
		return ds, provisionThreadTasks(t, ds), restart
	}
	// working is a chat whose plan is saved and whose next call is held.
	working := func(t *testing.T, ds *dataset, fake *fakeLLM) string {
		t.Helper()
		held, _ := heldTurn(t)
		arrived := make(chan struct{})
		fake.script(model, savesPlan("working", "pending"), fakeTurn{content: "never read", arrived: arrived, release: held})
		turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
		waitArrived(t, arrived, "the first run")
		return turn.log.waitFor(t, substrate.AgentEventThread).Thread
	}
	resumes := func(t *testing.T, ds *dataset, fake *fakeLLM, thread, cause string) {
		t.Helper()
		went := nextRuns(t, ds, thread)
		if len(went) != 1 || went[0].cause != cause || went[0].openSteps != 2 {
			t.Fatalf("the rows that start a run = %s", toolJSON(systemMessages(t, ds, thread)))
		}
		fake.script(model, savesPlan("done", "done"), fakeTurn{content: "Dinner is planned."})
		if n, err := ds.SweepResolutions(ctx); err != nil || n != 1 {
			t.Fatalf("the first sweep resumed %d threads, %v", n, err)
		}
		settledOn(t, ds, thread, threadOK, "Dinner is planned.")
		reqs := fake.requestsOf(model)
		if !requestCarries(reqs[len(reqs)-2], nextRunAfterStop+nextRunWork) {
			t.Fatalf("the run after a restart opened with %v", conversation(t, reqs[len(reqs)-2]))
		}
	}
	t.Run("shutdown", func(t *testing.T) {
		t.Parallel()
		ds, fake, restart := open(t)
		thread := working(t, ds, fake)
		ds = restart()
		if props := threadProps(t, ds, thread); props["status"] != threadStopped || props[propThreadCause] != substrate.CauseShutdown {
			t.Fatalf("the thread after a shutdown = %v", props)
		}
		resumes(t, ds, fake, thread, substrate.CauseShutdown)
	})
	t.Run("shutdown long ago", func(t *testing.T) {
		t.Parallel()
		ds, fake, restart := open(t)
		thread := working(t, ds, fake)
		ds = restart()
		settledAs(t, ds, thread, nextRunWindow+time.Minute, map[string]any{"status": threadStopped, "cause": substrate.CauseShutdown})
		if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 {
			t.Fatalf("a sweep resumed %d threads stopped over an hour ago, %v", n, err)
		}
	})
	// crash leaves the thread as a process that was killed does: running,
	// with nothing written since.
	crash := func(t *testing.T, thread string, restart func() *dataset) *dataset {
		t.Helper()
		ds := restart()
		if _, err := ds.db.ExecContext(ctx, `
			DELETE FROM records WHERE kind = $1 AND props->>'role' = 'system'
			  AND created_at >= (SELECT max(created_at) FROM records WHERE kind = $1 AND props->>'role' = 'system')
			  AND (props->>'content')::jsonb->>'reason' = $2`, typeMessage, substrate.CauseShutdown); err != nil {
			t.Fatal(err)
		}
		if _, err := ds.db.ExecContext(ctx, `
			UPDATE records SET props = props - 'cause' - 'reason' - 'finishedAt' || jsonb_build_object('status', $3::text)
			WHERE kind = $1 AND id = $2`, typeThread, thread, threadRunning); err != nil {
			t.Fatal(err)
		}
		return restart()
	}
	t.Run("crash", func(t *testing.T) {
		t.Parallel()
		ds, fake, restart := open(t)
		thread := working(t, ds, fake)
		ds = crash(t, thread, restart)
		if props := threadProps(t, ds, thread); props["status"] != threadError || props[propThreadCause] != substrate.CauseInterrupted {
			t.Fatalf("the thread after a crash = %v", props)
		}
		resumes(t, ds, fake, thread, substrate.CauseInterrupted)
	})
	t.Run("two crashes", func(t *testing.T) {
		t.Parallel()
		ds, fake, restart := open(t)
		thread := working(t, ds, fake)
		ds = crash(t, thread, restart)
		held, _ := heldTurn(t)
		arrived := make(chan struct{})
		fake.script(model, savesPlan("done", "pending"), fakeTurn{content: "never read", arrived: arrived, release: held})
		if n, err := ds.SweepResolutions(ctx); err != nil || n != 1 {
			t.Fatalf("the first sweep resumed %d threads, %v", n, err)
		}
		waitArrived(t, arrived, "the run after the first crash")
		ds = crash(t, thread, restart)
		if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 {
			t.Fatalf("a sweep resumed %d threads after a second crash, %v", n, err)
		}
		if went := nextRuns(t, ds, thread); len(went) != 1 {
			t.Fatalf("the work went on %d times", len(went))
		}
	})
}

// A provider that is busy or away ends a run, not its work: the sweep tries
// again. One that stays away three runs in a row leaves it to the person.
func TestWorkGoesOnAfterAProvidersOutage(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 8})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	away := fakeTurn{status: 503}
	fake.script("cbuyer", savesPlan("working"), away)
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil); !goesOnAfter(err) {
		t.Fatalf("the failed run's caller is told %v, and nothing of the next run", err)
	}
	tasks, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("the plan = %v, %v", tasks, err)
	}
	thread := propRefID(tasks[0].Props["thread"])
	calls := func() int { return len(fake.requestsOf("cbuyer")) }
	waits := func(what string, n int) {
		t.Helper()
		waitUntil(t, what, func() bool {
			_, live := ds.runningThreads.Load(thread)
			return !live && calls() == n && threadProps(t, ds, thread)["status"] == threadError
		})
		// The sweep alone starts the next run.
		holdFor(t, what, func() bool { return calls() == n })
	}
	waits("the first failure", 2)
	went := nextRuns(t, ds, thread)
	if len(went) != 1 || went[0].cause != substrate.CauseProviderOverloaded {
		t.Fatalf("the rows that start a run = %+v", went)
	}
	for i := range maxIdleRuns {
		fake.script("cbuyer", away)
		if n, err := ds.SweepResolutions(ctx); err != nil || n != 1 {
			t.Fatalf("sweep %d resumed %d threads, %v", i+1, n, err)
		}
		waits(fmt.Sprintf("failure %d", i+2), i+3)
	}
	if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 {
		t.Fatalf("a sweep resumed %d threads whose provider stayed away, %v", n, err)
	}
	if reqs := fake.requestsOf("cbuyer"); !requestCarries(reqs[2], nextRunAfterOutage+nextRunWork) {
		t.Fatalf("the run after an outage opened with %v", conversation(t, reqs[2]))
	}
	fake.script("cbuyer", savesPlan("done"), fakeTurn{content: "Dinner is planned."})
	if res, err := ds.ContinueAgentTurn(ctx, substrate.ActorPerson, thread, nil); err != nil || res.Reply != "Dinner is planned." {
		t.Fatalf("the person's Continue = %+v, %v", res, err)
	}
}

// The sweep starts what waited: a person's or a job's word on a chat that
// ended by itself at any time, and the next run of work for an hour, once the
// wait its provider asked for is over.
func TestTheSweepStartsOnlyWhatIsDue(t *testing.T) {
	t.Parallel()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	type settle struct {
		name, status, cause string
		ago                 time.Duration
		retryAfter          int
		due                 bool
	}
	check := func(t *testing.T, ds *dataset, fake *fakeLLM, thread string, settles []settle) {
		t.Helper()
		calls := len(fake.requestsOf("cbuyer"))
		for _, tc := range settles {
			props := map[string]any{"status": tc.status}
			if tc.cause != "" {
				props["cause"] = tc.cause
			}
			if tc.retryAfter > 0 {
				props["retryAfter"] = tc.retryAfter
			}
			settledAs(t, ds, thread, tc.ago, props)
			want := 0
			if tc.due {
				want = 1
			}
			if n, err := ds.SweepResolutions(ctx); err != nil || n != want {
				t.Errorf("%s: the sweep resumed %d threads, %v, want %d", tc.name, n, err, want)
			}
		}
		if got := len(fake.requestsOf("cbuyer")); got != calls {
			t.Fatalf("a run took a slot nobody gave: %d model calls, want %d", got, calls)
		}
	}
	t.Run("work that goes on", func(t *testing.T) {
		t.Parallel()
		ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
		fake.script("cbuyer", savesPlan("working"), readsPlans, readsPlans)
		turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
		thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
		// Counted, and never started: the person's slots stay taken.
		noSlot(ds)
		if res, err := turn.wait(t); err != nil || !res.Continues {
			t.Fatalf("the first run = %+v, %v", res, err)
		}
		check(t, ds, fake, thread, []settle{
			{name: "at a limit", status: threadOverBudget, cause: substrate.CauseTurnLimit, ago: time.Minute, due: true},
			{name: "at a limit, over an hour ago", status: threadOverBudget, cause: substrate.CauseTurnLimit, ago: nextRunWindow + time.Minute},
			{name: "in an outage", status: threadError, cause: substrate.CauseProviderOverloaded, ago: time.Minute, due: true},
			{name: "inside its provider's wait", status: threadError, cause: substrate.CauseProviderRateLimited, ago: 5 * time.Minute, retryAfter: 600},
			{name: "after its provider's wait", status: threadError, cause: substrate.CauseProviderRateLimited, ago: 11 * time.Minute, retryAfter: 600, due: true},
			{name: "after the longest wait a provider may ask for", status: threadError, cause: substrate.CauseProviderRateLimited, ago: nextRunWindow + time.Minute, retryAfter: 3599, due: true},
			{name: "over an hour after its provider's wait", status: threadError, cause: substrate.CauseProviderRateLimited, ago: nextRunWindow + 12*time.Minute, retryAfter: 600},
			{name: "by the server's restart", status: threadStopped, cause: substrate.CauseShutdown, ago: time.Minute, due: true},
			{name: "by a person", status: threadStopped, cause: substrate.CauseRequested, ago: time.Minute},
			{name: "on a refused key", status: threadError, cause: substrate.CauseProviderKeyRefused, ago: time.Minute},
		})
	})
	t.Run("a job's end", func(t *testing.T) {
		t.Parallel()
		ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
		fake.script("cbuyer", fakeTurn{content: "It runs."})
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Run it"}, nil)
		if err != nil || res.Status != threadOK {
			t.Fatalf("the run = %+v, %v", res, err)
		}
		noSlot(ds)
		tellThread(t, ds, res.Thread)
		check(t, ds, fake, res.Thread, []settle{
			{name: "after a reply", status: threadOK, ago: time.Minute, due: true},
			{name: "after a reply, over an hour ago", status: threadOK, ago: nextRunWindow + time.Minute, due: true},
			{name: "at a limit, over an hour ago", status: threadOverBudget, cause: substrate.CauseTurnLimit, ago: nextRunWindow + time.Minute, due: true},
			// Nothing said that this work goes on.
			{name: "after a crash", status: threadError, cause: substrate.CauseInterrupted, ago: time.Minute},
			{name: "in an outage", status: threadError, cause: substrate.CauseProviderOverloaded, ago: time.Minute},
			{name: "by the server's restart", status: threadStopped, cause: substrate.CauseShutdown, ago: time.Minute},
		})
	})
	t.Run("a word held to nobody", func(t *testing.T) {
		t.Parallel()
		ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
		fake.script("cbuyer", fakeTurn{content: "It runs."})
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Run it"}, nil)
		if err != nil || res.Status != threadOK {
			t.Fatalf("the run = %+v, %v", res, err)
		}
		noSlot(ds)
		if err := ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
			_, err := tx.putThreadSystemRowID(res.Thread, map[string]any{"event": "workspaceWatchEvent"}, nil, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		check(t, ds, fake, res.Thread, []settle{{name: "alone", status: threadOK, ago: time.Minute}})
		// One that comes after it starts its own run.
		tellThread(t, ds, res.Thread)
		check(t, ds, fake, res.Thread, []settle{{name: "before a job's end", status: threadOK, ago: time.Minute, due: true}})
		since := nowUTC().Add(-time.Hour)
		rows, err := ds.waitingRows(ctx, res.Thread, since)
		if err != nil || len(rows) != 2 {
			t.Fatalf("the rows = %+v, %v", rows, err)
		}
		var first string
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) (err error) {
			first, _, err = tx.firstResolution(res.Thread, since, nil)
			return err
		}); err != nil || first != rows[1].id {
			t.Fatalf("a run starts from %q, %v, want %q", first, err, rows[1].id)
		}
	})
}

// A report that lands while a run works is older than the settle that leaves it
// unread. The run it starts may be lost with its process, and the sweep starts
// it by what the thread says.
func TestTheSweepFindsAReportTheLastRunLeftUnread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	held, release := heldTurn(t)
	first := fakeTurn{content: "It runs.", arrived: make(chan struct{}), release: held}
	fake.script("cbuyer", first)
	turn := startChat(ds, planner, substrate.ChatInput{Message: "Run it"})
	waitArrived(t, first.arrived, "the first run")
	thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
	tellThread(t, ds, thread)
	giveBack := noSlot(ds)
	release()
	if res, err := turn.wait(t); err != nil || res.Status != threadOK {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	waitUntil(t, "the report's run to wait for a slot", func() bool { return len(ds.chatTurns.drainWaiting()) == 1 })
	if row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread}); err != nil {
		t.Fatal(err)
	} else if since, _ := unreadSince(row); propString(row, propThreadUnread) != since.Format(time.RFC3339Nano) {
		t.Fatalf("the thread that left a report unread says %q", propString(row, propThreadUnread))
	}

	giveBack()
	fake.script("cbuyer", fakeTurn{content: "It is done."})
	if n, err := ds.SweepResolutions(ctx); err != nil || n != 1 {
		t.Fatalf("the sweep resumed %d threads, %v", n, err)
	}
	settledOn(t, ds, thread, threadOK, "It is done.")
	if reqs := fake.requestsOf("cbuyer"); len(reqs) != 2 || !requestCarries(reqs[1], "toolCompleted") {
		t.Fatalf("%d model calls, the last read %v", len(reqs), conversation(t, reqs[len(reqs)-1]))
	}
	if unread := threadProps(t, ds, thread)[propThreadUnread]; unread != nil {
		t.Fatalf("the run that read the report leaves %v", unread)
	}
	if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 {
		t.Fatalf("a sweep resumed %d threads that hold nothing unread, %v", n, err)
	}
}

// A run that ends before it has read its thread leaves unread what it was
// started for, and not the reports that earlier runs read.
func TestARunThatCannotReadItsThreadLeavesItsReportUnread(t *testing.T) {
	t.Parallel()
	r := newRunsRepository(t)
	scribe := r.pkg + "/scribe"
	r.fake.script("scribe", fakeTurn{content: "It runs."})
	res, err := r.ds.ChatAgent(r.adaCtx(), substrate.ActorPerson, scribe, substrate.ChatInput{Message: "Run it"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	thread := res.Thread
	report := func(client string) (id, token string) {
		t.Helper()
		app, appCtx, token := r.app(t, client, "agents:"+r.pkg+"/*", "read:"+r.note)
		if id, err = putReport(r.ds, thread, holdersOf(appCtx, app).value()); err != nil {
			t.Fatal(err)
		}
		return id, token
	}
	resume := func(row string) {
		r.ds.continueThreadFrom(context.Background(), deferredResume{thread: thread, resolution: row}, nil)
	}
	first, read := report("first.example.org")
	r.fake.script("scribe", fakeTurn{content: "The first is done."})
	resume(first)
	settledOn(t, r.ds, thread, threadOK, "The first is done.")

	// The holders are read as the run is admitted, and not as it opens.
	second, unread := report("second.example.org")
	r.ds.mu.Lock()
	r.ds.wrapLLMClient = func(_ llm.Wire, c llm.Client) llm.Client { r.fail("holders"); return c }
	r.ds.mu.Unlock()
	resume(second)
	r.ds.mu.Lock()
	r.ds.wrapLLMClient = nil
	r.ds.mu.Unlock()
	r.heal()
	if props := threadProps(t, r.ds, thread); props["status"] != threadError || props[propThreadCause] != substrate.CauseInternal || len(r.fake.requestsOf("scribe")) != 2 {
		t.Fatalf("a run whose holders were not read left %v after %d calls", props, len(r.fake.requestsOf("scribe")))
	}

	third, starts := report("third.example.org")
	r.fake.script("scribe", fakeTurn{content: "All is done."})
	resume(third)
	settledOn(t, r.ds, thread, threadOK, "All is done.")
	tokens := toolJSON(heldOf(threadProps(t, r.ds, thread)[propHeldTo])["tokens"])
	if !strings.Contains(tokens, unread) || !strings.Contains(tokens, starts) || strings.Contains(tokens, read) {
		t.Fatalf("the run is held to %s, want %s and %s and not %s", tokens, unread, starts, read)
	}
}

// A provider that asks for an hour or more has the work wait for its person,
// who sees when it may go on.
func TestAProvidersLongWaitLeavesTheWorkToItsPerson(t *testing.T) {
	t.Parallel()
	for wait, goesOn := range map[string]bool{"60": true, "3600": false} {
		t.Run(wait, func(t *testing.T) {
			t.Parallel()
			ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 8})
			fake.script("cbuyer", savesPlan("working"), fakeTurn{status: 429, retryAfter: wait})
			turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
			thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
			if _, err := turn.wait(t); err == nil || goesOnAfter(err) != goesOn {
				t.Fatalf("a wait of %s seconds: the failed run's caller is told %v", wait, err)
			}
			if went := nextRuns(t, ds, thread); (len(went) == 1) != goesOn {
				t.Fatalf("a wait of %s seconds left the rows %+v", wait, went)
			}
			if waits, err := ds.awaitsNextRun(t.Context(), thread); err != nil || waits != goesOn {
				t.Fatalf("the thread awaits its next run: %v, %v, want %v", waits, err, goesOn)
			}
		})
	}
}

// A provider's refusal of the key is no outage: the person has to act.
func TestARefusedKeyDoesNotKeepWorkGoing(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 8})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script("cbuyer", savesPlan("working"), fakeTurn{status: 401})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil); err == nil {
		t.Fatal("the failed run returned no error")
	}
	tasks, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("the plan = %v, %v", tasks, err)
	}
	if went := nextRuns(t, ds, propRefID(tasks[0].Props["thread"])); len(went) != 0 {
		t.Fatalf("the work went on after a refusal: %+v", went[0])
	}
	if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 {
		t.Fatalf("a sweep resumed %d threads, %v", n, err)
	}
}

// The next run is the same work: the row that starts it names the persons
// and the app the thread was held to, and no other.
func TestTheNextRunIsHeldToTheSamePersons(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	fake.script("cbuyer", savesPlan("working"), readsPlans, readsPlans, savesPlan("done"), fakeTurn{content: "Dinner is planned."})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
	rows := systemMessages(t, ds, res.Thread)
	if len(rows) != 1 {
		t.Fatalf("system rows = %v", rows)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(rows[0]["content"].(string)), &env); err != nil || env["error"] != nil {
		t.Fatalf("the row = %v, %v", rows[0], err)
	}
	held, thread := heldOf(rows[0][propHeldTo]), heldOf(threadProps(t, ds, res.Thread)[propHeldTo])
	if len(held) == 0 || !reflect.DeepEqual(held, thread) {
		t.Fatalf("the next run is held to %v, the thread to %v", held, thread)
	}
}

// A crash ends a run before it wrote whom its work is held to: the persons
// and apps whose messages it read since its start are among them.
func TestWorkAfterACrashIsHeldToWhoJoinedItsRun(t *testing.T) {
	t.Parallel()
	r := newRunsRepository(t)
	saved, save := heldTurn(t)
	saving := make(chan struct{})
	first := savesPlan("working")
	first.arrived, first.release = saving, saved
	held, _ := heldTurn(t)
	working := make(chan struct{})
	r.fake.script("scribe", first, fakeTurn{content: "never read", arrived: working, release: held})
	log := newEventLog()
	go func() {
		_, _ = r.ds.ChatAgent(r.person(r.adaID, substrate.ActorPerson), substrate.ActorPerson, r.pkg+"/scribe", substrate.ChatInput{Message: "go", MessageID: "m0"}, log.emit)
	}()
	waitArrived(t, saving, "the run's first call")
	thread := log.waitFor(t, substrate.AgentEventThread).Thread
	app, appCtx, token := r.app(t, "reader.example.org", "agents:"+r.pkg+"/*", "read:"+r.note)
	joined := newEventLog()
	go func() {
		_, _ = r.ds.ChatAgent(appCtx, app, r.pkg+"/scribe", substrate.ChatInput{Thread: thread, Message: "and another", MessageID: "q1"}, joined.emit)
	}()
	waitUntil(t, "the app's message to be queued", func() bool { return eventOf(joined, substrate.AgentEventMessageQueued, "q1") != nil })
	save()
	waitArrived(t, working, "the call that read the app's message")
	// What another app's job reported meanwhile, the next run reads first.
	reporter, reporterCtx, reported := r.app(t, "reporter.example.org", "agents:"+r.pkg+"/*", "read:"+r.note)
	if _, err := putReport(r.ds, thread, holdersOf(reporterCtx, reporter).value()); err != nil {
		t.Fatal(err)
	}

	// What the next process finds: the thread still running, and no run.
	if err := r.ds.settleInterruptedThreads(t.Context()); err != nil {
		t.Fatal(err)
	}
	starter := heldOf(threadProps(t, r.ds, thread)[propHeldTo])
	if starter["onBehalfOf"] == nil || strings.Contains(toolJSON(starter), token) {
		t.Fatalf("the thread is held to %s, want whoever started the run", toolJSON(starter))
	}
	rows := systemMessages(t, r.ds, thread)
	if went := nextRuns(t, r.ds, thread); len(rows) != 2 || len(went) != 1 || went[0].cause != substrate.CauseInterrupted {
		t.Fatalf("the rows that start a run = %s", toolJSON(rows))
	}
	next := heldOf(rows[1][propHeldTo])
	if tokens := toolJSON(next["tokens"]); !reflect.DeepEqual(next["onBehalfOf"], starter["onBehalfOf"]) || !strings.Contains(tokens, token) || !strings.Contains(tokens, reported) {
		t.Fatalf("the next run is held to %s, want the starter's %s and the tokens %s and %s", toolJSON(next), toolJSON(starter), token, reported)
	}
}

// A report can start the next run in place of the row that says the work goes
// on: one that landed while the last run worked, or a decision between the
// two. The run is held to everybody the last one was all the same.
func TestAReportThatStartsTheNextRunKeepsWhoTheLastOneWasHeldTo(t *testing.T) {
	t.Parallel()
	r := newRunsRepository(t)
	scribe := r.pkg + "/scribe"
	mustPatchInternal(t, r.ds, kindAgent, scribe, map[string]any{"budgets": map[string]any{"maxTurns": 3}})
	ada := r.person(r.adaID, substrate.ActorPerson)
	r.fake.script("scribe", fakeTurn{content: "It runs."})
	res, err := r.ds.ChatAgent(ada, substrate.ActorPerson, scribe, substrate.ChatInput{Message: "Run it"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	thread := res.Thread
	// What Ada asked for before the app came is held to Ada alone.
	item := heldOf(threadProps(t, r.ds, thread)[propHeldTo])
	report := func(ctx context.Context) (id string) {
		t.Helper()
		if err := r.ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) (err error) {
			id, err = tx.putThreadSystemRowID(thread, map[string]any{"event": "toolCompleted", "output": "done"}, nil, item)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}

	app, appCtx, token := r.app(t, "planner.example.org", "agents:"+r.pkg+"/*", "read:"+r.note,
		"read:"+vocabulary.KindLLMTask, "read:"+vocabulary.KindLLMArtifact)
	if strings.Contains(toolJSON(item), token) {
		t.Fatalf("the earlier turn is held to %s", toolJSON(item))
	}
	held, release := heldTurn(t)
	last := readsPlans
	last.arrived, last.release = make(chan struct{}), held
	never, _ := heldTurn(t)
	next := fakeTurn{content: "never read", arrived: make(chan struct{}), release: never}
	r.fake.script("scribe", savesPlan("working"), readsPlans, last, next)
	done := make(chan error, 1)
	go func() {
		_, err := r.ds.ChatAgent(appCtx, app, scribe, substrate.ChatInput{Thread: thread, Message: "Plan dinner"}, nil)
		done <- err
	}()
	waitArrived(t, last.arrived, "the app's last call")
	first := report(t.Context())
	release()
	waitArrived(t, next.arrived, "the next run's first call")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if went := nextRuns(t, r.ds, thread); len(went) != 1 {
		t.Fatalf("the rows that start a run = %+v", went)
	}
	if now := heldOf(threadProps(t, r.ds, thread)[propHeldTo]); !reflect.DeepEqual(now["onBehalfOf"], item["onBehalfOf"]) || !strings.Contains(toolJSON(now["tokens"]), token) {
		t.Fatalf("the next run is held to %s, want the report's %s and the app's token %s", toolJSON(now), toolJSON(item), token)
	}

	// As a run would start from a report between the two, and from the first.
	row, err := r.ds.loadRowDB(t.Context(), eref{Kind: typeThread, ID: thread})
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"during the run": first, "between the runs": report(t.Context())} {
		ctx, err := r.ds.heldBy(t.Context(), typeMessage, id)
		if err != nil {
			t.Fatal(err)
		}
		if got := runTokens(ctx); len(got) != 0 {
			t.Fatalf("%s: the report itself is held to %v", name, got)
		}
		if ctx, _, err = r.ds.heldToWaiting(ctx, row, id); err != nil || !slices.Equal(runTokens(ctx), []string{token}) {
			t.Fatalf("%s: the turn is held to %v, %v, want %s", name, runTokens(ctx), err, token)
		}
	}
}

// A run whose work goes on has ended nothing, so its person's phone hears of
// the reply alone.
func TestWorkThatGoesOnPushesItsReplyAlone(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	sink := &signals{}
	ds.svc.pushSink = sink
	fake.script("cbuyer", savesPlan("working"), readsPlans, readsPlans, savesPlan("done"), fakeTurn{content: "Dinner is planned."})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
	settles := sink.of(substrate.PushSettled)
	if len(settles) != 1 || settles[0].Status != threadOK || settles[0].Message != lastMessageOf(t, ds, res.Thread) {
		t.Fatalf("the two runs handed out %+v", settles)
	}
}

// Work that outgrows the model's context is compacted between its runs. The
// summary keeps the person's request, and the plan, whose save the summary
// covers, stays before the model for the whole run after it.
func TestWorkThatGoesOnIsCompactedWithItsRequestAndPlan(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3, "highEffortMaxTurns": 4})
	mustPatchInternal(t, ds, typeProvider, "cataloguellm", map[string]any{
		"pricing": []any{map[string]any{"model": "cbuyer", "inputPer1M": "1", "outputPer1M": "5", "contextWindow": 1000}},
	})
	mustPatchInternal(t, ds, kindAgent, planner, map[string]any{"compaction": map[string]any{"reserveTokens": 200, "keepRecentTokens": 20}})
	full := readsPlans
	full.promptTokens = 900
	fake.script("cbuyer", savesPlan("working", "pending"), readsPlans, full, fakeTurn{content: "SUMMARY"},
		readsPlans, savesPlan("done", "done"), fakeTurn{content: "Dinner is planned."})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner for eight, no nuts"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	settledOn(t, ds, res.Thread, threadOK, "Dinner is planned.")
	reqs := fake.requestsOf("cbuyer")
	if len(reqs) != 7 || !isSummarizerRequest(reqs[3]) {
		t.Fatalf("%d model calls, the fourth a summary: %v", len(reqs), len(reqs) > 3 && isSummarizerRequest(reqs[3]))
	}
	if !requestCarries(reqs[4], "SUMMARY"+requestHeading+"[User]: Plan dinner for eight, no nuts") {
		t.Fatalf("the next run read %v", conversation(t, reqs[4]))
	}
	at := planBlocks(reqs[4])
	if len(at) != 1 || !strings.Contains(toolJSON(requestMessages(reqs[4])[at[0]]), "Step 2") {
		t.Fatalf("the plan is shown at %v", at)
	}
	extends(t, reqs[4], reqs[5])
	extends(t, reqs[5], reqs[6])
}

// A chat whose first run went on gets its title from the first reply.
func TestAChatWhoseWorkWentOnGetsItsTitle(t *testing.T) {
	t.Parallel()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	ds.mu.Lock()
	ds.skipThreadTitles = false
	ds.mu.Unlock()
	fake.script("cbuyer", savesPlan("working"), readsPlans, readsPlans, savesPlan("done"), fakeTurn{content: "Dinner is planned."}, fakeTurn{content: "Dinner for two"}, fakeTurn{content: "You're welcome."})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, nil)
	if err != nil || !res.Continues {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
	waitUntil(t, "the title", func() bool { return threadProps(t, ds, res.Thread)["subject"] == "Dinner for two" })
	if reqs := fake.requestsOf("cbuyer"); len(reqs) != 6 || !requestCarries(reqs[5], "user: Plan dinner\nassistant: Dinner is planned.") {
		t.Fatalf("the title was made from %v", conversation(t, reqs[len(reqs)-1]))
	}
	// Once: a later reply leaves it.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, planner, substrate.ChatInput{Thread: res.Thread, Message: "Thanks"}, nil); err != nil {
		t.Fatal(err)
	}
	holdFor(t, "a chat that has its title", func() bool { return len(fake.requestsOf("cbuyer")) == 7 })
}
