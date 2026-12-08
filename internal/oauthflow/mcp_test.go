package oauthflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	meta, err := c.DiscoverMCPAuth(context.Background(), srvURL+"/mcp", "")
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
