//go:build linux

package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// plantBody leaves links to input.args.outside everywhere it can write, and
// tries the same everywhere the server writes or reads: the runner's own
// directory, the program, the wheel cache and the installed environment. It
// answers the directory it ran in and every plant that should have failed.
const plantBody = `
import os, sys
import helper

def main(input, host):
    outside = input["args"]["outside"]
    work = os.getcwd()
    run = os.path.dirname(work)
    program = os.path.dirname(os.path.abspath(sys.argv[0]))
    assert helper.value == 42, "the server's module was replaced"
    assert os.path.dirname(helper.__file__) == os.path.join(program, "mods")
    assert os.listdir(work) == ["tmp"] and os.listdir("tmp") == [], "a previous run's files"

    planted = []
    def refused(what, fn, *args):
        try:
            fn(*args)
        except OSError:
            return
        planted.append(what)

    refused("read", os.listdir, outside)
    refused("read file", open, os.path.join(outside, "helper.py"))
    refused("hard link", os.link, os.path.join(outside, "helper.py"), "hard")
    refused("rename work", os.rename, work, work + "-old")
    refused("rename program", os.rename, program, os.path.join(work, "program"))
    refused("rename mods", os.rename, os.path.join(program, "mods"), os.path.join(work, "mods"))
    refused("unlink host", os.unlink, os.path.join(program, "host.py"))
    base = os.path.dirname(run)
    places = [run, program, os.path.join(program, "mods"), base] + input["args"]["private"]
    if sys.prefix != sys.base_prefix:
        places += [sys.prefix, os.path.join(sys.prefix, "bin"), os.path.dirname(sys.prefix)]
    for place in places:
        refused("link in " + place, os.symlink, outside, os.path.join(place, "planted"))

    # The names the server uses, and used in earlier releases, inside the one
    # directory the body owns.
    os.rmdir("tmp")
    for name in ("tmp", "mods", "program", "work", "venv", "cache", "uv-cache"):
        os.symlink(outside, name)
    for name in ("host.py", "dependencies.py", "helper.py"):
        os.symlink(os.path.join(outside, name), name)
    os.mkdir("nested", 0o300)
    os.symlink(outside, "nested/link")
    os.symlink(os.path.join(outside, "sub", "file"), "nested/file")
    refused("write through a link", open, "tmp/new", "w")
    refused("remove through a link", os.unlink, "tmp/helper.py")
    if input["args"].get("hang"):
        import time
        time.sleep(60)
    return {"output": {"run": run, "planted": planted}}
`

// A body that plants links and swaps directories, then restarts, reaches
// nothing outside its own directory: the server reads, changes and removes
// nothing through what the body left, and the next process gets the server's
// program and an empty directory.
func TestPlantedLinksReachNothing(t *testing.T) {
	r := New()
	requireSandbox(t, r)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	base, err := r.pyDir()
	if err != nil {
		t.Fatal(err)
	}
	for name, head := range map[string]string{"plain": "", "wheels": emptyScript} {
		t.Run(name, func(t *testing.T) {
			if head != "" {
				if !hasUV() {
					t.Skip("uv not on PATH")
				}
				requireConnectGate(t, r)
			}
			outside, untouched := outsideTree(t)
			spec := Spec{
				Repository: "alpha", Function: "~/plant/" + name, Runtime: "python", TimeoutMs: 20000,
				Source: head + plantBody, Modules: map[string]string{"helper.py": "value = 42\n"},
			}
			cache := filepath.Join(base, spec.wheelCacheID()+"-uv")
			input := func(hang bool) Input {
				in := testInput()
				in.Args = map[string]any{"outside": outside, "hang": hang, "private": []any{cache, filepath.Join(cache, "cache")}}
				return in
			}
			t.Cleanup(func() { r.Reconcile(t.Context(), spec.Repository, nil) })

			stops := []struct {
				name string
				stop func()
			}{
				{"swept", func() { r.sweep(nowPlus(idleTTL + 1)) }},
				{"timed out", nil},
				{"retired", func() { r.Reconcile(t.Context(), spec.Repository, nil) }},
			}
			for _, s := range stops {
				if s.stop == nil {
					hung := spec
					hung.TimeoutMs = 2000
					if _, err := r.Invoke(t.Context(), hung, input(true), nil); err == nil {
						t.Fatal("the hung body returned")
					}
				} else {
					res, err := r.Invoke(t.Context(), spec, input(false), nil)
					if err != nil {
						t.Fatalf("before %s: %v", s.name, err)
					}
					out := res.Output.(map[string]any)
					if planted := out["planted"].([]any); len(planted) != 0 {
						t.Fatalf("a body planted: %v", planted)
					}
					s.stop()
					waitGone(t, out["run"].(string))
				}
				waitNoRuns(t, base)
				untouched()
			}
			if name == "wheels" {
				waitNoRuns(t, cache)
			}
		})
	}
}

func waitNoRuns(t *testing.T, dir string) {
	t.Helper()
	runs, err := filepath.Glob(filepath.Join(dir, "run-*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		waitGone(t, run)
	}
}

// A descendant in its own session outlives the kill of the body's process
// group, so it can swap a directory for a link while the server removes the
// tree. Whatever it wins, nothing outside is touched.
func TestCleanupRacesASurvivingDescendant(t *testing.T) {
	r := New()
	requireSandbox(t, r)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	outside, untouched := outsideTree(t)
	spec := Spec{
		Repository: "alpha", Function: "~/plant/race", Runtime: "python", TimeoutMs: 20000,
		Source: `
import os, time

def swap(outside, until):
    # Many names, each in turn a directory with a file and a link outside.
    while time.time() < until:
        for i in range(64):
            name = "sub%d" % i
            for step in (
                lambda: os.mkdir(name),
                lambda: os.close(os.open(name + "/file", os.O_CREAT | os.O_WRONLY)),
                lambda: os.rename(name, name + "-moved"),
                lambda: os.symlink(outside, name),
                lambda: os.unlink(name),
                lambda: os.unlink(name + "-moved/file"),
                lambda: os.rmdir(name + "-moved"),
            ):
                try:
                    step()
                except OSError:
                    pass

def main(input, host):
    until = time.time() + 1
    ready, tell = os.pipe()
    pid = os.fork()
    if pid == 0:
        os.setsid()
        os.write(tell, b"x")
        # Holding the body's stdout would put off the cleanup.
        os.closerange(0, 256)
        swap(input["args"]["outside"] + "/sub", until)
        os._exit(0)
    os.read(ready, 1)
    return {"output": {"run": os.path.dirname(os.getcwd()), "pid": pid}}
`,
	}
	in := testInput()
	in.Args = map[string]any{"outside": outside}
	for range 20 {
		res, err := r.Invoke(t.Context(), spec, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.mu.Lock()
		p := r.pys[spec.Key()]
		r.mu.Unlock()
		r.Reconcile(t.Context(), spec.Repository, nil)
		select {
		case <-p.waited:
		case <-time.After(10 * time.Second):
			t.Fatal("the process was not reaped")
		}
		// Take what the server's one pass left, racing the descendant again.
		run := res.Output.(map[string]any)["run"].(string)
		for end := time.Now().Add(10 * time.Second); ; {
			err := removeTree(run)
			if _, gone := os.Lstat(run); gone != nil {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("the tree outlived its last writer: %v", err)
			}
		}
		untouched()
	}
}
