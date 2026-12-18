package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

func TestTokenMaxAgeBoundsEveryGeneration(t *testing.T) {
	t.Parallel()
	const age = 12 * time.Hour
	env := newDBEnv(t, withoutRepository(), withEngine(engine.WithTokenMaxAge(age)))
	name := testdb.Repository(t)
	rec := authRegisterAtTheDoor(t, env, name)
	wantStatus(t, rec, http.StatusCreated)
	registered := decodeJSON[substrate.Registered](t, rec)
	wantExpiry(t, registered.Token, registered.Token.Created.Add(age))

	mint := func(parent string, body map[string]any, want time.Time) substrate.MintedToken {
		t.Helper()
		rec := env.do(t, http.MethodPost, tokensPath, parent, body)
		wantStatus(t, rec, http.StatusCreated)
		child := decodeJSON[substrate.MintedToken](t, rec)
		wantExpiry(t, child.Token, want)
		_, actual, err := env.svc.Authenticate(t.Context(), child.Secret)
		if err != nil {
			t.Fatal(err)
		}
		wantExpiry(t, actual, want)
		return child
	}
	root := *registered.Token.ExpiresAt
	child := mint(registered.Secret, map[string]any{"label": "script"}, root)
	short := root.Add(-time.Hour)
	grandchild := mint(child.Secret, map[string]any{"expiresAt": short}, short)
	mint(grandchild.Secret, map[string]any{"expiresAt": root.Add(age)}, short)
	mint(grandchild.Secret, map[string]any{"scopes": []string{"mcp"}}, short)
}

func wantExpiry(t *testing.T, tok substrate.TokenInfo, want time.Time) {
	t.Helper()
	if tok.ExpiresAt == nil || !tok.ExpiresAt.Equal(want) {
		t.Fatalf("%s expires at %v, want %v", tok.Label, tok.ExpiresAt, want)
	}
}

func TestTokenMaxAgeBoundsAppGrantsAndPasswordChangeEndsThem(t *testing.T) {
	t.Parallel()
	const age = 12 * time.Hour
	e := newAuthorizeEnv(t, withoutRepository(), withEngine(engine.WithTokenMaxAge(age)))
	account := authRegister(t, e.db, testdb.Repository(t), true)
	e.owner = account.token
	root := e.token(e.owner)
	wantExpiry(t, root, root.Created.Add(age))

	// A shorter sign-in sets the deadline even if approval asks for more.
	short := root.Created.Add(30 * time.Minute)
	rec := e.db.do(t, http.MethodPost, tokensPath, e.owner, map[string]any{"expiresAt": short})
	wantStatus(t, rec, http.StatusCreated)
	e.owner = decodeJSON[substrate.MintedToken](t, rec).Secret
	approve := func(scope string, days int) string {
		t.Helper()
		id := e.park(appRequest(scope))
		rec := e.approve(id, []string{scope}, days)
		wantStatus(t, rec, http.StatusOK)
		return codeFrom(t, decodeJSON[substrate.AuthorizationAnswer](t, rec).Redirect)
	}
	issued := []string{account.token, e.owner}
	for _, tc := range []struct {
		scope string
		days  int
	}{{"full", 0}, {"read:substrate.reamde.dev/core/contact", 7}} {
		rec := e.exchange(tokenForm(approve(tc.scope, tc.days)))
		wantStatus(t, rec, http.StatusOK)
		res := decodeJSON[tokenResponse](t, rec)
		if res.ExpiresIn == nil || *res.ExpiresIn <= 0 || *res.ExpiresIn > 1800 {
			t.Fatalf("%s expires_in = %v, want at most half an hour", tc.scope, res.ExpiresIn)
		}
		wantExpiry(t, e.token(res.AccessToken), short)
		issued = append(issued, res.AccessToken)
		if tc.scope == "full" {
			mint := e.db.do(t, http.MethodPost, tokensPath, res.AccessToken, map[string]any{"label": "script"})
			wantStatus(t, mint, http.StatusCreated)
			child := decodeJSON[substrate.MintedToken](t, mint)
			wantExpiry(t, child.Token, short)
			issued = append(issued, child.Secret)
		}
	}
	pending := approve("full", 30)
	const changed = "replacement-test-password"
	body := account.login(t, e.db, authPassword)
	body["newPassword"], body["signOutEverywhere"] = changed, false
	rec = e.db.do(t, http.MethodPost, "/password", "", body)
	wantStatus(t, rec, http.StatusOK)
	if ended := decodeJSON[substrate.SessionCredential](t, rec).SignedOut; ended == nil || *ended != len(issued) {
		t.Fatalf("signedOut = %v, want %d", ended, len(issued))
	}
	for _, secret := range issued {
		wantErrorCode(t, e.db.do(t, http.MethodGet, recordsPath, secret, nil), http.StatusUnauthorized, codeAuth)
	}
	rec = e.exchange(tokenForm(pending))
	wantStatus(t, rec, http.StatusBadRequest)
	if got := decodeJSON[oauthError](t, rec).Error; got != "invalid_grant" {
		t.Fatalf("code exchanged after password change: %q", got)
	}
	e.db.clock.advance(authStep)
	rec = e.db.do(t, http.MethodPost, loginPath, "", account.login(t, e.db, changed))
	wantStatus(t, rec, http.StatusCreated)
	login := decodeJSON[substrate.MintedToken](t, rec)
	wantExpiry(t, login.Token, login.Token.Created.Add(age))
	wantStatus(t, e.db.do(t, http.MethodGet, recordsPath, login.Secret, nil), http.StatusOK)
}

func TestTokenMaxAgeStopsAnExport(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withEngine(engine.WithTokenMaxAge(time.Hour)))
	w := &revokingWriter{ResponseRecorder: httptest.NewRecorder(), revoke: func() { env.clock.advance(2 * time.Hour) }}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/export", nil)
	req.Header.Set("Authorization", "Bearer "+env.token)
	if !serveAborting(env, w, req) || !w.revoked || archiveHoldsManifest(w.Body.Bytes()) {
		t.Fatal("export did not stop at the sign-in's deadline")
	}
}
