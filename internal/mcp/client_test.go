package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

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
