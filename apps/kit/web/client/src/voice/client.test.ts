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
})
