import { describe, expect, it, vi } from "vitest"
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
  it("mints a ticket, sends session.start, enforces epoch fence, and handles approvals", async () => {
    const fakeWS = new FakeWebSocket()
    const enqueued: number[] = []
    const flushed: number[] = []

    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: () =>
        Promise.resolve({
          ticket: "tkt-123",
          expiresAt: "2026-12-06T23:59:00Z",
        }),
    }) as unknown as typeof fetch

    let lastSnap: VoiceClientSnapshot | undefined
    const client = new VoiceClient({
      baseUrl: "https://sub.example.com",
      token: "tok-secret",
      agent: "substrate.reamde.dev/assistant/moss",
      fetchImpl: fetchMock,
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
})
