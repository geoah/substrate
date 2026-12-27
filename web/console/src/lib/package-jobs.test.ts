import { describe, expect, it } from "vitest"

import type { SubstrateRecord, TriggerStatus } from "@/lib/api/types"
import { TRIGGER_KIND } from "@/lib/core-kinds"
import {
  filterJobs,
  jobStatus,
  jobWhenWords,
  packageJobs,
  sortJobs,
} from "@/lib/package-jobs"
import type { ScheduledView } from "@/lib/scheduled"

// A Wednesday noon in Athens, the suite's zone.
const NOW = Date.parse("2026-12-23T10:00:00Z")
const PKG = "samples.substrate.reamde.dev/feeds"
const FETCH = `substrate.reamde.dev/core/function/${PKG}/fetch-news`
const EDITOR = `substrate.reamde.dev/core/agent/${PKG}/news-editor`

const trigger = (
  id: string,
  properties: Record<string, unknown> = {}
): SubstrateRecord => ({
  id,
  kind: TRIGGER_KIND,
  version: 1,
  labels: {},
  createdAt: "2026-12-01T06:20:00Z",
  updatedAt: "2026-12-01T06:20:00Z",
  properties: {
    enabled: true,
    callable: { ref: FETCH },
    source: { schedule: { recurrence: "FREQ=HOURLY", timezone: "UTC" } },
    ...properties,
  },
})
const status = (id: string, more: Partial<TriggerStatus> = {}) =>
  ({ id, health: "ok", inFlight: 0, ...more }) as TriggerStatus
const job = (
  properties: Record<string, unknown> = {},
  more: Partial<TriggerStatus> = {}
) => packageJobs([trigger("t", properties)], [status("t", more)])[0]

describe("the jobs of packages", () => {
  it("are the triggers on a schedule that run a tool or an agent", () => {
    const jobs = packageJobs(
      [
        trigger("tool", { label: "News" }),
        trigger("agent", { callable: { ref: EDITOR } }),
        trigger("record", { source: { record: { kinds: [] } } }),
        trigger("neither", { callable: { ref: "elsewhere/x/y/z" } }),
      ],
      []
    )
    expect(jobs.map((held) => [held.title, held.runs.type])).toEqual([
      ["News", "tool"],
      ["News editor", "agent"],
    ])
    expect(jobs.every((held) => held.package === PKG)).toBe(true)
  })

  it("take their runs and their trouble from the status", () => {
    const failing = job({}, { health: "error", lastParkedError: "no answer" })
    expect(failing.trouble).toBe("no answer")
    expect(jobStatus(failing)?.label).toBe("Failing")
    expect(job({}, { health: "error" }).trouble).toBe("Its last runs failed.")
    expect(jobStatus(job({}, { inFlight: 1 }))?.label).toBe("Running")
    expect(jobStatus(job({}, { held: "agent" }))?.label).toBe("Waiting")
    expect(jobStatus(job())).toBeUndefined()
    // One that is off runs next only once somebody switches it on.
    const off = job(
      { enabled: false },
      { health: "error", nextFire: "2026-12-23T11:00:00Z" }
    )
    expect(off.trouble).toBeUndefined()
    expect(off.nextRunAt).toBeUndefined()
    expect(jobStatus(off)?.label).toBe("Off")
  })

  it("say when they run", () => {
    expect(
      jobWhenWords(job({}, { nextFire: "2026-12-23T10:20:00Z" }), NOW)
    ).toBe("Every hour, next in 20m")
    expect(
      jobWhenWords(job({}, { nextFire: "2026-12-23T09:59:00Z" }), NOW)
    ).toBe("Every hour, due now")
    // An older server does not say when.
    expect(jobWhenWords(job(), NOW)).toBe("Every hour")
  })
})

describe("the list of jobs", () => {
  const view: ScheduledView = {
    show: "active",
    from: "any",
    repeats: "any",
    agent: "",
    package: "",
    trouble: false,
    q: "",
    group: "none",
    sort: "next",
  }
  const jobs = packageJobs(
    [
      trigger("off", { label: "A", enabled: false }),
      trigger("late", { label: "B" }),
      trigger("soon", { label: "C" }),
      trigger("unknown", { label: "D" }),
    ],
    [
      status("late", {
        nextFire: "2026-12-23T12:00:00Z",
        lastFire: "2026-12-23T09:00:00Z",
      }),
      status("soon", { nextFire: "2026-12-23T11:00:00Z", error: "broken" }),
    ]
  )
  const ids = (over: Partial<ScheduledView> = {}) =>
    filterJobs(jobs, { ...view, ...over }).map((held) => held.id)

  it("puts what runs next first and what is off last", () => {
    const order = (sort: ScheduledView["sort"]) =>
      sortJobs(jobs, sort).map((held) => held.id)
    expect(order("next")).toEqual(["soon", "late", "unknown", "off"])
    expect(order("last")[0]).toBe("late")
    expect(order("name")).toEqual(["off", "late", "soon", "unknown"])
  })

  it("holds none where what is asked for is an agent’s, ended or runs once", () => {
    expect(ids()).toHaveLength(4)
    expect(ids({ show: "all", repeats: "repeating" })).toHaveLength(4)
    expect(ids({ from: "agents" })).toEqual([])
    expect(ids({ agent: "a/b/c" })).toEqual([])
    expect(ids({ show: "ended" })).toEqual([])
    expect(ids({ repeats: "once" })).toEqual([])
  })

  it("narrows by package, trouble and words", () => {
    expect(ids({ package: PKG })).toHaveLength(4)
    expect(ids({ package: "samples.substrate.reamde.dev/garden" })).toEqual([])
    expect(ids({ trouble: true })).toEqual(["soon"])
    expect(ids({ q: "FEEDS" })).toHaveLength(4)
    expect(ids({ q: "no such words" })).toEqual([])
  })
})
