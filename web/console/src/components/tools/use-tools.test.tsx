// @vitest-environment jsdom
/** Tools list skips per-tool `count=1` message scans when loading all tools;
 * individual tool detail pages (`only` set) still count calls once. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { useTools } from "./use-tools"

function Harness({ only }: { only?: string }) {
  const model = useTools(only)
  return (
    <div data-testid="state">
      {model.isPending ? "pending" : String(model.tools.length)}
    </div>
  )
}

function stubToolFetch() {
  return vi.fn(async (input: string) => {
    const url = new URL(String(input), "http://localhost")
    if (url.pathname === "/api/v1/records") {
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
        kinds?: string[]
      }
      if (filter.kinds?.includes("substrate.reamde.dev/core/function")) {
        return new Response(
          JSON.stringify({
            records: [
              {
                id: "ada.example.com/prep/scan",
                kind: "substrate.reamde.dev/core/function",
                version: 1,
                properties: {
                  runtime: "python",
                  description: "Scans playbooks.",
                },
              },
            ],
          }),
          { status: 200 }
        )
      }
      if (filter.kinds?.includes("substrate.reamde.dev/core/agent")) {
        return new Response(
          JSON.stringify({
            records: [
              {
                id: "ada.example.com/prep/helper",
                kind: "substrate.reamde.dev/core/agent",
                version: 1,
                properties: {
                  tools: [
                    {
                      function: {
                        ref: "substrate.reamde.dev/core/function/ada.example.com/prep/scan",
                      },
                      name: "scan",
                    },
                  ],
                },
              },
            ],
          }),
          { status: 200 }
        )
      }
    }
    return new Response(JSON.stringify({ records: [], items: [] }), {
      status: 200,
    })
  })
}

describe("useTools usage count gating", () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it("omits count=1 llm/message scans when loading the full tools list", async () => {
    const fetchMock = stubToolFetch()
    vi.stubGlobal("fetch", fetchMock)
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const { getByTestId } = render(
      <QueryClientProvider client={client}>
        <Harness />
      </QueryClientProvider>
    )
    await waitFor(() => expect(getByTestId("state").textContent).toBe("1"))
    const countScans = fetchMock.mock.calls.filter(([url]) =>
      String(url).includes("count=1")
    )
    expect(countScans).toHaveLength(0)
  })

  it("queries count=1 usage once when scoped to a single tool", async () => {
    const fetchMock = stubToolFetch()
    vi.stubGlobal("fetch", fetchMock)
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <Harness only="ada.example.com/prep/scan" />
      </QueryClientProvider>
    )
    await waitFor(() => {
      const countScans = fetchMock.mock.calls.filter(([url]) =>
        String(url).includes("count=1")
      )
      expect(countScans).toHaveLength(1)
    })
  })
})
