// @vitest-environment jsdom
/** The entry point installs the stale-chunk reload on the page's window
 * before anything renders: a lazy chunk can fail as soon as the first page
 * asks for one. Rendering and the route tree are stubbed out; only the
 * wiring is under test. */

import { QueryClient } from "@tanstack/react-query"
import { expect, it, vi } from "vitest"

import { clearSession, saveSession } from "@/lib/api/session"

const reloadOnStaleChunk = vi.hoisted(() => vi.fn())
vi.mock("@/lib/stale-chunks", () => ({ reloadOnStaleChunk }))
vi.mock("@/router", () => ({
  router: { navigate: vi.fn(), subscribe: vi.fn() },
}))
vi.mock("react-dom/client", () => ({
  createRoot: () => ({ render: vi.fn() }),
}))

it("reloads the page's window on a stale chunk", async () => {
  await import("./main")
  expect(reloadOnStaleChunk).toHaveBeenCalledWith(window)
})

it("forgets both cached answers and paused writes on sign-out", async () => {
  await import("./main")
  const clear = vi.spyOn(QueryClient.prototype, "clear")
  try {
    await saveSession("first", "notes.example.com", "t1")
    const client = clear.mock.contexts[0] as QueryClient
    client.setQueryData(["identity"], { name: "Ada" })
    const mutations = client.getMutationCache()
    const edit = mutations.build(client, { mutationKey: ["edit"] })
    edit.state = { ...edit.state, isPaused: true, status: "pending" }
    clearSession({ revocation: Promise.resolve(false) })
    expect(client.getQueryData(["identity"])).toBeUndefined()
    expect(mutations.getAll()).toHaveLength(0)
  } finally {
    clear.mockRestore()
  }
})
