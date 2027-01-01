// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { clearSession, saveSession } from "@/lib/api/session"
import { router } from "@/router"

import { collectionPlan, recipes, type Plan } from "./recipes"

vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))
vi.mock("./use-assistant-status", () => ({
  useAssistantStatus: () => ({ ready: false }),
}))
vi.mock("./build", () => ({
  Build: ({ addRecord }: { addRecord: (plan: Plan) => void }) => (
    <button onClick={() => addRecord(draft)}>Add a record</button>
  ),
}))

const draft = collectionPlan({
  package: "library",
  name: "book",
  description: "Books to read.",
  fields: [{ name: "name", type: "string", example: "Northanger Abbey" }],
})
function starter(id: string) {
  const recipe = recipes.find((r) => r.id === id)
  if (recipe?.action !== "collection" && recipe?.action !== "link")
    throw new Error("Expected a collection recipe")
  return collectionPlan(
    recipe,
    recipe.action === "link" ? recipe.reference : undefined
  )
}
const places = starter("places")
const plants = starter("plants")

function open(plans: Plan[], path = "/getting-started?step=record") {
  const kinds: Array<{ id?: string; properties: Record<string, unknown> }> =
    plans.map((plan) => ({
      id: plan.resultKind,
      properties: {
        ...plan.declarations[1].data,
        source: "installed",
        version: 1,
      },
    }))
  const writes: unknown[] = []
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    if (init.method === "GET") {
      const registry =
        new URL(url, "https://example.test").searchParams.get("first") === "500"
      return Response.json({ records: registry ? kinds : [] })
    }
    const body = JSON.parse(String(init.body))
    writes.push({ url, method: init.method, body })
    return Response.json({ id: "new", ...body })
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const app = createRouter({
    routeTree: router.routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  const { unmount } = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={app} />
    </QueryClientProvider>
  )
  return { app, kinds, writes, unmount }
}

beforeEach(async () => {
  await saveSession("session", "ada.example.com", "token-1")
  Element.prototype.scrollIntoView = vi.fn()
})
afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

it("pins a known starter from Home, restores a different choice after refresh and only creates on request", async () => {
  const home = open([draft, plants, places])
  await screen.findByText("White Tower")
  await waitFor(() =>
    expect(home.app.state.location.search).toMatchObject({
      kind: places.resultKind,
    })
  )
  fireEvent.click(screen.getByLabelText("Your collection"))
  fireEvent.click(await screen.findByRole("option", { name: /Plants/ }))
  await screen.findByText("Basil")
  expect(home.app.state.location.search).toMatchObject({
    kind: plants.resultKind,
  })
  expect(home.writes).toEqual([])
  const path = home.app.state.location.href
  home.unmount()
  const { writes } = open([places, plants], path)
  await screen.findByText("Basil")
  fireEvent.click(screen.getByRole("button", { name: "Save example" }))
  await screen.findByText(/Example saved/)
  expect(writes).toEqual([
    {
      url: "/api/v1/records",
      method: "POST",
      body: {
        kind: plants.resultKind,
        properties: { name: "Basil", room: "Kitchen", waterEveryDays: 3 },
      },
    },
  ])
})

it("does not silently substitute a different kind when the linked collection disappears", async () => {
  const { writes } = open(
    [places],
    "/getting-started?step=record&kind=~/library/book"
  )
  await screen.findByText(/That collection is unavailable/)
  expect(screen.queryByText("Save example")).toBeNull()
  expect(screen.queryByText("Add your own record")).toBeNull()
  fireEvent.click(screen.getByLabelText("Your collection"))
  fireEvent.click(await screen.findByRole("option", { name: /Places/ }))
  await screen.findByText("White Tower")
  expect(writes).toEqual([])
})

it("retries Save example with the same key if the server's reply was lost", async () => {
  open([places])
  await screen.findByText("White Tower")
  const send = globalThis.fetch
  const keys: (string | null)[] = []
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const result = await send(url, init)
    if (init.method === "POST") {
      keys.push(new Headers(init.headers).get("Idempotency-Key"))
      if (keys.length === 1) throw new Error("Reply lost")
    }
    return result
  })
  const save = screen.getByRole("button", { name: "Save example" })
  fireEvent.click(save)
  await screen.findByText("Reply lost")
  fireEvent.click(save)
  await screen.findByText(/Example saved/)
  expect(keys[0]).toBeTruthy()
  expect(keys).toEqual([keys[0], keys[0]])
})

it("does not offer an example after the kind acquires a new required field", async () => {
  const { kinds } = open([places])
  kinds[0].properties.properties = {
    ...(places.declarations[1].data.properties as object),
    country: { type: "string", required: true },
  }
  await screen.findByText("Add your own record")
  expect(screen.queryByText("Save example")).toBeNull()
})

it("rechecks the declaration before writing to a previously matching collection", async () => {
  const { kinds, writes } = open([places])
  await screen.findByText("White Tower")
  kinds[0].properties.ids = { type: "named" }
  fireEvent.click(screen.getByRole("button", { name: "Save example" }))
  await screen.findByText(/This collection has changed/)
  expect(writes).toEqual([])
})

it("keeps the chosen kind in the URL and a custom Moss example only in memory", async () => {
  const home = open([plants, draft], "/getting-started?step=collection")
  fireEvent.click(await screen.findByText("Add a record"))
  await screen.findByText("Northanger Abbey")
  expect(home.app.state.location.search).toEqual({
    step: "record",
    kind: draft.resultKind,
  })
  const path = home.app.state.location.href
  home.unmount()
  open([plants, draft], path)
  await screen.findByText("Open Books")
  expect(screen.queryByText("Save example")).toBeNull()
  expect(screen.queryByText("Northanger Abbey")).toBeNull()
})

it("explains a reference without offering to save an incomplete record", async () => {
  open([starter("visits")])
  await screen.findByText(/link the two records/)
  expect(screen.queryByText("Save example")).toBeNull()
})
