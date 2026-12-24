package substrate

import (
	"net/http"
	"time"
)

// MachineLink is the channel that a machine's agent opened: a machine.Link,
// said here because that package's tests build on this one.
type MachineLink interface {
	http.RoundTripper
	Done() <-chan struct{}
	Close() error
}

// MachineToken is the answer of POST /api/v1/machines/{provider}/token, the
// only one that holds the token.
type MachineToken struct {
	Provider string `json:"provider"`
	// Token is what the machine's agent connects with. The server keeps its
	// hash alone.
	Token string `json:"token"`
	// Command installs the agent on the machine and connects it.
	Command string `json:"command"`
}

// MachineStatus is how a machine stands, as its llm/environmentprovider record
// has it: the answer of POST /api/v1/machines/{provider}/connect.
type MachineStatus struct {
	Provider       string     `json:"provider"`
	Status         string     `json:"status"`
	StatusDetail   string     `json:"statusDetail,omitempty"`
	OfferedHostKey string     `json:"offeredHostKey,omitempty"`
	LastSeen       *time.Time `json:"lastSeen,omitempty"`
}

// EnvironmentStatus is where the preparation of an environment on a machine
// stands: the answer of POST /api/v1/environments/{id}/prepare.
type EnvironmentStatus struct {
	Environment  string     `json:"environment"`
	Status       string     `json:"status"`
	StatusDetail string     `json:"statusDetail,omitempty"`
	StatusAt     *time.Time `json:"statusAt,omitempty"`
}
