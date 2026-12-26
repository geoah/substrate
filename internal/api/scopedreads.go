package api

import (
	"context"
	"fmt"
	"slices"
	"sort"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The reads decision 0219 opens to an app's token beside the list: the
// window and aggregate reads over the kinds it reads, held exactly as a list
// is, and a blob's bytes where a record it reads names the blob.

// holdQuery holds a records query to the grant: its kinds narrowed to the
// ones the grant reads (an empty list becomes every readable kind, a named
// kind it cannot read is unknown), then by `implements` and `purposes`
// against those alone; a condition or an order on a trigger's source, a
// reference condition into a kind it cannot read, or a referencing target of
// one, refused. ok is false when no kind is left, which the caller answers
// with an empty result rather than passing on, because no kinds means every
// kind below here.
func (s *scopedDataset) holdQuery(ctx context.Context, q substrate.Query) (substrate.Query, bool, error) {
	kinds, any, err := s.narrow(ctx, q.Filter.Kinds)
	if err != nil {
		return q, false, err
	}
	if any {
		kinds, any, err = s.narrowByRegistry(ctx, kinds, q.Filter.Implements, q.Filter.Purposes)
		if err != nil {
			return q, false, err
		}
	}
	if !any {
		return q, false, nil
	}
	q.Filter.Kinds = kinds
	if err := checkTriggerSource(kinds, q); err != nil {
		return q, false, err
	}
	if err := s.checkReferenceFilters(ctx, kinds, q.Filter.Properties); err != nil {
		return q, false, err
	}
	if err := s.holdReferencing(ctx, q.Filter.Referencing); err != nil {
		return q, false, err
	}
	if err := s.holdReferencedBy(ctx, q.Filter.ReferencedBy, false); err != nil {
		return q, false, err
	}
	return q, true, nil
}

// holdReferencing holds a referencing filter's targets to the view: each of
// a kind it reads, and a device the person's own, as a person reads no
// other's (devicesHeld). The record page's "Connected to" asks it of every
// record, a person's own device among them.
func (s *scopedDataset) holdReferencing(ctx context.Context, ref *substrate.Referencing) error {
	if ref == nil {
		return nil
	}
	for _, target := range append([]string{ref.Ref}, ref.Refs...) {
		if target == "" {
			continue
		}
		kind := kindOfPath(target)
		if err := s.requireRead(ctx, kind); err != nil {
			return err
		}
		if !s.devicesHeld(s.local(kind)) {
			continue
		}
		_, id, _ := vocabulary.SplitRecordPath(target)
		rec, err := s.rowOf(ctx, kindDevice, id)
		if err != nil {
			return err
		}
		if rec != nil {
			if ok, err := s.rowVisible(ctx, rec); err != nil {
				return err
			} else if ok {
				continue
			}
		}
		return fmt.Errorf("%w: %s", substrate.ErrNotFound, target)
	}
	return nil
}

// holdReferencedBy holds a `referencedBy` arm to the grant (decision 0322).
// The arm answers whether a record of its kind points at each listed row, so
// that kind must be one the grant reads whole, and a condition on one of its
// references must name records the grant reads, as a list of that kind is
// held. onThreads says the list is of the threads the agent verbs reach row
// by row. There a kind those verbs reach through its thread (a message, an
// interaction, an approval, a person's mark) may point through `thread`:
// every row listed is a thread the grant reaches, and it reaches what hangs
// off such a thread.
func (s *scopedDataset) holdReferencedBy(ctx context.Context, rb *substrate.ReferencedBy, onThreads bool) error {
	if rb == nil {
		return nil
	}
	kind := s.local(rb.Kind)
	// Which records a person's devices point at says who has a device: a
	// person reads their own alone, so no list is narrowed by them.
	if s.devicesHeld(kind) {
		return fmt.Errorf("%w: a person's view names no %s in filter.referencedBy: they read their own alone", substrate.ErrForbidden, kind)
	}
	whole, err := s.reads(ctx, kind)
	if err != nil {
		return err
	}
	if !whole {
		gated, err := s.rowGated(ctx, kind)
		if err != nil {
			return err
		}
		if !gated {
			return errUnknownKind(kind)
		}
		byThread := kind == kindMessage || kind == kindInteraction || kind == kindApproval || kind == kindThreadMark
		if !onThreads || !byThread || rb.Property != "thread" {
			return fmt.Errorf("%w: an app's token names %s in filter.referencedBy only on a list of %s, through `thread`",
				substrate.ErrForbidden, kind, kindThread)
		}
	}
	return s.checkReferenceFilters(ctx, []string{kind}, rb.Properties)
}

// refuseRowGated refuses a read that names a kind the agent verbs reach row
// by row: those reads narrow a list record by record, and a window, an
// aggregate or a search has no row to narrow by.
func (s *scopedDataset) refuseRowGated(ctx context.Context, kinds []string) error {
	for _, k := range kinds {
		if gated, err := s.rowGated(ctx, k); err != nil {
			return err
		} else if gated {
			return fmt.Errorf("%w: an app's token reads %s through a list, which its agent scopes narrow record by record",
				substrate.ErrForbidden, k)
		}
	}
	return nil
}

// Window is the window read held to the grant: the rows, the series and the
// overrides of the kinds it reads. Every record handed back is cut as a
// list's are, an override of a kind the grant cannot read included: the
// window then reads as if that override were never written, which is how
// every hidden record reads. The head is left out as on a list; the
// generation stays, since the cursor is held to it and the tail's bookmark
// discloses it anyway (decision 0195).
func (s *scopedDataset) Window(ctx context.Context, q substrate.WindowQuery) (*substrate.WindowPage, error) {
	if err := s.refuseRowGated(ctx, q.Filter.Kinds); err != nil {
		return nil, err
	}
	held, any, err := s.holdQuery(ctx, substrate.Query{Filter: q.Filter})
	if err != nil {
		return nil, err
	}
	if !any {
		page := &substrate.WindowPage{Rows: []*substrate.Record{}}
		if q.Count {
			page.Count = new(int64)
		}
		return page, nil
	}
	q.Filter = held.Filter
	wp, err := s.inner.Window(ctx, q)
	if err != nil {
		return nil, err
	}
	out := *wp
	out.Head = 0
	if out.Rows, err = s.cutRecords(ctx, wp.Rows); err != nil {
		return nil, err
	}
	if out.Series, err = s.cutRecords(ctx, wp.Series); err != nil {
		return nil, err
	}
	if out.Overrides, err = s.cutRecords(ctx, wp.Overrides); err != nil {
		return nil, err
	}
	if out.Included, err = s.cutIncluded(ctx, wp.Included); err != nil {
		return nil, err
	}
	return &out, nil
}

// kindMetric is the metric record an aggregate's metric reference names.
const kindMetric = vocabulary.PackageObservations + "/metric"

// Aggregate is the aggregate read held to the grant: the filtered kinds
// narrowed as a list's are, a metric read over every readable kind cut to
// the ones the observed index holds, and each metric's own record readable,
// since the answer carries its unit. The sources an answer names are record
// paths, so they are cut to the kinds the grant reads, and the head is left
// out as on a list.
func (s *scopedDataset) Aggregate(ctx context.Context, q substrate.AggregateQuery) (*substrate.AggregateResult, error) {
	if err := s.refuseRowGated(ctx, q.Filter.Kinds); err != nil {
		return nil, err
	}
	a := q.Aggregate
	if a != nil && a.Bucket != nil && a.Bucket.Records != nil {
		if err := s.refuseRowGated(ctx, a.Bucket.Records.Filter.Kinds); err != nil {
			return nil, err
		}
	}
	if a != nil {
		var refs []string
		if a.Metric != nil {
			refs = append(refs, a.Metric.Ref)
		}
		for _, m := range a.Metrics {
			refs = append(refs, m.Ref)
		}
		for _, ref := range refs {
			kind := kindOfPath(ref)
			if kind == "" {
				kind = kindMetric
			}
			if err := s.requireRead(ctx, kind); err != nil {
				return nil, err
			}
		}
	}
	named := len(q.Filter.Kinds) > 0
	held, any, err := s.holdQuery(ctx, substrate.Query{Filter: q.Filter})
	if err != nil {
		return nil, err
	}
	empty := &substrate.AggregateResult{Rows: []substrate.AggregateRow{}, Exact: true}
	if a != nil && a.Bucket != nil && a.Bucket.Records != nil {
		heldRec, anyRec, err := s.holdQuery(ctx, substrate.Query{Filter: a.Bucket.Records.Filter})
		if err != nil {
			return nil, err
		}
		if !any || !anyRec {
			return empty, nil
		}
		if err := s.checkRecordSources(ctx, heldRec.Filter.Kinds, a.Bucket.Records.Sources); err != nil {
			return nil, err
		}
		aCopy := *a
		bCopy := *a.Bucket
		rCopy := *a.Bucket.Records
		rCopy.Filter = heldRec.Filter
		bCopy.Records = &rCopy
		aCopy.Bucket = &bCopy
		q.Aggregate = &aCopy
		a = q.Aggregate
	} else if !any {
		return empty, nil
	}
	q.Filter = held.Filter
	if a != nil && a.Property == nil && !named {
		// The engine refuses a metric read naming a kind the observed index
		// does not hold, and an app that named none asked for every kind it
		// reads: the ones the index holds are what it meant.
		observed, err := s.implementers(ctx, vocabulary.TraitObservedCore)
		if err != nil {
			return nil, err
		}
		q.Filter.Kinds = slices.DeleteFunc(slices.Clone(q.Filter.Kinds), func(k string) bool { return !slices.Contains(observed, k) })
		if len(q.Filter.Kinds) == 0 {
			return empty, nil
		}
	}
	if a != nil && a.Property != nil {
		if err := s.checkRecordSources(ctx, q.Filter.Kinds, a.Property.Sources); err != nil {
			return nil, err
		}
	}
	if a != nil && a.Property == nil {
		if err := s.checkAggregateSources(ctx, q.Filter.Kinds, a.Sources); err != nil {
			return nil, err
		}
	}
	res, err := s.inner.Aggregate(ctx, q)
	if err != nil {
		return nil, err
	}
	out := *res
	out.Head = substrate.AggregateHead{}
	if out.Sources, err = s.readablePaths(ctx, res.Sources); err != nil {
		return nil, err
	}
	rows := make([]substrate.AggregateRow, 0, len(res.Rows))
	for _, row := range res.Rows {
		if row.Record != nil {
			ok, err := s.reads(ctx, kindOfPath(row.Record.Ref))
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if row.Sources, err = s.readablePaths(ctx, row.Sources); err != nil {
			return nil, err
		}
		if g := row.Group; g != nil && g.Source != "" {
			if ok, err := s.reads(ctx, kindOfPath(g.Source)); err != nil {
				return nil, err
			} else if !ok {
				cut := *g
				cut.Source = ""
				row.Group = &cut
			}
		}
		rows = append(rows, row)
	}
	out.Rows = rows
	return &out, nil
}

// checkRecordSources refuses a priority record source order naming a reference
// target of a kind the grant does not read.
func (s *scopedDataset) checkRecordSources(ctx context.Context, kinds []string, src *substrate.AggregateRecordSources) error {
	if src == nil || len(src.Order) == 0 {
		return nil
	}
	reg, err := s.kinds(ctx)
	if err != nil {
		return err
	}
	for _, k := range kinds {
		declared, isRef := referenceProperty(reg[k], src.Property)
		if !isRef {
			continue
		}
		if declared == "any" {
			declared = ""
		}
		for _, o := range src.Order {
			target := targetKind(o, declared)
			if target == "" {
				return fmt.Errorf("%w: an app's token ranks %s only by records of a kind it reads", substrate.ErrForbidden, src.Property)
			}
			if read, err := s.reads(ctx, target); err != nil {
				return err
			} else if !read {
				return fmt.Errorf("%w: an app's token ranks %s only by records of a kind it reads", substrate.ErrForbidden, src.Property)
			}
		}
	}
	return nil
}

// checkAggregateSources holds a priority metric read's source ranking and
// source-link resolution to the kinds the grant reads.
func (s *scopedDataset) checkAggregateSources(ctx context.Context, kinds []string, src *substrate.AggregateSources) error {
	if src == nil || src.Policy != substrate.SourcesPriority {
		return nil
	}
	reg, err := s.kinds(ctx)
	if err != nil {
		return err
	}
	if len(src.Order) == 0 {
		for _, k := range kinds {
			declared, isRef := referenceProperty(reg[k], "source")
			if !isRef {
				continue
			}
			if declared == "" || declared == "any" {
				return fmt.Errorf("%w: aggregate ranks its sources by their records' priorities, and %s.source pins no kind; name aggregate.sources.order",
					substrate.ErrForbidden, k)
			}
			if read, err := s.reads(ctx, declared); err != nil {
				return err
			} else if !read {
				return fmt.Errorf("%w: aggregate ranks its sources by the priorities of %s records; name aggregate.sources.order, or read with %s granted",
					substrate.ErrForbidden, declared, declared)
			}
		}
	} else {
		for _, o := range src.Order {
			if target := kindOfPath(o); target != "" {
				if read, err := s.reads(ctx, target); err != nil {
					return err
				} else if !read {
					return fmt.Errorf("%w: an app's token ranks aggregate.sources.order only by records of a kind it reads", substrate.ErrForbidden)
				}
			}
		}
	}
	links, err := s.implementers(ctx, vocabulary.TraitSourceLinkCore)
	if err != nil {
		return err
	}
	for _, lk := range links {
		if read, err := s.reads(ctx, lk); err != nil {
			return err
		} else if !read {
			return fmt.Errorf("%w: under the priority policy aggregate reads %s records that say which sources are one device; read under the separate policy, or read with %s granted",
				substrate.ErrForbidden, lk, lk)
		}
	}
	return nil
}

// readablePaths keeps the record paths of kinds the grant reads; nil stays
// nil, so an answer that named no source still names none.
func (s *scopedDataset) readablePaths(ctx context.Context, paths []string) ([]string, error) {
	if paths == nil {
		return nil, nil
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		ok, err := s.reads(ctx, kindOfPath(p))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// cutRecords cuts every record the grant reads and drops the rest.
func (s *scopedDataset) cutRecords(ctx context.Context, recs []*substrate.Record) ([]*substrate.Record, error) {
	out := make([]*substrate.Record, 0, len(recs))
	for _, rec := range recs {
		if ok, err := s.visible(ctx, rec); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		c, err := s.cut(ctx, rec)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// cutIncluded is cutRecords over a page's expanded referents, keyed by path.
func (s *scopedDataset) cutIncluded(ctx context.Context, included map[string]*substrate.Record) (map[string]*substrate.Record, error) {
	if included == nil {
		return nil, nil
	}
	out := make(map[string]*substrate.Record, len(included))
	for path, rec := range included {
		if rec == nil {
			continue
		}
		if ok, err := s.visible(ctx, rec); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		c, err := s.cut(ctx, rec)
		if err != nil {
			return nil, err
		}
		out[path] = c
	}
	return out, nil
}

// --- blobs ---

// blobSite is one blob-ref property of a kind the grant reads.
type blobSite struct {
	kind, property string
	repeated       bool
}

// blobRefProperties lists a kind's blob-ref properties. A blob-ref is never
// a field of an object, so the top level is all of them.
func blobRefProperties(k substrate.KindInfo) []blobSite {
	props, _ := k.Definition["properties"].(map[string]any)
	var out []blobSite
	for name, raw := range props {
		p, _ := raw.(map[string]any)
		if t, _ := p["type"].(string); t == string(vocabulary.DatatypeBlobRef) {
			repeated, _ := p["repeated"].(bool)
			out = append(out, blobSite{kind: k.Identity, property: name, repeated: repeated})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].property < out[j].property })
	return out
}

// declaresMarkdown reports whether a kind declares a `markdown` property, or
// an object with a `markdown` field: a value whose text may name a blob
// (decision 0369).
func declaresMarkdown(k substrate.KindInfo) bool {
	return anyMarkdown(k.Definition["properties"])
}

func anyMarkdown(decls any) bool {
	props, _ := decls.(map[string]any)
	for _, raw := range props {
		p, _ := raw.(map[string]any)
		if t, _ := p["type"].(string); t == string(vocabulary.DatatypeMarkdown) || anyMarkdown(p["fields"]) {
			return true
		}
	}
	return false
}

// namesBlobs reports whether a record of the kind can name a blob: through a
// blob-ref property, or from `markdown` text.
func namesBlobs(k substrate.KindInfo) bool {
	return len(blobRefProperties(k)) > 0 || declaresMarkdown(k)
}

// requireBlob is the blob read rule (decisions 0219 and 0369): a live record
// of a kind the grant reads names the blob, through a blob-ref property or
// from its `markdown` text. A grant that reads no such kind reaches no blob at
// all; one that does is answered, for a blob no record it reads names,
// exactly what the engine answers for a blob nobody stored, so the read says nothing about the blobs it cannot
// reach. The engine filters each kind before it reads, so a record of a kind
// the grant cannot read is never looked at.
func (s *scopedDataset) requireBlob(ctx context.Context, digest string) error {
	reg, err := s.kinds(ctx)
	if err != nil {
		return err
	}
	var sites []blobSite
	var texts []string
	for id, k := range reg {
		if s.grant.Reads(scopeKindOf(id, k)) {
			sites = append(sites, blobRefProperties(k)...)
			if declaresMarkdown(k) {
				texts = append(texts, k.Identity)
			}
		}
	}
	if len(sites) == 0 && len(texts) == 0 {
		return errScope("blobs")
	}
	if len(texts) > 0 {
		// The engine indexes what text names as pointers at the blob's record,
		// so one reverse read answers for every such kind at once.
		sort.Strings(texts)
		page, err := s.inner.List(ctx, substrate.Query{
			Filter: substrate.Filter{Kinds: texts, Referencing: &substrate.Referencing{Ref: vocabulary.RecordPath(kindBlob, digest)}},
			First:  1,
		})
		if err != nil {
			return err
		}
		if len(page.Records) > 0 {
			return nil
		}
	}
	sort.Slice(sites, func(i, j int) bool {
		if sites[i].kind != sites[j].kind {
			return sites[i].kind < sites[j].kind
		}
		return sites[i].property < sites[j].property
	})
	for _, site := range sites {
		cond := substrate.Cond{Eq: digest}
		if site.repeated {
			cond = substrate.Cond{Contains: digest}
		}
		page, err := s.inner.List(ctx, substrate.Query{
			Filter: substrate.Filter{Kinds: []string{site.kind}, Properties: map[string]substrate.Cond{site.property: cond}},
			First:  1,
		})
		if err != nil {
			return err
		}
		if len(page.Records) > 0 {
			return nil
		}
	}
	return fmt.Errorf("%w: blob %s", substrate.ErrNotFound, digest)
}

// cutBlobInfo is a blob's manifest as the grant may see it: the name and
// media type are whatever its first upload said, which a token that does
// not read the blob manifests never learns (decision 0202), as a blob
// reference it reads carries neither.
func (s *scopedDataset) cutBlobInfo(info *substrate.BlobInfo) *substrate.BlobInfo {
	if info == nil || s.grant.Reads(scope.Kind{Ref: kindBlob, Internal: true}) {
		return info
	}
	cut := *info
	cut.Name, cut.MediaType = "", ""
	return &cut
}

// GetBlob streams a blob a record the grant reads names (requireBlob).
func (s *scopedDataset) GetBlob(ctx context.Context, digest string) (*substrate.BlobInfo, []byte, error) {
	if err := s.requireBlob(ctx, digest); err != nil {
		return nil, nil, err
	}
	info, data, err := s.inner.GetBlob(ctx, digest)
	if err != nil {
		return nil, nil, err
	}
	return s.cutBlobInfo(info), data, nil
}

// StatBlob is GetBlob's manifest without the bytes, under the same rule.
func (s *scopedDataset) StatBlob(ctx context.Context, digest string) (*substrate.BlobInfo, error) {
	if err := s.requireBlob(ctx, digest); err != nil {
		return nil, err
	}
	info, err := s.inner.StatBlob(ctx, digest)
	if err != nil {
		return nil, err
	}
	return s.cutBlobInfo(info), nil
}
