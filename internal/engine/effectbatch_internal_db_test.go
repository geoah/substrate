package engine

// A function's effect list is applied with its targets read ahead a page at a
// time and with one statement for a record's marks, refs and embeds
// (readahead.go, marks.go applyMarks, refs.go insertRefRows). These tests hold
// that to two things: the store it leaves is the one the same effects leave
// applied one by one, and a record in a list costs a fixed, small number of
// statements.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	batchPackage = "batch.connectors.substrate.reamde.dev/batch"
	batchMail    = batchPackage + "/mail"
)

// newBatchDataset holds the shapes an effect list meets: a plain kind, a kind
// with references, an embedded property and a default, and a mapping's source.
func newBatchDataset(t *testing.T, opts ...Option) *dataset {
	t.Helper()
	ds := newRaceDataset(t, opts...)
	installContactSource(t, ds)
	if err := enginetest.Install(context.Background(), ds, substrate.ActorSystem, enginetest.Manifest{
		Name: "batch", Authority: batchPackage,
		Manifests: []map[string]any{
			vocabulary.PackageManifest(batchPackage, 1),
			vocabulary.KindManifest(batchPackage, map[string]any{"singular": "mail"}, map[string]any{
				"displayTemplate": "{subject}",
				"properties": map[string]any{
					"subject": map[string]any{"type": "string"},
					"text":    map[string]any{"type": "string", "embed": true},
					"note":    map[string]any{"type": "string"},
					"read":    map[string]any{"type": "bool", "default": false},
					"size":    map[string]any{"type": "int"},
					"thread":  map[string]any{"type": "reference", "kind": raceWidget},
					"to":      map[string]any{"type": "reference", "kind": raceWidget, "repeated": true},
				},
			}),
		},
	}); err != nil {
		t.Fatalf("install the mail kind: %v", err)
	}
	return ds
}

// randomEffects is n effects over a few records of each kind, so a list names
// one record often, in every state: absent, live, tombstoned, merged away.
func randomEffects(r *rand.Rand, n int) []effect {
	id := func(kind string) string { return fid(fmt.Sprintf("batch-%s-%d", kind, r.Intn(9))) }
	word := func() string { return []string{"one", "two", "three"}[r.Intn(3)] }
	props := func(kind string) map[string]any {
		switch kind {
		case raceWidget:
			return map[string]any{"name": word()}
		case csrcContact:
			p := map[string]any{"name": word()}
			if r.Intn(3) > 0 {
				p["email"] = word() + "@example.com"
			}
			return p
		}
		p := map[string]any{"subject": word()}
		if r.Intn(2) == 0 {
			p["text"] = word()
		}
		if r.Intn(2) == 0 {
			p["thread"] = id(raceWidget)
		}
		if r.Intn(2) == 0 {
			// The same record twice in one list is refused, so one in nine is.
			p["to"] = []any{id(raceWidget), id(raceWidget)}
		}
		if r.Intn(3) == 0 {
			p["size"] = r.Intn(3)
		}
		if r.Intn(3) == 0 {
			p[[]string{"text", "note", "thread", "to"}[r.Intn(4)]] = nil
		}
		return p
	}
	var out []effect
	for range n {
		kind := []string{raceWidget, batchMail, csrcContact}[r.Intn(3)]
		ef := effect{Action: effectPut, Type: kind, ID: id(kind)}
		switch p := r.Intn(100); {
		case p < 40:
			ef.Properties = props(kind)
		case p < 60:
			ef.Properties, ef.IfAbsent = props(kind), true
		case p < 85:
			ef.Action, ef.Properties = effectPatch, props(kind)
		case p < 88:
			v := int64(r.Intn(3))
			ef.Properties, ef.IfVersion = props(kind), &v
		case p < 94:
			ef.Action = effectDelete
		default:
			ef = effect{Action: effectMerge, Type: raceWidget, ID: id(raceWidget), Loser: id(raceWidget)}
		}
		out = append(out, ef)
	}
	return out
}

// batchLists is the workload: the lists a provider and a merge write, a list
// longer than a page, then random ones. A list that fails rolls back and the
// next goes on, so a refusal in the middle of one is part of it.
func batchLists() [][]effect {
	w := func(i int) string { return fid(fmt.Sprintf("batch-%s-%d", raceWidget, i)) }
	name := func(s string) map[string]any { return map[string]any{"name": s} }
	put := func(i int, s string) effect {
		return effect{Action: effectPut, Type: raceWidget, ID: w(i), Properties: name(s)}
	}
	patch := func(i int, s string) effect {
		return effect{Action: effectPatch, Type: raceWidget, ID: w(i), Properties: name(s)}
	}
	lists := [][]effect{
		{put(0, "a"), put(1, "b"), put(2, "c"), put(0, "a"), put(0, "z")},
		// One list merges a record it already addressed, writes at the former
		// id, puts there, and deletes through it.
		{patch(0, "x"), {Action: effectMerge, Type: raceWidget, ID: w(1), Loser: w(0)}, patch(0, "y")},
		{patch(0, "through"), put(0, "put through"), patch(1, "direct"), {Action: effectDelete, Type: raceWidget, ID: w(0)}, put(1, "back")},
		// A refusal in the middle: nothing of the list stays.
		{put(3, "never"), patch(4, "no such record"), put(5, "never")},
		{put(3, "d"), {Action: effectDelete, Type: raceWidget, ID: w(3)}, patch(3, "a tombstone refuses this")},
	}
	var long []effect
	for i := range 130 {
		long = append(long, effect{Action: effectPut, Type: batchMail, ID: fid(fmt.Sprintf("batch-long-%d", i)), Properties: map[string]any{
			"subject": fmt.Sprintf("s%d", i), "text": "t", "thread": w(1), "to": []any{w(1), w(2)},
		}})
	}
	lists = append(lists, long, long)
	r := rand.New(rand.NewSource(1))
	for i := range 60 {
		lists = append(lists, randomEffects(r, 2+i%14))
	}
	return lists
}

// runBatchLists applies the workload and returns what each list answered.
func runBatchLists(t *testing.T, ds *dataset, apply func(*txn, []effect) error) []string {
	t.Helper()
	var answers []string
	run := func(effects []effect) {
		err := ds.inTx(context.Background(), raceActor, false, func(tx *txn) error {
			tx.setEffectEmit([]string{raceWidget, batchMail, csrcContact})
			return apply(tx, effects)
		})
		answers = append(answers, fmt.Sprintf("list %d: %v", len(answers), err))
	}
	for _, list := range batchLists() {
		run(list)
	}
	// A split inside a list: the former id a page read ahead stops being one.
	loser, winner := fid("batch-split-loser"), fid("batch-split-winner")
	at := func(id, s string) effect {
		return effect{Action: effectPatch, Type: raceWidget, ID: id, Properties: map[string]any{"name": s}}
	}
	run([]effect{
		{Action: effectPut, Type: raceWidget, ID: loser, Properties: map[string]any{"name": "l"}},
		{Action: effectPut, Type: raceWidget, ID: winner, Properties: map[string]any{"name": "w"}},
		{Action: effectMerge, Type: raceWidget, ID: winner, Loser: loser},
	})
	var merge string
	if err := ds.db.QueryRowContext(context.Background(),
		`SELECT record_id FROM changelog WHERE kind = $1 AND op = 'put' ORDER BY seq DESC LIMIT 1`, kindRecordMerge).Scan(&merge); err != nil {
		t.Fatalf("the merge record: %v", err)
	}
	run([]effect{at(loser, "lands on the winner"), {Action: effectSplit, Type: raceWidget, MergeID: merge}, at(loser, "lands on the loser")})
	return answers
}

// batchTables are the rows the workload may move, but for the changelog's
// checksums, which `repository verify` holds.
var batchTables = map[string]string{
	"changelog":       `SELECT (to_jsonb(x) - 'hash')::text || x.payload::text FROM changelog x WHERE seq > $1 ORDER BY seq`,
	"records":         `SELECT to_jsonb(x)::text FROM records x WHERE x.kind NOT LIKE 'substrate.reamde.dev/%' AND $1::bigint > 0`,
	"property_marks":  `SELECT to_jsonb(x)::text FROM property_marks x WHERE x.record_kind NOT LIKE 'substrate.reamde.dev/%' AND $1::bigint > 0`,
	"refs":            `SELECT to_jsonb(x)::text FROM refs x WHERE x.src_kind NOT LIKE 'substrate.reamde.dev/%' AND $1::bigint > 0`,
	"annotations":     `SELECT to_jsonb(x)::text FROM annotations x WHERE $1::bigint > 0`,
	"former_ids":      `SELECT to_jsonb(x)::text FROM former_ids x WHERE $1::bigint > 0`,
	"property_offers": `SELECT to_jsonb(x)::text FROM property_offers x WHERE $1::bigint > 0`,
	"embed_queue":     `SELECT to_jsonb(x)::text FROM embed_queue x WHERE $1::bigint > 0`,
}

var (
	batchTimeRe = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|\+00:00)`)
	batchIDRe   = regexp.MustCompile(`\b[0-9a-hjkmnp-tv-z]{26}\b`)
)

// batchDump is the workload's rows, with each id named by its first
// appearance in the changelog and each time by its rank, so two runs that did
// the same thing dump the same text.
func batchDump(t *testing.T, ds *dataset, after int64, answers []string) string {
	t.Helper()
	ids, times := map[string]string{}, map[string]string{}
	named := func(s string) string {
		return batchIDRe.ReplaceAllStringFunc(s, func(id string) string {
			if ids[id] == "" {
				ids[id] = fmt.Sprintf("id%d", len(ids))
			}
			return ids[id]
		})
	}
	tables := map[string][]string{}
	for _, table := range slices.Concat([]string{"changelog"}, sortedKeys(batchTables)) {
		if tables[table] != nil {
			continue
		}
		rows, err := ds.db.QueryContext(context.Background(), batchTables[table], after)
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		lines := []string{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			for _, at := range batchTimeRe.FindAllString(s, -1) {
				times[strings.Replace(at, "+00:00", "Z", 1)] = ""
			}
			lines = append(lines, strings.ReplaceAll(s, ds.scope.Repository, "REPO"))
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
		tables[table] = lines
	}
	for i, at := range sortedKeys(times) {
		times[at] = fmt.Sprintf("time%d", i)
	}
	var b strings.Builder
	tables["changelog"] = append(tables["changelog"], answers...)
	for _, table := range slices.Concat([]string{"changelog"}, sortedKeys(batchTables)) {
		lines := tables[table]
		delete(tables, table)
		for i, line := range lines {
			lines[i] = table + " " + named(batchTimeRe.ReplaceAllStringFunc(line, func(at string) string {
				return times[strings.Replace(at, "+00:00", "Z", 1)]
			}))
		}
		if table != "changelog" {
			sort.Strings(lines)
		}
		if len(lines) > 0 {
			b.WriteString(strings.Join(lines, "\n") + "\n")
		}
	}
	return b.String()
}

func batchHead(t *testing.T, ds *dataset) int64 {
	t.Helper()
	var head sql.NullInt64
	if err := ds.db.QueryRowContext(context.Background(), `SELECT max(seq) FROM changelog`).Scan(&head); err != nil {
		t.Fatal(err)
	}
	return head.Int64
}

// The store and every answer are the same whether a list is applied with its
// pages read ahead or its effects one after another, and a rebuild, which
// folds one mark at a time, lands the same fold.
func TestEffectListLeavesWhatItsEffectsLeaveOneByOne(t *testing.T) {
	t.Parallel()
	listed := newBatchDataset(t)
	from := batchHead(t, listed)
	answers := runBatchLists(t, listed, func(tx *txn, effects []effect) error {
		return tx.applyEffects([]string{raceWidget, batchMail, csrcContact}, effects)
	})
	got := batchDump(t, listed, from, answers)
	// SUBSTRATE_TEST_BATCH_DUMP writes the dump to a file, to hold two builds
	// of the engine to each other.
	if path := os.Getenv("SUBSTRATE_TEST_BATCH_DUMP"); path != "" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refused := 0
	for _, a := range answers {
		if !strings.HasSuffix(a, "<nil>") {
			refused++
		}
	}
	if refused < 5 || refused > len(answers)*3/4 {
		t.Fatalf("%d of %d lists were refused: the workload no longer mixes both\n%s", refused, len(answers), strings.Join(answers, "\n"))
	}

	t.Run("one by one", func(t *testing.T) {
		single := newBatchDataset(t)
		from := batchHead(t, single)
		answers := runBatchLists(t, single, func(tx *txn, effects []effect) error {
			if err := tx.lockEffectTargets(effects); err != nil {
				return err
			}
			for _, ef := range effects {
				if err := tx.applyEffect(ef); err != nil {
					return err
				}
			}
			return nil
		})
		sameDump(t, got, batchDump(t, single, from, answers))
	})

	ctx := context.Background()
	before, err := listed.FoldSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listed.svc.RebuildRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if report, err := listed.svc.VerifyRepository(ctx, testdb.Repository(t)); err != nil || !report.OK {
		t.Fatalf("verify: %+v, %v", report, err)
	}
	after, err := listed.FoldSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sameDump(t, string(before), string(after))
}

func sameDump(t *testing.T, a, b string) {
	t.Helper()
	if a == b {
		return
	}
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			t.Fatalf("line %d of %d and %d differs:\n%.1500s\n%.1500s", i, len(x), len(y), x[i], y[i])
		}
	}
	t.Fatalf("%d lines against %d", len(x), len(y))
}

// A record in a list costs a fixed number of statements however many
// properties, references and embeds it carries, and the list's own reads and
// locks grow by the page, not by the record.
func TestEffectListStatementsPerRecord(t *testing.T) {
	t.Parallel()
	log := &batchStatements{}
	ds := newBatchDataset(t, WithTestQueryTracer(log))
	ctx := context.Background()
	const askPID = `SELECT pg_backend_pid()`
	hub := fid("batch-count-hub")
	apply := func(effects []effect) (int, []string) {
		t.Helper()
		log.take()
		// The tracer sees the whole pool, so only this transaction's
		// statements are counted, by the backend that ran them.
		var pid uint32
		if err := ds.inTx(ctx, raceActor, false, func(tx *txn) error {
			if err := tx.row(askPID).Scan(&pid); err != nil {
				return err
			}
			return tx.applyEffects([]string{raceWidget, batchMail}, effects)
		}); err != nil {
			t.Fatal(err)
		}
		// A connection the pool opened for this transaction was set up first.
		sqls := log.take()[pid]
		sqls = sqls[slices.Index(sqls, askPID)+1:]
		return len(sqls), sqls
	}
	to := []any{hub, fid("batch-count-to-1"), fid("batch-count-to-2")}
	apply([]effect{{Action: effectPut, Type: raceWidget, ID: hub, Properties: map[string]any{"name": "hub"}}})
	list := func(n int, tag string, change func(i int, ef *effect)) []effect {
		var out []effect
		for i := range n {
			ef := effect{Action: effectPut, Type: batchMail, ID: fid(fmt.Sprintf("batch-count-%s-%d", tag, i)), Properties: map[string]any{
				"subject": "s", "text": "t", "note": "n", "size": i, "read": true,
				"thread": hub, "to": to,
			}}
			if change != nil {
				change(i, &ef)
			}
			out = append(out, ef)
		}
		return out
	}
	patched := func(_ int, ef *effect) {
		ef.Action = effectPatch
		ef.Properties = map[string]any{"subject": "s2", "note": "n2", "text": "t2", "to": []any{hub}}
	}
	for _, c := range []struct {
		name string
		// most is the statements one more record may add to a list.
		most   int
		change func(i int, ef *effect)
	}{
		// The row, its refs, its marks, its embeds, its entry.
		{"create", 5, nil},
		// Nothing: a put that changes nothing upserts the row and stops.
		{"no-op put", 1, nil},
		{"no-op ifAbsent", 0, func(_ int, ef *effect) { ef.IfAbsent = true }},
		// The row, the refs read and cut, the marks, the embeds, the entry.
		{"patch", 6, patched},
	} {
		few, _ := apply(list(10, "few", c.change))
		many, sqls := apply(list(60, "many", c.change))
		if got := float64(many-few) / 50; got > float64(c.most) {
			t.Errorf("%s: 60 records cost %d statements and 10 cost %d: %.1f a record, want at most %d\n%s",
				c.name, many, few, got, c.most, strings.Join(sqls[len(sqls)-min(len(sqls), 20):], "\n"))
		} else {
			t.Logf("%s: %d statements for 10 records, %d for 60, %.1f a record", c.name, few, many, got)
		}
		// What a list costs beyond its records.
		if fixed := few - 10*c.most; fixed > 20 {
			t.Errorf("%s: a list of 10 costs %d statements beyond its records, want at most 20", c.name, fixed)
		}
	}
}

// batchStatements keeps the statements each backend was sent.
type batchStatements struct {
	mu   sync.Mutex
	sqls map[uint32][]string
}

func (s *batchStatements) TraceQueryStart(ctx context.Context, c *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sqls == nil {
		s.sqls = map[uint32][]string{}
	}
	pid := c.PgConn().PID()
	s.sqls[pid] = append(s.sqls[pid], strings.Join(strings.Fields(d.SQL), " "))
	return ctx
}

func (*batchStatements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (s *batchStatements) take() map[uint32][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.sqls
	s.sqls = nil
	return out
}

// A row read ahead answers a read FOR UPDATE only where the page locked it:
// the target of a put is locked, one a create-only put leaves alone is not.
func TestReadAheadLocksWhatTheEffectsLock(t *testing.T) {
	t.Parallel()
	ds := newRaceDataset(t)
	ctx := context.Background()
	put, minted, absent := fid("ahead-put"), fid("ahead-minted"), fid("ahead-absent")
	for _, id := range []string{put, minted} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: raceWidget, ID: id, Properties: map[string]any{"name": "n"}}); err != nil {
			t.Fatal(err)
		}
	}
	free := func(id string) bool {
		var n int
		if err := ds.db.QueryRowContext(ctx, `SELECT count(*) FROM (
			SELECT 1 FROM records WHERE kind = $1 AND id = $2 FOR UPDATE SKIP LOCKED) x`, raceWidget, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if err := ds.inTx(ctx, raceActor, false, func(tx *txn) error {
		list := []effect{
			{Action: effectPut, Type: raceWidget, ID: put},
			{Action: effectPut, Type: raceWidget, ID: minted, IfAbsent: true},
			{Action: effectPut, Type: raceWidget, ID: absent},
		}
		if err := tx.lockEffectTargets(list); err != nil {
			return err
		}
		if err := tx.readEffectsAhead(list); err != nil {
			return err
		}
		for _, c := range []struct {
			id                  string
			live, locked, known bool
		}{{put, true, true, true}, {minted, true, false, false}, {absent, false, false, true}} {
			ref := eref{Kind: raceWidget, ID: c.id}
			if row, known := tx.rowAhead(ref, false); !known || (row != nil) != c.live {
				t.Errorf("%s: read ahead known %v, row %v, want a known answer, live %v", c.id, known, row, c.live)
			}
			if _, known := tx.rowAhead(ref, true); known != c.known {
				t.Errorf("%s: a read FOR UPDATE is answered: %v, want %v", c.id, known, c.known)
			}
			if c.live && free(c.id) == c.locked {
				t.Errorf("%s: the row is locked: %v, want %v", c.id, !c.locked, c.locked)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A record's marks folded in one statement leave the rows, and record the
// effects, that folding them one after another does: a mark that says what
// the row holds and an unmark of nothing are not in the changelog. And every
// position of a list of references has its row.
func TestMarksFoldedTogetherRecordWhatMovedAlone(t *testing.T) {
	t.Parallel()
	ds := newBatchDataset(t)
	ctx := context.Background()
	ref := eref{Kind: batchMail, ID: fid("batch-marks")}
	to := []any{fid("batch-marks-0"), fid("batch-marks-1"), fid("batch-marks-2")}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: ref.Kind, ID: ref.ID, Properties: map[string]any{
		"subject": "s", "text": "t", "note": "n", "to": to,
	}}); err != nil {
		t.Fatal(err)
	}
	var held int
	if err := ds.db.QueryRowContext(ctx, `SELECT count(*) FROM refs WHERE src_kind = $1 AND src = $2 AND property = 'to'`, ref.Kind, ref.ID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != len(to) {
		t.Errorf("the record holds %d refs rows for %d references", held, len(to))
	}

	run := func(fold func(*txn, []foldOp) error) (out string) {
		undo := errors.New("roll back")
		err := ds.inTx(ctx, raceActor, false, func(tx *txn) error {
			stored := func() (out []string) {
				rows, err := tx.query(`SELECT to_jsonb(m)::text FROM property_marks m WHERE record_kind = $1 AND record_id = $2 ORDER BY property`, ref.Kind, ref.ID)
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				for rows.Next() {
					var s string
					if err := rows.Scan(&s); err != nil {
						t.Fatal(err)
					}
					out = append(out, s)
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				return out
			}
			tx.now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			mark := func(property, by string) foldOp { return tx.markOp(ref, property, mark{SetBy: by, SetAt: tx.now}) }
			// subject already says this; note moves; size is new; text goes;
			// thread had none.
			if _, err := tx.fold(mark("subject", "bundle:a")); err != nil {
				return err
			}
			tx.folded = nil
			if err := fold(tx, []foldOp{mark("subject", "bundle:a"), unmarkOp(ref, "text"), mark("note", "bundle:b"), unmarkOp(ref, "thread"), mark("size", "bundle:b")}); err != nil {
				return err
			}
			var moved []string
			for _, op := range tx.folded {
				moved = append(moved, string(op.Kind)+" "+op.Property)
			}
			if want := []string{"unmark text", "mark note", "mark size"}; !slices.Equal(moved, want) {
				t.Errorf("recorded %q, want %q", moved, want)
			}
			out = fmt.Sprintf("%+v\n%s", tx.folded, strings.Join(stored(), "\n"))
			return undo
		})
		if !errors.Is(err, undo) {
			t.Fatal(err)
		}
		return out
	}
	alone := run(func(tx *txn, ops []foldOp) error {
		for _, op := range ops {
			if _, err := tx.fold(op); err != nil {
				return err
			}
		}
		return nil
	})
	sameDump(t, alone, run(func(tx *txn, ops []foldOp) error { return tx.foldMarks(ref, ops) }))
}

// A refs row left behind by a record that is gone does not refuse the create
// of a record at its id: the create's own row replaces it.
func TestACreateReplacesARefsRowLeftBehind(t *testing.T) {
	t.Parallel()
	ds := newBatchDataset(t)
	ctx := context.Background()
	id, was, now := fid("batch-left"), fid("batch-left-was"), fid("batch-left-now")
	if err := ds.inTx(ctx, raceActor, true, func(tx *txn) error {
		return tx.insertRefRows(eref{Kind: batchMail, ID: id}, []refRow{{Property: "thread", Dst: eref{Kind: raceWidget, ID: was}}})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: batchMail, ID: id, Properties: map[string]any{"thread": now}}); err != nil {
		t.Fatalf("create over the row left behind: %v", err)
	}
	var dst string
	if err := ds.db.QueryRowContext(ctx, `SELECT string_agg(dst, ',') FROM refs WHERE src_kind = $1 AND src = $2`, batchMail, id).Scan(&dst); err != nil {
		t.Fatal(err)
	}
	if dst != now {
		t.Errorf("the record's refs rows name %q, want %q", dst, now)
	}
}
