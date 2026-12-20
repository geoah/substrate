package esphome

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"sync"
	"testing"
)

func acceptNoiseServer(conn net.Conn, nodeName, nodeMAC string, psk []byte) (*FrameConn, error) {
	if len(psk) != 32 {
		return nil, ErrInvalidPSK
	}
	helloReq, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(helloReq) != 0 {
		return nil, ErrHandshakeRejected
	}

	meta := make([]byte, 0, 1+len(nodeName)+1+len(nodeMAC)+1)
	meta = append(meta, 0x01)
	meta = append(meta, nodeName...)
	meta = append(meta, 0x00)
	meta = append(meta, nodeMAC...)
	meta = append(meta, 0x00)
	if err := writeNoiseRawFrame(conn, meta); err != nil {
		return nil, err
	}

	hs, err := handshake(false, psk)
	if err != nil {
		return nil, err
	}
	req, err := readNoiseRawFrame(conn)
	if err != nil || len(req) < 1 || req[0] != 0 {
		return nil, ErrHandshakeRejected
	}
	if _, _, _, err = hs.ReadMessage(nil, req[1:]); err != nil {
		_ = writeNoiseRawFrame(conn, []byte{1})
		return nil, ErrHandshakeRejected
	}
	resp, recv, send, err := hs.WriteMessage([]byte{0}, nil)
	if err != nil {
		return nil, err
	}
	if err = writeNoiseRawFrame(conn, resp); err != nil {
		return nil, err
	}
	return &FrameConn{conn: conn, sendCS: send, recvCS: recv}, nil
}

func TestPlaintextAndNoiseFraming(t *testing.T) {
	t.Run("Plaintext", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer func() { _ = c1.Close(); _ = c2.Close() }()
		fc1 := NewPlaintextFrameConn(c1)
		fc2 := NewPlaintextFrameConn(c2)

		errCh := make(chan error, 1)
		go func() {
			errCh <- fc1.WritePacket(Packet{Type: 106, Payload: []byte("pcm-bytes")})
		}()
		got, err := fc2.ReadPacket()
		if err != nil {
			t.Fatalf("ReadPacket failed: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("WritePacket failed: %v", err)
		}
		if got.Type != 106 || !bytes.Equal(got.Payload, []byte("pcm-bytes")) {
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
			serverFC, serverErr = acceptNoiseServer(c2, "voice-pe", "AA:BB:CC:DD:EE:FF", decoded)
		}()

		clientFC, err := DialNoiseClient(c1, decoded)
		wg.Wait()
		if err != nil || serverErr != nil {
			t.Fatalf("Noise handshake failed: client=%v server=%v", err, serverErr)
		}
		go func() {
			_ = clientFC.WritePacket(Packet{Type: 1, Payload: []byte("hello")})
		}()
		pkt, err := serverFC.ReadPacket()
		if err != nil || pkt.Type != 1 || string(pkt.Payload) != "hello" {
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
			_, _ = acceptNoiseServer(c2, "voice-pe", "AA:BB:CC:DD:EE:FF", psk2[:])
		}()
		_, err := DialNoiseClient(c1, psk1[:])
		if !errors.Is(err, ErrHandshakeRejected) {
			t.Fatalf("expected ErrHandshakeRejected for mismatched PSK, got %v", err)
		}
	})
}

func TestVoiceFieldsIgnoreNewerFieldsAndRejectTruncation(t *testing.T) {
	// A microphone message with an extra varint and an unknown bytes field.
	f, err := fields([]byte{10, 2, 123, 0, 16, 1, 48, 3, 58, 1, 4})
	if err != nil || !bytes.Equal(f[1].data, []byte{123, 0}) || f[2].value != 1 {
		t.Fatalf("audio fields: %+v, %v", f, err)
	}
	for _, bad := range [][]byte{{0}, {10, 2, 0}, {16, 128}, {21, 0, 0, 0}, {58, 2, 1}} {
		if _, err := fields(bad); err == nil {
			t.Errorf("accepted malformed packet %x", bad)
		}
	}
}
