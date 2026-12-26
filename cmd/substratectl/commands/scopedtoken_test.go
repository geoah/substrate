package commands

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/authorize"
	"github.com/geoah/substrate/internal/substrate"
)

func TestScopedTokenApproval(t *testing.T) {
	for _, tc := range []struct {
		name      string
		requested []string
		partial   bool
		lifetime  string
	}{
		{"exact", []string{"read:~/notes/note"}, false, ""},
		{"expiring", []string{"read:~/notes/note"}, false, `,"expires_in":3600`},
		{"expired", []string{"read:~/notes/note"}, false, `,"expires_in":0`},
		{"local name", []string{"read:ada.example.com/notes/note"}, false, ""},
		{"partial", []string{"read:~/notes/note", "write:~/notes/note"}, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var challenge, redirect, id string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/oauth/token" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "" || r.FormValue("client_id") != id || r.FormValue("redirect_uri") != redirect || r.FormValue("code") != "ok" || !authorize.VerifyS256(r.FormValue("code_verifier"), challenge) {
					t.Errorf("invalid exchange at %s", r.URL.Path)
					http.Error(w, "bad request", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"access_token":"only-once","token_type":"Bearer","scope":"read:~/notes/note","repository":"ada.example.com","token_id":"tok1"`+tc.lifetime+"}")
			}))
			defer srv.Close()
			var out, stderr bytes.Buffer
			a := &app{out: &out, errOut: &stderr, cl: newClient(srv.URL, "private", nil)}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := a.scopedToken(ctx, "importer", tc.requested, func(link string) {
				u, err := url.Parse(link)
				if err != nil {
					t.Fatal(err)
				}
				q := u.Query()
				challenge, redirect, id = q.Get("code_challenge"), q.Get("redirect_uri"), q.Get("client_id")
				if u.Path != "/oauth/authorize" || q.Get("scope") != strings.Join(tc.requested, " ") || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || !authorize.LocalRedirect(redirect) || !strings.HasSuffix(id, "/importer") {
					t.Fatal("invalid authorization request")
				}
				for _, state := range []string{"wrong", q.Get("state")} {
					req, err := http.NewRequestWithContext(ctx, http.MethodGet, redirect+"?code=ok&state="+state+"&iss="+url.QueryEscape(srv.URL), nil)
					if err != nil {
						t.Fatal(err)
					}
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						t.Fatal(err)
					}
					resp.Body.Close()
					if (resp.StatusCode == http.StatusOK) != (state != "wrong") {
						t.Fatal(resp.Status)
					}
				}
			})
			if tc.name == "expired" {
				if err == nil || !strings.Contains(err.Error(), "no usable lifetime") || strings.Contains(out.String(), "only-once") {
					t.Fatal("issued a token with zero lifetime")
				}
				return
			}
			if (err != nil) != tc.partial || (err != nil && !strings.Contains(err.Error(), "different scopes")) {
				t.Fatalf("approval: %v", err)
			}
			if tc.name == "expiring" {
				_, expiry, _ := strings.Cut(out.String(), "expires: ")
				stamp, _, _ := strings.Cut(expiry, "\n")
				when, parseErr := time.Parse(time.RFC3339, stamp)
				if parseErr != nil || time.Until(when) < 59*time.Minute || time.Until(when) > 61*time.Minute {
					t.Fatalf("expiry %q", stamp)
				}
			} else if !strings.Contains(out.String(), "when revoked") {
				t.Fatal("missing lifetime")
			}
			for _, want := range []string{"ada.example.com", "read:~/notes/note", "tok1"} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q in grant", want)
				}
			}
			if strings.Count(out.String(), "only-once") != 1 || strings.Contains(stderr.String(), "only-once") ||
				strings.Contains(out.String(), "write:") || a.cl.token != "private" {
				t.Fatal("incorrect secret, scope or context after approval")
			}
		})
	}
}

func TestScopedTokenRefusesBroadOrEmptyGrants(t *testing.T) {
	for _, raw := range []string{"", "full", "mcp", "read:*", "write:~/notes/*", "read:~/notes/note full"} {
		h := newHarness(t)
		if _, _, err := h.run("token", "create", "--label", "script", "--scope", raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestScopedApprovalRefusals(t *testing.T) {
	const server = "https://example.com"
	for _, tc := range []struct{ query, want string }{
		{"iss=https://wrong.example.com&code=x", "approval issuer"},
		{"iss=https://example.com&error=access_denied", "access_denied"},
		{"iss=https://example.com&error=server_error", "server_error"},
	} {
		a := &app{cl: newClient(server, "", nil), errOut: &bytes.Buffer{}}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		err := a.scopedToken(ctx, "importer", []string{"read:~/notes/note"}, func(link string) {
			u, _ := url.Parse(link)
			q := u.Query()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.Get("redirect_uri")+"?state="+q.Get("state")+"&"+tc.query, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
		})
		cancel()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("approval: %v", err)
		}
	}
	h := newHarness(t)
	if _, _, err := h.run("token", "create", "--label", "script", "--scope", "read:~/notes/note", "--expires", "1h"); err == nil {
		t.Fatal("expiry ignored")
	}
}

func TestScopedGrantComparison(t *testing.T) {
	req := []string{"read:ada.example.com/notes/note", "write:~/notes/note"}
	if !sameGrant("ada.example.com", req, []string{"write:~/notes/note", "read:~/notes/note"}) || sameGrant("other.example.com", req, []string{"read:~/notes/note", "write:~/notes/note"}) {
		t.Fatal("incorrect local name comparison")
	}
}

func TestListLocalScriptLabels(t *testing.T) {
	var out bytes.Buffer
	err := printTokenTable(&out, []substrate.TokenInfo{
		{ID: "t1", Label: "127.0.0.1", AppLocal: true, ClientID: localScriptPrefix + "notes%20import"},
		{ID: "t2", Label: "127.0.0.1", AppLocal: true, ClientID: localScriptPrefix + "bad%0Alabel"},
		{ID: "t3", Label: "127.0.0.1", ClientID: localScriptPrefix + "badremote"},
	}, time.Now())
	if err != nil || !strings.Contains(out.String(), "notes import") || strings.Contains(out.String(), "bad") {
		t.Fatal(out.String())
	}
}

func TestScopedTokenRejectsInvalidLabelsAndOrigins(t *testing.T) {
	for _, tc := range []struct{ server, label string }{
		{"https://example.com", " "},
		{"https://example.com", ".."},
		{"https://example.com", strings.Repeat("x", 101)},
		{"https://example.com", "bad\nlabel"},
		{"http://example.com", "import"},
		{"https://example.com/path", "import"},
	} {
		a := &app{cl: newClient(tc.server, "", nil), errOut: &bytes.Buffer{}}
		if err := a.scopedToken(t.Context(), tc.label, []string{"read:~/notes/note"}, func(string) { t.Fatal("opened approval") }); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}
