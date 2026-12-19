package workerlimits

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/sys/unix"
)

func TestWorkerLimits(t *testing.T) {
	const status = `Uid: 65532 65532 65532 65532
Gid: 65532 65532 65532 65532
Groups: 65532
NoNewPrivs: 1
CapEff: 0
CapPrm: 0
CapAmb: 0
CapInh: 0
CapBnd: 0000000000080000`
	const cg = "sys/fs/cgroup/"
	fixture := func() fstest.MapFS {
		return fstest.MapFS{
			"proc/self/status":     {Data: []byte(status)},
			"proc/self/cgroup":     {Data: []byte("0::/\n")},
			"proc/self/mountinfo":  {Data: []byte("10 9 0:1 / /tmp rw - tmpfs tmpfs rw\n")},
			cg + "cgroup.procs":    {Data: []byte(strconv.Itoa(os.Getpid()))},
			cg + "cpu.max":         {Data: []byte("50000 100000\n")},
			cg + "memory.max":      {Data: []byte("134217728\n")},
			cg + "memory.swap.max": {Data: []byte("0\n")},
			cg + "pids.max":        {Data: []byte("64\n")},
		}
	}
	root := unix.Statfs_t{Flags: unix.ST_RDONLY}
	tmp := unix.Statfs_t{Type: unix.TMPFS_MAGIC, Flags: unix.ST_NODEV | unix.ST_NOSUID, Blocks: 16384, Bsize: 4096, Files: 8192}
	group := unix.Statfs_t{Type: unix.CGROUP2_SUPER_MAGIC, Flags: unix.ST_RDONLY}
	if err := check(fixture(), root, tmp, group); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"proc/self/cgroup":     "0::/other",
		"proc/self/mountinfo":  "10 9 0:1 / /tmp/.cache rw - ext4 dev rw",
		cg + "cgroup.procs":    "0",
		cg + "cpu.max":         "max 100000",
		cg + "memory.max":      "max",
		cg + "memory.swap.max": "1",
		cg + "pids.max":        "max",
	} {
		files := fixture()
		files[name].Data = []byte(value)
		if err := check(files, root, tmp, group); err == nil {
			t.Errorf("accepted %s = %q", name, value)
		}
		delete(files, name)
		if err := check(files, root, tmp, group); err == nil {
			t.Errorf("accepted missing %s", name)
		}
	}
	for _, field := range []string{"Uid", "Gid", "Groups", "NoNewPrivs", "CapEff", "CapPrm", "CapAmb", "CapInh", "CapBnd"} {
		value := "1"
		switch field {
		case "Uid", "Gid":
			value = "65532 65532 0 65532"
		case "Groups", "NoNewPrivs":
			value = "0"
		}
		if err := privileges(status + "\n" + field + ": " + value); err == nil {
			t.Errorf("accepted %s = %q", field, value)
		}
	}
	if err := privileges(strings.Replace(status, "0000000000080000", "0", 1)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(root, tmp, group *unix.Statfs_t){
		"writable root":      func(r, _, _ *unix.Statfs_t) { r.Flags = 0 },
		"writable cgroup":    func(_, _, g *unix.Statfs_t) { g.Flags = 0 },
		"wrong controller":   func(_, _, g *unix.Statfs_t) { g.Type = unix.TMPFS_MAGIC },
		"unlimited size":     func(_, s, _ *unix.Statfs_t) { s.Blocks = 0 },
		"unlimited inodes":   func(_, s, _ *unix.Statfs_t) { s.Files = 0 },
		"larger than memory": func(_, s, _ *unix.Statfs_t) { s.Blocks = 32769 },
		"noexec wheels":      func(_, s, _ *unix.Statfs_t) { s.Flags |= unix.ST_NOEXEC },
		"disk cache":         func(_, s, _ *unix.Statfs_t) { s.Type = unix.EXT4_SUPER_MAGIC },
	} {
		r, s, g := root, tmp, group
		change(&r, &s, &g)
		if err := check(fixture(), r, s, g); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
