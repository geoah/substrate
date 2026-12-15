// Package agentguest defines the credential-free build protocol.
package agentguest

import (
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
)

const (
	BackgroundTimeout = 15 * time.Minute
	// Base64 contents and JSON-escaped paths are larger than the raw draft.
	MaxPayload = 48 << 20
)

// Only task actors carry a binding. A new guest must acknowledge it before
// its result counts. A single-use guest cannot silently serve a task actor.
type Binding struct {
	Task     string `json:"task,omitempty"`
	Revision int    `json:"revision,omitempty"`
}

type Request struct {
	Binding
	Background bool              `json:"background,omitempty"`
	Initialize bool              `json:"initialize,omitempty"`
	SHA        string            `json:"sha"`
	Directory  string            `json:"directory"`
	Check      string            `json:"check,omitempty"`
	Files      agentgithub.Files `json:"files,omitempty"`
}

type Response struct {
	Binding
	Files     agentgithub.Files `json:"files,omitempty"`
	ExitCode  int               `json:"exitCode"`
	Output    string            `json:"output"`
	Truncated bool              `json:"truncated"`
}
