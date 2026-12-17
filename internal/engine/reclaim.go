package engine

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// TableSpace counts the bytes of one table across all repositories, including
// its indexes and TOAST. Dead rows are an estimate, never a byte saving.
type TableSpace struct {
	Table                        string
	Before, Indexes, Dead, After int64
}

// ReclaimDatabase measures the tables a sync, replay or compaction churns.
// Only apply rewrites them. It changes no logical data, so it needs neither
// a boot (which can import archives and apply migrations) nor a start mark.
// The same session takes the writer locks and runs each VACUUM. Losing it
// ends the work, even in the middle of a table.
func ReclaimDatabase(ctx context.Context, db *sql.DB, only string, apply bool, progress func(string)) ([]TableSpace, error) {
	tables := []string{"changelog", "records", "property_marks", "refs", "embeddings", "property_offers", "changelog_foreign", "archive_rewritten"}
	if only != "" {
		if !slices.Contains(tables, only) {
			return nil, fmt.Errorf("unknown table %q, choose from %s", only, strings.Join(tables, ", "))
		}
		tables = []string{only}
	}
	lease := &writerLease{db: db, log: slog.Default()}
	conn, err := lease.pinned(ctx)
	if err != nil {
		return nil, err
	}
	defer lease.closeConn()
	// The lock keys, repository list, migration checks and target tables
	// must all belong to one schema. Never inherit missing tables from
	// another schema later on the DSN's search path. closeConn discards
	// this session along with its settings and locks.
	if _, err := conn.ExecContext(ctx, `SELECT set_config('search_path', quote_ident(current_schema()), false)`); err != nil {
		return nil, err
	}
	if apply {
		if _, err := conn.ExecContext(ctx, "SET lock_timeout = '10s'"); err != nil {
			return nil, err
		}
		if err := lease.takeWriterLocks(ctx, conn); err != nil {
			return nil, err
		}
	}
	if err := checkMigratedOn(ctx, conn); err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, `
		SELECT n.nspname, c.relname, pg_total_relation_size(c.oid), pg_indexes_size(c.oid),
		       pg_stat_get_dead_tuples(c.oid), c.relfilenode
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind = 'r' AND c.relname = ANY($1::text[])
		ORDER BY 3, 2`, tables)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var plan []TableSpace
	var schema string
	files := map[string]int64{}
	for rows.Next() {
		var t TableSpace
		var file int64
		if err := rows.Scan(&schema, &t.Table, &t.Before, &t.Indexes, &t.Dead, &file); err != nil {
			return nil, err
		}
		files[t.Table] = file
		plan = append(plan, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, name := range tables {
		if _, ok := files[name]; !ok {
			return nil, fmt.Errorf("missing table %s in the current schema", name)
		}
	}
	if !apply {
		return plan, nil
	}
	// Each command commits alone. Return completed tables even on failure
	// so the operator knows where to resume and how much space came back.
	for i := range plan {
		t := &plan[i]
		name := pgx.Identifier{schema, t.Table}.Sanitize()
		if progress != nil {
			progress(t.Table)
		}
		if _, err := conn.ExecContext(ctx, "VACUUM (FULL, ANALYZE) "+name); err != nil {
			return plan[:i], fmt.Errorf("reclaim %s: %w", t.Table, err)
		}
		// Postgres can skip a table with only a warning, for example when
		// the DSN's role lacks permission. FULL always replaces the file.
		var file int64
		if err := conn.QueryRowContext(ctx, `SELECT pg_total_relation_size(oid), relfilenode FROM pg_class WHERE oid = $1::regclass`, name).Scan(&t.After, &file); err != nil {
			return plan[:i], fmt.Errorf("measure %s after reclaim: %w", t.Table, err)
		}
		if file == files[t.Table] {
			return plan[:i], fmt.Errorf("reclaim %s: Postgres skipped the table, run as its owner", t.Table)
		}
	}
	return plan, nil
}
