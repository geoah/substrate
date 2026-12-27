package live

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

func TestSonioxOmnioRoundTripAndResumeReconnect(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var mu sync.Mutex
	var connCount int
	var seenHeaders []http.Header
	var seenURLs []string
	var seenInits []map[string]any
	var seenBinary [][]byte
	var seenTexts []map[string]any
	var seenEvents []map[string]any
	var seenToolResults []map[string]any
	var seenPositions []map[string]any
	var seenStopAgentOutputs int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()

		mu.Lock()
		connCount++
		num := connCount
		seenHeaders = append(seenHeaders, r.Header.Clone())
		seenURLs = append(seenURLs, r.URL.String())
		mu.Unlock()

		var initMsg map[string]any
		if err := c.ReadJSON(&initMsg); err != nil {
			return
		}
		mu.Lock()
		seenInits = append(seenInits, initMsg)
		mu.Unlock()

		interactionID := "int-" + string(rune('0'+num))
		_ = c.WriteJSON(map[string]any{
			"type":               "interaction_ready",
			"interaction_id":     interactionID,
			"input_format":       "pcm_s16le",
			"input_sample_rate":  16000,
			"input_num_channels": 1,
			"output_format":      "pcm_s16le",
			"output_sample_rate": 24000,
		})

		if num == 2 {
			_ = c.WriteJSON(map[string]any{"type": "agent_output_start", "output_index": 0})
			_ = c.WriteJSON(map[string]any{"type": "agent_output_text", "output_index": 0, "text": "Resumed!"})
			_ = c.WriteJSON(map[string]any{"type": "agent_output_text_end", "output_index": 0, "text": "Resumed!"})
			_ = c.WriteJSON(map[string]any{"type": "agent_output_end", "output_index": 0})
			for {
				if _, _, err := c.ReadMessage(); err != nil {
					return
				}
			}
		}

		for {
			mt, raw, err := c.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.BinaryMessage {
				mu.Lock()
				seenBinary = append(seenBinary, append([]byte(nil), raw...))
				firstAudio := len(seenBinary) == 1
				mu.Unlock()
				if firstAudio {
					// Emit live hearing, typed user_input echo (should be ignored), spoken user_input, output + audio + tool_call.
					_ = c.WriteJSON(map[string]any{"type": "user_hearing", "final": "Check", "nonfinal": " tasks"})
					_ = c.WriteJSON(map[string]any{"type": "user_input", "text": "And tomorrow?", "typed": true})
					_ = c.WriteJSON(map[string]any{"type": "user_input", "text": "Check my tasks", "typed": false})
					_ = c.WriteJSON(map[string]any{"type": "agent_output_start", "output_index": 1})
					_ = c.WriteJSON(map[string]any{"type": "agent_output_text", "output_index": 1, "text": "Check"})
					_ = c.WriteJSON(map[string]any{"type": "agent_output_text_end", "output_index": 1, "text": "Checking."})
					_ = c.WriteJSON(map[string]any{
						"type":         "agent_output_audio",
						"output_index": 1,
						"audio":        base64.StdEncoding.EncodeToString(make([]byte, 4800)), // 100ms at 24kHz PCM16
						"timestamps":   nil,
					})
					_ = c.WriteJSON(map[string]any{"type": "agent_output_end", "output_index": 1})
					_ = c.WriteJSON(map[string]any{
						"type":      "tool_call",
						"call_id":   "call-1",
						"name":      "ask_moss",
						"arguments": `{"task":"list tasks"}`,
					})
				}
				continue
			}

			var msg map[string]any
			if err := json.Unmarshal(raw, &msg); err != nil {
				continue
			}
			typ, _ := msg["type"].(string)
			switch typ {
			case "user_text":
				mu.Lock()
				seenTexts = append(seenTexts, msg)
				mu.Unlock()
			case "event":
				mu.Lock()
				seenEvents = append(seenEvents, msg)
				mu.Unlock()
			case "position":
				mu.Lock()
				seenPositions = append(seenPositions, msg)
				mu.Unlock()
			case "tool_result":
				mu.Lock()
				seenToolResults = append(seenToolResults, msg)
				mu.Unlock()
				_ = c.WriteJSON(map[string]any{"type": "tool_cancel", "call_id": "call-2"})
				_ = c.WriteJSON(map[string]any{"type": "agent_output_start", "output_index": 2})
				_ = c.WriteJSON(map[string]any{"type": "agent_output_text", "output_index": 2, "text": "Working on it."})
				_ = c.WriteJSON(map[string]any{
					"type":         "agent_output_audio",
					"output_index": 2,
					"audio":        base64.StdEncoding.EncodeToString(make([]byte, 24000)),
					"timestamps":   nil,
				})
			case "stop_agent_output":
				mu.Lock()
				seenStopAgentOutputs++
				mu.Unlock()
				_ = c.WriteJSON(map[string]any{"type": "agent_output_cancel", "output_index": 2, "cause": "app"})
				_ = c.WriteJSON(map[string]any{"type": "agent_output_heard", "output_index": 2, "text": "Working"})
				_ = c.WriteJSON(map[string]any{"type": "interaction_ended", "reason": "max_duration", "message": nil})
			case "stop":
				_ = c.WriteJSON(map[string]any{"type": "interaction_ended", "reason": "client_stop", "message": nil})
				return
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cfg := Config{
		Wire:              WireSonioxOmnio,
		BaseURL:           wsURL,
		APIKey:            "soniox-secret-key",
		Model:             "omnio-v1",
		Voice:             "Emma",
		SystemPrompt:      "Be concise.",
		Timezone:          "Europe/London",
		MaxDuration:       30 * time.Minute,
		ClientReferenceID: "sess-123",
		History: []HistoryTurn{
			{Role: "user", Text: "Hi"},
			{Role: "assistant", Text: "Hello!"},
		},
		Tools: []ToolDecl{
			{
				Name:        "ask_moss",
				Description: "Delegate deep work",
				NonBlocking: true,
				Parameters:  map[string]any{"type": "object"},
			},
			{
				Name:        "snx_forbidden",
				Description: "Should be skipped",
			},
		},
		Dialer: websocket.DefaultDialer,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sess, err := NewReconnectable(ctx, cfg, Dial)
	if err != nil {
		t.Fatalf("NewReconnectable: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.SendText(ctx, "And tomorrow?", true); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	if err := sess.SendSystemEvent(ctx, "[System update: job finished]", false); err != nil {
		t.Fatalf("SendSystemEvent: %v", err)
	}
	if err := sess.SendAudio(ctx, make([]byte, 640)); err != nil {
		t.Fatalf("SendAudio: %v", err)
	}

	var gotHearing, gotUserFinal, gotAudio, gotTool, gotCancel, gotTurnEndAfterCancel, gotResumed bool
	var stoppedOut2 bool
	for !(gotHearing && gotUserFinal && gotAudio && gotTool && gotCancel && gotTurnEndAfterCancel && gotResumed) {
		select {
		case ev, ok := <-sess.Events():
			if !ok {
				t.Fatalf("events closed early (hearing=%v final=%v audio=%v tool=%v cancel=%v turnEndAfterCancel=%v resumed=%v)",
					gotHearing, gotUserFinal, gotAudio, gotTool, gotCancel, gotTurnEndAfterCancel, gotResumed)
			}
			switch ev.Kind {
			case EventInputTranscript:
				if !ev.Final && ev.Replace && ev.Text == "Check tasks" {
					gotHearing = true
				} else if ev.Final && ev.Replace && ev.Text == "Check my tasks" {
					gotUserFinal = true
				} else if ev.Text == "And tomorrow?" {
					t.Fatalf("typed user_input echo must not emit EventInputTranscript: %+v", ev)
				}
			case EventAudioOut:
				gotAudio = true
				if gotTool && !stoppedOut2 {
					stoppedOut2 = true
					if err := sess.StopAgentOutput(ctx, 180); err != nil {
						t.Fatalf("StopAgentOutput: %v", err)
					}
				}
			case EventToolCall:
				gotTool = true
				if ev.Calls[0].Args["task"] != "list tasks" {
					t.Fatalf("unexpected tool args: %+v", ev.Calls[0].Args)
				}
				if err := sess.SendToolResponse(ctx, ToolResponse{
					CallID: ev.Calls[0].ID,
					Name:   ev.Calls[0].Name,
					Output: map[string]any{"status": "started"},
				}); err != nil {
					t.Fatalf("SendToolResponse: %v", err)
				}
			case EventToolCallCancel:
				gotCancel = len(ev.CancelIDs) == 1 && ev.CancelIDs[0] == "call-2"
			case EventTurnComplete:
				if ev.GenerationComplete && !gotTool {
					if err := sess.ReportPlaybackPosition(ctx, 100, false); err != nil {
						t.Fatalf("ReportPlaybackPosition: %v", err)
					}
				}
				if !ev.GenerationComplete {
					gotTurnEndAfterCancel = true
				}
			case EventOutputTranscript:
				if ev.Text == "Resumed!" {
					gotResumed = true
				}
			}
		case <-ctx.Done():
			t.Fatalf("timeout waiting for events (hearing=%v final=%v audio=%v tool=%v cancel=%v turnEndAfterCancel=%v resumed=%v)",
				gotHearing, gotUserFinal, gotAudio, gotTool, gotCancel, gotTurnEndAfterCancel, gotResumed)
		}
	}

	// The second connection can resume before the first one's handler has read
	// the position it was sent, so wait for that one.
	canceledPosition := func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, p := range seenPositions {
			if p["output_index"] == float64(2) && p["done"] == true && p["played_s"] == 0.18 {
				return true
			}
		}
		return false
	}
	gotCanceledPosition := canceledPosition()
	for !gotCanceledPosition && ctx.Err() == nil {
		time.Sleep(5 * time.Millisecond)
		gotCanceledPosition = canceledPosition()
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenURLs) < 2 {
		t.Fatalf("expected reconnect to open 2 connections, got %d", len(seenURLs))
	}
	if strings.Contains(seenURLs[0], "soniox-secret-key") {
		t.Fatalf("API key leaked into URL: %s", seenURLs[0])
	}
	if seenHeaders[0].Get("Authorization") != "Bearer soniox-secret-key" {
		t.Fatalf("missing Authorization header: %v", seenHeaders[0])
	}
	init1 := seenInits[0]
	if init1["type"] != "create" || init1["model"] != "omnio-v1" || init1["voice"] != "Emma" {
		t.Fatalf("unexpected create payload: %v", init1)
	}
	if init1["typing_enabled"] != true || init1["system_events_enabled"] != true {
		t.Fatalf("expected typing_enabled and system_events_enabled: %v", init1)
	}
	if init1["timezone"] != "Europe/London" || init1["client_reference_id"] != "sess-123" {
		t.Fatalf("unexpected metadata in create: %v", init1)
	}
	toolsJSON, _ := json.Marshal(init1["tools"])
	if strings.Contains(string(toolsJSON), "snx_forbidden") || !strings.Contains(string(toolsJSON), `"timeout_seconds":300`) {
		t.Fatalf("unexpected tools payload: %s", toolsJSON)
	}
	init2 := seenInits[1]
	if init2["type"] != "resume" || init2["interaction_id"] != "int-1" {
		t.Fatalf("unexpected resume payload: %v", init2)
	}
	if len(seenTexts) == 0 || seenTexts[0]["text"] != "And tomorrow?" {
		t.Fatalf("missing user_text: %v", seenTexts)
	}
	if len(seenEvents) == 0 || seenEvents[0]["source"] != "system" {
		t.Fatalf("missing system event: %v", seenEvents)
	}
	if len(seenToolResults) == 0 || seenToolResults[0]["call_id"] != "call-1" {
		t.Fatalf("missing tool_result: %v", seenToolResults)
	}
	if seenStopAgentOutputs == 0 {
		t.Fatal("expected stop_agent_output frame")
	}
	if !gotCanceledPosition {
		t.Fatalf("expected position done=true played_s=0.18 for canceled output 2, got %v", seenPositions)
	}
}

func TestSonioxAuthErrorScrubsKeyAndTruncatesInstructions(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		var initMsg map[string]any
		_ = c.ReadJSON(&initMsg)
		_ = c.WriteJSON(map[string]any{
			"type":          "error",
			"error_code":    401,
			"error_type":    "unauthenticated",
			"error_message": "Invalid key secret-token-xyz",
		})
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cfg := Config{
		Wire:         WireSonioxOmnio,
		BaseURL:      wsURL,
		APIKey:       "secret-token-xyz",
		SystemPrompt: "HEAD_KEEP " + strings.Repeat("x", 35000) + " TAIL_KEEP",
		Tools: []ToolDecl{{
			Name:        "query",
			Description: "Look up records",
			Parameters:  map[string]any{"type": "object"},
		}},
		Dialer: websocket.DefaultDialer,
	}

	s := &sonioxSession{cfg: cfg, inputRate: 16000, outputRate: 24000}
	create := s.buildCreateMessage()
	instr, _ := create["instructions"].(string)
	toolsRaw, _ := json.Marshal(create["tools"])
	if utf8.RuneCountInString(instr)+utf8.RuneCount(toolsRaw) > 32000 {
		t.Fatalf("instructions + tools exceeded 32000 chars: instr=%d tools=%d",
			utf8.RuneCountInString(instr), utf8.RuneCount(toolsRaw))
	}
	if !strings.HasPrefix(instr, "HEAD_KEEP") || !strings.HasSuffix(instr, "TAIL_KEEP") {
		t.Fatalf("expected head and tail preserved in truncated instructions")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := Dial(ctx, cfg)
	if err == nil {
		t.Fatal("expected auth error")
	}
	if strings.Contains(err.Error(), "secret-token-xyz") {
		t.Fatalf("error leaked API key: %v", err)
	}
	if !strings.Contains(err.Error(), "unauthenticated") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSonioxAudioChunkingAndErrorToolResult(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var mu sync.Mutex
	var chunkSizes []int
	var gotToolErr map[string]any
	done := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		var initMsg map[string]any
		_ = c.ReadJSON(&initMsg)
		_ = c.WriteJSON(map[string]any{
			"type":               "interaction_ready",
			"interaction_id":     "int-chunk",
			"input_format":       "pcm_s16le",
			"input_sample_rate":  16000,
			"input_num_channels": 1,
			"output_format":      "pcm_s16le",
			"output_sample_rate": 24000,
		})
		for {
			mt, raw, err := c.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.BinaryMessage {
				mu.Lock()
				chunkSizes = append(chunkSizes, len(raw))
				mu.Unlock()
				continue
			}
			var msg map[string]any
			if json.Unmarshal(raw, &msg) == nil && msg["type"] == "tool_result" {
				mu.Lock()
				gotToolErr = msg
				mu.Unlock()
				close(done)
				return
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sess, err := Dial(ctx, Config{
		Wire:    WireSonioxOmnio,
		BaseURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
		APIKey:  "k",
		Dialer:  websocket.DefaultDialer,
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.SendAudio(ctx, make([]byte, sonioxMaxAudioChunkBytes+1024)); err != nil {
		t.Fatalf("SendAudio: %v", err)
	}
	if err := sess.SendToolResponse(ctx, ToolResponse{
		CallID: "c-err",
		Name:   "query",
		Output: map[string]any{"error": "boom"},
	}); err != nil {
		t.Fatalf("SendToolResponse: %v", err)
	}
	<-done

	mu.Lock()
	defer mu.Unlock()
	if len(chunkSizes) < 2 || chunkSizes[0] != sonioxMaxAudioChunkBytes || chunkSizes[1] != 1024 {
		t.Fatalf("unexpected chunk sizes: %v", chunkSizes)
	}
	if gotToolErr["error"] != "boom" || gotToolErr["result"] != nil {
		t.Fatalf("expected error-only tool_result, got %v", gotToolErr)
	}
}

func TestSonioxEmptyUserHearingSuppression(t *testing.T) {
	newSession := func() *sonioxSession {
		return &sonioxSession{
			events:      make(chan Event, 16),
			done:        make(chan struct{}),
			canceledIDs: map[int]bool{},
		}
	}
	drain := func(s *sonioxSession) []Event {
		var out []Event
		for {
			select {
			case ev := <-s.events:
				out = append(out, ev)
			default:
				return out
			}
		}
	}

	t.Run("trailing empty user_hearing after user_input is suppressed", func(t *testing.T) {
		s := newSession()
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing", Nonfinal: "Hey"})
		s.dispatchInbound(&sonioxInbound{Type: "user_input", Text: "Hey", Typed: false})
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing", Final: "", Nonfinal: ""})

		got := drain(s)
		if len(got) != 2 {
			t.Fatalf("expected 2 events, got %d: %+v", len(got), got)
		}
		if got[0].Kind != EventInputTranscript || got[0].Text != "Hey" || got[0].Final || !got[0].Replace {
			t.Fatalf("unexpected first event: %+v", got[0])
		}
		if got[1].Kind != EventInputTranscript || got[1].Text != "Hey" || !got[1].Final || !got[1].Replace {
			t.Fatalf("unexpected second event: %+v", got[1])
		}
	})

	t.Run("a typed message clears its own echo", func(t *testing.T) {
		s := newSession()
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing", Final: "nice"})
		s.dispatchInbound(&sonioxInbound{Type: "user_input", Text: "nice", Typed: true})
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing"})

		got := drain(s)
		if len(got) != 2 {
			t.Fatalf("expected 2 events, got %d: %+v", len(got), got)
		}
		if got[1].Kind != EventInputTranscript || got[1].Text != "" || got[1].Final || !got[1].Replace {
			t.Fatalf("the echo stays open: %+v", got[1])
		}
	})

	t.Run("idle empty user_hearing emits nothing", func(t *testing.T) {
		s := newSession()
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing"})
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing"})
		if got := drain(s); len(got) != 0 {
			t.Fatalf("expected no events, got %+v", got)
		}
	})

	t.Run("retracted false start emits one empty clear and drops repeats", func(t *testing.T) {
		s := newSession()
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing", Nonfinal: "uh"})
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing"})
		s.dispatchInbound(&sonioxInbound{Type: "user_hearing"})

		got := drain(s)
		if len(got) != 2 {
			t.Fatalf("expected 2 events, got %d: %+v", len(got), got)
		}
		if got[0].Text != "uh" || got[0].Final || !got[0].Replace {
			t.Fatalf("unexpected first event: %+v", got[0])
		}
		if got[1].Kind != EventInputTranscript || got[1].Text != "" || got[1].Final || !got[1].Replace {
			t.Fatalf("unexpected second event: %+v", got[1])
		}
	})
}
