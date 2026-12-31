/** What agents put off (`core/scheduledaction`): work an agent scheduled with
 * its `schedule` tool, to do once later or again and again. The engine alone
 * starts, repeats and ends it. This says in words what will happen, when, and
 * how it last went, and narrows, orders and groups the list; `now` is always
 * an argument. */

import { agentName, sinceWords, threadSubject } from "@/lib/agent-chat"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { relativeTime, shortTime, tableDateTime } from "@/lib/format"
import { listWords, refId } from "@/lib/tools"

/** The states the engine still acts on, and those it is through with. */
export const ACTIVE_STATES = ["scheduled", "running"] as const
export const ENDED_STATES = ["done", "skipped", "failed", "canceled"] as const

export type ScheduledState =
  (typeof ACTIVE_STATES)[number] | (typeof ENDED_STATES)[number]

export interface Recurrence {
  rrule: string
  /** The zone the rule's days and hours are read in; UTC without one. */
  timezone: string
  /** Whichever ends it first: the schedule's own end, or its rule's. */
  until?: string
  maxRuns?: number
}

/** What a run does: ask an agent something, or change one record. */
export type ScheduledWork =
  | { type: "ask"; agent: string; prompt: string }
  | {
      type: "change"
      /** The record's path, `<kind>/<id>`. */
      target: string
      removes: boolean
      properties: Record<string, unknown>
    }

export interface ScheduledAction {
  id: string
  version: number
  title: string
  state: ScheduledState
  /** Held until somebody resumes it. A run under way still finishes. */
  paused: boolean
  runAt: string
  recurrence?: Recurrence
  /** A run whose time went by, and the next one's with it, is left out
   * instead of made late. */
  skipsMissed: boolean
  /** The agent that scheduled it. */
  agent: string
  /** The chat it was scheduled in. */
  chat?: string
  /** The path of the record it is about. */
  subject?: string
  stopsWithSubject: boolean
  notify: "onfailure" | "always" | "silent"
  work?: ScheduledWork
  runs: number
  /** When its time last came. Whether it ran then, `ranLast` says. */
  lastRunAt?: string
  lastOutcome: string
  lastError: string
  /** The chat its last run had. */
  lastChat?: string
  createdAt: string
  updatedAt: string
}

/** How many of these schedules are held to one of `tokens`: the engine fails
 * one whose token has ended, for good. */
export function heldToTokens(
  records: SubstrateRecord[],
  tokens: ReadonlySet<string>
): number {
  return records.filter((record) => {
    const held = object(record.properties.heldTo)?.tokens
    return (
      Array.isArray(held) && held.some((ref) => tokens.has(refId(ref) ?? ""))
    )
  }).length
}

const text = (value: unknown): string =>
  typeof value === "string" ? value.trim() : ""

const object = (value: unknown): Record<string, unknown> | undefined =>
  value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined

const TITLE_LENGTH = 80

function firstLine(words: string): string {
  const line = words.split("\n", 1)[0].trim()
  return line.length > TITLE_LENGTH
    ? line.slice(0, TITLE_LENGTH - 1).trimEnd() + "…"
    : line
}

function workOf(value: unknown): ScheduledWork | undefined {
  const action = object(value)
  const followup = object(action?.followup)
  if (followup)
    return {
      type: "ask",
      agent: text(followup.agent),
      prompt: text(followup.prompt),
    }
  const patch = object(action?.patch)
  if (!patch) return undefined
  return {
    type: "change",
    target: text(patch.target),
    removes: patch.op === "delete",
    properties: object(object(patch.diff)?.properties) ?? {},
  }
}

function titleOf(label: string, work: ScheduledWork | undefined): string {
  if (label) return label
  if (work?.type === "ask" && work.prompt) return firstLine(work.prompt)
  if (work?.type === "change")
    return work.removes ? "Delete a record" : "Change a record"
  return "Scheduled work"
}

/** The parts of a rule by their names. */
function ruleParts(rrule: string): Map<string, string> {
  const parts = new Map<string, string>()
  for (const piece of rrule.replace(/^RRULE:/i, "").split(";")) {
    const [key, value] = piece.split("=")
    if (key && value !== undefined)
      parts.set(key.trim().toUpperCase(), value.trim())
  }
  return parts
}

/** A rule's last instant, `20270131T100000Z` or a day alone, which the engine
 * reads in UTC. */
function ruleUntil(value = ""): string {
  const [, y, m, d, time] =
    /^(\d{4})(\d\d)(\d\d)(?:T(\d{6})Z?)?$/i.exec(value) ?? []
  if (!y) return ""
  const [hh, mm, ss] = (time ?? "000000").match(/\d\d/g) ?? []
  return `${y}-${m}-${d}T${hh}:${mm}:${ss}Z`
}

function recurrenceOf(value: unknown): Recurrence | undefined {
  const recurrence = object(value)
  const rrule = text(recurrence?.rrule)
  if (!rrule) return undefined
  const parts = ruleParts(rrule)
  const [until] = [text(recurrence?.until), ruleUntil(parts.get("UNTIL"))]
    .filter(Boolean)
    .sort((a, b) => Date.parse(a) - Date.parse(b))
  const [maxRuns] = [Number(recurrence?.maxRuns), Number(parts.get("COUNT"))]
    .filter((runs) => runs > 0)
    .sort((a, b) => a - b)
  // A rule that ends with its first run repeats nothing.
  if (maxRuns === 1) return undefined
  return {
    rrule,
    timezone: text(recurrence?.timezone) || "UTC",
    until,
    maxRuns,
  }
}

export function scheduledAction(record: SubstrateRecord): ScheduledAction {
  const p = record.properties
  const state = (text(p.state) || "scheduled") as ScheduledState
  const work = workOf(p.action)
  const notify = text(p.notifyPolicy)
  const lastOutcome = text(p.lastOutcome)
  return {
    id: record.id,
    version: record.version,
    title: titleOf(text(p.label), work),
    state,
    paused: isActive({ state }) && p.enabled === false,
    runAt: text(p.runAt),
    recurrence: recurrenceOf(p.recurrence),
    skipsMissed: object(p.recurrence)?.missed === "skip",
    agent: refId(p.createdByAgent) ?? "",
    chat: refId(p.originThread),
    subject: readReference(p.subject)?.path,
    stopsWithSubject: object(p.stopWhen)?.subjectClosed === true,
    notify: notify === "always" || notify === "silent" ? notify : "onfailure",
    work,
    runs: typeof p.runs === "number" ? p.runs : 0,
    lastRunAt: text(p.lastRunAt) || undefined,
    lastOutcome,
    lastError: text(p.lastError),
    // One that had no chat leaves an earlier run's on the record.
    lastChat: /^(done$|followup_)/.test(lastOutcome)
      ? refId(p.lastThread)
      : undefined,
    createdAt: record.createdAt,
    updatedAt: record.updatedAt,
  }
}

export const isActive = (action: Pick<ScheduledAction, "state">): boolean =>
  action.state === "scheduled" || action.state === "running"

// ── how often ───────────────────────────────────────────────────────────────

const WEEK: Record<string, string> = {
  MO: "Monday",
  TU: "Tuesday",
  WE: "Wednesday",
  TH: "Thursday",
  FR: "Friday",
  SA: "Saturday",
  SU: "Sunday",
}
const WORKDAYS = "MO,TU,WE,TH,FR"
const MONTHS = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
]
const UNITS: Record<string, [string, string]> = {
  MINUTELY: ["minute", "minutes"],
  HOURLY: ["hour", "hours"],
  DAILY: ["day", "days"],
  WEEKLY: ["week", "weeks"],
  MONTHLY: ["month", "months"],
  YEARLY: ["year", "years"],
}
const PLACES: Record<string, string> = {
  "1": "first",
  "2": "second",
  "3": "third",
  "4": "fourth",
  "5": "fifth",
  "-1": "last",
}

/** The parts of a rule the words below say, those `endWords` says, and those
 * that change nothing a reader would notice. */
const SAID = new Set([
  "FREQ",
  "INTERVAL",
  "BYDAY",
  "BYHOUR",
  "BYMINUTE",
  "BYSECOND",
  "BYMONTHDAY",
  "BYMONTH",
  "WKST",
  "COUNT",
  "UNTIL",
])

function ordinal(n: number): string {
  const tens = n % 100
  if (tens >= 11 && tens <= 13) return `${n}th`
  return `${n}${["th", "st", "nd", "rd"][n % 10] ?? "th"}`
}

interface ZonedInstant {
  weekday: string
  day: number
  month: string
  clock: string
}

/** An instant's day and time as a zone's calendar and clock show them, the
 * reader's own without one. Undefined for an instant that is none, or a zone
 * this browser does not know. */
function zoned(iso: string, timeZone?: string): ZonedInstant | undefined {
  const at = Date.parse(iso)
  if (Number.isNaN(at)) return undefined
  try {
    const parts = new Map(
      new Intl.DateTimeFormat("en-GB", {
        timeZone,
        weekday: "long",
        day: "numeric",
        month: "long",
        hour: "2-digit",
        minute: "2-digit",
        hourCycle: "h23",
      })
        .formatToParts(at)
        .map((part) => [part.type, part.value])
    )
    return {
      weekday: parts.get("weekday") ?? "",
      day: Number(parts.get("day")),
      month: parts.get("month") ?? "",
      clock: `${parts.get("hour") ?? ""}:${parts.get("minute") ?? ""}`,
    }
  } catch {
    return undefined
  }
}

/** A zone's name where its clock differs from the reader's at an instant:
 * "New York time", "UTC". Empty where the two agree. */
function zoneWords(iso: string, timezone: string): string {
  const there = zoned(iso, timezone)
  const here = zoned(iso)
  if (!there || !here) return ""
  if (there.clock === here.clock && there.day === here.day) return ""
  if (/^(Etc\/)?(UTC|GMT)$/i.test(timezone)) return "UTC"
  const city = timezone.split("/").at(-1) ?? timezone
  return `${city.replaceAll("_", " ")} time`
}

const values = (parts: Map<string, string>, key: string): string[] =>
  parts
    .get(key)
    ?.split(",")
    .map((value) => value.trim().toUpperCase())
    .filter(Boolean) ?? []

function weekdayWords(days: string[]): string | undefined {
  if (days.some((day) => !WEEK[day])) return undefined
  const sorted = Object.keys(WEEK).filter((day) => days.includes(day))
  if (sorted.length === 7) return "day"
  if (sorted.join() === WORKDAYS) return "weekday"
  return listWords(sorted.map((day) => WEEK[day]))
}

/** "the first Monday" for `1MO`, "the last Friday" for `-1FR`. */
function placedDay(days: string[]): string | undefined {
  if (days.length !== 1) return undefined
  const [, place, day] = /^([+-]?\d+)([A-Z]{2})$/.exec(days[0]) ?? []
  const word = PLACES[String(Number(place))]
  return word && WEEK[day] ? `the ${word} ${WEEK[day]}` : undefined
}

/** "the 1st and 15th", "the last day"; the first run's day for a rule that
 * names none. */
function placedDate(monthDays: string[], first: number): string | undefined {
  const days = monthDays.length ? monthDays.map(Number) : [first]
  if (days.length === 1 && days[0] === -1) return "the last day"
  if (days.some((day) => !Number.isInteger(day) || day < 1)) return undefined
  return `the ${listWords(days.map(ordinal))}`
}

/** The times of day a rule names, else the one its next run has. */
function clockWords(
  hours: string[],
  minutes: string[],
  next: ZonedInstant
): string | undefined {
  if (!hours.length && !minutes.length) return next.clock
  // Several minutes in several hours is a grid, not a list of times.
  if (!hours.length || minutes.length > 1) return undefined
  const minute = minutes[0] ?? next.clock.split(":")[1]
  if (![...hours, minute].every((part) => /^\d{1,2}$/.test(part)))
    return undefined
  return listWords(
    hours
      .map(Number)
      .sort((a, b) => a - b)
      .map((h) => `${String(h).padStart(2, "0")}:${minute.padStart(2, "0")}`)
  )
}

/** The minutes of every hour a rule names: "Every hour" for one, "Every 15
 * minutes" for some that are evenly apart. */
function minutesWords(minutes: string[]): string | undefined {
  if (minutes.length === 1) return "Every hour"
  const at = minutes.map(Number).sort((a, b) => a - b)
  const apart = 60 / at.length
  return at.every((minute, i) => minute === at[0] + i * apart)
    ? `Every ${apart} minutes`
    : undefined
}

/** The most times of a day that are named one by one. */
const NAMED_TIMES = 6

/** How often a schedule runs, in words: "Every weekday at 09:00", "Every 2
 * weeks on Monday at 18:30", "Every month on the first Monday at 08:00". What
 * a rule leaves to its first run (the day, the time) is read off `runAt`. A
 * rule these words would get wrong reads "Repeats", never something close to
 * it: the next run beside it is always exact. */
export function repeatWords(recurrence: Recurrence, runAt: string): string {
  const unsaid = "Repeats"
  const parts = ruleParts(recurrence.rrule)
  const freq = parts.get("FREQ")?.toUpperCase() ?? ""
  const unit = UNITS[freq]
  const interval = Number(parts.get("INTERVAL") ?? "1")
  if (
    !unit ||
    !Number.isInteger(interval) ||
    interval < 1 ||
    [...parts.keys()].some((key) => !SAID.has(key)) ||
    values(parts, "BYSECOND").length > 1
  )
    return unsaid
  const every =
    interval === 1 ? `Every ${unit[0]}` : `Every ${interval} ${unit[1]}`

  const days = values(parts, "BYDAY")
  const monthDays = values(parts, "BYMONTHDAY")
  const months = values(parts, "BYMONTH")
  const hours = values(parts, "BYHOUR")
  const minutes = values(parts, "BYMINUTE")
  if (freq === "MINUTELY" || freq === "HOURLY") {
    if ([days, monthDays, months, hours].some((by) => by.length)) return unsaid
    if (!minutes.length) return every
    return freq === "HOURLY" && interval === 1
      ? (minutesWords(minutes) ?? unsaid)
      : unsaid
  }

  // Without the zone the rule's clock is nobody's.
  const next = zoned(runAt, recurrence.timezone)
  if (!next) return unsaid
  const clock = clockWords(hours, minutes, next)
  if (!clock) return unsaid
  const zone = zoneWords(runAt, recurrence.timezone)
  const at = `at ${clock}${zone && ` (${zone})`}`

  if (freq === "DAILY" || freq === "WEEKLY") {
    if (monthDays.length || months.length) return unsaid
    if (freq === "DAILY" && !days.length)
      return interval === 1 && hours.length > NAMED_TIMES
        ? `${hours.length} times a day`
        : `${every} ${at}`
    const named = days.length ? weekdayWords(days) : next.weekday
    if (!named) return unsaid
    if (interval === 1) return `Every ${named} ${at}`
    // Every other day that is also a Monday, or every day of every other
    // week, are rules nobody means.
    return freq === "DAILY" || named === "day"
      ? unsaid
      : `${every} on ${named === "weekday" ? "weekdays" : named} ${at}`
  }
  if (freq === "MONTHLY") {
    if (months.length || (days.length && monthDays.length)) return unsaid
    const on = days.length ? placedDay(days) : placedDate(monthDays, next.day)
    return on ? `${every} on ${on} ${at}` : unsaid
  }
  if (days.length || months.length > 1 || monthDays.length > 1) return unsaid
  // A day of the month with no month is one of every month.
  if (monthDays.length && !months.length) return unsaid
  const month = months.length ? MONTHS[Number(months[0]) - 1] : next.month
  const day = monthDays.length ? Number(monthDays[0]) : next.day
  return month && day > 0 ? `${every} on ${month} ${day} ${at}` : unsaid
}

// ── when ────────────────────────────────────────────────────────────────────

const HOUR = 3_600_000
const DAY = 24 * HOUR

/** The day an instant falls on, by the reader's calendar: "today",
 * "tomorrow", "on Monday" within the week, "on January 12" beyond it. */
function onDay(iso: string, now: number): string {
  const then = new Date(iso)
  const day = new Date(now)
  if (then.toDateString() === day.toDateString()) return "today"
  day.setDate(day.getDate() + 1)
  if (then.toDateString() === day.toDateString()) return "tomorrow"
  return then.getTime() - now < 6 * DAY
    ? `on ${zoned(iso)?.weekday}`
    : `on ${MONTHS[then.getMonth()]} ${then.getDate()}`
}

/** When the next run is due: "in 12m", "tomorrow at 09:00", "on Monday at
 * 09:00", or only the day where the words before it end in that clock. */
export function dueWords(runAt: string, now: number, before = ""): string {
  const at = Date.parse(runAt)
  if (Number.isNaN(at)) return ""
  if (at - now < HOUR) return relativeTime(runAt, now)
  const clock = `at ${shortTime(runAt)}`
  const day = onDay(runAt, now)
  return before.endsWith(` ${clock}`) ? day : `${day} ${clock}`
}

/** One line on when it runs: "Every weekday at 09:00, next tomorrow", "Once,
 * on Monday at 14:00", "Every day at 09:00, ended 3d ago". */
export function whenWords(action: ScheduledAction, now: number): string {
  const rhythm = action.recurrence
    ? repeatWords(action.recurrence, action.runAt)
    : "Once"
  if (!isActive(action)) {
    // One stopped by hand, or cut short, ended then and not when it was last
    // due.
    const ended =
      action.state === "canceled" || action.lastOutcome === "interrupted"
        ? action.updatedAt
        : (action.lastRunAt ?? action.updatedAt)
    const ago = sinceWords(ended, now)
    return action.recurrence ? `${rhythm}, ended ${ago}` : `${rhythm}, ${ago}`
  }
  if (action.state === "running")
    return action.paused && action.recurrence
      ? `${rhythm}, paused after this run`
      : rhythm
  const overdue = Date.parse(action.runAt) <= now
  if (action.paused) {
    if (action.recurrence) return rhythm
    return overdue
      ? `${rhythm}, was due ${relativeTime(action.runAt, now)}`
      : `${rhythm}, ${dueWords(action.runAt, now)}`
  }
  if (overdue) return `${rhythm}, due now`
  const due = dueWords(action.runAt, now, rhythm)
  if (!due) return rhythm
  return action.recurrence ? `${rhythm}, next ${due}` : `${rhythm}, ${due}`
}

/** What resuming a paused one does right away, where its time went by while
 * it was held. */
export function resumeWords(
  action: ScheduledAction,
  now: number
): string | undefined {
  if (!action.paused || action.state === "running") return undefined
  if (Date.parse(action.runAt) > now) return undefined
  // Whether the next time went by too is the rule's to say, and the engine
  // alone reads those.
  return action.skipsMissed
    ? "Its time has passed, so resuming it may run it at once."
    : "Its time has passed, so it runs as soon as you resume it."
}

/** What ends a schedule by itself, one sentence each. */
export function endWords(action: ScheduledAction, now: number): string[] {
  const words: string[] = []
  const { maxRuns, until } = action.recurrence ?? {}
  if (maxRuns)
    words.push(
      `After ${maxRuns} runs` + (action.runs ? `, ${action.runs} so far` : "")
    )
  if (until) words.push(`After ${tableDateTime(until, now)}`)
  if (action.stopsWithSubject) words.push("When its record is closed")
  return words
}

/** What its chat is told. */
export const REPORT_WORDS: Record<ScheduledAction["notify"], string> = {
  onfailure: "Its chat is told when a run fails",
  always: "Its chat is told after every run",
  silent: "Its chat is not told",
}

// ── how it goes ─────────────────────────────────────────────────────────────

/** Outcomes that did no work and are no failure: a condition of the schedule
 * itself was not met, or what it was about is gone. */
const SKIPS: Record<string, string> = {
  missedSkipped: "Skipped, because its time had passed",
  preconditionUnmet: "Skipped, because its condition wasn’t met",
  subjectGone: "Skipped, because its record is gone",
  targetGone: "Ended, because its record is gone",
  subjectDeleted: "Ended, because its record is gone",
  subjectClosed: "Ended, because its record was closed",
}

const CUT_SHORT = "Cut short, most likely by a server restart"

const FAILURES: Record<string, string> = {
  permissionHeld: "Held back, because its agent lost a permission it needs",
  permissionDenied: "Refused, because its agent may not change this record",
  forbiddenKind: "Refused, because no schedule may change this record",
  policyRefused: "Refused by one of your rules",
  authRevoked: "Refused, because the access it ran with is gone",
  interrupted: CUT_SHORT,
  agentMissing: "Failed, because the agent it asks is gone",
  patchFailed: "The change couldn’t be saved",
  followupFailed: "The agent couldn’t be started",
  followup_error: "The agent’s run failed",
  followup_overbudget: "The agent reached its limit before it was done",
  followup_stopped: "The agent was stopped before it was done",
}

/** Whether it ran when it was last due: one that was skipped or held back did
 * not, though the time is on its record all the same. */
export const ranLast = (action: ScheduledAction): boolean =>
  !SKIPS[action.lastOutcome] && action.lastOutcome !== "permissionHeld"

/** The request behind a change that one of the owner's rules sent to them. */
export function gatedRequest(action: ScheduledAction): string | undefined {
  return action.lastOutcome.startsWith("gated:")
    ? action.lastOutcome.slice("gated:".length) || undefined
    : undefined
}

/** Whether something went wrong that a person may want to look at: it failed
 * for good, or its last run did and it goes on. An outcome these lists do not
 * know counts where it left an error. */
export function hasTrouble(action: ScheduledAction): boolean {
  if (action.state === "failed") return true
  const outcome = action.lastOutcome
  if (SKIPS[outcome]) return false
  return Boolean(FAILURES[outcome] || action.lastError)
}

/** How the last run went, where there is more to say than that it did its
 * work. */
export function outcomeWords(action: ScheduledAction): string {
  const outcome = action.lastOutcome
  if (gatedRequest(action)) return "Suggested a change for you to decide"
  // It is done once more, which is no failure yet, unless somebody holds or
  // stopped it.
  if (outcome === "rerun")
    return isActive(action) && !action.paused
      ? `${CUT_SHORT}, so it runs again`
      : CUT_SHORT
  return (
    SKIPS[outcome] ??
    FAILURES[outcome] ??
    (hasTrouble(action) ? "The last run failed" : "")
  )
}

export type ScheduledTone = "ok" | "warn" | "bad" | "neutral" | "accent"

/** The pill beside a title, for what sets a schedule apart. One that waits
 * for its time as planned has none: the line under its title says when. */
export function scheduledStatus(
  action: ScheduledAction
): { label: string; tone: ScheduledTone } | undefined {
  switch (action.state) {
    case "running":
      return { label: "Running", tone: "accent" }
    case "done":
      // It is through with its runs, however the last one went.
      return hasTrouble(action)
        ? { label: "Last run failed", tone: "bad" }
        : { label: "Done", tone: "ok" }
    case "skipped":
      return {
        label: SKIPS[action.lastOutcome]?.startsWith("Ended")
          ? "Ended"
          : "Skipped",
        tone: "neutral",
      }
    case "failed":
      return { label: "Failed", tone: "bad" }
    case "canceled":
      return { label: "Stopped", tone: "neutral" }
    default:
      if (action.paused)
        return {
          label: "Paused",
          tone: action.lastOutcome === "permissionHeld" ? "warn" : "neutral",
        }
      return hasTrouble(action)
        ? { label: "Last run failed", tone: "bad" }
        : undefined
  }
}

// ── the list ────────────────────────────────────────────────────────────────

export const SHOWS = ["active", "ended", "all"] as const
export const REPEATS = ["any", "repeating", "once"] as const
export const GROUPS = ["none", "chat", "agent"] as const
export const SOURCES = ["any", "agents", "packages"] as const
export const SORTS = ["next", "last", "newest", "name"] as const

export type Show = (typeof SHOWS)[number]
export type Repeats = (typeof REPEATS)[number]
export type Group = (typeof GROUPS)[number]
export type Sort = (typeof SORTS)[number]
export type Source = (typeof SOURCES)[number]

/** What the reader chose to see of the list. */
export interface ScheduledView {
  show: Show
  /** What agents put off, or what packages run on a schedule. */
  from: Source
  repeats: Repeats
  /** The agent that scheduled it; empty for any. */
  agent: string
  /** The package it came with, `<authority>/<package>`; empty for any. */
  package: string
  trouble: boolean
  /** Words to find in a title, a request, or the name of an agent, a chat or
   * a package. */
  q: string
  group: Group
  sort: Sort
}

export const NO_FILTERS = {
  from: "any",
  repeats: "any",
  agent: "",
  package: "",
  trouble: false,
} as const satisfies Partial<ScheduledView>

/** How many filters are on, the words to find aside. */
export const filtersOn = (view: ScheduledView): number =>
  Number(view.from !== "any") +
  Number(view.repeats !== "any") +
  Number(view.agent !== "") +
  Number(view.package !== "") +
  Number(view.trouble)

export function filterScheduled(
  actions: ScheduledAction[],
  view: ScheduledView,
  chatTitle: (action: ScheduledAction) => string | undefined
): ScheduledAction[] {
  if (view.from === "packages" || view.package) return []
  return actions.filter((action) => {
    if (view.show !== "all" && isActive(action) !== (view.show === "active"))
      return false
    if (view.repeats === "repeating" && !action.recurrence) return false
    if (view.repeats === "once" && action.recurrence) return false
    if (view.agent && action.agent !== view.agent) return false
    if (view.trouble && !hasTrouble(action)) return false
    return holdsWords(view.q, [
      action.title,
      action.work?.type === "ask" ? action.work.prompt : "",
      agentName(action.agent),
      chatTitle(action),
    ])
  })
}

/** Whether every word of `q` is in one of the texts. */
export function holdsWords(q: string, texts: (string | undefined)[]): boolean {
  const hay = texts.join("\n").toLowerCase()
  return q
    .toLowerCase()
    .split(/\s+/)
    .every((word) => hay.includes(word))
}

export const instant = (iso: string | undefined): number => {
  const at = Date.parse(iso ?? "")
  return Number.isNaN(at) ? 0 : at
}

/** What runs and is still to come, first: then what is paused, then what has
 * ended. */
function turn(action: ScheduledAction): number {
  if (!isActive(action)) return 2
  return action.paused && action.state !== "running" ? 1 : 0
}

const COMPARE: Record<
  Sort,
  (a: ScheduledAction, b: ScheduledAction) => number
> = {
  next: (a, b) =>
    turn(a) - turn(b) ||
    (isActive(a)
      ? instant(a.runAt) - instant(b.runAt)
      : instant(b.updatedAt) - instant(a.updatedAt)),
  last: (a, b) => instant(b.lastRunAt) - instant(a.lastRunAt),
  newest: (a, b) => instant(b.createdAt) - instant(a.createdAt),
  name: (a, b) => a.title.localeCompare(b.title),
}

export function sortScheduled(
  actions: ScheduledAction[],
  sort: Sort
): ScheduledAction[] {
  return [...actions].sort(
    (a, b) => COMPARE[sort](a, b) || a.id.localeCompare(b.id)
  )
}

export interface ScheduledGroup<T> {
  key: string
  held: T[]
}

/** The list cut into groups, in the order their first rows have. */
export function groupScheduled<T>(
  list: T[],
  keyOf: (one: T) => string
): ScheduledGroup<T>[] {
  const groups = new Map<string, T[]>()
  for (const one of list) {
    const key = keyOf(one)
    const held = groups.get(key)
    if (held) held.push(one)
    else groups.set(key, [one])
  }
  return [...groups].map(([key, held]) => ({ key, held }))
}

/** What the chat a schedule comes from is called. A run nobody asked for in a
 * chat has a thread too, and no title. */
export function originWords(thread: SubstrateRecord): string {
  const subject = threadSubject(thread)
  if (subject) return subject
  const mode = thread.properties.mode
  return mode === undefined || mode === "chat" || mode === "manual"
    ? "Untitled chat"
    : "Automated run"
}
