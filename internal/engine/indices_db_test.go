package engine

// Index builds and the shared records table. Every repository writes the one
// table, so a build of one repository's index must not hold a lock on it that
// another repository's write waits for. Each case holds a build open with a
// session of its own (holdRecords), because a build on the suite's small
// tables finishes before anything could be observed waiting on it: the
// concurrent build waits out every writer on records and every older
// snapshot, while the plain DROP INDEX it replaced waits for any reader and
// queues every later write behind it.

import (
	"context"
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The kinds here hold few records or none, so the limits are zero: every
// declared index is built.

const (
	meterKind   = publishPackage + "/meter"
	lampPackage = "lamp.example.substrate.reamde.dev/lamp"
	lampKind    = lampPackage + "/lamp"
)

// meterVocabulary declares the meter kind with one index, on the property
// named.
func meterVocabulary(indexed string) []map[string]any {
	return []map[string]any{
		vocabulary.PackageManifest(publishPackage, 0),
		vocabulary.KindManifest(publishPackage,
			map[string]any{"singular": "meter"},
			map[string]any{
				"properties": map[string]any{
					"name":  map[string]any{"type": "string"},
					"email": map[string]any{"type": "string"},
				},
				"indices": []any{map[string]any{"properties": []any{indexed}}},
			}),
	}
}

// secondRepository creates another repository on ds's service and returns
// its dataset.
func secondRepository(t *testing.T, ds *dataset) *dataset {
	t.Helper()
	ctx := context.Background()
	name := testdb.RepositoryLabel(t) + "2.example.com"
	if _, err := ds.svc.CreateRepository(ctx, name); err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	d, err := ds.svc.Dataset(ctx, name)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	return d.(*dataset)
}

// rawDB is a pool of the DSN's own user on the test's database, outside the
// service's pools, for the sessions that hold a build open and read
// pg_stat_activity.
func rawDB(t *testing.T, ds *dataset) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", ds.svc.dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// holdRecords opens a transaction on its own connection that holds lock on
// records and returns its release. A REPEATABLE READ read holds ACCESS SHARE
// and a snapshot: a concurrent build waits out the snapshot, and a plain
// DROP INDEX waits for the lock. A ROW EXCLUSIVE lock is what an in-flight
// write holds: a build of either kind waits for it.
func holdRecords(t *testing.T, db *sql.DB, rowExclusive bool) func() {
	t.Helper()
	ctx := context.Background()
	opts := &sql.TxOptions{Isolation: sql.LevelRepeatableRead}
	hold := `SELECT count(*) FROM records`
	if rowExclusive {
		opts, hold = nil, `LOCK TABLE records IN ROW EXCLUSIVE MODE`
	}
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, hold); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	var once atomic.Bool
	release := func() {
		if once.CompareAndSwap(false, true) {
			_ = tx.Rollback()
		}
	}
	t.Cleanup(release)
	return release
}

// waitFor polls cond until it holds, failing the test after a bound.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// sessionsWaiting counts the sessions on this database whose statement, as
// matched by pattern, waits for a lock.
func sessionsWaiting(t *testing.T, db *sql.DB, pattern string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`
		SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()
		  AND wait_event_type = 'Lock' AND query ILIKE $1`, pattern).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// receive waits for the result of a background apply, failing after a bound.
func receive(t *testing.T, what string, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(60 * time.Second):
		t.Fatalf("%s never returned", what)
		return nil
	}
}

// meterIndex is the name of the meter kind's index on the property.
func meterIndex(property string) string {
	return "idx_" + derivedID(meterKind, "(props->>'"+property+"')")
}

// buildDeclaredIndexes builds the indexes of the kinds given, however few
// records they hold, for a test that reads what an index does.
func buildDeclaredIndexes(t *testing.T, ds *dataset, kinds ...string) {
	t.Helper()
	var ks []*vocabulary.Kind
	for _, identity := range kinds {
		k, ok := ds.registry().ByIdentity(identity)
		if !ok {
			t.Fatalf("%s is not declared", identity)
		}
		ks = append(ks, k)
	}
	stmts, refused := indexStatements(ks)
	if len(refused) > 0 {
		t.Fatal(refused)
	}
	for _, stmt := range stmts {
		if err := ensureIndex(context.Background(), ds.svc.admin, stmt, func(*sql.Conn) {}); err != nil {
			t.Fatal(err)
		}
	}
}

// declareMeter applies the meter kind and has one pass over the indexes.
func declareMeter(ctx context.Context, ds *dataset, indexed string) error {
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary(indexed)); err != nil {
		return err
	}
	return ds.svc.KeepIndexes(ctx)
}

// requireCurrentIndex asserts that the meter kind has one index, on the
// property, valid and with its statement as its comment, and that no scratch
// name and no INVALID index is left on records.
func requireCurrentIndex(t *testing.T, db *sql.DB, property string) {
	t.Helper()
	name, want := meterIndex(property), "'"+property+"'"
	var def string
	var valid bool
	var comment sql.NullString
	if err := db.QueryRow(`
		SELECT pg_get_indexdef(i.indexrelid), i.indisvalid, obj_description(i.indexrelid, 'pg_class')
		FROM pg_index i WHERE i.indexrelid = to_regclass($1)`, name).Scan(&def, &valid, &comment); err != nil {
		t.Fatalf("the index %s: %v", name, err)
	}
	if !valid || !strings.Contains(def, want) {
		t.Fatalf("the index is valid=%v with definition %s, want a valid index on %s", valid, def, want)
	}
	if !comment.Valid || !strings.HasPrefix(comment.String, "CREATE INDEX IF NOT EXISTS "+name+" ") || !strings.Contains(comment.String, want) {
		t.Fatalf("the index's comment is not its statement: %v", comment)
	}
	var invalid int
	if err := db.QueryRow(`
		SELECT count(*) FROM pg_index WHERE indrelid = to_regclass('records') AND NOT indisvalid`).Scan(&invalid); err != nil {
		t.Fatal(err)
	}
	if n := declaredIndexCount(t, db, meterKind); n != 1 || invalid != 0 {
		t.Fatalf("the kind has %d index(es), want one, and %d on records are INVALID, want none", n, invalid)
	}
}

// A changed index definition is rebuilt while another repository writes. The
// held reader makes the rebuild wait: the concurrent build for its snapshot,
// a plain DROP INDEX for its lock, and every write queues behind that DROP's
// ACCESS EXCLUSIVE request, including a write to a repository that declares
// nothing the rebuild touches. The write here must finish while the rebuild
// still waits.
func TestAnIndexRebuildDoesNotStallAnotherRepositorysWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(0, 0))
	if err := declareMeter(ctx, ds, "name"); err != nil {
		t.Fatalf("declare the meter kind: %v", err)
	}
	other := secondRepository(t, ds)
	if _, err := other.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(lampPackage, 0),
		vocabulary.KindManifest(lampPackage,
			map[string]any{"singular": "lamp"},
			map[string]any{"properties": map[string]any{"name": map[string]any{"type": "string"}}}),
	}); err != nil {
		t.Fatalf("declare the lamp kind in the other repository: %v", err)
	}
	db := rawDB(t, ds)

	release := holdRecords(t, db, false)
	applied := make(chan error, 1)
	go func() { applied <- declareMeter(ctx, ds, "email") }()
	waitFor(t, "the rebuild to wait on the held reader", func() bool {
		return sessionsWaiting(t, db, "%INDEX%") > 0
	})

	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	started := time.Now()
	_, werr := other.Put(wctx, substrate.ActorPerson, substrate.PutInput{
		Kind: lampKind, ID: fid("l1"), Properties: map[string]any{"name": "on"},
	})
	took := time.Since(started)
	cancel()
	stillWaiting := sessionsWaiting(t, db, "%INDEX%") > 0
	release()
	if err := receive(t, "the pass that rebuilds", applied); err != nil {
		t.Fatalf("the pass that rebuilds: %v", err)
	}
	if werr != nil {
		t.Fatalf("the other repository's write waited on the rebuild for %s: %v", took, werr)
	}
	if !stillWaiting {
		t.Fatal("the rebuild stopped waiting before the write finished, so the write proved nothing")
	}
	requireCurrentIndex(t, db, "email")
}

// failTheBuild declares the meter's index on email and has a pass build it
// while a held reader keeps the concurrent build waiting, ends the build's
// session with fn (pg_cancel_backend or pg_terminate_backend) once it waits,
// and returns the pass's result channel and the reader's release.
//
// The build waits on the reader only after its first transaction committed
// the INVALID scratch index, so the scratch index existing is part of what
// is waited for. A build that waits without it waits on its table lock, held
// by an autovacuum or autoanalyze of records, and ending it there leaves no
// scratch index for the caller to find.
func failTheBuild(t *testing.T, ds *dataset, db *sql.DB, fn string) (<-chan error, func()) {
	t.Helper()
	release := holdRecords(t, db, false)
	applied := make(chan error, 1)
	go func() { applied <- declareMeter(context.Background(), ds, "email") }()
	scratch := meterIndex("email") + "_new"
	waitFor(t, "the concurrent build to wait on the held reader", func() bool {
		var made bool
		if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, scratch).Scan(&made); err != nil {
			t.Fatal(err)
		}
		return made && sessionsWaiting(t, db, "CREATE INDEX CONCURRENTLY%") > 0
	})
	if _, err := db.Exec(`
		SELECT ` + fn + `(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND query ILIKE 'CREATE INDEX CONCURRENTLY%'`); err != nil {
		t.Fatal(err)
	}
	return applied, release
}

// A build that fails leaves an INVALID index under the scratch name, which
// writes still maintain, and the failing pass drops it before it goes on. Its
// drop waits for the held reader like the build did, which is how the test
// sees it run. Whoever asks is told why the index is not there.
func TestAFailedIndexBuildDropsItsScratchIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(0, 0))
	if err := declareMeter(ctx, ds, "name"); err != nil {
		t.Fatalf("declare the meter kind: %v", err)
	}
	db := rawDB(t, ds)

	applied, release := failTheBuild(t, ds, db, "pg_cancel_backend")
	waitFor(t, "the failed build's scratch index to be dropped", func() bool {
		return sessionsWaiting(t, db, "DROP INDEX CONCURRENTLY%_new") > 0
	})
	release()
	if err := receive(t, "the pass whose build was canceled", applied); err != nil {
		t.Fatal(err)
	}
	if n := declaredIndexCount(t, db, meterKind); n != 0 {
		t.Fatalf("the canceled build left the kind %d indexes, want none: nobody declares the one on name", n)
	}
	p, err := ds.DeclarationProgress(ctx)
	if err != nil || p.Indexes == nil || p.Indexes.Pending != 0 || len(p.Indexes.Failed) != 1 ||
		p.Indexes.Failed[0].Properties != "email" || !strings.Contains(p.Indexes.Failed[0].Reason, "canceling statement") {
		t.Fatalf("after the canceled build: %+v, %v", p.Indexes, err)
	}
	if err := ds.svc.KeepIndexes(ctx); err != nil {
		t.Fatalf("the next pass: %v", err)
	}
	requireCurrentIndex(t, db, "email")
}

// A build whose session dies cannot drop what it leaves. A boot does not wait
// for it, and the next pass drops it and builds the index.
func TestAScratchIndexADeadBuildLeftIsDroppedByTheNextPass(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open, closeSvc := reopenableWidgetDataset(t, WithTestIndexLimits(0, 0))
	ds := open()
	if err := declareMeter(ctx, ds, "name"); err != nil {
		t.Fatalf("declare the meter kind: %v", err)
	}
	db := rawDB(t, ds)
	built, release := failTheBuild(t, ds, db, "pg_terminate_backend")
	if err := receive(t, "the pass whose build died", built); err != nil {
		t.Fatal(err)
	}
	closeSvc()

	// The reader is still held, so a boot that dropped the leftover, or built
	// the index, would wait here for ever.
	ds = open()
	var valid bool
	if err := db.QueryRow(`SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass($1)`,
		meterIndex("email")+"_new").Scan(&valid); err != nil {
		t.Fatalf("the dead build left no scratch index, so this test proves nothing: %v", err)
	}
	if valid {
		t.Fatal("the dead build's scratch index is valid; a build that died leaves it INVALID")
	}
	release()
	if err := ds.svc.KeepIndexes(ctx); err != nil {
		t.Fatalf("the next pass: %v", err)
	}
	requireCurrentIndex(t, db, "email")
}

// The declarations two repositories hold of one kind may differ, and a third
// may agree with one of them. Each definition has one index, whoever declares
// it, and it stands for as long as one of them does.
func TestRepositoriesThatDeclareOneKindShareItsIndexes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(0, 0))
	other := secondRepository(t, ds)
	db := rawDB(t, ds)
	declare := func(d *dataset, indexed string, want ...string) {
		t.Helper()
		if err := declareMeter(ctx, d, indexed); err != nil {
			t.Fatalf("declare %s: %v", indexed, err)
		}
		if n := declaredIndexCount(t, db, meterKind); n != len(want) {
			t.Fatalf("the kind has %d indexes, want those on %v", n, want)
		}
		for _, property := range want {
			var there bool
			if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, meterIndex(property)).Scan(&there); err != nil || !there {
				t.Fatalf("no index on %s (%v)", property, err)
			}
		}
	}
	declare(ds, "name", "name")
	declare(other, "name", "name")
	declare(other, "email", "name", "email")
	declare(ds, "email", "email")
}

// declaredIndexCount is how many indexes on records are for the kind.
func declaredIndexCount(t *testing.T, db *sql.DB, kind string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`
		SELECT count(*) FROM pg_index
		WHERE indrelid = to_regclass('records') AND pg_get_indexdef(indexrelid) LIKE '%' || $1 || '%'`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
