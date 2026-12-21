package scope

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/vocabulary"
)

// A rule's WHERE holds it to the records of its kinds that match (decision
// 0342). A rule without one reaches its kinds whole, as before; a rule with
// one reaches nothing whole, so Reaches and Covers never answer for it and
// every door that reads or writes a kind whole refuses what only such a rule
// allows. The doors that hold a record to it (a get, a list of the kind
// alone, the feed, a put, a patch and a delete) ask Conditions.
//
// The grammar is the list filter's, narrowed to what a write can be checked
// against and a read can be narrowed by before it pages: record ids, and per
// property `eq` or `in`, every condition at once. A string beginning with `$`
// is a variable, never a literal: VarMe is the one there is, and a rule
// naming another is refused, so a variable added later (the person a
// delegation acts for) is never read as a value by a reader that predates it.

// VarMe is the person the request acts for: their actor's record path.
const VarMe = "$me"

// ErrWhere is the refusal of a where that does not read.
var ErrWhere = errors.New("where")

// Where is a rule's condition on the records it reaches: every condition at
// once. It names at least one.
type Where struct {
	IDs        []string
	Properties map[string]Cond
}

// Cond is one property's condition: Eq, or In, never both.
type Cond struct {
	Eq any
	In []any
}

// whereKeys and condKeys are the closed key sets of the stored shape.
var (
	whereKeys = []string{"ids", "properties"}
	condKeys  = []string{"eq", "in"}
)

// ParseWhere reads a stored `where`. It refuses a key it does not know, a
// condition other than eq or in, a value that is no string, and a variable
// other than VarMe: a where that does not read reaches nothing, never more.
func ParseWhere(raw any) (*Where, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: a rule's where is an object of ids and properties", ErrWhere)
	}
	for k := range m {
		if !slices.Contains(whereKeys, k) {
			return nil, fmt.Errorf("%w: a rule's where takes ids and properties, not %q", ErrWhere, k)
		}
	}
	w := &Where{}
	if v, named := m["ids"]; named {
		list, ok := v.([]any)
		if !ok || len(list) == 0 {
			return nil, fmt.Errorf("%w: where.ids is a list of record ids", ErrWhere)
		}
		for _, item := range list {
			id, ok := item.(string)
			if !ok || id == "" || strings.HasPrefix(id, "$") {
				return nil, fmt.Errorf("%w: where.ids names record ids, not %v", ErrWhere, item)
			}
			w.IDs = append(w.IDs, id)
		}
	}
	if v, named := m["properties"]; named {
		props, ok := v.(map[string]any)
		if !ok || len(props) == 0 {
			return nil, fmt.Errorf("%w: where.properties maps a property to {eq} or {in}", ErrWhere)
		}
		w.Properties = make(map[string]Cond, len(props))
		for name, rc := range props {
			c, err := parseCond(name, rc)
			if err != nil {
				return nil, err
			}
			w.Properties[name] = c
		}
	}
	if len(w.IDs) == 0 && len(w.Properties) == 0 {
		return nil, fmt.Errorf("%w: a rule's where names at least one condition; leave it out to reach the kinds whole", ErrWhere)
	}
	return w, nil
}

func parseCond(name string, raw any) (Cond, error) {
	m, ok := raw.(map[string]any)
	if !ok || len(m) != 1 {
		return Cond{}, fmt.Errorf("%w: where.properties.%s is {eq: value} or {in: [values]}", ErrWhere, name)
	}
	for k := range m {
		if !slices.Contains(condKeys, k) {
			return Cond{}, fmt.Errorf("%w: where.properties.%s takes eq or in, not %q", ErrWhere, name, k)
		}
	}
	if v, named := m["eq"]; named {
		if err := checkValue(name, v); err != nil {
			return Cond{}, err
		}
		return Cond{Eq: v}, nil
	}
	list, ok := m["in"].([]any)
	if !ok || len(list) == 0 {
		return Cond{}, fmt.Errorf("%w: where.properties.%s.in is a list of values", ErrWhere, name)
	}
	for _, v := range list {
		if err := checkValue(name, v); err != nil {
			return Cond{}, err
		}
	}
	return Cond{In: list}, nil
}

// checkValue holds a condition's value to a string: a reference's record
// path, an enum's value or a string's. Numbers and booleans wait for a
// declared shape that can hold them beside a string.
func checkValue(name string, v any) error {
	x, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: where.properties.%s compares a string, not %v", ErrWhere, name, v)
	}
	if strings.HasPrefix(x, "$") && x != VarMe {
		return fmt.Errorf("%w: where.properties.%s names %s, and %s is the one variable there is", ErrWhere, name, x, VarMe)
	}
	return nil
}

// Stored is w in the shape a role's record stores it.
func (w Where) Stored() map[string]any {
	out := map[string]any{}
	if len(w.IDs) > 0 {
		ids := make([]any, len(w.IDs))
		for i, id := range w.IDs {
			ids[i] = id
		}
		out["ids"] = ids
	}
	if len(w.Properties) > 0 {
		props := make(map[string]any, len(w.Properties))
		for name, c := range w.Properties {
			if c.In != nil {
				props[name] = map[string]any{"in": slices.Clone(c.In)}
			} else {
				props[name] = map[string]any{"eq": c.Eq}
			}
		}
		out["properties"] = props
	}
	return out
}

// CheckRule refuses a rule whose where its kinds cannot carry: a rule with a
// where names each kind exactly, never a glob or a trait, so what it holds to
// is a property every kind it names declares (which the engine checks
// against the declarations when the role is written).
func CheckRule(rule Rule) error {
	if rule.Where == nil {
		return nil
	}
	for _, k := range rule.Kinds {
		if vocabulary.IsTypeGlob(k) {
			return fmt.Errorf("%w: a rule with a where names its kinds exactly, not %s", ErrWhere, k)
		}
		if _, trait := traitOf(k); trait {
			return fmt.Errorf("%w: a rule with a where names its kinds exactly, not the trait pattern %s", ErrWhere, k)
		}
	}
	return nil
}

// UsesMe reports whether w names VarMe.
func (w Where) UsesMe() bool {
	for _, c := range w.Properties {
		if c.Eq == VarMe || slices.Contains(c.In, any(VarMe)) {
			return true
		}
	}
	return false
}

// Bind is w with VarMe replaced by me, the record path of the actor of the
// person the request acts for. It answers false when w names VarMe and the
// request acts for nobody: such a where matches nothing.
func (w Where) Bind(me string) (Where, bool) {
	if !w.UsesMe() {
		return w, true
	}
	if me == "" {
		return Where{}, false
	}
	out := Where{IDs: w.IDs, Properties: make(map[string]Cond, len(w.Properties))}
	for name, c := range w.Properties {
		if c.Eq == VarMe {
			c.Eq = me
		}
		if c.In != nil {
			in := slices.Clone(c.In)
			for i, v := range in {
				if v == VarMe {
					in[i] = me
				}
			}
			c.In = in
		}
		out.Properties[name] = c
	}
	return out, true
}

// Matches reports whether a record with id and the stored properties props
// meets every condition of w, which Bind has bound. A reference is compared
// by the record path it stores, in its `~` spelling, so spellings are the
// repository's own names; a property that holds a list never matches.
func (w Where) Matches(id string, props map[string]any, spellings ...string) bool {
	if len(w.IDs) > 0 && !slices.Contains(w.IDs, id) {
		return false
	}
	for name, c := range w.Properties {
		have, ok := props[name]
		if !ok || have == nil {
			return false
		}
		want := c.In
		if want == nil {
			want = []any{c.Eq}
		}
		if !slices.ContainsFunc(want, func(v any) bool { return sameValue(have, v, spellings) }) {
			return false
		}
	}
	return true
}

// sameValue compares a stored value with a condition's: a reference by its
// path, a string exactly.
func sameValue(have, want any, spellings []string) bool {
	if path, ok := storedPath(have); ok {
		w, ok := want.(string)
		return ok && vocabulary.LocalizeRef(path, spellings...) == vocabulary.LocalizeRef(w, spellings...)
	}
	h, ok := have.(string)
	return ok && h == want
}

// storedPath is the record path a stored reference value names: the `ref`
// of the stored object.
func storedPath(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	path, ok := m[vocabulary.ReferenceValueKey].(string)
	return path, ok && path != ""
}

// Conditions are the wheres of the rules that let verb reach records of
// kind, write including read, each naming kind exactly, with their record
// paths in the repository's `~` spelling. None for an admin, who reaches
// every kind whole; none for a control kind or sign-in material, which no
// rule with a where reaches; none for a write of an actor or a role, which
// is the fixed check's.
func (r Roles) Conditions(verb Verb, kind Kind) []Where {
	if r.Admin() || kind.Control || vocabulary.AuthKinds[kind.Ref] {
		return nil
	}
	if verb == Write && (kind.Ref == vocabulary.CoreKind("actor") || kind.Ref == vocabulary.CoreKind("role")) {
		return nil
	}
	var out []Where
	for _, role := range r.roles {
		for _, rule := range role.Rules {
			if whole(rule) || !ruleAllows(rule, verb) || CheckRule(rule) != nil {
				continue
			}
			if slices.ContainsFunc(rule.Kinds, func(p string) bool { return r.resolve(p) == kind.Ref }) {
				out = append(out, r.localized(*rule.Where))
			}
		}
	}
	return out
}

// localized is w with every record path it names in the `~` spelling.
func (r Roles) localized(w Where) Where {
	out := Where{IDs: w.IDs}
	if w.Properties != nil {
		out.Properties = make(map[string]Cond, len(w.Properties))
		for name, c := range w.Properties {
			if s, ok := c.Eq.(string); ok {
				c.Eq = vocabulary.LocalizeRef(s, r.spellings...)
			}
			if c.In != nil {
				in := slices.Clone(c.In)
				for i, v := range in {
					if s, ok := v.(string); ok {
						in[i] = vocabulary.LocalizeRef(s, r.spellings...)
					}
				}
				c.In = in
			}
			out.Properties[name] = c
		}
	}
	return out
}

// Spellings are the repository's names that spell `~`.
func (r Roles) Spellings() []string { return slices.Clone(r.spellings) }

// Equal reports whether two wheres hold the same conditions.
func (w Where) Equal(o Where) bool {
	if !slices.Equal(w.IDs, o.IDs) || len(w.Properties) != len(o.Properties) {
		return false
	}
	for name, a := range w.Properties {
		b, ok := o.Properties[name]
		if !ok || a.Eq != b.Eq || !slices.Equal(a.In, b.In) {
			return false
		}
	}
	return true
}
