package engine

// The plan after the reply (agentplansettle.go, decision 0352): a run that
// ends with a reply is asked for its plan once more where the conversation
// moved on since the plan was saved, in a call that the conversation keeps
// nothing of.

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// openShopper is a planner that can look things up and ask its person.
func openShopper(t *testing.T) (*dataset, *fakeLLM) {
	t.Helper()
	ds, fake := openThreadTaskDataset(t)
	mustPatchInternal(t, ds, kindAgent, planner, map[string]any{
		"tools": []any{
			map[string]any{"function": vocabulary.HostFunctionThreadTask},
			map[string]any{"function": vocabulary.HostFunctionQuery},
			map[string]any{"function": vocabulary.HostFunctionAsk},
		},
		"permissions": map[string]any{
			"reads":  map[string]any{"kinds": []any{vocabulary.PackageLLM + "/model"}},
			"writes": []any{vocabulary.KindLLMInteraction},
		},
	})
	return ds, fake
}

// looksUp is a model turn that works.
var looksUp = fakeTurn{calls: []fakeCall{{"query", `{"first":1}`}}}

// wineWaits saves another plan than dinner's, which waits.
var wineWaits = fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"plan","name":"wine","goal":"Buy wine","steps":[{"label":"Buy","status":"waiting"}]}`}}}

// says is a model turn that replies.
func says(reply string) fakeTurn { return fakeTurn{content: reply} }

// dinner is the phase of the thread's dinner plan, "" where it has none.
func dinner(t *testing.T, ds *dataset, thread string) string {
	t.Helper()
	plans, err := ds.liveRowsOf(t.Context(), vocabulary.KindLLMTask)
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range plans {
		if propRefID(plan.Props["thread"]) == thread && propString(plan, "name") == "dinner" {
			return propString(plan, "phase")
		}
	}
	return ""
}

// tells sends the shopper a message and waits for its run.
func tells(t *testing.T, ds *dataset, in substrate.ChatInput) *substrate.AgentResult {
	t.Helper()
	res, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, planner, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAPlanLeftBehindIsSavedAfterTheReply(t *testing.T) {
	t.Parallel()
	ds, fake := openShopper(t)
	log := logRequests(ds)
	// An older plan that waits is not the one this work moved.
	reply := fakeTurn{content: "Dinner is planned.", reasoning: "Rice will do.", signature: "signed"}
	save := savesPlan("done", "done")
	save.content, save.promptTokens = "The plan is saved.", 700
	fake.script("cbuyer", wineWaits, savesPlan("working", "pending"), looksUp, reply, save)
	events := newEventLog()
	res, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, planner, substrate.ChatInput{Message: "Plan dinner"}, events.emit)
	if err != nil {
		t.Fatal(err)
	}
	if got := dinner(t, ds, res.Thread); got != "completed" {
		t.Fatalf("the plan is %q after the run", got)
	}

	// The call repeats the run's last one, which the provider has in its
	// cache by then, and adds the reply and what is asked for.
	sent := log.all()
	if len(sent) != 5 {
		t.Fatalf("%d model calls, want 5", len(sent))
	}
	last, call := sent[3], sent[4]
	n := len(last.Messages)
	if len(call.Messages) != n+2 || toolJSON(call.Messages[:n]) != toolJSON(last.Messages) ||
		call.Messages[n].Role != llm.RoleAssistant || call.Messages[n].Content != reply.content ||
		call.Messages[n].Reasoning != reply.reasoning || call.Messages[n].ReasoningBlocks == nil ||
		call.Messages[n+1].Role != llm.RoleUser || !strings.Contains(call.Messages[n+1].Content, `in the plan "dinner"`) {
		t.Fatalf("the call for the plan reads %s", toolJSON(call.Messages))
	}
	if !slices.Equal(call.Cache.Ends, []int{0, n + 1}) {
		t.Fatalf("its cache ends at %v", call.Cache.Ends)
	}
	call.Messages, call.Cache = last.Messages, last.Cache
	if toolJSON(call) != toolJSON(last) {
		t.Fatalf("the call for the plan differs from the run's last one:\n%s\n%s", toolJSON(call), toolJSON(last))
	}

	// It cost what it cost, and nothing else of it is told or kept.
	props := threadProps(t, ds, res.Thread)
	if got := props["promptTokens"]; toolJSON(got) != "740" || res.PromptTokens != 740 {
		t.Fatalf("the thread counts %v prompt tokens and the result %d, want 740", got, res.PromptTokens)
	}
	if res.Status != threadOK || res.Reply != reply.content || res.Turns != 4 || res.ToolCalls != 3 || props[propThreadLastReply] != res.Reply {
		t.Fatalf("the run ended as %+v", res)
	}
	var roles []string
	for _, m := range threadMessages(t, ds, res.Thread) {
		roles = append(roles, m["role"].(string))
	}
	if got := strings.Join(roles, " "); got != "user assistant tool assistant tool assistant tool assistant" {
		t.Fatalf("the thread holds %s", got)
	}
	calls := 0
	for _, ev := range events.snapshot() {
		if ev.Kind == substrate.AgentEventToolStarted {
			calls++
		}
		if strings.Contains(ev.Text, "saved") {
			t.Fatalf("the person was told %+v", ev)
		}
	}
	if calls != 3 {
		t.Fatalf("the person was shown %d tool calls, want the run's 3", calls)
	}
	fake.script("cbuyer", says("You are welcome."))
	tells(t, ds, substrate.ChatInput{Thread: res.Thread, Message: "Thanks"})
	if sent = log.all(); len(sent) != 6 || strings.Contains(toolJSON(sent[5].Messages), "Your reply has reached") {
		t.Fatalf("the next run is %d calls on, reading %s", len(sent)-5, toolJSON(sent[len(sent)-1].Messages))
	}
}

// Nobody is asked where the plan has nothing new to say, or where the person
// would have to approve the save.
func TestAPlanThatNeedsNoSaveIsNotAskedFor(t *testing.T) {
	t.Parallel()
	open, waits := savesPlan("working", "waiting"), savesPlan("waiting", "pending")
	reply := says("Dinner is planned.")
	// A run that was asked for its plan, and still says that it works on it.
	left := []fakeTurn{open, reply, open}
	for name, tc := range map[string]struct {
		first, second []fakeTurn
		autonomy      string
		phase         string
	}{
		"saved after the work":          {first: []fakeTurn{looksUp, waits, reply}, phase: "active"},
		"finished before the work":      {first: []fakeTurn{savesPlan("done"), looksUp, reply}, phase: "completed"},
		"no plan":                       {first: []fakeTurn{looksUp, reply}},
		"only its own list read":        {first: []fakeTurn{waits, readsPlans, reply}, phase: "active"},
		"a step that is blocked":        {first: []fakeTurn{savesPlan("done", "blocked"), reply}, phase: "blocked"},
		"a question to its person":      {first: []fakeTurn{{calls: []fakeCall{{"ask", askArgs}}}, open, reply}, phase: "active"},
		"another plan saved":            {first: left, second: []fakeTurn{wineWaits, reply}, phase: "active"},
		"a question about it":           {first: left, second: []fakeTurn{reply}, phase: "active"},
		"a chat that only plans":        {first: left, second: []fakeTurn{looksUp, reply}, autonomy: "plan", phase: "active"},
		"a chat that holds every write": {first: left, second: []fakeTurn{looksUp, reply}, autonomy: "read", phase: "active"},
		"a reply cut short":             {first: []fakeTurn{open, looksUp, {content: "Dinner is", finish: "length"}}, phase: "active"},
		"no reply":                      {first: []fakeTurn{open, looksUp, {}}, phase: "active"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openShopper(t)
			fake.script("cbuyer", slices.Concat(tc.first, tc.second)...)
			thread := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
			if tc.second != nil {
				tells(t, ds, substrate.ChatInput{Thread: thread, Message: "And?", Autonomy: tc.autonomy})
			}
			if got, want := len(fake.requestsOf("cbuyer")), len(tc.first)+len(tc.second); got != want {
				t.Fatalf("%d model calls, want %d", got, want)
			}
			if got := dinner(t, ds, thread); got != tc.phase {
				t.Fatalf("the plan is %q, want %q", got, tc.phase)
			}
		})
	}
	t.Run("a chat that holds every call", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		fake.script("cbuyer", append(left, looksUp, says("May I look?"))...)
		thread := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
		tells(t, ds, substrate.ChatInput{Thread: thread, Message: "And?", Autonomy: autonomyAsk})
		fake.script("cbuyer", reply)
		if err := decideApproval(t, ds, substrate.ActorPerson, approvalsOf(t, ds, thread)[0].ID, approvalApproved); err != nil {
			t.Fatal(err)
		}
		settledOn(t, ds, thread, threadOK, reply.content)
		if got := dinner(t, ds, thread); got != "active" || len(fake.requestsOf("cbuyer")) != 6 {
			t.Fatalf("the plan is %q after %d model calls", got, len(fake.requestsOf("cbuyer")))
		}
	})
	t.Run("a run that is no chat", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		fake.script("cbuyer", open, looksUp, reply)
		res, err := ds.CallAgent(t.Context(), planner, "Plan dinner")
		if err != nil {
			t.Fatal(err)
		}
		if got := dinner(t, ds, res.Thread); got != "active" || len(fake.requestsOf("cbuyer")) != 3 {
			t.Fatalf("the plan is %q after %d model calls", got, len(fake.requestsOf("cbuyer")))
		}
	})
}

// The reply finishes the step that a run saved as the one it works on, and it
// is asked for that plan once, whatever comes of it.
func TestAStepTheReplyFinishedIsAskedFor(t *testing.T) {
	t.Parallel()
	open := savesPlan("done", "working")
	for name, tc := range map[string]struct {
		script []fakeTurn
		answer fakeTurn
		phase  string
	}{
		"the save its last act":   {[]fakeTurn{looksUp, open}, savesPlan("done", "done"), "completed"},
		"another plan saved last": {[]fakeTurn{open, wineWaits}, savesPlan("done", "done"), "completed"},
		"the same save again":     {[]fakeTurn{open}, open, "active"},
		"a save that is refused":  {[]fakeTurn{open}, fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"plan","name":"dinner","steps":[]}`}}}, "active"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openShopper(t)
			fake.script("cbuyer", append(tc.script, says("Dinner is planned."), tc.answer)...)
			res := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"})
			reqs := fake.requestsOf("cbuyer")
			if got := dinner(t, ds, res.Thread); got != tc.phase || len(reqs) != len(tc.script)+2 || res.Status != threadOK || res.Reply != "Dinner is planned." {
				t.Fatalf("the plan is %q after %d model calls and the run %+v", got, len(reqs), res)
			}
			asked := lastSent(reqs[len(reqs)-1])
			for _, want := range []string{`in the plan \"dinner\"`, "You saved it with a step at `working`", "No step is `working` any more."} {
				if !strings.Contains(asked, want) {
					t.Errorf("the question lacks %q: %s", want, asked)
				}
			}
			for _, not := range []string{"were told more", "save it as it is"} {
				if strings.Contains(asked, not) {
					t.Errorf("the question says %q: %s", not, asked)
				}
			}
		})
	}
}

// A save knows nothing of what is answered beside it, and reading the plan or
// failing to save it does not bring it up to date.
func TestOnlyASaveAfterTheWorkKeepsUpWithIt(t *testing.T) {
	t.Parallel()
	open := savesPlan("working")
	for name, script := range map[string][]fakeTurn{
		"a call beside it":  {{calls: append(slices.Clone(looksUp.calls), open.calls...)}},
		"the plan read":     {open, looksUp, readsPlans},
		"a save that fails": {open, {calls: []fakeCall{{"threadtask", `{"op":"plan","name":"dinner","steps":[]}`}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openShopper(t)
			fake.script("cbuyer", append(script, says("Dinner is planned."), savesPlan("done"))...)
			thread := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
			if got := dinner(t, ds, thread); got != "completed" || len(fake.requestsOf("cbuyer")) != len(script)+2 {
				t.Fatalf("the plan is %q after %d model calls", got, len(fake.requestsOf("cbuyer")))
			}
		})
	}
	t.Run("a message read after it", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		held, release := heldTurn(t)
		save := savesPlan("waiting")
		save.arrived, save.release = make(chan struct{}), held
		fake.script("cbuyer", save, says("Good."), savesPlan("done"))
		turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
		waitArrived(t, save.arrived, "the save's call")
		thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
		p := &pausable{ds: ds, fake: fake, person: context.Background(), agent: planner, model: "cbuyer", thread: thread}
		p.queues(t, p.person, substrate.ActorPerson, "q1", "I bought the rice")
		release()
		settledOn(t, ds, thread, threadOK, "Good.")
		if got := dinner(t, ds, thread); got != "completed" || !requestCarries(fake.requestsOf("cbuyer")[1], "I bought the rice") {
			t.Fatalf("the plan is %q", got)
		}
	})
	t.Run("a job's end beside it", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		held, release := heldTurn(t)
		save := savesPlan("working")
		save.arrived, save.release = make(chan struct{}), held
		fake.script("cbuyer", save, says("Dinner is planned."), savesPlan("done"))
		turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
		waitArrived(t, save.arrived, "the save's call")
		thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
		row, err := putReport(ds, thread, heldOf(threadProps(t, ds, thread)[propHeldTo]))
		if err != nil {
			t.Fatal(err)
		}
		ds.deliverJob(&agentJob{thread: thread, systemRow: row, ok: true}, `{"event":"toolCompleted","output":"done"}`)
		release()
		settledOn(t, ds, thread, threadOK, "Dinner is planned.")
		if got := dinner(t, ds, thread); got != "completed" || !requestCarries(fake.requestsOf("cbuyer")[1], "toolCompleted") {
			t.Fatalf("the plan is %q", got)
		}
	})
}

// What starts a run by itself is news for the plan, and so is what a run did
// before a limit cut it. Where a next run is about to start, that one is
// asked.
func TestAResumedRunIsAskedForThePlan(t *testing.T) {
	t.Parallel()
	start := func(t *testing.T, turns ...fakeTurn) (*dataset, *fakeLLM, string) {
		t.Helper()
		ds, fake := openShopper(t)
		fake.script("cbuyer", turns...)
		return ds, fake, tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
	}
	// goesOn has a job's end resume the thread, and the run reply and, where
	// it is asked, finish its plan.
	goesOn := func(t *testing.T, ds *dataset, fake *fakeLLM, thread, reply string, asked bool) {
		t.Helper()
		calls, want := len(fake.requestsOf("cbuyer"))+1, "active"
		fake.script("cbuyer", says(reply))
		if asked {
			fake.script("cbuyer", savesPlan("done"))
			calls, want = calls+1, "completed"
		}
		(&pausable{ds: ds, thread: thread}).tell(t)
		settledOn(t, ds, thread, threadOK, reply)
		if got := dinner(t, ds, thread); got != want || len(fake.requestsOf("cbuyer")) != calls {
			t.Fatalf("the plan is %q after %d model calls, want %q after %d", got, len(fake.requestsOf("cbuyer")), want, calls)
		}
	}
	watch := func(t *testing.T, ds *dataset, thread, kind, state string) {
		t.Helper()
		if err := ds.runRecordTx(t.Context(), substrate.ActorSystem, exemptConversation, func(tx *txn) error {
			_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMWatch, ID: "w1", Properties: map[string]any{
				"thread": thread, "rootThread": thread, "agent": planner, "kind": kind, "state": state,
				"remoteTask": strings.Repeat("a", 32), "revision": 1, "expiresAt": "2099-01-01T00:00:00Z",
			}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a job that ended", func(t *testing.T) {
		t.Parallel()
		ds, fake, thread := start(t, savesPlan("waiting"), says("It runs."))
		goesOn(t, ds, fake, thread, "It is done.", true)
	})
	for name, tc := range map[string]struct {
		kind, state string
		asked       bool
	}{
		"a followed pull request":    {watchKindGitHubCI, watchStateActive, true},
		"a check that runs":          {watchKindSandboxCheck, watchStateActive, false},
		"a command that runs":        {watchKindSandboxExec, watchStateActive, false},
		"a check that ended earlier": {watchKindSandboxCheck, watchStateCompleted, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, thread := start(t, savesPlan("waiting"), says("It runs."))
			watch(t, ds, thread, tc.kind, tc.state)
			goesOn(t, ds, fake, thread, "It is done.", tc.asked)
		})
	}
	t.Run("another chat's check", func(t *testing.T) {
		t.Parallel()
		ds, fake, thread := start(t, savesPlan("waiting"), says("It runs."), says("Hello."))
		watch(t, ds, tells(t, ds, substrate.ChatInput{Message: "Hello"}).Thread, watchKindSandboxCheck, watchStateActive)
		goesOn(t, ds, fake, thread, "It is done.", true)
	})
	t.Run("a job that works", func(t *testing.T) {
		t.Parallel()
		ds, fake, thread := start(t, savesPlan("waiting"), says("Both run."))
		other := &agentJob{thread: thread, callID: "other", done: make(chan struct{})}
		ds.jobs.add(other)
		goesOn(t, ds, fake, thread, "One is done.", false)
		close(other.done)
		goesOn(t, ds, fake, thread, "Both are done.", true)
	})
	t.Run("an answer", func(t *testing.T) {
		t.Parallel()
		ds, fake, thread := start(t, savesPlan("working"), fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, says("Which one?"))
		if calls := len(fake.requestsOf("cbuyer")); calls != 3 || dinner(t, ds, thread) != "active" {
			t.Fatalf("%d calls before the answer, and the plan is %q", calls, dinner(t, ds, thread))
		}
		fake.script("cbuyer", says("Red it is."), savesPlan("done"))
		answer(t, ds, onlyInteraction(t, ds))
		settledOn(t, ds, thread, threadOK, "Red it is.")
		if got := dinner(t, ds, thread); got != "completed" {
			t.Fatalf("the plan is %q after the answer", got)
		}
	})
	for name, tc := range map[string]struct {
		does  func(t *testing.T, p *pausable, question *substrate.Record)
		after []fakeTurn
		reply string
	}{
		"an answer while it worked": {func(t *testing.T, p *pausable, question *substrate.Record) {
			t.Helper()
			answer(t, p.ds, question)
		}, []fakeTurn{says("Red it is."), savesPlan("done")}, "Red it is."},
		"a question dismissed for a message": {func(t *testing.T, p *pausable, question *substrate.Record) {
			t.Helper()
			p.queues(t, p.person, substrate.ActorPerson, "q1", "You choose")
			if _, err := p.ds.Patch(p.person, substrate.ActorPerson, question.Kind, question.ID, substrate.PatchInput{
				Properties: map[string]any{"state": interactionDismissed}, IfVersion: &question.Version,
			}); err != nil {
				t.Fatal(err)
			}
		}, []fakeTurn{savesPlan("done")}, "Which one?"},
		"a question deleted while it worked": {func(t *testing.T, p *pausable, question *substrate.Record) {
			t.Helper()
			if _, err := p.ds.Delete(p.person, substrate.ActorPerson, question.Kind, question.ID, substrate.DeleteInput{}); err != nil {
				t.Fatal(err)
			}
		}, []fakeTurn{savesPlan("done")}, "Which one?"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openShopper(t)
			held, release := heldTurn(t)
			works := looksUp
			works.arrived, works.release = make(chan struct{}), held
			script := append([]fakeTurn{savesPlan("working"), {calls: []fakeCall{{"ask", askArgs}}}, works, says("Which one?")}, tc.after...)
			fake.script("cbuyer", script...)
			turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
			waitArrived(t, works.arrived, "the call beside the question")
			thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
			tc.does(t, &pausable{ds: ds, fake: fake, person: context.Background(), agent: planner, model: "cbuyer", thread: thread}, onlyInteraction(t, ds))
			release()
			settledOn(t, ds, thread, threadOK, tc.reply)
			if got := dinner(t, ds, thread); got != "completed" || len(fake.requestsOf("cbuyer")) != len(script) {
				t.Fatalf("the plan is %q after %d model calls", got, len(fake.requestsOf("cbuyer")))
			}
		})
	}
	for name, lands := range map[string]func(t *testing.T, ds *dataset, thread string){
		"a job's end beside the reply": func(t *testing.T, ds *dataset, thread string) {
			t.Helper()
			row, err := putReport(ds, thread, heldOf(threadProps(t, ds, thread)[propHeldTo]))
			if err != nil {
				t.Fatal(err)
			}
			ds.deliverJob(&agentJob{thread: thread, systemRow: row, ok: true}, `{"event":"toolCompleted","output":"done"}`)
		},
		"an earlier question answered beside the reply": func(t *testing.T, ds *dataset, _ string) {
			t.Helper()
			answer(t, ds, onlyInteraction(t, ds))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, thread := start(t, savesPlan("working"), fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, says("Which one?"))
			held, release := heldTurn(t)
			reply := says("I go on.")
			reply.arrived, reply.release = make(chan struct{}), held
			fake.script("cbuyer", looksUp, reply, says("Red it is."), savesPlan("done"))
			startChat(ds, planner, substrate.ChatInput{Thread: thread, Message: "Go on"})
			waitArrived(t, reply.arrived, "the reply's call")
			lands(t, ds, thread)
			release()
			settledOn(t, ds, thread, threadOK, "Red it is.")
			if got := dinner(t, ds, thread); got != "completed" || len(fake.requestsOf("cbuyer")) != 7 {
				t.Fatalf("the plan is %q after %d model calls", got, len(fake.requestsOf("cbuyer")))
			}
		})
	}
	t.Run("work beside a question left open", func(t *testing.T) {
		t.Parallel()
		ds, fake, thread := start(t, savesPlan("working"), fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, says("Which one?"))
		fake.script("cbuyer", looksUp, says("I take red."), savesPlan("done"))
		tells(t, ds, substrate.ChatInput{Thread: thread, Message: "Go on"})
		if got := dinner(t, ds, thread); got != "completed" {
			t.Fatalf("the plan is %q after it", got)
		}
	})
	t.Run("an agent that nothing resumes", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		mustPatchInternal(t, ds, kindAgent, planner, map[string]any{"resume": vocabulary.AgentResumeNever})
		fake.script("cbuyer", savesPlan("working"), fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, says("Which one?"), savesPlan("waiting"))
		thread := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
		if calls := len(fake.requestsOf("cbuyer")); calls != 4 {
			t.Fatalf("%d calls, and the plan is %q", calls, dinner(t, ds, thread))
		}
	})
	t.Run("work a limit cut", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		mustPatchInternal(t, ds, kindAgent, planner, map[string]any{"budgets": map[string]any{"maxTurns": 3}})
		fake.script("cbuyer", savesPlan("working"), looksUp, looksUp, says("Dinner is planned."), savesPlan("done"))
		thread := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
		settledOn(t, ds, thread, threadOK, "Dinner is planned.")
		if got := dinner(t, ds, thread); got != "completed" || len(nextRuns(t, ds, thread)) != 1 {
			t.Fatalf("the plan is %q after %d next runs", got, len(nextRuns(t, ds, thread)))
		}
	})
	t.Run("work its person has go on", func(t *testing.T) {
		t.Parallel()
		ds, fake := openShopper(t)
		mustPatchInternal(t, ds, kindAgent, planner, map[string]any{"budgets": map[string]any{"maxTurns": 3}})
		fake.script("cbuyer", savesPlan("waiting"), looksUp, looksUp)
		thread := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"}).Thread
		fake.script("cbuyer", says("Dinner is planned."), savesPlan("done"))
		res, err := ds.ContinueAgentTurn(t.Context(), substrate.ActorPerson, thread, nil)
		if err != nil || res.Reply != "Dinner is planned." {
			t.Fatalf("the person's Continue = %+v, %v", res, err)
		}
		if got := dinner(t, ds, thread); got != "completed" {
			t.Fatalf("the plan is %q after it", got)
		}
	})
}

// A call its person approves reports back once, to the run at work by then or
// as the start of the next one. The run that hears of it is asked.
func TestTheRunThatHearsOfAnApprovedCallIsAskedForThePlan(t *testing.T) {
	t.Parallel()
	for name, meanwhile := range map[string]bool{"while it works": true, "after its reply": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, _ := provisionMCPAgent(t)
			filing, files := heldTurn(t)
			server := ds.svc.mcpHTTPClient.Transport
			ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				if bytes.Contains(body, []byte("create_issue")) {
					<-filing
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
				return server.RoundTrip(r)
			})
			held, release := heldTurn(t)
			works := fakeTurn{calls: []fakeCall{{"mcp_demo_list_issues", `{}`}}, arrived: make(chan struct{}), release: held}
			fake.script("mcp", savesPlan("working"), fakeTurn{calls: []fakeCall{{"mcp_demo_create_issue", `{"title":"Rice"}`}}}, works)
			turn := startChat(ds, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Plan dinner"})
			waitArrived(t, works.arrived, "the call beside the approval")
			thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
			if err := decideApproval(t, ds, substrate.ActorPerson, approvalsOf(t, ds, thread)[0].ID, approvalApproved); err != nil {
				t.Fatal(err)
			}
			calls := 5
			if !meanwhile {
				calls++
				fake.script("mcp", says("It is on its way."))
				release()
				settledOn(t, ds, thread, threadOK, "It is on its way.")
			}
			fake.script("mcp", says("It is filed."), savesPlan("done"))
			files()
			if meanwhile {
				waitFor(t, "the report to reach the run", func() bool {
					v, _ := ds.runningThreads.Load(thread)
					l := v.(*agentLoop)
					l.jobMu.Lock()
					defer l.jobMu.Unlock()
					return len(l.jobInbox) == 1
				})
				release()
			}
			settledOn(t, ds, thread, threadOK, "It is filed.")
			if got := dinner(t, ds, thread); got != "completed" || len(fake.requestsOf("mcp")) != calls {
				t.Fatalf("the plan is %q after %d model calls, want %d", got, len(fake.requestsOf("mcp")), calls)
			}
		})
	}
}

// A message that waits is not kept waiting, and the run it starts is asked.
func TestAQueuedMessageGoesBeforeThePlan(t *testing.T) {
	t.Parallel()
	ds, fake := openShopper(t)
	held, release := heldTurn(t)
	last := fakeTurn{content: "Dinner is planned.", arrived: make(chan struct{}), release: held}
	fake.script("cbuyer", savesPlan("working"), looksUp, last, says("Wine too."), savesPlan("done"))
	turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
	waitArrived(t, last.arrived, "the reply's call")
	thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
	p := &pausable{ds: ds, fake: fake, person: context.Background(), agent: planner, model: "cbuyer", thread: thread}
	p.queues(t, p.person, substrate.ActorPerson, "q1", "And wine")
	release()
	settledOn(t, ds, thread, threadOK, "Wine too.")
	reqs := fake.requestsOf("cbuyer")
	if len(reqs) != 5 || !requestCarries(reqs[3], "And wine") || requestCarries(reqs[3], "Your reply has reached") {
		t.Fatalf("%d model calls, the fourth reading %v", len(reqs), conversation(t, reqs[min(3, len(reqs)-1)]))
	}
	if got := dinner(t, ds, thread); got != "completed" {
		t.Fatalf("the plan is %q after the second run", got)
	}
}

// One that the run read while it worked waits no longer.
func TestAMessageReadWhileItWorkedDoesNotHoldBackThePlan(t *testing.T) {
	t.Parallel()
	ds, fake := openShopper(t)
	held, release := heldTurn(t)
	works := looksUp
	works.arrived, works.release = make(chan struct{}), held
	fake.script("cbuyer", savesPlan("working"), works, looksUp, says("Dinner is planned."), savesPlan("done"))
	turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
	waitArrived(t, works.arrived, "the call that works")
	thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
	p := &pausable{ds: ds, fake: fake, person: context.Background(), agent: planner, model: "cbuyer", thread: thread}
	p.queues(t, p.person, substrate.ActorPerson, "q1", "Make it rice")
	release()
	settledOn(t, ds, thread, threadOK, "Dinner is planned.")
	if got := dinner(t, ds, thread); got != "completed" || !requestCarries(fake.requestsOf("cbuyer")[2], "Make it rice") {
		t.Fatalf("the plan is %q", got)
	}
}

// Whatever the model makes of it, the run ends as it was, and nothing but the
// save is carried out.
func TestOnlyThePlanIsSavedAfterTheReply(t *testing.T) {
	t.Parallel()
	notes := fakeCall{"threadtask", `{"op":"save","name":"dinner","goal":"Keep notes","artifact":"rice"}`}
	wine := fakeCall{"threadtask", `{"op":"plan","name":"wine","goal":"Buy wine","steps":[{"label":"Buy","status":"done"}]}`}
	asks := fakeCall{"ask", strings.Replace(askArgs, "{", `{"op":"plan","name":"dinner",`, 1)}
	padded := fakeCall{"threadtask", strings.Replace(savesPlan("done").calls[0].args, `"dinner"`, `" dinner "`, 1)}
	for name, tc := range map[string]struct {
		turn   fakeTurn
		phase  string
		tokens int
	}{
		"words":                   {fakeTurn{content: "All done.", promptTokens: 50}, "active", 80},
		"another call":            {fakeTurn{calls: []fakeCall{notes, {"query", `{"first":1}`}}, promptTokens: 50}, "active", 80},
		"another call beside it":  {fakeTurn{calls: []fakeCall{notes, savesPlan("done").calls[0]}, promptTokens: 50}, "completed", 80},
		"its name with spaces":    {fakeTurn{calls: []fakeCall{padded}, promptTokens: 50}, "completed", 80},
		"another plan":            {fakeTurn{calls: []fakeCall{wine}, promptTokens: 50}, "active", 80},
		"another tool":            {fakeTurn{calls: []fakeCall{asks}, promptTokens: 50}, "active", 80},
		"a call that is no JSON":  {fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"plan"`}}, promptTokens: 50}, "active", 80},
		"a goal the plan has not": {fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"plan","name":"dinner","goal":"Buy wine","steps":[{"label":"Buy","status":"done"}]}`}}, promptTokens: 50}, "active", 80},
		"a failure":               {fakeTurn{status: 400}, "active", 30},
		"a failure that costs":    {fakeTurn{noChoices: true, promptTokens: 50}, "active", 80},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := openShopper(t)
			fake.script("cbuyer", savesPlan("working"), looksUp, says("Dinner is planned."), tc.turn)
			res := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"})
			if len(fake.requestsOf("cbuyer")) != 4 || res.Status != threadOK || res.Reply != "Dinner is planned." || res.PromptTokens != tc.tokens {
				t.Fatalf("after %d calls the run ended as %+v", len(fake.requestsOf("cbuyer")), res)
			}
			if got := dinner(t, ds, res.Thread); got != tc.phase {
				t.Fatalf("the plan is %q, want %q", got, tc.phase)
			}
			if got := fake.requestsOf("cbuyer")[3]["stream"]; got != true {
				t.Fatalf("the call for the plan streams: %v", got)
			}
			tasks, err := ds.liveRowsOf(t.Context(), vocabulary.KindLLMTask)
			if err != nil || len(tasks) != 1 {
				t.Fatalf("%d records of work, want the plan alone: %v", len(tasks), err)
			}
			if asked, err := ds.liveRowsOf(t.Context(), vocabulary.KindLLMInteraction); err != nil || len(asked) != 0 {
				t.Fatalf("%d questions after the reply: %v", len(asked), err)
			}
		})
	}
}

// The call for the plan can leave out results the run's last call still held,
// so its provider may refuse the run's thinking there first.
func TestThePlanIsSavedWithoutTheThinkingItsProviderRefuses(t *testing.T) {
	t.Parallel()
	ds, fake := openShopper(t)
	fake.script("cbuyer", savesPlan("working", "pending"), thinks("rice", looksUp), thinks("done", says("Dinner is planned.")),
		refusesThinking, savesPlan("done", "done"))
	res := tells(t, ds, substrate.ChatInput{Message: "Plan dinner"})
	if got := dinner(t, ds, res.Thread); got != "completed" || res.Reply != "Dinner is planned." {
		t.Fatalf("the plan is %q after the reply %q", got, res.Reply)
	}
	calls := fake.requestsOf("cbuyer")
	for i, want := range map[int]bool{3: true, 4: false} {
		if got := strings.Contains(toolJSON(calls[i]), "thinking_blocks"); got != want {
			t.Fatalf("call %d carries the thinking: %v, want %v", i, got, want)
		}
	}
}

// A person who stops the run meanwhile keeps the reply they read.
func TestAStopWhileThePlanIsAskedForKeepsTheReply(t *testing.T) {
	t.Parallel()
	ds, fake := openShopper(t)
	held, _ := heldTurn(t)
	save := savesPlan("done")
	save.arrived, save.release = make(chan struct{}), held
	fake.script("cbuyer", savesPlan("working"), looksUp, says("Dinner is planned."), save)
	turn := startChat(ds, planner, substrate.ChatInput{Message: "Plan dinner"})
	waitArrived(t, save.arrived, "the call for the plan")
	thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
	if _, err := ds.StopAgentTurn(t.Context(), substrate.ActorPerson, thread); err != nil {
		t.Fatal(err)
	}
	settledOn(t, ds, thread, threadStopped, "Dinner is planned.")
	if got := dinner(t, ds, thread); got != "active" {
		t.Fatalf("the plan is %q after the stop", got)
	}
}

// The models a sandbox lets its conversation go to hold for this call as for
// any other.
func TestThePlanIsNotAskedForPastTheSandboxsModels(t *testing.T) {
	t.Parallel()
	works := fakeTurn{calls: []fakeCall{{envATool, `{}`}}}
	for name, tc := range map[string]struct {
		before []fakeTurn
		last   fakeTurn
		status string
		reply  string
	}{
		"the call for the plan": {[]fakeTurn{savesPlan("working"), works}, says("Checked."), threadOK, "Checked."},
		"any other call":        {[]fakeTurn{savesPlan("working")}, works, threadError, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake := newFakeLLM(t)
			ds := setupSessionSandboxes(t, fake)
			held, release := heldTurn(t)
			last := tc.last
			last.arrived, last.release = make(chan struct{}), held
			fake.script(leadModel, append(slices.Clone(tc.before), last)...)
			turn := startChat(ds, leadAgent, substrate.ChatInput{Message: "Check it", Environment: "env-a"})
			waitArrived(t, last.arrived, "the last call it may make")
			thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
			limitModels(t, ds, "env-a", "beta:model-b")
			release()
			settledOn(t, ds, thread, tc.status, tc.reply)
			if got, want := len(fake.requestsOf(leadModel)), len(tc.before)+1; got != want {
				t.Fatalf("%d model calls, want %d", got, want)
			}
		})
	}
}
