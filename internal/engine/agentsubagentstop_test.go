package engine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A sub-agent whose declaration waited out its window was
// reported to the owner as a budget too small: its caller read only
// `status: overbudget`. The answer now says what stopped it and which call
// it was in.
func TestASubagentStoppedByItsDeadlineSaysWhichCallTookTheTime(t *testing.T) {
	t.Parallel()
	sub := &vocabulary.Agent{Name: "architect"}
	o := &subagentOutcome{window: 300 * time.Second}
	o.noteTool("query", `{"record":null}`, true)
	o.noteTool("vocabulary", toolError("substrate/engine: apply ~/trips/flight: timeout: context deadline exceeded"), false)
	got := subagentResult(sub, &substrate.AgentResult{
		Thread: "t1", Status: threadOverBudget, Cause: substrate.CauseDeadline, Reason: reasonDeadline,
	}, o, nil)
	if got["cause"] != substrate.CauseDeadline || got["reason"] != reasonDeadline {
		t.Fatalf("cause %v reason %v", got["cause"], got["reason"])
	}
	failed, _ := got["failedCall"].(map[string]any)
	if failed["tool"] != "vocabulary" || !strings.Contains(failed["error"].(string), "apply ~/trips/flight") {
		t.Fatalf("failedCall = %v", got["failedCall"])
	}
	stopped, _ := got["stopped"].(string)
	for _, want := range []string{
		"architect ran out of time: it had 5 min, its own time limit.",
		"Its last call, vocabulary, failed: substrate/engine: apply",
		"so it is the call that took the time",
		"Its daily spend was not what stopped it.",
	} {
		if !strings.Contains(stopped, want) {
			t.Fatalf("stopped = %q, want it to say %q", stopped, want)
		}
	}
}

func TestASubagentCutShortByItsCallerSaysTheCallersTimeEnded(t *testing.T) {
	t.Parallel()
	o := &subagentOutcome{window: 95 * time.Second, callerBound: true}
	got := subagentResult(&vocabulary.Agent{Name: "architect"}, &substrate.AgentResult{
		Status: threadOverBudget, Cause: substrate.CauseDeadline, Reason: reasonDeadline,
	}, o, nil)
	if s := got["stopped"].(string); !strings.Contains(s, "it had 95 s, the time left in your own run.") {
		t.Fatalf("stopped = %q", s)
	}
	if _, ok := got["failedCall"]; ok {
		t.Fatalf("failedCall on a run with no failed call: %v", got)
	}
}

func TestALaterCallThatSucceededClearsTheFailedOne(t *testing.T) {
	t.Parallel()
	o := &subagentOutcome{}
	o.noteTool("query", toolError("no such kind"), false)
	o.noteTool("query", `{"records":[]}`, true)
	got := subagentResult(&vocabulary.Agent{Name: "librarian", Budgets: vocabulary.AgentBudgets{MaxTurns: 24}}, &substrate.AgentResult{
		Status: threadOverBudget, Cause: substrate.CauseTurnLimit,
	}, o, nil)
	if _, ok := got["failedCall"]; ok {
		t.Fatalf("failedCall after a later success: %v", got)
	}
	if s := got["stopped"].(string); s != "librarian used all 24 of its turns. Its daily spend was not what stopped it." {
		t.Fatalf("stopped = %q", s)
	}
}

func TestAFinishedSubagentAnswersAsBefore(t *testing.T) {
	t.Parallel()
	got := subagentResult(&vocabulary.Agent{Name: "architect"}, &substrate.AgentResult{Reply: "done", Thread: "t", Status: threadOK}, &subagentOutcome{}, nil)
	if len(got) != 3 || got["reply"] != "done" || got["status"] != threadOK {
		t.Fatalf("ok result = %v, want reply, thread and status alone", got)
	}
}

// A parent must see the bounded child-write evidence in the tool result it
// reads next, so it can reconcile helpers that changed overlapping records.
func TestSubagentResultExposesBoundedWriteEvidence(t *testing.T) {
	t.Parallel()
	writes := map[string]any{
		"thread": "child-1", "records": 2,
		"kinds": []any{"example.dev/tasks/task", "example.dev/notes/note"},
	}
	got := subagentResult(&vocabulary.Agent{Name: "helper"}, &substrate.AgentResult{
		Reply: "Prepared a proposal.", Thread: "child-1", Status: threadOK,
	}, &subagentOutcome{}, writes)

	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal helper result: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode helper result: %v", err)
	}
	w, _ := decoded["writes"].(map[string]any)
	if decoded["thread"] != "child-1" || decoded["reply"] != "Prepared a proposal." || w["thread"] != "child-1" || w["records"] != float64(2) {
		t.Fatalf("helper result does not expose its evidence and answer: %s", encoded)
	}
	if _, held := decoded["stopped"]; held {
		t.Fatalf("successful helper gained stop details: %s", encoded)
	}
}

func TestSubagentDeadlineReservesParentsFinalTurn(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 17, 33, 11, 0, time.UTC)
	// Long window (8 min left): reserves 1 min, leaving 7 min for child.
	longEnd := now.Add(8 * time.Minute)
	if got := subagentDeadline(longEnd, now); !got.Equal(longEnd.Add(-time.Minute)) {
		t.Fatalf("8m subagentDeadline = %v, want %v", got, longEnd.Add(-time.Minute))
	}
	// Short window (174 s left, as in Moss calling architect): reserves 34.8 s.
	shortLeft := 174 * time.Second
	shortEnd := now.Add(shortLeft)
	want := shortEnd.Add(-deadlineReserve(shortLeft))
	if got := subagentDeadline(shortEnd, now); !got.Equal(want) {
		t.Fatalf("174s subagentDeadline = %v, want %v", got, want)
	}
}
