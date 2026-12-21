package api

// The admin's door over HTTP on the real engine (decision 0343): an admin
// writes a role and a person through the record surface, adds a person
// without a sign-in and mints their token, changes what a person holds and
// takes them out; nobody else writes either kind.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

var (
	roleKind  = vocabulary.CoreKind("role")
	actorKind = vocabulary.CoreKind("actor")
)

// wantRefused holds a non-admin's write of a role, a person or a token for
// another person to a refusal: forbidden, or, where their view does not
// know the kind, missing.
func wantRefused(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 403 or 404 (body %s)", rec.Code, rec.Body.String())
	}
}

// storedRules spells rules as a role record stores them.
func storedRules(rules []substrate.RoleRule) []any {
	out := make([]any, len(rules))
	for i, r := range rules {
		rule := map[string]any{"verbs": r.Verbs, "kinds": r.Kinds}
		if r.Where != nil {
			rule["where"] = r.Where
		}
		out[i] = rule
	}
	return out
}

func TestAnAdminAddsAPersonWithoutASignInAndHoldsThemToARole(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	libraryKinds(t, env)
	alice := addPerson(t, env, "admin", scope.RoleAdmin)
	env.put(t, libraryKind, "lib1", map[string]any{"name": "Shared"})
	env.put(t, libraryKind, "lib2", map[string]any{"name": "Private"})
	env.put(t, bookKind, "dune", map[string]any{"name": "Dune", "library": libraryKind + "/lib1"})
	env.put(t, bookKind, "diary", map[string]any{"name": "Diary", "library": libraryKind + "/lib2"})

	// The role, through the record surface.
	role := map[string]any{"properties": map[string]any{"name": "Library guest", "rules": storedRules(guestRules())}}
	wantStatus(t, env.do(t, http.MethodPut, recordPath(roleKind, guestRole), alice.token, role), http.StatusCreated)
	// A create-only retry must not replace a role that already exists.
	wantErrorCode(t, env.do(t, http.MethodPut, recordPath(roleKind, guestRole), alice.token, map[string]any{
		"ifVersion": 0, "properties": map[string]any{"name": "Stale"},
	}), http.StatusConflict, codeConflict)
	// An assistant acting with the admin's hand writes neither kind.
	assistant := substrate.WithAssistant(substrate.WithIdentity(context.Background(), alice.identity))
	if _, err := env.ds.Put(assistant, substrate.ActorPerson, substrate.PutInput{Kind: roleKind, ID: "sneaky", Properties: role["properties"].(map[string]any)}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an admin's assistant wrote a role: %v", err)
	}
	if _, err := env.ds.Put(assistant, substrate.ActorPerson, substrate.PutInput{Kind: actorKind, Properties: map[string]any{
		"type": "person", "name": "Mallory", "roles": []any{scope.RoleAdmin},
	}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an admin's assistant added a person: %v", err)
	}
	// A shipped role stays the engine's.
	rec := env.do(t, http.MethodPatch, recordPath(roleKind, scope.RoleViewer), alice.token, map[string]any{"properties": map[string]any{"name": "Reader"}})
	wantErrorCode(t, rec, http.StatusForbidden, codeForbidden)

	// Bob, a person without a sign-in: an actor naming no identity the
	// server holds.
	person := map[string]any{"kind": actorKind, "properties": map[string]any{
		"type": "person", "name": "Bob", "roles": []any{guestRole},
	}}
	wantErrorCode(t, env.do(t, http.MethodPost, recordsPath, alice.token, person, idempotencyHeader, "new-bob"),
		http.StatusUnprocessableEntity, codeValidation)
	rec = env.do(t, http.MethodPost, recordsPath, alice.token, person)
	wantStatus(t, rec, http.StatusCreated)
	bobActor := decodeJSON[substrate.Record](t, rec)
	bobIdentity, _ := bobActor.Properties["identity"].(string)
	if !vocabulary.ValidLocalPersonID(bobIdentity) {
		t.Fatalf("bob's actor names identity %q, want one minted in the repository", bobIdentity)
	}
	if bobActor.ID != vocabulary.ActorID(substrate.PersonActor(bobIdentity)) {
		t.Fatalf("bob's actor id %s is not derived from his person", bobActor.ID)
	}
	bob := rolePerson{name: "Bob", identity: bobIdentity}

	// His token, minted by the admin, acts for him.
	rec = env.do(t, http.MethodPost, "/tokens", alice.token, map[string]any{"label": "bob's phone", "person": bobActor.ID})
	wantStatus(t, rec, http.StatusCreated)
	minted := decodeJSON[substrate.MintedToken](t, rec)
	if minted.Token.Identity != bobIdentity {
		t.Fatalf("bob's token acts for %q, want %q", minted.Token.Identity, bobIdentity)
	}
	bob.token, bob.tokenID = minted.Secret, minted.Token.ID

	// He reaches what his role's wheres match, and writes as himself.
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bob.token, nil), http.StatusOK)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "diary"), bob.token, nil), http.StatusNotFound)
	rec = env.do(t, http.MethodPost, recordsPath, bob.token, map[string]any{"kind": shelfKind, "properties": map[string]any{"name": "Bob's", "owner": "me"}})
	wantStatus(t, rec, http.StatusCreated)
	if got := refPath(decodeJSON[substrate.Record](t, rec).Properties["owner"]); got != personActorPath(bob) {
		t.Fatalf("bob's list is owned by %q, want %q", got, personActorPath(bob))
	}
	// He signs in to nothing, and writes no person, role or token for one.
	rec = env.do(t, http.MethodPost, "/login", "", map[string]any{"identity": bobIdentity, "password": rolesPassword})
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Fatalf("a person without a sign-in signed in: %d", rec.Code)
	}
	wantRefused(t, env.do(t, http.MethodPut, recordPath(roleKind, "mine"), bob.token, role))
	wantRefused(t, env.do(t, http.MethodPost, recordsPath, bob.token, map[string]any{"kind": actorKind, "properties": map[string]any{
		"type": "person", "name": "Mallory", "roles": []any{scope.RoleAdmin},
	}}))
	wantRefused(t, env.do(t, http.MethodPatch, recordPath(actorKind, bobActor.ID), bob.token, map[string]any{"properties": map[string]any{
		"roles": []any{scope.RoleAdmin},
	}}))
	wantRefused(t, env.do(t, http.MethodPost, "/tokens", bob.token, map[string]any{"label": "again", "person": bobActor.ID}))

	// A token for a person with a sign-in is theirs to mint.
	carol := addGuest(t, env, "carol", scope.RoleViewer)
	carolActor := vocabulary.ActorID(substrate.PersonActor(carol.identity))
	rec = env.do(t, http.MethodPost, "/tokens", alice.token, map[string]any{"label": "carol's", "person": carolActor})
	wantErrorCode(t, rec, http.StatusUnprocessableEntity, codeValidation)

	// A role a person holds is not deleted; another role is.
	wantErrorCode(t, env.do(t, http.MethodDelete, recordPath(roleKind, guestRole), alice.token, nil), http.StatusConflict, codeConflict)

	// The admin widens him to a viewer, which holds from his next request.
	rec = env.do(t, http.MethodPatch, recordPath(actorKind, bobActor.ID), alice.token, map[string]any{"properties": map[string]any{
		"roles": []any{scope.RoleViewer},
	}})
	wantStatus(t, rec, http.StatusOK)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "diary"), bob.token, nil), http.StatusOK)
	wantStatus(t, env.do(t, http.MethodDelete, recordPath(roleKind, guestRole), alice.token, nil), http.StatusOK)

	// Another person's sign out everywhere leaves his token; the sign out of
	// the admin who minted it ends it, so a leaked admin's token leaves no
	// way back in through a person it added.
	signOut := func(p rolePerson) {
		t.Helper()
		wantStatus(t, env.do(t, http.MethodPost, "/signout/everywhere", "", map[string]any{"identity": p.name, "password": rolesPassword}), http.StatusOK)
	}
	// A token he mints with his own carries who minted his: it ends with the
	// same admin's sign out, so nothing he mints outlives it.
	rec = env.do(t, http.MethodPost, "/tokens", bob.token, map[string]any{"label": "bob's laptop"})
	wantStatus(t, rec, http.StatusCreated)
	bobsOwn := decodeJSON[substrate.MintedToken](t, rec).Secret
	signOut(carol)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bob.token, nil), http.StatusOK)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bobsOwn, nil), http.StatusOK)
	signOut(alice)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bob.token, nil), http.StatusUnauthorized)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bobsOwn, nil), http.StatusUnauthorized)
	again, err := env.svc.Login(context.Background(), substrate.LoginInput{Identity: alice.name, Repository: env.repository, Password: rolesPassword, Label: "session"})
	if err != nil {
		t.Fatalf("alice signs in again: %v", err)
	}
	alice.token = again.Secret
	rec = env.do(t, http.MethodPost, "/tokens", alice.token, map[string]any{"label": "bob's phone, again", "person": bobActor.ID})
	wantStatus(t, rec, http.StatusCreated)
	minted = decodeJSON[substrate.MintedToken](t, rec)
	bob.token, bob.tokenID = minted.Secret, minted.Token.ID
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bob.token, nil), http.StatusOK)

	// Taken out, his tokens end with him.
	wantStatus(t, env.do(t, http.MethodPatch, recordPath(actorKind, bobActor.ID), alice.token, map[string]any{"properties": map[string]any{"disabled": true}}), http.StatusOK)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bob.token, nil), http.StatusUnauthorized)
	if got := env.get(t, vocabulary.CoreKind("token"), bob.tokenID); got != nil && got.DeletedAt == nil {
		t.Fatalf("bob's token outlived him: %v", got)
	}
	// Nothing puts him back, and an actor is never deleted.
	wantErrorCode(t, env.do(t, http.MethodPatch, recordPath(actorKind, bobActor.ID), alice.token, map[string]any{"properties": map[string]any{"name": "Robert"}}), http.StatusNotFound, codeNotFound)
	wantErrorCode(t, env.do(t, http.MethodDelete, recordPath(actorKind, bobActor.ID), alice.token, nil), http.StatusForbidden, codeForbidden)
}

func TestAnAdminAddsAPersonWhoSignsInAndTakesThemOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newDBEnv(t)
	alice := addPerson(t, env, "admin", scope.RoleAdmin)
	name := testdb.RepositoryLabel(t) + "dan.example.com"
	if _, err := env.svc.Register(ctx, substrate.RegisterInput{Identity: name, Repository: name, Password: rolesPassword, SkipTOTP: true}); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}

	// Named by the name they sign in with, holding a role that exists.
	rec := env.do(t, http.MethodPost, recordsPath, alice.token, map[string]any{"kind": actorKind, "properties": map[string]any{
		"type": "person", "identity": name, "roles": []any{"nobody-holds-this"},
	}})
	wantErrorCode(t, rec, http.StatusUnprocessableEntity, codeValidation)
	rec = env.do(t, http.MethodPost, recordsPath, alice.token, map[string]any{"kind": actorKind, "properties": map[string]any{
		"type": "person", "identity": name, "roles": []any{scope.RoleEditor},
	}})
	wantStatus(t, rec, http.StatusCreated)
	danActor := decodeJSON[substrate.Record](t, rec)
	if danActor.Properties["name"] != name || vocabulary.ValidLocalPersonID(danActor.Properties["identity"].(string)) {
		t.Fatalf("dan's actor = %v", danActor.Properties)
	}
	// Added twice is a conflict.
	wantErrorCode(t, env.do(t, http.MethodPost, recordsPath, alice.token, map[string]any{"kind": actorKind, "properties": map[string]any{
		"type": "person", "identity": name, "roles": []any{scope.RoleEditor},
	}}), http.StatusConflict, codeConflict)

	// They sign in to the repository and write as an editor, and no more.
	minted, err := env.svc.Login(ctx, substrate.LoginInput{Identity: name, Repository: env.repository, Password: rolesPassword, Label: "session"})
	if err != nil {
		t.Fatalf("dan signs in to the repository he was added to: %v", err)
	}
	wantRefused(t, env.do(t, http.MethodPost, recordsPath, minted.Secret, map[string]any{"kind": actorKind, "properties": map[string]any{
		"type": "person", "name": "Eve", "roles": []any{scope.RoleViewer},
	}}))
	wantRefused(t, env.do(t, http.MethodPatch, recordPath(actorKind, danActor.ID), minted.Secret, map[string]any{"properties": map[string]any{
		"disabled": true,
	}}))
	// Nor at the engine, under the view.
	if _, err := env.ds.Patch(substrate.WithIdentity(ctx, minted.Token.Identity), substrate.ActorPerson, actorKind, danActor.ID,
		substrate.PatchInput{Properties: map[string]any{"disabled": true}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an editor's take-out at the engine: %v, want forbidden", err)
	}
	// Refused before the index is touched: not even for a moment.
	if _, err := env.svc.Login(ctx, substrate.LoginInput{Identity: name, Repository: env.repository, Password: rolesPassword, Label: "again"}); err != nil {
		t.Fatalf("a refused take-out shut dan out: %v", err)
	}

	// The last admin keeps the role, and the first person stays.
	aliceActor := vocabulary.ActorID(substrate.ActorPerson)
	wantErrorCode(t, env.do(t, http.MethodPatch, recordPath(actorKind, aliceActor), alice.token, map[string]any{"properties": map[string]any{
		"roles": []any{scope.RoleViewer},
	}}), http.StatusConflict, codeConflict)
	wantErrorCode(t, env.do(t, http.MethodPatch, recordPath(actorKind, aliceActor), alice.token, map[string]any{"properties": map[string]any{
		"disabled": true,
	}}), http.StatusConflict, codeConflict)

	// Taken out, they open the repository no more.
	wantStatus(t, env.do(t, http.MethodPatch, recordPath(actorKind, danActor.ID), alice.token, map[string]any{"properties": map[string]any{"disabled": true}}), http.StatusOK)
	wantStatus(t, env.do(t, http.MethodGet, recordsPath+"?filter=%7B%7D", minted.Secret, nil), http.StatusUnauthorized)
	info, err := env.svc.Identity(ctx, minted.Token.Identity)
	if err != nil {
		t.Fatalf("read dan: %v", err)
	}
	if slices.ContainsFunc(info.Repositories, func(r substrate.RepositoryChoice) bool { return r.Name == env.repository }) {
		t.Fatalf("dan still opens %s: %v", env.repository, info.Repositories)
	}
}
