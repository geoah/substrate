package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	soupReview    = "Repository example/recipes\n+Add salt.\n"
	publishTool   = "mcp_demo_workspace_publish"
	publishSoup   = `{"task":"soup","revision":1,"title":"Soup","body":"More salt"}`
	soupCommand   = `{"task":"soup","command":"make soup"}`
	noAccountText = `"Kitchen" has no GitHub account`
)

// publishingTools are a machine's tools for a draft of the soup.
func publishingTools() []mcp.Tool {
	tool := func(name string, answer any) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) { return answer, nil }}
	}
	return []mcp.Tool{
		tool("workspace_diff", map[string]any{"chunk": soupReview, "bytes": len(soupReview)}),
		tool("workspace_publish", map[string]any{"number": 1}),
	}
}

// inKitchen says something in a conversation there, a new one for thread "".
func inKitchen(t *testing.T, ds *dataset, thread string) *substrate.AgentResult {
	t.Helper()
	in := substrate.ChatInput{Message: "Soup, please", Thread: thread}
	if thread == "" {
		in.Environment = "kitchen"
	}
	res, err := ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, mcpTestPackage+"/helper", in, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func writeAsSystem(t *testing.T, ds *dataset, kind, id string, props map[string]any) {
	t.Helper()
	if _, err := ds.Patch(t.Context(), substrate.ActorSystem, kind, id, substrate.PatchInput{Properties: props}); err != nil {
		t.Fatal(err)
	}
}

// oneCard is the only approval that a conversation waits for.
func oneCard(t *testing.T, ds *dataset, thread string) string {
	t.Helper()
	cards := approvalsOf(t, ds, thread)
	if len(cards) != 1 {
		t.Fatalf("%d cards: %v", len(cards), threadMessages(t, ds, thread))
	}
	return cards[0].ID
}

// failedCard approves a card and answers why its call failed.
func failedCard(t *testing.T, ds *dataset, id string) string {
	t.Helper()
	if err := decideApproval(t, ds, substrate.ActorPerson, id, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the call to fail", func() bool { return approvalRow(t, ds, id).States[propApprovalState] == approvalFailed })
	return propString(approvalRow(t, ds, id), "error")
}

func TestNoPullRequestIsAskedForWithoutAnAccount(t *testing.T) {
	ds, fake, _ := connectedKitchen(t, nil, publishingTools()...)
	connectGitHubAccount(t, ds)
	grantKitchen(t, ds, []any{"workspace_diff", "workspace_publish"}, []any{})
	publish := fakeTurn{calls: []fakeCall{{publishTool, publishSoup}}}

	offered := func() string {
		t.Helper()
		fake.script("mcp", fakeTurn{content: "Hello."})
		if _, err := ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Hello"}, nil); err != nil {
			t.Fatal(err)
		}
		reqs := fake.requestsOf("mcp")
		_, words := sandboxesOffered(t, reqs[len(reqs)-1])
		return words
	}
	if words := offered(); !strings.Contains(words, `"pullRequests":false`) {
		t.Fatalf("offered without an account: %s", words)
	}
	fake.script("mcp", publish, fakeTurn{content: "Not possible."})
	res := inKitchen(t, ds, "")
	if cards := approvalsOf(t, ds, res.Thread); len(cards) != 0 {
		t.Fatal("a card came for a pull request that cannot be opened")
	}
	reqs := fake.requestsOf("mcp")
	last := reqs[len(reqs)-1]
	if said := strings.ReplaceAll(lastSent(last), `\`, ""); !strings.Contains(said, noAccountText) || !strings.Contains(said, "Sandboxes, Environments, Kitchen") {
		t.Fatalf("the model was told %s", said)
	}
	if system := strings.ReplaceAll(systemSent(last), `\`, ""); !strings.Contains(system, `machine="Builder"`) || !strings.Contains(system, "no GitHub account") {
		t.Fatalf("the instructions do not name the machine and the missing account: %s", system)
	}

	account := func(id string) {
		t.Helper()
		mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"githubAccount": id})
	}
	account("owner")
	if words := offered(); !strings.Contains(words, `"pullRequests":true`) {
		t.Fatalf("offered with an account: %s", words)
	}

	// A card that waits while the account goes says that. A conversation whose
	// environment lost it ends there, one with a revoked account goes on.
	waiting := func(more ...fakeTurn) string {
		t.Helper()
		account("owner")
		fake.script("mcp", append([]fakeTurn{publish, {content: "Waiting."}}, more...)...)
		return oneCard(t, ds, inKitchen(t, ds, "").Thread)
	}
	card := waiting(fakeTurn{content: "Oh."})
	writeAsSystem(t, ds, githubAccountKind, "owner", map[string]any{propTokenStatus: "revoked"})
	if got := failedCard(t, ds, card); !strings.Contains(got, `the GitHub account "owner", which is not connected`) {
		t.Errorf("with a revoked account the card says %q", got)
	}
	thread := propRefID(approvalRow(t, ds, card).Props[msgRelThread])
	waitFor(t, "the conversation to go on", func() bool {
		return strings.Contains(toolJSON(threadMessages(t, ds, thread)), "Oh.")
	})
	writeAsSystem(t, ds, githubAccountKind, "owner", map[string]any{propTokenStatus: tokenStatusConnected})
	card = waiting()
	account("")
	if got := failedCard(t, ds, card); !strings.Contains(got, noAccountText) {
		t.Errorf("without an account the card says %q", got)
	}
}

// What happened to a conversation's machine is said as it is, by a card that
// waited and to the model.
func TestACardSaysWhatBecameOfItsMachine(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*testing.T, *dataset)
		want   string
	}{
		"another host key": {func(t *testing.T, ds *dataset) { overSSH(t, ds, map[string]any{"hostKey": testHostKey("n")}) }, `"Builder" has a new install command, address, host key or user since then`},
		"another port":     {func(t *testing.T, ds *dataset) { overSSH(t, ds, map[string]any{"port": 2222, "hostKey": nil}) }, `"Builder" has another address, and the owner has to confirm its key under Sandboxes`},
		"another user":     {func(t *testing.T, ds *dataset) { overSSH(t, ds, map[string]any{"user": "cook"}) }, `"Builder" has a new install command, address, host key or user since then. Start a new conversation`},
		"another base": {func(t *testing.T, ds *dataset) {
			mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"base": "next"})
		}, `the environment "Kitchen" was changed since this conversation began`},
		"another place for commands": {func(t *testing.T, ds *dataset) {
			mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"runtime": "docker"})
		}, `where commands of the environment "Kitchen" run was changed`},
		"other variables": {func(t *testing.T, ds *dataset) {
			mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"variables": []any{kitchenMode}})
		}, `something about this environment changed since this was asked`},
		"another start command": {func(t *testing.T, ds *dataset) {
			mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"startCommand": "make oven"})
		}, `something about this environment changed since this was asked`},
		"no longer allowed": {func(t *testing.T, ds *dataset) {
			if _, err := ds.Delete(t.Context(), substrate.ActorPerson, vocabulary.KindLLMGrant, "cook", substrate.DeleteInput{}); err != nil {
				t.Fatal(err)
			}
		}, `does not let this agent use "run_script" in the environment "Kitchen"`},
		"removed": {func(t *testing.T, ds *dataset) {
			if _, err := ds.Delete(t.Context(), substrate.ActorPerson, vocabulary.KindLLMEnvironment, "kitchen", substrate.DeleteInput{}); err != nil {
				t.Fatal(err)
			}
		}, `the environment of this conversation was removed`},
		"paused": {func(t *testing.T, ds *dataset) {
			mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"enabled": false})
		}, `the environment "Kitchen" is paused`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, m := connectedKitchen(t, nil)
			grantKitchen(t, ds, []any{"run_script"}, []any{})
			fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", soupCommand}}}, fakeTurn{content: "Waiting."}, fakeTurn{content: "Oh."})
			card := oneCard(t, ds, inKitchen(t, ds, "").Thread)
			tc.change(t, ds)
			if got := failedCard(t, ds, card); !strings.Contains(got, tc.want) {
				t.Errorf("the card says %q, not %q", got, tc.want)
			}
			if m.calls.Load() != 0 {
				t.Error("the call ran")
			}
		})
	}
}

// A yes that nothing can run is not used up: the request waits, and runs once
// when its owner approves it again.
func TestAYesWaitsForTheMachine(t *testing.T) {
	ds, fake, m := connectedKitchen(t, nil)
	grantKitchen(t, ds, []any{"run_script"}, []any{})
	ask := func() string {
		t.Helper()
		fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", soupCommand}}}, fakeTurn{content: "Waiting."})
		return oneCard(t, ds, inKitchen(t, ds, "").Thread)
	}
	first, second := ask(), ask()
	fake.script("mcp", fakeTurn{content: "Denied."}, fakeTurn{content: "Done."})
	m.away.Store(true)
	_ = m.last.Load().Close()
	waitMachine(t, ds, machineError)

	refused := func(err error) {
		t.Helper()
		if !errors.Is(err, substrate.ErrUnavailable) || !strings.Contains(err.Error(), `the machine "Builder" is not connected`) || !strings.Contains(err.Error(), stillWaits) {
			t.Fatalf("a yes while the machine is away: %v", err)
		}
		if state := approvalRow(t, ds, first).States[propApprovalState]; state != approvalPending {
			t.Fatalf("the request is %s", state)
		}
	}
	refused(decideApproval(t, ds, substrate.ActorPerson, first, approvalApproved))
	if err := decideApproval(t, ds, substrate.ActorPerson, second, approvalDenied); err != nil {
		t.Fatalf("a no while the machine is away: %v", err)
	}

	m.away.Store(false)
	waitMachine(t, ds, machineConnected)
	waitFor(t, "the no to be reported", func() bool { return propString(approvalRow(t, ds, second), "reportedAt") != "" })
	if state := approvalRow(t, ds, first).States[propApprovalState]; state != approvalPending || m.calls.Load() != 0 {
		t.Fatalf("the refused yes counted later: %s, %d calls", state, m.calls.Load())
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, first, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the call", func() bool { return approvalRow(t, ds, first).States[propApprovalState] == approvalDone })
	if err := decideApproval(t, ds, substrate.ActorPerson, first, approvalApproved); err == nil {
		t.Error("a request was approved twice")
	}
	if n := m.calls.Load(); n != 1 {
		t.Errorf("the call ran %d times", n)
	}
}

// The same for a connection that did not answer the last time.
func TestAYesWaitsForAConnection(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	var ran atomic.Int32
	mountTestSandbox(t, ds, mcp.Tool{Name: "run_script", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
		ran.Add(1)
		return map[string]any{"output": "salted"}, nil
	}})
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", soupCommand}}}, fakeTurn{content: "Waiting."}, fakeTurn{content: "Done."})
	res, err := ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Soup"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	card := oneCard(t, ds, res.Thread)
	status := func(s string) {
		t.Helper()
		writeAsSystem(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{"status": s})
	}
	status(mcpStatusError)
	if err := decideApproval(t, ds, substrate.ActorPerson, card, approvalApproved); !errors.Is(err, substrate.ErrUnavailable) || !strings.Contains(err.Error(), stillWaits) {
		t.Fatalf("a yes while the connection is away: %v", err)
	}
	status(mcpStatusConnected)
	if err := decideApproval(t, ds, substrate.ActorPerson, card, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the call", func() bool { return approvalRow(t, ds, card).States[propApprovalState] == approvalDone })
	if n := ran.Load(); n != 1 {
		t.Errorf("the call ran %d times", n)
	}
}

// Two environments of one repository can have one name.
func TestAChoiceTellsEnvironmentsOfOneRepositoryApart(t *testing.T) {
	ds, fake, _ := connectedKitchen(t, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "annex", Properties: map[string]any{
		"label": "Kitchen", "enabled": true, "lifecycle": "ondemand", "runtime": string(machine.RuntimeDocker),
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
	}})
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "annex", map[string]any{"toolPrefix": "demo"})
	waitFor(t, "the second environment", func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "annex"), "status") == mcpStatusConnected &&
			propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "annex"), "status") == "ready"
	})
	grantKitchen(t, ds, []any{"run_script"}, []any{})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "annex-cook", Properties: map[string]any{
		"binding":  propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "annex"), "grantBinding"),
		"provider": "annex", "agent": mcpTestPackage + "/helper", "tools": []any{"run_script"}, "automatic": []any{},
	}})
	fake.script("mcp", fakeTurn{content: "Which one?"})
	if _, err := ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Soup"}, nil); err != nil {
		t.Fatal(err)
	}
	ids, words := sandboxesOffered(t, fake.requestsOf("mcp")[0])
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"annex", "kitchen"}) {
		t.Fatalf("offered %v", ids)
	}
	for _, want := range []string{
		`"commandsRun":"in a Docker container","machine":"Builder"`,
		`"commandsRun":"directly on the machine, without a container","machine":"Builder"`,
	} {
		if !strings.Contains(words, want) {
			t.Errorf("the choice does not say %s: %s", want, words)
		}
	}
}
