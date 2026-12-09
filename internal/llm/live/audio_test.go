package live

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestResamplePCM16(t *testing.T) {
	// 160 samples at 16 kHz (10 ms) of a 440 Hz sine wave -> 240 samples at 24 kHz.
	in := make([]byte, 160*2)
	for i := range 160 {
		s := int16(12000 * math.Sin(2*math.Pi*440*float64(i)/16000.0))
		binary.LittleEndian.PutUint16(in[i*2:], uint16(s))
	}
	out24 := ResamplePCM16(in, 16000, 24000)
	if len(out24) != 240*2 {
		t.Fatalf("len(out24) = %d, want %d", len(out24), 240*2)
	}
	back16 := ResamplePCM16(out24, 24000, 16000)
	if len(back16) != len(in) {
		t.Fatalf("len(back16) = %d, want %d", len(back16), len(in))
	}
	var sumErr float64
	for i := range 158 {
		a := float64(int16(binary.LittleEndian.Uint16(in[i*2:])))
		b := float64(int16(binary.LittleEndian.Uint16(back16[i*2:])))
		d := a - b
		sumErr += d * d
	}
	rmsErr := math.Sqrt(sumErr / 158)
	if rmsErr > 400 {
		t.Fatalf("round-trip RMS error = %.1f, want <= 400", rmsErr)
	}
}

func TestADPCMRoundTrip(t *testing.T) {
	in := make([]byte, 320*2)
	for i := range 320 {
		s := int16(10000 * math.Sin(2*math.Pi*300*float64(i)/16000.0))
		binary.LittleEndian.PutUint16(in[i*2:], uint16(s))
	}
	var enc ADPCMEncoder
	compressed := enc.Encode(in)
	if len(compressed) != 160 {
		t.Fatalf("compressed len = %d, want 160", len(compressed))
	}
	var dec ADPCMDecoder
	out := dec.Decode(compressed)
	if len(out) != len(in) {
		t.Fatalf("decoded len = %d, want %d", len(out), len(in))
	}
	var sigPower, errPower float64
	for i := range 320 {
		a := float64(int16(binary.LittleEndian.Uint16(in[i*2:])))
		b := float64(int16(binary.LittleEndian.Uint16(out[i*2:])))
		sigPower += a * a
		errPower += (a - b) * (a - b)
	}
	snrDB := 10 * math.Log10(sigPower/errPower)
	if snrDB < 20 {
		t.Fatalf("IMA-ADPCM SNR = %.1f dB, want >= 20 dB", snrDB)
	}
}

func TestSliceTranscriptByRatio(t *testing.T) {
	text := "Hello there how can I help you today"
	if got := SliceTranscriptByRatio(text, 0, 1000); got != "" {
		t.Fatalf("0ms = %q, want empty", got)
	}
	if got := SliceTranscriptByRatio(text, 1000, 1000); got != text {
		t.Fatalf("1000ms = %q, want full", got)
	}
	got := SliceTranscriptByRatio(text, 400, 1000)
	if got == "" || got == text {
		t.Fatalf("400ms = %q, want non-empty word prefix", got)
	}
	if got[len(got)-1] == ' ' {
		t.Fatalf("trailing space in %q", got)
	}
}
