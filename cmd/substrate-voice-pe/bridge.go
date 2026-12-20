package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/esphome"
)

const defaultAgent = "substrate.reamde.dev/assistant/moss"

type config struct {
	endpoint, token, agent          string
	host, deviceID, voice, timezone string
	psk                             []byte
	listen, advertise               string
	retry, idle                     time.Duration
	gain                            float64
}

func (cfg *config) configure(server, key string) error {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("set SUBSTRATE_URL to the Substrate server's HTTPS base URL")
	}
	switch {
	case u.Scheme == "https":
		u.Scheme = "wss"
	case u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()):
		u.Scheme = "ws"
	default:
		return errors.New("use HTTPS for Substrate outside localhost")
	}
	if strings.TrimSpace(cfg.token) == "" || strings.TrimSpace(cfg.host) == "" {
		return errors.New("SUBSTRATE_TOKEN and ESPHOME_HOST are required")
	}
	if cfg.idle <= 0 || cfg.retry <= 0 || !(cfg.gain >= 1 && cfg.gain <= 128) {
		return errors.New("set positive timeouts and a mic gain between 1 and 128")
	}
	if key != "" {
		cfg.psk, err = esphome.DecodePSK(key)
		if err != nil {
			return err
		}
	}
	cfg.endpoint = u.JoinPath("api/v1/substrate.reamde.dev/core/agent", url.PathEscape(cfg.agent), "voice").String()
	cfg.host = strings.TrimSpace(cfg.host)
	if _, _, err := net.SplitHostPort(cfg.host); err != nil {
		cfg.host = net.JoinHostPort(strings.Trim(cfg.host, "[]"), "6053")
	}
	if cfg.advertise != "" {
		host, err := url.Parse("http://" + strings.TrimPrefix(strings.TrimSuffix(cfg.advertise, "/"), "http://"))
		if err != nil || host.Hostname() == "" || host.User != nil || host.Path != "" || host.RawQuery != "" || host.Fragment != "" {
			return errors.New("VOICE_PE_HTTP_ADVERTISE must be a reachable LAN host or host:port")
		}
		cfg.advertise = host.Host
	}
	return nil
}

func (cfg config) run(ctx context.Context) error {
	// A scoped IPv6 link-local address chosen for a .local name cannot be
	// used in a URL on another device. Use IPv4 for hostnames.
	network := "tcp4"
	host, _, err := net.SplitHostPort(cfg.host)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		if ip.IsLinkLocalUnicast() {
			return errors.New("use an address reachable without an interface zone")
		}
		network = "tcp6"
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	for ctx.Err() == nil {
		conn, err := dialer.DialContext(ctx, network, cfg.host)
		if err == nil {
			err = cfg.serve(ctx, conn)
			var op *net.OpError
			if errors.As(err, &op) && op.Op == "listen" {
				return err
			}
		}
		if ctx.Err() != nil {
			break
		}
		slog.Warn("Voice PE unavailable, retrying", "err", err)
		select {
		case <-ctx.Done():
		case <-time.After(cfg.retry):
		}
	}
	return nil
}

func (cfg config) serve(ctx context.Context, conn net.Conn) error {
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	device, err := esphome.Open(conn, cfg.psk)
	if err != nil {
		return fmt.Errorf("open ESPHome native API: %w", err)
	}
	cfg.deviceID = cmp.Or(cfg.deviceID, device.MAC, cfg.host)
	listener, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return fmt.Errorf("listen for Voice PE playback: %w", err)
	}
	// Use the route to this device even when the host has a VPN. A bridged
	// container can explicitly advertise the published port on the LAN.
	host := cfg.advertise
	if host == "" {
		listenIP := listener.Addr().(*net.TCPAddr).IP
		if listenIP.IsUnspecified() {
			listenIP = conn.LocalAddr().(*net.TCPAddr).IP
		}
		host = listenIP.String()
	}
	if _, _, err := net.SplitHostPort(host); err != nil {
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	}
	audio := &player{baseURL: "http://" + host, peer: conn.RemoteAddr().(*net.TCPAddr).IP}
	server := &http.Server{Handler: audio, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second}
	go func() {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("Voice PE playback listener failed", "err", err)
			_ = conn.Close()
		}
	}()
	defer func() { _ = server.Close() }()
	b := &bridge{ctx: ctx, cfg: cfg, device: device, player: audio}
	defer b.stop()
	slog.Info("Voice PE ready, click the center button to talk", "playback", audio.baseURL)
	return device.Serve(b)
}

// Only the ESPHome read loop changes active. Finish the old session's final
// device command before accepting a new start, even on a quick double toggle.
type bridge struct {
	ctx    context.Context
	cfg    config
	device *esphome.Client
	player *player
	active *session
}

func (b *bridge) stop() {
	if b.active != nil {
		b.active.cancel()
		<-b.active.done
		b.active = nil
	}
}

func (b *bridge) VoiceRequest(start, wakeWord bool) error {
	if wakeWord && start {
		if b.active == nil || b.active.ctx.Err() != nil {
			return b.device.End()
		}
		return nil
	}
	b.stop()
	if !start {
		return nil
	}
	if err := b.device.Start(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(b.ctx)
	s := &session{
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		output: output{device: b.device, player: b.player},
		epoch:  1, gain: micGain{limit: b.cfg.gain},
		mic:    make(chan esphome.Audio, 320), // ~10 seconds at 32 ms per frame during cold startup
		states: make(chan esphome.PlayerState, 16),
	}
	b.active = s
	go s.run(b.cfg)
	return nil
}

func (b *bridge) Microphone(audio esphome.Audio) {
	s := b.active
	if s == nil || s.ctx.Err() != nil {
		return
	}
	select {
	case s.mic <- audio:
	default:
		slog.Warn("microphone queue full, stopping live voice")
		s.cancel()
	}
}

func (b *bridge) Speaker(state esphome.PlayerState) {
	s := b.active
	if s == nil || s.ctx.Err() != nil {
		return
	}
	select {
	case s.states <- state:
	default:
		slog.Warn("speaker queue full, stopping live voice")
		s.cancel()
	}
}
