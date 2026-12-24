package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/oauthflow"
)

// A server that ends an access token before its time is answered with one
// refresh, and calls that were refused together share it.
func TestMCPTokenEndedEarlyIsRenewedDB(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := t.Context()
	var refreshes atomic.Int32
	status := http.StatusOK
	grant := `{"access_token":"renewed-access","token_type":"Bearer","expires_in":3600}`
	ds.svc.oauth = &oauthflow.Client{
		StateKey:    []byte("test-mcp-renew-key"),
		CallbackURL: "https://substrate.example/callback",
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			refreshes.Add(1)
			time.Sleep(200 * time.Millisecond)
			return &http.Response{
				StatusCode: status,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(grant)),
			}, nil
		})},
	}
	ref := putConnectedMCPServer(t, ds, "early", "oauth2", "https://mcp.example.com/mcp")
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}

	// The client built for a connection renews through the dataset.
	cfg, _, err := ds.buildMCPClientConfig(ctx, row, &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		code := http.StatusUnauthorized
		if r.Header.Get("Authorization") == "Bearer renewed-access" {
			code = http.StatusOK
		}
		var req struct{ ID any }
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
			"protocolVersion": mcp.Versions[0], "content": []any{},
		}})
		return &http.Response{
			StatusCode: code,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(body)),
		}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	client, err := mcp.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			token, err := ds.renewMCPToken(ctx, row, "fixture-access")
			if err != nil || token != "renewed-access" {
				t.Errorf("renew = %q, %v", token, err)
			}
		})
	}
	wg.Wait()
	// The client still holds the old token, and takes the renewed one.
	if _, err := client.CallTool(ctx, "read", nil); err != nil {
		t.Fatal(err)
	}
	if n := refreshes.Load(); n != 1 {
		t.Fatalf("%d refreshes, want 1", n)
	}

	// A process that cannot write sends no refresh.
	ds.svc.readOnly = true
	if _, err := ds.renewMCPToken(ctx, row, "renewed-access"); !errors.Is(err, ErrDirectoryReadOnly) {
		t.Fatalf("renew on a read-only service = %v", err)
	}
	ds.svc.readOnly = false
	if n := refreshes.Load(); n != 1 {
		t.Fatalf("%d refreshes, want 1", n)
	}

	// A refused grant leaves the server's refusal to stand, and asks for a
	// sign-in as any refused refresh does.
	status, grant = http.StatusBadRequest, `{"error":"invalid_grant"}`
	token, err := ds.renewMCPToken(ctx, row, "renewed-access")
	if err != nil || token != "" {
		t.Fatalf("renew on a refused grant = %q, %v", token, err)
	}
	after, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got := propString(after, "status"); got != mcpStatusAuthorizing {
		t.Fatalf("status = %q, want %q", got, mcpStatusAuthorizing)
	}

	// Discovery keeps the provider's reason for a refresh that failed.
	status, grant = http.StatusServiceUnavailable, `{"error":"temporarily_unavailable"}`
	other := putConnectedMCPServer(t, ds, "down", "oauth2", "https://mcp.example.com/mcp")
	if row, err = ds.loadRowDB(ctx, other); err != nil {
		t.Fatal(err)
	}
	ds.svc.mcpHTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{}, Body: http.NoBody}, nil
	})}
	res, err := ds.refreshOneMCPServer(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.LastError, mcpRefreshFailed) {
		t.Fatalf("lastError = %q, want the refresh's reason", res.LastError)
	}
}
