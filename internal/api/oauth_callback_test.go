package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// oauthSvc is the stub service with a canned ReviewOAuth outcome, so the
// test drives the return-page: what the engine answers for a real consent is
// the OAuth facility's suite.
type oauthSvc struct {
	*stubService
	record string
	err    error
}

func (s oauthSvc) ReviewOAuth(context.Context, string, string) (string, error) {
	return s.record, s.err
}

func callbackHandler(record string, err error, consoleURL string) http.Handler {
	return New(Config{Service: oauthSvc{stubService: &stubService{}, record: record, err: err}, ConsoleURL: consoleURL})
}

const callbackPath = "/api/v1/oauth/callback?state=abc&code=xyz"

func getCallback(h http.Handler) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, callbackPath, nil)
	req.RemoteAddr = "10.0.0.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// A successful exchange gives the browser an opaque review handle. The
// console cannot report a successful connection until the person confirms.
func TestOAuthCallbackRedirectsToReview(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, callbackPath, nil)
	req.AddCookie(oauthCookie("abc", "proof"))
	rec := httptest.NewRecorder()
	callbackHandler("review-id", nil, "https://console.example.com").ServeHTTP(rec, req)
	wantStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); got != "https://console.example.com/connect/review-id" {
		t.Fatalf("unexpected review redirect %q", got)
	}
	if cookies := rec.Result().Cookies(); len(cookies) != 2 || cookies[0].MaxAge >= 0 || cookies[1].Value != "proof" || !cookies[0].Secure || !cookies[1].Secure {
		t.Fatal("expected the proof to move from callback to review")
	}
}

// The failure return-page posts ok:false with only the correlation id, leaks no
// provider detail, and falls back to the console error redirect.
func TestOAuthCallbackFailureReturnPage(t *testing.T) {
	rec := getCallback(callbackHandler("", context.DeadlineExceeded, "https://console.example.com"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"ok":false`) || !strings.Contains(body, `"source":"substrate-oauth"`) {
		t.Fatalf("failure page must post ok:false\n%s", body)
	}
	if !strings.Contains(body, `"correlation":`) {
		t.Fatalf("failure page must carry a correlation id\n%s", body)
	}
	if !strings.Contains(body, "Could not complete the connection (correlation ") {
		t.Fatalf("failure page must render the fixed message\n%s", body)
	}
	if !strings.Contains(body, "/registry?error=") {
		t.Fatalf("failure page must offer the error redirect\n%s", body)
	}
	// No provider/engine error detail reaches the browser.
	if strings.Contains(body, context.DeadlineExceeded.Error()) {
		t.Fatal("failure page leaked the underlying error")
	}
}

// With no configured console the page posts to its own origin, where this
// server serves the console, and never to "*", which would hand the outcome
// to whatever window became the opener. It renders no redirect: it just says
// the tab can be closed.
func TestOAuthCallbackNoConsoleURL(t *testing.T) {
	rec := getCallback(callbackHandler("", context.DeadlineExceeded, ""))
	body := rec.Body.String()
	if !strings.Contains(body, `postMessage(msg, window.location.origin)`) {
		t.Fatalf("with no console URL the page must post to its own origin\n%s", body)
	}
	if strings.Contains(body, `"*"`) {
		t.Fatalf("the page posts to targetOrigin *\n%s", body)
	}
	if strings.Contains(body, "window.location.replace") {
		t.Fatalf("local dev must render no redirect\n%s", body)
	}
}

// The failure's correlation is the request's own id, the one X-Request-Id
// carries and the server's log line names. It once was chi's request id: the
// host's name, a per-process counter, and whatever X-Request-Id the caller
// sent.
func TestOAuthCallbackCorrelationIsTheRequestID(t *testing.T) {
	logs := captureLogs(t)
	req := httptest.NewRequest(http.MethodGet, callbackPath, nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set(requestIDHeader, "caller-chosen")
	rec := httptest.NewRecorder()
	callbackHandler("", context.DeadlineExceeded, "https://console.example.com").ServeHTTP(rec, req)

	id := rec.Header().Get(requestIDHeader)
	if !requestIDPattern.MatchString(id) {
		t.Fatalf("X-Request-Id = %q, want the server's own id", id)
	}
	body := rec.Body.String()
	for _, want := range []string{`"correlation":"` + id + `"`, "/registry?error=" + id} {
		if !strings.Contains(body, want) {
			t.Fatalf("failure page missing %q\n%s", want, body)
		}
	}
	if strings.Contains(body, "caller-chosen") {
		t.Fatalf("the page took the caller's X-Request-Id\n%s", body)
	}
	warns := logs.at(slog.LevelWarn)
	if len(warns) != 1 || warns[0].attrs["correlation"] != id || warns[0].attrs["request"] != id {
		t.Fatalf("WARN lines = %+v, want one naming correlation and request %s", warns, id)
	}
}

func TestOAuthBrowserProofIsAlwaysSecure(t *testing.T) {
	for _, origin := range []string{"http://localhost:8080", "http://127.0.0.1", "http://[::1]", "https://localhost", "http://proxy.example", "http://localhost.example"} {
		req := httptest.NewRequest(http.MethodGet, origin, nil)
		c := oauthCookie("state", "proof")
		if !c.Secure || !strings.HasPrefix(c.Name, "__Host-") || c.Domain != "" || c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("unexpected proof cookie for %s", origin)
		}
		req.AddCookie(c)
		if oauthProof(req, "state") != "proof" || oauthProof(req, "another") != "" {
			t.Errorf("proof binding for %s", origin)
		}
		req.AddCookie(c)
		if oauthProof(req, "state") != "" {
			t.Errorf("accepted ambiguous cookies on %s", origin)
		}
	}
}

// A missing Origin should never strand a CLI user with a browser proof
// attached to the terminal. An explicit request wins in either direction.
func TestOAuthHandoffForBrowserAndDevice(t *testing.T) {
	const origin = "https://console.example.com"
	for _, tc := range []struct {
		query, origin string
		paired        bool
	}{
		{"", "", true},
		{"", origin, false},
		{"?pair=0", "", false},
		{"?pair=1", origin, true},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/start"+tc.query, nil)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		browser := substrate.OAuthBrowserFrom(oauthStartContext(req))
		if browser.Pair != tc.paired || browser.Proof == "" {
			t.Errorf("wrong handoff for query %q and origin %q", tc.query, tc.origin)
		}
	}
}
