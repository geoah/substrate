/** Display formatting for substrate data: relative timestamps for table
 * temporality, compact absolute stamps for detail contexts, and the flat
 * rendering of a property value into a table cell. */

import { readReference } from "@/lib/api/types"
import { isMoney, moneyText } from "@/lib/money"
import type { UnitReader } from "@/lib/unit-reader"
import { isQuantity } from "@/lib/units"
import { splitRecordPath } from "@/lib/record-path"

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

/** A JSON scalar as text: a string as itself, a number or a boolean as
 * `String` spells it. Anything else (absent, null, an object, a list) is
 * `fallback`, so a malformed value never reaches the page as
 * "[object Object]". */
export function scalarText(value: unknown, fallback = ""): string {
  if (typeof value === "string") return value
  if (typeof value === "number" || typeof value === "boolean")
    return String(value)
  return fallback
}

/** `3m ago` / `2h ago` / `5d ago`, falling to a date once it stops being
 * recent. Future stamps read `in …` (calendar events legitimately are). */
export function relativeTime(iso: string, now = Date.now()): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const delta = now - t
  const abs = Math.abs(delta)
  if (abs < MINUTE) return delta >= 0 ? "just now" : "in <1m"
  const phrase = (n: number, unit: string) =>
    delta >= 0 ? `${n}${unit} ago` : `in ${n}${unit}`
  if (abs < HOUR) return phrase(Math.floor(abs / MINUTE), "m")
  if (abs < DAY) return phrase(Math.floor(abs / HOUR), "h")
  if (abs < 14 * DAY) return phrase(Math.floor(abs / DAY), "d")
  return shortDate(iso)
}

/** `2026-08-04` — table-cell temporal voice, LOCAL calendar day (a stamp
 * late at night must not read as tomorrow). */
export function shortDate(iso: string): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const d = new Date(t)
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const MONTHS = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
]

/** `Aug 6, 01:10` — the table datetime voice, local timezone; the year joins
 * only once it differs (`Aug 6 2025, 01:10`). Callers put the wire ISO on
 * `title` so hover always shows the original value. */
export function tableDateTime(iso: string, now = Date.now()): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const d = new Date(t)
  const pad = (n: number) => String(n).padStart(2, "0")
  const day = `${MONTHS[d.getMonth()]} ${d.getDate()}`
  const year =
    d.getFullYear() === new Date(now).getFullYear() ? "" : ` ${d.getFullYear()}`
  return `${day}${year}, ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** The change table's stamp: the clock with seconds, which orders rows
 * inside a burst, and the day before it on the first row of each local day
 * (`Today, 13:04:52`, `Sep 25, 09:30:00`), so a page reads each date once.
 * `previous` is the row above's stamp, absent on the first row. */
export function feedStamp(
  iso: string,
  previous: string | undefined,
  now = Date.now()
): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const clock = shortTime(iso, true)
  if (previous && shortDate(previous) === shortDate(iso)) return clock
  const d = new Date(t)
  const today = new Date(now)
  const yesterday = new Date(now)
  yesterday.setDate(yesterday.getDate() - 1)
  const day = shortDate(iso)
  const word =
    day === shortDate(today.toISOString())
      ? "Today"
      : day === shortDate(yesterday.toISOString())
        ? "Yesterday"
        : `${MONTHS[d.getMonth()]} ${d.getDate()}${
            d.getFullYear() === today.getFullYear() ? "" : ` ${d.getFullYear()}`
          }`
  return `${word}, ${clock}`
}

/** `2026-08-04 13:04` — detail-context stamp, minutes are enough. */
export function shortDateTime(iso: string): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const d = new Date(t)
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** `13:04` — time-of-day voice for the changelog's tight ranges; the date is
 * the surrounding context's job. Seconds join in when the caller orders
 * within a burst (`13:04:52`). */
export function shortTime(iso: string, withSeconds = false): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const d = new Date(t)
  const pad = (n: number) => String(n).padStart(2, "0")
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  return withSeconds ? `${hm}:${pad(d.getSeconds())}` : hm
}

/** When something at most a few days ahead happens, to end a sentence with:
 * `10:00`, `10:00 tomorrow`, `10:00 on Dec 24`, local timezone. */
export function timeAhead(at: number, now = Date.now()): string {
  const when = new Date(at)
  const clock = shortTime(when.toISOString())
  const tomorrow = new Date(now)
  if (when.toDateString() === tomorrow.toDateString()) return clock
  tomorrow.setDate(tomorrow.getDate() + 1)
  return when.toDateString() === tomorrow.toDateString()
    ? `${clock} tomorrow`
    : `${clock} on ${MONTHS[when.getMonth()]} ${when.getDate()}`
}

/** A stored reference — the referent's record PATH — read back as the id it
 * names, or "" when the value is not a path. A cell repeating the whole
 * `<kind>/<id>` says the column's own kind back at the reader, so the surfaces
 * that KNOW a property is a reference call this instead of `cellValue`: the
 * datatype is what tells a path from a string that merely has slashes in it. */
export function referenceID(value: unknown): string {
  // Either value shape: the flat path, or the `{ref, …}` object a reference
  // that declares link data stores.
  const held = readReference(value)
  return held ? (splitRecordPath(held.path)?.id ?? "") : ""
}

/** A reference PROPERTY's value in a cell: the id it names, and a repeated one
 * joined the way `cellValue` joins a list. */
export function referenceCell(value: unknown): string {
  if (Array.isArray(value)) {
    return value.map(referenceID).filter(Boolean).join(", ")
  }
  return referenceID(value)
}

/** The reference objects a value carries, or `undefined` when it carries
 * none: one `{ref}` object, or an array where every element is one. A surface
 * with NO declaration to read (a `type: json` value, so a change request's
 * `diff`) asks this before it renders the value as data.
 *
 * OBJECT SHAPE ONLY, and the path must split. `readReference` also reads the
 * authored string shorthand, which only a declaration can tell from an
 * ordinary string: undeclared, every slashed string in a JSON blob would
 * linkify. */
export function referenceObjects(value: unknown): unknown[] | undefined {
  const many = Array.isArray(value) ? value : [value]
  if (!many.length) return undefined
  const referential = many.every((one) => {
    if (!one || typeof one !== "object" || Array.isArray(one)) return false
    const held = readReference(one)
    return Boolean(held && splitRecordPath(held.path))
  })
  return referential ? many : undefined
}

/** One property value flattened into a cell: arrays join, objects summarize,
 * scalars pass through. The cell truncates; this only has to be honest. A
 * value in exactly the money shape reads as its exact text (`19.99 EUR`),
 * which is what those three members say whatever declared them, and one in
 * exactly the quantity shape as its title form (`37 °C`), which reads the
 * same in every locale. */
export function cellValue(units: UnitReader, value: unknown): string {
  if (value === null || value === undefined) return ""
  if (Array.isArray(value))
    return value.map((v) => cellValue(units, v)).join(", ")
  if (isMoney(value)) return moneyText(value)
  if (isQuantity(value)) return units.format(value)
  if (typeof value === "object") {
    const keys = Object.keys(value)
    return keys.length ? `{${keys.join(", ")}}` : "{}"
  }
  return scalarText(value)
}

/** The row's display name: the title property when a source set one, else
 * nothing — the caller falls back to the id in the data voice. */
export function recordTitle(properties: Record<string, unknown>): string {
  const title = properties.title
  return typeof title === "string" ? cleanTitle(title) : ""
}

/** A derived title without the separator an empty template token left
 * behind: `{decision}: {winner} + {loser}` with no decision yet renders
 * ": Grace Hopper + Grace B. Hopper", which reads as "Grace Hopper + Grace B.
 * Hopper". A separator is only dropped at an edge and beside a space, so
 * "C++" keeps its pluses. */
export function cleanTitle(title: string): string {
  return title
    .replace(/^\s*[:·—–+-](\s+|$)/, "")
    .replace(/(^|\s+)[:·—–+-]\s*$/, "")
    .trim()
}
