package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// Count the writes Postgres saw, since deleting and recreating identical
// rows leaves a correct fold but a dead tuple in the table and each index.
func TestPutWritesOnlyChangedReferencesAndMarks(t *testing.T) {
	t.Parallel()
	ds, _, pointer := refIndexDataset(t)
	ctx := context.Background()
	id := fid("p2")
	put := func(note string, seen []any, wantRefs int64, wantMark string) {
		t.Helper()
		if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
			before := readXact(t, tx.tx)
			if _, err := tx.put(substrate.PutInput{
				Kind: pointer, ID: id, Properties: map[string]any{
					"note": note, "target": fid("b"), "alsoSeen": seen,
				},
			}); err != nil {
				return err
			}
			counts := readXact(t, tx.tx)
			if n := counts["refs"].written - before["refs"].written; n != wantRefs {
				t.Errorf("wrote %d refs rows, want %d", n, wantRefs)
			}
			if n := counts["property_marks"].written - before["property_marks"].written; n != 1 {
				t.Errorf("wrote %d property marks, want 1", n)
			}
			var marked string
			if err := tx.row(`
				SELECT coalesce(string_agg(e->>'property', ','), '')
				FROM changelog c, jsonb_array_elements(c.payload->'fold') e
				WHERE c.seq = $1 AND e->>'kind' = 'mark'`, tx.maxSeq).Scan(&marked); err != nil {
				return err
			}
			if marked != wantMark {
				t.Errorf("changelog marked %q, want %q", marked, wantMark)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	put("new", []any{fid("a"), fid("b")}, 0, "note")
	put("new", []any{fid("a"), fid("c")}, 2, "alsoSeen") // replace only ordinal 1
	put("new", []any{}, 2, "alsoSeen")                   // remove both, keep target

	// A write can overtake an upgrade's background re-derivation. It must
	// repair a missing row even though the reference value did not move.
	if _, err := ds.db.ExecContext(ctx, `DELETE FROM refs WHERE src_kind = $1 AND src = $2 AND property = 'target'`, pointer, id); err != nil {
		t.Fatal(err)
	}
	put("newer", []any{}, 1, "note")
}

// Both the properties and the search vector live out of line. A label
// changes neither, and a put that changes the prose must still replace both.
func TestLabelChangeReusesStoredPropertiesAndSearchVector(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	ctx := context.Background()
	var text strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&text, "word%d ", i)
	}
	in := substrate.PutInput{Kind: taskKind, ID: fid("long"), Properties: map[string]any{"description": text.String()}}
	check := func(wantWrites bool) {
		t.Helper()
		if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
			const chunks = `SELECT pg_stat_get_xact_tuples_inserted(reltoastrelid) + pg_stat_get_xact_tuples_deleted(reltoastrelid)
				FROM pg_class WHERE oid = 'records'::regclass`
			var before, after int
			if err := tx.row(chunks).Scan(&before); err != nil {
				return err
			}
			if _, err := tx.put(in); err != nil {
				return err
			}
			if err := tx.row(chunks).Scan(&after); err != nil {
				return err
			}
			if (after > before) != wantWrites {
				t.Errorf("wrote %d records TOAST chunks, want writes = %v", after-before, wantWrites)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	in.Labels = map[string]any{"owner/stage": "read"}
	check(false)
	in.Properties["description"] = "replacement"
	check(true)
	var indexed bool
	if err := ds.db.QueryRowContext(ctx, `SELECT fts @@ plainto_tsquery('english', 'replacement')
		FROM records WHERE kind = $1 AND id = $2`, in.Kind, in.ID).Scan(&indexed); err != nil || !indexed {
		t.Fatalf("replacement text indexed = %v, err = %v", indexed, err)
	}
}
