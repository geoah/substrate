# Live conversations in Chat

Research and design notes, 12 December 2026. The [wire contract](../api.md#live-conversation-events)
is the current implementation. The device mappings below are integration guidance.
They do not claim hardware validation.

## What other systems tell us

- [ChatGPT Voice](https://help.openai.com/en/articles/20001274-chatgpt-voice)
  lets people type and read in the same chat while using voice.
  [Claude voice mode](https://support.claude.com/en/articles/11101966-use-voice-mode)
  supports connected tools and push-to-talk in noisy places. Preserve the
  draft when connecting, keep tool results in the conversation, and give
  people a direct way to interrupt even when speech detection struggles.
- [Moshi](https://arxiv.org/abs/2410.00037) models the two speakers in parallel.
  A client also has two independent clocks. A provider can finish generating
  well before the listener hears the last word. Keep capture open through
  playback and tool calls. Keep Stop available until the output actually drains.
- [Full-Duplex-Bench](https://arxiv.org/abs/2503.04721) tests pauses, backchannels,
  turn taking and interruptions separately. [Full-Duplex-Bench v3](https://arxiv.org/abs/2604.04847)
  extends testing to multi-step tools and disfluent human speech. Include
  corrections mid-request and a second question during a search in trials.
  [LiveKit](https://docs.livekit.io/agents/logic/turns/)
  distinguishes brief acknowledgements from intentional interruptions.
  The local energy threshold is a fast heuristic. Measure false cuts on
  speakerphone before making it more sensitive. A gesture or button is
  unambiguous and should cut audio immediately.
- [OpenAI's voice guide](https://developers.openai.com/api/docs/guides/voice-prompting)
  discusses short spoken preambles. Say what the search is for once, skip
  filler for ordinary conversation, and report an outcome only after the
  result. A display can show activity even when the model says nothing.
  Never start a second speech stream just to read tool names.
- [Gemini Live tools](https://ai.google.dev/gemini-api/docs/live-api/tools)
  can return while the user is still talking. In default/minimal mode, use
  nonblocking calls and deliver results when idle. Higher thinking levels
  do not support that scheduling contract. Keep expensive reasoning in
  Moss. [Gemini's history handshake](https://ai.google.dev/api/live#HistoryConfig)
  can preload a thread without asking the model to answer it again.
  A resumed provider connection uses its handle only. Send subsequent
  [typed turns](https://ai.google.dev/gemini-api/docs/live-api/capabilities#send-text)
  on the realtime stream alongside the microphone.
- [Home Assistant satellites](https://contributors.home-assistant.io/core/entities/assist-satellite/)
  distinguish announcing from starting a conversation and explicitly track
  playback completion. A notification may be useful without opening a mic
  or speaking into a room.

## One thread, several ways to use it

A typed turn and a spoken turn both land as messages. The live connection
adds short-lived audio, provisional transcripts and work in flight. Its
events must never create a second history. Refresh on committed changes,
never on microphone level, playback ticks or partial words. A draft stays
with its author until the voice transport is ready to send it.

Both browser surfaces use the same [web kit client](../../apps/kit/web/client/README.md#live-voice-in-a-chat-thread)
for capture, resampling, playback, the WebSocket and event handling. The
Apple app keeps its native audio engine and the same server protocol.
A companion can implement that protocol without shipping either UI.

The provider call identifies a handoff. Within it, each Moss tool call
has its own transcript id. Two searches can finish in reverse order.
Show what is running in the present tense, using the same language for
typed and spoken work. A job handle means the work is still running.
A cancellation belongs to one call. Stopping sound does not undo a write.
See [background work](../decisions/0200-a-background-tool-returns-a-handle-and-its-result-resumes-the-thread.md)
and [tool replay](../decisions/0201-a-continued-thread-replays-its-tool-exchanges.md).

A session's permission to volunteer news is separate from its ability
to answer the person. Default to silent unsolicited updates. A route
change or do-not-disturb event must first stop local playback, then
withdraw permission. Avoid announcing past jobs on reconnect. A generic
alert about another thread cannot authorize an action there.

## Device boundaries

| Surface | Findings and prior work | Contract for the next adapter |
| --- | --- | --- |
| Even Realities G2 and R1 | The companion prototype decodes LC3 from the glasses and renders a compact HUD. The [Even Hub SDK](https://hub.evenrealities.com/docs/enterprise/evenhub) offers decoded PCM. The [ASR sample](https://github.com/even-realities/evenhub-templates/tree/main/asr) demonstrates streaming from the mic. | Normalize to mono 16 kHz PCM16 once. Send partial captions to one replaceable line, coalesce display writes, and retain final messages on the phone. Choose the output route independently. The prototype permits proactive audio only through headphones. Revoke on route loss, lock-policy change or meeting mode. |
| Meta Neural Band and a shortcut pad | The prior testbench translates gestures to commands. [Meta's web apps](https://developers.meta.com/wearables/web-apps/) target Meta's display glasses. [Kinesis](https://github.com/callbacked/kinesis) is an experimental desktop controller. Neither establishes always-on iOS support for a third-party companion. | Map discrete local actions to start, stop playback, mute, or end. Suppress repeats at the input source. Keep gesture samples off the wire. A stop action never doubles as a denial or approval. Test lock, background suspension and reconnect on hardware. |
| Home Assistant Voice Preview Edition | The [experimental bridge](../voice-pe.md) uses ESPHome's native API, a center-button toggle and local WAV playback. It stays off the idle control socket. The [firmware](https://github.com/esphome/home-assistant-voice-pe) and [Assist actions](https://www.home-assistant.io/integrations/assist_satellite) distinguish device playback from a live conversation. | Respect the hardware mute switch and room policy. Stop the player and invalidate the old audio epoch together. Use a chime or a generic alert on shared speakers. Keep the idle channel under its own local policy. Test echo and stop-word behavior before assuming simultaneous capture and playback. |

## Verification before a device rollout

1. Replay a typed question, a spoken follow-up and a second typed turn on
   the same thread. Check order, a single final row per utterance, connection
   loss during startup, and both fresh and resumed provider connections.
2. Hold a transcript write, overlap identical searches, cancel one, finish
   the other and deliver a late result. Audio must still flow. Compare call
   ids, persisted outcomes and what the activity indicator shows.
3. Measure end of speech to first audible sample, interruption to last
   audible sample, and false cuts per session for pauses, “mm-hmm”,
   double talk and room noise. Record p50 and p95 per route, including
   cold starts. Use monotonic client times and synthetic phrases. Keep raw
   audio, private arguments and transcript text out of telemetry.
4. Try an old job, a new job, a second thread's approval and a route
   change mid-alert. Verify silence when permission is absent and that
   a spoken “yes” cannot accept the other thread's request. Repeat on a
   locked phone and on the room speaker. Simulated sockets cannot establish
   real latency, acoustic echo rejection, or operating-system wake behavior.
