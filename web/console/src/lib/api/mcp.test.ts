// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest"

import { deleteMCPServer, refreshMCPServer, startMCPOAuth } from "./mcp"

afterEach(() => {
  vi.unstubAllGlobals()
})

describe("mcp api", () => {
  it("refreshes a configured mcp server", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          id: "srv-1",
          status: "connected",
          toolCount: 2,
          tools: [{ name: "list_issues" }, { name: "get_issue" }],
        }),
        { status: 200 }
      )
    )
    vi.stubGlobal("fetch", fetchMock)

    const out = await refreshMCPServer("srv-1")
    expect(out.status).toBe("connected")
    expect(out.toolCount).toBe(2)
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe(
      "/api/v1/mcp/servers/srv-1/refresh"
    )
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST" })
  })

  it("starts oauth for an mcp server", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(
        new Response(
          JSON.stringify({ authorizeURL: "https://mcp.example.com/auth" }),
          { status: 200 }
        )
      )
    vi.stubGlobal("fetch", fetchMock)

    const out = await startMCPOAuth("srv-1")
    expect(out.authorizeURL).toBe("https://mcp.example.com/auth")
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe(
      "/api/v1/mcp/servers/srv-1/oauth/start?pair=0"
    )
  })

  it("deletes an mcp server record", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal("fetch", fetchMock)

    await deleteMCPServer("srv-1")
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe(
      "/api/v1/substrate.reamde.dev/llm/mcpserver/srv-1"
    )
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "DELETE" })
  })
})
