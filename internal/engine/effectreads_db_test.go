package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// applyList commits one effect list as a function's delivery does.
func applyList(ds *dataset, emit []string, list ...effect) error {
	return ds.inTx(context.Background(), substrate.ActorPerson, false, func(tx *txn) error {
		return tx.applyEffects(emit, list)
	})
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
