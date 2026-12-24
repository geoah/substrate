package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func accountName() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}

// userShell is the login shell in the user's account.
func userShell(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	shell := ""
	if runtime.GOOS == "darwin" {
		out, _ := exec.CommandContext(ctx, "/usr/bin/dscl", ".", "-read", "/Users/"+accountName(), "UserShell").Output() //nolint:gosec // G204: fixed binary and this account's name.
		_, shell, _ = strings.Cut(strings.TrimSpace(string(out)), ": ")
	} else {
		out, err := exec.CommandContext(ctx, "getent", "passwd", strconv.Itoa(os.Getuid())).Output() //nolint:gosec // G204: fixed binary and a number.
		if err != nil {
			out, _ = os.ReadFile("/etc/passwd")
		}
		for line := range strings.Lines(string(out)) {
			if f := strings.Split(strings.TrimSpace(line), ":"); len(f) == 7 && f[2] == strconv.Itoa(os.Getuid()) {
				shell = f[6]
			}
		}
	}
	if info, err := os.Stat(shell); !filepath.IsAbs(shell) || err != nil || info.IsDir() {
		return "/bin/sh"
	}
	return shell
}

// roomProcesses lists the processes of this user that carry a room's mark or
// belong to one of these sessions. macOS hides the environment of its own
// programs, so there a process without a terminal also counts if it works in
// the checkout.
func roomProcesses(ctx context.Context, name, checkout string, sessions []int) []int {
	mark := roomVariable + "=" + name
	var found []int
	add := func(pid int, marked bool) {
		if pid == os.Getpid() || pid <= 1 {
			return
		}
		if !marked && len(sessions) > 0 {
			sid, err := unix.Getsid(pid)
			marked = err == nil && slices.Contains(sessions, sid)
		}
		if marked {
			found = append(found, pid)
		}
	}
	if runtime.GOOS == "linux" {
		entries, _ := os.ReadDir("/proc")
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			stat, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
			if err != nil || zombie(stat) {
				continue
			}
			env, _ := os.ReadFile("/proc/" + entry.Name() + "/environ")
			add(pid, slices.ContainsFunc(bytes.Split(env, []byte{0}), func(pair []byte) bool { return string(pair) == mark }))
		}
		return found
	}
	inside := map[int]bool{}
	if resolved, err := filepath.EvalSymlinks(checkout); err == nil {
		out, _ := exec.CommandContext(ctx, "/usr/sbin/lsof", "-w", "-a", "-u", strconv.Itoa(os.Getuid()), "-d", "cwd", "-Fpn").Output() //nolint:gosec // G204: fixed binary and a number.
		pid := 0
		for line := range strings.Lines(string(out)) {
			line = strings.TrimSuffix(line, "\n")
			if number, ok := strings.CutPrefix(line, "p"); ok {
				pid, _ = strconv.Atoi(number)
			} else if dir, ok := strings.CutPrefix(line, "n"); ok && (dir == resolved || strings.HasPrefix(dir, resolved+"/")) {
				inside[pid] = true
			}
		}
	}
	out, _ := exec.CommandContext(ctx, "/bin/ps", "-axEww", "-o", "pid=,stat=,tty=,command=").Output()
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 4 || strings.HasPrefix(f[1], "Z") {
			continue
		}
		if pid, err := strconv.Atoi(f[0]); err == nil {
			add(pid, slices.Contains(f[4:], mark) || inside[pid] && f[2] == "??")
		}
	}
	return found
}

// zombie reads the state from /proc/<pid>/stat, after the program's name in
// brackets. Such a process has ended and waits for its parent to notice.
func zombie(stat []byte) bool {
	_, rest, _ := bytes.Cut(stat[max(bytes.LastIndexByte(stat, ')'), 0):], []byte(") "))
	return bytes.HasPrefix(rest, []byte("Z"))
}

// A packageManager installs what have does not find.
type packageManager struct {
	program       string
	have, install []string
	refresh       []string
	unprivileged  bool // it refuses to run as root
}

var packageManagers = []packageManager{
	{
		program: "apt-get", have: []string{"dpkg", "-s"}, refresh: []string{"apt-get", "update", "-q"},
		install: []string{"apt-get", "install", "-y", "-q", "-o", "DPkg::Lock::Timeout=300"},
	},
	{program: "dnf", have: []string{"rpm", "-q", "--whatprovides"}, install: []string{"dnf", "install", "-y", "-q"}},
	{program: "yum", have: []string{"rpm", "-q", "--whatprovides"}, install: []string{"yum", "install", "-y", "-q"}},
	{program: "zypper", have: []string{"rpm", "-q", "--whatprovides"}, install: []string{"zypper", "--non-interactive", "install"}},
	{program: "pacman", have: []string{"pacman", "-Qi"}, install: []string{"pacman", "-S", "--noconfirm", "--needed"}, refresh: []string{"pacman", "-Sy"}},
	{program: "apk", have: []string{"apk", "info", "-e"}, install: []string{"apk", "add"}, refresh: []string{"apk", "update"}},
	{program: "brew", have: []string{"brew", "list", "--versions"}, install: []string{"brew", "install", "-q"}, unprivileged: true},
}

// install brings system packages to the machine, if its user may do that
// without a password. If not, the error says what to run.
func (h *hostRooms) install(ctx context.Context, name string, packages []string) error {
	limit := h.config.Prepare.limit()
	run := func(argv ...string) (int, string, error) {
		var said excerpt
		err := h.exec(ctx, name, roomCommand{
			env: []string{"LC_ALL=C"}, limit: limit, stdout: &said, stderr: &said,
			argv: append([]string{"/bin/sh", "-c", `exec "$@" < /dev/null`, "sandbox"}, argv...),
		})
		if ctx.Err() != nil {
			return 0, "", context.Cause(ctx)
		}
		var exit interface{ ExitCode() int }
		if err != nil && !errors.As(err, &exit) {
			return 0, "", errSandbox
		}
		if err != nil {
			return exit.ExitCode(), said.last(4 << 10), nil
		}
		return 0, said.last(4 << 10), nil
	}
	for _, m := range packageManagers {
		if code, _, err := run("/bin/sh", "-c", `command -v "$1"`, "sandbox", m.program); err != nil {
			return err
		} else if code != 0 {
			continue
		}
		var missing []string
		for _, p := range packages {
			plain, _, _ := strings.Cut(p, "=")
			code, _, err := run(append(slices.Clone(m.have), plain)...)
			if err != nil {
				return err
			}
			if code != 0 {
				missing = append(missing, p)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		install := append(slices.Clone(m.install), missing...)
		root, byHand := []string(nil), strings.Join(install, " ")
		if !m.unprivileged && os.Geteuid() != 0 {
			root, byHand = []string{"sudo", "-n"}, "sudo "+byHand
		}
		if m.refresh != nil {
			// Old lists may do. If not, the installation says so.
			if _, _, err := run(slices.Concat(root, m.refresh)...); err != nil {
				return err
			}
		}
		code, said, err := run(slices.Concat(root, install)...)
		switch {
		case err != nil:
			return err
		case code == 0:
			return nil
		case root != nil && (code == 127 || strings.HasPrefix(said, "sudo:") || strings.Contains(said, "\nsudo:")):
			return fmt.Errorf("this user may not install packages without a password, and these are missing: %s. Run this on the machine and prepare again: %s", strings.Join(missing, ", "), byHand)
		}
		return fmt.Errorf("the packages could not be installed. `%s` ended with exit code %d: %s", byHand, code, said)
	}
	return fmt.Errorf("this machine has no package manager that Substrate knows. Install these by hand and take them off the list: %s", strings.Join(packages, ", "))
}
