// Package esphome implements the subset of the ESPHome native API used by the
// Voice Preview Edition bridge.
package esphome

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/flynn/noise"
)

const (
	preamblePlaintext byte = 0
	preambleNoise     byte = 1
	maxNoiseFrameSize      = 65535
	maxPacketSize          = 65535
)

var (
	// ErrInvalidPSK reports a malformed or wrong-length base64 Noise PSK.
	ErrInvalidPSK = errors.New("esphome: invalid base64 32-byte Noise PSK")
	// ErrHandshakeRejected reports that the peer rejected the Noise handshake.
	ErrHandshakeRejected = errors.New("esphome: noise handshake rejected")
)

// Packet represents one decoded ESPHome Native API protobuf packet.
type Packet struct {
	Type    uint32
	Payload []byte
}

// One reader owns the connection. Keepalive and the live voice session
// share one writer, including the sequence state of encrypted packets.
type FrameConn struct {
	conn           net.Conn
	reader         *bufio.Reader
	writeMu        sync.Mutex
	sendCS, recvCS *noise.CipherState
}

func NewPlaintextFrameConn(conn net.Conn) *FrameConn {
	return &FrameConn{conn: conn, reader: bufio.NewReader(conn)}
}

// DecodePSK decodes a base64-encoded 32-byte ESPHome API encryption key.
func DecodePSK(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, ErrInvalidPSK
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(encoded); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, ErrInvalidPSK
}

func handshake(initiator bool, psk []byte) (*noise.HandshakeState, error) {
	return noise.NewHandshakeState(noise.Config{
		CipherSuite:           noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:               noise.HandshakeNN,
		Initiator:             initiator,
		Prologue:              []byte("NoiseAPIInit\x00\x00"),
		PresharedKey:          psk,
		PresharedKeyPlacement: 0,
	})
}

// DialNoiseClient wraps a connection using the native API's optional encryption.
// A failed handshake never falls back to plaintext.
func DialNoiseClient(conn net.Conn, psk []byte) (*FrameConn, error) {
	if len(psk) != 32 {
		return nil, ErrInvalidPSK
	}
	if err := writeNoiseRawFrame(conn, nil); err != nil {
		return nil, err
	}
	hello, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(hello) == 0 || hello[0] != 1 {
		return nil, ErrHandshakeRejected
	}
	hs, err := handshake(true, psk)
	if err != nil {
		return nil, err
	}
	msg, _, _, err := hs.WriteMessage([]byte{0}, nil)
	if err != nil {
		return nil, err
	}
	if err = writeNoiseRawFrame(conn, msg); err != nil {
		return nil, err
	}
	resp, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(resp) < 1 || resp[0] != 0 {
		return nil, ErrHandshakeRejected
	}
	_, send, recv, err := hs.ReadMessage(nil, resp[1:])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandshakeRejected, err)
	}
	return &FrameConn{conn: conn, sendCS: send, recvCS: recv}, nil
}

// WritePacket writes one Packet using the active framing mode.
func (fc *FrameConn) WritePacket(pkt Packet) error {
	fc.writeMu.Lock()
	defer fc.writeMu.Unlock()

	if err := fc.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	if len(pkt.Payload) > maxPacketSize || pkt.Type > 65535 {
		return errors.New("esphome: invalid outgoing packet")
	}
	if fc.sendCS == nil {
		var hdr [1 + 2*binary.MaxVarintLen32]byte
		hdr[0] = preamblePlaintext
		n := 1
		n += binary.PutUvarint(hdr[n:], uint64(len(pkt.Payload)))
		n += binary.PutUvarint(hdr[n:], uint64(pkt.Type))

		buf := make([]byte, n+len(pkt.Payload))
		copy(buf[:n], hdr[:n])
		copy(buf[n:], pkt.Payload)
		return writeFull(fc.conn, buf)
	}

	inner := make([]byte, 4+len(pkt.Payload))
	binary.BigEndian.PutUint16(inner[0:2], uint16(pkt.Type))
	binary.BigEndian.PutUint16(inner[2:4], uint16(len(pkt.Payload)))
	copy(inner[4:], pkt.Payload)

	sealed, err := fc.sendCS.Encrypt(nil, nil, inner)
	if err != nil {
		return err
	}
	return writeNoiseRawFrame(fc.conn, sealed)
}

// ReadPacket reads the next Packet from the underlying connection.
func (fc *FrameConn) ReadPacket() (Packet, error) {
	if fc.recvCS == nil {
		var pre [1]byte
		if _, err := io.ReadFull(fc.reader, pre[:]); err != nil {
			return Packet{}, err
		}
		if pre[0] != preamblePlaintext {
			return Packet{}, fmt.Errorf("esphome: expected plaintext preamble 0x00, got 0x%02x", pre[0])
		}
		length, err := binary.ReadUvarint(fc.reader)
		if err != nil {
			return Packet{}, fmt.Errorf("esphome: read packet length: %w", err)
		}
		msgType, err := binary.ReadUvarint(fc.reader)
		if err != nil {
			return Packet{}, fmt.Errorf("esphome: read packet type: %w", err)
		}
		if length > maxPacketSize || msgType > 65535 {
			return Packet{}, fmt.Errorf("esphome: packet too large (%d bytes)", length)
		}
		payload := make([]byte, length)
		if length > 0 {
			if _, err := io.ReadFull(fc.reader, payload); err != nil {
				return Packet{}, fmt.Errorf("esphome: read packet payload: %w", err)
			}
		}
		return Packet{Type: uint32(msgType), Payload: payload}, nil
	}

	sealed, err := readNoiseRawFrame(fc.conn)
	if err != nil {
		return Packet{}, err
	}
	inner, err := fc.recvCS.Decrypt(nil, nil, sealed)
	if err != nil {
		return Packet{}, fmt.Errorf("esphome: decrypt packet: %w", err)
	}
	if len(inner) < 4 {
		return Packet{}, fmt.Errorf("esphome: decrypted packet too short (%d bytes)", len(inner))
	}
	msgType := uint32(binary.BigEndian.Uint16(inner[0:2]))
	msgLen := int(binary.BigEndian.Uint16(inner[2:4]))
	if len(inner) != 4+msgLen {
		return Packet{}, fmt.Errorf("esphome: decrypted packet length mismatch (%d != %d)", len(inner)-4, msgLen)
	}
	return Packet{Type: msgType, Payload: inner[4:]}, nil
}

func writeNoiseRawFrame(w io.Writer, payload []byte) error {
	if len(payload) > maxNoiseFrameSize {
		return fmt.Errorf("esphome: noise frame exceeds %d bytes", maxNoiseFrameSize)
	}
	buf := make([]byte, 3+len(payload))
	buf[0] = preambleNoise
	binary.BigEndian.PutUint16(buf[1:3], uint16(len(payload)))
	copy(buf[3:], payload)
	return writeFull(w, buf)
}

func readNoiseRawFrame(r io.Reader) ([]byte, error) {
	var hdr [3]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[0] != preambleNoise {
		return nil, fmt.Errorf("esphome: expected noise preamble 0x01, got 0x%02x", hdr[0])
	}
	n := int(binary.BigEndian.Uint16(hdr[1:3]))
	if n == 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}
