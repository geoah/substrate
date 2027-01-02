/** Agents: the agent registry rows, the llm/provider rows they complete
 * against, the llm/thread/llm/message transcript records, and the ndjson chat
 * stream. The agent, llm/provider, llm/thread and llm/message rows are ordinary
 * records the generic browse renders; this module adds the agent-scoped
 * reads and the one thing the record API cannot do — the streaming chat loop.
 *
 * The agent row is core's (`substrate.reamde.dev/core/agent`); the runtime
 * rows it produces — provider, thread, message, interaction — are the seeded
 * `substrate.reamde.dev/llm` package's (decision record 0077). */

import { queryOptions } from "@tanstack/react-query"

import type { VoiceCapabilitiesResponse } from "@substrate/client"

import { allowanceFields, type AllowanceLimit } from "@/lib/allowance"

import {
  createRecord,
  fetchRecordsPage,
  patchRecord,
  recordsQueryOptions,
  type FirstPageParams,
} from "./records"
import {
  API_BASE,
  collectionPath,
  corePath,
  CORE_AUTHORITY,
  CORE_PACKAGE_NAME,
  LLM_PACKAGE,
  LLM_PACKAGE_NAME,
  envelopeError,
  serverSentence,
  request,
} from "./http"
import { refId } from "@/lib/tools"
import { isBlobDigest, restoreHeldBlobs } from "./blobs"
import { startOverWhenRefused, walkPages } from "./compacted"
import { sessionRequest, sessionExpired } from "./session"
import {
  ApiError,
  readReference,
  REFERENCE_KEY,
  type Page,
  type ServerErrorCode,
  type SubstrateRecord,
  type ToolLine,
} from "./types"
import {
  AGENT_BRIDGE_KIND,
  AGENT_OVERRIDE_KIND,
  AGENT_TARGET_KIND,
  AGENT_KIND,
  ENVIRONMENT_KIND,
  GRANT_KIND,
  LLM_MODEL_KIND,
  APPROVAL_KIND,
  TASK_KIND,
  WATCH_KIND,
} from "@/lib/core-kinds"

/** The agent rows — declared agents, one per `substrate.reamde.dev/core/agent` record. */
export function agentsQueryOptions() {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: CORE_PACKAGE_NAME,
    name: "agent",
    first: 200,
    orderBy: "createdAt:desc",
  })
}

/** Where a provider row sends its completions. `wire` is the protocol, not the
 * vendor, and only `anthropic` has an endpoint of its own: there is no host
 * gateway, so an `openai` or `azure` row without a `baseURL` refuses at
 * dispatch and the console must not read it as if it would work. */
export function providerEndpoint(record: SubstrateRecord): string {
  const base = record.properties.baseURL
  if (typeof base === "string" && base) return base
  switch (record.properties.wire) {
    case "openai":
    case "azure":
      return "missing baseURL"
    default:
      return "default endpoint"
  }
}

/** Whether a provider row carries its own key, or takes one from a saved
 * secret. A secret-typed property reads
 * back redacted, so set / not set is the only question the console can answer.
 * A row runs on its own key, or on the operator's where the server supplies
 * one for that row id (`GET /api/v1/operator/defaults` says which). */
export function providerHasKey(record: SubstrateRecord): boolean {
  const { apiKey, apiKeyFrom } = record.properties
  return (typeof apiKey === "string" && apiKey !== "") || !!refId(apiKeyFrom)
}

/** Interactive conversations a person opened directly or resumed. */
export const INTERACTIVE_MODES = ["chat", "manual"]

/** Background runs started by triggers, schedules, webhooks, or API calls. */
export const AUTOMATED_MODES = ["call", "record", "schedule", "webhook"]

/** Every agent run a person may inspect, interactive or automated. */
export const CONVERSATION_MODES = [...INTERACTIVE_MODES, ...AUTOMATED_MODES]

/** How many conversations the chat list reads. */
export const CHAT_LIST_WINDOW = 100

/** The key every list of threads starts with: the chat list, the newest
 * chat, an agent's runs. A partial key, so invalidating it reaches each of
 * them whatever its filter and window, and no transcript, which lists
 * messages. */
export const THREAD_LISTS_KEY = ["records", [`${LLM_PACKAGE}/thread`]] as const

/** Interactive conversations, most recently active first, for the fallback
 * chat list before pin/archive marks. */
export function conversationsQueryOptions(first = CHAT_LIST_WINDOW) {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "thread",
    first,
    filter: { properties: { mode: { in: INTERACTIVE_MODES } } },
    orderBy: "updatedAt:desc",
  })
}

/** Background runs started by triggers, schedules, webhooks, or API calls,
 * shown under the Automated runs view on request. */
export function automatedRunsQueryOptions(page = 0) {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "thread",
    first: CHAT_LIST_WINDOW,
    ...(page > 0 && { offset: page * CHAT_LIST_WINDOW }),
    filter: { properties: { mode: { in: AUTOMATED_MODES } } },
    orderBy: "updatedAt:desc",
  })
}

/** The newest chat a person had, with whichever agent. Its own read, not the
 * chat list's first row: that list mixes in every trigger's and schedule's
 * runs, and a hundred of them would push the last chat out of its window. */
export function lastChatQueryOptions() {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "thread",
    first: 1,
    filter: { properties: { mode: { eq: "chat" } } },
    orderBy: "startedAt:desc",
  })
}

/** How many of one agent's runs its page reads: the wire's page cap
 * (`substrate.Query.First`), so every figure on the page comes from one
 * read and the page says where that read stopped. */
export const AGENT_RUNS_WINDOW = 500

/** One agent's runs, most recently active first: every thread it ran,
 * whatever started it (a chat, a trigger, another agent, a judgement).
 * Ordered by `updatedAt`, which every settle moves, so an old chat that went
 * on today is inside the read, and a read that reaches back past a moment
 * holds every run active since it. */
export function agentRunsQueryOptions(agentId: string) {
  return queryOptions({
    ...recordsQueryOptions({
      authority: CORE_AUTHORITY,
      package: LLM_PACKAGE_NAME,
      name: "thread",
      first: AGENT_RUNS_WINDOW,
      filter: {
        properties: {
          agent: {
            eq: `${CORE_AUTHORITY}/${CORE_PACKAGE_NAME}/agent/${agentId}`,
          },
        },
      },
      orderBy: "updatedAt:desc",
    }),
    enabled: Boolean(agentId),
  })
}

/** Every agent's runs, most recently active first, in one read: what the
 * repository's spend cap counts. Ordered by `updatedAt` for the reason
 * `agentRunsQueryOptions` is, so a figure over the last 24 hours knows whether
 * the read reached back that far. `deleted` reads the tombstoned runs
 * instead: the engine counts a deleted run's cost, because the money was
 * spent, and a list reads live rows or tombstones, never both. A tombstone's
 * `updatedAt` is when it was deleted, after it finished, so the same bound
 * holds for it. */
export function repositoryRunsQueryOptions({ deleted = false } = {}) {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "thread",
    first: AGENT_RUNS_WINDOW,
    orderBy: "updatedAt:desc",
    filter: deleted ? { deleted: true } : undefined,
  })
}

/** The user messages of a set of threads, oldest turn first, so the first
 * one per thread is what opened it (`openingMessages` reads it). One read for
 * the whole list: `thread` is a reference whose declaration pins the kind, so
 * bare ids are admitted. */
export function openingMessagesQueryOptions(threadIds: string[]) {
  return queryOptions({
    ...recordsQueryOptions({
      authority: CORE_AUTHORITY,
      package: LLM_PACKAGE_NAME,
      name: "message",
      first: Math.min(TRANSCRIPT_WINDOW, Math.max(threadIds.length * 2, 50)),
      filter: {
        properties: { role: { eq: "user" }, thread: { in: threadIds } },
      },
      orderBy: "turn:asc,createdAt:asc",
    }),
    enabled: threadIds.length > 0,
  })
}

/** The llm/provider rows an agent completes against. */
export function llmProvidersQueryOptions() {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "provider",
    first: 100,
  })
}

/** Whether the server answered that it does not know the llm/model kind. The
 * records read refuses an undeclared filter kind as a validation error naming
 * it (422, code `validation`, `unknown type "<kind>"`), which is what a
 * server older than the kind answers; any other refusal is a real one. */
export function modelKindUnknown(error: unknown): boolean {
  return kindUnknown(error, LLM_MODEL_KIND)
}

/** Whether a read was refused because the server does not know the kind. */
function kindUnknown(error: unknown, kind: string): boolean {
  return (
    error instanceof ApiError &&
    error.status === 422 &&
    error.code === "validation" &&
    error.message.includes(`unknown type "${kind}"`)
  )
}

/** The llm/model records: what each provider row offers and prices, and
 * what an agent's `runsOn` names (decision record 0242). Every page is read:
 * a record past the first would read as missing and move a runsOn choice the
 * engine does not move. `enabled` holds the read until a surface needs it. A
 * server older than the kind holds no model records, and its rows price from
 * their own entries alone, so its refusal reads as no records. */
export function llmModelsQueryOptions(enabled = true) {
  const params: FirstPageParams = {
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "model",
    first: 500,
  }
  return queryOptions({
    ...recordsQueryOptions(params),
    queryFn: async ({ signal }): Promise<Page> => {
      try {
        const { pages } = await walkPages(
          `${CORE_AUTHORITY}/${LLM_PACKAGE_NAME}/model`,
          (after: string | undefined) =>
            fetchRecordsPage({ ...params, after }, signal),
          (page) => page.cursor || undefined
        )
        return {
          records: pages.flatMap((page) => page.records),
          head: pages[0].head,
          generation: pages[0].generation,
        }
      } catch (error) {
        if (modelKindUnknown(error))
          return { records: [], head: 0, generation: "" }
        throw error
      }
    },
    enabled,
  })
}

/** One shared query keeps voice and budget editors on the same record. */
export function agentOverrideQueryOptions(agentId?: string) {
  const kind = AGENT_OVERRIDE_KIND
  const name = "agentoverride"
  const params: FirstPageParams = {
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name,
    first: 50,
    ...(agentId && {
      filter: { properties: { agent: { eq: `${AGENT_KIND}/${agentId}` } } },
    }),
  }
  return queryOptions({
    queryKey: [...recordsQueryOptions(params).queryKey, name],
    queryFn: async ({ signal }): Promise<SubstrateRecord[]> => {
      try {
        const { pages } = await walkPages(
          kind,
          (after: string | undefined) =>
            fetchRecordsPage({ ...params, after }, signal),
          (page) => page.cursor || undefined
        )
        return pages.flatMap((page) => page.records)
      } catch (error) {
        if (kindUnknown(error, kind)) return []
        throw error
      }
    },
  })
}

/** The override the engine reads for an agent: the first by id, where an
 * import left several. */
export function heldAgentOverride(
  records: readonly SubstrateRecord[],
  agentId: string | undefined
): SubstrateRecord | undefined {
  return records
    .filter(
      (r) =>
        !r.deletedAt &&
        readReference(r.properties.agent)?.path === `${AGENT_KIND}/${agentId}`
    )
    .sort((a, b) => (a.id < b.id ? -1 : 1))[0]
}

/** Voice providers and agent voice capabilities from `GET /api/v1/voice`. */
export function voiceCapabilitiesQueryOptions() {
  return queryOptions({
    queryKey: ["voice-capabilities"] as const,
    queryFn: ({ signal }) =>
      request<VoiceCapabilitiesResponse>(
        "GET",
        `${API_BASE}/voice`,
        undefined,
        {
          signal,
        }
      ),
  })
}

/** Patch only the edited fields. A null resets one setting to the declaration. */
export async function saveAgentOverride(
  agentId: string,
  held: SubstrateRecord | undefined,
  properties: Record<string, unknown>
): Promise<void> {
  if (held) {
    await patchRecord(
      CORE_AUTHORITY,
      LLM_PACKAGE_NAME,
      "agentoverride",
      held.id,
      { properties }
    )
    return
  }
  await createRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "agentoverride", {
    properties: {
      agent: { [REFERENCE_KEY]: `${AGENT_KIND}/${agentId}` },
      ...Object.fromEntries(
        Object.entries(properties).filter(([, v]) => v != null)
      ),
    },
  })
}

/** The standing rules for agent writes (`recordpatchpolicy`). */
export function writePoliciesQueryOptions() {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: CORE_PACKAGE_NAME,
    name: "recordpatchpolicy",
    first: 200,
  })
}

/** The policies that speak for one agent's writes: enabled, and naming the
 * agent's identity or no agent at all (an empty list matches every agent). */
export function policiesForAgent(
  agentId: string,
  policies: SubstrateRecord[]
): SubstrateRecord[] {
  return policies.filter((policy) => {
    if (policy.properties.disabled === true) return false
    const selector = policy.properties.selector
    const agents =
      selector && typeof selector === "object" && !Array.isArray(selector)
        ? (selector as Record<string, unknown>).agents
        : undefined
    if (!Array.isArray(agents) || agents.length === 0) return true
    return agents.includes(agentId)
  })
}

/** How many recent turns a thread reads on initial open so long threads
 * appear immediately without pulling hundreds of bulky tool rows up front. */
export const INITIAL_TRANSCRIPT_WINDOW = 80

/** One thread's turns, in loop order — the transcript the chat surface
 * re-reads. Ordered by `turn` then created, so tool rows sit after the
 * assistant turn that dispatched them. */
export function threadMessagesQueryOptions(
  threadId: string,
  first = INITIAL_TRANSCRIPT_WINDOW
) {
  return queryOptions({
    ...recordsQueryOptions(threadMessagesParams(threadId, first)),
    // A live chat re-reads the settled transcript once the stream ends.
    enabled: Boolean(threadId),
    // NOT the list default: `placeholderData: (prev) => prev` would hold the
    // PREVIOUS thread's transcript on screen under the next thread's id — and
    // hold it forever on a new conversation, where the query never runs.
    placeholderData: undefined,
  })
}

function threadMessagesParams(
  threadId: string,
  first = INITIAL_TRANSCRIPT_WINDOW
): FirstPageParams {
  return {
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "message",
    first,
    // `thread` is a REFERENCE property on the message.
    filter: { properties: { thread: { eq: threadId } } },
    // DESCENDING, then reversed by the reader: the page cap is a cap, and a
    // long conversation loads its newest turns first and pages older ones on
    // demand. `turn` is int-typed, so this is a numeric sort.
    orderBy: "turn:desc,createdAt:desc",
  }
}

/** Reads an older keyset page of messages for a thread when the initial
 * window ended with a `cursor`. Recovers from a `compacted` refusal by
 * clearing the saved cursor and reading the newest window again (RULE W). */
export function fetchEarlierThreadMessages(
  threadId: string,
  after: string,
  onDrop?: () => void,
  first = 100,
  signal?: AbortSignal
): Promise<{ page: Page; restarted: boolean }> {
  let cursor: string | undefined = after
  let restarted = false
  return startOverWhenRefused(
    {
      key: `thread-messages ${threadId}`,
      drop: () => {
        cursor = undefined
        restarted = true
        onDrop?.()
      },
    },
    async (resuming) => {
      if (cursor) resuming()
      const page = await fetchRecordsPage(
        { ...threadMessagesParams(threadId, first), after: cursor },
        signal
      )
      return { page, restarted }
    }
  )
}

/** How many turns of one thread the surface's full window covers. The wire
 * caps a page at 500. */
export const TRANSCRIPT_WINDOW = 500

/** The transcript in loop order, from the newest-first page the wire returns. */
export function transcriptOrder(records: SubstrateRecord[]): SubstrateRecord[] {
  return [...records].reverse()
}

// ── the chat stream ─────────────────────────────────────────────────────────

/** What ended a run that did not finish: which failure ended an `error`
 * run, which budget an `overbudget` one, what stopped a `stopped` one
 * (substrate.AgentCauses, decision 0315). The set is closed and
 * `agentcauses.golden.test.ts` holds this union to the server's. A thread
 * carries it as `cause`; the console's words for each are in
 * `lib/turn-outcome.ts` and nowhere else. */
export type TurnCause =
  | "allowance_spent"
  | "context_too_long"
  | "deadline"
  | "internal"
  | "interrupted"
  | "model_unavailable"
  | "output_filtered"
  | "output_limit"
  | "provider_billing"
  | "provider_key_refused"
  | "provider_overloaded"
  | "provider_rate_limited"
  | "provider_rejected"
  | "provider_unavailable"
  | "requested"
  | "shutdown"
  | "tool_call_limit"
  | "turn_limit"
  | "write_failed"

export interface WorkspaceCloseResult {
  discarded: boolean
}

/** One settled agent invocation (substrate.AgentResult). */
export interface AgentResult extends AllowanceLimit {
  reply: string
  /** The final reply's cutBy, even when a partial reply settled ok. */
  cutBy?: string
  thread: string
  status: string
  reason?: string
  /** What ended the run, absent on an `ok` run. A
   * string and not `TurnCause`: a newer server may send one this build does
   * not know, which reads as its `status` alone. */
  cause?: string
  /** Whole seconds the provider asked to wait, beside a cause that names a
   * wait. */
  retryAfter?: number
  /** The run ended before its work did, and the work goes on by itself: the
   * thread's next run starts without a message or a continue. */
  continues?: boolean
  effects: number
  effectsByAction?: Record<string, number>
  turns: number
  toolCalls: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
  costUSD: number
  /** The records the final reply links, as its row stores them. */
  mentions?: AgentMention[]
}

/** One record a reply links (substrate.AgentMention), read by the engine
 * when the run settled. */
export interface AgentMention {
  kind: string
  id: string
  /** The link's label as the model wrote it. */
  text: string
  /** No live record has this kind and id: the model named one that does not
   * exist, so the reply shows the label alone. */
  missing?: boolean
  /** Nothing the model saw in the run carried this record. */
  unread?: boolean
}

/** One streamed loop event (substrate.AgentEvent). */
export interface AgentEvent extends AllowanceLimit {
  kind:
    | "thread"
    | "delta"
    | "reasoning"
    | "toolStarted"
    | "toolFinished"
    | "compacted"
    | "truncated"
    | "idle"
    | "done"
    | "error"
    | "lagged"
    | "messageQueued"
    | "messageTaken"
  /** Rides the first event: the thread id, minted or continued. */
  thread?: string
  /** A streamed content delta, or on a `reasoning` event a piece of the
   * model's thinking, which arrives ahead of the turn's text. On a
   * `messageQueued` event, what the message says. */
  text?: string
  images?: string[]
  /** Tool lifecycle. `id` is the tool CALL's id and rides both sides: one turn
   * may dispatch the same tool twice, so a client pairing by name settles the
   * wrong card. It is the id the transcript's tool rows carry as
   * `toolCallId`, so a live card and its replayed row are the same card.
   * `callable` rides both sides too: the identity behind the `tool` alias, as
   * the rows stamp it. `output` rides the finished event: the dispatch's
   * result payload. On `messageQueued` and `messageTaken` (decision 0318)
   * `id` is the id of a message sent while the turn ran: its row is written,
   * then the model is handed it. */
  id?: string
  tool?: string
  callable?: string
  args?: string
  /** How the call reads to a person, the same on both sides, rendered from its
   * arguments and never from its result. */
  line?: ToolLine
  ok?: boolean
  output?: string
  /** Ride the compacted event: the loop folded older turns into a `summary`
   * message row. `tokensBefore` is the context size that triggered it and
   * `covered` the number of message rows the summary stands in for. */
  tokensBefore?: number
  covered?: number
  /** Rides the done event. */
  result?: AgentResult
  /** Rides the error event: a post-200 loop failure. */
  error?: string
  /** Rides an error event the stream itself ends with: the error's code,
   * `auth` where the stream's token no longer stands. */
  code?: ServerErrorCode
  /** Ride the error event of a turn that failed: the cause its thread
   * settled with, and the seconds the provider asked to wait. An error event
   * with no cause is the stream's own end, not the turn's. `continues` says
   * that the turn's work goes on in a next run by itself, as the result's
   * does of a turn that ended with one. */
  cause?: string
  retryAfter?: number
  continues?: boolean
  /** Rides delta, reasoning, toolStarted, toolFinished, messageQueued and
   * messageTaken: the `turn` ordinal the matching `llm/message` row carries
   * or will carry. An attach after reading the rows drops a replayed piece
   * of text and a replayed tool event whose ordinal a row it holds carries
   * (`isReplayed`). */
  turn?: number
  /** Rides delta and reasoning (decision 0317): how many Unicode code points
   * of this turn's text of that kind came before this piece. Text and
   * reasoning count apart, each from 0 with its `turn`, so a piece is
   * written where it belongs and a replay is safe to apply over what is
   * shown. Code points, not UTF-16 units: `Array.from(text).length`. */
  at?: number
  /** Rides the idle event: the thread row's status. */
  status?: string
  /** Rides a toolFinished event of a background call: `working` on the one
   * its handle answers, then where the job ended on a second toolFinished
   * under the same `id`, sent while a turn streams on the thread. */
  job?: "working" | "completed" | "failed" | "canceled"
  /** Ride the tool events (`agents` revision 8), RFC 3339 by the server's
   * clock: when the call's own dispatch started and, on toolFinished, ended,
   * as the tool row's `ran` says. On a background job's second toolFinished
   * they are the job's. */
  startedAt?: string
  finishedAt?: string
}

/** One ndjson line off the chat stream, or null (blank line / garbage). */
export function parseAgentEvent(line: string): AgentEvent | null {
  const trimmed = line.trim()
  if (!trimmed) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(trimmed)
  } catch {
    return null
  }
  if (typeof parsed !== "object" || parsed === null) return null
  const obj = parsed as Record<string, unknown>
  if (typeof obj.kind !== "string") return null
  if (Array.isArray(obj.images)) obj.images = obj.images.filter(isBlobDigest)
  else delete obj.images
  // The counts are read as numbers or not at all: a line that spells one
  // some other way must not reach a sentence that formats it.
  for (const key of ["tokensBefore", "covered", "turn", "retryAfter", "at"]) {
    if (key in obj && typeof obj[key] !== "number") delete obj[key]
  }
  for (const target of [obj, obj.result]) {
    if (!target || typeof target !== "object") continue
    if ("limitKind" in target && typeof target.limitKind !== "string")
      delete target.limitKind
    if ("retryAt" in target && typeof target.retryAt !== "string")
      delete target.retryAt
  }
  return obj as unknown as AgentEvent
}

export interface ChatHandle {
  /** Aborts the in-flight stream. The turn itself runs on: stopping it is
   * `stopThread`. */
  stop(): void
}

interface StreamHandlers {
  onEvent: (event: AgentEvent) => void
  onError?: (error: Error) => void
  onDone?: () => void
}

/** The path of a verb on one `llm/thread` record. */
function threadVerbPath(thread: string, verb: string): string {
  return `${collectionPath(CORE_AUTHORITY, LLM_PACKAGE_NAME, "thread")}/${encodeURIComponent(thread)}/${verb}`
}

/** The turn failed after its stream opened: the server's words, with the
 * cause its thread settled with, and whether its work goes on by itself. */
export class TurnFailedError extends Error {
  turnCause: string
  retryAfter?: number
  continues: boolean
  limitKind?: string
  retryAt?: string

  constructor(
    message: string,
    turnCause: string,
    retryAfter?: number,
    limit: AllowanceLimit = {},
    continues = false
  ) {
    super(message)
    this.name = "TurnFailedError"
    this.turnCause = turnCause
    this.retryAfter = retryAfter
    this.continues = continues
    if (turnCause === "allowance_spent")
      Object.assign(this, allowanceFields(limit))
  }
}

/** The connection failed, before or after the server answered: whether the
 * request took effect is unknown, unlike an `ApiError`, which is the
 * server's own answer. */
export class TransportError extends Error {}

/** Fetches an ndjson agent stream and reads it to its end. The body never
 * ends until the turn settles, so `request` cannot carry it. */
function openAgentStream(
  path: string,
  init: { method: "GET" | "POST"; body?: unknown; images?: string[] },
  handlers: StreamHandlers
): ChatHandle {
  const ctrl = new AbortController()
  const session = sessionRequest(ctrl.signal)

  void (async () => {
    // Whether the server's answer began to arrive. A fetch that rejects
    // before it may still have delivered the request.
    let answered = false
    try {
      const headers: Record<string, string> = {
        Accept: "application/x-ndjson",
      }
      if (init.body !== undefined) headers["Content-Type"] = "application/json"
      const { token, signal } = session
      if (!session.active()) return
      if (token) headers.Authorization = `Bearer ${token}`
      if (init.images?.length) {
        await restoreHeldBlobs({ images: init.images })
        if (!session.active()) return
      }
      const res = await fetch(path, {
        method: init.method,
        headers,
        body: init.body === undefined ? undefined : JSON.stringify(init.body),
        signal,
      })
      if (!session.active()) return
      answered = true
      if (res.status === 401) {
        sessionExpired()
        handlers.onError?.(new ApiError("auth", "session expired", 401))
        return
      }
      if (!res.ok) {
        // A refusal before the run started (an agent at its spend cap, a
        // running turn) is an error envelope, and its message says why.
        let body: unknown
        try {
          body = await res.json()
        } catch {
          body = undefined
        }
        // Without the server's envelope the answer is not the server's: a
        // gateway's 502, 503 or 504 can come after the server admitted the
        // turn, so it says nothing about whether the request took effect.
        const envelope = (body as { error?: { message?: unknown } } | undefined)
          ?.error
        if (typeof envelope?.message !== "string") {
          throw new TransportError(
            `the request ended with HTTP ${res.status} and no answer from the server`
          )
        }
        throw envelopeError(res.status, body)
      }
      if (!res.body) {
        throw new TransportError("the server answered without a stream")
      }
      await readAgentStream(res.body, handlers, session)
    } catch (cause) {
      if (!session.active()) return
      // An ApiError keeps its status, so a caller can tell a refusal that
      // will not change (a deleted thread) from a failure worth retrying.
      const message = (cause as Error).message || "chat stream failed"
      handlers.onError?.(
        cause instanceof ApiError || cause instanceof TransportError
          ? cause
          : new TransportError(
              answered
                ? `the connection closed while the answer was read (${message})`
                : `the connection failed before the server answered (${message})`
            )
      )
    }
  })()

  return { stop: () => ctrl.abort() }
}

/** Reads an agent stream's ndjson body to its end. A post-200 loop failure
 * arrives as an `error` event (or, from an older server, a `done` with text
 * and no result). Either routes to onError and suppresses onDone, so the
 * surface never settles a blank assistant turn on top of an error. */
export async function readAgentStream(
  body: ReadableStream<Uint8Array>,
  handlers: StreamHandlers,
  session = sessionRequest()
): Promise<void> {
  let errored = false
  const handle = (event: AgentEvent) => {
    const isError =
      event.kind === "error" ||
      (event.kind === "done" &&
        !event.result &&
        Boolean(event.error || event.text))
    if (isError) {
      errored = true
      // The stream's token no longer stands (revoked, or the person signed
      // out everywhere): the session is over, as on a 401.
      if (event.kind === "error" && event.code === "auth") {
        sessionExpired()
        handlers.onError?.(new ApiError("auth", "session expired", 401))
        return
      }
      const words =
        serverSentence(event.error || event.text || "") ||
        "the agent run failed"
      handlers.onError?.(
        event.kind === "error" && event.cause
          ? new TurnFailedError(
              words,
              event.cause,
              event.retryAfter,
              event,
              event.continues === true
            )
          : new Error(words)
      )
      return
    }
    handlers.onEvent(event)
  }

  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ""
  for (;;) {
    const { done, value } = await reader.read()
    if (!session.active()) return
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    let nl = buffer.indexOf("\n")
    for (; nl >= 0; nl = buffer.indexOf("\n")) {
      const event = parseAgentEvent(buffer.slice(0, nl))
      buffer = buffer.slice(nl + 1)
      if (event) handle(event)
      if (!session.active()) return
    }
  }
  const tail = parseAgentEvent(buffer)
  if (tail) handle(tail)
  if (!errored && session.active()) handlers.onDone?.()
}

/** One chat turn as the client sends it (substrate.ChatInput): the message,
 * the thread it continues, and the two fields the server renders into the
 * turn context after the message (decision 0196). */
/** Connected external agent bridges (`llm/agentbridge`). */
export function agentBridgesQueryOptions(enabled = true) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [AGENT_BRIDGE_KIND],
      first: 100,
    }),
    enabled,
  })
}

/** Selectable targets (`llm/agenttarget`) advertised by external bridges. */
export function agentTargetsQueryOptions(enabled = true) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [AGENT_TARGET_KIND],
      first: 200,
    }),
    enabled,
  })
}

/** The sandbox environment records: paired with llm/mcpserver rows, carrying
 * repository, base, directory, githubAccount, and runtime. */
export function environmentsQueryOptions(enabled = true, catalog = false) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [ENVIRONMENT_KIND],
      ...(catalog && { expand: ["environmentProvider", "codeRepository"] }),
      first: 100,
    }),
    enabled,
  })
}

/** Access grants linking agents to MCP servers and sandbox environments. When
 * `providerId` is omitted, lists all grants (for session environment filtering). */
export function grantsQueryOptions(providerId?: string, enabled = true) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [GRANT_KIND],
      ...(providerId
        ? {
            filter: {
              referencing: {
                property: "provider",
                ref: `${CORE_AUTHORITY}/${LLM_PACKAGE_NAME}/mcpserver/${providerId}`,
              },
            },
          }
        : {}),
      first: 200,
    }),
    enabled,
  })
}

/** Keep plans visible even after a long run has produced many workspace receipts. */
export function threadPlansQueryOptions(threadId: string) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [TASK_KIND],
      filter: {
        referencing: {
          property: "thread",
          ref: `${LLM_PACKAGE}/thread/${threadId}`,
        },
        properties: { operation: { eq: "plan" } },
      },
      orderBy: "updatedAt:desc",
      first: 30,
    }),
    enabled: Boolean(threadId),
    placeholderData: undefined,
  })
}

/** Workspace tasks recorded for one conversation thread, newest first. */
export function threadTasksQueryOptions(threadId: string, enabled = true) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [TASK_KIND],
      filter: {
        properties: { workspace: { exists: true } },
        referencing: {
          property: "thread",
          ref: `${LLM_PACKAGE}/thread/${threadId}`,
        },
      },
      expand: ["workspace"],
      orderBy: "updatedAt:desc",
      first: 20,
    }),
    placeholderData: undefined,
    enabled: enabled && Boolean(threadId),
  })
}

/** Durable background watches rooted on one conversation thread, newest first. */
export function threadWatchesQueryOptions(threadId: string, enabled = true) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [WATCH_KIND],
      filter: {
        referencing: {
          property: "rootThread",
          ref: `${LLM_PACKAGE}/thread/${threadId}`,
        },
      },
      orderBy: "updatedAt:desc",
      first: 20,
    }),
    enabled: enabled && Boolean(threadId),
  })
}

/** Active durable background watches across the repository, newest first. */
export function activeWatchesQueryOptions(enabled = true) {
  return queryOptions({
    ...recordsQueryOptions({
      kinds: [WATCH_KIND],
      filter: { properties: { state: { eq: "active" } } },
      orderBy: "updatedAt:desc",
      first: 50,
    }),
    enabled,
  })
}

/** The latest tool calls that wait for their owner or run after a yes. */
export function toolRequestsQueryOptions() {
  return recordsQueryOptions({
    kinds: [APPROVAL_KIND],
    first: 100,
    orderBy: "updatedAt:desc",
    filter: {
      properties: {
        mcp: { exists: true },
        state: { in: ["pending", "approved", "running"] },
      },
    },
  })
}

/** The latest drafts that agents opened, closed ones too. */
export function openDraftsQueryOptions() {
  return recordsQueryOptions({
    kinds: [TASK_KIND],
    first: 100,
    orderBy: "updatedAt:desc",
    expand: ["workspace", "thread"],
    filter: {
      properties: {
        operation: { eq: "workspace_open" },
        workspace: { exists: true },
      },
    },
  })
}

/** The latest work in sandboxes. */
export function recentWorkQueryOptions(first: number) {
  return recordsQueryOptions({
    kinds: [TASK_KIND],
    first,
    orderBy: "updatedAt:desc",
    expand: ["workspace", "thread"],
    filter: { properties: { workspace: { exists: true } } },
  })
}

export function closeWorkspace(id: string, ifVersion: number) {
  return request<WorkspaceCloseResult>(
    "POST",
    `${collectionPath(CORE_AUTHORITY, LLM_PACKAGE_NAME, "task")}/${encodeURIComponent(id)}/close`,
    { ifVersion }
  )
}

/** Ask the engine to cancel an active workspace watch and any running sandbox
 * background command tied to it. */
export function cancelWorkspaceWatch(watchId: string, version: number) {
  return patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "watch", watchId, {
    properties: { cancelRequested: true },
    ifVersion: version,
  })
}

export interface ExternalChatOptions {
  /** Selectable llm/agenttarget id for starting a new external thread. */
  target?: string
  /** Opaque model id advertised by the bridge. */
  model?: string
  /** Opaque session mode id advertised by the bridge or target. */
  mode?: string
  /** Optional harness-specific options. */
  options?: Record<string, unknown>
}

export interface ChatRequest {
  images?: string[]
  /** Continues an existing thread; empty or absent opens one. */
  thread?: string
  message: string
  /** Budget for a new run. A message joining a run keeps its limits. */
  effort?: "low" | "medium" | "high"
  /** Change review for this thread when a new turn starts. A new thread
   * without one starts with the agent's own (`autonomy` on its override). */
  autonomy?: "default" | "plan" | "ask" | "read" | "auto"
  /** Pin a specific llm/model record for the new thread (`CHAT_SESSION_CONFIG_REVISION`). */
  model?: string
  /** Pin the reasoning effort for the session (`CHAT_SESSION_CONFIG_REVISION`). */
  reasoningEffort?: string
  /** Pin one granted sandbox or use @none to exclude all sandbox tools. */
  environment?: string
  /** External runtime options (`EXTERNAL_AGENT_REVISION`). */
  external?: ExternalChatOptions
  /** Allowlist of connected provider account paths (`<kind>/<id>`) for the session. */
  accounts?: string[]
  /** Previous llm/thread id whose context is handed off into this new thread. */
  handoffFrom?: string
  /** The id this client chose for the message (decision 0312): the server
   * writes the user row under it, and a request that repeats it writes
   * nothing and runs nothing. */
  messageId?: string
  /** The pending question (`llm/interaction`) of `thread` this message
   * answers in the person's own words (decision 0327): the server resolves
   * it with the message, and the turn that reads the message is the only
   * one that follows. It needs `thread` and `messageId`. */
  repliesTo?: string
  /** The client's IANA zone; absent falls back to the repository's
   * `substrate.reamde.dev/llm/timezone` setting, then UTC. */
  timezone?: string
  /** The record paths (`<kind>/<id>`) the message is about, at most
   * eight, each read under the agent's grant. */
  context?: string[]
}

/** The browser's IANA zone, or undefined where it names none. */
export function browserTimezone(): string | undefined {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined
  } catch {
    return undefined
  }
}

/** The revision of the server's `agents` feature that takes a chat body's
 * `messageId` and serves a thread's `continue` (decision 0312). A console
 * bundled in an app meets older servers, which refuse the field as unknown
 * and answer the route 404. */
export const OWN_MESSAGE_ID_REVISION = 3

/** The revision of the server's `agents` feature whose streams say where
 * each piece of text belongs (`at`) and whose resumed chat runs stream
 * (decision 0317). Below it a piece is appended, so an attach starts its
 * overlay over. */
export const STREAM_POSITIONS_REVISION = 5

/** The revision of the server's `agents` feature that takes a message sent
 * to a thread a chat turn runs on (decision 0318): the message joins that
 * turn, and the stream says when it is queued and when the model is handed
 * it. Below it the same send is refused as busy. */
export const MESSAGE_DURING_RUN_REVISION = 6

/** The revision of the server's `agents` feature that takes a chat body's
 * `repliesTo`, a question answered with the message that names it, and
 * whose resolved questions, approvals and change requests link whose hand
 * resolved them (decision 0327). Below it the server refuses the field as
 * unknown, and a filter on the link as an undeclared property. */
export const REPLY_IN_WORDS_REVISION = 7

/** Older servers refuse an unknown field in the chat body. */
export const CHAT_EFFORT_REVISION = 9
export const CHAT_AUTONOMY_REVISION = 11
export const CHAT_SESSION_CONFIG_REVISION = 12
export const WORKSPACE_WATCH_REVISION = 13
export const SANDBOX_CATALOG_REVISION = 17
/** The agent opens the sandbox a chat needs, and its new chats start with the
 * review its override names. */
export const AGENT_SANDBOX_REVISION = 18

/** A message into a thread that already ran may name another `model`, which
 * the thread keeps. Below it the server refuses one. */
export const CHAT_MODEL_SWITCH_REVISION = 22

/** External agent runtimes, bridges, targets and `ChatRequest.external`. */
export const EXTERNAL_AGENT_REVISION = 26

/** Approvals on older servers have no desktop expiry to filter on. */
export const DESKTOP_STOP_REVISION = 10

/** An id for a message this client is about to send: a UUID, which is a
 * legal record id. The fallback is for a page served without a secure
 * context, where `randomUUID` is absent. */
export function newMessageId(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID()
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")
}

/** Open or continue a thread against an agent with one user message and stream
 * the run: one AgentEvent per line (thread first, deltas and tool lifecycle as
 * they happen, one done event carrying the AgentResult). The turn runs on the
 * server whether or not this stream stays open; `attachThread` picks it up
 * again.
 *
 * The message goes under `messageId`, so the same call made again is safe: a
 * message the server already holds writes nothing and runs nothing, and the
 * stream is the `thread` event and then what an attach answers (the running
 * turn, or one `idle` line).
 *
 * Sent to a thread a chat turn runs on, with a `messageId`, the message
 * joins that turn (`MESSAGE_DURING_RUN_REVISION`): the stream is again the
 * `thread` event and then that turn's. */
export function streamChat(
  opts: {
    agent: string
    /** Continues an existing thread; empty opens one. */
    thread?: string
    message: string
    images?: string[]
    effort?: ChatRequest["effort"]
    autonomy?: ChatRequest["autonomy"]
    /** Session model, reasoning effort, environment, account allowlist, and
     * handoff thread (`CHAT_SESSION_CONFIG_REVISION`). */
    model?: string
    reasoningEffort?: string
    environment?: string
    external?: ExternalChatOptions
    accounts?: string[]
    handoffFrom?: string
    /** The id this client chose for the message (`newMessageId`). Left out
     * for a server that does not take one (`OWN_MESSAGE_ID_REVISION`): it
     * refuses a body field it does not know. */
    messageId?: string
    /** The records the message is about, as record paths. */
    context?: string[]
    /** The pending question of `thread` the message answers
     * (`REPLY_IN_WORDS_REVISION`); sent only with a `messageId`. */
    repliesTo?: string
  } & StreamHandlers
): ChatHandle {
  const body: ChatRequest = {
    thread: opts.thread ?? "",
    message: opts.message,
    timezone: browserTimezone(),
  }
  if (opts.images?.length) body.images = opts.images
  if (opts.messageId) body.messageId = opts.messageId
  if (opts.effort) body.effort = opts.effort
  if (opts.autonomy) body.autonomy = opts.autonomy
  if (opts.model) body.model = opts.model
  if (opts.reasoningEffort) body.reasoningEffort = opts.reasoningEffort
  if (opts.environment) body.environment = opts.environment
  if (opts.external) body.external = opts.external
  if (opts.accounts !== undefined) body.accounts = opts.accounts
  if (opts.handoffFrom) body.handoffFrom = opts.handoffFrom
  if (opts.repliesTo && opts.messageId) body.repliesTo = opts.repliesTo
  if (opts.context?.length) body.context = opts.context
  return openAgentStream(
    `${corePath("agent", opts.agent)}/chat`,
    { method: "POST", body, images: opts.images },
    opts
  )
}

/** Attach to the chat turn running on a thread: what it emitted so far, then
 * live events, ending with `done`. With nothing running the stream is one
 * `idle` event carrying the thread's status. */
export function attachThread(
  opts: { thread: string } & StreamHandlers
): ChatHandle {
  return openAgentStream(
    threadVerbPath(opts.thread, "events"),
    { method: "GET" },
    opts
  )
}

/** Go on with a thread whose last turn stopped, ran out of budget or failed,
 * with no new message: the stored rows are the whole conversation, and the
 * stream is a chat turn's. A thread a turn runs on is refused with the
 * reason `thread_busy`, and one whose last turn finished with
 * `nothing_to_continue`. */
export function continueThread(
  opts: { thread: string } & StreamHandlers
): ChatHandle {
  return openAgentStream(
    threadVerbPath(opts.thread, "continue"),
    { method: "POST" },
    opts
  )
}

/** Stop the chat turn running on a thread. Resolves with the settled result
 * once the turn has settled (`status: "stopped"` unless it finished first);
 * any attached stream ends with the same `done`. */
export function stopThread(thread: string): Promise<AgentResult> {
  return request<AgentResult>("POST", threadVerbPath(thread, "stop"))
}

/** The assistant reply a settled thread carries — the newest assistant
 * message's content, read back off the transcript. */
export function lastAssistantReply(
  messages: SubstrateRecord[]
): string | undefined {
  for (let i = messages.length - 1; i >= 0; i--) {
    const p = messages[i].properties
    if (p.role === "assistant" && typeof p.content === "string" && p.content) {
      return p.content
    }
  }
  return undefined
}
