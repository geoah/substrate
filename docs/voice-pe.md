# Home Assistant Voice Preview Edition bridge (experimental)

Run one `substrate-voice-pe` per Voice PE on an always-on host on the same
trusted LAN. The bridge connects to the device over Wi-Fi and to live Moss
over a secure WebSocket. USB supplies power after setup. Home Assistant and
a laptop are optional. Give the bridge exclusive use of the voice pipeline.

Click the center button once and speak when the ring lights up. Ask follow-up
questions without pressing it again. Click again to stop the microphone and
any reply. The conversation also closes when Moss ends it or after one minute
without activity. The bridge ignores wake words and never subscribes to idle
announcements.

## Set up live Moss

1. In the target Substrate repository, configure a Gemini provider with live
   audio access. A repository key or an operator offering the model works.
   Use the [Moss voice settings](../kinds/substrate.reamde.dev/assistant/assistant.yaml)
   or set `voiceProvider` and `voiceModel` on the repository's
   [agent override](../kinds/substrate.reamde.dev/llm/agentoverride.yaml)
   for `substrate.reamde.dev/assistant/moss`. Choose a live model the provider
   offers. Changing the chat model alone leaves the voice model unchanged.
2. With the bridge's repository bearer token, check `GET /api/v1/voice`.
   The Moss entry in `agents` should report `ready: true`, `wire: geminilive`
   and the intended model. Resolve any `problem` there first. Keep the Gemini
   key on Substrate. The bridge needs only the repository token.

Anyone within earshot can hear the replies and anyone who presses the button
can ask Moss to use the repository's tools. Choose an appropriate room and
repository. The bridge stores no audio or transcripts. Substrate's normal
conversation history and audio retention settings apply.

## Prepare the speaker

Skip flashing if your firmware already streams 16 kHz mono microphone audio
continuously between clicks, accepts ESPHome API audio and exposes a media
player for WAV announcements. The factory wake-word configuration differs.
The bridge uses the modern native API without a legacy password exchange.

For a fresh unit, save the original configuration and keys before replacing
the firmware. From the root of this checkout, prepare a separate build
directory with the [button patch](../cmd/substrate-voice-pe/firmware.patch)
and the upstream Voice PE configuration it targets.

```sh
patch_file="$PWD/cmd/substrate-voice-pe/firmware.patch"
mkdir -m 700 ../voice-pe-build
cd ../voice-pe-build
ref=35cf95aed4c30887f5300245033d809077cb1005
curl -fLO "https://raw.githubusercontent.com/esphome/home-assistant-voice-pe/$ref/home-assistant-voice.yaml"
git apply "$patch_file"
```

Create a private `secrets.yaml` beside that file. Supply `wifi_ssid`,
`wifi_password`, a strong `ota_password` and `api_key` (a fresh
`openssl rand -base64 32` value). Keep the file out of Git. With ESPHome
2026.3.2 and the Voice PE connected over USB, run
`esphome run home-assistant-voice.yaml` and select its serial port. Note
the assigned LAN address. The same `api_key` goes in `ESPHOME_PSK` below.

## Start the bridge

Put the following settings in a private, mode 0600 file outside the checkout.
Use a separate revocable repository token. Omit `ESPHOME_PSK` only on a
trusted network with existing plaintext firmware. A failed encrypted
handshake never falls back to plaintext.

```dotenv
SUBSTRATE_URL=https://example.com
SUBSTRATE_TOKEN=<repository bearer token>
ESPHOME_HOST=192.0.2.42
ESPHOME_PSK=<base64 ESPHome API key>
```

On Linux amd64 or arm64, use the same image tag for the server and bridge.
Releases starting with v0.141.0 include the experimental bridge.
For example, pair `ghcr.io/geoah/substrate:v0.141.0` with the image below. If you track
main, pin both images to the same `main-<sha12>` tag. The `latest` tag
tracks the newest published tip of main.

```sh
SUBSTRATE_VERSION=v0.141.0
docker run -d --name voice-pe --restart unless-stopped --read-only \
  --network host --env-file /path/to/voice-pe.env \
  "ghcr.io/geoah/substrate/voice-pe:$SUBSTRATE_VERSION"
```

Set `ESPHOME_HOST` to the device IP, especially inside Docker where local
name resolution can differ from the host. The bridge dials TCP 6053. The
speaker fetches each 24 kHz reply over LAN HTTP on TCP 8095. Restrict
that port to the device. Each reply URL works once, from the connected
speaker's address. With container port mapping, publish `8095:8095` and set
`VOICE_PE_HTTP_ADVERTISE` to the host's LAN address and published port. The network must preserve the
speaker's source address. On a laptop with virtualized networking, running
`go run ./cmd/substrate-voice-pe` with the same environment is often simpler.
The Dockerfile target for local builds is `voice-pe`.

Wait for `Voice PE ready`, then click, ask a question, ask a follow-up and
click again. `GET /healthz` on the playback port confirms a device
connection. The [live session](api.md#live-conversation-events) opens only
on a click. If the ring cycles without a reply, use `--debug` to check
microphone peaks and speaker states. The adaptive microphone gain tops out
at 64× by default. Use `--mic-gain 1` for an already amplified microphone.
If a reply was sent but never plays, check the advertised address and
firewall. Use `--help` for the remaining overrides.
