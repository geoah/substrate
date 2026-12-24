import { durationWords } from "@/lib/agent-runs"
import type { SubstrateRecord } from "@/lib/api/types"

/** What a tool of a sandbox does, as a button or a request names it, as a
 * running call says it and as an ended one does. */
export interface SandboxAction {
  action: string
  doing: string
  done: string
}

/** Only use these descriptions for a sandbox preset or a call the engine
 * has identified as one. A custom server can use the same tool names. */
const actions = new Map<string, [action: string, doing: string, done: string]>([
  [
    "sandbox_info",
    ["Inspect the sandbox", "Inspecting the sandbox", "Inspected the sandbox"],
  ],
  ["run_script", ["Run a script", "Running a script", "Ran a script"]],
  [
    "workspace_source",
    [
      "Search repository image",
      "Searching the repository image",
      "Searched the repository image",
    ],
  ],
  [
    "workspace_run",
    [
      "Run a script on the repository image",
      "Running a script on the repository image",
      "Ran a script on the repository image",
    ],
  ],
  [
    "workspace_cloud",
    [
      "Read Google Cloud status",
      "Reading Google Cloud status",
      "Read Google Cloud status",
    ],
  ],
  [
    "workspace_preflight",
    [
      "Check the branch and draft limits",
      "Checking the branch and draft limits",
      "Checked the branch and draft limits",
    ],
  ],
  ["workspace_open", ["Open a draft", "Opening a draft", "Opened a draft"]],
  ["workspace_read", ["Read files", "Reading files", "Read files"]],
  [
    "workspace_search",
    [
      "Search files in the draft",
      "Searching files in the draft",
      "Searched files in the draft",
    ],
  ],
  [
    "workspace_status",
    ["Check progress", "Checking progress", "Checked progress"],
  ],
  [
    "workspace_diff",
    ["Compare changes", "Comparing changes", "Compared changes"],
  ],
  ["workspace_edit", ["Edit files", "Editing files", "Edited files"]],
  [
    "workspace_take",
    [
      "Take a helper’s changes",
      "Taking a helper’s changes",
      "Took a helper’s changes",
    ],
  ],
  [
    "workspace_checkpoint",
    ["Save progress", "Saving progress", "Saved progress"],
  ],
  ["workspace_check", ["Run the check", "Running the check", "Ran the check"]],
  ["workspace_exec", ["Run a command", "Running a command", "Ran a command"]],
  [
    "workspace_cancel",
    [
      "Cancel background work",
      "Canceling background work",
      "Canceled background work",
    ],
  ],
  [
    "workspace_publish",
    [
      "Open a pull request",
      "Sending the draft to its pull request",
      "Sent the draft to its pull request",
    ],
  ],
  [
    "workspace_ci",
    [
      "Check pull request status",
      "Checking the pull request",
      "Checked the pull request",
    ],
  ],
  [
    "workspace_close",
    ["Close the draft", "Closing the draft", "Closed the draft"],
  ],
  [
    "desktop_start",
    ["Start a desktop", "Starting a desktop", "Started a desktop"],
  ],
  [
    "desktop_observe",
    ["Inspect an app", "Inspecting an app", "Inspected an app"],
  ],
  [
    "desktop_action",
    ["Control an app", "Controlling an app", "Controlled an app"],
  ],
  [
    "desktop_stop",
    ["Stop a desktop", "Stopping a desktop", "Stopped a desktop"],
  ],
])

export function sandboxAction(tool: string): string | undefined {
  return actions.get(tool)?.[0]
}

/** What a call did in an environment, from the identity its row carries
 * (`mcp:<connection>/<tool>`). `sandboxes` holds the connections that are
 * environments: the name of a tool alone says nothing about its server. */
export function sandboxCall(
  callable: string | undefined,
  sandboxes: ReadonlySet<string>
): SandboxAction | undefined {
  if (!callable?.startsWith("mcp:")) return undefined
  const cut = callable.lastIndexOf("/")
  if (cut < 0 || !sandboxes.has(callable.slice("mcp:".length, cut)))
    return undefined
  const words = actions.get(callable.slice(cut + 1))
  return words && { action: words[0], doing: words[1], done: words[2] }
}

/** Whether the server refused a chat because its environment is another one
 * than when the chat began. Nothing sent to that chat is taken any more. */
export function environmentMoved(refusal: string): boolean {
  return refusal.includes("sandbox destination changed")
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
