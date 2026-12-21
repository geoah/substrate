package api

// A rule's where over HTTP on the real engine (decision 0342): a guest whose
// role reaches the books of one library and their own lists reads and
// writes those records and no other, every door that cannot hold a record
// to the where refuses the kind, and a role whose where its kinds cannot
// answer is refused when it is written.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	libraryKind = "~/library/library"
	bookKind    = "~/library/book"
	shelfKind   = "~/library/list"
	guestRole   = "library-guest"
)

// libraryKinds declares a library, its books and the lists people keep of
// them.
func libraryKinds(t *testing.T, env *dbEnv) {
	t.Helper()
	pkg := env.repository + "/library"
	ref := func(kind string) map[string]any { return map[string]any{"type": "reference", "kind": kind} }
	name := map[string]any{"type": "string"}
	if _, err := env.ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "library"}, map[string]any{
			"displayTemplate": "{name}", "properties": map[string]any{"name": name},
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "book"}, map[string]any{
			"displayTemplate": "{name}", "properties": map[string]any{"name": name, "library": ref(pkg + "/library")},
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "list"}, map[string]any{
			"displayTemplate": "{name}", "properties": map[string]any{
				"name": name, "owner": ref(vocabulary.CoreKind("actor")), "library": ref(pkg + "/library"),
				"books": map[string]any{"type": "reference", "kind": pkg + "/book", "repeated": true},
			},
		}),
	}); err != nil {
		t.Fatalf("declare the library kinds: %v", err)
	}
}

// guestRules are the library guest's: the libraries, the books of lib1 and
// their own lists.
func guestRules() []substrate.RoleRule {
	return []substrate.RoleRule{
		{Verbs: []string{"read"}, Kinds: []string{libraryKind}},
		{Verbs: []string{"write"}, Kinds: []string{bookKind}, Where: map[string]any{
			"properties": map[string]any{"library": map[string]any{"eq": libraryKind + "/lib1"}},
		}},
		{Verbs: []string{"write"}, Kinds: []string{shelfKind}, Where: map[string]any{
			"properties": map[string]any{"owner": map[string]any{"eq": scope.VarMe}},
		}},
	}
}

// addGuest registers a person and adds them to the env's repository holding
// role, signed in, with no admin of their own added first.
func addGuest(t *testing.T, env *dbEnv, label, role string) rolePerson {
	t.Helper()
	ctx := context.Background()
	name := testdb.RepositoryLabel(t) + label + ".example.com"
	if _, err := env.svc.Register(ctx, substrate.RegisterInput{Identity: name, Repository: name, Password: rolesPassword, SkipTOTP: true}); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	if err := env.svc.(engine.Operator).AddPerson(ctx, name, env.repository, role); err != nil {
		t.Fatalf("add %s as %s: %v", name, role, err)
	}
	minted, err := env.svc.Login(ctx, substrate.LoginInput{Identity: name, Repository: env.repository, Password: rolesPassword, Label: "session"})
	if err != nil {
		t.Fatalf("sign %s in: %v", name, err)
	}
	return rolePerson{name: name, identity: minted.Token.Identity, token: minted.Secret, tokenID: minted.Token.ID}
}

// actorPath is the record path of a person's actor.
func personActorPath(p rolePerson) string {
	return vocabulary.RecordPath(vocabulary.CoreKind("actor"), vocabulary.ActorID(substrate.PersonActor(p.identity)))
}

// refPath reads the record path a stored reference names.
func refPath(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["ref"].(string)
	return s
}

func listIDs(t *testing.T, env *dbEnv, kind, bearer string) []string {
	t.Helper()
	rec := env.do(t, http.MethodGet, recordsPath+"?filter="+url.QueryEscape(`{"kinds":["`+kind+`"]}`), bearer, nil)
	wantStatus(t, rec, http.StatusOK)
	var ids []string
	for _, r := range decodeJSON[substrate.Page](t, rec).Records {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestAGuestReachesOnlyTheRecordsTheirWhereMatches(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	libraryKinds(t, env)
	if err := env.svc.(engine.Operator).PutRole(context.Background(), env.repository, guestRole, "Library guest", "", guestRules()); err != nil {
		t.Fatalf("write the guest role: %v", err)
	}
	addPerson(t, env, "admin", scope.RoleAdmin)
	bob := addGuest(t, env, "bob", guestRole)
	carol := addGuest(t, env, "carol", guestRole)

	env.put(t, libraryKind, "lib1", map[string]any{"name": "Shared"})
	env.put(t, libraryKind, "lib2", map[string]any{"name": "Private"})
	env.put(t, bookKind, "dune", map[string]any{"name": "Dune", "library": libraryKind + "/lib1"})
	env.put(t, bookKind, "diary", map[string]any{"name": "Diary", "library": libraryKind + "/lib2"})
	env.put(t, shelfKind, "carols", map[string]any{"name": "Carol's", "owner": personActorPath(carol), "library": libraryKind + "/lib1"})

	// Reads: the book of lib1, never the one of lib2, which reads as
	// missing; a list of books holds lib1's alone.
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "dune"), bob.token, nil), http.StatusOK)
	wantStatus(t, env.do(t, http.MethodGet, recordPath(bookKind, "diary"), bob.token, nil), http.StatusNotFound)
	if got := listIDs(t, env, bookKind, bob.token); !slices.Equal(got, []string{"dune"}) {
		t.Fatalf("bob's list of books = %v, want [dune]", got)
	}

	// Their own list: `me` is their actor, and a book they read is a
	// reference they may write.
	rec := env.do(t, http.MethodPost, recordsPath, bob.token, map[string]any{"kind": shelfKind, "properties": map[string]any{
		"name": "Bob's", "owner": "me", "library": libraryKind + "/lib1", "books": []any{bookKind + "/dune"},
	}})
	wantStatus(t, rec, http.StatusCreated)
	bobs := decodeJSON[substrate.Record](t, rec).ID
	if got := refPath(env.get(t, shelfKind, bobs).Properties["owner"]); got != personActorPath(bob) {
		t.Fatalf("bob's list is owned by %q, want %q", got, personActorPath(bob))
	}
	// A book they do not read is refused as a reference, as missing.
	rec = env.do(t, http.MethodPatch, recordPath(shelfKind, bobs), bob.token, map[string]any{"properties": map[string]any{
		"books": []any{bookKind + "/dune", bookKind + "/diary"},
	}})
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("a reference to a book bob does not read answered %d: %s", rec.Code, rec.Body.String())
	}
	// A list in another person's name is refused, and so is giving their
	// own away.
	rec = env.do(t, http.MethodPost, recordsPath, bob.token, map[string]any{"kind": shelfKind, "properties": map[string]any{
		"name": "Forged", "owner": personActorPath(carol),
	}})
	wantErrorCode(t, rec, http.StatusForbidden, codeForbidden)
	rec = env.do(t, http.MethodPatch, recordPath(shelfKind, bobs), bob.token, map[string]any{"properties": map[string]any{"owner": personActorPath(carol)}})
	wantErrorCode(t, rec, http.StatusForbidden, codeForbidden)
	if got := refPath(env.get(t, shelfKind, bobs).Properties["owner"]); got != personActorPath(bob) {
		t.Fatalf("bob gave his list away: owner %q", got)
	}

	// Carol's list is missing to bob, for a read and for every write.
	wantStatus(t, env.do(t, http.MethodGet, recordPath(shelfKind, "carols"), bob.token, nil), http.StatusNotFound)
	wantStatus(t, env.do(t, http.MethodPatch, recordPath(shelfKind, "carols"), bob.token, map[string]any{"properties": map[string]any{"name": "Mine"}}), http.StatusNotFound)
	wantStatus(t, env.do(t, http.MethodDelete, recordPath(shelfKind, "carols"), bob.token, nil), http.StatusNotFound)
	// Nothing a write checks before the where tells him the list is there:
	// not its version, not a put over it.
	zero := int64(0)
	wantStatus(t, env.do(t, http.MethodPatch, recordPath(shelfKind, "carols"), bob.token, map[string]any{
		"properties": map[string]any{"name": "Mine"}, "ifVersion": zero,
	}), http.StatusNotFound)
	wantStatus(t, env.do(t, http.MethodPut, recordPath(shelfKind, "carols"), bob.token, map[string]any{
		"properties": map[string]any{"name": "Mine", "owner": "me"}, "ifVersion": zero,
	}), http.StatusNotFound)
	if got := env.get(t, shelfKind, "carols"); got == nil || got.Properties["name"] != "Carol's" {
		t.Fatalf("carol's list after bob's writes: %v", got)
	}
	if got := listIDs(t, env, shelfKind, bob.token); !slices.Equal(got, []string{bobs}) {
		t.Fatalf("bob's list of lists = %v, want [%s]", got, bobs)
	}
	if got := listIDs(t, env, shelfKind, carol.token); !slices.Equal(got, []string{"carols"}) {
		t.Fatalf("carol's list of lists = %v, want [carols]", got)
	}
	// A condition naming another person keeps nothing.
	rec = env.do(t, http.MethodGet, recordsPath+"?filter="+url.QueryEscape(`{"kinds":["`+shelfKind+`"],"properties":{"owner":{"eq":"`+personActorPath(carol)+`"}}}`), bob.token, nil)
	wantStatus(t, rec, http.StatusOK)
	if page := decodeJSON[substrate.Page](t, rec); len(page.Records) != 0 {
		t.Fatalf("bob listed carol's lists by naming her: %d records", len(page.Records))
	}

	// A book moved out of lib1 is refused; one written into it is theirs.
	rec = env.do(t, http.MethodPatch, recordPath(bookKind, "dune"), bob.token, map[string]any{"properties": map[string]any{"library": libraryKind + "/lib2"}})
	wantErrorCode(t, rec, http.StatusForbidden, codeForbidden)
	wantStatus(t, env.do(t, http.MethodPost, recordsPath, bob.token, map[string]any{"kind": bookKind, "properties": map[string]any{
		"name": "Emma", "library": libraryKind + "/lib1",
	}}), http.StatusCreated)

	// Every read with no record to hold to the where refuses the kind or
	// leaves it out: a search naming it, and the list of every kind.
	rec = env.do(t, http.MethodGet, recordsPath+"?q=dune&filter="+url.QueryEscape(`{"kinds":["`+bookKind+`"]}`), bob.token, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a search of a kind bob reads through a where answered %d, want 403", rec.Code)
	}
	rec = env.do(t, http.MethodGet, recordsPath+"?filter=%7B%7D&first=200", bob.token, nil)
	wantStatus(t, rec, http.StatusOK)
	for _, r := range decodeJSON[substrate.Page](t, rec).Records {
		if r.Kind == shelfKind || r.Kind == bookKind {
			t.Fatalf("the list of every kind held %s/%s, which bob reads through a where", r.Kind, r.ID)
		}
	}

	// The feed shows the records that match and none that do not.
	rec = env.do(t, http.MethodGet, "/api/v1/changes?first=500", bob.token, nil)
	wantStatus(t, rec, http.StatusOK)
	for _, c := range decodeJSON[actorChanges](t, rec).Changes {
		if c.RecordID == "carols" || c.RecordID == "diary" {
			t.Fatalf("bob's feed holds %s/%s", c.Kind, c.RecordID)
		}
	}

	// Their own list, deleted.
	wantStatus(t, env.do(t, http.MethodDelete, recordPath(shelfKind, bobs), bob.token, nil), http.StatusOK)
}

func TestLibraryRulesSelectRecordsByValue(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	libraryKinds(t, env)
	addPerson(t, env, "admin", scope.RoleAdmin)
	op := env.svc.(engine.Operator)
	rules := guestRules()
	rules = append(rules, substrate.RoleRule{Verbs: []string{"read"}, Kinds: []string{bookKind}, Where: map[string]any{
		"properties": map[string]any{"library": map[string]any{"eq": libraryKind + "/lib2"}},
	}})
	if err := op.PutRole(context.Background(), env.repository, guestRole, "Reader", "", rules); err != nil {
		t.Fatal(err)
	}
	bob := addGuest(t, env, "bob", guestRole)
	for _, lib := range []string{"lib1", "lib2", "lib3"} {
		env.put(t, libraryKind, lib, map[string]any{"name": lib})
		env.put(t, bookKind, lib, map[string]any{"name": lib, "library": libraryKind + "/" + lib})
	}
	if got := listIDs(t, env, bookKind, bob.token); !slices.Equal(got, []string{"lib1", "lib2"}) {
		t.Fatalf("shared books = %v, want both shared libraries", got)
	}
	for _, lib := range []string{"lib1", "lib2", "lib3"} {
		filter := `{"kinds":["` + bookKind + `"],"properties":{"library":{"eq":"` + libraryKind + "/" + lib + `"}}}`
		rec := env.do(t, http.MethodGet, recordsPath+"?filter="+url.QueryEscape(filter), bob.token, nil)
		wantStatus(t, rec, http.StatusOK)
		got := decodeJSON[substrate.Page](t, rec).Records
		if lib == "lib3" {
			if len(got) != 0 {
				t.Errorf("unshared library returned %d books", len(got))
			}
		} else if len(got) != 1 || got[0].ID != lib {
			t.Errorf("expected the book from %s, got %v", lib, got)
		}
	}

	// Two conditions per rule must stay paired. A name that looks like a
	// local path is still literal, while the library is a reference.
	literal := env.repository + "/library/library/lib1"
	paired := func(lib, name string) substrate.RoleRule {
		return substrate.RoleRule{Verbs: []string{"read"}, Kinds: []string{bookKind}, Where: map[string]any{
			"properties": map[string]any{
				"library": map[string]any{"eq": env.repository + "/library/library/" + lib},
				"name":    map[string]any{"eq": name},
			},
		}}
	}
	rules = []substrate.RoleRule{rules[0], paired("lib1", "lib1"), paired("lib2", literal)}
	if err := op.PutRole(context.Background(), env.repository, guestRole, "Reader", "", rules); err != nil {
		t.Fatal(err)
	}
	env.put(t, bookKind, "shared", map[string]any{"name": literal, "library": libraryKind + "/lib2"})
	env.put(t, bookKind, "alias", map[string]any{"name": libraryKind + "/lib1", "library": libraryKind + "/lib2"})
	env.put(t, bookKind, "crossed", map[string]any{"name": "lib1", "library": libraryKind + "/lib2"})
	for _, name := range []string{literal, libraryKind + "/lib1", "lib1"} {
		filter := `{"kinds":["` + bookKind + `"],"properties":{"library":{"eq":"` + libraryKind + `/lib2"},"name":{"eq":"` + name + `"}}}`
		rec := env.do(t, http.MethodGet, recordsPath+"?filter="+url.QueryEscape(filter), bob.token, nil)
		wantStatus(t, rec, http.StatusOK)
		got := decodeJSON[substrate.Page](t, rec).Records
		if name == literal {
			if len(got) != 1 || got[0].ID != "shared" {
				t.Errorf("second rule returned %v, want shared", got)
			}
		} else if len(got) != 0 {
			t.Errorf("unshared name %q returned %v", name, got)
		}
	}
}

func TestReplayHonorsCurrentRoleWhere(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	libraryKinds(t, env)
	addPerson(t, env, "admin", scope.RoleAdmin)
	op := env.svc.(engine.Operator)
	rules := guestRules()
	save := func() {
		t.Helper()
		if err := op.PutRole(context.Background(), env.repository, guestRole, "Guest", "", rules); err != nil {
			t.Fatal(err)
		}
	}
	save()
	bob := addGuest(t, env, "bob", guestRole)
	env.put(t, bookKind, "dune", map[string]any{"name": "Dune", "library": libraryKind + "/lib1"})
	patch := func(status int) {
		t.Helper()
		rec := env.do(t, http.MethodPatch, recordPath(bookKind, "dune"), bob.token,
			map[string]any{"properties": map[string]any{"name": "Dune (1965)"}}, idempotencyHeader, "edit")
		wantStatus(t, rec, status)
	}
	patch(http.StatusOK)
	patch(http.StatusOK)
	rules[1].Where = map[string]any{"ids": []any{"other"}}
	save()
	patch(http.StatusNotFound)
}

func TestARoleWhoseWhereItsKindsCannotAnswerIsRefused(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	libraryKinds(t, env)
	op := env.svc.(engine.Operator)
	for what, where := range map[string]struct {
		kinds []string
		where map[string]any
	}{
		"a glob":                   {[]string{"~/library/*"}, map[string]any{"ids": []any{"x"}}},
		"an undeclared property":   {[]string{shelfKind}, map[string]any{"properties": map[string]any{"color": map[string]any{"eq": "red"}}}},
		"a list property":          {[]string{shelfKind}, map[string]any{"properties": map[string]any{"books": map[string]any{"eq": bookKind + "/dune"}}}},
		"$me on a library":         {[]string{bookKind}, map[string]any{"properties": map[string]any{"library": map[string]any{"eq": scope.VarMe}}}},
		"a reference by a bare id": {[]string{bookKind}, map[string]any{"properties": map[string]any{"library": map[string]any{"eq": "lib1"}}}},
		"a number":                 {[]string{bookKind}, map[string]any{"properties": map[string]any{"name": map[string]any{"eq": 3.0}}}},
		"an unknown variable":      {[]string{shelfKind}, map[string]any{"properties": map[string]any{"owner": map[string]any{"eq": "$principal"}}}},
		"a control kind":           {[]string{vocabulary.CoreKind("token")}, map[string]any{"ids": []any{"x"}}},
	} {
		err := op.PutRole(context.Background(), env.repository, "bad", "Bad", "", []substrate.RoleRule{{Verbs: []string{"read"}, Kinds: where.kinds, Where: where.where}})
		if !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s: PutRole = %v, want a validation refusal", what, err)
		}
	}
	if err := op.PutRole(context.Background(), env.repository, scope.RoleEditor, "Editor", "", guestRules()); !errors.Is(err, substrate.ErrValidation) {
		t.Errorf("PutRole over a shipped role = %v, want refused", err)
	}
}
