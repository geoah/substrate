package esphome

import (
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

type Client struct {
	streaming bool
	wire      *FrameConn
	key       uint32
	MAC       string
}

type Audio struct {
	Data []byte
	End  bool
}

type Handler interface {
	VoiceRequest(start, wakeWord bool) error
	Microphone(Audio)
	Speaker(PlayerState)
}

func (c *Client) send(kind uint32, payload []byte) error {
	return c.wire.WritePacket(Packet{Type: kind, Payload: payload})
}

// Devices can ping or disconnect even during entity discovery.
func (c *Client) next() (Packet, error) {
	for {
		if c.streaming {
			if err := c.wire.conn.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
				return Packet{}, err
			}
		}
		p, err := c.wire.ReadPacket()
		if err != nil {
			return Packet{}, err
		}
		switch p.Type {
		case pingRequest:
			if err := c.send(pingResponse, nil); err != nil {
				return Packet{}, err
			}
		case pingResponse:
		case disconnectRequest:
			_ = c.send(disconnectResponse, nil)
			return Packet{}, io.EOF
		default:
			return p, nil
		}
	}
}

func (c *Client) exchange(request uint32, b []byte, response uint32) (Packet, error) {
	if err := c.send(request, b); err != nil {
		return Packet{}, err
	}
	p, err := c.next()
	if err == nil && p.Type != response {
		return Packet{}, fmt.Errorf("esphome: expected message %d, got %d", response, p.Type)
	}
	return p, err
}

// Open subscribes to a modern native API connection. ESPHome 2026.1
// retired the password exchange. Encryption, when enabled, precedes Hello.
func Open(conn net.Conn, psk []byte) (*Client, error) {
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return nil, err
	}
	var wire *FrameConn
	if len(psk) == 0 {
		wire = NewPlaintextFrameConn(conn)
	} else {
		var err error
		wire, err = DialNoiseClient(conn, psk)
		if err != nil {
			return nil, err
		}
	}
	c := &Client{wire: wire}
	hello := number(number(str(nil, 1, "substrate-voice-pe"), 2, 1), 3, 10)
	if _, err := c.exchange(helloRequest, hello, helloResponse); err != nil {
		return nil, err
	}
	info, err := c.exchange(deviceInfoRequest, nil, deviceInfoResponse)
	if err != nil {
		return nil, err
	}
	meta, err := fields(info.Payload)
	if err != nil {
		return nil, err
	}
	c.MAC = string(meta[3].data)
	if err := c.send(listEntitiesRequest, nil); err != nil {
		return nil, err
	}
	for {
		p, err := c.next()
		if err != nil {
			return nil, err
		}
		if p.Type == listEntitiesDone {
			break
		}
		if p.Type == listMediaPlayer && c.key == 0 {
			f, err := fields(p.Payload)
			if err != nil {
				return nil, err
			}
			c.key = uint32(f[2].value)
		}
	}
	if c.key == 0 {
		return nil, errors.New("esphome: device advertised no media player")
	}
	if err := c.send(subscribeStates, nil); err != nil {
		return nil, err
	}
	// Subscribe with the API_AUDIO flag.
	if err := c.send(subscribeVoiceAssistant, number(number(nil, 1, 1), 2, 1)); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) Serve(h Handler) error {
	c.streaming = true
	conn := c.wire.conn
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := c.send(pingRequest, nil); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	for {
		p, err := c.next()
		if err != nil {
			return err
		}
		switch p.Type {
		case voiceRequest, voiceAudio, mediaPlayerState:
		default:
			continue
		}
		f, err := fields(p.Payload)
		if err != nil {
			return err
		}
		switch p.Type {
		case voiceRequest:
			// Some firmware only sets the USE_WAKE_WORD flag, some sends a phrase.
			if err := h.VoiceRequest(f[1].value != 0, f[3].value&2 != 0 || len(f[5].data) > 0); err != nil {
				return err
			}
		case voiceAudio:
			h.Microphone(Audio{Data: f[1].data, End: f[2].value != 0})
		case mediaPlayerState:
			if f[1].value == uint64(c.key) {
				h.Speaker(PlayerState(f[2].value))
			}
		}
	}
}
