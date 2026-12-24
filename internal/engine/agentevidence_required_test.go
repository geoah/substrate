package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/geoah/substrate/internal/llm"
)

// A built-in tool declares required as []string; the Anthropic request must
// still carry it, or the model is not told the field is required.
func TestBuiltinToolRequiredReachesAnthropic(t *testing.T) {
	t.Parallel()
	l := &agentLoop{
		evidence: &mcpEvidence{name: mcpEvidenceBuiltin, sources: map[string]evidenceSource{"h": {}}},
		byName:   map[string]agentTool{},
	}
	l.publishEvidenceReader()
	if len(l.defs) != 1 {
		t.Fatalf("defs = %d", len(l.defs))
	}
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()
	c, err := llm.New(llm.WireAnthropic, llm.Config{BaseURL: srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Complete(context.Background(), llm.Request{
		Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}},
		Tools: l.defs, Params: llm.Params{MaxTokens: 16},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, _ := body["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v", body["tools"])
	}
	schema, _ := tools[0].(map[string]any)["input_schema"].(map[string]any)
	req, _ := schema["required"].([]any)
	if len(req) != 1 || !slices.Equal([]any{"handle"}, req) {
		t.Fatalf("required = %v", schema["required"])
	}
}
