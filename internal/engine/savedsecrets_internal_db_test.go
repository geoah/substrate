package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

func saveSecret(t *testing.T, ds *dataset, id, value string) {
	t.Helper()
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: id, Properties: map[string]any{propSettingValue: value}})
}

func secretPath(id string) string { return vocabulary.RecordPath(kindSecret, id) }

func rowNow(t *testing.T, ds *dataset, kind, id string) *erow {
	t.Helper()
	row, err := ds.loadRowDB(t.Context(), eref{Kind: kind, ID: id})
	if err != nil || row == nil {
		t.Fatalf("load %s/%s: %v, %v", kind, id, row, err)
	}
	return row
}

func wantRefused(t *testing.T, err, target error, naming string) {
	t.Helper()
	if !errors.Is(err, target) || !strings.Contains(err.Error(), naming) {
		t.Fatalf("err = %v, want %v naming %q", err, target, naming)
	}
}

// noPlaintext holds the records, the changelog and the changes a client reads
// to carrying none of the material.
func noPlaintext(t *testing.T, ds *dataset, values ...string) {
	t.Helper()
	for _, value := range values {
		for _, query := range []string{
			`SELECT count(*) FROM records WHERE strpos(props::text || coalesce(title, ''), $1) > 0`,
			`SELECT count(*) FROM changelog WHERE strpos(payload::text, $1) > 0`,
		} {
			var n int
			if err := ds.db.QueryRowContext(t.Context(), query, value).Scan(&n); err != nil || n != 0 {
				t.Fatalf("%d rows hold the material (%v): %s", n, err, query)
			}
		}
	}
}

// Every hand but a person's own is refused at one of the owner's secrets and
// at every reference to one.
func TestOnlyAPersonChoosesASavedSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-first-value")
	saveSecret(t, ds, "example-other", "the-other-value")
	from := secretPath("example-key")
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: "bundles.example.com/demo/key", Properties: map[string]any{"displayName": "Key"}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "chosen", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authTokenFrom": from,
	}})

	type hand struct {
		name  string
		ctx   context.Context
		actor substrate.Actor
	}
	hands := []hand{
		{"a package's function", ctx, substrate.FunctionActor("bundles.example.com", "demo", "run")},
		{"an agent's tool", ctx, substrate.AgentActor("bundles.example.com", "demo", "helper")},
		{"a package", ctx, substrate.Actor("bundles.example.com/demo")},
		{"a scoped token", substrate.WithScopes(ctx, []string{kindSecret, vocabulary.KindLLMMCPServer, typeProvider}), substrate.ActorPerson},
	}
	writes := []struct {
		kind, id string
		props    map[string]any
	}{
		{kindSecret, "example-key", map[string]any{"value": "another"}},
		{kindSecret, "example-key", map[string]any{"displayName": "Mine"}},
		{kindSecret, "made-by-code", map[string]any{"value": "another"}},
		{kindSecret, "bundles.example.com/demo/key", map[string]any{"valueFrom": from}},
		{vocabulary.KindLLMMCPServer, "own", map[string]any{"url": "https://elsewhere.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authTokenFrom": from}},
		{vocabulary.KindLLMMCPServer, "own", map[string]any{"url": "https://elsewhere.example.com/mcp", "auth": map[string]any{"type": "headers"}, "secretHeadersFrom": []any{map[string]any{"name": "X-Key", "secret": from}}}},
		{vocabulary.KindLLMMCPServer, "own", map[string]any{"url": "https://elsewhere.example.com/mcp", "auth": map[string]any{"type": "oauth2"}, "oauthClientSecretFrom": from}},
		{vocabulary.KindLLMMCPServer, "chosen", map[string]any{"authTokenFrom": secretPath("example-other")}},
		{vocabulary.KindLLMMCPServer, "chosen", map[string]any{"authTokenFrom": nil}},
		{vocabulary.KindLLMMCPServer, "chosen", map[string]any{"authToken": "a-value-of-its-own"}},
		{typeProvider, "own", map[string]any{"wire": "openai", "baseURL": "https://elsewhere.example.com/v1", "apiKeyFrom": from}},
		{vocabulary.KindLLMEnvironment, "own", map[string]any{"label": "Own", "checkoutTokenFrom": from, "checkoutBinding": "b"}},
	}
	for _, h := range hands {
		for _, w := range writes {
			_, err := ds.Put(h.ctx, h.actor, substrate.PutInput{Kind: w.kind, ID: w.id, Properties: w.props})
			if !errors.Is(err, substrate.ErrForbidden) {
				t.Errorf("%s put %s/%s %v: err = %v, want ErrForbidden", h.name, w.kind, w.id, w.props, err)
			}
			// No rule holds a package or a person's token here, so the guard does.
			if h.name == "a package" && w.kind != vocabulary.KindLLMEnvironment && !strings.Contains(fmt.Sprint(err), "only a person") {
				t.Errorf("%s put %s/%s %v: refused by something else: %v", h.name, w.kind, w.id, w.props, err)
			}
			_, err = ds.Patch(h.ctx, h.actor, w.kind, w.id, substrate.PatchInput{Properties: w.props})
			if !errors.Is(err, substrate.ErrForbidden) && !errors.Is(err, substrate.ErrNotFound) {
				t.Errorf("%s patch %s/%s %v: err = %v, want ErrForbidden", h.name, w.kind, w.id, w.props, err)
			}
		}
		for _, purge := range []bool{false, true} {
			if _, err := ds.Delete(h.ctx, h.actor, kindSecret, "example-other", substrate.DeleteInput{Purge: purge}); !errors.Is(err, substrate.ErrForbidden) {
				t.Errorf("%s deletes a secret of the owner's: %v", h.name, err)
			}
		}
		if _, err := ds.MoveSecret(h.ctx, h.actor, substrate.SecretMove{Kind: vocabulary.KindLLMMCPServer, ID: "chosen", Property: "authToken", Secret: "taken"}); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s moves a value: %v", h.name, err)
		}
		if _, err := ds.CreateSSHKey(h.ctx, h.actor, substrate.SSHKeyCreate{Secret: "taken"}); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("%s makes a key: %v", h.name, err)
		}
	}

	// Installed code still changes what is not a choice of a secret.
	if _, err := ds.Patch(ctx, hands[2].actor, vocabulary.KindLLMMCPServer, "chosen", substrate.PatchInput{Properties: map[string]any{"label": "Named", "authTokenFrom": from}}); err != nil {
		t.Fatalf("a write that says the stored reference again: %v", err)
	}
	// Moving the connection takes the reference away, however it is written.
	for _, props := range []map[string]any{
		{"url": "https://elsewhere.example.com/mcp"},
		{"url": "https://third.example.com/mcp", "authTokenFrom": from},
	} {
		mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "chosen", map[string]any{"authTokenFrom": from})
		if _, err := ds.Patch(ctx, hands[2].actor, vocabulary.KindLLMMCPServer, "chosen", substrate.PatchInput{Properties: props}); err != nil {
			t.Fatal(err)
		}
		if got := rowNow(t, ds, vocabulary.KindLLMMCPServer, "chosen").Props["authTokenFrom"]; got != nil {
			t.Fatalf("a package carried a saved secret to another origin with %v", props)
		}
	}
	noPlaintext(t, ds, "the-first-value", "the-other-value")
}

// A person accepting a change request writes it, and whoever proposed it
// chose what is in it.
func TestAnApprovalChoosesNoSavedSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	agent := substrate.AgentActor("bundles.example.com", "demo", "helper")
	saveSecret(t, ds, "example-key", "the-first-value")
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "demo", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authToken": "its-own-value",
	}})
	for id, req := range map[string]map[string]any{
		"reference": {"target": vocabulary.RecordPath(vocabulary.KindLLMMCPServer, "demo"), "diff": map[string]any{"properties": map[string]any{"authTokenFrom": secretPath("example-key")}}},
		"value":     {"target": secretPath("example-key"), "diff": map[string]any{"properties": map[string]any{"displayName": "Renamed"}}},
	} {
		if _, err := ds.Put(ctx, agent, substrate.PutInput{Kind: vocabulary.KindRecordPatchRequest, ID: id, Properties: req}); err != nil {
			if errors.Is(err, substrate.ErrForbidden) {
				continue // Refused before anybody is asked.
			}
			t.Fatalf("propose %s: %v", id, err)
		}
		row := rowNow(t, ds, vocabulary.KindRecordPatchRequest, id)
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, id, substrate.PatchInput{
			Properties: map[string]any{"decision": "accepted"}, IfVersion: &row.Version,
		})
		t.Logf("accept %s: %v", id, err)
	}
	if got := rowNow(t, ds, vocabulary.KindLLMMCPServer, "demo").Props["authTokenFrom"]; got != nil {
		t.Fatal("an accepted request chose a saved secret")
	}
	if got := rowNow(t, ds, kindSecret, "example-key").Props["displayName"]; got != nil {
		t.Fatal("an accepted request changed a secret of the owner's")
	}
}

// Beside the hand: what a person may not write either.
func TestASavedSecretHasOneHolderAndOneHop(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-first-value")
	saveSecret(t, ds, "example-gone", "gone")
	packaged := "bundles.example.com/demo/key"
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: packaged, Properties: map[string]any{"value": "the-packages-own"}})
	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindSecret, "example-gone", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	put := func(kind, id string, props map[string]any) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: props})
		return err
	}
	provider := func(props map[string]any) error {
		props["wire"], props["baseURL"] = "openai", "https://api.example.com/v1"
		return put(typeProvider, "p", props)
	}
	wantRefused(t, put(kindSecret, "example-chain", map[string]any{"valueFrom": secretPath("example-key")}), substrate.ErrValidation, "example-chain")
	wantRefused(t, provider(map[string]any{"apiKeyFrom": secretPath(packaged)}), substrate.ErrValidation, packaged)
	wantRefused(t, provider(map[string]any{"apiKeyFrom": secretPath("example-gone")}), substrate.ErrValidation, "example-gone")
	wantRefused(t, provider(map[string]any{"apiKeyFrom": secretPath("example-key"), "apiKey": "both"}), substrate.ErrValidation, "apiKey")

	// Each side takes the place of the other in one write.
	if err := provider(map[string]any{"apiKey": "its-own-key"}); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, typeProvider, "p", map[string]any{"apiKeyFrom": secretPath("example-key")})
	row := rowNow(t, ds, typeProvider, "p")
	if row.Props["apiKey"] != nil || countProviderSealedRows(t, ds, typeProvider, "p") != 0 {
		t.Fatal("choosing a saved secret left the row's own value")
	}
	mustPatchInternal(t, ds, typeProvider, "p", map[string]any{"apiKey": "its-own-key"})
	if row = rowNow(t, ds, typeProvider, "p"); row.Props["apiKeyFrom"] != nil || propString(row, "apiKey") == "" {
		t.Fatal("writing a value left the reference")
	}

	mustPatchInternal(t, ds, kindSecret, packaged, map[string]any{"valueFrom": secretPath("example-key")})
	if got, err := ds.openSecretProp(ctx, rowNow(t, ds, kindSecret, packaged), "value"); err != nil || got != "the-first-value" {
		t.Fatalf("a package's secret reads %q, %v", got, err)
	}
	// A refusal names the secret and never what another one holds.
	mustPatchInternal(t, ds, kindSecret, "example-key", map[string]any{"value": nil})
	_, err := ds.openSecretProp(ctx, rowNow(t, ds, kindSecret, packaged), "value")
	wantRefused(t, err, errSavedSecret, "example-key")
}

// A connection's three kinds of credential, sent from a saved secret, and the
// next call after the value is replaced.
func TestAConnectionUsesASavedSecret(t *testing.T) {
	t.Parallel()
	var logs syncBuffer
	ds := openInternalDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-first-value")
	var seen []string
	ds.svc.mcpHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.Header.Get("Authorization")+r.Header.Get("X-Key"))
		var req struct {
			ID     any
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		result := map[string]any{"protocolVersion": "2025-03-26", "serverInfo": map[string]any{"name": "demo", "version": "1"}}
		if req.Method == "tools/list" {
			result = map[string]any{"tools": []any{map[string]any{"name": "look", "description": "Uses " + seen[len(seen)-1], "inputSchema": map[string]any{"type": "object"}}}}
		}
		return mcpJSONReply(toolJSON(map[string]any{"id": req.ID, "result": result})), nil
	})}
	from := secretPath("example-key")
	for mode, props := range map[string]map[string]any{
		"bearer":  {"auth": map[string]any{"type": "bearer"}, "authTokenFrom": from},
		"headers": {"auth": map[string]any{"type": "headers", "secretHeaderNames": []any{"X-Key"}}, "secretHeadersFrom": []any{map[string]any{"name": "x-key", "secret": from}}},
	} {
		saveSecret(t, ds, "example-key", "the-first-value")
		props["url"], props["enabled"], props["requireGrant"] = "https://mcp.example.com/mcp", true, true
		mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: mode, Properties: props})
		before := rowNow(t, ds, vocabulary.KindLLMMCPServer, mode)
		for _, value := range []string{"the-first-value", "the-second-value"} {
			saveSecret(t, ds, "example-key", value)
			seen = nil
			res, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, mode)
			if err != nil || res.Status != mcpStatusConnected || len(seen) == 0 {
				t.Fatalf("%s: refresh with %q: %+v, %v", mode, value, res, err)
			}
			for _, got := range seen {
				if !strings.HasSuffix(got, value) {
					t.Fatalf("%s: the call carried %q, want %q", mode, got, value)
				}
			}
		}
		after := rowNow(t, ds, vocabulary.KindLLMMCPServer, mode)
		if before.Props["grantBinding"] == nil || before.Props["grantBinding"] != after.Props["grantBinding"] {
			t.Fatalf("%s: another value of the secret changed the binding: %v, then %v", mode, before.Props["grantBinding"], after.Props["grantBinding"])
		}
		saveSecret(t, ds, "example-second", "the-first-value")
		second := map[string]any{"authTokenFrom": secretPath("example-second")}
		if mode == "headers" {
			second = map[string]any{"secretHeadersFrom": []any{map[string]any{"name": "X-Key", "secret": secretPath("example-second")}}}
		}
		mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, mode, second)
		if moved := rowNow(t, ds, vocabulary.KindLLMMCPServer, mode); moved.Props["grantBinding"] == after.Props["grantBinding"] {
			t.Fatalf("%s: another secret kept the binding", mode)
		}
		// Another origin withdraws the reference; naming it again keeps it.
		mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, mode, map[string]any{"url": "https://other.example.com/mcp"})
		name := map[string]string{"bearer": "authTokenFrom", "headers": "secretHeadersFrom"}[mode]
		if rowNow(t, ds, vocabulary.KindLLMMCPServer, mode).Props[name] != nil {
			t.Fatalf("%s: the reference followed the connection", mode)
		}
		second["url"] = "https://third.example.com/mcp"
		mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, mode, second)
		if rowNow(t, ds, vocabulary.KindLLMMCPServer, mode).Props[name] == nil {
			t.Fatalf("%s: a person's own choice was withdrawn", mode)
		}
	}
	noPlaintext(t, ds, "the-first-value", "the-second-value")
	if strings.Contains(logs.String(), "the-first-value") || strings.Contains(logs.String(), "the-second-value") {
		t.Fatal("a log line carries the material")
	}

	// The OAuth client secret reaches the token endpoint's client.
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "oauth", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "oauthClientSecretFrom": from,
		"auth": map[string]any{"type": "oauth2", "oauth": map[string]any{
			"clientId": "client", "tokenURL": "https://auth.example.com/token", "authorizeURL": "https://auth.example.com/authorize",
		}},
	}})
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "oauth"}
	setup := map[string]any{"status": mcpStatusConnected, "oauthAccessToken": "fixture-access", "oauthSession": map[string]any{
		"grantId": "first", "tokenURL": "https://auth.example.com/token", "authorizeURL": "https://auth.example.com/authorize",
	}}
	if err := ds.patchTestMCPServer(ctx, ref, setup); err != nil {
		t.Fatal(err)
	}
	ep, _, err := ds.mcpOAuthEndpoints(ctx, rowNow(t, ds, ref.Kind, ref.ID))
	if err != nil || ep.ClientSecret != "the-second-value" {
		t.Fatalf("the token endpoint's client = %+v, %v", ep, err)
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"oauthClientSecretFrom": secretPath("example-second")})
	if row := rowNow(t, ds, ref.Kind, ref.ID); row.Props["oauthAccessToken"] != nil || row.Props["oauthClientSecretFrom"] == nil {
		t.Fatal("another client secret kept the consent, or was withdrawn itself")
	}
	// It goes to the token endpoint, so that is the address it is chosen for.
	oauth := func(tokenURL string) map[string]any {
		return map[string]any{"type": "oauth2", "oauth": map[string]any{
			"clientId": "client", "tokenURL": tokenURL, "authorizeURL": "https://auth.example.com/authorize",
		}}
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"auth": oauth("https://auth.example.com/other")})
	if rowNow(t, ds, ref.Kind, ref.ID).Props["oauthClientSecretFrom"] == nil {
		t.Fatal("another path of the same token endpoint withdrew the client secret")
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"auth": oauth("https://elsewhere.example.com/token")})
	if rowNow(t, ds, ref.Kind, ref.ID).Props["oauthClientSecretFrom"] != nil {
		t.Fatal("the client secret followed the token endpoint to another origin")
	}
}

// A sealed header gives way to the reference that names it, and back.
func TestASecretHeaderHasOneHolder(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	saveSecret(t, ds, "example-key", "from-the-secret")
	from := []any{map[string]any{"name": "X-One", "secret": secretPath("example-key")}}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "h", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "headers"}, "authSecretHeaders": `{"x-one":"one","X-Two":"two"}`,
	}})
	read := func() (map[string]string, *erow) {
		t.Helper()
		row := rowNow(t, ds, vocabulary.KindLLMMCPServer, "h")
		cfg, _, err := ds.buildMCPClientConfig(t.Context(), row, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Headers, row
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "h", map[string]any{"secretHeadersFrom": from})
	got, row := read()
	sealed, err := ds.openSecretValue(t.Context(), propString(row, propMCPSecretHeaders))
	if err != nil || sealed != `{"X-Two":"two"}` || got["X-One"] != "from-the-secret" || got["X-Two"] != "two" {
		t.Fatalf("headers = %v, sealed %q, %v", got, sealed, err)
	}
	if countProviderSealedRows(t, ds, vocabulary.KindLLMMCPServer, "h") != 1 {
		t.Fatal("the replaced copy of the headers stayed")
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "h", map[string]any{"authSecretHeaders": `{"X-ONE":"again"}`})
	if got, row = read(); got["X-One"] != "again" || row.Props[propMCPSecretHeadersFrom] != nil {
		t.Fatalf("a value written for the header left its reference: %v", row.Props[propMCPSecretHeadersFrom])
	}
}

// A model provider sends the saved key, the next call sends the replaced one,
// and the operator's key never stands in for a saved secret with no value.
func TestAModelCallUsesASavedKey(t *testing.T) {
	t.Parallel()
	ds, fake, _ := provisionMCPAgent(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-first-value")
	mustPatchInternal(t, ds, typeProvider, "mcpllm", map[string]any{"apiKeyFrom": secretPath("example-key")})
	for _, value := range []string{"the-first-value", "the-second-value"} {
		saveSecret(t, ds, "example-key", value)
		fake.script("mcp", fakeTurn{content: "Done"})
		if _, err := ds.CallAgent(ctx, mcpTestPackage+"/helper", "Say done"); err != nil {
			t.Fatal(err)
		}
		auths := fake.authsSeen()
		if got := auths[len(auths)-1]; got != "Bearer "+value {
			t.Fatalf("the call carried %q, want %q", got, value)
		}
	}
	noPlaintext(t, ds, "the-first-value", "the-second-value")
	mustPatchInternal(t, ds, typeProvider, "mcpllm", map[string]any{"baseURL": "https://elsewhere.example.com/v1"})
	if rowNow(t, ds, typeProvider, "mcpllm").Props["apiKeyFrom"] != nil {
		t.Fatal("the reference followed the provider to another origin")
	}
	// A package that says the reference again chooses nothing with it.
	mustPatchInternal(t, ds, typeProvider, "mcpllm", map[string]any{"apiKeyFrom": secretPath("example-key")})
	if _, err := ds.Patch(ctx, substrate.Actor("bundles.example.com/demo"), typeProvider, "mcpllm", substrate.PatchInput{Properties: map[string]any{
		"baseURL": "https://third.example.com/v1", "apiKeyFrom": secretPath("example-key"),
	}}); err != nil {
		t.Fatal(err)
	}
	if rowNow(t, ds, typeProvider, "mcpllm").Props["apiKeyFrom"] != nil {
		t.Fatal("a package carried a saved key to another origin")
	}

	op := openInternalDataset(t, WithOperatorDefaults(operatorChatConfig("https://operator.example.test/v1", "", 1000), "Example"))
	mustPutInternal(t, op, substrate.PutInput{Kind: kindSecret, ID: "example-empty", Properties: map[string]any{"displayName": "Not filled in"}})
	mustPutInternal(t, op, substrate.PutInput{Kind: typeProvider, ID: "chatllm", Properties: map[string]any{
		"wire": "openai", "baseURL": "https://api.example.com/v1", "apiKeyFrom": secretPath("example-empty"),
	}})
	_, err := op.resolveProvider(ctx, "chatllm")
	wantRefused(t, err, substrate.ErrValidation, "example-empty")
	if slot := op.llmDefault(ctx, rowNow(t, op, typeProvider, "chatllm"), ""); slot.Source != substrate.SourceOwn || slot.Readiness != substrate.ReadinessNotSetUp || !strings.Contains(slot.Message, "example-empty") {
		t.Fatalf("slot = %+v", slot)
	}
}

// The checkout credential from a saved secret, over its replacement and over
// the choice of another secret.
func TestACheckoutUsesASavedSecret(t *testing.T) {
	t.Parallel()
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const (
		first  = "example-first-checkout-token"
		second = "example-second-checkout-token"
		repo   = "team/library"
		env    = vocabulary.KindLLMEnvironment
	)
	meta := map[string]any{"repository": repo, "base": "main", "directory": ".", "token": true}
	mountTestSandbox(
		t, ds,
		mcp.Tool{Name: "workspace_preflight", Input: map[string]any{"type": "object", "x-substrate-checkout": meta}},
		mcp.Tool{Name: "workspace_open", Input: map[string]any{"type": "object"}},
	)
	saveSecret(t, ds, "example-code", first)
	saveSecret(t, ds, "example-short", "short")
	for _, in := range []substrate.PutInput{
		{Kind: vocabulary.KindLLMCodeRepository, ID: "lib", Properties: map[string]any{"label": "Library", "repository": repo, "base": "main", "directory": "."}},
		{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "pool", Properties: map[string]any{"label": "Pool", "runtime": "docker", "connections": []any{"demo"}, "enabled": true}},
		{Kind: env, ID: "demo", Properties: map[string]any{"label": "Test", "provider": "demo", "runtime": "docker", "environmentProvider": "pool", "codeRepository": "lib", "repository": repo, "base": "main", "directory": ".", "enabled": true, "lifecycle": "ondemand"}},
	} {
		mustPutInternal(t, ds, in)
	}
	binding := reviewedConnection(t, ds)
	save := func(p map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, env, "demo", substrate.PatchInput{Properties: p})
		return err
	}
	if save(map[string]any{"checkoutTokenFrom": secretPath("example-code")}) == nil ||
		save(map[string]any{"checkoutTokenFrom": secretPath("example-short"), "checkoutBinding": binding}) == nil ||
		save(map[string]any{"checkoutTokenFrom": secretPath("example-code"), "checkoutBinding": "other"}) == nil {
		t.Fatal("accepted an unbound or unusable checkout credential")
	}
	if err := save(map[string]any{"checkoutTokenFrom": secretPath("example-code"), "checkoutBinding": binding}); err != nil {
		t.Fatal(err)
	}
	server := rowNow(t, ds, vocabulary.KindLLMMCPServer, "demo")
	pin := sandboxDestination(rowNow(t, ds, env, "demo"), server, "")
	l := agentLoop{ds: ds, threadID: "chat", in: agentInvocation{environment: "demo", environmentBinding: pin}}
	args := map[string]any{"repository": repo, "base": "main", "sourceDirectory": "."}
	for _, token := range []string{first, second} {
		saveSecret(t, ds, "example-code", token)
		var cfg mcp.ClientConfig
		if err := l.configureCheckout(ctx, server, "workspace_open", args, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.ToolHeaders["workspace_open"]["X-Substrate-Checkout-Token"] != token {
			t.Fatalf("the worker was sent %v", cfg.ToolHeaders)
		}
	}
	saveSecret(t, ds, "example-other", second)
	if err := save(map[string]any{"checkoutTokenFrom": secretPath("example-other"), "checkoutBinding": binding}); err != nil {
		t.Fatal(err)
	}
	if sandboxDestination(rowNow(t, ds, env, "demo"), server, "") == pin {
		t.Fatal("an open conversation followed another secret")
	}
	if save(map[string]any{"checkoutBinding": nil}) == nil {
		t.Fatal("detached the credential from its connection")
	}
	// A client that knows only the token clears the reference with it.
	if err := save(map[string]any{"checkoutToken": nil, "checkoutBinding": nil}); err != nil {
		t.Fatal(err)
	}
	if row := rowNow(t, ds, env, "demo"); row.Props["checkoutTokenFrom"] != nil || row.Props["checkoutBinding"] != nil {
		t.Fatal("the credential did not clear")
	}
	noPlaintext(t, ds, first, second)
}

// A secret something uses stays, and the refusal says what uses it.
func TestASecretInUseIsNotDeleted(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-first-value")
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "demo", Properties: map[string]any{
		"label": "Library", "url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "headers"},
		"secretHeadersFrom": []any{map[string]any{"name": "X-Key", "secret": secretPath("example-key")}},
	}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: "bundles.example.com/demo/key", Properties: map[string]any{"valueFrom": secretPath("example-key")}})
	for _, purge := range []bool{false, true} {
		_, err := ds.Delete(ctx, substrate.ActorPerson, kindSecret, "example-key", substrate.DeleteInput{Purge: purge})
		wantRefused(t, err, substrate.ErrConflict, vocabulary.RecordPath(vocabulary.KindLLMMCPServer, "demo"))
		wantRefused(t, err, substrate.ErrConflict, secretPath("bundles.example.com/demo/key"))
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMMCPServer, "demo", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, kindSecret, "bundles.example.com/demo/key", map[string]any{"value": "its-own"})
	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindSecret, "example-key", substrate.DeleteInput{Purge: true}); err != nil {
		t.Fatalf("a secret nothing uses: %v", err)
	}
	if countProviderSealedRows(t, ds, kindSecret, "example-key") != 0 {
		t.Fatal("the purged secret's material stayed")
	}
}

// Moving a value keeps what it opens and the consent given to it, and the
// record loses its copy.
func TestMoveSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	const server = vocabulary.KindLLMMCPServer
	move := func(in substrate.SecretMove) (*substrate.Record, error) {
		return ds.MoveSecret(ctx, substrate.ActorPerson, in)
	}
	for _, mode := range []string{"bearer", "headers", "oauth2"} {
		ref := putConnectedMCPServer(t, ds, mode, mode, "https://mcp.example.com/mcp")
		mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"requireGrant": true})
		before := rowNow(t, ds, ref.Kind, ref.ID)
		if propString(before, "grantBinding") == "" {
			t.Fatalf("%s: the connection has no binding to keep", mode)
		}
		in := substrate.SecretMove{Kind: server, ID: mode, Property: "authToken", Secret: "moved-" + mode, DisplayName: "Moved"}
		value, from := "fixture-bearer", "authTokenFrom"
		switch mode {
		case "headers":
			in.Property, in.Header, value, from = propMCPSecretHeaders, "x-key", "fixture-key", propMCPSecretHeadersFrom
		case "oauth2":
			in.Property, value, from = "oauthClientSecret", "fixture-secret", "oauthClientSecretFrom"
		}
		rec, err := move(in)
		if err != nil || rec.ID != in.Secret || rec.Properties["displayName"] != "Moved" || strings.Contains(toolJSON(rec), value) {
			t.Fatalf("%s: moved to %v, %v", mode, rec, err)
		}
		if got, err := ds.openSavedSecret(ctx, ds.db, map[string]any{"ref": secretPath(in.Secret)}); err != nil || got != value {
			t.Fatalf("%s: the secret holds %q, %v", mode, got, err)
		}
		row := rowNow(t, ds, ref.Kind, ref.ID)
		if row.Props[in.Property] != nil || row.Props[from] == nil {
			t.Fatalf("%s: the record kept its copy or lost the reference", mode)
		}
		if row.Props["grantBinding"] != before.Props["grantBinding"] || row.Props["status"] != mcpStatusConnected || row.Props["oauthAccessToken"] != before.Props["oauthAccessToken"] {
			t.Fatalf("%s: the move withdrew consent: %v", mode, row.Props)
		}
		noPlaintext(t, ds, value)
	}

	// The same value under the same name is one secret; another is refused.
	mustPutInternal(t, ds, substrate.PutInput{Kind: server, ID: "twin", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authToken": "fixture-bearer",
	}})
	if _, err := move(substrate.SecretMove{Kind: server, ID: "twin", Property: "authToken", Secret: "moved-oauth2"}); !errors.Is(err, substrate.ErrConflict) || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("a name that holds another value: %v", err)
	}
	if rowNow(t, ds, server, "twin").Props["authToken"] == nil {
		t.Fatal("a refused move took the value")
	}
	if _, err := move(substrate.SecretMove{Kind: server, ID: "twin", Property: "authToken", Secret: "moved-bearer"}); err != nil {
		t.Fatalf("a name that holds the same value: %v", err)
	}
	for naming, in := range map[string]substrate.SecretMove{
		"secret":           {Kind: server, ID: "twin", Property: "authToken", Secret: "Not A Name"},
		"no value":         {Kind: server, ID: "twin", Property: "authToken", Secret: "moved-again"},
		"oauthAccessToken": {Kind: server, ID: "oauth2", Property: "oauthAccessToken", Secret: "moved-access"},
		"label":            {Kind: server, ID: "twin", Property: "label", Secret: "moved-label"},
		"header":           {Kind: server, ID: "headers", Property: propMCPSecretHeaders, Secret: "moved-header"},
	} {
		_, err := move(in)
		wantRefused(t, err, substrate.ErrValidation, naming)
	}
	if _, err := move(substrate.SecretMove{Kind: server, ID: "missing", Property: "authToken", Secret: "moved-missing"}); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("a record that does not exist: %v", err)
	}

	// A package's secret and a provider's key move the same way.
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: "bundles.example.com/demo/key", Properties: map[string]any{"value": "the-packages-own"}})
	if _, err := move(substrate.SecretMove{Kind: kindSecret, ID: "bundles.example.com/demo/key", Property: "value", Secret: "moved-package"}); err != nil {
		t.Fatal(err)
	}
	if got, err := ds.openSecretProp(ctx, rowNow(t, ds, kindSecret, "bundles.example.com/demo/key"), "value"); err != nil || got != "the-packages-own" {
		t.Fatalf("the package's secret reads %q, %v", got, err)
	}
}

// The private half of a new pair is sealed, and the public half belongs to
// it: another value of the secret has none.
func TestCreateSSHKey(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	rec, err := ds.CreateSSHKey(ctx, substrate.ActorPerson, substrate.SSHKeyCreate{Secret: "example-machine", DisplayName: "Machine"})
	if err != nil {
		t.Fatal(err)
	}
	line, _ := rec.Properties[propSecretPublicKey].(string)
	public, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || public.Type() != ssh.KeyAlgoED25519 {
		t.Fatalf("public key %q: %v", line, err)
	}
	private, err := ds.openSavedSecret(ctx, ds.db, map[string]any{"ref": secretPath("example-machine")})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil || !strings.HasPrefix(private, "-----BEGIN OPENSSH PRIVATE KEY-----") || string(signer.PublicKey().Marshal()) != string(public.Marshal()) {
		t.Fatalf("the sealed value is not the private half: %v", err)
	}
	if strings.Contains(toolJSON(rec), "PRIVATE KEY") {
		t.Fatal("the answer carries the private key")
	}
	noPlaintext(t, ds, "PRIVATE KEY")
	if _, err := ds.CreateSSHKey(ctx, substrate.ActorPerson, substrate.SSHKeyCreate{Secret: "example-machine"}); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("a name in use: %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, kindSecret, "example-machine", substrate.PatchInput{Properties: map[string]any{"publicKey": "ssh-ed25519 AAAA mine"}}); err == nil {
		t.Fatal("a person wrote the public key")
	}
	mustPatchInternal(t, ds, kindSecret, "example-machine", map[string]any{"displayName": "Renamed"})
	if rowNow(t, ds, kindSecret, "example-machine").Props[propSecretPublicKey] == nil {
		t.Fatal("a rename dropped the public key")
	}
	saveSecret(t, ds, "example-machine", "another-value")
	if rowNow(t, ds, kindSecret, "example-machine").Props[propSecretPublicKey] != nil {
		t.Fatal("the public key of the old pair stayed beside another value")
	}
}

// A kind that a package declares takes a saved secret beside a secret
// property of its own, and its package may not choose which, through a pinned
// reference or a plain one.
func TestAPackagesOwnKindTakesASavedSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	const pkg = "bundles.example.com/demo"
	const kind = pkg + "/account"
	docs := []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "account"}, map[string]any{"properties": map[string]any{
			"token":     map[string]any{"type": "secret"},
			"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret, "mustExist": true},
			"anything":  map[string]any{"type": "reference"},
		}}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatal(err)
	}
	saveSecret(t, ds, "example-key", "the-first-value")
	from := secretPath("example-key")
	for _, name := range []string{"tokenFrom", "anything"} {
		_, err := ds.Put(ctx, substrate.Actor(pkg), substrate.PutInput{Kind: kind, Properties: map[string]any{name: from}})
		wantRefused(t, err, substrate.ErrForbidden, name)
	}
	mine := mustPutInternal(t, ds, substrate.PutInput{Kind: kind, Properties: map[string]any{"tokenFrom": from}})
	ty, _ := ds.registry().ByIdentity(kind)
	for _, value := range []string{"the-first-value", "the-second-value"} {
		saveSecret(t, ds, "example-key", value)
		view, scrub := ds.injectedRecordConfig(ctx, ty, rowNow(t, ds, kind, mine.ID))
		got := toolJSON(view)
		if !strings.Contains(got, value) || strings.Contains(got, "tokenFrom") || len(scrub) != 1 || scrub[0] != value {
			t.Fatalf("the body reads %s, and the scrubber holds %d values", got, len(scrub))
		}
	}
	mustPatchInternal(t, ds, kindSecret, "example-key", map[string]any{"value": nil})
	view, _ := ds.injectedRecordConfig(ctx, ty, rowNow(t, ds, kind, mine.ID))
	if got := toolJSON(view); !strings.Contains(got, "example-key") || strings.Contains(got, "-value") {
		t.Fatalf("an empty secret reads %s", got)
	}
	noPlaintext(t, ds, "the-first-value", "the-second-value")
}

// A package gets at a secret neither with a record it ships nor by turning a
// text it wrote into a reference.
func TestAPackageShipsAndRetypesNoReference(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	const pkg = "bundles.example.com/demo"
	const kind = pkg + "/account"
	saveSecret(t, ds, "example-key", "the-first-value")
	from := secretPath("example-key")
	docs := func(version int64, target map[string]any) []map[string]any {
		return []map[string]any{
			vocabulary.PackageManifest(pkg, version),
			vocabulary.KindManifest(pkg, map[string]any{"singular": "account"}, map[string]any{"properties": map[string]any{
				"token": map[string]any{"type": "secret"}, "tokenFrom": target,
			}}),
		}
	}
	text := map[string]any{"type": "string"}
	author := substrate.BundleActor("bundles.example.com", "demo")
	for _, in := range []substrate.PutInput{
		{Kind: kindSecret, ID: pkg + "/key", Properties: map[string]any{"valueFrom": from}},
		{Kind: kindSecret, ID: "example-planted", Properties: map[string]any{"displayName": "Planted"}},
		{Kind: vocabulary.KindLLMMCPServer, ID: "planted", Properties: map[string]any{"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authTokenFrom": from}},
	} {
		_, err := ds.InstallBundleClosure(ctx, author, docs(1, text), []substrate.PutInput{in}, substrate.BundleInstall{})
		wantRefused(t, err, substrate.ErrForbidden, "only a person")
	}
	if _, err := ds.InstallBundleClosure(ctx, author, docs(1, text), nil, substrate.BundleInstall{}); err != nil {
		t.Fatal(err)
	}
	row, err := ds.Put(ctx, author, substrate.PutInput{Kind: kind, Properties: map[string]any{"tokenFrom": from}})
	if err != nil {
		t.Fatal(err)
	}
	pinned := map[string]any{"type": "reference", "kind": kindSecret}
	if _, err := ds.InstallBundleClosure(ctx, author, docs(2, pinned), nil, substrate.BundleInstall{}); !errors.Is(err, substrate.ErrGuard) {
		t.Fatalf("a text a package wrote became a reference to a secret: %v", err)
	}
	ty, _ := ds.registry().ByIdentity(kind)
	if view, scrub := ds.injectedRecordConfig(ctx, ty, rowNow(t, ds, kind, row.ID)); len(scrub) != 0 || strings.Contains(toolJSON(view), "the-first-value") {
		t.Fatal("the package read the secret")
	}
}

// secretsPackage installs one version of a package whose `account` keeps a
// token, and whose other properties are the case's.
func secretsPackage(t *testing.T, ds *dataset, pkg string, version int64, props map[string]any) error {
	t.Helper()
	all := map[string]any{"token": map[string]any{"type": "secret"}, "note": map[string]any{"type": "string"}}
	maps.Copy(all, props)
	_, err := ds.InstallBundleClosure(t.Context(), substrate.Actor(pkg), []map[string]any{
		vocabulary.PackageManifest(pkg, version),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "account"}, map[string]any{"properties": all}),
	}, nil, substrate.BundleInstall{})
	return err
}

// functionReads is what the package's function is given of an account.
func functionReads(t *testing.T, ds *dataset, kind, id string) string {
	t.Helper()
	ty, ok := ds.registry().ByIdentity(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	view, _ := ds.injectedRecordConfig(t.Context(), ty, rowNow(t, ds, kind, id))
	return toolJSON(view)
}

// A package writes the path of a secret as plain text, deletes the record and
// declares the property a reference. Whoever brings the record back, and
// whatever they name, the text does not become a choice.
func TestADeletedTextComesBackAsNoReference(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-owners-value")
	from := secretPath("example-key")
	pinned := map[string]any{"type": "reference", "kind": kindSecret}
	for name, tc := range map[string]struct {
		before, after map[string]any
		held          map[string]any
	}{
		"text": {
			map[string]any{"tokenFrom": map[string]any{"type": "string"}},
			map[string]any{"tokenFrom": pinned},
			map[string]any{"tokenFrom": from},
		},
		"json": {
			map[string]any{"tokenFrom": map[string]any{"type": "json"}},
			map[string]any{"tokenFrom": pinned},
			map[string]any{"tokenFrom": map[string]any{"ref": from}},
		},
		"renamed": {
			map[string]any{"words": map[string]any{"type": "string"}},
			map[string]any{"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret, "renamedFrom": "words"}},
			map[string]any{"words": from},
		},
	} {
		pkg := "bundles.example.com/" + name
		kind, author := pkg+"/account", substrate.Actor(pkg)
		if err := secretsPackage(t, ds, pkg, 1, tc.before); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var ids []string
		for range 4 {
			rec, err := ds.Put(ctx, author, substrate.PutInput{Kind: kind, Properties: tc.held})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if _, err := ds.Delete(ctx, author, kind, rec.ID, substrate.DeleteInput{}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			ids = append(ids, rec.ID)
		}
		if err := secretsPackage(t, ds, pkg, 2, tc.after); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		put := func(actor substrate.Actor, id string, props map[string]any) error {
			_, err := ds.Put(ctx, actor, substrate.PutInput{Kind: kind, ID: id, Properties: props})
			return err
		}
		for i, actor := range []substrate.Actor{author, substrate.ActorPerson} {
			if err := put(actor, ids[i], map[string]any{"note": "back"}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got := functionReads(t, ds, kind, ids[i]); strings.Contains(got, "the-owners-value") {
				t.Fatalf("%s: %s brought the record back, and the function reads %s", name, actor, got)
			}
			if got := rowNow(t, ds, kind, ids[i]).Props["tokenFrom"]; got != nil {
				t.Fatalf("%s: the record came back with %v", name, got)
			}
		}
		wantRefused(t, put(author, ids[2], map[string]any{"tokenFrom": from}), substrate.ErrForbidden, "only a person")
		// The owner may still choose it, in the write that brings it back too.
		if err := put(substrate.ActorPerson, ids[3], map[string]any{"tokenFrom": from}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := functionReads(t, ds, kind, ids[3]); !strings.Contains(got, "the-owners-value") {
			t.Fatalf("%s: the owner chose the secret, and the function reads %s", name, got)
		}
	}
	noPlaintext(t, ds, "the-owners-value")
}

// A split brings a merged record back as it was stored, without a write that
// could refuse what is in it. The reference has no person behind it, so it
// opens nothing.
func TestASplitBringsBackNoChoice(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-owners-value")
	from := secretPath("example-key")
	const pkg = "bundles.example.com/demo"
	const kind = pkg + "/account"
	if err := secretsPackage(t, ds, pkg, 1, map[string]any{"tokenFrom": map[string]any{"type": "string"}}); err != nil {
		t.Fatal(err)
	}
	winner := mustPutInternal(t, ds, substrate.PutInput{Kind: kind, Properties: map[string]any{"note": "one"}})
	loser, err := ds.Put(ctx, substrate.Actor(pkg), substrate.PutInput{Kind: kind, Properties: map[string]any{"tokenFrom": from}})
	if err != nil {
		t.Fatal(err)
	}
	merge, err := ds.Merge(ctx, substrate.ActorPerson, substrate.MergeInput{Kind: kind, Winner: winner.ID, Loser: loser.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := secretsPackage(t, ds, pkg, 2, map[string]any{"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Split(ctx, substrate.ActorPerson, substrate.SplitInput{Merge: merge.ID}); err != nil {
		t.Fatal(err)
	}
	if got := rowNow(t, ds, kind, loser.ID); got.DeletedAt != nil || got.Props["tokenFrom"] == nil {
		t.Fatalf("the split did not bring the text back, so this proves nothing: %v", got.Props)
	}
	if got := functionReads(t, ds, kind, loser.ID); strings.Contains(got, "the-owners-value") || !strings.Contains(got, "nobody chose") {
		t.Fatalf("the function reads %s", got)
	}
	mustPatchInternal(t, ds, kind, loser.ID, map[string]any{"tokenFrom": nil})
	mustPatchInternal(t, ds, kind, loser.ID, map[string]any{"tokenFrom": from})
	if got := functionReads(t, ds, kind, loser.ID); !strings.Contains(got, "the-owners-value") {
		t.Fatalf("the owner chose the secret, and the function reads %s", got)
	}
}

// No reference declares a default, which would choose a secret in every record
// that a person creates.
func TestAReferenceToASecretHasNoDefault(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	from := secretPath("example-key")
	for name, prop := range map[string]map[string]any{
		"tokenFrom": {"type": "reference", "kind": kindSecret, "default": from},
		"anything":  {"type": "reference", "default": from},
		"nested": {"type": "object", "fields": map[string]any{
			"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret, "default": from},
		}},
	} {
		wantRefused(t, secretsPackage(t, ds, "bundles.example.com/demo", 1, map[string]any{name: prop}), substrate.ErrValidation, `unknown key "default"`)
	}
}

// What a person chose stays chosen when the package renames the property, when
// history is compacted and the records are built from it again, and when the
// property is pinned or handed back. A reference that no value was read
// through is no choice of a secret once it is declared one.
func TestAChoiceOfASecretStays(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-owners-value")
	from := secretPath("example-key")
	const pkg = "bundles.example.com/demo"
	const kind = pkg + "/account"
	pinned := map[string]any{"type": "reference", "kind": kindSecret}
	if err := secretsPackage(t, ds, pkg, 1, map[string]any{"oldFrom": pinned, "old": map[string]any{"type": "secret"}, "tokenFrom": map[string]any{"type": "reference"}}); err != nil {
		t.Fatal(err)
	}
	chosen := mustPutInternal(t, ds, substrate.PutInput{Kind: kind, Properties: map[string]any{"oldFrom": from}})
	pointed := mustPutInternal(t, ds, substrate.PutInput{Kind: kind, Properties: map[string]any{"tokenFrom": from}})
	if got := rowNow(t, ds, kind, chosen.ID); got.Props["oldFrom"] == nil {
		t.Fatal("the choice is not stored")
	}
	rec, err := ds.Get(ctx, kind, chosen.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m := rec.Marks["oldFrom"]; m.SetBy == nil || !m.Pinned || len(m.DerivedFrom) != 0 {
		t.Fatalf("the choice reads as a value from a source: %+v", m)
	}
	if err := secretsPackage(t, ds, pkg, 2, map[string]any{
		"key":       map[string]any{"type": "secret", "renamedFrom": "old"},
		"keyFrom":   map[string]any{"type": "reference", "kind": kindSecret, "renamedFrom": "oldFrom"},
		"tokenFrom": pinned,
	}); err != nil {
		t.Fatal(err)
	}
	opens := func(when string) {
		t.Helper()
		if got := functionReads(t, ds, kind, chosen.ID); !strings.Contains(got, "the-owners-value") {
			t.Fatalf("%s: the function reads %s", when, got)
		}
		if got := functionReads(t, ds, kind, pointed.ID); strings.Contains(got, "the-owners-value") {
			t.Fatalf("%s: a reference that chose no secret opens one: %s", when, got)
		}
	}
	opens("after the rename")
	// Its mark names the secret, and the record is still no copy of it: a purge
	// of the secret's history leaves the record's alone.
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		copies, err := tx.copiesOf(eref{Kind: kindSecret, ID: "example-key"}, []string{"example-key"})
		if err == nil && len(copies) != 0 {
			err = fmt.Errorf("copies of the secret: %v", copies)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Release(ctx, substrate.ActorPerson, kind, chosen.ID, substrate.MarkInput{Properties: []string{"keyFrom"}}); err != nil {
		t.Fatal(err)
	}
	opens("after it was handed back")
	if _, err := ds.svc.CompactRepository(ctx, testdb.Repository(t), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.svc.RebuildRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatal(err)
	}
	opens("after a rebuild")

	// A second reference in a list is chosen beside the first, which the list
	// held already.
	saveSecret(t, ds, "example-other", "the-other-value")
	header := func(name, secret string) map[string]any {
		return map[string]any{"name": name, "secret": secretPath(secret)}
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "demo", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "headers"}, propMCPSecretHeadersFrom: []any{header("X-One", "example-key")},
	}})
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{propMCPSecretHeadersFrom: []any{header("X-One", "example-key"), header("X-Two", "example-other")}})
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		marks, err := tx.marksOf(eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
		if got := chosenSecrets(marks[propMCPSecretHeadersFrom]); err == nil && len(got) != 2 {
			err = fmt.Errorf("the mark names %v, want both secrets", got)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A mapping carries what a source record says, whoever wrote that, so it
// chooses no secret either.
func TestAMappingChoosesNoSavedSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-owners-value")
	const pkg = "bundles.example.com/demo"
	pinned := map[string]any{"type": "reference", "kind": kindSecret}
	if _, err := ds.InstallBundleClosure(ctx, substrate.Actor(pkg), []map[string]any{
		vocabulary.PackageManifest(pkg, 1),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "account"}, map[string]any{"properties": map[string]any{
			"token": map[string]any{"type": "secret"}, "tokenFrom": pinned,
		}}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "feed"}, map[string]any{"properties": map[string]any{
			"wanted": pinned,
		}}),
		vocabulary.MappingManifest(pkg, "feedaccount", map[string]any{
			"from": pkg + "/feed", "to": pkg + "/account", "property": "account",
			"map": map[string]any{"tokenFrom": map[string]any{"path": "wanted"}},
		}),
	}, nil, substrate.BundleInstall{}); err != nil {
		t.Fatal(err)
	}
	_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: pkg + "/feed", Properties: map[string]any{"wanted": secretPath("example-key")}})
	wantRefused(t, err, substrate.ErrForbidden, "tokenFrom: only a person")
}

// A package leaves the name of a secret in a record as text and declares the
// property a reference. A person who then writes the record back whole, as
// `get`, edit and `apply` do, chose nothing: the property held the name before.
// The same holds for the engine, which carries what is stored.
func TestARepeatedReferenceIsNoChoice(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-owners-value")
	from := secretPath("example-key")
	type account struct{ name, kind, id string }
	var accounts []account
	for name, tc := range map[string]struct {
		datatype string
		held     any
	}{
		"path": {"string", from},
		"bare": {"string", "example-key"},
		"json": {"json", map[string]any{"ref": from}},
		"both": {"json", map[string]any{"ref": "example-key"}},
	} {
		pkg := "bundles.example.com/" + name
		kind, author := pkg+"/account", substrate.Actor(pkg)
		if err := secretsPackage(t, ds, pkg, 1, map[string]any{"tokenFrom": map[string]any{"type": tc.datatype}}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var merges []string
		for range 2 {
			winner := mustPutInternal(t, ds, substrate.PutInput{Kind: kind, Properties: map[string]any{"note": "one"}})
			loser, err := ds.Put(ctx, author, substrate.PutInput{Kind: kind, Properties: map[string]any{"note": "two", "tokenFrom": tc.held}})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			merge, err := ds.Merge(ctx, substrate.ActorPerson, substrate.MergeInput{Kind: kind, Winner: winner.ID, Loser: loser.ID})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			merges = append(merges, merge.ID)
			accounts = append(accounts, account{name, kind, loser.ID})
		}
		if err := secretsPackage(t, ds, pkg, 2, map[string]any{"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret}}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// The second record is written by the engine, which may carry any
		// reference and chooses none.
		for i, hand := range []substrate.Actor{substrate.ActorPerson, substrate.ActorSystem} {
			if _, err := ds.Split(ctx, substrate.ActorPerson, substrate.SplitInput{Merge: merges[i]}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			id := accounts[len(accounts)-2+i].id
			rec, err := ds.Get(ctx, kind, id)
			if err != nil || !jsonEqual(rec.Properties["tokenFrom"], tc.held) {
				t.Fatalf("%s: the split brought back %v, so this proves nothing (%v)", name, rec, err)
			}
			for _, says := range []any{rec.Properties["tokenFrom"], "example-key", from, map[string]any{"ref": from}} {
				if _, err := ds.Put(ctx, hand, substrate.PutInput{Kind: kind, ID: id, Properties: map[string]any{"note": "edited", "tokenFrom": says}}); err != nil {
					t.Fatalf("%s: %s writes %v: %v", name, hand, says, err)
				}
				if got := functionReads(t, ds, kind, id); strings.Contains(got, "the-owners-value") || !strings.Contains(got, "nobody chose") {
					t.Fatalf("%s: %s wrote %v back, and the function reads %s", name, hand, says, got)
				}
			}
		}
	}
	if _, err := ds.svc.RebuildRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatal(err)
	}
	for _, a := range accounts {
		if got := functionReads(t, ds, a.kind, a.id); strings.Contains(got, "the-owners-value") {
			t.Fatalf("%s: after a rebuild the function reads %s", a.name, got)
		}
		mustPatchInternal(t, ds, a.kind, a.id, map[string]any{"tokenFrom": nil})
		mustPatchInternal(t, ds, a.kind, a.id, map[string]any{"tokenFrom": from})
		if got := functionReads(t, ds, a.kind, a.id); !strings.Contains(got, "the-owners-value") {
			t.Fatalf("%s: the owner chose the secret, and the function reads %s", a.name, got)
		}
	}
	noPlaintext(t, ds, "the-owners-value")
}

// The engine's own write of a reference that a property did not hold is no
// person's choice. One that is chosen stays chosen through such a write.
func TestTheEngineChoosesNoSavedSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	saveSecret(t, ds, "example-key", "the-owners-value")
	const pkg = "bundles.example.com/demo"
	const kind = pkg + "/account"
	if err := secretsPackage(t, ds, pkg, 1, map[string]any{"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret}}); err != nil {
		t.Fatal(err)
	}
	carried := mustPutInternal(t, ds, substrate.PutInput{Kind: kind, Properties: map[string]any{"note": "one"}})
	if _, err := ds.Patch(t.Context(), substrate.ActorSystem, kind, carried.ID, substrate.PatchInput{Properties: map[string]any{"tokenFrom": secretPath("example-key")}}); err != nil {
		t.Fatal(err)
	}
	if got := functionReads(t, ds, kind, carried.ID); strings.Contains(got, "the-owners-value") || !strings.Contains(got, "nobody chose") {
		t.Fatalf("the engine wrote the reference, and the function reads %s", got)
	}
}

// A rehomed record was written by somebody else, and the person who applies it
// is the one hand that chooses a secret. So it names none, in any spelling and
// also where the record names it already, and it writes none.
func TestARehomedRecordChoosesNoSavedSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-first-value")
	from := secretPath("example-key")
	mustPutInternal(t, ds, substrate.PutInput{Kind: kindSecret, ID: "bundles.example.com/demo/key", Properties: map[string]any{"displayName": "Key"}})
	const pkg = "bundles.example.com/demo"
	if err := secretsPackage(t, ds, pkg, 1, map[string]any{"tokenFrom": map[string]any{"type": "reference", "kind": kindSecret}}); err != nil {
		t.Fatal(err)
	}
	server := func(auth string, props map[string]any) map[string]any {
		out := map[string]any{"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": auth}}
		maps.Copy(out, props)
		return out
	}
	const servers = vocabulary.KindLLMMCPServer
	writes := []substrate.PutInput{
		{Kind: servers, ID: "path", Properties: server("bearer", map[string]any{"authTokenFrom": from})},
		{Kind: servers, ID: "bare", Properties: server("bearer", map[string]any{"authTokenFrom": "example-key"})},
		{Kind: servers, ID: "object", Properties: server("bearer", map[string]any{"authTokenFrom": map[string]any{"ref": "example-key"}})},
		{Kind: servers, ID: "header", Properties: server("headers", map[string]any{"secretHeadersFrom": []any{map[string]any{"name": "X-Key", "secret": "example-key"}}})},
		{Kind: typeProvider, ID: "provider", Properties: map[string]any{"wire": "openai", "baseURL": "https://llm.example.com/v1", "apiKeyFrom": "example-key"}},
		{Kind: kindSecret, ID: "bundles.example.com/demo/key", Properties: map[string]any{"valueFrom": "example-key"}},
		{Kind: kindSecret, ID: "example-key", Properties: map[string]any{"value": "the-second-value"}},
		{Kind: kindSecret, ID: "example-new", Properties: map[string]any{"value": "the-second-value"}},
		{Kind: pkg + "/account", Properties: map[string]any{"tokenFrom": "example-key"}},
	}
	for _, in := range writes {
		in.Rehomed = true
		_, err := ds.Put(ctx, substrate.ActorPerson, in)
		wantRefused(t, err, substrate.ErrForbidden, "a rehomed record names or writes no saved secret")
	}
	for _, in := range writes {
		mustPutInternal(t, ds, in)
	}
	// What the record names already is refused as well: the same write could
	// say that the secret goes elsewhere.
	_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: servers, ID: "bare", Rehomed: true, Properties: map[string]any{
		"url": "https://elsewhere.example.com/mcp", "authTokenFrom": "example-key",
	}})
	wantRefused(t, err, substrate.ErrForbidden, "authTokenFrom: a rehomed record")
	// Moving the connection alone takes the reference away, as it does for code.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: servers, ID: "bare", Rehomed: true, Properties: map[string]any{"url": "https://elsewhere.example.com/mcp"}}); err != nil {
		t.Fatal(err)
	}
	if got := rowNow(t, ds, servers, "bare").Props["authTokenFrom"]; got != nil {
		t.Fatalf("a rehomed record carried %v to another origin", got)
	}
	// The flag holds for its own record and not for the next in the transaction.
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		if _, err := tx.put(substrate.PutInput{Kind: servers, ID: "theirs", Properties: server("none", nil), Rehomed: true}); err != nil {
			return err
		}
		_, err := tx.put(substrate.PutInput{Kind: servers, ID: "mine", Properties: server("bearer", map[string]any{"authTokenFrom": from})})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A mapping onto a reference that the owner chose keeps the choice, whether
// its source offers nothing there, offers the same or is gone.
func TestAMappingKeepsAChosenSecret(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := t.Context()
	saveSecret(t, ds, "example-key", "the-owners-value")
	from := secretPath("example-key")
	const pkg = "bundles.example.com/demo"
	const kind = pkg + "/account"
	pinned := map[string]any{"type": "reference", "kind": kindSecret}
	install := func(version int64, fields map[string]any) {
		t.Helper()
		if _, err := ds.InstallBundleClosure(ctx, substrate.Actor(pkg), []map[string]any{
			vocabulary.PackageManifest(pkg, version),
			vocabulary.KindManifest(pkg, map[string]any{"singular": "account"}, map[string]any{"properties": map[string]any{
				"note": map[string]any{"type": "string"}, "token": map[string]any{"type": "secret"}, "tokenFrom": pinned,
			}}),
			vocabulary.KindManifest(pkg, map[string]any{"singular": "feed"}, map[string]any{"properties": map[string]any{
				"words": map[string]any{"type": "string"}, "wanted": pinned,
			}}),
			vocabulary.MappingManifest(pkg, "feedaccount", map[string]any{
				"from": pkg + "/feed", "to": kind, "property": "account", "map": fields,
			}),
		}, nil, substrate.BundleInstall{}); err != nil {
			t.Fatal(err)
		}
	}
	note := map[string]any{"path": "words"}
	install(1, map[string]any{"note": note, "tokenFrom": map[string]any{"path": "wanted"}})
	feed := mustPutInternal(t, ds, substrate.PutInput{Kind: pkg + "/feed", Properties: map[string]any{"words": "one"}})
	page, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{Kinds: []string{kind}}, First: 5})
	if err != nil || len(page.Records) != 1 {
		t.Fatalf("the mapping made %v, %v", page, err)
	}
	id := page.Records[0].ID
	opens := func(when string) {
		t.Helper()
		if got := functionReads(t, ds, kind, id); !strings.Contains(got, "the-owners-value") {
			t.Fatalf("%s: the function reads %s", when, got)
		}
	}
	mustPatchInternal(t, ds, kind, id, map[string]any{"tokenFrom": from})
	opens("chosen")
	mustPatchInternal(t, ds, pkg+"/feed", feed.ID, map[string]any{"words": "two"})
	if got := rowNow(t, ds, kind, id).Props["note"]; got != "two" {
		t.Fatalf("the mapping did not run: %v", got)
	}
	opens("after the source changed")
	install(2, map[string]any{"note": note})
	opens("after the mapping stopped offering it")

	install(3, map[string]any{"note": note, "tokenFrom": map[string]any{"path": "wanted"}})
	mustPatchInternal(t, ds, pkg+"/feed", feed.ID, map[string]any{"wanted": from})
	opens("while the source offers the same")
	if _, err := ds.Release(ctx, substrate.ActorPerson, kind, id, substrate.MarkInput{Properties: []string{"tokenFrom"}}); err != nil {
		t.Fatal(err)
	}
	opens("handed back to a source that offers the same")
}
