package substrate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/geoah/substrate/internal/strictjson"
)

// Cond is one property/state/label predicate. Exactly the operators the
// schema declares for the property's type are legal; others error.
type Cond struct {
	Eq       any    `json:"eq,omitempty"`
	In       []any  `json:"in,omitempty"`
	Prefix   string `json:"prefix,omitempty"`
	Gt       any    `json:"gt,omitempty"`
	Gte      any    `json:"gte,omitempty"`
	Lt       any    `json:"lt,omitempty"`
	Lte      any    `json:"lte,omitempty"`
	Contains any    `json:"contains,omitempty"`
	Exists   *bool  `json:"exists,omitempty"`
	// Match is a full-text match over ONE text property's value, in the search
	// query grammar (words, "phrases", -exclusions, OR, and a trailing * for a
	// word prefix). Only string-family and prose properties, the title, the
	// body and labels take it: a number, an instant, a boolean or a pointer
	// has no words to match. Unlike Filter.Search it reads the value itself,
	// not the record's search index, so it is exact to the property and is
	// not index-backed.
	Match string `json:"match,omitempty"`
}

// FilterMe is the value a condition on a reference to an actor may name for
// the person the request acts for (decision record 0313): `readBy: {eq: "me"}`
// lists the caller's own thread marks, whoever else has read the threads.
const FilterMe = "me"

// Filter is the grammar of the one generic records query. Filterable ≡
// indexed ≡ declared. State properties filter through Properties like every
// other property: there is no separate `states` arm.
type Filter struct {
	// Search narrows to the records whose search index matches a query in the
	// search grammar (the same one `q` ranks by): every indexed text of the
	// record at once, index-backed. It is a PREDICATE, so it composes with
	// every other arm, the ordering and the keyset cursor: the list stays in
	// the caller's order and says nothing about rank, which is `q`'s job.
	Search string   `json:"search,omitempty"`
	Kinds  []string `json:"kinds,omitempty"`
	// Implements narrows to a trait or machine interface, cross-authority. It
	// INTERSECTS with Kinds rather than unioning: every filter arm narrows, so
	// a list that names its kinds never answers with a row of another. Alone,
	// it means every implementor.
	Implements string `json:"implements,omitempty"`
	// Purposes narrows to the kinds declaring one of these purposes:
	// `primary`, `supporting` or `internal`, an undeclared purpose reading as
	// primary (decision records 0133 and 0136). Like Implements it INTERSECTS
	// with Kinds; alone it means every kind of those purposes. It is resolved
	// against the registry when the read runs.
	Purposes   []string        `json:"purposes,omitempty"`
	IDs        []string        `json:"ids,omitempty"`
	Properties map[string]Cond `json:"properties,omitempty"`
	Labels     map[string]Cond `json:"labels,omitempty"`
	// Deleted: nil = only live records (the default), true = only
	// tombstoned, false = only live.
	Deleted *bool `json:"deleted,omitempty"`
	// Orphaned narrows to the mapping targets the engine has MARKED: a record
	// of a kind some recordmapping targets, with no live source of its own
	// left and nothing on it pinned — the husk a
	// deleted or re-seeded source leaves behind. nil is every record, true
	// only the marked ones, false only the unmarked. It is a derived reading
	// of the present, so a re-linked record leaves the set on its next write
	// (docs/projection.md, decision 0092).
	Orphaned *bool `json:"orphaned,omitempty"`
	// Ambiguous narrows to the mapping SOURCES the engine has marked: a
	// record whose subject slot a mapping left unset because its probe found
	// several candidates and the mapping's `onAmbiguous` is `park`. nil is
	// every record, true only the marked ones, false only the unmarked. The
	// mark is a reading taken at the source's last write, so it clears on the
	// write that links it (docs/projection.md, decision 0103).
	Ambiguous *bool `json:"ambiguous,omitempty"`
	// Referencing narrows to the records holding a reference AT one record,
	// or at any of several: the reverse read, as a predicate over the refs
	// index rather than a sub-resource of its own. Each target is matched by
	// its canonical id and every former id, so a pointer written before a
	// merge still counts.
	Referencing *Referencing `json:"referencing,omitempty"`
	// ReferencedBy narrows to the records a record of one other kind points
	// at, or to the records none does: `referencing` the other way round
	// (decision record 0322). A list alone takes it: the ranked read, the
	// tail, the window read and the aggregate refuse it by name.
	ReferencedBy *ReferencedBy `json:"referencedBy,omitempty"`
}

// ReferencedBy names the records that point: the live records of Kind whose
// single reference Property holds the listed record, and that meet every
// condition in Properties, which are conditions on the pointing record in
// the grammar Filter.Properties takes (`me` included). Exists nil or true
// keeps a record at least one of them points at; false keeps a record none
// points at. A pointer written under an id the record had before a merge
// counts, as it does for Referencing.
//
// It is how a list is narrowed by a fact kept on another record about each
// row: a person's own mark of a thread says whether they archived it, so
// "the threads I have not archived" is the threads no mark of mine with
// `archived: true` points at.
type ReferencedBy struct {
	Kind       string          `json:"kind"`
	Property   string          `json:"property"`
	Properties map[string]Cond `json:"properties,omitempty"`
	Exists     *bool           `json:"exists,omitempty"`
}

// MaxReferencingTargets bounds Referencing.Refs. Each target costs a
// former-id lookup and widens the refs predicate, so a longer list is
// refused rather than served slowly.
const MaxReferencingTargets = 256

// Referencing names the targets of a reverse read. Ref is one target's
// record path, "<kind>/<id>"; Refs is several, matched as an OR, so one read
// answers for every record pointing at any of them and a record pointing at
// two comes back once. Exactly one of the two is set. Property, when set,
// narrows to one reference property of the pointing records.
type Referencing struct {
	Ref      string   `json:"ref,omitempty"`
	Refs     []string `json:"refs,omitempty"`
	Property string   `json:"property,omitempty"`
}

// Targets returns the record paths the reverse read names: Ref alone, or Refs
// as given. Both set, neither set, or more Refs than MaxReferencingTargets is
// a validation error, the same answer on every door that takes a filter. A
// Refs that is present but empty counts as set: `{"ref": x, "refs": []}` is
// two spellings at once, not the single form. An empty Ref is the string's
// zero value and reads as absent, as every omitempty field of the filter does.
func (r *Referencing) Targets() ([]string, error) {
	switch {
	case r.Ref != "" && r.Refs != nil:
		return nil, fmt.Errorf("%w: referencing: set ref or refs, not both", ErrValidation)
	case r.Ref != "":
		return []string{r.Ref}, nil
	case len(r.Refs) == 0:
		return nil, fmt.Errorf(`%w: referencing: name a target, ref "<kind>/<id>" or refs, a list of them`, ErrValidation)
	case len(r.Refs) > MaxReferencingTargets:
		return nil, fmt.Errorf("%w: referencing.refs names %d targets; the cap is %d",
			ErrValidation, len(r.Refs), MaxReferencingTargets)
	}
	return r.Refs, nil
}

// Named are a referencing's targets, each named at at; none for a nil one.
func (r *Referencing) Named(at string) ([]NamedRecord, error) {
	if r == nil {
		return nil, nil
	}
	targets, err := r.Targets()
	if err != nil {
		return nil, err
	}
	out := make([]NamedRecord, len(targets))
	for i, t := range targets {
		out[i] = NamedRecord{Path: t, At: at}
	}
	return out, nil
}

// ReferenceSite is one place a record points at a referencing target: the
// declared property, and the dotted address of a nested site
// ("tools.fields.callable"), empty for a kind's own property.
type ReferenceSite struct {
	Property string `json:"property"`
	Path     string `json:"path,omitempty"`
}

// Order is one sort key; Property may be a declared property, a hot property
// ("at", "endsAt", "dueAt"), or "createdAt"/"updatedAt". One casing rule: the
// snake spellings are errors, and the error names the replacement.
type Order struct {
	Property string `json:"property"`
	Desc     bool   `json:"desc,omitempty"`
}

// ParseOrderBy reads either spelling of a sort order the wire accepts: the
// compact string, a comma-separated list of `property[:asc|desc]`
// ("at:desc,createdAt", a missing direction meaning asc), or the JSON array of
// Order objects, recognized by its leading bracket. It lives here because two
// doors take the same grammar — the records route's `orderBy` query parameter
// and the runner's `list` host call — and a body that sorts the way a URL does
// must not be refused for spelling it the short way.
func ParseOrderBy(raw string) ([]Order, error) {
	if strings.HasPrefix(strings.TrimSpace(raw), "[") {
		var orders []Order
		if err := strictjson.DecodeBytes([]byte(raw), &orders, false); err != nil {
			return nil, errors.New("orderBy: " + err.Error())
		}
		return orders, nil
	}
	var orders []Order
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, dir, _ := strings.Cut(part, ":")
		o := Order{Property: strings.TrimSpace(name)}
		switch strings.ToLower(strings.TrimSpace(dir)) {
		case "", "asc":
		case "desc":
			o.Desc = true
		default:
			return nil, errors.New("orderBy: " + o.Property + ": direction must be asc or desc")
		}
		orders = append(orders, o)
	}
	return orders, nil
}

// Query is the paged list request.
type Query struct {
	Filter  Filter  `json:"filter"`
	OrderBy []Order `json:"orderBy,omitempty"`
	First   int     `json:"first,omitempty"` // default 50, max 500
	After   string  `json:"after,omitempty"` // opaque cursor
	// Offset skips this many rows of the ordered result before the page
	// begins, so a reader that addresses pages by NUMBER can ask for one
	// directly. It is the ALTERNATIVE to After, never its companion: a
	// keyset cursor names a position in the order and an offset names a
	// count of rows to discard, so honoring both would seek and then skip.
	// Set together they are refused.
	//
	// An offset page is a snapshot of one instant and nothing more: a row
	// inserted or deleted under a concurrent writer shifts every later page,
	// so a walk that must see each row exactly once pages with After. It also
	// costs what it skips — the rows before the page are still ordered and
	// discarded — where a keyset seek does not.
	Offset int `json:"offset,omitempty"`
	// WithAnnotations opts heavier data into list responses.
	WithAnnotations bool `json:"withAnnotations,omitempty"`
	// Expand names reference properties whose referents the page carries in
	// Included, one hop. Each must be a declared reference property of a kind
	// the filter admits; a name no admitted kind declares is a validation
	// error, because a silently ignored expansion reads as a dangling graph.
	Expand []string `json:"expand,omitempty"`
	// Count asks for the size of the whole filtered set beside the page, in
	// Page.Count. It counts what the filter admits, not what is left after
	// After or Offset, so every page of one walk answers the same number
	// unless a write lands between them. A window refuses it when any kind in play
	// can contribute computed occurrences.
	Count bool `json:"count,omitempty"`
}

// IdentityOrder says which order the identity columns compare in: a
// record's kind and id, and a repository id. 1 was the database's own
// collation, its locale; 2 is byte order, since migration 0021. Every
// continuation token the server mints whose position compares one of them
// carries this as its version (the records list's, the window read's), and
// a token carrying another is refused as list again (ErrStaleHistory): its
// position was cut in another order, and resumed in this one it would pass
// over rows that now sort before it.
const IdentityOrder = 2

// Page is a page of records plus continuation cursor ("" = exhausted).
// Head is the changelog's highest committed seq at the snapshot this page was
// read from, and Generation the history generation it belongs to: a client
// that Lists then opens `watch?from={head}&generation={generation}` sees every
// subsequent change with neither a gap nor a double-see. Head is
// always emitted, 0 included (an empty changelog), so the list→watch handoff
// is never ambiguous.
type Page struct {
	Passages           map[string][]Passage `json:"passages,omitempty"`
	PassagesIncomplete bool                 `json:"passagesIncomplete,omitempty"`
	// Select lists the properties requested for each primary record.
	Select     []string  `json:"select,omitempty"`
	Records    []*Record `json:"records"`
	Cursor     string    `json:"cursor,omitempty"`
	Head       int64     `json:"head"`
	Generation string    `json:"generation"`
	// Included holds the referents Query.Expand asked for, keyed by record
	// path, each once however many rows point at it. A dangling pointer has
	// no entry; the row's own reference value still says where it pointed.
	Included map[string]*Record `json:"included,omitempty"`
	// Matches is set on a Filter.Referencing read: for each record on the
	// page, keyed by its record path, every site at which it points at a
	// target. One source can point from two sites, so a page of distinct
	// records needs this beside it to say which properties matched.
	Matches map[string][]ReferenceSite `json:"matches,omitempty"`
	// Problems names each series a window read could not expand (a rule too
	// dense, an unknown zone, no anchor); the page stands without it.
	Problems []OccurrenceProblem `json:"problems,omitempty"`
	// Count is the size of the filtered set Query.Count asked for, read in
	// the page's own snapshot, and absent when it was not asked for. Zero is
	// a count and is emitted.
	Count *int64 `json:"count,omitempty"`
}

// RankedPage is a ranked read's answer: the records in rank order, each one's
// per-arm scores keyed by record path, and how much of the semantic index is
// still being built (SearchResult.Pending). No cursor, head or generation: a
// ranking has no keyset and opens no single snapshot, so it claims none.
type RankedPage struct {
	Passages           map[string][]Passage `json:"passages,omitempty"`
	PassagesIncomplete bool                 `json:"passagesIncomplete,omitempty"`
	// Select lists the properties requested for each primary record.
	Select  []string          `json:"select,omitempty"`
	Records []*Record         `json:"records"`
	Scores  map[string]Scores `json:"scores"`
	Pending int               `json:"pending"`
	// Capped and Note are SearchResult's: the ranking is partial, and why.
	Capped bool   `json:"capped,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Passage is a verbatim excerpt. Offset counts Unicode code points from
// the start of Property, in the same units as an MCP property read.
type Passage struct {
	Version  int64  `json:"version"`
	Property string `json:"property"`
	Offset   int    `json:"offset"`
	Text     string `json:"text"`
}

// Scores are one hit's raw per-arm scores: the BM25F sum for the lexical arm
// (unbounded), or ts_rank in (0, 1) when the page is capped because scoring
// ran out of the search budget; cosine similarity for the semantic one; 0
// where an arm did not rank.
type Scores struct {
	Lexical  float64 `json:"lexical,omitempty"`
	Semantic float64 `json:"semantic,omitempty"`
}

type askedFilterKey struct{}

// WithAskedFilter carries the filter a client sent, before a scoped view
// narrows it to what its grant reads: a list cursor is bound to the client's
// request, and what that request resolves to (the kinds the grant reads,
// which a declaration can change between pages) is the server's to change,
// answered list-again.
func WithAskedFilter(ctx context.Context, f Filter) context.Context {
	return context.WithValue(ctx, askedFilterKey{}, f)
}

// AskedFilterFrom is the filter WithAskedFilter carries.
func AskedFilterFrom(ctx context.Context) (Filter, bool) {
	f, ok := ctx.Value(askedFilterKey{}).(Filter)
	return f, ok
}
