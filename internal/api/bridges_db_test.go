package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/bridge"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestBridgeHTTPAndWebSocketRoundTrip(t *testing.T) {
	env := newDBEnv(t)

	// Install a runtime:external agent via the API in this repository's namespace.
	pkg := env.repository + "/ext"
	docs := []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "t3", map[string]any{
			"description": "T3 harness",
			"runtime":     vocabulary.AgentRuntimeExternal,
		}),
	}
	if rec := env.do(t, http.MethodPost, "/api/v1/vocabulary/apply", env.token, map[string]any{"documents": docs}); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("apply vocabulary: %d %s", rec.Code, rec.Body.String())
	}

	// Create bridge record.
	rec := env.do(t, http.MethodPut, recordPath(vocabulary.KindLLMAgentBridge, "api-t3"), env.token, map[string]any{
		"properties": map[string]any{
			"label":   "API T3",
			"agent":   vocabulary.RecordPath("substrate.reamde.dev/core/agent", "~/ext/t3"),
			"harness": "t3",
			"enabled": true,
		},
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create bridge: %d %s", rec.Code, rec.Body.String())
	}

	// Mint bridge token.
	tokRec := env.do(t, http.MethodPost, "/api/v1/bridges/api-t3/token", env.token, nil)
	wantStatus(t, tokRec, http.StatusOK)
	bt := decodeJSON[substrate.BridgeToken](t, tokRec)
	if !strings.HasPrefix(bt.Token, "sbr_") {
		t.Fatalf("unexpected token %q", bt.Token)
	}

	// Bridge token cannot access regular record routes.
	if r := env.do(t, http.MethodGet, recordsPath, bt.Token, nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("bridge token on records: %d %s", r.Code, r.Body.String())
	}

	// Sync catalog.
	catRec := env.do(t, http.MethodPost, "/api/v1/bridges/catalog", bt.Token, bridge.CatalogPayload{
		ProtocolVersion: bridge.ProtocolVersion,
		BridgeVersion:   "0.1.0",
		Targets: []bridge.Target{
			{ExternalID: "repo-1", Label: "Repo 1", EnvironmentLabel: "workstation"},
		},
	})
	wantStatus(t, catRec, http.StatusOK)

	// Connect over real WebSocket.
	srv := httptest.NewServer(env.h)
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/bridges/connect"
	hdr := http.Header{"Authorization": {"Bearer " + bt.Token}}
	ws, wsResp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	t.Cleanup(func() { _ = ws.Close() })

	// Handle one OpStart command on the client side of the WS.
	started := make(chan bridge.StartCommand, 1)
	go func() {
		var req bridge.Request
		if err := ws.ReadJSON(&req); err != nil {
			return
		}
		if req.Op == bridge.OpStart {
			var cmd bridge.StartCommand
			_ = json.Unmarshal(req.Payload, &cmd)
			started <- cmd
			res, _ := json.Marshal(bridge.StartResult{ExternalSessionID: "ws-sess-1"})
			_ = ws.WriteJSON(bridge.Response{ID: req.ID, OK: true, Result: res})
		}
	}()

	// Discover the created target id.
	listRec := env.do(t, http.MethodGet, recordsPath+"?filter="+url.QueryEscape(`{"kinds":["`+vocabulary.KindLLMAgentTarget+`"]}`), env.token, nil)
	wantStatus(t, listRec, http.StatusOK)
	page := decodeJSON[substrate.Page](t, listRec)
	if len(page.Records) != 1 {
		t.Fatalf("expected 1 target, got %d", len(page.Records))
	}
	targetID := page.Records[0].ID

	// Start a chat against the external agent over HTTP.
	chatBody, _ := json.Marshal(substrate.ChatInput{
		Message:   "hello over ws",
		MessageID: "http-m1",
		External:  &substrate.ExternalChatInput{Target: targetID},
	})
	chatCtx, chatCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer chatCancel()
	chatReq, _ := http.NewRequestWithContext(chatCtx, http.MethodPost, srv.URL+"/api/v1/substrate.reamde.dev/core/agent/"+url.PathEscape("~/ext/t3")+"/chat", bytes.NewReader(chatBody))
	chatReq.Header.Set("Authorization", "Bearer "+env.token)
	chatReq.Header.Set("Content-Type", "application/json")
	chatRespCh := make(chan *http.Response, 1)
	go func() {
		resp, err := http.DefaultClient.Do(chatReq) //nolint:bodyclose // closed by the receiver below
		if err != nil {
			return
		}
		chatRespCh <- resp
	}()

	var cmd bridge.StartCommand
	select {
	case cmd = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for OpStart over WebSocket")
	}

	// Push live delta + done over POST /api/v1/bridges/events (retry on 404 while OpStart patch commits).
	var evRec *httptest.ResponseRecorder
	deadline := time.Now().Add(2 * time.Second)
	for {
		evRec = env.do(t, http.MethodPost, "/api/v1/bridges/events", bt.Token, bridge.EventsPayload{
			ExternalSessionID: "ws-sess-1",
			RunID:             "run-1",
			Events: []bridge.LiveEvent{
				{Seq: 1, Kind: bridge.EventDelta, Text: "Hello from bridge"},
				{Seq: 2, Kind: bridge.EventDone, Status: "ok"},
			},
		})
		if evRec.Code != http.StatusNotFound || time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	wantStatus(t, evRec, http.StatusOK)

	// Confirm the streaming response received the thread event and delta/done.
	select {
	case resp := <-chatRespCh:
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("chat status = %d", resp.StatusCode)
		}
		sc := bufio.NewScanner(resp.Body)
		var sawThread, sawDelta, sawDone bool
		for sc.Scan() {
			var ev substrate.AgentEvent
			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue
			}
			switch ev.Kind {
			case substrate.AgentEventThread:
				sawThread = ev.Thread == cmd.SubstrateThreadID
			case substrate.AgentEventDelta:
				if strings.Contains(ev.Text, "Hello from bridge") {
					sawDelta = true
				}
			case substrate.AgentEventDone:
				sawDone = true
			}
		}
		if !sawThread || !sawDelta || !sawDone {
			t.Fatalf("stream events thread=%v delta=%v done=%v", sawThread, sawDelta, sawDone)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out reading chat stream")
	}

	// Sync settled transcript over POST /api/v1/bridges/sync.
	syncRec := env.do(t, http.MethodPost, "/api/v1/bridges/sync", bt.Token, bridge.SyncPayload{
		Threads: []bridge.SyncThread{{
			SubstrateThreadID: cmd.SubstrateThreadID,
			ExternalSessionID: "ws-sess-1",
			TargetExternalID:  "repo-1",
			Status:            "ok",
		}},
		Messages: []bridge.SyncMessage{{
			ExternalSessionID: "ws-sess-1",
			ExternalItemID:    "a-1",
			Role:              "assistant",
			Content:           "Hello from bridge",
		}},
	})
	wantStatus(t, syncRec, http.StatusOK)
	sr := decodeJSON[bridge.SyncResult](t, syncRec)
	if sr.Accepted != 2 {
		t.Fatalf("sync accepted = %d, want 2", sr.Accepted)
	}
}
