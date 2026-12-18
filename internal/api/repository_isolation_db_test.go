package api

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// Two registrations own the same kind and record ID but different values.
func TestHTTPRepositorySeparation(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withoutRepository(), withNameHost("example.com"))
	type side struct{ name, token, marker, blob, tokenID string }
	sides := []side{{name: "alpha.example.com", marker: "albatrossmarker"}, {name: "bravo.example.com", marker: "bluebirdmarker"}}
	const kind = "~/notes/note"
	shared := "/api/v1/" + kind + "/" + mintedID("shared")
	list := filterPath(t, substrate.Filter{Kinds: []string{kind}}, "count=1")
	history := "/api/v1/changes?first=10&kinds=" + kind + "&values=1"
	const export = "/api/v1/export"
	values := func(s string) map[string]any { return map[string]any{"properties": map[string]any{"text": s}} }
	for i := range sides {
		p := &sides[i]
		reg := authRegisterAtTheDoor(t, env, p.name)
		wantStatus(t, reg, http.StatusCreated)
		registered := decodeJSON[substrate.Registered](t, reg)
		p.token, p.tokenID = registered.Secret, registered.Token.ID
		env.clock.advance(authStep)
		env.repository, env.token = p.name, p.token
		localNotes(t, env)
		wantStatus(t, env.do(t, http.MethodPut, shared, p.token, values(p.marker)), http.StatusCreated)
		p.blob = "/api/v1/blobs/" + blobPut(t, env, "/api/v1/blobs", p.marker, map[string]string{"Content-Type": "text/plain"}).Digest
	}
	t.Run("no session", func(t *testing.T) {
		for _, path := range []string{shared, list, history, sides[0].blob, export, tokensPath, "/identity"} {
			wantStatus(t, env.do(t, http.MethodGet, path, "", nil), http.StatusUnauthorized)
		}
		for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			wantStatus(t, env.do(t, method, shared, "", values("unsigned")), http.StatusUnauthorized)
		}
	})
	for i, p := range sides {
		other := sides[1-i]
		t.Run(p.name, func(t *testing.T) {
			for _, path := range []string{shared, list, history, p.blob, export} {
				rec := env.do(t, http.MethodGet, path, p.token, nil)
				wantStatus(t, rec, http.StatusOK)
				if !bytes.Contains(rec.Body.Bytes(), []byte(p.marker)) || bytes.Contains(rec.Body.Bytes(), []byte(other.marker)) {
					t.Errorf("unexpected repository content in %s", path)
				}
			}
			wantStatus(t, env.do(t, http.MethodGet, other.blob, p.token, nil), http.StatusNotFound)
			wantStatus(t, env.do(t, http.MethodDelete, tokensPath+"/"+other.tokenID, p.token, nil), http.StatusNotFound)
			rec := env.do(t, http.MethodGet, tokensPath, p.token, nil)
			wantStatus(t, rec, http.StatusOK)
			if !bytes.Contains(rec.Body.Bytes(), []byte(p.tokenID)) || bytes.Contains(rec.Body.Bytes(), []byte(other.tokenID)) {
				t.Error("unexpected token inventory")
			}
		})
	}
	a, b := sides[0], sides[1]
	t.Run("independent changes", func(t *testing.T) {
		check := func(p side, want string) {
			t.Helper()
			r := env.do(t, http.MethodGet, shared, p.token, nil)
			wantStatus(t, r, http.StatusOK)
			if decodeJSON[substrate.Record](t, r).Properties["text"] != want {
				t.Error("incorrect value after write")
			}
		}
		wantStatus(t, env.do(t, http.MethodPatch, shared, a.token, values("updated")), http.StatusOK)
		check(a, "updated")
		check(b, b.marker)
		wantStatus(t, env.do(t, http.MethodDelete, shared, a.token, nil), http.StatusOK)
		check(b, b.marker)
		wantStatus(t, env.do(t, http.MethodDelete, tokensPath+"/"+a.tokenID, a.token, nil), http.StatusOK)
		wantStatus(t, env.do(t, http.MethodGet, export, a.token, nil), http.StatusUnauthorized)
		check(b, b.marker)
	})
}
