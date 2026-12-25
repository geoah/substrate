// @vitest-environment jsdom
/** One provider's page, over Google with two accounts: the four set-up
 * steps say which one is current and do it (sign-in details, then an
 * account, created and connected in one press); the accounts say how their
 * sync is doing in plain words and take the existing verbs (Sync now is a
 * PATCH of `syncRequestedAt` then a wake of the on-request trigger, Pause a
 * PATCH of `syncPaused`, Disconnect a DELETE after a confirmation); the
 * header pauses and removes the provider, each confirmed; and the same
 * address serves any other package this repository holds. */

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
import type { ReactElement } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { seedActors } from "@/lib/actors.test-fixtures"

import { Toaster } from "@/components/ui/toast"
import { SUBSTRATE_OAUTH_SOURCE } from "@/lib/api/bundles"
import { ConsolePreferencesContext } from "@/hooks/use-console-preferences"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import type {
  BundleStatus,
  CatalogItem,
  ChangeRow,
  KindInfo,
  SubstrateRecord,
  SyncStatus,
  TriggerStatus,
} from "@/lib/api/types"

const navigate = vi.fn().mockResolvedValue(undefined)
let params = { authority: "providers.substrate.reamde.dev", pkg: "google" }
let search: { account?: string; connected?: string; error?: string } = {}

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => navigate,
  Link: ({
    to,
    params: linkParams,
    children,
    ...rest
  }: {
    to: string
    params?: Record<string, string>
    children: React.ReactNode
  } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a data-to={to} data-params={JSON.stringify(linkParams ?? {})} {...rest}>
      {children}
    </a>
  ),
}))

vi.mock("@/router", () => ({
  providerRoute: { useParams: () => params, useSearch: () => search },
}))

import { ProviderPage } from "./provider"

beforeEach(() => seedActors())

const GOOGLE = "providers.substrate.reamde.dev/google"
const ACCOUNT = `${GOOGLE}/account`
const CONFIG = `${GOOGLE}/config`
const CONTACT = `${GOOGLE}/contact`
const HOME = "ada.example.com"
const STATUS_PATH = "/api/v1/substrate.reamde.dev/core/bundle/status"
const BUNDLE_PATH = "/api/v1/substrate.reamde.dev/core/bundle"
const CATALOG_PATH = "/api/v1/catalog"
const CONSENT_URL = "https://accounts.google.com/o/oauth2/v2/auth?x=1"
const HOUR_AGO = new Date(Date.now() - 2 * 3600_000).toISOString()

function jsonResponse(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
  })
}

function kind(
  identity: string,
  traits: string[],
  properties: Record<string, unknown> = {},
  purpose?: string
): KindInfo {
  const [authority, pkg, name] = identity.split("/")
  return {
    identity,
    name,
    authority,
    package: pkg,
    version: 1,
    source: "published",
    description: `the ${name} kind`,
    definition: {
      traits,
      properties,
      names: { singular: name },
      ...(purpose && { purpose }),
    },
  }
}

const KINDS: KindInfo[] = [
  kind(
    ACCOUNT,
    [
      "substrate.reamde.dev/core/accountconfig",
      "substrate.reamde.dev/core/sync",
    ],
    {
      email: { type: "email", writer: "system" },
      enabledGmail: { type: "bool", writer: "person", displayName: "Gmail" },
      enabledContacts: {
        type: "bool",
        writer: "person",
        displayName: "Contacts",
      },
      syncFrequency: {
        type: "enum",
        values: [
          { value: "hourly", label: "Every hour" },
          { value: "daily", label: "Every day" },
        ],
        default: "daily",
        writer: "person",
      },
      syncState: { type: "string", writer: ["function", "agent"] },
      syncPaused: { type: "bool", writer: "person", displayName: "Paused" },
      syncRequestedAt: { type: "datetime", writer: "person" },
    },
    "internal"
  ),
  kind(
    CONFIG,
    ["substrate.reamde.dev/core/oauth2"],
    {
      clientId: {
        type: "string",
        displayName: "Client ID",
        description:
          "the Google OAuth client id (from the Google Cloud console)",
      },
      clientSecret: {
        type: "secret",
        displayName: "Client secret",
        description: "the Google OAuth client secret, sealed at rest",
      },
    },
    "internal"
  ),
  kind(CONTACT, [], {}),
  kind(`${GOOGLE}/contactgroup`, [], {}, "supporting"),
  kind(`${HOME}/people/person`, [], {}),
]

function status(over: Partial<BundleStatus> = {}): BundleStatus {
  return {
    id: GOOGLE,
    name: "google",
    authority: "providers.substrate.reamde.dev",
    package: "google",
    installed: true,
    enabled: true,
    version: 34,
    inputs: [
      { name: "client", kind: CONFIG, record: "default", via: "default" },
    ],
    accounts: 2,
    functions: 1,
    kinds: 4,
    liveRecords: 4210,
    ...over,
  }
}

const MISSING_CLIENT: Partial<BundleStatus> = {
  inputs: [{ name: "client", kind: CONFIG }],
  setup: [
    {
      code: "missing",
      input: "client",
      kind: CONFIG,
      message: "no config record exists yet",
    },
  ],
}

const CATALOG: CatalogItem = {
  id: GOOGLE,
  name: "google",
  authority: "providers.substrate.reamde.dev",
  package: "google",
  description: "Keeps a copy of your Google contacts.",
  version: 34,
  keptBy: "publisher",
  provider: true,
  brings: ["account", "collections"],
  installed: true,
  closure: {
    kinds: [ACCOUNT, CONFIG, CONTACT, `${GOOGLE}/contactgroup`],
    traits: null,
    functions: [`${GOOGLE}/synccontacts`],
    agents: null,
    mappings: null,
    records: null,
    triggers: null,
  },
}

function account(
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord {
  return {
    id,
    kind: ACCOUNT,
    properties,
    labels: {},
    version: 3,
    createdAt: HOUR_AGO,
    updatedAt: HOUR_AGO,
  }
}

const WORK = account("george-work", {
  email: "george@example.com",
  tokenStatus: "connected",
  enabledGmail: true,
  syncFrequency: "hourly",
  syncState: "erroring",
  syncError: "gmail: HTTP 403",
  lastSyncedAt: HOUR_AGO,
})

const PERSONAL = account("george-home", {
  email: "home@example.com",
  tokenStatus: "pending",
  syncFrequency: "daily",
})

function trigger(id: string, source: Record<string, unknown>): SubstrateRecord {
  return {
    id,
    kind: "substrate.reamde.dev/core/trigger",
    properties: {
      enabled: true,
      source,
      callable: {
        ref: `substrate.reamde.dev/core/function/${GOOGLE}/synccontacts`,
      },
    },
    labels: {},
    version: 1,
    createdAt: HOUR_AGO,
    updatedAt: HOUR_AGO,
  }
}

const TRIGGERS = [
  trigger("google-contacts-scheduled", {
    schedule: { recurrence: "FREQ=HOURLY" },
  }),
  trigger("google-contacts-on-request", {
    record: {
      kinds: [ACCOUNT],
      ops: ["update"],
      when: "record.properties.syncRequestedAt != ''",
    },
  }),
]

const FUNCTIONS: SubstrateRecord[] = [
  {
    id: `${GOOGLE}/synccontacts`,
    kind: "substrate.reamde.dev/core/function",
    properties: {
      permissions: {
        writes: [{ ref: `substrate.reamde.dev/core/kind/${CONTACT}` }],
      },
    },
    labels: {},
    version: 1,
    createdAt: HOUR_AGO,
    updatedAt: HOUR_AGO,
  },
]

const TRIGGER_RUNS: SubstrateRecord[] = [
  {
    id: "run-1",
    kind: "substrate.reamde.dev/core/triggerrun",
    properties: {
      trigger: {
        ref: "substrate.reamde.dev/core/trigger/google-contacts-scheduled",
      },
      status: "ok",
      finishedAt: HOUR_AGO,
    },
    labels: {},
    version: 1,
    createdAt: HOUR_AGO,
    updatedAt: HOUR_AGO,
  },
]

const TRIGGER_STATUSES: TriggerStatus[] = [
  {
    id: "google-contacts-scheduled",
    kind: "schedule",
    callable: `${GOOGLE}/synccontacts`,
    enabled: true,
    head: 42,
    lastFire: HOUR_AGO,
    parked: 0,
    pending: 0,
    inFlight: 0,
    health: "ok",
  },
]

const MAPPING: SubstrateRecord = {
  id: `${HOME}/people/googlecontactperson`,
  kind: "substrate.reamde.dev/core/recordmapping",
  properties: {
    from: { ref: `substrate.reamde.dev/core/kind/${CONTACT}` },
    to: { ref: `substrate.reamde.dev/core/kind/${HOME}/people/person` },
  },
  labels: {},
  version: 1,
  createdAt: HOUR_AGO,
  updatedAt: HOUR_AGO,
}

interface Wire {
  changes?: ChangeRow[]
  statuses?: BundleStatus[]
  catalog?: CatalogItem[]
  accounts?: SubstrateRecord[]
  kinds?: KindInfo[]
  settings?: SubstrateRecord[]
  triggerStatuses?: TriggerStatus[]
  syncStatuses?: SyncStatus[]
}

const SYNC_STATUSES: SyncStatus[] = [
  {
    kind: ACCOUNT,
    id: "george-work",
    state: "erroring",
    paused: false,
    parked: 1,
    health: "ok",
    triggers: [],
  },
]

/** A scheduled sync that keeps failing: the account is not erroring, and
 * only the parked runs say why. */
const SCHEDULE_PARKED = {
  parked: 93,
  lastParkedError: "RuntimeError: Google answered 401",
  lastParkedAt: HOUR_AGO,
}

function filterOf(path: string): { kinds?: string[]; implements?: string } {
  const url = new URL(path, "http://x")
  if (url.pathname !== "/api/v1/records") return {}
  return JSON.parse(url.searchParams.get("filter") ?? "{}") as {
    kinds?: string[]
    implements?: string
  }
}

function renderPage(ui: ReactElement, technical = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = render(
    <ConsolePreferencesContext.Provider
      value={{
        preferences: {
          collapsed: [],
          favorites: [],
          sidebarOpen: true,
          ...DEFAULT_SETTINGS,
          technicalDetails: technical,
        },
        busy: false,
        change: () => {},
        set: () => {},
      }}
    >
      <QueryClientProvider client={client}>
        <Toaster>{ui}</Toaster>
      </QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
  return { ...view, client }
}

describe("ProviderPage", () => {
  const fetchMock = vi.fn<typeof fetch>()

  function serve(wire: Wire = {}) {
    fetchMock.mockImplementation(async (url, init) => {
      const method = init?.method ?? "GET"
      const path = String(url)
      const filter = filterOf(path)
      if (path === STATUS_PATH) {
        return jsonResponse(200, { items: wire.statuses ?? [status()] })
      }
      if (path === CATALOG_PATH) {
        return jsonResponse(200, { items: wire.catalog ?? [CATALOG] })
      }
      if (path === "/api/v1/vocabulary/upgrade") {
        return jsonResponse(200, { items: [] })
      }
      if (path === "/api/v1/substrate.reamde.dev/core/trigger/status") {
        return jsonResponse(200, {
          items: wire.triggerStatuses ?? TRIGGER_STATUSES,
        })
      }
      if (path === "/api/v1/sync/status") {
        return jsonResponse(200, {
          items: wire.syncStatuses ?? SYNC_STATUSES,
        })
      }
      if (filter.kinds?.includes("substrate.reamde.dev/core/repository")) {
        return jsonResponse(200, {
          records: [
            {
              id: "r_1",
              kind: "substrate.reamde.dev/core/repository",
              properties: { name: "ada", authority: HOME },
            },
          ],
        })
      }
      if (filter.kinds?.includes("substrate.reamde.dev/core/kind"))
        return jsonResponse(200, { kinds: wire.kinds ?? KINDS })
      if (filter.implements === "substrate.reamde.dev/core/accountconfig")
        return jsonResponse(200, {
          records: wire.accounts ?? [WORK, PERSONAL],
        })
      if (filter.kinds?.includes("substrate.reamde.dev/core/trigger"))
        return jsonResponse(200, { records: TRIGGERS })
      if (filter.kinds?.includes("substrate.reamde.dev/core/recordmapping"))
        return jsonResponse(200, { records: [MAPPING] })
      if (filter.kinds?.includes("substrate.reamde.dev/core/setting"))
        return jsonResponse(200, { records: wire.settings ?? [] })
      if (
        filter.kinds?.includes(CONTACT) &&
        new URL(path, "http://x").searchParams.has("count")
      )
        return jsonResponse(200, { records: [], count: 12 })
      if (filter.kinds?.includes("substrate.reamde.dev/core/function"))
        return jsonResponse(200, { records: FUNCTIONS })
      if (filter.kinds?.includes("substrate.reamde.dev/core/triggerrun"))
        return jsonResponse(200, { records: TRIGGER_RUNS })
      if (path.startsWith("/api/v1/changes")) {
        if (wire.changes === undefined || path.includes("watch=1"))
          return jsonResponse(404, {
            error: { code: "not_found", message: "" },
          })
        const actors = new URL(path, "http://x").searchParams.getAll("actors")
        return jsonResponse(200, {
          changes: wire.changes.filter((c) => actors.includes(c.actor)),
          head: 50,
          generation: "g",
        })
      }
      if (method === "PATCH" && path.startsWith(BUNDLE_PATH)) {
        const body = JSON.parse(String((init as RequestInit).body)) as {
          properties: Record<string, unknown>
        }
        if ("disabled" in body.properties)
          return jsonResponse(
            200,
            status({ enabled: !body.properties.disabled })
          )
        if ("purging" in body.properties)
          return jsonResponse(200, { purged: 4210 })
        return jsonResponse(200, { uninstalled: true })
      }
      if (method === "PATCH") {
        const body = JSON.parse(String((init as RequestInit).body)) as {
          properties: Record<string, unknown>
        }
        return jsonResponse(200, {
          ...WORK,
          properties: { ...WORK.properties, ...body.properties },
        })
      }
      if (method === "GET" && path.endsWith("/parked"))
        return jsonResponse(200, {
          items: [
            {
              id: 7,
              trigger: "google-contacts-scheduled",
              attempts: 5,
              lastError: "HTTP 500",
              parkedAt: HOUR_AGO,
            },
            {
              id: 8,
              trigger: "google-contacts-scheduled",
              attempts: 5,
              lastError: "HTTP 500",
              parkedAt: HOUR_AGO,
            },
          ],
        })
      if (method === "POST" && path.endsWith("/retry"))
        return jsonResponse(200, { ran: 1 })
      if (method === "POST" && path.endsWith("/wake"))
        return jsonResponse(200, { ran: 1 })
      if (method === "POST" && path.endsWith("/bind"))
        return jsonResponse(200, status())
      if (method === "POST" && path === "/api/v1/records") {
        const body = JSON.parse(String((init as RequestInit).body)) as {
          properties: Record<string, unknown>
        }
        return jsonResponse(201, account("new-acct", body.properties))
      }
      if (method === "POST" && path.endsWith("/oauth/start?pair=0"))
        return jsonResponse(200, { url: CONSENT_URL })
      if (method === "POST" && path.endsWith("/add"))
        return jsonResponse(200, status())
      if (method === "DELETE") return new Response(null, { status: 204 })
      return jsonResponse(200, { records: [], items: [] })
    })
  }

  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock)
    navigate.mockClear()
    params = { authority: "providers.substrate.reamde.dev", pkg: "google" }
    search = {}
    localStorage.clear()
    serve()
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  function calls(method: string) {
    return fetchMock.mock.calls
      .filter(([, init]) => (init?.method ?? "GET") === method)
      .map(([url, init]) => ({
        url: String(url),
        body: init?.body
          ? (JSON.parse(String(init.body)) as Record<string, unknown>)
          : undefined,
      }))
  }

  async function step(title: string | RegExp): Promise<HTMLElement> {
    const el = await screen.findByText(title, {
      selector: '[data-slot="setup-steps"] li div div',
    })
    return el.closest("li") as HTMLElement
  }

  async function row(label: string): Promise<HTMLElement> {
    const el = await screen.findByText(label, {
      selector: '[data-slot="account-row"] div',
    })
    return el.closest("tr") as HTMLElement
  }

  describe("set-up", () => {
    it("makes the sign-in details the current step while the client is missing", async () => {
      serve({ statuses: [status(MISSING_CLIENT)], accounts: [] })
      renderPage(<ProviderPage />)
      const details = await step(/Sign-in details/)
      expect(details.getAttribute("aria-current")).toBe("step")
      expect((await step(/Add Google/)).getAttribute("data-state")).toBe("done")
      expect(
        (await step(/Connect your account/)).getAttribute("data-state")
      ).toBe("todo")
      // The redirect address to register sits in the step, with a copy.
      expect(
        within(details).getByText("Redirect address to register")
      ).toBeTruthy()
      expect(
        within(details).getByText(/\/api\/v1\/oauth\/callback$/)
      ).toBeTruthy()
      expect(screen.getByText("Step 2 of 4")).toBeTruthy()
    })

    it("opens the sign-in details form from the current step", async () => {
      serve({ statuses: [status(MISSING_CLIENT)], accounts: [] })
      renderPage(<ProviderPage />)
      fireEvent.click(
        within(await step(/Sign-in details/)).getByRole("button", {
          name: "Add details",
        })
      )
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByText("Google sign-in details")).toBeTruthy()
      expect(
        within(dialog).getByText("Redirect address to register")
      ).toBeTruthy()
      expect(within(dialog).getByText("not saved yet")).toBeTruthy()
      // The help is the console's; the declaration's notes are technical.
      expect(
        within(dialog).getByText("From the app you created in Google Cloud.")
      ).toBeTruthy()
      expect(
        within(dialog).getByText("Saved once and never shown again.")
      ).toBeTruthy()
      expect(within(dialog).queryByText(/sealed at rest/)).toBeNull()
    })

    it("shows the declaration's notes in the sign-in details in technical mode", async () => {
      serve({ statuses: [status(MISSING_CLIENT)], accounts: [] })
      renderPage(<ProviderPage />, true)
      fireEvent.click(
        within(await step(/Sign-in details/)).getByRole("button", {
          name: "Add details",
        })
      )
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText(
          "the Google OAuth client secret, sealed at rest"
        )
      ).toBeTruthy()
      expect(
        within(dialog).queryByText("Saved once and never shown again.")
      ).toBeNull()
    })

    it("offers to add a provider that is not here as the first step", async () => {
      serve({ statuses: [], catalog: [{ ...CATALOG, installed: false }] })
      renderPage(<ProviderPage />)
      const add = await step(/Add Google/)
      expect(add.getAttribute("aria-current")).toBe("step")
      fireEvent.click(within(add).getByRole("button", { name: "Add Google" }))
      await waitFor(() =>
        expect(
          calls("POST").some((c) =>
            c.url.endsWith(`${encodeURIComponent(GOOGLE)}/add`)
          )
        ).toBe(true)
      )
    })

    it("connects an account in one press: create, then consent in the tab opened at the press", async () => {
      const tab = { location: { href: "" }, close: vi.fn() }
      const open = vi.fn().mockReturnValue(tab)
      vi.stubGlobal("open", open)
      serve({ accounts: [] })
      renderPage(<ProviderPage />)
      const connect = await step(/Connect your account/)
      expect(connect.getAttribute("aria-current")).toBe("step")
      fireEvent.click(
        within(connect).getByRole("button", { name: "Connect an account" })
      )
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByText("Add a Google account")).toBeTruthy()
      expect(within(dialog).getByText("What to bring in")).toBeTruthy()
      fireEvent.click(
        within(dialog).getByRole("button", { name: "Create and connect" })
      )
      expect(
        await within(dialog).findByText(
          "Turn on at least one thing to bring in."
        )
      ).toBeTruthy()
      fireEvent.click(within(dialog).getByLabelText("Gmail"))
      fireEvent.click(
        within(dialog).getByRole("button", { name: "Create and connect" })
      )
      await waitFor(() =>
        expect(
          calls("POST").some((c) => c.url.endsWith("/oauth/start?pair=0"))
        ).toBe(true)
      )
      const posts = calls("POST")
      expect(posts[0].body).toMatchObject({
        kind: ACCOUNT,
        properties: { enabledGmail: true, syncFrequency: "daily" },
      })
      expect(posts[1].body).toEqual({ record: `${ACCOUNT}/new-acct` })
      expect(open).toHaveBeenCalledWith("about:blank", "_blank")
      await waitFor(() => expect(tab.location.href).toBe(CONSENT_URL))
      // The consent tab reports back: the new account never synced, so the
      // notice says its first sync is starting.
      act(() => {
        window.dispatchEvent(
          new MessageEvent("message", {
            origin: window.location.origin,
            data: {
              source: SUBSTRATE_OAUTH_SOURCE,
              ok: true,
              record: `${ACCOUNT}/new-acct`,
            },
          })
        )
      })
      expect(
        await screen.findByText(/is approved and its first sync is starting\./)
      ).toBeTruthy()
    })

    it("says what a connected account brings in, and which is off", async () => {
      renderPage(<ProviderPage />)
      const choose = await step(/Choose what to bring in/)
      expect(choose.getAttribute("data-state")).toBe("done")
      expect(
        within(choose).getByText("george@example.com: Gmail. Contacts is off.")
      ).toBeTruthy()
    })
  })

  // An account of a smart home turns nothing on, its provider has no sign-in
  // details, and it is paired with one device.
  describe("a provider of paired devices", () => {
    const MATTER = "providers.substrate.reamde.dev/matter"
    const PLUG: SubstrateRecord = {
      ...account("plug", {
        address: "192.168.1.30",
        displayName: "Hallway plug",
        syncState: "ok",
        lastSyncedAt: HOUR_AGO,
      }),
      kind: `${MATTER}/account`,
    }
    const wire = (accounts: SubstrateRecord[]): Wire => ({
      accounts,
      syncStatuses: [],
      triggerStatuses: [],
      statuses: [
        status({
          id: MATTER,
          name: "matter",
          package: "matter",
          inputs: [],
          accounts: accounts.length,
        }),
      ],
      catalog: [
        {
          ...CATALOG,
          id: MATTER,
          name: "matter",
          package: "matter",
          closure: { ...CATALOG.closure, kinds: [`${MATTER}/account`] },
        },
      ],
      kinds: [
        kind(
          `${MATTER}/account`,
          [
            "substrate.reamde.dev/core/accountconfig",
            "substrate.reamde.dev/core/sync",
          ],
          {
            address: {
              type: "string",
              writer: "person",
              required: true,
              displayName: "Address",
            },
            displayName: { type: "string", writer: "person" },
            pairingCode: {
              type: "secret",
              writer: ["person", "function"],
              displayName: "Pairing code",
            },
            unpair: {
              type: "enum",
              values: [{ value: "now", label: "Unpair now" }],
              writer: ["person", "function"],
              displayName: "Unpair",
            },
            syncState: { type: "string", writer: ["function", "agent"] },
            syncPaused: { type: "bool", writer: "person" },
            syncRequestedAt: { type: "datetime", writer: "person" },
          },
          "internal"
        ),
      ],
    })
    beforeEach(() => {
      params = { authority: "providers.substrate.reamde.dev", pkg: "matter" }
    })

    async function menu(item: string): Promise<HTMLElement> {
      const plug = await row("Hallway plug")
      fireEvent.click(
        within(plug).getByRole("button", { name: "More for Hallway plug" })
      )
      return screen.findByText(item)
    }

    it("asks for the settings alone, and creates the account", async () => {
      serve(wire([]))
      renderPage(<ProviderPage />)
      const connect = await step(/Connect your account/)
      expect(
        within(connect).getByText("Add an account. It starts on its own.")
      ).toBeTruthy()
      fireEvent.click(
        within(connect).getByRole("button", { name: "Connect an account" })
      )
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText(
          "Fill in the settings. The first sync starts on its own."
        )
      ).toBeTruthy()
      expect(
        within(dialog).getByText("Fill in the settings, below.")
      ).toBeTruthy()
      expect(dialog.textContent).not.toMatch(/bring in|sign-in|unpair/i)
      // A refused press goes to the field that is missing.
      const create = within(dialog).getByRole("button", { name: "Create" })
      const address = within(dialog).getByLabelText(/^Address/)
      fireEvent.click(create)
      expect(
        await within(dialog).findByText("Address is required.")
      ).toBeTruthy()
      await waitFor(() => expect(document.activeElement).toBe(address))
      expect(calls("POST")).toHaveLength(0)
      // The code may be typed later, once the device shows one.
      fireEvent.change(address, { target: { value: "192.168.1.30" } })
      fireEvent.click(create)
      await waitFor(() => expect(calls("POST")).toHaveLength(1))
      expect(calls("POST")[0].body).toEqual({
        kind: `${MATTER}/account`,
        properties: { address: "192.168.1.30" },
      })
    })

    it("calls an account connected once it has synced, not before", async () => {
      const words = "Turn pairing mode on, and type the digits here."
      serve(
        wire([
          {
            ...PLUG,
            properties: {
              displayName: "Hallway plug",
              syncState: "throttled",
              syncMessage: words,
            },
          },
        ])
      )
      renderPage(<ProviderPage />)
      expect(
        within(await step(/Connect your account/)).getByText(
          "Hallway plug, added. See under Accounts how it’s doing."
        )
      ).toBeTruthy()
      expect(
        within(await row("Hallway plug")).getByText(
          `Waiting for Matter: ${words}`
        )
      ).toBeTruthy()
      cleanup()
      serve(wire([PLUG]))
      renderPage(<ProviderPage />)
      expect(
        within(await step(/Connect your account/)).getByText(
          "Hallway plug, connected."
        )
      ).toBeTruthy()
    })

    it("changes an account's settings, and takes the code that pairs it", async () => {
      serve(wire([PLUG]))
      renderPage(<ProviderPage />)
      fireEvent.click(await menu("Change its settings"))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText("Change this account’s settings.")
      ).toBeTruthy()
      expect(within(dialog).queryByLabelText(/^Unpair/)).toBeNull()
      // No code is saved once it has paired, so none is said to be kept.
      const code = within(dialog).getByLabelText(/^Pairing code/)
      expect(code.getAttribute("placeholder")).toBeNull()
      expect(dialog.textContent).not.toContain("keep the saved one")
      fireEvent.change(code, { target: { value: "3497-011-2332" } })
      fireEvent.click(
        within(dialog).getByRole("button", { name: "Save changes" })
      )
      await waitFor(() => expect(calls("PATCH")).toHaveLength(1))
      expect(calls("PATCH")[0]).toEqual({
        url: `/api/v1/${MATTER}/account/plug`,
        body: {
          properties: {
            address: "192.168.1.30",
            displayName: "Hallway plug",
            pairingCode: "3497-011-2332",
          },
        },
      })
    })

    it("Unpair asks first, then asks the provider to do it", async () => {
      serve(wire([PLUG]))
      renderPage(<ProviderPage />)
      fireEvent.click(await menu("Unpair…"))
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByText("Unpair Hallway plug?")).toBeTruthy()
      expect(calls("PATCH")).toHaveLength(0)
      fireEvent.click(within(dialog).getByRole("button", { name: "Unpair" }))
      await waitFor(() => expect(calls("PATCH")).toHaveLength(1))
      expect(calls("PATCH")[0]).toEqual({
        url: `/api/v1/${MATTER}/account/plug`,
        body: { properties: { unpair: "now" } },
      })
      expect(await screen.findByText("Unpairing Hallway plug.")).toBeTruthy()
    })

    it("Disconnect says to unpair first, and speaks of no approval", async () => {
      serve(wire([PLUG]))
      renderPage(<ProviderPage />)
      fireEvent.click(await menu("Disconnect…"))
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByRole("note").textContent).toContain(
        "If the device is still paired, unpair it first."
      )
      expect(dialog.textContent).not.toContain("approv")
    })
  })

  describe("accounts", () => {
    it("says how each account is doing in plain words", async () => {
      renderPage(<ProviderPage />)
      const work = await row("george@example.com")
      expect(
        within(work).getByText("Having trouble: gmail: HTTP 403")
      ).toBeTruthy()
      expect(within(work).getByText("2h ago")).toBeTruthy()
      expect(within(work).getByText("Every hour")).toBeTruthy()
      const home = await row("home@example.com")
      expect(
        within(home).getByText("Waiting for you to approve it at Google")
      ).toBeTruthy()
      expect(within(home).getByText("Never")).toBeTruthy()
      expect(within(home).getByRole("button", { name: "Connect" })).toBeTruthy()
      // Deliveries are technical.
      expect(within(work).queryByText("1 parked")).toBeNull()
    })

    it("shows each account's parked deliveries in technical mode", async () => {
      renderPage(<ProviderPage />, true)
      const work = await row("george@example.com")
      expect(await within(work).findByText("1 parked")).toBeTruthy()
      expect(within(work).getByText("george-work")).toBeTruthy()
    })

    it("says why the account's parked runs failed in technical mode", async () => {
      serve({ syncStatuses: [{ ...SYNC_STATUSES[0], ...SCHEDULE_PARKED }] })
      renderPage(<ProviderPage />, true)
      const work = await row("george@example.com")
      expect(await within(work).findByText("93 parked")).toBeTruthy()
      const reason = work.querySelector(
        '[data-slot="account-parked-reason"]'
      ) as HTMLElement
      expect(within(reason).getByText("Latest error")).toBeTruthy()
      expect(
        within(reason).getByText("RuntimeError: Google answered 401")
      ).toBeTruthy()
      // The connection details' sync panel says it too, labelled.
      const panel = await screen.findByText("Parked runs · 93")
      const note = panel.closest('[data-slot="sync-parked"]') as HTMLElement
      expect(within(note).getByText("Latest error")).toBeTruthy()
      expect(
        within(note).getByText("RuntimeError: Google answered 401")
      ).toBeTruthy()
    })

    it("Sync now stamps the request, then wakes the on-request trigger", async () => {
      renderPage(<ProviderPage />)
      // The trigger records say which one answers a request.
      await screen.findByText(/When you press Sync now/)
      const work = await row("george@example.com")
      fireEvent.click(within(work).getByRole("button", { name: /Sync now/ }))
      await waitFor(() => expect(calls("POST").length).toBe(1))
      const [patch] = calls("PATCH")
      expect(patch.url).toBe(`/api/v1/${ACCOUNT}/george-work`)
      expect(
        typeof (patch.body as { properties: Record<string, unknown> })
          .properties.syncRequestedAt
      ).toBe("string")
      expect(calls("POST")[0].url).toBe(
        "/api/v1/substrate.reamde.dev/core/trigger/google-contacts-on-request/wake"
      )
    })

    it("Pause asks first, then patches syncPaused", async () => {
      renderPage(<ProviderPage />)
      const work = await row("george@example.com")
      fireEvent.click(within(work).getByRole("button", { name: "Pause" }))
      const dialog = await screen.findByRole("dialog")
      expect(dialog.textContent).toContain(
        "Pause the sync for george@example.com?"
      )
      expect(calls("PATCH").length).toBe(0)
      fireEvent.click(within(dialog).getByRole("button", { name: "Pause" }))
      await waitFor(() => expect(calls("PATCH").length).toBe(1))
      expect(calls("PATCH")[0].body).toEqual({
        properties: { syncPaused: true },
      })
    })

    it("Disconnect confirms, then deletes the record", async () => {
      renderPage(<ProviderPage />)
      const home = await row("home@example.com")
      fireEvent.click(
        within(home).getByRole("button", { name: /More for home@example.com/ })
      )
      fireEvent.click(await screen.findByText("Disconnect…"))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText(/stops bringing anything in/)
      ).toBeTruthy()
      // Its rows go with it, and Google is told.
      expect(dialog.textContent).toContain("What it brought in is deleted")
      expect(dialog.textContent).toContain("Its approval is withdrawn")
      expect(dialog.textContent).not.toMatch(/unpair/i)
      expect(calls("DELETE")).toHaveLength(0)
      fireEvent.click(
        within(dialog).getByRole("button", { name: "Disconnect" })
      )
      await waitFor(() => expect(calls("DELETE").length).toBe(1))
      expect(calls("DELETE")[0].url).toBe(`/api/v1/${ACCOUNT}/george-home`)
    })

    it("says the account the address names was connected", async () => {
      search = {
        account: "george-home",
        connected: `${ACCOUNT}/george-home`,
      }
      renderPage(<ProviderPage />)
      const note = await screen.findByRole("status")
      expect(note.textContent).toContain("Account connected")
      expect(note.textContent).toContain("george-home")
      // It never synced, so the provider's on-connect trigger starts the
      // first sync.
      await waitFor(() =>
        expect(note.textContent).toContain(
          "is approved and its first sync is starting."
        )
      )
    })

    it("says a sync is starting when the returned account synced before", async () => {
      search = { connected: `${ACCOUNT}/george-work` }
      renderPage(<ProviderPage />)
      const note = await screen.findByRole("status")
      await waitFor(() =>
        expect(note.textContent).toContain(
          "george-work is approved and a sync is starting."
        )
      )
    })

    it("keeps the first-sync note once the on-connect run has synced", async () => {
      search = { connected: `${ACCOUNT}/george-home` }
      const { client } = renderPage(<ProviderPage />)
      const note = await screen.findByRole("status")
      await waitFor(() =>
        expect(note.textContent).toContain(
          "is approved and its first sync is starting."
        )
      )
      // The run the approval started finishes and stamps lastSyncedAt.
      serve({
        accounts: [
          WORK,
          account("george-home", {
            ...PERSONAL.properties,
            tokenStatus: "connected",
            lastSyncedAt: new Date().toISOString(),
          }),
        ],
      })
      const reads = () =>
        fetchMock.mock.calls.filter(
          ([url]) =>
            filterOf(String(url)).implements ===
            "substrate.reamde.dev/core/accountconfig"
        ).length
      const before = reads()
      await act(async () => {
        await client.invalidateQueries()
      })
      await waitFor(() => expect(reads()).toBeGreaterThan(before))
      // The home account now reads as synced, and the note still says what
      // the approval started.
      expect(
        await within(await row("home@example.com")).findByText("just now")
      ).toBeTruthy()
      expect(screen.getByRole("status").textContent).toContain(
        "is approved and its first sync is starting."
      )
    })

    it("says the sync has not started once a request waited fifteen minutes", async () => {
      vi.useFakeTimers({
        toFake: ["Date", "setInterval", "clearInterval"],
      })
      try {
        serve({
          accounts: [
            account("george-work", {
              ...WORK.properties,
              syncRequestedAt: new Date(Date.now() - 14 * 60_000).toISOString(),
            }),
            PERSONAL,
          ],
        })
        renderPage(<ProviderPage />)
        const work = await row("george@example.com")
        expect(within(work).getByText("Checking again…")).toBeTruthy()
        // Two minute ticks later the request is 16 minutes old: the row says
        // so without a refetch.
        act(() => {
          vi.advanceTimersByTime(2 * 60_000)
        })
        expect(
          await within(work).findByText(
            "The sync you asked for 16m ago hasn’t started"
          )
        ).toBeTruthy()
      } finally {
        vi.useRealTimers()
      }
    })

    it("highlights the account the address names", async () => {
      search = { account: "george-home" }
      renderPage(<ProviderPage />)
      const home = await row("home@example.com")
      expect(home.getAttribute("data-highlighted")).toBe("true")
      expect(
        (await row("george@example.com")).getAttribute("data-highlighted")
      ).toBeNull()
    })
  })

  describe("recent activity", () => {
    const change = (
      seq: number,
      actor: string,
      id: string,
      kind = CONTACT
    ): ChangeRow => ({
      seq,
      ts: HOUR_AGO,
      op: "put",
      kind,
      recordId: id,
      actor,
    })

    it("tells what the provider's own actors changed, and links to History", async () => {
      serve({
        changes: [
          change(3, "act-fn-google-synccontacts", "c1"),
          change(2, "act-fn-google-synccontacts", "c2"),
          change(1, "api", "c3"),
        ],
      })
      renderPage(<ProviderPage />)
      const section = (
        await screen.findByRole("heading", { name: "Recent activity" })
      ).closest("section") as HTMLElement
      expect(
        await within(section).findByText("What Google changed in your data")
      ).toBeTruthy()
      await waitFor(() =>
        expect(
          section.querySelector('[data-slot="history"]')?.textContent
        ).toContain("Google Contacts sync")
      )
      const actorsAsked = fetchMock.mock.calls
        .map(([u]) => String(u))
        .filter((u) => u.startsWith("/api/v1/changes"))
        .filter((u) => !u.includes("watch=1"))
        .map((u) => new URL(u, "http://x").searchParams.getAll("actors"))
      expect(actorsAsked[0]).toEqual([
        "act-fn-google-synccontacts",
        "act-pkg-google",
      ])
      const all = within(section).getByText("See all in History")
      expect(all.closest("a")?.getAttribute("data-to")).toBe("/history")
    })

    it("says so when the provider has changed nothing yet", async () => {
      serve({ changes: [] })
      renderPage(<ProviderPage />)
      expect(
        await screen.findByText("Google hasn’t changed anything yet.")
      ).toBeTruthy()
    })
  })

  // Decision record 0238: an add-on is listed on the page of the provider it
  // extends, not on Providers, and is added from here or from its own page.
  describe("add-ons", () => {
    const ADDON: CatalogItem = {
      ...CATALOG,
      id: "providers.substrate.reamde.dev/googlepush",
      name: "googlepush",
      package: "googlepush",
      description: "Applies Google's pushed changes within seconds. Optional.",
      brings: [],
      addonFor: GOOGLE,
      installed: false,
      closure: { ...CATALOG.closure, kinds: null, functions: null },
    }

    it("lists the provider's add-ons, each opening its own page", async () => {
      serve({ catalog: [CATALOG, ADDON] })
      renderPage(<ProviderPage />)
      expect(
        await screen.findByRole("heading", { name: "Add-ons" })
      ).toBeTruthy()
      const row = document.querySelector<HTMLElement>('[data-slot="addon"]')!
      expect(
        within(row).getByText("Googlepush", { selector: "a" }).dataset.params
      ).toBe(
        JSON.stringify({
          authority: "providers.substrate.reamde.dev",
          pkg: "googlepush",
        })
      )
      expect(
        within(row).getByText("Applies Google's pushed changes within seconds.")
      ).toBeTruthy()
      expect(within(row).getByRole("button", { name: "Add" })).toBeTruthy()
    })

    // An app's add-on from its publisher's document brings no account and
    // is no provider itself, and is still listed with the one it extends.
    it("lists an add-on that is no provider itself", async () => {
      serve({ catalog: [CATALOG, { ...ADDON, provider: false }] })
      renderPage(<ProviderPage />)
      expect(
        await screen.findByRole("heading", { name: "Add-ons" })
      ).toBeTruthy()
      expect(screen.getByText("Googlepush", { selector: "a" })).toBeTruthy()
    })

    it("lists none where the provider has none", async () => {
      renderPage(<ProviderPage />)
      await screen.findByText("Google", { selector: "h1" })
      expect(screen.queryByRole("heading", { name: "Add-ons" })).toBeNull()
    })
  })

  // Decision record 0238: a catalogue is no provider. Before it is added
  // its page (an approval's "Open its page", an old /registry address) says
  // what adding it brings, with Add, rather than that nothing is here.
  describe("a package the catalog offers and this repository does not hold", () => {
    it("says what it is and what adding it brings, with Add", async () => {
      params = { authority: "substrate.reamde.dev", pkg: "clinical" }
      serve({
        catalog: [
          CATALOG,
          {
            ...CATALOG,
            id: "substrate.reamde.dev/clinical",
            name: "clinical",
            authority: "substrate.reamde.dev",
            package: "clinical",
            description: "Your medical record as your care providers keep it.",
            provider: false,
            brings: ["collections"],
            installed: false,
          },
        ],
      })
      renderPage(<ProviderPage />)
      expect(
        await screen.findByText("Clinical", { selector: "h1" })
      ).toBeTruthy()
      expect(screen.getByText("Not added")).toBeTruthy()
      expect(
        screen.getByText("A standard collection, kept up to date for you")
      ).toBeTruthy()
      expect(screen.getByRole("button", { name: "Add" })).toBeTruthy()
      expect(screen.queryByText("Nothing here")).toBeNull()
    })
  })

  describe("what it adds", () => {
    it("lists its collections with what they fill in of yours, and counts the rest", async () => {
      renderPage(<ProviderPage />)
      expect(
        await screen.findByText(
          "1 collection you’ll see; 3 more hold supporting details"
        )
      ).toBeTruthy()
      await screen.findByText("Also fills in your")
      const rows = document.querySelectorAll('[data-slot="brings-in-row"]')
      expect(rows).toHaveLength(1)
      expect(rows[0].textContent).toContain("Contacts")
      expect(rows[0].textContent).toContain("Also fills in your")
      expect(rows[0].textContent).toContain("People")
    })

    it("lists every kind with its purpose in technical mode", async () => {
      renderPage(<ProviderPage />, true)
      await screen.findByText(/collection you’ll see/)
      expect(
        document.querySelectorAll('[data-slot="brings-in-row"]')
      ).toHaveLength(4)
      expect(screen.getAllByText("Internal")).toHaveLength(2)
      expect(screen.getByText("Supporting")).toBeTruthy()
    })

    // A smart home provider's rows are looked at in the smart home, so every
    // kind of its own is supporting. The page still says what it brings.
    it("lists the supporting kinds of a provider with no collection of its own", async () => {
      const contact = KINDS.find((k) => k.identity === CONTACT)!
      const before = contact.definition
      contact.definition = { ...before, purpose: "supporting" }
      try {
        renderPage(<ProviderPage />)
        expect(
          await screen.findByText("2 collections of supporting details")
        ).toBeTruthy()
        const rows = document.querySelectorAll('[data-slot="brings-in-row"]')
        expect(rows).toHaveLength(2)
        expect(rows[0].textContent).toContain("Contacts")
        expect(rows[1].textContent).toContain("Contact groups")
      } finally {
        contact.definition = before
      }
    })

    it("cuts a long description to two lines behind more in technical mode", async () => {
      const contact = KINDS.find((k) => k.identity === CONTACT)!
      const before = contact.description
      contact.description =
        "One contact from Google. The sync writes its names, emails and phones, " +
        "and each stream keeps its own cursor on the account, except the groups, " +
        "which keep theirs on a state row of their own."
      try {
        renderPage(<ProviderPage />, true)
        const text = await screen.findByText(/One contact from Google/)
        expect(text.className).toContain("line-clamp-2")
        const more = screen.getByRole("button", { name: "more" })
        expect(more.getAttribute("aria-expanded")).toBe("false")
        fireEvent.click(more)
        expect(text.className).not.toContain("line-clamp-2")
        expect(
          screen
            .getByRole("button", { name: "less" })
            .getAttribute("aria-expanded")
        ).toBe("true")
      } finally {
        contact.description = before
      }
    })

    it("says when each collection last synced", async () => {
      renderPage(<ProviderPage />)
      const row = (await screen.findByText("Also fills in your")).closest(
        '[data-slot="brings-in-row"]'
      ) as HTMLElement
      expect(await within(row).findByText("Synced 2h ago")).toBeTruthy()
      expect(within(row).getByText("12 records")).toBeTruthy()
    })

    it("links each tool to its page with when it runs", async () => {
      renderPage(<ProviderPage />)
      const tool = await screen.findByText("Google Contacts sync")
      expect(tool.getAttribute("data-to")).toBe("/tools/$authority/$pkg/$name")
      expect(JSON.parse(tool.getAttribute("data-params")!)).toEqual({
        authority: "providers.substrate.reamde.dev",
        pkg: "google",
        name: "synccontacts",
      })
      const row = tool.closest('[data-slot="tool-row"]') as HTMLElement
      expect(
        await within(row).findByText("Every hour · When you press Sync now")
      ).toBeTruthy()
      expect(within(row).getByText("Ran 2h ago")).toBeTruthy()
    })

    it("says why a tool's runs failed beside the count", async () => {
      serve({
        triggerStatuses: [{ ...TRIGGER_STATUSES[0], ...SCHEDULE_PARKED }],
      })
      renderPage(<ProviderPage />)
      const tool = await screen.findByText("Google Contacts sync")
      const row = tool.closest('[data-slot="tool-row"]') as HTMLElement
      expect(await within(row).findByText("93 runs failed")).toBeTruthy()
      const reason = row.querySelector(
        '[data-slot="tool-parked-reason"]'
      ) as HTMLElement
      expect(within(reason).getByText("Latest error")).toBeTruthy()
      expect(
        within(reason).getByText("RuntimeError: Google answered 401")
      ).toBeTruthy()
    })
  })

  describe("why it needs attention", () => {
    const problems = async () =>
      screen.findByRole("region", { name: "Why it needs attention" })

    it("names the account whose sync fails, its error, and the fixes", async () => {
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(
        within(callout).getByText("Syncing george@example.com is failing")
      ).toBeTruthy()
      expect(within(callout).getByText("gmail: HTTP 403")).toBeTruthy()
      expect(
        within(callout).getByRole("button", { name: "Reconnect" })
      ).toBeTruthy()
      fireEvent.click(within(callout).getByRole("button", { name: /Sync now/ }))
      await waitFor(() =>
        expect(
          fetchMock.mock.calls.some(
            ([url, init]) =>
              String(url).endsWith(`${ACCOUNT}/george-work`) &&
              init?.method === "PATCH" &&
              String(init.body).includes("syncRequestedAt")
          )
        ).toBe(true)
      )
    })

    it("asks to reconnect an account whose sign-in stopped working", async () => {
      serve({
        accounts: [
          account("george-work", {
            email: "george@example.com",
            tokenStatus: "erroring",
          }),
        ],
      })
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(
        within(callout).getByText(
          "The sign-in for george@example.com stopped working"
        )
      ).toBeTruthy()
      expect(
        within(callout).getByRole("button", { name: "Reconnect" })
      ).toBeTruthy()
      expect(
        within(callout).queryByRole("button", { name: /Sync now/ })
      ).toBeNull()
    })

    it("says why a sign-in stopped working, and never borrows the sync error", async () => {
      const reason =
        'oauthflow: refresh: provider answered 400, error code "invalid_grant"'
      serve({
        accounts: [
          account("george-work", {
            email: "george@example.com",
            tokenStatus: "erroring",
            tokenError: reason,
            tokenErrorAt: HOUR_AGO,
            syncState: "erroring",
            syncError: "gmail: HTTP 403",
          }),
        ],
      })
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(within(callout).getByText(reason)).toBeTruthy()
      expect(within(callout).queryByText("gmail: HTTP 403")).toBeNull()
      expect(
        await screen.findByText(
          `Its sign-in stopped working: ${reason} · reconnect it`
        )
      ).toBeTruthy()
    })

    it("says a provider that failed to load, and why", async () => {
      serve({
        statuses: [
          status({
            installed: false,
            quarantined: true,
            quarantineReason: "kind contact: unknown key",
          }),
        ],
      })
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(within(callout).getByText("It failed to load")).toBeTruthy()
      expect(
        within(callout).getByText("kind contact: unknown key")
      ).toBeTruthy()
      expect(
        within(callout).getByRole("button", { name: "Add again" })
      ).toBeTruthy()
    })

    it("counts the parked runs and retries each of them", async () => {
      serve({
        accounts: [PERSONAL],
        triggerStatuses: [{ ...TRIGGER_STATUSES[0], parked: 2 }],
      })
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(
        within(callout).getByText(
          "2 runs failed and are waiting to be tried again"
        )
      ).toBeTruthy()
      // No reason on the wire, no reason line.
      expect(within(callout).queryByText(/^Latest error/)).toBeNull()
      const retry = within(callout).getByRole("button", { name: "Try again" })
      await waitFor(() =>
        expect((retry as HTMLButtonElement).disabled).toBe(false)
      )
      fireEvent.click(retry)
      await waitFor(() => {
        const retried = fetchMock.mock.calls
          .map(([url]) => String(url))
          .filter((u) => u.endsWith("/retry"))
        expect(retried).toEqual([
          "/api/v1/substrate.reamde.dev/core/trigger/google-contacts-scheduled/parked/7/retry",
          "/api/v1/substrate.reamde.dev/core/trigger/google-contacts-scheduled/parked/8/retry",
        ])
      })
    })

    it("says why the parked runs failed", async () => {
      serve({
        accounts: [PERSONAL],
        triggerStatuses: [{ ...TRIGGER_STATUSES[0], ...SCHEDULE_PARKED }],
      })
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(
        within(callout).getByText(
          "93 runs failed and are waiting to be tried again"
        )
      ).toBeTruthy()
      expect(
        within(callout).getByText(
          "Latest error: RuntimeError: Google answered 401"
        )
      ).toBeTruthy()
    })

    it("names what blocks an update", async () => {
      serve({
        accounts: [PERSONAL],
        catalog: [
          {
            ...CATALOG,
            upgrade: {
              available: true,
              from: 34,
              to: 35,
              blockers: ["google/contact: 3 records still hold nickname"],
            },
          } as CatalogItem,
        ],
      })
      renderPage(<ProviderPage />)
      const callout = await problems()
      expect(
        within(callout).getByText("An update is waiting on your records")
      ).toBeTruthy()
      expect(
        within(callout).getByText(
          "google/contact: 3 records still hold nickname"
        )
      ).toBeTruthy()
    })

    it("says nothing when nothing needs attention", async () => {
      serve({ accounts: [PERSONAL] })
      renderPage(<ProviderPage />)
      await screen.findByText("home@example.com")
      expect(
        screen.queryByRole("region", { name: "Why it needs attention" })
      ).toBeNull()
    })
  })

  describe("the header", () => {
    it("shows the stored version and the shipped version it was installed from in technical mode", async () => {
      serve({ statuses: [status({ version: 36, shippedVersion: 33 })] })
      renderPage(<ProviderPage />, true)
      await screen.findByText("Google", { selector: "h1" })
      const header = document.querySelector(
        '[data-slot="page-header"]'
      ) as HTMLElement
      expect(within(header).getByText("version 36")).toBeTruthy()
      expect(
        within(header).getByText("installed from shipped version 33")
      ).toBeTruthy()
    })

    it("pauses the provider after saying what stops", async () => {
      renderPage(<ProviderPage />)
      await screen.findByText("Google", { selector: "h1" })
      const header = document.querySelector(
        '[data-slot="page-header"]'
      ) as HTMLElement
      fireEvent.click(within(header).getByRole("button", { name: "Pause" }))
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByText(/won’t run on its own/)).toBeTruthy()
      fireEvent.click(within(dialog).getByRole("button", { name: "Pause" }))
      await waitFor(() => expect(calls("PATCH").length).toBe(1))
      expect(calls("PATCH")[0]).toEqual({
        url: `${BUNDLE_PATH}/${encodeURIComponent(GOOGLE)}`,
        body: { properties: { disabled: true } },
      })
    })

    it("removes the provider after naming what goes, walking the ladder in order", async () => {
      renderPage(<ProviderPage />)
      await screen.findByText("Google", { selector: "h1" })
      fireEvent.click(screen.getByRole("button", { name: "Remove…" }))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText(/deletes the 4,210 records Google brought in/)
      ).toBeTruthy()
      expect(within(dialog).getByText(/cannot be undone/)).toBeTruthy()
      expect(calls("PATCH")).toHaveLength(0)
      fireEvent.click(
        within(dialog).getByRole("button", { name: "Remove Google" })
      )
      await waitFor(() => expect(calls("PATCH").length).toBe(3))
      expect(calls("PATCH").map((c) => c.body)).toEqual([
        { properties: { disabled: true } },
        { properties: { purging: true } },
        { properties: { uninstalled: true } },
      ])
      await waitFor(() =>
        expect(navigate).toHaveBeenCalledWith({ to: "/providers" })
      )
    })

    it("offers an update through the install door, asking first where it loses values", async () => {
      serve({
        catalog: [
          {
            ...CATALOG,
            upgrade: {
              available: true,
              from: 34,
              to: 35,
              work: 3,
              lossy: true,
              planHash: "cafe",
              changelogSeq: 41,
              steps: [
                {
                  step: "null",
                  kind: CONTACT,
                  property: "middleName",
                  records: 3,
                  lossy: true,
                },
              ],
            },
          },
        ],
      })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Update available")).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText(/Update Google and remove values\?/)
      ).toBeTruthy()
      fireEvent.click(
        within(dialog).getByRole("button", { name: /remove values/ })
      )
      await waitFor(() =>
        expect(calls("POST").find((c) => c.url.endsWith("/add"))?.body).toEqual(
          { confirm: { planHash: "cafe", changelogSeq: 41 } }
        )
      )
    })

    it("sends a published update that needs review through the dialog, binds it to the version reviewed, and asks again when the publisher moved", async () => {
      serve({
        catalog: [
          {
            ...CATALOG,
            upgrade: {
              available: true,
              from: 3,
              to: 4,
              work: 0,
              lossy: false,
              reviewRequired: true,
              candidateVersion: 4,
              candidateDigest: "sha256:abc",
              changes: [
                { kind: "kind", id: `${GOOGLE}/legacy`, from: 3 },
                { kind: "function", id: `${GOOGLE}/sync`, from: 3, to: 4 },
              ],
            },
          },
        ],
      })
      const base = fetchMock.getMockImplementation()!
      let refusals = 0
      fetchMock.mockImplementation(async (url, init) => {
        if (init?.method === "POST" && String(url).endsWith("/add")) {
          refusals++
          return jsonResponse(409, {
            error: {
              code: "conflict",
              message: "the publisher lists version 5 now",
            },
          })
        }
        return base(url, init)
      })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Update available")).toBeTruthy()
      // No one-click update: the button opens the review.
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText("Review the publisher’s changes to Google")
      ).toBeTruthy()
      expect(
        within(dialog).getByText(/Its publisher listed version 4 with changes/)
      ).toBeTruthy()
      expect(
        within(dialog).getByText(`kind ${GOOGLE}/legacy: removed`)
      ).toBeTruthy()
      expect(
        within(dialog).getByText(`function ${GOOGLE}/sync: version 3 → 4`)
      ).toBeTruthy()
      // The binary ships this one: its code is not another publisher's.
      expect(within(dialog).queryByText("Code: experimental.")).toBeNull()
      fireEvent.click(
        within(dialog).getByRole("button", {
          name: "Approve the changes and update",
        })
      )
      await waitFor(() => expect(refusals).toBe(1))
      expect(calls("POST").find((c) => c.url.endsWith("/add"))?.body).toEqual({
        expect: { version: 4, digest: "sha256:abc" },
      })
      expect(
        await within(dialog).findByText(
          /The publisher listed another version since you reviewed this one/
        )
      ).toBeTruthy()
    })

    it("says, in the review, that code a publisher outside this server published is experimental", async () => {
      serve({
        catalog: [
          {
            ...CATALOG,
            publisher: {
              authority: "tools.example.com",
              name: "Example Tools",
              documentUrl:
                "https://tools.example.com/.well-known/substrate.json",
            },
            upgrade: {
              available: true,
              from: 3,
              to: 4,
              work: 0,
              lossy: false,
              reviewRequired: true,
              candidateVersion: 4,
              candidateDigest: "sha256:abc",
              changes: [
                { kind: "function", id: `${GOOGLE}/sync`, from: 3, to: 4 },
              ],
            },
          },
        ],
      })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Update available")).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByText("Code: experimental.")).toBeTruthy()
      expect(
        within(dialog).getByText(
          /Its code comes from a publisher outside this server/
        )
      ).toBeTruthy()
    })

    it("holds a review the preview did not version, saying so", async () => {
      serve({
        catalog: [
          {
            ...CATALOG,
            upgrade: {
              available: true,
              from: 3,
              to: 4,
              work: 0,
              lossy: false,
              reviewRequired: true,
            },
          },
        ],
      })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Update available")).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByRole<HTMLButtonElement>("button", {
          name: "Approve the changes and update",
        }).disabled
      ).toBe(true)
      expect(
        within(dialog).getByText(/did not say which version this preview is of/)
      ).toBeTruthy()
    })

    // A provider the binary ships, whose update only keeps history for less
    // time: no publisher's digest, no plan. The click opens the review
    // anyway (decision 0282), reads the preview again, and sends the bare
    // install once the fresh preview shortens the same kinds at the same
    // version; one that moved is not sent.
    const shortening = {
      available: true,
      from: 3,
      to: 4,
      work: 0,
      lossy: false,
      retentionShortens: [{ kind: CONTACT, from: "all", to: "P30D" }],
    }
    function serveFresh(fresh: typeof shortening) {
      serve({ catalog: [{ ...CATALOG, upgrade: shortening }] })
      const base = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation(async (url, init) => {
        const path = String(url)
        if (
          (init?.method ?? "GET") === "GET" &&
          path === `${CATALOG_PATH}/${encodeURIComponent(GOOGLE)}`
        ) {
          return jsonResponse(200, { ...CATALOG, upgrade: fresh })
        }
        return base(url, init)
      })
    }

    it("opens a review for an update of a shipped provider that keeps history for less time, and sends it once the fresh preview agrees", async () => {
      serveFresh(shortening)
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Update available")).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      const dialog = await screen.findByRole("dialog")
      expect(
        within(dialog).getByText("Update Google and keep less history?")
      ).toBeTruthy()
      expect(
        within(dialog).getByText("History kept for less time")
      ).toBeTruthy()
      expect(
        within(dialog).getByText(`${CONTACT}: all of it → 30 days`)
      ).toBeTruthy()
      expect(calls("POST").some((c) => c.url.endsWith("/add"))).toBe(false)
      const confirm = within(dialog).getByRole<HTMLButtonElement>("button", {
        name: "Keep less history and update",
      })
      expect(confirm.disabled).toBe(false)
      fireEvent.click(confirm)
      // The bare add: the route takes no consent to a shortening.
      await waitFor(() =>
        expect(calls("POST").filter((c) => c.url.endsWith("/add"))).toEqual([
          {
            url: `${CATALOG_PATH}/${encodeURIComponent(GOOGLE)}/add`,
            body: undefined,
          },
        ])
      )
    })

    it("sends nothing when the fresh preview keeps other history for less time, and says so", async () => {
      serveFresh({
        ...shortening,
        retentionShortens: [{ kind: CONTACT, from: "all", to: "P7D" }],
      })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Update available")).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      const dialog = await screen.findByRole("dialog")
      fireEvent.click(
        within(dialog).getByRole("button", {
          name: "Keep less history and update",
        })
      )
      expect(
        await within(dialog).findByText(
          /What this update keeps for less time changed since you read it/
        )
      ).toBeTruthy()
      expect(calls("POST").some((c) => c.url.endsWith("/add"))).toBe(false)
    })
  })

  describe("settings", () => {
    const SETTING = {
      id: `${GOOGLE}/pageSize`,
      kind: "substrate.reamde.dev/core/setting",
      properties: { displayName: "Page size", type: "int", value: "50" },
      labels: {},
      version: 1,
      createdAt: HOUR_AGO,
      updatedAt: HOUR_AGO,
    }

    it("renders the provider's own settings as a form", async () => {
      serve({ settings: [SETTING] })
      renderPage(<ProviderPage />)
      expect(await screen.findByLabelText(/Page size/)).toBeTruthy()
    })

    it("shows which record each need uses, and binds another, in technical mode only", async () => {
      serve({
        statuses: [
          status({
            inputs: [
              {
                name: "client",
                kind: CONFIG,
                record: "default",
                via: "default",
              },
              { name: "extra", kind: CONTACT, description: "a contact" },
            ],
          }),
        ],
      })
      renderPage(<ProviderPage />, true)
      const card = (await screen.findByText("extra")).closest(
        '[data-slot="input-card"]'
      ) as HTMLElement
      expect(card).toBeTruthy()
      // The credentials input is step 2's, not listed here.
      expect(
        document.querySelectorAll('[data-slot="input-card"]')
      ).toHaveLength(1)
    })
  })

  describe("another package on the same address", () => {
    const PEOPLE_STATUS: BundleStatus = {
      id: `${HOME}/people`,
      name: "people",
      authority: HOME,
      package: "people",
      installed: true,
      enabled: true,
      version: 7,
      origin: "samples.substrate.reamde.dev/people",
      accounts: 0,
      functions: 0,
      kinds: 1,
      liveRecords: 12,
    }
    const PEOPLE: CatalogItem = {
      ...CATALOG,
      id: "samples.substrate.reamde.dev/people",
      name: "people",
      authority: "samples.substrate.reamde.dev",
      package: "people",
      description: "One record per human.",
      keptBy: "repository",
      provider: false,
      brings: ["collections"],
      closure: { ...CATALOG.closure, kinds: null, functions: null },
      suggestedMappings: [
        {
          id: "samples.substrate.reamde.dev/people/googlecontactperson",
          from: CONTACT,
          to: "samples.substrate.reamde.dev/people/person",
          package: GOOGLE,
          state: "ready",
        },
      ],
    }

    it("says what it is, and offers to land its waiting links after asking", async () => {
      params = { authority: HOME, pkg: "people" }
      serve({ statuses: [status(), PEOPLE_STATUS], catalog: [CATALOG, PEOPLE] })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("People", { selector: "h1" })).toBeTruthy()
      expect(screen.getByText("A sample you added")).toBeTruthy()
      expect(screen.queryByText("Set up")).toBeNull()
      fireEvent.click(screen.getByRole("button", { name: "Add again" }))
      const dialog = await screen.findByRole("dialog")
      expect(within(dialog).getByText(/REPLACES/)).toBeTruthy()
      fireEvent.click(within(dialog).getByRole("button", { name: "Add again" }))
      await waitFor(() =>
        expect(
          calls("POST").some((c) =>
            c.url.endsWith(
              `${encodeURIComponent("samples.substrate.reamde.dev/people")}/add`
            )
          )
        ).toBe(true)
      )
    })

    it("reads the entry the copy's origin names, not another publisher's sample of the same word", async () => {
      // Both land at ada.example.com/people. The other one comes later in
      // the catalog, so reading the entry by that id alone takes it.
      const OTHER: CatalogItem = {
        ...PEOPLE,
        id: "z.example.com/people",
        authority: "z.example.com",
        description: "People as z.example.com ships them.",
        installed: false,
        suggestedMappings: [
          {
            ...PEOPLE.suggestedMappings![0],
            id: "z.example.com/people/googlecontactperson",
            to: "z.example.com/people/person",
          },
        ],
      }
      params = { authority: HOME, pkg: "people" }
      serve({
        statuses: [status(), PEOPLE_STATUS],
        catalog: [
          CATALOG,
          {
            ...PEOPLE,
            installed: true,
            upgrade: { available: true, from: 7, to: 8, work: 1, lossy: false },
          },
          OTHER,
        ],
      })
      renderPage(<ProviderPage />)
      expect(await screen.findByText("One record per human.")).toBeTruthy()
      expect(screen.queryByText("People as z.example.com ships them.")).toBe(
        null
      )
      fireEvent.click(screen.getByRole("button", { name: /^Update$/ }))
      await waitFor(() =>
        expect(
          calls("POST")
            .filter((c) => c.url.startsWith(`${CATALOG_PATH}/`))
            .map((c) => c.url.slice(CATALOG_PATH.length + 1))
        ).toEqual([
          `${encodeURIComponent("samples.substrate.reamde.dev/people")}/add`,
        ])
      )
    })

    it("says so when nothing is called that", async () => {
      params = { authority: HOME, pkg: "nothing" }
      renderPage(<ProviderPage />)
      expect(await screen.findByText("Nothing here")).toBeTruthy()
    })
  })
})
