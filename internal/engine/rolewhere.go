package engine

// A RULE'S WHERE (decision 0342). A person whose roles reach a kind only
// through rules with a where writes a record of it when the record matches
// one of those wheres as it was and as it becomes: a create as it becomes, a
// delete as it was. The check runs on the merged row inside the write's
// transaction, after every other check has shaped it, so what is held is
// what lands. Only a put, a patch and a delete of one record hold a record
// to a where; every other door that writes asks authorizeWrite, which
// refuses what only a where allows.

import (
	"context"
	"fmt"
	"slices"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// recordRule is one person among a write's hands whose rules reach its kind
// only through wheres: the record must match one of them.
type recordRule struct {
	person    substrate.Actor
	wheres    []scope.Where
	spellings []string
}

// matches reports whether a row matches one of the person's wheres, `$me`
// read as the person's own actor.
func (r recordRule) matches(row *erow) bool {
	me := vocabulary.RecordPath(kindActor, actorID(r.person))
	for _, w := range r.wheres {
		bound, ok := w.Bind(me)
		if ok && bound.Matches(row.ID, row.Props, r.spellings...) {
			return true
		}
	}
	return false
}

// checkRecordRules holds a write of one record to every where held: the row
// before the write (nil for a create) and after it (nil for a delete) must
// each match. A record that did not match before is answered as missing,
// as the person's reads answer it; a write that would leave it unmatched is
// refused by a rule.
// hideUnmatched answers a record a hand's where does not reach as missing,
// right after the write loads it and before any other check reads it: a
// version, a state, a tombstone or a taken id would otherwise tell a person
// what their where hides. The write's own authorization runs where it did;
// a hand it refuses is refused there, so an error reading the wheres here
// hides nothing and decides nothing.
func (t *txn) hideUnmatched(ty *vocabulary.Kind, ref eref, existing *erow) error {
	if existing == nil || t.internal {
		return nil
	}
	held, err := t.authorizeRecordWrite(ty)
	if err != nil || len(held) == 0 {
		return nil
	}
	return t.checkRecordRules(held, ref, existing, nil)
}

func (t *txn) checkRecordRules(held []recordRule, ref eref, before, after *erow) error {
	for _, r := range held {
		if before != nil && !r.matches(before) {
			return fmt.Errorf("%w: record %s", substrate.ErrNotFound, ref.ID)
		}
		if after != nil && !r.matches(after) {
			return fmt.Errorf("%w: %w: %s may not write %s so: the rules of the roles they hold reach only the records their where matches",
				substrate.ErrForbidden, substrate.ErrNotPermitted, handWords(r.person), vocabulary.RecordPath(ref.Kind, ref.ID))
		}
	}
	return nil
}

// whereDatatypes are the property types a where compares: one string each,
// held the same in a stored row and in a condition. A state lives in its own
// column, a list or a map never matches, and a time compares as text
// nowhere else, so none of them is offered.
var whereDatatypes = []vocabulary.Datatype{
	vocabulary.DatatypeString, vocabulary.DatatypeEnum, vocabulary.DatatypeEmail,
	vocabulary.DatatypeReference,
}

// guardRoleWrite holds a role's rules to what the engine can answer: each
// where reads (scope.ParseWhere), names its kinds exactly, none of them a
// control kind or sign-in material, and compares only properties every one
// of its kinds declares, of a type it compares, with values of that type;
// `$me` only on a reference to the actor kind.
func (t *txn) guardRoleWrite(sp *applySpec, row *erow) error {
	if sp.ty.Identity != kindRole {
		return nil
	}
	rules, _ := row.Props["rules"].([]any)
	for i, raw := range rules {
		stored, _ := raw.(map[string]any)
		if stored == nil || stored["where"] == nil {
			continue
		}
		refuse := func(format string, args ...any) error {
			return fmt.Errorf("%w: rules[%d].where: %s", substrate.ErrValidation, i, fmt.Sprintf(format, args...))
		}
		w, err := scope.ParseWhere(stored["where"])
		if err != nil {
			return refuse("%v", err)
		}
		rule := scope.Rule{Kinds: anyStrings(stored["kinds"]), Where: w}
		if err := scope.CheckRule(rule); err != nil {
			return refuse("%v", err)
		}
		for _, k := range rule.Kinds {
			ty, err := t.resolveType(vocabulary.LocalizeRef(k, t.names()...))
			if err != nil {
				return refuse("%s: %v", k, err)
			}
			if t.reachKind(ty).Control {
				return refuse("%s is a control kind or sign-in material, which a where never reaches", k)
			}
			for name, c := range w.Properties {
				if err := whereComparable(ty, name, c); err != nil {
					return refuse("%s: %v", k, err)
				}
			}
		}
	}
	return nil
}

// whereComparable refuses a condition ty cannot answer.
func whereComparable(ty *vocabulary.Kind, name string, c scope.Cond) error {
	p, ok := ty.Prop(name)
	if !ok {
		return fmt.Errorf("declares no property %s", name)
	}
	if p.Repeated || p.Keyed || !slices.Contains(whereDatatypes, p.Datatype) {
		return fmt.Errorf("%s is not one string, enum or reference, which a where compares", name)
	}
	values := c.In
	if values == nil {
		values = []any{c.Eq}
	}
	for _, v := range values {
		switch {
		case v == scope.VarMe:
			if p.Datatype != vocabulary.DatatypeReference || p.To != kindActor {
				return fmt.Errorf("%s names %s, which is the person's actor: only a reference to %s takes it", name, scope.VarMe, kindActor)
			}
		case p.Datatype == vocabulary.DatatypeReference:
			s, isString := v.(string)
			if _, _, ok := vocabulary.SplitRecordPath(s); !isString || !ok {
				return fmt.Errorf("%s compares a reference by its record path, not %v", name, v)
			}
		}
	}
	return nil
}

// PutRole writes a role a repository holds beside the three that ship, as
// the engine's own write: rules of verbs over kinds, a rule's where among
// them (decision 0342). It is the operator's door and the tests'; on the
// network an admin writes the role record (admindoor.go, decision 0343). A
// shipped role is the engine's and is refused.
func (s *service) PutRole(ctx context.Context, repository, id, name, description string, rules []substrate.RoleRule) error {
	if slices.ContainsFunc(scope.ShippedRoles, func(r scope.ShippedRole) bool { return r.ID == id }) {
		return fmt.Errorf("%w: %s ships with the substrate and is the engine's to write", substrate.ErrValidation, id)
	}
	if len(rules) == 0 {
		return fmt.Errorf("%w: a role holds at least one rule", substrate.ErrValidation)
	}
	repo, err := s.repositoryByKey(ctx, repository)
	if err != nil {
		return err
	}
	ds, err := s.open(ctx, repo)
	if err != nil {
		return err
	}
	stored := make([]any, len(rules))
	for i, r := range rules {
		rule := map[string]any{"verbs": stringsToAny(r.Verbs), "kinds": stringsToAny(r.Kinds)}
		if r.Where != nil {
			rule["where"] = r.Where
		}
		stored[i] = rule
	}
	props := map[string]any{"name": name, "rules": stored}
	if description != "" {
		props["description"] = description
	}
	return ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		wasScoped, wasInternal := t.scoped, t.internal
		t.scoped, t.internal = false, true
		defer func() { t.scoped, t.internal = wasScoped, wasInternal }()
		_, err := t.put(substrate.PutInput{Kind: kindRole, ID: id, Properties: props})
		return err
	})
}
