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

	seccompRetAllow = 0x7fff0000
	seccompRetErrno = 0x00050000

	// Offsets into struct seccomp_data. An argument's low half, on the
	// little-endian targets this filter is written for.
	sdNR   = 0
	sdArch = 4
	sdArg0 = 16
	sdArg1 = 24
	sdArg2 = 32
	sdArg3 = 40

	// The x32 ABI shares AUDIT_ARCH_X86_64 but sets this bit in the syscall
	// number, so its numbering is a different table entirely. Refusing it
	// keeps a body from reaching an allowed syscall under a number this
	// filter compares against the wrong table.
	x32Bit = 0x40000000
)

// The classic-BPF opcodes used here.
const (
	bpfLdAbsW = 0x20 // BPF_LD | BPF_W | BPF_ABS
	bpfJeqK   = 0x15 // BPF_JMP | BPF_JEQ | BPF_K
	bpfJgeK   = 0x35 // BPF_JMP | BPF_JGE | BPF_K
	bpfJsetK  = 0x45 // BPF_JMP | BPF_JSET | BPF_K
	bpfAndK   = 0x54 // BPF_ALU | BPF_AND | BPF_K
	bpfRetK   = 0x06 // BPF_RET | BPF_K
)

// sockTypeMask is the kernel's SOCK_TYPE_MASK: socket(2)'s type argument
// carries SOCK_NONBLOCK and SOCK_CLOEXEC above it.
const sockTypeMask = 0xf

type sockFilter struct {
	Code uint16
	JT   uint8
	JF   uint8
	K    uint32
}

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
	if p.IsolatedScript {
		script := buildScriptFilter()
		if err := installFilter(&sockFprog{Len: uint16(len(script)), Fil: &script[0]}, 0); err != nil {
			return fmt.Errorf("isolated script filter: %w", err)
		}
	}
	if p.Network || p.Outside || len(p.EgressOnly) > 0 {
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
	return p.Require || p.IsolatedScript || len(p.EgressOnly) > 0 || p.Network || p.Outside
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
	default:
		return "a network body needs its socket filter"
	}
}

// buildScriptFilter stacks over the normal filter, which already refuses
// foreign syscall tables. Only one-shot scripts need these extra limits.
func buildScriptFilter() []sockFilter {
	deny := []int{
		// No network, including local daemons and Unix socket pairs.
		sysSocket, unix.SYS_CONNECT, unix.SYS_SOCKETPAIR,
		// Descendants stay in the process group the worker kills on return.
		unix.SYS_SETSID, unix.SYS_SETPGID,
		// No signaling or changing the scheduling of sibling processes.
		unix.SYS_KILL, unix.SYS_TKILL, unix.SYS_TGKILL, unix.SYS_RT_SIGQUEUEINFO, unix.SYS_RT_TGSIGQUEUEINFO,
		unix.SYS_SCHED_SETAFFINITY, unix.SYS_SCHED_SETPARAM, unix.SYS_SCHED_SETSCHEDULER,
		unix.SYS_SCHED_SETATTR, unix.SYS_SETPRIORITY, unix.SYS_IOPRIO_SET,
		// Landlock does not mediate metadata changes. Scripts share a uid
		// with the worker, including its other scratch directories.
		unix.SYS_FCHMOD, unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2,
		unix.SYS_FCHOWN, unix.SYS_FCHOWNAT, unix.SYS_UTIMENSAT,
		unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_FSETXATTR, unix.SYS_SETXATTRAT,
		unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR, unix.SYS_FREMOVEXATTR, unix.SYS_REMOVEXATTRAT,
	}
	deny = append(deny, archScriptDenied()...)
	refuse := sockFilter{Code: bpfRetK, K: retErrno(unix.EPERM)}
	prog := []sockFilter{{Code: bpfLdAbsW, K: sdNR}}
	for _, nr := range deny {
		prog = append(prog, sockFilter{Code: bpfJeqK, JF: 1, K: uint32(nr)}, refuse)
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
	const (
		socketAt = 8
		inetAt   = 12
		streamAt = 16
		flags3At = 19
		flags2At = 21
		allowAt  = 23
		refuseAt = 24
	)
	confined := len(p.EgressOnly) > 0
	datagram, unixSocket := refuseAt, allowAt
	if p.Network && !p.Outside && !confined {
		datagram = allowAt
	}
	if confined {
		unixSocket = refuseAt
	}
	// to is always past from, and the program is short enough that no
	// offset nears BPF's 255.
	jump := func(from, to int) uint8 { return uint8(to - from - 1) }
	return []sockFilter{
		0: {Code: bpfLdAbsW, K: sdArch},
		1: {Code: bpfJeqK, K: auditArch, JF: jump(1, allowAt)},
		2: {Code: bpfLdAbsW, K: sdNR},
		3: {Code: bpfJeqK, K: uint32(sysSocket), JT: jump(3, socketAt)},
		4: {Code: bpfJeqK, K: uint32(sysSendto), JT: jump(4, flags3At)},
		5: {Code: bpfJeqK, K: uint32(sysSendmmsg), JT: jump(5, flags3At)},
		6: {Code: bpfJeqK, K: uint32(sysSendmsg), JT: jump(6, flags2At)},
		7: {Code: bpfRetK, K: seccompRetAllow},
		// socket(domain, type, protocol): all three are integers the kernel
		// truncates to int, so the low halves are the whole values.
		socketAt:     {Code: bpfLdAbsW, K: sdArg0},
		socketAt + 1: {Code: bpfJeqK, K: unix.AF_INET, JT: jump(socketAt+1, inetAt)},
		socketAt + 2: {Code: bpfJeqK, K: unix.AF_INET6, JT: jump(socketAt+2, inetAt)},
		socketAt + 3: {Code: bpfJeqK, K: unix.AF_UNIX, JT: jump(socketAt+3, unixSocket), JF: jump(socketAt+3, allowAt)},
		inetAt:       {Code: bpfLdAbsW, K: sdArg1},
		inetAt + 1:   {Code: bpfAndK, K: sockTypeMask},
		inetAt + 2:   {Code: bpfJeqK, K: unix.SOCK_STREAM, JT: jump(inetAt+2, streamAt)},
		inetAt + 3:   {Code: bpfJeqK, K: unix.SOCK_DGRAM, JT: jump(inetAt+3, datagram), JF: jump(inetAt+3, refuseAt)},
		// A stream's protocol is 0 or IPPROTO_TCP, either of which the kernel
		// makes TCP.
		streamAt:     {Code: bpfLdAbsW, K: sdArg2},
		streamAt + 1: {Code: bpfJeqK, K: 0, JT: jump(streamAt+1, allowAt)},
		streamAt + 2: {Code: bpfJeqK, K: unix.IPPROTO_TCP, JT: jump(streamAt+2, allowAt), JF: jump(streamAt+2, refuseAt)},
		// sendto(2) and sendmmsg(2) carry their flags in arg3, sendmsg(2) in
		// arg2. MSG_FASTOPEN sits in the low half.
		flags3At:     {Code: bpfLdAbsW, K: sdArg3},
		flags3At + 1: {Code: bpfJsetK, K: unix.MSG_FASTOPEN, JT: jump(flags3At+1, refuseAt), JF: jump(flags3At+1, allowAt)},
		flags2At:     {Code: bpfLdAbsW, K: sdArg2},
		flags2At + 1: {Code: bpfJsetK, K: unix.MSG_FASTOPEN, JT: jump(flags2At+1, refuseAt), JF: jump(flags2At+1, allowAt)},
		allowAt:      {Code: bpfRetK, K: seccompRetAllow},
		refuseAt:     {Code: bpfRetK, K: retErrno(unix.EACCES)},
	}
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

// errno returns the SECCOMP_RET_ERRNO action carrying one errno.
func retErrno(e unix.Errno) uint32 { return seccompRetErrno | (uint32(e) & 0x0000ffff) }

// buildFilter assembles the program. parent is the substrate, read by the
// stub before the filter installs: every body process descends from the stub,
// so the values are right for a body's own children too.
//
// Layout, so the relative jumps below are readable: a prologue that pins the
// architecture, one compare per denied syscall, one compare per syscall with
// an argument rule, the setsockopt compare, the socket-domain block, one
// argument block per rule, the SO_LINGER block, then the three terminal
// returns. Every compare jumps FORWARD, so no offset ever exceeds the number of
// remaining instructions, which stays far below BPF's 255-offset and
// 4096-instruction ceilings.
func buildFilter(p Policy, parent substrateProc) ([]sockFilter, error) {
	if auditArch == 0 {
		return nil, fmt.Errorf("seccomp: no audit arch for this platform")
	}
	deny := deniedSyscalls()
	signals := signalRules(parent)

	// The socket domains a body may open AT ALL. An allowlist, not a deny-list:
	// refusing AF_INET and AF_INET6 while letting everything else through would
	// leave AF_PACKET, and the container's default capability set carries
	// CAP_NET_RAW, so a body could send and receive raw Ethernet frames and the
	// network capability would bound nothing. AF_UNIX is always allowed here (it
	// addresses nothing off the machine, and buildInternetFilter refuses it
	// under a confined egress); the internet families only when the
	// manifest declared egress, and AF_NETLINK with them because glibc's
	// resolver enumerates interfaces through it.
	allowedDomains := []uint32{unix.AF_UNIX}
	if p.Network {
		allowedDomains = append(allowedDomains, unix.AF_INET, unix.AF_INET6, unix.AF_NETLINK)
	}
	// jeq socket, ld arg0, one compare per allowed domain, then the refusal.
	socketBlock := 3 + len(allowedDomains)
	// Per rule: load the argument, one compare per refused value, then allow.
	signalBlocks := 0
	for _, s := range signals {
		signalBlocks += 2 + len(s.targets)
	}
	// Absolute indices of the blocks and the terminals.
	const (
		prologue    = 5
		lingerBlock = 5 // ld level, jeq, ld optname, jeq, the refusal
	)
	dispatchAt := prologue + len(deny)
	setsockoptAt := dispatchAt + len(signals)
	socketAt := setsockoptAt + 1
	blocksAt := socketAt + socketBlock
	lingerAt := blocksAt + signalBlocks
	allowAt := lingerAt + lingerBlock
	epermAt := allowAt + 1
	enosysAt := allowAt + 2
	lastAt := enosysAt

	// jumpTo is the forward offset from the instruction at `from` to `to`.
	jumpTo := func(from, to int) (uint8, error) {
		d := to - from - 1
		if d < 0 || d > 255 {
			return 0, fmt.Errorf("seccomp: jump offset %d out of range", d)
		}
		return uint8(d), nil
	}

	prog := make([]sockFilter, 0, lastAt+1)
	// 0: load the architecture.
	prog = append(prog, sockFilter{Code: bpfLdAbsW, K: sdArch})
	// 1: a foreign architecture skips to the ENOSYS terminal: this filter's
	// syscall numbers mean nothing there.
	jt, err := jumpTo(1, enosysAt)
	if err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: 0, JF: jt, K: auditArch})
	// 2: load the syscall number.
	prog = append(prog, sockFilter{Code: bpfLdAbsW, K: sdNR})
	// 3: the x32 numbering space, same audit arch, different table.
	if jt, err = jumpTo(3, enosysAt); err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJgeK, JT: jt, JF: 0, K: x32Bit})
	// 4: reload the number: the jge above left A holding it, but keeping the
	// prologue a fixed five instructions is worth one redundant load.
	prog = append(prog, sockFilter{Code: bpfLdAbsW, K: sdNR})

	for i, d := range deny {
		at := prologue + i
		target := epermAt
		if d.enosys {
			target = enosysAt
		}
		if jt, err = jumpTo(at, target); err != nil {
			return nil, err
		}
		prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(d.nr)})
	}

	// A still holds the syscall number: none of the compares above touch it.
	// A syscall with an argument rule jumps to its own block, past the socket
	// block; the block's first instruction reloads A.
	block := blocksAt
	for i, s := range signals {
		if jt, err = jumpTo(dispatchAt+i, block); err != nil {
			return nil, err
		}
		prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(s.nr)})
		block += 2 + len(s.targets)
	}
	if jt, err = jumpTo(setsockoptAt, lingerAt); err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(sysSetsockopt)})

	base := socketAt
	jf, err := jumpTo(base, allowAt)
	if err != nil {
		return nil, err
	}
	// Not socket(2): allow, and let the terminals handle the rest.
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: 0, JF: jf, K: uint32(sysSocket)})
	// The domain is arg0, an INTEGER copied into seccomp_data by the kernel,
	// not a pointer, so there is nothing for user space to change behind the
	// filter's back. Comparing the low half is exactly right: the kernel
	// truncates the argument to int, so the low half IS the domain.
	prog = append(prog, sockFilter{Code: bpfLdAbsW, K: sdArg0})
	for i, af := range allowedDomains {
		at := base + 2 + i
		if jt, err = jumpTo(at, allowAt); err != nil {
			return nil, err
		}
		prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: af})
	}
	// Every other domain lands here, AF_PACKET among them.
	prog = append(prog, sockFilter{Code: bpfRetK, K: retErrno(unix.EAFNOSUPPORT)})

	// Every argument compared here is a pid, a process group or a thread id,
	// an integer the kernel truncates to a pid_t, so the low half is the whole
	// value, and a body cannot dodge a compare by setting the high half.
	for _, s := range signals {
		prog = append(prog, sockFilter{Code: bpfLdAbsW, K: s.arg})
		for _, target := range s.targets {
			if jt, err = jumpTo(len(prog), epermAt); err != nil {
				return nil, err
			}
			prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: target})
		}
		prog = append(prog, sockFilter{Code: bpfRetK, K: seccompRetAllow})
	}

	// setsockopt(fd, SOL_SOCKET, SO_LINGER) is refused on every socket, in
	// every body. The connect gate duplicates a body's socket to inspect or
	// disconnect it, and a body that closes its own descriptor meanwhile makes
	// the gate's duplicate the last one; with a linger time set, the gate's
	// close then waits on a peer the body chose, and Close and the kill behind
	// it wait on the gate. A body without network is refused too, because it
	// can set the option on a network body's socket handed to it over a unix
	// socket. level and optname are integers the kernel truncates to int, so
	// the low halves are the whole values; both constants are this
	// architecture's own (mips spells them differently).
	notSocketLevel, err := jumpTo(lingerAt+1, allowAt)
	if err != nil {
		return nil, err
	}
	notLinger, err := jumpTo(lingerAt+3, allowAt)
	if err != nil {
		return nil, err
	}
	prog = append(prog,
		sockFilter{Code: bpfLdAbsW, K: sdArg1},
		sockFilter{Code: bpfJeqK, JT: 0, JF: notSocketLevel, K: unix.SOL_SOCKET},
		sockFilter{Code: bpfLdAbsW, K: sdArg2},
		sockFilter{Code: bpfJeqK, JT: 0, JF: notLinger, K: unix.SO_LINGER},
		sockFilter{Code: bpfRetK, K: retErrno(unix.EACCES)},
	)

	prog = append(prog,
		sockFilter{Code: bpfRetK, K: seccompRetAllow},
		sockFilter{Code: bpfRetK, K: retErrno(unix.EPERM)},
		sockFilter{Code: bpfRetK, K: retErrno(unix.ENOSYS)},
	)
	if len(prog) != lastAt+1 {
		return nil, fmt.Errorf("seccomp: assembled %d instructions, expected %d", len(prog), lastAt+1)
	}
	return prog, nil
}

// substrateProc is what the stub learns about the substrate before the filter
// installs, and what the filter then refuses a body to signal.
type substrateProc struct {
	// pid is the substrate's pid, 0 when the stub could not tell.
	pid int
	// pgid is the substrate's process group, which need not be its pid: a
	// substrate started from a shell is in the shell's job, 0 when unknown.
	pgid int
	// shared is whether the body starts in that group. The runner gives a
	// body a group of its own, and a provision step it runs to completion
	// (`uv sync`, whose build backends are third-party code) starts in the
	// substrate's.
	shared bool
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

// argRule is one syscall, the argument it reads, and the values of that
// argument the filter refuses.
type argRule struct {
	nr      int
	arg     uint32
	targets []uint32
}

// signalRules are what a body may not signal, given the substrate. A body
// shares a uid and a pid namespace with the substrate, so without these it can
// stop it: SIGTERM is its graceful shutdown and an unhandled SIGHUP ends it.
//
// Refused: the substrate itself, its process group, pid 1 (the substrate in
// its image, or the init that forwards signals to it), -1, which is every
// process this uid may signal, every body included, and moving into the
// substrate's group with setpgid(2), from where kill(0) would reach it. 0, the
// caller's own group, is refused only when that group is the substrate's.
// fcntl(F_SETSIG) is refused on every file: a body can still make the
// substrate a file's owner, and the kernel then signals it on I/O without a
// signal syscall, but only with SIGIO and SIGURG, which the Go runtime
// ignores, rather than a signal of the body's choosing.
// Allowed: the body's own group, the body itself and its threads (musl's
// raise(3) is tkill on its own tid, so tkill is refused by target, never
// outright), and its children. That is also the limit of the layer: another
// body's pid, or one of the substrate's thread ids, is a value no constant
// here can tell from a child's. The thread ids are the substrate's pid plus a
// small offset, and kill(2) on any of them signals the whole substrate, so
// below SignalScopeABI a body can still stop it. Landlock's signal scope
// closes both where the kernel has it.
//
// tgkill and rt_tgsigqueueinfo take the thread group first, and refuse any
// value below 1 themselves; tkill takes a thread id, which is never negative.
func signalRules(s substrateProc) []argRule {
	const everyone = ^uint32(0) // -1
	process := []uint32{everyone, 1}
	thread := []uint32{1}
	if s.pid > 0 {
		process = append(process, uint32(int32(s.pid)), uint32(-int32(s.pid)))
		thread = append(thread, uint32(int32(s.pid)))
	}
	rules := []argRule{
		{nr: unix.SYS_KILL, arg: sdArg0, targets: process},
		{nr: unix.SYS_RT_SIGQUEUEINFO, arg: sdArg0, targets: process},
		{nr: unix.SYS_TGKILL, arg: sdArg0, targets: thread},
		{nr: unix.SYS_RT_TGSIGQUEUEINFO, arg: sdArg0, targets: thread},
		{nr: unix.SYS_TKILL, arg: sdArg0, targets: thread},
		{nr: unix.SYS_FCNTL, arg: sdArg1, targets: []uint32{unix.F_SETSIG}},
	}
	if s.pgid <= 0 {
		return rules
	}
	group := uint32(-int32(s.pgid))
	rules[0].targets = append(rules[0].targets, group)
	rules[1].targets = append(rules[1].targets, group)
	if s.shared {
		rules[0].targets = append(rules[0].targets, 0)
	}
	return append(rules, argRule{nr: unix.SYS_SETPGID, arg: sdArg1, targets: []uint32{uint32(int32(s.pgid))}})
}

// denial is one refused syscall and the errno it answers with.
type denial struct {
	nr     int
	enosys bool
}

// deniedSyscalls is the deny-list: syscall classes a function body has no
// legitimate use for, each one either an escape primitive or a way to reach
// another process.
//
// Numbers come from golang.org/x/sys/unix, which defines them per GOARCH, so
// this list is correct on both image targets without a table of its own. The
// few that exist on only one architecture live in the arch files beside it.
func deniedSyscalls() []denial {
	d := []denial{
		// Reach into another process: the same-uid siblings and the
		// substrate itself are all in this process's pid namespace.
		{nr: unix.SYS_PTRACE},
		{nr: unix.SYS_PROCESS_VM_READV},
		{nr: unix.SYS_PROCESS_VM_WRITEV},
		{nr: unix.SYS_KCMP},
		{nr: unix.SYS_PIDFD_OPEN},
		{nr: unix.SYS_PIDFD_GETFD},
		{nr: unix.SYS_PROCESS_MADVISE},
		// A pidfd names its process by descriptor, so no argument rule can
		// tell the substrate's from a child's. Refused outright, because a
		// body without Landlock's filesystem layer opens /proc/<ppid> and
		// signals the substrate through it. The cost is a body's own
		// children: one started with pidfd_spawn(3) or clone(CLONE_PIDFD) is
		// signaled by its pid instead.
		{nr: unix.SYS_PIDFD_SEND_SIGNAL},
		// Rearrange the filesystem out from under Landlock. The classic mount
		// syscalls and the new mount API both, because the new one is a
		// complete alternative path to the same thing.
		{nr: unix.SYS_MOUNT},
		{nr: unix.SYS_UMOUNT2},
		{nr: unix.SYS_PIVOT_ROOT},
		{nr: unix.SYS_MOUNT_SETATTR},
		{nr: unix.SYS_FSOPEN},
		{nr: unix.SYS_FSCONFIG},
		{nr: unix.SYS_FSMOUNT},
		{nr: unix.SYS_MOVE_MOUNT},
		{nr: unix.SYS_OPEN_TREE},
		// Name a file by handle rather than by path: Landlock is path-based,
		// so a handle is precisely the way around it.
		{nr: unix.SYS_OPEN_BY_HANDLE_AT},
		{nr: unix.SYS_NAME_TO_HANDLE_AT},
		// io_uring performs opens, connects and sends from a RING, not from
		// syscalls, so nothing in this filter: least of all the socket gate,
		// can see them. It has to go entirely or the network capability is
		// decorative.
		{nr: unix.SYS_IO_URING_SETUP},
		{nr: unix.SYS_IO_URING_ENTER},
		{nr: unix.SYS_IO_URING_REGISTER},
		// Load code into the kernel, or read everyone's.
		{nr: unix.SYS_BPF},
		{nr: unix.SYS_PERF_EVENT_OPEN},
		{nr: unix.SYS_INIT_MODULE},
		{nr: unix.SYS_FINIT_MODULE},
		{nr: unix.SYS_DELETE_MODULE},
		{nr: unix.SYS_KEXEC_LOAD},
		{nr: unix.SYS_KEXEC_FILE_LOAD},
		// Namespaces. Denied not because they would succeed: a container's
		// own profile already refuses them, but because a body that could
		// enter one would leave this filter's assumptions behind.
		{nr: unix.SYS_SETNS},
		{nr: unix.SYS_UNSHARE},
		// clone3 hides its flags behind a pointer, so "clone without namespace
		// flags" cannot be expressed for it. ENOSYS, so glibc falls back to
		// clone(2) rather than failing to start a thread.
		{nr: sysClone3, enosys: true},
		// The kernel's key store, where another subsystem's secrets live.
		{nr: unix.SYS_ADD_KEY},
		{nr: unix.SYS_KEYCTL},
		{nr: unix.SYS_REQUEST_KEY},
		// Host-wide state.
		{nr: unix.SYS_SWAPON},
		{nr: unix.SYS_SWAPOFF},
		{nr: unix.SYS_REBOOT},
		{nr: unix.SYS_SETTIMEOFDAY},
		{nr: unix.SYS_CLOCK_SETTIME},
		{nr: unix.SYS_ACCT},
		{nr: unix.SYS_QUOTACTL},
		{nr: unix.SYS_SYSLOG},
		// Handling a page fault in user space is a classic way to widen a
		// TOCTOU window against anything that reads user memory.
		{nr: unix.SYS_USERFAULTFD},
		// Change the execution domain, and with it the syscall table this
		// filter was written against.
		{nr: unix.SYS_PERSONALITY},
	}
	return append(d, archDenied()...)
}
