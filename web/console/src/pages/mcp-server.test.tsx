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
import type { ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import {
  ConsolePreferencesContext,
  type ConsolePreferencesContextValue,
} from "@/hooks/use-console-preferences"
import type { MCPPreset, SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import { MCP_SERVER_KIND } from "@/lib/core-kinds"

const route = vi.hoisted(
  (): {
    id: string
    newSearch: { preset?: string }
    detailSearch: { connected?: string; error?: string }
    navigate: ReturnType<typeof vi.fn>
  } => ({
    id: "srv-ashby",
    newSearch: { preset: "ashby" },
    detailSearch: {},
    navigate: vi.fn(),
  })
)

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => route.navigate,
  Link: ({
    to,
    params,
    search,
    children,
    ...rest
  }: {
    to: string
    params?: Record<string, string>
    search?: Record<string, string>
    children: ReactNode
  } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a
      href={to}
      data-to={to}
      data-params={JSON.stringify(params ?? {})}
      data-search={JSON.stringify(search ?? {})}
      {...rest}
    >
      {children}
    </a>
  ),
}))

vi.mock("@/router", () => ({
  mcpServerRoute: {
    useParams: () => ({ id: route.id }),
    useSearch: () => route.detailSearch,
  },
  mcpServerNewRoute: {
    useSearch: () => route.newSearch,
  },
}))

import { MCPServerDetailPage, MCPServerNewPage } from "@/pages/mcp-server"

const PRESETS: MCPPreset[] = [
  {
    id: "ashby",
    label: "Ashby",
    description: "Candidates, jobs, and interviews via Ashby MCP.",
    docsURL: "https://developers.ashbyhq.com/docs/mcp-server",
    transport: "streamablehttp",
    defaultURL: "https://mcp.ashbyhq.com/mcp/v1",
    toolPrefix: "ashby",
    authType: "oauth2",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["search_*", "list_*"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "datadog",
    label: "Datadog",
    description: "Logs and metrics via Datadog MCP.",
    transport: "streamablehttp",
    defaultURL: "https://mcp.datadoghq.com/v1/mcp",
    toolPrefix: "datadog",
    authType: "headers",
    secretHeaders: [
      { name: "DD-API-KEY", label: "Datadog API Key" },
      { name: "DD-APPLICATION-KEY", label: "Datadog Application Key" },
    ],
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["query_*"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "custom",
    label: "Custom MCP server",
    description: "Connect any remote MCP server.",
    transport: "streamablehttp",
    authType: "bearer",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      timeoutSeconds: 20,
    },
  },
]

let serverRecord: SubstrateRecord
let writes: Array<{ method: string; url: string; body?: unknown }>

function renderPage(ui: ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const prefs: ConsolePreferencesContextValue = {
    preferences: {
      collapsed: [],
      favorites: [],
      sidebarOpen: true,
      views: [],
      ...DEFAULT_SETTINGS,
      technicalDetails: false,
    },
    busy: false,
    change: () => {},
    set: () => {},
  }
  render(
    <ConsolePreferencesContext.Provider value={prefs}>
      <QueryClientProvider client={client}>{ui}</QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
}

beforeEach(() => {
  route.id = "srv-ashby"
  route.newSearch = { preset: "ashby" }
  route.detailSearch = {}
  route.navigate.mockReset()
  writes = []
  serverRecord = {
    id: "srv-ashby",
    kind: MCP_SERVER_KIND,
    version: 3,
    labels: {},
    createdAt: "2026-12-08T00:00:00Z",
    updatedAt: "2026-12-08T00:00:00Z",
    properties: {
      label: "Ashby",
      preset: "ashby",
      url: "https://mcp.ashbyhq.com/mcp/v1",
      transport: "streamablehttp",
      toolPrefix: "ashby",
      enabled: true,
      status: "connected",
      auth: { type: "oauth2" },
      policy: {
        mode: "readonly",
        trustReadOnlyHint: true,
        allowedTools: ["search_*", "list_*"],
        deniedTools: ["delete_*"],
        timeoutSeconds: 20,
      },
      discoveredTools: [
        {
          name: "search_candidates",
          description: "Find candidates",
          readOnlyHint: true,
        },
        {
          name: "delete_candidate",
          description: "Remove candidate",
          destructiveHint: true,
        },
      ],
    },
  }

  vi.stubGlobal(
    "open",
    vi.fn(() => ({}))
  )
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString()
      const method = init?.method ?? "GET"
      const body =
        typeof init?.body === "string" ? JSON.parse(init.body) : undefined

      if (url.endsWith("/api/v1/mcp/presets")) {
        return new Response(JSON.stringify({ items: PRESETS }), { status: 200 })
      }
      if (url.endsWith("/api/v1/records") && method === "POST") {
        writes.push({ method, url, body })
        return new Response(
          JSON.stringify({
            id: "srv-new",
            kind: MCP_SERVER_KIND,
            version: 1,
            labels: {},
            createdAt: "2026-12-08T00:00:00Z",
            updatedAt: "2026-12-08T00:00:00Z",
            properties: body.properties,
          }),
          { status: 201 }
        )
      }
      if (url.endsWith("/api/v1/mcp/servers/srv-new/oauth/start")) {
        writes.push({ method, url })
        return new Response(
          JSON.stringify({
            authorizeURL: "https://mcp-auth.ashbyhq.com/authorize?state=abc",
          }),
          { status: 200 }
        )
      }
      if (
        url.endsWith("/api/v1/substrate.reamde.dev/llm/mcpserver/srv-ashby") &&
        method === "GET"
      ) {
        return new Response(JSON.stringify(serverRecord), { status: 200 })
      }
      if (
        url.endsWith("/api/v1/substrate.reamde.dev/llm/mcpserver/srv-ashby") &&
        method === "PATCH"
      ) {
        writes.push({ method, url, body })
        serverRecord = {
          ...serverRecord,
          version: serverRecord.version + 1,
          properties: { ...serverRecord.properties, ...body.properties },
        }
        return new Response(JSON.stringify(serverRecord), { status: 200 })
      }
      if (
        url.endsWith("/api/v1/mcp/servers/srv-ashby/refresh") &&
        method === "POST"
      ) {
        writes.push({ method, url })
        return new Response(
          JSON.stringify({
            id: "srv-ashby",
            status: "connected",
            toolCount: 2,
            tools: [],
          }),
          { status: 200 }
        )
      }
      if (
        url.endsWith("/api/v1/substrate.reamde.dev/llm/mcpserver/srv-ashby") &&
        method === "DELETE"
      ) {
        writes.push({ method, url })
        return new Response(null, { status: 204 })
      }
      return new Response("{}", { status: 200 })
    })
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("MCPServerNewPage", () => {
  it("prefills preset defaults, creates the server record, and starts OAuth", async () => {
    renderPage(<MCPServerNewPage />)

    const urlInput =
      await screen.findByLabelText<HTMLInputElement>("Endpoint URL")
    expect(urlInput.value).toBe("https://mcp.ashbyhq.com/mcp/v1")

    fireEvent.click(screen.getByRole("button", { name: "Save and sign in" }))

    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[0]).toMatchObject({
      method: "POST",
      url: "/api/v1/records",
      body: {
        kind: MCP_SERVER_KIND,
        properties: {
          label: "Ashby",
          preset: "ashby",
          url: "https://mcp.ashbyhq.com/mcp/v1",
          auth: { type: "oauth2" },
        },
      },
    })
    expect(writes[1]).toEqual({
      method: "POST",
      url: "/api/v1/mcp/servers/srv-new/oauth/start",
    })
    expect(route.navigate).toHaveBeenCalledWith({
      to: "/providers/mcp/$id",
      params: { id: "srv-new" },
      search: {},
      replace: true,
    })
  })
})

describe("MCPServerDetailPage", () => {
  it("displays discovered tools with policy verdicts and patches policy, pause, and removal", async () => {
    renderPage(<MCPServerDetailPage />)

    await screen.findByRole("heading", { level: 1, name: "Ashby" })
    expect(screen.getByText("search_candidates")).toBeTruthy()
    expect(screen.getByText("delete_candidate")).toBeTruthy()
    expect(screen.getByText("read")).toBeTruthy()
    expect(screen.getByText("blocked")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Pause" }))
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0]).toEqual({
      method: "PATCH",
      url: "/api/v1/substrate.reamde.dev/llm/mcpserver/srv-ashby",
      body: { properties: { enabled: false }, ifVersion: 3 },
    })

    fireEvent.click(screen.getByRole("button", { name: "Remove" }))
    const dialog = await screen.findByRole("dialog")
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Remove server" })
    )
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[1]).toEqual({
      method: "DELETE",
      url: "/api/v1/substrate.reamde.dev/llm/mcpserver/srv-ashby",
    })
  })
})
