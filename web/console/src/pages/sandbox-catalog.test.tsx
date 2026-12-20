// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { SandboxCatalogPage } from "./sandbox-catalog"
import { LLM_PACKAGE } from "@/lib/core-kinds"
import { catalogMatches, workerMatches } from "@/lib/sandbox-catalog"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    children,
    search,
  }: {
    to: string
    params?: { id: string }
    children: ReactNode
    search?: { preset: string }
  }) => (
    <a
      href={
        to.replace("$id", params?.id ?? "") +
        (search ? "?" + new URLSearchParams(search).toString() : "")
      }
    >
      {children}
    </a>
  ),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function row(id: string, properties: Record<string, unknown>) {
  return { id, version: 7, properties }
}
const worker = (id: string) =>
  row(id, {
    label: "Worker " + id,
    preset: "sandbox",
    enabled: true,
    status: "connected",
    url: "https://private.test",
    auth: { type: "bearer" },
    authToken: "hidden-token",
  })
const path = (name: string, id: string) => `${LLM_PACKAGE}/${name}/${id}`
const provider = row("pool", {
  label: "Pool",
  enabled: true,
  runtime: "agentsubstrate",
  connections: [{ ref: path("mcpserver", "free") }, path("mcpserver", "taken")],
})
const checkout = { repository: "team/code", base: "main", directory: "pkg" }
const repo = row("code", { label: "Code", ...checkout })
const environment = row("taken", {
  label: "Production",
  provider: { ref: path("mcpserver", "taken") },
  enabled: true,
  runtime: "agentsubstrate",
  ...checkout,
  githubAccount: "acct",
})
const rows = {
  mcpserver: [
    worker("free"),
    worker("taken"),
    worker("other"),
    row("ordinary", { label: "Unrelated", preset: "custom" }),
  ],
  environmentprovider: [provider],
  coderepository: [repo],
  environment: [environment],
  account: [
    {
      kind: "providers.substrate.reamde.dev/github/account",
      ...row("acct", { login: "work-account", accessToken: "private-value" }),
    },
    {
      kind: "providers.substrate.reamde.dev/google/account",
      ...row("other", { login: "other-provider" }),
    },
  ],
}

function show(
  section: "repositories" | "providers" | "environments" | "credentials",
  data: Record<string, unknown[]> = rows,
  mode?: "conflict" | "retry" | "paged" | "echo"
) {
  const writes: { path: string; method: string; body: unknown }[] = []
  const reads: string[] = []
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      const method = init?.method ?? "GET"
      if (method !== "GET") {
        writes.push({
          path: url.pathname,
          method,
          body: JSON.parse(String(init?.body)),
        })
        if (mode === "echo")
          return Response.json(
            {
              error: { code: "validation", message: "credentials-are-private" },
            },
            { status: 422 }
          )
        if (mode === "conflict")
          return Response.json(
            { error: { code: "conflict", message: "changed" } },
            { status: 409 }
          )
        return Response.json(row("saved", {}))
      }
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
        kinds?: string[]
        implements?: string
      }
      const name = filter.implements
        ? "account"
        : (filter.kinds?.[0].split("/").pop() ?? "")
      reads.push(name)
      if (mode === "retry" && reads.length === 1)
        return Response.json(
          { error: { code: "unavailable", message: "retry later" } },
          { status: 503 }
        )
      if (
        mode === "paged" &&
        name === "environment" &&
        !url.searchParams.get("after")
      )
        return Response.json({ records: [], cursor: "next" })
      return Response.json({ records: data[name] ?? [], head: 1 })
    }
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SandboxCatalogPage section={section} />
    </QueryClientProvider>
  )
  return { writes, reads, client }
}

async function edit(name: string) {
  fireEvent.click(await screen.findByRole("button", { name }))
  await screen.findByRole("dialog")
}
function set(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}
async function save() {
  fireEvent.click(screen.getByRole("button", { name: "Save" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
}

it("retries an unavailable repository list, then saves guidance without requesting credentials", async () => {
  const { writes, reads } = show("repositories", {}, "retry")
  fireEvent.click(await screen.findByRole("button", { name: "Try again" }))
  await edit("Add repository")
  set("Name", "Code")
  set("GitHub repository", "team/code")
  set("Editable directory", "pkg")
  set("Setup", " Prepare modules ")
  set("Instructions", "Keep tests offline")
  set("Checks", "Run tests")
  await save()
  expect(writes).toEqual([
    {
      path: "/api/v1/records",
      method: "POST",
      body: {
        kind: LLM_PACKAGE + "/coderepository",
        properties: {
          label: "Code",
          ...checkout,
          setup: "Prepare modules",
          instructions: "Keep tests offline",
          check: "Run tests",
        },
      },
    },
  ])
  expect(reads).toEqual(["coderepository", "coderepository", "coderepository"])
})

it("preserves the edit version when an update conflicts and keeps edits visible", async () => {
  const { writes } = show("repositories", rows, "conflict")
  await edit("Edit Code")
  set("Base branch", "release")
  fireEvent.click(screen.getByRole("button", { name: "Save" }))
  expect((await screen.findByRole("alert")).textContent).toMatch(
    /latest version/
  )
  expect(writes[0].body).toMatchObject({
    ifVersion: 7,
    properties: { base: "release", instructions: null },
  })
  expect(screen.getByLabelText<HTMLInputElement>("Base branch").value).toBe(
    "release"
  )
})

it("offers a worker connection first and rejects non-sandbox connections", async () => {
  show("providers", { mcpserver: rows.mcpserver.slice(-1) })
  expect((await screen.findByText("Connect worker")).getAttribute("href")).toBe(
    "/providers/mcp/new?preset=sandbox"
  )
  expect(screen.queryByText("Add provider")).toBeNull()
  expect(screen.queryByText("Unrelated")).toBeNull()
})

it("requires at least one connection and creates a provider with the selected workers", async () => {
  const { writes } = show("providers")
  await edit("Add provider")
  set("Name", "New")
  fireEvent.click(screen.getByRole("button", { name: "Save" }))
  expect((await screen.findByRole("alert")).textContent).toMatch(/at least one/)
  expect(writes).toHaveLength(0)
  fireEvent.click(screen.getByLabelText("Worker free"))
  fireEvent.click(screen.getByLabelText("Worker other"))
  await save()
  expect(writes[0]).toMatchObject({
    method: "POST",
    body: {
      kind: LLM_PACKAGE + "/environmentprovider",
      properties: {
        label: "New",
        runtime: "docker",
        enabled: true,
        connections: [path("mcpserver", "free"), path("mcpserver", "other")],
      },
    },
  })
})

it("pauses a provider without dropping its workers", async () => {
  const { writes } = show("providers")
  await edit("Edit Pool")
  fireEvent.click(screen.getByLabelText("Enabled"))
  await save()
  expect(writes[0]).toMatchObject({
    method: "PATCH",
    body: {
      ifVersion: 7,
      properties: {
        enabled: false,
        connections: [path("mcpserver", "free"), path("mcpserver", "taken")],
      },
    },
  })
})

it("reserves an unused worker from the selected provider and pins a checkout with only the GitHub account id", async () => {
  const { writes, reads } = show("environments", rows, "paged")
  await edit("Add environment")
  expect(reads.filter((s) => s === "environment")).toHaveLength(2)
  set("Name", "Review")
  set("Environment provider", "pool")
  expect(screen.queryByRole("option", { name: "Worker taken" })).toBeNull()
  expect(screen.queryByRole("option", { name: "Worker other" })).toBeNull()
  set("Worker connection", "free")
  expect(screen.queryByLabelText("GitHub account (optional)")).toBeNull()
  set("Code repository", "code")
  await screen.findByRole("option", { name: "work-account" })
  expect(screen.queryByText("other-provider")).toBeNull()
  set("GitHub account (optional)", "acct")
  await save()
  expect(writes).toEqual([
    {
      method: "PUT",
      path: "/api/v1/" + path("environment", "free"),
      body: {
        ifVersion: 0,
        properties: {
          label: "Review",
          provider: path("mcpserver", "free"),
          environmentProvider: path("environmentprovider", "pool"),
          runtime: "agentsubstrate",
          enabled: true,
          lifecycle: "ondemand",
          codeRepository: path("coderepository", "code"),
          ...checkout,
          githubAccount: "acct",
        },
      },
    },
  ])
})

it("adopts a legacy environment only after choosing its checkout, retaining the worker and saved account", async () => {
  const { writes } = show("environments")
  await edit("Adopt Production")
  expect(
    screen.getByLabelText<HTMLSelectElement>("Worker connection").disabled
  ).toBe(true)
  set("Environment provider", "pool")
  expect(
    screen.getByLabelText<HTMLSelectElement>("Code repository").checkValidity()
  ).toBe(false)
  set("Code repository", "code")
  await screen.findByRole("option", { name: "work-account" })
  await save()
  expect(writes[0]).toMatchObject({
    method: "PATCH",
    path: "/api/v1/" + path("environment", "taken"),
    body: {
      ifVersion: 7,
      properties: {
        provider: path("mcpserver", "taken"),
        environmentProvider: path("environmentprovider", "pool"),
        codeRepository: path("coderepository", "code"),
        ...checkout,
        githubAccount: "acct",
      },
    },
  })
})

it("clears repository scope and publishing together", async () => {
  const { writes } = show("environments", {
    ...rows,
    environment: [
      row("taken", {
        ...environment.properties,
        codeRepository: path("coderepository", "code"),
        environmentProvider: path("environmentprovider", "pool"),
      }),
    ],
  })
  await edit("Edit Production")
  set("Code repository", "@none")
  expect(screen.queryByLabelText("GitHub account (optional)")).toBeNull()
  await save()
  expect(writes[0].body).toMatchObject({
    ifVersion: 7,
    properties: {
      repository: null,
      base: null,
      directory: null,
      githubAccount: null,
      codeRepository: null,
    },
  })
})

it("links to credential and environment settings without exposing URLs or secret values", async () => {
  const { reads } = show("credentials")
  await screen.findByText("Account linked")
  expect(
    screen.getAllByText("Manage authentication")[0].getAttribute("href")
  ).toBe("/providers/mcp/free")
  expect(screen.getByText("Manage environments").getAttribute("href")).toBe(
    "/sandboxes/environments"
  )
  expect(document.body.innerHTML).not.toMatch(
    /private\.test|private-value|hidden-token|Unrelated/
  )
  expect(reads).not.toContain("account")
})

it("saves an isolated environment without repository or publishing settings", async () => {
  const { writes } = show("environments")
  await edit("Add environment")
  set("Name", "Isolated")
  set("Environment provider", "pool")
  set("Worker connection", "free")
  await save()
  expect(writes[0].body).toEqual({
    ifVersion: 0,
    properties: {
      label: "Isolated",
      provider: path("mcpserver", "free"),
      environmentProvider: path("environmentprovider", "pool"),
      runtime: "agentsubstrate",
      enabled: true,
      lifecycle: "ondemand",
    },
  })
})

it("keeps a paused provider visible and blocks enabled environments", async () => {
  const { writes } = show("environments", {
    ...rows,
    environmentprovider: [
      row("pool", { ...provider.properties, enabled: false }),
    ],
    environment: [
      row("taken", {
        ...environment.properties,
        codeRepository: path("coderepository", "code"),
        environmentProvider: path("environmentprovider", "pool"),
      }),
    ],
  })
  await screen.findByText("Provider paused")
  expect(screen.queryByText("Enabled")).toBeNull()
  await edit("Add environment")
  set("Name", "Paused")
  set("Environment provider", "pool")
  set("Worker connection", "free")
  fireEvent.click(screen.getByRole("button", { name: "Save" }))
  expect((await screen.findByRole("alert")).textContent).toMatch(
    /Resume the provider/
  )
  expect(writes).toHaveLength(0)
  fireEvent.click(screen.getByLabelText("Enabled"))
  await save()
  expect(writes[0].body).toMatchObject({ properties: { enabled: false } })
})

it("flags a changed checkout and requires choosing the publishing account again", async () => {
  const { writes } = show("environments", {
    ...rows,
    coderepository: [
      row("code", { ...repo.properties, repository: "team/changed" }),
    ],
    environment: [
      row("taken", {
        ...environment.properties,
        codeRepository: path("coderepository", "code"),
        environmentProvider: path("environmentprovider", "pool"),
      }),
    ],
  })
  await screen.findByText("Review settings")
  await edit("Edit Production")
  expect(
    screen.getByLabelText<HTMLSelectElement>("Code repository").checkValidity()
  ).toBe(false)
  set("Code repository", "code")
  await screen.findByRole("option", { name: "work-account" })
  expect(
    screen.getByLabelText<HTMLSelectElement>("GitHub account (optional)").value
  ).toBe("")
  await save()
  expect(writes[0].body).toMatchObject({
    properties: { repository: "team/changed", githubAccount: null },
  })
})

it("admits standalone workers but rejects missing profiles, unlisted workers and stale runtime or checkout pins", () => {
  const record = (kind: string, entry: ReturnType<typeof row>) => ({
    ...entry,
    kind: LLM_PACKAGE + "/" + kind,
    labels: {},
    createdAt: "",
    updatedAt: "",
  })
  const legacy = record("environment", environment)
  const env = {
    ...legacy,
    properties: {
      ...legacy.properties,
      codeRepository: path("coderepository", "code"),
      environmentProvider: path("environmentprovider", "pool"),
    },
  }
  const pool = record("environmentprovider", provider)
  const checkoutRecord = record("coderepository", repo)
  expect(catalogMatches(legacy, undefined, undefined)).toBe(true)
  expect(catalogMatches(env, pool, checkoutRecord)).toBe(true)
  expect(catalogMatches(env, undefined, checkoutRecord)).toBe(false)
  expect(
    catalogMatches(
      env,
      { ...pool, deletedAt: "2026-12-20T12:00:00Z" },
      checkoutRecord
    )
  ).toBe(false)
  expect(
    catalogMatches(env, pool, {
      ...checkoutRecord,
      deletedAt: "2026-12-20T12:00:00Z",
    })
  ).toBe(false)
  expect(catalogMatches(env, pool, undefined)).toBe(false)
  for (const change of [
    { enabled: false },
    { runtime: "docker" },
    { connections: [path("mcpserver", "other")] },
  ]) {
    expect(
      catalogMatches(
        env,
        { ...pool, properties: { ...pool.properties, ...change } },
        checkoutRecord
      )
    ).toBe(false)
  }
  expect(
    catalogMatches(env, pool, {
      ...checkoutRecord,
      properties: { ...checkoutRecord.properties, directory: "." },
    })
  ).toBe(false)
  const isolated = {
    ...env,
    properties: {
      provider: path("mcpserver", "taken"),
      environmentProvider: env.properties.environmentProvider,
      runtime: provider.properties.runtime,
    },
  }
  expect(catalogMatches(isolated, pool, undefined)).toBe(true)
  expect(
    catalogMatches(
      {
        ...isolated,
        properties: { ...isolated.properties, githubAccount: "left-over" },
      },
      pool,
      undefined
    )
  ).toBe(false)
})

const preflight = (changes: Record<string, unknown> = {}) => [
  {
    name: "workspace_preflight",
    inputSchema: {
      "x-substrate-checkout": { ...checkout, token: true, ...changes },
    },
  },
]
function credentials(
  binding?: string,
  workerChanges: Record<string, unknown> = {}
) {
  return {
    ...rows,
    environmentprovider: [
      row("pool", { ...provider.properties, runtime: "docker" }),
    ],
    environment: [
      row("taken", {
        ...environment.properties,
        runtime: "docker",
        codeRepository: path("coderepository", "code"),
        environmentProvider: path("environmentprovider", "pool"),
        checkoutBinding: binding,
      }),
    ],
    mcpserver: [
      row("taken", {
        ...worker("taken").properties,
        url: "https://worker.test/mcp?internal=hidden",
        transport: "streamablehttp",
        grantBinding: "reviewed-worker",
        discoveredTools: preflight(),
        ...workerChanges,
      }),
    ],
  }
}
it.each([
  [undefined, "Add token"],
  ["reviewed-worker", "Replace token"],
  ["old-worker", "Replace token"],
])(
  "seals a checkout credential with the current reviewed binding (previous %s)",
  async (binding, button) => {
    const { writes, client } = show("credentials", credentials(binding))
    await edit(button + " for Production")
    if (binding === "old-worker")
      expect(screen.getByText("Worker changed")).toBeTruthy()
    const dialog = screen.getByRole("dialog")
    expect(dialog.textContent).toContain("Production · team/code @ main · pkg")
    expect(dialog.textContent).toContain("Worker taken")
    expect(dialog.textContent).toContain("https://worker.test")
    expect(dialog.textContent).not.toContain("internal=hidden")
    const input = screen.getByLabelText<HTMLInputElement>(
      "Read-only GitHub token"
    )
    expect(input.type).toBe("password")
    expect(input.value).toBe("")
    set("Read-only GitHub token", "credentials-are-private")
    fireEvent.click(screen.getByRole("button", { name: "Save token" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(writes).toEqual([
      {
        method: "PATCH",
        path: "/api/v1/" + path("environment", "taken"),
        body: {
          ifVersion: 7,
          properties: {
            checkoutToken: "credentials-are-private",
            checkoutBinding: "reviewed-worker",
          },
        },
      },
    ])
    expect(client.getMutationCache().getAll()).toHaveLength(0)
    expect(JSON.stringify(client.getQueriesData({}))).not.toContain(
      "credentials-are-private"
    )
    expect(document.body.innerHTML).not.toContain("credentials-are-private")
  }
)

it("clears a submitted password and never echoes credential errors", async () => {
  show("credentials", credentials(), "echo")
  await edit("Add token for Production")
  set("Read-only GitHub token", "credentials-are-private")
  fireEvent.click(screen.getByRole("button", { name: "Save token" }))
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Couldn’t update"
  )
  expect(
    screen.getByLabelText<HTMLInputElement>("Read-only GitHub token").value
  ).toBe("")
  expect(document.body.innerHTML).not.toContain("credentials-are-private")
})

it("allows removal on an environment whose worker is missing", async () => {
  const { writes } = show("credentials", {
    ...credentials("previous"),
    mcpserver: [],
  })
  await screen.findByText("Worker changed")
  expect(screen.queryByText("Replace token")).toBeNull()
  await edit("Remove token for Production")
  fireEvent.click(screen.getByRole("button", { name: "Remove token" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(writes[0].body).toEqual({
    ifVersion: 7,
    properties: { checkoutToken: null, checkoutBinding: null },
  })
})

it("warns about a mismatched checkout without offering to send a token", async () => {
  show(
    "credentials",
    credentials("reviewed-worker", {
      discoveredTools: preflight({ base: "other" }),
    })
  )
  expect(await screen.findByText(/worker checkout differs/i)).toBeTruthy()
  expect(screen.queryByText("Replace token")).toBeNull()
  expect(screen.getByText("Remove token")).toBeTruthy()
})

it.each([
  { grantBinding: "" },
  { transport: "sse" },
  { auth: { type: "none" } },
  { url: "http://worker.test" },
  { enabled: false },
  { status: "disabled" },
  { discoveredTools: [] },
  { discoveredTools: preflight({ token: false }) },
  { discoveredTools: preflight({ directory: "." }) },
])("withholds token entry on unsupported workers %j", async (change) => {
  show("credentials", credentials(undefined, change))
  await screen.findByText("GitHub checkout tokens")
  expect(screen.queryByText("Add token")).toBeNull()
})

it("does not redirect an open confirmation to a changed worker", async () => {
  const data = credentials()
  const { client, writes } = show("credentials", data)
  await edit("Add token for Production")
  set("Read-only GitHub token", "credentials-are-private")
  data.mcpserver = credentials(undefined, {
    grantBinding: "different",
  }).mcpserver
  await client.invalidateQueries({ queryKey: ["records"] })
  await screen.findByText(/Settings changed/)
  expect(
    screen.getByRole<HTMLButtonElement>("button", { name: "Save token" })
      .disabled
  ).toBe(true)
  expect(writes).toHaveLength(0)
})

it("gates chat on checkout capability and consent using only the binding", () => {
  const data = credentials("reviewed-worker")
  const env = {
    ...data.environment[0],
    kind: LLM_PACKAGE + "/environment",
    labels: {},
    createdAt: "",
    updatedAt: "",
  }
  const server = {
    ...data.mcpserver[0],
    kind: LLM_PACKAGE + "/mcpserver",
    labels: {},
    createdAt: "",
    updatedAt: "",
  }
  expect(workerMatches(env, server)).toBe(true)
  for (const change of [
    { grantBinding: "changed" },
    { auth: { type: "none" } },
    { url: "http://worker.test" },
    { discoveredTools: [] },
    { discoveredTools: preflight({ repository: "elsewhere/other" }) },
  ]) {
    expect(
      workerMatches(env, {
        ...server,
        properties: { ...server.properties, ...change },
      })
    ).toBe(false)
  }
  const oldWorker = {
    ...server,
    properties: { ...server.properties, discoveredTools: [] },
  }
  expect(
    workerMatches(
      { ...env, properties: { ...env.properties, checkoutBinding: null } },
      oldWorker
    )
  ).toBe(true)
})
