package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/esphome"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	defaultAgent          = "substrate.reamde.dev/assistant/moss"
	defaultHTTPListen     = ":8095"
	defaultReconnectDelay = 3 * time.Second
)

// Config configures the standalone ESPHome Voice PE bridge.
type Config struct {
	SubstrateURL    string
	Token           string
	Agent           string
	VoicePEAddr     string
	ESPHomePassword string
	ESPHomePSK      string
	DeviceID        string
	Voice           string
	Timezone        string
	HTTPListen      string
	HTTPAdvertise   string
	ReconnectDelay  time.Duration
}

func (c Config) withDefaults() (Config, error) {
	c.SubstrateURL = strings.TrimRight(strings.TrimSpace(c.SubstrateURL), "/")
	c.Token = strings.TrimSpace(c.Token)
	c.Agent = strings.TrimSpace(c.Agent)
	c.VoicePEAddr = strings.TrimSpace(c.VoicePEAddr)
	c.HTTPListen = strings.TrimSpace(c.HTTPListen)
	c.HTTPAdvertise = strings.TrimSpace(c.HTTPAdvertise)

	if c.SubstrateURL == "" {
		return c, errors.New("substrate URL is required (--substrate-url or SUBSTRATE_URL)")
	}
	if c.Token == "" {
		return c, errors.New("substrate bearer token is required (--token or SUBSTRATE_TOKEN)")
	}
	if c.VoicePEAddr == "" {
		return c, errors.New("voice PE address is required (--voice-pe or ESPHOME_HOST)")
	}
	if c.Agent == "" {
		c.Agent = defaultAgent
	}
	if c.HTTPListen == "" {
		c.HTTPListen = defaultHTTPListen
	}
	if c.ReconnectDelay <= 0 {
		c.ReconnectDelay = defaultReconnectDelay
	}
	return c, nil
}

// Bridge links one ESPHome Voice PE device to Substrate live voice + control.
type Bridge struct {
	cfg      Config
	logger   *slog.Logger
	audioSrv *esphome.AudioServer

	mu         sync.Mutex
	client     *esphome.Client
	deviceID   string
	activeTurn *voiceTurn
}

type voiceTurn struct {
	bridge *Bridge
	client *esphome.Client
	wsMu   sync.Mutex
	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	readyCh chan error
	audioCh chan esphome.VoiceAssistantAudio

	epochMu  sync.Mutex
	epoch    uint32
	stream   *esphome.AudioStream
	streamEp uint32
}

// NewBridge builds a Bridge after validating configuration.
func NewBridge(cfg Config, logger *slog.Logger) (*Bridge, error) {
	norm, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Bridge{
		cfg:      norm,
		logger:   logger,
		deviceID: norm.DeviceID,
	}, nil
}

// Run starts the HTTP audio server, proactive control subscriber, and ESPHome
// reconnect loop until ctx cancels.
func (b *Bridge) Run(ctx context.Context) error {
	audioSrv, err := esphome.StartAudioServer(b.cfg.HTTPListen, "")
	if err != nil {
		return fmt.Errorf("start http audio server: %w", err)
	}
	defer func() { _ = audioSrv.Close() }()
	b.audioSrv = audioSrv

	if adv := normalizeAdvertiseURL(b.cfg.HTTPAdvertise, audioSrv.Port()); adv != "" {
		audioSrv.SetAdvertiseURL(adv)
	} else if ip, rerr := esphome.ResolveLocalAdvertiseHost(b.cfg.VoicePEAddr); rerr == nil && ip != "" {
		audioSrv.SetAdvertiseURL(fmt.Sprintf("http://%s", net.JoinHostPort(ip, fmt.Sprintf("%d", audioSrv.Port()))))
	}

	b.logger.Info("voice-pe audio server listening",
		"listen", audioSrv.ListenAddr().String(),
		"agent", b.cfg.Agent)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		b.runControlLoop(ctx)
	}()

	for {
		if ctx.Err() != nil {
			wg.Wait()
			return ctx.Err()
		}
		err := b.runDeviceOnce(ctx)
		if ctx.Err() != nil {
			wg.Wait()
			return ctx.Err()
		}
		b.logger.Warn("esphome connection ended; reconnecting", "err", err, "delay", b.cfg.ReconnectDelay.String())
		select {
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		case <-time.After(b.cfg.ReconnectDelay):
		}
	}
}

func normalizeAdvertiseURL(adv string, boundPort int) string {
	if adv == "" {
		return ""
	}
	if strings.HasPrefix(adv, "http://") || strings.HasPrefix(adv, "https://") {
		return strings.TrimRight(adv, "/")
	}
	if _, _, err := net.SplitHostPort(adv); err == nil {
		return "http://" + adv
	}
	if boundPort <= 0 {
		boundPort = 8095
	}
	return "http://" + net.JoinHostPort(strings.Trim(adv, "[]"), fmt.Sprintf("%d", boundPort))
}

func (b *Bridge) runDeviceOnce(ctx context.Context) error {
	var client *esphome.Client
	var err error
	client, err = esphome.Connect(ctx, esphome.ClientConfig{
		Address:   b.cfg.VoicePEAddr,
		Password:  b.cfg.ESPHomePassword,
		PSKBase64: b.cfg.ESPHomePSK,
		Logger:    b.logger,
		OnVoiceRequest: func(req esphome.VoiceAssistantRequest) {
			b.handleVoiceRequest(ctx, client, req)
		},
		OnVoiceAudio: func(aud esphome.VoiceAssistantAudio) {
			b.handleVoiceAudio(aud)
		},
	})
	if err != nil {
		return err
	}

	info := client.DeviceInfo()
	b.mu.Lock()
	b.client = client
	if b.deviceID == "" {
		switch {
		case info.MACAddress != "":
			b.deviceID = info.MACAddress
		case info.Name != "":
			b.deviceID = info.Name
		default:
			b.deviceID = b.cfg.VoicePEAddr
		}
	}
	devID := b.deviceID
	b.mu.Unlock()

	b.logger.Info("connected to ESPHome Voice PE",
		"device", info.Name,
		"model", info.Model,
		"device_id", devID)

	defer func() {
		b.closeActiveTurn("device disconnected")
		b.mu.Lock()
		if b.client == client {
			b.client = nil
		}
		b.mu.Unlock()
		_ = client.Close()
	}()

	return client.Run(ctx)
}

func (b *Bridge) currentClient() (*esphome.Client, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.client, b.deviceID
}

func (b *Bridge) closeActiveTurn(reason string) {
	b.mu.Lock()
	turn := b.activeTurn
	b.activeTurn = nil
	b.mu.Unlock()
	if turn != nil {
		turn.stop(reason)
	}
}

func (b *Bridge) handleVoiceRequest(rootCtx context.Context, client *esphome.Client, req esphome.VoiceAssistantRequest) {
	if !req.Start {
		b.mu.Lock()
		turn := b.activeTurn
		b.activeTurn = nil
		b.mu.Unlock()
		if turn != nil {
			_ = turn.sendJSON(map[string]any{"type": "barge_in"})
			_ = turn.sendJSON(map[string]any{"type": "session.end"})
			turn.stop("voice assistant stopped")
		}
		_ = client.StopMediaPlayer()
		_ = client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventRunEnd})
		return
	}

	b.closeActiveTurn("superseded by new wake turn")

	turnCtx, turnCancel := context.WithCancel(rootCtx)
	turn := &voiceTurn{
		bridge:  b,
		client:  client,
		ctx:     turnCtx,
		cancel:  turnCancel,
		readyCh: make(chan error, 1),
		audioCh: make(chan esphome.VoiceAssistantAudio, 128),
		epoch:   1,
	}

	b.mu.Lock()
	b.activeTurn = turn
	devID := b.deviceID
	b.mu.Unlock()

	go turn.start(devID)
}

func (b *Bridge) handleVoiceAudio(aud esphome.VoiceAssistantAudio) {
	b.mu.Lock()
	turn := b.activeTurn
	b.mu.Unlock()
	if turn == nil {
		return
	}
	select {
	case turn.audioCh <- aud:
	default:
		b.logger.Warn("dropping voice-pe mic frame because upstream buffer is full")
	}
}

func (t *voiceTurn) start(deviceID string) {
	defer t.stop("turn finished")

	wsURL, err := buildAgentVoiceWSURL(t.bridge.cfg.SubstrateURL, t.bridge.cfg.Agent)
	if err != nil {
		t.readyCh <- err
		_ = t.client.SendVoiceResponse(esphome.VoiceAssistantResponse{Error: true})
		return
	}

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+t.bridge.cfg.Token)
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, resp, err := dialer.DialContext(t.ctx, wsURL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.bridge.logger.Error("substrate voice websocket dial failed", "err", err)
		t.readyCh <- err
		_ = t.client.SendVoiceResponse(esphome.VoiceAssistantResponse{Error: true})
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventError})
		return
	}

	t.wsMu.Lock()
	t.ws = conn
	t.wsMu.Unlock()

	startReq := map[string]any{
		"type":  "session.start",
		"codec": "pcm16",
	}
	if deviceID != "" {
		startReq["deviceId"] = deviceID
	}
	if t.bridge.cfg.Voice != "" {
		startReq["voice"] = t.bridge.cfg.Voice
	}
	if t.bridge.cfg.Timezone != "" {
		startReq["timezone"] = t.bridge.cfg.Timezone
	}
	if err := t.sendJSON(startReq); err != nil {
		t.readyCh <- err
		_ = t.client.SendVoiceResponse(esphome.VoiceAssistantResponse{Error: true})
		return
	}

	ready, err := t.awaitReady(conn)
	if err != nil {
		t.bridge.logger.Error("substrate voice session start failed", "err", err)
		t.readyCh <- err
		_ = t.client.SendVoiceResponse(esphome.VoiceAssistantResponse{Error: true})
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventError})
		return
	}
	t.readyCh <- nil

	_ = t.client.SendVoiceResponse(esphome.VoiceAssistantResponse{Port: 0, Error: false})
	_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventRunStart})
	_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventSTTStart})

	t.bridge.logger.Info("voice turn started",
		"session_id", ready.SessionID,
		"thread_id", ready.ThreadID)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t.pumpInboundAudio()
	}()

	t.readSubstrateLoop(conn)
	wg.Wait()
}

func (t *voiceTurn) awaitReady(conn *websocket.Conn) (substrate.VoiceSessionReady, error) {
	for {
		mt, raw, err := conn.ReadMessage()
		if err != nil {
			return substrate.VoiceSessionReady{}, err
		}
		if mt != websocket.TextMessage {
			continue
		}
		var env struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			substrate.VoiceSessionReady
		}
		if uerr := json.Unmarshal(raw, &env); uerr != nil {
			continue
		}
		switch env.Type {
		case "session.ready":
			return env.VoiceSessionReady, nil
		case "error":
			return substrate.VoiceSessionReady{}, errors.New(env.Message)
		}
	}
}

func (t *voiceTurn) pumpInboundAudio() {
	for {
		select {
		case <-t.ctx.Done():
			return
		case aud, ok := <-t.audioCh:
			if !ok {
				return
			}
			if len(aud.Data) > 0 {
				t.epochMu.Lock()
				ep := t.epoch
				t.epochMu.Unlock()
				wire := substrate.EncodeVoiceFrame(substrate.FrameKindPCM16, ep, aud.Data)
				if err := t.sendBinary(wire); err != nil {
					return
				}
			}
			if aud.End {
				_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventSTTEnd})
				_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventIntentStart})
				if err := t.sendJSON(map[string]any{"type": "audio.end"}); err != nil {
					return
				}
			}
		}
	}
}

func (t *voiceTurn) readSubstrateLoop(conn *websocket.Conn) {
	for {
		mt, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		switch mt {
		case websocket.BinaryMessage:
			kind, ep, payload, derr := substrate.DecodeVoiceFrame(raw)
			if derr != nil || kind != substrate.FrameKindPCM16 || len(payload) == 0 {
				continue
			}
			t.handleOutputAudio(ep, payload)
		case websocket.TextMessage:
			t.handleTextEvent(raw)
		}
	}
}

func (t *voiceTurn) handleOutputAudio(epoch uint32, pcm []byte) {
	t.epochMu.Lock()
	if epoch < t.epoch {
		t.epochMu.Unlock()
		return
	}
	if epoch > t.epoch {
		t.epoch = epoch
	}
	stream := t.stream
	if stream == nil || t.streamEp != epoch {
		if stream != nil {
			stream.Finish()
			oldID := stream.ID()
			go func() {
				time.Sleep(15 * time.Second)
				t.bridge.audioSrv.RemoveStream(oldID)
			}()
		}
		var urlStr string
		stream, urlStr = t.bridge.audioSrv.NewStream(24000)
		t.stream = stream
		t.streamEp = epoch
		t.epochMu.Unlock()

		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{
			EventType: esphome.VoiceEventTTSEnd,
			Data:      []esphome.VoiceAssistantEventData{{Name: "url", Value: urlStr}},
		})
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventTTSStreamStart})
	} else {
		t.epochMu.Unlock()
	}
	stream.WritePCM(pcm)
}

func (t *voiceTurn) handleTextEvent(raw []byte) {
	var msg struct {
		Type   string `json:"type"`
		State  string `json:"state"`
		Epoch  uint32 `json:"epoch"`
		Fatal  bool   `json:"fatal"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	switch msg.Type {
	case "state":
		switch msg.State {
		case "listening":
			_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventSTTStart})
		case "thinking":
			_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventIntentProgress})
		case "speaking":
			_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventTTSStart})
		}
	case "moss.working", "moss.progress":
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventIntentProgress})
	case "turn.interrupted":
		t.interruptOutput(msg.Epoch)
	case "turn.complete", "turn.ended":
		t.finishOutput()
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventTTSStreamEnd})
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventRunEnd})
	case "session.ended":
		t.finishOutput()
		_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventRunEnd})
		t.cancel()
	case "error":
		if msg.Fatal {
			t.interruptOutput(0)
			_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventError})
			t.cancel()
		}
	}
}

func (t *voiceTurn) interruptOutput(evEpoch uint32) {
	t.epochMu.Lock()
	if evEpoch >= t.epoch {
		t.epoch = evEpoch + 1
	} else {
		t.epoch++
	}
	stream := t.stream
	t.stream = nil
	t.epochMu.Unlock()

	if stream != nil {
		stream.Abort()
		id := stream.ID()
		go func() {
			time.Sleep(15 * time.Second)
			t.bridge.audioSrv.RemoveStream(id)
		}()
	}
	_ = t.client.StopMediaPlayer()
	_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventTTSStreamEnd})
	_ = t.client.SendVoiceEvent(esphome.VoiceAssistantEventResponse{EventType: esphome.VoiceEventSTTStart})
}

func (t *voiceTurn) finishOutput() {
	t.epochMu.Lock()
	stream := t.stream
	t.stream = nil
	t.epochMu.Unlock()
	if stream != nil {
		stream.Finish()
		id := stream.ID()
		go func() {
			time.Sleep(30 * time.Second)
			t.bridge.audioSrv.RemoveStream(id)
		}()
	}
}

func (t *voiceTurn) stop(reason string) {
	_ = reason
	t.cancel()
	t.finishOutput()
	t.wsMu.Lock()
	ws := t.ws
	t.ws = nil
	t.wsMu.Unlock()
	if ws != nil {
		_ = ws.Close()
	}
	t.bridge.mu.Lock()
	if t.bridge.activeTurn == t {
		t.bridge.activeTurn = nil
	}
	t.bridge.mu.Unlock()
}

func (t *voiceTurn) sendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	t.wsMu.Lock()
	defer t.wsMu.Unlock()
	if t.ws == nil {
		return errors.New("websocket not connected")
	}
	_ = t.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return t.ws.WriteMessage(websocket.TextMessage, b)
}

func (t *voiceTurn) sendBinary(b []byte) error {
	t.wsMu.Lock()
	defer t.wsMu.Unlock()
	if t.ws == nil {
		return errors.New("websocket not connected")
	}
	_ = t.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return t.ws.WriteMessage(websocket.BinaryMessage, b)
}

func (b *Bridge) runControlLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if err := b.subscribeControlOnce(ctx); err != nil && ctx.Err() == nil {
			b.logger.Warn("voice control channel disconnected", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(b.cfg.ReconnectDelay):
		}
	}
}

func (b *Bridge) subscribeControlOnce(ctx context.Context) error {
	_, devID := b.currentClient()
	if devID == "" {
		devID = b.cfg.DeviceID
	}
	ctrlURL, err := buildControlWSURL(b.cfg.SubstrateURL, devID)
	if err != nil {
		return err
	}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+b.cfg.Token)
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, ctrlURL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	for {
		mt, raw, rerr := conn.ReadMessage()
		if rerr != nil {
			return rerr
		}
		if mt != websocket.TextMessage {
			continue
		}
		var ev substrate.VoiceControlEvent
		if uerr := json.Unmarshal(raw, &ev); uerr != nil || ev.Summary == "" {
			continue
		}
		b.handleControlEvent(ev)
	}
}

func (b *Bridge) handleControlEvent(ev substrate.VoiceControlEvent) {
	b.mu.Lock()
	client := b.client
	hasActive := b.activeTurn != nil
	b.mu.Unlock()
	if client == nil || hasActive {
		return
	}

	stream, mediaURL := b.audioSrv.NewStream(24000)
	stream.WritePCM(esphome.ChimePCM(24000))
	stream.Finish()
	go func() {
		time.Sleep(20 * time.Second)
		b.audioSrv.RemoveStream(stream.ID())
	}()

	startConversation := ev.Type == "approval.requested" ||
		ev.Type == "interaction.requested" ||
		ev.Kind == "approval" ||
		ev.Urgency == "high"

	if err := client.Announce(esphome.VoiceAssistantAnnounceRequest{
		MediaID:           mediaURL,
		Text:              ev.Summary,
		StartConversation: startConversation,
	}); err != nil {
		b.logger.Warn("voice-pe announce failed", "err", err)
	}
}

func httpToWSURL(baseURL string) (*url.URL, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	return u, nil
}

func buildAgentVoiceWSURL(baseURL, agentIdentity string) (string, error) {
	u, err := httpToWSURL(baseURL)
	if err != nil {
		return "", err
	}
	basePath := strings.TrimRight(u.Path, "/")
	escapedAgent := url.PathEscape(agentIdentity)
	u.RawPath = fmt.Sprintf("%s/api/v1/substrate.reamde.dev/core/agent/%s/voice", basePath, escapedAgent)
	u.Path = fmt.Sprintf("%s/api/v1/substrate.reamde.dev/core/agent/%s/voice", basePath, agentIdentity)
	return u.String(), nil
}

func buildControlWSURL(baseURL, deviceID string) (string, error) {
	u, err := httpToWSURL(baseURL)
	if err != nil {
		return "", err
	}
	basePath := strings.TrimRight(u.Path, "/")
	u.Path = basePath + "/api/v1/voice/control"
	if deviceID != "" {
		q := u.Query()
		q.Set("deviceId", deviceID)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}
