package catalog

import "testing"

func TestMCPPresetsValidAndConservative(t *testing.T) {
	presets := MCPPresets()
	wantIDs := []string{"ashby", "granola", "wiz", "datadog", "notion", "linear", "github", "sandbox", "custom"}
	if len(presets) != len(wantIDs) {
		t.Fatalf("got %d presets, want %d", len(presets), len(wantIDs))
	}
	wantURLs := map[string]string{
		"ashby":   "https://mcp.ashbyhq.com/mcp/v1",
		"granola": "https://mcp.granola.ai/mcp",
		"wiz":     "https://mcp.app.wiz.io",
		"datadog": "https://mcp.datadoghq.com/v1/mcp",
		"notion":  "https://mcp.notion.com/mcp",
		"linear":  "https://mcp.linear.app/mcp",
		"github":  "https://api.githubcopilot.com/mcp/readonly",
	}
	for i, want := range wantIDs {
		p := presets[i]
		if p.ID != want {
			t.Errorf("preset[%d].ID = %q, want %q", i, p.ID, want)
		}
		if p.DefaultPolicy.Mode != "readonly" {
			t.Errorf("%s default mode = %q, want readonly", p.ID, p.DefaultPolicy.Mode)
		}
		if p.DefaultPolicy.TrustReadOnlyHint {
			t.Errorf("%s trustReadOnlyHint = true, want false", p.ID)
		}
		if p.DefaultPolicy.TimeoutSeconds <= 0 {
			t.Errorf("%s timeoutSeconds = %d, want > 0", p.ID, p.DefaultPolicy.TimeoutSeconds)
		}
		if p.ID == "sandbox" {
			if p.DefaultURL != "" || p.AuthType != "bearer" || len(p.DefaultPolicy.AllowedTools) != 1 || p.DefaultPolicy.AllowedTools[0] != "sandbox_info" {
				t.Errorf("the sandbox must require an operator URL and expose only its description by default: %+v", p)
			}
		} else if p.ID != "custom" {
			if p.DefaultURL == "" {
				t.Errorf("%s missing defaultURL", p.ID)
			}
			if wantURL, ok := wantURLs[p.ID]; ok && p.DefaultURL != wantURL {
				t.Errorf("%s defaultURL = %q, want %q", p.ID, p.DefaultURL, wantURL)
			}
			if len(p.DefaultPolicy.AllowedTools) == 0 || len(p.DefaultPolicy.DeniedTools) == 0 {
				t.Errorf("%s missing conservative allowed/denied lists", p.ID)
			}
		}
	}
	got, ok := FindMCPPreset("granola")
	if !ok || got.ToolPrefix != "granola" || got.AuthType != "oauth2" {
		t.Fatalf("FindMCPPreset(granola) = %+v, %v", got, ok)
	}
	// Verify returned slice is cloned.
	got.DefaultPolicy.AllowedTools[0] = "mutated"
	again, _ := FindMCPPreset("granola")
	if again.DefaultPolicy.AllowedTools[0] == "mutated" {
		t.Fatal("FindMCPPreset returned uncloned slice")
	}
}
