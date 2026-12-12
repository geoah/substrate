package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

type mcpStubDataset struct {
	stubDataset
	refreshOut *substrate.MCPServerRefresh
	oauthOut   substrate.MCPOAuthStart
}

func (m mcpStubDataset) RefreshMCPServer(_ context.Context, _ substrate.Actor, id string) (*substrate.MCPServerRefresh, error) {
	if m.refreshOut != nil {
		out := *m.refreshOut
		out.ID = id
		return &out, nil
	}
	now := time.Now().UTC()
	return &substrate.MCPServerRefresh{
		ID:           id,
		Status:       "connected",
		DiscoveredAt: &now,
		ServerInfo:   &substrate.MCPServerInfo{Name: "stub", Version: "1.0"},
		ToolCount:    1,
		Tools:        []substrate.MCPDiscoveredTool{{Name: "list_items"}},
	}, nil
}

func (m mcpStubDataset) StartMCPOAuth(_ context.Context, _ substrate.Actor, _ string) (substrate.MCPOAuthStart, error) {
	return m.oauthOut, nil
}

func TestGetMCPPresets(t *testing.T) {
	t.Parallel()
	env := newStubEnv(t, stubDataset{})
	rec := env.do(t, http.MethodGet, "/api/v1/mcp/presets", stubToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	list := decodeJSON[substrate.OperationalList[substrate.MCPPreset]](t, rec)
	if len(list.Items) < 7 {
		t.Fatalf("expected curated presets + custom, got %d", len(list.Items))
	}
	gotURLs := map[string]string{}
	for _, p := range list.Items {
		gotURLs[p.ID] = p.DefaultURL
		if p.DefaultPolicy.Mode != "readonly" || p.DefaultPolicy.TrustReadOnlyHint {
			t.Fatalf("preset %s has unsafe default policy: %+v", p.ID, p.DefaultPolicy)
		}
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
	for id, wantURL := range wantURLs {
		if gotURLs[id] != wantURL {
			t.Fatalf("preset %s defaultURL = %q, want %q", id, gotURLs[id], wantURL)
		}
	}
}

func TestPostMCPServerRefreshAndOAuthStart(t *testing.T) {
	t.Parallel()
	env := newStubEnv(t, mcpStubDataset{
		oauthOut: substrate.MCPOAuthStart{AuthorizeURL: "https://auth.example.com/authorize?state=xyz"},
	})
	rec := env.do(t, http.MethodPost, "/api/v1/mcp/servers/srv-1/refresh", stubToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	ref := decodeJSON[substrate.MCPServerRefresh](t, rec)
	if ref.ID != "srv-1" || ref.Status != "connected" || ref.ToolCount != 1 {
		t.Fatalf("unexpected refresh payload: %+v", ref)
	}

	orec := env.do(t, http.MethodPost, "/api/v1/mcp/servers/srv-1/oauth/start", stubToken, nil)
	if orec.Code != http.StatusOK {
		t.Fatalf("oauth start status = %d, want 200 (body %s)", orec.Code, orec.Body.String())
	}
	if cc := orec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("oauth/start Cache-Control = %q, want no-store", cc)
	}
	out := decodeJSON[substrate.MCPOAuthStart](t, orec)
	if out.AuthorizeURL != "https://auth.example.com/authorize?state=xyz" {
		t.Fatalf("unexpected authorizeURL: %q", out.AuthorizeURL)
	}
}
