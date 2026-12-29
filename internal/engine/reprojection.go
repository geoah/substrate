package engine

// THE BACKGROUND REPROJECTION.
//
// Three of a row's indexes are derived from the row and its kind's
// declaration and from nothing else: its refs rows (refs.go deriveRefs), its
// `fts` (validate.go ftsBands) and its observed points (observedindex.go
// deriveObserved). A declaration that moves a reference site or an
// `fts` flag moves what the kind's stored rows derive to, so the indexes
// must be re-derived under the new declaration, or a rebuild, which folds
// under it, ends at a different store. Every request on a repository waits
// for its open, so the open may do nothing per stored row: the boot upgrade
// re-derives only the declaration rows in its transaction and records every
// other reshaped kind in `index_reprojections` for the pass this file runs
// once the open has published the dataset. A vocabulary apply holds the
// registry lock every write waits on, so it re-derives in its transaction
// only the refs rows of the rows carrying a moved property, which the same
// transaction reads next, and records the `fts` half here for the pass it
// starts after its commit (kickIndexReprojection).
//
// The refs and `fts` derivations are PER TOP-LEVEL PROPERTY: deriveRefs
// walks each declared property's value on its own and ftsBands reads each
// declared property's value on its own, so a row that carries none of the
// properties whose declaration moved derives the same refs rows and the
// same bands under either declaration. The request names those properties,
// index by index, and the pass reads only the rows that carry one, in pages,
// each its own transaction under the shared registry-dependency lock, as the
// open-time search reindex does (searchindex.go). A kind declared on one
// side only names no property, and every row is re-derived. The observed
// index is not per property: its shape is the kind's binding of the trait
// (observedShape), so a request for it
// re-derives every row of the kind or none. The unit uses (unitgraph.go) are
// a fourth such projection, and read the declaration only for whether a
// row's top-level `unit` counts (unitUsesShape), so a request for them is
// every row or none too.
//
// The request rows are written in the transaction that moves the
// declarations, the upgrade's or the apply's, and each
// page records the id a restart resumes after, never past a row the pass
// has yet to re-derive, so a shutdown leaves the rest for the next open to
// find and resume. A write that lands on a row meanwhile re-derives that
// row under the published declaration itself, and a rebuild re-derives
// every row, so neither is undone by the pass: a page derives exactly what
// the write path derives, from the row as it locks it.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/vocabulary"
)

// reprojectionBatch bounds one transaction of the background pass: the rows
// of one kind it locks, re-derives and writes before it commits. A write that
// touches one of those rows waits for that commit and no longer.
const reprojectionBatch = 500

// reprojectionPass names the pass in its retry line (retryStep) and in the
// line a stop that outlives the drain budget logs.
const reprojectionPass = "background index re-derivation"

// indexFilter is one index's half of a request: whether the index moved
// for the kind and, if so, which rows re-derive. every means each row, and
// properties is then empty; otherwise the rows carrying one of properties.
type indexFilter struct {
	moved      bool
	every      bool
	properties []string
	// metrics narrows the observed index's request to the rows whose
	// `metric` names one of them: the metrics whose rollup tiers moved. Nil
	// with moved set is every row.
	metrics []string
}

// wants reports whether a row with these properties re-derives this index.
func (f indexFilter) wants(props map[string]any) bool {
	if !f.moved {
		return false
	}
	if f.metrics != nil {
		return slices.Contains(f.metrics, referencePathOf(props["metric"]))
	}
	if f.every {
		return true
	}
	for _, name := range f.properties {
		if _, ok := props[name]; ok {
			return true
		}
	}
	return false
}

// merge widens f by another request for the same index.
func (f indexFilter) merge(o indexFilter) indexFilter {
	switch {
	case !o.moved:
		return f
	case !f.moved:
		return o
	}
	out := indexFilter{moved: true, every: f.every || o.every}
	if !out.every {
		out.properties = unionStrings(f.properties, o.properties)
	}
	if f.metrics != nil && o.metrics != nil {
		out.metrics = unionStrings(f.metrics, o.metrics)
	}
	return out
}

// stored is the filter as the request row carries it: NULL properties for
// every row, and nothing for an index that did not move.
func (f indexFilter) stored() any {
	if !f.moved || f.every {
		return nil
	}
	return f.properties
}

// indexReprojection is one kind whose derived indexes must be re-derived
// under the published declarations: a filter per index, and how far the
// pass got. The observed index re-derives every row or none: its shape is
// the kind's binding of the trait, not a property's.
type indexReprojection struct {
	kind                string
	refs, fts, observed indexFilter
	// units re-derives every row's unit uses (unitgraph.go), or none: owed
	// by a repository whose rows predate the table or its rule
	// (checkUnitUses), and by a declaration that moves unitUsesShape.
	units indexFilter
	// after is the id the last committed page recorded (resumeMark), empty
	// before the first; the pass resumes after it.
	after string
	// requestedAt is the stored row's, read by the pass so that a page or
	// the finish writes the request it read and not one widened since.
	requestedAt time.Time
}

// every reports whether any index re-derives every row of the kind.
func (r indexReprojection) every() bool {
	return (r.refs.moved && r.refs.every) || (r.fts.moved && r.fts.every) || (r.observed.moved && r.observed.metrics == nil) || r.units.moved
}

// metrics are the metric paths whose rows the observed index re-derives,
// for the page filter: none where it re-derives every row or none.
func (r indexReprojection) metrics() []string {
	if !r.observed.moved || r.observed.metrics == nil {
		return []string{}
	}
	return r.observed.metrics
}

// properties is every property either index reads, for the page filter.
func (r indexReprojection) properties() []string {
	return unionStrings(r.refs.properties, r.fts.properties)
}

// reprojectionSet accumulates the kinds a declaration change reshapes, by
// identity, merging what each comparison finds about the same kind.
type reprojectionSet map[string]*indexReprojection

// add records that a kind's indexes moved, as the four filters say.
func (s reprojectionSet) add(kind string, refs, fts, observed, units indexFilter) {
	r := s[kind]
	if r == nil {
		r = &indexReprojection{kind: kind}
		s[kind] = r
	}
	r.refs = r.refs.merge(refs)
	r.fts = r.fts.merge(fts)
	r.observed = r.observed.merge(observed)
	r.units = r.units.merge(units)
}

// addMoved compares each named kind between two registries and records
// which of its indexes moved and which properties decide the rows. The
// refs comparison ignores the order properties are declared in, because
// deriveRefs sorts its rows; the fts comparison does not, because ftsBands
// joins the bands in declaration order.
func (s reprojectionSet) addMoved(before, after kindLookup, kinds map[string]bool) {
	for _, ident := range sortedKeys(kinds) {
		refs := filterOf(movedProperties(before, after, ident, referenceShape, propertyReferenceShape, false))
		fts := filterOf(movedProperties(before, after, ident, ftsShape, propertyFTSShape, true))
		var observed, units indexFilter
		if observedShape(before, ident) != observedShape(after, ident) {
			observed = indexFilter{moved: true, every: true}
		}
		// The unit uses read the declaration in one place, whether a row's
		// top-level `unit` counts (unitgraph.go readsTopLevelUnit), so a
		// binding of `metric` or packed `observed` added or removed
		// re-derives every row, tombstones included.
		if unitUsesShape(before, ident) != unitUsesShape(after, ident) {
			units = indexFilter{moved: true, every: true}
		}
		if refs.moved || fts.moved || observed.moved || units.moved {
			s.add(ident, refs, fts, observed, units)
		}
	}
}

// filterOf is movedProperties' answer as a filter.
func filterOf(props []string, every, moved bool) indexFilter {
	return indexFilter{moved: moved, every: every, properties: props}
}

// kinds lists the set's kinds, sorted, for a log line.
func (s reprojectionSet) kinds() []string { return sortedKeys(s) }

// list is the set's requests, sorted by kind.
func (s reprojectionSet) list() []indexReprojection {
	out := make([]indexReprojection, 0, len(s))
	for _, kind := range s.kinds() {
		out = append(out, *s[kind])
	}
	return out
}

// withEveryRow is a copy of the set in which each named kind re-derives
// every index for every row, for kinds no declaration describes on either
// side, such as the rows of a package that does not parse.
func (s reprojectionSet) withEveryRow(kinds []string) reprojectionSet {
	out := make(reprojectionSet, len(s)+len(kinds))
	for kind, r := range s {
		out.add(kind, r.refs, r.fts, r.observed, r.units)
	}
	every := indexFilter{moved: true, every: true}
	for _, kind := range kinds {
		out.add(kind, every, every, every, every)
	}
	return out
}

// movedProperties reports whether one kind's shape (kindShape, the
// comparison the apply door classifies with) differs between two registries
// and, if so, which of its top-level properties differ under propShape, or
// that every row must be re-derived: the kind is declared on one side only,
// the body flag moved, or, when ordered, the properties the shape still
// reads on both sides come in a different order, which moves what every
// row derives whether or not it carries a changed property. A kind-level
// difference no property accounts for is no move at all when the order
// does not matter to the derivation.
func movedProperties(before, after kindLookup, ident string,
	kindShape func(kindLookup, string) string, propShape func(string, *vocabulary.Property) string, ordered bool,
) (props []string, every, moved bool) {
	if kindShape(before, ident) == kindShape(after, ident) {
		return nil, false, false
	}
	a, okA := before.ByIdentity(ident)
	b, okB := after.ByIdentity(ident)
	if !okA || !okB {
		return nil, true, true
	}
	names := make(map[string]bool, len(a.Props)+len(b.Props))
	for n := range a.Props {
		names[n] = true
	}
	for n := range b.Props {
		names[n] = true
	}
	changed := map[string]bool{}
	for _, n := range sortedKeys(names) {
		if propertyShapeOf(a, n, propShape) == propertyShapeOf(b, n, propShape) {
			continue
		}
		changed[n] = true
		props = append(props, n)
	}
	if ordered && !slices.Equal(shapedOrder(a, changed, propShape), shapedOrder(b, changed, propShape)) {
		return nil, true, true
	}
	if len(props) == 0 {
		return nil, false, false
	}
	return props, false, true
}

// shapedOrder lists, in declaration order, the properties the shape reads
// whose own shape did not change: the sequence the derivation joins
// unchanged values in.
func shapedOrder(ty *vocabulary.Kind, changed map[string]bool, shape func(string, *vocabulary.Property) string) []string {
	var out []string
	for _, n := range ty.PropOrder {
		if !changed[n] && shape(n, ty.Props[n]) != "" {
			out = append(out, n)
		}
	}
	return out
}

// propertyShapeOf is one property's shape, or the empty string where the
// kind does not declare it.
func propertyShapeOf(ty *vocabulary.Kind, name string, shape func(string, *vocabulary.Property) string) string {
	p, ok := ty.Props[name]
	if !ok {
		return ""
	}
	return shape(name, p)
}

// propertyReferenceShape is the part of one property's declaration that
// deriveRefs reads (appendReferenceShape); referenceShape is these joined in
// declaration order.
func propertyReferenceShape(name string, p *vocabulary.Property) string {
	var b strings.Builder
	appendReferenceShape(&b, name, p)
	return b.String()
}

// propertyFTSShape is the part of one property's declaration that ftsBands
// reads: whether it indexes, and into which band; ftsShape is these joined
// in declaration order, with the body flag after them.
func propertyFTSShape(name string, p *vocabulary.Property) string {
	if !p.FTS || p.Sensitive() {
		return ""
	}
	return fmt.Sprintf("%s|%v;", name, vocabulary.IsLongText(p.Datatype))
}

// kindsOfPackages is every kind the named packages declare on either side.
func kindsOfPackages(a, b *vocabulary.Registry, packages map[string]bool) map[string]bool {
	out := map[string]bool{}
	for aname := range packages {
		for _, reg := range []*vocabulary.Registry{a, b} {
			g, ok := reg.PackageByName(aname)
			if !ok || g == nil {
				continue
			}
			for _, tn := range g.KindOrder {
				out[g.Kinds[tn].Identity] = true
			}
		}
	}
	return out
}

// requestReprojections writes the pass's work for each kind, in the
// transaction that moves the declarations: a request for a kind one is
// already owed for widens it, index by index, and starts it over from the
// first id, so the pass never loses what an earlier change left.
func (t *txn) requestReprojections(rs []indexReprojection) error {
	for _, r := range rs {
		if _, err := t.exec(`
			INSERT INTO index_reprojections (kind, refs, refs_properties, fts, fts_properties, observed, observed_metrics, units)
			VALUES ($1, $2, $3::text[], $4, $5::text[], $6, $7::text[], $8)
			ON CONFLICT (repository, kind) DO UPDATE SET
				units = index_reprojections.units OR EXCLUDED.units,
				refs = index_reprojections.refs OR EXCLUDED.refs,
				refs_properties = `+mergedProperties("refs", "refs_properties")+`,
				fts = index_reprojections.fts OR EXCLUDED.fts,
				fts_properties = `+mergedProperties("fts", "fts_properties")+`,
				observed = index_reprojections.observed OR EXCLUDED.observed,
				observed_metrics = `+mergedProperties("observed", "observed_metrics")+`,
				after_id = '',
				requested_at = now()`,
			r.kind, r.refs.moved, r.refs.stored(), r.fts.moved, r.fts.stored(), r.observed.moved, observedStored(r.observed), r.units.moved); err != nil {
			return fmt.Errorf("substrate/engine: request the index re-derivation of %s: %w", r.kind, err)
		}
	}
	return nil
}

// rederiveMovedRefs is the vocabulary apply's refs re-derivation, inside its
// transaction and against the candidate (derivationView): for each kind
// whose reference shape moved, the stored rows, live and tombstoned, that
// carry a moved property, or every row where the request says so, in pages
// of reprojectionBatch, each page's refs rows replaced whole
// (syncRefsOfRows). A row carrying none of the moved properties derives the
// same rows under either declaration and is not read. Its progress line is
// the one a walk of many rows needs, because every write on the repository
// waits on the registry lock this transaction holds.
func (t *txn) rederiveMovedRefs(rs []indexReprojection) error {
	view := t.derivationView()
	prog := t.ds.svc.progress("re-deriving the refs index of one kind",
		"repository", logSafeID(t.ds.scope.Repository))
	for _, r := range rs {
		if !r.refs.moved {
			continue
		}
		ty, _ := view.ByIdentity(r.kind)
		after, done := "", 0
		for {
			rows, err := t.ds.scanRows(t.ctx, t.tx, `SELECT `+recordCols+` FROM records
				WHERE kind = $1 AND id > $2 AND ($3::boolean OR props ?| $4::text[])
				ORDER BY id LIMIT $5`,
				[]any{r.kind, after, r.refs.every, r.refs.properties, reprojectionBatch})
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			if err := t.syncRefsOfRows(r.kind, ty, rows); err != nil {
				return err
			}
			done += len(rows)
			prog.report("kind", r.kind, "rows", done)
			after = rows[len(rows)-1].ID
			if len(rows) < reprojectionBatch {
				break
			}
		}
	}
	return nil
}

// requestMovedBehindCommit writes the pass's `fts` and observed work for
// each kind of rs whose searchable shape or observed binding moved and that
// holds a stored row, in the vocabulary apply's transaction, and answers the
// kinds it requested. The refs half is not requested: the apply re-derived
// it already (rederiveMovedRefs). A kind with no row is owed nothing: the
// apply holds the registry lock every data write takes from resolving its
// kind to its commit, so no row is on its way, and a row written after the
// commit derives under the published declaration. Until the pass reaches a
// row, its points are the ones the replaced declaration derived.
func (t *txn) requestMovedBehindCommit(rs []indexReprojection) ([]string, error) {
	var owed []indexReprojection
	var kinds []string
	for _, r := range rs {
		if !r.fts.moved && !r.observed.moved && !r.units.moved {
			continue
		}
		var stored bool
		if err := t.row(`SELECT EXISTS (SELECT 1 FROM records WHERE kind = $1)`, r.kind).Scan(&stored); err != nil {
			return nil, fmt.Errorf("substrate/engine: read whether %s holds a row: %w", r.kind, err)
		}
		if !stored {
			continue
		}
		owed = append(owed, indexReprojection{kind: r.kind, fts: r.fts, observed: r.observed, units: r.units})
		kinds = append(kinds, r.kind)
	}
	return kinds, t.requestReprojections(owed)
}

// observedStored is the observed index's metrics as the request row carries
// them: NULL for every row, and nothing for an index that did not move.
func observedStored(f indexFilter) any {
	if !f.moved || f.metrics == nil {
		return nil
	}
	return f.metrics
}

// mergedProperties is the SQL that widens one index's stored list (its
// properties, or the observed index's metrics) by a new request's: the new
// one where the index had not moved, the stored one where it does not move
// now, NULL (every row) where either is, and the union otherwise. `index` and
// `column` are this file's column names, never caller input.
func mergedProperties(index, column string) string {
	col := "index_reprojections." + column
	new := "EXCLUDED." + column
	return `CASE
		WHEN NOT index_reprojections.` + index + ` THEN ` + new + `
		WHEN NOT EXCLUDED.` + index + ` THEN ` + col + `
		WHEN ` + col + ` IS NULL OR ` + new + ` IS NULL THEN NULL
		ELSE (SELECT array_agg(DISTINCT p ORDER BY p) FROM unnest(` + col + ` || ` + new + `) AS p)
	END`
}

// pendingReprojections reads the kinds a pass is owed, the server's own first.
// The end of an agent run reads its chat's messages by reference under the
// changelog lock. While that kind is owed the read goes over every message, and
// every other write waits, so it does not wait behind the providers' kinds.
func (ds *dataset) pendingReprojections(ctx context.Context) ([]indexReprojection, error) {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT kind, refs, refs_properties IS NULL, COALESCE(to_jsonb(refs_properties), '[]'::jsonb),
		       fts, fts_properties IS NULL, COALESCE(to_jsonb(fts_properties), '[]'::jsonb),
		       observed, observed_metrics IS NULL, COALESCE(to_jsonb(observed_metrics), '[]'::jsonb), units, after_id, requested_at
		FROM index_reprojections ORDER BY kind NOT LIKE $1, kind`, publisherAuthority+"/%")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []indexReprojection
	for rows.Next() {
		var r indexReprojection
		var refsProps, ftsProps, metrics []byte
		var everyMetric bool
		if err := rows.Scan(&r.kind, &r.refs.moved, &r.refs.every, &refsProps,
			&r.fts.moved, &r.fts.every, &ftsProps, &r.observed.moved, &everyMetric, &metrics, &r.units.moved, &r.after, &r.requestedAt); err != nil {
			return nil, err
		}
		r.observed.every = r.observed.moved && everyMetric
		if r.observed.moved && !everyMetric {
			r.observed.metrics = jsonStrings(metrics)
		}
		r.refs.properties, r.fts.properties = jsonStrings(refsProps), jsonStrings(ftsProps)
		r.units.every = r.units.moved
		out = append(out, r)
	}
	return out, rows.Err()
}

// checkIndexReprojections is the open ladder's step: it reads whether a pass
// is owed, so startIndexReprojection runs one once the open completes. The
// pass does not run here: on a kind of a million rows it takes minutes, and
// the open is what every request on the repository waits for. A read-only
// process writes nothing and serves the indexes it finds.
func (ds *dataset) checkIndexReprojections(ctx context.Context) error {
	if ds.svc.readOnly {
		return nil
	}
	var pending bool
	if err := ds.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM index_reprojections)`).Scan(&pending); err != nil {
		return fmt.Errorf("substrate/engine: repository %s: read the index re-derivations owed: %w", ds.info.ID, err)
	}
	ds.reprojectPending.Store(pending)
	return nil
}

// startIndexReprojection starts the pass checkIndexReprojections found owed,
// or a vocabulary apply requested since (backgroundPass). The open calls it
// as it publishes the dataset, and a rebuild that failed calls it again.
func (ds *dataset) startIndexReprojection() {
	if !ds.reprojectPending.Load() {
		return
	}
	ds.reproject.start(ds, "re-derive the indexes", ds.reprojectIndexes)
}

// kickIndexReprojection starts the pass for a request a vocabulary apply
// wrote after the open, or, where a run is in flight, has it plan again
// before it returns (backgroundPass.start): a run that read the requests
// before the apply committed would otherwise return without the new one,
// and nothing would start it before the next open.
func (ds *dataset) kickIndexReprojection() {
	ds.reprojectPending.Store(true)
	ds.startIndexReprojection()
}

// stopIndexReprojection cancels the running pass and waits for it to
// return, and reports whether it did; final is the dataset closing.
func (ds *dataset) stopIndexReprojection(final bool) bool {
	return ds.reproject.stop(ds, final, reprojectionPass)
}

// reprojectIndexes runs the pass: every kind owed, each in pages of
// reprojectionBatch rows by id, each page its own transaction, until nothing
// is owed. It moves nothing but the refs rows, `fts` and observed points of
// the rows it re-derives: no version, no updated_at, no changelog entry, because no
// record changed, only the indexes over it. Reads and writes are served
// throughout, and a row keeps its old index rows until its page commits.
//
// A step that fails is tried again after a pause (retryStep), so a passing
// database error costs a pause and not the rest of the pass. Each page
// records on the request the id to resume after, and the request is deleted
// after the kind's last row, so a pass the close stops is resumed by the
// next open where it was. A row redone twice lands at the same rows.
//
// A page is PLANNED on the pool, outside any lock: its filter walks the
// kind's rows by id and reads each one's properties, and a kind where few
// rows carry the moved property is a long walk that must not hold the
// registry-dependency lock against a vocabulary apply waiting for the
// exclusive side. The page then takes the shared lock, as every data write
// does, so the registry it reads is the published one a write derives
// under, locks its rows FOR UPDATE SKIP LOCKED and derives from the rows as
// locked, so no write lands between its read and its statements; and it
// never waits on a row a write holds: those are redone after the kind's
// pages, one transaction each (searchindex.go has the deadlock this
// avoids). A row that is gone by the time the page locks it is nothing to
// derive.
func (ds *dataset) reprojectIndexes(ctx context.Context) {
	started := time.Now()
	repo := logSafeID(ds.scope.Repository)
	var done int64
	kinds := 0
	stopped := func(err error) {
		attrs := []any{"repository", repo, "kinds", kinds, "rows", done, "elapsed", time.Since(started).Round(time.Millisecond)}
		if errors.Is(err, errRegistryUnsettled) {
			attrs = append(attrs, "error", err)
		}
		ds.svc.log.Info("substrate: the index re-derivation stopped before it finished; the next open resumes it", attrs...)
	}
	prog := ds.svc.progress("re-deriving the indexes of a reshaped kind", "repository", repo)
	announced := false
	for {
		var pending []indexReprojection
		if err := ds.retryStep(ctx, reprojectionPass, "plan", func() error {
			var err error
			pending, err = ds.pendingReprojections(ctx)
			return err
		}); err != nil {
			stopped(err)
			return
		}
		if len(pending) == 0 {
			break
		}
		if !announced {
			announced = true
			names := make([]string, 0, len(pending))
			for _, p := range pending {
				names = append(names, p.kind)
			}
			ds.svc.log.Info("substrate: re-deriving the indexes of the kinds a declaration change reshaped",
				"repository", repo, "kinds", names)
		}
		for _, p := range pending {
			n, err := ds.reprojectKind(ctx, p, func(rows int) {
				done += int64(rows)
				prog.report("kind", p.kind, "rows", done, "elapsed", time.Since(started).Round(time.Millisecond))
			})
			if err != nil {
				stopped(err)
				return
			}
			if err := ds.retryStep(ctx, reprojectionPass, "finish "+p.kind, func() error {
				return ds.inRawTx(ctx, func(t *txn) error {
					if err := t.lockSettledRegistry(); err != nil {
						return err
					}
					return t.finishReprojection(p)
				})
			}); err != nil {
				stopped(err)
				return
			}
			kinds++
			ds.svc.log.Info("substrate: re-derived the indexes of one kind",
				"repository", repo, "kind", p.kind, "refs", p.refs.moved, "fts", p.fts.moved, "observed", p.observed.moved, "units", p.units.moved,
				"properties", p.properties(), "everyRow", p.every(), "rows", n,
				"elapsed", time.Since(started).Round(time.Millisecond))
		}
	}
	if announced {
		ds.svc.log.Info("substrate: re-derived the indexes of the kinds a declaration change reshaped",
			"repository", repo, "kinds", kinds, "rows", done, "took", time.Since(started).Round(time.Millisecond))
	}
}

// reprojectKind re-derives one kind's owed rows from where the request says
// to resume: its pages first, then the rows a write held when their page
// came, and reports the rows it wrote to advanced as it goes. It returns an
// error only when ctx ends or the repository refuses writes until restart
// (lockSettledRegistry).
//
// The held rows live in memory alone, so the id a page records never passes
// the first of them (resumeMark): a shutdown before their retry leaves the
// next open to read them again. Their retry waits for the lock, so a pass
// never re-reads a row it skipped and a held lock cannot loop it.
func (ds *dataset) reprojectKind(ctx context.Context, p indexReprojection, advanced func(rows int)) (int, error) {
	redone := 0
	var held []string
	after, resume := p.after, p.after
	for {
		var page, missed []string
		var n int
		var mark string
		if err := ds.retryStep(ctx, reprojectionPass, "page of "+p.kind, func() error {
			if hook := ds.svc.testReprojectionHook; hook != nil {
				if err := hook(ctx, p.kind); err != nil {
					return err
				}
			}
			var err error
			if page, err = ds.reprojectionPage(ctx, p, after, reprojectionBatch); err != nil || len(page) == 0 {
				return err
			}
			return ds.inRawTx(ctx, func(t *txn) error {
				if err := t.lockSettledRegistry(); err != nil {
					return err
				}
				var err error
				if n, missed, err = t.reprojectRows(p, page, true); err != nil {
					return err
				}
				// The page's rollups and latest rows before its progress:
				// a metric write takes the observed lock and then writes
				// this request's row (requestMetrics), so a page that held
				// the row while it waited for the observed lock would
				// deadlock with it, and Postgres could abort the owner's
				// write.
				if err := t.settleObserved(); err != nil {
					return err
				}
				mark = resumeMark(resume, page, missed, len(held) > 0)
				if err := t.advanceReprojection(p, mark); err != nil {
					return err
				}
				if hook := ds.svc.testReprojectionPageHook; hook != nil {
					return hook(ctx, p.kind)
				}
				return nil
			})
		}); err != nil {
			return redone, err
		}
		if len(page) == 0 {
			break
		}
		redone += n
		held = append(held, missed...)
		after, resume = page[len(page)-1], mark
		advanced(n)
		if len(page) < reprojectionBatch {
			break
		}
	}
	for _, id := range held {
		var n int
		if err := ds.retryStep(ctx, reprojectionPass, "held row of "+p.kind, func() error {
			return ds.inRawTx(ctx, func(t *txn) error {
				if err := t.lockSettledRegistry(); err != nil {
					return err
				}
				var err error
				n, _, err = t.reprojectRows(p, []string{id}, false)
				return err
			})
		}); err != nil {
			return redone, err
		}
		redone += n
		advanced(n)
	}
	return redone, nil
}

// resumeMark is the id a page records for the next open to resume after:
// the page's last id while no row is held, the id before the page's first
// missed row (or resume, where that row opens the page) when the page holds
// one, and resume unchanged once an earlier page held one. missed is in
// page order, as reprojectRows reports it.
func resumeMark(resume string, page, missed []string, holding bool) string {
	switch {
	case holding:
		return resume
	case len(missed) == 0:
		return page[len(page)-1]
	}
	if i := slices.Index(page, missed[0]); i > 0 {
		return page[i-1]
	}
	return resume
}

// reprojectionPage plans one page on the pool: the ids of the next batch
// rows of the kind after the id the last page ended at, live and tombstoned,
// that carry one of the moved properties, or any row when every row is
// owed. Locked or not, so a row a write holds is still named and
// reprojectRows can report it.
func (ds *dataset) reprojectionPage(ctx context.Context, p indexReprojection, after string, batch int) ([]string, error) {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT id FROM records
		WHERE kind = $1 AND id > $2
		  AND ($3::boolean OR props ?| $4::text[] OR coalesce(props->'metric'->>'ref', props->>'metric') = ANY($6::text[]))
		ORDER BY id LIMIT $5`, p.kind, after, p.every(), p.properties(), batch, p.metrics())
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

// reprojectRows locks the rows of the kind named by ids and re-derives the
// owed indexes under the published registry, with the parked kinds behind it
// as the fold reads them (fold.go foldView), and reports how many it wrote
// and which ids it did not lock: a row a write holds, under skipLocked, or
// one that is gone. Each index re-derives the rows its own filter names: a
// row carrying only a property another index reads derives the same rows
// here, and is not written. A kind the registry no longer declares derives
// no refs rows, so its stale ones go, and its `fts` lands at the
// unknown-kind bands, which is what a rebuild folds for it. The caller holds
// the shared registry-dependency lock.
func (t *txn) reprojectRows(p indexReprojection, ids []string, skipLocked bool) (int, []string, error) {
	lock := ` FOR UPDATE`
	if skipLocked {
		lock += ` SKIP LOCKED`
	}
	rows, err := t.ds.scanRows(t.ctx, t.tx,
		`SELECT `+recordCols+` FROM records WHERE kind = $1 AND id = ANY($2::text[]) ORDER BY id`+lock,
		[]any{p.kind, ids})
	if err != nil {
		return 0, nil, err
	}
	view := t.liveFoldView()
	ty, _ := view.ByIdentity(p.kind)
	var rederive, reindex []*erow
	for _, row := range rows {
		if p.refs.wants(row.Props) {
			rederive = append(rederive, row)
		}
		if p.fts.wants(row.Props) {
			reindex = append(reindex, row)
		}
	}
	if err := t.syncRefsOfRows(p.kind, ty, rederive); err != nil {
		return 0, nil, err
	}
	if err := t.rederiveFTS(view, p.kind, reindex); err != nil {
		return 0, nil, err
	}
	// Every locked row's points, live and tombstoned alike: a tombstone
	// derives none, so its stale ones go. The rollups and latest rows
	// follow before a page records its progress (reprojectKind), and at the
	// end of a held row's transaction (inRawTx).
	if p.observed.moved {
		t.observedTouched().force = true
		for _, row := range rows {
			if !p.observed.wants(row.Props) {
				continue
			}
			if err := t.syncObserved(row.ref(), ty, row); err != nil {
				return 0, nil, err
			}
		}
	}
	// Every locked row's unit uses, live and tombstoned alike: a tombstone
	// keeps its uses, because a restore brings the value back.
	if p.units.moved {
		for _, row := range rows {
			if err := t.replaceUnitUses(row.ref(), rowUnitUses(ty, row.Props), true); err != nil {
				return 0, nil, err
			}
		}
	}
	var missed []string
	if len(rows) < len(ids) {
		locked := make(map[string]bool, len(rows))
		for _, row := range rows {
			locked[row.ID] = true
		}
		for _, id := range ids {
			if !locked[id] {
				missed = append(missed, id)
			}
		}
	}
	return len(rows), missed, nil
}

// advanceReprojection records, in the page's own transaction, the id the
// next open resumes after (resumeMark), on the request the pass read; a
// request widened since (requested_at moved) starts over from the first id
// and is left alone.
func (t *txn) advanceReprojection(p indexReprojection, after string) error {
	_, err := t.exec(`UPDATE index_reprojections SET after_id = $3 WHERE kind = $1 AND requested_at = $2`,
		p.kind, p.requestedAt, after)
	return err
}

// finishReprojection deletes the request the pass read for a kind. A request
// written since (requested_at moved) stays, and the next plan finds it.
func (t *txn) finishReprojection(p indexReprojection) error {
	_, err := t.exec(`DELETE FROM index_reprojections WHERE kind = $1 AND requested_at = $2`, p.kind, p.requestedAt)
	return err
}

// errRegistryUnsettled is a pass step's refusal while the repository
// refuses writes until restart (directoryErr). That is the state a
// vocabulary commit whose answer was lost leaves: it may have committed its
// declarations and its re-derivation request while this process still
// serves the registry it replaced, so a page would derive under the wrong
// declarations and the finish would delete the request the next open needs.
var errRegistryUnsettled = errors.New("substrate/engine: the repository refuses writes until restart, so the registry it serves may be behind the committed declarations")

// lockSettledRegistry takes the shared registry-dependency lock a pass step
// works under, then refuses the step while the directory latch is set
// (errRegistryUnsettled). The latch is read under ds.mu, which a commit that
// publishes a registry holds from before its COMMIT until it has published or
// latched, so a step that read a request that commit wrote finds the
// registry published or the latch set, never between the two.
func (t *txn) lockSettledRegistry() error {
	if err := t.lockRegistryDepShared(); err != nil {
		return err
	}
	t.ds.mu.RLock()
	err := t.ds.unsettledErr()
	t.ds.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("%w: %w", errRegistryUnsettled, err)
	}
	return nil
}

// retryStep runs one step of a background pass until it succeeds or ctx
// ends, pausing between tries from a second up to searchReindexMaxPause,
// and returns an error only for ctx, or for a step lockSettledRegistry
// refused, which no pause cures before a restart. Every step is safe to run
// again: a page that failed rolled back, and one redone lands at the same
// rows. A step that can never succeed logs its error at every try, which is
// how an operator hears of it.
func (ds *dataset) retryStep(ctx context.Context, pass, step string, fn func() error) error {
	pause := time.Second
	for {
		err := fn()
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errRegistryUnsettled) {
			return err
		}
		ds.svc.log.Error("substrate: a background pass step failed; trying it again",
			"repository", logSafeID(ds.scope.Repository), "pass", pass, "step", step, "retry_in", pause, "error", err)
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		pause = min(2*pause, searchReindexMaxPause)
	}
}
