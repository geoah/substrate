/** A kind's DISPLAY name — "Calendar event series", "People", "Channels".
 * The kind's declared `label:` wins where it declares one (decision 0117);
 * otherwise the name is built from the compound lowercase word its
 * declaration names it by (`names.singular`: `calendareventseries`,
 * `person`).
 *
 * UI-only, and only ever a label: a display name is never sent to the API and
 * never stands where a kind is identified. The identifier is always the full
 * reference `<authority>/<package>/<name>` (record 0101). */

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

/** The words a kind name is split into. A name that does not split fully
 * into these reads as the raw name, capitalised — a wrong split is worse
 * than none. */
const WORDS = new Set([
  "accessory",
  "account",
  "action",
  "actor",
  "address",
  "advice",
  "agent",
  "alert",
  "allergy",
  "analyte",
  "api",
  "app",
  "appointment",
  "approval",
  "artifact",
  "attachment",
  "authority",
  "automation",
  "balance",
  "batch",
  "blob",
  "block",
  "book",
  "bot",
  "bridge",
  "budget",
  "bundle",
  "calendar",
  "chat",
  "check",
  "client",
  "code",
  "collection",
  "command",
  "comment",
  "communication",
  "condition",
  "conduct",
  "config",
  "connection",
  "console",
  "contact",
  "conversation",
  "conversion",
  "correction",
  "counterparty",
  "credential",
  "cycle",
  "data",
  "database",
  "device",
  "dictation",
  "digest",
  "dispense",
  "document",
  "dossier",
  "drive",
  "ecg",
  "email",
  "encounter",
  "environment",
  "event",
  "export",
  "file",
  "financial",
  "function",
  "gmail",
  "grant",
  "group",
  "health",
  "heart",
  "home",
  "html",
  "id",
  "immunization",
  "ink",
  "institution",
  "instruction",
  "interaction",
  "issue",
  "item",
  "key",
  "kind",
  "lab",
  "label",
  "license",
  "link",
  "list",
  "llm",
  "log",
  "mapping",
  "mark",
  "markup",
  "mcp",
  "medication",
  "memory",
  "merge",
  "message",
  "metric",
  "milestone",
  "mind",
  "model",
  "note",
  "notification",
  "oauth",
  "observation",
  "occurrence",
  "of",
  "organization",
  "override",
  "package",
  "page",
  "patch",
  "patient",
  "person",
  "plan",
  "point",
  "policy",
  "position",
  "preference",
  "preparation",
  "project",
  "property",
  "protect",
  "provider",
  "pull",
  "rate",
  "reaction",
  "reading",
  "receipt",
  "record",
  "recording",
  "recovery",
  "referral",
  "release",
  "reminder",
  "report",
  "repository",
  "request",
  "result",
  "retention",
  "return",
  "review",
  "role",
  "room",
  "routine",
  "rule",
  "run",
  "scene",
  "schedule",
  "scheduled",
  "scratchpad",
  "secret",
  "series",
  "server",
  "session",
  "setting",
  "share",
  "sleep",
  "smart",
  "source",
  "split",
  "state",
  "status",
  "store",
  "symptom",
  "sync",
  "task",
  "team",
  "thread",
  "token",
  "trace",
  "trait",
  "transaction",
  "transcript",
  "trigger",
  "type",
  "unit",
  "urgent",
  "url",
  "user",
  "view",
  "visit",
  "voice",
  "watch",
  "web",
  "workflow",
  "workspace",
  "workout",
])

/** Words that read in capitals wherever a name is shown: "LLM", not "Llm".
 * The one table every display name reads — kind names here, package and
 * provider words through `packageDisplayName`. */
export const ACRONYMS: Readonly<Record<string, string>> = {
  api: "API",
  ecg: "ECG",
  hrv: "HRV",
  html: "HTML",
  id: "ID",
  iq: "IQ",
  json: "JSON",
  llm: "LLM",
  mcp: "MCP",
  oauth: "OAuth",
  url: "URL",
}

/** Names that keep their own casing mid-sentence: the services the shipped
 * providers speak for, spelled as each service spells itself. */
const PROPER: Readonly<Record<string, string>> = {
  applehealth: "Apple Health",
  aqara: "Aqara",
  beeper: "Beeper",
  drive: "Drive",
  github: "GitHub",
  gmail: "Gmail",
  google: "Google",
  homekit: "HomeKit",
  hue: "Hue",
  huecloud: "Hue cloud",
  linear: "Linear",
  matter: "Matter",
  notion: "Notion",
  slack: "Slack",
  switchbot: "SwitchBot",
  synci: "Synci",
  unifi: "UniFi",
  whoop: "WHOOP",
}

/** Every word a display name spells in capitals on purpose — "LLM",
 * "WHOOP" — so a reader that lowers shouting knows to leave them. */
export const KEPT_CAPITALS: ReadonlySet<string> = new Set(
  [...Object.values(ACRONYMS), ...Object.values(PROPER)].filter(
    (w) => w === w.toUpperCase()
  )
)

/** One lowercase word as it is displayed: an acronym in its capitals, any
 * other word as it came. */
export function displayWord(word: string): string {
  const lower = word.toLowerCase()
  return ACRONYMS[lower] ?? PROPER[lower] ?? word
}

/** A package's (or a provider's) own word as a heading: "Tasks", "LLM",
 * "Google". A compound word splits as a kind name does. */
export function packageDisplayName(pkg: string): string {
  const parts = splitWords(pkg) ?? [pkg]
  return capitalise(parts.map(displayWord).join(" "))
}

const LONGEST = Math.max(...[...WORDS].map((w) => w.length))

/** The fewest-words split of `name` into known words, the longer first word
 * winning a tie; undefined when no full split exists. */
export function splitWords(name: string): string[] | undefined {
  const memo = new Map<number, string[] | null>()
  const from = (i: number): string[] | null => {
    if (i === name.length) return []
    const cached = memo.get(i)
    if (cached !== undefined) return cached
    let best: string[] | null = null
    for (let len = Math.min(LONGEST, name.length - i); len > 0; len--) {
      const word = name.slice(i, i + len)
      if (!WORDS.has(word)) continue
      const rest = from(i + len)
      if (rest && (!best || rest.length + 1 < best.length)) {
        best = [word, ...rest]
      }
    }
    memo.set(i, best)
    return best
  }
  return from(0) ?? undefined
}

const IRREGULAR: Record<string, string> = {
  person: "people",
  child: "children",
  series: "series",
  data: "data",
}

/** One English word's plural. */
export function pluralWord(word: string): string {
  const lower = word.toLowerCase()
  const irregular = IRREGULAR[lower]
  if (irregular) return matchCase(word, irregular)
  if (/[^aeiou]y$/.test(lower)) return word.slice(0, -1) + "ies"
  if (/(s|x|z|ch|sh)$/.test(lower)) return word + "es"
  return word + "s"
}

function matchCase(original: string, word: string): string {
  return original[0] === original[0].toUpperCase() ? capitalise(word) : word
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

function words(kind: KindInfo | string): string[] {
  const name = nameOf(kind)
  return (splitWords(name) ?? [name]).map(displayWord)
}

/** "Calendar event series", "Gmail thread", "Person", "Channel". */
export function displayName(kind: KindInfo | string): string {
  const label = declaredLabel(kind)
  if (label) return label.singular
  return capitalise(words(kind).join(" "))
}

/** "Calendar event series", "Gmail threads", "People". The last word is the
 * one that takes the plural, except in an "X of Y" name, where X does
 * ("Codes of conduct"). */
export function displayPlural(kind: KindInfo | string): string {
  const label = declaredLabel(kind)
  if (label) return label.plural
  const parts = words(kind)
  // An empty reference names no kind (an any-kind reference before one is
  // chosen): there is no word to take the plural.
  if (parts.length === 0) return ""
  const of = parts.indexOf("of")
  const at = of > 0 ? of - 1 : parts.length - 1
  parts[at] = pluralWord(parts[at])
  return capitalise(parts.join(" "))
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
  const proper = Object.values(PROPER).some((p) =>
    [p, pluralWord(p)].some((w) => name === w || name.startsWith(`${w} `))
  )
  if (proper || /[A-Z]/.test(first.slice(1))) return name
  return name.charAt(0).toLowerCase() + name.slice(1)
}
