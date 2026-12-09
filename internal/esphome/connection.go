package esphome

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"
)

// ClientConfig configures a connection to an ESPHome Voice PE device (:6053).
type ClientConfig struct {
	Address        string
	Password       string
	PSKBase64      string
	ClientInfo     string
	PingInterval   time.Duration
	Logger         *slog.Logger
	OnVoiceRequest func(VoiceAssistantRequest)
	OnVoiceAudio   func(VoiceAssistantAudio)
	OnAnnounceDone func()
}

// Client manages one authenticated session against an ESPHome device.
type Client struct {
	cfg            ClientConfig
	fc             *FrameConn
	deviceInfo     DeviceInfoResponse
	mediaPlayerKey uint32
	hasMediaPlayer bool

	mu     sync.Mutex
	closed bool
	doneCh chan struct{}
}

// Connect dials the ESPHome device, completes Noise/password authentication,
// discovers any media player entity for barge-in stop, and subscribes to Voice
// Assistant audio streams.
func Connect(ctx context.Context, cfg ClientConfig) (*Client, error) {
	if cfg.Address == "" {
		return nil, errors.New("esphome: device address is required")
	}
	if cfg.ClientInfo == "" {
		cfg.ClientInfo = "substrate-voice-pe"
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = 20 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	addr := NormalizeAddress(cfg.Address)
	dialer := net.Dialer{Timeout: 10 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("esphome: dial %s: %w", addr, err)
	}

	var fc *FrameConn
	if cfg.PSKBase64 != "" {
		psk, derr := DecodePSK(cfg.PSKBase64)
		if derr != nil {
			_ = rawConn.Close()
			return nil, derr
		}
		fc, err = DialNoiseClient(rawConn, psk)
		if err != nil {
			_ = rawConn.Close()
			return nil, err
		}
	} else {
		fc = NewPlaintextFrameConn(rawConn)
	}

	c := &Client{
		cfg:    cfg,
		fc:     fc,
		doneCh: make(chan struct{}),
	}
	doneWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = c.Close()
		case <-doneWatch:
		}
	}()
	herr := c.handshake()
	close(doneWatch)
	if herr != nil {
		_ = c.Close()
		return nil, herr
	}
	return c, nil
}

// DeviceInfo returns the DeviceInfoResponse returned by the device.
func (c *Client) DeviceInfo() DeviceInfoResponse {
	return c.deviceInfo
}

// MediaPlayerKey returns the discovered media player entity key, if present.
func (c *Client) MediaPlayerKey() (uint32, bool) {
	return c.mediaPlayerKey, c.hasMediaPlayer
}

// Done is closed when the ESPHome TCP session ends.
func (c *Client) Done() <-chan struct{} {
	return c.doneCh
}

// Close closes the underlying connection.
func (c *Client) Close() error {
	c.mu.Lock()
	already := c.closed
	c.closed = true
	c.mu.Unlock()
	if already {
		return nil
	}
	return c.fc.Close()
}

// SendPacket sends one encoded Native API packet to the ESPHome device.
func (c *Client) SendPacket(msgType uint32, payload []byte) error {
	return c.fc.WritePacket(Packet{Type: msgType, Payload: payload})
}

// SendVoiceResponse acknowledges or rejects a VoiceAssistantRequest.
func (c *Client) SendVoiceResponse(resp VoiceAssistantResponse) error {
	return c.SendPacket(MsgVoiceAssistantResponse, resp.Encode())
}

// SendVoiceEvent updates the Voice PE LED ring / pipeline state and data.
func (c *Client) SendVoiceEvent(ev VoiceAssistantEventResponse) error {
	return c.SendPacket(MsgVoiceAssistantEventResponse, ev.Encode())
}

// StopMediaPlayer stops the Voice PE speaker immediately on barge-in if a
// media player entity was discovered.
func (c *Client) StopMediaPlayer() error {
	if !c.hasMediaPlayer {
		return nil
	}
	req := MediaPlayerCommandRequest{
		Key:        c.mediaPlayerKey,
		HasCommand: true,
		Command:    MediaPlayerCommandStop,
	}
	return c.SendPacket(MsgMediaPlayerCommandRequest, req.Encode())
}

// Announce triggers a proactive Voice PE chime / announcement.
func (c *Client) Announce(req VoiceAssistantAnnounceRequest) error {
	return c.SendPacket(MsgVoiceAssistantAnnounceRequest, req.Encode())
}

// Run serves keepalive pings and dispatches inbound packets until ctx cancels
// or the device disconnects.
func (c *Client) Run(ctx context.Context) error {
	defer close(c.doneCh)
	defer func() { _ = c.Close() }()

	pingDone := make(chan struct{})
	defer close(pingDone)
	go func() {
		ticker := time.NewTicker(c.cfg.PingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = c.Close()
				return
			case <-pingDone:
				return
			case <-ticker.C:
				if err := c.SendPacket(MsgPingRequest, nil); err != nil {
					_ = c.Close()
					return
				}
			}
		}
	}()

	for {
		pkt, err := c.fc.ReadPacket()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		switch pkt.Type {
		case MsgPingRequest:
			if err := c.SendPacket(MsgPingResponse, nil); err != nil {
				return err
			}
		case MsgDisconnectRequest:
			_ = c.SendPacket(MsgDisconnectResponse, nil)
			return nil
		case MsgVoiceAssistantRequest:
			req, derr := DecodeVoiceAssistantRequest(pkt.Payload)
			if derr != nil {
				c.cfg.Logger.Warn("esphome invalid voice request", "err", derr)
				continue
			}
			if c.cfg.OnVoiceRequest != nil {
				c.cfg.OnVoiceRequest(req)
			}
		case MsgVoiceAssistantAudio:
			aud, derr := DecodeVoiceAssistantAudio(pkt.Payload)
			if derr != nil {
				c.cfg.Logger.Warn("esphome invalid voice audio", "err", derr)
				continue
			}
			if c.cfg.OnVoiceAudio != nil {
				c.cfg.OnVoiceAudio(aud)
			}
		case MsgVoiceAssistantAnnounceFinished:
			if c.cfg.OnAnnounceDone != nil {
				c.cfg.OnAnnounceDone()
			}
		}
	}
}

func (c *Client) handshake() error {
	// 1. HelloRequest -> HelloResponse.
	hello := HelloRequest{
		ClientInfo:      c.cfg.ClientInfo,
		APIVersionMajor: 1,
		APIVersionMinor: 10,
	}
	if err := c.SendPacket(MsgHelloRequest, hello.Encode()); err != nil {
		return fmt.Errorf("esphome: send hello: %w", err)
	}
	respPkt, err := c.readExpected(MsgHelloResponse)
	if err != nil {
		return fmt.Errorf("esphome: wait hello response: %w", err)
	}
	if _, derr := DecodeHelloResponse(respPkt.Payload); derr != nil {
		return derr
	}

	// 2. ConnectRequest -> ConnectResponse.
	if err := c.SendPacket(MsgConnectRequest, (ConnectRequest{Password: c.cfg.Password}).Encode()); err != nil {
		return fmt.Errorf("esphome: send connect: %w", err)
	}
	connPkt, err := c.readExpected(MsgConnectResponse)
	if err != nil {
		return fmt.Errorf("esphome: wait connect response: %w", err)
	}
	connResp, err := DecodeConnectResponse(connPkt.Payload)
	if err != nil {
		return err
	}
	if connResp.InvalidPassword {
		return errors.New("esphome: invalid password")
	}

	// 3. DeviceInfoRequest -> DeviceInfoResponse.
	if err := c.SendPacket(MsgDeviceInfoRequest, nil); err != nil {
		return fmt.Errorf("esphome: send device info: %w", err)
	}
	infoPkt, err := c.readExpected(MsgDeviceInfoResponse)
	if err != nil {
		return fmt.Errorf("esphome: wait device info: %w", err)
	}
	info, err := DecodeDeviceInfoResponse(infoPkt.Payload)
	if err != nil {
		return err
	}
	c.deviceInfo = info

	// 4. ListEntitiesRequest -> discover media player entity key.
	if err := c.SendPacket(MsgListEntitiesRequest, nil); err != nil {
		return fmt.Errorf("esphome: send list entities: %w", err)
	}
	for {
		pkt, rerr := c.fc.ReadPacket()
		if rerr != nil {
			return fmt.Errorf("esphome: read list entities: %w", rerr)
		}
		if pkt.Type == MsgListEntitiesDoneResponse {
			break
		}
		if pkt.Type == MsgListEntitiesMediaPlayerResponse && !c.hasMediaPlayer {
			mp, merr := DecodeListEntitiesMediaPlayerResponse(pkt.Payload)
			if merr == nil && mp.Key != 0 {
				c.mediaPlayerKey = mp.Key
				c.hasMediaPlayer = true
			}
		}
	}

	// 5. SubscribeVoiceAssistantRequest with API audio streaming flag.
	sub := SubscribeVoiceAssistantRequest{
		Subscribe: true,
		Flags:     SubscribeVoiceAssistantAPIAudio,
	}
	if err := c.SendPacket(MsgSubscribeVoiceAssistantRequest, sub.Encode()); err != nil {
		return fmt.Errorf("esphome: subscribe voice assistant: %w", err)
	}
	return nil
}

func (c *Client) readExpected(want uint32) (Packet, error) {
	for {
		pkt, err := c.fc.ReadPacket()
		if err != nil {
			return Packet{}, err
		}
		switch pkt.Type {
		case want:
			return pkt, nil
		case MsgPingRequest:
			_ = c.SendPacket(MsgPingResponse, nil)
		case MsgDisconnectRequest:
			_ = c.SendPacket(MsgDisconnectResponse, nil)
			return Packet{}, errors.New("esphome: peer disconnected during handshake")
		}
	}
}
