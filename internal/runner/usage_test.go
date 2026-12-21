package runner

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseStat(t *testing.T) {
	// A process names its own command, so one may look like more fields.
	const line = "42 (a) R 1 (b)) S 7 42 42 0 -1 4194304 100 0 0 0 250 50 30 20 20 0 3 0 9876 1000000 25 18446744073709551615 1 1 0\n"
	got, ok := parseStat([]byte(line))
	want := process{parent: 7, started: 9876, cpu: 3.5, memory: 25 * int64(os.Getpagesize()), tasks: 3}
	if !ok || got != want {
		t.Fatalf("parseStat = %+v, %v, want %+v", got, ok, want)
	}
	for _, bad := range []string{"", "42 (a", "42 (a) S 7", strings.Replace(line, "9876", "x", 1)} {
		if _, ok := parseStat([]byte(bad)); ok {
			t.Errorf("parseStat(%q) answered", bad)
		}
	}
}

// Two repositories, one process table: each process counts toward the
// repository whose body it descends from, also after its parent died.
func TestMeterAttributesATable(t *testing.T) {
	var m meter
	m.sampling = true // the test samples by hand
	self := os.Getpid()
	a := m.start("a", 1000, "")
	m.start("b", 2000, "")
	if m.start("", 3000, "") != nil {
		t.Error("a process of no repository is measured")
	}
	table := map[int]process{
		self:  {parent: 1, started: 1, cpu: 90, memory: 900, tasks: 9},
		1000:  {parent: self, started: 10, cpu: 1, memory: 100, tasks: 2},
		1001:  {parent: 1000, started: 11, cpu: 2, memory: 50, tasks: 1},
		1002:  {parent: 1001, started: 12, cpu: 3, memory: 25, tasks: 1},
		2000:  {parent: self, started: 20, cpu: 7, memory: 10, tasks: 1},
		3000:  {parent: self, started: 30, cpu: 5, memory: 5, tasks: 1},
		40000: {parent: 1, started: 40, cpu: 5, memory: 5, tasks: 1},
	}
	m.sample(table)
	check := func(repository string, cpu float64, memory int64, processes, tasks int) {
		t.Helper()
		got := m.usage(repository)
		if math.Abs(got.CPUSeconds-cpu) > 1e-9 || got.Memory != memory || got.Processes != processes || got.Tasks != tasks {
			t.Fatalf("%s = %+v, want cpu %v, memory %d, %d processes, %d tasks", repository, got, cpu, memory, processes, tasks)
		}
	}
	check("a", 6, 175, 3, 4)
	check("b", 7, 10, 1, 1)
	check("absent", 0, 0, 0, 0)

	// The middle process died unwaited: its time leaves the total and the
	// counter stands. Its child was handed to pid 1 and is still a's.
	delete(table, 1001)
	table[1002] = process{parent: 1, started: 12, cpu: 3.5, memory: 25, tasks: 1}
	m.sample(table)
	check("a", 6, 125, 2, 3)

	// The body ended; what it left running still counts, and a recycled pid
	// does not.
	m.ended(a, nil)
	delete(table, 1000)
	m.sample(table)
	check("a", 6, 25, 1, 1)
	table[1002] = process{parent: self, started: 99, memory: 999, tasks: 1}
	m.sample(table)
	check("a", 6, 0, 0, 0)
	if got := m.usage("a"); got.MemoryPeak != 175 || got.TasksPeak != 4 {
		t.Errorf("a's peaks = %+v, want 175 bytes and 4 tasks", got)
	}
	if len(m.trees) != 1 {
		t.Errorf("%d trees held, want b's alone", len(m.trees))
	}
}

func TestDiskUsageStaysInsideTheDirectory(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	big := make([]byte, 1<<20)
	for _, path := range []string{filepath.Join(outside, "big"), filepath.Join(dir, "big")} {
		if err := os.WriteFile(path, big, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Minute)
	if got := diskUsage(dir, until); got < 1<<20 || got > 3<<19 {
		t.Errorf("diskUsage = %d, want the one file of 1 MiB", got)
	}
	if got := diskUsage(filepath.Join(dir, "absent"), until); got != 0 {
		t.Errorf("diskUsage of nothing = %d", got)
	}
}
