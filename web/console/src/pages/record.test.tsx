// @vitest-environment jsdom
/** The record page with and without record views: a view draws above the
 * property sheet, the properties it folds leave the sheet under one line
 * naming the view (or "the view above" where the view has no name), and a
 * kind with no view gets the generic sheet, nothing folded. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import type { ReactNode } from "react"
import { afterEach, expect, it, vi } from "vitest"

import { ConsolePreferencesContext } from "@/hooks/use-console-preferences"
import type { KindInfo, RecordFilter, SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import { RECORD_VIEW_KIND } from "@/lib/record-view"

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    children,
    to,
    params,
    search: _search,
    ...rest
  }: {
    children?: ReactNode
    to?: string
    params?: Record<string, string>
    search?: unknown
    [k: string]: unknown
  }) => {
    void _search
    let href = to ?? "#"
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        href = href.replace(`$${k}`, encodeURIComponent(v))
      }
    }
    return (
      <a href={href} {...rest}>
        {children}
      </a>
    )
  },
  useNavigate: () => () => undefined,
}))
vi.mock("@/router", () => ({ recordRoute: { useParams: () => ({}) } }))
vi.mock("@/hooks/use-live-invalidation", () => ({
  useLiveInvalidation: () => undefined,
}))

import { RecordDocument } from "./record"
import { actorLink } from "@/lib/actors.test-fixtures"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const AUTHORITY = "ada.example.com"

const SESSION: KindInfo = {
  identity: `${AUTHORITY}/fitness/session`,
  name: "session",
  authority: AUTHORITY,
  package: "fitness",
  version: 1,
  source: "installed",
  description: "",
  definition: {
    authority: AUTHORITY,
    package: "fitness",
    names: { singular: "session" },
    properties: {
      sport: { type: "string", description: "the sport" },
      origin: { type: "reference", kind: "any" },
      origins: { type: "reference", kind: "any", repeated: true },
      coach: { type: "string", description: "who coached it" },
    },
  },
}

const RUN: SubstrateRecord = {
  id: "run-1",
  kind: SESSION.identity,
  properties: { sport: "running", coach: "Mia" },
  labels: {},
  version: 1,
  createdAt: "2026-10-11T07:00:00Z",
  updatedAt: "2026-10-11T07:00:00Z",
}

function view(properties: Record<string, unknown>): SubstrateRecord {
  return {
    ...RUN,
    id: "fitness/session",
    kind: RECORD_VIEW_KIND,
    properties: {
      appliesTo: { ref: `substrate.reamde.dev/core/kind/${SESSION.identity}` },
      fold: ["sport"],
      sections: [
        {
          properties: {
            label: "At a glance",
            list: [{ property: "sport", label: "Sport" }],
          },
        },
      ],
      ...properties,
    },
  }
}

function mount(
  views: SubstrateRecord[],
  record: SubstrateRecord = RUN,
  technical = false,
  opts: {
    kinds?: KindInfo[]
    extraRecords?: Record<string, SubstrateRecord[]>
    referencing?: {
      records: SubstrateRecord[]
      matches: Record<string, Array<{ property: string }>>
    }
  } = {}
) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input), "http://test")
      const filter = JSON.parse(
        url.searchParams.get("filter") ?? "{}"
      ) as RecordFilter
      if (filter.referencing && opts.referencing) {
        return new Response(
          JSON.stringify({
            records: opts.referencing.records,
            matches: opts.referencing.matches,
            head: 1,
            generation: "g",
          }),
          { status: 200 }
        )
      }
      if (filter.kinds?.includes(RECORD_VIEW_KIND)) {
        return new Response(
          JSON.stringify({
            records: views,
            changes: [],
            head: 1,
            generation: "g",
          }),
          { status: 200 }
        )
      }
      const extra = filter.kinds?.flatMap((k) => opts.extraRecords?.[k] ?? [])
      return new Response(
        JSON.stringify({
          records: extra ?? [],
          changes: [],
          head: 1,
          generation: "g",
        }),
        { status: 200 }
      )
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const allKinds = opts.kinds ?? [SESSION]
  return render(
    <ConsolePreferencesContext.Provider
      value={{
        preferences: {
          collapsed: [],
          favorites: [],
          sidebarOpen: true,
          ...DEFAULT_SETTINGS,
          technicalDetails: technical,
        },
        busy: false,
        change: () => {},
        set: () => {},
      }}
    >
      <QueryClientProvider client={client}>
        <RecordDocument
          record={record}
          kind={allKinds.find((k) => k.identity === record.kind)}
          kinds={allKinds}
        />
      </QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
}

/** The sheet's rows, by property name. */
function sheetRows(): string[] {
  return [
    ...document.querySelectorAll("[data-slot=property-sheet] [data-property]"),
  ].map((r) => r.getAttribute("data-property")!)
}

it("folds what a view shows out of the sheet, under the view's name", async () => {
  mount([view({ name: "This session" })])
  const section = await screen.findByRole("region", { name: "This session" })
  // A Properties section head separates the view from the sheet below.
  const heading = screen.getByRole("heading", { name: "Properties" })
  // The view draws above the sheet.
  const sheet = document.querySelector("[data-slot=property-sheet]")!
  expect(
    section.compareDocumentPosition(heading) & Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  expect(
    heading.compareDocumentPosition(sheet) & Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  await waitFor(() => expect(sheetRows()).toEqual(["coach"]))
  expect(sheet.textContent).toContain("1 shown under This session")
})

it("names an unnamed view's fold as the view above", async () => {
  mount([view({})])
  await screen.findByRole("region", { name: "Session view" })
  await waitFor(() => expect(sheetRows()).toEqual(["coach"]))
  expect(
    document.querySelector("[data-slot=property-sheet]")!.textContent
  ).toContain("1 shown under the view above")
})

it("keeps what a view collapses closed, and a view of nothing else draws no section", async () => {
  mount([view({ name: "Raw", fold: [], sections: [], collapsed: ["coach"] })])
  await waitFor(() => expect(sheetRows()).toEqual(["sport"]))
  expect(screen.queryByRole("region", { name: "Raw" })).toBe(null)
  expect(screen.queryByRole("heading", { name: "Properties" })).toBe(null)
  const sheet = document.querySelector("[data-slot=property-sheet]")!
  expect(sheet.textContent).toContain("1 more")
  expect(sheet.textContent).not.toContain("shown under")
})

it("draws the generic sheet, nothing folded, for a kind with no view", async () => {
  mount([])
  await waitFor(() => expect(sheetRows().sort()).toEqual(["coach", "sport"]))
  expect(screen.queryByRole("region")).toBe(null)
  expect(screen.queryByRole("heading", { name: "Properties" })).toBe(null)
  expect(
    document.querySelector("[data-slot=property-sheet]")!.textContent
  ).not.toContain("shown under")
})

it("folds incoming via groups already shown by a view's table in Connected to", async () => {
  const LAP: KindInfo = {
    identity: `${AUTHORITY}/fitness/lap`,
    name: "lap",
    authority: AUTHORITY,
    package: "fitness",
    version: 1,
    source: "installed",
    description: "",
    definition: {
      authority: AUTHORITY,
      package: "fitness",
      names: { singular: "lap" },
      properties: {
        name: { type: "string" },
        session: {
          type: "reference",
          kind: SESSION.identity,
          displayName: "Session",
        },
      },
      displayTemplate: "{name}",
    },
  }
  const lap1: SubstrateRecord = {
    id: "l1",
    kind: LAP.identity,
    properties: {
      name: "Lap 1",
      title: "Lap 1",
      session: { ref: `${SESSION.identity}/run-1` },
    },
    labels: {},
    version: 1,
    createdAt: "",
    updatedAt: "",
  }
  mount(
    [
      view({
        name: "Session overview",
        fold: [],
        sections: [
          {
            table: {
              label: "Laps",
              kind: { ref: `substrate.reamde.dev/core/kind/${LAP.identity}` },
              via: "session",
              columns: ["name"],
            },
          },
        ],
      }),
    ],
    RUN,
    false,
    {
      kinds: [SESSION, LAP],
      extraRecords: { [LAP.identity]: [lap1] },
      referencing: {
        records: [lap1],
        matches: { [`${LAP.identity}/l1`]: [{ property: "session" }] },
      },
    }
  )
  await screen.findByRole("heading", { name: "Properties" })
  fireEvent.click(screen.getByRole("tab", { name: "Advanced" }))
  const fold = await waitFor(() => {
    const el = document.querySelector<HTMLButtonElement>(
      "[data-slot=connected-elsewhere]"
    )
    expect(el).not.toBeNull()
    return el!
  })
  expect(fold.textContent).toContain("1 shown under Session overview")
  expect(fold.textContent).toContain("Laps")
  const connected = document.querySelector<HTMLElement>(
    "[data-slot=connected]"
  )!
  expect(within(connected).queryByRole("link", { name: /Lap 1/ })).toBeNull()
  fireEvent.click(fold)
  expect(within(connected).getByRole("link", { name: /Lap 1/ })).toBeTruthy()
})

it("keeps a local record with an origin enum editable on the sheet and in YAML", async () => {
  const kind = {
    ...SESSION,
    authority: "~",
    identity: "~/fitness/session",
    definition: {
      ...SESSION.definition,
      authority: "~",
      properties: {
        origin: { type: "enum", values: ["meeting", "manual"] },
      },
    },
  }
  const record = {
    ...RUN,
    kind: kind.identity,
    properties: { origin: "meeting" },
  }
  mount([], record, false, { kinds: [kind] })
  expect(document.querySelector("[data-slot=adapter-output]")).toBeNull()
  expect(
    document.querySelector("[data-property=origin] [id$=-edit]")
  ).not.toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "More" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: "View YAML" }))
  expect(await screen.findByText("Edit YAML")).toBeTruthy()
})

it("shows who wrote an adapter's output and offers no edit, only how to correct it", async () => {
  const sync = "function:ada.example.com:fitnessimport:importer"
  const imported: SubstrateRecord = {
    ...RUN,
    properties: {
      ...RUN.properties,
      origin: { ref: "vendor.example.com/mirror/session/abc" },
    },
    marks: {
      sport: { setBy: actorLink(sync) },
      coach: { setBy: actorLink(sync) },
    },
  }
  mount([], imported)
  const notice = await waitFor(() => {
    const n = document.querySelector("[data-slot=adapter-output]")
    expect(n).not.toBe(null)
    return n!
  })
  expect(notice.textContent).toContain("Written by")
  expect(notice.textContent).toContain("abc")
  expect(notice.textContent).toContain("To correct it, write your own session")
  expect(notice.textContent).toContain("New session")
  // The sheet offers no edit.
  expect(
    document.querySelectorAll("[data-slot=property-sheet] [id$=-edit]")
  ).toHaveLength(0)

  // The same record written by its owner, with no origin, is editable.
  cleanup()
  mount([])
  await waitFor(() =>
    expect(
      document.querySelectorAll("[data-slot=property-sheet] [id$=-edit]").length
    ).toBeGreaterThan(0)
  )
  expect(document.querySelector("[data-slot=adapter-output]")).toBe(null)
})

const IMPORTER = "function:ada.example.com:fitnessimport:importer"

/** RUN as an adapter wrote it, naming its provider record the way the kind
 * does: `origin`, or a packed period's `origins`. */
function adapterRun(provenance: Record<string, unknown>): SubstrateRecord {
  return {
    ...RUN,
    properties: { ...RUN.properties, ...provenance },
    marks: {
      sport: { setBy: actorLink(IMPORTER) },
      coach: { setBy: actorLink(IMPORTER) },
    },
  }
}

// A packed period names its provider records in `origins`; only `origin`
// was read, so a packed adapter output was offered every edit.
it("reads a packed period's origins as an adapter's output", async () => {
  mount(
    [],
    adapterRun({ origins: [{ ref: "vendor.example.com/mirror/day/d1" }] })
  )
  const notice = await waitFor(() => {
    const n = document.querySelector("[data-slot=adapter-output]")
    expect(n).not.toBe(null)
    return n!
  })
  expect(notice.textContent).toContain("d1")
  expect(
    document.querySelectorAll("[data-slot=property-sheet] [id$=-edit]")
  ).toHaveLength(0)
})

// YAML source opens from the ⋯ menu unconditionally, offering Edit YAML only
// for records the owner controls (never an adapter's output).
it("opens YAML source from More menu and offers no YAML edit of an adapter's output", async () => {
  mount(
    [],
    adapterRun({ origin: { ref: "vendor.example.com/mirror/session/abc" } })
  )
  fireEvent.click(await screen.findByRole("button", { name: "More" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: "View YAML" }))
  await waitFor(() =>
    expect(document.querySelector("[data-slot=record-source]")).not.toBe(null)
  )
  expect(screen.queryByText("Edit YAML")).toBe(null)
  fireEvent.click(screen.getByRole("button", { name: "Back to record" }))
  await waitFor(() =>
    expect(document.querySelector("[data-slot=record-source]")).toBe(null)
  )

  // The owner's own record keeps Edit YAML.
  cleanup()
  mount([], RUN)
  fireEvent.click(await screen.findByRole("button", { name: "More" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: "View YAML" }))
  expect(await screen.findByText("Edit YAML")).toBeTruthy()
})

it("moves Connected to, Sources, History, and Record details into the Advanced tab", async () => {
  mount([])
  expect(await screen.findByRole("tab", { name: "Overview" })).toBeTruthy()
  expect(
    screen.getByRole("tab", { name: "Overview" }).getAttribute("aria-selected")
  ).toBe("true")
  expect(screen.queryByText("Connected to")).toBeNull()
  expect(screen.queryByText("Where it comes from")).toBeNull()
  expect(screen.queryByText("History")).toBeNull()
  expect(screen.queryByText("Record details")).toBeNull()

  fireEvent.click(screen.getByRole("tab", { name: "Advanced" }))
  expect(
    screen.getByRole("tab", { name: "Advanced" }).getAttribute("aria-selected")
  ).toBe("true")
  expect(await screen.findByText("Connected to")).toBeTruthy()
  expect(screen.getByText("Where it comes from")).toBeTruthy()
  expect(screen.getByText("History")).toBeTruthy()
  expect(screen.getByText("Record details")).toBeTruthy()
})
