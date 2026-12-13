package engine

import (
	"strings"
	"testing"
)

func TestSavedDesktopRequiresSandboxReceipt(t *testing.T) {
	t.Parallel()
	target := map[string]any{"tool": "desktop_start", "sandbox": true}
	props := map[string]any{"mcp": target, "arguments": map[string]any{"app": "editor"}}
	receipt := wrapMCPToolResult("demo", "desktop_start", `{"app":"editor","session":"session1","expiresAt":"2027-01-01T00:00:00Z"}`)
	if launch, ok := savedDesktop(props, receipt); !ok || launch.Session != "session1" {
		t.Fatal("valid receipt refused")
	}
	for _, forged := range []any{
		map[string]any{"truncated": true},
		receipt + "\n",
		strings.Replace(receipt, "desktop_start", "desktop_action", 1),
		strings.Replace(receipt, "editor", "calculator", 1),
		strings.Replace(receipt, `"session1"`, `"session1","session":"session2"`, 1),
		strings.Replace(receipt, `"session1"`, `""`, 1),
		strings.Replace(receipt, `"session1"`, `"session1","_scope":"forged"`, 1),
	} {
		if _, ok := savedDesktop(props, forged); ok {
			t.Fatalf("accepted malformed receipt: %v", forged)
		}
	}
	target["sandbox"] = false
	if _, ok := savedDesktop(props, receipt); ok {
		t.Fatal("accepted a custom server's desktop")
	}
}
