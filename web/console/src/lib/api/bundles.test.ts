/** The bundle surface: the lifecycle state derivation the list + detail read
 * from a status, and the verbs POST to the computed lifecycle endpoints under
 * the bundle's owned-authority id. */

import { QueryClient } from "@tanstack/react-query"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import {
  ACCOUNT_CONFIG_TRAIT,
  bindBundleInput,
  bundleState,
  bundleStatusesQueryOptions,
  parseSubstrateOAuthMessage,
  purgeBundle,
  runBundleVerb,
  seedBundleStatus,
  setupCount,
  startOAuth,
  SUBSTRATE_OAUTH_SOURCE,
  traitRecordsQueryOptions,
  type BundleStatus,
} from "./bundles"
import { catalogQueryOptions } from "./catalog"
import { kindsQueryOptions } from "./kinds"
import type { CatalogItem } from "./types"

function status(over: Partial<BundleStatus> = {}): BundleStatus {
  return {
    id: "acme.example.com/reader",
    name: "reader",
    authority: "acme.example.com",
    package: "reader",
    installed: true,
    enabled: true,
    inputs: [
      {
        name: "connector",
        kind: "acme.example.com/reader/config",
        record: "default",
        via: "default",
      },
    ],
    accounts: 0,
    functions: 1,
    kinds: 2,
    liveRecords: 3,
    ...over,
  }
}

describe("bundleState", () => {
  it("reads uninstalled first — the marker overrides everything", () => {
    expect(bundleState(status({ installed: false, enabled: false }))).toBe(
      "uninstalled"
    )
  })
  it("reads disabled when installed but execution stopped", () => {
    expect(bundleState(status({ enabled: false }))).toBe("disabled")
  })
  it("reads enabled when installed and running; setup never moves it", () => {
    expect(bundleState(status())).toBe("enabled")
    expect(
      bundleState(
        status({
          setup: [
            {
              code: "missing",
              input: "connector",
              kind: "acme.example.com/reader/config",
              message: "no config record exists yet",
            },
          ],
        })
      )
    ).toBe("enabled")
  })
})

describe("setupCount", () => {
  it("is zero for a bundle with no setup key (ready is the absent list)", () => {
    expect(setupCount(status())).toBe(0)
    expect(setupCount(status({ setup: [] }))).toBe(0)
  })
  it("counts the standing steps", () => {
    expect(
      setupCount(
        status({
          setup: [
            { code: "missing", input: "connector", message: "m" },
            { code: "provider", record: "openai", message: "p" },
          ],
        })
      )
    ).toBe(2)
  })
})

/** A fresh status lands in the caches at once, and the catalog entry it
 * marks installed is the one the copy came from: an imported sample's id is
 * its repository's, and another publisher's sample of the same word lands at
 * that id too. */
describe("seedBundleStatus", () => {
  const entry = (authority: string): CatalogItem => ({
    id: `${authority}/tasks`,
    name: "tasks",
    authority,
    package: "tasks",
    description: "",
    version: 1,
    keptBy: "repository",
    installed: false,
    closure: {
      kinds: null,
      traits: null,
      functions: null,
      agents: null,
      mappings: null,
      records: null,
      triggers: null,
    },
  })

  it("marks the entry the copy's origin names, and no other", () => {
    const client = new QueryClient()
    client.setQueryData(bundleStatusesQueryOptions.queryKey, [])
    client.setQueryData(catalogQueryOptions.queryKey, [
      entry("a.example.com"),
      entry("z.example.com"),
    ])
    const copy = status({
      id: "ada.example.com/tasks",
      name: "tasks",
      authority: "ada.example.com",
      package: "tasks",
      origin: "z.example.com/tasks",
    })
    seedBundleStatus(client, copy)
    expect(
      client
        .getQueryData<CatalogItem[]>(catalogQueryOptions.queryKey)
        ?.map((i) => [i.id, i.installed])
    ).toEqual([
      ["a.example.com/tasks", false],
      ["z.example.com/tasks", true],
    ])
    expect(client.getQueryData(bundleStatusesQueryOptions.queryKey)).toEqual([
      copy,
    ])
  })

  it("clears the entry whose copy an import of the other one replaced", () => {
    const held = (origin: string) =>
      status({
        id: "ada.example.com/tasks",
        name: "tasks",
        authority: "ada.example.com",
        package: "tasks",
        origin,
      })
    const client = new QueryClient()
    client.setQueryData(bundleStatusesQueryOptions.queryKey, [
      held("a.example.com/tasks"),
    ])
    client.setQueryData(catalogQueryOptions.queryKey, [
      {
        ...entry("a.example.com"),
        installed: true,
        upgrade: { available: true, from: 1, to: 2, work: 1, lossy: false },
      },
      entry("z.example.com"),
    ])
    seedBundleStatus(client, held("z.example.com/tasks"))
    expect(
      client
        .getQueryData<CatalogItem[]>(catalogQueryOptions.queryKey)
        ?.map((i) => [i.id, i.installed, i.upgrade])
    ).toEqual([
      ["a.example.com/tasks", false, undefined],
      ["z.example.com/tasks", true, undefined],
    ])
  })
})

describe("lifecycle verbs", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  it("PATCHes the bundle record's disabled state by its owned-authority id", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify(status({ enabled: false })), { status: 200 })
    )
    await runBundleVerb("acme.example.com/reader", "disable")
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe(
      "/api/v1/substrate.reamde.dev/core/bundle/acme.example.com%2Freader"
    )
    expect(init?.method).toBe("PATCH")
    expect(JSON.parse(String(init?.body))).toEqual({
      properties: { disabled: true },
    })
  })

  it("purge PATCHes the purging state and returns the tombstoned-row count", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ purged: 12 }), { status: 200 })
    )
    const res = await purgeBundle("acme.example.com/reader")
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe(
      "/api/v1/substrate.reamde.dev/core/bundle/acme.example.com%2Freader"
    )
    expect(init?.method).toBe("PATCH")
    expect(JSON.parse(String(init?.body))).toEqual({
      properties: { purging: true },
    })
    expect(res.purged).toBe(12)
  })

  it("bind POSTs the input name and record to the bundle's bind sub-path", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify(status()), { status: 200 })
    )
    const res = await bindBundleInput(
      "acme.example.com/reader",
      "connector",
      "rec-1"
    )
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe(
      "/api/v1/substrate.reamde.dev/core/bundle/acme.example.com%2Freader/bind"
    )
    expect(init?.method).toBe("POST")
    expect(JSON.parse(String(init?.body))).toEqual({
      input: "connector",
      record: "rec-1",
    })
    expect(res.id).toBe("acme.example.com/reader")
  })

  it("bind with an empty record is the unbind", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify(status()), { status: 200 })
    )
    await bindBundleInput("acme.example.com/reader", "connector", "")
    const [, init] = fetchMock.mock.calls[0]
    expect(JSON.parse(String(init?.body))).toEqual({
      input: "connector",
      record: "",
    })
  })

  it("oauth/start sends the account's record path and returns the consent url", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ url: "https://consent" }), { status: 200 })
    )
    const record = "providers.substrate.reamde.dev/google/account/owner"
    const res = await startOAuth(record)
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe("/api/v1/oauth/start?pair=0")
    expect(JSON.parse(String(init?.body))).toEqual({ record })
    expect(res.url).toBe("https://consent")
  })
})

describe("the account-config trait read", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  /** A client that has read the kinds: one, which has these traits. */
  function clientWith(traits: string[]): QueryClient {
    const client = new QueryClient()
    client.setQueryData(kindsQueryOptions.queryKey, [
      {
        identity: "providers.substrate.reamde.dev/google/account",
        name: "account",
        authority: "providers.substrate.reamde.dev",
        package: "google",
        version: 1,
        source: "installed",
        description: "",
        definition: { traits },
      },
    ])
    return client
  }

  it("asks for no accounts where no kind has the trait, which the server would refuse", async () => {
    expect(
      await clientWith(["substrate.reamde.dev/core/sync"]).fetchQuery(
        traitRecordsQueryOptions(ACCOUNT_CONFIG_TRAIT)
      )
    ).toEqual({ records: [], capped: false })
    expect(fetchMock).not.toHaveBeenCalled()
  })

  // The trait is a KIND REFERENCE, and the Accounts section reads its
  // implementors off the records route: no kind named, `filter.implements`
  // alone. A spelling the server does not recognize is a refusal nobody sees
  // until the section is opened, so the identity and the URL it produces are
  // pinned here together.
  it("reads the host trait's implementors by its identity, through filter.implements", async () => {
    expect(ACCOUNT_CONFIG_TRAIT).toBe("substrate.reamde.dev/core/accountconfig")
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ records: [] }), { status: 200 })
    )
    await clientWith([ACCOUNT_CONFIG_TRAIT]).fetchQuery(
      traitRecordsQueryOptions(ACCOUNT_CONFIG_TRAIT)
    )
    const url = new URL(String(fetchMock.mock.calls[0][0]), "http://x")
    expect(url.pathname).toBe("/api/v1/records")
    expect(url.searchParams.get("first")).toBe("200")
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      implements: "substrate.reamde.dev/core/accountconfig",
    })
  })
})

describe("parseSubstrateOAuthMessage — the callback return contract", () => {
  it("parses a success into the connected record's path", () => {
    const record = "providers.substrate.reamde.dev/google/account/owner"
    expect(
      parseSubstrateOAuthMessage({
        source: SUBSTRATE_OAUTH_SOURCE,
        ok: true,
        record,
      })
    ).toEqual({ ok: true, record })
  })

  it("parses a failure into its correlation id", () => {
    expect(
      parseSubstrateOAuthMessage({
        source: SUBSTRATE_OAUTH_SOURCE,
        ok: false,
        correlation: "corr-9",
      })
    ).toEqual({ ok: false, correlation: "corr-9" })
  })

  it("keeps a failure even when the correlation id is missing (empty string)", () => {
    expect(
      parseSubstrateOAuthMessage({ source: SUBSTRATE_OAUTH_SOURCE, ok: false })
    ).toEqual({ ok: false, correlation: "" })
  })

  it("ignores a message whose source is not substrate-oauth", () => {
    expect(
      parseSubstrateOAuthMessage({
        source: "other",
        ok: true,
        record: "acct-1",
      })
    ).toBeNull()
    expect(
      parseSubstrateOAuthMessage({ ok: true, record: "acct-1" })
    ).toBeNull()
  })

  it("ignores a success with no record path (a connected row must be named)", () => {
    expect(
      parseSubstrateOAuthMessage({ source: SUBSTRATE_OAUTH_SOURCE, ok: true })
    ).toBeNull()
    expect(
      parseSubstrateOAuthMessage({
        source: SUBSTRATE_OAUTH_SOURCE,
        ok: true,
        record: "",
      })
    ).toBeNull()
  })

  it("ignores non-objects and a missing or non-boolean ok", () => {
    expect(parseSubstrateOAuthMessage(null)).toBeNull()
    expect(parseSubstrateOAuthMessage("substrate-oauth")).toBeNull()
    expect(parseSubstrateOAuthMessage(42)).toBeNull()
    expect(
      parseSubstrateOAuthMessage({ source: SUBSTRATE_OAUTH_SOURCE, ok: "yes" })
    ).toBeNull()
    expect(
      parseSubstrateOAuthMessage({ source: SUBSTRATE_OAUTH_SOURCE })
    ).toBeNull()
  })
})
