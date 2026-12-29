package engine

// Which declared indexes stand, over the real catalog: an apply builds none,
// a pass builds them for a kind that has grown and drops them for one that
// has not, and neither has a write wait. The builds themselves are in
// indices_db_test.go.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// putMeters writes n meters, the ones a former call wrote among them.
func putMeters(t *testing.T, ds *dataset, n int) {
	t.Helper()
	for i := range n {
		if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
			Kind: meterKind, ID: fid(fmt.Sprintf("m%d", i)), Properties: map[string]any{"name": fmt.Sprintf("n%d", i)},
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// keepIndexes has one pass over the indexes and wants the meter kind to have
// that many after it.
func keepIndexes(t *testing.T, ds *dataset, db *sql.DB, when string, want int) {
	t.Helper()
	if err := ds.svc.KeepIndexes(context.Background()); err != nil {
		t.Fatalf("%s: %v", when, err)
	}
	if n := declaredIndexCount(t, db, meterKind); n != want {
		t.Fatalf("%s: the kind has %d index(es), want %d", when, n, want)
	}
}

// Declaring a kind builds no index, so it does not wait for a read that began
// before it, and what the declaration indexes can be asked for at once.
func TestADeclarationBuildsNoIndexAndWaitsForNoReader(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ds := openCoreDataset(t)
	db := rawDB(t, ds)
	release := holdRecords(t, db, false)
	defer release()
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatalf("declare the meter kind beside a held reader: %v", err)
	}
	if n := declaredIndexCount(t, db, meterKind); n != 0 {
		t.Fatalf("the apply built %d index(es)", n)
	}
	putMeters(t, ds, 2)
	page, err := ds.List(ctx, substrate.Query{
		Filter:  substrate.Filter{Kinds: []string{meterKind}, Properties: map[string]substrate.Cond{"name": {Eq: "n1"}}},
		OrderBy: []substrate.Order{{Property: "name"}},
	})
	if err != nil || len(page.Records) != 1 {
		t.Fatalf("a filter and an order on the property no index is on: %d record(s), %v", len(page.Records), err)
	}
}

// The index is built once one repository holds enough of the kind, by the
// next pass, and dropped once none does. A restart between any two passes
// changes nothing, since nothing is remembered.
func TestAnIndexFollowsTheRecordsOfItsKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	limits := WithTestIndexLimits(3, 2)
	open, closeSvc := reopenableWidgetDataset(t, func(o *options) { limits(o) })
	ds := open()
	db := rawDB(t, ds)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatal(err)
	}
	other := secondRepository(t, ds)
	if _, err := other.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatal(err)
	}
	putMeters(t, ds, 2)
	putMeters(t, other, 2)
	keepIndexes(t, ds, db, "two repositories of two records", 0)
	putMeters(t, ds, 3)
	keepIndexes(t, ds, db, "a third record", 1)
	requireCurrentIndex(t, db, "name")

	restart := func(build, drop int) {
		t.Helper()
		closeSvc()
		limits = WithTestIndexLimits(build, drop)
		ds = open()
	}
	restart(5, 3)
	keepIndexes(t, ds, db, "between the two limits", 1)
	restart(5, 4)
	keepIndexes(t, ds, db, "below the lower limit", 0)
}

// An index an older release built is known by its definition, not its name,
// and one of a definition nobody declares any more goes.
func TestTheIndexesOfAnOlderReleaseAreKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open, closeSvc := reopenableWidgetDataset(t, WithTestIndexLimits(1, 1))
	ds := open()
	db := rawDB(t, ds)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatal(err)
	}
	putMeters(t, ds, 1)
	byPlace := "idx_" + derivedID(meterKind, "0")
	oid := func() (oid uint32) {
		t.Helper()
		if err := db.QueryRow(`SELECT coalesce(to_regclass($1)::oid, 0)`, byPlace).Scan(&oid); err != nil {
			t.Fatal(err)
		}
		return oid
	}
	stmt := `CREATE INDEX IF NOT EXISTS ` + byPlace + ` ON records (repository, (props->>'name')) WHERE kind = '` + meterKind + `'`
	for _, q := range []string{stmt, `COMMENT ON INDEX ` + byPlace + ` IS ` + sqlLiteral(stmt)} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	built := oid()
	closeSvc()
	ds = open()
	keepIndexes(t, ds, db, "over the older index", 1)
	if now := oid(); now != built {
		t.Fatalf("the older index was replaced: %d, then %d", built, now)
	}
	if err := declareMeter(ctx, ds, "email"); err != nil {
		t.Fatal(err)
	}
	if now := oid(); now != 0 {
		t.Fatal("the older index outlived its declaration")
	}
	requireCurrentIndex(t, db, "email")
}

// A drop waits for an older reader for as long as its limit and no longer, a
// write waits for neither, and the next pass drops what was left.
func TestADropGivesUpOnAnOlderReader(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	limits := WithTestIndexLimits(1, 1)
	open, closeSvc := reopenableWidgetDataset(t, func(o *options) { limits(o) })
	ds := open()
	db := rawDB(t, ds)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatal(err)
	}
	putMeters(t, ds, 1)
	keepIndexes(t, ds, db, "one record", 1)
	closeSvc()
	limits = WithTestIndexLimits(1000, 1000)
	ds = open()

	release := holdRecords(t, db, false)
	kept := make(chan error, 1)
	go func() { kept <- ds.svc.KeepIndexes(ctx) }()
	waitFor(t, "the drop to wait on the held reader", func() bool {
		return sessionsWaiting(t, db, "DROP INDEX CONCURRENTLY%") > 0
	})
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := ds.Put(wctx, substrate.ActorPerson, substrate.PutInput{
		Kind: meterKind, ID: fid("beside"), Properties: map[string]any{"name": "beside"},
	}); err != nil {
		t.Fatalf("a write beside the drop: %v", err)
	}
	if err := receive(t, "the pass beside the reader", kept); err != nil {
		t.Fatalf("the pass whose drop gave up: %v", err)
	}
	if n := declaredIndexCount(t, db, meterKind); n != 1 {
		t.Fatalf("the kind has %d index(es) while the reader holds the table, want the one that waits to go", n)
	}
	release()
	keepIndexes(t, ds, db, "the reader gone", 0)
}

// An index that cannot be built, or not even rendered, keeps no other from
// being built and nothing from being dropped. Whoever asks is told why it is
// not there, and it is tried again after a pause.
func TestAnIndexThatCannotBeBuiltKeepsNoOtherBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open, closeSvc := reopenableWidgetDataset(t, WithTestIndexLimits(1, 1))
	ds := open()
	db := rawDB(t, ds)
	docs := meterVocabulary("name")
	declared := docs[1]["data"].(map[string]any)
	declared["indices"] = append(declared["indices"].([]any), map[string]any{"properties": []any{"email"}})
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatal(err)
	}
	// Random, since a btree compresses what it holds.
	long := make([]byte, 3000)
	_, _ = rand.Read(long)
	write := func(name string) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: meterKind, ID: fid("m"), Properties: map[string]any{"name": name, "email": "m@example.com"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	write(hex.EncodeToString(long))
	const surplus = "idx_aaaaaaaaaaaa"
	if _, err := db.Exec(`CREATE INDEX ` + surplus + ` ON records (repository) WHERE kind = 'example.com/garden/plant'`); err != nil {
		t.Fatal(err)
	}
	// A declaration stored by an earlier release, which this one refuses.
	kind, _ := ds.registry().ByIdentity(meterKind)
	kind.Indices = append(kind.Indices, []string{"meta.color"})
	stands := func(name string) (there bool) {
		t.Helper()
		if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, name).Scan(&there); err != nil {
			t.Fatal(err)
		}
		return there
	}

	ds.svc.indexLimits.retry = time.Hour
	keepIndexes(t, ds, db, "beside a value too long for an index", 1)
	if !stands(meterIndex("email")) || stands(surplus) {
		t.Fatalf("the index on email stands: %v, and the one nobody declares: %v", stands(meterIndex("email")), stands(surplus))
	}
	p, err := ds.DeclarationProgress(ctx)
	if err != nil || p.Indexes == nil || p.Indexes.Pending != 0 || len(p.Indexes.Failed) != 2 {
		t.Fatalf("after the pass: %+v, %v", p.Indexes, err)
	}
	if f := p.Indexes.Failed[0]; f.Kind != meterKind || f.Properties != "name" || f.RetryAt == nil || !strings.Contains(f.Reason, "exceeds btree") {
		t.Errorf("the index on name failed as %+v", f)
	}
	if f := p.Indexes.Failed[1]; f.Properties != "meta.color" || f.RetryAt != nil || !strings.Contains(f.Reason, "not an indexable column") {
		t.Errorf("the index nobody can build failed as %+v", f)
	}
	write("short")
	keepIndexes(t, ds, db, "before the next try is due", 1)
	closeSvc()
	ds = open()
	keepIndexes(t, ds, db, "the next try, the value shorter", 2)
	if p, err := ds.DeclarationProgress(ctx); err != nil || p.Indexes != nil {
		t.Fatalf("with both built: %+v, %v", p.Indexes, err)
	}
}

// An apply refuses an index over more properties than one takes, since no
// pass could ever build it.
func TestAnApplyRefusesAnIndexOverTooManyProperties(t *testing.T) {
	t.Parallel()
	ds := openCoreDataset(t)
	docs := meterVocabulary("name")
	declared := docs[1]["data"].(map[string]any)
	properties := declared["properties"].(map[string]any)
	var over []any
	for i := range maxIndexProperties + 1 {
		name := fmt.Sprintf("p%d", i)
		properties[name], over = map[string]any{"type": "string"}, append(over, name)
	}
	apply := func(over []any) error {
		declared["indices"] = []any{map[string]any{"properties": over}}
		_, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, docs)
		return err
	}
	if err := apply(over); !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "names 32 properties") {
		t.Fatalf("an index over %d properties: %v", len(over), err)
	}
	if err := apply(over[1:]); err != nil {
		t.Fatalf("an index over %d properties: %v", len(over)-1, err)
	}
	ds.svc.indexLimits = indexLimits{}
	if err := ds.svc.KeepIndexes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := declaredIndexCount(t, rawDB(t, ds), meterKind); n != 1 {
		t.Fatalf("the index over %d properties was not built", len(over)-1)
	}
}

// A drop that gave up leaves the index INVALID under its own name. Where the
// kind is worth it again by the next pass, that pass builds it and does not
// drop what it built.
func TestAnIndexWhoseDropGaveUpIsBuiltOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(1, 1))
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatal(err)
	}
	db := rawDB(t, ds)
	putMeters(t, ds, 1)
	keepIndexes(t, ds, db, "one record", 1)
	if _, err := db.Exec(`UPDATE pg_index SET indisvalid = false WHERE indexrelid = to_regclass($1)`, meterIndex("name")); err != nil {
		t.Fatal(err)
	}
	keepIndexes(t, ds, db, "over the invalid one", 1)
	requireCurrentIndex(t, db, "name")
}

// The indexes a kind has use for are counted when somebody asks, not when the
// last pass looked, and asking brings the next pass.
func TestAKindThatGrewSaysAtOnceThatItLacksAnIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(3, 2))
	if err := declareMeter(ctx, ds, "name"); err != nil {
		t.Fatal(err)
	}
	putMeters(t, ds, 2)
	if p, err := ds.DeclarationProgress(ctx); err != nil || p.Indexes != nil {
		t.Fatalf("a kind of two records: %+v, %v", p.Indexes, err)
	}
	putMeters(t, ds, 3)
	p, err := ds.DeclarationProgress(ctx)
	if err != nil || p.Indexes == nil || p.Indexes.Pending != 1 || !slices.Equal(p.Indexes.Kinds, []string{meterKind}) {
		t.Fatalf("a kind of three records: %+v, %v", p.Indexes, err)
	}
	select {
	case <-ds.svc.IndexesAsked():
	default:
		t.Fatal("whoever asked waits for the next pass")
	}
	keepIndexes(t, ds, rawDB(t, ds), "the pass it asked for", 1)
	if p, err := ds.DeclarationProgress(ctx); err != nil || p.Indexes != nil {
		t.Fatalf("with the index built: %+v, %v", p.Indexes, err)
	}
}

// Two repositories may each declare a kind of one name in their own way. The
// records of one are no reason for the other's index.
func TestAnIndexIsForTheRecordsOfTheRepositoriesThatDeclareIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(3, 2))
	other := secondRepository(t, ds)
	db := rawDB(t, ds)
	if err := declareMeter(ctx, ds, "name"); err != nil {
		t.Fatal(err)
	}
	if err := declareMeter(ctx, other, "email"); err != nil {
		t.Fatal(err)
	}
	putMeters(t, ds, 5)
	for who, d := range map[string]*dataset{"ada": ds, "ben": other} {
		p, err := d.DeclarationProgress(ctx)
		if pending := p.Indexes != nil; err != nil || pending != (d == ds) {
			t.Fatalf("%s reads %+v, %v", who, p.Indexes, err)
		}
	}
	keepIndexes(t, ds, db, "five records of one repository", 1)
	requireCurrentIndex(t, db, "name")
}

// A property without an index is filtered over its own kind's records, not
// the table's.
func TestAFilterOfASmallKindReadsItsOwnRows(t *testing.T) {
	t.Parallel()
	const few, many = 30, 1200
	ctx := context.Background()
	log := &queryLog{}
	ds := openInternalDataset(t, WithTestQueryTracer(log))
	rareAmongMany(t, ds, few, many)
	if err := ds.svc.KeepIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	analyzeTables(t, ds)
	sent := log.sent(t, " ORDER BY created_at", func() {
		page, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{
			Kinds: []string{shapesContact}, Properties: map[string]substrate.Cond{"name": {Eq: "n0007"}},
		}})
		if err != nil || len(page.Records) != 1 {
			t.Fatalf("%d record(s), %v", len(page.Records), err)
		}
	})
	if plan := analyzedPlan(t, ds, sent); mostRows(t, plan) > few || strings.Contains(plan, "idx_") {
		t.Fatalf("the filter read more than the kind's %d rows, or an index of its own:\n%s", few, plan)
	}
}

// openTransaction is a session of its own named a yearly report, holding what
// stmt takes.
func openTransaction(t *testing.T, db *sql.DB, stmt string, args ...any) (release func()) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SET application_name = 'a yearly report'`, `BEGIN ISOLATION LEVEL REPEATABLE READ`} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.ExecContext(ctx, stmt, args...); err != nil {
		t.Fatal(err)
	}
	return func() {
		_, _ = conn.ExecContext(ctx, `ROLLBACK`)
		_ = conn.Close()
	}
}

// Whoever waits for an apply reads what it is at and whom it waits for, and
// one that is given up leaves nothing declared.
func TestAnApplySaysWhomItWaitsFor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t)
	db := rawDB(t, ds)
	if p, err := ds.DeclarationProgress(ctx); err != nil || p.Apply != nil || p.Indexes != nil {
		t.Fatalf("with nothing under way: %+v, %v", p, err)
	}
	release := openTransaction(t, db, `SELECT pg_advisory_xact_lock(`+advisoryKeySQL+`)`, ds.scope.lockKey(changelogLockKey))
	defer release()
	actx, giveUp := context.WithCancel(ctx)
	applied := make(chan error, 1)
	go func() {
		_, err := ds.ApplyVocabularyDocuments(actx, substrate.ActorPerson, meterVocabulary("name"))
		applied <- err
	}()
	var got *substrate.ApplyProgress
	waitFor(t, "the apply to say it waits", func() bool {
		p, err := ds.DeclarationProgress(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got = p.Apply
		return got != nil && got.WaitingFor != nil
	})
	if got.Step == "" || got.WaitingFor.Application != "a yearly report" || got.WaitingFor.Since == nil {
		t.Fatalf("the apply says %+v, waiting for %+v", got, got.WaitingFor)
	}
	giveUp()
	if err := receive(t, "the abandoned apply", applied); err == nil {
		t.Fatal("the abandoned apply succeeded")
	}
	release()
	if _, ok := ds.registry().ByIdentity(meterKind); ok {
		t.Fatal("the abandoned apply declared its kind")
	}
	if p, err := ds.DeclarationProgress(ctx); err != nil || p.Apply != nil {
		t.Fatalf("after the apply ended: %+v, %v", p.Apply, err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatalf("the apply once more: %v", err)
	}
}

// The indexes a declaration still lacks are told right after the apply, the
// build under way with its number and whom it waits for, and another
// repository's kind to nobody.
func TestAnIndexBuildSaysWhomItWaitsFor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t, WithTestIndexLimits(0, 0))
	other := secondRepository(t, ds)
	db := rawDB(t, ds)
	if err := ds.svc.KeepIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, meterVocabulary("name")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ds.svc.IndexesAsked():
	default:
		t.Fatal("the apply asked for no pass")
	}
	p, err := ds.DeclarationProgress(ctx)
	if err != nil || p.Indexes == nil || p.Indexes.Pending != 1 || p.Indexes.Building != nil {
		t.Fatalf("right after the apply: %+v, %v", p.Indexes, err)
	}

	release := openTransaction(t, db, `SELECT count(*) FROM records`)
	kept := make(chan error, 1)
	go func() { kept <- ds.svc.KeepIndexes(ctx) }()
	var b *substrate.IndexBuild
	waitFor(t, "the build to say it waits", func() bool {
		p, err := ds.DeclarationProgress(ctx)
		if err != nil {
			t.Fatal(err)
		}
		b = nil
		if p.Indexes != nil {
			b = p.Indexes.Building
		}
		return b != nil && b.WaitingFor != nil && b.WaitingFor.Application == "a yearly report"
	})
	if b.Kind != meterKind || b.Number != 1 || b.Of != 1 || b.WaitingFor.Since == nil || b.WaitingFor.Writes {
		t.Errorf("the build says %+v, waiting for %+v", b, b.WaitingFor)
	}
	theirs, err := other.DeclarationProgress(ctx)
	if err != nil || theirs.Indexes == nil || theirs.Indexes.Pending != 0 || theirs.Indexes.Building == nil || theirs.Indexes.Building.Kind != "" {
		t.Errorf("another repository reads %+v, %v", theirs.Indexes, err)
	}
	release()
	if err := receive(t, "the pass", kept); err != nil {
		t.Fatal(err)
	}
	if p, err := ds.DeclarationProgress(ctx); err != nil || p.Indexes != nil {
		t.Fatalf("with every index built: %+v, %v", p.Indexes, err)
	}
}
