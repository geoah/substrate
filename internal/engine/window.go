package engine

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/internal/window"
)

// The window read's engine half (substrate/occurrence.go). Three reads on ONE
// repeatable-read snapshot: the rows after the key, every candidate series,
// and the overrides claiming a slot inside the window. Nothing here expands a
// rule: the storage and the fold stay expander-free (decision 0039 and its
// successor). It hands internal/window the complete inputs a correct page
// needs, so a master and its overrides are never seen in two states. The
// records route and a function's or agent's list read (readList) both merge
// through internal/window (decision 0111).

// seriesPredicate is what makes a row of a recurring kind a series: a rule,
// or a NON-EMPTY list of extra dates (an empty `rdates` is an ordinary row).
// The partial index records_recurring_idx (migration 0002) spells the same
// predicate, so the candidate read is index-backed. It is only ever applied
// beside `kind IN <recurring kinds>`: a temporal kind that happens to declare
// a property called `recurrence` without binding the trait is not a series.
// COALESCE keeps the missing-key case a plain false: `jsonb_typeof(NULL)` is
// NULL, and a NULL inside `NOT (...)` would drop every ordinary row of a
// recurring kind from the rows query.
const seriesPredicate = `(props ? 'recurrence' OR (jsonb_typeof(COALESCE(props->'rdates', 'null'::jsonb)) = 'array' AND props->'rdates' <> '[]'::jsonb))`

// slotExpr is a temporal row's position on the timeline whatever column its
// binding chose: a `temporal(point: dueAt)` kind keeps its slot in due_at and
// leaves `at` null, so the two never both hold a value.
const slotExpr = `COALESCE(at, due_at)`

func (ds *dataset) Window(ctx context.Context, q substrate.WindowQuery) (*substrate.WindowPage, error) {
	if !q.From.Before(q.To) {
		return nil, fmt.Errorf("%w: the window is empty: from %s is not before to %s",
			substrate.ErrValidation, q.From.Format(time.RFC3339), q.To.Format(time.RFC3339))
	}
	first := q.First
	if first <= 0 {
		first = defaultPageSize
	}
	if first > maxPageSize {
		first = maxPageSize
	}
	tx, err := ds.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// The base filter is the caller's minus the `at` bound: the rows take the
	// bound on their own slot column below, the series must not, because a
	// series anchored years ago still produces occurrences in this window.
	base := q.Filter
	base.Properties = make(map[string]substrate.Cond, len(q.Filter.Properties))
	for name, c := range q.Filter.Properties {
		if name != substrate.PropAt {
			base.Properties[name] = c
		}
	}
	// One builder per query: a builder numbers its arguments as it renders,
	// and a query handed arguments it never references is a Postgres error.
	rb := &builder{overRecords: true}
	types, err := ds.buildFilter(ctx, tx, rb, base)
	if err != nil {
		return nil, err
	}
	if err := planWithValues(ctx, tx, rb); err != nil {
		return nil, err
	}
	temporal, atKinds, dueKinds, err := ds.temporalKinds(types)
	if err != nil {
		return nil, err
	}
	expand, err := ds.expandProperties(temporal, q.Expand)
	if err != nil {
		return nil, err
	}

	page := &substrate.WindowPage{
		Rows: []*substrate.Record{}, Series: []*substrate.Record{}, Overrides: []*substrate.Record{},
		Generation: ds.historyGeneration(),
	}
	var head sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT `+changelogHeadOrNullSQL).Scan(&head); err != nil {
		return nil, err
	}
	page.Head = head.Int64

	// Only a kind that binds the recurring trait can hold a series; a temporal
	// kind with a property that merely shares a name is not one, and its rows
	// stay rows.
	var seriesKinds []string
	for _, t := range temporal {
		if t.Implements(vocabulary.TraitRecurringCore) {
			seriesKinds = append(seriesKinds, t.Identity)
		}
	}

	// --- the rows: plain events and overrides in the window, after the key.
	rb.add(windowBound(rb, atKinds, dueKinds, q.From, q.To))
	if q.Count {
		if len(seriesKinds) > 0 {
			return nil, window.QueryError("count is not supported on a window read that includes recurring kinds: computed occurrences cannot be counted as stored rows")
		}
		// Count before windowSeek so every cursor sees the whole window.
		n, err := countSQL(ctx, tx, rb)
		if err != nil {
			return nil, err
		}
		page.Count = &n
	}
	if len(seriesKinds) > 0 {
		rb.add(`NOT (kind = ANY(` + rb.textArray(seriesKinds) + `) AND ` + seriesPredicate + `)`)
	}
	// Kinds of one slot column order by it, which records_kind_at_idx is in:
	// the page is then read from the window's end instead of sorted out of
	// every row in it. The bound above admits no null.
	slot := slotExpr
	switch {
	case len(dueKinds) == 0:
		slot = "at"
	case len(atKinds) == 0:
		slot = "due_at"
	}
	if q.After != nil {
		rb.add(windowSeek(rb, slot, q.After, q.Desc))
	}
	order := renderOrder([]orderTerm{{expr: slot, desc: q.Desc, bounded: true}, {expr: "kind", desc: q.Desc}, {expr: "id", desc: q.Desc}})
	rowsSQL := `SELECT ` + recordCols + ` FROM records WHERE ` + strings.Join(rb.where, " AND ") +
		` ORDER BY ` + order + ` LIMIT ` + rb.arg(first+1)
	got, err := ds.scanRows(ctx, tx, rowsSQL, rb.args)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: window rows: %w", err)
	}
	if len(got) > first {
		page.More = true
		got = got[:first]
	}
	hydrated, err := ds.hydrateRows(ctx, tx, got, q.WithAnnotations)
	if err != nil {
		return nil, err
	}
	page.Rows = append(page.Rows, hydrated...)

	// --- the series: every candidate, whole.
	if len(seriesKinds) > 0 {
		sb := &builder{overRecords: true}
		if _, err := ds.buildFilter(ctx, tx, sb, base); err != nil {
			return nil, err
		}
		sb.add(`kind = ANY(` + sb.textArray(seriesKinds) + `)`)
		sb.add(seriesPredicate)
		seriesSQL := `SELECT ` + recordCols + ` FROM records WHERE ` + strings.Join(sb.where, " AND ") +
			` ORDER BY kind, id LIMIT ` + sb.arg(substrate.WindowSeriesBudget+1)
		rows, err := ds.scanRows(ctx, tx, seriesSQL, sb.args)
		if err != nil {
			return nil, fmt.Errorf("substrate/engine: window series: %w", err)
		}
		if len(rows) > substrate.WindowSeriesBudget {
			return nil, fmt.Errorf("%w: more than %d series match this window read; narrow the filter",
				substrate.ErrValidation, substrate.WindowSeriesBudget)
		}
		series, err := ds.hydrateRows(ctx, tx, rows, false)
		if err != nil {
			return nil, err
		}
		page.Series = append(page.Series, series...)
	}

	// --- the overrides: whatever their kind and wherever their own `at`
	// went, a row whose recurrenceOf names one of the series and whose
	// originalAt falls in the window claims that slot. Found through the refs
	// index the way the reverse read is, restricted to kinds that bind the
	// override trait. The series are named per kind, as plain dst_kind and
	// dst columns, so the read seeks refs_dst_idx: a spelled path
	// (`dst_kind || '/' || dst`) is an expression no index holds, and `||` is
	// not leakproof.
	if len(page.Series) > 0 {
		var overrideKinds []string
		for _, t := range ds.registry().Implementing(vocabulary.TraitOverrideCore) {
			overrideKinds = append(overrideKinds, t.Identity)
		}
		if len(overrideKinds) > 0 {
			byKind := map[string][]string{}
			for _, s := range page.Series {
				byKind[s.Kind] = append(byKind[s.Kind], s.ID)
			}
			targets := make([]refTarget, 0, len(byKind))
			for _, kind := range sortedKeys(byKind) {
				targets = append(targets, refTarget{kind: kind, ids: byKind[kind]})
			}
			ob := &builder{}
			ob.add(`deleted_at IS NULL`)
			ob.add(`kind = ANY(` + ob.textArray(overrideKinds) + `)`)
			ob.add(`(kind, id) IN (SELECT r.src_kind, r.src FROM refs r WHERE ` +
				referencingWhere(ob, targets, vocabulary.PropRecurrenceOf) + `)`)
			originalAt := `(props->>` + sqlLiteral(vocabulary.PropOriginalAt) + `)::timestamptz`
			ob.add(originalAt + ` >= ` + ob.arg(q.From))
			ob.add(originalAt + ` < ` + ob.arg(q.To))
			overridesSQL := `SELECT ` + recordCols + ` FROM records WHERE ` + strings.Join(ob.where, " AND ") +
				` ORDER BY kind, id`
			rows, err := ds.scanRows(ctx, tx, overridesSQL, ob.args)
			if err != nil {
				return nil, fmt.Errorf("substrate/engine: window overrides: %w", err)
			}
			overrides, err := ds.hydrateRows(ctx, tx, rows, false)
			if err != nil {
				return nil, err
			}
			page.Overrides = append(page.Overrides, overrides...)
		}
	}

	if len(expand) > 0 && len(page.Rows) > 0 {
		if page.Included, err = ds.expandReferents(ctx, tx, expand, page.Rows); err != nil {
			return nil, err
		}
	}
	return page, nil
}

// temporalKinds narrows the filter's kinds to the ones that bind temporal
// (every implementor when the filter named none), and splits them by the
// column their slot occupies. A window over kinds none of which sits on the
// timeline is a validation error, not an empty page that looked complete.
func (ds *dataset) temporalKinds(types []*vocabulary.Kind) (temporal []*vocabulary.Kind, atKinds, dueKinds []string, err error) {
	if len(types) == 0 {
		types = ds.registry().Implementing(vocabulary.TraitTemporalCore)
	}
	for _, t := range types {
		col := slotColumnOf(t)
		switch col {
		case "at":
			atKinds = append(atKinds, t.Identity)
		case "due_at":
			dueKinds = append(dueKinds, t.Identity)
		default:
			continue
		}
		temporal = append(temporal, t)
	}
	if len(temporal) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: a window read needs kinds that bind temporal; none of the kinds in play does",
			substrate.ErrValidation)
	}
	return temporal, atKinds, dueKinds, nil
}

// slotColumnOf reads the row column a kind's temporal slot occupies, or ""
// when the kind binds no temporal trait.
func slotColumnOf(t *vocabulary.Kind) string {
	for _, b := range t.Traits {
		if b.Identity != vocabulary.TraitTemporalCore {
			continue
		}
		switch b.Columns[substrate.PropAt] {
		case substrate.PropDueAt:
			return "due_at"
		default:
			return "at"
		}
	}
	return ""
}

// windowBound renders the half-open [from, to) bound over each kind's own slot
// column, so the two indexes (records_at_idx, records_due_at_idx) each serve
// their half instead of a COALESCE nothing indexes.
func windowBound(b *builder, atKinds, dueKinds []string, from, to any) string {
	var arms []string
	for _, half := range []struct {
		slot  string
		kinds []string
	}{{"at", atKinds}, {"due_at", dueKinds}} {
		if len(half.kinds) == 0 {
			continue
		}
		// One kind is an equality: a generic plan cannot tell that an array
		// holds one, and then does not trust the index's order.
		of := `kind = `
		if len(half.kinds) == 1 {
			of += b.arg(half.kinds[0])
		} else {
			of += `ANY(` + b.textArray(half.kinds) + `)`
		}
		arms = append(arms, `(`+of+` AND `+half.slot+` >= `+b.arg(from)+` AND `+half.slot+` < `+b.arg(to)+`)`)
	}
	return `(` + strings.Join(arms, " OR ") + `)`
}

// windowSeek is the keyset continuation past one (slot, kind, id): strictly
// after it in the walk's direction, so a page never repeats or skips a row.
func windowSeek(b *builder, slot string, k *substrate.WindowKey, desc bool) string {
	gt := ">"
	if desc {
		gt = "<"
	}
	at, kind, id := b.arg(k.At), b.arg(k.Kind), b.arg(k.ID)
	return `(` + slot + ` ` + gt + `= ` + at + ` AND (` + slot + ` ` + gt + ` ` + at +
		` OR kind ` + gt + ` ` + kind +
		` OR (kind = ` + kind + ` AND id ` + gt + ` ` + id + `)))`
}

// scanRows runs one recordCols projection and drains it fully before the
// caller hydrates: hydrate issues its own reads on the same snapshot
// connection, and a second query while a cursor is open is "conn busy".
func (ds *dataset) scanRows(ctx context.Context, x dbx, sqlText string, args []any) ([]*erow, error) {
	rows, err := x.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*erow
	for rows.Next() {
		var es recordScan
		if err := rows.Scan(es.dests()...); err != nil {
			return nil, err
		}
		out = append(out, es.finish())
	}
	return out, rows.Err()
}
