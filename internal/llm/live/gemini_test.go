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

	"github.com/gorilla/websocket"
)

func TestGeminiLiveRoundTripAndGoAwayReconnect(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var mu sync.Mutex
	var connCount int
	var seenHeaders []http.Header
	var seenURLs []string
	var seenSetups []map[string]any
	var seenToolResponses []map[string]any
	var history map[string]any
	var typed string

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

		// Read setup frame.
		var setupMsg map[string]any
		if err := c.ReadJSON(&setupMsg); err != nil {
			return
		}
		mu.Lock()
		seenSetups = append(seenSetups, setupMsg)
		mu.Unlock()

		_ = c.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		_ = c.WriteJSON(map[string]any{
			"sessionResumptionUpdate": map[string]any{
				"newHandle": "handle-" + string(rune('0'+num)),
				"resumable": true,
			},
		})

		if num == 2 {
			// On reconnected session, greet to prove continuity.
			_ = c.WriteJSON(map[string]any{
				"serverContent": map[string]any{
					"outputTranscription": map[string]any{"text": "Resumed!", "finished": true},
					"turnComplete":        true,
				},
			})
			for {
				if _, _, err := c.ReadMessage(); err != nil {
					return
				}
			}
		}

		// Connection 1 script: read incoming audio, emit tool call + audio + usage + goAway.
		for {
			var msg map[string]any
			if err := c.ReadJSON(&msg); err != nil {
				return
			}
			if content, ok := msg["clientContent"].(map[string]any); ok {
				mu.Lock()
				history = content
				mu.Unlock()
			}
			if input, isRT := msg["realtimeInput"].(map[string]any); isRT {
				if text, ok := input["text"].(string); ok {
					mu.Lock()
					typed = text
					mu.Unlock()
					continue
				}
				_ = c.WriteJSON(map[string]any{
					"serverContent": map[string]any{
						"inputTranscription": map[string]any{"text": "Check my tasks", "finished": true},
						"modelTurn": map[string]any{
							"parts": []map[string]any{{
								"inlineData": map[string]any{
									"mimeType": "audio/pcm;rate=24000",
									"data":     base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4}),
								},
							}},
						},
						"outputTranscription": map[string]any{"text": "Checking.", "finished": true},
					},
					"toolCall": map[string]any{
						"functionCalls": []map[string]any{{
							"id":   "call-1",
							"name": "ask_moss",
							"args": map[string]any{"request": "list tasks"},
						}},
					},
					"usageMetadata": map[string]any{
						"promptTokenCount":      120,
						"responseTokenCount":    80,
						"totalTokenCount":       200,
						"promptTokensDetails":   []map[string]any{{"modality": "AUDIO", "tokenCount": 100}},
						"responseTokensDetails": []map[string]any{{"modality": "AUDIO", "tokenCount": 70}},
					},
				})
				continue
			}
			if tr, isTR := msg["toolResponse"].(map[string]any); isTR {
				mu.Lock()
				seenToolResponses = append(seenToolResponses, tr)
				mu.Unlock()
				_ = c.WriteJSON(map[string]any{
					"toolCallCancellation": map[string]any{"ids": []string{"call-2"}},
				})
				_ = c.WriteJSON(map[string]any{
					"goAway": map[string]any{"timeLeft": "30s"},
				})
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cfg := Config{
		Wire:         WireGeminiLive,
		BaseURL:      wsURL,
		APIKey:       "test-secret-key",
		Model:        "gemini-4-live",
		Voice:        "Aoede",
		SystemPrompt: "Be concise.",
		History:      []HistoryTurn{{Role: "assistant", Text: "Last answer"}},
		Tools: []ToolDecl{{
			Name:        "ask_moss",
			Description: "Delegate deep work to Moss",
			NonBlocking: true,
			Parameters:  map[string]any{"type": "object"},
		}},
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
	if err := sess.SendAudio(ctx, make([]byte, 640)); err != nil {
		t.Fatalf("SendAudio: %v", err)
	}

	var gotAudio, gotTool, gotCancel, gotResumed, gotUsage bool
	for !(gotAudio && gotTool && gotCancel && gotResumed && gotUsage) {
		select {
		case ev, ok := <-sess.Events():
			if !ok {
				t.Fatalf("events closed early (audio=%v tool=%v cancel=%v resumed=%v usage=%v)",
					gotAudio, gotTool, gotCancel, gotResumed, gotUsage)
			}
			switch ev.Kind {
			case EventAudioOut:
				gotAudio = true
			case EventToolCall:
				gotTool = true
				if err := sess.SendToolResponse(ctx, ToolResponse{
					CallID:     ev.Calls[0].ID,
					Name:       ev.Calls[0].Name,
					Output:     map[string]any{"status": "started"},
					Scheduling: ScheduleWhenIdle,
				}); err != nil {
					t.Fatalf("SendToolResponse: %v", err)
				}
			case EventToolCallCancel:
				gotCancel = len(ev.CancelIDs) == 1 && ev.CancelIDs[0] == "call-2"
			case EventUsage:
				if ev.Usage.InputAudioTokens == 100 && ev.Usage.OutputAudioTokens == 70 {
					gotUsage = true
				}
			case EventOutputTranscript:
				if ev.Text == "Resumed!" {
					gotResumed = true
				}
			}
		case <-ctx.Done():
			t.Fatalf("timeout waiting for events (audio=%v tool=%v cancel=%v resumed=%v usage=%v)",
				gotAudio, gotTool, gotCancel, gotResumed, gotUsage)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenURLs) < 2 {
		t.Fatalf("expected reconnect to open 2 connections, got %d", len(seenURLs))
	}
	if strings.Contains(seenURLs[0], "test-secret-key") {
		t.Fatalf("API key leaked into URL: %s", seenURLs[0])
	}
	if seenHeaders[0].Get("x-goog-api-key") != "test-secret-key" {
		t.Fatalf("missing x-goog-api-key header")
	}
	setupBytes, _ := json.Marshal(seenSetups[0])
	if !strings.Contains(string(setupBytes), `"NON_BLOCKING"`) {
		t.Fatalf("setup missing NON_BLOCKING behavior: %s", setupBytes)
	}
	setup2Bytes, _ := json.Marshal(seenSetups[1])
	if !strings.Contains(string(setupBytes), `"initialHistoryInClientContent":true`) || history["turnComplete"] != true {
		t.Fatalf("initial history did not close before audio: %s, %v", setupBytes, history)
	}
	if typed != "And tomorrow?" {
		t.Fatalf("missing live text after history, got %q", typed)
	}
	if strings.Contains(string(setup2Bytes), "historyConfig") {
		t.Fatal("a resumed connection must not wait for another history frame")
	}
	if !strings.Contains(string(setup2Bytes), `"handle-1"`) {
		t.Fatalf("reconnect setup missing resume handle-1: %s", setup2Bytes)
	}
	trBytes, _ := json.Marshal(seenToolResponses[0])
	if !strings.Contains(string(trBytes), `"WHEN_IDLE"`) {
		t.Fatalf("toolResponse missing WHEN_IDLE scheduling: %s", trBytes)
	}
}

func TestNormalizeGeminiModel(t *testing.T) {
	cases := map[string]string{
		"":                                      "models/gemini-4-live",
		"gemini-2.5-flash-native-audio-preview": "models/gemini-2.5-flash-native-audio-latest",
		"models/gemini-2.5-flash-native-audio-preview": "models/gemini-2.5-flash-native-audio-latest",
		"gemini-2.5-flash-native-audio-latest":         "models/gemini-2.5-flash-native-audio-latest",
		"models/gemini-3.1-flash-live-preview":         "models/gemini-3.1-flash-live-preview",
	}
	for in, want := range cases {
		if got := normalizeGeminiModel(in); got != want {
			t.Errorf("normalizeGeminiModel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGeminiTranscriptAndPlaybackBoundaries(t *testing.T) {
	s := &geminiSession{events: make(chan Event, 8)}
	for _, raw := range []string{
		`{"serverContent":{"inputTranscription":{"finished":true},"generationComplete":true}}`,
		`{"serverContent":{"modelTurn":{"parts":[{"inlineData":{"mimeType":"audio/pcm","data":"AQI="}}]},"outputTranscription":{"text":"end","finished":true},"turnComplete":true}}`,
	} {
		var env geminiInbound
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			t.Fatal(err)
		}
		s.dispatchInbound(&env)
	}
	close(s.events)
	for _, want := range []EventKind{EventInputTranscript, EventAudioOut, EventOutputTranscript, EventTurnComplete} {
		ev := <-s.events
		if ev.Kind != want || (want == EventInputTranscript && !ev.Final) {
			t.Fatalf("got %+v, want %v", ev, want)
		}
	}
	if ev, ok := <-s.events; ok {
		t.Fatalf("extra event: %+v", ev)
	}
}

func TestGeminiHistoryNeverLeavesAnEmptyHandshake(t *testing.T) {
	for _, cfg := range []Config{
		{},
		{History: []HistoryTurn{{Text: "  "}}},
		{ResumeHandle: "resume", History: []HistoryTurn{{Text: "old turn"}}},
	} {
		if turns := geminiHistory(cfg); len(turns) != 0 {
			t.Fatalf("unexpected history: %v", turns)
		}
	}
}
