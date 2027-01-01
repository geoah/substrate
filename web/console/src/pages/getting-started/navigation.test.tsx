// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
  useNavigate,
} from "@tanstack/react-router"
import { afterEach, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"

import { scrollIntoPage } from "@/hooks/use-page-scroll"
import type { KindInfo } from "@/lib/api/types"
import { Build } from "./build"

vi.mock("@/hooks/use-page-scroll", () => ({ scrollIntoPage: vi.fn() }))

const local: KindInfo[] = [
  {
    name: "place",
    identity: "~/trips/place",
    authority: "~",
    package: "trips",
    version: 1,
    source: "installed",
    description: "Places",
    definition: { properties: { name: { type: "string" } } },
  },
]

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function openGuide(entry: string) {
  const root = createRootRoute()
  const guide = createRoute({
    getParentRoute: () => root,
    path: "/getting-started",
    validateSearch: (s): { step?: string; lesson?: string } => ({
      step: typeof s.step === "string" ? s.step : undefined,
      lesson: typeof s.lesson === "string" ? s.lesson : undefined,
    }),
    component: function Lessons() {
      const { step, lesson } = guide.useSearch()
      const navigate = useNavigate()
      return (
        <Build
          key={step}
          step={step}
          lesson={lesson}
          local={local}
          kinds={local}
          navigate={(step, lesson) =>
            void navigate({ to: "/getting-started", search: { step, lesson } })
          }
          addRecord={vi.fn()}
        />
      )
    },
  })
  const router = createRouter({
    routeTree: root.addChildren([guide]),
    history: createMemoryHistory({
      initialEntries: [entry],
    }),
  })
  vi.stubGlobal("fetch", async (_path: string, init: RequestInit) => {
    if (init.method === "GET")
      return Response.json(
        { error: { code: "not_found", message: "Missing" } },
        { status: 404 }
      )
    if (init.method === "PUT")
      return Response.json(
        { error: { code: "internal", message: "Try again" } },
        { status: 500 }
      )
    return Response.json({})
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return router
}

const click = async (name: string | RegExp) =>
  fireEvent.click(await screen.findByRole("button", { name }))

it("opens an advanced lesson from the beginner shortcut and returns to its section", async () => {
  const router = openGuide("/getting-started?step=beginner")
  await click(/Save snapshots of a field/)
  const heading = await screen.findByRole("heading", {
    name: "Save snapshots of a field",
  })
  expect(document.activeElement).toBe(heading)
  expect(scrollIntoPage).toHaveBeenLastCalledWith(heading, { block: "start" })
  expect(router.state.location.search).toMatchObject({
    step: "advanced",
    lesson: "history",
  })
  await click("All lessons")
  const advanced = await screen.findByRole("heading", { name: "Advanced" })
  expect(document.activeElement).toBe(advanced)
  expect(scrollIntoPage).toHaveBeenLastCalledWith(advanced, { block: "start" })
  expect(router.state.location.search).toEqual({ step: "advanced" })
})

it("places the reader back at Beginner from a long lesson", async () => {
  openGuide("/getting-started?step=beginner&lesson=places")
  await click("All lessons")
  const beginner = await screen.findByRole("heading", { name: "Beginner" })
  expect(document.activeElement).toBe(beginner)
  expect(scrollIntoPage).toHaveBeenLastCalledWith(beginner, { block: "start" })
})

it("preserves an unsent goal when the owner cancels a switch to another project", async () => {
  const router = openGuide("/getting-started?step=collection")
  const input = await screen.findByLabelText("What would you like to build?")
  fireEvent.change(input, { target: { value: "Track my garden" } })
  await click("Create a function")
  await click("Cancel")
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(screen.getByDisplayValue("Track my garden")).toBeTruthy()
  fireEvent.change(input, { target: { value: "" } })
  await click("Create a function")
  await waitFor(() =>
    expect(router.state.location.search).toEqual({ step: "function" })
  )
})

it("keeps a partly applied recipe on cancel and needs one confirmation to leave", async () => {
  const router = openGuide("/getting-started?step=advanced&lesson=history")
  await click("Review changes")
  await click("Apply and enable")
  await screen.findByText("Retry trigger")
  await click("All lessons")
  await click("Cancel")
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(screen.getByText("Retry trigger")).toBeTruthy()
  await click("All lessons")
  await screen.findByText(/Your collection and function will stay/)
  await click("Leave lesson")
  await screen.findByText("Create follow-ups from invoices")
  expect(screen.queryByText("Leave this lesson?")).toBeNull()
  expect(router.state.location.searchStr).not.toContain("lesson")
})
