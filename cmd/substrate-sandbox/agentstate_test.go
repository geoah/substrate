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
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	return strings.HasPrefix(st.Detail, "The setup has been running since ")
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
	block := filepath.Join(dir, environmentFile+".new")
	if err := os.Mkdir(block, 0o700); err != nil { // Stands for a disk without space.
		t.Fatal(err)
	}
	f.start()
	if st := f.status("demo"); st.State != machine.StateFailed || st.Drafts != 1 {
		t.Errorf("without a store the environment is %+v", st)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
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
	refused("1 draft is open.")
	if err := os.WriteFile(filepath.Join(dir, "tasks", strings.Repeat("b", 64)+".task"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("2 drafts are open.")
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
	if code, text := f.do(http.MethodPut, machine.PathEnvironments+"/demo", e); code != http.StatusConflict || !strings.HasPrefix(text, "1 draft is open.") {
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
		d.images[other], d.refs["registry.example.com/tools:1"] = d.images[d.refs[defaultImage]], other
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
		change(&e)
		f.put("demo", e)
		f.until("demo", machine.StateReady)
		if verified() {
			t.Errorf("after another %s the draft is still verified", name)
		}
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
	waitFor(t, func() bool { return f.status("demo").Detail == "The new settings apply when the running command ends." })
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

func TestAgentSaysWhyARepositoryCannotBeRead(t *testing.T) {
	t.Parallel()
	h := &hosted{store: &workspaceStore{config: project{Repository: "team/project", Base: "main"}}}
	const what = "The repository cannot be read: team/project, branch main. "
	for said, want := range map[string]string{
		"remote: Repository not found.\nfatal: repository 'https://github.com/team/project.git/' not found\n": what + "GitHub does not show it to the agent. If it is private, choose the GitHub account or the token that may read it. Otherwise check its name.",
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled\n":                what + "GitHub does not show it to the agent. If it is private, choose the GitHub account or the token that may read it. Otherwise check its name.",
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
}
