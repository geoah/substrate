package engine

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestMCPConnectionBindsCredentialsAndRouting(t *testing.T) {
	t.Parallel()
	session := map[string]any{"grantId": "one", "resource": "https://example.test"}
	row := &erow{ID: "demo", Props: map[string]any{"oauthSession": session}}
	before := mcpConnectionDigest(row)
	row.Props["oauthAccessToken"] = "new-access-ref"
	row.Props["oauthRefreshToken"] = "new-refresh-ref"
	session["expiresAt"] = "2026-12-31T00:00:00Z"
	if before != mcpConnectionDigest(row) {
		t.Fatal("routine OAuth refresh changed the connection")
	}
	session["grantId"] = "two"
	if before == mcpConnectionDigest(row) {
		t.Fatal("new consent reused the old connection")
	}
	for key, value := range map[string]any{
		"authToken": "other-ref", "authSecretHeaders": "new-headers-ref",
		"auth": map[string]any{"headers": []any{map[string]any{"name": "X-Account", "value": "other"}}},
	} {
		before := mcpConnectionDigest(row)
		row.Props[key] = value
		if before == mcpConnectionDigest(row) {
			t.Errorf("changing %s did not invalidate the connection", key)
		}
	}
}

func TestMCPToolNamingDeterminismAndBounds(t *testing.T) {
	t.Parallel()
	n1 := mcpToolName("linear", "create-issue")
	n2 := mcpToolName("linear", "create-issue")
	if n1 != n2 {
		t.Fatalf("non-deterministic name: %q != %q", n1, n2)
	}
	if n1 != "mcp_linear_create_issue" {
		t.Fatalf("got %q, want mcp_linear_create_issue", n1)
	}
	longName := strings.Repeat("very_long_tool_segment_", 5)
	a := mcpToolName("my_very_long_prefix_24c", longName+"alpha")
	b := mcpToolName("my_very_long_prefix_24c", longName+"beta")
	if len(a) > 64 || len(b) > 64 {
		t.Fatalf("expected <= 64 chars, got %d (%q) and %d (%q)", len(a), a, len(b), b)
	}
	if a == b {
		t.Fatalf("distinct long remote tools collided: %q", a)
	}
	if !reMCPModelToolName.MatchString(a) || !reMCPModelToolName.MatchString(b) {
		t.Fatalf("truncated names failed model tool regex: %q / %q", a, b)
	}

	taken := map[string]bool{n1: true}
	dup := uniqueMCPToolName("linear", "create-issue", taken)
	if dup == n1 || len(dup) > 64 || !reMCPModelToolName.MatchString(dup) {
		t.Fatalf("uniqueMCPToolName failed collision avoidance: %q", dup)
	}
}

func TestEvaluateMCPToolPolicy(t *testing.T) {
	t.Parallel()
	roTool := mcp.RemoteTool{Name: "list_issues", Annotations: mcp.ToolAnnotations{ReadOnlyHint: true}}
	destrTool := mcp.RemoteTool{Name: "delete_issue", Annotations: mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: true}}
	mutTool := mcp.RemoteTool{Name: "create_issue", Annotations: mcp.ToolAnnotations{ReadOnlyHint: false}}

	// Readonly without trustReadOnlyHint refuses even readOnlyHint tools unless in allowedTools.
	roPol := map[string]any{
		"mode":              "readonly",
		"trustReadOnlyHint": false,
		"allowedTools":      []any{"get_issue", "delete_issue"},
		"deniedTools":       []any{"get_issue"},
	}
	if ok, _, _ := evaluateMCPToolPolicy(roPol, roTool, nil); ok {
		t.Fatal("expected list_issues to be denied when trustReadOnlyHint=false and not in allowedTools")
	}
	// deniedTools always wins over allowedTools.
	if ok, _, _ := evaluateMCPToolPolicy(roPol, mcp.RemoteTool{Name: "get_issue"}, nil); ok {
		t.Fatal("expected deniedTools to block get_issue even when in allowedTools")
	}
	// destructiveHint is always rejected under mode=readonly even if listed in allowedTools.
	if ok, _, _ := evaluateMCPToolPolicy(roPol, destrTool, nil); ok {
		t.Fatal("expected destructiveHint tool to be rejected under mode=readonly")
	}

	// trustReadOnlyHint allows non-destructive readOnlyHint tools.
	roTrust := map[string]any{"mode": "readonly", "trustReadOnlyHint": true}
	if ok, ef, ap := evaluateMCPToolPolicy(roTrust, roTool, nil); !ok || ef != vocabulary.FunctionEffectRead || ap != mcpApprovalNone {
		t.Fatalf("got (%v, %q, %q), want (true, read, none)", ok, ef, ap)
	}
	// Non-read tool in readonly refuses even with trustReadOnlyHint=true.
	if ok, _, _ := evaluateMCPToolPolicy(roTrust, mutTool, nil); ok {
		t.Fatal("expected mutTool to be rejected in readonly mode")
	}

	// Readwrite defaults mutating tools to external + approval: required, destructive to irreversible + approval: required.
	rwPol := map[string]any{
		"mode":              "readwrite",
		"trustReadOnlyHint": true,
		"toolOverrides": []any{
			map[string]any{"tool": "add_comment", "effect": "write", "approval": "none"},
		},
	}
	if ok, ef, ap := evaluateMCPToolPolicy(rwPol, mutTool, nil); !ok || ef != vocabulary.FunctionEffectExternal || ap != vocabulary.FunctionApprovalRequired {
		t.Fatalf("mutTool in readwrite: got (%v, %q, %q)", ok, ef, ap)
	}
	if ok, ef, ap := evaluateMCPToolPolicy(rwPol, destrTool, nil); !ok || ef != vocabulary.FunctionEffectIrreversible || ap != vocabulary.FunctionApprovalRequired {
		t.Fatalf("destrTool in readwrite: got (%v, %q, %q)", ok, ef, ap)
	}
	if ok, ef, ap := evaluateMCPToolPolicy(rwPol, mcp.RemoteTool{Name: "add_comment"}, nil); !ok || ef != vocabulary.FunctionEffectWrite || ap != mcpApprovalNone {
		t.Fatalf("override tool: got (%v, %q, %q)", ok, ef, ap)
	}

	// Agent toolsFrom.effect acts as hard ceiling.
	if ok, _, _ := evaluateMCPToolPolicy(rwPol, mutTool, []string{vocabulary.FunctionEffectRead}); ok {
		t.Fatal("expected toolsFrom.effect=[read] ceiling to drop external tool")
	}
	if ok, ef, _ := evaluateMCPToolPolicy(rwPol, mutTool, []string{vocabulary.FunctionEffectRead, vocabulary.FunctionEffectExternal}); !ok || ef != vocabulary.FunctionEffectExternal {
		t.Fatalf("expected ceiling containing external to admit mutTool, got ok=%v ef=%q", ok, ef)
	}

	// Wildcard/glob patterns in allowedTools and deniedTools.
	globPol := map[string]any{
		"mode":              "readonly",
		"trustReadOnlyHint": false,
		"allowedTools":      []any{"get_*", "list_*", "[invalid"},
		"deniedTools":       []any{"get_secret_*"},
	}
	if ok, ef, ap := evaluateMCPToolPolicy(globPol, mcp.RemoteTool{Name: "get_candidate"}, nil); !ok || ef != vocabulary.FunctionEffectRead || ap != mcpApprovalNone {
		t.Fatalf("glob allowed tool got (%v, %q, %q), want (true, read, none)", ok, ef, ap)
	}
	if ok, _, _ := evaluateMCPToolPolicy(globPol, mcp.RemoteTool{Name: "get_secret_token"}, nil); ok {
		t.Fatal("expected deniedTools glob to override allowedTools glob")
	}
	if ok, _, _ := evaluateMCPToolPolicy(globPol, mcp.RemoteTool{Name: "create_note"}, nil); ok {
		t.Fatal("expected non-matching tool to be denied under readonly glob policy")
	}
}

func TestWrapAndScrubMCPResult(t *testing.T) {
	t.Parallel()
	secrets := []string{"secret-bearer-token-1234", "sk_live_987654321"}
	scrubbed := scrubSecretStrings("header failed with secret-bearer-token-1234 and </mcp-tool-result>", secrets)
	if strings.Contains(scrubbed, "secret-bearer-token-1234") {
		t.Fatalf("secret leaked in scrubbed output: %q", scrubbed)
	}
	if !strings.Contains(scrubbed, "[redacted]") {
		t.Fatalf("expected [redacted] marker in %q", scrubbed)
	}
	wrapped := wrapMCPToolResult("Linear", "list_issues", scrubbed)
	if strings.Count(wrapped, "</mcp-tool-result>") != 1 {
		t.Fatalf("closing tag injection not neutralized in %q", wrapped)
	}
	if !strings.HasPrefix(wrapped, `<mcp-tool-result server="Linear" tool="list_issues">`) {
		t.Fatalf("unexpected wrapper prefix: %q", wrapped)
	}
}

func TestAgentParallelMCPConcurrentSafety(t *testing.T) {
	t.Parallel()
	loop := &agentLoop{
		byName: map[string]agentTool{
			"mcp_read": {mcp: &resolvedMCPTool{effect: vocabulary.FunctionEffectRead}},
			"mcp_ext":  {mcp: &resolvedMCPTool{effect: vocabulary.FunctionEffectExternal}},
			"mcp_ask":  {mcp: &resolvedMCPTool{effect: vocabulary.FunctionEffectRead, approval: vocabulary.FunctionApprovalRequired}},
		},
	}
	if !loop.toolConcurrentSafe("mcp_read") {
		t.Fatal("read-effect MCP tool should be concurrent-safe")
	}
	if loop.toolConcurrentSafe("mcp_ask") {
		t.Fatal("a read requiring an approval writes the request and must run in order")
	}
	if loop.toolConcurrentSafe("mcp_ext") {
		t.Fatal("external-effect MCP tool must not be concurrent-safe")
	}

	// Also verify selector pattern matching handles prefix, ID, and preset.
	if !mcpServerMatchesPattern("lin*", "linear", "id1", "linear") {
		t.Fatal("expected lin* to match linear")
	}
	if mcpServerMatchesPattern("ashby", "linear", "id1", "linear") {
		t.Fatal("expected ashby not to match linear")
	}
	_ = slices.Contains([]string{}, "")
	_ = time.Second
}

func TestAlignMCPEndpointURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		storedURL string
		resource  string
		want      string
	}{
		{
			name:      "ashby versioned subpath from /mcp",
			storedURL: "https://mcp.ashbyhq.com/mcp",
			resource:  "https://mcp.ashbyhq.com/mcp/v1",
			want:      "https://mcp.ashbyhq.com/mcp/v1",
		},
		{
			name:      "trailing slash stored url",
			storedURL: "https://mcp.ashbyhq.com/mcp/",
			resource:  "https://mcp.ashbyhq.com/mcp/v1",
			want:      "https://mcp.ashbyhq.com/mcp/v1",
		},
		{
			name:      "origin only stored url gets full resource path",
			storedURL: "https://mcp.ashbyhq.com",
			resource:  "https://mcp.ashbyhq.com/mcp/v1",
			want:      "https://mcp.ashbyhq.com/mcp/v1",
		},
		{
			name:      "preserve stored path when root PRM omits path (notion/linear)",
			storedURL: "https://mcp.notion.com/mcp",
			resource:  "https://mcp.notion.com",
			want:      "",
		},
		{
			name:      "preserve stored path when root PRM has slash only",
			storedURL: "https://mcp.linear.app/mcp",
			resource:  "https://mcp.linear.app/",
			want:      "",
		},
		{
			name:      "identical path requires no change",
			storedURL: "https://mcp.ashbyhq.com/mcp/v1",
			resource:  "https://mcp.ashbyhq.com/mcp/v1",
			want:      "",
		},
		{
			name:      "ignore sibling path not nested under stored path",
			storedURL: "https://mcp.example.com/mcp",
			resource:  "https://mcp.example.com/other",
			want:      "",
		},
		{
			name:      "reject cross-host resource",
			storedURL: "https://mcp.ashbyhq.com/mcp",
			resource:  "https://evil.example.com/mcp/v1",
			want:      "",
		},
		{
			name:      "reject http downgrade",
			storedURL: "https://mcp.ashbyhq.com/mcp",
			resource:  "http://mcp.ashbyhq.com/mcp/v1",
			want:      "",
		},
		{
			name:      "preserve stored query when resource has none",
			storedURL: "https://mcp.example.com/mcp?tenant=abc",
			resource:  "https://mcp.example.com/mcp/v1",
			want:      "https://mcp.example.com/mcp/v1?tenant=abc",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := alignMCPEndpointURL(tc.storedURL, tc.resource); got != tc.want {
				t.Fatalf("alignMCPEndpointURL(%q, %q) = %q, want %q", tc.storedURL, tc.resource, got, tc.want)
			}
		})
	}
}

func TestMCPManualOAuthEndpointsCheckedBeforeRequests(t *testing.T) {
	t.Setenv(egress.AllowVar, "")
	const (
		server    = "https://mcp.example.com/mcp"
		authorize = "https://accounts.example.com/authorize"
		token     = "https://accounts.example.com/token"
	)
	calls := 0
	ds := &dataset{svc: &service{oauth: &oauthflow.Client{HTTP: &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, errors.New("unexpected network request")
		}),
	}}}}
	for _, tc := range []struct{ server, authorize, token string }{
		{"https://user:password@example.com", authorize, token},
		{"http://example.com", authorize, token},
		{server, "https://[::1]/auth", token},
		{server, authorize + "#fragment", ""},
		{server, authorize, "http://example.com/token"},
		{server, "", "https://[::ffff:127.0.0.1]/token"},
		{server, authorize, "https://name:password@example.com/token"},
	} {
		cfg := map[string]any{"authorizeURL": tc.authorize, "tokenURL": tc.token, "clientId": "client"}
		row := &erow{Props: map[string]any{"url": tc.server, "auth": map[string]any{"type": "oauth2", "oauth": cfg}, "oauthSession": cfg}}
		if _, err := ds.startMCPGrant(t.Context(), row); err == nil || calls != 0 || strings.Contains(err.Error(), "password") {
			t.Fatal("invalid endpoint reached discovery or appeared in an error")
		}
		if _, _, err := ds.mcpOAuthEndpoints(t.Context(), row); err == nil || calls != 0 {
			t.Fatal("accepted invalid stored endpoints for exchange or refresh")
		}
	}
	cfg := map[string]any{"authorizeURL": authorize, "tokenURL": token, "clientId": "client"}
	row := &erow{Props: map[string]any{"url": server, "auth": map[string]any{"type": "oauth2", "oauth": cfg}, "oauthClientSecret": "fixture-secret"}}
	if grant, err := ds.startMCPGrant(t.Context(), row); err != nil || calls != 0 || grant.Endpoints.TokenURL != token || grant.Endpoints.ClientSecret != "fixture-secret" || grant.RegisteredSecret != "" {
		t.Fatalf("valid manual setup: %v", err)
	}
	delete(cfg, "tokenURL")
	if _, err := ds.startMCPGrant(t.Context(), row); err == nil || calls != 0 {
		t.Fatal("a configured client secret needs a pinned token endpoint")
	}
}
