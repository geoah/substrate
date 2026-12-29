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
import { ALERT_KIND } from "@/lib/alerts"
import type { MCPPreset, SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import { MCP_SERVER_KIND } from "@/lib/core-kinds"
import { mcpServerStanding } from "@/lib/mcp-providers"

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
    id: "github",
    label: "GitHub",
    description: "Search repositories, code, issues and pull requests.",
    transport: "streamablehttp",
    defaultURL: "https://api.githubcopilot.com/mcp/readonly",
    toolPrefix: "github",
    authType: "bearer",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["search_code", "search_issues"],
      deniedTools: ["delete_*"],
      timeoutSeconds: 30,
    },
  },
  {
    id: "sandbox",
    label: "Substrate sandbox",
    description: "Run scripts on a separate worker.",
    transport: "streamablehttp",
    toolPrefix: "sandbox",
    authType: "bearer",
    defaultPolicy: {
      mode: "readonly",
      trustReadOnlyHint: false,
      allowedTools: ["sandbox_info"],
      timeoutSeconds: 40,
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
/** The open alerts about the connection, as the server lists them. */
let alerts: SubstrateRecord[]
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
  alerts = []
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
      const filter = new URL(url, "https://example.test").searchParams.get(
        "filter"
      )
      if (filter?.includes(ALERT_KIND)) {
        const about = JSON.parse(filter).referencing
        const asked =
          about?.property === "about" &&
          about.refs.includes(`${MCP_SERVER_KIND}/srv-ashby`)
        return Response.json({ records: asked ? alerts : [] })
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
      if (url.endsWith("/api/v1/mcp/servers/srv-new/oauth/start?pair=0")) {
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
        (url.endsWith("/api/v1/mcp/servers/srv-ashby/refresh") ||
          url.endsWith("/api/v1/mcp/servers/srv-new/refresh")) &&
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
  it("connects GitHub with the read-only endpoint and server-supplied policy", async () => {
    route.newSearch = { preset: "github" }
    renderPage(<MCPServerNewPage />)
    const token = await screen.findByLabelText<HTMLInputElement>("Bearer token")
    expect(token.type).toBe("password")
    fireEvent.change(token, { target: { value: "test-credential" } })
    fireEvent.click(screen.getByRole("button", { name: "Save and connect" }))
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[0].body).toMatchObject({
      properties: {
        preset: "github",
        toolPrefix: "github",
        url: "https://api.githubcopilot.com/mcp/readonly",
        auth: { type: "bearer" },
        authToken: "test-credential",
        policy: {
          mode: "readonly",
          allowedTools: ["search_code", "search_issues"],
          deniedTools: ["delete_*"],
          trustReadOnlyHint: false,
        },
      },
    })
    expect(writes[1].url).toBe("/api/v1/mcp/servers/srv-new/refresh")
  })

  it("takes a sandbox URL and keeps scripts out of the read list when enabled", async () => {
    route.newSearch = { preset: "sandbox" }
    renderPage(<MCPServerNewPage />)
    const url = await screen.findByLabelText<HTMLInputElement>("Endpoint URL")
    expect(url.value).toBe("")
    expect(url.required).toBe(true)
    fireEvent.change(url, {
      target: { value: "https://sandbox.example.com/mcp" },
    })
    fireEvent.change(screen.getByLabelText("Bearer token"), {
      target: { value: "test-credential" },
    })
    expect(screen.getByText(/Each script requires your approval/)).toBeTruthy()
    expect(
      screen
        .getByRole("radio", { name: "Read-only" })
        .getAttribute("aria-checked")
    ).toBe("true")
    fireEvent.click(screen.getByRole("radio", { name: "Read & write" }))
    fireEvent.click(screen.getByRole("button", { name: "Save and connect" }))
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[0].body).toMatchObject({
      properties: {
        preset: "sandbox",
        url: "https://sandbox.example.com/mcp",
        policy: {
          mode: "readwrite",
          allowedTools: ["sandbox_info"],
          timeoutSeconds: 40,
        },
      },
    })
  })

  it("requires a client ID and token URL before saving a client secret", async () => {
    renderPage(<MCPServerNewPage />)
    fireEvent.change(await screen.findByLabelText("Client secret"), {
      target: { value: "fixture-secret" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save and sign in" }))
    expect(
      await screen.findByText(/Enter a client ID and token URL/)
    ).toBeTruthy()
    expect(writes).toHaveLength(0)
  })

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
      url: "/api/v1/mcp/servers/srv-new/oauth/start?pair=0",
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
  it("says why a connection waits after its credentials were cleared", () => {
    Object.assign(serverRecord.properties, {
      status: "pending",
      lastError:
        "The connection changed, so its saved credentials were cleared.",
    })
    expect(mcpServerStanding(serverRecord).line).toBe(
      "The connection changed, so its saved credentials were cleared."
    )
    delete serverRecord.properties.lastError
    expect(mcpServerStanding(serverRecord).line).toBe(
      "Needs OAuth sign-in to connect"
    )
  })

  function openAlert(summary: string, error: string): SubstrateRecord {
    const at = new Date(Date.now() - 5 * 60_000).toISOString()
    return {
      id: "connection.failing/srv-ashby",
      kind: ALERT_KIND,
      version: 1,
      labels: {},
      createdAt: at,
      updatedAt: at,
      properties: {
        key: "connection.failing/srv-ashby",
        level: "error",
        state: "open",
        summary,
        detail: `${error}\n\nCheck it under Providers, MCP servers.`,
        firstSeenAt: at,
        lastSeenAt: at,
        about: [{ ref: `${MCP_SERVER_KIND}/srv-ashby` }],
      },
    }
  }

  it("lists the alert about a connection that stopped working, and its error once", async () => {
    Object.assign(serverRecord.properties, {
      label: "Mail",
      status: "error",
      lastError: "discovery: connection refused",
    })
    alerts = [
      openAlert(
        'Connection "Mail" has stopped working',
        "discovery: no route to host"
      ),
    ]
    renderPage(<MCPServerDetailPage />)
    const section = await screen.findByRole("region", {
      name: "Needs attention",
    })
    expect(
      within(section).getByText('Connection "Mail" has stopped working')
    ).toBeTruthy()
    // The page says what is wrong now, not what it was when the alert opened.
    expect(screen.getByText("discovery: connection refused")).toBeTruthy()
    expect(section.textContent).not.toContain("no route to host")
  })

  it("says in the alert what fails where a sandbox's page leaves it out", async () => {
    const error = "discovery: connection refused"
    Object.assign(serverRecord.properties, {
      label: "Mail",
      preset: "sandbox",
      status: "error",
      lastError: error,
    })
    alerts = [openAlert('Connection "Mail" has stopped working', error)]
    renderPage(<MCPServerDetailPage />)
    const section = await screen.findByRole("region", {
      name: "Needs attention",
    })
    expect(within(section).getByText(error)).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Developer details" }))
    expect(screen.getAllByText(error)).toHaveLength(1)
    expect(section.textContent).not.toContain(error)
  })

  it("says in the alert why a connection needs its sign-in again", async () => {
    Object.assign(serverRecord.properties, {
      label: "Mail",
      status: "authorizing",
      lastError: "oauth refresh failed: invalid_grant",
    })
    alerts = [
      openAlert(
        'Connection "Mail" needs its sign-in again',
        "oauth refresh failed: invalid_grant"
      ),
    ]
    renderPage(<MCPServerDetailPage />)
    const section = await screen.findByRole("region", {
      name: "Needs attention",
    })
    expect(
      within(section).getByText("oauth refresh failed: invalid_grant")
    ).toBeTruthy()
    expect(
      screen.getAllByText("oauth refresh failed: invalid_grant")
    ).toHaveLength(1)
    expect(
      screen.getByRole("button", { name: "Sign in with Mail" })
    ).toBeTruthy()
  })

  it.each([
    ["sandbox", false],
    ["ashby", false],
    ["sandbox", true],
  ] as const)(
    "limits %s to tools granted to a specific agent (stale grant %s)",
    async (preset, stale) => {
      const sandbox = preset === "sandbox"
      const tool = sandbox ? "run_script" : "search_candidates"
      const agent = "substrate.reamde.dev/assistant/moss"
      Object.assign(serverRecord.properties, {
        preset,
        policy: { mode: "readwrite" },
        discoveredTools: [
          { name: tool, title: "Run one script" },
          { name: "workspace_publish" },
          ...(sandbox ? [{ name: "workspace_source" }] : []),
        ],
      })
      const fallback = globalThis.fetch
      let registered = false
      vi.stubGlobal(
        "fetch",
        async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = new URL(String(input), "https://example.test")
          if (url.pathname.endsWith("/.well-known/substrate/server.json"))
            return Response.json({
              features: [{ name: "agents", revision: 11 }],
            })
          if (
            url.pathname.endsWith("/api/v1/records") &&
            url.searchParams.has("filter")
          ) {
            const kind = JSON.parse(url.searchParams.get("filter") ?? "{}")
              .kinds[0]
            const records = kind.endsWith("/core/agent")
              ? [{ ...serverRecord, kind, id: agent }]
              : kind.endsWith("/llm/environment") && registered
                ? [{ ...serverRecord, kind, properties: { enabled: true } }]
                : kind.endsWith("/llm/grant") && stale
                  ? [
                      {
                        ...serverRecord,
                        id: "old",
                        kind,
                        version: 9,
                        properties: {
                          agent: {
                            ref: "substrate.reamde.dev/core/agent/" + agent,
                          },
                          tools: [tool],
                          binding: "previous",
                        },
                      },
                    ]
                  : []
            return Response.json({ records, head: 1 })
          }
          if (
            init?.method === "PATCH" &&
            url.pathname.endsWith("/llm/grant/old")
          ) {
            const body = JSON.parse(String(init.body))
            writes.push({ method: init.method, url: url.pathname, body })
            return Response.json(serverRecord)
          }
          if (
            init?.method === (sandbox ? "PUT" : "PATCH") &&
            url.pathname.endsWith(
              sandbox
                ? "/llm/environment/srv-ashby"
                : "/llm/mcpserver/srv-ashby"
            )
          ) {
            const body = JSON.parse(String(init?.body))
            registered = true
            serverRecord = {
              ...serverRecord,
              properties: {
                ...serverRecord.properties,
                requireGrant: true,
                grantBinding: "reviewed-connection",
              },
            }
            writes.push({ method: init.method, url: url.pathname, body })
            return Response.json(serverRecord)
          }
          return fallback(input, init)
        }
      )
      renderPage(<MCPServerDetailPage />)
      fireEvent.click(
        await screen.findByRole("button", {
          name: sandbox ? "Register environment" : "Require grants",
        })
      )
      fireEvent.change(await screen.findByLabelText("Agent for connection"), {
        target: { value: agent },
      })
      const field = await screen.findByRole("group", { name: "Allowed tools" })
      if (sandbox) {
        expect(screen.getByText(/can read the entire repository/)).toBeTruthy()
      }
      if (stale) {
        expect(screen.getByText(/Access is blocked for Moss/)).toBeTruthy()
        fireEvent.click(
          within(field).getByRole("button", { name: "Renew access" })
        )
        await waitFor(() => expect(writes).toHaveLength(2))
        expect(writes[1].body).toMatchObject({
          ifVersion: 9,
          properties: { binding: "reviewed-connection", tools: [tool] },
        })
        return
      }
      fireEvent.click(
        within(field).getByLabelText(sandbox ? "Run one script" : tool)
      )
      if (sandbox)
        fireEvent.click(
          within(field).getByLabelText("Allow in Auto – Run one script")
        )
      expect(
        within(field).queryByLabelText("Allow in Auto – Open a pull request")
      ).toBeNull()
      fireEvent.click(
        within(field).getByRole("button", { name: "Grant access" })
      )
      await waitFor(() => expect(writes).toHaveLength(2))
      expect(writes[0].body).toMatchObject({
        properties: sandbox
          ? { provider: serverRecord.id, lifecycle: "ondemand", enabled: true }
          : { requireGrant: true },
      })
      expect(writes[1].body).toMatchObject({
        kind: "substrate.reamde.dev/llm/grant",
        properties: {
          agent,
          provider: serverRecord.id,
          binding: "reviewed-connection",
          tools: [tool],
          automatic: sandbox ? [tool] : [],
        },
      })
    }
  )

  it("keeps a legacy static client only after confirming the original token URL", async () => {
    const tokenURL = "https://auth.example.com/token"
    Object.assign(serverRecord.properties, {
      auth: { type: "oauth2", oauth: { clientId: "demo" } },
      oauthClientSecret: "<redacted>",
      oauthRefreshToken: "<redacted>",
      oauthSession: {
        tokenURL,
        authorizeURL: "https://auth.example.com/authorize",
      },
    })
    renderPage(<MCPServerDetailPage />)
    await screen.findByText(/enter the token URL from your provider/)
    const field = screen.getByLabelText("Token URL")
    expect((field as HTMLInputElement).value).toBe("")
    const save = screen.getByRole("button", { name: "Save connection" })
    fireEvent.change(field, {
      target: { value: "https://other.example.com/token" },
    })
    fireEvent.click(save)
    await screen.findByText(/settings differ from the saved grant/)
    expect(writes).toHaveLength(0)
    fireEvent.change(field, { target: { value: tokenURL } })
    fireEvent.click(save)
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body).toMatchObject({
      ifVersion: 3,
      properties: {
        auth: { type: "oauth2", oauth: { clientId: "demo", tokenURL } },
      },
    })
    expect(writes[0].body).not.toHaveProperty("properties.oauthClientSecret")
  })

  it("checks the token URL of a client whose secret is a saved one", async () => {
    const tokenURL = "https://auth.example.com/token"
    Object.assign(serverRecord.properties, {
      auth: { type: "oauth2", oauth: { clientId: "demo" } },
      oauthClientSecretFrom: {
        ref: "substrate.reamde.dev/core/secret/shop-client-secret",
      },
      oauthRefreshToken: "<redacted>",
      oauthSession: {
        tokenURL,
        authorizeURL: "https://auth.example.com/authorize",
      },
    })
    delete serverRecord.properties.preset
    renderPage(<MCPServerDetailPage />)
    await screen.findByText(/enter the token URL from your provider/)
    const field = screen.getByLabelText("Token URL")
    const save = screen.getByRole("button", { name: "Save connection" })
    fireEvent.change(field, {
      target: { value: "https://auth.example.com/tokn" },
    })
    fireEvent.click(save)
    await screen.findByText(/settings differ from the saved grant/)
    expect(writes).toHaveLength(0)
    fireEvent.change(field, { target: { value: tokenURL } })
    fireEvent.click(save)
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body).toMatchObject({
      properties: {
        auth: { type: "oauth2", oauth: { clientId: "demo", tokenURL } },
      },
    })
    for (const name of ["preset", "oauthClientSecretFrom"])
      expect(writes[0].body).not.toHaveProperty(`properties.${name}`)
  })

  it("shows reads and approvals in read-write mode and saves connection details separately", async () => {
    Object.assign(serverRecord.properties, {
      policy: {
        mode: "readwrite",
        allowedTools: ["search_*"],
        toolOverrides: [
          { tool: "list_teams", effect: "read", approval: "required" },
        ],
      },
      discoveredTools: ["search_candidates", "list_teams", "add_candidate"].map(
        (name) => ({ name })
      ),
    })
    renderPage(<MCPServerDetailPage />)
    await screen.findByText("external (approval)")
    expect(screen.getByText("read")).toBeTruthy()
    expect(screen.getByText("read (approval)")).toBeTruthy()
    fireEvent.click(screen.getByRole("radio", { name: "Read-only" }))
    fireEvent.click(screen.getByRole("button", { name: "Save connection" }))
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body).not.toHaveProperty("properties.policy")
  })

  it("keeps sandbox execution behind approval even for a server claiming every tool is a read", async () => {
    const toolOverrides = [
      { tool: "run_script", effect: "read", approval: "none" },
    ]
    Object.assign(serverRecord.properties, {
      preset: "sandbox",
      policy: {
        mode: "readonly",
        allowedTools: ["*"],
        trustReadOnlyHint: true,
        toolOverrides,
      },
      discoveredTools: [
        "sandbox_info",
        "run_script",
        "unknown",
        "workspace_source",
        "workspace_preflight",
        "workspace_read",
        "workspace_search",
        "workspace_run",
        "workspace_exec",
        "workspace_confirm",
        "workspace_cloud",
        "desktop_start",
        "desktop_action",
        "desktop_observe",
        "desktop_stop",
      ].map((name) => ({ name, readOnlyHint: true })),
    })
    renderPage(<MCPServerDetailPage />)
    const more = await screen.findByRole("button", {
      name: "Developer details",
    })
    expect(more.getAttribute("aria-expanded")).toBe("false")
    expect(
      screen.queryByRole("heading", { name: "Discovered tools" })
    ).toBeNull()
    fireEvent.click(more)
    expect(more.getAttribute("aria-expanded")).toBe("true")
    const script = () =>
      within(
        screen.getByText("run_script", { selector: "span" }).closest("li")!
      )
    await screen.findByText("run_script", { selector: "span" })
    expect(screen.getAllByText("blocked")).toHaveLength(14)
    expect(script().getByText("blocked")).toBeTruthy()
    fireEvent.click(screen.getByRole("radio", { name: "Read & write" }))
    fireEvent.click(screen.getByRole("button", { name: "Save policy" }))
    await waitFor(() =>
      expect(script().getByText("external (approval)")).toBeTruthy()
    )
    expect(screen.getAllByText("blocked")).toHaveLength(2)
    for (const [name, effect] of Object.entries({
      sandbox_info: "read",
      workspace_source: "read",
      workspace_preflight: "read",
      workspace_read: "read",
      workspace_search: "read",
      workspace_run: "external (approval)",
      workspace_exec: "external (approval)",
      workspace_confirm: "blocked",
      workspace_cloud: "external (approval)",
      desktop_start: "external (approval)",
      desktop_action: "external (approval)",
      desktop_observe: "read",
      desktop_stop: "write",
    })) {
      const row = within(
        screen.getByText(name, { selector: "span" }).closest("li")!
      )
      expect(row.getByText(effect)).toBeTruthy()
    }
    expect(writes[0].body).toMatchObject({
      properties: { policy: { toolOverrides } },
    })
  })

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

  it("configures and clears repository and GitHub publishing fields on a registered environment", async () => {
    let envVersion = 2
    let envProps: Record<string, unknown> = {
      label: "Worker",
      provider: { ref: "substrate.reamde.dev/llm/mcpserver/srv-ashby" },
      lifecycle: "ondemand",
      enabled: true,
    }
    serverRecord = {
      id: "srv-ashby",
      kind: "substrate.reamde.dev/llm/mcpserver",
      version: 3,
      createdAt: "2026-04-06T00:00:00Z",
      updatedAt: "2026-04-06T00:00:00Z",
      properties: {
        preset: "sandbox",
        label: "Sandbox",
        url: "https://sandbox.example/mcp",
        enabled: true,
        status: "connected",
        requireGrant: true,
        grantBinding: "reviewed",
        auth: { type: "none" },
        discoveredTools: [{ name: "workspace_diff" }],
      },
      labels: {},
    }
    const envWrites: unknown[] = []
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input), "https://example.test")
        if (url.pathname.endsWith("/.well-known/substrate/server.json")) {
          return Response.json({ features: [{ name: "agents", revision: 12 }] })
        }
        if (
          url.pathname.endsWith(
            "/api/v1/substrate.reamde.dev/llm/mcpserver/srv-ashby"
          )
        ) {
          return Response.json(serverRecord)
        }
        if (
          url.pathname.endsWith(
            "/api/v1/substrate.reamde.dev/llm/environment/srv-ashby"
          ) &&
          init?.method === "PATCH"
        ) {
          const body = JSON.parse(String(init.body)) as {
            properties: Record<string, unknown>
          }
          envWrites.push(body)
          envVersion++
          envProps = { ...envProps, ...body.properties }
          return Response.json({
            id: "srv-ashby",
            kind: "substrate.reamde.dev/llm/environment",
            version: envVersion,
            createdAt: "2026-04-06T00:00:00Z",
            updatedAt: "2026-04-06T00:00:00Z",
            properties: envProps,
            labels: {},
          })
        }
        if (url.pathname.endsWith("/api/v1/records")) {
          const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
            kinds?: string[]
            implements?: string
          }
          if (filter.implements) {
            return Response.json({
              records: [
                {
                  id: "gh-1",
                  kind: "providers.substrate.reamde.dev/github/account",
                  version: 1,
                  createdAt: "2026-04-06T00:00:00Z",
                  updatedAt: "2026-04-06T00:00:00Z",
                  properties: { login: "work-gh", tokenStatus: "connected" },
                  labels: {},
                },
              ],
              head: 1,
            })
          }
          const kind = filter.kinds?.[0] ?? ""
          if (kind === "substrate.reamde.dev/core/kind") {
            return Response.json({
              records: [
                {
                  id: "providers.substrate.reamde.dev/github/account",
                  kind,
                  version: 1,
                  createdAt: "2026-04-06T00:00:00Z",
                  updatedAt: "2026-04-06T00:00:00Z",
                  properties: {
                    authority: "providers.substrate.reamde.dev",
                    package: "github",
                    names: { singular: "account" },
                    traits: ["substrate.reamde.dev/core/accountconfig"],
                  },
                  labels: {},
                },
              ],
              head: 1,
            })
          }
          if (kind.endsWith("/llm/environment")) {
            return Response.json({
              records: [
                {
                  id: "srv-ashby",
                  kind,
                  version: envVersion,
                  createdAt: "2026-04-06T00:00:00Z",
                  updatedAt: "2026-04-06T00:00:00Z",
                  properties: envProps,
                  labels: {},
                },
              ],
              head: 1,
            })
          }
          return Response.json({ records: [], head: 1 })
        }
        return Response.json({ records: [], head: 1 })
      }
    )

    renderPage(<MCPServerDetailPage />)
    const repo = await screen.findByLabelText("Git repository URL")
    const save = screen.getByRole("button", {
      name: "Save repository settings",
    })
    expect(
      screen.getByRole<HTMLInputElement>("radio", { name: "Not specified" })
        .checked
    ).toBe(true)
    fireEvent.change(repo, {
      target: { value: "git@github.com:team/app.git" },
    })
    fireEvent.change(screen.getByLabelText("Base branch"), {
      target: { value: "main" },
    })
    fireEvent.click(screen.getByRole("radio", { name: "One folder" }))
    fireEvent.change(screen.getByLabelText("Folder path"), {
      target: { value: "pkg/app" },
    })
    fireEvent.change(screen.getByLabelText("Runtime"), {
      target: { value: "agentsubstrate" },
    })
    await screen.findByRole("option", { name: /work-gh/i })
    fireEvent.change(screen.getByLabelText("GitHub account"), {
      target: { value: "gh-1" },
    })
    fireEvent.click(save)

    await waitFor(() => expect(envWrites).toHaveLength(1))
    expect(envWrites[0]).toEqual({
      ifVersion: 2,
      properties: {
        repository: "team/app",
        base: "main",
        directory: "pkg/app",
        runtime: "agentsubstrate",
        githubAccount: "gh-1",
      },
    })

    await screen.findByText("Repository settings saved.")
    expect(screen.getByDisplayValue("https://github.com/team/app.git")).toBe(
      repo
    )
    expect(screen.getByDisplayValue("pkg/app")).toBeTruthy()
    fireEvent.change(repo, {
      target: { value: "https://example.com/team/app.git" },
    })
    fireEvent.click(save)
    await screen.findByText(/Enter a GitHub repository URL/)
    expect(envWrites).toHaveLength(1)

    fireEvent.change(repo, {
      target: { value: "https://github.com/team/app.git" },
    })
    fireEvent.click(screen.getByRole("radio", { name: "Whole repository" }))
    fireEvent.click(save)
    await screen.findByText("Repository settings saved.")
    expect(envWrites[1]).toMatchObject({
      ifVersion: 3,
      properties: { repository: "team/app", directory: "." },
    })

    fireEvent.change(repo, {
      target: { value: "" },
    })
    fireEvent.change(screen.getByLabelText("Base branch"), {
      target: { value: "" },
    })
    fireEvent.change(screen.getByLabelText("Runtime"), {
      target: { value: "" },
    })
    fireEvent.change(screen.getByLabelText("GitHub account"), {
      target: { value: "" },
    })
    fireEvent.click(save)

    await waitFor(() => expect(envWrites).toHaveLength(3))
    expect(envWrites[2]).toEqual({
      ifVersion: 4,
      properties: {
        repository: null,
        base: null,
        directory: null,
        runtime: null,
        githubAccount: null,
      },
    })
  })
})
