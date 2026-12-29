package main

import (
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/vocabulary"
)

// toolLines is what each tool of the worker is called and how a call of it
// reads to a person (decision record 0381). An argument that is optional in
// any configuration of the worker sits in a bracketed phrase.
var toolLines = map[string]struct {
	title string
	line  *vocabulary.Line
}{
	"sandbox_info": {
		"Inspect the sandbox", mcp.MustLine("tool",
			"Inspect the sandbox",
			"Inspecting the sandbox",
			"Inspected the sandbox"),
	},
	"run_script": {
		"Run a script", mcp.MustLine("command",
			"Run a script",
			"Running a script",
			"Ran a script"),
	},
	"workspace_source": {
		"Search repository image", mcp.MustLine("files",
			"Search the repository image[ for “{query}”]",
			"Searching the repository image[ for “{query}”]",
			"Searched the repository image[ for “{query}”]"),
	},
	"workspace_run": {
		"Run a script on the repository image", mcp.MustLine("command",
			"Run a script on the repository image",
			"Running a script on the repository image",
			"Ran a script on the repository image"),
	},
	"workspace_cloud": {
		"Read Google Cloud status", mcp.MustLine("tool",
			"Read Google Cloud status",
			"Reading Google Cloud status",
			"Read Google Cloud status"),
	},
	"workspace_status": {
		"Check progress", mcp.MustLine("tool",
			"Check progress",
			"Checking progress",
			"Checked progress"),
	},
	"workspace_preflight": {
		"Check the branch and draft limits", mcp.MustLine("tool",
			"Check the branch and draft limits",
			"Checking the branch and draft limits",
			"Checked the branch and draft limits"),
	},
	"workspace_open": {
		"Open a draft", mcp.MustLine("files",
			"Open a draft[ for “{goal}”]",
			"Opening a draft[ for “{goal}”]",
			"Opened a draft[ for “{goal}”]"),
	},
	"workspace_read": {
		"Read files", mcp.MustLine("files",
			"Read [`{path|glob}` in ]the draft",
			"Reading [`{path|glob}` in ]the draft",
			"Read [`{path|glob}` in ]the draft"),
	},
	"workspace_search": {
		"Search files in the draft", mcp.MustLine("files",
			"Search the draft for “{query}”",
			"Searching the draft for “{query}”",
			"Searched the draft for “{query}”"),
	},
	"workspace_edit": {
		"Edit files", mcp.MustLine("files",
			"Edit [`{path}` in ]the draft",
			"Editing [`{path}` in ]the draft",
			"Edited [`{path}` in ]the draft"),
	},
	"workspace_take": {
		"Take a helper’s changes", mcp.MustLine("files",
			"Take a helper’s changes",
			"Taking a helper’s changes",
			"Took a helper’s changes"),
	},
	"workspace_checkpoint": {
		"Save progress", mcp.MustLine("files",
			"Save progress",
			"Saving progress",
			"Saved progress"),
	},
	"workspace_check": {
		"Run the check", mcp.MustLine("command",
			"Run the check `{command}`",
			"Running the check `{command}`",
			"Ran the check `{command}`"),
	},
	"workspace_exec": {
		"Run a command", mcp.MustLine("command",
			"Run `{command}`",
			"Running `{command}`",
			"Ran `{command}`"),
	},
	"workspace_cancel": {
		"Cancel background work", mcp.MustLine("tool",
			"Cancel background work",
			"Canceling background work",
			"Canceled background work"),
	},
	"workspace_diff": {
		"Compare changes", mcp.MustLine("files",
			"Compare changes",
			"Comparing changes",
			"Compared changes"),
	},
	"workspace_ci": {
		"Check pull request status", mcp.MustLine("tool",
			"Check pull request status",
			"Checking the pull request",
			"Checked the pull request"),
	},
	"workspace_publish": {
		"Open a pull request", mcp.MustLine("tool",
			"Open a pull request[ “{title}”]",
			"Sending the draft to its pull request[ “{title}”]",
			"Sent the draft to its pull request[ “{title}”]"),
	},
	"workspace_confirm": {
		"Confirm the pull request", mcp.MustLine("tool",
			"Confirm the pull request",
			"Confirming the pull request",
			"Confirmed the pull request"),
	},
	"workspace_close": {
		"Close the draft", mcp.MustLine("files",
			"Close the draft",
			"Closing the draft",
			"Closed the draft"),
	},
}

// worded is a tool with its title and its line.
func worded(tool mcp.Tool) mcp.Tool {
	words := toolLines[tool.Name]
	tool.Title, tool.Line = words.title, words.line
	return tool
}
