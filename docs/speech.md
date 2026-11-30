# Speech to text

A substrate can transcribe speech on keys its operator pays for, so an app
offers dictation without the person bringing a vendor key of their own. The
operator lists the vendors in its [operator defaults](operations.md#operator-defaults)
file; the vendor keys stay on the server. There are two ways in:

- **A recording sent whole.** The app sends a WAV file, the server sends it
  to the vendor on the operator's key and answers the text.
- **A live session.** The server asks the vendor for a short-lived
  credential and hands it to the app, which streams audio to the vendor
  directly. The server never handles live audio, and the operator's key
  never reaches the app. Only ElevenLabs and Soniox serve one: the server
  mints a session only where the vendor closes it at the length the server
  asks (see [what a call costs](#what-a-call-costs)).

Both are charged to the repository's daily allowance, under the slot
`speech`, the way every operator-paid call is.

## The operator's file

```yaml
speech:
  openai:
    apiKey: {file: /run/secrets/openai}   # or {env: NAME}; never the key itself
    batchModel: gpt-4o-mini-transcribe    # required
    centsPerMinute: "0.6"                 # required, US cents per minute of audio
  elevenlabs:
    apiKey: {env: OPERATOR_ELEVENLABS_KEY}
    batchModel: scribe_v2
    liveModel: scribe_v2_realtime         # optional: absent offers no live sessions
    centsPerMinute: "0.67"
    maxLiveSeconds: 600                   # optional, default 600, at most 3600
  soniox:
    apiKey: {file: /run/secrets/soniox}
    batchModel: stt-async-v5
    liveModel: stt-rt-v5
    centsPerMinute: "0.2"
budget:
  centsPerDay: 200
```

The entries are keyed by vendor: `openai`, `elevenlabs` and `soniox`. The
server refuses to boot on any other vendor, an unknown key, a missing
`batchModel` or `centsPerMinute`, a `maxLiveSeconds` outside 1 to 3600, or a
`liveModel` on `openai`, as it refuses the rest of the file. Each vendor's
endpoints are fixed in the binary (`internal/speech`), every one https, so
the file names no host.

## What a call costs

- **A recording** is priced at its length, read from its WAV header before
  the vendor is called: seconds ÷ 60 × `centsPerMinute`, rounded up to a
  whole cent. That cost is reserved first, and the call settles at it once
  the vendor may have done the work. It settles at nothing where the vendor
  cannot have billed: no request left, or the vendor answered a redirect or
  a 4xx before accepting it.
- **A live session** is priced at its longest, `maxLiveSeconds`, and settles
  at that price once the vendor minted the credential, however short the
  session the app then runs. The server never sees the session's audio, so
  it cannot learn how long it ran: the allowance overcounts, as it always
  may, and never undercounts. A mint that failed settles at nothing. That
  price is a ceiling only because the vendor ends the session there: the
  mint asks ElevenLabs and Soniox to close it at `maxLiveSeconds`. OpenAI's
  client secret bounds only when a session may open, and the session runs
  on after it, so the server mints no live session on OpenAI. An app that
  wants OpenAI live uses the owner's own key, and otherwise listens on the
  device or sends the recording whole.

A call past the day's allowance answers `403 guard` with the reason `quota`.

## The routes

All three take a sign-in's token or an app token the owner approved with
full access; a scoped app token is refused with `403 forbidden`. They are the
`speech` feature in discovery.

`GET /api/v1/speech` lists the vendors the operator pays for, empty where it
pays for none. `liveModel` and `maxLiveSeconds` are absent on a vendor that
offers no live sessions, which `openai` never does.

```json
{"providers": [{"id": "openai", "batchModel": "gpt-4o-mini-transcribe"},
  {"id": "soniox", "batchModel": "stt-async-v5", "liveModel": "stt-rt-v5", "maxLiveSeconds": 600}]}
```

`POST /api/v1/speech/transcriptions?provider=openai&language=en` takes the
recording as the body: a RIFF/WAVE file of 16-bit PCM, mono or stereo, at
any rate, at most 25 MiB. `language` is a BCP 47 tag, optional; the vendors
read its primary subtag (`en` of `en-GB`).

```json
{"text": "Buy milk on the way home.", "provider": "openai", "model": "gpt-4o-mini-transcribe", "seconds": 2.4}
```

`POST /api/v1/speech/sessions` takes `{"provider": "soniox", "language":
"en"}` (`language` optional) and answers `201` with the session:

```json
{"provider": "soniox", "model": "stt-rt-v5", "url": "wss://stt-rt.soniox.com/transcribe-websocket",
 "token": "temp:…", "expiresAt": "2026-11-30T10:01:00Z", "maxSeconds": 600, "sampleRate": 16000}
```

The app opens `url` as given before `expiresAt` and streams 16-bit
little-endian mono PCM at `sampleRate`. How it presents `token` is the
vendor's:

| Vendor | `url` | `token` | `sampleRate` |
| --- | --- | --- | --- |
| `elevenlabs` | `wss://api.elevenlabs.io/v1/speech-to-text/realtime?…`, with the model, the token, `audio_format=pcm_16000`, `commit_strategy=vad` and the language already in its query | Already in `url`; single use. | 16000 |
| `soniox` | `wss://stt-rt.soniox.com/transcribe-websocket` | An `Authorization: Bearer` header on the WebSocket request; single use. The first message names `model` and the language hints. | 16000 |

An unknown provider answers `404 not_found`. A session on `openai` or on a
vendor with no `liveModel`, and audio that is not such a WAV file, answer
`422 validation`; the refusal of an `openai` session says why. A vendor
that refused the operator's key answers `503 unavailable` with the reason
`key_refused`; one out of credit, rate limiting or failing answers `503
unavailable`.
