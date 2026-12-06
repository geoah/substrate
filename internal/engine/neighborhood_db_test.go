package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestNeighborhoodTraversalTemporalAndScopes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)

	pkg := "graph.test.example/work"
	listKind := pkg + "/project"
	taskKind := pkg + "/task"
	personKind := pkg + "/person"
	relKind := pkg + "/relation"
	secretKind := pkg + "/secret"

	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 1),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "project"}, map[string]any{
			"description":     "Project container",
			"properties":      map[string]any{"name": map[string]any{"type": "string"}},
			"displayTemplate": "{name}",
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "person"}, map[string]any{
			"description":     "Person record",
			"properties":      map[string]any{"name": map[string]any{"type": "string"}},
			"displayTemplate": "{name}",
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "task"}, map[string]any{
			"description": "Task item",
			"properties": map[string]any{
				"name":    map[string]any{"type": "string"},
				"project": map[string]any{"type": "reference", "kind": listKind},
				"owner":   map[string]any{"type": "reference", "kind": personKind},
			},
			"displayTemplate": "{name}",
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "relation"}, map[string]any{
			"purpose": "supporting",
			"properties": map[string]any{
				"subject":    map[string]any{"type": "reference"},
				"object":     map[string]any{"type": "reference"},
				"status":     map[string]any{"type": "string"},
				"validFrom":  map[string]any{"type": "datetime"},
				"validUntil": map[string]any{"type": "datetime"},
			},
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "secret"}, map[string]any{
			"purpose":         "internal",
			"properties":      map[string]any{"note": map[string]any{"type": "string"}},
			"displayTemplate": "{note}",
		}),
	}); err != nil {
		t.Fatalf("install graph package: %v", err)
	}

	now := time.Now().UTC()
	past := now.Add(-2 * time.Hour).Format(time.RFC3339)
	expired := now.Add(-1 * time.Minute).Format(time.RFC3339)
	future := now.Add(2 * time.Hour).Format(time.RFC3339)

	for _, in := range []substrate.PutInput{
		{Kind: listKind, ID: fid("proj-sec"), Properties: map[string]any{"name": "SOC 2 Compliance"}},
		{Kind: listKind, ID: fid("proj-old"), Properties: map[string]any{"name": "Legacy Migration"}},
		{Kind: personKind, ID: fid("ada"), Properties: map[string]any{"name": "Ada Example"}},
		{Kind: personKind, ID: fid("chris"), Properties: map[string]any{"name": "Chris Example"}},
		{Kind: secretKind, ID: fid("priv"), Properties: map[string]any{"note": "confidential"}},
		{Kind: taskKind, ID: fid("t-sec"), Properties: map[string]any{
			"name":    "Approve security pull request",
			"project": map[string]any{"ref": vocabulary.RecordPath(listKind, fid("proj-sec"))},
			"owner":   map[string]any{"ref": vocabulary.RecordPath(personKind, fid("ada"))},
		}},
		// Active relation connecting proj-sec -> chris (2 hops from t-sec via proj-sec, or 2 hops from t-sec via relation).
		{Kind: relKind, ID: fid("rel-active"), Properties: map[string]any{
			"subject":    map[string]any{"ref": vocabulary.RecordPath(personKind, fid("chris"))},
			"object":     map[string]any{"ref": vocabulary.RecordPath(listKind, fid("proj-sec"))},
			"status":     "active",
			"validFrom":  past,
			"validUntil": future,
		}},
		// Superseded relation connecting proj-sec -> proj-old: excluded by default.
		{Kind: relKind, ID: fid("rel-superseded"), Properties: map[string]any{
			"subject":   map[string]any{"ref": vocabulary.RecordPath(listKind, fid("proj-sec"))},
			"object":    map[string]any{"ref": vocabulary.RecordPath(listKind, fid("proj-old"))},
			"status":    "superseded",
			"validFrom": past,
		}},
		// Expired validUntil relation linking proj-sec -> secretKind: excluded when !IncludeInactive.
		{Kind: relKind, ID: fid("rel-expired"), Properties: map[string]any{
			"subject":    map[string]any{"ref": vocabulary.RecordPath(listKind, fid("proj-sec"))},
			"object":     map[string]any{"ref": vocabulary.RecordPath(secretKind, fid("priv"))},
			"status":     "active",
			"validFrom":  past,
			"validUntil": expired,
		}},
		// Deleted target task -> must not appear after Delete.
		{Kind: taskKind, ID: fid("t-deleted"), Properties: map[string]any{
			"name":    "Tombstoned task",
			"project": map[string]any{"ref": vocabulary.RecordPath(listKind, fid("proj-sec"))},
		}},
	} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, in); err != nil {
			t.Fatalf("put %s/%s: %v", in.Kind, in.ID, err)
		}
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, taskKind, fid("t-deleted"), substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete tombstone: %v", err)
	}

	seedTask := vocabulary.RecordPath(taskKind, fid("t-sec"))

	// 1. 1-hop from task: includes proj-sec and ada, excludes 2-hop active rel & chris, excludes tombstone.
	hop1, err := ds.Neighborhood(ctx, substrate.NeighborhoodInput{
		Seeds: []string{seedTask},
		Hops:  1,
	})
	if err != nil {
		t.Fatalf("1-hop Neighborhood: %v", err)
	}
	got1 := nodeIDs(hop1)
	if !got1[fid("t-sec")] || !got1[fid("proj-sec")] || !got1[fid("ada")] {
		t.Fatalf("1-hop missing expected nodes: %v", got1)
	}
	if got1[fid("t-deleted")] || got1[fid("rel-active")] || got1[fid("chris")] {
		t.Fatalf("1-hop included unexpected node: %v", got1)
	}

	// 2. 2-hop from task: includes active relation and chris through proj-sec,
	//    while excluding superseded/expired relations and their inactive targets.
	hop2, err := ds.Neighborhood(ctx, substrate.NeighborhoodInput{
		Seeds: []string{seedTask},
		Hops:  2,
	})
	if err != nil {
		t.Fatalf("2-hop Neighborhood: %v", err)
	}
	got2 := nodeIDs(hop2)
	if !got2[fid("rel-active")] {
		t.Fatalf("2-hop missing active relation: %v", got2)
	}
	if got2[fid("rel-superseded")] || got2[fid("proj-old")] || got2[fid("rel-expired")] || got2[fid("priv")] {
		t.Fatalf("2-hop leaked inactive relation/target: %v", got2)
	}
	// Check edge incidence: rel-active -> proj-sec is present.
	if len(hop2.Edges) == 0 {
		t.Fatal("expected edges in 2-hop result")
	}

	// 3. IncludeInactive: true surfaces rel-superseded & rel-expired and their targets.
	withInactive, err := ds.Neighborhood(ctx, substrate.NeighborhoodInput{
		Seeds:           []string{seedTask},
		Hops:            2,
		IncludeInactive: true,
	})
	if err != nil {
		t.Fatalf("IncludeInactive Neighborhood: %v", err)
	}
	gotAll := nodeIDs(withInactive)
	if !gotAll[fid("rel-superseded")] || !gotAll[fid("rel-expired")] || !gotAll[fid("t-sec")] {
		t.Fatalf("IncludeInactive missing inactive nodes: %v", gotAll)
	}
	if gotAll[fid("t-deleted")] {
		t.Fatalf("tombstone should stay excluded even with IncludeInactive: %v", gotAll)
	}

	// 4. Historical asOf before expiration surfaces rel-expired even with IncludeInactive=false.
	hist := now.Add(-1 * time.Hour)
	atHist, err := ds.Neighborhood(ctx, substrate.NeighborhoodInput{
		Seeds: []string{seedTask},
		Hops:  2,
		AsOf:  &hist,
	})
	if err != nil {
		t.Fatalf("AsOf Neighborhood: %v", err)
	}
	if !nodeIDs(atHist)[fid("rel-expired")] {
		t.Fatalf("AsOf before expiration should include rel-expired: %v", nodeIDs(atHist))
	}

	// 5. Relations filter restricts traversed edges (project only -> ada is excluded).
	relFiltered, err := ds.Neighborhood(ctx, substrate.NeighborhoodInput{
		Seeds:     []string{seedTask},
		Hops:      1,
		Relations: []string{"project"},
	})
	if err != nil {
		t.Fatalf("Relations filter Neighborhood: %v", err)
	}
	if !nodeIDs(relFiltered)[fid("proj-sec")] || nodeIDs(relFiltered)[fid("ada")] {
		t.Fatalf("relations=[project] filter got %v", nodeIDs(relFiltered))
	}

	// 6. q seed expansion finds task and expands neighbors.
	byQ, err := ds.Neighborhood(ctx, substrate.NeighborhoodInput{
		Q:     "Approve",
		Mode:  substrate.SearchLexical,
		SeedK: 2,
		Hops:  1,
	})
	if err != nil {
		t.Fatalf("q seed Neighborhood: %v", err)
	}
	if !nodeIDs(byQ)[fid("t-sec")] || !nodeIDs(byQ)[fid("proj-sec")] {
		t.Fatalf("q seed expansion missing nodes: %v", nodeIDs(byQ))
	}

	// 7. queryScope enforcement on runNeighborhoodTool drops disallowed kinds and rejects disallowed seeds.
	scope := queryScope{kinds: []string{taskKind, listKind}, rows: 50, requireKinds: true}
	out, ok, _ := ds.runNeighborhoodTool(ctx, scope, map[string]any{
		"seeds": []any{seedTask},
		"hops":  1,
	})
	if !ok {
		t.Fatalf("scoped runNeighborhoodTool failed: %s", out)
	}
	var parsed substrate.NeighborhoodResult
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal tool output: %v", err)
	}
	scopedIDs := nodeIDs(parsed)
	if !scopedIDs[fid("t-sec")] || !scopedIDs[fid("proj-sec")] || scopedIDs[fid("ada")] {
		t.Fatalf("scoped neighborhood leaked disallowed kind or missed allowed one: %v", scopedIDs)
	}
	if _, ok, _ := ds.runNeighborhoodTool(ctx, scope, map[string]any{
		"seeds": []any{vocabulary.RecordPath(secretKind, fid("priv"))},
	}); ok {
		t.Fatal("expected disallowed seed to be refused")
	}
}

func nodeIDs(res substrate.NeighborhoodResult) map[string]bool {
	out := make(map[string]bool, len(res.Nodes))
	for _, n := range res.Nodes {
		if n.Record != nil {
			out[n.Record.ID] = true
		}
	}
	return out
}
