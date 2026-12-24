// @vitest-environment jsdom
/** Secrets, and the forms that use one, against an API that keeps what it is
 * sent. A typed value may stand in one request and nowhere else. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { expectNoTrace } from "@/hooks/use-secret-mutation.test-fixtures"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { clearSession, saveSession } from "@/lib/api/session"
import type { SubstrateRecord } from "@/lib/api/types"
import { router } from "@/router"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))

const CORE = "substrate.reamde.dev/core"
const LLM = "substrate.reamde.dev/llm"
const REDACTED = "<redacted>"

function record(
  kind: string,
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord {
  return {
    kind,
    id,
    properties,
    labels: {},
    version: 3,
    createdAt: "2026-01-02T09:00:00Z",
    updatedAt: "2026-01-02T09:00:00Z",
  }
}
const ref = (kind: string, id: string) => ({ ref: `${kind}/${id}` })
function repository(): SubstrateRecord[] {
  return [
    record(`${CORE}/secret`, "github-token", {
      displayName: "GitHub token",
      value: REDACTED,
    }),
    record(`${CORE}/secret`, "deploy-key", {
      displayName: "Deploy key",
      value: REDACTED,
      publicKey: "ssh-ed25519 AAAAexample deploy-key",
    }),
    record(`${CORE}/secret`, "example.com/weather/apiKey", {
      displayName: "Weather key",
      value: REDACTED,
    }),
    record(`${LLM}/mcpserver`, "tools", {
      label: "GitHub tools",
      preset: "custom",
      enabled: true,
      status: "connected",
      url: "https://mcp.example.com",
      transport: "streamablehttp",
      auth: { type: "bearer" },
      authTokenFrom: ref(`${CORE}/secret`, "github-token"),
    }),
    record(`${LLM}/mcpserver`, "shop", {
      label: "Shop worker",
      preset: "sandbox",
      enabled: true,
      status: "connected",
      url: "https://sandbox.example.com",
      transport: "streamablehttp",
      auth: { type: "bearer" },
      authToken: REDACTED,
      discoveredTools: [{ name: "workspace_exec" }],
    }),
    record(`${LLM}/environment`, "shop", {
      label: "Shop",
      enabled: true,
      provider: ref(`${LLM}/mcpserver`, "shop"),
      variables: [{ name: "NODE_ENV", value: "test" }],
    }),
    record(`${LLM}/grant`, "g", {
      agent: ref(`${LLM}/agent`, "example.com/helper/helper"),
      provider: ref(`${LLM}/mcpserver`, "tools"),
      tools: ["read_file"],
    }),
  ]
}

interface Write {
  method: string
  path: string
  body: { properties?: Record<string, unknown> } & Record<string, unknown>
}

async function show(
  path: string,
  records = repository(),
  refuse?: (write: Write) => Response | undefined,
  saves = true
) {
  await saveSession("session", "ada.example.com", "token-1")
  const writes: Write[] = []
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      const at = decodeURIComponent(url.pathname)
      const method = init?.method ?? "GET"
      const one = records.find((r) => at.endsWith(`/${r.kind}/${r.id}`))
      if (method !== "GET") {
        const write = {
          method,
          path: at,
          body: init?.body
            ? (JSON.parse(String(init.body)) as Write["body"])
            : {},
        }
        writes.push(write)
        const refusal = refuse?.(write)
        if (refusal) return refusal
        if (method === "DELETE") {
          records.splice(records.indexOf(one!), 1)
          return Response.json(one)
        }
        if (at.endsWith("/secrets/ssh-key")) {
          const made = record(`${CORE}/secret`, String(write.body.secret), {
            displayName: write.body.displayName,
            value: REDACTED,
            publicKey: "ssh-ed25519 AAAAmade",
          })
          records.push(made)
          return Response.json({
            secret: made.id,
            publicKey: "ssh-ed25519 AAAAmade",
          })
        }
        const [, kind, id] = /\/api\/v1\/([^/]+\/[^/]+\/[^/]+)\/?(.*)$/.exec(
          at
        )!
        const target = one ?? record(kind, String(write.body.id ?? id), {})
        if (!one) records.push(target)
        const properties = { ...target.properties, ...write.body.properties }
        for (const name of ["value", "authToken"])
          if (properties[name]) properties[name] = REDACTED
        const next = { ...target, properties, version: target.version + 1 }
        records[records.indexOf(target)] = next
        return Response.json(next)
      }
      if (at.endsWith("/changes"))
        return Response.json({ changes: [], head: 1 })
      if (one) return Response.json(one)
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
        kinds?: string[]
      }
      return Response.json({
        records: records.filter((r) => filter.kinds?.includes(r.kind)),
        presets: [],
        head: 1,
      })
    }
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(discoveryQueryOptions.queryKey, {
    features: [
      { name: "agents", stability: "experimental", revision: 99 },
      ...(saves
        ? [{ name: "secrets", stability: "experimental", revision: 1 }]
        : []),
    ],
  })
  const app = createRouter({
    routeTree: router.routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={app} />
    </QueryClientProvider>
  )
  return { writes, client, app, records }
}

const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
const press = async (name: string) =>
  fireEvent.click(await screen.findByRole("button", { name }))
async function choose(label: string, option: string) {
  await press(label)
  fireEvent.click(await screen.findByRole("option", { name: option }))
}

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn()
})
afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

describe("the Secrets page", () => {
  it("says what uses each secret and which agents reach it", async () => {
    await show("/secrets")
    const row = await screen.findByRole("link", { name: /GitHub token/ })
    expect(row.textContent).toContain("Used by GitHub tools")
    expect(row.textContent).toContain("Agents: Helper")
    expect(
      screen.getByRole("link", { name: /Deploy key/ }).textContent
    ).toContain("Not used yet")
    expect(
      screen.getByRole("link", { name: /Weather key/ }).getAttribute("href")
    ).toBe("/providers/example.com/weather#settings")
    expect(document.body.innerHTML).not.toContain(REDACTED)
  })

  it("adds a secret and keeps nothing of its value", async () => {
    const { writes, client } = await show("/secrets")
    await press("Add secret")
    type("Name", "npm token")
    type("Value", " example-npm-value\n")
    await press("Save secret")
    await screen.findByRole("link", { name: /npm token/ })
    expect(writes).toEqual([
      expect.objectContaining({
        path: `/api/v1/${CORE}/secret/npm-token`,
        body: {
          ifVersion: 0,
          properties: { displayName: "npm token", value: "example-npm-value" },
        },
      }),
    ])
    expectNoTrace(client, "example-npm-value")
  })

  it("makes an SSH key and shows its public half to copy", async () => {
    const { writes, app } = await show("/secrets")
    await press("Make an SSH key")
    type("Name", "Build machine")
    await press("Make key")
    expect(await screen.findByText("ssh-ed25519 AAAAmade")).toBeTruthy()
    expect(screen.getByRole("button", { name: "Copy public key" })).toBeTruthy()
    expect(app.state.location.pathname).toBe("/secrets/build-machine")
    expect(writes[0]).toMatchObject({
      method: "POST",
      path: "/api/v1/secrets/ssh-key",
      body: { secret: "build-machine", displayName: "Build machine" },
    })
  })

  it("does not delete a secret in use, and links to what uses it", async () => {
    await show("/secrets/github-token")
    const use = await screen.findByRole("link", { name: "GitHub tools" })
    expect(use.getAttribute("href")).toBe("/providers/mcp/tools#authentication")
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Delete secret" })
        .disabled
    ).toBe(true)
  })

  it("deletes one that nothing uses, after a second look", async () => {
    const { writes, app } = await show("/secrets/deploy-key")
    await press("Delete secret")
    expect(writes).toHaveLength(0)
    const dialog = await screen.findByRole("dialog")
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Delete secret" })
    )
    await waitFor(() => expect(app.state.location.pathname).toBe("/secrets"))
    expect(writes.map((w) => w.method)).toEqual(["DELETE"])
  })

  it("replaces a value under the version it was read at", async () => {
    const { writes, client } = await show("/secrets/github-token")
    await press("Replace value")
    type("New value", "example-new-value")
    const dialog = screen.getByRole("dialog")
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Replace value" })
    )
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(writes[0].body).toEqual({
      ifVersion: 3,
      properties: { value: "example-new-value" },
    })
    expectNoTrace(client, "example-new-value")
  })

  it("says that an older server can’t save secrets", async () => {
    await show("/secrets", repository(), undefined, false)
    expect(await screen.findByText(/can’t save secrets yet/)).toBeTruthy()
    expect(screen.queryByRole("button")).toBeNull()
  })
})

describe("a connection's token", () => {
  it("shows the saved secret it uses and takes another", async () => {
    const { writes } = await show("/providers/mcp/tools")
    expect(
      (
        await screen.findByRole("link", { name: "Open GitHub token" })
      ).getAttribute("href")
    ).toBe("/secrets/github-token")
    await choose("Bearer token", "Type a new value")
    type("Bearer token: new value", "example-other-token")
    // What the connection is called names the secret.
    fireEvent.change(screen.getByDisplayValue("GitHub tools"), {
      target: { value: "Tools" },
    })
    await press("Save connection")
    await screen.findByRole("link", { name: "Open Tools token" })
    expect(writes.map((w) => w.body.properties)).toEqual([
      { displayName: "Tools token", value: "example-other-token" },
      expect.objectContaining({
        authTokenFrom: `${CORE}/secret/tools-token`,
      }),
    ])
    expect(writes[1].body.properties).not.toHaveProperty("authToken")
  })

  it("does not save a second secret when a refused form is sent again", async () => {
    let refusals = 1
    const { writes } = await show(
      "/providers/mcp/tools",
      repository(),
      (write) =>
        write.method === "PATCH" && refusals-- > 0
          ? Response.json(
              { error: { code: "validation", message: "no" } },
              { status: 422 }
            )
          : undefined
    )
    await choose("Bearer token", "Type a new value")
    type("Bearer token: new value", "example-other-token")
    await press("Save connection")
    await screen.findByRole("link", { name: "Open GitHub tools token" })
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(3))
    expect(writes.map((w) => w.method)).toEqual(["PUT", "PATCH", "PATCH"])
  })

  it("keeps the value in the connection alone where they say so", async () => {
    const { writes } = await show("/providers/mcp/tools")
    await choose("Bearer token", "Type a new value")
    type("Bearer token: new value", "example-other-token")
    fireEvent.click(screen.getByLabelText(/Save it in Secrets/))
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body.properties).toMatchObject({
      authToken: "example-other-token",
    })
    expect(writes[0].body.properties).not.toHaveProperty("authTokenFrom")
  })

  it("does not name an unchanged secret, so another host does not get it", async () => {
    const { writes } = await show("/providers/mcp/tools")
    fireEvent.change(
      await screen.findByDisplayValue("https://mcp.example.com"),
      { target: { value: "https://other.example.com" } }
    )
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body.properties).toMatchObject({
      url: "https://other.example.com",
    })
    expect(writes[0].body.properties).not.toHaveProperty("authTokenFrom")
  })

  it("names the saved secrets of headers only when they change", async () => {
    const records = repository()
    const tools = records.find((r) => r.id === "tools")!
    tools.properties = {
      ...tools.properties,
      auth: { type: "headers", secretHeaderNames: ["X-Key"] },
      authTokenFrom: undefined,
      secretHeadersFrom: [
        { name: "X-Key", secret: ref(`${CORE}/secret`, "github-token") },
      ],
    }
    const { writes } = await show("/providers/mcp/tools", records)
    await screen.findByRole("link", { name: "Open GitHub token" })
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body.properties).not.toHaveProperty("secretHeadersFrom")
    await press("Add secret header")
    type("Header name 1", "X-Other")
    await choose("Header value 1", "GitHub token")
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[1].body.properties?.secretHeadersFrom).toEqual([
      { name: "X-Key", secret: `${CORE}/secret/github-token` },
      { name: "X-Other", secret: `${CORE}/secret/github-token` },
    ])
  })

  it("does not offer an SSH key as a token", async () => {
    await show("/providers/mcp/tools")
    await press("Bearer token")
    await screen.findByRole("option", { name: /GitHub token/ })
    expect(screen.queryByRole("option", { name: /Deploy key/ })).toBeNull()
  })
})

describe("an environment's variables", () => {
  it("saves text and secrets as one list", async () => {
    const { writes, client } = await show("/sandboxes/environments/shop")
    await press("Add variable")
    const names = screen.getAllByLabelText("Name")
    fireEvent.change(names[1], { target: { value: "NPM_TOKEN" } })
    fireEvent.click(screen.getAllByRole("radio", { name: "Secret" })[1])
    await choose("Secret for NPM_TOKEN", "GitHub token")
    await press("Save variables")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body).toEqual({
      ifVersion: 3,
      properties: {
        variables: [
          { name: "NODE_ENV", value: "test" },
          { name: "NPM_TOKEN", from: `${CORE}/secret/github-token` },
        ],
      },
    })
    expect(client.getMutationCache().getAll()).toHaveLength(0)
  })

  it("says when the worker is too old, and keeps the list in sight", async () => {
    await show("/sandboxes/environments/shop")
    expect(await screen.findByText(/too old for variables/)).toBeTruthy()
    expect(screen.getByDisplayValue("NODE_ENV")).toBeTruthy()
  })

  it("shows a refusal of the server beside its row", async () => {
    await show("/sandboxes/environments/shop", repository(), () =>
      Response.json(
        { error: { code: "validation", message: "NODE_ENV is reserved" } },
        { status: 422 }
      )
    )
    fireEvent.change(await screen.findByDisplayValue("test"), {
      target: { value: "other" },
    })
    await press("Save variables")
    const alert = await screen.findByText("NODE_ENV is reserved")
    expect(alert.closest("li")).toBeTruthy()
  })
})
