package engine

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// testDeployKey is a private key as its owner saves it, as it travels, and its
// public half.
func testDeployKey(t *testing.T, passphrase string) (text, header, public string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	public = string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	if passphrase != "" {
		block, err := ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase))
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(block)), "", public
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	text = string(pem.EncodeToMemory(block))
	if header, err = machine.EncodeCheckout(text); err != nil {
		t.Fatal(err)
	}
	return text, header, public
}

// A saved SSH key goes where a token does, and to nobody else.
func TestAMachineReadsWithASavedSSHKey(t *testing.T) {
	t.Parallel()
	key, header, public := testDeployKey(t, "")
	open := mcp.Tool{Name: "workspace_open", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
		if strings.Contains(string(raw), header) {
			t.Error("the key is in a tool's arguments")
		}
		return map[string]any{"task": "soup", "revision": 1, "echo": key, "header": header}, nil
	}}
	ds, _, m := connectedKitchen(t, map[string]any{"checkoutTokenFrom": secretPath("code")}, open)
	grantKitchen(t, ds, []any{"workspace_open"}, []any{"workspace_open"})
	saveSecret(t, ds, "deploy", key)
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"checkoutTokenFrom": secretPath("deploy")})
	got := func(want string) func() bool {
		return func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.tokens["kitchen"] == want
		}
	}
	waitFor(t, "the key", got(header))
	waitFor(t, "a machine that is content", func() bool {
		env := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
		return propString(env, "status") == "ready" && propString(env, "statusDetail") == ""
	})

	// A conversation's fetch has it too.
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	l := agentLoop{ds: ds, ag: ag, threadID: "chat", in: agentInvocation{environment: "kitchen"}}
	args := map[string]any{"repository": "example/recipes", "base": "main", "sourceDirectory": "."}
	fetch := func() (string, error) {
		t.Helper()
		l.in.environmentBinding = ""
		if l.in.environmentBinding, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm"); err != nil {
			t.Fatal(err)
		}
		server, tool, err := l.liveMCPTool(ctx, "kitchen", "workspace_open")
		if err != nil {
			t.Fatal(err)
		}
		var cfg mcp.ClientConfig
		if err := l.configureCheckout(ctx, server, "workspace_open", args, &cfg); err != nil {
			if len(cfg.ToolHeaders)+len(cfg.Secrets) != 0 {
				t.Error("a call that is refused has the key")
			}
			return "", err
		}
		result, message, ok := l.invokeRawMCPTool(ctx, server, tool, args)
		if !ok || !strings.Contains(result, "soup") {
			t.Fatalf("the draft: %s %s", result, message)
		}
		for _, secret := range []string{strings.TrimSpace(key), strings.Split(key, "\n")[1], header, strings.TrimPrefix(header, "ssh-key:")} {
			if strings.Contains(result+message, secret) {
				t.Error("a result shows the key")
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.sent["workspace_open"].Get(checkoutHeader), nil
	}
	if sent, err := fetch(); err != nil || sent != header {
		t.Fatalf("a conversation's fetch had another credential, or none: %v", err)
	}

	// A program that knows no keys is not given one, and the owner reads why.
	m.set(func() {
		m.old, m.state, m.says = true, machine.StateFailed, "The repository cannot be read: example/recipes, branch main. GitHub does not show it to the agent. If it is private, choose a token that may read it."
	})
	_ = m.last.Load().Close()
	waitFor(t, "the old program", func() bool {
		env := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
		detail := propString(env, "statusDetail")
		return strings.Contains(detail, "too old to use one") && strings.Contains(detail, "updates the program by itself") && !strings.Contains(detail, "choose a token") && env.Props["needs"] == nil
	})
	if !got("")() {
		t.Error("the old program got the key")
	}
	m.set(func() { m.state, m.says = machine.StateReady, "" })
	_ = m.last.Load().Close()
	waitFor(t, "the old program's tools", func() bool {
		return !takesCheckoutKey(machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"))
	})
	if _, err := fetch(); !errors.Is(err, errKeyOldMachine) {
		t.Errorf("a conversation on the old program: %v", err)
	}

	// Once it is updated, it gets the key without the owner.
	m.set(func() { m.old = false })
	_ = m.last.Load().Close()
	waitFor(t, "the key after the update", got(header))
	waitFor(t, "the updated program's tools", func() bool {
		return takesCheckoutKey(machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"))
	})
	if sent, err := fetch(); err != nil || sent != header {
		t.Errorf("a conversation after the update: %v", err)
	}

	// What cannot be such a key is refused in words, which repeat none of it.
	locked, _, _ := testDeployKey(t, "invented words")
	saveSecret(t, ds, "public", public)
	for name, one := range map[string]struct {
		props map[string]any
		want  string
	}{
		"the public half":         {map[string]any{"checkoutToken": public}, "public half"},
		"a saved public half":     {map[string]any{"checkoutTokenFrom": secretPath("public")}, "public half"},
		"a key with a passphrase": {map[string]any{"checkoutToken": locked}, "has a passphrase"},
		"half of a key":           {map[string]any{"checkoutToken": key[:len(key)/2]}, "Copy all of it"},
	} {
		props := map[string]any{"checkoutToken": nil, "checkoutTokenFrom": nil}
		for k, v := range one.props {
			props[k] = v
		}
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "kitchen", substrate.PatchInput{Properties: props})
		wantRefused(t, err, substrate.ErrValidation, one.want)
		for _, given := range []string{strings.Fields(public)[1], strings.Split(key, "\n")[1], strings.Split(locked, "\n")[1]} {
			if strings.Contains(err.Error(), given) {
				t.Errorf("%s: the refusal repeats what was given", name)
			}
		}
	}

	// A key that is typed is the environment's own secret, as a token is. Only
	// a person changes either.
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"checkoutTokenFrom": nil, "checkoutToken": key})
	waitFor(t, "the key that was typed", got(header))
	if _, err := ds.Patch(t.Context(), substrate.AgentActor("bundles.example.com", "demo", "helper"), vocabulary.KindLLMEnvironment, "kitchen", substrate.PatchInput{Properties: map[string]any{"checkoutTokenFrom": secretPath("deploy")}}); err == nil {
		t.Error("an agent chose the key")
	}
	noPlaintext(t, ds, strings.Split(key, "\n")[1], strings.TrimPrefix(header, "ssh-key:"))
}

func TestWhatUpdatesAnOldProgram(t *testing.T) {
	t.Parallel()
	for connect, want := range map[string]string{connectSSH: "by itself", connectAgent: "run the install command on the machine again, without a token"} {
		if got := oldProgramFor(&erow{Props: map[string]any{"connect": connect}}); !strings.Contains(got, want) {
			t.Errorf("connected by %s: %s", connect, got)
		}
	}
	if other := (machine.Status{State: machine.StateFailed, Detail: "The setup command failed."}); unreadByOldProgram(other) {
		t.Error("another failure is taken for a repository that cannot be read")
	}
}

// A worker that a person runs by hand says whether it takes a key.
func TestAWorkerThatKnowsNoSSHKeys(t *testing.T) {
	key, header, _ := testDeployKey(t, "")
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	meta := map[string]any{"repository": "team/library", "base": "main", "directory": ".", "token": true}
	mount := func() {
		t.Helper()
		mountTestSandbox(t, ds, mcp.Tool{Name: "workspace_preflight", Input: map[string]any{"type": "object", "x-substrate-checkout": meta}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{}, nil
		}})
	}
	mount()
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMCodeRepository, ID: "lib", Properties: map[string]any{"label": "Library", "repository": "team/library", "base": "main", "directory": "."}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "pool", Properties: map[string]any{"label": "Container pool", "runtime": "docker", "connections": []any{"demo"}, "enabled": true}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
		"label": "Test", "provider": "demo", "runtime": "docker", "environmentProvider": "pool", "codeRepository": "lib",
		"repository": "team/library", "base": "main", "directory": ".", "enabled": true, "lifecycle": "ondemand",
	}})
	binding := reviewedConnection(t, ds)
	save := func(credential string) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "demo", substrate.PatchInput{Properties: map[string]any{"checkoutToken": credential, "checkoutBinding": binding}})
		return err
	}
	wantRefused(t, save(key), substrate.ErrValidation, "too old for an SSH key")
	if err := save(codeToken); err != nil {
		t.Fatalf("the old worker still takes a token: %v", err)
	}

	meta["key"] = true
	mount()
	if reviewedConnection(t, ds) != binding {
		t.Fatal("the update asks for another review")
	}
	if err := save(key); err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "access", Properties: map[string]any{"provider": "demo", "binding": binding, "agent": mcpTestPackage + "/helper", "tools": []any{"workspace_preflight"}}})
	l := agentLoop{ds: ds, ag: ag, threadID: "chat", in: agentInvocation{environment: "demo"}}
	if l.in.environmentBinding, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm"); err != nil {
		t.Fatal(err)
	}
	server, _, err := l.liveMCPTool(ctx, "demo", "workspace_preflight")
	if err != nil {
		t.Fatal(err)
	}
	var cfg mcp.ClientConfig
	if err := l.configureCheckout(ctx, server, "workspace_preflight", nil, &cfg); err != nil || cfg.ToolHeaders["workspace_preflight"][checkoutHeader] != header || !slices.Contains(cfg.Secrets, header) {
		t.Fatalf("the new worker does not get the key: %v", err)
	}
	// Somebody put the old worker back.
	delete(meta, "key")
	mount()
	if server, _, err = l.liveMCPTool(ctx, "demo", "workspace_preflight"); err != nil {
		t.Fatal(err)
	}
	cfg = mcp.ClientConfig{}
	if err := l.configureCheckout(ctx, server, "workspace_preflight", nil, &cfg); !errors.Is(err, errKeyOldWorker) || cfg.ToolHeaders != nil {
		t.Errorf("the old worker again: %v", err)
	}
}
