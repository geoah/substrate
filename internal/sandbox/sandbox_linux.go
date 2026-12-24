//go:build linux

package sandbox

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"

	"golang.org/x/sys/unix"
)

// stubArgv is the sentinel that turns this binary into the confinement stub.
// It is deliberately not a cobra subcommand: the stub has to exist in EVERY
// binary that starts runner children, and `go test ./internal/runner` builds a
// test binary that is not substrated. An init() in this package is carried by
// whatever links it, which is exactly the set that needs it.
const stubArgv = "__substrate_sandbox"

func init() {
	// argv: [self, stubArgv, policy, target, args...]
	if len(os.Args) >= 4 && os.Args[1] == stubArgv {
		stubMain(os.Args[2], os.Args[3:])
	}
	// argv: [self, probeArgv] — the connect-gate probe's target, spawned by
	// probe() and never by anything else.
	if len(os.Args) == 2 && os.Args[1] == probeArgv {
		probeChildMain()
	}
}

// stubMain applies the policy to THIS process and exec's the real program. It
// never returns: every failure is fatal, because a stub that carried on after a
// failed restriction would silently launch an unconfined body.
//
// The thread lock is load-bearing. no_new_privs, seccomp(2) without TSYNC and
// landlock_restrict_self all act on the CALLING THREAD, and the Go runtime
// moves goroutines between OS threads at any preemption point, including
// between applying the policy and exec'ing. Locking pins all of it to one
// thread, and execve then keeps that thread as the sole survivor, so the
// policy is what the real program starts with.
func stubMain(encoded string, argv []string) {
	runtime.LockOSThread()
	// The substrate, which the syscall filter refuses to signal. It started
	// this stub, so it is the parent unless it has already exited, and then
	// there is nothing left to protect.
	parent := readSubstrate()

	var p Policy
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err == nil {
		err = json.Unmarshal(raw, &p)
	}
	if err != nil {
		dief("policy: %v", err)
	}

	// Anything the parent left open above stderr is marked close-on-exec, so
	// an inherited descriptor cannot survive into the body: a descriptor is a
	// capability neither Landlock nor seccomp can revoke once it is open.
	//
	// CLOEXEC rather than an outright close: closing the runtime's epoll
	// descriptor under a live runtime would crash before the exec that makes it
	// moot.
	markCloexec()

	if err := applyRlimits(p); err != nil {
		dief("rlimits: %v", err)
	}
	// no_new_privs before both: seccomp requires it of an unprivileged caller,
	// Landlock accepts it in place of CAP_SYS_ADMIN, and on its own it stops a
	// body escalating through any setuid binary it can still execute.
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		dief("no_new_privs: %v", err)
	}
	// Landlock first: it is the layer that closes /proc/1/environ and the
	// shared caches, and it is applied while the process can still open the
	// paths it needs to name.
	if err := applyLandlock(p); err != nil {
		dief("landlock: %v", err)
	}
	if err := applySeccomp(p, parent); err != nil {
		dief("seccomp: %v", err)
	}
	// The connect gate is installed AFTER the main filter: it is a second,
	// stacked filter, and the main filter permits the seccomp(2) and sendmsg(2)
	// calls it needs. Only when the parent set up a socket to receive the
	// listener on.
	if p.NotifyConnect && p.NotifyFD >= 3 {
		if err := installConnectGate(p.NotifyFD); err != nil {
			dief("connect gate: %v", err)
		}
	}

	target, err := exec.LookPath(argv[0])
	if err != nil {
		dief("resolve %s: %v", argv[0], err)
	}
	if p.IsolatedScript {
		err = execScript(target, argv, os.Environ())
	} else {
		err = unix.Exec(target, argv, os.Environ())
	}
	dief("exec %s: %v", target, err)
}

// scriptAddressSpace is the most virtual memory each process of a script gets.
const scriptAddressSpace = 512 << 20

// lowerAndExec is execScript's shell line: $0 names the sandbox, $1 is the
// limit in KiB and the rest is the command. The runner takes output that starts
// like dief's, with its exit code, for a failed launch. A shell's own message
// for a failed ulimit need not start with $0 (BusyBox writes "sh:"), so it is
// dropped.
const lowerAndExec = `limit=$1; shift; ulimit -v "$limit" 2>/dev/null || { echo "$0: address-space limit" >&2; exit 126; }; exec "$@"`

// execScript replaces the stub with a shell that lowers its own RLIMIT_AS and
// then execs the target.
//
// The stub cannot lower the limit itself. The Go runtime already maps more than
// a script may, so later mappings are refused, and its other threads run until
// execve ends them: one that needs memory in that window prints a fatal error
// into the script's output or kills the process. A locked goroutine that does
// not allocate does not stop them. The shell has one thread.
func execScript(target string, argv, env []string) error {
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_AS, &lim); err != nil {
		return err
	}
	// ulimit counts in KiB, sets the soft and the hard limit, and cannot raise
	// a hard limit that is already lower.
	kib := strconv.FormatUint(min(lim.Cur, scriptAddressSpace)>>10, 10)
	shell := []string{"/bin/sh", "-c", lowerAndExec, "substrate sandbox", kib, target}
	return unix.Exec(shell[0], append(shell, argv[1:]...), env)
}

// dief reports a confinement failure on stderr, where the runner's capped
// stderr ring picks it up and surfaces it on the delivery error, and exits.
func dief(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "substrate sandbox: "+format+"\n", args...)
	os.Exit(126)
}

// New probes the kernel once and returns the confiner every child goes
// through. The resolver addresses are read here, once, so the connect gate can
// let name resolution through a loopback stub without reparsing resolv.conf per
// connection.
func New(mode Mode) *Confiner {
	return &Confiner{mode: mode, report: probe(), confinerOS: confinerOS{resolvers: loadResolvers()}}
}

// confinerOS is the connect gate's state, which only the Linux confinement
// reads.
type confinerOS struct {
	// resolvers are the nameservers from /etc/resolv.conf, allowed on port 53
	// so name resolution through a loopback stub survives the connect filter.
	// Resolved once at New.
	resolvers []netip.Addr
	// pending holds the parent end of each connect-gate socket between Wrap and
	// Serve, keyed by the *exec.Cmd Wrap set it up for.
	pending sync.Map
}

// probe asks the kernel what it actually supports. Landlock answers its own
// version query; seccomp is probed for REACHABILITY rather than by installing
// a filter, because a filter cannot be uninstalled and the probe runs in the
// substrate's own process. An outer profile that denies seccomp(2), the case
// that matters, answers EPERM to the probe just as it would to the install.
//
// The connect gate is probed too, one level down and for the same reason: its
// filter installs cleanly under the stock container profile, and it is the
// syscalls the SUPERVISOR needs to ANSWER a notification that are denied, so
// every layer reads green while no network body can connect.
func probe() Report {
	r := Report{OS: runtime.GOOS}
	abi, err := landlockABI()
	if err == nil {
		r.LandlockABI = abi
	} else {
		r.LandlockErr = err.Error()
	}
	r.Seccomp, r.SeccompErr = seccompAvailable()
	r.ConnectGate, r.ConnectGateErr, r.ConnectGateErrno, r.Err = connectGateAvailable()
	return r
}

// wrap rewrites cmd to run through the stub. The policy rides argv rather than
// the environment: the child env is a default-deny allowlist the runner builds
// deliberately, and a sandbox variable added to it would be one more name a
// body reads, and one more the runner has to remember to strip.
func (c *Confiner) wrap(cmd *exec.Cmd, p Policy) error {
	if len(cmd.Args) == 0 {
		return fmt.Errorf("sandbox: command has no argv")
	}
	// Only ask for what the kernel has. In best-effort a missing layer is a
	// logged degradation; Wrap has already refused for enforce.
	//
	// The test is whether Landlock exists AT ALL, not whether it reaches
	// MinLandlockABI: an older ABI still confines reads and writes, and
	// applying it is strictly better than applying nothing. What an incomplete
	// ABI does not do is satisfy enforce, and that is Report.FS()'s job.
	if c.report.LandlockABI == 0 {
		p.ReadExec, p.ReadOnly, p.ReadWrite = nil, nil, nil
	}
	// enforce means the CHILD refuses too, not just the boot probe.
	p.Require = c.mode == ModeEnforce || p.IsolatedScript || (p.Outside && !p.UnconfinedOutside)
	// The connect gate needs a live seccomp layer to install its notify filter.
	// Without seccomp there is nothing to service, so drop it rather than set up
	// a socket the stub can never send on (which would hang Serve). Under
	// enforce, Wrap already refused a missing seccomp layer before reaching here.
	// A policy that reaches here with NotifyConnect set has a serviceable gate:
	// Wrap refuses a network policy outright when the probe says otherwise,
	// rather than dropping the filter the grant was issued under.
	if p.NotifyConnect && c.report.Seccomp {
		sp, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("sandbox: connect-gate socketpair: %w", err)
		}
		parent := os.NewFile(uintptr(sp[0]), "connect-gate")
		child := os.NewFile(uintptr(sp[1]), "connect-gate-child")
		// The child's descriptor number after os/exec dups the ExtraFiles in.
		p.NotifyFD = 3 + len(cmd.ExtraFiles)
		cmd.ExtraFiles = append(cmd.ExtraFiles, child)
		var proxy *hostProxy
		if p.useHostProxy() {
			proxy, err = newHostProxy(p.Hosts, p.EgressOnly...)
			if err != nil {
				_ = parent.Close()
				_ = child.Close()
				return err
			}
			p.ProxyAddress = proxy.listener.Addr().String()
			endpoint := "http://" + p.ProxyAddress
			cmd.Env = append(cmd.Env, "HTTP_PROXY="+endpoint, "HTTPS_PROXY="+endpoint, "http_proxy="+endpoint, "https_proxy="+endpoint, "NO_PROXY=", "no_proxy=")
		}
		c.pending.Store(cmd, &pendingGate{parent: parent, child: child, proxy: proxy, address: p.ProxyAddress, only: p.EgressOnly})
	} else {
		p.NotifyConnect = false
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)

	// /proc/self/exe rather than a resolved path: it survives a binary that
	// has been replaced or renamed under a running substrate, and it is what
	// the kernel hands back for the running image.
	self := "/proc/self/exe"
	cmd.Args = append([]string{self, stubArgv, encoded}, cmd.Args...)
	cmd.Path = self
	return nil
}

// applyRlimits sets the ceilings rlimits bound honestly. Every one is set on
// BOTH cur and max so the body cannot raise its own.
func applyRlimits(p Policy) error {
	// A core dump of a body would write the body's memory, including whatever
	// config secrets it was handed, to disk outside its work dir.
	if err := setRlimit(unix.RLIMIT_CORE, 0); err != nil {
		return err
	}
	// Short-lived shells can live under a much smaller address-space ceiling
	// than the ordinary function toolchains. These are per-process limits.
	// The worker's cgroup bounds aggregate CPU, memory and process count.
	if p.IsolatedScript {
		if err := setRlimit(unix.RLIMIT_CPU, 25); err != nil {
			return err
		}
		// execScript's shell sets RLIMIT_AS, once the Go runtime is gone.
		// The script worker runs with a dedicated unprivileged uid. This
		// backstop counts every task under that uid, even in another pod.
		if err := setRlimit(unix.RLIMIT_NPROC, 512); err != nil {
			return err
		}
	}
	if p.NoFile > 0 {
		if err := setRlimit(unix.RLIMIT_NOFILE, p.NoFile); err != nil {
			return err
		}
	}
	if p.FileSize > 0 {
		if err := setRlimit(unix.RLIMIT_FSIZE, p.FileSize); err != nil {
			return err
		}
	}
	return nil
}

func setRlimit(which int, v uint64) error {
	lim := unix.Rlimit{Cur: v, Max: v}
	// Never raise: a hard limit the environment already set lower is the
	// operator's, and lowering ours to match keeps the stub from failing on a
	// constrained host.
	var cur unix.Rlimit
	if err := unix.Getrlimit(which, &cur); err == nil {
		if cur.Max < v {
			lim = unix.Rlimit{Cur: cur.Max, Max: cur.Max}
		}
	}
	return unix.Setrlimit(which, &lim)
}

// markCloexec marks every descriptor above stderr close-on-exec.
//
// close_range(2) with CLOSE_RANGE_CLOEXEC does it in one call, but it needs
// Linux 5.11 (below the floor this package otherwise targets), so a failure
// falls back to walking the descriptor table by hand. The fallback is bounded
// by RLIMIT_NOFILE, which is what the kernel would have walked anyway, and
// capped besides: a host with a soft limit in the millions must not turn a
// process start into a million syscalls.
//
// A failure is NOT fatal, and deliberately so. os/exec passes only 0, 1 and 2,
// and the Go runtime opens everything O_CLOEXEC, so there is normally nothing
// here to find; refusing to launch would take the substrate's functions down on
// an old kernel to close a gap that is already closed by other means. This is
// the belt beside those braces.
func markCloexec() {
	if err := unix.CloseRange(3, ^uint(0), unix.CLOSE_RANGE_CLOEXEC); err == nil {
		return
	}
	const maxWalk = 4096
	limit := uint64(maxWalk)
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &lim); err == nil && lim.Cur < limit {
		limit = lim.Cur
	}
	for fd := 3; fd < int(limit); fd++ {
		// EBADF is the ordinary answer for a descriptor that is not open, which
		// is most of them.
		_, _ = unix.FcntlInt(uintptr(fd), unix.F_SETFD, unix.FD_CLOEXEC)
	}
}
