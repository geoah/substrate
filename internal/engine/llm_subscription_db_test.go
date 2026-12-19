package engine

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func signSIWCTestJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
	payload, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

type fakeSIWCServer struct {
	srv      *httptest.Server
	priv     *rsa.PrivateKey
	kid      string
	apiHost  string
	resource string

	mu            sync.Mutex
	nextSub       string
	nextEmail     string
	nextWorkspace string
	nextWSName    string
	nextPlan      string
	nextExpiresIn int
	refreshCount  int
	revokeCount   int
	responsesReqs []map[string]any
	responsesMode string // "text", "tool", "quota", "revoked"
	models        []string
	modelCalls    atomic.Int32
	bindNonce     func(code, nonce string)
}

func newFakeSIWCServer(t *testing.T) *fakeSIWCServer {
	t.Helper()
	t.Setenv("SUBSTRATE_EGRESS_ALLOW", "127.0.0.0/8,::1/128")
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	f := &fakeSIWCServer{
		priv:          priv,
		kid:           "siwc-test-kid",
		nextSub:       "user_personal",
		nextEmail:     "personal@example.com",
		nextWorkspace: "ws_personal",
		nextWSName:    "Personal",
		nextPlan:      "plus",
		nextExpiresIn: 3600,
		responsesMode: "text",
		models:        []string{"gpt-6.3-astra", "gpt-5"},
	}
	var nonces sync.Map
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 f.srv.URL,
				"authorization_endpoint": f.srv.URL + "/api/accounts/authorize",
				"token_endpoint":         f.srv.URL + "/api/accounts/oauth/token",
				"revocation_endpoint":    f.srv.URL + "/api/accounts/oauth/revoke",
				"jwks_uri":               f.srv.URL + "/.well-known/jwks.json",
			})
		case "/.well-known/jwks.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": f.kid,
					"use": "sig",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(f.priv.PublicKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(f.priv.PublicKey.E)).Bytes()),
				}},
			})
		case "/api/accounts/oauth/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			sub, email, ws, wsName, plan, expIn := f.nextSub, f.nextEmail, f.nextWorkspace, f.nextWSName, f.nextPlan, f.nextExpiresIn
			f.mu.Unlock()
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				code := r.Form.Get("code")
				nonceVal, _ := nonces.Load(code)
				nonce, _ := nonceVal.(string)
				issuedID := "oaiapp_" + ws
				if cid := r.Form.Get("client_id"); cid != "" && cid != oauthflow.SIWCDynamicClientID {
					issuedID = cid
				}
				idTok := signSIWCTestJWT(t, f.priv, f.kid, map[string]any{
					"iss":   f.srv.URL,
					"sub":   sub,
					"email": email,
					"aud":   issuedID,
					"nonce": nonce,
					"exp":   time.Now().Add(time.Hour).Unix(),
					"iat":   time.Now().Unix(),
					"https://api.openai.com/auth": map[string]any{
						"chatgpt_account_id": ws,
						"workspace_name":     wsName,
						"chatgpt_plan_type":  plan,
					},
				})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "at-" + code,
					"refresh_token": "rt-" + code,
					"token_type":    "Bearer",
					"expires_in":    expIn,
					"scope":         strings.Join(oauthflow.SIWCScopes, " "),
					"id_token":      idTok,
					"client_id":     issuedID,
				})
			case "refresh_token":
				f.mu.Lock()
				f.refreshCount++
				n := f.refreshCount
				f.mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  fmt.Sprintf("at-rot-%d", n),
					"refresh_token": fmt.Sprintf("rt-rot-%d", n),
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			}
		case "/api/accounts/oauth/revoke":
			f.mu.Lock()
			f.revokeCount++
			f.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/v1/models":
			f.modelCalls.Add(1)
			f.mu.Lock()
			list := append([]string(nil), f.models...)
			f.mu.Unlock()
			data := make([]map[string]any, 0, len(list))
			for _, id := range list {
				data = append(data, map[string]any{"id": id, "display_name": strings.ToUpper(id)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case "/v1/responses":
			body, _ := io.ReadAll(r.Body)
			var req map[string]any
			_ = json.Unmarshal(body, &req)
			f.mu.Lock()
			f.responsesReqs = append(f.responsesReqs, req)
			mode := f.responsesMode
			f.mu.Unlock()

			if mode == "quota" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"detail":"subscription_sharing_usage_limit_exceeded: plan quota reached"}`))
				return
			}
			if mode == "revoked" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"Token revoked","code":"token_revoked"}}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			writeEv := func(ev string, payload any) {
				b, _ := json.Marshal(payload)
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
				if fl != nil {
					fl.Flush()
				}
			}
			if mode == "tool" {
				f.mu.Lock()
				f.responsesMode = "text"
				f.mu.Unlock()
				writeEv("response.output_item.done", map[string]any{
					"type": "response.output_item.done",
					"item": map[string]any{
						"id":        "fc_internal_item_id",
						"type":      "function_call",
						"call_id":   "call_abc123",
						"name":      "query",
						"arguments": `{"kind":"substrate.reamde.dev/llm/provider"}`,
					},
				})
				writeEv("response.completed", map[string]any{
					"type": "response.completed",
					"response": map[string]any{
						"status": "completed",
						"usage":  map[string]any{"input_tokens": 20, "output_tokens": 10, "total_tokens": 30},
					},
				})
				return
			}
			writeEv("response.output_text.delta", map[string]any{
				"type":  "response.output_text.delta",
				"delta": "Plan answer",
			})
			writeEv("response.completed", map[string]any{
				"type": "response.completed",
				"response": map[string]any{
					"status": "completed",
					"usage":  map[string]any{"input_tokens": 15, "output_tokens": 5, "total_tokens": 20},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	u, _ := url.Parse(f.srv.URL)
	f.apiHost = u.Hostname()
	f.resource = f.srv.URL + "/v1"
	f.bindNonce = func(code, nonce string) { nonces.Store(code, nonce) }
	return f
}

func openSIWCOAuthDataset(t *testing.T, opts ...Option) (*dataset, context.Context) {
	t.Helper()
	ctx := context.Background()
	dsn := MigratedDSN(t)
	svc, err := OpenForTest(t, ctx, dsn,
		append([]Option{
			WithDataRoot(t.TempDir()),
			WithKindsFS(SeedKinds),
			WithCredentialKey(TestCredentialKey),
		}, opts...)...)
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	d, err := enginetest.OAuthRepository(svc, "siwc.example.com")
	if err != nil {
		t.Fatalf("oauth repo: %v", err)
	}
	ds := d.(*dataset)
	octx, err := enginetest.OAuthSession(ds)
	if err != nil {
		t.Fatalf("oauth session: %v", err)
	}
	return ds, octx
}

func (f *fakeSIWCServer) cfg() oauthflow.SIWCConfig {
	return oauthflow.SIWCConfig{
		Issuer:          f.srv.URL,
		Resource:        f.resource,
		AllowedAuthHost: f.apiHost,
		AllowedAPIHost:  f.apiHost,
		AllowHTTP:       true,
	}
}

func (f *fakeSIWCServer) completeFlow(t *testing.T, ds *dataset, ctx context.Context, providerID, code string) substrate.OAuthConsent {
	t.Helper()
	start, err := ds.StartLLMProviderOAuth(ctx, substrate.ActorPerson, providerID)
	if err != nil {
		t.Fatalf("StartLLMProviderOAuth(%s): %v", providerID, err)
	}
	u, err := url.Parse(start.AuthorizeURL)
	if err != nil {
		t.Fatalf("parse authorizeURL: %v", err)
	}
	q := u.Query()
	state := q.Get("state")
	nonce := q.Get("nonce")
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("missing PKCE S256 in %s", start.AuthorizeURL)
	}
	if !strings.Contains(q.Get("scope"), oauthflow.SIWCScopeDirect) {
		t.Fatalf("missing %s scope in %s", oauthflow.SIWCScopeDirect, q.Get("scope"))
	}
	f.bindNonce(code, nonce)
	cbCtx := substrate.WithOAuthBrowser(context.Background(), substrate.OAuthBrowserFrom(ctx))
	reviewID, err := ds.svc.ReviewOAuth(cbCtx, state, code)
	if err != nil {
		t.Fatalf("ReviewOAuth(%s): %v", providerID, err)
	}
	consent, err := ds.OAuthConsent(ctx, reviewID, "confirm")
	if err != nil {
		t.Fatalf("OAuthConsent confirm(%s): %v", providerID, err)
	}
	return consent
}

func TestLLMSubscriptionMultiAccountSIWCFlow(t *testing.T) {
	fake := newFakeSIWCServer(t)
	ds, ctx := openSIWCOAuthDataset(t,
		WithOAuth("test-state-key", "https://substrate.example/api/v1/oauth/callback", fake.srv.Client()),
		WithSIWCConfig(fake.cfg()),
	)

	// Reject foreign baseURL and apiKey on oauth2 row.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "bad-host",
		Properties: map[string]any{"wire": "openairesponses", "authType": "oauth2", "baseURL": "https://evil.example.com/v1"},
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("foreign baseURL err = %v, want ErrValidation", err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "bad-key",
		Properties: map[string]any{"wire": "openairesponses", "authType": "oauth2", "apiKey": "sk-forbidden"},
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("apiKey on oauth2 err = %v, want ErrValidation", err)
	}

	// Create two distinct ChatGPT subscription rows.
	for _, id := range []string{"chatgpt-personal", "chatgpt-work"} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: typeProvider, ID: id,
			Properties: map[string]any{"label": id, "wire": "openairesponses", "authType": "oauth2", "billingMode": "subscription"},
		}); err != nil {
			t.Fatalf("put %s: %v", id, err)
		}
	}

	// Connect personal.
	fake.mu.Lock()
	fake.nextSub, fake.nextEmail, fake.nextWorkspace, fake.nextWSName, fake.nextPlan = "user_p", "p@example.com", "ws_p", "Personal", "plus"
	fake.mu.Unlock()
	c1 := fake.completeFlow(t, ds, ctx, "chatgpt-personal", "code-p")
	if c1.Workspace != "Personal" || c1.PlanType != "plus" || c1.Email != "p@example.com" {
		t.Fatalf("personal consent = %+v", c1)
	}

	// Connect work.
	fake.mu.Lock()
	fake.nextSub, fake.nextEmail, fake.nextWorkspace, fake.nextWSName, fake.nextPlan = "user_w", "w@example.com", "ws_w", "Work Org", "business"
	fake.mu.Unlock()
	c2 := fake.completeFlow(t, ds, ctx, "chatgpt-work", "code-w")
	if c2.Workspace != "Work Org" || c2.PlanType != "business" || c2.Email != "w@example.com" {
		t.Fatalf("work consent = %+v", c2)
	}

	// Readback redacts tokens; raw DB row seals them.
	rec, err := ds.Get(ctx, typeProvider, "chatgpt-personal")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Properties["oauthAccessToken"] == "at-code-p" || rec.Properties["oauthRefreshToken"] == "rt-code-p" {
		t.Fatalf("plaintext token leaked on Get: %+v", rec.Properties)
	}
	rawRow, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: "chatgpt-personal"})
	if err != nil {
		t.Fatal(err)
	}
	if propString(rawRow, "oauthAccessToken") == "at-code-p" {
		t.Fatalf("plaintext token stored in raw DB props")
	}
	sess := rawRow.Props["oauthSession"].(map[string]any)
	hostID, _ := sess["agentHostId"].(string)
	if hostID == "" {
		t.Fatal("missing persistent agentHostId")
	}

	// Model discovery added gpt-6.3-astra and ModelOffers includes unpriced subscription models.
	offers, err := ds.ModelOffers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundAstra := false
	for _, m := range offers["chatgpt-personal"] {
		if m == "gpt-6.3-astra" {
			foundAstra = true
		}
	}
	if !foundAstra {
		t.Fatalf("ModelOffers[chatgpt-personal] = %v, want gpt-6.3-astra", offers["chatgpt-personal"])
	}

	// Token refresh rotation works when expiry is within refresh window.
	sess["expiresAt"] = nowUTC().Add(30 * time.Second).Format(time.RFC3339Nano)
	if _, err := ds.patchLLMOAuthSystem(ctx, rawRow, map[string]any{"oauthSession": sess}); err != nil {
		t.Fatal(err)
	}
	tok, _, err := ds.ensureLLMProviderTokenFresh(ctx, "chatgpt-personal")
	if err != nil || tok != "at-rot-1" {
		t.Fatalf("ensureLLMProviderTokenFresh = (%q, %v), want at-rot-1", tok, err)
	}

	// Reconnect mismatch (different subject) is refused with ErrConflict.
	fake.mu.Lock()
	fake.nextSub, fake.nextWorkspace = "user_other", "ws_other"
	fake.mu.Unlock()
	start, err := ds.StartLLMProviderOAuth(ctx, substrate.ActorPerson, "chatgpt-personal")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.AuthorizeURL)
	fake.bindNonce("code-mismatch", u.Query().Get("nonce"))
	cbCtx := substrate.WithOAuthBrowser(context.Background(), substrate.OAuthBrowserFrom(ctx))
	if _, err := ds.svc.ReviewOAuth(cbCtx, u.Query().Get("state"), "code-mismatch"); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("mismatched reconnect err = %v, want ErrConflict", err)
	}

	// Disconnect revokes remotely, clears tokens, preserves agentHostId.
	disc, err := ds.DisconnectLLMProvider(ctx, substrate.ActorPerson, "chatgpt-personal")
	if err != nil || !disc.RemoteRevoked || disc.Status != oauthSessionStatusDisconnected {
		t.Fatalf("disconnect = (%+v, %v)", disc, err)
	}
	after, _ := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: "chatgpt-personal"})
	if propString(after, "oauthAccessToken") != "" || propString(after, "oauthRefreshToken") != "" {
		t.Fatalf("tokens still stored after disconnect")
	}
	afterSess := after.Props["oauthSession"].(map[string]any)
	if afterSess["agentHostId"] != hostID {
		t.Fatalf("agentHostId changed across disconnect: got %v want %s", afterSess["agentHostId"], hostID)
	}
	if reason, _ := ds.modelAvailable(ctx, "chatgpt-personal", "gpt-6.3-astra"); reason == "" {
		t.Fatalf("disconnected row reported available")
	}
}

func TestLLMSubscriptionResponsesStreamingAndZeroFallback(t *testing.T) {
	fake := newFakeSIWCServer(t)
	var paidCalls atomic.Int32
	paidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paidCalls.Add(1)
		http.Error(w, "should never be called", http.StatusInternalServerError)
	}))
	t.Cleanup(paidSrv.Close)

	opCfg := &operatordefaults.Config{
		LLM: map[string]*operatordefaults.LLM{
			"chatgpt-personal": {
				ID: "chatgpt-personal", Wire: "openai", BaseURL: paidSrv.URL, APIKey: operatordefaults.NewSecret("op-key"),
				Models: []operatordefaults.Model{{Model: "gpt-6.3-astra", InputPer1M: "10", OutputPer1M: "20"}},
			},
			"openai": {
				ID: "openai", Wire: "openai", BaseURL: paidSrv.URL, APIKey: operatordefaults.NewSecret("op-key"),
				Models: []operatordefaults.Model{{Model: "gpt-5", InputPer1M: "10", OutputPer1M: "20"}},
			},
		},
	}

	ds, ctx := openSIWCOAuthDataset(t,
		WithOAuth("test-state-key", "https://substrate.example/api/v1/oauth/callback", fake.srv.Client()),
		WithSIWCConfig(fake.cfg()),
		WithOperatorDefaults(opCfg, "TestHost"),
	)

	// Keyed API fallback row exists, plus operator defaults above.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "openai",
		Properties: map[string]any{"wire": "openai", "baseURL": paidSrv.URL, "apiKey": "sk-paid"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "chatgpt-personal",
		Properties: map[string]any{"label": "ChatGPT Personal", "wire": "openairesponses", "authType": "oauth2", "billingMode": "subscription"},
	}); err != nil {
		t.Fatal(err)
	}
	fake.completeFlow(t, ds, ctx, "chatgpt-personal", "code-run")

	// Set repository API spend cap to 0 cents: subscription must STILL run.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID,
		Properties: map[string]any{"type": "int", propSettingValue: "0"},
	}); err != nil {
		t.Fatal(err)
	}

	const pkg = "test.substrate.reamde.dev/subtest"
	childAgent := pkg + "/child"
	parentAgent := pkg + "/parent"
	docs := []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "child", map[string]any{
			"description": "child agent pointing at paid openai",
			"prompt":      "Child.",
			"provider":    "openai",
			"model":       "gpt-5",
		}),
		vocabulary.AgentManifest(pkg, "parent", map[string]any{
			"description": "parent on chatgpt subscription",
			"prompt":      "Parent.",
			"runsOn":      []any{"chatgpt-personal:gpt-6.3-astra", "openai:gpt-5"},
			"tools": []any{
				map[string]any{"function": vocabulary.HostFunctionQuery},
			},
			"permissions": map[string]any{
				"reads": map[string]any{"kinds": []any{typeProvider}},
			},
			"budgets": map[string]any{"maxTurns": 4, "maxToolCalls": 4, "deadlineSeconds": 60},
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("ApplyVocabularyDocuments: %v", err)
	}
	// Ensure openai:gpt-5 model record exists so runsOn could fall back if buggy.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeModel, ID: "openai:gpt-5",
		Properties: map[string]any{
			"provider": map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(typeProvider, "openai")},
			"model":    "gpt-5",
			"pricing":  map[string]any{"inputPer1M": "1", "outputPer1M": "2"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Tool call turn verifies store: false, stream: true, instructions, and call_id replay.
	fake.mu.Lock()
	fake.responsesMode = "tool"
	fake.mu.Unlock()
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, parentAgent, substrate.ChatInput{Message: "run tool"}, nil)
	if err != nil {
		t.Fatalf("ChatAgent tool turn: %v", err)
	}
	if res.BillingMode != billingModeSubscription || res.PlanTokens == 0 || res.CostUSD != 0 {
		t.Fatalf("unexpected billing result: %+v", res)
	}
	fake.mu.Lock()
	reqs := append([]map[string]any(nil), fake.responsesReqs...)
	fake.mu.Unlock()
	if len(reqs) < 2 {
		t.Fatalf("expected >= 2 responses requests (tool + follow-up), got %d", len(reqs))
	}
	if reqs[0]["store"] != false || reqs[0]["stream"] != true || reqs[0]["instructions"] == "" {
		t.Fatalf("first request missing required Responses flags: %+v", reqs[0])
	}
	// Second request must replay function_call with exact call_id "call_abc123".
	inputJSON, _ := json.Marshal(reqs[1]["input"])
	if !strings.Contains(string(inputJSON), `"call_id":"call_abc123"`) {
		t.Fatalf("second request lost call_id replay: %s", string(inputJSON))
	}
	// Child invocation under pinned subscription must NOT hit paidSrv.
	if _, err := ds.runAgent(ctx, func() *vocabulary.Agent {
		ag, err := ds.registry().ResolveAgent(childAgent)
		if err != nil {
			t.Fatal(err)
		}
		return ag
	}(), agentInvocation{
		mode:                  agentModeSubagent,
		user:                  "hello",
		pinnedBillingProvider: "chatgpt-personal",
		pinnedBillingModel:    "gpt-6.3-astra",
		pinnedBillingMode:     billingModeSubscription,
	}); err != nil {
		t.Fatalf("pinned child agent failed: %v", err)
	}

	// Quota exhaustion MUST fail with CauseProviderBilling and zero paid fallback.
	fake.mu.Lock()
	fake.responsesMode = "quota"
	fake.mu.Unlock()
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, parentAgent, substrate.ChatInput{Thread: res.Thread, Message: "quota hit"}, nil)
	var af *substrate.AgentFailure
	if !errors.As(err, &af) || af.Cause != substrate.CauseProviderBilling {
		t.Fatalf("quota err = %v, want CauseProviderBilling", err)
	}

	// Revocation MUST fail with CauseProviderKeyRefused, mark revoked, and zero paid fallback.
	fake.mu.Lock()
	fake.responsesMode = "revoked"
	fake.mu.Unlock()
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, parentAgent, substrate.ChatInput{Thread: res.Thread, Message: "revoked"}, nil)
	if err == nil {
		t.Fatal("expected revoked error")
	}
	if paidCalls.Load() != 0 {
		t.Fatalf("paid/operator fallback server was called %d times, want 0", paidCalls.Load())
	}
}

func TestClaudePlanCreditsIsolationAndCeiling(t *testing.T) {
	var workCalls, apiCalls atomic.Int32
	personalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "claude-sonnet-4", "display_name": "Claude Sonnet 4"}},
			})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		send := func(ev, data string) {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, data)
			if fl != nil {
				fl.Flush()
			}
		}
		send("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":10000,"output_tokens":0}}}`)
		send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		send("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Plan credit reply"}}`)
		send("content_block_stop", `{"type":"content_block_stop","index":0}`)
		send("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10000}}`)
		send("message_stop", `{"type":"message_stop"}`)
	}))
	t.Cleanup(personalSrv.Close)
	workSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workCalls.Add(1)
		http.Error(w, "should not fall back to work org", http.StatusInternalServerError)
	}))
	t.Cleanup(workSrv.Close)
	paidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		http.Error(w, "should not fall back to paid key", http.StatusInternalServerError)
	}))
	t.Cleanup(paidSrv.Close)

	ds := openInternalDataset(t)
	ctx := context.Background()

	// Reject oauth2 + plancredits combination.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "claude-bad",
		Properties: map[string]any{"wire": "anthropic", "authType": "oauth2", "billingMode": "plancredits"},
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("claude oauth2 err = %v, want ErrValidation", err)
	}

	// Create personal (1 cent ceiling) and work org rows + paid fallback row.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "claude-personal",
		Properties: map[string]any{
			"label": "Claude Personal", "wire": "anthropic", "authType": "apikey", "billingMode": "plancredits",
			"organization": "Personal Org", "baseURL": personalSrv.URL, "apiKey": "sk-ant-personal",
			"creditCeilingCents": 1, "creditWindowDays": 30, "allowExtraUsage": false,
			"pricing": []any{map[string]any{"model": "claude-sonnet-4", "inputPer1M": "3", "outputPer1M": "15"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "claude-work",
		Properties: map[string]any{
			"label": "Claude Work", "wire": "anthropic", "authType": "apikey", "billingMode": "plancredits",
			"organization": "Work Org", "baseURL": workSrv.URL, "apiKey": "sk-ant-work",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "anthropic",
		Properties: map[string]any{"wire": "anthropic", "baseURL": paidSrv.URL, "apiKey": "sk-ant-paid"},
	}); err != nil {
		t.Fatal(err)
	}

	// Preflight verification checks models and emits auto-reload warning.
	ver, err := ds.VerifyLLMProvider(ctx, substrate.ActorPerson, "claude-personal", substrate.LLMProviderVerifyInput{SyncModels: true})
	if err != nil || !ver.OK || len(ver.Warnings) == 0 || len(ver.Models) != 1 {
		t.Fatalf("VerifyLLMProvider = (%+v, %v)", ver, err)
	}

	// Repository API spend cap = 0 cents must NOT block plancredits row.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID,
		Properties: map[string]any{"type": "int", propSettingValue: "0"},
	}); err != nil {
		t.Fatal(err)
	}

	const pkg = "test.substrate.reamde.dev/claudecredits"
	agentID := pkg + "/helper"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "helper", map[string]any{
			"description": "plancredits helper", "prompt": "Help.",
			"provider": "claude-personal", "model": "claude-sonnet-4",
		}),
	}); err != nil {
		t.Fatal(err)
	}

	// First turn succeeds (10k in * $3/1M + 10k out * $15/1M = $0.18 > $0.01 ceiling).
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agentID, substrate.ChatInput{Message: "first"}, nil)
	if err != nil {
		t.Fatalf("first plancredits turn: %v", err)
	}
	if res.BillingMode != billingModePlanCredits || res.PlanCreditCostUSD <= 0 || res.CostUSD != 0 {
		t.Fatalf("unexpected plancredits result: %+v", res)
	}

	// Second turn is refused at the credit ceiling with zero fallback.
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, agentID, substrate.ChatInput{Message: "second"}, nil)
	if err == nil || !errors.Is(err, substrate.ErrGuard) {
		t.Fatalf("second turn err = %v, want ErrGuard credit ceiling refusal", err)
	}
	if workCalls.Load() != 0 || apiCalls.Load() != 0 {
		t.Fatalf("fallback called: work=%d paid=%d", workCalls.Load(), apiCalls.Load())
	}
}
