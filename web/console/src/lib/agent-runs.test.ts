import { describe, expect, it } from "vitest"

import {
  agentCapInForce,
  agentLimits,
  agentSpendCap,
  askedByAgent,
  capInputText,
  capWindowSpend,
  capWords,
  costWords,
  durationWords,
  failureGroups,
  heldBudget,
  isConversation,
  nextRunAhead,
  nextRunComing,
  pausedLimit,
  parseCapDollars,
  periodTotals,
  policySentence,
  reachedCap,
  repositorySpendCap,
  runOutlastsInvocation,
  runDurationMs,
  runStartWords,
  runStats,
  runUnpriced,
  tokenWords,
  unfinishedTone,
  unfinishedTurn,
} from "./agent-runs"
import type { SubstrateRecord } from "@/lib/api/types"

function rec(properties: Record<string, unknown>): SubstrateRecord {
  return {
    id: "x",
    kind: "",
    properties,
    labels: {},
    version: 1,
    createdAt: "",
    updatedAt: "",
  }
}

describe("agent runs", () => {
  it("sums what the runs spent and counts the ones that didn't finish", () => {
    expect(
      runStats([
        rec({ status: "ok", totalTokens: 1000, costUSD: 0.01 }),
        rec({ status: "error", totalTokens: 200 }),
        rec({ status: "overbudget", costUSD: 0.02 }),
        rec({ status: "running" }),
      ])
    ).toEqual({
      runs: 4,
      failed: 2,
      tokens: 1200,
      cost: 0.03,
      // The error run spent 200 tokens and recorded no cost.
      unpriced: 1,
    })
    // The loop writes 0 for a model its provider row has no price for.
    expect(runUnpriced(rec({ totalTokens: 50, costUSD: 0 }))).toBe(true)
    expect(runUnpriced(rec({ totalTokens: 0, costUSD: 0 }))).toBe(false)
    expect(runUnpriced(rec({ totalTokens: 50, costUSD: 0.001 }))).toBe(false)
  })

  it("says what started a run, and which ones are conversations", () => {
    expect(runStartWords(rec({ mode: "schedule" }))).toBe("On a schedule")
    expect(runStartWords(rec({}))).toBe("A run")
    expect(isConversation(rec({ mode: "chat" }))).toBe(true)
    expect(isConversation(rec({ mode: "judge" }))).toBe(false)
  })

  it("reads tokens and dollars the way a person does", () => {
    expect(tokenWords(840)).toBe("840")
    expect(tokenWords(12_345)).toBe("12.3k")
    expect(tokenWords(250_000)).toBe("250k")
    expect(tokenWords(1_200_000)).toBe("1.2M")
    expect(costWords(0)).toBe("US$0")
    expect(costWords(0.0004)).toBe("under US$0.001")
    expect(costWords(0.0213)).toBe("US$0.021")
    expect(costWords(3.456)).toBe("US$3.46")
  })

  it("says how long a run took, and nothing while it runs", () => {
    const start = "2026-09-29T10:00:00Z"
    expect(
      runDurationMs(
        rec({
          status: "ok",
          startedAt: start,
          finishedAt: "2026-09-29T10:00:04Z",
        })
      )
    ).toBe(4_000)
    expect(
      runDurationMs(
        rec({
          status: "running",
          startedAt: start,
          finishedAt: "2026-09-29T10:00:04Z",
        })
      )
    ).toBeUndefined()
    expect(
      runDurationMs(rec({ status: "ok", startedAt: start }))
    ).toBeUndefined()
    expect(durationWords(4_000)).toBe("4.0s")
    expect(durationWords(3 * 60_000)).toBe("3 min")
    expect(durationWords(90 * 60_000)).toBe("1.5 h")
    expect(durationWords(3 * 24 * 3_600_000)).toBe("3 days")
  })

  it("tells a span no one invocation can work from one it can", () => {
    const start = "2026-09-29T10:00:00Z"
    const settled = (end: string) =>
      rec({ status: "ok", startedAt: start, finishedAt: end })
    expect(runOutlastsInvocation(settled("2026-09-29T10:09:59Z"))).toBe(false)
    // An invocation's wall clock is capped at 600 seconds.
    expect(runOutlastsInvocation(settled("2026-09-29T11:00:00Z"))).toBe(true)
  })

  it("tells a run another agent asked for from one nobody asked for", () => {
    expect(askedByAgent(rec({ mode: "subagent" }))).toBe(true)
    expect(
      askedByAgent(
        rec({
          mode: "chat",
          parent: { ref: "substrate.reamde.dev/llm/thread/p" },
        })
      )
    ).toBe(true)
    expect(askedByAgent(rec({ mode: "chat" }))).toBe(false)
    expect(askedByAgent(rec({ mode: "judge" }))).toBe(false)
  })

  describe("period totals", () => {
    const now = Date.parse("2026-09-29T12:00:00Z")
    const at = (hours: number) =>
      new Date(now - hours * 3_600_000).toISOString()
    const threads = [
      rec({ status: "ok", startedAt: at(1), costUSD: 0.01, totalTokens: 100 }),
      rec({
        status: "error",
        startedAt: at(30),
        costUSD: 0.02,
        totalTokens: 200,
      }),
      rec({ status: "ok", startedAt: at(24 * 10), costUSD: 0.04 }),
      rec({ status: "ok", startedAt: at(24 * 40), costUSD: 1 }),
      rec({ mode: "subagent", status: "ok", startedAt: at(2), costUSD: 0.5 }),
    ]

    it("sums each period's runs by when they started, and keeps asked-for runs apart", () => {
      const [day, week, month] = periodTotals(threads, { now })
      expect(day.started).toMatchObject({ runs: 1, cost: 0.01, tokens: 100 })
      expect(week.started).toMatchObject({ runs: 2, failed: 1, tokens: 300 })
      expect(week.started.cost).toBeCloseTo(0.03)
      expect(month.started.runs).toBe(3)
      expect(month.started.cost).toBeCloseTo(0.07)
      // Never added to the runs it started: those already count it.
      expect(day.asked).toMatchObject({ runs: 1, cost: 0.5 })
      for (const p of [day, week, month]) {
        expect(p.started).toMatchObject({ complete: true, spendComplete: true })
      }
    })

    it("marks a period the read did not reach back through as incomplete", () => {
      // The read stopped at its bound; its oldest run is 30 hours old.
      const [day, week, month] = periodTotals(threads.slice(0, 2), {
        now,
        truncated: true,
      })
      expect(day.started.complete).toBe(true)
      expect(week.started).toMatchObject({
        complete: false,
        spendComplete: false,
      })
      expect(month.started.complete).toBe(false)
    })

    // A chat opened 40 days ago and continued an hour ago spent some of its
    // total today, and its thread cannot say how much.
    it("marks the spend of a period an older run went on into as a floor", () => {
      const continued = rec({
        mode: "chat",
        status: "ok",
        startedAt: at(24 * 40),
        finishedAt: at(1),
        costUSD: 2,
        totalTokens: 9_000,
      })
      const [day, week, month] = periodTotals([threads[0], continued], {
        now,
      })
      for (const p of [day, week, month]) {
        // Its runs are every run that started in the period...
        expect(p.started).toMatchObject({ runs: 1, complete: true })
        // ...but not all the period's spend.
        expect(p.started.spendComplete).toBe(false)
        expect(p.started.cost).toBeCloseTo(0.01)
      }
      // A run still going that started before the period is in it too: its
      // row moves on every turn.
      const [running] = periodTotals(
        [
          {
            ...rec({ status: "running", startedAt: at(30) }),
            updatedAt: at(0.1),
          },
        ],
        { now }
      )
      expect(running.started.spendComplete).toBe(false)
    })
  })

  it("says why a chat's last turn didn't finish, from its cause, and nothing for one that did", () => {
    const ended = (status: string, more: Record<string, unknown> = {}) =>
      rec({ status, provider: "anthropic", ...more })
    // The words are lib/turn-outcome.ts's; this reads the record into it.
    expect(
      unfinishedTurn(
        ended("error", {
          cause: "provider_rate_limited",
          retryAfter: 20,
          reason: "POST …: 429 Too Many Requests",
        }),
        "Moss"
      )
    ).toEqual({
      tone: "warn",
      title: "Anthropic is limiting requests.",
      detail: "Try again in 20 seconds.",
      action: { kind: "continue", label: "Try again" },
      said: "POST …: 429 Too Many Requests",
    })
    expect(
      unfinishedTurn(ended("stopped", { cause: "shutdown" }), "Moss")?.title
    ).toBe("The server restarted while Moss was working.")
    // A thread from before causes reads by its status and its reason.
    expect(
      unfinishedTurn(ended("stopped", { reason: "stopped by api" }), "Moss")
    ).toMatchObject({
      tone: "quiet",
      title: "Moss was stopped before it finished.",
      action: { kind: "continue", label: "Continue" },
    })
    expect(
      unfinishedTurn(
        ended("overbudget", { reason: "max tool calls reached (32)" }),
        "Moss"
      )?.detail
    ).toBe("It used all 32 of its tool calls.")
    expect(
      unfinishedTurn(ended("error", { reason: "llm: overloaded" }), "Moss")
    ).toEqual({
      tone: "bad",
      title: "Moss ran into a problem and didn’t finish.",
      action: { kind: "continue", label: "Try again" },
      said: "llm: overloaded",
    })
    // The list's pill goes by the status, whatever the cause.
    expect(
      unfinishedTone(ended("error", { cause: "provider_rate_limited" }))
    ).toBe("bad")
    expect(unfinishedTone(ended("stopped", { cause: "shutdown" }))).toBe("warn")
    expect(unfinishedTone(ended("stopped", { cause: "requested" }))).toBe(
      "quiet"
    )
    expect(
      unfinishedTone(
        ended("stopped", {
          reason: "stopped: the server shut down during the turn",
        })
      )
    ).toBe("warn")
    for (const status of ["ok", "running"]) {
      expect(unfinishedTurn(ended(status), "Moss")).toBeUndefined()
      expect(unfinishedTone(ended(status))).toBeUndefined()
    }
  })

  it("knows when a settled chat's work goes on in a run that has not started", () => {
    const settledAt = "2026-10-17T10:00:00Z"
    const settled = Date.parse(settledAt)
    const minute = 60_000
    const wrote = (
      content: string,
      createdAt = "2026-10-17T10:00:00.000001Z"
    ) => ({
      ...rec({ role: "system", content }),
      createdAt,
    })
    const went = wrote('{"event":"workContinued","reason":"turn_limit"}')
    const ran = (status: string, properties: Record<string, unknown> = {}) =>
      rec({ status, finishedAt: settledAt, ...properties })
    const limit = ran("overbudget", { cause: "turn_limit" })
    const until = settled + 5 * minute
    expect(nextRunAhead(limit, [went], settled + minute)).toEqual({
      soon: true,
      due: settled,
      until,
    })
    // One that has not started by then may have been refused: the chat
    // offers to continue.
    expect(nextRunAhead(limit, [went], until)).toBeUndefined()
    // A restart or an outage: the server looks for it every two minutes.
    for (const thread of [
      ran("stopped", { cause: "shutdown" }),
      ran("error", { cause: "interrupted" }),
      ran("error", { cause: "provider_overloaded" }),
    ]) {
      const ahead = nextRunAhead(thread, [went], settled + minute)
      expect(ahead).toEqual({ soon: false, due: settled, until })
      expect(nextRunAhead(thread, [went], until)).toBeUndefined()
    }
    // A provider that asked for a wait moves both.
    const waits = nextRunAhead(
      ran("error", { cause: "provider_rate_limited", retryAfter: 1200 }),
      [went],
      settled + minute
    )
    expect(waits).toEqual({
      soon: false,
      due: settled + 20 * minute,
      until: settled + 25 * minute,
    })
    // It started, a person stopped it, or the thread settled again since.
    expect(
      nextRunAhead(ran("running"), [went], settled + minute)
    ).toBeUndefined()
    expect(
      nextRunAhead(
        ran("stopped", { cause: "requested" }),
        [went],
        settled + minute
      )
    ).toBeUndefined()
    const later = { finishedAt: "2026-10-17T10:00:05Z" }
    expect(
      nextRunAhead(ran("overbudget", later), [went], settled + minute)
    ).toBeUndefined()
    // A job that ended since does not take its place, a message does.
    const job = wrote('{"event":"toolCompleted"}', "2026-10-17T10:00:03Z")
    expect(nextRunAhead(limit, [went, job], settled + minute)?.soon).toBe(true)
    const message = {
      ...rec({ role: "user", content: "And now?" }),
      createdAt: "2026-10-17T10:00:04Z",
    }
    expect(
      nextRunAhead(limit, [went, message], settled + minute)
    ).toBeUndefined()
    expect(nextRunAhead(limit, [job], settled + minute)).toBeUndefined()
    expect(nextRunAhead(limit, [], settled + minute)).toBeUndefined()
  })

  it("says when the next run comes", () => {
    const now = Date.parse("2026-10-17T10:00:00Z")
    const at = (soon: boolean, wait: number) =>
      nextRunComing(
        { soon, due: now + wait * 1000, until: now + wait * 1000 + 300_000 },
        now
      )
    expect(at(true, 0)).toBe("Starting the next run…")
    expect(at(false, 0)).toBe("The next run starts within a few minutes.")
    expect(at(false, 90)).toBe("The next run starts within a few minutes.")
    expect(at(false, 1190)).toBe(
      "The provider asked for a wait. The next run starts in about 20 minutes."
    )
  })

  it("reads the limit a settled chat waits at, and none once it runs", () => {
    const paused = {
      limitKind: "agent_cap",
      retryAt: "2026-12-22T15:00:00Z",
      reason: "spend cap reached",
    }
    const chat = { status: "overbudget", provider: "anthropic" }
    expect(pausedLimit(rec({ ...chat, paused }))).toEqual({
      limitKind: "agent_cap",
      retryAt: "2026-12-22T15:00:00Z",
      provider: "anthropic",
    })
    expect(pausedLimit(rec(chat))).toBeUndefined()
    expect(pausedLimit(rec({ status: "running", paused }))).toBeUndefined()
  })

  it("reads a stored allowance refusal consistently in the chat and the agent's failure groups", () => {
    const thread = rec({
      status: "error",
      cause: "allowance_spent",
      reason: "raw detail",
      limitKind: "shared_tokens",
      retryAt: "2026-12-19T00:00:00Z",
      provider: "anthropic",
    })
    const before = unfinishedTurn(
      thread,
      "Moss",
      Date.parse("2026-12-18T23:00:00Z")
    )
    expect(before?.title).toMatch(/shared daily token limit/)
    expect(before?.detail).toMatch(/resets on/)
    expect(before?.action).toMatchObject({
      kind: "provider",
      provider: "anthropic",
    })
    expect(failureGroups([thread])[0].reason).toContain(before!.title)
    expect(failureGroups([thread])[0].reason).not.toContain("raw detail")
    const after = unfinishedTurn(
      thread,
      "Moss",
      Date.parse("2026-12-19T00:00:00Z")
    )
    expect(after?.action).toMatchObject({ kind: "continue" })
  })

  it("groups the runs that didn't finish by status and reason, most frequent first", () => {
    const groups = failureGroups([
      rec({
        status: "error",
        reason: "401\ntrace",
        startedAt: "2026-09-29T10:00:00Z",
      }),
      rec({ status: "ok" }),
      rec({
        status: "overbudget",
        reason: "maxTurns",
        startedAt: "2026-09-29T11:00:00Z",
      }),
      rec({
        status: "error",
        reason: "401",
        startedAt: "2026-09-29T12:00:00Z",
      }),
      rec({ status: "error", startedAt: "2026-09-28T12:00:00Z" }),
    ])
    expect(groups.map((g) => [g.status, g.reason, g.count])).toEqual([
      ["error", "401", 2],
      ["overbudget", "maxTurns", 1],
      ["error", undefined, 1],
    ])
    expect(groups[0].latest.properties.startedAt).toBe("2026-09-29T12:00:00Z")

    // The newest failure is the one that settled last, whenever it started:
    // an old chat that failed today is newer than a run that failed at noon.
    const [group] = failureGroups([
      rec({
        status: "error",
        reason: "401",
        startedAt: "2026-09-29T12:00:00Z",
        finishedAt: "2026-09-29T12:00:05Z",
      }),
      rec({
        status: "error",
        reason: "401",
        startedAt: "2026-09-20T09:00:00Z",
        finishedAt: "2026-09-29T15:00:00Z",
      }),
    ])
    expect(group.latest.properties.startedAt).toBe("2026-09-20T09:00:00Z")
  })

  it("reads the limits one run runs under, the loader's default where the agent is silent", () => {
    const limits = agentLimits(
      rec({
        budgets: { maxTurns: 16 },
        subagents: [{ ref: "substrate.reamde.dev/core/agent/a" }],
        permissions: { reads: { kinds: ["*"], budgets: { rows: 50 } } },
      })
    )
    expect(limits.map((l) => [l.path.join("."), l.value, l.declared])).toEqual([
      ["budgets.maxTurns", 16, true],
      ["budgets.maxToolCalls", 32, false],
      ["budgets.deadlineSeconds", 120, false],
      ["budgets.depth", 3, false],
      ["permissions.reads.budgets.calls", 16, false],
      ["permissions.reads.budgets.rows", 50, true],
    ])
    // No sub-agents, no reads: neither depth nor the read budgets bound it.
    expect(agentLimits(rec({})).map((l) => l.path.join("."))).toEqual([
      "budgets.maxTurns",
      "budgets.maxToolCalls",
      "budgets.deadlineSeconds",
    ])
  })

  it("reads the daily spend cap, and counts against it what finished in the last 24 hours", () => {
    expect(agentSpendCap(rec({}))).toBeUndefined()
    expect(agentSpendCap(rec({ budgets: { maxTurns: 4 } }))).toBeUndefined()
    // 0 is a cap, and holds every run.
    expect(agentSpendCap(rec({ budgets: { spendCentsPerDay: 0 } }))).toBe(0)
    expect(agentSpendCap(rec({ budgets: { spendCentsPerDay: 250 } }))).toBe(250)

    const now = Date.parse("2026-10-10T12:00:00Z")
    const at = (hours: number) =>
      new Date(now - hours * 3_600_000).toISOString()
    const spend = capWindowSpend(
      [
        // Started before the window and finished in it: counts.
        rec({
          mode: "schedule",
          status: "ok",
          startedAt: at(30),
          finishedAt: at(2),
          costUSD: 0.5,
        }),
        // Finished before the window: does not.
        rec({
          mode: "schedule",
          status: "ok",
          startedAt: at(27),
          finishedAt: at(25),
          costUSD: 4,
        }),
        // Asked by another agent: on the asking agent's run and cap.
        rec({
          mode: "subagent",
          status: "ok",
          startedAt: at(1),
          finishedAt: at(1),
          costUSD: 2,
        }),
        // Going now: the server counts it, its row does not carry it yet.
        rec({ mode: "chat", status: "running", startedAt: at(0.1) }),
      ],
      { now }
    )
    expect(spend).toEqual({ usd: 0.5, complete: true, running: 1 })
    // A thread that lasts days counts by the hour, whenever it finished, and
    // an hour counts until its end is a day old.
    const hours = (...entries: [string, number][]) =>
      rec({
        mode: "chat",
        status: "ok",
        finishedAt: at(0.5),
        costUSD: 90,
        hourlyCost: entries.map(([hour, costUSD]) => ({ hour, costUSD })),
      })
    const minutesPast = now + 5 * 60_000
    expect(
      capWindowSpend(
        [
          hours(
            ["2026-10-09T10:00:00Z", 40],
            ["2026-10-09T11:00:00Z", 8],
            ["2026-10-09T12:00:00Z", 2],
            ["2026-10-10T11:00:00Z", 1]
          ),
          // Nothing of it is left in the day.
          hours(),
        ],
        { now: minutesPast }
      ).usd
    ).toBe(3)
    // One from before the hours were kept counts whole, by the same rule.
    const whole = (finishedAt: string) =>
      capWindowSpend([rec({ mode: "chat", finishedAt, costUSD: 5 })], {
        now: minutesPast,
      }).usd
    expect(whole("2026-10-09T12:01:00Z")).toBe(5)
    expect(whole("2026-10-09T11:59:00Z")).toBe(0)
    // A read that stopped inside the window makes the figure a floor.
    const floor = capWindowSpend(
      [
        rec({
          mode: "chat",
          status: "ok",
          startedAt: at(3),
          finishedAt: at(3),
          costUSD: 1,
        }),
      ],
      { now, truncated: true }
    )
    expect(floor.complete).toBe(false)
    expect(capWords(150)).toBe("US$1.50")
    expect(capWords(0)).toBe("US$0.00")
  })

  it("says a policy as a sentence about the agent", () => {
    const TASK = "samples.substrate.reamde.dev/tasks/task"
    expect(
      policySentence(rec({ action: "gate", selector: { kinds: [TASK] } }))
    ).toEqual({
      text: "Asks you before it can add, change and delete tasks",
      tone: "warn",
      everyone: true,
    })
    expect(
      policySentence(
        rec({
          action: "refuse",
          selector: { kinds: [TASK], ops: ["delete"], agents: ["a/b/c"] },
        })
      )
    ).toMatchObject({
      text: "Can’t delete tasks",
      tone: "bad",
      everyone: false,
    })
    expect(policySentence(rec({ action: "allow", selector: {} })).text).toBe(
      "Can add, change and delete anything in your data without asking"
    )
  })

  it("reads the repository cap off its setting the way the engine parses it", () => {
    const setting = (value: unknown) => rec({ value })
    const none = { state: "none" }
    const set = (cents: number) => ({ state: "set", cents })
    const bad = (value: string) => ({ state: "unreadable", value })
    expect(repositorySpendCap(null)).toEqual(none)
    expect(repositorySpendCap(setting(""))).toEqual(none)
    expect(repositorySpendCap(setting(undefined))).toEqual(none)
    expect(repositorySpendCap(setting("0"))).toEqual(set(0))
    expect(repositorySpendCap(setting("2000"))).toEqual(set(2000))
    // strconv.ParseInt takes a sign, so the engine enforces these.
    expect(repositorySpendCap(setting("+2000"))).toEqual(set(2000))
    expect(repositorySpendCap(setting("-0"))).toEqual(set(0))
    // What the engine cannot read holds every run: never "no cap".
    expect(repositorySpendCap(setting("-1"))).toEqual(bad("-1"))
    expect(repositorySpendCap(setting("1.5"))).toEqual(bad("1.5"))
    expect(repositorySpendCap(setting(" 5"))).toEqual(bad(" 5"))
    expect(repositorySpendCap(setting("1_000"))).toEqual(bad("1_000"))
    expect(repositorySpendCap(setting("9007199254740992"))).toEqual(
      bad("9007199254740992")
    )
    expect(repositorySpendCap(setting("9007199254740991"))).toEqual(
      set(9007199254740991)
    )
    // A deleted setting is no cap to the engine, whatever it still holds.
    expect(
      repositorySpendCap({
        ...setting("2000"),
        deletedAt: "2026-10-01T00:00:00Z",
      })
    ).toEqual(none)
  })

  it("reaches a cap the way the engine does, past a float sum's last bits", () => {
    expect(0.29 * 100 >= 29).toBe(false)
    expect(reachedCap(0.29, 29)).toBe(true)
    expect(reachedCap(0.57, 57)).toBe(true)
    expect(reachedCap(0.58, 58)).toBe(true)
    expect(reachedCap(0.1 + 0.2, 30)).toBe(true)
    expect(reachedCap(0.28, 29)).toBe(false)
    expect(reachedCap(0, 0)).toBe(true)
  })

  it("reads a typed cap in dollars as whole cents, refusing what the engine would", () => {
    const typeIt = "Type an amount in dollars, like 20 or 12.50."
    expect(parseCapDollars("20")).toEqual({ cents: 2000 })
    // The dollar sign the editor's addon shows, typed into the field too.
    expect(parseCapDollars("US$12.5")).toEqual({ cents: 1250 })
    expect(parseCapDollars("$12.5")).toEqual({ cents: 1250 })
    expect(parseCapDollars("us$ 12.5")).toEqual({ cents: 1250 })
    expect(parseCapDollars("0.07")).toEqual({ cents: 7 })
    expect(parseCapDollars(".5")).toEqual({ cents: 50 })
    expect(parseCapDollars("0")).toEqual({ cents: 0 })
    // Blank never clears a cap: removing one is its own action.
    expect(parseCapDollars("")).toEqual({ error: typeIt })
    expect(parseCapDollars("  ")).toEqual({ error: typeIt })
    expect(parseCapDollars("$")).toEqual({ error: typeIt })
    // A comma is a decimal point to half the world: refused, not guessed.
    expect(parseCapDollars("1,50")).toEqual({ error: typeIt })
    expect(parseCapDollars("0,50")).toEqual({ error: typeIt })
    expect(parseCapDollars("1,000")).toEqual({ error: typeIt })
    expect(parseCapDollars(",")).toEqual({ error: typeIt })
    expect(parseCapDollars("-1")).toEqual({ error: "A cap can’t be negative." })
    expect(parseCapDollars("1.005")).toHaveProperty("error")
    expect(parseCapDollars("abc")).toHaveProperty("error")
    expect(parseCapDollars(".")).toHaveProperty("error")
    expect(parseCapDollars("1e9")).toHaveProperty("error")
    expect(parseCapDollars("99999999999999999")).toHaveProperty("error")
    expect(capInputText({ state: "none" })).toBe("")
    expect(capInputText({ state: "unreadable", value: "x" })).toBe("")
    expect(capInputText({ state: "set", cents: 150 })).toBe("1.50")
    // The editor's text reads back as the cap it shows, to the largest one.
    for (const cents of [
      0, 7, 50, 150, 2000, 123456789, 9007199254740990, 9007199254740991,
    ]) {
      const text = capInputText({ state: "set", cents })
      expect(parseCapDollars(text)).toEqual({ cents })
      expect(capWords(cents)).toBe(`US$${text}`)
    }
    expect(capInputText({ state: "set", cents: 9007199254740990 })).toBe(
      "90071992547409.90"
    )
  })

  it("holds an agent to the cap its owner's budget sets, else to the one it declares", () => {
    const budget = (
      id: string,
      cents: unknown,
      deletedAt?: string
    ): SubstrateRecord => ({
      ...rec({
        agent: {
          ref: "substrate.reamde.dev/core/agent/substrate.reamde.dev/assistant/moss",
        },
        spendCentsPerDay: cents,
      }),
      id,
      kind: "substrate.reamde.dev/llm/agentoverride",
      deletedAt,
    })
    // The owner's cap replaces the declared one, raising or lowering it.
    expect(agentCapInForce(300, [budget("a", 1000)])).toEqual({
      source: "own",
      cents: 1000,
    })
    expect(agentCapInForce(300, [budget("a", 0)])).toEqual({
      source: "own",
      cents: 0,
    })
    // A budget that sets no cap, a deleted one and none at all leave the
    // declared cap holding.
    expect(agentCapInForce(300, [budget("a", undefined)])).toEqual({
      source: "declared",
      cents: 300,
    })
    expect(
      agentCapInForce(300, [budget("a", 500, "2026-11-14T00:00:00Z")])
    ).toEqual({ source: "declared", cents: 300 })
    expect(agentCapInForce(300, [])).toEqual({
      source: "declared",
      cents: 300,
    })
    expect(agentCapInForce(undefined, [])).toEqual({ source: "none" })
    // A cap past the kind's maximum, which only an import stores, sets
    // none, as the engine reads it.
    expect(agentCapInForce(300, [budget("a", 2 ** 53)])).toEqual({
      source: "declared",
      cents: 300,
    })
  })

  it("picks the override the engine holds where history left several", () => {
    const budget = (id: string, cents?: number): SubstrateRecord => ({
      ...rec(cents === undefined ? {} : { spendCentsPerDay: cents }),
      id,
      kind: "substrate.reamde.dev/llm/agentoverride",
    })
    // The lowest cap, the lower id on a tie, whatever order the page has.
    expect(
      heldBudget([budget("c", 1000), budget("b", 100), budget("a", 100)])?.id
    ).toBe("a")
    expect(agentCapInForce(300, [budget("b", 1000), budget("a", 100)])).toEqual(
      { source: "own", cents: 100 }
    )
    // One that sets no cap holds only where none does.
    expect(heldBudget([budget("a"), budget("b", 500)])?.id).toBe("b")
    expect(heldBudget([budget("b"), budget("a")])?.id).toBe("a")
    expect(heldBudget([])).toBeUndefined()
  })
})
