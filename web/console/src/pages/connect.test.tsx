// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { startOAuth } from "@/lib/api/bundles"
import { startMCPOAuth } from "@/lib/api/mcp"
import { ConnectPage } from "./connect"

vi.mock("@/router", () => ({
  connectRoute: { useParams: () => ({ id: "review-demo" }) },
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const review = {
  record: "provider.example/mail/account/demo",
  repository: "work.example",
  provider: "auth.example",
  email: "person@example.com",
  scopes: ["read:mail"],
  pair: false,
}

function openConsent() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ConnectPage />
    </QueryClientProvider>
  )
}

it("shows the grant and destination before asking for confirmation", async () => {
  const calls: string[] = []
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    expect(url).toBe("/api/v1/oauth/consent")
    const { action, id } = JSON.parse(String(init.body))
    expect(id).toBe("review-demo")
    calls.push(action)
    return Response.json(review)
  })
  openConsent()
  const confirm = await screen.findByRole("button", {
    name: "Confirm connection",
  })
  for (const value of [
    review.record,
    review.repository,
    review.provider,
    review.email,
    ...review.scopes,
  ]) {
    expect(screen.getByText(value)).toBeDefined()
  }
  expect(calls).toEqual(["review"])
  fireEvent.click(confirm)
  await screen.findByText(/Connected to work.example/)
  expect(calls).toEqual(["review", "confirm"])
})

it("allows cancellation before pairing and hides confirmation on a refusal", async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ ...review, pair: true }))
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({}, { status: 403 }))
  vi.stubGlobal("fetch", fetchMock)
  openConsent()
  await screen.findByRole("button", { name: "Pair and continue" })
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
  await screen.findByText(/Connection cancelled/)
  expect(JSON.parse(fetchMock.mock.calls[1][1].body).action).toBe("cancel")
  cleanup()
  openConsent()
  await screen.findByText("Connection unavailable")
  expect(
    screen.queryByRole("button", { name: "Confirm connection" })
  ).toBeNull()
})

it("hands native connections to a browser on the chosen server only", async () => {
  const server = "https://work.example"
  const link = server + "/connect/pair-demo"
  vi.stubGlobal("substrateShell", { platform: "ios", server })
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ url: link }))
    .mockResolvedValueOnce(Response.json({ authorizeURL: link }))
    .mockResolvedValueOnce(
      Response.json({ url: "https://auth.example/consent" })
    )
  vi.stubGlobal("fetch", fetchMock)
  expect((await startOAuth(review.record)).url).toBe(link)
  expect((await startMCPOAuth("demo")).authorizeURL).toBe(link)
  expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
    "/api/v1/oauth/start?pair=1",
    "/api/v1/mcp/servers/demo/oauth/start?pair=1",
  ])
  await expect(startOAuth(review.record)).rejects.toThrow(/pair this browser/)
})
