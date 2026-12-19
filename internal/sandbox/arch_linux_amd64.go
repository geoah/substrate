//go:build linux && amd64

package sandbox

import "golang.org/x/sys/unix"

// AUDIT_ARCH_X86_64. The filter pins this so a syscall arriving under any
// other ABI's numbering never matches a rule written for this one.
const auditArch = 0xc000003e

const (
	sysSocket     = unix.SYS_SOCKET
	sysBind       = unix.SYS_BIND
	sysListen     = unix.SYS_LISTEN
	sysAccept     = unix.SYS_ACCEPT
	sysAccept4    = unix.SYS_ACCEPT4
	sysSendto     = unix.SYS_SENDTO
	sysSendmsg    = unix.SYS_SENDMSG
	sysSendmmsg   = unix.SYS_SENDMMSG
	sysSetsockopt = unix.SYS_SETSOCKOPT
	sysSemop      = unix.SYS_SEMOP
	sysSemtimedop = unix.SYS_SEMTIMEDOP
)

var hostSeccompArch = amd64SeccompArch

// Compile-time verification that seccomp_bpf.go's shared ABI and amd64 syscall
// numbers match golang.org/x/sys/unix.
const (
	_ = uint(linuxEPERM-uint32(unix.EPERM)) + uint(uint32(unix.EPERM)-linuxEPERM)
	_ = uint(linuxEACCES-uint32(unix.EACCES)) + uint(uint32(unix.EACCES)-linuxEACCES)
	_ = uint(linuxENOSYS-uint32(unix.ENOSYS)) + uint(uint32(unix.ENOSYS)-linuxENOSYS)
	_ = uint(linuxEAFNOSUPPORT-uint32(unix.EAFNOSUPPORT)) + uint(uint32(unix.EAFNOSUPPORT)-linuxEAFNOSUPPORT)
	_ = uint(linuxAFUnix-unix.AF_UNIX) + uint(unix.AF_UNIX-linuxAFUnix)
	_ = uint(linuxAFInet-unix.AF_INET) + uint(unix.AF_INET-linuxAFInet)
	_ = uint(linuxAFInet6-unix.AF_INET6) + uint(unix.AF_INET6-linuxAFInet6)
	_ = uint(linuxAFNetlink-unix.AF_NETLINK) + uint(unix.AF_NETLINK-linuxAFNetlink)
	_ = uint(linuxSockStream-unix.SOCK_STREAM) + uint(unix.SOCK_STREAM-linuxSockStream)
	_ = uint(linuxSockDgram-unix.SOCK_DGRAM) + uint(unix.SOCK_DGRAM-linuxSockDgram)
	_ = uint(linuxIPProtoTCP-unix.IPPROTO_TCP) + uint(unix.IPPROTO_TCP-linuxIPProtoTCP)
	_ = uint(linuxSOLSocket-unix.SOL_SOCKET) + uint(unix.SOL_SOCKET-linuxSOLSocket)
	_ = uint(linuxSOLinger-unix.SO_LINGER) + uint(unix.SO_LINGER-linuxSOLinger)
	_ = uint(linuxFSetsig-unix.F_SETSIG) + uint(unix.F_SETSIG-linuxFSetsig)
	_ = uint(linuxMsgFastOpen-unix.MSG_FASTOPEN) + uint(unix.MSG_FASTOPEN-linuxMsgFastOpen)
	_ = uint(linuxCloneNamespaceFlags-(unix.CLONE_NEWNS|unix.CLONE_NEWCGROUP|unix.CLONE_NEWUTS|unix.CLONE_NEWIPC|unix.CLONE_NEWUSER|unix.CLONE_NEWPID|unix.CLONE_NEWNET)) +
		uint((unix.CLONE_NEWNS|unix.CLONE_NEWCGROUP|unix.CLONE_NEWUTS|unix.CLONE_NEWIPC|unix.CLONE_NEWUSER|unix.CLONE_NEWPID|unix.CLONE_NEWNET)-linuxCloneNamespaceFlags)
	_ = uint(173-unix.SYS_IOPERM) + uint(unix.SYS_IOPERM-173)
	_ = uint(172-unix.SYS_IOPL) + uint(unix.SYS_IOPL-172)
	_ = uint(154-unix.SYS_MODIFY_LDT) + uint(unix.SYS_MODIFY_LDT-154)
)

// amd64 also has the pre-*at filesystem metadata syscalls.
func archScriptDenied() []int {
	return []int{unix.SYS_CHMOD, unix.SYS_CHOWN, unix.SYS_LCHOWN, unix.SYS_UTIME, unix.SYS_UTIMES, unix.SYS_FUTIMESAT}
}
