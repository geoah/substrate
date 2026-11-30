package speech

import (
	"encoding/binary"
	"fmt"
)

// MaxAudioBytes bounds one recording sent whole: 25 MiB, the most the
// smallest of the vendors' batch endpoints takes.
const MaxAudioBytes = 25 << 20

// Audio is what a WAV header says about its recording.
type Audio struct {
	SampleRate int
	Channels   int
	// Seconds is the data chunk's length at the header's rate.
	Seconds float64
}

// ParseWAV reads a RIFF/WAVE file of 16-bit PCM, mono or stereo, at any
// rate, and answers its length from the header and the data chunk's size.
// Anything else is refused with an InputError, so the length a charge is
// priced at is the one the vendor will hear.
func ParseWAV(b []byte) (Audio, error) {
	refuse := func(format string, args ...any) (Audio, error) {
		return Audio{}, &InputError{Message: "the audio " + fmt.Sprintf(format, args...) + "; send a WAV file of 16-bit PCM, mono or stereo"}
	}
	if len(b) > MaxAudioBytes {
		return refuse("is %d bytes, past the limit of %d", len(b), MaxAudioBytes)
	}
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return refuse("is not a RIFF/WAVE file")
	}
	var a Audio
	var bits int
	haveFormat := false
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		body := off + 8
		if size < 0 || size > len(b)-body {
			// A streaming writer leaves the data chunk's size at its
			// placeholder; the bytes present are the recording.
			if id != "data" {
				return refuse("has a %q chunk running past its end", id)
			}
			size = len(b) - body
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return refuse("has a format chunk too short to read")
			}
			f := b[body : body+size]
			tag := binary.LittleEndian.Uint16(f[0:2])
			a.Channels = int(binary.LittleEndian.Uint16(f[2:4]))
			a.SampleRate = int(binary.LittleEndian.Uint32(f[4:8]))
			bits = int(binary.LittleEndian.Uint16(f[14:16]))
			// WAVE_FORMAT_EXTENSIBLE names its real format in a GUID whose
			// first two bytes are the tag.
			if tag == 0xFFFE && size >= 26 {
				tag = binary.LittleEndian.Uint16(f[24:26])
			}
			if tag != 1 {
				return refuse("is not PCM (format tag %d)", tag)
			}
			if bits != 16 {
				return refuse("has %d-bit samples", bits)
			}
			if a.Channels != 1 && a.Channels != 2 {
				return refuse("has %d channels", a.Channels)
			}
			if a.SampleRate < 1000 || a.SampleRate > 192000 {
				return refuse("has a sample rate of %d Hz", a.SampleRate)
			}
			haveFormat = true
		case "data":
			if !haveFormat {
				return refuse("has its data before its format chunk")
			}
			if size == 0 {
				return refuse("holds no samples")
			}
			a.Seconds = float64(size) / float64(a.SampleRate*a.Channels*2)
			return a, nil
		}
		off = body + size + size%2
	}
	return refuse("has no data chunk")
}
