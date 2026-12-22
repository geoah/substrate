// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import { clearSession, saveSession } from "@/lib/api/session"

import { AgentToolReview } from "./tool-review"

const MOSS = "substrate.reamde.dev/assistant/moss"
const MOSS_REF = `substrate.reamde.dev/core/agent/${MOSS}`
const OVERRIDE_PATH = "/api/v1/substrate.reamde.dev/llm/agentoverride/"

function override(id: string, autonomy?: string | null) {
  return {
    kind: "substrate.reamde.dev/llm/agentoverride",
    id,
    version: 1,
    labels: {},
    createdAt: "",
    updatedAt: "",
    properties: {
      agent: { ref: MOSS_REF },
      spendCentsPerDay: 2500,
      ...(autonomy && { autonomy }),
    },
  }
}

describe("AgentToolReview", () => {
  const fetchMock = vi.fn<typeof fetch>()
  let stored: ReturnType<typeof override>[]
  let refuse: boolean
  const writes: { method: string; path: string; body: unknown }[] = []

  beforeEach(async () => {
    vi.stubGlobal("fetch", fetchMock)
    clearSession()
    await saveSession("substrate_tok_current", "geoah", "tok-1")
    stored = []
    refuse = false
    writes.length = 0
    fetchMock.mockImplementation(async (url, init) => {
      const method = init?.method ?? "GET"
      const path = String(url)
      if (method === "GET")
        return Response.json({ records: stored, head: 1, generation: "g" })
      const body = JSON.parse(String(init?.body)) as {
        properties: { autonomy?: string | null }
      }
      writes.push({ method, path, body })
      if (refuse)
        return Response.json(
          { error: { code: "forbidden", message: "only the owner chooses" } },
          { status: 403 }
        )
      stored = [override(stored[0]?.id ?? "minted", body.properties.autonomy)]
      return Response.json(stored[0])
    })
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  function mount(revision = 18) {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    client.setQueryData(discoveryQueryOptions.queryKey, {
      features: [{ name: "agents", revision }],
    } as never)
    render(
      <QueryClientProvider client={client}>
        <AgentToolReview agentId={MOSS} name="Moss" />
      </QueryClientProvider>
    )
  }

  async function pick(name: RegExp) {
    const change = screen.getByRole<HTMLButtonElement>("button", {
      name: "Change",
    })
    await waitFor(() => expect(change.disabled).toBe(false))
    fireEvent.click(change)
    fireEvent.click(await screen.findByRole("menuitemradio", { name }))
  }

  it("shows nothing on a server from before the setting", () => {
    mount(17)
    expect(screen.queryByText("Tool review")).toBeNull()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it("creates the agent's override when it has none", async () => {
    mount()
    await screen.findByText("Default")
    await pick(/^Auto/)
    await screen.findByText("Auto")
    expect(writes).toEqual([
      {
        method: "POST",
        path: "/api/v1/records",
        body: expect.objectContaining({
          properties: { agent: { ref: MOSS_REF }, autonomy: "auto" },
        }) as unknown,
      },
    ])
  })

  it("patches only the review, and clears it for the default", async () => {
    stored = [override("moss", "auto")]
    mount()
    await screen.findByText("Auto")
    await pick(/^Default/)
    await screen.findByText("Default")
    expect(writes).toEqual([
      {
        method: "PATCH",
        path: `${OVERRIDE_PATH}moss`,
        body: { properties: { autonomy: null } },
      },
    ])
  })

  it("does not offer planning alone, or write the choice it holds", async () => {
    stored = [override("moss", "ask")]
    mount()
    await screen.findByText("Ask every time")
    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    await screen.findByRole("menuitemradio", { name: /^Auto/ })
    expect(screen.queryByRole("menuitemradio", { name: /^Plan/ })).toBeNull()
    fireEvent.click(
      screen.getByRole("menuitemradio", { name: /^Ask every time/ })
    )
    expect(writes).toEqual([])
  })

  it("keeps showing the stored choice after a refusal", async () => {
    stored = [override("moss", "read")]
    refuse = true
    mount()
    await screen.findByText("Ask before writes")
    await pick(/^Auto/)
    await waitFor(() => expect(writes).toHaveLength(1))
    await waitFor(() => expect(screen.queryByRole("menuitemradio")).toBeNull())
    expect(screen.getByText("Ask before writes")).toBeTruthy()
  })
})
