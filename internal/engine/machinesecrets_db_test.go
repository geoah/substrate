package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	kettleSecret = "kettle \"9\" & a spoon"
	codeToken    = "example-read-only-checkout-token"
)

// connectedKitchen is a repository with an agent, a machine that answers under
// any host key and the environment kitchen on it, with props.
func connectedKitchen(t *testing.T, props map[string]any, tools ...mcp.Tool) (*dataset, *fakeLLM, *testMachine) {
	t.Helper()
	m := startTestMachine(t)
	m.tools = append(m.tools, tools...)
	ds, fake, _ := provisionMCPAgent(t, WithMachineDialer(func(context.Context, machine.SSH) (machine.Link, error) { return m.link(), nil }))
	quickMachines(ds)
	if _, err := ds.Delete(t.Context(), substrate.ActorPerson, vocabulary.KindLLMMCPServer, "demo", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	saveSecret(t, ds, "kettle", kettleSecret)
	saveSecret(t, ds, "code", codeToken)
	putMachineRecords(t, ds)
	overSSH(t, ds, nil)
	all := map[string]any{
		"label": "Kitchen", "enabled": true, "lifecycle": "ondemand",
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
	}
	maps.Copy(all, props)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: all})
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "kitchen", map[string]any{"toolPrefix": "demo"})
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitMachine(t, ds, machineConnected)
	waitEnvironment(t, ds, "ready")
	waitFor(t, "its tools", func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"), "status") == mcpStatusConnected
	})
	return ds, fake, m
}

// overSSH writes how the builder is reached, with a confirmed host key.
func overSSH(t *testing.T, ds *dataset, change map[string]any) {
	t.Helper()
	ssh := map[string]any{"host": "builder.example.test", "user": "agent", "key": secretPath("builder-key"), "hostKey": testHostKey("k")}
	maps.Copy(ssh, change)
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"ssh": ssh})
}

// grantKitchen lets the agent use tools there, those in automatic without a
// card.
func grantKitchen(t *testing.T, ds *dataset, tools, automatic []any) {
	t.Helper()
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "cook", Properties: map[string]any{
		"binding":  propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"), "grantBinding"),
		"provider": "kitchen", "agent": mcpTestPackage + "/helper", "tools": tools, "automatic": automatic,
	}})
}

var (
	kitchenMode   = map[string]any{"name": "MODE", "value": "test"}
	kitchenKettle = map[string]any{"name": "KETTLE", "from": "kettle"}
)

// The secrets of an environment go to the machine that was there when a person
// saved them, and wait for that person when it is another one.
func TestAMachinesSecretsStayWithIt(t *testing.T) {
	t.Parallel()
	secrets := func() map[string]any {
		return map[string]any{"variables": []any{kitchenMode, kitchenKettle}, "checkoutTokenFrom": secretPath("code")}
	}
	ds, _, m := connectedKitchen(t, secrets())
	plain := machine.Variable{Name: "MODE", Value: "test"}
	all := func(value string) []machine.Variable {
		return []machine.Variable{plain, {Name: "KETTLE", Value: value, Secret: true}}
	}
	holds := func(what, token string, want []machine.Variable, says ...string) {
		t.Helper()
		waitFor(t, what, func() bool {
			m.mu.Lock()
			header, has := m.headers["kitchen"], m.tokens["kitchen"]
			m.mu.Unlock()
			var got []machine.Variable
			if len(header) == 1 {
				got, _ = machine.DecodeVariables(header[0])
			}
			return has == token && reflect.DeepEqual(got, want)
		})
		waitFor(t, what+" to show", func() bool {
			env := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
			detail := propString(env, "statusDetail")
			if propString(env, "status") != "ready" || len(says) == 0 && detail != "" {
				return false
			}
			for _, text := range says {
				if !strings.Contains(detail, text) {
					return false
				}
			}
			return true
		})
	}
	save := func() {
		t.Helper()
		mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", secrets())
	}
	const again, tokenAgain = "Save its variables again", "Save the token again"
	holds("the secrets", codeToken, all(kettleSecret))

	// Another key to sign in with is no other machine.
	saveSecret(t, ds, "next-key", testMachineKey)
	overSSH(t, ds, map[string]any{"key": secretPath("next-key")})
	waitMachine(t, ds, machineConnected)
	holds("the secrets after another SSH key", codeToken, all(kettleSecret))

	for name, change := range map[string]map[string]any{
		"another host key": {"hostKey": testHostKey("n")},
		"another user":     {"user": "other"},
	} {
		overSSH(t, ds, change)
		holds(name, "", []machine.Variable{plain}, again, tokenAgain)
		if _, err := ds.environmentVariables(t.Context(), machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")); !errors.Is(err, errVariablesReview) {
			t.Errorf("%s: a command was given the secrets: %v", name, err)
		}
		save()
		holds("the secrets, saved again after "+name, codeToken, all(kettleSecret))
		overSSH(t, ds, nil)
		save()
		holds("the secrets on the first machine", codeToken, all(kettleSecret))
	}

	// The repository's own record can always change, and the secrets wait.
	mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"checkCommand": "make all"})
	holds("the secrets with another check", codeToken, all(kettleSecret))
	mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"base": "next"})
	holds("another base", "", []machine.Variable{plain}, again, tokenAgain)
	save()
	holds("the secrets for the new base", codeToken, all(kettleSecret))

	// A secret's new value goes there, and so does the end of the variables.
	const next = "a new kettle & spoon"
	saveSecret(t, ds, "kettle", next)
	holds("the new value", codeToken, all(next))
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"variables": nil})
	holds("no variables", codeToken, nil)
	save()
	holds("the variables", codeToken, all(next))

	// Another provider takes neither along.
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "second", Properties: map[string]any{
		"label": "Second", "runtime": "host", "connect": "agent", "enabled": true,
	}})
	move := map[string]any{"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "second")}
	for _, change := range []map[string]any{move, {"environmentProvider": move["environmentProvider"], "checkoutTokenFrom": secretPath("code")}} {
		if _, err := ds.Patch(t.Context(), substrate.ActorPerson, vocabulary.KindLLMEnvironment, "kitchen", substrate.PatchInput{Properties: change}); !errors.Is(err, substrate.ErrForbidden) {
			t.Fatalf("moved with %v: %v", change, err)
		}
	}
	maps.Copy(move, secrets())
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", move)

	// Nor does another token of that machine's agent.
	missing := func() (string, int) {
		t.Helper()
		headers, _, missing, err := ds.machineHeaders(t.Context(), machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"))
		if err != nil {
			t.Fatal(err)
		}
		return missing, len(headers)
	}
	if text, n := missing(); text != "" || n != 3 {
		t.Fatalf("%d headers and %q", n, text)
	}
	if _, err := ds.NewMachineToken(t.Context(), substrate.ActorPerson, "second"); err != nil {
		t.Fatal(err)
	}
	if text, n := missing(); !strings.Contains(text, again) || !strings.Contains(text, tokenAgain) || n != 1 {
		t.Fatalf("a new agent token leaves %d headers and %q", n, text)
	}
	noPlaintext(t, ds, kettleSecret, next, codeToken)
}

// Only a person's own hand says which machine a provider is.
func TestOnlyAPersonSaysWhichMachineItIs(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	putMachineRecords(t, ds)
	key := testHostKey("k")
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "second", Properties: map[string]any{
		"label": "Second", "runtime": "host", "connect": "agent", "enabled": false,
	}})
	ssh := func(change map[string]any) map[string]any {
		out := map[string]any{"host": "builder.example.test", "user": "agent", "key": secretPath("builder-key")}
		maps.Copy(out, change)
		return map[string]any{"ssh": out}
	}
	saveSecret(t, ds, "other-key", "another-private-key-of-the-builder")
	writes := map[string]struct {
		id    string
		props map[string]any
	}{
		"confirms the host key": {"builder", ssh(map[string]any{"hostKey": key})},
		"changes the user":      {"builder", ssh(map[string]any{"user": "other"})},
		"changes the address":   {"builder", ssh(map[string]any{"host": "elsewhere.example.test"})},
		"changes the port":      {"builder", ssh(map[string]any{"port": 2222.0})},
		"changes the SSH key":   {"builder", ssh(map[string]any{"key": secretPath("other-key")})},
		"enables a machine":     {"second", map[string]any{"enabled": true}},
	}
	for name, h := range map[string]struct {
		ctx   context.Context
		actor substrate.Actor
	}{
		"an app that may write": {substrate.WithScopes(ctx, []string{"write"}), substrate.ActorPerson},
		"an app":                {substrate.WithScopes(ctx, []string{"write"}), substrate.AppActor("recipe.example.test")},
		"an agent":              {ctx, substrate.AgentActor("bundles.example.com", "demo", "helper")},
		"a package's function":  {ctx, substrate.FunctionActor("bundles.example.com", "demo", "run")},
		"a package":             {ctx, substrate.Actor("bundles.example.com/demo")},
	} {
		for what, w := range writes {
			if _, err := ds.Patch(h.ctx, h.actor, vocabulary.KindLLMEnvironmentProvider, w.id, substrate.PatchInput{Properties: w.props}); !errors.Is(err, substrate.ErrForbidden) {
				t.Errorf("%s %s: %v", name, what, err)
			}
		}
		if _, err := ds.NewMachineToken(h.ctx, h.actor, "second"); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s makes an agent token: %v", name, err)
		}
		if _, err := ds.ConnectMachine(h.ctx, h.actor, "builder"); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s connects the machine: %v", name, err)
		}
	}

	// A request is chosen by whoever proposed it, also when a person accepts it.
	for what, w := range writes {
		id := strings.ReplaceAll(what, " ", "-")
		before := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, w.id)
		if _, err := ds.Put(ctx, substrate.AgentActor("bundles.example.com", "demo", "helper"), substrate.PutInput{Kind: vocabulary.KindRecordPatchRequest, ID: id, Properties: map[string]any{
			"target": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, w.id), "diff": map[string]any{"properties": w.props},
		}}); err != nil {
			if errors.Is(err, substrate.ErrForbidden) {
				continue
			}
			t.Fatalf("propose %s: %v", what, err)
		}
		row := rowNow(t, ds, vocabulary.KindRecordPatchRequest, id)
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, id, substrate.PatchInput{Properties: map[string]any{"decision": "accepted"}, IfVersion: &row.Version})
		t.Logf("a request that %s: %v", what, err)
		if after := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, w.id); !jsonEqual(after.Props, before.Props) {
			t.Errorf("an accepted request %s", what)
		}
	}

	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", ssh(map[string]any{"hostKey": key}))
	if got := sshText(machineSSH(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder").Props["ssh"]), "hostKey"); got != key {
		t.Fatalf("a person confirmed %q", got)
	}
}

// A machine's connection has no bearer, and its environment's token goes over
// its link. The same environment at any other address needs one.
func TestAMachinesDraftOpensWithASavedToken(t *testing.T) {
	t.Parallel()
	open := mcp.Tool{Name: "workspace_open", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
		return map[string]any{"task": "soup", "revision": 1}, nil
	}}
	ds, fake, m := connectedKitchen(t, map[string]any{"checkoutTokenFrom": secretPath("code")}, open)
	grantKitchen(t, ds, []any{"workspace_open"}, []any{})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_open", `{"repository":"example/recipes","base":"main","sourceDirectory":"."}`}}},
		fakeTurn{content: "Waiting."}, fakeTurn{content: "Opened."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Change the soup", Autonomy: "auto", Environment: "kitchen"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range approvalsOf(t, ds, res.Thread) {
		if err := decideApproval(t, ds, substrate.ActorPerson, card.ID, approvalApproved); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "the draft", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.sent["workspace_open"].Get("X-Substrate-Checkout-Token") == codeToken
	})

	env, server := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"), machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen")
	for name, c := range map[string]struct {
		server map[string]any
		env    map[string]any
		want   bool
	}{
		"the machine":                {want: true},
		"another machine's address":  {server: map[string]any{"url": machine.URL("pantry")}},
		"without a binding":          {env: map[string]any{"checkoutBinding": nil}},
		"a worker without a bearer":  {server: map[string]any{"url": "https://worker.example.test/mcp"}},
		"a worker with one":          {server: map[string]any{"url": "https://worker.example.test/mcp", "auth": map[string]any{"type": "bearer"}}, want: true},
		"a worker, but not bound":    {server: map[string]any{"url": "https://worker.example.test/mcp", "auth": map[string]any{"type": "bearer"}}, env: map[string]any{"checkoutBinding": "other"}},
		"a worker with one in clear": {server: map[string]any{"url": "http://worker.example.test/mcp", "auth": map[string]any{"type": "bearer"}}},
	} {
		e, s := *env, *server
		e.Props, s.Props = maps.Clone(env.Props), maps.Clone(server.Props)
		maps.Copy(e.Props, c.env)
		maps.Copy(s.Props, c.server)
		if got := matchesWorker(&e, &s); got != c.want {
			t.Errorf("%s: matches %v", name, got)
		}
	}
}

// What the engine notes of a machine voids no card that waits for a person.
func TestACardOutlivesTheMachinesAbsence(t *testing.T) {
	t.Parallel()
	ds, fake, m := connectedKitchen(t, nil)
	grantKitchen(t, ds, []any{"run_script"}, []any{})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", `{"script":"echo 450 g"}`}}}, fakeTurn{content: "Waiting."}, fakeTurn{content: "450 g"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Triple my recipe", Environment: "kitchen"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 || m.calls.Load() != 0 {
		t.Fatalf("%d cards and %d calls", len(cards), m.calls.Load())
	}

	// A pause is the longest absence: every record of it is written.
	before := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen").Version
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"enabled": false})
	if row := waitEnvironment(t, ds, environmentUnreachable); row.Version == before {
		t.Fatal("the environment was not written")
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"enabled": true})
	waitMachine(t, ds, machineConnected)
	waitEnvironment(t, ds, "ready")
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approved call", func() bool { return m.calls.Load() == 1 })
}
