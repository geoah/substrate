import { describe, expect, it } from "vitest"
import { extractProgram } from "./program"
import {
  chatPath,
  parseChatEvent,
  readChatStream,
  type ChatEvent,
} from "./stream"

/** A body that hands over the given chunks one read at a time. */
function chunked(chunks: string[]): ReadableStream<Uint8Array> {
  const enc = new TextEncoder()
  let i = 0
  return new ReadableStream({
    pull(ctrl) {
      if (i < chunks.length) ctrl.enqueue(enc.encode(chunks[i++]))
      else ctrl.close()
    },
  })
}

/** Cuts a text into pieces of `size` characters. */
function pieces(text: string, size: number): string[] {
  const out: string[] = []
  for (let i = 0; i < text.length; i += size) out.push(text.slice(i, i + size))
  return out
}

async function read(chunks: string[]): Promise<ChatEvent[]> {
  const events: ChatEvent[] = []
  await readChatStream(chunked(chunks), (e) => events.push(e))
  return events
}

const EVERY_KIND: ChatEvent[] = [
  { kind: "thread", thread: "t1" },
  { kind: "reasoning", text: "Let me look", turn: 1, at: 0 },
  { kind: "delta", text: "Reading. ", turn: 1, at: 0 },
  { kind: "toolStarted", id: "c1", tool: "query", args: "{}", turn: 1 },
  {
    kind: "toolFinished",
    id: "c1",
    tool: "query",
    ok: true,
    output: "[]",
    turn: 1,
  },
  { kind: "compacted", tokensBefore: 9000, covered: 4 },
  { kind: "messageQueued", id: "m2", turn: 3, text: "and ratings" },
  { kind: "messageTaken", id: "m2", turn: 3 },
  { kind: "truncated" },
  { kind: "lagged" },
  { kind: "idle", thread: "t1", status: "ok" },
  {
    kind: "error",
    code: "unavailable",
    cause: "provider_rate_limited",
    retryAfter: 20,
    error: "llm: 429",
  },
  { kind: "done", result: { reply: "x", thread: "t1", status: "ok" } },
]

describe("readChatStream", () => {
  it("reads every event kind the chat route sends", async () => {
    const text = EVERY_KIND.map((e) => JSON.stringify(e)).join("\n") + "\n"
    expect(await read([text])).toEqual(EVERY_KIND)
  })

  it("joins a line split across chunks, at any cut", async () => {
    const text = EVERY_KIND.map((e) => JSON.stringify(e)).join("\n") + "\n"
    for (const size of [1, 2, 3, 7, 16, 61]) {
      expect(await read(pieces(text, size))).toEqual(EVERY_KIND)
    }
  })

  it("reads a last line that has no newline", async () => {
    expect(
      await read(['{"kind":"thread","thread":"t"}\n{"kind":"done"'])
    ).toEqual([{ kind: "thread", thread: "t" }])
    expect(
      await read(['{"kind":"thread","thread":"t"}\n{"kind":"done"}'])
    ).toEqual([{ kind: "thread", thread: "t" }, { kind: "done" }])
  })

  it("skips heartbeats, blank lines and lines that are no event", async () => {
    expect(
      await read(['{}\n\n  \nnot json\n[1]\n{"kind":"delta","text":"a"}\n'])
    ).toEqual([{ kind: "delta", text: "a" }])
  })

  it("keeps a character split between two chunks whole", async () => {
    const bytes = new TextEncoder().encode('{"kind":"delta","text":"📚"}\n')
    const body = new ReadableStream<Uint8Array>({
      start(ctrl) {
        ctrl.enqueue(bytes.slice(0, 26))
        ctrl.enqueue(bytes.slice(26))
        ctrl.close()
      },
    })
    const events: ChatEvent[] = []
    await readChatStream(body, (e) => events.push(e))
    expect(events).toEqual([{ kind: "delta", text: "📚" }])
  })

  it("carries a fence split over chunks and deltas into the program", async () => {
    const reply =
      "Here it is.\n```openui-lang\n# name: Books\nroot = Col([])\n```\nDone."
    const lines = pieces(reply, 3).map(
      (t) => JSON.stringify({ kind: "delta", text: t, turn: 1 }) + "\n"
    )
    let text = ""
    const seen: (string | null)[] = []
    await readChatStream(chunked(pieces(lines.join(""), 5)), (e) => {
      if (e.kind !== "delta") return
      text += e.text
      seen.push(extractProgram(text).program)
    })
    expect(extractProgram(text)).toMatchObject({
      program: "# name: Books\nroot = Col([])",
      open: false,
      after: "Done.",
    })
    // The program grows as it arrives, and is never a fence's backticks.
    expect(
      seen.filter((p): p is string => p !== null).every((p) => !p.includes("`"))
    ).toBe(true)
  })
})

describe("parseChatEvent", () => {
  it("drops a count spelled as anything but a number", () => {
    expect(
      parseChatEvent('{"kind":"delta","text":"a","turn":"2","at":3}')
    ).toEqual({
      kind: "delta",
      text: "a",
      at: 3,
    })
  })
})

describe("chatPath", () => {
  it("writes the agent's id as one segment", () => {
    expect(chatPath("~/apps/builder")).toBe(
      "api/v1/substrate.reamde.dev/core/agent/~%2Fapps%2Fbuilder/chat"
    )
  })
})
