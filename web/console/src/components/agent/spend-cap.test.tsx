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

import { clearSession, saveSession } from "@/lib/api/session"

import { AgentSpendCap } from "./spend-cap"

const MOSS = "substrate.reamde.dev/assistant/moss"
const MOSS_REF = `substrate.reamde.dev/core/agent/${MOSS}`
const BUDGET_PATH = "/api/v1/substrate.reamde.dev/llm/agentoverride/"

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status })
}

function budget(id: string, cents: number) {
  return {
    kind: "substrate.reamde.dev/llm/agentoverride",
    id,
    version: 1,
    labels: {},
    createdAt: "",
    updatedAt: "",
    properties: { agent: { ref: MOSS_REF }, spendCentsPerDay: cents },
  }
}

describe("AgentSpendCap", () => {
  const fetchMock = vi.fn<typeof fetch>()
  let stored: ReturnType<typeof budget>[]
  let failNext: boolean
  let unknownKind: boolean
  let pageSize: number
  const reads: string[] = []
  const writes: { method: string; path: string; body?: unknown }[] = []

  beforeEach(async () => {
    vi.stubGlobal("fetch", fetchMock)
    clearSession()
    await saveSession("substrate_tok_current", "geoah", "tok-1")
    stored = []
    failNext = false
    unknownKind = false
    pageSize = 50
    reads.length = 0
    writes.length = 0
    fetchMock.mockImplementation(async (url, init) => {
      const method = init?.method ?? "GET"
      const path = String(url)
      const body = init?.body ? JSON.parse(String(init.body)) : undefined
      if (path.startsWith("/api/v1/records") && method === "GET") {
        reads.push(path)
        if (unknownKind)
          return json(422, {
            error: {
              code: "validation",
              message:
                'validation failed: unknown type "substrate.reamde.dev/llm/agentoverride"',
            },
          })
        const after = Number(
          new URL(path, "http://x").searchParams.get("after") ?? 0
        )
        const end = after + pageSize
        return json(200, {
          records: stored.slice(after, end),
          head: 1,
          generation: "g",
          ...(end < stored.length && { cursor: String(end) }),
        })
      }
      if (failNext) {
        failNext = false
        writes.push({ method, path, body })
        return json(500, { error: { code: "internal", message: "boom" } })
      }
      if (path === "/api/v1/records" && method === "POST") {
        writes.push({ method, path, body })
        const made = budget("minted", body.properties.spendCentsPerDay)
        stored = [made]
        return json(200, made)
      }
      if (path.startsWith(BUDGET_PATH)) {
        const id = decodeURIComponent(path.slice(BUDGET_PATH.length))
        writes.push({ method, path: id, body })
        const held = stored.find((r) => r.id === id)
        if (method === "PATCH" && held) {
          held.properties.spendCentsPerDay = body.properties.spendCentsPerDay
          return json(200, held)
        }
        if (method === "DELETE") {
          stored = stored.filter((r) => r.id !== id)
          return new Response(null, { status: 204 })
        }
      }
      return json(404, { error: { code: "not_found", message: path } })
    })
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  function renderCap() {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    return render(
      <QueryClientProvider client={client}>
        <AgentSpendCap
          agentId={MOSS}
          name="Moss"
          declared={300}
          spend={{ usd: 2, complete: true, running: 0 }}
        />
      </QueryClientProvider>
    )
  }

  it("reads the one override naming the agent, by its reference", async () => {
    renderCap()
    await screen.findByText("US$3.00 in any 24 hours")
    const filter = JSON.parse(
      new URL(reads[0], "http://x").searchParams.get("filter")!
    )
    expect(filter.kinds).toEqual(["substrate.reamde.dev/llm/agentoverride"])
    expect(filter.properties).toEqual({ agent: { eq: MOSS_REF } })
  })

  it("holds the agent to its declared cap until you set your own", async () => {
    renderCap()
    expect(await screen.findByText("US$3.00 in any 24 hours")).toBeTruthy()
    expect(
      screen.getByText("Declared by the agent. A cap you set replaces it.")
    ).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Set a cap" }))
    fireEvent.change(screen.getByRole("textbox", { name: "Cap" }), {
      target: { value: "10" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0]).toEqual({
      method: "POST",
      path: "/api/v1/records",
      body: {
        kind: "substrate.reamde.dev/llm/agentoverride",
        properties: { agent: { ref: MOSS_REF }, spendCentsPerDay: 1000 },
      },
    })
    expect(await screen.findByText("US$10.00 in any 24 hours")).toBeTruthy()
    expect(
      screen.getByText("Set by you, in place of the US$3.00 it declares.")
    ).toBeTruthy()
  })

  it("changes your override in place and removes it", async () => {
    stored = [budget("moss", 150)]
    renderCap()
    expect(await screen.findByText("US$1.50 in any 24 hours")).toBeTruthy()
    // US$2 spent against the US$1.50 that holds.
    expect(screen.getByText("At the cap")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    const input = screen.getByRole("textbox", { name: "Cap" })
    expect((input as HTMLInputElement).value).toBe("1.50")
    fireEvent.change(input, { target: { value: "5" } })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0]).toEqual({
      method: "PATCH",
      path: "moss",
      body: { properties: { spendCentsPerDay: 500 } },
    })
    expect(await screen.findByText("US$5.00 in any 24 hours")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    fireEvent.click(screen.getByRole("button", { name: "Remove your cap" }))
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[1]).toEqual({
      method: "PATCH",
      path: "moss",
      body: { properties: { spendCentsPerDay: null } },
    })
    expect(await screen.findByText("US$3.00 in any 24 hours")).toBeTruthy()
  })

  it("reads the override again after a write that failed", async () => {
    stored = [budget("moss", 150)]
    renderCap()
    await screen.findByText("US$1.50 in any 24 hours")
    const before = reads.length
    failNext = true
    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    fireEvent.change(screen.getByRole("textbox", { name: "Cap" }), {
      target: { value: "5" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(reads.length).toBeGreaterThan(before))
    // The editor stays open with what was typed, to try again.
    expect(
      screen.getByRole<HTMLInputElement>("textbox", { name: "Cap" }).value
    ).toBe("5")
  })

  it("reads all imported overrides and avoids deleting another setting to repair duplicates", async () => {
    stored = [budget("a", 1000), budget("b", 900), budget("c", 100)]
    pageSize = 2
    renderCap()
    expect(await screen.findByText("US$1.00 in any 24 hours")).toBeTruthy()
    expect(reads).toHaveLength(2)
    expect(screen.getByText(/3 overrides name this agent/)).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Change" }).hasAttribute("disabled")
    ).toBe(true)
    expect(writes).toEqual([])
  })

  it("reads a server older than the kind as no override", async () => {
    unknownKind = true
    renderCap()
    expect(await screen.findByText("US$3.00 in any 24 hours")).toBeTruthy()
    expect(
      screen.getByText("Declared by the agent. A cap you set replaces it.")
    ).toBeTruthy()
  })
})
