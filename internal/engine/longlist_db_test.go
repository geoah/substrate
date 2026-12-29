package engine

// WHAT A LONG LIST COSTS ITS WRITER. A repeated reference is written whole for
// every item added to it, so anything the engine does once per item makes the
// next item dearer than the last. One link that 23,000 chat messages cited
// took 23,000 locks and twice as many reads of the former-id trail for each
// message after them, four seconds under the changelog lock every other write
// waits for.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/substrate"
)

func TestAddingToALongListCostsWhatAddingToAShortOneDoes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	log := &queryLog{}
	ds, target, pointer := refIndexDataset(t, WithTestQueryTracer(log))
	const long = 200
	all := make([]any, 0, long+1)
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		for i := range long + 1 {
			id := fid(fmt.Sprintf("item%03d", i))
			if _, err := tx.put(substrate.PutInput{Kind: target, ID: id, Properties: map[string]any{"name": "x"}}); err != nil {
				return err
			}
			all = append(all, id)
		}
		return nil
	}); err != nil {
		t.Fatalf("plant targets: %v", err)
	}
	// Each list gains its last item the way a function adds one: an effect
	// that carries the whole list.
	add := func(id string, items []any) int {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: pointer, ID: id, Properties: map[string]any{"alsoSeen": items[:len(items)-1]},
		}); err != nil {
			t.Fatalf("put %s: %v", id, err)
		}
		list := []effect{{Action: effectPatch, Type: pointer, ID: id, Properties: map[string]any{"alsoSeen": items}}}
		log.take()
		if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
			if err := tx.applyEffects([]string{pointer}, list); err != nil {
				return err
			}
			// Nobody writes a record that is only pointed at, so nobody holds
			// it against its own writers.
			if !tryLockFree(t, ds, "record|"+target+"|"+items[0].(string)) {
				t.Errorf("the write of %s holds a record it points at", id)
			}
			return nil
		}); err != nil {
			t.Fatalf("add to %s: %v", id, err)
		}
		// The locks and the former-id reads, and not what a pool sends of its
		// own when a connection is taken or given back.
		n := 0
		for _, q := range log.take() {
			if strings.Contains(q.sql, "pg_advisory_xact_lock") || strings.Contains(q.sql, "former_ids") {
				n++
			}
		}
		return n
	}
	short, longer := add(fid("short"), slices.Clone(all[:3])), add(fid("long"), slices.Clone(all))
	if short == 0 {
		t.Fatal("the log shows no lock and no former-id read, so the count says nothing")
	}
	if longer > short {
		t.Fatalf("one more item on a list of %d took %d locks and former-id reads, on a list of 2 it took %d", long, longer, short)
	}
	rec, err := ds.Get(ctx, pointer, fid("long"))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(rec.Properties["alsoSeen"].([]any)); got != long+1 {
		t.Fatalf("the list holds %d items, want %d", got, long+1)
	}
}

// A list may not name one record by two of its ids, however many merges lie
// between them.
func TestARepeatedReferenceNamesARecordOnceUnderEveryIDItHad(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, target, pointer := refIndexDataset(t)
	// A trail of two hops, which a merge flattens and a reader still follows.
	for former, id := range map[string]string{"oldest": "older", "older": fid("c")} {
		if _, err := ds.db.ExecContext(ctx,
			`INSERT INTO former_ids (record_kind, former_id, record_id) VALUES ($1, $2, $3)`, target, former, id); err != nil {
			t.Fatalf("plant a former id: %v", err)
		}
	}
	put := func(items ...any) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: pointer, ID: fid("many"), Properties: map[string]any{"alsoSeen": items},
		})
		return err
	}
	if err := put(fid("a"), "oldest", fid("b")); err != nil {
		t.Fatalf("three records: %v", err)
	}
	for _, twice := range [][]any{
		{fid("a"), fid("b"), fid("a")}, {fid("c"), "older"}, {"oldest", fid("a"), fid("c")}, {"older", "oldest"},
	} {
		if err := put(twice...); err == nil || !strings.Contains(err.Error(), "holds each record once") {
			t.Fatalf("%v: %v, want it refused", twice, err)
		}
	}
}

// A pass that adds one object to the archive writes that object's row and its
// manifest's, and leaves the row of every other object as it is.
func TestAnArchivePassLeavesTheRowsItDoesNotChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := archive.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ds := openInternalDataset(t, WithArchive(dir), WithArchiveInterval(time.Hour), WithCompactionInterval(-1))
	pass := func(name string) {
		t.Helper()
		if _, err := ds.PutBlob(ctx, substrate.ActorPerson, substrate.BlobUpload{MediaType: "text/plain"}, []byte(name), ""); err != nil {
			t.Fatal(err)
		}
		if err := ds.ArchivePass(ctx); err != nil {
			t.Fatalf("the pass after %q: %v", name, err)
		}
	}
	// Where each published object's row lies: an UPDATE moves it.
	rows := func() map[string]string {
		t.Helper()
		got, err := ds.db.QueryContext(ctx, `SELECT name, ctid::text FROM archive_objects WHERE in_published`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = got.Close() }()
		out := map[string]string{}
		for got.Next() {
			var name, at string
			if err := got.Scan(&name, &at); err != nil {
				t.Fatal(err)
			}
			out[name] = at
		}
		if err := got.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	pass("one")
	pass("two")
	before := rows()
	pass("three")
	after := rows()
	kept := 0
	for name, at := range after {
		was, held := before[name]
		if !held {
			continue
		}
		kept++
		if was != at {
			t.Errorf("the pass rewrote the row of %s, which it did not change", name)
		}
	}
	if kept == 0 || len(after) == kept {
		t.Fatalf("the pass kept %d objects of %d, want some of them and a new one", kept, len(after))
	}
	// What the record says is what a new process goes on from.
	stored, err := readArchiveObjects(ctx, ds.db, ds.archive.rec.archive)
	if err != nil {
		t.Fatal(err)
	}
	for name, o := range ds.archive.objects {
		if s := stored[name]; s == nil || s.state != o.state || s.published != o.published || s.pending != o.pending {
			t.Errorf("%s is %+v in the process and %+v in the database", name, o, s)
		}
	}
}

// Taking the first item off a list moves every item after it, and a write that
// sets several properties marks each: the rows of either go in one statement.
func TestAWriteSendsItsIndexRowsAndItsMarksTogether(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	log := &queryLog{}
	ds, target, pointer := refIndexDataset(t, WithTestQueryTracer(log))
	items := make([]any, 60)
	for i := range items {
		items[i] = target + "/" + fid(fmt.Sprintf("item%03d", i))
	}
	put := func(id string, list []any) []loggedQuery {
		t.Helper()
		log.take()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: pointer, ID: fid(id), Properties: map[string]any{"note": fmt.Sprint(len(list)), "target": list[0], "alsoSeen": list},
		}); err != nil {
			t.Fatal(err)
		}
		return log.take()
	}
	count := func(sent []loggedQuery, marker string) (n int) {
		for _, q := range sent {
			if strings.Contains(q.sql, marker) {
				n++
			}
		}
		return n
	}
	created := put("many", slices.Clone(items))
	shifted := put("many", slices.Clone(items[1:]))
	for name, sent := range map[string][]loggedQuery{"the create": created, "the shift": shifted} {
		for _, marker := range []string{"INSERT INTO refs", "INSERT INTO property_marks"} {
			if n := count(sent, marker); n != 1 {
				t.Errorf("%s sent %d statements of %q, want 1", name, n, marker)
			}
		}
	}
	var refs int
	if err := ds.db.QueryRowContext(ctx, `SELECT count(*) FROM refs WHERE src = $1 AND property = 'alsoSeen'`, fid("many")).Scan(&refs); err != nil {
		t.Fatal(err)
	}
	if refs != len(items)-1 {
		t.Errorf("the index holds %d entries of the list, want %d", refs, len(items)-1)
	}
	rec, err := ds.Get(ctx, pointer, fid("many"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"note", "target", "alsoSeen"} {
		if _, marked := rec.Marks[name]; !marked {
			t.Errorf("%s carries no mark", name)
		}
	}
	log.take()
	rebuildsIntoTheLiveFold(t, ds, "a write of several marks wrote")
	// A replayed line writes its marks one by one, for which a statement over
	// arrays is the slower one.
	replayed := log.take()
	if all, arrays := count(replayed, "INSERT INTO property_marks"), count(replayed, "AS u(property, pinned"); all == 0 || arrays > 0 {
		t.Errorf("the rebuild wrote its marks in %d statements, %d of them over arrays", all, arrays)
	}
}
