package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// CheckWorkerDispatch exercises the dispatcher and agent loop on the same
// worker and copied notes sample as TestFunctionWorkerEngine.
func CheckWorkerDispatch(t *testing.T, d substrate.Dataset) {
	t.Helper()
	ds := d.(*dataset)
	if !ds.usesFunctionWorker() {
		t.Fatal("expected an isolated worker")
	}
	t.Run("schedule and record triggers", func(t *testing.T) { checkWorkerTriggers(t, ds) })
	t.Run("agent tool", func(t *testing.T) { checkWorkerAgentTool(t, ds) })
}

func checkWorkerTriggers(t *testing.T, ds *dataset) {
	const pkg = "~/worker"
	docs := []map[string]any{
		vocabulary.KindManifest(pkg, map[string]any{"singular": "tick"}, map[string]any{
			"properties": map[string]any{"mode": map[string]any{"type": "string"}},
		}),
		vocabulary.FunctionManifest(pkg, "clock", map[string]any{
			"description": "Write one tick per scheduled fire.", "runtime": vocabulary.RuntimePython,
			"permissions": map[string]any{"writes": []any{pkg + "/tick"}},
			"source": `
def main(input, host):
    fire = input["envelope"]["fire"]
    host.effects.put("~/worker/tick", "tick-" + fire["id"], properties={"mode": input["mode"]})
    return {}
`,
		}),
		vocabulary.FunctionManifest(pkg, "copytick", map[string]any{
			"description": "Copy each new tick into a note.", "runtime": vocabulary.RuntimePython,
			"permissions": map[string]any{"writes": []any{"~/notes/note"}},
			"source": `
def main(input, host):
    tick = input["envelope"]["record"]
    host.effects.put("~/notes/note", tick["id"],
                     properties={"text": tick["properties"]["mode"] + " " + input["mode"]})
    return {}
`,
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, docs); err != nil {
		t.Fatal(err)
	}
	putTrigger := func(name string, source map[string]any) string {
		t.Helper()
		return mustPutInternal(t, ds, substrate.PutInput{Kind: typeTrigger, Properties: map[string]any{
			"source": source, "callable": vocabulary.RecordPath(kindFunction, pkg+"/"+name),
		}}).ID
	}
	at := nowUTC().Add(-30 * time.Minute).Truncate(time.Minute)
	clock := putTrigger("clock", map[string]any{"schedule": map[string]any{
		"recurrence": "FREQ=HOURLY", "timezone": "UTC", "startsAt": at.Format(time.RFC3339),
	}})
	copyTick := putTrigger("copytick", map[string]any{"record": map[string]any{
		"kinds": []any{pkg + "/tick"}, "ops": []any{"create"},
	}})
	processOnce(t, ds) // Initialize the cursors, then make exactly one fire due.
	rewindSchedule(t, ds, clock, at.Add(-time.Minute))
	processOnce(t, ds)
	processOnce(t, ds) // The record lane may have finished before the scheduled write.
	processOnce(t, ds) // A further pass must not repeat either delivery.
	for _, id := range []string{clock, copyTick} {
		if n := runRowsFor(t, ds, id, runStatusOK); n != 1 {
			failures, err := ds.TriggerFailures(t.Context(), id)
			t.Fatalf("trigger %s: %d successful runs, want one, failures %v (%v)", id, n, failures, err)
		}
	}
	note := mustGetInternal(t, ds, "~/notes/note", "tick-"+fireID(at))
	if got := note.Properties["text"]; got != "schedule record" {
		t.Fatalf("note from the scheduled write and record delivery: %v", got)
	}
}

func checkWorkerAgentTool(t *testing.T, ds *dataset) {
	fake := newFakeLLM(t)
	mustPutInternal(t, ds, substrate.PutInput{Kind: typeProvider, ID: "workerllm", Properties: map[string]any{
		"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-workerllm",
		"pricing": []any{map[string]any{"model": "writer", "inputPer1M": "1", "outputPer1M": "5"}},
	}})
	agent := vocabulary.AgentManifest("~/worker", "writer", map[string]any{
		"description": "Save notes.", "prompt": "Save the note with savenote.",
		"provider": "workerllm", "model": "writer",
		"tools":       []any{map[string]any{"function": "~/notes/savenote"}},
		"permissions": map[string]any{"writes": []any{"~/notes/note"}},
	})
	if _, err := ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, []map[string]any{agent}); err != nil {
		t.Fatal(err)
	}
	const text = "agent note"
	fake.script("writer",
		fakeTurn{calls: []fakeCall{{"savenote", toolArgs(t, map[string]any{
			"text": text, "noteTitle": "Agent", "words": 2, "characters": len(text),
		})}}},
		fakeTurn{content: "Saved."},
	)
	res, err := ds.CallAgent(t.Context(), "~/worker/writer", text)
	if err != nil || res.Status != threadOK {
		t.Fatalf("call writer: %+v, %v", res, err)
	}
	row := toolRowOf(t, ds, res.Thread, "savenote")
	content, _ := row["content"].(string)
	var result struct {
		Output  struct{ Saved string }
		Effects int
	}
	if err := json.Unmarshal([]byte(content), &result); err != nil || row["ok"] != true || result.Effects != 1 {
		t.Fatalf("savenote tool result: %s (%v)", content, err)
	}
	if note := mustGetInternal(t, ds, "~/notes/note", result.Output.Saved); note.Properties["text"] != text {
		t.Fatalf("note saved by the agent: %+v", note)
	}
}
