package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	neighborhoodDefaultSeedK = 5
	neighborhoodMaxSeedK     = 25
	neighborhoodMaxSeeds     = 100
	neighborhoodDefaultHops  = 1
	neighborhoodMaxHops      = 2
	neighborhoodDefaultLimit = 50
	neighborhoodMaxLimit     = 200
	neighborhoodMaxEdgeRows  = 2000
)

type normalizedNeighborhood struct {
	explicitSeeds   []eref
	q               string
	mode            substrate.SearchMode
	seedK           int
	hops            int
	kindSet         map[string]bool
	resolvedKinds   []string
	relations       []string
	limit           int
	includeInactive bool
	asOf            time.Time
}

// Neighborhood returns the connected subgraph of seeds plus 1- or 2-hop
// neighbors joined through `refs`, hydrated once per hop and filtered by active
// temporal validity and caller read access.
func (ds *dataset) Neighborhood(ctx context.Context, in substrate.NeighborhoodInput) (substrate.NeighborhoodResult, error) {
	empty := substrate.NeighborhoodResult{Nodes: []substrate.NeighborhoodNode{}, Edges: []substrate.NeighborhoodEdge{}}
	norm, err := ds.normalizeNeighborhood(ctx, in)
	if err != nil {
		return empty, err
	}
	held, err := ds.runReads(ctx)
	if err != nil {
		return empty, err
	}

	seedRefs, isExplicit, err := ds.collectNeighborhoodSeeds(ctx, norm, held)
	if err != nil {
		return empty, err
	}
	if len(seedRefs) == 0 {
		return empty, nil
	}

	// Hydrate hop-0 seeds first so inactive search seeds and deleted tombstones
	// are excluded before expanding edges.
	hydratedSeeds, err := ds.loadLiveRecords(ctx, seedRefs)
	if err != nil {
		return empty, err
	}

	nodesByRef := map[eref]substrate.NeighborhoodNode{}
	frontier := make([]eref, 0, len(seedRefs))
	for _, ref := range seedRefs {
		rec := hydratedSeeds[ref]
		if rec == nil {
			continue
		}
		if held != nil && !held(rec.Kind) {
			continue
		}
		if !isExplicit[ref] {
			if len(norm.kindSet) > 0 && !norm.kindSet[rec.Kind] {
				continue
			}
			if !norm.includeInactive && !recordActiveAt(rec, norm.asOf) {
				continue
			}
		} else if !norm.includeInactive && !recordActiveAt(rec, norm.asOf) {
			continue
		}
		if _, exists := nodesByRef[ref]; !exists {
			nodesByRef[ref] = substrate.NeighborhoodNode{Hop: 0, Record: rec}
			frontier = append(frontier, ref)
		}
	}
	if len(frontier) == 0 {
		return empty, nil
	}

	var expandKinds []string
	if len(norm.resolvedKinds) > 0 {
		expandKinds = norm.resolvedKinds
	} else if held != nil {
		for _, k := range ds.registry().Kinds() {
			if held(k.Identity) {
				expandKinds = append(expandKinds, k.Identity)
			}
		}
	}
	edgeKinds := expandKinds
	if len(expandKinds) > 0 && len(norm.explicitSeeds) > 0 {
		edgeKinds = slices.Clone(expandKinds)
		for _, seed := range norm.explicitSeeds {
			if !slices.Contains(edgeKinds, seed.Kind) {
				edgeKinds = append(edgeKinds, seed.Kind)
			}
		}
	}

	edgeSeen := map[substrate.NeighborhoodEdge]bool{}
	var edges []substrate.NeighborhoodEdge
	truncated := false

	for hop := 1; hop <= norm.hops && len(frontier) > 0; hop++ {
		if len(nodesByRef) >= norm.limit {
			// Closer hops always sort ahead of deeper hops; once the limit is full
			// on explicit/closer nodes we stop expanding, though note Truncated if
			// edges remain unexplored.
			hopEdges, capped, err := ds.queryNeighborhoodEdges(ctx, frontier, norm.relations, expandKinds, neighborhoodMaxEdgeRows)
			if err != nil {
				return empty, err
			}
			if capped {
				truncated = true
			} else {
				for _, e := range hopEdges {
					for _, ref := range []eref{{Kind: e.SrcKind, ID: e.SrcID}, {Kind: e.DstKind, ID: e.DstID}} {
						if _, already := nodesByRef[ref]; already {
							continue
						}
						if held != nil && !held(ref.Kind) {
							continue
						}
						if len(norm.kindSet) > 0 && !norm.kindSet[ref.Kind] {
							continue
						}
						truncated = true
						break
					}
					if truncated {
						break
					}
				}
			}
			break
		}

		hopEdges, capped, err := ds.queryNeighborhoodEdges(ctx, frontier, norm.relations, edgeKinds, neighborhoodMaxEdgeRows)
		if err != nil {
			return empty, err
		}
		if capped {
			truncated = true
		}

		// Collect unique newly discovered targets for batch hydration at this hop.
		var candidates []eref
		candSeen := map[eref]bool{}
		for _, e := range hopEdges {
			if !edgeSeen[e] {
				edgeSeen[e] = true
				edges = append(edges, e)
			}
			src := eref{Kind: e.SrcKind, ID: e.SrcID}
			dst := eref{Kind: e.DstKind, ID: e.DstID}
			for _, ref := range []eref{src, dst} {
				if _, already := nodesByRef[ref]; already || candSeen[ref] {
					continue
				}
				if held != nil && !held(ref.Kind) {
					continue
				}
				if len(norm.kindSet) > 0 && !norm.kindSet[ref.Kind] {
					continue
				}
				candSeen[ref] = true
				candidates = append(candidates, ref)
			}
		}
		if len(candidates) == 0 {
			frontier = nil
			continue
		}

		hydrated, err := ds.loadLiveRecords(ctx, candidates)
		if err != nil {
			return empty, err
		}
		nextFrontier := make([]eref, 0, len(candidates))
		for _, ref := range candidates {
			rec := hydrated[ref]
			if rec == nil {
				continue
			}
			if held != nil && !held(rec.Kind) {
				continue
			}
			if !norm.includeInactive && !recordActiveAt(rec, norm.asOf) {
				continue
			}
			nodesByRef[ref] = substrate.NeighborhoodNode{Hop: hop, Record: rec}
			nextFrontier = append(nextFrontier, ref)
		}
		sort.Slice(nextFrontier, func(i, j int) bool {
			if nextFrontier[i].Kind != nextFrontier[j].Kind {
				return nextFrontier[i].Kind < nextFrontier[j].Kind
			}
			return nextFrontier[i].ID < nextFrontier[j].ID
		})
		frontier = nextFrontier
	}

	nodes := make([]substrate.NeighborhoodNode, 0, len(nodesByRef))
	for _, n := range nodesByRef {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Hop != nodes[j].Hop {
			return nodes[i].Hop < nodes[j].Hop
		}
		if nodes[i].Record.Kind != nodes[j].Record.Kind {
			return nodes[i].Record.Kind < nodes[j].Record.Kind
		}
		return nodes[i].Record.ID < nodes[j].Record.ID
	})
	if len(nodes) > norm.limit {
		nodes = nodes[:norm.limit]
		truncated = true
	}

	kept := make(map[eref]bool, len(nodes))
	for _, n := range nodes {
		kept[eref{Kind: n.Record.Kind, ID: n.Record.ID}] = true
	}
	keptEdges := make([]substrate.NeighborhoodEdge, 0, len(edges))
	for _, e := range edges {
		if kept[eref{Kind: e.SrcKind, ID: e.SrcID}] && kept[eref{Kind: e.DstKind, ID: e.DstID}] {
			keptEdges = append(keptEdges, e)
		}
	}
	sort.Slice(keptEdges, func(i, j int) bool {
		a, b := keptEdges[i], keptEdges[j]
		if a.SrcKind != b.SrcKind {
			return a.SrcKind < b.SrcKind
		}
		if a.SrcID != b.SrcID {
			return a.SrcID < b.SrcID
		}
		if a.Property != b.Property {
			return a.Property < b.Property
		}
		if a.DstKind != b.DstKind {
			return a.DstKind < b.DstKind
		}
		return a.DstID < b.DstID
	})

	return substrate.NeighborhoodResult{
		Nodes:     nodes,
		Edges:     keptEdges,
		Truncated: truncated,
	}, nil
}

func (ds *dataset) normalizeNeighborhood(ctx context.Context, in substrate.NeighborhoodInput) (normalizedNeighborhood, error) {
	q := strings.TrimSpace(in.Q)
	if len(in.Seeds) == 0 && q == "" {
		return normalizedNeighborhood{}, fmt.Errorf("%w: neighborhood needs seeds or q", substrate.ErrValidation)
	}
	if len(in.Seeds) > neighborhoodMaxSeeds {
		return normalizedNeighborhood{}, fmt.Errorf("%w: at most %d explicit seeds are allowed", substrate.ErrValidation, neighborhoodMaxSeeds)
	}
	if in.SeedK < 0 {
		return normalizedNeighborhood{}, fmt.Errorf("%w: seedK must be positive", substrate.ErrValidation)
	}
	if in.Hops < 0 || in.Hops > neighborhoodMaxHops {
		return normalizedNeighborhood{}, fmt.Errorf("%w: hops must be between 1 and %d", substrate.ErrValidation, neighborhoodMaxHops)
	}
	if in.Limit < 0 {
		return normalizedNeighborhood{}, fmt.Errorf("%w: limit must be positive", substrate.ErrValidation)
	}
	if in.Mode != "" && in.Mode != substrate.SearchLexical && in.Mode != substrate.SearchSemantic && in.Mode != substrate.SearchHybrid {
		return normalizedNeighborhood{}, fmt.Errorf("%w: mode %q must be lexical, semantic, or hybrid", substrate.ErrValidation, in.Mode)
	}

	seedK := in.SeedK
	if seedK == 0 {
		seedK = neighborhoodDefaultSeedK
	} else if seedK > neighborhoodMaxSeedK {
		seedK = neighborhoodMaxSeedK
	}

	hops := in.Hops
	if hops == 0 {
		hops = neighborhoodDefaultHops
	}

	limit := in.Limit
	if limit == 0 {
		limit = neighborhoodDefaultLimit
	} else if limit > neighborhoodMaxLimit {
		limit = neighborhoodMaxLimit
	}

	var kindSet map[string]bool
	var resolvedKinds []string
	if len(in.Kinds) > 0 {
		kindSet = make(map[string]bool, len(in.Kinds))
		resolvedKinds = make([]string, 0, len(in.Kinds))
		for _, k := range in.Kinds {
			ty, err := ds.resolveType(k)
			if err != nil {
				return normalizedNeighborhood{}, err
			}
			if !kindSet[ty.Identity] {
				kindSet[ty.Identity] = true
				resolvedKinds = append(resolvedKinds, ty.Identity)
			}
		}
	}

	explicitSeeds := make([]eref, 0, len(in.Seeds))
	seenSeed := map[eref]bool{}
	for _, s := range in.Seeds {
		k, id, ok := vocabulary.SplitRecordPath(s)
		if !ok {
			return normalizedNeighborhood{}, fmt.Errorf("%w: seed %q is not a record path \"<kind>/<id>\"", substrate.ErrValidation, s)
		}
		ty, err := ds.resolveType(k)
		if err != nil {
			return normalizedNeighborhood{}, err
		}
		localID := vocabulary.LocalizeID(ty.Identity, id, ds.names()...)
		canonical, err := ds.canonicalOf(ctx, ds.db, eref{Kind: ty.Identity, ID: localID})
		if err != nil {
			return normalizedNeighborhood{}, err
		}
		if !seenSeed[canonical] {
			seenSeed[canonical] = true
			explicitSeeds = append(explicitSeeds, canonical)
		}
	}

	var rels []string
	seenRel := map[string]bool{}
	for _, r := range in.Relations {
		r = strings.TrimSpace(r)
		if r == "" {
			return normalizedNeighborhood{}, fmt.Errorf("%w: relations entries must be non-empty", substrate.ErrValidation)
		}
		if !seenRel[r] {
			seenRel[r] = true
			rels = append(rels, r)
		}
	}

	asOf := time.Now().UTC()
	if in.AsOf != nil {
		asOf = in.AsOf.UTC()
	}

	return normalizedNeighborhood{
		explicitSeeds:   explicitSeeds,
		q:               q,
		mode:            in.Mode,
		seedK:           seedK,
		hops:            hops,
		kindSet:         kindSet,
		resolvedKinds:   resolvedKinds,
		relations:       rels,
		limit:           limit,
		includeInactive: in.IncludeInactive,
		asOf:            asOf,
	}, nil
}

func (ds *dataset) collectNeighborhoodSeeds(ctx context.Context, norm normalizedNeighborhood, held func(string) bool) ([]eref, map[eref]bool, error) {
	explicitCap := min(max(len(norm.explicitSeeds), 0), neighborhoodMaxSeeds)
	seedCap := explicitCap + min(max(norm.seedK, 0), neighborhoodMaxSeedK)
	isExplicit := make(map[eref]bool, explicitCap)
	seen := make(map[eref]bool, seedCap)
	out := make([]eref, 0, seedCap)
	for _, ref := range norm.explicitSeeds {
		isExplicit[ref] = true
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	if norm.q != "" {
		res, err := ds.Search(ctx, substrate.SearchInput{
			Q:     norm.q,
			Mode:  norm.mode,
			Kinds: norm.resolvedKinds,
			K:     norm.seedK,
		})
		if err != nil {
			return nil, nil, err
		}
		for _, h := range res.Hits {
			if h.Record == nil {
				continue
			}
			if held != nil && !held(h.Record.Kind) {
				continue
			}
			ref := eref{Kind: h.Record.Kind, ID: h.Record.ID}
			if !seen[ref] {
				seen[ref] = true
				out = append(out, ref)
			}
		}
	}
	return out, isExplicit, nil
}

func (ds *dataset) queryNeighborhoodEdges(ctx context.Context, frontier []eref, relations, allowedKinds []string, maxRows int) ([]substrate.NeighborhoodEdge, bool, error) {
	if len(frontier) == 0 {
		return nil, false, nil
	}
	kinds, ids := trailArgs(frontier)
	limitPlus := maxRows + 1
	var (
		sqlText string
		args    []any
	)
	switch {
	case len(relations) > 0 && len(allowedKinds) > 0:
		sqlText = `
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON src_kind = f.k AND src = f.i
			WHERE property = ANY($3::text[]) AND dst_kind = ANY($4::text[])
			UNION ALL
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON dst_kind = f.k AND dst = f.i
			WHERE property = ANY($3::text[]) AND src_kind = ANY($4::text[])
			LIMIT $5`
		args = []any{kinds, ids, relations, allowedKinds, limitPlus}
	case len(relations) > 0:
		sqlText = `
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON src_kind = f.k AND src = f.i
			WHERE property = ANY($3::text[])
			UNION ALL
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON dst_kind = f.k AND dst = f.i
			WHERE property = ANY($3::text[])
			LIMIT $4`
		args = []any{kinds, ids, relations, limitPlus}
	case len(allowedKinds) > 0:
		sqlText = `
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON src_kind = f.k AND src = f.i
			WHERE dst_kind = ANY($3::text[])
			UNION ALL
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON dst_kind = f.k AND dst = f.i
			WHERE src_kind = ANY($3::text[])
			LIMIT $4`
		args = []any{kinds, ids, allowedKinds, limitPlus}
	default:
		sqlText = `
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON src_kind = f.k AND src = f.i
			UNION ALL
			SELECT src_kind, src, property, dst_kind, dst
			FROM refs
			JOIN unnest($1::text[], $2::text[]) AS f(k, i) ON dst_kind = f.k AND dst = f.i
			LIMIT $3`
		args = []any{kinds, ids, limitPlus}
	}
	rows, err := ds.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, false, fmt.Errorf("substrate/engine: neighborhood refs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []substrate.NeighborhoodEdge
	for rows.Next() {
		var e substrate.NeighborhoodEdge
		if err := rows.Scan(&e.SrcKind, &e.SrcID, &e.Property, &e.DstKind, &e.DstID); err != nil {
			return nil, false, fmt.Errorf("substrate/engine: scan neighborhood edge: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("substrate/engine: neighborhood edges: %w", err)
	}
	capped := false
	if len(out) > maxRows {
		out = out[:maxRows]
		capped = true
	}
	return out, capped, nil
}

// loadLiveRecords reads a page of records by reference, hydrated without
// annotations. A reference with no live record is absent from the answer.
func (ds *dataset) loadLiveRecords(ctx context.Context, refs []eref) (map[eref]*substrate.Record, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	kinds, ids := trailArgs(refs)
	rows, err := ds.db.QueryContext(ctx, `
		SELECT `+recordCols+`
		FROM records
		JOIN unnest($1::text[], $2::text[]) AS t(t_kind, t_id) ON records.kind = t.t_kind AND records.id = t.t_id
		WHERE records.deleted_at IS NULL`,
		kinds, ids)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: load records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var erows []*erow
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("substrate/engine: scan record: %w", err)
		}
		erows = append(erows, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("substrate/engine: load records: %w", err)
	}
	if len(erows) == 0 {
		return map[eref]*substrate.Record{}, nil
	}
	hydrated, err := ds.hydrateRows(ctx, ds.db, erows, false)
	if err != nil {
		return nil, err
	}
	out := make(map[eref]*substrate.Record, len(hydrated))
	for _, rec := range hydrated {
		if rec != nil {
			out[eref{Kind: rec.Kind, ID: rec.ID}] = rec
		}
	}
	return out, nil
}

// recordActiveAt reports whether rec is active at asOf: status is neither
// `superseded` nor `rejected`, validFrom (when present) is <= asOf, and
// validUntil / validTo (when present) are strictly > asOf.
func recordActiveAt(rec *substrate.Record, asOf time.Time) bool {
	if rec == nil || rec.DeletedAt != nil {
		return false
	}
	if status, _ := rec.Properties["status"].(string); status == "superseded" || status == "rejected" {
		return false
	}
	if from, ok := recordTimeProp(rec.Properties, "validFrom"); ok && from.After(asOf) {
		return false
	}
	for _, endKey := range []string{"validUntil", "validTo"} {
		if until, ok := recordTimeProp(rec.Properties, endKey); ok && !until.After(asOf) {
			return false
		}
	}
	return true
}

func recordTimeProp(props map[string]any, key string) (time.Time, bool) {
	raw, _ := props[key].(string)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// runNeighborhoodTool executes the `substrate.reamde.dev/core/neighborhood` host
// tool against an agent loop's read allowlist/row budget or direct CallFunction.
func (ds *dataset) runNeighborhoodTool(ctx context.Context, scope queryScope, args map[string]any) (string, bool, int) {
	in, msg := parseNeighborhoodArgs(args)
	if msg != "" {
		return toolInvalid(msg), false, 0
	}
	if !scope.all && len(scope.kinds) == 0 {
		return toolJSON(substrate.NeighborhoodResult{Nodes: []substrate.NeighborhoodNode{}, Edges: []substrate.NeighborhoodEdge{}}), true, 0
	}
	if scope.rows <= 0 {
		return toolError("read budget exhausted"), false, 0
	}
	if !scope.all {
		for i, seed := range in.Seeds {
			kind, _, ok := vocabulary.SplitRecordPath(seed)
			if !ok {
				return toolInvalid("seeds[" + strconv.Itoa(i) + "]: " + strconv.Quote(seed) + " is not a record path \"<kind>/<id>\""), false, 0
			}
			if errMsg := ds.allowKind(scope, kind); errMsg != "" {
				return toolError(errMsg), false, 0
			}
		}
		if len(in.Kinds) == 0 {
			in.Kinds = ds.scopeKinds(scope)
		} else {
			for _, k := range in.Kinds {
				if errMsg := ds.allowKind(scope, k); errMsg != "" {
					return toolError(errMsg), false, 0
				}
			}
		}
	}
	if in.Limit == 0 {
		in.Limit = min(neighborhoodDefaultLimit, scope.rows)
	} else if in.Limit > scope.rows {
		in.Limit = scope.rows
	}

	res, err := ds.Neighborhood(ctx, in)
	if err != nil {
		if errors.Is(err, substrate.ErrValidation) {
			return toolInvalid(err.Error()), false, 0
		}
		return toolError(err.Error()), false, 0
	}

	if !scope.all {
		kept := make([]substrate.NeighborhoodNode, 0, len(res.Nodes))
		keptRefs := make(map[eref]bool, len(res.Nodes))
		for _, n := range res.Nodes {
			if n.Record == nil || !scope.allows(n.Record.Kind) {
				continue
			}
			n.Record.LinkedFrom = scope.links(n.Record.LinkedFrom)
			n.Record.Marks = scope.marks(n.Record.Marks)
			kept = append(kept, n)
			keptRefs[eref{Kind: n.Record.Kind, ID: n.Record.ID}] = true
		}
		edges := make([]substrate.NeighborhoodEdge, 0, len(res.Edges))
		for _, e := range res.Edges {
			if keptRefs[eref{Kind: e.SrcKind, ID: e.SrcID}] && keptRefs[eref{Kind: e.DstKind, ID: e.DstID}] {
				edges = append(edges, e)
			}
		}
		res.Nodes = kept
		res.Edges = edges
	}
	return toolJSON(res), true, len(res.Nodes)
}

func parseNeighborhoodArgs(args map[string]any) (substrate.NeighborhoodInput, string) {
	var in substrate.NeighborhoodInput
	if len(args) > 0 {
		buf, err := json.Marshal(args)
		if err != nil {
			return in, err.Error()
		}
		if err := strictjson.DecodeBytes(buf, &in, false); err != nil {
			return in, fmt.Sprintf("neighborhood: %v. accepted keys: %s", err, strings.Join(strictjson.Keys(substrate.NeighborhoodInput{}), ", "))
		}
	}
	in.Q = strings.TrimSpace(in.Q)
	if len(in.Seeds) == 0 && in.Q == "" {
		return in, "neighborhood needs seeds or q"
	}
	if in.Hops < 0 || in.Hops > neighborhoodMaxHops {
		return in, fmt.Sprintf("hops must be between 1 and %d", neighborhoodMaxHops)
	}
	if in.SeedK < 0 {
		return in, "seedK must be positive"
	}
	if in.Limit < 0 {
		return in, "limit must be positive"
	}
	if in.Mode != "" && in.Mode != substrate.SearchLexical && in.Mode != substrate.SearchSemantic && in.Mode != substrate.SearchHybrid {
		return in, fmt.Sprintf("mode %q must be lexical, semantic, or hybrid", in.Mode)
	}
	return in, ""
}
