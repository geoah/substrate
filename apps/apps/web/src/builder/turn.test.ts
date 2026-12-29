import { SubstrateClient } from "@substrate/client"
import { afterEach, describe, expect, it, vi } from "vitest"
import type { ProgramError } from "../runtime"
import {
  BuildSession,
  draftedMessage,
  editedMessage,
  readUserMessage,
  repairMessage,
  type BuildDraft,
  type BuildSave,
} from "./turn"

const SERVER = "http://localhost:8131"
const GOOD =
  "# name: Books\n# icon: book-open\n# description: The books I read\nroot = Col([])"
const BAD = "# name: Books\nroot = Nope([])"
const FIXED = "# name: Books\n# icon: book\nroot = Col([title])"

const problem: ProgramError = {
  source: "parser",
  code: "unknown-component",
  message: "Nope is not a component",
  statementId: "root",
}

type Line = Record<string, unknown>

function ndjson(lines: Line[], cut = 7): Response {
  const text = lines.map((l) => JSON.stringify(l)).join("\n") + "\n"
  const enc = new TextEncoder()
  let i = 0
  return new Response(
    new ReadableStream<Uint8Array>({
      pull(ctrl) {
        if (i >= text.length) return ctrl.close()
        ctrl.enqueue(enc.encode(text.slice(i, i + cut)))
        i += cut
      },
    }),
    { status: 200, headers: { "Content-Type": "application/x-ndjson" } }
  )
}

/** A reply as the builder streams it, its program cut into deltas. */
function reply(program: string, thread = "t1"): Line[] {
  const text = `Here is the app.\n\n\`\`\`openui-lang\n${program}\n\`\`\`\n`
  const out: Line[] = [{ kind: "thread", thread }]
  out.push({
    kind: "toolStarted",
    id: "c1",
    tool: "query",
    args: '{"filter":{"kinds":["substrate.reamde.dev/core/kind"]}}',
    turn: 1,
  })
  out.push({ kind: "toolFinished", id: "c1", tool: "query", ok: true, turn: 1 })
  let at = 0
  for (let i = 0; i < text.length; i += 11) {
    const piece = text.slice(i, i + 11)
    out.push({ kind: "delta", text: piece, turn: 3, at })
    at += Array.from(piece).length
  }
  out.push({ kind: "done", result: { reply: text, thread, status: "ok" } })
  return out
}

/** A change as the builder makes it in a draft: a view, a replace, then a
 * sentence and no program. `turn` is the reply's ordinal, which is unique
 * in a thread: a second change in one test names a later one. */
function edits(words = "Added a rating filter.", turn = 3): Line[] {
  const thread = "t1"
  const at = { kind: "~/apps/draft", id: "a1", property: "program" }
  const out: Line[] = [
    { kind: "thread", thread },
    {
      kind: "toolStarted",
      id: "e1",
      tool: "edit",
      callable:
        "substrate.reamde.dev/core/function/substrate.reamde.dev/core/edit",
      args: JSON.stringify({ op: "view", ...at }),
      turn: 1,
    },
    { kind: "toolFinished", id: "e1", ok: true, turn: 1 },
    {
      kind: "toolStarted",
      id: "e2",
      tool: "edit",
      callable:
        "substrate.reamde.dev/core/function/substrate.reamde.dev/core/edit",
      args: JSON.stringify({
        op: "replace",
        ...at,
        ifVersion: 4,
        edits: [{ old: "Col([])", new: "Col([title])" }],
      }),
      turn: 2,
    },
    { kind: "toolFinished", id: "e2", ok: true, turn: 2 },
    { kind: "delta", text: words, turn, at: 0 },
    { kind: "done", result: { reply: words, thread, status: "ok" } },
  ]
  return out
}

/** A draft kept here, and every program written to it. */
function memoryDraft(program: string | null = null) {
  const kept = { program, written: [] as string[], fails: false }
  const draft: BuildDraft = {
    path: "~/apps/draft/a1",
    read: async () => kept.program,
    write: async (next) => {
      if (kept.fails) throw new Error("no such kind")
      kept.written.push(next)
      kept.program = next
    },
  }
  return { kept, draft }
}

function refusal(
  status: number,
  code: string,
  reason: string,
  message: string
): Response {
  return new Response(JSON.stringify({ error: { code, reason, message } }), {
    status,
    headers: { "Content-Type": "application/json" },
  })
}

interface Call {
  method: string
  path: string
  body?: Record<string, unknown>
}

/** A fake substrate behind `fetch`: each chat, continue or attach takes the
 * next answer queued for its route. */
function fakeServer(
  answers: {
    chat?: Response[]
    events?: Response[]
    continue?: Response[]
    stop?: () => Response
    records?: Record<string, unknown>[]
    threadStatus?: string
    /** Runs as each chat request arrives, with its ordinal from 1: where
     * a test plays the builder changing the draft during the turn. */
    onChat?: (n: number) => void
  } = {}
) {
  const calls: Call[] = []
  const fetchFn = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(input instanceof Request ? input.url : input)
      const method = init?.method ?? "GET"
      const body =
        typeof init?.body === "string"
          ? (JSON.parse(init.body) as Record<string, unknown>)
          : undefined
      calls.push({ method, path: decodeURIComponent(url.pathname), body })
      if (url.pathname.endsWith("/chat")) {
        answers.onChat?.(calls.filter((c) => c.path.endsWith("/chat")).length)
        const next = answers.chat?.shift()
        if (!next) throw new Error("no chat answer queued")
        return next
      }
      if (url.pathname.endsWith("/events")) {
        const next = answers.events?.shift()
        return next ?? ndjson([{ kind: "idle", thread: "t1", status: "error" }])
      }
      if (url.pathname.endsWith("/continue")) {
        const next = answers.continue?.shift()
        if (!next) throw new Error("no continue answer queued")
        return next
      }
      if (url.pathname.endsWith("/stop"))
        return answers.stop?.() ?? new Response("{}", { status: 200 })
      if (url.pathname === "/api/v1/records")
        return new Response(
          JSON.stringify({ records: answers.records ?? [] }),
          { status: 200 }
        )
      if (url.pathname.startsWith("/api/v1/substrate.reamde.dev/llm/thread/"))
        return new Response(
          JSON.stringify({
            id: "t1",
            kind: "substrate.reamde.dev/llm/thread",
            version: 3,
            properties: { status: answers.threadStatus ?? "ok" },
          }),
          { status: 200 }
        )
      return new Response(
        JSON.stringify({ error: { code: "not_found", message: "nothing" } }),
        { status: 404 }
      )
    }
  )
  vi.stubGlobal("fetch", fetchFn)
  return { calls, fetchFn }
}

function session(
  opts: {
    checks?: ProgramError[][]
    working?: string
    thread?: string
    save?: (s: BuildSave) => boolean
    draft?: BuildDraft
  } = {}
) {
  const saves: BuildSave[] = []
  const checked: string[] = []
  const checks = [...(opts.checks ?? [])]
  let n = 0
  const s = new BuildSession(
    {
      client: new SubstrateClient(SERVER, "token"),
      agent: "~/apps/builder",
      newId: () => `i${++n}`,
      check: async (program) => {
        checked.push(program)
        return checks.shift() ?? []
      },
      save: async (x) => {
        saves.push(x)
        return opts.save ? opts.save(x) : true
      },
      draft: opts.draft,
    },
    { working: opts.working, thread: opts.thread }
  )
  return { s, saves, checked }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe("a build turn", () => {
  it("streams, checks and saves a clean build", async () => {
    const server = fakeServer({ chat: [ndjson(reply(GOOD))] })
    const { s, saves, checked } = session()
    const previews: string[] = []
    s.subscribe(() => {
      const st = s.getState()
      if (st.previewStreaming) previews.push(st.preview)
    })
    await s.send("An app for my books")

    const chat = server.calls.find((c) => c.path.endsWith("/chat"))!
    expect(chat.path).toBe(
      "/api/v1/substrate.reamde.dev/core/agent/~/apps/builder/chat"
    )
    expect(chat.body).toMatchObject({ message: "An app for my books" })
    expect(typeof chat.body?.messageId).toBe("string")
    expect(chat.body).not.toHaveProperty("thread")

    // The preview drew the program while it arrived, growing.
    expect(previews.length).toBeGreaterThan(2)
    expect(GOOD.startsWith(previews[0].trimEnd()) || previews[0] === "").toBe(
      true
    )

    expect(checked).toEqual([GOOD])
    expect(saves).toEqual([
      {
        program: GOOD,
        header: {
          name: "Books",
          icon: "book-open",
          description: "The books I read",
        },
        thread: "t1",
      },
    ])
    const st = s.getState()
    expect(st.phase).toBe("idle")
    expect(st.thread).toBe("t1")
    expect(st.working).toBe(GOOD)
    expect(st.preview).toBe(GOOD)
    expect(st.previewStreaming).toBe(false)
    expect(st.items.map((i) => i.type)).toEqual([
      "user",
      "activity",
      "reply",
      "activity",
    ])
    expect(st.items[1]).toMatchObject({
      words: "Looked through kinds",
      state: "ok",
    })
    expect(st.items[2]).toMatchObject({
      type: "reply",
      streaming: false,
      parts: { before: "Here is the app.", program: GOOD },
    })
    expect(st.items[3]).toMatchObject({ words: "Saved Books" })
  })

  it("sends the problems back, then saves the repair", async () => {
    const server = fakeServer({
      chat: [ndjson(reply(BAD)), ndjson(reply(FIXED))],
    })
    const { s, saves, checked } = session({ checks: [[problem], []] })
    await s.send("An app for my books")

    expect(checked).toEqual([BAD, FIXED])
    const chats = server.calls.filter((c) => c.path.endsWith("/chat"))
    expect(chats).toHaveLength(2)
    expect(chats[1].body?.thread).toBe("t1")
    expect(String(chats[1].body?.message)).toContain(
      "[parser/unknown-component] statement root: Nope is not a component"
    )
    expect(saves.map((x) => x.program)).toEqual([FIXED])
    const st = s.getState()
    expect(st.items.filter((i) => i.type === "repair")).toEqual([
      { type: "repair", id: expect.any(String), attempt: 1, problems: 1 },
    ])
    expect(st.working).toBe(FIXED)
    expect(st.phase).toBe("idle")
  })

  it("stops after two failed repairs and keeps the last working program", async () => {
    const server = fakeServer({
      chat: [ndjson(reply(BAD)), ndjson(reply(BAD)), ndjson(reply(BAD))],
    })
    const { s, saves } = session({
      working: GOOD,
      thread: "t1",
      checks: [[problem], [problem], [problem]],
    })
    await s.send("Add a rating")

    expect(server.calls.filter((c) => c.path.endsWith("/chat"))).toHaveLength(3)
    expect(saves).toEqual([])
    const st = s.getState()
    expect(st.working).toBe(GOOD)
    expect(st.preview).toBe(GOOD)
    expect(st.problems).toEqual([problem])
    const notice = st.items[st.items.length - 1]
    expect(notice).toMatchObject({
      type: "notice",
      tone: "error",
      title: "The builder could not fix the app",
      action: "repair",
    })
    expect(st.items.filter((i) => i.type === "repair")).toHaveLength(2)
    expect(st.phase).toBe("idle")
  })

  it("says a refusal before the run in plain words, with the Providers page", async () => {
    fakeServer({
      chat: [
        refusal(
          422,
          "validation",
          "provider_key_missing",
          "provider anthropic has no apiKey"
        ),
      ],
    })
    const { s, saves } = session({ working: GOOD })
    await s.send("An app for my books")
    const st = s.getState()
    expect(saves).toEqual([])
    expect(st.phase).toBe("idle")
    expect(st.preview).toBe(GOOD)
    expect(st.items[1]).toMatchObject({
      type: "notice",
      tone: "error",
      title: "No AI provider key",
      link: { label: "Open Providers", href: `${SERVER}/providers` },
    })
  })

  it.each([
    [
      refusal(403, "guard", "spend_cap", "spend cap"),
      "The builder's spend cap is reached",
    ],
    [
      refusal(
        422,
        "validation",
        "",
        'substrate: validation failed: agent ~/apps/builder has no model it can run on now: llm/model "openai:gpt-6.2-sol": llm/provider row "openai" has no key'
      ),
      "No AI provider key",
    ],
    [
      refusal(404, "not_found", "", "agent ~/apps/builder not found"),
      "The builder is not installed",
    ],
    [
      refusal(409, "conflict", "thread_busy", "busy"),
      "The builder is still answering",
    ],
    [
      refusal(409, "conflict", "turn_cap", "4 chat turns"),
      "Too many answers running",
    ],
    [new Response("<html>bad gateway</html>", { status: 502 }), "No answer"],
  ])("says each refusal for what it is (%#)", async (answer, title) => {
    fakeServer({ chat: [answer] })
    const { s } = session()
    await s.send("hello")
    expect(s.getState().items[1]).toMatchObject({ type: "notice", title })
  })

  it("keeps the working program when an error event ends the turn", async () => {
    const lines = reply(GOOD).slice(0, 8)
    lines.push({
      kind: "error",
      code: "unavailable",
      cause: "provider_rate_limited",
      retryAfter: 20,
      error: "llm: 429",
    })
    fakeServer({ chat: [ndjson(lines)] })
    const { s, saves, checked } = session({ working: FIXED })
    await s.send("Add a rating")
    const st = s.getState()
    expect(checked).toEqual([])
    expect(saves).toEqual([])
    expect(st.preview).toBe(FIXED)
    expect(st.items[st.items.length - 1]).toMatchObject({
      type: "notice",
      title: "The builder did not finish",
      message: "The AI provider is limiting requests. Try again in 20 seconds.",
      action: "continue",
    })
  })

  it("attaches again to a stream that ended with no done", async () => {
    const all = reply(GOOD)
    const server = fakeServer({
      chat: [ndjson(all.slice(0, 6))],
      events: [ndjson(all)],
    })
    const { s, saves } = session()
    await s.send("An app for my books")
    expect(
      server.calls.some(
        (c) => c.method === "GET" && c.path.endsWith("/llm/thread/t1/events")
      )
    ).toBe(true)
    expect(saves.map((x) => x.program)).toEqual([GOOD])
    // The replayed pieces land where they belong, not twice.
    const replies = s.getState().items.filter((i) => i.type === "reply")
    expect(replies).toHaveLength(1)
  })

  it("says the answer was lost when attaching does not find it", async () => {
    fakeServer({
      chat: [ndjson(reply(GOOD).slice(0, 6))],
      events: [
        ndjson([{ kind: "thread", thread: "t1" }]),
        ndjson([{ kind: "thread", thread: "t1" }]),
      ],
    })
    const { s, saves } = session()
    await s.send("An app")
    expect(saves).toEqual([])
    const last = s.getState().items.at(-1)
    expect(last).toMatchObject({
      type: "notice",
      title: "The answer was cut off",
      action: "continue",
    })
  })

  it("stops the running turn through the thread's stop", async () => {
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => (release = r))
    const first = reply(GOOD).slice(0, 5)
    const enc = new TextEncoder()
    let step = 0
    const body = new ReadableStream<Uint8Array>({
      async pull(ctrl) {
        if (step === 0) {
          step++
          ctrl.enqueue(
            enc.encode(first.map((l) => JSON.stringify(l)).join("\n") + "\n")
          )
          return
        }
        await gate
        ctrl.enqueue(
          enc.encode(
            JSON.stringify({
              kind: "done",
              result: {
                reply: "",
                thread: "t1",
                status: "stopped",
                cause: "requested",
              },
            }) + "\n"
          )
        )
        ctrl.close()
      },
    })
    const server = fakeServer({
      chat: [new Response(body, { status: 200 })],
      stop: () => {
        release()
        return new Response(JSON.stringify({ status: "stopped" }), {
          status: 200,
        })
      },
    })
    const { s, saves } = session({ working: FIXED })
    const sent = s.send("Add a rating")
    await vi.waitFor(() => expect(s.getState().phase).toBe("streaming"))
    await vi.waitFor(() => expect(s.getState().thread).toBe("t1"))
    await s.stop()
    await sent
    expect(
      server.calls.some(
        (c) => c.method === "POST" && c.path.endsWith("/llm/thread/t1/stop")
      )
    ).toBe(true)
    const st = s.getState()
    expect(saves).toEqual([])
    expect(st.preview).toBe(FIXED)
    expect(st.phase).toBe("idle")
    expect(st.items.at(-1)).toMatchObject({
      type: "notice",
      title: "Stopped",
      tone: "info",
    })
  })

  it("asks no check and saves nothing for a reply without a program", async () => {
    fakeServer({
      chat: [
        ndjson([
          { kind: "thread", thread: "t1" },
          {
            kind: "delta",
            text: "Which collection should it show?",
            turn: 1,
            at: 0,
          },
          { kind: "done", result: { reply: "", thread: "t1", status: "ok" } },
        ]),
      ],
    })
    const { s, saves, checked } = session({ working: GOOD })
    await s.send("An app")
    expect(checked).toEqual([])
    expect(saves).toEqual([])
    expect(s.getState().preview).toBe(GOOD)
  })

  it("tells the builder of a program changed by hand, once", async () => {
    const server = fakeServer({
      chat: [ndjson(reply(FIXED)), ndjson(reply(FIXED))],
    })
    const { s } = session({ working: GOOD, thread: "t1" })
    s.savedByHand(BAD.replace("Nope", "Stack"))
    expect(s.edited).toBe(true)
    await s.send("Add a rating")
    await s.send("Sort by title")
    const chats = server.calls.filter((c) => c.path.endsWith("/chat"))
    expect(chats[0].body?.message).toBe(
      editedMessage(BAD.replace("Nope", "Stack"), "Add a rating")
    )
    expect(chats[1].body?.message).toBe("Sort by title")
    expect(s.getState().items[0]).toMatchObject({
      type: "user",
      text: "Add a rating",
      withEdits: true,
    })
  })
})

describe("a change in the draft", () => {
  const CONTEXT = ["~/apps/draft/a1"]

  it("names the draft to the builder, then checks and saves what it left there", async () => {
    const { kept, draft } = memoryDraft()
    const server = fakeServer({
      chat: [ndjson(edits())],
      onChat: () => (kept.program = FIXED),
    })
    const { s, saves, checked } = session({ working: GOOD, draft })
    const followed: string[] = []
    s.subscribe(() => {
      const st = s.getState()
      if (st.previewStreaming) followed.push(st.preview)
    })
    await s.send("Add a rating filter")

    // The draft held nothing, so it was given the working program first.
    expect(kept.written).toEqual([GOOD])
    const chat = server.calls.find((c) => c.path.endsWith("/chat"))!
    expect(chat.body).toMatchObject({
      message: "Add a rating filter",
      context: CONTEXT,
    })
    // The preview drew the draft once the replace landed.
    expect(followed).toContain(FIXED)
    expect(checked).toEqual([FIXED])
    expect(saves.map((x) => x.program)).toEqual([FIXED])
    expect(saves[0].header.icon).toBe("book")
    const st = s.getState()
    expect(st.working).toBe(FIXED)
    expect(st.preview).toBe(FIXED)
    expect(st.previewStreaming).toBe(false)
    expect(s.edited).toBe(false)
    expect(
      st.items.map((i) => (i.type === "activity" ? i.words : i.type))
    ).toEqual([
      "user",
      "Read the program",
      "Changed the program: 1 edit",
      "reply",
      "Saved Books",
    ])
    expect(st.items[3]).toMatchObject({
      parts: { before: "Added a rating filter.", program: null },
    })
  })

  it("writes the draft only where it differs, so the version the builder knows holds", async () => {
    const { kept, draft } = memoryDraft(GOOD)
    const server = fakeServer({
      chat: [ndjson(edits()), ndjson(edits("Nothing to change.", 7))],
      onChat: (n) => {
        if (n === 1) kept.program = FIXED
      },
    })
    const { s, saves } = session({ working: GOOD, draft })
    await s.send("Add a rating filter")
    await s.send("Thanks")
    expect(kept.written).toEqual([])
    const chats = server.calls.filter((c) => c.path.endsWith("/chat"))
    expect(chats.map((c) => c.body?.context)).toEqual([CONTEXT, CONTEXT])
    // The second turn changed nothing: one check, one save.
    expect(saves.map((x) => x.program)).toEqual([FIXED])
  })

  it("sends the problems back to be fixed in the draft", async () => {
    const { kept, draft } = memoryDraft(GOOD)
    const server = fakeServer({
      chat: [ndjson(edits()), ndjson(edits("Fixed it.", 7))],
      onChat: (n) => (kept.program = n === 1 ? BAD : FIXED),
    })
    const { s, saves, checked } = session({
      working: GOOD,
      draft,
      checks: [[problem], []],
    })
    await s.send("Add a rating filter")
    expect(checked).toEqual([BAD, FIXED])
    const chats = server.calls.filter((c) => c.path.endsWith("/chat"))
    expect(chats[1].body).toMatchObject({
      message: repairMessage([problem], true),
      context: CONTEXT,
    })
    expect(String(chats[1].body?.message)).toContain("in the draft")
    // The draft held what the builder left: nothing wrote it again.
    expect(kept.written).toEqual([])
    expect(saves.map((x) => x.program)).toEqual([FIXED])
  })

  it("repairs a first build that does not draw in its draft, not by a second whole answer", async () => {
    const { kept, draft } = memoryDraft()
    const server = fakeServer({
      chat: [ndjson(reply(BAD)), ndjson(edits("Fixed it.", 7))],
      onChat: (n) => {
        if (n === 2) kept.program = FIXED
      },
    })
    const { s, saves } = session({ draft, checks: [[problem], []] })
    await s.send("An app for my books")
    const chats = server.calls.filter((c) => c.path.endsWith("/chat"))
    expect(chats[0].body).not.toHaveProperty("context")
    expect(kept.written).toEqual([BAD])
    expect(chats[1].body?.context).toEqual(CONTEXT)
    expect(saves.map((x) => x.program)).toEqual([FIXED])
  })

  it("tells the builder when the draft is not as it left it, without the program", async () => {
    const { kept, draft } = memoryDraft(GOOD)
    const server = fakeServer({
      chat: [ndjson(edits("Nothing to change.", 7))],
    })
    const { s } = session({ working: GOOD, thread: "t1", draft })
    s.savedByHand(FIXED)
    expect(s.edited).toBe(true)
    await s.send("Sort by title")
    expect(kept.written).toEqual([FIXED])
    const chat = server.calls.find((c) => c.path.endsWith("/chat"))!
    expect(chat.body?.message).toBe(draftedMessage("Sort by title"))
    expect(String(chat.body?.message)).not.toContain("```")
    expect(s.getState().items[0]).toMatchObject({
      text: "Sort by title",
      withEdits: true,
    })
  })

  it("is answered whole where the draft cannot be written", async () => {
    const { kept, draft } = memoryDraft()
    kept.fails = true
    const server = fakeServer({ chat: [ndjson(reply(FIXED))] })
    const { s, saves } = session({ working: GOOD, thread: "t1", draft })
    s.savedByHand(BAD.replace("Nope", "Stack"))
    await s.send("Add a rating")
    const chat = server.calls.find((c) => c.path.endsWith("/chat"))!
    expect(chat.body).not.toHaveProperty("context")
    expect(chat.body?.message).toBe(
      editedMessage(BAD.replace("Nope", "Stack"), "Add a rating")
    )
    expect(saves.map((x) => x.program)).toEqual([FIXED])
  })

  it("takes a program answered whole over the draft, and gives the draft it next", async () => {
    const { kept, draft } = memoryDraft(GOOD)
    fakeServer({
      chat: [ndjson(reply(FIXED)), ndjson(edits("Nothing to change.", 7))],
    })
    const { s, saves } = session({ working: GOOD, draft })
    await s.send("Start over, simpler")
    expect(saves.map((x) => x.program)).toEqual([FIXED])
    expect(kept.written).toEqual([])
    await s.send("Thanks")
    expect(kept.written).toEqual([FIXED])
  })

  it("puts the draft back after a turn that stopped half way, and says so", async () => {
    const { kept, draft } = memoryDraft(GOOD)
    const cut = edits().slice(0, 5)
    cut.push({
      kind: "done",
      result: {
        reply: "",
        thread: "t1",
        status: "error",
        cause: "provider_overloaded",
      },
    })
    const server = fakeServer({
      chat: [ndjson(cut), ndjson(edits("Nothing to change.", 7))],
      onChat: (n) => {
        if (n === 1) kept.program = BAD
      },
    })
    const { s, saves, checked } = session({ working: GOOD, draft })
    await s.send("Add a rating filter")
    expect(checked).toEqual([])
    expect(saves).toEqual([])
    expect(s.getState().preview).toBe(GOOD)
    // The builder left the draft changed: the next message puts it back.
    expect(s.edited).toBe(true)
    await s.send("Try again")
    expect(kept.written).toEqual([GOOD])
    const chats = server.calls.filter((c) => c.path.endsWith("/chat"))
    expect(chats[1].body?.message).toBe(draftedMessage("Try again"))
  })
})

describe("coming back", () => {
  const row = (id: string, properties: Record<string, unknown>) => ({
    id,
    kind: "substrate.reamde.dev/llm/message",
    version: 1,
    properties: {
      thread: { ref: "substrate.reamde.dev/llm/thread/t1" },
      ...properties,
    },
  })

  it("reads the chat back, and attaches to its running turn without showing a call twice", async () => {
    const replay = reply(GOOD).map((l) =>
      l.kind === "toolStarted" || l.kind === "toolFinished"
        ? { ...l, turn: 2 }
        : l
    )
    const server = fakeServer({
      threadStatus: "running",
      records: [
        row("m1", { role: "user", turn: 1, content: "An app for my books" }),
        row("m2", {
          role: "assistant",
          turn: 2,
          content: "",
          toolCalls: [
            {
              id: "c1",
              name: "query",
              arguments:
                '{"filter":{"kinds":["substrate.reamde.dev/core/kind"]}}',
            },
          ],
        }),
        row("m3", {
          role: "tool",
          turn: 2,
          toolCallId: "c1",
          ok: true,
          content: "[]",
        }),
      ],
      events: [ndjson(replay)],
    })
    const { s, saves } = session({ thread: "t1" })
    await s.resume("t1")
    expect(
      server.calls.some((c) => c.path.endsWith("/llm/thread/t1/events"))
    ).toBe(true)
    const st = s.getState()
    expect(st.items.map((i) => i.type)).toEqual([
      "user",
      "activity",
      "reply",
      "activity",
    ])
    expect(st.items[1]).toMatchObject({
      id: "tool:c1",
      words: "Looked through kinds",
      state: "ok",
    })
    expect(saves.map((x) => x.program)).toEqual([GOOD])
    expect(st.phase).toBe("idle")
  })

  it("reads a settled chat back without attaching", async () => {
    const server = fakeServer({
      records: [
        row("m1", {
          role: "user",
          turn: 1,
          content: editedMessage(GOOD, "Make it blue"),
        }),
        row("m2", {
          role: "assistant",
          turn: 2,
          content: "Done.\n```openui-lang\n" + FIXED + "\n```",
          cutBy: "",
        }),
      ],
    })
    const { s } = session({ thread: "t1", working: FIXED })
    await s.resume("t1")
    expect(server.calls.some((c) => c.path.endsWith("/events"))).toBe(false)
    expect(s.getState().items).toMatchObject([
      { type: "user", text: "Make it blue", withEdits: true },
      { type: "reply", parts: { before: "Done.", program: FIXED } },
    ])
    // The builder last saw the working program: no edits to tell it of.
    expect(s.edited).toBe(false)
  })

  it("takes the draft for what the builder last left, whatever its replies held", async () => {
    fakeServer({
      records: [
        row("m1", { role: "user", turn: 1, content: "An app for my books" }),
        row("m2", {
          role: "assistant",
          turn: 2,
          content: "Here.\n```openui-lang\n" + GOOD + "\n```",
        }),
        row("m3", { role: "user", turn: 3, content: "Add a rating filter" }),
        row("m4", { role: "assistant", turn: 4, content: "Added it." }),
      ],
    })
    const { draft } = memoryDraft(FIXED)
    const { s } = session({ thread: "t1", working: FIXED, draft })
    await s.resume("t1")
    expect(s.edited).toBe(false)
  })
})

describe("readUserMessage", () => {
  it("shows the owner's words of a message that said the draft had changed", () => {
    expect(readUserMessage("m", draftedMessage("Make it blue"))).toEqual({
      type: "user",
      id: "m",
      text: "Make it blue",
      withEdits: true,
    })
  })

  it("shows a repair asked for in the draft as a repair", () => {
    expect(readUserMessage("m", repairMessage([problem], true))).toEqual({
      type: "repair",
      id: "m",
      attempt: 0,
      problems: 1,
    })
  })

  it("shows the owner's words of a message that carried their edits", () => {
    expect(
      readUserMessage("m", editedMessage("root = x", "Make it blue"))
    ).toEqual({
      type: "user",
      id: "m",
      text: "Make it blue",
      withEdits: true,
    })
  })
})
