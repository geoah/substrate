package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
)

func seedOfflineArchive(t *testing.T, storeRoot, repoID, authority string) (archiveID, piecePath string) {
	t.Helper()
	var err error
	archiveID, err = changelogfile.NewArchiveID(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	passID, err := changelogfile.NewPassID()
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	line1, _, err := changelogfile.Encode(changelogfile.Entry{
		Seq: 1, Txn: 1, TS: ts, Actor: "system", Op: "put",
		Kind: "substrate.reamde.dev/core/contact", RecordID: "c1",
		Payload: json.RawMessage(`{"created":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	line2, sum2, err := changelogfile.Encode(changelogfile.Entry{
		Seq: 2, Txn: 2, TS: ts.Add(time.Second), Actor: "system", Op: "patch",
		Kind: "substrate.reamde.dev/core/contact", RecordID: "c1",
		Payload: json.RawMessage(`{"updated":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	pieceBytes, err := changelogfile.EncodePiece([]changelogfile.Line{
		{Seq: 1, Txn: 1, Bytes: line1},
		{Seq: 2, Txn: 2, Bytes: line2},
	})
	if err != nil {
		t.Fatal(err)
	}
	pieceSum := sha256.Sum256(pieceBytes)
	pieceRel := changelogfile.PieceObjectName(8, 1, 2, passID, pieceSum)

	blobBytes := []byte("hello archive verify")
	blobSum := sha256.Sum256(blobBytes)
	blobDigest := substrate.BlobDigestPrefix + hex.EncodeToString(blobSum[:])
	blobRel := changelogfile.BlobObjectName(blobDigest, passID)

	archiveDir := filepath.Join(storeRoot, changelogfile.RepositoriesDir, repoID, archiveID)
	piecePath = filepath.Join(archiveDir, filepath.FromSlash(pieceRel))
	if err := os.MkdirAll(filepath.Dir(piecePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(piecePath, pieceBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	blobPath := filepath.Join(archiveDir, filepath.FromSlash(blobRel))
	if err := os.MkdirAll(filepath.Dir(blobPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blobPath, blobBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	m := changelogfile.Manifest{
		Format:           changelogfile.ManifestFormatArchive,
		ID:               repoID,
		Authority:        authority,
		CreatedAt:        ts,
		ChangelogDialect: 8,
		Archive:          archiveID,
		Pass:             passID,
		Epoch:            1,
		Head:             2,
		HeadSum:          changelogfile.SumText(sum2),
		Pieces: []changelogfile.ArchivePiece{{
			Name: pieceRel,
			Sum:  changelogfile.SumText(pieceSum),
			Size: int64(len(pieceBytes)),
		}},
	}
	repoRoot := filepath.Join(storeRoot, changelogfile.RepositoriesDir, repoID)
	if _, err := changelogfile.WriteArchiveManifestDir(repoRoot, m); err != nil {
		t.Fatal(err)
	}
	return archiveID, piecePath
}

func TestArchiveVerifyRunsOfflineWithoutDatabaseOrDataRoot(t *testing.T) {
	storeRoot := t.TempDir()
	const repoID = "rnd-0vrkvsgbs6bnz2sjy4196kccck"
	archiveID, piecePath := seedOfflineArchive(t, storeRoot, repoID, "ada.example.com")

	h := newHarness(t)
	t.Setenv("SUBSTRATE_DATA_ROOT", "")
	t.Setenv("SUBSTRATE_ARCHIVE", storeRoot)
	t.Setenv("SUBSTRATE_CREDENTIAL_KEY", "")

	out, _ := h.mustRun("archive", "verify", repoID, "-o", "json")
	var report engine.ArchiveVerifyReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("unmarshal json report: %v\n%s", err, out)
	}
	if !report.OK || report.Head != 2 || report.Entries != 2 || report.Pieces != 1 || report.Blobs != 1 || report.ArchiveID != archiveID {
		t.Fatalf("unexpected report: %+v", report)
	}

	textOut, _ := h.mustRun("archive", "verify", repoID, archiveID)
	if !strings.Contains(textOut, "verified in") || !strings.Contains(textOut, "2 entries across 1 piece(s), head 2") {
		t.Fatalf("unexpected text output:\n%s", textOut)
	}

	// Reject repository names (must pass repository id because no Postgres is opened).
	if _, _, err := h.run("archive", "verify", "ada.example.com"); err == nil || !strings.Contains(err.Error(), "not a repository id") {
		t.Fatalf("archive verify with authority name = %v, want invalid repository id error", err)
	}

	// Refuse cleanly when SUBSTRATE_ARCHIVE=off.
	t.Setenv("SUBSTRATE_ARCHIVE", "off")
	if _, _, err := h.run("archive", "verify", repoID); err == nil || !strings.Contains(err.Error(), "SUBSTRATE_ARCHIVE is off") {
		t.Fatalf("archive verify with SUBSTRATE_ARCHIVE=off = %v, want refusal", err)
	}

	// Corrupting a piece exits nonzero and names the finding.
	t.Setenv("SUBSTRATE_ARCHIVE", storeRoot)
	data, err := os.ReadFile(piecePath)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 0x01
	if err := os.WriteFile(piecePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	badOut, _, err := h.run("archive", "verify", repoID)
	if err == nil {
		t.Fatalf("archive verify on corrupted piece succeeded:\n%s", badOut)
	}
	if !strings.Contains(badOut, "FINDING:") || !strings.Contains(badOut, "is not the piece its manifest selects") {
		t.Fatalf("corrupted piece output:\n%s", badOut)
	}
}
