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
import { tableDateTime } from "@/lib/format"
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

/** What the changelog answers. */
let changes: unknown[] = []
/** Holds that answer back until it settles. */
let changesHeld: Promise<void> | undefined

async function show(
  path: string,
  records = repository(),
  refuse?: (write: Write) => Response | undefined,
  saves = true
) {
  await saveSession("session", "ada.example.com", "token-1")
  window.location.hash = path.split("#")[1] ?? ""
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
        if (at.endsWith("/secrets/move")) {
          const { kind, id, property, secret, displayName } =
            write.body as Record<string, string>
          const from = records.find((r) => r.kind === kind && r.id === id)!
          delete from.properties[property]
          from.properties[`${property}From`] = ref(`${CORE}/secret`, secret)
          from.version++
          const known = records.find((r) => r.id === secret)
          const made =
            known ??
            record(`${CORE}/secret`, secret, { displayName, value: REDACTED })
          if (!known) records.push(made)
          return Response.json(made)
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
      if (at.endsWith("/changes")) {
        await changesHeld
        return Response.json({ changes, head: 1 })
      }
      if (one) return Response.json(one)
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
        kinds?: string[]
        referencing?: { ref: string }
      }
      const { referencing } = filter
      if (referencing)
        return Response.json({
          records: records.filter((r) =>
            JSON.stringify(r.properties).includes(`"${referencing.ref}"`)
          ),
          matches: {
            "example.com/post/printer/office": [{ property: "pinFrom" }],
          },
          head: 1,
        })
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

const conflict = () =>
  Response.json(
    { error: { code: "conflict", message: "exists" } },
    { status: 409 }
  )

beforeEach(() => {
  changes = []
  changesHeld = undefined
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
    expect(row.textContent).toContain(
      "Agents: Any agent that may use this connection"
    )
    await waitFor(() =>
      expect(
        screen.getByRole("link", { name: /Deploy key/ }).textContent
      ).toContain("Not used yet")
    )
    expect(
      screen.getByRole("link", { name: /Weather key/ }).getAttribute("href")
    ).toBe("/providers/example.com/weather#settings")
    expect(document.body.innerHTML).not.toContain(REDACTED)
  })

  it("says when a value was last saved, or nothing where it can’t tell", async () => {
    const change = (recordId: string, ts: string, properties: string[]) => ({
      recordId,
      ts,
      payload: { properties },
    })
    changes = [
      change("github-token", "2026-03-05T10:00:00Z", ["displayName"]),
      change("github-token", "2026-03-04T10:00:00Z", ["value"]),
      change("github-token", "2026-03-03T10:00:00Z", ["displayName", "value"]),
      change("deploy-key", "2026-03-02T10:00:00Z", ["displayName"]),
    ]
    await show("/secrets")
    await waitFor(() =>
      expect(
        screen.getByRole("link", { name: /GitHub token/ }).textContent
      ).toContain(`Value saved ${tableDateTime("2026-03-04T10:00:00Z")}`)
    )
    expect(
      screen.getByRole("link", { name: /Deploy key/ }).textContent
    ).not.toContain("Value saved")
  })

  it("lists the secrets that older ids and command lines made", async () => {
    const { writes } = await show("/secrets", [
      ...repository(),
      record(`${CORE}/secret`, "GitHub_Webhook", { value: REDACTED }),
      record(`${CORE}/secret`, "hooks/shop", { value: REDACTED }),
    ])
    expect(
      await screen.findByRole("link", { name: /GitHub_Webhook/ })
    ).toBeTruthy()
    expect(screen.getByText("Made for one use")).toBeTruthy()
    fireEvent.click(screen.getByRole("link", { name: /hooks\/shop/ }))
    await press("Replace value")
    type("New value", "example-new-value")
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Replace value",
      })
    )
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].path).toBe(`/api/v1/${CORE}/secret/hooks/shop`)
  })

  it("gives a deleted secret’s name to a new one", async () => {
    // The server counts the versions of the deleted one.
    const { writes } = await show("/secrets", repository(), (write) =>
      write.path.endsWith("/npm-token") ? conflict() : undefined
    )
    await press("Add secret")
    type("Name", "npm token")
    type("Value", "example-npm-value")
    await press("Save secret")
    const row = await screen.findByRole("link", { name: /npm token/ })
    expect(row.getAttribute("href")).toBe("/secrets/npm-token-2")
    expect(writes).toHaveLength(2)
  })

  it("does not call two secrets the same", async () => {
    const { writes } = await show("/secrets")
    await press("Add secret")
    type("Name", "github TOKEN")
    type("Value", "example-npm-value")
    await press("Save secret")
    expect((await screen.findByRole("alert")).textContent).toBe(
      "You already have a secret called GitHub token. Choose another name."
    )
    expect(writes).toHaveLength(0)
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
    expect(
      screen.getByText(/echo 'ssh-ed25519 AAAAmade' >> .*authorized_keys/)
    ).toBeTruthy()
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

  it("names a webhook and a package's own record that use it", async () => {
    await show("/secrets/deploy-key", [
      ...repository(),
      record(`${CORE}/trigger`, "example.com/post/delivery", {
        source: {
          webhook: { signature: { secret: `${CORE}/secret/deploy-key` } },
        },
      }),
      record("example.com/post/printer", "office", {
        title: "Office printer",
        pinFrom: ref(`${CORE}/secret`, "deploy-key"),
      }),
    ])
    const printer = await screen.findByRole("link", { name: "Office printer" })
    expect(printer.getAttribute("href")).toBe(
      "/data/example.com/post/printer/office"
    )
    expect(screen.getByText("Pin")).toBeTruthy()
    expect(screen.getByRole("link", { name: "Delivery" })).toBeTruthy()
    expect(screen.getByText("Webhook signature")).toBeTruthy()
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Delete secret" })
        .disabled
    ).toBe(true)
  })

  it("says in the list that only a package's own record uses it", async () => {
    await show("/secrets", [
      ...repository(),
      record("example.com/post/printer", "office", {
        title: "Office printer",
        pinFrom: ref(`${CORE}/secret`, "deploy-key"),
      }),
    ])
    await waitFor(() =>
      expect(
        screen.getByRole("link", { name: /Deploy key/ }).textContent
      ).toContain("Used by Office printer")
    )
  })

  it.each([
    ["Add secret", "Save secret"],
    ["Make an SSH key", "Make key"],
  ])(
    "does not call its own new secret a second one: %s",
    async (open, save) => {
      const { records } = await show("/secrets")
      await press(open)
      type("Name", "npm token")
      if (open === "Add secret") type("Value", "example-npm-value")
      let answer = () => {}
      changesHeld = new Promise((resolve) => {
        answer = resolve
      })
      await press(save)
      await waitFor(() =>
        expect(records.some((r) => r.id === "npm-token")).toBe(true)
      )
      // The list below the dialog has it while the rest is still read.
      await screen.findByText("npm token")
      expect(screen.getByRole("dialog")).toBeTruthy()
      expect(screen.queryByRole("alert")).toBeNull()
      answer()
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    }
  )

  it("finds a secret of the same name that another tab just made", async () => {
    const records = repository()
    const { writes } = await show("/secrets", records, (write) => {
      if (!write.path.endsWith("/npm-token")) return undefined
      records.push(
        record(`${CORE}/secret`, "npm-token", {
          displayName: " npm Token ",
          value: REDACTED,
        })
      )
      return conflict()
    })
    await press("Add secret")
    type("Name", "npm token")
    type("Value", "example-npm-value")
    await press("Save secret")
    expect((await screen.findByRole("alert")).textContent).toBe(
      "You already have a secret called npm token. Choose another name."
    )
    expect(writes).toHaveLength(1)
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

  it("says that something uses it by now when the server keeps it", async () => {
    await show("/secrets/deploy-key", repository(), conflict)
    await press("Delete secret")
    const dialog = within(await screen.findByRole("dialog"))
    fireEvent.click(dialog.getByRole("button", { name: "Delete secret" }))
    expect(await dialog.findByText(/look under Used by/)).toBeTruthy()
  })

  it("shows the package's record that began to use it meanwhile", async () => {
    const records = repository()
    await show("/secrets/deploy-key", records, () => {
      records.push(
        record("example.com/post/printer", "office", {
          title: "Office printer",
          pinFrom: ref(`${CORE}/secret`, "deploy-key"),
        })
      )
      return conflict()
    })
    await press("Delete secret")
    const dialog = within(await screen.findByRole("dialog"))
    fireEvent.click(dialog.getByRole("button", { name: "Delete secret" }))
    expect(await screen.findByText("Office printer")).toBeTruthy()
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

  it("refuses a new value that a command’s answer could not hide", async () => {
    const { writes } = await show("/secrets/deploy-key", [
      ...repository(),
      record(`${LLM}/environment`, "stock", {
        label: "Stock",
        variables: [
          { name: "STOCK_TOKEN", from: ref(`${CORE}/secret`, "deploy-key") },
        ],
      }),
    ])
    await press("Replace value")
    const replace = () =>
      fireEvent.click(
        within(screen.getByRole("dialog")).getByRole("button", {
          name: "Replace value",
        })
      )
    type("New value", "short")
    replace()
    expect((await screen.findByRole("alert")).textContent).toContain(
      "The secret value of STOCK_TOKEN cannot be told from ordinary words"
    )
    expect(writes).toHaveLength(0)
    type("New value", "example-new-value-1")
    replace()
    await waitFor(() => expect(writes).toHaveLength(1))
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

  it("keeps the secret of a header whose new value was left empty", async () => {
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
    await choose("X-Key", "Type a new value")
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body.properties).not.toHaveProperty("secretHeadersFrom")
    // It is named again with one that is added.
    await screen.findByRole("link", { name: "Open GitHub token" })
    await choose("X-Key", "Type a new value")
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

  it("keeps the headers that only the command line set up", async () => {
    const records = repository()
    const tools = records.find((r) => r.id === "tools")!
    tools.properties = {
      ...tools.properties,
      auth: { type: "headers" },
      authTokenFrom: undefined,
      authSecretHeaders: REDACTED,
      secretHeadersFrom: [
        { name: "X-Key", secret: ref(`${CORE}/secret`, "github-token") },
      ],
    }
    const { writes } = await show("/providers/mcp/tools", records)
    await screen.findByRole("link", { name: "Open GitHub token" })
    // The value saved with the connection is another header's.
    await press("X-Key")
    await screen.findByRole("option", { name: "Type a new value" })
    expect(
      screen.queryByRole("option", { name: /The one saved with/ })
    ).toBeNull()
    fireEvent.change(screen.getByDisplayValue("GitHub tools"), {
      target: { value: "Tools" },
    })
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body.properties).toMatchObject({
      label: "Tools",
      auth: { type: "headers" },
    })
    expect(writes[0].body.properties?.auth).toEqual({ type: "headers" })
    expect(writes[0].body.properties).not.toHaveProperty("secretHeadersFrom")
  })

  it("knows a header by its name in any case", async () => {
    const records = repository()
    const tools = records.find((r) => r.id === "tools")!
    tools.properties = {
      ...tools.properties,
      auth: { type: "headers", secretHeaderNames: ["X-Key"] },
      authTokenFrom: undefined,
      secretHeadersFrom: [
        { name: "x-key", secret: ref(`${CORE}/secret`, "github-token") },
      ],
    }
    const { writes } = await show("/providers/mcp/tools", records)
    expect(
      await screen.findAllByRole("link", { name: "Open GitHub token" })
    ).toHaveLength(1)
    await press("Save connection")
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(writes[0].body.properties).not.toHaveProperty("secretHeadersFrom")
  })

  it("proposes a free name for a typed token, and refuses one in use", async () => {
    const records = repository()
    records.find((r) => r.id === "deploy-key")!.properties = {
      displayName: "GitHub tools token",
      value: REDACTED,
    }
    const { writes } = await show("/providers/mcp/tools", records)
    await choose("Bearer token", "Type a new value")
    type("Bearer token: new value", "example-other-token")
    const name = screen.getByDisplayValue("GitHub tools token 2")
    fireEvent.change(name, { target: { value: "GitHub token" } })
    expect(screen.getByRole("alert").textContent).toBe(
      "You already have a secret called GitHub token. Choose it from the list, or give this one another name."
    )
    await press("Save connection")
    await waitFor(() =>
      expect(screen.getAllByText(/You already have a secret/)).toHaveLength(2)
    )
    expect(writes).toHaveLength(0)
  })

  it("does not join the lines of what they paste", async () => {
    await show("/providers/mcp/tools")
    await choose("Bearer token", "Type a new value")
    const field = screen.getByLabelText("Bearer token: new value")
    const paste = (text: string) =>
      fireEvent.paste(field, { clipboardData: { getData: () => text } })
    // Answers whether the browser may paste.
    expect(paste("example-token\n")).toBe(true)
    expect(screen.queryByRole("alert")).toBeNull()
    expect(paste("example\nvalue")).toBe(false)
    expect(screen.getByRole("alert").textContent).toContain("Add secret")
  })

  it("does not offer an SSH key as a token", async () => {
    await show("/providers/mcp/tools")
    await press("Bearer token")
    await screen.findByRole("option", { name: /GitHub token/ })
    expect(screen.queryByRole("option", { name: /Deploy key/ })).toBeNull()
  })
})

describe("a value that a record already holds", () => {
  const MOVE = "/api/v1/secrets/move"

  it("becomes a secret from the Secrets page, without its value", async () => {
    const { writes } = await show("/secrets")
    await press("Save as a secret: Bearer token of Shop worker")
    const dialog = await screen.findByRole("dialog")
    expect(dialog.textContent).toContain("Chats that have it open can’t go on")
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Save as a secret" })
    )
    const row = await screen.findByRole("link", { name: /Shop worker token/ })
    expect(row.textContent).toContain("Used by Shop worker")
    expect(screen.queryByText("Saved in one place only")).toBeNull()
    expect(writes).toEqual([
      {
        method: "POST",
        path: MOVE,
        body: {
          kind: `${LLM}/mcpserver`,
          id: "shop",
          property: "authToken",
          secret: "shop-worker-token",
          displayName: "Shop worker token",
        },
      },
    ])
  })

  it("becomes one from the connection, without saving the form", async () => {
    const { writes } = await show("/providers/mcp/shop#authentication")
    await press("Save as a secret")
    const dialog = within(await screen.findByRole("dialog"))
    fireEvent.change(dialog.getByLabelText("Name"), {
      target: { value: "Shop access" },
    })
    fireEvent.click(dialog.getByRole("button", { name: "Save as a secret" }))
    expect(
      (
        await screen.findByRole("link", { name: "Open Shop access" })
      ).getAttribute("href")
    ).toBe("/secrets/shop-access")
    expect(writes.map((w) => w.path)).toEqual([MOVE])
  })

  it("joins a secret of the same name, or says that the values differ", async () => {
    const { writes } = await show("/secrets", repository(), () =>
      Response.json(
        { error: { code: "conflict", message: "exists" } },
        { status: 409 }
      )
    )
    await press("Save as a secret: Bearer token of Shop worker")
    type("Name", "github token")
    const dialog = screen.getByRole("dialog")
    expect(dialog.textContent).toContain("You have a secret with this name")
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Save as a secret" })
    )
    expect((await screen.findByRole("alert")).textContent).toBe(
      "GitHub token holds another value. Choose another name."
    )
    expect(writes[0].body).toMatchObject({ secret: "github-token" })
    expect(writes[0].body).not.toHaveProperty("displayName")
  })

  it("says that a header has no value to save", async () => {
    const records = repository()
    records.find((r) => r.id === "shop")!.properties = {
      label: "Shop tools",
      auth: { type: "headers", secretHeaderNames: ["X-Key"] },
      authSecretHeaders: REDACTED,
    }
    await show("/secrets", records, () =>
      Response.json(
        { error: { code: "validation", message: "holds no value" } },
        { status: 422 }
      )
    )
    await press("Save as a secret: Header X-Key of Shop tools")
    fireEvent.click(
      within(await screen.findByRole("dialog")).getByRole("button", {
        name: "Save as a secret",
      })
    )
    expect((await screen.findByRole("alert")).textContent).toBe(
      "No value is saved for X-Key yet. Type one in the connection’s settings."
    )
  })

  it("stays where it is on an older server", async () => {
    await show(
      "/providers/mcp/shop#authentication",
      repository(),
      undefined,
      false
    )
    await screen.findByRole("button", { name: "Save connection" })
    expect(screen.queryByText("Save as a secret")).toBeNull()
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

  it("saves two new secrets at once, one of them with several lines", async () => {
    const { writes, records } = await show("/sandboxes/environments/shop")
    const values = ["example-value-1", "line one of it\nline two of it"]
    for (const [i, name] of ["API_KEY", "api_key"].entries()) {
      await press("Add variable")
      fireEvent.change(screen.getAllByLabelText("Name")[i + 1], {
        target: { value: name },
      })
      fireEvent.click(screen.getAllByRole("radio", { name: "Secret" })[i + 1])
      type(`Secret for ${name}: new value`, values[i])
    }
    await press("Save variables")
    await waitFor(() => expect(writes).toHaveLength(3))
    expect(
      writes
        .slice(0, 2)
        .map((w) => [w.path.split("/").at(-1), w.body.properties?.value])
    ).toEqual([
      ["api-key", values[0]],
      ["api-key-2", values[1]],
    ])
    expect(
      records.find((r) => r.id === "api-key-2")?.properties.displayName
    ).toBe("api_key 2")
    expect(writes[2].body.properties?.variables).toEqual([
      { name: "NODE_ENV", value: "test" },
      { name: "API_KEY", from: `${CORE}/secret/api-key` },
      { name: "api_key", from: `${CORE}/secret/api-key-2` },
    ])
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
