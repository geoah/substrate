package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/esphome"
	"github.com/geoah/substrate/internal/substrate"
)

// The server opens a provider WebSocket and waits for its ready event
// before replying. Both Gemini and Soniox allow 15 seconds for each step.
// Cover both, plus the bridge dial and thread setup, with one deadline.
const (
	startupBudget    = 45 * time.Second
	micFrameDuration = 32 * time.Millisecond
	startupFrames    = int(startupBudget/micFrameDuration) + 1
)

type session struct {
	output
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	mic    chan esphome.Audio
	states chan esphome.PlayerState
	ws     *websocket.Conn
	epoch  uint32
	gain   micGain
}

func (s *session) run(cfg config) {
	defer close(s.done)
	slog.Info("Starting live conversation")
	err := s.connect(cfg)
	failed := err != nil && s.ctx.Err() == nil
	s.cancel()
	// On a rejected or canceled start, release queued microphone packets
	// even if the next button click is hours away.
	for len(s.mic) > 0 {
		<-s.mic
	}
	s.interrupt()
	if failed {
		slog.Error("Live session failed", "error", err)
		_ = s.device.ReportError()
	}
	_ = s.device.End()
	slog.Info("Live conversation ended")
}

func (s *session) connect(cfg config) error {
	started := time.Now()
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	ws, resp, err := dialer.DialContext(s.ctx, cfg.endpoint, http.Header{"Authorization": {"Bearer " + cfg.token}})
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		if resp != nil {
			return fmt.Errorf("live voice WebSocket returned HTTP %d", resp.StatusCode)
		}
		return err
	}
	s.ws = ws
	defer ws.Close()
	stop := context.AfterFunc(s.ctx, func() { _ = ws.Close() })
	defer stop()
	ws.SetReadLimit(1 << 20)
	_ = ws.SetReadDeadline(started.Add(startupBudget))
	if err := s.control(struct {
		Type string `json:"type"`
		substrate.VoiceSessionRequest
	}{Type: "session.start", VoiceSessionRequest: substrate.VoiceSessionRequest{
		Codec: "pcm16", DeviceID: cfg.deviceID, Timezone: cfg.timezone, Voice: cfg.voice, ProactiveSpeech: false,
	}}); err != nil {
		return err
	}
	var ready struct {
		Type   string
		Code   string
		Reason string
		substrate.VoiceSessionReady
	}
	if err := ws.ReadJSON(&ready); err != nil {
		return fmt.Errorf("starting live voice: %w", err)
	}
	if ready.Type != "session.ready" {
		return fmt.Errorf("live voice session rejected by Substrate (code %q, reason %q)", ready.Code, ready.Reason)
	}
	if ready.Codec != "pcm16" || ready.SampleRateIn != 16000 || ready.SampleRateOut != sampleRate {
		return errors.New("unsupported live audio format")
	}
	_ = ws.SetReadDeadline(time.Time{})
	slog.Info("Live voice connected", "wire", ready.Wire, "model", ready.Model, "startup_ms", time.Since(started).Milliseconds(), "queued_frames", len(s.mic))
	return s.converse(cfg.idle)
}

func (s *session) control(message any) error {
	_ = s.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return s.ws.WriteJSON(message)
}

func (s *session) microphone(audio esphome.Audio) error {
	if len(audio.Data)%2 != 0 {
		return errors.New("incomplete microphone sample")
	}
	if len(audio.Data) > 0 {
		s.gain.apply(audio.Data)
		frame := substrate.EncodeVoiceFrame(substrate.FrameKindPCM16, s.epoch, audio.Data)
		_ = s.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := s.ws.WriteMessage(websocket.BinaryMessage, frame); err != nil {
			return err
		}
	}
	if audio.End {
		return s.control(map[string]string{"type": "audio.end"})
	}
	return nil
}

type serverFrame struct {
	kind int
	data []byte
	err  error
}

func (s *session) readFrames(frames chan<- serverFrame) {
	for {
		kind, data, err := s.ws.ReadMessage()
		select {
		case <-s.ctx.Done():
			return
		case frames <- serverFrame{kind, data, err}:
		}
		if err != nil {
			return
		}
	}
}

// One loop owns the WebSocket writer, the current epoch and the speaker
// queue. Raw microphone packets arrive even in silence, so only conversation
// events and playback count toward the local inactivity limit.
func (s *session) converse(timeout time.Duration) error {
	frames := make(chan serverFrame)
	go s.readFrames(frames)
	idle := time.NewTimer(timeout)
	defer idle.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-idle.C:
			slog.Info("Live voice idle timeout")
			return nil
		case audio := <-s.mic:
			if err := s.microphone(audio); err != nil {
				return err
			}
		case state := <-s.states:
			drained, err := s.state(state)
			if err != nil {
				return err
			}
			if drained != nil {
				idle.Reset(timeout)
				if err := s.position(drained.durationMS(), false); err != nil {
					return err
				}
			}
		case <-tick.C:
			if err := s.reportPlayback(); err != nil {
				return err
			}
		case frame := <-frames:
			if frame.err != nil {
				return frame.err
			}
			if frame.kind == websocket.BinaryMessage {
				kind, epoch, pcm, err := substrate.DecodeVoiceFrame(frame.data)
				if err != nil || kind != substrate.FrameKindPCM16 || len(pcm) == 0 || len(pcm)%2 != 0 {
					return errors.New("invalid PCM16 voice frame")
				}
				if epoch < s.epoch {
					continue
				}
				if epoch > s.epoch {
					s.interrupt()
					s.epoch = epoch
				}
				if err := s.enqueue(pcm); err != nil {
					return err
				}
				idle.Reset(timeout)
				continue
			}
			var event struct {
				Type  string
				Epoch uint32
				Fatal bool
			}
			if err := json.Unmarshal(frame.data, &event); err != nil {
				return err
			}
			if event.Epoch != 0 && event.Epoch < s.epoch {
				continue
			}
			slog.Debug("Live voice event", "type", event.Type, "epoch", event.Epoch)
			switch event.Type {
			case "turn.interrupted":
				// The event already carries the new epoch. The first audio
				// at that exact epoch belongs to the next response.
				s.interrupt()
				s.epoch = max(s.epoch, event.Epoch)
			case "turn.complete":
				s.finish()
			case "session.ended":
				return s.drain()
			case "error":
				if event.Fatal {
					return errors.New("live voice ended with a Substrate error")
				}
				slog.Warn("Substrate reported a nonfatal voice error")
			case "transcript.user", "transcript.assistant", "moss.working", "moss.progress":
				idle.Reset(timeout)
			}
		}
	}
}

func (s *session) reportPlayback() error {
	if len(s.replies) == 0 {
		return nil
	}
	first := s.replies[0]
	if first.started.IsZero() {
		if time.Since(first.sent) > 10*time.Second {
			return errors.New("no playback on Voice PE, check the HTTP port")
		}
		return nil
	}
	played := min(time.Since(first.started).Milliseconds(), first.durationMS())
	return s.position(played, true)
}

func (s *session) position(ms int64, playing bool) error {
	return s.control(map[string]any{"type": "playback.position", "epoch": s.epoch, "playedMs": ms, "playing": playing})
}

// The agent can end a session immediately after sending a spoken goodbye. Drop
// mic input and let the last announcement play unless the button stops it.
func (s *session) drain() error {
	s.finish()
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for len(s.replies) > 0 {
		select {
		case <-s.ctx.Done():
			return nil
		case <-timer.C:
			return errors.New("timed out waiting for Voice PE playback")
		case <-s.mic:
		case state := <-s.states:
			if _, err := s.state(state); err != nil {
				return err
			}
		}
	}
	return nil
}
