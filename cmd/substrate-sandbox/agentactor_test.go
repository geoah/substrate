package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/machine"
)

// newClusterFixture is an agent on a machine that has Docker and reaches a
// cluster of Agent Substrate, which names a registry.
func newClusterFixture(t *testing.T) (f *agentFixture, d *agentDocker, forgotten *atomic.Int64) {
	t.Helper()
	forgotten = &atomic.Int64{}
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			forgotten.Add(1)
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	t.Cleanup(registry.Close)
	d = newAgentDocker(t)
	c := &fakeCluster{
		t: t, docker: d.fakeDocker, under: d.docker, registry: strings.TrimPrefix(registry.URL, "http://"), workers: oneWorker(4000, 5120),
		pushed: map[string]string{}, templates: map[string]*actorTemplate{}, actors: map[string]*fakeActor{}, dial: dialPublic,
		binary: privateProgram(t),
	}
	t.Cleanup(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, a := range c.actors {
			a.halt()
		}
	})
	return newAgentFixture(t, d, func(f *agentFixture) { f.cluster = c }), d, forgotten
}

func clusterEnvironment() machine.Environment {
	e := demoEnvironment()
	e.Runtime = machine.RuntimeAgentSubstrate
	return e
}

// said is every call of the tool, with its input.
func (c *fakeCluster) said() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.calls, "\n")
}

func (c *fakeCluster) empty() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.spaces)+len(c.templates)+len(c.actors) == 0
}

// The owner names nothing but the runtime.
func TestAgentClusterEnvironmentLife(t *testing.T) {
	t.Parallel()
	f, d, forgotten := newClusterFixture(t)
	walk(t, f, clusterEnvironment(), "true")
	if !f.cluster.empty() || forgotten.Load() != 2 {
		t.Fatalf("after the removal the cluster has %v, %d templates and %d actors, and the registry forgot %d images",
			f.cluster.spaces, len(f.cluster.templates), len(f.cluster.actors), forgotten.Load())
	}
	if names := d.names(); len(names) != 0 {
		t.Fatalf("Docker still holds %v", names)
	}
	raw, err := os.ReadFile(filepath.Join(f.state, spaceFile))
	space := strings.TrimSpace(string(raw))
	calls := f.cluster.said()
	if err != nil || strings.Count(calls, "create atespace "+space) != 1 || !strings.Contains(calls, f.cluster.registry+"/"+space+"/substrate-") {
		t.Fatalf("the atespace %q is not the agent's own: %v\n%s", space, err, calls)
	}
	// Half of a worker, less what two actors take for themselves.
	if !strings.Contains(calls, `"limits":{"cpuMillicores":"2000","memoryBytes":"`+fmt.Sprint((2304+256)<<20)+`"}`) {
		t.Fatalf("an actor has another size: %s", calls)
	}
}

func TestAgentLeavesTheCluster(t *testing.T) {
	t.Parallel()
	f, _, _ := newClusterFixture(t)
	e := clusterEnvironment()
	e.AgentSubstrate = &machine.AgentSubstrate{Context: "lab", Space: "team", Registry: f.cluster.registry + "/named", Workers: "workload=sandbox"}
	f.cluster.spaces = []string{"team"}
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
	args := workspaceArgs{Task: draft["task"].(string), Revision: int(draft["revision"].(float64)), Command: "cat cache/setup"}
	last, status := f.run("demo", "workspace_exec", args)
	if last["output"] != "first\n" {
		t.Fatalf("the command answered %v", last)
	}
	if calls := f.cluster.said(); !strings.Contains(calls, "/named/substrate-") || !strings.Contains(calls, `"matchLabels":{"workload":"sandbox"}`) {
		t.Fatalf("the owner's settings are not used: %s", calls)
	}

	// Without them it is another atespace, and the draft goes on.
	e.AgentSubstrate = nil
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	f.cluster.mu.Lock()
	if len(f.cluster.spaces) != 2 || len(f.cluster.templates) != 1 {
		t.Errorf("after the move the cluster has %v and %d templates", f.cluster.spaces, len(f.cluster.templates))
	}
	f.cluster.mu.Unlock()
	e.Runtime = machine.RuntimeDocker
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	f.cluster.mu.Lock()
	// The agent did not make the owner's.
	if !slices.Equal(f.cluster.spaces, []string{"team"}) || len(f.cluster.templates)+len(f.cluster.actors) != 0 {
		t.Errorf("Docker took over, and the cluster has %v, %d templates and %d actors", f.cluster.spaces, len(f.cluster.templates), len(f.cluster.actors))
	}
	f.cluster.mu.Unlock()
	args.Revision = int(status["checkpoint"].(map[string]any)["revision"].(float64))
	if last, _ = f.run("demo", "workspace_exec", args); last["output"] != "first\n" {
		t.Fatalf("in Docker the command answered %v", last)
	}
}

func TestAgentSaysWhatTheClusterLacks(t *testing.T) {
	t.Parallel()
	f, d, _ := newClusterFixture(t)
	info := func() machine.RuntimeState {
		t.Helper()
		_, text := f.do(http.MethodGet, machine.PathInfo, nil)
		var info machine.Info
		f.decode(text, &info)
		return info.Runtimes[machine.RuntimeAgentSubstrate]
	}
	if got := info(); got != (machine.RuntimeState{Available: true, Version: "v1.0.1"}) {
		t.Errorf("Agent Substrate is %+v", got)
	}
	d.down.Store(true)
	if got := info(); got.Available || got.Detail != "Agent Substrate needs Docker for its preparations. Docker is installed, but it is not running. Start it." {
		t.Errorf("without Docker Agent Substrate is %+v", got)
	}
	d.down.Store(false)

	e := clusterEnvironment()
	for _, bad := range []machine.AgentSubstrate{{Context: "--token=x"}, {Space: "Team/A"}, {Registry: "https://registry.example.com"}, {Workers: "workload"}} {
		e.AgentSubstrate = &bad
		if code, text := f.do(http.MethodPut, machine.PathEnvironments+"/demo", e); code != http.StatusBadRequest {
			t.Errorf("%+v answered %d %s", bad, code, text)
		}
	}
	e.AgentSubstrate = &machine.AgentSubstrate{Workers: "workload=other"}
	f.put("demo", e)
	if st := f.until("demo", machine.StateFailed); !strings.Contains(st.Detail, "No worker with the labels workload=other is ready") {
		t.Errorf("without a worker the environment is %+v", st)
	}
	e.AgentSubstrate = &machine.AgentSubstrate{Registry: "localhost:1/x"}
	f.put("demo", e)
	waitFor(t, func() bool {
		return strings.Contains(f.status("demo").Detail, "The registry localhost:1 does not answer")
	})
	f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil)

	f.cluster.registry = ""
	f.restart()
	e.AgentSubstrate = nil
	f.put("demo", e)
	if st := f.until("demo", machine.StateFailed); !strings.Contains(st.Detail, "found no registry") {
		t.Errorf("without a registry the environment is %+v", st)
	}
}

// The values reach the setup, the commands and the check, and nothing else.
func TestAgentVariablesReachEveryCommand(t *testing.T) {
	t.Parallel()
	const value = "invented-secret-value"
	for _, runtime := range []machine.Runtime{machine.RuntimeDocker, machine.RuntimeAgentSubstrate} {
		t.Run(string(runtime), func(t *testing.T) {
			t.Parallel()
			f, d, _ := newClusterFixture(t)
			e := demoEnvironment()
			e.Runtime = runtime
			prove := `test "$STAGE" = lab && test ${#API_TOKEN} = ` + fmt.Sprint(len(value)) + ` && echo "$STAGE" "$API_TOKEN"`
			e.Setup, e.Check = e.Setup+" && "+prove, prove
			header := variablesHeader(t, machine.Variable{Name: "STAGE", Value: "lab"}, machine.Variable{Name: "API_TOKEN", Value: value, Secret: true})
			f.put("demo", e, machine.VariablesHeader, header)
			if st := f.until("demo", machine.StateReady); !strings.Contains(st.Log, "lab [API_TOKEN]") {
				t.Fatalf("the setup said %q", st.Log)
			}
			draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
			args := workspaceArgs{Task: draft["task"].(string), Revision: int(draft["revision"].(float64)), Command: prove}
			for _, tool := range []string{"workspace_exec", "workspace_check"} {
				out, err := f.tool("demo", tool, args, machine.VariablesHeader, header)
				if err != nil || out["exitCode"] != 0.0 || !strings.Contains(fmt.Sprint(out["output"]), "lab [API_TOKEN]") {
					t.Fatalf("%s answered %v, %v", tool, out, err)
				}
				status := f.must("demo", "workspace_status", workspaceArgs{})
				args.Revision, args.Image = int(status["checkpoint"].(map[string]any)["revision"].(float64)), status["image"].(string)
			}
			if strings.Contains(f.cluster.said(), value) {
				t.Error("a call of the cluster's tool holds the value")
			}
			d.mu.Lock()
			if strings.Contains(fmt.Sprint(d.calls), value) {
				t.Error("a call of Docker holds the value")
			}
			d.mu.Unlock()
			noValue(t, f.state, value)
		})
	}
}

func noValue(t *testing.T, dir, value string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		raw, err := os.ReadFile(path)
		if strings.Contains(string(raw), value) {
			t.Errorf("%s holds the value", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Secrets that were opened for other commands than the environment has by now
// do not reach these.
func TestAgentRefusesSecretsForOtherWork(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	secret := variablesHeader(t, machine.Variable{Name: "API_TOKEN", Value: "invented-secret-value", Secret: true})
	f.put("demo", e, machine.VariablesHeader, secret)
	f.until("demo", machine.StateReady)
	draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
	run := func(headers ...string) error {
		t.Helper()
		status := f.must("demo", "workspace_status", workspaceArgs{})
		_, err := f.tool("demo", "workspace_exec", workspaceArgs{
			Task: draft["task"].(string), Revision: int(status["checkpoint"].(map[string]any)["revision"].(float64)), Command: "echo ran",
		}, append(headers, machine.VariablesHeader, secret)...)
		return err
	}
	before := e.Work()
	if err := run(machine.WorkHeader, before); err != nil {
		t.Fatal(err)
	}
	// Words for the assistant are no other work.
	e.Guidance = "Run make twice."
	f.put("demo", e, machine.VariablesHeader, secret)
	f.until("demo", machine.StateReady)
	if err := run(machine.WorkHeader, before); err != nil {
		t.Errorf("after another guidance: %v", err)
	}
	seen := filepath.Join(t.TempDir(), "seen")
	e.Start = `test -z "$API_TOKEN" || touch ` + seen
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	if err := run(machine.WorkHeader, before); err == nil || !strings.Contains(err.Error(), "changed just now") {
		t.Errorf("a call for the commands of before: %v", err)
	}
	if _, err := os.Stat(seen); !os.IsNotExist(err) {
		t.Errorf("the new start command had the secret: %v", err)
	}
	if err := run(machine.WorkHeader, e.Work()); err != nil {
		t.Errorf("a call for the commands of now: %v", err)
	}
	if err := run(); err != nil { // an older server
		t.Errorf("a call that names no work: %v", err)
	}
	if _, err := os.Stat(seen); err != nil {
		t.Errorf("the start command did not run: %v", err)
	}
}
