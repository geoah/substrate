import { describe, expect, it, vi } from "vitest"
import { SubstrateClient } from "../client"
import { VoiceClient, type VoiceClientSnapshot } from "./client"
import { encodeVoiceFrame, FRAME_KIND_PCM16 } from "./protocol"

class FakeWebSocket extends EventTarget {
  static OPEN = 1
  readyState = FakeWebSocket.OPEN
  binaryType: BinaryType = "arraybuffer"
  sent: (string | Uint8Array)[] = []

  send(data: string | Uint8Array) {
    this.sent.push(data)
  }

  close() {
    this.readyState = 3
    this.dispatchEvent(new Event("close"))
  }

  triggerOpen() {
    this.dispatchEvent(new Event("open"))
  }

  triggerMessage(data: unknown) {
    this.dispatchEvent(new MessageEvent("message", { data }))
  }
}

describe("VoiceClient", () => {
  it("preserves a fatal quota refusal and clears it on the next session", async () => {
    const api = new SubstrateClient("https://sub.example.com", "fixture")
    vi.spyOn(api, "json").mockResolvedValue({ ticket: "ticket" })
    const sockets: FakeWebSocket[] = []
    const client = new VoiceClient({
      client: api,
      agent: "substrate.reamde.dev/assistant/moss",
      webSocketFactory: () => {
        const socket = new FakeWebSocket()
        sockets.push(socket)
        queueMicrotask(() => socket.triggerOpen())
        return socket as unknown as WebSocket
      },
      audioFactory: async () => ({
        enqueuePCM16: vi.fn(),
        flushPlayback: vi.fn(),
        setMuted: vi.fn(),
        stop: vi.fn().mockResolvedValue(undefined),
      }),
      onStateChange: vi.fn(),
    })
    await client.start()
    const retryAt = "2026-12-19T00:00:00Z"
    sockets[0].triggerMessage(
      JSON.stringify({
        type: "error",
        fatal: true,
        message: "Daily token limit",
        code: "guard",
        reason: "quota",
        limitKind: "shared_tokens",
        retryAt,
      })
    )
    expect(client.getSnapshot()).toMatchObject({
      phase: "error",
      error: "Daily token limit",
      errorReason: "quota",
      limitKind: "shared_tokens",
      retryAt,
    })
    await client.start()
    expect(client.getSnapshot().limitKind).toBeUndefined()
    expect(client.getSnapshot().retryAt).toBeUndefined()
    expect(client.getSnapshot().errorReason).toBeUndefined()
    await client.stop()
  })

  it("starts muted for a typed session and asks for the microphone at the first unmute", async () => {
    const api = new SubstrateClient("https://sub.example.com", "fixture")
    vi.spyOn(api, "json").mockResolvedValue({ ticket: "ticket" })
    const socket = new FakeWebSocket()
    let answer: (allowed: boolean) => void = () => {}
    const setMuted = vi.fn((muted: boolean) =>
      muted
        ? undefined
        : new Promise<void>((resolve, reject) => {
            answer = (allowed) =>
              allowed ? resolve() : reject(new Error("NotAllowedError"))
          })
    )
    const audioFactory = vi.fn(async () => ({
      enqueuePCM16: vi.fn(),
      flushPlayback: vi.fn(),
      setMuted,
      stop: vi.fn().mockResolvedValue(undefined),
    }))
    const client = new VoiceClient({
      client: api,
      agent: "substrate.reamde.dev/assistant/moss",
      muted: true,
      webSocketFactory: () => {
        queueMicrotask(() => socket.triggerOpen())
        return socket as unknown as WebSocket
      },
      audioFactory,
      onStateChange: vi.fn(),
    })
    await client.start()
    expect(audioFactory).toHaveBeenCalledWith(
      expect.objectContaining({ muted: true })
    )
    expect(client.getSnapshot().muted).toBe(true)

    client.setMuted(false)
    expect(client.getSnapshot().muted).toBe(true)
    answer(false)
    await vi.waitFor(() =>
      expect(client.getSnapshot().notice).toMatch(/microphone could not/)
    )
    expect(client.getSnapshot().muted).toBe(true)

    client.setMuted(false)
    answer(true)
    await vi.waitFor(() => expect(client.getSnapshot().muted).toBe(false))
    expect(client.getSnapshot().notice).toBeUndefined()

    // Muted again while the browser still asks: the answer opens nothing.
    client.setMuted(false)
    client.setMuted(true)
    answer(true)
    await new Promise((resolve) => setTimeout(resolve))
    expect(client.getSnapshot().muted).toBe(true)
    await client.stop()
  })

  it("mints a ticket, sends session.start, enforces epoch fence, and handles approvals", async () => {
    const fakeWS = new FakeWebSocket()
    const enqueued: number[] = []
    const flushed: number[] = []

    const api = new SubstrateClient("https://sub.example.com", "tok-secret")
    const request = vi
      .spyOn(api, "json")
      .mockResolvedValue({ ticket: "tkt-123" })
    const handleTool = vi.fn(
      (_name: string, _args: Record<string, unknown>, signal: AbortSignal) =>
        new Promise<Record<string, unknown>>((resolve) => {
          signal.addEventListener("abort", () => resolve({ late: true }))
        })
    )

    let lastSnap: VoiceClientSnapshot | undefined
    const client = new VoiceClient({
      client: api,
      clientTools: [{ name: "show_card" }],
      onClientTool: handleTool,
      agent: "substrate.reamde.dev/assistant/moss",

      webSocketFactory: () => {
        queueMicrotask(() => fakeWS.triggerOpen())
        return fakeWS as unknown as WebSocket
      },
      audioFactory: () =>
        Promise.resolve({
          enqueuePCM16: (_pcm, epoch) => enqueued.push(epoch),
          flushPlayback: (epoch) => flushed.push(epoch),
          setMuted: () => {},
          stop: () => Promise.resolve(),
        }),
      onStateChange: (s) => {
        lastSnap = s
      },
    })

    await client.start()
    expect(request).toHaveBeenCalledWith("POST", "/api/v1/voice/tickets")
    expect(fakeWS.sent.length).toBe(1)
    expect(JSON.parse(fakeWS.sent[0] as string)).toMatchObject({
      type: "session.start",
      agent: "substrate.reamde.dev/assistant/moss",
    })

    fakeWS.triggerMessage(
      JSON.stringify({
        type: "session.ready",
        sessionId: "s1",
        threadId: "th-1",
        agent: "substrate.reamde.dev/assistant/moss",
        voice: "Aoede",
        codec: "pcm16",
        sampleRateIn: 16000,
        sampleRateOut: 24000,
        resumed: true,
      })
    )
    expect(lastSnap?.phase).toBe("listening")
    expect(lastSnap?.threadId).toBe("th-1")

    const invoke = (name: string) =>
      fakeWS.triggerMessage(
        JSON.stringify({
          type: "tool.call",
          callId: "device",
          name,
          arguments: {},
        })
      )
    invoke("other")
    expect(handleTool).not.toHaveBeenCalled()
    invoke("show_card")
    expect(handleTool).toHaveBeenCalledOnce()
    const before = fakeWS.sent.length
    fakeWS.triggerMessage(
      JSON.stringify({ type: "tool.cancel", callIds: ["device"] })
    )
    await Promise.resolve()
    expect(handleTool.mock.calls[0]?.[2].aborted).toBe(true)
    expect(fakeWS.sent).toHaveLength(before)

    // Epoch 1 frame accepted
    fakeWS.triggerMessage(
      encodeVoiceFrame(FRAME_KIND_PCM16, 1, new Uint8Array([1, 2]))
    )
    expect(enqueued).toEqual([1])

    // Client triggers bargeIn -> epoch bumps to 2 and flush fires
    client.bargeIn()
    expect(flushed).toEqual([2])
    expect(lastSnap?.epoch).toBe(2)

    // Stale epoch 1 frame MUST be discarded!
    fakeWS.triggerMessage(
      encodeVoiceFrame(FRAME_KIND_PCM16, 1, new Uint8Array([3, 4]))
    )
    expect(enqueued).toEqual([1])

    // Pending approval surfaces and decision emits control message
    fakeWS.triggerMessage(
      JSON.stringify({
        type: "approval.pending",
        kind: "substrate.reamde.dev/llm/approval",
        id: "appr-1",
        version: 1,
        threadId: "th-1",
        summary: "Approve send?",
      })
    )
    expect(lastSnap?.phase).toBe("approval")
    expect(lastSnap?.pendingApprovals).toHaveLength(1)

    client.decideApproval(
      "appr-1",
      "substrate.reamde.dev/llm/approval",
      "approve"
    )
    expect(JSON.parse(fakeWS.sent[fakeWS.sent.length - 1] as string)).toEqual({
      type: "approval.decide",
      id: "appr-1",
      kind: "substrate.reamde.dev/llm/approval",
      decision: "approve",
    })

    await client.stop(false)
  })

  it("handles sonioxomnio wire metadata, native full-duplex, playback.position, and non-final clears", async () => {
    const fakeWS = new FakeWebSocket()
    const api = new SubstrateClient("https://sub.example.com", "tok-secret")
    vi.spyOn(api, "json").mockResolvedValue({ ticket: "tkt-soniox" })

    let captureCb: ((pcm: Uint8Array) => void) | undefined
    let levelsCb:
      | ((levels: {
          epoch: number
          playing: boolean
          playedMs: number
          playbackRms: number
          captureRms: number
        }) => void)
      | undefined
    const flushed: number[] = []
    let lastSnap: VoiceClientSnapshot | undefined

    const client = new VoiceClient({
      client: api,
      agent: "substrate.reamde.dev/assistant/moss",
      provider: "substrate.reamde.dev/llm/provider/soniox",
      model: "omnio-v1",
      webSocketFactory: () => {
        queueMicrotask(() => fakeWS.triggerOpen())
        return fakeWS as unknown as WebSocket
      },
      audioFactory: (cbs) => {
        captureCb = cbs.onCapturePCM
        levelsCb = cbs.onLevels
        return Promise.resolve({
          enqueuePCM16: () => {},
          flushPlayback: (epoch) => flushed.push(epoch),
          setMuted: () => {},
          stop: () => Promise.resolve(),
        })
      },
      onStateChange: (s) => {
        lastSnap = s
      },
    })

    await client.start()
    expect(JSON.parse(fakeWS.sent[0] as string)).toMatchObject({
      type: "session.start",
      provider: "substrate.reamde.dev/llm/provider/soniox",
      model: "omnio-v1",
    })

    fakeWS.triggerMessage(
      JSON.stringify({
        type: "session.ready",
        sessionId: "s-soniox",
        threadId: "th-s",
        agent: "substrate.reamde.dev/assistant/moss",
        provider: "substrate.reamde.dev/llm/provider/soniox",
        wire: "sonioxomnio",
        model: "omnio-v1",
        voice: "Emma",
        codec: "pcm16",
        sampleRateIn: 16000,
        sampleRateOut: 24000,
      })
    )
    expect(lastSnap?.wire).toBe("sonioxomnio")
    expect(lastSnap?.provider).toBe("substrate.reamde.dev/llm/provider/soniox")
    expect(lastSnap?.model).toBe("omnio-v1")

    // Entering playback emits playback.position(playing: true).
    levelsCb?.({
      epoch: 1,
      playing: true,
      playedMs: 120,
      playbackRms: 0.2,
      captureRms: 0.01,
    })
    expect(JSON.parse(fakeWS.sent[fakeWS.sent.length - 1] as string)).toEqual({
      type: "playback.position",
      epoch: 1,
      playedMs: 120,
      playing: true,
    })

    // Loud mic frames while playing on sonioxomnio do NOT trigger local auto barge-in.
    const loud = new Int16Array(320).fill(12000)
    const loudBytes = new Uint8Array(loud.buffer)
    for (let i = 0; i < 6; i++) captureCb?.(loudBytes)
    expect(flushed).toEqual([])
    expect(lastSnap?.epoch).toBe(1)

    // Stopping playback emits playback.position(playing: false).
    levelsCb?.({
      epoch: 1,
      playing: false,
      playedMs: 480,
      playbackRms: 0,
      captureRms: 0,
    })
    expect(JSON.parse(fakeWS.sent[fakeWS.sent.length - 1] as string)).toEqual({
      type: "playback.position",
      epoch: 1,
      playedMs: 480,
      playing: false,
    })

    // Partial user caption replaces, then empty non-final clears it.
    fakeWS.triggerMessage(
      JSON.stringify({
        type: "transcript.user",
        text: "hel",
        final: false,
        replace: true,
      })
    )
    expect(lastSnap?.transcript.map((t) => t.text)).toEqual(["hel"])
    fakeWS.triggerMessage(
      JSON.stringify({
        type: "transcript.user",
        text: "hello",
        final: false,
        replace: true,
      })
    )
    expect(lastSnap?.transcript.map((t) => t.text)).toEqual(["hello"])
    fakeWS.triggerMessage(
      JSON.stringify({
        type: "transcript.user",
        text: "",
        final: false,
        replace: true,
      })
    )
    expect(lastSnap?.transcript).toEqual([])

    await client.stop(false)
  })
})
