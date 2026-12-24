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
  AGENT_OVERRIDE_KIND,
  ASSISTANT_AGENT,
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
  WATCH_KIND,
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

const SECRET_KIND = "substrate.reamde.dev/core/secret"
const PUBLIC_KEY = "ssh-ed25519 AAAAexample"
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
    undefined,
  revisions: { machines: number; secrets?: number } = { machines: 1 }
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
      if (url.pathname.endsWith("/secrets/ssh-key")) {
        const { secret, displayName } = write.body as Record<string, string>
        put(SECRET_KIND, secret, { displayName, publicKey: PUBLIC_KEY })
        return Response.json({ id: secret })
      }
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
    server: { version: "0.9.0" },
    features: [
      { name: "agents", stability: "experimental", revision: 17 },
      ...Object.entries(revisions).map(([name, revision]) => ({
        name,
        stability: "experimental" as const,
        revision,
      })),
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
    environment({ checkoutToken: "sealed" }),
  ])
  await press("Connect it again")
  await press("Make a new command")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/Chats that work on it can’t go on/)).toBeTruthy()
  expect(
    dialog.getByText(/can’t get to their drafts from a chat.* files stay on/)
  ).toBeTruthy()
  expect(
    dialog.getByText(/^The secrets of Shop .*its key or token again/)
  ).toBeTruthy()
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

it("says that a pause lets go on what runs", async () => {
  show("/sandboxes/machines/build", [machine()])
  await press("Pause")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/What already runs goes on to its end/)).toBeTruthy()
  cleanup()
  show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({ enabled: false }),
  ])
  await screen.findByText(/What already runs goes on to its end/)
})

it("says that a machine runs the program of another version, and how it gets this one", async () => {
  const at = (agentVersion: string, properties = {}) => ({
    status: "connected",
    machine: { cpus: 8, agentVersion },
    ...properties,
  })
  show("/sandboxes/machines/build", [machine(at("0.8.0"))])
  await screen.findByText(/^Version 0.8.0. This server has version 0.9.0. Run/)
  expect(screen.getByText(/install\.sh \| sh$/)).toBeTruthy()
  cleanup()
  show("/sandboxes/machines/build", [overSSH(at("0.8.0"))])
  await screen.findByText(/brings it by itself once no command runs there/)
  expect(screen.queryByText(/install\.sh \| sh$/)).toBeNull()
  cleanup()
  show("/sandboxes/machines/build", [machine(at("0.9.0"))])
  await screen.findByText("Version 0.9.0")
  cleanup()

  const listed = async (row: Row) => {
    show("/sandboxes/machines", [row])
    const link = await screen.findByRole("link", { name: /Build machine/ })
    const said = within(link).queryByText(/another version than this server/)
    cleanup()
    return !!said
  }
  expect(await listed(machine(at("0.8.0")))).toBe(true)
  expect(await listed(machine(at("0.9.0")))).toBe(false)
  expect(await listed(overSSH(at("0.8.0")))).toBe(false)
})

it("mentions a running command before a machine is removed", async () => {
  const watch = (kind: string) =>
    row(WATCH_KIND, "w1", {
      kind,
      state: "active",
      server: { ref: `${MCP_SERVER_KIND}/shop` },
    })
  const rows = [machine(), shop, environment()]
  show("/sandboxes/machines/build", [...rows, watch("sandboxexec")])
  await press("Remove")
  await screen.findByText(/^A command still runs or waits in Shop\./)
  cleanup()
  show("/sandboxes/machines/build", [...rows, watch("githubci")])
  await press("Remove")
  await screen.findByRole("dialog")
  await act(() => new Promise((resolve) => setTimeout(resolve, 50)))
  expect(screen.queryByText(/^A command still runs/)).toBeNull()
})

it("starts a chat with the environment chosen, where an agent may use it", async () => {
  const connection = (status: string) =>
    row(MCP_SERVER_KIND, "shop", {
      label: "Shop",
      preset: "sandbox",
      enabled: true,
      status,
      grantBinding: "b1",
      policy: { mode: "readwrite" },
      discoveredTools: [{ name: "workspace_open" }, { name: "workspace_read" }],
    })
  const granted = (binding: string) =>
    row(GRANT_KIND, "g1", {
      agent: `${AGENT_KIND}/${ASSISTANT_AGENT}`,
      provider: `${MCP_SERVER_KIND}/shop`,
      binding,
      tools: ["workspace_open", "workspace_read"],
    })
  const grant = granted("b1")
  const rows = [machine(), shop, moss, environment({ status: "ready" })]
  show("/sandboxes/environments/shop", [
    ...rows,
    connection("connected"),
    grant,
  ])
  const link = await screen.findByRole("link", { name: "Start a chat here" })
  const to = new URL(link.getAttribute("href")!, "https://example.test")
  expect(to.pathname).toBe("/agents")
  expect(to.searchParams.get("environment")).toBe("shop")
  expect(to.searchParams.get("agent")).toBe(ASSISTANT_AGENT)
  for (const without of [
    [...rows, connection("connected")],
    [...rows, connection("connected"), granted("b0")],
    [...rows, connection("pending"), grant],
  ]) {
    cleanup()
    show("/sandboxes/environments/shop", without)
    await screen.findByText(/^None\. An agent opens one/)
    expect(screen.queryByRole("link", { name: "Start a chat here" })).toBeNull()
  }
})

it("takes the program off a machine as it got there", async () => {
  show("/sandboxes/machines/build", [overSSH({ status: "connected" })])
  await press("Take the program off the machine")
  expect(await screen.findByText(/rm -rf ~\/\.substrate-agent/)).toBeTruthy()
  expect(screen.queryByText(/--uninstall/)).toBeNull()
  await press("Remove")
  await screen.findByRole("dialog")
  const dialog = within(screen.getByRole("dialog"))
  expect(dialog.getByText(/stays on the machine .* as ada after/)).toBeTruthy()
  expect(dialog.getByText(/rm -rf ~\/\.substrate-agent/)).toBeTruthy()
})

it("says before a removal what stays on the machine", async () => {
  const states: [Record<string, unknown>, Row[], RegExp][] = [
    [{}, [environment()], /To have them deleted there too, remove the envir/],
    [
      { status: "waiting", lastSeen: "2030-01-01T10:00:00Z" },
      [environment()],
      /is not connected, so the files of this environment stay on it/,
    ],
    [
      { enabled: false },
      [environment()],
      /is paused, .* resume it, remove it first/,
    ],
    [
      { status: "error", lastSeen: "2030-01-01T10:00:00Z" },
      [],
      /files of environments that you removed meanwhile may still be on it/,
    ],
  ]
  for (const [properties, environments, words] of states) {
    show("/sandboxes/machines/build", [machine(properties), ...environments])
    await press("Remove")
    const dialog = within(await screen.findByRole("dialog"))
    expect(dialog.getByText(words)).toBeTruthy()
    cleanup()
  }
  show("/sandboxes/machines/build", [machine()])
  await press("Remove")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.queryByText(/files/)).toBeNull()
})

it("gives the line that lets the key in apart, to copy", async () => {
  const line = "ssh-ed25519 AAAAexample substrate"
  show("/sandboxes/machines/build", [
    overSSH({
      status: "error",
      statusDetail: `The machine does not accept the key. Add this line: ${line}`,
    }),
  ])
  expect(await screen.findByText(line)).toBeTruthy()
  expect(screen.getByRole("button", { name: "Copy line" })).toBeTruthy()
  expect(screen.getByText(/Add this line:$/)).toBeTruthy()
})

it("says to name the program where a machine has two", async () => {
  show("/sandboxes/machines/build", [machine()])
  await press("Take the program off the machine")
  expect(await screen.findByText(/--uninstall/)).toBeTruthy()
  expect(screen.getByText(/takes off another one/)).toBeTruthy()
  await press("Remove")
  const dialog = within(await screen.findByRole("dialog"))
  expect(dialog.getByText(/goes on running\. Copy this command/)).toBeTruthy()
  expect(dialog.getByText(/--uninstall/)).toBeTruthy()
})

it("refuses a command that is longer than a machine takes, at its field", async () => {
  const { writes } = show("/sandboxes/repositories/new", [])
  await screen.findByLabelText("GitHub repository")
  type("GitHub repository", "example/shop")
  type("Check", "é".repeat(2049))
  expect(screen.getByText(/4,098 bytes, .* takes 4,096 at most/)).toBeTruthy()
  await press("Add repository")
  await waitFor(() =>
    expect(screen.getAllByText(/takes 4,096 at most/)).toHaveLength(2)
  )
  expect(writes).toEqual([])
  type("Check", "é".repeat(2048))
  await press("Add repository")
  await waitFor(() => expect(writes).toHaveLength(1))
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

it("says what waits on a machine to be deleted", async () => {
  show("/sandboxes/machines/build", [
    machine({ enabled: false, removing: ["shop", "till"] }),
  ])
  await screen.findByText(
    "2 removed environments still have files on this machine. Substrate deletes them when the machine is connected again."
  )
})

it("says what a connected machine keeps for another server", async () => {
  const detail =
    'This machine also keeps environments that this server has no record of: "pantry".'
  show("/sandboxes/machines/build", [machine({ statusDetail: detail })])
  await screen.findByText(detail)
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
          // Directly on the machine, the owner has to turn that on.
          automatic: [],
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

const KEYS = { machines: 2, secrets: 1 }
const deployKey = row(SECRET_KIND, "shop-key", {
  displayName: "Shop deploy key",
  publicKey: PUBLIC_KEY,
})
const DEPLOY_KEYS = "https://github.com/example/shop/settings/keys/new"
const deployKeys = () =>
  screen.getByRole("link", { name: /^the deploy keys of example\/shop/ })

it("makes an SSH key for a repository and says where on GitHub it goes", async () => {
  const { writes, client } = show(
    "/sandboxes/environments/shop",
    [machine(), shop, environment({ status: "failed" })],
    undefined,
    KEYS
  )
  await screen.findByText(/needs an SSH key or a GitHub token that can read it/)
  await press("Choose key or token")
  expect(screen.getByText(/^An SSH key made for this repository/)).toBeTruthy()
  await press("New SSH key")
  const dialog = within(await screen.findByRole("dialog"))
  fireEvent.change(dialog.getByLabelText("Name"), {
    target: { value: "Shop deploy key" },
  })
  fireEvent.click(dialog.getByRole("button", { name: "Make key" }))
  expect(await screen.findByText(PUBLIC_KEY)).toBeTruthy()
  expect(screen.getByRole("button", { name: "Copy public key" })).toBeTruthy()
  expect(deployKeys().getAttribute("href")).toBe(DEPLOY_KEYS)
  expect(screen.getByText(/leave “Allow write access” off/)).toBeTruthy()
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(2))
  expect(writes[1].body?.properties).toEqual({
    checkoutTokenFrom: `${SECRET_KIND}/shop-deploy-key`,
  })
  await client.invalidateQueries({ queryKey: ["records"] })

  // It is on the page for as long as the repository was not read with it.
  expect(await screen.findByText(/^An SSH key is set\./)).toBeTruthy()
  expect(screen.getByRole("button", { name: "Remove SSH key" })).toBeTruthy()
  expect(deployKeys()).toBeTruthy()
  cleanup()
  show(
    "/sandboxes/environments/shop",
    [
      machine(),
      shop,
      deployKey,
      environment({
        status: "ready",
        checkoutTokenFrom: `${SECRET_KIND}/shop-key`,
      }),
    ],
    undefined,
    KEYS
  )
  await screen.findByText(/^An SSH key is set\./)
  expect(screen.queryByText(PUBLIC_KEY)).toBeNull()
})

it("offers no SSH key where the server knows tokens alone", async () => {
  show(
    "/sandboxes/environments/shop",
    [machine(), shop, deployKey, environment({ status: "failed" })],
    undefined,
    { machines: 1, secrets: 1 }
  )
  await screen.findByText(/needs a GitHub token that can read it/)
  await press("Choose token")
  expect(screen.getByLabelText("Read-only GitHub token")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "New SSH key" })).toBeNull()
})

it("says why the server refuses a saved key, and saves it again as a key", async () => {
  const using = {
    status: "ready",
    needs: ["token"],
    checkoutTokenFrom: `${SECRET_KIND}/shop-key`,
  }
  const { writes } = show(
    "/sandboxes/environments/shop",
    [machine(), shop, deployKey, environment(using)],
    () => ({ status: 422, code: "validation" }),
    KEYS
  )
  await press("Save SSH key again")
  await waitFor(() => expect(writes).toHaveLength(1))
  await screen.findByText("Couldn’t save it: Refused.")
  await press("Change key or token")
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(2))
  expect(await screen.findAllByText("Couldn’t save it: Refused.")).toHaveLength(
    2
  )
})

it("takes a saved SSH key for the private repository of a new environment", async () => {
  const { writes } = show(
    "/sandboxes/environments/new",
    [machine(), shop, deployKey],
    undefined,
    KEYS
  )
  fireEvent.click(
    await screen.findByRole("checkbox", {
      name: /^The repository is private/,
    })
  )
  await press("Add environment")
  await screen.findByText(
    "Choose an SSH key or a token for the private repository."
  )
  await press("SSH key or token")
  fireEvent.click(
    await screen.findByRole("option", { name: "Shop deploy key" })
  )
  expect(deployKeys().getAttribute("href")).toBe(DEPLOY_KEYS)
  await press("Add environment")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toMatchObject({
    checkoutTokenFrom: `${SECRET_KIND}/shop-key`,
  })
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

const SHOP_KEY = "substrate.reamde.dev/core/secret/shop-key"
const VARIABLES = [
  { name: "LOG_LEVEL", value: "debug" },
  { name: "SHOP_KEY", from: SHOP_KEY },
]
const NOT_SENT =
  "The secrets of its variables were not sent. They were saved for another machine or repository, before the machine was confirmed, or before a request changed what runs with them. Save its variables again."

it("does not call an environment ready that needs its owner, and saves the same variables again", async () => {
  const rows = [
    machine(),
    shop,
    environment({
      status: "ready",
      statusDetail: NOT_SENT,
      needs: ["variables"],
      variables: VARIABLES,
    }),
  ]
  const { writes } = show("/sandboxes/environments/shop", rows)
  await screen.findByText(NOT_SENT)
  expect(screen.getByText("Needs you")).toBeTruthy()
  expect(screen.queryByText(/Agents can work here/)).toBeNull()
  await press("Save variables again")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body).toEqual({
    ifVersion: 7,
    properties: { variables: VARIABLES },
  })
  cleanup()

  // The list of variables offers the same where nothing in it was changed.
  const form = show("/sandboxes/environments/shop", rows)
  await press("Save as they are")
  await waitFor(() => expect(form.writes).toHaveLength(1))
  expect(form.writes[0].body?.properties).toEqual({ variables: VARIABLES })
  cleanup()

  show("/sandboxes/environments", rows)
  const link = await screen.findByRole("link", { name: /Shop/ })
  expect(within(link).getByText("Needs you")).toBeTruthy()
  expect(within(link).queryByText(NOT_SENT)).toBeNull()
})

it("says once what has to be saved while the environment prepares", async () => {
  const preparing = (statusDetail: string) => [
    machine(),
    shop,
    environment({
      status: "preparing",
      statusDetail,
      needs: ["variables"],
      variables: VARIABLES,
    }),
  ]
  show(
    "/sandboxes/environments/shop",
    preparing(`${NOT_SENT} Getting the code.`)
  )
  await screen.findByRole("button", { name: "Save variables again" })
  expect(screen.getAllByText(/Save its variables again/)).toHaveLength(1)
  cleanup()
  show("/sandboxes/environments/shop", preparing("Getting the code."))
  await screen.findByRole("button", { name: "Save variables again" })
  expect(screen.getAllByText(/Save its variables again/)).toHaveLength(1)
})

it("says why the same variables could not be saved again", async () => {
  show(
    "/sandboxes/environments/shop",
    [
      machine(),
      shop,
      environment({
        status: "ready",
        needs: ["variables"],
        variables: VARIABLES,
      }),
    ],
    () => ({ status: 422, code: "validation" })
  )
  await screen.findByText(
    "Save its variables again before commands can run here."
  )
  await press("Save variables again")
  expect(await screen.findByText("Couldn’t save it: Refused.")).toBeTruthy()
})

it("saves a token from Secrets again at once and asks for a typed one", async () => {
  const needing = (token: Record<string, unknown>) => [
    machine(),
    shop,
    environment({ status: "ready", needs: ["token"], ...token }),
  ]
  const { writes } = show(
    "/sandboxes/environments/shop",
    needing({ checkoutTokenFrom: SHOP_KEY })
  )
  await press("Save token again")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toEqual({ checkoutTokenFrom: SHOP_KEY })
  cleanup()

  const typed = show(
    "/sandboxes/environments/shop",
    needing({ checkoutToken: "sealed" })
  )
  fireEvent.click(
    await screen.findByRole("link", { name: "Enter token again" })
  )
  type("Read-only GitHub token", "example-token-000000")
  await press("Save token")
  await waitFor(() => expect(typed.writes).toHaveLength(1))
  expect(typed.writes[0].body?.properties).toEqual({
    checkoutToken: "example-token-000000",
  })
})

it("leads from a machine to its environments that need their owner", async () => {
  const rows = (properties: Record<string, unknown>) => [
    overSSH(properties),
    shop,
    environment({ status: "ready", needs: ["variables", "token"] }),
    { ...environment({ label: "Docs", status: "ready" }), id: "docs" },
  ]
  show("/sandboxes/machines/build", rows({ status: "connected" }))
  const item = (await screen.findByText("An environment needs you"))
    .parentElement!
  expect(within(item).getByRole("listitem").textContent).toBe(
    "Shop: its variables and its key or token"
  )
  expect(within(item).getByRole("link").getAttribute("href")).toBe(
    "/sandboxes/environments/shop"
  )
  cleanup()

  // Saved before the key is confirmed, it would have to be saved once more.
  show("/sandboxes/machines/build", rows({}))
  await screen.findByText("Is this your machine?")
  expect(screen.queryByText("An environment needs you")).toBeNull()
  cleanup()
  show("/sandboxes/environments/shop", rows({}))
  await screen.findByText(/^Confirm the key of/)
  for (const name of ["Save variables again", "Save as they are"])
    expect(screen.queryByRole("button", { name })).toBeNull()
})

it("leads from a wrong branch to the settings of the repository", async () => {
  show("/sandboxes/environments/shop", [
    machine(),
    shop,
    environment({
      status: "failed",
      statusDetail: "example/shop has no branch main.",
    }),
  ])
  for (const name of ["Change them", "Edit repository"])
    expect(
      (await screen.findByRole("link", { name })).getAttribute("href")
    ).toBe("/sandboxes/repositories/shop-code/edit")
})

it("says what works without a GitHub account, and gives each environment a name of its own", async () => {
  const { writes } = show("/sandboxes/environments/new", [
    machine(),
    shop,
    { ...environment({ label: "shop" }), id: "first" },
  ])
  const help = await screen.findByText(/^No GitHub account yet/)
  expect(help.textContent).toBe(
    "No GitHub account yet. Without one, agents can work on a public repository and run its commands and tests, but can’t open a pull request. Connect one under Providers."
  )
  await press("Add environment")
  await waitFor(() => expect(writes.length).toBeGreaterThan(0))
  expect(writes[0].body?.properties?.label).toBe("shop on Build machine")
  cleanup()
  const { writes: next } = show("/sandboxes/environments/new", [
    machine(),
    shop,
    { ...environment({ label: "shop" }), id: "first" },
    { ...environment({ label: "shop on Build machine" }), id: "second" },
  ])
  fireEvent.click(
    await screen.findByRole("radio", { name: /Directly on the machine/ })
  )
  await press("Add environment")
  await waitFor(() => expect(next.length).toBeGreaterThan(0))
  expect(next[0].body?.properties?.label).toBe("shop directly on Build machine")
})

const COMMANDS = ["workspace_open", "workspace_check", "workspace_exec"]

it("lets the assistant work without a question for each command where that is on", async () => {
  const { writes } = show("/sandboxes/environments/new", [
    machine(),
    shop,
    moss,
  ])
  const free = await screen.findByRole("checkbox", {
    name: /without asking/,
  })
  expect((free as HTMLInputElement).checked).toBe(true)
  await press("Add environment")
  await waitFor(() => expect(writes).toHaveLength(3))
  expect(writes[1].body?.properties?.automatic).toEqual(COMMANDS)
  expect(writes[2].body).toMatchObject({
    kind: AGENT_OVERRIDE_KIND,
    properties: { autonomy: "auto" },
  })
})

it("leaves a stricter review alone unless the owner says otherwise", async () => {
  show("/sandboxes/environments/new", [
    machine(),
    shop,
    moss,
    row(AGENT_OVERRIDE_KIND, "o", {
      agent: `${AGENT_KIND}/${ASSISTANT_AGENT}`,
      autonomy: "ask",
    }),
  ])
  await waitFor(() =>
    expect(
      screen.getByRole<HTMLInputElement>("checkbox", {
        name: /without asking/,
      }).checked
    ).toBe(false)
  )
})

it("turns the questions of the assistant off and on for one environment", async () => {
  const access = (automatic: string[]) =>
    row(GRANT_KIND, "g", {
      agent: `${AGENT_KIND}/${ASSISTANT_AGENT}`,
      provider: `${MCP_SERVER_KIND}/shop`,
      tools: [...COMMANDS, "run_script"],
      automatic,
      binding: "b",
    })
  const { writes } = show("/sandboxes/environments/shop", [
    machine(),
    shop,
    moss,
    environment({ status: "ready" }),
    access(["run_script"]),
  ])
  const box = () =>
    screen.findByRole<HTMLInputElement>("checkbox", { name: /without asking/ })
  expect((await box()).checked).toBe(false)
  expect(screen.getByText(/^Now Moss asks you before each/)).toBeTruthy()
  fireEvent.click(await box())
  await waitFor(() => expect(writes).toHaveLength(2))
  expect(writes[0].body?.properties).toMatchObject({
    binding: "b",
    automatic: ["run_script", ...COMMANDS],
  })
  expect(writes[1].body?.properties?.autonomy).toBe("auto")
  await waitFor(async () => expect((await box()).checked).toBe(true))
  await waitFor(async () => expect((await box()).disabled).toBe(false))
  // Off is for this environment alone: Auto stays for the others.
  fireEvent.click(await box())
  await waitFor(() => expect(writes).toHaveLength(3))
  expect(writes[2].body?.properties).toEqual({
    binding: "b",
    automatic: ["run_script"],
  })
})

it.each([false, true])(
  "asks again before each command once an environment leaves its container, unless told otherwise (%s)",
  async (keep) => {
    const { writes } = show("/sandboxes/environments/shop/edit", [
      machine(),
      shop,
      environment({ status: "ready" }),
      row(GRANT_KIND, "g", {
        agent: `${AGENT_KIND}/${ASSISTANT_AGENT}`,
        provider: `${MCP_SERVER_KIND}/shop`,
        tools: [...COMMANDS, "run_script"],
        automatic: ["workspace_exec", "run_script"],
        binding: "b",
      }),
    ])
    await screen.findByLabelText("Name")
    expect(screen.queryByRole("checkbox", { name: /still open/ })).toBeNull()
    fireEvent.click(screen.getByRole("radio", { name: /^Directly on/ }))
    const box = await screen.findByRole<HTMLInputElement>("checkbox", {
      name: /^Moss may still open drafts/,
    })
    expect(box.checked).toBe(false)
    if (keep) fireEvent.click(box)
    await press("Save")
    await waitFor(() => expect(writes).toHaveLength(keep ? 1 : 2))
    if (!keep)
      expect(writes[0].body?.properties).toEqual({
        binding: "b",
        automatic: ["run_script"],
      })
    expect(writes.at(-1)!.body?.properties).toEqual({ runtime: "host" })
  }
)

it("leads from an environment without a GitHub account to the choice of one", async () => {
  show("/sandboxes/environments/shop", [machine(), shop, environment()])
  await screen.findByText(/^No GitHub account yet, so agents can’t/)
  expect(
    screen.getByRole("link", { name: "Choose account" }).getAttribute("href")
  ).toBe("/sandboxes/environments/shop/edit#environment-account")
})

it("takes an environment's secrets along to another machine, and says so first", async () => {
  const other = {
    ...overSSH({ label: "Home server", offeredHostKey: undefined }),
    id: "home",
  }
  const { writes } = show("/sandboxes/environments/shop/edit", [
    machine(),
    other,
    shop,
    environment({ variables: VARIABLES, checkoutToken: "sealed" }),
  ])
  await screen.findByLabelText("Name")
  expect(screen.queryByText(/^Saving also gives its variables/)).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Machine" }))
  fireEvent.click(await screen.findByRole("option", { name: /Home server/ }))
  expect(screen.getByText(/^Saving also gives its variables/)).toBeTruthy()
  expect(screen.getByText(/^The one saved here isn’t taken along/)).toBeTruthy()
  expect(screen.getByText(/^Confirm the key of Home server first/)).toBeTruthy()
  type("Read-only GitHub token", "example-token-000000")
  await press("Save")
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(writes[0].body?.properties).toEqual({
    environmentProvider: `${ENVIRONMENT_PROVIDER_KIND}/home`,
    variables: VARIABLES,
    checkoutToken: "example-token-000000",
  })
})

it("says before saving that another user or branch asks for the secrets again", async () => {
  const rows = [
    overSSH({ status: "connected" }),
    shop,
    environment({ variables: VARIABLES, checkoutToken: "sealed" }),
  ]
  show("/sandboxes/machines/build/edit", rows)
  await screen.findByLabelText("User")
  expect(screen.queryByText(/The secrets of Shop/)).toBeNull()
  type("User", "grace")
  expect(
    screen.getByText(
      /The secrets of Shop.*its variables and its key or token again/
    )
  ).toBeTruthy()
  cleanup()
  show("/sandboxes/repositories/shop-code/edit", rows)
  await screen.findByLabelText("Branch")
  type("Branch", "next")
  expect(screen.getByText(/^The secrets of Shop were saved/)).toBeTruthy()
})
