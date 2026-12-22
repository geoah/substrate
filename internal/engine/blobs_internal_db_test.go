package engine

// A PENDING manifest — a reference created ahead of an
// upload that never arrived — has no byte row, so the old byte-table-only sweep
// left it immortal. The union sweep (manifests ∪ byte rows) collects it once its
// last reference is gone.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestBlobGCCollectsPendingManifestOrphan(t *testing.T) {
	prev := BlobUploadGrace
	BlobUploadGrace = 0
	t.Cleanup(func() { BlobUploadGrace = prev })

	ctx := context.Background()
	ds := openInternalDataset(t)

	digest := substrate.BlobDigestPrefix + strings.Repeat("b", 64)
	// A pending manifest with no bytes and no referrer (born pending; only the
	// byte store may enter `stored`).
	if _, err := ds.putInternal(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindBlob, ID: digest,
		Properties: map[string]any{
			blobPropDigest:    digest,
			blobPropCreatedBy: string(substrate.ActorPerson),
		},
	}); err != nil {
		t.Fatalf("create pending manifest: %v", err)
	}
	// It occupies no byte row, so the old byte-table-only sweep would never see
	// it. The union sweep must collect it: tombstone now, hard-delete later.
	if _, err := ds.RunGC(ctx); err != nil {
		t.Fatalf("gc: %v", err)
	}
	var deletedAt sql.NullTime
	err := ds.db.QueryRowContext(ctx, `SELECT deleted_at FROM records WHERE id = $1`, digest).Scan(&deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatal("the pending manifest orphan was never collected — it is immortal")
	}
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if !deletedAt.Valid {
		t.Fatal("the pending manifest orphan survived gc — it is immortal")
	}

	// Ordinary record GC hard-deletes the tombstone on a later pass.
	if _, err := ds.RunGC(ctx); err != nil {
		t.Fatalf("second gc: %v", err)
	}
	if err := ds.db.QueryRowContext(ctx, `SELECT 1 FROM records WHERE id = $1`, digest).Scan(new(int)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the tombstoned pending manifest was not hard-deleted by later GC: %v", err)
	}
}

const (
	naming      = "naming.example.substrate.reamde.dev/naming"
	namingNote  = naming + "/note"
	namingAlbum = naming + "/album"
)

// namingVocabulary declares a kind that names a blob in a scalar and one that
// names blobs in a list.
func namingVocabulary() []map[string]any {
	return []map[string]any{
		vocabulary.PackageManifest(naming, 0),
		vocabulary.KindManifest(naming, map[string]any{"singular": "note"},
			map[string]any{"properties": map[string]any{"file": map[string]any{"type": "blobref"}}}),
		vocabulary.KindManifest(naming, map[string]any{"singular": "album"},
			map[string]any{"properties": map[string]any{"pictures": map[string]any{"type": "blobref", "repeated": true}}}),
	}
}

func storeBlob(t *testing.T, ds *dataset, text string) string {
	t.Helper()
	info, err := ds.PutBlob(context.Background(), substrate.ActorPerson, substrate.BlobUpload{MediaType: "text/plain"}, []byte(text), "")
	if err != nil {
		t.Fatalf("store %q: %v", text, err)
	}
	return info.Digest
}

func TestABlobIsReferencedWhileALiveRecordNamesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t)
	other := secondRepository(t, ds)
	digests := map[string]string{}
	for _, name := range []string{"in a scalar", "in a list", "by a deleted record", "in the other repository", "by nothing"} {
		digests[name] = storeBlob(t, ds, name)
		storeBlob(t, other, name)
	}
	put := func(d *dataset, kind string, props map[string]any) string {
		t.Helper()
		rec, err := d.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, Properties: props})
		if err != nil {
			t.Fatalf("put a %s: %v", kind, err)
		}
		return rec.ID
	}
	for _, d := range []*dataset{ds, other} {
		if _, err := d.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, namingVocabulary()); err != nil {
			t.Fatalf("apply the vocabulary: %v", err)
		}
	}
	put(ds, namingNote, map[string]any{"file": digests["in a scalar"]})
	put(ds, namingAlbum, map[string]any{"pictures": []any{digests["in a scalar"], digests["in a list"]}})
	gone := put(ds, namingNote, map[string]any{"file": digests["by a deleted record"]})
	if _, err := ds.Delete(ctx, substrate.ActorPerson, namingNote, gone, substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	put(other, namingNote, map[string]any{"file": digests["in the other repository"]})

	for name, want := range map[string]bool{
		"in a scalar": true, "in a list": true, "by a deleted record": false, "in the other repository": false, "by nothing": false,
	} {
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
			got, err := tx.blobReferenced(digests[name])
			if got != want {
				t.Errorf("a blob named %s: referenced = %v, want %v", name, got, want)
			}
			return err
		}); err != nil {
			t.Fatalf("a blob named %s: %v", name, err)
		}
	}
}

// The check runs under the changelog lock, where every other writer waits for
// it, so what it reads must not grow with the records that name other blobs.
func TestABlobsReferencesAreFoundWithoutReadingTheRecordsThatNameOthers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, namingVocabulary()); err != nil {
		t.Fatalf("apply the vocabulary: %v", err)
	}
	common, single, orphan := storeBlob(t, ds, "common"), storeBlob(t, ds, "single"), storeBlob(t, ds, "orphan")
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		for i := range 1000 {
			for kind, props := range map[string]map[string]any{
				namingNote:  {"file": common},
				namingAlbum: {"pictures": []any{common}},
			} {
				if _, err := tx.put(substrate.PutInput{Kind: kind, ID: fid(fmt.Sprintf("%s%04d", kind, i)), Properties: props}); err != nil {
					return err
				}
			}
		}
		_, err := tx.put(substrate.PutInput{Kind: namingAlbum, ID: fid("single"), Properties: map[string]any{"pictures": []any{single}}})
		return err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	analyzeTables(t, ds)

	for digest, want := range map[string]bool{orphan: false, single: true} {
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
			got, err := tx.blobReferenced(digest)
			if err != nil {
				return err
			}
			if got != want {
				t.Errorf("referenced = %v, want %v", got, want)
			}
			var read int
			if err := tx.row(`SELECT coalesce(sum(seq_tup_read + coalesce(idx_tup_fetch, 0)), 0)
				FROM pg_stat_xact_user_tables WHERE relname = 'records'`).Scan(&read); err != nil {
				return err
			}
			if read > 2 {
				t.Errorf("the check read %d rows of records to answer %v, want at most 2", read, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
