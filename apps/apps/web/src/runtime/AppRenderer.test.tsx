import type { ActionEvent } from "@openuidev/react-lang"
import { SubstrateClient } from "@substrate/client"
import { act, useCallback, useState } from "react"
import { createRoot, type Root } from "react-dom/client"
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest"
// eslint-disable-next-line no-restricted-imports -- apps-web does not depend on @substrate/testing, and adding it would change the lockfile
import { FakeSubstrate, until } from "../../../../kit/web/testing/src/index"
import { READING_DASHBOARD } from "../package/examples/reading"
import { viewState } from "./view"
import { handleAction, isOpenableUrl } from "./actions"
import { AppRenderer } from "./AppRenderer"
import { KIND_KIND } from "./declarations"
import type { ProgramError } from "./errors"
import { loadLibrary } from "./libraries"
import { useLiveRefresh } from "./refresh"
import { createToolProvider, type ToolProvider } from "./tools"

const BOOK = "~/scratch/book"

let fake: FakeSubstrate
let client: SubstrateClient
let host: HTMLDivElement
let root: Root

;(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true

beforeAll(async () => {
  await Promise.all([
    loadLibrary("openui-intelligent"),
    loadLibrary("openui-dashboard"),
  ])
}, 30_000)

beforeEach(() => {
  fake = new FakeSubstrate()
  vi.stubGlobal("fetch", fake.fetch)
  vi.stubGlobal(
    "matchMedia",
    (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener() {},
        removeEventListener() {},
        addListener() {},
        removeListener() {},
      }) as unknown as MediaQueryList
  )
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  client = new SubstrateClient(fake.origin, "tok")
  fake.seed(KIND_KIND, BOOK, {
    properties: { name: { type: "string" }, pages: { type: "int" } },
  })
  fake.seed(BOOK, "b1", { name: "Piranesi", pages: 272 })
  host = document.createElement("div")
  document.body.append(host)
  root = createRoot(host)
})

afterEach(async () => {
  await act(async () => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

const PROGRAM = `root = Col([form, list])
$name = ""
books = Query("list_records", {kind: "${BOOK}", orderBy: "name"}, {rows: [], count: 0})
list = Records(@Each(books.rows, "b", RecordItem(b.name)))
form = Row([Input($name, "Name"), Button("Rename", @Run(rename))])
rename = Mutation("update_record", {kind: "${BOOK}", id: "b1", properties: {name: $name}})
`

async function draw(
  program: string,
  tools: ToolProvider,
  onErrors?: (e: ProgramError[]) => void
) {
  await act(async () => {
    root.render(
      <AppRenderer program={program} toolProvider={tools} onErrors={onErrors} />
    )
  })
}

/** Waits, letting React and the fake's answers run, until `check` holds. */
async function waitFor(check: () => boolean, what: string) {
  await act(async () => {
    await until(check, 3000, what)
  })
}

const text = () => host.textContent ?? ""
const listReads = () =>
  fake.requests.filter((r) => r.path === "/api/v1/records").length

function type(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )!.set!
  setter.call(input, value)
  input.dispatchEvent(new Event("input", { bubbles: true }))
}

describe("AppRenderer", () => {
  it("runs a program's queries again when the feed carries a change to a kind it listed, keeping what was typed", async () => {
    const tools = createToolProvider(client)
    await draw(PROGRAM, tools)
    await waitFor(() => text().includes("Piranesi"), "the first rows")
    await waitFor(() => fake.openWatches === 1, "the feed to open")
    const input = host.querySelector("input")!
    await act(async () => type(input, "Dune"))
    const before = listReads()

    fake.change(BOOK, "b2", { name: "Kindred" })
    await waitFor(() => text().includes("Kindred"), "the change to show")
    expect(listReads()).toBe(before + 1)
    expect(host.querySelector("input")!.value).toBe("Dune")
    const watch = fake.requests.find((r) => r.path === "/api/v1/changes")!
    expect(watch.query.getAll("kinds")).toEqual([BOOK])
  })

  it("shows the program's own write without the program running its query", async () => {
    const tools = createToolProvider(client)
    await draw(PROGRAM, tools)
    await waitFor(() => text().includes("Piranesi"), "the first rows")
    const input = host.querySelector("input")!
    await act(async () => type(input, "The House"))
    const button = [...host.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Rename")
    )!
    await act(async () => button.click())
    await waitFor(() => text().includes("The House"), "the write to show")
    expect(fake.live(BOOK, "b1")?.properties.name).toBe("The House")
  })

  it("shows a refused query with the server's words, and reports it", async () => {
    const tools = createToolProvider(client)
    const reported: ProgramError[][] = []
    const program = PROGRAM.replaceAll(BOOK, "~/scratch/missing")
    await draw(program, tools, (e) => reported.push(e))
    await waitFor(
      () => text().includes("Couldn't read this app's records"),
      "the notice"
    )
    expect(text()).toContain(
      "books: ~/scratch/missing is not a kind this repository declares."
    )
    const last = reported.at(-1)!
    expect(last).toHaveLength(1)
    expect(last[0]).toMatchObject({ source: "query", statementId: "books" })
    // The set did not change between renders, so it was reported once.
    expect(
      reported.filter((e) => e.length === 1 && e[0].source === "query")
    ).toHaveLength(1)
  })

  it("says a refused write in its dock until it is dismissed, and again when the write is tried again", async () => {
    const tools = createToolProvider(client)
    await draw(PROGRAM.replace('id: "b1"', 'id: "gone"'), tools)
    await waitFor(() => text().includes("Piranesi"), "the first rows")
    const press = (name: string) =>
      act(async () =>
        [...host.querySelectorAll("button")]
          .find((b) => b.textContent?.includes(name))!
          .click()
      )
    const notice = () =>
      host.querySelector('.sa-dock > [data-app-notice="mutation"]')
    await press("Rename")
    await waitFor(() => notice() !== null, "the write's notice")
    expect(notice()!.textContent).toContain("That change wasn't saved")
    expect(notice()!.textContent).toContain(
      "rename: ~/scratch/book/gone not found"
    )

    await press("Dismiss")
    expect(notice()).toBeNull()
    // Refused again in the very same words, it is said again.
    await press("Rename")
    await waitFor(() => notice() !== null, "the second refusal")
  })

  it("reads again after a write by tools that say nothing of what they do", async () => {
    // Rows in memory, as the gallery has them: no client, no feed.
    const rows = [{ id: "b1", name: "Piranesi" }]
    const tools: ToolProvider = {
      list_records: () =>
        Promise.resolve({ rows: [...rows], count: rows.length }),
      update_record: (args) => {
        Object.assign(rows[0], args.properties)
        return Promise.resolve(rows[0])
      },
    }
    await draw(PROGRAM, tools)
    await waitFor(() => text().includes("Piranesi"), "the first rows")
    await act(async () => type(host.querySelector("input")!, "The House"))
    await act(async () =>
      [...host.querySelectorAll("button")]
        .find((b) => b.textContent?.includes("Rename"))!
        .click()
    )
    await waitFor(() => text().includes("The House"), "the write to show")
  })

  it("draws its dock first in the document, before the program it floats over", async () => {
    await draw(PROGRAM, createToolProvider(client))
    await waitFor(() => text().includes("Piranesi"), "the first rows")
    const renderer = host.querySelector("[data-app-renderer]")!
    expect(renderer.firstElementChild?.className).toBe("sa-dock")
  })

  it("says a program that draws nothing", async () => {
    await draw("books = 1\n", createToolProvider(client))
    expect(text()).toContain("This app draws nothing")
  })

  it("restores dashboard search and filters the worked example without a new query", async () => {
    const rows = ["Dune", "Piranesi"].map((title, i) => ({
      title,
      author: ["Herbert", "Clarke"][i],
      finishedDate: "2026-01-01",
      rating: 4,
      status: "read",
    }))
    const list_records = vi.fn(async () => ({ rows, count: 2 }))
    const errors = vi.fn()
    let saved = {}
    await act(async () =>
      root.render(
        <AppRenderer
          library="openui-dashboard"
          program={READING_DASHBOARD}
          initialState={{ $search: "Dune" }}
          onStateUpdate={(state) => {
            saved = viewState(state)
          }}
          onErrors={errors}
          toolProvider={{ list_records }}
        />
      )
    )
    await waitFor(() => text().includes("Dune"), "matching title")
    expect(text()).not.toContain("Piranesi")
    expect(text()).toContain("Finished from")
    const reads = list_records.mock.calls.length
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!
    await act(async () => type(input, "Piranesi"))
    expect(saved).toMatchObject({ $search: "Piranesi" })
    expect(text()).toContain("Piranesi")
    expect(text()).not.toContain("Dune")
    expect(list_records).toHaveBeenCalledTimes(reads)
    const author = [...host.querySelectorAll("button")].find((button) =>
      button.textContent?.includes("All authors")
    )
    expect(author).toBeDefined()
    await act(async () => author!.click())
    const options = [
      ...document.querySelectorAll<HTMLElement>(
        '[aria-label="Author"] [role="option"]'
      ),
    ]
    expect(options.map((option) => option.textContent)).toEqual([
      "All authors",
      "Herbert",
      "Clarke",
    ])
    await act(async () => options[2].click())
    expect(saved).toMatchObject({ $filterAuthor: "Clarke" })
    expect(list_records).toHaveBeenCalledTimes(reads + 2)
    expect(errors.mock.calls.flat(2)).toEqual([])
  })

  it("traces queries, formulas, and filter state in dashboard Sources mode", async () => {
    const dashboardProgram = `root = Dashboard([lead])
$range = "12m"
books = Query("list_records", {kind: "${BOOK}", range: $range}, {rows: [], count: 0})
total = @Count(books.rows)
lead = Section("Overview", [Kpis([Kpi("Total books", total, "number")])])
`
    const tools: ToolProvider = {
      list_records: () =>
        Promise.resolve({
          rows: [{ id: "b1", name: "Piranesi", pages: 272 }],
          count: 1,
          from: "2025-10-01",
          to: "2026-10-01",
        }),
    }
    const onInspectSourcesChange = vi.fn()
    await act(async () => {
      root.render(
        <AppRenderer
          program={dashboardProgram}
          library="openui-dashboard"
          toolProvider={tools}
          inspectSources={true}
          onInspectSourcesChange={onInspectSourcesChange}
        />
      )
    })
    await waitFor(() => text().includes("Total books"), "the dashboard KPI")
    const panel = host.querySelector<HTMLElement>("[data-app-provenance]")!
    expect(panel).not.toBeNull()
    expect(panel.textContent).toContain("Data sources")
    expect(panel.textContent).toContain("books = Query(list_records)")
    expect(panel.textContent).toContain("1 row")
    expect(panel.textContent).toContain('$range = "12m"')

    const target = host.querySelector<HTMLElement>(
      ".sa-app-body [data-openui-source]"
    )!
    expect(target).not.toBeNull()
    await act(async () => {
      target.click()
    })
    expect(panel.textContent).toContain("Source:")
    expect(panel.textContent).toContain("total = @Count(books.rows)")
    expect(panel.textContent).toContain("books = Query(list_records)")
    expect(panel.textContent).toContain('$range = "12m"')

    const allBtn = [...panel.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("All queries")
    )!
    await act(async () => allBtn.click())
    expect(panel.textContent).toContain("Data sources")

    // Clicking an interactive button inside the surface must NOT be hijacked by inspect mode.
    const filterProgram = `root = Dashboard([filters, lead])
$range = "12m"
$status = "all"
books = Query("list_records", {kind: "${BOOK}", range: $range}, {rows: [], count: 0})
total = @Count(books.rows)
filters = FilterBar([ChipFilter($status, [{value: "all", label: "All"}, {value: "read", label: "Read"}], "Status")])
lead = Section("Overview", [Kpis([Kpi("Total books", total, "number")])])
`
    await act(async () => {
      root.render(
        <AppRenderer
          program={filterProgram}
          library="openui-dashboard"
          toolProvider={tools}
          inspectSources={true}
          onInspectSourcesChange={onInspectSourcesChange}
        />
      )
    })
    await waitFor(() => text().includes("Read"), "filtered dashboard")
    const chipBtn = [
      ...host.querySelectorAll<HTMLButtonElement>(".sa-app-body button"),
    ].find((b) => b.textContent?.includes("Read"))!
    expect(chipBtn).toBeDefined()
    await act(async () => chipBtn.click())
    expect(panel.textContent).toContain("Data sources")
    expect(panel.textContent).toContain('$status = "read"')

    // Re-select a source, press Escape once to clear selection, twice to close inspector.
    const nextTarget = [
      ...host.querySelectorAll<HTMLElement>(
        ".sa-app-body [data-openui-source]"
      ),
    ].find((el) => el.textContent?.includes("Total books"))!
    await act(async () => {
      nextTarget.click()
    })
    expect(panel.textContent).toContain("Source:")
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }))
    })
    expect(panel.textContent).toContain("Data sources")
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }))
    })
    expect(onInspectSourcesChange).toHaveBeenCalledWith(false)

    const closeBtn = [...panel.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Close")
    )!
    await act(async () => closeBtn.click())
    expect(onInspectSourcesChange).toHaveBeenCalledWith(false)
  })
})

describe("useLiveRefresh", () => {
  function Probe(props: {
    tools: ToolProvider
    onRefresh: () => void
    settle: number
  }) {
    const [, set] = useState(0)
    const refresh = useCallback(() => {
      props.onRefresh()
      set((n) => n + 1)
    }, [props])
    useLiveRefresh(props.tools, refresh, props.settle)
    return null
  }

  it("refreshes at once after the program's own write", async () => {
    const tools = createToolProvider(client)
    const onRefresh = vi.fn()
    await act(async () =>
      root.render(<Probe tools={tools} onRefresh={onRefresh} settle={60_000} />)
    )
    await act(async () => {
      await tools.list_records({ kind: BOOK })
      await tools.update_record({
        kind: BOOK,
        id: "b1",
        properties: { pages: 300 },
      })
      await until(() => onRefresh.mock.calls.length > 0, 1000, "a refresh")
    })
    expect(onRefresh).toHaveBeenCalledTimes(1)
  })

  it("follows only the kinds read, and refreshes on a change to one", async () => {
    fake.seed(KIND_KIND, "~/scratch/other", {
      properties: { name: { type: "string" } },
    })
    const tools = createToolProvider(client)
    const onRefresh = vi.fn()
    await act(async () =>
      root.render(<Probe tools={tools} onRefresh={onRefresh} settle={0} />)
    )
    expect(fake.openWatches).toBe(0)
    await act(async () => {
      await tools.list_records({ kind: BOOK })
      await until(() => fake.openWatches === 1, 1000, "the feed")
    })
    await act(async () => {
      fake.change("~/scratch/other", "o1", { name: "x" })
      await new Promise((r) => setTimeout(r, 50))
    })
    expect(onRefresh).not.toHaveBeenCalled()
    await act(async () => {
      fake.change(BOOK, "b1", { pages: 1 })
      await until(() => onRefresh.mock.calls.length > 0, 1000, "a refresh")
    })
  })

  it("never refreshes a provider it did not make", async () => {
    const onRefresh = vi.fn()
    const tools: ToolProvider = { list_records: async () => ({ rows: [] }) }
    await act(async () =>
      root.render(<Probe tools={tools} onRefresh={onRefresh} settle={0} />)
    )
    expect(fake.requests).toEqual([])
  })
})

describe("actions", () => {
  const event = (type: string, params: Record<string, unknown> = {}) =>
    ({ type, params, humanFriendlyMessage: "" }) as ActionEvent

  it("opens an http or https address in a new tab with no opener, and nothing else", () => {
    const open = vi.fn()
    vi.stubGlobal("open", open)
    const onAction = vi.fn()
    handleAction(event("open_url", { url: "https://example.com/a" }), onAction)
    expect(open).toHaveBeenCalledWith(
      "https://example.com/a",
      "_blank",
      "noopener,noreferrer"
    )
    for (const url of [
      "javascript:alert(1)",
      "data:text/html,x",
      "/#/settings",
      "mailto:a@example.com",
      42,
    ])
      handleAction(event("open_url", { url }), onAction)
    expect(open).toHaveBeenCalledTimes(1)
    expect(onAction).not.toHaveBeenCalled()
    expect(isOpenableUrl("http://localhost:8131/x")).toBe(true)
  })

  it("passes every other event to onAction", () => {
    const onAction = vi.fn<(e: ActionEvent) => void>()
    const talk = event("continue_conversation", { context: 1 })
    handleAction(talk, onAction)
    handleAction(event("Custom"), onAction)
    expect(onAction.mock.calls.map((c) => c[0].type)).toEqual([
      "continue_conversation",
      "Custom",
    ])
    expect(() => handleAction(talk)).not.toThrow()
  })
})
