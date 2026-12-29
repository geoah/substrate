package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A MAPPING'S WHERE (#581, record 0118). `where:` narrows which records of the
// source kind a mapping covers, in the filter grammar's condition objects. A
// record outside it is treated the way a tombstoned source is: its own write
// resolves and mints no subject, recompute reads nothing from it, and it
// counts as no source for the orphan mark. Its subject pointer is left as it
// stands, because only merge and split move a subject slot; a record that
// comes back inside the where projects onto the same subject again.

// covers reports whether a mapping covers one source row. The conditions are
// compiled by the records route's own filter compiler (query.go condProp) and
// asked of the row as a one-row relation, so a where means exactly what the
// same `filter.properties` would mean on a list. The row may be one this
// transaction has not stored yet: the source's own write asks before the fold.
func (t *txn) covers(m *vocabulary.Mapping, srcTy *vocabulary.Kind, row *erow) (bool, error) {
	if len(m.Where) == 0 {
		return true, nil
	}
	props, err := json.Marshal(whereProps(m, row.Props))
	if err != nil {
		return false, err
	}
	states := row.States
	if states == nil {
		states = map[string]string{}
	}
	rawStates, err := json.Marshal(states)
	if err != nil {
		return false, err
	}
	b := &builder{rowProps: whereProps(m, row.Props), tx: t}
	relation := `SELECT ` + b.arg(string(props)) + `::jsonb AS props, ` +
		b.arg(string(rawStates)) + `::jsonb AS states, ` +
		b.arg(row.Title) + `::text AS title, ` +
		b.arg(row.At) + `::timestamptz AS at, ` +
		b.arg(row.EndsAt) + `::timestamptz AS ends_at, ` +
		b.arg(row.DueAt) + `::timestamptz AS due_at`
	if err := t.whereClauses(b, m, srcTy); err != nil {
		return false, err
	}
	var ok bool
	err = t.row(`SELECT EXISTS (SELECT 1 FROM (`+relation+`) AS r WHERE `+strings.Join(b.where, " AND ")+`)`,
		b.args...).Scan(&ok)
	return ok, err
}

// whereClauses compiles a mapping's where onto b.
func (t *txn) whereClauses(b *builder, m *vocabulary.Mapping, srcTy *vocabulary.Kind) error {
	for _, name := range m.WhereOrder {
		refuse := func(err error) error {
			// Every refusal here is the declaration's, whichever helper
			// raised it, so every one answers as a validation error.
			if !errors.Is(err, substrate.ErrValidation) {
				err = fmt.Errorf("%w: %w", substrate.ErrValidation, err)
			}
			return fmt.Errorf("%s %s: data.where.%s: %w", vocabulary.DocRecordMapping, m.Identity(), name, err)
		}
		// The filter grammar reads these names as the record's own column
		// before any declared property, and the one-row relation has no such
		// column: a declared `updatedAt` would mean the record's updated_at
		// here as it does on a list, which the source row cannot answer.
		if col, _ := columnFor(name); col != "" && !whereColumns[col] {
			return refuse(fmt.Errorf("%w: the filter grammar reads %s as the record's own %s column, not the declared property, and a where cannot read that column",
				substrate.ErrValidation, name, col))
		}
		clauses := len(b.where)
		if err := t.ds.condProp(t.ctx, t.tx, b, []*vocabulary.Kind{srcTy}, name, m.Where[name]); err != nil {
			return refuse(err)
		}
		// A condition that compiles to no clause (`eq: null`, `in: []`, an
		// empty prefix) would be dropped without a word, and a where of only
		// such conditions would be no predicate at all.
		if len(b.where) == clauses {
			return refuse(fmt.Errorf("%w: the condition carries no operator that applies to %s", substrate.ErrValidation, name))
		}
	}
	return nil
}

// coveredIDs is covers for many stored records of one mapping's source kind,
// in one statement. A quantity compares in the unit its own row stores, so a
// where that reads one asks about each record alone.
func (t *txn) coveredIDs(m *vocabulary.Mapping, srcTy *vocabulary.Kind, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, name := range m.WhereOrder {
		if p, ok := srcTy.Prop(name); !ok || p.Datatype != vocabulary.DatatypeQuantity {
			continue
		}
		for _, id := range ids {
			row, err := t.loadRow(eref{Kind: m.From, ID: id}, false)
			if err != nil {
				return nil, err
			}
			if row == nil {
				continue
			}
			if out[id], err = t.covers(m, srcTy, row); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	b := &builder{tx: t}
	relation := `SELECT id, props, states, title, at, ends_at, due_at FROM records WHERE kind = ` +
		b.arg(m.From) + ` AND id = ANY(` + b.arg(ids) + `::text[])`
	if err := t.whereClauses(b, m, srcTy); err != nil {
		return nil, err
	}
	rows, err := t.query(`SELECT r.id FROM (`+relation+`) AS r WHERE `+strings.Join(b.where, " AND "), b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// whereColumns are the record columns the one-row relation in covers
// selects, so the only columns a where can read.
var whereColumns = map[string]bool{"title": true, "at": true, "ends_at": true, "due_at": true}

// whereProps is the part of a source row's properties a where reads: only
// the names it declares. The source's own write asks covers before its
// secrets are sealed, and the loader refuses a sensitive name in a where, so
// binding only these keeps every secret value out of the query.
func whereProps(m *vocabulary.Mapping, props map[string]any) map[string]any {
	out := make(map[string]any, len(m.WhereOrder))
	for _, name := range m.WhereOrder {
		if v, ok := props[name]; ok {
			out[name] = v
		}
	}
	return out
}

// checkMappingWhere compiles every where in the candidate registry, changed
// or not, because whether one compiles also depends on its `from` and on that
// kind's declaration, so a condition the filter grammar refuses (an ordering on a
// reference, `match` on a number, a value that is not the property's type)
// fails the apply that declares it and not every later write of its source
// kind.
func (t *txn) checkMappingWhere(cand *vocabulary.Registry) error {
	for _, m := range cand.Mappings() {
		if len(m.Where) == 0 {
			continue
		}
		fromTy, ok := cand.ByIdentity(m.From)
		if !ok {
			continue // the loader already refused the mapping naming it
		}
		if _, err := t.covers(m, fromTy, &erow{Kind: m.From}); err != nil {
			return err
		}
	}
	return nil
}

// coveredSites drops the sites whose source record is a tombstone, or one a
// mapping's where no longer covers. A mapping with no where reads no row.
func (t *txn) coveredSites(sites []sourceSite, mappings []*vocabulary.Mapping) ([]sourceSite, error) {
	sites = slices.DeleteFunc(sites, func(c sourceSite) bool { return c.deleted })
	for _, m := range mappings {
		if len(m.Where) == 0 {
			continue
		}
		slot := sourceSlot{m.From, m.Property}
		var ids []string
		for _, c := range sites {
			if (sourceSlot{c.typ, c.rel}) == slot {
				ids = append(ids, c.id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		srcTy, err := t.resolveType(m.From)
		if err != nil {
			return nil, err
		}
		covered, err := t.coveredIDs(m, srcTy, ids)
		if err != nil {
			return nil, err
		}
		sites = slices.DeleteFunc(sites, func(c sourceSite) bool {
			return (sourceSlot{c.typ, c.rel}) == slot && !covered[c.id]
		})
	}
	return sites, nil
}

// uncoveredSource is the subject hop's refusal for a source record outside
// its mapping's where that has no subject stored: the hop never mints for a
// record the mapping does not cover.
func uncoveredSource(src *erow, m *vocabulary.Mapping) error {
	return fmt.Errorf("%w: reference names %s, which mapping %s does not cover (its where), so it describes no %s",
		substrate.ErrValidation, vocabulary.RecordPath(src.Kind, src.ID), m.Identity(), m.To)
}
