package engine_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/geoah/substrate/internal/applet"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/testdb"
)

const appletsV1YAML = `kind: substrate.reamde.dev/core/package
metadata:
  id: substrate.reamde.dev/applets
data:
  authority: substrate.reamde.dev
  package: applets
  stability: experimental
  version: 1
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: substrate.reamde.dev/applets/applet
data:
  authority: substrate.reamde.dev
  package: applets
  description: >-
    An applet over the owner's records.
  purpose: internal
  names:
    singular: applet
  displayTemplate: "{name}"
  properties:
    name:
      type: string
      required: true
      description: the applet's name
    screens:
      type: json
      description: the applet's screens
`

const appletsV2YAML = `kind: substrate.reamde.dev/core/package
metadata:
  id: substrate.reamde.dev/applets
data:
  authority: substrate.reamde.dev
  package: applets
  stability: experimental
  version: 2
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: substrate.reamde.dev/applets/applet
data:
  authority: substrate.reamde.dev
  package: applets
  description: >-
    An applet over the owner's records.
  purpose: internal
  names:
    singular: applet
  displayTemplate: "{name}"
  properties:
    name:
      type: string
      required: true
      description: the applet's name
    runtime:
      type: enum
      required: true
      values:
        - value: a2ui
          label: A2UI
      description: what draws the applet's screens
    screens:
      type: json
      description: the applet's screens
`

// appletMigrationTree returns a copy of the shipped tree with the legacy
// applets package installed at either v1 (pre-runtime) or v2 (required runtime).
func appletMigrationTree(t *testing.T, appletsYAML string) string {
	t.Helper()
	tree := shippedTree(t)
	dir := filepath.Join(tree, "substrate.reamde.dev", "applets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "applets.yaml"), []byte(appletsYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	return tree
}

// An applet written before an applet named its runtime is A2UI screens, and
// the migration says so before the shipped upgrade that requires a runtime
// meets it, so the upgrade lands rather than being refused over it.
func TestRepositoryMigrationNamesTheRuntimeOfEveryApplet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn, root := engine.MigratedDSN(t), t.TempDir()
	repo := testdb.Repository(t)

	svc := openTree(t, dsn, appletMigrationTree(t, appletsV1YAML), engine.WithDataRoot(root))
	if _, err := svc.CreateRepository(ctx, repo); err != nil {
		t.Fatalf("create on binary N: %v", err)
	}
	ds, err := svc.Dataset(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := planter(t, ds).PlantRecord(ctx, applet.Kind, "books", map[string]any{
		"name": "Books",
		"screens": map[string]any{"home": map[string]any{"title": "Books", "components": []any{
			map[string]any{"id": "root", "component": "Text", "text": "Books"},
		}}},
	}); err != nil {
		t.Fatalf("plant an applet as binary N stored it: %v", err)
	}
	raw, err := engine.OpenScopedDB(dsn, repo, engine.RoleApp)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	rmClearLedger(t, dsn, repo)
	_ = svc.Close()

	// Binary N+1.
	svc = openTree(t, dsn, appletMigrationTree(t, appletsV2YAML), engine.WithDataRoot(root))
	ds, err = svc.Dataset(ctx, repo)
	if err != nil {
		t.Fatalf("open on binary N+1: %v", err)
	}
	if got := rmLedger(t, raw); got[4] != "name_applet_runtimes" {
		t.Fatalf("ledger = %v, want migration 4 recorded", got)
	}
	if got := mustGet(t, ds, applet.Kind, "books").Properties["runtime"]; got != applet.RuntimeA2UI {
		t.Fatalf("the applet's runtime = %v, want %s", got, applet.RuntimeA2UI)
	}
	kind, err := ds.KindByRef(ctx, applet.Kind)
	if err != nil {
		t.Fatal(err)
	}
	runtime, _ := kind.Definition["properties"].(map[string]any)["runtime"].(map[string]any)
	if runtime["required"] != true {
		t.Fatalf("the upgrade did not land: the applet kind's runtime is %v", runtime)
	}
	statuses, err := ds.BundleStatuses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range statuses {
		if st.ID == "substrate.reamde.dev/applets" && st.Quarantined {
			t.Fatalf("the applets package is quarantined: %s", st.QuarantineReason)
		}
	}
}
