package vocabulary_test

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/geoah/substrate/internal/vocabulary"
)

// agAuthority renders a minimal authority carrying one function tool and one agent
// whose data is the given YAML block (indented under data:).
func agAuthority(agData string) string {
	return `kind: substrate.reamde.dev/core/package
metadata:
  id: ag.example.com/ag
data:
  authority: ag.example.com
  package: ag
  version: 1
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: ag.example.com/ag/widget
data:
  authority: ag.example.com
  package: ag
  names: {singular: widget}
  properties:
    name: {type: string}
---
kind: substrate.reamde.dev/core/function
metadata:
  id: ag.example.com/ag/annotate
data:
  authority: ag.example.com
  package: ag
  description: annotates a widget
  runtime: python
  source: "def main(input, host): return {}"
  permissions:
    writes: [ag.example.com/ag/widget]
---
kind: substrate.reamde.dev/core/agent
metadata:
  id: ag.example.com/ag/sorter
data:
  authority: ag.example.com
  package: ag
  description: files widgets where they belong
  prompt: You sort widgets.
  provider: default
  model: claude-opus-5
---
kind: substrate.reamde.dev/core/agent
metadata:
  id: ag.example.com/ag/classifier
data:
  authority: ag.example.com
  package: ag
` + agData
}

func loadAgAuthority(t *testing.T, agData string) (*vocabulary.Registry, error) {
	t.Helper()
	fsys := fstest.MapFS{"ag.example.com/ag/all.yaml": &fstest.MapFile{Data: []byte(agData)}}
	return vocabulary.LoadFS(fsys)
}

// coreHostStub is the minimum of core an agent fixture needs to NAME a built-in.
// The four built-ins are `runtime: host` function records, so
// `{function: substrate.reamde.dev/core/query}` resolves against the registry
// like any other callable — a fixture declaring no core cannot name one, which is
// exactly the refusal a real repository gets for a function nobody installed.
// (`host` is admissible here because LoadFS builds `builtin`.)
const coreHostStub = `kind: substrate.reamde.dev/core/package
metadata:
  id: substrate.reamde.dev/core
data:
  authority: substrate.reamde.dev
  package: core
  version: 1
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: substrate.reamde.dev/core/recordpatchrequest
data:
  authority: substrate.reamde.dev
  package: core
  names: {singular: recordpatchrequest}
  properties:
    op: {type: string}
---
kind: substrate.reamde.dev/core/function
metadata:
  id: substrate.reamde.dev/core/query
data:
  authority: substrate.reamde.dev
  package: core
  description: reads records under the caller's allowlist
  runtime: host
---
kind: substrate.reamde.dev/core/function
metadata:
  id: substrate.reamde.dev/core/write
data:
  authority: substrate.reamde.dev
  package: core
  description: writes one record under the calling agent's emit
  runtime: host
---
kind: substrate.reamde.dev/core/function
metadata:
  id: substrate.reamde.dev/core/propose
data:
  authority: substrate.reamde.dev
  package: core
  description: lands a reviewed change request
  runtime: host
  permissions:
    writes: [substrate.reamde.dev/core/recordpatchrequest]
`

// loadAgAuthorityWithCore is loadAgAuthority with the core stub beside it, for
// the fixtures that name a built-in.
func loadAgAuthorityWithCore(t *testing.T, agData string) (*vocabulary.Registry, error) {
	t.Helper()
	fsys := fstest.MapFS{
		"ag.example.com/ag/all.yaml":          &fstest.MapFile{Data: []byte(agData)},
		"substrate.reamde.dev/core/core.yaml": &fstest.MapFile{Data: []byte(coreHostStub)},
	}
	return vocabulary.LoadFS(fsys)
}

// A temperature outside 0..2 is refused at load, so no projected agent or
// provider record can violate the kind's own `min: 0`/`max: 2` (which the
// upgrade narrowing check does not police). One validator serves the manifest
// and the provider defaults both.
func TestParseAgentParamsTemperatureBound(t *testing.T) {
	for _, temp := range []float64{-0.1, 2.1, 3} {
		if _, err := vocabulary.ParseAgentParams(map[string]any{"temperature": temp}); err == nil {
			t.Fatalf("temperature %v accepted, want refused", temp)
		}
	}
	for _, temp := range []float64{0, 1, 2} {
		p, err := vocabulary.ParseAgentParams(map[string]any{"temperature": temp})
		if err != nil {
			t.Fatalf("temperature %v refused: %v", temp, err)
		}
		if p.Temperature == nil || float64(*p.Temperature) != temp {
			t.Fatalf("temperature %v parsed as %v", temp, p.Temperature)
		}
	}
}

// reasoningEffort is held to the declared set, and to it alone: the kinds
// declare the same seven as an enum, so a value the loader waved through would
// project a record the kind refuses. An absent one parses as empty, which is
// what makes "do not name one" distinguishable from "none".
func TestParseAgentParamsReasoningEffortSet(t *testing.T) {
	for _, effort := range []any{"None", "off", "highest", "", 3, true} {
		if _, err := vocabulary.ParseAgentParams(map[string]any{"reasoningEffort": effort}); err == nil {
			t.Fatalf("reasoningEffort %v accepted, want refused", effort)
		}
	}
	for _, effort := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		p, err := vocabulary.ParseAgentParams(map[string]any{"reasoningEffort": effort})
		if err != nil {
			t.Fatalf("reasoningEffort %q refused: %v", effort, err)
		}
		if p.ReasoningEffort != effort {
			t.Fatalf("reasoningEffort %q parsed as %q", effort, p.ReasoningEffort)
		}
	}
	p, err := vocabulary.ParseAgentParams(map[string]any{"maxTokens": 8.0})
	if err != nil || p.ReasoningEffort != "" {
		t.Fatalf("unnamed reasoningEffort = %q (%v)", p.ReasoningEffort, err)
	}
}

func TestAgentLoads(t *testing.T) {
	r, err := loadAgAuthority(t, agAuthority(`  description: classifies widgets
  prompt: You classify widgets.
  provider: default
  model: claude-opus-5
  tools:
    - {function: ag.example.com/ag/annotate, name: markWidget, description: marks one widget}
  subagents: [ag.example.com/ag/sorter]
  budgets: {maxTurns: 4, depth: 2}
  permissions:
    writes:
      - ag.example.com/ag/widget
      - substrate.reamde.dev/core/recordpatchrequest
    reads:
      kinds: [ag.example.com/ag/widget]
`))
	// recordpatchrequest lives in core, which this fixture does not declare
	// — resolution must fail on exactly that, proving emit resolves.
	if err == nil || !strings.Contains(err.Error(), "substrate.reamde.dev/core/recordpatchrequest") {
		t.Fatalf("emit did not resolve against the registry: %v", err)
	}
	_ = r
}

func TestAgentLoadsWithoutCoreEmit(t *testing.T) {
	r, err := loadAgAuthority(t, agAuthority(`  description: classifies widgets
  prompt: You classify widgets.
  provider: default
  model: claude-opus-5
  tools:
    - {function: ag.example.com/ag/annotate, name: markWidget}
  subagents: [ag.example.com/ag/sorter]
  budgets: {maxTurns: 4, depth: 2}
  permissions:
    writes: [ag.example.com/ag/widget]
    reads:
      kinds: [ag.example.com/ag/widget]
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
	if err != nil {
		t.Fatal(err)
	}
	if ag.Actor() != "agent:ag.example.com:ag:classifier" {
		t.Fatalf("actor %q", ag.Actor())
	}
	if ag.Budgets.MaxTurns != 4 || ag.Budgets.Depth != 2 || ag.Budgets.MaxToolCalls != vocabulary.DefaultAgentToolCalls {
		t.Fatalf("budgets %+v", ag.Budgets)
	}
	if len(ag.Tools) != 1 || ag.Tools[0].Name != "markWidget" || ag.Tools[0].Callable != "ag.example.com/ag/annotate" {
		t.Fatalf("tools %+v", ag.Tools)
	}
	if ag.Reads == nil || ag.Reads.Calls != vocabulary.DefaultReadCalls {
		t.Fatalf("reads %+v", ag.Reads)
	}
}

// The query built-in rides the reads allowlist, write rides the emit
// allowlist, and hiddenFromChat is an ordinary parsed flag: one manifest
// proves all three. The built-ins are named BY IDENTITY, and the derived
// Builtin word is what the grant checks and the loop's dispatch read off the
// resolved entry.
func TestAgentBuiltinsAndHiddenFromChat(t *testing.T) {
	r, err := loadAgAuthorityWithCore(t, agAuthority(`  description: reads and writes the graph
  prompt: You tend widgets.
  provider: default
  model: claude-opus-5
  hiddenFromChat: true
  tools:
    - {function: substrate.reamde.dev/core/query}
    - {function: substrate.reamde.dev/core/write}
  permissions:
    writes: [ag.example.com/ag/widget]
    reads:
      kinds: [ag.example.com/ag/widget]
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
	if err != nil {
		t.Fatal(err)
	}
	if !ag.HiddenFromChat {
		t.Fatal("hiddenFromChat did not parse")
	}
	if len(ag.Tools) != 2 ||
		ag.Tools[0].Builtin != vocabulary.AgentToolQuery ||
		ag.Tools[1].Builtin != vocabulary.AgentToolWrite {
		t.Fatalf("tools %+v", ag.Tools)
	}
	// The unmarked sibling reads as chattable.
	sorter, err := r.ResolveAgent("ag.example.com/ag/sorter")
	if err != nil {
		t.Fatal(err)
	}
	if sorter.HiddenFromChat {
		t.Fatal("sorter is not declared hiddenFromChat")
	}
}

// An agent says how a call of it by another one reads, and may place what it
// is asked and nothing else.
func TestAgentDeclaresALine(t *testing.T) {
	load := func(line string) (*vocabulary.Registry, error) {
		return loadAgAuthorityWithCore(t, agAuthority(`  description: sorts widgets
  prompt: You sort widgets.
  provider: default
  model: claude-opus-5
`+line))
	}
	r, err := load("  line: {icon: records, action: Sort widgets, doing: \"Sorting widgets: {input}\", done: Sorted widgets}\n")
	if err != nil {
		t.Fatal(err)
	}
	ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
	if err != nil {
		t.Fatal(err)
	}
	if ag.Line == nil || ag.Line.Icon != "records" || ag.Line.Doing != "Sorting widgets: {input}" {
		t.Fatalf("line %+v", ag.Line)
	}
	if g, _ := r.PackageByName("ag.example.com/ag"); g.NeedsDialect != 10 {
		t.Fatalf("the package needs dialect %d, want 10", g.NeedsDialect)
	}
	_, err = load("  line: {action: Sort, doing: \"Sorting in {thread}\", done: Sorted}\n")
	wantContains(t, err, "data.line: doing: {thread} is not a declared argument")
	_, err = load("  line: {action: Sort, doing: Sorting, done: Sorted, failed: Failed}\n")
	wantContains(t, err, `unknown key "failed"`)
}

// An agent's purpose takes a kind's three words and nothing else, and an
// absent key stays absent: the reader takes it as primary, the declaration
// never gains it.
func TestAgentPurpose(t *testing.T) {
	body := func(purpose string) string {
		return `  description: sorts widgets
  prompt: You sort widgets.
  provider: default
  model: claude-opus-5
` + purpose
	}
	for _, p := range []string{vocabulary.PurposePrimary, vocabulary.PurposeSupporting, vocabulary.PurposeInternal} {
		r, err := loadAgAuthorityWithCore(t, agAuthority(body("  purpose: "+p+"\n")))
		if err != nil {
			t.Fatalf("%s: load: %v", p, err)
		}
		ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
		if err != nil {
			t.Fatal(err)
		}
		if ag.Purpose != p {
			t.Fatalf("purpose = %q, want %q", ag.Purpose, p)
		}
	}

	r, err := loadAgAuthorityWithCore(t, agAuthority(body("")))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
	if err != nil {
		t.Fatal(err)
	}
	if ag.Purpose != "" {
		t.Fatalf("an absent purpose parsed as %q", ag.Purpose)
	}
	if _, ok := ag.Definition["purpose"]; ok {
		t.Fatal("an absent purpose was written into the definition")
	}

	for _, bad := range []string{"  purpose: helper\n", "  purpose: 1\n", "  purpose: [primary]\n"} {
		_, err := loadAgAuthorityWithCore(t, agAuthority(body(bad)))
		if err == nil || !strings.Contains(err.Error(), "data.purpose:") ||
			!strings.Contains(err.Error(), `"supporting"`) {
			t.Fatalf("%q: err = %v, want a refusal naming the three purposes", bad, err)
		}
	}
}

func TestAgentRefusals(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"no prompt", `  description: d
  provider: default
  model: claude-opus-5
`, "data.prompt is required"},
		{"no provider", `  description: d
  prompt: p
`, "data.provider is required"},
		{"no model", `  description: d
  prompt: p
  provider: default
`, "data.model is required"},
		{"runsOn beside provider", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  runsOn: [anthropic:claude-opus-5-5]
`, "name exactly one of provider, providerInput and runsOn"},
		{"model beside runsOn", `  description: d
  prompt: p
  runsOn: [anthropic:claude-opus-5-5]
  model: claude-opus-5
`, "data.model does not belong beside runsOn"},
		{"empty runsOn", `  description: d
  prompt: p
  runsOn: []
`, "data.runsOn needs one to eight llm/model records"},
		{"runsOn names a model twice", `  description: d
  prompt: p
  runsOn: [anthropic:claude-opus-5-5, anthropic:claude-opus-5-5]
`, `data.runsOn names "anthropic:claude-opus-5-5" twice`},
		{"runsOn names a provider row", `  description: d
  prompt: p
  runsOn: [{ref: substrate.reamde.dev/llm/provider/anthropic}]
`, "is not a record of substrate.reamde.dev/llm/model"},
		{"unknown param", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  params: {topP: 0.5}
`, "data.params.topP is not a request param"},
		{"non-numeric temperature", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  params: {temperature: warm}
`, "data.params.temperature"},
		{"fractional maxTokens", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  params: {maxTokens: 1.5}
`, "data.params.maxTokens"},
		{"query without reads", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  tools: [{function: substrate.reamde.dev/core/query}]
`, "query needs data.permissions.reads"},
		{"propose without emit", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  tools: [{function: substrate.reamde.dev/core/propose}]
`, "propose needs substrate.reamde.dev/core/recordpatchrequest in data.permissions.writes"},
		{"write without emit", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  tools: [{function: substrate.reamde.dev/core/write}]
`, "write needs data.permissions.writes"},
		{"self sub-agent", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  subagents: [ag.example.com/ag/classifier]
`, "may not name itself"},
		{"depth above cap", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  budgets: {depth: 4}
`, "between 1 and 3"},
		{"unknown sub-agent", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  subagents: [ag.example.com/ag/ghost]
`, "unknown agent"},
		{"tool collides with sub-agent", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  tools:
    - {function: ag.example.com/ag/annotate, name: sorter}
  subagents: [ag.example.com/ag/sorter]
`, "collides with tool name"},
		{"a bare tool string", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  tools: [frobnicate]
`, `"frobnicate" is a bare string — an entry names its function`},
		// THE TOMBSTONE: the `builtin:` arm is deleted, whatever it named.
		{"the builtin arm", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  tools: [{builtin: query}]
`, `builtin "query" is deleted — the built-ins are function records: {function: substrate.reamde.dev/core/query}`},
		// The hoisted grants are deleted too: an agent's two live under
		// `permissions:` beside a function's five.
		{"the hoisted emit", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  emit: [ag.example.com/ag/widget]
`, `key "emit" is deleted — permissions.writes`},
		{"the hoisted reads", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  reads: {kinds: [ag.example.com/ag/widget]}
`, `key "reads" is deleted — permissions.reads`},
		{"a grant outside the agent's set", `  description: d
  prompt: p
  provider: default
  model: claude-opus-5
  permissions: {network: ["api.example.com"]}
`, `data.permissions: unknown key "network"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadAgAuthority(t, agAuthority(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got: %v", tc.want, err)
			}
		})
	}
}

// data.compaction: absent means on at the defaults, replaying every tool
// exchange, keepRecentTokens may be zero, and each bound refuses at load.
func TestAgentCompaction(t *testing.T) {
	load := func(block string) (*vocabulary.Agent, error) {
		t.Helper()
		r, err := loadAgAuthority(t, agAuthority(`  description: d
  prompt: p
  provider: default
  model: claude-opus-5
`+block))
		if err != nil {
			return nil, err
		}
		return r.ResolveAgent("ag.example.com/ag/classifier")
	}
	ag, err := load("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := vocabulary.AgentCompaction{
		Enabled:          true,
		ReserveTokens:    vocabulary.DefaultAgentReserveTokens,
		KeepRecentTokens: vocabulary.DefaultAgentKeepRecentTokens,
		ReplayTools:      vocabulary.AgentReplayToolsAll,
	}
	if ag.Compaction != want {
		t.Fatalf("defaults %+v", ag.Compaction)
	}
	ag, err = load("  compaction: {enabled: false, reserveTokens: 200, keepRecentTokens: 0, replayTools: none}\n")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if ag.Compaction != (vocabulary.AgentCompaction{Enabled: false, ReserveTokens: 200, KeepRecentTokens: 0, ReplayTools: vocabulary.AgentReplayToolsNone}) {
		t.Fatalf("parsed %+v", ag.Compaction)
	}
	for block, msg := range map[string]string{
		"  compaction: {reserveTokens: 0}\n":          "data.compaction.reserveTokens",
		"  compaction: {keepRecentTokens: -1}\n":      "data.compaction.keepRecentTokens",
		"  compaction: {keepRecentTokens: 1000001}\n": "data.compaction.keepRecentTokens",
		"  compaction: {enabled: yes please}\n":       "data.compaction.enabled",
		"  compaction: {window: 5}\n":                 "window",
		"  compaction: {replayTools: some}\n":         "data.compaction.replayTools",
		"  compaction: {replayTools: true}\n":         "data.compaction.replayTools",
	} {
		if _, err := load(block); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: err = %v, want %q", strings.TrimSpace(block), err, msg)
		}
	}
}

// budgets.spendCentsPerDay is optional and absence is not zero: an absent cap
// is no cap, 0 is a cap that holds every run, and a negative or fractional
// amount is refused.
func TestAgentSpendCapIsOptionalAndZeroIsACap(t *testing.T) {
	agent := func(budgets string) string {
		return `  description: classifies widgets
  prompt: You classify widgets.
  provider: default
  model: claude-opus-5
  budgets: ` + budgets + "\n"
	}
	for _, tc := range []struct {
		budgets string
		want    *int
	}{
		{budgets: `{maxTurns: 4}`, want: nil},
		{budgets: `{spendCentsPerDay: 0}`, want: new(0)},
		{budgets: `{spendCentsPerDay: 500, maxTurns: 4}`, want: new(500)},
	} {
		r, err := loadAgAuthority(t, agAuthority(agent(tc.budgets)))
		if err != nil {
			t.Fatalf("%s: load: %v", tc.budgets, err)
		}
		ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
		if err != nil {
			t.Fatal(err)
		}
		got := ag.Budgets.SpendCentsPerDay
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Fatalf("%s: spendCentsPerDay %v, want %v", tc.budgets, got, tc.want)
		}
	}
	for _, bad := range []string{`{spendCentsPerDay: -1}`, `{spendCentsPerDay: 2.5}`, `{spendCentsPerDay: lots}`} {
		if _, err := loadAgAuthority(t, agAuthority(agent(bad))); err == nil || !strings.Contains(err.Error(), "spendCentsPerDay") {
			t.Errorf("%s: loaded, or refused without naming the key: %v", bad, err)
		}
	}
}

// reasoningSummary is a bool and nothing else.
func TestReasoningSummaryParamIsABool(t *testing.T) {
	p, err := vocabulary.ParseAgentParams(map[string]any{"reasoningSummary": true})
	if err != nil || !p.ReasoningSummary {
		t.Fatalf("reasoningSummary true: %+v, %v", p, err)
	}
	for _, bad := range []any{"true", 1, nil} {
		if _, err := vocabulary.ParseAgentParams(map[string]any{"reasoningSummary": bad}); err == nil {
			t.Fatalf("reasoningSummary %v accepted, want refused", bad)
		}
	}
}

func TestEngineGuidanceIsOnUnlessParamsSayFalse(t *testing.T) {
	for _, tc := range []struct {
		params map[string]any
		want   bool
	}{
		{nil, true},
		{map[string]any{"engineGuidance": true}, true},
		{map[string]any{"engineGuidance": false}, false},
	} {
		if got := (&vocabulary.Agent{Params: tc.params}).EngineGuidance(); got != tc.want {
			t.Errorf("EngineGuidance(%v) = %v, want %v", tc.params, got, tc.want)
		}
	}
	if _, err := vocabulary.ParseAgentParams(map[string]any{"engineGuidance": "no"}); err == nil {
		t.Fatal("a non-bool engineGuidance parsed")
	}
}

// budgets.maxParallelTools defaults to DefaultAgentParallelTools and holds to
// 1–16: 1 is every call in turn, and 0 would be no call at all.
func TestAgentMaxParallelToolsIsBounded(t *testing.T) {
	agent := func(budgets string) string {
		return `  description: classifies widgets
  prompt: You classify widgets.
  provider: default
  model: claude-opus-5
  budgets: ` + budgets + "\n"
	}
	for _, tc := range []struct {
		budgets string
		want    int
	}{
		{budgets: `{maxTurns: 4}`, want: vocabulary.DefaultAgentParallelTools},
		{budgets: `{maxParallelTools: 1}`, want: 1},
		{budgets: `{maxParallelTools: 16}`, want: 16},
	} {
		r, err := loadAgAuthority(t, agAuthority(agent(tc.budgets)))
		if err != nil {
			t.Fatalf("%s: load: %v", tc.budgets, err)
		}
		ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
		if err != nil {
			t.Fatal(err)
		}
		if ag.Budgets.MaxParallelTools != tc.want {
			t.Fatalf("%s: maxParallelTools %d, want %d", tc.budgets, ag.Budgets.MaxParallelTools, tc.want)
		}
	}
	for _, bad := range []string{`{maxParallelTools: 0}`, `{maxParallelTools: 17}`, `{maxParallelTools: 2.5}`} {
		if _, err := loadAgAuthority(t, agAuthority(agent(bad))); err == nil || !strings.Contains(err.Error(), "maxParallelTools") {
			t.Errorf("%s: loaded, or refused without naming the key: %v", bad, err)
		}
	}
}

// runsOn is the third way to say what an agent runs on: llm/model records,
// best first, either spelled bare (the pin completes the kind) or as stored.
func TestAgentRunsOn(t *testing.T) {
	r, err := loadAgAuthority(t, agAuthority(`  description: d
  prompt: p
  runsOn:
    - anthropic:claude-opus-5-5
    - {ref: substrate.reamde.dev/llm/model/openai:gpt-5}
`))
	if err != nil {
		t.Fatal(err)
	}
	ag, err := r.ResolveAgent("ag.example.com/ag/classifier")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"anthropic:claude-opus-5-5", "openai:gpt-5"}; !slices.Equal(ag.RunsOn, want) || ag.Provider != "" || ag.Model != "" {
		t.Fatalf("runsOn %v, provider %q, model %q; want %v and neither", ag.RunsOn, ag.Provider, ag.Model, want)
	}
}

func TestAgentHighEffortCeilings(t *testing.T) {
	t.Parallel()
	agent := func(budgets string) string {
		return agAuthority(`  description: checks a report
  prompt: Check the report.
  provider: default
  model: test
  budgets: ` + budgets + "\n")
	}
	reg, err := loadAgAuthority(t, agent("{highEffortMaxTurns: 64, highEffortMaxToolCalls: 256}"))
	if err != nil {
		t.Fatal(err)
	}
	ag, err := reg.ResolveAgent("ag.example.com/ag/classifier")
	if err != nil || ag.Budgets.HighEffortMaxTurns != 64 || ag.Budgets.HighEffortMaxToolCalls != 256 || ag.Budgets.MaxTurns != vocabulary.DefaultAgentTurns {
		t.Fatalf("agent = %+v, error %v", ag, err)
	}
	for _, bad := range []string{
		"{maxTurns: 5, highEffortMaxTurns: 4}", "{highEffortMaxTurns: 65}",
		"{maxToolCalls: 4, highEffortMaxToolCalls: 3}", "{highEffortMaxToolCalls: 257}",
	} {
		if _, err := loadAgAuthority(t, agent(bad)); err == nil || !strings.Contains(err.Error(), "highEffortMax") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestResolveAgentAcceptsTheRecordPath(t *testing.T) {
	r, err := loadAgAuthority(t, agAuthority(`  description: classifies widgets
  prompt: You classify widgets.
  provider: default
  model: claude-opus-5
  budgets: {maxTurns: 4, depth: 2}
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, ref := range []string{
		"ag.example.com/ag/classifier",
		"substrate.reamde.dev/core/agent/ag.example.com/ag/classifier",
	} {
		ag, err := r.ResolveAgent(ref)
		if err != nil {
			t.Fatalf("resolve %q: %v", ref, err)
		}
		if ag.Identity() != "ag.example.com/ag/classifier" {
			t.Fatalf("resolve %q = %q", ref, ag.Identity())
		}
	}
	if _, err := r.ResolveAgent("substrate.reamde.dev/core/agent/ag.example.com/ag/nobody"); err == nil {
		t.Fatal("an unknown agent resolved")
	}
}

func TestExternalAgentValidation(t *testing.T) {
	base := func(extra string) string {
		return `kind: substrate.reamde.dev/core/package
metadata:
  id: ag.example.com/ext
data:
  authority: ag.example.com
  package: ext
  version: 1
---
kind: substrate.reamde.dev/core/agent
metadata:
  id: ag.example.com/ext/t3
data:
  authority: ag.example.com
  package: ext
  description: external coding harness
  runtime: external
` + extra
	}

	reg, err := loadAgAuthority(t, base(""))
	if err != nil {
		t.Fatalf("valid external agent refused: %v", err)
	}
	ag, err := reg.ResolveAgent("ag.example.com/ext/t3")
	if err != nil {
		t.Fatalf("resolve external agent: %v", err)
	}
	if !ag.IsExternal() || ag.Runtime != vocabulary.AgentRuntimeExternal {
		t.Fatalf("expected external runtime, got %q", ag.Runtime)
	}

	// Native-only fields are rejected on external agents.
	for _, field := range []struct {
		name string
		yaml string
	}{
		{"prompt", "  prompt: nope\n"},
		{"provider", "  provider: default\n"},
		{"model", "  model: claude-opus-5\n"},
		{"params", "  params: {temperature: 0.2}\n"},
		{"resume", "  resume: never\n"},
		{"permissions", "  permissions: {reads: [\"*\"]}\n"},
	} {
		if _, err := loadAgAuthority(t, base(field.yaml)); err == nil {
			t.Errorf("external agent accepted disallowed field %s", field.name)
		}
	}

	// Native agents still require prompt and provider selection.
	if _, err := loadAgAuthority(t, agAuthority("  description: missing prompt\n  provider: default\n  model: test\n")); err == nil {
		t.Error("native agent without prompt was accepted")
	}
	if _, err := loadAgAuthority(t, agAuthority("  description: missing provider\n  prompt: Hi.\n")); err == nil {
		t.Error("native agent without provider was accepted")
	}

	// A native agent's subagents: cannot reference an external agent.
	withSubagent := base("") + `---
kind: substrate.reamde.dev/core/agent
metadata:
  id: ag.example.com/ext/native
data:
  authority: ag.example.com
  package: ext
  description: native caller
  prompt: Call external.
  provider: default
  model: test
  subagents:
    - ag.example.com/ext/t3
`
	if _, err := loadAgAuthority(t, withSubagent); err == nil {
		t.Error("native agent subagents accepted an external agent")
	}
}
