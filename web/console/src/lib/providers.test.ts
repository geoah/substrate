import { describe, expect, it, vi, beforeEach } from "vitest"
import { seedActors } from "@/lib/actors.test-fixtures"

import type { KindInfo, SubstrateRecord, TriggerStatus } from "@/lib/api/types"
import {
  andList,
  approvedWords,
  bundleParams,
  choiceSentence,
  chosenCount,
  collectionsListed,
  connectionWords,
  currentStep,
  enumLabel,
  fillsIn,
  firstSentence,
  lastSyncOf,
  providerActors,
  permissionState,
  providerStanding,
  providerTools,
  recurrenceWords,
  removalLadder,
  setupSteps,
  syncWords,
  toolActivity,
  triggerCadence,
  triggerCallable,
  type StandingInput,
  type StepFacts,
} from "@/lib/providers"
import { noteServerDate, resetServerClock } from "@/lib/api/http"
import { FAILED_PREVIEW_BLOCKER } from "@/lib/bundles"
import { shortDate } from "@/lib/format"
import { syncFieldsOf } from "@/lib/sync"

beforeEach(() => seedActors())

function record(
  id: string,
  properties: Record<string, unknown>,
  kind = "providers.substrate.reamde.dev/google/account"
): SubstrateRecord {
  return {
    id,
    kind,
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-09-01T00:00:00Z",
    updatedAt: "2026-09-01T00:00:00Z",
  }
}

const FACTS: StepFacts = {
  installed: true,
  needsCredentials: true,
  configured: false,
  hasAccountKind: true,
  accounts: [],
}

function states(f: StepFacts) {
  return setupSteps(f).map((s) => `${s.key}:${s.state}`)
}

const UNREACHABLE =
  "Beeper Desktop is not reachable (since 2026-10-20 12:45 UTC); syncing resumes when it is back"

describe("setupSteps", () => {
  it("makes adding the provider the current step until it is here", () => {
    expect(states({ ...FACTS, installed: false })).toEqual([
      "add:now",
      "credentials:todo",
      "account:todo",
      "choose:todo",
    ])
  })

  it("asks for the sign-in details next", () => {
    expect(states(FACTS)).toEqual([
      "add:done",
      "credentials:now",
      "account:todo",
      "choose:todo",
    ])
    expect(currentStep(setupSteps(FACTS))?.n).toBe(2)
  })

  it("asks for an account once the details are saved", () => {
    expect(states({ ...FACTS, configured: true })).toEqual([
      "add:done",
      "credentials:done",
      "account:now",
      "choose:todo",
    ])
  })

  it("keeps connecting current while the only account waits for approval", () => {
    expect(
      states({
        ...FACTS,
        configured: true,
        accounts: [{ connected: false, chosen: 2 }],
      })
    ).toEqual(["add:done", "credentials:done", "account:now", "choose:done"])
  })

  it("asks what to bring in when a connected account has nothing on", () => {
    expect(
      states({
        ...FACTS,
        configured: true,
        accounts: [{ connected: true, chosen: 0 }],
      })
    ).toEqual(["add:done", "credentials:done", "account:done", "choose:now"])
  })

  it("is done with a connected account that brings something in", () => {
    const steps = setupSteps({
      ...FACTS,
      configured: true,
      accounts: [{ connected: true, chosen: 1 }],
    })
    expect(currentStep(steps)).toBeUndefined()
  })

  it("needs no details and no account where the provider declares neither", () => {
    expect(
      states({ ...FACTS, needsCredentials: false, hasAccountKind: false })
    ).toEqual(["add:done", "credentials:done", "account:done", "choose:done"])
  })

  it("treats an account kind without switches as nothing to choose", () => {
    expect(
      states({
        ...FACTS,
        configured: true,
        accounts: [{ connected: true, chosen: undefined }],
      })
    ).toEqual(["add:done", "credentials:done", "account:done", "choose:done"])
  })
})

describe("collectionsListed", () => {
  const unfinished = setupSteps(FACTS)
  const connected = setupSteps({
    ...FACTS,
    configured: true,
    accounts: [{ connected: true, chosen: 1 }],
  })

  it("leaves out a provider added and left before an account connected", () => {
    expect(collectionsListed(unfinished, false)).toBe(false)
    expect(
      collectionsListed(
        setupSteps({
          ...FACTS,
          configured: true,
          accounts: [{ connected: false, chosen: 2 }],
        }),
        false
      )
    ).toBe(false)
  })

  it("lists a connected provider whose collections are still empty", () => {
    expect(collectionsListed(connected, false)).toBe(true)
    expect(collectionsListed(connected, undefined)).toBe(true)
  })

  it("lists a provider that is not connected while its collections hold records", () => {
    expect(collectionsListed(unfinished, true)).toBe(true)
    expect(collectionsListed(undefined, true)).toBe(true)
  })

  it("does not say while what decides it is unread", () => {
    expect(collectionsListed(unfinished, undefined)).toBeUndefined()
    expect(collectionsListed(undefined, false)).toBeUndefined()
  })
})

describe("chosenCount", () => {
  it("counts the switches that are on", () => {
    const r = record("a", { enabledGmail: true, enabledDrive: false })
    expect(chosenCount(r, ["enabledGmail", "enabledDrive"])).toBe(1)
    expect(chosenCount(r, [])).toBeUndefined()
  })
})

describe("providerStanding", () => {
  const ada = {
    record: { id: "ada" },
    label: "ada@example.com",
    tokenStatus: "connected",
    sync: syncFieldsOf({ syncState: "ok" }),
  }
  const base: StandingInput = {
    installed: true,
    enabled: true,
    quarantined: false,
    upgradeBlockers: [],
    otherSetup: [],
    steps: setupSteps({
      ...FACTS,
      configured: true,
      accounts: [{ connected: true, chosen: 1 }],
    }),
    oauth: true,
    accounts: [ada],
  }

  it("is On and up to date when every step is done", () => {
    expect(providerStanding(base)).toEqual({
      tone: "on",
      pill: "On",
      line: "Connected · up to date",
      problems: [],
    })
  })

  it("says it is syncing while a sync runs", () => {
    expect(
      providerStanding({
        ...base,
        accounts: [{ ...ada, sync: syncFieldsOf({ syncState: "running" }) }],
      }).line
    ).toBe("Connected · syncing")
  })

  it("offers to add a provider that is not here", () => {
    expect(providerStanding({ ...base, installed: false })).toEqual({
      tone: "add",
      pill: "",
      line: "Not added",
      problems: [],
    })
  })

  it("names the step a provider is on", () => {
    const s = providerStanding({
      ...base,
      accounts: [],
      steps: setupSteps(FACTS),
    })
    expect(s).toMatchObject({
      tone: "setup",
      pill: "Set up",
      step: 2,
      line: "Almost there · step 2 of 4",
      problems: [],
    })
  })

  it("says which account fails to sync, with the error, its technical text folded, and the fixes", () => {
    const s = providerStanding({
      ...base,
      accounts: [
        {
          ...ada,
          sync: syncFieldsOf({
            syncState: "erroring",
            syncError: "gmail: HTTP 403\ntrace",
          }),
        },
      ],
    })
    expect(s).toMatchObject({
      tone: "attention",
      pill: "Needs attention",
      line: "Syncing ada@example.com is failing",
    })
    expect(s.problems).toEqual([
      {
        code: "sync",
        summary: "Syncing ada@example.com is failing",
        detail: ["gmail: HTTP 403"],
        technical: "trace",
        account: "ada",
        fixes: ["sync-now", "reconnect"],
      },
    ])
  })

  it("asks to reconnect an account whose sign-in predates a switch it has on", () => {
    const s = providerStanding({
      ...base,
      accounts: [{ ...ada, ungranted: ["Gmail sending", "Calendar editing"] }],
    })
    expect(s).toMatchObject({
      tone: "attention",
      line: "Reconnect ada@example.com to approve Gmail sending and Calendar editing",
    })
    expect(s.problems).toEqual([
      {
        code: "permissions-missing",
        summary:
          "Reconnect ada@example.com to approve Gmail sending and Calendar editing",
        detail: [
          "They are turned on, but the account’s sign-in was approved before, so nothing can use them until you approve again.",
        ],
        account: "ada",
        fixes: ["reconnect"],
      },
    ])
  })

  it("leaves a missing switch to the sign-in problem while the sign-in is broken", () => {
    const s = providerStanding({
      ...base,
      accounts: [
        { ...ada, tokenStatus: "erroring", ungranted: ["Gmail sending"] },
      ],
    })
    expect(s.problems.map((p) => p.code)).toEqual(["sign-in"])
  })

  it("asks nothing of a token provider's accounts", () => {
    const s = providerStanding({
      ...base,
      oauth: false,
      accounts: [{ ...ada, ungranted: ["Gmail sending"] }],
    })
    expect(s.problems).toEqual([])
  })

  describe("a failing account asked to sync again", () => {
    // The production case: a refresh failed, the run broke on it, and the
    // owner reconnected, which stamped a request after the failed run.
    const failed = {
      syncState: "erroring",
      lastSyncStartedAt: "2026-10-20T08:00:00Z",
      syncRequestedAck: "2026-10-19T09:00:00Z",
    }
    // Five minutes after the request below, so the request is still waited
    // on whatever the real clock reads.
    const soon = Date.parse("2026-10-20T08:45:00Z")
    const standing = (
      props: Record<string, unknown>,
      legacy?: string,
      now = soon
    ) =>
      providerStanding(
        {
          ...base,
          accounts: [
            { ...ada, sync: syncFieldsOf(props), legacySyncStatus: legacy },
          ],
        },
        now
      )

    it("is failing while no request waits", () => {
      const s = standing({
        ...failed,
        syncError: "oauthflow: refresh: provider answered 400",
      })
      expect(s.problems.map((p) => p.code)).toEqual(["sync"])
    })

    it("raises nothing and reads as syncing while the request waits for its run", () => {
      const s = standing({
        ...failed,
        syncRequestedAt: "2026-10-20T08:40:00Z",
      })
      expect(s).toEqual({
        tone: "on",
        pill: "On",
        line: "Connected · syncing",
        problems: [],
      })
      expect(
        standing({}, "erroring: oauthflow: refresh: provider answered 400")
          .problems
      ).toHaveLength(1)
      expect(
        standing(
          { syncRequestedAt: "2026-10-20T08:40:00Z" },
          "erroring: oauthflow: refresh: provider answered 400"
        ).problems
      ).toEqual([])
    })

    it("is failing again, with the new reason, once the requested run fails", () => {
      const s = standing({
        ...failed,
        syncRequestedAt: "2026-10-20T08:40:00Z",
        lastSyncStartedAt: "2026-10-20T08:40:02Z",
        syncError: "whoop: HTTP 401",
      })
      expect(s.problems).toEqual([
        {
          code: "sync",
          summary: "Syncing ada@example.com is failing",
          detail: ["whoop: HTTP 401"],
          account: "ada",
          fixes: ["sync-now", "reconnect"],
        },
      ])
    })

    it("raises nothing while the requested run is in flight beside a legacy erroring status", () => {
      // The run started: the dispatcher wrote `running` and its start, and
      // the bundle rewrites the legacy string only when the run ends.
      const legacy =
        "erroring: oauthflow: refresh: provider answered 400, error code invalid_request"
      const running = {
        syncState: "running",
        syncMessage: "oauthflow: refresh: provider answered 400",
        syncRequestedAt: "2026-10-20T08:40:00Z",
        lastSyncStartedAt: "2026-10-20T08:40:01Z",
      }
      expect(standing(running, legacy)).toEqual({
        tone: "on",
        pill: "On",
        line: "Connected · syncing",
        problems: [],
      })
      // A bundle that files a rate limit as `throttled` beside an
      // `erroring: rate limited` string is waiting, not failing.
      expect(
        standing({ syncState: "throttled" }, "erroring: rate limited").problems
      ).toEqual([])
    })

    it("measures the request by the server's clock when no `now` is given", () => {
      vi.useFakeTimers()
      try {
        // The browser runs 30 minutes behind the server; the request is 16
        // minutes old by the server.
        vi.setSystemTime(Date.parse("2026-10-20T08:26:00Z"))
        noteServerDate("Tue, 20 Oct 2026 08:56:00 GMT")
        const s = providerStanding({
          ...base,
          accounts: [
            {
              ...ada,
              sync: syncFieldsOf({
                ...failed,
                syncRequestedAt: "2026-10-20T08:40:00Z",
              }),
            },
          ],
        })
        expect(s.problems[0]?.detail).toContain(
          "The sync you asked for 16m ago hasn’t started."
        )
      } finally {
        resetServerClock()
        vi.useRealTimers()
      }
    })

    it("is failing again, saying the request has not started, once it is fifteen minutes old", () => {
      const late = Date.parse("2026-10-20T08:55:00Z")
      const s = standing(
        {
          ...failed,
          syncError: "oauthflow: refresh: provider answered 400",
          syncRequestedAt: "2026-10-20T08:40:00Z",
        },
        undefined,
        late
      )
      expect(s.tone).toBe("attention")
      expect(s.problems).toEqual([
        {
          code: "sync",
          summary: "Syncing ada@example.com is failing",
          detail: [
            "oauthflow: refresh: provider answered 400",
            "The sync you asked for 15m ago hasn’t started.",
          ],
          account: "ada",
          fixes: ["sync-now", "reconnect"],
        },
      ])
      // The legacy-string account reads the same once its request is old.
      expect(
        standing(
          { syncRequestedAt: "2026-10-20T08:40:00Z" },
          "erroring: oauthflow: refresh: provider answered 400",
          late
        ).problems
      ).toEqual([
        {
          code: "sync",
          summary: "Syncing ada@example.com is failing",
          detail: [
            "erroring: oauthflow: refresh: provider answered 400",
            "The sync you asked for 15m ago hasn’t started.",
          ],
          account: "ada",
          fixes: ["sync-now", "reconnect"],
        },
      ])
    })

    it("is failing when the request was answered or the account is paused", () => {
      const at = "2026-10-20T08:40:00Z"
      expect(
        standing({ ...failed, syncRequestedAt: at, syncRequestedAck: at })
          .problems
      ).toHaveLength(1)
      expect(
        standing({ ...failed, syncRequestedAt: at, syncPaused: true }).problems
      ).toHaveLength(1)
    })
  })

  it("reads a throttled account as waiting, not failing", () => {
    // Beeper's sync while the owner's computer sleeps (decision 0183).
    const s = providerStanding({
      ...base,
      accounts: [
        {
          ...ada,
          sync: syncFieldsOf({
            syncState: "throttled",
            syncMessage: UNREACHABLE,
          }),
        },
      ],
    })
    expect(s.problems).toEqual([])
    expect(s.line).toBe("Connected · waiting")
  })

  it("reads a legacy erroring status as a failing sync", () => {
    const s = providerStanding({
      ...base,
      oauth: false,
      accounts: [
        {
          ...ada,
          sync: syncFieldsOf({}),
          legacySyncStatus: "erroring: token expired",
        },
      ],
    })
    expect(s.problems[0]).toMatchObject({
      code: "sync",
      detail: ["erroring: token expired"],
      fixes: ["sync-now"],
    })
  })

  it("asks to reconnect an account whose sign-in stopped working, and says why", () => {
    const s = providerStanding({
      ...base,
      accounts: [
        {
          ...ada,
          tokenStatus: "erroring",
          tokenError:
            'oauthflow: refresh: provider answered 400, error code "invalid_grant"',
          sync: syncFieldsOf({ syncState: "erroring", syncError: "401" }),
        },
      ],
    })
    expect(s.problems).toEqual([
      {
        code: "sign-in",
        summary: "The sign-in for ada@example.com stopped working",
        detail: [
          'oauthflow: refresh: provider answered 400, error code "invalid_grant"',
        ],
        account: "ada",
        fixes: ["reconnect"],
      },
    ])
  })

  it("never gives a sync error as the reason a sign-in stopped working", () => {
    const s = providerStanding({
      ...base,
      accounts: [
        {
          ...ada,
          tokenStatus: "erroring",
          sync: syncFieldsOf({ syncState: "erroring", syncError: "401" }),
        },
      ],
    })
    expect(s.problems[0]).toMatchObject({ code: "sign-in", detail: undefined })
  })

  it("says why it failed to load, before anything else", () => {
    const s = providerStanding({
      ...base,
      quarantined: true,
      installed: false,
      quarantineReason: "kind google/contact: unknown key",
      accounts: [{ ...ada, tokenStatus: "erroring" }],
    })
    expect(s).toMatchObject({ tone: "attention", line: "It failed to load" })
    expect(s.problems).toEqual([
      {
        code: "failed-to-load",
        summary: "It failed to load",
        detail: ["kind google/contact: unknown key"],
        fixes: ["add-again"],
      },
    ])
  })

  it("names what blocks an update", () => {
    const s = providerStanding({
      ...base,
      upgradeBlockers: ["google/contact: 3 records still hold nickname"],
    })
    expect(s.line).toBe("An update is waiting on your records")
    expect(s.problems[0].detail).toEqual([
      "google/contact: 3 records still hold nickname",
    ])
    expect(
      providerStanding({ ...base, upgradeBlockers: [FAILED_PREVIEW_BLOCKER] })
        .problems[0].summary
    ).toBe("An update couldn’t be checked")
  })

  it("names the connected app builds holding an update back, and a publisher it could not read", () => {
    const line =
      'Workouts (https://workouts.example.com/client.json), build "2.1", asks for version 3; no check-in recorded'
    const s = providerStanding({
      ...base,
      upgradeBlockers: [
        line,
        "training/session: 3 records still hold nickname",
      ],
      upgradeHolders: [
        {
          clientName: "Workouts",
          clientId: "https://workouts.example.com/client.json",
          softwareVersion: "2.1",
          floor: 3,
        },
      ],
    })
    expect(s.line).toBe("An update is waiting on connected app builds")
    expect(s.problems[0].detail).toEqual([
      "Workouts build 2.1 asks for version 3; no check-in recorded",
      "training/session: 3 records still hold nickname",
    ])
    expect(
      providerStanding({
        ...base,
        upgradeBlockers: ["the publisher no longer lists held version 3"],
        upgradePublisherUnread: true,
      }).problems[0].summary
    ).toBe("An update couldn’t be checked against its publisher’s document")
  })

  it("counts the parked runs of its triggers and offers to retry them", () => {
    const s = providerStanding({
      ...base,
      triggers: [
        { id: "google-gmail-scheduled", parked: 2 },
        { id: "google-drive-scheduled", parked: 1 },
        { id: "google-contacts-scheduled", parked: 0 },
      ],
    })
    expect(s.line).toBe("3 runs failed and are waiting to be tried again")
    expect(s.problems[0].fixes).toEqual(["retry-parked"])
  })

  it("names a trigger that cannot run", () => {
    const s = providerStanding({
      ...base,
      triggers: [
        { id: "google-gmail-scheduled", parked: 0, error: "no such function" },
      ],
    })
    expect(s.problems[0]).toMatchObject({
      code: "trigger-broken",
      summary: "One of its syncs can’t run",
      detail: ["google-gmail-scheduled: no such function"],
    })
  })

  it("calls a setup gap a problem once accounts depend on it", () => {
    const gap = {
      ...base,
      otherSetup: [{ code: "setting" as const, message: "apiBase is empty" }],
    }
    expect(providerStanding(gap).problems).toEqual([
      {
        code: "setup-missing",
        summary: "A setting it needs is empty",
        detail: ["apiBase is empty"],
        fixes: ["set-up"],
      },
    ])
    expect(
      providerStanding({ ...gap, steps: setupSteps(FACTS) }).problems[0]
    ).toMatchObject({ summary: "Its sign-in details are missing" })
    // Without accounts it is still the set-up the steps walk through.
    expect(providerStanding({ ...gap, accounts: [] })).toMatchObject({
      tone: "setup",
      line: "Almost there · finish its settings",
    })
  })

  it("adds how many more problems there are to the card's line", () => {
    const s = providerStanding({
      ...base,
      upgradeBlockers: ["x"],
      triggers: [{ id: "t", parked: 1 }],
    })
    expect(s.line).toBe(
      "1 run failed and is waiting to be tried again · and 1 more"
    )
  })

  it("is Paused while disabled", () => {
    expect(providerStanding({ ...base, enabled: false })).toMatchObject({
      tone: "paused",
      pill: "Paused",
    })
  })

  it("gives every Needs attention a reason and a line that says it", () => {
    const accounts = {
      none: [],
      healthy: [ada],
      pending: [{ ...ada, tokenStatus: "pending" }],
      signIn: [{ ...ada, tokenStatus: "erroring" }],
      sync: [{ ...ada, sync: syncFieldsOf({ syncState: "erroring" }) }],
      legacy: [
        { ...ada, sync: syncFieldsOf({}), legacySyncStatus: "erroring" },
      ],
    }
    const triggers = {
      none: [],
      parked: [{ id: "t", parked: 2 }],
      broken: [{ id: "t", parked: 0, error: "no callable" }],
    }
    const flags = [true, false]
    let attention = 0
    for (const quarantined of flags)
      for (const installed of flags)
        for (const enabled of flags)
          for (const blockers of [[], ["x"], [FAILED_PREVIEW_BLOCKER]])
            for (const otherSetup of [
              [],
              [{ code: "setting" as const, message: "m" }],
            ])
              for (const steps of [base.steps, setupSteps(FACTS)])
                for (const oauth of flags)
                  for (const [name, list] of Object.entries(accounts))
                    for (const t of Object.values(triggers)) {
                      const input: StandingInput = {
                        installed,
                        enabled,
                        quarantined,
                        upgradeBlockers: blockers,
                        otherSetup,
                        steps,
                        oauth,
                        accounts: list,
                        triggers: t,
                      }
                      const s = providerStanding(input)
                      const context = JSON.stringify({ input, name })
                      expect(s.tone === "attention", context).toBe(
                        s.problems.length > 0
                      )
                      if (s.tone !== "attention") continue
                      attention++
                      expect(s.pill, context).toBe("Needs attention")
                      expect(s.line.startsWith(s.problems[0].summary)).toBe(
                        true
                      )
                      for (const p of s.problems) {
                        expect(p.summary, context).toMatch(/\S/)
                        expect(
                          p.fixes.length > 0 || (p.detail?.length ?? 0) > 0,
                          context
                        ).toBe(true)
                      }
                      // Whatever the old rule called broken still is.
                      const broken =
                        name === "signIn" ||
                        name === "sync" ||
                        name === "legacy"
                      if (quarantined || (installed && enabled && broken))
                        expect(s.tone, context).toBe("attention")
                    }
    expect(attention).toBeGreaterThan(0)
  })
})

describe("syncWords", () => {
  const words = (p: Record<string, unknown>) =>
    syncWords(syncFieldsOf(p), "Google").text
  it("says each of the trait's states in plain words", () => {
    expect(words({})).toBe("Not synced yet")
    expect(words({ syncState: "running" })).toBe("Syncing…")
    expect(words({ syncState: "ok" })).toBe("Up to date")
    expect(words({ syncState: "throttled" })).toBe("Waiting for Google")
    expect(words({ syncState: "ok", syncPaused: true })).toBe("Paused")
  })
  it("words a throttled sync as waiting, with its reason", () => {
    expect(
      syncWords(
        syncFieldsOf({ syncState: "throttled", syncMessage: UNREACHABLE }),
        "Beeper"
      )
    ).toEqual({ text: `Waiting for Beeper: ${UNREACHABLE}`, tone: "warn" })
  })
  it("does not quote an earlier run's error on a throttled sync", () => {
    expect(
      words({ syncState: "throttled", syncError: "502 invalid token" })
    ).toBe("Waiting for Google")
  })
  it("quotes the first line of the error", () => {
    expect(
      words({ syncState: "erroring", syncError: "gmail: HTTP 403\ntrace" })
    ).toBe("Having trouble: gmail: HTTP 403")
    expect(words({ syncState: "erroring" })).toBe("Having trouble")
  })
  it("says it is checking again while a request waits for its run", () => {
    const failing = {
      syncState: "erroring",
      syncError: "oauthflow: refresh: provider answered 400",
      lastSyncStartedAt: "2026-10-20T08:00:00Z",
      syncRequestedAt: "2026-10-20T08:40:00Z",
    }
    const soon = Date.parse("2026-10-20T08:45:00Z")
    expect(syncWords(syncFieldsOf(failing), "WHOOP", soon)).toEqual({
      text: "Checking again…",
      tone: "active",
    })
    expect(
      words({
        ...failing,
        lastSyncStartedAt: "2026-10-20T08:40:02Z",
        syncError: "whoop: HTTP 401",
      })
    ).toBe("Having trouble: whoop: HTTP 401")
    expect(words({ ...failing, syncPaused: true })).toBe("Paused")
  })
  it("says the sync hasn’t started once a request is fifteen minutes old", () => {
    const failing = syncFieldsOf({
      syncState: "erroring",
      syncError: "oauthflow: refresh: provider answered 400",
      lastSyncStartedAt: "2026-10-20T08:00:00Z",
      syncRequestedAt: "2026-10-20T08:40:00Z",
    })
    expect(
      syncWords(failing, "WHOOP", Date.parse("2026-10-20T08:55:00Z"))
    ).toEqual({
      text: "The sync you asked for 15m ago hasn’t started",
      tone: "bad",
    })
    expect(
      syncWords(failing, "WHOOP", Date.parse("2026-10-20T08:54:00Z"))
    ).toEqual({ text: "Checking again…", tone: "active" })
  })
  it("dates a request older than two weeks with “on”", () => {
    const failing = syncFieldsOf({
      syncState: "erroring",
      lastSyncStartedAt: "2026-09-30T08:00:00Z",
      syncRequestedAt: "2026-10-01T12:00:00Z",
    })
    expect(
      syncWords(failing, "WHOOP", Date.parse("2026-10-20T12:00:00Z")).text
    ).toBe(
      `The sync you asked for on ${shortDate("2026-10-01T12:00:00Z")} hasn’t started`
    )
  })
  it("measures a request by the server's clock when no `now` is given", () => {
    vi.useFakeTimers()
    try {
      // The browser runs 30 minutes behind the server; the request is 16
      // minutes old by the server.
      vi.setSystemTime(Date.parse("2026-10-20T08:26:00Z"))
      noteServerDate("Tue, 20 Oct 2026 08:56:00 GMT")
      const failing = syncFieldsOf({
        syncState: "erroring",
        lastSyncStartedAt: "2026-10-20T08:00:00Z",
        syncRequestedAt: "2026-10-20T08:40:00Z",
      })
      expect(syncWords(failing, "WHOOP").text).toBe(
        "The sync you asked for 16m ago hasn’t started"
      )
    } finally {
      resetServerClock()
      vi.useRealTimers()
    }
  })
})

describe("connectionWords", () => {
  it("says where an account's approval stands", () => {
    expect(connectionWords("connected", "Google").text).toBe("Connected")
    expect(connectionWords("pending", "Google").text).toBe(
      "Waiting for you to approve it at Google"
    )
    expect(connectionWords(undefined, "Google").text).toBe("Not connected yet")
    expect(connectionWords("erroring", "Google").tone).toBe("bad")
  })

  it("gives the facility's reason when the sign-in stopped working", () => {
    expect(
      connectionWords(
        "erroring",
        "Google",
        'provider answered 400, error code "invalid_grant"'
      ).text
    ).toBe(
      'Its sign-in stopped working: provider answered 400, error code "invalid_grant" · reconnect it'
    )
    expect(connectionWords("erroring", "Google").text).toBe(
      "Its sign-in stopped working · reconnect it"
    )
    expect(
      connectionWords(
        "erroring",
        "Google",
        "The provider couldn't renew this sign-in just now. It tries again on its own.\nprovider answered 502"
      ).text
    ).toBe(
      "The provider couldn't renew this sign-in just now. It tries again on its own."
    )
  })
})

describe("enumLabel", () => {
  const kind = {
    definition: {
      properties: {
        syncFrequency: {
          type: "enum",
          values: [{ value: "hourly", label: "Every hour" }, "daily"],
        },
      },
    },
  } as unknown as KindInfo
  it("reads the label an enum declares for a value", () => {
    expect(enumLabel(kind, "syncFrequency", "hourly")).toBe("Every hour")
    expect(enumLabel(kind, "syncFrequency", "daily")).toBe("daily")
    expect(enumLabel(kind, "syncFrequency", undefined)).toBeUndefined()
  })
})

describe("choiceSentence", () => {
  const toggles = [
    { name: "enabledCalendar", label: "Calendar" },
    { name: "enabledContacts", label: "Contacts" },
    { name: "enabledGmail", label: "Gmail" },
    { name: "enabledDrive", label: "Drive" },
  ]
  it("says what is on, then what is off", () => {
    expect(
      choiceSentence(
        record("a", { enabledCalendar: true, enabledContacts: true }),
        toggles
      )
    ).toBe("Calendar and Contacts. Gmail and Drive are off.")
    expect(
      choiceSentence(
        record("a", {
          enabledCalendar: true,
          enabledContacts: true,
          enabledGmail: true,
        }),
        toggles
      )
    ).toBe("Calendar, Contacts and Gmail. Drive is off.")
    expect(choiceSentence(record("a", {}), toggles)).toBe(
      "Nothing is turned on yet."
    )
  })
})

describe("tools", () => {
  function trigger(id: string, source: Record<string, unknown>) {
    return record(
      id,
      {
        source,
        callable: {
          ref: "substrate.reamde.dev/core/function/providers.substrate.reamde.dev/google/synccalendar",
        },
      },
      "substrate.reamde.dev/core/trigger"
    )
  }
  const TRIGGERS = [
    trigger("google-calendar-scheduled", {
      schedule: { recurrence: "FREQ=HOURLY" },
    }),
    trigger("google-calendar-on-request", {
      record: { kinds: ["x"], when: "record.properties.syncRequestedAt != ''" },
    }),
    trigger("google-calendar-on-connect", { record: { kinds: ["x"] } }),
  ]

  it("says how often a schedule runs", () => {
    expect(recurrenceWords("FREQ=HOURLY")).toBe("Every hour")
    expect(recurrenceWords("RRULE:FREQ=MINUTELY;INTERVAL=15")).toBe(
      "Every 15 minutes"
    )
    expect(recurrenceWords("nonsense")).toBe("On a schedule")
  })

  it("says when each trigger runs its tool", () => {
    expect(TRIGGERS.map(triggerCadence)).toEqual([
      "Every hour",
      "When you press Sync now",
      "When an account connects",
    ])
    expect(triggerCallable(TRIGGERS[0])).toBe(
      "providers.substrate.reamde.dev/google/synccalendar"
    )
  })

  it("says a sign-in that Sync now tries again runs when an account connects", () => {
    expect(
      triggerCadence(
        trigger("matter-pair-on-connect", {
          record: {
            kinds: ["x"],
            when: '"pairingCode" in record.properties || "syncRequestedAt" in record.properties',
          },
        })
      )
    ).toBe("When an account connects")
  })

  it("joins a provider's functions with the triggers that run them", () => {
    const [tool] = providerTools(
      ["providers.substrate.reamde.dev/google/synccalendar"],
      { "providers.substrate.reamde.dev/google/synccalendar": "Syncs." },
      TRIGGERS
    )
    expect(tool).toEqual({
      reference: "providers.substrate.reamde.dev/google/synccalendar",
      name: "Google Calendar sync",
      description: "Syncs.",
      cadences: [
        "Every hour",
        "When you press Sync now",
        "When an account connects",
      ],
      triggerIds: TRIGGERS.map((t) => t.id),
    })
  })

  it("reads a tool's last run and its parked deliveries off its triggers", () => {
    const status = (
      id: string,
      lastFire: string | undefined,
      parked: number
    ): TriggerStatus => ({
      id,
      kind: "schedule",
      callable: "",
      enabled: true,
      head: 0,
      parked,
      pending: 0,
      inFlight: 0,
      lastFire,
      health: "ok",
    })
    expect(
      toolActivity(
        ["a", "b"],
        [
          status("a", "2026-09-01T10:00:00Z", 0),
          status("b", "2026-09-02T10:00:00Z", 2),
          status("c", "2026-09-03T10:00:00Z", 5),
        ]
      )
    ).toEqual({ lastRun: "2026-09-02T10:00:00Z", parked: 2 })
  })

  it("reads the last run of a tool that a change starts, which has no fire", () => {
    const status = (
      id: string,
      seen: Partial<TriggerStatus>
    ): TriggerStatus => ({
      id,
      kind: "record",
      callable: "",
      enabled: true,
      head: 0,
      parked: 0,
      pending: 0,
      inFlight: 0,
      health: "ok",
      ...seen,
    })
    const ran = status("a", { lastOkAt: "2026-09-01T10:00:00Z" })
    // Its guard said no, so the tool did not run.
    const skipped = status("b", { lastDeliveredAt: "2026-09-02T10:00:00Z" })
    const fired = status("c", {
      kind: "schedule",
      lastFire: "2026-08-31T10:00:00Z",
      lastOkAt: "2026-08-31T10:00:04Z",
    })
    expect(toolActivity(["a", "b", "c"], [ran, skipped, fired]).lastRun).toBe(
      "2026-09-01T10:00:00Z"
    )
    expect(toolActivity(["c"], [fired]).lastRun).toBe("2026-08-31T10:00:04Z")
    expect(toolActivity(["b"], [skipped]).lastRun).toBeUndefined()
  })

  it("names the newest parked run's error across a tool's triggers", () => {
    const status = (
      id: string,
      parked: number,
      lastParkedError?: string,
      lastParkedAt?: string
    ): TriggerStatus => ({
      id,
      kind: "schedule",
      callable: "",
      enabled: true,
      head: 0,
      parked,
      pending: 0,
      inFlight: 0,
      lastParkedError,
      lastParkedAt,
      health: "ok",
    })
    expect(
      toolActivity(
        ["a", "b", "c"],
        [
          status("a", 1, "HTTP 500", "2026-09-01T10:00:00Z"),
          status("b", 92, "HTTP 401", "2026-09-02T10:00:00Z"),
          status("c", 0),
          status("d", 5, "not this tool's", "2026-09-03T10:00:00Z"),
        ]
      ).lastParked
    ).toEqual({ error: "HTTP 401", at: "2026-09-02T10:00:00Z" })
  })
})

describe("fillsIn", () => {
  it("names the kinds a provider kind's records are mapped onto", () => {
    const mapping = record(
      "providers.localhost/people/googlecontactperson",
      {
        from: {
          ref: "substrate.reamde.dev/core/kind/providers.substrate.reamde.dev/google/contact",
        },
        to: {
          ref: "substrate.reamde.dev/core/kind/providers.localhost/people/person",
        },
      },
      "substrate.reamde.dev/core/recordmapping"
    )
    expect(
      fillsIn([mapping], "providers.substrate.reamde.dev/google/contact")
    ).toEqual(["providers.localhost/people/person"])
    expect(
      fillsIn([mapping], "providers.substrate.reamde.dev/google/drivefile")
    ).toEqual([])
  })
})

describe("removalLadder", () => {
  it("climbs the rungs the server enforces, from where the bundle stands", () => {
    expect(
      removalLadder({ installed: true, enabled: true, liveRecords: 3 })
    ).toEqual(["disable", "purge", "uninstall"])
    expect(
      removalLadder({ installed: true, enabled: false, liveRecords: 0 })
    ).toEqual(["uninstall"])
    // A quarantined bundle has no registration to remove, only data.
    expect(
      removalLadder({ installed: false, enabled: false, liveRecords: 2 })
    ).toEqual(["purge"])
  })
})

describe("words and ids", () => {
  it("splits a bundle id into its route params", () => {
    expect(bundleParams("providers.substrate.reamde.dev/google")).toEqual({
      authority: "providers.substrate.reamde.dev",
      pkg: "google",
    })
  })
  it("keeps a description's first sentence", () => {
    expect(firstSentence("Keeps a copy. Read-only.")).toBe("Keeps a copy.")
    expect(firstSentence("No stop")).toBe("No stop")
  })
  it("joins a list the way a sentence does", () => {
    expect(andList(["a"])).toBe("a")
    expect(andList(["a", "b", "c"])).toBe("a, b and c")
  })
})

describe("what a provider did", () => {
  const G = "providers.substrate.reamde.dev/google"
  const KIND = "substrate.reamde.dev/core/kind"
  const FN = "substrate.reamde.dev/core/function"
  const fn = (name: string, writes: string[]) =>
    record(
      `${G}/${name}`,
      { permissions: { writes: writes.map((k) => ({ ref: `${KIND}/${k}` })) } },
      FN
    )
  const trigger = (id: string, fnName: string) =>
    record(
      id,
      { callable: { ref: `${FN}/${G}/${fnName}` } },
      "substrate.reamde.dev/core/trigger"
    )
  const run = (trigger: string, status: string, finishedAt: string) =>
    record(
      `run-${trigger}-${finishedAt}`,
      {
        trigger: { ref: `substrate.reamde.dev/core/trigger/${trigger}` },
        status,
        finishedAt,
      },
      "substrate.reamde.dev/core/triggerrun"
    )

  it("links the actor records of the package and its functions", () => {
    expect(
      providerActors(G, [
        `${G}/synccontacts`,
        "providers.substrate.reamde.dev/github/sync",
        `${G}/syncgmail`,
      ])
    ).toEqual([
      "act-fn-google-synccontacts",
      "act-fn-google-syncgmail",
      "act-pkg-google",
    ])
  })

  it("dates a kind's last sync by the newest finished run of a function that writes it", () => {
    const functions = [
      fn("synccontacts", [`${G}/contact`, `${G}/emailaddress`]),
      fn("syncgmail", [`${G}/gmailthread`, `${G}/emailaddress`]),
    ]
    const triggers = [
      trigger("contacts-hourly", "synccontacts"),
      trigger("gmail-hourly", "syncgmail"),
    ]
    const runs = [
      run("contacts-hourly", "ok", "2026-09-25T09:00:00Z"),
      run("contacts-hourly", "parked", "2026-09-25T11:00:00Z"),
      run("gmail-hourly", "ok", "2026-09-25T10:00:00Z"),
      run("gmail-hourly", "skipped", "2026-09-25T12:00:00Z"),
    ]
    expect(lastSyncOf(`${G}/contact`, G, functions, triggers, runs)).toBe(
      "2026-09-25T09:00:00Z"
    )
    expect(lastSyncOf(`${G}/emailaddress`, G, functions, triggers, runs)).toBe(
      "2026-09-25T10:00:00Z"
    )
    expect(
      lastSyncOf(`${G}/account`, G, functions, triggers, runs)
    ).toBeUndefined()
  })
})

describe("approvedWords", () => {
  it("says what the approval starts", () => {
    expect(approvedWords()).toBe("is approved.")
    expect(
      approvedWords({ paused: true, lastSyncedAt: "2026-10-19T10:00:00Z" })
    ).toBe(
      "is approved. Its sync is paused, so nothing runs until you resume it."
    )
    expect(approvedWords({ paused: false })).toBe(
      "is approved and its first sync is starting."
    )
    expect(
      approvedWords({ paused: false, lastSyncedAt: "2026-10-19T10:00:00Z" })
    ).toBe("is approved and a sync is starting.")
  })
})

describe("permissionState", () => {
  const feature = {
    toggle: "enabledGmailWrite",
    scopes: ["gmail.modify", "userinfo.email"],
  }
  const account = (
    properties: Record<string, unknown>,
    grantedScopes: string[],
    tokenStatus = "connected"
  ) => ({ record: { properties }, grantedScopes, tokenStatus })

  it("is off until the owner turns it on", () => {
    expect(
      permissionState(account({}, ["gmail.readonly"]), feature, true)
    ).toBe("off")
  })

  it("needs approval while the grant lacks one of its scopes", () => {
    expect(
      permissionState(
        account({ enabledGmailWrite: true }, ["userinfo.email"]),
        feature,
        true
      )
    ).toBe("approve")
  })

  it("is allowed once the grant carries every scope", () => {
    expect(
      permissionState(
        account({ enabledGmailWrite: true }, [
          "gmail.modify",
          "userinfo.email",
        ]),
        feature,
        true
      )
    ).toBe("allowed")
  })

  it("waits on the account's own connect before anything else", () => {
    expect(
      permissionState(
        account({ enabledGmailWrite: true }, [], "erroring"),
        feature,
        true
      )
    ).toBe("unconnected")
    expect(permissionState(account({}, [], "pending"), feature, true)).toBe(
      "off"
    )
  })
})
