package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

type llmProviderStubDataset struct {
	stubDataset
	verifyOut substrate.LLMProviderVerify
	lastSync  bool
}

func (m *llmProviderStubDataset) VerifyLLMProvider(_ context.Context, _ substrate.Actor, id string, in substrate.LLMProviderVerifyInput) (substrate.LLMProviderVerify, error) {
	m.lastSync = in.SyncModels
	out := m.verifyOut
	out.ID = id
	return out, nil
}

func TestLLMProviderVerifyRoute(t *testing.T) {
	t.Parallel()
	stub := &llmProviderStubDataset{
		verifyOut: substrate.LLMProviderVerify{OK: true, BillingMode: "plancredits", Status: "ready"},
	}
	env := newStubEnv(t, stub)

	// verify accepts empty body and explicit syncModels body, rejects malformed JSON.
	rec := env.do(t, http.MethodPost, "/api/v1/llm/providers/claude-personal/verify", stubToken, nil)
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
	if _, err := s.VerifyLLMProvider(ctx, substrate.ActorPerson, "p", substrate.LLMProviderVerifyInput{}); err == nil {
		t.Fatal("scoped VerifyLLMProvider allowed")
	}

	a := &assistantDataset{}
	if _, err := a.VerifyLLMProvider(ctx, substrate.ActorPerson, "p", substrate.LLMProviderVerifyInput{}); err == nil {
		t.Fatal("assistant VerifyLLMProvider allowed")
	}
}
