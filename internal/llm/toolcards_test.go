package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Cards a tool result loads (Tool.Deferred, Message.Loads): how the anthropic
// wire shows them at that result and keeps the prefix before it, and what an
// endpoint that does not know the form gets.

// nativeAnthropic is a client that takes the server at url for Anthropic's own
// endpoint.
func nativeAnthropic(url string) *anthropicClient {
	c := newAnthropic(Config{BaseURL: url, APIKey: "sk-test"})
	c.references.Store(true)
	return c
}

// loadRun is the call before a tool was loaded and the one after it: the model
// loaded `late` beside another call.
func loadRun() (Request, Request) {
	first, second := cacheRun(CacheTTL1h)
	second.Tools = append(cacheTools(), Tool{Name: "late", Description: "asked for", Parameters: map[string]any{"type": "object"}, Deferred: true})
	second.Messages = append(append([]Message(nil), first.Messages...),
		Message{Role: RoleAssistant, ToolCalls: []ToolCall{
			{ID: "toolu_1", Name: "load_tools", Arguments: `{"names":["late"]}`},
			{ID: "toolu_2", Name: "find", Arguments: `{"alpha":"x"}`},
		}},
		Message{Role: RoleTool, ToolCallID: "toolu_1", ToolName: "load_tools", Content: `{"loaded":["late"]}`, Loads: []string{"late"}},
		Message{Role: RoleTool, ToolCallID: "toolu_2", ToolName: "find", Content: "found"},
	)
	return first, second
}

func sameJSON(t *testing.T, what string, got json.RawMessage, want string) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if mustJSON(a) != mustJSON(b) {
		t.Fatalf("%s =\n%s\nwant\n%s", what, mustJSON(a), mustJSON(b))
	}
}

func TestAnthropicShowsALoadedCardAtTheResultThatLoadsIt(t *testing.T) {
	srv := newRawServer(t, WireAnthropic)
	first, second := loadRun()
	client := nativeAnthropic(srv.srv.URL)
	complete(t, client, first)
	before := srv.last(t)
	complete(t, client, second)
	after := srv.last(t)

	var turns, tools, toolsBefore []json.RawMessage
	for raw, into := range map[string]*[]json.RawMessage{
		string(after["messages"]): &turns, string(after["tools"]): &tools, string(before["tools"]): &toolsBefore,
	} {
		if err := json.Unmarshal([]byte(raw), into); err != nil {
			t.Fatal(err)
		}
	}
	// The results of a turn come before its text, and no text stands beside a
	// reference: what the loading result says follows them.
	const cc = `"cache_control":{"type":"ephemeral","ttl":"1h"}`
	sameJSON(t, "the results", turns[2], `{"role":"user","content":[
		{"type":"tool_result","tool_use_id":"toolu_1","is_error":false,"content":[{"type":"tool_reference","tool_name":"late"}]},
		{"type":"tool_result","tool_use_id":"toolu_2","is_error":false,"content":[{"type":"text","text":"found"}]},
		{"type":"text","text":"{\"loaded\":[\"late\"]}",`+cc+`}]}`)
	sameJSON(t, "the loaded card", tools[2],
		`{"name":"late","description":"asked for","input_schema":{"type":"object"},"defer_loading":true}`)

	// All the wire renders before that result is what the first call sent, and
	// marked where the first call marked it.
	if len(tools) != 3 || len(toolsBefore) != 2 {
		t.Fatalf("tools = %d then %d", len(toolsBefore), len(tools))
	}
	for i := range toolsBefore {
		if !bytes.Equal(tools[i], toolsBefore[i]) {
			t.Fatalf("card %d changed with the load:\n%s\n%s", i, toolsBefore[i], tools[i])
		}
	}
	if !bytes.Equal(before["system"], after["system"]) {
		t.Fatal("the system prompt changed with the load")
	}
	mark := `{"ttl":"1h","type":"ephemeral"}`
	sameMarks(t, marks(t, srv.bodies[1]), map[string]string{
		".tools[1]": mark, ".system[0]": mark, ".messages[2].content[2]": mark,
	})
}

// Another endpoint that speaks this wire, and every other wire, gets a loaded
// card like any other and the result as it is.
func TestALoadedCardGoesOutPlainlyWhereReferencesAreUnknown(t *testing.T) {
	srv := newRawServer(t, WireAnthropic)
	_, second := loadRun()
	complete(t, anthropicClientAt(t, srv.srv.URL), second)
	for _, form := range []string{"defer_loading", "tool_reference"} {
		if bytes.Contains(srv.bodies[0], []byte(form)) {
			t.Fatalf("the request carries %s: %s", form, srv.bodies[0])
		}
	}
	mark := `{"ttl":"1h","type":"ephemeral"}`
	sameMarks(t, marks(t, srv.bodies[0]), map[string]string{
		".tools[2]": mark, ".system[0]": mark, ".messages[2].content[1]": mark,
	})
	if !bytes.Contains(srv.bodies[0], []byte(`{"type":"text","text":"{\"loaded\":[\"late\"]}"}`)) {
		t.Fatalf("the result lost its words: %s", srv.bodies[0])
	}

	openai := newRawServer(t, WireOpenAI)
	complete(t, openaiClientAt(t, openai.srv.URL, Config{}), second)
	for i := range second.Tools {
		second.Tools[i].Deferred = false
	}
	for i := range second.Messages {
		second.Messages[i].Loads = nil
	}
	complete(t, openaiClientAt(t, openai.srv.URL, Config{}), second)
	if !bytes.Equal(openai.bodies[0], openai.bodies[1]) || !bytes.Contains(openai.bodies[0], []byte(`"late"`)) {
		t.Fatalf("the openai wire sent\n%s\nwant\n%s", openai.bodies[0], openai.bodies[1])
	}
}

// A reference names a deferred card of the same request, or the wire refuses
// the call. It also refuses a request whose every card is deferred.
func TestAnthropicRefersOnlyToDeferredCards(t *testing.T) {
	for name, change := range map[string]func(*Request){
		"a card the request does not carry": func(r *Request) { r.Tools = r.Tools[:2] },
		"a card that is not deferred":       func(r *Request) { r.Tools[2].Deferred = false },
		"a failed result":                   func(r *Request) { r.Messages[2].Failed = true },
		"no other card":                     func(r *Request) { r.Tools = r.Tools[2:] },
	} {
		t.Run(name, func(t *testing.T) {
			srv := newRawServer(t, WireAnthropic)
			_, second := loadRun()
			change(&second)
			complete(t, nativeAnthropic(srv.srv.URL), second)
			if bytes.Contains(srv.bodies[0], []byte("tool_reference")) || !bytes.Contains(srv.bodies[0], []byte(`"text":"{\"loaded\":[\"late\"]}"`)) {
				t.Fatalf("sent %s", srv.bodies[0])
			}
			if name == "no other card" && bytes.Contains(srv.bodies[0], []byte("defer_loading")) {
				t.Fatalf("every card is deferred: %s", srv.bodies[0])
			}
		})
	}
	// What a result says goes with it even where it says nothing, and a later
	// message of the person follows it.
	srv := newRawServer(t, WireAnthropic)
	_, second := loadRun()
	second.Messages[2].Content = ""
	second.Messages = append(second.Messages, Message{Role: RoleUser, Content: "and hurry"})
	complete(t, nativeAnthropic(srv.srv.URL), second)
	var turns []struct{ Content []struct{ Type, Text string } }
	if err := json.Unmarshal(srv.last(t)["messages"], &turns); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(turns[2].Content); len(turns) != 3 || got != "[{tool_result } {tool_result } {text Loaded.} {text and hurry}]" {
		t.Fatalf("the turn after the load = %s", got)
	}
}

// A model older than the form refuses it before it runs. The call is made
// again without it, and the client's next calls leave it out.
func TestAnthropicFallsBackWhereReferencesAreRefused(t *testing.T) {
	for name, message := range map[string]string{
		"the card":                  "tools.2.custom.defer_loading: Extra inputs are not permitted",
		"the result":                "messages.2.content.0.tool_result.content.0: Input tag 'tool_reference' found using 'type' does not match any of the expected tags",
		"in its words":              "Tool reference 'late' not found in available tools",
		"anything else":             "max_tokens: 9999999 is over the 64000 output tokens of this model",
		"no refusal of the request": "This key may not send a tool reference",
	} {
		t.Run(name, func(t *testing.T) {
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				bodies = append(bodies, string(body))
				if !strings.Contains(string(body), "defer_loading") {
					anthropicMessageBody(w)
					return
				}
				status := http.StatusBadRequest
				if name == "no refusal of the request" {
					status = http.StatusForbidden
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, mustJSON(map[string]any{
					"type": "error", "error": map[string]any{"type": "invalid_request_error", "message": message},
				}))
			}))
			t.Cleanup(srv.Close)
			client := nativeAnthropic(srv.URL)
			_, second := loadRun()
			res, err := client.Complete(context.Background(), second, nil)
			if name == "anything else" || name == "no refusal of the request" {
				if err == nil || !strings.Contains(err.Error(), message) || len(bodies) != 1 {
					t.Fatalf("err = %v after %d calls, want the refusal after one", err, len(bodies))
				}
				return
			}
			if err != nil || res.Content != "ok" {
				t.Fatalf("complete = %+v, %v", res, err)
			}
			if len(bodies) != 2 || strings.Contains(bodies[1], "tool_reference") || !strings.Contains(bodies[1], `"name":"late"`) {
				t.Fatalf("calls = %v", bodies)
			}
			complete(t, client, second)
			if len(bodies) != 3 {
				t.Fatalf("%d calls, want the third to leave the form out at once", len(bodies))
			}
			if !second.Tools[2].Deferred {
				t.Fatal("the caller's own cards were changed")
			}
		})
	}
}

// Only Anthropic's own endpoint is known to take the form.
func TestAnthropicKnowsItsOwnEndpoint(t *testing.T) {
	for url, want := range map[string]bool{
		"":                                   true,
		"https://api.anthropic.com":          true,
		"https://api.anthropic.com/v1":       true,
		"https://api.anthropic.com.test.dev": false,
		"https://proxy.test.dev/anthropic":   false,
		"http://127.0.0.1:8080":              false,
	} {
		if got := newAnthropic(Config{BaseURL: url, APIKey: "sk-test"}).references.Load(); got != want {
			t.Errorf("%q takes references: %v, want %v", url, got, want)
		}
	}
}
