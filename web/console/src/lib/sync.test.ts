/** The Connections page's pure half: the trait read leniently off a record,
 * the health a row wears, the provider fold, and which of a kind's triggers
 * are the on-request ones. */

import { describe, expect, it } from "vitest"

import type { BundleStatus, KindInfo, SubstrateRecord } from "@/lib/api/types"
import {
  accountViewOf,
  accountViewsOf,
  cascadingKinds,
  splitFailure,
  countPhrase,
  credentialHelp,
  cursorText,
  durationText,
  healthOf,
  kindGlobMatches,
  kindHasTrait,
  labelAtStart,
  providerConfigured,
  providerNextStep,
  providerViews,
  requestPending,
  requestUnstarted,
  REQUEST_WAIT_MS,
  requestServed,
  requestTriggers,
  syncFieldsOf,
  triggersOnKind,
  type AccountView,
} from "./sync"

const GOOGLE = "providers.substrate.reamde.dev/google"
const ACCOUNT = `${GOOGLE}/account`

function kind(
  identity: string,
  traits: string[],
  props: Record<string, unknown> = {}
): KindInfo {
  const [authority, pkg, name] = identity.split("/")
  return {
    identity,
    name,
    authority,
    package: pkg,
    version: 1,
    source: "published",
    description: "",
    definition: { traits, properties: props },
  }
}

function record(
  id: string,
  properties: Record<string, unknown>,
  k = ACCOUNT
): SubstrateRecord {
  return {
    id,
    kind: k,
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-09-19T08:00:00Z",
    updatedAt: "2026-09-19T09:00:00Z",
  }
}

describe("syncFieldsOf", () => {
  it("reads the trait's properties and narrows the state", () => {
    const f = syncFieldsOf({
      syncState: "erroring",
      syncMessage: "ok (12 pending)",
      syncError: "gmail: HTTP 403",
      syncPaused: false,
      lastSyncDurationMs: "1200",
      syncProgress: { phase: "drain", done: "3", total: 10 },
      syncStreams: { gmail: { state: "erroring", pending: 12 }, contacts: {} },
    })
    expect(f.state).toBe("erroring")
    expect(f.lastSyncDurationMs).toBe(1200)
    expect(f.progress).toEqual({
      phase: "drain",
      done: 3,
      total: 10,
      pending: 0,
    })
    expect(f.streams.gmail.pending).toBe(12)
    expect(f.streams.contacts.pending).toBe(0)
  })

  it("keeps a body's own word beside the neutral state", () => {
    const f = syncFieldsOf({ syncState: "backfilling" })
    expect(f.state).toBe("never")
    expect(f.rawState).toBe("backfilling")
  })

  it("survives a mis-shaped progress and no streams", () => {
    const f = syncFieldsOf({ syncProgress: "half", syncStreams: [1, 2] })
    expect(f.progress).toBeUndefined()
    expect(f.streams).toEqual({})
  })
})

describe("requestServed", () => {
  it("is served with no request, and once the ack reaches the request", () => {
    expect(requestServed({})).toBe(true)
    expect(requestServed({ requestedAt: "2026-09-19T09:00:00Z" })).toBe(false)
    expect(
      requestServed({
        requestedAt: "2026-09-19T09:00:00Z",
        requestedAck: "2026-09-19T08:00:00Z",
      })
    ).toBe(false)
    expect(
      requestServed({
        requestedAt: "2026-09-19T09:00:00Z",
        requestedAck: "2026-09-19T09:00:00Z",
      })
    ).toBe(true)
  })
})

describe("requestPending", () => {
  const requestedAt = "2026-10-20T08:40:00.123456789Z"
  // Five minutes after the request: every case below sits inside the wait,
  // whatever the real clock reads.
  const now = Date.parse("2026-10-20T08:45:00Z")
  it("waits while the request is newer than the last start and the ack", () => {
    expect(requestPending({ paused: false }, now)).toBe(false)
    expect(requestPending({ paused: false, requestedAt }, now)).toBe(true)
    expect(
      requestPending(
        {
          paused: false,
          requestedAt,
          lastSyncStartedAt: "2026-10-20T08:00:00Z",
          requestedAck: "2026-10-19T08:00:00Z",
        },
        now
      )
    ).toBe(true)
  })
  it("is answered once a run starts after it or the ack reaches it", () => {
    expect(
      requestPending(
        {
          paused: false,
          requestedAt,
          lastSyncStartedAt: "2026-10-20T08:40:05Z",
        },
        now
      )
    ).toBe(false)
    expect(
      requestPending(
        { paused: false, requestedAt, requestedAck: requestedAt },
        now
      )
    ).toBe(false)
  })
  it("waits for nothing on a paused account or an unreadable instant", () => {
    expect(requestPending({ paused: true, requestedAt }, now)).toBe(false)
    expect(requestPending({ paused: false, requestedAt: "soon" }, now)).toBe(
      false
    )
    expect(
      requestPending(
        {
          paused: false,
          requestedAt,
          lastSyncStartedAt: "earlier",
        },
        now
      )
    ).toBe(false)
  })
  it("stops waiting once the request is fifteen minutes old", () => {
    const f = { paused: false, requestedAt: "2026-10-20T08:40:00Z" }
    expect(requestPending(f, Date.parse("2026-10-20T08:54:59Z"))).toBe(true)
    expect(requestPending(f, Date.parse("2026-10-20T08:55:00Z"))).toBe(false)
    expect(REQUEST_WAIT_MS).toBe(15 * 60_000)
  })
  it("is answered by a newer start at any age", () => {
    const f = {
      paused: false,
      requestedAt: "2026-10-20T08:40:00Z",
      lastSyncStartedAt: "2026-10-20T08:40:02Z",
    }
    expect(requestPending(f, Date.parse("2026-10-20T08:41:00Z"))).toBe(false)
    expect(requestPending(f, Date.parse("2026-10-20T10:00:00Z"))).toBe(false)
  })
})

describe("requestUnstarted", () => {
  const requestedAt = "2026-10-20T08:40:00Z"
  const late = Date.parse("2026-10-20T08:55:00Z")
  it("is true once the request waited fifteen minutes with no start or ack", () => {
    expect(requestUnstarted({ paused: false, requestedAt }, late)).toBe(true)
    expect(
      requestUnstarted(
        {
          paused: false,
          requestedAt,
          lastSyncStartedAt: "2026-10-20T08:00:00Z",
          requestedAck: "2026-10-19T08:00:00Z",
        },
        late
      )
    ).toBe(true)
  })
  it("is false under fifteen minutes", () => {
    expect(
      requestUnstarted(
        { paused: false, requestedAt },
        Date.parse("2026-10-20T08:54:59Z")
      )
    ).toBe(false)
  })
  it("is false on a paused account, an unreadable instant or no request", () => {
    expect(requestUnstarted({ paused: true, requestedAt }, late)).toBe(false)
    expect(requestUnstarted({ paused: false, requestedAt: "soon" }, late)).toBe(
      false
    )
    expect(requestUnstarted({ paused: false }, late)).toBe(false)
  })
  it("is false once a start or an ack reaches the request", () => {
    expect(
      requestUnstarted(
        {
          paused: false,
          requestedAt,
          lastSyncStartedAt: "2026-10-20T08:40:05Z",
        },
        late
      )
    ).toBe(false)
    expect(
      requestUnstarted(
        { paused: false, requestedAt, requestedAck: requestedAt },
        late
      )
    ).toBe(false)
  })
})

describe("healthOf", () => {
  const ok = syncFieldsOf({ syncState: "ok" })
  it("is broken on a dead grant, an erroring sync or a legacy erroring status", () => {
    expect(healthOf("erroring", ok)).toBe("broken")
    expect(healthOf("connected", syncFieldsOf({ syncState: "erroring" }))).toBe(
      "broken"
    )
    expect(
      healthOf(
        "connected",
        syncFieldsOf({}),
        "erroring: github returned HTTP 403"
      )
    ).toBe("broken")
  })
  it("wants attention while pending, paused or throttled", () => {
    expect(healthOf("pending", ok)).toBe("attention")
    expect(
      healthOf("connected", syncFieldsOf({ syncState: "ok", syncPaused: true }))
    ).toBe("attention")
    expect(
      healthOf("connected", syncFieldsOf({ syncState: "throttled" }))
    ).toBe("attention")
    expect(healthOf(undefined, syncFieldsOf({}))).toBe("attention")
  })
  it("lets the trait's state win over a legacy erroring status", () => {
    const legacy = "erroring: oauthflow: refresh: provider answered 400"
    expect(
      healthOf("connected", syncFieldsOf({ syncState: "running" }), legacy)
    ).toBe("healthy")
    expect(
      healthOf("connected", syncFieldsOf({ syncState: "throttled" }), legacy)
    ).toBe("attention")
  })
  it("reads a failing account whose request waits for its run as being checked again", () => {
    const failing = {
      syncState: "erroring",
      lastSyncStartedAt: "2026-10-20T08:00:00Z",
      syncRequestedAt: "2026-10-20T08:40:00Z",
    }
    const now = Date.parse("2026-10-20T08:45:00Z")
    expect(healthOf("connected", syncFieldsOf(failing), undefined, now)).toBe(
      "healthy"
    )
    expect(
      healthOf(
        "connected",
        syncFieldsOf({ ...failing, lastSyncStartedAt: "2026-10-20T08:40:02Z" }),
        undefined,
        now
      )
    ).toBe("broken")
  })
  it("is broken again once the request is fifteen minutes old", () => {
    const failing = syncFieldsOf({
      syncState: "erroring",
      lastSyncStartedAt: "2026-10-20T08:00:00Z",
      syncRequestedAt: "2026-10-20T08:40:00Z",
    })
    expect(
      healthOf(
        "connected",
        failing,
        undefined,
        Date.parse("2026-10-20T08:55:00Z")
      )
    ).toBe("broken")
  })
  it("is healthy when connected and synced, idle when connected and never synced", () => {
    expect(healthOf("connected", ok)).toBe("healthy")
    expect(healthOf("connected", syncFieldsOf({}), "ok")).toBe("healthy")
    expect(healthOf("connected", syncFieldsOf({}))).toBe("idle")
  })
})

describe("accountViewsOf", () => {
  it("tells apart two accounts of one provider that share a label", () => {
    const kinds = [kind(ACCOUNT, ["accountconfig"])]
    const labels = accountViewsOf(
      [
        record("a", {}),
        record("b", {}),
        record("c", { email: "x@example.com" }),
      ],
      kinds
    ).map((v) => v.label)
    expect(labels).toEqual([
      "your Google account",
      "your Google account (2)",
      "x@example.com",
    ])
  })
})

describe("splitFailure", () => {
  it("splits the sentence from the technical text", () => {
    expect(splitFailure("Slack had a problem.\nHTTP 503\n<html>")).toEqual({
      line: "Slack had a problem.",
      technical: "HTTP 503\n<html>",
    })
    expect(splitFailure("ok")).toEqual({ line: "ok", technical: "" })
  })
})

describe("accountViewOf", () => {
  const kinds = [kind(ACCOUNT, ["accountconfig", "sync"])]
  it("labels by email, folds the provider and reads the trait", () => {
    const v = accountViewOf(
      record("george-work", {
        email: "george@example.com",
        tokenStatus: "connected",
        grantedScopes: ["a", "b"],
        syncFrequency: "hourly",
        backfillDepth: "last30d",
        syncState: "ok",
      }),
      kinds
    )
    expect(v.label).toBe("george@example.com")
    expect(v.provider).toBe(GOOGLE)
    expect(v.grantedScopes).toEqual(["a", "b"])
    expect(v.syncable).toBe(true)
    expect(v.health).toBe("healthy")
  })
  it("falls back through displayName, login and the provider's name, and is not syncable without the trait", () => {
    const plain = [kind(ACCOUNT, ["accountconfig"])]
    expect(
      accountViewOf(record("x", { displayName: "Work" }), plain).label
    ).toBe("Work")
    expect(accountViewOf(record("x", { login: "geoah" }), plain).label).toBe(
      "geoah"
    )
    const v = accountViewOf(record("01m700z6k8ebmtrjx7rwcf2qd1", {}), plain)
    expect(v.label).toBe("your Google account")
    expect(v.syncable).toBe(false)
  })
})

describe("kindHasTrait", () => {
  it("matches the bare shipped spelling and the full identity", () => {
    expect(
      kindHasTrait(kind(ACCOUNT, ["sync"]), "substrate.reamde.dev/core/sync")
    ).toBe(true)
    expect(
      kindHasTrait(
        kind(ACCOUNT, ["substrate.reamde.dev/core/sync"]),
        "substrate.reamde.dev/core/sync"
      )
    ).toBe(true)
    expect(
      kindHasTrait(
        kind(ACCOUNT, ["accountconfig"]),
        "substrate.reamde.dev/core/sync"
      )
    ).toBe(false)
    expect(kindHasTrait(undefined, "x")).toBe(false)
  })

  it("finds a core trait named bare in a declaration that names it in full", () => {
    const full = kind(ACCOUNT, [
      "substrate.reamde.dev/core/accountconfig",
      "substrate.reamde.dev/core/oauth2",
    ])
    expect(kindHasTrait(full, "accountconfig")).toBe(true)
    expect(kindHasTrait(full, "oauth2")).toBe(true)
    // A package-local look-alike is not the core trait.
    expect(
      kindHasTrait(kind(ACCOUNT, ["a.example.com/p/oauth2"]), "oauth2")
    ).toBe(false)
  })

  it("reads a binding that picks a variant as the trait it names", () => {
    const trace = kind("a.example.com/observations/trace", [
      "substrate.reamde.dev/core/observed(packed)",
    ])
    expect(kindHasTrait(trace, "substrate.reamde.dev/core/observed")).toBe(true)
    expect(kindHasTrait(trace, "substrate.reamde.dev/core/sync")).toBe(false)
    const task = kind("a.example.com/tasks/task", [
      "substrate.reamde.dev/core/temporal(point: dueAt)",
    ])
    expect(kindHasTrait(task, "temporal")).toBe(true)
  })
})

describe("providerViews", () => {
  const status = (over: Partial<BundleStatus>): BundleStatus => ({
    id: GOOGLE,
    name: "google",
    authority: "providers.substrate.reamde.dev",
    package: "google",
    installed: true,
    enabled: true,
    accounts: 0,
    functions: 0,
    kinds: 0,
    liveRecords: 0,
    ...over,
  })
  const kinds = [
    kind(ACCOUNT, ["accountconfig", "sync"]),
    kind(`${GOOGLE}/config`, ["oauth2"], {
      clientId: { type: "string" },
      clientSecret: { type: "secret" },
    }),
    kind("samples.substrate.reamde.dev/tasks/task", []),
  ]
  const accounts = [
    accountViewOf(record("a", { tokenStatus: "connected" }), kinds),
    accountViewOf(record("b", { tokenStatus: "pending" }), kinds),
    accountViewOf(record("c", {}), kinds),
  ]

  it("lists a bundle with an account kind, counting its accounts by token status", () => {
    const [p] = providerViews(
      [
        status({
          inputs: [
            {
              name: "client",
              kind: `${GOOGLE}/config`,
              record: "default",
              via: "default",
            },
          ],
        }),
      ],
      new Set(),
      kinds,
      accounts
    )
    expect(p.id).toBe(GOOGLE)
    expect(p.accountKind?.identity).toBe(ACCOUNT)
    expect(p.configKind?.identity).toBe(`${GOOGLE}/config`)
    expect(p.configRecord).toBe("default")
    expect(p.configured).toBe(true)
    expect(p.byTokenStatus).toEqual({
      connected: 1,
      pending: 1,
      "not connected": 1,
    })
    expect(countPhrase(p.byTokenStatus)).toBe(
      "1 connected, 1 not connected, 1 pending"
    )
  })

  it("reads credentials missing off the oauth-client setup item", () => {
    const [p] = providerViews(
      [
        status({
          inputs: [{ name: "client", kind: `${GOOGLE}/config` }],
          setup: [{ code: "missing", input: "client", message: "no client" }],
        }),
      ],
      new Set(),
      kinds,
      []
    )
    expect(p.configured).toBe(false)
    expect(p.setupSteps).toBe(1)
  })

  it("includes a catalog provider with no accounts yet and leaves a sample out", () => {
    const rows = providerViews(
      [
        status({}),
        status({
          id: "samples.substrate.reamde.dev/tasks",
          name: "tasks",
          package: "tasks",
        }),
      ],
      new Set([GOOGLE]),
      kinds,
      []
    )
    expect(rows.map((r) => r.id)).toEqual([GOOGLE])
  })

  it("reads whether connecting is a consent flow off the client input's trait", () => {
    const client = { name: "client", kind: `${GOOGLE}/config`, record: "x" }
    const [oauth] = providerViews(
      [status({ inputs: [client] })],
      new Set(),
      kinds,
      []
    )
    expect(oauth.oauth).toBe(true)
    const [token] = providerViews(
      [status({ inputs: [client] })],
      new Set(),
      [
        kind(ACCOUNT, ["accountconfig", "sync"]),
        kind(`${GOOGLE}/config`, [], { apiKey: { type: "secret" } }),
      ],
      []
    )
    expect(token.oauth).toBe(false)
  })
})

describe("providerNextStep", () => {
  const status = (over: Partial<BundleStatus>): BundleStatus => ({
    id: GOOGLE,
    name: "google",
    authority: "providers.substrate.reamde.dev",
    package: "google",
    installed: true,
    enabled: true,
    accounts: 0,
    functions: 0,
    kinds: 0,
    liveRecords: 0,
    ...over,
  })
  const client = { name: "client", kind: `${GOOGLE}/config`, record: "x" }
  const oauthKinds = [
    kind(ACCOUNT, ["accountconfig", "sync"]),
    kind(`${GOOGLE}/config`, ["oauth2"], {
      clientId: { type: "string" },
      clientSecret: { type: "secret" },
    }),
  ]
  const tokenKinds = [
    kind(ACCOUNT, ["accountconfig", "sync"]),
    kind(`${GOOGLE}/config`, [], { apiKey: { type: "secret" } }),
  ]
  const step = (
    over: Partial<BundleStatus>,
    accounts: AccountView[],
    kinds = oauthKinds
  ) =>
    providerNextStep(
      providerViews([status(over)], new Set(), kinds, accounts)[0]
    )

  it("walks install, credentials, account, connect, ready in that order", () => {
    expect(step({ enabled: false, inputs: [client] }, []).step).toBe("install")
    expect(
      step(
        {
          inputs: [client],
          setup: [{ code: "oauth-client", input: "client", message: "" }],
        },
        []
      ).step
    ).toBe("credentials")
    expect(step({ inputs: [client] }, []).step).toBe("account")
    const connected = accountViewOf(
      record("a", { tokenStatus: "connected", email: "a@example.com" }),
      oauthKinds
    )
    const pending = accountViewOf(
      record("b", { tokenStatus: "pending", email: "b@example.com" }),
      oauthKinds
    )
    const next = step({ inputs: [client] }, [connected, pending])
    expect(next.step).toBe("connect")
    expect(next.account?.label).toBe("b@example.com")
    expect(step({ inputs: [client] }, [connected]).step).toBe("ready")
  })

  it("never asks a token provider to connect", () => {
    const account = accountViewOf(record("a", {}), tokenKinds)
    expect(step({ inputs: [client] }, [account], tokenKinds).step).toBe("ready")
  })

  it("has nothing to add on a catalog provider that declares no account kind", () => {
    const [p] = providerViews(
      [status({ inputs: [client] })],
      new Set([GOOGLE]),
      [kind(`${GOOGLE}/config`, ["oauth2"], { clientId: { type: "string" } })],
      []
    )
    expect(p.accountKind).toBeUndefined()
    expect(providerNextStep(p).step).toBe("none")
  })
})

describe("providerConfigured", () => {
  const oauthKinds = [
    kind(`${GOOGLE}/config`, ["oauth2"], { clientId: { type: "string" } }),
  ]
  const tokenKinds = [
    kind(`${GOOGLE}/config`, [], { apiKey: { type: "secret" } }),
  ]
  const client = { name: "client", kind: `${GOOGLE}/config`, record: "x" }

  it("is false while the oauth client is incomplete or its input unresolved", () => {
    expect(
      providerConfigured(
        {
          inputs: [client],
          setup: [{ code: "oauth-client", input: "client", message: "" }],
        },
        oauthKinds
      )
    ).toBe(false)
    expect(
      providerConfigured(
        {
          inputs: [{ name: "client", kind: `${GOOGLE}/config` }],
          setup: [{ code: "missing", input: "client", message: "" }],
        },
        oauthKinds
      )
    ).toBe(false)
    expect(providerConfigured({ inputs: [client] }, oauthKinds)).toBe(true)
  })

  it("reads a token provider's missing config off its first input", () => {
    expect(
      providerConfigured(
        {
          inputs: [{ name: "token", kind: `${GOOGLE}/config` }],
          setup: [{ code: "missing", input: "token", message: "" }],
        },
        tokenKinds
      )
    ).toBe(false)
    expect(
      providerConfigured(
        { inputs: [{ name: "token", kind: `${GOOGLE}/config`, record: "x" }] },
        tokenKinds
      )
    ).toBe(true)
  })
})

describe("triggers on a kind", () => {
  const trigger = (id: string, kinds: string[], when = "") =>
    record(
      id,
      {
        enabled: true,
        source: { record: { kinds, ops: ["create", "update"], when } },
      },
      "substrate.reamde.dev/core/trigger"
    )

  it("matches the four glob spellings", () => {
    expect(kindGlobMatches("*", ACCOUNT)).toBe(true)
    expect(kindGlobMatches("providers.substrate.reamde.dev/*", ACCOUNT)).toBe(
      true
    )
    expect(kindGlobMatches(`${GOOGLE}/*`, ACCOUNT)).toBe(true)
    expect(kindGlobMatches(ACCOUNT, ACCOUNT)).toBe(true)
    expect(kindGlobMatches(`${GOOGLE}/contact`, ACCOUNT)).toBe(false)
  })

  it("finds the record triggers on the kind and the on-request ones among them", () => {
    const sources = triggersOnKind(
      [
        trigger(
          "google-gmail-on-connect",
          [ACCOUNT],
          '!("gmailLastSyncedAt" in record.properties)'
        ),
        trigger(
          "google-gmail-on-request",
          [ACCOUNT],
          "record.properties.syncRequestedAt != x"
        ),
        trigger("mneme-on-demand", [`${GOOGLE}/*`]),
        trigger("other", ["samples.substrate.reamde.dev/tasks/task"]),
        record(
          "google-scheduled",
          { source: { schedule: { recurrence: "FREQ=HOURLY" } } },
          "substrate.reamde.dev/core/trigger"
        ),
      ],
      ACCOUNT
    )
    expect(sources.map((s) => s.id)).toEqual([
      "google-gmail-on-connect",
      "google-gmail-on-request",
      "mneme-on-demand",
    ])
    expect(requestTriggers(sources).map((s) => s.id)).toEqual([
      "google-gmail-on-request",
      "mneme-on-demand",
    ])
  })
})

describe("rendering helpers", () => {
  it("renders a cursor as its size, never its bytes", () => {
    expect(cursorText(undefined)).toBe("—")
    expect(cursorText("")).toBe("—")
    expect(cursorText("abc")).toBe("set")
    expect(cursorText([1, 2, 3])).toBe("3 entries")
    expect(cursorText({ a: 1, b: 2 })).toBe("2 keys")
  })
  it("renders a duration in the unit that reads", () => {
    expect(durationText(undefined)).toBe("")
    expect(durationText(250)).toBe("250 ms")
    expect(durationText(2500)).toBe("2.5 s")
    expect(durationText(45_000)).toBe("45 s")
    expect(durationText(300_000)).toBe("5 min")
  })
})

describe("credentialHelp", () => {
  const client = (pkg: string) =>
    kind(`providers.substrate.reamde.dev/${pkg}/config`, [], {
      clientId: { type: "string", description: "the OAuth client id" },
      clientSecret: { type: "secret", description: "sealed at rest" },
      budget: { type: "int", description: "a test seam" },
    })

  it("says where the client ID comes from and what happens to a secret", () => {
    expect(credentialHelp(client("google"), "Google", true)).toEqual({
      clientId: "From the app you created in Google Cloud.",
      clientSecret: "Saved once and never shown again.",
    })
    expect(credentialHelp(client("github"), "GitHub", true).clientId).toBe(
      "From the app you created with GitHub."
    )
  })

  it("helps a token provider's pasted key and nothing else", () => {
    const token = kind("providers.substrate.reamde.dev/linear/config", [], {
      apiKey: { type: "secret" },
      clientId: { type: "string" },
    })
    expect(credentialHelp(token, "Linear", false)).toEqual({
      apiKey: "Saved once and never shown again.",
    })
  })
})

describe("labelAtStart", () => {
  it("capitalises a plain name and leaves an address as written", () => {
    expect(labelAtStart("work")).toBe("Work")
    expect(labelAtStart("george@example.com")).toBe("george@example.com")
    expect(labelAtStart("octocat.dev")).toBe("octocat.dev")
    expect(labelAtStart("")).toBe("")
  })
})

describe("cascadingKinds", () => {
  const of = (identity: string, properties: Record<string, unknown>) =>
    ({
      identity,
      name: identity.split("/").pop()!,
      authority: "ada.example.com",
      package: "chat",
      version: 1,
      source: "installed",
      description: "",
      definition: { properties },
    }) as KindInfo
  const ACCOUNT = of("ada.example.com/chat/account", {})
  it("names the kinds whose reference to the account cascades", () => {
    const chat = of("ada.example.com/chat/chat", {
      account: {
        type: "reference",
        kind: ACCOUNT.identity,
        onDelete: "cascade",
      },
    })
    const note = of("ada.example.com/chat/note", {
      account: { type: "reference", kind: ACCOUNT.identity },
    })
    const other = of("ada.example.com/chat/other", {
      chat: { type: "reference", kind: chat.identity, onDelete: "cascade" },
    })
    expect(
      cascadingKinds([ACCOUNT, chat, note, other], ACCOUNT).map(
        (k) => k.identity
      )
    ).toEqual([chat.identity])
    expect(cascadingKinds([chat], undefined)).toEqual([])
  })
})
