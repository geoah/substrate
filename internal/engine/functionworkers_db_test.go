package engine_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/samples"
)

// Start an offline worker for the v0.140.1 synthetic archive's repository
// (the directory name under archive/repositories) and mount its socket at
// $SUBSTRATE_TEST_ENGINE_WORKER_DIR/<id>/worker.sock. Only the API side of
// this test needs the archive or a connection to the disposable Postgres.
func TestFunctionWorkerEngine(t *testing.T) {
	dir := os.Getenv("SUBSTRATE_TEST_ENGINE_WORKER_DIR")
	if dir == "" {
		t.Skip("requires a worker for the v0.140.1 fixture")
	}
	ctx := t.Context()
	const kept = "../testenv/testdata/kept/v0.140.1"
	raw, err := os.ReadFile(filepath.Join(kept, "fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Repository    string `json:"repository"`
		CredentialKey string `json:"credentialKey"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	copyDir(t, filepath.Join(kept, "archive"), filepath.Join(root, "archive"))
	workers, err := engine.WithFunctionWorkers(dir, []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	svc, _ := newService(t, engine.WithDataRoot(root), engine.WithCredentialKey(fixture.CredentialKey), workers, engine.WorkerOperatorDefaultsForTest())
	ds, err := svc.Dataset(ctx, fixture.Repository)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Load(catalog.SampleRoot(samples.Samples()))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Import(ctx, owner, "samples.substrate.reamde.dev/notes", ds); err != nil {
		t.Fatal(err)
	}
	// The caller may call the sample's two tools. Only savenote may
	// write the record, and the root call commits its effect.
	const pkg = "~/worker"
	save := func(targets ...any) map[string]any {
		return vocabulary.FunctionManifest(pkg, "save", map[string]any{
			"description": "save a note", "runtime": vocabulary.RuntimePython,
			"permissions": map[string]any{"call": targets},
			"source": `
def main(input, host):
    text = input["args"]["text"]
    counts = host.call("~/notes/stats", {"text": text})
    return {"output": host.call("~/notes/savenote", dict(counts, text=text, noteTitle="Test"))}
`,
		})
	}
	docs := []map[string]any{
		vocabulary.PackageManifest(pkg, 1), save("~/notes/stats", "~/notes/savenote"),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, docs); err != nil {
		t.Fatal(err)
	}
	out, count, err := ds.CallFunction(ctx, owner, pkg+"/save", map[string]any{"text": "worker note"})
	if err != nil || count != 1 {
		t.Fatalf("nested sample call: %d effects, %v", count, err)
	}
	result, _ := out.(map[string]any)
	id, _ := result["saved"].(string)
	note, err := ds.Get(ctx, "~/notes/note", id)
	if err != nil || note.Properties["text"] != "worker note" || note.Properties["words"] != float64(2) {
		t.Fatalf("saved note: %+v, %v", note, err)
	}
	// With the body unchanged, revoke one grant and retry.
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, []map[string]any{save("~/notes/stats")}); err != nil {
		t.Fatal(err)
	}
	_, count, err = ds.CallFunction(ctx, owner, pkg+"/save", map[string]any{"text": "forbidden"})
	if !errors.Is(err, runner.ErrCallForbidden) || count != 0 {
		t.Fatalf("revoked nested call: %d effects, %v", count, err)
	}
	installVaultBundleIn(t, ds)
	out, _, err = ds.CallFunction(ctx, owner, vPackage+"/spill", map[string]any{})
	spill, _ := out.(map[string]any)
	if err != nil || spill["stolen"] != engine.Redacted || spill["note"] != "plain" {
		t.Fatal("worker output was not scrubbed correctly")
	}
	_, _, err = ds.CallFunction(ctx, owner, vPackage+"/callerleak", map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "injected secret") || strings.Contains(err.Error(), vSecret) {
		t.Fatal("a nested call did not safely reject a secret in its effects")
	}
	noVaultNotes(t, ds)
	engine.CheckWorkerOperator(t, ds)
	engine.CheckWorkerDispatch(t, ds)
	t.Run("contacts sync", func(t *testing.T) { engine.CheckWorkerSync(t, ds) })
}

func TestFunctionWorkerOutageIsRepositoryScoped(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	root := engine.WithDataRoot(t.TempDir())
	svc, _, dsn, id := publishingService(t, root)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	// Leave the socket absent. The previously registered body is valid and
	// would write a record if an error caused a retry on the API host.
	// The full socket path must fit in sockaddr_un even when the test
	// harness uses a long per-test temporary directory.
	dir, err := os.MkdirTemp("/tmp", "workers-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(dir) })
	selection, err := engine.WithFunctionWorkers(dir, []string{id})
	if err != nil {
		t.Fatal(err)
	}
	selected, err := engine.OpenForTest(t, ctx, dsn, root, selection)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = selected.Close() })
	ds, err := selected.Dataset(ctx, testdb.Repository(t))
	if err != nil {
		t.Fatal(err)
	}
	const fn = "~/recipes/add"
	args := map[string]any{"id": cakeID, "name": "cake"}
	if _, _, err := ds.CallFunction(ctx, substrate.ActorPerson, fn, args); !errors.Is(err, runner.ErrNotStarted) {
		t.Fatalf("missing worker: got %v, want a failure before the body ran", err)
	}
	if _, err := ds.Get(ctx, "~/recipes/recipe", cakeID); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("a worker failure applied effects: %v", err)
	}
	add := vocabulary.FunctionManifest("~/recipes", "other", map[string]any{
		"description": "also needs the worker", "runtime": vocabulary.RuntimePython, "source": noopSource,
	})
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{add}); !errors.Is(err, runner.ErrTemporary) {
		t.Fatalf("preparation with a missing worker: %v", err)
	}
	other := testdb.RepositoryLabel(t) + "2.example.com"
	if _, err := selected.CreateRepository(ctx, other); err != nil {
		t.Fatal(err)
	}
	neighbor, err := selected.Dataset(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := neighbor.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, recipesDeclarations()); err != nil {
		t.Fatalf("unselected repository preparation: %v", err)
	}
	if _, count, err := neighbor.CallFunction(ctx, substrate.ActorPerson, fn, args); err != nil || count != 1 {
		t.Fatalf("unselected repository: %d effects, %v", count, err)
	}
	if err := selected.Close(); err != nil {
		t.Fatal(err)
	}
	rollback, err := engine.OpenForTest(t, ctx, dsn, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rollback.Close() })
	ds, err = rollback.Dataset(ctx, testdb.Repository(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, count, err := ds.CallFunction(ctx, substrate.ActorPerson, fn, args); err != nil || count != 1 {
		t.Fatalf("explicit rollback: %d effects, %v", count, err)
	}
}
