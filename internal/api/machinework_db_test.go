package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/machinelink"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
)

// modelStep is a scripted model's next move after it read the last answer: a
// tool and its arguments, or its words where it names no tool.
type modelStep func(read string) (tool, args, words string)

// steppedModel answers a chat with the steps in their order. It is asked for
// a conversation's title too, which no step is spent on.
type steppedModel struct {
	*httptest.Server
	mu    sync.Mutex
	steps []modelStep
	read  []string // what the tools answered
}

func startSteppedModel(t *testing.T) *steppedModel {
	t.Helper()
	m := &steppedModel{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool             `json:"stream"`
			Tools    []any            `json:"tools"`
			Messages []map[string]any `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		message := map[string]any{"role": "assistant", "content": "Soup"}
		if len(req.Tools) > 0 {
			last := ""
			if end := req.Messages[len(req.Messages)-1]; end["role"] == "tool" {
				last, _ = end["content"].(string)
			}
			m.mu.Lock()
			if last != "" {
				m.read = append(m.read, last)
			}
			tool, args, words := "", "", "There is nothing left to do."
			if len(m.steps) > 0 {
				tool, args, words = m.steps[0](last)
				m.steps = m.steps[1:]
			}
			m.mu.Unlock()
			message["content"] = words
			if tool != "" {
				message["tool_calls"] = []any{map[string]any{"index": 0, "id": "call_0", "type": "function", "function": map[string]any{"name": tool, "arguments": args}}}
			}
		}
		usage := map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "c", "object": "chat.completion", "usage": usage, "choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": "stop"}}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []map[string]any{
			{"object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": message}}},
			{"object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}},
			{"object": "chat.completion.chunk", "choices": []any{}, "usage": usage},
		} {
			raw, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(m.Close)
	return m
}

// realAgent runs the program that a machine runs, as an ordinary user with a
// home folder of its own, against a repository in a folder.
type realAgent struct {
	t            *testing.T
	home, remote string
	said         lockedBuffer
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newRealAgent(t *testing.T, files map[string]string) *realAgent {
	t.Helper()
	// Another user than the test's has to be able to enter it.
	home, err := os.MkdirTemp("", "machine-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(path, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(home)
	})
	a := &realAgent{t: t, home: home, remote: filepath.Join(home, "remote")}
	run := func(dir, name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
	}
	for path, content := range files {
		path = filepath.Join(a.remote, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(a.remote, "git", "init", "-q", "-b", "main")
	run(a.remote, "git", "add", ".")
	run(a.remote, "git", "-c", "user.name=Cook", "-c", "user.email=cook@example.test", "commit", "-q", "-m", "first")
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	run("", "go", "build", "-o", filepath.Join(bin, "substrate-sandbox"), "github.com/geoah/substrate/cmd/substrate-sandbox")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// The program fetches from GitHub alone. Its git finds the folder there.
	wrapper := fmt.Sprintf("#!/bin/sh\nexport GIT_ALLOW_PROTOCOL=file\nexec %s -c 'url.file://%s.insteadOf=https://github.com/example/recipes.git' \"$@\"\n", git, a.remote)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *realAgent) start(server, token string) {
	a.t.Helper()
	file := filepath.Join(a.home, "token")
	if err := os.WriteFile(file, []byte(token), 0o600); err != nil {
		a.t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(a.home, "bin", "substrate-sandbox"), "agent", "--state", filepath.Join(a.home, "state"), "--connect", server, "--token-file", file)
	cmd.Env = []string{"HOME=" + a.home, "TMPDIR=" + a.home, "PATH=" + filepath.Join(a.home, "bin") + ":/usr/local/bin:/usr/bin:/bin"}
	cmd.Dir, cmd.Stdout, cmd.Stderr = a.home, &a.said, &a.said
	if os.Geteuid() == 0 {
		const nobody = 65534
		if err := os.Chmod(a.home, 0o755); err != nil {
			a.t.Fatal(err)
		}
		if err := filepath.WalkDir(a.home, func(path string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return os.Lchown(path, nobody, nobody)
		}); err != nil {
			a.t.Fatal(err)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: nobody, Gid: nobody}}
	}
	if err := cmd.Start(); err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		if a.t.Failed() {
			a.t.Logf("the agent said:\n%s", a.said.String())
		}
	})
}

// An agent works in a repository on a real machine: the program that a machine
// runs, the server's own routes and records, and a model that is scripted.
//
// Serial, for t.Setenv: the model is on loopback, which the server's dial gate
// refuses otherwise.
func TestAnAgentWorksOnAMachine(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.0/8,::1/128")
	const secret, nextSecret = "kettle & a spoon 7391", "another kettle 5528"
	root := t.TempDir()
	// The server's address stays when the server is started again.
	var serving atomic.Pointer[http.Handler]
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := serving.Load(); h != nil {
			(*h).ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(front.Close)
	config := func(c *Config) { c.PublicURL, c.Machines = front.URL, machinelink.Accept }
	env := newDBEnv(t, withEngine(engine.WithDataRoot(root), engine.WithPublicURL(front.URL)), withConfig(config))
	serving.Store(&env.h)
	if err := env.ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	real := newRealAgent(t, map[string]string{
		".gitignore": "/cache/\n",
		"soup.txt":   "water\n",
		"check.sh":   "test \"$(cat cache/mode)\" = test && test -n \"$KETTLE\" && grep -q salt soup.txt\n",
	})
	model := startSteppedModel(t)

	put := func(kind, id string, props map[string]any) {
		t.Helper()
		rec := env.do(t, http.MethodPut, "/api/v1/"+kind+"/"+id, env.token, map[string]any{"properties": props})
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("put %s/%s: %d %s", kind, id, rec.Code, rec.Body.String())
		}
	}
	get := func(kind, id string) map[string]any {
		t.Helper()
		rec, err := env.ds.Get(t.Context(), kind, id)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Properties
	}
	until := func(what, kind, id, property, want string) {
		t.Helper()
		var props map[string]any
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if props = get(kind, id); props[property] == want {
				return
			}
			if props[property] == "failed" {
				break
			}
		}
		t.Fatalf("%s: %v\n%v", what, props[property], props["statusDetail"])
	}

	agentPackage := env.repository + "/kitchen"
	put(vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"label": "Builder", "runtime": "host", "connect": "agent", "enabled": true})
	rec := env.do(t, http.MethodPost, "/api/v1/machines/builder/token", env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	real.start(front.URL, decodeJSON[substrate.MachineToken](t, rec).Token)
	until("the machine", vocabulary.KindLLMEnvironmentProvider, "builder", "status", "connected")

	put(corePackage+"/secret", "kettle", map[string]any{"value": secret})
	put(vocabulary.KindLLMCodeRepository, "recipes", map[string]any{
		"label": "Recipes", "repository": "example/recipes", "base": "main", "directory": ".",
		"setupCommand": `mkdir -p cache && printf %s "$MODE" > cache/mode && test -n "$KETTLE"`, "checkCommand": "sh check.sh",
	})
	put(vocabulary.KindLLMEnvironment, "kitchen", map[string]any{
		"label": "Kitchen", "enabled": true, "runtime": "host",
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
		"variables":           []any{map[string]any{"name": "MODE", "value": "test"}, map[string]any{"name": "KETTLE", "from": "kettle"}},
	})
	until("the environment", vocabulary.KindLLMEnvironment, "kitchen", "status", "ready")
	until("its tools", vocabulary.KindLLMMCPServer, "kitchen", "status", "connected")

	put(llmPackage+"/provider", "stove", map[string]any{"wire": "openai", "baseURL": model.URL, "apiKey": "example-model-key"})
	if _, err := env.ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(agentPackage, 0),
		vocabulary.AgentManifest(agentPackage, "cook", map[string]any{
			"description": "Cooks", "prompt": "Work in the sandbox.", "provider": "stove", "model": "stove", "toolsFrom": []any{map[string]any{"mcp": "kitchen"}},
		}),
	}); err != nil {
		t.Fatal(err)
	}
	tools := []any{"workspace_open", "workspace_exec", "workspace_edit", "workspace_check", "workspace_status"}
	put(vocabulary.KindLLMGrant, "cook", map[string]any{
		"binding": get(vocabulary.KindLLMMCPServer, "kitchen")["grantBinding"], "provider": "kitchen", "agent": agentPackage + "/cook", "tools": tools, "automatic": []any{"workspace_open", "workspace_exec", "workspace_check"},
	})

	thread := ""
	chat := func(message string, steps ...modelStep) []string {
		t.Helper()
		model.mu.Lock()
		model.steps, model.read = steps, nil
		model.mu.Unlock()
		in := substrate.ChatInput{Message: message, Thread: thread}
		if thread == "" {
			in.Autonomy, in.Environment = "auto", "kitchen"
		}
		res, err := env.ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, agentPackage+"/cook", in, nil)
		if err != nil {
			t.Fatal(err)
		}
		thread = res.Thread
		model.mu.Lock()
		defer model.mu.Unlock()
		if len(model.steps) != 0 || len(model.read) != len(steps)-1 {
			t.Fatalf("%d steps are left, the model read %q, and the turn ended as %s", len(model.steps), model.read, res.Status)
		}
		for _, text := range model.read {
			if strings.Contains(text, secret) || strings.Contains(text, nextSecret) {
				t.Fatalf("the model read a secret: %s", text)
			}
		}
		return model.read
	}
	task, revision := "", ""
	named := map[*string]*regexp.Regexp{&task: regexp.MustCompile(`\\?"task\\?":\s*\\?"([^"\\]+)`), &revision: regexp.MustCompile(`\\?"revision\\?":\s*(\d+)`)}
	learn := func(read string) {
		for into, pattern := range named {
			if found := pattern.FindStringSubmatch(read); found != nil {
				*into = found[1]
			}
		}
	}
	say := func(words string) modelStep {
		return func(read string) (string, string, string) { learn(read); return "", "", words }
	}
	// use calls a tool on the draft as the last answer left it.
	use := func(tool, args string) modelStep {
		return func(read string) (string, string, string) {
			learn(read)
			return "mcp_sandbox_" + tool, fmt.Sprintf(`{"task":%q,"revision":%s,%s}`, task, revision, args), ""
		}
	}
	const look = `"command":"echo \"mode=${MODE-none} kettle=${KETTLE-none}\"; printf %s \"${KETTLE-none}\" | sha256sum"`
	shows := func(text, mode, kettle, value string) {
		t.Helper()
		for _, want := range []string{"mode=" + mode + " kettle=" + kettle, fmt.Sprintf("%x", sha256.Sum256([]byte(value)))} {
			if !strings.Contains(text, want) {
				t.Fatalf("the command does not show %s:\n%s", want, text)
			}
		}
	}

	read := chat("Make the soup",
		func(string) (string, string, string) {
			return "mcp_sandbox_workspace_open", `{"goal":"A better soup","criteria":"It has salt"}`, ""
		},
		use("workspace_exec", look), say("I looked at the kitchen."))
	shows(read[1], "test", "[KETTLE]", secret)

	// The server starts again on the same records, and the agent finds it.
	serving.Store(nil)
	if err := env.svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc, err := engine.Open(t.Context(), env.dsn, engine.WithKindsFS(kinds.Seed()), engine.WithDataRoot(root), engine.WithCredentialKey(dbCredentialKey),
		engine.WithTestTOTPClock(env.clock.now), engine.WithLLMProviderSeed(false), engine.WithUnitSeed(false), engine.WithRecordSeed(false), engine.WithPublicURL(front.URL))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	if env.ds, err = svc.Dataset(t.Context(), env.repository); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Service: svc, Now: env.clock.now, InviteCode: testInviteCode}
	config(&cfg)
	env.testEnv = &testEnv{h: New(cfg), clock: env.clock}
	if err := env.ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The record does not go on saying what the last run of the server knew.
	for deadline := time.Now().Add(10 * time.Second); get(vocabulary.KindLLMEnvironmentProvider, "builder")["status"] != "waiting"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a machine without a link is shown as connected")
		}
	}
	serving.Store(&env.h)
	for deadline := time.Now().Add(2 * time.Minute); strings.Count(real.said.String(), "INFO connected to the server") < 2; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the agent did not connect again")
		}
	}
	until("the machine again", vocabulary.KindLLMEnvironmentProvider, "builder", "status", "connected")
	until("the environment again", vocabulary.KindLLMEnvironment, "kitchen", "status", "ready")

	read = chat("Go on",
		use("workspace_edit", `"path":"soup.txt","content":"water\nsalt\n"`),
		use("workspace_check", `"command":"sh check.sh","image":"host"`), say("The soup has salt."))
	if !regexp.MustCompile(`\\?"exitCode\\?":\s*0`).MatchString(read[1]) {
		t.Fatalf("the check answered %q", read)
	}

	put(corePackage+"/secret", "kettle", map[string]any{"value": nextSecret})
	read = chat("Look again", use("workspace_exec", look), say("Another kettle."))
	shows(read[0], "test", "[KETTLE]", nextSecret)

	put(vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"variables": nil})
	read = chat("And now", use("workspace_exec", look), say("No kettle."))
	shows(read[0], "none", "none", "none")

	if said := real.said.String(); strings.Contains(said, secret) || strings.Contains(said, nextSecret) {
		t.Error("the agent's log holds a secret")
	}
}
