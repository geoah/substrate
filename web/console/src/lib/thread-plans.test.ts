import { describe, expect, it } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import { LLM_PACKAGE, TASK_KIND } from "@/lib/core-kinds"
import { currentStep, planStatus, plansOf, stepState } from "./thread-plans"

function record(
  properties: Record<string, unknown> = {},
  more: Partial<SubstrateRecord> = {}
): SubstrateRecord {
  return {
    id: "p1",
    kind: TASK_KIND,
    properties: {
      thread: { ref: `${LLM_PACKAGE}/thread/t1` },
      operation: "plan",
      phase: "active",
      goal: "Plan a day out",
      steps: [{ label: "Check trains", status: "working" }],
      ...properties,
    },
    labels: {},
    version: 1,
    createdAt: "2026-12-16T00:00:00Z",
    updatedAt: "2026-12-16T00:00:00Z",
    ...more,
  }
}

const planOf = (properties: Record<string, unknown>) =>
  plansOf([record(properties)], "t1")[0].plan
const steps = (...statuses: string[]) =>
  statuses.map((status) => ({ label: status, status }))

describe("plansOf", () => {
  it("keeps only the plans of this chat that read as one", () => {
    const shown = plansOf(
      [
        record({ goal: "Mine" }),
        record({ operation: "threadtask", goal: "Checkpoint" }),
        record({ operation: "check", goal: "Workspace" }),
        record({
          thread: { ref: `${LLM_PACKAGE}/thread/t2` },
          goal: "Somebody else’s",
        }),
        record({ goal: "Malformed", steps: [{ status: "surprise" }] }),
        record({ goal: "No steps", steps: [] }),
        record({ goal: "Personal" }, { kind: "example.com/tasks/task" }),
        record({ goal: "Deleted" }, { deletedAt: "2026-01-01T00:00:00Z" }),
      ],
      "t1"
    )
    expect(shown.map((p) => p.plan.goal)).toEqual(["Mine"])
  })

  it("keeps every unfinished plan and only the latest finished one", () => {
    const shown = plansOf(
      [
        record({ goal: "Closed", phase: "cancelled" }, { id: "a" }),
        record({ goal: "Older", phase: "completed" }, { id: "b" }),
        record({ goal: "Blocked", phase: "blocked" }, { id: "c" }),
        record({ goal: "Open" }, { id: "d" }),
      ],
      "t1"
    )
    expect(shown.map((p) => [p.id, p.finished])).toEqual([
      ["a", true],
      ["c", false],
      ["d", false],
    ])
  })
})

describe("where a plan stands", () => {
  it.each([
    [["done", "pending", "waiting", "blocked", "working"], "working"],
    [["done", "pending", "waiting", "blocked"], "blocked"],
    [["done", "pending", "waiting"], "waiting"],
    [["done", "skipped", "pending"], "pending"],
    [["done", "skipped"], undefined],
  ])("of %j it is at %s", (statuses, at) => {
    expect(currentStep(planOf({ steps: steps(...statuses) }))?.label).toBe(at)
  })

  it("says a plan waits only while nothing in it is worked on", () => {
    const waiting = planOf({ steps: steps("waiting", "pending") })
    expect(planStatus(waiting, false)).toEqual(["Waiting", "neutral"])
    expect(planStatus(waiting, true)).toEqual(["Paused", "neutral"])
    expect(
      planStatus(planOf({ steps: steps("waiting", "working") }), false)
    ).toEqual(["In progress", "accent"])
  })

  it("shows the open steps of a cancelled plan as cancelled, and a paused one's work as paused", () => {
    const cancelled = planOf({
      phase: "cancelled",
      steps: steps("done", "skipped", "working"),
    })
    expect(cancelled.steps.map((s) => stepState(cancelled, s, false))).toEqual([
      "done",
      "skipped",
      "cancelled",
    ])
    const active = planOf({ steps: steps("working", "waiting") })
    expect(active.steps.map((s) => stepState(active, s, true))).toEqual([
      "paused",
      "waiting",
    ])
  })
})
