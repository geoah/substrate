// Package esphome implements a pure-Go client for ESPHome's Native API (:6053)
// and Voice Assistant audio bridge for Home Assistant Voice Preview Edition
// hardware, requiring no Home Assistant server, CGO, protoc, or ffmpeg.
package esphome

import (
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
)

const (
	preamblePlaintext byte = 0x00
	preambleNoise     byte = 0x01

	noiseProtocolName = "Noise_NNpsk0_25519_ChaChaPoly_SHA256"
	noisePrologue     = "NoiseAPIInit\x00\x00"
	maxNoiseFrameSize = 65535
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

// FrameConn reads and writes ESPHome Native API packets over either plaintext
// (0x00) or Noise_NNpsk0_25519_ChaChaPoly_SHA256 encrypted (0x01) framing.
type FrameConn struct {
	conn net.Conn

	writeMu sync.Mutex
	readMu  sync.Mutex

	noise    bool
	sendCS   *noiseCipherState
	recvCS   *noiseCipherState
	nodeName string
	nodeMAC  string
}

// NodeName returns the node name advertised in the Noise ServerHello, if any.
func (fc *FrameConn) NodeName() string {
	return fc.nodeName
}

// NodeMAC returns the MAC address advertised in the Noise ServerHello, if any.
func (fc *FrameConn) NodeMAC() string {
	return fc.nodeMAC
}

// IsEncrypted reports whether the connection uses Noise transport encryption.
func (fc *FrameConn) IsEncrypted() bool {
	return fc.noise
}

// Close closes the underlying network connection.
func (fc *FrameConn) Close() error {
	return fc.conn.Close()
}

// NewPlaintextFrameConn wraps conn in ESPHome plaintext Native API framing.
func NewPlaintextFrameConn(conn net.Conn) *FrameConn {
	return &FrameConn{conn: conn}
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

// DialNoiseClient performs the ESPHome Noise_NNpsk0_25519_ChaChaPoly_SHA256
// client handshake over conn using the 32-byte PSK and returns an encrypted
// FrameConn ready for API traffic.
func DialNoiseClient(conn net.Conn, psk []byte) (*FrameConn, error) {
	if len(psk) != 32 {
		return nil, ErrInvalidPSK
	}

	// Step 1: ClientHello (0x01 + 2B length 0).
	if err := writeNoiseRawFrame(conn, nil); err != nil {
		return nil, fmt.Errorf("esphome: write noise client hello: %w", err)
	}

	// Step 2: ServerHello: [0x01 chosenProto][serverName\0][mac\0]
	hello, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, fmt.Errorf("esphome: read noise server hello: %w", err)
	}
	if len(hello) < 1 || hello[0] != 0x01 {
		return nil, fmt.Errorf("%w: unsupported noise protocol version", ErrHandshakeRejected)
	}
	nodeName, nodeMAC := parseServerHelloMeta(hello[1:])

	// Step 3: Initialize Noise_NNpsk0 symmetric state.
	hs, err := newNoiseHandshakeState(true, psk)
	if err != nil {
		return nil, err
	}

	// Client -> Server: [0x00] + WriteMessage(nil) (ephemeral pub + 16B MAC).
	msg1, _, err := hs.writeMessage(nil)
	if err != nil {
		return nil, fmt.Errorf("esphome: build noise handshake message: %w", err)
	}
	frame1 := make([]byte, 1+len(msg1))
	frame1[0] = 0x00
	copy(frame1[1:], msg1)
	if err := writeNoiseRawFrame(conn, frame1); err != nil {
		return nil, fmt.Errorf("esphome: send noise handshake message: %w", err)
	}

	// Server -> Client: [0x00] + server handshake response.
	resp, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, fmt.Errorf("esphome: read noise handshake response: %w", err)
	}
	if len(resp) < 1 || resp[0] != 0x00 {
		msg := ""
		if len(resp) > 1 {
			msg = string(resp[1:])
		}
		return nil, fmt.Errorf("%w: %s", ErrHandshakeRejected, msg)
	}
	_, done, err := hs.readMessage(resp[1:])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandshakeRejected, err)
	}
	if !done {
		return nil, fmt.Errorf("%w: incomplete handshake", ErrHandshakeRejected)
	}

	sendCS, recvCS, err := hs.split()
	if err != nil {
		return nil, err
	}
	return &FrameConn{
		conn:     conn,
		noise:    true,
		sendCS:   sendCS,
		recvCS:   recvCS,
		nodeName: nodeName,
		nodeMAC:  nodeMAC,
	}, nil
}

// AcceptNoiseServer performs the responder side of ESPHome's Noise_NNpsk0
// handshake (primarily used by protocol round-trip tests and local servers).
func AcceptNoiseServer(conn net.Conn, nodeName, nodeMAC string, psk []byte) (*FrameConn, error) {
	if len(psk) != 32 {
		return nil, ErrInvalidPSK
	}
	helloReq, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, err
	}
	_ = helloReq

	meta := make([]byte, 0, 1+len(nodeName)+1+len(nodeMAC)+1)
	meta = append(meta, 0x01)
	meta = append(meta, nodeName...)
	meta = append(meta, 0x00)
	meta = append(meta, nodeMAC...)
	meta = append(meta, 0x00)
	if err := writeNoiseRawFrame(conn, meta); err != nil {
		return nil, err
	}

	hs, err := newNoiseHandshakeState(false, psk)
	if err != nil {
		return nil, err
	}
	frame1, err := readNoiseRawFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(frame1) < 1 || frame1[0] != 0x00 {
		return nil, ErrHandshakeRejected
	}
	if _, _, err := hs.readMessage(frame1[1:]); err != nil {
		_ = writeNoiseRawFrame(conn, append([]byte{0x01}, err.Error()...))
		return nil, fmt.Errorf("%w: %w", ErrHandshakeRejected, err)
	}
	msg2, done, err := hs.writeMessage(nil)
	if err != nil || !done {
		return nil, ErrHandshakeRejected
	}
	frame2 := make([]byte, 1+len(msg2))
	frame2[0] = 0x00
	copy(frame2[1:], msg2)
	if err := writeNoiseRawFrame(conn, frame2); err != nil {
		return nil, err
	}
	recvCS, sendCS, err := hs.split()
	if err != nil {
		return nil, err
	}
	return &FrameConn{
		conn:     conn,
		noise:    true,
		sendCS:   sendCS,
		recvCS:   recvCS,
		nodeName: nodeName,
		nodeMAC:  nodeMAC,
	}, nil
}

// WritePacket writes one Packet using the active framing mode.
func (fc *FrameConn) WritePacket(pkt Packet) error {
	fc.writeMu.Lock()
	defer fc.writeMu.Unlock()

	if !fc.noise {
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

	sealed := fc.sendCS.encrypt(inner)
	return writeNoiseRawFrame(fc.conn, sealed)
}

// ReadPacket reads the next Packet from the underlying connection.
func (fc *FrameConn) ReadPacket() (Packet, error) {
	fc.readMu.Lock()
	defer fc.readMu.Unlock()

	if !fc.noise {
		var pre [1]byte
		if _, err := io.ReadFull(fc.conn, pre[:]); err != nil {
			return Packet{}, err
		}
		if pre[0] != preamblePlaintext {
			return Packet{}, fmt.Errorf("esphome: expected plaintext preamble 0x00, got 0x%02x", pre[0])
		}
		length, err := readVarintByteByByte(fc.conn)
		if err != nil {
			return Packet{}, fmt.Errorf("esphome: read packet length: %w", err)
		}
		msgType, err := readVarintByteByByte(fc.conn)
		if err != nil {
			return Packet{}, fmt.Errorf("esphome: read packet type: %w", err)
		}
		if length > 16<<20 {
			return Packet{}, fmt.Errorf("esphome: packet too large (%d bytes)", length)
		}
		payload := make([]byte, length)
		if length > 0 {
			if _, err := io.ReadFull(fc.conn, payload); err != nil {
				return Packet{}, fmt.Errorf("esphome: read packet payload: %w", err)
			}
		}
		return Packet{Type: uint32(msgType), Payload: payload}, nil
	}

	sealed, err := readNoiseRawFrame(fc.conn)
	if err != nil {
		return Packet{}, err
	}
	inner, err := fc.recvCS.decrypt(sealed)
	if err != nil {
		return Packet{}, fmt.Errorf("esphome: decrypt packet: %w", err)
	}
	if len(inner) < 4 {
		return Packet{}, fmt.Errorf("esphome: decrypted packet too short (%d bytes)", len(inner))
	}
	msgType := uint32(binary.BigEndian.Uint16(inner[0:2]))
	msgLen := int(binary.BigEndian.Uint16(inner[2:4]))
	if len(inner) < 4+msgLen {
		return Packet{}, fmt.Errorf("esphome: decrypted packet length mismatch (%d < %d)", len(inner)-4, msgLen)
	}
	payload := make([]byte, msgLen)
	copy(payload, inner[4:4+msgLen])
	return Packet{Type: msgType, Payload: payload}, nil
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

func parseServerHelloMeta(b []byte) (name, mac string) {
	idx0 := -1
	for i, c := range b {
		if c == 0 {
			idx0 = i
			break
		}
	}
	if idx0 < 0 {
		return string(b), ""
	}
	name = string(b[:idx0])
	rest := b[idx0+1:]
	for i, c := range rest {
		if c == 0 {
			return name, string(rest[:i])
		}
	}
	return name, string(rest)
}

func readVarintByteByByte(r io.Reader) (uint64, error) {
	var x uint64
	var s uint
	var b [1]byte
	for i := range 10 {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, err
		}
		if b[0] < 0x80 {
			if i == 9 && b[0] > 1 {
				return 0, errors.New("varint overflow")
			}
			return x | uint64(b[0])<<s, nil
		}
		x |= uint64(b[0]&0x7f) << s
		s += 7
	}
	return 0, errors.New("varint overflow")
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

// --- Minimal Noise_NNpsk0_25519_ChaChaPoly_SHA256 implementation ---

type noiseCipherState struct {
	aead cipher.AEAD
	has  bool
	n    uint64
}

func (cs *noiseCipherState) initializeKey(k []byte) error {
	if len(k) == 0 {
		cs.aead = nil
		cs.has = false
		cs.n = 0
		return nil
	}
	aead, err := chacha20poly1305.New(k)
	if err != nil {
		return err
	}
	cs.aead = aead
	cs.has = true
	cs.n = 0
	return nil
}

func (cs *noiseCipherState) nonce() []byte {
	var n [12]byte
	binary.LittleEndian.PutUint64(n[4:], cs.n)
	return n[:]
}

func (cs *noiseCipherState) encryptWithAd(ad, plaintext []byte) []byte {
	if !cs.has {
		return append([]byte(nil), plaintext...)
	}
	out := cs.aead.Seal(nil, cs.nonce(), plaintext, ad)
	cs.n++
	return out
}

func (cs *noiseCipherState) decryptWithAd(ad, ciphertext []byte) ([]byte, error) {
	if !cs.has {
		return append([]byte(nil), ciphertext...), nil
	}
	out, err := cs.aead.Open(nil, cs.nonce(), ciphertext, ad)
	if err != nil {
		return nil, err
	}
	cs.n++
	return out, nil
}

func (cs *noiseCipherState) encrypt(plaintext []byte) []byte {
	return cs.encryptWithAd(nil, plaintext)
}

func (cs *noiseCipherState) decrypt(ciphertext []byte) ([]byte, error) {
	return cs.decryptWithAd(nil, ciphertext)
}

type noiseSymmetricState struct {
	cs noiseCipherState
	ck [32]byte
	h  [32]byte
}

func newNoiseSymmetricState(protocolName string) *noiseSymmetricState {
	var ss noiseSymmetricState
	if len(protocolName) <= 32 {
		copy(ss.h[:], protocolName)
	} else {
		ss.h = sha256.Sum256([]byte(protocolName))
	}
	ss.ck = ss.h
	return &ss
}

func (ss *noiseSymmetricState) mixHash(data []byte) {
	sum := sha256.New()
	sum.Write(ss.h[:])
	sum.Write(data)
	copy(ss.h[:], sum.Sum(nil))
}

func (ss *noiseSymmetricState) mixKey(ikm []byte) error {
	r := hkdf.New(sha256.New, ikm, ss.ck[:], nil)
	var out [64]byte
	if _, err := io.ReadFull(r, out[:]); err != nil {
		return err
	}
	copy(ss.ck[:], out[:32])
	return ss.cs.initializeKey(out[32:64])
}

func (ss *noiseSymmetricState) mixKeyAndHash(psk []byte) error {
	r := hkdf.New(sha256.New, psk, ss.ck[:], nil)
	var out [96]byte
	if _, err := io.ReadFull(r, out[:]); err != nil {
		return err
	}
	copy(ss.ck[:], out[:32])
	ss.mixHash(out[32:64])
	return ss.cs.initializeKey(out[64:96])
}

func (ss *noiseSymmetricState) encryptAndHash(plaintext []byte) []byte {
	ct := ss.cs.encryptWithAd(ss.h[:], plaintext)
	ss.mixHash(ct)
	return ct
}

func (ss *noiseSymmetricState) decryptAndHash(ciphertext []byte) ([]byte, error) {
	pt, err := ss.cs.decryptWithAd(ss.h[:], ciphertext)
	if err != nil {
		return nil, err
	}
	ss.mixHash(ciphertext)
	return pt, nil
}

func (ss *noiseSymmetricState) split() (*noiseCipherState, *noiseCipherState, error) {
	r := hkdf.New(sha256.New, nil, ss.ck[:], nil)
	var out [64]byte
	if _, err := io.ReadFull(r, out[:]); err != nil {
		return nil, nil, err
	}
	c1 := &noiseCipherState{}
	c2 := &noiseCipherState{}
	if err := c1.initializeKey(out[:32]); err != nil {
		return nil, nil, err
	}
	if err := c2.initializeKey(out[32:64]); err != nil {
		return nil, nil, err
	}
	return c1, c2, nil
}

type noiseHandshakeState struct {
	ss        *noiseSymmetricState
	initiator bool
	turn      int
	ePriv     [32]byte
	ePub      [32]byte
	rePub     [32]byte
}

func newNoiseHandshakeState(initiator bool, psk []byte) (*noiseHandshakeState, error) {
	ss := newNoiseSymmetricState(noiseProtocolName)
	ss.mixHash([]byte(noisePrologue))
	if err := ss.mixKeyAndHash(psk); err != nil {
		return nil, err
	}
	return &noiseHandshakeState{
		ss:        ss,
		initiator: initiator,
	}, nil
}

func (hs *noiseHandshakeState) writeMessage(payload []byte) ([]byte, bool, error) {
	switch hs.turn {
	case 0:
		if !hs.initiator {
			return nil, false, errors.New("noise: responder cannot send message 0")
		}
		if _, err := io.ReadFull(rand.Reader, hs.ePriv[:]); err != nil {
			return nil, false, err
		}
		pub, err := curve25519.X25519(hs.ePriv[:], curve25519.Basepoint)
		if err != nil {
			return nil, false, err
		}
		copy(hs.ePub[:], pub)
		hs.ss.mixHash(hs.ePub[:])
		if err := hs.ss.mixKey(hs.ePub[:]); err != nil {
			return nil, false, err
		}
		ct := hs.ss.encryptAndHash(payload)
		hs.turn = 1
		out := make([]byte, 32+len(ct))
		copy(out[:32], hs.ePub[:])
		copy(out[32:], ct)
		return out, false, nil

	case 1:
		if hs.initiator {
			return nil, false, errors.New("noise: initiator cannot send message 1")
		}
		if _, err := io.ReadFull(rand.Reader, hs.ePriv[:]); err != nil {
			return nil, false, err
		}
		pub, err := curve25519.X25519(hs.ePriv[:], curve25519.Basepoint)
		if err != nil {
			return nil, false, err
		}
		copy(hs.ePub[:], pub)
		hs.ss.mixHash(hs.ePub[:])
		if err := hs.ss.mixKey(hs.ePub[:]); err != nil {
			return nil, false, err
		}
		dh, err := curve25519.X25519(hs.ePriv[:], hs.rePub[:])
		if err != nil {
			return nil, false, err
		}
		if err := hs.ss.mixKey(dh); err != nil {
			return nil, false, err
		}
		ct := hs.ss.encryptAndHash(payload)
		hs.turn = 2
		out := make([]byte, 32+len(ct))
		copy(out[:32], hs.ePub[:])
		copy(out[32:], ct)
		return out, true, nil

	default:
		return nil, false, errors.New("noise: handshake already finished")
	}
}

func (hs *noiseHandshakeState) readMessage(message []byte) ([]byte, bool, error) {
	switch hs.turn {
	case 0:
		if hs.initiator {
			return nil, false, errors.New("noise: initiator cannot read message 0")
		}
		if len(message) < 32 {
			return nil, false, errors.New("noise: short handshake message")
		}
		copy(hs.rePub[:], message[:32])
		hs.ss.mixHash(hs.rePub[:])
		if err := hs.ss.mixKey(hs.rePub[:]); err != nil {
			return nil, false, err
		}
		pt, err := hs.ss.decryptAndHash(message[32:])
		if err != nil {
			return nil, false, err
		}
		hs.turn = 1
		return pt, false, nil

	case 1:
		if !hs.initiator {
			return nil, false, errors.New("noise: responder cannot read message 1")
		}
		if len(message) < 32 {
			return nil, false, errors.New("noise: short handshake response")
		}
		copy(hs.rePub[:], message[:32])
		hs.ss.mixHash(hs.rePub[:])
		if err := hs.ss.mixKey(hs.rePub[:]); err != nil {
			return nil, false, err
		}
		dh, err := curve25519.X25519(hs.ePriv[:], hs.rePub[:])
		if err != nil {
			return nil, false, err
		}
		if err := hs.ss.mixKey(dh); err != nil {
			return nil, false, err
		}
		pt, err := hs.ss.decryptAndHash(message[32:])
		if err != nil {
			return nil, false, err
		}
		hs.turn = 2
		return pt, true, nil

	default:
		return nil, false, errors.New("noise: handshake already finished")
	}
}

func (hs *noiseHandshakeState) split() (*noiseCipherState, *noiseCipherState, error) {
	return hs.ss.split()
}
