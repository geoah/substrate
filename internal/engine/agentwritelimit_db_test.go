package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// limitRepository adds the agents and the function the write-limit tests run:
// `asker` asks its person and writes tasks, and the rest reach it as a
// sub-agent or through a function's body. The `…quiet` ones and `callerlead`
// may ask and not write a task.
func limitRepository(t *testing.T) (ds *dataset, fake *fakeLLM, task string) {
	t.Helper()
	ds, fake = followupRepository(t)
	fn := func(name string) map[string]any { return map[string]any{"function": name} }
	agent := func(name string, writes []any, more map[string]any) map[string]any {
		data := map[string]any{
			"description": "The " + name + " agent", "prompt": "You are " + name + ".", "provider": "followupllm", "model": name,
			"permissions": map[string]any{"writes": writes},
		}
		for k, v := range more {
			data[k] = v
		}
		return vocabulary.AgentManifest(followupPkg, name, data)
	}
	relay := func(name, agent string) map[string]any {
		return vocabulary.FunctionManifest(followupPkg, name, map[string]any{
			"description": "Runs " + agent + ".", "runtime": vocabulary.RuntimePython,
			"permissions": map[string]any{"agents": []any{followupPkg + "/" + agent}},
			"source":      "def main(input, host):\n    return {\"output\": host.agents.call(\"" + followupPkg + "/" + agent + "\", \"go\")}\n",
		})
	}
	asks, both := []any{vocabulary.KindLLMInteraction}, []any{vocabulary.KindLLMInteraction, followupTaskKind}
	if _, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, []map[string]any{
		relay("relay", "asker"), relay("relaylead", "lead"),
		agent("asker", both, map[string]any{"tools": []any{fn(vocabulary.HostFunctionAsk), fn(vocabulary.HostFunctionWrite)}}),
		agent("lead", both, map[string]any{"subagents": []any{followupPkg + "/asker"}}),
		agent("leadquiet", asks, map[string]any{"subagents": []any{followupPkg + "/asker"}}),
		agent("caller", both, map[string]any{"tools": []any{fn(followupPkg + "/relay")}}),
		agent("callerlead", asks, map[string]any{"tools": []any{fn(followupPkg + "/relaylead")}}),
		agent("callerquiet", asks, map[string]any{"tools": []any{fn(followupPkg + "/relay")}}),
	}); err != nil {
		t.Fatalf("apply the agents: %v", err)
	}
	r, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: followupTaskKind, Properties: map[string]any{"name": "before", "status": "open"},
	})
	if err != nil {
		t.Fatalf("put task: %v", err)
	}
	return ds, fake, r.ID
}

// runFollowup fires a due follow-up of agent whose schedule allows writes.
func runFollowup(t *testing.T, ds *dataset, agent string, writes []any) {
	t.Helper()
	ctx := context.Background()
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		tx.scheduleTool = true
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindCoreScheduledAction, ID: "limited", Properties: map[string]any{
			"label": "Limited", "state": schedStateScheduled, "enabled": true, "notifyPolicy": "silent",
			"runAt": nowUTC().Add(-time.Second).Format(time.RFC3339Nano), "createdByAgent": followupPkg + "/broad",
			"writes": writes, "heldTo": map[string]any{},
			"action": map[string]any{"followup": map[string]any{"agent": followupPkg + "/" + agent, "prompt": "hi"}},
		}})
		return err
	}); err != nil {
		t.Fatalf("store the schedule: %v", err)
	}
	if n, err := ds.ProcessScheduledActions(ctx); err != nil || n != 1 {
		t.Fatalf("processed %d actions (%v), want 1", n, err)
	}
}

func renameTask(id string) fakeTurn {
	return fakeTurn{calls: []fakeCall{{"write", `{"op":"patch","kind":"` + followupTaskKind + `","id":"` + id + `","input":{"properties":{"name":"after"}}}`}}}
}

func taskNameOf(t *testing.T, ds *dataset, id string) string {
	t.Helper()
	row, err := ds.loadRowDB(context.Background(), eref{Kind: followupTaskKind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return propString(row, "name")
}

// A run that asks and is answered goes on in a new run of its thread. That run
// writes no more than the first one could, whoever set the limit: the schedule
// of a follow-up, a caller up the chain, or the agent whose function tool ran
// it.
func TestAResumedRunKeepsItsWriteLimit(t *testing.T) {
	t.Parallel()
	call := func(agent, tool, args string) func(t *testing.T, ds *dataset, fake *fakeLLM) {
		return func(t *testing.T, ds *dataset, fake *fakeLLM) {
			t.Helper()
			fake.script(agent, fakeTurn{calls: []fakeCall{{tool, args}}}, fakeTurn{content: "passed on"})
			if _, err := ds.CallAgent(context.Background(), followupPkg+"/"+agent, "go"); err != nil {
				t.Fatalf("call %s: %v", agent, err)
			}
		}
	}
	const sub = `{"input":"go"}`
	asks, both := []any{vocabulary.KindLLMInteraction}, []any{vocabulary.KindLLMInteraction, followupTaskKind}
	for name, tc := range map[string]struct {
		start func(t *testing.T, ds *dataset, fake *fakeLLM)
		want  string
	}{
		"a follow-up": {func(t *testing.T, ds *dataset, _ *fakeLLM) { runFollowup(t, ds, "asker", asks) }, "before"},
		"a follow-up that may write": {
			func(t *testing.T, ds *dataset, _ *fakeLLM) { runFollowup(t, ds, "asker", both) }, "after",
		},
		"a sub-agent of a follow-up": {func(t *testing.T, ds *dataset, fake *fakeLLM) {
			fake.script("lead", fakeTurn{calls: []fakeCall{{"asker", sub}}}, fakeTurn{content: "passed on"})
			runFollowup(t, ds, "lead", asks)
		}, "before"},
		"a sub-agent":                {call("leadquiet", "asker", sub), "before"},
		"a sub-agent that may write": {call("lead", "asker", sub), "after"},
		"a function's agent":         {call("callerquiet", "relay", `{}`), "before"},
		"a sub-agent of a function's agent": {func(t *testing.T, ds *dataset, fake *fakeLLM) {
			fake.script("lead", fakeTurn{calls: []fakeCall{{"asker", sub}}}, fakeTurn{content: "passed on"})
			call("callerlead", "relaylead", `{}`)(t, ds, fake)
		}, "before"},
		"a function's agent that may write": {call("caller", "relay", `{}`), "after"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, task := limitRepository(t)
			fake.script("asker", fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, fakeTurn{content: "asked"})
			tc.start(t, ds, fake)
			question := onlyInteraction(t, ds)
			fake.script("asker", renameTask(task), fakeTurn{content: "finished"})
			answer(t, ds, question)
			waitFor(t, "the resumed run", func() bool { return len(fake.requestsOf("asker")) >= 4 })
			if got := taskNameOf(t, ds, task); got != tc.want {
				t.Errorf("the task reads %q after the resume, want %q", got, tc.want)
			}
			// The run reads why, as it does for any write past its agent's own.
			said := toolJSON(fake.requestsOf("asker")[3]["messages"])
			if refused := strings.Contains(said, "effective emit"); refused != (tc.want == "before") {
				t.Errorf("the resumed run read a refusal: %v, in %s", refused, said)
			}
		})
	}
}

// A limit of no kinds is a limit. It holds a person's message into the
// thread as it holds a resume, no hand but the loop's changes it, and a
// thread from before limits were kept goes on as it did.
func TestAThreadsWriteLimitIsTheLoopsAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake, task := limitRepository(t)
	fake.script("asker", fakeTurn{content: "nothing to do"})
	runFollowup(t, ds, "asker", nil)
	action, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindCoreScheduledAction, ID: "limited"})
	if err != nil || action == nil {
		t.Fatalf("read the schedule: %v", err)
	}
	thread := propRefID(action.Props["lastThread"])
	limit := func() any {
		t.Helper()
		row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
		if err != nil || row == nil {
			t.Fatalf("read the thread: %v", err)
		}
		return row.Props[propThreadWriteLimit]
	}
	none := map[string]any{propThreadWriteLimitKinds: []any{}}
	if got := limit(); !jsonEqual(got, none) {
		t.Fatalf("the follow-up's limit = %v, want %v", got, none)
	}

	ag, err := ds.registry().ResolveAgent(followupPkg + "/asker")
	if err != nil {
		t.Fatal(err)
	}
	app := substrate.WithScopes(ctx, []string{"write:" + typeThread, "read:" + typeThread})
	for name, hand := range map[string]struct {
		ctx   context.Context
		actor substrate.Actor
	}{
		"the owner":      {ctx, substrate.ActorPerson},
		"an agent":       {ctx, substrate.Actor(ag.Actor())},
		"an app's token": {app, substrate.AppActor("app.example.test")},
	} {
		for change, value := range map[string]any{
			"widens": map[string]any{propThreadWriteLimitKinds: []any{"*"}}, "empties": map[string]any{}, "removes": nil,
		} {
			if _, err := ds.Patch(hand.ctx, hand.actor, typeThread, thread, substrate.PatchInput{
				Properties: map[string]any{propThreadWriteLimit: value},
			}); !errors.Is(err, substrate.ErrForbidden) {
				t.Errorf("%s %s the limit: %v", name, change, err)
			}
		}
		if _, err := ds.Put(hand.ctx, hand.actor, substrate.PutInput{Kind: typeThread, ID: "forged", Properties: map[string]any{
			"agent": followupPkg + "/asker", "provider": "followupllm", "model": "asker", "mode": "chat", "status": threadOK,
			"agentDepth": 0, "startedAt": nowUTC().Format(time.RFC3339Nano), propThreadWriteLimit: none,
		}}); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s made a thread with a limit: %v", name, err)
		}
	}
	// Deleting the thread and putting it back does not shed the limit.
	if _, err := ds.Delete(ctx, substrate.ActorPerson, typeThread, thread, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeThread, ID: thread, Properties: map[string]any{
		"agent": followupPkg + "/asker", "provider": "followupllm", "model": "asker", "mode": "schedule", "status": threadOK,
		"agentDepth": 0, "startedAt": nowUTC().Format(time.RFC3339Nano),
	}}); err != nil {
		t.Fatalf("put the thread back: %v", err)
	}
	if got := limit(); !jsonEqual(got, none) {
		t.Fatalf("the limit after the changes = %v, want %v", got, none)
	}

	say := func(want string) {
		t.Helper()
		fake.script("asker", renameTask(task), fakeTurn{content: "done"})
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, followupPkg+"/asker", substrate.ChatInput{Thread: thread, Message: "Rename it."}, nil); err != nil {
			t.Fatalf("a message into the thread: %v", err)
		}
		if got := taskNameOf(t, ds, task); got != want {
			t.Errorf("the task reads %q after a message, want %q", got, want)
		}
	}
	say("before")
	if err := ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: typeThread, ID: thread}, substrate.PatchInput{Properties: map[string]any{propThreadWriteLimit: nil}})
		return err
	}); err != nil {
		t.Fatalf("make it a thread of an older release: %v", err)
	}
	say("after")
}

// Moss is the one shipped agent that schedules, and it writes everything: no
// shipped agent loses a write to a schedule Moss makes.
func TestNoShippedAgentLosesAWriteToMossSchedules(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	for _, name := range []string{"moss", "architect", "librarian", "secretary", "coder", "helper", "reviewer"} {
		ag, err := ds.registry().ResolveAgent(vocabulary.PackageAssistant + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		schedules := slices.ContainsFunc(ag.Tools, func(tool vocabulary.AgentTool) bool { return tool.Callable == vocabulary.HostFunctionSchedule })
		if schedules != (name == "moss") {
			t.Errorf("%s holds core/schedule: %v", name, schedules)
		}
		if got := effectiveEmit(ag.Emit, []string{"*"}, true); !slices.Equal(got, ag.Emit) {
			t.Errorf("%s writes %v under Moss, want its own %v", name, got, ag.Emit)
		}
	}
}
