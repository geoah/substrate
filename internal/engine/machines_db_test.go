package engine

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/machinelink"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// testMachine is a machine with an agent that prepares an environment as soon
// as it is told to.
type testMachine struct {
	*httptest.Server
	t     *testing.T
	calls atomic.Int32
	away  atomic.Bool // connectedKitchen's dialer does not reach it
	last  atomic.Pointer[testLink]

	mu       sync.Mutex
	protocol int
	state    machine.State
	envs     map[string]machine.Environment
	tokens   map[string]string
	headers  map[string][]string // the variables of each environment's last preparation
	sent     map[string]http.Header
	puts     int
	prepared int
	tools    []mcp.Tool
	states   map[string]machine.State // of single environments, in place of state
	refusal  string                   // of every PUT
	old      bool                     // its program knows no SSH keys for repositories
	says     string                   // why it failed
	reaches  func(arrival)            // when a PUT, a preparation or a tools/call has arrived, and is not taken up yet
	prepares []preparedWith
}

// preparedWith is what the machine had when it was asked to prepare anew, and
// the checkout token that came with that.
type preparedWith struct {
	setup, token string
	variables    []machine.Variable
}

// arrival is the method of a request. It is no string, as the linter takes a
// call of any func(string) for a call of all of them.
type arrival string

// arrives tells the test that a request is there.
func (m *testMachine) arrives(method string) {
	m.mu.Lock()
	reaches := m.reaches
	m.mu.Unlock()
	if reaches != nil {
		reaches(arrival(method))
	}
}

func startTestMachine(t *testing.T) *testMachine {
	t.Helper()
	m := &testMachine{t: t, protocol: machine.Protocol, state: machine.StateReady, envs: map[string]machine.Environment{}, tokens: map[string]string{}, headers: map[string][]string{}, sent: map[string]http.Header{}}
	m.tools = []mcp.Tool{{Name: "run_script", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
		m.calls.Add(1)
		return map[string]any{"output": "450 g", "exitCode": 0, "truncated": false}, nil
	}}}
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		answer(w, machine.Info{Protocol: m.protocol, Version: "1.2.3", CheckoutKey: !m.old, Hostname: "builder", OS: "linux", Arch: "arm64", CPUs: 8, MemoryBytes: 1 << 34, DiskFreeBytes: 1 << 38, Runtimes: map[machine.Runtime]machine.RuntimeState{
			machine.RuntimeHost: {Available: true}, machine.RuntimeDocker: {Detail: "Docker is not installed."},
		}})
	})
	mux.HandleFunc("GET /v1/environments", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		out := []machine.Status{}
		for id := range m.envs {
			out = append(out, m.status(id))
		}
		answer(w, out)
	})
	mux.HandleFunc("PUT /v1/environments/{id}", func(w http.ResponseWriter, r *http.Request) {
		var env machine.Environment
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			t.Error(err)
		}
		m.arrives(r.Method)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.refusal != "" {
			http.Error(w, m.refusal, http.StatusConflict)
			return
		}
		m.envs[r.PathValue("id")] = env
		m.tokens[r.PathValue("id")] = r.Header.Get("X-Substrate-Checkout-Token")
		m.headers[r.PathValue("id")] = r.Header.Values(machine.VariablesHeader)
		m.puts++
		answer(w, m.status(r.PathValue("id")))
	})
	mux.HandleFunc("DELETE /v1/environments/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.envs, r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/environments/{id}/prepare", func(w http.ResponseWriter, r *http.Request) {
		m.arrives(r.Method)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.prepared++
		id := r.PathValue("id")
		if values := r.Header.Values(machine.VariablesHeader); len(values) > 0 {
			m.headers[id] = values
		}
		with := preparedWith{setup: m.envs[id].Setup, token: r.Header.Get("X-Substrate-Checkout-Token")}
		if values := m.headers[id]; len(values) == 1 {
			with.variables, _ = machine.DecodeVariables(values[0])
		}
		m.prepares = append(m.prepares, with)
		answer(w, m.status(r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/environments/{id}/mcp", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		env, known := m.envs[r.PathValue("id")]
		checkout := map[string]any{"repository": env.Repository, "base": env.Base, "directory": env.Directory, "runtime": string(env.Runtime), "token": true}
		if !m.old {
			checkout[machine.CheckoutKeyMark] = true
		}
		tools := append(slices.Clone(m.tools), mcp.Tool{Name: "workspace_preflight", Input: map[string]any{"type": "object", "x-substrate-checkout": checkout}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) { return map[string]any{}, nil }})
		m.mu.Unlock()
		if !known {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("a call over a link named a credential")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		var rpc struct {
			Method string
			Params struct{ Name string }
		}
		_ = json.Unmarshal(body, &rpc)
		if rpc.Method == "tools/call" {
			m.arrives(rpc.Method)
		}
		m.set(func() { m.sent[rpc.Params.Name] = r.Header.Clone() })
		status, out := mcp.NewToolServer("sandbox", "1", tools).Handle(r.Context(), nil, body, r.Header.Get("MCP-Protocol-Version"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(out)
	})
	m.Server = httptest.NewServer(mux)
	t.Cleanup(m.Close)
	return m
}

func (m *testMachine) status(id string) machine.Status {
	out := machine.Status{ID: id, Revision: m.envs[id].Revision(), State: m.state, Commit: "0123456789abcdef0123456789abcdef01234567"}
	if state, own := m.states[id]; own {
		out.State = state
	}
	switch out.State {
	case machine.StatePreparing:
		out.Detail = "Installing tools."
	case machine.StateFailed:
		out.Detail, out.Log = "The setup command failed.", "make: no rule for "+m.tokens[id]
		if m.says != "" {
			out.Detail, out.Log = m.says, ""
		}
	}
	return out
}

func (m *testMachine) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

func (m *testMachine) has(id string) (machine.Environment, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.envs[id]
	return env, ok
}

// link is one channel to the machine.
func (m *testMachine) link() *testLink {
	return &testLink{to: strings.TrimPrefix(m.URL, "http://"), done: make(chan struct{})}
}

type testLink struct {
	to   string
	once sync.Once
	done chan struct{}
}

func (l *testLink) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-l.done:
		return nil, errors.New("closed")
	default:
	}
	r = r.Clone(r.Context())
	r.URL.Host = l.to
	return http.DefaultTransport.RoundTrip(r)
}
func (l *testLink) Done() <-chan struct{} { return l.done }
func (l *testLink) Close() error          { l.once.Do(func() { close(l.done) }); return nil }

const testMachineKey = "test-private-key-of-the-builder"

// testHostKey is a host key with n in it.
func testHostKey(n string) string {
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString([]byte(strings.Repeat(n, 51)))
}

func quickMachines(ds *dataset) {
	ds.machines.times = machineTimes{
		watch: 30 * time.Millisecond, idle: 100 * time.Millisecond, detail: time.Millisecond,
		retryMin: 30 * time.Millisecond, retrySoon: 60 * time.Millisecond, retryMax: 60 * time.Millisecond,
		grace: 50 * time.Millisecond, alert: 300 * time.Millisecond, seen: time.Hour,
		ask: 10 * time.Second, dial: 10 * time.Second, ping: 10 * time.Second,
	}
}

func putMachineRecords(t *testing.T, ds *dataset) {
	t.Helper()
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: "builder-key", Properties: map[string]any{"value": testMachineKey}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "builder", Properties: map[string]any{
		"label": "Builder", "runtime": "host", "connect": "ssh", "enabled": true,
		"ssh": map[string]any{"host": "builder.example.test", "user": "agent", "key": vocabulary.RecordPath(kindSecret, "builder-key")},
	}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMCodeRepository, ID: "recipes", Properties: map[string]any{
		"label": "Recipes", "repository": "example/recipes", "base": "main", "directory": ".", "setupCommand": "make deps", "checkCommand": "make test", "instructions": "Keep it short.",
	}})
}

func machineRow(t *testing.T, ds *dataset, kind, id string) *erow {
	t.Helper()
	row, err := ds.loadRowDB(t.Context(), eref{Kind: kind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	if row == nil {
		return &erow{}
	}
	return row
}

func waitMachine(t *testing.T, ds *dataset, status string) *erow {
	t.Helper()
	waitFor(t, "machine "+status, func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"), "status") == status
	})
	return machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder")
}

func waitEnvironment(t *testing.T, ds *dataset, status string) *erow {
	t.Helper()
	waitFor(t, "environment "+status, func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"), "status") == status
	})
	return machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
}

func TestMachineFromProviderToRemoval(t *testing.T) {
	m := startTestMachine(t)
	var up atomic.Bool
	var current atomic.Pointer[testLink]
	var folders sync.Map
	up.Store(true)
	key := testHostKey("k")
	ds, fake, _ := provisionMCPAgent(t, WithMachineDialer(func(_ context.Context, to machine.SSH) (machine.Link, error) {
		folders.Store(to.Agent, true)
		if to.Host != "builder.example.test" || to.Port != 22 || to.User != "agent" || to.Key != testMachineKey {
			t.Errorf("dialed %s:%d as %s", to.Host, to.Port, to.User)
		}
		if to.HostKey != key {
			return nil, &machine.HostKeyError{Offered: key}
		}
		if !up.Load() {
			return nil, errors.New("no route to the machine, tried with " + to.Key)
		}
		link := m.link()
		current.Store(link)
		return link, nil
	}))
	quickMachines(ds)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMMCPServer, "demo", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if err := ds.KeepMachines(ctx); err != nil {
		t.Fatal(err)
	}
	putMachineRecords(t, ds)

	// The first contact shows the key and stops.
	if row := waitMachine(t, ds, machineConfirm); propString(row, "offeredHostKey") != key || propString(row, "lastSeen") != "" {
		t.Fatalf("offered: %v", row.Props)
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: map[string]any{
		"label": "Kitchen", "enabled": true, "lifecycle": "ondemand", "checkoutToken": "github_pat_0123456789",
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
	}})
	env := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
	if propRefID(env.Props["provider"]) != "kitchen" || propString(env, "runtime") != "host" || propString(env, "repository") != "example/recipes" || propString(env, "base") != "main" || propString(env, "directory") != "." {
		t.Fatalf("the environment was not completed: %v", env.Props)
	}
	server := machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen")
	if propString(server, "url") != machine.URL("kitchen") || propString(server, "preset") != "sandbox" || server.Props["requireGrant"] != true || mcpAuthType(server) != "none" {
		t.Fatalf("the connection: %v", server.Props)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "kitchen", map[string]any{"toolPrefix": "demo"})

	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"ssh": map[string]any{
		"host": "builder.example.test", "user": "agent", "key": vocabulary.RecordPath(kindSecret, "builder-key"), "hostKey": key,
	}})
	row := waitMachine(t, ds, machineConnected)
	report, _ := row.Props["machine"].(map[string]any)
	if report["hostname"] != "builder" || report["agentVersion"] != "1.2.3" || propString(row, "offeredHostKey") != "" || propString(row, "lastSeen") == "" {
		t.Fatalf("connected: %v", row.Props)
	}
	// Nobody knew the machine when the token was saved.
	if row := waitEnvironment(t, ds, "ready"); !strings.Contains(propString(row, "statusDetail"), "The SSH key or token for its repository was not sent.") {
		t.Fatalf("the environment says %q", propString(row, "statusDetail"))
	}
	m.set(func() {
		if m.tokens["kitchen"] != "" {
			t.Error("the token went to a machine that nobody had confirmed when it was saved")
		}
	})
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"checkoutToken": "github_pat_0123456789"})
	waitFor(t, "the token", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.tokens["kitchen"] == "github_pat_0123456789"
	})
	waitFor(t, "its tools", func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"), "status") == mcpStatusConnected
	})
	if put, _ := m.has("kitchen"); put.Setup != "make deps" || put.Check != "make test" || put.Runtime != machine.RuntimeHost || put.Instructions != "Keep it short." {
		t.Fatalf("the machine was asked for %+v", put)
	}
	server = machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen")
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "cook", Properties: map[string]any{
		"binding": propString(server, "grantBinding"), "provider": "kitchen", "agent": mcpTestPackage + "/helper", "tools": []any{"run_script"}, "automatic": []any{"run_script"},
	}})
	script := fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", `{"script":"echo 450 g"}`}}}
	fake.script("mcp", script, fakeTurn{content: "450 g"}, script, fakeTurn{content: "Away"}, script, fakeTurn{content: "Back"})
	chat := func(thread string) *substrate.AgentResult {
		t.Helper()
		environment := ""
		if thread == "" {
			environment = "kitchen"
		}
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Triple my recipe", Thread: thread, Autonomy: "auto", Environment: environment}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := chat("")
	if m.calls.Load() != 1 {
		t.Fatalf("the script did not run on the machine: %+v", threadMessages(t, ds, first.Thread))
	}
	pin, err := ds.machinePin(ctx, env)
	if err != nil || pin == "" {
		t.Fatal(pin, err)
	}

	// Away: the records say so, a call names the machine, and after a while it
	// is a problem.
	up.Store(false)
	_ = current.Load().Close()
	row = waitMachine(t, ds, machineError)
	if detail := propString(row, "statusDetail"); !strings.Contains(detail, "no route") || strings.Contains(detail, testMachineKey) {
		t.Fatalf("why it is away: %q", detail)
	}
	waitEnvironment(t, ds, environmentUnreachable)
	chat(first.Thread)
	if raw, _ := json.Marshal(threadMessages(t, ds, first.Thread)); m.calls.Load() != 1 || !strings.Contains(string(raw), "is not connected since") {
		t.Fatalf("a call without a link: %s", raw)
	}
	if server = machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"); propString(server, "failingSince") != "" || propString(server, "status") != mcpStatusConnected {
		t.Fatalf("the connection was blamed: %v", server.Props)
	}
	alert := func() *erow { return machineRow(t, ds, kindAlert, alertID(alertKeyMachine+"builder")) }
	waitFor(t, "alert", func() bool { _ = ds.KeepMachines(ctx); return propString(alert(), "state") == alertStateOpen })

	// The drafts stay on the machine when the server moves to another address.
	ds.svc.publicURL = "https://moved.example.test"
	up.Store(true)
	waitMachine(t, ds, machineConnected)
	waitEnvironment(t, ds, "ready")
	names := 0
	folders.Range(func(any, any) bool { names++; return true })
	if names != 1 {
		t.Fatalf("the agent has %d folders on one machine", names)
	}
	waitFor(t, "alert to go", func() bool { _ = ds.KeepMachines(ctx); return propString(alert(), "state") == alertStateResolved })
	if again, err := ds.machinePin(ctx, env); err != nil || again != pin {
		t.Fatal("a machine that connected again became another one")
	}
	chat(first.Thread)
	if m.calls.Load() != 2 {
		t.Fatalf("the script did not run again: %+v", threadMessages(t, ds, first.Thread))
	}

	// A changed repository reaches the machine, and so does the end.
	mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"base": "next", "setupCommand": "make tools"})
	waitFor(t, "the change", func() bool { put, _ := m.has("kitchen"); return put.Base == "next" && put.Setup == "make tools" })
	if env = machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); propString(env, "base") != "next" {
		t.Fatal(env.Props)
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironmentProvider, "builder", substrate.DeleteInput{}); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("removed a machine in use: %v", err)
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "kitchen", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if server = machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"); server.ID != "" && server.DeletedAt == nil {
		t.Fatal("the connection outlived its environment")
	}
	waitFor(t, "the folder to go", func() bool { _, ok := m.has("kitchen"); return !ok })
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironmentProvider, "builder", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the link to close", func() bool {
		select {
		case <-current.Load().Done():
			return true
		default:
			return false
		}
	})
}

func TestMachineRecordsAreTheOwnersToWrite(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	putMachineRecords(t, ds)
	provider := func(id string, props map[string]any) error {
		all := map[string]any{"label": "Other", "runtime": "docker", "enabled": true}
		for name, value := range props {
			all[name] = value
		}
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: id, Properties: all})
		return err
	}
	key := vocabulary.RecordPath(kindSecret, "builder-key")
	over := func(change map[string]any) map[string]any {
		out := map[string]any{"host": "builder.example.test", "user": "agent", "key": key}
		for name, value := range change {
			out[name] = value
		}
		return map[string]any{"connect": "ssh", "ssh": out}
	}
	for name, props := range map[string]map[string]any{
		"a worker without connections": {"connect": "worker"},
		"a worker on the machine":      {"connect": "worker", "runtime": "host"},
		"a worker with ssh":            {"connect": "worker", "ssh": over(nil)["ssh"]},
		"an agent with ssh":            {"connect": "agent", "ssh": over(nil)["ssh"]},
		"ssh without settings":         {"connect": "ssh"},
		"an option for a host":         over(map[string]any{"host": "-oProxyCommand=x"}),
		"a user in the host":           over(map[string]any{"host": "agent@builder.example.test"}),
		"root":                         over(map[string]any{"user": "root"}),
		"an option for a user":         over(map[string]any{"user": "-l"}),
		"a bad host key":               over(map[string]any{"hostKey": "anything"}),
	} {
		if err := provider("bad", props); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ds.Patch(ctx, substrate.Actor("agent:~:test:helper"), vocabulary.KindLLMEnvironmentProvider, "builder", substrate.PatchInput{Properties: over(map[string]any{"host": "elsewhere.example.test"})}); err == nil {
		t.Error("an agent moved the machine")
	}

	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindSecret, "builder-key", substrate.DeleteInput{}); !errors.Is(err, substrate.ErrConflict) {
		t.Errorf("the SSH key of a machine was deleted: %v", err)
	}

	// Its owner's word on the key lasts for as long as the address does.
	patch := func(change map[string]any) *erow {
		t.Helper()
		mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", over(change))
		return machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder")
	}
	confirmed := func(row *erow) string { return sshText(machineSSH(row.Props["ssh"]), "hostKey") }
	first, second := testHostKey("a"), testHostKey("b")
	if got := confirmed(patch(map[string]any{"hostKey": first})); got != first {
		t.Fatalf("confirmed %q", got)
	}
	if got := confirmed(patch(map[string]any{"user": "other"})); got != first {
		t.Fatal("another user took the key back")
	}
	if got := confirmed(patch(map[string]any{"port": 2222.0})); got != "" {
		t.Fatal("another port kept the key")
	}
	if got := confirmed(patch(map[string]any{"host": "next.example.test", "hostKey": second})); got != second {
		t.Fatal("a key that came with the address was lost")
	}
	if got := confirmed(patch(nil)); got != "" {
		t.Fatal("another host kept the key")
	}

	// What the engine knows of a machine is the engine's.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironmentProvider, "builder", substrate.PatchInput{Properties: map[string]any{"status": "connected"}}); err == nil {
		t.Error("a person wrote how the machine stands")
	}

	environment := func(id string, props map[string]any) error {
		all := map[string]any{
			"label": "Kitchen", "enabled": true, "lifecycle": "ondemand",
			"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
			"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
		}
		for name, value := range props {
			all[name] = value
		}
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: id, Properties: all})
		return err
	}
	for name, props := range map[string]map[string]any{
		"no repository":           {"codeRepository": nil},
		"an image on the machine": {"image": "debian:13"},
		"an option as an image":   {"runtime": "docker", "image": "--privileged"},
		"an option as a package":  {"runtime": "docker", "packages": []any{"-o=x"}},
		"a package to remove":     {"runtime": "host", "packages": []any{"curl-"}},
		"a formula in Docker":     {"runtime": "docker", "packages": []any{"node@22"}},
		"a short checkout token":  {"checkoutToken": "short"},
	} {
		if err := environment("bad", props); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if row := machineRow(t, ds, vocabulary.KindLLMMCPServer, "bad"); row.ID != "" {
		t.Error("a refused environment left its connection")
	}

	// Where commands run is each environment's own choice.
	if err := environment("kitchen", map[string]any{"runtime": "docker", "image": "debian:13", "packages": []any{"curl"}}); err != nil {
		t.Fatal(err)
	}
	if err := environment("pantry", nil); err != nil {
		t.Fatal(err)
	}
	if err := environment("cellar", map[string]any{"runtime": "agentsubstrate", "image": "debian:13"}); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"runtime": "agentsubstrate"})
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"label": "Big kitchen"})
	for id, want := range map[string]string{"kitchen": "docker", "pantry": "host"} {
		if got := propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, id), "runtime"); got != want {
			t.Errorf("%s runs its commands in %q, its owner chose %q", id, got, want)
		}
	}

	server := func(props map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMMCPServer, "kitchen", substrate.PatchInput{Properties: props})
		return err
	}
	for name, props := range map[string]map[string]any{
		"another address":           {"url": "https://worker.example.test/mcp"},
		"another environment":       {"url": machine.URL("pantry")},
		"a credential for the link": {"auth": map[string]any{"type": "bearer"}, "authToken": "some-worker-token"},
	} {
		if err := server(props); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := server(map[string]any{"policy": map[string]any{"mode": "readonly"}}); err != nil {
		t.Errorf("the owner chooses the policy: %v", err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "stray", Properties: map[string]any{
		"label": "Stray", "url": machine.URL("kitchen"), "preset": "custom", "transport": "streamablehttp", "enabled": true,
	}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Errorf("another connection took a machine's address: %v", err)
	}

	// A machine is not made a worker, nor the reverse, under its environments.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironmentProvider, "builder", substrate.PatchInput{Properties: map[string]any{"connect": "worker", "ssh": nil, "runtime": "docker"}}); !errors.Is(err, substrate.ErrConflict) {
		t.Errorf("turned into a worker: %v", err)
	}

	// The token of a private repository stays with its machine.
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"checkoutToken": "github_pat_0123456789"})
	env := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
	if binding := propString(env, "checkoutBinding"); binding == "" || binding != propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"), "grantBinding") {
		t.Fatalf("binding %q", binding)
	}
	if err := provider("second", map[string]any{"connect": "agent"}); err != nil {
		t.Fatal(err)
	}
	move := map[string]any{"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "second")}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "kitchen", substrate.PatchInput{Properties: move}); !errors.Is(err, substrate.ErrForbidden) {
		t.Errorf("the token went to another machine: %v", err)
	}
	before, err := ds.machinePin(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	move["checkoutToken"] = "github_pat_9876543210"
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", move)
	if after, err := ds.machinePin(ctx, machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")); err != nil || after == before {
		t.Errorf("a conversation follows its environment to another machine: %v", err)
	}
}

func TestAMachineSaysWhatIsWrong(t *testing.T) {
	m := startTestMachine(t)
	key := testHostKey("k")
	ds := openInternalDataset(t, WithMachineDialer(func(_ context.Context, to machine.SSH) (machine.Link, error) {
		if to.HostKey != key {
			return nil, &machine.HostKeyError{Offered: key}
		}
		return m.link(), nil
	}))
	quickMachines(ds)
	putMachineRecords(t, ds)
	over := func(hostKey string) map[string]any {
		return map[string]any{"ssh": map[string]any{"host": "builder.example.test", "user": "agent", "key": vocabulary.RecordPath(kindSecret, "builder-key"), "hostKey": hostKey}}
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", over(testHostKey("x")))
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	if row := waitMachine(t, ds, machineConfirm); propString(row, "offeredHostKey") != key || !strings.Contains(propString(row, "statusDetail"), "another host key") {
		t.Fatalf("a changed key: %v", row.Props)
	}

	m.set(func() { m.protocol = machine.Protocol + 1 })
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", over(key))
	if row := waitMachine(t, ds, machineError); !strings.Contains(propString(row, "statusDetail"), "Update the server") {
		t.Fatalf("a newer agent: %v", row.Props)
	}
	m.set(func() { m.protocol, m.state = machine.Protocol-1, machine.StatePreparing })
	waitFor(t, "the older agent", func() bool {
		return strings.Contains(propString(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"), "statusDetail"), "Update the agent")
	})
	m.set(func() { m.protocol = machine.Protocol })
	waitMachine(t, ds, machineConnected)

	const token = "github_pat_0123456789"
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: map[string]any{
		"label": "Kitchen", "enabled": true, "lifecycle": "ondemand", "checkoutToken": token,
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
	}})
	if row := waitEnvironment(t, ds, "preparing"); propString(row, "statusDetail") != "Installing tools." || propString(row, "statusAt") == "" {
		t.Fatalf("while it prepares: %v", row.Props)
	}
	m.set(func() { m.state = machine.StateFailed })
	if row := waitEnvironment(t, ds, "failed"); propString(row, "statusDetail") != "The setup command failed.\n\nmake: no rule for [redacted]" {
		t.Fatalf("a failure shows %q", propString(row, "statusDetail"))
	}
	m.set(func() { m.state = machine.StateReady })
	ready := waitEnvironment(t, ds, "ready")
	if got := propString(ready, "commit"); got != "0123456789abcdef0123456789abcdef01234567" {
		t.Errorf("prepared from %q", got)
	}

	// Nothing is written while nothing changes.
	version := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder").Version
	m.set(func() { m.puts = 0 })
	time.Sleep(500 * time.Millisecond)
	if row := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"); row.Version != version {
		t.Errorf("a machine where nothing happens was written %d times", row.Version-version)
	}
	if row := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); row.Version != ready.Version {
		t.Error("an environment where nothing happens was written")
	}
	m.set(func() {
		if m.puts != 0 {
			t.Errorf("the environment was sent again %d times", m.puts)
		}
	})
}

// A machine that goes away does not look connected until a try has ended, which
// can take a minute, and what a try found out stays there during the next one.
func TestAMachineThatGoesAwayIsNotConnected(t *testing.T) {
	m := startTestMachine(t)
	var link atomic.Pointer[testLink]
	tries, end := make(chan struct{}, 100), make(chan error)
	first := true
	ds := openInternalDataset(t, WithMachineDialer(func(ctx context.Context, _ machine.SSH) (machine.Link, error) {
		if !first {
			tries <- struct{}{}
			select {
			case err := <-end:
				if err != nil {
					return nil, err
				}
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		first = false
		l := m.link()
		link.Store(l)
		return l, nil
	}))
	quickMachines(ds)
	putMachineRecords(t, ds)
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitMachine(t, ds, machineConnected)
	_ = link.Load().Close()
	<-tries
	if row := waitMachine(t, ds, machineError); propString(row, "statusDetail") != "The connection to the machine was lost." {
		t.Errorf("while a try takes long: %v", row.Props)
	}
	end <- errors.New("nothing listens on port 22")
	<-tries
	time.Sleep(3 * ds.machines.times.grace)
	if row := waitMachine(t, ds, machineError); propString(row, "statusDetail") != "nothing listens on port 22" {
		t.Errorf("during the next try: %v", row.Props)
	}
	end <- nil
	waitMachine(t, ds, machineConnected)
}

func TestAMachineIsTriedLessAndLessOften(t *testing.T) {
	times := defaultMachineTimes
	if times.grace > 5*time.Second {
		t.Errorf("a machine that is gone looks connected for %s", times.grace)
	}
	wait, away := times.retryMin, time.Duration(0)
	for away < times.alert {
		if wait > 30*time.Second {
			t.Fatalf("a machine that is back after %s waits for %s", away, wait)
		}
		away += wait
		wait = times.nextWait(wait, away)
	}
	for range 10 {
		wait = times.nextWait(wait, away)
	}
	if wait != times.retryMax {
		t.Errorf("a machine that stays away is tried every %s", wait)
	}
}

// The key that a machine shows goes from the SSH connection to its record.
func TestAMachinesHostKeyReachesItsRecord(t *testing.T) {
	newKey := func() (string, ssh.Signer) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		block, err := ssh.MarshalPrivateKey(key, "")
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(key)
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(block)), signer
	}
	_, host := newKey()
	config := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
		t.Error("the server signed in to a machine that nobody confirmed")
		return nil, errors.New("no")
	}}
	config.AddHostKey(host)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _, _, _ = ssh.NewServerConn(conn, config)
			_ = conn.Close()
		}
	}()
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, listener.Addr().String())
	}
	ds := openInternalDataset(t, WithMachineDialer(machinelink.Dialer(dial, nil)))
	quickMachines(ds)
	putMachineRecords(t, ds)
	private, _ := newKey()
	mustPatchInternal(t, ds, kindSecret, "builder-key", map[string]any{"value": private})
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	row := waitMachine(t, ds, machineConfirm)
	if want := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host.PublicKey()))); propString(row, "offeredHostKey") != want {
		t.Fatalf("the record shows %q, not %q", propString(row, "offeredHostKey"), want)
	}
	if detail := propString(row, "statusDetail"); !strings.Contains(detail, ssh.FingerprintSHA256(host.PublicKey())) {
		t.Fatalf("the record says %q", detail)
	}
}
