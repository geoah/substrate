package engine

import (
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestThreadTasksWithoutEnvironment(t *testing.T) {
	ds := openInternalDataset(t)
	fake := newFakeLLM(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = shopPackage + "/buyer"
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeProvider, ID: "cataloguellm", Properties: map[string]any{
		"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "fixture",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(shopPackage, 1),
		vocabulary.AgentManifest(shopPackage, "writer", map[string]any{"description": "titles menus", "prompt": "Give the title alone.", "provider": "cataloguellm", "model": "writer"}),
		vocabulary.AgentManifest(shopPackage, "buyer", map[string]any{"description": "plans meals", "prompt": "Plan dinner.", "provider": "cataloguellm", "model": "cbuyer", "tools": []any{map[string]any{"function": vocabulary.HostFunctionThreadTask}}}),
	}); err != nil {
		t.Fatal(err)
	}
	fake.script("writer", fakeTurn{content: "Dinner"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, shopPackage+"/writer", substrate.ChatInput{Message: "Title my menu"}, nil); err != nil {
		t.Fatal(err)
	}
	if tools := toolNamesSent(t, fake.requestsOf("writer")[0]); len(tools) != 0 {
		t.Fatalf("agent with no tools sent %v", tools)
	}
	save := fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"save","name":"menu","goal":"Plan dinner","next":"Pick fruit","artifact":"rice and lentils"}`}}}
	list := fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"list"}`}}}
	fake.script("cbuyer", save, fakeTurn{content: "Saved"}, list, fakeTurn{content: "Recovered"}, list, fakeTurn{content: "Fresh"}, save, fakeTurn{content: "Waiting."}, fakeTurn{content: "Approved."})
	chat := func(in substrate.ChatInput) string {
		t.Helper()
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res.Thread
	}
	thread := chat(substrate.ChatInput{Message: "Plan dinner", Autonomy: "auto", Effort: "medium"})
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
	if err != nil || len(rows) != 1 || propRefID(rows[0].Props["thread"]) != thread || rows[0].Props["workspace"] != nil {
		t.Fatalf("standalone task: %v %v %v", rows, err, threadMessages(t, ds, thread))
	}
	chat(substrate.ChatInput{Thread: thread, Message: "What's left?", Autonomy: "read"})
	if !strings.Contains(toolJSON(lastRequestMessages(t, fake, "cbuyer")), "rice and lentils") || len(approvalsOf(t, ds, thread)) != 0 {
		t.Fatalf("checkpoint not visible: %v", threadMessages(t, ds, thread))
	}
	other := chat(substrate.ChatInput{Message: "What are we doing?", Autonomy: "read"})
	if strings.Contains(toolJSON(lastRequestMessages(t, fake, "cbuyer")), "rice and lentils") {
		t.Fatal("tasks crossed conversations")
	}
	chat(substrate.ChatInput{Thread: other, Message: "Record a plan"})
	cards := approvalsOf(t, ds, other)
	if len(cards) != 1 {
		t.Fatalf("expected one held write: %v", threadMessages(t, ds, other))
	}
	if tasks, _ := ds.liveRowsOf(ctx, vocabulary.KindLLMTask); len(tasks) != 1 {
		t.Fatal("unapproved task saved")
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approved task", func() bool { return len(decidedRows(t, ds, other)) > 0 })
	if tasks, _ := ds.liveRowsOf(ctx, vocabulary.KindLLMTask); len(tasks) != 2 {
		t.Fatal(approvalRow(t, ds, cards[0].ID).Props)
	}
}

func TestThreadTaskRespectsOfferedAlias(t *testing.T) {
	ds, _ := openAgentDataset(t)
	ctx := t.Context()
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(shopPackage, 1),
		vocabulary.FunctionManifest(shopPackage, "menu", map[string]any{
			"description": "Plan a menu", "runtime": vocabulary.RuntimePython, "effect": vocabulary.FunctionEffectRead,
			"source": "def main(input, host):\n    return {'output':'Dinner'}\n", "offer": map[string]any{"agents": true, "name": "threadtask"},
		}),
		vocabulary.AgentManifest(shopPackage, "cook", map[string]any{
			"description": "plans meals", "prompt": "Plan dinner.", "provider": "cataloguellm", "model": "cook",
			"toolsFrom": []any{map[string]any{"functions": shopPackage + "/*"}},
		}),
	}); err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(shopPackage + "/cook")
	if err != nil {
		t.Fatal(err)
	}
	loop := agentLoop{ds: ds, ag: ag}
	if err := loop.buildTools(ctx); err != nil {
		t.Fatal(err)
	}
	if tool := loop.byName["threadtask"]; tool.fn == nil || tool.fn.Identity() != shopPackage+"/menu" || loop.byName["threadtask_2"].builtin != vocabulary.AgentToolThreadTask {
		t.Fatalf("tools = %v", loop.byName)
	}
}
