package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
)

// soon fails if a request waits for something that can take hours.
func (f *agentFixture) soon(method, id string, body any) (int, string) {
	f.t.Helper()
	type reply struct {
		code int
		text string
	}
	done := make(chan reply, 1)
	go func() {
		code, text := f.do(method, machine.PathEnvironments+"/"+id, body)
		done <- reply{code, text}
	}()
	select {
	case r := <-done:
		return r.code, r.text
	case <-time.After(20 * time.Second):
		f.t.Fatalf("%s of %s waits for another environment", method, id)
		return 0, ""
	}
}

func (f *agentFixture) prepareNow(id string) {
	f.t.Helper()
	if code, text := f.do(http.MethodPost, machine.PathEnvironments+"/"+id+machine.PathPrepare, nil); code != http.StatusOK {
		f.t.Fatalf("prepare answered %d %s", code, text)
	}
}

func setupRuns(st machine.Status) bool {
	return strings.HasPrefix(st.Detail, "The setup is running. ")
}

func variablesHeader(t *testing.T, list ...machine.Variable) string {
	t.Helper()
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func (f *agentFixture) open(id string) (task string) {
	f.t.Helper()
	return f.must(id, "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})["task"].(string)
}

const quickSetup = "mkdir -p cache && echo quick > cache/tools"

// A setup may take hours. It holds up nothing else on the machine but other
// setups.
func TestAgentSetupHoldsUpNoOtherEnvironment(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	quick := demoEnvironment()
	quick.Setup = quickSetup
	f.put("changed", quick)
	f.until("changed", machine.StateReady)
	onMachine := quick
	onMachine.Runtime = machine.RuntimeHost
	f.put("machine", onMachine)
	f.until("machine", machine.StateReady)
	task := f.open("machine")

	hold := make(chan struct{})
	d.hold.Store(&hold)
	defer close(hold)
	f.put("long", demoEnvironment())
	waitFor(t, func() bool { return setupRuns(f.status("long")) })

	quick.Setup += " && true"
	if code, text := f.soon(http.MethodPut, "changed", quick); code != http.StatusOK {
		t.Fatalf("PUT answered %d %s", code, text)
	}
	waitFor(t, func() bool { return f.status("changed").Detail == "Waiting for another environment's preparation." })
	quick.Setup += " && true"
	f.soon(http.MethodPut, "changed", quick)
	if code, text := f.soon(http.MethodDelete, "changed", nil); code != http.StatusNoContent {
		t.Fatalf("DELETE answered %d %s", code, text)
	}

	f.prepareNow("machine")
	waitFor(t, func() bool {
		return f.status("machine").Detail == "Waiting for another environment's preparation."
	})
	if last, _ := f.run("machine", "workspace_exec", workspaceArgs{Task: task, Revision: 1, Command: "echo ran"}); last["output"] != "ran\n" {
		t.Fatalf("a command on the machine answered %v", last)
	}
	if st := f.status("long"); !setupRuns(st) {
		t.Fatalf("the long setup became %+v", st)
	}
}

func TestAgentDownloadHoldsUpNoRemoval(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	d.lacks = "git"
	f := newAgentFixture(t, d)
	hold := make(chan struct{})
	defer close(hold)
	f.agentDocker = func(ctx context.Context, env []string, in io.Reader, out, said io.Writer, args ...string) error {
		if args[0] == "pull" && strings.Contains(args[len(args)-1], "large") {
			select {
			case <-hold:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return d.docker(ctx, env, in, out, said, args...)
	}
	f.restart()
	e := demoEnvironment()
	e.Packages = []string{"make"}
	f.put("removed", e)
	f.until("removed", machine.StateReady)
	e.Image = "registry.example.com/large:1"
	f.put("large", e)
	waitFor(t, func() bool { return strings.HasPrefix(f.status("large").Detail, "Downloading") })
	f.put("waits", demoEnvironment())
	waitFor(t, func() bool { return f.status("waits").Detail == "Waiting for the image of another environment." })
	for _, id := range []string{"removed", "waits", "large"} {
		if code, text := f.soon(http.MethodDelete, id, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE of %s answered %d %s", id, code, text)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.images) != 1 {
		t.Errorf("Docker holds %q", slices.Sorted(maps.Keys(d.refs)))
	}
}

// Drafts are there also when the agent cannot open what serves them.
func TestAgentCountsDraftsItCannotServe(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	f.open("demo")
	dir := filepath.Join(f.state, "environments", "demo")
	f.agent.close()
	mirror := filepath.Join(dir, "mirror.git")
	if err := os.Rename(mirror, mirror+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mirror, 0o700); err != nil { // Stands for a repository that is damaged.
		t.Fatal(err)
	}
	f.start()
	if st := f.status("demo"); st.State != machine.StateFailed || st.Drafts != 1 {
		t.Errorf("without a store the environment is %+v", st)
	}
	// The agent tries again on its own and puts an empty repository where it
	// finds none, so it may not look while the repository goes back.
	f.agent.close()
	if err := os.Remove(mirror); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(mirror+".aside", mirror); err != nil {
		t.Fatal(err)
	}
	f.start()
	e.Base = "next"
	refused := func(want string) {
		t.Helper()
		if code, text := f.do(http.MethodPut, machine.PathEnvironments+"/demo", e); code != http.StatusConflict || !strings.HasPrefix(text, want) {
			t.Errorf("another branch answered %d %s", code, text)
		}
		if names, _ := filepath.Glob(filepath.Join(dir, "tasks", "*.task")); len(names) == 0 {
			t.Error("the draft is gone")
		}
	}
	refused("1 draft is open, so the environment keeps its repository, branch and folder. Change them back, publish what is open or close it with End sandbox in its chat, " +
		"then make the change again. Or remove the environment and add it again, which deletes it.\n")
	if err := os.WriteFile(filepath.Join(dir, "tasks", strings.Repeat("b", 64)+".task"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("2 drafts are open, so the environment keeps its repository, branch and folder. ")
	if n, err := openDrafts(filepath.Join(dir, environmentFile), time.Now()); !errors.Is(err, errDraftsUnread) {
		t.Errorf("a folder that cannot be read has %d drafts, %v", n, err)
	}
}

func TestAgentRefusesAnotherDirectoryUnderDrafts(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	f.open("demo")
	e.Directory = "src"
	if code, text := f.do(http.MethodPut, machine.PathEnvironments+"/demo", e); code != http.StatusConflict || !strings.HasPrefix(text, "1 draft is open, ") {
		t.Fatalf("another directory answered %d %s", code, text)
	}
	if st := f.until("demo", machine.StateReady); st.Drafts != 1 || st.Revision != demoEnvironment().Revision() {
		t.Fatalf("after the refusal the environment is %+v", st)
	}
}

func TestAgentRemovalEndsWhatRuns(t *testing.T) {
	t.Parallel()
	for _, runtime := range []machine.Runtime{machine.RuntimeDocker, machine.RuntimeHost} {
		f := newAgentFixture(t, newAgentDocker(t))
		e := demoEnvironment()
		e.Runtime = runtime
		f.put("demo", e)
		f.until("demo", machine.StateReady)
		beat := filepath.Join(t.TempDir(), "beat")
		f.must("demo", "workspace_exec", workspaceArgs{Task: f.open("demo"), Revision: 1, Background: true, Command: "while true; do echo x >> " + beat + "; sleep 0.05; done"})
		size := func() int64 {
			info, err := os.Stat(beat)
			if err != nil {
				return 0
			}
			return info.Size()
		}
		waitFor(t, func() bool { return size() > 0 })
		if code, text := f.soon(http.MethodDelete, "demo", nil); code != http.StatusNoContent {
			t.Fatalf("DELETE answered %d %s", code, text)
		}
		before := size()
		time.Sleep(300 * time.Millisecond)
		if after := size(); after != before {
			t.Errorf("with %s the command runs on after the removal", runtime)
		}
	}
}

// What a check proved, it proved of one command and one set of tools.
func TestAgentAnotherCheckProvesAnew(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*machine.Environment){
		"check": func(e *machine.Environment) { e.Check = "exit 1" },
		"setup": func(e *machine.Environment) { e.Setup = quickSetup },
		"image": func(e *machine.Environment) { e.Image = "registry.example.com/tools:1" },
	} {
		d := newAgentDocker(t)
		other := "sha256:" + strings.Repeat("e", 64)
		d.images[other], d.refs["registry.example.com/tools:1"] = d.images[d.refs[defaultFrom]], other
		f := newAgentFixture(t, d)
		e := demoEnvironment()
		e.Check = "true"
		f.put("demo", e)
		f.until("demo", machine.StateReady)
		args := workspaceArgs{Task: f.open("demo"), Revision: 1, Path: "src/app.go", Content: strPtr("package src // other\n")}
		edited := f.must("demo", "workspace_edit", args)
		image := f.must("demo", "workspace_status", workspaceArgs{})["image"].(string)
		f.run("demo", "workspace_check", workspaceArgs{Task: args.Task, Revision: int(edited["revision"].(float64)), Command: "true", Image: image})
		verified := func() bool {
			t.Helper()
			return f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any)["verified"] == true
		}
		if !verified() {
			t.Fatal("the check did not pass")
		}
		e.CPUs, e.Guidance = 1, "Other words."
		f.put("demo", e)
		waitFor(t, func() bool { return f.agent.get("demo").status(t.Context()).State == machine.StateReady })
		if !verified() {
			t.Error("a change that no check depends on took the verification away")
		}
		publish := workspaceArgs{Task: args.Task, Revision: int(f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any)["revision"].(float64))}
		publish.Review, publish.Title, publish.Body = f.must("demo", "workspace_diff", publish)["chunk"].(string), "A title", "A text"
		change(&e)
		f.put("demo", e)
		f.until("demo", machine.StateReady)
		if verified() {
			t.Errorf("after another %s the draft is still verified", name)
		}
		if _, err := f.tool("demo", "workspace_publish", publish); err == nil || !strings.Contains(err.Error(), "the owner gets a new request") {
			t.Errorf("after another %s a pull request that waited: %v", name, err)
		}
	}
}

// The settings change while the server publishes a draft.
func TestAgentAnotherCheckLeavesAPublicationAlone(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	args := workspaceArgs{Task: f.open("demo"), Revision: 1, Path: "src/app.go", Content: strPtr("package src // other\n")}
	at := func(answer map[string]any) workspaceArgs {
		return workspaceArgs{Task: args.Task, Revision: int(answer["revision"].(float64))}
	}
	args = at(f.must("demo", "workspace_edit", args))
	args.Command, args.Image = e.Check, f.must("demo", "workspace_status", workspaceArgs{})["image"].(string)
	_, status := f.run("demo", "workspace_check", args)
	now := at(status["checkpoint"].(map[string]any))
	args = now
	args.Review, args.Title, args.Body = f.must("demo", "workspace_diff", now)["chunk"].(string), "A title", "A text"
	f.must("demo", "workspace_publish", args)

	e.Check = "exit 1"
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	if _, err := f.tool("demo", "workspace_ci", now); err != nil {
		t.Errorf("the publication cannot be confirmed: %v", err)
	}
	if _, err := f.tool("demo", "workspace_publish", args); err != nil {
		t.Errorf("the publication does not go on: %v", err)
	}
	now.PullRequest = &agentgithub.PullRequest{Number: 9, Branch: "substrate/" + now.Task, State: "open", Commit: strings.Repeat("7", 40)}
	f.must("demo", "workspace_confirm", now)
	if saved := f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any); saved["phase"] != "published" || saved["verified"] != false {
		t.Errorf("after the publication the draft is %v", saved)
	}
}

func TestAgentTriesAgainWithOtherVariables(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	there := filepath.Join(t.TempDir(), "there")
	e.Setup += "; test -e " + there
	f.put("demo", e)
	f.until("demo", machine.StateFailed)
	if err := os.WriteFile(there, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.put("demo", e)
	time.Sleep(200 * time.Millisecond)
	if st := f.status("demo"); st.State != machine.StateFailed {
		t.Fatalf("without any change the environment became %+v", st)
	}
	f.put("demo", e, machine.VariablesHeader, variablesHeader(t, machine.Variable{Name: "REGISTRY_TOKEN", Value: "invented-value"}))
	f.until("demo", machine.StateReady)
}

// A saved variable starts a failed setup again also where the last preparation
// that worked is in use, once per save, and the answer to the save says so.
func TestAgentTriesAgainBesideAnOlderPreparation(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	broken := filepath.Join(t.TempDir(), "broken")
	e.Setup += "; test ! -e " + broken
	saved := func(value string) machine.Status {
		return f.put("demo", e, machine.VariablesHeader, variablesHeader(t, machine.Variable{Name: "REGISTRY_TOKEN", Value: value}))
	}
	saved("one")
	f.until("demo", machine.StateReady)
	made := d.count("commit")
	if err := os.WriteFile(broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.prepareNow("demo")
	fails := func() bool {
		return strings.HasPrefix(f.status("demo").Detail, "The last preparation failed, and the one before it is in use.")
	}
	waitFor(t, fails)
	if st := saved("two"); strings.Contains(st.Detail, "failed") {
		t.Errorf("the answer to the save is %+v", st)
	}
	waitFor(t, fails) // The same trouble, and no third try.
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if !fails() || d.count("commit") != made {
		t.Fatalf("without another save the environment became %+v", f.status("demo"))
	}
	saved("three")
	waitFor(t, func() bool { return d.count("commit") == made+1 && f.status("demo").Detail == "" })
}

// The server looks less often at an environment that failed, so the answer to
// a save already says that the setup runs again.
func TestAgentSaysThatAFailedSetupRunsAgain(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	e.Setup = "exit 1"
	f.put("demo", e)
	f.until("demo", machine.StateFailed)
	if st := f.put("demo", e, machine.VariablesHeader, variablesHeader(t, machine.Variable{Name: "REGISTRY_TOKEN", Value: "invented-value"})); st.State != machine.StatePreparing || st.Detail == "" {
		t.Fatalf("the answer to the save is %+v", st)
	}
	f.until("demo", machine.StateFailed)
}

func TestAgentPreparesWhenTheVariablesAreBack(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	header := variablesHeader(t, machine.Variable{Name: "REGISTRY_TOKEN", Value: "invented-value"})
	f.put("demo", demoEnvironment(), machine.VariablesHeader, header)
	f.until("demo", machine.StateReady)
	made := d.count("commit")
	f.restart()
	f.until("demo", machine.StateReady)
	f.prepareNow("demo")
	waitFor(t, func() bool {
		return f.status("demo").Detail == "Waiting for the server to send the environment's variables again."
	})
	f.put("demo", demoEnvironment(), machine.VariablesHeader, header)
	if f.until("demo", machine.StateReady); d.count("commit") != made+1 {
		t.Fatalf("%d preparations were made", d.count("commit")-made)
	}
}

// The server has to reach the agent to read that Docker does not answer.
func TestAgentStartsWithoutAnAnswerOfDocker(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	for _, id := range []string{"one", "two", "three"} {
		f.put(id, demoEnvironment())
		f.until(id, machine.StateReady)
	}
	f.agent.close()
	hangs := func(ctx context.Context, _ []string, _ io.Reader, _, _ io.Writer, _ ...string) error {
		<-ctx.Done()
		return ctx.Err()
	}
	was := f.agentDocker
	f.agentDocker = hangs
	began := time.Now()
	f.start()
	if took := time.Since(began); took > startWait+3*time.Second {
		t.Errorf("the start took %s", took)
	}
	if code, text := f.do(http.MethodGet, machine.PathEnvironments, nil); code != http.StatusOK || strings.Count(text, `"id"`) != 3 {
		t.Errorf("the list is %d %s", code, text)
	}
	f.agent.close()
	f.agentDocker = was
	f.start()
	f.until("one", machine.StateReady)
}

// endsWithin runs what has to end while Docker takes calls and never answers them.
func endsWithin(t *testing.T, limit time.Duration, what string, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s does not end", what)
	}
}

func TestAgentCommandWhileDockerIsAway(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	args := workspaceArgs{Task: f.open("demo"), Revision: 1, Command: "cat cache/setup"}
	for want, away := range map[string]*atomic.Bool{"it is not running. Start it.": &d.down, "it does not answer.": &d.hangs} {
		away.Store(true)
		endsWithin(t, 3*dockerPatience, "a command", func() {
			if _, err := f.tool("demo", "workspace_exec", args); err == nil || err.Error() != "the command did not run, and the draft is kept as it is. Another command would not run either. "+
				"Tell the owner about the machine: Docker is installed, but "+want {
				t.Errorf("a command answered %v", err)
			}
		})
		away.Store(false)
	}
	f.until("demo", machine.StateReady)
	if last, _ := f.run("demo", "workspace_exec", args); last["output"] != "first\n" {
		t.Fatalf("the same command answered %v once Docker is back", last)
	}
}

func TestAgentGoesOnWhileDockerHangs(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	d.hangs.Store(true)
	defer d.hangs.Store(false)
	f.put("other", demoEnvironment())
	waitFor(t, func() bool { return strings.Contains(f.status("other").Detail, "it does not answer") })
	for _, id := range []string{"demo", "other"} {
		endsWithin(t, 6*dockerPatience, "a removal", func() {
			if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/"+id, nil); code != http.StatusInternalServerError || !strings.Contains(text, "it does not answer") {
				t.Errorf("DELETE of %s answered %d %s", id, code, text)
			}
		})
	}
	endsWithin(t, 3*dockerPatience, "the agent", f.agent.close)
	d.hangs.Store(false)
	f.start()
	for _, id := range []string{"demo", "other"} {
		if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/"+id, nil); code != http.StatusNoContent {
			t.Errorf("the next DELETE of %s answered %d %s", id, code, text)
		}
	}
}

func (f *agentFixture) drafts(id string) int {
	names, _ := filepath.Glob(filepath.Join(f.state, "environments", id, tasksFolder, "*.task"))
	return len(names)
}

// The disk is full when an environment is made or changed, and has room later.
func TestAgentSavesWhatItCouldNotSave(t *testing.T) {
	t.Parallel()
	for _, runtime := range []machine.Runtime{machine.RuntimeDocker, machine.RuntimeHost} {
		t.Run(string(runtime), func(t *testing.T) {
			t.Parallel()
			f := newAgentFixture(t, newAgentDocker(t))
			e := demoEnvironment()
			e.Runtime = runtime
			// A folder in the place of the new file keeps it from being written.
			full := filepath.Join(f.state, "environments", "demo", environmentFile+".new")
			if err := os.MkdirAll(full, 0o700); err != nil {
				t.Fatal(err)
			}
			room := func() {
				if err := os.Remove(full); err != nil {
					t.Fatal(err)
				}
			}
			cannot := func() bool { return strings.HasPrefix(f.status("demo").Detail, "The agent cannot write") }
			f.put("demo", e)
			waitFor(t, cannot)
			f.prepareNow("demo")
			waitFor(t, cannot)
			room()
			f.prepareNow("demo")
			f.until("demo", machine.StateReady)
			f.open("demo")
			f.restart()
			if n := f.drafts("demo"); n != 1 {
				t.Fatalf("after a restart there are %d drafts", n)
			}
			f.until("demo", machine.StateReady)

			if err := os.Mkdir(full, 0o700); err != nil {
				t.Fatal(err)
			}
			e.Check = "true"
			f.put("demo", e)
			// What was ready stays so, with what was asked for. An attempt says at
			// its end what it could not save.
			waitFor(t, func() bool {
				st := f.status("demo")
				return st.State == machine.StateReady && strings.HasPrefix(st.Detail, "The agent cannot write") && strings.HasSuffix(st.Detail, "The agent looks again every minute.")
			})
			if n := f.drafts("demo"); n != 1 {
				t.Fatalf("there are %d drafts", n)
			}
			f.restart()
			if st := f.until("demo", machine.StateReady); st.Drafts != 1 {
				t.Fatalf("after a restart on a full disk the environment is %+v", st)
			}
			room()
			f.put("demo", e)
			f.until("demo", machine.StateReady)
			f.restart()
			if st := f.status("demo"); st.Revision != e.Revision() || st.Drafts != 1 {
				t.Fatalf("after a restart the environment is %+v", st)
			}
		})
	}
}

// A full disk is no fault of an environment, so none waits longer for it.
func TestAgentLooksAgainAtAFullDisk(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	f.free.Store(guestFloor - 1)
	f.put("new", demoEnvironment())
	f.prepareNow("demo")
	const again = "The machine's disk is nearly full. A preparation needs 12 GiB of free space. The agent looks again every minute."
	if st := f.until("new", machine.StateFailed); st.Detail != again {
		t.Fatalf("a new environment on a full disk is %+v", st)
	}
	waitFor(t, func() bool { return strings.HasSuffix(f.status("demo").Detail, again) })
	if st := f.status("demo"); st.State != machine.StateReady || !strings.HasPrefix(st.Detail, "The last preparation failed, and the one before it is in use. ") {
		t.Fatalf("one that was ready is %+v", st)
	}
	f.free.Store(100 << 30)
	f.until("new", machine.StateReady)
	waitFor(t, func() bool { st := f.status("demo"); return st.State == machine.StateReady && st.Detail == "" })
}

func TestAgentSpeaksOfNoSetupWhereThereIsNone(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	hold := make(chan struct{})
	d.hold.Store(&hold)
	defer close(hold)
	e := demoEnvironment()
	e.Setup = ""
	f.put("demo", e)
	making := func() bool {
		h := f.agent.get("demo")
		h.gate.RLock()
		defer h.gate.RUnlock()
		if h.store == nil || h.store.image == noImage {
			return false
		}
		g := h.store.guests
		g.mu.Lock()
		defer g.mu.Unlock()
		return !g.making.IsZero()
	}
	waitFor(t, making)
	if st := f.status("demo"); st.State != machine.StatePreparing || setupRuns(st) {
		t.Errorf("the environment is %+v", st)
	}
}

// endingContext ends when it was looked at so many times.
type endingContext struct {
	context.Context
	end   context.CancelFunc
	looks atomic.Int64
}

func (c *endingContext) Done() <-chan struct{} {
	defer c.looked()
	return c.Context.Done()
}

func (c *endingContext) Err() error {
	defer c.looked()
	return c.Context.Err()
}

func (c *endingContext) looked() {
	if c.looks.Add(-1) == 0 {
		c.end()
	}
}

func TestAgentPreparationMayStopAnywhere(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(*testing.T) (*agentFixture, machine.Environment){
		"docker": func(t *testing.T) (*agentFixture, machine.Environment) {
			return newAgentFixture(t, newAgentDocker(t)), demoEnvironment()
		},
		"agentsubstrate": func(t *testing.T) (*agentFixture, machine.Environment) {
			f, _, _ := newClusterFixture(t)
			return f, clusterEnvironment()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, e := start(t)
			f.put("demo", e)
			f.until("demo", machine.StateReady)
			h := f.agent.get("demo")
			h.stop()
			h.work.Wait()
			for looks := range int64(40) {
				ctx, cancel := context.WithCancel(t.Context())
				ending := &endingContext{Context: ctx, end: cancel}
				ending.looks.Store(looks + 1)
				if h.read(ending, true) == "" {
					h.prepare(ending, true)
				}
				cancel()
			}
		})
	}
}

func TestAgentPreparesAfterAnOutage(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	made := d.count("commit")
	d.down.Store(true)
	f.prepareNow("demo")
	waitFor(t, func() bool { return f.status("demo").State == machine.StateFailed })
	d.down.Store(false)
	if f.until("demo", machine.StateReady); d.count("commit") == made {
		t.Error("the preparation that was asked for never came")
	}
}

// An old failure is not shown while the agent works on.
func TestAgentPreparesAfterAFailure(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e, on := demoEnvironment(), filepath.Join(t.TempDir(), "on")
	e.Setup = awaits(on) + e.Setup
	d.down.Store(true)
	f.put("demo", e)
	f.until("demo", machine.StateFailed)
	d.down.Store(false)
	waitFor(t, func() bool { return strings.HasPrefix(f.status("demo").Detail, "The setup is running.") })
	if st := f.status("demo"); st.State != machine.StatePreparing || st.Log != "" {
		t.Errorf("while its setup runs the environment is %+v", st)
	}
	if err := os.WriteFile(on, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.until("demo", machine.StateReady)
}

func TestAgentStartRemovesNoDrafts(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	for _, id := range []string{"demo", "empty"} {
		f.put(id, demoEnvironment())
		f.until(id, machine.StateReady)
	}
	task := f.open("demo")
	f.agent.close()
	for _, id := range []string{"demo", "empty"} {
		if err := os.Remove(filepath.Join(f.state, "environments", id, environmentFile)); err != nil {
			t.Fatal(err)
		}
	}
	f.start()
	if n := f.drafts("demo"); n != 1 {
		t.Fatalf("the start left %d drafts", n)
	}
	if _, err := os.Stat(filepath.Join(f.state, "environments", "empty")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a removal that was cut off does not go on: %v", err)
	}
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	if got := f.must("demo", "workspace_status", workspaceArgs{})["checkpoint"].(map[string]any)["task"]; got != task {
		t.Errorf("the draft is %v, it was %s", got, task)
	}
}

func TestAgentRemovalFailsAgainWhileFilesStay(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root may remove every file")
	}
	f := newAgentFixture(t, newAgentDocker(t))
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	stuck := filepath.Join(f.state, "environments", "demo", "tasks", "stuck")
	if err := errors.Join(os.Mkdir(stuck, 0o700), os.WriteFile(filepath.Join(stuck, "file"), nil, 0o600), os.Chmod(stuck, 0o500)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(stuck, 0o700) }()
	for range 2 {
		if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusInternalServerError || !strings.HasPrefix(text, "the environment's files could not be removed") {
			t.Fatalf("DELETE answered %d %s", code, text)
		}
	}
	if err := os.Chmod(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if code, text := f.do(http.MethodDelete, machine.PathEnvironments+"/demo", nil); code != http.StatusNoContent {
		t.Fatalf("the last DELETE answered %d %s", code, text)
	}
}

// The agent ends while a new image waits for a command, or Docker is away when
// an environment leaves it.
func TestAgentRemovesImagesOfEarlierRuns(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	d.lacks = "git"
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	e.Packages = []string{"make"}
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	f.must("demo", "workspace_exec", workspaceArgs{Task: f.open("demo"), Revision: 1, Background: true, Command: "sleep 600"})
	built := func() (tags []string) {
		d.mu.Lock()
		defer d.mu.Unlock()
		for ref := range d.refs {
			if strings.HasPrefix(ref, baseImagePrefix) {
				tags = append(tags, ref)
			}
		}
		return tags
	}
	e.Packages = []string{"gcc"}
	f.put("demo", e)
	waitFor(t, func() bool { return f.status("demo").Detail == "The new settings apply when the running commands end." })
	if n := len(built()); n != 2 {
		t.Fatalf("while a command runs Docker has %d images with packages", n)
	}
	f.restart()
	f.until("demo", machine.StateReady)
	waitFor(t, func() bool { return len(built()) == 1 })

	d.down.Store(true)
	e.Runtime, e.Packages = machine.RuntimeHost, nil
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	d.down.Store(false)
	f.restart()
	f.until("demo", machine.StateReady)
	waitFor(t, func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return len(d.images) == 1
	})
}

// Nothing else would ever remove what Docker could not when the environment
// left it.
func TestAgentClearsDockerWhenItIsBack(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	d.lacks = "git"
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	e.Packages = []string{"make"}
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	images := func() int {
		d.mu.Lock()
		defer d.mu.Unlock()
		return len(d.images)
	}
	had := images()
	d.down.Store(true)
	e.Runtime, e.Packages = machine.RuntimeHost, nil
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	time.Sleep(200 * time.Millisecond)
	if n := images(); n != had {
		t.Fatalf("Docker had %d images and has %d", had, n)
	}
	d.down.Store(false)
	waitFor(t, func() bool { return images() == 1 })

	// The preparation of an environment that is in Docker again stays.
	e.Runtime = machine.RuntimeDocker
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	had = images()
	time.Sleep(200 * time.Millisecond)
	if st := f.status("demo"); st.State != machine.StateReady || images() != had {
		t.Fatalf("back in Docker there are %d images of %d and %+v", images(), had, st)
	}
}

func TestAgentWatchesTheToolFiles(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	e.Directory = "src"
	own := e
	own.Image = "registry.example.com/tools:1"
	f.put("demo", e)
	f.put("own", own)
	was := map[string]string{"demo": f.until("demo", machine.StateReady).Commit, "own": f.until("own", machine.StateReady).Commit}
	for _, name := range []string{"mise.toml", "src/.tool-versions"} {
		head := f.repo.commit(map[string]string{name: "a new version\n"})
		for _, id := range []string{"demo", "own"} {
			f.must(id, "workspace_preflight", workspaceArgs{}) // fetches
		}
		waitFor(t, func() bool { return f.status("demo").Commit == head })
	}
	// The files count with an image that the owner named as well.
	waitFor(t, func() bool { return f.status("own").Commit == f.status("demo").Commit })
	if got := f.status("own").Commit; got == was["own"] {
		t.Errorf("an image that the owner named was not prepared again, still from %s", got)
	}
}

func TestAgentDirectoryHasToBeThere(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	e := demoEnvironment()
	e.Directory = "no/such"
	f.put("demo", e)
	if st := f.until("demo", machine.StateFailed); !strings.HasPrefix(st.Detail, "The repository cannot be read as asked: the branch main of team/project has no folder no/such.") {
		t.Fatalf("a missing directory gives %+v", st)
	}
	e.Directory = "src"
	f.put("demo", e)
	f.until("demo", machine.StateReady)
}

// Words for the agent that writes the code change nothing that runs.
func TestAgentWordsChangeNothingThatRuns(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	hold := make(chan struct{})
	d.hold.Store(&hold)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	f.put("demo", e)
	waitFor(t, func() bool { return setupRuns(f.status("demo")) && len(d.names()) == 1 })
	started := d.count("run")
	e.Guidance = "Other words."
	if st := f.put("demo", e); st.Revision != e.Revision() || !setupRuns(st) {
		t.Fatalf("other guidance under a setup gives %+v", st)
	}
	time.Sleep(200 * time.Millisecond)
	if n := d.count("run"); n != started {
		t.Fatalf("other guidance started %d containers", n-started)
	}
	close(hold)
	f.until("demo", machine.StateReady)
	waitFor(t, func() bool { return f.must("demo", "workspace_status", workspaceArgs{})["setup"] == "Other words." })

	f.run("demo", "workspace_exec", workspaceArgs{Task: f.open("demo"), Revision: 1, Command: "true"})
	kept := d.names()
	if len(kept) != 1 {
		t.Fatalf("after a command Docker has %q", kept)
	}
	e.Instructions = "Keep it long."
	f.put("demo", e)
	waitFor(t, func() bool {
		return f.must("demo", "workspace_status", workspaceArgs{})["instructions"] == "Keep it long."
	})
	time.Sleep(200 * time.Millisecond)
	if names := d.names(); !slices.Equal(names, kept) {
		t.Fatalf("other instructions left the containers %q of %q", names, kept)
	}
}

// Without the repository no draft can be opened, whatever an earlier fetch left.
func TestAgentSaysThatTheRepositoryIsRefusedNow(t *testing.T) {
	t.Parallel()
	d := newAgentDocker(t)
	f := newAgentFixture(t, d)
	e := demoEnvironment()
	f.put("demo", e)
	f.until("demo", machine.StateReady)
	args := workspaceArgs{Task: f.open("demo"), Revision: 1, Command: "true"}

	// This remote takes no token, which stands for one that GitHub refuses.
	pin := agentgithub.CheckoutPin(e.Repository, e.Base, e.Directory)
	f.put("demo", e, checkoutHeader, "an-invented-token", checkoutPinHeader, pin)
	refused := func() bool {
		st := f.status("demo")
		return st.State == machine.StateFailed && strings.HasPrefix(st.Detail, unreadRepository+": team/project, branch main. ") && strings.Contains(st.Detail, "tries again")
	}
	waitFor(t, refused)
	time.Sleep(200 * time.Millisecond)
	if !refused() {
		t.Fatalf("some looks later the environment is %+v", f.status("demo"))
	}
	if last, _ := f.run("demo", "workspace_exec", args); last["exitCode"] != 0.0 {
		t.Fatalf("a draft that is open does not go on: %v", last)
	}
	f.put("demo", e)
	f.until("demo", machine.StateReady)

	// The branch goes away. By itself the agent looks once an hour.
	branch := func(from, to string) {
		t.Helper()
		if out, err := exec.Command("git", "-C", f.repo.remote, "branch", "-m", from, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	branch("main", "aside")
	f.prepareNow("demo")
	waitFor(t, func() bool { return strings.Contains(f.status("demo").Detail, "It has no such branch.") })
	branch("aside", "main")
	f.prepareNow("demo")
	f.until("demo", machine.StateReady)
	waitFor(t, func() bool { return f.status("demo").Detail == "" })
}

// A conversation has the token that the agent does not keep, so it learns first
// that the token is no good any more.
func TestAgentLearnsOfARefusalFromAConversation(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t, newAgentDocker(t))
	f.put("demo", demoEnvironment())
	f.until("demo", machine.StateReady)
	h := f.agent.get("demo")
	// A look that began before would read the repository without a token, and
	// forget the refusal.
	waitFor(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.attempt != nil {
			return false
		}
		h.bare = false
		h.store.refused.Store(&refusal{fetchError{said: "fatal: Authentication failed for 'https://github.com/team/project.git/'"}})
		return true
	})
	waitFor(t, func() bool {
		st := f.status("demo")
		return st.State == machine.StateFailed && strings.Contains(st.Detail, "choose an SSH key or a token that may read it")
	})
	f.open("demo") // Its fetch works.
	f.until("demo", machine.StateReady)
}

func TestAgentSaysWhyARepositoryCannotBeRead(t *testing.T) {
	t.Parallel()
	h := &hosted{store: &workspaceStore{config: project{Repository: "team/project", Base: "main"}}}
	const what = "The repository cannot be read: team/project, branch main. "
	for said, want := range map[string]string{
		"remote: Repository not found.\nfatal: repository 'https://github.com/team/project.git/' not found\n": what + "GitHub does not show it to the agent. If it is private, choose an SSH key or a token that may read it. Otherwise check its name.",
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled\n":                what + "GitHub does not show it to the agent. If it is private, choose an SSH key or a token that may read it. Otherwise check its name.",
		"fatal: couldn't find remote ref refs/heads/main\n":                                                   what + "It has no such branch.",
		"fatal: unable to access 'https://github.com/team/project.git/': Could not resolve host: github.com":  what + "This machine cannot reach GitHub: unable to access 'https://github.com/team/project.git/': Could not resolve host: github.com.",
		"fatal: write error: No space left on device\nfatal: fetch-pack: invalid index-pack output\n":         "The machine's disk is nearly full. A preparation needs 12 GiB of free space.",
		"warning: a\nfatal: something\x1b new.\nhint: b\n":                                                    what + "Git said: something  new.",
		"": what + "It took too long, or Git could not run.",
	} {
		if got := h.unread(fetchError{said: said}); got != want {
			t.Errorf("%q becomes %q", said, got)
		}
	}
	unanswered := fetchError{said: "fatal: " + errGitHubNotAtHome.Error() + ": lookup github.com: host not found\n", keyed: true}
	if got := h.unread(unanswered); unanswered.denied() || got != what+"This machine cannot reach GitHub: failed to connect to GitHub over SSH: lookup github.com: host not found."+askAgain {
		t.Errorf("a host that nobody finds becomes %q", got)
	}
}
