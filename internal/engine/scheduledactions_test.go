package engine

import (
	"strings"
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

// A rule's COUNT is how often a schedule runs in all, as its maxRuns is, and
// the smaller one holds.
func TestAScheduleRunsAsOftenAsItsRuleCounts(t *testing.T) {
	t.Parallel()
	anchor := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		rule    string
		maxRuns any
		want    int
	}{
		{"FREQ=DAILY", nil, 20},
		{"FREQ=DAILY", 30, 30},
		{"FREQ=DAILY;COUNT=3", nil, 3},
		{"FREQ=DAILY;COUNT=30", nil, 30},
		{"FREQ=DAILY;COUNT=60", nil, 60},
		{"FREQ=DAILY;COUNT=3", 20, 3},
		{"FREQ=DAILY;COUNT=20", 3, 3},
		{"FREQ=DAILY;COUNT=0", nil, 20},
		{"FREQ=DAILY;COUNT=0", 30, 30},
		// A schedule an earlier version stored holds both, and still runs.
		{"FREQ=DAILY;COUNT=100", 20, 20},
	} {
		in := map[string]any{"rrule": tc.rule, "maxRuns": tc.maxRuns}
		parsed, err := parseScheduledRecurrence(in, anchor)
		if err != nil {
			t.Errorf("%v: %v", in, err)
			continue
		}
		if parsed.MaxRuns != tc.want || parsed.toMap()["maxRuns"] != tc.want {
			t.Errorf("%v runs %d times, stored as %v, want %d", in, parsed.MaxRuns, parsed.toMap()["maxRuns"], tc.want)
		}
	}
	// More runs than a schedule may have are refused when it is written. One
	// that was stored before runs as often as it may.
	over := map[string]any{"rrule": "FREQ=DAILY;COUNT=61"}
	if _, err := admitScheduledRecurrence(over, anchor); err == nil || !strings.Contains(err.Error(), "COUNT must be between 1 and 60") {
		t.Errorf("a rule that counts more runs than a schedule may have: %v", err)
	}
	if parsed, err := parseScheduledRecurrence(over, anchor); err != nil || parsed.MaxRuns != 60 {
		t.Errorf("a stored one runs %d times (%v), want 60", parsed.MaxRuns, err)
	}
	for _, in := range []map[string]any{
		{"rrule": "FREQ=DAILY;COUNT=60"},
		{"rrule": "FREQ=DAILY;COUNT=61", "maxRuns": 60},
	} {
		if parsed, err := admitScheduledRecurrence(in, anchor); err != nil || parsed.MaxRuns != 60 {
			t.Errorf("%v runs %d times (%v), want 60", in, parsed.MaxRuns, err)
		}
	}

	// However late a run is, it has a next one: how many are left is the
	// action's to say.
	late, err := parseScheduledRecurrence(map[string]any{"rrule": "FREQ=DAILY;COUNT=3"}, anchor)
	if err != nil {
		t.Fatal(err)
	}
	for after, want := range map[time.Duration]time.Duration{0: 24 * time.Hour, 25 * time.Hour: 48 * time.Hour, 100 * time.Hour: 120 * time.Hour} {
		if next, ok := nextOccurrenceAfter(late, anchor, anchor.Add(after)); !ok || !next.Equal(anchor.Add(want)) {
			t.Errorf("run %s late, it runs next at %v (%v), want %v", after, next, ok, anchor.Add(want))
		}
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

func TestAgentReachLacks(t *testing.T) {
	t.Parallel()
	all := agentReach{reads: []string{"*"}, functions: []string{"*"}, mcp: []vocabulary.MCPToolsFrom{{MCP: "*"}}}
	propose := []string{vocabulary.HostFunctionPropose}
	github := func(tools, effect []string) []vocabulary.MCPToolsFrom {
		return []vocabulary.MCPToolsFrom{{MCP: "github", Tools: tools, Effect: effect}}
	}
	for name, c := range map[string]struct {
		own, other agentReach
		want       string
	}{
		"nothing":                          {agentReach{}, agentReach{}, ""},
		"everything a pattern can name":    {all, agentReach{reads: []string{"acme/app/*"}, functions: []string{"acme/app/fetch"}, mcp: github(nil, nil)}, ""},
		"a package of an authority":        {agentReach{reads: []string{"acme/*"}}, agentReach{reads: []string{"acme/app/*", "acme/app/note"}}, ""},
		"an authority of a package":        {agentReach{reads: []string{"acme/app/*"}}, agentReach{reads: []string{"acme/*"}}, "reads acme/*"},
		"a host function no pattern takes": {all, agentReach{privileged: propose}, "calls " + propose[0] + " through a sub-agent"},
		"a host function both hold":        {agentReach{privileged: propose}, agentReach{privileged: propose}, ""},
		"one tool of a server":             {agentReach{mcp: github(nil, nil)}, agentReach{mcp: github([]string{"search"}, nil)}, ""},
		"every tool of a server":           {agentReach{mcp: github([]string{"search"}, nil)}, agentReach{mcp: github(nil, nil)}, "uses tools of the MCP server github"},
		"past the effect ceiling":          {agentReach{mcp: github(nil, []string{"read"})}, agentReach{mcp: github(nil, []string{"read", "write"})}, "uses tools of the MCP server github"},
	} {
		if got := c.own.lacks(c.other); got != c.want {
			t.Errorf("%s: lacks = %q, want %q", name, got, c.want)
		}
	}
}
