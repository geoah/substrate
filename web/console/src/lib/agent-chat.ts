/** The chat surface's words, derived from records: what an agent is called,
 * what a thread is called, when it happened, what a tool call did and what an
 * agent may see and change — all in everyday copy, and all pure, so the
 * components render answers and this file is where the answers are tested.
 *
 * Nothing here is sent to the API: display names are the console's own. */

import {
  approvalLineForm,
  serverToolLine,
  toolLine,
  toolLineForm,
  type ToolLine,
  type ToolLineCall,
} from "@substrate/chat"

import { actorIDOf } from "@/lib/actor-directory"
import { agentName } from "@/lib/actor-identity"
import type { AgentEvent } from "@/lib/api/agents"
import {
  approvalIdOf,
  deliveryNoticeOf,
  type ToolCallView,
} from "@/lib/api/transcript"
import {
  readReference,
  type KindInfo,
  type SubstrateRecord,
} from "@/lib/api/types"
import {
  HOST_FUNCTION_EDIT,
  HOST_FUNCTION_PROPOSE,
  HOST_FUNCTION_QUERY,
  HOST_FUNCTION_SCHEDULE,
  HOST_FUNCTION_WRITE,
  HOST_FUNCTIONS,
  TOOL_FUNCTION_FIELD,
  isToolOwnedKind,
  valueIdentity,
} from "@/lib/agent-grants"
import type { ChangeOp, Decision } from "@/lib/changerequests"
import {
  AGENT_KIND,
  CORE_PACKAGE,
  FUNCTION_KIND,
  SCHEDULED_ACTION_KIND,
} from "@/lib/core-kinds"
import type { KindPurpose } from "@/lib/definition"
import { relativeTime } from "@/lib/format"
import { displayName, displayPlural, lowerFirst } from "@/lib/kind-names"
import { USD } from "@/lib/money"
import { splitRecordPath } from "@/lib/record-path"
import {
  propSpecsByName,
  systemSpecs,
  type PropSpec,
} from "@/lib/record-schema"
import type { SandboxAction } from "@/lib/sandbox"
import { toolResult, webHost } from "@/lib/tool-views"
import { kindPatternWords } from "@/lib/tools"

const FUNCTION_PREFIX = `${FUNCTION_KIND}/`

function capitalise(text: string): string {
  return text ? text[0].toUpperCase() + text.slice(1) : text
}

/** An agent's name as a person reads it; one rule, the actor mark's. */
export { agentName }

/** The id of the actor record an agent writes as (decision 0270), from the
 * agent's record id `<authority>/<package>/<name>`; "" while the console has
 * not read it. */
export function agentActor(id: string): string {
  return actorIDOf("agent", id) ?? ""
}

/** The function or agent a stamped callable names: the record path the engine
 * stamps a tool call and its row with
 * (`substrate.reamde.dev/core/function/<authority>/<package>/<name>`). */
export function callableRecord(
  callable: string
): { kind: "function" | "agent"; id: string } | undefined {
  for (const kind of ["function", "agent"] as const) {
    const prefix = `${CORE_PACKAGE}/${kind}/`
    if (callable.startsWith(prefix))
      return { kind, id: callable.slice(prefix.length) }
  }
  return undefined
}

/** Whether a core/agent record declares `runtime: external`. */
export function isExternalAgent(agent: SubstrateRecord | undefined): boolean {
  return agent?.properties.runtime === "external"
}

/** The agent a thread ran, as the agent record's id. */
export function threadAgentId(thread: SubstrateRecord): string | undefined {
  const held = readReference(thread.properties.agent)?.path
  if (!held) return undefined
  const split = splitRecordPath(held)
  if (split && split.kind === AGENT_KIND) return split.id
  // A bare id: the declaration pins the kind, so the server admits it.
  return split ? undefined : held
}

/** The agent the person last chatted with: the agent of the first `chat`
 * thread in a newest-first list. A run a trigger, a schedule or the call API
 * started is nobody's conversation, so it does not count. */
export function lastChatAgent(threads: SubstrateRecord[]): string | undefined {
  const chat = threads.find((t) => t.properties.mode === "chat")
  return chat ? threadAgentId(chat) : undefined
}

/** Whether an agent belongs on the chat surface. A `hiddenFromChat` agent is
 * callable only by other agents (the chat API refuses it too), so it is listed
 * as working on its own rather than offered a conversation. */
export function chatCapable(agent: SubstrateRecord): boolean {
  return agent.properties.hiddenFromChat !== true
}

/** Why an agent exists (decision record 0139), in a kind's three words. An
 * absent or unknown value reads as primary, so an agent nobody classified is
 * listed rather than hidden. */
export function agentPurpose(agent: SubstrateRecord): KindPurpose {
  const declared = agent.properties.purpose
  return declared === "supporting" || declared === "internal"
    ? declared
    : "primary"
}

/** The agents column, split by what it lists before "Show more".
 *
 * Listed: the primary agents a person can chat with, and the picked agent
 * whatever it is, so a narrowing never hides the row that made it. Behind
 * "Show more": the other agents a person can chat with, then the ones that
 * only work for other agents. With no primary agent at all, everything a
 * person can chat with is listed, because an empty column with a "Show more"
 * under it hides the only answers there are. */
export function agentListing(
  agents: SubstrateRecord[],
  picked = ""
): {
  listed: SubstrateRecord[]
  more: SubstrateRecord[]
  background: SubstrateRecord[]
} {
  const talkable = agents.filter(chatCapable)
  const background = agents.filter((a) => !chatCapable(a))
  const everyday = (a: SubstrateRecord) =>
    agentPurpose(a) === "primary" || a.id === picked
  if (!talkable.some((a) => agentPurpose(a) === "primary")) {
    return { listed: talkable, more: [], background }
  }
  return {
    listed: talkable.filter(everyday),
    more: talkable.filter((a) => !everyday(a)),
    background,
  }
}

/** When a thread happened: the loop's own stamp, else the row's creation. */
export function threadStartedAt(thread: SubstrateRecord): string {
  const declared = thread.properties.startedAt
  return typeof declared === "string" && declared ? declared : thread.createdAt
}

/** When a chat last happened, which the chat list orders, groups and dates
 * it by: while a turn runs, the row's last write; else when its last turn
 * settled. Not `updatedAt` once settled: a write that is no turn (a
 * migration stamping `lastMessage`, a recount of what waits) moves it, and
 * one such write dates every chat it touched to that instant. A settled row
 * without `finishedAt` falls back to its last write, then its start. */
export function threadActiveAt(thread: SubstrateRecord): string {
  const settled = thread.properties.finishedAt
  if (
    thread.properties.status !== "running" &&
    typeof settled === "string" &&
    settled
  ) {
    return settled
  }
  return thread.updatedAt || threadStartedAt(thread)
}

/** The threads, the chat that last happened first (`threadActiveAt`); two
 * at the same instant keep the order they came in. */
export function byActivity(threads: SubstrateRecord[]): SubstrateRecord[] {
  const at = new Map(
    threads.map((t) => [t.id, Date.parse(threadActiveAt(t))] as const)
  )
  const key = (t: SubstrateRecord) => {
    const ms = at.get(t.id)
    return ms !== undefined && Number.isFinite(ms) ? ms : -Infinity
  }
  return [...threads].sort((a, b) => key(b) - key(a))
}

/** How long ago something in a chat happened. A stamp ahead of the reader's
 * clock (a skewed host, a seeded row) reads "just now": what already happened
 * never reads "in 8h". */
export function sinceWords(iso: string, now = Date.now()): string {
  const t = Date.parse(iso)
  if (!Number.isNaN(t) && t > now) return "just now"
  return relativeTime(iso, now)
}

/** What a thread's loop recorded about its run: the stored status and the
 * tally the loop accumulates. Absent numbers stay absent; a thread written
 * before the tally existed says nothing rather than zero. */
export interface ThreadTally {
  status?: string
  reason?: string
  turns?: number
  toolCalls?: number
  promptTokens?: number
  completionTokens?: number
  totalTokens?: number
  costUSD?: number
}

export function threadTally(thread: SubstrateRecord): ThreadTally {
  const p = thread.properties
  const num = (v: unknown) => (typeof v === "number" ? v : undefined)
  const str = (v: unknown) => (typeof v === "string" && v ? v : undefined)
  return {
    status: str(p.status),
    reason: str(p.reason),
    turns: num(p.turns),
    toolCalls: num(p.toolCalls),
    promptTokens: num(p.promptTokens),
    completionTokens: num(p.completionTokens),
    totalTokens: num(p.totalTokens),
    costUSD: num(p.costUSD),
  }
}

const plural = (n: number, one: string, many: string) =>
  `${n.toLocaleString()} ${n === 1 ? one : many}`

/** The tally as the technical line prints it: the stored status first, then
 * turns, tool calls, tokens (in and out where both are known) and cost. */
export function tallyWords(t: ThreadTally): string[] {
  const out: string[] = []
  if (t.status) out.push(t.reason ? `${t.status} (${t.reason})` : t.status)
  if (t.turns !== undefined) out.push(plural(t.turns, "turn", "turns"))
  if (t.toolCalls !== undefined) {
    out.push(plural(t.toolCalls, "tool call", "tool calls"))
  }
  if (t.totalTokens !== undefined) {
    const split =
      t.promptTokens !== undefined && t.completionTokens !== undefined
        ? ` (${t.promptTokens.toLocaleString()} in, ${t.completionTokens.toLocaleString()} out)`
        : ""
    out.push(`${plural(t.totalTokens, "token", "tokens")}${split}`)
  }
  if (t.costUSD !== undefined) out.push(`${USD}${t.costUSD.toFixed(4)}`)
  return out
}

export type DayGroup = "Today" | "Yesterday" | "Earlier"

/** Which heading a moment sits under, by the reader's LOCAL calendar day. */
export function dayGroup(iso: string, now = new Date()): DayGroup {
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return "Earlier"
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const yesterday = new Date(start.getTime())
  yesterday.setDate(start.getDate() - 1)
  if (t >= start) return "Today"
  if (t >= yesterday) return "Yesterday"
  return "Earlier"
}

/** Items under their day headings, headings in order, empty ones dropped. The
 * items keep the order they arrived in (newest first). */
export function groupByDay<T>(
  items: T[],
  at: (item: T) => string,
  now = new Date()
): { day: DayGroup; items: T[] }[] {
  const order: DayGroup[] = ["Today", "Yesterday", "Earlier"]
  const groups = new Map<DayGroup, T[]>(order.map((d) => [d, []]))
  for (const item of items) groups.get(dayGroup(at(item), now))!.push(item)
  return order
    .map((day) => ({ day, items: groups.get(day)! }))
    .filter((g) => g.items.length > 0)
}

const TITLE_LENGTH = 64

const cutTitle = (line: string) =>
  line.length > TITLE_LENGTH
    ? line.slice(0, TITLE_LENGTH - 1).trimEnd() + "…"
    : line

/** The heading a thread carries itself: `subject`, which the server writes
 * from the first message, then from the agent's model after the first
 * reply, and which a rename overwrites. Undefined on threads without one
 * (triggered runs, threads older than the property). */
export function threadSubject(
  thread: SubstrateRecord | undefined
): string | undefined {
  const subject = thread?.properties.subject
  return typeof subject === "string" && subject.trim()
    ? subject.trim()
    : undefined
}

/** What a thread is called: its subject when it has one, else its opening
 * message, first line, cut short. A triggered thread opens with the delivery
 * envelope, which reads as what fired rather than as JSON. */
export function threadTitle(
  thread: SubstrateRecord | undefined,
  opening: string | undefined
): string {
  const subject = threadSubject(thread)
  if (subject) return cutTitle(subject)
  const text = (opening ?? "").trim()
  if (!text) return "New chat"
  const delivery = deliveryNoticeOf({
    key: "",
    role: "user",
    content: text,
    tools: [],
  })
  if (delivery) {
    const what = delivery.record.title || displayName(delivery.record.kind)
    return `When ${what} changed`
  }
  return cutTitle(text.split("\n")[0].trim())
}

/** Each thread's opening user message, from a page of user messages in turn
 * order: the first one seen per thread wins. */
export function openingMessages(
  messages: SubstrateRecord[]
): Map<string, string> {
  const out = new Map<string, string>()
  for (const message of messages) {
    const held = readReference(message.properties.thread)?.path
    if (!held) continue
    const id = held.slice(held.lastIndexOf("/") + 1)
    if (out.has(id)) continue
    const content = message.properties.content
    out.set(id, typeof content === "string" ? content : "")
  }
  return out
}

/** One row of the chats list. */
export interface ChatRow {
  thread: SubstrateRecord
  title: string
  agentId?: string
  /** The start of the thread's last reply (`lastReply`), when it has one. */
  preview?: string
}

/** The thread's own preview of its last reply. */
export function threadPreview(thread: SubstrateRecord): string | undefined {
  const reply = thread.properties.lastReply
  return typeof reply === "string" && reply.trim() ? reply.trim() : undefined
}

/** The loaded conversations as rows, titled by their subjects, else by their
 * opening messages. */
export function chatRows(
  threads: SubstrateRecord[],
  openings: Map<string, string>
): ChatRow[] {
  return threads.map((thread) => ({
    thread,
    title: threadTitle(thread, openings.get(thread.id)),
    agentId: threadAgentId(thread),
    preview: threadPreview(thread),
  }))
}

// ── attaching to a running turn ────────────────────────────────────────────

/** The `turn` ordinals the thread's stored message rows carry: what an
 * attach already holds of the running turn. A thread's ordinals are unique,
 * so a streamed event is shown by a stored row exactly when a row carries
 * its `turn`. */
export function persistedTurns(messages: SubstrateRecord[]): Set<number> {
  const turns = new Set<number>()
  for (const m of messages) {
    const turn = m.properties.turn
    if (typeof turn === "number") turns.add(turn)
  }
  return turns
}

/** Whether an attach's replayed event is already a stored row: a row
 * carries its `turn`. Events without a turn (the thread, a compaction,
 * done) are never dropped. A highest-turn cutoff is wrong here: a
 * resolution written while the reply streams takes a later ordinal than
 * the reply, and would hide it. The two events about a message sent while
 * the turn ran name a row too, and say what the row does not (whether the
 * model has read it), so they are kept. */
export function isReplayed(event: AgentEvent, held: Set<number>): boolean {
  if (event.kind === "messageQueued" || event.kind === "messageTaken")
    return false
  return typeof event.turn === "number" && held.has(event.turn)
}

/** The highest `turn` an assistant row among `messages` carries, or -1. A
 * reply past a message's ordinal belongs to a call that read the message
 * (decision 0318), so the rows already show such a message where it was
 * read. */
export function newestReplyTurn(messages: SubstrateRecord[]): number {
  let newest = -1
  for (const m of messages) {
    const turn = m.properties.turn
    if (m.properties.role === "assistant" && typeof turn === "number")
      newest = Math.max(newest, turn)
  }
  return newest
}

// ── tools ──────────────────────────────────────────────────────────────────

/** One entry of an agent's `tools:` list, resolved. */
export interface AgentTool {
  /** The function's identity, `<authority>/<package>/<name>`. */
  function: string
  /** The model-facing name the transcript records: the alias, else the
   * function's local name. */
  name: string
  description?: string
}

/** An agent's tools, in declaration order. */
export function agentTools(agent: SubstrateRecord | undefined): AgentTool[] {
  const raw = agent?.properties.tools
  if (!Array.isArray(raw)) return []
  const out: AgentTool[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue
    const entry = item as Record<string, unknown>
    const held = readReference(entry[TOOL_FUNCTION_FIELD])?.path
    if (!held) continue
    const fn = held.startsWith(FUNCTION_PREFIX)
      ? held.slice(FUNCTION_PREFIX.length)
      : held
    const alias = typeof entry.name === "string" ? entry.name : ""
    out.push({
      function: fn,
      name: alias || fn.slice(fn.lastIndexOf("/") + 1),
      description:
        typeof entry.description === "string" ? entry.description : undefined,
    })
  }
  return out
}

/** The agents an agent may hand work to, by record id. */
export function agentSubagents(agent: SubstrateRecord | undefined): string[] {
  const raw = agent?.properties.subagents
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  for (const item of raw) {
    const held = readReference(item)?.path
    if (!held) continue
    const split = splitRecordPath(held)
    out.push(split && split.kind === AGENT_KIND ? split.id : held)
  }
  return out
}

/** The most offered functions one run takes (vocabulary
 * MaxAgentOfferedTools). */
export const MAX_OFFERED_TOOLS = 64

/** One `toolsFrom` entry naming offered functions. */
export function agentToolsFrom(agent: SubstrateRecord | undefined): string[] {
  const raw = agent?.properties.toolsFrom
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue
    const functions = (item as Record<string, unknown>).functions
    if (typeof functions === "string" && functions) out.push(functions)
  }
  return out
}

export interface AgentMCPFrom {
  mcp: string
  tools?: string[]
  effect?: string[]
}

/** Remote MCP server entries in an agent's `toolsFrom:`. */
export function agentMCPFrom(
  agent: SubstrateRecord | undefined
): AgentMCPFrom[] {
  const raw = agent?.properties.toolsFrom
  if (!Array.isArray(raw)) return []
  const out: AgentMCPFrom[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue
    const obj = item as Record<string, unknown>
    const mcp = obj.mcp
    if (typeof mcp !== "string" || !mcp) continue
    const entry: AgentMCPFrom = { mcp }
    if (Array.isArray(obj.tools)) {
      const tools = obj.tools.filter((v): v is string => typeof v === "string")
      if (tools.length) entry.tools = tools
    }
    if (Array.isArray(obj.effect)) {
      const effect = obj.effect.filter(
        (v): v is string => typeof v === "string"
      )
      if (effect.length) entry.effect = effect
    }
    out.push(entry)
  }
  return out
}

function patternMatches(pattern: string, identity: string): boolean {
  if (pattern === "*") return true
  if (pattern.endsWith("/*")) return identity.startsWith(pattern.slice(0, -1))
  return pattern === identity
}

/** The offered functions an agent takes as tools, the way a run resolves
 * them (engine offeredTools): in identity order, after the tools it names,
 * skipping a function it already names and a tool name already taken, up
 * to MAX_OFFERED_TOOLS. A disabled bundle's are listed here and left out
 * by the run. */
export function agentOfferedTools(
  agent: SubstrateRecord | undefined,
  functions: SubstrateRecord[]
): AgentTool[] {
  const patterns = agentToolsFrom(agent)
  if (patterns.length === 0) return []
  const named = agentTools(agent)
  const namedFns = new Set(named.map((t) => t.function))
  const taken = new Set([
    ...named.map((t) => t.name),
    ...agentSubagents(agent).map((id) => id.slice(id.lastIndexOf("/") + 1)),
  ])
  const out: AgentTool[] = []
  const sorted = [...functions].sort((a, b) =>
    a.id < b.id ? -1 : a.id > b.id ? 1 : 0
  )
  for (const fn of sorted) {
    const offer = fn.properties.offer
    if (!offer || typeof offer !== "object" || Array.isArray(offer)) continue
    const { agents, name } = offer as Record<string, unknown>
    if (agents !== true) continue
    if (!patterns.some((p) => patternMatches(p, fn.id))) continue
    if (namedFns.has(fn.id)) continue
    const [, pkg, local] = fn.id.split("/")
    const tool = typeof name === "string" && name ? name : `${pkg}_${local}`
    if (taken.has(tool) || out.length === MAX_OFFERED_TOOLS) continue
    taken.add(tool)
    out.push({ function: fn.id, name: tool })
  }
  return out
}

/** The route params of a function's tool page. */
export function toolRoute(
  fn: string
): { authority: string; pkg: string; name: string } | undefined {
  const [authority, pkg, name, ...rest] = fn.split("/")
  if (!authority || !pkg || !name || rest.length) return undefined
  return { authority, pkg, name }
}

function parseJSON(raw: string | undefined): Record<string, unknown> {
  if (!raw) return {}
  try {
    const parsed: unknown = JSON.parse(raw)
    return typeof parsed === "object" && parsed !== null
      ? (parsed as Record<string, unknown>)
      : {}
  } catch {
    return {}
  }
}

/** A list of labels as a sentence: "Tasks", "Tasks and Notes",
 * "Tasks, Notes and People". */
export function joinWords(words: string[]): string {
  if (words.length <= 1) return words[0] ?? ""
  return `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`
}

/** Words whose first letter misleads about their first sound: a vowel
 * letter said as a "you" or "wun" ("a unit", "a user", "a URL", "a one-off"),
 * and a silent h ("an hour"). The Chat app holds the same two lists. */
const SAYS_A =
  /^(uni|use|usu|uti|ure|uro|eu|ewe|one\b|once|url|uri\b|uuid|usb)/i
const SAYS_AN = /^(hour|honest|honou?r|heir)/i

/** A noun with its indefinite article: "a book", "an author", "a unit". */
export function withArticle(noun: string): string {
  const an =
    SAYS_AN.test(noun) || (/^[aeiou]/i.test(noun) && !SAYS_A.test(noun))
  return `${an ? "an" : "a"} ${noun}`
}

/** The longest title a tool call's line quotes whole. */
const LINE_TITLE = 60

/** What a call would do, quoted inside a sentence. The quotes the line has of
 * its own become single ones. */
export function quotedAction(action: string): string {
  return `“${action.replaceAll("“", "‘").replaceAll("”", "’")}”`
}

/** A title as the line quotes it: whole, or cut at a word and marked. */
function quoted(title: string): string {
  const flat = title.replace(/\s+/g, " ").trim()
  if (flat.length <= LINE_TITLE) return `“${flat}”`
  const cut = flat.slice(0, LINE_TITLE)
  const word = cut.lastIndexOf(" ")
  return `“${(word > LINE_TITLE / 2 ? cut.slice(0, word) : cut).trimEnd()}…”`
}

/** A record's heading from the envelope a tool answered with: the engine's
 * derived `title`, stored among the properties, or beside them. */
function envelopeTitle(value: unknown): string | undefined {
  if (!value || typeof value !== "object") return undefined
  const r = value as Record<string, unknown>
  const props = r.properties
  const held =
    props && typeof props === "object"
      ? (props as Record<string, unknown>).title
      : undefined
  const title = typeof held === "string" ? held : r.title
  return typeof title === "string" && title.trim() ? title.trim() : undefined
}

/** The one record a call worked on, when it worked on exactly one: what its
 * line names. A call that touched several lists them under the line
 * instead. */
export interface ToolSubject {
  kind: string
  id: string
  /** Its heading, when the answer carried it; otherwise the card reads it. */
  title?: string
}

export function toolSubject(
  call: ToolCallView,
  resolved: ResolvedTool
): ToolSubject | undefined {
  if (call.ok === false) return undefined
  const args = parseJSON(call.arguments)
  const payload = parseJSON(call.output)
  const one = (value: unknown): ToolSubject | undefined => {
    const r = recordOf(value)
    if (!r) return undefined
    const title = envelopeTitle(value)
    return title ? { ...r, title } : r
  }
  switch (resolved.function) {
    case HOST_FUNCTION_WRITE:
      return one(payload.record)
    case HOST_FUNCTION_EDIT:
      return one(args)
    case HOST_FUNCTION_SCHEDULE: {
      // Only a schedule it made or stopped comes back with an id.
      const { id } = payload
      if (typeof id !== "string") return undefined
      const label = typeof args.label === "string" ? args.label.trim() : ""
      const kind = SCHEDULED_ACTION_KIND
      return label ? { kind, id, title: label } : { kind, id }
    }
    case HOST_FUNCTION_QUERY: {
      if ("record" in payload) return one(payload.record)
      const found = payload.records
      return Array.isArray(found) && found.length === 1
        ? one(found[0])
        : undefined
    }
  }
  return undefined
}

/** The schedule a call of the `schedule` tool made or stopped. */
export function scheduledIdOf(
  call: ToolCallView,
  resolved: ResolvedTool
): string | undefined {
  return resolved.function === HOST_FUNCTION_SCHEDULE
    ? toolSubject(call, resolved)?.id
    : undefined
}

/** A call's line: the server's where it sent one, else the console's words for
 * an environment's tool or for a call that brought links or a page, else what
 * the chat package makes of the call. */
export function callToolLine(
  call: ToolLineCall & { output?: string; ok?: boolean },
  resolved: ResolvedTool
): ToolLine {
  const { function: fn, subagent, sandbox } = resolved
  const callable = subagent
    ? `${AGENT_KIND}/${subagent}`
    : fn
      ? FUNCTION_PREFIX + fn
      : call.callable
  const extSubagentLabel = (() => {
    if (!subagent && !call.callable?.includes("/agent/")) return undefined
    const args = parseJSON(call.arguments)
    const label =
      typeof args.role === "string" && args.role.trim()
        ? args.role.trim()
        : typeof args.title === "string" && args.title.trim()
          ? args.title.trim()
          : undefined
    if (!label) return undefined
    return {
      icon: "agent" as const,
      action: label,
      doing: `Running ${label}`,
      done: label,
    }
  })()
  return (
    serverToolLine(call.line) ??
    (sandbox ? { icon: "tool", ...sandbox } : undefined) ??
    extSubagentLabel ??
    (fn ? webLine(call) : undefined) ??
    toolLine({ ...call, callable }, { kind: kindInSentence })
  )
}

/** The line of a call that carries none, from what it brought: a list of links
 * is a search, and a page that the call named was read. */
function webLine(
  call: ToolLineCall & { output?: string; ok?: boolean }
): ToolLine | undefined {
  const result = toolResult(call)
  const { query, url } = parseJSON(call.arguments)
  if (result?.type === "web-page" && typeof url === "string") {
    const host = webHost(result.page.url)
    return {
      icon: "web",
      action: `Read ${host}`,
      doing: `Reading ${host}`,
      done: `Read ${host}`,
    }
  }
  if (result?.type !== "web-hits" || typeof query !== "string" || !query.trim())
    return undefined
  const phrase = quoted(query)
  return {
    icon: "web",
    action: `Search for ${phrase}`,
    doing: `Searching for ${phrase}`,
    done: `Searched for ${phrase}`,
  }
}

const kindInSentence = (kind: string) => ({
  singular: lowerFirst(displayName(kind)),
  plural: lowerFirst(displayPlural(kind)),
})

/** A call's line as the transcript shows it: in the form of the call's state,
 * and after a call that ended well what its result adds. `title` is the
 * heading of the one record the call worked on (toolSubject), read for it when
 * its answer did not carry it. `approval` is the state of the approval of a
 * call that was held for one. */
export function callWords(
  call: ToolCallView,
  line: ToolLine,
  resolved: ResolvedTool,
  title?: string,
  approval = "pending"
): string {
  const form = approvalIdOf(call)
    ? approvalLineForm(approval)
    : toolLineForm(call)
  if (form !== "done") return line[form]
  return line.done + resultWords(call, line.done, resolved, title)
}

/** What a result adds to a line, after a comma. */
function resultWords(
  call: ToolCallView,
  said: string,
  resolved: ResolvedTool,
  read?: string
): string {
  const subject = toolSubject(call, resolved)
  const title = subject?.title ?? (subject && read)
  const output = parseJSON(call.output)
  switch (resolved.function) {
    case HOST_FUNCTION_QUERY: {
      if ("record" in output) return title ? `, ${quoted(title)}` : ""
      const found = output.records
      if (!Array.isArray(found)) return ""
      return `, found ${title ? quoted(title) : found.length}`
    }
    case HOST_FUNCTION_WRITE:
    case HOST_FUNCTION_EDIT:
      // A line that quotes the record's title already says which one.
      return title && !said.endsWith("”") ? `, ${quoted(title)}` : ""
    case HOST_FUNCTION_SCHEDULE: {
      const { count, status } = output
      if (typeof count === "number") return `, found ${count}`
      // One without a label is titled by its id, which names nothing.
      const named = title && title !== subject?.id && !said.endsWith("”")
      const late = typeof status === "string" && status.startsWith("already ")
      return (
        (named ? `, ${quoted(title)}` : "") +
        (late ? ", which had already ended" : "")
      )
    }
  }
  const result = resolved.function ? toolResult(call) : undefined
  if (result?.type !== "web-hits") return ""
  return result.hits.length === 1
    ? ", 1 result"
    : `, ${result.hits.length} results`
}

// ── grants, in words ───────────────────────────────────────────────────────

function permissionsOf(agent: SubstrateRecord): Record<string, unknown> {
  const held = agent.properties.permissions
  return held && typeof held === "object" && !Array.isArray(held)
    ? (held as Record<string, unknown>)
    : {}
}

function grantKinds(raw: unknown): string[] {
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  for (const item of raw) {
    const named = valueIdentity(item)
    if (named) out.push(named)
  }
  return out
}

/** A grant's kinds as words: a bare `*` is everything, a glob is a package or
 * an authority, an exact kind is its display plural. */
function grantWords(kinds: string[]): string {
  if (kinds.some((k) => k === "*")) return "All your data"
  const words = kinds.map((k) =>
    k.endsWith("/*")
      ? lowerFirst(kindPatternWords(k, displayPlural))
      : displayPlural(k)
  )
  return capitalise(joinWords(words))
}

/** The kinds an agent may read, as words, or undefined when it may read
 * nothing (the query tool is withheld without the grant). */
export function canSee(agent: SubstrateRecord): string | undefined {
  const reads = permissionsOf(agent).reads
  if (!reads || typeof reads !== "object" || Array.isArray(reads))
    return undefined
  const kinds = grantKinds((reads as Record<string, unknown>).kinds)
  return kinds.length ? grantWords(kinds) : undefined
}

/** What an agent may change, as one sentence. Holding the write tool, or the
 * one that writes later, with a write grant is changing things itself;
 * holding only `propose` is asking first, every time. */
export function canChange(agent: SubstrateRecord): string {
  const tools = agentTools(agent).map((t) => t.function)
  const writes = grantKinds(permissionsOf(agent).writes).filter(
    (k) => !isToolOwnedKind(k)
  )
  const writesItself =
    writes.length > 0 &&
    [HOST_FUNCTION_WRITE, HOST_FUNCTION_SCHEDULE].some((fn) =>
      tools.includes(fn)
    )
  const proposes = tools.includes(HOST_FUNCTION_PROPOSE)
  if (writesItself && proposes) {
    return `${grantWords(writes)}. It suggests anything you should decide yourself.`
  }
  if (writesItself) return grantWords(writes)
  if (proposes) {
    return "Nothing on its own; it suggests changes and you approve each one"
  }
  // A function tool acts within its OWN grants, which this record does not
  // carry; the tool's page says what each may do.
  if (tools.some((fn) => !HOST_FUNCTIONS.includes(fn))) {
    return "Nothing directly. Its tools can, each within what it’s allowed to do"
  }
  return "Nothing"
}

/** A few openers for an empty chat, by what the agent can do. Generic on
 * purpose: they are hints, not a script. */
export function examplePrompts(agent: SubstrateRecord | undefined): string[] {
  if (!agent) return []
  const tools = agentTools(agent).map((t) => t.function)
  const out: string[] = []
  if (tools.includes(HOST_FUNCTION_QUERY)) {
    out.push("What’s due this week?", "What changed in my data today?")
  }
  if (tools.includes(HOST_FUNCTION_WRITE)) {
    out.push("Tidy up the titles of my recent notes")
  } else if (tools.includes(HOST_FUNCTION_PROPOSE)) {
    out.push("Is anything overdue that should be rescheduled?")
  }
  if (out.length === 0) out.push("What can you help me with?")
  return out.slice(0, 3)
}

// ── providers ──────────────────────────────────────────────────────────────

/** The well-known llm/provider ids and labels, as each vendor spells its
 * name. The seeded rows are labelled by their lowercase id (`openai`), so a
 * label is looked up here before it is shown. */
const PROVIDER_NAMES: Record<string, string> = {
  openai: "OpenAI",
  anthropic: "Anthropic",
  gemini: "Gemini",
  azure: "Azure OpenAI",
  openrouter: "OpenRouter",
  ollama: "Ollama",
}

/** A provider row's name from its id alone, where the row is not at hand:
 * the vendor's spelling for a well-known id, else the id capitalised. */
export function providerName(id: string): string {
  return PROVIDER_NAMES[id.toLowerCase()] ?? capitalise(id)
}

/** A provider row's label as a person reads it: the vendor's spelling for a
 * well-known label, else the label exactly as its owner wrote it. */
export function providerLabelName(label: string): string {
  return PROVIDER_NAMES[label.toLowerCase()] ?? label
}

// ── one call, resolved ─────────────────────────────────────────────────────

/** What a call's model-facing name stands for on the agent that made it. */
export interface ResolvedTool {
  function?: string
  subagent?: string
  /** What it does, where it went to an environment (sandboxCall). */
  sandbox?: SandboxAction
}

/** What a call's name stands for. The stamped `callable` decides where the
 * call carries one: the name is the agent's alias, which the agent may have
 * renamed or dropped since, while the stamp names what ran. Without a stamp
 * (a row written before it) the name resolves on the agent as it is declared
 * now. */
export function resolveTool(
  agent: SubstrateRecord | undefined,
  name: string,
  callable?: string
): ResolvedTool {
  const stamped = callable ? callableRecord(callable) : undefined
  if (stamped?.kind === "agent") {
    return { subagent: stamped.id }
  }
  if (stamped?.kind === "function") {
    return { function: stamped.id }
  }
  const tool = agentTools(agent).find((t) => t.name === name)
  if (tool) return { function: tool.function }
  const subagent = agentSubagents(agent).find(
    (id) => id.slice(id.lastIndexOf("/") + 1) === name
  )
  if (subagent) return { subagent }
  // An agent the console could not read still names the host functions by
  // their own local names, which is what an unaliased entry records.
  const host = HOST_FUNCTIONS.find(
    (fn) => fn.slice(fn.lastIndexOf("/") + 1) === name
  )
  return host && !agent ? { function: host } : {}
}

/** The callable a call named, as the record path its rows are stamped with:
 * the stamp, else the path of what the name resolves to, else the name
 * itself. */
export function callableOf(call: ToolCallView, resolved: ResolvedTool): string {
  if (call.callable) return call.callable
  if (resolved.subagent) return `${CORE_PACKAGE}/agent/${resolved.subagent}`
  if (resolved.function) return `${CORE_PACKAGE}/function/${resolved.function}`
  return call.name
}

/** The records a read answered with, as far as its payload names them. */
export function foundRecords(
  output: string | undefined,
  limit = 8
): { kind: string; id: string; title?: string }[] {
  const records = parseJSON(output).records
  if (!Array.isArray(records)) return []
  const out: { kind: string; id: string; title?: string }[] = []
  for (const item of records) {
    if (!item || typeof item !== "object") continue
    const r = item as Record<string, unknown>
    if (typeof r.kind === "string" && typeof r.id === "string") {
      const title = envelopeTitle(r)
      out.push(
        title ? { kind: r.kind, id: r.id, title } : { kind: r.kind, id: r.id }
      )
    }
    if (out.length >= limit) break
  }
  return out
}

/** A failed call's reason, from the `{"error": …}` envelope a refusal
 * answers with. */
export function toolFailure(output: string | undefined): string | undefined {
  const parsed = parseJSON(output)
  return typeof parsed.error === "string" ? parsed.error : undefined
}

/** What each stored op did, as the verb a change is said with. */
export const CHANGE_VERBS: Record<string, string> = {
  put: "Saved",
  patch: "Changed",
  delete: "Deleted",
  merge: "Merged",
  split: "Split",
}

/** One record a call wrote. `seq` is the changelog entry, known only once the
 * engine has stamped the persisted row: the live stream carries the write's
 * answer and not its stamp. */
export interface LandedChange {
  op: string
  kind: string
  id: string
  seq?: number
}

/** What came back from one settled call, for the card's opened body. Empty
 * when the check mark already said everything, and then the card does not
 * open. */
export type ToolDetail =
  | { type: "failed"; reason?: string }
  | {
      type: "found"
      records: { kind: string; id: string; title?: string }[]
      total: number
    }
  | { type: "changed"; changes: LandedChange[] }
  | {
      type: "wrote"
      records: number
      kinds: string[]
      moreKinds: number
      thread?: string
    }
  | { type: "reply"; agent: string; text: string; thread?: string }
  | { type: "output"; raw: string }

/** A sub-agent chain's writes as the three parts of one sentence: the lead
 * ("Wrote 3 records across"), the kinds to list after it, and the tail that
 * counts the kinds past the listed ones (" and 5 more kinds"). The caller
 * names each kind, as a word or by its full reference. The overflow count
 * means nothing without listed kinds, so it is dropped with them. */
export function wroteParts(
  records: number,
  kinds: string[],
  moreKinds: number
): { lead: string; kinds: string[]; tail: string } {
  if (records === 0) return { lead: "Wrote no records", kinds: [], tail: "" }
  const noun = records === 1 ? "record" : "records"
  if (kinds.length === 0) {
    return { lead: `Wrote ${records} ${noun}`, kinds: [], tail: "" }
  }
  const more = Math.max(0, moreKinds)
  const one = kinds.length + more === 1
  return {
    lead: `Wrote ${records} ${noun} ${one ? "of" : "across"}`,
    kinds,
    tail: more ? ` and ${more} more ${more === 1 ? "kind" : "kinds"}` : "",
  }
}

/** The same sentence with every kind as a word: "Wrote 3 records across
 * task, note". */
export function wroteSentence(
  records: number,
  kinds: string[],
  moreKinds: number
): string {
  const parts = wroteParts(records, kinds, moreKinds)
  const words = parts.kinds.map((k) => lowerFirst(displayName(k))).join(", ")
  return `${parts.lead}${words ? ` ${words}` : ""}${parts.tail}`
}

/** The write tool's `op` as the changelog op it lands: create and put both
 * put a row. */
function writeOp(op: unknown): string {
  if (op === "create" || op === "put") return "put"
  return typeof op === "string" && op ? op : "patch"
}

function recordOf(value: unknown): { kind: string; id: string } | undefined {
  if (!value || typeof value !== "object") return undefined
  const r = value as Record<string, unknown>
  return typeof r.kind === "string" && typeof r.id === "string"
    ? { kind: r.kind, id: r.id }
    : undefined
}

/** What a settled call answered, by the function behind its name. `skip` is
 * the ids that render as their own cards under the line (a suggestion, a
 * batch of questions), so their stamps are not listed twice. */
export function toolDetails(
  call: ToolCallView,
  resolved: ResolvedTool,
  skip: string[] = []
): ToolDetail[] {
  if (call.ok === undefined) return []
  // A sub-agent chain's writes are said whether or not the call worked: a
  // child that failed may have written before it did. A job's row names its
  // child from the start, and what that wrote only at its end.
  const wrote =
    call.subagentWrites && call.job !== "working"
      ? { type: "wrote" as const, ...call.subagentWrites }
      : undefined
  if (call.ok === false) {
    const failed: ToolDetail = {
      type: "failed",
      reason: toolFailure(call.output),
    }
    return wrote ? [failed, wrote] : [failed]
  }
  const payload = parseJSON(call.output)
  const out: ToolDetail[] = []

  if (Array.isArray(payload.records)) {
    out.push({
      type: "found",
      records: foundRecords(call.output),
      total: payload.records.length,
    })
  } else if (resolved.function === HOST_FUNCTION_QUERY && "record" in payload) {
    const one = recordOf(payload.record)
    out.push({ type: "found", records: one ? [one] : [], total: one ? 1 : 0 })
  }

  const stamped = (call.changes ?? []).filter((c) => !skip.includes(c.id))
  if (stamped.length) {
    out.push({ type: "changed", changes: stamped })
  } else if (resolved.function === HOST_FUNCTION_WRITE) {
    // The live card: the write answered with the record it wrote, and the
    // stamp arrives only with the persisted row.
    const written = recordOf(payload.record)
    if (written) {
      const args = parseJSON(call.arguments)
      out.push({
        type: "changed",
        changes: [{ ...written, op: writeOp(args.op) }],
      })
    }
  }

  if (wrote) out.push(wrote)
  if (resolved.subagent) {
    const text = typeof payload.reply === "string" ? payload.reply.trim() : ""
    const thread =
      typeof payload.thread === "string" ? payload.thread : undefined
    if (text) {
      out.push({
        type: "reply",
        agent: resolved.subagent,
        text,
        // One link into the child thread: the writes line carries it where
        // the row names the thread.
        thread: wrote?.thread ? undefined : thread,
      })
    }
    return out
  }

  // A function tool answers `{output, effects}`; the output is what it
  // returned, and the effects are already the stamps above. A host function
  // answers in its own shape, read above or by its own card.
  if (!HOST_FUNCTIONS.includes(resolved.function ?? "")) {
    const returned = "output" in payload ? payload.output : undefined
    // A payload of no known shape is shown whole, unless what it named has
    // already been read out of it above.
    const raw =
      returned === undefined
        ? out.length
          ? ""
          : (call.output ?? "").trim()
        : typeof returned === "string"
          ? returned.trim()
          : JSON.stringify(returned)
    if (raw && raw !== "{}" && raw !== "null" && raw !== "[]") {
      out.push({ type: "output", raw })
    }
  }
  return out
}

// ── a suggested change, in words ───────────────────────────────────────────

/** A property key as a label: `dueAt` → "Due", `assignee` → "Assignee",
 * `startedAt` → "Started". */
export function propertyLabel(key: string): string {
  const spaced = key
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[-_]+/g, " ")
    .toLowerCase()
    .replace(/ at$/, "")
  return capitalise(spaced.trim() || key)
}

/** A decision in the words the buttons use: Apply and Dismiss. */
export const DECISION_WORDS: Record<Decision, string> = {
  proposed: "Suggested",
  accepted: "Applied",
  rejected: "Dismissed",
}

/** The label each property wears on the record page, keyed by name; a
 * property the kind never declared falls back to its key in words. */
export function changeSpecs(kind: KindInfo | undefined): Map<string, PropSpec> {
  const out = new Map<string, PropSpec>()
  if (!kind) return out
  for (const spec of [...systemSpecs(kind), ...propSpecsByName(kind)]) {
    out.set(spec.name, spec)
  }
  return out
}

export function changeLabel(key: string, spec?: PropSpec): string {
  return spec?.label ?? propertyLabel(key)
}

/** What the primary button says for each op. */
export function applyWord(op: ChangeOp): string {
  return op === "create" ? "Add it" : op === "delete" ? "Delete it" : "Apply"
}

/** The properties a new record's heading is read from, in the order kinds
 * tend to declare them. */
const HEADING_KEYS = ["name", "title", "summary", "subject"]

/** What a new record would be called, from the values a create proposes. */
export function proposedHeading(
  properties: Record<string, unknown>
): { key: string; text: string } | undefined {
  for (const key of HEADING_KEYS) {
    const value = properties[key]
    if (typeof value === "string" && value.trim()) {
      return { key, text: value.trim() }
    }
  }
  return undefined
}

/** The thread a change request's propose call came from, as its id. */
export function requestThreadId(request: SubstrateRecord): string | undefined {
  const path = readReference(request.properties.thread)?.path
  if (!path) return undefined
  return path.slice(path.lastIndexOf("/") + 1) || undefined
}

/** A judge's verdict on a gated change, from the engine's `policy/verdict`
 * audit annotation, read tolerantly: a verdict or an outcome must be there. */
export interface JudgeVerdict {
  verdict?: string
  confidence?: number
  outcome?: string
  rationale?: string
}

export function judgeVerdictOf(
  request: SubstrateRecord
): JudgeVerdict | undefined {
  const raw = request.annotations?.["policy/verdict"]
  if (typeof raw !== "object" || raw === null) return undefined
  const a = raw as Record<string, unknown>
  const out: JudgeVerdict = {
    verdict: typeof a.verdict === "string" ? a.verdict : undefined,
    confidence: typeof a.confidence === "number" ? a.confidence : undefined,
    outcome: typeof a.outcome === "string" ? a.outcome : undefined,
    rationale: typeof a.rationale === "string" ? a.rationale : undefined,
  }
  if (!out.verdict && !out.outcome) return undefined
  return out
}

/** The verdict as one sentence: "A judge said allow (82% sure): …". */
export function verdictWords(v: JudgeVerdict): string {
  const sure =
    typeof v.confidence === "number"
      ? ` (${Math.round(v.confidence * 100)}% sure)`
      : ""
  return `A judge said ${v.verdict ?? v.outcome}${sure}${v.rationale ? `: ${v.rationale}` : ""}`
}
