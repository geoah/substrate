package api

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A kind a person's roles reach only through rules with a where (decision
// 0342) is ROW-GATED in their view, as the kinds the agent verbs reach are:
// a get answers a record that matches, a list names the kind alone and is
// narrowed by the where before the engine pages, the feed shows the rows
// that match now, and every read that has no row to narrow by (a search, a
// window, an aggregate, a list of every kind) leaves the kind out or refuses
// it. A put, a patch and a delete pass to the engine, which holds the record
// to the where as it was and as it becomes.

// wheres are the wheres a person's roles reach kind through for verb, `$me`
// bound to their own actor, when their roles do not reach it whole; none in
// an app's view, for a kind the registry does not hold, and for the kinds
// the agent verbs and the device rule already read row by row.
func (s *scopedDataset) wheres(ctx context.Context, kind string, verb scope.Verb) ([]scope.Where, error) {
	kind = s.local(kind)
	p, ok := s.grant.(personReach)
	if !ok || s.rowKind(kind) || s.devicesHeld(kind) {
		return nil, nil
	}
	reg, err := s.kinds(ctx)
	if err != nil {
		return nil, err
	}
	k, held := reg[kind]
	if !held {
		return nil, nil
	}
	sk := scopeKindOf(kind, k)
	if p.roles.Reaches(verb, sk) {
		return nil, nil
	}
	conds := p.roles.Conditions(verb, sk)
	if len(conds) == 0 {
		return nil, nil
	}
	me := ""
	if id, err := s.personActor(ctx); err != nil {
		return nil, err
	} else if id != "" {
		me = vocabulary.RecordPath(kindActorRow, id)
	}
	out := make([]scope.Where, 0, len(conds))
	for _, c := range conds {
		if bound, ok := c.Bind(me); ok && !slices.ContainsFunc(out, bound.Equal) {
			out = append(out, bound)
		}
	}
	return out, nil
}

// whereGated reports whether kind is read row by row by a where.
func (s *scopedDataset) whereGated(ctx context.Context, kind string) (bool, error) {
	ws, err := s.wheres(ctx, kind, scope.Read)
	return len(ws) > 0, err
}

// whereVisible is the row rule of a kind gated by a where: the record
// matches one of them.
func (s *scopedDataset) whereVisible(ctx context.Context, rec *substrate.Record) (bool, error) {
	ws, err := s.wheres(ctx, s.local(rec.Kind), scope.Read)
	if err != nil {
		return false, err
	}
	spellings := s.inner.Repository().LocalNames()
	return slices.ContainsFunc(ws, func(w scope.Where) bool {
		return w.Matches(rec.ID, rec.Properties, spellings...)
	}), nil
}

// listWhere is the list of one kind gated by a where: the query narrowed by
// the where, so a page, its cursor and a count pass over nothing else. A
// list is held to one where; a person whose rules reach the kind through
// several lists it by naming, in their own filter, the records one of them
// reaches. A condition the list names on a property the where holds keeps
// the values the two share.
func (s *scopedDataset) listWhere(ctx context.Context, q substrate.Query) (*substrate.Page, error) {
	kind := q.Filter.Kinds[0]
	ws, err := s.wheres(ctx, kind, scope.Read)
	if err != nil {
		return nil, err
	}
	if q.Filter.Referencing != nil {
		return nil, fmt.Errorf("%w: a list of %s, which your roles reach record by record, takes no referencing filter", substrate.ErrForbidden, kind)
	}
	if err := s.holdReferencedBy(ctx, q.Filter.ReferencedBy, false); err != nil {
		return nil, err
	}
	w, err := s.whereFor(q.Filter, ws)
	if err != nil {
		return nil, err
	}
	if len(w.IDs) > 0 {
		ids := w.IDs
		if len(q.Filter.IDs) > 0 {
			ids = slices.DeleteFunc(slices.Clone(q.Filter.IDs), func(id string) bool { return !slices.Contains(w.IDs, id) })
		}
		if len(ids) == 0 {
			return noneReached(q)
		}
		q.Filter.IDs = ids
	}
	props := make(map[string]substrate.Cond, len(q.Filter.Properties)+len(w.Properties))
	rest := make(map[string]substrate.Cond, len(q.Filter.Properties))
	for name, c := range q.Filter.Properties {
		props[name] = c
		if _, held := w.Properties[name]; !held {
			rest[name] = c
		}
	}
	spellings := s.inner.Repository().LocalNames()
	me := ""
	if id, err := s.personActor(ctx); err != nil {
		return nil, err
	} else if id != "" {
		me = vocabulary.RecordPath(kindActorRow, id)
	}
	for name, held := range w.Properties {
		allowed := held.In
		if allowed == nil {
			allowed = []any{held.Eq}
		}
		if asked, named := props[name]; named {
			values, ok := eqOrIn(asked)
			if !ok {
				return nil, fmt.Errorf("%w: your roles hold a list of %s to %s, which the list filters by eq or in alone", substrate.ErrForbidden, kind, name)
			}
			var kept []any
			for _, v := range values {
				if v == substrate.FilterMe {
					v = me
				}
				if slices.ContainsFunc(allowed, func(a any) bool { return sameCondValue(v, a, spellings) }) {
					kept = append(kept, v)
				}
			}
			if len(kept) == 0 {
				return noneReached(q)
			}
			allowed = kept
		}
		props[name] = substrate.Cond{In: allowed}
	}
	if err := s.checkReferenceFilters(ctx, q.Filter.Kinds, rest); err != nil {
		return nil, err
	}
	q.Filter.Properties = props
	page, err := s.inner.List(ctx, q)
	if err != nil {
		return nil, err
	}
	return s.cutPage(ctx, page)
}

// whereFor is the one where a list is held to: the only one, or the one
// whose every condition the list's own filter already names.
func (s *scopedDataset) whereFor(f substrate.Filter, ws []scope.Where) (scope.Where, error) {
	if len(ws) == 1 {
		return ws[0], nil
	}
	for _, w := range ws {
		covered := len(w.IDs) == 0 || len(f.IDs) > 0
		for name := range w.Properties {
			if _, named := f.Properties[name]; !named {
				covered = false
			}
		}
		if covered {
			return w, nil
		}
	}
	return scope.Where{}, fmt.Errorf("%w: your roles reach %s through several wheres; name the records one of them reaches in the list's filter",
		substrate.ErrForbidden, f.Kinds[0])
}

// eqOrIn are the values a condition names by eq or in, false for any other
// operator.
func eqOrIn(c substrate.Cond) ([]any, bool) {
	if c.Prefix != "" || c.Gt != nil || c.Gte != nil || c.Lt != nil || c.Lte != nil ||
		c.Contains != nil || c.Exists != nil || c.Match != "" {
		return nil, false
	}
	values := slices.Clone(c.In)
	if c.Eq != nil {
		values = append(values, c.Eq)
	}
	return values, len(values) > 0
}

// sameCondValue compares two condition values, a record path in its `~`
// spelling.
func sameCondValue(a, b any, spellings []string) bool {
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return vocabulary.LocalizeRef(as, spellings...) == vocabulary.LocalizeRef(bs, spellings...)
	}
	return a == b
}

// whereWrites reports whether a person writes records of kind through a
// where, which the engine holds each write to. Their write is passed on
// with each property a where holds to `$me` and the write names as `me`
// spelled as their actor, and the properties the wheres hold left out of
// the check that a reference names a kind they read: the engine refuses
// any value the where does not admit.
func (s *scopedDataset) whereWrites(ctx context.Context, kind string, props map[string]any) (bool, []string, error) {
	ws, err := s.wheres(ctx, kind, scope.Write)
	if err != nil || len(ws) == 0 {
		return false, nil, err
	}
	me := ""
	if id, err := s.personActor(ctx); err != nil {
		return false, nil, err
	} else if id != "" {
		me = vocabulary.RecordPath(kindActorRow, id)
	}
	var held []string
	for _, w := range ws {
		for name, c := range w.Properties {
			if !slices.Contains(held, name) {
				held = append(held, name)
			}
			if me != "" && props[name] == substrate.FilterMe && (c.Eq == me || slices.Contains(c.In, any(me))) {
				props[name] = me
			}
		}
	}
	return true, held, nil
}

// without is props less the names held, a copy only where it differs.
func without(props map[string]any, held []string) map[string]any {
	if len(held) == 0 || len(props) == 0 {
		return props
	}
	out := make(map[string]any, len(props))
	for name, v := range props {
		if !slices.Contains(held, name) {
			out[name] = v
		}
	}
	return out
}

// whereTargetVisible reports whether a reference value names a record of a
// kind gated by a where that the person reads: the record exists and matches
// one of the wheres. A record they do not read is refused as any reference
// to a kind they do not read is, so the answer does not say it exists.
func (s *scopedDataset) whereTargetVisible(ctx context.Context, kind, value string) (bool, error) {
	if gated, err := s.whereGated(ctx, kind); err != nil || !gated {
		return false, err
	}
	id := value
	if k, rest, ok := vocabulary.SplitRecordPath(value); ok {
		if s.local(k) != kind {
			return false, nil
		}
		id = rest
	}
	rec, err := s.inner.Get(ctx, kind, id)
	if errors.Is(err, substrate.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.whereVisible(ctx, rec)
}
