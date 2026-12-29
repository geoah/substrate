/** Approvals (decision record 0254): an agent's call of a function declaring
 * `approval: required` lands an llm/approval instead of running, and the
 * owner approves or declines it here. Approving is ONE CAS'd patch moving
 * the record to `approved`; the engine then runs exactly the stored call and
 * reports the outcome into the conversation, which resumes the agent.
 *
 * The arguments are MODEL-AUTHORED: they render as plain untrusted text, and
 * what the decision sends is the state, and with a decline what the person
 * typed (decision record 0371), never anything derived from them. */

import { serverToolLine, type ToolLine } from "@substrate/chat"
import { queryOptions } from "@tanstack/react-query"

import { walkPages } from "@/lib/api/compacted"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME, serverNow } from "@/lib/api/http"
import {
  fetchRecordsPage,
  patchRecord,
  recordQueryOptions,
  recordsQueryOptions,
} from "@/lib/api/records"
import type { SubstrateRecord } from "@/lib/api/types"
import { APPROVAL_KIND, CORE_PACKAGE, LLM_PACKAGE } from "@/lib/core-kinds"
import { parsePublishedPullRequest } from "@/lib/workspace-diff"
import { readReference } from "./types"

/** The collection segment of the approval kind (decision 0033). */
export const APPROVAL_NAME = "approval"

export type ApprovalState =
  "pending" | "approved" | "denied" | "running" | "done" | "failed"

/** One argument of the held call, as the card lists it. */
export interface ApprovalArgument {
  name: string
  label: string
  value: string
}

export interface ApprovalView {
  id: string
  version: number
  state: ApprovalState
  tool: string
  /** The asking agent's identity, `<authority>/<package>/<name>`. */
  agent: string
  /** The function the call would run, by identity. */
  function: string
  /** Remote calls name the server record and tool separately from the alias. */
  mcp?: {
    server: string
    tool: string
    sandbox?: boolean
    /** The sandbox's environment variables that go with the call, by name:
     * those with a plain value and those with a secret one. */
    variables: string[]
    secretVariables: string[]
  }
  /** The thread whose agent asked, when it is not the conversation. */
  requestedIn?: string
  thread?: string
  /** How the call reads, as it was when it was asked for. */
  line?: ToolLine
  arguments: ApprovalArgument[]
  rawArguments?: Record<string, unknown>
  output?: string
  createdAt?: string
  updatedAt?: string
  finishedAt?: string
  error?: string
  /** What the owner said to the agent when they declined. */
  reason?: string
}

/** Waiting for the owner, or approved and not ended yet. */
const OPEN_STATES: readonly ApprovalState[] = ["pending", "approved", "running"]

export function isOpenApproval(state: ApprovalState): boolean {
  return OPEN_STATES.includes(state)
}

const STATES: readonly ApprovalState[] = [
  "pending",
  "approved",
  "denied",
  "running",
  "done",
  "failed",
]

/** One approval's record. */
export function approvalQueryOptions(id: string) {
  return recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, APPROVAL_NAME, id)
}

/** Whether to go on reading an approval: an ended one never changes. */
export function approvalMoves({
  state: { data },
}: {
  state: { data: SubstrateRecord | undefined }
}): boolean {
  return !data || isOpenApproval(approvalViewOf(data).state)
}

/** An agent's name from its identity: `…/assistant/secretary` is
 * "Secretary". */
export function agentWord(identity: string): string {
  const name = identity.slice(identity.lastIndexOf("/") + 1)
  return name ? name.charAt(0).toUpperCase() + name.slice(1) : "The agent"
}

/** An argument's name as a person reads it: `replyAll` is "Reply all". */
export function argumentLabel(name: string): string {
  const words = name.replace(/([a-z0-9])([A-Z])/g, "$1 $2").toLowerCase()
  return words.charAt(0).toUpperCase() + words.slice(1)
}

/** An argument's value as text: a list joined, a flag in words, anything
 * else as JSON. */
function argumentText(value: unknown): string {
  if (typeof value === "string")
    return value.trim() ? value : JSON.stringify(value)
  if (typeof value === "boolean") return value ? "Yes" : "No"
  if (typeof value === "number") return String(value)
  if (
    Array.isArray(value) &&
    value.length &&
    value.every((v) => typeof v === "string" && v.trim())
  )
    return value.join(", ")
  return JSON.stringify(value)
}

/** A reference value's referent id: the path past the referent's kind, so
 * an agent's or a function's id keeps the slashes of its own. */
function referentId(value: unknown, kind: string): string {
  const path = readReference(value)?.path ?? ""
  if (path.startsWith(`${kind}/`)) return path.slice(kind.length + 1)
  return path.slice(path.lastIndexOf("/") + 1)
}

function names(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((v): v is string => typeof v === "string")
    : []
}

const wordList = new Intl.ListFormat("en-GB", { type: "conjunction" })

/** Which environment variables go with a sandbox call, or "" for none. A
 * publication runs no command: its secrets go along to be looked for. */
export function variablesSentence(mcp: ApprovalView["mcp"]): string {
  if (!mcp) return ""
  const { variables, secretVariables } = mcp
  const secrets =
    secretVariables.length > 0
      ? `the ${secretVariables.length > 1 ? "secrets" : "secret"} ${wordList.format(secretVariables)}`
      : ""
  if (mcp.tool === "workspace_publish")
    return secrets
      ? `The sandbox gets ${secrets}, to keep ${secretVariables.length > 1 ? "their values" : "its value"} out of the pull request.`
      : ""
  const plain = wordList.format(variables)
  if (plain && secrets) return `Runs with ${plain}, and with ${secrets}.`
  return plain || secrets ? `Runs with ${plain || secrets}.` : ""
}

export function approvalViewOf(record: SubstrateRecord): ApprovalView {
  const p = record.properties
  const state = STATES.includes(p.state as ApprovalState)
    ? (p.state as ApprovalState)
    : "pending"
  const args =
    typeof p.arguments === "object" && p.arguments !== null
      ? (p.arguments as Record<string, unknown>)
      : {}
  const requestedIn = p.requestedIn
    ? referentId(p.requestedIn, `${LLM_PACKAGE}/thread`)
    : ""
  const thread = p.thread ? referentId(p.thread, `${LLM_PACKAGE}/thread`) : ""
  const mcp =
    p.mcp && typeof p.mcp === "object"
      ? (p.mcp as Record<string, unknown>)
      : undefined
  const server = readReference(mcp?.server)?.path
  const line = serverToolLine(p.line)
  return {
    id: record.id,
    version: record.version,
    state,
    tool: typeof p.tool === "string" ? p.tool : "",
    agent: referentId(p.agent, `${CORE_PACKAGE}/agent`),
    function: referentId(p.function, `${CORE_PACKAGE}/function`),
    ...(server && typeof mcp?.tool === "string"
      ? {
          mcp: {
            server,
            tool: mcp.tool,
            sandbox: mcp.sandbox === true,
            variables: names(mcp.variables),
            secretVariables: names(mcp.secretVariables),
          },
        }
      : {}),
    ...(requestedIn ? { requestedIn } : {}),
    ...(thread ? { thread } : {}),
    ...(line ? { line } : {}),
    arguments: Object.entries(args)
      .filter(([, v]) => v !== undefined)
      .map(([name, v]) => ({
        name,
        label: argumentLabel(name),
        value: argumentText(v),
      })),
    ...(Object.keys(args).length > 0 ? { rawArguments: args } : {}),
    ...(typeof p.output === "string" && p.output ? { output: p.output } : {}),
    ...(record.createdAt ? { createdAt: record.createdAt } : {}),
    ...(record.updatedAt ? { updatedAt: record.updatedAt } : {}),
    ...(typeof p.finishedAt === "string" && p.finishedAt
      ? { finishedAt: p.finishedAt }
      : {}),
    ...(typeof p.error === "string" && p.error ? { error: p.error } : {}),
    ...(typeof p.reason === "string" && p.reason ? { reason: p.reason } : {}),
  }
}

/** A decision on a waiting call. Only a decline may say something to the
 * agent: the engine refuses words with a yes. */
export type ApprovalAnswer =
  { approve: true } | { approve: false; reason: string }

/** Approve or decline one approval, against the version the owner read. */
export function decideApproval(
  approval: Pick<ApprovalView, "id" | "version">,
  answer: ApprovalAnswer
): Promise<SubstrateRecord> {
  const reason = answer.approve ? "" : answer.reason.trim()
  return patchRecord(
    CORE_AUTHORITY,
    LLM_PACKAGE_NAME,
    APPROVAL_NAME,
    approval.id,
    {
      properties: {
        state: answer.approve ? "approved" : "denied",
        ...(reason ? { reason } : {}),
      },
      ifVersion: approval.version,
    }
  )
}

/** The approvals asked on one conversation that are still open. */
export function openApprovalsQueryOptions(thread: string) {
  return recordsQueryOptions({
    kinds: [APPROVAL_KIND],
    filter: {
      referencing: {
        ref: `${LLM_PACKAGE}/thread/${thread}`,
        property: "thread",
      },
      properties: { state: { in: [...OPEN_STATES] } },
    },
    first: 100,
  })
}

/** The approvals a sub-agent asked for in its own conversation, `thread`. */
export function subagentApprovalsQueryOptions(thread: string) {
  return recordsQueryOptions({
    kinds: [APPROVAL_KIND],
    filter: {
      referencing: {
        ref: `${LLM_PACKAGE}/thread/${thread}`,
        property: "requestedIn",
      },
    },
    orderBy: "createdAt:desc",
    first: 100,
  })
}

/** The pull request that a draft had when this publication of it was asked
 * for, and the draft's revision that it had by then: one that went through on
 * the same conversation before opened it, or added to it. Null where there was
 * none, so that this one opens it. */
export function earlierPullRequestQueryOptions(view: ApprovalView | undefined) {
  return queryOptions({
    queryKey: ["earlier-pull-request", view?.id],
    // What went before a call never changes.
    staleTime: Infinity,
    queryFn: async ({
      signal,
    }): Promise<{ number: number; revision: unknown } | null> => {
      const task = view?.rawArguments?.task
      if (!view?.thread || !view.createdAt || !task) return null
      const { records } = await fetchRecordsPage(
        {
          kinds: [APPROVAL_KIND],
          filter: {
            referencing: {
              ref: `${LLM_PACKAGE}/thread/${view.thread}`,
              property: "thread",
            },
            properties: { state: { eq: "done" }, tool: { eq: view.tool } },
          },
          orderBy: "createdAt:desc",
          first: 20,
        },
        signal
      )
      for (const record of records) {
        const earlier = approvalViewOf(record)
        if (
          earlier.rawArguments?.task !== task ||
          Date.parse(record.createdAt) >= Date.parse(view.createdAt)
        )
          continue
        const pull = parsePublishedPullRequest(earlier.output)
        if (pull)
          return {
            number: pull.number,
            revision: earlier.rawArguments.revision,
          }
      }
      return null
    },
  })
}

export interface DesktopSession {
  id: string
  version: number
  server: string
  app?: string
  expiresAt: string
  requested: boolean
  failed: boolean
}

/** The engine stamps desktopExpiresAt from the worker's successful start.
 * Look up the root conversation, including starts in child threads and
 * before the loaded transcript. Keep the clock out of the cache key. */
export function desktopSessionsQueryOptions(thread: string) {
  return queryOptions({
    queryKey: ["records", [APPROVAL_KIND], "desktops", thread],
    queryFn: async ({ signal }): Promise<DesktopSession[]> => {
      const filter = {
        referencing: {
          ref: `${LLM_PACKAGE}/thread/${thread}`,
          property: "thread",
        },
        properties: { desktopExpiresAt: { gt: serverNow().toISOString() } },
      }
      const { pages } = await walkPages(
        `desktop sessions ${thread}`,
        (after: string | undefined) =>
          fetchRecordsPage(
            { kinds: [APPROVAL_KIND], filter, first: 500, after },
            signal
          ),
        (page) => page.cursor || undefined
      )
      return pages
        .flatMap((page) => page.records)
        .flatMap((record) => {
          const { desktopExpiresAt, desktopStop } = record.properties
          const view = approvalViewOf(record)
          if (
            view.state !== "done" ||
            !view.mcp?.sandbox ||
            view.mcp.tool !== "desktop_start" ||
            typeof desktopExpiresAt !== "string" ||
            !Number.isFinite(Date.parse(desktopExpiresAt)) ||
            desktopStop === "stopped"
          )
            return []
          return [
            {
              id: view.id,
              version: view.version,
              server: view.mcp.server,
              app: view.arguments.find((arg) => arg.name === "app")?.value,
              expiresAt: desktopExpiresAt,
              requested: desktopStop === "requested",
              failed: desktopStop === "failed",
            },
          ]
        })
    },
  })
}

/** The engine recovers the session and server from the original approval.
 * The client can ask to stop that one desktop, against the version read. */
export function requestDesktopStop(
  approval: Pick<ApprovalView, "id" | "version">
) {
  return patchRecord(
    CORE_AUTHORITY,
    LLM_PACKAGE_NAME,
    APPROVAL_NAME,
    approval.id,
    {
      properties: { desktopStop: "requested" },
      ifVersion: approval.version,
    }
  )
}
