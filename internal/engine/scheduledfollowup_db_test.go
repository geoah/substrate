package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	followupTaskKind = "samples.substrate.reamde.dev/tasks/task"
	followupPkg      = "followup.example.com/flows"
)

// followupRepository is a repository of agents that differ in what they
// reach: `narrow` reads tasks and declares one sub-agent, `broad` takes
// everything through patterns, and the rest are what either may name as a
// scheduled follow-up. Each agent's model is its own name, so a test scripts
// one without the others reading it.
func followupRepository(t *testing.T, opts ...Option) (*dataset, *fakeLLM) {
	t.Helper()
	ds := openInternalDataset(t, opts...)
	fake := newFakeLLM(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "followupllm",
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-followup"},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}
	agent := func(name string, more map[string]any) map[string]any {
		data := map[string]any{
			"description": "The " + name + " agent",
			"prompt":      "You are " + name + ".",
			"provider":    "followupllm",
			"model":       name,
		}
		for k, v := range more {
			data[k] = v
		}
		return vocabulary.AgentManifest(followupPkg, name, data)
	}
	reads := func(kinds ...any) map[string]any {
		return map[string]any{"reads": map[string]any{"kinds": kinds}}
	}
	tool := func(fn string) map[string]any { return map[string]any{"function": fn} }
	docs := []map[string]any{
		vocabulary.PackageManifest(followupPkg, 0),
		vocabulary.FunctionManifest(followupPkg, "fetch", map[string]any{
			"description": "Fetch something.",
			"runtime":     "python",
			"source":      "def main(input):\n    return {}\n",
		}),
		agent("narrow", map[string]any{
			"tools": []any{tool(vocabulary.HostFunctionSchedule)}, "permissions": reads(followupTaskKind),
			"subagents": []any{followupPkg + "/declared"},
		}),
		agent("broad", map[string]any{
			"tools": []any{tool(vocabulary.HostFunctionSchedule)}, "permissions": reads("*"),
			"toolsFrom": []any{map[string]any{"functions": "*"}, map[string]any{"mcp": "*"}},
		}),
		agent("declared", map[string]any{"permissions": reads(typeProvider)}),
		agent("providers", map[string]any{"permissions": reads(typeProvider)}),
		agent("peer", map[string]any{"tools": []any{tool(vocabulary.HostFunctionQuery)}, "permissions": reads(followupTaskKind)}),
		agent("reader", map[string]any{"tools": []any{tool(vocabulary.HostFunctionQuery)}, "permissions": reads("*")}),
		agent("fetcher", map[string]any{"tools": []any{tool(followupPkg + "/fetch")}}),
		agent("taker", map[string]any{"toolsFrom": []any{map[string]any{"functions": followupPkg + "/*"}}}),
		agent("remote", map[string]any{"toolsFrom": []any{map[string]any{"mcp": "tracker"}}}),
		agent("viasub", map[string]any{"permissions": reads(followupTaskKind), "subagents": []any{followupPkg + "/reader"}}),
	}
	if _, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, docs); err != nil {
		t.Fatalf("apply the agents: %v", err)
	}
	return ds, fake
}

// scheduleFollowups has caller schedule one follow-up per target, runAt from
// now, and answers each tool result by target.
func scheduleFollowups(t *testing.T, ds *dataset, fake *fakeLLM, caller string, in time.Duration, targets ...string) map[string]string {
	t.Helper()
	calls := make([]fakeCall, 0, len(targets))
	for _, target := range targets {
		args, err := json.Marshal(map[string]any{
			"op": "create", "label": target, "runAt": nowUTC().Add(in).Format(time.RFC3339Nano),
			"followup": map[string]any{"agent": followupPkg + "/" + target, "prompt": "Carry on."},
		})
		if err != nil {
			t.Fatal(err)
		}
		calls = append(calls, fakeCall{name: "schedule", args: string(args)})
	}
	fake.script(caller, fakeTurn{calls: calls}, fakeTurn{content: "Done."})
	res, err := ds.CallAgent(context.Background(), followupPkg+"/"+caller, "schedule them")
	if err != nil {
		t.Fatalf("call %s: %v", caller, err)
	}
	rows := toolRowsByTurn(t, ds, res.Thread)
	if len(rows) != len(targets) {
		t.Fatalf("%s: %d tool results for %d calls", caller, len(rows), len(targets))
	}
	out := map[string]string{}
	for i, target := range targets {
		out[target], _ = rows[i]["content"].(string)
	}
	return out
}

// A follow-up runs under its own agent's reads and tools, so an agent that
// could name any other would borrow what its own declaration withholds. What a
// declared sub-agent reads, its caller already gets by calling it.
func TestAScheduledFollowupReachesNoFurtherThanItsCaller(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)

	refused := map[string]string{
		"reader":  "reads *",
		"fetcher": "calls " + followupPkg + "/fetch",
		"taker":   "calls " + followupPkg + "/*",
		"remote":  "uses tools of the MCP server tracker",
		"viasub":  "reads *",
	}
	targets := []string{"narrow", "declared", "providers", "peer"}
	for target := range refused {
		targets = append(targets, target)
	}
	slices.Sort(targets)
	for target, got := range scheduleFollowups(t, ds, fake, "narrow", time.Hour, targets...) {
		want, isRefused := refused[target]
		switch {
		case isRefused && (!strings.Contains(got, want) || !strings.Contains(got, "sub-agent of "+followupPkg+"/narrow")):
			t.Errorf("narrow scheduled %s: %s, want a refusal naming %q and the way out", target, got, want)
		case !isRefused && !strings.Contains(got, `"state":"scheduled"`):
			t.Errorf("narrow could not schedule %s: %s", target, got)
		}
	}
}

// An agent that takes everything through patterns, as the shipped assistant
// does, schedules any of the owner's agents without declaring it, one whose
// function is not offered to agents included.
func TestABroadAgentSchedulesAnyAgentItCovers(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	for target, got := range scheduleFollowups(t, ds, fake, "broad", time.Hour,
		"narrow", "declared", "providers", "peer", "reader", "fetcher", "taker", "remote", "viasub") {
		if !strings.Contains(got, `"state":"scheduled"`) {
			t.Errorf("broad could not schedule %s: %s", target, got)
		}
	}
}
