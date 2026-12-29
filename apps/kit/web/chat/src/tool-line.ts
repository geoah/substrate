import { agentWords, capitalized, kindNameWords, toolWords } from "./name-words"

/** How one tool call reads to a person: an icon and one sentence in three
 * forms. The server writes it on every call (`agents` revision 25, decision
 * record 0381). A call without one, stored before that or sent by an older
 * server, is worded here by the server's own rules, and
 * `cases/tool-lines.json` holds both to the same words. */
export interface ToolLine {
  icon: string
  /** What the call would do: it waits for approval, failed or was canceled. */
  action: string
  /** What the call is doing. */
  doing: string
  /** What the call did. */
  done: string
}

export type ToolLineForm = "action" | "doing" | "done"

export const TOOL_ICONS = [
  "web",
  "records",
  "write",
  "command",
  "files",
  "agent",
  "plan",
  "tools",
  "message",
  "time",
  "tool",
] as const
export type ToolIcon = (typeof TOOL_ICONS)[number]

/** A call as a client holds it, live or stored. */
export interface ToolLineCall {
  name: string
  callable?: string
  arguments?: string
  /** The tool's input schema where the client has it. An argument it marks as a
   * secret is not shown. */
  input?: unknown
  /** What the server sent for it, unchecked. */
  line?: unknown
}

/** Words that only a client with the owner's vocabulary has, as they read
 * inside a sentence. Without them a kind reads as its last word. */
export interface ToolLineNames {
  kind?: (kind: string) => { singular: string; plural: string } | undefined
  environment?: (id: string) => string | undefined
}

/** The call's line: the server's where it sent one, else the same rules here. */
export function toolLine(
  call: ToolLineCall,
  names: ToolLineNames = {}
): ToolLine {
  return (
    serverToolLine(call.line) ?? engineLine(call, names) ?? plainToolLine(call)
  )
}

/** The server's line, when the value is one. */
export function serverToolLine(value: unknown): ToolLine | undefined {
  const { icon, action, doing, done } = object(value)
  if (!isText(action) || !isText(doing) || !isText(done)) return undefined
  return { icon: isText(icon) ? icon : "tool", action, doing, done }
}

/** The line of a tool that declares none: its title, or its name in words, and
 * its first text argument from a fixed list. Where nobody knows which arguments
 * are secret, it shows none: a function's cannot be marked, and every other
 * tool needs its schema. */
export function plainToolLine(call: ToolLineCall, title = ""): ToolLine {
  const name = call.callable?.startsWith("mcp:") ? call.callable : call.name
  let words =
    capitalized(lineText(title)) || capitalized(toolWords(name)) || "Tool"
  const marksKnown = call.input || call.callable?.startsWith(FUNCTION)
  const args = marksKnown ? decoded(call.arguments) : undefined
  const shown = PLAIN_NAMES.filter((n) => !isSecret(object(call.input), n))
    .map((n) => lineText(args?.[n]))
    .find(Boolean)
  if (shown) words += `: “${shown}”`
  words = cut(words, LINE_MAX)
  return { icon: "tool", action: words, doing: words, done: words }
}

/** The icon to draw: a word this client does not know is "tool". */
export function toolIcon(line: ToolLine): ToolIcon {
  return TOOL_ICONS.find((icon) => icon === line.icon) ?? "tool"
}

/** Which form a call shows. `ok` is absent while there is no result, `job` is
 * the state of the background job it started, and a held call waits for
 * approval: use `approvalLineForm` where the approval is at hand. */
export function toolLineForm(state: {
  ok?: boolean
  job?: string
  held?: boolean
}): ToolLineForm {
  if (state.held || state.ok === false) return "action"
  if (state.ok === undefined || state.job === "working") return "doing"
  return state.job === "failed" || state.job === "canceled" ? "action" : "done"
}

/** Which form a held call shows, by the state of its approval. */
export function approvalLineForm(state: string): ToolLineForm {
  if (state === "approved" || state === "running") return "doing"
  return state === "done" ? "done" : "action"
}

const PLAIN_NAMES = [
  "query",
  "q",
  "search",
  "title",
  "name",
  "subject",
  "goal",
  "path",
  "repository",
  "url",
]
const VALUE_MAX = 60
const LINE_MAX = 100
const ARGUMENTS_MAX = 64 << 10

const AGENT = "substrate.reamde.dev/core/agent/"
const FUNCTION = "substrate.reamde.dev/core/function/"
const HOST = FUNCTION + "substrate.reamde.dev/core/"
const KIND = "substrate.reamde.dev/core/kind"

type Args = Record<string, unknown>

/** A line whose forms are one verb in three tenses and the same rest. */
function say(
  icon: ToolIcon,
  verbs: readonly [action: string, doing: string, done: string],
  rest: string
): ToolLine {
  const [action, doing, done] = verbs.map((verb) => cut(verb + rest, LINE_MAX))
  return { icon, action, doing, done }
}

const READ = ["Read", "Reading", "Read"] as const
const SEARCH = ["Search", "Searching", "Searched"] as const
const CHECK = ["Check", "Checking", "Checked"] as const
const CHANGE = ["Change", "Changing", "Changed"] as const
const SAVE = ["Save", "Saving", "Saved"] as const
const SUGGEST = ["Suggest", "Suggesting", "Suggested"] as const
const EDIT = ["Edit", "Editing", "Edited"] as const
const LOAD = ["Load", "Loading", "Loaded"] as const
const CHOOSE = ["Choose", "Choosing", "Chose"] as const

/** The engine's own tools and sub-agents, or undefined for any other. */
function engineLine(
  call: ToolLineCall,
  names: ToolLineNames
): ToolLine | undefined {
  const args = decoded(call.arguments)
  if (call.callable?.startsWith(AGENT)) return agentLine(call.callable, args)
  if (call.callable) {
    return call.callable.startsWith(HOST)
      ? hostLine(call.callable.slice(HOST.length), args, names)
      : undefined
  }
  switch (call.name) {
    case "load_tools":
      return loadToolsLine(args ?? {})
    case "choose_sandbox": {
      const id = args?.sandbox
      const label = isText(id) ? lineText(names.environment?.(id)) : ""
      const what = label ? `the environment “${label}”` : "an environment"
      return say("tools", CHOOSE, " " + what)
    }
    case "read_mcp_result":
      return say("tool", READ, " more of a result")
    case "list_pending_approvals":
      return say("records", CHECK, " what waits for your approval")
  }
  return hostLine(call.name, args, names)
}

function agentLine(callable: string, args: Args | undefined): ToolLine {
  const said = lineText(args?.input)
  return say(
    "agent",
    ["Ask", "Asking", "Asked"],
    " " + agentWords(callable) + (said && ": " + said)
  )
}

/** A host function's call: worded from its arguments, else as the function
 * declares it. */
function hostLine(
  name: string,
  args: Args | undefined,
  names: ToolLineNames
): ToolLine | undefined {
  switch (name) {
    case "query": {
      if (args) return queryLine(args, names)
      return say("records", SEARCH, " your records")
    }
    case "write":
      return (
        (args && writeLine(args, names)) ?? say("write", CHANGE, " a record")
      )
    case "edit":
      return (args && editLine(args, names)) ?? say("write", EDIT, " a record")
    case "propose":
      return (
        (args && proposeLine(args, names)) ?? say("write", SUGGEST, " a change")
      )
    case "vocabulary":
      return args
        ? vocabularyLine(args)
        : say("write", CHANGE, " your collections")
    case "schedule":
      return (
        (args && scheduleLine(args)) ??
        say("time", ["Use", "Using", "Used"], " the schedule")
      )
    case "threadtask":
      return (
        (args && threadTaskLine(args)) ??
        say(
          "plan",
          ["Update", "Updating", "Updated"],
          " the plan" + quoted(lineText(args?.name))
        )
      )
    case "neighborhood": {
      const q = lineText(args?.q)
      return say("records", CHECK, " related records" + (q && ` for “${q}”`))
    }
    case "ask":
      return say("message", ["Ask", "Asking", "Asked"], " you some questions")
    case "wait":
      return say("time", ["Wait", "Waiting", "Waited"], " for background work")
  }
  return undefined
}

// Any other status is the owner's data and is not shown.
const STATUSES = [
  "open",
  "closed",
  "pending",
  "active",
  "completed",
  "done",
  "proposed",
  "in_progress",
]

function queryLine(args: Args, names: ToolLineNames): ToolLine {
  if (isText(args.kind) && isText(args.id)) {
    return say("records", READ, " " + aRecordOf(args.kind, names))
  }
  const filter = object(args.filter)
  const kinds: unknown[] = Array.isArray(filter.kinds)
    ? filter.kinds
    : [args.kind]
  const words = unique(kinds.map((k) => kindWords(k, names)?.plural ?? ""))
  let scope = "your records"
  if (words.length > 0 && kinds.length <= 3) {
    const given = object(filter.properties).status
    const status = object(given).eq ?? given
    const known = STATUSES.find((s) => s === status)
    scope = (known ? known.replaceAll("_", " ") + " " : "") + joinWords(words)
  }
  const phrase = lineText(args.q) || lineText(filter.search)
  if (args.count === true) {
    return say("records", ["Count", "Counting", "Counted"], " " + scope)
  }
  if (isSet(args.aggregate)) {
    return say(
      "records",
      ["Summarize", "Summarizing", "Summarized"],
      " " + scope
    )
  }
  if (phrase) return say("records", SEARCH, ` ${scope} for “${phrase}”`)
  return say(
    "records",
    ["Look through", "Looking through", "Looked through"],
    " " + scope
  )
}

function writeLine(args: Args, names: ToolLineNames): ToolLine | undefined {
  const what = aRecordOf(args.kind, names)
  const properties = object(object(args.input).properties)
  switch (args.op) {
    case "delete":
      return say("write", ["Delete", "Deleting", "Deleted"], " " + what)
    case "put": {
      if (isSet(args.id)) return say("write", SAVE, " " + what)
      const title = lineText(properties.title) || lineText(properties.name)
      return say(
        "write",
        ["Add", "Adding", "Added"],
        ` ${what}${quoted(title)}`
      )
    }
    case "patch":
      return say(
        "write",
        CHANGE,
        ` ${changedFields(Object.keys(properties))}${what}`
      )
  }
  return undefined
}

/** Which properties a patch changes, by name and never by value. */
function changedFields(properties: string[]): string {
  const words = properties.map(propertyWords)
  if (words.length === 0) return ""
  if (words.length <= 2 && words.every(Boolean)) {
    return `the ${words.join(" and ")} of `
  }
  return words.length === 1 ? "1 field of " : `${words.length} fields of `
}

function editLine(args: Args, names: ToolLineNames): ToolLine | undefined {
  const property = propertyWords(args.property)
  let target =
    (property && ` the ${property} of`) + " " + aRecordOf(args.kind, names)
  if (args.op === "view") {
    return say(
      "records",
      ["Read part of", "Reading part of", "Read part of"],
      target
    )
  }
  if (args.op !== "replace") return undefined
  if (Array.isArray(args.edits) && args.edits.length > 1) {
    target += ` in ${args.edits.length} places`
  }
  return say("write", EDIT, target)
}

function proposeLine(args: Args, names: ToolLineNames): ToolLine | undefined {
  const one = kindWords(args.kind, names)?.singular
  if (!one) return undefined
  if (args.op === "create") return say("write", SUGGEST, " a new " + one)
  if (args.op === "delete") {
    return say("write", SUGGEST, " the deletion of " + withArticle(one))
  }
  if (args.op !== "patch" && isSet(args.op)) return undefined
  return say("write", SUGGEST, " a change to " + withArticle(one))
}

function vocabularyLine(args: Args): ToolLine {
  let documents = args.documents
  if (typeof documents === "string") documents = parsed(documents)
  const kinds = (Array.isArray(documents) ? documents : [])
    .map(object)
    .filter((doc) => doc.kind === KIND)
    .map((doc) => kindName(object(doc.metadata).id))
    .filter(Boolean)
    .map((name) => kindNameWords(name).singular)
  const rest = kinds.length > 0 ? ` (${firstThree(kinds)})` : ""
  return args.plan === true
    ? say("write", CHECK, " a change to your collections" + rest)
    : say("write", CHANGE, " your collections" + rest)
}

function scheduleLine(args: Args): ToolLine | undefined {
  switch (args.op) {
    case "create":
      return say(
        "time",
        ["Schedule", "Scheduling", "Scheduled"],
        quoted(lineText(args.label)) || " something"
      )
    case "cancel":
      return say(
        "time",
        ["Stop", "Stopping", "Stopped"],
        " something scheduled"
      )
    case "list":
      return say("time", CHECK, " what is scheduled")
  }
  return undefined
}

function threadTaskLine(args: Args): ToolLine | undefined {
  const name = quoted(lineText(args.name))
  switch (args.op) {
    case "plan":
      return say("plan", ["Update", "Updating", "Updated"], " the plan" + name)
    case "save":
      return say("plan", SAVE, " progress" + (name && " on" + name))
    case "list":
      return say("plan", CHECK, " the plan")
    case "skill":
      return say("plan", READ, " a skill")
  }
  return undefined
}

function loadToolsLine(args: Args): ToolLine {
  const given: unknown[] = Array.isArray(args.names) ? args.names : [args.names]
  const tools = given
    .map((n) => (isText(n) ? lineText(toolWords(n)) : ""))
    .filter(Boolean)
  if (tools.length > 0)
    return say("tools", LOAD, " tools: " + firstThree(tools))
  const query = lineText(args.query)
  return query
    ? say("tools", ["Look", "Looking", "Looked"], ` for tools for “${query}”`)
    : say("tools", LOAD, " tools")
}

function kindName(kind: unknown): string {
  const name = isText(kind) ? (kind.split("/").at(-1) ?? "") : ""
  return /^[a-z][a-z0-9]{0,30}$/.test(name) ? name : ""
}

/** What one record of a kind and its collection are called, or undefined for
 * what names no kind. */
function kindWords(
  kind: unknown,
  names: ToolLineNames
): { singular: string; plural: string } | undefined {
  const one = kindName(kind)
  if (!isText(kind) || !one) return undefined
  return names.kind?.(kind) ?? kindNameWords(one)
}

function aRecordOf(kind: unknown, names: ToolLineNames): string {
  const one = kindWords(kind, names)?.singular
  return one ? withArticle(one) : "a record"
}

/** "a user" and "an hour": the letter does not say how a word sounds. */
export function withArticle(word: string): string {
  const vowel =
    /^([aeiou]|hour|honest|honou?r|heir|html|hrv|llm|mcp)/i.test(word) &&
    !/^(uni|use|usu|uti|ure|uro|eu|ewe|one\b|once|url|uri\b|uuid|usb)/i.test(
      word
    )
  return (vowel ? "an " : "a ") + word
}

/** A property's name as words, `dueDate` and `due_date` both "due date". */
function propertyWords(name: unknown): string {
  if (!isText(name) || !/^[A-Za-z][A-Za-z0-9_]{0,40}$/.test(name)) return ""
  return name
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[_\t\n\f\r ]+/g, " ")
    .toLowerCase()
}

/** Whether an input schema marks an argument as a secret, in its own
 * properties or in those of a choice. */
function isSecret(schema: Args, name: string): boolean {
  return (
    marksSecret(object(object(schema.properties)[name])) ||
    choices(schema).some((choice) => isSecret(choice, name))
  )
}

/** Whether a value's schema, or one of its choices, is a password or may only
 * be written. A reference to another schema is not followed, and counts as a
 * secret. */
function marksSecret(schema: Args): boolean {
  return (
    schema.format === "password" ||
    schema.writeOnly === true ||
    schema.$ref !== undefined ||
    choices(schema).some(marksSecret)
  )
}

const choices = (schema: Args): Args[] =>
  [schema.anyOf, schema.oneOf, schema.allOf]
    .flatMap((list): unknown[] => (Array.isArray(list) ? list : []))
    .map(object)

/** A text as a line shows it: its first line that says something, without
 * control characters, an address as its host, 60 characters. */
function lineText(value: unknown): string {
  if (typeof value !== "string") return ""
  const line = value
    .split(/[\n-\r\u0085\u2028\u2029]/)
    .map((l) => collapse(l.replace(/(?!\t)[\p{Cc}\p{Cf}]/gu, "")))
    .find(Boolean)
  if (!line) return ""
  const hosts = line.replace(
    ADDRESS,
    (address, before: string | undefined = "") =>
      before + addressHost(address.slice(before.length))
  )
  return cut(collapse(hosts), VALUE_MAX)
}

/** An address with everything that hangs on it, up to the next space: after a
 * scheme, after `//` or `www.`, and a host alone that a path, a query or a
 * fragment follows. The last three start where a word does, so the folders of
 * a path are none. */
const ADDRESS = new RegExp(
  "[a-z][a-z0-9+.-]*://[^ ]*" +
    "|(^|[^\\p{L}\\p{N}._/@%+~-])(?:" +
    "//(?:[^ /?#]*@[^ ]+|[^ /?#;:]+(?:[./?#;]|:[0-9])[^ ]*)" +
    "|www\\.[^ ]+" +
    "|(?:[^ /?#]*@)?(?:(?:[\\p{L}\\p{N}_-]+\\.)+\\p{L}[\\p{L}\\p{N}-]+|localhost|(?:[0-9]{1,3}\\.){3}[0-9]{1,3}|\\[[0-9a-f:.]+\\])\\.?(?::[0-9]+)?(?:[/\\\\][^ ]*|[?#;][^ ]+)" +
    ")",
  "giu"
)

/** An address's host alone: its sign-in, its path and what follows can hold a
 * token. */
function addressHost(address: string): string {
  const authority = address
    .replace(/^(?:[a-z][a-z0-9+.-]*:)?\/\//i, "")
    .replace(/[/?#\\].*$/su, "")
  const rest = authority.slice(authority.lastIndexOf("@") + 1)
  const host = /^(?:\[[^\]]*\]|[\p{L}\p{N}._-]*)/u.exec(rest)?.[0] ?? ""
  return host
    .toLowerCase()
    .replace(/\.+$/, "")
    .replace(/^www\./, "")
}

const collapse = (s: string) =>
  s.replace(/[\t\p{Zs}]+/gu, " ").replace(/^ | $/g, "")

/** At most `limit` characters, cut at a word where that leaves more than half,
 * and ended with the mark, which the limit includes. */
function cut(text: string, limit: number): string {
  const all = Array.from(text)
  if (all.length <= limit) return text
  const kept = all.slice(0, limit - 1)
  const word = kept.lastIndexOf(" ")
  const end = word > Math.floor(limit / 2) ? word : kept.length
  return kept.slice(0, end).join("").replace(/ +$/, "") + "…"
}

const quoted = (text: string) => (text ? ` “${text}”` : "")

function firstThree(words: string[]): string {
  if (words.length <= 3) return words.join(", ")
  return `${words.slice(0, 3).join(", ")} and ${words.length - 3} more`
}

function joinWords(words: string[]): string {
  if (words.length < 2) return words.join("")
  return words.slice(0, -1).join(", ") + " and " + words[words.length - 1]
}

const unique = (words: string[]) => Array.from(new Set(words.filter(Boolean)))

const isText = (value: unknown): value is string =>
  typeof value === "string" && value !== ""

/** A model that fills every argument sends null, "", 0, false or an empty list
 * or object for the ones it does not mean. */
const isSet = (value: unknown) =>
  value && typeof value === "object"
    ? Object.keys(value).length > 0
    : Boolean(value)

function object(value: unknown): Args {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Args)
    : {}
}

function parsed(text: string): unknown {
  try {
    return JSON.parse(text)
  } catch {
    return undefined
  }
}

/** A call's arguments, or undefined when they are too long or no object. */
function decoded(text: string | undefined): Args | undefined {
  if (!text || new TextEncoder().encode(text).length > ARGUMENTS_MAX) {
    return undefined
  }
  const value = parsed(text)
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Args)
    : undefined
}
