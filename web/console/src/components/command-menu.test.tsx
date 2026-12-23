// @vitest-environment jsdom
/** ⌘K resolves table destinations locally, ahead of record hits. */

import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import type { KindInfo } from "@/lib/api/types"
import { ConsolePreferencesProvider } from "./console-preferences"
import { CommandMenu } from "./command-menu"

function kind(identity: string): KindInfo {
  const [authority, pkg, name] = identity.split("/")
  return {
    identity,
    name,
    authority,
    package: pkg,
    version: 1,
    source: "installed",
    description: "",
    definition: { properties: {} },
  }
}

const KINDS = [
  kind("ada.example.com/tasks/task"),
  kind("~/books/author"),
  kind("~/books/book"),
  kind("~/bookmarks/bookmark"),
  {
    ...kind("~/library/volume"),
    label: { singular: "Tome", plural: "Volumes" },
    definition: { purpose: "supporting" },
  },
  kind("substrate.reamde.dev/llm/provider"),
  kind("substrate.reamde.dev/health/workout"),
  kind("providers.substrate.reamde.dev/google/drivefile"),
]

let kinds: KindInfo[]
const searches: string[] = []
const filters: (string | null)[] = []

beforeEach(() => {
  localStorage.clear()
  kinds = KINDS
  searches.length = 0
  filters.length = 0
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const url = new URL(String(input), "http://localhost")
      const q = url.searchParams.get("q")
      if (q) {
        searches.push(q)
        filters.push(url.searchParams.get("filter"))
        return Response.json({
          records: [
            {
              id: "t1",
              kind: "ada.example.com/tasks/task",
              version: 1,
              properties: {
                name: "Prepare travel for Lisbon",
                title: "Prepare travel for Lisbon",
              },
            },
          ],
          scores: {},
          pending: 0,
        })
      }
      // the kind registry, in its flat shape
      return Response.json({ records: kinds })
    })
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function renderMenu(onOpenChange: (open: boolean) => void = () => {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const rootRoute = createRootRoute({
    component: () => (
      <QueryClientProvider client={client}>
        <ConsolePreferencesProvider everyday sidebar={false}>
          <CommandMenu open onOpenChange={onOpenChange} />
        </ConsolePreferencesProvider>
      </QueryClientProvider>
    ),
  })
  const routeTree = rootRoute.addChildren(
    [
      "/data",
      "/agents",
      "/scheduled",
      "/tools",
      "/providers",
      "/history",
      "/settings",
      "/search",
      "/data/$authority/$pkg/$name",
      "/data/$authority/$pkg/$name/$id",
    ].map((path) =>
      createRoute({
        getParentRoute: () => rootRoute,
        path,
        component: () => null,
      })
    )
  )
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  render(
    <RouterProvider
      router={
        router as unknown as Parameters<typeof RouterProvider>[0]["router"]
      }
    />
  )
  return router
}

async function type(text: string) {
  fireEvent.change(await screen.findByPlaceholderText("Search or jump to…"), {
    target: { value: text },
  })
}

const headings = () =>
  [...document.querySelectorAll("[cmdk-group-heading]")].map(
    (h) => h.textContent
  )

describe("CommandMenu", () => {
  it("selects the best record when there is no matching collection", async () => {
    renderMenu()
    await type("lisb")
    const records = await screen.findByRole("group", { name: "Records" })
    expect(
      await within(records).findByText("Prepare travel for Lisbon")
    ).toBeTruthy()
    expect(within(records).getByText("Tasks")).toBeTruthy()
    // the word being typed is asked for as a prefix
    expect(searches).toEqual(["lisb*"])
    expect(headings()).toEqual(["Records", "Search"])
    // Enter opens the best record, not the row that was first before it came
    await waitFor(() =>
      expect(
        screen
          .getByRole("option", { selected: true })
          .textContent?.includes("Prepare travel for Lisbon")
      ).toBe(true)
    )
    expect(screen.getByText(/Search your records for “lisb”/)).toBeTruthy()
  })

  it.each(["book", "Books", "books/book", "~/books/book"])(
    "opens the Books table for %s without searching records",
    async (query) => {
      const router = renderMenu()
      await screen.findByRole("group", { name: "Books" })
      await type(query)
      const input = screen.getByPlaceholderText("Search or jump to…")
      await waitFor(() =>
        expect(
          screen
            .getByRole("option", { selected: true })
            .getAttribute("data-value")
        ).toBe("collection:~/books/book")
      )
      expect(headings()).toEqual(["Collections", "Search"])
      const tables = screen.getByRole("group", { name: "Collections" })
      expect(tables.textContent).toContain("~/books/book")
      if (query.includes("/"))
        expect(within(tables).getAllByRole("option")).toHaveLength(1)
      fireEvent.keyDown(input, { key: "Enter" })
      await waitFor(() =>
        expect(router.state.location.pathname).toBe("/data/~/books/book")
      )
      expect(searches).toEqual([])
    }
  )

  it("keeps a table selected when a prefix also returns a record, then drops those hits for the exact kind", async () => {
    const router = renderMenu()
    await type("boo")
    const tables = within(
      await screen.findByRole("group", { name: "Collections" })
    )
    expect(
      tables.getByRole("option", { name: /Books.*books.*book/ })
    ).toBeTruthy()
    const records = within(
      await screen.findByRole("group", { name: "Records" })
    )
    await records.findByText("Prepare travel for Lisbon")
    expect(router.state.location.pathname).toBe("/")
    expect(
      screen.getByRole("option", { selected: true }).getAttribute("data-value")
    ).toBe("collection:~/bookmarks/bookmark")
    await type("book")
    expect(screen.queryByRole("group", { name: "Records" })).toBeNull()
    fireEvent.keyDown(screen.getByPlaceholderText("Search or jump to…"), {
      key: "Enter",
    })
    await waitFor(() =>
      expect(router.state.location.pathname).toBe("/data/~/books/book")
    )
    expect(searches).toEqual(["boo*"])
  })

  it("finds a supporting table by its declared singular label", async () => {
    const router = renderMenu()
    await type("tome")
    const table = await screen.findByRole("option", { name: /Volumes/ })
    fireEvent.click(table)
    await waitFor(() =>
      expect(router.state.location.pathname).toBe("/data/~/library/volume")
    )
  })

  it("matches collections and pages by the start of their words, never scattered letters", async () => {
    renderMenu()
    await screen.findByRole("group", { name: "From Google" })
    await type("dri")
    await waitFor(() =>
      expect(headings()).toEqual(["Collections", "Records", "Search"])
    )
    expect(screen.getByRole("option", { name: /Drive files/ })).toBeTruthy()
    await type("data")
    await waitFor(() => expect(headings()).toContain("Pages"))
    expect(screen.getByRole("option", { name: "All data" })).toBeTruthy()
    // "lisb" is not in "Drive files", however its letters are spread
    await type("lisb")
    await waitFor(() => expect(headings()).not.toContain("Collections"))
  })

  it("offers what is scheduled only where agents can schedule", async () => {
    renderMenu()
    await screen.findByRole("group", { name: "Health" })
    await type("sched")
    await waitFor(() => expect(headings()).toContain("Search"))
    expect(screen.queryByRole("option", { name: "Scheduled" })).toBeNull()
    cleanup()

    kinds = [...KINDS, kind("substrate.reamde.dev/core/scheduledaction")]
    const router = renderMenu()
    await screen.findByRole("group", { name: "Health" })
    // The pages stand as the sidebar has them.
    const pages = within(screen.getByRole("group", { name: "Pages" }))
      .getAllByRole("option")
      .map((page) => page.textContent)
    expect(pages.slice(pages.indexOf("Agents"))[1]).toBe("Scheduled")
    await type("sched")
    fireEvent.click(await screen.findByRole("option", { name: "Scheduled" }))
    await waitFor(() =>
      expect(router.state.location.pathname).toBe("/scheduled")
    )
  })

  it("finds a package's collections by the package's name, and names it beside each", async () => {
    renderMenu()
    await screen.findByRole("group", { name: "Health" })
    await type("health")
    const collections = await screen.findByRole("group", {
      name: "Collections",
    })
    const workouts = within(collections).getByRole("option", {
      name: /Workouts/,
    })
    expect(workouts.textContent).toContain("Health")
    expect(
      within(collections).queryByRole("option", { name: /Tasks/ })
    ).toBeNull()
  })

  it("searches the primary kinds alone, not their details or the substrate's machinery", async () => {
    renderMenu()
    await type("lisb")
    await screen.findByText("Prepare travel for Lisbon")
    expect(filters.map((f) => f && JSON.parse(f))).toEqual([
      { purposes: ["primary"] },
    ])
    expect(
      screen.queryByRole("switch", {
        name: "Search internal records",
      })
    ).toBeNull()
  })

  it("offers a matching hidden kind without widening the record search until asked", async () => {
    renderMenu()
    await type("llm providers")
    const toggle = await screen.findByRole("switch", {
      name: "Show internal kinds",
    })
    expect(screen.queryByRole("group", { name: "Collections" })).toBeNull()
    // Enter must reach the switch's native click, not select a command.
    toggle.focus()
    expect(fireEvent.keyDown(toggle, { key: "Enter" })).toBe(true)
    fireEvent.click(toggle)
    const collections = await screen.findByRole("group", {
      name: "Collections",
    })
    expect(collections.textContent).toContain(
      "substrate.reamde.dev/llm/provider"
    )
    await waitFor(() => expect(filters).toHaveLength(1))
    expect(JSON.parse(filters[0]!)).toEqual({ purposes: ["primary"] })
    fireEvent.click(
      screen.getByRole("switch", { name: "Search internal records" })
    )
    await waitFor(() => expect(filters.at(-1)).toBeNull())
    fireEvent.click(toggle)
    expect(screen.queryByRole("group", { name: "Collections" })).toBeNull()
  })

  it("keeps the door to the Search page last", async () => {
    renderMenu()
    await type("tas")
    await screen.findByRole("group", { name: "Records" })
    const options = screen.getAllByRole("option")
    expect(options.at(-1)?.textContent).toContain(
      "Search your records for “tas”"
    )
  })

  it("closes on the first Escape after a dead key's composition", async () => {
    const onOpenChange = vi.fn()
    renderMenu(onOpenChange)
    const input = await screen.findByPlaceholderText("Search or jump to…")
    // A dead key (the Greek tonos) opens a composition the dialog tracks and
    // the browser may close only after the dialog stopped listening.
    fireEvent.compositionStart(input)
    fireEvent.keyDown(input, { key: "Escape" })
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it("leaves an Escape that cancels a composition to the composition", async () => {
    const onOpenChange = vi.fn()
    renderMenu(onOpenChange)
    const input = await screen.findByPlaceholderText("Search or jump to…")
    fireEvent.keyDown(input, { key: "Escape", isComposing: true })
    expect(onOpenChange).not.toHaveBeenCalled()
  })
})
