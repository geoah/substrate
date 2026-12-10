package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

// verifyFinding reports whether a report holds a finding containing want.
func verifyFinding(report VerifyReport, want string) bool {
	for _, f := range report.Findings {
		if strings.Contains(f, want) {
			return true
		}
	}
	return false
}

// verify says what it did not prove of the archive: before any pass, that
// no copy was published (and that is no finding); once a pass published
// one, that the store lost its manifest, which is a finding, because a boot
// would restore nothing from it.
func TestVerifySaysWhatItDidNotProveOfTheArchive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	store := archiveDir(t, t.TempDir())
	svc, err := OpenForTest(t, ctx, MigratedDSN(t), WithDataRoot(root), WithArchive(store), WithArchiveInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	repo := testdb.Repository(t)
	info, err := svc.CreateRepository(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	s := svc.(*service)

	report, err := s.VerifyRepository(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || !strings.Contains(report.ArchiveUnverified, "no pass has published") {
		t.Fatalf("verify before any pass: ok %v, unverified %q, findings %v; want ok and the archive said unverified", report.OK, report.ArchiveUnverified, report.Findings)
	}

	ds, err := svc.Dataset(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.(*dataset).ArchivePass(ctx); err != nil {
		t.Fatal(err)
	}
	if report, err = s.VerifyRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.ArchiveUnverified != "" || report.ArchiveHead != report.Head {
		t.Fatalf("verify after a pass: ok %v, unverified %q, archive head %d of %d, findings %v", report.OK, report.ArchiveUnverified, report.ArchiveHead, report.Head, report.Findings)
	}

	listed, err := store.List(ctx, changelogfile.ManifestsPrefix(info.ID))
	if err != nil || len(listed) == 0 {
		t.Fatalf("the archive's manifests: %v (%v)", listed, err)
	}
	for _, o := range listed {
		if err := store.Delete(ctx, o.Key); err != nil {
			t.Fatal(err)
		}
	}
	if report, err = s.VerifyRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if report.OK || !verifyFinding(report, "the store holds no manifest") {
		t.Fatalf("verify of an archive that lost its manifest: ok %v, unverified %q, findings %v; want a finding", report.OK, report.ArchiveUnverified, report.Findings)
	}

	// A store that holds nothing of the repository at all (emptied, or
	// another store than the one the pass published to) says so.
	everything, err := store.List(ctx, changelogfile.RepositoryPrefix(info.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range everything {
		if err := store.Delete(ctx, o.Key); err != nil {
			t.Fatal(err)
		}
	}
	if report, err = s.VerifyRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if report.OK || !verifyFinding(report, "the store holds nothing of the repository") {
		t.Fatalf("verify of a store that holds nothing of the repository: ok %v, unverified %q, findings %v; want a finding", report.OK, report.ArchiveUnverified, report.Findings)
	}
}

// An archive in an earlier changelog dialect than the table's is not held
// to the table line by line, and verify says so as a finding rather than
// pass over it.
func TestVerifyReportsAnArchiveInAnEarlierDialectAsNotVerified(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := writeConvertSource(t)
	svc, err := openConverting(t, src.dsn, src.root, src.archive)
	if err != nil {
		t.Fatalf("open under the chain: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	report, err := svc.(*service).VerifyRepository(ctx, src.repo)
	if err != nil {
		t.Fatal(err)
	}
	// The source is at dialect 1 (sourceChain) and the table at the chain's
	// dialect, whatever steps it carries.
	want := fmt.Sprintf("changelog dialect 1 and the table's in %d", svc.(*service).maxDialect)
	if report.OK || !verifyFinding(report, want) {
		t.Fatalf("verify of an archive behind a conversion: ok %v, unverified %q, findings %v; want a finding", report.OK, report.ArchiveUnverified, report.Findings)
	}
	d, err := svc.Dataset(ctx, src.repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.(*dataset).ArchivePass(ctx); err != nil {
		t.Fatal(err)
	}
	if report, err = svc.(*service).VerifyRepository(ctx, src.repo); err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.ArchiveUnverified != "" {
		t.Fatalf("verify once a pass wrote the archive in the table's dialect: ok %v, unverified %q, findings %v", report.OK, report.ArchiveUnverified, report.Findings)
	}
}

type hookArchiveStore struct {
	archive.Store
	onGet func(key string)
}

func (h hookArchiveStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if h.onGet != nil {
		h.onGet(key)
	}
	return h.Store.Get(ctx, key)
}

func TestVerifyArchiveOffline(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	storeDir := t.TempDir()
	store := archiveDir(t, storeDir)
	root := t.TempDir()
	svc, err := OpenForTest(t, ctx, MigratedDSN(t), WithDataRoot(root), WithArchive(store),
		WithArchiveInterval(time.Hour), WithCredentialKey(TestCredentialKey), WithArchivePieceBytes(1))
	if err != nil {
		t.Fatal(err)
	}
	repo := testdb.Repository(t)
	info, err := svc.CreateRepository(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := svc.Dataset(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: "substrate.reamde.dev/llm/provider",
		ID:   "openai",
		Properties: map[string]any{
			"label":   "OpenAI",
			"wire":    "openai",
			"baseURL": "https://llm.example.com/v1",
			"apiKey":  "sk-offline-verify-test",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind:       "substrate.reamde.dev/core/contact",
		Properties: map[string]any{"name": "Offline Verify"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.PutBlob(ctx, substrate.ActorPerson, substrate.BlobUpload{MediaType: "text/plain"}, []byte("offline archive blob"), ""); err != nil {
		t.Fatal(err)
	}
	if err := ds.(*dataset).ArchivePass(ctx); err != nil {
		t.Fatal(err)
	}

	m, _, err := changelogfile.ReadArchiveManifestDir(filepath.Join(storeDir, changelogfile.RepositoriesDir, info.ID))
	if err != nil {
		t.Fatal(err)
	}
	archiveID := m.Archive

	// Settling beside a live server publishing during Reading 1: dropping the
	// old manifest and small last piece under Get forces Reading 2, which
	// finishes cleanly.
	t.Run("settles beside live publish", func(t *testing.T) {
		lastPiece := m.Pieces[len(m.Pieces)-1].Name
		var triggered atomic.Bool
		wrapped := hookArchiveStore{
			Store: store,
			onGet: func(key string) {
				if strings.HasSuffix(key, lastPiece) && triggered.CompareAndSwap(false, true) {
					if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
						Kind:       "substrate.reamde.dev/core/contact",
						Properties: map[string]any{"name": "Published Mid Offline Verify"},
					}); err != nil {
						t.Errorf("concurrent write: %v", err)
						return
					}
					if err := ds.(*dataset).ArchivePass(ctx); err != nil {
						t.Errorf("concurrent publish: %v", err)
					}
				}
			},
		}
		report, err := VerifyArchive(ctx, wrapped, info.ID, VerifyArchiveOptions{CredentialKey: TestCredentialKey})
		if err != nil {
			t.Fatalf("VerifyArchive beside publish: %v", err)
		}
		if !report.OK || len(report.Findings) != 0 {
			t.Fatalf("VerifyArchive beside publish failed: %+v", report)
		}
		if !triggered.Load() {
			t.Fatal("concurrent publish hook did not fire")
		}
	})

	// Close Postgres completely to prove offline verification needs no database.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	m, _, err = changelogfile.ReadArchiveManifestDir(filepath.Join(storeDir, changelogfile.RepositoriesDir, info.ID))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("clean without key", func(t *testing.T) {
		report, err := VerifyArchive(ctx, store, info.ID, VerifyArchiveOptions{})
		if err != nil {
			t.Fatalf("VerifyArchive without key: %v", err)
		}
		if !report.OK || report.Head != m.Head || report.Entries == 0 || report.Sealed == 0 || report.SealedOpened != 0 || report.Blobs != 1 {
			t.Fatalf("unexpected report without key: %+v", report)
		}
	})

	t.Run("clean with key opens sealed", func(t *testing.T) {
		report, err := VerifyArchive(ctx, store, info.ID, VerifyArchiveOptions{CredentialKey: TestCredentialKey})
		if err != nil {
			t.Fatalf("VerifyArchive with key: %v", err)
		}
		if !report.OK || report.SealedOpened != report.Sealed || report.Sealed == 0 {
			t.Fatalf("unexpected report with key: %+v", report)
		}
	})

	t.Run("explicit archive id", func(t *testing.T) {
		report, err := VerifyArchive(ctx, store, info.ID, VerifyArchiveOptions{ArchiveID: archiveID, CredentialKey: TestCredentialKey})
		if err != nil {
			t.Fatalf("VerifyArchive with explicit archive id: %v", err)
		}
		if !report.OK || report.ArchiveID != archiveID {
			t.Fatalf("unexpected report with explicit archive id: %+v", report)
		}
	})

	t.Run("wrong credential key", func(t *testing.T) {
		report, err := VerifyArchive(ctx, store, info.ID, VerifyArchiveOptions{CredentialKey: mintTestCredentialKey()})
		if err != nil {
			t.Fatalf("VerifyArchive with wrong key: %v", err)
		}
		if report.OK || len(report.Findings) == 0 || !strings.Contains(report.Findings[0], "SUBSTRATE_CREDENTIAL_KEY") {
			t.Fatalf("wrong key report = %+v, want DEK unwrap finding", report)
		}
	})

	t.Run("missing archive", func(t *testing.T) {
		report, err := VerifyArchive(ctx, store, "rnd-00000000000000000000000000", VerifyArchiveOptions{})
		if err != nil {
			t.Fatalf("VerifyArchive missing repo: %v", err)
		}
		if report.OK || len(report.Findings) == 0 {
			t.Fatalf("missing archive report = %+v, want finding", report)
		}
	})

	// Copy store directory for destructive tampering subtests so subtests do not interfere.
	copyStore := func(t *testing.T) string {
		t.Helper()
		dst := t.TempDir()
		if err := os.CopyFS(dst, os.DirFS(storeDir)); err != nil {
			t.Fatal(err)
		}
		return dst
	}

	t.Run("damaged piece", func(t *testing.T) {
		dst := copyStore(t)
		piecePath := filepath.Join(dst, changelogfile.RepositoriesDir, info.ID, m.Archive, filepath.FromSlash(m.Pieces[0].Name))
		data, err := os.ReadFile(piecePath)
		if err != nil {
			t.Fatal(err)
		}
		data[len(data)/2] ^= 0x01
		if err := os.WriteFile(piecePath, data, 0o644); err != nil {
			t.Fatal(err)
		}
		report, err := VerifyArchive(ctx, archiveDir(t, dst), info.ID, VerifyArchiveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if report.OK || len(report.Findings) == 0 || !strings.Contains(report.Findings[0], "is not the piece its manifest selects") {
			t.Fatalf("damaged piece report = %+v", report)
		}
	})

	t.Run("damaged blob", func(t *testing.T) {
		dst := copyStore(t)
		blobDir := filepath.Join(dst, changelogfile.RepositoriesDir, info.ID, m.Archive, changelogfile.BlobsSubdir)
		entries, err := os.ReadDir(blobDir)
		if err != nil || len(entries) == 0 {
			t.Fatalf("read blobs: %v", err)
		}
		blobPath := filepath.Join(blobDir, entries[0].Name())
		_ = os.Remove(blobPath)
		if err := os.WriteFile(blobPath, []byte("tampered"), 0o644); err != nil {
			t.Fatal(err)
		}
		report, err := VerifyArchive(ctx, archiveDir(t, dst), info.ID, VerifyArchiveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if report.OK || len(report.Findings) == 0 || !strings.Contains(report.Findings[0], "holds other bytes than its digest names") {
			t.Fatalf("damaged blob report = %+v", report)
		}
	})

	t.Run("damaged sealed object", func(t *testing.T) {
		dst := copyStore(t)
		var sealedName string
		for _, n := range m.Sealed {
			sealedName = n
			break
		}
		sealedPath := filepath.Join(dst, changelogfile.RepositoriesDir, info.ID, m.Archive, filepath.FromSlash(sealedName))
		data, err := os.ReadFile(sealedPath)
		if err != nil {
			t.Fatal(err)
		}
		data[len(data)/2] ^= 0x01
		if err := os.WriteFile(sealedPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
		report, err := VerifyArchive(ctx, archiveDir(t, dst), info.ID, VerifyArchiveOptions{CredentialKey: TestCredentialKey})
		if err != nil {
			t.Fatal(err)
		}
		if report.OK || len(report.Findings) == 0 || !strings.Contains(report.Findings[0], "the sealed value") {
			t.Fatalf("damaged sealed report = %+v", report)
		}
	})

	t.Run("deletion mark", func(t *testing.T) {
		dst := copyStore(t)
		markID, err := changelogfile.NewArchiveID(time.Now().Add(time.Hour), archiveID)
		if err != nil {
			t.Fatal(err)
		}
		markPath := filepath.Join(dst, changelogfile.RepositoriesDir, info.ID, changelogfile.ManifestsSubdir, markID, changelogfile.DeletedMark)
		if err := os.MkdirAll(filepath.Dir(markPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(markPath, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		report, err := VerifyArchive(ctx, archiveDir(t, dst), info.ID, VerifyArchiveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if report.OK || len(report.Findings) == 0 || !strings.Contains(report.Findings[0], "deletion") {
			t.Fatalf("deletion mark report = %+v", report)
		}
	})
}
