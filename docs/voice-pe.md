# Home Assistant Voice Preview Edition Bridge

`substrate-voice-pe` connects a Home Assistant Voice Preview Edition (Voice PE)
device directly to a Substrate server over ESPHome's Native API (`:6053`)
without a Home Assistant server.

## How it works

1. The bridge connects to the Voice PE over TCP `:6053` (plaintext or
   `Noise_NNpsk0_25519_ChaChaPoly_SHA256` with the device's 32-byte base64 PSK),
   discovers its media player, and subscribes to Voice Assistant API audio.
2. When the on-device microWakeWord hears the wake word (`Okay Nabu` /
   `Hey Jarvis`), `substrate-voice-pe` opens
   `wss://<server>/api/v1/substrate.reamde.dev/core/agent/<agent>/voice` with
   `Authorization: Bearer <token>` and streams 16 kHz PCM16 microphone audio in
   symmetric `[1B codec][4B uint32 BE epoch][payload]` frames.
3. Spoken output from Moss arrives at 24 kHz PCM16 and is served immediately
   over local LAN HTTP as a streaming `audio/wav` URL, which the Voice PE
   plays through its hardware DAC and speaker while updating its LED ring to
   match `listening`, `thinking`, `speaking`, and `idle` states.
4. Speaking over Moss (`Start: false` or server `turn.interrupted`) immediately
   aborts the active HTTP WAV stream, issues `MediaPlayerCommandStop`, and
   advances the epoch so tail audio cannot bleed after interruption.
5. While idle, the bridge subscribes to `GET /api/v1/voice/control` and plays
   a chime plus `VoiceAssistantAnnounceRequest` when an approval, interaction,
   or background job requests attention.

## Configuration

Every setting may be passed as a CLI flag or environment variable:

| Flag | Environment variable | Default | Purpose |
| --- | --- | --- | --- |
| `--substrate-url` | `SUBSTRATE_URL` | required | Substrate base URL |
| `--token` | `SUBSTRATE_TOKEN` | required | Bearer token for the repository |
| `--agent` | `SUBSTRATE_VOICE_AGENT` | `substrate.reamde.dev/assistant/moss` | Target voice agent |
| `--voice-pe` | `ESPHOME_HOST` | required | Voice PE host or `host:port` (`:6053`) |
| `--esphome-psk` | `ESPHOME_PSK` | unset | Base64 32-byte Noise encryption key |
| `--esphome-password` | `ESPHOME_PASSWORD` | unset | Legacy Native API password |
| `--device-id` | `SUBSTRATE_DEVICE_ID` | Voice PE MAC | Logical device identifier |
| `--voice` | `SUBSTRATE_VOICE` | agent default | Voice name override |
| `--timezone` | `SUBSTRATE_TIMEZONE` | server default | IANA timezone for daily threads |
| `--http-listen` | `VOICE_PE_HTTP_LISTEN` | `:8095` | Local bind address for streaming WAV |
| `--http-advertise` | `VOICE_PE_HTTP_ADVERTISE` | auto LAN IP | Address the Voice PE fetches WAV from |

## Running locally

Build or run directly with Go (`CGO_ENABLED=0`, no `ffmpeg` or `protoc`):

```bash
SUBSTRATE_URL="https://home.example.com" \
SUBSTRATE_TOKEN="sub_..." \
ESPHOME_HOST="192.168.1.42" \
ESPHOME_PSK="base64-32-byte-key=" \
go run ./cmd/substrate-voice-pe
```

## Container image

Build the minimal standalone Alpine image from the repository root:

```bash
docker build --target voice-pe -t substrate-voice-pe .
docker run --rm --network host \
  -e SUBSTRATE_URL="https://home.example.com" \
  -e SUBSTRATE_TOKEN="sub_..." \
  -e ESPHOME_HOST="192.168.1.42" \
  -e ESPHOME_PSK="base64-32-byte-key=" \
  substrate-voice-pe
```

`--network host` lets the Voice PE fetch the bridge's LAN HTTP `audio/wav`
URL without manual NAT port forwarding; in bridged containers, publish `8095`
and set `VOICE_PE_HTTP_ADVERTISE` to the host's LAN IP.
