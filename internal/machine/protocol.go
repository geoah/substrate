// Package machine is what the server and its agent on a machine say to each
// other. The agent is cmd/substrate-sandbox run as `substrate-sandbox agent`.
// It serves plain HTTP over a channel that is authenticated already: a tunnel
// that the server opened over SSH, or a connection that the agent opened to
// the server with its own token. A request therefore names no credential.
//
// The server says which environments a machine has. The agent keeps each in a
// folder of its own, prepares it, and offers the tools that a worker with a
// catalog of its own offers.
package machine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Protocol is the version of what follows. A server and an agent that differ
// in it do not work together.
const Protocol = 1

// The agent's routes. An environment's id goes below PathEnvironments, and
// PathMCP and PathPrepare below that. An answer that is no success holds one
// line of plain text for the owner.
//
// PUT and PathPrepare take VariablesHeader for the setup command. PUT without
// it says that there are none, and PathPrepare without it keeps the last ones.
// Both take the two headers of a checkout credential (EncodeCheckout), with
// which the agent reads a private repository once. The server sends PathPrepare no variables,
// only that credential, right after the PUT whose commands it is for. An agent
// takes the variables there all the same, as older servers send them.
const (
	// PathInfo answers GET with an Info.
	PathInfo = "/v1/info"
	// PathEnvironments answers GET with a list of Status. Below it, an id
	// takes PUT with an Environment and answers with its Status, takes GET for
	// the Status, and takes DELETE to end its drafts and remove it.
	PathEnvironments = "/v1/environments"
	// PathPrepare takes POST to prepare an environment anew now, and answers
	// with its Status.
	PathPrepare = "/prepare"
	// PathMCP takes the calls of the environment's tools.
	PathMCP = "/mcp"
)

// Runtime is what an environment's commands run in.
type Runtime string

const (
	RuntimeDocker         Runtime = "docker"
	RuntimeHost           Runtime = "host"
	RuntimeAgentSubstrate Runtime = "agentsubstrate"
)

// Info is what an agent reports about its machine.
type Info struct {
	Protocol      int                      `json:"protocol"`
	Version       string                   `json:"version"`
	Hostname      string                   `json:"hostname"`
	OS            string                   `json:"os"`
	Arch          string                   `json:"arch"`
	CPUs          int                      `json:"cpus"`
	MemoryBytes   uint64                   `json:"memoryBytes"`
	DiskFreeBytes uint64                   `json:"diskFreeBytes"`
	Runtimes      map[Runtime]RuntimeState `json:"runtimes"`
	// Commands is how many commands run now, in the background too. The server
	// replaces the agent's program only while there are none.
	Commands int `json:"commands,omitempty"`
	// CheckoutKey says that the agent can read a repository with an SSH key. An
	// older one takes a token alone.
	CheckoutKey bool `json:"checkoutKey,omitempty"`
}

// RuntimeState is whether commands can run in a runtime on this machine.
type RuntimeState struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	// Detail says why the runtime is not available, in words for the owner.
	Detail string `json:"detail,omitempty"`
}

// Environment is what the server asks an agent to keep ready. It never holds a
// credential: a checkout token and variables travel with the calls that need
// them.
type Environment struct {
	Runtime Runtime `json:"runtime"`

	// Repository is a GitHub `owner/name`, Base its branch and Directory the
	// editable part of it, a dot for all.
	Repository string `json:"repository"`
	Base       string `json:"base"`
	Directory  string `json:"directory"`

	// Image is the container image to prepare from, the agent's default when
	// it is empty. Packages are system packages to install first.
	Image    string   `json:"image,omitempty"`
	Packages []string `json:"packages,omitempty"`

	// Setup runs once with network, again when one of SetupInputs changed on
	// the base branch. Start runs before every command, and Check verifies a
	// draft.
	Setup        string   `json:"setup,omitempty"`
	SetupInputs  []string `json:"setupInputs,omitempty"`
	SetupMinutes int      `json:"setupMinutes,omitempty"`
	Start        string   `json:"start,omitempty"`
	Check        string   `json:"check,omitempty"`

	Network   bool    `json:"network,omitempty"`
	CPUs      float64 `json:"cpus,omitempty"`
	MemoryGiB int     `json:"memoryGiB,omitempty"`

	// Guidance and Instructions are the owner's words for the agents that work
	// here, which the tools repeat to them.
	Guidance     string `json:"guidance,omitempty"`
	Instructions string `json:"instructions,omitempty"`

	AgentSubstrate *AgentSubstrate `json:"agentSubstrate,omitempty"`
}

// AgentSubstrate names the cluster for RuntimeAgentSubstrate. Every field is
// optional, and so is the whole: the agent takes the machine's current
// kubeconfig context, an atespace of its own, the registry that the cluster
// names and any worker. It makes the templates in Space itself, from images that
// it puts into Registry. Workers picks worker pools by their labels, as
// name=value pairs with commas between them.
type AgentSubstrate struct {
	Context  string `json:"context,omitempty"`
	Space    string `json:"space,omitempty"`
	Registry string `json:"registry,omitempty"`
	Workers  string `json:"workers,omitempty"`
}

// Revision names an environment by its content, so that a PUT of what an agent
// has already changes nothing.
func (e Environment) Revision() string {
	raw, err := json.Marshal(e)
	if err != nil {
		panic(err) // Strings, numbers and lists of them always encode.
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Work names what a command of the environment runs and runs in, which decides
// who gets its secrets. It names these fields alone, as a server and an agent of
// different versions have to come to the same.
func (e Environment) Work() string {
	raw, err := json.Marshal([]any{
		e.Runtime, e.Repository, e.Base, e.Directory, e.Image, append([]string{}, e.Packages...), e.Network,
		e.Setup, e.Start, e.Check, e.AgentSubstrate,
	})
	if err != nil {
		panic(err) // Strings and lists of them always encode.
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// State is where an environment's preparation stands.
type State string

const (
	StatePreparing State = "preparing"
	StateReady     State = "ready"
	StateFailed    State = "failed"
)

// Status is an environment as its agent has it.
type Status struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	State    State  `json:"state"`
	// Detail says what is happening or what went wrong, in words for the owner.
	Detail string `json:"detail,omitempty"`
	// Commit is the base commit that the environment was prepared from.
	Commit     string     `json:"commit,omitempty"`
	PreparedAt *time.Time `json:"preparedAt,omitempty"`
	// Log is the end of what the last preparation printed.
	Log string `json:"log,omitempty"`
	// Drafts counts the drafts that would end with the environment.
	Drafts int `json:"drafts,omitempty"`
}

// Link is one channel to the agent of a machine. Requests go to any host name.
type Link interface {
	http.RoundTripper
	// Done is closed when the channel is gone.
	Done() <-chan struct{}
	Close() error
}

// ErrLost is a request that a Link lost: the channel ended before the answer
// was there.
var ErrLost = errors.New("the connection to the machine was lost")

// ErrCallLost is ErrLost for the agent that called an environment's tool. The
// machine ends a call with its connection, except for what the call started in
// the background.
var ErrCallLost = fmt.Errorf("%w while the call ran. A command in the foreground was stopped with it, and one in the background goes on. "+
	"How far the call came is unknown, so look at the draft before you repeat it", ErrLost)

// host is where an environment on a machine has its connection. The name is
// reserved and resolves nowhere (RFC 6761), so nothing that dials it by
// mistake reaches anything.
const host = "machines.invalid"

// URL is the address in the connection of an environment on a machine. Only
// the machine's Link serves it.
func URL(environment string) string {
	return "https://" + host + "/" + url.PathEscape(environment) + "/mcp"
}

// IsURL tells whether a connection's address is one that URL made.
func IsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == host
}

const (
	// VariablesHeader carries an environment's variables on a call that runs
	// commands: the standard base64 of a JSON list of Variable.
	VariablesHeader = "X-Substrate-Variables"
	// WorkHeader is the Environment.Work that the secrets in VariablesHeader
	// were opened for. An agent whose environment has other work does not run
	// the call. An older agent ignores it, and an older server sends none, which
	// refuses nothing.
	WorkHeader = "X-Substrate-Work"
	// VariablesKey, true in the input schema of a tool, says that its worker
	// takes VariablesHeader there. No other tool or worker is sent it.
	VariablesKey = "x-substrate-variables"
	// CheckoutKeyMark, true in what a worker says of its checkout, is
	// Info.CheckoutKey for a worker.
	CheckoutKeyMark = "key"
)

// Variable is one environment variable of the commands of a call.
type Variable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Secret says that the worker removes the value from what it answers.
	Secret bool `json:"secret,omitempty"`
}
