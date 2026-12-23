package engine

// The verification walk: the changelog table row by row (its seqs, its
// transaction frames, and with VerifyOptions.Recanonicalize every row's
// checksum recomputed from its stored columns, in the frame of the line it
// was written as, since a verify opened read-only runs no conversion and may
// meet a history the boot has not converted, which is a finding of its own);
// the archive, where the
// process has one, its manifest and every line of its pieces held to the
// table's stamped checksums; the sealed rows against the records that should
// hold their refs and, under the credential key, opened; and every stored
// blob's bytes against its digest. It MUTATES NOTHING and opens no long-lived
// transaction: every read runs in short auto-commit pages/queries so concurrent
// DDL (CREATE INDEX CONCURRENTLY) and VACUUM never block on it, with targeted
// re-checks where concurrent compaction, GC or archive passes run beside it.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/blobbytes"
	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// verifyFindingCap bounds the report: after this many findings the walk
// stops, because a corrupted store names every row and the first page is the
// story.
const verifyFindingCap = 20

// VerifyReport is what one verification saw.
type VerifyReport struct {
	Repository string `json:"repository"`
	// Entries and Head are the table's: how many rows, and the highest seq.
	Entries int64 `json:"entries"`
	Head    int64 `json:"head"`
	// HeadHash is the head entry's checksum, hex.
	HeadHash string `json:"headHash,omitempty"`
	// CompactedUpTo is the highest seq a line holding a state entry stands
	// at (compact.go), the walk's head where a server beside the verify wrote
	// that line since, 0 where nothing was ever compacted, and Absent how
	// many seqs at or below it the table holds no line of. A compaction
	// removes a line only below a state that stands for it, so a seq absent
	// at or below CompactedUpTo is one a compaction may have taken and no
	// finding; one absent above it is damage, as it always was. A state does
	// not name the lines it replaced, so verify cannot tell a line a
	// compaction took from one that went missing at or below it.
	CompactedUpTo int64 `json:"compactedUpTo,omitempty"`
	Absent        int64 `json:"absent,omitempty"`
	// Archive names the store the archive was read from, empty when the
	// process has none; ArchiveHead is its manifest's head, and
	// ArchivePieces the pieces of the chain to it, every line held to the
	// table.
	Archive       string `json:"archive,omitempty"`
	ArchiveHead   int64  `json:"archiveHead"`
	ArchivePieces int    `json:"archivePieces"`
	// ArchiveBlobs is how many blobs were read back out of the archive and
	// held to the digests that name them.
	ArchiveBlobs int `json:"archiveBlobs"`
	// ArchiveUnverified is why the archive's lines were not all held to the
	// table, empty when they were: no copy published to the store yet, a
	// store that could not be read, a manifest gone, history in an earlier
	// dialect than the table's. Every reason but the first is a finding too.
	ArchiveUnverified string `json:"archiveUnverified,omitempty"`
	// ArchiveID is the archive the record names, and ArchiveUnaccounted how
	// many objects the store holds under it, manifests included, that the
	// record does not: a put applied late, or a manifest a database
	// restored from a backup forgot it put. Nothing reads them. It is -1
	// from the moment the archive is looked at until a whole count is made,
	// so a verify that stopped short of the count (a store that would not
	// list or read, a manifest gone) says unknown, which is a finding too,
	// and never zero.
	ArchiveID          string `json:"archiveId,omitempty"`
	ArchiveUnaccounted int    `json:"archiveUnaccounted"`
	// SealedRows counts the sealed table.
	SealedRows int `json:"sealedRows"`
	// SealedOpened is how many sealed rows opened under the repository's
	// DEK: every one, or the walk found the rest; 0 with no credential key,
	// when nothing is opened.
	SealedOpened int `json:"sealedOpened"`
	// SealedOrphans is how many sealed rows no live or tombstoned record
	// holds (credentials.go sealedUnheld). Each is a finding, and the next
	// writable open or GC sweep erases them.
	SealedOrphans int `json:"sealedOrphans"`
	// SecretRefs is how many secret references live records hold, each held
	// to a sealed row.
	SecretRefs int `json:"secretRefs"`
	// Blobs and BlobBytes are the `stored` blob manifests, each one's bytes
	// read from the store and hashed against its digest.
	Blobs     int   `json:"blobs"`
	BlobBytes int64 `json:"blobBytes"`
	// Recanonicalized is whether every table row's checksum was recomputed
	// from its stored columns (VerifyOptions.Recanonicalize).
	Recanonicalized bool          `json:"recanonicalized,omitempty"`
	Findings        []string      `json:"findings,omitempty"`
	Truncated       bool          `json:"truncated,omitempty"`
	OK              bool          `json:"ok"`
	Took            time.Duration `json:"took"`
}

// VerifyOptions tunes VerifyRepositoryWith.
type VerifyOptions struct {
	// Recanonicalize recomputes every table row's checksum from its stored
	// columns, the payload canonicalized, and holds it to the row's stamped
	// hash. Without it the table pass reads no payload, and the rows are held
	// to their stamps only where the archive holds the line: the archive's
	// lines carry their own sums, verified against their bytes. A row whose
	// columns were edited in place with its hash left alone is therefore
	// found only with it. It reads and canonicalizes every payload the table
	// holds, which on a history of millions of entries is hours (issue 761).
	Recanonicalize bool
}

// verifyTableBatch is the table pass's page when it reads no payload: a row
// is a seq, a txn and 32 bytes, so a page is a round trip that moves little.
const verifyTableBatch = 10000

const (
	verifyBlobWorkers  = 8
	verifyPieceWorkers = 4
	verifyPieceWindow  = 8
)

// VerifyRepository walks one repository's history. Findings land in the
// report, not in the error: the error is for "could not verify" (no such
// repository, no connection), never for "verified and found damage".
func (s *service) VerifyRepository(ctx context.Context, repository string) (VerifyReport, error) {
	return s.VerifyRepositoryWith(ctx, repository, VerifyOptions{})
}

// VerifyRepositoryWith is VerifyRepository with its options.
func (s *service) VerifyRepositoryWith(ctx context.Context, repository string, opts VerifyOptions) (VerifyReport, error) {
	started := time.Now()
	repo, err := s.repositoryByKey(ctx, repository)
	if err != nil {
		return VerifyReport{}, err
	}
	// The open's refusal (engine.go open): a repository still keyed by its
	// name is read under its id only once a server that writes converted it.
	if !vocabulary.ValidRepositoryID(repo.ID) {
		return VerifyReport{}, fmt.Errorf("%w: repository %s", ErrRepositoryNotKeyed, repo.Authority)
	}
	report := VerifyReport{Repository: repo.ID, Recanonicalized: opts.Recanonicalize}
	found := func(f string) {
		if len(report.Findings) >= verifyFindingCap {
			report.Truncated = true
			return
		}
		report.Findings = append(report.Findings, f)
	}
	// A bare scoped pool: the RLS-bound shape every request rides, with none
	// of the open ladder's writes. Every read runs in short auto-commit
	// queries rather than one long transaction so concurrent DDL and VACUUM
	// never block on it.
	db, err := s.scopedDB(repo.scope())
	if err != nil {
		return VerifyReport{}, err
	}
	defer func() { _ = db.Close() }()

	// The import-progress marker (repodir.go) first: a repository whose
	// import began and did not complete has a fold that is not its
	// history's, so a report with no finding would be a lie an operator acts
	// on.
	markedHead, incomplete, err := importIncomplete(ctx, db)
	if err != nil {
		return report, err
	}
	if incomplete {
		found(fmt.Sprintf("import: the import of the repository's history has not completed (marked at head %d): the fold is not the history's until the server's next boot finishes it", markedHead))
	}
	// A history below this binary's dialect is one the boot has not
	// converted yet (an upgrade stopped before the conversion committed, or a
	// repository set aside at it). Its rows are whole in their own frame, and
	// the fold is not this binary's reading of them until the boot converts.
	stamped, err := readChangelogDialect(ctx, db)
	if err != nil {
		return report, err
	}
	tableHead, err := tableChangelogHead(ctx, db)
	if err != nil {
		return report, err
	}
	if pending := pendingConversions(s.conversion, stamped); len(pending) > 0 && tableHead > 0 {
		found(fmt.Sprintf("conversion: the history is in changelog dialect %d, and this binary's conversion to %d (%s) has not run: the server's next boot converts it before the repository opens",
			max(stamped, 1), pending[len(pending)-1].Dialect, conversionNames(pending)))
	}

	// The table, row by row: the sequence, the transaction frame, and under
	// Recanonicalize each row's checksum recomputed from its columns. A
	// history never compacted holds every seq to its head. CompactedUpTo is
	// resolved lazily on the first gap rather than scanning the full table up
	// front.
	expected := int64(1)
	prog := s.progress("verifying the changelog table", "repository", repo.ID)
	var (
		compactedRewrite    int64 = -1 // no gap met yet
		openTxn             int64
		openTxnStart        int64
		openTxnFromPrevPage bool
	)
	for expected-1 < tableHead {
		var page []checksumRow
		if opts.Recanonicalize {
			page, err = scanChecksumPageUpTo(ctx, db, expected-1, tableHead, rebuildBatch)
		} else {
			page, err = scanStampPageUpTo(ctx, db, expected-1, tableHead, verifyTableBatch)
		}
		if err != nil {
			return report, err
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if seq := row.entry.Seq; seq != expected {
				if seq-1 > report.CompactedUpTo {
					rewrite, err := readRewriteCounter(ctx, db)
					if err != nil {
						return report, err
					}
					if rewrite != compactedRewrite {
						compactedRewrite = rewrite
						// Up to the head as it is now, not the one the walk
						// ends at: a server beside the verify may have erased
						// a record since the walk began, and the state that
						// stands for its lines is on the delete's own line.
						head, err := tableChangelogHead(ctx, db)
						if err != nil {
							return report, err
						}
						upTo, err := findCompactedUpTo(ctx, db, report.CompactedUpTo, head)
						if err != nil {
							return report, err
						}
						report.CompactedUpTo = max(report.CompactedUpTo, min(upTo, tableHead))
					}
				}
				compacted := min(seq-1, report.CompactedUpTo)
				if compacted >= expected {
					report.Absent += compacted - expected + 1
				}
				if seq-1 > report.CompactedUpTo {
					found(fmt.Sprintf("seq %d follows %d: the sequence has a gap", seq, expected-1))
				}
			}
			expected = row.entry.Seq + 1
			if openTxn != 0 && openTxnFromPrevPage && (row.entry.Txn != openTxn || row.entry.Seq > openTxn) {
				settled, err := recheckOpenTxn(ctx, db, openTxnStart, openTxn)
				if err != nil {
					return report, err
				}
				if settled {
					openTxn, openTxnStart, openTxnFromPrevPage = 0, 0, false
				}
			}
			switch txn := row.entry.Txn; {
			case txn == 0:
				found(fmt.Sprintf("seq %d carries no txn", row.entry.Seq))
				openTxn, openTxnStart, openTxnFromPrevPage = 0, 0, false
			case txn < row.entry.Seq:
				found(fmt.Sprintf("seq %d ends its transaction at %d, before itself", row.entry.Seq, txn))
				openTxn, openTxnStart, openTxnFromPrevPage = 0, 0, false
			case openTxn != 0 && txn != openTxn:
				found(fmt.Sprintf("seq %d carries txn %d inside the transaction ending at %d", row.entry.Seq, txn, openTxn))
				openTxn, openTxnStart, openTxnFromPrevPage = 0, 0, false
			case txn == row.entry.Seq:
				openTxn, openTxnStart, openTxnFromPrevPage = 0, 0, false
			default:
				if openTxn == 0 {
					openTxnStart = row.entry.Seq
				}
				openTxn = txn
			}
			report.Entries++
			report.Head = row.entry.Seq
			report.HeadHash = ""
			switch {
			case row.hash == nil:
				found(fmt.Sprintf("seq %d: no checksum", row.entry.Seq))
				continue
			case len(row.hash) != 32:
				found(fmt.Sprintf("seq %d: checksum is %d bytes, want 32", row.entry.Seq, len(row.hash)))
				continue
			}
			report.HeadHash = hex.EncodeToString(row.hash)
			if opts.Recanonicalize {
				if _, _, err := changelogfile.Encode(row.entry.fileEntry()); err != nil {
					found(fmt.Sprintf("seq %d: payload does not canonicalize: %v", row.entry.Seq, err))
					continue
				}
				// A row is held to the frame its checksum was computed in:
				// a history the boot has not converted yet holds whole rows
				// in an earlier frame (framedLine).
				switch _, frame := framedLine(row); {
				case frame == frameNone:
					found(fmt.Sprintf("seq %d: checksum mismatch, the stored row is not what was stamped", row.entry.Seq))
				case frame == framePrincipal && stamped >= tokenFrameDialect:
					found(fmt.Sprintf("seq %d: the row is in the frame of changelog dialect %d or earlier, and the history is stamped %d: a conversion passed it over", row.entry.Seq, tokenFrameDialect-1, stamped))
				}
			}
		}
		if openTxn != 0 {
			openTxnFromPrevPage = true
		}
		prog.tick(changelogfile.Position{Seq: report.Head})
	}
	if openTxn != 0 {
		settled, err := recheckOpenTxn(ctx, db, openTxnStart, openTxn)
		if err != nil {
			return report, err
		}
		if !settled {
			found(fmt.Sprintf("the table ends inside the transaction ending at seq %d", openTxn))
		}
	}
	// A merge or a split line a replay refuses leaves a repository that
	// neither rebuilds nor restores from its own archive, and a build of main
	// from #1384 to #1460 could write one (decision 0331). A history the boot
	// has not converted is in another dialect's shapes, and the conversion's
	// finding above stands for it.
	if len(pendingConversions(s.conversion, stamped)) == 0 {
		if err := verifyReplayable(ctx, db, tableHead, found); err != nil {
			return report, err
		}
	}

	rows, err := readSealedTable(ctx, db)
	if err != nil {
		return report, err
	}
	report.SealedRows = len(rows)
	if err := verifyUnheldSealed(ctx, db, &report, found); err != nil {
		return report, err
	}
	// The side stores against the fold: a `stored` manifest whose bytes are
	// missing or not its digest's, and a live secret reference with no
	// sealed row.
	if err := s.verifyBlobs(ctx, db, repo, &report, found); err != nil {
		return report, err
	}
	if err := s.verifySecretRefs(ctx, db, repo, &report, found); err != nil {
		return report, err
	}
	// Under the credential key, every sealed row opened: the bytes being
	// there says nothing about whether they are ciphertext the DEK opens.
	s.verifySealedOpen(repo, rows, &report, found)

	// The archive last, settled over short auto-commit reads while a server
	// may publish beside it (verifyArchiveSettled).
	if s.archive != nil {
		if err := s.verifyArchiveSettled(ctx, db, repo, &report, found); err != nil {
			return report, err
		}
	}

	report.OK = len(report.Findings) == 0
	report.Took = time.Since(started)
	return report, nil
}

// verifyArchiveAttempts bounds how many readings verifyArchiveSettled makes
// of the archive while a server's passes publish beside it.
const verifyArchiveAttempts = 5

// verifyArchiveSettled is verifyArchive over an archive no pass published to
// while it was read. The archive's record and the table head are read before
// the store is walked, while a server beside the verify may publish a manifest
// and drop the one before: what the store then holds is a later copy than
// the record named, and would read as a manifest the database did not publish,
// or a published one gone. So once the archive is read, the record is read
// again, and where a pass published since (the epoch, the published or the
// pending manifest moved), the findings a publish can explain (the store's
// listing, the manifests, an object gone) are dropped and the archive is read
// again, at most verifyArchiveAttempts times.
//
// What a reading proved about an object stands for the readings after it
// (archiveProofs), so a later reading reads only the objects the earlier
// ones did not: the listing, the manifest, the pieces and blobs a pass wrote
// since, which is short enough that a pass seldom publishes under it, and a
// verify settles beside a busy server. Damage found in an object is a
// finding whether or not the record moved, since no publish explains it. An
// archive that moved under every reading was held to no one state of the
// archive, and that is a finding too: the verify is run again, or with
// the server stopped.
//
// A verify holds one connection at a time (TestNoPathTakesASecondConnection
// WhileHoldingOne), using auto-commit queries with no open transaction.
func (s *service) verifyArchiveSettled(ctx context.Context, db *sql.DB, repo Repository, report *VerifyReport, found func(string)) error {
	proofs := newArchiveProofs()
	for attempt := 1; ; attempt++ {
		rec, ok, err := readArchiveRecord(ctx, db)
		if err != nil {
			return err
		}
		head, err := tableChangelogHead(ctx, db)
		if err != nil {
			return err
		}
		part := VerifyReport{Head: head}
		var findings []string
		if err := s.verifyArchive(ctx, db, repo, rec, ok, &part, func(f string) { findings = append(findings, f) }, proofs); err != nil {
			return err
		}
		s.storeRead("settle", "")
		now, nowOK, err := readArchiveRecord(ctx, db)
		if err != nil {
			return err
		}
		moved := archiveRecordMoved(rec, ok, now, nowOK)
		if !moved || attempt == verifyArchiveAttempts {
			report.Archive, report.ArchiveID, report.ArchiveUnaccounted = part.Archive, part.ArchiveID, part.ArchiveUnaccounted
			report.ArchiveHead, report.ArchivePieces, report.ArchiveBlobs = part.ArchiveHead, part.ArchivePieces, part.ArchiveBlobs
			report.ArchiveUnverified = part.ArchiveUnverified
			for _, d := range proofs.damages {
				// Damage in an object the settled reading's manifest no longer
				// selects, one a pass has since replaced, is not the archive
				// as it stands.
				if !moved && !proofs.selects(d) {
					continue
				}
				found(d.finding)
			}
			if moved {
				report.ArchiveUnverified = fmt.Sprintf("a pass of the server beside it published under each of %d readings of the archive, so it was held to no one snapshot of the table; run the verify again, or with the server stopped", attempt)
				found("archive: not verified: " + report.ArchiveUnverified)
				return nil
			}
			for _, f := range findings {
				found(f)
			}
			return nil
		}
	}
}

func archiveRecordMoved(a archiveRecord, aOK bool, b archiveRecord, bOK bool) bool {
	return aOK != bOK || a.archive != b.archive || a.epoch != b.epoch || a.published != b.published || !bytes.Equal(a.pending, b.pending)
}

// archiveProofs is what the readings of one verify proved about the
// archive's objects. No name in an archive ever holds two contents: an
// object's name carries the pass that put it, and a piece's and a sealed
// value's carry their sum, a blob's its digest. So an object a reading held
// whole is whole for every later reading of the same verify, and one it
// found damaged is damaged. A piece's lines are held to the table too: a
// line at or below a snapshot's head changes only where a compaction rewrote
// it, and then its piece awaits a rewrite (archive_rewritten) and is held to
// the table nowhere, in this reading or any other; and no seq is ever used
// again, so the table gains no line inside a range a reading held. Lines one
// snapshot held to the table are the lines of every later snapshot. What
// lies between the piece before and a piece's first line is the chain's, not
// the piece's, and every reading holds it to the table again (verifyArchive).
type archiveProofs struct {
	// whole is each object held whole, by key; lines each piece whose lines
	// were held to the table besides, and first each piece's first line.
	whole, lines map[string]bool
	first        map[string]int64
	// damaged is each object found damaged, by key, and damages their
	// findings in the order found, reported whatever the record did.
	damaged map[string]bool
	damages []archiveDamage
	// selected is what the latest reading's manifest selects, by key: its
	// pieces, sealed values and spooled requests, and the blobs it listed
	// when listedBlobs; nil until a reading read a manifest.
	selected    map[string]bool
	listedBlobs bool
}

// archiveDamage is one object's damage: its key, whether it is a blob, and
// the finding.
type archiveDamage struct {
	key     string
	blob    bool
	finding string
}

func newArchiveProofs() *archiveProofs {
	return &archiveProofs{whole: map[string]bool{}, lines: map[string]bool{}, first: map[string]int64{}, damaged: map[string]bool{}}
}

// damage records an object found damaged, once.
func (p *archiveProofs) damage(key, finding string) { p.damageOf(key, false, finding) }

func (p *archiveProofs) damageOf(key string, blob bool, finding string) {
	if !p.damaged[key] {
		p.damaged[key] = true
		p.damages = append(p.damages, archiveDamage{key: key, blob: blob, finding: finding})
	}
}

// selects reports whether the latest reading's manifest still selects the
// damaged object: every damage counts where that reading read no manifest,
// and a blob's where it listed no blobs.
func (p *archiveProofs) selects(d archiveDamage) bool {
	if p.selected == nil || (d.blob && !p.listedBlobs) {
		return true
	}
	return p.selected[d.key]
}

// chainGapError is a line the table holds that no piece holds: a finding
// about the chain one reading read, which a publish can explain, and never
// about the bytes of the piece it was met in.
type chainGapError struct{ seq int64 }

func (e chainGapError) Error() string {
	return fmt.Sprintf("seq %d is in the table and not in the archive", e.seq)
}

// verifyArchive holds the repository's archive to the table and to the
// record (rule 8): the archive the record names is the one a pass would go
// on in, its published manifest is there, every object it selects is there
// with its bytes, and every line of its pieces carries the table's stamped
// checksum. An archive behind the table is not a finding, because it is
// copied after the commits. What was not proven is said (ArchiveUnverified),
// and is a finding wherever a copy was published: a store that cannot be
// read, a manifest gone, an object that went while it was read and is gone
// when read again, or lines in an earlier dialect than the table's, which
// nothing here holds to the table's. It proves what the store holds when it
// runs, and cannot prove that the store hides no other manifest. An object
// proofs holds whole is not read again, and one it holds damaged is not
// either: damage goes to proofs, and found has what a reading found besides.
func (s *service) verifyArchive(ctx context.Context, db *sql.DB, repo Repository, rec archiveRecord, ok bool, report *VerifyReport, found func(string), proofs *archiveProofs) error {
	report.Archive = s.archive.String()
	proofs.selected, proofs.listedBlobs = nil, false
	unverified := func(reason string, finding bool) {
		report.ArchiveUnverified = reason
		if finding {
			found("archive: not verified: " + reason)
		}
	}
	if !ok || (rec.published == "" && rec.pending == nil) {
		unverified("no pass has published a copy of the repository to this store yet", false)
		return nil
	}
	report.ArchiveID, report.ArchiveUnaccounted = rec.archive, -1
	if rec.stopped != "" {
		found("archive: its passes stopped, and write nothing until an operator resolves it (`substratectl archive report`): " + rec.stopped)
	}
	s.storeRead("list", changelogfile.RepositoryPrefix(repo.ID))
	listed, err := listArchives(ctx, s.archive, repo.ID)
	if err != nil {
		unverified(fmt.Sprintf("the store could not be read: %v", err), true)
		return nil
	}
	if mark := listed.newestMark(); mark >= rec.archive {
		found(fmt.Sprintf("archive: the repository's deletion mark %s covers archive %s, and no boot would restore it", mark, rec.archive))
	}
	if newest := listed.newest(); newest > rec.archive {
		found(fmt.Sprintf("archive: the store holds archive %s, newer than archive %s the database writes, and a boot with no rows would restore that one", newest, rec.archive))
	}
	// The manifest the record says is about to be published is the
	// database's too, as a pass's rule 4 reads it (holdArchiveToRecord).
	pendingName := ""
	if rec.pending != nil {
		if m, err := changelogfile.DecodeArchiveManifest(rec.pending, repo.ID); err == nil {
			pendingName = changelogfile.ArchiveManifestName(m.Epoch, rec.pending)
		}
	}
	if tops := listed[rec.archive].tops(); len(tops) > 1 {
		found(fmt.Sprintf("archive: archive %s holds %d manifests of its highest epoch, and no boot chooses between them", rec.archive, len(tops)))
	} else if len(tops) == 1 && tops[0] != rec.published && tops[0] != pendingName {
		found(fmt.Sprintf("archive: archive %s's newest manifest is %s, which the database did not publish", rec.archive, tops[0]))
	}
	if rec.published == "" {
		unverified("the first manifest of archive "+rec.archive+" is still to be published", true)
		return nil
	}
	s.storeRead("manifest", rec.published)
	src, err := openArchiveManifest(ctx, s.archive, repo.ID, rec.archive, rec.published, false, nil)
	switch {
	case errors.Is(err, archive.ErrNotFound) && len(listed) == 0 && s.storeHoldsNothingOf(ctx, repo.ID):
		unverified(fmt.Sprintf("the store holds nothing of the repository, where a pass published manifest %s of archive %s: it was emptied or replaced, or the server now writes to another store; the next pass starts a new archive in it", rec.published, rec.archive), true)
		return nil
	case errors.Is(err, archive.ErrNotFound):
		unverified(fmt.Sprintf("the store holds no manifest %s of archive %s, which a pass published: the copy is gone, and a boot would restore nothing from it", rec.published, rec.archive), true)
		return nil
	case err != nil:
		unverified(fmt.Sprintf("the published manifest does not read: %v", err), true)
		return nil
	}
	report.ArchiveHead, report.ArchivePieces = src.Head(), len(src.chain)
	proofs.selected = map[string]bool{}
	for _, p := range src.chain {
		proofs.selected[p.Key+"@"+src.sums[p.Key]] = true
	}
	for _, name := range src.manifest.Sealed {
		proofs.selected[src.objectKey(name)] = true
	}
	for _, name := range src.manifest.Spool {
		proofs.selected[src.objectKey(name)] = true
	}
	if src.Head() > report.Head {
		found(fmt.Sprintf("archive: its head is seq %d, past the table's %d: it holds history the table does not", src.Head(), report.Head))
		report.ArchiveUnverified = "it holds history the table does not"
		return nil
	}
	// Every object the manifest selects, read again once when it went
	// while it was read.
	read := func(key string) ([]byte, error) {
		s.storeRead("object", key)
		data, err := archive.ReadAll(ctx, s.archive, key)
		if errors.Is(err, archive.ErrNotFound) {
			data, err = archive.ReadAll(ctx, s.archive, key)
		}
		return data, err
	}
	for _, ref := range sortedKeys(src.manifest.Sealed) {
		name := src.manifest.Sealed[ref]
		key := src.objectKey(name)
		if proofs.whole[key] || proofs.damaged[key] {
			continue
		}
		sum, _, ok := changelogfile.ParseSealedObjectName(ref, name)
		if !ok {
			found(fmt.Sprintf("archive: the sealed value %s the manifest selects: %v", ref, fmt.Errorf("%w: %q", changelogfile.ErrManifestFormat, name)))
			continue
		}
		data, err := read(key)
		if err != nil {
			found(fmt.Sprintf("archive: the sealed value %s the manifest selects: %v", ref, err))
			continue
		}
		if _, err := changelogfile.DecodeSealedVersion(ref, sum, data); err != nil {
			proofs.damage(key, fmt.Sprintf("archive: the sealed value %s the manifest selects: %v", ref, err))
			continue
		}
		proofs.whole[key] = true
	}
	for _, name := range src.manifest.Spool {
		key := src.objectKey(name)
		if proofs.whole[key] {
			continue
		}
		if _, err := read(key); err != nil {
			found(fmt.Sprintf("archive: the spooled request %s the manifest selects: %v", name, err))
			continue
		}
		proofs.whole[key] = true
	}
	if missing := src.manifest.MissingBlobs; len(missing) > 0 {
		found(fmt.Sprintf("archive: %d blob(s) the records hold are not in it, their bytes lost on this server: %s",
			len(missing), strings.Join(missing[:min(len(missing), 5)], ", ")))
	}
	if pending := src.manifest.PendingBlobs; len(pending) > 0 {
		found(fmt.Sprintf("archive: %d blob(s) the records hold are not copied yet; the next passes copy them", len(pending)))
	}
	if err := s.verifyArchivedBlobs(ctx, db, src, report, found, proofs); err != nil {
		return err
	}
	if err := s.countUnaccounted(ctx, db, src, report); err != nil {
		unverified(fmt.Sprintf("the objects the database has no record of could not be counted: %v", err), true)
		return nil
	}
	// Lines of an archive in an earlier dialect than the table's are not the
	// table's lines, and nothing here converts them to compare: the next
	// pass writes every piece again in the table's.
	if dialect, err := readChangelogDialect(ctx, db); err != nil {
		return err
	} else if max(dialect, 1) != src.Dialect() {
		unverified(fmt.Sprintf("its history is in changelog dialect %d and the table's in %d, so no line of it was held to the table; the next archive pass writes it again in dialect %d",
			src.Dialect(), max(dialect, 1), max(dialect, 1)), true)
		return nil
	}
	// A compaction rewrote the lines at rewritten (compact.go), and the
	// archive's next pass writes the pieces that hold them again: until then
	// they are the history as it was, held to the table nowhere and, like an
	// archive behind the table, no finding. They are still the pieces a
	// restore reads, so each is read and held to its manifest and its lines
	// to their sums.
	rewritten, _, err := readRewritten(ctx, db)
	if err != nil {
		return err
	}
	prog := s.progress("verifying the archive against the table", "repository", repo.ID)
	var stamps []checksumRow
	// tableRead is the highest seq of the table read so far: the next page
	// starts after it, so a table line no piece holds is met, not stepped
	// over.
	var tableRead int64
	awaiting := false
	prefetched := map[int]verifiedPiece{}
	prefetchBatch := func(start int) error {
		var batch []int
		awaitBatch := awaiting
		for j := start; j < len(src.chain) && len(batch) < verifyPieceWindow; j++ {
			pj := src.chain[j]
			if !awaitBatch && rewroteRange(rewritten, pj.First, pj.Last) {
				awaitBatch = true
			}
			keyJ := pj.Key + "@" + src.sums[pj.Key]
			if proofs.damaged[keyJ] || (proofs.whole[keyJ] && (awaitBatch || proofs.lines[keyJ])) {
				continue
			}
			batch = append(batch, j)
		}
		if len(batch) == 0 {
			return ctx.Err()
		}
		res := make([]verifiedPiece, len(batch))
		runPool(ctx, verifyPieceWorkers, len(batch), func(ctx context.Context, idx int) {
			j := batch[idx]
			pj := src.chain[j]
			awaitJ := awaiting || rewroteRange(rewritten, pj.First, pj.Last)
			res[idx] = verifyPieceStream(ctx, s.archive, pj, src.sums[pj.Key], !awaitJ)
		})
		if err := ctx.Err(); err != nil {
			return err
		}
		for idx, j := range batch {
			prefetched[j] = res[idx]
		}
		return nil
	}
	for i, p := range src.chain {
		if !awaiting && rewroteRange(rewritten, p.First, p.Last) {
			awaiting = true
			unverified(fmt.Sprintf("a compaction rewrote lines the archive's pieces hold, and the next archive pass writes those pieces again; the lines from seq %d on were not held to the table",
				p.First), false)
		}
		// A piece is its key and the sum its manifest names.
		key := p.Key + "@" + src.sums[p.Key]
		if proofs.damaged[key] {
			report.ArchiveUnverified = "a piece of its history is not the table's or not the one its manifest selects"
			return nil
		}
		if proofs.whole[key] && (awaiting || proofs.lines[key]) {
			// An earlier reading held it whole, and its lines to the table.
			if !awaiting {
				// Between the piece before and its first line the table
				// holds no line, as the reading below holds it: the stamps
				// already read first, then one probe of the table by seq.
				first := proofs.first[key]
				gap := int64(0)
				if len(stamps) > 0 && stamps[0].entry.Seq < first {
					gap = stamps[0].entry.Seq
				} else if len(stamps) == 0 {
					var gerr error
					gap, gerr = findTableSeqBetween(ctx, db, tableRead, first)
					if gerr != nil {
						return gerr
					}
				}
				if gap > 0 {
					rewrittenNow, _, err := readRewritten(ctx, db)
					if err != nil {
						return err
					}
					if rewroteRange(rewrittenNow, p.First, p.Last) {
						rewritten = rewrittenNow
						awaiting = true
						unverified(fmt.Sprintf("a compaction rewrote lines the archive's pieces hold, and the next archive pass writes those pieces again; the lines from seq %d on were not held to the table",
							p.First), false)
						prog.tick(changelogfile.Position{Seq: p.Last})
						continue
					}
					found(fmt.Sprintf("archive: %s: %v", p.Key, chainGapError{gap}))
					report.ArchiveUnverified = "a line of its history is not the table's"
					return nil
				}
				// Its own range is the one the reading that proved it
				// held, and the table gains no line in it: the next
				// piece's lines meet the stamps after it.
				for len(stamps) > 0 && stamps[0].entry.Seq <= p.Last {
					stamps = stamps[1:]
				}
				if len(stamps) == 0 {
					tableRead = max(tableRead, p.Last)
				}
			}
			prog.tick(changelogfile.Position{Seq: p.Last})
			continue
		}
		var vp verifiedPiece
		if s.verifyStoreRead != nil {
			s.storeRead("object", p.Key)
			vp = verifyPieceStream(ctx, s.archive, p, src.sums[p.Key], !awaiting)
		} else {
			if _, cached := prefetched[i]; !cached {
				if err := prefetchBatch(i); err != nil {
					return err
				}
			}
			vp = prefetched[i]
			delete(prefetched, i)
		}
		if vp.readErr != nil {
			found(fmt.Sprintf("archive: %s: %v", p.Key, vp.readErr))
			report.ArchiveUnverified = "a piece of its history could not be read"
			return nil
		}
		if vp.sumBad {
			proofs.damage(key, fmt.Sprintf("archive: %s is not the piece its manifest selects", p.Key))
			report.ArchiveUnverified = "a piece of its history is not the one its manifest selects"
			return nil
		}
		if vp.parseErr != nil {
			proofs.damage(key, fmt.Sprintf("archive: %s: %v", p.Key, vp.parseErr))
			report.ArchiveUnverified = "a line of its history is not the table's"
			return nil
		}
		proofs.whole[key], proofs.first[key] = true, vp.firstLine
		if !awaiting {
			var leadingGap int64
			if len(stamps) > 0 && stamps[0].entry.Seq < vp.firstLine {
				leadingGap = stamps[0].entry.Seq
				for len(stamps) > 0 && stamps[0].entry.Seq < vp.firstLine {
					stamps = stamps[1:]
				}
				if len(stamps) == 0 {
					tableRead = vp.firstLine - 1
				}
			} else if len(stamps) == 0 {
				var gerr error
				leadingGap, gerr = findTableSeqBetween(ctx, db, tableRead, vp.firstLine)
				if gerr != nil {
					return gerr
				}
				if leadingGap > 0 {
					tableRead = vp.firstLine - 1
				}
			}
			var lineErr error
			for _, ls := range vp.lines {
				for len(stamps) == 0 || stamps[0].entry.Seq < ls.seq {
					if len(stamps) > 0 {
						// The pieces cover the history whole: a line the table
						// holds below this one is a line a piece must hold,
						// gaps or not.
						lineErr = chainGapError{stamps[0].entry.Seq}
						break
					}
					page, err := scanStampPage(ctx, db, tableRead, verifyTableBatch)
					if err != nil {
						return err
					}
					if len(page) == 0 {
						lineErr = fmt.Errorf("seq %d is in the archive and not in the table", ls.seq)
						break
					}
					stamps, tableRead = page, page[len(page)-1].entry.Seq
				}
				if lineErr != nil {
					break
				}
				if stamps[0].entry.Seq != ls.seq {
					lineErr = fmt.Errorf("seq %d is in the archive and not in the table", ls.seq)
					break
				}
				if !bytes.Equal(stamps[0].hash, ls.sum[:]) {
					lineErr = fmt.Errorf("seq %d: the archive's line is not the table's", ls.seq)
					break
				}
				stamps = stamps[1:]
			}
			if lineErr == nil {
				proofs.lines[key] = true
			}
			cmpErr := lineErr
			if cmpErr == nil && leadingGap > 0 {
				cmpErr = chainGapError{leadingGap}
			}
			if cmpErr != nil {
				rewrittenNow, _, err := readRewritten(ctx, db)
				if err != nil {
					return err
				}
				if rewroteRange(rewrittenNow, p.First, p.Last) {
					rewritten = rewrittenNow
					awaiting = true
					unverified(fmt.Sprintf("a compaction rewrote lines the archive's pieces hold, and the next archive pass writes those pieces again; the lines from seq %d on were not held to the table",
						p.First), false)
					prog.tick(changelogfile.Position{Seq: p.Last})
					continue
				}
				nowRec, nowOK, err := readArchiveRecord(ctx, db)
				if err != nil {
					return err
				}
				if archiveRecordMoved(rec, ok, nowRec, nowOK) {
					found(fmt.Sprintf("archive: %s: %v", p.Key, cmpErr))
					report.ArchiveUnverified = "a line of its history is not the table's"
					return nil
				}
				var gap chainGapError
				if errors.As(cmpErr, &gap) {
					found(fmt.Sprintf("archive: %s: %v", p.Key, cmpErr))
				} else {
					proofs.damage(key, fmt.Sprintf("archive: %s: %v", p.Key, cmpErr))
				}
				report.ArchiveUnverified = "a line of its history is not the table's"
				return nil
			}
		}
		prog.tick(changelogfile.Position{Seq: p.Last})
	}
	return nil
}

func rewroteRange(rewritten []int64, first, last int64) bool {
	at, _ := slices.BinarySearch(rewritten, first)
	return at < len(rewritten) && rewritten[at] <= last
}

func findTableSeqBetween(ctx context.Context, db dbx, after, before int64) (int64, error) {
	var gap int64
	err := db.QueryRowContext(ctx, `SELECT seq FROM changelog WHERE seq > $1 AND seq < $2 ORDER BY seq LIMIT 1`, after, before).Scan(&gap)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return gap, err
}

type lineStamp struct {
	seq int64
	sum [32]byte
}

type verifiedPiece struct {
	lines     []lineStamp
	count     int64
	firstLine int64
	lastSeq   int64
	lastSum   [32]byte
	readErr   error
	sumBad    bool
	parseErr  error
}

// verifyPieceStream streams piece p from store, verifying its whole-object
// SHA-256 against wantSum and every line's checksum and framing via
// changelogfile.VerifyPiece without decoding canonical payloads.
func verifyPieceStream(ctx context.Context, store archive.Store, p changelogfile.Piece, wantSum string, keepLines bool) verifiedPiece {
	var out verifiedPiece
	rc, err := store.Get(ctx, p.Key)
	if errors.Is(err, archive.ErrNotFound) {
		rc, err = store.Get(ctx, p.Key)
	}
	if err != nil {
		out.readErr = err
		return out
	}
	defer func() { _ = rc.Close() }()

	h := sha256.New()
	tr := io.TeeReader(rc, h)
	perr := changelogfile.VerifyPiece(tr, p.First, p.Last, func(seq int64, sum [32]byte) error {
		if out.firstLine == 0 {
			out.firstLine = seq
		}
		out.lastSeq = seq
		out.lastSum = sum
		out.count++
		if keepLines {
			out.lines = append(out.lines, lineStamp{seq: seq, sum: sum})
		}
		return nil
	})
	// Drain any remaining bytes so a whole-piece checksum mismatch takes
	// precedence over a line error when the piece itself is not what its
	// manifest selects.
	if _, drainErr := io.Copy(h, rc); drainErr != nil {
		out.readErr = drainErr
		return out
	}
	if perr != nil && !errors.Is(perr, changelogfile.ErrPieceDamaged) {
		out.readErr = perr
		return out
	}
	var pieceSum [32]byte
	copy(pieceSum[:], h.Sum(nil))
	if changelogfile.SumText(pieceSum) != wantSum {
		out.sumBad = true
		return out
	}
	if perr != nil {
		out.parseErr = perr
	}
	return out
}

// runPool executes work(ctx, i) for i in [0, n) using at most workers
// goroutines.
func runPool(ctx context.Context, workers, n int, work func(context.Context, int)) {
	if n == 0 {
		return
	}
	if workers <= 1 || n == 1 {
		for i := range n {
			if ctx.Err() != nil {
				return
			}
			work(ctx, i)
		}
		return
	}
	workers = min(workers, n)
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				work(ctx, i)
			}
		}()
	}
	wg.Wait()
}

// storeRead runs the test's seam before a read verify makes of the store
// (WithTestVerifyStoreRead).
func (s *service) storeRead(stage, key string) {
	if s.verifyStoreRead != nil {
		s.verifyStoreRead(stage, key)
	}
}

// storeHoldsNothingOf reports whether the store lists no object of the
// repository at all, under any archive.
func (s *service) storeHoldsNothingOf(ctx context.Context, id string) bool {
	everything, err := s.archive.List(ctx, changelogfile.RepositoryPrefix(id))
	return err == nil && len(everything) == 0
}

// verifyArchivedBlobs reads every blob the archive holds back out of it and
// hashes it against the digest that names it, and, when the archive is at the
// table's head, holds it to every stored blob the records there hold: each
// under some object of its digest, or named missing or pending by the
// manifest. An archive behind the table is held only to what it holds,
// because the records at its head are not the table's now. An object that
// went while it was read is a drop a pass made, and is read past.
func (s *service) verifyArchivedBlobs(ctx context.Context, db dbx, src *archiveSource, report *VerifyReport, found func(string), proofs *archiveProofs) error {
	prefix := changelogfile.ArchivePrefix(src.repository, src.archive)
	s.storeRead("blobs", prefix+changelogfile.BlobsSubdir+"/")
	listed, err := s.archive.List(ctx, prefix+changelogfile.BlobsSubdir+"/")
	if err != nil {
		found(fmt.Sprintf("archive: not verified: the blobs cannot be listed: %v", err))
		report.ArchiveUnverified = "its blobs could not be listed"
		return nil
	}
	held := make(map[string]bool, len(listed))
	proofs.listedBlobs = true
	type blobCheck struct {
		notFound bool
		err      error
		badBytes bool
	}
	var toCheck []int
	for i, o := range listed {
		if _, _, ok := changelogfile.ParseBlobObjectName(strings.TrimPrefix(o.Key, prefix)); !ok {
			continue
		}
		proofs.selected[o.Key] = true
		if proofs.damaged[o.Key] || proofs.whole[o.Key] {
			continue
		}
		toCheck = append(toCheck, i)
	}
	results := make([]blobCheck, len(listed))
	workers := verifyBlobWorkers
	if s.verifyStoreRead != nil {
		workers = 1
	}
	runPool(ctx, workers, len(toCheck), func(ctx context.Context, idx int) {
		o := listed[toCheck[idx]]
		digest, _, _ := changelogfile.ParseBlobObjectName(strings.TrimPrefix(o.Key, prefix))
		s.storeRead("blob", o.Key)
		rc, err := s.archive.Get(ctx, o.Key)
		if errors.Is(err, archive.ErrNotFound) {
			results[toCheck[idx]] = blobCheck{notFound: true}
			return
		}
		if err != nil {
			results[toCheck[idx]] = blobCheck{err: fmt.Errorf("archive: blob %s: %w", o.Key, err)}
			return
		}
		h := sha256.New()
		_, err = io.Copy(h, rc)
		_ = rc.Close()
		if err != nil {
			results[toCheck[idx]] = blobCheck{err: fmt.Errorf("archive: blob %s does not read: %w", o.Key, err)}
			return
		}
		if substrate.BlobDigestPrefix+hex.EncodeToString(h.Sum(nil)) != digest {
			results[toCheck[idx]] = blobCheck{badBytes: true}
		}
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, o := range listed {
		digest, _, ok := changelogfile.ParseBlobObjectName(strings.TrimPrefix(o.Key, prefix))
		if !ok {
			continue
		}
		if proofs.damaged[o.Key] {
			continue
		}
		if !proofs.whole[o.Key] {
			res := results[i]
			switch {
			case res.notFound:
				continue
			case res.err != nil:
				found(res.err.Error())
				continue
			case res.badBytes:
				proofs.damageOf(o.Key, true, fmt.Sprintf("archive: blob %s holds other bytes than its digest names", o.Key))
				continue
			}
			proofs.whole[o.Key] = true
		}
		if !held[digest] {
			report.ArchiveBlobs++
		}
		held[digest] = true
	}
	if src.Head() != report.Head {
		return nil
	}
	stored, err := storedBlobs(ctx, db)
	if err != nil {
		return err
	}
	headNow, err := tableChangelogHead(ctx, db)
	if err != nil {
		return err
	}
	if headNow != src.Head() {
		return nil
	}
	named := make(map[string]bool, len(src.manifest.MissingBlobs)+len(src.manifest.PendingBlobs))
	for _, digest := range append(slices.Clone(src.manifest.MissingBlobs), src.manifest.PendingBlobs...) {
		named[digest] = true
	}
	for _, b := range stored {
		if !held[b.digest] && !named[b.digest] {
			found(fmt.Sprintf("archive: blob %s the records hold is not in it, and its manifest does not name it missing or pending", b.digest))
		}
	}
	return nil
}

// countUnaccounted counts what the store holds under the archive the record
// names that the record does not: no row, and not the published manifest.
// The count is set only once every listing answered whole; a listing that
// fails is an error, never a count of zero.
func (s *service) countUnaccounted(ctx context.Context, db dbx, src *archiveSource, report *VerifyReport) error {
	rowsBefore, err := readArchiveObjects(ctx, db, src.archive)
	if err != nil {
		return err
	}
	var missing []string
	for _, prefix := range []string{changelogfile.ArchivePrefix(src.repository, src.archive), changelogfile.ArchiveManifestsPrefix(src.repository, src.archive)} {
		s.storeRead("unaccounted", prefix)
		listed, err := s.archive.List(ctx, prefix)
		if err != nil {
			return fmt.Errorf("%w: %w", errArchiveUnreadable, err)
		}
		for _, o := range listed {
			name := strings.TrimPrefix(o.Key, prefix)
			if _, ok := rowsBefore[name]; !ok && name != src.name && name != changelogfile.DeletedMark {
				missing = append(missing, name)
			}
		}
	}
	if len(missing) == 0 {
		report.ArchiveUnaccounted = 0
		return nil
	}
	rowsAfter, err := readArchiveObjects(ctx, db, src.archive)
	if err != nil {
		return err
	}
	n := 0
	for _, name := range missing {
		if _, ok := rowsAfter[name]; !ok {
			n++
		}
	}
	report.ArchiveUnaccounted = n
	return nil
}

// storedBlob is one `stored` blob manifest: the digest that is its id and
// the size its properties claim, -1 when they claim none.
type storedBlob struct {
	digest string
	size   int64
}

// storedBlobs lists the live `stored` blob manifests, by digest. Only that
// status promises bytes (0030): a `pending` manifest is an upload that did
// not finish, and the sweep's to collect.
func storedBlobs(ctx context.Context, q dbx) ([]storedBlob, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, COALESCE((props ->> $1)::bigint, -1) FROM records
		WHERE kind = $2 AND deleted_at IS NULL AND states ->> $3 = $4 ORDER BY id`,
		blobPropSize, kindBlob, blobStateStatus, string(substrate.BlobStored))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []storedBlob
	for rows.Next() {
		var b storedBlob
		if err := rows.Scan(&b.digest, &b.size); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// verifyBlobs reads every `stored` blob's bytes out of the store and hashes
// them against the digest that names them. A store that cannot be reached at
// all is one finding and ends the walk, not one finding per blob.
func (s *service) verifyBlobs(ctx context.Context, db dbx, repo Repository, report *VerifyReport, found func(string)) error {
	blobs, err := storedBlobs(ctx, db)
	if err != nil {
		return err
	}
	if len(blobs) == 0 {
		return nil
	}
	store, err := s.blobs.Repository(repo.ID)
	if err != nil {
		return err
	}
	for _, b := range blobs {
		report.Blobs++
		n, digest, err := hashBlob(ctx, store, b.digest)
		switch {
		case errors.Is(err, blobbytes.ErrNotStored):
			var stillStored bool
			if rerr := db.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM records WHERE kind = $1 AND id = $2 AND deleted_at IS NULL AND states ->> $3 = $4)`,
				kindBlob, b.digest, blobStateStatus, string(substrate.BlobStored)).Scan(&stillStored); rerr != nil {
				return rerr
			}
			if !stillStored {
				report.Blobs--
				continue
			}
			found(fmt.Sprintf("blob %s: the manifest is stored and the blob store holds no bytes", b.digest))
			continue
		case err != nil:
			found(fmt.Sprintf("blob %s: reading the blob store: %v", b.digest, err))
			return nil
		}
		report.BlobBytes += n
		if digest != b.digest {
			found(fmt.Sprintf("blob %s: the stored bytes hash to %s", b.digest, digest))
			continue
		}
		if b.size >= 0 && n != b.size {
			found(fmt.Sprintf("blob %s: %d bytes stored, the manifest says %d", b.digest, n, b.size))
		}
	}
	return nil
}

// hashBlob streams one blob out of the store and returns its length and the
// digest of what it read.
func hashBlob(ctx context.Context, store blobbytes.Store, digest string) (int64, string, error) {
	rc, err := store.Open(ctx, digest)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, rc)
	if err != nil {
		return 0, "", err
	}
	return n, substrate.BlobDigestPrefix + hex.EncodeToString(h.Sum(nil)), nil
}

// verifySecretRefs walks every secret-typed property of every live record
// and holds each reference it finds to the sealed rows. The kinds come from
// the repository's own declaration rows, as a replay loads them, so a
// property the repository declares secret is checked whatever package it is
// in. A value that is not an engine-minted ref (`secret:`, `auth:`) is a
// plaintext, which references nothing. References only in historical payloads
// are not walked: rotation deletes their rows and files on purpose.
func (s *service) verifySecretRefs(ctx context.Context, db *sql.DB, repo Repository, report *VerifyReport, found func(string)) error {
	bare := s.bareDataset(repo, db)
	if err := bare.loadDeclarationsForReplay(ctx, db); err != nil {
		return err
	}
	for _, ty := range bare.registry().Kinds() {
		for _, name := range ty.PropOrder {
			p := ty.Props[name]
			if p.Datatype != vocabulary.DatatypeSecret {
				continue
			}
			q := `SELECT r.id, r.props ->> $1, EXISTS (SELECT 1 FROM sealed s WHERE s.ref = r.props ->> $1) FROM records r
			       WHERE r.kind = $2 AND r.deleted_at IS NULL AND jsonb_typeof(r.props -> $1) = 'string' ORDER BY r.id`
			if p.Repeated {
				q = `SELECT r.id, v.val, EXISTS (SELECT 1 FROM sealed s WHERE s.ref = v.val) FROM records r
				     CROSS JOIN LATERAL jsonb_array_elements_text(r.props -> $1) AS v(val)
				     WHERE r.kind = $2 AND r.deleted_at IS NULL AND jsonb_typeof(r.props -> $1) = 'array' ORDER BY r.id`
			}
			rows, err := db.QueryContext(ctx, q, name, ty.Identity)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, value string
				var hasSealed bool
				if err := rows.Scan(&id, &value, &hasSealed); err != nil {
					_ = rows.Close()
					return err
				}
				if !strings.HasPrefix(value, secretRefPrefix) && !strings.HasPrefix(value, sealedAuthPrefix) {
					continue
				}
				report.SecretRefs++
				if !hasSealed {
					found(fmt.Sprintf("secret %s: %s %s names it in %s and the sealed table has no row for it", value, ty.Identity, id, name))
				}
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
		}
	}
	return nil
}

// verifyUnheldSealed names every sealed row that no live or tombstoned
// record holds (credentials.go sealedUnheld): the material nothing reads,
// which a purge before #236 left and the writable open and the GC sweep
// erase.
func verifyUnheldSealed(ctx context.Context, db dbx, report *VerifyReport, found func(string)) error {
	unheld, err := db.QueryContext(ctx, `
		SELECT s.ref, s.record_kind, s.record_id
		FROM sealed s
		WHERE `+sealedUnheld+` ORDER BY s.ref`)
	if err != nil {
		return err
	}
	defer func() { _ = unheld.Close() }()
	for unheld.Next() {
		var ref, kind, id string
		if err := unheld.Scan(&ref, &kind, &id); err != nil {
			return err
		}
		report.SealedOrphans++
		found(fmt.Sprintf("sealed %s (%s %s): an orphan: no live or tombstoned record holds the ref, so nothing reads the material",
			ref, kind, id))
	}
	return unheld.Err()
}

// verifySealedOpen opens every sealed row under the repository's DEK, the
// way a read of the record would, and names each that does not open. It runs
// only under a credential key, since the DEK is wrapped under it; a
// repository with no DEK yet (never opened by a keyed server) has nothing to
// open under.
func (s *service) verifySealedOpen(repo Repository, rows map[string]changelogfile.SealedRecord, report *VerifyReport, found func(string)) {
	if len(s.credKey) == 0 || len(repo.DEK) == 0 || len(rows) == 0 {
		return
	}
	dek, err := s.unwrapDEK(repo.DEK, repo.ID, repo.DEKKeyID)
	if err != nil {
		found(fmt.Sprintf("sealed: the repository's DEK does not open, so no sealed file can: %v", err))
		return
	}
	for _, ref := range sortedKeys(rows) {
		f := rows[ref]
		if _, err := openRepoPayload(f.Payload, dek, sealedAAD(f.Ref, f.RecordKind, f.RecordID)); err != nil {
			found(fmt.Sprintf("sealed %s (%s %s): does not open under the DEK: %v", f.Ref, f.RecordKind, f.RecordID, err))
			continue
		}
		report.SealedOpened++
	}
}

// checksumRow is one stored entry with its stamped checksum.
type checksumRow struct {
	entry pendingEntry
	hash  []byte
}

// verifyReplayable holds every merge and split line to the predicate a
// replay holds it to (fold.go foldRefuses), reading those lines alone via the
// partial changelog_pair_idx index, in pages, payload and all.
func verifyReplayable(ctx context.Context, db dbx, upTo int64, found func(string)) error {
	var after int64
	for after < upTo {
		page, err := queryChecksumRows(ctx, db, `WHERE op IN ('merge', 'split') AND seq > $1 AND seq <= $2 ORDER BY seq LIMIT $3`,
			after, upTo, rebuildBatch)
		if err != nil {
			return err
		}
		if len(page) == 0 {
			return nil
		}
		for _, row := range page {
			after = row.entry.Seq
			ch, err := changeOfEntry(row.entry.fileEntry())
			switch {
			case err != nil:
				found(fmt.Sprintf("seq %d: a %s line a replay cannot read: %v", row.entry.Seq, row.entry.Op, err))
			case foldRefuses(ch):
				found(fmt.Sprintf("seq %d: a %s line with no resync, which a replay refuses, so the repository can be neither rebuilt nor restored from its archive. "+
					"A permanent delete on a build of main before the fix for #1460 could leave one (decision 0331), and the backup taken before that delete restores the repository: "+
					"find where this line came from before acting on it", row.entry.Seq, row.entry.Op))
			}
		}
	}
	return nil
}

// scanChecksumPage reads one page of entries with their stored checksum, over
// any pool: every column the checksum covers, with the payload as stored
// text.
func scanChecksumPage(ctx context.Context, db dbx, after int64, limit int) ([]checksumRow, error) {
	return queryChecksumRows(ctx, db, `WHERE seq > $1 ORDER BY seq LIMIT $2`, after, limit)
}

func scanChecksumPageUpTo(ctx context.Context, db dbx, after, upTo int64, limit int) ([]checksumRow, error) {
	return queryChecksumRows(ctx, db, `WHERE seq > $1 AND seq <= $2 ORDER BY seq LIMIT $3`, after, upTo, limit)
}

// queryChecksumRows reads the changelog rows tail selects, each as its line.
func queryChecksumRows(ctx context.Context, db dbx, tail string, args ...any) ([]checksumRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT seq, ts, actor, on_behalf_of, principal, op, record_id, kind, payload::text, caused_by, txn, hash FROM changelog `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []checksumRow
	for rows.Next() {
		var r checksumRow
		var ts time.Time
		var causedBy, txn sql.NullInt64
		if err := rows.Scan(&r.entry.Seq, &ts, &r.entry.Actor, &r.entry.OnBehalfOf, &r.entry.Token, &r.entry.Op, &r.entry.RecordID,
			&r.entry.Kind, &r.entry.PayloadText, &causedBy, &txn, &r.hash); err != nil {
			return nil, err
		}
		r.entry.TS = ts.UTC()
		r.entry.CausedBy, r.entry.CausedByOK = causedBy.Int64, causedBy.Valid
		// NULL on a row v0.46.0 or v0.47.0 stamped: no boundary was recorded,
		// and the line is written without one (changelogfile.LineFormat).
		r.entry.Txn = txn.Int64
		out = append(out, r)
	}
	return out, rows.Err()
}

// scanStampPage is scanChecksumPage for a reader of the stamps alone: each
// row's seq, txn and stamped checksum, and no payload, which is most of what
// a row weighs.
func scanStampPage(ctx context.Context, db dbx, after int64, limit int) ([]checksumRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT seq, txn, hash FROM changelog WHERE seq > $1 ORDER BY seq LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	return scanStampRows(rows)
}

func scanStampPageUpTo(ctx context.Context, db dbx, after, upTo int64, limit int) ([]checksumRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT seq, txn, hash FROM changelog WHERE seq > $1 AND seq <= $2 ORDER BY seq LIMIT $3`, after, upTo, limit)
	if err != nil {
		return nil, err
	}
	return scanStampRows(rows)
}

func scanStampRows(rows *sql.Rows) ([]checksumRow, error) {
	defer func() { _ = rows.Close() }()
	var out []checksumRow
	for rows.Next() {
		var r checksumRow
		var txn sql.NullInt64
		if err := rows.Scan(&r.entry.Seq, &txn, &r.hash); err != nil {
			return nil, err
		}
		r.entry.Txn = txn.Int64
		out = append(out, r)
	}
	return out, rows.Err()
}

func readRewriteCounter(ctx context.Context, db dbx) (int64, error) {
	var rewrite int64
	err := db.QueryRowContext(ctx, `
		SELECT greatest(
			coalesce((SELECT rewrites FROM archive_records), 0),
			coalesce((SELECT max(rewrite) FROM archive_rewritten), 0))`).Scan(&rewrite)
	return rewrite, err
}

// findCompactedUpTo finds the highest seq in (lowExclusive, highInclusive]
// holding a compaction state or ledger entry, walking backwards in bounded
// pages so uncompacted histories are scanned only in short queries when a gap
// actually occurs.
func findCompactedUpTo(ctx context.Context, db dbx, lowExclusive, highInclusive int64) (int64, error) {
	for hi := highInclusive; hi > lowExclusive; {
		lo := max(lowExclusive, hi-verifyTableBatch)
		var seq int64
		err := db.QueryRowContext(ctx, `
			SELECT coalesce(max(seq), 0) FROM changelog
			WHERE seq > $1 AND seq <= $2
			  AND jsonb_path_exists(payload, '$.fold[*] ? (@.kind == "state" || @.kind == "ledger")')`,
			lo, hi).Scan(&seq)
		if err != nil {
			return 0, err
		}
		if seq > 0 {
			return seq, nil
		}
		hi = lo
	}
	return 0, nil
}

// recheckOpenTxn checks whether a transaction that appeared open across a page
// boundary at startSeq..endSeq frames cleanly and closes at or before endSeq,
// which happens when a concurrent compaction re-frames that range mid-walk.
func recheckOpenTxn(ctx context.Context, db dbx, startSeq, endSeq int64) (bool, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT seq, txn, hash FROM changelog WHERE seq >= $1 AND seq <= $2 ORDER BY seq`, startSeq, endSeq)
	if err != nil {
		return false, err
	}
	page, err := scanStampRows(rows)
	if err != nil {
		return false, err
	}
	var openTxn int64
	for _, row := range page {
		switch txn := row.entry.Txn; {
		case txn == 0 || txn < row.entry.Seq:
			return false, nil
		case openTxn != 0 && txn != openTxn:
			return false, nil
		case txn == row.entry.Seq:
			openTxn = 0
		default:
			openTxn = txn
		}
	}
	return openTxn == 0, nil
}
