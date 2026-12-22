package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
)

// The scoped dataset refuses the read itself too, so a route that ever moves
// into the scoped surface does not hand it out. The stub under it answers
// nothing, so a read that reached it would panic.
func TestScopedDatasetRefusesOperatorDefaults(t *testing.T) {
	ds := newScopedDataset(stubDataset{}, scope.Grant{}, substrate.Actor("app:example.com"))
	if _, err := ds.OperatorDefaults(t.Context()); err == nil {
		t.Fatal("the scoped dataset answered the operator defaults read")
	}
}

// Discovery lists operatorDefaults only where the server booted with a
// defaults file.
func TestDiscoveryListsOperatorDefaultsOnlyWithADefaultsFile(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		env := newStubEnv(t, nil, func(c *Config) { c.OperatorDefaults = loaded })
		rec := env.do(t, http.MethodGet, "/.well-known/substrate/server.json", "", nil)
		wantStatus(t, rec, http.StatusOK)
		var doc struct {
			Features []featureInfo `json:"features"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		has := slices.ContainsFunc(doc.Features, func(f featureInfo) bool { return f.Name == "operatorDefaults" })
		if has != loaded {
			t.Fatalf("defaults file %v: operatorDefaults listed = %v", loaded, has)
		}
	}
}

// A call past the allowance answers 403 guard with the quota reason, so a
// client tells it from every other guard.
func TestAllowanceRefusalCarriesTheQuotaReason(t *testing.T) {
	status, p := problemFor(fmt.Errorf("agent x: llm: %w: today's allowance from Example is used up", substrate.ErrAllowance))
	if status != http.StatusForbidden || p.Code != codeGuard || p.Reason != substrate.ReasonQuota {
		t.Fatalf("problem = %d %+v", status, p)
	}
	if _, p := problemFor(fmt.Errorf("%w: spend cap", substrate.ErrGuard)); p.Reason != "" {
		t.Fatalf("a plain guard carries reason %q", p.Reason)
	}
}

// A refusal at one of the person's own spend caps carries which cap and when
// it lets a run start again, in the same fields, on every transport. Its
// words stay the server's own: they are the person's figures.
func TestSpendCapRefusalAcrossTransports(t *testing.T) {
	for _, tc := range []substrate.AllowanceLimit{
		{LimitKind: substrate.LimitAgentCap, RetryAt: "2027-01-01T10:00:00Z"},
		{LimitKind: substrate.LimitAgentCap},
		{LimitKind: substrate.LimitRepositoryCap, RetryAt: "2027-01-01T10:00:00Z"},
		{LimitKind: substrate.LimitCapUnreadable},
	} {
		err := fmt.Errorf("agent x: %w", &substrate.SpendCapError{AllowanceLimit: tc, Message: "spend cap reached"})
		message := err.Error()
		status, p := problemFor(err)
		ev := errorEvent(err)
		voice := voiceStartError(err)
		if status != http.StatusForbidden || p.Code != codeGuard || p.Reason != substrate.ReasonSpendCap || p.Message != message || p.AllowanceLimit != tc {
			t.Fatalf("HTTP refusal = %d %+v", status, p)
		}
		if ev.Kind != substrate.AgentEventError || ev.Code != codeGuard || ev.Cause != "" || ev.AllowanceLimit != tc || ev.Error != message {
			t.Fatalf("stream refusal = %+v", ev)
		}
		if !voice.Fatal || voice.Reason != p.Reason || voice.Code != p.Code || voice.Message != message || voice.AllowanceLimit != tc {
			t.Fatalf("voice refusal = %+v", voice)
		}
	}
	if _, p := problemFor(fmt.Errorf("agent x: %w", substrate.ErrSpendCap)); p.Reason != substrate.ReasonSpendCap || p.AllowanceLimit != (substrate.AllowanceLimit{}) {
		t.Fatalf("a cap refusal without its limit = %+v", p)
	}
}

func TestAllowanceRefusalAcrossTransports(t *testing.T) {
	for _, tc := range []substrate.AllowanceLimit{
		{LimitKind: substrate.LimitSharedTokens, RetryAt: "2027-01-01T00:00:00Z"},
		{LimitKind: substrate.LimitConcurrent},
		{LimitKind: substrate.LimitPaused},
	} {
		const message = "The service cannot cover this call."
		err := &substrate.AgentFailure{Cause: substrate.CauseAllowanceSpent, Err: fmt.Errorf("internal detail: %w", &substrate.AllowanceError{AllowanceLimit: tc, Message: message})}
		status, p := problemFor(err)
		ev := errorEvent(err)
		voice := voiceStartError(err)
		if status != http.StatusForbidden || p.Code != codeGuard || p.Reason != substrate.ReasonQuota || p.Message != message || p.AllowanceLimit != tc {
			t.Fatalf("HTTP refusal = %+v", p)
		}
		if ev.Kind != substrate.AgentEventError || ev.Cause != substrate.CauseAllowanceSpent || ev.AllowanceLimit != tc || ev.Error != message {
			t.Fatalf("stream refusal = %+v", ev)
		}
		if !voice.Fatal || voice.Reason != p.Reason || voice.Code != p.Code || voice.Message != message || voice.AllowanceLimit != tc {
			t.Fatalf("voice refusal = %+v", voice)
		}
		for _, response := range []any{p, ev, voice} {
			data, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			_, hasTime := fields["retryAt"]
			if fields["limitKind"] != tc.LimitKind || hasTime != (tc.RetryAt != "") {
				t.Fatalf("wrong quota fields: %s", data)
			}
		}
	}
}
