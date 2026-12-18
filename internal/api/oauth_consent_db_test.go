package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestOAuthMCPBrowserAndDestination(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1,::1")
	var calls atomic.Int32
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/token" || r.FormValue("code_verifier") == "" {
			t.Error("expected only a PKCE exchange")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"synthetic-access","scope":"read","token_type":"Bearer","expires_in":3600}`)
	}))
	defer provider.Close()
	env := newDBEnv(t, withPassword("synthetic-password"), withEngine(engine.WithOAuth("test-key", "https://example.com/api/v1/oauth/callback", provider.Client())))
	ctx := context.Background()
	tokens, err := env.ds.Tokens(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var identity string
	for _, tok := range tokens {
		if tok.Identity != "" {
			identity = tok.Identity
		}
	}
	if identity == "" {
		t.Fatal("missing test identity")
	}
	token := env.mint(t, substrate.MintTokenInput{Label: "browser", Identity: identity})
	const kind = vocabulary.KindLLMMCPServer
	const dest = "https://mcp.example.com/mcp"
	env.put(t, kind, "demo", map[string]any{
		"label": "Demo", "transport": "streamablehttp", "url": dest, "enabled": true,
		"auth": map[string]any{"type": "oauth2", "oauth": map[string]any{
			"clientId": "demo-client", "authorizeURL": "https://auth.example.com/authorize", "tokenURL": provider.URL + "/token", "scopes": []any{"read", "write"},
		}},
	})
	// A CLI or native shell predating the pairing option sends no Origin.
	// Its link must work in a separate browser with a separate session.
	const startPath = "/api/v1/mcp/servers/demo/oauth/start"
	paired := env.do(t, http.MethodPost, startPath, token, nil)
	wantStatus(t, paired, http.StatusOK)
	pairLink, err := url.Parse(decodeJSON[substrate.MCPOAuthStart](t, paired).AuthorizeURL)
	if err != nil || pairLink.Host != "example.com" || !strings.HasPrefix(pairLink.Path, "/connect/pair-") || len(paired.Result().Cookies()) != 0 {
		t.Fatal("headless start did not return a pairing link")
	}
	browser := env.mint(t, substrate.MintTokenInput{Label: "paired-browser", Identity: identity})
	pair := env.do(t, http.MethodPost, "/api/v1/oauth/consent", browser, map[string]string{"id": strings.TrimPrefix(pairLink.Path, "/connect/"), "action": "pair"})
	wantStatus(t, pair, http.StatusOK)
	if cookies := pair.Result().Cookies(); len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || !strings.HasPrefix(cookies[0].Name, "__Host-") {
		t.Fatal("pairing did not issue a secure browser proof")
	}
	start := func() (string, string) {
		t.Helper()
		resp := env.do(t, http.MethodPost, startPath, token, nil, "Origin", "https://example.com")
		wantStatus(t, resp, http.StatusOK)
		u, err := url.Parse(decodeJSON[substrate.MCPOAuthStart](t, resp).AuthorizeURL)
		if err != nil || u.Query().Get("state") == "" {
			t.Fatal("missing signed state")
		}
		cookies := resp.Result().Cookies()
		if len(cookies) != 1 || !strings.HasPrefix(cookies[0].Name, "__Host-") || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Path != "/" || cookies[0].Domain != "" || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].MaxAge != 900 {
			t.Fatal("expected a short-lived, host-only browser proof")
		}
		return "/api/v1/oauth/callback?code=demo&state=" + url.QueryEscape(u.Query().Get("state")), cookies[0].Name + "=" + cookies[0].Value
	}
	path, proof := start()
	otherPath, otherProof := start()
	wrong := env.do(t, http.MethodGet, path, "", nil, "Cookie", otherProof)
	if wrong.Code != http.StatusOK || !strings.Contains(wrong.Body.String(), `"ok":false`) || calls.Load() != 0 {
		t.Fatal("another browser reached the exchange")
	}
	callback := env.do(t, http.MethodGet, path, "", nil, "Cookie", proof)
	wantStatus(t, callback, http.StatusSeeOther)
	loc := callback.Header().Get("Location")
	cookies := callback.Result().Cookies()
	if !strings.HasPrefix(loc, "/connect/review-") || len(cookies) != 2 || cookies[0].MaxAge >= 0 || calls.Load() != 1 {
		t.Fatal("missing review handoff")
	}
	reviewProof := cookies[1].Name + "=" + cookies[1].Value
	consent := func(action, cookie string) *httptest.ResponseRecorder {
		return env.do(t, http.MethodPost, "/api/v1/oauth/consent", token, map[string]string{"id": strings.TrimPrefix(loc, "/connect/"), "action": action}, "Cookie", cookie)
	}
	wantStatus(t, consent("confirm", otherProof), http.StatusForbidden)
	review := consent("review", reviewProof)
	wantStatus(t, review, http.StatusOK)
	answer := decodeJSON[substrate.OAuthConsent](t, review)
	if answer.Destination != dest || answer.Provider != "auth.example.com" || strings.Join(answer.Scopes, ",") != "read" || strings.Contains(review.Body.String(), "synthetic-access") || !strings.Contains(review.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("incorrect review")
	}
	if _, err := env.ds.Patch(ctx, substrate.ActorPerson, kind, "demo", substrate.PatchInput{Properties: map[string]any{"url": "https://changed.example.com/mcp"}}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, consent("confirm", reviewProof), http.StatusForbidden)
	rejected := env.do(t, http.MethodGet, otherPath, "", nil, "Cookie", otherProof)
	if !strings.Contains(rejected.Body.String(), `"ok":false`) || calls.Load() != 1 {
		t.Fatal("exchanged after a destination change")
	}
	props := env.get(t, kind, "demo").Properties
	if props["oauthAccessToken"] != nil || props["oauthSession"] != nil || props["status"] == "connected" {
		t.Fatal("a pending grant reached the server record")
	}
}
