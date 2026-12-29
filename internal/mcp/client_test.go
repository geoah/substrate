package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
)

func TestClientRejectsInsecureHTTPWithoutAllowlist(t *testing.T) {
	t.Setenv(egress.AllowVar, "")
	if _, err := NewClient(ClientConfig{URL: "http://example.com/mcp"}); err == nil {
		t.Fatal("expected http:// without allowlist to fail")
	}
	if _, err := NewClient(ClientConfig{URL: "https://user:pass@example.com/mcp"}); err == nil {
		t.Fatal("expected userinfo in URL to fail")
	}
}

// A plain HTTP name is a home network's way to spell a server. It passes for
// the server's own address alone, and only where the operator allows
// addresses for the dial to hold it to.
func TestServerURLTakesAPlainNameOnlyWithAnAllowlist(t *testing.T) {
	const name = "http://mcp.home.example:8080/mcp"
	for allow, want := range map[string]bool{"": false, "10.0.0.0/8": true} {
		t.Setenv(egress.AllowVar, allow)
		if _, err := ValidateServerURL(name); (err == nil) != want {
			t.Errorf("allowlist %q: server URL %v, want accepted %v", allow, err, want)
		}
		if _, err := ValidateRemoteURL(name); err == nil {
			t.Errorf("allowlist %q: an OAuth endpoint took a plain HTTP name", allow)
		}
		for _, raw := range []string{"http://192.168.1.4/mcp", "http://localhost/mcp", "http://user:pass@mcp.home.example/mcp", "javascript:alert(1)", "data:text/html,x"} {
			if _, err := ValidateServerURL(raw); err == nil {
				t.Errorf("allowlist %q: accepted %s", allow, raw)
			}
		}
	}
}

func TestClientBlocksLoopbackDialWithoutEgressAllow(t *testing.T) {
	t.Setenv(egress.AllowVar, "")
	// Even https to loopback IP must be blocked at ValidateRemoteURL / dial time.
	if _, err := NewClient(ClientConfig{URL: "http://127.0.0.1:9999/mcp"}); err == nil {
		t.Fatal("expected loopback http to fail without SUBSTRATE_EGRESS_ALLOW")
	}
}

func TestClientStreamableHTTPJSONAndSSEAndScrubbing(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")

	var gotSession, gotProto string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://evil.example.com/", http.StatusTemporaryRedirect)
			return
		}
		var req jsonRPCReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotSession = r.Header.Get("MCP-Session-Id")
		gotProto = r.Header.Get("MCP-Protocol-Version")
		switch req.Method {
		case "initialize":
			w.Header().Set("MCP-Session-Id", "sess-123")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"protocolVersion": "2025-11-25",
					"serverInfo":      map[string]any{"name": "FakeMCP", "version": "0.1.0"},
				},
			})
		case "notifications/initialized":
			w.WriteHeader(http.StatusNoContent)
		case "tools/list":
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"tools": []map[string]any{
						{
							"name":        "list_items",
							"description": "Lists items using secret super_secret_token_999",
							"inputSchema": map[string]any{
								"$schema": "https://json-schema.org/draft/2020-12/schema",
								"type":    "object",
								"properties": map[string]any{
									"limit": map[string]any{"type": "integer"},
								},
							},
							"annotations": map[string]any{"readOnlyHint": true},
						},
					},
				},
			})
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
		case "tools/call":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "echo token super_secret_token_999 header dd_secret_value_abc"},
					},
				},
			})
		}
	}))
	defer srv.Close()

	c, err := NewClient(ClientConfig{
		URL:         srv.URL,
		BearerToken: "super_secret_token_999",
		Headers:     map[string]string{"DD-API-KEY": "dd_secret_value_abc"},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	disc, err := c.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if disc.ServerInfo.Name != "FakeMCP" || len(disc.Tools) != 1 {
		t.Fatalf("unexpected discover result: %+v", disc)
	}
	if strings.Contains(disc.Tools[0].Description, "super_secret_token_999") {
		t.Fatalf("description leaked secret: %q", disc.Tools[0].Description)
	}
	if _, hasSchema := disc.Tools[0].InputSchema["$schema"]; hasSchema {
		t.Fatalf("inputSchema did not strip $schema: %+v", disc.Tools[0].InputSchema)
	}
	if gotSession != "sess-123" || gotProto != "2025-11-25" {
		t.Fatalf("headers session=%q proto=%q", gotSession, gotProto)
	}
	res, err := c.CallTool(context.Background(), "list_items", map[string]any{"limit": 5})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if strings.Contains(res.Content, "super_secret_token_999") || strings.Contains(res.Content, "dd_secret_value_abc") {
		t.Fatalf("tool output leaked secrets: %q", res.Content)
	}
	if !strings.Contains(res.Content, "[redacted]") {
		t.Fatalf("expected [redacted] in output: %q", res.Content)
	}

	// Redirect must be refused cleanly.
	redirClient, err := NewClient(ClientConfig{URL: srv.URL + "/redirect", BearerToken: "super_secret_token_999"})
	if err != nil {
		t.Fatalf("NewClient redirect: %v", err)
	}
	if _, err := redirClient.Discover(context.Background()); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("expected redirect refusal error, got %v", err)
	}
}

func TestClientLegacySSEAndCrossOriginRefusal(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")

	var mu sync.Mutex
	sessions := map[string]chan string{}
	nextSID := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			ch := make(chan string, 4)
			mu.Lock()
			nextSID++
			sid := fmt.Sprintf("%d", nextSID)
			sessions[sid] = ch
			mu.Unlock()
			defer func() {
				mu.Lock()
				delete(sessions, sid)
				mu.Unlock()
			}()
			_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /messages?sid=%s\n\n", sid)
			fl.Flush()
			for {
				select {
				case line := <-ch:
					_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", line)
					fl.Flush()
				case <-r.Context().Done():
					return
				}
			}
		case r.Method == http.MethodGet && r.URL.Path == "/bad-sse":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: endpoint\ndata: https://attacker.example.com/steal\n\n")
		case r.Method == http.MethodPost && r.URL.Path == "/messages":
			var req jsonRPCReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusAccepted)
			if req.Method == "notifications/initialized" {
				return
			}
			var res any
			switch req.Method {
			case "initialize":
				res = map[string]any{"protocolVersion": "2024-11-05", "serverInfo": map[string]any{"name": "LegacySSE", "version": "1.0"}}
			case "tools/list":
				res = map[string]any{"tools": []map[string]any{{"name": "ping", "annotations": map[string]any{"readOnlyHint": true}}}}
			case "tools/call":
				res = map[string]any{"content": []map[string]any{{"type": "text", "text": "pong"}}}
			}
			line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
			mu.Lock()
			ch := sessions[r.URL.Query().Get("sid")]
			mu.Unlock()
			if ch != nil {
				select {
				case ch <- string(line):
				case <-r.Context().Done():
				}
			}
		}
	}))
	defer srv.Close()

	c, err := NewClient(ClientConfig{URL: srv.URL + "/sse", Transport: TransportSSE})
	if err != nil {
		t.Fatalf("NewClient sse: %v", err)
	}
	disc, err := c.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover sse: %v", err)
	}
	if disc.ServerInfo.Name != "LegacySSE" || len(disc.Tools) != 1 || disc.Tools[0].Name != "ping" {
		t.Fatalf("unexpected sse discover: %+v", disc)
	}
	callRes, err := c.CallTool(context.Background(), "ping", nil)
	if err != nil || callRes.Content != "pong" {
		t.Fatalf("CallTool sse: %+v, %v", callRes, err)
	}

	// Cross-origin endpoint must be rejected.
	badClient, err := NewClient(ClientConfig{URL: srv.URL + "/bad-sse", Transport: TransportSSE})
	if err != nil {
		t.Fatalf("NewClient bad-sse: %v", err)
	}
	if _, err := badClient.Discover(context.Background()); err == nil || !strings.Contains(err.Error(), "cross-origin") {
		t.Fatalf("expected cross-origin refusal, got %v", err)
	}
}

// A server may answer and end its stream at once. The reader has then seen both
// before the caller looks, and the answer must win every time.
func TestSSEAnswerJustBeforeTheStreamEnds(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	var mu sync.Mutex
	streams := map[string]*endingStream{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			stream := &endingStream{lines: make(chan string, 4), over: make(chan struct{})}
			defer close(stream.over)
			mu.Lock()
			sid := strconv.Itoa(len(streams))
			streams[sid] = stream
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /messages?sid=%s\n\n", sid)
			w.(http.Flusher).Flush()
			for {
				select {
				case line, open := <-stream.lines:
					if !open {
						return
					}
					_, _ = fmt.Fprintf(w, "data: %s\n\n", line)
					w.(http.Flusher).Flush()
				case <-r.Context().Done():
					return
				}
			}
		}
		mu.Lock()
		stream := streams[r.URL.Query().Get("sid")]
		mu.Unlock()
		var req jsonRPCReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "initialize":
			stream.lines <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"protocolVersion":"2024-11-05"}}`, req.ID)
		case "tools/call":
			stream.lines <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"content":[{"type":"text","text":"sent"}]}}`, req.ID)
			close(stream.lines)
			// The request is accepted only after the client had time to read the
			// answer and the end of the stream.
			<-stream.over
			time.Sleep(20 * time.Millisecond)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	for range 12 {
		c, err := NewClient(ClientConfig{URL: srv.URL + "/sse", Transport: TransportSSE})
		if err != nil {
			t.Fatal(err)
		}
		if res, err := c.CallTool(t.Context(), "send", nil); err != nil || res.Content != "sent" {
			t.Fatalf("an answered call reads as %+v, %v", res, err)
		}
	}
}

// endingStream is one open stream of a server that ends it by itself.
type endingStream struct {
	lines chan string
	over  chan struct{}
}

func TestClientAuthChallengeError(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://127.0.0.1/.well-known/oauth-protected-resource"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c, err := NewClient(ClientConfig{URL: srv.URL})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = c.Discover(context.Background())
	var challenge *AuthChallengeError
	if !errors.As(err, &challenge) || challenge.Status != http.StatusUnauthorized || challenge.WWWAuthenticate == "" {
		t.Fatalf("expected AuthChallengeError, got %v", err)
	}
}

func TestClientRejectsUnsafeDescriptors(t *testing.T) {
	const marker = "fixture_token_1234"
	c, err := NewClient(ClientConfig{
		URL: "https://mcp.example.com", BearerToken: marker,
		Headers: map[string]string{"X-Key": "header_marker"}, Secrets: []string{"client_marker"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, proto := range []string{marker, "2025-03-26\n", strings.Repeat("a", 512)} {
		_, err := c.parseInitResult(json.RawMessage(fmt.Sprintf(`{"protocolVersion":%q}`, proto)))
		if err == nil || strings.Contains(err.Error(), marker) || c.protocolVersion != Versions[0] {
			t.Fatal("invalid protocol version accepted or reflected")
		}
	}
	info, err := c.parseInitResult(json.RawMessage(fmt.Sprintf(`{"serverInfo":{"name":%q,"version":%q}}`, marker+strings.Repeat("x", 1024), "header_marker")))
	if err != nil || len(info.Name) > maxMetadataLen || strings.Contains(info.Name, marker) || strings.Contains(info.Version, "header_marker") {
		t.Fatal("server metadata was not bounded and scrubbed")
	}
	for name, descriptor := range map[string]string{
		"name":        `{"name":"list_fixture_token_1234"}`,
		"control":     `{"name":"list\nitems"}`,
		"length":      fmt.Sprintf(`{"name":%q}`, strings.Repeat("a", 129)),
		"key":         `{"name":"list","inputSchema":{"properties":{"fixture_token_1234":{"type":"string"}}}}`,
		"escaped key": `{"name":"list","inputSchema":{"properties":{"nested":{"properties":{"fixture_token_\u0031234":{}}}}}}`,
		"enum":        `{"name":"list","inputSchema":{"enum":[{"nested":"header_marker"}]}}`,
		"default":     `{"name":"list","inputSchema":{"default":[{"client_marker":true}]}}`,
		"required":    `{"name":"list","inputSchema":{"required":["fixture_token_1234"]}}`,
		"items":       `{"name":"list","inputSchema":{"items":{"description":"contains fixture_token_1234"}}}`,
		"composite":   `{"name":"list","inputSchema":{"oneOf":[{"allOf":[{"title":"header_marker"}]}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := json.RawMessage(`{"tools":[{"name":"ok"},` + descriptor + `]}`)
			if !json.Valid(raw) {
				t.Fatal("invalid fixture")
			}
			tools, _, err := c.parseToolsPage(raw)
			if err == nil || tools != nil || strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "_marker") {
				t.Fatal("unsafe descriptor was accepted or reflected in the error")
			}
		})
	}
}

func TestCheckoutRuntimeDiscovery(t *testing.T) {
	const key = "x-substrate-checkout"
	meta := map[string]any{"repository": "team/project", "base": "main", "directory": ".", "token": false, "extra": "ignored"}
	raw := map[string]any{"type": "object", key: meta}
	for _, runtime := range []string{"", "docker", "agentsubstrate"} {
		if runtime != "" {
			meta["runtime"] = runtime
		}
		schema := discoveredSchema("workspace_preflight", raw)
		got, _ := schema[key].(map[string]any)
		value, present := got["runtime"]
		if got["repository"] != "team/project" || present != (runtime != "") || (present && value != runtime) {
			t.Fatalf("runtime %q discovered as %v", runtime, got)
		}
		if _, ok := got["extra"]; ok {
			t.Fatal("unrecognized metadata retained")
		}
		if _, ok := SanitizeSchema(schema)[key]; ok {
			t.Fatal("checkout metadata leaked into model arguments")
		}
	}
	for _, mark := range []any{true, false, "true", nil} {
		meta["key"] = mark
		got, _ := discoveredSchema("workspace_preflight", raw)[key].(map[string]any)
		if value, present := got["key"]; present != (mark == true) || present && value != true {
			t.Fatalf("a mark %v for SSH keys was discovered as %v", mark, got)
		}
	}
	if _, ok := discoveredSchema("workspace_edit", raw)[key]; ok {
		t.Fatal("checkout metadata accepted on unrelated tool")
	}
	for _, v := range []any{nil, "", "other", "Docker", false, []any{"docker"}, map[string]any{}} {
		meta["runtime"] = v
		if discoveredSchema("workspace_preflight", raw) != nil {
			t.Fatalf("invalid runtime %v silently accepted", v)
		}
	}
}

func TestVariablesDiscovery(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  bool
	}{{true, true}, {false, false}, {"true", false}, {map[string]any{"a": "b"}, false}} {
		schema := discoveredSchema("workspace_exec", map[string]any{"type": "object", variablesKey: tc.value})
		if got, present := schema[variablesKey]; present != tc.want || present && got != true {
			t.Errorf("%v was discovered as %v", tc.value, got)
		}
		if _, present := SanitizeSchema(schema)[variablesKey]; present {
			t.Error("a worker's mark is in the arguments that a model sees")
		}
	}
}

func TestClientChallengeScrubsHeaders(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	for _, transport := range []string{TransportStreamableHTTP, TransportSSE} {
		c, err := NewClient(ClientConfig{URL: srv.URL, Transport: transport, BearerToken: "fixture_token_1234"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Discover(t.Context())
		var challenge *AuthChallengeError
		if !errors.As(err, &challenge) || challenge.WWWAuthenticate != "Bearer [redacted]" {
			t.Fatal("challenge reflected a credential")
		}
	}
}

// One call's answer is cut at the text it may hold, which its caller can raise
// up to what the body may hold.
func TestACallsAnswerIsCutAtItsLimit(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		result := map[string]any{"protocolVersion": "2025-11-25", "serverInfo": map[string]any{"name": "FakeMCP"}}
		if req.Method == "tools/call" {
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": strings.Repeat("a", MaxBrokerResult+1)}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	for limit, want := range map[int]int{0: MaxResultTextLen, MaxBrokerResult: MaxBrokerResult} {
		c, err := NewClient(ClientConfig{URL: srv.URL, MaxText: limit})
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.CallTool(t.Context(), "read", nil)
		if err != nil || len(res.Content) != want {
			t.Errorf("a limit of %d answers %d bytes, want %d: %v", limit, len(res.Content), want, err)
		}
	}
}

// A caller learns from the error whether a tool that gave no answer may have
// begun, and an answer that it has no use for is none of these.
func TestACallWithoutAnAnswer(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	hangUp := func(w http.ResponseWriter) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}
	for name, test := range map[string]struct {
		method           string // where it goes wrong
		wrong            func(http.ResponseWriter)
		unanswered, runs bool
	}{
		"the tool's connection ends": {"tools/call", hangUp, true, true},
		"the tool's answer is cut": {"tools/call", func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("{"))
		}, true, true},
		"a proxy answers the tool":           {"tools/call", func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) }, true, true},
		"the first connection ends":          {"initialize", hangUp, true, false},
		"a proxy answers the first question": {"initialize", func(w http.ResponseWriter) { w.WriteHeader(http.StatusServiceUnavailable) }, true, false},
		"the server fails":                   {"tools/call", func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) }, false, false},
		"the server sends elsewhere": {"tools/call", func(w http.ResponseWriter) {
			w.Header().Set("Location", "/other")
			w.WriteHeader(http.StatusFound)
		}, false, false},
		"the server says too much":  {"tools/call", func(w http.ResponseWriter) { _, _ = w.Write(make([]byte, 2<<10)) }, false, false},
		"the server takes too long": {"tools/call", func(http.ResponseWriter) { time.Sleep(1500 * time.Millisecond) }, false, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req jsonRPCReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Method == test.method {
				test.wrong(w)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"protocolVersion": "2025-11-25"}})
		}))
		c, err := NewClient(ClientConfig{URL: srv.URL, MaxBytes: 1 << 10, Timeout: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.CallTool(t.Context(), "run", nil)
		srv.Close()
		none := new(UnansweredError)
		if err == nil || errors.As(err, &none) != test.unanswered || none.Begun != test.runs {
			t.Errorf("%s: %T %v, begun %t", name, err, err, none.Begun)
		}
		// Nothing listens there any more.
		if c, err = NewClient(ClientConfig{URL: srv.URL}); err != nil {
			t.Fatal(err)
		}
		if _, err = c.CallTool(t.Context(), "run", nil); !errors.As(err, &none) || none.Begun {
			t.Errorf("nothing listens: %T %v", err, err)
		}
	}
}

func TestParseToolsPageKeepsATitleAndAValidLine(t *testing.T) {
	const marker = "fixture_token_1234"
	c, err := NewClient(ClientConfig{URL: "https://mcp.example.test/mcp", BearerToken: marker})
	if err != nil {
		t.Fatal(err)
	}
	const schema = `"inputSchema":{"type":"object","required":["text"],"properties":{
		"text":{"type":"string"},"pin":{"type":"string","writeOnly":true},"code":{"type":"string","format":"password"}}}`
	line := func(form string) string {
		return fmt.Sprintf(`"_meta":{%q:{"icon":"records","action":%q,"doing":"Finding","done":"Found"}}`, LineMetaKey, form)
	}
	for name, tc := range map[string]struct {
		tool, title, icon, action, dropped string
	}{
		"both":                {tool: `"title":"Find notes",` + line("Find “{text}”"), title: "Find notes", icon: "records", action: "Find “{text}”"},
		"neither":             {tool: `"description":"Finds"`},
		"an annotated title":  {tool: `"annotations":{"title":"Find notes"}`, title: "Find notes"},
		"a title of no text":  {tool: `"title":7`},
		"a title of lines":    {tool: `"title":"Find\u0007 notes\nand more"`, title: "Find notes"},
		"an unknown icon":     {tool: `"_meta":{"substrate.reamde.dev/line":{"icon":"rocket","action":"Go","doing":"Going","done":"Went"}}`, icon: "tool", action: "Go"},
		"another key":         {tool: `"_meta":{"example.test/line":{"action":"Go"}}`},
		"meta of no object":   {tool: `"_meta":"line"`},
		"a line of no object": {tool: `"_meta":{"substrate.reamde.dev/line":"Go"}`, dropped: "no object"},
		"a broken form":       {tool: line("Find {text"), dropped: "without its }"},
		"no such argument":    {tool: line("Find {query}"), dropped: "not a declared argument"},
		"a write-only one":    {tool: line("Unlock[ with {pin}]"), dropped: "marks as a secret"},
		"a password":          {tool: line("Unlock[ with {code}]"), dropped: "marks as a secret"},
		"over 2 KiB":          {tool: line(strings.Repeat("a", 2<<10)), dropped: "over 2048 bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			tools, _, err := c.parseToolsPage(json.RawMessage(`{"tools":[{"name":"find",` + schema + `,` + tc.tool + `}]}`))
			if err != nil || len(tools) != 1 {
				t.Fatalf("a line failed the discovery: %v, %v", tools, err)
			}
			got := tools[0]
			if got.Title != tc.title {
				t.Errorf("title %q, want %q", got.Title, tc.title)
			}
			if (got.LineDropped != "") != (tc.dropped != "") || !strings.Contains(got.LineDropped, tc.dropped) {
				t.Errorf("dropped for %q, want %q", got.LineDropped, tc.dropped)
			}
			if tc.action == "" {
				if got.Line != nil {
					t.Fatalf("kept the line %+v", got.Line.Declared())
				}
				return
			}
			if got.Line == nil || got.Line.Icon != tc.icon || got.Line.Action != tc.action {
				t.Fatalf("line %+v, want %s %q", got.Line, tc.icon, tc.action)
			}
		})
	}
	tools, _, err := c.parseToolsPage(json.RawMessage(`{"tools":[{"name":"find","title":"Find ` + marker + `",` + schema + `,` + line("Find "+marker) + `}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(tools[0].Title, tools[0].LineDropped)
	if tools[0].Line != nil {
		got += tools[0].Line.Action
	}
	if strings.Contains(got, marker) {
		t.Fatal("a title or a line kept the credential")
	}
}
