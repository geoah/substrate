package engine

import (
	"fmt"
	"maps"
	"slices"
	"sort"
)

// READING AHEAD. One write reads the row it is about to change twice, once
// under its row lock and once in the fold, and its former-id trail twice more;
// a function's effect list does that for every record it names. The
// transaction keeps what a read answered and serves the next one from it: the
// last row it locked, and, for an effect list, a page of targets read in one
// statement each for the trail and the rows (readEffectsAhead).
//
// WHAT IS KEPT IS WHAT THE TABLE HOLDS. Only a transaction that holds the
// repository's changelog lock keeps anything (keepsReads), and every other
// writer of a records row or a former id takes that lock first, so nobody
// else moves one until this transaction ends. (A background re-derivation
// takes no changelog lock, and writes only columns recordCols does not
// read.) The transaction's own writes drop what they move before they send
// their statement: dropRowAhead where one record's row moves, dropAhead where
// a former id may. TestEveryRecordWriterDropsWhatWasReadAhead reads the
// source for a writer that does neither. A read that finds nothing kept asks
// the database, so forgetting too much costs a statement and nothing else.
//
// A row is kept as it was scanned and decoded again for every reader: the
// write path changes the row it loaded in place.

// readAhead is what a transaction keeps of its reads.
type readAhead struct {
	// rows are scans of the records table by address, nil for an address
	// with no row.
	rows map[eref]aheadRow
	// former is the former-id trail by address: the id the address now
	// denotes, "" for an address that is nobody's former id.
	former map[eref]string
	// paged says rows and former hold a page of an effect list, which stays
	// until the next page. Outside one, only the last locked row is kept.
	paged bool
}

type aheadRow struct {
	scan *recordScan
	// locked says the transaction holds the row FOR UPDATE.
	locked bool
}

// effectPage is how many effects of a list are read ahead at once: it bounds
// the stored rows a long list holds in memory.
const effectPage = 100

// keepsReads reports whether what this transaction reads can move under it
// only by its own hand. A replay and a compaction's capture write rows as of
// another time and keep nothing.
func (t *txn) keepsReads() bool {
	return t.seqLocked && !t.replaying && t.bulk == nil
}

// rowAhead answers loadRow from what was kept. A read FOR UPDATE is answered
// only by a row the transaction holds locked, or by the absence of one, which
// has nothing to lock.
func (t *txn) rowAhead(ref eref, forUpdate bool) (row *erow, known bool) {
	if !t.keepsReads() {
		return nil, false
	}
	r, known := t.ahead.rows[ref]
	if !known || forUpdate && r.scan != nil && !r.locked {
		return nil, false
	}
	return r.scan.decode(), true
}

// formerAhead answers formerTarget from what was kept.
func (t *txn) formerAhead(ref eref) (id string, known bool) {
	if !t.keepsReads() {
		return "", false
	}
	id, known = t.ahead.former[ref]
	return id, known
}

// keepLocked keeps the answer of a read FOR UPDATE, nil where no row was
// there.
func (t *txn) keepLocked(ref eref, scan *recordScan) {
	if !t.keepsReads() {
		return
	}
	if t.ahead.rows == nil || !t.ahead.paged {
		t.ahead.rows = map[eref]aheadRow{}
	}
	t.ahead.rows[ref] = aheadRow{scan: scan, locked: true}
}

// dropRowAhead forgets a row the transaction is about to write.
func (t *txn) dropRowAhead(ref eref) { delete(t.ahead.rows, ref) }

// dropAhead forgets everything, for a write that may move a former id.
func (t *txn) dropAhead() { t.ahead = readAhead{} }

// readEffectsAhead reads what applying effects asks for first: the former-id
// trail of every record addressed or referenced, and the row each address
// denotes. The row locks are the ones the effects take, in one order; a put
// that is a no-op on a live record (ifAbsent) takes none, so its row is read
// without one. The caller holds every target's record lock
// (lockEffectTargets). It replaces what the last page kept.
func (t *txn) readEffectsAhead(effects []effect) error {
	t.dropAhead()
	if !t.keepsReads() {
		return nil
	}
	lock := map[eref]bool{}
	named := map[eref]bool{}
	reg := t.declarations()
	for _, ef := range effects {
		if ef.hold != nil || ef.ID == "" {
			continue
		}
		for _, ref := range effectReferenceTargets(reg, ef) {
			named[ref] = true
		}
		ref := eref{Kind: ef.Type, ID: ef.ID}
		switch ef.Action {
		case effectPut:
			lock[ref] = lock[ref] || !ef.IfAbsent
		case effectPatch, effectDelete:
			lock[ref] = true
		}
	}
	if len(lock) == 0 {
		return nil
	}
	refs := make([]eref, 0, len(lock))
	for ref := range lock {
		refs = append(refs, ref)
		named[ref] = true
	}
	trail, err := formerTargets(t.ctx, t.tx, slices.Collect(maps.Keys(named)))
	if err != nil {
		return err
	}
	former := make(map[eref]string, len(named))
	for ref := range named {
		former[ref] = trail[ref].ID
	}
	rows := make(map[eref]aheadRow, len(refs))
	var locked, plain []eref
	for _, ref := range refs {
		at := ref
		if canon, moved := trail[ref]; moved {
			at = canon
			lock[at] = lock[at] || lock[ref]
		}
		rows[at] = aheadRow{}
	}
	for ref := range rows {
		if lock[ref] {
			locked = append(locked, ref)
		} else {
			plain = append(plain, ref)
		}
	}
	for _, read := range []struct {
		refs []eref
		lock bool
	}{{locked, true}, {plain, false}} {
		if err := t.scanAhead(read.refs, read.lock, rows); err != nil {
			return err
		}
	}
	t.ahead = readAhead{rows: rows, former: former, paged: true}
	return nil
}

// scanAhead reads the rows of refs into out, FOR UPDATE where lock says so,
// in ascending (kind, id) order. An address with no row is left as it is.
func (t *txn) scanAhead(refs []eref, lock bool, out map[eref]aheadRow) error {
	if len(refs) == 0 {
		return nil
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].less(refs[j]) })
	kinds, ids := trailArgs(refs)
	q := `SELECT ` + recordCols + ` FROM records WHERE (kind, id) IN (SELECT * FROM unnest($1::text[], $2::text[])) ORDER BY kind, id`
	if lock {
		q += ` FOR UPDATE OF records`
	}
	rows, err := t.query(q, kinds, ids)
	if err != nil {
		return fmt.Errorf("substrate/engine: read %d records ahead: %w", len(refs), err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		es := &recordScan{}
		if err := rows.Scan(es.dests()...); err != nil {
			return err
		}
		out[es.r.ref()] = aheadRow{scan: es, locked: lock}
	}
	return rows.Err()
}
