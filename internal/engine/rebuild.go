package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// `repository rebuild`: clear the fold and replay the changelog
// through the SAME fold the live write path uses (fold.go). It is the
// containment test made runnable — a repository is what this plus its side
// stores reproduces — and it is a required, tested path rather than a
// diagnostic, because a fold nobody can rebuild is a fold nobody can trust.
//
// WHAT IS CLEARED AND WHY. The fold tables are the ones the changelog's entries
// write and therefore the ones the changelog can say again:
//
//	records            the fold itself, and with it `fts`, the search index
//	                   the fold derives over each row from the kind's
//	                   declaration (fold.go foldFTS, reprojectFTS)
//	refs               the reverse projection of the records' reference values,
//	                   re-derived by the same record effect that produces them
//	annotations        written by the same entries
//	property_marks     ditto — each property's mark (decision 0284)
//	former_ids         ditto — merge's trail
//	trigger_cursors, trigger_schedule, trigger_failures, paged_cursors
//	                   the delivery ledger (delivery.go): every motion is an
//	                   effect on a `delivery` entry, so a trigger comes back at
//	                   the position it last acknowledged, with its parked
//	                   failures and its drain's resume row. The one motion
//	                   outside the ledger is the scan position past rows that
//	                   matched nothing (functions.go advanceCursor): a replay
//	                   leaves the cursor at the last acknowledged delivery and
//	                   the next pass re-reads rows that deliver nothing. A
//	                   middle page names its resume cursor by hash (decision
//	                   0141): a parked drain's cursor comes back from the
//	                   park's entry, and a drain that stopped between pages
//	                   gets back the cursor this table held if its digest
//	                   matches (keepPagedCursors), else a null one, and starts
//	                   over.
//	observed_streams, observed_segments, observed_rollups, observed_latest
//	                   the observed index (observedindex.go): cleared, and
//	                   left to the background re-derivation of every row of
//	                   every observed kind (queueObservedRederivation), so a
//	                   replay of years of readings holds the changelog lock
//	                   for the records alone
//	unit_graph, unit_uses
//	                   the unit graph's revision and what each row's values
//	                   name (unitgraph.go): each fold of a unit or conversion
//	                   row moves the revision by one, so the replay comes back
//	                   at the revision it left, and the process's cached
//	                   graphs of the repository are dropped all the same
//
// property_offers is neither replayed nor kept: it is recompute's projection
// of what each live source offers each target (mapping.go syncOffers), the
// changelog never carried it, and a table left standing would hold whatever
// the last live recompute left, or nothing after an import into an empty
// database. The rebuild clears it and derives it again from the fold it just
// replayed (rederiveOffers); a row's updated_at is its source record's, so the
// derived table is the live one exactly.
//
// index_reprojections is cleared too (reprojection.go): it is the work a
// declaration change left for the pass behind the open, the re-derivation of
// some kinds' refs rows and `fts` under the published declarations, and the
// replay has just derived every row under them.
//
// Everything else survives the rebuild, and each for a stated reason:
//
//   - sealed, A SIDE STORE: its payloads were never in the changelog and
//     cannot be regenerated from it; the changelog only re-links the references.
//     This is why the archive holds them beside the pieces (archive.go), as it
//     holds the blob bytes.
//   - embeddings, embed_queue — DERIVED FROM THE RECORDS, not from the changelog,
//     and expensive: the vectors of a reproduced row are still that row's, so
//     they are kept rather than re-bought from the provider. Those of a
//     record the replay left no row of go (dropOrphanVectors).
//   - oauth_flows, RUNTIME STATE: pending pairings, PKCE verifiers and
//     unconfirmed grants expire outside the changelog. Restart an interrupted
//     connection.
//   - vocabulary_dialect, the STORE SHAPE's stamp, about the tables rather
//     than about their contents.
//   - search_index, which rule set indexed the rows (searchindex.go). It is
//     not cleared but rewritten: the replay indexes every row under this
//     binary's rules, so the rebuild records this binary's version, whatever
//     the open's reindex had reached.
//   - unit_uses_index, which rule derived the unit uses (unitgraph.go): the
//     replay derives every row's under this binary's rule and records it.
//   - repository_migrations, the ledger of the code migrations this
//     repository has run (repomigrate.go). What a migration wrote is in the
//     changelog and replays; the ledger says it need not run again.
//   - changelog_dialect — what dialect the entries being replayed are written
//     in (changelogdialect.go). A replay does not rewrite an entry, so it
//     cannot change the answer.
//   - import_progress: the boot import's own marker (repodir.go). A rebuild
//     never runs while it is set, because no dataset opens over an
//     incomplete import.
//   - idempotency_keys: the `Idempotency-Key` store (idempotency.go), request
//     bookkeeping the changelog never carried. A rebuild replays the effects
//     the keys answer for, so the keys stay valid; only a fresh database
//     forgets them, which docs/api.md states.
//   - operator_spend_reservations: the operator's ledger of what it paid for
//     on this repository's behalf (operatorspend.go, decision 0235). It is
//     the operator's data, never the repository's, so a rebuild or a restore
//     leaves the day's allowance where it was.
//   - token_uses: when each token was last used (tokenuse.go), which no
//     changelog entry says. The tokens the replay reproduces keep theirs.
//   - repositories — the control plane, one row per repository.

// RebuildReport is what one rebuild did.
type RebuildReport struct {
	Repository string        `json:"repository"`
	Entries    int64         `json:"entries"`
	Head       int64         `json:"head"`
	Records    int64         `json:"records"`
	Took       time.Duration `json:"took"`
}

// foldTables are cleared and replayed, in this order: the record fold, then
// the delivery ledger's four (delivery.go). Nothing here is referenced by
// anything else.
var foldTables = append([]string{
	"refs", "former_ids", "annotations", "property_marks", "records",
	"observed_streams", "observed_segments", "observed_rollups", "observed_latest",
	"unit_graph", "unit_uses", "compaction_erasures",
}, deliveryTables...)

// planEveryStatement has the transaction plan each statement against the
// tables as they stand when it runs (plan_cache_mode = force_custom_plan, for
// this transaction only). A transaction that replays a history, or fills fold
// tables wholesale, runs the same few prepared statements once a line, and
// Postgres keeps a generic plan after a statement's fifth execution. One made
// while a table was still empty, as every fold table is at the start of an
// import, is a scan of the whole table, and nothing the transaction does
// invalidates it: its own rows are invisible to autovacuum. Held to such a
// plan, each line read every row the replay had written, and the replay was
// quadratic in the history. Planned each time, a statement costs the same at
// line N as at line 1, up to the depth of an index; the planning costs a
// fraction of a millisecond.
func (t *txn) planEveryStatement() error {
	_, err := t.exec(`SET LOCAL plan_cache_mode = force_custom_plan`)
	return err
}

// emptyStatisticsPages is the fewest pages a fold table or one of its
// indexes holds before statistics that call it empty are reset before a
// replay (resetEmptyStatistics).
const emptyStatisticsPages = 8

// statisticsLockTimeout bounds how long the reset before a replay and the
// ANALYZE after it wait for a table's lock: an autovacuum gives way within
// seconds, and a holder that does not is not the start's to wait for.
const statisticsLockTimeout = 10 * time.Minute

// resetEmptyStatistics vacuums and analyzes, before a replay's transaction
// begins, every fold table that holds pages while its statistics, or one of
// its indexes', say it holds no rows (reltuples <= 0: analyzed while empty,
// or never analyzed). The planner believes such a relation empty: every index
// narrowed by `repository` alone then prices as a one-row probe, and a key
// lookup may take one that walks every entry it holds, dead ones included
// (issue 1393). The engine leaves two such states behind itself: a build
// from before one-transaction refolds that committed the first of its two
// replays (a fold table emptied over the pages its old rows still fill), and
// a kind's own index, built empty when the kind was declared and filled since
// without an ANALYZE.
//
// Speed is what it protects, not the fold, so nothing it meets stops a
// replay: it says what it is about to do before it waits, its wait for a
// table's lock is bounded (statisticsStatement), and a reset that could not
// run is a warning naming the table and the command to run by hand, after
// which the replay goes ahead. A table this process has reset is not reset
// again by it; one that still reads as empty after its reset is empty, and
// is said so once.
func (s *service) resetEmptyStatistics(ctx context.Context, repository string) {
	rows, err := s.admin.QueryContext(ctx, `
		SELECT DISTINCT t.relname, r.relname, r.reltuples, pg_relation_size(r.oid) / current_setting('block_size')::int
		FROM pg_class t
		LEFT JOIN pg_index i ON i.indrelid = t.oid
		JOIN pg_class r ON r.oid = t.oid OR r.oid = i.indexrelid
		WHERE t.relnamespace = current_schema()::regnamespace AND t.relkind = 'r'
			AND t.relname = ANY (string_to_array($1, ','))
			AND pg_relation_size(r.oid) / current_setting('block_size')::int >= $2
			AND r.reltuples <= 0`,
		strings.Join(foldTables, ","), emptyStatisticsPages)
	if err != nil {
		s.log.Warn("substrate: could not read the fold tables' statistics before a replay; the replay goes ahead and may be slow",
			"repository", repository, "err", err)
		return
	}
	type relation struct {
		table, name string
		tuples      float64
		pages       int64
	}
	var empty []relation
	for rows.Next() {
		var r relation
		if err := rows.Scan(&r.table, &r.name, &r.tuples, &r.pages); err != nil {
			_ = rows.Close()
			s.log.Warn("substrate: could not read the fold tables' statistics before a replay; the replay goes ahead and may be slow",
				"repository", repository, "err", err)
			return
		}
		empty = append(empty, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		s.log.Warn("substrate: could not read the fold tables' statistics before a replay; the replay goes ahead and may be slow",
			"repository", repository, "err", err)
		return
	}
	for _, r := range empty {
		s.statsMu.Lock()
		done := s.statsReset[r.table]
		s.statsReset[r.table] = true
		s.statsMu.Unlock()
		if done {
			continue
		}
		s.log.Info("substrate: vacuuming a fold table whose statistics say it is empty before a replay; the replay waits for it",
			"repository", repository, "table", r.table, "relation", r.name, "rows", r.tuples, "pages", r.pages)
		began := time.Now()
		if err := s.statisticsStatement(ctx, `VACUUM (ANALYZE) `+r.table); err != nil {
			s.log.Warn("substrate: could not vacuum a fold table whose statistics say it is empty; the replay goes ahead and may be slow, "+
				"so run the command once the table is free and the next replay is not",
				"repository", repository, "table", r.table, "command", "VACUUM (ANALYZE) "+r.table, "err", err)
			continue
		}
		s.log.Info("substrate: vacuumed a fold table whose statistics said it was empty before a replay",
			"repository", repository, "table", r.table, "took", time.Since(began).Round(time.Millisecond))
		var tuples float64
		if err := s.admin.QueryRowContext(ctx, `SELECT reltuples FROM pg_class WHERE oid = $1::regclass`, r.name).Scan(&tuples); err == nil && tuples <= 0 {
			s.log.Info("substrate: a fold table's statistics still say it is empty after its vacuum: it is",
				"repository", repository, "table", r.table, "relation", r.name)
		}
	}
}

// statisticsStatement runs one VACUUM or ANALYZE as the engine's own user,
// which owns the tables, on a connection of its own, its wait for a table's
// lock bounded by the service's statisticsLockTimeout.
func (s *service) statisticsStatement(ctx context.Context, stmt string) error {
	conn, err := s.admin.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`SET lock_timeout = %d`, s.statisticsLockTimeout.Milliseconds())); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `RESET lock_timeout`) }()
	_, err = conn.ExecContext(ctx, stmt)
	return err
}

// analyzeFold brings the fold tables' statistics to what a replay just
// committed, so a plan the next statement on them caches (the live requests
// once the server listens, the second replay of an import) is made against
// the tables as they are, not as they were before it: empty, for an import.
// It runs as the engine's own user, which owns the tables: a repository's
// role may not ANALYZE, and its transaction cannot change to the owner's
// without its writes after it running as the owner. Statistics are no part
// of the fold, so a failure, a lock it waited for past its bound included,
// is logged and autovacuum brings them up later.
func (s *service) analyzeFold(ctx context.Context, repository string) {
	began := time.Now()
	if err := s.statisticsStatement(ctx, `ANALYZE `+strings.Join(foldTables, ", ")); err != nil {
		s.log.Warn("substrate: could not analyze the fold tables after a replay; autovacuum brings their statistics up later",
			"repository", repository, "err", err)
		return
	}
	s.log.Info("substrate: analyzed the fold tables after a replay",
		"repository", repository, "took", time.Since(began).Round(time.Millisecond))
}

// rebuildBatch bounds one page of the replay: a transaction cannot iterate a
// cursor while it writes, so the changelog is read a page at a time by seq.
const rebuildBatch = 500

// RebuildRepository clears one repository's fold and replays its whole
// changelog table into it, so the history alone is proven to reproduce the
// fold. The repository's own advisory lock is held for the duration, so no
// write can interleave, and the whole rebuild is ONE transaction: a rebuild
// either replaces the fold or leaves it exactly as it was.
func (s *service) RebuildRepository(ctx context.Context, repository string) (RebuildReport, error) {
	started := time.Now()
	if s.readOnly {
		return RebuildReport{}, ErrDirectoryReadOnly
	}
	repo, err := s.repositoryByKey(ctx, repository)
	if err != nil {
		return RebuildReport{}, err
	}
	ds, err := s.open(ctx, repo)
	if err != nil {
		return RebuildReport{}, err
	}
	s.resetEmptyStatistics(ctx, ds.scope.Repository)
	report := RebuildReport{Repository: repo.ID}
	// The replay re-derives every row's `fts` itself, so the open's reindex
	// stops first: its pages would skip every row the replay's delete holds and
	// then wait on each one alone. A rebuild that fails leaves the version
	// where it was and starts the reindex again, after the rollback below has
	// released the rows.
	ds.stopSearchReindex(false)
	// The background reprojection (reprojection.go) stops for the same
	// reason: the replay derives every row's refs rows and `fts` itself.
	ds.stopIndexReprojection(false)
	rebuilt := false
	defer func() {
		if !rebuilt {
			ds.startSearchReindex()
			ds.startIndexReprojection()
		}
	}()
	// Not inTx: a rebuild is not a write with an actor and must append no
	// entry of its own. It replays what is already there.
	tx, err := ds.db.BeginTx(ctx, nil)
	if err != nil {
		return report, err
	}
	defer func() { _ = tx.Rollback() }()
	t := &txn{
		ctx: ctx, ds: ds, tx: tx, actor: substrate.ActorSystem,
		now: nowUTC(), internal: true,
	}
	if err := t.rebuild(&report); err != nil {
		return report, err
	}
	if err := dropOrphanVectors(ctx, t.tx); err != nil {
		return report, err
	}
	// Every row was just folded under this binary's rules (fold.go foldFTS).
	if err := t.markSearchIndexed(); err != nil {
		return report, err
	}
	// And under the published declarations, so no kind owes a re-derivation
	// but the observed index, which the replay left to the background pass.
	if _, err := t.exec(`DELETE FROM index_reprojections`); err != nil {
		return report, err
	}
	owed, err := t.queueObservedRederivation()
	if err != nil {
		return report, err
	}
	// No token-cache fence (tokencache.go): a rebuild runs in the operator's
	// process, which opens the engine as the repository's only writer with
	// the server stopped and serves nothing from its cache. The repository's
	// entries go after all, so the claim costs nothing if it is ever wrong.
	if err := tx.Commit(); err != nil {
		return report, err
	}
	s.tokens.forget(repo.ID)
	s.analyzeFold(ctx, ds.scope.Repository)
	rebuilt = true
	if owed > 0 {
		ds.kickIndexReprojection()
	}
	// The replay brought the person actors back from the history, and the
	// index follows them before anything else is admitted (people.go).
	if err := s.derivePeople(ctx, repo.ID); err != nil {
		return report, err
	}
	report.Took = time.Since(started)
	return report, nil
}

// rebuild clears the fold tables and replays every entry of the changelog
// table through the fold, in seq order and in pages, inside the
// transaction that clears them.
func (t *txn) rebuild(report *RebuildReport) error {
	// The write path's own serialization: holding the changelog lock for the whole
	// rebuild means no writer can append while the fold is missing.
	if err := t.lockKey(changelogLockKey); err != nil {
		return err
	}
	// Under that lock, the changelog dialect is read AGAIN rather than trusted
	// from the open (changelogdialect.go): a replay is exactly the operation
	// that must not run on a stale claim, and it refuses here, before the fold
	// tables are cleared.
	if err := t.refuseNewerChangelogDialect(); err != nil {
		return err
	}
	if err := t.planEveryStatement(); err != nil {
		return err
	}
	// A pass of the declarations alone folds no page entry, so it leaves
	// paged_cursors as it found them: they are the only copy of the
	// cursors, which the full pass after it keeps.
	if !t.declarationsOnly {
		if err := t.keepPagedCursors(); err != nil {
			return err
		}
	}
	defer func() { t.keptCursors = false }()
	for _, table := range foldTables {
		if t.declarationsOnly && table == "paged_cursors" {
			continue
		}
		if _, err := t.exec(`DELETE FROM ` + table); err != nil {
			return fmt.Errorf("substrate/engine: rebuild: clear %s: %w", table, err)
		}
	}
	// The replay derives no observed segment, rollup or latest row: the
	// caller queues every observed kind for the background re-derivation
	// (queueObservedRederivation).
	t.observed = &observedTouch{all: true}
	t.replaying = true
	defer func() { t.replaying = false }()
	t.heldLedger = newHeldLedgerRows()
	defer func() { t.heldLedger = nil }()
	// A replay may bring a revision back holding other records than the
	// graph this process cached under it (an import into a database that
	// held another history), so the cache forgets the repository.
	t.ds.svc.unitGraphs.forget(t.ds.scope.Repository)
	defer t.ds.svc.unitGraphs.forget(t.ds.scope.Repository)
	head, err := tableChangelogHead(t.ctx, t.tx)
	if err != nil {
		return err
	}
	var cur historyCursor = &tableCursor{ctx: t.ctx, q: t.tx}
	walk := "replaying the changelog into the fold"
	if t.declarationsOnly {
		cur = &declarationCursor{ctx: t.ctx, q: t.tx}
		walk = "replaying the declarations into the fold"
	}
	prog := t.ds.svc.progress(walk, "repository", t.ds.scope.Repository, "head", head)
	for {
		entries, err := cur.Next(rebuildBatch)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrChangelogDiverged, err)
		}
		if len(entries) == 0 {
			break
		}
		for _, e := range entries {
			ch, err := changeOfEntry(e)
			if err != nil {
				return err
			}
			if foldRefuses(ch) {
				return fmt.Errorf("substrate/engine: rebuild refuses seq %d: %s cannot be replayed yet — the fold would not be the changelog's",
					ch.Seq, ch.Op)
			}
			if err := t.foldEntry(ch); err != nil {
				return err
			}
			report.Entries++
			report.Head = ch.Seq
		}
		prog.tick(changelogfile.Position{Seq: report.Head})
		if f := t.ds.svc.testReplayPage; f != nil {
			f(report.Head, t.tx)
		}
	}
	if err := t.writeHeldLedger(); err != nil {
		return err
	}
	if err := t.dropKeptCursors(); err != nil {
		return err
	}
	// The replay derived every row's unit uses under this binary's rule.
	if err := t.markUnitUsesDerived(); err != nil {
		return err
	}
	t.observed = nil
	if err := t.rederiveOffers(); err != nil {
		return err
	}
	if err := t.row(`SELECT count(*) FROM records`).Scan(&report.Records); err != nil {
		return err
	}
	if f := t.ds.svc.testReplayEnd; f != nil {
		f(t.tx)
	}
	return nil
}

// keepPagedCursors copies every resume cursor paged_cursors holds into a
// table of this transaction's own, with the digest a page entry names it by,
// before the replay clears paged_cursors. A page entry names its cursor by
// hash alone (decision 0141), so these rows are the only copy; the replay
// folds a chain's row back with the kept cursor whose digest its entry names
// (delivery.go upsertPage), and a rebuild over the same database keeps a
// drain that stopped between pages at its page. The copy stays in Postgres,
// however many parked drains hold a cursor, and goes with the transaction.
func (t *txn) keepPagedCursors() error {
	if _, err := t.exec(`DROP TABLE IF EXISTS pg_temp.substrate_kept_cursors`); err != nil {
		return err
	}
	if _, err := t.exec(`
		CREATE TEMPORARY TABLE substrate_kept_cursors (
			chain  text  PRIMARY KEY,
			cursor jsonb NOT NULL,
			digest text  NOT NULL
		) ON COMMIT DROP`); err != nil {
		return fmt.Errorf("substrate/engine: rebuild: keep the paged cursors: %w", err)
	}
	if _, err := t.exec(`
		INSERT INTO pg_temp.substrate_kept_cursors (chain, cursor, digest)
		SELECT chain, cursor, ` + cursorDigestSQL("cursor") + ` FROM paged_cursors`); err != nil {
		return fmt.Errorf("substrate/engine: rebuild: keep the paged cursors: %w", err)
	}
	t.keptCursors = true
	return nil
}

// dropKeptCursors ends what keepPagedCursors started, so nothing the
// transaction folds after the replay reads the kept cursors.
func (t *txn) dropKeptCursors() error {
	t.keptCursors = false
	_, err := t.exec(`DROP TABLE IF EXISTS pg_temp.substrate_kept_cursors`)
	return err
}

// rederiveOffers clears property_offers and derives it again from the fold:
// every live record of a kind some mapping targets gets the rows its live
// sources offer (mapping.go syncOffersOf). It is the offers half of recompute
// alone, so no accepted value moves and nothing appends, which is what lets a
// rebuild and an import, both forbidden to append, run it. The registry names
// the target kinds, so the import's first pass, folding under an empty
// registry, clears the table and derives nothing; the second pass derives it
// all.
func (t *txn) rederiveOffers() error {
	if _, err := t.exec(`DELETE FROM property_offers`); err != nil {
		return fmt.Errorf("substrate/engine: rebuild: clear property_offers: %w", err)
	}
	targets := orphanTargets(t.declarations())
	if err := t.deriveOffersOf(targets); err != nil {
		return err
	}
	// The orphan mark is derived from the same live records (orphans.go), so
	// it is derived here for the same reason and in the same pass. The STAMP
	// is this transaction's, not the moment the last source went: a replay
	// cannot reproduce a clock, and a rebuild restarting the grace window is
	// the conservative end of that — a collection sweep waits the window out
	// again rather than collecting on the strength of a mark it just made.
	if err := t.deriveOrphansOf(targets); err != nil {
		return err
	}
	// The ambiguity mark, on the sources, for the same reason (ambiguous.go).
	// Every mark goes first: the import's first pass folds under an empty
	// registry and names no source kind at all.
	if _, err := t.exec(`UPDATE records SET ambiguous_at = NULL WHERE ambiguous_at IS NOT NULL`); err != nil {
		return fmt.Errorf("substrate/engine: rebuild: clear the ambiguity marks: %w", err)
	}
	return t.deriveAmbiguousOf(ambiguitySources(t.declarations()))
}

// recomputeMappingTargets is the vocabulary apply's half of recompute. For
// every target kind whose mapping set the batch changed: the properties the
// LIVE mappings supplied and the candidate's no longer do are released on
// every live record where nothing pinned them (value and mark, a required
// property kept), the kind's offers go, and each record recomputes
// against the candidate for whatever still maps. Offers AND values: the values
// a removed or narrowed mapping's sources projected are changelog entries a
// rebuild keeps, so only a recompute in this transaction leaves nothing for a
// rebuild under the published closure to disagree with. A kind losing its last
// mapping is the same computation against an empty candidate set, so a value
// the machine wrote for no mapping (a system write, a default) is not touched.
func (t *txn) recomputeMappingTargets(live, cand *vocabulary.Registry) error {
	// A source kind whose mapping set changed is read again for ambiguity
	// against the candidate (ambiguous.go); one with no mapping left loses
	// every mark.
	if err := t.deriveAmbiguousOf(changedMappingSources(live, cand)); err != nil {
		return err
	}
	for _, kind := range changedMappingTargets(live, cand) {
		removed := mappedProperties(live.MappingsTo(kind))
		for name := range mappedProperties(cand.MappingsTo(kind)) {
			delete(removed, name)
		}
		if _, err := t.exec(`DELETE FROM property_offers WHERE record_kind = $1`, kind); err != nil {
			return fmt.Errorf("substrate/engine: clear the offers of %s: %w", kind, err)
		}
		ids, err := t.liveIDsOf(kind)
		if err != nil {
			return err
		}
		mapped := len(cand.MappingsTo(kind)) > 0
		if !mapped {
			// A kind with no mapping left is not a projection of anything, so
			// no record of it is an orphan and none is ever visited again:
			// the marks go with the mappings that made them (orphans.go).
			if err := t.clearOrphanMarks(kind); err != nil {
				return fmt.Errorf("substrate/engine: clear the orphan marks of %s: %w", kind, err)
			}
		}
		for _, id := range ids {
			ref := eref{Kind: kind, ID: id}
			if err := t.releaseUnpinned(ref, sortedKeys(removed)); err != nil {
				return fmt.Errorf("substrate/engine: release %s %s after its mappings changed: %w", kind, id, err)
			}
			if !mapped {
				continue
			}
			if err := t.recompute(ref); err != nil {
				return fmt.Errorf("substrate/engine: recompute %s %s after its mappings changed: %w", kind, id, err)
			}
		}
	}
	return nil
}

// mappedProperties is the set of target properties a mapping set writes: the
// union of every mapping's map keys. A match rule reads a target property to
// find the subject and writes nothing, so it is not one.
func mappedProperties(ms []*vocabulary.Mapping) map[string]bool {
	out := map[string]bool{}
	for _, m := range ms {
		for _, name := range m.MapOrder {
			out[name] = true
		}
	}
	return out
}

// deriveOffersOf derives the offers of every live record of the given target
// kinds from its live sources, against the transaction's declarations. The
// caller has deleted what it wants gone; this writes what is live.
func (t *txn) deriveOffersOf(kinds []string) error {
	for _, kind := range kinds {
		ids, err := t.liveIDsOf(kind)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := t.syncOffersOf(eref{Kind: kind, ID: id}); err != nil {
				return fmt.Errorf("substrate/engine: derive the offers of %s %s: %w", kind, id, err)
			}
		}
	}
	return nil
}

// liveIDsOf lists one kind's live record ids, read to the end before the
// caller writes: a transaction cannot iterate a cursor while it writes.
func (t *txn) liveIDsOf(kind string) ([]string, error) {
	rows, err := t.query(`SELECT id FROM records WHERE kind = $1 AND deleted_at IS NULL ORDER BY id`, kind)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// changeOfEntry is a file entry in the shape the fold replays. The payload is
// decoded number-preserving for the same reason scanChange does: float64
// would round an integer past 2^53 into a value the changelog never held.
func changeOfEntry(e changelogfile.Entry) (substrate.Change, error) {
	ch := substrate.Change{
		Seq: e.Seq, TS: e.TS.UTC(), Actor: e.Actor, OnBehalfOf: e.OnBehalfOf, Token: lineToken(e), Op: substrate.Op(e.Op),
		RecordID: e.RecordID, Kind: e.Kind,
	}
	if len(e.Payload) > 0 {
		payload, err := decodeNumberPreserving(e.Payload)
		if err != nil {
			return ch, fmt.Errorf("substrate/engine: seq %d carries an unreadable payload: %w", e.Seq, err)
		}
		ch.Payload = payload
	}
	return ch, nil
}

// foldSnapshot reads every folded table in one deterministic order — the shape
// a rebuild is compared against. `fts` is its own section, not a column of
// `records`: the search index is derived from the folded row AND the kind's
// declaration (fold.go foldFTS), so a rebuild that reproduced the rows but not
// their index has not reproduced the store, and a mismatch in the index is a
// different finding from a mismatch in the rows, which the section names.
func foldSnapshot(ctx context.Context, db dbx) (map[string]any, error) {
	out := map[string]any{}
	queries := map[string]string{
		"records": `SELECT to_jsonb(r) - 'repository' FROM (
				SELECT kind, id, title, states, at, ends_at, due_at, props, labels,
					version, kind_version, created_at, updated_at, deleted_at, finalizers
				FROM records ORDER BY kind, id) r`,
		"fts": `SELECT to_jsonb(f) FROM (
				SELECT kind, id, fts::text FROM records ORDER BY kind, id) f`,
		"refs": `SELECT to_jsonb(r) FROM (
				SELECT src_kind, src, property, path, ord, dst_kind, dst, props
				FROM refs ORDER BY src_kind, src, property, path, ord) r`,
		"annotations": `SELECT to_jsonb(a) FROM (
				SELECT record_kind, record_id, key, value, updated_at
				FROM annotations ORDER BY record_kind, record_id, key) a`,
		"compaction_erasures": `SELECT to_jsonb(e) FROM (
				SELECT record_kind, record_id, upto, live, line, since
				FROM compaction_erasures ORDER BY record_kind, record_id) e`,
		"property_marks": `SELECT to_jsonb(m) FROM (
				SELECT record_kind, record_id, property, pinned, set_by, on_behalf_of, derived_from, set_at
				FROM property_marks ORDER BY record_kind, record_id, property) m`,
		"former_ids": `SELECT to_jsonb(f) FROM (
				SELECT record_kind, former_id, record_id, created_at
				FROM former_ids ORDER BY record_kind, former_id) f`,
		// Whole, updated_at included: a row's stamp is its source record's
		// (mapping.go syncOffers), so a rebuild derives it too.
		"property_offers": `SELECT to_jsonb(o) FROM (
				SELECT record_kind, record_id, property, source, value, updated_at
				FROM property_offers ORDER BY record_kind, record_id, property, source) o`,
		// The delivery ledger's three replayable tables. trigger_cursors is
		// left out: its scan position is written outside the ledger
		// (functions.go advanceCursor), so a rebuild reproduces the
		// acknowledged position and not the row.
		"trigger_schedule": `SELECT to_jsonb(s) - 'repository' FROM (
				SELECT trigger_id, fired_at, updated_at FROM trigger_schedule ORDER BY trigger_id) s`,
		"trigger_failures": `SELECT to_jsonb(f) - 'repository' FROM (
				SELECT id, trigger_id, seq, fire_id, record_id, attempts, last_error, parked_at, payload
				FROM trigger_failures ORDER BY id) f`,
		// The observed index (observedindex.go), whole, each stream named by
		// its key: a stream's id is private and a rebuild may allocate
		// another, and its max_extent_ms is a bound that only grows.
		"observed_segments": `SELECT to_jsonb(g) - 'repository' - 'stream' || jsonb_build_object('stream', ` + snapshotStream + `)
				FROM observed_segments g JOIN observed_streams s ON s.id = g.stream ORDER BY g.kind, g.record_id`,
		"observed_rollups": `SELECT to_jsonb(r) - 'repository' - 'stream' || jsonb_build_object('stream', ` + snapshotStream + `)
				FROM observed_rollups r JOIN observed_streams s ON s.id = r.stream
				ORDER BY s.metric, s.kind, s.source, s.about, s.channel, s.statistic,
				         r.form, r.tier, r.bucket, r.code, r.unit, r.delta, r.utc_offset_min, r.offset_known`,
		"observed_latest": `SELECT to_jsonb(l) - 'repository' - 'stream' || jsonb_build_object('stream', ` + snapshotStream + `)
				FROM observed_latest l JOIN observed_streams s ON s.id = l.stream
				ORDER BY s.metric, s.kind, s.source, s.about, s.channel, s.statistic`,
		// A resume row whose last page named its cursor by hash comes back
		// from the cursor the table held (decision 0141); an import into an
		// empty database brings it back null.
		// The unit graph's revision and the unit uses (unitgraph.go).
		"unit_graph": `SELECT to_jsonb(g) - 'repository' FROM unit_graph g`,
		"unit_uses": `SELECT to_jsonb(u) - 'repository' FROM (
				SELECT kind, record_id, unit FROM unit_uses ORDER BY kind, record_id, unit) u`,
		"paged_cursors": `SELECT to_jsonb(p) - 'repository' FROM (
				SELECT chain, cursor, pages, version, effects, bytes, started_at, trigger_id, kind, identity, updated_at
				FROM paged_cursors ORDER BY chain) p`,
	}
	for name, q := range queries {
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		var list []any
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				_ = rows.Close()
				return nil, err
			}
			// UseNumber: the snapshot is the containment instrument, and a
			// decode through float64 would round an integer past 2^53 in BOTH
			// snapshots, so a rebuild that rounded the stored value would
			// compare equal to the fold it failed to reproduce.
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			var v any
			if err := dec.Decode(&v); err != nil {
				_ = rows.Close()
				return nil, err
			}
			list = append(list, v)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
		out[name] = list
	}
	return out, nil
}

// snapshotStream is a stream's key as the fold snapshot names it.
const snapshotStream = `jsonb_build_array(s.metric, s.kind, s.source, s.about, s.channel, s.statistic)`

// FoldSnapshot renders a repository's whole fold as one ordered JSON document:
// what `repository rebuild` must reproduce, byte for byte. It is the
// containment test's instrument — operator tooling and the rebuild test both
// read the fold through it rather than through a hand-written query each.
//
// One divergence is expected, and the snapshot names it rather than hide it:
// the stored packages whose declarations do not parse under this binary, in a
// section of their own (snapshotUnparsed), present only when there is one. A
// rebuild folds those packages' rows at the unknown-kind bands with no refs
// rows (fold.go parkedSet), while the live rows keep the indexes they were
// written with, so `fts` and `refs` may differ for those rows and nowhere
// else. A package that parses and does not admit is not in it: its rows
// derive from its stored declaration, live and in a replay alike.
func (ds *dataset) FoldSnapshot(ctx context.Context) ([]byte, error) {
	snap, err := foldSnapshot(ctx, ds.db)
	if err != nil {
		return nil, err
	}
	if unparsed := ds.parkedSet().unparsedPackages(); len(unparsed) > 0 {
		snap[snapshotUnparsed] = unparsed
	}
	return json.MarshalIndent(snap, "", "  ")
}

// snapshotUnparsed is the fold snapshot's section naming the stored packages
// whose rows a rebuild cannot index as the live fold did.
const snapshotUnparsed = "unparsed_packages"
