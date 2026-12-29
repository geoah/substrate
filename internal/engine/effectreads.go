package engine

// WHAT ONE EFFECT LIST HAS READ. A provider states a page of its records
// again on every sync, most of them as they were, and each took a dozen round
// trips under the changelog lock to learn that: three locks, three reads of
// the former-id trail, its row twice and the row its reference names. A page
// of 200 was 2,400 statements, seconds under the lock every other write of
// the repository waits for.
//
// So a list's locks are taken in two statements and its records and their
// trails are read in one for each kind (lockEffectTargets), and what was read
// answers until this transaction changes it. That is sound because inTx holds
// the repository's changelog lock from the transaction's start: whoever
// writes a record's columns (recordCols) or a former id takes that lock
// first, so only this transaction can move them. What a background pass
// writes without it (`fts`, `orphaned_at`, `ambiguous_at`) is in no answer
// here, and the row lock it waits for is taken by the write itself.
//
// Every write still goes to the database where it is made, so a statement
// that joins `records` sees it. The statement that changes a row forgets it
// here, with every subject it is a source of, and whatever moves rows or
// trails in another way (a merge, a split, a purge, a state entry) forgets
// everything.
//
// A source stated again recomputes its subject, changed or not, so a page of
// people mapped to contacts read and wrote fifteen times for each of them.
// readSubjects reads all of it for the page, in statements that do not grow
// with it. A reference that has to be looked behind (`mustExist`, or one that
// goes through a mapping) is read with the rest of its list the same way
// (readReferents).

import (
	"fmt"
	"slices"
)

// effectReads is nil outside an effect list: each method then knows nothing.
type effectReads struct {
	// rows are the records read, nil for one with no row.
	rows map[eref]*recordScan
	// trail is where a former id leads, "" for an id that is nobody's.
	trail map[eref]string
	// held are the advisory locks the list took, which last to the commit.
	held map[string]bool
	// live says of a record that is there whether it is live or a tombstone,
	// where only that was asked and its row was not read.
	live map[eref]bool
	// derived are the derived marks of the rows a page read.
	derived map[eref]derivedMarks
	// pointers are what the subject properties of a source store, by property,
	// the zero eref for none.
	pointers map[eref]map[string]eref
	// subjects are what the recompute of a mapping's target reads, and
	// subjectsOf the targets a change of a record may move that of: its own
	// ids lead there, and so do its sources.
	subjects   map[eref]*subjectReads
	subjectsOf map[eref][]eref
}

// derivedMarks says whether a row carries `orphaned_at` and `ambiguous_at`.
type derivedMarks struct{ orphaned, ambiguous bool }

// subjectReads is a target's live sources, marks and offers.
type subjectReads struct {
	sites  []sourceSite
	marks  map[string]mark
	offers map[offerKey]offer
}

func newEffectReads() *effectReads {
	return &effectReads{
		rows: map[eref]*recordScan{}, trail: map[eref]string{}, held: map[string]bool{},
		live: map[eref]bool{}, derived: map[eref]derivedMarks{}, pointers: map[eref]map[string]eref{},
		subjects: map[eref]*subjectReads{}, subjectsOf: map[eref][]eref{},
	}
}

// row answers a record as it was read, decoded again for each caller since
// the write path changes the row it loads in place.
func (r *effectReads) row(ref eref) (row *erow, known bool) {
	if r == nil {
		return nil, false
	}
	es, known := r.rows[ref]
	if es == nil {
		return nil, known
	}
	fresh := *es
	return fresh.finish(), true
}

func (r *effectReads) noteRow(ref eref, es *recordScan) {
	if r != nil {
		r.rows[ref] = es
	}
}

func (r *effectReads) former(ref eref) (id string, known bool) {
	if r == nil {
		return "", false
	}
	id, known = r.trail[ref]
	return id, known
}

func (r *effectReads) noteFormer(ref eref, id string) {
	if r != nil {
		r.trail[ref] = id
	}
}

func (r *effectReads) holds(key string) bool { return r != nil && r.held[key] }

func (r *effectReads) noteHeld(keys ...string) {
	if r == nil {
		return
	}
	for _, key := range keys {
		r.held[key] = true
	}
}

// standing answers whether a record that is there is live. A record that is
// not there, or was not asked for, is not known.
func (r *effectReads) standing(ref eref) (live, known bool) {
	if r == nil {
		return false, false
	}
	if es := r.rows[ref]; es != nil {
		return es.r.DeletedAt == nil, true
	}
	live, known = r.live[ref]
	return live, known
}

func (r *effectReads) pointer(src eref, property string) (dst eref, known bool) {
	if r == nil {
		return eref{}, false
	}
	dst, known = r.pointers[src][property]
	return dst, known
}

func (r *effectReads) subject(target eref) *subjectReads {
	if r == nil {
		return nil
	}
	return r.subjects[target]
}

func (r *effectReads) derivedOf(ref eref) (d derivedMarks, known bool) {
	if r == nil {
		return derivedMarks{}, false
	}
	d, known = r.derived[ref]
	return d, known
}

// forgetDerived drops a row's derived marks, one of which a statement is about
// to move.
func (r *effectReads) forgetDerived(ref eref) {
	if r != nil {
		delete(r.derived, ref)
	}
}

// forget drops what one record says, which the transaction is about to change.
func (r *effectReads) forget(ref eref) {
	if r == nil {
		return
	}
	delete(r.rows, ref)
	delete(r.live, ref)
	delete(r.derived, ref)
	delete(r.pointers, ref)
	r.forgetSubjects(ref)
	if isUnitGraphKind(ref.Kind) {
		// A mapping's where may compare quantities, whatever record they are on.
		clear(r.subjects)
	}
}

// forgetSubjects drops the targets a record is, was named as or is a source
// of. A reference written to a record calls it for the record it names.
func (r *effectReads) forgetSubjects(ref eref) {
	if r == nil {
		return
	}
	for _, target := range r.subjectsOf[ref] {
		delete(r.subjects, target)
	}
}

// forgetReads drops all that was read, and the rest of the list reads the
// database.
func (t *txn) forgetReads() { t.reads = nil }

// refsByKind groups the ids of refs by kind, leaving out what skip names.
func refsByKind(refs []eref, skip func(eref) bool) map[string][]string {
	out := map[string][]string{}
	seen := map[eref]bool{}
	for _, ref := range refs {
		if ref.ID != "" && !seen[ref] && !skip(ref) {
			seen[ref] = true
			out[ref.Kind] = append(out[ref.Kind], ref.ID)
		}
	}
	return out
}

// readTargets reads the rows of refs, and their derived marks, a statement
// for each kind.
func (t *txn) readTargets(refs []eref) error {
	byKind := refsByKind(refs, func(ref eref) bool { _, known := t.reads.rows[ref]; return known })
	for _, kind := range sortedKeys(byKind) {
		for _, id := range byKind[kind] {
			t.reads.noteRow(eref{Kind: kind, ID: id}, nil)
		}
		rows, err := t.query(`SELECT `+recordCols+`, orphaned_at IS NOT NULL, ambiguous_at IS NOT NULL
			FROM records WHERE kind = $1 AND id = ANY($2::text[])`, kind, byKind[kind])
		if err != nil {
			return err
		}
		for rows.Next() {
			var es recordScan
			var d derivedMarks
			if err := rows.Scan(append(es.dests(), &d.orphaned, &d.ambiguous)...); err != nil {
				_ = rows.Close()
				return err
			}
			ref := eref{Kind: es.r.Kind, ID: es.r.ID}
			t.reads.noteRow(ref, &es)
			t.reads.derived[ref] = d
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("substrate/engine: read %d records of %s: %w", len(byKind[kind]), kind, err)
		}
	}
	return nil
}

// readCanonical is canonicalOfAll, and notes the trails it read.
func (t *txn) readCanonical(refs []eref) ([]eref, error) {
	canonical, err := t.canonicalOfAll(refs)
	if err != nil {
		return nil, err
	}
	for i, canon := range canonical {
		t.reads.noteFormer(canon, "")
		if canon != refs[i] {
			t.reads.noteFormer(refs[i], canon.ID)
		}
	}
	return canonical, nil
}

// readPointers reads where the subject properties of sources lead, a
// statement for each source kind, and answers the canonical records.
func (t *txn) readPointers(sources []eref) ([]eref, error) {
	reg := t.declarations()
	var stored []eref
	byKind := refsByKind(sources, func(ref eref) bool { return t.reads.pointers[ref] != nil })
	for _, kind := range sortedKeys(byKind) {
		var properties []string
		for _, m := range reg.MappingsFrom(kind) {
			properties = append(properties, m.Property)
		}
		for _, id := range byKind[kind] {
			none := map[string]eref{}
			for _, property := range properties {
				none[property] = eref{}
			}
			t.reads.pointers[eref{Kind: kind, ID: id}] = none
		}
		rows, err := t.query(`
			SELECT DISTINCT ON (src, property) src, property, dst_kind, dst FROM refs
			WHERE src_kind = $1 AND src = ANY($2::text[]) AND property = ANY($3::text[]) AND path = ''
			ORDER BY src, property, ord`, kind, byKind[kind], properties)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			src, property, dst := eref{Kind: kind}, "", eref{}
			if err := rows.Scan(&src.ID, &property, &dst.Kind, &dst.ID); err != nil {
				_ = rows.Close()
				return nil, err
			}
			t.reads.pointers[src][property] = dst
			stored = append(stored, dst)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("substrate/engine: read the subjects of %d records of %s: %w", len(byKind[kind]), kind, err)
		}
	}
	return t.readCanonical(stored)
}

// readStanding reads which of refs are there and live, without their rows.
func (t *txn) readStanding(refs []eref) error {
	byKind := refsByKind(refs, func(ref eref) bool { _, known := t.reads.standing(ref); return known })
	for _, kind := range sortedKeys(byKind) {
		rows, err := t.query(`SELECT id, deleted_at IS NULL FROM records WHERE kind = $1 AND id = ANY($2::text[])`, kind, byKind[kind])
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var live bool
			if err := rows.Scan(&id, &live); err != nil {
				_ = rows.Close()
				return err
			}
			t.reads.live[eref{Kind: kind, ID: id}] = live
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// readTogether is how many records make reading what lies behind them in one
// go worth its statements, which one record would not all have asked for.
const readTogether = 4

// readReferents reads what the references of a write look for in the records
// they name: that a `mustExist` one is there, and where a mapping source leads.
func (t *txn) readReferents(refs []referent) error {
	if t.reads == nil || len(refs) < readTogether {
		return nil
	}
	there, sources := make([]eref, 0, len(refs)), []eref{}
	for _, r := range refs {
		there = append(there, r.ref)
		if len(r.hops) > 0 {
			sources = append(sources, r.ref)
		}
	}
	subjects, err := t.readPointers(sources)
	if err != nil {
		return err
	}
	return t.readStanding(append(there, subjects...))
}

// readSubjects reads all that stating these records again reads and writes of
// the subjects they are sources of (recompute, syncOrphaned).
func (t *txn) readSubjects(refs []eref) error {
	reg := t.declarations()
	var sources []eref
	for _, ref := range refs {
		if live, _ := t.reads.standing(ref); live && len(reg.MappingsFrom(ref.Kind)) > 0 {
			sources = append(sources, ref)
		}
	}
	if len(sources) < readTogether {
		return nil
	}
	targets, err := t.readPointers(sources)
	if err != nil {
		return err
	}
	if err := t.readTargets(targets); err != nil {
		return err
	}
	var siteRows []eref
	byKind := refsByKind(targets, func(ref eref) bool {
		live, _ := t.reads.standing(ref)
		return !live || t.reads.subjects[ref] != nil
	})
	for _, kind := range sortedKeys(byKind) {
		ids, mappings := byKind[kind], reg.MappingsTo(kind)
		named, err := t.idsOfAll(kind, ids)
		if err != nil {
			return err
		}
		sites, err := t.sourceSitesOf(kind, named, mappings)
		if err != nil {
			return err
		}
		marks, err := t.marksOfAll(kind, ids)
		if err != nil {
			return err
		}
		offers, err := t.offersOf(kind, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			target := eref{Kind: kind, ID: id}
			t.reads.subjects[target] = &subjectReads{marks: marks[id], offers: offers[id]}
			for _, name := range named[id] {
				ref := eref{Kind: kind, ID: name}
				t.reads.subjectsOf[ref] = append(t.reads.subjectsOf[ref], target)
			}
		}
		// A tombstone, and a source outside its mapping's where, is none now
		// and may be one after its next write.
		for _, site := range sites {
			src := eref{Kind: site.typ, ID: site.id}
			t.reads.subjectsOf[src] = append(t.reads.subjectsOf[src], eref{Kind: kind, ID: site.target})
		}
		covered, err := t.coveredSites(slices.Clone(sites), mappings)
		if err != nil {
			return err
		}
		for _, site := range covered {
			s := t.reads.subjects[eref{Kind: kind, ID: site.target}]
			s.sites = append(s.sites, site)
			siteRows = append(siteRows, eref{Kind: site.typ, ID: site.id})
		}
	}
	return t.readTargets(siteRows)
}
