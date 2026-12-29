package engine

// A list of one kind reads that kind's rows, however many another kind has
// beside it. The indexes it reads are built behind the listener, so these
// tests build them as the server does, and take each plan on ds.db, the
// application's pool, where row level security binds.

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

var actualRows = regexp.MustCompile(`actual rows=(\d+)(?:\.\d+)? loops=(\d+)`)

// mostRows is the most rows any node of an analyzed plan handled: what it
// returned and what it read and dropped.
func mostRows(t *testing.T, plan string) int {
	t.Helper()
	most := 0
	for _, m := range actualRows.FindAllStringSubmatch(plan, -1) {
		rows, _ := strconv.Atoi(m[1])
		loops, _ := strconv.Atoi(m[2])
		most = max(most, rows*loops)
	}
	for _, m := range rowsRemoved.FindAllStringSubmatch(plan, -1) {
		n, _ := strconv.Atoi(m[1])
		most = max(most, n)
	}
	if most == 0 {
		t.Fatalf("the plan names no rows:\n%s", plan)
	}
	return most
}

// rareAmongMany plants few contacts, then many things written after them, so
// a walk newest first meets every thing before the first contact. Each has an
// at, the contacts' the oldest.
func rareAmongMany(t *testing.T, ds *dataset, few, many int) {
	t.Helper()
	installShapes(t, ds)
	plant := func(kind string, n int, from time.Time) {
		t.Helper()
		if err := ds.inTx(context.Background(), substrate.ActorPerson, false, func(tx *txn) error {
			for i := range n {
				if _, err := tx.put(substrate.PutInput{
					Kind: kind, ID: fid(fmt.Sprintf("%s-%04d", kind, i)),
					Properties: map[string]any{"name": fmt.Sprintf("n%04d", i)},
				}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatalf("plant %s: %v", kind, err)
		}
		// The kinds bind no temporal trait. The column is what the index and
		// the order read, so it is set beside the write path.
		if _, err := ds.svc.admin.ExecContext(context.Background(), `
			UPDATE records r SET at = $2::timestamptz + n.i * interval '1 minute'
			FROM (SELECT id, row_number() OVER (ORDER BY id) AS i FROM records WHERE kind = $1) n
			WHERE r.kind = $1 AND r.id = n.id`, kind, from); err != nil {
			t.Fatalf("date %s: %v", kind, err)
		}
	}
	plant(shapesContact, few, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	plant(shapesThing, many, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	analyzeTables(t, ds)
}

func TestAListOfOneKindReadsItsOwnRows(t *testing.T) {
	t.Parallel()
	const few, many, first = 30, 1200, 10
	ctx := context.Background()
	log := &queryLog{}
	ds := openInternalDataset(t, WithTestQueryTracer(log))
	rareAmongMany(t, ds, few, many)

	reads := []struct {
		name, index string
		q           substrate.Query
		count       bool
	}{
		{name: "the default order", index: "records_kind_created_idx"},
		{name: "createdAt oldest first", index: "records_kind_created_idx", q: substrate.Query{OrderBy: []substrate.Order{{Property: "createdAt"}}}},
		{name: "updatedAt newest first", index: "records_kind_updated_idx", q: substrate.Query{OrderBy: []substrate.Order{{Property: "updatedAt", Desc: true}}}},
		{name: "at newest first", index: "records_kind_at_idx", q: substrate.Query{OrderBy: []substrate.Order{{Property: "at", Desc: true}}}},
		{name: "at oldest first since a day", index: "records_kind_at_idx", q: substrate.Query{
			OrderBy: []substrate.Order{{Property: "at"}},
			Filter:  substrate.Filter{Properties: map[string]substrate.Cond{"at": {Gte: "2020-01-01T00:10:00Z"}}},
		}},
		// Any of the three holds what a count reads.
		{name: "a count", index: "records_kind_", q: substrate.Query{Count: true}, count: true},
	}
	// read runs one list and explains the statement it sent.
	read := func(i int) (ids []string, plan string) {
		t.Helper()
		q := reads[i].q
		q.Filter.Kinds, q.First = []string{shapesContact}, first
		marker := "deleted_at IS NULL ORDER BY "
		if len(q.Filter.Properties) > 0 {
			marker = "NULLS FIRST"
		}
		if reads[i].count {
			marker = "SELECT count(*) FROM records"
		}
		sent := log.sent(t, marker, func() {
			page, err := ds.List(ctx, q)
			if err != nil {
				t.Fatalf("%s: %v", reads[i].name, err)
			}
			if page.Cursor == "" || (reads[i].count && (page.Count == nil || *page.Count != few)) {
				t.Fatalf("%s: cursor %q, count %v, want a further page and %d", reads[i].name, page.Cursor, page.Count, few)
			}
			for _, r := range page.Records {
				ids = append(ids, r.ID)
			}
		})
		return ids, analyzedPlan(t, ds, sent)
	}

	before := make([][]string, len(reads))
	for i, r := range reads {
		var plan string
		before[i], plan = read(i)
		if strings.Contains(plan, r.index) {
			t.Fatalf("%s reads %s before it was built:\n%s", r.name, r.index, plan)
		}
	}
	buildListIndexes(t, ds)
	analyzeTables(t, ds)
	for i, r := range reads {
		ids, plan := read(i)
		if !slices.Equal(ids, before[i]) {
			t.Errorf("%s answers %v with the index, %v without it", r.name, ids, before[i])
		}
		// A page reads one row past its end, and a count each row it counts.
		want := first + 1
		if r.count {
			want = few
			if !strings.Contains(plan, "Index Only Scan") {
				t.Errorf("%s visits rows, not the index alone:\n%s", r.name, plan)
			}
		}
		if n := mostRows(t, plan); !strings.Contains(plan, r.index) || n > want || strings.Contains(plan, "Sort") {
			t.Errorf("%s handled %d rows, want at most %d, read in order from %s:\n%s", r.name, n, want, r.index, plan)
		}
	}
}

// A word many records of other kinds hold is looked for in the rows of the
// listed kind while it holds few, and through the word's index, held to the
// kind, once it holds many. The page is the same.
func TestASearchReadsTheRowsOfAKindThatHoldsFew(t *testing.T) {
	t.Parallel()
	const few, many = 30, 1200
	ctx := context.Background()
	// The word matches the 30 contacts and 100 of the things.
	const word, matchMax = "n00*", 50
	var pages [][]string
	for _, tc := range []struct {
		name      string
		walkMax   int
		kinds     []string
		on, notOn string
	}{
		{name: "few rows, a word common elsewhere", walkMax: few, kinds: []string{shapesContact}, on: "fts @@", notOn: "records_matching_kinds"},
		{name: "many rows, a word rare among them", walkMax: few - 1, kinds: []string{shapesContact}, on: "records_matching_kinds", notOn: ", NULL, NULL)"},
		{name: "many rows, a word common among them", walkMax: few, kinds: []string{shapesContact, shapesThing}, on: "fts @@", notOn: "records_matching_kinds"},
	} {
		log := &queryLog{}
		ds := openInternalDataset(t, WithTestQueryTracer(log), WithSearchMatchMax(matchMax), WithSearchWalkMax(tc.walkMax))
		rareAmongMany(t, ds, few, many)
		var ids []string
		sent := log.sent(t, "ORDER BY created_at", func() {
			page, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{Kinds: tc.kinds, Search: word}, First: 200})
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			for _, r := range page.Records {
				if r.Kind == shapesContact {
					ids = append(ids, r.ID)
				}
			}
		})
		if !strings.Contains(sent.sql, tc.on) || strings.Contains(sent.sql, tc.notOn) {
			t.Errorf("%s: want %q and no %q in\n%s", tc.name, tc.on, tc.notOn, sent.sql)
		}
		slices.Sort(ids)
		if len(ids) != few {
			t.Errorf("%s: found %d contacts, want %d", tc.name, len(ids), few)
		}
		pages = append(pages, ids)
	}
	for _, ids := range pages[1:] {
		if !slices.Equal(ids, pages[0]) {
			t.Errorf("found %v and %v", pages[0], ids)
		}
	}
}

// A page of a window over one kind is read from the window's end, not sorted out
// of every row in the window, on the first page and past a key.
func TestAWindowOfOneKindReadsItsPageInOrder(t *testing.T) {
	t.Parallel()
	const rows, first = 300, 10
	ctx := context.Background()
	log := &queryLog{}
	ds := openCoreDataset(t, WithTestQueryTracer(log))
	const pkg, meeting = "listindex.test.dev/timeline", "listindex.test.dev/timeline/meeting"
	if err := enginetest.Install(ctx, ds, substrate.ActorPerson, enginetest.Manifest{Name: "timeline", Authority: pkg, Manifests: []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "meeting"}, map[string]any{
			"traits":     []any{vocabulary.TraitTemporalCore + "(range)"},
			"properties": map[string]any{"name": map[string]any{"type": "string"}},
		}),
	}}); err != nil {
		t.Fatalf("install: %v", err)
	}
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		for i := range rows {
			// Three share an instant, so the walk crosses ties.
			at := from.Add(time.Duration(i/3) * time.Hour)
			if _, err := tx.put(substrate.PutInput{Kind: meeting, ID: fid(fmt.Sprintf("m%03d", i)), Properties: map[string]any{
				"name": strconv.Itoa(i), "at": at.Format(time.RFC3339), "endsAt": at.Add(time.Minute).Format(time.RFC3339),
			}}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	buildListIndexes(t, ds)
	analyzeTables(t, ds)
	for _, desc := range []bool{true, false} {
		q := substrate.WindowQuery{Filter: substrate.Filter{Kinds: []string{meeting}}, From: from, To: from.AddDate(1, 0, 0), First: first, Desc: desc}
		seen := map[string]bool{}
		for page := range rows / first {
			var got *substrate.WindowPage
			sent := log.sent(t, "FROM records WHERE kind = $1 AND deleted_at IS NULL AND ((kind", func() {
				var err error
				if got, err = ds.Window(ctx, q); err != nil {
					t.Fatal(err)
				}
			})
			for _, r := range got.Rows {
				seen[r.ID] = true
			}
			if page < 2 {
				// Past a key, the rows of its instant are read again.
				plan := analyzedPlan(t, ds, sent)
				if n := mostRows(t, plan); !strings.Contains(plan, "records_kind_at_idx") || n > first+4 || strings.Contains(plan, "Sort") {
					t.Fatalf("desc %v, page %d: handled %d rows, want at most %d, read in order from records_kind_at_idx:\n%s", desc, page, n, first+4, plan)
				}
				// The plan above knows the values. The one for any value, which a
				// connection turns to after five reads, sorts a large kind where
				// the one kind stands in an array.
				if strings.Contains(sent.sql, "ANY(") {
					t.Fatalf("one kind is bound as an array: %s", sent.sql)
				}
			}
			last := got.Rows[len(got.Rows)-1]
			q.After = &substrate.WindowKey{At: *last.At, Kind: last.Kind, ID: last.ID}
		}
		if len(seen) != rows {
			t.Fatalf("desc %v: the pages held %d of %d rows", desc, len(seen), rows)
		}
	}
}

// A word many records of another kind hold and few of the listed one is read
// through the text index: what the search counts is the kind it lists. Counted
// over every kind it would match the word on each row of a large kind.
func TestASearchOfOneKindCountsThatKindsMatches(t *testing.T) {
	t.Parallel()
	log := &queryLog{}
	ds := openInternalDataset(t, WithTestQueryTracer(log), WithSearchMatchMax(5), WithSearchWalkMax(0))
	installShapes(t, ds)
	if err := ds.inTx(context.Background(), substrate.ActorPerson, false, func(tx *txn) error {
		for i := range 23 {
			kind := shapesThing
			if i < 3 {
				kind = shapesContact
			}
			if _, err := tx.put(substrate.PutInput{Kind: kind, ID: fid(fmt.Sprintf("w%02d", i)), Properties: map[string]any{"name": "harbor"}}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const throughIndex, onRow = "deleted_at IS NULL AND (kind, id) IN (SELECT m.kind", "deleted_at IS NULL AND fts @@ "
	for _, tc := range []struct {
		kinds []string
		sent  string
		want  int
	}{
		{[]string{shapesContact}, throughIndex, 3},
		{[]string{shapesThing}, onRow, 20},
		{[]string{shapesContact, shapesThing}, onRow, 23},
	} {
		log.sent(t, tc.sent, func() {
			page, err := ds.List(context.Background(), substrate.Query{Filter: substrate.Filter{Kinds: tc.kinds, Search: "harbor"}})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Records) != tc.want {
				t.Errorf("%v: %d records, want %d", tc.kinds, len(page.Records), tc.want)
			}
		})
	}
}

// buildListIndexes builds the list indexes the database lacks, as a pass
// begins.
func buildListIndexes(t *testing.T, ds *dataset) {
	t.Helper()
	ds.svc.buildIndexes(context.Background(), listIndexStatements())
	if failed := ds.svc.indexWork.resting(); len(failed) > 0 {
		t.Fatalf("the list indexes %v were not built", failed)
	}
}

// listIndexes is what the catalog holds under the list indexes' names: the
// oid of each valid one, 0 where there is none, and whether any scratch index
// is left.
func listIndexes(t *testing.T, ds *dataset) (oids []uint32, leftover bool) {
	t.Helper()
	for _, s := range listIndexStatements() {
		st, err := s.inspect(context.Background(), ds.svc.admin)
		if err != nil {
			t.Fatal(err)
		}
		var oid uint32
		if st.current(s.stmt) {
			if err := ds.svc.admin.QueryRow(`SELECT to_regclass($1)::oid`, s.name).Scan(&oid); err != nil {
				t.Fatal(err)
			}
		}
		oids, leftover = append(oids, oid), leftover || st.leftover
	}
	return oids, leftover
}

// A server that dies mid-build leaves an INVALID index that every write
// maintains and no read uses. The next boot serves without waiting for it,
// and the next build drops it and finishes. A build with nothing to do builds
// nothing.
func TestAListIndexBuildThatDiedIsFinishedByTheNextServer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open, closeSvc := reopenableWidgetDataset(t)
	ds := open()
	db := rawDB(t, ds)

	release := holdRecords(t, db, false)
	server, die := context.WithCancel(ctx)
	built := make(chan struct{})
	go func() {
		defer close(built)
		ds.svc.buildIndexes(server, listIndexStatements())
	}()
	waitFor(t, "the build to wait on the held reader", func() bool {
		_, leftover := listIndexes(t, ds)
		return leftover && sessionsWaiting(t, db, "CREATE INDEX CONCURRENTLY records_kind_%") > 0
	})
	if _, err := db.Exec(`
		SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND query ILIKE 'CREATE INDEX CONCURRENTLY records_kind_%'`); err != nil {
		t.Fatal(err)
	}
	die()
	<-built
	closeSvc()

	// The reader is still held, so a boot that dropped the leftover would
	// wait here for ever.
	ds = open()
	if oids, leftover := listIndexes(t, ds); !leftover || slices.Max(oids) != 0 {
		t.Fatalf("after the boot: indexes %v, leftover %v, want none and the one the dead build left", oids, leftover)
	}
	release()
	buildListIndexes(t, ds)
	first, leftover := listIndexes(t, ds)
	if leftover || slices.Min(first) == 0 {
		t.Fatalf("after the next build: indexes %v, leftover %v, want them all and none left over", first, leftover)
	}
	buildListIndexes(t, ds)
	if again, _ := listIndexes(t, ds); !slices.Equal(again, first) {
		t.Fatalf("a build with nothing to do replaced the indexes: %v, then %v", first, again)
	}
}
