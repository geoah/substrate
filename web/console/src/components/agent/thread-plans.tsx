import { useId, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import {
  ChevronDownIcon,
  CircleCheckIcon,
  CircleDashedIcon,
  CircleIcon,
  CircleMinusIcon,
  CirclePauseIcon,
  Clock3Icon,
  ListChecksIcon,
  OctagonAlertIcon,
} from "lucide-react"
import { z } from "zod"

import { Pill, type PillTone } from "@/components/identity/pill"
import { threadPlansQueryOptions } from "@/lib/api/agents"
import { LLM_PACKAGE, TASK_KIND } from "@/lib/core-kinds"
import { readReference } from "@/lib/api/types"
import { cn } from "@/lib/utils"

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

type Plan = z.infer<typeof planSchema>

const stepStates = {
  pending: ["Pending", CircleIcon, "text-muted-foreground"],
  working: ["In progress", CircleDashedIcon, "text-primary-text"],
  waiting: ["Waiting", Clock3Icon, "text-muted-foreground"],
  blocked: ["Blocked", OctagonAlertIcon, "text-warning"],
  done: ["Done", CircleCheckIcon, "text-ok"],
  skipped: ["Skipped", CircleMinusIcon, "text-muted-foreground"],
  paused: ["Paused", CirclePauseIcon, "text-muted-foreground"],
  cancelled: ["Cancelled", CircleMinusIcon, "text-muted-foreground"],
} as const

function planStatus(plan: Plan, paused: boolean): [string, PillTone] {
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

function PlanProgress({ plan, paused }: { plan: Plan; paused: boolean }) {
  const id = useId()
  const [choice, setChoice] = useState<boolean>()
  const open = choice ?? (plan.phase === "active" || plan.phase === "blocked")
  const [status, tone] = planStatus(plan, paused)
  const done = plan.steps.filter((step) => step.status === "done").length
  const skipped = plan.steps.filter((step) => step.status === "skipped").length
  return (
    <section className="rounded-lg border border-border bg-panel/70 text-[13px]">
      <button
        className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
        type="button"
        aria-controls={id}
        aria-expanded={open}
        onClick={() => setChoice(!open)}
      >
        <ListChecksIcon
          aria-hidden
          className="size-4 shrink-0 text-muted-foreground"
        />
        <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-3 gap-y-1">
          <span
            className={cn(
              "min-w-0 font-medium [overflow-wrap:anywhere]",
              !open && "line-clamp-1"
            )}
          >
            {plan.goal}
          </span>
          <span
            aria-live="polite"
            aria-atomic="true"
            className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground tabular-nums"
          >
            <Pill tone={tone}>{status}</Pill>
            <span>
              {done} of {plan.steps.length} done
              {skipped > 0 && `, ${skipped} skipped`}
            </span>
          </span>
        </span>
        <ChevronDownIcon
          aria-hidden
          className={cn(
            "size-4 shrink-0 text-muted-foreground",
            open && "rotate-180"
          )}
        />
      </button>
      <ol
        id={id}
        hidden={!open}
        className="space-y-2.5 border-t border-border px-3 py-2.5"
      >
        {plan.steps.map((step, index) => {
          const state =
            plan.phase === "cancelled" &&
            step.status !== "done" &&
            step.status !== "skipped"
              ? "cancelled"
              : paused && step.status === "working"
                ? "paused"
                : step.status
          const [label, Icon, color] = stepStates[state]
          return (
            <li className="flex items-start gap-2" key={index}>
              <Icon
                aria-hidden
                className={cn("mt-0.5 size-4 shrink-0", color)}
              />
              <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                  <span
                    className={state === "working" ? "font-medium" : undefined}
                  >
                    {step.label}
                  </span>
                  <span className={cn("text-xs", color)}>{label}</span>
                </div>
                {step.owner && (
                  <p className="text-xs text-muted-foreground">
                    Owner: {step.owner}
                  </p>
                )}
                {step.detail && (
                  <p className="text-xs text-muted-foreground">{step.detail}</p>
                )}
                {step.evidence && (
                  <p className="text-xs text-muted-foreground">
                    Evidence: {step.evidence}
                  </p>
                )}
              </div>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

export function ThreadPlans({
  thread,
  paused,
}: {
  thread: string
  paused: boolean
}) {
  const { data } = useQuery(threadPlansQueryOptions(thread))
  const plans = []
  let shownFinished = false
  for (const row of data?.records ?? []) {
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
    // Preserve disclosure choices during updates. Fold a finished plan once.
    plans.push(
      <PlanProgress key={`${row.id}-${finished}`} plan={plan} paused={paused} />
    )
  }
  if (!plans.length) return null
  return (
    <div
      role="region"
      aria-label="Agent plans"
      className="max-h-[min(32dvh,19rem)] space-y-2 overflow-y-auto px-3.5 pt-2 sm:px-4 md:px-6"
    >
      {plans}
    </div>
  )
}
