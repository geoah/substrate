package engine

// READS OF THE BACKGROUND SWEEPS. A sweep reads whole kinds, and a plan that
// goes wrong on a large repository can take it hours, with one snapshot held
// all that time: no index build ends before it does, autovacuum removes no
// row version younger than it, and the loop the sweep runs in does nothing
// else (decision 0930). Each such read therefore has a time limit of its own,
// is known in the database by the sweep's name, and is made again at the next
// pass.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// sweepReadLimit is how long one read of a sweep may take: long past what one
// needs over a few million records, and short beside what a stuck one holds.
const sweepReadLimit = 10 * time.Minute

// errSweepStopped is a sweep's read that ran past its limit.
var errSweepStopped = errors.New("the read ran past its limit and was stopped; the next pass reads again")

// sweepRows runs one read of the named sweep and calls scan at each row. The
// limit and the name are the transaction's, so the pooled connection goes
// back without them.
func (ds *dataset) sweepRows(ctx context.Context, sweep string, scan func(*sql.Rows) error, query string, args ...any) error {
	tx, err := ds.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	limit := ds.svc.sweepReadLimit
	if _, err := tx.ExecContext(ctx, `SELECT set_config('statement_timeout', $1, true), set_config('application_name', $2, true)`,
		strconv.FormatInt(limit.Milliseconds(), 10), sessionName+": "+sweep); err != nil {
		return err
	}
	began := time.Now()
	err = scanRows(ctx, tx, scan, query, args)
	var pgErr *pgconn.PgError
	if ctx.Err() == nil && errors.As(err, &pgErr) && pgErr.Code == sqlstateQueryCanceled {
		took := time.Since(began).Round(time.Millisecond)
		ds.svc.log.Warn("substrate: a background read was stopped at its limit; the next pass reads again",
			"sweep", sweep, "repository", ds.info.ID, "took", took, "limit", limit, "error", err)
		return fmt.Errorf("substrate/engine: %s: %w (after %s)", sweep, errSweepStopped, took)
	}
	return err
}

func scanRows(ctx context.Context, q dbx, scan func(*sql.Rows) error, query string, args []any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
