package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/internal/window"
)

// THE RECORDS ROUTE. Every "read some records" question is one route,
// `GET /api/v1/records`, in four modes told apart by their parameters:
//
//	?filter&orderBy&first&after|offset&expand&withAnnotations&count  the list
//	?q&mode&filter&first                                  the ranked read
//	?watch=1&filter&from&generation                       the tail
//	?aggregate&downsample&filter                          the aggregate read
//
// The four share `filter`, and each names which of its arms it honors and
// refuses the rest by name: a silently ignored parameter returns unfiltered
// rows that look filtered. The list carries the whole grammar; the ranked
// read pushes `filter.kinds` alone into the ranking, because both arms cap
// candidates BEFORE hydration and a predicate applied to the top-k afterwards
// would not produce the filtered top-k; the tail carries `filter.kinds`
// alone because the change filter has no property arms.
//
// `POST /api/v1/records` is the one body-addressed write: a create under a
// server-assigned id, the body naming its kind. A chosen id is a PUT at the
// record path, which fixes (kind, id) in the URL.

// recordsRoute is the route under the version prefix. The router mounts it
// and discovery advertises it from this one spelling.
const recordsRoute = "/records"

var (
	// recordsListParams is the list grammar.
	recordsListParams = []string{"filter", "orderBy", "first", "after", "offset", "expand", "withAnnotations", "count", "select", "passages"}
	// recordsRankedParams is the ranked read's grammar: the query, its mode,
	// the kind narrowing and the hit count.
	recordsRankedParams = []string{"q", "mode", "filter", "first", "select", "passages"}
	// recordsWatchParams is the tail: the mode switch, the kind narrowing and
	// the resume cursor.
	recordsWatchParams = []string{"watch", "filter", "from", "generation"}
	// recordsAggregateParams is the aggregate read (decision 0161): the
	// body, the chart's columns beside it, and the filter that selects the
	// streams or the records.
	recordsAggregateParams = []string{"aggregate", "downsample", "filter"}
)

func (h *handler) getRecords(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ds := DatasetFrom(ctx)
	// Before the mode switch, so the mode's suffix never lands on it.
	if bad := malformedQuery(r); bad != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, bad)
		return
	}
	v := r.URL.Query()
	started := time.Now()
	passages := v.Get("passages")
	if v.Has("passages") && ((passages != "1" && passages != "all") || len(v["passages"]) != 1) {
		writeError(w, http.StatusBadRequest, codeBadRequest, "passages accepts 1 or all")
		return
	}
	var selection []string
	if v.Has("select") {
		selection = strings.Split(v.Get("select"), ",")
		for _, name := range selection {
			if !vocabulary.ValidCamel(name) || len(v["select"]) != 1 {
				writeError(w, http.StatusBadRequest, codeBadRequest, "select must be one comma-separated list of property names")
				return
			}
		}
	}
	_, scoped := substrate.ScopesFrom(ctx)
	switch {
	case scoped && v.Get("watch") == "1":
		// An app's tail is the change feed's, which cuts each row to what
		// the token reads (decision 0195); this one does not.
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope"`)
		writeError(w, http.StatusForbidden, codeForbidden,
			"an app's token follows changes on /api/v1/changes?watch=1")
	case v.Has("aggregate") || v.Has("downsample"):
		h.aggregateRecords(w, r, ds)
	case v.Get("watch") == "1":
		if bad := unsupportedParam(r, recordsWatchParams...); bad != "" {
			writeError(w, http.StatusBadRequest, codeBadRequest, bad+" is not supported with watch=1")
			return
		}
		f, err := parseFilter(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
			return
		}
		if arm := filterArmBeyondKinds(f); arm != "" {
			writeError(w, http.StatusBadRequest, codeBadRequest,
				"filter."+arm+" is not supported with watch=1: the tail narrows by filter.kinds alone")
			return
		}
		kinds, ok := h.resolveKinds(w, r, ds, f.Kinds)
		if !ok {
			return
		}
		h.streamChanges(w, r, ds, substrate.ChangeFilter{Kinds: kinds}, false)
	case v.Has("q"):
		if passages != "" && strings.EqualFold(v.Get("mode"), "semantic") {
			writeError(w, http.StatusBadRequest, codeBadRequest, "passages requires lexical or hybrid search")
			return
		}
		if bad := unsupportedParam(r, recordsRankedParams...); bad != "" {
			writeError(w, http.StatusBadRequest, codeBadRequest, bad+" is not supported with q")
			return
		}
		f, err := parseFilter(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
			return
		}
		if arm := rankedFilterArm(f); arm != "" {
			writeError(w, http.StatusBadRequest, codeBadRequest,
				"filter."+arm+" is not supported with q: a ranked read narrows by filter.kinds and filter.purposes alone")
			return
		}
		kinds, ok := h.resolveKinds(w, r, ds, f.Kinds)
		if !ok {
			return
		}
		first, err := parseFirst(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
			return
		}
		res, err := ds.Search(ctx, substrate.SearchInput{
			Q:        v.Get("q"),
			Mode:     substrate.SearchMode(strings.ToLower(v.Get("mode"))),
			Kinds:    kinds,
			Purposes: f.Purposes,
			K:        first,
		})
		if err != nil {
			writeSubstrateError(w, r, err)
			return
		}
		page := substrate.Ranked(res)
		visible := page.Records
		page.Select = selection
		page.Records = selectProperties(visible, selection)
		if passages != "" {
			if passages != "all" {
				visible = page.Records
			}
			page.Passages, page.PassagesIncomplete, err = ds.Passages(ctx, v.Get("q"), visible, started)
			if err != nil {
				writeSubstrateError(w, r, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, page)
	default:
		if bad := unsupportedParam(r, recordsListParams...); bad != "" {
			writeError(w, http.StatusBadRequest, codeBadRequest, bad)
			return
		}
		q, err := parseQuery(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
			return
		}
		if passages != "" && strings.TrimSpace(q.Filter.Search) == "" {
			writeError(w, http.StatusBadRequest, codeBadRequest, "passages requires q or filter.search")
			return
		}
		if len(q.Filter.Kinds) > 0 {
			kinds, ok := h.resolveKinds(w, r, ds, q.Filter.Kinds)
			if !ok {
				return
			}
			q.Filter.Kinds = kinds
		}
		if rb := q.Filter.ReferencedBy; rb != nil && rb.Kind != "" {
			kinds, ok := h.resolveKinds(w, r, ds, []string{rb.Kind})
			if !ok {
				return
			}
			by := *rb
			by.Kind = kinds[0]
			q.Filter.ReferencedBy = &by
		}
		// `at` bounded on both ends is the WINDOW read (internal/window): the rows
		// in the window plus the occurrences computed from every series among
		// the kinds in play, one page. One bound alone is a plain list.
		var page *substrate.Page
		from, to, bounded, err := window.Bounds(q.Filter)
		if err != nil {
			writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
			return
		}
		if bounded {
			page, err = window.Read(ctx, ds, q, from, to)
		} else {
			page, err = ds.List(ctx, q)
		}
		var qerr window.QueryError
		if errors.As(err, &qerr) {
			writeError(w, http.StatusBadRequest, codeBadRequest, qerr.Error())
			return
		}
		if errors.Is(err, substrate.ErrStaleHistory) && scoped {
			// An app's token reaches no head, so its 410 carries none: the
			// app lists again from the first page.
			writeError(w, http.StatusGone, codeCompacted, err.Error()+": list again from the first page")
			return
		}
		if errors.Is(err, substrate.ErrStaleHistory) {
			// The same signal the changefeed gives a cursor from another
			// history: 410 with the head to start over from, never a 422 a
			// client would read as its own mistake.
			head, herr := ds.Head(ctx)
			if herr != nil {
				writeSubstrateError(w, r, herr)
				return
			}
			writeCompacted(w, head, err.Error())
			return
		}
		if err != nil {
			writeSubstrateError(w, r, err)
			return
		}
		visible := page.Records
		page.Select = selection
		page.Records = selectProperties(visible, selection)
		if passages != "" {
			if passages != "all" {
				visible = page.Records
			}
			page.Passages, page.PassagesIncomplete, err = ds.Passages(ctx, q.Filter.Search, visible, started)
			if err != nil {
				writeSubstrateError(w, r, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, page)
	}
}

// Select only after authorization, expansion and paging have seen the
// complete records. A computed occurrence can share values with its series.
func selectProperties(records []*substrate.Record, selection []string) []*substrate.Record {
	if len(selection) == 0 {
		return records
	}
	out := make([]*substrate.Record, len(records))
	for i, rec := range records {
		row := *rec
		row.Partial = true
		row.Properties = make(map[string]any)
		for _, field := range selection {
			if value, ok := rec.Properties[field]; ok {
				row.Properties[field] = value
			}
		}
		out[i] = &row
	}
	return out
}

// aggregateRecords is the aggregate read: `aggregate` and `downsample` decoded
// strictly, the filter's arms held to what the read can test, and every other
// refusal the dataset's, a 422 naming the limit, the form or the unit.
func (h *handler) aggregateRecords(w http.ResponseWriter, r *http.Request, ds substrate.Dataset) {
	ctx := r.Context()
	v := r.URL.Query()
	if bad := unsupportedParam(r, recordsAggregateParams...); bad != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, bad+" is not supported with aggregate")
		return
	}
	if !v.Has("aggregate") {
		writeError(w, http.StatusBadRequest, codeBadRequest,
			"downsample needs aggregate beside it: the metric and the range the columns cut")
		return
	}
	var q substrate.AggregateQuery
	q.Aggregate = &substrate.Aggregate{}
	if err := decodeJSONStrict(strings.NewReader(v.Get("aggregate")), q.Aggregate); err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, "aggregate: "+err.Error())
		return
	}
	if v.Has("downsample") {
		q.Downsample = &substrate.Downsample{}
		if err := decodeJSONStrict(strings.NewReader(v.Get("downsample")), q.Downsample); err != nil {
			writeError(w, http.StatusBadRequest, codeBadRequest, "downsample: "+err.Error())
			return
		}
	}
	f, err := parseFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	if q.Aggregate.Property == nil {
		if arm := substrate.AggregateFilterArm(f); arm != "" {
			writeError(w, http.StatusBadRequest, codeBadRequest, substrate.AggregateFilterArmMessage(arm))
			return
		}
	}
	if len(f.Kinds) > 0 {
		kinds, ok := h.resolveKinds(w, r, ds, f.Kinds)
		if !ok {
			return
		}
		f.Kinds = kinds
	}
	q.Filter = f
	res, err := ds.Aggregate(ctx, q)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// resolveKinds turns filter.kinds into kind identities, answering 404 for a
// kind this repository never declared, exactly as the record path does.
func (h *handler) resolveKinds(w http.ResponseWriter, r *http.Request, ds substrate.Dataset, refs []string) ([]string, bool) {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		ti, err := ds.KindByRef(r.Context(), ref)
		if errors.Is(err, substrate.ErrNotFound) {
			writeError(w, http.StatusNotFound, codeNotFound, "unknown kind "+ref)
			return nil, false
		}
		if err != nil {
			writeSubstrateError(w, r, err)
			return nil, false
		}
		out = append(out, ti.Identity)
	}
	return out, true
}

// filterArmBeyondKinds names the first filter arm set beside `kinds`, or "".
// The tail admits `kinds` alone, the ranked read `kinds` and `purposes`
// (rankedFilterArm), and the arm is named so the refusal says what to drop.
func filterArmBeyondKinds(f substrate.Filter) string {
	if len(f.Purposes) > 0 {
		return "purposes"
	}
	return rankedFilterArm(f)
}

// rankedFilterArm names the first filter arm the ranked read does not take,
// or "". Both of its arms cap candidates before hydration, so only a
// narrowing that resolves to a kind list ahead of them, `kinds` or
// `purposes`, can produce the filtered top-k.
func rankedFilterArm(f substrate.Filter) string {
	switch {
	case f.Search != "":
		return "search"
	case f.Implements != "":
		return "implements"
	case len(f.IDs) > 0:
		return "ids"
	case len(f.Properties) > 0:
		return "properties"
	case len(f.Labels) > 0:
		return "labels"
	case f.Deleted != nil:
		return "deleted"
	case f.Orphaned != nil:
		return "orphaned"
	case f.Ambiguous != nil:
		return "ambiguous"
	case f.Referencing != nil:
		return "referencing"
	case f.ReferencedBy != nil:
		return "referencedBy"
	}
	return ""
}

// postRecords creates one record under a server-assigned id. The body is the
// put input and `kind` names where it lands. It is the one write that does
// not fix (kind, id) in the URL, so an id in the body is refused rather than
// honored: a chosen id is `PUT /api/v1/{authority}/{package}/{kind}/{id}`,
// and letting POST upsert under one would make two doors to one write with
// two different answers about what a repeat does.
func (h *handler) postRecords(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ds := DatasetFrom(ctx)
	raw, ok := readBody(w, r, jsonBody)
	if !ok {
		return
	}
	var in substrate.PutInput
	if err := strictjson.NameRetiredKeys(decodeStrictBytes(raw, &in, false)); err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	if in.Kind == "" {
		writeError(w, http.StatusUnprocessableEntity, codeValidation,
			"kind is required — the body names the kind the record is created in")
		return
	}
	// PRESENCE is what is refused, not a non-empty value: `"id": ""` or
	// `"id": null` is a caller that meant to name the record and did not,
	// and minting one under it would be a silent second answer.
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(raw, &keys)
	if _, named := keys["id"]; named {
		id := in.ID
		if id == "" {
			id = "{id}"
		}
		writeError(w, http.StatusUnprocessableEntity, codeValidation,
			"id is not accepted here: POST creates under a server-assigned id; PUT "+
				address{kind: in.Kind, id: id}.path()+" writes the record you named")
		return
	}
	ti, err := ds.KindByRef(ctx, in.Kind)
	if errors.Is(err, substrate.ErrNotFound) {
		writeError(w, http.StatusNotFound, codeNotFound, "unknown kind "+in.Kind)
		return
	}
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	in.Kind = ti.Identity
	ctx = idempotentContext(r)
	ent, err := ds.Put(ctx, ActorFrom(ctx), in)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	// A thread mark's id is built from its thread and its person, never
	// minted (decision 0313), so a POST may find the mark there: it is then
	// a write of that record, answered as one.
	if ent.Kind == kindThreadMark && !ent.Created {
		writeJSON(w, http.StatusOK, ent)
		return
	}
	// The server mints the id, so every POST is a create, a replay under its
	// Idempotency-Key included: the replayed record no longer says it was
	// created, and its status must not change.
	writeJSON(w, http.StatusCreated, ent)
}
