package esphome

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestProtobufMessagesRoundTrip(t *testing.T) {
	t.Run("Hello", func(t *testing.T) {
		in := HelloRequest{ClientInfo: "substrate", APIVersionMajor: 1, APIVersionMinor: 10}
		got, err := DecodeHelloRequest(in.Encode())
		if err != nil || !reflect.DeepEqual(in, got) {
			t.Fatalf("HelloRequest mismatch: got=%+v err=%v", got, err)
		}
		respIn := HelloResponse{APIVersionMajor: 1, APIVersionMinor: 10, ServerInfo: "voice-pe", Name: "study-pe"}
		respGot, err := DecodeHelloResponse(respIn.Encode())
		if err != nil || !reflect.DeepEqual(respIn, respGot) {
			t.Fatalf("HelloResponse mismatch: got=%+v err=%v", respGot, err)
		}
	})

	t.Run("ConnectAndDeviceInfo", func(t *testing.T) {
		cr := ConnectRequest{Password: "secret"}
		gotCR, err := DecodeConnectRequest(cr.Encode())
		if err != nil || gotCR != cr {
			t.Fatalf("ConnectRequest mismatch: got=%+v err=%v", gotCR, err)
		}
		cres := ConnectResponse{InvalidPassword: true}
		gotCRes, err := DecodeConnectResponse(cres.Encode())
		if err != nil || gotCRes != cres {
			t.Fatalf("ConnectResponse mismatch: got=%+v err=%v", gotCRes, err)
		}
		di := DeviceInfoResponse{
			UsesPassword:   true,
			Name:           "voice-pe-1",
			MACAddress:     "AA:BB:CC:DD:EE:FF",
			ESPHomeVersion: "2025.2.0",
			Model:          "Home Assistant Voice PE",
			FriendlyName:   "Study Voice",
		}
		gotDI, err := DecodeDeviceInfoResponse(di.Encode())
		if err != nil || gotDI != di {
			t.Fatalf("DeviceInfoResponse mismatch: got=%+v err=%v", gotDI, err)
		}
	})

	t.Run("MediaPlayer", func(t *testing.T) {
		mp := ListEntitiesMediaPlayerResponse{ObjectID: "speaker", Key: 0xdeadbeef, Name: "Speaker", UniqueID: "mp-1"}
		gotMP, err := DecodeListEntitiesMediaPlayerResponse(mp.Encode())
		if err != nil || gotMP != mp {
			t.Fatalf("MediaPlayer mismatch: got=%+v err=%v", gotMP, err)
		}
		cmd := MediaPlayerCommandRequest{
			Key:             0xdeadbeef,
			HasCommand:      true,
			Command:         MediaPlayerCommandStop,
			HasMediaURL:     true,
			MediaURL:        "http://192.168.1.10:8095/stream/abc.wav",
			HasAnnouncement: true,
			Announcement:    true,
		}
		gotCmd, err := DecodeMediaPlayerCommandRequest(cmd.Encode())
		if err != nil || gotCmd != cmd {
			t.Fatalf("MediaPlayerCommandRequest mismatch: got=%+v err=%v", gotCmd, err)
		}
	})

	t.Run("VoiceAssistant", func(t *testing.T) {
		sub := SubscribeVoiceAssistantRequest{Subscribe: true, Flags: SubscribeVoiceAssistantAPIAudio}
		gotSub, err := DecodeSubscribeVoiceAssistantRequest(sub.Encode())
		if err != nil || gotSub != sub {
			t.Fatalf("SubscribeVoiceAssistant mismatch: got=%+v err=%v", gotSub, err)
		}

		vaReq := VoiceAssistantRequest{Start: true, ConversationID: "conv-1", Flags: 1, WakeWordPhrase: "Hey Moss"}
		gotReq, err := DecodeVoiceAssistantRequest(vaReq.Encode())
		if err != nil || !reflect.DeepEqual(gotReq, vaReq) {
			t.Fatalf("VoiceAssistantRequest mismatch: got=%+v err=%v", gotReq, err)
		}

		vaResp := VoiceAssistantResponse{Port: 0, Error: false}
		gotResp, err := DecodeVoiceAssistantResponse(vaResp.Encode())
		if err != nil || gotResp != vaResp {
			t.Fatalf("VoiceAssistantResponse mismatch: got=%+v err=%v", gotResp, err)
		}

		ev := VoiceAssistantEventResponse{
			EventType: VoiceEventTTSEnd,
			Data:      []VoiceAssistantEventData{{Name: "url", Value: "http://host/stream/1.wav"}},
		}
		gotEv, err := DecodeVoiceAssistantEventResponse(ev.Encode())
		if err != nil || !reflect.DeepEqual(gotEv, ev) {
			t.Fatalf("VoiceAssistantEventResponse mismatch: got=%+v err=%v", gotEv, err)
		}

		evZero := VoiceAssistantEventResponse{EventType: VoiceEventError}
		gotZero, err := DecodeVoiceAssistantEventResponse(evZero.Encode())
		if err != nil || gotZero.EventType != VoiceEventError {
			t.Fatalf("VoiceEventError mismatch: got=%+v err=%v", gotZero, err)
		}

		aud := VoiceAssistantAudio{Data: []byte{1, 2, 3, 4}, End: true}
		gotAud, err := DecodeVoiceAssistantAudio(aud.Encode())
		if err != nil || gotAud.End != aud.End || !bytes.Equal(gotAud.Data, aud.Data) {
			t.Fatalf("VoiceAssistantAudio mismatch: got=%+v err=%v", gotAud, err)
		}

		ann := VoiceAssistantAnnounceRequest{
			MediaID:           "http://host/stream/chime.wav",
			Text:              "Calendar invite arriving",
			StartConversation: true,
		}
		gotAnn, err := DecodeVoiceAssistantAnnounceRequest(ann.Encode())
		if err != nil || gotAnn != ann {
			t.Fatalf("VoiceAssistantAnnounceRequest mismatch: got=%+v err=%v", gotAnn, err)
		}
	})
}

func TestPlaintextAndNoiseFraming(t *testing.T) {
	t.Run("Plaintext", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer func() { _ = c1.Close(); _ = c2.Close() }()
		fc1 := NewPlaintextFrameConn(c1)
		fc2 := NewPlaintextFrameConn(c2)

		errCh := make(chan error, 1)
		go func() {
			errCh <- fc1.WritePacket(Packet{Type: MsgVoiceAssistantAudio, Payload: []byte("pcm-bytes")})
		}()
		got, err := fc2.ReadPacket()
		if err != nil {
			t.Fatalf("ReadPacket failed: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("WritePacket failed: %v", err)
		}
		if got.Type != MsgVoiceAssistantAudio || !bytes.Equal(got.Payload, []byte("pcm-bytes")) {
			t.Fatalf("unexpected packet: %+v", got)
		}
	})

	t.Run("NoiseNNpsk0", func(t *testing.T) {
		var rawPSK [32]byte
		if _, err := rand.Read(rawPSK[:]); err != nil {
			t.Fatal(err)
		}
		encodedPSK := base64.StdEncoding.EncodeToString(rawPSK[:])
		decoded, err := DecodePSK(encodedPSK)
		if err != nil || !bytes.Equal(decoded, rawPSK[:]) {
			t.Fatalf("DecodePSK failed: %v", err)
		}

		c1, c2 := net.Pipe()
		defer func() { _ = c1.Close(); _ = c2.Close() }()

		var serverFC *FrameConn
		var serverErr error
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			serverFC, serverErr = AcceptNoiseServer(c2, "voice-pe", "AA:BB:CC:DD:EE:FF", decoded)
		}()

		clientFC, err := DialNoiseClient(c1, decoded)
		wg.Wait()
		if err != nil || serverErr != nil {
			t.Fatalf("Noise handshake failed: client=%v server=%v", err, serverErr)
		}
		if clientFC.NodeName() != "voice-pe" || clientFC.NodeMAC() != "AA:BB:CC:DD:EE:FF" {
			t.Fatalf("unexpected server hello metadata: name=%q mac=%q", clientFC.NodeName(), clientFC.NodeMAC())
		}

		go func() {
			_ = clientFC.WritePacket(Packet{Type: MsgHelloRequest, Payload: (HelloRequest{ClientInfo: "moss"}).Encode()})
		}()
		pkt, err := serverFC.ReadPacket()
		if err != nil || pkt.Type != MsgHelloRequest {
			t.Fatalf("encrypted ReadPacket failed: pkt=%+v err=%v", pkt, err)
		}
	})

	t.Run("NoiseWrongPSKRejected", func(t *testing.T) {
		var psk1, psk2 [32]byte
		_, _ = rand.Read(psk1[:])
		_, _ = rand.Read(psk2[:])

		c1, c2 := net.Pipe()
		defer func() { _ = c1.Close(); _ = c2.Close() }()

		go func() {
			_, _ = AcceptNoiseServer(c2, "voice-pe", "AA:BB:CC:DD:EE:FF", psk2[:])
		}()
		_, err := DialNoiseClient(c1, psk1[:])
		if !errors.Is(err, ErrHandshakeRejected) {
			t.Fatalf("expected ErrHandshakeRejected for mismatched PSK, got %v", err)
		}
	})
}

func TestAudioServerStreamingAndBargeInAbort(t *testing.T) {
	srv, err := StartAudioServer("127.0.0.1:0", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	// Streaming + Finish
	stream, streamURL := srv.NewStream(24000)
	go func() {
		time.Sleep(20 * time.Millisecond)
		stream.WritePCM([]byte{1, 2, 3, 4})
		stream.WritePCM([]byte{5, 6, 7, 8})
		stream.Finish()
	}()

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(streamURL)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("Content-Type") != "audio/wav" {
		t.Fatalf("unexpected Content-Type: %q", resp.Header.Get("Content-Type"))
	}
	if len(data) != 44+8 {
		t.Fatalf("expected 52 bytes WAV+PCM, got %d", len(data))
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		t.Fatalf("invalid WAV header")
	}
	if binary.LittleEndian.Uint32(data[24:28]) != 24000 {
		t.Fatalf("expected 24000Hz header")
	}
	if !bytes.Equal(data[44:], []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("unexpected PCM payload: %v", data[44:])
	}

	// Abort stops an in-flight stream immediately without waiting for Finish.
	abortStream, abortURL := srv.NewStream(24000)
	go func() {
		time.Sleep(25 * time.Millisecond)
		abortStream.WritePCM([]byte{9, 10})
		time.Sleep(25 * time.Millisecond)
		abortStream.Abort()
	}()
	resp2, err := client.Get(abortURL)
	if err != nil {
		t.Fatal(err)
	}
	data2, err := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(data2) < 44 {
		t.Fatalf("expected at least 44 byte WAV header before abort, got %d", len(data2))
	}
}

func TestClientHandshakeAndVoiceLoop(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	receivedStop := make(chan MediaPlayerCommandRequest, 1)
	receivedEvent := make(chan VoiceAssistantEventResponse, 4)

	go func() {
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		fc := NewPlaintextFrameConn(conn)

		// Hello
		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != MsgHelloRequest {
			return
		}
		_ = fc.WritePacket(Packet{Type: MsgHelloResponse, Payload: (HelloResponse{Name: "voice-pe", APIVersionMajor: 1, APIVersionMinor: 10}).Encode()})

		// Connect
		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != MsgConnectRequest {
			return
		}
		_ = fc.WritePacket(Packet{Type: MsgConnectResponse, Payload: (ConnectResponse{}).Encode()})

		// DeviceInfo
		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != MsgDeviceInfoRequest {
			return
		}
		_ = fc.WritePacket(Packet{Type: MsgDeviceInfoResponse, Payload: (DeviceInfoResponse{Name: "voice-pe", Model: "Voice PE"}).Encode()})

		// ListEntities
		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != MsgListEntitiesRequest {
			return
		}
		_ = fc.WritePacket(Packet{Type: MsgListEntitiesMediaPlayerResponse, Payload: (ListEntitiesMediaPlayerResponse{ObjectID: "speaker", Key: 42, Name: "Speaker"}).Encode()})
		_ = fc.WritePacket(Packet{Type: MsgListEntitiesDoneResponse})

		// SubscribeVoiceAssistant
		if pkt, perr := fc.ReadPacket(); perr != nil || pkt.Type != MsgSubscribeVoiceAssistantRequest {
			return
		}

		// Simulate wake-word request & audio chunk from hardware.
		_ = fc.WritePacket(Packet{Type: MsgVoiceAssistantRequest, Payload: (VoiceAssistantRequest{Start: true, WakeWordPhrase: "Okay Nabu"}).Encode()})
		_ = fc.WritePacket(Packet{Type: MsgVoiceAssistantAudio, Payload: (VoiceAssistantAudio{Data: []byte{1, 2, 3, 4}}).Encode()})

		for {
			pkt, rerr := fc.ReadPacket()
			if rerr != nil {
				return
			}
			switch pkt.Type {
			case MsgVoiceAssistantEventResponse:
				if ev, derr := DecodeVoiceAssistantEventResponse(pkt.Payload); derr == nil {
					receivedEvent <- ev
				}
			case MsgMediaPlayerCommandRequest:
				if cmd, derr := DecodeMediaPlayerCommandRequest(pkt.Payload); derr == nil {
					receivedStop <- cmd
				}
			case MsgPingRequest:
				_ = fc.WritePacket(Packet{Type: MsgPingResponse})
			}
		}
	}()

	reqCh := make(chan VoiceAssistantRequest, 1)
	audCh := make(chan VoiceAssistantAudio, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Connect(ctx, ClientConfig{
		Address:        ln.Addr().String(),
		PingInterval:   5 * time.Second,
		OnVoiceRequest: func(req VoiceAssistantRequest) { reqCh <- req },
		OnVoiceAudio:   func(aud VoiceAssistantAudio) { audCh <- aud },
	})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	if key, ok := client.MediaPlayerKey(); !ok || key != 42 {
		t.Fatalf("expected media player key 42, got %d (%v)", key, ok)
	}
	runErr := make(chan error, 1)
	go func() { runErr <- client.Run(ctx) }()

	select {
	case req := <-reqCh:
		if !req.Start || req.WakeWordPhrase != "Okay Nabu" {
			t.Fatalf("unexpected VoiceAssistantRequest: %+v", req)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for VoiceAssistantRequest")
	}

	select {
	case aud := <-audCh:
		if !bytes.Equal(aud.Data, []byte{1, 2, 3, 4}) {
			t.Fatalf("unexpected audio: %+v", aud)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for VoiceAssistantAudio")
	}

	if err := client.SendVoiceEvent(VoiceAssistantEventResponse{EventType: VoiceEventSTTStart}); err != nil {
		t.Fatal(err)
	}
	if err := client.StopMediaPlayer(); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-receivedEvent:
		if ev.EventType != VoiceEventSTTStart {
			t.Fatalf("expected STTStart event, got %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for VoiceAssistantEventResponse")
	}

	select {
	case cmd := <-receivedStop:
		if cmd.Key != 42 || !cmd.HasCommand || cmd.Command != MediaPlayerCommandStop {
			t.Fatalf("unexpected media player command: %+v", cmd)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for StopMediaPlayer")
	}
}
