import { describe, expect, it, vi } from "vitest"
import {
  ConsoleVoiceClient,
  decodeConsoleVoiceFrame,
  encodeConsoleVoiceFrame,
  fetchConsoleVoiceCapabilities,
  FRAME_KIND_PCM16,
  type ConsoleVoiceSnapshot,
} from "./voice-client"

class FakeConsoleWS extends EventTarget {
  static OPEN = 1
  readyState = FakeConsoleWS.OPEN
  binaryType: BinaryType = "arraybuffer"
  sent: (string | Uint8Array)[] = []

  send(data: string | Uint8Array) {
    this.sent.push(data)
  }

  close() {
    this.readyState = 3
    this.dispatchEvent(new Event("close"))
  }

  open() {
    this.dispatchEvent(new Event("open"))
  }

  push(data: unknown) {
    this.dispatchEvent(new MessageEvent("message", { data }))
  }
}

describe("console voice client", () => {
  it("releases a microphone that finishes opening after stop", async () => {
    const stop = vi.fn().mockResolvedValue(undefined)
    const socket = vi.fn()
    let release!: () => void
    const opened = new Promise<void>((resolve) => {
      release = resolve
    })
    let request!: () => void
    const requested = new Promise<void>((resolve) => {
      request = resolve
    })
    const client = new ConsoleVoiceClient({
      agent: "substrate.reamde.dev/assistant/moss",
      token: "tok",
      fetchImpl: vi
        .fn()
        .mockResolvedValue({
          ok: true,
          json: async () => ({ ticket: "test" }),
        }),
      webSocketFactory: socket,
      onStateChange: () => {},
      audioFactory: async () => {
        request()
        await opened
        return {
          stop,
          enqueuePCM16: vi.fn(),
          flushPlayback: vi.fn(),
          setMuted: vi.fn(),
        }
      },
    })
    const starting = client.start()
    await requested
    await client.stop()
    release()
    await starting
    expect(stop).toHaveBeenCalledOnce()
    expect(socket).not.toHaveBeenCalled()
  })

  it("encodes/decodes voice binary frames", () => {
    const wire = encodeConsoleVoiceFrame(
      FRAME_KIND_PCM16,
      5,
      new Uint8Array([1, 2, 3, 4])
    )
    const out = decodeConsoleVoiceFrame(wire)
    expect(out.codec).toBe(FRAME_KIND_PCM16)
    expect(out.epoch).toBe(5)
    expect(Array.from(out.payload)).toEqual([1, 2, 3, 4])
  })

  it("fetches voice capabilities and drives ticket WS lifecycle", async () => {
    const fetchCaps = vi.fn().mockResolvedValue({
      ok: true,
      json: () =>
        Promise.resolve({
          agents: [
            {
              agent: "substrate.reamde.dev/assistant/moss",
              name: "moss",
              provider: "gemini",
              model: "gemini-4-live",
              voice: "Aoede",
              mode: "dualbrain",
              source: "owner",
              ready: true,
              idleTimeoutSeconds: 60,
              maxSessionSeconds: 1800,
              proactive: true,
              storeAudio: false,
            },
          ],
        }),
    }) as unknown as typeof fetch

    const caps = await fetchConsoleVoiceCapabilities(fetchCaps, "tok-1")
    expect(caps).toHaveLength(1)
    expect(caps[0]?.name).toBe("moss")

    const ws = new FakeConsoleWS()
    const enqueued: number[] = []
    const flushed: number[] = []
    let snap: ConsoleVoiceSnapshot | undefined
    let capture!: (pcm: Uint8Array) => void
    let playback!: () => void

    const client = new ConsoleVoiceClient({
      agent: "substrate.reamde.dev/assistant/moss",
      token: "tok-1",
      origin: "https://console.example.com",
      fetchImpl: vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({ ticket: "ticket-99" }),
      }),
      webSocketFactory: (url) => {
        expect(url).toContain("ticket=ticket-99")
        queueMicrotask(() => ws.open())
        return ws as unknown as WebSocket
      },
      audioFactory: ({ onCapturePCM, onLevels }) => {
        capture = onCapturePCM
        playback = () =>
          onLevels({
            playing: true,
            playedMs: 150,
            captureRms: 0.1,
            playbackRms: 0.04,
          })
        return Promise.resolve({
          enqueuePCM16: (_pcm, ep) => enqueued.push(ep),
          flushPlayback: (ep) => flushed.push(ep),
          setMuted: () => {},
          stop: () => Promise.resolve(),
        })
      },
      onStateChange: (s) => {
        snap = s
      },
    })

    await client.start()
    ws.push(
      JSON.stringify({
        type: "session.ready",
        sessionId: "s-1",
        threadId: "th-daily",
        agent: "substrate.reamde.dev/assistant/moss",
        voice: "Aoede",
      })
    )
    expect(snap?.threadId).toBe("th-daily")

    ws.push(
      JSON.stringify({
        type: "transcript.user",
        text: "Check providers",
        final: true,
        messageId: "msg-u1",
      })
    )
    expect(snap?.transcript.at(-1)?.messageId).toBe("msg-u1")

    ws.push(
      encodeConsoleVoiceFrame(FRAME_KIND_PCM16, 1, new Uint8Array([9, 8]))
    )
    expect(enqueued).toEqual([1])

    playback()
    const speech = new Uint8Array(640).fill(16)
    capture(speech)
    capture(new Uint8Array(640))
    for (let i = 0; i < 3; i++) capture(speech)
    expect(flushed).toEqual([])
    capture(speech)
    expect(flushed).toEqual([2])
    ws.push(
      JSON.stringify({ type: "transcript.assistant", text: "old", epoch: 1 })
    )
    expect(snap?.transcript.at(-1)?.messageId).toBe("msg-u1")
    ws.push(
      encodeConsoleVoiceFrame(FRAME_KIND_PCM16, 1, new Uint8Array([7, 6]))
    )
    expect(enqueued).toEqual([1])

    await client.stop(false)
  })
})
