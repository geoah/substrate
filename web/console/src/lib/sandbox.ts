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
      return "Pull request CI"
    default:
      return "Background watch"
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
    case "closed":
      return ["Discarded", "neutral"]
    default:
      return ["Outcome unconfirmed", "warn"]
  }
}

export function liveWorkspace(draft: SubstrateRecord, now: number) {
  const p = draft.properties
  return (
    p.operation === "workspace_open" &&
    p.phase !== "published" &&
    p.phase !== "closed" &&
    typeof p.expiresAt === "string" &&
    Date.parse(p.expiresAt) > now
  )
}
