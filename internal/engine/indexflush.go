package engine

import (
	"context"
	"fmt"
)

// FlushIndexes moves the entries Postgres holds pending for this database's
// GIN indexes into the indexes, and answers how many pages of them there were.
//
// A GIN index takes no row's entries as the row is written. They wait in a
// list beside it, and the write that finds the list over
// gin_pending_list_limit (4 MB unless set) moves the whole of it before it
// goes on. Where the index is larger than memory that is seconds of reads,
// and the write holds its repository's changelog lock for all of them, so
// every other write of the repository waits. A lookup in the index reads the
// list from end to end too, whatever it looks for.
//
// So a running server calls this every few seconds. It takes no changelog
// lock, and a write that finds the list too long while this runs leaves it to
// this. Nothing depends on it: where it does not run, a write moves the list.
//
// It takes the indexes' owner, so it runs on the admin pool and for every
// repository at once: they share the indexes. It reads no row.
func (s *service) FlushIndexes(ctx context.Context) (int64, error) {
	if s.readOnly {
		return 0, ErrDirectoryReadOnly
	}
	var pages int64
	err := s.admin.QueryRowContext(ctx, `
		SELECT coalesce(sum(gin_clean_pending_list(i.oid::regclass)), 0)::bigint
		FROM pg_class i JOIN pg_am m ON m.oid = i.relam
		WHERE m.amname = 'gin' AND i.relkind = 'i'
			AND i.relnamespace = current_schema()::regnamespace`).Scan(&pages)
	if err != nil {
		return 0, fmt.Errorf("substrate/engine: flush the pending index entries: %w", err)
	}
	return pages, nil
}
