// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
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

vi.mock("@tanstack/react-router", () => ({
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

import { MCPServersSection } from "@/components/providers/mcp-servers"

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
      allowedTools: ["search_*", "list_*", "get_*"],
      deniedTools: ["create_*", "delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "granola",
    label: "Granola",
    description: "Meeting notes and transcripts via Granola MCP.",
    transport: "streamablehttp",
    defaultURL: "https://mcp.granola.ai/mcp",
    toolPrefix: "granola",
    authType: "oauth2",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["list_*", "get_*"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "wiz",
    label: "Wiz",
    description: "Cloud security issues via Wiz MCP.",
    transport: "streamablehttp",
    defaultURL: "https://mcp.app.wiz.io",
    toolPrefix: "wiz",
    authType: "oauth2",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["list_*"],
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
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["query_*"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "notion",
    label: "Notion",
    description: "Pages and databases via Notion MCP.",
    transport: "streamablehttp",
    defaultURL: "https://mcp.notion.com/mcp",
    toolPrefix: "notion",
    authType: "oauth2",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["search_*"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "linear",
    label: "Linear",
    description: "Issues and projects via Linear MCP.",
    transport: "streamablehttp",
    defaultURL: "https://mcp.linear.app/mcp",
    toolPrefix: "linear",
    authType: "oauth2",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["list_*"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 20,
    },
  },
  {
    id: "custom",
    label: "Custom MCP server",
    description: "Connect any Streamable HTTP or SSE MCP server.",
    transport: "streamablehttp",
    authType: "bearer",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      timeoutSeconds: 20,
    },
  },
]

let records: SubstrateRecord[] = []

function mcpRecord(over: {
  id: string
  label: string
  preset: string
  status: string
  url?: string
  enabled?: boolean
  lastError?: string
  tools?: Array<{ name: string; description?: string }>
}): SubstrateRecord {
  return {
    id: over.id,
    kind: MCP_SERVER_KIND,
    version: 1,
    labels: {},
    createdAt: "2026-12-08T00:00:00Z",
    updatedAt: "2026-12-08T00:00:00Z",
    properties: {
      label: over.label,
      preset: over.preset,
      url: over.url ?? "https://mcp.example.com/mcp",
      transport: "streamablehttp",
      enabled: over.enabled ?? true,
      status: over.status,
      ...(over.lastError ? { lastError: over.lastError } : {}),
      auth: { type: "oauth2" },
      policy: { mode: "readonly" },
      discoveredTools: over.tools ?? [],
    },
  }
}

function renderSection(technical = false) {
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
      technicalDetails: technical,
    },
    busy: false,
    change: () => {},
    set: () => {},
  }
  render(
    <ConsolePreferencesContext.Provider value={prefs}>
      <QueryClientProvider client={client}>
        <MCPServersSection />
      </QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
}

beforeEach(() => {
  records = [
    mcpRecord({
      id: "srv-ashby",
      label: "Ashby",
      preset: "ashby",
      status: "connected",
      url: "https://mcp.ashbyhq.com/mcp/v1",
      tools: [{ name: "search_candidates" }, { name: "list_jobs" }],
    }),
    mcpRecord({
      id: "srv-wiz",
      label: "Wiz",
      preset: "wiz",
      status: "error",
      url: "https://mcp.app.wiz.io",
      lastError: "Token expired",
    }),
    mcpRecord({
      id: "srv-linear",
      label: "Linear",
      preset: "linear",
      status: "disabled",
      enabled: false,
      url: "https://mcp.linear.app/mcp",
    }),
    mcpRecord({
      id: "srv-custom",
      label: "Internal Docs",
      preset: "custom",
      status: "connected",
      url: "https://docs.internal.example/mcp",
      tools: [{ name: "read_doc" }],
    }),
  ]

  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString()
      if (url.endsWith("/api/v1/mcp/presets")) {
        return new Response(JSON.stringify({ items: PRESETS }), { status: 200 })
      }
      if (
        url.includes("/api/v1/records") &&
        decodeURIComponent(url).includes(MCP_SERVER_KIND)
      ) {
        return new Response(
          JSON.stringify({ records, hasMore: false, nextCursor: "" }),
          { status: 200 }
        )
      }
      return new Response("{}", { status: 200 })
    })
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("MCPServersSection", () => {
  it("lists all curated presets plus custom servers with standing pills and detail links", async () => {
    renderSection()
    await screen.findByText("Internal Docs", { selector: "a" })

    const addCustom = screen.getByRole("link", {
      name: /Add custom MCP server/i,
    })
    expect(addCustom.getAttribute("data-to")).toBe("/providers/mcp/new")

    const rows = screen
      .getAllByRole("listitem")
      .filter((el) => el.dataset.slot === "mcp-server-card")
    expect(rows).toHaveLength(7)

    const ashbyRow = screen
      .getByText("Ashby", { selector: "a" })
      .closest<HTMLElement>('[data-slot="mcp-server-card"]')!
    expect(within(ashbyRow).getByText("On")).toBeTruthy()
    expect(within(ashbyRow).getByText("2 tools · Read-only")).toBeTruthy()
    expect(
      within(ashbyRow)
        .getByText("Ashby", { selector: "a" })
        .getAttribute("data-to")
    ).toBe("/providers/mcp/$id")
    expect(
      JSON.parse(
        within(ashbyRow)
          .getByText("Ashby", { selector: "a" })
          .getAttribute("data-params")!
      )
    ).toEqual({ id: "srv-ashby" })

    const granolaRow = screen
      .getByText("Granola", { selector: "a" })
      .closest<HTMLElement>('[data-slot="mcp-server-card"]')!
    expect(within(granolaRow).getByText("Set up")).toBeTruthy()
    expect(
      within(granolaRow)
        .getByText("Granola", { selector: "a" })
        .getAttribute("data-to")
    ).toBe("/providers/mcp/new")
    expect(
      JSON.parse(
        within(granolaRow)
          .getByText("Granola", { selector: "a" })
          .getAttribute("data-search")!
      )
    ).toEqual({ preset: "granola" })

    const wizRow = screen
      .getByText("Wiz", { selector: "a" })
      .closest<HTMLElement>('[data-slot="mcp-server-card"]')!
    expect(within(wizRow).getByText("Needs attention")).toBeTruthy()
    expect(within(wizRow).getByText("Token expired")).toBeTruthy()

    const linearRow = screen
      .getByText("Linear", { selector: "a" })
      .closest<HTMLElement>('[data-slot="mcp-server-card"]')!
    expect(within(linearRow).getByText("Paused")).toBeTruthy()

    const customRow = screen
      .getByText("Internal Docs", { selector: "a" })
      .closest<HTMLElement>('[data-slot="mcp-server-card"]')!
    expect(within(customRow).getByText("1 tool · Read-only")).toBeTruthy()
  })

  it("filters rows by name, description, or id and restores them on clear", async () => {
    renderSection(true)
    await screen.findByText("Internal Docs", { selector: "a" })

    const filter = screen.getByRole("searchbox", { name: "Filter MCP servers" })
    fireEvent.change(filter, { target: { value: "srv-custom" } })

    expect(screen.getByText("Internal Docs", { selector: "a" })).toBeTruthy()
    expect(screen.queryByText("Ashby", { selector: "a" })).toBeNull()

    fireEvent.change(filter, { target: { value: "nonexistent" } })
    expect(screen.getByText('No MCP servers match "nonexistent".')).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Clear filter" }))
    expect(screen.getByText("Ashby", { selector: "a" })).toBeTruthy()
  })
})
