import { durationWords } from "@/lib/agent-runs"
import type { SubstrateRecord } from "@/lib/api/types"

/** Only use these descriptions for a sandbox preset or a call the engine
 * has identified as one. A custom server can use the same tool names. */
const actions = new Map([
  ["sandbox_info", "Inspect the sandbox"],
  ["run_script", "Run a script"],
  ["workspace_source", "Search repository image"],
  ["workspace_run", "Run a script on the repository image"],
  ["workspace_cloud", "Read Google Cloud status"],
  ["workspace_preflight", "Check the branch and draft limits"],
  ["workspace_open", "Open a working copy"],
  ["workspace_read", "Read files"],
  ["workspace_search", "Search files in the working copy"],
  ["workspace_status", "Check progress"],
  ["workspace_diff", "Compare changes"],
  ["workspace_edit", "Edit files"],
  ["workspace_checkpoint", "Save progress"],
  ["workspace_check", "Run checks"],
  ["workspace_exec", "Run a command in the working copy"],
  ["workspace_cancel", "Cancel background work"],
  ["workspace_publish", "Open a pull request"],
  ["workspace_ci", "Check pull request status"],
  ["workspace_close", "Discard the working copy"],
  ["desktop_start", "Start a desktop"],
  ["desktop_observe", "Inspect an app"],
  ["desktop_action", "Control an app"],
  ["desktop_stop", "Stop a desktop"],
])

export function sandboxAction(tool: string) {
  return actions.get(tool)
}

export type WatchStatusTone = "ok" | "warn" | "bad" | "neutral" | "accent"

export function watchStatus(
  state: unknown,
  cancelRequested?: boolean
): [string, WatchStatusTone] {
  if (state === "active" && cancelRequested) return ["Canceling", "warn"]
  switch (state) {
    case "active":
      return ["Watching", "accent"]
    case "completed":
      return ["Completed", "ok"]
    case "failed":
      return ["Failed", "bad"]
    case "canceled":
      return ["Canceled", "neutral"]
    case "expired":
      return ["Expired", "warn"]
    default:
      return ["Pending", "neutral"]
  }
}

export function watchKindLabel(kind: unknown): string {
  switch (kind) {
    case "sandboxcheck":
      return "Workspace check"
    case "sandboxexec":
      return "Workspace command"
    case "githubci":
      return "Pull request"
    default:
      return "Background work"
  }
}

/** A pull request is followed until it is merged or closed, and needs no
 * sandbox for that. Every other watch waits for work in one. */
export function followsPull(watch: SubstrateRecord): boolean {
  return watch.properties.kind === "githubci"
}

/** What a watch gets no answer from and for how long, once that has gone on
 * for a few polls. Its summary is from before. */
export function watchTrouble(
  watch: SubstrateRecord,
  now: number
): string | null {
  const { failures, failingSince } = watch.properties
  if (typeof failures !== "number" || failures < 3) return null
  const since =
    typeof failingSince === "string" ? Date.parse(failingSince) : Number.NaN
  if (Number.isNaN(since)) return null
  const who = followsPull(watch) ? "GitHub" : "the sandbox"
  return `No answer from ${who} for ${durationWords(Math.max(now - since, 0))}. It tries again by itself.`
}

export function taskStatus(phase: unknown): [string, WatchStatusTone] {
  switch (phase) {
    case "completed":
      return ["Completed", "ok"]
    case "checking":
      return ["Checking", "accent"]
    case "interrupted":
      return ["Interrupted", "warn"]
    case "failed":
    case "check failed":
      return ["Failed", "bad"]
    case "opened":
      return ["Opened", "neutral"]
    case "edited":
      return ["Changes saved", "neutral"]
    case "checked":
    case "verified":
      return ["Checks passed", "ok"]
    case "published":
      return ["Pull request opened", "ok"]
    case "merged":
      return ["Merged", "ok"]
    case "closed":
      return ["Discarded", "neutral"]
    default:
      return ["Outcome unconfirmed", "warn"]
  }
}

export interface SandboxStanding {
  words: string
  tone: WatchStatusTone
  live: boolean
  /** Something runs in it, or something about it gets no answer: the person
   * may want to look, so a narrow screen still says it. */
  pressing: boolean
}

/** What a chat's sandbox is at, in a word or two: trouble first, then what
 * runs in it now, then where its draft stands. */
export function sandboxStanding(
  phase: unknown,
  watches: SubstrateRecord[],
  now: number
): SandboxStanding | undefined {
  if (watches.some((w) => watchTrouble(w, now) !== null))
    return {
      words: "Having trouble",
      tone: "warn",
      live: false,
      pressing: true,
    }
  const checking = phase === "checking"
  if (checking || !watches.every(followsPull))
    return {
      words: checking ? "Checking" : "Running",
      tone: "accent",
      live: true,
      pressing: true,
    }
  if (phase !== undefined) {
    const [words, tone] = taskStatus(phase)
    return { words, tone, live: false, pressing: false }
  }
  return watches.length > 0
    ? {
        words: "Following the pull request",
        tone: "accent",
        live: true,
        pressing: false,
      }
    : undefined
}

export function liveWorkspace(draft: SubstrateRecord, now: number) {
  const p = draft.properties
  return (
    p.operation === "workspace_open" &&
    !["published", "merged", "closed"].includes(String(p.phase)) &&
    typeof p.expiresAt === "string" &&
    Date.parse(p.expiresAt) > now
  )
}
