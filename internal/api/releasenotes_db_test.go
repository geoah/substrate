package api

import (
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func TestReleaseNotesFollowThePerson(t *testing.T) {
	t.Parallel()
	const path = "/identity/release-notes"
	env := newDBEnv(t, withoutRepository(), withConfig(func(c *Config) {
		c.Releases = parseReleaseNotes([]byte(releaseFile), "0.145.0")
	}))
	ada := authRegister(t, env, "ada.example.com", false)
	bo := authRegister(t, env, "bo.example.com", false)
	read := func(token string) substrate.ReleaseNotes {
		t.Helper()
		rec := env.do(t, http.MethodGet, path, token, nil)
		wantStatus(t, rec, http.StatusOK)
		return decodeJSON[substrate.ReleaseNotes](t, rec)
	}
	ack := func(version string, status int) {
		t.Helper()
		wantStatus(t, env.do(t, http.MethodPost, path, ada.token, substrate.ReleaseAcknowledgement{Version: version}), status)
	}
	wantStatus(t, env.do(t, http.MethodGet, path, "", nil), http.StatusUnauthorized)
	wantStatus(t, env.do(t, http.MethodPost, path, "", nil), http.StatusUnauthorized)
	ack("0.146.0", http.StatusBadRequest)
	for range 2 {
		got := read(ada.token)
		if got.Since != firstSeenRelease || got.Through != "0.145.0" || len(got.Releases) != 2 ||
			got.Releases[0].Version != "0.145.0" || got.Releases[1].Version != "0.141.0" {
			t.Fatalf("before OK: %+v", got)
		}
	}
	ack("0.145.0", http.StatusNoContent)
	ack("0.145.0", http.StatusNoContent)
	ack("0.141.0", http.StatusNoContent)
	login := env.do(t, http.MethodPost, loginPath, "", loginBody(ada.repository, authPassword, ""))
	wantStatus(t, login, http.StatusCreated)
	otherDevice := decodeJSON[substrate.MintedToken](t, login).Secret
	if got := read(otherDevice); got.Since != "0.145.0" || len(got.Releases) != 0 {
		t.Fatalf("second login: %+v", got)
	}
	if got := read(bo.token); got.Since != firstSeenRelease || len(got.Releases) != 2 {
		t.Fatalf("another person: %+v", got)
	}
	reg := authRegisterAtTheDoor(t, env, "new.example.com")
	wantStatus(t, reg, http.StatusCreated)
	fresh := decodeJSON[substrate.Registered](t, reg).Secret
	if got := read(fresh); got.Since != "0.145.0" || len(got.Releases) != 0 {
		t.Fatalf("new registration: %+v", got)
	}
	env.h = New(Config{Service: env.svc, Releases: parseReleaseNotes([]byte(releaseFile), "0.146.0")})
	ack("0.145.0", http.StatusNoContent)
	if got := read(ada.token); got.Since != "0.145.0" || len(got.Releases) != 1 || got.Releases[0].Version != "0.146.0" {
		t.Fatalf("after upgrade: %+v", got)
	}
}
