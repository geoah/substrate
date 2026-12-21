package runner

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Usage is what one repository's function processes take from the machine:
// its bodies, the wheel installs that prepare them, and every process either
// starts. It is a measurement. Nothing here stops or refuses anything.
//
// The peaks run from the server's start. A process born and gone between two
// samples adds nothing to the memory, process and task figures; its CPU is
// counted once its parent has waited for it.
type Usage struct {
	CPUSeconds float64
	// Memory sums the resident memory of every process, so a page two of them
	// share counts twice. ProcessMemoryPeak is the most one process has held,
	// the kernel's own high-water mark.
	Memory, MemoryPeak, ProcessMemoryPeak int64
	// Tasks is processes and their threads, which is what a pid limit counts.
	Processes, Tasks, TasksPeak int
	// Scratch is the disk the bodies' writable directories hold, and
	// Environments the installed wheels of the live bodies with their caches.
	Scratch, ScratchPeak, Environments int64
}

const (
	usageInterval = 5 * time.Second
	// diskSamples is how many samples pass between two walks of the
	// directories: a walk costs a stat per file, a sample one per process.
	diskSamples = 12
	// A body decides how many files its scratch holds, how deep they lie and
	// how fast they read, and the walk runs in the server. These bound one
	// walk: past any of them the size is what was seen so far.
	maxWalkedFiles = 200_000
	maxWalkDepth   = 64
	maxWalkTime    = time.Second
	// walkBatch is how many names one directory yields at a time, so a wide
	// one is never held whole.
	walkBatch = 256
	// clockTicks is USER_HZ, the unit of the CPU fields in /proc/<pid>/stat:
	// 100 on every architecture the image ships.
	clockTicks = 100
)

// walkSlots bounds the walks at once: each holds two descriptors a level.
var walkSlots = make(chan struct{}, 4)

// meter measures the processes the runner starts. The zero value is ready.
type meter struct {
	mu           sync.Mutex
	repositories map[string]*Usage
	trees        map[*processTree]struct{}
	sampling     bool
	// sizing is set while a sampleDisk runs.
	sizing bool
}

// processTree is one process the runner started and all its descendants.
type processTree struct {
	repository string
	root       int
	exited     bool
	// pids holds every member seen so far with its start time, which tells a
	// recycled pid apart. A member stays one after its parent dies and it is
	// handed to pid 1, where its ancestry no longer says whose it is.
	pids map[int]uint64
	// counted is the CPU already added to the repository's total.
	counted float64
	// work is the writable directory, environment the read-only ones the body
	// runs from, sized once.
	work         string
	environment  []string
	scratch      int64
	environments int64
}

// start begins measuring a started process. A caller with no repository (an
// operator's wheel check, the script worker) is not measured.
func (m *meter) start(repository string, pid int, work string, environment ...string) *processTree {
	if repository == "" {
		return nil
	}
	t := &processTree{repository: repository, root: pid, pids: map[int]uint64{}, work: work, environment: environment}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.trees == nil {
		m.trees, m.repositories = map[*processTree]struct{}{}, map[string]*Usage{}
	}
	if m.repositories[repository] == nil {
		m.repositories[repository] = &Usage{}
	}
	m.trees[t] = struct{}{}
	if !m.sampling {
		m.sampling = true
		go m.run()
	}
	return t
}

// ended records a process that was waited for. The caller has not removed its
// directories yet, so the last size of its scratch is read here.
func (m *meter) ended(t *processTree, state *os.ProcessState) {
	if t == nil {
		return
	}
	scratch := diskUsage(t.work, time.Now().Add(maxWalkTime))
	m.mu.Lock()
	defer m.mu.Unlock()
	t.exited, t.work, t.environment = true, "", nil
	delete(t.pids, t.root)
	if state != nil {
		m.count(t, (state.UserTime() + state.SystemTime()).Seconds())
	}
	t.scratch = scratch
	m.sumDisk()
	t.scratch, t.environments = 0, 0
	m.sumDisk()
}

// usage answers the last sample of a repository.
func (m *meter) usage(repository string) Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u := m.repositories[repository]; u != nil {
		return *u
	}
	return Usage{}
}

// run samples until no measured process is left.
func (m *meter) run() {
	for n := 1; ; n++ {
		time.Sleep(usageInterval)
		if n%diskSamples == 0 {
			// Apart from the samples, which a slow walk would hold up.
			go m.sampleDisk()
		}
		m.sample(readProcesses())
		m.mu.Lock()
		if len(m.trees) == 0 {
			m.sampling = false
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
	}
}

// count adds the part of a tree's CPU total not counted before. A descendant
// that dies unwaited takes its time out of the total, so the total can fall
// and the counter must not.
func (m *meter) count(t *processTree, total float64) {
	if total > t.counted {
		m.repositories[t.repository].CPUSeconds += total - t.counted
		t.counted = total
	}
}

// sample attributes every process in the table to the tree it descends from.
func (m *meter) sample(table map[int]process) {
	m.mu.Lock()
	defer m.mu.Unlock()
	owner := map[int]*processTree{}
	for t := range m.trees {
		for pid, started := range t.pids {
			if p, ok := table[pid]; ok && p.started == started {
				owner[pid] = t
			} else {
				delete(t.pids, pid)
			}
		}
		if p, ok := table[t.root]; ok && !t.exited && p.parent == os.Getpid() {
			owner[t.root] = t
		}
	}
	cpu := map[*processTree]float64{}
	for _, u := range m.repositories {
		u.Memory, u.Processes, u.Tasks = 0, 0, 0
	}
	for pid, p := range table {
		t := treeOf(pid, table, owner)
		if t == nil {
			continue
		}
		t.pids[pid] = p.started
		cpu[t] += p.cpu
		u := m.repositories[t.repository]
		u.Memory += p.memory
		u.Processes++
		u.Tasks += p.tasks
		u.ProcessMemoryPeak = max(u.ProcessMemoryPeak, p.memory, memoryPeak(pid))
	}
	for t := range m.trees {
		m.count(t, cpu[t])
		if t.exited && len(t.pids) == 0 {
			delete(m.trees, t)
		}
	}
	for _, u := range m.repositories {
		u.MemoryPeak, u.TasksPeak = max(u.MemoryPeak, u.Memory), max(u.TasksPeak, u.Tasks)
	}
}

// treeOf climbs from pid to the nearest process a tree already holds. The
// table is read one process at a time, so a pid recycled meanwhile could close
// a loop: the climb is bounded.
func treeOf(pid int, table map[int]process, owner map[int]*processTree) *processTree {
	for range len(table) {
		if t := owner[pid]; t != nil {
			return t
		}
		p, ok := table[pid]
		if !ok {
			return nil
		}
		pid = p.parent
	}
	return nil
}

// sampleDisk sizes every live tree's directories, unless the last pass still
// does. The walks run unlocked. One repository's scratch gets one walk's time
// a pass, however many bodies it spreads it over.
func (m *meter) sampleDisk() {
	type sizes struct {
		work                  string
		environment           []string
		scratch, environments int64
	}
	found := map[*processTree]*sizes{}
	m.mu.Lock()
	if m.sizing {
		m.mu.Unlock()
		return
	}
	m.sizing = true
	for t := range m.trees {
		found[t] = &sizes{work: t.work, environment: t.environment}
	}
	m.mu.Unlock()
	left := map[string]time.Duration{}
	for t, s := range found {
		if _, ok := left[t.repository]; !ok {
			left[t.repository] = maxWalkTime
		}
		started := time.Now()
		s.scratch = diskUsage(s.work, started.Add(left[t.repository]))
		left[t.repository] -= time.Since(started)
		for _, dir := range s.environment {
			s.environments += diskUsage(dir, time.Now().Add(maxWalkTime))
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sizing = false
	for t, s := range found {
		if t.exited {
			continue
		}
		t.scratch = s.scratch
		if len(s.environment) > 0 {
			t.environments, t.environment = s.environments, nil
		}
	}
	m.sumDisk()
}

func (m *meter) sumDisk() {
	for _, u := range m.repositories {
		u.Scratch, u.Environments = 0, 0
	}
	for t := range m.trees {
		u := m.repositories[t.repository]
		u.Scratch += t.scratch
		u.Environments += t.environments
	}
	for _, u := range m.repositories {
		u.ScratchPeak = max(u.ScratchPeak, u.Scratch)
	}
}

// diskUsage is the space allocated under dir, read until a time and within the
// walk's bounds. The body owns the tree and may change it meanwhile, so the
// walk goes down by open directories, which no link leads out of, and what
// cannot be read is left out.
func diskUsage(dir string, until time.Time) int64 {
	if dir == "" {
		return 0
	}
	walkSlots <- struct{}{}
	defer func() { <-walkSlots }()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0
	}
	w := diskWalk{until: until}
	w.directory(root, 0)
	return w.total
}

type diskWalk struct {
	until time.Time
	files int
	total int64
}

// directory adds what dir holds and closes it. It answers false once the walk
// is over its files or its time.
func (w *diskWalk) directory(dir *os.Root, depth int) bool {
	defer func() { _ = dir.Close() }()
	list, err := dir.Open(".")
	if err != nil {
		return true
	}
	defer func() { _ = list.Close() }()
	for {
		names, err := list.Readdirnames(walkBatch)
		for _, name := range names {
			if w.files++; w.files > maxWalkedFiles || time.Now().After(w.until) {
				return false
			}
			info, err := dir.Lstat(name)
			if err != nil {
				continue
			}
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				w.total += st.Blocks * 512
			}
			if !info.IsDir() || depth == maxWalkDepth {
				continue
			}
			if sub, err := dir.OpenRoot(name); err == nil && !w.directory(sub, depth+1) {
				return false
			}
		}
		if err != nil {
			return true
		}
	}
}

// process is one row of the process table.
type process struct {
	parent  int
	started uint64
	cpu     float64
	memory  int64
	tasks   int
}

// readProcesses reads the whole table from /proc, empty where there is none.
func readProcesses() map[int]process {
	table := map[int]process{}
	dir, err := os.Open("/proc")
	if err != nil {
		return table
	}
	defer func() { _ = dir.Close() }()
	names, _ := dir.Readdirnames(-1)
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + name + "/stat")
		if err != nil {
			continue // gone since the listing
		}
		if p, ok := parseStat(stat); ok {
			table[pid] = p
		}
	}
	return table
}

// parseStat reads one /proc/<pid>/stat line (proc_pid_stat(5)). The second
// field is the command in parentheses, which the process names itself and may
// fill with spaces and parentheses, so the fields count from the last one.
func parseStat(line []byte) (process, bool) {
	end := bytes.LastIndexByte(line, ')')
	if end < 0 {
		return process{}, false
	}
	fields := bytes.Fields(line[end+1:])
	// fields[0] is the state, field 3 of the manual page.
	const first, last = 3, 24
	if len(fields) <= last-first {
		return process{}, false
	}
	at := func(field int) string { return string(fields[field-first]) }
	// The kernel writes every one of these, so a field that does not parse is
	// a line that is not a process.
	parent, err1 := strconv.Atoi(at(4))
	tasks, err2 := strconv.Atoi(at(20))
	started, err3 := strconv.ParseUint(at(22), 10, 64)
	pages, err4 := strconv.ParseInt(at(24), 10, 64)
	if errors.Join(err1, err2, err3, err4) != nil {
		return process{}, false
	}
	p := process{parent: parent, tasks: tasks, started: started, memory: pages * int64(os.Getpagesize())}
	// Its own user and system time, and that of the children it waited for.
	for field := 14; field <= 17; field++ {
		ticks, err := strconv.ParseFloat(at(field), 64)
		if err != nil {
			return process{}, false
		}
		p.cpu += ticks / clockTicks
	}
	return p, true
}

// memoryPeak is the kernel's high-water mark of a process's resident memory,
// 0 where it has none. The rusage of a finished process is no substitute: it
// keeps the mark from before the exec, which is the server's own memory.
func memoryPeak(pid int) int64 {
	status, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0
	}
	_, rest, ok := bytes.Cut(status, []byte("\nVmHWM:"))
	if !ok {
		return 0
	}
	value, _, _ := bytes.Cut(rest, []byte(" kB"))
	kib, _ := strconv.ParseInt(string(bytes.TrimSpace(value)), 10, 64)
	return kib << 10
}
