package engine

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
)

func noLabels(string) vocabulary.KindLabel { return vocabulary.KindLabel{} }

// engineToolOf is the tool a case is about: a host function as core declares
// it, a sub-agent, one of the loop's own tools, or none.
func engineToolOf(t *testing.T, reg *vocabulary.Registry, name, callable string) agentTool {
	t.Helper()
	if ident, isFunction := strings.CutPrefix(callable, kindFunction+"/"); isFunction {
		fn, err := reg.ResolveFunction(ident)
		if err != nil {
			t.Fatal(err)
		}
		return agentTool{fn: fn}
	}
	if ident, isAgent := strings.CutPrefix(callable, kindAgent+"/"); isAgent {
		return agentTool{sub: &vocabulary.Agent{Name: ident[strings.LastIndexByte(ident, '/')+1:]}}
	}
	if callable != "" {
		t.Fatalf("a case names %s, which is no tool of the engine", callable)
	}
	return agentTool{builtin: name}
}

// The engine's own words, held to the file every client can run.
func TestToolLineCasesOfTheEngine(t *testing.T) {
	raw, err := os.ReadFile("../../apps/kit/web/chat/cases/tool-lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Engine []struct {
			Name, Tool, Callable, Arguments string
			Environments                    map[string]string
			Want                            substrate.ToolLine
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Engine) == 0 {
		t.Fatal("the cases file has no engine cases")
	}
	reg, err := vocabulary.LoadFS(kinds.Seed())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range file.Engine {
		t.Run(c.Name, func(t *testing.T) {
			if c.Tool == "list_pending_approvals" {
				if got := approvalsLine(); got != c.Want {
					t.Fatalf("got  %+v\nwant %+v", got, c.Want)
				}
				return
			}
			l := &agentLoop{
				// No kind of the cases is declared here, so none has a label.
				ds:     &dataset{reg: reg},
				byName: map[string]agentTool{c.Tool: engineToolOf(t, reg, c.Tool, c.Callable)},
				choice: &sandboxChoice{labels: c.Environments},
			}
			if got := l.lineOf(llm.ToolCall{ID: "call_0", Name: c.Tool, Arguments: c.Arguments}); got != c.Want {
				t.Fatalf("got  %+v\nwant %+v", got, c.Want)
			}
		})
	}
}

func TestAHostLineUsesTheKindsDeclaredLabel(t *testing.T) {
	labels := func(kind string) vocabulary.KindLabel {
		switch kind {
		case "chat.example.com/chat/conversation":
			return vocabulary.KindLabel{Singular: "Channel", Plural: "Channels"}
		case "code.example.com/code/pr":
			return vocabulary.KindLabel{Singular: "PR review", Plural: "PR reviews"}
		}
		return vocabulary.KindLabel{}
	}
	for _, c := range []struct{ arguments, want string }{
		{`{"q":"launch","filter":{"kinds":["chat.example.com/chat/conversation"]}}`, "Searched channels for “launch”"},
		{`{"kind":"chat.example.com/chat/conversation","id":"01J0000000000000000000000A"}`, "Read a channel"},
		{`{"filter":{"kinds":["code.example.com/code/pr"]}}`, "Looked through PR reviews"},
	} {
		line, ok := hostLine(vocabulary.AgentToolQuery, c.arguments, labels)
		if !ok || line.Done != c.want {
			t.Errorf("%s reads %q, want %q", c.arguments, line.Done, c.want)
		}
	}
}

// Nothing of a record but the title of a new one is ever in a line: a filter's
// value, a changed value and an id are the owner's data.
func TestAHostLineLeavesOutWhatARecordHolds(t *testing.T) {
	const private = "ZZPRIVATE"
	for name, arguments := range map[string]string{
		vocabulary.AgentToolQuery:    `{"filter":{"kinds":["x/y/task"],"ids":["ZZPRIVATE"],"properties":{"status":"ZZPRIVATE","owner":{"eq":"ZZPRIVATE"}}}}`,
		vocabulary.AgentToolWrite:    `{"op":"patch","kind":"x/y/task","id":"ZZPRIVATE","input":{"properties":{"title":"ZZPRIVATE","notes":"ZZPRIVATE"}}}`,
		vocabulary.AgentToolEdit:     `{"op":"replace","kind":"x/y/note","id":"ZZPRIVATE","property":"text","edits":[{"old":"ZZPRIVATE","new":"ZZPRIVATE"}]}`,
		vocabulary.AgentToolPropose:  `{"op":"patch","kind":"x/y/task","id":"ZZPRIVATE","diff":{"status":"ZZPRIVATE"},"rationale":"ZZPRIVATE"}`,
		vocabulary.AgentToolSchedule: `{"op":"cancel","subject":"ZZPRIVATE","label":"ZZPRIVATE"}`,
	} {
		line, ok := hostLine(name, arguments, noLabels)
		if !ok {
			t.Errorf("%s: not worded", name)
		}
		if strings.Contains(line.Action+line.Doing+line.Done, private) {
			t.Errorf("%s shows what a record holds: %+v", name, line)
		}
	}
}

func TestTheReviewedFunctionDigestLeavesTheLineOut(t *testing.T) {
	fn := func(source, action string) *vocabulary.Function {
		def := map[string]any{"description": "sends a text", "source": source}
		if action != "" {
			def["line"] = map[string]any{"action": action, "doing": "Sending", "done": "Sent"}
		}
		return &vocabulary.Function{Definition: def}
	}
	reviewed := fn("a", "Send a text")
	want := reviewedFunctionDigest(reviewed)
	if reviewed.Definition["line"] == nil {
		t.Fatal("the digest took the line out of the declaration itself")
	}
	if reviewedFunctionDigest(fn("a", "Send a message")) != want || reviewedFunctionDigest(fn("a", "")) != want {
		t.Error("a change of words changed the digest, which refuses an approval that waits")
	}
	if reviewedFunctionDigest(fn("b", "Send a text")) == want {
		t.Error("a change of the code kept the digest")
	}
}

// An agent chooses its own words. Without them its call names it and shows the
// first line of what it is asked.
func TestASubAgentsLineIsItsOwnWhereItDeclaresOne(t *testing.T) {
	line, err := vocabulary.ParseLine(map[string]any{"icon": "write", "action": "Tidy the notes", "doing": "Tidying the notes", "done": "Tidied the notes"})
	if err != nil {
		t.Fatal(err)
	}
	sub := &vocabulary.Agent{Name: "notekeeper", Package: "x/y"}
	l := &agentLoop{byName: map[string]agentTool{"notekeeper": {sub: sub}}}
	call := llm.ToolCall{Name: "notekeeper", Arguments: `{"input":"the ones of May\nand June"}`}
	if got := l.lineOf(call).Done; got != "Asked Notekeeper: the ones of May" {
		t.Errorf("without a line it reads %q", got)
	}
	sub.Line = line
	if got := l.lineOf(call); got != (substrate.ToolLine{Icon: "write", Action: "Tidy the notes", Doing: "Tidying the notes", Done: "Tidied the notes"}) {
		t.Errorf("with a line it reads %+v", got)
	}
}

// A server is upgraded before its sandbox workers, and the rows it writes until
// then keep their words.
func TestAnOlderSandboxWorkersCallsAreWorded(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}}}
	older := mcp.RemoteTool{Name: "workspace_exec", Title: "workspace exec", InputSchema: schema}
	lineOf := func(preset string, rt mcp.RemoteTool) substrate.ToolLine {
		server := presetServer(t, preset)
		server.policy["mode"], server.policy["allowedTools"] = "readwrite", []any{"*"}
		tool := server.resolve(rt)
		if tool == nil {
			t.Fatalf("%s offers no %s", preset, rt.Name)
		}
		l := &agentLoop{byName: map[string]agentTool{"exec": {mcp: tool}}}
		return l.lineOf(llm.ToolCall{Name: "exec", Arguments: `{"command":"go test ./..."}`})
	}
	if got := lineOf("sandbox", older); got.Action != "Run `go test ./...`" || got.Done != "Ran `go test ./...`" {
		t.Errorf("an older worker's call reads %+v", got)
	}
	if got := lineOf("custom", older); got.Action != "Workspace exec" {
		t.Errorf("another server's tool of the same name reads %+v", got)
	}
	declared, err := vocabulary.ParseLine(map[string]any{"action": "Run it", "doing": "Running it", "done": "Ran it"})
	if err != nil {
		t.Fatal(err)
	}
	newer := older
	newer.Line = declared
	if got := lineOf("sandbox", newer); got.Action != "Run it" {
		t.Errorf("a worker's own words are lost: %+v", got)
	}
}

// Which arguments of a tool are secret is not known until the first refresh by
// a server that keeps them, so its calls show none.
func TestAToolDiscoveredBeforeTheMarksWereKeptShowsNoArgument(t *testing.T) {
	stored := map[string]any{"name": "search_notes", "inputSchema": map[string]any{"properties": map[string]any{"query": map[string]any{"type": "string"}}}}
	for want, tool := range map[string]map[string]any{
		"Search notes":            stored,
		"Search notes: “recipes”": {"name": "search_notes", "inputSchema": stored["inputSchema"], "secretArguments": []any{}},
	} {
		rt := mcpDiscoveredToolsOf(&erow{Props: map[string]any{"discoveredTools": []any{tool}}})[0]
		l := &agentLoop{byName: map[string]agentTool{"t": {mcp: &resolvedMCPTool{remoteName: rt.Name, inputSchema: rt.InputSchema, secrets: rt.Secrets}}}}
		if got := l.lineOf(llm.ToolCall{Name: "t", Arguments: `{"query":"recipes"}`}).Done; got != want {
			t.Errorf("reads %q, want %q", got, want)
		}
	}
}
