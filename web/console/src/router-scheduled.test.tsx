// @vitest-environment jsdom
/** `/scheduled` is a page of its own, and the view its address names is the
 * one it opens on. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, it, vi } from "vitest"

import { clearSession, saveSession } from "@/lib/api/session"
import { SCHEDULED_ACTION_KIND } from "@/lib/core-kinds"
import { router } from "@/router"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))

afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

it("opens on the view its address names", async () => {
  await saveSession("secret", "ada.example.com", "token-1")
  vi.stubGlobal("fetch", (input: RequestInfo | URL) => {
    const url = new URL(String(input), "https://example.test")
    const filter = url.searchParams.get("filter") ?? ""
    const records = filter.includes('"scheduled"')
      ? [
          {
            id: "s1",
            kind: SCHEDULED_ACTION_KIND,
            version: 1,
            labels: {},
            createdAt: "2026-12-23T10:00:00Z",
            updatedAt: "2026-12-23T10:00:00Z",
            properties: { state: "scheduled", runAt: "2099-01-01T09:00:00Z" },
          },
        ]
      : []
    return Promise.resolve(Response.json({ records, head: 1 }))
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider
        router={createRouter({
          routeTree: router.routeTree,
          InnerWrap: router.options.InnerWrap,
          history: createMemoryHistory({
            initialEntries: ["/scheduled?show=ended"],
          }),
        })}
      />
    </QueryClientProvider>
  )
  await screen.findByText("Nothing has ended yet.")
  screen.getByRole("heading", { name: /Scheduled/ })
})
