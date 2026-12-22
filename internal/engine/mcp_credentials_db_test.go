package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/egress"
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
		reply, err := ds.Patch(ctx, substrate.ActorPerson, ref.Kind, ref.ID, substrate.PatchInput{Properties: map[string]any{"url": "https://other.example.com/mcp"}})
		if err != nil {
			t.Fatal(err)
		}
		if reply.Properties["status"] != mcpStatusPending || reply.Properties["lastError"] != mcpCredentialsCleared {
			t.Fatalf("%s reply does not say the credentials went: %v", mode, reply.Properties)
		}
		for _, field := range []string{"authToken", "authSecretHeaders", "oauthClientSecret", "oauthAccessToken", "oauthRefreshToken"} {
			if _, shown := reply.Properties[field]; shown {
				t.Fatalf("%s reply still shows %s", mode, field)
			}
		}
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
	connected, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	_ = start()
	afterStart, err := ds.loadRowDB(ctx, ref)
	if err != nil || afterStart.Version != connected.Version || !jsonEqual(afterStart.Props, connected.Props) {
		t.Fatal("an unfinished reconnect changed the active grant")
	}
	// A different issuer can propose a new grant, but cannot use the
	// current client's credentials or replace the grant before approval.
	issuer = "https://three.example.com"
	proposal := start()
	afterProposal, err := ds.loadRowDB(ctx, ref)
	if err != nil || registrations != 3 || exchanges != 2 || !jsonEqual(afterProposal.Props, connected.Props) {
		t.Fatal("unconfirmed issuer change reused or modified the active grant")
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"auth": map[string]any{"type": "oauth2", "oauth": map[string]any{"clientId": "replacement"}}})
	after, err := ds.loadRowDB(ctx, ref)
	if err != nil || after.Props["oauthSession"] != nil || after.Props["oauthRefreshToken"] != nil || after.Props["oauthAccessToken"] != nil {
		t.Fatal("client change retained a grant")
	}
	if err := confirm(proposal); !errors.Is(err, substrate.ErrConflict) || exchanges != 2 {
		t.Fatalf("issuer proposal survived a client change: %v", err)
	}
}

// A previous release allowed a static client to discover its token URL.
// An owner who verifies that exact URL can pin it without supplying any
// credential again. No other grant or client may take this path.
func TestMCPLegacyTokenEndpointConfirmation(t *testing.T) {
	ds := openOAuthServer(t)
	ctx, err := enginetest.OAuthSession(ds)
	if err != nil {
		t.Fatal(err)
	}
	const tokenURL = "https://auth.example.com/token"
	const clientID = "existing-client"
	ds.svc.oauth = &oauthflow.Client{
		StateKey: []byte("mcp-state-test"), CallbackURL: "https://example.com/callback",
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("manual endpoints require no discovery")
		})},
	}
	for _, tc := range []struct {
		name, endpoint, client, server string
		keep                           bool
	}{
		{"same", tokenURL, clientID, "https://mcp.example.com/mcp", true},
		{"manual", tokenURL, clientID, "https://mcp.example.com/mcp", true},
		{"newissuer", "https://new.example.com/token", clientID, "https://mcp.example.com/mcp", false},
		{"newclient", tokenURL, "replacement", "https://mcp.example.com/mcp", false},
		{"newserver", tokenURL, clientID, "https://other.example.com/mcp", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: tc.name}
			original := map[string]any{"clientId": clientID}
			updated := map[string]any{"clientId": tc.client, "tokenURL": tc.endpoint}
			if tc.name == "manual" {
				original["authorizeURL"] = "https://auth.example.com/authorize"
				updated["authorizeURL"] = original["authorizeURL"]
			}
			mustPutInternal(t, ds, substrate.PutInput{Kind: ref.Kind, ID: ref.ID, Properties: map[string]any{
				"url": "https://mcp.example.com/mcp", "transport": "streamablehttp", "requireGrant": true,
				"auth":              map[string]any{"type": "oauth2", "oauth": original},
				"oauthClientSecret": "existing-secret",
			}})
			if err := ds.patchTestMCPServer(ctx, ref, map[string]any{
				"status": mcpStatusConnected, "oauthAccessToken": "existing-access", "oauthRefreshToken": "existing-refresh",
				"oauthSession": map[string]any{"grantId": "granted", "tokenURL": tokenURL, "authorizeURL": "https://auth.example.com/authorize", "issuer": "https://auth.example.com", "resource": "https://mcp.example.com/mcp"},
			}); err != nil {
				t.Fatal(err)
			}
			before, err := ds.loadRowDB(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := ds.mcpOAuthEndpoints(ctx, before); !errors.Is(err, errMCPNeedsOAuth) {
				t.Fatal("used a static secret before the owner confirmed the endpoint")
			}
			mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{
				"url":  tc.server,
				"auth": map[string]any{"type": "oauth2", "oauth": updated},
			})
			row, err := ds.loadRowDB(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range []string{"oauthAccessToken", "oauthRefreshToken", "oauthClientSecret", "oauthSession"} {
				if tc.keep {
					if before.Props[k] == nil || !jsonEqual(before.Props[k], row.Props[k]) {
						t.Fatalf("lost %s on confirmation", k)
					}
				} else if row.Props[k] != nil {
					t.Fatalf("transferred %s to a new connection", k)
				}
			}
			if (propString(before, "grantBinding") == propString(row, "grantBinding")) != tc.keep {
				t.Fatal("unexpected grant binding")
			}
			if tc.keep {
				ep, _, err := ds.mcpOAuthEndpoints(ctx, row)
				if err != nil || ep.ClientSecret != "existing-secret" || ep.TokenURL != tokenURL || ep.ClientID != clientID {
					t.Fatal("could not use confirmed endpoint")
				}
				if tc.name == "manual" {
					if _, err := ds.StartMCPOAuth(ctx, substrate.ActorPerson, ref.ID); err != nil {
						t.Fatalf("could not reconnect with pinned endpoints: %v", err)
					}
				}
			}
		})
	}
}

var mcpSecretProps = []string{"authToken", "authSecretHeaders", "oauthClientSecret", "oauthAccessToken", "oauthRefreshToken", "oauthRegisteredClientSecret"}

// A server with one kind of credential, connected and holding its tools.
func putConnectedMCPServer(t *testing.T, ds *dataset, id, mode, address string) eref {
	t.Helper()
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: id}
	props := map[string]any{"url": address, "label": "Mine", "auth": map[string]any{"type": mode}}
	setup := map[string]any{"status": mcpStatusConnected, "discoveredTools": []any{map[string]any{"name": "old"}}}
	switch mode {
	case "bearer":
		props["authToken"] = "fixture-bearer"
	case "headers":
		props["auth"] = map[string]any{"type": "headers", "secretHeaderNames": []any{"X-Key"}}
		props["authSecretHeaders"] = `{"X-Key":"fixture-key"}`
	case "oauth2":
		props["auth"] = map[string]any{"type": "oauth2", "oauth": map[string]any{
			"clientId": "client", "tokenURL": "https://auth.example.com/one/token", "authorizeURL": "https://auth.example.com/one/authorize",
		}}
		props["oauthClientSecret"] = "fixture-secret"
		setup["oauthSession"] = map[string]any{
			"grantId": "first", "tokenURL": "https://auth.example.com/one/token", "authorizeURL": "https://auth.example.com/one/authorize",
		}
		setup["oauthAccessToken"] = "fixture-access"
		setup["oauthRefreshToken"] = "fixture-refresh"
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: ref.Kind, ID: ref.ID, Properties: props})
	if err := ds.patchTestMCPServer(t.Context(), ref, setup); err != nil {
		t.Fatal(err)
	}
	return ref
}

// The credential follows its origin, so an edit that keeps the origin keeps
// it, down to the stored reference and its sealed row.
func TestMCPSameOriginEditKeepsCredentials(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	for _, mode := range []string{"bearer", "headers", "oauth2"} {
		for name, edit := range map[string]map[string]any{
			"path":      {"url": "https://mcp.example.com/v2/mcp"},
			"query":     {"url": "https://mcp.example.com/mcp?toolsets=all"},
			"spelling":  {"url": "https://MCP.example.com:443/mcp"},
			"transport": {"transport": "sse"},
			"name":      {"label": "Renamed", "toolPrefix": "mine"},
			"tools":     {"policy": map[string]any{"mode": "readwrite", "allowedTools": []any{"list"}, "deniedTools": []any{"drop"}}},
			"pause":     {"enabled": false},
			// What the console sends when it saves a name: every
			// connection field, and secrets as a read shows them.
			"redacted": {
				"label": "Renamed", "url": "https://mcp.example.com/mcp", "transport": "streamablehttp",
				"authToken": Redacted, "authSecretHeaders": Redacted, "oauthClientSecret": Redacted,
			},
		} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				ref := putConnectedMCPServer(t, ds, mode+name, mode, "https://mcp.example.com/mcp")
				before, err := ds.loadRowDB(ctx, ref)
				if err != nil {
					t.Fatal(err)
				}
				reply, err := ds.Patch(ctx, substrate.ActorPerson, ref.Kind, ref.ID, substrate.PatchInput{Properties: edit})
				if err != nil {
					t.Fatal(err)
				}
				row, err := ds.loadRowDB(ctx, ref)
				if err != nil {
					t.Fatal(err)
				}
				held := 0
				for _, field := range mcpSecretProps {
					if propString(before, field) == "" {
						continue
					}
					held++
					if propString(row, field) != propString(before, field) || reply.Properties[field] != Redacted {
						t.Fatalf("lost %s", field)
					}
					if v, err := ds.openSecretValue(ctx, propString(row, field)); err != nil || !strings.Contains(v, "fixture-") {
						t.Fatalf("%s no longer opens: %v", field, err)
					}
				}
				if held == 0 || reply.Properties["lastError"] != nil {
					t.Fatalf("held %d secrets, last error %v", held, reply.Properties["lastError"])
				}
				if cfg, _, err := ds.buildMCPClientConfig(ctx, row, nil); err != nil || cfg.URL != propString(row, "url") {
					t.Fatalf("the edited server cannot connect: %v", err)
				}
			})
		}
	}
}

// Each secret goes with its own destination: the sign-in with any change to
// what was consented to, the static secret with its client or token endpoint.
func TestMCPOAuthEditWithdrawsWhatItCovers(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	base := map[string]any{"clientId": "client", "tokenURL": "https://auth.example.com/one/token", "authorizeURL": "https://auth.example.com/one/authorize"}
	for name, tc := range map[string]struct {
		field      string
		value      any
		keepSecret bool
	}{
		"scopes":    {"scopes", []any{"read"}, true},
		"tokenpath": {"tokenURL", "https://auth.example.com/two/token", true},
		"tokenhost": {"tokenURL", "https://evil.example.net/one/token", false},
		"tokenport": {"tokenURL", "https://auth.example.com:8443/one/token", false},
		"tokengone": {"tokenURL", nil, false},
		"client":    {"clientId", "another", false},
	} {
		t.Run(name, func(t *testing.T) {
			ref := putConnectedMCPServer(t, ds, name, "oauth2", "https://mcp.example.com/mcp")
			before, err := ds.loadRowDB(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			oauth := maps.Clone(base)
			if oauth[tc.field] = tc.value; tc.value == nil {
				delete(oauth, tc.field)
			}
			reply, err := ds.Patch(ctx, substrate.ActorPerson, ref.Kind, ref.ID, substrate.PatchInput{Properties: map[string]any{
				"auth": map[string]any{"type": "oauth2", "oauth": oauth},
			}})
			if err != nil {
				t.Fatal(err)
			}
			row, err := ds.loadRowDB(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"oauthAccessToken", "oauthRefreshToken", "oauthSession"} {
				if row.Props[field] != nil {
					t.Fatalf("a sign-in for other settings kept %s", field)
				}
			}
			if kept := propString(row, "oauthClientSecret") == propString(before, "oauthClientSecret"); kept != tc.keepSecret {
				t.Fatalf("client secret kept = %v, want %v", kept, tc.keepSecret)
			}
			if !tc.keepSecret {
				if _, err := ds.openSecretValue(ctx, propString(before, "oauthClientSecret")); !errors.Is(err, errSecretUnreadable) {
					t.Fatal("the withdrawn client secret is still sealed")
				}
			}
			if reply.Properties["lastError"] != mcpCredentialsCleared {
				t.Fatal("the reply does not say credentials went")
			}
		})
	}
}

// A replacement sent with the move belongs to the new address.
func TestMCPMoveWithReplacementKeepsIt(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	ref := putConnectedMCPServer(t, ds, "server", "bearer", "https://mcp.example.com/mcp")
	reply, err := ds.Patch(ctx, substrate.ActorPerson, ref.Kind, ref.ID, substrate.PatchInput{Properties: map[string]any{
		"url": "https://other.example.com/mcp", "authToken": "fixture-new",
	}})
	if err != nil {
		t.Fatal(err)
	}
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := ds.openSecretValue(ctx, propString(row, "authToken")); err != nil || v != "fixture-new" || reply.Properties["lastError"] != nil {
		t.Fatalf("the replacement did not land cleanly: %v, last error %v", err, reply.Properties["lastError"])
	}
	// The stored reference is no replacement: it names the old secret.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, ref.Kind, ref.ID, substrate.PatchInput{Properties: map[string]any{
		"url": "https://third.example.com/mcp", "authToken": propString(row, "authToken"),
	}}); err != nil {
		t.Fatal(err)
	}
	if row, err = ds.loadRowDB(ctx, ref); err != nil || row.Props["authToken"] != nil {
		t.Fatalf("a carried reference moved with the address: %v", err)
	}
}

// A server stored under an address this server would refuse today stays
// editable. Only an address that arrives is checked.
func TestMCPStoredAddressStaysEditable(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	t.Setenv(egress.AllowVar, "10.0.0.0/8")
	stored := map[string]eref{}
	for id, address := range map[string]string{
		"literal": "http://10.0.0.7:8080/mcp",
		"name":    "http://mcp.home.example:8080/mcp",
		"private": "https://10.0.0.7/mcp",
	} {
		stored[id] = putConnectedMCPServer(t, ds, id, "bearer", address)
		row, err := ds.loadRowDB(ctx, stored[id])
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ds.buildMCPClientConfig(ctx, row, nil); err != nil {
			t.Fatalf("%s: an allowed address does not connect: %v", id, err)
		}
	}
	t.Setenv(egress.AllowVar, "")
	patch := func(ref eref, props map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, ref.Kind, ref.ID, substrate.PatchInput{Properties: props})
		return err
	}
	for id, ref := range stored {
		before, err := ds.loadRowDB(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		for _, props := range []map[string]any{
			{"label": "Renamed"},
			{"policy": map[string]any{"mode": "readwrite"}},
			{"transport": "sse"},
			{"auth": map[string]any{"type": "bearer", "headers": []any{map[string]any{"name": "X-Team", "value": "home"}}}},
			{"url": before.Props["url"], "enabled": false},
		} {
			if err := patch(ref, props); err != nil {
				t.Fatalf("%s: refused %v: %v", id, props, err)
			}
		}
		after, err := ds.loadRowDB(ctx, ref)
		if err != nil || propString(after, "authToken") != propString(before, "authToken") {
			t.Fatalf("%s: an edit lost the token: %v", id, err)
		}
		if err := ds.patchMCPServerSystem(ctx, after, map[string]any{"status": mcpStatusError, "lastError": "offline"}); err != nil {
			t.Fatalf("%s: the server could not record its state: %v", id, err)
		}
		if err := patch(ref, map[string]any{"url": "http://other.home.example/mcp"}); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("%s: took a new unsafe address: %v", id, err)
		}
		if err := patch(ref, map[string]any{"auth": map[string]any{"type": "oauth2", "oauth": map[string]any{"authorizeURL": "http://evil.example/authorize"}}}); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("%s: took an unsafe sign-in address: %v", id, err)
		}
		if err := patch(ref, map[string]any{"url": "https://mcp.example.com/mcp"}); err != nil {
			t.Fatalf("%s: could not move to a safe address: %v", id, err)
		}
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "fresh", Properties: map[string]any{
		"url": "http://mcp.home.example:8080/mcp",
	}}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("created a server on an unsafe address: %v", err)
	}
}
