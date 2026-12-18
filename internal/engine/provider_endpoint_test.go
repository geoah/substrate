package engine

import "testing"

func TestURLOriginNormalization(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"https://api.openai.com/v1", "https://api.openai.com"},
		{"HTTPS://API.OPENAI.COM:443/v2/chat", "https://api.openai.com"},
		{"https://api.openai.com:8443/v1", "https://api.openai.com:8443"},
		{"http://localhost:80/mcp", "http://localhost"},
		{"http://localhost:8080/mcp", "http://localhost:8080"},
		{"wss://interactions-rt.soniox.com:443/v1/ws", "wss://interactions-rt.soniox.com"},
		{"ws://127.0.0.1:80/live", "ws://127.0.0.1"},
		{"wss://[2001:DB8::1]:443/ws", "wss://[2001:db8::1]"},
		{"https://[::1]:8443/mcp", "https://[::1]:8443"},
		{"https://user:pass@example.com:443/mcp", "https://user:pass@example.com"},
		{"not-a-valid-url", "not-a-valid-url"},
	}
	for _, tc := range cases {
		if got := urlOrigin(tc.raw); got != tc.want {
			t.Errorf("urlOrigin(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if urlOrigin("https://mcp.ashbyhq.com/mcp") != urlOrigin("https://mcp.ashbyhq.com/mcp/v1") {
		t.Fatal("same-origin path refinement changed origin")
	}
	if urlOrigin("https://mcp.ashbyhq.com/mcp") == urlOrigin("https://evil.example/mcp") {
		t.Fatal("cross-origin URL matched origin")
	}
}
