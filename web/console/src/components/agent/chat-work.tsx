/** What the agent is working on in this chat, its plans and its sandbox, on
 * one line above the message box. The line opens to all of it, and folds
 * back to give the conversation the screen. */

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
  OctagonAlertIcon,
} from "lucide-react"

import { WorkspaceFacts } from "@/components/agent/workspace-facts"
import { Pill } from "@/components/identity/pill"
import {
  useThreadWorkspace,
  type ThreadWorkspaceInput,
} from "@/hooks/use-thread-workspace"
import { threadPlansQueryOptions } from "@/lib/api/agents"
import {
  currentStep,
  doneSteps,
  planStatus,
  plansOf,
  stepState,
  type Plan,
} from "@/lib/thread-plans"
import { cn } from "@/lib/utils"

const STEP_STATES = {
  pending: ["Pending", CircleIcon, "text-muted-foreground"],
  working: ["In progress", CircleDashedIcon, "text-primary-text"],
  waiting: ["Waiting", Clock3Icon, "text-muted-foreground"],
  blocked: ["Blocked", OctagonAlertIcon, "text-warning"],
  done: ["Done", CircleCheckIcon, "text-ok"],
  skipped: ["Skipped", CircleMinusIcon, "text-muted-foreground"],
  paused: ["Paused", CirclePauseIcon, "text-muted-foreground"],
  cancelled: ["Cancelled", CircleMinusIcon, "text-muted-foreground"],
} as const

/** A screen this wide has room for the panel beside a chat, so it stays as
 * the person left it. A narrower one always starts folded. */
const WIDE = 1024
const OPEN_KEY = "substrate.console.chatWorkOpen"

function wasLeftOpen(): boolean {
  if (window.innerWidth < WIDE) return false
  try {
    return localStorage.getItem(OPEN_KEY) === "1"
  } catch {
    return false // Private browsing may deny storage.
  }
}

function rememberOpen(open: boolean) {
  if (window.innerWidth < WIDE) return
  try {
    if (open) localStorage.setItem(OPEN_KEY, "1")
    else localStorage.removeItem(OPEN_KEY)
  } catch {
    // Private browsing may deny storage.
  }
}

/** One plan with its steps. A finished one starts folded. */
function PlanProgress({ plan, paused }: { plan: Plan; paused: boolean }) {
  const id = useId()
  const [choice, setChoice] = useState<boolean>()
  const open = choice ?? (plan.phase === "active" || plan.phase === "blocked")
  const [status, tone] = planStatus(plan, paused)
  const skipped = plan.steps.filter((step) => step.status === "skipped").length
  return (
    <section>
      <button
        className="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset"
        type="button"
        aria-controls={id}
        aria-expanded={open}
        onClick={() => setChoice(!open)}
      >
        <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-3 gap-y-1">
          <span
            className={cn(
              "min-w-0 font-medium [overflow-wrap:anywhere]",
              !open && "line-clamp-1"
            )}
          >
            {plan.goal}
          </span>
          <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground tabular-nums">
            <Pill tone={tone}>{status}</Pill>
            <span>
              {doneSteps(plan)} of {plan.steps.length} done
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
      <ol id={id} hidden={!open} className="space-y-2.5 px-3 pt-0.5 pb-3">
        {plan.steps.map((step, index) => {
          const state = stepState(plan, step, paused)
          const [label, Icon, color] = STEP_STATES[state]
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

function planWords(plan: Plan, paused: boolean): string {
  const at = currentStep(plan)?.label ?? plan.goal
  const [status] = planStatus(plan, paused)
  return `${at}: ${status}, ${doneSteps(plan)} of ${plan.steps.length} done`
}

/** Where the work stands: the step a plan is at, or its goal once no step is
 * left. */
function PlanLine({
  plan,
  paused,
  others,
}: {
  plan: Plan
  paused: boolean
  /** How many more plans are unfinished. */
  others: number
}) {
  const [status, tone] = planStatus(plan, paused)
  const step = currentStep(plan)
  const stopped = paused || plan.phase === "blocked"
  const [, Icon, color] =
    STEP_STATES[
      step
        ? stepState(plan, step, paused)
        : plan.phase === "cancelled"
          ? "cancelled"
          : "done"
    ]
  return (
    <>
      <Icon aria-hidden className={cn("size-4 shrink-0", color)} />
      <span className="min-w-0 flex-1 truncate font-medium">
        {step?.label ?? plan.goal}
      </span>
      {/* On a phone the step has the room, unless the work has stopped. */}
      <Pill tone={tone} className={stopped ? undefined : "max-sm:sr-only"}>
        {status}
      </Pill>
      <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
        {doneSteps(plan)} of {plan.steps.length}{" "}
        <span className="max-sm:sr-only">
          done
          {others > 0 && `, ${others} more ${others === 1 ? "plan" : "plans"}`}
        </span>
      </span>
    </>
  )
}

export function ChatWork({
  thread,
  paused,
  ...sandbox
}: ThreadWorkspaceInput & { paused: boolean }) {
  const id = useId()
  const { data } = useQuery(threadPlansQueryOptions(thread))
  const workspace = useThreadWorkspace({ thread, ...sandbox })
  const [open, setOpen] = useState(wasLeftOpen)

  const plans = plansOf(data?.records ?? [], thread)
  if (!plans.length && !workspace) return null

  const unfinished = plans.filter((p) => !p.finished)
  const lead = unfinished[0] ?? plans[0]
  const planWord = plans.length > 1 ? "Plans" : "Plan"
  const standing = workspace?.standing

  function toggle() {
    setOpen(!open)
    rememberOpen(!open)
  }

  return (
    <div className="px-3.5 pt-2 sm:px-4 md:px-6">
      {/* A button's own words are not announced as they change. */}
      <p role="status" className="sr-only">
        {[
          lead && planWords(lead.plan, paused),
          standing &&
            (!lead || standing.pressing) &&
            `Sandbox: ${standing.words}`,
        ]
          .filter(Boolean)
          .join(". ")}
      </p>
      <div className="overflow-hidden rounded-lg border border-border bg-panel/70 text-[13px]">
        <button
          type="button"
          aria-controls={id}
          aria-expanded={open}
          onClick={toggle}
          className="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset [@media(pointer:coarse)]:min-h-11"
        >
          <span className="flex min-w-0 flex-1 items-center gap-2">
            {lead && !open ? (
              <PlanLine
                plan={lead.plan}
                paused={paused}
                others={Math.max(unfinished.length - 1, 0)}
              />
            ) : (
              <span className="min-w-0 flex-1 truncate font-medium">
                {!lead
                  ? "Sandbox"
                  : workspace
                    ? `${planWord} and sandbox`
                    : planWord}
              </span>
            )}
            {standing && !open && (
              <Pill
                tone={standing.tone}
                live={standing.live}
                className={
                  lead && !standing.pressing ? "max-sm:hidden" : undefined
                }
              >
                {standing.words}
              </Pill>
            )}
          </span>
          <ChevronDownIcon
            aria-hidden
            className={cn(
              "size-4 shrink-0 text-muted-foreground",
              open && "rotate-180"
            )}
          />
        </button>
        <div
          id={id}
          role="region"
          aria-label="Plans and sandbox"
          hidden={!open}
          className="max-h-[min(45dvh,24rem)] divide-y divide-border overflow-y-auto overscroll-contain border-t border-border"
        >
          {plans.map((p) => (
            // Preserve a fold during updates, but fold a finished plan once.
            <PlanProgress
              key={`${p.id}-${p.finished}`}
              plan={p.plan}
              paused={paused}
            />
          ))}
          {workspace && <WorkspaceFacts workspace={workspace} />}
        </div>
      </div>
    </div>
  )
}
