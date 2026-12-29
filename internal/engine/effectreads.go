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
// here, and whatever moves rows or trails in another way (a merge, a split, a
// purge, a state entry) forgets everything.

import "fmt"

// effectReads is nil outside an effect list: each method then knows nothing.
type effectReads struct {
	// rows are the records read, nil for one with no row.
	rows map[eref]*recordScan
	// trail is where a former id leads, "" for an id that is nobody's.
	trail map[eref]string
	// held are the advisory locks the list took, which last to the commit.
	held map[string]bool
}

func newEffectReads() *effectReads {
	return &effectReads{rows: map[eref]*recordScan{}, trail: map[eref]string{}, held: map[string]bool{}}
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

// forget drops one record's row, which the transaction is about to change.
func (r *effectReads) forget(ref eref) {
	if r != nil {
		delete(r.rows, ref)
	}
}

// forgetReads drops all that was read, and the rest of the list reads the
// database.
func (t *txn) forgetReads() { t.reads = nil }

// readTargets reads the rows of refs, a statement for each kind.
func (t *txn) readTargets(refs []eref) error {
	byKind := map[string][]string{}
	for _, ref := range refs {
		byKind[ref.Kind] = append(byKind[ref.Kind], ref.ID)
	}
	for _, kind := range sortedKeys(byKind) {
		for _, id := range byKind[kind] {
			t.reads.noteRow(eref{Kind: kind, ID: id}, nil)
		}
		rows, err := t.query(`SELECT `+recordCols+` FROM records WHERE kind = $1 AND id = ANY($2::text[])`, kind, byKind[kind])
		if err != nil {
			return err
		}
		for rows.Next() {
			var es recordScan
			if err := rows.Scan(es.dests()...); err != nil {
				_ = rows.Close()
				return err
			}
			t.reads.noteRow(eref{Kind: es.r.Kind, ID: es.r.ID}, &es)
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
