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
)

func TestScopedTokenApproval(t *testing.T) {
	var challenge, redirect, id string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "" || r.FormValue("client_id") != id || r.FormValue("redirect_uri") != redirect || r.FormValue("code") != "ok" || !authorize.VerifyS256(r.FormValue("code_verifier"), challenge) {
			t.Errorf("invalid exchange at %s", r.URL.Path)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"only-once","token_type":"Bearer","scope":"read:~/notes/note","repository":"ada.example.com","token_id":"tok1"}`)
	}))
	defer srv.Close()
	var out, stderr bytes.Buffer
	a := &app{out: &out, errOut: &stderr, cl: newClient(srv.URL, "private", nil)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := a.scopedToken(ctx, "importer", []string{"read:~/notes/note", "write:~/notes/note"}, func(link string) {
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		challenge, redirect, id = q.Get("code_challenge"), q.Get("redirect_uri"), q.Get("client_id")
		if u.Path != "/oauth/authorize" || q.Get("scope") != "read:~/notes/note write:~/notes/note" || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || !authorize.LocalRedirect(redirect) || !strings.HasSuffix(id, "/importer") {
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
	if err != nil || strings.Count(out.String(), "only-once") != 1 || strings.Contains(stderr.String(), "only-once") || !strings.Contains(out.String(), "read:~/notes/note") || strings.Contains(out.String(), "write:") || a.cl.token != "private" {
		t.Fatalf("approval: %v, %s", err, out.String())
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
		{"iss=https://example.com&error=access_denied", "not approved"},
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
