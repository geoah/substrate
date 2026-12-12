# Substrate Chat (Web Voice)

Browser live bidirectional voice client for Moss and other voice-enabled agents
on a Substrate repository, built on the `@substrate/auth`, `@substrate/client`,
and `@substrate/react` workspace libraries.

The [web kit](../../kit/web/client/README.md#live-voice-in-a-chat-thread) owns
the connection, shared with the console. Both clients use the same transcript,
interruption and tool progress events.

- Mints a short-lived single-use ticket via `POST /api/v1/voice/tickets` so
  bearer credentials never enter WebSocket URLs.
- Streams 16 kHz mono PCM16 microphone audio and 24 kHz PCM16 playback via an
  AudioWorklet with hardware echo cancellation (`echoCancellation: true`) and
  epoch-fenced instant barge-in flushing.
- Shares standard `mode: chat` `llm/thread` records with text chat.
- Shows tool activity and silent updates. The bell opts in to spoken background
  updates until this connection ends.
