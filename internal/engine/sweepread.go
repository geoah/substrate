package engine

// READS OF THE BACKGROUND SWEEPS. A sweep reads whole kinds, and a plan that
// goes wrong on a large repository can take it hours, with one snapshot held
// all that time: no index build ends before it does, autovacuum removes no
// row version younger than it, and the loop the sweep runs in does nothing
// else (decision 0391). Each such read therefore has a time limit of its own,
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

// heldReadLimit is how long a statement of a sweep's read may take in a
// transaction that holds the changelog lock, which every write waits for.
const heldReadLimit = 10 * time.Second

// errSweepStopped is a sweep's read that ran past its limit.
var errSweepStopped = errors.New("the read ran past its limit and was stopped; the next pass reads again")

// sweepRows runs one read of the named sweep and calls scan at each row.
func (ds *dataset) sweepRows(ctx context.Context, sweep string, scan func(*sql.Rows) error, query string, args ...any) error {
	_, err := sweepRead(ctx, ds, sweep, func(q dbx) (struct{}, error) {
		return struct{}{}, scanRows(ctx, q, scan, query, args)
	})
	return err
}

// sweepRead runs one read of the named sweep, of a statement or a few, each
// held to the limit. The limit and the name are the transaction's, so the
// pooled connection goes back without them.
func sweepRead[T any](ctx context.Context, ds *dataset, sweep string, read func(q dbx) (T, error)) (T, error) {
	var none T
	tx, err := ds.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return none, err
	}
	defer func() { _ = tx.Rollback() }()
	limit := ds.svc.sweepReadLimit
	if _, err := tx.ExecContext(ctx, `SELECT set_config('statement_timeout', $1, true), set_config('application_name', $2, true)`,
		strconv.FormatInt(limit.Milliseconds(), 10), sessionName+": "+sweep); err != nil {
		return none, err
	}
	began := time.Now()
	out, err := read(tx)
	if stopped := ds.sweepStopped(ctx, err, sweep, began, limit); stopped != nil {
		return none, stopped
	}
	return out, err
}

// heldRead runs one read of the named sweep inside t, each statement held to
// heldReadLimit. It is rolled back to where it began, having written nothing,
// so t goes on without the limit, after a read that was stopped too.
func heldRead[T any](t *txn, sweep string, read func(q dbx) (T, error)) (T, error) {
	var out, none T
	limit := min(heldReadLimit, t.ds.svc.sweepReadLimit)
	if _, err := t.exec(`SAVEPOINT substrate_held_read`); err != nil {
		return none, err
	}
	began := time.Now()
	_, err := t.exec(fmt.Sprintf(`SET LOCAL statement_timeout = %d`, limit.Milliseconds()))
	if err == nil {
		out, err = read(t.tx)
	}
	for _, q := range []string{`ROLLBACK TO SAVEPOINT substrate_held_read`, `RELEASE SAVEPOINT substrate_held_read`} {
		if _, back := t.exec(q); back != nil {
			return none, errors.Join(err, back)
		}
	}
	if stopped := t.ds.sweepStopped(t.ctx, err, sweep, began, limit); stopped != nil {
		return none, stopped
	}
	return out, err
}

// sweepStopped is errSweepStopped, logged, when err says that the server
// stopped a statement of the named sweep at its limit; nil for any other.
func (ds *dataset) sweepStopped(ctx context.Context, err error, sweep string, began time.Time, limit time.Duration) error {
	var pgErr *pgconn.PgError
	if ctx.Err() != nil || !errors.As(err, &pgErr) || pgErr.Code != sqlstateQueryCanceled {
		return nil
	}
	took := time.Since(began).Round(time.Millisecond)
	ds.svc.log.Warn("substrate: a background read was stopped at its limit; the next pass reads again",
		"sweep", sweep, "repository", ds.info.ID, "took", took, "limit", limit, "error", err)
	return fmt.Errorf("substrate/engine: %s: %w (after %s)", sweep, errSweepStopped, took)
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
