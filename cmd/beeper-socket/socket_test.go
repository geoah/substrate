package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSubscriptionAndReconciliation(t *testing.T) {
	var opens, scans, posts atomic.Int32
	got := make(chan hint, 32)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || r.Header.Get("Authorization") == "Bearer token" || r.Method != http.MethodPost || r.URL.Path != "/webhooks/example.com/live" {
			t.Error("bad webhook request")
		}
		if posts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		data, _ := io.ReadAll(r.Body)
		var h hint
		if err := json.Unmarshal(data, &h); err != nil || h.Version != 1 || strings.Contains(string(data), "private") {
			t.Errorf("unexpected webhook body %s", data)
		}
		w.WriteHeader(http.StatusAccepted)
		got <- h
	}))
	defer hook.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" || r.Method != http.MethodGet {
			t.Error("expected authenticated GET")
		}
		switch r.URL.Path {
		case "/v1/chats":
			scans.Add(1)
			if r.URL.Query().Get("cursor") == "next" {
				if r.URL.Query().Get("direction") != "before" {
					t.Error("wrong paging direction")
				}
				_, _ = io.WriteString(w, `{"items":[{"id":"recovered","title":"private"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[{"id":"recent"}],"hasMore":true,"oldestCursor":"next"}`)
		case "/v1/ws":
			u := websocket.Upgrader{}
			c, err := u.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			n := opens.Add(1)
			_ = c.WriteJSON(map[string]any{"type": "ready"})
			var sub frame
			if c.ReadJSON(&sub) != nil || sub.Type != "subscriptions.set" || !slices.Equal(sub.ChatIDs, []string{"*"}) {
				t.Error("bad subscription")
				return
			}
			_ = c.WriteJSON(frame{Type: "subscriptions.updated", ChatIDs: sub.ChatIDs})
			if n == 1 {
				_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"message.upserted","seq":1,"chatID":"room","ids":["one"],"entries":[{"id":"one","text":"private"}]}`))
				_ = c.WriteJSON(frame{Type: "chat.upserted", Seq: 2, ChatID: "room", IDs: []string{"room"}})
				_ = c.WriteJSON(frame{Type: "message.deleted", Seq: 3, ChatID: "room", IDs: []string{"two"}})
				_ = c.WriteJSON(frame{Type: "message.deleted", Seq: 3, ChatID: "room", IDs: []string{"duplicate"}})
				return
			}
			_ = c.WriteJSON(frame{Type: "chat.deleted", Seq: 1, ChatID: "removed"})
			_, _, _ = c.ReadMessage()
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer api.Close()
	b, err := newBridge(api.URL, "token", hook.URL+"/webhooks/example.com/live")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	go b.watch(ctx)
	go b.scanPaced(ctx, 25*time.Millisecond)
	go b.deliver(ctx)
	seen := map[string]int{}
	for seen["room"] == 0 || seen["removed"] == 0 || seen["recovered"] == 0 || scans.Load() < 4 {
		select {
		case h := <-got:
			seen[h.ChatID]++
			if h.ChatID == "room" && (!h.Event || !slices.Equal(h.IDs, []string{"one", "two"})) {
				t.Fatalf("unexpected message ids %v", h.IDs)
			}
		case <-ctx.Done():
			t.Fatalf("missing deliveries %v", seen)
		}
	}
	if opens.Load() < 2 || scans.Load() < 4 || !b.connected.Load() {
		t.Fatal("no confirmed resubscription and second scan")
	}
}

func TestCoalesceBoundsAndOrigins(t *testing.T) {
	batch := coalesce([]hint{{ChatID: "a"}, {ChatID: "b", IDs: []string{"1", "1", "2", "3", "4", "5", "6", "7", "8", "9"}}, {ChatID: "a", IDs: []string{"1"}}})
	if len(batch) != 3 || len(batch[1].IDs) != maxIDs || batch[2].IDs[0] != "9" {
		t.Fatalf("lost or repeated hints %v", batch)
	}
	for _, bad := range []string{"https://example.com", "http://localhost/path", "http://localhost@evil.example.com", "http://127.0.0.1?debug=true"} {
		if _, err := newBridge(bad, "token", "https://example.com/webhooks/example.com/live"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := newBridge("http://localhost", "token", "http://example.com/webhooks/example.com/live"); err == nil {
		t.Error("accepted public cleartext webhook")
	}
}

func TestRepairPriority(t *testing.T) {
	if got := prioritize([]string{"new", "changed"}, []string{"cold", "changed", "older"}); !slices.Equal(got, []string{"new", "changed", "cold", "older"}) {
		t.Fatalf("pending repairs: %v", got)
	}
	got := coalesce([]hint{{ChatID: "room"}, {ChatID: "room", Event: true}, {ChatID: "other"}})
	if len(got) != 2 || !got[0].Event || got[1].Event {
		t.Fatalf("lost live priority: %v", got)
	}
}

func TestLargeScanDrainsOlderRepairs(t *testing.T) {
	// The rotating sample alone can exceed a whole interval's capacity.
	// An absent chat may only appear once, in the first scan after removal.
	var pending []string
	for i := range 50 {
		pending = append(pending, strconv.Itoa(i))
	}
	pending = append(pending, "removed")
	const capacity = int(scanInterval / repairInterval)
	for round := range 6 {
		var changed []string
		for i := range capacity + 1 {
			changed = append(changed, strconv.Itoa(1000+round*100+i))
		}
		queue := prioritize(changed, pending)
		if len(queue) != len(pending)+len(changed) || queue[0] != changed[0] {
			t.Fatal("a repair was dropped or new work lost priority")
		}
		if slices.Contains(queue[:capacity], "removed") {
			return
		}
		pending = queue[capacity:]
	}
	t.Fatal("repeated scans starved a pending removal")
}
