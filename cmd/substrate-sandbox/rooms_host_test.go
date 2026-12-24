package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// newHostFixture is a worker whose machine is the sandbox. Its user has a home
// of the test's own.
func newHostFixture(t *testing.T, p preparation) (*guestFixture, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &guestFixture{worktreeFixture: newWorktreeFixture(t, true, ".")}
	f.login = func(context.Context) []string {
		env := []string{"HOME=" + home, "PATH=" + filepath.Join(home, "bin") + ":" + os.Getenv("PATH")}
		for _, pair := range baseEnvironment() {
			if strings.HasPrefix(pair, "XDG_") || strings.HasPrefix(pair, "DBUS_") {
				env = append(env, pair)
			}
		}
		// A tool that a setup installed may bring variables.
		if raw, err := os.ReadFile(filepath.Join(home, ".profile")); err == nil {
			env = append(env, strings.Fields(string(raw))...)
		}
		return env
	}
	f.image = hostImage
	f.free.Store(100 << 30)
	f.baseSHA = f.commit(map[string]string{".gitignore": "/cache/\n", "src/check.sh": "true\n"})
	f.configure(func(cfg *project) {
		cfg.Check, cfg.Worktree.Prepare, cfg.Worktree.Runtime = "sh src/check.sh", &p, runtimeHost
	})
	return f, home
}

func alive(t *testing.T, pidFile string) (int, bool) {
	t.Helper()
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil && zombie(stat) {
		return pid, false
	}
	return pid, syscall.Kill(pid, 0) == nil
}

func TestHostCommandsFindMiseTools(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: `mkdir -p ~/.local/share/mise/shims
printf '#!/bin/sh\necho "shim of $1"\n' > ~/.local/share/mise/shims/invented-tool
chmod +x ~/.local/share/mise/shims/invented-tool; invented-tool setup`})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if said := f.must(scope, &cp, "invented-tool command"); said != "shim of command\n" {
		t.Errorf("a command said %q", said)
	}
	shims := filepath.Join(home, ".local/share/mise/shims")
	for want, env := range map[string][]string{
		"PATH=/bin:" + shims:      {"HOME=" + home, "PATH=/bin"},
		"PATH=" + shims + ":/bin": {"HOME=" + home, "PATH=" + shims + ":/bin"},
		"PATH=/usr/bin:/bin":      {"PATH=/usr/bin:/bin"},
	} {
		if got := withMiseTools(env); got[len(got)-1] != want {
			t.Errorf("%q becomes %q", env, got)
		}
	}
}

func TestHostSandboxWorksOnADraft(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{
		Command: `printf '#!/bin/sh\necho "tool of $TOOL_HOME"\n' > ~/bin/sbm-tool; chmod +x ~/bin/sbm-tool
echo TOOL_HOME=$HOME > ~/.profile
mkdir -p cache; pwd -P > cache/where; ln -s "$(pwd -P)/cache/where" cache/link`,
		Start: "echo started >> cache/starts",
	})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "src/app.go", "package src // next\n")
	where := f.store.guests.rooms.(*hostRooms).workspace()
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(where)); err == nil {
		where = filepath.Join(resolved, hostWorkspace)
	}
	got := f.must(scope, &cp, `sbm-tool; pwd -P; cat cache/link; echo "$HOME"; git status --porcelain; git log --format=%s origin/main | wc -l | tr -d ' '`)
	if want := "tool of " + home + "\n" + where + "\n" + where + "\n" + home + "\nM  src/app.go\n2\n"; got != want {
		t.Fatalf("a command found:\n%s\nwant:\n%s", got, want)
	}
	// Changes come back, and build output stays in the draft's own room.
	if code, out := f.run(scope, &cp, "echo '// more' >> src/app.go && echo built > cache/output", true); code != 0 || out != "[sandbox] Taken into the draft: src/app.go.\n" {
		t.Fatalf("keep answered %d %q", code, out)
	}
	other := strings.Repeat("b", 64)
	next := f.opened(other)
	if got := f.must(other, &next, "test ! -e cache/output && git status --porcelain && pwd -P"); got != where+"\n" {
		t.Fatalf("another draft found %q", got)
	}
	if got := f.must(scope, &cp, "cat cache/output; tail -1 src/app.go; wc -l < cache/starts | tr -d ' '"); got != "built\n// more\n3\n" {
		t.Fatalf("the first draft found %q", got)
	}
	cp = f.edit(scope, cp, "src/check.sh", "test ! -e cache/output && sbm-tool && git status --porcelain\n")
	f.check(scope, cp)
	if w, err := f.store.load(scope); err != nil || w.LastCheck == nil || w.LastCheck.ExitCode != 0 || w.LastCheck.Output != "tool of "+home+"\nM  src/app.go\nM  src/check.sh\n" {
		t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
	}
	all, err := f.store.guests.rooms.list(t.Context())
	if err != nil || len(all) != 2 {
		t.Fatalf("after a check there are the rooms %+v, %v", all, err)
	}
	if raw, err := f.call(scope, "workspace_status", workspaceArgs{}); err != nil || plainAnswer(raw)["runtime"] != "host" {
		t.Errorf("the status names another runtime: %v", err)
	}
	for _, tool := range f.store.tools() {
		if (tool.Name == "workspace_exec" || tool.Name == "workspace_check") && (strings.Contains(tool.Description, "offline") || !strings.Contains(tool.Description, "directly on the owner's machine")) {
			t.Errorf("%s says %q", tool.Name, tool.Description)
		}
	}
}

// expandingRun is systemd-run as of version 258, as far as a command can tell:
// it replaces braced variables and doubled dollars unless it is told not to.
const expandingRun = `#!/bin/bash
echo "$1" >> "$0.calls"
if [ "$1" = --help ]; then echo '     --expand-environment=BOOL    Control expansion of environment variables'; exit; fi
expand=yes
while [ "$1" != -- ]; do
  if [ "$1" = --expand-environment=no ]; then expand=no; fi
  shift
done
shift
if [ $expand = yes ]; then
  all=()
  for word; do all+=("$(printf %s "$word" | sed -E 's/[$][{][^}]*[}]//g; s/[$][$]/$/g')"); done
  set -- "${all[@]}"
fi
exec "$@"
`

// The shell gets the text of a command as it was written, from systemd too.
func TestHostCommandsReachTheShellAsWritten(t *testing.T) {
	t.Parallel()
	const line = `echo "$HOME|${HOME}|${UNSET-fallback}|$(($$ > 0))|%h|\$x"`
	for name, emulated := range map[string]bool{"the machine's own systemd": false, "a systemd that expands": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, home := newHostFixture(t, preparation{Command: "mkdir -p cache; " + line + " > cache/setup", Start: line + " > cache/start"})
			run := filepath.Join(t.TempDir(), "systemd-run")
			if emulated {
				if err := os.WriteFile(run, []byte(expandingRun), 0o755); err != nil {
					t.Fatal(err)
				}
				f.systemdRun = run
				f.restart()
			}
			want := home + "|" + home + "|fallback|1|%h|$x\n"
			scope := strings.Repeat("a", 64)
			cp := f.ready(scope)
			if got := f.must(scope, &cp, "cat cache/setup cache/start; "+line); got != want+want+want {
				t.Fatalf("the shell got:\n%swant three times:\n%s", got, want)
			}
			f.configure(func(cfg *project) { cfg.Check = line })
			f.look()
			other := strings.Repeat("b", 64)
			f.check(other, f.opened(other))
			if w, err := f.store.load(other); err != nil || w.LastCheck == nil || w.LastCheck.Output != want {
				t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
			}
			if !emulated {
				if len(f.store.guests.rooms.(*hostRooms).scope) == 0 && os.Getenv("SUBSTRATE_TEST_HOST_SCOPE") != "" {
					t.Fatal("systemd keeps no scope for this user")
				}
				return
			}
			raw, err := os.ReadFile(run + ".calls")
			if n := strings.Count(string(raw), "--help\n"); err != nil || n != 1 {
				t.Errorf("systemd-run was asked %d times what it can do: %v", n, err)
			}
		})
	}
}

// An older one refuses the option, so it is not told.
func TestLiteralArgumentsOfAnOlderSystemd(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "systemd-run")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := literalArguments(t.Context(), program); err == nil {
		t.Fatal("a program that fails says what it can do")
	}
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho '  --scope  Run this as scope'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if option, err := literalArguments(t.Context(), program); err != nil || len(option) != 0 {
		t.Fatalf("it gets %q, %v", option, err)
	}
}

// What a command leaves behind ends with the call, also a daemon in a session
// of its own and one that closed its output late.
func TestHostCommandLeavesNothingRunning(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: "true"})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if err := os.WriteFile(filepath.Join(home, "bin", "daemon.sh"), []byte("echo $$ > \"$1\"\nsleep 300\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	leave := `sleep 300 & echo $! > ~/job
perl -e 'use POSIX; fork and exit; POSIX::setsid(); exec "sh", "$ENV{HOME}/bin/daemon.sh", "$ENV{HOME}/daemon"'
while ! test -s ~/daemon; do sleep 0.05; done; echo done`
	if got := f.must(scope, &cp, leave); got != "done\n" {
		t.Fatalf("a command that leaves processes answered %q", got)
	}
	if took := time.Since(began); took > time.Minute {
		t.Errorf("the call waited %s for what the command left", took)
	}
	for _, name := range []string{"job", "daemon"} {
		if pid, up := alive(t, filepath.Join(home, name)); up {
			t.Errorf("%s runs on as process %d", name, pid)
		}
	}
	// So does what runs at a cancellation.
	raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "sleep 300 & echo $! > ~/late; sleep 300", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	cp.Revision = raw.(map[string]any)["revision"].(int)
	f.store.mu.Lock()
	job := f.store.jobs[scope]
	f.store.mu.Unlock()
	waitFor(t, func() bool { info, err := os.Stat(filepath.Join(home, "late")); return err == nil && info.Size() > 0 })
	if _, err := f.call(scope, "workspace_cancel", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatal(err)
	}
	<-job.done
	if pid, up := alive(t, filepath.Join(home, "late")); up {
		t.Errorf("a canceled command runs on as process %d", pid)
	}
}

func TestHostCommandLimits(t *testing.T) {
	t.Parallel()
	f, _ := newHostFixture(t, preparation{Command: "true"})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	h, name := f.store.guests.rooms.(*hostRooms), f.store.guests.name(scope)
	if there, _ := h.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the room does not start again")
	}
	defer h.kill(t.Context(), name)
	run := func(c roomCommand) (int, string) {
		t.Helper()
		var said excerpt
		c.stdout, c.stderr = &said, &said
		err := h.exec(t.Context(), name, c)
		var exit interface{ ExitCode() int }
		code := 0
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("%q: %v", c.argv, err)
		}
		return code, said.last(1 << 10)
	}
	began := time.Now()
	if code, out := run(roomCommand{limit: time.Second, argv: []string{"/bin/sh", "-c", "echo begun; sleep 60; echo ended"}}); code != 137 || out != "begun" || time.Since(began) > 30*time.Second {
		t.Errorf("a command over its time ended with %d after %s: %q", code, time.Since(began), out)
	}
	if code, _ := run(roomCommand{argv: []string{"/bin/sh", "-c", "exit 7"}}); code != 7 {
		t.Errorf("exit code 7 came back as %d", code)
	}
	secret := "one line\nand 'another'"
	if _, out := run(roomCommand{env: []string{"API_TOKEN=" + secret, "PATH=/usr/bin:/bin"}, argv: []string{"/bin/sh", "-c", `echo "$API_TOKEN|$PATH"`}}); out != secret+"|/usr/bin:/bin" {
		t.Errorf("a command with variables found %q", out)
	}
	if len(h.scope) == 0 {
		if os.Getenv("SUBSTRATE_TEST_HOST_SCOPE") != "" {
			t.Fatal("systemd keeps no scope for this user")
		}
		t.Skip("systemd keeps no scope for this user, so there is no limit to the memory")
	}
	if code, out := run(roomCommand{argv: []string{"/bin/sh", "-c", "cat /proc/self/cgroup; head -c 3000m /dev/zero | tail -c 2900m > /dev/null"}}); code != 137 || !strings.Contains(out, name+".slice") {
		t.Errorf("a command over its memory ended with %d: %q", code, out)
	}
}

// A worker that ended leaves its drafts, its images and perhaps a command that
// still runs.
func TestHostSandboxAfterARestart(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: preparedTools + "; echo prepared >> ~/log"})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "src/app.go", "package src // next\n")
	f.must(scope, &cp, "echo built > cache/output")
	old, name := f.store.guests.rooms.(*hostRooms), f.store.guests.name(scope)
	if there, _ := old.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the room does not start again")
	}
	var said excerpt
	if err := old.exec(t.Context(), name, roomCommand{stdout: &said, stderr: &said, argv: []string{"/bin/sh", "-c", "sleep 300 > /dev/null 2>&1 & echo $! > ~/left"}}); err != nil {
		t.Fatal(err)
	}
	if _, up := alive(t, filepath.Join(home, "left")); !up {
		t.Fatal("nothing is left for the restart")
	}
	f.restart()
	if pid, up := alive(t, filepath.Join(home, "left")); up {
		t.Errorf("a command of the earlier worker runs on as process %d", pid)
	}
	f.look()
	if got := f.must(scope, &cp, "cat cache/tools; test ! -e cache/output; git status --porcelain; cat ~/log"); got != "ready\nM  src/app.go\nprepared\n" {
		t.Fatalf("after a restart the draft found %q", got)
	}
	// What was cut short is no image and no room.
	h := f.store.guests.rooms.(*hostRooms)
	for _, dir := range []string{h.imageDir("cut"), h.roomDir("cut"), filepath.Join(h.imageDir(f.store.guests.images[0].id), hostPartial+"cut")} {
		if err := os.MkdirAll(filepath.Join(dir, hostWorkspace, "locked", "folder"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, hostWorkspace, "locked"), 0o500); err != nil {
			t.Fatal(err)
		}
	}
	f.restart()
	f.store.guests.profile().Command += "; true"
	f.look()
	h = f.store.guests.rooms.(*hostRooms)
	h.behind.Wait()
	if all, err := h.list(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("the rooms %+v, %v are left", all, err)
	}
	for dir, want := range map[string]int{"images": 1, "trash": 0, "images/" + f.store.guests.images[0].id: 3} { // The checkout, a copy and the record.
		if entries, err := os.ReadDir(filepath.Join(h.dir, dir)); err != nil || len(entries) != want {
			t.Errorf("%s holds %v, %v", dir, entries, err)
		}
	}
}

// The user's settings for Git reach the user's commands and not the worker's
// scripts, which must read every change.
func TestHostScriptsKeepToTheirOwnSettings(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: "true"})
	for name, text := range map[string]string{
		".gitconfig":     "[core]\n\texcludesFile = " + home + "/ignored\n\thooksPath = " + home + "/hooks\n[user]\n\tname = Someone\n",
		"ignored":        "*.new\n",
		"hooks/post-xyz": "",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if code, out := f.run(scope, &cp, "git config user.name; echo text > src/file.new", true); code != 0 || out != "Someone\n[sandbox] Taken into the draft: src/file.new.\n" {
		t.Fatalf("keep answered %d %q", code, out)
	}
}

// Commands wait for a preparation, as both run at one path.
func TestHostCommandWaitsForAPreparation(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: "true"})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.store.guests.profile().Command = "touch ~/begun; while ! test -e ~/go; do sleep 0.05; done; echo second > second"
	done := make(chan error, 1)
	go func() { done <- f.store.guests.update(t.Context(), false) }()
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(home, "begun")); return err == nil })
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.store.worktreeDelta(t.Context(), scope, w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.guests.command(ctx, guestCall{scope: scope, draft: d, command: "true"}); err == nil || !strings.Contains(err.Error(), "in preparation since") {
		t.Errorf("a command that waited in vain: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := f.must(scope, &cp, "ls ~/go >/dev/null; git status --porcelain"); got != "" {
		t.Errorf("a command after the preparation found %q", got)
	}
}

func TestHostPackages(t *testing.T) {
	t.Parallel()
	// Stand-ins for the machine's programs. Only apt-get is there, and sudo asks
	// for a password unless the test says otherwise.
	tools := map[string]string{
		"apt-get": `echo "$@" >> ~/calls; [ "$1" = update ] || { [ -e ~/broken ] && echo "E: Unable to locate package $6" && exit 100; echo "$6" >> ~/installed; }`,
		"dpkg":    `grep -qx "$2" ~/installed`,
		"sudo":    `[ -e ~/allowed ] || { echo "sudo: a password is required"; exit 1; }; shift; exec "$@"`,
	}
	f, home := newHostFixture(t, preparation{Command: "cat ~/installed > tools", Packages: []string{"here", "ripgrep"}})
	for name, script := range tools {
		if err := os.WriteFile(filepath.Join(home, "bin", name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("installed", "here\n")
	prepare := func() error { f.now = f.now.Add(7 * time.Hour); return f.store.guests.update(t.Context(), false) }
	if os.Geteuid() != 0 {
		if err := prepare(); err == nil || !strings.HasSuffix(err.Error(), "prepare again: sudo apt-get install -y -q -o DPkg::Lock::Timeout=300 ripgrep") {
			t.Fatalf("a user who may not install: %v", err)
		}
	}
	write("allowed", "")
	write("broken", "")
	if err := prepare(); err == nil || !strings.Contains(err.Error(), "exit code 100: E: Unable to locate package ripgrep") {
		t.Fatalf("a package that does not exist: %v", err)
	}
	if err := os.Remove(filepath.Join(home, "broken")); err != nil {
		t.Fatal(err)
	}
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(home, "installed")); err != nil || string(raw) != "here\nripgrep\n" {
		t.Fatalf("installed %q, %v", raw, err)
	}
	// Nothing is asked for that is there already.
	write("calls", "")
	f.store.guests.profile().Command += "; true"
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(home, "calls")); err != nil || len(raw) != 0 {
		t.Fatalf("a second preparation called apt-get %q, %v", raw, err)
	}
	for _, name := range []string{"-y", "a b", "a;b", ""} {
		if err := (&preparation{Command: "true", Packages: []string{name}}).validate("."); err == nil {
			t.Errorf("the package %q passed", name)
		}
	}
}

// The user's own shell answers, and nothing of the worker's environment does.
func TestLoginEnvironment(t *testing.T) {
	t.Setenv("SUBSTRATE_SANDBOX_WORKER_TOKEN", "a worker's secret")
	t.Setenv("OF_THE_WORKER", "yes")
	env := loginEnvironment(t.Context())
	if !slices.ContainsFunc(env, func(pair string) bool { return strings.HasPrefix(pair, "PATH=/") }) || !slices.ContainsFunc(env, func(pair string) bool { return strings.HasPrefix(pair, "HOME=") }) {
		t.Errorf("no PATH or HOME among %d variables", len(env))
	}
	for _, pair := range env {
		if strings.HasPrefix(pair, "SUBSTRATE_SANDBOX_") || strings.HasPrefix(pair, "OF_THE_WORKER") {
			t.Errorf("a command would get the worker's %q", pair)
		}
	}
	// A profile that prints, and a function that Bash exports.
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("echo welcome\nexport A='two\nlines' PATH=\"$HOME/bin:$PATH\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := askShell(t.Context(), []string{"HOME=" + home, "PATH=/usr/bin:/bin"}, []string{"/bin/sh", "-l", "-c", "echo " + loginMark + "; env -0; echo " + loginMark})
	if !slices.Contains(got, "A=two\nlines") || !slices.ContainsFunc(got, func(pair string) bool {
		return strings.HasPrefix(pair, "PATH=") && strings.Contains(pair, home+"/bin:")
	}) {
		t.Errorf("a login shell gave %q", got)
	}
	if got := askShell(t.Context(), []string{"PATH=/bin"}, []string{"/bin/sh", "-c", "exit 1"}); got != nil {
		t.Errorf("a shell that fails gave %q", got)
	}
}

func TestHostRuntimePolicy(t *testing.T) {
	t.Parallel()
	f, _ := newHostFixture(t, preparation{Command: "true"})
	for name, change := range map[string]func(*worktreeConfig){
		"no preparation":      func(c *worktreeConfig) { c.Prepare = nil },
		"a network of Docker": func(c *worktreeConfig) { c.Prepare = &preparation{Command: "true", Network: "bridge"} },
		"packages with Docker": func(c *worktreeConfig) {
			c.Runtime, c.Prepare = "", &preparation{Command: "true", Packages: []string{"git"}}
		},
	} {
		c := *f.store.config.Worktree
		change(&c)
		if err := c.validateRuntime(); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	if _, err := openWorkspaces(f.configPath, "sha256:"+strings.Repeat("c", 64)); err == nil {
		t.Error("the machine as a sandbox starts from an image")
	}
}

// The other tests have stand-ins for the user's account and the package
// manager. This one installs a small package on the machine that it runs on.
func TestHostSandboxMachine(t *testing.T) {
	name, program, _ := strings.Cut(os.Getenv("SUBSTRATE_TEST_HOST_PACKAGE"), ":")
	if name == "" || program == "" {
		t.Skip("set SUBSTRATE_TEST_HOST_PACKAGE to package:program on a machine that may be changed")
	}
	f, _ := newHostFixture(t, preparation{
		Command: `mkdir -p ~/.local/bin && printf '#!/bin/sh\necho installed\n' > ~/.local/bin/sbm-setup-tool && chmod +x ~/.local/bin/sbm-setup-tool
grep -q sbm-setup-tool ~/.bashrc || echo 'export PATH="$HOME/.local/bin:$PATH" # sbm-setup-tool' >> ~/.bashrc`,
		Packages: []string{name},
	})
	f.login = loginEnvironment
	f.restart()
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if got := f.must(scope, &cp, "command -v "+program+" > /dev/null && echo \"$USER\" && sbm-setup-tool"); got != accountName()+"\ninstalled\n" {
		t.Fatalf("a command found %q", got)
	}
}
