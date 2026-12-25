package engine_test

// Blobs named in `markdown` text (decision record 0369): the collector counts
// them, the refs index lists them, and a rebuild derives the same rows.

import (
	"context"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	pagePackage = "pages.example.substrate.reamde.dev/pages"
	pageKind    = pagePackage + "/page"
	blobKind    = "substrate.reamde.dev/core/blob"
)

func pageDocs(version int64, notesType string) []map[string]any {
	return []map[string]any{
		vocabulary.PackageManifest(pagePackage, version),
		vocabulary.KindManifest(pagePackage, map[string]any{"singular": "page"}, map[string]any{"properties": map[string]any{
			"notes": map[string]any{"type": notesType},
			"card":  map[string]any{"type": "object", "fields": map[string]any{"text": map[string]any{"type": "markdown"}}},
		}}),
	}
}

func pictureOf(digest string) string {
	return "![a picture](substrate://" + blobKind + "/" + digest + ")"
}

func putBytes(t *testing.T, ds substrate.Dataset, text string) string {
	t.Helper()
	info, err := ds.PutBlob(context.Background(), owner, substrate.BlobUpload{MediaType: "image/png"}, []byte(text), "")
	if err != nil {
		t.Fatalf("put blob: %v", err)
	}
	return info.Digest
}

func TestBlobGCKeepsWhatTextNames(t *testing.T) {
	prev := engine.BlobUploadGrace
	engine.BlobUploadGrace = 0
	t.Cleanup(func() { engine.BlobUploadGrace = prev })

	ctx := context.Background()
	ds, raw, _ := newDatasetWithDB(t)
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, pageDocs(1, "markdown")); err != nil {
		t.Fatalf("install the page kind: %v", err)
	}
	notes, card, dropped := putBytes(t, ds, "in the notes"), putBytes(t, ds, "in the card"), putBytes(t, ds, "dropped later")
	page := mustPut(t, ds, owner, substrate.PutInput{Kind: pageKind, ID: fid("p1"), Properties: map[string]any{
		"notes": "before\n\n" + pictureOf(notes) + "\n\n" + pictureOf(dropped),
		"card":  map[string]any{"text": "[a file](substrate://" + blobKind + "/" + card + ")"},
	}})
	// A blob nobody stored does not refuse the text that names it.
	mustPut(t, ds, owner, substrate.PutInput{Kind: pageKind, ID: fid("p2"), Properties: map[string]any{
		"notes": pictureOf(substrate.BlobDigestPrefix + strings.Repeat("0", 64)),
	}})

	gc := func(want map[string]bool) {
		t.Helper()
		if _, err := ds.RunGC(ctx); err != nil {
			t.Fatalf("run gc: %v", err)
		}
		for digest, kept := range want {
			if _, _, err := ds.GetBlob(ctx, digest); (err == nil) != kept {
				t.Errorf("after gc %s: %v, want kept=%v", digest, err, kept)
			}
		}
	}
	gc(map[string]bool{notes: true, card: true, dropped: true})
	if rows := refRows(t, raw, pageKind, fid("p1")); len(rows) != 3 {
		t.Fatalf("refs rows = %+v, want one per blob the text names", rows)
	}

	// The picture's own record lists the records that show it.
	found, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{Referencing: &substrate.Referencing{Ref: blobKind + "/" + notes}}})
	if err != nil || len(found.Records) != 1 || found.Records[0].ID != page.ID {
		t.Fatalf("the records naming the picture = %+v, %v", found, err)
	}

	// Text that drops a picture gives it up, and a deleted record all of them.
	mustPut(t, ds, owner, substrate.PutInput{Kind: pageKind, ID: fid("p1"), Properties: map[string]any{"notes": pictureOf(notes)}})
	gc(map[string]bool{notes: true, card: true, dropped: false})
	if _, err := ds.Delete(ctx, owner, pageKind, fid("p1"), substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete the page: %v", err)
	}
	gc(map[string]bool{notes: false, card: false})
}

func TestTextBlobRowsFollowARetypeAndARebuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, ds := newDataset(t)
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, pageDocs(1, "text")); err != nil {
		t.Fatalf("install the page kind: %v", err)
	}
	digest := putBytes(t, ds, "a picture")
	mustPut(t, ds, owner, substrate.PutInput{Kind: pageKind, ID: fid("p1"), Properties: map[string]any{"notes": pictureOf(digest)}})
	named := func(when string, want int) {
		t.Helper()
		found, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{Referencing: &substrate.Referencing{Ref: blobKind + "/" + digest}}})
		if err != nil || len(found.Records) != want {
			t.Fatalf("%s: %d records name the picture (%v), want %d", when, len(found.Records), err, want)
		}
	}
	named("as plain text", 0)
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, pageDocs(2, "markdown")); err != nil {
		t.Fatalf("retype notes to markdown: %v", err)
	}
	named("after the retype", 1)
	if _, err := svc.(rebuilder).RebuildRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	named("after a rebuild", 1)
}
