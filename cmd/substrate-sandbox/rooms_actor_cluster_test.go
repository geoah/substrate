package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The other tests have a stand-in for Agent Substrate. This one has a real
// installation, for what only that can show: that a prepared image starts as
// an actor, rests with its files and stays inside its limits.
func TestActorSandboxCluster(t *testing.T) {
	image, space := os.Getenv("SUBSTRATE_TEST_PREPARED_IMAGE"), os.Getenv("SUBSTRATE_TEST_ACTOR_SPACE")
	if image == "" || space == "" {
		t.Skip("set SUBSTRATE_TEST_PREPARED_IMAGE as for TestPreparedSandboxDocker, SUBSTRATE_TEST_ACTOR_SPACE and SUBSTRATE_TEST_ACTOR_REGISTRY")
	}
	program := filepath.Join(t.TempDir(), "substrate-sandbox")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", program, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	f := &guestFixture{worktreeFixture: newWorktreeFixture(t, true, ".")}
	f.image, f.guest = image, program
	f.prepare(preparation{
		Command: "mkdir -p cache && echo built > cache/output; echo tools > ~/tools; ln -s ~/tools ~/link; chmod 600 ~/tools; sleep 300 &",
		Start:   "rm -f ~/daemon && (sleep 300 & echo $! > ~/daemon)",
	})
	f.configure(func(cfg *project) {
		cfg.Worktree.TimeoutSeconds, cfg.Worktree.Runtime = 15, runtimeActor
		cfg.Worktree.Cluster = &actorCluster{
			Space: space, Registry: cmp.Or(os.Getenv("SUBSTRATE_TEST_ACTOR_REGISTRY"), "localhost:5001/substrate-test"),
			Workers: os.Getenv("SUBSTRATE_TEST_ACTOR_WORKERS"),
		}
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		rooms := f.actorRooms()
		rooms.made.remove(ctx, rooms.prefix()+prepareScope)
		left, err := rooms.list(ctx)
		if err != nil {
			t.Error(err)
		}
		for _, r := range left {
			rooms.remove(ctx, r.name)
		}
		images, err := rooms.images(ctx)
		if err != nil {
			t.Error(err)
		}
		for _, i := range images {
			rooms.removeImage(ctx, i.id)
		}
	})
	if state, _ := clusterState(t.Context(), runtime.GOOS, f.store.config.Worktree.Cluster.call); !state.Available {
		t.Fatalf("the cluster cannot be used: %s", state.Detail)
	}

	began := time.Now()
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	t.Logf("prepared in %s", time.Since(began))
	cp = f.edit(scope, cp, "src/app.go", "package src // next\n")
	began = time.Now()
	got := f.must(scope, &cp, `id -u; pwd
cat ~/link cache/output; stat -c %a ~/tools
git status --porcelain; git diff-files --name-only
git log --format=%s origin/main | wc -l | tr -d ' '
kill -0 "$(cat ~/daemon)" && echo daemon
touch /etc/x 2>/dev/null || echo unprivileged
getent hosts example.com >/dev/null || echo offline
echo mine > ~/mine; echo mine > /tmp/mine`)
	if want := "65532\n/workspace\ntools\nbuilt\n600\nM  src/app.go\n2\ndaemon\nunprivileged\noffline\n"; got != want {
		t.Fatalf("the sandbox holds:\n%s\nwant:\n%s", got, want)
	}
	t.Logf("the first command took %s", time.Since(began))

	name, rooms := f.store.guests.name(scope), f.actorRooms()
	waitFor(t, func() bool {
		var found actorRecord
		return rooms.read(t.Context(), &found, "get", "actor", name, rooms.space()) == nil && found.Status.State == "ACTOR_STATE_SUSPENDED"
	})
	began = time.Now()
	if code, out := f.run(scope, &cp, "cat ~/mine /tmp/mine; echo '// more' >> src/app.go; echo x > cache/new", true); code != 0 || out != "mine\nmine\n[sandbox] Taken into the draft: src/app.go.\n" {
		t.Fatalf("keep answered %d %q", code, out)
	}
	t.Logf("a command after a pause took %s", time.Since(began))
	cp = f.edit(scope, cp, "src/check.sh", "test ! -e ~/mine && test ! -e cache/new && cat cache/output && git status --porcelain\n")
	cp = f.check(scope, cp)
	if w, err := f.store.load(scope); err != nil || w.LastCheck == nil || w.LastCheck.Output != "built\nM  src/app.go\nM  src/check.sh\n" {
		t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
	}

	if there, _ := rooms.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the actor does not start again")
	}
	var out, said bytes.Buffer
	in := bytes.Repeat([]byte("0123456789abcde\n"), 3<<20)
	began = time.Now()
	err := rooms.exec(t.Context(), name, roomCommand{
		env: []string{"API_TOKEN=two\nlines"}, limit: time.Minute, stdin: bytes.NewReader(in), stdout: &out, stderr: &said,
		argv: []string{"/bin/sh", "-c", `cat; echo "$API_TOKEN $1" >&2; exit 7`, "sandbox", "word"},
	})
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || said.String() != "two\nlines word\n" || !bytes.Equal(out.Bytes(), in) {
		t.Fatalf("a command with input answered %d bytes, %q, %v", out.Len(), said.String(), err)
	}
	t.Logf("48 MiB went in and out in %s", time.Since(began))
	rooms.kill(t.Context(), name)
	if os.Getenv("SUBSTRATE_TEST_ACTOR_NETWORK") != "" {
		actorReaches(t, rooms, name, f.store.guests.images[0].id)
	}

	code, text := f.run(scope, &cp, "echo started; setsid sleep 60 & sleep 60", false)
	if code != 137 || !strings.HasPrefix(text, "started\n[sandbox] The command was stopped after ") {
		t.Errorf("a command out of time answered %d %q", code, text)
	}
	if text = f.must(scope, &cp, "cat ~/mine; ls /proc | grep -c '^[0-9]'"); !strings.HasPrefix(text, "mine\n") {
		t.Errorf("the command after it found %q", text)
	}
	code, text = f.run(scope, &cp, "head -c 1500m /dev/zero | tail -c 1400m", false)
	if want := "[sandbox] The command was killed, most likely for using more than 1g of memory. Do less at once.\n"; code != 137 || !strings.HasSuffix(text, want) {
		t.Errorf("a command with too much memory answered %d %q", code, text)
	}
	if text = f.must(scope, &cp, "git status --porcelain; cat ~/mine 2>/dev/null || echo fresh"); !strings.HasPrefix(text, "M  src/app.go\nM  src/check.sh\n") {
		t.Errorf("the command after it found %q", text)
	}
	t.Logf("after one with too much memory: %q", text)
}

// actorReaches looks at what a command with network can reach: public sites
// over HTTP and TLS, and nothing of the cluster or of the machine.
func actorReaches(t *testing.T, rooms *actorRooms, name, image string) {
	t.Helper()
	rooms.mu.Lock()
	rooms.rooms[name].network = true
	rooms.mu.Unlock()
	if there, _ := rooms.resume(t.Context(), name, image); !there {
		t.Fatal("the actor does not start again")
	}
	var out excerpt
	err := rooms.exec(t.Context(), name, roomCommand{limit: time.Minute, stdout: &out, stderr: &out, argv: []string{"/bin/sh", "-c", `
for url in https://example.com http://example.com https://kubernetes.default.svc.cluster.local http://10.0.0.1 http://169.254.169.254 http://localhost:5001 http://127.0.0.1.nip.io; do
curl -s -m 20 -o /dev/null -w "$url %{http_code}\n" "$url"
done
git ls-remote https://github.com/octocat/Hello-World HEAD | cut -c 41-
curl -s -m 5 --noproxy '*' https://example.com || echo no way around`}})
	want := `https://example.com 200
http://example.com 200
https://kubernetes.default.svc.cluster.local 000
http://10.0.0.1 502
http://169.254.169.254 502
http://localhost:5001 000
http://127.0.0.1.nip.io 502
	HEAD
no way around
`
	if got, _ := out.text(); err != nil || got != want {
		t.Errorf("with network a command reached %v:\n%s", err, got)
	}
	rooms.kill(t.Context(), name)
	rooms.mu.Lock()
	rooms.rooms[name].network = false
	rooms.mu.Unlock()
}
