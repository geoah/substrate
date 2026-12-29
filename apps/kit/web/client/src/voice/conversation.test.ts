import { describe, expect, it, vi } from "vitest"
import {
  VoiceClient,
  fetchVoiceCapabilities,
  visibleVoiceWork,
  type VoiceClientSnapshot,
} from "./client"
import { SubstrateClient } from "../client"
import {
  decodeVoiceFrame,
  encodeVoiceFrame,
  FRAME_KIND_PCM16,
} from "./protocol"

function authenticatedClient() {
  const client = new SubstrateClient(
    "https://console.example.com",
    "test-token"
  )
  vi.spyOn(client, "json").mockResolvedValue({ ticket: "ticket-99" })
  return client
}

class FakeVoiceWS extends EventTarget {
  static OPEN = 1
  readyState = FakeVoiceWS.OPEN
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

describe("live conversations", () => {
  it("replaces only the matching progress when a card or handoff appears", () => {
    const search = (callId: string) => ({
      callId,
      toolCallId: callId,
      tool: "query",
    })
    const handoff = { callId: "m", summary: "Checking notes" }
    expect(
      visibleVoiceWork(
        [handoff, search("a"), search("b"), { ...search("c"), callId: "m" }],
        new Set(["b"])
      )
    ).toEqual([handoff, search("a")])
  })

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
    const api = authenticatedClient()
    const client = new VoiceClient({
      agent: "substrate.reamde.dev/assistant/moss",
      client: api,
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
    expect(api.json).not.toHaveBeenCalled()
  })

  it("encodes/decodes voice binary frames", () => {
    const wire = encodeVoiceFrame(
      FRAME_KIND_PCM16,
      5,
      new Uint8Array([1, 2, 3, 4])
    )
    const out = decodeVoiceFrame(wire)
    expect(out.codec).toBe(FRAME_KIND_PCM16)
    expect(out.epoch).toBe(5)
    expect(Array.from(out.payload)).toEqual([1, 2, 3, 4])
  })

  it("fetches voice capabilities and drives ticket WS lifecycle", async () => {
    const api = authenticatedClient()
    vi.mocked(api.json).mockResolvedValueOnce({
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
    })

    const caps = await fetchVoiceCapabilities(api)
    expect(caps).toHaveLength(1)
    expect(caps[0]?.name).toBe("moss")

    const ws = new FakeVoiceWS()
    const enqueued: number[] = []
    const flushed: number[] = []
    let snap: VoiceClientSnapshot | undefined
    let capture!: (pcm: Uint8Array) => void
    let playback!: (playing?: boolean, epoch?: number) => void
    const changed = vi.fn()
    const render = vi.fn()

    const client = new VoiceClient({
      agent: "substrate.reamde.dev/assistant/moss",
      client: api,
      webSocketFactory: (url) => {
        expect(url).toContain("ticket=ticket-99")
        queueMicrotask(() => ws.open())
        return ws as unknown as WebSocket
      },
      audioFactory: ({ onCapturePCM, onLevels }) => {
        capture = onCapturePCM
        playback = (playing = true, epoch = 1) =>
          onLevels({
            epoch,
            playing,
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
      onThreadChanged: changed,
      onStateChange: (s) => {
        render()
        snap = s
      },
    })

    await client.start()
    expect(client.sendText("Hold this draft")).toBe(false)
    expect(ws.sent).toHaveLength(1)
    ws.push(
      JSON.stringify({
        type: "session.ready",
        sessionId: "s-1",
        proactive: true,
        threadId: "th-daily",
        agent: "substrate.reamde.dev/assistant/moss",
        voice: "Aoede",
      })
    )
    expect(snap?.threadId).toBe("th-daily")
    ws.push(
      JSON.stringify({
        type: "proactive.prompt",
        summary: "Another conversation has an update.",
      })
    )
    expect(snap?.notice).toBe("Another conversation has an update.")
    expect(snap?.transcript).toEqual([])
    client.dismissNotice()
    expect(snap?.notice).toBeUndefined()
    ws.push(
      JSON.stringify({ type: "error", message: "No transcript available." })
    )
    expect(snap?.notice).toBe("No transcript available.")
    expect(snap?.phase).toBe("listening")
    client.setProactiveSpeech(true)
    expect(ws.sent.at(-1)).toContain('"proactiveSpeech":true')
    expect(snap?.proactiveSpeech).toBe(false)
    ws.push(
      JSON.stringify({ type: "session.preferences", proactiveSpeech: true })
    )
    expect(snap?.proactiveSpeech).toBe(true)
    expect(client.sendText("Check providers")).toBe(true)
    expect(changed).not.toHaveBeenCalled()

    ws.push(
      JSON.stringify({
        type: "transcript.user",
        text: "Check providers",
        final: true,
        messageId: "msg-u1",
      })
    )
    expect(snap?.transcript.at(-1)?.messageId).toBe("msg-u1")
    expect(snap?.transcript).toHaveLength(1)
    expect(changed).toHaveBeenCalledWith("th-daily")
    changed.mockClear()

    ws.push(encodeVoiceFrame(FRAME_KIND_PCM16, 1, new Uint8Array([9, 8])))
    expect(enqueued).toEqual([1])

    playback()
    render.mockClear()
    for (let i = 0; i < 100; i++) playback()
    expect(render).not.toHaveBeenCalled()
    expect(changed).not.toHaveBeenCalled()
    ws.push(JSON.stringify({ type: "turn.complete" }))
    expect(snap?.phase).toBe("speaking")
    ws.push(
      JSON.stringify({
        type: "transcript.assistant",
        text: "Unheard",
        epoch: 1,
      })
    )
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
    expect(snap?.transcript.at(-1)?.text).toBe("Unheard")
    ws.push(encodeVoiceFrame(FRAME_KIND_PCM16, 1, new Uint8Array([7, 6])))
    expect(enqueued).toEqual([1])

    expect(
      ws.sent.some(
        (s) =>
          typeof s === "string" &&
          s.includes('"barge_in"') &&
          s.includes('"epoch":1')
      )
    ).toBe(true)
    playback(true, 1)
    expect(snap?.phase).toBe("listening")
    ws.push(JSON.stringify({ type: "turn.interrupted", epoch: 2 }))
    expect(snap?.transcript.at(-1)?.messageId).toBe("msg-u1")
    expect(flushed).toEqual([2])
    playback(false, 2)
    const event = (type: string, fields: Record<string, unknown>) =>
      ws.push(JSON.stringify({ type, ...fields }))
    const progress = (callId: string, toolCallId: string, state: string) =>
      event("moss.progress", { callId, toolCallId, tool: "query", state })
    event("moss.working", { callId: "parent", summary: "Checking tasks" })
    progress("parent", "a", "started")
    progress("parent", "b", "started")
    progress("parent", "b", "started")
    const line = {
      icon: "records",
      action: "Search tasks",
      doing: "Searching tasks",
      done: "Searched tasks",
    }
    event("moss.progress", {
      callId: "direct",
      toolCallId: "direct",
      tool: "query",
      state: "started",
      line,
    })
    expect(snap?.work).toHaveLength(4)
    expect(snap?.work.at(-1)).toMatchObject({ toolCallId: "direct", line })
    progress("parent", "b", "finished")
    expect(snap?.work).toContainEqual(
      expect.objectContaining({ toolCallId: "a", line: undefined })
    )
    event("tool.cancel", { callIds: ["parent"] })
    expect(snap?.work).toHaveLength(1)
    event("moss.done", { callId: "parent" })
    expect(snap?.phase).toBe("working")
    progress("direct", "direct", "finished")
    expect(snap?.phase).toBe("listening")
    expect(snap?.work).toEqual([])
    await client.stop(false)
    expect(client.sendText("Keep draft")).toBe(false)
    expect(snap?.threadId).toBeUndefined()
  })

  it("shows every line once when words are finished after the answer began", async () => {
    const ws = new FakeVoiceWS()
    let snap: VoiceClientSnapshot | undefined
    const client = new VoiceClient({
      client: authenticatedClient(),
      agent: "substrate.reamde.dev/assistant/moss",
      webSocketFactory: () => {
        queueMicrotask(() => ws.open())
        return ws as unknown as WebSocket
      },
      audioFactory: async () => ({
        enqueuePCM16: vi.fn(),
        flushPlayback: vi.fn(),
        setMuted: vi.fn(),
        stop: vi.fn().mockResolvedValue(undefined),
      }),
      onStateChange: (s) => {
        snap = s
      },
    })
    await client.start()
    const say = (role: string, text: string, messageId?: string) =>
      ws.push(
        JSON.stringify({
          type: `transcript.${role}`,
          text,
          final: !!messageId,
          messageId,
        })
      )
    const lines = () => snap?.transcript.map((t) => `${t.role}: ${t.text}`)

    // The provider reports the turn's end, and nothing before it.
    for (const turn of [1, 2]) {
      say("user", "And")
      say("user", `And question ${turn}`)
      const asked = snap?.transcript.at(-1)?.id
      say("assistant", "Answer")
      say("assistant", `Answer ${turn}`)
      say("user", `And question ${turn}`, `u${turn}`)
      expect(snap?.transcript.at(-2)).toMatchObject({
        id: asked,
        messageId: `u${turn}`,
        final: true,
      })
      say("assistant", `Answer ${turn}`, `a${turn}`)
    }
    const exchanges = [
      "user: And question 1",
      "assistant: Answer 1",
      "user: And question 2",
      "assistant: Answer 2",
    ]
    expect(lines()).toEqual(exchanges)

    // Words that cut an answer short come after what was heard of it.
    say("assistant", "A long answer that goes on")
    say("user", "Wait")
    ws.push(JSON.stringify({ type: "turn.interrupted", epoch: 2 }))
    say("assistant", "A long answer", "a3")
    expect(lines()?.slice(4)).toEqual([
      "assistant: A long answer",
      "user: Wait",
    ])
    say("user", "Wait a moment")
    expect(lines()?.slice(4)).toEqual([
      "assistant: A long answer",
      "user: Wait a moment",
    ])
    await client.stop(false)
  })
})
