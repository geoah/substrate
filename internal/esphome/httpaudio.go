package esphome

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// AudioStream represents one live 16-bit mono PCM stream served over HTTP as
// audio/wav for the Voice PE media player.
type AudioStream struct {
	id         string
	sampleRate int

	mu     sync.Mutex
	cond   *sync.Cond
	chunks [][]byte
	closed bool
	abort  bool
}

func newAudioStream(id string, sampleRate int) *AudioStream {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	s := &AudioStream{id: id, sampleRate: sampleRate}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// ID returns the unique stream path identifier.
func (s *AudioStream) ID() string {
	return s.id
}

// WritePCM enqueues PCM16 little-endian audio bytes for streaming to the
// connected HTTP client. Safe after Abort/Finish (dropped silently).
func (s *AudioStream) WritePCM(pcm []byte) {
	if len(pcm) == 0 {
		return
	}
	cp := make([]byte, len(pcm))
	copy(cp, pcm)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.abort {
		return
	}
	s.chunks = append(s.chunks, cp)
	s.cond.Broadcast()
}

// Finish signals normal end-of-stream once all queued chunks are flushed.
func (s *AudioStream) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.cond.Broadcast()
}

// Abort immediately terminates the stream on barge-in, dropping unplayed
// chunks so the player stops right away.
func (s *AudioStream) Abort() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.abort = true
	s.closed = true
	s.chunks = nil
	s.cond.Broadcast()
}

// WAVHeader returns a 44-byte RIFF/WAVE header for PCM16 mono audio. When
// dataBytes == 0, the header encodes 0xFFFFFFFF streaming sizes.
func WAVHeader(sampleRate int, dataBytes uint32) [44]byte {
	var h [44]byte
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	riffSize := uint32(0xFFFFFFFF)
	sub2Size := uint32(0xFFFFFFFF)
	if dataBytes > 0 {
		riffSize = 36 + dataBytes
		sub2Size = dataBytes
	}
	copy(h[0:4], "RIFF")
	binary.LittleEndian.PutUint32(h[4:8], riffSize)
	copy(h[8:12], "WAVE")
	copy(h[12:16], "fmt ")
	binary.LittleEndian.PutUint32(h[16:20], 16)
	binary.LittleEndian.PutUint16(h[20:22], 1)
	binary.LittleEndian.PutUint16(h[22:24], 1)
	binary.LittleEndian.PutUint32(h[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(h[28:32], uint32(sampleRate)*2)
	binary.LittleEndian.PutUint16(h[32:34], 2)
	binary.LittleEndian.PutUint16(h[34:36], 16)
	copy(h[36:40], "data")
	binary.LittleEndian.PutUint32(h[40:44], sub2Size)
	return h
}

func (s *AudioStream) writeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	hdr := WAVHeader(s.sampleRate, 0)
	if _, err := w.Write(hdr[:]); err != nil {
		return
	}
	flusher, canFlush := w.(http.Flusher)
	if canFlush {
		flusher.Flush()
	}

	stopCancel := make(chan struct{})
	defer close(stopCancel)
	go func() {
		select {
		case <-req.Context().Done():
			s.mu.Lock()
			s.cond.Broadcast()
			s.mu.Unlock()
		case <-stopCancel:
		}
	}()

	idx := 0
	for {
		s.mu.Lock()
		for !s.abort && idx >= len(s.chunks) && !s.closed && req.Context().Err() == nil {
			s.cond.Wait()
		}
		if s.abort || req.Context().Err() != nil {
			s.mu.Unlock()
			return
		}
		var batch [][]byte
		if idx < len(s.chunks) {
			batch = s.chunks[idx:]
			idx = len(s.chunks)
		}
		done := s.closed
		s.mu.Unlock()

		for _, chunk := range batch {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
		if len(batch) > 0 && canFlush {
			flusher.Flush()
		}
		if done && idx >= len(s.chunks) {
			return
		}
	}
}

// AudioServer serves temporary streaming audio/wav URLs to an ESPHome Voice PE.
type AudioServer struct {
	mu           sync.RWMutex
	streams      map[string]*AudioStream
	advertiseURL string

	ln     net.Listener
	server *http.Server
}

// StartAudioServer binds listenAddr and serves `/stream/{id}.wav`.
// If advertiseURL is empty, http://<listenAddr> is used; call SetAdvertiseURL
// once the peer IP is known if listening on an unspecified address.
func StartAudioServer(listenAddr, advertiseURL string) (*AudioServer, error) {
	if listenAddr == "" {
		listenAddr = ":0"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, err
	}
	as := &AudioServer{
		streams:      map[string]*AudioStream{},
		advertiseURL: strings.TrimRight(advertiseURL, "/"),
		ln:           ln,
	}
	if as.advertiseURL == "" {
		as.advertiseURL = "http://" + ln.Addr().String()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/stream/", as.handleStream)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	as.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if serr := as.server.Serve(ln); serr != nil && !errors.Is(serr, http.ErrServerClosed) {
			_ = serr
		}
	}()
	return as, nil
}

// ListenAddr returns the bound listener address.
func (as *AudioServer) ListenAddr() net.Addr {
	return as.ln.Addr()
}

// Port returns the bound TCP port.
func (as *AudioServer) Port() int {
	if tcp, ok := as.ln.Addr().(*net.TCPAddr); ok {
		return tcp.Port
	}
	return 0
}

// SetAdvertiseURL sets the base HTTP URL returned alongside new stream URLs.
func (as *AudioServer) SetAdvertiseURL(baseURL string) {
	as.mu.Lock()
	defer as.mu.Unlock()
	as.advertiseURL = strings.TrimRight(baseURL, "/")
}

// Close shuts down the HTTP audio server and aborts all active streams.
func (as *AudioServer) Close() error {
	as.mu.Lock()
	for _, s := range as.streams {
		s.Abort()
	}
	as.streams = map[string]*AudioStream{}
	as.mu.Unlock()
	return as.server.Close()
}

// NewStream allocates a streaming WAV endpoint and returns the stream and its
// full URL for VoiceAssistantEventResponse or VoiceAssistantAnnounceRequest.
func (as *AudioServer) NewStream(sampleRate int) (*AudioStream, string) {
	id := randomStreamID()
	s := newAudioStream(id, sampleRate)

	as.mu.Lock()
	as.streams[id] = s
	base := as.advertiseURL
	as.mu.Unlock()

	return s, fmt.Sprintf("%s/stream/%s.wav", base, id)
}

// RemoveStream detaches a completed stream after a short retention window.
func (as *AudioServer) RemoveStream(id string) {
	as.mu.Lock()
	delete(as.streams, id)
	as.mu.Unlock()
}

func (as *AudioServer) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/stream/")
	id = strings.TrimSuffix(id, ".wav")
	as.mu.RLock()
	s := as.streams[id]
	as.mu.RUnlock()
	if s == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "audio/wav")
		w.WriteHeader(http.StatusOK)
		return
	}
	s.writeHTTP(w, r)
}

// ChimePCM synthesizes a short gentle chime (24kHz mono PCM16, ~220ms) for
// proactive Voice PE announcements that carry no speech stream yet.
func ChimePCM(sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	totalSamples := (sampleRate * 220) / 1000
	out := make([]byte, totalSamples*2)
	for i := range totalSamples {
		t := float64(i) / float64(sampleRate)
		freq := 587.33 // D5
		if i > totalSamples/2 {
			freq = 880.0 // A5
		}
		env := math.Sin(math.Pi * float64(i) / float64(totalSamples))
		sample := int16(env * 9000 * math.Sin(2*math.Pi*freq*t))
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(sample))
	}
	return out
}

func randomStreamID() string {
	var b [12]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return fmt.Sprintf("stream-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
