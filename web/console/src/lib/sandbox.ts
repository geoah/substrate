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
