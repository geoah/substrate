package engine

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/vocabulary"
)

// A sweep's read that runs past its limit is stopped, says so with the
// sweep's name and how long it ran, and leaves the connection as it was. The
// reads after it are not held to it.
func TestASweepReadIsStoppedAtItsLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var logs lockedBuffer
	ds := openCoreDataset(t, WithTestSweepReadLimit(200*time.Millisecond), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	ds.db.SetMaxOpenConns(1)
	none := func(*sql.Rows) error { return nil }

	var name, limit string
	if err := ds.sweepRows(ctx, "garden sweep", func(rows *sql.Rows) error { return rows.Scan(&name, &limit) },
		`SELECT current_setting('application_name'), current_setting('statement_timeout')`); err != nil {
		t.Fatal(err)
	}
	if name != "substrate: garden sweep" || limit != "200ms" {
		t.Fatalf("the read runs as %q with a limit of %s", name, limit)
	}
	began := time.Now()
	err := ds.sweepRows(ctx, "garden sweep", none, `SELECT pg_sleep(30)`)
	if !errors.Is(err, errSweepStopped) || time.Since(began) > 20*time.Second {
		t.Fatalf("a read of 30 s ended with %v after %s", err, time.Since(began))
	}
	lines := slices.DeleteFunc(strings.Split(logs.String(), "\n"), func(l string) bool { return !strings.Contains(l, "stopped at its limit") })
	if len(lines) != 1 || !strings.Contains(lines[0], "level=WARN") || !strings.Contains(lines[0], `sweep="garden sweep"`) || !strings.Contains(lines[0], "took=2") {
		t.Fatalf("the stopped read logged %q", lines)
	}
	if err := ds.db.QueryRowContext(ctx, `SELECT current_setting('application_name'), current_setting('statement_timeout')`).Scan(&name, &limit); err != nil {
		t.Fatal(err)
	}
	if name != "substrate" || limit != "0" {
		t.Fatalf("the connection is left as %q with a limit of %s", name, limit)
	}

	// A caller that gives up is not a read past its limit.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := ds.sweepRows(gone, "garden sweep", none, `SELECT 1`); err == nil || errors.Is(err, errSweepStopped) {
		t.Fatalf("an abandoned read: %v", err)
	}
}

// Every read of the sweeps that reads whole kinds carries the limit: with one
// no read can keep, each says it was stopped, and a garbage collection goes
// on past each of its own.
func TestTheSweepsReadsAreLimited(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var logs lockedBuffer
	limits := WithTestSweepReadLimit(time.Minute)
	open, closeSvc := reopenableWidgetDataset(t, func(o *options) { limits(o) }, WithOrphanCollection(time.Hour),
		WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	ds := open()
	db := rawDB(t, ds)
	closeSvc()
	limits = WithTestSweepReadLimit(time.Millisecond)
	ds = open()
	// The tables the reads begin with, locked: a read waits until its limit.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`LOCK TABLE records, refs, sealed, trigger_failures, paged_cursors IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	meter := &vocabulary.Kind{Identity: meterKind}
	account := quietAccount{ref: eref{Kind: meterKind, ID: "a1"}, newest: nowUTC().Add(-quietMin - time.Hour)}
	tr := &trigger{ID: "t1"}
	for sweep, run := range map[string]func() error{
		"orphan collection":     func() error { _, err := ds.collectOrphans(ctx); return err },
		"device sweep":          func() error { _, err := ds.sweepExpiredDevices(ctx, nowUTC()); return err },
		"gc sweep":              func() error { _, _, err := ds.gcPass(ctx); return err },
		"blob collection":       func() error { _, err := ds.blobGCPass(ctx); return err },
		"sealed row sweep":      func() error { _, err := ds.sweepUnheldSealed(ctx); return err },
		"lost thread sweep":     func() error { return ds.settleLostThreads(ctx) },
		"resolution sweep":      func() error { _, err := ds.unconsumedResolutions(ctx); return err },
		"unanswered turn sweep": func() error { _, _, err := ds.unansweredThreads(ctx); return err },
		"paged cursor sweep":    func() error { return ds.sweepPagedCursors(ctx) },
		"delivery retry sweep":  func() error { _, err := ds.waitingRetries(ctx); return err },
		"schedule alert sweep":  func() error { _, err := ds.openScheduleAlerts(ctx); return err },
		"failing trigger sweep": func() error { return ds.settleHealth(ctx, []loadedTrigger{{trigger: tr}}) },
		"open alert sweep":      func() error { _, err := ds.alertsOpen(ctx, alertKeyTriggerParked); return err },
		"recovered trigger sweep": func() error {
			_, err := ds.recovered(ctx, "t1", nowUTC())
			return err
		},
		"unfinished run sweep": func() error { _, err := ds.unfinished(ctx, tr); return err },
		"quiet account sweep":  func() error { _, err := ds.quietAccounts(ctx, meter); return err },
		"newest item sweep":    func() error { _, err := ds.lookUpNewestItem(ctx, meter, account); return err },
		"item day sweep":       func() error { _, _, err := ds.quiet(ctx, meter, account, nowUTC()); return err },
		"spend sweep":          func() error { _, err := ds.querySpendSums(ctx); return err },
	} {
		if err := run(); !errors.Is(err, errSweepStopped) || !strings.Contains(err.Error(), sweep+": ") {
			t.Errorf("%s: %v", sweep, err)
		}
	}
	// The triggers wait behind the health reads, so the passes after one that
	// was stopped leave them out for a while.
	read := time.Unix(0, ds.healthReadAt.Load())
	if ds.healthDue(read.Add(healthStoppedPause - time.Minute)) {
		t.Error("the health is read again at once after a read of it was stopped")
	}
	if !ds.healthDue(read.Add(healthStoppedPause)) {
		t.Error("the health is not read again after the pause")
	}
	_, err = ds.RunGC(ctx)
	for _, sweep := range []string{"orphan collection", "device sweep", "gc sweep", "blob collection", "sealed row sweep"} {
		if err == nil || !strings.Contains(err.Error(), sweep+": ") {
			t.Errorf("the garbage collection did not get to the %s: %v", sweep, err)
		}
	}
}
