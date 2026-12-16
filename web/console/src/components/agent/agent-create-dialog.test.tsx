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

import { AgentCreateDialog } from "./agent-create-dialog"
import { AGENT_KIND, LLM_MODEL_KIND, PACKAGE_KIND } from "@/lib/core-kinds"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function stubApi({
  packages = [],
  agents = [],
  onApply,
}: {
  packages?: unknown[]
  agents?: unknown[]
  onApply?: (docs: Array<Record<string, unknown>>) => void
} = {}) {
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      if (url.pathname.endsWith("/.well-known/substrate/server.json")) {
        return Response.json({ features: [{ name: "agents", revision: 12 }] })
      }
      if (url.pathname.endsWith("/api/v1/operator/defaults")) {
        return new Response(null, { status: 404 })
      }
      if (
        url.pathname.endsWith("/api/v1/vocabulary/apply") &&
        init?.method === "POST"
      ) {
        const body = JSON.parse(String(init.body)) as {
          documents: Array<Record<string, unknown>>
        }
        onApply?.(body.documents)
        return Response.json({ records: [] })
      }
      if (url.pathname.endsWith("/api/v1/records")) {
        const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
          kinds?: string[]
        }
        const kind = filter.kinds?.[0]
        if (kind === PACKAGE_KIND)
          return Response.json({ records: packages, head: 1 })
        if (kind === AGENT_KIND)
          return Response.json({ records: agents, head: 1 })
        if (kind === LLM_MODEL_KIND) {
          return Response.json({
            records: [
              {
                id: "m-sonnet",
                kind: LLM_MODEL_KIND,
                properties: {
                  provider: {
                    ref: "substrate.reamde.dev/llm/provider/anthropic",
                  },
                  model: "claude-sonnet",
                  label: "Claude Sonnet",
                },
                version: 1,
                createdAt: "2026-12-01T00:00:00Z",
                updatedAt: "2026-12-01T00:00:00Z",
              },
            ],
            head: 1,
          })
        }
        if (kind === "substrate.reamde.dev/llm/provider") {
          return Response.json({
            records: [
              {
                id: "anthropic",
                kind: "substrate.reamde.dev/llm/provider",
                properties: {
                  name: "Anthropic",
                  wire: "anthropic",
                  apiKey: "set",
                },
                version: 1,
                createdAt: "2026-12-01T00:00:00Z",
                updatedAt: "2026-12-01T00:00:00Z",
              },
            ],
            head: 1,
          })
        }
      }
      return Response.json({ records: [], head: 1 })
    }
  )
}

function renderDialog(
  props: Partial<React.ComponentProps<typeof AgentCreateDialog>> = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <AgentCreateDialog open onOpenChange={() => {}} {...props} />
    </QueryClientProvider>
  )
}

describe("AgentCreateDialog", () => {
  it("creates a missing core/package alongside a new local coding agent", async () => {
    let applied: Array<Record<string, unknown>> = []
    const onCreated = vi.fn()
    stubApi({ onApply: (docs) => (applied = docs) })

    renderDialog({ onCreated })
    await waitFor(() =>
      expect(screen.getByLabelText<HTMLSelectElement>("Model").value).toBe(
        "m-sonnet"
      )
    )

    fireEvent.change(screen.getByLabelText("Package"), {
      target: { value: "custom" },
    })
    fireEvent.change(screen.getByLabelText("Agent name"), {
      target: { value: "reviewer" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Create agent" }))

    await waitFor(() =>
      expect(onCreated).toHaveBeenCalledWith("~/custom/reviewer")
    )
    expect(applied).toHaveLength(2)
    expect(applied[0]).toEqual({
      kind: PACKAGE_KIND,
      metadata: { id: "~/custom" },
      data: { authority: "~", package: "custom" },
    })
    expect(applied[1]).toMatchObject({
      kind: AGENT_KIND,
      metadata: { id: "~/custom/reviewer" },
      data: {
        authority: "~",
        package: "custom",
        purpose: "primary",
        runsOn: [{ ref: `${LLM_MODEL_KIND}/m-sonnet` }],
        params: { reasoningEffort: "medium" },
      },
    })
  })

  it("skips creating core/package when it already exists and enforces unique lowercase slugs", async () => {
    let applied: Array<Record<string, unknown>> = []
    const onCreated = vi.fn()
    stubApi({
      packages: [
        {
          id: "~/custom",
          kind: PACKAGE_KIND,
          properties: { authority: "~", package: "custom" },
          version: 1,
          createdAt: "2026-12-01T00:00:00Z",
          updatedAt: "2026-12-01T00:00:00Z",
        },
      ],
      agents: [
        {
          id: "~/custom/taken",
          kind: AGENT_KIND,
          properties: {},
          version: 1,
          createdAt: "2026-12-01T00:00:00Z",
          updatedAt: "2026-12-01T00:00:00Z",
        },
      ],
      onApply: (docs) => (applied = docs),
    })

    renderDialog({ onCreated })
    await waitFor(() =>
      expect(screen.getByLabelText<HTMLSelectElement>("Model").value).toBe(
        "m-sonnet"
      )
    )

    fireEvent.change(screen.getByLabelText("Agent name"), {
      target: { value: "Bad-Slug" },
    })
    expect(screen.getByRole("alert").textContent).toContain("lowercase")
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: "Create agent",
      }).disabled
    ).toBe(true)

    fireEvent.change(screen.getByLabelText("Agent name"), {
      target: { value: "taken" },
    })
    expect(screen.getByRole("alert").textContent).toContain("already exists")

    fireEvent.change(screen.getByLabelText("Agent name"), {
      target: { value: "fresh" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Create agent" }))

    await waitFor(() =>
      expect(onCreated).toHaveBeenCalledWith("~/custom/fresh")
    )
    expect(applied).toHaveLength(1)
    expect(applied[0].kind).toBe(AGENT_KIND)
  })

  it("duplicates an existing agent while stripping managed metadata keys", async () => {
    let applied: Array<Record<string, unknown>> = []
    const onCreated = vi.fn()
    stubApi({ onApply: (docs) => (applied = docs) })

    renderDialog({
      source: {
        id: "substrate.reamde.dev/assistant/coder",
        kind: AGENT_KIND,
        version: 42,
        createdAt: "2026-12-01T00:00:00Z",
        updatedAt: "2026-12-01T00:00:00Z",
        properties: {
          authority: "substrate.reamde.dev",
          package: "assistant",
          version: 38,
          declaredBy: { ref: "substrate.reamde.dev/core/actor/sys" },
          description: "Coder agent",
          prompt: "Write tested code.",
          purpose: "primary",
          runsOn: [{ ref: `${LLM_MODEL_KIND}/m-sonnet` }],
          params: { reasoningEffort: "high" },
          permissions: { reads: { kinds: ["*"] }, writes: ["*"] },
        },
        labels: {},
      },
      onCreated,
    })

    await waitFor(() =>
      expect(screen.getByText(/Duplicate Coder/i)).toBeTruthy()
    )
    expect(screen.getByLabelText<HTMLInputElement>("Agent name").value).toBe(
      "codercopy"
    )
    fireEvent.click(screen.getByRole("button", { name: "Create copy" }))

    await waitFor(() =>
      expect(onCreated).toHaveBeenCalledWith("~/custom/codercopy")
    )
    const doc = applied.find((d) => d.kind === AGENT_KIND)
    expect(doc).toBeTruthy()
    const data = doc?.data as Record<string, unknown>
    expect(data.version).toBeUndefined()
    expect(data.declaredBy).toBeUndefined()
    expect(data.description).toBe("Coder agent")
    expect(data.prompt).toBe("Write tested code.")
    expect(data.params).toEqual({ reasoningEffort: "high" })
  })
})
