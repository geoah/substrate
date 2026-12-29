/** A kind's DISPLAY name — "Calendar event series", "People", "Channels".
 * The kind's declared `label:` wins where it declares one (decision 0117);
 * otherwise the name is built from the compound lowercase word its
 * declaration names it by (`names.singular`: `calendareventseries`,
 * `person`).
 *
 * UI-only, and only ever a label: a display name is never sent to the API and
 * never stands where a kind is identified. The identifier is always the full
 * reference `<authority>/<package>/<name>` (record 0101). */

import {
  ACRONYMS,
  displayWord,
  kindNameWords,
  pluralWord,
  PROPER_NAMES,
  splitWords,
} from "@substrate/chat"

import { splitKind } from "@/lib/api/http"
import type { KindInfo, KindLabel } from "@/lib/api/types"

/** The declared labels of the registry this console last read, by kind
 * reference, so a surface that holds only a reference (a record's `kind`, a
 * favorite, a History row) names the kind as its declaration does. Filled
 * from the registry read; replaced whole on every read, so a label a kind
 * drops is dropped here too. */
let declaredLabels: ReadonlyMap<string, KindLabel> = new Map()

/** Remember the registry's declared labels (`fetchKinds` calls this). */
export function rememberKindLabels(kinds: readonly KindInfo[]): void {
  declaredLabels = new Map(
    kinds.flatMap((k) => (k.label ? [[k.identity, k.label] as const] : []))
  )
}

/** The kind's declared label: off the registry entry, else off the last
 * registry read for a full reference. */
export function declaredLabel(kind: KindInfo | string): KindLabel | undefined {
  if (typeof kind !== "string")
    return kind.label ?? declaredLabels.get(kind.identity)
  return declaredLabels.get(kind)
}

/** Every word a display name spells in capitals on purpose — "LLM",
 * "WHOOP" — so a reader that lowers shouting knows to leave them. */
export const KEPT_CAPITALS: ReadonlySet<string> = new Set(
  [...Object.values(ACRONYMS), ...Object.values(PROPER_NAMES)].filter(
    (w) => w === w.toUpperCase()
  )
)

/** A package's (or a provider's) own word as a heading: "Tasks", "LLM",
 * "Google". A compound word splits as a kind name does. */
export function packageDisplayName(pkg: string): string {
  const parts = splitWords(pkg) ?? [pkg]
  return capitalise(parts.map(displayWord).join(" "))
}

function capitalise(text: string): string {
  return text ? text[0].toUpperCase() + text.slice(1) : text
}

/** The kind's own lowercase name, from a registry entry or a reference. */
function nameOf(kind: KindInfo | string): string {
  if (typeof kind === "string") return splitKind(kind).name
  const names = kind.definition?.names as Record<string, unknown> | undefined
  const singular = names?.singular
  if (typeof singular === "string" && singular) return singular
  return kind.name || splitKind(kind.identity).name
}

/** "Calendar event series", "Gmail thread", "Person", "Channel". */
export function displayName(kind: KindInfo | string): string {
  const label = declaredLabel(kind)
  if (label) return label.singular
  return capitalise(kindNameWords(nameOf(kind)).singular)
}

/** "Calendar event series", "Gmail threads", "People". The last word is the
 * one that takes the plural, except in an "X of Y" name, where X does
 * ("Codes of conduct"). */
export function displayPlural(kind: KindInfo | string): string {
  const label = declaredLabel(kind)
  if (label) return label.plural
  // An empty reference names no kind (an any-kind reference before one is
  // chosen): there is no word to take the plural.
  const name = nameOf(kind)
  return name ? capitalise(kindNameWords(name).plural) : ""
}

/** What a record with no title is called: "Untitled person",
 * "Untitled gmail thread", "Untitled API key". Never its id. */
export function untitled(kind: KindInfo | string): string {
  return `Untitled ${lowerFirst(displayName(kind))}`
}

/** A display name inside a sentence: the first letter down unless it opens
 * with a word that keeps its casing ("Calendar events" → "calendar events";
 * "API keys", "Gmail threads" and "Apple Health accounts" stay). */
export function lowerFirst(name: string): string {
  const first = name.split(" ")[0]
  const proper = Object.values(PROPER_NAMES).some((p) =>
    [p, pluralWord(p)].some((w) => name === w || name.startsWith(`${w} `))
  )
  if (proper || /[A-Z]/.test(first.slice(1))) return name
  return name.charAt(0).toLowerCase() + name.slice(1)
}
