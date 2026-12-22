package engine

import (
	"context"
	"maps"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// What a write leaves pending beside the GIN indexes goes into them when the
// server flushes, for whichever GIN index the tables have: a list of names
// here would miss the one a later migration adds.
func TestFlushIndexesMovesWhatWritesLeavePending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	s := ds.svc
	for _, stmt := range []string{
		// An autovacuum moves the entries too.
		`ALTER TABLE records SET (autovacuum_enabled = false)`,
		`CREATE INDEX a_later_gin_idx ON records USING gin (labels)`,
	} {
		if _, err := s.admin.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string) {
		t.Helper()
		mustPutInternal(t, ds, substrate.PutInput{Kind: ledgerTask, Properties: map[string]any{"name": name}})
	}
	// moved is the pages each index held, which reading them moves.
	moved := func() map[string]int64 {
		t.Helper()
		rows, err := s.admin.QueryContext(ctx, `
			SELECT i.relname, gin_clean_pending_list(i.oid::regclass)
			FROM pg_class i JOIN pg_index x ON x.indexrelid = i.oid
			WHERE x.indrelid = 'records'::regclass AND i.relam = (SELECT oid FROM pg_am WHERE amname = 'gin')`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]int64{}
		for rows.Next() {
			var index string
			var pages int64
			if err := rows.Scan(&index, &pages); err != nil {
				t.Fatal(err)
			}
			out[index] = pages
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}

	moved()
	write("the first")
	left := moved()
	want := map[string]int64{
		"records_props_idx": 1, "records_labels_idx": 1, "records_states_idx": 1, "records_fts_idx": 1,
		"a_later_gin_idx": 1,
	}
	if !maps.Equal(left, want) {
		t.Fatalf("a write left %v pages pending, want %v: the test holds nothing", left, want)
	}

	write("the second")
	pages, err := s.FlushIndexes(ctx)
	if err != nil || pages != int64(len(want)) {
		t.Fatalf("the flush after a write moved %d pages (%v), want %d", pages, err, len(want))
	}
	for index, pages := range moved() {
		if pages != 0 {
			t.Errorf("%s still held %d pages after the flush", index, pages)
		}
	}
	if pages, err := s.FlushIndexes(ctx); err != nil || pages != 0 {
		t.Fatalf("a flush with nothing pending moved %d pages (%v)", pages, err)
	}
}
