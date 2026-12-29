package engine

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/llm"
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
