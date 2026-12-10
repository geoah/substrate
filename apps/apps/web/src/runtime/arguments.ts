import type { KindDeclaration, PropertyDeclaration } from "./declarations"
import { ToolRefusal } from "./declarations"
import { refOf } from "./rows"

/** The operators a `where` condition takes, as the filter grammar spells
 * them. */
export const OPERATORS = [
  "eq",
  "in",
  "prefix",
  "match",
  "contains",
  "gt",
  "gte",
  "lt",
  "lte",
  "exists",
] as const

const operatorSet = new Set<string>(OPERATORS)

/** Columns every record has, which `where` and `orderBy` take beside the
 * declared properties. */
const BUILT_IN_ORDER = new Set(["title", "createdAt", "updatedAt"])
const BUILT_IN_FILTER = new Set(["title"])

const TEXT_TYPES = new Set(["string", "text", "markdown"])
const NUMBER_TYPES = new Set(["int", "float"])

export const FIRST_DEFAULT = 100
/** The most rows one query answers: a dashboard counts and groups the
 * rows it reads, so it may ask for more than a page. */
export const FIRST_MAX = 5000
/** The most rows the records route answers in one page. */
export const PAGE_MAX = 500

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value)
}

/** Nothing set: what a filter nobody has filled in sends. */
function isEmpty(value: unknown): boolean {
  return (
    value === null ||
    value === undefined ||
    value === "" ||
    (Array.isArray(value) && value.length === 0)
  )
}

/** A property the kind declares, or a refusal naming the ones it does.
 * `null` asks the caller to read the declaration again first. */
export function propertyOf(
  declaration: KindDeclaration,
  name: string,
  builtIn: ReadonlySet<string>
): PropertyDeclaration | "built-in" | null {
  if (builtIn.has(name)) return "built-in"
  return Object.hasOwn(declaration.properties, name)
    ? declaration.properties[name]
    : null
}

/** One value as a property of this type takes it: a reference as the
 * other record's path (a row, `{ref}` or the path itself), and a number or
 * a boolean from the text a form field holds. */
function coerce(
  value: unknown,
  property: PropertyDeclaration | "built-in",
  name: string
): unknown {
  if (property === "built-in") return value
  if (property.type === "reference") return refOf(value) ?? value
  if (NUMBER_TYPES.has(property.type) && typeof value === "string") {
    const n = Number(value.trim())
    if (value.trim() === "" || Number.isNaN(n))
      throw new ToolRefusal(`${name} takes a number, not "${value}".`)
    return n
  }
  // A decimal is written as its digits: the server refuses a bare number,
  // which may already be rounded. A program's arithmetic gives a number.
  if (
    property.type === "decimal" &&
    typeof value === "number" &&
    Number.isFinite(value)
  )
    return String(value)
  if (property.type === "bool" && typeof value === "string") {
    if (value === "true") return true
    if (value === "false") return false
    throw new ToolRefusal(`${name} takes true or false, not "${value}".`)
  }
  return value
}

function coerceEach(
  value: unknown,
  property: PropertyDeclaration | "built-in",
  name: string
): unknown {
  return Array.isArray(value)
    ? value.map((v) => coerce(v, property, name))
    : coerce(value, property, name)
}

function parseWhereCondition(
  raw: Record<string, unknown>,
  name: string,
  property: PropertyDeclaration | "built-in"
): Record<string, unknown> {
  const condition: Record<string, unknown> = {}
  for (const [op, operand] of Object.entries(raw)) {
    if (!operatorSet.has(op))
      throw new ToolRefusal(
        `where.${name}: ${op} is not an operator; use one of ${OPERATORS.join(", ")}.`
      )
    if (isEmpty(operand)) continue
    condition[op] = operand
  }
  for (const [op, operand] of Object.entries(condition)) {
    if (op === "exists") {
      if (typeof operand !== "boolean")
        throw new ToolRefusal(`where.${name}.exists takes true or false.`)
      continue
    }
    if (op === "in" && !Array.isArray(operand))
      throw new ToolRefusal(`where.${name}.in takes a list.`)
    condition[op] = coerceEach(operand, property, name)
  }
  return condition
}

/** `where` as the filter's `properties` arm: a bare value is `eq`, a bare
 * list is `in`, an object holds operators. An entry nobody has set (null,
 * `""`, `[]`, `{in: []}`) is dropped, so an empty filter shows everything.
 * Answers the arm, or `unknown` naming a property the kept declaration
 * lacks, so the caller reads it again. */
export function whereToFilter(
  where: unknown,
  declaration: KindDeclaration
): { properties: Record<string, unknown> } | { unknown: string } {
  const properties: Record<string, unknown> = {}
  if (where === undefined || where === null) return { properties }
  if (!isPlainObject(where))
    throw new ToolRefusal(
      "where takes an object: one entry per property, such as {status: 'open', pages: {gt: 100}}."
    )
  for (const [name, raw] of Object.entries(where)) {
    if (isEmpty(raw)) continue
    if (isPlainObject(raw) && refOf(raw) === undefined) {
      for (const op of Object.keys(raw)) {
        if (!operatorSet.has(op))
          throw new ToolRefusal(
            `where.${name}: ${op} is not an operator; use one of ${OPERATORS.join(", ")}.`
          )
      }
      if (Object.values(raw).every(isEmpty)) continue
      const property = propertyOf(declaration, name, BUILT_IN_FILTER)
      if (!property) return { unknown: name }
      const condition = parseWhereCondition(raw, name, property)
      if (Object.keys(condition).length) properties[name] = condition
      continue
    }
    const property = propertyOf(declaration, name, BUILT_IN_FILTER)
    if (!property) return { unknown: name }
    properties[name] = Array.isArray(raw)
      ? { in: coerceEach(raw, property, name) }
      : { eq: coerce(raw, property, name) }
  }
  return { properties }
}

function streamScalar(
  value: unknown,
  field: string
): string | number | boolean {
  const ref = refOf(value)
  const v = ref ?? value
  if (
    typeof v === "string" ||
    typeof v === "number" ||
    typeof v === "boolean"
  ) {
    if (typeof v === "number" && !Number.isFinite(v))
      throw new ToolRefusal(`where.${field} takes a finite number.`)
    return v
  }
  throw new ToolRefusal(
    `where.${field} takes a string, number, boolean, or record reference.`
  )
}

/** Stream-property `where` for metric `aggregate_records` queries (no
 * declaration lookup; passes `source`, `about`, `metric`, `channel`,
 * `code`, `statistic` through to the server). */
export function streamWhereToFilter(where: unknown): Record<string, unknown> {
  const properties: Record<string, unknown> = {}
  if (where === undefined || where === null) return properties
  if (!isPlainObject(where))
    throw new ToolRefusal(
      "where takes an object: one entry per stream property, such as {source: '...'}."
    )
  for (const [name, raw] of Object.entries(where)) {
    if (isEmpty(raw)) continue
    if (isPlainObject(raw) && refOf(raw) === undefined) {
      const condition = parseWhereCondition(raw, name, "built-in")
      for (const [op, operand] of Object.entries(condition)) {
        if (op === "in" && Array.isArray(operand))
          condition[op] = operand.map((v: unknown) => streamScalar(v, name))
        else condition[op] = streamScalar(operand, name)
      }
      if (Object.keys(condition).length) properties[name] = condition
      continue
    }
    properties[name] = Array.isArray(raw)
      ? { in: raw.map((v: unknown) => streamScalar(v, name)) }
      : { eq: streamScalar(raw, name) }
  }
  return properties
}

/** `orderBy` as the records route takes it: `"title"`, `"rating:desc"`,
 * `{property, desc}`, or a list of them, joined with commas. Answers
 * undefined for none, or `unknown` naming a property the kept declaration
 * lacks. */
export function orderByParam(
  orderBy: unknown,
  declaration: KindDeclaration
): { orderBy?: string } | { unknown: string } {
  if (isEmpty(orderBy)) return {}
  const items = Array.isArray(orderBy) ? orderBy : [orderBy]
  const terms: string[] = []
  for (const item of items) {
    let name: string
    let desc: boolean
    if (typeof item === "string") {
      const text = item.trim()
      if (!text) continue
      const [n, dir, ...rest] = text.split(":")
      if (rest.length || (dir !== undefined && dir !== "asc" && dir !== "desc"))
        throw new ToolRefusal(
          `orderBy "${item}" is not a property, or a property and :asc or :desc.`
        )
      name = n
      desc = dir === "desc"
    } else if (isPlainObject(item) && typeof item.property === "string") {
      name = item.property
      desc = item.desc === true
    } else {
      throw new ToolRefusal(
        'orderBy takes "property", "property:desc", or a list of them.'
      )
    }
    if (!propertyOf(declaration, name, BUILT_IN_ORDER)) return { unknown: name }
    terms.push(desc ? `${name}:desc` : name)
  }
  return terms.length ? { orderBy: terms.join(",") } : {}
}

/** How many rows: 100 when absent, 5000 at most. */
export function firstParam(first: unknown): number {
  if (isEmpty(first)) return FIRST_DEFAULT
  const n = typeof first === "string" ? Number(first) : first
  if (typeof n !== "number" || !Number.isFinite(n) || n < 1)
    throw new ToolRefusal(
      `first takes a number of rows from 1 to ${FIRST_MAX}.`
    )
  return Math.min(Math.floor(n), FIRST_MAX)
}

/** Parses a string, comma-separated string, or string array into trimmed
 * non-empty names. */
export function nameListParam(value: unknown, usage: string): string[] {
  if (isEmpty(value)) return []
  const items = Array.isArray(value)
    ? value
    : typeof value === "string"
      ? value.split(",")
      : null
  if (!items || items.some((x) => typeof x !== "string"))
    throw new ToolRefusal(usage)
  return (items as string[]).map((s) => s.trim()).filter(Boolean)
}

/** The reference properties whose records come along, as names. */
export function expandNames(expand: unknown): string[] {
  return nameListParam(
    expand,
    "expand takes a reference property's name, or a list of them."
  )
}

/** A write's properties as the server takes them. A reference takes the
 * other row's `ref` (a row and `{ref}` are read for it), a number or a
 * boolean the text a form field holds. A value left empty (null, or `""`
 * where the property is not text) is left out of a create and clears the
 * property in an update. */
export function writeProperties(
  properties: unknown,
  declaration: KindDeclaration,
  mode: "create" | "update"
): Record<string, unknown> {
  if (properties === undefined || properties === null) return {}
  if (!isPlainObject(properties))
    throw new ToolRefusal(
      "properties takes an object of property names to values."
    )
  const out: Record<string, unknown> = {}
  for (const [name, value] of Object.entries(properties)) {
    if (value === undefined) continue
    const property = Object.hasOwn(declaration.properties, name)
      ? declaration.properties[name]
      : undefined
    // An undeclared name goes to the server as written: its refusal names
    // the property in its own words.
    if (!property) {
      out[name] = value
      continue
    }
    const empty =
      value === null ||
      (value === "" && !TEXT_TYPES.has(property.type)) ||
      (Array.isArray(value) && value.length === 0 && mode === "create")
    if (empty) {
      if (mode === "update") out[name] = null
      continue
    }
    out[name] = coerceEach(value, property, name)
  }
  return out
}
