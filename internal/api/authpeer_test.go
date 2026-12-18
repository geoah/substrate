package api

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func trustedAuthClients(c *Config) {
	c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32")}
	c.AuthPeerLimits = true
}

func TestAuthClientBurstIsSharedAcrossNames(t *testing.T) {
	t.Parallel()
	svc := &guardLoginSvc{stubService: &stubService{}}
	env := newStubEnvOn(t, svc, trustedAuthClients)
	for i := range globalBurst * 2 {
		rec := env.do(t, http.MethodPost, loginPath, "", loginBody(fmt.Sprintf("user%d.example.com", i), "wrong", "000000"),
			"X-Forwarded-For", fmt.Sprintf("203.0.113.%d, 192.0.2.1", i))
		if i >= authPeerBurst {
			wantErrorCode(t, rec, http.StatusTooManyRequests, codeRateLimited)
		}
	}
	if got := svc.logins.Load(); got != authPeerBurst {
		t.Fatalf("first client reached login %d times", got)
	}
	// A second client behind the same proxy can still reach login.
	env.do(t, http.MethodPost, loginPath, "", loginBody("second.example.com", "wrong", "000000"),
		"X-Forwarded-For", "192.0.2.2")
	if got := svc.logins.Load(); got != authPeerBurst+1 {
		t.Fatalf("second client was blocked, saw %d logins", got)
	}
}

type lookupCounter struct {
	*stubService
	count atomic.Int32
}

func (s *lookupCounter) Authenticate(ctx context.Context, secret string) (substrate.Dataset, substrate.TokenInfo, error) {
	s.count.Add(1)
	return s.stubService.Authenticate(ctx, secret)
}

func TestAuthClientBearerBudget(t *testing.T) {
	t.Parallel()
	svc := &lookupCounter{stubService: &stubService{ds: stubDataset{}}}
	env := newStubEnvOn(t, svc, trustedAuthClients)
	const hdr = "X-Forwarded-For"
	const client = "192.0.2.1"
	for range bearerPeerBurst + 1 {
		wantStatus(t, env.do(t, http.MethodGet, pacedPath, stubToken, nil, hdr, client), http.StatusBadRequest)
	}
	for range bearerPeerBurst {
		wantStatus(t, env.do(t, http.MethodGet, pacedPath, "invalid", nil, hdr, client), http.StatusUnauthorized)
	}
	before := svc.count.Load()
	limited := env.do(t, http.MethodGet, pacedPath, "invalid", nil, hdr, client)
	wantErrorCode(t, limited, http.StatusTooManyRequests, codeRateLimited)
	if svc.count.Load() != before || limited.Header().Get("Retry-After") == "" {
		t.Error("expected a paced response before the lookup, with a retry time")
	}
	wantStatus(t, env.do(t, http.MethodGet, pacedPath, stubToken, nil, hdr, "192.0.2.2"), http.StatusBadRequest)
	env.clock.advance(defaultAuthInterval)
	wantStatus(t, env.do(t, http.MethodGet, pacedPath, stubToken, nil, hdr, client), http.StatusBadRequest)
}

func TestAuthClientLimitsAreOptIn(t *testing.T) {
	t.Parallel()
	env := newStubEnv(t, nil)
	for range bearerPeerBurst + 1 {
		wantStatus(t, env.do(t, http.MethodGet, pacedPath, "invalid", nil), http.StatusUnauthorized)
	}
}
