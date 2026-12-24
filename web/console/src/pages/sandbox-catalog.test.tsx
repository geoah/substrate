// @vitest-environment jsdom
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { beforeEach, afterEach, expect, it, vi } from "vitest"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import { clearSession, saveSession } from "@/lib/api/session"
import { router } from "@/router"
import { LLM_PACKAGE } from "@/lib/core-kinds"
import { catalogMatches, workerMatches } from "@/lib/sandbox-catalog"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))

beforeEach(async () => {
  await saveSession("secret", "ada.example.com", "token-1")
})

afterEach(() => {
  cleanup()
  clearSession()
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
  kind: [
    {
      id: "providers.substrate.reamde.dev/github/account",
      kind: "substrate.reamde.dev/core/kind",
      version: 1,
      properties: {
        authority: "providers.substrate.reamde.dev",
        package: "github",
        names: { singular: "account" },
        traits: ["substrate.reamde.dev/core/accountconfig"],
      },
    },
  ],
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
  section: "repositories" | "machines" | "environments",
  data: Record<string, unknown[]> = rows,
  mode?: "conflict" | "retry" | "paged" | "echo",
  suffix = ""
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
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(discoveryQueryOptions.queryKey, {
    features: [
      { name: "agents", stability: "experimental", revision: 17 },
      ...("keys" in data
        ? [{ name: "machines", stability: "experimental", revision: 2 }]
        : []),
      ...("secret" in data
        ? [{ name: "secrets", stability: "experimental", revision: 1 }]
        : []),
    ],
  })
  const history = createMemoryHistory({
    initialEntries: ["/sandboxes/" + section + suffix],
  })
  const app = createRouter({ routeTree: router.routeTree, history })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={app} />
    </QueryClientProvider>
  )
  return { writes, reads, client, history }
}

async function edit(name: string) {
  fireEvent.click(await screen.findByRole("link", { name }))
  await screen.findByRole("button", { name: "Cancel" })
  expect(screen.queryByRole("dialog")).toBeNull()
}
function set(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}
async function save(name = "Save") {
  fireEvent.click(screen.getByRole("button", { name }))
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull()
  )
}

it("retries an unavailable repository list, then saves guidance without requesting credentials", async () => {
  const { writes, reads } = show("repositories", {}, "retry")
  fireEvent.click(await screen.findByRole("button", { name: "Try again" }))
  await edit("Add repository")
  set("Name", "Code")
  set("Git repository URL", "https://github.com/team/code.git")
  fireEvent.click(screen.getByLabelText("One folder"))
  set("Folder path", "pkg")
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
  show("machines", { mcpserver: rows.mcpserver.slice(-1) })
  expect((await screen.findByText("Connect worker")).getAttribute("href")).toBe(
    "/providers/mcp/new?preset=sandbox"
  )
  expect(screen.queryByText("Add machine")).toBeNull()
  expect(screen.queryByText("Unrelated")).toBeNull()
})

it("requires at least one connection and creates a provider with the selected workers", async () => {
  const { writes } = show("machines")
  await edit("Add machine")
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
  const { writes } = show("machines")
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
  set("Machine", "pool")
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
  await edit("Link provider to Production")
  expect(
    screen.getByLabelText<HTMLSelectElement>("Worker connection").disabled
  ).toBe(true)
  set("Machine", "pool")
  expect(
    screen.getByLabelText<HTMLSelectElement>("Code repository").checkValidity()
  ).toBe(false)
  set("Code repository", "code")
  await screen.findByRole("option", { name: "work-account" })
  await save("Link provider")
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

it("shows an environment on a page of its own without URLs or secret values", async () => {
  const { reads } = show("environments", rows, undefined, "/taken")
  await screen.findByText(/A GitHub account is linked/)
  expect(
    screen.getByRole("link", { name: "Worker taken" }).getAttribute("href")
  ).toBe("/providers/mcp/taken#authentication")
  expect(
    screen.getByRole("link", { name: "Change account" }).getAttribute("href")
  ).toBe("/sandboxes/environments/taken/edit#environment-account")
  expect(
    screen.getByRole("link", { name: "Agent access" }).getAttribute("href")
  ).toBe("/sandboxes/environments/taken/access")
  expect(document.body.innerHTML).not.toMatch(
    /private\.test|private-value|hidden-token|Unrelated/
  )
  expect(reads).not.toContain("account")
})

it("saves an isolated environment without repository or publishing settings", async () => {
  const { writes } = show("environments")
  await edit("Add environment")
  set("Name", "Isolated")
  set("Machine", "pool")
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
  set("Machine", "pool")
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
/** The page of the environment called Production. */
function page(
  data: Record<string, unknown[]>,
  mode?: Parameters<typeof show>[2]
) {
  return show("environments", data, mode, "/taken")
}
async function press(name: string) {
  fireEvent.click(await screen.findByRole("button", { name }))
}
it.each([
  [undefined, "Choose token"],
  ["reviewed-worker", "Change token"],
  ["old-worker", "Change token"],
])(
  "seals a checkout credential with the current reviewed binding (previous %s)",
  async (binding, button) => {
    const { writes, client } = page(credentials(binding))
    await press(button)
    if (binding === "old-worker")
      expect(screen.getByText(/The worker changed since/)).toBeTruthy()
    expect(screen.getByRole("heading", { name: "Production" })).toBeTruthy()
    expect(screen.getByText("https://github.com/team/code.git")).toBeTruthy()
    expect(screen.getByText(/Branch main, Folder pkg/)).toBeTruthy()
    expect(screen.getAllByText("Worker taken")).toHaveLength(2)
    expect(screen.getByText("https://worker.test")).toBeTruthy()
    expect(document.body.textContent).not.toContain("internal=hidden")
    const input = screen.getByLabelText<HTMLInputElement>(
      "Read-only GitHub token"
    )
    expect(input.type).toBe("password")
    expect(input.value).toBe("")
    set("Read-only GitHub token", "credentials-are-private")
    fireEvent.click(screen.getByRole("button", { name: "Save token" }))
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull()
    )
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

it("binds a saved secret to the worker they looked at", async () => {
  const CORE = "substrate.reamde.dev/core"
  const { writes } = page({
    ...credentials(),
    secret: [row("github-token", { displayName: "GitHub token" })],
  })
  await press("Choose token")
  await press("Read-only GitHub token")
  fireEvent.click(await screen.findByRole("option", { name: "GitHub token" }))
  await press("Save token")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toEqual({
    ifVersion: 7,
    properties: {
      checkoutTokenFrom: CORE + "/secret/github-token",
      checkoutBinding: "reviewed-worker",
    },
  })
})

it.each([true, undefined])(
  "offers an SSH key where the worker says that it takes one (%s)",
  async (key) => {
    page({
      ...credentials(undefined, { discoveredTools: preflight({ key }) }),
      secret: [
        row("deploy", {
          displayName: "Deploy key",
          publicKey: "ssh-ed25519 A",
        }),
        row("github-token", { displayName: "GitHub token" }),
      ],
      keys: [],
    })
    await press(key ? "Choose key or token" : "Choose token")
    await press(key ? "SSH key or token" : "Read-only GitHub token")
    await screen.findByRole("option", { name: "GitHub token" })
    expect(!!screen.queryByRole("option", { name: "Deploy key" })).toBe(!!key)
  }
)

/** The environment as it is after somebody else saved it. */
function saved(
  data: Record<string, unknown[]>,
  changes: Record<string, unknown>
) {
  const [before] = data.environment as ReturnType<typeof row>[]
  data.environment = [
    {
      ...before,
      version: before.version + 1,
      properties: { ...before.properties, ...changes },
    },
  ]
}

it("keeps a typed token while something else on the environment is saved", async () => {
  const data = credentials()
  const { client, writes } = page(data)
  await press("Choose token")
  set("Read-only GitHub token", "credentials-are-private")
  saved(data, { variables: [{ name: "MODE", value: "test" }] })
  await client.invalidateQueries({ queryKey: ["records"] })
  expect(
    screen.getByLabelText<HTMLInputElement>("Read-only GitHub token").value
  ).toBe("credentials-are-private")
  await press("Save token")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toEqual({
    ifVersion: 8,
    properties: {
      checkoutToken: "credentials-are-private",
      checkoutBinding: "reviewed-worker",
    },
  })
})

it("does not replace a token that somebody else set under an open form", async () => {
  const data = credentials()
  const { client, writes } = page(data)
  await press("Choose token")
  set("Read-only GitHub token", "credentials-are-private")
  saved(data, { checkoutToken: "••••", checkoutBinding: "reviewed-worker" })
  await client.invalidateQueries({ queryKey: ["records"] })
  await screen.findByText(/The token or the repository changed meanwhile/)
  expect(
    screen.getByRole<HTMLButtonElement>("button", { name: "Save token" })
      .disabled
  ).toBe(true)
  expect(writes).toHaveLength(0)
})

it("keeps a typed token when the environment moved before the save", async () => {
  const { writes } = page(credentials(), "conflict")
  await press("Choose token")
  set("Read-only GitHub token", "credentials-are-private")
  await press("Save token")
  expect((await screen.findByRole("alert")).textContent).toContain(
    "This environment changed meanwhile"
  )
  expect(writes).toHaveLength(1)
  expect(
    screen.getByLabelText<HTMLInputElement>("Read-only GitHub token").value
  ).toBe("credentials-are-private")
})

it("clears a submitted password and never echoes credential errors", async () => {
  page(credentials(), "echo")
  await press("Choose token")
  set("Read-only GitHub token", "credentials-are-private")
  fireEvent.click(screen.getByRole("button", { name: "Save token" }))
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Couldn’t save the token"
  )
  expect(
    screen.getByLabelText<HTMLInputElement>("Read-only GitHub token").value
  ).toBe("")
  expect(document.body.innerHTML).not.toContain("credentials-are-private")
})

it("allows removal on an environment whose worker is missing", async () => {
  const { writes } = page({ ...credentials("previous"), mcpserver: [] })
  await screen.findByText(/The worker changed since/)
  expect(screen.queryByText("Change token")).toBeNull()
  await press("Remove token")
  const dialog = await screen.findByRole("dialog")
  fireEvent.click(within(dialog).getByRole("button", { name: "Remove token" }))
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toEqual({
    ifVersion: 7,
    properties: { checkoutToken: null, checkoutBinding: null },
  })
})

it("warns about a mismatched checkout without offering to send a token", async () => {
  page(
    credentials("reviewed-worker", {
      discoveredTools: preflight({ base: "other" }),
    })
  )
  expect(await screen.findByText(/worker checkout differs/i)).toBeTruthy()
  expect(screen.queryByText("Change token")).toBeNull()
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
  page(credentials(undefined, change))
  await screen.findByText("Private repository access")
  expect(screen.queryByText("Choose token")).toBeNull()
})

it("does not redirect an open confirmation to a changed worker", async () => {
  const data = credentials()
  const { client, writes } = page(data)
  await press("Choose token")
  set("Read-only GitHub token", "credentials-are-private")
  data.mcpserver = credentials(undefined, {
    grantBinding: "different",
  }).mcpserver
  await client.invalidateQueries({ queryKey: ["records"] })
  await screen.findByText(/The worker changed. Reload/)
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

it("opens a full GitHub URL for a saved folder and cancels back to the list", async () => {
  const { history, writes } = show("repositories")
  const url = "https://github.com/team/code"
  const link = await screen.findByText(url + ".git")
  expect(link.getAttribute("href")).toBe(url)
  await edit("Edit Code")
  expect(history.location.pathname).toBe("/sandboxes/repositories/code/edit")
  expect(
    screen.getByLabelText<HTMLInputElement>("Git repository URL").value
  ).toBe(url + ".git")
  expect(screen.getByLabelText<HTMLInputElement>("One folder").checked).toBe(
    true
  )
  expect(screen.getByLabelText<HTMLInputElement>("Folder path").value).toBe(
    "pkg"
  )
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
  await screen.findByText("Add repository")
  expect(history.location.pathname).toBe("/sandboxes/repositories")
  expect(writes).toHaveLength(0)
})

it("allows HTTPS and SSH inputs but never submits an embedded credential or a different host", async () => {
  const { writes, client } = show("repositories", rows, undefined, "/code/edit")
  await screen.findByLabelText("Git repository URL")
  for (const invalid of [
    "https://a:secret-token@github.com/a/code.git",
    "https://gitlab.com/a/code.git",
  ]) {
    set("Git repository URL", invalid)
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    expect((await screen.findByRole("alert")).textContent).toMatch(
      /GitHub.com repository URL/
    )
    await waitFor(() => expect(client.isMutating()).toBe(0))
    expect(writes).toHaveLength(0)
    for (const mutation of client.getMutationCache().getAll())
      expect((mutation.state.variables as FormData).get("repository")).toBe("")
  }
  set("Git repository URL", "git@github.com:Geoah/rxtx.dev.git")
  fireEvent.click(screen.getByLabelText("Whole repository"))
  await save()
  expect(writes[0].body).toMatchObject({
    properties: { repository: "Geoah/rxtx.dev", directory: "." },
  })
})

it("never widens a folder to the whole repository or permits protected paths", async () => {
  const { writes } = show("repositories")
  await edit("Edit Code")
  for (const bad of [
    ".",
    "../pkg",
    "/pkg",
    "pkg//api",
    ".GitHub/workflows",
    "a/.git",
    "   ",
    "a/b/c/d/e/f/g/h/i",
  ]) {
    set("Folder path", bad)
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(writes).toHaveLength(0)
  }
  set("Folder path", "services/api")
  await save()
  expect(writes[0].body).toMatchObject({
    properties: { repository: "team/code", directory: "services/api" },
  })
})

it("distinguishes a direct connection from a provider-managed environment", async () => {
  const { writes } = show("machines")
  expect(await screen.findByText("Agent Substrate")).toBeTruthy()
  expect(screen.getByText(/Production .direct connection./)).toBeTruthy()
  expect(screen.getByText("Worker taken").getAttribute("href")).toBe(
    "/providers/mcp/taken"
  )
  expect(writes).toHaveLength(0)
})

it("does not silently adopt a direct worker with a server-managed checkout", async () => {
  const { writes } = show("environments", {
    ...rows,
    environment: [
      row("taken", {
        provider: environment.properties.provider,
        label: "Pilot",
        enabled: true,
      }),
    ],
  })
  expect(await screen.findByText("Direct connection")).toBeTruthy()
  expect(screen.getByText(/Agent Substrate · Worker taken/)).toBeTruthy()
  await edit("Link provider to Pilot")
  set("Machine", "pool")
  expect(screen.getByText(/Linking is permanent/)).toBeTruthy()
  expect(
    screen.getByLabelText<HTMLSelectElement>("Code repository").checkValidity()
  ).toBe(false)
  fireEvent.click(screen.getByRole("button", { name: "Link provider" }))
  expect(writes).toHaveLength(0)
})

it.each([
  ["/missing/edit", "repositories", /no longer available/],
  ["/missing", "environments", /no longer available/],
] as const)(
  "rejects unavailable actions on direct visit to %s",
  async (suffix, section, reason) => {
    const { writes } = show(section, rows, undefined, suffix)
    expect(await screen.findByText(reason)).toBeTruthy()
    expect(screen.queryByRole("button")).toBeNull()
    expect(screen.queryByLabelText("Read-only GitHub token")).toBeNull()
    expect(writes).toHaveLength(0)
  }
)

it("forgets a typed token when the form is closed", async () => {
  const { writes } = page(credentials())
  await press("Choose token")
  set("Read-only GitHub token", "credentials-are-private")
  await press("Cancel")
  await press("Choose token")
  expect(
    screen.getByLabelText<HTMLInputElement>("Read-only GitHub token").value
  ).toBe("")
  expect(writes).toHaveLength(0)
})

it("blocks assigning a Docker checkout to an Agent Substrate provider", async () => {
  const { writes } = show("machines", credentials())
  await edit("Edit Pool")
  set("Runtime", "agentsubstrate")
  fireEvent.click(screen.getByRole("button", { name: "Save" }))
  expect((await screen.findByRole("alert")).textContent).toMatch(
    /runtime that matches every selected worker/
  )
  expect(writes).toHaveLength(0)
})

it("rejects an active checkout that cannot run on its worker", async () => {
  const { writes } = show("environments", credentials())
  await edit("Edit Production")
  set("Code repository", "@none")
  fireEvent.click(screen.getByRole("button", { name: "Save" }))
  expect((await screen.findByRole("alert")).textContent).toMatch(
    /worker checkout differs/
  )
  expect(writes).toHaveLength(0)
})
