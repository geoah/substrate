package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestEnvironmentVariables(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const env = vocabulary.KindLLMEnvironment
	const secret = "kettle \"9\" & a spoon"
	const token = "example-read-only-checkout-token"
	meta := map[string]any{"repository": "team/library", "base": "main", "directory": ".", "token": true}
	review := "Repository team/library\n"
	takes, printed := true, secret
	mount := func() {
		t.Helper()
		var tools []mcp.Tool
		for _, name := range []string{"workspace_preflight", "workspace_exec", "workspace_check", "workspace_status", "workspace_diff", "workspace_publish"} {
			schema := map[string]any{"type": "object"}
			switch name {
			case "workspace_preflight":
				schema["x-substrate-checkout"] = meta
			case "workspace_exec", "workspace_check", "workspace_publish":
				if takes {
					schema[machine.VariablesKey] = true
				}
			}
			tools = append(tools, mcp.Tool{Name: name, Input: schema, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
				if name == "workspace_diff" {
					return map[string]any{"chunk": review, "bytes": len(review)}, nil
				}
				return map[string]string{"output": "it printed " + printed}, nil
			}})
		}
		mountTestSandbox(t, ds, tools...)
	}
	mount()
	put := func(kind, id string, p map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: p}); err != nil {
			t.Fatal(err)
		}
	}
	put(kindSecret, "kettle", map[string]any{"value": secret})
	put(kindSecret, "word", map[string]any{"value": "teaspoon"})
	put(kindSecret, "book", map[string]any{"value": strings.Repeat("spoon ", machine.MaxVariablesBytes/6)})
	put(vocabulary.KindLLMCodeRepository, "lib", map[string]any{"label": "Library", "repository": "team/library", "base": "main", "directory": "."})
	put(vocabulary.KindLLMEnvironmentProvider, "pool", map[string]any{"label": "Container pool", "runtime": "docker", "connections": []any{"demo"}, "enabled": true})
	put(env, "demo", map[string]any{"label": "Test", "provider": "demo", "runtime": "docker", "environmentProvider": "pool", "codeRepository": "lib", "repository": "team/library", "base": "main", "directory": ".", "enabled": true, "lifecycle": "ondemand"})
	binding := reviewedConnection(t, ds)
	put(vocabulary.KindLLMGrant, "access", map[string]any{"provider": "demo", "binding": binding, "agent": mcpTestPackage + "/helper", "tools": []any{"workspace_preflight", "workspace_exec", "workspace_check", "workspace_status", "workspace_diff", "workspace_publish"}})

	save := func(ctx context.Context, actor substrate.Actor, variables ...any) error {
		_, err := ds.Patch(ctx, actor, env, "demo", substrate.PatchInput{Properties: map[string]any{"variables": variables}})
		return err
	}
	mode := map[string]any{"name": "MODE", "value": "test"}
	kettle := map[string]any{"name": "KETTLE", "from": "kettle"}
	for name, variables := range map[string][]any{
		"no value":            {map[string]any{"name": "MODE"}},
		"both":                {map[string]any{"name": "MODE", "value": "", "from": "kettle"}},
		"twice":               {mode, mode},
		"reserved":            {map[string]any{"name": "HOME", "value": "/"}},
		"too large":           {map[string]any{"name": "MODE", "value": strings.Repeat("x", machine.MaxVariablesBytes)}},
		"no such secret":      {map[string]any{"name": "MODE", "from": "teapot"}},
		"a package's setting": {map[string]any{"name": "MODE", "from": mcpTestPackage + "/key"}},
		"an ordinary word":    {map[string]any{"name": "MODE", "from": "word"}},
		"a large secret":      {map[string]any{"name": "MODE", "from": "book"}},
	} {
		if err := save(ctx, substrate.ActorPerson, variables...); !errors.Is(err, substrate.ErrValidation) && !errors.Is(err, substrate.ErrNotFound) || strings.Contains(err.Error(), "spoon") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	app := substrate.WithScopes(ctx, []string{"write"})
	for name, err := range map[string]error{
		"an app":   save(app, substrate.ActorPerson, mode),
		"an agent": save(ctx, substrate.Actor("agent:~:test:helper"), mode),
	} {
		if !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s set the variables: %v", name, err)
		}
	}
	if err := save(ctx, substrate.ActorPerson, mode, kettle); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, env, "demo", substrate.PatchInput{Properties: map[string]any{"checkoutToken": token, "checkoutBinding": binding}}); err != nil {
		t.Fatal(err)
	}

	// The model learns the names.
	if block := ds.sessionEnvironmentBlock(ctx, "demo"); !strings.Contains(block, `names="MODE KETTLE"`) || strings.Contains(block, "test\"") || strings.Contains(block, "spoon") {
		t.Fatalf("the model reads %s", block)
	}
	if got, err := ds.Get(ctx, env, "demo"); err != nil || strings.Contains(toolJSON(got), "spoon") {
		t.Fatalf("the record holds the secret: %v", err)
	}

	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "chat", in: agentInvocation{environment: "demo"}}
	l.in.environmentBinding, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm")
	if err != nil {
		t.Fatal(err)
	}
	sent := map[string][]string{}
	watch := func() {
		worker := ds.svc.mcpHTTPClient.Transport
		ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			var rpc struct {
				Method string
				Params struct{ Name string }
			}
			if json.Unmarshal(body, &rpc) != nil || bytes.Contains(body, []byte("spoon")) {
				t.Error("a call's body holds the secret")
			}
			if values := req.Header.Values(machine.VariablesHeader); len(values) != 0 {
				sent[rpc.Method+" "+rpc.Params.Name] = values
			}
			if rpc.Params.Name == "workspace_publish" && req.Header.Get("X-Substrate-Checkout-Token") != token {
				t.Error("the variables took the place of the checkout credential")
			}
			return worker.RoundTrip(req)
		})
	}
	watch()
	call := func(name string) (string, bool) {
		t.Helper()
		srv, tool, err := l.liveMCPTool(ctx, "demo", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tool.inputSchema[machine.VariablesKey]; ok {
			t.Fatal("the worker's mark is in the arguments that a model sees")
		}
		result, msg, ok := l.invokeRawMCPTool(ctx, srv, tool, map[string]any{})
		if takes && strings.Contains(result+msg, "spoon") && name != "workspace_status" {
			t.Fatalf("%s answered with the secret", name)
		}
		return result + msg, ok
	}
	want := []machine.Variable{{Name: "MODE", Value: "test"}, {Name: "KETTLE", Value: secret, Secret: true}}
	for _, name := range []string{"workspace_exec", "workspace_check", "workspace_publish", "workspace_status"} {
		clear(sent)
		answer, _ := call(name)
		header := sent["tools/call "+name]
		if name == "workspace_status" {
			if len(sent) != 0 {
				t.Fatalf("variables went to %v", sent)
			}
			continue
		}
		if len(sent) != 1 || len(header) != 1 {
			t.Fatalf("%s sent %d headers and answered %s", name, len(sent), answer)
		}
		if got, err := machine.DecodeVariables(header[0]); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s sent %v, %v", name, got, err)
		}
	}

	// A replaced value is there at the next call.
	printed = "another spoon"
	put(kindSecret, "kettle", map[string]any{"value": printed})
	clear(sent)
	call("workspace_exec")
	if got, err := machine.DecodeVariables(sent["tools/call workspace_exec"][0]); err != nil || got[1].Value != printed {
		t.Fatalf("the next call sent %v, %v", got, err)
	}
	// One that is an ordinary word is not: it was checked when the variables
	// were saved, and is again.
	put(kindSecret, "kettle", map[string]any{"value": "teaspoon"})
	printed = "nothing"
	clear(sent)
	if answer, ok := call("workspace_exec"); ok || len(sent) != 0 || !strings.Contains(answer, "KETTLE cannot be told from ordinary words") {
		t.Fatalf("a word as a secret sent %v and answered %s", sent, answer)
	}
	printed = secret
	put(kindSecret, "kettle", map[string]any{"value": secret})

	// No approval card shows a secret either.
	server, _, err := l.liveMCPTool(ctx, "demo", "workspace_publish")
	if err != nil {
		t.Fatal(err)
	}
	show := func(before, after, path string) {
		t.Helper()
		d := agentgithub.Delta{Repository: "team/library", Base: "main", SHA: strings.Repeat("a", 40), Task: "t", Changed: agentgithub.Files{path: {Data: []byte(after)}}}
		if before != "" {
			d.OriginalChanged = agentgithub.Files{path: {Data: []byte(before)}}
		}
		if review, err = d.Review(); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ name, before, after, path, body, refusal string }{
		{name: "clean", after: "x\n", path: "a.txt"},
		{name: "there before", before: "1 " + secret + "\n", after: "2 " + secret + "\n", path: "a.txt"},
		{name: "a file", before: "y\n", after: "y\nkey: " + secret + "\n", path: "src/a.txt", refusal: "src/a.txt holds the secret value of KETTLE"},
		{name: "a name that was there", before: "y\n", after: "x\n", path: secret + ".txt"},
		{name: "a file with it in its name", before: "y\n", after: secret + "\n", path: secret + ".txt", refusal: "file 1 of the draft holds the secret value of KETTLE"},
		{name: "a file's name", after: "x\n", path: secret + ".txt", refusal: "the name of file 1 of the draft holds"},
		{name: "the body", after: "x\n", path: "a.txt", body: "See " + secret, refusal: "the title or the body holds the secret value of KETTLE"},
	} {
		show(tc.before, tc.after, tc.path)
		_, err := l.preparePublication(ctx, server, map[string]any{"task": "t", "revision": 1, "title": "Words", "body": tc.body})
		if tc.refusal == "" && err != nil || tc.refusal != "" && (err == nil || !strings.Contains(err.Error(), tc.refusal) || strings.Contains(err.Error(), "spoon")) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}

	// The owner sees the names, and approves the call with these variables.
	l.actor, l.in.tally = substrate.Actor(ag.Actor()), &agentTally{effects: map[string]int{}}
	for _, name := range []string{"workspace_exec", "workspace_status"} {
		_, tool, err := l.liveMCPTool(ctx, "demo", name)
		if err != nil {
			t.Fatal(err)
		}
		out, ok := l.dispatchMCPApproval(ctx, &toolRun{call: llm.ToolCall{ID: "c1", Name: name}}, tool, map[string]any{})
		var asked struct{ Approval string }
		if err := json.Unmarshal([]byte(out), &asked); !ok || err != nil || strings.Contains(out, "spoon") {
			t.Fatalf("asking for %s answered %s", name, out)
		}
		card, err := ds.Get(ctx, vocabulary.KindLLMApproval, asked.Approval)
		if err != nil || strings.Contains(toolJSON(card), "spoon") {
			t.Fatalf("the card of %s cannot be read or shows the secret: %v", name, err)
		}
		held, _ := card.Properties["mcp"].(map[string]any)
		if name == "workspace_status" {
			if held["variables"] != nil || held["secretVariables"] != nil || strings.Contains(out, "variables") {
				t.Fatalf("the card of %s names variables: %v", name, held)
			}
			continue
		}
		if !jsonEqual(held["variables"], []any{"MODE"}) || !jsonEqual(held["secretVariables"], []any{"KETTLE"}) || !strings.Contains(out, "names of the sandbox's environment variables") {
			t.Fatalf("the card of %s names %v, and the agent hears %s", name, held, out)
		}
		if out, ok := l.runApprovedMCPCall(ctx, held, map[string]any{}); !ok {
			t.Fatalf("the approved call answered %s", out)
		}
		if err := save(ctx, substrate.ActorPerson, kettle, map[string]any{"name": "MODE", "from": "kettle"}); err != nil {
			t.Fatal(err)
		}
		clear(sent)
		if out, ok := l.runApprovedMCPCall(ctx, held, map[string]any{}); ok || len(sent) != 0 || !strings.Contains(out, "Request a new approval") {
			t.Fatalf("other variables than the approved ones sent %v and answered %s", sent, out)
		}
		if err := save(ctx, substrate.ActorPerson, mode, kettle); err != nil {
			t.Fatal(err)
		}
	}

	// Another conversation's binding, or a worker reached in the clear, gets nothing.
	pinned := l.in
	for name, in := range map[string]agentInvocation{"none": {}, "another": {environment: "demo", environmentBinding: "other"}} {
		_, tool, err := l.liveMCPTool(ctx, "demo", "workspace_exec")
		if err != nil {
			t.Fatal(err)
		}
		var cfg mcp.ClientConfig
		l.in = in
		want := errVariablesDestination
		if in.environment == "" {
			want = errVariablesConversation
		}
		if err := l.configureVariables(ctx, server, tool, &cfg); !errors.Is(err, want) || cfg.ToolHeaders != nil {
			t.Errorf("a conversation with the pin %s was given variables: %v", name, err)
		}
		l.in = pinned
	}
	_, exec, err := l.liveMCPTool(ctx, "demo", "workspace_exec")
	if err != nil {
		t.Fatal(err)
	}
	refused := func(name string, change map[string]any) {
		t.Helper()
		other := *server
		other.Props = maps.Clone(server.Props)
		maps.Copy(other.Props, change)
		var cfg mcp.ClientConfig
		if err := l.configureVariables(ctx, &other, exec, &cfg); !errors.Is(err, errVariablesDestination) || cfg.ToolHeaders != nil || cfg.Secrets != nil {
			t.Errorf("%s was given variables: %v", name, err)
		}
	}
	change := func(p map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, env, "demo", substrate.PatchInput{Properties: p})
		return err
	}
	refused("a worker with another checkout", map[string]any{"discoveredTools": []any{map[string]any{"name": "workspace_preflight", "inputSchema": map[string]any{"x-substrate-checkout": map[string]any{"token": true, "base": "other"}}}}})
	if err := change(map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	refused("a paused environment", nil)
	if err := change(map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	for url, auth := range map[string]string{"http://worker.example.test/mcp": "bearer", "https://worker.example.test/mcp": "none"} {
		if takesPrivately(&erow{Props: map[string]any{"url": url, "transport": mcp.TransportStreamableHTTP, "grantBinding": "x", "auth": map[string]any{"type": auth}}}) {
			t.Errorf("%s with auth %s takes variables", url, auth)
		}
	}
	if !takesPrivately(server) {
		t.Error("the reviewed worker does not take variables")
	}
	if !takesPrivately(&erow{Props: map[string]any{"url": machine.URL("demo"), "transport": mcp.TransportStreamableHTTP, "grantBinding": "x"}}) {
		t.Error("a machine's link does not take variables")
	}

	// Without a checkout credential the variables still belong to the
	// conversation that has this sandbox, and to the connection they were saved
	// for.
	if err := change(map[string]any{"checkoutToken": nil, "checkoutBinding": nil}); err != nil {
		t.Fatal(err)
	}
	l.in = agentInvocation{}
	if _, _, err := l.liveMCPTool(ctx, "demo", "workspace_exec"); err == nil {
		t.Error("another conversation is offered the commands")
	}
	admit := func() {
		t.Helper()
		l.in = agentInvocation{environment: "demo"}
		if l.in.environmentBinding, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm"); err != nil {
			t.Fatal(err)
		}
	}
	admit()
	clear(sent)
	if answer, ok := call("workspace_exec"); !ok || len(sent) != 1 {
		t.Fatalf("the conversation sent %v and answered %s", sent, answer)
	}
	refused("a worker in the clear", map[string]any{"url": "http://worker.example.test/mcp"})
	if _, err := ds.Patch(app, substrate.ActorPerson, vocabulary.KindLLMMCPServer, "demo", substrate.PatchInput{Properties: map[string]any{"url": "https://elsewhere.example.test/mcp"}}); err != nil {
		t.Fatal(err)
	}
	put(vocabulary.KindLLMMCPServer, "demo", map[string]any{"authToken": "another-example-token"})
	mount()
	watch()
	put(vocabulary.KindLLMGrant, "access", map[string]any{"binding": reviewedConnection(t, ds), "tools": []any{"workspace_exec", "workspace_check", "workspace_status"}})
	admit()
	clear(sent)
	if answer, ok := call("workspace_exec"); ok || len(sent) != 0 || !strings.Contains(answer, "save its variables again") {
		t.Fatalf("another address was sent %v and answered %s", sent, answer)
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: env, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.environmentVariables(ctx, row); !errors.Is(err, errVariablesReview) {
		t.Fatalf("a preparation was given variables: %v", err)
	}
	if err := change(map[string]any{propVariablesBinding: reviewedConnection(t, ds)}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("the binding was written by hand: %v", err)
	}
	if err := change(map[string]any{"base": "next"}); !errors.Is(err, substrate.ErrForbidden) || !strings.Contains(err.Error(), "variables together") {
		t.Fatalf("the destination changed under the variables: %v", err)
	}
	if err := save(ctx, substrate.ActorPerson, mode, kettle); err != nil {
		t.Fatal(err)
	}
	if answer, ok := call("workspace_exec"); !ok || len(sent) != 1 {
		t.Fatalf("saved again, the conversation sent %v and answered %s", sent, answer)
	}

	// A worker that does not take them runs nothing without them.
	takes = false
	mount()
	watch()
	clear(sent)
	for _, name := range []string{"workspace_exec", "workspace_check"} {
		if answer, ok := call(name); ok || !strings.Contains(answer, "update the worker") {
			t.Fatalf("%s on an old worker answered %s", name, answer)
		}
	}
	if answer, _ := call("workspace_status"); len(sent) != 0 || !strings.Contains(answer, "printed") {
		t.Fatalf("an old worker was sent %v and answered %s", sent, answer)
	}
	if err := save(ctx, substrate.ActorPerson); err != nil {
		t.Fatal(err)
	}
	if answer, ok := call("workspace_exec"); !ok {
		t.Fatalf("without variables the old worker answered %s", answer)
	}
}
