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

import type { KindInfo } from "@/lib/api/types"
import { Build } from "./build"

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

it("keeps a partly applied recipe on cancel and needs one confirmation to leave", async () => {
  const root = createRootRoute()
  const guide = createRoute({
    getParentRoute: () => root,
    path: "/getting-started",
    validateSearch: (s): { lesson?: string } => ({
      lesson: typeof s.lesson === "string" ? s.lesson : undefined,
    }),
    component: function Lessons() {
      const { lesson } = guide.useSearch()
      const navigate = useNavigate()
      return (
        <Build
          step="advanced"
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
      initialEntries: ["/getting-started?step=advanced&lesson=history"],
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
  const click = async (name: string) =>
    fireEvent.click(await screen.findByRole("button", { name }))
  await click("Review changes")
  await click("Apply and enable")
  await screen.findByText("Retry trigger")
  await click("All lessons")
  await click("Cancel")
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(screen.getByText("Retry trigger")).toBeTruthy()
  await click("All lessons")
  await screen.findByText(/Your collection and function will stay/)
  await click("Leave recipe")
  await screen.findByText("Follow up on invoices")
  expect(screen.queryByText("Leave this recipe?")).toBeNull()
  expect(router.state.location.searchStr).not.toContain("lesson")
})
