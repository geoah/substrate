/** The chat surface's words: agent and thread names, day headings, what a
 * tool call did, and what an agent may see and change — each derived from the
 * records the page reads, so each is pinned here. */

import { describe, expect, it } from "vitest"

import {
  agentListing,
  agentName,
  callToolLine,
  callWords,
  agentOfferedTools,
  agentPurpose,
  byActivity,
  callableOf,
  canChange,
  canSee,
  chatCapable,
  chatRows,
  dayGroup,
  examplePrompts,
  groupByDay,
  isReplayed,
  judgeVerdictOf,
  lastChatAgent,
  MAX_OFFERED_TOOLS,
  newestReplyTurn,
  persistedTurns,
  openingMessages,
  propertyLabel,
  proposedHeading,
  providerLabelName,
  providerName,
  requestThreadId,
  resolveTool,
  scheduledIdOf,
  sinceWords,
  tallyWords,
  threadActiveAt,
  threadAgentId,
  threadTally,
  threadTitle,
  toolRoute,
  toolSubject,
  verdictWords,
  withArticle,
} from "./agent-chat"
import type { ToolCallView } from "./api/transcript"
import type { SubstrateRecord } from "./api/types"

function record(over: Partial<SubstrateRecord>): SubstrateRecord {
  return {
    id: "",
    kind: "",
    properties: {},
    labels: {},
    version: 1,
    createdAt: "2026-09-25T10:00:00Z",
    updatedAt: "2026-09-25T10:00:00Z",
    ...over,
  }
}

const fn = (id: string) => ({
  function: { ref: `substrate.reamde.dev/core/function/${id}` },
})

const assistant = record({
  id: "~/llm/substrate",
  kind: "substrate.reamde.dev/core/agent",
  properties: {
    description: "Chat with your substrate.",
    tools: [
      fn("substrate.reamde.dev/core/query"),
      fn("substrate.reamde.dev/core/write"),
      fn("substrate.reamde.dev/core/propose"),
      { ...fn("~/notes/savenote"), name: "save" },
    ],
    subagents: [{ ref: "substrate.reamde.dev/core/agent/~/notes/titler" }],
    permissions: {
      reads: { kinds: [{ ref: "substrate.reamde.dev/core/kind/*" }] },
      writes: [
        { ref: "substrate.reamde.dev/core/kind/~/tasks/task" },
        {
          ref: "substrate.reamde.dev/core/kind/substrate.reamde.dev/core/recordpatchrequest",
        },
      ],
    },
    provider: { ref: "substrate.reamde.dev/llm/provider/openai" },
  },
})

const call = (over: Partial<ToolCallView>): ToolCallView => ({
  id: "c1",
  name: "query",
  arguments: "",
  output: "",
  ok: true,
  ...over,
})

/** A call's row as the transcript reads it. */
const reads = (
  c: ToolCallView,
  resolved: Parameters<typeof callToolLine>[1] = {},
  title?: string
) => callWords(c, callToolLine(c, resolved), resolved, title)

describe("names", () => {
  it("reads an agent's local name as words", () => {
    expect(agentName("~/llm/substrate")).toBe("Substrate")
    expect(agentName("~/llm/substrateEditor")).toBe("Substrate editor")
    expect(agentName("notekeeper")).toBe("Notekeeper")
  })

  it("names a provider row the way its vendor spells itself", () => {
    expect(providerName("openai")).toBe("OpenAI")
    expect(providerName("mistral")).toBe("Mistral")
  })

  it("spells every well-known provider row the way its vendor does", () => {
    expect(
      ["openai", "anthropic", "gemini", "azure", "openrouter", "ollama"].map(
        providerName
      )
    ).toEqual([
      "OpenAI",
      "Anthropic",
      "Gemini",
      "Azure OpenAI",
      "OpenRouter",
      "Ollama",
    ])
  })

  it("reads a well-known label as the vendor's name, and any other as written", () => {
    expect(providerLabelName("openrouter")).toBe("OpenRouter")
    expect(providerLabelName("Azure")).toBe("Azure OpenAI")
    expect(providerLabelName("My gateway")).toBe("My gateway")
    expect(providerLabelName("my gateway")).toBe("my gateway")
  })

  it("reads the agent a thread ran off its reference, served or authored", () => {
    const served = record({
      properties: {
        agent: {
          ref: "substrate.reamde.dev/core/agent/~/llm/substrate",
        },
      },
    })
    expect(threadAgentId(served)).toBe("~/llm/substrate")
    expect(threadAgentId(record({ properties: { agent: "scribe" } }))).toBe(
      "scribe"
    )
    expect(threadAgentId(record({}))).toBeUndefined()
  })

  it("reads who you last chatted with off the newest chat, not a trigger's run", () => {
    const thread = (mode: string, agent: string) =>
      record({
        properties: {
          mode,
          agent: { ref: `substrate.reamde.dev/core/agent/${agent}` },
        },
      })
    expect(
      lastChatAgent([
        thread("record", "~/notes/titler"),
        thread("chat", "~/llm/substrate"),
        thread("chat", "~/llm/substrateEditor"),
      ])
    ).toBe("~/llm/substrate")
    expect(
      lastChatAgent([thread("schedule", "~/notes/titler")])
    ).toBeUndefined()
    expect(lastChatAgent([])).toBeUndefined()
  })

  it("keeps an agent that only works for other agents off the chat", () => {
    expect(chatCapable(assistant)).toBe(true)
    expect(chatCapable(record({ properties: { hiddenFromChat: true } }))).toBe(
      false
    )
  })
})

describe("which agents the column lists", () => {
  const agent = (id: string, properties: Record<string, unknown> = {}) =>
    record({ id, kind: "substrate.reamde.dev/core/agent", properties })
  const chat = agent("a.example.com/llm/chat")
  const unclassified = agent("a.example.com/llm/mine")
  const helper = agent("a.example.com/llm/helper", { purpose: "supporting" })
  const arbiter = agent("a.example.com/llm/arbiter", { purpose: "internal" })
  const judge = agent("a.example.com/llm/judge", {
    purpose: "internal",
    hiddenFromChat: true,
  })
  const ids = (rs: SubstrateRecord[]) => rs.map((r) => r.id)

  it("reads an absent or unknown purpose as primary", () => {
    expect(agentPurpose(unclassified)).toBe("primary")
    expect(agentPurpose(agent("x", { purpose: "helper" }))).toBe("primary")
    expect(agentPurpose(helper)).toBe("supporting")
    expect(agentPurpose(arbiter)).toBe("internal")
  })

  it("lists the primary agents and keeps the rest behind show more", () => {
    const all = [chat, helper, unclassified, arbiter, judge]
    const split = agentListing(all)
    expect(ids(split.listed)).toEqual([chat.id, unclassified.id])
    expect(ids(split.more)).toEqual([helper.id, arbiter.id])
    expect(ids(split.background)).toEqual([judge.id])
  })

  it("keeps the picked agent listed whatever its purpose", () => {
    const split = agentListing([chat, helper, arbiter], helper.id)
    expect(ids(split.listed)).toEqual([chat.id, helper.id])
    expect(ids(split.more)).toEqual([arbiter.id])
  })

  it("lists every agent a person can chat with when none is primary", () => {
    const split = agentListing([helper, arbiter, judge])
    expect(ids(split.listed)).toEqual([helper.id, arbiter.id])
    expect(split.more).toEqual([])
    expect(ids(split.background)).toEqual([judge.id])
  })
})

describe("thread titles", () => {
  it("is the opening message's first line, cut short", () => {
    expect(threadTitle(undefined, "What is due?\nand more")).toBe(
      "What is due?"
    )
    const long = "x".repeat(100)
    expect(threadTitle(undefined, long)).toHaveLength(64)
    expect(threadTitle(undefined, long).endsWith("…")).toBe(true)
    expect(threadTitle(undefined, undefined)).toBe("New chat")
  })

  it("prefers the thread's own subject", () => {
    const titled = record({ properties: { subject: "Trip to Berlin" } })
    expect(threadTitle(titled, "plan a trip")).toBe("Trip to Berlin")
    const blank = record({ properties: { subject: "  " } })
    expect(threadTitle(blank, "plan a trip")).toBe("plan a trip")
    const rows = chatRows([{ ...titled, id: "t9" }], new Map([["t9", "x"]]))
    expect(rows[0].title).toBe("Trip to Berlin")
  })

  it("carries the thread's last reply as the row's preview", () => {
    const rows = chatRows(
      [
        record({ id: "t1", properties: { lastReply: " See the Reichstag " } }),
        record({ id: "t2", properties: {} }),
      ],
      new Map()
    )
    expect(rows.map((r) => r.preview)).toEqual(["See the Reichstag", undefined])
  })

  it("reads a delivery envelope as what fired", () => {
    const envelope = JSON.stringify({
      change: { op: "update", kind: "a.b/c/note", id: "n1" },
      record: { kind: "a.b/c/note", id: "n1", properties: { title: "Retro" } },
    })
    expect(threadTitle(undefined, envelope)).toBe("When Retro changed")
  })

  it("takes each thread's first user message", () => {
    const msg = (thread: string, content: string) =>
      record({
        properties: {
          thread: { ref: `substrate.reamde.dev/llm/thread/${thread}` },
          content,
        },
      })
    const openings = openingMessages([
      msg("t1", "first"),
      msg("t2", "other"),
      msg("t1", "second"),
    ])
    expect(openings.get("t1")).toBe("first")
    expect(openings.get("t2")).toBe("other")
    const rows = chatRows(
      [record({ id: "t1", properties: { agent: "scribe" } })],
      openings
    )
    expect(rows).toEqual([
      expect.objectContaining({ title: "first", agentId: "scribe" }),
    ])
  })
})

describe("day headings", () => {
  const now = new Date(2026, 8, 25, 15, 0)
  it("groups by the local calendar day", () => {
    expect(dayGroup(new Date(2026, 8, 25, 0, 5).toISOString(), now)).toBe(
      "Today"
    )
    expect(dayGroup(new Date(2026, 8, 24, 23, 55).toISOString(), now)).toBe(
      "Yesterday"
    )
    expect(dayGroup(new Date(2026, 8, 20).toISOString(), now)).toBe("Earlier")
  })

  it("drops empty headings and keeps the order items arrived in", () => {
    const items = [
      new Date(2026, 8, 25, 9).toISOString(),
      new Date(2026, 8, 1).toISOString(),
      new Date(2026, 8, 25, 8).toISOString(),
    ]
    const groups = groupByDay(items, (i) => i, now)
    expect(groups.map((g) => g.day)).toEqual(["Today", "Earlier"])
    expect(groups[0].items).toEqual([items[0], items[2]])
  })
})

describe("when a chat last happened", () => {
  // One write that is no turn (a migration stamping `lastMessage` on every
  // thread) moved every row's `updatedAt` to the same instant.
  const migratedAt = "2026-11-17T21:00:00.123456Z"
  const chat = (id: string, finishedAt?: string, status = "ok") =>
    record({
      id,
      kind: "substrate.reamde.dev/llm/thread",
      createdAt: "2026-09-19T17:45:00Z",
      updatedAt: migratedAt,
      properties: {
        mode: "chat",
        status,
        startedAt: "2026-09-19T17:45:00Z",
        ...(finishedAt && { finishedAt }),
      },
    })

  it("is when its last turn settled, not the row's last write", () => {
    expect(threadActiveAt(chat("a", "2026-11-17T04:05:31.5Z"))).toBe(
      "2026-11-17T04:05:31.5Z"
    )
  })

  it("is the row's last write while a turn runs", () => {
    // A continued chat still carries its previous settle.
    const running = chat("a", "2026-11-10T08:00:00Z", "running")
    expect(threadActiveAt(running)).toBe(migratedAt)
  })

  it("falls back to the last write, then the start, without a settle", () => {
    expect(threadActiveAt(chat("a"))).toBe(migratedAt)
    expect(
      threadActiveAt(
        record({
          updatedAt: "",
          properties: { startedAt: "2026-09-19T17:45:00Z" },
        })
      )
    ).toBe("2026-09-19T17:45:00Z")
  })

  it("orders the chats by it, whatever their ids say", () => {
    // Ids from two eras: the newer ones sort below the old in id order.
    const threads = [
      chat("zoldchatone1", "2026-10-11T22:30:00Z"),
      chat("01m7aaaaaaaaaaaaaaaaaaaaab", "2026-11-17T04:05:31.5Z"),
      chat("aoldchattwo2", "2026-09-19T17:50:00Z"),
      chat("01m7aaaaaaaaaaaaaaaaaaaaac", "2026-11-17T22:30:00Z", "running"),
      chat("01m7aaaaaaaaaaaaaaaaaaaaaa", "2026-11-08T21:20:00Z"),
    ]
    threads[3] = { ...threads[3], updatedAt: "2026-11-18T09:00:00Z" }
    expect(byActivity(threads).map((t) => t.id)).toEqual([
      "01m7aaaaaaaaaaaaaaaaaaaaac",
      "01m7aaaaaaaaaaaaaaaaaaaaab",
      "01m7aaaaaaaaaaaaaaaaaaaaaa",
      "zoldchatone1",
      "aoldchattwo2",
    ])
  })

  it("dates each chat by its own day, not the day of the migration", () => {
    const now = new Date(2026, 10, 18, 15, 0)
    const threads = byActivity([
      chat("old", new Date(2026, 9, 11, 22, 30).toISOString()),
      chat("recent", new Date(2026, 10, 18, 9, 0).toISOString()),
    ])
    const groups = groupByDay(threads, threadActiveAt, now)
    expect(groups.map((g) => [g.day, g.items.map((t) => t.id)])).toEqual([
      ["Today", ["recent"]],
      ["Earlier", ["old"]],
    ])
  })
})

describe("what a tool call did", () => {
  it("resolves a name through the agent's own tools and sub-agents", () => {
    expect(resolveTool(assistant, "query").function).toBe(
      "substrate.reamde.dev/core/query"
    )
    expect(resolveTool(assistant, "save").function).toBe("~/notes/savenote")
    expect(resolveTool(assistant, "titler").subagent).toBe("~/notes/titler")
    expect(resolveTool(assistant, "unknown")).toEqual({})
    // Unread agent: the host functions still read by their own names.
    expect(resolveTool(undefined, "propose").function).toBe(
      "substrate.reamde.dev/core/propose"
    )
  })

  it("resolves a stamped callable over the agent's current names", () => {
    // `lookup` is no alias this agent carries now; the stamp says it was
    // the query host function.
    expect(
      resolveTool(
        assistant,
        "lookup",
        "substrate.reamde.dev/core/function/substrate.reamde.dev/core/query"
      )
    ).toEqual({ function: "substrate.reamde.dev/core/query" })
    // The stamp outranks a name that now means something else.
    expect(
      resolveTool(
        assistant,
        "save",
        "substrate.reamde.dev/core/function/~/notes/archive"
      )
    ).toEqual({ function: "~/notes/archive" })
    expect(
      resolveTool(
        assistant,
        "helper",
        "substrate.reamde.dev/core/agent/~/notes/titler"
      )
    ).toEqual({ subagent: "~/notes/titler" })
    // A matching entry still lends its description.
    const described = record({
      properties: {
        tools: [
          {
            ...fn("~/notes/savenote"),
            name: "save",
            description: "Saves a note",
          },
        ],
      },
    })
    expect(
      resolveTool(
        described,
        "save",
        "substrate.reamde.dev/core/function/~/notes/savenote"
      )
    ).toEqual({ function: "~/notes/savenote" })
  })

  it("spells a call's callable the way its rows are stamped", () => {
    const stamped = "substrate.reamde.dev/core/function/~/notes/count"
    expect(callableOf(call({ callable: stamped }), {})).toBe(stamped)
    // An unstamped call spells what its name resolves to the same way.
    expect(
      callableOf(call({ name: "save" }), resolveTool(assistant, "save"))
    ).toBe("substrate.reamde.dev/core/function/~/notes/savenote")
    expect(
      callableOf(call({ name: "titler" }), resolveTool(assistant, "titler"))
    ).toBe("substrate.reamde.dev/core/agent/~/notes/titler")
    expect(callableOf(call({ name: "ghost" }), {})).toBe("ghost")
  })

  it("reads a call by the line the server wrote on it", () => {
    const line = {
      icon: "web",
      action: "Search the web for “vacuums”",
      doing: "Searching the web for “vacuums”",
      done: "Searched the web for “vacuums”",
    }
    const search = call({
      name: "web_search",
      callable: "substrate.reamde.dev/core/function/~/web/search",
      line,
    })
    const known = { function: "~/web/search" }
    expect(callToolLine(search, known)).toEqual(line)
    expect(reads(search, known)).toBe(line.done)
    expect(reads({ ...search, ok: undefined }, known)).toBe(line.doing)
    expect(reads({ ...search, job: "working" }, known)).toBe(line.doing)
    for (const over of [
      { ok: false },
      { job: "failed" as const },
      { job: "canceled" as const },
      {
        changes: [
          {
            seq: 1,
            op: "put",
            kind: "substrate.reamde.dev/llm/approval",
            id: "a1",
          },
        ],
      },
    ]) {
      expect(reads({ ...search, ...over }, known)).toBe(line.action)
    }
    // How much came back is the console's to say, and only at the end.
    const hits = (...urls: string[]) =>
      JSON.stringify({
        output: { results: urls.map((url) => ({ title: "", url })) },
      })
    const two = hits("https://a.example", "https://b.example")
    expect(reads({ ...search, output: two }, known)).toBe(
      `${line.done}, 2 results`
    )
    expect(reads({ ...search, output: hits("https://a.example") }, known)).toBe(
      `${line.done}, 1 result`
    )
    expect(reads({ ...search, output: two, ok: false }, known)).toBe(
      line.action
    )
  })

  it("reads a search and a page of a call without a line from what came back", () => {
    const known = { function: "~/web/fetch" }
    const page = call({
      name: "web_read",
      arguments: '{"url":"https://www.bbc.example/news?token=abc"}',
      output: JSON.stringify({
        output: { url: "https://www.bbc.example/news", content: "News." },
      }),
    })
    expect(reads(page, known)).toBe("Read bbc.example")
    // Something it made also has an address and a title.
    const made = call({
      name: "create_issue",
      output: '{"output":{"url":"https://a.example/1","title":"Bug"}}',
    })
    expect(reads(made, known)).toBe("Create issue")
    const search = call({
      name: "web_search",
      arguments: '{"query":"best sourdough"}',
      output: JSON.stringify({
        output: { results: [{ title: "", url: "https://a.example" }] },
      }),
    })
    expect(reads(search, known)).toBe("Searched for “best sourdough”, 1 result")
    expect(reads({ ...search, ok: false }, known)).toBe(
      "Web search: “best sourdough”"
    )
  })

  it("says what a read found after the line", () => {
    const query = { function: "substrate.reamde.dev/core/query" }
    const search = call({
      arguments: '{"q":"handover"}',
      output:
        '{"records":[{"kind":"a.b/c/d","id":"1"},{"kind":"a.b/c/d","id":"2"}]}',
    })
    expect(reads(search, query)).toBe(
      "Searched your records for “handover”, found 2"
    )
    expect(reads({ ...search, ok: undefined }, query)).toBe(
      "Searching your records for “handover”"
    )
    expect(
      reads(
        call({
          arguments: '{"filter":{"kinds":["~/tasks/task","~/notes/note"]}}',
        }),
        query
      )
    ).toBe("Looked through tasks and notes")
    // The one record found is named.
    expect(
      reads(
        call({
          arguments: '{"kind":"~/people/person","id":"g"}',
          output:
            '{"record":{"kind":"~/people/person","id":"g","properties":{"title":"Grace Hopper"}}}',
        }),
        query
      )
    ).toBe("Read a person, “Grace Hopper”")
    expect(
      reads(
        call({
          arguments: '{"q":"handover"}',
          output:
            '{"records":[{"kind":"a.b/c/d","id":"1","properties":{"title":"The handover"}}]}',
        }),
        query
      )
    ).toBe("Searched your records for “handover”, found “The handover”")
  })

  it("takes the article a word is said with, not the one its letter suggests", () => {
    for (const noun of [
      "unit",
      "user",
      "URL",
      "utility",
      "eucalyptus",
      "one-off",
      "book",
    ]) {
      expect(withArticle(noun)).toBe(`a ${noun}`)
    }
    for (const noun of [
      "umbrella",
      "update",
      "upload",
      "author",
      "event",
      "idea",
      "hour",
    ]) {
      expect(withArticle(noun)).toBe(`an ${noun}`)
    }
  })

  it("names the record a write or an edit worked on, once", () => {
    const write = { function: "substrate.reamde.dev/core/write" }
    const book = { kind: "~/reading/book", id: "b1" }
    const wrote = (title: string, over = {}) =>
      call({
        arguments: JSON.stringify({
          op: "patch",
          ...book,
          input: { properties: { description: "x" } },
        }),
        output: JSON.stringify({ record: { ...book, properties: { title } } }),
        ...over,
      })
    const line = callToolLine(wrote("Dune"), write)
    expect(reads(wrote("Dune"), write)).toBe(`${line.done}, “Dune”`)
    expect(reads(wrote("Dune", { ok: false }), write)).toBe(line.action)
    // The line of a new record quotes its title already.
    const added = { ...line, done: "Added a book “Dune”" }
    expect(reads(wrote("Dune", { line: added }), write)).toBe(added.done)
    // A heading read for the line, and one too long to quote whole.
    const edit = { function: "substrate.reamde.dev/core/edit" }
    const edited = call({
      arguments:
        '{"op":"replace","kind":"~/notes/note","id":"n1","property":"body","edits":[{},{}]}',
      output: '{"kind":"~/notes/note","id":"n1","edits":2}',
    })
    expect(reads(edited, edit, "Garden")).toBe(
      `${callToolLine(edited, edit).done}, “Garden”`
    )
    const long =
      "A very long title that goes on and on about the garden and the weather"
    expect(reads(wrote(long), write)).toBe(
      `${line.done}, “A very long title that goes on and on about the garden and…”`
    )
  })

  it("asks a sub-agent by its name", () => {
    const titler = { subagent: "~/notes/titler" }
    const asked = call({ name: "titler", arguments: '{"input":"Name it"}' })
    expect(reads(asked, titler)).toBe("Asked Titler: Name it")
    expect(reads({ ...asked, ok: undefined }, titler)).toBe(
      "Asking Titler: Name it"
    )
  })

  it("says what it found scheduled, and which one it stopped", () => {
    const schedule = { function: "substrate.reamde.dev/core/schedule" }
    const did = (args: object, output: object, over = {}) =>
      call({
        name: "schedule",
        arguments: JSON.stringify(args),
        output: JSON.stringify(output),
        ...over,
      })
    const made = did(
      { op: "create", label: "Say what is due", runAt: "2026-12-24" },
      { id: "s1", state: "scheduled" }
    )
    expect(reads(made, schedule)).toBe(callToolLine(made, schedule).done)
    expect(scheduledIdOf(made, schedule)).toBe("s1")

    const stopped = did({ op: "cancel", actionId: "s1" }, { id: "s1" })
    const { done } = callToolLine(stopped, schedule)
    expect(reads(stopped, schedule)).toBe(done)
    expect(reads(stopped, schedule, "Say what is due")).toBe(
      `${done}, “Say what is due”`
    )
    // A schedule without a label is titled by its id, which names nothing.
    expect(reads(stopped, schedule, "s1")).toBe(done)
    expect(scheduledIdOf(stopped, schedule)).toBe("s1")
    const late = did(
      { op: "cancel", actionId: "s1" },
      { id: "s1", state: "done", status: "already done" }
    )
    expect(reads(late, schedule)).toBe(`${done}, which had already ended`)

    const looked = did({ op: "list" }, { actions: [], count: 0 })
    expect(reads(looked, schedule)).toBe("Checked what is scheduled, found 0")
    expect(reads(did({ op: "list" }, {}), schedule)).toBe(
      "Checked what is scheduled"
    )
    // A list names no one schedule, and another tool's record is none.
    expect(scheduledIdOf(looked, schedule)).toBeUndefined()
    const read = call({
      arguments: "{}",
      output: JSON.stringify({ record: { kind: "~/tasks/task", id: "t1" } }),
    })
    const query = { function: "substrate.reamde.dev/core/query" }
    expect(toolSubject(read, query)?.id).toBe("t1")
    expect(scheduledIdOf(read, query)).toBeUndefined()
  })

  it("never says that something is scheduled before it is", () => {
    const schedule = { function: "substrate.reamde.dev/core/schedule" }
    const refused = call({
      name: "schedule",
      arguments: '{"op":"create","label":"Say what is due"}',
      output: '{"error":"runAt is required"}',
      ok: false,
    })
    expect(reads(refused, schedule)).toBe(
      callToolLine(refused, schedule).action
    )
    expect(scheduledIdOf(refused, schedule)).toBeUndefined()
  })

  it("words a call that carries no line", () => {
    // An environment's tool reads by the console's own table.
    const sandbox = {
      action: "Search files",
      doing: "Searching files",
      done: "Searched files",
    }
    expect(
      reads(call({ name: "e_1__search", ok: undefined }), { sandbox })
    ).toBe("Searching files")
    // Any other call reads by the name the model called.
    expect(
      reads(call({ name: "save_note" }), { function: "~/notes/savenote" })
    ).toBe("Save note")
  })

  it("says that the agent chose the chat's environment", () => {
    const chose = call({ name: "choose_sandbox" })
    expect(reads(chose)).toBe("Chose an environment")
    expect(reads({ ...chose, ok: false })).toBe("Choose an environment")
  })

  it("routes a tool", () => {
    expect(toolRoute("substrate.reamde.dev/core/query")).toEqual({
      authority: "substrate.reamde.dev",
      pkg: "core",
      name: "query",
    })
    expect(toolRoute("not-a-reference")).toBeUndefined()
  })
})

describe("what an agent may see and change", () => {
  it("reads a wildcard read grant as all your data", () => {
    expect(canSee(assistant)).toBe("All your data")
  })

  it("reads exact kinds and globs as words", () => {
    const agent = record({
      properties: {
        permissions: {
          reads: {
            kinds: ["~/tasks/task", "~/notes/*"],
          },
        },
      },
    })
    expect(canSee(agent)).toBe("Tasks and everything in Notes")
    expect(canSee(record({}))).toBeUndefined()
  })

  it("separates changing things itself from suggesting them", () => {
    expect(canChange(assistant)).toBe(
      "Tasks. It suggests anything you should decide yourself."
    )
    const proposer = record({
      properties: {
        tools: [fn("substrate.reamde.dev/core/propose")],
        permissions: {
          writes: [
            "substrate.reamde.dev/core/kind/substrate.reamde.dev/core/recordpatchrequest",
          ],
        },
      },
    })
    expect(canChange(proposer)).toBe(
      "Nothing on its own; it suggests changes and you approve each one"
    )
    // What it schedules it writes itself, only later.
    expect(
      canChange(
        record({
          properties: {
            tools: [fn("substrate.reamde.dev/core/schedule")],
            permissions: { writes: ["~/tasks/task"] },
          },
        })
      )
    ).toBe("Tasks")
    // The tools alone change nothing: what they may write is granted.
    expect(
      canChange(
        record({
          properties: {
            tools: [
              fn("substrate.reamde.dev/core/write"),
              fn("substrate.reamde.dev/core/schedule"),
            ],
          },
        })
      )
    ).toBe("Nothing")
    expect(canChange(record({}))).toBe("Nothing")
    expect(
      canChange(record({ properties: { tools: [fn("~/notes/savenote")] } }))
    ).toBe(
      "Nothing directly. Its tools can, each within what it’s allowed to do"
    )
  })

  it("offers openers by what the agent can do", () => {
    expect(examplePrompts(assistant)).toHaveLength(3)
    expect(examplePrompts(record({}))).toEqual(["What can you help me with?"])
    expect(examplePrompts(undefined)).toEqual([])
  })
})

describe("a suggested change, in words", () => {
  it("labels a property", () => {
    expect(propertyLabel("dueAt")).toBe("Due")
    expect(propertyLabel("assignee")).toBe("Assignee")
    expect(propertyLabel("first_name")).toBe("First name")
  })

  it("finds what a new record would be called", () => {
    expect(proposedHeading({ name: "Status page", status: "open" })).toEqual({
      key: "name",
      text: "Status page",
    })
    expect(proposedHeading({ status: "open" })).toBeUndefined()
  })
})

describe("sinceWords", () => {
  const now = Date.parse("2026-09-26T12:00:00Z")
  it("reads a stamp ahead of the clock as just now, never as the future", () => {
    expect(sinceWords("2026-09-26T20:00:00Z", now)).toBe("just now")
    expect(sinceWords("2026-09-26T12:00:30Z", now)).toBe("just now")
  })
  it("reads the past as ago", () => {
    expect(sinceWords("2026-09-26T09:00:00Z", now)).toBe("3h ago")
  })
})

describe("threadTally", () => {
  it("reads the stored status and the tally, absent stays absent", () => {
    const t = threadTally(
      record({
        properties: {
          status: "ok",
          turns: 3,
          toolCalls: 1,
          promptTokens: 1200,
          completionTokens: 34,
          totalTokens: 1234,
          costUSD: 0.01234,
        },
      })
    )
    expect(tallyWords(t)).toEqual([
      "ok",
      "3 turns",
      "1 tool call",
      "1,234 tokens (1,200 in, 34 out)",
      "US$0.0123",
    ])
    expect(tallyWords(threadTally(record({ properties: {} })))).toEqual([])
  })
  it("names why an overbudget run ended", () => {
    const t = threadTally(
      record({ properties: { status: "overbudget", reason: "turns" } })
    )
    expect(tallyWords(t)).toEqual(["overbudget (turns)"])
  })
})

describe("a change request's thread and verdict", () => {
  it("reads the thread id off the reference", () => {
    expect(
      requestThreadId(
        record({
          properties: {
            thread: { ref: "substrate.reamde.dev/llm/thread/th-1" },
          },
        })
      )
    ).toBe("th-1")
    expect(requestThreadId(record({}))).toBeUndefined()
  })
  it("reads the judge's audit annotation, tolerantly", () => {
    const v = judgeVerdictOf(
      record({
        annotations: {
          "policy/verdict": {
            verdict: "allow",
            confidence: 0.82,
            rationale: "a routine bump",
          },
        },
      })
    )
    expect(v && verdictWords(v)).toBe(
      "A judge said allow (82% sure): a routine bump"
    )
    expect(
      judgeVerdictOf(record({ annotations: { "policy/verdict": {} } }))
    ).toBeUndefined()
  })
})

describe("attaching to a running turn", () => {
  it("collects the stored rows' turns", () => {
    expect(persistedTurns([])).toEqual(new Set())
    expect(
      persistedTurns([
        record({ properties: { turn: 0 } }),
        record({ properties: { turn: 4 } }),
        record({ properties: { turn: "7" } }),
      ])
    ).toEqual(new Set([0, 4]))
  })

  it("drops replayed events a stored row holds and keeps the rest", () => {
    const events = [
      { kind: "thread" as const, thread: "t1" },
      { kind: "toolStarted" as const, id: "c0", turn: 2 },
      { kind: "toolFinished" as const, id: "c0", turn: 2 },
      { kind: "delta" as const, text: "hi", turn: 3 },
      { kind: "compacted" as const, covered: 4 },
    ]
    expect(events.filter((e) => !isReplayed(e, new Set([0, 1, 2])))).toEqual([
      events[0],
      events[3],
      events[4],
    ])
    expect(events.filter((e) => !isReplayed(e, new Set()))).toEqual(events)
  })

  it("keeps a streaming reply whose turn a later resolution row passed", () => {
    // The user row is 0, the reply streams at 1, and a resolution written
    // meanwhile took 2: the reply has no row yet and must stay.
    const held = new Set([0, 2])
    expect(isReplayed({ kind: "delta", text: "a", turn: 1 }, held)).toBe(false)
  })

  it("keeps the events about a message sent mid-turn, whose row it may hold", () => {
    // The row says the message exists; only the events say whether the
    // model has been handed it.
    const held = new Set([0, 1, 2])
    expect(
      isReplayed({ kind: "messageQueued", id: "q1", turn: 2, text: "x" }, held)
    ).toBe(false)
    expect(isReplayed({ kind: "messageTaken", id: "q1", turn: 2 }, held)).toBe(
      false
    )
  })

  it("finds the newest reply's ordinal among the rows", () => {
    const row = (turn: number, role: string) =>
      record({
        id: `m${turn}`,
        kind: "substrate.reamde.dev/llm/message",
        properties: { turn, role },
      })
    expect(newestReplyTurn([])).toBe(-1)
    // A tool row past the reply is no reply: it reads nothing.
    expect(
      newestReplyTurn([
        row(0, "user"),
        row(1, "assistant"),
        row(2, "user"),
        row(3, "tool"),
      ])
    ).toBe(1)
  })
})

describe("offered tools", () => {
  const offering = (id: string, offer?: Record<string, unknown>) =>
    record({
      id,
      kind: "substrate.reamde.dev/core/function",
      properties: offer ? { offer } : {},
    })
  const functions = [
    offering("feeds.example.com/feeds/today", { agents: true }),
    offering("~/notes/savenote", { agents: true }),
    offering("~/notes/stats", { agents: true }),
    offering("~/notes/plain"),
    offering("other.example.com/other/save", { agents: true, name: "save" }),
    offering("other.example.com/other/withheld", { agents: false }),
  ]

  it("takes nothing without toolsFrom", () => {
    expect(agentOfferedTools(assistant, functions)).toEqual([])
  })

  it("takes what toolsFrom matches, in identity order, after the named tools", () => {
    const agent = record({
      ...assistant,
      properties: {
        ...assistant.properties,
        toolsFrom: [{ functions: "*" }],
      },
    })
    // Byte order, the server's: `~` sorts after every letter.
    expect(agentOfferedTools(agent, functions)).toEqual([
      { function: "feeds.example.com/feeds/today", name: "feeds_today" },
      { function: "~/notes/stats", name: "notes_stats" },
    ])
    const narrow = record({
      ...assistant,
      properties: {
        ...assistant.properties,
        toolsFrom: [{ functions: "feeds.example.com/*" }],
      },
    })
    expect(agentOfferedTools(narrow, functions)).toEqual([
      { function: "feeds.example.com/feeds/today", name: "feeds_today" },
    ])
  })

  it("caps offered functions at MAX_OFFERED_TOOLS (64)", () => {
    const agent = record({
      ...assistant,
      properties: {
        ...assistant.properties,
        toolsFrom: [{ functions: "*" }],
      },
    })
    const many = Array.from({ length: MAX_OFFERED_TOOLS + 1 }, (_, i) => {
      const suffix = String(i).padStart(2, "0")
      return offering(`feeds.example.com/feeds/f${suffix}`, { agents: true })
    })
    const picked = agentOfferedTools(agent, many)
    expect(MAX_OFFERED_TOOLS).toBe(64)
    expect(picked).toHaveLength(MAX_OFFERED_TOOLS)
    expect(picked[0]).toEqual({
      function: "feeds.example.com/feeds/f00",
      name: "feeds_f00",
    })
    expect(picked[picked.length - 1]).toEqual({
      function: "feeds.example.com/feeds/f63",
      name: "feeds_f63",
    })
  })
})
