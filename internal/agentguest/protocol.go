// Package agentguest defines the single-use, credential-free build protocol.
package agentguest

import "github.com/geoah/substrate/internal/agentgithub"

type Request struct {
	SHA       string            `json:"sha"`
	Directory string            `json:"directory"`
	Check     string            `json:"check,omitempty"`
	Files     agentgithub.Files `json:"files,omitempty"`
}

type Response struct {
	Files     agentgithub.Files `json:"files,omitempty"`
	ExitCode  int               `json:"exitCode"`
	Output    string            `json:"output"`
	Truncated bool              `json:"truncated"`
}
