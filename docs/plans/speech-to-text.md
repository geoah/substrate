# Plan: one speech-to-text library for the apps, and the substrate's own

Status: first cut in one pull request. The owner asked for a live and an
after-the-fact transcription service the substrate exposes, and one library
the apps use for it, with a setting that picks the device, the substrate or
the owner's own key. This page is the design and what the first cut holds.

## The problem

Three apps listen and each does it its own way:

- **Substrate Chat** and **Mneme** (`apps/today`) turn the microphone into text
  with Apple's on-device model (`SpeechAnalyzer`), through the kit's
  `Dictation` and nothing else. One language per session, and no choice of a
  better model.
- **The recorder**, Mneme's voice capture (Mneme v6's `Capture/` on iPhone,
  Mneme Voice on the Mac, both in the owner's private homelab repository),
  carries its own on-device transcriber, its own cloud fallback through a
  LiteLLM gateway, and on the Mac a whole provider table of its own
  (OpenAI Realtime, Soniox, ElevenLabs Scribe, AssemblyAI).

Better models exist (Soniox follows Greek and English in one sentence;
Scribe and OpenAI's transcribers are more careful than the device), but each
app that wants one carries a vendor's key, and nothing a substrate's
operator pays for reaches an app.

## The outcome

- One library, `SubstrateSpeech` in the kit, is how every app turns speech
  into text, live (`Transcriber`) and after the fact (`BatchTranscriber`).
- One setting per app picks the **source**:
  - **On this device**: Apple's model. Nothing leaves the device. The
    default, and where every other source falls back to, with the reason.
  - **Through the substrate**: a vendor the deployment's operator offers and
    pays for. The vendor's key stays on the server; the app gets a
    short-lived credential for one live session, or sends a recording to
    the substrate for a transcript.
  - **With your own key**: a vendor with the owner's key, kept in the app's
    Keychain and sent to that vendor alone.
- Three vendors, each live and in batch: **OpenAI** (Realtime transcription
  and `/v1/audio/transcriptions`), **ElevenLabs** (Scribe realtime and
  Scribe), **Soniox** (real-time and async). Through the substrate, OpenAI
  is batch only: its live session cannot be bounded (below).

## Words

| Word | Is |
| --- | --- |
| **source** | where speech becomes text: the device, the substrate, or the owner's own key (`SpeechSource`) |
| **vendor** | a speech-to-text service the library speaks (`SpeechVendor`) |
| **live** | text while the person speaks: a guess that changes, then final words |
| **batch** | a recording made into text after it ends |
| **minted credential** | the vendor's short-lived token the substrate asks for on the app's behalf, good for one live session |

## Design

### The substrate's side

The routes are a new feature, `speech`, beside the operator's defaults file
(decision 0235's allowance, [host-defaults](host-defaults.md)). The file
gains a `speech:` section, one entry per vendor the operator pays for, with
its key read from a file or the environment, its models and its price per
minute. Without the section the routes answer an empty list and the apps
fall back to the device.

- `GET /api/v1/speech` lists what the operator offers, so Settings shows the
  substrate's vendors and their models, or says there are none.
- `POST /api/v1/speech/transcriptions` takes a WAV recording and answers its
  text. The server reads the length from the WAV header, reserves that many
  minutes against the day's allowance before the call and settles after it.
- `POST /api/v1/speech/sessions` mints a vendor credential for one live
  session: ElevenLabs' single-use `realtime_scribe` token or Soniox's
  temporary API key. The app streams to the vendor directly: the server
  never carries live audio, which keeps the latency the vendor's and the
  server's work one request. The server cannot see how long the session
  ran, so it reserves the session's ceiling (the operator's
  `maxLiveSeconds` at the vendor's price), settles at it, and passes the
  same ceiling to the vendor, which ends the session there. The allowance
  overcounts, as it always may, and never undercounts. OpenAI's realtime
  client secret bounds only when a session may open, not how long it runs,
  so the ceiling would not hold and the server mints none on OpenAI: its
  live path is the owner's own key.

Only an unscoped token (a sign-in, or an app approved `full`, as Chat and
Today are) may call them. The routes and the operator file are documented
in [docs/speech.md](../speech.md).

A substrate route, not a function: a function body runs in the sandbox
with JSON in and out, reads no blob, and holds no socket, so a recording
would cross as base64 and a live session could not be minted with the
allowance around it.

### The apps' side

`SubstrateSpeech` sits in the kit after `SubstrateUI` (it reads the session
store and the Keychain) and before `SubstrateChatUI`, which listens through
it.

- `Transcriber` replaces `Dictation` with the same face (`state`,
  `finalized`, `volatile`, `level`, `problem`, `start`, `stop`, `cancel`),
  so Chat's and Today's composers changed by a line. At each start it reads
  the app's `SpeechConfiguration` (its settings, keys and session) and
  plans the source; a source that cannot run listens on the device and
  says why in `notice`. `start(keepRecording:)` keeps the audio as a 16 kHz
  WAV for a batch pass after it.
- Each vendor's live protocol is a `LiveWire`: its address, how its
  credential is presented, the audio it reads (16-bit PCM at 16 kHz, or
  24 kHz for OpenAI), its opening and closing frames, and a parser of its
  messages into guesses and final words. The parsers are pure and tested
  against each vendor's documented messages.
- `BatchTranscriber` makes a recording into text through the same choice:
  the device's model over the file, the owner's key (one upload, or Soniox's
  file, job and poll), or the substrate's `transcriptions` route.
- `SpeechSettingsSections` is the settings every app shows: the source, the
  vendor, the key where it is the owner's (with a link to get one), and the
  substrate's models where it offers them. Chat shows it under Voice, Today
  at the top of Settings.
- A key goes to its vendor's address alone, and a redirect is never
  followed.

### The recorder

The recorder lives in the owner's homelab repository, so this pull request
changes nothing there. It adopts the library in three steps:

1. Add `SubstrateKit` as a package and link `SubstrateSpeech`.
2. Replace `Capture/Transcriber.swift`'s on-device-then-LiteLLM chain with
   `BatchTranscriber(configuration: .app("Mneme", sessions: …))` over the
   recorded file (converted to 16 kHz mono WAV), and `Capture/Dictation.swift`
   with `Transcriber`; ring recordings keep `.onDevice`.
3. Replace the Transcription settings section with `SpeechSettingsSections`.
   Through the substrate, the gateway key the app carries today is no
   longer needed.

Mneme Voice on the Mac keeps its own provider table until the library has
what it uses that this one does not: two tracks, speakers, vocabulary and a
prompt.

## Later

- **Text to speech.** The owner's request named it once; the apps' need
  today is speech to text. Reading a reply aloud is the same three sources
  (`AVSpeechSynthesizer`, a substrate-minted ElevenLabs `tts_websocket`
  token, the owner's key) and would sit in the same library.
- **The repository's own key on the server**: a source that uses the
  owner's `llm/provider` OpenAI key, held by the substrate, for transcription
  too, without the operator.
- **Vocabulary and a prompt** (names from the repository's contacts), and
  **two tracks** with speakers, for the recorder.
- **Android**: the wire and the settings are portable in shape; the audio
  and the socket are Apple's here.
