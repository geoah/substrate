package catalog

import (
	"reflect"
	"slices"

	"github.com/geoah/substrate/internal/reach"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The REACH of a closure (decision 0215) is every kind its code touches
// once installed: what its functions and agents read and write, the kinds
// its triggers watch, and the source and target of its mappings. An
// approval holds it to the scopes it approves (internal/appsetup), and an
// upgrade from the publisher waits for the owner when it grows
// (ReachGrows), so what the page said a package's code reaches stays true
// for as long as the package is installed.

// Reach is one kind, or one glob over kinds as the grant grammar spells it,
// that a closure's code reads or writes, with what reaches it.
type Reach = reach.Entry

// ReachBy identifies the declaration that reaches a kind.
type ReachBy = reach.By

// AgentFact is one agent a closure ships: the kinds it reads and writes, as
// its `permissions` declare them, each a kind or a glob. ResolvedReach adds
// the reach of its function tools and subagents.
type AgentFact struct {
	ID     string
	Reads  []string
	Writes []string
}

// MappingFact is one mapping a closure ships: it reads its source kind and
// writes its target.
type MappingFact struct {
	ID   string
	From string
	To   string
}

// Agents are the agents the closure ships, in document order.
func (b *Bundle) Agents() []AgentFact { return b.agents }

// Mappings are the mappings the closure ships, in document order, the
// suggested ones among them: one lands as soon as its source package is
// held, under the same approval.
func (b *Bundle) Mappings() []MappingFact { return b.mappings }

// Reach is the closure's direct grants. Approval uses ResolvedReach to include
// callees outside the closure against the candidate and installed declarations.
func (b *Bundle) Reach() []Reach { return b.reach }

// readReach fills b.reach from the facts readFacts read.
func (b *Bundle) readReach() {
	var out []Reach
	add := func(pattern string, write bool, by ReachBy) {
		if pattern == "" {
			return
		}
		i := slices.IndexFunc(out, func(r Reach) bool { return r.Pattern == pattern && r.Write == write })
		if i < 0 {
			out = append(out, Reach{Pattern: pattern, Write: write})
			i = len(out) - 1
		}
		if !slices.Contains(out[i].By, by) {
			out[i].By = append(out[i].By, by)
		}
	}
	for _, f := range b.functions {
		by := ReachBy{Type: vocabulary.DocFunction, ID: f.ID}
		for _, k := range f.Reads {
			add(k, false, by)
		}
		for _, k := range f.Writes {
			add(k, true, by)
		}
	}
	for _, a := range b.agents {
		by := ReachBy{Type: vocabulary.DocAgent, ID: a.ID}
		for _, k := range a.Reads {
			add(k, false, by)
		}
		for _, k := range a.Writes {
			add(k, true, by)
		}
	}
	for _, m := range b.mappings {
		by := ReachBy{Type: vocabulary.DocRecordMapping, ID: m.ID}
		add(m.From, false, by)
		add(m.To, true, by)
	}
	for _, t := range b.triggers {
		by := ReachBy{Type: vocabulary.KindName(vocabulary.TriggerKind), ID: t.ID}
		for _, k := range t.Kinds {
			add(k, false, by)
		}
	}
	b.reach = out
}

// ReachGrows is what candidate reaches that held does not: each of
// candidate's entries no entry of held covers, by the rule a scope covers a
// reach (scope.Covers: a write covers a read, a glob what it matches). Nil
// when the candidate reaches no further, which is what lets an upgrade
// from the publisher land without the owner (decision 0213); any entry
// means the upgrade waits for them.
func ReachGrows(held, candidate []Reach) []Reach {
	var out []Reach
	for _, r := range candidate {
		want := asScope(r)
		covered := slices.ContainsFunc(held, func(h Reach) bool { return scope.Covers(asScope(h), want, false) })
		if !covered {
			out = append(out, r)
		}
	}
	return out
}

func asScope(r Reach) scope.Scope {
	s := scope.Scope{Verb: scope.Read, Pattern: r.Pattern}
	if r.Write {
		s.Verb = scope.Write
	}
	return s
}

// ExecutionSurfaceGrows reports whether candidate widens execution or
// secret-delivery privileges beyond held: adding/widening function
// permissions.network hosts, bundle inputs (or inject: functions), bundle
// Python modules, or OAuth2 endpoints / featureScopes.
func ExecutionSurfaceGrows(old, candidate *Bundle) bool {
	if candidate == nil {
		return false
	}
	return functionNetworkGrows(old, candidate) || bundleSurfaceGrows(old, candidate)
}

func functionNetworkGrows(old, candidate *Bundle) bool {
	fnKind := vocabulary.CoreKind(vocabulary.DocFunction)
	oldNet := map[string]map[string]bool{}
	if old != nil {
		for _, d := range old.vocabularyDocs {
			if mstr(d, "kind") != fnKind {
				continue
			}
			hosts := map[string]bool{}
			for _, v := range mslice(mmap(mmap(d, "data"), "permissions"), "network") {
				if h, ok := v.(string); ok {
					hosts[h] = true
				}
			}
			oldNet[docID(d)] = hosts
		}
	}
	for _, d := range candidate.vocabularyDocs {
		if mstr(d, "kind") != fnKind {
			continue
		}
		perms := mmap(mmap(d, "data"), "permissions")
		rawNet, has := perms["network"]
		if !has {
			continue
		}
		nets, ok := rawNet.([]any)
		if !ok {
			return true
		}
		held := oldNet[docID(d)]
		for _, v := range nets {
			h, ok := v.(string)
			if !ok || !held[h] {
				return true
			}
		}
	}
	return false
}

func bundleSurfaceGrows(old, candidate *Bundle) bool {
	oldData := bundleData(old)
	nextData := bundleData(candidate)
	if len(nextData) == 0 {
		return false
	}
	if inputsGrow(oldData, nextData) || modulesGrow(oldData, nextData) {
		return true
	}
	return oauth2Grows(oldData, nextData)
}

func bundleData(b *Bundle) map[string]any {
	if b == nil {
		return nil
	}
	bundleKind := vocabulary.CoreKind(vocabulary.DocBundle)
	for _, d := range b.vocabularyDocs {
		if mstr(d, "kind") == bundleKind {
			return mmap(d, "data")
		}
	}
	return nil
}

func inputsGrow(oldData, nextData map[string]any) bool {
	rawNext, has := nextData["inputs"]
	if !has {
		return false
	}
	nextInputs, ok := rawNext.(map[string]any)
	if !ok {
		return true
	}
	oldInputs := mmap(oldData, "inputs")
	for name, rawNextIn := range nextInputs {
		rawOldIn, exists := oldInputs[name]
		if !exists {
			return true
		}
		oldIn, okOld := rawOldIn.(map[string]any)
		nextIn, okNext := rawNextIn.(map[string]any)
		if !okOld || !okNext {
			return true
		}
		if !reflect.DeepEqual(oldIn["kind"], nextIn["kind"]) || !reflect.DeepEqual(oldIn["inject"], nextIn["inject"]) {
			return true
		}
	}
	return false
}

func modulesGrow(oldData, nextData map[string]any) bool {
	rawNext, has := nextData["modules"]
	if !has {
		return false
	}
	nextMods, ok := rawNext.(map[string]any)
	if !ok {
		return true
	}
	oldMods := mmap(oldData, "modules")
	for name, nextSrc := range nextMods {
		oldSrc, exists := oldMods[name]
		if !exists || !reflect.DeepEqual(oldSrc, nextSrc) {
			return true
		}
	}
	return false
}

var oauthScalarKeys = []string{
	"clientInput",
	"authorizationEndpoint",
	"tokenEndpoint",
	"revocationEndpoint",
	"emailEndpoint",
	"emailProperty",
}

func oauth2Grows(oldData, nextData map[string]any) bool {
	rawNext, has := nextData["oauth2"]
	if !has {
		return false
	}
	nextOAuth, ok := rawNext.(map[string]any)
	if !ok {
		return true
	}
	if len(nextOAuth) == 0 {
		return false
	}
	oldOAuth := mmap(oldData, "oauth2")
	if len(oldOAuth) == 0 {
		return true
	}
	for _, k := range oauthScalarKeys {
		nextVal, exists := nextOAuth[k]
		if !exists || nextVal == nil {
			continue
		}
		if s, ok := nextVal.(string); ok && s == "" {
			continue
		}
		if !reflect.DeepEqual(oldOAuth[k], nextVal) {
			return true
		}
	}
	rawNextFS, hasFS := nextOAuth["featureScopes"]
	if !hasFS {
		return false
	}
	nextFS, ok := rawNextFS.(map[string]any)
	if !ok {
		return true
	}
	oldFS := mmap(oldOAuth, "featureScopes")
	for toggle, rawNextEntry := range nextFS {
		rawOldEntry, exists := oldFS[toggle]
		if !exists {
			return true
		}
		oldEntry, okOld := rawOldEntry.(map[string]any)
		nextEntry, okNext := rawNextEntry.(map[string]any)
		if !okOld || !okNext {
			return true
		}
		if featureScopeGrows(oldEntry, nextEntry) {
			return true
		}
	}
	return false
}

func featureScopeGrows(oldEntry, nextEntry map[string]any) bool {
	oldScopes := map[string]bool{}
	for _, v := range mslice(oldEntry, "scopes") {
		if s, ok := v.(string); ok {
			oldScopes[s] = true
		}
	}
	if rawNextScopes, has := nextEntry["scopes"]; has {
		nextScopes, ok := rawNextScopes.([]any)
		if !ok {
			return true
		}
		for _, v := range nextScopes {
			s, ok := v.(string)
			if !ok || !oldScopes[s] {
				return true
			}
		}
	}
	oldAccess := "read"
	if v, has := oldEntry["access"]; has && v != nil {
		s, ok := v.(string)
		if !ok {
			return true
		}
		if s != "" {
			oldAccess = s
		}
	}
	nextAccess := "read"
	if v, has := nextEntry["access"]; has && v != nil {
		s, ok := v.(string)
		if !ok {
			return true
		}
		if s != "" {
			nextAccess = s
		}
	}
	return oldAccess != nextAccess
}
