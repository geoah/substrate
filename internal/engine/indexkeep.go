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
	// indexRetry is the pause before a build that failed is tried again. It
	// doubles up to indexRetryMax: what fails one (a value too long for an
	// index, a full disk) seldom ends by itself, and each try reads the whole
	// table.
	indexRetry    = 5 * time.Minute
	indexRetryMax = 6 * time.Hour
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
// are worth it, and drops the declared ones that are not. An index that cannot
// be built holds up no other and no drop: it is noted, for whoever asks
// (DeclarationProgress), and tried again after a pause of its own.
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
	s.buildIndexes(ctx, listIndexStatements())
	plan, err := s.planIndexes(ctx)
	if err != nil {
		return err
	}
	s.buildIndexes(ctx, plan.build)
	return s.dropIndexes(ctx, plan.drop)
}

// IndexesAsked receives when an apply committed and a pass may have work.
func (s *service) IndexesAsked() <-chan struct{} { return s.indexWork.asked }

// askForIndexes asks for a pass over the indexes, once however often it is
// asked before one begins.
func (s *service) askForIndexes() {
	select {
	case s.indexWork.asked <- struct{}{}:
	default:
	}
}

// buildIndexes builds the indexes the database lacks, one after the other.
func (s *service) buildIndexes(ctx context.Context, stmts []indexStmt) {
	for i, stmt := range stmts {
		if s.indexWork.resting()[stmt.name] {
			continue
		}
		err := s.buildIndex(ctx, stmt, i+1, len(stmts))
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			f := s.indexWork.fail(stmt.name, buildFault(err), s.indexLimits.retry)
			s.log.Error("substrate: an index could not be built; reads that would use it stay slower until it is",
				"kind", logSafeID(stmt.kind), "properties", logSafeID(stmt.properties), "index", stmt.name,
				"error", err, "retryIn", f.pause.String())
		}
	}
}

// buildFault says why a build failed to whoever may read the kind's
// declaration: what Postgres said of the index, and not what the connection
// to it did, which is in the log.
func buildFault(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case !errors.As(err, &pgErr):
		return "the build did not end; the server's log says why"
	case pgErr.Code == sqlstateLimitExceeded:
		return "a record holds a longer value there than an index takes: " + pgErr.Message
	}
	return pgErr.Message
}

// buildIndex builds one index, numbered in the work it is a part of.
func (s *service) buildIndex(ctx context.Context, stmt indexStmt, number, of int) error {
	s.indexBuildStarted()
	defer s.indexBuildEnded()
	var began time.Time
	if err := ensureIndex(ctx, s.admin, stmt, func(conn *sql.Conn) {
		began = time.Now()
		s.log.Info("substrate: building an index behind the listener; reads that would use it are slower until it is done",
			"kind", logSafeID(stmt.kind), "index", stmt.name, "number", number, "of", of)
		s.indexWork.begin(indexStep{index: stmt.name, kind: stmt.kind, number: number, of: of, since: began, pid: sessionPID(conn)})
	}); err != nil {
		return err
	}
	s.indexWork.built(stmt.name)
	if !began.IsZero() {
		s.log.Info("substrate: built an index", "kind", logSafeID(stmt.kind), "index", stmt.name,
			"took", time.Since(began).Round(time.Millisecond))
	}
	return nil
}

// dropIndexes drops the indexes one at a time. A concurrent drop takes no
// lock a read or a write waits for; it waits for them. One that fails holds up
// no other.
func (s *service) dropIndexes(ctx context.Context, drops []standingIndex) error {
	var errs []error
	for i, ix := range drops {
		// An index somebody waits for is not built behind hundreds of drops:
		// the pass ends, and the next one starts at once and builds first.
		if len(s.indexWork.asked) > 0 {
			return errors.Join(errs...)
		}
		err := s.dropIndex(ctx, ix, i+1, len(drops))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == sqlstateLockNotAvailable {
			s.log.Info("substrate: an older transaction still holds the records table; the next pass goes on dropping indexes",
				"dropped", i-len(errs), "left", len(drops)-i+len(errs))
			return errors.Join(errs...)
		}
		if err != nil {
			errs = append(errs, err)
		}
		if ctx.Err() != nil {
			return errors.Join(errs...)
		}
	}
	if dropped := len(drops) - len(errs); dropped > 0 {
		s.log.Info("substrate: dropped the declared indexes no read needs", "indexes", dropped)
	}
	return errors.Join(errs...)
}

const (
	sqlstateLockNotAvailable = "55P03"
	// sqlstateLimitExceeded is what a value too long for an index is refused
	// with.
	sqlstateLimitExceeded = "54000"
)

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
	s.indexWork.begin(indexStep{drop: true, index: ix.name, kind: ix.kind, number: number, of: of, since: time.Now(), pid: sessionPID(conn)})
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
			step := s.indexWork.now()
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

// wantedIndex is a declared index and the repositories that declare it. A
// kind of one name (`~/tasks/task` is every repository's own) may be declared
// differently in each, so whose records count is a matter of the definition.
type wantedIndex struct {
	indexStmt
	by []string
}

// declaredIndexes is every index the repository's declarations ask for, those
// of its parked packages among them, and the entries no index can be built
// for. whole says that this is all of them: a package that does not parse
// declares kinds nobody can name here.
func (ds *dataset) declaredIndexes() (stmts []indexStmt, refused []refusedIndex, whole bool) {
	kinds, whole := ds.registry().Kinds(), true
	if parked := ds.parkedSet(); parked != nil {
		whole = len(parked.unparsed) == 0
		for _, name := range slices.Sorted(maps.Keys(parked.kinds)) {
			kinds = append(kinds, parked.kinds[name])
		}
	}
	stmts, refused = indexStatements(kinds)
	return stmts, refused, whole
}

// wantedIndexes is every index a repository of this server declares, each
// definition once, and the repositories read. whole is false where one does
// not open, or does not say all it declares.
func (s *service) wantedIndexes(ctx context.Context) (wanted []wantedIndex, repositories []string, whole bool, err error) {
	repos, err := s.listRepositories(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	whole = true
	at := map[string]int{}
	for _, repo := range repos {
		repositories = append(repositories, repo.ID)
		ds, err := s.open(ctx, repo)
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, false, ctx.Err()
			}
			s.log.Debug("substrate: the indexes of a repository that does not open are left as they are", "repository", repo.ID, "error", err)
			whole = false
			continue
		}
		stmts, refused, all := ds.declaredIndexes()
		whole = whole && all
		for _, r := range refused {
			s.log.Debug("substrate: a stored declaration asks for an index the server cannot build",
				"repository", repo.ID, "kind", logSafeID(r.kind), "properties", logSafeID(r.properties), "error", r.err)
		}
		for _, stmt := range stmts {
			i, seen := at[stmt.name]
			if !seen {
				i = len(wanted)
				at[stmt.name] = i
				wanted = append(wanted, wantedIndex{indexStmt: stmt})
			}
			wanted[i].by = append(wanted[i].by, repo.ID)
		}
	}
	return wanted, repositories, whole, nil
}

// indexPlan is what brings the declared indexes to what they should be.
type indexPlan struct {
	build []indexStmt
	drop  []standingIndex
}

// planIndexes reads what is declared, what stands and how much each kind
// holds, and decides.
func (s *service) planIndexes(ctx context.Context) (indexPlan, error) {
	wanted, repositories, whole, err := s.wantedIndexes(ctx)
	if err != nil {
		return indexPlan{}, err
	}
	standing, err := standingIndexes(ctx, s.admin)
	if err != nil {
		return indexPlan{}, err
	}
	kinds := map[string]bool{}
	for _, ix := range wanted {
		kinds[ix.kind] = true
	}
	for _, ix := range standing {
		kinds[ix.kind] = true
	}
	held, err := s.countHeld(ctx, repositories, slices.Sorted(maps.Keys(kinds)))
	if err != nil {
		return indexPlan{}, err
	}
	return s.indexLimits.decide(wanted, standing, held, s.indexWork.resting(), whole), nil
}

// indexLimits are the constants above, which a test sets smaller.
type indexLimits struct {
	build, drop     int
	dropWait, retry time.Duration
}

var defaultIndexLimits = indexLimits{build: indexBuildRows, drop: indexDropRows, dropWait: indexDropWait, retry: indexRetry}

// decide says which of the declared indexes to build and which of the
// standing ones to drop, by the most records of its kind one repository that
// declares it holds. An index in resting failed lately and is not built. With
// whole false, declarations are missing from wanted, so an index none of them
// asks for stays while any repository holds enough of its kind.
//
// What stands under the name of an index to build is not dropped: it is
// invalid, a drop that gave up left it, and the build replaces it.
func (l indexLimits) decide(wanted []wantedIndex, standing []standingIndex, held map[holding]int, resting map[string]bool, whole bool) indexPlan {
	declared, anywhere := map[string]int{}, map[string]int{}
	for _, ix := range wanted {
		most := 0
		for _, repository := range ix.by {
			most = max(most, held[holding{repository, ix.kind}])
		}
		declared[ix.on] = most
	}
	for h, n := range held {
		anywhere[h.kind] = max(anywhere[h.kind], n)
	}
	var plan indexPlan
	kept := map[string]bool{}
	for _, ix := range standing {
		most, known := declared[ix.on]
		if !known && !whole && ix.on != "" {
			most, known = anywhere[ix.kind], true
		}
		if known && ix.valid && !kept[ix.on] && most >= l.drop {
			kept[ix.on] = true
			continue
		}
		plan.drop = append(plan.drop, ix)
	}
	for _, ix := range wanted {
		if !kept[ix.on] && !resting[ix.name] && declared[ix.on] >= l.build {
			plan.build = append(plan.build, ix.indexStmt)
		}
	}
	plan.drop = slices.DeleteFunc(plan.drop, func(ix standingIndex) bool {
		return slices.ContainsFunc(plan.build, func(stmt indexStmt) bool { return stmt.name == ix.name })
	})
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

// holding is one repository's records of a kind.
type holding struct{ repository, kind string }

// countHeld is how many records of each kind each repository holds, counted no
// further than the build limit: a walk of that many entries of the primary key
// at most, and no row is read. One that holds none is left out.
func (s *service) countHeld(ctx context.Context, repositories, kinds []string) (map[holding]int, error) {
	rows, err := s.maint.QueryContext(ctx, `
		SELECT r.id, k.kind, held.n
		FROM unnest($1::text[]) AS r(id) CROSS JOIN unnest($2::text[]) AS k(kind)
		CROSS JOIN LATERAL (
		  SELECT count(*) AS n FROM (
		    SELECT 1 FROM records WHERE repository = r.id AND kind = k.kind LIMIT $3
		  ) few
		) held WHERE held.n > 0`, repositories, kinds, s.indexLimits.build)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: count the records of the declared kinds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[holding]int{}
	for rows.Next() {
		var h holding
		var n int
		if err := rows.Scan(&h.repository, &h.kind, &n); err != nil {
			return nil, err
		}
		out[h] = n
	}
	return out, rows.Err()
}

// missingIndexes is the declared indexes of the repository its records are
// worth and the database lacks, read now rather than from what the last pass
// saw: a kind may have grown since, by an import or in the moment before.
func (ds *dataset) missingIndexes(ctx context.Context, declared []indexStmt) ([]indexStmt, error) {
	standing, err := standingIndexes(ctx, ds.svc.admin)
	if err != nil {
		return nil, err
	}
	stands := map[string]bool{}
	for _, ix := range standing {
		stands[ix.on] = stands[ix.on] || ix.valid
	}
	missing := slices.DeleteFunc(slices.Clone(declared), func(stmt indexStmt) bool { return stands[stmt.on] })
	var kinds []string
	for _, stmt := range missing {
		if !slices.Contains(kinds, stmt.kind) {
			kinds = append(kinds, stmt.kind)
		}
	}
	held, err := ds.svc.countHeld(ctx, []string{ds.info.ID}, kinds)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(missing, func(stmt indexStmt) bool {
		return held[holding{ds.info.ID, stmt.kind}] < ds.svc.indexLimits.build
	}), nil
}

// indexWork is what the pass over the indexes is doing, kept in memory for
// whoever asks: there is one writer of a database, so this process does all
// of it.
type indexWork struct {
	asked chan struct{}

	mu   sync.Mutex
	step *indexStep
	// failed is the builds that failed last time, by the index's name.
	failed map[string]failedBuild
}

// indexStep is one build or drop. pid is its session's, which says whom it
// waits for.
type indexStep struct {
	drop        bool
	index, kind string
	number, of  int
	since       time.Time
	pid         uint32
}

// failedBuild is why a build failed, and when the next try is.
type failedBuild struct {
	reason string
	pause  time.Duration
	until  time.Time
}

func newIndexWork() *indexWork {
	return &indexWork{asked: make(chan struct{}, 1), failed: map[string]failedBuild{}}
}

func (w *indexWork) begin(step indexStep) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = &step
}

func (w *indexWork) built(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = nil
	delete(w.failed, name)
}

// fail notes a build that failed. The pause before the next try is first at
// the first failure, and twice the last one after another.
func (w *indexWork) fail(name, reason string, first time.Duration) failedBuild {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = nil
	pause := first
	if last, again := w.failed[name]; again {
		pause = min(2*last.pause, indexRetryMax)
	}
	f := failedBuild{reason: reason, pause: pause, until: time.Now().Add(pause)}
	w.failed[name] = f
	return f
}

// resting is the names of the indexes whose next try is not due.
func (w *indexWork) resting() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]bool{}
	for name, f := range w.failed {
		if time.Now().Before(f.until) {
			out[name] = true
		}
	}
	return out
}

func (w *indexWork) failure(name string) (failedBuild, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, ok := w.failed[name]
	return f, ok
}

func (w *indexWork) done() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = nil
}

func (w *indexWork) now() *indexStep {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.step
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
