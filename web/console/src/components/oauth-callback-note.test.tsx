// @vitest-environment jsdom
/** The redirect address a person registers with a provider is the one the
 * server says it sends, whatever address this page was opened at. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { OAuthCallbackNote } from "./oauth-callback-note"

function show(doc: Record<string, unknown>) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify(doc), { status: 200 }))
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <OAuthCallbackNote />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("OAuthCallbackNote", () => {
  it("shows the callback URL the server reports", async () => {
    const url = "https://api.example.net/api/v1/oauth/callback"
    show({ oauth: { callbackUrl: url } })
    expect(await screen.findByText(url)).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Copy the redirect address" })
    ).toBeTruthy()
  })

  it.each([
    ["sign-in is off", { oauth: { callbackUrl: "" } }, /turned off/],
    ["the server is older", {}, /didn’t say which address/],
  ])("shows no address when %s", async (_name, doc, text) => {
    show(doc)
    expect(await screen.findByText(text)).toBeTruthy()
    expect(screen.queryByText(/https?:/)).toBeNull()
    expect(screen.queryByRole("button")).toBeNull()
  })
})
