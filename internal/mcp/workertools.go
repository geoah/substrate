package mcp

import "github.com/geoah/substrate/internal/vocabulary"

// WorkerTool is what a tool of a sandbox worker is called and how a call of it
// reads to a person (decision record 0381).
type WorkerTool struct {
	Title string
	Line  *vocabulary.Line
}

// WorkerTools are the tools of the two workers that ship with the substrate,
// `cmd/substrate-sandbox` and `internal/agentdesktop`. A worker sends these words with its tools. The engine has them too, for a
// worker of an earlier release, which sends none. An argument that is optional
// in any configuration of a worker sits in a bracketed phrase.
var WorkerTools = map[string]WorkerTool{
	"sandbox_info": {
		"Inspect the sandbox", MustLine("tool",
			"Inspect the sandbox",
			"Inspecting the sandbox",
			"Inspected the sandbox"),
	},
	"run_script": {
		"Run a script", MustLine("command",
			"Run a script",
			"Running a script",
			"Ran a script"),
	},
	"workspace_source": {
		"Search repository image", MustLine("files",
			"Search the repository image[ for “{query}”]",
			"Searching the repository image[ for “{query}”]",
			"Searched the repository image[ for “{query}”]"),
	},
	"workspace_run": {
		"Run a script on the repository image", MustLine("command",
			"Run a script on the repository image",
			"Running a script on the repository image",
			"Ran a script on the repository image"),
	},
	"workspace_cloud": {
		"Read Google Cloud status", MustLine("tool",
			"Read Google Cloud status",
			"Reading Google Cloud status",
			"Read Google Cloud status"),
	},
	"workspace_status": {
		"Check progress", MustLine("tool",
			"Check progress",
			"Checking progress",
			"Checked progress"),
	},
	"workspace_preflight": {
		"Check the branch and draft limits", MustLine("tool",
			"Check the branch and draft limits",
			"Checking the branch and draft limits",
			"Checked the branch and draft limits"),
	},
	"workspace_open": {
		"Open a draft", MustLine("files",
			"Open a draft[ for “{goal}”]",
			"Opening a draft[ for “{goal}”]",
			"Opened a draft[ for “{goal}”]"),
	},
	"workspace_read": {
		"Read files", MustLine("files",
			"Read [`{path|glob}` in ]the draft",
			"Reading [`{path|glob}` in ]the draft",
			"Read [`{path|glob}` in ]the draft"),
	},
	"workspace_search": {
		"Search files in the draft", MustLine("files",
			"Search the draft for “{query}”",
			"Searching the draft for “{query}”",
			"Searched the draft for “{query}”"),
	},
	"workspace_edit": {
		"Edit files", MustLine("files",
			"Edit [`{path}` in ]the draft",
			"Editing [`{path}` in ]the draft",
			"Edited [`{path}` in ]the draft"),
	},
	"workspace_take": {
		"Take a helper’s changes", MustLine("files",
			"Take a helper’s changes",
			"Taking a helper’s changes",
			"Took a helper’s changes"),
	},
	"workspace_checkpoint": {
		"Save progress", MustLine("files",
			"Save progress",
			"Saving progress",
			"Saved progress"),
	},
	"workspace_check": {
		"Run the check", MustLine("command",
			"Run the check `{command}`",
			"Running the check `{command}`",
			"Ran the check `{command}`"),
	},
	"workspace_exec": {
		"Run a command", MustLine("command",
			"Run `{command}`",
			"Running `{command}`",
			"Ran `{command}`"),
	},
	"workspace_cancel": {
		"Cancel background work", MustLine("tool",
			"Cancel background work",
			"Canceling background work",
			"Canceled background work"),
	},
	"workspace_diff": {
		"Compare changes", MustLine("files",
			"Compare changes",
			"Comparing changes",
			"Compared changes"),
	},
	"workspace_ci": {
		"Check pull request status", MustLine("tool",
			"Check pull request status",
			"Checking the pull request",
			"Checked the pull request"),
	},
	"workspace_publish": {
		"Open a pull request", MustLine("tool",
			"Open a pull request[ “{title}”]",
			"Sending the draft to its pull request[ “{title}”]",
			"Sent the draft to its pull request[ “{title}”]"),
	},
	"workspace_confirm": {
		"Confirm the pull request", MustLine("tool",
			"Confirm the pull request",
			"Confirming the pull request",
			"Confirmed the pull request"),
	},
	"workspace_close": {
		"Close the draft", MustLine("files",
			"Close the draft",
			"Closing the draft",
			"Closed the draft"),
	},
	"desktop_start": {
		"Start a desktop", MustLine("tool",
			"Start a desktop",
			"Starting a desktop",
			"Started a desktop"),
	},
	"desktop_observe": {
		"Inspect an app", MustLine("tool",
			"Inspect an app",
			"Inspecting an app",
			"Inspected an app"),
	},
	"desktop_action": {
		"Control an app", MustLine("tool",
			"Control an app",
			"Controlling an app",
			"Controlled an app"),
	},
	"desktop_stop": {
		"Stop a desktop", MustLine("tool",
			"Stop a desktop",
			"Stopping a desktop",
			"Stopped a desktop"),
	},
}

// Worded is a worker's tool with its title and its line.
func Worded(tool Tool) Tool {
	words := WorkerTools[tool.Name]
	tool.Title, tool.Line = words.Title, words.Line
	return tool
}
