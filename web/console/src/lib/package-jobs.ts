/** What packages run on a schedule: every trigger whose source is one, joined
 * with what the server says of its runs. The package brought it, and the
 * engine starts it; the Scheduled page lists them beside what agents put
 * off. */

import { agentName, packageIdentity } from "@/lib/actor-identity"
import { splitKind } from "@/lib/api/http"
import type { SubstrateRecord, TriggerStatus } from "@/lib/api/types"
import { AGENT_KIND, FUNCTION_KIND } from "@/lib/core-kinds"
import { triggerHold } from "@/lib/health"
import {
  dueWords,
  holdsWords,
  instant,
  repeatWords,
  type Recurrence,
  type ScheduledTone,
  type ScheduledView,
  type Sort,
} from "@/lib/scheduled"
import { toolName, triggerSource } from "@/lib/tools"

export interface PackageJob {
  id: string
  title: string
  /** What it runs: one of the package's tools, or an agent. */
  runs: { type: "tool" | "agent"; id: string }
  /** The package of what it runs, `<authority>/<package>`. */
  package: string
  /** Switched off, until somebody switches it on. */
  paused: boolean
  recurrence: Recurrence
  /** What the job hands the tool, by name. */
  arguments: Record<string, unknown>
  running: boolean
  lastRunAt?: string
  /** Its next run; undefined where the server does not say. */
  nextRunAt?: string
  /** Why every run fails now, or why none can start. */
  trouble?: string
  /** Why runs wait: at a spending limit. */
  held?: string
  createdAt: string
}

/** The triggers that run on a schedule, as jobs. One whose callable is
 * neither a tool nor an agent runs nothing and is left out. */
export function packageJobs(
  triggers: SubstrateRecord[],
  statuses: TriggerStatus[]
): PackageJob[] {
  const byId = new Map(statuses.map((status) => [status.id, status]))
  return triggers.flatMap((record) => {
    const source = triggerSource(record)
    const runs = runsOf(record.properties.callable)
    if (source.arm !== "schedule" || !runs) return []
    const p = record.properties
    const status = byId.get(record.id)
    const { authority, pkg } = splitKind(runs.id)
    const paused = p.enabled === false
    const failing =
      status?.error ||
      (status && status.health !== "ok" && status.health
        ? status.lastParkedError || "Its last runs failed."
        : undefined)
    return [
      {
        id: record.id,
        title:
          (typeof p.label === "string" && p.label.trim()) ||
          (runs.type === "agent" ? agentName(runs.id) : toolName(runs.id)),
        runs,
        package: `${authority}/${pkg}`,
        paused,
        recurrence: {
          rrule: source.recurrence,
          timezone: source.timezone || "UTC",
        },
        arguments:
          p.arguments &&
          typeof p.arguments === "object" &&
          !Array.isArray(p.arguments)
            ? (p.arguments as Record<string, unknown>)
            : {},
        running: (status?.inFlight ?? 0) > 0,
        lastRunAt: status?.lastFire,
        nextRunAt: paused ? undefined : status?.nextFire,
        trouble: paused ? undefined : failing,
        held: status && !paused ? triggerHold(status) : undefined,
        createdAt: record.createdAt,
      },
    ]
  })
}

function runsOf(callable: unknown): PackageJob["runs"] | undefined {
  const path =
    typeof callable === "string"
      ? callable
      : (callable as { ref?: unknown } | undefined)?.ref
  if (typeof path !== "string") return undefined
  if (path.startsWith(`${FUNCTION_KIND}/`))
    return { type: "tool", id: path.slice(FUNCTION_KIND.length + 1) }
  if (path.startsWith(`${AGENT_KIND}/`))
    return { type: "agent", id: path.slice(AGENT_KIND.length + 1) }
  return undefined
}

export const packageName = (id: string): string => packageIdentity(id).name

/** One line on when it runs: "Every 15 minutes, next in 4m". */
export function jobWhenWords(job: PackageJob, now: number): string {
  // Any run of the rule shows the clock its rule leaves out.
  const rhythm = repeatWords(
    job.recurrence,
    job.nextRunAt ?? job.lastRunAt ?? job.createdAt
  )
  if (!job.nextRunAt) return rhythm
  if (instant(job.nextRunAt) <= now) return `${rhythm}, due now`
  const due = dueWords(job.nextRunAt, now, rhythm)
  return due ? `${rhythm}, next ${due}` : rhythm
}

/** The pill beside a title, for what sets a job apart. */
export function jobStatus(
  job: PackageJob
): { label: string; tone: ScheduledTone } | undefined {
  if (job.running) return { label: "Running", tone: "accent" }
  if (job.paused) return { label: "Off", tone: "neutral" }
  if (job.trouble) return { label: "Failing", tone: "bad" }
  if (job.held) return { label: "Waiting", tone: "warn" }
  return undefined
}

/** A package's job never ends and repeats, and no agent scheduled it: a view
 * of what ended, runs once or is an agent's holds none. */
export function filterJobs(
  jobs: PackageJob[],
  view: ScheduledView
): PackageJob[] {
  if (
    view.show === "ended" ||
    view.from === "agents" ||
    view.repeats === "once" ||
    view.agent
  )
    return []
  return jobs.filter(
    (job) =>
      (!view.package || job.package === view.package) &&
      (!view.trouble || Boolean(job.trouble)) &&
      holdsWords(view.q, [
        job.title,
        packageName(job.package),
        job.runs.type === "agent"
          ? agentName(job.runs.id)
          : toolName(job.runs.id),
      ])
  )
}

/** Those with a next run first, then those whose next run nobody knows, then
 * those that are off. */
const turn = (job: PackageJob): number =>
  job.paused ? 2 : job.nextRunAt ? 0 : 1

const byName = (a: PackageJob, b: PackageJob): number =>
  a.title.localeCompare(b.title)

const COMPARE: Record<Sort, (a: PackageJob, b: PackageJob) => number> = {
  next: (a, b) =>
    turn(a) - turn(b) || instant(a.nextRunAt) - instant(b.nextRunAt),
  last: (a, b) => instant(b.lastRunAt) - instant(a.lastRunAt),
  newest: (a, b) => instant(b.createdAt) - instant(a.createdAt),
  name: byName,
}

export function sortJobs(jobs: PackageJob[], sort: Sort): PackageJob[] {
  return [...jobs].sort(
    (a, b) => COMPARE[sort](a, b) || byName(a, b) || a.id.localeCompare(b.id)
  )
}
