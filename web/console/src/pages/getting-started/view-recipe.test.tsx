// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { parse } from "yaml"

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

function open(initial?: ViewDraft, error = false) {
  const setGuard = vi.fn()
  const onApplied = vi.fn()
  const writes: unknown[] = []
  const api = vi.fn(async (url: string, init: RequestInit) => {
    if (init.method === "GET")
      return error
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
    const body = JSON.parse(String(init.body))
    writes.push({ url, body })
    return Response.json({
      kind: COLLECTION_VIEW_KIND,
      id: url.split("/").at(-1),
      properties: body.properties,
    })
  })
  vi.stubGlobal("fetch", api)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ViewRecipe
        local={[kind]}
        initial={initial}
        setGuard={setGuard}
        onApplied={onApplied}
      />
    </QueryClientProvider>
  )
  return { api, writes, setGuard, onApplied }
}

function click(label: string) {
  fireEvent.click(screen.getByRole("button", { name: label }))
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
  it("shows live rows, saves exactly the reviewed YAML and selects the new tab only on Open", async () => {
    const { writes, api, setGuard, onApplied } = open({
      ...draft,
      filter: "visited-no",
    })
    expect(screen.getByLabelText("Show records").textContent).toBe(
      "Visited is no"
    )
    click("Review changes")
    expect(await screen.findByText("Thessaloniki")).toBeTruthy()
    const params = new URL(api.mock.calls[0][0], "http://localhost")
      .searchParams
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
    const { api } = open({ ...draft, filter: "city-yes" })
    fireEvent.click(screen.getByLabelText("Show records"))
    fireEvent.click(await screen.findByRole("option", { name: "All records" }))
    click("Review changes")
    expect(await screen.findByText("White Tower")).toBeTruthy()
    const params = new URL(api.mock.calls[0][0], "http://localhost")
      .searchParams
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
    click("Review changes")
    expect(await screen.findByText("White Tower")).toBeTruthy()
    expect(screen.queryByText("Thessaloniki")).toBeNull()
    click("Edit view")
    expect(screen.getByDisplayValue("New places")).toBeTruthy()
    expect(writes).toEqual([])
  })
  it("blocks a write when the preview query fails", async () => {
    const { writes } = open(draft, true)
    click("Review changes")
    expect(await screen.findByText("This order is unavailable.")).toBeTruthy()
    click("Apply")
    expect(writes).toEqual([])
  })
})
