package engine

import (
	"errors"
	"fmt"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The effect vocabulary: a function body returns a list of effect values and
// the host applies them through the ordinary write path, transactionally with
// the cursor CAS. All seven Dataset mutations are reachable — put, patch,
// delete, merge, split — every one held to the manifest's
// `permissions.writes` allowlist, merge/split additionally to its
// `permissions.mutations` grant. Two contract rules live here: `ifAbsent`
// makes a put create-only (a minting function never resets state owned by
// later stages), and a put or patch addressed to a FORMER id resolves onto
// the canonical winner instead of parking (the deterministic-id trap after a
// merge). There is no `offer` write-kind on a patch effect: the key is
// refused at decode naming the removal, and a bundle contributes by shipping
// its own source type + recordmapping.
// Nothing here can crash the dispatcher — every error is a delivery error
// the caller retries and parks.

// effect is one decoded effect value.
type effect struct {
	Action string
	Type   string // full identity, already checked against emit
	ID     string
	// IfAbsent makes a put create-only: a live row is a no-op, and a
	// tombstone counts as absent, so the put restores it.
	IfAbsent bool
	// IfVersion, when set, is an optimistic-concurrency precondition on a put,
	// a patch or a delete: the write applies only if the addressed record's stored version
	// equals it, else the whole delivery fails ErrConflict. It is the safe
	// read-then-conditional-write primitive — read a version through a host
	// read, stage the write guarded by it. A non-existent record reads as
	// version 0.
	IfVersion *int64
	// OnConflict is what a LOST IfVersion race means. Empty or
	// conflictPark is the default — the delivery fails ErrConflict and parks,
	// which is what a writer that expected to win wants. conflictYield says
	// the race is an ordinary outcome: the whole delivery rolls back, writes
	// nothing and settles as a SKIP, the way a false `when` guard does. It is
	// meaningless without IfVersion and refused there (decision 0093).
	OnConflict string
	Properties map[string]any
	// Loser rides a merge (ID is the winner); MergeID rides a split.
	Loser   string
	MergeID string
	// by is the function whose body returned this effect: the root, or a
	// callee whose effects joined the root's delivery. The policy door
	// matches it and reads its confirmation floor.
	by *vocabulary.Function
	// hold is set when the policy door held this effect (holdEffects):
	// applyEffect writes the recordpatchrequest in its place.
	hold *gatedWrite
}

// held reports whether the door held this effect as a request, read after
// the apply: a create-only put over a live target was held and wrote none.
func (ef effect) held() bool { return ef.hold != nil && ef.hold.requestID != "" }

const (
	effectPut    = "put"
	effectPatch  = "patch"
	effectDelete = "delete"
	effectMerge  = "merge"
	effectSplit  = "split"
)

// The `onConflict` policy values a guarded put or patch may carry.
const (
	conflictPark  = "park"  // the default: a lost CAS parks the delivery
	conflictYield = "yield" // a lost CAS is a skip: nothing writes, nothing parks
)

// effectKeys is the per-action closed key set. patch still RECOGNIZES
// "offer" — solely so the decode error can name its removal instead of
// reporting an anonymous unknown key.
var effectKeys = map[string]map[string]bool{
	effectPut:    {"action": true, "kind": true, "id": true, "ifAbsent": true, "ifVersion": true, "onConflict": true, "properties": true},
	effectPatch:  {"action": true, "kind": true, "id": true, "properties": true, "offer": true, "ifVersion": true, "onConflict": true},
	effectDelete: {"action": true, "kind": true, "id": true, "ifVersion": true, "onConflict": true},
	effectMerge:  {"action": true, "kind": true, "id": true, "loser": true},
	effectSplit:  {"action": true, "kind": true, "merge": true},
}

// decodeEffects decodes one run's returned values, holding every effect to
// the capability envelope.
func (ds *dataset) decodeEffects(fn *vocabulary.Function, values []any) ([]effect, error) {
	effects := make([]effect, 0, len(values))
	for i, v := range values {
		ef, err := ds.decodeEffect(fn, v)
		if err != nil {
			return nil, fmt.Errorf("effect[%d]: %w", i, err)
		}
		effects = append(effects, ef)
	}
	return effects, nil
}

// decodeEffect turns one returned value into an effect, enforcing the emit
// allowlist and the mutations grant. The id is required on every action but
// split (whose address is the merge record): functions are writers, and
// writers control the ids of what they write — that is what makes replays
// and retries idempotent by construction.
func (ds *dataset) decodeEffect(fn *vocabulary.Function, v any) (effect, error) {
	ef := effect{by: fn}
	m, ok := v.(map[string]any)
	if !ok {
		return ef, fmt.Errorf("an effect is a map, got %T", v)
	}
	ef.Action, _ = m["action"].(string)
	allowed, known := effectKeys[ef.Action]
	if !known {
		return ef, fmt.Errorf("action %q is not put, patch, delete, merge or split", ef.Action)
	}
	for k := range m {
		if !allowed[k] {
			return ef, fmt.Errorf("%s: unknown key %q", ef.Action, k)
		}
	}
	name, _ := m["kind"].(string)
	if name == "" {
		return ef, fmt.Errorf("kind is required")
	}
	ty, err := ds.resolveType(name)
	if err != nil {
		return ef, err
	}
	ef.Type = ty.Identity
	// Ahead of the grant, which may name the policy kind or a glob over core:
	// a policy installed code could write is a gate it could open (policy.go).
	if ef.Type == vocabulary.KindRecordPatchPolicy {
		return ef, fmt.Errorf("%s is the owner's hand alone — installed code never writes the door's own rules", ef.Type)
	}
	if !emitAllows(fn, ef.Type) {
		return ef, fmt.Errorf("%s is not in %s's emit allowlist", ef.Type, fn.Identity())
	}
	ef.ID, _ = m["id"].(string)
	if ef.ID == "" && ef.Action != effectSplit {
		return ef, fmt.Errorf("id is required — the function composes the ids of what it writes")
	}
	if props, ok := m["properties"]; ok {
		pm, ok := props.(map[string]any)
		if !ok {
			return ef, fmt.Errorf("properties is a map, got %T", props)
		}
		ef.Properties = pm
	}
	switch ef.Action {
	case effectPut:
		if raw, has := m["ifAbsent"]; has {
			b, isBool := raw.(bool)
			if !isBool {
				// A typo here must not silently become a destructive upsert.
				return ef, fmt.Errorf("put: ifAbsent is a boolean, got %T", raw)
			}
			ef.IfAbsent = b
		}
		if err := decodeIfVersion(m, &ef); err != nil {
			return ef, err
		}
		if err := decodeOnConflict(m, &ef); err != nil {
			return ef, err
		}
		if ef.IfAbsent && ef.IfVersion != nil {
			// ifAbsent short-circuits ahead of the version check (an existing
			// row is a no-op regardless of ifVersion), so the two together
			// silently drop the precondition — refuse the ambiguous combination
			// rather than let ifAbsent quietly win.
			return ef, fmt.Errorf("put: ifAbsent and ifVersion cannot combine — ifAbsent makes an existing row a no-op before the version check; pick one")
		}
	case effectPatch:
		if err := decodeIfVersion(m, &ef); err != nil {
			return ef, err
		}
		if err := decodeOnConflict(m, &ef); err != nil {
			return ef, err
		}
		if _, has := m["offer"]; has {
			// Ticket 002: the offer write-kind left the v1
			// contract. Refused whatever the value — a silent drop would turn
			// an intended contribution into a pinning direct write.
			return ef, fmt.Errorf("patch: offer was removed in v1; contribute via a source type + recordmapping")
		}
	case effectDelete:
		if err := decodeIfVersion(m, &ef); err != nil {
			return ef, err
		}
		if err := decodeOnConflict(m, &ef); err != nil {
			return ef, err
		}
	case effectMerge:
		if !fn.Caps.AllowsMutation(vocabulary.MutationMerge) {
			return ef, fmt.Errorf("merge needs the permissions.mutations grant %s lacks", fn.Identity())
		}
		ef.Loser, _ = m["loser"].(string)
		if ef.Loser == "" {
			return ef, fmt.Errorf("merge: loser is required (id is the winner)")
		}
	case effectSplit:
		if !fn.Caps.AllowsMutation(vocabulary.MutationSplit) {
			return ef, fmt.Errorf("split needs the permissions.mutations grant %s lacks", fn.Identity())
		}
		ef.MergeID, _ = m["merge"].(string)
		if ef.MergeID == "" {
			return ef, fmt.Errorf("split: merge is required — the merge record's id")
		}
	}
	return ef, nil
}

// decodeIfVersion reads the optional optimistic-concurrency precondition off a
// put, patch or delete effect. It must be an integer version — a stale one fails the
// whole delivery as a conflict, so a mistyped value must never silently drop
// the precondition and let the write clobber a newer edit.
func decodeIfVersion(m map[string]any, ef *effect) error {
	raw, has := m["ifVersion"]
	if !has {
		return nil
	}
	n, ok := asInt64(raw)
	if !ok {
		return fmt.Errorf("%s: ifVersion is an integer version, got %T", ef.Action, raw)
	}
	ef.IfVersion = &n
	return nil
}

// decodeOnConflict reads the optional lost-race policy off a put, patch or
// delete effect. It is refused without an `ifVersion` — there is no race to lose
// without a precondition, so the key would read as a promise the engine does
// not keep — and an unknown value is refused rather than defaulted, because
// quietly reading a plausible-but-wrong word as park would turn a body's
// declared tolerance into a parked delivery every scheduled pass.
func decodeOnConflict(m map[string]any, ef *effect) error {
	raw, has := m["onConflict"]
	if !has {
		return nil
	}
	s, ok := raw.(string)
	if !ok {
		return fmt.Errorf("%s: onConflict is a string, got %T", ef.Action, raw)
	}
	switch s {
	case conflictPark, conflictYield:
	default:
		return fmt.Errorf("%s: onConflict is %q or %q, got %q", ef.Action, conflictPark, conflictYield, s)
	}
	if ef.IfVersion == nil {
		return fmt.Errorf("%s: onConflict needs ifVersion — without a precondition there is no race to lose", ef.Action)
	}
	ef.OnConflict = s
	return nil
}

func emitAllows(fn *vocabulary.Function, ident string) bool {
	for _, t := range fn.Caps.Emit {
		if vocabulary.GrantMatches(t, ident) {
			return true
		}
	}
	return false
}

// lockEffectTargets takes the advisory locks an accumulated effect list needs
// BEFORE any effect applies, in ONE global order (the contract:
// registry-dep < subject-type < record). Two lock families live here:
//
//   - SUBJECT-TYPE locks. A put or patch effect on a mapping-SOURCE type
//     resolves or mints its subject under `subject|<targetKind>` (mapping.go).
//     Taken here — before any record lock, matching the ordinary source write
//     (write.go preRecordLocks) — it closes the effect-prelock ↔ mapping
//     recompute cycle: a patch to x that also puts source s
//     can no longer hold record|x while a concurrent mapping write holds
//     subject|<type> and reaches for x.
//
//   - RECORD locks, one per statically addressed record — effect ids, merge
//     losers, and every mapping source a written reference hops through; a
//     record a reference only points at takes none — UNIONED with each
//     address's canonical target. A former id `a`→`x` in the list would
//     otherwise lock only `a` here and discover `x` when the effect applies,
//     so two lists naming a former id and its canonical id in opposite
//     positions can still deadlock the caller-wide transaction (review-final
//     #5; Postgres aborts one, and the direct call API has no retry to absorb
//     it). Resolving the trail now — an unlocked read, re-checked under the
//     lock as each effect applies — and locking raw+canonical together in one
//     ascending pass removes that hop.
//
// Advisory xact locks stack within one transaction, so every re-lock the
// individual effects take later (lockCanonical, matchOrLink, apply's trigger
// admission) is free. Trails that MOVE after this resolve — a merge landing
// mid-delivery, a split record's endpoints — stay the documented lockCanonical
// caveat.
func (t *txn) lockEffectTargets(effects []effect) error {
	// The shared registry-dependency lock FIRST, ahead of every subject and
	// record lock this plan takes (the order is registry-dep < subject-type <
	// record). The effects' own puts and patches take it too, but only after
	// this plan has locked rows; a vocabulary apply holding the exclusive side
	// while waiting on one of those rows would then deadlock against the
	// effect waiting for the shared side. Taking it here also pins the
	// registry the plan is derived from to the one the effects apply against.
	if err := t.lockRegistryDepShared(); err != nil {
		return err
	}
	reg := t.declarations()
	subjects := map[string]bool{}
	ids := map[string]eref{}
	note := func(ref eref) {
		if ref.ID != "" && ref.Kind != "" {
			ids[ref.key()] = ref
		}
	}
	for _, ef := range effects {
		note(eref{Kind: ef.Type, ID: ef.ID})
		note(eref{Kind: ef.Type, ID: ef.Loser})
		// Every mapping SOURCE the effect's own reference values take the
		// subject hop through (references.go subjectHop). Any other referent is
		// only pointed at, and writing the value takes no lock of it. A source
		// the recompute of a mapping hops through later is not planned: what
		// orders two such writers is the changelog lock inTx takes first.
		for _, ref := range effectHopTargets(reg, ef) {
			note(ref.source)
			// The hop resolves the source's subject under subject|<to>.
			// Planning the key here, ahead of every record lock, is what keeps
			// one order: without it this list could hold a record lock and
			// then reach for a subject lock a concurrent source write already
			// holds while reaching for that same record.
			for _, m := range ref.mappings {
				subjects["subject|"+m.To] = true
			}
		}
		for _, m := range reg.MappingsFrom(ef.Type) {
			subjects["subject|"+m.To] = true
		}
	}
	// Fold every raw address's canonical target into the set — resolved
	// under no lock here, re-checked under the lock when each effect applies.
	refs := make([]eref, 0, len(ids))
	for _, key := range sortedKeys(ids) {
		refs = append(refs, ids[key])
	}
	canonical, err := t.canonicalOfAll(refs)
	if err != nil {
		return err
	}
	for i, canon := range canonical {
		t.reads.noteFormer(canon, "")
		if canon != refs[i] {
			t.reads.noteFormer(refs[i], canon.ID)
		}
		note(canon)
	}
	keys := make([]string, 0, len(subjects)+len(ids))
	keys = append(keys, sortedKeys(subjects)...)
	refs = refs[:0]
	for _, key := range sortedKeys(ids) {
		keys, refs = append(keys, recordLockKey(ids[key])), append(refs, ids[key])
	}
	if err := t.lockKeys(keys); err != nil {
		return err
	}
	if t.reads == nil {
		return nil
	}
	return t.readTargets(refs)
}

// applyEffects is the WRITE HALF of every effect commit, in the one order it
// is allowed to happen in: arm the emit ceiling, take every lock the whole
// list needs, then apply each effect in list order. Six callers share it —
// the record delivery, the fire, each page of a paged drain, the agent loop's
// tool batch, a direct call, and the provider suites' stepper (steptest.go) —
// so the seam a test drives cannot drift from what production does.
//
// What varies stays with the caller, because it is not part of this order:
// the causal seq (t.causedBy), the change sink, the resume cursor and the
// delivery's settlement. Each of those is set on the transaction before or
// after this call.
func (t *txn) applyEffects(emit []string, effects []effect) error {
	t.setEffectEmit(emit)
	t.applied = append(t.applied, effects)
	if t.seqLocked {
		t.reads = newEffectReads()
		defer t.forgetReads()
	}
	if err := t.lockEffectTargets(effects); err != nil {
		return err
	}
	defer func() { t.effectBy = nil }()
	for _, ef := range effects {
		t.effectBy = ef.by
		if err := t.applyEffect(ef); err != nil {
			return yieldedConflict(ef, err)
		}
	}
	return nil
}

// yieldedConflict re-labels the one error an effect declared it can lose: a
// CAS mismatch under `onConflict: yield`. Only a VersionConflictError
// qualifies, so a former-id conflict or a failed accept underneath the same
// write still parks — a body tolerates losing ITS race, not every refusal the
// write path can raise. The delivery paths read errConflictYield and settle
// the delivery as a skip (functions.go).
func yieldedConflict(ef effect, err error) error {
	if ef.OnConflict != conflictYield {
		return err
	}
	var cas *substrate.VersionConflictError
	if !errors.As(err, &cas) {
		return err
	}
	return fmt.Errorf("%w: %s %s/%s: ifVersion %d, stored %d",
		errConflictYield, ef.Action, ef.Type, ef.ID, cas.Want, cas.Have)
}

// applyEffect routes one effect through the ordinary write path inside the
// dispatcher's transaction: no-op suppression, the manager ledger,
// transitions (a patch naming a state value) and validation all apply
// untouched. The target's type is verified — a lying effect rolls the whole
// delivery back.
func (t *txn) applyEffect(ef effect) error {
	if ef.hold != nil {
		// The policy door held it: the request lands in its place, and the
		// target is untouched until the request is accepted.
		_, err := t.putGatedRequest(ef.hold)
		return err
	}
	switch ef.Action {
	case effectPut:
		// A put addressed to a former id resolves onto the canonical winner: a
		// function's deterministic ids must survive a merge, so a delivery at
		// the loser's id lands on the winner instead of being refused as a
		// former id. An id is stable while its record exists; after a purge
		// it is free again, and a put there creates a fresh record.
		// The per-record advisory lock is taken BEFORE the trail resolves and
		// the resolution re-checked under it (lockCanonical), so a concurrent
		// merge can never slip between resolve and apply and get its loser
		// resurrected by this write.
		ref, err := t.lockCanonical(eref{Kind: ef.Type, ID: ef.ID})
		if err != nil {
			return err
		}
		if ef.IfAbsent {
			// Under the advisory lock this check-then-act is atomic: two
			// concurrent minters of one absent id serialize here, and the
			// second sees the first's row.
			row, err := t.loadRow(ref, false)
			if err != nil {
				return err
			}
			if row != nil && row.DeletedAt == nil {
				// Create-only: the record is live, so the mint is a no-op,
				// and re-mention and replay never reset state owned by later
				// stages. A TOMBSTONE counts as absent: the put restores it,
				// so the patch every provider sends after its mint lands on a
				// live row instead of being refused (#633).
				return nil
			}
		}
		sp, err := t.putSpecOf(substrate.PutInput{
			Kind: ef.Type, ID: ref.ID, Properties: ef.Properties, IfVersion: ef.IfVersion,
		})
		if err != nil {
			return err
		}
		_, err = t.write(sp)
		return err
	case effectPatch:
		// patchSpec locks and canonicalizes former ids itself.
		sp, err := t.patchSpec(eref{Kind: ef.Type, ID: ef.ID}, substrate.PatchInput{Properties: ef.Properties, IfVersion: ef.IfVersion})
		if err != nil {
			return err
		}
		_, err = t.write(sp)
		return err
	case effectDelete:
		_, err := t.softDeleteIf(eref{Kind: ef.Type, ID: ef.ID}, ef.IfVersion)
		return err
	case effectMerge:
		winner := eref{Kind: ef.Type, ID: ef.ID}
		row, err := t.loadRow(winner, false)
		if err != nil {
			return err
		}
		if row == nil {
			return fmt.Errorf("%w: merge winner %s", substrate.ErrNotFound, ef.ID)
		}
		_, err = t.mergeRecord(winner, eref{Kind: ef.Type, ID: ef.Loser})
		return err
	case effectSplit:
		// The effect's `type` names the merged records' type; verify it against
		// the merge record's own `winner` reference before splitting.
		rec, err := t.loadRow(eref{Kind: kindRecordMerge, ID: ef.MergeID}, false)
		if err != nil {
			return err
		}
		winner := referenceTargetOf(rec, "winner")
		if winner.ID != "" && winner.Kind != ef.Type {
			return fmt.Errorf("%w: %s merged a %s, not the %s the effect names",
				substrate.ErrValidation, ef.MergeID, winner.Kind, ef.Type)
		}
		_, err = t.split(ef.MergeID)
		return err
	default:
		return fmt.Errorf("%w: effect action %q", substrate.ErrValidation, ef.Action)
	}
}

// hopTarget is a mapping source a written reference names where its
// declaration pins the subject, and the mappings the hop may resolve it by.
type hopTarget struct {
	source   eref
	mappings []*vocabulary.Mapping
}

// effectHopTargets lists the mapping sources an effect's own property values
// take the subject hop through, so the pre-lock pass can take the locks the
// hop takes (mapping.go subjectOf) in the one global order. It reads the
// AUTHORED value against the declaration (coercion runs at the write), and
// leaves what it cannot type to the effect's own apply, which refuses it.
//
// A referent the declaration admits as it stands is not among them. A list of
// references is written whole for every item added to it, so a lock for each
// of its referents made one more item on a list of 23,000 cost 23,000 locks
// and held every one of those records against every other writer.
func effectHopTargets(reg *vocabulary.Registry, ef effect) []hopTarget {
	ty, ok := reg.ByIdentity(ef.Type)
	if !ok || len(ef.Properties) == 0 {
		return nil
	}
	var out []hopTarget
	for _, name := range sortedKeys(ef.Properties) {
		p, declared := ty.Prop(name)
		if !declared || p.Datatype != vocabulary.DatatypeReference {
			continue
		}
		values, isList := ef.Properties[name].([]any)
		if !isList {
			values = []any{ef.Properties[name]}
		}
		for _, v := range values {
			// A bare id is completed by the pin, so it never hops.
			kind, id, isPath := vocabulary.SplitRecordPath(referencePathOf(v))
			if !isPath {
				continue
			}
			rt, known := reg.ByIdentity(kind)
			if !known || referenceAdmits(reg, p, rt) {
				continue
			}
			if hops := hopMappings(reg, p, rt); len(hops) > 0 {
				out = append(out, hopTarget{source: eref{Kind: rt.Identity, ID: id}, mappings: hops})
			}
		}
	}
	return out
}
