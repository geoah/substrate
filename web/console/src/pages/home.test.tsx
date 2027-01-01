// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterContextProvider,
} from "@tanstack/react-router"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { HomePage } from "./home"

const state = vi.hoisted(() => ({
  repository: "one.localhost",
  ready: false,
  pending: false,
  error: null as string | null,
  retry: vi.fn(),
}))

vi.mock("@/lib/api/session", async (load) => ({
  ...(await load<typeof import("@/lib/api/session")>()),
  getRepository: () => state.repository,
}))
vi.mock("@/hooks/use-console-preferences", () => ({
  useLayoutWidths: () => ({ recordWidth: "wide" }),
}))
vi.mock("@/components/home/overview-cards", () => ({
  OverviewCards: () => null,
}))
vi.mock("@/components/home/needs-attention", () => ({
  NeedsAttention: () => null,
}))
vi.mock("./getting-started/use-assistant-status", () => ({
  useAssistantStatus: () => ({
    ready: state.ready,
    pending: state.pending,
    error: state.error,
    refreshError: null,
    retry: state.retry,
  }),
}))

function withBook() {
  return vi.fn<typeof fetch>().mockResolvedValueOnce(
    Response.json({
      records: [{ id: "~/library/book", properties: { source: "installed" } }],
    })
  )
}

function openHome(
  fetcher: typeof fetch = async () => Response.json({ records: [] })
) {
  vi.stubGlobal("fetch", fetcher)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  const router = createRouter({
    routeTree: createRootRoute(),
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  const page = () => (
    <QueryClientProvider client={client}>
      <RouterContextProvider router={router}>
        <HomePage />
      </RouterContextProvider>
    </QueryClientProvider>
  )
  const { rerender, unmount } = render(page())
  return { client, refresh: () => rerender(page()), unmount }
}

const checklist = () => screen.queryByRole("list", { name: "Getting started" })

function expectStep(label: string, step: string) {
  expect(screen.getByText(label).closest("a")?.getAttribute("href")).toBe(
    `/getting-started?step=${step}`
  )
}

afterEach(() => {
  cleanup()
  localStorage.clear()
  state.repository = "one.localhost"
  state.ready = false
  state.pending = false
  state.error = null
  state.retry.mockReset()
  vi.unstubAllGlobals()
})

describe("Home", () => {
  it("opens a new repository on the three first steps and omits the old sections", async () => {
    const fetcher = vi.fn(async () => Response.json({ records: [] }))
    openHome(fetcher)
    await screen.findByText("0 of 3")
    expect(fetcher).toHaveBeenCalledOnce()
    expect(checklist()).toBeTruthy()
    expectStep("Set up Moss, your assistant", "assistant")
    expectStep("Build a collection", "build")
    expectStep("Save a record", "record")
    for (const name of ["Favorites", "Collections", "Recent chats"]) {
      expect(screen.queryByRole("heading", { name })).toBeNull()
    }
  })

  it("waits for every read before showing a completed checklist collapsed", async () => {
    state.ready = true
    let finish!: (response: Response) => void
    const records = new Promise<Response>((resolve) => {
      finish = resolve
    })
    const fetcher = withBook().mockReturnValueOnce(records)
    const home = openHome(fetcher)
    expect(screen.getByRole("status")).toBeTruthy()
    expect(screen.queryByText(/of 3/)).toBeNull()
    expect(checklist()).toBeNull()
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2))
    expect(screen.queryByText(/of 3/)).toBeNull()
    finish(Response.json({ records: [{ id: "one" }] }))
    await screen.findByText("3 of 3")
    expect(checklist()).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Show" }))
    expect(screen.getAllByText("Complete")).toHaveLength(3)
    home.unmount()
    openHome(
      withBook().mockResolvedValueOnce(
        Response.json({ records: [{ id: "one" }] })
      )
    )
    await screen.findByText("3 of 3")
    expect(checklist()).toBeTruthy()
  })

  it("retries a failed first record read without reporting incomplete steps", async () => {
    state.ready = true
    const fetcher = withBook()
      .mockRejectedValueOnce(new Error("Records unavailable"))
      .mockResolvedValueOnce(Response.json({ records: [{ id: "one" }] }))
    openHome(fetcher)
    await screen.findByRole("alert")
    expect(screen.queryByText(/of 3/)).toBeNull()
    expect(checklist()).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    await screen.findByText("3 of 3")
    expect(fetcher).toHaveBeenCalledTimes(3)
  })

  it("keeps the previous count on a failed refresh", async () => {
    state.ready = true
    const fetcher = withBook()
      .mockResolvedValueOnce(Response.json({ records: [{ id: "one" }] }))
      .mockRejectedValueOnce(new Error("Records unavailable"))
    const { client } = openHome(fetcher)
    await screen.findByText("3 of 3")
    await act(() => client.invalidateQueries({ queryKey: ["records"] }))
    await screen.findByRole("alert")
    expect(screen.getByText("3 of 3")).toBeTruthy()
    expect(checklist()).toBeNull()
  })

  it("offers to retry an unavailable assistant check", async () => {
    state.pending = true
    const home = openHome()
    await waitFor(() => expect(home.client.isFetching()).toBe(0))
    expect(screen.queryByText(/of 3/)).toBeNull()
    state.pending = false
    state.error = "Assistant unavailable"
    home.refresh()
    await screen.findByRole("alert")
    expect(screen.queryByText(/of 3/)).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    expect(state.retry).toHaveBeenCalledOnce()
  })

  it("remembers dismissal only in its repository until the owner reopens it", async () => {
    const home = openHome()
    fireEvent.click(await screen.findByRole("button", { name: "Hide" }))
    expect(checklist()).toBeNull()
    state.repository = "two.localhost"
    home.refresh()
    expect(checklist()).toBeTruthy()
    home.unmount()

    state.repository = "one.localhost"
    const revisit = openHome()
    await screen.findByText("0 of 3")
    expect(checklist()).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Show" }))
    revisit.unmount()
    openHome()
    await screen.findByText("0 of 3")
    expect(checklist()).toBeTruthy()
  })

  it("keeps the courses and Build with Moss available after setup", async () => {
    state.ready = true
    openHome(
      withBook().mockResolvedValueOnce(
        Response.json({ records: [{ id: "one" }] })
      )
    )
    await screen.findByText("3 of 3")
    expect(screen.getByRole("heading", { name: "Learn by doing" })).toBeTruthy()
    expectStep("Beginner", "beginner")
    expectStep("Intermediate", "intermediate")
    expectStep("Advanced", "advanced")
    for (const [heading, label, href] of [
      ["Beginner", "Gmail", "beginner&lesson=gmail"],
      ["Intermediate", "References", "intermediate&lesson=visits"],
      ["Advanced", "Field history", "advanced&lesson=history"],
    ]) {
      const region = screen.getByRole("region", { name: heading })
      expect(region.contains(screen.getByText(label))).toBe(true)
      expectStep(label, href)
    }
    expect(
      screen.getByRole("heading", { name: "Build with Moss" })
    ).toBeTruthy()
    expectStep("Create a kind", "collection")
    expectStep("Create a view", "view")
    expectStep("Create a function", "function")
    expectStep("Create an automation", "watch")
  })
})
