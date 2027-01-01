// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { parse } from "yaml"

import { ConsolePreferencesContext } from "@/hooks/use-console-preferences"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import type { SavedView } from "@/lib/saved-views"
import type { KindInfo } from "@/lib/api/types"
import { COLLECTION_VIEW_KIND, collectionViewId } from "@/lib/collection-views"
import { loadBrowsePrefs } from "@/lib/filters"
import { loadTablePrefs, saveTablePrefs } from "@/lib/table-prefs"
import { viewFields, viewPlan } from "./view-fields"
import { ViewRecipe, type ViewDraft } from "./view-recipe"

vi.mock("@tanstack/react-router", async (load) => ({
  ...(await load<typeof import("@tanstack/react-router")>()),
  Link: ({
    children,
    onClick,
  }: {
    children: ReactNode
    onClick: () => void
  }) => (
    <a role="link" onClick={onClick}>
      {children}
    </a>
  ),
}))

const kind: KindInfo = {
  identity: "~/trips/place",
  authority: "~",
  package: "trips",
  name: "place",
  description: "",
  version: 1,
  source: "installed",
  definition: {
    displayTemplate: "{name}",
    properties: {
      name: { type: "string" },
      city: { type: "string" },
      visited: { type: "bool" },
      code: { type: "secret" },
      tags: { type: "string", repeated: true },
    },
  },
}

const draft: ViewDraft = {
  collection: kind.identity,
  name: "By city",
  columns: ["name", "city"],
  sort: "city:asc",
}

function open(
  initial?: ViewDraft,
  options: {
    local?: KindInfo[]
    error?: boolean
    owner?: SavedView[]
    tab?: string
    tabError?: boolean
    save?: "lost" | "conflict" | "different" | "deleted" | "missing"
  } = {}
) {
  let saved:
    | { id: string; kind: string; properties: Record<string, unknown> }
    | undefined
  let previewParams: URLSearchParams | undefined
  const setGuard = vi.fn()
  const onApplied = vi.fn()
  const writes: unknown[] = []
  const api = vi.fn(async (url: string, init: RequestInit) => {
    if (init.method === "GET") {
      if (url.startsWith(`/api/v1/${COLLECTION_VIEW_KIND}/`)) {
        if (!saved || options.save === "missing")
          return Response.json({}, { status: 404 })
        return Response.json({
          ...saved,
          ...(options.save === "deleted" && {
            deletedAt: "2027-01-01T00:00:00Z",
          }),
          properties: {
            ...saved.properties,
            title: saved.properties.name,
            default: false,
            ...(options.save === "different" && { columns: ["city", "name"] }),
          },
        })
      }
      const params = new URL(url, "https://example.test").searchParams
      const filter = JSON.parse(params.get("filter")!)
      if (filter.kinds.includes(COLLECTION_VIEW_KIND)) {
        if (options.tabError) throw new Error("Couldn’t check existing views.")
        return Response.json({
          records: options.tab
            ? [{ id: "saved", properties: { name: options.tab } }]
            : [],
        })
      }
      previewParams = params
      return options.error
        ? Response.json(
            {
              error: {
                code: "validation",
                message: "This order is unavailable.",
              },
            },
            { status: 422 }
          )
        : Response.json({
            records: [
              {
                id: "a",
                properties: { title: "White Tower", city: "Thessaloniki" },
              },
            ],
          })
    }
    const body = JSON.parse(String(init.body))
    writes.push({ url, body })
    saved = {
      kind: COLLECTION_VIEW_KIND,
      id: url.split("/").at(-1)!,
      properties: body.properties,
    }
    if (options.save === "lost") throw new Error("Lost response")
    if (options.save)
      return Response.json(
        { error: { code: "conflict", message: "View already exists." } },
        { status: 409 }
      )
    return Response.json(saved)
  })
  vi.stubGlobal("fetch", api)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ConsolePreferencesContext.Provider
        value={{
          preferences: {
            ...DEFAULT_SETTINGS,
            collapsed: [],
            favorites: [],
            sidebarOpen: true,
            views: options.owner ?? [],
          },
          busy: false,
          set: vi.fn(),
          change: vi.fn(),
        }}
      >
        <ViewRecipe
          local={options.local ?? [kind]}
          initial={initial}
          setGuard={setGuard}
          onApplied={onApplied}
        />
      </ConsolePreferencesContext.Provider>
    </QueryClientProvider>
  )
  return { api, writes, setGuard, onApplied, preview: () => previewParams! }
}

function click(label: string) {
  fireEvent.click(screen.getByRole("button", { name: label }))
}

async function review() {
  await waitFor(() =>
    expect(
      screen
        .getByRole("button", { name: "Review changes" })
        .hasAttribute("disabled")
    ).toBe(false)
  )
  click("Review changes")
}

afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.unstubAllGlobals()
})

describe("saved view recipe", () => {
  it("limits suggestions to available columns, excludes secrets and refuses unsupported sorts", () => {
    const { columns, sorts } = viewFields(kind)
    expect(columns).toEqual(["name", "city", "tags", "visited", "updatedAt"])
    expect(
      viewFields({
        ...kind,
        definition: { ...kind.definition, displayTemplate: "{code}" },
      }).columns
    ).not.toContain("code")
    expect(sorts).not.toContain("tags:asc")
    expect(() =>
      viewPlan(kind, { ...draft, columns: ["code"] }, "one")
    ).toThrow(/columns/)
    expect(() => viewPlan(kind, { ...draft, sort: "tags:asc" }, "one")).toThrow(
      /sort order/
    )
    expect(() =>
      viewPlan(kind, { ...draft, collection: "~/plants/pot" }, "one")
    ).toThrow(/columns/)
    expect(() =>
      viewPlan(kind, { ...draft, filter: "code-yes" }, "one")
    ).toThrow(/filter/)
  })
  it("does not read views for a missing collection", () => {
    const { api } = open(draft, { local: [] })
    expect(screen.getByText("Create a collection")).toBeTruthy()
    expect(api).not.toHaveBeenCalled()
  })
  it("waits for a successful name check after an unavailable tab list", async () => {
    const options = { tabError: true }
    const { writes } = open(draft, options)
    await screen.findByText("Couldn’t check existing views.")
    click("Review changes")
    expect(screen.queryByText("Apply")).toBeNull()
    options.tabError = false
    click("Try again")
    await review()
    await screen.findByText("White Tower")
    expect(writes).toEqual([])
  })
  it("blocks the reserved tab in the Moss validator and the lesson", () => {
    expect(() => viewPlan(kind, { ...draft, name: " All " }, "one")).toThrow(
      /collection itself/
    )
    open()
    fireEvent.change(screen.getByLabelText("View name"), {
      target: { value: "ALL" },
    })
    expect(screen.getByRole("alert").textContent).toMatch(/collection itself/)
    expect(
      screen
        .getByRole("button", { name: "Review changes" })
        .hasAttribute("disabled")
    ).toBe(true)
  })
  it("blocks an existing collection tab when reviewing a Moss suggestion", async () => {
    const { writes } = open(draft, { tab: "BY CITY" })
    await screen.findByText(/already a view called/)
    click("Review changes")
    expect(screen.queryByText("Apply")).toBeNull()
    expect(writes).toEqual([])
  })
  it("checks personal tabs only in the selected collection", async () => {
    open(undefined, {
      owner: [
        { id: "1", collection: kind.identity, name: "Big cities" },
        { id: "2", collection: "~/elsewhere/place", name: "Other cities" },
      ],
    })
    fireEvent.change(screen.getByLabelText("View name"), {
      target: { value: "big cities " },
    })
    await screen.findByText(/already a view called/)
    fireEvent.change(screen.getByLabelText("View name"), {
      target: { value: "Other cities" },
    })
    await review()
    await screen.findByText("White Tower")
  })
  it.each(["lost", "conflict"] as const)(
    "accepts an exact read-back after %s without another write",
    async (save) => {
      const { writes, onApplied, setGuard } = open(
        { ...draft, filter: "visited-no" },
        { save }
      )
      await review()
      await screen.findByText("White Tower")
      click("Apply")
      await screen.findByRole("link", { name: "Open By city" })
      expect(onApplied).toHaveBeenCalledOnce()
      expect(setGuard.mock.calls).toEqual([["applying"], ["idle"]])
      expect(writes).toHaveLength(1)
    }
  )
  it.each(["different", "deleted", "missing"] as const)(
    "keeps a failed write visible when the stored view is %s",
    async (save) => {
      const { writes, onApplied, setGuard } = open(draft, { save })
      await review()
      await screen.findByText("White Tower")
      click("Apply")
      await screen.findByText("View already exists.")
      expect(onApplied).not.toHaveBeenCalled()
      expect(setGuard.mock.calls).toEqual([["applying"], ["idle"]])
      expect(writes).toHaveLength(1)
    }
  )
  it("shows live rows, saves exactly the reviewed YAML and selects the new tab only on Open", async () => {
    const { writes, preview, setGuard, onApplied } = open({
      ...draft,
      filter: "visited-no",
    })
    expect(screen.getByLabelText("Show records").textContent).toBe(
      "Visited is no"
    )
    await review()
    expect(await screen.findByText("Thessaloniki")).toBeTruthy()
    const params = preview()
    expect(JSON.parse(params.get("filter")!)).toEqual({
      kinds: [kind.identity],
      properties: { visited: { eq: false } },
    })
    expect(params.get("orderBy")).toBe(draft.sort)
    fireEvent.click(screen.getByRole("tab", { name: /YAML/ }))
    const doc = parse(
      (await screen.findByText(/kind: .*collectionview/)).textContent
    )
    expect(doc.kind).toBe(COLLECTION_VIEW_KIND)
    expect(doc.data.properties).toEqual({
      name: draft.name,
      sort: draft.sort,
      columns: draft.columns,
      where: { visited: { eq: false } },
      appliesTo: { ref: "substrate.reamde.dev/core/kind/~/trips/place" },
    })
    expect(doc.metadata.ifVersion).toBe(0)
    expect(writes).toEqual([])
    expect(onApplied).not.toHaveBeenCalled()
    click("Apply")
    const link = await screen.findByRole("link", { name: "Open By city" })
    expect(setGuard.mock.calls).toEqual([["applying"], ["idle"]])
    expect(onApplied).toHaveBeenCalledOnce()
    expect(writes).toEqual([
      {
        url: `/api/v1/${COLLECTION_VIEW_KIND}/${doc.metadata.id}`,
        body: { ifVersion: 0, properties: doc.data.properties },
      },
    ])
    expect(loadBrowsePrefs("~/trips", "place")).toBeNull()
    const key = "browse:" + kind.identity
    saveTablePrefs(key, { sizing: { title: 205 } })
    fireEvent.click(link)
    expect(loadBrowsePrefs("~/trips", "place")).toEqual({
      sort: draft.sort,
      view: collectionViewId(doc.metadata.id),
      filter: ["visited~eq~false"],
    })
    expect(loadTablePrefs(key)).toEqual({
      sizing: { title: 205 },
      order: ["prop:city"],
      hidden: expect.arrayContaining([
        "prop:visited",
        "prop:tags",
        "updatedAt",
      ]),
    })
  })
  it("lets the owner remove a suggested filter before review", async () => {
    const { preview } = open({ ...draft, filter: "city-yes" })
    fireEvent.click(screen.getByLabelText("Show records"))
    fireEvent.click(await screen.findByRole("option", { name: "All records" }))
    await review()
    expect(await screen.findByText("White Tower")).toBeTruthy()
    const params = preview()
    expect(JSON.parse(params.get("filter")!)).toEqual({
      kinds: [kind.identity],
    })
  })
  it("lets people choose columns and edit a preview without writing", async () => {
    const { writes } = open()
    fireEvent.change(screen.getByLabelText("View name"), {
      target: { value: "New places" },
    })
    fireEvent.click(screen.getByLabelText("City"))
    await review()
    expect(await screen.findByText("White Tower")).toBeTruthy()
    expect(screen.queryByText("Thessaloniki")).toBeNull()
    click("Edit view")
    expect(screen.getByDisplayValue("New places")).toBeTruthy()
    expect(writes).toEqual([])
  })
  it("blocks a write when the preview query fails", async () => {
    const { writes } = open(draft, { error: true })
    await review()
    expect(await screen.findByText("This order is unavailable.")).toBeTruthy()
    click("Apply")
    expect(writes).toEqual([])
  })
})
