package engine

import (
	"context"
	"time"
)

// listIndexStatements are the indexes a list of one kind walks in the order it
// answers in, whichever kind it names (query.go renderOrder). An index on
// (repository, created_at) alone serves a list that names no kind; one that
// does would walk the whole repository newest first and drop every row of
// another kind.
//
// Each leads with the columns the list holds to one value, the repository and
// the kind, and ends in the id that breaks a tie, so a page reads its own rows
// and sorts none. created_at and updated_at are NOT NULL, so one index serves
// both directions. `at` is null on many rows and sorts NULLS LAST both ways,
// which no single index holds: this one is newest first, and oldest first
// stays with records_at_idx. Partial on the live rows, which every list and
// count asks for unless it asks for tombstones, so a count of one kind reads
// the index and no row.
//
// due_at has none: no client orders by it newest first, and
// records_due_at_idx serves soonest first.
func listIndexStatements() []indexStmt {
	var stmts []indexStmt
	for _, ix := range []struct{ name, order string }{
		{"records_kind_created_idx", "created_at, id"},
		{"records_kind_updated_idx", "updated_at, id"},
		{"records_kind_at_idx", "at DESC NULLS LAST, id DESC"},
	} {
		on := ` ON records (repository, kind, ` + ix.order + `) WHERE deleted_at IS NULL`
		stmts = append(stmts, indexStmt{
			kind: "every kind", name: ix.name, on: on,
			stmt: `CREATE INDEX IF NOT EXISTS ` + ix.name + on,
		})
	}
	return stmts
}

// BuildListIndexes builds the list indexes the database lacks, and changes
// nothing where it has them all. The server calls it behind its listener and
// no migration declares them (decision 0377): a migration builds inside its
// transaction, before anything is served, and closes the rollback. Until an
// index is valid, a list reads as it did without it.
//
// The builds are ensureIndices's own: concurrent, one at a time under the
// build lock, each index stamped with its statement. The lock is let go
// between two of them, so a vocabulary apply waits for one build and not for
// all three.
//
// A server killed mid-build leaves an INVALID index under the scratch name,
// and Postgres may still be building it. The next call waits for that and
// drops it. The boot does not (scratchIndexPattern matches none of these
// names), so it never waits for a build of these behind a dead server.
func (s *service) BuildListIndexes(ctx context.Context) error {
	if s.readOnly {
		return ErrDirectoryReadOnly
	}
	s.indexBuildStarted()
	defer s.indexBuildEnded()
	for _, stmt := range listIndexStatements() {
		var began time.Time
		if err := ensureIndexStatements(ctx, s.admin, []indexStmt{stmt}, indexProgress{
			building: func(_, index string) {
				began = time.Now()
				s.log.Info("substrate: building a list index behind the listener; lists of one kind are slower until it is done", "index", index)
			},
		}); err != nil {
			return err
		}
		if !began.IsZero() {
			s.log.Info("substrate: built a list index", "index", stmt.name, "took", time.Since(began).Round(time.Millisecond))
		}
	}
	return nil
}
