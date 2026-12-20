package main

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/esphome"
)

const sampleRate = 24000

// The Voice PE fetches announcements over the LAN. Bind each URL to a
// single GET from the connected peer. Never use a shared "current.wav" URL:
// a late fetch after an interruption could pick up the next reply.
type player struct {
	baseURL string
	peer    net.IP
	pending atomic.Pointer[reply]
}

type reply struct {
	path  string
	pcm   chan []byte
	abort chan struct{}

	// Only the session loop accesses the playback clock and turn boundary.
	finished      bool
	samples       int
	sent, started time.Time
}

func (p *player) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusOK)
		return
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	current := p.pending.Load()
	if r.Method != http.MethodGet || !p.peer.Equal(net.ParseIP(host)) || current == nil ||
		r.URL.Path != current.path || !p.pending.CompareAndSwap(current, nil) {
		http.NotFound(w, r)
		return
	}
	slog.Debug("Voice PE fetching reply")
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	control := http.NewResponseController(w)
	for data := wavHeader(); ; {
		// An interrupted stream can have both buffered PCM and a closed
		// abort channel. Never write a buffered chunk after cancellation.
		select {
		case <-current.abort:
			return
		default:
		}
		_ = control.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := w.Write(data); err != nil || control.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-current.abort:
			return
		case chunk, ok := <-current.pcm:
			if !ok {
				return
			}
			data = chunk
		}
	}
}

// ESPHome accepts an open-ended PCM WAV and drains it at HTTP EOF. The
// length fields must not suggest the file ends before the last sample.
func wavHeader() []byte {
	const length = 0x7ffff000
	b := []byte("RIFF....WAVEfmt ....\x01\x00\x01\x00........\x02\x00\x10\x00data....")
	binary.LittleEndian.PutUint32(b[4:], length+36)
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint32(b[24:], sampleRate)
	binary.LittleEndian.PutUint32(b[28:], 2*sampleRate)
	binary.LittleEndian.PutUint32(b[40:], length)
	return b
}

// A short acknowledgement and the answer may be separate turns in the
// same epoch. Queue the second until the speaker drains the first.
type output struct {
	player  *player
	device  *esphome.Client
	replies []*reply
}

func (o *output) play() error {
	first := o.replies[0]
	slog.Info("Sending reply to the Voice PE")
	first.sent = time.Now()
	o.player.pending.Store(first)
	return o.device.Play(o.player.baseURL + first.path)
}

func (o *output) enqueue(pcm []byte) error {
	if len(o.replies) == 0 || o.replies[len(o.replies)-1].finished {
		if len(o.replies) >= 4 {
			return errors.New("too many unplayed replies")
		}
		o.replies = append(o.replies, &reply{
			path:  "/" + rand.Text() + ".wav",
			pcm:   make(chan []byte, 256),
			abort: make(chan struct{}),
		})
		if len(o.replies) == 1 {
			if err := o.play(); err != nil {
				return err
			}
		}
	}
	last := o.replies[len(o.replies)-1]
	select {
	case last.pcm <- pcm:
		last.samples += len(pcm) / 2
		return nil
	default:
		return errors.New("speaker fell behind live audio")
	}
}

func (o *output) finish() {
	if len(o.replies) > 0 {
		last := o.replies[len(o.replies)-1]
		if !last.finished {
			last.finished = true
			close(last.pcm)
		}
	}
}

func (o *output) interrupt() {
	if len(o.replies) == 0 {
		return
	}
	o.player.pending.Store(nil)
	for _, r := range o.replies {
		close(r.abort)
	}
	o.replies = nil
	_ = o.device.Play("")
}

func (r *reply) durationMS() int64 {
	return int64(r.samples) * 1000 / sampleRate
}

// state returns the reply that drained, if any.
func (o *output) state(state esphome.PlayerState) (*reply, error) {
	if len(o.replies) == 0 {
		return nil, nil
	}
	first := o.replies[0]
	slog.Debug("Voice PE speaker", "state", state)
	switch state {
	case esphome.Announcing, esphome.Playing:
		if first.started.IsZero() {
			first.started = time.Now()
		}
	case esphome.Idle:
		if first.started.IsZero() {
			return nil, nil
		}
		if !first.finished {
			return nil, errors.New("speaker stopped before the reply finished")
		}
		o.player.pending.CompareAndSwap(first, nil)
		o.replies[0] = nil
		o.replies = o.replies[1:]
		if len(o.replies) != 0 {
			return first, o.play()
		}
		return first, nil
	}
	return nil, nil
}
