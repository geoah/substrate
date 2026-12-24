/** An agent's runs, read off its `substrate.reamde.dev/llm/thread` rows: a
 * thread is one run (its `mode` says what started it, its `status` how it
 * ended, its tally what it spent), so the agent page's numbers are sums over
 * the rows the page read, never a second source. The limits one run runs
 * under, as the loader reads them. And the write policies that speak for the
 * agent, in words. */

import { threadStartedAt } from "@/lib/agent-chat"
import {
  allowanceFields,
  allowanceMessage,
  type AllowanceLimit,
} from "@/lib/allowance"
import { displayPlural, lowerFirst } from "@/lib/kind-names"
import { nextRunNoticeOf, type TurnView } from "@/lib/api/transcript"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { USD } from "@/lib/money"
import { kindPatternWords } from "@/lib/tools"
import { allowVerbs, policyIdOf, type PolicyOp } from "@/lib/agent-rules"
import {
  turnOutcome,
  waitLeft,
  type SettledRun,
  type TurnOutcome,
} from "@/lib/turn-outcome"

export type RunStatus = "running" | "ok" | "overbudget" | "error" | "stopped"

export function runStatus(thread: SubstrateRecord): RunStatus {
  const status = thread.properties.status
  return status === "running" ||
    status === "overbudget" ||
    status === "error" ||
    status === "stopped"
    ? status
    : "ok"
}

/** Whether a run ended without doing what it was asked. */
export function runFailed(thread: SubstrateRecord): boolean {
  const status = runStatus(thread)
  return status === "error" || status === "overbudget"
}

/** A chat turn that ended before it finished, said for the person reading
 * the chat (`lib/turn-outcome.ts`, the one place its words are chosen). */
export type UnfinishedTurn = TurnOutcome

/** What a thread's record says about how its last turn ended. */
function settledRun(thread: SubstrateRecord): SettledRun {
  const p = thread.properties
  return {
    status: runStatus(thread),
    ...(typeof p.cause === "string" && { cause: p.cause }),
    ...(typeof p.reason === "string" && { reason: p.reason }),
    ...(typeof p.retryAfter === "number" && { retryAfter: p.retryAfter }),
    ...allowanceFields(p),
    ...(typeof p.finishedAt === "string" && { finishedAt: p.finishedAt }),
    ...(typeof p.provider === "string" && { provider: p.provider }),
  }
}

/** How a thread's last turn ended when it didn't finish, as the tone its
 * notice and its pill take; undefined for one still running or one that
 * finished. */
export function unfinishedTone(
  thread: SubstrateRecord
): UnfinishedTurn["tone"] | undefined {
  // By the status, not the cause: a chat list says Failed for every failure,
  // whatever its notice goes on to say about it.
  switch (runStatus(thread)) {
    case "stopped":
      return thread.properties.cause === "shutdown" ||
        reasonLine(thread) === SHUTDOWN_REASON
        ? "warn"
        : "quiet"
    case "overbudget":
      return "warn"
    case "error":
      return "bad"
    default:
      return undefined
  }
}

/** The reason the loop settles a turn the server's shutdown ended with
 * (`reasonShutdown` in internal/engine/agentloop.go), for a thread from
 * before causes. */
const SHUTDOWN_REASON = "stopped: the server shut down during the turn"

/** Why a thread's last turn didn't finish, from its stored `status`,
 * `cause` and `reason`; undefined for one still running or one that
 * finished. */
export function unfinishedTurn(
  thread: SubstrateRecord,
  name: string,
  now: number = Date.now()
): UnfinishedTurn | undefined {
  return turnOutcome(settledRun(thread), name, now)
}

/** The spend limit a settled chat's next run waits at, the thread's `paused`,
 * with the provider the chat runs on; undefined where no limit holds it. The
 * server drops it when it starts the run (decision 0349). */
export function pausedLimit(
  thread: SubstrateRecord
): (AllowanceLimit & { provider?: string }) | undefined {
  const { paused, provider } = thread.properties
  if (!paused || runStatus(thread) === "running") return undefined
  return {
    ...allowanceFields(bag(paused)),
    ...(typeof provider === "string" && { provider }),
  }
}

/** How long past the moment a next run is due a chat still counts on it. The
 * server looks for work to start every two minutes, and a restart takes a
 * few. A run that has not started by then may never, so the chat offers to
 * continue, which the server takes either way. One that a spend limit holds
 * says so itself (`pausedLimit`). */
const NEXT_RUN_GRACE_MS = 5 * 60_000

/** A run that a chat's work goes on in and that has not started. */
export interface NextRunAhead {
  /** It starts at once: the last run reached a limit. */
  soon: boolean
  /** When it may start: after the wait the provider asked for. */
  due: number
  /** When the chat stops counting on it. */
  until: number
}

/** The run a settled chat's work goes on in, from the thread's record and its
 * stored rows in loop order. The server starts one for a row written once the
 * thread had settled, so a thread that settled again since (a stop, a run
 * that failed) awaits none. */
export function nextRunAhead(
  thread: SubstrateRecord,
  rows: SubstrateRecord[],
  now: number
): NextRunAhead | undefined {
  const status = runStatus(thread)
  const { cause, finishedAt, retryAfter } = thread.properties
  if (status === "running") return undefined
  if (status === "stopped" && cause !== "shutdown") return undefined
  const settled =
    typeof finishedAt === "string" ? Date.parse(finishedAt) : Number.NaN
  // Others may follow the row that starts it: a job's end, an approval's
  // outcome. The row and the settle differ by a microsecond, which a Date
  // does not hold.
  const told = rows.slice(
    rows.findLastIndex(
      (row) =>
        row.properties.role !== "system" ||
        !(Date.parse(row.createdAt) >= settled)
    ) + 1
  )
  const starts = told.some(
    ({ properties: { role, content } }) =>
      role === "system" &&
      typeof content === "string" &&
      nextRunNoticeOf({ role, content })
  )
  if (!starts) return undefined
  const due = settled + (typeof retryAfter === "number" ? retryAfter : 0) * 1000
  const until = due + NEXT_RUN_GRACE_MS
  return now < until ? { soon: status === "overbudget", due, until } : undefined
}

/** Whether a call of the chat still works after its turn ended, as a
 * sub-agent's does: stopping the chat ends it. */
export function callStillWorks(turns: TurnView[]): boolean {
  return turns.some((turn) => turn.tools.some((call) => call.job === "working"))
}

/** What a chat says while its next run is awaited. */
export function nextRunComing(ahead: NextRunAhead, now: number): string {
  if (ahead.soon) return "Starting the next run…"
  const minutes = Math.ceil((ahead.due - now) / 60_000)
  return minutes > 2
    ? `The provider asked for a wait. The next run starts in about ${minutes} minutes.`
    : "The next run starts within a few minutes."
}

/** The seconds of a provider's wait a thread's last turn still has to go at
 * `now`; undefined once it is over, or where there is none. */
export function threadWaitLeft(
  thread: SubstrateRecord,
  now: number
): number | undefined {
  return waitLeft(settledRun(thread), now)
}

const MODE_WORDS: Record<string, string> = {
  chat: "A chat",
  manual: "Started by hand",
  call: "Called directly",
  record: "A change to your data",
  schedule: "On a schedule",
  webhook: "A webhook",
  subagent: "Asked by another agent",
  judge: "Reviewing a suggestion",
}

/** What started a run, in words. */
export function runStartWords(thread: SubstrateRecord): string {
  const mode = thread.properties.mode
  return (typeof mode === "string" && MODE_WORDS[mode]) || "A run"
}

/** Whether a run reads as a conversation the chat app opens. */
export function isConversation(thread: SubstrateRecord): boolean {
  const mode = thread.properties.mode
  return mode !== "subagent" && mode !== "judge"
}

export const STATUS_WORDS: Record<RunStatus, string> = {
  running: "Running",
  ok: "Done",
  overbudget: "Ran out of budget",
  error: "Failed",
  stopped: "Stopped",
}

function num(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined
}

export function runTokens(thread: SubstrateRecord): number | undefined {
  return num(thread.properties.totalTokens)
}

export function runCost(thread: SubstrateRecord): number | undefined {
  return num(thread.properties.costUSD)
}

/** Whether a run spent tokens and recorded no cost for them. The loop prices
 * a run by its provider row as the row stood then and writes `costUSD: 0`
 * for a model the row had no price for, so "US$0" beside tokens would read as
 * free. The thread row alone decides: today's pricing and today's sub-agents
 * cannot say what an old run was priced at. Every cost on the agent page is
 * the cost a run RECORDED, a root run's included, which records each
 * sub-agent's spend as that sub-agent's row priced it. */
export function runUnpriced(thread: SubstrateRecord): boolean {
  return (runTokens(thread) ?? 0) > 0 && !((runCost(thread) ?? 0) > 0)
}

export interface RunStats {
  runs: number
  failed: number
  tokens: number
  cost: number
  /** How many runs spent tokens and recorded no cost (`runUnpriced`): the
   * cost is then a floor, not the whole. */
  unpriced: number
}

export function runStats(threads: SubstrateRecord[]): RunStats {
  const stats = {
    runs: threads.length,
    failed: 0,
    tokens: 0,
    cost: 0,
    unpriced: 0,
  }
  for (const thread of threads) {
    if (runFailed(thread)) stats.failed++
    stats.tokens += runTokens(thread) ?? 0
    stats.cost += runCost(thread) ?? 0
    if (runUnpriced(thread)) stats.unpriced++
  }
  return stats
}

/** A token count as a person reads it: "840", "12.3k", "1.2M". */
export function tokenWords(n: number): string {
  if (n < 1000) return String(n)
  if (n < 1_000_000) return `${trim(n / 1000)}k`
  return `${trim(n / 1_000_000)}M`
}

function trim(n: number): string {
  return n >= 100 ? String(Math.round(n)) : n.toFixed(1).replace(/\.0$/, "")
}

/** An estimated cost in US dollars, to the cent, and to the tenth of a cent
 * under one. */
export function costWords(usd: number): string {
  if (usd === 0) return `${USD}0`
  if (usd < 0.001) return `under ${USD}0.001`
  if (usd < 1) return `${USD}${usd.toFixed(3)}`
  return `${USD}${usd.toFixed(2)}`
}

// ── when, how long, and who asked ───────────────────────────────────────────

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

/** When a run started: its `startedAt`, else when its row was made. */
export function runStartedAt(thread: SubstrateRecord): string {
  return threadStartedAt(thread)
}

/** When a run last settled: `finishedAt`, else its start. A failure's time. */
export function runSettledAt(thread: SubstrateRecord): string {
  const end = thread.properties.finishedAt
  return typeof end === "string" && end ? end : runStartedAt(thread)
}

/** How long a run took, from its start to its last settle; undefined while
 * it runs or when a stamp is missing. The thread IS the run, and one that is
 * continued (a chat you came back to, a run resumed by a decision) settles
 * again each time, so its figure spans the wait between too. */
export function runDurationMs(thread: SubstrateRecord): number | undefined {
  if (runStatus(thread) === "running") return undefined
  const end = thread.properties.finishedAt
  if (typeof end !== "string") return undefined
  const ms = Date.parse(end) - Date.parse(runStartedAt(thread))
  return Number.isFinite(ms) && ms >= 0 ? ms : undefined
}

/** Past this a span is not one invocation's working time: an invocation's
 * wall clock is capped at 600 seconds (`vocabulary.MaxAgentDeadlineSec`), and
 * the minute on top covers the settle after it. */
const ONE_INVOCATION_MS = 11 * MINUTE

/** Whether a run's span is longer than any one invocation may work: its
 * thread was continued later, or a restart settled it long after it began.
 * Either way the span is not how long it worked. */
export function runOutlastsInvocation(thread: SubstrateRecord): boolean {
  return (runDurationMs(thread) ?? 0) > ONE_INVOCATION_MS
}

/** A run's length: "0.4s", "12s", "3 min", "2.5 h", "3 days". */
export function durationWords(ms: number): string {
  if (ms < 100) return "under 0.1s"
  if (ms < 10_000) return `${(ms / 1000).toFixed(1)}s`
  if (ms < MINUTE) return `${Math.round(ms / 1000)}s`
  if (ms < HOUR) return `${Math.round(ms / MINUTE)} min`
  if (ms < DAY) return `${trim(ms / HOUR)} h`
  const days = Math.round(ms / DAY)
  return days === 1 ? "1 day" : `${days} days`
}

/** Whether another agent asked for this run. Its tally is its own spend
 * alone; a run nobody asked for (the root of a chain) carries the whole
 * chain's, sub-agents included (`agentLoop.settle`). */
export function askedByAgent(thread: SubstrateRecord): boolean {
  return (
    thread.properties.mode === "subagent" ||
    readReference(thread.properties.parent) !== undefined
  )
}

// ── what it spent, by period ────────────────────────────────────────────────

export interface RunPeriod {
  key: "day" | "week" | "month"
  label: string
  ms: number
}

/** The periods the agent page totals, each ending now. */
export const RUN_PERIODS: RunPeriod[] = [
  { key: "day", label: "Last 24 hours", ms: DAY },
  { key: "week", label: "Last 7 days", ms: 7 * DAY },
  { key: "month", label: "Last 30 days", ms: 30 * DAY },
]

export interface GroupTotals extends RunStats {
  /** Whether every run active in the period was read: false when the read
   * stopped at its bound before reaching the period's start. The counts are
   * then floors. */
  complete: boolean
  /** Whether the tokens and cost are the period's whole spend. False when
   * the counts are floors, or when a run that started before the period
   * went on inside it: part of its spend fell in the period, and a thread's
   * totals cannot say how much. */
  spendComplete: boolean
}

export interface PeriodTotals {
  period: RunPeriod
  /** The runs nobody asked for: each carries its whole chain's spend. */
  started: GroupTotals
  /** The runs another agent asked for: each carries its own spend alone,
   * which the asking agent's run counts too. */
  asked: GroupTotals
}

/** When a run was last active: its row's `updatedAt`, which every settle
 * moves, else when it settled. The key the page's read is ordered by. */
export function runActiveAt(thread: SubstrateRecord): number {
  const updated = Date.parse(thread.updatedAt)
  return Number.isFinite(updated) ? updated : Date.parse(runSettledAt(thread))
}

/** Totals for each period, from the runs one read returned, most recently
 * active first (`agentRunsQueryOptions`). A run belongs to the period it
 * STARTED in, and all it spent since is inside that period, because every
 * period ends now. `truncated` says the read hit its bound, so less recently
 * active runs exist that it did not return; a read that reaches back past a
 * period's start holds every run active in it. The two kinds of run are
 * totalled apart and never summed: a run it started already counts any run
 * it asked for, and this agent may sit twice in one chain. */
export function periodTotals(
  threads: SubstrateRecord[],
  { now = Date.now(), truncated = false } = {}
): PeriodTotals[] {
  let reached = Infinity
  for (const thread of threads) {
    const active = runActiveAt(thread)
    if (Number.isFinite(active)) reached = Math.min(reached, active)
  }
  return RUN_PERIODS.map((period) => {
    const from = now - period.ms
    const complete = !truncated || reached < from
    const group = (runs: SubstrateRecord[]): GroupTotals => {
      const inside: SubstrateRecord[] = []
      let straddled = false
      for (const thread of runs) {
        if (Date.parse(runStartedAt(thread)) >= from) inside.push(thread)
        // A settled run last spent when it settled; any later write to its
        // row (an edit, a migration) moves `updatedAt` and spends nothing.
        else if (
          runStatus(thread) === "running"
            ? runActiveAt(thread) >= from
            : Date.parse(runSettledAt(thread)) >= from
        ) {
          straddled = true
        }
      }
      return {
        ...runStats(inside),
        complete,
        spendComplete: complete && !straddled,
      }
    }
    return {
      period,
      started: group(threads.filter((t) => !askedByAgent(t))),
      asked: group(threads.filter(askedByAgent)),
    }
  })
}

// ── what went wrong ─────────────────────────────────────────────────────────

export interface FailureGroup {
  status: "error" | "overbudget"
  /** The reason's first line, as the loop recorded it; undefined when it
   * recorded none. */
  reason?: string
  count: number
  /** The run that failed this way most recently, by when it settled. */
  latest: SubstrateRecord
}

/** The same refusal as the chat shows, including on the agent's run list. */
export function runReason(thread: SubstrateRecord): string | undefined {
  const { cause, reason } = thread.properties
  if (cause === "allowance_spent")
    return allowanceMessage(allowanceFields(thread.properties))
  return typeof reason === "string" ? reason : undefined
}

function reasonLine(thread: SubstrateRecord): string | undefined {
  const reason = runReason(thread)
  if (!reason) return undefined
  const line = reason.split("\n")[0].trim()
  return line || undefined
}

/** The runs that didn't finish, one group per status and reason, the most
 * frequent first. */
export function failureGroups(threads: SubstrateRecord[]): FailureGroup[] {
  const groups = new Map<string, FailureGroup>()
  for (const thread of threads) {
    if (!runFailed(thread)) continue
    const status = runStatus(thread) as FailureGroup["status"]
    const reason = reasonLine(thread)
    const key = `${status}\n${reason ?? ""}`
    const held = groups.get(key)
    if (!held) {
      groups.set(key, { status, reason, count: 1, latest: thread })
      continue
    }
    held.count++
    if (
      Date.parse(runSettledAt(thread)) > Date.parse(runSettledAt(held.latest))
    ) {
      held.latest = thread
    }
  }
  return [...groups.values()].sort(
    (a, b) =>
      b.count - a.count ||
      Date.parse(runSettledAt(b.latest)) - Date.parse(runSettledAt(a.latest))
  )
}

// ── the limits one run runs under ───────────────────────────────────────────

/** The loader's defaults where a declaration is silent
 * (`vocabulary.DefaultAgentTurns` and the three beside it,
 * `vocabulary.DefaultReadCalls`, `vocabulary.DefaultReadRows`). */
const RUN_BUDGET_DEFAULTS: Record<string, number> = {
  maxTurns: 8,
  maxToolCalls: 32,
  deadlineSeconds: 120,
  depth: 3,
}
const READ_BUDGET_DEFAULTS: Record<string, number> = { calls: 16, rows: 500 }

export interface AgentLimit {
  /** The property path the value lives at on the agent record. */
  path: string[]
  value: number
  /** False where the declaration is silent and the loader's default holds. */
  declared: boolean
}

function bag(value: unknown): Record<string, unknown> {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

/** The limits one run of the agent runs under, as the loader reads them.
 * `depth` only bounds the chain below, so it is listed for an agent that asks
 * sub-agents; the read budgets only for one that may read. */
export function agentLimits(agent: SubstrateRecord): AgentLimit[] {
  const out: AgentLimit[] = []
  const budgets = bag(agent.properties.budgets)
  const asks =
    Array.isArray(agent.properties.subagents) &&
    agent.properties.subagents.length > 0
  for (const [key, fallback] of Object.entries(RUN_BUDGET_DEFAULTS)) {
    if (key === "depth" && !asks) continue
    const held = num(budgets[key])
    out.push({
      path: ["budgets", key],
      value: held ?? fallback,
      declared: held !== undefined,
    })
  }
  const reads = bag(bag(agent.properties.permissions).reads)
  if (Array.isArray(reads.kinds) && reads.kinds.length > 0) {
    const readBudgets = bag(reads.budgets)
    for (const [key, fallback] of Object.entries(READ_BUDGET_DEFAULTS)) {
      const held = num(readBudgets[key])
      out.push({
        path: ["permissions", "reads", "budgets", key],
        value: held ?? fallback,
        declared: held !== undefined,
      })
    }
  }
  return out
}

// ── the daily spend cap ─────────────────────────────────────────────────────

/** The agent's `budgets.spendCentsPerDay`, in US cents, or undefined when it
 * declares no cap. 0 is a cap: it holds every run. */
export function agentSpendCap(agent: SubstrateRecord): number | undefined {
  const cents = num(bag(agent.properties.budgets).spendCentsPerDay)
  return cents !== undefined && cents >= 0 ? cents : undefined
}

/** The cap one agent's runs are held to, whoever's key pays (decision
 * record 0314): the cap the owner's override of its budgets sets, which
 * replaces the declared one, else the cap it declares. */
export type AgentCapInForce =
  | { source: "own"; cents: number }
  | { source: "declared"; cents: number }
  | { source: "none" }

/** The daily cap an `llm/agentoverride` sets, or undefined where it sets none.
 * A value past the kind's maximum, which only an import can store, sets none,
 * as the engine reads it. */
export function budgetSpendCap(
  budget: SubstrateRecord | null | undefined
): number | undefined {
  if (!budget || budget.deletedAt) return undefined
  const cents = num(budget.properties.spendCentsPerDay)
  return cents !== undefined &&
    Number.isInteger(cents) &&
    cents >= 0 &&
    cents <= Number.MAX_SAFE_INTEGER
    ? cents
    : undefined
}

/** The override that holds where several name one agent, as the engine
 * picks it (`engine/spend.go` ownerSpendCaps): the lowest cap, the lower id
 * on a tie. The server keeps one per agent, so several are only history an
 * import folded in. Where none sets a cap, the first by id. */
export function heldBudget(
  budgets: readonly SubstrateRecord[]
): SubstrateRecord | undefined {
  const live = budgets
    .filter((b) => !b.deletedAt)
    .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
  let held: SubstrateRecord | undefined
  for (const b of live) {
    const cents = budgetSpendCap(b)
    if (cents === undefined) continue
    const have = held ? budgetSpendCap(held) : undefined
    if (have === undefined || cents < have) held = b
  }
  return held ?? live[0]
}

/** Which cap holds an agent's runs, read as the engine reads it
 * (`engine/spend.go` agentSpendCap). */
export function agentCapInForce(
  declared: number | undefined,
  budgets: readonly SubstrateRecord[]
): AgentCapInForce {
  const own = budgetSpendCap(heldBudget(budgets))
  if (own !== undefined) return { source: "own", cents: own }
  if (declared !== undefined) return { source: "declared", cents: declared }
  return { source: "none" }
}

export interface CapSpend {
  /** What the runs counted against the cap recorded, in US dollars. */
  usd: number
  /** False when the read stopped before the window began, so a run that
   * finished in it may be missing: the figure is then a floor. */
  complete: boolean
  /** Runs nobody asked for that are going now. The server counts what they
   * have spent so far against the cap; their rows carry it only once they
   * settle. */
  running: number
}

/** What a run cost in each clock hour, as [the hour's start, US dollars]:
 * the thread's `hourlyCost`, or for one that spent nothing since the server
 * keeps it, its whole cost when it last finished (`engine/spend.go`
 * storedHours). */
function hourlyCost(thread: SubstrateRecord): [number, number][] {
  const { hourlyCost: hours, finishedAt } = thread.properties
  if (Array.isArray(hours)) {
    return hours.map((entry) => {
      const { hour, costUSD } = bag(entry)
      return [Date.parse(String(hour)), num(costUSD) ?? 0]
    })
  }
  const at = typeof finishedAt === "string" ? Date.parse(finishedAt) : NaN
  return [[Math.floor(at / HOUR) * HOUR, runCost(thread) ?? 0]]
}

/** What counts against the agent's cap, counted the way the server counts
 * it (`engine/spend.go`): what every run nobody asked for spent in each hour,
 * until the whole hour is over 24 hours old. A run another agent asked for
 * counts against the asking agent's cap, inside that agent's run. */
export function capWindowSpend(
  threads: SubstrateRecord[],
  { now = Date.now(), truncated = false } = {}
): CapSpend {
  // An hour counts whose end is still in the window.
  const from = now - DAY - HOUR
  let reached = Infinity
  let usd = 0
  let running = 0
  for (const thread of threads) {
    const active = runActiveAt(thread)
    if (Number.isFinite(active)) reached = Math.min(reached, active)
    if (askedByAgent(thread)) continue
    if (runStatus(thread) === "running") running++
    for (const [hour, spent] of hourlyCost(thread)) {
      if (hour > from) usd += spent
    }
  }
  return { usd, complete: !truncated || reached < from, running }
}

/** A cap in US cents as US dollars, to the cent: "US$1.50", "US$0.00". */
export function capWords(cents: number): string {
  return `${USD}${centsAsDollars(cents)}`
}

/** Whole cents as "1.50", in integers: a float division misreads a cap near
 * the largest one by a cent, and saving the editor's text would write it. */
function centsAsDollars(cents: number): string {
  const n = BigInt(cents)
  return `${n / 100n}.${String(n % 100n).padStart(2, "0")}`
}

/** The largest cap the engine admits: the largest integer an `int` property
 * holds exactly (`vocabulary.MaxAgentSpendCentsPerDay`). */
export const MAX_SPEND_CAP_CENTS = 2 ** 53 - 1

/** Whether a spend in USD has reached a cap in cents, the way the engine
 * decides it (`engine/spend.go` reachedCap): a float sum's last bits must not
 * leave a run under a cap it has spent, so 0.29 USD reaches 29 cents. */
export function reachedCap(usd: number, cents: number): boolean {
  return usd * 100 >= cents - 1e-9
}

/** The repository's cap as the engine reads its setting: no cap (no record,
 * a deleted one, or no value), a cap in US cents, or a value it cannot read, which holds
 * every agent run until it is a whole number of cents. */
export type RepositorySpendCap =
  | { state: "none" }
  | { state: "set"; cents: number }
  | { state: "unreadable"; value: string }

/** The repository's cap read off its setting record, accepting exactly what
 * the engine's `strconv.ParseInt(value, 10, 64)` does (an optional sign, then
 * digits) and refusing what `parseSpendCents` refuses after it: a value out
 * of int64, below 0 or above the largest cap. "-0" is a cap of 0. */
export function repositorySpendCap(
  setting: SubstrateRecord | null | undefined
): RepositorySpendCap {
  if (setting?.deletedAt) return { state: "none" }
  const value = setting?.properties.value
  if (typeof value !== "string" || value === "") return { state: "none" }
  if (!/^[+-]?\d+$/.test(value)) return { state: "unreadable", value }
  const cents = BigInt(value)
  if (cents < 0n || cents > BigInt(MAX_SPEND_CAP_CENTS)) {
    return { state: "unreadable", value }
  }
  return { state: "set", cents: Number(cents) }
}

/** A cap as typed, in dollars, to whole cents. Blank is refused, so clearing
 * the field never removes a cap by accident; removing one is its own action.
 * A comma is refused rather than guessed at: "1,50" is a dollar and a half in
 * half the world and a hundred and fifty in the other. The engine refuses a
 * negative or fractional number of cents, so a sign or a third decimal is
 * refused here first, in words. */
export function parseCapDollars(
  text: string
): { cents: number } | { error: string } {
  const typed = text.trim().replace(/^(US)?\$\s*/i, "")
  if (typed.startsWith("-")) return { error: "A cap can’t be negative." }
  const m = /^(\d*)(?:\.(\d*))?$/.exec(typed)
  if (!m || (m[1] === "" && !m[2])) {
    return { error: "Type an amount in dollars, like 20 or 12.50." }
  }
  const cents = m[2] ?? ""
  if (cents.length > 2) {
    return { error: "A cap is a whole number of cents: two decimals at most." }
  }
  const total = Number(m[1] || "0") * 100 + Number(cents.padEnd(2, "0"))
  if (!Number.isSafeInteger(total) || total > MAX_SPEND_CAP_CENTS) {
    return { error: "That cap is larger than a substrate can hold." }
  }
  return { cents: total }
}

/** A cap as the editor's text: "20.00", "" for none or an unreadable one. */
export function capInputText(cap: RepositorySpendCap): string {
  return cap.state === "set" ? centsAsDollars(cap.cents) : ""
}

// ── the policies, in words ──────────────────────────────────────────────────

function selectorOf(policy: SubstrateRecord): Record<string, unknown> {
  const held = policy.properties.selector
  return held && typeof held === "object" && !Array.isArray(held)
    ? (held as Record<string, unknown>)
    : {}
}

function strings(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((v): v is string => typeof v === "string")
    : []
}

function kindsWords(kinds: string[]): string {
  if (kinds.length === 0 || kinds.includes("*")) return "anything in your data"
  const words = kinds.map((k) =>
    k.endsWith("/*")
      ? lowerFirst(kindPatternWords(k, displayPlural))
      : lowerFirst(displayPlural(k))
  )
  if (words.length === 1) return words[0]
  return `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`
}

/** One policy as a sentence about the agent: "Asks you before it adds,
 * changes and deletes tasks", "Can't delete people", "Adds and changes
 * tasks without asking". `everyone` says the rule is not this agent's
 * alone. */
export function policySentence(policy: SubstrateRecord): {
  text: string
  tone: "ok" | "warn" | "bad"
  everyone: boolean
  overrides?: string
} {
  const selector = selectorOf(policy)
  const ops = strings(selector.ops).filter((op): op is PolicyOp =>
    ["put", "patch", "delete"].includes(op)
  )
  const verbs = allowVerbs(ops.length ? ops : ["put", "patch", "delete"])
  const what = kindsWords(strings(selector.kinds))
  const everyone = strings(selector.agents).length === 0
  const overrides = policyIdOf(policy.properties.overrides)
  switch (policy.properties.action) {
    case "refuse":
      return { text: `Can’t ${verbs} ${what}`, tone: "bad", everyone }
    case "gate":
      return {
        text: `Asks you before it can ${verbs} ${what}`,
        tone: "warn",
        everyone,
      }
    default:
      return {
        text: `Can ${verbs} ${what} without asking`,
        tone: "ok",
        everyone,
        overrides,
      }
  }
}
