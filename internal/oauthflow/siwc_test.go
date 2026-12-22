package oauthflow

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func signTestRS256JWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
	payload, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestSIWCDiscoverAuthExchangeVerifyRefreshRevoke(t *testing.T) {
	t.Setenv("SUBSTRATE_EGRESS_ALLOW", "127.0.0.0/8,::1/128")
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	const kid = "test-kid-1"
	var revokeCalls atomic.Int32
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 srvURL,
				"authorization_endpoint": srvURL + "/api/accounts/authorize",
				"token_endpoint":         srvURL + "/api/accounts/oauth/token",
				"revocation_endpoint":    srvURL + "/api/accounts/oauth/revoke",
				"jwks_uri":               srvURL + "/.well-known/jwks.json",
			})
		case "/.well-known/jwks.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": kid,
					"use": "sig",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.PublicKey.E)).Bytes()),
				}},
			})
		case "/api/accounts/oauth/token":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("client_id") != "oaiapp_issued_1" {
					t.Errorf("client_id = %q, want the one the callback named", r.Form.Get("client_id"))
				}
				idTok := signTestRS256JWT(t, priv, kid, map[string]any{
					"iss":   srvURL,
					"sub":   "user_123",
					"email": "alice@example.com",
					"aud":   "oaiapp_issued_1",
					"nonce": "nonce-abc",
					"exp":   time.Now().Add(time.Hour).Unix(),
					"iat":   time.Now().Unix(),
					"https://api.openai.com/auth": map[string]any{
						"chatgpt_account_id": "ws_personal",
						"workspace_name":     "Personal",
						"chatgpt_plan_type":  "plus",
					},
				})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "at-1",
					"refresh_token": "rt-1",
					"token_type":    "Bearer",
					"expires_in":    3600,
					"scope":         strings.Join(SIWCScopes, " "),
					"id_token":      idTok,
				})
			case "refresh_token":
				if r.Form.Get("client_id") != "oaiapp_issued_1" {
					t.Errorf("refresh client_id = %q", r.Form.Get("client_id"))
				}
				if r.Form.Get("scope") != "" {
					t.Errorf("refresh must omit scope, got %q", r.Form.Get("scope"))
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "at-2",
					"refresh_token": "rt-2",
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			}
		case "/api/accounts/oauth/revoke":
			n := revokeCalls.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	u, _ := url.Parse(srv.URL)
	cl := &Client{
		StateKey:    []byte("test-state-key-0123456789abcdef"),
		CallbackURL: "http://127.0.0.1:8080/api/v1/oauth/callback",
		SIWC: &SIWCConfig{
			Issuer:               srvURL,
			DefaultAuthorizeURL:  srvURL + "/api/accounts/authorize",
			DefaultTokenURL:      srvURL + "/api/accounts/oauth/token",
			DefaultRevocationURL: srvURL + "/api/accounts/oauth/revoke",
			DefaultJWKSURL:       srvURL + "/.well-known/jwks.json",
			Resource:             srvURL + "/v1",
			AllowedAuthHost:      u.Hostname(),
			AllowedAPIHost:       u.Hostname(),
			AllowHTTP:            true,
		},
	}

	ctx := context.Background()
	meta, err := cl.DiscoverSIWC(ctx)
	if err != nil {
		t.Fatalf("DiscoverSIWC: %v", err)
	}
	verifier := NewVerifier()
	link, err := cl.SIWCAuthCodeURL(meta, State{Kind: "llm", Repository: "repo1", Record: "substrate.reamde.dev/llm/provider/chatgpt", Nonce: "n1"}, SIWCAuthOptions{
		Verifier:    verifier,
		Nonce:       "nonce-abc",
		AgentHostID: "urn:uuid:host-1",
	})
	if err != nil {
		t.Fatalf("SIWCAuthCodeURL: %v", err)
	}
	parsed, _ := url.Parse(link)
	if parsed.Query().Get("client_id") != SIWCDynamicClientID ||
		parsed.Query().Get("code_challenge_method") != "S256" ||
		parsed.Query().Get("nonce") != "nonce-abc" ||
		parsed.Query().Get("ext_agent_host_id") != "urn:uuid:host-1" ||
		parsed.Query().Get("agent_name_hint") == "" ||
		parsed.Query().Has("prompt") ||
		!strings.Contains(parsed.Query().Get("scope"), "resource.invoke") ||
		!strings.Contains(parsed.Query().Get("scope"), SIWCScopeDirect) {
		t.Fatalf("unexpected auth URL query: %s", parsed.RawQuery)
	}

	const issued = "oaiapp_issued_1"
	for _, id := range []string{"", SIWCDynamicClientID} {
		if _, err := cl.ExchangeSIWC(ctx, meta, id, "code-1", verifier); err == nil {
			t.Fatalf("exchanged a code under client %q", id)
		}
	}
	tokResp, err := cl.ExchangeSIWC(ctx, meta, issued, "code-1", verifier)
	if err != nil {
		t.Fatalf("ExchangeSIWC: %v", err)
	}
	if tokResp.Token.AccessToken != "at-1" {
		t.Fatalf("tokResp = %+v", tokResp)
	}
	id, err := cl.VerifySIWCIDToken(ctx, meta.JWKSURL, meta.Issuer, issued, "nonce-abc", tokResp.IDToken)
	if err != nil {
		t.Fatalf("VerifySIWCIDToken: %v", err)
	}
	if id.Subject != "user_123" || id.WorkspaceID != "ws_personal" || id.PlanType != "plus" || id.Email != "alice@example.com" {
		t.Fatalf("id = %+v", id)
	}
	if _, err := cl.VerifySIWCIDToken(ctx, meta.JWKSURL, meta.Issuer, "oaiapp_another", "nonce-abc", tokResp.IDToken); err == nil {
		t.Fatal("accepted an ID token issued to another client")
	}
	if _, err := cl.VerifySIWCIDToken(ctx, meta.JWKSURL, meta.Issuer, issued, "wrong-nonce", tokResp.IDToken); err == nil {
		t.Fatal("expected nonce mismatch error")
	}
	if _, err := cl.VerifySIWCIDToken(ctx, meta.JWKSURL, "https://evil.example", issued, "nonce-abc", tokResp.IDToken); err == nil {
		t.Fatal("expected issuer mismatch error")
	}
	if _, err := cl.VerifySIWCIDToken(ctx, meta.JWKSURL, meta.Issuer, issued, "nonce-abc", tokResp.IDToken+"x"); err == nil {
		t.Fatal("expected signature failure")
	}

	refreshed, err := cl.RefreshSIWC(ctx, meta, issued, tokResp.Token.RefreshToken)
	if err != nil || refreshed.AccessToken != "at-2" || refreshed.RefreshToken != "rt-2" {
		t.Fatalf("RefreshSIWC: tok=%+v err=%v", refreshed, err)
	}
	if _, err := cl.RefreshSIWC(ctx, meta, SIWCDynamicClientID, "rt-1"); err == nil {
		t.Fatal("expected refresh with dynamic_agent_client to be refused")
	}
	if err := cl.RevokeSIWC(ctx, meta.RevocationURL, issued, &oauth2.Token{RefreshToken: "rt-2"}); err != nil {
		t.Fatalf("RevokeSIWC: %v", err)
	}
	if revokeCalls.Load() != 2 {
		t.Fatalf("expected 1 retry after 500, got %d calls", revokeCalls.Load())
	}
}

func TestSIWCRejectsMissingDirectScopeAndForeignHost(t *testing.T) {
	t.Setenv("SUBSTRATE_EGRESS_ALLOW", "127.0.0.0/8,::1/128")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at",
			"token_type":   "Bearer",
			"scope":        "openid profile email",
		})
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	cl := &Client{
		CallbackURL: "http://127.0.0.1:8080/api/v1/oauth/callback",
		SIWC: &SIWCConfig{
			Issuer:          srv.URL,
			DefaultTokenURL: srv.URL + "/token",
			Resource:        srv.URL + "/v1",
			AllowedAuthHost: u.Hostname(),
			AllowedAPIHost:  u.Hostname(),
			AllowHTTP:       true,
		},
	}
	if _, err := cl.ExchangeSIWC(context.Background(), SIWCMetadata{TokenURL: srv.URL + "/token"}, "oaiapp_1", "code", "ver"); err == nil || !strings.Contains(err.Error(), SIWCScopeDirect) {
		t.Fatalf("expected missing scope error, got %v", err)
	}
	prod := &Client{CallbackURL: "http://127.0.0.1:8080/api/v1/oauth/callback"}
	if _, err := prod.ExchangeSIWC(context.Background(), SIWCMetadata{TokenURL: srv.URL + "/token"}, "oaiapp_1", "code", "ver"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected https rejection, got %v", err)
	}
	if _, err := prod.ExchangeSIWC(context.Background(), SIWCMetadata{TokenURL: "https://evil.example.com/token"}, "oaiapp_1", "code", "ver"); err == nil || !strings.Contains(err.Error(), SIWCAllowedAuthHost) {
		t.Fatalf("expected foreign host rejection, got %v", err)
	}
}

// OpenAI registers a client during the consent only for a loopback callback,
// and only for this spelling of it.
func TestSIWCNeedsALoopbackCallback(t *testing.T) {
	for callback, ok := range map[string]bool{
		"http://127.0.0.1:8080/api/v1/oauth/callback":         true,
		"http://localhost:8080/api/v1/oauth/callback":         false,
		"https://127.0.0.1:8080/api/v1/oauth/callback":        false,
		"https://substrate.example.com/api/v1/oauth/callback": false,
		"": false,
	} {
		if err := (&Client{CallbackURL: callback}).SIWCCallback(); (err == nil) != ok {
			t.Errorf("SIWCCallback(%q) = %v, want ok %t", callback, err, ok)
		}
	}
}
