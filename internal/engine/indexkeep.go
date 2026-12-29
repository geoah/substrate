package engine

// WHICH OF THE DECLARED INDEXES EXIST (decision 0930). A declared index, or
// the one of a scalar reference, is on records, the table every record of
// every repository is in, so it has a price whoever uses it: its build reads
// the whole table twice, and every write of any kind opens it, locks it and
// asks its predicate whether the row is its own. A read of a kind with a few
// hundred records gains nothing for that: it finds the kind's rows through
// the indexes that lead with the kind (records_pkey, listindexes.go) and
// reads them all in about a millisecond.
//
// So an index exists while some repository holds enough records of its kind
// (indexBuildRows), and a declaration never builds one. A pass behind the
// listener does (KeepIndexes): it runs once the server is up, every few
// minutes, and as soon as an apply committed. It keeps no list of what it
// still has to do: what is missing or in excess is read from the catalog, the
// declarations and the records each time, so a pass a restart ended goes on
// at the next one. Until an index is there, and after it is gone, every read
// answers the same, through the kind's own rows.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	// indexBuildRows is how many records of a kind one repository holds
	// before the kind's declared indexes are built. One repository and not
	// the table: a read is held to its own, so a thousand repositories of
	// three records each have no read an index would shorten.
	indexBuildRows = 2000
	// indexDropRows is how few no repository may hold more than for the
	// indexes to go again. Far enough below, so that a kind around one limit
	// has nothing built and dropped in turn.
	indexDropRows = 1000
	// indexDropWait is how long a drop waits for the transactions that may
	// still use the index. A pass that meets a longer one leaves the drops to
	// the next: they gain speed alone, and waiting holds a lock that keeps
	// autovacuum off the table.
	indexDropWait = 30 * time.Second
	// indexWaitLogEvery is how often index work that has not ended says in
	// the log where it is and whom it waits for.
	indexWaitLogEvery = time.Minute
)

// declaredIndexPattern matches the names of the declared indexes, and those a
// build of one uses beside them (indexStmt.buildName, staleName).
const declaredIndexPattern = `^idx_[a-z2-7]{12}(_new|_old)?$`

// KeepIndexes is one pass over the indexes on records: it builds the list
// indexes the database lacks (listindexes.go) and the declared indexes that
// are worth it, and drops the declared ones that are not.
func (s *service) KeepIndexes(ctx context.Context) error {
	if s.readOnly {
		return ErrDirectoryReadOnly
	}
	// What was asked before now is answered by what is read from here on.
	select {
	case <-s.indexWork.asked:
	default:
	}
	defer s.indexWork.done()
	defer s.sayIndexWaits(ctx)()
	if err := s.buildListIndexes(ctx); err != nil {
		return err
	}
	kinds, whole, err := s.everyDeclaredKind(ctx)
	if err != nil {
		return err
	}
	plan, err := s.planIndexes(ctx, kinds, whole)
	if err != nil {
		return err
	}
	s.indexWork.owe(plan.build, true)
	for i, stmt := range plan.build {
		if err := s.buildIndex(ctx, stmt, i+1, len(plan.build)); err != nil {
			return err
		}
	}
	return s.dropIndexes(ctx, plan.drop)
}

// IndexesAsked receives when an apply committed and a pass may have work.
func (s *service) IndexesAsked() <-chan struct{} { return s.indexWork.asked }

// buildIndex builds one index, numbered in the work it is a part of.
func (s *service) buildIndex(ctx context.Context, stmt indexStmt, number, of int) error {
	s.indexBuildStarted()
	defer s.indexBuildEnded()
	var began time.Time
	if err := ensureIndex(ctx, s.admin, stmt, func(conn *sql.Conn) {
		began = time.Now()
		s.log.Info("substrate: building an index behind the listener; reads that would use it are slower until it is done",
			"kind", logSafeID(stmt.kind), "index", stmt.name, "number", number, "of", of)
		s.indexWork.begin(indexStep{kind: stmt.kind, number: number, of: of, since: began, pid: sessionPID(conn)})
	}); err != nil {
		return err
	}
	s.indexWork.built(stmt)
	if !began.IsZero() {
		s.log.Info("substrate: built an index", "kind", logSafeID(stmt.kind), "index", stmt.name,
			"took", time.Since(began).Round(time.Millisecond))
	}
	return nil
}

// dropIndexes drops the indexes one at a time. A concurrent drop takes no
// lock a read or a write waits for; it waits for them.
func (s *service) dropIndexes(ctx context.Context, drops []standingIndex) error {
	for i, ix := range drops {
		// An index somebody waits for is not built behind hundreds of drops:
		// the pass ends, and the next one starts at once and builds first.
		if len(s.indexWork.asked) > 0 {
			return nil
		}
		err := s.dropIndex(ctx, ix, i+1, len(drops))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == sqlstateLockNotAvailable {
			s.log.Info("substrate: an older transaction still holds the records table; the next pass goes on dropping indexes",
				"dropped", i, "left", len(drops)-i)
			return nil
		}
		if err != nil {
			return err
		}
	}
	if len(drops) > 0 {
		s.log.Info("substrate: dropped the declared indexes no read needs", "indexes", len(drops))
	}
	return nil
}

const sqlstateLockNotAvailable = "55P03"

// dropIndex drops one index under the build lock. A drop that gave up leaves
// it INVALID: no read uses it, writes still keep it up, and the next pass
// drops it.
func (s *service) dropIndex(ctx context.Context, ix standingIndex, number, of int) error {
	conn, err := lockIndexBuilds(ctx, s.admin)
	if err != nil {
		return err
	}
	defer unlockIndexBuilds(ctx, conn)
	s.indexBuildStarted()
	defer s.indexBuildEnded()
	s.indexWork.begin(indexStep{drop: true, kind: ix.kind, number: number, of: of, since: time.Now(), pid: sessionPID(conn)})
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`SET lock_timeout = %d`, s.indexLimits.dropWait.Milliseconds())); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `DROP INDEX CONCURRENTLY IF EXISTS `+ix.name)
	if _, reset := conn.ExecContext(context.WithoutCancel(ctx), `RESET lock_timeout`); reset != nil {
		err = errors.Join(err, reset)
	}
	if err != nil {
		return fmt.Errorf("substrate/engine: drop the index %s: %w", ix.name, err)
	}
	return nil
}

// sayIndexWaits logs, for as long as a pass runs, the build or drop that has
// not ended and whom it waits for. It returns what ends it.
func (s *service) sayIndexWaits(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	tick := time.NewTicker(indexWaitLogEvery)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			step, _ := s.indexWork.now()
			if step == nil {
				continue
			}
			attrs := []any{
				"kind", logSafeID(step.kind), "dropping", step.drop,
				"number", step.number, "of", step.of, "elapsed", time.Since(step.since).Round(time.Second),
			}
			if wait, err := s.sessionWait(ctx, step.pid); err == nil && wait != nil {
				attrs = append(attrs, "waitsFor", wait.Application, "writes", wait.Writes)
				if wait.Since != nil {
					attrs = append(attrs, "since", wait.Since.Format(time.RFC3339))
				}
			}
			s.log.Info("substrate: still at an index", attrs...)
		}
	}()
	return func() {
		cancel()
		<-ended
	}
}

// everyDeclaredKind is every kind a repository of this server declares, the
// kinds of its parked packages among them, one entry per repository and kind.
// whole says that this is all of them: a repository that does not open, or a
// package that does not parse, declares kinds nobody can name here.
func (s *service) everyDeclaredKind(ctx context.Context) (kinds []*vocabulary.Kind, whole bool, err error) {
	repos, err := s.listRepositories(ctx)
	if err != nil {
		return nil, false, err
	}
	whole = true
	for _, repo := range repos {
		ds, err := s.open(ctx, repo)
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			s.log.Debug("substrate: the indexes of a repository that does not open are left as they are", "repository", repo.ID, "error", err)
			whole = false
			continue
		}
		kinds = append(kinds, ds.registry().Kinds()...)
		if parked := ds.parkedSet(); parked != nil {
			whole = whole && len(parked.unparsed) == 0
			for _, name := range slices.Sorted(maps.Keys(parked.kinds)) {
				kinds = append(kinds, parked.kinds[name])
			}
		}
	}
	return kinds, whole, nil
}

// indexPlan is what brings the declared indexes to what they should be.
type indexPlan struct {
	build []indexStmt
	drop  []standingIndex
}

// planIndexes reads what stands and how much each kind holds, and decides.
func (s *service) planIndexes(ctx context.Context, kinds []*vocabulary.Kind, whole bool) (indexPlan, error) {
	stmts, err := indexStatements(kinds)
	if err != nil {
		return indexPlan{}, err
	}
	standing, err := standingIndexes(ctx, s.admin)
	if err != nil {
		return indexPlan{}, err
	}
	names := map[string]bool{}
	for _, stmt := range stmts {
		names[stmt.kind] = true
	}
	for _, ix := range standing {
		if ix.kind != "" {
			names[ix.kind] = true
		}
	}
	rows, err := s.largestHolding(ctx, slices.Sorted(maps.Keys(names)))
	if err != nil {
		return indexPlan{}, err
	}
	shipped := map[string]bool{}
	for kind := range names {
		_, shipped[kind] = s.base.ByIdentity(kind)
	}
	return s.indexLimits.decide(stmts, standing, rows, shipped, whole), nil
}

// indexLimits are the constants above, which a test sets smaller.
type indexLimits struct {
	build, drop int
	dropWait    time.Duration
}

var defaultIndexLimits = indexLimits{build: indexBuildRows, drop: indexDropRows, dropWait: indexDropWait}

// decide says which of the declared indexes to build and which of the
// standing ones to drop, where rows is the most records of a kind that one
// repository holds. With whole false, declarations are missing from stmts, so
// an index none of them asks for stays for as long as its kind is large.
//
// An index of a shipped kind stands however few records there are: a release
// before decision 0930 builds each one it misses at its start, before it
// answers anything, so a rollback to it would wait for a hundred builds. None
// is built for the sake of that.
func (l indexLimits) decide(stmts []indexStmt, standing []standingIndex, rows map[string]int, shipped map[string]bool, whole bool) indexPlan {
	declared := map[string]bool{}
	for _, stmt := range stmts {
		declared[stmt.on] = true
	}
	var plan indexPlan
	kept := map[string]bool{}
	for _, ix := range standing {
		switch {
		case ix.on == "" || !ix.valid || kept[ix.on],
			rows[ix.kind] < l.drop && !shipped[ix.kind],
			whole && !declared[ix.on]:
			plan.drop = append(plan.drop, ix)
		default:
			kept[ix.on] = true
		}
	}
	for _, stmt := range stmts {
		if !kept[stmt.on] && rows[stmt.kind] >= l.build {
			plan.build = append(plan.build, stmt)
		}
	}
	return plan
}

// standingIndex is a declared index the catalog holds, whichever release
// built it. on is its definition as indexStmt.on spells it, read from the
// statement kept as its comment, and kind is the kind it is on; both are
// empty for one that names neither, which a build left behind.
type standingIndex struct {
	name, on, kind string
	valid          bool
}

func standingIndexes(ctx context.Context, admin *sql.DB) ([]standingIndex, error) {
	rows, err := admin.QueryContext(ctx, `
		SELECT c.relname, i.indisvalid, coalesce(obj_description(c.oid, 'pg_class'), '')
		FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE i.indrelid = to_regclass('records') AND c.relname ~ $1
		ORDER BY 1`, declaredIndexPattern)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: list the declared indexes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []standingIndex
	for rows.Next() {
		var ix standingIndex
		var comment string
		if err := rows.Scan(&ix.name, &ix.valid, &comment); err != nil {
			return nil, err
		}
		if at := strings.Index(comment, " ON records "); at >= 0 && !strings.Contains(ix.name[len("idx_"):], "_") {
			ix.on = comment[at:]
			if _, literal, ok := strings.Cut(ix.on, ") WHERE kind = '"); ok {
				ix.kind = strings.ReplaceAll(strings.TrimSuffix(literal, "'"), "''", "'")
			}
		}
		out = append(out, ix)
	}
	return out, rows.Err()
}

// largestHolding is, for each kind, how many records of it the repository
// holding the most of them has, counted no further than the build limit: a
// walk of that many entries of the primary key at most, per kind and
// repository, and no row is read.
func (s *service) largestHolding(ctx context.Context, kinds []string) (map[string]int, error) {
	rows, err := s.maint.QueryContext(ctx, `
		SELECT k.kind, coalesce(max(held.n), 0)
		FROM unnest($1::text[]) AS k(kind)
		LEFT JOIN repositories r ON true
		LEFT JOIN LATERAL (
		  SELECT count(*) AS n FROM (
		    SELECT 1 FROM records WHERE repository = r.id AND kind = k.kind LIMIT $2
		  ) few
		) held ON true
		GROUP BY k.kind`, kinds, s.indexLimits.build)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: count the records of the declared kinds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, err
		}
		out[kind] = n
	}
	return out, rows.Err()
}

// oweIndexes notes which indexes the kinds an apply committed lack, so that
// whoever asks right after the apply is told of them (DeclarationProgress),
// and asks for a pass. It fails nothing: the pass looks for itself.
func (s *service) oweIndexes(ctx context.Context, kinds []*vocabulary.Kind) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	plan, err := s.planIndexes(ctx, kinds, false)
	if err != nil {
		s.log.Warn("substrate: which indexes an apply left to build was not read; the next pass over the indexes looks", "error", err)
	}
	s.indexWork.owe(plan.build, false)
	select {
	case s.indexWork.asked <- struct{}{}:
	default:
	}
}

// indexWork is what the pass over the indexes is doing, kept in memory for
// whoever asks: there is one writer of a database, so this process does all
// of it.
type indexWork struct {
	asked chan struct{}

	mu   sync.Mutex
	owed []indexStmt
	step *indexStep
}

// indexStep is one build or drop. pid is its session's, which says whom it
// waits for.
type indexStep struct {
	drop       bool
	kind       string
	number, of int
	since      time.Time
	pid        uint32
}

func newIndexWork() *indexWork { return &indexWork{asked: make(chan struct{}, 1)} }

// owe adds stmts to what is left to build, or puts them in its place.
func (w *indexWork) owe(stmts []indexStmt, instead bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if instead {
		w.owed = slices.Clone(stmts)
		return
	}
	for _, stmt := range stmts {
		if !slices.Contains(w.owed, stmt) {
			w.owed = append(w.owed, stmt)
		}
	}
}

func (w *indexWork) begin(step indexStep) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = &step
}

func (w *indexWork) built(stmt indexStmt) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = nil
	w.owed = slices.DeleteFunc(w.owed, func(s indexStmt) bool { return s == stmt })
}

func (w *indexWork) done() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = nil
}

func (w *indexWork) now() (step *indexStep, owed []indexStmt) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.step, slices.Clone(w.owed)
}

// sessionWait is the oldest transaction the session pid waits for, nil where
// it waits for none. The DSN's own user may not see when another user's
// transaction began; its application's name it does.
func (s *service) sessionWait(ctx context.Context, pid uint32) (*substrate.SessionWait, error) {
	if pid == 0 {
		return nil, nil
	}
	w := substrate.SessionWait{}
	var since sql.NullTime
	err := s.admin.QueryRowContext(ctx, `
		SELECT coalesce(nullif(a.application_name, ''), a.backend_type, ''), a.xact_start, a.backend_xid IS NOT NULL
		FROM unnest(pg_blocking_pids($1)) AS b(pid) JOIN pg_stat_activity a ON a.pid = b.pid
		ORDER BY a.xact_start NULLS LAST LIMIT 1`, int64(pid)).Scan(&w.Application, &since, &w.Writes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: whom a session waits for: %w", err)
	}
	if since.Valid {
		at := since.Time.UTC()
		w.Since = &at
	}
	return &w, nil
}
