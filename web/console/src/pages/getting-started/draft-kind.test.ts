import { afterEach, describe, expect, it, vi } from "vitest"

import { clearSession } from "@/lib/api/session"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { kindDraftSchema, type KindDraft } from "./draft-kind"
import { planTurn } from "./planning-chat"

async function draftKind(
  message: string,
  signal = new AbortController().signal
) {
  const { reply } = await planTurn({ message, model: "chat", signal })
  return kindDraftSchema.parse(reply)
}

const goal = "I’d like to track my hikes."
const draft: KindDraft = {
  package: "trails",
  name: "hike",
  description: "One walk and the distance covered.",
  fields: [
    { name: "name", type: "string", example: "Ridge trail" },
    { name: "distance", type: "float", example: 2.5 },
    { name: "walked", type: "date", example: "2026-10-14" },
    { name: "loop", type: "bool", example: true },
    { name: "minutes", type: "int", example: 30 },
  ],
}

function stream(...events: unknown[]) {
  const fetch = vi.fn<(url: string, init: RequestInit) => Promise<Response>>()
  if (events.length) {
    fetch.mockResolvedValueOnce(
      new Response(events.map((event) => JSON.stringify(event)).join("\n"))
    )
  }
  vi.stubGlobal("fetch", fetch)
  return fetch
}

function reply(text: string) {
  return stream(
    { kind: "thread", thread: "t-1" },
    { kind: "delta", text: "discard me" },
    { kind: "done", result: { thread: "t-1", status: "ok", reply: text } }
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe("drafting with Moss", () => {
  it("opens only one plan-only chat and accepts the checked final reply", async () => {
    const fetch = reply("```json\n" + JSON.stringify(draft) + "\n```")
    await expect(draftKind(goal)).resolves.toEqual(draft)
    expect(fetch).toHaveBeenCalledTimes(1)
    const [path, init] = fetch.mock.calls[0]
    expect(decodeURIComponent(path)).toBe(
      `/api/v1/substrate.reamde.dev/core/agent/${ASSISTANT_AGENT}/chat`
    )
    expect(JSON.parse(String(init.body))).toMatchObject({
      message: expect.stringContaining(goal),
      thread: "",
      autonomy: "plan",
      environment: "@none",
      effort: "low",
    })
  })

  it("accepts prose around one fenced draft and refuses to choose between blocks", async () => {
    const block = "```json\n" + JSON.stringify(draft) + "\n```"
    reply(`Here is the draft.\n${block}\nPlease review it.`)
    await expect(draftKind(goal)).resolves.toEqual(draft)
    reply(`${block}\nOr use this one.\n${block}`)
    await expect(draftKind(goal)).rejects.toThrow(/single JSON object/)
  })

  it.each([
    { package: "~/other" },
    { name: "hike/1" },
    { authority: "example.com" },
    { fields: [] },
    { fields: [draft.fields[1]] },
    { fields: [draft.fields[0], draft.fields[0]] },
    {
      fields: [
        draft.fields[0],
        { name: "title", type: "string", example: "x" },
      ],
    },
    {
      fields: [draft.fields[0], { name: "key", type: "secret", example: "x" }],
    },
    {
      fields: [draft.fields[0], { name: "minutes", type: "int", example: 2.5 }],
    },
    {
      fields: [
        draft.fields[0],
        { name: "walked", type: "date", example: "2026-02-30" },
      ],
    },
    { fields: [draft.fields[0], { ...draft.fields[1], required: true }] },
  ])("rejects a reply outside the allowed shape (%j)", async (change) => {
    reply(JSON.stringify({ ...draft, ...change }))
    await expect(draftKind(goal)).rejects.toThrow()
  })

  it("never mistakes a partial answer for a valid draft", async () => {
    stream({
      kind: "done",
      result: { status: "ok", cutBy: "length", reply: JSON.stringify(draft) },
    })
    await expect(draftKind(goal)).rejects.toThrow(/didn’t finish/)
    stream({ kind: "delta", text: JSON.stringify(draft) })
    await expect(draftKind(goal)).rejects.toThrow(/connection closed/)
    reply("What do you want to name it?")
    await expect(draftKind(goal)).rejects.toThrow(/usable reply/)
  })

  it("explains a provider refusal without echoing raw text", async () => {
    stream({
      kind: "error",
      cause: "provider_key_refused",
      error: "provider details",
    })
    await expect(draftKind(goal)).rejects.toThrow(
      "The provider refused the API key."
    )
  })

  it("never starts a paid run for a canceled request", async () => {
    const fetch = vi.fn()
    vi.stubGlobal("fetch", fetch)
    await expect(draftKind(goal, AbortSignal.abort())).rejects.toThrow()
    expect(fetch).not.toHaveBeenCalled()
  })

  it("waits for the thread id when canceled before the first event", async () => {
    const fetch = stream({
      kind: "thread",
      thread: "late",
    }).mockResolvedValueOnce(Response.json({ status: "stopped" }))
    const controller = new AbortController()
    const result = draftKind(goal, controller.signal)
    controller.abort()
    expect(fetch.mock.calls[0][1].signal?.aborted).toBe(false)
    await expect(result).rejects.toThrow("Draft canceled.")
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch.mock.calls[1][0]).toContain("/thread/late/stop")
    expect(fetch.mock.calls[0][1].signal?.aborted).toBe(true)
  })

  it("warns that the run could continue if the server never confirms a stop", async () => {
    const fetch = stream({ kind: "thread", thread: "t-1" })
    fetch.mockRejectedValueOnce(new Error("offline"))
    const controller = new AbortController()
    const result = draftKind(goal, controller.signal)
    controller.abort()
    await expect(result).rejects.toThrow(/may still be running/)
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it("bounds the wait for a missing thread id after cancellation", async () => {
    vi.useFakeTimers()
    const fetch = stream()
    fetch.mockReturnValueOnce(new Promise(() => {}))
    const controller = new AbortController()
    const result = expect(draftKind(goal, controller.signal)).rejects.toThrow(
      /may still be running/
    )
    controller.abort()
    await vi.advanceTimersByTimeAsync(15_000)
    await result
    expect(fetch.mock.calls[0][1].signal?.aborted).toBe(true)
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it("never stops a late thread after the sign-in changes", async () => {
    const fetch = stream({ kind: "thread", thread: "t-1" })
    const controller = new AbortController()
    const result = draftKind(goal, controller.signal)
    controller.abort()
    clearSession()
    await expect(result).rejects.toThrow(/may still be running/)
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it("stops the detached run on timeout", async () => {
    vi.useFakeTimers()
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          new TextEncoder().encode('{"kind":"thread","thread":"t-1"}\n')
        )
      },
    })
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(new Response(body))
      .mockResolvedValueOnce(new Response("{}"))
    vi.stubGlobal("fetch", fetch)
    const result = expect(draftKind(goal)).rejects.toThrow(/too long/)
    await vi.advanceTimersByTimeAsync(125_000)
    await result
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining("/thread/t-1/stop"),
      expect.objectContaining({ method: "POST" })
    )
  })
})
