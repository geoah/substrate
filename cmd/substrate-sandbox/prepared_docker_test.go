package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// The other tests have a stand-in for Docker. This one has a real daemon, for
// what only that can show: networks, users, limits, processes and layers.
func TestPreparedSandboxDocker(t *testing.T) {
	image := os.Getenv("SUBSTRATE_TEST_PREPARED_IMAGE")
	if image == "" {
		t.Skip("set SUBSTRATE_TEST_PREPARED_IMAGE to the ID of a local image with Git, for user 65532")
	}
	f := &guestFixture{worktreeFixture: newWorktreeFixture(t, true, ".")}
	f.image = image
	other := strings.Repeat("b", 64)
	docker := func(args ...string) string {
		t.Helper()
		var out, said bytes.Buffer
		if err := runDocker(t.Context(), nil, nil, &out, &said, args...); err != nil {
			t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, said.String())
		}
		return strings.TrimSpace(out.String())
	}
	f.commit(map[string]string{"media/raw/film.txt": "a long film\n", "media/index.txt": "index\n"})
	f.prepare(preparation{
		Command: `mkdir -p cache && echo built > cache/output
echo tools > ~/tools
ls /sys/class/net | tr '\n' ' ' > ~/networks
sleep 300 &`,
		// What it starts keeps the call's output open, as a careless daemon does.
		Start:   `rm -f ~/daemon && (sleep 300 & echo $! > ~/daemon)`,
		Exclude: []string{"media/raw"},
	})
	f.configure(func(cfg *project) { cfg.Worktree.TimeoutSeconds = 15 })
	g := f.store.guests
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, name := range []string{g.name(strings.Repeat("a", 64)), g.name(other), g.checkName(other), g.name(prepareScope), g.checkName(strings.Repeat("a", 64))} {
			g.rooms.remove(ctx, name)
		}
		if err := g.load(ctx); err != nil {
			t.Error(err)
		}
		for _, i := range g.images {
			if err := runDocker(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", i.id); err != nil {
				t.Errorf("image %s stays: %v", i.id, err)
			}
		}
	})

	began := time.Now()
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	t.Logf("prepared in %s", time.Since(began))
	cp = f.edit(scope, cp, "src/app.go", "package src // next\n")
	got := f.must(scope, &cp, `id -u
ls /sys/class/net | tr '\n' ' '; echo
cat ~/tools cache/output; grep -c eth ~/networks
git status --porcelain; git diff-files --name-only
git log --format=%s origin/main | wc -l | tr -d ' '
ls media; test ! -e /var/run/docker.sock
kill -0 "$(cat ~/daemon)" && echo daemon
touch /etc/x 2>/dev/null || echo unprivileged
echo mine > ~/mine`)
	if want := "65532\nlo \ntools\nbuilt\n1\nM  src/app.go\n3\nindex.txt\ndaemon\nunprivileged\n"; got != want {
		t.Fatalf("the sandbox holds:\n%s\nwant:\n%s", got, want)
	}
	name := g.name(scope)
	if state := docker("inspect", "--format={{.State.Running}} {{.HostConfig.NetworkMode}} {{len .Mounts}}", name); state != "false none 0" {
		t.Fatalf("between two commands the container is %s", state)
	}

	began = time.Now()
	if code, out := f.run(scope, &cp, "cat ~/mine; echo '// more' >> src/app.go; echo x > cache/new", true); code != 0 || out != "mine\n[sandbox] Taken into the draft: src/app.go.\n" {
		t.Fatalf("keep answered %d %q", code, out)
	}
	t.Logf("a command took %s", time.Since(began))
	if d := f.delta(scope); string(d.Changed["src/app.go"].Data) != "package src // next\n// more\n" || len(d.Changed) != 1 {
		t.Fatalf("the draft holds %v", d.Changed)
	}

	cp = f.edit(scope, cp, "src/check.sh", "test ! -e ~/mine && test ! -e cache/new && cat cache/output && git status --porcelain\n")
	cp = f.check(scope, cp)
	if w, err := f.store.load(scope); err != nil || w.LastCheck == nil || w.LastCheck.Output != "built\nM  src/app.go\nM  src/check.sh\n" {
		t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
	}
	if there, _ := g.rooms.resume(t.Context(), name, g.images[0].id); !there {
		t.Fatal("the container does not start again")
	}
	var heard excerpt
	err := g.rooms.exec(t.Context(), name, roomCommand{
		env: []string{"API_TOKEN=two\nlines", "HOME=/tmp"}, limit: time.Minute, stdout: &heard, stderr: &heard,
		argv: []string{"/bin/sh", "-c", `echo "$API_TOKEN $HOME $1"; env | grep -c SUBSTRATE_; exit 7`, "sandbox", "word"},
	})
	var exit interface{ ExitCode() int }
	if got, _ := heard.text(); got != "two\nlines /tmp word\n0\n" || !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("a command with variables answered %q, %v", got, err)
	}
	g.rooms.kill(t.Context(), name)
	if names := docker("ps", "--all", "--filter=label="+guestWorkerLabel+"="+g.id, "--format={{.Names}}"); names != name {
		t.Fatalf("the check left %q", names)
	}

	code, out := f.run(scope, &cp, "head -c 1500m /dev/zero | tail -c 1400m | wc -c", false)
	if !strings.Contains(out, "0\n") && code != 137 {
		t.Errorf("a command with too much memory answered %d %q", code, out)
	}
	code, out = f.run(scope, &cp, "head -c 1500m /dev/zero | tail -c 1400m", false)
	if want := "[sandbox] The command was killed, most likely for using more than 1g of memory. Do less at once.\n"; code != 137 || !strings.HasSuffix(out, want) {
		t.Errorf("a command with too much memory answered %d %q", code, out)
	}
	if code, out = f.run(scope, &cp, "echo started; sleep 60 & sleep 60", false); code != 137 || !strings.HasPrefix(out, "started\n[sandbox] The command was stopped after ") {
		t.Errorf("a command out of time answered %d %q", code, out)
	}

	raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "echo up > ~/up; sleep 60", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	cp.Revision = raw.(map[string]any)["revision"].(int)
	f.store.mu.Lock()
	job := f.store.jobs[scope]
	f.store.mu.Unlock()
	waitFor(t, func() bool {
		return runDocker(t.Context(), nil, nil, io.Discard, io.Discard, "exec", name, "/bin/sh", "-c", "test -e ~/up") == nil
	})
	if _, err := f.call(scope, "workspace_cancel", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatal(err)
	}
	<-job.done
	if state := docker("inspect", "--format={{.State.Running}}", name); state != "false" {
		t.Fatal("a canceled command runs on")
	}
	if got := f.must(scope, &cp, "git status --porcelain; cat ~/up"); got != "M  src/app.go\nM  src/check.sh\nup\n" {
		t.Fatalf("the command after a canceled one found %q", got)
	}

	// Two drafts work at once, and tidying leaves both alone.
	f.room(2)
	if err := f.background(scope, &cp, "echo one > ~/one; until test -e ~/go; do sleep 0.1; done; cat ~/one"); err != nil {
		t.Fatal(err)
	}
	second := f.opened(other)
	second = f.edit(other, second, "src/check.sh", "test ! -e ~/one && echo checked\n")
	for _, command := range []string{"echo two > ~/one; cat ~/one", ""} {
		if err := f.background(other, &second, command); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return !f.running(other) })
	}
	w, err := f.store.load(other)
	if err != nil || w.LastExec == nil || w.LastExec.Output != "two\n" || !w.Verified || !f.running(scope) {
		t.Fatalf("beside another draft's command one left %+v and the check %+v, %v", w.LastExec, w.LastCheck, err)
	}
	f.store.tend(t.Context())
	docker("exec", name, "/bin/sh", "-c", "touch ~/go")
	waitFor(t, func() bool { return !f.running(scope) })
	if last := f.status(scope).LastExec; last == nil || last.Output != "one\n" {
		t.Fatalf("a command beside another draft's left %+v", last)
	}

	// A command that takes longer than its call goes on in the background.
	f.close(scope, f.status(scope).Checkpoint)
	f.store.config.Worktree.TimeoutSeconds = 5
	cp = f.opened(scope)
	answer, err := f.foreground(t.Context(), scope, cp, "echo '// late' >> src/app.go; sleep 6; echo late", true)
	if err != nil || answer["running"] != true {
		t.Fatalf("a command that takes long answered %v, %v", answer, err)
	}
	waitFor(t, func() bool { return !f.running(scope) })
	if last := f.status(scope).LastExec; last == nil || last.ExitCode != 0 || last.Output != "late\n[sandbox] Taken into the draft: src/app.go.\n" {
		t.Fatalf("a command that took long left %+v", last)
	}
	f.atRest()
}
