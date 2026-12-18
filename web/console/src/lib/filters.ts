/** The browse page's filter model: a flat list of `field op value` rows the
 * toolbar renders as full-size controls, serialized two ways — into the URL
 * (shareable views are table stakes) and into the wire's filter grammar.
 *
 * Ops stay small on purpose: `eq` for scalars (comma = membership, `in`),
 * `contains` for repeated properties, `prefix` for starts-with on an
 * identifier-shaped string (an email, a URL, a phone — typed as a trailing
 * `*`, `geo*`), and `match` for free text. `match` is the wire's full-text
 * operator over ONE property's words, in the search grammar: every word must
 * appear (stemmed, any case), `lay*` is a word prefix, `"a phrase"` wants the
 * words adjacent, `-word` excludes one, `a OR b` takes either. It is what a
 * person means when they type into a text filter, so it is the DEFAULT for
 * string, text and markdown properties, and `=value` is how they ask for the
 * exact value instead. The wire's `contains` is jsonb membership on repeated
 * values, NOT substring, so it is only ever reached through `=` on a repeated
 * field. `exists` is whether the property holds a value at all, its value
 * `true` or `false`: a saved view that lists the rows nobody has sorted yet
 * is one. */

import { sessionViewKey } from "@/lib/api/session"
import type { Cond, RecordFilter } from "@/lib/api/types"
import type { DeclaredProperty } from "@/lib/definition"
import { enumLabel } from "@/lib/grid-values"
import { parseMoneyText } from "@/lib/money"
import { stateWord } from "@/lib/state-words"
import type { UnitReader } from "@/lib/unit-reader"
import type { Comparator } from "@/lib/units"

export type FilterOp = "eq" | "contains" | "prefix" | "match" | "exists"

export interface ActiveFilter {
  field: string
  op: FilterOp
  value: string
}

// ── URL codec ───────────────────────────────────────────────────────────────
// One URL token per filter: `field~op~value`, value URI-encoded so it can
// carry anything (including `~`). nuqs stores the token array.

export function encodeFilter(f: ActiveFilter): string {
  return `${f.field}~${f.op}~${encodeURIComponent(f.value)}`
}

export function decodeFilter(token: string): ActiveFilter | null {
  const m =
    typeof token === "string"
      ? token.match(/^([\w.]+)~(eq|contains|prefix|match|exists)~(.*)$/)
      : null
  if (!m) return null
  try {
    const value = decodeURIComponent(m[3])
    if (m[2] === "exists" && value !== "true" && value !== "false") return null
    return { field: m[1], op: m[2] as FilterOp, value }
  } catch {
    return null
  }
}

/** The filter that keeps the rows where a property holds a value, or the
 * rows where it holds none. */
export function existsFilter(field: string, has: boolean): ActiveFilter {
  return { field, op: "exists", value: String(has) }
}

export function decodeFilters(tokens: string[] | null): ActiveFilter[] {
  return (tokens ?? [])
    .map(decodeFilter)
    .filter((f): f is ActiveFilter => f !== null)
}

// ── wire serialization ──────────────────────────────────────────────────────

/** Coerce a text value to the declared kind, so `?filter=` compares like for
 * like (jsonb equality is typed). */
function coerceValue(
  units: UnitReader,
  raw: string,
  prop?: DeclaredProperty
): unknown {
  const kind = prop?.kind
  if (kind === "int" || kind === "float") {
    const n = Number(raw)
    return Number.isFinite(n) ? n : raw
  }
  if (kind === "bool") {
    if (raw === "true") return true
    if (raw === "false") return false
  }
  // Money compares as money, within its currency: `19.99 EUR` is the value
  // {amount: 1999, currency: EUR}, and text that is not one is
  // sent as typed for the server to refuse by name.
  if (kind === "money") return parseMoneyText(raw).value ?? raw
  // A quantity compares as a quantity, converted within the operand's
  // linear component: `155 lb` is the value {value: "155", unit: "lb"}. An
  // operand carries no comparator, so text that is not one plain quantity is
  // sent as typed for the server to refuse by name.
  if (kind === "quantity") {
    const parsed = units.parse(raw).value
    return parsed && !parsed.comparator ? parsed : raw
  }
  return raw
}

const RANGE: Record<Comparator, "lt" | "lte" | "gte" | "gt"> = {
  "<": "lt",
  "<=": "lte",
  ">=": "gte",
  ">": "gt",
}

/** A filter on one quantity typed with a leading comparator (`<155 lb`) is
 * the comparison it names, `lt` {155 [lb_av]}; two of them on one property
 * are a range. Anything else is undefined, and stays an exact value. */
function quantityRange(
  units: UnitReader,
  f: ActiveFilter,
  prop?: DeclaredProperty
): Cond | undefined {
  if (prop?.kind !== "quantity" || prop.repeated || prop.keyed) return undefined
  if (f.op !== "eq") return undefined
  const parsed = units.parse(f.value).value
  if (!parsed?.comparator) return undefined
  const { comparator, ...operand } = parsed
  return { [RANGE[comparator]]: operand }
}

/** Fold the active filters into one wire filter. Comma in an `eq` value means
 * membership (`in`); several rows on one field also fold to `in`. */
export function toRecordFilter(
  units: UnitReader,
  filters: ActiveFilter[],
  props: DeclaredProperty[]
): RecordFilter | undefined {
  if (!filters.length) return undefined
  const properties: Record<string, Cond> = {}
  const eqValues = new Map<string, unknown[]>()
  for (const f of filters) {
    const prop = props.find((p) => p.name === f.field)
    if (f.op === "contains") {
      properties[f.field] = {
        ...properties[f.field],
        contains: coerceValue(units, f.value, prop),
      }
      continue
    }
    if (f.op === "prefix") {
      properties[f.field] = { ...properties[f.field], prefix: f.value }
      continue
    }
    if (f.op === "match") {
      properties[f.field] = { ...properties[f.field], match: f.value }
      continue
    }
    if (f.op === "exists") {
      properties[f.field] = {
        ...properties[f.field],
        exists: f.value === "true",
      }
      continue
    }
    const range = quantityRange(units, f, prop)
    if (range) {
      properties[f.field] = { ...properties[f.field], ...range }
      continue
    }
    const parts = f.value.includes(",")
      ? f.value
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean)
      : [f.value]
    const list = eqValues.get(f.field) ?? []
    for (const part of parts) list.push(coerceValue(units, part, prop))
    eqValues.set(f.field, list)
  }
  for (const [field, values] of eqValues) {
    properties[field] = {
      ...properties[field],
      ...(values.length === 1 ? { eq: values[0] } : { in: values }),
    }
  }
  return { properties }
}

/** The ids a reference filter's comma-joined value names, in order. */
export function splitReferenceIds(value: string): string[] {
  return value
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean)
}

/** The exact-value op a field filters with: repeated properties match
 * item-wise, scalars by equality. A reference is the exception, repeated or
 * not: the engine reads `eq`, `contains` and `in` on a pointer alike
 * (query.go condReference), and `in` is the only form that carries several
 * referents on one property, so a reference takes `eq` and its comma-joined
 * ids fold to `in`, "any of". */
export function opFor(prop?: DeclaredProperty): FilterOp {
  if (prop?.kind === "reference") return "eq"
  return prop?.repeated ? "contains" : "eq"
}

// ── the value editor's grammar ──────────────────────────────────────────────

/** Kinds whose values are words: what a person types against them is a
 * full-text `match`, and `=` asks for the exact value. */
const TEXT_KINDS = new Set(["string", "text", "markdown"])

/** Kinds shaped like identifiers, where a word match means little (an address
 * is one token to the search dictionary) and starts-with is the useful
 * wildcard: a trailing `*` on a scalar is `prefix`. */
const IDENTIFIER_KINDS = new Set(["email", "url", "phone"])

/** Whether typed text on this field is a full-text match. An undeclared
 * field (no property to consult) is text. */
export function canMatch(prop?: DeclaredProperty): boolean {
  return !prop || TEXT_KINDS.has(prop.kind)
}

/** Whether a field's value editor honors the trailing-`*` starts-with
 * wildcard. */
export function canPrefix(prop?: DeclaredProperty): boolean {
  return Boolean(prop && !prop.repeated && IDENTIFIER_KINDS.has(prop.kind))
}

/** What the user typed → the filter it means. On a text field the words are
 * a `match` and a leading `=` means the exact value (`=George` → eq George;
 * on a repeated field, `contains`). On an identifier field a trailing `*` is
 * starts-with (`geo*` → prefix geo). Everything else keeps the field's
 * natural exact op, the character literal. */
export function parseValueInput(
  raw: string,
  prop?: DeclaredProperty
): { op: FilterOp; value: string } {
  if (canMatch(prop)) {
    if (raw.startsWith("=") && raw.length > 1) {
      return { op: opFor(prop), value: raw.slice(1) }
    }
    return { op: "match", value: raw }
  }
  if (canPrefix(prop) && raw.length > 1 && raw.endsWith("*")) {
    return { op: "prefix", value: raw.slice(0, -1) }
  }
  return { op: opFor(prop), value: raw }
}

/** The value as the control (and the editor's draft) shows it, so what reads
 * back is what parseValueInput would take again: a prefix filter wears its
 * trailing `*`, and an exact value on a text field wears its leading `=`. */
export function displayValue(f: ActiveFilter, prop?: DeclaredProperty): string {
  // Whether a value is there is no value to edit: the editor starts empty.
  if (f.op === "exists") return ""
  if (f.op === "prefix") return `${f.value}*`
  if (f.op !== "match" && canMatch(prop)) return `=${f.value}`
  return f.value
}

// ── picked values ───────────────────────────────────────────────────────────

/** Whether a field's values are a declared set the reader picks from rather
 * than types: a state machine's states, an enum's values, a yes or no. */
export function isChoiceField(prop?: DeclaredProperty): boolean {
  if (!prop) return false
  if (prop.kind === "state") return Boolean(prop.states?.length)
  if (prop.kind === "enum") return Boolean(prop.values?.length)
  return prop.kind === "bool"
}

/** Whether a picked filter may hold several values at once. A scalar folds
 * them to `in`, "any of"; a repeated value is matched item-wise by
 * `contains`, which holds one. */
export function picksMany(prop?: DeclaredProperty): boolean {
  return isChoiceField(prop) && prop?.kind !== "bool" && !prop?.repeated
}

/** One picked value in the words the grid shows it in: a state's word, an
 * enum's label, Yes or No. `words` is off for a bar whose "states" are not a
 * record's (the History bar's kinds and actors), which keeps them stored. */
export function choiceWord(
  value: string,
  prop: DeclaredProperty | undefined,
  words: boolean
): string {
  if (prop?.kind === "bool")
    return value === "true" ? "Yes" : value === "false" ? "No" : value
  if (prop?.kind === "enum") return enumLabel(prop, value)
  if (prop?.kind === "state" && words) return stateWord(value)
  return value
}

/** What an applied control says after its field: the picked values in
 * words for a declared set, else the value as the editor takes it. */
export function filterValueText(
  f: ActiveFilter,
  prop: DeclaredProperty | undefined,
  words: boolean
): string {
  if (f.op === "exists")
    return f.value === "true" ? "has a value" : "has no value"
  if (isChoiceField(prop) && f.op !== "match" && f.op !== "prefix")
    return f.value
      .split(",")
      .map((v) => v.trim())
      .filter(Boolean)
      .map((v) => choiceWord(v, prop, words))
      .join(", ")
  return displayValue(f, prop).replaceAll(",", ", ")
}

// ── per-type persistence (localStorage) ─────────────────────────────────────
// The last-used filters and sort survive navigation: a BARE url restores
// them; explicit url params always win (shareable views stay exact).

export interface BrowsePrefs {
  /** Encoded filter tokens (`encodeFilter` output), absent when none. */
  filter?: string[]
  /** `property:dir`, absent when the default sort was in effect. */
  sort?: string
  /** `false` when the reader turned the tree off on a kind that nests by a
   * parent reference; absent otherwise, the tree being the default. */
  nest?: boolean
  /** The property the rows are grouped by; absent when they are not. */
  group?: string
  /** The tab the reader picked last: a saved view's id, or `all`. Absent
   * once they changed something by hand. */
  view?: string
}

function prefsKey(group: string, name: string): string {
  return sessionViewKey(`browse.${group}/${name}`)
}

/** The reader's last view of a collection, or null for a collection this
 * browser never stored one for. An entry with nothing in it is All: the
 * reader chose the collection as it opens, which a default view must not
 * replace (decision record 0229). */
export function loadBrowsePrefs(
  group: string,
  name: string
): BrowsePrefs | null {
  try {
    const raw = localStorage.getItem(prefsKey(group, name))
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== "object" || parsed === null) return null
    const out: BrowsePrefs = {}
    const p = parsed as Record<string, unknown>
    if (
      Array.isArray(p.filter) &&
      p.filter.every((t): t is string => typeof t === "string")
    ) {
      out.filter = p.filter
    }
    if (typeof p.sort === "string" && p.sort) out.sort = p.sort
    if (p.nest === false) out.nest = false
    if (typeof p.group === "string" && p.group) out.group = p.group
    if (typeof p.view === "string" && p.view) out.view = p.view
    return out
  } catch {
    return null
  }
}

/** Persist the view. An all-default view (no filters, default sort, the tree
 * on, no grouping) is stored as an empty entry, not removed, so the next bare
 * address opens on All rather than on a default view. */
export function saveBrowsePrefs(
  group: string,
  name: string,
  prefs: BrowsePrefs
): void {
  try {
    const out: BrowsePrefs = {}
    if (prefs.filter?.length) out.filter = prefs.filter
    if (prefs.sort) out.sort = prefs.sort
    if (prefs.nest === false) out.nest = false
    if (prefs.group) out.group = prefs.group
    if (prefs.view) out.view = prefs.view
    localStorage.setItem(prefsKey(group, name), JSON.stringify(out))
  } catch {
    // Storage full or denied — the URL still carries the view.
  }
}
