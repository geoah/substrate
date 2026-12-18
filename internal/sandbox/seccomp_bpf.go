package sandbox

import "fmt"

const (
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

	// sockTypeMask is the kernel's SOCK_TYPE_MASK: socket(2)'s type argument
	// carries SOCK_NONBLOCK and SOCK_CLOEXEC above it.
	sockTypeMask = 0xf

	// clone3 is 435 on every architecture: the syscall numbers from 424
	// onwards were deliberately aligned across all of them, but
	// golang.org/x/sys does not export it, so it is named here rather than
	// left as a bare number in the deny-list.
	sysClone3 = 435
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

// Shared Linux ABI constants (identical on amd64 and arm64).
const (
	linuxEPERM        = 1
	linuxEACCES       = 13
	linuxENOSYS       = 38
	linuxEAFNOSUPPORT = 97

	linuxAFUnix    = 1
	linuxAFInet    = 2
	linuxAFInet6   = 10
	linuxAFNetlink = 16

	linuxSockStream = 1
	linuxSockDgram  = 2
	linuxIPProtoTCP = 6

	linuxSOLSocket   = 1
	linuxSOLinger    = 13
	linuxFSetsig     = 10
	linuxMsgFastOpen = 0x20000000

	// Namespace flags on clone(2): CLONE_NEWNS (0x00020000) | CLONE_NEWCGROUP
	// (0x02000000) | CLONE_NEWUTS (0x04000000) | CLONE_NEWIPC (0x08000000) |
	// CLONE_NEWUSER (0x10000000) | CLONE_NEWPID (0x20000000) | CLONE_NEWNET
	// (0x40000000).
	linuxCloneNamespaceFlags = 0x7e020000
)

type sockFilter struct {
	Code uint16
	JT   uint8
	JF   uint8
	K    uint32
}

// seccompData mirrors struct seccomp_data.
type seccompData struct {
	NR                 int32
	Arch               uint32
	InstructionPointer uint64
	Args               [6]uint64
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

// argRule is one syscall, the argument it reads, and the values of that
// argument the filter refuses.
type argRule struct {
	nr      int
	arg     uint32
	targets []uint32
}

// denial is one refused syscall and the errno it answers with.
type denial struct {
	nr     int
	enosys bool
}

type seccompArch struct {
	name      string
	auditArch uint32

	sysSocket         int
	sysBind           int
	sysListen         int
	sysAccept         int
	sysAccept4        int
	sysSendto         int
	sysSendmsg        int
	sysSendmmsg       int
	sysSetsockopt     int
	sysClone          int
	sysPrlimit64      int
	sysKill           int
	sysTkill          int
	sysTgkill         int
	sysRtSigqueueinfo int
	sysRtTgsigqueue   int
	sysFcntl          int
	sysSetpgid        int

	baseDenied     []denial
	metadataDenied []int
}

var amd64SeccompArch = seccompArch{
	name:      "amd64",
	auditArch: 0xc000003e,

	sysSocket:         41,
	sysBind:           49,
	sysListen:         50,
	sysAccept:         43,
	sysAccept4:        288,
	sysSendto:         44,
	sysSendmsg:        46,
	sysSendmmsg:       307,
	sysSetsockopt:     54,
	sysClone:          56,
	sysPrlimit64:      302,
	sysKill:           62,
	sysTkill:          200,
	sysTgkill:         234,
	sysRtSigqueueinfo: 129,
	sysRtTgsigqueue:   297,
	sysFcntl:          72,
	sysSetpgid:        109,

	baseDenied: []denial{
		{nr: 101}, // ptrace
		{nr: 310}, // process_vm_readv
		{nr: 311}, // process_vm_writev
		{nr: 312}, // kcmp
		{nr: 434}, // pidfd_open
		{nr: 438}, // pidfd_getfd
		{nr: 440}, // process_madvise
		{nr: 424}, // pidfd_send_signal
		{nr: 165}, // mount
		{nr: 166}, // umount2
		{nr: 155}, // pivot_root
		{nr: 442}, // mount_setattr
		{nr: 430}, // fsopen
		{nr: 431}, // fsconfig
		{nr: 432}, // fsmount
		{nr: 429}, // move_mount
		{nr: 428}, // open_tree
		{nr: 304}, // open_by_handle_at
		{nr: 303}, // name_to_handle_at
		{nr: 425}, // io_uring_setup
		{nr: 426}, // io_uring_enter
		{nr: 427}, // io_uring_register
		{nr: 321}, // bpf
		{nr: 298}, // perf_event_open
		{nr: 175}, // init_module
		{nr: 313}, // finit_module
		{nr: 176}, // delete_module
		{nr: 246}, // kexec_load
		{nr: 320}, // kexec_file_load
		{nr: 308}, // setns
		{nr: 272}, // unshare
		{nr: sysClone3, enosys: true},
		{nr: 248}, // add_key
		{nr: 250}, // keyctl
		{nr: 249}, // request_key
		{nr: 167}, // swapon
		{nr: 168}, // swapoff
		{nr: 169}, // reboot
		{nr: 164}, // settimeofday
		{nr: 227}, // clock_settime
		{nr: 163}, // acct
		{nr: 179}, // quotactl
		{nr: 103}, // syslog
		{nr: 323}, // userfaultfd
		{nr: 135}, // personality
		{nr: 173}, // ioperm
		{nr: 172}, // iopl
		{nr: 154}, // modify_ldt
	},
	metadataDenied: []int{
		91,  // fchmod
		268, // fchmodat
		452, // fchmodat2
		93,  // fchown
		260, // fchownat
		280, // utimensat
		188, // setxattr
		189, // lsetxattr
		190, // fsetxattr
		463, // setxattrat
		197, // removexattr
		198, // lremovexattr
		199, // fremovexattr
		466, // removexattrat
		90,  // chmod
		92,  // chown
		94,  // lchown
		132, // utime
		235, // utimes
		261, // futimesat
	},
}

var arm64SeccompArch = seccompArch{
	name:      "arm64",
	auditArch: 0xc00000b7,

	sysSocket:         198,
	sysBind:           200,
	sysListen:         201,
	sysAccept:         202,
	sysAccept4:        242,
	sysSendto:         206,
	sysSendmsg:        211,
	sysSendmmsg:       269,
	sysSetsockopt:     208,
	sysClone:          220,
	sysPrlimit64:      261,
	sysKill:           129,
	sysTkill:          130,
	sysTgkill:         131,
	sysRtSigqueueinfo: 138,
	sysRtTgsigqueue:   240,
	sysFcntl:          25,
	sysSetpgid:        154,

	baseDenied: []denial{
		{nr: 117}, // ptrace
		{nr: 270}, // process_vm_readv
		{nr: 271}, // process_vm_writev
		{nr: 272}, // kcmp
		{nr: 434}, // pidfd_open
		{nr: 438}, // pidfd_getfd
		{nr: 440}, // process_madvise
		{nr: 424}, // pidfd_send_signal
		{nr: 40},  // mount
		{nr: 39},  // umount2
		{nr: 41},  // pivot_root
		{nr: 442}, // mount_setattr
		{nr: 430}, // fsopen
		{nr: 431}, // fsconfig
		{nr: 432}, // fsmount
		{nr: 429}, // move_mount
		{nr: 428}, // open_tree
		{nr: 265}, // open_by_handle_at
		{nr: 264}, // name_to_handle_at
		{nr: 425}, // io_uring_setup
		{nr: 426}, // io_uring_enter
		{nr: 427}, // io_uring_register
		{nr: 280}, // bpf
		{nr: 241}, // perf_event_open
		{nr: 105}, // init_module
		{nr: 273}, // finit_module
		{nr: 106}, // delete_module
		{nr: 104}, // kexec_load
		{nr: 294}, // kexec_file_load
		{nr: 268}, // setns
		{nr: 97},  // unshare
		{nr: sysClone3, enosys: true},
		{nr: 217}, // add_key
		{nr: 219}, // keyctl
		{nr: 218}, // request_key
		{nr: 224}, // swapon
		{nr: 225}, // swapoff
		{nr: 142}, // reboot
		{nr: 170}, // settimeofday
		{nr: 112}, // clock_settime
		{nr: 89},  // acct
		{nr: 60},  // quotactl
		{nr: 116}, // syslog
		{nr: 282}, // userfaultfd
		{nr: 92},  // personality
	},
	metadataDenied: []int{
		52,  // fchmod
		53,  // fchmodat
		452, // fchmodat2
		55,  // fchown
		54,  // fchownat
		88,  // utimensat
		5,   // setxattr
		6,   // lsetxattr
		7,   // fsetxattr
		463, // setxattrat
		14,  // removexattr
		15,  // lremovexattr
		16,  // fremovexattr
		466, // removexattrat
	},
}

func retErrnoCode(code uint32) uint32 {
	return seccompRetErrno | (code & 0x0000ffff)
}

// deniedSyscallsForArch returns the unconditional syscall denials for a policy
// on the given architecture. Provision steps keep file-metadata syscalls so uv
// can unpack wheels into its cache; function bodies deny them. Server socket
// listening/accepting is denied for all bodies and provision steps, and bind
// is kept only for direct first-party network bodies whose libc DNS resolver
// binds an ephemeral UDP port.
func deniedSyscallsForArch(a seccompArch, p Policy) []denial {
	d := append([]denial(nil), a.baseDenied...)
	if !p.Provision {
		for _, nr := range a.metadataDenied {
			d = append(d, denial{nr: nr})
		}
	}
	d = append(d,
		denial{nr: a.sysListen},
		denial{nr: a.sysAccept},
		denial{nr: a.sysAccept4},
	)
	if !p.Network || p.useHostProxy() {
		d = append(d, denial{nr: a.sysBind})
	}
	return d
}

// signalRulesForArch returns what a body may not signal, given the substrate.
func signalRulesForArch(a seccompArch, s substrateProc) []argRule {
	const everyone = ^uint32(0) // -1
	process := []uint32{everyone, 1}
	thread := []uint32{1}
	if s.pid > 0 {
		process = append(process, uint32(int32(s.pid)), uint32(-int32(s.pid)))
		thread = append(thread, uint32(int32(s.pid)))
	}
	rules := []argRule{
		{nr: a.sysKill, arg: sdArg0, targets: process},
		{nr: a.sysRtSigqueueinfo, arg: sdArg0, targets: process},
		{nr: a.sysTgkill, arg: sdArg0, targets: thread},
		{nr: a.sysRtTgsigqueue, arg: sdArg0, targets: thread},
		{nr: a.sysTkill, arg: sdArg0, targets: thread},
		{nr: a.sysFcntl, arg: sdArg1, targets: []uint32{linuxFSetsig}},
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
	return append(rules, argRule{nr: a.sysSetpgid, arg: sdArg1, targets: []uint32{uint32(int32(s.pgid))}})
}

// buildFilterForArch assembles the main seccomp program for a specific target
// architecture so both linux/amd64 and linux/arm64 filters can be compiled
// and verified on any host.
func buildFilterForArch(a seccompArch, p Policy, parent substrateProc) ([]sockFilter, error) {
	if a.auditArch == 0 {
		return nil, fmt.Errorf("seccomp: no audit arch for this platform")
	}
	deny := deniedSyscallsForArch(a, p)
	signals := signalRulesForArch(a, parent)

	allowedDomains := []uint32{linuxAFUnix}
	if p.Network {
		allowedDomains = append(allowedDomains, linuxAFInet, linuxAFInet6)
		// Workers connect only to a numeric proxy. Only local resolvers
		// need netlink to enumerate interfaces.
		if !p.Worker {
			allowedDomains = append(allowedDomains, linuxAFNetlink)
		}
	}
	// jeq socket, ld arg0, one compare per allowed domain, then the refusal.
	socketBlock := 3 + len(allowedDomains)
	// Per signal rule: load the argument, one compare per refused value, then allow.
	signalBlocks := 0
	for _, s := range signals {
		signalBlocks += 2 + len(s.targets)
	}
	const (
		prologue     = 5
		cloneBlock   = 3 // ld arg0, jset namespace flags -> eperm, allow
		prlimitBlock = 3 // ld arg0, jeq 0 -> allow, eperm
		lingerBlock  = 5 // ld level, jeq, ld optname, jeq, the refusal
	)
	dispatchAt := prologue + len(deny)
	cloneAt := dispatchAt + len(signals)
	prlimitAt := cloneAt + 1
	setsockoptAt := prlimitAt + 1
	socketAt := setsockoptAt + 1
	blocksAt := socketAt + socketBlock
	cloneBlockAt := blocksAt + signalBlocks
	prlimitBlockAt := cloneBlockAt + cloneBlock
	lingerAt := prlimitBlockAt + prlimitBlock
	allowAt := lingerAt + lingerBlock
	epermAt := allowAt + 1
	enosysAt := allowAt + 2
	lastAt := enosysAt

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
	// 1: a foreign architecture skips to the ENOSYS terminal.
	jt, err := jumpTo(1, enosysAt)
	if err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: 0, JF: jt, K: a.auditArch})
	// 2: load the syscall number.
	prog = append(prog, sockFilter{Code: bpfLdAbsW, K: sdNR})
	// 3: the x32 numbering space, same audit arch, different table.
	if jt, err = jumpTo(3, enosysAt); err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJgeK, JT: jt, JF: 0, K: x32Bit})
	// 4: reload the number.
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

	block := blocksAt
	for i, s := range signals {
		if jt, err = jumpTo(dispatchAt+i, block); err != nil {
			return nil, err
		}
		prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(s.nr)})
		block += 2 + len(s.targets)
	}
	if jt, err = jumpTo(cloneAt, cloneBlockAt); err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(a.sysClone)})
	if jt, err = jumpTo(prlimitAt, prlimitBlockAt); err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(a.sysPrlimit64)})
	if jt, err = jumpTo(setsockoptAt, lingerAt); err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: uint32(a.sysSetsockopt)})

	base := socketAt
	jf, err := jumpTo(base, allowAt)
	if err != nil {
		return nil, err
	}
	prog = append(prog, sockFilter{Code: bpfJeqK, JT: 0, JF: jf, K: uint32(a.sysSocket)})
	prog = append(prog, sockFilter{Code: bpfLdAbsW, K: sdArg0})
	for i, af := range allowedDomains {
		at := base + 2 + i
		if jt, err = jumpTo(at, allowAt); err != nil {
			return nil, err
		}
		prog = append(prog, sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: af})
	}
	prog = append(prog, sockFilter{Code: bpfRetK, K: retErrnoCode(linuxEAFNOSUPPORT)})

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

	// clone(flags, ...): refuse any namespace-creation flag bit in arg0.
	if jt, err = jumpTo(cloneBlockAt+1, epermAt); err != nil {
		return nil, err
	}
	prog = append(prog,
		sockFilter{Code: bpfLdAbsW, K: sdArg0},
		sockFilter{Code: bpfJsetK, JT: jt, JF: 0, K: linuxCloneNamespaceFlags},
		sockFilter{Code: bpfRetK, K: seccompRetAllow},
	)

	// prlimit64(pid, ...): only pid 0 (calling process) is permitted.
	if jt, err = jumpTo(prlimitBlockAt+1, allowAt); err != nil {
		return nil, err
	}
	prog = append(prog,
		sockFilter{Code: bpfLdAbsW, K: sdArg0},
		sockFilter{Code: bpfJeqK, JT: jt, JF: 0, K: 0},
		sockFilter{Code: bpfRetK, K: retErrnoCode(linuxEPERM)},
	)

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
		sockFilter{Code: bpfJeqK, JT: 0, JF: notSocketLevel, K: linuxSOLSocket},
		sockFilter{Code: bpfLdAbsW, K: sdArg2},
		sockFilter{Code: bpfJeqK, JT: 0, JF: notLinger, K: linuxSOLinger},
		sockFilter{Code: bpfRetK, K: retErrnoCode(linuxEACCES)},
	)

	prog = append(prog,
		sockFilter{Code: bpfRetK, K: seccompRetAllow},
		sockFilter{Code: bpfRetK, K: retErrnoCode(linuxEPERM)},
		sockFilter{Code: bpfRetK, K: retErrnoCode(linuxENOSYS)},
	)
	if len(prog) != lastAt+1 {
		return nil, fmt.Errorf("seccomp: assembled %d instructions, expected %d", len(prog), lastAt+1)
	}
	return prog, nil
}

// buildInternetFilterForArch builds the stacked internet socket filter for the
// given target architecture.
func buildInternetFilterForArch(a seccompArch, p Policy) []sockFilter {
	const (
		socketAt = 8
		inetAt   = 12
		streamAt = 16
		flags3At = 19
		flags2At = 21
		allowAt  = 23
		refuseAt = 24
	)
	confined := p.Worker || len(p.EgressOnly) > 0
	datagram, unixSocket := refuseAt, allowAt
	if p.Network && !p.useHostProxy() && !confined {
		datagram = allowAt
	}
	if confined {
		unixSocket = refuseAt
	}
	jump := func(from, to int) uint8 { return uint8(to - from - 1) }
	return []sockFilter{
		0:            {Code: bpfLdAbsW, K: sdArch},
		1:            {Code: bpfJeqK, K: a.auditArch, JF: jump(1, allowAt)},
		2:            {Code: bpfLdAbsW, K: sdNR},
		3:            {Code: bpfJeqK, K: uint32(a.sysSocket), JT: jump(3, socketAt)},
		4:            {Code: bpfJeqK, K: uint32(a.sysSendto), JT: jump(4, flags3At)},
		5:            {Code: bpfJeqK, K: uint32(a.sysSendmmsg), JT: jump(5, flags3At)},
		6:            {Code: bpfJeqK, K: uint32(a.sysSendmsg), JT: jump(6, flags2At)},
		7:            {Code: bpfRetK, K: seccompRetAllow},
		socketAt:     {Code: bpfLdAbsW, K: sdArg0},
		socketAt + 1: {Code: bpfJeqK, K: linuxAFInet, JT: jump(socketAt+1, inetAt)},
		socketAt + 2: {Code: bpfJeqK, K: linuxAFInet6, JT: jump(socketAt+2, inetAt)},
		socketAt + 3: {Code: bpfJeqK, K: linuxAFUnix, JT: jump(socketAt+3, unixSocket), JF: jump(socketAt+3, allowAt)},
		inetAt:       {Code: bpfLdAbsW, K: sdArg1},
		inetAt + 1:   {Code: bpfAndK, K: sockTypeMask},
		inetAt + 2:   {Code: bpfJeqK, K: linuxSockStream, JT: jump(inetAt+2, streamAt)},
		inetAt + 3:   {Code: bpfJeqK, K: linuxSockDgram, JT: jump(inetAt+3, datagram), JF: jump(inetAt+3, refuseAt)},
		streamAt:     {Code: bpfLdAbsW, K: sdArg2},
		streamAt + 1: {Code: bpfJeqK, K: 0, JT: jump(streamAt+1, allowAt)},
		streamAt + 2: {Code: bpfJeqK, K: linuxIPProtoTCP, JT: jump(streamAt+2, allowAt), JF: jump(streamAt+2, refuseAt)},
		flags3At:     {Code: bpfLdAbsW, K: sdArg3},
		flags3At + 1: {Code: bpfJsetK, K: linuxMsgFastOpen, JT: jump(flags3At+1, refuseAt), JF: jump(flags3At+1, allowAt)},
		flags2At:     {Code: bpfLdAbsW, K: sdArg2},
		flags2At + 1: {Code: bpfJsetK, K: linuxMsgFastOpen, JT: jump(flags2At+1, refuseAt), JF: jump(flags2At+1, allowAt)},
		allowAt:      {Code: bpfRetK, K: seccompRetAllow},
		refuseAt:     {Code: bpfRetK, K: retErrnoCode(linuxEACCES)},
	}
}
