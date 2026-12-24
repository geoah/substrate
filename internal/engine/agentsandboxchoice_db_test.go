package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	leadAgent  = envPkg + "/lead"
	envATool   = "mcp_env_a_workspace_status"
	envBTool   = "mcp_env_b_workspace_status"
	leadModel  = "model-a"
	childModel = "model-b"
)

func chooseTurn(id string) fakeTurn {
	return fakeTurn{calls: []fakeCall{{chooseSandboxBuiltin, fmt.Sprintf(`{"sandbox":%q}`, id)}}}
}

// sandboxesOffered is what one request's sandbox card lets the model pick,
// and the card's words. nil means the request carried no card.
func sandboxesOffered(t *testing.T, req map[string]any) ([]string, string) {
	t.Helper()
	tools, _ := req["tools"].([]any)
	for _, v := range tools {
		tool, _ := v.(map[string]any)
		fn, _ := tool["function"].(map[string]any)
		if fn["name"] != chooseSandboxBuiltin {
			continue
		}
		params, _ := fn["parameters"].(map[string]any)
		props, _ := params["properties"].(map[string]any)
		sandbox, _ := props["sandbox"].(map[string]any)
		words, _ := fn["description"].(string)
		return anyStrings(sandbox["enum"]), words
	}
	return nil, ""
}

// systemSent is the system prompt of one request, and lastSent its newest
// message.
func systemSent(req map[string]any) string {
	messages, _ := req["messages"].([]any)
	return unescapedJSON(messages[0])
}

func lastSent(req map[string]any) string {
	messages, _ := req["messages"].([]any)
	return unescapedJSON(messages[len(messages)-1])
}

// toolAnswers are what one request carries as the answers to the calls of a
// tool, oldest first.
func toolAnswers(req map[string]any, tool string) []string {
	messages, _ := req["messages"].([]any)
	calls := map[string]string{}
	var answers []string
	for _, v := range messages {
		message, _ := v.(map[string]any)
		made, _ := message["tool_calls"].([]any)
		for _, c := range made {
			call, _ := c.(map[string]any)
			fn, _ := call["function"].(map[string]any)
			id, _ := call["id"].(string)
			calls[id], _ = fn["name"].(string)
		}
		if id, _ := message["tool_call_id"].(string); message["role"] == "tool" && calls[id] == tool {
			answer, _ := message["content"].(string)
			answers = append(answers, answer)
		}
	}
	return answers
}

func limitModels(t *testing.T, ds *dataset, env string, models ...any) {
	t.Helper()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, env, substrate.PatchInput{
		Properties: map[string]any{"allowedModels": models},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentOpensTheSandboxARequestNeeds(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	// A model list keeps a sandbox out of every conversation not bound to it.
	for _, env := range []string{"env-a", "env-b"} {
		limitModels(t, ds, env, "alpha:model-a", "beta:model-b")
	}

	fake.script(leadModel,
		chooseTurn("env-ungranted"),
		// The first choice of one response holds for the rest of it.
		fakeTurn{calls: []fakeCall{{chooseSandboxBuiltin, `{"sandbox":"env-a"}`}, {chooseSandboxBuiltin, `{"sandbox":"env-b"}`}}},
		fakeTurn{calls: []fakeCall{{envATool, `{}`}, {"child", `{"input":"check"}`}}},
		fakeTurn{content: "Fixed."},
		fakeTurn{content: "Still here."})
	fake.script(childModel, fakeTurn{content: "Checked."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix the parser in repo-a"}, nil)
	if err != nil || res.Status != threadOK {
		t.Fatalf("chat: %+v, %v", res, err)
	}
	reqs := fake.requestsOf(leadModel)
	ids, words := sandboxesOffered(t, reqs[0])
	if !slices.Equal(ids, []string{"env-a", "env-b"}) {
		t.Fatalf("offered %v", ids)
	}
	if !strings.Contains(words, `"repository":"team/repo-a","base":"main","directory":"svc","pullRequests":false`) ||
		strings.Contains(words, "team/repo-c") || strings.Contains(words, "team/repo-d") {
		t.Fatalf("card says %s", words)
	}
	if system := systemSent(reqs[0]); slices.Contains(toolNamesSent(t, reqs[0]), envATool) ||
		strings.Contains(system, "team/repo-a") || strings.Contains(system, "<sandbox>") {
		t.Fatal("the sandbox was open before the choice")
	}

	// A refused choice leaves the conversation as it was.
	if again, _ := sandboxesOffered(t, reqs[1]); !slices.Equal(again, ids) || !strings.Contains(lastSent(reqs[1]), "sandbox access revoked") {
		t.Fatalf("after a refused choice: %v, %s", again, lastSent(reqs[1]))
	}

	opened := reqs[2]
	names := toolNamesSent(t, opened)
	if !slices.Contains(names, envATool) || slices.Contains(names, envBTool) || slices.Contains(names, chooseSandboxBuiltin) {
		t.Fatalf("tools after the choice: %v", names)
	}
	if got := toolAnswers(opened, chooseSandboxBuiltin); len(got) != 3 || !strings.Contains(got[1], `"opened":{"id":"env-a"`) ||
		!strings.Contains(got[2], "already works in sandbox env-a") {
		t.Fatalf("the choices answered %q", got)
	}
	if system := systemOf(t, opened); !strings.Contains(system, engineGuidance+"\n\n<sandbox>\n"+draftGuidance+"\n</sandbox>\n\n") {
		t.Fatalf("the instructions lack the rules for a draft: %s", system)
	}
	for _, want := range []string{"<session_environment", "team/repo-a", "Review team A"} {
		if !strings.Contains(systemSent(opened), want) {
			t.Fatalf("the instructions lack %q: %s", want, systemSent(opened))
		}
	}
	if got := toolAnswers(reqs[3], envATool); len(got) != 1 || !strings.Contains(got[0], `{\"env\":\"A\"}`) {
		t.Fatalf("the sandbox answered %q", got)
	}
	child := toolNamesSent(t, fake.requestsOf(childModel)[0])
	if !slices.Contains(child, envATool) || slices.Contains(child, envBTool) || slices.Contains(child, chooseSandboxBuiltin) {
		t.Fatalf("helper's tools: %v", child)
	}
	if !strings.Contains(systemSent(fake.requestsOf(childModel)[0]), "<sandbox>") {
		t.Fatal("a sub-agent with the tools for a draft lacks their rules")
	}

	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: res.Thread})
	if err != nil {
		t.Fatal(err)
	}
	if threadEnvironment(row) != "env-a" || propString(row, "environmentBinding") == "" {
		t.Fatalf("thread keeps %q", threadEnvironment(row))
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: res.Thread, Message: "And now?"}, nil); err != nil {
		t.Fatal(err)
	}
	next := fake.requestsOf(leadModel)[4]
	if !slices.Equal(toolNamesSent(t, next), names) || systemSent(next) != systemSent(opened) {
		t.Fatalf("the next message changed the tools or the instructions: %v", toolNamesSent(t, next))
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: res.Thread, Message: "Switch", Environment: "env-b"}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("changed the sandbox an agent chose: %v", err)
	}
	// A call replayed from before the choice opens nothing else.
	fake.script(leadModel, chooseTurn("env-b"), fakeTurn{content: "Kept."})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: res.Thread, Message: "Use repo-b"}, nil); err != nil {
		t.Fatal(err)
	}
	if row, err = ds.loadRowDB(ctx, eref{Kind: typeThread, ID: res.Thread}); err != nil || threadEnvironment(row) != "env-a" {
		t.Fatalf("a later call moved the thread to %q, %v", threadEnvironment(row), err)
	}
}

func TestSandboxChoiceIsThePersonsOwn(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	last := func(model string) map[string]any {
		reqs := fake.requestsOf(model)
		return reqs[len(reqs)-1]
	}
	open := func(in substrate.ChatInput) {
		t.Helper()
		in.Message = "Fix it"
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, in, nil); err != nil {
			t.Fatal(err)
		}
	}

	fake.script(leadModel, fakeTurn{calls: []fakeCall{{"child", `{"input":"check"}`}}}, fakeTurn{content: "Done."})
	fake.script(childModel, fakeTurn{content: "Checked."})
	open(substrate.ChatInput{})
	if ids, _ := sandboxesOffered(t, last(leadModel)); !slices.Equal(ids, []string{"env-a", "env-b"}) {
		t.Fatalf("offered %v", ids)
	}
	if ids, _ := sandboxesOffered(t, last(childModel)); ids != nil {
		t.Fatal("a helper chooses its caller's sandbox")
	}

	for name, in := range map[string]substrate.ChatInput{
		"chosen by the person": {Environment: "env-b"},
		"switched off":         {Environment: noSandbox},
	} {
		fake.script(leadModel, fakeTurn{content: "Done."})
		open(in)
		if ids, _ := sandboxesOffered(t, last(leadModel)); ids != nil {
			t.Fatalf("%s: offered %v", name, ids)
		}
	}

	// Planning runs nothing, so it opens nothing.
	fake.script(leadModel, chooseTurn("env-a"), fakeTurn{content: "Planned."})
	open(substrate.ChatInput{Autonomy: autonomyPlan})
	if ids, _ := sandboxesOffered(t, last(leadModel)); ids != nil || !strings.Contains(lastSent(last(leadModel)), "Plan only") {
		t.Fatalf("planning offered %v and answered %s", ids, lastSent(last(leadModel)))
	}

	// The person's model list holds for the agent's choice too.
	limitModels(t, ds, "env-a", "beta:model-b")
	fake.script(leadModel, chooseTurn("env-a"), fakeTurn{content: "Done."})
	open(substrate.ChatInput{})
	if ids, _ := sandboxesOffered(t, last(leadModel)); !slices.Equal(ids, []string{"env-b"}) || !strings.Contains(lastSent(last(leadModel)), "does not permit this model") {
		t.Fatalf("another model's sandbox: offered %v, answered %s", ids, lastSent(last(leadModel)))
	}

	// An app acts for the person and cannot choose for them, and neither can
	// a call no person made.
	token, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "client", ClientID: "https://client.example.test/app", ClientName: "client"})
	if err != nil {
		t.Fatal(err)
	}
	fake.script(leadModel, fakeTurn{content: "Done."}, fakeTurn{content: "Done."})
	if _, err := ds.ChatAgent(substrate.WithPrincipal(ctx, token.ID), substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it"}, nil); err != nil {
		t.Fatal(err)
	}
	if ids, _ := sandboxesOffered(t, last(leadModel)); ids != nil {
		t.Fatalf("an app's turn was offered %v", ids)
	}
	if _, err := ds.CallAgent(context.Background(), leadAgent, "Fix it"); err != nil {
		t.Fatal(err)
	}
	if ids, _ := sandboxesOffered(t, last(leadModel)); ids != nil {
		t.Fatalf("a call without a person was offered %v", ids)
	}
}

// A failed write leaves both the stored conversation and the run unbound.
func TestSandboxChoiceThatCannotBeStored(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	person := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script(leadModel, fakeTurn{content: "Hello."})
	res, err := ds.ChatAgent(person, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(leadAgent)
	if err != nil {
		t.Fatal(err)
	}
	run := func() *agentLoop {
		return &agentLoop{
			ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: res.Thread, model: leadModel,
			provider: &providerConfig{id: "alpha"}, in: agentInvocation{mode: agentModeChat},
		}
	}
	l := run()
	ctx, cancel := context.WithCancel(person)
	ds.afterPinnedRead = cancel
	out, ok := l.chooseSandbox(ctx, map[string]any{"sandbox": "env-a"})
	ds.afterPinnedRead = nil
	if ok || l.in.environment != "" || l.in.environmentBinding != "" || l.pinnedBlock != "" || l.sandboxChosen {
		t.Fatalf("a choice that was not stored holds in the run: %v %s %+v", ok, out, l.in)
	}
	row, err := ds.loadRowDB(person, eref{Kind: typeThread, ID: res.Thread})
	if err != nil || threadEnvironment(row) != "" {
		t.Fatalf("thread keeps %q, %v", threadEnvironment(row), err)
	}
	if out, ok := l.chooseSandbox(person, map[string]any{"sandbox": "env-a"}); !ok {
		t.Fatalf("a second try: %s", out)
	}

	// A run that never learned its write landed neither moves the
	// conversation nor fails to continue in the sandbox it holds.
	unaware := run()
	if out, ok := unaware.chooseSandbox(person, map[string]any{"sandbox": "env-b"}); ok || !strings.Contains(out, "already works in sandbox env-a") || unaware.in.environment != "" {
		t.Fatalf("moved to another sandbox: %v %s %+v", ok, out, unaware.in)
	}
	if out, ok := unaware.chooseSandbox(person, map[string]any{"sandbox": "env-a"}); !ok || unaware.in.environment != "env-a" || !unaware.sandboxChosen {
		t.Fatalf("the sandbox it holds: %v %s %+v", ok, out, unaware.in)
	}
	if row, err = ds.loadRowDB(person, eref{Kind: typeThread, ID: res.Thread}); err != nil || threadEnvironment(row) != "env-a" {
		t.Fatalf("thread keeps %q, %v", threadEnvironment(row), err)
	}
}

// A conversation keeps reaching what it left open before it chose.
func TestSandboxChoiceLeavesNoWorkBehind(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	offered := func(thread string, turns ...fakeTurn) ([]string, string) {
		t.Helper()
		before := len(fake.requestsOf(leadModel))
		fake.script(leadModel, append(turns, fakeTurn{content: "Done."})...)
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: thread, Message: "Fix the parser"}, nil); err != nil {
			t.Fatal(err)
		}
		reqs := fake.requestsOf(leadModel)
		ids, _ := sandboxesOffered(t, reqs[before])
		return ids, lastSent(reqs[len(reqs)-1])
	}
	draft := func(thread, env, phase string, expires time.Time) {
		t.Helper()
		if err := ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
			wid := workerWorkspaceID(thread + env)
			if _, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMWorkspace, ID: wid, Properties: map[string]any{
				"thread": thread, "agent": leadAgent, "environment": env,
			}}); err != nil {
				return err
			}
			_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: workerTaskID(wid, "draft"), Properties: map[string]any{
				"thread": thread, "agent": leadAgent, "workspace": wid, "goal": "Fix", "operation": "workspace_open", "phase": phase,
				"revision": 1, "remoteId": strings.Repeat("a", 32), "expiresAt": expires.Format(time.RFC3339),
			}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	both := []string{"env-a", "env-b"}

	fake.script(leadModel, fakeTurn{content: "Hello."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	later := nowUTC().Add(time.Hour)
	draft(res.Thread, "env-b", "opened", nowUTC().Add(-time.Hour))
	if ids, _ := offered(res.Thread); !slices.Equal(ids, both) {
		t.Fatalf("beside an expired draft: %v", ids)
	}
	draft(res.Thread, "env-b", "opened", later)
	if ids, answer := offered(res.Thread, chooseTurn("env-a")); !slices.Equal(ids, []string{"env-b"}) || !strings.Contains(answer, "in sandbox env-b") {
		t.Fatalf("beside an open draft: %v, %s", ids, answer)
	}
	draft(res.Thread, "env-a", "checked", later)
	if ids, _ := offered(res.Thread); ids != nil {
		t.Fatalf("beside drafts in both: %v", ids)
	}
	draft(res.Thread, "env-a", "closed", later)
	draft(res.Thread, "env-b", draftMerged, later)
	if ids, _ := offered(res.Thread); !slices.Equal(ids, both) {
		t.Fatalf("after one draft closed and the other was merged: %v", ids)
	}

	// A call that waits for approval holds its sandbox the same way.
	fake.script(leadModel, fakeTurn{calls: []fakeCall{{envBTool, `{}`}}}, fakeTurn{content: "It waits for you."})
	res, err = ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Look around", Autonomy: autonomyAsk}, nil)
	if err != nil {
		t.Fatal(err)
	}
	waiting := approvalsOf(t, ds, res.Thread)
	if len(waiting) != 1 {
		t.Fatalf("%d approvals", len(waiting))
	}
	if ids, _ := offered(res.Thread); !slices.Equal(ids, []string{"env-b"}) {
		t.Fatalf("beside a call that waits: %v", ids)
	}
}

// The message that opened a chat named no sandbox, so its repeat names none
// either after the agent opened one.
func TestRepeatOfTheMessageBeforeASandboxChoice(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	send := func(id, env string) (*substrate.AgentResult, error) {
		return ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it", MessageID: id, Environment: env}, nil)
	}
	fake.script(leadModel, chooseTurn("env-a"), fakeTurn{content: "Fixed."})
	first, err := send("agent-chose", "")
	if err != nil {
		t.Fatal(err)
	}
	sent := len(fake.requestsOf(leadModel))
	if _, err := send("agent-chose", ""); err != nil {
		t.Fatalf("the same message again: %v", err)
	}
	if _, err := send("agent-chose", "env-a"); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("the same id for another request: %v", err)
	}
	if got := len(fake.requestsOf(leadModel)); got != sent {
		t.Fatalf("a repeat ran the agent: %d requests, then %d", sent, got)
	}
	fake.script(leadModel, fakeTurn{content: "Fixed."})
	if _, err := send("person-chose", "env-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := send("person-chose", ""); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("a repeat without the sandbox its person chose: %v", err)
	}
	// Whether the agent chose is the loop's word alone.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeThread, first.Thread, substrate.PatchInput{Properties: map[string]any{propSandboxByAgent: false}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("a hand rewrote who chose the sandbox: %v", err)
	}
}

func TestSandboxChoiceSaysWhenItsListIsCut(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	put := func(kind, id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	offered := func() ([]string, string) {
		t.Helper()
		fake.script(leadModel, fakeTurn{content: "Done."})
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it"}, nil); err != nil {
			t.Fatal(err)
		}
		reqs := fake.requestsOf(leadModel)
		return sandboxesOffered(t, reqs[len(reqs)-1])
	}
	for i := 2; i <= maxSandboxOptions; i++ {
		if i == maxSandboxOptions {
			if ids, words := offered(); len(ids) != maxSandboxOptions || strings.Contains(words, "There are more") {
				t.Fatalf("a full list: %d, %s", len(ids), words)
			}
		}
		id := fmt.Sprintf("env-more-%02d", i)
		put(vocabulary.KindLLMMCPServer, id, map[string]any{
			"label": id, "preset": "sandbox", "enabled": true, "transport": "streamablehttp", "url": "https://" + id + ".example.test/mcp",
			"toolPrefix": strings.ReplaceAll(id, "-", "_"), "auth": map[string]any{"type": "none"},
			"policy": map[string]any{"mode": "readwrite", "trustReadOnlyHint": true},
		})
		if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, id); err != nil {
			t.Fatal(err)
		}
		put(vocabulary.KindLLMEnvironment, id, map[string]any{
			"label": id, "provider": id, "lifecycle": "ondemand", "enabled": true,
			"repository": "team/" + id, "base": "main", "directory": ".", "runtime": "docker",
		})
		row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		put(vocabulary.KindLLMGrant, id, map[string]any{
			"binding": propString(row, "grantBinding"), "provider": id, "agent": leadAgent, "tools": []any{"workspace_status"},
		})
	}
	if ids, words := offered(); len(ids) != maxSandboxOptions || !strings.Contains(words, "There are more") {
		t.Fatalf("a cut list: %d, %s", len(ids), words)
	}
}

// An environment the owner just added is named with the reason it cannot be
// opened yet, without an id to try, and a follow-up in the same chat opens it
// once it is ready.
func TestSandboxChoiceNamesWhatIsNotReady(t *testing.T) {
	t.Parallel()
	ds, fake, m := connectedKitchen(t, nil)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	m.set(func() { m.state = machine.StatePreparing })
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(envPkg, 0),
		vocabulary.AgentManifest(envPkg, "lead", map[string]any{
			"description": "Lead cook", "prompt": "Cook.", "provider": "mcpllm", "model": "mcp",
			"toolsFrom": []any{map[string]any{"mcp": "*"}}, "tools": []any{map[string]any{"function": vocabulary.HostFunctionSchedule}},
		}),
	}); err != nil {
		t.Fatal(err)
	}
	add := func(id, label string) {
		t.Helper()
		mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: id, Properties: map[string]any{
			"label": label, "enabled": true, "lifecycle": "ondemand",
			"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
			"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
		}})
	}
	allow := func(id string) {
		t.Helper()
		mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: id, Properties: map[string]any{
			"binding":  propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, id), "grantBinding"),
			"provider": id, "agent": leadAgent, "tools": []any{"run_script"},
		}})
	}
	chat := func(thread string, turns ...fakeTurn) (string, []string, string) {
		t.Helper()
		before := len(fake.requestsOf("mcp"))
		fake.script("mcp", append(turns, fakeTurn{content: "Done."})...)
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: thread, Message: "Fix the recipes"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids, words := sandboxesOffered(t, fake.requestsOf("mcp")[before])
		return res.Thread, ids, words
	}
	says := func(when string, ids []string, words string, want ...string) {
		t.Helper()
		if len(ids) != 0 || !strings.Contains(words, "None can be opened now.") || strings.Contains(words, "pantry-1") {
			t.Fatalf("%s: offered %v, %s", when, ids, words)
		}
		for _, w := range want {
			if !strings.Contains(words, w) {
				t.Fatalf("%s: the card lacks %q: %s", when, w, words)
			}
		}
	}
	status := func(want string) {
		t.Helper()
		waitFor(t, "the pantry "+want, func() bool {
			return propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "pantry-1"), "status") == want
		})
	}

	add("pantry-1", "Pantry")
	status("preparing")
	if _, ids, words := chat(""); ids != nil || words != "" {
		t.Fatalf("an environment nobody granted: %v, %s", ids, words)
	}
	allow("pantry-1")

	later, err := json.Marshal(map[string]any{
		"op": "create", "label": "pantry", "runAt": nowUTC().Add(2 * time.Second).Format(time.RFC3339Nano),
		"followup": map[string]any{"agent": leadAgent, "prompt": "Is the pantry ready?", "sameThread": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	thread, ids, words := chat("", fakeTurn{calls: []fakeCall{{"schedule", string(later)}}})
	says("while it prepares", ids, words, `"Pantry" (example/recipes) is being prepared.`, "say that you go on once it is ready", "sameThread: true")

	limitModels(t, ds, "pantry-1", "other:model")
	if _, ids, words := chat(""); ids != nil || words != "" {
		t.Fatalf("an environment for another model: %v, %s", ids, words)
	}
	limitModels(t, ds, "pantry-1")

	m.set(func() { m.state = machine.StateFailed })
	status("failed")
	_, ids, words = chat("")
	says("after a failure", ids, words, `"Pantry" (example/recipes) could not be prepared: "The setup command failed.".`)
	if strings.Contains(words, "make:") || strings.Contains(words, "sameThread") {
		t.Fatalf("a failure says %s", words)
	}

	enable := func(on bool) {
		t.Helper()
		mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "pantry-1", map[string]any{"enabled": on})
	}
	enable(false)
	_, ids, words = chat("")
	says("paused", ids, words, `"Pantry" (example/recipes) is paused.`)
	enable(true)

	m.set(func() { m.state = machine.StateReady })
	waitFor(t, "the pantry's tools", func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "pantry-1"), "status") == mcpStatusConnected
	})
	status("ready")
	before := len(fake.requestsOf("mcp"))
	fake.script("mcp", chooseTurn("pantry-1"), fakeTurn{content: "It is ready."})
	waitFor(t, "the follow-up", func() bool {
		n, err := ds.ProcessScheduledActions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return n == 1
	})
	followupsEnd(t, ds)
	waitFor(t, "the chat's sandbox", func() bool {
		return threadEnvironment(machineRow(t, ds, typeThread, thread)) == "pantry-1" && len(fake.requestsOf("mcp")) == before+2
	})
	if ids, words := sandboxesOffered(t, fake.requestsOf("mcp")[before]); !slices.Equal(ids, []string{"pantry-1"}) || strings.Contains(words, "Not open to you now") {
		t.Fatalf("once it is ready: %v, %s", ids, words)
	}

	// Its tools are known, but nothing answers there.
	m.away.Store(true)
	_ = m.last.Load().Close()
	status(environmentUnreachable)
	_, ids, words = chat("")
	says("without its machine", ids, words, `"Pantry" (example/recipes) waits: its machine is not connected.`, "sameThread: true")

	for i := 2; i <= maxWaitingSandboxes+1; i++ {
		id := fmt.Sprintf("pantry-%d", i)
		add(id, fmt.Sprintf("Shelf %d", i))
		allow(id)
	}
	_, ids, words = chat("")
	says("many", ids, words, `"Shelf 5"`, "; and others.")
	if strings.Contains(words, `"Shelf 6"`) {
		t.Fatalf("the list is not bounded: %s", words)
	}
}

// A tool loaded before the choice stays callable after it, beside the
// sandbox's own tools.
func TestSandboxChoiceKeepsLoadedTools(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	shelf := make([]mcp.Tool, vocabulary.MaxAgentMCPTools+4)
	for i := range shelf {
		shelf[i] = mcp.Tool{
			Name: fmt.Sprintf("shelf_%02d", i), Hints: mcp.Hints{ReadOnly: true}, Input: map[string]any{"type": "object"},
			Run: func(context.Context, mcp.API, json.RawMessage) (any, error) { return map[string]any{"books": i}, nil },
		}
	}
	library := mcp.NewToolServer("library", "1", shelf)
	sandboxes := ds.svc.mcpHTTPClient.Transport
	ds.svc.mcpHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.Host, "library") {
			return sandboxes.RoundTrip(r)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		status, body := library.Handle(r.Context(), nil, raw, "")
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	})}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "library", Properties: map[string]any{
		"label": "Library", "enabled": true, "transport": "streamablehttp", "url": "https://library.example.test/mcp", "toolPrefix": "library",
		"auth": map[string]any{"type": "none"}, "policy": map[string]any{"mode": "readonly", "trustReadOnlyHint": true},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, "library"); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(otherPackage, 0),
		vocabulary.BundleManifest(otherPackage, map[string]any{"description": "a bundle offering one function", "installs": []any{otherPackage + "/ping"}}),
		vocabulary.FunctionManifest(otherPackage, "ping", map[string]any{
			"description": "answers", "runtime": vocabulary.RuntimePython, "effect": vocabulary.FunctionEffectRead,
			"offer": map[string]any{"agents": true}, "source": "def main(input, host):\n    return {\"output\": {}}\n",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, kindAgent, leadAgent, map[string]any{"toolsFrom": []any{map[string]any{"functions": "*"}, map[string]any{"mcp": "*"}}})
	fake.script(leadModel,
		fakeTurn{calls: []fakeCall{{loadToolsBuiltin, `{"names":["mcp_library_shelf_07"]}`}}},
		chooseTurn("env-a"),
		fakeTurn{calls: []fakeCall{{"mcp_library_shelf_07", `{}`}, {envATool, `{}`}}},
		fakeTurn{content: "Done."})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it"}, nil); err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf(leadModel)
	if got, want := toolNamesSent(t, reqs[1]), []string{"threadtask", "child", chooseSandboxBuiltin, "other_ping", envATool, envBTool, loadToolsBuiltin, "mcp_library_shelf_07"}; !slices.Equal(got, want) {
		t.Fatalf("tools before the choice: %v, want %v", got, want)
	}
	// Tools that are sent before the choice can be called before it.
	if !strings.Contains(systemSent(reqs[1]), "<sandbox>") {
		t.Fatal("the rules for a draft wait for a choice its tools do not wait for")
	}
	if got, want := toolNamesSent(t, reqs[2]), []string{"threadtask", "child", "other_ping", envATool, loadToolsBuiltin, "mcp_library_shelf_07"}; !slices.Equal(got, want) {
		t.Fatalf("tools after the choice: %v, want %v", got, want)
	}
	books, env := toolAnswers(reqs[3], "mcp_library_shelf_07"), toolAnswers(reqs[3], envATool)
	if len(books) != 1 || !strings.Contains(books[0], `{\"books\":7}`) || len(env) != 1 || !strings.Contains(env[0], `{\"env\":\"A\"}`) {
		t.Fatalf("the tools answered %q and %q", books, env)
	}
}

// The choice is the one way to a draft's tools whose cards wait: before it a
// call is refused, a load answers with it, and nothing brings their rules.
func TestADraftsWaitingToolsComeWithTheChoice(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	for _, id := range []string{"env-a", "env-b"} {
		ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: id}
		row, err := ds.loadRowDB(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tools := mcpAnySlice(row.Props["discoveredTools"])
		tools[0].(map[string]any)["description"] = strings.Repeat("x", maxOfferBytes)
		if err := ds.patchTestMCPServer(ctx, ref, map[string]any{"discoveredTools": tools}); err != nil {
			t.Fatal(err)
		}
	}
	fake.script(leadModel,
		fakeTurn{calls: []fakeCall{{envATool, `{}`}}},
		chooseTurn("env-a"),
		fakeTurn{calls: []fakeCall{{envATool, `{}`}}},
		fakeTurn{content: "Done."})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it"}, nil); err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf(leadModel)
	if got, want := toolNamesSent(t, reqs[0]), []string{"threadtask", "child", chooseSandboxBuiltin}; !slices.Equal(got, want) || strings.Contains(systemSent(reqs[0]), "<sandbox>") {
		t.Fatalf("before the choice the run has %v and reads %s", got, systemSent(reqs[0]))
	}
	if got := toolAnswers(reqs[1], envATool); len(got) != 1 || !strings.Contains(got[0], "For "+envATool+" call choose_sandbox first.") {
		t.Fatalf("a call before the choice answers %q", got)
	}
	if got, want := toolNamesSent(t, reqs[2]), []string{"threadtask", "child", envATool}; !slices.Equal(got, want) || !strings.Contains(systemSent(reqs[2]), "<sandbox>") {
		t.Fatalf("after the choice the run has %v and reads %s", got, systemSent(reqs[2]))
	}
	if got := toolAnswers(reqs[3], envATool); len(got) != 2 || !strings.Contains(got[1], `{\"env\":\"A\"}`) {
		t.Fatalf("the sandbox answered %q", got)
	}
}

// A message sent while the turn that chose is still running is held to the
// choice.
func TestSandboxChoiceHoldsForAQueuedMessage(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	arrived, release := make(chan struct{}), make(chan struct{})
	fake.script(leadModel, chooseTurn("env-a"),
		fakeTurn{content: "Working.", arrived: arrived, release: release}, fakeTurn{content: "Read it."})
	threads := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it"}, func(ev substrate.AgentEvent) {
			if ev.Thread != "" {
				select {
				case threads <- ev.Thread:
				default:
				}
			}
		})
		done <- err
	}()
	<-arrived
	thread := <-threads
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, other := ds.ChatAgent(bounded, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: thread, Message: "Use b", MessageID: "queued-b", Environment: "env-b"}, nil)
	_, same := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Thread: thread, Message: "Also this", MessageID: "queued-a", Environment: "env-a"}, nil)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(other, substrate.ErrValidation) || same != nil {
		t.Fatalf("queued for another sandbox: %v, for the chosen one: %v", other, same)
	}
}
