package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type fakeVoiceSession struct {
	ready  substrate.VoiceSessionReady
	events chan substrate.VoiceServerFrame

	mu       sync.Mutex
	audioIn  [][]byte
	controls []map[string]any
	closed   bool
}

func newFakeVoiceSession(agent, threadID string) *fakeVoiceSession {
	return &fakeVoiceSession{
		ready: substrate.VoiceSessionReady{
			SessionID:     "vsess-1",
			ThreadID:      threadID,
			Agent:         agent,
			Voice:         "Aoede",
			Codec:         "pcm16",
			SampleRateIn:  16000,
			SampleRateOut: 24000,
		},
		events: make(chan substrate.VoiceServerFrame, 16),
	}
}

func (f *fakeVoiceSession) Ready() substrate.VoiceSessionReady { return f.ready }
func (f *fakeVoiceSession) Events() <-chan substrate.VoiceServerFrame {
	return f.events
}

func (f *fakeVoiceSession) SendAudio(_ byte, payload []byte) error {
	f.mu.Lock()
	f.audioIn = append(f.audioIn, append([]byte(nil), payload...))
	f.mu.Unlock()
	// Echo one epoch-1 PCM16 packet back.
	f.events <- substrate.VoiceServerFrame{
		Binary:  true,
		Codec:   substrate.FrameKindPCM16,
		Epoch:   1,
		Payload: append([]byte(nil), payload...),
	}
	return nil
}

func (f *fakeVoiceSession) SendControl(msg map[string]any) error {
	f.mu.Lock()
	f.controls = append(f.controls, msg)
	f.mu.Unlock()
	if typ, _ := msg["type"].(string); typ == "barge_in" {
		b, _ := json.Marshal(map[string]any{"type": "turn.interrupted", "epoch": 2, "playedMs": msg["playedMs"]})
		f.events <- substrate.VoiceServerFrame{Binary: false, JSON: b}
	}
	return nil
}

func (f *fakeVoiceSession) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.events)
	}
	return nil
}

type voiceStubDataset struct {
	stubSignals
	caps    substrate.VoiceCapabilities
	session *fakeVoiceSession
	ctrlCh  chan substrate.VoiceControlEvent
}

func (v *voiceStubDataset) VoiceCapabilities(context.Context) (substrate.VoiceCapabilities, error) {
	return v.caps, nil
}

func (v *voiceStubDataset) OpenVoiceSession(_ context.Context, _ substrate.Actor, _ string, req substrate.VoiceSessionRequest) (substrate.VoiceSession, error) {
	v.session.ready.Proactive = true
	v.session.ready.ProactiveSpeech = req.ProactiveSpeech
	return v.session, nil
}

func (v *voiceStubDataset) SubscribeVoiceControl(context.Context, substrate.Actor, string) (<-chan substrate.VoiceControlEvent, func(), error) {
	return v.ctrlCh, func() {}, nil
}

func TestVoiceTicketsCapabilitiesAndWebSockets(t *testing.T) {
	t.Parallel()
	sess := newFakeVoiceSession("substrate.reamde.dev/assistant/moss", "thr-voice-1")
	ctrlCh := make(chan substrate.VoiceControlEvent, 4)
	ds := &voiceStubDataset{
		caps: substrate.VoiceCapabilities{
			Agents: []substrate.VoiceAgentCapability{
				{
					Agent:    "substrate.reamde.dev/assistant/moss",
					Name:     "moss",
					Provider: "gemini",
					Wire:     substrate.VoiceWireGeminiLive,
					Model:    "gemini-2.5-flash-native-audio-latest",
					Voice:    "Aoede",
					Mode:     "dualbrain",
					Source:   "owner",
					Ready:    true,
				},
			},
		},
		session: sess,
		ctrlCh:  ctrlCh,
	}
	env := newStubEnv(t, ds)
	srv := httptest.NewServer(env.h)
	defer srv.Close()

	// 1. GET /api/v1/voice
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/voice", nil)
	req.Header.Set("Authorization", "Bearer "+stubToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/voice: %v", err)
	}
	var caps substrate.VoiceCapabilities
	if err := json.NewDecoder(resp.Body).Decode(&caps); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	_ = resp.Body.Close()
	if len(caps.Agents) != 1 || caps.Agents[0].Agent != "substrate.reamde.dev/assistant/moss" {
		t.Fatalf("unexpected voice capabilities: %+v", caps)
	}

	// 2. Mint single-use ticket via POST /api/v1/voice/tickets
	tReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/voice/tickets", nil)
	tReq.Header.Set("Authorization", "Bearer "+stubToken)
	tResp, err := http.DefaultClient.Do(tReq)
	if err != nil {
		t.Fatalf("POST /api/v1/voice/tickets: %v", err)
	}
	var ticket substrate.VoiceTicket
	if err := json.NewDecoder(tResp.Body).Decode(&ticket); err != nil {
		t.Fatalf("decode ticket: %v", err)
	}
	_ = tResp.Body.Close()
	if ticket.Ticket == "" {
		t.Fatal("empty ticket returned")
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/substrate.reamde.dev/core/agent/moss/voice?ticket=" + ticket.Ticket
	originHdr := http.Header{"Origin": []string{"https://apps.example.com"}}
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, originHdr)
	if err != nil {
		var body []byte
		var status int
		if wsResp != nil {
			status = wsResp.StatusCode
			body, _ = io.ReadAll(wsResp.Body)
			_ = wsResp.Body.Close()
		}
		t.Fatalf("dial voice WS with ticket: %v (status=%d body=%s)", err, status, string(body))
	}
	defer func() { _ = conn.Close() }()

	// Reusing the same single-use ticket MUST be rejected before WS upgrade with 401.
	_, badResp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if badResp != nil && badResp.Body != nil {
		_ = badResp.Body.Close()
	}
	if err == nil {
		t.Fatal("expected reused ticket to fail handshake")
	}
	if badResp == nil || badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused ticket status = %v, want 401", badResp)
	}

	// 3. Send session.start -> expect session.ready
	if err := conn.WriteJSON(map[string]any{"type": "session.start", "codec": "pcm16", "proactiveSpeech": true}); err != nil {
		t.Fatalf("write session.start: %v", err)
	}
	_, readyRaw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read session.ready: %v", err)
	}
	var ready map[string]any
	if err := json.Unmarshal(readyRaw, &ready); err != nil || ready["type"] != "session.ready" || ready["proactiveSpeech"] != true || ready["proactive"] != true {
		t.Fatalf("unexpected ready frame: %s (%v)", string(readyRaw), err)
	}

	// 4. Send binary PCM16 frame -> expect echoed epoch-fenced binary frame
	inPCM := []byte{10, 20, 30, 40}
	if err := conn.WriteMessage(websocket.BinaryMessage, substrate.EncodeVoiceFrame(substrate.FrameKindPCM16, 1, inPCM)); err != nil {
		t.Fatalf("write binary audio: %v", err)
	}
	mt, echoRaw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read echoed binary audio: %v", err)
	}
	if mt != websocket.BinaryMessage {
		t.Fatalf("expected binary frame, got %d (%s)", mt, string(echoRaw))
	}
	codec, epoch, payload, err := substrate.DecodeVoiceFrame(echoRaw)
	if err != nil || codec != substrate.FrameKindPCM16 || epoch != 1 || string(payload) != string(inPCM) {
		t.Fatalf("decoded echoed frame = (%v, %d, %v, %v)", codec, epoch, payload, err)
	}

	// 5. Send barge_in control -> expect turn.interrupted epoch=2
	if err := conn.WriteJSON(map[string]any{"type": "barge_in", "playedMs": 240}); err != nil {
		t.Fatalf("write barge_in: %v", err)
	}
	_, intRaw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read turn.interrupted: %v", err)
	}
	var interrupted map[string]any
	if err := json.Unmarshal(intRaw, &interrupted); err != nil || interrupted["type"] != "turn.interrupted" || interrupted["epoch"] != float64(2) {
		t.Fatalf("unexpected interrupted frame: %s", string(intRaw))
	}

	// A server goodbye drains the final message, then closes the socket
	// even when the microphone is silent and the client sends nothing.
	sess.events <- substrate.VoiceServerFrame{JSON: []byte(`{"type":"session.ended"}`)}
	_ = sess.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, raw, err := conn.ReadMessage(); err != nil || string(raw) != `{"type":"session.ended"}` {
		t.Fatalf("missing goodbye: %s, %v", raw, err)
	}
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("server did not close voice socket normally: %v", err)
	}

	// 6. Idle /api/v1/voice/control with Bearer auth -> receives control event.
	ctrlURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/voice/control"
	hdr := http.Header{"Authorization": []string{"Bearer " + stubToken}}
	cConn, cResp, err := websocket.DefaultDialer.Dial(ctrlURL, hdr)
	if cResp != nil && cResp.Body != nil {
		_ = cResp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial /voice/control: %v", err)
	}
	defer func() { _ = cConn.Close() }()

	ctrlCh <- substrate.VoiceControlEvent{
		Type:     "approval.pending",
		Kind:     vocabulary.KindLLMApproval,
		ID:       "appr-99",
		ThreadID: "thr-voice-1",
		Summary:  "Send email?",
		At:       time.Now().UTC(),
	}
	_, evRaw, err := cConn.ReadMessage()
	if err != nil {
		t.Fatalf("read control event: %v", err)
	}
	var gotEv substrate.VoiceControlEvent
	if err := json.Unmarshal(evRaw, &gotEv); err != nil || gotEv.ID != "appr-99" || gotEv.Type != "approval.pending" {
		t.Fatalf("unexpected control event: %s (%v)", string(evRaw), err)
	}
}
