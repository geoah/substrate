/** What the engine tells a conversation about the things it waits for, as one
 * line: a pull request it follows to its merge, or a check or command that ran
 * in its sandbox's background (internal/engine/agentpullwatch.go and
 * agentwatches.go). The row's `next` is the engine's words to the model and is
 * never shown. */

import type { TurnView } from "@/lib/api/transcript"
import { safeHttpsUrl } from "@/lib/workspace-diff"

export interface WatchNotice {
  tone: "ok" | "bad" | "quiet"
  /** The line, cut where the pull request stands when there is one. */
  before: string
  after: string
  pull?: { number: number; url: string | null }
}

type Envelope = Record<string, unknown>

const EVENTS = new Set([
  "workspaceWatchEvent",
  "workspaceWatchCompleted",
  "workspaceWatchCanceled",
  "workspaceWatchExpired",
])

export function watchNoticeOf(
  turn: Pick<TurnView, "role" | "content">
): WatchNotice | undefined {
  if (turn.role !== "system" || !turn.content.trim().startsWith("{"))
    return undefined
  let env: Envelope
  try {
    const parsed: unknown = JSON.parse(turn.content)
    if (typeof parsed !== "object" || parsed === null) return undefined
    env = parsed as Envelope
  } catch {
    return undefined
  }
  if (typeof env.event !== "string" || !EVENTS.has(env.event)) return undefined
  return env.kind === "githubci" ? pullNotice(env) : sandboxNotice(env)
}

function pullNotice(env: Envelope): WatchNotice {
  const number = count(env.prNumber)
  const line = (
    tone: WatchNotice["tone"],
    before: string,
    after = ""
  ): WatchNotice =>
    number > 0
      ? { tone, before, after, pull: { number, url: safeHttpsUrl(env.prUrl) } }
      : { tone, before: `${before}the pull request`, after }
  if (env.event === "workspaceWatchExpired")
    return line("quiet", "Stopped following ")
  const total = count(env.total)
  const failing = count(env.failing)
  switch (env.reason) {
    case "ci_passed":
      return total === 1
        ? line("ok", "The check passed on ")
        : line("ok", `All ${total} checks passed on `)
    case "ci_failed":
      return line(
        "bad",
        `${failing} of ${total} ${total === 1 ? "check" : "checks"} failed on `,
        count(env.pending) > 0 ? " while others still run" : ""
      )
    case "review_activity":
      return line("quiet", "New review activity on ")
    case "pr_conflict":
      return line("bad", "", " conflicts with its base branch")
    case "pr_merged":
      return line("ok", "", " was merged")
    case "pr_closed":
      return line("quiet", "", " was closed without being merged")
    case "poll_failed":
    case "access_lost":
      return line("bad", "Stopped following ", ", which could not be read")
    // Written before a pull request was followed past a move of its base.
    case "base_changed":
      return line("quiet", "The base branch moved on under ")
    default:
      return line("quiet", "News on ")
  }
}

function sandboxNotice(env: Envelope): WatchNotice {
  const what =
    env.kind === "sandboxexec"
      ? "The background command"
      : "The background check"
  const line = (tone: WatchNotice["tone"], did: string): WatchNotice => ({
    tone,
    before: `${what} ${did}`,
    after: "",
  })
  if (env.event === "workspaceWatchCanceled")
    return line("quiet", "was canceled")
  if (env.event === "workspaceWatchExpired")
    return line("bad", "did not report back in time")
  if (typeof env.error === "string" && env.error)
    return line("bad", "was lost: the sandbox did not answer")
  if (typeof env.exitCode !== "number") return line("bad", "was interrupted")
  if (env.exitCode !== 0)
    return line("bad", `failed with exit code ${env.exitCode}`)
  return line("ok", env.kind === "sandboxexec" ? "finished" : "passed")
}

function count(value: unknown): number {
  return typeof value === "number" && Number.isInteger(value) && value > 0
    ? value
    : 0
}
