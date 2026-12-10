import type { SubstrateRecord } from "@substrate/client"

/** A record as a program reads it: flat, so `books.rows.name` plucks a
 * column. `ref` is `<kind>/<id>`, what a reference property takes. */
export interface Row {
  id: string
  kind: string
  ref: string
  title: string
  version: number
  createdAt?: string
  updatedAt?: string
  [property: string]: unknown
}

// A property never takes one of these names on a row: `ref` and `kind` are
// what a reference and a write are built from, and a kind that declares a
// property of the same name must not break them.
const OWN = new Set(["id", "kind", "ref", "version", "createdAt", "updatedAt"])

/** `{ref}` as the server serves a reference, or undefined. */
export function refOf(value: unknown): string | undefined {
  if (
    value &&
    typeof value === "object" &&
    !Array.isArray(value) &&
    typeof (value as { ref?: unknown }).ref === "string"
  )
    return (value as { ref: string }).ref
  return undefined
}

/** One record as a row. A reference property named in `expand` is its
 * record's row, from the page's `included`; any other, and one whose record
 * is gone, stays `{ref}`. */
export function toRow(
  record: SubstrateRecord,
  expand: ReadonlySet<string> = new Set(),
  included: Record<string, SubstrateRecord> = {},
  propertiesOf?: (
    kind: string
  ) => Readonly<Record<string, { type: string }>> | undefined
): Row {
  const properties = record.properties ?? {}
  const title =
    typeof record.title === "string"
      ? record.title
      : typeof properties.title === "string"
        ? properties.title
        : ""
  const row: Row = {
    id: record.id,
    kind: record.kind,
    ref: `${record.kind}/${record.id}`,
    title,
    version: record.version,
  }
  if (record.createdAt) row.createdAt = record.createdAt
  if (record.updatedAt) row.updatedAt = record.updatedAt
  const joined = (value: unknown): unknown => {
    const ref = refOf(value)
    const target = ref ? included[ref] : undefined
    if (!target) return value
    const expandedRow = toRow(target)
    const types = propertiesOf?.(target.kind)
    return types ? withNumbers(expandedRow, types) : expandedRow
  }
  for (const [name, value] of Object.entries(properties)) {
    if (OWN.has(name) || name === "title") continue
    row[name] = !expand.has(name)
      ? value
      : Array.isArray(value)
        ? value.map(joined)
        : joined(value)
  }
  return row
}

const DURATION =
  /^(-)?P(?:(\d+(?:\.\d+)?)W)?(?:(\d+(?:\.\d+)?)D)?(?:T(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?)?$/

/** An ISO 8601 duration as the server stores one (weeks, days, hours,
 * minutes, seconds; a day is 24 hours), in seconds. */
function seconds(value: unknown): number | undefined {
  if (typeof value !== "string") return undefined
  const m = DURATION.exec(value)
  if (!m || value === "P" || value === "-P" || value.endsWith("T"))
    return undefined
  const sign = m[1] === "-" ? -1 : 1
  const [w = 0, d = 0, h = 0, min = 0, sec = 0] = m
    .slice(2)
    .map((part) => (part ? Number(part) : 0))
  return sign * (w * 604_800 + d * 86_400 + h * 3600 + min * 60 + sec)
}

const exponents = new Map<string, number>()

/** How many decimal places a currency's main unit has: 2 for most, 0 for
 * the yen. */
function exponent(currency: string): number {
  let digits = exponents.get(currency)
  if (digits === undefined) {
    try {
      digits =
        new Intl.NumberFormat("en", {
          style: "currency",
          currency,
        }).resolvedOptions().maximumFractionDigits ?? 2
    } catch {
      digits = 2
    }
    exponents.set(currency, digits)
  }
  return digits
}

function finite(n: number): number | undefined {
  return Number.isFinite(n) ? n : undefined
}

/** The plain number a value of this type denotes, where it is not one
 * already: a `decimal`'s digits, a `money`'s amount in the currency's main
 * unit, a `quantity`'s value in its own unit, a `duration` in seconds. */
function plainNumber(type: string, value: unknown): number | undefined {
  if (value === null || value === undefined) return undefined
  if (type === "decimal")
    return typeof value === "string" && value.trim() !== ""
      ? finite(Number(value))
      : undefined
  if (type === "duration") return seconds(value)
  if (typeof value !== "object" || Array.isArray(value)) return undefined
  const held = value as Record<string, unknown>
  if (type === "money") {
    if (typeof held.amount !== "number" || typeof held.currency !== "string")
      return undefined
    return finite(held.amount / 10 ** exponent(held.currency))
  }
  if (type === "quantity")
    return (typeof held.value === "string" && held.value.trim() !== "") ||
      typeof held.value === "number"
      ? finite(Number(held.value))
      : undefined
  return undefined
}

/** Adds, for every `decimal`, `money`, `quantity` and `duration` property
 * a row holds, the same value as a plain number under `<name>Number`, so a
 * program can add, average and chart it. A program has no way to read a
 * number out of `"PT7H30M"` or `{amount, currency}` itself. */
export function withNumbers(
  row: Row,
  types: Readonly<Record<string, { type: string }>>
): Row {
  for (const [name, declared] of Object.entries(types)) {
    const key = `${name}Number`
    if (Object.hasOwn(row, key) || Object.hasOwn(types, key)) continue
    const n = plainNumber(declared.type, row[name])
    if (n !== undefined) row[key] = n
  }
  return row
}
