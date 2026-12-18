package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

type neighborhoodStub struct {
	stubKinds
	got []substrate.NeighborhoodInput
	res substrate.NeighborhoodResult
}

func (n *neighborhoodStub) Kinds(context.Context) ([]substrate.KindInfo, error) {
	var out []substrate.KindInfo
	for _, r := range n.refs {
		k, _ := n.KindByRef(context.Background(), r)
		out = append(out, k)
	}
	return out, nil
}

func (n *neighborhoodStub) Neighborhood(_ context.Context, in substrate.NeighborhoodInput) (substrate.NeighborhoodResult, error) {
	n.got = append(n.got, in)
	return n.res, nil
}

func jsonBytes(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPostNeighborhoodValidationAndForwarding(t *testing.T) {
	ds := &neighborhoodStub{
		stubKinds: newStubKinds(personKind, taskKind),
		res: substrate.NeighborhoodResult{
			Nodes: []substrate.NeighborhoodNode{
				{Hop: 0, Record: &substrate.Record{Kind: personKind, ID: "ada", Properties: map[string]any{"name": "Ada"}}},
				{Hop: 1, Record: &substrate.Record{Kind: taskKind, ID: "t-1", Properties: map[string]any{"name": "Task"}}},
			},
			Edges: []substrate.NeighborhoodEdge{
				{SrcKind: taskKind, SrcID: "t-1", Property: "owner", DstKind: personKind, DstID: "ada"},
			},
		},
	}
	env := newStubEnv(t, ds)

	// Unknown JSON key -> 400.
	rec := env.do(t, http.MethodPost, "/api/v1/neighborhood", stubToken, map[string]any{
		"q":     "ada",
		"bogus": true,
	})
	wantErrorCode(t, rec, http.StatusBadRequest, codeBadRequest)

	// Unknown kind -> 404.
	rec = env.do(t, http.MethodPost, "/api/v1/neighborhood", stubToken, map[string]any{
		"q":     "ada",
		"kinds": []string{"nonexistent.example/pkg/thing"},
	})
	wantErrorCode(t, rec, http.StatusNotFound, codeNotFound)

	// Valid request forwards resolved kinds and returns subgraph.
	rec = env.do(t, http.MethodPost, "/api/v1/neighborhood", stubToken, map[string]any{
		"seeds": []string{personKind + "/ada"},
		"hops":  2,
		"kinds": []string{taskKind},
	})
	wantStatus(t, rec, http.StatusOK)
	got := decodeJSON[substrate.NeighborhoodResult](t, rec)
	if len(got.Nodes) != 2 || len(got.Edges) != 1 {
		t.Fatalf("unexpected response: %+v", got)
	}
	if len(ds.got) != 1 || ds.got[0].Hops != 2 || ds.got[0].Kinds[0] != taskKind {
		t.Fatalf("forwarded input = %+v", ds.got)
	}
}

func TestPostNeighborhoodScopedFiltering(t *testing.T) {
	ds := &neighborhoodStub{
		stubKinds: newStubKinds(personKind, taskKind),
		res: substrate.NeighborhoodResult{
			Nodes: []substrate.NeighborhoodNode{
				{Hop: 0, Record: &substrate.Record{Kind: personKind, ID: "ada", Properties: map[string]any{"name": "Ada"}}},
				{Hop: 1, Record: &substrate.Record{Kind: taskKind, ID: "t-1", Properties: map[string]any{"name": "Secret"}}},
			},
			Edges: []substrate.NeighborhoodEdge{
				{SrcKind: taskKind, SrcID: "t-1", Property: "owner", DstKind: personKind, DstID: "ada"},
			},
		},
	}
	svc := &stubService{
		ds:   ds,
		info: substrate.TokenInfo{ID: "app1", Label: "notes.example.org", ClientID: "app1", Scopes: []string{"read:" + personKind}},
	}
	env := &appEnv{t: t, h: newStubEnvOn(t, svc).h}

	// App cannot query disallowed seed kind -> 404.
	rec := env.do(http.MethodPost, "/api/v1/neighborhood", stubToken, jsonBytes(t, map[string]any{
		"seeds": []string{taskKind + "/t-1"},
	}), "application/json")
	wantErrorCode(t, rec, http.StatusNotFound, codeNotFound)

	// App with readable seed drops unreadable neighbor and incident edge,
	// narrows Kinds even when Seeds is non-empty, and clears false Truncated.
	ds.res.Truncated = true
	rec = env.do(http.MethodPost, "/api/v1/neighborhood", stubToken, jsonBytes(t, map[string]any{
		"seeds": []string{personKind + "/ada"},
		"hops":  1,
	}), "application/json")
	wantStatus(t, rec, http.StatusOK)
	got := decodeJSON[substrate.NeighborhoodResult](t, rec)
	if len(got.Nodes) != 1 || got.Nodes[0].Record.ID != "ada" || len(got.Edges) != 0 {
		t.Fatalf("scoped response leaked disallowed node/edge: %+v", got)
	}
	if got.Truncated {
		t.Fatalf("scoped response kept Truncated=true after filtering hidden nodes: %+v", got)
	}
	if len(ds.got) != 1 || len(ds.got[0].Kinds) != 1 || ds.got[0].Kinds[0] != personKind {
		t.Fatalf("scoped neighborhood did not narrow Kinds when Seeds was non-empty: %+v", ds.got)
	}
}
