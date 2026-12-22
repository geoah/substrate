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
	// A model list keeps env-a out of every conversation not bound to it.
	limitModels(t, ds, "env-a", "alpha:model-a", "beta:model-b")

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
	if slices.Contains(toolNamesSent(t, reqs[0]), envATool) || strings.Contains(systemSent(reqs[0]), "team/repo-a") {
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
	l := &agentLoop{
		ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: res.Thread, model: leadModel,
		provider: &providerConfig{id: "alpha"}, in: agentInvocation{mode: agentModeChat},
	}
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
}

// What a search loaded before the choice stays callable after it, beside the
// sandbox's own tools.
func TestSandboxChoiceKeepsSearchedTools(t *testing.T) {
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
	fake.script(leadModel,
		fakeTurn{calls: []fakeCall{{mcpSearchBuiltin, `{"query":"shelf_07"}`}}},
		chooseTurn("env-a"),
		fakeTurn{calls: []fakeCall{{"mcp_library_shelf_07", `{}`}, {envATool, `{}`}}},
		fakeTurn{content: "Done."})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Message: "Fix it"}, nil); err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf(leadModel)
	names := toolNamesSent(t, reqs[2])
	for _, want := range []string{"mcp_library_shelf_07", envATool, mcpSearchBuiltin} {
		if !slices.Contains(names, want) {
			t.Fatalf("missing %s after the choice: %v", want, names)
		}
	}
	if slices.Contains(names, envBTool) || slices.Contains(names, chooseSandboxBuiltin) {
		t.Fatalf("tools after the choice: %v", names)
	}
	books, env := toolAnswers(reqs[3], "mcp_library_shelf_07"), toolAnswers(reqs[3], envATool)
	if len(books) != 1 || !strings.Contains(books[0], `{\"books\":7}`) || len(env) != 1 || !strings.Contains(env[0], `{\"env\":\"A\"}`) {
		t.Fatalf("the tools answered %q and %q", books, env)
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
