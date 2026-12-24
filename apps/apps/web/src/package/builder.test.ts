import { createParser } from "@openuidev/lang-core"
import { beforeAll, describe, expect, it } from "vitest"
import buildStream from "../../dev/fixtures/book-build.ndjson?raw"
import changeStream from "../../dev/fixtures/book-change.ndjson?raw"
import ratingProgram from "../../dev/fixtures/books-rating.openui?raw"
import {
  DEFAULT_LIBRARY,
  LIBRARY_IDS,
  LIBRARY_META,
  loadLibrary,
  type LibraryId,
} from "../runtime"
import {
  APP_TOOLS,
  BOOKS_EXAMPLE,
  CHOOSER_PROMPT,
  EXAMPLES,
  builderPrompt,
  chosenLibrary,
  toolsFor,
} from "./builder"
import {
  AGENT_KIND,
  BUILDER_AGENTS,
  BUILDER_AGENT_ID,
  BUILDER_MODELS,
  CHOOSER_AGENT_ID,
  CHOOSER_MODELS,
  DRAFT_KIND,
  builderDocument,
  chooserDocument,
  KIND_KIND,
  PACKAGE_KIND,
  packageDocuments,
} from "./documents"
import type { SubstrateClient } from "@substrate/client"
import { declarationMatches, readPackageState } from "./ensure"

/** The agent row's prompt limit. */
const PROMPT_LIMIT = 64 * 1024

/** Every fenced openui-lang block in a text. */
function blocks(text: string): string[] {
  return [...text.matchAll(/```openui-lang\n([\s\S]*?)```/g)].map((m) => m[1])
}

/** The final reply a captured chat stream settled with. */
function streamReply(ndjson: string): string {
  const done = ndjson
    .trim()
    .split("\n")
    .map((line) => JSON.parse(line) as { kind: string; result?: unknown })
    .find((e) => e.kind === "done")
  return (done?.result as { reply: string }).reply
}

/** What a built app must not hold, wherever in the tree: a Button with no
 * action (it sends its label to a model that is not there) and
 * @ToAssistant. Elements and the AST of an @Each template both. */
function buttonsWithoutAction(node: unknown, found: string[] = []): string[] {
  if (Array.isArray(node)) {
    for (const n of node) buttonsWithoutAction(n, found)
    return found
  }
  if (!node || typeof node !== "object") return found
  const o = node as Record<string, unknown>
  if (o.type === "element" && o.typeName === "Button") {
    const props = o.props as Record<string, unknown>
    if (props.action == null) found.push(String(props.label))
  }
  if (o.k === "Comp" && o.name === "Button") {
    const mapped = (o.mappedProps ?? {}) as Record<string, unknown>
    if (mapped.action == null) found.push("a Button in a template")
  }
  if (o.k === "Comp" && o.name === "ToAssistant") found.push("@ToAssistant")
  for (const v of Object.values(o)) buttonsWithoutAction(v, found)
  return found
}

async function expectCleanProgram(
  program: string,
  library: LibraryId = DEFAULT_LIBRARY
) {
  const drawn = await loadLibrary(library)
  const parsed = createParser(drawn.library.toJSONSchema(), drawn.root).parse(
    program
  )
  expect(parsed.meta.errors).toEqual([])
  expect(parsed.meta.unresolved).toEqual([])
  expect(parsed.meta.orphaned).toEqual([])
  expect(parsed.meta.incomplete).toBe(false)
  expect(parsed.root?.typeName).toBe(drawn.root)
  expect(buttonsWithoutAction(parsed.root)).toEqual([])
  expect(program).not.toContain("@ToAssistant")
  const head = program.trimStart().split("\n").slice(0, 3)
  expect(head[0]).toMatch(/^# name: \S/)
  expect(head[1]).toMatch(/^# icon: [a-z0-9-]+$/)
  expect(head[2]).toMatch(/^# description: \S/)
  for (const q of parsed.queryStatements)
    expect(q.statementId).not.toMatch(/^\$/)
}

describe("the builder agent", () => {
  beforeAll(async () => {
    await Promise.all(LIBRARY_IDS.map((id) => loadLibrary(id)))
  }, 30_000)

  it("joins ~/apps after the kinds, one per library, each a supporting agent the chat route takes", async () => {
    const docs = await packageDocuments()
    expect(docs.map((d) => d.kind)).toEqual([
      PACKAGE_KIND,
      KIND_KIND,
      KIND_KIND,
      AGENT_KIND,
      AGENT_KIND,
      AGENT_KIND,
    ])
    expect(docs.slice(4).map((d) => d.metadata.id)).toEqual(
      LIBRARY_IDS.map((id) => BUILDER_AGENTS[id])
    )
    expect(BUILDER_AGENTS[DEFAULT_LIBRARY]).toBe(BUILDER_AGENT_ID)
    expect(BUILDER_AGENT_ID).toBe("~/apps/builder")
    for (const agent of docs.slice(4)) {
      expect(agent.data.authority).toBe("~")
      expect(agent.data.package).toBe("apps")
      expect(agent.data.purpose).toBe("supporting")
      expect(agent.data).not.toHaveProperty("hiddenFromChat")
    }
  })

  it("describes every agent in one sentence the server takes", async () => {
    for (const doc of (await packageDocuments()).filter(
      (d) => d.kind === AGENT_KIND
    )) {
      const description = String(doc.data.description)
      expect(description.length, doc.metadata.id).toBeLessThanOrEqual(200)
      expect(description, doc.metadata.id).toMatch(/^[A-Z][^.]*\.$/)
    }
  })

  it("gives the dashboard builder no way to declare, and its draft alone to change", async () => {
    const data = (await builderDocument("openui-dashboard")).data
    expect(data.permissions).toEqual({
      reads: { kinds: ["*", DRAFT_KIND] },
      writes: [DRAFT_KIND],
    })
    expect(data.tools).toEqual([
      { function: "substrate.reamde.dev/core/query" },
      { function: "substrate.reamde.dev/core/edit" },
    ])
    expect(toolsFor("openui-dashboard").map((t) => t.name)).toEqual([
      "list_records",
      "get_record",
      "aggregate_records",
    ])
    expect(await builderPrompt("openui-dashboard")).not.toContain(
      "create_record"
    )
  })

  it("reads every kind, declares packages and kinds, and changes a draft's text and no other record", async () => {
    const data = (await builderDocument()).data
    expect(data.permissions).toEqual({
      reads: { kinds: ["*", DRAFT_KIND] },
      writes: [PACKAGE_KIND, KIND_KIND, DRAFT_KIND],
    })
    // No write tool: the draft is reached through edit alone, and an app's
    // own record, which is what runs, is in no builder's grant.
    expect(data.tools).toEqual([
      { function: "substrate.reamde.dev/core/query" },
      { function: "substrate.reamde.dev/core/vocabulary" },
      { function: "substrate.reamde.dev/core/edit" },
    ])
    for (const id of LIBRARY_IDS) {
      const grants = (await builderDocument(id)).data.permissions as {
        writes: string[]
      }
      expect(grants.writes, id).not.toContain("~/apps/app")
    }
    const budgets = data.budgets as Record<string, number>
    expect(budgets.spendCentsPerDay).toBeGreaterThan(0)
    expect(budgets.maxToolCalls).toBeGreaterThanOrEqual(8)
  })

  it("runs on one model of each seeded row, and writes a long reply", async () => {
    const data = (await builderDocument()).data
    const rows = BUILDER_MODELS.map((m) => m.split(":")[0])
    expect(rows).toEqual(["anthropic", "openai", "gemini"])
    expect(data.runsOn).toEqual(BUILDER_MODELS)
    expect(data).not.toHaveProperty("provider")
    const params = data.params as Record<string, unknown>
    expect(params.maxTokens).toBeGreaterThanOrEqual(16000)
    expect(params.reasoningEffort).toBe("medium")
  })

  it("matches its row as the server stores it, references and all", async () => {
    const doc = await builderDocument()
    const data = doc.data
    const ref = (kind: string, id: string) => ({ ref: `${kind}/${id}` })
    const stored = {
      ...data,
      title: "builder",
      version: 3,
      runsOn: BUILDER_MODELS.map((m) =>
        ref("substrate.reamde.dev/llm/model", m)
      ),
      tools: [
        {
          function: ref(
            "substrate.reamde.dev/core/function",
            "substrate.reamde.dev/core/query"
          ),
        },
        {
          function: ref(
            "substrate.reamde.dev/core/function",
            "substrate.reamde.dev/core/vocabulary"
          ),
        },
        {
          function: ref(
            "substrate.reamde.dev/core/function",
            "substrate.reamde.dev/core/edit"
          ),
        },
      ],
      permissions: {
        reads: { kinds: [ref(KIND_KIND, "*"), ref(KIND_KIND, DRAFT_KIND)] },
        writes: [
          ref(KIND_KIND, PACKAGE_KIND),
          ref(KIND_KIND, KIND_KIND),
          ref(KIND_KIND, DRAFT_KIND),
        ],
      },
    }
    expect(declarationMatches(doc, stored)).toBe(true)
    expect(
      declarationMatches(doc, { ...stored, prompt: "an older prompt" })
    ).toBe(false)
    expect(
      declarationMatches(doc, {
        ...stored,
        runsOn: [ref("substrate.reamde.dev/llm/model", "openai:gpt-6.2-sol")],
      })
    ).toBe(false)
  })
})

describe("Set up, once the builder joined ~/apps", () => {
  /** A client whose repository holds the given documents as stored. */
  async function holding(ids: string[]): Promise<SubstrateClient> {
    const docs = new Map(
      (await packageDocuments()).map((d) => [d.metadata.id, d])
    )
    return {
      record: (_kind: string, id: string) =>
        Promise.resolve(
          ids.includes(id) ? { properties: docs.get(id)!.data } : null
        ),
    } as unknown as SubstrateClient
  }

  it("updates a repository that has the package and lacks the agents", async () => {
    const found = await readPackageState(
      await holding(["~/apps", "~/apps/app"])
    )
    expect(found).toEqual({
      state: "outdated",
      ids: [
        DRAFT_KIND,
        CHOOSER_AGENT_ID,
        ...LIBRARY_IDS.map((id) => BUILDER_AGENTS[id]),
      ],
    })
  })

  it("updates one that has the first build's lone builder", async () => {
    const found = await readPackageState(
      await holding(["~/apps", "~/apps/app", BUILDER_AGENT_ID])
    )
    expect(found).toEqual({
      state: "outdated",
      ids: [DRAFT_KIND, CHOOSER_AGENT_ID, "~/apps/dashboards"],
    })
  })

  it("asks first where the package header is absent", async () => {
    expect((await readPackageState(await holding([]))).state).toBe("missing")
  })

  it("is current when every document is there", async () => {
    const all = (await packageDocuments()).map((d) => d.metadata.id)
    expect(await readPackageState(await holding(all))).toEqual({
      state: "current",
    })
  })

  it("caches verified package state by stamp and invalidates on version or stamp change", async () => {
    localStorage.clear()
    const docs = new Map(
      (await packageDocuments()).map((d) => [d.metadata.id, d])
    )
    let version = 1
    let builderReads = 0
    const client = {
      record: (_kind: string, id: string) => {
        if (id === BUILDER_AGENT_ID) builderReads++
        return Promise.resolve({
          createdAt: "2026-12-10T00:00:00Z",
          updatedAt: "2026-12-10T00:00:00Z",
          properties: {
            ...docs.get(id)!.data,
            version,
          },
        })
      },
    } as unknown as SubstrateClient

    expect(
      await readPackageState(client, undefined, { stamp: "stamp-1" })
    ).toEqual({ state: "current" })
    expect(builderReads).toBe(1)

    // Returning visit with matching stamp and record signatures succeeds without
    // re-checking declaration bodies (even if signature stays matched).
    expect(
      await readPackageState(client, undefined, { stamp: "stamp-1" })
    ).toEqual({ state: "current" })
    expect(builderReads).toBe(2)

    // Changing either record version or bundle stamp forces re-verification.
    version = 2
    expect(
      await readPackageState(client, undefined, { stamp: "stamp-1" })
    ).toEqual({ state: "current" })
    expect(
      await readPackageState(client, undefined, { stamp: "stamp-2" })
    ).toEqual({ state: "current" })
    localStorage.clear()
  })
})

describe("the chooser", () => {
  it("is one small completion, called and never chatted with", () => {
    const data = chooserDocument().data
    expect(chooserDocument().metadata.id).toBe(CHOOSER_AGENT_ID)
    expect(data.hiddenFromChat).toBe(true)
    expect(data.purpose).toBe("internal")
    expect(data).not.toHaveProperty("tools")
    expect(data).not.toHaveProperty("permissions")
    expect(data.runsOn).toEqual(CHOOSER_MODELS)
    expect(CHOOSER_MODELS.map((m) => m.split(":")[0])).toEqual([
      "anthropic",
      "openai",
      "gemini",
    ])
    expect((data.budgets as Record<string, number>).maxTurns).toBe(1)
    expect(new TextEncoder().encode(CHOOSER_PROMPT).length).toBeLessThan(2048)
  })

  it("reads its one word, and takes anything else for an app", () => {
    expect(chosenLibrary("dashboard")).toBe("openui-dashboard")
    expect(chosenLibrary("Dashboard.")).toBe("openui-dashboard")
    expect(chosenLibrary("app")).toBe("openui-intelligent")
    expect(chosenLibrary("")).toBe("openui-intelligent")
    expect(chosenLibrary("I am not sure")).toBe("openui-intelligent")
    // A calculator or a quiz is an app too: there is no third library.
    expect(CHOOSER_PROMPT).toContain("app or dashboard")
    expect(CHOOSER_PROMPT).not.toMatch(/\bpage\b/)
  })
})

describe("every builder's prompt", () => {
  it("fits the agent's limit", async () => {
    for (const id of LIBRARY_IDS) {
      const bytes = new TextEncoder().encode(await builderPrompt(id)).length
      // Both are within two kibibytes of it: each is a whole library, the
      // record tools, the rules and a worked example.
      expect(bytes, id).toBeLessThan(PROMPT_LIMIT - 1024)
    }
  })

  it("has a change made by exact edits in the draft, and a new program answered whole", async () => {
    for (const id of LIBRARY_IDS) {
      const text = await builderPrompt(id)
      expect(text, id).toContain("## Changing what exists")
      expect(text, id).toContain("about: substrate://~/apps/draft/<id>")
      // The edit tool's own words: the card the server shows says the rest.
      for (const word of [
        'op "view"',
        'op "replace"',
        "ifVersion",
        "{old, new}",
      ])
        expect(text, id).toContain(word)
      expect(text, id).toContain("holding the WHOLE program")
      expect(text, id).not.toContain("every time, a change included")
    }
  })

  it("is its library's own, with the record tools its programs are given", async () => {
    for (const id of LIBRARY_IDS) {
      const text = await builderPrompt(id)
      expect(text, id).toContain("## Component Signatures")
      expect(text, id).toContain("## Inline Mode")
      expect(text, id).toContain("# Substrate Apps")
      expect(text, id).toContain(`root = ${LIBRARY_META[id].root}(`)
      for (const tool of toolsFor(id))
        expect(text, id).toContain(`- ${tool.name}(`)
    }
    expect(await builderPrompt("openui-dashboard")).toContain(
      "Dashboard(children"
    )
    const app = await builderPrompt("openui-intelligent")
    expect(app).toContain("Flashcard(")
    // Substrate Apps' own components are listed with OpenUI's, and the
    // rules say what an app is made of with them.
    for (const name of [
      "Tabs",
      "Dialog",
      "Records",
      "RecordItem",
      "Chips",
      "Island",
      "Rating",
      "Tags",
      "Progress",
      "Facts",
      "Notice",
      "Empty",
    ])
      expect(app, name).toMatch(new RegExp(`^${name}\\(`, "m"))
    expect(app).toContain("## What an app is made of")
  })

  it("keeps the dashboard library's own rules and filters conflicting ones", async () => {
    const text = await builderPrompt("openui-dashboard")
    expect(text).toContain(
      "Dashboard holds an optional FilterBar first, then Sections"
    )
    expect(text).toContain("Only one FilterBar is drawn")
    expect(text).toContain("A dashboard only shows data")
    expect(text).not.toContain("run_sql")
    expect(text).not.toContain("Without a data tool")
  })

  it("gives every builder the clock, and says how a dashboard reads records", async () => {
    for (const id of LIBRARY_IDS) {
      const text = await builderPrompt(id)
      expect(text, id).toContain("@Today()")
      expect(text, id).toContain("@Bucket(")
    }
    const text = await builderPrompt("openui-dashboard")
    expect(text).toContain("## Where the numbers come from")
    expect(text).toContain('period: "previous"')
    expect(text).toContain("range: $range")
    expect(text).toContain("aggregate_records(")
  })

  it("teaches no program that talks to an assistant", async () => {
    for (const id of LIBRARY_IDS) {
      const text = await builderPrompt(id)
      const own = text.slice(text.indexOf("## Examples"))
      expect(own, id).not.toMatch(/Button\([^\n]*@ToAssistant/)
    }
  })

  it("teaches a worked example that parses clean in its own library", async () => {
    for (const id of LIBRARY_IDS) {
      const text = await builderPrompt(id)
      const own = text.slice(text.indexOf("# Substrate Apps"))
      const programs = blocks(own)
      expect(programs, id).toHaveLength(1)
      expect(programs[0].trim()).toBe(EXAMPLES[id].trim())
      await expectCleanProgram(programs[0], id)
    }
  })
})

describe("the app builder's worked example", () => {
  // A builder copies what the example does, whatever the rules say.
  it("writes with a Mutation alone: no query run after it, and no notice of its own", () => {
    const runs = [...BOOKS_EXAMPLE.matchAll(/@Run\((\w+)\)/g)].map((m) => m[1])
    expect(new Set(runs)).toEqual(
      new Set(["createBook", "updateBook", "rateBook", "deleteBook"])
    )
    expect(BOOKS_EXAMPLE).not.toContain("Notice(")
    expect(BOOKS_EXAMPLE).not.toContain(".error")
  })

  it("asks before it deletes, and ends a list that shows only its first rows in a button for more", () => {
    // The first Delete only asks; the one that deletes is behind it.
    expect(BOOKS_EXAMPLE).toContain('Button("Delete", @Set($sure, book.id)')
    expect(BOOKS_EXAMPLE).toContain(
      'Button("Delete", Action([@Run(deleteBook), @Set($open, false)])'
    )
    expect(BOOKS_EXAMPLE).toContain("first: $shown")
    expect(BOOKS_EXAMPLE).toContain(
      'books.count > $shown ? Button("Show more", @Set($shown, $shown + 200)'
    )
  })

  it("adds a book the same way from every button that adds one", () => {
    expect(BOOKS_EXAMPLE.match(/, addBook, /g)).toHaveLength(2)
  })
})

describe("the app builder's prompt", () => {
  let prompt = ""
  beforeAll(async () => {
    prompt = await builderPrompt()
  })

  it("begins with OpenUI's own prompt and describes the six tools", () => {
    expect(prompt).toContain("## Component Signatures")
    expect(prompt).toContain("## Inline Mode")
    for (const tool of APP_TOOLS) expect(prompt).toContain(`- ${tool.name}(`)
    expect(APP_TOOLS.map((t) => t.name)).toEqual([
      "list_records",
      "get_record",
      "aggregate_records",
      "create_record",
      "update_record",
      "delete_record",
    ])
  })

  it("keeps the page library's short example and leaves out the ones that call an assistant", () => {
    const examples = prompt.slice(
      prompt.indexOf("## Examples"),
      prompt.indexOf("## Inline Mode")
    )
    expect(examples).toContain("Pasta night")
    expect(examples).not.toContain("@ToAssistant")
    // Its guide with drawings is four and a half kilobytes of a capped
    // prompt.
    expect(examples).not.toContain("Svg(")
  })

  it("teaches only programs that parse clean", async () => {
    const own = prompt.slice(prompt.indexOf("# Substrate Apps"))
    const programs = blocks(own)
    expect(programs).toHaveLength(1)
    expect(programs[0].trim()).toBe(BOOKS_EXAMPLE.trim())
    for (const p of programs) await expectCleanProgram(p)
  })
})

describe("the scripted model's programs", () => {
  it("parse clean, the change included", async () => {
    await expectCleanProgram(BOOKS_EXAMPLE)
    await expectCleanProgram(ratingProgram)
  })

  it("arrive whole in the captured build, and as exact edits in the captured change", async () => {
    const built = blocks(streamReply(buildStream))
    expect(built).toHaveLength(1)
    await expectCleanProgram(built[0])

    // The change answers no program: it views the draft, then replaces.
    expect(blocks(streamReply(changeStream))).toEqual([])
    const calls = changeStream
      .trim()
      .split("\n")
      .map(
        (line) =>
          JSON.parse(line) as { kind: string; tool?: string; args?: string }
      )
      .filter((e) => e.kind === "toolStarted")
      .map((e) => ({
        tool: e.tool,
        args: JSON.parse(e.args ?? "{}") as {
          op: string
          kind: string
          property: string
          ifVersion?: number
          edits?: { old: string; new: string }[]
        },
      }))
    expect(calls.map((c) => [c.tool, c.args.op])).toEqual([
      ["edit", "view"],
      ["edit", "replace"],
    ])
    const replace = calls[1].args
    expect(replace).toMatchObject({ kind: DRAFT_KIND, property: "program" })
    expect(typeof replace.ifVersion).toBe("number")

    // Applied as the server applies them, each old matching one place,
    // the edits turn the built program into the one with a rating filter.
    let program = built[0].trimEnd()
    let sent = 0
    for (const edit of replace.edits ?? []) {
      expect(program.split(edit.old).length - 1).toBe(1)
      program = program.replace(edit.old, () => edit.new)
      sent += edit.old.length + edit.new.length
    }
    expect(program).toBe(ratingProgram.trimEnd())
    expect(program).toContain("$minRating")
    // A fraction of the program, which is the point of an edit.
    expect(sent).toBeLessThan(program.length / 3)
  })
})
