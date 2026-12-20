package main

import (
	"encoding/binary"
	"log/slog"
	"math"
)

// The Voice PE's continuous firmware sends very quiet, unamplified PCM.
// Limit against each frame's peak before multiplying, then recover slowly
// so a louder syllable does not clip or pump the gain between words.
type micGain struct {
	limit, current float64
	samples, peak  int
}

func (g *micGain) apply(pcm []byte) {
	peak := 0
	for i := 0; i < len(pcm); i += 2 {
		v := int(int16(binary.LittleEndian.Uint16(pcm[i:])))
		peak = max(peak, v, -v)
	}
	if g.current == 0 {
		g.current = g.limit
	}
	// Recover up to 12 dB per second of 16 kHz mono PCM. Keep 3 dB of
	// headroom when amplifying, and leave already loud samples at unity.
	release := math.Exp2(float64(len(pcm)) / 16000)
	g.current = min(g.limit, g.current*release, max(1, 23000/float64(max(1, peak))))
	for i := 0; i < len(pcm); i += 2 {
		v := int16(binary.LittleEndian.Uint16(pcm[i:]))
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(float64(v)*g.current)))
	}
	g.peak = max(peak, g.peak)
	g.samples += len(pcm) / 2
	if g.samples >= 16000 {
		slog.Debug("Voice PE microphone", "peak", g.peak, "gain", g.current)
		g.peak, g.samples = 0, 0
	}
}
