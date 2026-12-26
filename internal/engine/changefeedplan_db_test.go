package engine

import (
	"context"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// A page of one kind's changes reads that kind's entries, however many
// another kind wrote after them. The plan is the statement the feed sent.
func TestAPageOfOneKindsChangesReadsOnlyItsEntries(t *testing.T) {
	t.Parallel()
	const noise, widgets, limit = 1500, 60, 20
	ctx := context.Background()
	log := &queryLog{}
	ds := openCursorDataset(t, WithTestQueryTracer(log))
	seedReadBacklog(t, ds, noise, map[string]int{readWidgetKind: widgets})
	if _, err := ds.svc.admin.ExecContext(ctx, `ANALYZE changelog`); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	one := substrate.ChangeFilter{Kinds: []string{readWidgetKind}}
	for name, read := range map[string]func() ([]substrate.Change, error){
		"newest first":     func() ([]substrate.Change, error) { return ds.ChangesBefore(ctx, 0, one, limit) },
		"after a position": func() ([]substrate.Change, error) { return ds.Changes(ctx, 0, one, limit) },
	} {
		var got []substrate.Change
		sent := log.sent(t, " FROM changelog\n", func() {
			var err error
			if got, err = read(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		})
		if len(got) != limit {
			t.Fatalf("%s: read %d entries, want %d", name, len(got), limit)
		}
		for _, c := range got {
			if c.Kind != readWidgetKind {
				t.Fatalf("%s: read an entry of %s, want %s alone", name, c.Kind, readWidgetKind)
			}
		}
		t.Run(name, func(t *testing.T) {
			assertBoundedPlan(t, explainPlan(t, ctx, ds.db, `EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF) `+sent.sql, sent.args...))
		})
	}
}
