package reach_test

import (
	"context"
	"testing"

	"github.com/geoah/substrate/internal/reach"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type stubReader struct {
	records map[string]*substrate.Record
}

func (s stubReader) Get(_ context.Context, kind, id string) (*substrate.Record, error) {
	if r, ok := s.records[vocabulary.RecordPath(kind, id)]; ok {
		return r, nil
	}
	return nil, substrate.ErrNotFound
}

func (s stubReader) List(context.Context, substrate.Query) (*substrate.Page, error) {
	return &substrate.Page{}, nil
}

func TestReachCallableHostFunctionsAndAgents(t *testing.T) {
	ctx := context.Background()
	fnKind := vocabulary.CoreKind(vocabulary.DocFunction)
	agentKind := vocabulary.CoreKind(vocabulary.DocAgent)
	noteKind := "notes.example/pkg/note"

	queryRec := &substrate.Record{Kind: fnKind, ID: vocabulary.HostFunctionQuery, Properties: map[string]any{"runtime": vocabulary.RuntimeHost}}
	nbRec := &substrate.Record{Kind: fnKind, ID: vocabulary.HostFunctionNeighborhood, Properties: map[string]any{"runtime": vocabulary.RuntimeHost}}
	agentRec := &substrate.Record{
		Kind: agentKind, ID: "notes.example/pkg/reader",
		Properties: map[string]any{
			"tools": []any{
				map[string]any{"function": vocabulary.HostFunctionQuery},
				map[string]any{"function": vocabulary.HostFunctionNeighborhood},
			},
			"permissions": map[string]any{
				"reads": map[string]any{"kinds": []any{noteKind}},
			},
		},
	}

	reader := stubReader{records: map[string]*substrate.Record{
		vocabulary.RecordPath(fnKind, queryRec.ID):    queryRec,
		vocabulary.RecordPath(fnKind, nbRec.ID):       nbRec,
		vocabulary.RecordPath(agentKind, agentRec.ID): agentRec,
	}}

	for _, rec := range []*substrate.Record{queryRec, nbRec} {
		entries, err := reach.Callable(ctx, reader, rec)
		if err != nil {
			t.Fatalf("Callable(%s): %v", rec.ID, err)
		}
		if len(entries) != 1 || entries[0].Pattern != "*" || entries[0].Write {
			t.Fatalf("Callable(%s) = %+v, want single read-wildcard entry", rec.ID, entries)
		}
	}

	// Agent using core/query and core/neighborhood as tools retains only its own declared reads.
	entries, err := reach.Callable(ctx, reader, agentRec)
	if err != nil {
		t.Fatalf("Callable(agent): %v", err)
	}
	if len(entries) != 1 || entries[0].Pattern != noteKind || entries[0].Write {
		t.Fatalf("Callable(agent) = %+v, want only %s", entries, noteKind)
	}
}
