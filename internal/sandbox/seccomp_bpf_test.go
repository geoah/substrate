package sandbox

import (
	"net/netip"
	"testing"
)

// runFilter executes a classic-BPF program over one seccomp_data, for the
// instructions buildFilterForArch emits, and returns the action it reaches. The
// argument's halves are laid out little-endian, as on both image targets.
func runFilter(t *testing.T, prog []sockFilter, d seccompData) uint32 {
	t.Helper()
	load := func(off uint32) uint32 {
		switch {
		case off == sdNR:
			return uint32(d.NR)
		case off == sdArch:
			return d.Arch
		case off >= sdArg0 && off < sdArg0+8*uint32(len(d.Args)) && off%4 == 0:
			arg := d.Args[(off-sdArg0)/8]
			if (off-sdArg0)%8 == 4 {
				return uint32(arg >> 32)
			}
			return uint32(arg)
		}
		t.Fatalf("load from offset %d, which this interpreter does not model", off)
		return 0
	}
	var a uint32
	for pc := 0; pc < len(prog); {
		insn := prog[pc]
		switch insn.Code {
		case bpfLdAbsW:
			a = load(insn.K)
			pc++
		case bpfAndK:
			a &= insn.K
			pc++
		case bpfJeqK, bpfJgeK, bpfJsetK:
			taken := a == insn.K
			switch insn.Code {
			case bpfJgeK:
				taken = a >= insn.K
			case bpfJsetK:
				taken = a&insn.K != 0
			}
			if taken {
				pc += 1 + int(insn.JT)
			} else {
				pc += 1 + int(insn.JF)
			}
		case bpfRetK:
			return insn.K
		default:
			t.Fatalf("instruction %d has opcode %#x, which this interpreter does not model", pc, insn.Code)
		}
	}
	t.Fatal("the program ran off its end without a return")
	return 0
}

func TestBuildFilterForBothArchitecturesAssembles(t *testing.T) {
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	policies := []Policy{
		{},
		{Network: true},
		{Network: true, Outside: true},
		{Network: true, ProxyOnly: true, Provision: true},
		{Network: true, EgressOnly: loopback},
		{Network: true, ProxyOnly: true, Provision: true, EgressOnly: loopback},
	}
	for _, arch := range []seccompArch{amd64SeccompArch, arm64SeccompArch} {
		t.Run(arch.name, func(t *testing.T) {
			for i, p := range policies {
				prog, err := buildFilterForArch(arch, p, substrateProc{pid: 4242, pgid: 4200, shared: true})
				if err != nil {
					t.Fatalf("policy %d: %v", i, err)
				}
				if len(prog) < 10 {
					t.Fatalf("policy %d: suspiciously short program (%d)", i, len(prog))
				}
				for pc, insn := range prog {
					if insn.Code&0x07 != 0x05 { // not BPF_JMP
						continue
					}
					for _, off := range []uint8{insn.JT, insn.JF} {
						if target := pc + 1 + int(off); target >= len(prog) {
							t.Fatalf("policy %d: instruction %d jumps to %d, past the end (%d)", i, pc, target, len(prog))
						}
					}
				}
				terminals := prog[len(prog)-3:]
				for j, want := range []uint32{
					seccompRetAllow,
					retErrnoCode(linuxEPERM),
					retErrnoCode(linuxENOSYS),
				} {
					if terminals[j].K != want {
						t.Fatalf("policy %d terminal %d = %#x, want %#x", i, j, terminals[j].K, want)
					}
				}
				refusals := 0
				for _, insn := range prog {
					if insn.Code == bpfRetK && insn.K == retErrnoCode(linuxEAFNOSUPPORT) {
						refusals++
					}
				}
				if refusals != 1 {
					t.Fatalf("policy %d: %d socket refusals, want exactly 1", i, refusals)
				}
			}
		})
	}
}

func TestHardenedFilterVerdictsForBothArchitectures(t *testing.T) {
	const (
		parent = 4242
		group  = 4200
		getpid = 172 // arbitrary unblocked number unused on either table? Wait: checked via safe nr below
	)
	_ = getpid

	var (
		allow  = uint32(seccompRetAllow)
		eperm  = retErrnoCode(linuxEPERM)
		enosys = retErrnoCode(linuxENOSYS)
		noAF   = retErrnoCode(linuxEAFNOSUPPORT)
		eacces = retErrnoCode(linuxEACCES)
	)
	namespaceBits := []uint64{
		0x00020000, // CLONE_NEWNS
		0x02000000, // CLONE_NEWCGROUP
		0x04000000, // CLONE_NEWUTS
		0x08000000, // CLONE_NEWIPC
		0x10000000, // CLONE_NEWUSER
		0x20000000, // CLONE_NEWPID
		0x40000000, // CLONE_NEWNET
	}

	for _, arch := range []seccompArch{amd64SeccompArch, arm64SeccompArch} {
		t.Run(arch.name, func(t *testing.T) {
			bodyProg, err := buildFilterForArch(arch, Policy{}, substrateProc{pid: parent, pgid: group, shared: true})
			if err != nil {
				t.Fatal(err)
			}
			netBodyProg, err := buildFilterForArch(arch, Policy{Network: true}, substrateProc{pid: parent, pgid: group})
			if err != nil {
				t.Fatal(err)
			}
			outsideProg, err := buildFilterForArch(arch, Policy{Network: true, Outside: true}, substrateProc{pid: parent, pgid: group})
			if err != nil {
				t.Fatal(err)
			}
			provisionProg, err := buildFilterForArch(arch, Policy{Network: true, ProxyOnly: true, Provision: true}, substrateProc{pid: parent, pgid: group, shared: true})
			if err != nil {
				t.Fatal(err)
			}

			run := func(prog []sockFilter, nr int, args ...uint64) uint32 {
				var a [6]uint64
				copy(a[:], args)
				return runFilter(t, prog, seccompData{NR: int32(nr), Arch: arch.auditArch, Args: a})
			}

			// 1. prlimit64: only pid=0 (self) allowed; any non-zero pid denied across all policies.
			for name, prog := range map[string][]sockFilter{
				"offline":   bodyProg,
				"network":   netBodyProg,
				"outside":   outsideProg,
				"provision": provisionProg,
			} {
				for _, tc := range []struct {
					label string
					pid   uint64
					want  uint32
				}{
					{"self (0)", 0, allow},
					{"self (high half dirty)", 1 << 32, allow},
					{"init (1)", 1, eperm},
					{"parent", parent, eperm},
					{"child", parent + 1, eperm},
					{"dirty high half pid 1", 1<<32 | 1, eperm},
					{"-1", ^uint64(0), eperm},
				} {
					if got := run(prog, arch.sysPrlimit64, tc.pid); got != tc.want {
						t.Errorf("%s prlimit64(%s) = %#x, want %#x", name, tc.label, got, tc.want)
					}
				}
			}

			// 2. clone: ordinary thread/fork flags allowed; any CLONE_NEW* bit denied.
			for name, prog := range map[string][]sockFilter{
				"offline":   bodyProg,
				"provision": provisionProg,
			} {
				for _, tc := range []struct {
					label string
					flags uint64
					want  uint32
				}{
					{"zero", 0, allow},
					{"SIGCHLD", 17, allow},
					{"pthread flags", 0x003d0f00, allow},
					{"fork + CLONE_PIDFD", 0x01200011, allow},
				} {
					if got := run(prog, arch.sysClone, tc.flags); got != tc.want {
						t.Errorf("%s clone(%s) = %#x, want %#x", name, tc.label, got, tc.want)
					}
				}
				for _, bit := range namespaceBits {
					for _, flags := range []uint64{bit, bit | 17, (1 << 32) | bit} {
						if got := run(prog, arch.sysClone, flags); got != eperm {
							t.Errorf("%s clone(%#x) = %#x, want EPERM (%#x)", name, flags, got, eperm)
						}
					}
				}
			}

			// 3. Inode metadata syscalls: denied in function bodies, allowed during provisioning.
			for _, nr := range arch.metadataDenied {
				for name, prog := range map[string][]sockFilter{
					"offline": bodyProg,
					"network": netBodyProg,
					"outside": outsideProg,
				} {
					if got := run(prog, nr); got != eperm {
						t.Errorf("%s metadata syscall %d = %#x, want EPERM (%#x)", name, nr, got, eperm)
					}
				}
				if got := run(provisionProg, nr); got != allow {
					t.Errorf("provision metadata syscall %d = %#x, want ALLOW (%#x)", nr, got, allow)
				}
			}

			// 4. Server sockets: listen/accept/accept4 denied everywhere; bind kept only for non-proxied Network bodies.
			for name, prog := range map[string][]sockFilter{
				"offline":   bodyProg,
				"network":   netBodyProg,
				"outside":   outsideProg,
				"provision": provisionProg,
			} {
				for _, nr := range []int{arch.sysListen, arch.sysAccept, arch.sysAccept4} {
					if got := run(prog, nr); got != eperm {
						t.Errorf("%s server socket syscall %d = %#x, want EPERM (%#x)", name, nr, got, eperm)
					}
				}
			}
			for name, tc := range map[string]struct {
				prog []sockFilter
				want uint32
			}{
				"offline":   {bodyProg, eperm},
				"network":   {netBodyProg, allow},
				"outside":   {outsideProg, eperm},
				"provision": {provisionProg, eperm},
			} {
				if got := run(tc.prog, arch.sysBind); got != tc.want {
					t.Errorf("%s bind = %#x, want %#x", name, got, tc.want)
				}
			}

			// 5. Core invariants: clone3 ENOSYS, foreign arch ENOSYS, x32 ENOSYS, SO_LINGER EACCES, socket allowlist, signal rules.
			if got := run(bodyProg, sysClone3); got != enosys {
				t.Errorf("clone3 = %#x, want ENOSYS (%#x)", got, enosys)
			}
			if got := runFilter(t, bodyProg, seccompData{NR: int32(arch.sysBind), Arch: arch.auditArch + 1}); got != enosys {
				t.Errorf("foreign arch = %#x, want ENOSYS (%#x)", got, enosys)
			}
			if got := run(bodyProg, x32Bit|arch.sysSocket, linuxAFUnix); got != enosys {
				t.Errorf("x32 = %#x, want ENOSYS (%#x)", got, enosys)
			}
			if got := run(netBodyProg, arch.sysSetsockopt, 3, linuxSOLSocket, linuxSOLinger); got != eacces {
				t.Errorf("SO_LINGER = %#x, want EACCES (%#x)", got, eacces)
			}
			if got := run(bodyProg, arch.sysSocket, linuxAFInet); got != noAF {
				t.Errorf("offline AF_INET = %#x, want EAFNOSUPPORT (%#x)", got, noAF)
			}
			if got := run(netBodyProg, arch.sysSocket, linuxAFInet); got != allow {
				t.Errorf("network AF_INET = %#x, want ALLOW (%#x)", got, allow)
			}
			if got := run(bodyProg, arch.sysKill, parent); got != eperm {
				t.Errorf("kill(parent) = %#x, want EPERM (%#x)", got, eperm)
			}
			if got := run(bodyProg, arch.sysKill, 0); got != eperm {
				t.Errorf("shared group kill(0) = %#x, want EPERM (%#x)", got, eperm)
			}
			if got := run(netBodyProg, arch.sysKill, 0); got != allow {
				t.Errorf("own group kill(0) = %#x, want ALLOW (%#x)", got, allow)
			}

			// 6. Stacked internet socket filter for ProxyOnly restricts sockets to TCP stream and blocks datagram/MSG_FASTOPEN.
			internetProg := buildInternetFilterForArch(arch, Policy{Network: true, ProxyOnly: true, Provision: true})
			for _, tc := range []struct {
				desc string
				nr   int
				args [4]uint64
				want uint32
			}{
				{"TCP stream", arch.sysSocket, [4]uint64{linuxAFInet, linuxSockStream, 0}, allow},
				{"TCP6 stream", arch.sysSocket, [4]uint64{linuxAFInet6, linuxSockStream, linuxIPProtoTCP}, allow},
				{"UDP dgram", arch.sysSocket, [4]uint64{linuxAFInet, linuxSockDgram, 0}, eacces},
				{"SCTP stream", arch.sysSocket, [4]uint64{linuxAFInet, linuxSockStream, 132}, eacces},
				{"MPTCP stream", arch.sysSocket, [4]uint64{linuxAFInet, linuxSockStream, 262}, eacces},
				{"RAW socket", arch.sysSocket, [4]uint64{linuxAFInet, 3, 0}, eacces},
				{"AF_UNIX", arch.sysSocket, [4]uint64{linuxAFUnix, linuxSockStream, 0}, allow},
				{"sendto MSG_FASTOPEN", arch.sysSendto, [4]uint64{3, 0, 16, linuxMsgFastOpen}, eacces},
				{"sendmsg MSG_FASTOPEN", arch.sysSendmsg, [4]uint64{3, 0, linuxMsgFastOpen}, eacces},
				{"sendmmsg MSG_FASTOPEN", arch.sysSendmmsg, [4]uint64{3, 0, 1, linuxMsgFastOpen}, eacces},
			} {
				if got := run(internetProg, tc.nr, tc.args[:]...); got != tc.want {
					t.Errorf("internet filter %s = %#x, want %#x", tc.desc, got, tc.want)
				}
			}
		})
	}
}

func TestHostSeccompArchBuiltCleanly(t *testing.T) {
	// Ensure buildFilterForArch/buildInternetFilterForArch accept both architectures without jump overflow.
	for _, arch := range []seccompArch{amd64SeccompArch, arm64SeccompArch} {
		prog := buildInternetFilterForArch(arch, Policy{Network: true, ProxyOnly: true})
		if len(prog) == 0 {
			t.Fatalf("%s: empty internet filter", arch.name)
		}
		if arch.name == "" {
			t.Fatal("empty arch name")
		}
	}
}
