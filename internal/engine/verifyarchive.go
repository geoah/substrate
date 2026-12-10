package engine

// Offline verification of an archive directly from its store (directory or S3)
// with zero Postgres connections. It validates the manifest, every sealed
// object (and opens them when SUBSTRATE_CREDENTIAL_KEY is supplied), every
// spooled request, every archived blob's digest, and every piece's whole-file
// SHA-256 and line checksums/framing up to headSum. When run beside a live
// server publishing to the store, a reading overtaken by a new manifest retries
// up to verifyArchiveAttempts times while keeping archiveProofs across retries.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// VerifyArchiveOptions tunes VerifyArchive.
type VerifyArchiveOptions struct {
	// ArchiveID restricts verification to one archive under the repository;
	// empty verifies the newest restorable archive.
	ArchiveID string
	// CredentialKey, when set (base64 of 32 bytes, SUBSTRATE_CREDENTIAL_KEY),
	// unwraps the manifest's DEK and opens every sealed object to prove its
	// ciphertext is valid under it.
	CredentialKey string
	// Logger receives periodic progress lines on long walks; nil uses
	// slog.Default.
	Logger *slog.Logger
}

// ArchiveVerifyReport is what an offline verification of an archive saw.
type ArchiveVerifyReport struct {
	Repository   string        `json:"repository"`
	Authority    string        `json:"authority,omitempty"`
	Store        string        `json:"store"`
	ArchiveID    string        `json:"archiveId,omitempty"`
	Manifest     string        `json:"manifest,omitempty"`
	Epoch        int64         `json:"epoch,omitempty"`
	Head         int64         `json:"head"`
	HeadHash     string        `json:"headHash,omitempty"`
	Entries      int64         `json:"entries"`
	Pieces       int           `json:"pieces"`
	Sealed       int           `json:"sealed"`
	SealedOpened int           `json:"sealedOpened"`
	Spool        int           `json:"spool"`
	Blobs        int           `json:"blobs"`
	BlobBytes    int64         `json:"blobBytes"`
	Findings     []string      `json:"findings,omitempty"`
	Truncated    bool          `json:"truncated,omitempty"`
	OK           bool          `json:"ok"`
	Took         time.Duration `json:"took"`
}

type verifiedPieceSummary struct {
	entries int64
	lastSeq int64
	lastSum [32]byte
}

// VerifyArchive verifies one repository's archive directly in store without
// connecting to Postgres. Findings land in the report, not in the error: the
// error is for invalid arguments or an unreachable store.
func VerifyArchive(ctx context.Context, store archive.Store, repositoryID string, opts VerifyArchiveOptions) (ArchiveVerifyReport, error) {
	started := time.Now()
	if store == nil {
		return ArchiveVerifyReport{}, errNoArchive
	}
	if !vocabulary.ValidRepositoryID(repositoryID) {
		return ArchiveVerifyReport{}, fmt.Errorf("%w: %q is not a repository id", substrate.ErrValidation, repositoryID)
	}
	if opts.ArchiveID != "" && !changelogfile.ValidArchiveID(opts.ArchiveID) {
		return ArchiveVerifyReport{}, fmt.Errorf("%w: %q is not an archive id", substrate.ErrValidation, opts.ArchiveID)
	}
	credKey, err := deriveCredentialKey(opts.CredentialKey)
	if err != nil {
		return ArchiveVerifyReport{}, err
	}
	store = archive.Bounded(store, archive.DefaultCallTimeout, archive.DefaultIdleTimeout)
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}

	report := ArchiveVerifyReport{
		Repository: repositoryID,
		Store:      store.String(),
		ArchiveID:  opts.ArchiveID,
	}
	addReportFinding := func(f string) {
		if len(report.Findings) >= verifyFindingCap {
			report.Truncated = true
			return
		}
		report.Findings = append(report.Findings, f)
	}

	proofs := newArchiveProofs()
	openedSealed := map[string]bool{}
	blobSizes := map[string]int64{}
	pieceMeta := map[string]verifiedPieceSummary{}

	var (
		part     ArchiveVerifyReport
		findings []string
		moved    bool
	)
	for attempt := 1; ; attempt++ {
		moved = false
		part = ArchiveVerifyReport{
			Repository: repositoryID,
			Store:      store.String(),
			ArchiveID:  opts.ArchiveID,
		}
		findings = nil
		sawMissing := false
		addFinding := func(f string) {
			findings = append(findings, f)
		}

		listed, err := listArchives(ctx, store, repositoryID)
		if err != nil {
			return report, err
		}
		archiveID, manifestName, selErr := selectArchiveManifest(listed, repositoryID, opts.ArchiveID)
		if selErr != nil {
			addFinding(selErr.Error())
			break
		}
		part.ArchiveID, part.Manifest = archiveID, manifestName

		src, err := openArchiveManifest(ctx, store, repositoryID, archiveID, manifestName, false, nil)
		if errors.Is(err, archive.ErrNotFound) {
			sawMissing = true
			addFinding(fmt.Sprintf("archive: manifest %s/%s disappeared while reading", archiveID, manifestName))
		} else if err != nil {
			addFinding(fmt.Sprintf("archive: manifest %s/%s does not read: %v", archiveID, manifestName, err))
			break
		}

		if src != nil {
			part.Authority = src.manifest.Authority
			part.Epoch = src.manifest.Epoch
			part.Head = src.Head()
			part.HeadHash = strings.TrimPrefix(src.manifest.HeadSum, "sha256:")
			part.Pieces = len(src.chain)
			part.Sealed = len(src.manifest.Sealed)
			part.Spool = len(src.manifest.Spool)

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

			verifyOfflineSealed(ctx, store, repositoryID, credKey, src, &part, addFinding, &sawMissing, proofs, openedSealed)
			verifyOfflineSpool(ctx, store, src, addFinding, &sawMissing, proofs)

			if missing := src.manifest.MissingBlobs; len(missing) > 0 {
				addFinding(fmt.Sprintf("archive: %d blob(s) the records hold are not in it, their bytes lost on this server: %s",
					len(missing), strings.Join(missing[:min(len(missing), 5)], ", ")))
			}
			if pending := src.manifest.PendingBlobs; len(pending) > 0 {
				addFinding(fmt.Sprintf("archive: %d blob(s) the records hold are not copied yet; the next passes copy them", len(pending)))
			}

			if err := verifyOfflineBlobs(ctx, store, src, &part, addFinding, proofs, blobSizes); err != nil {
				return report, err
			}
			if err := verifyOfflinePieces(ctx, store, src, &part, addFinding, &sawMissing, proofs, pieceMeta, log); err != nil {
				return report, err
			}
		}

		if !sawMissing {
			break
		}
		nowListed, lerr := listArchives(ctx, store, repositoryID)
		if lerr != nil {
			return report, lerr
		}
		nowArchive, nowManifest, nowErr := selectArchiveManifest(nowListed, repositoryID, opts.ArchiveID)
		if nowErr != nil || (nowArchive == archiveID && nowManifest == manifestName) {
			break
		}
		moved = true
		if attempt == verifyArchiveAttempts {
			findings = []string{fmt.Sprintf("archive: not verified: a pass published under each of %d readings of the archive; run verify again", attempt)}
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	report = part
	for _, d := range proofs.damages {
		if !moved && !proofs.selects(d) {
			continue
		}
		addReportFinding(d.finding)
	}
	for _, f := range findings {
		addReportFinding(f)
	}
	report.OK = len(report.Findings) == 0
	report.Took = time.Since(started)
	return report, nil
}

func selectArchiveManifest(listed archiveListing, repositoryID, archiveID string) (string, string, error) {
	if archiveID == "" {
		aid, name, err := restorable(listed)
		if errors.Is(err, archive.ErrNotFound) {
			return "", "", fmt.Errorf("archive: the store holds no archive for repository %s", repositoryID)
		}
		if err != nil {
			return "", "", fmt.Errorf("archive: %w", err)
		}
		return aid, name, nil
	}
	l := listed[archiveID]
	if l == nil {
		return "", "", fmt.Errorf("archive: the store holds no archive %s for repository %s", archiveID, repositoryID)
	}
	if l.deleted {
		return "", "", fmt.Errorf("archive: archive %s carries a deletion mark", archiveID)
	}
	tops := l.tops()
	if len(tops) == 0 {
		return "", "", fmt.Errorf("archive: archive %s holds no manifest", archiveID)
	}
	if len(tops) > 1 {
		return "", "", fmt.Errorf("archive: archive %s holds %d manifests of its highest epoch, and no restore chooses between them", archiveID, len(tops))
	}
	return archiveID, tops[0], nil
}

func verifyOfflineSealed(
	ctx context.Context,
	store archive.Store,
	repositoryID string,
	credKey []byte,
	src *archiveSource,
	report *ArchiveVerifyReport,
	addFinding func(string),
	sawMissing *bool,
	proofs *archiveProofs,
	openedSealed map[string]bool,
) {
	var dek []byte
	if len(credKey) > 0 && len(src.manifest.DEK) > 0 {
		svc := &service{credKey: credKey, credKeyID: hostKeyID(credKey)}
		var err error
		dek, err = svc.unwrapDEK(src.manifest.DEK, repositoryID, src.manifest.DEKKeyID)
		if err != nil {
			addFinding(fmt.Sprintf("sealed: the repository's DEK does not open, so no sealed object can: %v", err))
			dek = nil
		}
	}
	for _, ref := range sortedKeys(src.manifest.Sealed) {
		name := src.manifest.Sealed[ref]
		key := src.objectKey(name)
		if proofs.damaged[key] {
			continue
		}
		if proofs.whole[key] {
			if openedSealed[key] {
				report.SealedOpened++
			}
			continue
		}
		sum, _, ok := changelogfile.ParseSealedObjectName(ref, name)
		if !ok {
			addFinding(fmt.Sprintf("archive: the sealed value %s the manifest selects: %v", ref, fmt.Errorf("%w: %q", changelogfile.ErrManifestFormat, name)))
			continue
		}
		data, err := archive.ReadAll(ctx, store, key)
		if errors.Is(err, archive.ErrNotFound) {
			data, err = archive.ReadAll(ctx, store, key)
		}
		if err != nil {
			if errors.Is(err, archive.ErrNotFound) {
				*sawMissing = true
			}
			addFinding(fmt.Sprintf("archive: the sealed value %s the manifest selects: %v", ref, err))
			continue
		}
		rec, err := changelogfile.DecodeSealedVersion(ref, sum, data)
		if err != nil {
			proofs.damage(key, fmt.Sprintf("archive: the sealed value %s the manifest selects: %v", ref, err))
			continue
		}
		if dek != nil {
			if _, err := openRepoPayload(rec.Payload, dek, sealedAAD(rec.Ref, rec.RecordKind, rec.RecordID)); err != nil {
				proofs.damage(key, fmt.Sprintf("sealed %s (%s %s): does not open under the DEK: %v", rec.Ref, rec.RecordKind, rec.RecordID, err))
				continue
			}
			openedSealed[key] = true
			report.SealedOpened++
		}
		proofs.whole[key] = true
	}
}

func verifyOfflineSpool(ctx context.Context, store archive.Store, src *archiveSource, addFinding func(string), sawMissing *bool, proofs *archiveProofs) {
	for _, name := range src.manifest.Spool {
		key := src.objectKey(name)
		if proofs.whole[key] {
			continue
		}
		if _, _, ok := changelogfile.ParseSpoolObjectName(name); !ok {
			addFinding(fmt.Sprintf("archive: the spooled request %s the manifest selects: %v", name, changelogfile.ErrManifestFormat))
			continue
		}
		data, err := archive.ReadAll(ctx, store, key)
		if errors.Is(err, archive.ErrNotFound) {
			data, err = archive.ReadAll(ctx, store, key)
		}
		if err != nil {
			if errors.Is(err, archive.ErrNotFound) {
				*sawMissing = true
			}
			addFinding(fmt.Sprintf("archive: the spooled request %s the manifest selects: %v", name, err))
			continue
		}
		_ = data
		proofs.whole[key] = true
	}
}

func verifyOfflineBlobs(
	ctx context.Context,
	store archive.Store,
	src *archiveSource,
	report *ArchiveVerifyReport,
	addFinding func(string),
	proofs *archiveProofs,
	blobSizes map[string]int64,
) error {
	prefix := changelogfile.ArchivePrefix(src.repository, src.archive)
	listed, err := store.List(ctx, prefix+changelogfile.BlobsSubdir+"/")
	if err != nil {
		addFinding(fmt.Sprintf("archive: not verified: the blobs cannot be listed: %v", err))
		return nil
	}
	proofs.listedBlobs = true
	type blobResult struct {
		notFound bool
		err      error
		badBytes bool
		size     int64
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
	results := make([]blobResult, len(listed))
	runPool(ctx, verifyBlobWorkers, len(toCheck), func(ctx context.Context, idx int) {
		o := listed[toCheck[idx]]
		digest, _, _ := changelogfile.ParseBlobObjectName(strings.TrimPrefix(o.Key, prefix))
		rc, err := store.Get(ctx, o.Key)
		if errors.Is(err, archive.ErrNotFound) {
			results[toCheck[idx]] = blobResult{notFound: true}
			return
		}
		if err != nil {
			results[toCheck[idx]] = blobResult{err: fmt.Errorf("archive: blob %s: %w", o.Key, err)}
			return
		}
		h := sha256.New()
		n, err := io.Copy(h, rc)
		_ = rc.Close()
		if err != nil {
			results[toCheck[idx]] = blobResult{err: fmt.Errorf("archive: blob %s does not read: %w", o.Key, err)}
			return
		}
		if substrate.BlobDigestPrefix+hex.EncodeToString(h.Sum(nil)) != digest {
			results[toCheck[idx]] = blobResult{badBytes: true}
			return
		}
		results[toCheck[idx]] = blobResult{size: n}
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	held := make(map[string]bool, len(listed))
	for i, o := range listed {
		digest, _, ok := changelogfile.ParseBlobObjectName(strings.TrimPrefix(o.Key, prefix))
		if !ok || proofs.damaged[o.Key] {
			continue
		}
		if !proofs.whole[o.Key] {
			res := results[i]
			switch {
			case res.notFound:
				continue
			case res.err != nil:
				addFinding(res.err.Error())
				continue
			case res.badBytes:
				proofs.damageOf(o.Key, true, fmt.Sprintf("archive: blob %s holds other bytes than its digest names", o.Key))
				continue
			}
			proofs.whole[o.Key] = true
			blobSizes[o.Key] = res.size
		}
		if !held[digest] {
			report.Blobs++
			report.BlobBytes += blobSizes[o.Key]
		}
		held[digest] = true
	}
	return nil
}

func verifyOfflinePieces(
	ctx context.Context,
	store archive.Store,
	src *archiveSource,
	report *ArchiveVerifyReport,
	addFinding func(string),
	sawMissing *bool,
	proofs *archiveProofs,
	pieceMeta map[string]verifiedPieceSummary,
	log *slog.Logger,
) error {
	if len(src.chain) == 0 && src.Head() > 0 {
		addFinding(fmt.Sprintf("archive: the manifest head is seq %d, but its chain holds no pieces", src.Head()))
		return nil
	}
	prog := &progress{log: log, walk: "verifying the archive", attrs: []any{"repository", src.repository, "archive", src.archive}, every: progressEvery, last: time.Now()}
	for start := 0; start < len(src.chain); {
		if len(proofs.damages) >= verifyFindingCap {
			return nil
		}
		var batch []int
		for j := start; j < len(src.chain) && len(batch) < verifyPieceWindow; j++ {
			pj := src.chain[j]
			keyJ := pj.Key + "@" + src.sums[pj.Key]
			if proofs.whole[keyJ] || proofs.damaged[keyJ] {
				continue
			}
			batch = append(batch, j)
		}
		res := make([]verifiedPiece, len(batch))
		if len(batch) > 0 {
			runPool(ctx, verifyPieceWorkers, len(batch), func(ctx context.Context, idx int) {
				pj := src.chain[batch[idx]]
				res[idx] = verifyPieceStream(ctx, store, pj, src.sums[pj.Key], false)
			})
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		byIdx := make(map[int]verifiedPiece, len(batch))
		for idx, j := range batch {
			byIdx[j] = res[idx]
		}
		end := len(src.chain)
		if len(batch) > 0 {
			end = batch[len(batch)-1] + 1
		}
		for i := start; i < end; i++ {
			p := src.chain[i]
			key := p.Key + "@" + src.sums[p.Key]
			if proofs.damaged[key] {
				continue
			}
			if !proofs.whole[key] {
				vp := byIdx[i]
				if vp.readErr != nil {
					if errors.Is(vp.readErr, archive.ErrNotFound) {
						*sawMissing = true
					}
					addFinding(fmt.Sprintf("archive: %s: %v", p.Key, vp.readErr))
					continue
				}
				if vp.sumBad {
					proofs.damage(key, fmt.Sprintf("archive: %s is not the piece its manifest selects", p.Key))
					continue
				}
				if vp.parseErr != nil {
					proofs.damage(key, fmt.Sprintf("archive: %s: %v", p.Key, vp.parseErr))
					continue
				}
				proofs.whole[key] = true
				pieceMeta[key] = verifiedPieceSummary{entries: vp.count, lastSeq: vp.lastSeq, lastSum: vp.lastSum}
			}
			meta := pieceMeta[key]
			report.Entries += meta.entries
			if i == len(src.chain)-1 && src.Head() > 0 {
				gotSum := changelogfile.SumText(meta.lastSum)
				if meta.lastSeq != src.Head() || gotSum != src.manifest.HeadSum {
					addFinding(fmt.Sprintf("archive: %s ends at seq %d (%s), manifest head is seq %d (%s)",
						p.Key, meta.lastSeq, gotSum, src.Head(), src.manifest.HeadSum))
				}
			}
			prog.tick(changelogfile.Position{Seq: p.Last})
		}
		start = end
	}
	return nil
}
