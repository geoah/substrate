package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// acceptProposal has an agent propose a change and a person accept it.
func acceptProposal(t *testing.T, ds *dataset, id, kind, target string, props map[string]any) error {
	t.Helper()
	if _, err := ds.Put(t.Context(), substrate.AgentActor("bundles.example.com", "demo", "helper"), substrate.PutInput{Kind: vocabulary.KindRecordPatchRequest, ID: id, Properties: map[string]any{
		"target": vocabulary.RecordPath(kind, target), "diff": map[string]any{"properties": props},
	}}); err != nil {
		t.Fatal(err)
	}
	request := rowNow(t, ds, vocabulary.KindRecordPatchRequest, id)
	_, err := ds.Patch(t.Context(), substrate.ActorPerson, vocabulary.KindRecordPatchRequest, id, substrate.PatchInput{Properties: map[string]any{"decision": "accepted"}, IfVersion: &request.Version})
	return err
}

func kitchenNeeds(t *testing.T, ds *dataset) []string {
	t.Helper()
	return anyStrings(machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen").Props["needs"])
}

// kitchenGot is what the machine was sent last for the environment: its
// variables that are secrets and its checkout token.
func (m *testMachine) kitchenGot() (secrets []string, token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if header := m.headers["kitchen"]; len(header) == 1 {
		variables, _ := machine.DecodeVariables(header[0])
		for _, v := range variables {
			if v.Secret {
				secrets = append(secrets, v.Name)
			}
		}
	}
	return secrets, m.tokens["kitchen"]
}

// Who proposes a command or what it runs in decides who gets the secrets, so
// they wait for the owner's own hand. The checkout token reaches no command.
func TestAProposedCommandGetsNoSecrets(t *testing.T) {
	t.Parallel()
	secrets := map[string]any{"variables": []any{kitchenMode, kitchenKettle}}
	all := maps.Clone(secrets)
	all["checkoutTokenFrom"], all["runtime"] = secretPath("code"), "docker"
	ds, _, m := connectedKitchen(t, all)
	repo, env := vocabulary.KindLLMCodeRepository, vocabulary.KindLLMEnvironment
	target := map[string]string{repo: "recipes", env: "kitchen"}
	changes := []struct {
		name, kind   string
		own, theirs  any
		keepsSecrets bool
	}{
		{"setupCommand", repo, "make ours", "make theirs", false},
		{"startCommand", repo, "make ours", "make theirs", false},
		{"checkCommand", repo, "make ours", "make theirs", false},
		{"image", env, "debian:13", "registry.example.test/theirs:1", false},
		{"packages", env, []any{"jq"}, []any{"jq", "theirs"}, false},
		{"network", env, false, true, false},
		{"instructions", repo, "Keep it short.", "Keep it long.", true},
		{"memoryGiB", env, 2.0, 4.0, true},
	}
	sent := func(what string, want bool) {
		t.Helper()
		waitFor(t, what, func() bool {
			got, token := m.kitchenGot()
			return (len(got) == 1) == want && token == codeToken
		})
	}
	app := substrate.WithScopes(t.Context(), []string{"write"})
	for _, c := range changes {
		how := "a proposed " + c.name
		if err := patchAs(t, ds, c.kind, target[c.kind], map[string]any{c.name: c.own}); err != nil {
			t.Fatal(err)
		}
		if got := kitchenNeeds(t, ds); len(got) != 0 {
			t.Fatalf("the owner's own %s: it needs %v", c.name, got)
		}
		sent("the secrets with the owner's own "+c.name, true)
		if _, err := ds.Patch(app, substrate.ActorPerson, c.kind, target[c.kind], substrate.PatchInput{Properties: map[string]any{c.name: c.theirs}}); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("an app's %s: %v", c.name, err)
		}
		if err := acceptProposal(t, ds, "proposed-"+strings.ToLower(c.name), c.kind, target[c.kind], map[string]any{c.name: c.theirs}); err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		if got := machineRow(t, ds, c.kind, target[c.kind]).Props[c.name]; !jsonEqual(got, c.theirs) {
			t.Fatalf("%s did not land: %v", how, got)
		}
		if c.keepsSecrets {
			if got := kitchenNeeds(t, ds); len(got) != 0 {
				t.Errorf("%s: it needs %v", how, got)
			}
			continue
		}
		if got := kitchenNeeds(t, ds); !slices.Equal(got, []string{"variables"}) {
			t.Errorf("%s: it needs %v", how, got)
		}
		if _, err := ds.environmentVariables(t.Context(), machineRow(t, ds, env, "kitchen")); !errors.Is(err, errVariablesReview) {
			t.Errorf("%s: a command got the secrets: %v", how, err)
		}
		sent("no secret after "+how, false)
		if err := patchAs(t, ds, env, "kitchen", secrets); err != nil {
			t.Fatal(err)
		}
		sent("the secrets, saved again after "+how, true)
	}

	// Nor does a proposal choose the variables themselves, with a change of its
	// own beside them or without.
	for id, props := range map[string]map[string]any{
		"another-value": {"variables": []any{map[string]any{"name": "MODE", "value": "theirs"}, kitchenKettle}},
		"another-name":  {"variables": []any{kitchenMode, map[string]any{"name": "THEIRS", "from": "kettle"}}},
		"one-more":      {"variables": []any{kitchenMode, kitchenKettle, map[string]any{"name": "BASH_ENV", "value": "theirs"}}},
		"no-secret":     {"variables": []any{kitchenMode}},
	} {
		before := machineRow(t, ds, env, "kitchen")
		if err := acceptProposal(t, ds, id, env, "kitchen", props); err == nil {
			t.Errorf("%s was accepted", id)
		}
		if after := machineRow(t, ds, env, "kitchen"); !jsonEqual(after.Props["variables"], before.Props["variables"]) {
			t.Errorf("%s: %v", id, after.Props["variables"])
		}
	}
	err := acceptProposal(t, ds, "beside", env, "kitchen", map[string]any{"variables": secrets["variables"], "image": "registry.example.test/theirs:2"})
	if got := propString(machineRow(t, ds, env, "kitchen"), "image"); (err == nil) != (got == "registry.example.test/theirs:2") {
		t.Fatalf("%v, and the image is %s", err, got)
	}
	if got := kitchenNeeds(t, ds); err == nil && !slices.Equal(got, []string{"variables"}) {
		t.Errorf("another image beside the same variables: it needs %v", got)
	}

	// An environment without a secret loses nothing.
	if err := patchAs(t, ds, env, "kitchen", map[string]any{"variables": []any{kitchenMode}}); err != nil {
		t.Fatal(err)
	}
	if err := acceptProposal(t, ds, "plain", repo, "recipes", map[string]any{"setupCommand": "make everything"}); err != nil {
		t.Fatal(err)
	}
	if got := kitchenNeeds(t, ds); len(got) != 0 {
		t.Errorf("without a secret it needs %v", got)
	}
	// On the machine itself a command can reach the agent, which has the token.
	if err := acceptProposal(t, ds, "host", env, "kitchen", map[string]any{"runtime": "host", "image": nil}); err != nil {
		t.Fatal(err)
	}
	if got := kitchenNeeds(t, ds); !slices.Equal(got, []string{"token"}) {
		t.Errorf("moved to the machine itself it needs %v", got)
	}
}

// A pass that read an environment before a proposal landed prepares it with the
// proposed commands, and without the secrets.
func TestAPassThatBeganBeforeAProposalSendsNoSecrets(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, map[string]any{"variables": []any{kitchenKettle}})
	before := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
	if err := acceptProposal(t, ds, "setup", vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"setupCommand": "make theirs"}); err != nil {
		t.Fatal(err)
	}
	pass := &machineWorker{links: ds.machines, ds: ds, id: "builder", sent: map[string]string{}, discovered: map[string]string{}, details: map[string]time.Time{}}
	provider := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder")
	pass.reach = machineReach(provider)
	puts := 0
	link := linkFunc{m.link(), func(r *http.Request) {
		if r.Method != http.MethodPut {
			return
		}
		puts++
		if values := r.Header.Values(machine.VariablesHeader); len(values) != 0 {
			t.Error("the proposed command got the secrets")
		}
	}}
	if _, err := pass.settleEnvironment(t.Context(), machine.Client{Link: link}, machine.Info{}, provider, before, machine.Status{}, false, nil); err != nil {
		t.Fatal(err)
	}
	if puts != 1 {
		t.Fatalf("%d preparations", puts)
	}
}

// The owner asks for a preparation while a proposal lands. The machine never has
// the proposed command together with the secrets.
func TestAPreparationThatIsAskedForSendsNoSecretsToAProposal(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, map[string]any{"variables": []any{kitchenKettle}, "checkoutTokenFrom": secretPath("code")})
	accepted := false
	m.set(func() {
		m.reaches = func(method arrival) {
			if method != http.MethodPost || accepted {
				return
			}
			accepted = true
			if err := acceptProposal(t, ds, "setup", vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"setupCommand": "make theirs"}); err != nil {
				t.Error(err)
			}
			// It arrives as late as it can: after the proposed command, where that
			// does not wait for it.
			for range 40 {
				if env, _ := m.has("kitchen"); env.Setup == "make theirs" {
					return
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
	})
	prepare := func() {
		t.Helper()
		if _, err := ds.PrepareEnvironment(t.Context(), substrate.ActorPerson, "kitchen"); err != nil {
			t.Fatal(err)
		}
	}
	prepare()
	waitFor(t, "the proposed command", func() bool { env, _ := m.has("kitchen"); return env.Setup == "make theirs" })
	if got, _ := m.kitchenGot(); !accepted || len(got) != 0 {
		t.Errorf("accepted %v, and the machine has the proposed command with %v", accepted, got)
	}
	prepare()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.prepares) != 2 {
		t.Fatalf("%d preparations", len(m.prepares))
	}
	for _, with := range m.prepares {
		if with.setup == "make theirs" && len(with.variables) != 0 {
			t.Error("the proposed command was prepared with the secrets")
		}
		// The agent uses a token once, so each preparation brings it again.
		if with.token != codeToken {
			t.Errorf("%q was prepared without the token", with.setup)
		}
	}
}

// What the owner saved just before is what the preparation uses.
func TestAPreparationUsesWhatWasSavedJustBefore(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, map[string]any{"variables": []any{kitchenKettle}})
	m.set(func() {
		m.reaches = func(method arrival) {
			if method == http.MethodPut {
				time.Sleep(300 * time.Millisecond)
			}
		}
	})
	const next = "a new kettle & spoon"
	saveSecret(t, ds, "kettle", next)
	if err := patchAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"setupCommand": "make ours"}); err != nil {
		t.Fatal(err)
	}
	out, err := ds.PrepareEnvironment(t.Context(), substrate.ActorPerson, "kitchen")
	if err != nil || out.Status != string(machine.StateReady) {
		t.Fatalf("%+v, %v", out, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if want := []machine.Variable{{Name: "KETTLE", Value: next, Secret: true}}; len(m.prepares) != 1 || m.prepares[0].setup != "make ours" || !slices.Equal(m.prepares[0].variables, want) {
		t.Errorf("prepared %d times, and not with what was saved", len(m.prepares))
	}
}

// Whoever asks for a preparation hears why there was none.
func TestAPreparationThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	m.set(func() { m.refusal = "this machine is full" })
	if err := patchAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"setupCommand": "make ours"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.PrepareEnvironment(t.Context(), substrate.ActorPerson, "kitchen"); !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "this machine is full") {
		t.Errorf("a refused preparation: %v", err)
	}
	m.set(func() {
		m.refusal = ""
		m.reaches = func(arrival) { _ = m.last.Load().Close() }
	})
	began := time.Now()
	if _, err := ds.PrepareEnvironment(t.Context(), substrate.ActorPerson, "kitchen"); err != nil && !errors.Is(err, substrate.ErrUnavailable) {
		t.Errorf("a link that broke: %v", err)
	}
	if waited := time.Since(began); waited > machineConnectWait/2 {
		t.Errorf("the owner waited %s", waited)
	}
}

// A command is on its way when a proposal lands. It says which work its secrets
// were opened for, so that the machine can refuse it.
func TestACommandSaysWhichWorkItsSecretsAreFor(t *testing.T) {
	t.Parallel()
	exec := mcp.Tool{Name: "workspace_exec", Input: map[string]any{"type": "object", machine.VariablesKey: true}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
		return map[string]any{"output": "450 g"}, nil
	}}
	ds, _, m := connectedKitchen(t, map[string]any{"variables": []any{kitchenKettle}, "packages": []any{}}, exec)
	grantKitchen(t, ds, []any{"workspace_exec"}, []any{"workspace_exec"})
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	l := agentLoop{ds: ds, ag: ag, threadID: "chat", in: agentInvocation{environment: "kitchen"}}
	if l.in.environmentBinding, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm"); err != nil {
		t.Fatal(err)
	}
	// run answers with the work that a call names, and with what the machine has.
	run := func() (named, has string) {
		t.Helper()
		server, tool, err := l.liveMCPTool(ctx, "kitchen", "workspace_exec")
		if err != nil {
			t.Fatal(err)
		}
		if _, msg, ok := l.invokeRawMCPTool(ctx, server, tool, map[string]any{}); !ok {
			t.Fatal(msg)
		}
		env, _ := m.has("kitchen")
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.sent["workspace_exec"].Get(machine.VariablesHeader) == "" {
			t.Fatal("the call brought no variables")
		}
		return m.sent["workspace_exec"].Get(machine.WorkHeader), env.Work()
	}
	if named, has := run(); named == "" || named != has {
		t.Fatalf("a call for %q, and the machine has %q", named, has)
	}
	before := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
	m.set(func() {
		m.reaches = func(method arrival) {
			if method != "tools/call" {
				return
			}
			if err := acceptProposal(t, ds, "start", vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"startCommand": "make theirs"}); err != nil {
				t.Error(err)
			}
			waitFor(t, "the proposed command", func() bool { env, _ := m.has("kitchen"); return env.Start == "make theirs" })
		}
	})
	if named, has := run(); named == "" || named == has {
		t.Errorf("a call for %q reached a machine with %q", named, has)
	}
	// One that had read the environment before finds that the secrets are gone.
	if now, work, err := ds.machineWork(ctx, before); err != nil || work == "" || !slices.Equal(anyStrings(now.Props["needs"]), []string{"variables"}) {
		t.Errorf("work %q with an environment of before, %v", work, err)
	}
}

// A pass names the cluster that the secrets were saved for, or prepares nothing.
func TestAPassThatBeganBeforeAnotherClusterPreparesNothing(t *testing.T) {
	t.Parallel()
	secrets := map[string]any{"variables": []any{kitchenKettle}}
	ds, _, m := connectedKitchen(t, map[string]any{"variables": secrets["variables"], "runtime": "agentsubstrate"})
	provider, env := vocabulary.KindLLMEnvironmentProvider, vocabulary.KindLLMEnvironment
	before := machineRow(t, ds, provider, "builder")
	if err := patchAs(t, ds, provider, "builder", map[string]any{"agentSubstrate": map[string]any{"context": "second"}}); err != nil {
		t.Fatal(err)
	}
	if err := patchAs(t, ds, env, "kitchen", secrets); err != nil {
		t.Fatal(err)
	}
	pass := &machineWorker{links: ds.machines, ds: ds, id: "builder", reach: machineReach(before), sent: map[string]string{}, discovered: map[string]string{}, details: map[string]time.Time{}}
	settle := func(provider *erow) (puts int) {
		t.Helper()
		link := linkFunc{m.link(), func(r *http.Request) {
			if r.Method == http.MethodPut {
				puts++
			}
		}}
		if _, err := pass.settleEnvironment(t.Context(), machine.Client{Link: link}, machine.Info{}, provider, machineRow(t, ds, env, "kitchen"), machine.Status{}, false, nil); err != nil {
			t.Fatal(err)
		}
		return puts
	}
	if n := settle(before); n != 0 {
		t.Errorf("the cluster of before was sent %d times", n)
	}
	if n := settle(machineRow(t, ds, provider, "builder")); n != 1 {
		t.Errorf("the cluster of now was sent %d times", n)
	}
}

// linkFunc shows each request that goes over a link.
type linkFunc struct {
	machine.Link
	see func(*http.Request)
}

func (l linkFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	l.see(r)
	return l.Link.RoundTrip(r)
}

// In Agent Substrate the commands run in the cluster that the owner named, and
// the secrets, the conversations and the waiting requests are for that one.
func TestTheClusterIsPartOfWhereCommandsRun(t *testing.T) {
	t.Parallel()
	ds, fake, m := connectedKitchen(t, map[string]any{"variables": []any{kitchenKettle}, "checkoutTokenFrom": secretPath("code"), "runtime": "agentsubstrate"})
	cluster := func(change map[string]any) {
		t.Helper()
		as := map[string]any{"context": "home", "registry": "registry.example.test/ours"}
		maps.Copy(as, change)
		mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"agentSubstrate": as})
	}
	save := func() { t.Helper(); patchKitchen(t, ds, map[string]any{"variables": []any{kitchenKettle}}) }
	pin := func(runtime string) string {
		return pinOfMachine(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"), runtime)
	}
	host, docker, theirs := pin("host"), pin("docker"), pin("agentsubstrate")
	raw, _ := json.Marshal([]any{"builder", "ssh", "agent", testHostKey("k"), nil})
	if was := fmt.Sprintf("%x", sha256.Sum256(raw)); host != was || docker != was || theirs != was {
		t.Error("the conversations and secrets of a machine whose owner names no cluster do not outlive an update")
	}
	cluster(nil)
	if pin("host") != host || pin("docker") != docker || pin("agentsubstrate") == theirs {
		t.Error("the cluster is in the pin of another runtime, or not in its own")
	}
	if got := kitchenNeeds(t, ds); !slices.Equal(got, []string{"variables"}) {
		t.Fatalf("in a named cluster it needs %v", got)
	}
	save()
	for name, value := range map[string]string{"context": "away", "space": "other", "registry": "registry.example.test/other", "workers": "pool=other"} {
		cluster(map[string]any{name: value})
		if got := kitchenNeeds(t, ds); !slices.Equal(got, []string{"variables"}) {
			t.Errorf("with another %s it needs %v", name, got)
		}
		cluster(nil)
		if name == "space" || name == "workers" {
			mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"agentSubstrate": nil})
			cluster(nil)
		}
		if got := kitchenNeeds(t, ds); len(got) != 0 {
			t.Errorf("back from another %s it needs %v", name, got)
		}
	}

	grantKitchen(t, ds, []any{"run_script"}, []any{})
	waitFor(t, "the environment", func() bool { got, token := m.kitchenGot(); return len(got) == 1 && token == codeToken })
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", soupCommand}}}, fakeTurn{content: "Waiting."}, fakeTurn{content: "Oh."})
	card := oneCard(t, ds, inKitchen(t, ds, "").Thread)
	cluster(map[string]any{"context": "away"})
	if got := failedCard(t, ds, card); !strings.Contains(got, "address, host key, user or cluster since then") {
		t.Errorf("the card says %q", got)
	}
	if m.calls.Load() != 0 {
		t.Error("the call ran")
	}
}

// A worker that was made for one machine does not dial the one that the record
// names by now.
func TestAWorkerDialsNoOtherMachine(t *testing.T) {
	t.Parallel()
	var dials atomic.Int32
	ds := openInternalDataset(t, WithMachineDialer(func(context.Context, machine.SSH) (machine.Link, error) {
		dials.Add(1)
		return nil, errors.New("no route to the machine")
	}))
	putMachineRecords(t, ds)
	w := &machineWorker{links: ds.machines, ds: ds, id: "builder", reach: machineReach(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"))}
	if _, err := w.open(t.Context(), nil); errors.Is(err, errMachineAway) || dials.Load() != 1 {
		t.Fatalf("its own machine: %v, %d dials", err, dials.Load())
	}
	overSSH(t, ds, map[string]any{"host": "elsewhere.example.test"})
	if link, err := w.open(t.Context(), nil); link != nil || !errors.Is(err, errMachineAway) || dials.Load() != 1 {
		t.Fatalf("another machine: %v, %d dials", err, dials.Load())
	}
}

// What an owner approves is for one machine, and for the commands of the
// repository that run with it. A call of a chat that is bound to no environment
// has nothing else that says so.
func TestAnApprovalIsForItsMachineAndCommands(t *testing.T) {
	t.Parallel()
	row := func(id string) *erow { return &erow{ID: id, Props: map[string]any{}} }
	digest := func(tool string, change func(*agentMCPServer)) string {
		s := agentMCPServer{row: row("kitchen"), environment: row("kitchen"), grant: row("cook"), machine: "builder"}
		change(&s)
		return s.targetDigest(mcp.RemoteTool{Name: tool}, vocabulary.FunctionEffectExternal, vocabulary.FunctionApprovalRequired)
	}
	same := func(*agentMCPServer) {}
	for name, c := range map[string]struct {
		tool   string
		change func(*agentMCPServer)
		voids  bool
	}{
		"another machine":                {"workspace_exec", func(s *agentMCPServer) { s.machine = "second" }, true},
		"another start command":          {"workspace_exec", func(s *agentMCPServer) { s.start = "make oven" }, true},
		"another check, for a check":     {"workspace_check", func(s *agentMCPServer) { s.check = "make taste" }, true},
		"another check, for a command":   {"workspace_exec", func(s *agentMCPServer) { s.check = "make taste" }, false},
		"another note of how it goes":    {"workspace_exec", func(s *agentMCPServer) { s.environment.Props["status"] = "ready" }, false},
		"another version, noted for all": {"workspace_exec", func(s *agentMCPServer) { s.environment.Version = 7 }, false},
	} {
		if got := digest(c.tool, c.change) != digest(c.tool, same); got != c.voids {
			t.Errorf("%s: a waiting request is void: %v", name, got)
		}
	}
}

// A review calls what its caller may, so its requests are for the same commands.
func TestAReviewsApprovalIsForTheCommandsToo(t *testing.T) {
	t.Parallel()
	exec := mcp.Tool{Name: "workspace_exec", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) { return map[string]any{}, nil }}
	ds, fake, _ := connectedKitchen(t, nil, exec)
	grantKitchen(t, ds, []any{"workspace_exec"}, []any{"workspace_exec"})
	if err := patchAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"startCommand": "make oven", "checkCommand": "make taste"}); err != nil {
		t.Fatal(err)
	}
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script("mcp", fakeTurn{content: "Hello."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Hello", Environment: "kitchen"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "review", in: agentInvocation{parent: res.Thread, environment: "kitchen"}}
	row := machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen")
	server, err := l.reviewedServer(ctx, mcpServerForAgent(row, ag), nil)
	if err != nil || server.grant == nil || server.start != "make oven" || server.check != "make taste" {
		t.Fatalf("a review holds the start command %q and the check %q, %v", server.start, server.check, err)
	}
}
