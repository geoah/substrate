package engine

import (
	"testing"
	"time"

	"github.com/geoah/substrate/internal/vocabulary"
)

func TestWritesSubsetAndIntersection(t *testing.T) {
	t.Parallel()
	if !writesSubsetOf([]string{"acme/pkg/task"}, []string{"acme/pkg/*"}) {
		t.Fatal("expected specific kind to be covered by package glob")
	}
	if !writesSubsetOf([]string{"acme/pkg/task"}, []string{"*"}) {
		t.Fatal("expected * to cover all kinds")
	}
	if writesSubsetOf([]string{"acme/*"}, []string{"acme/pkg/task"}) {
		t.Fatal("narrow caller cannot cover broad glob")
	}
	got := intersectWrites([]string{"acme/pkg/*"}, []string{"acme/pkg/task", "other/pkg/note"})
	if len(got) != 1 || got[0] != "acme/pkg/task" {
		t.Fatalf("unexpected intersection: %v", got)
	}
}

func TestParseScheduledRecurrenceAndNextOccurrence(t *testing.T) {
	t.Parallel()
	anchor := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

	if _, err := parseScheduledRecurrence(map[string]any{"rrule": "FREQ=SECONDLY;INTERVAL=10"}, anchor); err == nil {
		t.Fatal("expected SECONDLY frequency to be refused")
	}
	if _, err := parseScheduledRecurrence(map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 61}, anchor); err == nil {
		t.Fatal("expected maxRuns > 60 to be refused")
	}
	if _, err := parseScheduledRecurrence(map[string]any{"rrule": "FREQ=DAILY", "timezone": "Not/AZone"}, anchor); err == nil {
		t.Fatal("expected invalid timezone to be refused")
	}

	parsed, err := parseScheduledRecurrence(map[string]any{
		"rrule":    "FREQ=DAILY",
		"timezone": "America/New_York",
		"maxRuns":  10,
		"missed":   "skip",
	}, anchor)
	if err != nil {
		t.Fatalf("parseScheduledRecurrence: %v", err)
	}
	next, ok := nextOccurrenceAfter(parsed, anchor, anchor)
	if !ok {
		t.Fatal("expected next occurrence")
	}
	want := anchor.Add(24 * time.Hour)
	if !next.Equal(want) {
		t.Fatalf("got next %v, want %v", next, want)
	}
}

func TestPreconditionsAndSubjectClosure(t *testing.T) {
	t.Parallel()
	row := &erow{
		ID: "task-1",
		States: map[string]string{
			"status": "open",
		},
		Props: map[string]any{
			"priority": float64(1),
		},
	}
	ok, _, err := evalPreconditions(row, map[string]any{
		"states":     map[string]any{"status": "open"},
		"properties": map[string]any{"priority": float64(1)},
	})
	if err != nil || !ok {
		t.Fatalf("expected precondition to pass, got ok=%v err=%v", ok, err)
	}
	ok, _, err = evalPreconditions(row, map[string]any{
		"state":  "status",
		"equals": "done",
	})
	if err != nil || ok {
		t.Fatalf("expected unmet state precondition, got ok=%v err=%v", ok, err)
	}
	if isSubjectClosedRow(row) {
		t.Fatal("expected open row not to be closed")
	}
	row.States["status"] = "done"
	if !isSubjectClosedRow(row) {
		t.Fatal("expected done row to be closed")
	}
	row.States["status"] = "dropped"
	if !isSubjectClosedRow(row) {
		t.Fatal("expected dropped row to be closed")
	}
}

func TestAuthorizeScheduledFollowupAgent(t *testing.T) {
	t.Parallel()
	caller := &vocabulary.Agent{
		Name:      "caller",
		Package:   "acme/app",
		Emit:      []string{"acme/app/note"},
		Subagents: []string{"acme/app/trustedsub"},
	}
	reg := (&vocabulary.Registry{})
	_ = reg

	l := &agentLoop{
		ag:   caller,
		emit: []string{"acme/app/note"},
		ds:   &dataset{},
	}
	// Self always allowed without registry tools check.
	if err := l.authorizeScheduledFollowupAgent(caller); err != nil {
		t.Fatalf("self should be allowed: %v", err)
	}
	// Declared subagent allowed.
	sub := &vocabulary.Agent{Name: "trustedsub", Package: "acme/app", Emit: []string{"*"}}
	if err := l.authorizeScheduledFollowupAgent(sub); err != nil {
		t.Fatalf("declared subagent should be allowed: %v", err)
	}
	// Internal non-subagent refused.
	internalAg := &vocabulary.Agent{Name: "internal", Package: "acme/other", Purpose: vocabulary.PurposeInternal}
	if err := l.authorizeScheduledFollowupAgent(internalAg); err == nil {
		t.Fatal("expected internal non-subagent to be refused")
	}
	// Unrelated agent whose writes exceed caller refused.
	wideAg := &vocabulary.Agent{Name: "wide", Package: "acme/other", Emit: []string{"acme/other/secret"}}
	if err := l.authorizeScheduledFollowupAgent(wideAg); err == nil {
		t.Fatal("expected unrelated agent with wider emit grants to be refused")
	}
}
