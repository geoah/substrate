package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/esphome"
	"github.com/geoah/substrate/internal/substrate"
)

func TestBridgeVoicePEEndToEnd(t *testing.T) {
	// 1. Mock Substrate server implementing /voice and /voice/control WS endpoints.
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	ctrlReady := make(chan *websocket.Conn, 1)
	micReceived := make(chan []byte, 4)

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/voice/control"):
			ctrlReady <- conn
			return
		case strings.Contains(r.URL.RawPath, "substrate.reamde.dev%2Fassistant%2Fmoss") || strings.Contains(r.URL.Path, "/voice"):
			defer func() { _ = conn.Close() }()
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var start struct {
				Type     string `json:"type"`
				Codec    string `json:"codec"`
				DeviceID string `json:"deviceId"`
			}
			_ = json.Unmarshal(raw, &start)
			if start.Type != "session.start" || start.Codec != "pcm16" {
				return
			}
			ready, _ := json.Marshal(map[string]any{
				"type":      "session.ready",
				"sessionId": "vs-1",
				"threadId":  "thr-1",
				"agent":     "substrate.reamde.dev/assistant/moss",
				"voice":     "Aoede",
				"codec":     "pcm16",
			})
			_ = conn.WriteMessage(websocket.TextMessage, ready)

			for {
				mt, data, rerr := conn.ReadMessage()
				if rerr != nil {
					return
				}
				if mt == websocket.BinaryMessage {
					_, _, pcm, derr := substrate.DecodeVoiceFrame(data)
					if derr == nil {
						micReceived <- pcm
						// Send synthesized 24kHz audio back under epoch 1.
						_ = conn.WriteMessage(websocket.BinaryMessage, substrate.EncodeVoiceFrame(substrate.FrameKindPCM16, 1, []byte{10, 20, 30, 40}))
					}
				} else if mt == websocket.TextMessage {
					var ctrl map[string]any
					_ = json.Unmarshal(data, &ctrl)
					if ctrl["type"] == "audio.end" {
						// Also test barge-in interruption frame.
						interrupted, _ := json.Marshal(map[string]any{"type": "turn.interrupted", "epoch": 1, "playedMs": 120})
						_ = conn.WriteMessage(websocket.TextMessage, interrupted)
					}
				}
			}
		}
	}))
	defer subSrv.Close()

	// 2. Fake ESPHome Voice PE hardware TCP server.
	peLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peLn.Close() }()

	ttsURLCh := make(chan string, 1)
	stopMediaCh := make(chan esphome.MediaPlayerCommandRequest, 1)
	announceCh := make(chan esphome.VoiceAssistantAnnounceRequest, 1)

	go func() {
		conn, aerr := peLn.Accept()
		if aerr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		fc := esphome.NewPlaintextFrameConn(conn)

		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != esphome.MsgHelloRequest {
			return
		}
		_ = fc.WritePacket(esphome.Packet{Type: esphome.MsgHelloResponse, Payload: (esphome.HelloResponse{Name: "study-pe"}).Encode()})

		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != esphome.MsgConnectRequest {
			return
		}
		_ = fc.WritePacket(esphome.Packet{Type: esphome.MsgConnectResponse, Payload: (esphome.ConnectResponse{}).Encode()})

		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != esphome.MsgDeviceInfoRequest {
			return
		}
		_ = fc.WritePacket(esphome.Packet{Type: esphome.MsgDeviceInfoResponse, Payload: (esphome.DeviceInfoResponse{
			Name:       "study-pe",
			MACAddress: "11:22:33:44:55:66",
			Model:      "Voice PE",
		}).Encode()})

		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != esphome.MsgListEntitiesRequest {
			return
		}
		_ = fc.WritePacket(esphome.Packet{
			Type:    esphome.MsgListEntitiesMediaPlayerResponse,
			Payload: (esphome.ListEntitiesMediaPlayerResponse{ObjectID: "speaker", Key: 99, Name: "Speaker"}).Encode(),
		})
		_ = fc.WritePacket(esphome.Packet{Type: esphome.MsgListEntitiesDoneResponse})

		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != esphome.MsgSubscribeVoiceAssistantRequest {
			return
		}

		// Simulate wake word + audio burst + end-of-utterance.
		_ = fc.WritePacket(esphome.Packet{Type: esphome.MsgVoiceAssistantRequest, Payload: (esphome.VoiceAssistantRequest{Start: true}).Encode()})
		_ = fc.WritePacket(esphome.Packet{Type: esphome.MsgVoiceAssistantAudio, Payload: (esphome.VoiceAssistantAudio{Data: []byte{1, 2, 3, 4}, End: false}).Encode()})

		for {
			pkt, rerr := fc.ReadPacket()
			if rerr != nil {
				return
			}
			switch pkt.Type {
			case esphome.MsgVoiceAssistantAudio:
			case esphome.MsgVoiceAssistantEventResponse:
				if ev, derr := esphome.DecodeVoiceAssistantEventResponse(pkt.Payload); derr == nil {
					if ev.EventType == esphome.VoiceEventTTSEnd {
						for _, d := range ev.Data {
							if d.Name == "url" {
								select {
								case ttsURLCh <- d.Value:
								default:
								}
							}
						}
					}
				}
			case esphome.MsgMediaPlayerCommandRequest:
				if cmd, derr := esphome.DecodeMediaPlayerCommandRequest(pkt.Payload); derr == nil {
					select {
					case stopMediaCh <- cmd:
					default:
					}
				}
			case esphome.MsgVoiceAssistantAnnounceRequest:
				if ann, derr := esphome.DecodeVoiceAssistantAnnounceRequest(pkt.Payload); derr == nil {
					select {
					case announceCh <- ann:
					default:
					}
				}
			}
		}
	}()

	// 3. Start Bridge.
	bridge, err := NewBridge(Config{
		SubstrateURL:  subSrv.URL,
		Token:         "tok-test",
		VoicePEAddr:   peLn.Addr().String(),
		HTTPListen:    "127.0.0.1:0",
		HTTPAdvertise: "127.0.0.1",
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { _ = bridge.Run(ctx) }()

	// Wait for mic audio to reach Substrate.
	select {
	case pcm := <-micReceived:
		if !bytes.Equal(pcm, []byte{1, 2, 3, 4}) {
			t.Fatalf("unexpected mic PCM at substrate: %v", pcm)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for mic PCM")
	}

	// Wait for Voice PE to receive the streaming WAV URL and verify WAV headers + PCM.
	var wavURL string
	select {
	case wavURL = <-ttsURLCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for TTS WAV URL")
	}

	// Open streaming WAV HTTP response and read the initial 44-byte RIFF header + first chunk
	// before triggering barge-in so we verify real streaming + abort cutoff.
	httpCli := &http.Client{Timeout: 3 * time.Second}
	resp, err := httpCli.Get(wavURL)
	if err != nil {
		t.Fatalf("GET %s failed: %v", wavURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	initial := make([]byte, 48)
	if _, rerr := io.ReadFull(resp.Body, initial); rerr != nil {
		_ = resp.Body.Close()
		t.Fatalf("ReadFull WAV header+PCM failed: %v", rerr)
	}
	if string(initial[:4]) != "RIFF" || !bytes.Equal(initial[44:48], []byte{10, 20, 30, 40}) {
		_ = resp.Body.Close()
		t.Fatalf("unexpected initial WAV bytes: %x", initial)
	}

	wavTailDone := make(chan error, 1)
	go func() {
		_, rerr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		wavTailDone <- rerr
	}()

	// Trigger barge-in via audio.end -> mock server returns turn.interrupted -> stream.Abort + MediaPlayerStop!
	bridge.handleVoiceAudio(esphome.VoiceAssistantAudio{End: true})

	select {
	case cmd := <-stopMediaCh:
		if cmd.Key != 99 || cmd.Command != esphome.MediaPlayerCommandStop {
			t.Fatalf("unexpected stop command: %+v", cmd)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for MediaPlayerStop on barge-in")
	}

	select {
	case tailErr := <-wavTailDone:
		if tailErr != nil {
			t.Fatalf("expected clean stream close on abort, got %v", tailErr)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for WAV stream to complete/abort")
	}

	// End active turn so control channel announcement fires while idle.
	bridge.closeActiveTurn("done")

	ctrlConn := <-ctrlReady
	defer func() { _ = ctrlConn.Close() }()
	ctrlBytes, _ := json.Marshal(substrate.VoiceControlEvent{
		Type:    "approval.requested",
		Kind:    "approval",
		ID:      "apr-1",
		Summary: "Send email to Alice?",
		At:      time.Now().UTC(),
	})
	if err := ctrlConn.WriteMessage(websocket.TextMessage, ctrlBytes); err != nil {
		t.Fatal(err)
	}

	select {
	case ann := <-announceCh:
		if ann.Text != "Send email to Alice?" || !ann.StartConversation || ann.MediaID == "" {
			t.Fatalf("unexpected announcement: %+v", ann)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for proactive VoiceAssistantAnnounceRequest")
	}
}
