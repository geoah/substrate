package engine

import (
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

func TestRecordActiveAt(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	past := now.Add(-1 * time.Hour).Format(time.RFC3339)
	future := now.Add(1 * time.Hour).Format(time.RFC3339)
	deleted := now

	cases := []struct {
		name string
		rec  *substrate.Record
		want bool
	}{
		{name: "nil", rec: nil, want: false},
		{name: "deleted", rec: &substrate.Record{DeletedAt: &deleted, Properties: map[string]any{"status": "active"}}, want: false},
		{name: "active-plain", rec: &substrate.Record{Properties: map[string]any{"status": "active"}}, want: true},
		{name: "active-empty-status", rec: &substrate.Record{Properties: map[string]any{"name": "Task"}}, want: true},
		{name: "superseded", rec: &substrate.Record{Properties: map[string]any{"status": "superseded"}}, want: false},
		{name: "rejected", rec: &substrate.Record{Properties: map[string]any{"status": "rejected"}}, want: false},
		{name: "validFrom-in-past", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validFrom": past}}, want: true},
		{name: "validFrom-in-future", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validFrom": future}}, want: false},
		{name: "validUntil-in-past", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validUntil": past}}, want: false},
		{name: "validUntil-at-asOf", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validUntil": now.Format(time.RFC3339)}}, want: false},
		{name: "validUntil-in-future", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validUntil": future}}, want: true},
		{name: "validTo-in-past", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validTo": past}}, want: false},
		{name: "validTo-in-future", rec: &substrate.Record{Properties: map[string]any{"status": "active", "validTo": future}}, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recordActiveAt(tc.rec, now); got != tc.want {
				t.Fatalf("recordActiveAt() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseNeighborhoodArgs(t *testing.T) {
	if _, msg := parseNeighborhoodArgs(map[string]any{}); msg == "" {
		t.Fatal("expected error for empty neighborhood args")
	}
	if _, msg := parseNeighborhoodArgs(map[string]any{"q": "sec", "bogus": true}); msg == "" {
		t.Fatal("expected strict JSON error for unknown arg")
	}
	if _, msg := parseNeighborhoodArgs(map[string]any{"q": "sec", "hops": 3}); msg == "" {
		t.Fatal("expected error for hops=3")
	}
	if _, msg := parseNeighborhoodArgs(map[string]any{"q": "sec", "limit": -1}); msg == "" {
		t.Fatal("expected error for negative limit")
	}
	in, msg := parseNeighborhoodArgs(map[string]any{
		"seeds":     []any{"samples.substrate.reamde.dev/tasks/task/t-1"},
		"hops":      2,
		"relations": []any{"subject", "object"},
		"limit":     40,
	})
	if msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	if in.Hops != 2 || in.Limit != 40 || len(in.Seeds) != 1 || len(in.Relations) != 2 {
		t.Fatalf("parsed unexpected NeighborhoodInput: %+v", in)
	}
}
