package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/machinelink"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// agentLink is the link to an agent that lives in this process.
type agentLink struct {
	http.Handler
	deaf atomic.Bool // answers nothing any more, and has not hung up
	once sync.Once
	done chan struct{}
}

func (l *agentLink) RoundTrip(r *http.Request) (*http.Response, error) {
	if l.deaf.Load() {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	w := httptest.NewRecorder()
	l.ServeHTTP(w, r)
	return w.Result(), nil
}
func (l *agentLink) Done() <-chan struct{} { return l.done }
func (l *agentLink) Close() error          { l.once.Do(func() { close(l.done) }); return nil }

func (l *agentLink) closed() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

func TestAMachineConnectsWithItsOwnToken(t *testing.T) {
	var prepared atomic.Int32
	agent := http.NewServeMux()
	agent.HandleFunc("GET "+machine.PathInfo, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(machine.Info{Protocol: machine.Protocol, Version: "1", Hostname: "builder"})
	})
	agent.HandleFunc("GET "+machine.PathEnvironments, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) })
	preparing := func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(machine.Status{ID: r.PathValue("id"), State: machine.StatePreparing, Detail: "Installing tools."})
	}
	agent.HandleFunc("PUT "+machine.PathEnvironments+"/{id}", preparing)
	agent.HandleFunc("POST "+machine.PathEnvironments+"/{id}"+machine.PathPrepare, func(w http.ResponseWriter, r *http.Request) {
		prepared.Add(1)
		preparing(w, r)
	})
	links := make(chan *agentLink, 8)
	env := newDBEnv(t, withConfig(func(c *Config) {
		c.PublicURL = "https://substrate.example.test"
		c.Machines = func(http.ResponseWriter, *http.Request) (machine.Link, error) {
			l := &agentLink{Handler: agent, done: make(chan struct{})}
			links <- l
			return l, nil
		}
	}))
	if err := env.ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	create := func(kind string, props map[string]any) string {
		t.Helper()
		rec := env.do(t, http.MethodPost, recordsPath, env.token, map[string]any{"kind": kind, "properties": props})
		if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("create %s: %d %s", kind, rec.Code, rec.Body.String())
		}
		return decodeJSON[substrate.Record](t, rec).ID
	}
	id := create(vocabulary.KindLLMEnvironmentProvider, map[string]any{"label": "Builder", "runtime": "docker", "connect": "agent", "enabled": true})
	repo := create(vocabulary.KindLLMCodeRepository, map[string]any{"label": "Recipes", "repository": "example/recipes", "base": "main", "directory": "."})
	room := create(vocabulary.KindLLMEnvironment, map[string]any{
		"label": "Kitchen", "enabled": true,
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, id),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, repo),
	})

	const connect = "/api/v1/machines/connect"
	issue := func() string {
		t.Helper()
		rec := env.do(t, http.MethodPost, "/api/v1/machines/"+id+"/token", env.token, nil)
		wantStatus(t, rec, http.StatusOK)
		out := decodeJSON[substrate.MachineToken](t, rec)
		if out.Command != "curl -fsSL https://substrate.example.test/agent/install.sh | sh -s -- --token "+out.Token {
			t.Fatalf("the command: %s", out.Command)
		}
		return out.Token
	}
	first := issue()
	// It opens this door alone, and nothing else opens it.
	for _, c := range []struct{ path, token string }{
		{connect, env.token},
		{connect, ""},
		{connect, first + "x"},
		{connect, machine.NewToken(env.repository, id)},
		{connect, machine.NewToken("nobody", id)},
		{"/api/v1/records", first},
		{"/api/v1/mcp/presets", first},
	} {
		if rec := env.do(t, http.MethodGet, c.path, c.token, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s: %d %s", c.path, rec.Code, rec.Body.String())
		}
	}
	if rec := env.do(t, http.MethodPost, "/api/v1/machines/"+id+"/token", first, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a machine made itself a token: %d", rec.Code)
	}
	app := env.mint(t, substrate.MintTokenInput{Label: "recipe", ClientID: "https://recipe.example.test/client.json", ClientName: "recipe"})
	for _, path := range []string{"/api/v1/machines/" + id + "/token", "/api/v1/machines/" + id + "/connect", "/api/v1/environments/" + room + "/prepare"} {
		if rec := env.do(t, http.MethodPost, path, app, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("an app used %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}

	open := func(token string) *agentLink {
		t.Helper()
		answered := make(chan string, 1)
		go func() {
			rec := env.do(t, http.MethodGet, connect, token, nil)
			answered <- fmt.Sprintf("%d %s", rec.Code, rec.Body.String())
		}()
		select {
		case l := <-links:
			return l
		case answer := <-answered:
			t.Fatalf("the agent was refused: %s", answer)
			return nil
		case <-time.After(20 * time.Second):
			t.Fatal("the agent was not taken")
			return nil
		}
	}
	status := func() string {
		rec := env.do(t, http.MethodPost, "/api/v1/machines/"+id+"/connect", env.token, nil)
		wantStatus(t, rec, http.StatusOK)
		return decodeJSON[substrate.MachineStatus](t, rec).Status
	}
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for range 400 {
			if ok() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	if s := status(); s != "waiting" {
		t.Fatalf("before it connects: %s", s)
	}
	link := open(first)
	eventually("the machine", func() bool { return status() == "connected" })
	rec := env.do(t, http.MethodPost, "/api/v1/environments/"+room+"/prepare", env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	if out := decodeJSON[substrate.EnvironmentStatus](t, rec); out.Status != "preparing" || out.StatusDetail != "Installing tools." || prepared.Load() != 1 {
		t.Fatalf("prepare: %+v", out)
	}

	// Another agent with the token gets in only once the first is dead. A new
	// token ends every link.
	if rec := env.do(t, http.MethodGet, connect, first, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "another agent is connected") || link.closed() {
		t.Fatalf("a second agent: %d %s", rec.Code, rec.Body.String())
	}
	link.deaf.Store(true)
	second := open(first)
	eventually("the first link to end", link.closed)
	next := issue()
	eventually("the second link to end", second.closed)
	if rec := env.do(t, http.MethodGet, connect, first, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the old token: %d", rec.Code)
	}
	if raw := env.do(t, http.MethodGet, "/api/v1/"+vocabulary.KindLLMEnvironmentProvider+"/"+id, env.token, nil).Body.String(); strings.Contains(raw, next) {
		t.Fatal("the record shows the token")
	}
	third := open(next)
	eventually("the machine again", func() bool { return status() == "connected" })

	// A pause ends the link and keeps the agent out.
	if _, err := env.ds.Patch(t.Context(), substrate.ActorPerson, vocabulary.KindLLMEnvironmentProvider, id, substrate.PatchInput{Properties: map[string]any{"enabled": false}}); err != nil {
		t.Fatal(err)
	}
	eventually("the third link to end", third.closed)
	if rec := env.do(t, http.MethodGet, connect, next, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("paused: %d %s", rec.Code, rec.Body.String())
	}
}

// TestWhatWasSavedForAnotherRepositoryIsSavedAgain settles what an environment
// needs as the Console does: with the same values, one after the other. The
// agent connects before the server has looked at its machines.
func TestWhatWasSavedForAnotherRepositoryIsSavedAgain(t *testing.T) {
	const secret, token = "kettle & a spoon 7391", "example-read-only-checkout-token"
	var mu sync.Mutex
	var sent http.Header
	agent := http.NewServeMux()
	agent.HandleFunc("GET "+machine.PathInfo, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(machine.Info{Protocol: machine.Protocol, Version: "1", Hostname: "builder"})
	})
	agent.HandleFunc("GET "+machine.PathEnvironments, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) })
	agent.HandleFunc("PUT "+machine.PathEnvironments+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = r.Header.Clone()
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(machine.Status{ID: r.PathValue("id"), State: machine.StateReady})
	})
	env := newDBEnv(t, withConfig(func(c *Config) {
		c.PublicURL = "https://substrate.example.test"
		c.Machines = func(http.ResponseWriter, *http.Request) (machine.Link, error) {
			return &agentLink{Handler: agent, done: make(chan struct{})}, nil
		}
	}))
	const kitchen = "/api/v1/" + vocabulary.KindLLMEnvironment + "/kitchen"
	put := func(kind, id string, props map[string]any) {
		t.Helper()
		if rec := env.do(t, http.MethodPut, "/api/v1/"+kind+"/"+id, env.token, map[string]any{"properties": props}); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("put %s/%s: %d %s", kind, id, rec.Code, rec.Body.String())
		}
	}
	read := func() *substrate.Record {
		t.Helper()
		rec := env.do(t, http.MethodGet, kitchen, env.token, nil)
		wantStatus(t, rec, http.StatusOK)
		out := decodeJSON[substrate.Record](t, rec)
		return &out
	}
	// stands waits for what the environment needs and for what its machine has.
	stands := func(what string, variables, code bool, needs ...any) {
		t.Helper()
		var props map[string]any
		var has [2]bool
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			props = read().Properties
			mu.Lock()
			has = [2]bool{sent.Get(machine.VariablesHeader) != "", sent.Get("X-Substrate-Checkout-Token") == token}
			mu.Unlock()
			got, _ := props["needs"].([]any)
			detail, _ := props["statusDetail"].(string)
			if props["status"] == "ready" && has == [2]bool{variables, code} && slices.Equal(got, needs) && (detail == "") == (len(needs) == 0) {
				return
			}
		}
		t.Fatalf("%s: %v, %v, %v, and the machine has %v", what, props["status"], props["needs"], props["statusDetail"], has)
	}

	put(corePackage+"/secret", "kettle", map[string]any{"value": secret})
	put(corePackage+"/secret", "code", map[string]any{"value": token})
	put(vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"label": "Builder", "runtime": "docker", "connect": "agent", "enabled": true})
	put(vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"label": "Recipes", "repository": "example/recipes", "base": "mian", "directory": "."})
	rec := env.do(t, http.MethodPost, "/api/v1/machines/builder/token", env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	issued := decodeJSON[substrate.MachineToken](t, rec).Token
	variables := []any{map[string]any{"name": "KETTLE", "from": "kettle"}}
	code := vocabulary.RecordPath(corePackage+"/secret", "code")
	put(vocabulary.KindLLMEnvironment, "kitchen", map[string]any{
		"label": "Kitchen", "enabled": true,
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
		"variables":           variables, "checkoutTokenFrom": code,
	})
	answered := make(chan int, 1)
	go func() { answered <- env.do(t, http.MethodGet, "/api/v1/machines/connect", issued, nil).Code }()
	stands("connected", true, true)

	patch := func(path string, props map[string]any, version int64) {
		t.Helper()
		body := map[string]any{"properties": props}
		if version != 0 {
			body["ifVersion"] = version
		}
		wantStatus(t, env.do(t, http.MethodPatch, path, env.token, body), http.StatusOK)
	}
	const recipes = "/api/v1/" + vocabulary.KindLLMCodeRepository + "/recipes"
	patch(recipes, map[string]any{"base": "main"}, 0)
	stands("the corrected branch", true, true)
	patch(recipes, map[string]any{"repository": "example/pantry"}, 0)
	stands("another repository", false, false, "variables", "token")
	patch(kitchen, map[string]any{"variables": variables}, read().Version)
	stands("the variables", true, false, "token")
	patch(kitchen, map[string]any{"checkoutToken": nil, "checkoutTokenFrom": code}, read().Version)
	stands("the token", true, true)
	select {
	case code := <-answered:
		t.Fatalf("the agent was sent away: %d", code)
	default:
	}
}

// TestAMachinesAgentReachesTheServer has the agent's own client connect to a
// server that listens, through everything that stands before the route.
func TestAMachinesAgentReachesTheServer(t *testing.T) {
	agent := http.NewServeMux()
	agent.HandleFunc("GET "+machine.PathInfo, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(machine.Info{Protocol: machine.Protocol, Version: "1", Hostname: "builder"})
	})
	agent.HandleFunc("GET "+machine.PathEnvironments, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) })
	env := newDBEnv(t, withConfig(func(c *Config) { c.Machines, c.PublicURL = machinelink.Accept, "https://substrate.example.test" }))
	srv := httptest.NewServer(env.h)
	t.Cleanup(srv.Close)
	if err := env.ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec := env.do(t, http.MethodPost, recordsPath, env.token, map[string]any{"kind": vocabulary.KindLLMEnvironmentProvider, "properties": map[string]any{
		"label": "Builder", "runtime": "docker", "connect": "agent", "enabled": true,
	}})
	id := decodeJSON[substrate.Record](t, rec).ID
	issue := func() string {
		t.Helper()
		rec := env.do(t, http.MethodPost, "/api/v1/machines/"+id+"/token", env.token, nil)
		wantStatus(t, rec, http.StatusOK)
		return decodeJSON[substrate.MachineToken](t, rec).Token
	}
	connect := func(token string) <-chan error {
		ended := make(chan error, 1)
		go func() { ended <- machinelink.Connect(t.Context(), srv.URL, token, agent) }()
		return ended
	}
	connected := func() {
		t.Helper()
		for range 400 {
			rec := env.do(t, http.MethodPost, "/api/v1/machines/"+id+"/connect", env.token, nil)
			wantStatus(t, rec, http.StatusOK)
			if decodeJSON[substrate.MachineStatus](t, rec).Status == "connected" {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the machine did not connect")
	}
	first := connect(issue())
	connected()

	next := issue()
	select {
	case err := <-first:
		if !errors.Is(err, machinelink.ErrTokenRefused) {
			t.Fatalf("the agent with the old token: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the agent with the old token still runs")
	}
	connect(next)
	connected()
}
