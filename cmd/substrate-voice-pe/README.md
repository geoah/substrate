# Voice PE bridge · Alpha

Click the center button on a Home Assistant Voice Preview Edition to talk
to live Moss. Click again to hang up. One bridge serves one speaker.

See the [setup guide](../../docs/voice-pe.md) for the [ESPHome firmware
patch](firmware.patch), Gemini Live settings, network ports and diagnostics.
The voice API has [experimental stability](../../docs/stability.md).

Build from the repository root with `docker build --target voice-pe .`
or run `go run ./cmd/substrate-voice-pe --help`. Starting with v0.141.0,
pin `ghcr.io/geoah/substrate/voice-pe` to the same release tag as your
Substrate server. Both images also publish `main-<sha12>` for green main
builds on Linux amd64 and arm64. The bridge remains in alpha.
