package live

import (
	"encoding/binary"
	"strings"
	"unicode"
)

// ResamplePCM16 resamples 16-bit little-endian mono PCM audio from fromRate
// to toRate using linear interpolation. Returns input unchanged when rates
// match or input is empty.
func ResamplePCM16(pcm []byte, fromRate, toRate int) []byte {
	inSamples := len(pcm) / 2
	if inSamples == 0 || fromRate <= 0 || toRate <= 0 || fromRate == toRate {
		return pcm
	}
	outSamples := max(int(int64(inSamples)*int64(toRate)/int64(fromRate)), 1)
	out := make([]byte, outSamples*2)
	ratio := float64(fromRate) / float64(toRate)
	for i := range outSamples {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := pos - float64(idx)
		s0 := int16(binary.LittleEndian.Uint16(pcm[idx*2:]))
		s1 := s0
		if idx+1 < inSamples {
			s1 = int16(binary.LittleEndian.Uint16(pcm[(idx+1)*2:]))
		}
		val := float64(s0)*(1-frac) + float64(s1)*frac
		if val > 32767 {
			val = 32767
		} else if val < -32768 {
			val = -32768
		}
		binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(val)))
	}
	return out
}

// PCM16DurationMs returns audio duration in milliseconds for 16-bit mono PCM.
func PCM16DurationMs(byteLen, sampleRate int) int {
	if byteLen <= 0 || sampleRate <= 0 {
		return 0
	}
	samples := byteLen / 2
	return int(int64(samples) * 1000 / int64(sampleRate))
}

// SliceTranscriptByRatio approximates the spoken prefix of text when an audio
// response was interrupted by barge-in after spokenMs of totalMs audio.
// Cuts cleanly at a word boundary and never returns mid-UTF8 or empty if
// spokenMs > 0 and text has words.
func SliceTranscriptByRatio(text string, spokenMs, totalMs int) string {
	text = strings.TrimSpace(text)
	if text == "" || totalMs <= 0 || spokenMs <= 0 {
		return ""
	}
	if spokenMs >= totalMs {
		return text
	}
	runes := []rune(text)
	target := len(runes) * spokenMs / totalMs
	if target <= 0 {
		// Keep the first word if user heard at least some audio.
		if spokenMs > 0 {
			for i, r := range runes {
				if unicode.IsSpace(r) {
					return string(runes[:i])
				}
			}
			return text
		}
		return ""
	}
	if target >= len(runes) {
		return text
	}
	// Walk backward to a whitespace boundary if inside a word; otherwise walk
	// forward to finish the first word.
	cut := target
	for cut > 0 && !unicode.IsSpace(runes[cut]) && !unicode.IsSpace(runes[cut-1]) {
		cut--
	}
	if cut == 0 {
		cut = target
		for cut < len(runes) && !unicode.IsSpace(runes[cut]) {
			cut++
		}
	}
	return strings.TrimSpace(string(runes[:cut]))
}

// Standard IMA-ADPCM step & index tables.
var imaIndexTable = [16]int{
	-1, -1, -1, -1, 2, 4, 6, 8,
	-1, -1, -1, -1, 2, 4, 6, 8,
}

var imaStepTable = [89]int{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17,
	19, 21, 23, 25, 28, 31, 34, 37, 41, 45,
	50, 55, 60, 66, 73, 80, 88, 97, 107, 118,
	130, 143, 157, 173, 190, 209, 230, 253, 279, 307,
	337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
	876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066,
	2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358,
	5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899,
	15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767,
}

// ADPCMEncoder encodes 16-bit mono PCM into 4-bit IMA-ADPCM (low nibble first).
type ADPCMEncoder struct {
	predictor int
	stepIndex int
}

// Encode converts an even-length PCM16LE slice into IMA-ADPCM bytes.
func (e *ADPCMEncoder) Encode(pcm []byte) []byte {
	n := len(pcm) / 2
	out := make([]byte, (n+1)/2)
	for i := range n {
		sample := int(int16(binary.LittleEndian.Uint16(pcm[i*2:])))
		nibble := e.encodeSample(sample)
		if i%2 == 0 {
			out[i/2] = nibble & 0x0F
		} else {
			out[i/2] |= (nibble & 0x0F) << 4
		}
	}
	return out
}

func (e *ADPCMEncoder) encodeSample(sample int) byte {
	step := imaStepTable[e.stepIndex]
	diff := sample - e.predictor
	var nibble byte
	if diff < 0 {
		nibble = 8
		diff = -diff
	}
	delta := step >> 3
	if diff >= step {
		nibble |= 4
		diff -= step
		delta += step
	}
	if diff >= step>>1 {
		nibble |= 2
		diff -= step >> 1
		delta += step >> 1
	}
	if diff >= step>>2 {
		nibble |= 1
		delta += step >> 2
	}
	if nibble&8 != 0 {
		e.predictor -= delta
	} else {
		e.predictor += delta
	}
	if e.predictor > 32767 {
		e.predictor = 32767
	} else if e.predictor < -32768 {
		e.predictor = -32768
	}
	e.stepIndex += imaIndexTable[nibble]
	if e.stepIndex < 0 {
		e.stepIndex = 0
	} else if e.stepIndex > 88 {
		e.stepIndex = 88
	}
	return nibble
}

// ADPCMDecoder decodes 4-bit IMA-ADPCM (low nibble first) into 16-bit mono PCM.
type ADPCMDecoder struct {
	predictor int
	stepIndex int
}

// Decode converts IMA-ADPCM bytes into 16-bit little-endian mono PCM.
func (d *ADPCMDecoder) Decode(adpcm []byte) []byte {
	out := make([]byte, len(adpcm)*4)
	for i, b := range adpcm {
		s0 := d.decodeNibble(b & 0x0F)
		s1 := d.decodeNibble((b >> 4) & 0x0F)
		binary.LittleEndian.PutUint16(out[i*4:], uint16(s0))
		binary.LittleEndian.PutUint16(out[i*4+2:], uint16(s1))
	}
	return out
}

func (d *ADPCMDecoder) decodeNibble(nibble byte) int16 {
	step := imaStepTable[d.stepIndex]
	delta := step >> 3
	if nibble&4 != 0 {
		delta += step
	}
	if nibble&2 != 0 {
		delta += step >> 1
	}
	if nibble&1 != 0 {
		delta += step >> 2
	}
	if nibble&8 != 0 {
		d.predictor -= delta
	} else {
		d.predictor += delta
	}
	if d.predictor > 32767 {
		d.predictor = 32767
	} else if d.predictor < -32768 {
		d.predictor = -32768
	}
	d.stepIndex += imaIndexTable[nibble&0x0F]
	if d.stepIndex < 0 {
		d.stepIndex = 0
	} else if d.stepIndex > 88 {
		d.stepIndex = 88
	}
	return int16(d.predictor)
}
