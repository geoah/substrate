package engine

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// applySpec is the normalised shape both put and patch reduce to.
type applySpec struct {
	ty       *vocabulary.Kind
	id       string
	existing *erow
	op       substrate.Op

	title *string

	props       map[string]any
	labels      map[string]any
	annotations map[string]any

	at     *time.Time
	endsAt *time.Time
	dueAt  *time.Time
	// clearHot names the hot properties this write set to null: a null
	// deletes, exactly as it does on every other property.
	clearHot map[string]bool

	// states are the state PROPERTIES this write names: they
	// arrive in the properties map and are split out here, because storage
	// keeps them in their own column.
	states map[string]string

	addFinalizers    []string
	removeFinalizers []string

	resurrect bool

	// chosen is, per property, the paths of the owner's secrets that a person
	// chose there, which its mark keeps (savedsecrets.go).
	chosen map[string][]string

	// recordRules are the wheres of the persons among the write's hands
	// whose rules reach its kind only through one (authorizeRecordWrite):
	// apply holds the row to each, as it was and as it becomes.
	recordRules []recordRule

	// created is set by write: the record had no row before it.
	created bool
}

// ref is the write's full (type, id) storage identity.
func (sp *applySpec) ref() eref { return eref{Kind: sp.ty.Identity, ID: sp.id} }

// propTarget and propTargetVersion carry an edit's CAS contract: the version
// of the target the stored diff was computed against.
const (
	propTarget        = "target"
	propTargetVersion = "targetVersion"
	// propIfVersion is a delete request's precondition on its target; a patch
	// request carries its own inside the diff.
	propIfVersion = "ifVersion"
	// propAdjustedDiff is the owner's adjustment of a patch or create request,
	// written with the accept and applied instead of `diff` (decision 0115).
	propAdjustedDiff = "adjustedDiff"
)

// diffConflict marks an onEnter apply that lost — a stale applyDiff CAS, a
// refused applyMerge — so the transition fails, the request stays proposed,
// and the caller records the conflict.
type diffConflict struct {
	action string // onEnterApplyDiff or onEnterApplyMerge
	edit   eref
	err    error
}

func (e *diffConflict) Error() string { return fmt.Sprintf("%s on %s: %v", e.action, e.edit.ID, e.err) }
func (e *diffConflict) Unwrap() error { return e.err }

// effectCeiling carries a bundle actor's EFFECTIVE emit set into a public
// write. Every effect-application site stamps the ceiling on the transaction it
// opens itself (setEffectEmit); the agent write built-in cannot, because it
// delegates to the public Put/Patch/Delete to keep schema admission, the kind
// guards and the conflict annotation, and those open their transactions
// internally — so it hands the ceiling down instead. A nil *effectCeiling is
// the generic API, where no ceiling applies; a non-nil one is bundle dispatch,
// and an EMPTY set inside it means the actor may emit nothing (the distinction
// effEmitSet keeps).
type effectCeiling struct {
	emit []string
	// changes, when set, collects the committed changelog entries of every
	// transaction the ceiling stamps — the agent write tool's per-dispatch
	// record of what it wrote, stamped onto the tool's llm/message row.
	changes *[]changeEntry
	// policyDecision marks the engine's own judge-driven decision on a
	// policy-gated request (judge.go decideAsPolicy): the one bundle-tier
	// hand the gated guard admits.
	policyDecision bool
}

// stamp marks the transaction as bundle dispatch under this ceiling.
func (c *effectCeiling) stamp(t *txn) {
	if c == nil {
		return
	}
	t.setEffectEmit(c.emit)
	t.changeSink = c.changes
	t.policyDecision = c.policyDecision
}

func (ds *dataset) Put(ctx context.Context, actor substrate.Actor, in substrate.PutInput) (*substrate.Record, error) {
	return ds.putBounded(ctx, actor, in, nil)
}

// putBounded is Put with an optional effect ceiling: the SAME door, so the
// bounded caller keeps schema admission and every guard behind it.
func (ds *dataset) putBounded(ctx context.Context, actor substrate.Actor, in substrate.PutInput, ceiling *effectCeiling) (*substrate.Record, error) {
	// A person's write of a role or a person is the admin's door
	// (admindoor.go).
	if ty, ok := ds.adminDoor(ctx, actor, in.Kind); ok {
		return ds.putByAdmin(ctx, actor, ty, in)
	}
	// Schema is records: a put of a schema kind is a batch of one, through
	// the loader as admission (schemawrite.go). A declaration is not a change
	// request, so no ceiling travels into it.
	if ty, err := ds.resolveType(in.Kind); err == nil {
		if _, isVocabulary := vocabularyRecordKinds[ty.Identity]; isVocabulary {
			if err := refuseKeyOnDeclaration(ctx); err != nil {
				return nil, err
			}
			if err := ds.mayWrite(ctx, actor, ty, ceiling); err != nil {
				return nil, err
			}
			return ds.putSchemaRecord(ctx, actor, ty, in)
		}
	}
	return ds.putWith(ctx, actor, in, false, ceiling)
}

func (ds *dataset) putInternal(ctx context.Context, actor substrate.Actor, in substrate.PutInput) (*substrate.Record, error) {
	return ds.putWith(ctx, actor, in, true, nil)
}

func (ds *dataset) putWith(ctx context.Context, actor substrate.Actor, in substrate.PutInput, internal bool, ceiling *effectCeiling) (*substrate.Record, error) {
	op := idemCreate
	if in.ID != "" {
		op = idemPut
	}
	return ds.recordTx(ctx, actor, internal, op, in, func(t *txn) (*substrate.Record, error) {
		ceiling.stamp(t)
		return t.put(in)
	})
}

// recordTx runs a write of one record. An internal write (the seed, a token
// mint) runs on whatever context reached it and never consults a request's
// key; every other one runs through idempotentRecordTx under op, keyed by
// input.
func (ds *dataset) recordTx(ctx context.Context, actor substrate.Actor, internal bool, op idempotentOp, input any, fn func(*txn) (*substrate.Record, error)) (*substrate.Record, error) {
	if !internal {
		return ds.idempotentRecordTx(ctx, actor, op, input, fn)
	}
	var out *substrate.Record
	err := ds.inTx(ctx, actor, true, func(t *txn) error {
		e, err := fn(t)
		out = e
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// keyedAddress is what a patch or a delete is keyed by: the record it
// addresses and the request's own input, so the same key sent at another
// record is another request.
type keyedAddress struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Input any    `json:"input"`
}

// refuseKeyOnDeclaration refuses an Idempotency-Key on a write of a
// vocabulary kind: a declaration write is admission, not one of the
// operations the key store covers (idempotency.go), so the key is refused
// rather than ignored, and a client never reads a silent no-op as a promise.
func refuseKeyOnDeclaration(ctx context.Context) error {
	if substrate.IdempotencyKeyFrom(ctx) != "" {
		return fmt.Errorf("%w: Idempotency-Key is not accepted on a vocabulary kind; a declaration is addressed by its own id", substrate.ErrValidation)
	}
	return nil
}

func (t *txn) put(in substrate.PutInput) (*substrate.Record, error) {
	if in.Rehomed {
		was := t.rehomed
		t.rehomed = true
		defer func() { t.rehomed = was }()
	}
	sp, err := t.putSpecOf(in)
	if err != nil {
		return nil, err
	}
	return t.apply(sp)
}

// putSpecOf resolves a put's kind and admits it (putSpec).
func (t *txn) putSpecOf(in substrate.PutInput) (*applySpec, error) {
	// The registry-dependency barrier, taken BEFORE the kind is resolved and
	// held to commit (#321): the declaration this write coerces against is the
	// declaration its refs rows project against, and a vocabulary apply cannot
	// slip its reprojection between the two.
	if err := t.lockRegistryDepShared(); err != nil {
		return nil, err
	}
	ty, err := t.resolveType(in.Kind)
	if err != nil {
		return nil, err
	}
	return t.putSpec(ty, in)
}

// putKind is put with the write's kind ALREADY RESOLVED. It has two outside
// callers. The vocabulary projection has to be one: a projected declaration
// row must be validated against the definition that will be live once the
// projection commits, which is not always the stored one the live registry
// holds (vocabularywrite.go projectionKind). The takeover is the other
// (appowned.go TakeOverPackage): it rewrites the package row's managed
// ownership properties, which the generic put refuses from any caller, under
// the vocabulary write mutex. Nothing else about the write changes: the same
// locks, the same system-kind guard, the same coercion and the same apply
// path.
func (t *txn) putKind(ty *vocabulary.Kind, in substrate.PutInput) (*substrate.Record, error) {
	sp, err := t.putSpec(ty, in)
	if err != nil {
		return nil, err
	}
	return t.apply(sp)
}

func (t *txn) putSpec(ty *vocabulary.Kind, in substrate.PutInput) (*applySpec, error) {
	if err := t.forbidSystemKind(ty, substrate.OpPut); err != nil {
		return nil, err
	}
	held, err := t.authorizeRecordWrite(ty)
	if err != nil {
		return nil, err
	}
	// Global lock order: the registry-dep/subject locks this type needs come
	// before its own record lock.
	if err := t.preRecordLocks(ty); err != nil {
		return nil, err
	}
	// Where a record's id or a property names a kind, a package or a
	// callable, the repository's full name is another spelling of `~`
	// (decision record 0259): it is stored the way the conversion leaves
	// history (localizeRecord). Nothing else a writer sent is read as a name.
	in.ID = vocabulary.LocalizeID(ty.Identity, in.ID, t.names()...)
	localized, lerr := localizeRecord(ty.Identity, in.Properties, t.names()...)
	if lerr != nil {
		return nil, lerr
	}
	in.Properties = localized
	// A mark created without an id is named for its thread and the person
	// the write is made as, never minted (threadmarks.go).
	if ty.Identity == typeThreadMark && in.ID == "" && !t.internal {
		built, err := t.buildThreadMarkID(in.Properties)
		if err != nil {
			return nil, err
		}
		in.ID = built
	}
	// A supplied id is the writer's OWN key, not an address to resolve: a
	// former id (of this type — trails are per-type) is refused outright
	// (conflict), so nothing here canonicalizes. Reads, patches, links and
	// deletes still follow the trail.
	id := in.ID
	if id != "" {
		if err := t.checkID(ty.Identity, id); err != nil {
			return nil, err
		}
		// A series' occurrences are addressed as `<seriesId>_<slot>`, so a
		// series id long enough to push that past the alphabet's bound would
		// name occurrences nothing can fetch or override. Judged on the write
		// being a SERIES (it carries a rule or extra dates): an override or a
		// plain row of the same kind carries the suffix already and is held
		// to MaxIDLen alone.
		if ty.Implements(vocabulary.TraitRecurringCore) && len(id) > vocabulary.MaxSeriesIDLen && writesSeries(in.Properties) {
			return nil, fmt.Errorf("%w: %q is longer than %d characters, the most a series may have (its occurrences are addressed as <id>_<slot>)",
				substrate.ErrValidation, id, vocabulary.MaxSeriesIDLen)
		}
	} else if id, err = newID(); err != nil {
		return nil, err
	}

	existing, err := t.loadRow(eref{Kind: ty.Identity, ID: id}, true)
	if err != nil {
		return nil, err
	}
	if err := t.hideUnmatched(ty, eref{Kind: ty.Identity, ID: id}, existing); err != nil {
		return nil, err
	}
	if in.ID != "" && existing == nil {
		if err := t.checkCreateID(ty, id); err != nil {
			return nil, err
		}
	}
	if err := checkCAS(existing, in.IfVersion); err != nil {
		return nil, err
	}

	// The declared defaults are filled BEFORE the split and the coercion, so a
	// default lands in whichever place storage keeps its property and passes
	// the same validation an authored value does. The row this write produces
	// is what the changelog delta carries, so the default is stored data from
	// the first write on: a value applied on the way out would be derived, and
	// the fold would stop being the truth.
	authored, hot, states, err := splitProps(ty, withDefaults(ty, in.Properties, existing == nil))
	if err != nil {
		return nil, err
	}
	props, err := t.coercer().props(ty, authored)
	if err != nil {
		return nil, err
	}
	labels, err := coerceLabels(t.ctx, t.actor, substrate.ClientIDFrom(t.ctx), in.Labels)
	if err != nil {
		return nil, err
	}

	return &applySpec{
		ty: ty, id: id, existing: existing, op: substrate.OpPut,
		title: hot.title,
		props: props, labels: labels, annotations: in.Annotations,
		at: hot.at, endsAt: hot.endsAt, dueAt: hot.dueAt,
		clearHot: hot.clear,
		states:   states,
		// A put onto a TOMBSTONE restores that record: same id, same row,
		// undeleted. It is not id reuse, so the canonical-id contract is
		// untouched — and deletion stays explicit, because only `delete`
		// tombstones.
		resurrect:   existing != nil && existing.DeletedAt != nil,
		recordRules: held,
	}, nil
}

// writesSeries reports whether a write's properties make the row a series: a
// recurrence rule, or a non-empty list of extra dates. The same test the
// window read's candidate predicate applies to a stored row.
func writesSeries(props map[string]any) bool {
	if props[vocabulary.PropRecurrence] != nil {
		return true
	}
	list, _ := props[vocabulary.PropRDates].([]any)
	return len(list) > 0
}

// checkID polices the id itself, whatever the write does with it: one
// URL path segment, and never somebody's former id WITHIN THIS TYPE —
// addressing a write at a merged-away id would silently write the winner of
// a merge the writer never made. Another type holding the
// same id is no collision: identity is the (type, id) pair.
func (t *txn) checkID(typ, id string) error {
	if !vocabulary.ValidID(id) {
		return fmt.Errorf("%w: %q is not a record id (URL-path-safe, at most %d characters)",
			substrate.ErrValidation, id, vocabulary.MaxIDLen)
	}
	// A bulk run read every record it creates, its former ids included,
	// before it began (bulkwrite.go putBulk).
	if t.bulkAbsent(eref{Kind: typ, ID: id}) {
		return nil
	}
	// The advisory lock precedes the former-id read: a concurrent merge of
	// this id either committed already (the trail below sees it) or queues
	// behind this writer — the check can no longer pass on a pre-merge
	// snapshot and then land the write on a tombstoned loser.
	if err := t.lockRecord(eref{Kind: typ, ID: id}); err != nil {
		return err
	}
	// A kind move carries a merge's loser, a held tombstone, under its own
	// id beside the record it was merged into, whose trail may already name
	// it under the new kind, as both stood under the old one (move.go).
	if t.movingRecords {
		return nil
	}
	former, err := t.formerTarget(typ, id)
	if err != nil {
		return err
	}
	if former != "" {
		return fmt.Errorf("%w: %s is a former id of %s: write to the canonical id", substrate.ErrConflict, id, former)
	}
	return nil
}

// checkCreateID enforces who names a new record. Addressing a record that
// already exists is not naming it, so `PUT …/{name}/{id}` (the console's
// Save, and `substratectl apply`) updates any record by its id; only a create
// is judged here.
//
// A kind some mapping points at is always server-assigned, because nothing
// external names a subject. Otherwise a chosen id is the writer's to give
// only when the writer derives it from data (substrate.NamesItsRecords: the
// engine, a bundle, a function, decision 0162) or the kind's ids are
// `named` (Kind.IDType: declared by `ids.type`, else every internal kind),
// because its ids are names the substrate resolves by: a metric's path, a
// unit's spelling, a provider row, an input's `default`. A person, an app or
// an agent creates every other record under a minted id, which it may mint itself so an
// offline outbox knows it before the server answers, or derive from an
// upstream key so a re-sync names the same row; any other id is refused,
// because a name chosen for what a record says stops matching once the
// record changes (decision 0228).
//
// A create request's target id was judged when the request was written,
// against the hand that proposed it (admitRequestDiff), so the accept that
// mints it under the owner's actor is not judged again (idAdmitted).
func (t *txn) checkCreateID(ty *vocabulary.Kind, id string) error {
	if len(t.declarations().MappingsTo(ty.Identity)) != 0 {
		return fmt.Errorf("%w: %s ids are server-assigned — a mapping points at it, and nothing external names a subject",
			substrate.ErrValidation, ty.Name)
	}
	if t.idAdmitted {
		return nil
	}
	return t.createIDRefusal(ty, id)
}

// createIDRefusal is the rule on who names a new record (decision 0228),
// judged against this transaction's actor: nil when the actor may create a
// record of ty under id, else the refusal. A declaration is named by the
// identity it declares, whatever its kind's purpose says.
func (t *txn) createIDRefusal(ty *vocabulary.Kind, id string) error {
	if _, declaration := vocabularyRecordKinds[ty.Identity]; declaration {
		return nil
	}
	if substrate.NamesItsRecords(t.actor) || ty.IDType() == vocabulary.IDsNamed || vocabulary.MintedID(id) {
		return nil
	}
	// The fix is the hand's that chose the id, so the refusal says it in
	// that hand's terms: an agent cannot POST, and a function body run as
	// an agent's tool is changed by its author, not by the agent.
	if strings.HasPrefix(string(t.actor), substrate.AgentActorPrefix) {
		if fn := t.effectBy; fn != nil {
			return fmt.Errorf("%w: %q is not a minted id: function %s runs as %s's tool and writes as the agent, so its new %s takes a minted id. The function has to derive it with host.ids.minted(<key>), which names the same record for the same key",
				substrate.ErrValidation, id, fn.Identity(), handWords(t.actor), ty.Identity)
		}
		return fmt.Errorf("%w: %q is not a minted id: a new %s takes the id the substrate assigns. Leave the id out and the substrate mints one",
			substrate.ErrValidation, id, ty.Identity)
	}
	return fmt.Errorf("%w: %q is not a minted id: a new %s takes the id the substrate assigns. Create it without an id (POST /api/v1/records) and an Idempotency-Key to retry safely, or mint the id yourself: a UUIDv7 as 26 lowercase Crockford base32 characters, or as canonical lowercase UUID text",
		substrate.ErrValidation, id, ty.Identity)
}

// hotProps are the properties that occupy their own storage column: everything
// authored is a property, and these keep a column underneath.
// A nil pointer means the write did not mention the property; `clear` names
// the ones it set to null, which DELETES them exactly as a null does on any
// other property.
type hotProps struct {
	title  *string
	at     *time.Time
	endsAt *time.Time
	dueAt  *time.Time
	clear  map[string]bool
}

func (h *hotProps) clearing(name string) {
	if h.clear == nil {
		h.clear = map[string]bool{}
	}
	h.clear[name] = true
}

// mentions reports whether the write named any hot property at all.
func (h *hotProps) mentions() bool {
	return h.title != nil || h.at != nil || h.endsAt != nil ||
		h.dueAt != nil || len(h.clear) > 0
}

// withDefaults answers the authored properties a CREATE actually writes: the
// ones it named, plus every declared `default:` it did not. Nothing is filled
// on an update: a default seeds a record, it does not re-assert itself against
// a value the record has since lost. An EXPLICIT null is left alone too,
// because that is the writer saying this record has no value here, which a
// required property then refuses rather than quietly refilling.
//
// A field's `default:` is not this function's: it fills the objects the
// write sends, wherever they sit, when coerceObject coerces them.
//
// The authored map is never mutated: it is the caller's, and a bundle's
// function may hold it across the call.
func withDefaults(ty *vocabulary.Kind, in map[string]any, create bool) map[string]any {
	if !create {
		return in
	}
	out, copied := in, false
	for _, name := range ty.PropOrder {
		p := ty.Props[name]
		if p.Default == nil {
			continue
		}
		if _, named := in[name]; named {
			continue
		}
		if !copied {
			// Clone rather than size a new map: a length plus one is arithmetic
			// in an allocation, which the security scan reads as an overflow it
			// cannot rule out. A nil authored map clones to nil, and a nil map
			// panics on assignment.
			out = maps.Clone(in)
			if out == nil {
				out = map[string]any{}
			}
			copied = true
		}
		out[name] = p.Default
	}
	return out
}

// splitProps takes one authored properties map apart into the three places
// storage keeps them: ordinary properties, the hot columns, and the states
// column. They travel together on the wire — one map, one namespace — and
// part company here.
func splitProps(ty *vocabulary.Kind, in map[string]any) (map[string]any, hotProps, map[string]string, error) {
	var hot hotProps
	if len(in) == 0 {
		return nil, hot, nil, nil
	}
	var props map[string]any
	var states map[string]string
	for _, name := range sortedKeys(in) {
		v := in[name]
		switch {
		// `title` is always column-backed and never declared (ADR 0016).
		case name == substrate.PropTitle:
			if v == nil {
				// Null clears it; the column is NOT NULL, so empty IS cleared.
				hot.clearing(name)
				continue
			}
			s, ok := v.(string)
			if !ok {
				return nil, hot, nil, fmt.Errorf("%w: properties.%s: expected a string", substrate.ErrValidation, name)
			}
			if err := storableText(s); err != nil {
				return nil, hot, nil, fmt.Errorf("%w: properties.%s: %w", substrate.ErrValidation, name, err)
			}
			hot.title = &s
			continue
		case isHotTime(name) && ty.UsesHot(name):
			if v == nil {
				hot.clearing(name)
				continue
			}
			ts, err := hotTime(name, v)
			if err != nil {
				return nil, hot, nil, err
			}
			switch name {
			case substrate.PropAt:
				hot.at = ts
			case substrate.PropEndsAt:
				hot.endsAt = ts
			case substrate.PropDueAt:
				hot.dueAt = ts
			}
			continue
		case isHotTime(name):
			// The trait document declares no `dueAt`; only the binding's
			// remap does, so the refusal spells the binding out.
			if _, declared := ty.Prop(name); !declared {
				return nil, hot, nil, fmt.Errorf("%w: %s declares no %s: it is the temporal trait's, bound with `%s`",
					substrate.ErrValidation, ty.Name, name, vocabulary.HotBinding(name))
			}
		}
		if _, isState := ty.StateProp(name); !isState {
			if props == nil {
				props = make(map[string]any, len(in))
			}
			props[name] = v
			continue
		}
		s, ok := v.(string)
		if !ok || s == "" {
			return nil, hot, nil, fmt.Errorf("%w: properties.%s is a state property: expected one of its states, got %v",
				substrate.ErrValidation, name, v)
		}
		if states == nil {
			states = map[string]string{}
		}
		states[name] = s
	}
	return props, hot, states, nil
}

func isHotTime(name string) bool {
	return name == substrate.PropAt || name == substrate.PropEndsAt || name == substrate.PropDueAt
}

func hotTime(name string, v any) (*time.Time, error) {
	s, err := asString(v)
	if err != nil {
		return nil, fmt.Errorf("%w: properties.%s: expected an RFC 3339 instant", substrate.ErrValidation, name)
	}
	ts, err := substrate.ParseInstant(s)
	if err != nil {
		return nil, fmt.Errorf("%w: properties.%s: %w", substrate.ErrValidation, name, err)
	}
	// Postgres keeps microseconds: truncate so a re-sync of the same instant
	// compares equal instead of drifting every poll.
	ts = ts.UTC().Truncate(time.Microsecond)
	return &ts, nil
}

func (ds *dataset) Patch(ctx context.Context, actor substrate.Actor, typ, id string, in substrate.PatchInput) (*substrate.Record, error) {
	return ds.patchBounded(ctx, actor, typ, id, in, nil)
}

// patchBounded is Patch with an optional effect ceiling. It is the door an
// agent's `write` accept goes through: the ceiling reaches applyEditDiff's
// authorizeRequestOp, which fails closed without one.
func (ds *dataset) patchBounded(ctx context.Context, actor substrate.Actor, typ, id string, in substrate.PatchInput, ceiling *effectCeiling) (*substrate.Record, error) {
	if ty, ok := ds.adminDoor(ctx, actor, typ); ok {
		return ds.patchByAdmin(ctx, actor, ty, id, in)
	}
	// A patch of a run's own record by a person or an app continues the
	// run: admitted where that hand could have started it (run.go).
	if err := ds.continuation(ctx, actor, typ, id); err != nil {
		return nil, err
	}
	// A patch addressed at a schema record routes through admission: the
	// merged declaration must still close (schemawrite.go). The addressed
	// type says which rows are schema rows; no peek by bare id exists.
	if ty, err := ds.resolveType(typ); err == nil {
		if _, isVocabulary := vocabularyRecordKinds[ty.Identity]; isVocabulary {
			if err := refuseKeyOnDeclaration(ctx); err != nil {
				return nil, err
			}
			if err := ds.mayWrite(ctx, actor, ty, ceiling); err != nil {
				return nil, err
			}
			existing, err := ds.Get(ctx, ty.Identity, id)
			if err != nil {
				return nil, err
			}
			// No exception for a finalizer release here: a declaration row
			// holds none, and patchSchemaRecord re-projects the merged
			// declaration through a put, which would re-declare a deleted
			// kind.
			if existing.DeletedAt != nil {
				return nil, tombstonePatchErr(id)
			}
			return ds.patchSchemaRecord(ctx, actor, existing, in)
		}
	}
	return ds.patchWith(ctx, actor, typ, id, in, false, ceiling)
}

func (ds *dataset) patchInternal(ctx context.Context, actor substrate.Actor, typ, id string, in substrate.PatchInput) (*substrate.Record, error) {
	return ds.patchWith(ctx, actor, typ, id, in, true, nil)
}

func (ds *dataset) patchWith(ctx context.Context, actor substrate.Actor, typ, id string, in substrate.PatchInput, internal bool, ceiling *effectCeiling) (*substrate.Record, error) {
	out, err := ds.recordTx(ctx, actor, internal, idemPatch, keyedAddress{Kind: typ, ID: id, Input: in}, func(t *txn) (*substrate.Record, error) {
		ceiling.stamp(t)
		ty, err := t.resolveType(typ)
		if err != nil {
			return nil, err
		}
		return t.patch(eref{Kind: ty.Identity, ID: id}, in)
	})
	var dc *diffConflict
	if errors.As(err, &dc) {
		// The transition rolled back with the transaction; the conflict
		// annotation is the record the owner sees. One reason serves the
		// annotation, the proposing thread's report and the error, so the
		// three cannot say different things.
		reason := refusalReason(dc.err)
		note := map[string]any{
			"reason": reason, "at": nowUTC().Format(time.RFC3339Nano),
		}
		if aerr := ds.inTx(ctx, actor, true, func(t *txn) error {
			row, err := t.loadRow(dc.edit, true)
			if err != nil || row == nil {
				return err
			}
			if _, err := t.putAnnotation(dc.edit, annApplyConflict, note); err != nil {
				return err
			}
			if err := t.appendChange(actor, substrate.OpPatch, dc.edit.ID, row.Kind,
				map[string]any{"conflict": note}); err != nil {
				return err
			}
			// The proposing thread hears the conflict too: without this row,
			// an agent told "held for review" waits forever on a request that
			// can no longer land as reviewed (agentdecision.go).
			if row.Kind == vocabulary.KindRecordPatchRequest {
				return t.recordProposalConflict(row, reason)
			}
			return nil
		}); aerr != nil {
			return nil, aerr
		}
		return nil, &substrate.AcceptConflictError{Reason: reason}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (t *txn) patch(ref eref, in substrate.PatchInput) (*substrate.Record, error) {
	sp, err := t.patchSpec(ref, in)
	if err != nil {
		return nil, err
	}
	return t.apply(sp)
}

// patchSpec locks a patch's record, resolves its address and admits it.
func (t *txn) patchSpec(ref eref, in substrate.PatchInput) (*applySpec, error) {
	// Before the kind is resolved, for the reason put takes it there (#321).
	if err := t.lockRegistryDepShared(); err != nil {
		return nil, err
	}
	ty, err := t.resolveType(ref.Kind)
	if err != nil {
		return nil, err
	}
	ref.Kind = ty.Identity
	// As put does (decision record 0259).
	ref.ID = vocabulary.LocalizeID(ty.Identity, ref.ID, t.names()...)
	if in.Properties, err = localizeRecord(ty.Identity, in.Properties, t.names()...); err != nil {
		return nil, err
	}
	// Global lock order: take the registry-dep/subject locks this addressed
	// record's type needs BEFORE its own record lock (the contract "lock
	// ordering"). A trigger patch can then never hold record|id while a
	// connector registration holds the registry-dep lock exclusive (#7), and a
	// source patch orders its subject lock ahead of the record locks recompute
	// needs (#6).
	if !t.recomputing {
		if err := t.preRecordLocks(ty); err != nil {
			return nil, err
		}
	}
	// Lock, then resolve: the addressing must not race a merge.
	ref, err = t.lockCanonical(ref)
	if err != nil {
		return nil, err
	}
	id := ref.ID
	existing, err := t.loadRow(ref, true)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("%w: record %s", substrate.ErrNotFound, id)
	}
	if err := t.hideUnmatched(ty, ref, existing); err != nil {
		return nil, err
	}
	// A tombstone is gone to every list, so an edit landing on it would move
	// the version and the properties of a row nobody can see, and a mapping
	// source among them would mint subjects from it (#633). A put restores
	// the record; releasing a finalizer is the one edit a tombstone takes,
	// because that is how its teardown lets the sweep collect it.
	if existing.DeletedAt != nil && !isFinalizerRelease(in) {
		return nil, tombstonePatchErr(id)
	}
	authored, hot, states, err := splitProps(ty, in.Properties)
	if err != nil {
		return nil, err
	}
	if err := t.forbidSystemKind(ty, substrate.OpPatch); err != nil {
		switch {
		// A repository's lifecycle machine is the one system transition the
		// generic surface may drive. (The connector record's `options`
		// exception went with the mirror: ACCOUNTS.md A1 moved option
		// answers onto the per-account `connectoraccount` record — an
		// ordinary type — so the connector record is fully the substrate's
		// again.)
		case ty.Identity == kindRepository && len(states) > 0 && isTransitionOnly(in, authored, hot):
		default:
			return nil, err
		}
	}
	held, err := t.authorizeRecordWrite(ty)
	if err != nil {
		return nil, err
	}
	// Resolving a NOTIFYING machine is optimistic on the record's own
	// version: a reviewer resolves the envelope they read, so a concurrent
	// change cannot slip under the resolution. Generalized from the request
	// kind's hardcoded rule, keyed on the marker (a machine with a
	// `notifies:` transition). The requirement holds for the human/owner
	// path; a bundle actor's atomic effect carries no read-then-decide
	// window and is bounded instead by the emit ceiling at acceptance.
	for name := range states {
		if m, ok := ty.Machines[name]; ok && machineNotifies(m) &&
			in.IfVersion == nil && !t.installedCode() {
			return nil, fmt.Errorf("%w: resolving %s must carry ifVersion — the version you reviewed, so a concurrent change cannot slip under your resolution",
				substrate.ErrConflict, name)
		}
	}
	// A bundle-tier actor never decides a POLICY-GATED request: the door held
	// that write for the owner, and the policy's own judge path is the
	// engine's (t.policyDecision), not a tool's. Deciding one's own gate is
	// no gate — and this is the guard that makes the policy layer real. A
	// VOLUNTARY proposal is different on purpose: a bundle actor whose emit
	// covers the target may accept its own request, because it could have
	// written the target directly and nothing escalates (the ceiling test's
	// documented contract, core_db_test.go).
	//
	// A request the door held for a FUNCTION carries `function` (policy.go
	// putGatedRequest), and is held the same way: the author's
	// `confirmation: always` floor cites no policy, and a floor any agent
	// with the right writes could accept would be no floor.
	if ty.Identity == vocabulary.KindRecordPatchRequest && t.installedCode() {
		if _, deciding := states[propDecision]; deciding && !t.policyDecision {
			if _, gated := existing.Props["policy"]; gated {
				return nil, fmt.Errorf("%w: a policy gated this request — its judge or the owner decides it, never installed code",
					substrate.ErrForbidden)
			}
			if _, held := existing.Props[propHeldFunction]; held {
				return nil, fmt.Errorf("%w: the engine held this request for function review; the owner decides it, never installed code",
					substrate.ErrForbidden)
			}
		}
	}
	if err := checkCAS(existing, in.IfVersion); err != nil {
		return nil, err
	}
	props, err := t.coercer().props(ty, authored)
	if err != nil {
		return nil, err
	}
	labels, err := coerceLabels(t.ctx, t.actor, substrate.ClientIDFrom(t.ctx), in.Labels)
	if err != nil {
		return nil, err
	}
	return &applySpec{
		ty: ty, id: id, existing: existing, op: substrate.OpPatch,
		title: hot.title,
		props: props, labels: labels, annotations: in.Annotations,
		at: hot.at, endsAt: hot.endsAt, dueAt: hot.dueAt,
		clearHot:      hot.clear,
		states:        states,
		addFinalizers: in.AddFinalizers, removeFinalizers: in.RemoveFinalizers,
		recordRules: held,
	}, nil
}

// isFinalizerRelease reports whether a patch only releases finalizers: the
// one patch a tombstone admits.
func isFinalizerRelease(in substrate.PatchInput) bool {
	return len(in.RemoveFinalizers) > 0 && len(in.AddFinalizers) == 0 &&
		len(in.Properties) == 0 && len(in.Labels) == 0 && len(in.Annotations) == 0
}

// tombstonePatchErr is the refusal of a patch addressed to a tombstone.
func tombstonePatchErr(id string) error {
	return fmt.Errorf("%w: record %s is deleted; a put restores it", substrate.ErrNotFound, id)
}

// isTransitionOnly reports whether a patch carries nothing but state
// properties — the shape the repository lifecycle exception admits.
func isTransitionOnly(in substrate.PatchInput, rest map[string]any, hot hotProps) bool {
	return !hot.mentions() && len(rest) == 0 && len(in.Labels) == 0 &&
		len(in.Annotations) == 0 &&
		len(in.AddFinalizers) == 0 && len(in.RemoveFinalizers) == 0
}

// apply is write, with the record it left for the caller to answer with.
func (t *txn) apply(sp *applySpec) (*substrate.Record, error) {
	row, err := t.write(sp)
	if err != nil {
		return nil, err
	}
	// A bulk run's records are not in the table until it flushes, and its
	// one caller reads none back.
	if t.bulk != nil {
		return nil, nil
	}
	out, err := t.record(row, sp.ty)
	if err != nil {
		return nil, err
	}
	out.Created = sp.created
	return out, nil
}

// write is the single write path: machines, metadata, references, then one
// no-op-suppressed row write and at most one changelog row.
//
// NOTHING RANKS WRITERS: any actor's direct write overwrites anything, and
// the property's mark records who wrote it and whether it is pinned. The one
// reader that defers to it is mapping RECOMPUTE (record 51), which yields to
// a pinned value — that is recompute restraining itself, not this path
// guarding anyone (decision 0284).
func (t *txn) write(sp *applySpec) (*erow, error) {
	if err := t.refuseInstalledPolicyWrite(sp.ty.Identity, sp.op); err != nil {
		return nil, err
	}
	create := sp.existing == nil
	row := sp.existing
	// Everything this write appends to the changelog from here on — its own
	// entry AND the entries a decision's applyDiff nests — is what a decided
	// change request reports back to its proposing thread.
	entriesMark := len(t.entries)
	// What the record was, before this write mutates the loaded row in place.
	// The changelog entry carries the DELTA between this and what the write produces
	// (fold.go), values and all, which is what makes the changelog replayable.
	before := sp.existing.clone()

	// A change request is admitted at PROPOSE time and frozen afterwards: the
	// creating write has its diff validated against the kind the accept would
	// write, and every later write must leave the reviewed
	// envelope — op/targetKind/targetId/diff and the target — exactly as
	// the reviewer read it, so nothing swaps a harmless patch for an arbitrary
	// delete under an undecided request.
	if sp.ty.Identity == vocabulary.KindRecordPatchRequest {
		switch {
		case create && t.movingRecords:
			// A move carries a record that was admitted here once already.
		case create:
			if err := t.admitRequestDiff(sp); err != nil {
				return nil, err
			}
		default:
			if err := t.canonicalizeResubmittedDiff(sp); err != nil {
				return nil, err
			}
			adjusting, err := t.admitAdjustedDiff(sp)
			if err != nil {
				return nil, err
			}
			if err := guardImmutableEnvelope(sp, adjusting); err != nil {
				return nil, err
			}
		}
	}
	// An interaction earns the same treatment (interactions.go): the batch
	// contract is judged at the creating write, the envelope is frozen, the
	// answers ride the answering transition alone, and only the owner's hand
	// resolves.
	if sp.ty.Identity == vocabulary.KindLLMInteraction {
		switch {
		case create && t.movingRecords:
			// Likewise: the batch contract was judged when the ask landed it,
			// and a moved interaction arrives with the answers and the state it
			// already had.
		case create:
			if err := t.admitInteraction(sp); err != nil {
				return nil, err
			}
		default:
			if err := t.guardInteraction(sp); err != nil {
				return nil, err
			}
		}
	}
	// An approval likewise (approvals.go): the loop alone lands one, what
	// runs is frozen, the owner alone decides it, and the engine alone runs
	// and reports it.
	if sp.ty.Identity == vocabulary.KindLLMApproval {
		switch {
		case create && t.movingRecords:
		case create:
			if err := t.admitApproval(sp); err != nil {
				return nil, err
			}
		default:
			if err := t.guardApproval(sp); err != nil {
				return nil, err
			}
		}
	}
	if sp.ty.Identity == vocabulary.KindLLMWatch && !t.exempts(vocabulary.KindLLMWatch) {
		if err := t.guardWorkspaceWatch(sp); err != nil {
			return nil, err
		}
	}
	// Scheduled actions are created by agents solely through the core/schedule
	// host function (agentschedule.go) and driven by the scheduler dispatcher
	// (scheduledactions.go), while owners may pause/reschedule/cancel via REST.
	if sp.ty.Identity == vocabulary.KindCoreScheduledAction {
		switch {
		case create && t.movingRecords:
		case create:
			if err := t.admitScheduledAction(sp); err != nil {
				return nil, err
			}
		default:
			if err := t.guardScheduledAction(sp); err != nil {
				return nil, err
			}
		}
	}
	if create {
		row = &erow{
			ID: sp.id, Kind: sp.ty.Identity, States: map[string]string{},
			Props: map[string]any{}, Labels: map[string]any{},
			CreatedAt: t.now, UpdatedAt: t.now,
		}
	}
	payload := map[string]any{}
	var accepted []string
	// deleted names the accepted properties this write removed: a delete
	// clears the mark rather than setting it, and on a
	// mapped target it is the release trigger recompute refills from.
	deleted := map[string]bool{}
	// srcMappings is non-empty when this type is a source record: each
	// mapping's subject reference is guarded, ensured, and recomputed through.
	// A kind carries one per subject property (record 49).
	srcMappings := t.declarations().MappingsFrom(sp.ty.Identity)
	// A write that leaves the row a tombstone (a finalizer release) is not a
	// source write: a tombstone is out of the live set, so it resolves no
	// subject, mints none, and recomputes nothing (#633).
	if !create && !sp.resurrect && row.DeletedAt != nil {
		srcMappings = nil
	}

	// A put onto a tombstone brings the stored properties back, and no
	// conversion reached them while the record was deleted: they are
	// rewritten into the shape the kind declares now before the merge, so
	// the record returns as the apply would have left it (restore.go).
	var shape restoreShape
	if sp.resurrect {
		var err error
		if shape, err = t.reshapeRestored(sp, row); err != nil {
			return nil, err
		}
	}

	// A blob-ref must name a known blob: the shape passed
	// coercion, the existence gate is here inside the transaction.
	if err := t.validateBlobRefs(sp.ty, sp.props); err != nil {
		return nil, err
	}
	// A reference must name a known TYPE: coercion checked the
	// shape, this resolves the referent type, refuses a pin mismatch, and
	// rewrites the value canonical — before the row's property map is built,
	// so the trigger-callable and every other stored reference lands as
	// {authority, type, id}. The referent RECORD need not exist: it is a pointer.
	if err := t.validateReferences(sp.ty, sp.props); err != nil {
		return nil, err
	}
	// A `blob` manifest write must hold the byte-store invariants:
	// id == digest, and `stored` only once the bytes exist.
	if err := t.guardBlobWrite(sp); err != nil {
		return nil, err
	}
	// A secret is held once, by the record or by reference, and a person
	// chooses the reference (savedsecrets.go).
	if err := t.settleSavedSecrets(sp); err != nil {
		return nil, err
	}
	// A `setting`'s value must parse as the `type` it declares (settings.go):
	// a setting is one string, so the type is the only contract there is.
	if err := t.guardSettingWrite(sp); err != nil {
		return nil, err
	}
	// A `retention` override's value holds to the declaration's grammar, one
	// live record per kind (retention.go).
	if err := t.guardRetentionWrite(sp); err != nil {
		return nil, err
	}
	if err := t.guardEnvironmentWrite(sp); err != nil {
		return nil, err
	}
	if err := t.guardAgentOverrideWrite(sp); err != nil {
		return nil, err
	}
	// A packed observed record's `stats` is the engine's and its `unit` is
	// stored as a table code (observed.go): both settle before the managed
	// check reads the write.
	if err := t.prepareObserved(sp); err != nil {
		return nil, err
	}
	// Every written quantity's unit resolves to its id through the unit graph
	// and is held to its declaration here (quantitywrite.go).
	if err := t.resolveQuantities(sp); err != nil {
		return nil, err
	}
	// A thread mark is held to its own person and its position to moving
	// forward, and its `readAt` is the engine's (threadmarks.go): settled
	// before the managed check reads the write.
	markRead, err := t.prepareThreadMark(sp)
	if err != nil {
		return nil, err
	}
	// A device is its own token's, and its `token`, `person` and `seenAt`
	// are the engine's (devices.go).
	deviceSeen, err := t.prepareDevice(sp)
	if err != nil {
		return nil, err
	}
	// A managed property is the engine's to write, on a data kind exactly as
	// on a declaration row (checkDeclarationWrite).
	if err := t.checkManagedProps(sp); err != nil {
		return nil, err
	}
	t.syncClearOnRecovery(sp)
	t.syncMergeStreams(sp)

	take := func(name string, cur any, had bool, next any) bool {
		if next == nil {
			return had
		}
		if had && jsonEqual(cur, next) {
			return false
		}
		accepted = append(accepted, name)
		return true
	}

	// State properties: creations are born in the declared initial state;
	// transitions belong to patch. A put that RESURRECTS a tombstone is a
	// creation here too: the tombstoned row's last state is history, not a
	// position to transition from, so the write may name any declared state
	// the way a fresh create may. Without this, a blob manifest the GC
	// tombstoned refused the next upload of the same bytes for the minutes
	// until the tombstone was hard-deleted ("put may not move status from
	// stored to pending"), and a webhook whose multipart part repeated a
	// value answered 403 (2026-09-22).
	var pendingDiff, pendingMerge bool
	// notify is set when this patch performed a transition declared with
	// `notifies:` — what the marked thread is told below.
	var notify *resolutionNote
	// undeclaredStates are the states a resurrect removed, named in the
	// entry's payload the way a null step names its own (payloadNulled): the
	// fold carries the states column whole, and the change values read learns
	// of a removed state from that key alone (changevalues.go nulledOf).
	var undeclaredStates []string
	if create || sp.resurrect {
		// The same history holds a state for a machine the kind no longer
		// declares: a state property dropped while the record was a
		// tombstone, which the drop's null step does not reach (it converts
		// live records, convert.go). Left, it would read back as an
		// undeclared property that no write can clear.
		for _, name := range sortedKeys(row.States) {
			if _, declared := sp.ty.Machines[name]; !declared {
				delete(row.States, name)
				undeclaredStates = append(undeclaredStates, name)
			}
		}
		for _, name := range sortedKeys(sp.ty.Machines) {
			m := sp.ty.Machines[name]
			initial := m.Initial
			if want, ok := sp.states[name]; ok {
				if !m.HasState(want) {
					return nil, fmt.Errorf("%w: %q is not a state of %s", substrate.ErrValidation, want, name)
				}
				// A creating write may name any declared state.
				initial = want
			}
			row.States[name] = initial
		}
	} else {
		for _, name := range sortedKeys(sp.states) {
			target := sp.states[name]
			m := sp.ty.Machines[name]
			cur := row.States[name]
			// A patch naming the CURRENT state is a no-op, never an illegal
			// transition: level-triggered function effects re-assert states on
			// every delivery (githubtasks patches `done` for a closed issue it
			// cannot read), and loop containment rests on the re-assertion
			// writing no changelog row.
			if cur == target {
				continue
			}
			if sp.op == substrate.OpPut {
				return nil, fmt.Errorf("%w: put may not move %s from %q to %q — patch does transitions",
					substrate.ErrGuard, name, cur, target)
			}
			if !m.HasState(target) {
				return nil, fmt.Errorf("%w: %q is not a state of %s", substrate.ErrValidation, target, name)
			}
			tr := m.Transition(cur, target)
			if tr == nil {
				return nil, fmt.Errorf("%w: %s has no transition %q → %q", substrate.ErrGuard, name, cur, target)
			}
			row.States[name] = target
			for _, stamp := range sortedKeys(tr.Stamps) {
				row.Props[stamp] = t.now.Format(time.RFC3339Nano)
				accepted = append(accepted, stamp)
			}
			// Whose hand resolved a question, an approval or a change
			// request, beside the time the stamp above keeps (resolvedby.go).
			accepted = t.stampResolver(sp.ty, row, name, cur, accepted)
			switch tr.OnEnter {
			case onEnterApplyDiff, onEnterApplyMerge:
				// The diff or the merge names its own target, which no scope
				// bounds: an app's token choosing both the target and the
				// change is not a write its scopes cover, whatever kind
				// declares the transition (decision 0194). The one exception
				// is the change request a `decide:` scope reaches, which the
				// app did not write and decides as the owner would (0195).
				if t.scoped && !t.internal && tr.OnEnter == onEnterApplyDiff && t.decidesOn(sp) {
					t.deciding = true
				} else if t.scoped && !t.internal {
					return nil, fmt.Errorf("%w: an app's token does not move %s into %q, which applies a change to another record",
						substrate.ErrForbidden, name, target)
				}
				if tr.OnEnter == onEnterApplyDiff {
					pendingDiff = true
				} else {
					pendingMerge = true
				}
			}
			if tr.Notifies != "" {
				notify = &resolutionNote{prop: tr.Notifies, machine: name, state: target}
			}
		}
	}

	// An accepted edit is CAS'd against the version its diff was computed
	// against, and the target is a reference PROPERTY: what it pointed at
	// BEFORE is read here, off the loaded row, because the property loop below
	// is about to overwrite it.
	var prevTarget eref
	if appliesDiff(sp.ty) && !create {
		prevTarget = referenceTargetOf(sp.existing, propTarget)
	}

	// Properties.
	for _, name := range sortedKeys(sp.props) {
		next := sp.props[name]
		cur, had := row.Props[name]
		if next == nil {
			if !had {
				continue
			}
			delete(row.Props, name)
			accepted = append(accepted, name)
			deleted[name] = true
			continue
		}
		if take(name, cur, had, next) {
			row.Props[name] = next
		}
	}

	// A mark whose position this write took says when (threadmarks.go).
	if markRead {
		row.Props[propMarkReadAt] = t.now.Format(time.RFC3339Nano)
		accepted = append(accepted, propMarkReadAt)
	}
	// A mark that moved, cleared `markedUnread` or set `archived` may take
	// a notification back (pushsignals.go).
	if sp.ty.Identity == typeThreadMark && !t.internal {
		t.signalMark(before, row, markRead)
	}
	// A device says when its install last wrote it (devices.go).
	if deviceSeen {
		row.Props[propDeviceSeenAt] = t.now.Format(time.RFC3339Nano)
		accepted = append(accepted, propDeviceSeenAt)
	}

	// Title is a property with its own column; a displayTemplate overrides
	// the writer's title entirely. The column is NOT NULL, so a
	// null clears to empty.
	if sp.ty.Template == nil {
		switch {
		case sp.clearHot[substrate.PropTitle]:
			if take(substrate.PropTitle, row.Title, true, "") {
				row.Title = ""
				deleted[substrate.PropTitle] = true
			}
		case sp.title != nil:
			if take(substrate.PropTitle, row.Title, true, *sp.title) {
				row.Title = *sp.title
			}
		}
	}
	// Trait-backed hot columns.
	for _, hc := range []struct {
		name string
		in   *time.Time
		dst  **time.Time
	}{
		{substrate.PropAt, sp.at, &row.At},
		{substrate.PropEndsAt, sp.endsAt, &row.EndsAt},
		{substrate.PropDueAt, sp.dueAt, &row.DueAt},
	} {
		if sp.clearHot[hc.name] {
			if *hc.dst != nil {
				*hc.dst = nil
				accepted = append(accepted, hc.name)
				deleted[hc.name] = true
			}
			continue
		}
		if hc.in == nil {
			continue
		}
		v := *hc.in
		var cur any
		if *hc.dst != nil {
			cur = (*hc.dst).UTC().Format(time.RFC3339Nano)
		}
		if take(hc.name, cur, *hc.dst != nil, v.Format(time.RFC3339Nano)) {
			*hc.dst = &v
		}
	}

	// Labels.
	for _, k := range sortedKeys(sp.labels) {
		v := sp.labels[k]
		if v == nil {
			delete(row.Labels, k)
			continue
		}
		row.Labels[k] = v
	}

	// Finalizers.
	if len(sp.addFinalizers) > 0 || len(sp.removeFinalizers) > 0 {
		row.Finalizers = mergeFinalizers(row.Finalizers, sp.addFinalizers, sp.removeFinalizers)
	}

	subChanged := false

	// The reviewed target of a change request is immutable after propose: a
	// re-assertion of the SAME target is a harmless no-op, but a swap to another
	// (version-matching) record would smuggle a different operation past the
	// reviewer's decision.
	newTarget := referenceTargetOf(row, propTarget)
	if sp.ty.Identity == vocabulary.KindRecordPatchRequest && !create &&
		named(sp.props, propTarget) && newTarget != prevTarget {
		return nil, fmt.Errorf("%w: the target is immutable on a change request — the reviewed target is fixed at propose time",
			substrate.ErrForbidden)
	}

	// A SUBJECT reference is set when the record is created and moved only by
	// merge and split, so a generic put or patch may not re-point it. The marker
	// is on the declaration (`subject: true`), which is what lets this refuse
	// without consulting the mapping set.
	if !t.internal && !create {
		for _, name := range sp.ty.PropOrder {
			if !sp.ty.Props[name].Subject || !named(sp.props, name) {
				continue
			}
			if err := t.checkSubjectWrite(sp, name, referenceTargetOf(row, name)); err != nil {
				return nil, err
			}
		}
	}

	// The edit's CAS anchor: re-asserting the same target must not rebase the
	// diff onto whatever the target has become since, so only a NEW target
	// re-anchors it.
	if newTarget.ID != "" && newTarget != prevTarget {
		if err := t.stampTargetVersion(sp, row, newTarget, &accepted); err != nil {
			return nil, err
		}
	}

	// A source record never ends without a subject: whatever the write carried,
	// it ends pointing at one — the one it named, one a match probe found, or a
	// shell born here. The subject is one of its own properties, so the pointer
	// lands in the row about to be folded.
	parked := false
	for _, m := range srcMappings {
		set, p, err := t.ensureSubject(sp, row, m)
		if err != nil {
			return nil, err
		}
		if set {
			accepted = append(accepted, m.Property)
		}
		parked = parked || p
	}

	// `required` is a statement about the RECORD: the merged row is what has to
	// satisfy it, so this runs on every write, references included.
	if err := t.checkRequiredProps(sp, row); err != nil {
		return nil, err
	}
	// An observed kind's merged row is held to the trait's rules on every
	// write, a patch included, and a packed record's stats follow its values.
	if err := t.checkObserved(sp, before, row, &accepted); err != nil {
		return nil, err
	}
	// A unit or conversion record is held to its shape here, and the graph
	// the whole transaction leaves at its end (unitgraph.go).
	if err := checkUnitRow(sp.ty.Identity, row); err != nil {
		return nil, err
	}

	// Annotations.
	for _, k := range sortedKeys(sp.annotations) {
		if err := metaKeyAllowed(t.ctx, t.actor, substrate.ClientIDFrom(t.ctx), k); err != nil {
			return nil, err
		}
		ok, err := t.putAnnotation(sp.ref(), k, sp.annotations[k])
		if err != nil {
			return nil, err
		}
		subChanged = subChanged || ok
	}

	// Trigger rows are admitted at write time: the merged result must parse,
	// its guard must compile and its callable must resolve — a trigger the
	// dispatcher cannot run never lands (engine/triggers.go). Admission holds
	// the SHARED registry-dependency lock through commit and re-verifies the
	// callable's record row under it, so a bundle upgrade's dropped-reference
	// query (exclusive side, schemawrite.go) can never race this trigger into
	// existence across its breakage check. Every write now takes that lock at
	// its entry (#321), so the ask here is a no-op that keeps the requirement
	// stated where it is depended on. Internal writes skip the callable
	// re-verification below: a connector registration writes triggers inside
	// the schema batch that already holds the exclusive side.
	if sp.ty.Identity == typeTrigger {
		if err := t.lockRegistryDepShared(); err != nil {
			return nil, err
		}
		if err := t.ds.validateTriggerRow(t.declarations(), sp.id, row.Props, !t.internal); err != nil {
			return nil, err
		}
		tr, err := parseTrigger(sp.id, row.Props)
		if err != nil {
			return nil, fmt.Errorf("%w: trigger: %w", substrate.ErrValidation, err)
		}
		if !t.internal {
			if err := t.checkTriggerCallableRow(tr); err != nil {
				return nil, err
			}
		}
		if err := t.refuseOpenWebhook(tr); err != nil {
			return nil, err
		}
		if err := t.admitSigningSecret(sp, before, tr); err != nil {
			return nil, err
		}
	}

	// An llm/provider row that names an embedModel is where this repository
	// buys its vectors, and the rules about it are held HERE, at the write:
	// only the openai wire has an embeddings endpoint, only a 1536-wide model
	// fits the column (decision record 0026), and only one row per repository
	// may claim the job. A refusal at the drain would arrive hours later in a
	// server log, addressed to nobody.
	if sp.ty.Identity == typeProvider {
		if err := t.admitProviderRow(sp.id, row.Props); err != nil {
			return nil, err
		}
	}
	// One llm/model record per row and model, held here for every write that
	// leaves the record live (llmmodels.go).
	if sp.ty.Identity == typeModel {
		if err := t.admitModelRow(sp.id, row.Props); err != nil {
			return nil, err
		}
	}

	// Policy rows are admitted at write time for the same reason triggers are:
	// the merged result must be a rule the door can act on. An actionless rule,
	// a misspelled glob or a kind reference this repository does not know
	// matches nothing, which on this kind reads as a gate that is open
	// (engine/policy.go). The registry read holds the SHARED registry-dependency
	// lock for the reason the trigger admission above does: a bundle upgrade's
	// exclusive side must not drop the kind across this check.
	if sp.ty.Identity == vocabulary.KindRecordPatchPolicy && !t.internal {
		if err := t.lockRegistryDepShared(); err != nil {
			return nil, err
		}
		if err := validatePolicyRow(t.declarations(), row.Props); err != nil {
			return nil, err
		}
		if err := t.admitPolicyOverride(sp.id, row.Props); err != nil {
			return nil, err
		}
	}

	// Bundle-owned types carry the lifecycle rules (engine/bundles.go):
	// a disabled bundle's inputs and accounts are frozen. No cardinality
	// rule lives here: records of an input's kind are ordinary.
	if err := t.checkBundleWrite(sp.ty, sp.id, create || sp.resurrect); err != nil {
		return nil, err
	}
	// External create of a bundle's config/account record is owner-only: the
	// facility and connector never stand one up.
	if err := t.checkBundleOwnerGate(sp.ty); err != nil {
		return nil, err
	}
	// Per-property ownership, enforced after the merged row is known: a
	// `writer:`-restricted property (tokenRef/tokenStatus/grantedScopes →
	// oauth; syncToken/lastSyncedAt/syncStatus → connector; email/toggles →
	// owner) accepts a change only from its role's actor.
	if err := t.checkPropertyOwnership(sp.ty, accepted); err != nil {
		return nil, err
	}
	// A where the hands are held to reads the row as it lands, and a role
	// written holds its wheres to the declarations (rolewhere.go).
	if err := t.checkRecordRules(sp.recordRules, sp.ref(), before, row); err != nil {
		return nil, err
	}
	if err := t.guardRoleWrite(sp, row); err != nil {
		return nil, err
	}
	// Whose rules hold the run's work, which the engine writes after the
	// hand's own checks: no hand names it (heldto.go).
	accepted = t.stampHeldTo(sp, row, before, create, accepted)
	accepted = t.stampExternalDelivery(sp.ty, row, before, accepted)
	// The newest message of a thread this write settles, the engine's too
	// (threadmarks.go).
	if accepted, err = t.stampLastMessage(sp, row, accepted); err != nil {
		return nil, err
	}
	// What the write adds to a thread's cost, by the hour (spend.go), and what
	// its next run waits for (agentpause.go).
	if accepted, err = t.stampHourlyCost(sp, row, before, accepted); err != nil {
		return nil, err
	}
	accepted = t.stampNextRun(sp, row, accepted, deleted)

	title, err := t.deriveTitle(sp.ty, row)
	if err != nil {
		return nil, err
	}
	row.Title = title
	// The row is stamped with the version of the declaration every check
	// above ran against. The stamp rides the delta below and
	// lands only when the row moves (rows.go upsertRecord), so a re-put of
	// identical data leaves it naming the version that last wrote the columns.
	row.KindVersion = sp.ty.Version

	if sp.ty.Identity == typeProvider {
		accepted, err = t.clearProviderBindingOnEndpointChange(sp.ty, sp.ref(), before, row, sp.props, accepted, deleted)
		if err != nil {
			return nil, err
		}
	}

	// Secret-typed property values move into the sealed store here, at the
	// storage boundary: the JSONB that lands in the row, and the changelog
	// delta derived from it, carry an opaque ref and never the material.
	// Comparison and projection above ran on plaintext; substitution here
	// keeps both unchanged.
	accepted, err = t.storeSecretProps(sp.ty, sp.ref(), before, row, accepted)
	if err != nil {
		return nil, err
	}

	if sp.ty.Identity == vocabulary.KindLLMMCPServer {
		accepted, err = t.withdrawMCPGrant(sp, before, row, accepted, deleted)
		if err != nil {
			return nil, err
		}
		if accepted, err = t.dropReplacedHeaders(row, accepted, deleted); err != nil {
			return nil, err
		}
		if !t.movingSecret || propString(row, "grantBinding") == "" {
			accepted, err = stampMCPGrantBinding(before, row, sp.resurrect, accepted)
			if err != nil {
				return nil, err
			}
		}
	}
	if sp.ty.Identity == vocabulary.KindLLMEnvironment {
		if accepted, err = t.stampVariablesBinding(sp, row, accepted, deleted); err != nil {
			return nil, err
		}
		if accepted, err = t.unbindProposed(before, row, accepted, deleted); err != nil {
			return nil, err
		}
		if accepted, err = t.stampNeeds(row, accepted, deleted); err != nil {
			return nil, err
		}
	}
	if sp.ty.Identity == kindSecret {
		accepted = t.settlePublicKey(row, accepted, deleted)
	}
	if sp.ty.Identity == vocabulary.KindLLMEnvironmentProvider {
		accepted = t.stampMachine(sp, before, row, accepted, deleted)
	}

	// The record lands through the fold, as a delta carrying its values: the
	// same effect the changelog entry below will hold, applied by the same function a
	// rebuild replays it with (fold.go). `force` is the annotation change that
	// must move the row even though no column of it did; `restored` lifts the
	// tombstone the put landed on.
	res, err := t.foldRow(before, row, subChanged, sp.resurrect)
	if err != nil {
		return nil, err
	}
	changed, created := res.changed, res.created
	if res.row != nil {
		row = res.row
	}
	// A write that changed nothing writes no changelog row: re-syncing
	// identical data must stay silent.
	if changed {
		t.noteNewestItem(sp.ty, row)
		// The manager, vector and sealed rows follow what the restore
		// rewrote, as a conversion's follow a live record's (restore.go).
		if err := t.settleRestoreShape(sp.ref(), sp, shape); err != nil {
			return nil, err
		}
		// The marks, per accepted property (decision 0284): a delete drops
		// the mark, so the next recompute may refill the property; a link a
		// mapping fills carries none, because its declaration says which
		// mapping fills it and only merge and split move it; recompute marks
		// what it wrote with the sources behind it and pins nothing; and every
		// direct write marks its own hand, pinned by the hand's type, and the
		// saved secret it chose.
		marks := map[string]mark{}
		for _, name := range accepted {
			p, declared := sp.ty.Prop(name)
			switch {
			case deleted[name], declared && p.MappedBy != "":
				if err := t.unmark(sp.ref(), name); err != nil {
					return nil, err
				}
			case t.recomputing:
				marks[name] = mark{DerivedFrom: t.recomputeSources[name], SetAt: t.now}
			default:
				m := t.directMark(t.actor)
				m.DerivedFrom = sp.chosen[name]
				marks[name] = m
			}
			if declared {
				t.noteLongRefs(sp.ref(), name, p, row.Props[name])
			}
			// A carried record brings its vectors and its queue with it
			// (move.go carryVectors): its text is the text they were made of.
			if p, ok := sp.ty.Prop(name); ok && p.Embed && !t.movingRecords {
				if err := t.enqueueEmbed(sp.ref(), name); err != nil {
					return nil, err
				}
			}
		}
		if err := t.setMarks(sp.ref(), marks); err != nil {
			return nil, err
		}
		if created {
			payload["created"] = true
		}
		// A carried record's line says where it came from, as its old row's
		// tombstone says where it went: the same record arriving, which no
		// trigger delivers (matchChanges, decision record 0078).
		if t.movingRecords && t.movedFrom != "" {
			payload["movedFrom"] = t.movedFrom
		}
		// A write that only moves the names a record holds to where they now
		// point says so, as the move's own repoint lines do (move.go
		// repointRecord): the record says the same thing as before.
		if len(t.repointing) > 0 {
			payload["repointed"] = t.repointing
		}
		if sp.resurrect {
			payload["restored"] = true
		}
		shape.annotate(payload, accepted, undeclaredStates)
		if t.recomputing {
			payload["mechanism"] = "mapping"
			payload["triggeredBy"] = actorID(t.recomputeInitiator)
		}
		if len(sp.states) > 0 {
			payload["states"] = row.States
		}
		if err := t.appendChange(t.actor, sp.op, sp.id, sp.ty.Identity, payload); err != nil {
			return nil, err
		}
		// A created (or restored) trigger's bookkeeping initializes in ITS
		// OWN transaction, cursor at the creation's seq: the trigger reacts
		// to what happens next, and a write between creation and the first
		// dispatch is never skipped.
		if sp.ty.Identity == typeTrigger && (created || sp.resurrect) {
			if err := t.initTriggerBookkeeping(sp.id, row.Props); err != nil {
				return nil, err
			}
		} else if sp.ty.Identity == typeTrigger {
			// An edited trigger (its source, its guard, its enabled flag,
			// an upgrade of the bundle that declares it) pins its scan
			// position into the ledger here, so a replay applies the new
			// definition from this write on and never to the rows the old
			// one scanned past (delivery.go pinTriggerCursor).
			if err := t.pinTriggerCursor(sp.id); err != nil {
				return nil, err
			}
			if err := t.initEditedSchedule(sp.id, row.Props); err != nil {
				return nil, err
			}
		}
	}

	// A source record's write is recompute's trigger: the record it points
	// at recomputes from the whole set. Every such write asks for it,
	// changed or not, so the subject converges even when this write was a
	// no-op re-sync; recompute passes on one it already settled in this
	// transaction. Because recompute itself flows through this path, an
	// unchanged recompute writes nothing.
	if !t.recomputing {
		for _, m := range srcMappings {
			if err := t.recomputeSubjectOf(sp.ref(), m); err != nil {
				return nil, err
			}
		}
	}
	// The ambiguity mark reads what ensureSubject decided above, now that
	// the row it marks is stored (ambiguous.go).
	if len(srcMappings) > 0 {
		if err := t.markAmbiguous(sp.ref(), parked); err != nil {
			return nil, err
		}
	}

	// A put onto a tombstone brings a mapped target back with no offer rows:
	// its tombstone deleted them (afterTombstone), and the sources still
	// naming it did not recompute it while it was gone. Offers only: the
	// values are the writer's, and a rebuild derives these same rows.
	if sp.resurrect && !t.recomputing {
		if err := t.syncOffersOf(sp.ref()); err != nil {
			return nil, err
		}
	}

	// A property DELETED on a mapped target is a release: the
	// same transaction recomputes from live sources, so the property refills
	// on the spot — no unpin verb, no flag lifecycle. The row is reloaded so
	// the caller sees what the recompute refilled.
	mapped := len(t.declarations().MappingsTo(sp.ty.Identity)) > 0
	recomputed := false
	if changed && !t.recomputing && len(deleted) > 0 && mapped {
		if err := t.recompute(sp.ref()); err != nil {
			return nil, err
		}
		recomputed = true
		fresh, err := t.loadRow(sp.ref(), false)
		if err != nil {
			return nil, err
		}
		if fresh != nil {
			row = fresh
		}
	}

	// The other half of the orphan mark (orphans.go). A write onto a mapped
	// target does not recompute it — nothing about its sources changed — but
	// it may have pinned a property, or given the last pin back, and the
	// mark reads both. The recompute above already did it
	// where it ran.
	if changed && !t.recomputing && !recomputed && mapped {
		if err := t.syncOrphaned(sp.ref()); err != nil {
			return nil, err
		}
	}

	if pendingDiff && sp.op == substrate.OpPatch {
		if err := t.applyEditDiff(row); err != nil {
			return nil, err
		}
	}
	if pendingMerge && sp.op == substrate.OpPatch {
		if err := t.applyMergeRequest(row); err != nil {
			return nil, err
		}
	}
	// A resolved record reports back to the thread its marker names: a
	// `system` llm/message carrying the kind's envelope and the entries this
	// resolution wrote (the record's own patch, and whatever the
	// transition's onEnter applied), and — after commit — the thread resumes
	// so the agent hears it. Ordered after applyEditDiff, so an accept that
	// rolls back reports nothing.
	if notify != nil && sp.op == substrate.OpPatch {
		if err := t.recordResolution(sp.ty, row, notify, t.entries[entriesMark:]); err != nil {
			return nil, err
		}
	}
	// What waits on a person in the thread this record names is counted
	// again where the write created or resolved it (threadmarks.go).
	if changed {
		if err := t.settleMachineRecords(sp.ty.Identity, before, row); err != nil {
			return nil, err
		}
		if err := t.syncWaitingOnPerson(sp.ty.Identity, before, row); err != nil {
			return nil, err
		}
	}
	sp.created = created
	return row, nil
}

// machineNotifies reports whether any of a machine's transitions carries the
// `notifies:` marker — the machines whose resolutions demand ifVersion.
func machineNotifies(m *vocabulary.Machine) bool {
	for _, tr := range m.Transitions {
		if tr.Notifies != "" {
			return true
		}
	}
	return false
}

// The two declared transition effects (schema/load.go onEnterActions).
const (
	onEnterApplyDiff  = "applyDiff"
	onEnterApplyMerge = "applyMerge"
)

// appliesDiff reports whether a type's machines can apply a stored diff to
// another record — the types whose writes must record a target version.
func appliesDiff(ty *vocabulary.Kind) bool {
	for _, m := range ty.Machines {
		for _, tr := range m.Transitions {
			if tr.OnEnter == onEnterApplyDiff {
				return true
			}
		}
	}
	return false
}

// stampTargetVersion records the target's current version on the write that
// points an edit at it, unless the writer asserted one itself.
func (t *txn) stampTargetVersion(sp *applySpec, row *erow, target eref, accepted *[]string) error {
	if !appliesDiff(sp.ty) {
		return nil
	}
	if _, ok := sp.props[propTargetVersion]; ok {
		return nil
	}
	tgt, err := t.loadRow(target, false)
	if err != nil {
		return err
	}
	if tgt == nil {
		return fmt.Errorf("%w: edit target %s", substrate.ErrNotFound, target.ID)
	}
	row.Props[propTargetVersion] = tgt.Version
	*accepted = append(*accepted, propTargetVersion)
	return nil
}

// checkRequiredProps holds the MERGED ROW to every `required:` its kind
// declares. It runs on every write, not only at birth, because `required` is a
// statement about the record and not about the patch: a write that clears the
// last value of a required property is refused, and a write that never mentions
// one is not.
//
// A declared `default:` is what keeps a required property writable without
// naming it, and withDefaults has already filled it on a create. A record
// stored before its property was declared required is admission's business,
// not this check's: the apply backfills the default onto it (convert.go) or,
// without a default, refuses the declaration change (schemadiff.go).
//
// This is a kind's OWN properties; a `required:` FIELD is held to the object
// the write stores, where the object is coerced and a field's `default:` is
// filled (coerceObject, in validate.go).
//
// NO ACTOR IS EXEMPT, internal writes included, and that is the point: a record
// the engine wrote without a required value could never be repaired, because
// every later write to it would be refused for the value the engine left out.
// checkManagedProps bypasses internal writes because the engine IS that
// property's writer; `required` is about the record's shape, and the record has
// one shape whoever wrote it.
func (t *txn) checkRequiredProps(sp *applySpec, row *erow) error {
	var problems []string
	for _, name := range sp.ty.PropOrder {
		p := sp.ty.Props[name]
		// A state property always holds a state (a create is born in the
		// machine's initial one), so `required` on one asks for nothing.
		if !p.Required || p.IsState() {
			continue
		}
		var v any
		if sp.ty.UsesHot(name) {
			// A trait-bound instant lives in its own column, never in the
			// property map. Nothing declares a required one today (a trait
			// variant is `name: datatype`, and a kind may not redeclare the
			// property the trait binds), so this arm exists to keep the write
			// path and the admission count reading the same place if one ever
			// does (missingValueCount, in schemadiff.go).
			if ts := hotColumnOf(row, name); ts != nil {
				v = ts.Format(time.RFC3339Nano)
			}
		} else {
			v = row.Props[name]
		}
		if emptyValue(v) {
			problems = append(problems, fmt.Sprintf("props.%s: %s requires a value", name, sp.ty.Name))
		}
	}
	if len(problems) > 0 {
		return &substrate.ValidationError{Problems: problems}
	}
	return nil
}

// emptyValue reports whether a stored value holds nothing, which is what does
// not satisfy `required`. An empty list or map names no value: a required
// repeated reference would otherwise meet "requires a target" by carrying none.
// An empty string is the unfilled form field the declaration exists to refuse.
//
// `emptyJSONValues` (schemadiff.go) is this rule in SQL, and admission counts
// with it: the door that refuses adding `required` and the door that refuses
// the write have to draw one line, or a declaration lands that no later write
// to those rows can satisfy.
func emptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// hotColumnOf reads the row column a trait-bound property occupies.
func hotColumnOf(row *erow, name string) *time.Time {
	switch name {
	case substrate.PropAt:
		return row.At
	case substrate.PropEndsAt:
		return row.EndsAt
	case substrate.PropDueAt:
		return row.DueAt
	}
	return nil
}

// checkBundleOwnerGate refuses every write of a bundle's config or account
// record by an app's token. Who else may write one is the one check's
// (authorizeWrite): they are control kinds of the settings class. Internal
// writes (facility teardown, purge, mirrors) bypass.
func (t *txn) checkBundleOwnerGate(ty *vocabulary.Kind) error {
	if t.internal || !t.isBundleOwnerGated(ty) {
		return nil
	}
	// An app's token writes none of them, a patch included: their owner
	// properties are the connection's settings, which the owner alone
	// changes.
	if t.scoped {
		return fmt.Errorf("%w: an app's token does not write a %s: connections are managed by a person",
			substrate.ErrForbidden, ty.Name)
	}
	return nil
}

// installedCode reports whether this write is installed code's: a function's
// or an agent's run, which the dispatcher marks as it applies the run's
// effects (setEffectEmit), or any hand whose actor is a function, an agent
// or a package.
func (t *txn) installedCode() bool {
	switch substrate.ActorTypeOf(t.actor) {
	case substrate.ActorTypeFunction, substrate.ActorTypeAgent, substrate.ActorTypePackage:
		return true
	}
	return t.effEmitSet
}

// refuseInstalledPolicyWrite refuses a policy write by installed code, by
// whatever path it reaches the record: a function's effect, a function it
// calls, an agent's write or function tool, a provider's sync, and a change
// request any of them accepts, whose materialization writes in the same
// transaction. Every one of them is installed code's (installedCode: the
// dispatcher's mark, or a function's, an agent's or a package's hand), and
// every write lands through apply or softDeleteIf, so this is the one place
// they all pass. A policy is a gate: one installed code could write is one it
// could open. A person accepting a request installed code proposed is the
// person's hand, and lands.
func (t *txn) refuseInstalledPolicyWrite(kind string, op substrate.Op) error {
	switch kind {
	case vocabulary.KindLLMGrant, vocabulary.KindLLMEnvironment, vocabulary.KindLLMCodeRepository, vocabulary.KindLLMEnvironmentProvider, vocabulary.KindLLMAgentBridge, vocabulary.KindLLMAgentTarget:
		if !t.exempts(kind) && !t.personalAgentDecision() {
			return fmt.Errorf("%w: only the owner can change environments and grants", substrate.ErrForbidden)
		}
	case vocabulary.KindLLMWorkspace, vocabulary.KindLLMTask, vocabulary.KindLLMArtifact:
		if !t.exempts(kind) && (op != substrate.OpDelete || t.installedCode() || t.scoped || !substrate.IsPerson(t.actor)) {
			return fmt.Errorf("%w: workspace history is recorded by the engine", substrate.ErrForbidden)
		}
	case vocabulary.KindLLMWatch:
		if !t.exempts(kind) && !((op == substrate.OpDelete || op == substrate.OpPatch) && !t.installedCode() && !t.scoped && substrate.IsPerson(t.actor)) {
			return fmt.Errorf("%w: workspace watches are managed by the engine", substrate.ErrForbidden)
		}
	}
	if kind != vocabulary.KindRecordPatchPolicy || !t.installedCode() {
		return nil
	}
	return fmt.Errorf("%w: %s is the owner's hand alone — installed code never writes the door's own rules, by any path (%s by %s)",
		substrate.ErrForbidden, kind, op, t.actor)
}

// decidesOn permits only a patch of the exact request or approval the
// API checked against the app's grant (decision 0195).
func (t *txn) decidesOn(sp *applySpec) bool {
	return t.scoped && t.decides != "" && sp.op == substrate.OpPatch &&
		(sp.ty.Identity == vocabulary.KindRecordPatchRequest || sp.ty.Identity == vocabulary.KindLLMApproval) &&
		t.decides == vocabulary.RecordPath(sp.ty.Identity, sp.id)
}

// isBundleOwnerGated reports whether a type is a bundle input's kind or an
// account record — the records whose external create/delete is owner-only.
func (t *txn) isBundleOwnerGated(ty *vocabulary.Kind) bool {
	if ty.Implements(vocabulary.TraitAccountConfigCore) {
		return true
	}
	b, ok := t.declarations().BundleOf(ty.Package)
	return ok && bundleInputKind(b, ty.Identity)
}

// checkPropertyOwnership holds every CHANGED property with a `writer:` to
// the types of actor it names (decision 0290), by the type of the hand that
// chose the value. Enforced uniformly, including internal writes, so the sync
// function, the person and the OAuth facility each write only their own
// hands; the console's form is a convenience, not the boundary. The engine's
// own pass writes any property (systemDecides), and no other hand writes a
// guarded property it could not before (systemhands_test.go lists the
// system's sites).
//
// A mapping's recompute writes no guarded property, whoever started it. The
// value it carries was chosen by whoever wrote the winning source, and what
// the engine stores of that (a source record's manager, the first of a
// union's contributors) is attribution, not proof of who chose each value,
// so nothing here could hold it to that hand. The write that would carry or
// remove such a value is refused, as the direct write by an unknown hand
// would be.
func (t *txn) checkPropertyOwnership(ty *vocabulary.Kind, accepted []string) error {
	if t.systemDecides() {
		return nil
	}
	for _, name := range accepted {
		p, ok := ty.Prop(name)
		// The conversation writes the validated attachments under the sender's
		// actor. A direct record write must never cause a model to read a blob.
		if ty.Identity == typeMessage && name == "images" && t.exempt == exemptConversation && !t.recomputing {
			continue
		}
		if !ok || p.Writers == nil {
			continue
		}
		if t.recomputing {
			return fmt.Errorf("%w: %s.%s is written by %s, and a mapping writes no property that names its writers: write it directly",
				substrate.ErrForbidden, ty.Identity, name, strings.Join(p.Writers, " or "))
		}
		typ, who := t.writerOf(t.actor)
		if typ == substrate.ActorTypeSystem || p.WrittenBy(typ) {
			continue
		}
		// The hand in words, never its spelling: an accepted change request
		// stores the refusal (handWords).
		return fmt.Errorf("%w: %s.%s is written by %s, not by %s",
			substrate.ErrForbidden, ty.Identity, name, strings.Join(p.Writers, " or "), who)
	}
	return nil
}

// systemDecides reports whether a write is the engine's own pass, deciding or
// replaying a value, which writes any property. A recompute carries its
// sources' values and a policy's acceptance carries a request's, so neither
// is, though both write as a hand of the system's type.
func (t *txn) systemDecides() bool {
	return substrate.ActorTypeOf(t.actor) == substrate.ActorTypeSystem && !t.recomputing && !isPolicyActor(t.actor)
}

// writerOf is the type a guarded property holds a hand to, and the hand in
// words with it for a refusal. A policy rule accepts for the person whose
// rule it is, and is held as the person is, as the owner tier held it
// before. A scoped token whose hand reads as the person (one whose client id
// names no app) is held to no type, as `owner` refused a scoped token.
func (t *txn) writerOf(hand substrate.Actor) (string, string) {
	typ := substrate.ActorTypeOf(hand)
	switch {
	case isPolicyActor(hand):
		return substrate.ActorTypePerson, "a policy rule, which accepts for the person (person)"
	case t.scoped && typ == substrate.ActorTypePerson:
		return "", "the owner through a scoped token that names no app"
	case typ == "":
		return "", handWords(hand) + " (an actor of no type)"
	}
	return typ, handWords(hand) + " (" + typ + ")"
}

// isPolicyActor reports whether a hand is a change-request policy rule's
// (judge.go decideAsPolicy).
func isPolicyActor(hand substrate.Actor) bool {
	return strings.HasPrefix(string(hand), "policy:")
}

// checkManagedProps holds a SUPPLIED managed property to the value the row
// already holds, the same answer the declaration door gives
// (checkDeclarationWrite): absent is fine, since the engine stamps it; an
// echo EQUAL to the stored value is fine, so `get -o yaml | apply -f` still
// round-trips; anything else is refused. The engine's own stamps never pass
// through here (a transition writes row.Props directly), and an internal
// write is the engine's hand, so it bypasses like the other internal gates.
func (t *txn) checkManagedProps(sp *applySpec) error {
	if t.internal {
		return nil
	}
	for _, name := range sortedKeys(sp.props) {
		p, ok := sp.ty.Prop(name)
		if !ok || !p.Managed {
			continue
		}
		// A SUBJECT SLOT is managed and has its own rule, which is not this
		// one. A mapping synthesizes it `managed: true` so a client renders it
		// read-only (record 96), but the slot is legitimately WRITTEN at
		// create — a connector that already knows the subject names it, and
		// match-or-mint fills it otherwise. checkSubjectWrite is what refuses
		// the thing managed means here: moving it afterwards, which is merge
		// and split and nothing else.
		if p.Subject {
			continue
		}
		var held any
		if sp.existing != nil {
			held = sp.existing.Props[name]
		}
		if jsonEqual(held, sp.props[name]) {
			continue
		}
		return fmt.Errorf("%w: %s.%s: the engine stamps it; drop it or send the stored value",
			substrate.ErrValidation, sp.ty.Identity, name)
	}
	return nil
}

// storeSecretProps moves every ACCEPTED secret-typed property value into the
// sealed store at the storage boundary, leaving the ref in its place, so the
// records fold and the changelog delta both carry an opaque address and
// never the material. Authorship and server-side state decide what each
// value is, never the value's own bytes:
//
//   - a property this write did not accept carries its stored ref through
//     the merge untouched;
//   - an accepted value naming an existing sealed row OF THIS RECORD is a
//     carried ref ONLY for the property that already owns the row, or for a
//     row inserted in this txn no property owns yet: the auth and OAuth
//     machinery insert their material first and put the ref through here
//     second, in one transaction. A value naming a row a DIFFERENT property of
//     this record owns is refused, so two properties cannot alias one row and
//     have a rotation of either erase the other (#233);
//   - an accepted plaintext equal to the current material keeps the current
//     ref AND leaves the accepted list, so a re-pasted secret neither mints
//     a delta nor steals the property's manager attribution;
//   - any other accepted value stores under a fresh ref, and the ref it
//     replaces is DELETED: rotation erases material rather than retiring it
//     into the append-only changelog. An accepted deletion erases the same
//     way. The erasure removes the live `sealed` row and its file under
//     sealed/ and nothing else: dead tuples and the WAL, on the primary and
//     on any replica, keep its ciphertext until Postgres reclaims them, and
//     every dump or copy of the directory taken while the old value was
//     current keeps it for as long as the copy exists, still opening under
//     the repository's unchanged DEK (docs/operations.md).
//
// Returns the accepted list with the no-op names pruned.
func (t *txn) storeSecretProps(ty *vocabulary.Kind, owner eref, before, row *erow, accepted []string) ([]string, error) {
	hasSecret := false
	for _, name := range ty.PropOrder {
		if ty.Props[name].Secret() {
			hasSecret = true
			break
		}
	}
	if !hasSecret {
		return accepted, nil
	}
	authored := make(map[string]bool, len(accepted))
	for _, name := range accepted {
		authored[name] = true
	}
	beforeRef := func(name string) string {
		if before == nil {
			return ""
		}
		if old, ok := before.Props[name].(string); ok && strings.HasPrefix(old, secretRefPrefix) {
			return old
		}
		return ""
	}
	// ownerBefore maps each sealed ref a secret property held BEFORE this write
	// to that property. A carried ref is legitimate only for the property that
	// already owns the row (the `get -o yaml | apply` round-trip) or for a row
	// the auth/OAuth machinery inserted for it in this same txn (no property
	// owns it yet, so it is absent here). A value naming a row a DIFFERENT
	// property owns is refused rather than stored: two properties on one row
	// alias, and rotating either runs `DELETE FROM sealed` on the row the other
	// still points at, erasing live material (#233).
	ownerBefore := map[string]string{}
	if before != nil {
		for _, name := range ty.PropOrder {
			if !ty.Props[name].Secret() {
				continue
			}
			if v, ok := before.Props[name].(string); ok && v != "" {
				ownerBefore[v] = name
			}
		}
	}
	drop := map[string]bool{}
	for _, name := range ty.PropOrder {
		if !ty.Props[name].Secret() || !authored[name] {
			continue
		}
		s, ok := row.Props[name].(string)
		if !ok || s == "" {
			// An accepted deletion (or clear) with a stored ref behind it
			// erases the material now.
			if old := beforeRef(name); old != "" {
				if _, err := t.exec(`DELETE FROM sealed WHERE ref = $1`, old); err != nil {
					return nil, err
				}
			}
			continue
		}
		carried, err := t.sealedRefOf(s, owner)
		if err != nil {
			return nil, err
		}
		if carried {
			if prev, ok := ownerBefore[s]; ok && prev != name {
				return nil, fmt.Errorf("%w: %s.%s names the sealed secret held by %s: a secret property may not adopt another property's ref",
					substrate.ErrValidation, ty.Identity, name, prev)
			}
			continue
		}
		old := beforeRef(name)
		if old != "" {
			// openSealedRef locks the row FOR UPDATE, serializing the compare
			// with a concurrent rotation's delete.
			cur, err := t.openSealedRef(old)
			switch {
			case err == nil:
				// The compare is constant-time, which closes the timing channel
				// and not the observable-effect channel: an equal re-paste keeps
				// the ref and mints no delta, so `get -o yaml | apply` does not
				// churn a secret's attribution, but a matching guess then bumps
				// no version and takes no attribution where a wrong guess does
				// all three. The write path is a one-bit-per-guess equality
				// oracle for an actor that can write the property but not read it
				// back (query.go's sensitiveProp records the read-side half of
				// this trade). Under the single-writer model a token has full
				// repository access, so this is documented, not closed: keeping
				// the re-paste no-op is the deliberate side of the trade (#234).
				if subtle.ConstantTimeCompare(cur, []byte(s)) == 1 {
					row.Props[name] = old
					drop[name] = true
					continue
				}
			case errors.Is(err, sql.ErrNoRows):
				// The row is gone (a concurrent rotation or teardown won):
				// nothing to compare against and nothing to erase.
				old = ""
			default:
				// A row that exists but does not open means the credential
				// key is wrong: rotating THROUGH that state would erase
				// material the corrected key could still read, and mask the
				// misconfiguration. Fail the write instead.
				return nil, fmt.Errorf("substrate/engine: open stored secret %s.%s: %w", ty.Identity, name, err)
			}
		}
		ref, err := t.storeSecretValue(owner, s)
		if err != nil {
			return nil, err
		}
		row.Props[name] = ref
		if old != "" {
			if _, err := t.exec(`DELETE FROM sealed WHERE ref = $1`, old); err != nil {
				return nil, err
			}
		}
	}
	if err := t.settleSecretsLeftBehind(ty, owner, row, accepted); err != nil {
		return nil, err
	}
	if len(drop) == 0 {
		return accepted, nil
	}
	pruned := make([]string, 0, len(accepted))
	for _, name := range accepted {
		if !drop[name] {
			pruned = append(pruned, name)
		}
	}
	return pruned, nil
}

// asInt64 reads an integer stored in jsonb. A json.Number (the runner decodes
// effect numbers with UseNumber so a concurrency token keeps full 64-bit
// fidelity in transit) converts through Int64 directly — never through
// float64, which would round a version past 2^53 to a neighboring integer and
// accept it as that different precondition. Everything else falls back through
// the float path (a value that round-tripped through float64 already).
func asInt64(v any) (int64, bool) {
	if n, ok := v.(json.Number); ok {
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return i, true
	}
	f, err := asFloat(v)
	if err != nil || f != float64(int64(f)) {
		return 0, false
	}
	return int64(f), true
}

// The request ops recordpatchrequest carries: a change request is
// a patch by default (back-compat — an existing request stores no `op`), and
// may instead CREATE or DELETE its target on accept. All three flow through
// the same reviewed transition; nothing here writes without an accept.
const (
	opPatch  = "patch"
	opCreate = "create"
	opDelete = "delete"
)

// propDecision is the change-request state property whose transition to
// accepted/rejected is the reviewed decision.
const propDecision = "decision"

// canonicalizeResubmittedDiff makes an IDENTICAL re-proposal a no-op. A replayed
// delivery stages the same effect again — the same request id, the same bare
// diff — while the stored diff is the wrapper form admission normalised it into;
// compared raw the two differ, and the envelope guard would refuse the replay as
// an attempted swap and park the delivery. So the incoming diff is normalised
// against the request's FROZEN op and target first, and adopted only where it
// turns out to BE the stored value. A diff that normalises to something else, or
// does not normalise at all, is left exactly as the writer sent it, for the guard
// to refuse — including the identical re-put of a row that predates admission,
// which stays the no-op it always was.
func (t *txn) canonicalizeResubmittedDiff(sp *applySpec) error {
	next, named := sp.props["diff"]
	if !named {
		return nil
	}
	stored := sp.existing.Props["diff"]
	if jsonEqual(stored, next) {
		return nil
	}
	diff, ok := next.(map[string]any)
	if !ok {
		return nil
	}
	op := requestOp(sp.existing.Props)
	if op == opDelete {
		return nil
	}
	ident := ""
	if op == opCreate {
		ident, _ = sp.existing.Props["targetKind"].(string)
	} else {
		ident = referenceTargetOf(sp.existing, propTarget).Kind
	}
	var ty *vocabulary.Kind
	if ident != "" {
		// An unresolvable kind cannot canonicalize anything: leave the write to
		// the guard rather than refusing the re-put here.
		resolved, err := t.resolveType(ident)
		if err != nil {
			return nil
		}
		ty = resolved
	}
	norm, err := normalizeDiffFor(t.coercer(), ty, diff, op)
	if err != nil {
		return nil
	}
	if jsonEqual(stored, norm) {
		sp.props["diff"] = norm
	}
	return nil
}

// guardImmutableEnvelope refuses a write that would alter the reviewed
// envelope of an already-existing change request: the operation
// verb, its target fields and the diff are frozen at propose time. `decision`
// (the state) and `rationale` stay mutable — deciding is the whole point, and a
// note is harmless. The stored value may be re-asserted identically (an
// idempotent re-put, in whichever input shape the writer spells it —
// canonicalizeResubmittedDiff runs first), but never changed. The `target`
// reference is guarded in apply, where the write's resolved target is compared to
// the current one (a re-sync of the same target is fine; a swap is not).
//
// `adjustedDiff` is frozen the same way, except on the one write admitAdjustedDiff
// admitted it on (adjusting): the owner's accept.
func guardImmutableEnvelope(sp *applySpec, adjusting bool) error {
	for _, name := range []string{"op", "targetKind", "targetId", "diff", propAdjustedDiff, propIfVersion, "policy", "policyRevision", msgRelThread, propHeldFunction} {
		next, named := sp.props[name]
		if !named {
			continue
		}
		if name == propAdjustedDiff && adjusting {
			continue
		}
		if !jsonEqual(sp.existing.Props[name], next) {
			if name == propAdjustedDiff {
				return fmt.Errorf("%w: adjustedDiff is immutable once written: it records what the owner's accept applied",
					substrate.ErrForbidden)
			}
			return fmt.Errorf("%w: %s is immutable on a proposed change request — the reviewed envelope is fixed at propose time",
				substrate.ErrForbidden, name)
		}
	}
	return nil
}

// admitAdjustedDiff admits the owner's adjustment of a request's values
// (decision 0115). It rides the write that moves `decision` from proposed to
// accepted and no other, so the values the accept applies are the ones the
// deciding owner wrote in the same breath, and it is admitted exactly as a
// proposed diff is (normalizeDiffFor against the target's kind) before the
// transition's applyDiff re-validates it against the target. Only the owner's
// hand adjusts: installed code and the policy judge accept or reject what was
// proposed, since an adjusting callable is a writer that skipped review.
//
// It reports whether this write adjusts, which is what lets the envelope guard
// admit the one write of a property it otherwise freezes. An adjustment that
// is already stored falls through to the guard, which refuses any change to it.
func (t *txn) admitAdjustedDiff(sp *applySpec) (bool, error) {
	next, named := sp.props[propAdjustedDiff]
	if !named || next == nil {
		return false, nil
	}
	if _, stored := sp.existing.Props[propAdjustedDiff]; stored {
		return false, nil
	}
	// A put onto a tombstoned request resurrects it with its states set
	// directly and never runs the accept's applyDiff, so it may not store
	// values that were never applied.
	if sp.op != substrate.OpPatch || sp.resurrect ||
		sp.existing.States[propDecision] != "proposed" || sp.states[propDecision] != decisionAccepted {
		return false, fmt.Errorf("%w: adjustedDiff is written only with the accept: the same write moves decision from proposed to accepted",
			substrate.ErrValidation)
	}
	// The write of the request already passed the one check, which only a
	// hand that may write change requests passes; of those, a person adjusts,
	// or an app deciding what its scope reaches.
	if t.installedCode() || t.policyDecision || (t.scoped && !t.decidesOn(sp)) {
		return false, fmt.Errorf("%w: a person adjusts a change request; installed code and the policy judge decide what was proposed",
			substrate.ErrForbidden)
	}
	op := requestOp(sp.existing.Props)
	if op == opDelete {
		return false, fmt.Errorf("%w: op delete proposes no values, so there is nothing to adjust",
			substrate.ErrValidation)
	}
	diff, ok := next.(map[string]any)
	if !ok {
		return false, fmt.Errorf("%w: adjustedDiff must be an object", substrate.ErrValidation)
	}
	var ty *vocabulary.Kind
	ident := ""
	if op == opCreate {
		ident, _ = sp.existing.Props["targetKind"].(string)
	} else {
		ident = referenceTargetOf(sp.existing, propTarget).Kind
	}
	if ident != "" {
		resolved, err := t.resolveType(ident)
		if err != nil {
			return false, err
		}
		ty = resolved
	}
	norm, err := normalizeDiffFor(t.coercer(), ty, diff, op)
	if err != nil {
		return false, fmt.Errorf("adjustedDiff: %w", err)
	}
	sp.props[propAdjustedDiff] = norm
	return true, nil
}

// appliedDiff is the diff an accepted request applies: the owner's adjustment
// where the accept carried one, else what was proposed.
func appliedDiff(edit *erow) any {
	if v, ok := edit.Props[propAdjustedDiff]; ok && v != nil {
		return v
	}
	return edit.Props["diff"]
}

// propertyWritable reports whether a name may appear in a proposed diff for
// ty: a declared property (state properties included — a transition is a
// legitimate patch), the reserved title column, or a temporal column the
// type binds. The identity keys `type`/`id` are never
// writable. A SECRET-typed property is writable in principle, but a proposal
// never carries it (a raw secret must not sit in the request's non-secret json
// diff) — normalizeDiff rejects it separately.
func propertyWritable(ty *vocabulary.Kind, name string) bool {
	switch name {
	case substrate.PropTitle:
		return true
	case substrate.PropAt, substrate.PropEndsAt, substrate.PropDueAt:
		return ty.UsesHot(name)
	}
	_, ok := ty.Prop(name)
	return ok
}

// sensitiveProp reports whether name is a sensitive property of ty — the ones
// a proposed diff must never carry.
func sensitiveProp(ty *vocabulary.Kind, name string) bool {
	p, ok := ty.Prop(name)
	return ok && p.Sensitive()
}

// admitRequestDiff is the change request's ADMISSION: on the creating write it
// normalises and validates the proposed diff against the kind the accept would
// write, so a malformed proposal is a refused write at EVERY door — a
// function's put effect, the HTTP API, an agent mutation — instead of a
// diffConflict discovered when somebody accepts it. The agent propose built-in
// runs the same normalizeDiff earlier, where it can hand the model a tool error
// instead of an engine refusal; both doors share this one check.
//
// Only the creating write is admitted: the envelope is immutable afterwards
// (guardImmutableEnvelope), so a stored diff is the one admission saw, and a
// request that landed BEFORE this check keeps failing at accept — nothing here
// re-judges stored rows.
func (t *txn) admitRequestDiff(sp *applySpec) error {
	if v, named := sp.props[propAdjustedDiff]; named && v != nil {
		return fmt.Errorf("%w: adjustedDiff is the owner's, written with the accept; a proposal carries its values in diff",
			substrate.ErrValidation)
	}
	op := requestOp(sp.props)
	target := requestTarget(sp)
	// A create names the record it would mint by targetKind/targetId — that
	// record does not exist yet, so a `target` pointer on one names something
	// else entirely.
	if op == opCreate && target != "" {
		return fmt.Errorf("%w: a create request names its target by targetKind/targetId, never by the target reference — the record does not exist yet",
			substrate.ErrValidation)
	}
	if op == opDelete {
		// A delete proposes no VALUES, so a diff on one is a lie to the reviewer:
		// the accept ignores it, and what a reviewer read would not be what the
		// accept did. PRESENCE, not content — an empty diff is still a diff the
		// reviewer would read as meaningful.
		if v, named := sp.props["diff"]; named && v != nil {
			return fmt.Errorf("%w: op delete proposes no values — a delete request carries no diff",
				substrate.ErrValidation)
		}
		return nil
	}
	diff, err := requestDiffMap(sp.props)
	if err != nil {
		return err
	}
	if op == opCreate {
		ident, _ := sp.props["targetKind"].(string)
		id, _ := sp.props["targetId"].(string)
		if ident == "" || id == "" {
			return fmt.Errorf("%w: a create request needs targetKind and targetId — the kind and the id the accept would mint",
				substrate.ErrValidation)
		}
		ty, err := t.resolveType(ident)
		if err != nil {
			return err
		}
		// The id the accept would mint is judged here, against the hand that
		// proposes it, because the accept runs under the owner's actor. Only
		// when the request names it first: a decision rewrites the request
		// under the owner's hand and must not be judged as the proposer.
		if sp.existing == nil || sp.existing.Props["targetId"] != id {
			if err := t.createIDRefusal(ty, id); err != nil {
				return err
			}
		}
		return t.storeNormalizedDiff(sp, ty, diff, opCreate)
	}
	// A patch's diff is checked against the kind its `target` names. A TARGETLESS
	// patch request is legal storage (the property is not required) whose accept
	// annotates "no target"; its diff is admitted by SHAPE alone, since only the
	// property-level checks need a kind.
	var ty *vocabulary.Kind
	if target != "" {
		if ty, err = t.requestTargetKind(target); err != nil {
			return err
		}
	}
	return t.storeNormalizedDiff(sp, ty, diff, opPatch)
}

// requestOp reads a change request's verb off a property map: absent means
// patch, because an existing request stores no `op`.
func requestOp(props map[string]any) string {
	op, _ := props["op"].(string)
	if op == "" {
		return opPatch
	}
	return op
}

// requestDiffMap reads the write's proposed diff as an object. A diff that is
// present but not an object is refused here rather than silently ignored, and an
// absent one is the empty map, which normalisation refuses for the ops that need
// values.
func requestDiffMap(props map[string]any) (map[string]any, error) {
	v, named := props["diff"]
	if !named || v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: the diff must be an object", substrate.ErrValidation)
	}
	return m, nil
}

// requestTarget is the record path this write's `target` reference names, ""
// when it names none. Coercion has already run, so the value is a full path.
func requestTarget(sp *applySpec) string {
	return referencePathOf(sp.props[propTarget])
}

// requestTargetKind resolves the kind a change request's target names.
func (t *txn) requestTargetKind(target string) (*vocabulary.Kind, error) {
	ident, _, ok := vocabulary.SplitRecordPath(target)
	if !ok {
		return nil, nil
	}
	return t.resolveType(ident)
}

// storeNormalizedDiff replaces the write's diff with its normalised WRAPPER
// form, so every door stores the shape the accept transition decodes — a bare
// property map lands wrapped rather than failing at accept.
func (t *txn) storeNormalizedDiff(sp *applySpec, ty *vocabulary.Kind, diff map[string]any, op string) error {
	norm, err := normalizeDiffFor(t.coercer(), ty, diff, op)
	if err != nil {
		return err
	}
	if err := t.holdDiffQuantities(ty, norm); err != nil {
		return err
	}
	sp.props["diff"] = norm
	return nil
}

// normalizeDiffFor is admission's one normalisation: against the target's kind
// when it resolves, and by SHAPE alone when it does not (the targetless patch
// request, whose property-level checks have no kind to run against and wait for
// the accept to say "no target").
func normalizeDiffFor(c coercer, ty *vocabulary.Kind, diff map[string]any, op string) (map[string]any, error) {
	if ty != nil {
		return normalizeDiff(c, ty, diff, op)
	}
	out, propsRaw, err := splitDiff(diff, op)
	if err != nil {
		return nil, err
	}
	out["properties"] = propsRaw
	// The kind-free half of the value validation still runs: a diff whose
	// `ifVersion` is not a number or whose `labels` is not an object is not a
	// diff, whatever it would have been checked against.
	if err := validateDiffShape(c, nil, out, op); err != nil {
		return nil, err
	}
	return out, nil
}

// diffTopKeys are the top-level keys a stored diff may carry for an op:
// `properties` (the change itself) beside the envelope fields the accept path's
// own input shape declares — a patch's `ifVersion` and finalizer lists. `kind`
// and `id` are NOT among them although PutInput declares both: a create request names what it mints in targetKind/targetId, and a
// second spelling inside the diff would be silently overridden at accept.
// `ifVersion` is a PATCH key for the same reason: a create is
// create-if-absent (existingSatisfiesCreate decides a collision by shape, not by
// version), so a precondition inside a create diff would be admitted and then
// never enforced.
func diffTopKeys(op string) map[string]bool {
	top := map[string]bool{"properties": true, "labels": true, "annotations": true}
	if op == opCreate {
		return top
	}
	top["ifVersion"] = true
	top["addFinalizers"] = true
	top["removeFinalizers"] = true
	return top
}

// splitDiff is normalizeDiff's KIND-FREE half: it takes the two accepted input
// shapes apart into the envelope keys the op admits and the property map
// underneath. Run on its own where no target kind resolves.
func splitDiff(diff map[string]any, op string) (map[string]any, map[string]any, error) {
	if len(diff) == 0 {
		return nil, nil, fmt.Errorf("%w: the diff is empty — name at least one property to change", substrate.ErrValidation)
	}
	out := map[string]any{}
	propsRaw := diff
	if pv, wrapped := diff["properties"]; wrapped {
		pm, ok := pv.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("%w: diff.properties must be an object", substrate.ErrValidation)
		}
		propsRaw = pm
		allowedTop := diffTopKeys(op)
		for _, k := range sortedKeys(diff) {
			if !allowedTop[k] {
				return nil, nil, fmt.Errorf("%w: diff has an unknown top-level key %q — a change wraps its properties under \"properties\"",
					substrate.ErrValidation, k)
			}
			if k != "properties" {
				out[k] = diff[k]
			}
		}
	}
	// A proposal NAMES PROPERTY VALUES: that is what a reviewer reads and what
	// the accept applies. The accept path's own emptiness check is looser (a
	// stored labels-only or finalizer-only diff executes), and it stays that way
	// for rows that predate admission — but no door admits a new proposal that
	// changes no property, because "accept this" then means something a reviewer
	// cannot see in the diff.
	if len(propsRaw) == 0 {
		return nil, nil, fmt.Errorf("%w: the diff names no property to change", substrate.ErrValidation)
	}
	return out, propsRaw, nil
}

// normalizeDiff validates and normalises a proposed change against the target
// type's schema and returns the stored WRAPPER form `{"properties":{…}}` (plus
// whatever envelope keys diffTopKeys admits for the op) — the shape the accept
// transition decodes. splitDiff takes the two accepted input shapes apart:
//
//   - the WRAPPER form — an object carrying a `properties` key beside the
//     envelope keys diffTopKeys admits; any OTHER top-level key is rejected as
//     unknown; and
//   - the BARE form — a plain property map (a real model's `{saved:true}`),
//     coerced into `{"properties":{…}}`.
//
// A top-level `properties` key selects the wrapper form; a bare map with a
// literal `properties` property is not expressible (documented ambiguity, and
// no shipped type declares such a property). Every property named must be
// WRITABLE on ty; the immutable identity keys `type`/`id` and any undeclared
// property are rejected; and a diff that would change nothing is rejected — so
// a malformed proposal never reaches the inbox.
func normalizeDiff(c coercer, ty *vocabulary.Kind, diff map[string]any, op string) (map[string]any, error) {
	out, propsRaw, err := splitDiff(diff, op)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, name := range sortedKeys(propsRaw) {
		switch name {
		case "type", "id", "metadata":
			problems = append(problems, fmt.Sprintf("%q is immutable — a change cannot alter a record's kind or identity", name))
			continue
		}
		// Declaration is checked BEFORE the null-cleanup exception: a proposal
		// against an UNDECLARED property is a model-visible error even when it
		// is `{bogus: null}`, so a malformed name never reaches the inbox to
		// become an accept-time no-op or a legacy delete.
		if !propertyWritable(ty, name) {
			problems = append(problems, fmt.Sprintf("%q is not a property of %s", name, ty.Identity))
			continue
		}
		// A raw sensitive value must never sit in the request's json diff:
		// redaction guards the target, but the pending request would expose
		// the value under diff.properties to every reader.
		if sensitiveProp(ty, name) {
			problems = append(problems, fmt.Sprintf("%q is sensitive: a change request must not carry a raw value for it", name))
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("%w: %s", substrate.ErrValidation, strings.Join(problems, "; "))
	}
	out["properties"] = propsRaw
	// Full value validation against the schema, in a NON-writing pass: strictly
	// decode the operation-specific shape, then run the ordinary property
	// coercion, so a wrong-typed value or an undeclared nested field is refused
	// at PROPOSE time instead of only at accept.
	if err := validateDiffShape(c, ty, out, op); err != nil {
		return nil, err
	}
	return out, nil
}

// validateDiffShape strictly decodes a normalised diff into its
// operation-specific input shape and validates every value WITHOUT writing
// anything. A nil ty runs the DECODE alone — the half that needs no
// schema, for the targetless request whose properties nothing can be checked
// against.
func validateDiffShape(c coercer, ty *vocabulary.Kind, norm map[string]any, op string) error {
	raw, err := json.Marshal(norm)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if op == opCreate {
		var in substrate.PutInput
		if err := dec.Decode(&in); err != nil {
			return fmt.Errorf("%w: the create shape is invalid (%w)", substrate.ErrValidation, err)
		}
		if ty == nil {
			return nil
		}
		return validateCreateShape(c, ty, in)
	}
	var in substrate.PatchInput
	if err := dec.Decode(&in); err != nil {
		return fmt.Errorf("%w: the patch shape is invalid (%w)", substrate.ErrValidation, err)
	}
	if ty == nil {
		return nil
	}
	return validatePatchShape(c, ty, in)
}

// validatePatchShape coerces a proposed patch's properties and labels through
// the target schema without writing.
func validatePatchShape(c coercer, ty *vocabulary.Kind, in substrate.PatchInput) error {
	authored, _, _, err := splitProps(ty, in.Properties)
	if err != nil {
		return err
	}
	if _, err := c.props(ty, authored); err != nil {
		return err
	}
	if _, err := coerceLabels(context.Background(), substrate.ActorPerson, "", in.Labels); err != nil {
		return err
	}
	return nil
}

// validateCreateShape coerces a proposed create's properties and labels without
// writing. Target EXISTENCE is an accept-time concern (the record a proposed
// reference points at may be minted alongside it), so only shape is checked
// here.
func validateCreateShape(c coercer, ty *vocabulary.Kind, in substrate.PutInput) error {
	authored, _, _, err := splitProps(ty, in.Properties)
	if err != nil {
		return err
	}
	if _, err := c.props(ty, authored); err != nil {
		return err
	}
	_, err = coerceLabels(context.Background(), substrate.ActorPerson, "", in.Labels)
	return err
}

// setEffectEmit marks this transaction as EXTENSION DISPATCH: it records the
// effective emit ceiling of the bundle actor whose effects it is about to
// apply, and stamps the bundle tier onto the write context
// explicitly — the dispatcher KNOWS it is running installed
// code, so the tier is stated here, never re-derived from the actor. Called
// at every effect-application site — trigger delivery, schedule/webhook
// fire, host Call, and the agent function-tool loop — so that accepting a
// change request inside those effects can authorize the transitive write
// against the same ceiling.
func (t *txn) setEffectEmit(emit []string) {
	t.effEmit = emit
	t.effEmitSet = true
}

// authorizeRequestOp bounds an bundle actor's ACCEPT to its effective emit
// set. Owner (and machine) acceptance stays unbounded — a human
// decision is the whole point of the reviewed write. But when a FUNCTION or
// AGENT actor drives the accepted transition, materializing the target would
// otherwise let a capability that can only emit the REQUEST type write an
// arbitrary record: a confused deputy. The type checked is the type that would
// be written — `targetKind` for a create, the target record's type for a patch
// or delete. An bundle actor with no ceiling carried (a generic-API write
// under a function/agent actor) is refused outright: fail closed.
func (t *txn) authorizeRequestOp(op, targetKind string) error {
	if t.scoped && !t.internal && !t.deciding {
		return fmt.Errorf("%w: an app's token does not accept a change request", substrate.ErrForbidden)
	}
	if !t.installedCode() {
		return nil
	}
	if !t.effEmitSet {
		return fmt.Errorf("%w: %s may not accept a change request — no effective emit ceiling was carried into acceptance",
			substrate.ErrForbidden, handWords(t.actor))
	}
	for _, e := range t.effEmit {
		if e == targetKind {
			return nil
		}
	}
	return fmt.Errorf("%w: %s may not materialize a %s through an accepted %s request — %s is not in its effective emit allowlist",
		substrate.ErrForbidden, handWords(t.actor), targetKind, op, targetKind)
}

// isRequestRefusal reports whether an error from materializing an accepted
// request is a DETERMINISTIC refusal — a validation, conflict, guard, authz or
// missing-target failure that re-running would reproduce. Those are wrapped as
// a diffConflict so the still-proposed request carries a conflict annotation
// the owner can read; a non-deterministic error (a real db
// fault) propagates untouched and fails the transaction outright.
func isRequestRefusal(err error) bool {
	return errors.Is(err, substrate.ErrValidation) || errors.Is(err, substrate.ErrConflict) ||
		errors.Is(err, substrate.ErrGuard) || errors.Is(err, substrate.ErrNotFound) ||
		errors.Is(err, substrate.ErrForbidden)
}

// refusalReason is a request refusal's text with the sentinel prefixes it was
// wrapped in removed. A failed accept classifies itself — it is the accept
// that conflicts, under AcceptConflictError — so carrying the inner sentinel
// through would say the refusal twice and in two different words ("version
// conflict: validation failed: the diff applied no change"), which is what a
// client branching on the code could not read (#553). Every message these
// sentinels wrap on the accept path stands on its own without them.
func refusalReason(err error) string {
	msg := err.Error()
	for trimmed := true; trimmed; {
		trimmed = false
		for _, sentinel := range []error{
			substrate.ErrValidation, substrate.ErrConflict, substrate.ErrGuard,
			substrate.ErrNotFound, substrate.ErrForbidden, substrate.ErrLossyConversion,
		} {
			if prefix := sentinel.Error() + ": "; strings.HasPrefix(msg, prefix) {
				msg, trimmed = msg[len(prefix):], true
			}
		}
	}
	return msg
}

// applyEditDiff materializes an accepted change request in the transition's
// transaction. It branches on the request's `op`: a patch applies the
// stored diff to an existing target, a create mints the named record
// create-if-absent, a delete tombstones it — every one idempotent on replay
// and every failure a visible transition failure (a rolled-back diffConflict),
// never a silent green accept. Every deterministic refusal from the op branch
// is centralized into a diffConflict here, so a missing target,
// a vanished target, an authz refusal and a divergent create all annotate
// the request instead of failing the transaction with a bare error.
func (t *txn) applyEditDiff(edit *erow) error {
	was := t.materializing
	t.materializing = true
	err := t.materializeAccepted(edit)
	t.materializing = was
	if err == nil {
		return nil
	}
	var dc *diffConflict
	if errors.As(err, &dc) {
		return err
	}
	if isRequestRefusal(err) {
		return &diffConflict{action: onEnterApplyDiff, edit: edit.ref(), err: err}
	}
	return err
}

// materializeAccepted routes an accepted request to its op handler. The
// handlers return PLAIN sentinel errors; applyEditDiff wraps the deterministic
// ones as a diffConflict.
func (t *txn) materializeAccepted(edit *erow) error {
	op, _ := edit.Props["op"].(string)
	switch op {
	case "", opPatch:
		return t.applyPatchRequest(edit)
	case opCreate:
		return t.applyCreateRequest(edit)
	case opDelete:
		return t.applyDeleteRequest(edit)
	default:
		return fmt.Errorf("%w: unknown request op %q — one of create, patch, delete", substrate.ErrValidation, op)
	}
}

// diffEmpty reports whether a decoded patch diff would change nothing at all —
// no property, label, annotation or finalizer named. An accepted request whose
// diff is empty must FAIL the transition, never stamp decidedAt and apply
// nothing.
func diffEmpty(in substrate.PatchInput) bool {
	return len(in.Properties) == 0 && len(in.Labels) == 0 && len(in.Annotations) == 0 &&
		len(in.AddFinalizers) == 0 && len(in.RemoveFinalizers) == 0
}

// applyPatchRequest applies an accepted patch request's stored diff to its
// target, CAS'd against the version the request recorded. The decode is STRICT
// (DisallowUnknownFields) and the diff is checked for emptiness and for
// applying no change: a wrapper-less `{saved:true}` fails to decode, an empty
// `{properties:{}}` fails the emptiness check, and a diff the target already
// satisfies fails the no-op check — none of them a silent success.
func (t *txn) applyPatchRequest(edit *erow) error {
	target := referenceTargetOf(edit, propTarget)
	if target.ID == "" {
		return fmt.Errorf("%w: patch request %s has no target", substrate.ErrValidation, edit.ID)
	}
	// Resolve the target under the request lock to bound the accept (the
	// transitive patch is authorized against the accepting actor's effective
	// emit set) and to refuse a target that vanished after propose.
	canon, err := t.lockCanonical(target)
	if err != nil {
		return err
	}
	row, err := t.loadRow(canon, true)
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil {
		return fmt.Errorf("%w: patch target %s no longer exists", substrate.ErrNotFound, target.ID)
	}
	if err := t.authorizeRequestOp(opPatch, row.Kind); err != nil {
		return err
	}
	in, err := decodeDiff(edit)
	if err != nil {
		return err
	}
	if diffEmpty(in) {
		return fmt.Errorf(
			"%w: the diff changes nothing — a proposal must name at least one property to change", substrate.ErrValidation)
	}
	// The diff was computed against a version of the target; anything newer
	// means an owner write would be clobbered.
	if in.IfVersion == nil {
		v, ok := asInt64(edit.Props[propTargetVersion])
		if !ok {
			return fmt.Errorf(
				"%w: edit records no %s to check %s against",
				substrate.ErrConflict, propTargetVersion, target.ID)
		}
		in.IfVersion = &v
	}
	ent, err := t.patch(canon, in)
	if err != nil {
		return err
	}
	// No-op suppression means the target's version does not move when the diff
	// applies nothing (the stored value already matched). A green accept that
	// changed nothing is exactly the silent no-op of issue 004: fail it.
	if ent != nil && in.IfVersion != nil && ent.Version == *in.IfVersion {
		if adj, ok := edit.Props[propAdjustedDiff]; ok && adj != nil {
			return fmt.Errorf(
				"%w: the adjusted diff applied no change — the target already matches the owner's adjusted values", substrate.ErrValidation)
		}
		return fmt.Errorf(
			"%w: the diff applied no change — the target already matches the proposed values", substrate.ErrValidation)
	}
	return nil
}

// decodeDiff decodes a patch request's stored diff into a PatchInput with
// unknown fields REFUSED: a real model's wrapper-less `{saved:true}` names
// `saved` at the top level, which is not a PatchInput field, so it fails here
// instead of decoding into an empty patch that applies nothing.
func decodeDiff(edit *erow) (substrate.PatchInput, error) {
	var in substrate.PatchInput
	raw, err := json.Marshal(appliedDiff(edit))
	if err != nil {
		return in, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, fmt.Errorf(
			"%w: the diff is not shaped as a patch (%w) — wrap the changes under \"properties\"", substrate.ErrValidation, err)
	}
	return in, nil
}

// applyCreateRequest mints the record a create request names, through the
// ordinary write path under the accepting actor, with the target id the
// request was admitted with (idAdmitted). It is
// create-if-absent + idempotent on replay: the per-record advisory lock makes
// the existence check atomic (the effect ifAbsent pattern, effects.go), so a
// re-materialized request or a second request naming the same id is a no-op,
// never a reset of state a later stage owns.
func (t *txn) applyCreateRequest(edit *erow) error {
	typeIdent, _ := edit.Props["targetKind"].(string)
	targetID, _ := edit.Props["targetId"].(string)
	if typeIdent == "" || targetID == "" {
		return fmt.Errorf("%w: create request names no targetKind/targetId", substrate.ErrValidation)
	}
	ty, err := t.resolveType(typeIdent)
	if err != nil {
		return err
	}
	if err := t.authorizeRequestOp(opCreate, ty.Identity); err != nil {
		return err
	}
	in, err := decodeCreate(edit)
	if err != nil {
		return err
	}
	in.Kind = ty.Identity
	canon, err := t.lockCanonical(eref{Kind: ty.Identity, ID: targetID})
	if err != nil {
		return err
	}
	id := canon.ID
	// Under the advisory lock the check-then-put is atomic. A create against an
	// id that is already taken is idempotent — a verified no-op — ONLY when the
	// live existing record is the very thing the request would mint: same type,
	// and every proposed property already matches. Any
	// other collision — a divergent shape or a tombstone — is a diffConflict,
	// never a green accept that materialized nothing.
	row, err := t.loadRow(canon, true)
	if err != nil {
		return err
	}
	if row != nil {
		match, err := t.existingSatisfiesCreate(row, ty, in)
		if err != nil {
			return err
		}
		if match {
			return nil
		}
		return fmt.Errorf("%w: create request for %s collides with an existing %s that does not match the proposal",
			substrate.ErrConflict, id, row.Kind)
	}
	in.ID = id
	t.idAdmitted = true
	_, err = t.put(in)
	t.idAdmitted = false
	return err
}

// existingSatisfiesCreate reports whether a live record already IS what a
// create request would mint: the proposed type, and every proposed property,
// hot column and state already present with the proposed value. A
// tombstoned or wrong-type row never matches — a create neither resurrects nor
// overwrites. The proposal is coerced the way the write path would coerce it,
// so the comparison is against normalised values.
func (t *txn) existingSatisfiesCreate(row *erow, ty *vocabulary.Kind, in substrate.PutInput) (bool, error) {
	if row.DeletedAt != nil || row.Kind != ty.Identity {
		return false, nil
	}
	authored, hot, states, err := splitProps(ty, in.Properties)
	if err != nil {
		return false, err
	}
	props, err := t.coercer().props(ty, authored)
	if err != nil {
		return false, err
	}
	for _, name := range sortedKeys(props) {
		if !jsonEqual(row.Props[name], props[name]) {
			return false, nil
		}
	}
	if hot.title != nil && row.Title != *hot.title {
		return false, nil
	}
	for _, hc := range []struct {
		in  *time.Time
		cur *time.Time
	}{{hot.at, row.At}, {hot.endsAt, row.EndsAt}, {hot.dueAt, row.DueAt}} {
		if hc.in == nil {
			continue
		}
		if hc.cur == nil || !hc.in.Equal(*hc.cur) {
			return false, nil
		}
	}
	for _, name := range sortedKeys(states) {
		if row.States[name] != states[name] {
			return false, nil
		}
	}
	return true, nil
}

// decodeCreate decodes a create request's stored diff into a PutInput —
// `{properties:{…}}` — with unknown fields refused, the same strictness the
// patch path uses.
func decodeCreate(edit *erow) (substrate.PutInput, error) {
	var in substrate.PutInput
	raw, err := json.Marshal(appliedDiff(edit))
	if err != nil {
		return in, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, fmt.Errorf(
			"%w: the create shape is undecodable (%w) — wrap properties under \"properties\"", substrate.ErrValidation, err)
	}
	return in, nil
}

// applyDeleteRequest tombstones a delete request's target through the ordinary
// soft-delete path, idempotent on replay: an already-gone target
// is a verified no-op. A request carrying `ifVersion` is held to it first: the
// target moved while the request waited, so the accept fails conflict rather
// than deleting a record nobody reviewed, the already-gone case included.
func (t *txn) applyDeleteRequest(edit *erow) error {
	target := referenceTargetOf(edit, propTarget)
	if target.ID == "" {
		return fmt.Errorf("%w: delete request %s has no target", substrate.ErrValidation, edit.ID)
	}
	var ifVersion *int64
	if v, ok := asInt64(edit.Props[propIfVersion]); ok {
		ifVersion = &v
	}
	id, err := t.lockCanonical(target)
	if err != nil {
		return err
	}
	row, err := t.loadRow(id, true)
	if err != nil {
		return err
	}
	if err := checkCAS(row, ifVersion); err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil {
		// Already gone: a verified no-op on replay. The delete is idempotent,
		// so no authz gate on a target that no longer exists to tombstone.
		return nil
	}
	// A delete tombstones the target record; the accept is bounded by the
	// accepting bundle actor's emit for THAT record's type.
	if err := t.authorizeRequestOp(opDelete, row.Kind); err != nil {
		return err
	}
	if _, err := t.softDeleteIf(id, ifVersion); err != nil {
		return err
	}
	return nil
}

// applyMergeRequest performs an accepted merge request: winner and loser come
// from the request's own `winner`/`loser` references and Merge's OWN guards
// re-run here, in the transition's transaction. A refused merge — already
// merged away, deleted, kind mismatch — fails the transition whole; the caller
// rolls back and annotates the request, exactly the applyDiff conflict pattern.
func (t *txn) applyMergeRequest(req *erow) error {
	winner := referenceTargetOf(req, "winner")
	loser := referenceTargetOf(req, "loser")
	if winner.ID == "" || loser.ID == "" {
		return fmt.Errorf("%w: merge request %s names no winner/loser", substrate.ErrValidation, req.ID)
	}
	if _, err := t.mergeRecord(winner, loser); err != nil {
		if errors.Is(err, substrate.ErrConflict) || errors.Is(err, substrate.ErrValidation) ||
			errors.Is(err, substrate.ErrNotFound) || errors.Is(err, substrate.ErrForbidden) {
			return &diffConflict{action: onEnterApplyMerge, edit: req.ref(), err: err}
		}
		return err
	}
	return nil
}

func (ds *dataset) Delete(ctx context.Context, actor substrate.Actor, typ, id string, in substrate.DeleteInput) (*substrate.Record, error) {
	return ds.deleteBounded(ctx, actor, typ, id, in, nil)
}

// deleteBounded is Delete with an optional effect ceiling.
func (ds *dataset) deleteBounded(ctx context.Context, actor substrate.Actor, typ, id string, in substrate.DeleteInput, ceiling *effectCeiling) (*substrate.Record, error) {
	ty, err := ds.resolveType(typ)
	if err != nil {
		return nil, err
	}
	if _, ok := ds.adminDoor(ctx, actor, typ); ok {
		if in.Purge || in.IfVersion != nil {
			return nil, fmt.Errorf("%w: a role is deleted without purge or ifVersion", substrate.ErrValidation)
		}
		return ds.deleteByAdmin(ctx, actor, ty, id)
	}
	// A schema record's delete removes the declaration through admission: the
	// closure must hold without it, and a type with live instances refuses
	// (schemawrite.go).
	if _, isVocabulary := vocabularyRecordKinds[ty.Identity]; isVocabulary {
		if err := refuseKeyOnDeclaration(ctx); err != nil {
			return nil, err
		}
		if err := ds.mayWrite(ctx, actor, ty, ceiling); err != nil {
			return nil, err
		}
		existing, err := ds.Get(ctx, ty.Identity, id)
		if err != nil {
			return nil, err
		}
		// A declaration leaves through admission, and the vocabulary keeps its
		// own rows; a purge would go around both.
		if in.Purge {
			return nil, fmt.Errorf("%w: purge does not apply to a %s record; delete it without purge",
				substrate.ErrValidation, ty.Identity)
		}
		return ds.deleteVocabularyRecord(ctx, actor, existing, in.IfVersion)
	}
	// As put does: a machinery record is stored under `~` (decision record
	// 0259), and a purge compares the id it was handed with the one it
	// tombstoned.
	return ds.deleteWith(ctx, actor, eref{Kind: ty.Identity, ID: vocabulary.LocalizeID(ty.Identity, id, ds.names()...)}, false, in.IfVersion, in.Purge, ceiling)
}

func (ds *dataset) deleteWith(ctx context.Context, actor substrate.Actor, ref eref, internal bool, ifVersion *int64, purge bool, ceiling *effectCeiling) (*substrate.Record, error) {
	input := keyedAddress{Kind: ref.Kind, ID: ref.ID, Input: substrate.DeleteInput{IfVersion: ifVersion, Purge: purge}}
	var erasing, copies []eref
	var kept []substrate.ErasureKept
	tombstoned := 0
	rec, err := ds.recordTx(ctx, actor, internal, idemDelete, input, func(t *txn) (*substrate.Record, error) {
		ceiling.stamp(t)
		// A permanent delete is one transaction, whole or refused
		// (erase.go purgeForErasure).
		if purge && !ds.svc.purgeKeepsHistory {
			e, done, err := t.purgeForErasure(ref, ifVersion)
			erasing, copies, tombstoned, kept = append(done.erased, done.copies...), done.copies, done.tombstoned, done.kept
			return e, err
		}
		e, err := t.softDeleteIf(ref, ifVersion)
		if err != nil || !purge {
			return e, err
		}
		// A former id resolves to the merge winner, and a purge cannot be
		// undone: purging through a loser's id would hard-delete the winner.
		// Refuse it as a put through a former id is refused, naming the
		// canonical id, and roll the tombstone back with it.
		if e.ID != ref.ID {
			return nil, fmt.Errorf("%w: %s is a former id of %s: purge the canonical id", substrate.ErrConflict, ref.ID, e.ID)
		}
		return e, t.purgeNow(eref{Kind: e.Kind, ID: e.ID}, e.Finalizers)
	})
	if err != nil || len(erasing) == 0 {
		return rec, err
	}
	// The erasure follows the commit in the same call (erase.go); what it
	// leaves, and a failure here, the history still names, and the pass
	// finishes it.
	if err := ds.compactionFault(erasureBetween); err != nil {
		return nil, err
	}
	report, err := ds.eraseNow(ctx, erasing, false, time.Time{}, nil)
	if err != nil {
		ds.svc.log.Warn("substrate: a permanent delete's erasure is left to the compaction pass",
			"repository", ds.info.ID, "kind", ref.Kind, "id", ref.ID, "error", err)
	}
	if rec != nil {
		if status, err := ds.erasureOf(ctx, eref{Kind: rec.Kind, ID: rec.ID}, false, report); err == nil {
			// What the delete purged with the record, so a caller knows
			// what went: the requests and merge records that named it, the
			// records merged into it.
			for _, r := range erasing {
				if r != (eref{Kind: rec.Kind, ID: rec.ID}) && !slices.Contains(copies, r) {
					status.Purged = append(status.Purged, vocabulary.RecordPath(r.Kind, r.ID))
				}
			}
			status.Tombstoned, status.Kept = tombstoned, kept
			rec.Erasure = status
		}
	}
	return rec, nil
}

// softDelete tombstones one record inside the caller's transaction — the
// delete path proper, for an internal teardown. It is softDeleteIf with no
// version precondition.
func (t *txn) softDelete(ref eref) (*substrate.Record, error) {
	return t.softDeleteIf(ref, nil)
}

// softDeleteIf is softDelete under an optional version precondition, checked
// against the canonical row under its lock: a former id resolves first, so the
// version compared is the record the tombstone lands on.
func (t *txn) softDeleteIf(ref eref, ifVersion *int64) (*substrate.Record, error) {
	// The shared registry-dependency lock before the record lock and the
	// kind resolution below, as a put takes it: a delete resolves its kind
	// inside the transaction, and it must not read a declaration a
	// vocabulary apply is replacing, nor hold a row that apply waits on while
	// queueing for the shared side.
	if err := t.lockRegistryDepShared(); err != nil {
		return nil, err
	}
	// A machinery record named with the repository's full name is the `~`
	// one, whichever path deletes it: a function's effect too.
	ref.ID = vocabulary.LocalizeID(ref.Kind, ref.ID, t.names()...)
	// A former id denotes its canonical record everywhere, including here, or
	// a delete through a merged-away id 404s while every read and patch of
	// the same id resolves. Lock, then resolve: the addressing must not race
	// a merge.
	ref, err := t.lockCanonical(ref)
	if err != nil {
		return nil, err
	}
	id := ref.ID
	row, err := t.loadRow(ref, true)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("%w: record %s", substrate.ErrNotFound, id)
	}
	ty, err := t.resolveType(row.Kind)
	if err != nil {
		return nil, err
	}
	if err := t.refuseInstalledPolicyWrite(ty.Identity, substrate.OpDelete); err != nil {
		return nil, err
	}
	if err := t.refuseOwnersSecret(ref); err != nil {
		return nil, err
	}
	// Revoking a token is a delete; the projection prune deletes internally.
	if !t.internal && systemKinds[ty.Identity] && ty.Identity != kindToken {
		return nil, fmt.Errorf("%w: %s records are managed by the substrate", substrate.ErrForbidden, ty.Identity)
	}
	// Revoking a token: a person revokes their own sign-ins; any other is
	// the one check's, which a hand passes by holding `admin` or by a rule
	// naming the kind, and which installed code passes only where its
	// declaration names it, which the loader refuses. An app's token revokes
	// itself at /oauth/revoke.
	if !t.internal && ty.Identity == kindToken && t.scoped {
		return nil, fmt.Errorf("%w: an app's token does not revoke a %s: it revokes itself at /oauth/revoke",
			substrate.ErrForbidden, ty.Identity)
	}
	if !t.internal && t.scoped && t.isBundleOwnerGated(ty) {
		return nil, fmt.Errorf("%w: an app's token does not delete a %s: connections are managed by a person",
			substrate.ErrForbidden, ty.Name)
	}
	if ty.Identity != kindToken || !t.ownToken(row) {
		held, err := t.authorizeRecordWrite(ty)
		if err != nil {
			return nil, err
		}
		if err := t.checkRecordRules(held, ref, row, nil); err != nil {
			return nil, err
		}
	}
	if err := t.guardThreadMarkOwner(ty.Identity, row, "delete"); err != nil {
		return nil, err
	}
	if err := t.guardDeviceOwner(ty.Identity, row, "delete"); err != nil {
		return nil, err
	}
	if err := t.guardAgentOverrideDelete(ty.Identity, row); err != nil {
		return nil, err
	}
	if err := t.guardMachineDelete(ty.Identity, row); err != nil {
		return nil, err
	}
	// Bundle lifecycle holds deletes too: read-only when uninstalled, frozen
	// config/accounts when disabled (engine/bundles.go); purge is internal.
	if err := t.checkBundleDelete(ty); err != nil {
		return nil, err
	}
	// Before the tombstone: it bumps the version, so a check after it would
	// compare against the write it was meant to guard. An already-deleted row
	// fails a stale version too, exactly as a replayed put under IfVersion does.
	if err := checkCAS(row, ifVersion); err != nil {
		return nil, err
	}
	if err := t.refuseSecretInUse(ref); err != nil {
		return nil, err
	}
	if row.DeletedAt == nil {
		if _, err := t.tombstone(ref, ""); err != nil {
			return nil, err
		}
		row.Version++
		row.DeletedAt = &t.now
		row.UpdatedAt = t.now
		if err := t.appendChange(t.actor, substrate.OpDelete, id, row.Kind, map[string]any{
			"finalizers": row.Finalizers,
		}); err != nil {
			return nil, err
		}
		if row.Kind == vocabulary.KindLLMAgentBridge {
			bridges, bid := t.ds.bridges, id
			t.afterCommit = append(t.afterCommit, func() { bridges.disconnect(bid) })
		}
		// A tombstoned trigger takes its bookkeeping with it: cursor, parked
		// failures and fire state. A restore re-initializes at its own moment.
		if row.Kind == typeTrigger {
			if err := t.dropTriggerBookkeeping(id); err != nil {
				return nil, err
			}
		}
		// An app whose last token is revoked is an approval that is gone: its
		// actor record is disabled, never deleted (decision 0270).
		if row.Kind == kindToken {
			if err := t.disableRevokedApp(row.Props); err != nil {
				return nil, err
			}
			if err := t.endTokensUnder(id); err != nil {
				return nil, err
			}
		}
		// Delete does not run through apply, so what a tombstone owes the
		// mapping graph runs here (mapping.go afterTombstone): the record's
		// offers go, and the subjects it was a source of recompute without it.
		if err := t.afterTombstone(ref); err != nil {
			return nil, err
		}
		if err := t.settleMachineRecords(row.Kind, nil, row); err != nil {
			return nil, err
		}
		// A deleted question, suggestion or approval no longer waits on
		// anybody (threadmarks.go).
		if err := t.syncWaitingOnPerson(row.Kind, row); err != nil {
			return nil, err
		}
	}
	return t.record(row, ty)
}

// purgeNow collects a record the delete just tombstoned (or found
// tombstoned), in the delete's transaction and the way gcPass does: what it
// owns through `onDelete: cascade` is tombstoned for the sweep, then the row
// and everything hanging off it go. Without it a put at the id restores the
// tombstone, subject and properties included, until the sweep runs, so a
// writer could not start a record over (#585, decision 0122). A finalizer is
// a hold somebody else has to release, so a held record refuses the purge
// and the caller's transaction rolls the tombstone back with it.
func (t *txn) purgeNow(ref eref, finalizers []string) error {
	if len(finalizers) > 0 {
		return fmt.Errorf("%w: record %s is held by finalizers %v; delete it without purge, wait for them to release, then purge",
			substrate.ErrConflict, ref.ID, finalizers)
	}
	if err := t.cascadeOwned(ref); err != nil {
		return err
	}
	if err := t.hardDelete(ref); err != nil {
		return err
	}
	return t.appendChange(t.actor, substrate.OpGC, ref.ID, ref.Kind,
		map[string]any{"reason": "purged"})
}

// --- shared helpers ---

func (t *txn) forbidSystemKind(ty *vocabulary.Kind, op substrate.Op) error {
	if t.internal || !systemKinds[ty.Identity] {
		return nil
	}
	return fmt.Errorf("%w: %s records are managed by the substrate, not the generic %s surface",
		substrate.ErrForbidden, ty.Identity, op)
}

// preRecordLocks takes the locks the global order (the contract:
// changelog < registry-dep < subject-type < record, the first taken by inTx)
// places BEFORE a write's own record lock:
//
//   - the SHARED registry-dependency lock, for EVERY kind (#321): the write's
//     properties and its refs rows both project from the declaration this
//     transaction resolved, and the barrier is what stops a vocabulary apply
//     reprojecting the index between them. put and patch take it at their own
//     entry, ahead of kind resolution; this is the door for putKind's one other
//     caller, the vocabulary projection. It also keeps an owner trigger write
//     from holding the trigger's record lock while a connector registration
//     holds the dep lock EXCLUSIVE and reaches for that same record through its
//     default-trigger installer;
//   - the subject-type lock for a mapping-SOURCE write, one per mapping the
//     kind carries and in ascending key order, matching the effect
//     lock plan so a source write and an effect list never
//     order subject|<type> and the source's record lock in opposite ways.
//
// Both are reentrant, so the per-site re-acquisitions — apply's trigger
// admission (validateTriggerRow under the same shared lock), matchOrLink's
// subject serialize — are free. A recompute's own internal writes skip it:
// they run inside a write that already ordered these locks, and recompute
// never writes a trigger or first-resolves a subject.
func (t *txn) preRecordLocks(ty *vocabulary.Kind) error {
	if t.recomputing {
		return nil
	}
	if err := t.lockRegistryDepShared(); err != nil {
		return err
	}
	// One key per mapping the kind carries (record 49), taken in the same
	// ascending order the effect lock plan takes them in.
	var keys []string
	for _, m := range t.declarations().MappingsFrom(ty.Identity) {
		keys = append(keys, "subject|"+m.To)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := t.lockKey(key); err != nil {
			return err
		}
	}
	return nil
}

func checkCAS(existing *erow, ifVersion *int64) error {
	if ifVersion == nil {
		return nil
	}
	var have int64
	if existing != nil {
		have = existing.Version
	}
	if have != *ifVersion {
		// Typed, not a bare wrapped sentinel: an effect that declared
		// `onConflict: yield` needs to tell a LOST RACE from every other
		// conflict, and the type is what carries that (effects.go).
		return &substrate.VersionConflictError{Want: *ifVersion, Have: have}
	}
	return nil
}

func mergeFinalizers(cur, add, remove []string) []string {
	set := map[string]bool{}
	for _, f := range cur {
		set[f] = true
	}
	for _, f := range add {
		set[f] = true
	}
	for _, f := range remove {
		delete(set, f)
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func jsonEqual(a, b any) bool {
	ra, err1 := json.Marshal(a)
	rb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return bytes.Equal(ra, rb)
}

// named reports whether a write MENTIONED a property, which is not the same as
// carrying a value for it: a null names the property and deletes it, and a
// guard about changing something has to fire on both.
func named(props map[string]any, name string) bool {
	_, ok := props[name]
	return ok
}
