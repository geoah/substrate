// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import type { ReleaseNotes } from "@/lib/api/types"
import { ReleaseNotesDialog } from "./release-notes-dialog"

const notes: ReleaseNotes = {
  since: "0.140.1",
  through: "0.145.0",
  releases: [
    { version: "0.144.0", date: "2026-12-20", added: ["Search in chats"] },
    {
      version: "0.141.0",
      date: "2026-12-18",
      fixed: ["Keep the sidebar open"],
    },
  ],
}

function mount(data = notes, revision = 6) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(discoveryQueryOptions.queryKey, {
    features: [{ name: "auth", stability: "beta", revision }],
  })
  const fetch = vi.fn().mockResolvedValueOnce(Response.json(data))
  vi.stubGlobal("fetch", fetch)
  render(
    <QueryClientProvider client={client}>
      <ReleaseNotesDialog />
    </QueryClientProvider>
  )
  return { fetch, client }
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("server updates", () => {
  it("groups skipped releases and only acknowledges the displayed range on OK", async () => {
    const { fetch } = mount()
    await screen.findByRole("dialog", { name: "What’s new in Substrate" })
    expect(screen.getByText(/from v0.140.1 to v0.145.0/)).toBeTruthy()
    expect(
      screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent)
    ).toEqual(["v0.144.0", "v0.141.0"])
    expect(screen.getByText("Added")).toBeTruthy()
    expect(screen.getByText("Fixed")).toBeTruthy()
    expect(screen.getByText("Search in chats")).toBeTruthy()
    expect(screen.getByText("Keep the sidebar open")).toBeTruthy()
    expect(fetch).toHaveBeenCalledTimes(1)
    fetch.mockResolvedValueOnce(new Response(null, { status: 204 }))
    fireEvent.click(screen.getByRole("button", { name: "OK" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(fetch).toHaveBeenLastCalledWith(
      "/identity/release-notes",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ version: "0.145.0" }),
      })
    )
  })

  it("keeps the dialog available for retry when the save fails", async () => {
    const { fetch } = mount()
    fetch.mockRejectedValueOnce(new Error("offline"))
    fireEvent.click(await screen.findByRole("button", { name: "OK" }))
    expect((await screen.findByRole("alert")).textContent).toMatch(/Try again/)
    fetch.mockResolvedValueOnce(new Response(null, { status: 204 }))
    fireEvent.click(screen.getByRole("button", { name: "OK" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  })

  it("closes without acknowledging", async () => {
    const { fetch } = mount()
    fireEvent.click(await screen.findByRole("button", { name: "Close" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it("stays quiet when caught up or when no Added or Fixed entries exist", async () => {
    const { client } = mount({ ...notes, releases: [] })
    await waitFor(() => expect(client.isFetching()).toBe(0))
    expect(screen.queryByRole("dialog")).toBeNull()
  })

  it("does not call an older server", () => {
    expect(mount(notes, 5).fetch).not.toHaveBeenCalled()
  })
})
