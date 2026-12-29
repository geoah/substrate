package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// applyList commits one effect list as a function's delivery does.
func applyList(ds *dataset, emit []string, list ...effect) error {
	return ds.inTx(context.Background(), substrate.ActorPerson, false, func(tx *txn) error {
		return tx.applyEffects(emit, list)
	})
}

const (
	mappedPkg    = "mapped.test.dev/m"
	mappedPerson = mappedPkg + "/person"
	mappedUser   = mappedPkg + "/user"
	mappedCard   = mappedPkg + "/card"
	mappedTeam   = mappedPkg + "/team"
)

// mappedDataset is a repository whose users and cards are mapped to people,
// the users but for the removed ones, with a team that names them in every
// way a list of references is declared.
func mappedDataset(t *testing.T, opts ...Option) *dataset {
	t.Helper()
	ds := openInternalDataset(t, append(opts, WithCompactionInterval(-1))...)
	str, email := map[string]any{"type": "string"}, map[string]any{"type": "email"}
	person := map[string]any{"type": "reference", "kind": mappedPerson, "subject": true}
	mapping := func(id, from string, more map[string]any) map[string]any {
		data := map[string]any{
			"from": from, "to": mappedPerson, "property": "person",
			"match": []any{map[string]any{"from": "email", "to": "emails"}},
			"map":   map[string]any{"name": map[string]any{"path": "name"}, "emails": map[string]any{"path": "email", "merge": "union"}},
		}
		maps.Copy(data, more)
		return vocabulary.MappingManifest(mappedPkg, id, data)
	}
	kind := func(name string, props map[string]any) map[string]any {
		return vocabulary.KindManifest(mappedPkg, map[string]any{"singular": name}, map[string]any{"properties": props})
	}
	list := func(kind string) map[string]any {
		return map[string]any{"type": "reference", "kind": kind, "repeated": true}
	}
	must := func() map[string]any {
		return map[string]any{"type": "reference", "kind": mappedUser, "repeated": true, "mustExist": true}
	}
	if err := enginetest.Install(context.Background(), ds, substrate.ActorPerson, enginetest.Manifest{Name: "m", Authority: mappedPkg, Manifests: []map[string]any{
		vocabulary.PackageManifest(mappedPkg, 0),
		kind("person", map[string]any{"name": str, "nick": str, "emails": map[string]any{"type": "email", "repeated": true}}),
		kind("user", map[string]any{"name": str, "email": email, "removed": map[string]any{"type": "bool"}, "person": person}),
		kind("card", map[string]any{"name": str, "email": email, "person": person}),
		kind("team", map[string]any{
			"plain": list(mappedUser), "must": must(), "people": list(mappedPerson),
			"deep": map[string]any{"type": "object", "fields": map[string]any{"must": must(), "people": list(mappedPerson)}},
			"rows": map[string]any{"type": "object", "repeated": true, "fields": map[string]any{
				"who":   map[string]any{"type": "reference", "kind": mappedUser, "mustExist": true},
				"about": map[string]any{"type": "reference", "kind": mappedPerson},
			}},
		}),
		mapping("userperson", mappedUser, map[string]any{"where": map[string]any{"removed": map[string]any{"eq": false}}}),
		mapping("cardperson", mappedCard, nil),
	}}); err != nil {
		t.Fatalf("install the mapped kinds: %v", err)
	}
	return ds
}

// userPage is a sync's page of the first n users.
func userPage(n int) []effect {
	out := make([]effect, 0, n)
	for i := range n {
		out = append(out, effect{Action: effectPut, Type: mappedUser, ID: fid(fmt.Sprintf("user%03d", i)), Properties: map[string]any{
			"name": fmt.Sprint("User ", i), "email": fmt.Sprintf("user%d@example.com", i), "removed": false,
		}})
	}
	return out
}

// A page of a mapping's sources stated again recomputes each subject, from
// every source it has, and still sends what a small page sends.
func TestAPageOfMappedRecordsStatedAgainCostsTheSameStatementsAtAnySize(t *testing.T) {
	t.Parallel()
	log := &queryLog{}
	ds := mappedDataset(t, WithTestQueryTracer(log))
	emit := []string{mappedPkg + "/*"}
	const long = 60
	page := userPage(long)
	for i := range long {
		page = append(page, effect{Action: effectPut, Type: mappedCard, ID: fid(fmt.Sprintf("card%03d", i)), Properties: map[string]any{
			"name": fmt.Sprint("Card ", i), "email": fmt.Sprintf("user%d@example.com", i),
		}})
	}
	if err := applyList(ds, emit, page...); err != nil {
		t.Fatal(err)
	}
	before := FoldRows(t, ds)
	again := func(n int) int {
		t.Helper()
		log.take()
		if err := applyList(ds, emit, userPage(n)...); err != nil {
			t.Fatal(err)
		}
		return len(log.take())
	}
	again(readTogether)
	short, longer := again(readTogether), again(long)
	if short == 0 {
		t.Fatal("the log shows no statement, so the count says nothing")
	}
	// A pool may send a few statements of its own around a connection.
	if longer > short+5 {
		t.Errorf("a page of %d mapped records stated again took %d statements, a page of %d took %d", long, longer, readTogether, short)
	}
	if diff := DiffFoldTables(before, FoldRows(t, ds)); len(diff) > 0 {
		t.Errorf("the pages changed nothing and moved the fold:\n%s", strings.Join(diff, "\n"))
	}
	rebuildsIntoTheLiveFold(t, ds, "a page of mapped records wrote")
}

// What the effects of a list leave of a subject is what they leave one by one,
// whatever moves its sources, marks and offers between two of them.
func TestAListOfMappedRecordsLeavesWhatItsEffectsLeaveOneByOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var got [2]string
	for i, whole := range []bool{true, false} {
		ds := mappedDataset(t)
		emit := []string{mappedPkg + "/*"}
		user, card := func(i int) string { return fid(fmt.Sprintf("user%03d", i)) }, func(i int) string { return fid(fmt.Sprintf("card%03d", i)) }
		put := func(kind, id string, props map[string]any) effect {
			return effect{Action: effectPut, Type: kind, ID: id, Properties: props}
		}
		of := func(i int) map[string]any { return userPage(i + 1)[i].Properties }
		if err := applyList(ds, emit, userPage(9)...); err != nil {
			t.Fatal(err)
		}
		// Two sources of one person, one of which is deleted before the list.
		if err := applyList(ds, emit, put(mappedCard, card(8), map[string]any{"name": "Card 8", "email": "user8@example.com"}),
			effect{Action: effectDelete, Type: mappedCard, ID: card(8)}); err != nil {
			t.Fatal(err)
		}
		// The person each user minted, whose id another repository has not.
		people := make([]string, 9)
		names := []string{}
		for n := range people {
			rec, err := ds.Get(ctx, mappedUser, user(n))
			if err != nil {
				t.Fatal(err)
			}
			_, people[n], _ = vocabulary.SplitRecordPath(referencePathOf(rec.Properties["person"]))
			names = append(names, people[n], fmt.Sprint("person ", n))
		}
		person := func(i int) string { return people[i] }
		again := userPage(9)
		list := slices.Concat(
			// A second source of one subject, then the first stated as it was.
			[]effect{put(mappedCard, card(0), map[string]any{"name": "Card 0", "email": "user0@example.com"})}, again,
			// A source that leaves its mapping's where, and one that comes back.
			[]effect{
				{Action: effectPatch, Type: mappedUser, ID: user(1), Properties: map[string]any{"removed": true}},
				{Action: effectPatch, Type: mappedUser, ID: user(2), Properties: map[string]any{"removed": true}},
			}, again[3:],
			[]effect{{Action: effectPatch, Type: mappedUser, ID: user(2), Properties: map[string]any{"removed": false}}},
			// The deleted source comes back, after its person's other one was read.
			[]effect{put(mappedCard, card(8), map[string]any{"name": "Card 8 again"})},
			// A source and a subject deleted, one pinned by hand, one renamed.
			[]effect{
				{Action: effectDelete, Type: mappedUser, ID: user(3)},
				{Action: effectDelete, Type: mappedPerson, ID: person(4)},
				{Action: effectPatch, Type: mappedPerson, ID: person(5), Properties: map[string]any{"name": "By hand"}},
				{Action: effectPatch, Type: mappedUser, ID: user(6), Properties: map[string]any{"name": "Renamed"}},
			}, again[5:6],
			// Teams that name them through the mapping before and after.
			[]effect{put(mappedTeam, fid("team"), map[string]any{"people": []any{
				mappedUser + "/" + user(0), mappedUser + "/" + user(2), mappedUser + "/" + user(5), mappedUser + "/" + user(6), mappedUser + "/" + user(7),
			}, "must": []any{mappedUser + "/" + user(0), mappedUser + "/" + user(3), mappedUser + "/" + user(4), mappedUser + "/" + user(5)}})},
			[]effect{{Action: effectMerge, Type: mappedPerson, ID: person(7), Loser: person(6)}},
			[]effect{put(mappedUser, user(6), of(6)), put(mappedUser, user(7), of(7))},
			[]effect{put(mappedTeam, fid("team2"), map[string]any{"people": []any{
				mappedUser + "/" + user(0), mappedUser + "/" + user(2), mappedUser + "/" + user(5), mappedUser + "/" + user(6),
			}})},
		)
		if whole {
			if err := applyList(ds, emit, list...); err != nil {
				t.Fatalf("the list: %v", err)
			}
		} else {
			for n, ef := range list {
				if err := applyList(ds, emit, ef); err != nil {
					t.Fatalf("effect %d alone: %v", n, err)
				}
			}
		}
		var state []any
		refs := []eref{{mappedCard, card(0)}, {mappedCard, card(8)}, {mappedTeam, fid("team")}, {mappedTeam, fid("team2")}}
		for n := range 9 {
			refs = append(refs, eref{mappedPerson, person(n)}, eref{mappedUser, user(n)})
		}
		for _, ref := range refs {
			rec, err := ds.Get(ctx, ref.Kind, ref.ID)
			if err != nil {
				t.Fatalf("%s: %v", ref.key(), err)
			}
			marks := map[string]any{}
			for name, m := range rec.Marks {
				marks[name] = []any{m.Pinned, m.DerivedFrom}
			}
			offers := map[string]any{}
			rows, err := ds.db.QueryContext(ctx, `SELECT property, source, value::text FROM property_offers WHERE record_kind = $1 AND record_id = $2`, ref.Kind, ref.ID)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var property, source, value string
				if err := rows.Scan(&property, &source, &value); err != nil {
					t.Fatal(err)
				}
				offers[property+" from "+source] = value
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			_ = rows.Close()
			var orphaned, ambiguous bool
			if err := ds.db.QueryRowContext(ctx, `SELECT orphaned_at IS NOT NULL, ambiguous_at IS NOT NULL FROM records WHERE kind = $1 AND id = $2`, ref.Kind, rec.ID).Scan(&orphaned, &ambiguous); err != nil {
				t.Fatal(err)
			}
			state = append(state, ref.key(), rec.ID, rec.Version, rec.Properties, marks, offers, orphaned, ambiguous, rec.DeletedAt != nil)
		}
		raw, err := json.MarshalIndent(state, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		got[i] = strings.NewReplacer(names...).Replace(string(raw))
	}
	if got[0] != got[1] {
		t.Errorf("one list left\n%s\nand its effects one by one\n%s", got[0], got[1])
	}
}

// A page a provider states again as it was is locked, read and compared in a
// few statements, however many records it holds.
func TestAPageStatedAgainCostsTheSameStatementsAtAnySize(t *testing.T) {
	t.Parallel()
	log := &queryLog{}
	ds, target, pointer := refIndexDataset(t, WithTestQueryTracer(log))
	page := func(n int) []effect {
		out := make([]effect, 0, n)
		for i := range n {
			out = append(out, effect{Action: effectPut, Type: pointer, ID: fid(fmt.Sprintf("page%03d", i)), Properties: map[string]any{
				"note": fmt.Sprint("line ", i), "target": target + "/" + fid("a"),
			}})
		}
		return out
	}
	const long = 60
	if err := applyList(ds, []string{pointer}, page(long)...); err != nil {
		t.Fatal(err)
	}
	head := func() (seq int64) {
		t.Helper()
		if err := ds.db.QueryRow(`SELECT ` + changelogHeadSQL).Scan(&seq); err != nil {
			t.Fatal(err)
		}
		return seq
	}
	before := head()
	again := func(n int) int {
		t.Helper()
		log.take()
		if err := applyList(ds, []string{pointer}, page(n)...); err != nil {
			t.Fatal(err)
		}
		return len(log.take())
	}
	again(2)
	short, longer := again(2), again(long)
	if short == 0 {
		t.Fatal("the log shows no statement, so the count says nothing")
	}
	// A pool may send a few statements of its own around a connection.
	if longer > short+5 {
		t.Errorf("a page of %d records stated again took %d statements, a page of 2 took %d", long, longer, short)
	}
	if after := head(); after != before {
		t.Errorf("the pages wrote history up to %d, from %d, and changed nothing", after, before)
	}
}

// A list leaves exactly what its effects leave one by one: what an earlier
// effect wrote, merged, split or deleted is what a later one finds.
func TestAnEffectListReadsWhatItsEarlierEffectsLeft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	version := func(n int64) *int64 { return &n }
	var got [2]string
	for i, whole := range []bool{true, false} {
		ds, target, pointer := refIndexDataset(t)
		emit := []string{target, pointer}
		name := func(v string) map[string]any { return map[string]any{"name": v} }
		run := func(list ...effect) {
			t.Helper()
			if whole {
				if err := applyList(ds, emit, list...); err != nil {
					t.Fatalf("the list: %v", err)
				}
				return
			}
			for n, ef := range list {
				if err := applyList(ds, emit, ef); err != nil {
					t.Fatalf("effect %d alone: %v", n, err)
				}
			}
		}
		a, b, c, d := fid("a"), fid("b"), fid("c"), fid("d")
		run(
			effect{Action: effectPatch, Type: target, ID: a, Properties: name("a2"), IfVersion: version(1)},
			effect{Action: effectPatch, Type: target, ID: a, Properties: name("a3"), IfVersion: version(2)},
			effect{Action: effectPut, Type: target, ID: d, Properties: name("d1")},
			effect{Action: effectPut, Type: target, ID: d, Properties: name("d2"), IfVersion: version(1)},
			effect{Action: effectDelete, Type: target, ID: c},
			effect{Action: effectPut, Type: target, ID: c, Properties: name("c again")},
			effect{Action: effectMerge, Type: target, ID: a, Loser: b},
			// The loser's id leads to the winner from here on.
			effect{Action: effectPatch, Type: target, ID: b, Properties: name("by the former id")},
			effect{Action: effectPut, Type: pointer, ID: fid("p4"), Properties: map[string]any{"target": target + "/" + b, "alsoSeen": []any{target + "/" + c, target + "/" + d}}},
			effect{Action: effectPatch, Type: pointer, ID: fid("p1"), Properties: map[string]any{"note": nil}},
			effect{Action: effectPatch, Type: pointer, ID: fid("p1"), Properties: map[string]any{"note": "p1"}},
		)
		var merge string
		if err := ds.db.QueryRowContext(ctx, `SELECT id FROM records WHERE kind = $1`, kindRecordMerge).Scan(&merge); err != nil {
			t.Fatalf("the merge's record: %v", err)
		}
		run(
			effect{Action: effectPatch, Type: target, ID: b, Properties: name("the winner, before the split")},
			effect{Action: effectSplit, Type: target, MergeID: merge},
			// And to its own record again after it.
			effect{Action: effectPatch, Type: target, ID: b, Properties: name("b again")},
			effect{Action: effectPatch, Type: target, ID: a, Properties: name("a again")},
		)
		state := map[string]any{}
		for _, ref := range []eref{{target, a}, {target, b}, {target, c}, {target, d}, {pointer, fid("p1")}, {pointer, fid("p4")}} {
			rec, err := ds.Get(ctx, ref.Kind, ref.ID)
			if err != nil {
				t.Fatalf("%s: %v", ref.key(), err)
			}
			state[ref.key()] = []any{rec.Version, rec.Properties, rec.DeletedAt != nil}
		}
		raw, err := json.MarshalIndent(state, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		got[i] = string(raw)
		rebuildsIntoTheLiveFold(t, ds, "an effect list wrote")
	}
	if got[0] != got[1] {
		t.Errorf("one list left\n%s\nand its effects one by one\n%s", got[0], got[1])
	}
}
