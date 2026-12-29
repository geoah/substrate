import type { ToolLine } from "@substrate/chat"

import { durationWords } from "@/lib/agent-runs"
import type { SubstrateRecord } from "@/lib/api/types"
import { lowerFirst } from "@/lib/kind-names"
import { refId } from "@/lib/tools"

/** What a tool of a sandbox does, as a button or a request names it, as a
 * running call says it and as an ended one does. */
export interface SandboxAction {
  action: string
  doing: string
  done: string
}

/** Frozen: these word a call that carries no line, made before the server
 * wrote one (`agents` revision 25) or on an older server. A later tool of the
 * worker brings its own line, so none is added here.
 *
 * Only use these descriptions for a sandbox preset or a call the engine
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

/** Whether a call went to an environment, from the identity its row carries
 * (`mcp:<connection>/<tool>`). `sandboxes` holds the connections that are
 * environments: the name of a tool alone says nothing about its server. */
export function isSandboxCall(
  callable: string | undefined,
  sandboxes: ReadonlySet<string>
): callable is string {
  if (!callable?.startsWith("mcp:")) return false
  const cut = callable.lastIndexOf("/")
  return cut >= 0 && sandboxes.has(callable.slice("mcp:".length, cut))
}

/** What a call without a line did in an environment. */
export function sandboxCall(
  callable: string | undefined,
  sandboxes: ReadonlySet<string>
): SandboxAction | undefined {
  if (!isSandboxCall(callable, sandboxes)) return undefined
  const words = actions.get(callable.slice(callable.lastIndexOf("/") + 1))
  return words && { action: words[0], doing: words[1], done: words[2] }
}

/** Whether the server refused a chat because its environment is another one
 * than when the chat began. Nothing sent to that chat is taken any more. */
export function environmentMoved(refusal: string): boolean {
  return refusal.includes("sandbox destination changed")
}

export type WatchStatusTone = "ok" | "warn" | "bad" | "neutral" | "accent"

export function watchStatus(watch: SubstrateRecord): [string, WatchStatusTone] {
  const { state, cancelRequested } = watch.properties
  if (state === "active" && cancelRequested === true)
    return ["Canceling", "warn"]
  switch (state) {
    case "active":
      return [followsPull(watch) ? "Watching" : watchDoing(watch), "accent"]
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

/** Whether what a watch is for has not begun, because the environment has no
 * room for it. The engine says so only in the summary. */
export function watchWaits(watch: SubstrateRecord): boolean {
  const { lastSummary } = watch.properties
  return (
    !followsPull(watch) &&
    typeof lastSummary === "string" &&
    lastSummary.startsWith("Waiting in line")
  )
}

/** What runs in a sandbox now, in the same words everywhere. */
export function watchDoing(watch: SubstrateRecord): string {
  if (watchWaits(watch)) return "Waiting in line"
  return watch.properties.kind === "sandboxcheck" ? "Checking" : "Running"
}

/** What a watch adds to the word beside it, if anything. The summary of work
 * in a sandbox is that same word and a count of the polls. */
export function watchSummary(
  watch: SubstrateRecord,
  now: number
): string | null {
  const { lastSummary } = watch.properties
  return (
    watchTrouble(watch, now) ??
    (followsPull(watch) && typeof lastSummary === "string" ? lastSummary : null)
  )
}

/** Where saved work stands: what runs of it now, else what it came to. A
 * draft runs what its chat runs, and a command has a task of its own. */
export function workStatus(
  task: SubstrateRecord,
  watches: SubstrateRecord[]
): { words: string; tone: WatchStatusTone; live: boolean } {
  const p = task.properties
  const thread = refId(p.thread)
  const runs = watches.find(
    (w) =>
      w.properties.state === "active" &&
      !followsPull(w) &&
      (refId(w.properties.task) === task.id ||
        (p.operation === "workspace_open" &&
          !!thread &&
          refId(w.properties.thread) === thread))
  )
  if (runs) return { words: watchDoing(runs), tone: "accent", live: true }
  const [words, tone] = taskStatus(p.phase)
  return {
    words:
      p.phase === "checking" && p.operation === "workspace_exec"
        ? "Running"
        : words,
    tone,
    live: false,
  }
}

export interface BackgroundRun {
  /** The watch that hears its end. Without one nobody tells the chat. */
  watch?: string
  waits: boolean
}

const WRAPPED = /^<mcp-tool-result .*>\n([^]*)\n<\/mcp-tool-result>$/

const WRAPPER_OPEN = /<mcp-tool-result\b(?:"[^"]*"|[^">])*>\s*/g
const WRAPPER_CLOSE = /\s*<\/mcp-tool-result>/g

/** A tool's answer without the tags the engine puts round it, for a sentence
 * that a person reads. */
export function withoutWrapper(text: string): string {
  return text.replace(WRAPPER_OPEN, "").replace(WRAPPER_CLOSE, "")
}

/** What a check or a command answered that goes on in the background, from a
 * call's row or from its approval. */
export function backgroundRun(
  output: string | undefined
): BackgroundRun | undefined {
  if (!output?.includes("running")) return undefined
  try {
    let inner = WRAPPED.exec(output)?.[1]
    let root = JSON.parse(inner ?? output) as Record<string, unknown> | null
    // Below the wrapper, `output` is what the command printed.
    if (!inner && typeof root?.output === "string") {
      inner = WRAPPED.exec(root.output)?.[1]
      if (inner) root = JSON.parse(inner) as Record<string, unknown> | null
    }
    const answer = (root?.answer ?? root) as Record<string, unknown> | null
    if (answer?.running !== true) return undefined
    return {
      watch: typeof answer.watch === "string" ? answer.watch : undefined,
      waits: !!answer.waiting,
    }
  } catch {
    return undefined
  }
}

/** The line of a call that goes on in the background. */
export function inBackground(line: ToolLine, waits: boolean): ToolLine {
  const action = lowerFirst(line.action)
  return {
    ...line,
    doing: waits
      ? `Waiting in line to ${action}`
      : `${line.doing} in the background`,
    done: `Asked to ${action} in the background`,
  }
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
    case "taken":
      return ["Taken over", "ok"]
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
 * runs in it now, then where its latest work stands. */
export function sandboxStanding(
  latest: SubstrateRecord | undefined,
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
  // One that waits behind one that runs is not what the sandbox is at.
  const runs = watches.filter((w) => !followsPull(w))
  const doing = runs.find((w) => !watchWaits(w)) ?? runs[0]
  if (doing)
    return {
      words: watchDoing(doing),
      tone: "accent",
      live: true,
      pressing: true,
    }
  if (latest) {
    const { words, tone } = workStatus(latest, [])
    const checking = latest.properties.phase === "checking"
    return { words, tone, live: checking, pressing: checking }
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
    !["published", "merged", "closed", "taken"].includes(String(p.phase)) &&
    typeof p.expiresAt === "string" &&
    Date.parse(p.expiresAt) > now
  )
}
