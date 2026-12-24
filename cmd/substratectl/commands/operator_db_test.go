package commands

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/changelogfile"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/testenv"
)

func TestRepositoryInspectShowsArchiveAndPendingTake(t *testing.T) {
	const name = "inspect.example.com"
	e := testenv.Start(t, testenv.WithUser(name, "correct-horse-battery-staple"), testenv.WithDataRoot(t.TempDir()))
	ds, err := e.Service.Dataset(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	id := ds.Repository().ID
	e.Stop() // Publish the archive before inspecting it.

	h := newHarness(t)
	args := []string{"repository", "inspect", name, "--dsn", e.DSN}
	out, _ := h.mustRun(args...)
	if !strings.Contains(out, "archive id:") || !strings.Contains(out, "vocabulary:") || strings.Contains(out, "next boot replaces") {
		t.Fatalf("published archive: %s", out)
	}

	db, err := sql.Open("pgx", e.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO archive_takes (repository_id, stage, archive, manifest)
		VALUES ($1, 'stage', 'replacement', 'manifest'), ('another', 'stage', 'unrelated', 'manifest')`, id); err != nil {
		t.Fatal(err)
	}
	out, _ = h.mustRun(args...)
	if !strings.Contains(out, "next boot replaces the repository by replacement") || strings.Contains(out, "unrelated") {
		t.Fatalf("pending archive: %s", out)
	}

	// Replacement removes the old archive mark before clearing the take.
	if _, err := db.ExecContext(t.Context(), "DELETE FROM archive_records WHERE repository = $1", id); err != nil {
		t.Fatal(err)
	}
	out, _ = h.mustRun(args...)
	if strings.Contains(out, "archive id:") || !strings.Contains(out, "next boot replaces the repository by replacement") {
		t.Fatalf("replacement in progress: %s", out)
	}
}

// An archive the verify could not hold to the table fails the command even
// with no finding.
func TestRepositoryVerifyFailsOnAnUnverifiedArchive(t *testing.T) {
	const name = "verify.example.com"
	h := newHarness(t)
	root, key := t.TempDir(), testenv.MintCredentialKey()
	t.Setenv(dataRootEnv, root)
	t.Setenv(credentialKeyEnv, key)
	t.Setenv("SUBSTRATE_ARCHIVE", "")
	e := testenv.Start(t, testenv.WithUser(name, "correct-horse-battery-staple"),
		testenv.WithDataRoot(root), testenv.WithCredentialKey(key))
	ds, err := e.Service.Dataset(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	id := ds.Repository().ID
	e.Stop() // The stop's last pass publishes the archive.

	args := []string{"repository", "verify", name, "--dsn", e.DSN}
	out, _ := h.mustRun(args...)
	if !strings.Contains(out, "  verified in ") || strings.Contains(out, "NOT VERIFIED") {
		t.Fatalf("published archive: %s", out)
	}

	db, err := sql.Open("pgx", e.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	// With no record of the archive, no pass has published a copy.
	if _, err := db.ExecContext(t.Context(), "DELETE FROM archive_records WHERE repository = $1", id); err != nil {
		t.Fatal(err)
	}
	for format, want := range map[string]string{"text": "NOT VERIFIED", "json": `"archiveUnverified"`} {
		out, _, err := h.run(append(args, "-o", format)...)
		if err == nil || !strings.Contains(err.Error(), "the archive is not verified") {
			t.Fatalf("%s: error %v, output %s", format, err, out)
		}
		if !strings.Contains(out, want) || strings.Contains(out, "  verified in ") {
			t.Fatalf("%s: %s", format, out)
		}
	}
}

func TestUserQuarantineRequiresTheWriter(t *testing.T) {
	h := newHarness(t)
	root, key := t.TempDir(), testenv.MintCredentialKey()
	t.Setenv(dataRootEnv, root)
	t.Setenv(credentialKeyEnv, key)
	t.Setenv("SUBSTRATE_ARCHIVE", "off")
	t.Setenv("SUBSTRATE_IMPORT_WITHOUT_SECRETS", "")
	e := testenv.Start(t, testenv.WithDataRoot(root), testenv.WithCredentialKey(key), testenv.WithEngineOptions(engine.WithArchive(nil)))
	args := []string{"user", "quarantine", "--all", "--dsn", e.DSN}
	if _, _, err := h.run(args...); !errors.Is(err, engine.ErrRepositoryHasAnotherWriter) {
		t.Fatalf("beside a running server: %v", err)
	}
	if _, _, err := e.Service.Authenticate(t.Context(), e.Token); err != nil {
		t.Fatalf("refused quarantine affected the server: %v", err)
	}
	e.Stop()
	out, _ := h.mustRun(args...)
	if !strings.Contains(out, "repositories checked 1, identities quarantined 1, tokens revoked 1") {
		t.Fatalf("missing quarantine counts: %s", out)
	}
	reopened := testenv.Start(t, testenv.WithDSN(e.DSN), testenv.WithDataRoot(root), testenv.WithCredentialKey(key),
		testenv.WithEngineOptions(engine.WithArchive(nil)), testenv.WithoutRegistration())
	if _, _, err := reopened.Service.Authenticate(t.Context(), e.Token); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("old token after restart: %v", err)
	}
}

// An operator command that opens as the writer restores the archive of a
// repository the database has no row of, as the server's start does, and
// reads SUBSTRATE_IMPORT_WITHOUT_SECRETS as the server reads it (decision
// 0264). Unlisted, an archive written under another host's key is refused,
// naming the variable, and nothing is restored; listed, with the server's
// spacing and empty entries, it is restored without its secrets and marked
// for its open to clear them.
func TestAnOperatorCommandReadsTheListingAsTheServerDoes(t *testing.T) {
	const name = "ada.example.com"
	srcRoot := t.TempDir()
	e := testenv.Start(t, testenv.WithDataRoot(srcRoot), testenv.WithCredentialKey(testenv.MintCredentialKey()),
		testenv.WithUser(name, "correct-horse-battery-staple"))
	e.MustJSON(http.MethodPut, "/api/v1/substrate.reamde.dev/llm/provider/openai", map[string]any{"properties": map[string]any{
		"label": "OpenAI", "wire": "openai", "baseURL": "https://llm.example.com/v1", "apiKey": "sk-left-behind",
	}}, nil)
	ds, err := e.Service.Dataset(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	id := ds.Repository().ID
	// The stop's last pass leaves the archive at the head.
	e.Stop()
	archived := filepath.Join("archive", changelogfile.RepositoriesDir, id)

	restore := func(t *testing.T, listing string) (string, string, error) {
		t.Helper()
		root := t.TempDir()
		if err := os.CopyFS(filepath.Join(root, archived), os.DirFS(filepath.Join(srcRoot, archived))); err != nil {
			t.Fatal(err)
		}
		dsn := testdb.NewSchema(t)
		h := newHarness(t)
		t.Setenv("SUBSTRATE_DATA_ROOT", root)
		t.Setenv("SUBSTRATE_CREDENTIAL_KEY", testenv.MintCredentialKey())
		t.Setenv("SUBSTRATE_IMPORT_WITHOUT_SECRETS", listing)
		_, _, err := h.run("--dsn", dsn, "archive", "report", name)
		return dsn, root, err
	}
	rows := func(t *testing.T, dsn string) (n int, marked bool) {
		t.Helper()
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		if err := db.QueryRow(`SELECT count(*), coalesce(bool_or(secrets_left_behind), false) FROM repositories WHERE id = $1`, id).Scan(&n, &marked); err != nil {
			t.Fatal(err)
		}
		return n, marked
	}

	t.Run("unlisted", func(t *testing.T) {
		dsn, _, err := restore(t, "other.example.com")
		if err == nil || !strings.Contains(err.Error(), engine.ImportWithoutSecretsVar) || !strings.Contains(err.Error(), name) {
			t.Fatalf("an unlisted restore under another key = %v, want refused naming %s and the repository", err, engine.ImportWithoutSecretsVar)
		}
		if n, _ := rows(t, dsn); n != 0 {
			t.Fatalf("the refused restore left %d row(s)", n)
		}
	})
	t.Run("listed", func(t *testing.T) {
		dsn, _, err := restore(t, " other.example.com, ,"+name+" ")
		if err != nil {
			t.Fatalf("a listed restore under another key: %v", err)
		}
		if n, marked := rows(t, dsn); n != 1 || !marked {
			t.Fatalf("the listed restore left %d row(s), marked %v; want the repository, marked for its open to clear what it left behind", n, marked)
		}
	})
}
