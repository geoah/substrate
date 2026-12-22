package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/geoah/substrate/internal/vocabulary"
)

// A real body's memory, processes, CPU and scratch, a child's included, count
// toward its own repository and no other.
func TestUsageMeasuresARunningBody(t *testing.T) {
	r := New()
	t.Cleanup(func() {
		r.Reconcile(t.Context(), "busy", nil)
		r.Reconcile(t.Context(), "quiet", nil)
	})
	const busy = `
import os, subprocess, sys, tempfile, time

def main(input, host):
    global held, child
    held = bytearray(64 << 20)
    child = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)
    with open(os.path.join(tempfile.gettempdir(), "scratch"), "wb") as f:
        f.write(b"x" * (8 << 20))
    spent = time.process_time()
    while time.process_time() - spent < 0.3:
        pass
    return {"output": "ok"}
`
	run := func(repository, source string) {
		t.Helper()
		spec := Spec{Repository: repository, Function: "example.com/f", Runtime: vocabulary.RuntimePython, Source: source, TimeoutMs: 20_000}
		if _, err := r.Invoke(t.Context(), spec, testInput(), nil); err != nil {
			t.Fatal(err)
		}
	}
	run("busy", busy)
	run("quiet", "def main(input, host):\n    return {\"output\": \"ok\"}\n")
	r.meter.sampleDisk()
	r.meter.sample(readProcesses())

	got, quiet := r.Usage("busy"), r.Usage("quiet")
	if got.Processes != 2 || got.Tasks < 2 {
		t.Errorf("busy runs %d processes and %d tasks, want the body and its child", got.Processes, got.Tasks)
	}
	if got.Memory < 64<<20 || got.ProcessMemoryPeak < 64<<20 || got.MemoryPeak < got.Memory {
		t.Errorf("busy's memory = %+v, want the 64 MiB it holds", got)
	}
	if got.CPUSeconds < 0.25 {
		t.Errorf("busy used %.2f s of CPU, want the 0.3 it burned", got.CPUSeconds)
	}
	if got.Scratch < 8<<20 {
		t.Errorf("busy's scratch = %d bytes, want the 8 MiB it wrote", got.Scratch)
	}
	if quiet.Processes != 1 || quiet.Memory == 0 || quiet.Memory >= 64<<20 || quiet.Scratch >= 1<<20 {
		t.Errorf("quiet = %+v, want its own interpreter alone", quiet)
	}

	r.Reconcile(t.Context(), "busy", nil)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		r.meter.sample(readProcesses())
		if r.Usage("busy").Memory == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("busy still holds memory after its body was retired: %+v", r.Usage("busy"))
		}
	}
	if after := r.Usage("busy"); after.CPUSeconds < got.CPUSeconds || after.ScratchPeak < 8<<20 {
		t.Errorf("busy after it ended = %+v, want its CPU and peaks kept", after)
	}
}

// A body shapes the tree the server walks, so neither depth nor width may cost
// the server more than a walk's bounds: both trees here took fs.WalkDir many
// seconds or hundreds of MiB.
func TestDiskUsageIsBoundedOnAHostileTree(t *testing.T) {
	bounded := func(t *testing.T, dir string) int64 {
		t.Helper()
		var before runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		stop, peak := make(chan struct{}), make(chan uint64)
		go func() {
			var most uint64
			for {
				var now runtime.MemStats
				runtime.ReadMemStats(&now)
				most = max(most, now.HeapAlloc)
				select {
				case <-stop:
					peak <- most
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
		}()
		started := time.Now()
		size := diskUsage(dir, started.Add(maxWalkTime))
		took := time.Since(started)
		close(stop)
		// One batch and one stat past the bound, on a loaded machine.
		if took > 3*maxWalkTime {
			t.Errorf("the walk took %s, want about %s at most", took, maxWalkTime)
		}
		if most := <-peak; most > before.HeapAlloc+64<<20 {
			t.Errorf("the walk held %d MiB, want under 64", (most-before.HeapAlloc)>>20)
		}
		return size
	}

	t.Run("deep", func(t *testing.T) {
		const levels = 20_000
		dir := t.TempDir()
		at, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		// os.RemoveAll holds a descriptor a level: take the levels out from
		// the top instead.
		t.Cleanup(func() {
			top, next := filepath.Join(dir, "d"), filepath.Join(dir, "next")
			for os.Rename(filepath.Join(top, "d"), next) == nil {
				_ = os.Remove(top)
				_ = os.Rename(next, top)
			}
		})
		for range levels {
			err := at.Mkdir("d", 0o700)
			if errors.Is(err, unix.ENAMETOOLONG) && os.Getenv("CI") == "" {
				_ = at.Close()
				t.Skip("AppArmor confines this process, and refuses the tree itself")
			}
			if err != nil {
				t.Fatal(err)
			}
			next, err := at.OpenRoot("d")
			if err != nil {
				t.Fatal(err)
			}
			_ = at.Close()
			at = next
		}
		_ = at.Close()
		// The levels past the depth bound are not opened.
		walk := diskWalk{until: time.Now().Add(time.Minute)}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !walk.directory(root, 0) || walk.files != maxWalkDepth+1 {
			t.Errorf("the walk saw %d entries, want %d", walk.files, maxWalkDepth+1)
		}
		bounded(t, dir)
	})

	t.Run("wide", func(t *testing.T) {
		const files, writers = 2 * maxWalkedFiles, 8
		dir := t.TempDir()
		var group sync.WaitGroup
		for w := range writers {
			group.Go(func() {
				for i := w; i < files; i += writers {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("a-long-enough-name-to-cost-something-%d", i)))
					if err != nil {
						t.Error(err)
						return
					}
					_ = f.Close()
				}
			})
		}
		group.Wait()
		bounded(t, dir)
		walk := diskWalk{until: time.Now().Add(time.Minute)}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		if walk.directory(root, 0) || walk.files != maxWalkedFiles+1 {
			t.Errorf("the walk stopped at %d files, want past %d", walk.files, maxWalkedFiles)
		}
	})
}

// A repository's scratch gets one walk's time a pass, and a pass that is still
// running is not joined by a second.
func TestSampleDiskRunsOnce(t *testing.T) {
	var m meter
	m.sampling = true
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	m.start("a", 1000, dir)
	m.sizing = true
	m.sampleDisk()
	if got := m.usage("a").Scratch; got != 0 {
		t.Errorf("a second pass sized %d bytes beside the first", got)
	}
	m.sizing = false
	m.sampleDisk()
	if got := m.usage("a").Scratch; got < 1<<20 || m.sizing {
		t.Errorf("scratch = %d, sizing %v, want the file and the pass over", got, m.sizing)
	}
}
