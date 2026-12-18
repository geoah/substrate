//go:build linux

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// seccomp: the syscall half, a hand-assembled classic BPF program.
//
// Hand-assembled rather than github.com/elastic/go-seccomp-bpf, which is pure
// Go, current, and does support argument conditions. It is not used because
// hardcodes EPERM as its errno, and this filter needs two others to be
// CORRECT, not merely tidy:
//
//   - clone3 must answer ENOSYS. glibc ≥2.34 calls clone3 for pthread_create
//     and falls back to clone ONLY on ENOSYS; EPERM would break every threaded
//     body on a glibc image. It must be denied at all, rather than left alone,
//     because clone3 passes its flags behind a POINTER: seccomp cannot read
//     them, so "deny clone with namespace flags" is trivially bypassed through
//     clone3 unless clone3 is gone.
//   - socket(2) must answer EAFNOSUPPORT, the error a program gets for an
//     address family the kernel lacks. A body that is denied the network should
//     see the same thing it would see on a host without IPv6, not a permission
//     error it may retry forever.
//
// SHAPE. A deny-list, not an allowlist, and this is a deliberate limit on what
// the layer claims. An allowlist over CPython and uv would be
// a standing breakage risk for third-party bodies: every wheel with a new
// syscall is an outage, and it would not be the boundary anyway: Landlock is.
// This filter removes the classes with no legitimate use in a function body and
// enforces the network capability. It is defense in depth, and the comments do
// not pretend otherwise.
const (
	seccompSetModeFilter   = 1
	seccompGetActionAvail  = 2
	seccompFilterFlagTSync = 1
)

// sockFprog is struct sock_fprog. The pad matches the 64-bit ABI's alignment
// of the pointer that follows the length.
type sockFprog struct {
	Len uint16
	_   [6]byte
	Fil *sockFilter
}

// seccompAvailable reports whether an unprivileged filter can be installed,
// probed WITHOUT attaching one, because a filter cannot be removed, and the
// reason when it cannot. EPERM here means an outer profile denies seccomp(2)
// entirely; EINVAL means the kernel predates SECCOMP_GET_ACTION_AVAIL (4.14)
// but still has filters, so it counts as available.
//
// An architecture this package has no syscall table for counts as UNAVAILABLE
// however willing the kernel is: a filter is written against one numbering, and
// a wrong one does not fail loudly, it denies and permits the wrong calls. The
// report has to say so, or SUBSTRATE_SANDBOX=enforce would pass its check at
// boot and every body would then fail to launch.
func seccompAvailable() (bool, string) {
	if auditArch == 0 {
		return false, noSyscallTable(runtime.GOARCH)
	}
	action := uint32(seccompRetErrno)
	_, _, errno := unix.Syscall(unix.SYS_SECCOMP, seccompGetActionAvail, 0,
		uintptr(unsafe.Pointer(&action)))
	switch {
	case errno == 0:
		return true, ""
	case errors.Is(errno, unix.EINVAL):
		return true, ""
	default:
		return false, seccompUnavailable(errno)
	}
}

// noSyscallTable is the reason for a build whose architecture has no syscall
// table here (arch_linux_other.go). The fix is a build, not a kernel: the
// kernel may well offer seccomp, and the filter still cannot be written.
func noSyscallTable(arch string) string {
	return "no syscall table for " + arch + " in this build: run the linux/amd64 or linux/arm64 build"
}

// seccompUnavailable is the reason, and the fix, for an errno from the
// availability probe. ENOSYS is a kernel built without seccomp; EPERM and
// EACCES are an outer seccomp filter refusing the call: a container's profile
// (the Docker and containerd defaults permit it) or a unit's SystemCallFilter=.
func seccompUnavailable(errno unix.Errno) string {
	switch {
	case errors.Is(errno, unix.ENOSYS):
		return fmt.Sprintf("seccomp(2): %v: build the kernel with CONFIG_SECCOMP_FILTER=y", errno)
	case errors.Is(errno, unix.EPERM), errors.Is(errno, unix.EACCES):
		return fmt.Sprintf("seccomp(2): %v: allow seccomp(2) in the seccomp profile this process runs under", errno)
	default:
		return fmt.Sprintf("seccomp(2): %v", errno)
	}
}

// applySeccomp installs the filter for one policy. TSYNC is requested so every
// thread of this process carries it; the stub is single-threaded by the time it
// gets here, but a kernel that cannot honor TSYNC tells us so rather than
// leaving a thread uncovered. parent is the substrate, which the filter
// refuses to signal.
func applySeccomp(p Policy, parent substrateProc) error {
	if auditArch == 0 {
		// No syscall table for this architecture. Reported as a degradation at
		// boot (seccompAvailable says so), so carrying on here is the
		// best-effort contract rather than a silent gap, and refusing would
		// take down every delivery on a platform the operator was told about.
		// A policy whose promise this filter keeps refuses (filterRequired).
		if filterRequired(p) {
			return fmt.Errorf("no syscall table for this architecture")
		}
		return nil
	}
	prog, err := buildFilter(p, parent)
	if err != nil {
		return err
	}
	fprog := sockFprog{Len: uint16(len(prog)), Fil: &prog[0]}
	err = installFilter(&fprog, seccompFilterFlagTSync)
	if errors.Is(err, unix.EINVAL) {
		// TSYNC is a request, not a requirement: a kernel that has filters but
		// not the flag (or refuses to sync because a sibling thread carries a
		// different filter) still applies one to the calling thread, which is
		// the thread the stub locked and is about to exec from, so the filter
		// still reaches the body.
		err = installFilter(&fprog, 0)
	}
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM) {
		// The boot probe cannot see this coming: an outer policy may allow
		// SECCOMP_GET_ACTION_AVAIL and still refuse SECCOMP_SET_MODE_FILTER.
		// Under enforce that has to stop the body, and under a confined egress,
		// whose promise is this filter's socket rule; otherwise it is the
		// degradation the operator was warned about at boot.
		if filterRequired(p) {
			return fmt.Errorf("set filter: %w (%s)", err, filterRequiredWhy(p))
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("set filter: %w", err)
	}
	// Stacked over the main filter, which permits seccomp(2), so a kernel
	// that took the one takes this one too: a failure here is not the
	// degradation above, and the body does not start without it.
	if p.IsolatedScript || p.Worker {
		extra := buildWorkerFilter(p)
		if err := installFilter(&sockFprog{Len: uint16(len(extra)), Fil: &extra[0]}, 0); err != nil {
			return fmt.Errorf("worker syscall filter: %w", err)
		}
	}
	if p.Network || p.Outside || p.ProxyOnly || len(p.EgressOnly) > 0 {
		internet := buildInternetFilter(p)
		if err := installFilter(&sockFprog{Len: uint16(len(internet)), Fil: &internet[0]}, 0); err != nil {
			return fmt.Errorf("internet socket filter: %w", err)
		}
	}
	return nil
}

// filterRequired reports whether a policy may not run when the main filter
// cannot be installed. Enforce mode says so outright. A confined egress, a
// network grant and outside code each rest on the socket rules the internet
// filter stacks over the main one, and that filter is installed only after the
// main one: a body run without it would open SCTP, raw or TCP Fast Open
// sockets the connect gate never sees, and set SO_LINGER, which is the
// unfiltered network decision 0035 refuses in every mode but off. A body that
// asks for none of them keeps the best-effort degradation the boot line
// reported.
func filterRequired(p Policy) bool {
	return p.Require || p.IsolatedScript || len(p.EgressOnly) > 0 || p.Network || p.Outside || p.ProxyOnly
}

// filterRequiredWhy names the reason filterRequired gave, for the refusal.
func filterRequiredWhy(p Policy) string {
	switch {
	case p.IsolatedScript:
		return "isolated scripts require the syscall filter"
	case p.Require:
		return "SUBSTRATE_SANDBOX=enforce"
	case len(p.EgressOnly) > 0:
		return "egress is confined"
	case p.Outside:
		return "outside code needs its socket filter"
	case p.ProxyOnly:
		return "a host-proxied child needs its socket filter"
	default:
		return "a network body needs its socket filter"
	}
}

// buildWorkerFilter stacks over the normal filter, which already refuses
// foreign syscall tables. A worker can have several active installations.
func buildWorkerFilter(p Policy) []sockFilter {
	deny := []int{
		// Descendants stay in the process group the worker kills on return.
		unix.SYS_SETSID, unix.SYS_SETPGID,
		// No accepting inbound connections or changing sibling scheduling.
		unix.SYS_LISTEN,
		unix.SYS_SCHED_SETAFFINITY, unix.SYS_SCHED_SETPARAM, unix.SYS_SCHED_SETSCHEDULER,
		unix.SYS_SCHED_SETATTR, unix.SYS_SETPRIORITY, unix.SYS_IOPRIO_SET,
	}
	if p.IsolatedScript {
		deny = append(deny, sysSocket, unix.SYS_CONNECT, unix.SYS_SOCKETPAIR,
			unix.SYS_KILL, unix.SYS_TKILL, unix.SYS_TGKILL, unix.SYS_RT_SIGQUEUEINFO, unix.SYS_RT_TGSIGQUEUEINFO)
	} else if !p.Network {
		// No connect gate runs for an offline body.
		deny = append(deny, unix.SYS_CONNECT)
	}
	if p.Worker {
		// The worker's IPC namespace outlives an invocation. An offline
		// body and a later networked one must not exchange data through
		// shared memory, queues, semaphores or named sockets.
		deny = append(deny,
			unix.SYS_BIND,
			unix.SYS_SHMGET, unix.SYS_SHMAT, unix.SYS_SHMDT, unix.SYS_SHMCTL,
			unix.SYS_MSGGET, unix.SYS_MSGSND, unix.SYS_MSGRCV, unix.SYS_MSGCTL,
			unix.SYS_SEMGET, sysSemop, sysSemtimedop, unix.SYS_SEMCTL,
			unix.SYS_MQ_OPEN, unix.SYS_MQ_UNLINK, unix.SYS_MQ_TIMEDSEND, unix.SYS_MQ_TIMEDRECEIVE,
			unix.SYS_MQ_NOTIFY, unix.SYS_MQ_GETSETATTR,
		)
	}
	if p.IsolatedScript || !p.Provision {
		// Landlock does not mediate metadata changes. Bodies share a uid
		// with the worker, including its other scratch directories.
		deny = append(deny,
			unix.SYS_FCHMOD, unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2,
			unix.SYS_FCHOWN, unix.SYS_FCHOWNAT, unix.SYS_UTIMENSAT,
			unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_FSETXATTR, unix.SYS_SETXATTRAT,
			unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR, unix.SYS_FREMOVEXATTR, unix.SYS_REMOVEXATTRAT,
		)
		deny = append(deny, archScriptDenied()...)
	}
	refuse := sockFilter{Code: bpfRetK, K: retErrno(unix.EPERM)}
	prog := []sockFilter{{Code: bpfLdAbsW, K: sdNR}}
	for _, nr := range deny {
		prog = append(prog, sockFilter{Code: bpfJeqK, JF: 1, K: uint32(nr)}, refuse)
	}
	if p.Worker {
		// Keep asyncio's private stream pair. A datagram pair could
		// address another socket via sendto without calling connect.
		prog = append(prog,
			sockFilter{Code: bpfJeqK, JF: 9, K: unix.SYS_SOCKETPAIR},
			sockFilter{Code: bpfLdAbsW, K: sdArg0},
			sockFilter{Code: bpfJeqK, JF: 5, K: unix.AF_UNIX},
			sockFilter{Code: bpfLdAbsW, K: sdArg1},
			sockFilter{Code: bpfAndK, K: sockTypeMask},
			sockFilter{Code: bpfJeqK, JF: 2, K: unix.SOCK_STREAM},
			sockFilter{Code: bpfLdAbsW, K: sdArg2},
			sockFilter{Code: bpfJeqK, JT: 1, K: 0},
			refuse,
			sockFilter{Code: bpfRetK, K: seccompRetAllow},
		)
	}
	// prlimit64 works for the calling process (pid 0) only. Otherwise a
	// script could lower the worker's limits.
	return append(prog,
		sockFilter{Code: bpfJeqK, JF: 3, K: unix.SYS_PRLIMIT64},
		sockFilter{Code: bpfLdAbsW, K: sdArg0},
		sockFilter{Code: bpfJeqK, JT: 1, K: 0},
		refuse,
		sockFilter{Code: bpfRetK, K: seccompRetAllow},
	)
}

// buildInternetFilter is the socket filter a policy stacks over the main one
// when it grants network, runs outside code or confines egress
// (Policy.EgressOnly). The connect gate sees connect(2) alone, so an internet
// socket the child can open must be one that reaches a new peer only through
// connect(2), or, for a network body, a datagram socket, whose sendto(2) to an
// unchecked address is the documented residual. socket(2) gives an internet
// domain a TCP stream, and a network body a datagram socket too, and refuses
// the rest with EACCES: SCTP over a stream or a sequenced-packet socket opens
// an association from sendmsg(2) or a socket option, MPTCP is not the TCP the
// gate emulates, and a raw socket writes its own headers. Outside code and a
// confined child get the TCP stream alone. TCP Fast Open connects a stream
// socket from sendto(2), sendmsg(2) or sendmmsg(2), so MSG_FASTOPEN on any of
// the three is refused too; sendmsg(2) takes its flags from the argument,
// never from the msghdr.
//
// A confined child opens no AF_UNIX socket either: a resolver or proxy daemon
// on a pathname socket would carry its traffic, and no connect gate watches a
// child granted no network. socketpair(2) is another syscall and stays:
// asyncio's self-pipe is a socketpair, and the stub sends the gate's listener
// over a descriptor its parent made, so neither needs socket(2).
//
// Every other domain and syscall falls through to the main filter's verdict,
// which refuses a foreign architecture and the x32 numbering.
func buildInternetFilter(p Policy) []sockFilter {
	return buildInternetFilterForArch(hostSeccompArch, p)
}

// installFilter attaches one assembled program.
//
// The RETURN VALUE matters as much as the errno. With TSYNC, a thread that
// cannot be synchronized is reported as a POSITIVE return carrying that
// thread's id, with errno zero: checking only the errno would read a partial
// installation as a success and let the body run with a thread outside the
// filter. Nothing but 0 is success.
func installFilter(fprog *sockFprog, flags uintptr) error {
	ret, _, errno := unix.Syscall(unix.SYS_SECCOMP, seccompSetModeFilter,
		flags, uintptr(unsafe.Pointer(fprog)))
	if errno != 0 {
		return errno
	}
	if ret != 0 {
		return fmt.Errorf("thread %d could not be synchronized onto the filter", ret)
	}
	return nil
}

// retErrno returns the SECCOMP_RET_ERRNO action carrying one errno.
func retErrno(e unix.Errno) uint32 { return retErrnoCode(uint32(e)) }

func buildFilter(p Policy, parent substrateProc) ([]sockFilter, error) {
	return buildFilterForArch(hostSeccompArch, p, parent)
}

// readSubstrate reads the stub's parent, the substrate that started it.
func readSubstrate() substrateProc {
	s := substrateProc{pid: os.Getppid()}
	// getpgid(0) is the caller's own group, so a parent outside this pid
	// namespace (reported as 0) must not be asked about.
	if s.pid <= 0 {
		return substrateProc{}
	}
	if pgid, err := unix.Getpgid(s.pid); err == nil {
		s.pgid = pgid
		s.shared = unix.Getpgrp() == pgid
	}
	return s
}
