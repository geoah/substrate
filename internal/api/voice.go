package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/substrate"
)

const (
	voiceTicketTTL      = 30 * time.Second
	voiceTicketMaxCount = 4096
	voiceWSPingEvery    = 25 * time.Second
	voiceWSReadMaxBytes = 1 << 20 // 1 MiB max audio/control frame
	voiceStartDeadline  = 10 * time.Second
)

type voiceTicketEntry struct {
	secret    string
	expiresAt time.Time
}

type voiceTicketStore struct {
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]voiceTicketEntry
}

func newVoiceTicketStore(now func() time.Time) *voiceTicketStore {
	if now == nil {
		now = time.Now
	}
	return &voiceTicketStore{
		now:     now,
		entries: map[string]voiceTicketEntry{},
	}
}

func (s *voiceTicketStore) issue(secret string) (substrate.VoiceTicket, error) {
	if secret == "" {
		return substrate.VoiceTicket{}, substrate.ErrAuth
	}
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return substrate.VoiceTicket{}, err
	}
	tok := base64.RawURLEncoding.EncodeToString(raw[:])
	now := s.now()
	exp := now.Add(voiceTicketTTL)

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) >= voiceTicketMaxCount {
		for k, e := range s.entries {
			if !now.Before(e.expiresAt) {
				delete(s.entries, k)
			}
		}
		if len(s.entries) >= voiceTicketMaxCount {
			for k := range s.entries {
				delete(s.entries, k)
				break
			}
		}
	}
	s.entries[tok] = voiceTicketEntry{secret: secret, expiresAt: exp}
	return substrate.VoiceTicket{Ticket: tok, ExpiresAt: exp}, nil
}

func (s *voiceTicketStore) consume(ticket string) (string, bool) {
	if ticket == "" {
		return "", false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[ticket]
	if !ok {
		return "", false
	}
	delete(s.entries, ticket)
	if !now.Before(entry.expiresAt) {
		return "", false
	}
	return entry.secret, true
}

func (h *handler) postVoiceTicket(w http.ResponseWriter, r *http.Request) {
	secret := bearerSecret(r)
	if secret == "" {
		writeError(w, http.StatusUnauthorized, codeAuth, "missing bearer token")
		return
	}
	ticket, err := h.voiceTickets.issue(secret)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ticket)
}

func (h *handler) getVoiceCapabilities(w http.ResponseWriter, r *http.Request) {
	caps, err := DatasetFrom(r.Context()).VoiceCapabilities(r.Context())
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	if caps.Agents == nil {
		caps.Agents = []substrate.VoiceAgentCapability{}
	}
	writeJSON(w, http.StatusOK, caps)
}

func (h *handler) requireVoiceWSAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret := bearerSecret(r)
		hadCred := secret != ""
		if secret == "" {
			if ticket := r.URL.Query().Get("ticket"); ticket != "" {
				hadCred = true
				if s, ok := h.voiceTickets.consume(ticket); ok {
					secret = s
				}
			}
		}
		if secret == "" {
			msg := "missing bearer token or ticket"
			if hadCred {
				msg = "invalid or expired voice ticket"
			}
			h.writeAuthFailure(w, r, http.StatusUnauthorized, codeAuth, msg, nil, hadCred)
			return
		}
		ctx, status, code, msg, cause := h.authenticateSecret(r, secret)
		if ctx == nil {
			h.writeAuthFailure(w, r, status, code, msg, cause, true)
			return
		}
		if !h.completeDoorCheck(w, r, ctx, doorRules) {
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *handler) voiceWSUpgrader() websocket.Upgrader {
	return websocket.Upgrader{
		ReadBufferSize:  8192,
		WriteBufferSize: 8192,
		CheckOrigin: func(r *http.Request) bool {
			return h.allowedVoiceWSOrigin(r)
		},
	}
}

func (h *handler) allowedVoiceWSOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	hostOnly := u.Hostname()
	if strings.EqualFold(hostOnly, "localhost") || hostOnly == "127.0.0.1" || hostOnly == "::1" {
		return true
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if h.publicURL != "" {
		if pub, err := url.Parse(h.publicURL); err == nil && strings.EqualFold(u.Host, pub.Host) {
			return true
		}
	}
	return false
}

type voiceClientControlFrame struct {
	Type        string                      `json:"type"`
	ThreadID    string                      `json:"threadId,omitempty"`
	NewThread   bool                        `json:"newThread,omitempty"`
	Timezone    string                      `json:"timezone,omitempty"`
	Voice       string                      `json:"voice,omitempty"`
	Codec       string                      `json:"codec,omitempty"`
	DeviceID    string                      `json:"deviceId,omitempty"`
	ClientTools []substrate.VoiceClientTool `json:"clientTools,omitempty"`
	Context     map[string]any              `json:"context,omitempty"`
}

func (h *handler) wsAgentVoice(w http.ResponseWriter, r *http.Request) {
	upgrader := h.voiceWSUpgrader()
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	conn.SetReadLimit(voiceWSReadMaxBytes)

	var writeMu sync.Mutex
	writeJSONFrame := func(v any) error {
		b, merr := json.Marshal(v)
		if merr != nil {
			return merr
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.TextMessage, b)
	}
	writeRawText := func(b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.TextMessage, b)
	}
	writeBinary := func(b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.BinaryMessage, b)
	}
	writePing := func() error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.PingMessage, nil)
	}

	_ = conn.SetReadDeadline(time.Now().Add(voiceStartDeadline))
	msgType, raw, err := conn.ReadMessage()
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	if msgType != websocket.TextMessage {
		_ = writeJSONFrame(map[string]any{"type": "error", "message": "expected session.start JSON text frame", "fatal": true})
		return
	}
	var start voiceClientControlFrame
	if err := json.Unmarshal(raw, &start); err != nil {
		_ = writeJSONFrame(map[string]any{"type": "error", "message": "invalid session.start JSON", "fatal": true})
		return
	}
	if start.Type != "" && start.Type != "session.start" {
		_ = writeJSONFrame(map[string]any{"type": "error", "message": "first message must be session.start", "fatal": true})
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if h.draining != nil {
		go func() {
			select {
			case <-h.draining:
				cancel()
			case <-ctx.Done():
			}
		}()
	}

	ds := DatasetFrom(ctx)
	actor := ActorFrom(ctx)
	agentName := pathParam(r, "name")

	session, err := ds.OpenVoiceSession(ctx, actor, agentName, substrate.VoiceSessionRequest{
		ThreadID:    start.ThreadID,
		NewThread:   start.NewThread,
		Timezone:    start.Timezone,
		Voice:       start.Voice,
		Codec:       start.Codec,
		DeviceID:    start.DeviceID,
		ClientTools: start.ClientTools,
		Context:     start.Context,
	})
	if err != nil {
		_ = writeJSONFrame(map[string]any{"type": "error", "message": err.Error(), "fatal": true})
		return
	}
	defer func() { _ = session.Close() }()

	ready := session.Ready()
	if err := writeJSONFrame(map[string]any{
		"type":          "session.ready",
		"sessionId":     ready.SessionID,
		"threadId":      ready.ThreadID,
		"agent":         ready.Agent,
		"voice":         ready.Voice,
		"codec":         ready.Codec,
		"sampleRateIn":  ready.SampleRateIn,
		"sampleRateOut": ready.SampleRateOut,
		"resumed":       ready.Resumed,
	}); err != nil {
		return
	}

	// Lease watcher cancels the live session promptly if its token revokes.
	lease := leaseFrom(ctx)
	if lease != nil {
		go func() {
			sigCh := ds.WatchSignal(ctx)
			tick := time.NewTicker(15 * time.Second)
			defer tick.Stop()
			for {
				var every time.Duration
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					every = 15 * time.Second
				case _, ok := <-sigCh:
					if !ok {
						sigCh = nil
					}
					every = 0
				}
				if lerr := lease.alive(ctx, every); lerr != nil {
					code := codeUnavailable
					if errors.Is(lerr, substrate.ErrAuth) {
						code = codeAuth
					}
					_ = writeJSONFrame(map[string]any{"type": "error", "code": code, "message": lerr.Error(), "fatal": true})
					cancel()
					return
				}
			}
		}()
	}

	var wg sync.WaitGroup
	wg.Add(2)

	// Outbound writer: forwards audio binary frames and JSON events from session + pings.
	go func() {
		defer wg.Done()
		defer cancel()
		pingTick := time.NewTicker(voiceWSPingEvery)
		defer pingTick.Stop()
		evCh := session.Events()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pingTick.C:
				if err := writePing(); err != nil {
					return
				}
			case frame, ok := <-evCh:
				if !ok {
					return
				}
				if frame.Binary {
					wire := substrate.EncodeVoiceFrame(frame.Codec, frame.Epoch, frame.Payload)
					if err := writeBinary(wire); err != nil {
						return
					}
				} else if len(frame.JSON) > 0 {
					if err := writeRawText(frame.JSON); err != nil {
						return
					}
				}
			}
		}
	}()

	// Inbound reader: reads client PCM/ADPCM binary frames and JSON control commands.
	go func() {
		defer wg.Done()
		defer cancel()
		for {
			mt, data, rerr := conn.ReadMessage()
			if rerr != nil {
				return
			}
			switch mt {
			case websocket.BinaryMessage:
				codec, _, payload, derr := substrate.DecodeVoiceFrame(data)
				if derr != nil {
					_ = writeJSONFrame(map[string]any{"type": "error", "message": derr.Error()})
					continue
				}
				if serr := session.SendAudio(codec, payload); serr != nil && !errors.Is(serr, substrate.ErrVoiceSessionClosed) {
					_ = writeJSONFrame(map[string]any{"type": "error", "message": serr.Error()})
				}
			case websocket.TextMessage:
				var msg map[string]any
				if uerr := json.Unmarshal(data, &msg); uerr != nil {
					_ = writeJSONFrame(map[string]any{"type": "error", "message": "invalid control JSON"})
					continue
				}
				if cerr := session.SendControl(msg); cerr != nil && !errors.Is(cerr, substrate.ErrVoiceSessionClosed) {
					_ = writeJSONFrame(map[string]any{"type": "error", "message": cerr.Error()})
				}
			}
		}
	}()

	wg.Wait()
}

func (h *handler) wsVoiceControl(w http.ResponseWriter, r *http.Request) {
	upgrader := h.voiceWSUpgrader()
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	conn.SetReadLimit(64 << 10)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if h.draining != nil {
		go func() {
			select {
			case <-h.draining:
				cancel()
			case <-ctx.Done():
			}
		}()
	}

	deviceID := r.URL.Query().Get("deviceId")
	ds := DatasetFrom(ctx)
	evCh, subCancel, err := ds.SubscribeVoiceControl(ctx, ActorFrom(ctx), deviceID)
	if err != nil {
		b, _ := json.Marshal(map[string]any{"type": "error", "message": err.Error()})
		_ = conn.WriteMessage(websocket.TextMessage, b)
		return
	}
	defer subCancel()

	go func() {
		defer cancel()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	pingTick := time.NewTicker(voiceWSPingEvery)
	defer pingTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-pingTick.C:
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case ev, ok := <-evCh:
			if !ok {
				return
			}
			b, merr := json.Marshal(ev)
			if merr != nil {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
				return
			}
		}
	}
}
