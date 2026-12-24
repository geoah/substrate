package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/geoah/substrate/internal/machine"
)

const (
	clusterPatience = 10 * time.Second
	spaceFile       = "atespace"
	// noRegistry stands for a registry that nobody named yet. No image goes
	// there, as an environment without a registry is not prepared.
	noRegistry = "registry.invalid"
)

func inCluster(e machine.Environment) bool { return e.Runtime == machine.RuntimeAgentSubstrate }

// clusterFacts is what a cluster answered last. All environments share one
// question a minute, as it can take long to answer.
type clusterFacts struct {
	sync.Mutex
	asked    time.Time
	state    machine.RuntimeState
	workers  []actorWorker // none if this user may not see them
	registry string        // the cluster's own, if it names one
	used     sharedRoom    // by the actors of all environments there
}

// clusterTools are how the agent asks, which a test replaces.
type clusterTools struct {
	system   string
	ate      func(c *actorCluster) ateCLI
	registry func(ctx context.Context, c *actorCluster) string
}

func (a *agent) facts(ctx context.Context, name string) (state machine.RuntimeState, workers []actorWorker, registry string) {
	a.mu.Lock()
	f := a.clusters[name]
	if f == nil {
		f = &clusterFacts{}
		a.clusters[name] = f
	}
	a.mu.Unlock()
	f.Lock()
	defer f.Unlock()
	if time.Since(f.asked) >= min(time.Minute, a.every) {
		ctx, cancel := context.WithTimeout(ctx, clusterPatience)
		defer cancel()
		c := &actorCluster{Context: name}
		state, workers := clusterState(ctx, a.tools.system, a.tools.ate(c))
		if ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			f.state, f.asked = state, time.Now()
		}
		if state.Available {
			// Limits and names stay as they were while nothing answers.
			f.workers = workers
			if registry := a.tools.registry(ctx, c); ctx.Err() == nil {
				f.registry = registry
			}
		}
	}
	return f.state, f.workers, f.registry
}

// announcedRegistry reads the registry that a cluster names for the machine it
// was made on, as `kind` and others do.
func announcedRegistry(ctx context.Context, c *actorCluster) string {
	args := []string{"get", "configmap", "local-registry-hosting", "--namespace=kube-public", `--output=jsonpath={.data.localRegistryHosting\.v1}`}
	kubectl := *c
	kubectl.CLI, kubectl.TokenFile = "kubectl", ""
	raw, err := kubectl.call(ctx, nil, args...)
	if err != nil {
		return ""
	}
	var said struct {
		Host string `yaml:"host"`
	}
	if yaml.Unmarshal(raw, &said) != nil || !registryPattern.MatchString(said.Host) {
		return ""
	}
	return said.Host
}

// clusterFor is where an environment's actors run: what the owner names, and
// for the rest what the agent finds.
func (a *agent) clusterFor(ctx context.Context, e machine.Environment) *actorCluster {
	c := &actorCluster{}
	if s := e.AgentSubstrate; s != nil {
		c.Context, c.Space, c.Registry, c.Workers = s.Context, s.Space, s.Registry, s.Workers
	}
	own := a.ownSpace()
	c.Space = cmp.Or(c.Space, own)
	if c.Registry == "" {
		if _, _, registry := a.facts(ctx, c.Context); registry != "" {
			// Another machine may use the registry too.
			c.Registry = registry + "/" + own
		}
	}
	c.Registry = cmp.Or(c.Registry, noRegistry)
	return c
}

// ownSpace names this agent's atespace. Its name is drawn once, as two machines
// can keep their agents in folders of the same name.
func (a *agent) ownSpace() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.space != "" {
		return a.space
	}
	file := filepath.Join(filepath.Dir(a.dir), spaceFile)
	raw, err := os.ReadFile(file)
	if name := strings.TrimSpace(string(raw)); err == nil && dnsLabel.MatchString(name) {
		a.space = name
		return name
	}
	a.space = "substrate-" + strings.ToLower(rand.Text()[:12])
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		err = os.WriteFile(file, []byte(a.space+"\n"), 0o600)
	}
	if err != nil {
		slog.Error("cannot save the name of the atespace", "error", err)
	}
	return a.space
}

// clusterFault says why an environment cannot run in Agent Substrate now, in
// words for the owner.
func (a *agent) clusterFault(ctx context.Context, e machine.Environment) string {
	c := a.clusterFor(ctx, e)
	state, workers, _ := a.facts(ctx, c.Context)
	switch {
	case !state.Available:
		return state.Detail
	case c.Registry == noRegistry:
		return "The agent found no registry that this machine and the Agent Substrate cluster share. Name one for the machine."
	case workers != nil:
		_, why := largestWorker(workers, *c)
		return why
	}
	return ""
}

// enterSpace makes the environment's atespace where there is none.
func (a *agent) enterSpace(ctx context.Context, e machine.Environment) error {
	ctx, cancel := context.WithTimeout(ctx, clusterPatience)
	defer cancel()
	c := a.clusterFor(ctx, e)
	ate := a.tools.ate(c)
	_, err := ate(ctx, nil, "get", "atespace", c.Space)
	if err != nil && notFound(err) {
		_, err = ate(ctx, nil, "create", "atespace", c.Space)
	}
	if err != nil {
		return fmt.Errorf("the atespace %s cannot be used: %w", c.Space, err)
	}
	return nil
}

// leaveSpace removes the agent's own atespace once no environment uses it. The
// cluster keeps one that is not empty.
func (a *agent) leaveSpace(ctx context.Context, c *actorCluster) {
	if c == nil || c.Space != a.ownSpace() {
		return
	}
	for _, h := range a.all() {
		if e := h.want(); inCluster(e) && !h.removing() && (e.AgentSubstrate == nil || e.AgentSubstrate.Space == "") {
			return
		}
	}
	ctx, cancel := context.WithTimeout(ctx, clusterPatience)
	defer cancel()
	if _, err := a.tools.ate(c)(ctx, nil, "delete", "atespace", c.Space); err != nil && !notFound(err) {
		slog.Warn("cannot remove the agent's atespace", "atespace", c.Space, "error", err)
	}
}

// clusterSize is what the largest worker has that the environment can use,
// none if it has no limits or this user cannot see it. An actor needs some of
// the memory for itself.
func (a *agent) clusterSize(ctx context.Context, e machine.Environment) (processors float64, memory uint64) {
	c := &actorCluster{}
	if s := e.AgentSubstrate; s != nil {
		c.Context, c.Workers = s.Context, s.Workers
	}
	_, workers, _ := a.facts(ctx, c.Context)
	largest, _ := largestWorker(workers, *c)
	// Half of a worker has to hold an actor's own part too.
	taken := int64(2 * guestReserve)
	if e.MemoryGiB > 0 {
		taken = guestReserve
	}
	if largest.CPU == 0 || largest.Memory <= taken {
		return 0, 0
	}
	return float64(largest.CPU) / 1000, uint64(largest.Memory - taken)
}

// clusterPlaces is what an environment may run at once by the room that its
// workers have beside the actors of the agent's other environments. Workers that
// say nothing of their size have room for one.
func (a *agent) clusterPlaces(ctx context.Context, e machine.Environment, cpus, memory int64) allowance {
	c := &actorCluster{}
	if s := e.AgentSubstrate; s != nil {
		c.Context, c.Workers = s.Context, s.Workers
	}
	labels, err := c.selector()
	if err != nil {
		return allowance{most: 1}
	}
	out := allowance{most: maxTasks, one: load{cpus: cpus, memory: memory + guestReserve, labels: labels}}
	_, workers, _ := a.facts(ctx, c.Context)
	for _, w := range workers {
		if s := w.Status; s.State == workerActive {
			out.has = append(out.has, load{cpus: s.Capacity.CPU, memory: s.Capacity.Memory, labels: w.Labels})
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out.in = &a.clusters[c.Context].used
	return out
}

// clusterRuntime is what the machine reports about Agent Substrate in the
// cluster that its user works with.
func (a *agent) clusterRuntime(ctx context.Context, docker machine.RuntimeState) machine.RuntimeState {
	state, _, _ := a.facts(ctx, "")
	if state.Available && !docker.Available {
		return machine.RuntimeState{Detail: "Agent Substrate needs Docker for its preparations. " + docker.Detail}
	}
	return state
}

func defaultClusterTools() clusterTools {
	return clusterTools{system: runtime.GOOS, ate: func(c *actorCluster) ateCLI { return c.call }, registry: announcedRegistry}
}
