/** The names of kinds and tools are often two words written as one,
 * `calendarevent` and `websearch`. These rules put the words back. The server
 * has the same ones (internal/vocabulary/namewords.go), and `names` in
 * `cases/tool-lines.json` holds both to one list. */

/** The words a name is split into. A name that does not split into them as a
 * whole reads as it is: a wrong split is worse than none. */
export const NAME_WORDS: ReadonlySet<string> = new Set(
  `
  account action actor address advice agent alert allergy analyte api app
  appointment approval artifact attachment authority balance batch blob
  block book bot bridge budget bundle calendar chat check client code
  collection comment communication condition conduct config connection
  console contact conversation conversion correction counterparty credential
  cycle data database device dictation digest dispense document dossier
  drive ecg email encounter environment event export file financial function
  gmail grant group health heart html id immunization ink institution
  instruction interaction issue item key kind lab label license link list
  llm log mapping mark markup mcp medication memory merge message metric
  milestone mind model note notification oauth observation occurrence of
  order organization override package page patch patient person plan point
  policy preference preparation project property provider pull rate reaction
  reading receipt record recording recovery referral release reminder report
  repository request result retention return review role routine rule run
  schedule scheduled scrape scratchpad search secret series server session
  setting share sleep source split state status store symptom sync target task team
  thread token tool trace trait transaction transcript trigger type unit
  urgent url user view visit voice watch web workflow workout workspace
  `
    .trim()
    .split(/\s+/)
)

/** The verbs a tool's name commonly opens with. What follows one needs no word
 * of the list: `listorders` reads "list orders". */
export const NAME_VERBS: readonly string[] = `
  archive classify count create delete export fetch find get import list
  make mark merge save search send set summarize sync tag update
  `
  .trim()
  .split(/\s+/)

/** Words that read in capitals wherever a name is shown: "LLM", not "Llm". */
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
export const PROPER_NAMES: Readonly<Record<string, string>> = {
  applehealth: "Apple Health",
  beeper: "Beeper",
  drive: "Drive",
  github: "GitHub",
  gmail: "Gmail",
  google: "Google",
  linear: "Linear",
  notion: "Notion",
  slack: "Slack",
  synci: "Synci",
  whoop: "WHOOP",
}

/** The plurals no rule makes. */
export const IRREGULAR_PLURALS: Readonly<Record<string, string>> = {
  child: "children",
  data: "data",
  person: "people",
  series: "series",
}

/** One word as it is displayed: an acronym in its capitals, a service as it
 * spells itself, any other word as it came. */
export function displayWord(word: string): string {
  const lower = word.toLowerCase()
  return ACRONYMS[lower] ?? PROPER_NAMES[lower] ?? word
}

/** One English word's plural. A plural of the list stays as it is. */
export function pluralWord(word: string): string {
  const lower = word.toLowerCase()
  const irregular = IRREGULAR_PLURALS[lower]
  if (irregular) return word === lower ? irregular : capitalized(irregular)
  if (!NAME_WORDS.has(lower) && known(lower)) return word
  if (/[^aeiou]y$/.test(lower)) return word.slice(0, -1) + "ies"
  return word + (/(s|x|z|ch|sh)$/.test(lower) ? "es" : "s")
}

/** Whether a word, or the word it is the plural of, is on the list. */
function known(word: string): boolean {
  if (NAME_WORDS.has(word)) return true
  return (
    [
      ["ies", "y"],
      ["es", ""],
      ["s", ""],
    ] as const
  ).some(([end, back]) => {
    const stem = word.endsWith(end) ? word.slice(0, -end.length) + back : ""
    return NAME_WORDS.has(stem) && pluralWord(stem) === word
  })
}

/** The fewest known words that make up the whole of `name`, the longer first
 * word winning a tie; undefined when there are none. */
export function splitWords(name: string): string[] | undefined {
  if (!name || name.length > 60) return undefined
  const best: (string[] | undefined)[] = []
  best[name.length] = []
  for (let from = name.length - 1; from >= 0; from--) {
    for (let to = name.length; to > from; to--) {
      const rest = best[to]
      const found = best[from]
      if (!rest || (found && rest.length + 1 >= found.length)) continue
      const word = name.slice(from, to)
      if (known(word)) best[from] = [word, ...rest]
    }
  }
  return best[0]
}

/** What one record of a kind and its collection are called inside a sentence,
 * from the kind's name: "calendar event" and "calendar events". In an "X of Y"
 * name X takes the plural: "codes of conduct". */
export function kindNameWords(name: string): {
  singular: string
  plural: string
} {
  const words = (splitWords(name) ?? [name]).map(displayWord)
  const singular = words.join(" ")
  const of = words.indexOf("of")
  const last = of > 0 ? of - 1 : words.length - 1
  words[last] = pluralWord(words[last])
  return { singular, plural: words.join(" ") }
}

/** The last part of a reference, cut where its author did, at a capital or a
 * separator, in lower case. */
function nameParts(name: string): string[] {
  return name
    .slice(Math.max(name.lastIndexOf("/"), name.lastIndexOf(":")) + 1)
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[\s\p{Z}_.-]+/gu, " ")
    .replace(/[\p{Cc}\p{Cf}]/gu, "")
    .toLowerCase()
    .split(" ")
    .filter(Boolean)
}

/** An agent's name as words: `codeReviewer` reads "Code reviewer". */
export function agentWords(name: string): string {
  const words = nameParts(name).flatMap((part) => splitWords(part) ?? [part])
  return capitalized(words.map(displayWord).join(" "))
}

/** A tool's name as words inside a sentence: `list_issues`, `listIssues` and
 * `mcp:x/listissues` are all "list issues". */
export function toolWords(name: string): string {
  const parts = nameParts(name)
  return parts
    .flatMap((part) =>
      parts.length === 1 ? splitVerb(part) : (splitWords(part) ?? [part])
    )
    .map(displayWord)
    .join(" ")
}

/** The words of a name of one part, with the verb split off one the list does
 * not hold as a whole. What follows the verb is long enough to be a word and
 * is no ending, as in `listener`. */
export function splitVerb(name: string): string[] {
  const words = splitWords(name)
  if (words) return words
  const verb = NAME_VERBS.reduce(
    (best, v) => (name.startsWith(v) && v.length > best.length ? v : best),
    ""
  )
  const rest = name.slice(verb.length)
  const after = splitWords(rest)
  if (verb && after) return [verb, ...after]
  return !verb || rest.length < 4 || /^(en|er|ing)/.test(rest)
    ? [name]
    : [verb, rest]
}

export function capitalized(text: string): string {
  const [first = "", ...rest] = Array.from(text)
  return first.toUpperCase() + rest.join("")
}
