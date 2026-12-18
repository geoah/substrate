package engine_test

import (
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

func TestRefuseLocalFunctionsAtAdmission(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, ds := newCoreDataset(t, engine.WithoutLocalFunctions())
	docs := recipesDeclarations()
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err == nil || !strings.Contains(err.Error(), "SUBSTRATE_LOCAL_FUNCTIONS=refuse") {
		t.Fatalf("want a local function refusal, got %v", err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs[:len(docs)-1]); err != nil {
		t.Fatalf("kinds alone: %v", err)
	}
}

func TestRefuseStoredLocalFunctionsAfterRestart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	root := engine.WithDataRoot(t.TempDir())
	svc, ds, dsn, _ := publishingService(t, root)
	const fn = "~/recipes/add"
	if _, _, err := ds.CallFunction(ctx, substrate.ActorPerson, fn, map[string]any{}); err != nil {
		t.Fatalf("default policy: %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	for _, refuse := range []bool{true, false} {
		opts := []engine.Option{root}
		if refuse {
			opts = append(opts, engine.WithoutLocalFunctions())
		}
		reopened, err := engine.OpenForTest(t, ctx, dsn, opts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		ds, err := reopened.Dataset(ctx, testdb.Repository(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ds.Get(ctx, "~/recipes/recipe", breadID); err != nil {
			t.Fatalf("ordinary read: %v", err)
		}
		_, _, err = ds.CallFunction(ctx, substrate.ActorPerson, fn, map[string]any{})
		if refuse && (err == nil || !strings.Contains(err.Error(), "SUBSTRATE_LOCAL_FUNCTIONS=refuse")) {
			t.Fatalf("stored function: %v", err)
		}
		if !refuse && err != nil {
			t.Fatalf("resume: %v", err)
		}
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
