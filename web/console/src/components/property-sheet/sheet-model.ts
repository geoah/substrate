/** The property sheet's pure decisions: how each row is edited, what one
 * edit writes, which icon a property wears, and which values take a block. */

import {
  AlignLeftIcon,
  AtSignIcon,
  BanknoteIcon,
  BracesIcon,
  CalendarIcon,
  CheckSquareIcon,
  CircleDotIcon,
  ClockIcon,
  FileIcon,
  GlobeIcon,
  HashIcon,
  LinkIcon,
  ListIcon,
  LockIcon,
  PhoneIcon,
  RepeatIcon,
  RulerIcon,
  TagIcon,
  TypeIcon,
  type LucideIcon,
} from "lucide-react"

import { kindGlyph } from "@/lib/kind-glyph"
import { moneyText } from "@/lib/money"
import { toFieldValue, type FormField, type FormValue } from "@/lib/record-form"
import {
  TO_ANY,
  elementSpec,
  emptyContainer,
  parseValue,
  type PropSpec,
} from "@/lib/record-schema"
import { formatQuantityText } from "@/lib/units"

/** How a row is edited: on its own line, from a list that drops under it,
 * or in a panel that takes the row's full width. */
export function editStyle(field: FormField): "line" | "pop" | "panel" {
  // Files are uploaded from a panel, never typed as digests on the line.
  if (field.spec.kind === "blobref") return "panel"
  switch (field.control) {
    case "text":
    case "number":
    case "datetime":
    case "secret":
    case "prose":
      return "line"
    case "select":
    case "state":
      return "pop"
    case "reference":
      return field.spec.to && field.spec.to !== TO_ANY ? "line" : "panel"
    default:
      return "panel"
  }
}

/** Structural equality, blind to key order: a stored reference's link data
 * comes back in whatever order the server serialized it, and the form writes
 * the pointer first. */
const same = (a: unknown, b: unknown) =>
  JSON.stringify(sorted(a ?? null)) === JSON.stringify(sorted(b ?? null))

function sorted(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sorted)
  if (value && typeof value === "object") {
    return Object.fromEntries(
      Object.keys(value)
        .sort()
        .map((k) => [k, sorted((value as Record<string, unknown>)[k])])
    )
  }
  return value
}

/** The one write, from a control's value: the property and nothing else, or
 * `null` to empty it. Answers `undefined` when there is nothing to send. */
export function propertyWrite(
  field: FormField,
  stored: unknown,
  next: FormValue
): { properties?: Record<string, unknown>; error?: string } {
  const submitted = toFieldValue(field, next)
  if (submitted.error) return { error: submitted.error }
  if (submitted.value === undefined || submitted.value === null) {
    if (stored === undefined || stored === null) return {}
    if (field.control === "secret") return {}
    // An emptied container is a claim ("none"), not an absence: null would
    // delete the property and let its sources refill it. Releasing to the
    // sources is the ownership chip's explicit act, never a side effect.
    const empty = emptyContainer(field.spec)
    if (empty !== undefined) {
      return same(stored, empty) ? {} : { properties: { [field.name]: empty } }
    }
    return { properties: { [field.name]: null } }
  }
  if (field.control !== "secret" && same(normalize(stored), submitted.value)) {
    return {}
  }
  return { properties: { [field.name]: submitted.value } }
}

/** Turns the write an editor makes for its own value (the value, or `null`
 * to take it out) into the write of the property that holds it: a value
 * inside a structured property is written as the whole property. */
export type Lift = (value: unknown) => {
  properties?: Record<string, unknown>
  error?: string
}

/** A write for `name`, lifted into its holder's write where it has one. */
export function liftWrite(
  write: { properties?: Record<string, unknown>; error?: string },
  name: string,
  lift?: Lift
): { properties?: Record<string, unknown>; error?: string } {
  if (!lift || write.error || !write.properties) return write
  return lift(write.properties[name])
}

/** The one write a list editor makes: the whole list, each item checked
 * against the element's datatype ALONE (the list's own parse splits on lines,
 * which would cut a multi-line item into several). An item saved as the text
 * it was seeded with keeps its stored value exactly, spaces and lines and all;
 * only an item emptied of everything is dropped. An emptied list is a claim
 * ("none") and writes `[]`, as `propertyWrite` does; an absent list left empty
 * writes nothing. Items are taken as typed, never split on commas: a phone
 * number or a name may carry one. */
export function listWrite(
  field: FormField,
  stored: unknown,
  items: readonly string[]
): { properties?: Record<string, unknown>; error?: string } {
  const element = elementSpec(field.spec)
  // The stored items by the text the editor seeded, so an untouched item is
  // recognized wherever a move left it.
  const untouched = new Map<string, unknown[]>()
  if (Array.isArray(stored)) {
    listItems(stored, element).forEach((text, i) => {
      untouched.set(text, [...(untouched.get(text) ?? []), stored[i]])
    })
  }
  const values: unknown[] = []
  for (const [i, item] of items.entries()) {
    const held = untouched.get(item)
    if (held?.length) {
      values.push(held.shift())
      continue
    }
    if (!item.trim()) continue
    const parsed = parseValue(field.units, element, item)
    // Numbered as the editor labels its boxes.
    if (parsed.error) return { error: `Item ${i + 1}: ${parsed.error}` }
    if (parsed.value !== undefined) values.push(parsed.value)
  }
  if (!values.length && (stored === undefined || stored === null)) return {}
  if (same(stored, values)) return {}
  return { properties: { [field.name]: values } }
}

/** A stored list's items as the strings a list editor holds. Money and
 * quantity items are held as their exact text (`19.99 EUR`, `72.5 kg`), which
 * the element's parse reads back to the same value. */
export function listItems(stored: unknown, item?: PropSpec): string[] {
  if (!Array.isArray(stored)) return []
  return stored.map((v) => {
    if (item?.kind === "money" && moneyText(v)) return moneyText(v)
    if (item?.kind === "quantity" && formatQuantityText(v)) {
      return formatQuantityText(v)
    }
    return typeof v === "object" && v !== null ? JSON.stringify(v) : String(v)
  })
}

/** A stored reference is served as `{ref}` and written as the path; compare
 * like with like. */
function normalize(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(normalize)
  if (
    value &&
    typeof value === "object" &&
    "ref" in value &&
    Object.keys(value).length === 1
  ) {
    return value.ref
  }
  return value
}

const TYPE_ICONS: Record<string, LucideIcon> = {
  state: CircleDotIcon,
  datetime: CalendarIcon,
  date: CalendarIcon,
  duration: ClockIcon,
  email: AtSignIcon,
  url: LinkIcon,
  phone: PhoneIcon,
  timezone: GlobeIcon,
  recurrence: RepeatIcon,
  markdown: AlignLeftIcon,
  text: AlignLeftIcon,
  json: BracesIcon,
  object: BracesIcon,
  secret: LockIcon,
  bool: CheckSquareIcon,
  boolean: CheckSquareIcon,
  int: HashIcon,
  integer: HashIcon,
  number: HashIcon,
  float: HashIcon,
  decimal: HashIcon,
  money: BanknoteIcon,
  quantity: RulerIcon,
  blobref: FileIcon,
}

/** A property's icon: a reference wears its target kind's own glyph icon, an
 * enum a tag, everything else its datatype's. */
export function propertyIcon(spec: PropSpec): { icon: LucideIcon } {
  if (spec.kind === "reference") {
    return {
      icon: spec.to && spec.to !== TO_ANY ? kindGlyph(spec.to).icon : LinkIcon,
    }
  }
  if (spec.values?.length) return { icon: TagIcon }
  if (spec.keyed) return { icon: BracesIcon }
  return {
    icon: TYPE_ICONS[spec.kind] ?? (spec.repeated ? ListIcon : TypeIcon),
  }
}

/** How a list's items read: short tokens (addresses, numbers, enum values,
 * tags) as chips that wrap inside the value's column, and anything a reader
 * reads rather than scans (records, links, prose, longer strings) one per
 * line. */
export function repeatedLayout(
  item: PropSpec,
  values: readonly unknown[]
): "chips" | "lines" {
  if (item.kind === "reference" || item.kind === "url") return "lines"
  if (item.kind === "blobref") return "lines"
  if (item.kind === "markdown" || item.kind === "text") return "lines"
  if (item.values?.length) return "chips"
  if (item.kind === "email" || item.kind === "phone") return "chips"
  if (item.kind === "money" || item.kind === "quantity") return "chips"
  return values.every(
    (v) =>
      (typeof v === "string" && v.length <= CHIP_MAX && !v.includes("\n")) ||
      typeof v === "number" ||
      typeof v === "boolean"
  )
    ? "chips"
    : "lines"
}

/** The longest string that still reads as a chip. */
const CHIP_MAX = 32

/** Whether a value renders as a block under its row rather than on the
 * row's line. */
export function isBlockValue(spec: PropSpec, value: unknown): boolean {
  if (value === undefined || value === null) return false
  if (spec.kind === "reference" && !spec.repeated) return false
  if (spec.keyed) return true
  if (spec.kind === "object" || spec.kind === "json") return true
  if (spec.repeated) {
    const item = elementSpec(spec)
    if (item.kind === "object" || item.kind === "json") return true
    return (
      Array.isArray(value) &&
      value.length > 1 &&
      repeatedLayout(item, value) === "lines"
    )
  }
  return false
}
