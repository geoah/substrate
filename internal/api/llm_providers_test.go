package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

type llmProviderStubDataset struct {
	stubDataset
	oauthOut  substrate.LLMProviderOAuthStart
	discOut   substrate.LLMProviderDisconnect
	modelsOut substrate.LLMProviderDiscoverModels
	verifyOut substrate.LLMProviderVerify
	lastSync  bool
}

func (m *llmProviderStubDataset) StartLLMProviderOAuth(_ context.Context, _ substrate.Actor, _ string) (substrate.LLMProviderOAuthStart, error) {
	return m.oauthOut, nil
}

func (m *llmProviderStubDataset) DisconnectLLMProvider(_ context.Context, _ substrate.Actor, id string) (substrate.LLMProviderDisconnect, error) {
	out := m.discOut
	out.ID = id
	return out, nil
}

func (m *llmProviderStubDataset) DiscoverLLMProviderModels(_ context.Context, _ substrate.Actor, id string) (substrate.LLMProviderDiscoverModels, error) {
	out := m.modelsOut
	out.ID = id
	if out.DiscoveredAt.IsZero() {
		out.DiscoveredAt = time.Now().UTC()
	}
	return out, nil
}

func (m *llmProviderStubDataset) VerifyLLMProvider(_ context.Context, _ substrate.Actor, id string, in substrate.LLMProviderVerifyInput) (substrate.LLMProviderVerify, error) {
	m.lastSync = in.SyncModels
	out := m.verifyOut
	out.ID = id
	return out, nil
}

func TestLLMProviderRoutes(t *testing.T) {
	t.Parallel()
	stub := &llmProviderStubDataset{
		oauthOut: substrate.LLMProviderOAuthStart{AuthorizeURL: "https://auth.openai.com/api/accounts/authorize?state=abc"},
		discOut:  substrate.LLMProviderDisconnect{Status: "disconnected", RemoteRevoked: true},
		modelsOut: substrate.LLMProviderDiscoverModels{
			Models: []substrate.LLMProviderDiscoveredModel{{ID: "gpt-6.3-astra", RecordID: "chatgpt-personal:gpt-6.3-astra"}},
		},
		verifyOut: substrate.LLMProviderVerify{OK: true, BillingMode: "plancredits", Status: "ready"},
	}
	env := newStubEnv(t, stub)

	// oauth/start sets no-store and returns authorizeURL.
	rec := env.do(t, http.MethodPost, "/api/v1/llm/providers/chatgpt-personal/oauth/start", stubToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("oauth/start = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("oauth/start Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	if got := decodeJSON[substrate.LLMProviderOAuthStart](t, rec); got.AuthorizeURL != stub.oauthOut.AuthorizeURL {
		t.Fatalf("authorizeURL = %q", got.AuthorizeURL)
	}

	// disconnect returns status and remoteRevoked.
	rec = env.do(t, http.MethodPost, "/api/v1/llm/providers/chatgpt-personal/disconnect", stubToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect = %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[substrate.LLMProviderDisconnect](t, rec); got.ID != "chatgpt-personal" || !got.RemoteRevoked {
		t.Fatalf("disconnect payload = %+v", got)
	}

	// models/discover returns discovered models.
	rec = env.do(t, http.MethodPost, "/api/v1/llm/providers/chatgpt-personal/models/discover", stubToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("models/discover = %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[substrate.LLMProviderDiscoverModels](t, rec); len(got.Models) != 1 || got.Models[0].ID != "gpt-6.3-astra" {
		t.Fatalf("discover payload = %+v", got)
	}

	// verify accepts empty body and explicit syncModels body, rejects malformed JSON.
	rec = env.do(t, http.MethodPost, "/api/v1/llm/providers/claude-personal/verify", stubToken, nil)
	if rec.Code != http.StatusOK || stub.lastSync {
		t.Fatalf("verify empty = %d sync=%v body=%s", rec.Code, stub.lastSync, rec.Body.String())
	}
	rec = env.do(t, http.MethodPost, "/api/v1/llm/providers/claude-personal/verify", stubToken, map[string]any{"syncModels": true})
	if rec.Code != http.StatusOK || !stub.lastSync {
		t.Fatalf("verify syncModels = %d sync=%v body=%s", rec.Code, stub.lastSync, rec.Body.String())
	}
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/llm/providers/claude-personal/verify", strings.NewReader("{invalid"))
	badReq.Header.Set("Authorization", "Bearer "+stubToken)
	rec = httptest.NewRecorder()
	env.h.ServeHTTP(rec, badReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("verify bad json = %d, want 400", rec.Code)
	}
}

func TestLLMProviderScopedAndAssistantRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := &scopedDataset{}
	if _, err := s.StartLLMProviderOAuth(ctx, substrate.ActorPerson, "p"); err == nil {
		t.Fatal("scoped StartLLMProviderOAuth allowed")
	}
	if _, err := s.DisconnectLLMProvider(ctx, substrate.ActorPerson, "p"); err == nil {
		t.Fatal("scoped DisconnectLLMProvider allowed")
	}
	if _, err := s.DiscoverLLMProviderModels(ctx, substrate.ActorPerson, "p"); err == nil {
		t.Fatal("scoped DiscoverLLMProviderModels allowed")
	}
	if _, err := s.VerifyLLMProvider(ctx, substrate.ActorPerson, "p", substrate.LLMProviderVerifyInput{}); err == nil {
		t.Fatal("scoped VerifyLLMProvider allowed")
	}

	a := &assistantDataset{}
	if _, err := a.StartLLMProviderOAuth(ctx, substrate.ActorPerson, "p"); err == nil {
		t.Fatal("assistant StartLLMProviderOAuth allowed")
	}
	if _, err := a.DisconnectLLMProvider(ctx, substrate.ActorPerson, "p"); err == nil {
		t.Fatal("assistant DisconnectLLMProvider allowed")
	}
	if _, err := a.DiscoverLLMProviderModels(ctx, substrate.ActorPerson, "p"); err == nil {
		t.Fatal("assistant DiscoverLLMProviderModels allowed")
	}
	if _, err := a.VerifyLLMProvider(ctx, substrate.ActorPerson, "p", substrate.LLMProviderVerifyInput{}); err == nil {
		t.Fatal("assistant VerifyLLMProvider allowed")
	}
}
