package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/egress"
)

func TestClientRenewsARefusedTokenOnce(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	for name, tc := range map[string]struct {
		accepts string // the one token the server takes
		renewed string
		err     error
		status  int // of the challenge the call ends in, 0 for none
		renews  int
	}{
		"ended early":           {accepts: "new-token", renewed: "new-token", renews: 1},
		"new one refused too":   {accepts: "none", renewed: "new-token", status: 401, renews: 1},
		"nothing to renew with": {accepts: "new-token", status: 401, renews: 1},
		"renewal fails":         {accepts: "new-token", err: errors.New("token endpoint down"), renews: 1},
		"forbidden":             {accepts: "forbidden", status: 403},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req jsonRPCReq
				_ = json.NewDecoder(r.Body).Decode(&req)
				if tc.accepts == "forbidden" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+tc.accepts {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				if req.Method == "tools/call" {
					calls++
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
					"protocolVersion": Versions[0],
					"content":         []any{map[string]any{"type": "text", "text": "old-token new-token"}},
				}})
			}))
			defer srv.Close()

			renews := 0
			client, err := NewClient(ClientConfig{
				URL: srv.URL, BearerToken: "old-token", HTTPClient: srv.Client(),
				Renew: func(_ context.Context, rejected string) (string, error) {
					renews++
					if rejected != "old-token" {
						t.Errorf("rejected = %q", rejected)
					}
					return tc.renewed, tc.err
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := client.CallTool(t.Context(), "write", nil)
			var challenge *AuthChallengeError
			switch {
			case tc.status != 0:
				if !errors.As(err, &challenge) || challenge.Status != tc.status {
					t.Fatalf("err = %v, want a %d challenge", err, tc.status)
				}
			case tc.err != nil:
				if !errors.Is(err, ErrRenewFailed) || strings.Contains(err.Error(), tc.err.Error()) {
					t.Fatalf("err = %v, want ErrRenewFailed without its cause", err)
				}
			default:
				if err != nil || calls != 1 {
					t.Fatalf("err = %v, %d tool calls ran", err, calls)
				}
				if strings.Contains(res.Content, "-token") {
					t.Fatalf("a token reached the result: %q", res.Content)
				}
			}
			if renews != tc.renews {
				t.Fatalf("renewed %d times, want %d", renews, tc.renews)
			}
		})
	}
}

// A token that ends between the initialize call and its notification is
// renewed for the notification too.
func TestSSENotificationRenewsARefusedToken(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	lines := make(chan []byte, 4)
	var accepts atomic.Value
	accepts.Store("old-token")
	var notified atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+accepts.Load().(string) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/event-stream")
			fl := w.(http.Flusher)
			_, _ = fmt.Fprint(w, "event: endpoint\ndata: /messages\n\n")
			fl.Flush()
			for {
				select {
				case line := <-lines:
					_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", line)
					fl.Flush()
				case <-r.Context().Done():
					return
				}
			}
		}
		var req jsonRPCReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.WriteHeader(http.StatusAccepted)
		if req.Method == "notifications/initialized" {
			notified.Add(1)
			return
		}
		if req.Method == "initialize" {
			accepts.Store("new-token")
		}
		line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
			"protocolVersion": "2024-11-05", "tools": []any{},
		}})
		lines <- line
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		URL: srv.URL, Transport: TransportSSE, BearerToken: "old-token",
		Renew: func(context.Context, string) (string, error) { return "new-token", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Discover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := notified.Load(); n != 1 {
		t.Fatalf("%d notifications arrived, want 1", n)
	}
}
