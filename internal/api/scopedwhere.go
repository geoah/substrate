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
	reg, err := s.kinds(ctx)
	if err != nil {
		return nil, err
	}
	me := ""
	if id, err := s.personActor(ctx); err != nil {
		return nil, err
	} else if id != "" {
		me = vocabulary.RecordPath(kindActorRow, id)
	}
	ws = combineSimpleRules(ws)
	covered := false
	for _, w := range ws {
		if len(ws) > 1 && !namesConditions(q.Filter, w) {
			continue
		}
		covered = true
		f, ok, err := s.narrowWhere(q.Filter, w, reg[s.local(kind)], me)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		rest := make(map[string]substrate.Cond)
		for name, c := range f.Properties {
			if _, held := w.Properties[name]; !held {
				rest[name] = c
			}
		}
		if err := s.checkReferenceFilters(ctx, f.Kinds, rest); err != nil {
			return nil, err
		}
		q.Filter = f
		page, err := s.inner.List(ctx, q)
		if err != nil {
			return nil, err
		}
		return s.cutPage(ctx, page)
	}
	if covered {
		return noneReached(q)
	}
	return nil, fmt.Errorf("%w: your roles reach %s through several wheres; name the records one of them reaches in the list's filter",
		substrate.ErrForbidden, kind)
}

// Combine only alternatives on one field. Combining conditions on two
// fields independently would admit pairs that no rule grants.
func combineSimpleRules(ws []scope.Where) []scope.Where {
	if len(ws) < 2 {
		return ws
	}
	var ids []string
	var prop string
	var values []any
	for _, w := range ws {
		switch {
		case len(w.Properties) == 0 && len(values) == 0:
			ids = append(ids, w.IDs...)
		case len(w.Properties) == 1 && len(w.IDs) == 0 && len(ids) == 0:
			for name, c := range w.Properties {
				if len(values) > 0 && name != prop {
					return ws
				}
				prop = name
				values = append(values, conditionChoices(c)...)
			}
		default:
			return ws
		}
	}
	if len(ids) > 0 {
		return []scope.Where{{IDs: ids}}
	}
	return []scope.Where{{Properties: map[string]scope.Cond{prop: {In: values}}}}
}

func conditionChoices(c scope.Cond) []any {
	if c.In != nil {
		return c.In
	}
	return []any{c.Eq}
}

func namesConditions(f substrate.Filter, w scope.Where) bool {
	if len(w.IDs) > 0 && len(f.IDs) == 0 {
		return false
	}
	for name := range w.Properties {
		if _, named := f.Properties[name]; !named {
			return false
		}
	}
	return true
}

// narrowWhere tries one complete rule against the original filter. An empty
// intersection leaves the caller free to try the next rule.
func (s *scopedDataset) narrowWhere(f substrate.Filter, w scope.Where, k substrate.KindInfo, me string) (substrate.Filter, bool, error) {
	if len(w.IDs) > 0 {
		if len(f.IDs) == 0 {
			f.IDs = w.IDs
		} else {
			f.IDs = slices.DeleteFunc(slices.Clone(f.IDs), func(id string) bool { return !slices.Contains(w.IDs, id) })
			if len(f.IDs) == 0 {
				return f, false, nil
			}
		}
	}
	props := make(map[string]substrate.Cond, len(f.Properties)+len(w.Properties))
	for name, c := range f.Properties {
		props[name] = c
	}
	spellings := s.inner.Repository().LocalNames()
	for name, held := range w.Properties {
		pin, ref := referenceProperty(k, name)
		allowed := slices.Clone(conditionChoices(held))
		if ref {
			for i, v := range allowed {
				if path, ok := v.(string); ok {
					allowed[i] = vocabulary.LocalizeRef(path, spellings...)
				}
			}
		}
		if asked, named := props[name]; named {
			values, ok := eqOrIn(asked)
			if !ok {
				return f, false, fmt.Errorf("%w: your roles hold a list of %s to %s, which the list filters by eq or in alone", substrate.ErrForbidden, f.Kinds[0], name)
			}
			var kept []any
			for _, v := range values {
				if path, ok := v.(string); ok && ref {
					if path == substrate.FilterMe && pin == kindActorRow {
						path = me
					}
					v = vocabulary.LocalizeRef(path, spellings...)
				}
				if slices.Contains(allowed, v) {
					kept = append(kept, v)
				}
			}
			if len(kept) == 0 {
				return f, false, nil
			}
			allowed = kept
		}
		props[name] = substrate.Cond{In: allowed}
	}
	f.Properties = props
	return f, true, nil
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
