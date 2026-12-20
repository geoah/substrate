# Voice PE bridge · Alpha

Click the center button on a Home Assistant Voice Preview Edition to talk
to live Moss. Click again to hang up. One bridge serves one speaker.

See the [setup guide](../../docs/voice-pe.md) for the [ESPHome firmware
patch](firmware.patch), Gemini Live settings, network ports and diagnostics.
The voice API has [experimental stability](../../docs/stability.md).

Build from the repository root with `docker build --target voice-pe .`
or run `go run ./cmd/substrate-voice-pe --help`. Green main builds publish
`ghcr.io/geoah/substrate/voice-pe:main-<sha12>` for Linux on amd64 and arm64.
