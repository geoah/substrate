package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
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
			if rec.Header().Get("Retry-After") != "1" {
				t.Fatalf("missing or wrong retry time: %v", rec.Header())
			}
		} else {
			wantStatus(t, rec, http.StatusUnauthorized)
		}
	}
	if got := svc.logins.Load(); got != authPeerBurst {
		t.Fatalf("first client reached login %d times", got)
	}
	// The refused name and the global bucket still have credit for a
	// second client behind the same proxy.
	env.do(t, http.MethodPost, loginPath, "", loginBody(fmt.Sprintf("user%d.example.com", authPeerBurst), "wrong", "000000"),
		"X-Forwarded-For", "192.0.2.2")
	if got := svc.logins.Load(); got != authPeerBurst+1 {
		t.Fatalf("second client was blocked, saw %d logins", got)
	}
	env.clock.advance(defaultAuthInterval / authPeerBurst)
	rec := env.do(t, http.MethodPost, loginPath, "", loginBody("next.example.com", "wrong", "000000"),
		"X-Forwarded-For", "192.0.2.1")
	wantStatus(t, rec, http.StatusUnauthorized)
}

type lookupCounter struct {
	*stubService
	count atomic.Int32
}

func (s *lookupCounter) Authenticate(ctx context.Context, secret string) (substrate.Dataset, substrate.TokenInfo, error) {
	s.count.Add(1)
	if secret == "unavailable" {
		return nil, substrate.TokenInfo{}, substrate.ErrRestartRequired
	}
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
	// A service failure must leave the full allowance for bad credentials.
	wantErrorCode(t, env.do(t, http.MethodGet, pacedPath, "unavailable", nil, hdr, client), http.StatusServiceUnavailable, codeUnavailable)
	for range bearerPeerBurst {
		wantStatus(t, env.do(t, http.MethodGet, pacedPath, "invalid", nil, hdr, client), http.StatusUnauthorized)
	}
	before := svc.count.Load()
	for _, path := range []string{pacedPath, mcpPath, "/api/v1/voice/control"} {
		limited := env.do(t, http.MethodGet, path, stubToken, nil, hdr, client)
		wantErrorCode(t, limited, http.StatusTooManyRequests, codeRateLimited)
		if svc.count.Load() != before || limited.Header().Get("Retry-After") != "1" || limited.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s: expected a retry time before lookup and no credential challenge", path)
		}
	}
	wantStatus(t, env.do(t, http.MethodGet, mcpPath, "", nil, hdr, client), http.StatusUnauthorized)
	wantStatus(t, env.do(t, http.MethodGet, pacedPath, stubToken, nil, hdr, "192.0.2.2"), http.StatusBadRequest)
	env.clock.advance(defaultAuthInterval)
	wantStatus(t, env.do(t, http.MethodGet, pacedPath, stubToken, nil, hdr, client), http.StatusBadRequest)
}

func TestAuthClientLimitsAreOptIn(t *testing.T) {
	t.Parallel()
	for _, trust := range []bool{false, true} {
		env := newStubEnvOn(t, &guardLoginSvc{stubService: &stubService{}}, func(c *Config) {
			if trust {
				c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32")}
			}
		})
		for i := range globalBurst {
			rec := env.do(t, http.MethodPost, loginPath, "", loginBody(fmt.Sprintf("user%d.example.com", i), "wrong", "000000"),
				"X-Forwarded-For", "192.0.2.1")
			wantStatus(t, rec, http.StatusUnauthorized)
		}
		for range bearerPeerBurst + 1 {
			wantStatus(t, env.do(t, http.MethodGet, pacedPath, "invalid", nil, "X-Forwarded-For", "192.0.2.1"), http.StatusUnauthorized)
		}
	}
}

func TestAuthClientLimitsIgnoreUntrustedHeaders(t *testing.T) {
	t.Parallel()
	env := newStubEnv(t, nil, trustedAuthClients)
	for i := range bearerPeerBurst {
		rec := env.doFrom(t, fmt.Sprintf("198.51.100.1:%d", 1000+i), http.MethodGet, pacedPath, "invalid", nil,
			"X-Forwarded-For", fmt.Sprintf("192.0.2.%d", i))
		wantStatus(t, rec, http.StatusUnauthorized)
	}
	rec := env.doFrom(t, "198.51.100.1:2000", http.MethodGet, pacedPath, "invalid", nil)
	wantErrorCode(t, rec, http.StatusTooManyRequests, codeRateLimited)
}

func TestAuthClientLimitsWithoutAProxy(t *testing.T) {
	t.Parallel()
	env := newStubEnvOn(t, &guardLoginSvc{stubService: &stubService{}}, func(c *Config) {
		c.AuthPeerLimits = true
	})
	for i := range authPeerBurst - 1 {
		body := loginBody(fmt.Sprintf("user%d.example.com", i), "wrong", "000000")
		wantStatus(t, env.do(t, http.MethodPost, loginPath, "", body), http.StatusUnauthorized)
	}
	// The last attempt must still admit both halves of a registration.
	for _, path := range []string{registerEnrolPath, registerPath} {
		body := map[string]any{"identity": "new.example.com", "inviteCode": "wrong"}
		wantErrorCode(t, env.do(t, http.MethodPost, path, "", body), http.StatusUnauthorized, codeAuth)
	}
	body := loginBody("next.example.com", "wrong", "000000")
	rec := env.do(t, http.MethodPost, loginPath, "", body, "X-Forwarded-For", "192.0.2.1")
	wantErrorCode(t, rec, http.StatusTooManyRequests, codeRateLimited)
	rec = env.doFrom(t, "192.0.2.1:1234", http.MethodPost, loginPath, "", body)
	wantStatus(t, rec, http.StatusUnauthorized)
}

func TestMCPToolKeepsTheResolvedClient(t *testing.T) {
	t.Parallel()
	env := newStubEnv(t, nil, trustedAuthClients)
	const client = "192.0.2.1"
	for range bearerPeerBurst {
		wantStatus(t, env.do(t, http.MethodGet, pacedPath, "invalid", nil, "X-Forwarded-For", client), http.StatusUnauthorized)
	}
	outer := httptest.NewRequest(http.MethodPost, mcpPath, nil)
	outer.RemoteAddr = "10.0.0.1:1234"
	outer.Header.Set("Authorization", "Bearer "+stubToken)
	outer = outer.WithContext(context.WithValue(outer.Context(), ctxKeyPeer, client))
	door := doorAPI{h: &handler{router: env.h}, outer: outer}
	res := door.Do(outer.Context(), mcp.Request{Method: http.MethodGet, Path: recordsRoute})
	if res.Status != http.StatusTooManyRequests {
		t.Fatalf("tool request got %d, want the client's 429", res.Status)
	}
}
