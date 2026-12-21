package scope

import (
	"errors"
	"testing"

	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	testList  = "~/library/list"
	testBook  = "~/library/book"
	testOwner = "substrate.reamde.dev/core/actor/person:bob"
)

func listWhere(t *testing.T) *Where {
	t.Helper()
	w, err := ParseWhere(map[string]any{"properties": map[string]any{"owner": map[string]any{"eq": VarMe}}})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return w
}

func TestARuleWithAWhereReachesNoKindWhole(t *testing.T) {
	t.Parallel()
	roles := NewRoles([]Role{{ID: "guest", Rules: []Rule{
		{Verbs: []Verb{Read}, Kinds: []string{testBook}},
		{Verbs: []Verb{Write}, Kinds: []string{testList}, Where: listWhere(t)},
	}}}, "example.com")
	list := Kind{Ref: testList}
	if roles.Reaches(Read, list) || roles.Reaches(Write, list) {
		t.Fatal("a rule with a where reached its kind whole")
	}
	if roles.Covers(Read, "~/library/*", Kind{Ref: "~/library/*"}, nil) {
		t.Fatal("a rule with a where covered a glob")
	}
	if !roles.Reaches(Read, Kind{Ref: testBook}) {
		t.Fatal("the whole rule beside it no longer reaches its kind")
	}
	// Write includes read, through the where as without it.
	for _, verb := range []Verb{Read, Write} {
		if got := roles.Conditions(verb, list); len(got) != 1 {
			t.Fatalf("Conditions(%s) = %d wheres, want 1", verb, len(got))
		}
	}
	if got := roles.Conditions(Read, Kind{Ref: testBook}); len(got) != 0 {
		t.Fatalf("a kind no where names answered %d wheres", len(got))
	}
}

func TestAWhereNeverReachesAControlKindOrAWriteOfWhoMayDoWhat(t *testing.T) {
	t.Parallel()
	for _, ref := range []string{vocabulary.CoreKind("actor"), vocabulary.CoreKind("role")} {
		roles := NewRoles([]Role{{ID: "r", Rules: []Rule{{Verbs: []Verb{Write}, Kinds: []string{ref}, Where: listWhere(t)}}}})
		if got := roles.Conditions(Write, Kind{Ref: ref}); len(got) != 0 {
			t.Errorf("a where wrote %s", ref)
		}
	}
	roles := NewRoles([]Role{{ID: "r", Rules: []Rule{{Verbs: []Verb{Read}, Kinds: []string{"~/x/secretish"}, Where: listWhere(t)}}}})
	if got := roles.Conditions(Read, Kind{Ref: "~/x/secretish", Control: true}); len(got) != 0 {
		t.Error("a where reached a control kind")
	}
	if got := NewRoles([]Role{{ID: RoleAdmin}}).Conditions(Read, Kind{Ref: testList}); len(got) != 0 {
		t.Error("an admin, who reaches every kind whole, answered wheres")
	}
}

func TestAWhereOnAGlobOrATraitReachesNothing(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"~/library/*", "*", TraitPattern("~/notes/titled")} {
		rule := Rule{Verbs: []Verb{Read}, Kinds: []string{pattern}, Where: listWhere(t)}
		if err := CheckRule(rule); !errors.Is(err, ErrWhere) {
			t.Errorf("CheckRule(%s) = %v, want a refusal", pattern, err)
		}
		roles := NewRoles([]Role{{ID: "r", Rules: []Rule{rule}}})
		if roles.Reaches(Read, Kind{Ref: testList}) || len(roles.Conditions(Read, Kind{Ref: testList})) > 0 {
			t.Errorf("a where over %s reached a kind", pattern)
		}
	}
}

func TestParseWhereRefusesWhatItCannotAnswer(t *testing.T) {
	t.Parallel()
	for what, raw := range map[string]any{
		"not an object":       "owner",
		"an unknown key":      map[string]any{"search": "x"},
		"no condition":        map[string]any{},
		"empty ids":           map[string]any{"ids": []any{}},
		"a variable as an id": map[string]any{"ids": []any{"$me"}},
		"another operator":    map[string]any{"properties": map[string]any{"owner": map[string]any{"prefix": "x"}}},
		"two operators":       map[string]any{"properties": map[string]any{"owner": map[string]any{"eq": "a", "in": []any{"b"}}}},
		"an unknown variable": map[string]any{"properties": map[string]any{"owner": map[string]any{"eq": "$principal"}}},
		"an object value":     map[string]any{"properties": map[string]any{"owner": map[string]any{"eq": map[string]any{"ref": "x"}}}},
		"a number":            map[string]any{"properties": map[string]any{"rank": map[string]any{"eq": 2.0}}},
		"a boolean":           map[string]any{"properties": map[string]any{"shared": map[string]any{"eq": true}}},
		"an empty in":         map[string]any{"properties": map[string]any{"owner": map[string]any{"in": []any{}}}},
	} {
		if _, err := ParseWhere(raw); !errors.Is(err, ErrWhere) {
			t.Errorf("%s: ParseWhere = %v, want a refusal", what, err)
		}
	}
}

func TestAWhereMatchesTheRecordItNames(t *testing.T) {
	t.Parallel()
	w, err := ParseWhere(map[string]any{
		"ids": []any{"a", "b"},
		"properties": map[string]any{
			"owner":   map[string]any{"eq": VarMe},
			"library": map[string]any{"in": []any{"example.com/library/library/lib1"}},
			"status":  map[string]any{"eq": "shared"},
		},
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, ok := w.Bind(""); ok {
		t.Fatal("a where naming $me bound for nobody")
	}
	bound, ok := w.Bind(testOwner)
	if !ok {
		t.Fatal("bind")
	}
	props := func() map[string]any {
		return map[string]any{
			"owner":   map[string]any{"ref": testOwner},
			"library": map[string]any{"ref": "~/library/library/lib1"},
			"status":  "shared",
		}
	}
	if !bound.Matches("a", props(), "example.com") {
		t.Fatal("the record the where names did not match")
	}
	for what, change := range map[string]func(map[string]any){
		"another owner": func(p map[string]any) {
			p["owner"] = map[string]any{"ref": "substrate.reamde.dev/core/actor/person:alice"}
		},
		"another library": func(p map[string]any) { p["library"] = map[string]any{"ref": "~/library/library/lib2"} },
		"no owner":        func(p map[string]any) { delete(p, "owner") },
		"a list of owners": func(p map[string]any) {
			p["owner"] = []any{map[string]any{"ref": testOwner}}
		},
		"another status":  func(p map[string]any) { p["status"] = "private" },
		"a number status": func(p map[string]any) { p["status"] = 2.0 },
	} {
		p := props()
		change(p)
		if bound.Matches("a", p, "example.com") {
			t.Errorf("%s matched", what)
		}
	}
	if bound.Matches("c", props(), "example.com") {
		t.Error("an id the where does not name matched")
	}
}

func TestConditionsLocalizeOnlyReferences(t *testing.T) {
	t.Parallel()
	const path = "example.com/library/library/lib1"
	w, err := ParseWhere(map[string]any{"properties": map[string]any{
		"library": map[string]any{"eq": path}, "name": map[string]any{"in": []any{path}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	roles := NewRoles([]Role{{ID: "r", Rules: []Rule{{Verbs: []Verb{Read}, Kinds: []string{"example.com/library/book"}, Where: w}}}}, "example.com")
	got := roles.Conditions(Read, Kind{Ref: testBook})
	props := map[string]any{"library": map[string]any{"ref": "~/library/library/lib1"}, "name": path}
	if len(got) != 1 || !got[0].Matches("b", props, roles.Spellings()...) {
		t.Fatalf("Conditions = %+v, want the reference to match its ~ spelling", got)
	}
	props["name"] = "~/library/library/lib1"
	if got[0].Matches("b", props, roles.Spellings()...) {
		t.Fatal("a literal name matched another spelling")
	}
}

func TestAStoredWhereReadsBackTheSame(t *testing.T) {
	t.Parallel()
	w, err := ParseWhere(map[string]any{
		"ids":        []any{"a"},
		"properties": map[string]any{"owner": map[string]any{"eq": VarMe}, "tag": map[string]any{"in": []any{"x", "y"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseWhere(w.Stored())
	if err != nil {
		t.Fatalf("parse the stored shape: %v", err)
	}
	if !back.Equal(*w) {
		t.Fatalf("stored and read back: %+v, want %+v", back, w)
	}
}
