package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/geoah/substrate/internal/vocabulary"
)

// THE REFS INDEX.
//
// A reference is a VALUE in the source record's own properties, and the `refs`
// table is the reverse projection of those values: which record points at
// which, from which site. It is derived storage, exactly as `records` is
// derived from the changelog — `deriveRefs` computes a record's whole row set
// from (folded properties, kind declaration) and `syncRefs` makes the stored
// rows equal that set. Nothing else writes the table.
//
// That is why there is no fold effect for it. A record's properties are in the
// delta the changelog carries; the index is a pure function of them, so a
// replay that reproduces the properties reproduces the index, and an effect
// describing the rows would be a second statement of the same fact, free to
// disagree with the first.
//
// ADDRESSING. See 0001_init for the column contract. `property` is the
// kind's own top-level name, `path` the value address below it (dots joining
// object field names, list indices and keyed-map keys), `ord` the index inside
// a repeated reference. A single top-level reference is (name, "", 0).
//
// A SEGMENT IS ESCAPED BEFORE IT IS JOINED. A keyed map's keys are free text,
// so a key holding a dot would otherwise spell the same address as a nesting
// that has that dot as its separator: key "a.b" holding field "c" and key "a"
// holding a nested "b.c" both flatten to "a.b.c", one row overwrites the other
// in the primary key, and a reverse read reports the wrong site. joinRefPath
// escapes each segment JSON-Pointer style ("~" -> "~0", "." -> "~1") so the
// separator cannot appear inside a segment.
//
// NOTHING DECODES IT. The path is an OPAQUE ADDRESS: the referencing read
// serves it as stored in a page's `matches`, and no caller splits it back
// into segments. Adding a decoder would
// create a second spelling of the address that has to agree with this one.

// refRow is one derived reference: where it sits in the source record, what it
// points at, and the link data written beside it.
type refRow struct {
	Property string
	Path     string
	Ord      int
	Dst      eref
	// Props is the reference's declared link data (`properties:` on the
	// declaration), nil where it declares none.
	Props map[string]any
}

// key addresses the row inside its source record — the primary key's tail, and
// what a re-derive replaces.
func (r refRow) key() [3]string { return [3]string{r.Property, r.Path, strconv.Itoa(r.Ord)} }

// deriveRefs is the one function from a record's stored state to its rows in
// the refs index. PURE: no registry lookups beyond the declaration it is
// handed, no database, no clock. The live write path and the rebuild both call
// it, so the index a replay produces is the index the write produced.
//
// A `markdown` value yields a row for each blob its text names (textblobs.go),
// which is the one row here no reference property declares.
//
// It reaches every SITE a reference is declared at, not only a kind's own
// properties: inside an object, inside a repeated object's elements, inside a
// keyed map's values, to the declared depth. A site it did not reach would be
// a pointer no reverse read could see.
//
// A value that is not a well-formed record path yields no row rather than a
// kindless one. Coercion and normalizeReference refuse those at the write, so
// reaching one here means a row predates a declaration change, and the index
// says nothing about it rather than something wrong.
func deriveRefs(ty *vocabulary.Kind, props map[string]any) []refRow {
	if ty == nil {
		return nil
	}
	var out []refRow
	for _, name := range ty.PropOrder {
		p := ty.Props[name]
		if !derivesRefs(p) {
			continue
		}
		out = appendRefRows(out, name, nil, p, props[name])
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].key(), out[j].key()
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		if a[1] != b[1] {
			return a[1] < b[1]
		}
		return out[i].Ord < out[j].Ord
	})
	return out
}

// appendRefRows walks ONE declared site's value in its declared container. The
// `path` accumulator is the value address below the top-level property, which
// is why a list index and a map key are segments of it: two elements of a
// repeated object each hold their own copy of the same declared field, and an
// address that could not tell them apart would collide in the primary key.
func appendRefRows(out []refRow, property string, path []string, p *vocabulary.Property, v any) []refRow {
	if v == nil {
		return out
	}
	switch {
	case p.Keyed:
		m, ok := v.(map[string]any)
		if !ok {
			return out
		}
		for _, key := range sortedKeys(m) {
			out = appendRefValue(out, property, append(path, key), p, m[key], 0)
		}
		return out
	case p.Repeated:
		list, ok := v.([]any)
		if !ok {
			return out
		}
		for i, item := range list {
			// A repeated REFERENCE addresses its elements by `ord`; a repeated
			// OBJECT addresses them by a path segment, because the references
			// are inside the elements and each element holds a whole site set.
			if p.Datatype == vocabulary.DatatypeReference {
				out = appendRefValue(out, property, path, p, item, i)
				continue
			}
			out = appendRefValue(out, property, append(path, strconv.Itoa(i)), p, item, 0)
		}
		return out
	}
	return appendRefValue(out, property, path, p, v, 0)
}

// appendRefValue handles ONE value: the reference itself, the text that may
// name blobs, or an object whose declared fields are walked in turn.
func appendRefValue(out []refRow, property string, path []string, p *vocabulary.Property, v any, ord int) []refRow {
	if v == nil {
		return out
	}
	if p.Datatype == vocabulary.DatatypeReference {
		dst, props, ok := splitReferenceValue(v)
		if !ok {
			return out
		}
		return append(out, refRow{
			Property: property, Path: joinRefPath(path), Ord: ord,
			Dst: dst, Props: props,
		})
	}
	if p.Datatype == vocabulary.DatatypeMarkdown {
		// The blobs the text names (textblobs.go), one row each at the
		// value's own address.
		text, _ := v.(string)
		for i, digest := range textBlobs(text) {
			out = append(out, refRow{
				Property: property, Path: joinRefPath(path), Ord: i,
				Dst: eref{Kind: kindBlob, ID: digest},
			})
		}
		return out
	}
	m, ok := v.(map[string]any)
	if !ok {
		return out
	}
	for _, fname := range sortedKeys(m) {
		f, declared := p.Fields[fname]
		if !declared || !derivesRefs(f) {
			continue
		}
		out = appendRefRows(out, property, append(path, fname), f, m[fname])
	}
	return out
}

// joinRefPath is the ONE place path segments become the `path` column, and the
// one place the escape is applied: "~" -> "~0" first, then "." -> "~1", so the
// pair decodes unambiguously even though nothing decodes it. Escaping every
// segment kind (field name, list index, map key) rather than only the free-text
// one keeps one rule to state and one to hold.
func joinRefPath(segments []string) string {
	if len(segments) == 0 {
		return ""
	}
	out := make([]string, len(segments))
	for i, s := range segments {
		out[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), ".", "~1")
	}
	return strings.Join(out, ".")
}

// referenceValueOf renders a record path as THE stored reference value: the
// object holding it under `ref` (decision 0044). Every SQL containment probe
// against a reference property is built from this, so a probe cannot drift from
// what the writer stores.
//
// CONTAINMENT STILL MATCHES A REFERENCE CARRYING LINK DATA, because jsonb
// containment descends: `{"thread": {"ref": "p", "role": "x"}}` contains
// `{"thread": {"ref": "p"}}`. So the probe names the pointer and ignores
// whatever else rides beside it, which is what these reads mean.
func referenceValueOf(path string) map[string]any {
	return map[string]any{vocabulary.ReferenceValueKey: path}
}

// referencePathSQL is the SQL that reads a reference property's path out of a
// props column, in EITHER shape: the `ref` key of the stored object, falling
// back to the column's own text for a row written before the one-shape rule.
// The reader rule (splitReferenceValue) holds in SQL exactly as it holds in Go.
//
// `property` is an identifier from this package, never caller input; it is
// rendered through sqlLiteral so a name with a quote in it could not close the
// string.
func referencePathSQL(column, property string) string {
	lit := sqlLiteral(property)
	return fmt.Sprintf("coalesce(%s->%s->>%s, %s->>%s)",
		column, lit, sqlLiteral(vocabulary.ReferenceValueKey), column, lit)
}

// refsAtSiteSQL renders "the records row `alias` holds, at its own top-level
// reference `property`, a pointer at one of targets" as an EXISTS over the
// refs index. Row level security runs a clause it cannot prove leakproof only
// on the rows its policy admits, and jsonb containment, `->` and `->>` are not
// leakproof, so a probe of `props` for a pointer reads every row of the kind.
// The refs columns are plain text, equality on them is leakproof, and
// refs_dst_idx leads with the target.
//
// The site is the one deriveRefs gives a top-level reference: path "", and
// ord 0 when the declaration is single (scalar). A repeated reference derives
// one row per item at ord i, so it leaves ord free. srcKinds, when given,
// holds the arm to the kinds declaring `property` in the shape asked about,
// because a kind declaring the same name in the other shape derives rows at
// the same (property, path).
//
// The caller owns the refsPending check: until a re-derivation the
// declaration owes has run, the refs rows may follow the previous declaration
// and only the row's properties say where it points.
func refsAtSiteSQL(b *builder, alias string, srcKinds []string, property string, scalar bool, targets []refTarget) string {
	var sb strings.Builder
	sb.WriteString(`EXISTS (SELECT 1 FROM refs r WHERE r.src_kind = ` + alias + `.kind AND r.src = ` + alias + `.id`)
	if len(srcKinds) > 0 {
		sb.WriteString(` AND r.src_kind = ANY(` + b.textArray(srcKinds) + `)`)
	}
	sb.WriteString(` AND r.path = ''`)
	if scalar {
		sb.WriteString(` AND r.ord = 0`)
	}
	sb.WriteString(` AND ` + referencingWhere(b, targets, property) + `)`)
	return sb.String()
}

// splitReferenceValue reads a stored reference value in EITHER shape: the flat
// path a declaration without link data stores, or the `{ref, <props>...}`
// object a declaration with `properties:` stores. It is the one reader of the
// two shapes, so nothing else has to know which a declaration carries.
//
// THE RULE, for every reader in the tree: a WRITER stores the shape the
// declaration in force at that moment says, and a READER never consults the
// declaration to parse a value. Adding `properties:` to a live reference leaves
// every existing row a flat string and dropping it leaves every existing row an
// object, so a reader that picked its parse from the current declaration would
// go blind to exactly the rows the change did not rewrite — silently, as a null
// or a filter that stops matching. Read both shapes, always. The query filter
// (query.go referenceValue) and the expand loader (expand.go
// referencePathsOf) are held to this the same way.
func splitReferenceValue(v any) (eref, map[string]any, bool) {
	switch t := v.(type) {
	case string:
		kind, id, ok := vocabulary.SplitRecordPath(t)
		if !ok {
			return eref{}, nil, false
		}
		return eref{Kind: kind, ID: id}, nil, true
	case map[string]any:
		path, _ := t[vocabulary.ReferenceValueKey].(string)
		kind, id, ok := vocabulary.SplitRecordPath(path)
		if !ok {
			return eref{}, nil, false
		}
		var props map[string]any
		for _, k := range sortedKeys(t) {
			if k == vocabulary.ReferenceValueKey {
				continue
			}
			if props == nil {
				props = map[string]any{}
			}
			props[k] = t[k]
		}
		return eref{Kind: kind, ID: id}, props, true
	}
	return eref{}, nil, false
}

// referencePathOf reads a stored reference value as the referent's record path,
// whichever shape it carries. "" when the value is not a reference.
func referencePathOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		s, _ := t[vocabulary.ReferenceValueKey].(string)
		return s
	}
	return ""
}

// syncRefs makes the stored index equal what the record's properties now say.
// The write holds the record lock, so a background re-derivation cannot
// change its refs between reading the index and writing the difference.
//
// A ROW CARRIES NO TIMESTAMP. A clock is not a function of the row's own
// durable state: a live re-projection would stamp a re-derived row with the
// apply's clock and a rebuild would stamp the same row with the replayed
// entry's, so one changelog would fold to two different tables. Every column
// here is a function of (folded properties, declaration) alone, which is what
// lets a rebuild reproduce the table exactly.
func (t *txn) syncRefs(ref eref, ty *vocabulary.Kind, props map[string]any) error {
	// A bulk run derives its records' refs with syncRefsOfRows (bulkwrite.go).
	if t.queueRefs(ref, ty, props) {
		return nil
	}
	want := deriveRefs(ty, props)
	if !t.replaying && len(want) != 0 {
		before, err := t.storedRefRows(ref)
		if err != nil {
			return fmt.Errorf("substrate/engine: read refs of %s %s: %w", ref.Kind, ref.ID, err)
		}
		return t.syncRefsFrom(ref, before, want)
	}
	if _, err := t.exec(`DELETE FROM refs WHERE src_kind = $1 AND src = $2`, ref.Kind, ref.ID); err != nil {
		return fmt.Errorf("substrate/engine: refs of %s %s: %w", ref.Kind, ref.ID, err)
	}
	return t.insertRefRows(ref, want)
}

// A live write may overtake an upgrade's background re-derivation. The
// stored index can still reflect the previous declaration, so deriving it
// from the previous values under today's declaration could miss a repair.
func (t *txn) storedRefRows(ref eref) ([]refRow, error) {
	rows, err := t.query(`
		SELECT property, path, ord, dst_kind, dst, props FROM refs
		WHERE src_kind = $1 AND src = $2`, ref.Kind, ref.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []refRow
	for rows.Next() {
		var r refRow
		var raw []byte
		if err := rows.Scan(&r.Property, &r.Path, &r.Ord, &r.Dst.Kind, &r.Dst.ID, &raw); err != nil {
			return nil, err
		}
		if r.Props, err = decodeNumberPreserving(raw); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// refColumns are refs rows of one source kind as the columns of one INSERT.
type refColumns struct {
	src, property, path, dstKind, dst, props []string
	ord                                      []int64
}

func (c *refColumns) add(src string, r refRow) error {
	raw, err := json.Marshal(nonNilMap(r.Props))
	if err != nil {
		return err
	}
	c.src, c.property, c.path, c.ord = append(c.src, src), append(c.property, r.Property), append(c.path, r.Path), append(c.ord, int64(r.Ord))
	c.dstKind, c.dst, c.props = append(c.dstKind, r.Dst.Kind), append(c.dst, r.Dst.ID), append(c.props, string(raw))
	return nil
}

func (t *txn) insertRefColumns(kind string, c *refColumns) error {
	if len(c.src) == 0 {
		return nil
	}
	for i, kind := range c.dstKind {
		t.reads.forgetSubjects(eref{Kind: kind, ID: c.dst[i]})
	}
	_, err := t.exec(`
		INSERT INTO refs (src_kind, src, property, path, ord, dst_kind, dst, props)
		SELECT $1, u.src, u.property, u.path, u.ord::integer, u.dst_kind, u.dst, u.props::jsonb
		FROM unnest($2::text[], $3::text[], $4::text[], $5::bigint[], $6::text[], $7::text[], $8::text[])
		     AS u(src, property, path, ord, dst_kind, dst, props)`,
		kind, c.src, c.property, c.path, c.ord, c.dstKind, c.dst, c.props)
	return err
}

// insertRefRows writes refs rows of ref, in one statement.
func (t *txn) insertRefRows(ref eref, rows []refRow) error {
	var c refColumns
	for _, r := range rows {
		if err := c.add(ref.ID, r); err != nil {
			return err
		}
	}
	if err := t.insertRefColumns(ref.Kind, &c); err != nil {
		return fmt.Errorf("substrate/engine: refs of %s %s: %w", ref.Kind, ref.ID, err)
	}
	return nil
}

// syncRefsFrom leaves unchanged rows and both of their index entries alone.
// A replay holds the declarations still from its first line to its last
// (repodir.go refold), so it can derive before without a read. A live write
// uses the stored rows.
func (t *txn) syncRefsFrom(ref eref, before, want []refRow) error {
	was := make(map[[3]string]refRow, len(before))
	for _, r := range before {
		was[r.key()] = r
	}
	var add []refRow
	for _, r := range want {
		k := r.key()
		b, held := was[k]
		if held && sameRefRow(b, r) {
			delete(was, k)
			continue
		}
		add = append(add, r)
	}
	// A shrinking list can lose many rows at once. Keep that one DELETE
	// even if another reference on the record stays.
	if len(was) > 0 {
		var properties, paths []string
		var ords []int64
		for _, r := range was {
			properties = append(properties, r.Property)
			paths = append(paths, r.Path)
			ords = append(ords, int64(r.Ord))
		}
		if _, err := t.exec(`
			DELETE FROM refs WHERE src_kind = $1 AND src = $2
			AND (property, path, ord) IN (
				SELECT * FROM unnest($3::text[], $4::text[], $5::bigint[])
			)`, ref.Kind, ref.ID, properties, paths, ords); err != nil {
			return fmt.Errorf("substrate/engine: refs of %s %s: %w", ref.Kind, ref.ID, err)
		}
	}
	return t.insertRefRows(ref, add)
}

// sameRefRow reports whether two rows at one key are the same row.
func sameRefRow(a, b refRow) bool {
	if a.Dst != b.Dst {
		return false
	}
	x, err := json.Marshal(nonNilMap(a.Props))
	if err != nil {
		return false
	}
	y, err := json.Marshal(nonNilMap(b.Props))
	return err == nil && string(x) == string(y)
}

// syncRefsOfRows is syncRefs for a page of rows of one kind, in two
// statements: one DELETE of every row's refs rows and one INSERT of what
// they derive. The pass behind the open re-derives a kind of many rows this
// way (reprojection.go reprojectRows), because a statement per row is what
// made the boot upgrade's inline re-derivation take minutes; a row's own
// write still re-derives itself alone. ty may be nil for a kind the registry
// no longer declares: its rows derive nothing, and their stale rows go.
func (t *txn) syncRefsOfRows(kind string, ty *vocabulary.Kind, rows []*erow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]string, 0, len(rows))
	var c refColumns
	for _, row := range rows {
		ids = append(ids, row.ID)
		for _, r := range deriveRefs(ty, row.Props) {
			if err := c.add(row.ID, r); err != nil {
				return err
			}
		}
	}
	if _, err := t.exec(`DELETE FROM refs WHERE src_kind = $1 AND src = ANY($2::text[])`, kind, ids); err != nil {
		return fmt.Errorf("substrate/engine: refs of %d rows of %s: %w", len(rows), kind, err)
	}
	if err := t.insertRefColumns(kind, &c); err != nil {
		return fmt.Errorf("substrate/engine: refs of %d rows of %s: %w", len(rows), kind, err)
	}
	return nil
}

// syncRefsOf re-derives one record's rows from what is STORED, resolving the
// kind itself. The door for every caller that changed a record without holding
// its coerced property map: the vocabulary projection, and the rebuild.
func (t *txn) syncRefsOf(ref eref) error {
	row, err := t.loadRow(ref, false)
	if err != nil || row == nil {
		return err
	}
	// A kind this binary no longer declares has no sites to walk, so its rows
	// go rather than being left as a projection of a declaration nothing reads.
	// `writeReg` is what makes this correct DURING a vocabulary apply: the
	// candidate declarations are what the committed rows must project against,
	// and the live registry does not hold them until the publish. The parked
	// set behind them is the one the fold derives under (fold.go foldView),
	// which during an apply is the one it publishes (writeParked).
	ty, _ := t.derivationView().ByIdentity(row.Kind)
	return t.syncRefs(ref, ty, row.Props)
}

// declarations is the registry this transaction's writes are held to: the
// candidate closure while a vocabulary apply is in flight, the live registry
// otherwise. Every registry read inside a transaction goes through it, so a
// batch's own writes (its projection, its reprojected refs, a closure's data
// documents) resolve, map and admit against the declarations the batch is
// about to publish rather than the ones it is replacing. Two readers stand
// apart: projectionKind (vocabularywrite.go) asks the live registry on purpose
// for a kind the batch leaves alone, and inTx resolves the actor's tier before
// any candidate is set, so the apply re-resolves it (txn.actorTier).
func (t *txn) declarations() *vocabulary.Registry {
	if t.writeReg != nil {
		return t.writeReg
	}
	return t.ds.registry()
}

// resolveType resolves a kind reference against the transaction's
// declarations.
func (t *txn) resolveType(name string) (*vocabulary.Kind, error) {
	return resolveKindIn(t.declarations(), name)
}

// syncRefsOfKind re-derives every record of one kind. Its caller is the
// vocabulary write path: a declaration that adds, drops or re-points a
// reference changes what the same stored properties project to, and an index
// left alone would answer for a declaration that is gone.
func (t *txn) syncRefsOfKind(ident string) error {
	rows, err := t.query(`SELECT id FROM records WHERE kind = $1 ORDER BY id`, ident)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	// One row at a time, so the walk says where it is: a kind of many rows
	// takes minutes here, and the registry-dependency lock the caller holds
	// has every write on the repository waiting.
	prog := t.ds.svc.progress("re-deriving the refs index of one kind",
		"repository", logSafeID(t.ds.scope.Repository), "kind", ident, "total", len(ids))
	for i, id := range ids {
		if err := t.syncRefsOf(eref{Kind: ident, ID: id}); err != nil {
			return err
		}
		prog.report("rows", i+1)
	}
	return nil
}

// idsOf is the canonical id plus every id this record used to live under — the
// txn-scoped twin of the dataset reader. A reference value keeps whatever id was
// written, so a reverse lookup that asked only for the canonical one would miss
// every pointer older than a merge.
func (t *txn) idsOf(ref eref) ([]string, error) {
	ids, err := t.idsOfAll(ref.Kind, []string{ref.ID})
	return ids[ref.ID], err
}

// idsOfAll is idsOf for many records of one kind, by canonical id.
func (t *txn) idsOfAll(kind string, canonical []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range canonical {
		out[id] = []string{id}
	}
	rows, err := t.query(`SELECT record_id, former_id FROM former_ids WHERE record_kind = $1 AND record_id = ANY($2::text[]) ORDER BY former_id`,
		kind, canonical)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, former string
		if err := rows.Scan(&id, &former); err != nil {
			return nil, err
		}
		out[id] = append(out[id], former)
	}
	return out, rows.Err()
}
