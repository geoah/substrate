package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/geoah/substrate/internal/blobbytes"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// BlobUploadGrace is the unreferenced-upload grace: a freshly
// stored blob is not GC-collectable until it has had this long to become
// referenced by a follow-up record write. It closes the window between
// PUT /blobs returning and the caller's separate reference write, during which
// the blob is legitimately unreferenced but must not be reaped. Production
// keeps the default; tests set it (0 for immediate collection).
var BlobUploadGrace = time.Minute

// blobLockKey is the per-digest advisory-lock key. One lock is
// taken SHARED by blob-ref validation (an uncommitted reference), and EXCLUSIVE
// by blob upload and blob collection — so GC can never delete a digest a
// still-uncommitted write is validating, and an upload never races a sweep.
func blobLockKey(digest string) string { return "blob|" + digest }

// kindBlob is the shipped blob manifest type: the metadata half of the
// content-addressed store. The bytes live in the `blobs` byte
// table; this record is their manifest, keyed by the same digest.
const kindBlob = "substrate.reamde.dev/core/blob"

// The blob record's manifest property names.
const (
	blobPropDigest    = "digest"
	blobPropSize      = "size"
	blobPropName      = "name"
	blobPropMediaType = "mediaType"
	blobPropCreatedBy = "createdBy"
	blobStateStatus   = "status"
)

// maxBlobNameLen bounds the display name. A name is metadata on a row that
// also holds the bytes; it is a filename, not a document.
const maxBlobNameLen = 255

// reBlobDigest matches a blob digest — the fixed prefix plus 64 lowercase hex
// characters (a sha-256). It is both the wire form and the blob record's id.
var reBlobDigest = regexp.MustCompile(`^blob-sha256-[0-9a-f]{64}$`)

// validBlobDigest reports whether s is a well-formed blob digest.
func validBlobDigest(s string) bool { return reBlobDigest.MatchString(s) }

// blobDigest derives the content-addressed digest of data.
func blobDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return substrate.BlobDigestPrefix + hex.EncodeToString(sum[:])
}

// PutBlob stores bytes in the repository's content-addressed byte store, deriving
// (or verifying) their digest, and mints/settles the blob record manifest with
// status=stored. Dedup is by construction: the same bytes always yield the same
// digest, so a re-store is a no-op on the bytes and on the manifest. When
// wantDigest is non-empty, the derived digest must equal it (a client that
// addressed PUT /blobs/{digest}); a mismatch is a validation error. What the
// caller SAYS about the bytes — up.Name, up.MediaType — is optional and
// descriptive; the digest is the identity, so neither field takes part in
// dedup and neither displaces what a first upload already said.
func (ds *dataset) PutBlob(ctx context.Context, actor substrate.Actor, up substrate.BlobUpload, data []byte, wantDigest string) (*substrate.BlobInfo, error) {
	digest := blobDigest(data)
	if wantDigest != "" && wantDigest != digest {
		return nil, fmt.Errorf("%w: digest mismatch — the bytes hash to %s, not %s", substrate.ErrValidation, digest, wantDigest)
	}
	name, err := checkBlobName(up.Name)
	if err != nil {
		return nil, err
	}
	store, err := ds.blobBytes()
	if err != nil {
		return nil, err
	}
	return ds.putBlobBytes(ctx, actor, store, digest, name, up.MediaType, data)
}

// putBlobBytes is the blob store path, where the bytes and the manifest
// cannot commit together. It runs in three steps, and the order is the whole
// design:
//
//  1. Under the digest lock, a manifest at `pending` — the intent, recorded in
//     Postgres before a byte is written. It is what makes a crash cheap: the
//     sweep collects an unreferenced pending manifest already, so nothing has
//     to enumerate the store to discover an orphan.
//  2. The bytes, outside any transaction. Idempotent by digest.
//  3. Under the digest lock again, the manifest to `stored`, whose guard
//     probes the store for the bytes.
//
// A crash after 1 leaves a pending manifest and no bytes; a crash after 2
// leaves a pending manifest and an object nothing points at. Both collapse to
// the same collectable state, and in neither does a reader see a `stored`
// manifest whose bytes are missing, because only step 3 writes that word and
// only with the bytes already durable.
func (ds *dataset) putBlobBytes(ctx context.Context, actor substrate.Actor, store blobbytes.Store, digest, name, mediaType string, data []byte) (*substrate.BlobInfo, error) {
	size := int64(len(data))
	var auth blobRecordMeta
	err := ds.inTx(ctx, actor, true, func(t *txn) error {
		if err := t.lockKey(blobLockKey(digest)); err != nil {
			return err
		}
		a, exists, err := t.authoritativeBlobMeta(digest, name, mediaType, size)
		if err != nil {
			return err
		}
		auth = a
		if exists {
			// Either a stored manifest (this is a dedup PUT) or one created
			// ahead of the upload; step 3 settles whichever it is.
			return nil
		}
		return t.mintPendingBlobRecord(actor, digest, name, mediaType)
	})
	if err != nil {
		return nil, err
	}

	if err := ensureBlobBytes(ctx, store, digest, data); err != nil {
		return nil, err
	}

	err = ds.inTx(ctx, actor, true, func(t *txn) error {
		if err := t.lockKey(blobLockKey(digest)); err != nil {
			return err
		}
		return t.settleBlobRecord(actor, digest, auth.size, auth.name, auth.mediaType)
	})
	if err != nil {
		return nil, err
	}
	return &substrate.BlobInfo{
		Digest: digest, Size: auth.size, Name: auth.name,
		MediaType: auth.mediaType, Status: substrate.BlobStored,
	}, nil
}

// ensureBlobBytes writes data under digest unless the store holds it. Bytes
// already there are the bytes data holds, since the digest is the content, so
// nothing is re-stored; the probe also heals a manifest whose object went
// missing, by putting them back.
func ensureBlobBytes(ctx context.Context, store blobbytes.Store, digest string, data []byte) error {
	held, err := store.Exists(ctx, digest)
	if err != nil {
		return fmt.Errorf("substrate/engine: probe blob bytes: %w", err)
	}
	if held {
		return nil
	}
	if err := store.Put(ctx, digest, int64(len(data)), bytes.NewReader(data)); err != nil {
		return fmt.Errorf("substrate/engine: store blob bytes: %w", err)
	}
	return nil
}

// stagedBlobs is the blob store path for a writer that commits the manifests
// in a transaction it already has to open (webhooks.go admitWebhook), so the
// blobs cost it no transaction of their own: stage writes the bytes, outside
// any transaction and lock, and settle records each manifest at `stored`
// inside the caller's transaction. There is no `pending` manifest in between.
// A crash after stage leaves objects no manifest names, which no read
// resolves and the orphan sweep removes once they are older than
// BlobUploadGrace (blobOrphanSweep).
type stagedBlobs struct {
	ds    *dataset
	actor substrate.Actor
	store blobbytes.Store
	blobs map[string]stagedBlob
}

// stagedBlob is one staged blob: its bytes, kept for settle, and what the
// stager said about them.
type stagedBlob struct {
	data      []byte
	name      string
	mediaType string
}

// stageBlobs starts a staging whose manifests name actor as their creator.
func (ds *dataset) stageBlobs(actor substrate.Actor) *stagedBlobs {
	return &stagedBlobs{ds: ds, actor: actor, blobs: map[string]stagedBlob{}}
}

// stage writes data's bytes and returns their digest. The first name and
// media type a digest is staged with are the ones settle offers, and as in
// PutBlob they never displace what a stored manifest already says.
func (s *stagedBlobs) stage(ctx context.Context, up substrate.BlobUpload, data []byte) (string, error) {
	name, err := checkBlobName(up.Name)
	if err != nil {
		return "", err
	}
	if s.store == nil {
		if s.store, err = s.ds.blobBytes(); err != nil {
			return "", err
		}
	}
	digest := blobDigest(data)
	if _, staged := s.blobs[digest]; staged {
		return digest, nil
	}
	if err := ensureBlobBytes(ctx, s.store, digest, data); err != nil {
		return "", err
	}
	s.blobs[digest] = stagedBlob{data: data, name: name, mediaType: up.MediaType}
	return digest, nil
}

// settle records every staged blob as `stored` inside t, each under its
// exclusive digest lock, taken in digest order. Under the lock the bytes are
// probed again and put back when missing: bytes stage found already in the
// store, older than the grace and named by no manifest, are the orphan
// sweep's to delete until a manifest names them, and the lock keeps the sweep
// off them from here to the commit.
func (s *stagedBlobs) settle(t *txn) error {
	digests := make([]string, 0, len(s.blobs))
	for d := range s.blobs {
		digests = append(digests, d)
	}
	sort.Strings(digests)
	for _, digest := range digests {
		b := s.blobs[digest]
		if err := t.lockKey(blobLockKey(digest)); err != nil {
			return err
		}
		if err := ensureBlobBytes(t.ctx, s.store, digest, b.data); err != nil {
			return err
		}
		if err := t.settleBlobRecord(s.actor, digest, int64(len(b.data)), b.name, b.mediaType); err != nil {
			return err
		}
	}
	return nil
}

// authoritativeBlobMeta is what a PUT settles and returns: the metadata a
// STORED manifest already holds, not this request's claim, so a second PUT of
// the same bytes under a different name gets the first name back rather than
// renaming the blob. The digest is the identity; name and mime type are
// descriptive and take no part in dedup. Reports whether a manifest exists at
// all, in any status, which is what the external path needs to know before it
// mints one.
func (t *txn) authoritativeBlobMeta(digest, name, mediaType string, size int64) (blobRecordMeta, bool, error) {
	m, ok, err := t.blobRecord(digest)
	if err != nil {
		return blobRecordMeta{}, false, err
	}
	if ok && m.status == string(substrate.BlobStored) {
		return m, true, nil
	}
	return blobRecordMeta{name: name, mediaType: mediaType, size: size, sized: true}, ok, nil
}

// blobBytes binds the configured backend to this repository. The repository is
// half of every key the fs backend builds (and the scoped pool is what
// row level security would bind for a backend that runs on it), so a store
// handed to a request can only ever reach that request's repository.
func (ds *dataset) blobBytes() (blobbytes.Store, error) {
	return ds.svc.blobs.Repository(ds.scope.Repository)
}

// blobRecordMeta is a blob manifest, read as fields rather than as a map.
type blobRecordMeta struct {
	name      string
	mediaType string
	size      int64
	// sized is false when the manifest declares no size (the property is
	// optional), which a read must not take for a declared 0.
	sized  bool
	status string
}

// blobRecord reads one live blob manifest inside the caller's transaction.
func (t *txn) blobRecord(digest string) (blobRecordMeta, bool, error) {
	return scanBlobRecord(t.row(blobRecordQuery, digest, kindBlob))
}

// blobRecordQuery reads the manifest halves a blob read reports: the metadata
// from its properties, the status from its state.
const blobRecordQuery = `
	SELECT props->>'` + blobPropName + `', props->>'` + blobPropMediaType + `',
	       (props->>'` + blobPropSize + `')::bigint, states->>'` + blobStateStatus + `'
	FROM records WHERE id = $1 AND kind = $2 AND deleted_at IS NULL`

func scanBlobRecord(row *sql.Row) (blobRecordMeta, bool, error) {
	var (
		m      blobRecordMeta
		name   sql.NullString
		mime   sql.NullString
		size   sql.NullInt64
		status sql.NullString
	)
	err := row.Scan(&name, &mime, &size, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	if err != nil {
		return m, false, err
	}
	m.name, m.mediaType, m.size, m.sized, m.status = name.String, mime.String, size.Int64, size.Valid, status.String
	return m, true, nil
}

// mintPendingBlobRecord records the INTENT to store bytes: a manifest born
// `pending`, before the bytes are written to a store that cannot join this
// transaction. Only settleBlobRecord may write `stored`, and only with the
// bytes already durable.
func (t *txn) mintPendingBlobRecord(actor substrate.Actor, digest, name, mediaType string) error {
	props := map[string]any{
		blobPropDigest:    digest,
		blobPropCreatedBy: vocabulary.ActorRef(actorID(actor)),
		blobStateStatus:   string(substrate.BlobPending),
	}
	if name != "" {
		props[blobPropName] = name
	}
	if mediaType != "" {
		props[blobPropMediaType] = mediaType
	}
	_, err := t.put(substrate.PutInput{Kind: kindBlob, ID: digest, Properties: props})
	return err
}

// checkBlobName validates and normalizes an uploaded blob's display name. A
// name is metadata, so an absent one is fine — but a name that carries a path
// separator or a control character would read as an address somewhere it is
// rendered, and it is refused rather than quietly rewritten.
func checkBlobName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	if len(name) > maxBlobNameLen {
		return "", fmt.Errorf("%w: a blob name is at most %d bytes", substrate.ErrValidation, maxBlobNameLen)
	}
	if strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("%w: a blob name must not contain a path separator — it names the blob, it does not address one", substrate.ErrValidation)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: a blob name must not contain control characters", substrate.ErrValidation)
		}
	}
	return name, nil
}

// settleBlobRecord mints the blob manifest at status=stored, or transitions an
// existing pending/failed manifest to stored, INSIDE the caller's byte-store
// transaction. A manifest already stored is a no-op (no-op suppression writes
// no changelog). The bytes were written to the store before this runs, so
// guardBlobWrite's "stored implies the bytes exist" invariant holds, and the
// guard proves it per write rather than by construction.
func (t *txn) settleBlobRecord(actor substrate.Actor, digest string, size int64, name, mediaType string) error {
	var status sql.NullString
	err := t.row(
		`SELECT states->>'`+blobStateStatus+`' FROM records WHERE id = $1 AND kind = $2 AND deleted_at IS NULL`,
		digest, kindBlob).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Mint the manifest fresh, born directly in `stored` (a creating write
		// may name any declared state); a tombstoned manifest resurrects.
		props := map[string]any{
			blobPropDigest: digest, blobPropSize: size,
			blobPropCreatedBy: vocabulary.ActorRef(actorID(actor)),
			blobStateStatus:   string(substrate.BlobStored),
		}
		// Name and mime type are optional: an empty one is written as nothing
		// at all, so a manifest never claims the uploader said "".
		if name != "" {
			props[blobPropName] = name
		}
		if mediaType != "" {
			props[blobPropMediaType] = mediaType
		}
		_, err := t.put(substrate.PutInput{Kind: kindBlob, ID: digest, Properties: props})
		return err
	case err != nil:
		return err
	}
	// A pre-existing manifest (a pending ref created ahead of upload, or a
	// prior failed store): transition it to stored, filling the metadata.
	if status.Valid && status.String == string(substrate.BlobStored) {
		return nil
	}
	props := map[string]any{
		blobPropSize:    size,
		blobStateStatus: string(substrate.BlobStored),
	}
	if name != "" {
		props[blobPropName] = name
	}
	if mediaType != "" {
		props[blobPropMediaType] = mediaType
	}
	_, err = t.patch(eref{Kind: kindBlob, ID: digest}, substrate.PatchInput{Properties: props})
	return err
}

// guardBlobWrite enforces the blob manifest invariants on every write that
// reaches a `blob` record. The generic record API cannot reach one
// at all (kindBlob is a systemType), so this guards the internal byte-store path
// and any future internal writer: the id IS the digest, and a manifest may only
// be `stored` once its bytes actually exist in the byte store. The probe is an
// existence request against the store. A forged stored manifest with no bytes
// (or false size/mime claimed ahead of upload) is refused, forced to stay
// pending.
func (t *txn) guardBlobWrite(sp *applySpec) error {
	if sp.ty.Identity != kindBlob {
		return nil
	}
	if !validBlobDigest(sp.id) {
		return fmt.Errorf("%w: a blob id must be its content digest (%s<64 hex>)", substrate.ErrValidation, substrate.BlobDigestPrefix)
	}
	if d, ok := sp.props[blobPropDigest].(string); ok && d != sp.id {
		return fmt.Errorf("%w: a blob's digest %q must equal its id %q", substrate.ErrValidation, d, sp.id)
	}
	if sp.states[blobStateStatus] == string(substrate.BlobStored) {
		held, err := t.blobBytesExist(sp.id)
		if err != nil {
			return err
		}
		if !held {
			return fmt.Errorf("%w: a blob is stored only once its bytes exist — upload through the byte store", substrate.ErrForbidden)
		}
	}
	return nil
}

// blobBytesExist is the guard's probe: the store answers over its own
// connection, so only bytes it has already acknowledged count.
func (t *txn) blobBytesExist(digest string) (bool, error) {
	store, err := t.ds.blobBytes()
	if err != nil {
		return false, err
	}
	return store.Exists(t.ctx, digest)
}

// GetBlob reads a blob's bytes by digest. It resolves through the
// repository-scoped MANIFEST first and reaches the store only for the bytes:
// the manifest read is bound by row level security and the store is bound to
// this repository's key prefix, so a digest another repository stored is
// absent here whichever backend holds the bytes — a cross-repository read is a
// not-found, never a leak. Returns the manifest alongside the bytes.
func (ds *dataset) GetBlob(ctx context.Context, digest string) (*substrate.BlobInfo, []byte, error) {
	m, err := ds.storedBlobRecord(ctx, digest)
	if err != nil {
		return nil, nil, err
	}
	notFound := fmt.Errorf("%w: blob %s", substrate.ErrNotFound, digest)
	store, err := ds.blobBytes()
	if err != nil {
		return nil, nil, err
	}
	// ReadAll hashes the bytes against the digest before it returns any, so a
	// damaged object is refused here and never reaches a response. A manifest
	// with no size is read with none, never held to a length of 0.
	size := m.size
	if !m.sized {
		size = -1
	}
	data, err := blobbytes.ReadAll(ctx, store, digest, size)
	if errors.Is(err, blobbytes.ErrNotStored) {
		return nil, nil, notFound
	}
	if errors.Is(err, blobbytes.ErrDigestMismatch) {
		return nil, nil, fmt.Errorf("%w: %w", substrate.ErrCorrupt, err)
	}
	if err != nil {
		return nil, nil, err
	}
	return &substrate.BlobInfo{
		Digest: digest, Size: int64(len(data)), Name: m.name,
		MediaType: m.mediaType, Status: substrate.BlobStored,
	}, data, nil
}

// StatBlob is GetBlob's manifest without the bytes, under the same scoping:
// the read a conditional GET answers from. The size is the manifest's, 0 when
// it declares none.
func (ds *dataset) StatBlob(ctx context.Context, digest string) (*substrate.BlobInfo, error) {
	m, err := ds.storedBlobRecord(ctx, digest)
	if err != nil {
		return nil, err
	}
	return &substrate.BlobInfo{
		Digest: digest, Size: m.size, Name: m.name,
		MediaType: m.mediaType, Status: substrate.BlobStored,
	}, nil
}

// storedBlobRecord reads the live manifest of a blob whose bytes are stored.
// A manifest that is not `stored` names bytes nobody has uploaded yet, so it
// is a not-found rather than an empty body.
func (ds *dataset) storedBlobRecord(ctx context.Context, digest string) (blobRecordMeta, error) {
	if !validBlobDigest(digest) {
		return blobRecordMeta{}, fmt.Errorf("%w: %q is not a blob digest", substrate.ErrValidation, digest)
	}
	m, ok, err := scanBlobRecord(ds.db.QueryRowContext(ctx, blobRecordQuery, digest, kindBlob))
	if err != nil {
		return blobRecordMeta{}, err
	}
	if !ok || m.status != string(substrate.BlobStored) {
		return blobRecordMeta{}, fmt.Errorf("%w: blob %s", substrate.ErrNotFound, digest)
	}
	return m, nil
}

// validateBlobRefs checks that every blob-ref value in a coerced property map
// names a blob manifest that exists (in any status). Coercion checked the
// shape; this is the existence gate, taken inside the write transaction. A
// blob-ref points at bytes, so the reference must name a known — or pending —
// blob, never an arbitrary digest.
func (t *txn) validateBlobRefs(ty *vocabulary.Kind, props map[string]any) error {
	for _, name := range sortedKeys(props) {
		p, ok := ty.Prop(name)
		if !ok || p.Datatype != vocabulary.DatatypeBlobRef {
			continue
		}
		v := props[name]
		if v == nil {
			continue
		}
		var digests []string
		if p.Repeated {
			for _, item := range v.([]any) {
				digests = append(digests, fmt.Sprint(item))
			}
		} else {
			digests = append(digests, fmt.Sprint(v))
		}
		for _, d := range digests {
			// Take the digest lock SHARED before the existence check (review
			// #5): while this uncommitted reference holds it, a GC sweep cannot
			// acquire it EXCLUSIVE and delete the blob out from under us, so a
			// validated reference can never commit dangling.
			if err := t.lockKeyShared(blobLockKey(d)); err != nil {
				return err
			}
			ok, err := t.blobExists(d)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%w: props.%s: blob %s is unknown — store it before referencing it", substrate.ErrValidation, name, d)
			}
		}
	}
	return nil
}

// blobExists reports whether a live blob manifest with this digest exists.
func (t *txn) blobExists(digest string) (bool, error) {
	var one int
	err := t.tx.QueryRowContext(t.ctx,
		`SELECT 1 FROM records WHERE id = $1 AND kind = $2 AND deleted_at IS NULL`, digest, kindBlob).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// resolveBlobRefs rewrites a projected record's blob-ref properties from the
// stored digest string into the blob's manifest ({digest, name, mediaType,
// size, status}) — the resolved reference reads never carry the bytes inline (ticket
// 004). A digest whose manifest has vanished renders as the bare {digest}.
// It resolves a page at once: types[i] is records[i]'s kind, and every
// manifest the page names is read in one statement.
func (ds *dataset) resolveBlobRefs(ctx context.Context, x dbx, types []*vocabulary.Kind, records []*substrate.Record) error {
	// One blob-ref property of one record: the digests it stores, and
	// whether it stores them as a list.
	type site struct {
		e        *substrate.Record
		name     string
		digests  []string
		repeated bool
	}
	var sites []site
	var digests []string
	for i, e := range records {
		ty := types[i]
		if ty == nil {
			continue
		}
		for _, name := range ty.PropOrder {
			p := ty.Props[name]
			if p.Datatype != vocabulary.DatatypeBlobRef {
				continue
			}
			v, ok := e.Properties[name]
			if !ok || v == nil {
				continue
			}
			one := site{e: e, name: name, repeated: p.Repeated}
			if p.Repeated {
				items, ok := v.([]any)
				if !ok {
					continue
				}
				for _, item := range items {
					one.digests = append(one.digests, fmt.Sprint(item))
				}
			} else {
				one.digests = []string{fmt.Sprint(v)}
			}
			sites = append(sites, one)
			digests = append(digests, one.digests...)
		}
	}
	var found map[string]map[string]any
	if len(digests) > 0 {
		var err error
		if found, err = ds.blobManifests(ctx, x, digests); err != nil {
			return err
		}
	}
	for _, s := range sites {
		if !s.repeated {
			s.e.Properties[s.name] = blobManifestOf(s.digests[0], found)
			continue
		}
		out := make([]any, 0, len(s.digests))
		for _, d := range s.digests {
			out = append(out, blobManifestOf(d, found))
		}
		s.e.Properties[s.name] = out
	}
	return nil
}

// blobSweepBatch bounds how many objects the orphan sweep enumerates per pass.
// The cursor (ds.blobSweepAfter) carries on where the last pass stopped, so a
// store with more objects than this is walked over several passes rather than
// having its tail never looked at.
const blobSweepBatch = 1000

// blobGCPass collects blobs no live record references, by a blob-ref or from
// its text. Candidates are the LIVE
// MANIFESTS: a `stored` blob and a `pending` manifest that never received
// bytes are both collectable once their last blob-ref goes, and every blob has
// a manifest whichever store its bytes sit in. Under the exclusive per-digest
// lock, and only after re-checking live references INSIDE the deletion
// transaction, it deletes the bytes and TOMBSTONES the manifest — ordinary
// record GC hard-deletes the tombstone on a later pass, matching the tombstone
// contract. A manifest younger than BlobUploadGrace is spared, so an ordinary
// PUT-then-reference workflow is not raced. Bounded per sweep (gcBatch). The
// manifest's own `digest` property is a plain string, not a blob-ref, so a
// blob never keeps itself alive. The orphan sweep afterwards is the other
// half: bytes no manifest names at all.
func (ds *dataset) blobGCPass(ctx context.Context) (int, error) {
	store, err := ds.blobBytes()
	if err != nil {
		return 0, err
	}
	referenced, err := ds.referencedDigests(ctx)
	if err != nil {
		return 0, err
	}

	live := map[string]time.Time{}
	manRows, err := ds.db.QueryContext(ctx,
		`SELECT id, updated_at FROM records WHERE kind = $1 AND deleted_at IS NULL`, kindBlob)
	if err != nil {
		return 0, err
	}
	for manRows.Next() {
		var id string
		var at time.Time
		if err := manRows.Scan(&id, &at); err != nil {
			_ = manRows.Close()
			return 0, err
		}
		live[id] = at.UTC()
	}
	if err := manRows.Err(); err != nil {
		_ = manRows.Close()
		return 0, err
	}
	_ = manRows.Close()

	graceCut := nowUTC().Add(-BlobUploadGrace)
	digests := make([]string, 0, len(live))
	for d := range live {
		digests = append(digests, d)
	}
	sort.Strings(digests)

	var victims []string
	for _, d := range digests {
		if referenced[d] || live[d].After(graceCut) {
			continue
		}
		victims = append(victims, d)
		if len(victims) >= gcBatch {
			break
		}
	}

	n := 0
	for _, digest := range victims {
		collected := false
		err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
			// Exclusive per-digest lock: an uncommitted reference holds it SHARED,
			// so this blocks until that writer commits or rolls back.
			if err := t.lockKey(blobLockKey(digest)); err != nil {
				return err
			}
			// Re-check live references INSIDE the deletion transaction: a
			// reference that committed after the snapshot above is now visible,
			// and this blob is no longer a victim.
			ref, err := t.blobReferenced(digest)
			if err != nil {
				return err
			}
			if ref {
				return nil
			}
			row, err := t.loadRow(eref{Kind: kindBlob, ID: digest}, true)
			if err != nil {
				return err
			}
			if row != nil && row.DeletedAt == nil {
				// Tombstone the manifest (soft-delete); ordinary record GC
				// hard-deletes the tombstone on a later pass.
				if _, err := t.tombstone(eref{Kind: kindBlob, ID: digest}, ""); err != nil {
					return err
				}
				if err := t.appendChange(substrate.ActorSystem, substrate.OpGC, digest, kindBlob,
					map[string]any{"reason": "unreferenced_blob"}); err != nil {
					return err
				}
			}
			collected = true
			return nil
		})
		if err != nil {
			return n, err
		}
		if !collected {
			continue
		}
		n++
		// The store's delete comes AFTER the tombstone commits, and it
		// re-takes the lock (deleteOrphanBytes) rather than riding this
		// transaction's: between the commit and the delete a re-upload of the
		// same bytes may take the lock, find the object still there and settle
		// a new `stored` manifest, and deleting under that manifest would leave
		// it pointing at nothing. Failing here is safe — the object is left
		// for the sweep — while the opposite order would publish a live
		// manifest whose bytes are already gone.
		if err := ds.deleteOrphanBytes(ctx, store, digest); err != nil {
			ds.svc.log.Warn("substrate: a collected blob's bytes could not be deleted; the orphan sweep will retry",
				"digest", digest, "error", err)
		}
	}
	if err := ds.blobOrphanSweep(ctx, store); err != nil {
		return n, err
	}
	return n, nil
}

// deleteOrphanBytes deletes bytes no live manifest names, under the exclusive
// per-digest lock and re-checking that under it: an upload commits its
// `pending` manifest before writing a byte and holds the same lock, so a
// manifest found here means the bytes belong to somebody and the delete does
// not happen. It is the one path that removes bytes a transaction cannot
// remove with their manifest.
//
// A raw transaction, not inTx: it appends nothing, and inTx takes the
// changelog lock first (rows.go changelogLockKey), which would park every
// writer of the repository behind a store delete. The per-digest lock is
// the only one it needs.
func (ds *dataset) deleteOrphanBytes(ctx context.Context, store blobbytes.Store, digest string) error {
	return ds.inRawTx(ctx, func(t *txn) error {
		if err := t.lockKey(blobLockKey(digest)); err != nil {
			return err
		}
		_, live, err := t.blobRecord(digest)
		if err != nil || live {
			return err
		}
		// A streaming export or an archive pass listed these bytes while
		// their manifest was live, and what it writes restores that
		// manifest: they stay until it ends, and the orphan sweep deletes
		// them after (#1022).
		if ds.blobHeld(digest) {
			return nil
		}
		// Nothing to commit but the lock, so the delete runs inside the
		// transaction that holds it.
		return store.Delete(t.ctx, digest)
	})
}

// blobOrphanSweep deletes stored bytes no live manifest names. Two things put
// an object in that state: a crash between writing the bytes and settling the
// manifest, and a collection whose post-commit delete did not land. Both are
// re-runnable, because deleting bytes that are already gone succeeds.
//
// The re-check happens under the same exclusive per-digest lock an upload
// takes, so an upload in flight — which has already committed its `pending`
// manifest before writing a byte — is never swept out from under. An object
// younger than BlobUploadGrace is spared as well, which keeps the sweep off
// the write path of the ordinary case entirely, and off the bytes a staged
// write (stagedBlobs) has put but not yet settled: its settle re-puts,
// under the same lock, any the sweep reached first.
func (ds *dataset) blobOrphanSweep(ctx context.Context, store blobbytes.Store) error {
	ds.mu.Lock()
	after := ds.blobSweepAfter
	ds.mu.Unlock()

	objects, err := store.List(ctx, after, blobSweepBatch)
	if err != nil {
		return err
	}
	// A short page is the end of the store: the next pass starts over.
	next := ""
	if len(objects) == blobSweepBatch {
		next = objects[len(objects)-1].Digest
	}
	ds.mu.Lock()
	ds.blobSweepAfter = next
	ds.mu.Unlock()

	graceCut := nowUTC().Add(-BlobUploadGrace)
	for _, o := range objects {
		if o.At.After(graceCut) {
			continue
		}
		err := ds.deleteOrphanBytes(ctx, store, o.Digest)
		if err != nil {
			return err
		}
	}
	return nil
}

// blobReferenced reports whether any live record references this digest through
// a blob-ref property (scalar or repeated), across every declared type, or
// points at it from the refs index, which holds the blobs `markdown` text
// names (textblobs.go). It is the in-transaction re-check GC runs under the
// per-digest lock. A write whose text names the digest takes no digest lock:
// both transactions hold the changelog lock, so one sees the other's commit.
//
// That transaction holds the changelog lock too, and a kind that declares a
// blob-ref may hold every message an agent wrote. So the check seeks
// records_props_idx through records_containing (migration 0012), as a mapping's
// probe does (mapping.go probeCandidates): row level security keeps every jsonb
// predicate on `records` itself off that index. A digest is a JSON string, so
// containment of `{prop: digest}` or `{prop: [digest]}` is the row's own test.
func (t *txn) blobReferenced(digest string) (bool, error) {
	var kinds, needles []string
	for _, ty := range t.declarations().Kinds() {
		for _, name := range ty.PropOrder {
			p := ty.Props[name]
			if p.Datatype != vocabulary.DatatypeBlobRef {
				continue
			}
			var held any = digest
			if p.Repeated {
				held = []string{digest}
			}
			needle, err := json.Marshal(map[string]any{name: held})
			if err != nil {
				return false, err
			}
			kinds = append(kinds, ty.Identity)
			needles = append(needles, string(needle))
		}
	}
	// One statement for every property: a call's plan is made once for the
	// statement, and costs more than its probe.
	var referenced bool
	if err := t.row(`
		SELECT EXISTS (
			SELECT 1 FROM unnest($1::text[], $2::text[]) AS ref(kind, needle),
			       records_containing(ref.kind, ref.needle::jsonb))`, kinds, needles).Scan(&referenced); err != nil {
		return false, err
	}
	if referenced {
		return true, nil
	}
	if err := t.row(`SELECT EXISTS (`+pointedBlobsSQL+` AND r.dst = $2)`, kindBlob, digest).Scan(&referenced); err != nil {
		return false, err
	}
	if referenced {
		return true, nil
	}
	// A parked webhook delivery names the blobs its multipart parts spooled,
	// and nothing else does until a retry lands them in a record; the parked
	// row keeps them alive for that retry.
	var one int
	err := t.row(parkedBlobExistsSQL, digest).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// pointedBlobsSQL lists the blobs ($1 is their kind) a live record points at
// from the refs index: those its `markdown` text names (textblobs.go), and
// those a reference property names.
const pointedBlobsSQL = `SELECT r.dst FROM refs r
	JOIN records x ON x.kind = r.src_kind AND x.id = r.src
	WHERE r.dst_kind = $1 AND x.deleted_at IS NULL`

// The digests parked webhook payloads name: a multipart file part's bytes
// through request.parts[].blob, an inline part's value through
// request.parts[].valueBlob, and a parked raw body through request.body.blob
// (webhooks.go parkedEnvelope).
const (
	parkedBlobsSQL = `SELECT DISTINCT p ->> 'blob' FROM trigger_failures,
	     jsonb_array_elements(payload -> 'request' -> 'parts') p
	     WHERE payload IS NOT NULL
	       AND jsonb_typeof(payload -> 'request' -> 'parts') = 'array'
	       AND jsonb_typeof(p -> 'blob') = 'string'
	     UNION
	     SELECT DISTINCT p ->> 'valueBlob' FROM trigger_failures,
	     jsonb_array_elements(payload -> 'request' -> 'parts') p
	     WHERE payload IS NOT NULL
	       AND jsonb_typeof(payload -> 'request' -> 'parts') = 'array'
	       AND jsonb_typeof(p -> 'valueBlob') = 'string'
	     UNION
	     SELECT payload -> 'request' -> 'body' ->> 'blob' FROM trigger_failures
	     WHERE jsonb_typeof(payload -> 'request' -> 'body' -> 'blob') = 'string'`
	parkedBlobExistsSQL = `SELECT 1 FROM trigger_failures
	     WHERE payload IS NOT NULL
	       AND (payload -> 'request' -> 'body' ->> 'blob' = $1
	         OR (jsonb_typeof(payload -> 'request' -> 'parts') = 'array'
	             AND EXISTS (SELECT 1 FROM jsonb_array_elements(payload -> 'request' -> 'parts') p
	                         WHERE p ->> 'blob' = $1 OR p ->> 'valueBlob' = $1)))
	     LIMIT 1`
)

// referencedDigests gathers every blob digest blobReferenced would answer for:
// named by a live record through a blob-ref property, across every declared
// type, pointed at from the refs index, or named by a parked delivery.
func (ds *dataset) referencedDigests(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	for _, ty := range ds.registry().Kinds() {
		for _, name := range ty.PropOrder {
			p := ty.Props[name]
			if p.Datatype != vocabulary.DatatypeBlobRef {
				continue
			}
			q := `SELECT DISTINCT props ->> $1 FROM records
			       WHERE kind = $2 AND deleted_at IS NULL AND jsonb_typeof(props -> $1) = 'string'`
			if p.Repeated {
				q = `SELECT DISTINCT jsonb_array_elements_text(props -> $1) FROM records
				     WHERE kind = $2 AND deleted_at IS NULL AND jsonb_typeof(props -> $1) = 'array'`
			}
			if err := ds.addDigests(ctx, out, q, name, ty.Identity); err != nil {
				return nil, err
			}
		}
	}
	// Plus the blobs text names and the ones parked webhook deliveries still
	// name (blobReferenced).
	for _, q := range []struct {
		sql  string
		args []any
	}{{pointedBlobsSQL, []any{kindBlob}}, {parkedBlobsSQL, nil}} {
		if err := ds.addDigests(ctx, out, q.sql, q.args...); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// addDigests adds the digests a one-column query answers to out.
func (ds *dataset) addDigests(ctx context.Context, out map[string]bool, query string, args ...any) error {
	rows, err := ds.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d sql.NullString
		if err := rows.Scan(&d); err != nil {
			return err
		}
		if d.Valid && d.String != "" {
			out[d.String] = true
		}
	}
	return rows.Err()
}

// blobManifests reads the live manifests of the digests for the read-time
// resolution of a blob-ref, keyed by digest: each holds the manifest's
// fields, without the digest itself. The digest is the manifest's id; status
// lives in the manifest's state, size and mediaType in its properties.
func (ds *dataset) blobManifests(ctx context.Context, x dbx, digests []string) (map[string]map[string]any, error) {
	rows, err := x.QueryContext(ctx, `
		SELECT id, props->>'`+blobPropName+`', props->>'`+blobPropMediaType+`', (props->>'`+blobPropSize+`')::bigint, states->>'`+blobStateStatus+`'
		FROM records WHERE kind = $1 AND id = ANY($2::text[]) AND deleted_at IS NULL`, kindBlob, digests)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]map[string]any{}
	for rows.Next() {
		var (
			digest    string
			name      sql.NullString
			mediaType sql.NullString
			size      sql.NullInt64
			status    sql.NullString
		)
		if err := rows.Scan(&digest, &name, &mediaType, &size, &status); err != nil {
			return nil, err
		}
		m := map[string]any{}
		if name.Valid && name.String != "" {
			m[blobPropName] = name.String
		}
		if mediaType.Valid && mediaType.String != "" {
			m[blobPropMediaType] = mediaType.String
		}
		if size.Valid {
			m[blobPropSize] = size.Int64
		}
		if status.Valid {
			m[blobStateStatus] = status.String
		}
		out[digest] = m
	}
	return out, rows.Err()
}

// blobManifestOf renders one blob-ref value's manifest from what
// blobManifests found: a map of its own for every value, so two values
// naming one blob share nothing a caller could mutate.
func blobManifestOf(digest string, found map[string]map[string]any) map[string]any {
	m := map[string]any{blobPropDigest: digest}
	for k, v := range found[digest] {
		m[k] = v
	}
	return m
}
