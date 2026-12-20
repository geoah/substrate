package esphome

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
)

// ESPHome api.proto, restricted to the messages used by a button session.
// ListEntitiesRequest (11) discovers the player. SubscribeStatesRequest (20)
// is a separate subscription that reports the actual end of each reply.
const (
	helloRequest            = 1
	helloResponse           = 2
	disconnectRequest       = 5
	disconnectResponse      = 6
	pingRequest             = 7
	pingResponse            = 8
	deviceInfoRequest       = 9
	deviceInfoResponse      = 10
	listEntitiesRequest     = 11
	listEntitiesDone        = 19
	subscribeStates         = 20
	listMediaPlayer         = 63
	mediaPlayerState        = 64
	mediaPlayerCommand      = 65
	subscribeVoiceAssistant = 89
	voiceRequest            = 90
	voiceResponse           = 91
	voiceEvent              = 92
	voiceAudio              = 106

	runStart = 1
	runEnd   = 2
	sttStart = 3
)

type PlayerState uint32

const (
	Idle       PlayerState = 1
	Playing    PlayerState = 2
	Announcing PlayerState = 4
)

func number(b []byte, id protowire.Number, n uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, id, protowire.VarintType), n)
}

func str(b []byte, id protowire.Number, s string) []byte {
	return protowire.AppendString(protowire.AppendTag(b, id, protowire.BytesType), s)
}

// Only the first five fields of any incoming message are needed. Byte
// strings (especially microphone PCM) share their packet's backing store.
type field struct {
	value uint64
	data  []byte
}

func fields(b []byte) (f [6]field, err error) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return f, protowire.ParseError(n)
		}
		b = b[n:]
		if num < 1 || int(num) >= len(f) {
			n = protowire.ConsumeFieldValue(num, typ, b)
		} else {
			switch typ {
			case protowire.VarintType:
				f[num].value, n = protowire.ConsumeVarint(b)
			case protowire.Fixed32Type:
				var key uint32
				key, n = protowire.ConsumeFixed32(b)
				f[num].value = uint64(key)
			case protowire.BytesType:
				f[num].data, n = protowire.ConsumeBytes(b)
			default:
				n = protowire.ConsumeFieldValue(num, typ, b)
			}
		}
		if n < 0 {
			return f, fmt.Errorf("esphome: field %d: %w", num, protowire.ParseError(n))
		}
		b = b[n:]
	}
	return f, nil
}

// Start accepts in-band audio immediately, before negotiating live voice.
// With the default port (0) the microphone stays on this TCP connection.
func (c *Client) Start() error {
	if err := c.send(voiceResponse, nil); err != nil {
		return err
	}
	if err := c.send(voiceEvent, number(nil, 1, runStart)); err != nil {
		return err
	}
	return c.send(voiceEvent, number(nil, 1, sttStart))
}

func (c *Client) End() error { return c.send(voiceEvent, number(nil, 1, runEnd)) }

func (c *Client) ReportError() error {
	// Event type zero is ERROR. Only send a fixed code, never server details.
	code := str(str(nil, 1, "code"), 2, "pipeline-error")
	msg := str(str(nil, 1, "message"), 2, "Live voice connection failed")
	return c.send(voiceEvent, str(str(nil, 2, string(code)), 2, string(msg)))
}

// Both play and stop must target the announcement pipeline. Voice assistant
// TTS_END would take this firmware out of microphone streaming mode.
func (c *Client) Play(url string) error {
	b := protowire.AppendFixed32(protowire.AppendTag(nil, 1, protowire.Fixed32Type), c.key)
	if url == "" {
		b = number(number(b, 2, 1), 3, 2) // has_command, STOP
	} else {
		b = str(number(b, 6, 1), 7, url) // has_media_url, media_url
	}
	return c.send(mediaPlayerCommand, number(number(b, 8, 1), 9, 1))
}
