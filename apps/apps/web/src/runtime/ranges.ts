import { ToolRefusal } from "./declarations"
import type { KindDeclaration } from "./declarations"

/** A range of whole days, both included, as `YYYY-MM-DD`. */
export interface DayRange {
  from: string
  to: string
}

const DAY = /^\d{4}-\d{2}-\d{2}$/
const PRESET = /^(\d{1,4})([dwmy])$/

const SPELLING =
  'range takes a preset counted back from today ("7d", "30d", "12m", "1y", "ytd", "mtd", "qtd", "today", "yesterday"), two days as "2026-01-01..2026-01-31", or "all"'

function iso(day: Date): string {
  const y = day.getFullYear()
  const m = String(day.getMonth() + 1).padStart(2, "0")
  const d = String(day.getDate()).padStart(2, "0")
  return `${y}-${m}-${d}`
}

function parse(day: string): Date {
  const [y = 0, m = 1, d = 1] = day.split("-").map(Number)
  return new Date(y, m - 1, d)
}

function plusDays(day: Date, days: number): Date {
  return new Date(day.getFullYear(), day.getMonth(), day.getDate() + days)
}

/** Months before a day, kept within the month it lands in (31 March less
 * one month is the last day of February). */
function minusMonths(day: Date, months: number): Date {
  const first = new Date(day.getFullYear(), day.getMonth() - months, 1)
  const last = new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate()
  return new Date(
    first.getFullYear(),
    first.getMonth(),
    Math.min(day.getDate(), last)
  )
}

function daysIn(range: DayRange): number {
  return (
    Math.round(
      (parse(range.to).getTime() - parse(range.from).getTime()) / 86_400_000
    ) + 1
  )
}

/** What a dashboard's date filter holds, as the days it means on the
 * viewer's own calendar: a preset counted back from today and ending
 * today, or two days. A program cannot read the clock through a query's
 * arguments any other way, so the tool does. `null` is no range at all
 * (`"all"`, or a filter nobody has set). */
export function resolveRange(range: unknown, today: Date): DayRange | null {
  if (range === null || range === undefined || range === "") return null
  if (typeof range !== "string")
    throw new ToolRefusal(`${SPELLING}, not ${JSON.stringify(range)}.`)
  const text = range.trim().toLowerCase()
  if (text === "all") return null
  const end = iso(today)
  if (text === "today") return { from: end, to: end }
  if (text === "yesterday") {
    const day = iso(plusDays(today, -1))
    return { from: day, to: day }
  }
  if (text === "qtd") {
    const month = today.getMonth()
    return {
      from: iso(new Date(today.getFullYear(), month - (month % 3), 1)),
      to: end,
    }
  }
  if (text === "ytd") return { from: `${today.getFullYear()}-01-01`, to: end }
  if (text === "mtd") return { from: `${end.slice(0, 8)}01`, to: end }
  const preset = PRESET.exec(text)
  if (preset) {
    const n = Number(preset[1])
    if (n < 1) throw new ToolRefusal(`${SPELLING}, not "${range}".`)
    const unit = preset[2]
    const start =
      unit === "d"
        ? plusDays(today, 1 - n)
        : unit === "w"
          ? plusDays(today, 1 - 7 * n)
          : plusDays(minusMonths(today, unit === "m" ? n : 12 * n), 1)
    return { from: iso(start), to: end }
  }
  const [a, b, ...rest] = text.split("..")
  if (a && b && rest.length === 0 && DAY.test(a) && DAY.test(b))
    return a <= b ? { from: a, to: b } : { from: b, to: a }
  throw new ToolRefusal(`${SPELLING}, not "${range}".`)
}

/** The same number of days ending the day before a range starts: what
 * "previous period" compares against. */
export function previousRange(range: DayRange): DayRange {
  const to = plusDays(parse(range.from), -1)
  return { from: iso(plusDays(to, 1 - daysIn(range))), to: iso(to) }
}

/** `period` as a query names it: the range itself, `"empty"` when asking for
 * the period before `"all"`, or the one before. */
export function rangeFor(
  range: unknown,
  period: unknown,
  today: Date
): DayRange | "empty" | null {
  const now = resolveRange(range, today)
  if (period === null || period === undefined || period === "") return now
  if (period === "current") return now
  if (period === "previous") return now ? previousRange(now) : "empty"
  throw new ToolRefusal(
    `period takes "current" or "previous", not ${JSON.stringify(period)}.`
  )
}

/** Midnight at the start of a day on the viewer's clock, as an instant
 * with its own offset. */
function startOfDay(day: string): string {
  const at = parse(day)
  const minutes = -at.getTimezoneOffset()
  const sign = minutes < 0 ? "-" : "+"
  const hh = String(Math.floor(Math.abs(minutes) / 60)).padStart(2, "0")
  const mm = String(Math.abs(minutes) % 60).padStart(2, "0")
  return `${day}T00:00:00${sign}${hh}:${mm}`
}

/** Half-open RFC 3339 instants `[gte, lt)` on the viewer's clock covering
 * every day in `range` (`gte` at `from` 00:00, `lt` at `to + 1` 00:00). */
export function rangeInstants(range: DayRange): { gte: string; lt: string } {
  return {
    gte: startOfDay(range.from),
    lt: startOfDay(iso(plusDays(parse(range.to), 1))),
  }
}

/** Half-open RFC 3339 instants `[gte, lt)` at UTC midnight covering
 * every day in `range` (`gte` at `from` 00:00Z, `lt` at `to + 1` 00:00Z). */
export function rangeUtcInstants(range: DayRange): { gte: string; lt: string } {
  return {
    gte: `${range.from}T00:00:00Z`,
    lt: `${iso(plusDays(parse(range.to), 1))}T00:00:00Z`,
  }
}

function startOfDayInZone(day: string, timeZone: string): string | null {
  try {
    // Probe the zone's GMT offset around noon UTC on that day (safe from
    // local midnight DST transitions in almost all zones; refine once if the
    // offset at midnight differs).
    const fmt = new Intl.DateTimeFormat("en-US", {
      timeZone,
      timeZoneName: "longOffset",
    })
    const offsetAt = (ms: number): string | null => {
      const part = fmt
        .formatToParts(new Date(ms))
        .find((p) => p.type === "timeZoneName")?.value
      if (!part) return null
      if (part === "GMT" || part === "UTC") return "Z"
      const m = /^GMT([+-]\d{2}:\d{2})$/.exec(part)
      return m ? m[1] : null
    }
    const utcNoon = Date.parse(`${day}T12:00:00Z`)
    const rough = offsetAt(utcNoon)
    if (!rough) return null
    const midnightMs = Date.parse(`${day}T00:00:00${rough}`)
    const exact = offsetAt(midnightMs) ?? rough
    return `${day}T00:00:00${exact}`
  } catch {
    return null
  }
}

/** Half-open RFC 3339 instants `[gte, lt)` on `timeZone`'s clock covering
 * every day in `range`. */
export function rangeInstantsInZone(
  range: DayRange,
  timeZone: string
): { gte: string; lt: string } {
  if (timeZone === "UTC" || timeZone === "Etc/UTC")
    return rangeUtcInstants(range)
  const gte = startOfDayInZone(range.from, timeZone)
  const lt = startOfDayInZone(iso(plusDays(parse(range.to), 1)), timeZone)
  if (gte && lt) return { gte, lt }
  return rangeInstants(range)
}

/** Whole-day ISO string (`YYYY-MM-DD`) on the local calendar for `today`. */
export function todayIso(today: Date): string {
  return iso(today)
}

/** A range of days as the filter condition on the property that dates a
 * record: whole days for a `date`, instants for a `datetime`. Answers
 * `unknown` for a property the kept declaration lacks, so the caller reads
 * it again. */
export function rangeCondition(
  date: unknown,
  range: DayRange,
  declaration: KindDeclaration
): { name: string; condition: Record<string, string> } | { unknown: string } {
  if (typeof date !== "string" || date === "")
    throw new ToolRefusal(
      "A range needs date: the date or datetime property that says when a record happened."
    )
  const property = Object.hasOwn(declaration.properties, date)
    ? declaration.properties[date]
    : undefined
  if (!property) return { unknown: date }
  if (property.type === "date")
    return { name: date, condition: { gte: range.from, lte: range.to } }
  if (property.type === "datetime")
    return {
      name: date,
      condition: rangeInstants(range),
    }
  throw new ToolRefusal(
    `date takes a date or datetime property, and ${date} is ${property.type}.`
  )
}
