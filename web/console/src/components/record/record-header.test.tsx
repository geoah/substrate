// @vitest-environment jsdom
/** The record head: the meta line states the default holder once, the ⋯ menu
 * copies the link, duplicates, names every holder and (technical) opens the
 * YAML, with Delete apart under a separator, and the title is edited from
 * the keyboard with focus back on it after. */

import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { actorLink, seedActors } from "@/lib/actors.test-fixtures"

const nav = vi.hoisted(() => ({ to: [] as unknown[] }))

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    children,
  }: {
    to?: string
    params?: Record<string, string>
    children?: ReactNode
  }) => {
    let href = to ?? "#"
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        href = href.replace(`$${k}`, v)
      }
    }
    return <a href={href}>{children}</a>
  },
  useNavigate: () => (to: unknown) => nav.to.push(to),
}))

const wire = vi.hoisted(() => ({
  writes: [] as { method: string; path: string; body: unknown }[],
}))

vi.mock("@/lib/api/http", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api/http")>()
  return {
    ...actual,
    request: vi.fn((method: string, path: string, body?: unknown) => {
      if (method !== "GET") {
        wire.writes.push({ method, path, body })
        return Promise.resolve({ id: "copy1", kind: TASK, properties: {} })
      }
      return Promise.resolve({ records: [], head: 1, generation: "g" })
    }),
  }
})

import { RecordHeader } from "./record-header"
import {
  ConsolePreferencesContext,
  type ConsolePreferencesContextValue,
} from "@/hooks/use-console-preferences"
import type { ChangeRow, KindInfo, SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"

beforeEach(() => seedActors())

const TASK = "ada.example.com/tasks/task"

const task: KindInfo = {
  identity: TASK,
  name: "task",
  authority: "ada.example.com",
  package: "tasks",
  version: 1,
  source: "installed",
  description: "",
  definition: {
    displayTemplate: "{name}",
    properties: {
      name: { type: "string" },
      location: { type: "string" },
    },
  },
}

const rec = (over: Partial<SubstrateRecord> = {}): SubstrateRecord => ({
  id: "t1",
  kind: TASK,
  properties: { name: "Plan", title: "Plan", location: "Lisbon" },
  labels: {},
  version: 3,
  createdAt: "2026-09-01T00:00:00Z",
  updatedAt: "2026-09-01T00:00:00Z",
  marks: {
    name: { pinned: true, setBy: actorLink("act-person") },
    location: { pinned: true, setBy: actorLink("act-person") },
  },
  ...over,
})

function preferences(
  technicalDetails: boolean
): ConsolePreferencesContextValue {
  return {
    preferences: {
      collapsed: [],
      favorites: [],
      sidebarOpen: true,
      ...DEFAULT_SETTINGS,
      technicalDetails,
    },
    busy: false,
    change: () => {},
    set: () => {},
  }
}

function renderHeader(
  r: SubstrateRecord,
  opts: {
    technical?: boolean
    onSource?: (on: boolean) => void
    kind?: KindInfo
    rows?: ChangeRow[]
  } = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const header = (at: SubstrateRecord) => (
    <ConsolePreferencesContext.Provider
      value={preferences(opts.technical ?? false)}
    >
      <QueryClientProvider client={client}>
        <RecordHeader
          record={at}
          kind={opts.kind ?? task}
          rows={opts.rows ?? []}
          source={false}
          onSource={opts.onSource ?? (() => {})}
          holders={false}
          onHolders={() => {}}
        />
      </QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
  const view = render(header(r))
  return {
    ...view,
    refresh: (at: SubstrateRecord) => view.rerender(header(at)),
  }
}

beforeEach(() => {
  wire.writes = []
  nav.to = []
})
afterEach(cleanup)

describe("RecordHeader layout and meta line", () => {
  it("places the icon, title, and menu on one horizontal row without Ask about this or Every value is yours", () => {
    const { container } = renderHeader(rec())
    const header = container.querySelector('[data-slot="page-header"]')!
    const topRow = header.firstElementChild!
    expect(topRow.querySelector('[data-slot="kind-glyph"]')).not.toBeNull()
    expect(topRow.contains(screen.getByRole("heading", { level: 1 }))).toBe(
      true
    )
    expect(topRow.contains(screen.getByRole("button", { name: "More" }))).toBe(
      true
    )
    expect(screen.queryByText(/Ask about this/)).toBeNull()
    expect(screen.queryByText("Every value is yours")).toBeNull()
  })

  it("renders non-you actors as clickable pills to their tool or agent page while keeping you plain", () => {
    const r = rec({
      createdAt: "2026-09-01T00:00:00Z",
      updatedAt: "2026-09-02T00:00:00Z",
    })
    renderHeader(r, {
      rows: [
        {
          seq: 2,
          ts: "2026-09-02T00:00:00Z",
          actor: "act-fn-people-promotecontact",
          op: "patch",
          recordId: r.id,
          kind: r.kind,
        },
        {
          seq: 1,
          ts: "2026-09-01T00:00:00Z",
          actor: "act-person",
          op: "put",
          recordId: r.id,
          kind: r.kind,
          payload: { created: true },
        },
      ],
    })
    const fnLink = screen.getByRole("link", { name: "promotecontact" })
    expect(fnLink.getAttribute("href")).toBe(
      "/tools/example.com/people/promotecontact"
    )
    expect(screen.queryByRole("link", { name: "you" })).toBeNull()
    expect(screen.getByText("you")).toBeTruthy()
  })

  it("links agent actors directly to their agent page", () => {
    const r = rec({
      createdAt: "2026-09-01T00:00:00Z",
      updatedAt: "2026-09-02T00:00:00Z",
    })
    renderHeader(r, {
      rows: [
        {
          seq: 2,
          ts: "2026-09-02T00:00:00Z",
          actor: "act-agent-llm-helper",
          op: "patch",
          recordId: r.id,
          kind: r.kind,
        },
        {
          seq: 1,
          ts: "2026-09-01T00:00:00Z",
          actor: "act-person",
          op: "put",
          recordId: r.id,
          kind: r.kind,
          payload: { created: true },
        },
      ],
    })
    const agentLink = screen.getByRole("link", { name: "Helper" })
    expect(agentLink.getAttribute("href")).toBe(
      "/agents/ada.example.com/llm/helper"
    )
  })
})

describe("RecordHeader menu", () => {
  const open = () =>
    fireEvent.click(screen.getByRole("button", { name: "More" }))

  it("offers link, reference, duplicate, holders, YAML, and a separate Delete unconditionally", async () => {
    renderHeader(rec())
    expect(screen.queryByRole("button", { name: "View source" })).toBeNull()
    open()
    await screen.findByRole("menuitem", { name: "Copy link" })
    const items = [
      ...document.querySelectorAll("[role^=menuitem], [role=separator]"),
    ].map((el) => el.textContent?.trim() || "—")
    expect(items).toEqual([
      "Copy link",
      "Copy reference",
      "Duplicate",
      "Who holds each value",
      "—",
      "View YAML",
      "—",
      "Delete",
    ])
  })

  it("opens the YAML from the menu without needing a technical mode switch", async () => {
    const onSource = vi.fn()
    renderHeader(rec(), { technical: false, onSource })
    open()
    fireEvent.click(await screen.findByRole("menuitem", { name: "View YAML" }))
    expect(onSource).toHaveBeenCalledWith(true)
  })

  it("duplicates as one create and opens the copy", async () => {
    renderHeader(rec())
    open()
    fireEvent.click(await screen.findByRole("menuitem", { name: "Duplicate" }))
    await waitFor(() => expect(wire.writes).toHaveLength(1))
    expect(wire.writes[0]).toMatchObject({
      method: "POST",
      body: {
        kind: TASK,
        properties: { name: "Plan (copy)", location: "Lisbon" },
      },
    })
    await waitFor(() => expect(nav.to).toHaveLength(1))
    expect(nav.to[0]).toMatchObject({ params: { id: "copy1" } })
  })
})

describe("RecordHeader title", () => {
  it("truncates long titles onto a single line without text-balance and omits expand affordance on short titles", () => {
    renderHeader(
      rec({
        properties: {
          name: "A very long single line heading",
          title: "A very long single line heading",
        },
      })
    )
    const button = screen.getByRole("button", {
      name: /^A very long single line heading\s*, edit$/,
    })
    const h1 = screen.getByRole("heading", { level: 1 })
    expect(button.className).toContain("truncate")
    expect(h1.className).toContain("truncate")
    expect(h1.className).not.toContain("text-balance")
    expect(button.getAttribute("title")).toBe("A very long single line heading")
    expect(screen.queryByRole("button", { name: "Show full title" })).toBeNull()
  })

  it("clamps multi-line instruction titles to one line and expands/collapses on click", () => {
    const instructionKind: KindInfo = {
      identity: "substrate.reamde.dev/llm/instruction",
      name: "instruction",
      authority: "substrate.reamde.dev",
      package: "llm",
      version: 1,
      source: "installed",
      description: "",
      definition: {
        displayTemplate: "{text}",
        properties: { text: { type: "text" } },
      },
    }
    const longInstruction =
      "Always cite exact sources.\nCheck every calendar event before rescheduling meetings.\nKeep replies concise."
    renderHeader(
      rec({
        id: "inst1",
        kind: instructionKind.identity,
        properties: {
          text: longInstruction,
          title: longInstruction,
        },
      }),
      { kind: instructionKind }
    )
    const h1 = screen.getByRole("heading", { level: 1 })
    expect(h1.className).toContain("truncate")
    expect(h1.className).not.toContain("text-balance")
    expect(h1.textContent).toBe(
      "Always cite exact sources. Check every calendar event before rescheduling meetings. Keep replies concise."
    )
    const more = screen.getByRole("button", { name: "Show full title" })
    expect(more.getAttribute("aria-expanded")).toBe("false")
    fireEvent.click(more)
    const expandedHeading = screen.getByRole("heading", { level: 1 })
    expect(expandedHeading.className).toContain("whitespace-pre-wrap")
    expect(expandedHeading.textContent).toBe(longInstruction)
    const less = screen.getByRole("button", { name: "Collapse title" })
    expect(less.getAttribute("aria-expanded")).toBe("true")
    fireEvent.click(less)
    expect(screen.getByRole("heading", { level: 1 }).className).toContain(
      "truncate"
    )
  })

  it("is edited from the keyboard, and focus comes back to it", () => {
    renderHeader(rec())
    const title = screen.getByRole("button", { name: /^Plan\s*, edit$/ })
    expect(title.closest("h1")).not.toBeNull()
    fireEvent.click(title)
    const box = screen.getByRole("textbox", { name: "Name" })
    fireEvent.keyDown(box, { key: "Escape" })
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: /^Plan\s*, edit$/ })
    )
  })

  it("keeps the version it began from across a live refresh", async () => {
    const { refresh } = renderHeader(rec())
    fireEvent.click(screen.getByRole("button", { name: /^Plan\s*, edit$/ }))
    fireEvent.change(screen.getByRole("textbox", { name: "Name" }), {
      target: { value: "Plan B" },
    })
    refresh(rec({ version: 4 }))
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Name" }), {
      key: "Enter",
    })
    await waitFor(() => expect(wire.writes).toHaveLength(1))
    expect(wire.writes[0].body).toEqual({
      properties: { name: "Plan B" },
      ifVersion: 3,
    })
  })
})
