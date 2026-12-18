// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import type { ReleaseNotes } from "@/lib/api/types"
import { ReleaseNotesDialog } from "./release-notes-dialog"

const notes: ReleaseNotes = {
  since: "0.140.1",
  through: "0.145.0",
  releases: [
    {
      version: "0.144.0",
      date: "2026-12-20",
      added: [
        { scope: "Console", text: "Search in chats" },
        { scope: "Apps", text: "Read updates" },
      ],
      fixed: [
        { scope: "Voice", text: "Keep your place" },
        { text: "History: Show older changes" },
      ],
    },
    {
      version: "0.141.0",
      date: "2026-12-18",
      added: [{ scope: "Console", text: "Pin favorites" }],
      fixed: [{ scope: "Console", text: "Keep the sidebar open" }],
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
  it("combines releases by scope in alphabetical order and only acknowledges the displayed range on OK", async () => {
    const { fetch } = mount()
    await screen.findByRole("dialog", { name: "What’s new in Substrate" })
    expect(screen.getByText(/from v0.140.1 to v0.145.0/)).toBeTruthy()
    const region = within(screen.getByRole("region", { name: "Release notes" }))
    expect(region.getAllByRole("heading").map((h) => h.textContent)).toEqual([
      "Apps",
      "Console",
      "General",
      "Voice",
    ])
    expect(region.queryByText(/0\.14/)).toBeNull()
    expect(
      region.getAllByRole("list").map((list) =>
        within(list)
          .getAllByRole("listitem")
          .map((item) => item.textContent)
      )
    ).toEqual([
      ["Added Read updates"],
      [
        "Added Search in chats",
        "Added Pin favorites",
        "Fixed Keep the sidebar open",
      ],
      ["Fixed History: Show older changes"],
      ["Fixed Keep your place"],
    ])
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
