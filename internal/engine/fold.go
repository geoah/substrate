package engine

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// THE FOLD.
//
// The changelog is the truth and the records table is a fold of it. This file is
// that fold, and but for the writes named below it is the ONLY way anything in
// the engine writes the folded tables: `foldOne` applies one effect,
// `foldEntry` applies a whole changelog entry's worth of them, and every write
// path reaches the tables through `txn.fold`, which applies the effect AND
// records it so the entry the write appends carries exactly what it did.
//
// That is what makes the payload replayable. A v0 entry named the properties
// that moved and nothing else, so a rebuild could learn WHAT changed and never
// WHAT IT BECAME; an entry now carries the delta WITH ITS VALUES, and
// `repository rebuild` clears the fold and drives the same `foldOne` from the
// changelog. There is no second implementation of "what a change does to the records
// table" to drift from this one.
//
// The fold is deliberately SCHEMA-FREE about data: every decision the schema
// makes — coercion, defaults, display templates, mapping, sealing — happened
// at write time and its RESULT is in the delta. The registry is consulted for
// exactly one thing, the weighted search bands, because `fts` is an INDEX over
// the folded row rather than part of it (foldFTS).
//
// THE WRITES OUTSIDE THE FOLD PATH are derived storage, which no entry carries
// and a rebuild derives again from the rows it replayed: `fts`, the
// `orphaned_at` and `ambiguous_at` marks on `records` (orphans.go,
// ambiguous.go; rebuild.go rederiveOffers derives them again beside
// `property_offers`), the refs projection (refs.go, derived again by
// foldRecordOp) and the observed index (observedindex.go and
// observedsettle.go: points derived again by foldRecordOp, rollups and latest
// rows by rederiveObservedAll). One more carries state of its own: the trigger scan position
// (functions.go advanceCursor), which acknowledges no delivery, so a restore
// may lose it. Merge and split rewrite the side stores with set-shaped
// statements, a merge's former-id flattening (rows.go moveFormerIDs) among
// them, and record a resync effect that restates the rows they leave, so a
// rebuild lands the flat trail the live fold holds
// (TestARecordMergedTwiceRebuildsAFlatTrail). foldpath_internal_test.go lists
// every function that writes a fold table with the reason it may, and fails
// on one it does not list.
//
// `fts` is the subtle one. Every column of `records` but it and the two marks
// is a function of the changelog alone, so a replay reproduces it from the
// entries. The bands are a function of the folded row AND the kind's
// declaration in force, and a replay reads the declarations it ends under, so
// a kind edit that changes what its records index (a property's `fts` flag,
// its datatype family, its position, the kind dropped) leaves the live rows
// indexed under a declaration the replay never sees. rederiveFTS closes that
// gap: the background pass (reprojection.go) re-derives `fts` for the rows of
// such a kind that carry a moved property, after the commit of the vocabulary
// apply or the boot upgrade that requested it and under the registry that
// commit published, and moves nothing else: no `version`, no `updated_at`, no
// changelog entry, because the record did not change, only the index over it
// did. The boot upgrade's declaration rows re-derive in its own transaction
// (reprojectFTS), and the open-time reindex (searchindex.go) writes through
// the same rederiveFTS when the binary's indexing rules change.

// foldKind names one kind of effect. The values are wire values: they land in
// the changelog's payload and a rebuild reads them back.
type foldKind string

const (
	// foldRecord applies a record delta — the create/update half of the fold.
	foldRecord foldKind = "record"
	// foldTombstone soft-deletes a record (delete, gc, the merge loser).
	foldTombstone foldKind = "tombstone"
	// foldPurge hard-deletes a record and everything hanging off it (gc).
	foldPurge foldKind = "purge"

	foldAnnotation foldKind = "annotation"
	foldFormerID   foldKind = "former"
	// foldMark states one property's whole mark (decision 0284), and
	// foldUnmark drops it: a deleted property, or a link a mapping fills,
	// carries none.
	foldMark   foldKind = "mark"
	foldUnmark foldKind = "unmark"

	// foldResync re-states every side-store row hanging off a named set of
	// records: merge's and split's effect, the one snapshot among the deltas
	// (see "the resync effect" below).
	foldResync foldKind = "resync"

	// The delivery ledger's effects (delivery.go): a trigger's bookkeeping,
	// folded into the four delivery tables. Ref and ID name the trigger.
	//
	// foldCursor sets a record trigger's acknowledged cursor (Seq).
	foldCursor foldKind = "cursor"
	// foldSchedule sets a schedule trigger's last fired occurrence (At).
	foldSchedule foldKind = "schedule"
	// foldPark writes a parked failure, whole, keyed by its id (Failure).
	foldPark foldKind = "park"
	// foldUnpark retires a parked failure by its id (Failure.ID).
	foldUnpark foldKind = "unpark"
	// foldPage writes a paged drain's resume row by its chain (Page). The
	// cursor rides the entry whole only on a park's checkpoint and on entries
	// written before decision 0141; a middle page names it by hash.
	foldPage foldKind = "page"
	// foldUnpage drops a paged drain's resume row (Page.Chain).
	foldUnpage foldKind = "unpage"
	// foldForget drops every delivery row a trigger owns: its cursor, fire
	// state, parked failures and resume rows. A tombstoned trigger's.
	foldForget foldKind = "forget"

	// The two state entries (compact.go): what a compaction writes in place
	// of a record's entries up to one of them, and the one effect besides
	// resync that carries rows rather than a delta.
	//
	// foldState stands for a record's own rows as they stood at the effect:
	// its records row, version and times included, its annotations and its
	// property marks (State).
	foldState foldKind = "state"
	// foldLedger stands for a trigger's delivery rows as they stood at the
	// effect: its cursor, fire state, parked failures and resume rows
	// (Ledger).
	foldLedger foldKind = "ledger"
	// foldErase records that a record's history up to a line is to be
	// erased (erase.go, decision 0304): Ref and ID name it, Seq the line, Live
	// whether its current state stays. It carries no value, and the erasure
	// that does it takes it off its line.
	foldErase foldKind = "erase"
)

// rowDelta is one record's change as VALUES: what its columns became, against
// what they were. Properties travel as a set/delete pair because a record's
// property map is the big one; the small columns travel whole, because a delta
// of a five-key states map costs more to describe than to carry.
//
// The delta is derived mechanically (diffRow) from the row the write path
// loaded and the row it produced, so `applyTo(before) == after` holds by
// construction — the fold cannot reconstruct something the writer did not
// mean.
type rowDelta struct {
	// Created marks the entry that brought the record into being, Restored the
	// one that lifted a tombstone, Force an upsert that must touch the row even
	// when no column moved (its change was an annotation).
	Created  bool `json:"created,omitempty"`
	Restored bool `json:"restored,omitempty"`
	Force    bool `json:"force,omitempty"`

	Set map[string]any `json:"set,omitempty"`
	Del []string       `json:"del,omitempty"`

	Title *string `json:"title,omitempty"`
	// The three capability-backed time columns. A pointer to the empty string
	// is the cleared form — JSON has one null and it already means "absent".
	At     *string `json:"at,omitempty"`
	EndsAt *string `json:"endsAt,omitempty"`
	DueAt  *string `json:"dueAt,omitempty"`

	// The two whole-column maps are POINTERS, like the slice beside them, so
	// that `omitempty` cannot erase a clear: a bare map that emptied encodes as
	// nothing at all, and the fold reads an absent key as "unchanged", so the
	// last label of a record would come back on every rebuild. A pointer to the
	// empty map encodes as `{}`, which is the cleared form; an absent key stays
	// "unchanged".
	States     *map[string]string `json:"states,omitempty"`
	Labels     *map[string]any    `json:"labels,omitempty"`
	Finalizers *[]string          `json:"finalizers,omitempty"`

	// KindVersion is the effective version of the kind declaration the writer
	// validated the row against (its own pin, else its package's), carried
	// when the write moved it. Only `apply` sets it: merge and split rewrite a
	// row without validating a property, so they carry the stamp each row
	// already holds. It is a VALUE like every other field here: the fold
	// restores it and never asks the registry, so a rebuild stamps each row
	// with the version that wrote it, not the version it holds today. An
	// absent key is "unchanged", and 0 is never written, so history older than
	// the stamp folds to the column's default of 0 (decision 0060).
	KindVersion foldVersion `json:"kindVersion,omitempty"`
}

// foldVersion is the delta's spelling of a version stamp: an int64 that
// decodes from ANY JSON number lexeme. It is the one typed number in the fold
// payload, and the payload has two spellings of a number: Postgres prints
// `18`, and the segment file canonicalizes the same value to `1.8E1`
// (changelogfile.canonicalNumber), which encoding/json refuses for a bare
// int64. The replay reads the file, so the fold reads the lexeme the way every
// integer property is read (asInt, decision 0012): a whole number within the
// safe-integer bound, and a fraction is refused rather than rounded. A version
// is at least 1 (vocabulary parseVersion), so a value below 1 is refused too:
// nothing writes one, and folding it would spell "absent" as a stamp. `null`
// reads as absent, as every other delta field reads it.
type foldVersion int64

func (v *foldVersion) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) == 0 || b[0] == '"' {
		return fmt.Errorf("kindVersion %s is not a number", b)
	}
	n, err := asInt(json.Number(b))
	if err != nil {
		return fmt.Errorf("kindVersion %s: %w", b, err)
	}
	if n < 1 {
		return fmt.Errorf("kindVersion %d: a version is at least 1", n)
	}
	*v = foldVersion(n)
	return nil
}

// foldOp is one effect: a fold kind, the record REFERENCE it lands on, and
// the fields that fold kind reads. It is a union on purpose — the changelog carries these by the
// thousand, and `omitempty` on a flat struct is the cheapest honest encoding.
type foldOp struct {
	Kind foldKind `json:"kind"`
	Ref  string   `json:"ref,omitempty"`
	ID   string   `json:"id,omitempty"`

	// Version is the version the record reached when the effect was applied,
	// on a record or tombstone effect (a purge leaves no row). The live
	// fold stamps it after applying; a replay ignores it, since the fold
	// produces the same number by construction (version is a count of these
	// effects). It exists for the public change event (decision 0061), which
	// names each affected record with its version and is projected from the
	// stored effects at read. Absent on every effect written before it. It is
	// a json.Number, not an int64, because the segment file's canonical JSON
	// spells the integer 1 as `1E0`, which a typed integer field refuses to
	// decode: the effect must read back from the file as well as the table.
	Version json.Number `json:"version,omitempty"`

	Delta *rowDelta `json:"delta,omitempty"`

	// Finalizer is the hold a tombstone adds as it lands (merge's).
	Finalizer string `json:"finalizer,omitempty"`

	// Key/Value carry an annotation. Value is a POINTER because an annotation
	// may legitimately be `false`, `0` or `""`: an absent value has to mean the
	// deletion and nothing else, and `omitempty` on a bare `any` would swallow
	// those three into it.
	Key   string `json:"key,omitempty"`
	Value *any   `json:"value,omitempty"`

	// Property and the four after it carry a mark; an unmark names the
	// property alone (decision 0284). SetBy and OnBehalfOf are actor record
	// ids, DerivedFrom record paths ("<kind>/<id>").
	Property    string   `json:"property,omitempty"`
	Pinned      bool     `json:"pinned,omitempty"`
	SetBy       string   `json:"setBy,omitempty"`
	OnBehalfOf  string   `json:"onBehalfOf,omitempty"`
	DerivedFrom []string `json:"derivedFrom,omitempty"`
	// SetAt is when the value was set, where it is not the transaction's
	// clock: a pin, a rename and a kind move keep the time the value was
	// set, and a mark whose sources moved keeps it too.
	SetAt *time.Time `json:"setAt,omitempty"`

	FormerID string `json:"formerId,omitempty"`

	// Scope and Rows carry a resync: the records whose side-store rows the
	// effect re-states wholly, and the rows they hold once it has.
	Scope []foldRef `json:"scope,omitempty"`
	Rows  *foldRows `json:"rows,omitempty"`

	// Seq and At carry a cursor or schedule position. Pointers, because seq 0
	// (a replay from the start) is a position a replay may not drop.
	Seq *foldInt   `json:"seq,omitempty"`
	At  *time.Time `json:"at,omitempty"`
	// Failure carries a parked failure (park, unpark).
	Failure *foldFailure `json:"failure,omitempty"`
	// Page carries a paged drain's resume row (page, unpage).
	Page *foldPageRow `json:"page,omitempty"`
	// State and Ledger carry a state entry (compact.go).
	State  *recordState   `json:"state,omitempty"`
	Ledger *triggerLedger `json:"ledger,omitempty"`
	// Live says an erasure keeps the record's current state (erase).
	Live bool `json:"live,omitempty"`
}

// foldInt is an integer the ledger carries: a cursor seq, a failure id, a
// drain's counters. It decodes from ANY JSON number lexeme, because the
// payload has two spellings of a number: Postgres prints `18`, and the
// segment file canonicalizes the same value to `1.8E1`
// (changelogfile.canonicalNumber), which encoding/json refuses for a bare
// int64, and a replay reads the file. It reads the lexeme the way every
// integer property is read (asInt, decision 0012): a whole number within the
// safe-integer bound, a fraction refused rather than rounded.
type foldInt int64

func (v *foldInt) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) == 0 || b[0] == '"' {
		return fmt.Errorf("%s is not a number", b)
	}
	n, err := asInt(json.Number(b))
	if err != nil {
		return fmt.Errorf("%s: %w", b, err)
	}
	*v = foldInt(n)
	return nil
}

// foldFailure is a parked failure as the ledger carries it: the row, whole,
// so a replay writes the same row. ID is the seq of the delivery entry that
// parked it (delivery.go parkTx), which makes it unique per repository,
// monotonic and reproducible; the retry API takes it. Payload is the parked
// envelope a fire's retry redelivers (webhooks.go parkedEnvelope), absent for
// a record delivery, whose envelope is rebuilt from the changelog.
type foldFailure struct {
	ID        foldInt         `json:"id"`
	Seq       foldInt         `json:"seq,omitempty"`
	FireID    string          `json:"fireId,omitempty"`
	RecordID  string          `json:"recordId,omitempty"`
	Attempts  foldInt         `json:"attempts,omitempty"`
	LastError string          `json:"lastError,omitempty"`
	ParkedAt  time.Time       `json:"parkedAt,omitzero"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// foldPageRow is a paged drain's resume row as the ledger carries it
// (functions.go pagedDrain): the chain key, the body's opaque cursor, the
// compare-and-swap version and the cumulative budget counters, plus the
// lifecycle owner beside the trigger in Ref and ID. StartedAt is the chain's
// first page, carried because the drain deadline is measured from it.
//
// The cursor is carried one of two ways (decision 0141). A middle page names
// it by CursorSHA256 and CursorBytes, the digest and length of the stored
// cursor as Postgres prints it (delivery.go cursorDigestSQL), and hands the
// bytes to the live write in `staged`, which is never encoded: a provider cursor runs to hundreds of kilobytes and a drain
// writes one per page, so the entry would otherwise copy it every page. A
// park's checkpoint (delivery.go checkpointPagedCursor), and every entry
// written before 0141, carries it whole in Cursor. A replay restores the
// cursor from Cursor, or, for a page that named it by hash, from the row the
// replay found in paged_cursors before clearing it when that row's cursor has
// the named digest (a rebuild over the same database). Otherwise the row comes
// back with a null cursor, which the drain reads as a chain with no position
// (functions.go loadPagedProgress): an import into an empty database.
type foldPageRow struct {
	Chain        string          `json:"chain"`
	Cursor       json.RawMessage `json:"cursor,omitempty"`
	CursorSHA256 string          `json:"cursorSha256,omitempty"`
	CursorBytes  foldInt         `json:"cursorBytes,omitempty"`
	Version      foldInt         `json:"version,omitempty"`
	Pages        foldInt         `json:"pages,omitempty"`
	Effects      foldInt         `json:"effects,omitempty"`
	Bytes        foldInt         `json:"bytes,omitempty"`
	StartedAt    time.Time       `json:"startedAt,omitzero"`
	Kind         string          `json:"kind,omitempty"`
	Identity     string          `json:"identity,omitempty"`

	staged json.RawMessage
}

func (op foldOp) ref() eref { return eref{Kind: op.Ref, ID: op.ID} }

// foldResult is what applying one effect produced: whether it moved anything
// (a no-op effect is never recorded, so an entry never claims a change it did
// not make) and, for a record effect, the row that landed.
type foldResult struct {
	changed bool
	created bool
	row     *erow
	// version is what the record's version became, 0 where the effect leaves
	// no row or does not touch one.
	version int64
}

// fold applies one effect and records it on the transaction. Every write path
// in the engine goes through here; `appendChange` drains what accumulated into
// the entry it writes, so the entry and the tables can never disagree.
func (t *txn) fold(op foldOp) (foldResult, error) {
	res, err := t.foldOne(op)
	if err != nil || !res.changed {
		return res, err
	}
	t.recordFolded(op, res.version)
	return res, nil
}

// recordFolded records an effect that changed something, for the entry
// appendChange writes.
func (t *txn) recordFolded(op foldOp, version int64) {
	t.countMove(op)
	if op.Ref == kindToken {
		t.tokensMoved = true
	}
	if version > 0 {
		op.Version = json.Number(strconv.FormatInt(version, 10))
	}
	t.folded = append(t.folded, op)
}

// foldMarks is fold for the mark and unmark effects a write leaves on one
// record, with the marks in one statement and the unmarks in another. No
// effect on one property reads another's mark, so the order between them
// changes nothing; those that changed something are recorded in the order
// given, as one fold after another records them. Ops that name a property
// twice do depend on their order, and a bulk run queues each mark
// (bulkwrite.go): both fold one at a time.
func (t *txn) foldMarks(ref eref, ops []foldOp) error {
	named := make(map[string]bool, len(ops))
	var marks, unmarks []foldOp
	for _, op := range ops {
		named[op.Property] = true
		if op.Kind == foldMark {
			marks = append(marks, op)
		} else {
			unmarks = append(unmarks, op)
		}
	}
	if t.bulk != nil || len(named) != len(ops) {
		for _, op := range ops {
			if _, err := t.fold(op); err != nil {
				return err
			}
		}
		return nil
	}
	marked, err := t.applyMarks(ref, marks)
	if err != nil {
		return err
	}
	unmarked, err := t.applyUnmarks(ref, unmarks)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if marked[op.Property] || unmarked[op.Property] {
			t.recordFolded(op, 0)
		}
	}
	return nil
}

// settleFold closes the transaction's books: an effect applied AFTER the last
// entry was appended (GC hard-deletes after it logs the collection, merge
// records its former-id trail after it logs the merge) still belongs to that
// entry, or the changelog would describe a fold it did not produce. It joins the
// last entry's effects, in order, before the commit.
//
// Effects with no entry at all are the one case that cannot be repaired here —
// there is nothing to attach them to — so they are reported rather than
// swallowed: the fold and the changelog must not diverge quietly.
func (t *txn) settleFold() error {
	// Late effects end the last line again.
	if err := t.settleTakenOut(); err != nil {
		return err
	}
	if len(t.folded) == 0 {
		return nil
	}
	ops := t.folded
	t.folded = nil
	if t.maxSeq == 0 {
		// A fold with no entry to attach it to cannot be repaired — and it is a
		// rebuild-divergence crack, not a curiosity: the records table now holds
		// a change the changelog will never reproduce. Every legitimate write folds AND
		// appends in the same transaction (linkSubject, the put path, recompute's
		// patch, GC and merge all changelog the change they fold), so this is a bug in a
		// new write path, and the transaction ROLLS BACK rather than committing a
		// fold the rebuild would silently drop.
		return fmt.Errorf("substrate/engine: transaction changed the fold (%d effects) without appending a changelog entry — the rebuild would not reproduce it (repository %s)",
			len(ops), t.ds.scope.Repository)
	}
	raw, err := json.Marshal(ops)
	if err != nil {
		return err
	}
	// RETURNING payload::text replaces the pending entry's payload with the
	// merged one AS STORED: the checksum stamped at settleChecksums must
	// cover what this update just made the entry say.
	var stored []byte
	if err := t.row(`
		UPDATE changelog
		SET payload = jsonb_set(payload, '{`+foldPayloadKey+`}',
			coalesce(payload->'`+foldPayloadKey+`', '[]'::jsonb) || $2::jsonb)
		WHERE seq = $1
		RETURNING payload::text`, t.maxSeq, raw).Scan(&stored); err != nil {
		return err
	}
	if n := len(t.pending); n == 0 || t.pending[n-1].Seq != t.maxSeq {
		// Only the transaction's LAST appended entry may take late effects; a
		// settle that would touch anything else is a bug in a write path, and
		// it rolls back rather than committing a hash over the wrong bytes.
		return fmt.Errorf("substrate/engine: settleFold touched seq %d, which is not this transaction's last appended entry", t.maxSeq)
	}
	last := &t.pending[len(t.pending)-1]
	last.PayloadText = stored
	last.Foreign = mergeRefs(last.Foreign, foreignOf(ops, eref{Kind: last.Kind, ID: last.RecordID}))
	return nil
}

// foldOne applies ONE effect to the fold tables. This is the fold: a live
// write reaches it through `fold` above, a rebuild through `foldEntry` below,
// and there is no third caller.
func (t *txn) foldOne(op foldOp) (foldResult, error) {
	switch op.Kind {
	case foldRecord:
		return t.foldRecordOp(op)
	case foldTombstone:
		before, err := t.metricTiersOf(op.ref())
		if err != nil {
			return foldResult{}, err
		}
		if err := t.beforeUnitFold(op.ref().Kind); err != nil {
			return foldResult{}, err
		}
		keyBefore, err := t.providerKeyOf(op.ref())
		if err != nil {
			return foldResult{}, err
		}
		changed, version, err := t.applyTombstone(op.ref(), op.Finalizer)
		if err == nil && changed {
			t.noteProviderKey(op.ref(), keyBefore, nil)
			err = t.afterUnitFold(op.ref().Kind)
			ty, _ := t.derivationView().ByIdentity(op.ref().Kind)
			t.noteMetricRules(ty, op.ref(), nil)
		}
		if err == nil && changed {
			// A tombstone keeps its refs rows (decision 0027) and its unit
			// uses, and loses its observed segment: a deleted reading is in
			// no aggregate.
			err = t.dropObservedOf(op.ref())
			if before != nil {
				t.noteMetricTiers(op.ref(), before, nil)
			}
		}
		return foldResult{changed: changed, version: version}, err
	case foldPurge:
		before, err := t.metricTiersOf(op.ref())
		if err != nil {
			return foldResult{}, err
		}
		if err := t.beforeUnitFold(op.ref().Kind); err != nil {
			return foldResult{}, err
		}
		keyBefore, err := t.providerKeyOf(op.ref())
		if err != nil {
			return foldResult{}, err
		}
		if err := t.applyPurge(op.ref()); err != nil {
			return foldResult{}, err
		}
		t.noteProviderKey(op.ref(), keyBefore, nil)
		if err := t.afterUnitFold(op.ref().Kind); err != nil {
			return foldResult{}, err
		}
		ty, _ := t.derivationView().ByIdentity(op.ref().Kind)
		t.noteMetricRules(ty, op.ref(), nil)
		if before != nil {
			t.noteMetricTiers(op.ref(), before, nil)
		}
		return foldResult{changed: true}, nil
	case foldAnnotation:
		var value any
		if op.Value != nil {
			value = *op.Value
		}
		changed, err := t.applyAnnotation(op.ref(), op.Key, value)
		return foldResult{changed: changed}, err
	case foldMark:
		changed, err := t.applyMark(op.ref(), op.Property, op.mark(t.now))
		return foldResult{changed: changed}, err
	case foldUnmark:
		changed, err := t.applyUnmark(op.ref(), op.Property)
		return foldResult{changed: changed}, err
	case foldFormerID:
		if err := t.applyFormerID(op.Ref, op.FormerID, op.ID); err != nil {
			return foldResult{}, err
		}
		return foldResult{changed: true}, nil
	case foldResync:
		if err := t.applyResync(op); err != nil {
			return foldResult{}, err
		}
		return foldResult{changed: true}, nil
	case foldCursor, foldSchedule, foldPark, foldUnpark, foldPage, foldUnpage, foldForget:
		changed, err := t.applyDelivery(op)
		return foldResult{changed: changed}, err
	case foldState:
		return t.applyState(op)
	case foldErase:
		if err := t.applyErase(op); err != nil {
			return foldResult{}, err
		}
		return foldResult{changed: true}, nil
	case foldLedger:
		if err := t.applyLedger(op); err != nil {
			return foldResult{}, err
		}
		return foldResult{changed: true}, nil
	}
	return foldResult{}, fmt.Errorf("substrate/engine: the fold does not know the effect %q", op.Kind)
}

// foldRow folds the difference between the row a write loaded and the row it
// produced. It is the write path's door to the records table: nothing else may
// name it, so every record change is described before it is made.
func (t *txn) foldRow(before, after *erow, force, resurrect bool) (foldResult, error) {
	d := diffRow(before, after)
	d.Force = force
	d.Restored = resurrect
	return t.fold(foldOp{Kind: foldRecord, Ref: after.Kind, ID: after.ID, Delta: d})
}

// foldRecordOp is the create/update half: read what the record is, apply the
// delta's values, write what it became. Reading first is what makes the fold a
// FOLD — the same delta on the same prior state gives the same row, whether it
// is being written now or replayed later.
func (t *txn) foldRecordOp(op foldOp) (foldResult, error) {
	if op.Delta == nil {
		return foldResult{}, fmt.Errorf("substrate/engine: a record effect on %s %s carries no delta", op.Kind, op.ID)
	}
	ref := op.ref()
	row, err := t.loadRow(ref, false)
	if err != nil {
		return foldResult{}, err
	}
	var refsBefore *[]refRow
	if t.replaying && row != nil && row.DeletedAt == nil {
		if ty, _ := t.derivationView().ByIdentity(ref.Kind); ty != nil && declaresReference(ty) {
			before := deriveRefs(ty, row.Props)
			refsBefore = &before
		}
	}
	if row == nil {
		row = &erow{
			ID: ref.ID, Kind: ref.Kind,
			States: map[string]string{}, Props: map[string]any{}, Labels: map[string]any{},
			CreatedAt: t.now, UpdatedAt: t.now,
		}
	}
	stamp := row.KindVersion
	// A metric's rollup tiers before the write, to tell whether it moved
	// them (observedindex.go noteMetricTiers).
	var tiersBefore []time.Duration
	metricTy, _ := t.derivationView().ByIdentity(ref.Kind)
	isMetric := bindsMetric(metricTy)
	if isMetric {
		tiersBefore = rowTiers(row)
	}
	// The unit spellings the row stored before the write (unitgraph.go),
	// and the graph the transaction found, before its first unit fold.
	usesBefore := rowUnitUses(metricTy, row.Props)
	if err := t.beforeUnitFold(ref.Kind); err != nil {
		return foldResult{}, err
	}
	keyBefore := row.Props["apiKey"]
	gone := takenOutOf(row, op.Delta)
	op.Delta.applyTo(row)
	changed, created, version, err := t.upsertRecord(row, t.foldFTS(row), op.Delta)
	if err != nil {
		return foldResult{}, err
	}
	t.noteTakenOut(ref, row, gone)
	if changed {
		t.noteProviderKey(ref, keyBefore, row.Props["apiKey"])
	}
	row.Version = version
	if !changed {
		// The stamp lands only with a change (upsertRecord), so the row handed
		// back says what the table says: the version that last wrote it.
		row.KindVersion = stamp
	}
	if changed {
		row.UpdatedAt = t.now
		if op.Delta.Restored {
			row.DeletedAt = nil
		}
		if err := t.projectRow(ref, row, created, usesBefore, tiersBefore, isMetric, 1, refsBefore); err != nil {
			return foldResult{}, err
		}
	}
	return foldResult{changed: changed, created: created, row: row, version: version}, nil
}

// THE FOLD TAKES A MARK OUT WITH ITS VALUE. A line that takes a property out
// of a row takes that property's mark with it, whether or not the line says
// `unmark`: a pin left on no value would stop a sync filling the property
// later. The rule is applied when the line ends, after its own mark effects,
// so a mark the line moves or sets under another name stands, and only to a
// property the row held before the line and does not hold after it: one that
// was never there (a mapping's slot with no value yet) keeps whatever mark it
// has. A live write ends a line at appendChange, or at settleFold for the
// effects that join the last one, and a replay at the end of foldEntry, so a
// rebuild applies the rule to every line, one written before it included.
// The explicit unmark a write path adds stays: a line says what it does.

// takenOutOf is what d takes out of row: each property row holds that d
// deletes, or clears where a column keeps it.
func takenOutOf(row *erow, d *rowDelta) []string {
	var out []string
	for _, name := range d.Del {
		if _, held := row.Props[name]; held {
			out = append(out, name)
		}
	}
	if d.Title != nil && *d.Title == "" && row.Title != "" {
		out = append(out, substrate.PropTitle)
	}
	for _, hot := range []struct {
		name string
		val  *string
		was  *time.Time
	}{
		{substrate.PropAt, d.At, row.At},
		{substrate.PropEndsAt, d.EndsAt, row.EndsAt},
		{substrate.PropDueAt, d.DueAt, row.DueAt},
	} {
		if hot.val != nil && *hot.val == "" && hot.was != nil {
			out = append(out, hot.name)
		}
	}
	return out
}

// noteTakenOut records what one record effect of the line took out of ref,
// and whether row, as the effect left it, holds each property the line took
// out of it so far.
func (t *txn) noteTakenOut(ref eref, row *erow, gone []string) {
	pending := t.takenOut[ref]
	if pending == nil {
		if len(gone) == 0 {
			return
		}
		if t.takenOut == nil {
			t.takenOut = map[eref]map[string]bool{}
		}
		pending = map[string]bool{}
		t.takenOut[ref] = pending
	}
	for _, name := range gone {
		pending[name] = false
	}
	for name := range pending {
		_, held := row.Props[name]
		pending[name] = held || hotValue(row, name) != nil
	}
}

// settleTakenOut ends a line: a property its record effects took out of a
// row, and that the row does not hold again, loses its mark.
func (t *txn) settleTakenOut() error {
	pending := t.takenOut
	t.takenOut = nil
	for ref, names := range pending {
		for name, held := range names {
			if held {
				continue
			}
			if _, err := t.applyUnmark(ref, name); err != nil {
				return err
			}
			t.moves++
		}
	}
	return nil
}

// projectRow derives what a row that just landed projects into: its unit
// uses and the unit graph's revision, which moves by moves, its refs rows
// and its observed points. A record effect and a state entry (compact.go)
// share it, so a state that lands a row derives exactly what the effects it
// stands for derived. refsBefore, when set, is what the row's refs rows hold
// before the write (syncRefsFrom).
func (t *txn) projectRow(ref eref, row *erow, created bool, usesBefore []string, tiersBefore []time.Duration, isMetric bool, moves int, refsBefore *[]refRow) error {
	// The refs index is a PROJECTION of the row that just landed, like
	// `fts` and unlike everything else here: derived from the folded
	// properties and the kind's declaration (refs.go), never from an effect
	// of its own. Deriving it HERE is what makes a rebuild reproduce it
	// byte for byte — every column is a function of those two inputs, and
	// no column of it reads the clock.
	//
	// A KIND WITH NO REFERENCE SITE IS SKIPPED. It derives no rows from any
	// value, so the delete-and-re-derive would be two statements per write
	// that can only ever find nothing — paid on the hot sync paths (mail,
	// calendar), whose kinds point at nothing. A kind this binary no longer
	// DECLARES is not skipped: its stored rows project a declaration that is
	// gone, and syncRefs is what removes them. A declaration that stops
	// carrying a reference is covered by the apply's rederiveMovedRefs,
	// which re-derives the records that carry a property whose reference
	// shape moved, and by the pass behind the open for the boot upgrade
	// (reprojection.go). A PARKED kind
	// derives from its stored declaration (foldView), live and in a
	// replay alike.
	ty, _ := t.derivationView().ByIdentity(row.Kind)
	// The unit uses are a projection of the row's values (unitgraph.go),
	// derived for every kind, and a unit or conversion row moves the
	// graph's revision.
	if err := t.syncUnitUses(ref, usesBefore, rowUnitUses(ty, row.Props), created); err != nil {
		return err
	}
	if err := t.afterUnitFoldBy(row.Kind, moves); err != nil {
		return err
	}
	t.noteMetricRules(ty, ref, row)
	// A repository migration folds before the stored vocabulary loads,
	// so its registry need not hold the row's kind: the row's refs and
	// observed points are left as they stand, not dropped as a kind's
	// that is gone, and the pass behind the open re-derives every row of
	// the kind under the loaded declarations (requestUnprojected).
	if ty == nil && t.migrating {
		if t.unprojected == nil {
			t.unprojected = map[string]bool{}
		}
		t.unprojected[row.Kind] = true
		return nil
	}
	switch {
	case created && !t.replaying && t.bulk == nil && ty != nil && declaresReference(ty):
		// A purge takes a record's refs rows with its row (applyPurge), so a
		// row the fold just created has none to read or to delete.
		if err := t.insertRefRows(ref, deriveRefs(ty, row.Props)); err != nil {
			return err
		}
	case ty != nil && declaresReference(ty) && refsBefore != nil:
		if err := t.syncRefsFrom(ref, *refsBefore, deriveRefs(ty, row.Props)); err != nil {
			return err
		}
	case ty == nil || declaresReference(ty):
		if err := t.syncRefs(ref, ty, row.Props); err != nil {
			return err
		}
	}
	// The observed index's points are the same kind of projection
	// (observedindex.go), skipped the same way for a kind that cannot
	// derive any.
	if t.derivesObserved(ty) {
		if err := t.syncObserved(ref, ty, row); err != nil {
			return err
		}
	}
	if isMetric {
		t.noteMetricTiers(ref, tiersBefore, row)
	}
	return nil
}

// foldFTS computes the row's weighted search bands. `fts` is an INDEX over the
// folded row, not fold data: it is the one place the fold consults the
// registry, and a record whose kind the binary no longer declares still
// indexes its title rather than failing the replay.
func (t *txn) foldFTS(row *erow) [3]string {
	if t.writeReg != nil {
		if ty, ok := t.writeReg.ByIdentity(row.Kind); ok {
			return ftsBands(ty, row)
		}
	}
	// The fall-through reads the LIVE registry, where reprojectFTS reads the
	// candidate alone, so the two would disagree on a row of a kind the
	// candidate lacks and the live registry still holds: a kind the batch
	// drops. No fold reaches here for such a row inside a vocabulary apply:
	// droppedTypeGuards refuses the batch while the kind has live rows, a
	// data document of a dropped kind is refused as unknown before it folds,
	// and beforeGuards runs before any row moves. The branch exists for a
	// transaction with no candidate at all, whose writeReg is nil. Keep it so.
	// Past the live registry the parked kinds answer (foldView).
	return ftsBandsUnder(t.liveFoldView(), row)
}

// ftsBandsUnder computes a row's bands under one registry alone: its kind's
// declaration where the registry holds it, the unknown-kind bands otherwise.
func ftsBandsUnder(reg kindLookup, row *erow) [3]string {
	if ty, ok := reg.ByIdentity(row.Kind); ok {
		return ftsBands(ty, row)
	}
	// No declaration to consult (a kind this binary no longer declares), so no
	// property's `fts` flag to read: the row indexes its title alone, which
	// every record carries whatever its kind declared.
	return [3]string{searchText(row.Title), "", ""}
}

// kindLookup is what the index derivations read a declaration through: a
// registry, or a foldView over one.
type kindLookup interface {
	ByIdentity(identity string) (*vocabulary.Kind, bool)
}

// PARKED KINDS (issue 461). A stored package the loader leaves out of the live
// registry (vocabularywrite.go loadStoredVocabulary) still has rows, indexed
// under its declaration while it was live. A replay that folded them under
// the live registry alone would index them at the unknown-kind bands with no
// refs rows, so the rebuild and the boot import would not reproduce the store
// for a package nobody edited. The fold therefore derives a parked row's `fts`
// and refs rows from the package's stored declaration, parsed with its own
// package (vocabulary.UnadmittedKinds), live and in a replay alike.
//
// A mapping lives with its target, so a parked package may map from a kind
// of a package that stayed live, and that kind carried the mapping's subject
// slot. The slot leaves the live registry with the package while the source
// rows still hold its value, so the fold reads such a kind reshaped by the
// parked mapping too, and keeps the refs row the slot projects.
//
// foldView is the ONLY reader of a parked declaration. Every read and write
// resolves through the registry, where a parked kind is absent and a
// reshaped one carries no parked slot, so a parked kind stays unreadable and
// unwritable until its package admits again.
//
// A stored package that does not PARSE has no kinds to derive under. Its rows
// fold at the unknown-kind bands with no refs rows, the live rows keep what
// they were indexed under, and the fold snapshot names the package
// (rebuild.go FoldSnapshot) as the one divergence it expects.

// parkedSet is what the loader left out of the live registry, read beside
// one registry: the parked packages as they parsed, their kinds by identity,
// the kinds of that registry their mappings reshape, and the identities of
// the stored packages that do not parse, sorted. It is replaced whole, never
// written through, and nil when nothing is parked.
type parkedSet struct {
	packages []*vocabulary.Package
	kinds    map[string]*vocabulary.Kind
	reshaped map[string]reshapedKind
	unparsed []string
}

// reshapedKind is a kind of the registry a parked set was read beside, as a
// parked mapping's subject slot reshapes it. It answers only for the very
// declaration it was reshaped from: a registry holding another one (a
// candidate that rewrote the kind, the shipped tree) reads its own.
type reshapedKind struct {
	from, to *vocabulary.Kind
}

// newParkedSet reads what one load left out beside reg: the packages that did
// not admit into it and the identities of the ones that did not parse.
func newParkedSet(reg *vocabulary.Registry, parked []*vocabulary.Package, unparsed []string) *parkedSet {
	if len(parked) == 0 && len(unparsed) == 0 {
		return nil
	}
	s := &parkedSet{packages: parked, unparsed: append([]string(nil), unparsed...)}
	sort.Strings(s.unparsed)
	var reshaped map[string]*vocabulary.Kind
	s.kinds, reshaped = reg.UnadmittedKinds(parked)
	for ident, to := range reshaped {
		if from, ok := reg.ByIdentity(ident); ok {
			if s.reshaped == nil {
				s.reshaped = map[string]reshapedKind{}
			}
			s.reshaped[ident] = reshapedKind{from: from, to: to}
		}
	}
	return s
}

// unparsedNames is the identities of the quarantine candidates that did not
// parse.
func unparsedNames(unparsed []quarantinedPackage) []string {
	out := make([]string, 0, len(unparsed))
	for _, q := range unparsed {
		out = append(out, q.name)
	}
	return out
}

func (s *parkedSet) kind(identity string) (*vocabulary.Kind, bool) {
	if s == nil {
		return nil, false
	}
	ty, ok := s.kinds[identity]
	return ty, ok
}

// reshape is ty as a parked mapping reshapes it, where the set was read beside
// this very declaration, and ty itself otherwise.
func (s *parkedSet) reshape(ty *vocabulary.Kind) *vocabulary.Kind {
	if s == nil {
		return ty
	}
	if r, ok := s.reshaped[ty.Identity]; ok && r.from == ty {
		return r.to
	}
	return ty
}

// unparsedPackages is the sorted identities of the stored packages that do
// not parse.
func (s *parkedSet) unparsedPackages() []string {
	if s == nil {
		return nil
	}
	return s.unparsed
}

// unparsedOf is the unparsed packages among the named ones, sorted.
func (s *parkedSet) unparsedOf(packages map[string]bool) []string {
	var out []string
	for _, name := range s.unparsedPackages() {
		if packages[name] {
			out = append(out, name)
		}
	}
	return out
}

// derivedKinds names every kind whose indexes the set decides: the parked
// kinds and the reshaped ones.
func (s *parkedSet) derivedKinds() map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	for ident := range s.kinds {
		out[ident] = true
	}
	for ident := range s.reshaped {
		out[ident] = true
	}
	return out
}

// without is the set less the named packages, read again beside reg, and
// never nil: a vocabulary apply re-admits every package it touches or removes
// it, so none of them is parked from its commit on, and reg is the candidate
// the commit publishes.
func (s *parkedSet) without(packages map[string]bool, reg *vocabulary.Registry) *parkedSet {
	if s == nil {
		return &parkedSet{}
	}
	var keep []*vocabulary.Package
	for _, g := range s.packages {
		if !packages[g.Identity] {
			keep = append(keep, g)
		}
	}
	var unparsed []string
	for _, name := range s.unparsed {
		if !packages[name] {
			unparsed = append(unparsed, name)
		}
	}
	if out := newParkedSet(reg, keep, unparsed); out != nil {
		return out
	}
	return &parkedSet{}
}

// foldView is a registry with the parked set behind it: a kind the registry
// declares answers from the registry, reshaped where a parked mapping
// reshapes it, a parked kind from its stored declaration, and anything else
// is unknown.
type foldView struct {
	reg    kindLookup
	parked *parkedSet
}

func (v foldView) ByIdentity(identity string) (*vocabulary.Kind, bool) {
	if ty, ok := v.reg.ByIdentity(identity); ok {
		return v.parked.reshape(ty), true
	}
	return v.parked.kind(identity)
}

// liveFoldView is the live registry and the parked set, read under one lock
// so a publish cannot land between the two reads.
func (ds *dataset) liveFoldView() foldView {
	ds.mu.RLock()
	defer ds.mu.RUnlock()
	return foldView{reg: ds.reg, parked: ds.parked}
}

// parkedSet is the dataset's parked set as it stands.
func (ds *dataset) parkedSet() *parkedSet {
	ds.mu.RLock()
	defer ds.mu.RUnlock()
	return ds.parked
}

// liveFoldView is the live registry with this transaction's parked set
// behind it: writeParked where the transaction sets one, else the dataset's.
func (t *txn) liveFoldView() foldView {
	v := t.ds.liveFoldView()
	if t.writeParked != nil {
		v.parked = t.writeParked
	}
	return v
}

// derivationView is declarations() with the parked kinds behind it: what the
// fold derives a row's refs rows under.
func (t *txn) derivationView() foldView {
	v := t.liveFoldView()
	if t.writeReg != nil {
		v.reg = t.writeReg
	}
	return v
}

// reprojectFTS re-derives `fts` for every stored row of the named kinds, live
// and tombstoned, under `reg`: the closure the caller's transaction is about
// to publish, which is also what a rebuild of the repository will fold under.
// It reads `reg` ALONE, not through declarations(): a kind the closure drops
// is still in the live registry until the publish, and its rows must land at
// the unknown-kind bands the replay computes, not the bands of a declaration
// that is leaving. Tombstones are included because a rebuild indexes them
// too, and a resurrecting put refolds the row anyway. The boot upgrade hands
// it the closure with the parked set it publishes behind it (foldView), which
// answers for no kind the closure drops.
//
// It runs in pages, because the transaction cannot write while a cursor over
// `records` is open, and inline: its callers are the boot upgrade, for its
// meta-kinds, which hold as many rows as the repository has declarations, and
// repository migration 0001, which runs once per repository. A vocabulary
// apply leaves its reshaped kinds to the background pass behind its commit
// (reprojection.go), which holds no lock across a kind.
func (t *txn) reprojectFTS(reg kindLookup, kinds []string) error {
	prog := t.ds.svc.progress("re-deriving the search index of one kind",
		"repository", logSafeID(t.ds.scope.Repository))
	for _, kind := range kinds {
		after := ""
		done := 0
		for {
			rows, err := t.ds.scanRows(t.ctx, t.tx,
				`SELECT `+recordCols+` FROM records WHERE kind = $1 AND id > $2 ORDER BY id LIMIT $3`,
				[]any{kind, after, rebuildBatch})
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			if err := t.rederiveFTS(reg, kind, rows); err != nil {
				return err
			}
			done += len(rows)
			prog.report("kind", kind, "rows", done)
			after = rows[len(rows)-1].ID
			if len(rows) < rebuildBatch {
				break
			}
		}
	}
	return nil
}

// rederiveFTS writes `fts` for rows, all of one kind, as ftsBandsUnder
// derives it under reg. It is the one statement both a kind edit
// (reprojectFTS) and the open-time reindex (searchindex.go) write the index
// with, so the two cannot derive it differently. The UPDATE touches `fts` and
// nothing else (see the header): the row's values did not move, so neither
// `version` nor `updated_at` may.
func (t *txn) rederiveFTS(reg kindLookup, kind string, rows []*erow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]string, 0, len(rows))
	a := make([]string, 0, len(rows))
	b := make([]string, 0, len(rows))
	c := make([]string, 0, len(rows))
	for _, row := range rows {
		bands := ftsBandsUnder(reg, row)
		ids, a, b, c = append(ids, row.ID), append(a, bands[0]), append(b, bands[1]), append(c, bands[2])
	}
	if _, err := t.exec(`
		UPDATE records r SET fts =
			setweight(to_tsvector('english', u.a), 'A') ||
			setweight(to_tsvector('english', u.b), 'B') ||
			setweight(to_tsvector('english', u.c), 'C')
		FROM unnest($2::text[], $3::text[], $4::text[], $5::text[]) AS u(id, a, b, c)
		WHERE r.kind = $1 AND r.id = u.id`, kind, ids, a, b, c); err != nil {
		return fmt.Errorf("substrate/engine: re-derive the search index of %s: %w", kind, err)
	}
	return nil
}

// --- the resync effect (merge and split) ---
//
// Merge and split do not move one row at a time. They REWRITE the side stores
// around the pair they join (every annotation, mark and former-id
// trail hanging off either) with set-shaped statements. The moved SETS the
// entry carries exist for split's undo and describe the operation in
// reverse, and a fold cannot replay a reverse set.
//
// So a merge also names a SCOPE of records and carries the side-store rows
// that hold AFTER the rewrite, rather than describing each row it moved.
// Replaying it deletes every row keyed on a scope record (the same
// statements a purge uses) and writes the recorded ones back, so the stores
// land exactly where the merge left them whatever route the live statements
// took to get there.
//
// THE SCOPE IS THE CONTRACT. Every row the rewrite touches must be keyed on a
// record in the scope, or the replay will neither delete nor restate it.
//
// The refs index is NOT in it, and needs no effect of its own: it is derived
// from the source records' own properties (refs.go), which travel as deltas, so
// a replay that reproduces the properties reproduces the index.
//
// It is the ONE effect that is a snapshot rather than a delta, and it is the
// only one RECORDED WITHOUT BEING APPLIED: the capture reads the tables, so
// the live path already holds what it describes, and applying it there would
// delete and rewrite rows to reach the state they are in. It stays bounded
// because merge is a manual verb on two records, not a sweep.

// foldRef names one record a resync re-states: an `eref` with a wire shape, and
// convertible from one — the two must keep the same fields for that to hold.
type foldRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// foldRows is the after-state a resync writes back: every side-store row, with
// every column, so a replay reproduces the rows and not merely their shape.
type foldRows struct {
	Annotations []foldAnnotationRow `json:"annotations,omitempty"`
	Marks       []foldMarkRow       `json:"marks,omitempty"`
	FormerIDs   []foldFormerRow     `json:"formerIds,omitempty"`
}

// The timestamp travels because it is the row: an annotation's `updated_at` is
// what the live write stamped, and a replay under its own clock would reproduce
// the value and not the row.
type foldAnnotationRow struct {
	Kind      string          `json:"kind"`
	ID        string          `json:"id"`
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value,omitempty"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

type foldMarkRow struct {
	Kind        string    `json:"kind"`
	ID          string    `json:"id"`
	Property    string    `json:"property"`
	Pinned      bool      `json:"pinned,omitempty"`
	SetBy       string    `json:"setBy,omitempty"`
	OnBehalfOf  string    `json:"onBehalfOf,omitempty"`
	DerivedFrom []string  `json:"derivedFrom,omitempty"`
	SetAt       time.Time `json:"setAt"`
}

type foldFormerRow struct {
	Kind      string    `json:"kind"`
	FormerID  string    `json:"formerId"`
	RecordID  string    `json:"recordId"`
	CreatedAt time.Time `json:"createdAt"`
}

// recordResync captures the side-store rows the scope holds NOW and records
// the effect on the transaction without applying it. Its one caller pair is
// merge and split, immediately before they append their entry, so the effect
// rides on the entry whose operation it describes.
func (t *txn) recordResync(scope []eref) error {
	op, err := t.resyncOf(scope)
	if err != nil {
		return err
	}
	t.folded = append(t.folded, op)
	return nil
}

// resyncOf reads the scope's whole side-store state into one effect. Rows are
// read in a fixed order and de-duplicated, because two scope records share the
// rows between them and a former-id row can match both ends.
func (t *txn) resyncOf(scope []eref) (foldOp, error) {
	op := foldOp{Kind: foldResync, Rows: &foldRows{}}
	seen := map[eref]bool{}
	refs := make([]eref, 0, len(scope))
	for _, ref := range scope {
		if ref.Kind == "" || ref.ID == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
		op.Scope = append(op.Scope, foldRef(ref))
	}
	formerSeen := map[[2]string]bool{}
	for _, ref := range refs {
		if err := t.scanInto(`
			SELECT key, value, updated_at FROM annotations
			WHERE record_kind = $1 AND record_id = $2 ORDER BY key`, ref, func(rows *sql.Rows) error {
			a := foldAnnotationRow{Kind: ref.Kind, ID: ref.ID}
			var value []byte
			if err := rows.Scan(&a.Key, &value, &a.UpdatedAt); err != nil {
				return err
			}
			a.Value, a.UpdatedAt = json.RawMessage(value), a.UpdatedAt.UTC()
			op.Rows.Annotations = append(op.Rows.Annotations, a)
			return nil
		}); err != nil {
			return foldOp{}, err
		}
		if err := t.scanInto(`
			SELECT property, pinned, set_by, on_behalf_of, derived_from, set_at FROM property_marks
			WHERE record_kind = $1 AND record_id = $2 ORDER BY property`, ref, func(rows *sql.Rows) error {
			m := foldMarkRow{Kind: ref.Kind, ID: ref.ID}
			if err := rows.Scan(&m.Property, &m.Pinned, &m.SetBy, &m.OnBehalfOf, pathList{&m.DerivedFrom}, &m.SetAt); err != nil {
				return err
			}
			m.SetAt = m.SetAt.UTC()
			op.Rows.Marks = append(op.Rows.Marks, m)
			return nil
		}); err != nil {
			return foldOp{}, err
		}
		if err := t.scanInto(`
			SELECT former_id, record_id, created_at FROM former_ids
			WHERE record_kind = $1 AND (record_id = $2 OR former_id = $2) ORDER BY former_id`, ref,
			func(rows *sql.Rows) error {
				f := foldFormerRow{Kind: ref.Kind}
				if err := rows.Scan(&f.FormerID, &f.RecordID, &f.CreatedAt); err != nil {
					return err
				}
				key := [2]string{f.Kind, f.FormerID}
				if formerSeen[key] {
					return nil
				}
				formerSeen[key] = true
				f.CreatedAt = f.CreatedAt.UTC()
				op.Rows.FormerIDs = append(op.Rows.FormerIDs, f)
				return nil
			}); err != nil {
			return foldOp{}, err
		}
	}
	return op, nil
}

// scanInto runs one (kind, id)-keyed read and hands each row to fn — the shape
// every capture query above shares.
func (t *txn) scanInto(query string, ref eref, fn func(*sql.Rows) error) error {
	rows, err := t.query(query, ref.Kind, ref.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// applyResync replays one: clear every side-store row keyed on a scope record,
// then write the recorded rows back. The clear runs over the WHOLE scope before
// the first insert, so a row that moved between two scope records cannot meet
// its own old copy on the way past.
func (t *txn) applyResync(op foldOp) error {
	for _, ref := range op.Scope {
		for _, q := range []string{
			`DELETE FROM annotations WHERE record_kind = $1 AND record_id = $2`,
			`DELETE FROM property_marks WHERE record_kind = $1 AND record_id = $2`,
			`DELETE FROM former_ids WHERE record_kind = $1 AND (record_id = $2 OR former_id = $2)`,
		} {
			if _, err := t.exec(q, ref.Kind, ref.ID); err != nil {
				return fmt.Errorf("substrate/engine: resync %s %s: %w", ref.Kind, ref.ID, err)
			}
		}
	}
	t.dropAhead()
	if op.Rows == nil {
		return nil
	}
	for _, a := range op.Rows.Annotations {
		if _, err := t.exec(`
			INSERT INTO annotations (record_kind, record_id, key, value, updated_at)
			VALUES ($1, $2, $3, $4::jsonb, $5)`,
			a.Kind, a.ID, a.Key, rawOrNull(a.Value), a.UpdatedAt); err != nil {
			return fmt.Errorf("substrate/engine: resync annotation %s %s %s: %w", a.Kind, a.ID, a.Key, err)
		}
	}
	// A mark stands only beside the value it marks (decision 0284). A merge
	// recorded before that restated the loser's holds onto a winner holding
	// no value for the property; such a hold is no mark, and is dropped here,
	// on every replay of it. A merge since restates only marks with values.
	rows := map[eref]*erow{}
	for _, m := range op.Rows.Marks {
		ref := eref{Kind: m.Kind, ID: m.ID}
		row, seen := rows[ref]
		if !seen {
			var err error
			if row, err = t.loadRow(ref, false); err != nil {
				return err
			}
			rows[ref] = row
		}
		if row == nil || currentValue(row, m.Property) == nil {
			continue
		}
		if err := t.insertMark(ref, m.Property, m.mark()); err != nil {
			return fmt.Errorf("substrate/engine: resync mark %s %s %s: %w", m.Kind, m.ID, m.Property, err)
		}
	}
	// A former-id row the resync restates may stand already, under the same
	// owner: an erasure before #1460 rewrote a merge's resync without its
	// record and kept rows the rewritten scope no longer clears, which the
	// merge's own former effect, or an earlier resync, had written (erase.go
	// resyncWithout, decision 0331). The same row under the same owner is the
	// trail as it stands and is not written twice; a row standing under
	// another owner is a second owner of the id, and refused.
	//
	// The read after the insert always finds a row because nothing else
	// writes this repository's former ids while a replay runs. A row another
	// transaction inserted after this statement's snapshot would make the
	// insert do nothing and the read find nothing, and the Scan would fail.
	// Every writer of the table holds the repository's changelog lock (rows.go
	// changelogLockKey) from before its first write until it ends, and every
	// replay runs inside one of them: a rebuild, and an import's refold,
	// which a restore is and which a conversion that changed a line leaves
	// to run next, both in txn.rebuild (rebuild.go); a compaction's replay,
	// in a savepoint of the transaction compactOver locks first; and a live
	// write, in inTx.
	for _, f := range op.Rows.FormerIDs {
		var owner string
		if err := t.row(`
			WITH ins AS (
				INSERT INTO former_ids (record_kind, former_id, record_id, created_at) VALUES ($1, $2, $3, $4)
				ON CONFLICT (repository, record_kind, former_id) DO NOTHING
				RETURNING record_id)
			SELECT record_id FROM ins
			UNION ALL
			SELECT record_id FROM former_ids WHERE record_kind = $1 AND former_id = $2 AND NOT EXISTS (SELECT 1 FROM ins)`,
			f.Kind, f.FormerID, f.RecordID, f.CreatedAt).Scan(&owner); err != nil {
			return fmt.Errorf("substrate/engine: resync former id %s %s: %w", f.Kind, f.FormerID, err)
		}
		if owner != f.RecordID {
			return fmt.Errorf("substrate/engine: resync former id %s %s for %s: the id is already a former id of %s",
				f.Kind, f.FormerID, f.RecordID, owner)
		}
	}
	return nil
}

// rawOrNull keeps the jsonb column honest when an effect arrives with the
// field omitted.
func rawOrNull(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte(`null`)
	}
	return raw
}

// --- the delta ---

// diffRow describes what turned `before` into `after`. A nil `before` is a
// creation. The result is exactly what `applyTo` needs to do it again.
func diffRow(before, after *erow) *rowDelta {
	d := &rowDelta{}
	if before == nil {
		before = &erow{States: map[string]string{}, Props: map[string]any{}, Labels: map[string]any{}}
		d.Created = true
	}
	for _, name := range sortedKeys(after.Props) {
		cur, had := before.Props[name]
		if had && jsonEqual(cur, after.Props[name]) {
			continue
		}
		if d.Set == nil {
			d.Set = map[string]any{}
		}
		d.Set[name] = after.Props[name]
	}
	for _, name := range sortedKeys(before.Props) {
		if _, still := after.Props[name]; !still {
			d.Del = append(d.Del, name)
		}
	}
	if before.Title != after.Title {
		d.Title = ptrTo(after.Title)
	}
	for _, hot := range []struct {
		was, is *time.Time
		dst     **string
	}{
		{before.At, after.At, &d.At},
		{before.EndsAt, after.EndsAt, &d.EndsAt},
		{before.DueAt, after.DueAt, &d.DueAt},
	} {
		if timeString(hot.was) != timeString(hot.is) {
			*hot.dst = ptrTo(timeString(hot.is))
		}
	}
	if !sameStates(before.States, after.States) {
		states := make(map[string]string, len(after.States))
		for k, v := range after.States {
			states[k] = v
		}
		d.States = &states
	}
	if !jsonEqual(nonNilMap(before.Labels), nonNilMap(after.Labels)) {
		labels := make(map[string]any, len(after.Labels))
		for k, v := range after.Labels {
			labels[k] = v
		}
		d.Labels = &labels
	}
	if !jsonEqual(nonNilStrings(before.Finalizers), nonNilStrings(after.Finalizers)) {
		fin := append([]string{}, after.Finalizers...)
		d.Finalizers = &fin
	}
	// A writer that resolved no declaration leaves the stamp where it was: 0
	// on `after` is "not stamped", never "stamp 0".
	if after.KindVersion != 0 && before.KindVersion != after.KindVersion {
		d.KindVersion = foldVersion(after.KindVersion)
	}
	return d
}

// applyTo replays the delta onto a row: the fold's half of diffRow.
func (d *rowDelta) applyTo(row *erow) {
	if row.Props == nil {
		row.Props = map[string]any{}
	}
	if row.Labels == nil {
		row.Labels = map[string]any{}
	}
	if row.States == nil {
		row.States = map[string]string{}
	}
	for _, name := range sortedKeys(d.Set) {
		row.Props[name] = d.Set[name]
	}
	for _, name := range d.Del {
		delete(row.Props, name)
	}
	if d.Title != nil {
		row.Title = *d.Title
	}
	for _, hot := range []struct {
		val *string
		dst **time.Time
	}{
		{d.At, &row.At},
		{d.EndsAt, &row.EndsAt},
		{d.DueAt, &row.DueAt},
	} {
		if hot.val == nil {
			continue
		}
		*hot.dst = parseTimeValue(*hot.val)
	}
	if d.States != nil {
		row.States = map[string]string{}
		for k, v := range *d.States {
			row.States[k] = v
		}
	}
	if d.Labels != nil {
		row.Labels = map[string]any{}
		for k, v := range *d.Labels {
			row.Labels[k] = v
		}
	}
	if d.Finalizers != nil {
		row.Finalizers = append([]string{}, (*d.Finalizers)...)
	}
	if d.KindVersion != 0 {
		row.KindVersion = int64(d.KindVersion)
	}
}

func ptrTo[T any](v T) *T { return &v }

func timeString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTimeValue(s string) *time.Time {
	if s == "" {
		return nil
	}
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	v = v.UTC()
	return &v
}

func sameStates(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// --- replay ---

// foldEntry applies one changelog entry to the fold tables. The entry's timestamp
// becomes the transaction's clock, because `created_at`, `updated_at` and
// `deleted_at` are all the writing transaction's `now` — replaying under the
// replay's own clock would reproduce the values and not the row.
func (t *txn) foldEntry(ch substrate.Change) error {
	t.now, t.lineSeq = ch.TS.UTC(), ch.Seq
	ops, err := foldOpsOf(ch)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if _, declaration := vocabularyRecordKinds[op.Ref]; t.declarationsOnly && !declaration {
			continue
		}
		if _, err := t.foldOne(op); err != nil {
			return fmt.Errorf("substrate/engine: fold seq %d (%s %s %s): %w", ch.Seq, ch.Op, ch.Kind, ch.RecordID, err)
		}
	}
	return t.settleTakenOut()
}

// foldOpsOf reads an entry's effects back out of its payload.
func foldOpsOf(ch substrate.Change) ([]foldOp, error) {
	raw, ok := ch.Payload[foldPayloadKey]
	if !ok {
		return nil, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	// UseNumber: scanChange hands the payload over with its numbers spelled as
	// stored, and this second decode must not flatten them through float64 on
	// the way into the effects' open maps (Set, Labels, Props, Value).
	//
	// The effects' key set is closed, as the line's is (changelogfile.Decode):
	// a field this binary does not know is a value it would drop, so the
	// entry is refused rather than folded short (docs/stored-format.md).
	dec := json.NewDecoder(bytes.NewReader(encoded))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	var ops []foldOp
	if err := dec.Decode(&ops); err != nil {
		return nil, fmt.Errorf("substrate/engine: seq %d carries an unreadable fold: %w", ch.Seq, err)
	}
	return ops, nil
}

// foldPayloadKey is where an entry's effects live in its payload.
const foldPayloadKey = "fold"

// forEachRecordDeltaSet walks a DECODED payload's record-delta effects and
// hands each one's `set` map to fn, with the kind reference and record id it
// lands on. It is the one place the raw payload shape (fold, op.kind==record,
// delta.set) is spelled outside the typed foldOp structs, so the change
// feed's redaction and any later payload walk share one reading of it.
func forEachRecordDeltaSet(payload map[string]any, fn func(kindRef, recordID string, set map[string]any)) {
	effects, ok := payload[foldPayloadKey].([]any)
	if !ok {
		return
	}
	for _, e := range effects {
		op, ok := e.(map[string]any)
		if !ok || op["kind"] != string(foldRecord) {
			continue
		}
		ref, _ := op["ref"].(string)
		id, _ := op["id"].(string)
		delta, ok := op["delta"].(map[string]any)
		if !ok {
			continue
		}
		set, ok := delta["set"].(map[string]any)
		if !ok {
			continue
		}
		fn(ref, id, set)
	}
}

// foldRefuses reports an entry the fold cannot faithfully replay, so a rebuild
// stops instead of producing a fold that is quietly not the changelog's.
//
// Two entries are refused.
//
// A MERGE OR SPLIT WITHOUT A RESYNC EFFECT. Merge and split rewrite the side
// stores around the pair they join, and an entry that describes the moved sets
// for split's undo carries nothing the fold can act on. It is refused rather
// than replayed into a silent difference.
//
// An effect the fold does not know at all is refused by foldOne, one layer
// down, where the same rule holds for every operation.
func foldRefuses(ch substrate.Change) bool {
	ops, err := foldOpsOf(ch)
	if err != nil {
		return true
	}
	switch ch.Op {
	case substrate.OpMerge, substrate.OpSplit:
		for _, op := range ops {
			if op.Kind == foldResync {
				return false
			}
		}
		return true
	}
	return false
}

// decodeNumberPreserving decodes stored JSONB without flattening numbers to
// float64: a rewritten payload must re-marshal every untouched value
// byte-faithfully, concurrency tokens included.
func decodeNumberPreserving(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}
