// @vitest-environment jsdom
/** Machines, repositories and environments on a server that keeps machines,
 * over a small fake of the records API. */
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import { clearSession, saveSession } from "@/lib/api/session"
import {
  AGENT_KIND,
  ASSISTANT_AGENT,
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import { router } from "@/router"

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

interface Row {
  kind: string
  id: string
  version: number
  properties: Record<string, unknown>
}
const row = (
  kind: string,
  id: string,
  properties: Record<string, unknown>
): Row => ({ kind, id, version: 7, properties })

const HOST_KEY =
  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcH"
const FINGERPRINT = "SHA256:gNSIRW+2Iyiuvsdp/bgjy38bvWHw6wQm3tuoXrl3WjQ"

const HOME_KEY = "substrate.reamde.dev/core/secret/home-key"

const machine = (properties: Record<string, unknown> = {}) =>
  row(ENVIRONMENT_PROVIDER_KIND, "build", {
    label: "Build machine",
    connect: "agent",
    runtime: "docker",
    enabled: true,
    status: "connected",
    machine: {
      cpus: 8,
      runtimes: [
        { name: "docker", available: true },
        { name: "host", available: true },
        { name: "agentsubstrate", available: false, detail: "No cluster." },
      ],
    },
    ...properties,
  })
const overSSH = (properties: Record<string, unknown> = {}) =>
  machine({
    connect: "ssh",
    status: "confirm",
    offeredHostKey: HOST_KEY,
    ssh: { host: "home.example.com", port: 22, user: "ada", key: HOME_KEY },
    ...properties,
  })
const shop = row(CODE_REPOSITORY_KIND, "shop-code", {
  label: "example/shop",
  repository: "example/shop",
  base: "main",
  directory: ".",
})
const environment = (properties: Record<string, unknown> = {}) =>
  row(ENVIRONMENT_KIND, "shop", {
    label: "Shop",
    provider: `${MCP_SERVER_KIND}/shop`,
    environmentProvider: `${ENVIRONMENT_PROVIDER_KIND}/build`,
    codeRepository: `${CODE_REPOSITORY_KIND}/shop-code`,
    repository: "example/shop",
    base: "main",
    directory: ".",
    runtime: "docker",
    lifecycle: "ondemand",
    enabled: true,
    ...properties,
  })
const moss = row(AGENT_KIND, ASSISTANT_AGENT, { name: "moss" })

interface Write {
  method: string
  path: string
  body?: { properties?: Record<string, unknown>; kind?: string }
}

/** The server: it keeps what is written, gives an environment its
 * connection, and refuses a write that `refuse` picks. */
function show(
  path: string,
  records: Row[],
  refuse: (write: Write) => { status: number; code: string } | undefined = () =>
    undefined
) {
  const store = structuredClone(records)
  const writes: Write[] = []
  let made = 0
  const put = (kind: string, id: string, properties = {}) => {
    const next = { ...row(kind, id, properties), version: 1 }
    store.push(next)
    if (kind === ENVIRONMENT_KIND)
      store.push(
        row(MCP_SERVER_KIND, id, {
          label: "Shop",
          preset: "sandbox",
          enabled: true,
          grantBinding: "binding-1",
          url: `https://machines.invalid/${id}`,
        })
      )
    return next
  }
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      const method = init?.method ?? "GET"
      const parts = decodeURIComponent(url.pathname).split("/").slice(3)
      const kind = parts.slice(0, 3).join("/")
      const id = parts.slice(3).join("/")
      const held = store.find((r) => r.kind === kind && r.id === id)
      if (method === "GET") {
        if (id && held) return Response.json(held)
        const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
          kinds?: string[]
          ids?: string[]
        }
        return Response.json({
          records: store.filter(
            (r) =>
              filter.kinds?.includes(r.kind) &&
              (!filter.ids || filter.ids.includes(r.id))
          ),
        })
      }
      const write: Write = {
        method,
        path: decodeURIComponent(url.pathname),
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      }
      writes.push(write)
      const refused = refuse(write)
      if (refused)
        return Response.json(
          { error: { code: refused.code, message: "Refused." } },
          { status: refused.status }
        )
      if (url.pathname.endsWith("/token"))
        return Response.json({
          provider: "m",
          token: "t",
          command: `install --token example-${++made}`,
        })
      if (/\/(connect|prepare)$/.test(url.pathname)) return Response.json({})
      if (method === "DELETE") {
        store.splice(store.indexOf(held!), 1)
        return new Response(null, { status: 204 })
      }
      if (method === "PATCH") {
        Object.assign(held!.properties, write.body?.properties)
        return Response.json(held)
      }
      return Response.json(
        method === "PUT"
          ? put(kind, id, write.body?.properties)
          : put(write.body!.kind!, `made-${++made}`, write.body?.properties)
      )
    }
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(discoveryQueryOptions.queryKey, {
    features: [
      { name: "agents", stability: "experimental", revision: 17 },
      { name: "machines", stability: "experimental", revision: 1 },
    ],
  })
  const history = createMemoryHistory({ initialEntries: [path] })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider
        router={createRouter({ routeTree: router.routeTree, history })}
      />
    </QueryClientProvider>
  )
  return { writes, store, client, history }
}

const press = async (name: string | RegExp) =>
  fireEvent.click(await screen.findByRole("button", { name }))
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })

/** What TanStack still holds of answers and writes. */
const cached = (client: QueryClient) =>
  JSON.stringify([
    client
      .getQueryCache()
      .getAll()
      .map((q) => q.state.data),
    client
      .getMutationCache()
      .getAll()
      .map((m) => m.state),
  ])

it("leads from an empty list of environments to a machine", async () => {
  show("/sandboxes/environments", [])
  const link = await screen.findByRole("link", { name: "Add machine" })
  expect(link.getAttribute("href")).toBe("/sandboxes/machines/new")
})

it("sends old addresses of a machine to its new ones", async () => {
  const { history } = show("/sandboxes/providers/build/edit", [machine()])
  await waitFor(() =>
    expect(history.location.pathname).toBe("/sandboxes/machines/build/edit")
  )
})

it("lists each machine with its state and hardware", async () => {
  show("/sandboxes/machines", [machine()])
  const link = await screen.findByRole("link", { name: /Build machine/ })
  expect(link.getAttribute("href")).toBe("/sandboxes/machines/build")
  expect(within(link).getByText("Connected")).toBeTruthy()
  expect(within(link).getByText("8 processors")).toBeTruthy()
})

it("shows a new machine's command once and stays until the machine connects", async () => {
  const { writes, store, client } = show("/sandboxes/machines/new", [])
  await screen.findByLabelText("Name")
  type("Name", "Home server")
  await press("Show the command")
  await screen.findByText("install --token example-2")
  expect(writes[0].body).toEqual({
    kind: ENVIRONMENT_PROVIDER_KIND,
    properties: {
      label: "Home server",
      connect: "agent",
      runtime: "docker",
      enabled: true,
    },
  })
  expect(writes[1].path).toBe("/api/v1/machines/made-1/token")
  // The token is in no cache that outlives the page.
  expect(cached(client)).not.toContain("example-2")

  // A new command ends the last one, and says so before it is made.
  await press("Make a new command")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/The last command stops working/)).toBeTruthy()
  expect(writes).toHaveLength(2)
  fireEvent.click(dialog.getByRole("button", { name: "Make a new command" }))
  await screen.findByText("install --token example-3")
  expect(cached(client)).not.toContain("example-3")

  store[0].properties.status = "connected"
  await act(() => client.invalidateQueries({ queryKey: ["records"] }))
  expect(await screen.findByText("Home server is connected")).toBeTruthy()
  expect(
    screen
      .getByRole("link", { name: "Add an environment" })
      .getAttribute("href")
  ).toBe("/sandboxes/environments/new?machine=made-1")
})

it("keeps a command made on a connected machine's page, and no copy of it", async () => {
  const { store, client } = show("/sandboxes/machines/build", [
    machine({ lastSeen: "2030-01-01T10:00:00Z", tokenHash: "x" }),
  ])
  await press("Connect it again")
  await press("Make a new command")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/Chats that work on it can’t go on/)).toBeTruthy()
  fireEvent.click(dialog.getByRole("button", { name: "Make a new command" }))
  await screen.findByText("install --token example-1")
  // The server ends the machine's link with its old token.
  const p = store[0].properties
  Object.assign(p, { status: "waiting", lastSeen: undefined })
  delete p.machine
  await act(() => client.invalidateQueries({ queryKey: ["records"] }))
  await screen.findByText(/^Waiting for Build machine/)
  expect(screen.getAllByText("install --token example-1")).toHaveLength(1)
  expect(cached(client)).not.toContain("example-1")
})

it("says that a machine that is switched off comes back by itself", async () => {
  show("/sandboxes/machines/build", [
    machine({ status: "waiting", lastSeen: "2030-01-01T10:00:00Z" }),
  ])
  await screen.findByText(/comes back by itself/)
  expect(screen.getByText("Not connected")).toBeTruthy()
  expect(
    screen.queryByRole("button", { name: "Make a new command" })
  ).toBeNull()
  expect(screen.getByRole("button", { name: "Connect it again" })).toBeTruthy()
})

it("takes the program off a machine as it got there", async () => {
  show("/sandboxes/machines/build", [overSSH({ status: "connected" })])
  await press("Take the program off the machine")
  expect(await screen.findByText(/rm -rf ~\/\.substrate-agent/)).toBeTruthy()
  expect(screen.queryByText(/--uninstall/)).toBeNull()
  await press("Remove")
  await screen.findByRole("dialog")
  expect(screen.queryByText(/program off the machine too/)).toBeNull()
})

it("leaves the address alone where only the name was changed", async () => {
  const { writes, store, client } = show("/sandboxes/machines/build/edit", [
    overSSH({ status: "connected" }),
  ])
  await screen.findByLabelText("Name")
  type("Name", "Cellar")
  store[0].version = 8
  store[0].properties.lastSeen = "2030-01-01T10:00:00Z"
  await act(() => client.invalidateQueries({ queryKey: ["records"] }))
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toEqual({
    ifVersion: 8,
    properties: { label: "Cellar" },
  })
})

it("does not save over settings that were changed elsewhere", async () => {
  const { writes, store, client } = show("/sandboxes/machines/build/edit", [
    overSSH({ status: "connected" }),
  ])
  await screen.findByLabelText("Name")
  type("User", "grace")
  store[0].version = 8
  store[0].properties.ssh = { host: "new.example.com", user: "ada" }
  await act(() => client.invalidateQueries({ queryKey: ["records"] }))
  expect(screen.getByText(/can’t go on after this change/)).toBeTruthy()
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toMatchObject({ ifVersion: 7 })
})

it("refuses root before anything is written", async () => {
  const { writes } = show("/sandboxes/machines/new", [])
  await screen.findByLabelText("Name")
  type("Name", "Home server")
  fireEvent.click(screen.getByRole("radio", { name: /^SSH/ }))
  type("Address", "home.example.com")
  type("User", "root")
  await press("Connect")
  expect(await screen.findByText(/^Choose an ordinary user/)).toBeTruthy()
  expect(writes).toEqual([])
})

it("shows a first host key as a question and saves it with the address", async () => {
  const { writes } = show("/sandboxes/machines/build", [overSSH()])
  await screen.findByText("Is this your machine?")
  await screen.findByText(FINGERPRINT)
  expect(
    screen.getByText("ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub")
  ).toBeTruthy()
  await press("It’s the same, connect")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toEqual({
    ifVersion: 7,
    properties: {
      ssh: {
        host: "home.example.com",
        port: 22,
        user: "ada",
        key: HOME_KEY,
        hostKey: HOST_KEY,
      },
    },
  })
})

it("warns of another host key and asks twice", async () => {
  const { writes } = show("/sandboxes/machines/build", [
    overSSH({
      ssh: {
        host: "home.example.com",
        user: "ada",
        key: HOME_KEY,
        hostKey: "ssh-ed25519 AAAA",
      },
    }),
  ])
  await screen.findByRole("alert")
  expect(screen.queryByText("Is this your machine?")).toBeNull()
  await press("Trust the new key…")
  expect(writes).toEqual([])
  fireEvent.click(
    within(await screen.findByRole("dialog")).getByRole("button", {
      name: "Trust the new key",
    })
  )
  await waitFor(() => expect(writes).toHaveLength(1))
})

it("names what goes with a machine and removes that first", async () => {
  const { writes, history } = show("/sandboxes/machines/build", [
    machine(),
    environment(),
  ])
  await press("Remove")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/drafts in it: Shop\./)).toBeTruthy()
  fireEvent.click(dialog.getByRole("button", { name: "Remove" }))
  await waitFor(() =>
    expect(history.location.pathname).toBe("/sandboxes/machines")
  )
  expect(writes.map((w) => [w.method, w.path.split("/").at(-1)])).toEqual([
    ["DELETE", "shop"],
    ["DELETE", "build"],
  ])
})

it("saves an environment, its connection's grant for the assistant and a new repository in one go", async () => {
  const { writes, history } = show("/sandboxes/environments/new", [
    machine(),
    moss,
  ])
  await screen.findByLabelText("GitHub repository")
  type("GitHub repository", "https://github.com/example/shop")
  type("Check", "npm test")
  // Only what the machine has is offered, and why the rest is not.
  expect(screen.queryByRole("radio", { name: /Agent Substrate/ })).toBeNull()
  expect(screen.getByText("Agent Substrate").closest("li")?.textContent).toBe(
    "Agent Substrate doesn’t work on Build machine yet. No cluster."
  )
  fireEvent.click(
    screen.getByRole("radio", { name: /Directly on the machine/ })
  )
  await press("Add environment")
  await waitFor(() =>
    expect(history.location.pathname).toBe("/sandboxes/environments/shop")
  )
  expect(writes.map((w) => [w.method, w.body])).toEqual([
    [
      "POST",
      {
        kind: CODE_REPOSITORY_KIND,
        properties: {
          label: "example/shop",
          repository: "example/shop",
          base: "main",
          directory: ".",
          checkCommand: "npm test",
        },
      },
    ],
    [
      "PUT",
      {
        ifVersion: 0,
        properties: {
          label: "shop",
          environmentProvider: `${ENVIRONMENT_PROVIDER_KIND}/build`,
          codeRepository: `${CODE_REPOSITORY_KIND}/made-1`,
          runtime: "host",
          lifecycle: "ondemand",
          enabled: true,
        },
      },
    ],
    [
      "POST",
      {
        kind: GRANT_KIND,
        properties: expect.objectContaining({
          agent: `${AGENT_KIND}/${ASSISTANT_AGENT}`,
          provider: `${MCP_SERVER_KIND}/shop`,
          binding: "binding-1",
          automatic: ["workspace_open", "workspace_check", "workspace_exec"],
        }),
      },
    ],
  ])
})

it("gives an environment another id where a removed one keeps its own", async () => {
  const { writes, history } = show(
    "/sandboxes/environments/new",
    [machine(), shop],
    (write) =>
      write.path.endsWith("/environment/shop")
        ? { status: 409, code: "conflict" }
        : undefined
  )
  await press("Add environment")
  await waitFor(() =>
    expect(history.location.pathname).toMatch(
      /^\/sandboxes\/environments\/shop-[a-z0-9]{1,5}$/
    )
  )
  expect(writes).toHaveLength(2)
})

it("offers the assistant again when its grant could not be made", async () => {
  let refuse = true
  const { writes, history } = show(
    "/sandboxes/environments/new",
    [machine(), shop, moss],
    (write) =>
      write.body?.kind === GRANT_KIND && refuse
        ? { status: 503, code: "unavailable" }
        : undefined
  )
  await press("Add environment")
  await waitFor(() =>
    expect(history.location.pathname).toBe("/sandboxes/environments/shop")
  )
  refuse = false
  await press("Let Moss use it")
  await waitFor(() =>
    expect(writes.filter((w) => w.body?.kind === GRANT_KIND)).toHaveLength(2)
  )
  expect(await screen.findByText(/^Moss\. Agents work in drafts/)).toBeTruthy()
})

it("shows why a preparation failed, the end of its output, and prepares again", async () => {
  const { writes } = show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({
      status: "failed",
      statusDetail: "The setup command ended with code 1.\n\nnpm error one",
    }),
  ])
  await screen.findByText("The setup command ended with code 1.")
  expect(screen.getByLabelText("Output of the preparation").textContent).toBe(
    "npm error one"
  )
  await press("Prepare again")
  await waitFor(() =>
    expect(writes.map((w) => [w.method, w.path])).toEqual([
      ["POST", "/api/v1/environments/shop/prepare"],
    ])
  )
})

it("leads from an environment out of reach to its machine", async () => {
  show("/sandboxes/environments/shop", [
    machine({ status: "error" }),
    shop,
    environment({ status: "unreachable", statusAt: "2030-01-01T10:00:00Z" }),
  ])
  await screen.findByText(/has not answered since/)
  expect(screen.queryByRole("button", { name: "Prepare again" })).toBeNull()
})

it("shows an environment as paused while its machine is", async () => {
  const rows = [
    machine({ enabled: false }),
    shop,
    environment({ status: "ready" }),
  ]
  show("/sandboxes/environments/shop", rows)
  await screen.findByText(/is paused\. Agents can’t start work here/)
  expect(screen.queryByText(/Agents can work here/)).toBeNull()
  cleanup()
  show("/sandboxes/environments", rows)
  const link = await screen.findByRole("link", { name: /Shop/ })
  expect(within(link).getByText("Paused")).toBeTruthy()
})

it("offers no paused machine for a new environment", async () => {
  const { writes } = show("/sandboxes/environments/new?machine=build", [
    machine({ enabled: false }),
    shop,
  ])
  await screen.findByText(/^Paused, so not offered here/)
  fireEvent.click(screen.getByRole("button", { name: "Machine" }))
  expect(screen.queryByRole("option", { name: /Build machine/ })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Add environment" }))
  expect(await screen.findByText("Choose a machine.")).toBeTruthy()
  expect(writes).toEqual([])
})

it("says what another repository token ends before it is saved", async () => {
  show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({ status: "ready", checkoutToken: "sealed" }),
  ])
  await press("Change token")
  expect(screen.queryByText(/can’t go on after this change/)).toBeNull()
  type("Read-only GitHub token", "example-token-000000")
  expect(
    screen.getByText(/^Publish or close the open drafts here before you save/)
  ).toBeTruthy()
})

it("links the commit that an environment was prepared from", async () => {
  const sha = "0123456789abcdef0123456789abcdef01234567"
  show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({ status: "ready", commit: sha }),
  ])
  const commit = await screen.findByRole("link", { name: /^0123456 / })
  expect(commit.getAttribute("href")).toBe(
    `https://github.com/example/shop/commit/${sha}`
  )
})

it("says nothing of a commit it does not know", async () => {
  show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({ status: "ready", statusAt: "2030-01-01T10:00:00Z" }),
  ])
  expect(await screen.findByText(/^Ready since [-0-9: ]+\.$/)).toBeTruthy()
})

it("writes where Agent Substrate is only where the owner says so", async () => {
  const { writes } = show("/sandboxes/machines/build/edit", [
    machine({ agentSubstrate: { space: "team", workers: "size=large" } }),
  ])
  await screen.findByLabelText("Name")
  type("Atespace", "")
  type("Image registry", " registry.example.com/shop ")
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toEqual({
    label: "Build machine",
    agentSubstrate: {
      registry: "registry.example.com/shop",
      workers: "size=large",
    },
  })
})

it("gives the machine the search for Agent Substrate back", async () => {
  const { writes } = show("/sandboxes/machines/build/edit", [
    machine({ agentSubstrate: { space: "team" } }),
  ])
  await screen.findByLabelText("Name")
  type("Atespace", "")
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toMatchObject({ agentSubstrate: null })
})

it("removes a repository token together with its binding", async () => {
  const { writes } = show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({
      status: "ready",
      checkoutToken: "sealed",
      checkoutBinding: "b",
    }),
  ])
  await press("Remove token")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/can’t go on after this change/)).toBeTruthy()
  fireEvent.click(dialog.getByRole("button", { name: "Remove token" }))
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toEqual({
    checkoutBinding: null,
    checkoutToken: null,
  })
})

it("saves only the settings that were changed, and says what a change ends", async () => {
  const { writes } = show("/sandboxes/environments/shop/edit", [
    machine(),
    shop,
    environment({ runtime: "host", packages: ["ripgrep", "jq"], cpus: 2 }),
  ])
  await screen.findByLabelText("Name")
  type("Processors", "4")
  expect(screen.queryByText(/can’t go on after this change/)).toBeNull()
  fireEvent.click(screen.getByRole("radio", { name: /Docker container/ }))
  expect(screen.getByText(/can’t go on after this change/)).toBeTruthy()
  fireEvent.click(
    screen.getByRole("radio", { name: /Directly on the machine/ })
  )
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toEqual({ cpus: 4 })
})

it("says what other code does to the environments that use a repository", async () => {
  const worker = row(ENVIRONMENT_PROVIDER_KIND, "bench", {
    label: "Bench",
    connect: "worker",
    runtime: "docker",
    enabled: true,
  })
  const byHand = environment({
    label: "Old shop",
    environmentProvider: `${ENVIRONMENT_PROVIDER_KIND}/bench`,
  })
  show("/sandboxes/repositories/shop-code/edit", [
    machine(),
    worker,
    shop,
    environment(),
    { ...byHand, id: "old-shop" },
  ])
  await screen.findByLabelText("Branch")
  type("Check", "npm test")
  expect(screen.queryByText(/open drafts/)).toBeNull()
  type("Branch", "next")
  expect(screen.getByText(/open drafts in Shop before you/)).toBeTruthy()
  expect(screen.getByText(/can work in Old shop after/)).toBeTruthy()
})
