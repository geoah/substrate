package oauthflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/egress"
)

func TestDiscoverMCPAuthAndDCR(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource":              srvURL + "/mcp",
				"authorization_servers": []string{srvURL + "/auth"},
				"scopes_supported":      []string{"read", "offline_access"},
			})
		case "/.well-known/oauth-authorization-server/auth":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 srvURL + "/auth",
				"authorization_endpoint": srvURL + "/authorize",
				"token_endpoint":         srvURL + "/token",
				"registration_endpoint":  srvURL + "/register",
			})
		case "/register":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["client_name"] != "Substrate" {
				http.Error(w, "bad client_name", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"client_id":     "dyn-client-1",
				"client_secret": "dyn-secret-1",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	c := &Client{
		StateKey:    []byte("0123456789abcdef0123456789abcdef"),
		CallbackURL: "https://substrate.example.com/api/v1/oauth/callback",
	}
	meta, err := c.DiscoverMCPAuth(context.Background(), srvURL+"/mcp")
	if err != nil {
		t.Fatalf("DiscoverMCPAuth: %v", err)
	}
	if meta.AuthorizeURL != srvURL+"/authorize" || meta.TokenURL != srvURL+"/token" || meta.RegistrationEndpoint != srvURL+"/register" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	reg, err := c.RegisterMCPClient(context.Background(), meta.RegistrationEndpoint, "Substrate", meta.ScopesSupported)
	if err != nil {
		t.Fatalf("RegisterMCPClient: %v", err)
	}
	if reg.ClientID != "dyn-client-1" || reg.ClientSecret != "dyn-secret-1" {
		t.Fatalf("unexpected DCR result: %+v", reg)
	}
}

type mcpRoundTrip func(*http.Request) (*http.Response, error)

func (f mcpRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mcpReply(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

func TestMCPDefaultChallengeIsGuarded(t *testing.T) {
	var connections, challenges, redirects atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mcp":
			challenges.Add(1)
			http.Redirect(w, r, "/next", http.StatusTemporaryRedirect)
		case "/next":
			redirects.Add(1)
		default:
			http.NotFound(w, r)
		}
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	c := &Client{}
	for _, server := range []string{srv.URL, strings.Replace(srv.URL, "http:", "https:", 1)} {
		if _, err := c.DiscoverMCPAuth(t.Context(), server+"/mcp"); err == nil || connections.Load() != 0 {
			t.Fatal("challenge dialed a forbidden literal")
		}
	}
	t.Setenv(egress.AllowVar, "127.0.0.1")
	if _, err := c.DiscoverMCPAuth(t.Context(), srv.URL+"/mcp"); err == nil || challenges.Load() != 1 || redirects.Load() != 0 {
		t.Fatalf("default client made %d challenge and %d redirected requests", challenges.Load(), redirects.Load())
	}
}

func TestMCPResolvedAddressCheckedAtEveryDial(t *testing.T) {
	// Substitute a changing resolution immediately before the production
	// dialer. No request may reach a socket, even after a valid first reply.
	tr := defaultClient().Transport.(*http.Transport)
	if tr.Proxy != nil {
		t.Fatal("proxy would hide the resolved address from the dial gate")
	}
	dial := tr.DialContext
	var blocked atomic.Int32
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		addr := "127.0.0.1:443"
		if blocked.Load()%2 == 1 {
			addr = "[::1]:443"
		}
		conn, err := dial(ctx, network, addr)
		var refusal *egress.BlockedError
		if errors.As(err, &refusal) {
			blocked.Add(1)
		}
		return conn, err
	}
	c := &Client{HTTP: &http.Client{Transport: mcpRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/mcp" {
			res := mcpReply("")
			res.StatusCode = http.StatusUnauthorized
			res.Header.Set("WWW-Authenticate", `Bearer resource_metadata="https://mcp.example.com/metadata"`)
			return res, nil
		}
		return tr.RoundTrip(req)
	})}}
	_, err := c.DiscoverMCPAuth(t.Context(), "https://mcp.example.com/mcp")
	if err == nil || blocked.Load() < 4 {
		t.Fatalf("expected each metadata dial to hit the gate, got %d refusals, %v", blocked.Load(), err)
	}
}

func TestMCPDiscoveryRejectsInvalidDestinations(t *testing.T) {
	const origin = "https://mcp.example.com"
	const issuer = "https://accounts.example.com"
	const resource = origin + "/mcp"
	valid := `{"issuer":"https://accounts.example.com","authorization_endpoint":"https://accounts.example.com/start","token_endpoint":"https://accounts.example.com/token","registration_endpoint":"https://accounts.example.com/register"}`
	for _, tc := range []struct{ name, res, auth, metadata string }{
		{"success", resource, issuer, valid},
		{"mismatched resource", origin + "/other", issuer, valid},
		{"mismatched origin", issuer + "/mcp", issuer, valid},
		{"path escape", resource + "/%2e%2e/other", issuer, valid},
		{"issuer", resource, "https://[::1]", valid},
		{"issuer mismatch", resource, issuer, strings.Replace(valid, issuer, origin, 1)},
		{"user info", resource, issuer, strings.Replace(valid, issuer+"/token", "https://user:example@example.com/token", 1)},
		{"authorize", resource, issuer, strings.Replace(valid, issuer+"/start", "http://example.com/start", 1)},
		{"token", resource, issuer, strings.Replace(valid, issuer+"/token", "https://[::ffff:127.0.0.1]/token", 1)},
		{"registration", resource, issuer, strings.Replace(valid, issuer+"/register", "https://[::1]/register", 1)},
		{"partial", resource, issuer, `{"issuer":"https://accounts.example.com","authorization_endpoint":"https://accounts.example.com/start"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests int
			c := &Client{CallbackURL: origin + "/callback", HTTP: &http.Client{Transport: mcpRoundTrip(func(req *http.Request) (*http.Response, error) {
				requests++
				switch req.URL.String() {
				case resource:
					r := mcpReply("")
					r.StatusCode = http.StatusUnauthorized
					r.Header.Set("WWW-Authenticate", `Bearer resource_metadata="https://[::1]/metadata"`)
					return r, nil
				case origin + "/.well-known/oauth-protected-resource/mcp":
					return mcpReply(fmt.Sprintf(`{"resource":%q,"authorization_servers":[%q]}`, tc.res, tc.auth)), nil
				case issuer + "/.well-known/oauth-authorization-server":
					return mcpReply(tc.metadata), nil
				case issuer + "/.well-known/openid-configuration":
					return mcpReply(`{"issuer":"https://accounts.example.com","token_endpoint":"https://accounts.example.com/token"}`), nil
				default:
					t.Fatalf("forbidden request to %s", req.URL)
					return nil, nil
				}
			})}}
			meta, err := c.DiscoverMCPAuth(t.Context(), resource)
			if tc.name == "success" {
				if err != nil || meta.Issuer != issuer || meta.Resource != resource || requests != 3 {
					t.Fatalf("discovery: %+v, %v, %d requests", meta, err, requests)
				}
			} else if err == nil {
				t.Fatal("invalid metadata accepted")
			}
			before := requests
			if _, err := c.RegisterMCPClient(t.Context(), "https://[::1]/register", "test", nil); err == nil || before != requests {
				t.Fatal("registration sent to forbidden endpoint")
			}
		})
	}
}
