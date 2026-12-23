/** The plans an agent saved while it works on a chat: `llm/task` records
 * whose operation is `plan`. Their words are the model's, so they render as
 * plain text, and a record of any other shape is left out. */

import { z } from "zod"

import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { LLM_PACKAGE, TASK_KIND } from "@/lib/core-kinds"

const planSchema = z.object({
  operation: z.literal("plan"),
  goal: z.string().trim().min(1),
  phase: z.enum(["active", "blocked", "completed", "cancelled"]),
  steps: z
    .array(
      z.object({
        label: z.string().trim().min(1),
        status: z.enum([
          "pending",
          "working",
          "waiting",
          "blocked",
          "done",
          "skipped",
        ]),
        owner: z.string().optional(),
        detail: z.string().optional(),
        evidence: z.string().optional(),
      })
    )
    .min(1)
    .max(20),
})

export type Plan = z.infer<typeof planSchema>
export type PlanStep = Plan["steps"][number]
export type StepState = PlanStep["status"] | "paused" | "cancelled"

export interface ShownPlan {
  id: string
  plan: Plan
  finished: boolean
}

/** A chat's plans in the order they were read: every unfinished one, and of
 * the finished ones only the latest. */
export function plansOf(
  records: SubstrateRecord[],
  thread: string
): ShownPlan[] {
  const plans: ShownPlan[] = []
  let shownFinished = false
  for (const row of records) {
    if (
      row.kind !== TASK_KIND ||
      row.deletedAt ||
      readReference(row.properties.thread)?.path !==
        `${LLM_PACKAGE}/thread/${thread}`
    )
      continue
    const result = planSchema.safeParse(row.properties)
    if (!result.success) continue
    const plan = result.data
    const finished = plan.phase === "completed" || plan.phase === "cancelled"
    if (finished && shownFinished) continue
    if (finished) shownFinished = true
    plans.push({ id: row.id, plan, finished })
  }
  return plans
}

export function planStatus(
  plan: Plan,
  paused: boolean
): [string, "ok" | "warn" | "neutral" | "accent"] {
  switch (plan.phase) {
    case "blocked":
      return ["Blocked", "warn"]
    case "completed":
      return ["Completed", "ok"]
    case "cancelled":
      return ["Cancelled", "neutral"]
    case "active":
      if (paused) return ["Paused", "neutral"]
      if (
        !plan.steps.some((step) => step.status === "working") &&
        plan.steps.some((step) => step.status === "waiting")
      )
        return ["Waiting", "neutral"]
      return ["In progress", "accent"]
  }
}

export function stepState(
  plan: Plan,
  step: PlanStep,
  paused: boolean
): StepState {
  if (
    plan.phase === "cancelled" &&
    step.status !== "done" &&
    step.status !== "skipped"
  )
    return "cancelled"
  return paused && step.status === "working" ? "paused" : step.status
}

/** The step a plan stands at, or undefined once none is left. */
export function currentStep(plan: Plan): PlanStep | undefined {
  for (const status of ["working", "blocked", "waiting", "pending"] as const) {
    const step = plan.steps.find((s) => s.status === status)
    if (step) return step
  }
  return undefined
}

export function doneSteps(plan: Plan): number {
  return plan.steps.filter((step) => step.status === "done").length
}
