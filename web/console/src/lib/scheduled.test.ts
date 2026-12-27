import { afterEach, describe, expect, it, vi } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import { SCHEDULED_ACTION_KIND } from "@/lib/core-kinds"
import {
  endWords,
  filterScheduled,
  filtersOn,
  gatedRequest,
  groupScheduled,
  hasTrouble,
  originWords,
  outcomeWords,
  ranLast,
  repeatWords,
  resumeWords,
  scheduledAction,
  scheduledStatus,
  sortScheduled,
  whenWords,
  type ScheduledAction,
  type ScheduledView,
} from "./scheduled"

// The suite's zone is Athens, two hours ahead of UTC in winter: a Wednesday
// noon there.
const NOW = Date.parse("2026-12-23T10:00:00Z")
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString()
const HOUR = 60
const DAY = 24 * HOUR

const MOSS = "substrate.reamde.dev/assistant/moss"
const TASK = "samples.substrate.reamde.dev/tasks/task"

function record(
  properties: Record<string, unknown>,
  more: Partial<SubstrateRecord> = {}
): SubstrateRecord {
  return {
    id: "s1",
    kind: SCHEDULED_ACTION_KIND,
    version: 4,
    createdAt: ago(3 * DAY),
    updatedAt: ago(HOUR),
    labels: {},
    properties,
    ...more,
  }
}

const asks = (prompt: string) => ({ followup: { agent: MOSS, prompt } })

function action(over: Partial<ScheduledAction> = {}): ScheduledAction {
  return {
    ...scheduledAction(
      record({
        label: "Say what is due",
        state: "scheduled",
        enabled: true,
        runAt: "2026-12-24T07:00:00Z",
        action: asks("What is due?"),
        createdByAgent: { ref: `substrate.reamde.dev/core/agent/${MOSS}` },
      })
    ),
    ...over,
  }
}

const daily = { rrule: "FREQ=DAILY", timezone: "Europe/Athens" }

afterEach(() => {
  vi.unstubAllEnvs()
})

describe("reading a schedule", () => {
  it("reads the request it puts to an agent", () => {
    const read = scheduledAction(
      record({
        label: " Say what is due ",
        state: "scheduled",
        enabled: true,
        runAt: "2026-12-24T07:00:00Z",
        recurrence: {
          rrule: "FREQ=DAILY",
          timezone: "Europe/Athens",
          until: "2027-01-31T00:00:00Z",
          maxRuns: 20,
        },
        createdByAgent: { ref: `substrate.reamde.dev/core/agent/${MOSS}` },
        originThread: { ref: "substrate.reamde.dev/llm/thread/chat1" },
        lastThread: { ref: "substrate.reamde.dev/llm/thread/run1" },
        subject: { ref: `${TASK}/milk` },
        stopWhen: { subjectClosed: true },
        notifyPolicy: "always",
        runs: 3,
        lastRunAt: ago(HOUR),
        lastOutcome: "done",
        action: asks("What is due?"),
      })
    )
    expect(read).toEqual({
      id: "s1",
      version: 4,
      title: "Say what is due",
      state: "scheduled",
      paused: false,
      runAt: "2026-12-24T07:00:00Z",
      recurrence: {
        rrule: "FREQ=DAILY",
        timezone: "Europe/Athens",
        until: "2027-01-31T00:00:00Z",
        maxRuns: 20,
      },
      skipsMissed: false,
      agent: MOSS,
      chat: "chat1",
      subject: `${TASK}/milk`,
      stopsWithSubject: true,
      notify: "always",
      work: { type: "ask", agent: MOSS, prompt: "What is due?" },
      runs: 3,
      lastRunAt: ago(HOUR),
      lastOutcome: "done",
      lastError: "",
      lastChat: "run1",
      createdAt: ago(3 * DAY),
      updatedAt: ago(HOUR),
    })
  })

  it("reads the record it changes, and what it writes there", () => {
    const patch = {
      target: `${TASK}/milk`,
      op: "patch",
      diff: { properties: { status: "done" } },
    }
    expect(scheduledAction(record({ action: { patch } })).work).toEqual({
      type: "change",
      target: `${TASK}/milk`,
      removes: false,
      properties: { status: "done" },
    })
    expect(
      scheduledAction(
        record({ action: { patch: { target: `${TASK}/milk`, op: "delete" } } })
      ).work
    ).toEqual({
      type: "change",
      target: `${TASK}/milk`,
      removes: true,
      properties: {},
    })
  })

  it("titles one without a label from what it does", () => {
    const title = (work: unknown) =>
      scheduledAction(record({ action: work })).title
    expect(title(asks("Water the plants.\nThen say so."))).toBe(
      "Water the plants."
    )
    const long = title(asks("a".repeat(90)))
    expect(long).toBe("a".repeat(79) + "…")
    expect(title({ patch: { target: `${TASK}/milk` } })).toBe("Change a record")
    expect(title({ patch: { target: `${TASK}/milk`, op: "delete" } })).toBe(
      "Delete a record"
    )
    expect(title(undefined)).toBe("Scheduled work")
  })

  it("reads the end a rule names itself, whichever comes first", () => {
    const end = (recurrence: Record<string, unknown>) => {
      const read = scheduledAction(record({ recurrence })).recurrence
      return [read?.maxRuns, read?.until]
    }
    const rrule = "FREQ=DAILY"
    expect(end({ rrule })).toEqual([undefined, undefined])
    expect(end({ rrule: `${rrule};COUNT=3` })).toEqual([3, undefined])
    expect(end({ rrule: `${rrule};COUNT=3`, maxRuns: 20 })[0]).toBe(3)
    expect(end({ rrule: `${rrule};COUNT=20`, maxRuns: 3 })[0]).toBe(3)
    expect(end({ rrule: `${rrule};COUNT=0`, maxRuns: 20 })[0]).toBe(20)
    for (const once of [{ rrule: `${rrule};COUNT=1` }, { rrule, maxRuns: 1 }])
      expect(
        scheduledAction(record({ recurrence: once })).recurrence
      ).toBeUndefined()
    const january = "2027-01-31T10:30:00Z"
    const july = "2027-07-31T10:30:00Z"
    expect(end({ rrule, until: july })[1]).toBe(july)
    for (const written of ["20270131T103000Z", "20270131T103000"])
      expect(end({ rrule: `${rrule};UNTIL=${written}`, until: july })[1]).toBe(
        january
      )
    expect(
      end({ rrule: `${rrule};UNTIL=20270731T103000Z`, until: january })[1]
    ).toBe(january)
    expect(end({ rrule: `${rrule};UNTIL=20270131` })[1]).toBe(
      "2027-01-31T00:00:00Z"
    )
  })

  it("is paused only while something is still to come", () => {
    const paused = (properties: Record<string, unknown>) =>
      scheduledAction(record(properties)).paused
    expect(paused({ state: "scheduled", enabled: false })).toBe(true)
    expect(paused({ state: "scheduled" })).toBe(false)
    expect(paused({ state: "running", enabled: false })).toBe(true)
    expect(paused({ state: "done", enabled: false })).toBe(false)
  })

  it("reads a rule without a zone in UTC, and an unknown policy as the default", () => {
    const read = scheduledAction(
      record({ recurrence: { rrule: "FREQ=DAILY" }, notifyPolicy: "loudly" })
    )
    expect(read.recurrence?.timezone).toBe("UTC")
    expect(read.notify).toBe("onfailure")
  })

  it("reads the chat of its last run only where that run had one", () => {
    const chat = (lastOutcome: string) =>
      scheduledAction(
        record({
          lastOutcome,
          lastThread: { ref: "substrate.reamde.dev/llm/thread/run1" },
        })
      ).lastChat
    expect(chat("done")).toBe("run1")
    expect(chat("followup_overbudget")).toBe("run1")
    // What stands there is an earlier run's.
    expect(chat("missedSkipped")).toBeUndefined()
    expect(chat("followupFailed")).toBeUndefined()
    expect(chat("notdone")).toBeUndefined()
    expect(chat("done_later")).toBeUndefined()
  })

  it("reads whether a run that is late is left out", () => {
    const skips = (missed: string) =>
      scheduledAction(record({ recurrence: { rrule: "FREQ=DAILY", missed } }))
        .skipsMissed
    expect(skips("skip")).toBe(true)
    expect(skips("latest")).toBe(false)
  })
})

describe("how often, in words", () => {
  // A Thursday, 09:00 in Athens.
  const RUN = "2026-12-24T07:00:00Z"
  const words = (rrule: string, timezone = "Europe/Athens") =>
    repeatWords({ rrule, timezone }, RUN)

  it.each([
    ["FREQ=MINUTELY;INTERVAL=30", "Every 30 minutes"],
    ["FREQ=HOURLY", "Every hour"],
    ["FREQ=HOURLY;INTERVAL=4", "Every 4 hours"],
    ["FREQ=HOURLY;BYMINUTE=40", "Every hour"],
    ["FREQ=HOURLY;BYMINUTE=9,24,39,54", "Every 15 minutes"],
    [
      "FREQ=DAILY;BYHOUR=5,7,9,11,13,15,17;BYMINUTE=20;BYSECOND=0",
      "7 times a day",
    ],
    ["FREQ=DAILY", "Every day at 09:00"],
    ["RRULE:FREQ=DAILY;INTERVAL=2", "Every 2 days at 09:00"],
    ["FREQ=DAILY;BYHOUR=18,8;BYMINUTE=30", "Every day at 08:30 and 18:30"],
    ["FREQ=DAILY;BYHOUR=7;WKST=MO", "Every day at 07:00"],
    ["FREQ=DAILY;BYDAY=FR,MO", "Every Monday and Friday at 09:00"],
    ["FREQ=WEEKLY", "Every Thursday at 09:00"],
    [
      "freq=weekly;byday=mo,tu,we,th,fr;byhour=9;byminute=0",
      "Every weekday at 09:00",
    ],
    ["FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR,SA,SU", "Every day at 09:00"],
    ["FREQ=WEEKLY;INTERVAL=2;BYDAY=MO", "Every 2 weeks on Monday at 09:00"],
    [
      "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,TU,WE,TH,FR",
      "Every 2 weeks on weekdays at 09:00",
    ],
    ["FREQ=DAILY;BYSECOND=0", "Every day at 09:00"],
    ["FREQ=MONTHLY", "Every month on the 24th at 09:00"],
    [
      "FREQ=MONTHLY;BYMONTHDAY=1,22",
      "Every month on the 1st and 22nd at 09:00",
    ],
    ["FREQ=MONTHLY;BYMONTHDAY=13", "Every month on the 13th at 09:00"],
    ["FREQ=MONTHLY;BYMONTHDAY=-1", "Every month on the last day at 09:00"],
    ["FREQ=MONTHLY;BYDAY=1MO", "Every month on the first Monday at 09:00"],
    ["FREQ=MONTHLY;BYDAY=-1FR", "Every month on the last Friday at 09:00"],
    // Where it ends is said beside how often it runs.
    ["FREQ=DAILY;COUNT=3", "Every day at 09:00"],
    ["FREQ=DAILY;UNTIL=20270131T100000Z", "Every day at 09:00"],
    ["FREQ=YEARLY", "Every year on December 24 at 09:00"],
    [
      "FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=12;BYHOUR=7;BYMINUTE=0",
      "Every year on March 12 at 07:00",
    ],
  ])("says %s", (rrule, said) => {
    expect(words(rrule)).toBe(said)
  })

  it.each([
    "nonsense",
    "FREQ=SECONDLY",
    "FREQ=DAILY;INTERVAL=0",
    "FREQ=DAILY;BYMONTH=12",
    "FREQ=DAILY;BYMINUTE=15",
    "FREQ=DAILY;BYHOUR=9;BYMINUTE=0,30",
    "FREQ=DAILY;BYHOUR=noon",
    "FREQ=DAILY;INTERVAL=2;BYDAY=MO",
    "FREQ=HOURLY;BYHOUR=9,10",
    "FREQ=HOURLY;BYMINUTE=0,10",
    "FREQ=HOURLY;INTERVAL=2;BYMINUTE=40",
    "FREQ=MINUTELY;BYSECOND=0,30",
    "FREQ=DAILY;BYSECOND=0,30",
    "FREQ=WEEKLY;BYDAY=1MO",
    "FREQ=WEEKLY;BYDAY=MO,1WE",
    "FREQ=WEEKLY;BYMONTHDAY=3",
    "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,TU,WE,TH,FR,SA,SU",
    "FREQ=MONTHLY;BYDAY=MO",
    "FREQ=MONTHLY;BYDAY=MO;BYSETPOS=2",
    "FREQ=MONTHLY;BYDAY=1MO,3MO",
    "FREQ=MONTHLY;BYDAY=1MO;BYMONTHDAY=3",
    "FREQ=MONTHLY;BYMONTH=3",
    "FREQ=MONTHLY;BYMONTHDAY=1,-1",
    "FREQ=YEARLY;BYMONTH=3,6",
    "FREQ=YEARLY;BYMONTHDAY=1",
    "FREQ=YEARLY;BYDAY=1MO",
    "FREQ=YEARLY;BYMONTH=13",
  ])("does not guess at %s", (rrule) => {
    expect(words(rrule)).toBe("Repeats")
  })

  it("reads the minute a rule leaves out off the next run", () => {
    expect(
      repeatWords(
        { rrule: "FREQ=DAILY;BYHOUR=9,17", timezone: "Europe/Athens" },
        "2026-12-24T07:45:00Z"
      )
    ).toBe("Every day at 09:45 and 17:45")
  })

  it("names a zone only where its clock is not the reader’s", () => {
    expect(words("FREQ=DAILY", "Europe/Helsinki")).toBe("Every day at 09:00")
    expect(words("FREQ=DAILY", "UTC")).toBe("Every day at 07:00 (UTC)")
    expect(words("FREQ=DAILY", "America/New_York")).toBe(
      "Every day at 02:00 (New York time)"
    )
    expect(words("FREQ=DAILY", "Mars/Utopia")).toBe("Repeats")
    // The hour it names is not the reader's.
    expect(words("FREQ=DAILY;BYHOUR=9;BYMINUTE=0", "Mars/Utopia")).toBe(
      "Repeats"
    )
    // It is Friday there already.
    expect(
      repeatWords(
        { rrule: "FREQ=WEEKLY", timezone: "Pacific/Auckland" },
        "2026-12-24T12:00:00Z"
      )
    ).toBe("Every Friday at 01:00 (Auckland time)")
  })

  it("names a zone whose clock is the reader’s, a day ahead", () => {
    vi.stubEnv("TZ", "Pacific/Honolulu")
    expect(
      repeatWords(
        { rrule: "FREQ=WEEKLY", timezone: "Pacific/Kiritimati" },
        "2026-12-24T19:00:00Z"
      )
    ).toBe("Every Friday at 09:00 (Kiritimati time)")
  })
})

describe("when it runs", () => {
  const when = (over: Partial<ScheduledAction>) => whenWords(action(over), NOW)

  it("says when one that runs once is due", () => {
    expect(when({ runAt: "2026-12-23T10:12:30Z" })).toBe("Once, in 12m")
    expect(when({ runAt: "2026-12-23T16:00:00Z" })).toBe("Once, today at 18:00")
    expect(when({})).toBe("Once, tomorrow at 09:00")
    expect(when({ runAt: "2026-12-26T12:30:00Z" })).toBe(
      "Once, on Saturday at 14:30"
    )
    expect(when({ runAt: "2027-01-04T07:00:00Z" })).toBe(
      "Once, on January 4 at 09:00"
    )
    expect(when({ runAt: ago(1) })).toBe("Once, due now")
    expect(when({ runAt: "soon" })).toBe("Once")
  })

  it("does not repeat the clock its rhythm ends with", () => {
    expect(when({ recurrence: daily })).toBe(
      "Every day at 09:00, next tomorrow"
    )
    expect(when({ recurrence: { rrule: "FREQ=DAILY", timezone: "UTC" } })).toBe(
      "Every day at 07:00 (UTC), next tomorrow at 09:00"
    )
    expect(
      when({ recurrence: { rrule: "FREQ=DAILY;BYMONTH=12", timezone: "UTC" } })
    ).toBe("Repeats, next tomorrow at 09:00")
  })

  it("names no next run for one that runs, is paused or is overdue", () => {
    expect(when({ recurrence: daily, state: "running" })).toBe(
      "Every day at 09:00"
    )
    expect(when({ recurrence: daily, state: "running", paused: true })).toBe(
      "Every day at 09:00, paused after this run"
    )
    expect(when({ state: "running", paused: true })).toBe("Once")
    expect(when({ recurrence: daily, paused: true })).toBe("Every day at 09:00")
    expect(when({ recurrence: daily, runAt: ago(5 * HOUR) })).toBe(
      "Every day at 07:00, due now"
    )
    expect(when({ paused: true })).toBe("Once, tomorrow at 09:00")
    expect(when({ paused: true, runAt: ago(DAY) })).toBe("Once, was due 1d ago")
  })

  it("says what resuming an overdue one does", () => {
    const resume = (over: Partial<ScheduledAction>) =>
      resumeWords(action(over), NOW)
    const late = { recurrence: daily, paused: true, runAt: ago(5 * HOUR) }
    expect(resume(late)).toBe(
      "Its time has passed, so it runs as soon as you resume it."
    )
    expect(resume({ ...late, skipsMissed: true })).toBe(
      "Its time has passed, so resuming it may run it at once."
    )
    // The clock shows the same instant the run is due at.
    expect(resume({ ...late, runAt: ago(0) })).toBeDefined()
    expect(resume({ ...late, runAt: ago(-1) })).toBeUndefined()
    expect(resume({ ...late, paused: false })).toBeUndefined()
  })

  it("says when an ended one last did something", () => {
    const ended = {
      runAt: "2026-12-21T07:00:00Z",
      lastRunAt: ago(2 * DAY),
      updatedAt: ago(HOUR),
    }
    expect(when({ ...ended, state: "done" })).toBe("Once, 2d ago")
    expect(when({ ...ended, state: "done", recurrence: daily })).toBe(
      "Every day at 09:00, ended 2d ago"
    )
    // One stopped by hand ended then, whenever it last ran.
    expect(when({ ...ended, state: "canceled", recurrence: daily })).toBe(
      "Every day at 09:00, ended 1h ago"
    )
    expect(
      when({ ...ended, state: "failed", lastOutcome: "interrupted" })
    ).toBe("Once, 1h ago")
    expect(when({ ...ended, state: "skipped", lastRunAt: undefined })).toBe(
      "Once, 1h ago"
    )
    // The page's clock moves by the half minute, so it can be behind.
    expect(when({ ...ended, state: "canceled", updatedAt: ago(-0.5) })).toBe(
      "Once, just now"
    )
  })

  it("says what ends it by itself", () => {
    const ends = (over: Partial<ScheduledAction>) => endWords(action(over), NOW)
    expect(ends({})).toEqual([])
    expect(ends({ recurrence: { ...daily, maxRuns: 20 } })).toEqual([
      "After 20 runs",
    ])
    expect(
      ends({
        recurrence: { ...daily, maxRuns: 2, until: "2027-01-31T10:00:00Z" },
        runs: 1,
        stopsWithSubject: true,
      })
    ).toEqual([
      "After 2 runs, 1 so far",
      "After Jan 31 2027, 12:00",
      "When its record is closed",
    ])
  })
})

describe("how it goes", () => {
  const outcome = (lastOutcome: string, over: Partial<ScheduledAction> = {}) =>
    action({ lastOutcome, ...over })

  it("has nothing to add to a run that did its work", () => {
    for (const plain of [outcome(""), outcome("done")]) {
      expect(outcomeWords(plain)).toBe("")
      expect(hasTrouble(plain)).toBe(false)
      expect(scheduledStatus(plain)).toBeUndefined()
    }
  })

  it.each([
    ["followup_overbudget", "The agent reached its limit before it was done"],
    ["followup_error", "The agent’s run failed"],
    ["policyRefused", "Refused by one of your rules"],
    ["interrupted", "Cut short, most likely by a server restart"],
  ])("tells a failure from %s", (code, words) => {
    const failed = outcome(code)
    expect(outcomeWords(failed)).toBe(words)
    expect(hasTrouble(failed)).toBe(true)
    expect(scheduledStatus(failed)).toEqual({
      label: "Last run failed",
      tone: "bad",
    })
  })

  it("does not call a skipped run a failure", () => {
    const skipped = outcome("preconditionUnmet", {
      lastError: "status is done",
    })
    expect(outcomeWords(skipped)).toBe(
      "Skipped, because its condition wasn’t met"
    )
    expect(hasTrouble(skipped)).toBe(false)
    expect(scheduledStatus(skipped)).toBeUndefined()
  })

  it("says that a run cut short is made again, which is no failure", () => {
    const cut = "Cut short, most likely by a server restart"
    const again = outcome("rerun")
    expect(outcomeWords(again)).toBe(`${cut}, so it runs again`)
    expect(hasTrouble(again)).toBe(false)
    expect(scheduledStatus(again)).toBeUndefined()
    expect(outcomeWords({ ...again, state: "running" })).toBe(
      `${cut}, so it runs again`
    )
    // Held or stopped, it does not.
    expect(outcomeWords({ ...again, paused: true })).toBe(cut)
    expect(outcomeWords({ ...again, state: "canceled" })).toBe(cut)
  })

  it("does not call it a run where it was only looked at", () => {
    for (const code of ["missedSkipped", "targetGone", "permissionHeld"])
      expect(ranLast(outcome(code))).toBe(false)
    for (const code of ["done", "gated:cr1", "followup_error", "patchFailed"])
      expect(ranLast(outcome(code))).toBe(true)
  })

  it("calls one that ended as failed a failure, whatever it left", () => {
    expect(hasTrouble(action({ state: "failed" }))).toBe(true)
  })

  it("reads an outcome it does not know by the error it left", () => {
    expect(hasTrouble(outcome("newWord"))).toBe(false)
    expect(outcomeWords(outcome("newWord"))).toBe("")
    const failed = outcome("newWord", { lastError: "no such thing" })
    expect(hasTrouble(failed)).toBe(true)
    expect(outcomeWords(failed)).toBe("The last run failed")
  })

  it("points at the request a rule made of its change", () => {
    const gated = outcome("gated:cr1")
    expect(gatedRequest(gated)).toBe("cr1")
    expect(outcomeWords(gated)).toBe("Suggested a change for you to decide")
    expect(hasTrouble(gated)).toBe(false)
    expect(gatedRequest(outcome("done"))).toBeUndefined()
    expect(gatedRequest(outcome("gated:"))).toBeUndefined()
  })

  it("marks what sets a schedule apart", () => {
    const label = (over: Partial<ScheduledAction>) =>
      scheduledStatus(action(over))
    expect(label({ state: "running" })).toEqual({
      label: "Running",
      tone: "accent",
    })
    expect(label({ paused: true })).toEqual({
      label: "Paused",
      tone: "neutral",
    })
    expect(label({ paused: true, lastOutcome: "permissionHeld" })).toEqual({
      label: "Paused",
      tone: "warn",
    })
    expect(label({ state: "done" })).toEqual({ label: "Done", tone: "ok" })
    expect(label({ state: "done", lastOutcome: "followup_error" })).toEqual({
      label: "Last run failed",
      tone: "bad",
    })
    expect(label({ state: "failed" })).toEqual({ label: "Failed", tone: "bad" })
    expect(label({ state: "canceled" })).toEqual({
      label: "Stopped",
      tone: "neutral",
    })
    expect(label({ state: "skipped", lastOutcome: "missedSkipped" })).toEqual({
      label: "Skipped",
      tone: "neutral",
    })
    expect(label({ state: "skipped", lastOutcome: "subjectClosed" })).toEqual({
      label: "Ended",
      tone: "neutral",
    })
  })
})

describe("the list", () => {
  const view: ScheduledView = {
    show: "all",
    from: "any",
    repeats: "any",
    agent: "",
    package: "",
    trouble: false,
    q: "",
    group: "none",
    sort: "next",
  }
  const GARDENER = "samples.substrate.reamde.dev/garden/gardener"
  const later = action({
    id: "later",
    title: "Later",
    runAt: "2026-12-30T07:00:00Z",
    lastRunAt: ago(HOUR),
    createdAt: ago(5 * DAY),
    chat: "chat1",
  })
  const soon = action({
    id: "soon",
    title: "Åsa’s birthday",
    agent: GARDENER,
    recurrence: daily,
    lastRunAt: ago(DAY),
    lastOutcome: "followup_error",
    createdAt: ago(9 * DAY),
    chat: "chat2",
  })
  const paused = action({
    id: "paused",
    title: "Paused",
    paused: true,
    runAt: ago(DAY),
    createdAt: ago(1),
    chat: "chat1",
  })
  const running = action({
    id: "running",
    title: "Running",
    state: "running",
    runAt: ago(1),
  })
  const stopped = action({
    id: "stopped",
    title: "Stopped",
    state: "canceled",
    updatedAt: ago(5),
  })
  const done = action({
    id: "done",
    title: "Done",
    state: "done",
    updatedAt: ago(2 * DAY),
  })
  const all = [done, stopped, paused, later, soon, running]
  const pausedMeanwhile = { ...running, id: "pausedMeanwhile", paused: true }
  const ids = (actions: ScheduledAction[]) => actions.map((a) => a.id)
  const chats: Record<string, string> = { chat1: "Winter trip" }
  const found = (over: Partial<ScheduledView>) =>
    ids(
      filterScheduled(
        all,
        { ...view, ...over },
        (a) => chats[a.chat ?? ""] ?? ""
      )
    ).sort()

  it("puts what comes next first, and what ended last", () => {
    expect(ids(sortScheduled(all, "next"))).toEqual([
      "running",
      "soon",
      "later",
      "paused",
      "stopped",
      "done",
    ])
    // One keeps its place for as long as it runs.
    expect(ids(sortScheduled([soon, paused, pausedMeanwhile], "next"))).toEqual(
      ["pausedMeanwhile", "soon", "paused"]
    )
  })

  it("sorts by the last run, the newest and the name", () => {
    expect(ids(sortScheduled([soon, paused, later], "last"))).toEqual([
      "later",
      "soon",
      "paused",
    ])
    expect(ids(sortScheduled([later, soon, paused], "newest"))).toEqual([
      "paused",
      "later",
      "soon",
    ])
    expect(ids(sortScheduled([paused, later, soon], "name"))).toEqual([
      "soon",
      "later",
      "paused",
    ])
  })

  it("keeps one order for equals, and leaves the list it was given alone", () => {
    const twin = [action({ id: "b" }), action({ id: "a" })]
    expect(ids(sortScheduled(twin, "next"))).toEqual(["a", "b"])
    expect(ids(twin)).toEqual(["b", "a"])
  })

  it("narrows by state, rhythm, agent and trouble", () => {
    expect(found({ show: "active" })).toEqual([
      "later",
      "paused",
      "running",
      "soon",
    ])
    expect(found({ show: "ended" })).toEqual(["done", "stopped"])
    expect(found({ repeats: "repeating" })).toEqual(["soon"])
    expect(found({ repeats: "once", show: "active" })).toEqual([
      "later",
      "paused",
      "running",
    ])
    expect(found({ agent: GARDENER })).toEqual(["soon"])
    expect(found({ trouble: true })).toEqual(["soon"])
  })

  it("holds nothing of an agent’s where a package’s are asked for", () => {
    expect(found({ from: "agents" })).toHaveLength(all.length)
    expect(found({ from: "packages" })).toEqual([])
    expect(found({ package: "samples.substrate.reamde.dev/garden" })).toEqual(
      []
    )
  })

  it("finds words in the title, the request, the agent and the chat", () => {
    expect(found({ q: "birthday" })).toEqual(["soon"])
    expect(found({ q: "GARDENER åsa" })).toEqual(["soon"])
    expect(found({ q: "winter" })).toEqual(["later", "paused"])
    expect(found({ q: "winter paused" })).toEqual(["paused"])
    expect(found({ q: "what is due", show: "ended" })).toEqual([
      "done",
      "stopped",
    ])
    expect(found({ q: "nothing like it" })).toEqual([])
  })

  it("counts the filters, not the words or the state", () => {
    expect(filtersOn({ ...view, q: "x", show: "ended" })).toBe(0)
    expect(
      filtersOn({ ...view, repeats: "once", agent: MOSS, trouble: true })
    ).toBe(3)
    expect(
      filtersOn({
        ...view,
        from: "packages",
        package: "samples.substrate.reamde.dev/garden",
      })
    ).toBe(2)
  })

  it("groups in the order of the first rows", () => {
    const groups = groupScheduled(
      sortScheduled(all, "next"),
      (a) => a.chat ?? ""
    )
    expect(groups.map((g) => [g.key, ids(g.held)])).toEqual([
      ["", ["running", "stopped", "done"]],
      ["chat2", ["soon"]],
      ["chat1", ["later", "paused"]],
    ])
    expect(groupScheduled(all, (a) => a.agent).map((g) => g.key)).toEqual([
      MOSS,
      GARDENER,
    ])
  })

  it("names the chat a schedule comes from", () => {
    const thread = (properties: Record<string, unknown>) =>
      originWords(record(properties, { id: "chat1" }))
    expect(thread({ subject: "Winter trip", mode: "chat" })).toBe("Winter trip")
    expect(thread({ mode: "chat" })).toBe("Untitled chat")
    expect(thread({ mode: "record" })).toBe("Automated run")
  })
})
