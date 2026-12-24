package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// The door's guards: a per-IP, per-username
// and GLOBAL rate limit and a bounded body —
// all in front of the service, so a refused request never reaches it. What
// the pacing lets through to a real account is token_guard_db_test.go's.

const (
	registerPath      = "/register"
	registerEnrolPath = "/register/enroll"
	loginPath         = "/login"
)

func loginBody(identity, password, code string) map[string]any {
	return map[string]any{"identity": identity, "password": password, "totpCode": code}
}

// guardLoginSvc counts the logins that reach the service and refuses each,
// so a test of the door's pacing sees how many requests the limiter let
// through.
type guardLoginSvc struct {
	*stubService
	logins atomic.Int32
}

func (s *guardLoginSvc) Login(context.Context, substrate.LoginInput) (substrate.MintedToken, error) {
	s.logins.Add(1)
	return substrate.MintedToken{}, substrate.ErrAuth
}

func newGuardEnv(t *testing.T) (*testEnv, *guardLoginSvc) {
	t.Helper()
	svc := &guardLoginSvc{stubService: &stubService{}}
	return newStubEnvOn(t, svc), svc
}

func TestLoginRateLimitIgnoresSpoofedClientIPHeaders(t *testing.T) {
	env, svc := newGuardEnv(t)
	body := loginBody(stubRepository, "wrong", "000000")
	for i := range 30 {
		env.do(t, http.MethodPost, loginPath, "", body,
			"True-Client-IP", fmt.Sprintf("203.0.113.%d", i),
			"X-Real-IP", fmt.Sprintf("198.51.100.%d", i),
			"X-Forwarded-For", fmt.Sprintf("192.0.2.%d", i))
	}
	if n := svc.logins.Load(); n != 1 {
		t.Fatalf("Login called %d times; client-supplied IP headers must not vary the limiter key", n)
	}
}

func TestLoginRateLimitIsAlsoPerUsernameAcrossPeers(t *testing.T) {
	env, svc := newGuardEnv(t)
	body := loginBody(stubRepository, "wrong", "000000")
	for i := range 20 {
		env.doFrom(t, fmt.Sprintf("10.0.%d.%d:4321", i, i), http.MethodPost, loginPath, "", body)
	}
	if n := svc.logins.Load(); n != 1 {
		t.Fatalf("Login called %d times; one username must be limited across peers", n)
	}
}

// The GLOBAL key is what makes a spray across many usernames cost what a run
// at one costs: unknown spellings additionally share a single bucket, so they
// buy neither map growth nor extra attempts.
func TestLoginRateLimitIsGlobal(t *testing.T) {
	env, svc := newGuardEnv(t)
	for i := range 20 {
		env.doFrom(t, fmt.Sprintf("10.1.%d.%d:4321", i, i), http.MethodPost, loginPath, "",
			loginBody(strings.Repeat("x", 64)+fmt.Sprint(i), "wrong", "000000"))
	}
	if n := svc.logins.Load(); n != 1 {
		t.Fatalf("Login called %d times; a spray across usernames must share the global bucket", n)
	}
}

func TestAuthBodyIsBounded(t *testing.T) {
	env, svc := newGuardEnv(t)
	rec := env.do(t, http.MethodPost, loginPath, "", map[string]any{
		"identity": stubRepository, "password": strings.Repeat("a", 2<<20), "totpCode": "000000",
	})
	wantErrorCode(t, rec, http.StatusRequestEntityTooLarge, codeBadRequest)
	if n := svc.logins.Load(); n != 0 {
		t.Fatalf("Login called %d times; an oversized body must be refused", n)
	}
}

// A caller who spent their pace waits it out, however many other keys are
// charged meanwhile, and a caller who spent nothing is still let in. Every
// kind of key is held to both, with no global bucket slowing the flood.
func TestAFloodOfKeysFreesNobodyAndLocksOutNobody(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		prefix string
		cost   int
		burst  int
	}{
		{"user|", costRequest, 1},
		{"user|", costPaired, 2},
		{authPeerKey, costRequest, authPeerBurst},
		{bearerPeerKey, costRequest, bearerPeerBurst},
	} {
		t.Run(fmt.Sprintf("%s%d", tc.prefix, tc.cost), func(t *testing.T) {
			t.Parallel()
			clock := &testClock{t: time.Unix(1_700_000_000, 0)}
			l := newRateLimiter(defaultAuthInterval, clock.now)
			// Throttled callers: enough that forgetting any share of them shows.
			const throttled = 200
			for i := range throttled {
				for range tc.burst {
					if ok, _ := l.allow(tc.cost, fmt.Sprintf("%sthrottled-%d", tc.prefix, i)); !ok {
						t.Fatalf("caller %d was refused inside their own burst", i)
					}
				}
			}
			// All of it inside the callers' interval.
			for i := range 10_000 {
				key := fmt.Sprintf("%sflood-%d", tc.prefix, i)
				l.spare(tc.cost, key)
				l.allow(tc.cost, key)
				if i%1000 == 0 {
					clock.advance(time.Millisecond)
				}
			}
			for i := range throttled {
				if ok, wait := l.allow(tc.cost, fmt.Sprintf("%sthrottled-%d", tc.prefix, i)); ok || wait <= 0 {
					t.Fatalf("the flood freed throttled caller %d", i)
				}
			}
			const newcomers = 1000
			refused := 0
			for i := range newcomers {
				if !l.spare(tc.cost, fmt.Sprintf("%snewcomer-%d", tc.prefix, i)) {
					refused++
				}
			}
			if refused > newcomers/20 {
				t.Errorf("the flood locked out %d of %d first-time callers", refused, newcomers)
			}
			t.Logf("%d of %d newcomers refused", refused, newcomers)
			clock.advance(defaultAuthInterval)
			if ok, wait := l.allow(tc.cost, tc.prefix+"throttled-0"); !ok {
				t.Errorf("a throttled caller still waits %s after the whole interval", wait)
			}
		})
	}
}

// What a refused or merely asked-about key costs is nothing: it slows no
// other caller down.
func TestARefusedRequestSpendsNothing(t *testing.T) {
	t.Parallel()
	clock := &testClock{t: time.Unix(1_700_000_000, 0)}
	l := newRateLimiter(defaultAuthInterval, clock.now)
	l.allow(costRequest, "spent")
	before := l.full
	for i := range 1000 {
		key := fmt.Sprintf("name-%d", i)
		if ok, _ := l.allow(costRequest, "spent", key); ok {
			t.Fatal("a spent key paid")
		}
		l.spare(costRequest, key)
	}
	if l.full != before {
		t.Error("a refused request charged a key")
	}
}

// A reservation counts against calls running beside it, costs nothing once
// it is given back, and leaves nothing behind.
func TestAReservationIsHeldThenChargedOrReturned(t *testing.T) {
	t.Parallel()
	clock := &testClock{t: time.Unix(1_700_000_000, 0)}
	l := newRateLimiter(defaultAuthInterval, clock.now)
	key := bearerPeerKey + "192.0.2.1"
	for _, charge := range []bool{false, true} {
		for i := range bearerPeerBurst {
			if !l.reserve(costRequest, key) {
				t.Fatalf("charge %t: reservation %d refused inside the burst", charge, i)
			}
		}
		if l.reserve(costRequest, key) {
			t.Fatalf("charge %t: one more than the burst ran at once", charge)
		}
		for range bearerPeerBurst {
			l.release(costRequest, key, charge)
		}
		if len(l.held) != 0 {
			t.Fatalf("charge %t: %d finished reservations are kept", charge, len(l.held))
		}
	}
	if l.reserve(costRequest, key) {
		t.Fatal("a burst of charged lookups left credit")
	}
}

// The door under a flood of sign-ins for names nobody has: the throttled
// name stays throttled for every address, and somebody signing in for the
// first time from an address of their own still gets through.
func TestALoginFloodNeitherResetsAThrottledNameNorLocksOutANewcomer(t *testing.T) {
	t.Parallel()
	svc := &guardLoginSvc{stubService: &stubService{}}
	env := newStubEnvOn(t, svc, trustedAuthClients)
	login := func(client, name string) int {
		return env.do(t, http.MethodPost, loginPath, "", loginBody(name, "wrong", "000000"), "X-Forwarded-For", client).Code
	}
	if got := login("192.0.2.1", "victim.example.com"); got != http.StatusUnauthorized {
		t.Fatalf("first attempt answered %d", got)
	}
	for i := range 10_000 {
		login("192.0.2.1", fmt.Sprintf("flood%d.example.com", i))
		if i%100 == 0 {
			env.clock.advance(10 * time.Millisecond)
		}
	}
	for _, client := range []string{"192.0.2.1", "192.0.2.2"} {
		if got := login(client, "victim.example.com"); got != http.StatusTooManyRequests {
			t.Errorf("the throttled name answered %d to %s after the flood, want 429", got, client)
		}
	}
	if got := login("192.0.2.3", "newcomer.example.com"); got != http.StatusUnauthorized {
		t.Errorf("a first sign-in during the flood answered %d, want it to reach the service", got)
	}
}

// One host holds a whole IPv6 /64, so its addresses are one caller at the
// sign-in door and at the bearer lookup, and the next network is another.
func TestAnIPv6NetworkIsOneCallerAtSignIn(t *testing.T) {
	t.Parallel()
	svc := &guardLoginSvc{stubService: &stubService{}}
	env := newStubEnvOn(t, svc, func(c *Config) { c.AuthPeerLimits = true })
	login := func(client string, n int) int {
		return env.doFrom(t, client, http.MethodPost, loginPath, "", loginBody(fmt.Sprintf("user%d.example.com", n), "wrong", "000000")).Code
	}
	for i := range authPeerBurst + 1 {
		want := http.StatusUnauthorized
		if i == authPeerBurst {
			want = http.StatusTooManyRequests
		}
		if got := login(fmt.Sprintf("[2001:db8:0:1::%x]:4321", i+1), i); got != want {
			t.Fatalf("sign-in %d from the network answered %d, want %d", i, got, want)
		}
	}
	if got := login("[2001:db8:0:2::1]:4321", 100); got != http.StatusUnauthorized {
		t.Errorf("the next network answered %d, want it to reach the service", got)
	}
	for i := range bearerPeerBurst + 1 {
		want := http.StatusUnauthorized
		if i == bearerPeerBurst {
			want = http.StatusTooManyRequests
		}
		if got := env.doFrom(t, fmt.Sprintf("[2001:db8:0:1::%x]:4321", i+1), http.MethodGet, pacedPath, "invalid", nil).Code; got != want {
			t.Fatalf("bad token %d from the network answered %d, want %d", i, got, want)
		}
	}
}

// The global bucket still BOUNDS a distributed spray: a run across many valid
// usernames from many peers is capped substrate-wide, so the cap survives the
// decoupling that let honest concurrency through.
func TestGlobalBucketBoundsADistributedSpray(t *testing.T) {
	env, _ := newGuardEnv(t)
	// Each attempt is a distinct valid username from a distinct peer, so only
	// the global bucket can refuse them. globalBurst full-cost attempts drain
	// it; the next is refused.
	attempts := globalAllowance/costRequest + 4
	refused := 0
	for i := range attempts {
		rec := env.doFrom(t, fmt.Sprintf("10.9.%d.%d:1", i/256, i%256), http.MethodPost, loginPath, "",
			loginBody(fmt.Sprintf("user%02d", i), "wrong", "000000"))
		if rec.Code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused == 0 {
		t.Fatalf("a %d-wide distributed spray was never globally capped", attempts)
	}
}
