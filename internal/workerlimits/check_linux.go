// Package workerlimits checks the resource boundary provisioned for a single
// repository. The operator assigns one container per repository. The worker
// cannot determine whether the operator started a second container for it.
package workerlimits

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Check must succeed before accepting work, including dependency preparation.
func Check() error {
	if os.Getenv("HOME") != "/tmp" || os.TempDir() != "/tmp" {
		return errors.New("worker needs home and temporary storage on /tmp")
	}
	if cache := os.Getenv("XDG_CACHE_HOME"); cache != "" && cache != "/tmp" {
		return errors.New("worker cache must stay on /tmp")
	}
	var root, tmp, group unix.Statfs_t
	for path, stat := range map[string]*unix.Statfs_t{"/": &root, "/tmp": &tmp, "/sys/fs/cgroup": &group} {
		if err := unix.Statfs(path, stat); err != nil {
			return fmt.Errorf("worker: statfs %s: %w", path, err)
		}
	}
	if err := check(os.DirFS("/"), root, tmp, group); err != nil {
		return err
	}
	if err := unix.Access("/tmp", unix.W_OK|unix.X_OK); err != nil {
		return fmt.Errorf("worker needs write access to /tmp: %w", err)
	}
	return nil
}

func check(files fs.FS, root, tmp, group unix.Statfs_t) error {
	if root.Flags&unix.ST_RDONLY == 0 {
		return errors.New("worker needs a read-only root")
	}
	if group.Type != unix.CGROUP2_SUPER_MAGIC || group.Flags&unix.ST_RDONLY == 0 {
		return errors.New("worker needs read-only cgroup v2")
	}
	// Wheel environments can load native libraries. A noexec cache would
	// pass a pure Python health check and fail only on those installations.
	const required = unix.ST_NOSUID | unix.ST_NODEV
	if tmp.Type != unix.TMPFS_MAGIC || tmp.Flags&required != required ||
		tmp.Flags&(unix.ST_RDONLY|unix.ST_NOEXEC) != 0 || tmp.Blocks == 0 || tmp.Files == 0 || tmp.Bsize <= 0 {
		return errors.New("worker needs /tmp on writable, executable, nosuid, nodev tmpfs with byte and inode limits")
	}
	const cg = "sys/fs/cgroup/"
	values := make(map[string]string)
	for _, name := range []string{
		"proc/self/status", "proc/self/cgroup", "proc/self/mountinfo", cg + "cgroup.procs",
		cg + "cpu.max", cg + "memory.max", cg + "memory.swap.max", cg + "pids.max",
	} {
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return fmt.Errorf("worker: %w", err)
		}
		values[name] = strings.TrimSpace(string(b))
	}
	if err := privileges(values["proc/self/status"]); err != nil {
		return err
	}
	for line := range strings.SplitSeq(values["proc/self/mountinfo"], "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || strings.HasPrefix(fields[4], "/tmp/") {
			return errors.New("worker needs a single mount covering all of /tmp")
		}
	}
	// Reading another group's finite limits would say nothing about our
	// descendants. Require our own private namespace root and membership.
	if values["proc/self/cgroup"] != "0::/" ||
		!slices.Contains(strings.Fields(values[cg+"cgroup.procs"]), strconv.Itoa(os.Getpid())) {
		return errors.New("worker needs its own cgroup at the namespace root")
	}
	if values[cg+"memory.swap.max"] != "0" {
		return errors.New("worker requires memory.swap.max = 0")
	}
	for _, name := range []string{"cpu.max", "memory.max", "pids.max"} {
		fields := strings.Fields(values[cg+name])
		count := 1
		if name == "cpu.max" {
			count = 2
		}
		if len(fields) != count {
			return fmt.Errorf("worker: invalid %s", name)
		}
		for _, raw := range fields {
			limit, err := strconv.ParseUint(raw, 10, 63)
			if err != nil || limit == 0 {
				return fmt.Errorf("worker requires a finite positive %s", name)
			}
			if name == "memory.max" && tmp.Blocks > limit/uint64(tmp.Bsize) {
				return errors.New("worker /tmp exceeds memory.max")
			}
		}
	}
	return nil
}

func privileges(status string) error {
	fields := make(map[string]string)
	for line := range strings.SplitSeq(status, "\n") {
		name, value, _ := strings.Cut(line, ":")
		fields[name] = strings.TrimSpace(value)
	}
	for _, name := range []string{"Uid", "Gid"} {
		ids := strings.Fields(fields[name])
		if len(ids) != 4 || slices.Contains(ids, "0") {
			return errors.New("worker needs a non-root user and group")
		}
	}
	if slices.Contains(strings.Fields(fields["Groups"]), "0") || fields["NoNewPrivs"] != "1" {
		return errors.New("worker requires no-new-privileges and no root group")
	}
	// Docker uses the bounding set to admit pidfd_getfd in the outer
	// seccomp filter. With no_new_privs, an empty permitted set stays empty.
	for _, name := range []string{"CapEff", "CapPrm", "CapInh", "CapAmb", "CapBnd"} {
		caps, err := strconv.ParseUint(fields[name], 16, 64)
		if err != nil || (caps != 0 && !(name == "CapBnd" && caps == 1<<unix.CAP_SYS_PTRACE)) {
			return fmt.Errorf("worker: unsafe or missing %s", name)
		}
	}
	return nil
}
