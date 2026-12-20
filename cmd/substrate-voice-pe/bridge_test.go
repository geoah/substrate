package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/geoah/substrate/internal/esphome"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestConfig(t *testing.T) {
	base := config{agent: defaultAgent, host: "speaker.local", token: "test", gain: 64, idle: time.Minute, retry: time.Second}
	cfg := base
	check(t, cfg.configure("https://example.com/home/", ""))
	if cfg.endpoint != "wss://example.com/home/api/v1/substrate.reamde.dev/core/agent/substrate.reamde.dev%2Fassistant%2Fmoss/voice" || cfg.host != "speaker.local:6053" {
		t.Fatalf("endpoint %q, device %q", cfg.endpoint, cfg.host)
	}
	for _, url := range []string{"", "http://example.com", "https://user:pass@example.com", "https://example.com/?token=test"} {
		if err := base.configure(url, ""); err == nil {
			t.Errorf("accepted %q", url)
		}
	}
	for _, change := range []func(*config){
		func(c *config) { c.gain = math.NaN() }, func(c *config) { c.gain = 129 }, func(c *config) { c.gain = 0 }, func(c *config) { c.idle = 0 }, func(c *config) { c.host = "" }, func(c *config) { c.token = "" }, func(c *config) { c.advertise = "http://user:pass@example.com" },
	} {
		c := base
		change(&c)
		if err := c.configure("https://example.com", ""); err == nil {
			t.Error("accepted invalid configuration")
		}
	}
	if err := base.configure("https://example.com", "bad-key"); err == nil {
		t.Error("invalid key allowed plaintext fallback")
	}
}

// Drive the bridge with literal ESPHome packet numbers and fields so a
// mistaken mapping can't pass by using the same encoder at both ends.
type voicePE struct {
	t     *testing.T
	conn  net.Conn
	wire  *esphome.FrameConn
	calls chan *websocket.Conn
}

func startBridge(t *testing.T, idle time.Duration) *voicePE {
	t.Helper()
	calls := make(chan *websocket.Conn, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/api/v1/substrate.reamde.dev/core/agent/substrate.reamde.dev%2Fassistant%2Fmoss/voice" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong live endpoint or bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		calls <- ws
	}))
	t.Cleanup(server.Close)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	defer func() { _ = listener.Close() }()
	cfg := config{token: "test", agent: defaultAgent, host: listener.Addr().String(), listen: "127.0.0.1:0", idle: idle, gain: 1, retry: time.Second}
	check(t, cfg.configure(server.URL, ""))
	ctx, cancel := context.WithCancel(t.Context())
	exited := make(chan error, 1)
	go func() { exited <- cfg.run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-exited:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("device shutdown stalled")
		}
	})
	check(t, listener.(*net.TCPListener).SetDeadline(time.Now().Add(3*time.Second)))
	conn, err := listener.Accept()
	check(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	d := &voicePE{t: t, conn: conn, wire: esphome.NewPlaintextFrameConn(conn), calls: calls}
	d.receive(1)
	d.send(2, 8, 1, 16, 14)
	d.expect(9)
	d.send(10, 26, 7, 't', 'e', 's', 't', '-', 'p', 'e')
	d.expect(11)
	d.send(7)
	d.expect(8)
	d.send(63, 21, 42, 0, 0, 0)
	d.send(19)
	d.expect(20)
	d.expect(89, 8, 1, 16, 1)
	return d
}

func (d *voicePE) send(kind uint32, data ...byte) {
	d.t.Helper()
	check(d.t, d.wire.WritePacket(esphome.Packet{Type: kind, Payload: data}))
}

func (d *voicePE) receive(kind uint32) []byte {
	d.t.Helper()
	check(d.t, d.conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	p, err := d.wire.ReadPacket()
	check(d.t, err)
	if p.Type != kind {
		d.t.Fatalf("got packet %d, want %d", p.Type, kind)
	}
	return p.Payload
}

func (d *voicePE) expect(kind uint32, want ...byte) {
	d.t.Helper()
	if got := d.receive(kind); !bytes.Equal(got, want) {
		d.t.Fatalf("packet %d: got %x, want %x", kind, got, want)
	}
}

func (d *voicePE) click() *websocket.Conn {
	d.t.Helper()
	d.send(90, 8, 1)
	d.expect(91)
	d.expect(92, 8, 1)
	d.expect(92, 8, 3)
	select {
	case ws := <-d.calls:
		d.t.Cleanup(func() { _ = ws.Close() })
		check(d.t, ws.SetReadDeadline(time.Now().Add(4*time.Second)))
		var start struct {
			Type, Codec, DeviceID, Model, Provider string
			ProactiveSpeech                        bool
		}
		check(d.t, ws.ReadJSON(&start))
		if start.Type != "session.start" || start.Codec != "pcm16" || start.DeviceID != "test-pe" || start.ProactiveSpeech || start.Provider != "" || start.Model != "" {
			d.t.Fatalf("unexpected start: %+v", start)
		}
		return ws
	case <-time.After(3 * time.Second):
		d.t.Fatal("missing voice connection")
	}
	return nil
}

func (d *voicePE) media() string {
	d.t.Helper()
	b := d.receive(65)
	prefix := []byte{13, 42, 0, 0, 0, 48, 1, 58}
	if !bytes.HasPrefix(b, prefix) {
		d.t.Fatalf("expected announcement URL, got %x", b)
	}
	url, n := protowire.ConsumeString(b[len(prefix):])
	if n < 0 || !bytes.Equal(b[len(prefix)+n:], []byte{64, 1, 72, 1}) || !strings.HasSuffix(url, ".wav") {
		d.t.Fatalf("bad announcement: %x", b)
	}
	return url
}

func (d *voicePE) state(state byte) { d.send(64, 13, 42, 0, 0, 0, 16, state) }
func (d *voicePE) stopped()         { d.t.Helper(); d.expect(65, 13, 42, 0, 0, 0, 16, 1, 24, 2, 64, 1, 72, 1) }
func (d *voicePE) ended()           { d.t.Helper(); d.expect(92, 8, 2) }

const ready = `{"type":"session.ready","sampleRateIn":16000,"sampleRateOut":24000,"codec":"pcm16"}`

func control(t *testing.T, ws *websocket.Conn, msg string) {
	t.Helper()
	check(t, ws.WriteMessage(websocket.TextMessage, []byte(msg)))
}

func fetch(t *testing.T, url string, status int) io.ReadCloser {
	t.Helper()
	client := http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(url)
	check(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != status || (status == 200 && strings.HasSuffix(url, ".wav") && response.Header.Get("Content-Type") != "audio/wav") {
		t.Fatalf("download: %s, %s", response.Status, response.Header.Get("Content-Type"))
	}
	return response.Body
}

func TestButtonConversation(t *testing.T) {
	d := startBridge(t, time.Minute)
	d.send(106, 10, 2, 4, 5) // stray microphone data before a click
	d.send(90, 8, 1, 42, 3, 'h', 'e', 'y')
	d.ended()
	d.send(90, 8, 1, 24, 2)
	d.ended()
	if len(d.calls) > 0 {
		t.Fatal("wake word started a session")
	}

	ws := d.click()
	d.send(106, 10, 4, 1, 2, 3, 4, 16, 1)
	d.send(7)
	d.expect(8)
	control(t, ws, ready)
	kind, data, err := ws.ReadMessage()
	check(t, err)
	if kind != websocket.BinaryMessage || !bytes.Equal(data, []byte{1, 0, 0, 0, 1, 1, 2, 3, 4}) {
		t.Fatalf("early mic: %x", data)
	}
	var end map[string]string
	check(t, ws.ReadJSON(&end))
	if end["type"] != "audio.end" {
		t.Fatal(end)
	}

	check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 1, 8, 9}))
	url := d.media()
	fetch(t, url[:strings.LastIndex(url, "/")]+"/healthz", 200)
	body := fetch(t, url, 200)
	header := make([]byte, 46)
	_, err = io.ReadFull(body, header)
	check(t, err)
	if string(header[:4]) != "RIFF" || binary.LittleEndian.Uint32(header[24:]) != 24000 || !bytes.Equal(header[44:], []byte{8, 9}) {
		t.Fatalf("wav: %x", header)
	}
	fetch(t, url, 404)
	d.state(2)
	control(t, ws, `{"type":"turn.interrupted","epoch":2}`)
	d.stopped()
	rest, err := io.ReadAll(body)
	check(t, err)
	if len(rest) != 0 {
		t.Fatal("stale audio after interrupt")
	}

	check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 1, 99, 99}))
	check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 2, 10, 11}))
	control(t, ws, `{"type":"turn.complete","epoch":1}`)
	check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 2, 12, 13}))
	control(t, ws, `{"type":"turn.complete","epoch":2}`)
	next := d.media()
	fetch(t, url, 404)
	d.state(2)
	audio, err := io.ReadAll(fetch(t, next, 200))
	check(t, err)
	if len(audio) != 48 || !bytes.Equal(audio[44:], []byte{10, 11, 12, 13}) {
		t.Fatalf("second reply: %x", audio)
	}
	d.state(1)
	var position struct {
		Type    string
		Playing bool
		Epoch   uint32
	}
	for {
		check(t, ws.ReadJSON(&position))
		if !position.Playing {
			break
		}
	}
	if position.Type != "playback.position" || position.Epoch != 2 {
		t.Fatalf("playback: %+v", position)
	}
	d.send(106, 10, 2, 5, 6)
	_, data, err = ws.ReadMessage()
	check(t, err)
	if !bytes.Equal(data, []byte{1, 0, 0, 0, 2, 5, 6}) {
		t.Fatalf("follow-up mic: %x", data)
	}
	d.send(90)
	d.ended()
	if _, _, err = ws.ReadMessage(); err == nil {
		t.Fatal("voice socket still open")
	}
}

func TestStartupCancellationAndRetry(t *testing.T) {
	d := startBridge(t, time.Minute)
	first := d.click()
	d.send(90)
	d.ended()
	if _, _, err := first.ReadMessage(); err == nil {
		t.Fatal("still connected after hangup")
	}
	second := d.click()
	control(t, second, `{"type":"session.ready","codec":"pcm16","sampleRateIn":8000,"sampleRateOut":24000}`)
	d.receive(92) // ERROR
	d.ended()
	third := d.click()
	control(t, third, ready)
	control(t, third, `{"type":"error","fatal":true}`)
	d.receive(92)
	d.ended()
}

func TestGoodbyeDrainsBothReplies(t *testing.T) {
	d := startBridge(t, time.Minute)
	ws := d.click()
	control(t, ws, ready)
	for _, v := range []byte{1, 2} {
		check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 1, v, 0}))
		control(t, ws, `{"type":"turn.complete","epoch":1}`)
	}
	control(t, ws, `{"type":"session.ended"}`)
	for _, v := range []byte{1, 2} {
		url := d.media()
		d.state(4)
		body, err := io.ReadAll(fetch(t, url, 200))
		check(t, err)
		if len(body) != 46 || !bytes.Equal(body[44:], []byte{v, 0}) {
			t.Fatalf("queued reply %d: %x", v, body)
		}
		d.state(1)
	}
	d.ended()
}

func TestIdleWithContinuingMic(t *testing.T) {
	d := startBridge(t, 100*time.Millisecond)
	ws := d.click()
	control(t, ws, ready)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if d.wire.WritePacket(esphome.Packet{Type: 106, Payload: []byte{10, 2, 0, 0}}) != nil {
					return
				}
			}
		}
	}()
	d.ended()
}

func TestMicrophoneGain(t *testing.T) {
	g := micGain{limit: 64}
	sample := []byte{123, 0, 133, 255}
	g.apply(sample)
	if !bytes.Equal(sample, []byte{192, 30, 64, 225}) {
		t.Fatalf("quiet speech: %x", sample)
	}
	loud := []byte{0, 128, 255, 127}
	g.apply(loud)
	if !bytes.Equal(loud, []byte{0, 128, 255, 127}) || g.current != 1 {
		t.Fatalf("loud speech: %x at %f", loud, g.current)
	}
	silence := make([]byte, 32000)
	g.apply(silence)
	if math.Abs(g.current-4) > 0.01 {
		t.Fatalf("gain after 1s: %f", g.current)
	}
}

func TestButtonRevokesUnfetchedAudio(t *testing.T) {
	d := startBridge(t, time.Minute)
	ws := d.click()
	control(t, ws, ready)
	control(t, ws, `{"type":"error","fatal":false}`)
	check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 1, 1, 2}))
	url := d.media()
	control(t, ws, `{"type":"turn.complete","epoch":1}`)
	d.send(90)
	d.stopped()
	d.ended()
	fetch(t, url, 404)
}

func TestDeviceDisconnectClosesSession(t *testing.T) {
	d := startBridge(t, time.Minute)
	ws := d.click()
	control(t, ws, ready)
	d.send(5)
	d.expect(6)
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("still connected after device disconnect")
	}
}

func TestPlaybackOnlyForConnectedDevice(t *testing.T) {
	p := &player{peer: net.ParseIP("192.0.2.42")}
	r := &reply{path: "/reply.wav"}
	p.pending.Store(r)
	req := httptest.NewRequest(http.MethodGet, r.path, nil)
	req.RemoteAddr = "192.0.2.43:4141"
	w := httptest.NewRecorder()
	p.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound || p.pending.Load() != r {
		t.Fatal("another peer consumed a reply")
	}
}

func TestNoSpeakerOrInvalidFrame(t *testing.T) {
	d := startBridge(t, time.Minute)
	ws := d.click()
	control(t, ws, ready)
	check(t, ws.WriteMessage(websocket.BinaryMessage, []byte{1, 0, 0, 0, 1, 1}))
	d.receive(92)
	d.ended()
	s := session{output: output{replies: []*reply{{sent: time.Now().Add(-11 * time.Second)}}}}
	if err := s.reportPlayback(); err == nil {
		t.Fatal("missing speaker never timed out")
	}
}

func TestMicrophoneGainDisabled(t *testing.T) {
	pcm := []byte{0, 128, 123, 0, 255, 127}
	want := bytes.Clone(pcm)
	g := micGain{limit: 1}
	g.apply(pcm)
	if !bytes.Equal(pcm, want) {
		t.Fatal("unity gain changed samples")
	}
}

// Supply a cold start's worth of real 32 ms packets before session.ready
// without imposing a wall-clock delay on the test suite.
func TestSlowStartupPreservesQuestion(t *testing.T) {
	d := startBridge(t, time.Minute)
	ws := d.click()
	const frames = 1000 // 32 seconds, including both provider startup stages
	pcm := make([]byte, 1024)
	for i := range frames {
		binary.LittleEndian.PutUint16(pcm, uint16(i))
		d.send(106, protowire.AppendBytes([]byte{10}, pcm)...)
	}
	// The ESPHome reader has processed every packet before this pong.
	d.send(7)
	d.expect(8)
	control(t, ws, ready)
	for i := range frames {
		kind, data, err := ws.ReadMessage()
		check(t, err)
		if kind != websocket.BinaryMessage || len(data) != 1029 || binary.LittleEndian.Uint16(data[5:]) != uint16(i) {
			t.Fatalf("missing or reordered microphone packet %d", i)
		}
	}
	d.send(90)
	d.ended()
}
