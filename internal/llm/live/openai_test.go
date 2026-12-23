package live

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// fakeOpenAILive is a Live sessions endpoint: it answers session.start with
// session.started, records every client message but silent audio, which it
// reports apart, and lets the test push server events.
type fakeOpenAILive struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	auth    string
	start   map[string]any
	got     []map[string]any
	gotCh   chan map[string]any
	silence chan int
	conn    *websocket.Conn
	ready   chan struct{}
	refuse  bool
	onClose map[string]any
}

func newFakeOpenAILive(t *testing.T) *fakeOpenAILive {
	f := &fakeOpenAILive{t: t, gotCh: make(chan map[string]any, 64), silence: make(chan int, 1), ready: make(chan struct{})}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		var start map[string]any
		if err := c.ReadJSON(&start); err != nil {
			return
		}
		f.mu.Lock()
		f.auth = r.Header.Get("Authorization")
		f.start = start
		f.conn = c
		refuse := f.refuse
		f.mu.Unlock()
		if refuse {
			_ = c.WriteJSON(map[string]any{"type": "error", "error": map[string]any{
				"type": "invalid_request_error", "code": "unknown_parameter", "message": "Unknown parameter: 'session.voice'.",
			}})
			return
		}
		_ = c.WriteJSON(map[string]any{"type": "session.started", "session": map[string]any{"id": "live_1", "status": "active"}})
		close(f.ready)
		for {
			var msg map[string]any
			if err := c.ReadJSON(&msg); err != nil {
				return
			}
			// The silence that keeps the clock running is no message of a test's.
			if audio, ok := msg["audio"].(string); ok {
				if pcm, _ := base64.StdEncoding.DecodeString(audio); pcmPeak(pcm) == 0 {
					select {
					case f.silence <- len(pcm):
					default:
					}
					continue
				}
			}
			f.mu.Lock()
			f.got = append(f.got, msg)
			f.mu.Unlock()
			if msg["type"] == "session.close" {
				closed := map[string]any{"type": "session.closed", "reason": "close_requested"}
				for k, v := range f.onClose {
					closed[k] = v
				}
				f.send(closed)
			}
			f.gotCh <- msg
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOpenAILive) url() string { return "ws" + strings.TrimPrefix(f.srv.URL, "http") }

func (f *fakeOpenAILive) send(v map[string]any) {
	<-f.ready
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.conn.WriteJSON(v); err != nil {
		f.t.Errorf("fake openai live: write: %v", err)
	}
}

func (f *fakeOpenAILive) next(t *testing.T, typ string) map[string]any {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case msg := <-f.gotCh:
			if msg["type"] == typ {
				return msg
			}
		case <-timeout:
			t.Fatalf("no %s from the client", typ)
			return nil
		}
	}
}

func nextEvent(t *testing.T, s Session, kind EventKind) Event {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-s.Events():
			if !ok {
				t.Fatalf("events closed before kind %d", kind)
			}
			if ev.Kind == kind {
				return ev
			}
		case <-timeout:
			t.Fatalf("no event of kind %d", kind)
		}
	}
}

func tone(samples int) []byte {
	pcm := make([]byte, samples*2)
	for i := range samples {
		v := int16(4000)
		if i%2 == 1 {
			v = -4000
		}
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	return pcm
}

func shortTurnGap(t *testing.T) {
	prev := openAILiveTurnGap
	openAILiveTurnGap = 80 * time.Millisecond
	t.Cleanup(func() { openAILiveTurnGap = prev })
}

func TestOpenAILiveStartsTheSessionItWasConfiguredFor(t *testing.T) {
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{
		Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer, APIKey: "sk-test", Model: "gpt-live-1.1", Voice: "Cedar",
		SystemPrompt: "Be brief.", InputSampleRate: 16000, OutputSampleRate: 24000,
		Tools: []ToolDecl{{Name: "ask_moss"}, {Name: "query"}},
		History: []HistoryTurn{
			{Role: "user", Text: "Hi"}, {Role: "model", Text: "Hello there."}, {Role: "user", Text: "  "},
		},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = s.Close() }()

	f.mu.Lock()
	auth, start := f.auth, f.start
	f.mu.Unlock()
	if auth != "Bearer sk-test" {
		t.Errorf("Authorization = %q", auth)
	}
	if start["type"] != "session.start" {
		t.Fatalf("first message %v", start["type"])
	}
	sess := start["session"].(map[string]any)
	if sess["model"] != "gpt-live-1.1" || sess["instructions"] != "Be brief." {
		t.Errorf("session = %v", sess)
	}
	audio := sess["audio"].(map[string]any)
	if format := audio["format"].(map[string]any); format["type"] != "audio/pcm" || format["rate"] != float64(24000) {
		t.Errorf("format = %v", format)
	}
	if voice := audio["output"].(map[string]any)["voice"]; voice != "cedar" {
		t.Errorf("voice = %v", voice)
	}
	if d := sess["delegation"].(map[string]any); d["type"] != "client" {
		t.Errorf("delegation = %v", d)
	}
	input := sess["input"].([]any)
	if len(input) != 2 {
		t.Fatalf("input = %v", input)
	}
	first, second := input[0].(map[string]any), input[1].(map[string]any)
	if first["role"] != "user" || second["role"] != "assistant" {
		t.Errorf("roles = %v, %v", first["role"], second["role"])
	}
	if part := second["content"].([]any)[0].(map[string]any); part["type"] != "output_text" || part["text"] != "Hello there." {
		t.Errorf("assistant part = %v", part)
	}
	nextEvent(t, s, EventReady)

	// 16 kHz from the device goes up at the session's 24 kHz.
	if err := s.SendAudio(context.Background(), tone(160)); err != nil {
		t.Fatal(err)
	}
	up := f.next(t, "session.input_audio.append")
	raw, err := base64.StdEncoding.DecodeString(up["audio"].(string))
	if err != nil || len(raw) != 480 {
		t.Errorf("appended %d bytes (%v), want 480", len(raw), err)
	}
}

func TestOpenAILiveDelegationRunsTheDelegateToolAndSpeaksItsResult(t *testing.T) {
	shortTurnGap(t)
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{
		Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer, Tools: []ToolDecl{{Name: "ask_moss"}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = s.Close() }()

	f.send(map[string]any{"type": "session.input_transcript.delta", "delta": "What's on "})
	f.send(map[string]any{"type": "session.input_transcript.delta", "delta": "my list?"})
	if ev := nextEvent(t, s, EventInputTranscript); ev.Text != "What's on " || ev.Final {
		t.Errorf("first transcript = %+v", ev)
	}
	f.send(map[string]any{"type": "session.delegation.created", "delegation": map[string]any{"id": "del_1", "type": "delegation", "target": "client"}})
	call := nextEvent(t, s, EventToolCall).Calls[0]
	if call.ID != "del_1" || call.Name != "ask_moss" || call.Args["task"] != "What's on my list?" {
		t.Fatalf("call = %+v", call)
	}

	if err := s.SendToolResponse(context.Background(), ToolResponse{
		CallID: "del_1", Name: "ask_moss", Scheduling: ScheduleWhenIdle,
		Output: map[string]any{"reply": "Three tasks: milk, rent, call mum.", "status": "ok"},
	}); err != nil {
		t.Fatal(err)
	}
	said := f.next(t, "session.commentary.append")
	if said["delegation_id"] != "del_1" || said["content"] != "Three tasks: milk, rent, call mum." {
		t.Errorf("commentary = %v", said)
	}

	// Typed words are part of the task as spoken ones are.
	if err := s.SendText(context.Background(), "Add milk", true); err != nil {
		t.Fatal(err)
	}
	f.send(map[string]any{"type": "session.delegation.created", "delegation": map[string]any{"id": "del_typed", "target": "client"}})
	if call := nextEvent(t, s, EventToolCall).Calls[0]; call.Args["task"] != "Add milk" {
		t.Errorf("typed task = %v", call.Args["task"])
	}

	// A failed handoff is said as a failure.
	f.send(map[string]any{"type": "session.delegation.created", "delegation": map[string]any{"id": "del_2", "target": "client"}})
	call = nextEvent(t, s, EventToolCall).Calls[0]
	if call.Args["task"] != "Continue with the owner's latest request in this conversation." {
		t.Errorf("task without words = %v", call.Args["task"])
	}
	_ = s.SendToolResponse(context.Background(), ToolResponse{CallID: "del_2", Output: map[string]any{"error": "no key"}})
	if said := f.next(t, "session.commentary.append"); said["content"] != "That did not work: no key" {
		t.Errorf("failure = %v", said["content"])
	}

	// Speech opens a turn and its end closes it; silence alone opens none.
	f.send(map[string]any{"type": "session.output_audio.delta", "delta": base64.StdEncoding.EncodeToString(tone(240))})
	f.send(map[string]any{"type": "session.output_transcript.delta", "delta": "Three tasks."})
	if ev := nextEvent(t, s, EventAudioOut); len(ev.PCM) != 480 || ev.SampleRate != 24000 {
		t.Errorf("audio = %d bytes at %d", len(ev.PCM), ev.SampleRate)
	}
	if ev := nextEvent(t, s, EventOutputTranscript); ev.Text != "Three tasks." {
		t.Errorf("output transcript = %q", ev.Text)
	}
	if ev := nextEvent(t, s, EventTurnComplete); !ev.GenerationComplete {
		t.Errorf("turn end = %+v", ev)
	}
	f.send(map[string]any{"type": "session.output_audio.delta", "delta": base64.StdEncoding.EncodeToString(make([]byte, 480))})
	f.send(map[string]any{"type": "session.usage.updated", "usage": map[string]any{"seconds": 12}})
	ev := nextEvent(t, s, EventUsage)
	if ev.Usage.Seconds != 12 {
		t.Errorf("first usage = %d", ev.Usage.Seconds)
	}
	f.send(map[string]any{"type": "session.usage.updated", "usage": map[string]any{"seconds": 20}})
	if ev := nextEvent(t, s, EventUsage); ev.Usage.Seconds != 8 {
		t.Errorf("second usage = %d, want the 8 seconds since the first", ev.Usage.Seconds)
	}
}

func TestOpenAILiveSendsTypedTurnsAndUpdatesAsContext(t *testing.T) {
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if err := s.SendText(context.Background(), "buy milk", true); err != nil {
		t.Fatal(err)
	}
	typed := f.next(t, "session.thinking.append")
	if typed["delegation_id"] != nil || typed["content"] != `The owner typed: "buy milk". Reply aloud now.` {
		t.Errorf("typed = %v", typed)
	}
	if err := s.SendText(context.Background(), strings.Repeat("{\"a\":\n1} ", 1000), true); err != nil {
		t.Fatal(err)
	}
	if long, _ := f.next(t, "session.thinking.append")["content"].(string); !strings.HasSuffix(long, "Reply aloud now.") {
		t.Errorf("a long text lost the request to answer it: …%q", long[max(0, len(long)-40):])
	}
	if err := s.(SystemEventSender).SendSystemEvent(context.Background(), "[System update: your build finished.]", false); err != nil {
		t.Fatal(err)
	}
	if update := f.next(t, "session.commentary.append"); update["content"] != "[System update: your build finished.]" {
		t.Errorf("update = %v", update)
	}

	f.mu.Lock()
	f.onClose = map[string]any{"usage": map[string]any{"seconds": 3}}
	f.mu.Unlock()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	f.next(t, "session.close")
}

// The service answers nothing while no audio arrives, so a caller who is muted
// and types is heard only over silence.
func TestOpenAILiveSendsSilenceWhileTheCallerSendsNoAudio(t *testing.T) {
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = s.Close() }()
	for range 2 {
		select {
		case n := <-f.silence:
			// 100 ms of 16-bit audio at 24 kHz.
			if n != 4800 {
				t.Fatalf("silence of %d bytes, want 4800", n)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no silence was sent to a session without audio")
		}
	}
}

func TestOpenAILiveWithoutTheDelegateToolAnswersADelegationInPlace(t *testing.T) {
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer, Tools: []ToolDecl{{Name: "end_session"}}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = s.Close() }()
	f.send(map[string]any{"type": "session.delegation.created", "delegation": map[string]any{"id": "del_9", "target": "client"}})
	quiet := f.next(t, "session.thinking.append")
	if quiet["delegation_id"] != "del_9" || !strings.Contains(quiet["content"].(string), "No deeper help") {
		t.Errorf("in-place answer = %v", quiet)
	}
	select {
	case ev := <-s.Events():
		if ev.Kind == EventToolCall {
			t.Errorf("a delegation with no delegate tool became a call: %+v", ev)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestOpenAILiveCutTurnEndsBeforeTheNextSpeech(t *testing.T) {
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = s.Close() }()
	loud := base64.StdEncoding.EncodeToString(tone(240))
	f.send(map[string]any{"type": "session.output_audio.delta", "delta": loud})
	nextEvent(t, s, EventAudioOut)
	if err := s.(OutputController).StopAgentOutput(context.Background(), 120); err != nil {
		t.Fatal(err)
	}
	f.send(map[string]any{"type": "session.output_audio.delta", "delta": loud})
	first := <-s.Events()
	if first.Kind != EventTurnComplete || first.GenerationComplete {
		t.Fatalf("after a cut, first event = %+v, want the cut turn's end", first)
	}
	if second := <-s.Events(); second.Kind != EventAudioOut {
		t.Errorf("then %+v, want the new turn's audio", second)
	}
}

func TestOpenAILiveExpiryAsksForANewSession(t *testing.T) {
	f := newFakeOpenAILive(t)
	s, err := Dial(context.Background(), Config{Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = s.Close() }()
	f.send(map[string]any{"type": "session.closed", "reason": "expired", "usage": map[string]any{"seconds": 1800}})
	if ev := nextEvent(t, s, EventUsage); ev.Usage.Seconds != 1800 {
		t.Errorf("final usage = %d", ev.Usage.Seconds)
	}
	nextEvent(t, s, EventGoAway)
}

func TestOpenAILiveRefusedStartFailsTheDial(t *testing.T) {
	f := newFakeOpenAILive(t)
	f.refuse = true
	_, err := Dial(context.Background(), Config{Wire: WireOpenAILive, BaseURL: f.url(), Dialer: websocket.DefaultDialer, APIKey: "sk-secret"})
	if err == nil || !strings.Contains(err.Error(), "unknown_parameter") {
		t.Fatalf("dial error = %v", err)
	}
}

func TestOpenAILiveHistoryKeepsTheNewestTurnsThatFit(t *testing.T) {
	var turns []HistoryTurn
	for range 200 {
		turns = append(turns, HistoryTurn{Role: "user", Text: "one"}, HistoryTurn{Role: "assistant", Text: "two"})
	}
	turns = append(turns, HistoryTurn{Role: "user", Text: "last"})
	got := openAILiveHistory(turns)
	if len(got) != openAILiveMaxHistoryItems {
		t.Fatalf("kept %d, want %d", len(got), openAILiveMaxHistoryItems)
	}
	if text := got[len(got)-1]["content"].([]map[string]any)[0]["text"]; text != "last" {
		t.Errorf("newest kept = %v", text)
	}
	long := strings.Repeat("x", openAILiveMaxHistoryRunes)
	if got := openAILiveHistory([]HistoryTurn{{Role: "user", Text: "old"}, {Role: "user", Text: long}}); len(got) != 1 {
		t.Errorf("kept %d turns past the rune budget", len(got))
	}
}
