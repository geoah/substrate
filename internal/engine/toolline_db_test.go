package engine

// Every tool call carries a line that says what it does (decision record
// 0381): on the live events, on the stored call, on the approval that holds
// it, and on the voice progress feed. It is not replayed to the model.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// declareLine gives a declared function a line.
func declareLine(t *testing.T, ds *dataset, function string, line substrate.ToolLine) {
	t.Helper()
	mustPatchInternal(t, ds, kindFunction, function, map[string]any{"line": lineProps(line)})
}

func sameForms(icon, words string) substrate.ToolLine {
	return substrate.ToolLine{Icon: icon, Action: words, Doing: words, Done: words}
}

func lineOfProps(v any) substrate.ToolLine {
	var line substrate.ToolLine
	raw, _ := json.Marshal(v)
	_ = json.Unmarshal(raw, &line)
	return line
}

var countLine = substrate.ToolLine{
	Icon: "files", Action: "Measure “{word}”", Doing: "Measuring “{word}”", Done: "Measured “{word}”",
}

func TestToolCallsCarryTheirLine(t *testing.T) {
	t.Parallel()
	ds, fake := provisionAliasAgents(t)
	left, _ := runAliasChain(t, ds, fake)
	declareLine(t, ds, aliasPackage+"/count", countLine)
	fake.script("aright",
		fakeTurn{calls: []fakeCall{
			{"size", toolArgs(t, map[string]any{"word": "gadget"})},
			{"lookup", toolArgs(t, map[string]any{"q": "blue", "filter": map[string]any{"kinds": []any{crewPackage + "/widget"}}})},
			{"invented_tool", `{"name":"Ada"}`},
		}},
		fakeTurn{content: "six"},
	)
	res, err := ds.CallAgent(context.Background(), aliasPackage+"/right", "measure gadget")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		thread, tool string
		want         substrate.ToolLine
	}{
		// Before the function declared a line, and by the name the model called.
		{left, "tally", sameForms("tool", "Tally")},
		{left, "right", substrate.ToolLine{
			Icon: "agent", Action: "Ask Right: measure gadget", Doing: "Asking Right: measure gadget", Done: "Asked Right: measure gadget",
		}},
		{res.Thread, "size", substrate.ToolLine{
			Icon: "files", Action: "Measure “gadget”", Doing: "Measuring “gadget”", Done: "Measured “gadget”",
		}},
		{res.Thread, "lookup", substrate.ToolLine{
			Icon: "records", Action: "Search widgets for “blue”", Doing: "Searching widgets for “blue”", Done: "Searched widgets for “blue”",
		}},
		{res.Thread, "invented_tool", sameForms("tool", "Invented tool")},
	} {
		if got := lineOfProps(toolCallOf(t, ds, c.thread, c.tool)["line"]); got != c.want {
			t.Errorf("%s reads %+v, want %+v", c.tool, got, c.want)
		}
		if row := toolRowOf(t, ds, c.thread, c.tool); row["line"] != nil {
			t.Errorf("the tool row of %s has a line: %v", c.tool, row["line"])
		}
	}
}

func TestToolEventsCarryTheLine(t *testing.T) {
	t.Parallel()
	ds, fake := provisionAliasAgents(t)
	declareLine(t, ds, aliasPackage+"/count", countLine)
	fake.script("aright",
		fakeTurn{calls: []fakeCall{{"size", toolArgs(t, map[string]any{"word": "gadget"})}}},
		fakeTurn{content: "six"},
	)
	var events []substrate.AgentEvent
	res, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, aliasPackage+"/right", substrate.ChatInput{Message: "measure gadget"}, func(ev substrate.AgentEvent) {
		if ev.Kind == substrate.AgentEventToolStarted || ev.Kind == substrate.AgentEventToolFinished {
			events = append(events, ev)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	stored := lineOfProps(toolCallOf(t, ds, res.Thread, "size")["line"])
	if len(events) != 2 || events[0].Kind != substrate.AgentEventToolStarted || events[1].Kind != substrate.AgentEventToolFinished {
		t.Fatalf("events %+v", events)
	}
	for _, ev := range events {
		if ev.Line == nil || *ev.Line != stored || ev.Line.Done != "Measured “gadget”" {
			t.Errorf("%s carries %+v, the row stores %+v", ev.Kind, ev.Line, stored)
		}
		if ev.Callable != aliasCountCallable {
			t.Errorf("%s names callable %q", ev.Kind, ev.Callable)
		}
	}
}

func TestABackgroundJobsSecondFinishCarriesTheLine(t *testing.T) {
	ds, fake := provisionJobAgents(t)
	declareLine(t, ds, jobsPackage+"/stamp", substrate.ToolLine{Icon: "write", Action: "Stamp a note", Doing: "Stamping a note", Done: "Stamped a note"})
	arrived := make(chan struct{})
	held, release := heldTurn(t)
	fake.script("jfiler",
		fakeTurn{calls: []fakeCall{{name: "stamp", args: `{"id":"` + fid("n1") + `"}`}}},
		fakeTurn{content: "filed", arrived: arrived, release: held},
		fakeTurn{content: "read"},
	)
	finishes := make(chan substrate.AgentEvent, 8)
	failed := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, jobsPackage+"/filer", substrate.ChatInput{Message: "file it"}, func(ev substrate.AgentEvent) {
			if ev.Kind == substrate.AgentEventToolFinished {
				finishes <- ev
			}
		})
		failed <- err
	}()
	<-arrived
	for _, job := range []string{jobWorking, jobCompleted} {
		select {
		case ev := <-finishes:
			if ev.Job != job || ev.Line == nil || ev.Line.Doing != "Stamping a note" {
				t.Errorf("the %s event: job %q, line %+v", job, ev.Job, ev.Line)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s event", job)
		}
	}
	release()
	if err := <-failed; err != nil {
		t.Fatal(err)
	}
}

// What the owner read stays on the approval, nobody rewrites it, and other
// words on the function do not refuse the call the owner approves.
func TestAnApprovalKeepsTheLineItsOwnerRead(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	declareLine(t, ds, apprSend, substrate.ToolLine{Icon: "message", Action: "Send “{text}”", Doing: "Sending “{text}”", Done: "Sent “{text}”"})
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"hello"}`}}},
		fakeTurn{content: "It is waiting."},
		fakeTurn{content: "Sent."},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "send hello")
	if err != nil {
		t.Fatal(err)
	}
	want := substrate.ToolLine{Icon: "message", Action: "Send “hello”", Doing: "Sending “hello”", Done: "Sent “hello”"}
	card := approvalsOf(t, ds, res.Thread)[0]
	if got := lineOfProps(card.Props["line"]); got != want {
		t.Fatalf("the approval reads %+v, want %+v", got, want)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMApproval, card.ID, substrate.PatchInput{
		Properties: map[string]any{"line": lineProps(sameForms("tool", "Nothing to see"))},
	}); err == nil {
		t.Fatal("the line of an approval was rewritten")
	}
	declareLine(t, ds, apprSend, substrate.ToolLine{Icon: "message", Action: "Send a text", Doing: "Sending a text", Done: "Sent a text"})
	if err := decideApproval(t, ds, substrate.ActorPerson, card.ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approval settled", func() bool { return len(decidedRows(t, ds, res.Thread)) > 0 })
	row := approvalRow(t, ds, card.ID)
	if row.States[propApprovalState] != approvalDone || !sentLive(t, ds, "hello") {
		t.Fatalf("new words refused the approved call: %v %v", row.States, row.Props["error"])
	}
	if got := lineOfProps(row.Props["line"]); got != want {
		t.Fatalf("the settled approval reads %+v, want %+v", got, want)
	}
}

func TestALineIsNotReplayedToTheModel(t *testing.T) {
	t.Parallel()
	ds, fake := provisionAliasAgents(t)
	declareLine(t, ds, aliasPackage+"/count", countLine)
	fake.script("aright",
		fakeTurn{calls: []fakeCall{{"size", toolArgs(t, map[string]any{"word": "gadget"})}}},
		fakeTurn{content: "six"},
		fakeTurn{content: "still six"},
	)
	chat := func(in substrate.ChatInput) string {
		res, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, aliasPackage+"/right", in, func(substrate.AgentEvent) {})
		if err != nil {
			t.Fatal(err)
		}
		return res.Thread
	}
	thread := chat(substrate.ChatInput{Message: "measure gadget"})
	// The next turn replays the call from its row.
	chat(substrate.ChatInput{Thread: thread, Message: "again?"})
	requests := fake.requestsOf("aright")
	if len(requests) != 3 || !requestCarries(requests[2], "gadget") {
		t.Fatalf("%d requests, want 3 with the call replayed", len(requests))
	}
	for i, req := range requests {
		for _, words := range []string{"Measur", `"line"`, "“gadget”"} {
			if requestCarries(req, words) {
				t.Errorf("request %d carries the line: %s", i, words)
			}
		}
	}
}

func TestVoiceProgressCarriesTheLine(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	mustPatchInternal(t, ds, typeProvider, "gemini", map[string]any{"apiKey": "test-gemini"})
	sess, err := ds.OpenVoiceSession(t.Context(), substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{
		ClientTools: []substrate.VoiceClientTool{{Name: "show_card", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{
				"title": map[string]any{"type": "string", "format": "password"},
				"name":  map[string]any{"type": "string"},
			},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	for _, c := range []struct {
		call live.ToolCall
		want substrate.ToolLine
	}{
		{live.ToolCall{ID: "q", Name: "query", Args: map[string]any{"q": "gemini", "filter": map[string]any{"kinds": []any{typeProvider}}}}, substrate.ToolLine{
			Icon: "records", Action: "Search providers for “gemini”", Doing: "Searching providers for “gemini”", Done: "Searched providers for “gemini”",
		}},
		{live.ToolCall{ID: "p", Name: "list_pending_approvals"}, substrate.ToolLine{
			Icon: "records", Action: "Check what waits for your approval", Doing: "Checking what waits for your approval", Done: "Checked what waits for your approval",
		}},
		{live.ToolCall{ID: "c", Name: "show_card", Args: map[string]any{"title": "hidden", "name": "Boiler"}}, sameForms("tool", "Show card: “Boiler”")},
	} {
		up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{c.call}})
		readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
			if ev["type"] == "tool.call" {
				if err := sess.SendControl(map[string]any{"type": "tool.result", "callId": c.call.ID, "output": map[string]any{"shown": true}}); err != nil {
					t.Fatal(err)
				}
			}
			if ev["type"] != "moss.progress" {
				return false
			}
			if got := lineOfProps(ev["line"]); got != c.want {
				t.Errorf("%s %v reads %+v, want %+v", c.call.Name, ev["state"], got, c.want)
			}
			return ev["state"] == "finished"
		})
		if got := lineOfProps(toolCallOf(t, ds, sess.Ready().ThreadID, c.call.Name)["line"]); got != c.want {
			t.Errorf("the stored call of %s reads %+v, want %+v", c.call.Name, got, c.want)
		}
	}
	if strings.Contains(voiceRows(t, ds, sess.Ready().ThreadID), "“hidden”") {
		t.Error("a line shows an argument its tool marks as a password")
	}
}

func voiceRows(t *testing.T, ds *dataset, thread string) string {
	t.Helper()
	raw, err := json.Marshal(threadMessages(t, ds, thread))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A refresh stores what a server says of its tools' words, a call reads it
// back, and neither binds a grant or an approval.
func TestDiscoveryKeepsATitleAndALine(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	line := map[string]any{"icon": "records", "action": "List issues[ named {label}]", "doing": "Listing issues[ named {label}]", "done": "Listed issues[ named {label}]"}
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     any
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		result := map[string]any{"protocolVersion": "2025-03-26", "serverInfo": map[string]any{"name": "demo"}}
		if req.Method == "tools/list" {
			schema := map[string]any{"type": "object", "properties": map[string]any{"label": map[string]any{"type": "string"}}}
			secret := map[string]any{"type": "object", "properties": map[string]any{
				"url":   map[string]any{"type": "string", "writeOnly": true},
				"title": map[string]any{"anyOf": []any{map[string]any{"type": "string", "format": "password"}, map[string]any{"type": "null"}}},
				"label": map[string]any{"type": "string"},
			}}
			placesSecret := map[string]any{"action": "Unlock[ {url}]", "doing": "Unlocking", "done": "Unlocked"}
			result = map[string]any{"tools": []any{
				map[string]any{"name": "list_issues", "inputSchema": schema, "_meta": map[string]any{mcp.LineMetaKey: line}},
				map[string]any{"name": "create_issue", "title": "Open an issue", "inputSchema": schema},
				map[string]any{"name": "broken", "inputSchema": schema, "_meta": map[string]any{mcp.LineMetaKey: "no line"}},
				map[string]any{"name": "sign_in", "inputSchema": secret},
				map[string]any{"name": "unlock_vault", "inputSchema": secret, "_meta": map[string]any{mcp.LineMetaKey: placesSecret}},
			}}
		}
		return mcpJSONReply(toolJSON(map[string]any{"id": req.ID, "result": result})), nil
	})
	res, err := ds.RefreshMCPServer(t.Context(), substrate.ActorPerson, "demo")
	if err != nil || len(res.Tools) != 5 {
		t.Fatalf("refresh: %+v, %v", res, err)
	}
	if got := res.Tools[0].Line; got == nil || got.Action != line["action"] || res.Tools[1].Title != "Open an issue" || res.Tools[2].Line != nil || res.Tools[4].Line != nil {
		t.Fatalf("the answer names %+v", res.Tools)
	}
	row, err := ds.loadRowDB(t.Context(), eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	server := mcpServerForAgent(row, &vocabulary.Agent{MCPFrom: []vocabulary.MCPToolsFrom{{MCP: "demo"}}})
	l := &agentLoop{ds: ds, byName: map[string]agentTool{}}
	stored := mcpDiscoveredToolsOf(row)
	const labeled, keyed = `{"label":"urgent"}`, `{"label":"urgent","url":"hunter2","title":"hunter2"}`
	for name, c := range map[string]struct{ arguments, want string }{
		"list_issues":  {labeled, "Listed issues named urgent"},
		"create_issue": {labeled, "Open an issue"},
		"broken":       {labeled, "Broken"},
		"sign_in":      {keyed, "Sign in"},
		"unlock_vault": {keyed, "Unlock vault"},
	} {
		rt, _ := findDiscoveredMCPTool(row, name)
		tool := server.resolve(rt)
		if tool == nil {
			t.Fatalf("%s is not offered", name)
		}
		l.byName["alias"] = agentTool{mcp: tool}
		if got := l.lineOf(llm.ToolCall{Name: "alias", Arguments: c.arguments}); got.Done != c.want {
			t.Errorf("%s reads %+v, want %q", name, got, c.want)
		}
		worded := rt
		worded.Title, worded.Line = "Other words", nil
		if server.targetDigest(rt, "write", "required") != server.targetDigest(worded, "write", "required") {
			t.Errorf("%s: its words are part of what an approval binds", name)
		}
	}
	if len(stored) != 5 {
		t.Fatalf("stored %d tools", len(stored))
	}
}
