package engine

// THE CHANGELOG'S HEAD IS READ AS ITS NEWEST ENTRY (#1568). Every repository's
// statements run on one pool, and a connection keeps the plan it first made
// for a statement. The repository is a setting the row level security policy
// reads, so that plan is made for the repository the connection served then.
// `max(seq)` planned for a repository of few entries is an Aggregate over the
// repository's whole range of the key, and a connection that kept it walked
// every entry of a large repository for each head it read: 20 to 80 seconds a
// read, once per record trigger's turn. The plans here are taken the way the
// fault was found: one connection, as the application's role, plans each
// statement while it is pinned to the small repository and is then pinned to
// the large one.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	headLargeRepository = "rnd-head-large"
	headSmallRepository = "rnd-head-small"
	headEmptyRepository = "rnd-head-empty"
	headLargeEntries    = 3000
	headSmallEntries    = 3
)

// headConn is one connection that carries the application's role and no
// repository, as the shared repository pool's connections do, for the test to
// pin the way scopedConnector pins each one it hands out. A generic plan is
// forced on it, so a statement with parameters is planned at its first run
// and kept, as one without parameters always is; on the pool Postgres comes
// to the kept plan after the statement's fifth run on a connection. Parallel
// plans are allowed on it, at the stock setting, whatever the server's: for
// one row the Aggregate and the walk back cost the same, and Postgres takes
// the Aggregate because it is the parallel safe one of the two.
func headConn(t *testing.T, ctx context.Context, dsn string) *sql.Conn {
	t.Helper()
	db, err := openPool(dsn, "", roleApp)
	if err != nil {
		t.Fatalf("open the application's pool: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("take a connection: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	var role string
	if err := conn.QueryRowContext(ctx, `SELECT current_user`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != roleApp {
		t.Fatalf("the connection runs as %q, want %q: a plan taken past the policy proves nothing", role, roleApp)
	}
	for _, setting := range []string{
		`SET plan_cache_mode = force_generic_plan`,
		`SET max_parallel_workers_per_gather = 2`,
	} {
		if _, err := conn.ExecContext(ctx, setting); err != nil {
			t.Fatalf("%s: %v", setting, err)
		}
	}
	return conn
}

// pinHead pins the connection to a repository as scopedConnector does.
func pinHead(t *testing.T, ctx context.Context, conn *sql.Conn, repository string) {
	t.Helper()
	if _, err := conn.ExecContext(ctx, `SELECT set_config($1, $2, false)`, repositorySetting, repository); err != nil {
		t.Fatalf("pin the connection to %s: %v", repository, err)
	}
}

// seedHeadFixture writes the two changelogs through the policy, each line a
// transaction of its own, and takes the table's statistics between them: the
// large repository is all the planner knows, so it estimates one row for the
// small one, as it does on a table where a repository is too small for a
// sample to hold. Autovacuum is off for the table, so the statistics the
// plans are made from are these and no pass changes them between two plans.
func seedHeadFixture(t *testing.T, ctx context.Context, dsn string, conn *sql.Conn) {
	t.Helper()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()
	if _, err := admin.ExecContext(ctx, `ALTER TABLE changelog SET (autovacuum_enabled = false)`); err != nil {
		t.Fatalf("turn autovacuum off for the fixture: %v", err)
	}
	write := func(repository string, entries int) {
		pinHead(t, ctx, conn, repository)
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO changelog (seq, actor, op, record_id, kind, principal, txn)
			SELECT g, 'writer', 'put', 'record-' || g, 'fixture.example.com/things/thing', '', g
			FROM generate_series(1, $1::bigint) g`, entries); err != nil {
			t.Fatalf("write %d entries of %s: %v", entries, repository, err)
		}
	}
	write(headLargeRepository, headLargeEntries)
	if _, err := admin.ExecContext(ctx, `ANALYZE changelog`); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	write(headSmallRepository, headSmallEntries)
}

// headPlanNode is what this test reads of one node of an EXPLAIN (FORMAT
// JSON) plan.
type headPlanNode struct {
	NodeType      string         `json:"Node Type"`
	RelationName  string         `json:"Relation Name"`
	IndexName     string         `json:"Index Name"`
	ScanDirection string         `json:"Scan Direction"`
	Plans         []headPlanNode `json:"Plans"`
}

// scansChangelog reports whether the node reads the changelog's rows or one
// of its indexes: an Insert or an Update names the table too and reads
// nothing.
func (n headPlanNode) scansChangelog() bool {
	return n.RelationName == "changelog" && strings.HasSuffix(n.NodeType, "Scan")
}

// keptPlan is the plan the connection holds for a prepared statement, as its
// nodes and as the text a failure prints.
func keptPlan(t *testing.T, ctx context.Context, conn *sql.Conn, name, args string) (headPlanNode, string) {
	t.Helper()
	var raw []byte
	if err := conn.QueryRowContext(ctx, `EXPLAIN (FORMAT JSON) EXECUTE `+name+args).Scan(&raw); err != nil {
		t.Fatalf("explain %s: %v", name, err)
	}
	var plans []struct {
		Plan headPlanNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
		t.Fatalf("read the plan of %s (%v): %s", name, err, raw)
	}
	return plans[0].Plan, explainPlan(t, ctx, conn, `EXPLAIN (COSTS OFF) EXECUTE `+name+args)
}

// walksBackFromTheEnd answers what keeps a plan from being the newest-row
// walk, "" for nothing: it reads the changelog only through the primary key,
// backward, each read under a Limit of its own, and aggregates nothing.
func walksBackFromTheEnd(plan headPlanNode) string {
	scans := 0
	var faults []string
	var walk func(n headPlanNode, parent string)
	walk = func(n headPlanNode, parent string) {
		switch {
		case n.NodeType == "Aggregate":
			faults = append(faults, "it aggregates")
		case n.scansChangelog():
			scans++
			switch {
			case n.NodeType != "Index Only Scan" && n.NodeType != "Index Scan":
				faults = append(faults, "it reads the changelog with a "+n.NodeType)
			case n.IndexName != "changelog_pkey":
				faults = append(faults, "it reads the changelog through "+n.IndexName)
			case n.ScanDirection != "Backward":
				faults = append(faults, "it reads the key "+strings.ToLower(n.ScanDirection))
			case parent != "Limit":
				faults = append(faults, "its read of the key is under a "+parent+", not a Limit")
			}
		}
		for _, child := range n.Plans {
			walk(child, n.NodeType)
		}
	}
	walk(plan, "")
	if len(faults) == 0 && scans == 0 {
		return "it does not read the changelog"
	}
	return strings.Join(faults, " and ")
}

// aggregatesTheWholeRange reports whether the plan is the fault: an
// Aggregate fed by a read of the changelog that nothing limits.
func aggregatesTheWholeRange(plan headPlanNode) bool {
	found := false
	var walk func(n headPlanNode)
	walk = func(n headPlanNode) {
		if n.NodeType == "Aggregate" {
			for _, child := range n.Plans {
				if child.scansChangelog() {
					found = true
				}
			}
		}
		for _, child := range n.Plans {
			walk(child)
		}
	}
	walk(plan)
	return found
}

func TestAHeadReadPlannedForASmallRepositoryWalksBackFromTheEndOfALargeOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := MigratedDSN(t)
	conn := headConn(t, ctx, dsn)
	seedHeadFixture(t, ctx, dsn, conn)

	// Every statement that reads the head or the newest line under a bound,
	// as the engine sends it. args are the EXPLAIN EXECUTE's, which takes
	// literals: an EXPLAIN without ANALYZE runs nothing, so no append here
	// writes a line.
	statements := []struct {
		name, sql, args string
	}{
		{"head", `SELECT ` + changelogHeadSQL, ""},
		{"head_or_null", `SELECT ` + changelogHeadOrNullSQL, ""},
		{"append_change", appendChangeSQL, `(now(), 'writer', '', '', 'put', 'r', 'k', '{}', NULL)`},
		{"flush_bulk_entries", flushBulkEntriesSQL, `(now(), '{writer}', '{""}', '{""}', '{put}', '{r}', '{k}', '{"{}"}', '{0}')`},
		{"line_below_transaction", lineBelowTransactionSQL, fmt.Sprintf(`(%d)`, headLargeEntries)},
	}
	// What the head was read with, kept beside them: it shows the fixture
	// holds the fault, so a pass below is not a fixture that cannot fail.
	const maxSeq = `SELECT coalesce(max(seq), 0) FROM changelog`

	pinHead(t, ctx, conn, headSmallRepository)
	for _, s := range append(statements, struct{ name, sql, args string }{"max_seq", maxSeq, ""}) {
		if _, err := conn.ExecContext(ctx, `PREPARE `+s.name+` AS `+s.sql); err != nil {
			t.Fatalf("prepare %s: %v", s.name, err)
		}
		// Planned here, for the small repository, and kept.
		keptPlan(t, ctx, conn, s.name, s.args)
	}
	pinHead(t, ctx, conn, headLargeRepository)

	if plan, text := keptPlan(t, ctx, conn, "max_seq", ""); !aggregatesTheWholeRange(plan) {
		t.Fatalf("max(seq) planned for the small repository does not aggregate the large one's whole range here, "+
			"so this fixture no longer shows the fault the statements below are held against:\n%s", text)
	}
	for _, s := range statements {
		t.Run(s.name, func(t *testing.T) {
			plan, text := keptPlan(t, ctx, conn, s.name, s.args)
			if fault := walksBackFromTheEnd(plan); fault != "" {
				t.Fatalf("planned for the small repository and run for the large one, %s:\n%s", fault, text)
			}
		})
	}
}

// The value each statement answers: the head of the repository the
// connection is pinned to, 0 or NULL for a changelog that holds nothing, and
// an append at the seq after it.
func TestTheHeadIsTheNewestSeqAndAnAppendLandsAfterIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := MigratedDSN(t)
	conn := headConn(t, ctx, dsn)
	seedHeadFixture(t, ctx, dsn, conn)

	for _, c := range []struct {
		repository string
		head       int64
	}{
		{headSmallRepository, headSmallEntries},
		{headLargeRepository, headLargeEntries},
		{headEmptyRepository, 0},
	} {
		t.Run(c.repository, func(t *testing.T) {
			pinHead(t, ctx, conn, c.repository)
			var head int64
			if err := conn.QueryRowContext(ctx, `SELECT `+changelogHeadSQL).Scan(&head); err != nil {
				t.Fatalf("read the head: %v", err)
			}
			var orNull sql.NullInt64
			if err := conn.QueryRowContext(ctx, `SELECT `+changelogHeadOrNullSQL).Scan(&orNull); err != nil {
				t.Fatalf("read the head or NULL: %v", err)
			}
			table, err := tableChangelogHead(ctx, conn)
			if err != nil {
				t.Fatal(err)
			}
			if head != c.head || table != c.head || orNull.Int64 != c.head || orNull.Valid != (c.head > 0) {
				t.Fatalf("the head reads %d, %d through tableChangelogHead and %+v where NULL stands for none, want %d",
					head, table, orNull, c.head)
			}

			// The newest line at or below the head that is not of the
			// transaction ending there: the line before it, each line being a
			// transaction of its own, and none below the first.
			var below sql.NullInt64
			if err := conn.QueryRowContext(ctx, lineBelowTransactionSQL, c.head).Scan(&below); err != nil {
				t.Fatalf("read the line below the head's transaction: %v", err)
			}
			if below.Int64 != max(c.head-1, 0) || below.Valid != (c.head > 1) {
				t.Fatalf("the line below the transaction ending at %d reads %+v, want %d and NULL for none", c.head, below, c.head-1)
			}

			// Two appends and a bulk run of two, in one transaction that is
			// rolled back: each lands at the seq after the head as the
			// transaction sees it.
			tx, err := conn.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			now := time.Now().UTC()
			var got []int64
			for range 2 {
				var seq int64
				var stored string
				if err := tx.QueryRowContext(ctx, appendChangeSQL,
					now, "writer", "", "", "put", "r", "k", `{}`, sql.NullInt64{}).Scan(&seq, &stored); err != nil {
					t.Fatalf("append: %v", err)
				}
				got = append(got, seq)
			}
			two := []string{"writer", "writer"}
			rows, err := tx.QueryContext(ctx, flushBulkEntriesSQL,
				now, two, []string{"", ""}, []string{"", ""}, []string{"put", "put"}, []string{"a", "b"}, []string{"k", "k"},
				[]string{`{}`, `{}`}, []int64{0, 0})
			if err != nil {
				t.Fatalf("bulk append: %v", err)
			}
			for rows.Next() {
				var seq int64
				var stored string
				if err := rows.Scan(&seq, &stored); err != nil {
					t.Fatal(err)
				}
				got = append(got, seq)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			want := []int64{c.head + 1, c.head + 2, c.head + 3, c.head + 4}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("the appends landed at %v, want %v", got, want)
			}
		})
	}
}
