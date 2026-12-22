package engine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A package upgrade that rewrites a stored server is no edit of its address:
// the credential stays, and an address refused on arrival today does not
// refuse the upgrade.
func TestBootUpgradeKeepsMCPCredentials(t *testing.T) {
	t.Setenv(egress.AllowVar, "10.0.0.0/8")
	ctx := context.Background()
	dsn := engine.MigratedDSN(t)
	old := openTree(t, dsn, shippedTree(t))
	if _, err := old.CreateRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatal(err)
	}
	ds, err := old.Dataset(ctx, testdb.Repository(t))
	if err != nil {
		t.Fatal(err)
	}
	mustPut(t, ds, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer, ID: "home",
		Properties: map[string]any{
			"label": "Home", "url": "http://mcp.home.example:8080/mcp",
			"auth": map[string]any{"type": "bearer"}, "authToken": "fixture-token",
		},
	})
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv(egress.AllowVar, "")

	tree := shippedTree(t)
	patchShipped(t, llmKind(tree, "mcpserver.yaml"), func(doc string) string {
		return pinVersion(t, strings.Replace(doc, "\n    label:\n", "\n    note:\n      type: string\n      required: true\n      default: added\n    label:\n", 1), "99")
	})
	next := openTree(t, dsn, tree)
	t.Cleanup(func() { _ = next.Close() })
	if ds, err = next.Dataset(ctx, testdb.Repository(t)); err != nil {
		t.Fatal(err)
	}
	rec, err := ds.Get(ctx, vocabulary.KindLLMMCPServer, "home")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Properties["note"] != "added" {
		t.Fatalf("the upgrade did not rewrite the stored server: %v", rec.Properties)
	}
	if rec.Properties["authToken"] != engine.Redacted || rec.Properties["lastError"] != nil || rec.Properties["url"] != "http://mcp.home.example:8080/mcp" {
		t.Fatalf("the upgrade changed the connection: %v", rec.Properties)
	}
}
