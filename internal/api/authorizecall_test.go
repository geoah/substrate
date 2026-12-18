package api

import (
	"testing"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestAuthorizeCallSkipsHostFunctions(t *testing.T) {
	s, err := scope.Parse("call:*")
	if err != nil {
		t.Fatal(err)
	}
	fns := []functionRow{
		{
			rec: &substrate.Record{
				Kind:       kindFunction,
				ID:         vocabulary.HostFunctionQuery,
				Properties: map[string]any{"runtime": vocabulary.RuntimeHost, "description": "query"},
			},
			reach: functionReach{reads: []string{"*"}},
		},
		{
			rec: &substrate.Record{
				Kind:       kindFunction,
				ID:         "notes.example.org/tasks/summarize",
				Properties: map[string]any{"runtime": vocabulary.RuntimePython, "description": "summarize"},
			},
			reach: functionReach{reads: []string{"notes.example.org/tasks/task"}},
		},
	}
	got := matchedFunctions(s, fns, nil, nil)
	if len(got) != 1 || got[0].Identity != "notes.example.org/tasks/summarize" {
		t.Fatalf("matchedFunctions = %+v, want only summarize (host function skipped)", got)
	}
}
