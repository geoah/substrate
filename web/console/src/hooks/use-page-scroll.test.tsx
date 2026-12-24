// @vitest-environment jsdom
/** The shell's page container across route changes, under a real router: a
 * link opens the next page at the top even when it draws at once (nothing
 * short for the browser to clamp the offset to), a tab or a filter keeps the
 * page where it was, and back returns to where the reader left. */

import {
  createBrowserHistory,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
  type AnyRouter,
  type RouterHistory,
} from "@tanstack/react-router"
import { act, cleanup, render, screen, waitFor } from "@testing-library/react"
import { useEffect, useRef } from "react"
import { afterEach, describe, expect, it } from "vitest"

import { scrollIntoPage, usePageScroll } from "./use-page-scroll"

function Shell() {
  const ref = useRef<HTMLDivElement>(null)
  usePageScroll(ref)
  return (
    <div ref={ref} data-testid="page">
      <Outlet />
    </div>
  )
}

/** A page that scrolls to an element of its own as it opens, the way a
 * provider's page brings a highlighted model into view. */
function Highlighted() {
  const ref = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    el.scrollIntoView = () => {
      el.closest<HTMLElement>("[data-testid=page]")!.scrollTop = 250
    }
    scrollIntoPage(el, { block: "center" })
  }, [])
  return <h1 ref={ref}>/providers</h1>
}

async function open(
  href: string,
  history: RouterHistory = createMemoryHistory({ initialEntries: [href] }),
  before: (router: AnyRouter) => void = () => {}
) {
  const root = createRootRoute({ component: Shell })
  const router = createRouter({
    routeTree: root.addChildren([
      ...["/home", "/history", "/settings"].map((path) =>
        createRoute({
          getParentRoute: () => root,
          path,
          component: () => <h1>{path}</h1>,
        })
      ),
      createRoute({
        getParentRoute: () => root,
        path: "/providers",
        component: Highlighted,
      }),
    ]),
    history,
  })
  before(router)
  render(
    <RouterProvider
      router={
        router as unknown as Parameters<typeof RouterProvider>[0]["router"]
      }
    />
  )
  await screen.findByRole("heading")
  const page = screen.getByTestId("page")
  return {
    page,
    go: (
      to: string,
      opts: { search?: Record<string, string>; hash?: string } = {}
    ) => act(() => router.navigate({ to, ...opts })),
    back: () =>
      act(async () => {
        const settled = new Promise<void>((resolve) => {
          const off = router.subscribe("onRendered", () => {
            off()
            resolve()
          })
        })
        router.history.back()
        await settled
      }),
  }
}

afterEach(cleanup)

describe("usePageScroll", () => {
  it("opens the next page at the top", async () => {
    const { page, go } = await open("/home")
    page.scrollTop = 900
    await go("/history")
    expect(screen.getByRole("heading").textContent).toBe("/history")
    expect(page.scrollTop).toBe(0)
  })

  it("keeps the page where it was when only the search params change", async () => {
    const { page, go } = await open("/home")
    page.scrollTop = 900
    await go("/home", { search: { tab: "definition" } })
    expect(page.scrollTop).toBe(900)
  })

  it("returns to where the reader left on back", async () => {
    const { page, go, back } = await open("/home")
    page.scrollTop = 900
    await go("/history")
    page.scrollTop = 300
    await go("/settings")
    expect(page.scrollTop).toBe(0)

    await back()
    expect(screen.getByRole("heading").textContent).toBe("/history")
    expect(page.scrollTop).toBe(300)
    await back()
    expect(page.scrollTop).toBe(900)
  })

  it("keeps the place a page that opens scrolls itself to", async () => {
    const { page, go } = await open("/home")
    page.scrollTop = 900
    await go("/providers", { search: { model: "anthropic" } })
    expect(screen.getByRole("heading").textContent).toBe("/providers")
    expect(page.scrollTop).toBe(250)

    await go("/history")
    expect(page.scrollTop).toBe(0)
  })

  it("opens the next page at the top and returns on back where an entry is stamped as it renders", async () => {
    window.history.replaceState(null, "", "/home")
    const history = createBrowserHistory()
    try {
      const { page, go, back } = await open("/home", history, (router) =>
        // As main.tsx does, before the shell hears of the render.
        router.subscribe("onRendered", () => {
          const state = window.history.state as Record<string, unknown>
          if (state.stamp !== "1")
            window.history.replaceState({ ...state, stamp: "1" }, "")
        })
      )
      page.scrollTop = 900
      await go("/history")
      expect(page.scrollTop).toBe(0)
      page.scrollTop = 300
      await go("/settings")
      expect(page.scrollTop).toBe(0)
      await back()
      await waitFor(() => expect(page.scrollTop).toBe(300))
    } finally {
      history.destroy()
      window.history.replaceState(null, "", "/")
    }
  })

  it("leaves an address with a hash to whoever scrolls to its element", async () => {
    const { page, go } = await open("/home")
    page.scrollTop = 900
    await go("/settings", { hash: "verify-domain" })
    expect(page.scrollTop).toBe(900)
  })
})
