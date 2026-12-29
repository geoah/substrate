import { describe, expect, it } from "vitest"
import cases from "../cases/tool-lines.json"
import {
  ACRONYMS,
  IRREGULAR_PLURALS,
  kindNameWords,
  NAME_VERBS,
  NAME_WORDS,
  PROPER_NAMES,
} from "./name-words"
import {
  approvalLineForm,
  plainToolLine,
  serverToolLine,
  toolIcon,
  toolLine,
  toolLineForm,
  TOOL_ICONS,
  type ToolLineCall,
} from "./tool-line"

const LINE = {
  icon: "web",
  action: "Search the web",
  doing: "Searching the web",
  done: "Searched the web",
}

const query =
  "substrate.reamde.dev/core/function/substrate.reamde.dev/core/query"

// The server's Go tests run the same file.
describe("the shared cases", () => {
  it.each(cases.plain)("words a plain call: $name", (c) => {
    const { tool, title, input, want, ...call }: PlainCase = c
    const schema = input && { properties: input }
    expect(
      plainToolLine({ ...call, name: tool, input: schema }, title)
    ).toEqual({
      icon: "tool",
      action: want,
      doing: want,
      done: want,
    })
  })

  it.each(cases.address)("cuts an address to its host: $name", (c) => {
    const call = { name: "query", callable: query }
    const line = toolLine({ ...call, arguments: JSON.stringify({ q: c.text }) })
    const shown = c.want && ` for “${c.want}”`
    expect(line.done).toBe(
      `${shown ? "Searched" : "Looked through"} your records${shown}`
    )
  })

  it.each(cases.kinds)("names a kind: $name", ({ name, ...want }) => {
    expect(kindNameWords(name)).toEqual(want)
  })

  it("splits names by the server's words", () => {
    const { words, verbs, spelling, plurals } = cases.names
    expect([...NAME_WORDS].join(" ")).toBe(words)
    expect(NAME_VERBS.join(" ")).toBe(verbs)
    expect({ ...ACRONYMS, ...PROPER_NAMES }).toEqual(spelling)
    expect(IRREGULAR_PLURALS).toEqual(plurals)
  })

  it.each(cases.engine)("words an engine call: $name", (c) => {
    const { tool, environments, want, ...call }: EngineCase = c
    expect(
      toolLine(
        { ...call, name: tool },
        { environment: (id) => environments?.[id] }
      )
    ).toEqual(want)
  })

  it.each(cases.form)("picks a form: $name", (c) => {
    expect(toolLineForm(c.state)).toBe(c.want)
  })

  it.each(cases.approval)("picks a form for an approval: $state", (c) => {
    expect(approvalLineForm(c.state)).toBe(c.want)
  })

  it("knows the server's icons", () => {
    expect(TOOL_ICONS).toEqual(cases.icons)
  })
})

interface PlainCase extends Omit<ToolLineCall, "name"> {
  name: string
  tool: string
  title?: string
  want: string
}

interface EngineCase extends Omit<ToolLineCall, "name"> {
  name: string
  tool: string
  environments?: Record<string, string | undefined>
  want: object
}

it("shows the server's line over its own words", () => {
  const call = { name: "query", callable: query, arguments: `{"q":"milk"}` }
  expect(toolLine({ ...call, line: LINE })).toEqual(LINE)
  expect(toolLine(call).done).toBe("Searched your records for “milk”")
})

it("takes nothing for a line that is none", () => {
  for (const value of [
    undefined,
    null,
    "Search",
    [LINE],
    { ...LINE, done: undefined },
    { ...LINE, doing: "" },
    { ...LINE, action: 7 },
  ]) {
    expect(serverToolLine(value)).toBeUndefined()
  }
  expect(serverToolLine({ ...LINE, icon: 7 })?.icon).toBe("tool")
})

it("draws an icon it does not know as a tool", () => {
  expect(toolIcon(LINE)).toBe("web")
  expect(toolIcon({ ...LINE, icon: "rocket" })).toBe("tool")
})

it("calls a kind what the client knows it as", () => {
  const kind = () => ({ singular: "PR review", plural: "PR reviews" })
  const line = (args: object) =>
    toolLine(
      { name: "query", callable: query, arguments: JSON.stringify(args) },
      { kind }
    ).done
  expect(line({ kind: "~/github/review", id: "1" })).toBe("Read a PR review")
  expect(line({ kind: "~/github/review" })).toBe("Looked through PR reviews")
})
