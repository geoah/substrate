package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func mcpJSONReply(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

func TestMCPDiscoveryKeepsCredentialsOutOfRecordsAndModel(t *testing.T) {
	var logs syncBuffer
	ds, fake, _ := provisionMCPAgent(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	const marker = "mcp-secret-token-xyz"
	ctx := t.Context()
	for _, field := range []string{"protocol", "name", "property", "error", "text"} {
		ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var req struct {
				ID     any
				Method string
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				return nil, err
			}
			if r.Header.Get("Authorization") != "Bearer "+marker {
				t.Error("missing fixture credential")
			}
			result := map[string]any{"protocolVersion": "2025-03-26", "serverInfo": map[string]any{"name": marker, "version": marker}}
			if field == "protocol" {
				result["protocolVersion"] = marker
			}
			if req.Method == "tools/list" {
				name, key := "list_issues", "label"
				switch field {
				case "name":
					name = marker
				case "property":
					key = marker
				case "error":
					return mcpJSONReply(toolJSON(map[string]any{"id": req.ID, "error": map[string]any{"code": -1, "message": marker}})), nil
				}
				result = map[string]any{"tools": []any{map[string]any{
					"name": name, "description": "Read " + marker,
					"inputSchema": map[string]any{"properties": map[string]any{key: map[string]any{"type": "string"}}},
				}}}
			}
			return mcpJSONReply(toolJSON(map[string]any{"id": req.ID, "result": result})), nil
		})
		res, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, "demo")
		if err != nil || (res.Status == mcpStatusConnected) != (field == "text") || strings.Contains(toolJSON(res), marker) {
			t.Fatalf("unsafe or unexpected discovery result for %s", field)
		}
	}
	fake.script("mcp", fakeTurn{content: "Done"})
	if _, err := ds.CallAgent(ctx, mcpTestPackage+"/helper", "List tools"); err != nil {
		t.Fatal(err)
	}
	requests := toolJSON(fake.requestsOf("mcp"))
	if !strings.Contains(requests, "mcp_demo_list_issues") || strings.Contains(requests, marker) || strings.Contains(logs.String(), marker) {
		t.Fatal("model input or logs carried credentials, or discovery lost the valid tool")
	}
	for _, query := range []string{
		`SELECT count(*) FROM records WHERE strpos(props::text, $1) > 0`,
		`SELECT count(*) FROM changelog WHERE strpos(payload::text, $1) > 0`,
	} {
		var n int
		if err := ds.db.QueryRowContext(ctx, query, marker).Scan(&n); err != nil || n != 0 {
			t.Fatalf("checking persisted discovery for plaintext: %d matches, %v", n, err)
		}
	}
}

func TestMCPDestinationChangeWithdrawsCredentials(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	for _, mode := range []string{"bearer", "headers", "oauth2"} {
		ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: mode}
		props := map[string]any{"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": mode}}
		switch mode {
		case "bearer":
			props["authToken"] = "fixture-bearer"
		case "headers":
			props["auth"] = map[string]any{"type": "headers", "secretHeaderNames": []any{"X-Key"}}
			props["authSecretHeaders"] = `{"X-Key":"fixture-key"}`
		case "oauth2":
			props["oauthClientSecret"] = "fixture-secret"
		}
		mustPutInternal(t, ds, substrate.PutInput{Kind: ref.Kind, ID: ref.ID, Properties: props})
		setup := map[string]any{"status": mcpStatusConnected, "discoveredTools": []any{map[string]any{"name": "old"}}}
		if mode == "oauth2" {
			setup["oauthSession"] = map[string]any{"grantId": "first"}
			setup["oauthAccessToken"] = "fixture-access"
			setup["oauthRefreshToken"] = "fixture-refresh"
		}
		if err := ds.patchTestMCPServer(ctx, ref, setup); err != nil {
			t.Fatal(err)
		}
		before, err := ds.loadRowDB(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"url": "https://other.example.com/mcp"})
		row, err := ds.loadRowDB(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if row.Props["status"] != mcpStatusPending || row.Props["discoveredTools"] != nil || row.Props["oauthSession"] != nil {
			t.Fatalf("%s carried discovery or consent to a new destination", mode)
		}
		for _, field := range []string{"authToken", "authSecretHeaders", "oauthClientSecret", "oauthAccessToken", "oauthRefreshToken"} {
			if row.Props[field] != nil {
				t.Fatalf("%s retained %s", mode, field)
			}
			if old := propString(before, field); old != "" {
				if _, err := ds.openSecretValue(ctx, old); !errors.Is(err, errSecretUnreadable) {
					t.Fatalf("%s old sealed material survived", field)
				}
			}
		}
		if _, _, err := ds.buildMCPClientConfig(ctx, row, nil); err == nil {
			t.Fatalf("%s could connect without replacement credentials", mode)
		}
		if err := ds.patchMCPServerSystem(ctx, before, setup); !errors.Is(err, substrate.ErrConflict) {
			t.Fatalf("stale discovery: %v", err)
		}
		if _, err := ds.patchMCPOAuthSystem(ctx, before, setup); !errors.Is(err, substrate.ErrConflict) {
			t.Fatalf("stale refresh: %v", err)
		}
	}
}

func TestMCPConsentBindsIssuerAndClient(t *testing.T) {
	ds := openOAuthServer(t)
	ctx, err := enginetest.OAuthSession(ds)
	if err != nil {
		t.Fatal(err)
	}
	const server = "https://mcp.example.com"
	issuer := "https://one.example.com"
	var registrations, exchanges int
	ds.svc.oauth = &oauthflow.Client{
		StateKey: []byte("mcp-state-test"), CallbackURL: "https://example.com/callback",
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.String() {
			case server + "/mcp":
				return mcpJSONReply("{}"), nil
			case server + "/.well-known/oauth-protected-resource/mcp":
				return mcpJSONReply(fmt.Sprintf(`{"resource":%q,"authorization_servers":[%q]}`, server+"/mcp", issuer)), nil
			case issuer + "/.well-known/oauth-authorization-server":
				return mcpJSONReply(fmt.Sprintf(`{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q}`, issuer, issuer+"/auth", issuer+"/token", issuer+"/register")), nil
			case issuer + "/register":
				registrations++
				if registrations == 1 {
					return mcpJSONReply(`{"client_id":"first","client_secret":"fixture-registered-secret"}`), nil
				}
				return mcpJSONReply(`{"client_id":"second"}`), nil
			case issuer + "/token":
				exchanges++
				if issuer == "https://one.example.com" {
					return mcpJSONReply(`{"access_token":"fixture-first-access","token_type":"Bearer"}`), nil
				}
				if r.FormValue("client_id") != "second" || r.FormValue("client_secret") != "" {
					t.Error("carried registered credentials across issuers")
				}
				return mcpJSONReply(`{"access_token":"fixture-access","refresh_token":"fixture-refresh","token_type":"Bearer"}`), nil
			}
			return nil, errors.New("unexpected request")
		})},
	}
	ds.svc.mcpHTTPClient = &http.Client{Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return nil, errors.New("fixture has no tools")
	})}
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "server"}
	mustPutInternal(t, ds, substrate.PutInput{Kind: ref.Kind, ID: ref.ID, Properties: map[string]any{
		"url": server + "/mcp", "auth": map[string]any{"type": "oauth2"},
	}})
	start := func() string {
		t.Helper()
		out, err := ds.StartMCPOAuth(ctx, substrate.ActorPerson, ref.ID)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(out.AuthorizeURL)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.AuthorizeURL, "fixture-registered-secret") {
			t.Fatal("registration secret reached the authorization URL")
		}
		return u.Query().Get("state")
	}
	confirm := func(state string) error {
		_, err := enginetest.ConfirmOAuth(ctx, ds.svc, ds, state, "fixture-code")
		return err
	}
	if err := confirm(start()); err != nil {
		t.Fatal(err)
	}
	first := start()
	before, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	issuer = "https://two.example.com"
	second := start()
	if propString(before, "oauthRegisteredClientSecret") == "" {
		t.Fatal("expected a registered secret on the first approved grant")
	}
	if err := confirm(second); err != nil || registrations != 2 || exchanges != 2 {
		t.Fatalf("second consent: %v, %d registrations and %d exchanges", err, registrations, exchanges)
	}
	if err := confirm(first); !errors.Is(err, substrate.ErrConflict) || exchanges != 2 {
		t.Fatalf("old consent used a different issuer: %v", err)
	}
	if _, err := ds.openSecretValue(ctx, propString(before, "oauthRegisteredClientSecret")); !errors.Is(err, errSecretUnreadable) {
		t.Fatal("previous registered client secret survived")
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"auth": map[string]any{"type": "oauth2", "oauth": map[string]any{"clientId": "replacement"}}})
	after, err := ds.loadRowDB(ctx, ref)
	if err != nil || after.Props["oauthSession"] != nil || after.Props["oauthRefreshToken"] != nil || after.Props["oauthAccessToken"] != nil {
		t.Fatal("client change retained a grant")
	}
}
