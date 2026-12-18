//go:build linux && !amd64 && !arm64

package sandbox

// The image ships linux/amd64 and linux/arm64, and a seccomp filter is written
// against ONE architecture's syscall numbering: getting that wrong does not
// fail loudly, it silently refuses or permits the wrong calls. So any other
// Linux architecture gets no syscall filter at all rather than a guess: zero
// here makes buildFilter refuse, seccompAvailable reports the layer
// unavailable and names the architecture in the boot line, and Landlock
// (which is numbering-independent) still applies.
const auditArch = 0

const (
	sysSocket     = 0
	sysBind       = 0
	sysListen     = 0
	sysAccept     = 0
	sysAccept4    = 0
	sysSendto     = 0
	sysSendmsg    = 0
	sysSendmmsg   = 0
	sysSetsockopt = 0
	sysSemop      = 0
	sysSemtimedop = 0
)

var hostSeccompArch seccompArch

func archScriptDenied() []int { return nil }
