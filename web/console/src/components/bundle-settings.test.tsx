// @vitest-environment jsdom
/** A bundle's settings form. The secret case is pinned hardest: its stored
 * value never reaches the browser, so the input starts blank whatever the
 * read served, says whether a value is saved, and a blank one is never sent;
 * and only what the person edited is written. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import type { ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { BundleSettingsForm } from "@/components/bundle-settings"
import { Toaster } from "@/components/ui/toast"
import type { SubstrateRecord } from "@/lib/api/types"
import { groupSettings } from "@/lib/settings"
import { expectNoTrace } from "@/hooks/use-secret-mutation.test-fixtures"

vi.mock("@tanstack/react-router", async (original) => ({
  ...(await original<typeof import("@tanstack/react-router")>()),
  Link: ({ children }: { children?: ReactNode }) => <a>{children}</a>,
}))

const SETTINGS_PATH = "/api/v1/substrate.reamde.dev/core/setting"
const SECRETS_PATH = "/api/v1/substrate.reamde.dev/core/secret"
const SETTING_KIND = "substrate.reamde.dev/core/setting"
const SECRET_KIND = "substrate.reamde.dev/core/secret"
const BUNDLE = "ada.example.com/firecrawl"

function record(
  id: string,
  kind: string,
  properties: Record<string, unknown>
): SubstrateRecord {
  return {
    id,
    kind,
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  }
}

const BASE_URL = record(`${BUNDLE}/baseURL`, SETTING_KIND, {
  displayName: "Base URL",
  description: "Where the crawler talks to.",
  type: "url",
  value: "https://api.example.com",
})

const API_KEY = record(`${BUNDLE}/apiKey`, SECRET_KIND, {
  displayName: "API key",
  required: true,
  value: "",
})

function renderForm(records: SubstrateRecord[]) {
  const fields =
    groupSettings(records).find((g) => g.bundle === BUNDLE)?.fields ?? []
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = render(
    <QueryClientProvider client={client}>
      <Toaster>
        <BundleSettingsForm fields={fields} />
      </Toaster>
    </QueryClientProvider>
  )
  return { ...view, client }
}

describe("BundleSettingsForm", () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    fetchMock.mockImplementation(
      async () => new Response(JSON.stringify({}), { status: 200 })
    )
    vi.stubGlobal("fetch", fetchMock)
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  function patches(): [string, unknown][] {
    return fetchMock.mock.calls
      .filter(([, init]) => init?.method === "PATCH")
      .map(([url, init]) => [
        String(url),
        JSON.parse(String((init as RequestInit).body)),
      ])
  }

  it("saves a changed value as a patch of that record alone", async () => {
    renderForm([BASE_URL, API_KEY])
    fireEvent.change(await screen.findByLabelText(/Base URL/), {
      target: { value: "https://crawl.example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(patches()).toHaveLength(1))
    expect(patches()[0]).toEqual([
      `${SETTINGS_PATH}/ada.example.com%2Ffirecrawl%2FbaseURL`,
      { properties: { value: "https://crawl.example.com" }, ifVersion: 1 },
    ])
  })

  it("shows a secret write-only: blank, said to be unsaved, and never sent empty", async () => {
    renderForm([BASE_URL, API_KEY])
    const secret = await screen.findByLabelText(/API key/)
    expect(secret.className).toContain("text-security:disc")
    expect((secret as HTMLInputElement).value).toBe("")
    expect(screen.getByPlaceholderText("Not saved yet")).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Save" }).hasAttribute("disabled")
    ).toBe(true)
  })

  // One bundle may own a `setting` and a `secret` both called apiKey; a
  // shared draft would PATCH the typed secret into the readable setting.
  it("leaves nothing of a typed secret in the mutation cache after a refusal, a save or leaving the form", async () => {
    const { client, unmount } = renderForm([BASE_URL, API_KEY])
    const secret = await screen.findByLabelText(/API key/)
    const save = screen.getByRole("button", { name: "Save" })

    fetchMock.mockImplementationOnce(async () =>
      Response.json(
        { error: { code: "conflict", message: "version mismatch" } },
        { status: 409 }
      )
    )
    fireEvent.change(secret, { target: { value: "fc-refused-secret" } })
    fireEvent.click(save)
    expect(await screen.findByText("Saving the settings failed")).toBeTruthy()
    expect(screen.getByText(/changed since you opened it/)).toBeTruthy()
    expect(patches()[0]).toEqual([
      `${SECRETS_PATH}/ada.example.com%2Ffirecrawl%2FapiKey`,
      { properties: { value: "fc-refused-secret" }, ifVersion: 1 },
    ])
    expectNoTrace(client, "fc-refused-secret")

    fireEvent.change(secret, { target: { value: "fc-saved-secret" } })
    fireEvent.click(save)
    expect(await screen.findByText("1 setting saved.")).toBeTruthy()
    expect(patches()).toHaveLength(2)
    expectNoTrace(client, "fc-saved-secret")

    fireEvent.change(secret, { target: { value: "fc-left-secret" } })
    unmount()
    expect(patches()).toHaveLength(2)
    expectNoTrace(client, "fc-left-secret")
  })

  /** A server that saves secrets, refuses the setting, and answers a delete
   * of the secret with `deletes`. */
  async function refusedSecret(deletes: number) {
    fetchMock.mockImplementation(async (url, init) => {
      const path = new URL(String(url), "https://example.test").pathname
      if (path.endsWith("/server.json"))
        return Response.json({
          features: [
            { name: "secrets", stability: "experimental", revision: 1 },
          ],
        })
      if (init?.method === "PATCH")
        return Response.json(
          { error: { code: "validation", message: "the key is too short" } },
          { status: 422 }
        )
      if (init?.method === "DELETE")
        return deletes === 204
          ? new Response(null, { status: 204 })
          : Response.json(
              { error: { code: "validation", message: "in use" } },
              { status: deletes }
            )
      if (path === "/api/v1/records" && init?.method !== "POST")
        return Response.json({ records: [], head: 1 })
      return Response.json(
        record("new-key", SECRET_KIND, { displayName: "API key" })
      )
    })
    const view = renderForm([BASE_URL, API_KEY])
    fireEvent.change(await screen.findByLabelText(/API key/), {
      target: { value: "fc-typed-secret" },
    })
    await screen.findByLabelText(/Save it in Secrets/)
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    expect(await screen.findByText("the key is too short")).toBeTruthy()
    const sent = (method: string) =>
      fetchMock.mock.calls
        .filter(([, init]) => init?.method === method)
        .map(([url]) => String(url))
    return { ...view, sent }
  }

  it("takes back the secret it made when the setting is refused, and keeps what was typed", async () => {
    const { sent } = await refusedSecret(204)
    expect(sent("DELETE")).toEqual([`${SECRETS_PATH}/new-key`])
    expect(screen.getByLabelText<HTMLInputElement>(/API key/).value).toBe(
      "fc-typed-secret"
    )
  })

  it("uses the secret it made on the next try when it cannot be taken back", async () => {
    const { sent } = await refusedSecret(422)
    expect(sent("DELETE")).toHaveLength(1)
    const made = () =>
      fetchMock.mock.calls.filter(([, init]) =>
        String(init?.body).includes("fc-typed-secret")
      ).length
    const before = made()
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(sent("PATCH")).toHaveLength(2))
    expect(made()).toBe(before)
    expect(patches()[1][1]).toMatchObject({
      properties: { valueFrom: "substrate.reamde.dev/core/secret/new-key" },
    })
  })

  it("saves the rest after a refusal, under the versions it knows", async () => {
    renderForm([BASE_URL, API_KEY])
    fireEvent.change(await screen.findByLabelText(/Base URL/), {
      target: { value: "https://crawl.example.com" },
    })
    fireEvent.change(screen.getByLabelText(/API key/), {
      target: { value: "fc-new-secret" },
    })
    fetchMock.mockImplementationOnce(async () =>
      Response.json({ ...BASE_URL, version: 2 })
    )
    fetchMock.mockImplementationOnce(async () =>
      Response.json(
        { error: { code: "internal", message: "no" } },
        { status: 500 }
      )
    )
    const save = screen.getByRole("button", { name: "Save" })
    fireEvent.click(save)
    expect(await screen.findByText("Saving the settings failed")).toBeTruthy()
    fireEvent.click(save)
    await waitFor(() => expect(patches()).toHaveLength(4))
    expect(
      patches().map(([, body]) => (body as { ifVersion: number }).ifVersion)
    ).toEqual([1, 1, 2, 1])
  })

  it("never writes a secret into the plain setting of the same name", async () => {
    renderForm([
      record(`${BUNDLE}/apiKey`, SETTING_KIND, {
        displayName: "Key hint",
        type: "string",
        value: "hint",
      }),
      record(`${BUNDLE}/apiKey`, SECRET_KIND, {
        displayName: "API key",
        value: "",
      }),
    ])
    fireEvent.change(await screen.findByLabelText(/API key/), {
      target: { value: "sk-live-secret" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(patches()).toHaveLength(1))
    expect(patches()[0]).toEqual([
      `${SECRETS_PATH}/ada.example.com%2Ffirecrawl%2FapiKey`,
      { properties: { value: "sk-live-secret" }, ifVersion: 1 },
    ])
    expect(screen.getByLabelText<HTMLInputElement>(/Key hint/).value).toBe(
      "hint"
    )
  })

  it("writes only the fields that were edited, leaving an untouched bool unset", async () => {
    renderForm([
      BASE_URL,
      record(`${BUNDLE}/verbose`, SETTING_KIND, {
        displayName: "Verbose",
        type: "bool",
        value: "",
      }),
    ])
    fireEvent.change(await screen.findByLabelText(/Base URL/), {
      target: { value: "https://crawl.example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(patches()).toHaveLength(1))
    expect(patches()[0][0]).toBe(
      `${SETTINGS_PATH}/ada.example.com%2Ffirecrawl%2FbaseURL`
    )
  })

  it("holds a required setting's error until it is touched or a save is tried", async () => {
    renderForm([BASE_URL, API_KEY])
    const secret = await screen.findByLabelText(/API key/)
    expect(screen.queryByText(/Required\. This has no value yet/)).toBeNull()
    fireEvent.change(secret, { target: { value: "sk" } })
    fireEvent.change(secret, { target: { value: "" } })
    expect(screen.getByText(/Required\. This has no value yet/)).toBeTruthy()
  })

  it("names every unset required setting once a save is tried", async () => {
    renderForm([BASE_URL, API_KEY])
    fireEvent.change(await screen.findByLabelText(/Base URL/), {
      target: { value: "https://crawl.example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    expect(
      await screen.findByText(/Required\. This has no value yet/)
    ).toBeTruthy()
  })
})
