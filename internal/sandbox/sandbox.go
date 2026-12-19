// Package sandbox confines one runner child (an arbitrary third-party
// function body) to the syscalls and paths its capability envelope entitles
// it to, using only the kernel facilities an unprivileged process can apply to
// ITSELF: Landlock for the filesystem, seccomp-bpf for the syscall surface,
// rlimits for the cheap resource ceilings.
//
// It exists because the runner's env allowlist is NOT a boundary on its own.
// Every body runs as the substrate's own uid in the substrate's own container.
// The image declares `USER 65532:65532`, so that uid is not root —
// and it does not matter, because it is pid 1's uid either way, which is what
// makes `open("/proc/1/environ")` read the substrate's environment (the
// credential key that unseals every repository's OAuth, the database URL)
// straight past the allowlist that so carefully kept them out of the child's
// own env. Dropping root narrows what a body reaches on the host; it closes
// nothing that belongs to the substrate's own process.
// Landlock is what closes that, and it is the layer this package is really
// for; the rest is defense in depth around it.
//
// WHY SELF-CONFINEMENT AND NOT A CONTAINER. Both alternatives are worse here.
// Namespaces are unavailable: Docker's default seccomp profile denies
// CLONE_NEWUSER (the clone(2) arg mask 0x7E020000 includes it) and refuses
// unshare(2) without CAP_SYS_ADMIN, and Ubuntu ≥23.10 additionally transitions
// unprivileged user namespaces into an AppArmor profile that cannot write a
// uid_map, so bubblewrap, nsjail and rootless runsc are all out inside a stock
// container. cgroup v2 is unavailable for the same class of reason:
// /sys/fs/cgroup is a read-only mount, so memory.max and pids.max cannot be
// written. Landlock and seccomp are the two things that DO work unprivileged in
// a default container, on musl, as root or not. Measured, not assumed.
//
// HOW THE POLICY IS APPLIED. There is no pre-exec hook in os/exec, and the
// three mechanisms are per-thread, so the policy cannot be applied from a
// goroutine in the parent. Instead the child is started as
//
//	/proc/self/exe <stubArgv> <policy> -- <real argv...>
//
// and the stub (an init() in THIS package, so every binary that links the
// runner carries it, test binaries included) locks its OS thread, applies the
// policy, and exec's the real program. no_new_privs, the seccomp filter and the
// Landlock domain all survive execve and are inherited by every descendant, so
// a body that spawns a helper inherits the same jail.
//
// WHAT IT DOES NOT DO. It is not a container, and the comments here say so
// rather than implying otherwise. A confined body still shares a pid namespace
// and a uid with the substrate. The syscall filter refuses a signal addressed
// to the substrate's pid, its process group, pid 1 or every process, a signal
// sent through a pidfd, a move into the substrate's group, and the choice of
// signal a file's owner gets. Landlock scopes the rest only at ABI 6 (Linux
// 6.12), which the current deployment kernels do not all reach. Below it a
// body can still stop the substrate by signaling one of its thread ids:
// kill(2) on any thread signals the whole process, and the ids are the
// substrate's pid plus a small offset. It can signal another body by its pid,
// too. No compare in a syscall filter tells those ids from a body's own
// children's, so only ABI 6 closes them. It has no memory or pid ceiling
// beyond rlimits, because cgroups are unavailable. And a body GRANTED network
// has its connect destinations filtered (connectgate_linux.go): the runner
// connects to the address it verified and injects the socket, so a
// multi-threaded body cannot race the destination past the check. Its
// internet sockets are TCP streams and datagram sockets, and none of its
// sends carries MSG_FASTOPEN (seccomp_linux.go), so connect(2) is the only
// call that opens a connection. Its unix connects are refused: the runner
// would make them, with its own credentials. No body sets SO_LINGER, so the
// runner's close of a socket it duplicated from a body never waits on the
// body's peer. That filter
// is not optional — where the deployment denies the two
// syscalls the supervisor answers notifications with, a body that declares
// network is REFUSED rather than run unfiltered, in every mode but off. One
// residual remains: a UDP body reaching a private service through
// sendto with no connect is not filtered
// (0035-a-network-body-connect-is-filtered-by-destination). That is a named
// residual risk, not an oversight.
package sandbox

import (
	"fmt"
	"io"
	"net/netip"
	"os/exec"
	"strings"
	"syscall"
)

// Mode is how hard the sandbox insists.
type Mode string

const (
	// ModeOff applies nothing. The only honest setting on a platform with no
	// Landlock and no seccomp, and the escape hatch when a kernel surprises us.
	ModeOff Mode = "off"
	// ModeBestEffort applies every layer the kernel actually supports and
	// carries on, loudly, without the rest. The default, because refusing to
	// boot on an old kernel is a worse failure than a logged degradation.
	ModeBestEffort Mode = "best-effort"
	// ModeEnforce refuses to start a body at all unless the filesystem and
	// syscall layers both applied. The setting a real deployment wants.
	ModeEnforce Mode = "enforce"
)

// ParseMode reads the SUBSTRATE_SANDBOX setting; an empty value is the default.
func ParseMode(s string) (Mode, error) {
	switch Mode(strings.TrimSpace(s)) {
	case "":
		return ModeBestEffort, nil
	case ModeOff:
		return ModeOff, nil
	case ModeBestEffort:
		return ModeBestEffort, nil
	case ModeEnforce:
		return ModeEnforce, nil
	default:
		return "", fmt.Errorf("sandbox: unknown mode %q: want off, best-effort or enforce", s)
	}
}

// Policy is one child's confinement, derived from its installation identity
// and its capability envelope. Paths are absolute; a path that does not exist
// is skipped rather than failing the launch, because the interpreter and
// toolchain prefixes differ across images.
type Policy struct {
	// Worker confines both the Python host and dependency preparation to
	// a per-process proxy. Neither inherits deployment egress exceptions.
	Worker bool `json:"worker,omitempty"`
	// The parent proxy alone knows which relay it may open.
	Route WorkerRoute `json:"-"`
	// Beeper is set by the supervisor for the shipped Desktop functions.
	// It only selects a relay in the proxy. No child gets a socket path.
	Beeper bool `json:"-"`
	// Only the send function gets POST. Sync has read-only access.
	BeeperSend bool `json:"-"`
	// IsolatedScript is a one-shot offline shell. It always requires both
	// confinement layers and cannot outlive its process group.
	IsolatedScript    bool     `json:"isolatedScript,omitempty"`
	Outside           bool     `json:"outside,omitempty"`
	ProxyOnly         bool     `json:"proxyOnly,omitempty"`
	Provision         bool     `json:"provision,omitempty"`
	Hosts             []string `json:"hosts,omitempty"`
	ProxyAddress      string   `json:"proxyAddress,omitempty"`
	UnconfinedOutside bool     `json:"unconfinedOutside,omitempty"`
	// ReadExec are the prefixes the child may read and execute: the
	// interpreter, its standard library, the shared libraries it links and the
	// certificate store. Read-only: a body cannot rewrite its own interpreter.
	ReadExec []string `json:"readExec,omitempty"`
	// ReadOnly are prefixes the child may read but not execute.
	ReadOnly []string `json:"readOnly,omitempty"`
	// ReadWrite are the prefixes the child owns: ITS installation's work dir
	// and its private scratch. Never a shared cache: a writable shared cache
	// is a cross-installation code-execution vector, which is most of the
	// reason this package exists.
	ReadWrite []string `json:"readWrite,omitempty"`
	// Network grants AF_INET/AF_INET6 sockets. False denies them at the
	// syscall, which is how `permissions.network` stops being decorative. This
	// is the coarse gate: it says whether a body may open an internet socket at
	// all. Where it goes is NotifyConnect's job.
	Network bool `json:"network,omitempty"`
	// NotifyConnect asks the stub to install a seccomp user-notification filter
	// on connect(2), so the parent can refuse a connection to the deployment's
	// own private ranges while a body reaches the public internet
	// (0035-a-network-body-connect-is-filtered-by-destination). It rides with
	// Network: a body that may open a socket has its destinations filtered.
	// NotifyFD is the child descriptor the stub sends the listener back on, set
	// by Wrap, never by a caller.
	NotifyConnect bool `json:"notifyConnect,omitempty"`
	NotifyFD      int  `json:"notifyFD,omitempty"`
	// EgressOnly, when set, is the whole address space the child may reach:
	// the connect gate refuses every other destination, public addresses and
	// SUBSTRATE_SANDBOX_EGRESS_ALLOW prefixes included, and a resolver on port
	// 53 even inside it, since a resolver forwards the name off the host. The
	// gate sees connect(2) alone, so the syscall filter gives the child no
	// internet socket but a TCP stream and refuses TCP Fast Open's send: no
	// datagram, raw, SCTP or MPTCP socket reaches an address without passing
	// the gate. It opens no Unix socket either, so a daemon on a pathname
	// socket cannot relay its traffic (buildInternetFilter). An outside
	// body's proxy dials nothing outside it and asks no name server. It is a
	// test binary's setting (runner.ConfineBodyEgress): a body a regression
	// points at a real API is refused at connect(2), whatever its code does.
	// Wrap refuses a policy carrying it on a host that cannot enforce it.
	EgressOnly []netip.Prefix `json:"egressOnly,omitempty"`
	// NoFile, FileSize bound the cheap things rlimits actually bound well.
	// Ordinary functions omit RLIMIT_AS and RLIMIT_NPROC. AS counts virtual
	// address space, which the Go runtime and CPython reserve far more of than
	// they commit, and NPROC is per-UID: a child's NPROC limit is charged
	// against the SUBSTRATE's process count, so it would starve the server
	// rather than isolate the body.
	NoFile   uint64 `json:"noFile,omitempty"`
	FileSize uint64 `json:"fileSize,omitempty"`
	// Require makes every layer mandatory IN THE CHILD. The boot probe cannot
	// settle this on its own: it asks whether seccomp(2) is reachable, and an
	// outer policy is free to answer that and still refuse
	// SECCOMP_SET_MODE_FILTER when the filter is actually installed. Without
	// this flag the stub would swallow that refusal and exec the body
	// unconfined under SUBSTRATE_SANDBOX=enforce, which is the one mode that
	// exists to make that impossible.
	Require bool `json:"require,omitempty"`
}

func (p Policy) useHostProxy() bool {
	return p.Outside || p.ProxyOnly
}

// Report is what the platform actually offered, resolved once at boot.
type Report struct {
	// OS is the platform the probe ran on, so a caller can tell "this kernel
	// is missing a layer" from "this operating system has none of them",
	// two different problems with two different answers, and only the first
	// one an operator can fix.
	OS string
	// LandlockABI is the kernel's Landlock ABI version, 0 when unavailable.
	LandlockABI int
	// LandlockErr says why LandlockABI is 0, and what fixes it. A kernel built
	// without Landlock and one that left it out of the lsm= list answer with
	// different errnos and need different fixes, and only the probe sees the
	// errno, so the probe writes the sentence.
	LandlockErr string
	// Seccomp reports whether an unprivileged filter installs.
	Seccomp bool
	// SeccompErr says why Seccomp is false, and what fixes it: a build with no
	// syscall table for its architecture, a profile that denies seccomp(2), or
	// a kernel without it.
	SeccompErr string
	// ConnectGate reports whether this process may service the connect gate's
	// notifications AGAINST A CHILD: pidfd_getfd(2) to duplicate the body's
	// socket and process_vm_readv(2) to read the sockaddr it passed. Both are
	// probed rather than assumed, because Docker's and containerd's default
	// seccomp profiles permit them only for a container carrying
	// CAP_SYS_PTRACE in its bounding set. Without them every branch of the
	// gate answers EACCES, so EVERY connect from EVERY network body fails
	// while the layers the boot line reports are all green.
	ConnectGate bool
	// ConnectGateErr names the syscall that was refused and its errno, so the
	// boot line and the refusal can say which one. Empty when the gate can be
	// serviced, and empty when the probe could not complete: that case is Err,
	// because "the kernel says no" and "we could not ask" are different states
	// and only the first one has a remedy.
	ConnectGateErr string
	// ConnectGateErrno is the errno behind ConnectGateErr. EPERM and EACCES
	// are a profile refusing the calls, which a capability fixes; ENOSYS is a
	// kernel without them, which only a newer kernel fixes. Missing names the
	// fix from this, so the two never get each other's advice.
	ConnectGateErrno syscall.Errno
	// Err carries the probe failure, if the probe itself could not run.
	Err error
}

// ConnectGateRemedy is the one thing an operator can do about a gate the
// kernel will not let this process service. It is a const rather than prose in
// three places because the boot line, the refusal and the docs must not drift.
const ConnectGateRemedy = connectGateFix + " " +
	"(compose: `cap_add: [SYS_PTRACE]`; Kubernetes: `securityContext.capabilities.add`), " +
	"because the default seccomp profile gates pidfd_getfd(2) and process_vm_readv(2) on that capability"

// connectGateFix is the remedy's first clause, the form Missing uses for a
// refusal: the gate's boot line carries the whole remedy in its own attribute,
// and a message that repeated it would bury the other missing layers.
const connectGateFix = "give the container CAP_SYS_PTRACE in its bounding set"

// connectGateKernelFix is the fix for a kernel that does not implement one of
// the gate's calls. Linux 5.9 is where the last of them arrived
// (SECCOMP_IOCTL_NOTIF_ADDFD), after pidfd_open (5.3) and pidfd_getfd (5.6).
const connectGateKernelFix = "this kernel is too old for the gate, which needs Linux 5.9 or newer: " +
	"upgrade the kernel, because no capability adds a syscall"

// MinLandlockABI is the ABI at which the filesystem layer is COMPLETE enough
// to be called enforced.
//
// ABI 3 (Linux 6.2) is where LANDLOCK_ACCESS_FS_TRUNCATE arrives. Below it,
// truncate(2) is mediated by nothing at all: a body outside its granted trees
// cannot read or write a file, but can still empty any file the container's
// uid may write. Reporting ABI 1 or 2 as "enforced" would let
// SUBSTRATE_SANDBOX=enforce pass its check on a kernel where the substrate's
// own files are still destructible.
const MinLandlockABI = 3

// FS reports whether the filesystem layer is available AND complete. A kernel
// below MinLandlockABI still gets a ruleset applied (some confinement beats
// none), but it does not satisfy enforce and the boot line calls it degraded.
func (r Report) FS() bool { return r.LandlockABI >= MinLandlockABI }

// SignalScopeABI is the Landlock ABI (Linux 6.12) whose ruleset can scope a
// domain's signals and abstract unix sockets to the domain itself.
const SignalScopeABI = 6

// SignalScope reports whether Landlock confines a body's signals to its own
// domain: its own processes, never the substrate or another body. Below
// SignalScopeABI only the syscall filter's half applies, which refuses a
// signal addressed to the substrate's pid, its process group, pid 1 or every
// process, and cannot tell another body's pid, or one of the substrate's
// thread ids, from the body's own child's. A signal to any of the substrate's
// threads reaches the whole substrate, so below SignalScopeABI a body can
// still stop it.
func (r Report) SignalScope() bool { return r.LandlockABI >= SignalScopeABI }

// Supported reports whether this package can confine anything at all here.
// Landlock and seccomp are Linux facilities; macOS's Seatbelt is a different
// design with its own policy language, and nothing stands in for them.
func (r Report) Supported() bool { return r.OS == "linux" }

// Degraded reports whether a mode asks for more than this platform gave. It
// hangs off Report rather than Confiner alone so a caller can ask the question
// of a report it constructed, which is how the boot line's
// unsupported-platform branch is tested from a machine that supports the
// sandbox.
func (r Report) Degraded(mode Mode) bool {
	if mode == ModeOff {
		return false
	}
	return !r.FS() || !r.Seccomp || !r.ConnectGate
}

// The layer names that Missing prefixes each entry with. The filesystem and
// syscall layers carry the facility's name because that is the word an
// operator searches a kernel config for.
const (
	layerFS      = "filesystem (Landlock)"
	layerSeccomp = "syscall filter (seccomp)"
	layerGate    = "connect gate"
)

// Missing lists each layer the mode asks for that this platform did not give,
// one entry per layer, each naming the layer, why it is missing and, where
// one is known, the fix. It is empty exactly when Degraded is false, so a
// boot line that says DEGRADED always has something to name, and String
// stays the one-line summary beside it.
func (r Report) Missing(mode Mode) []string {
	if !r.Degraded(mode) {
		return nil
	}
	if !r.Supported() {
		fix := "run function bodies on Linux"
		return []string{
			layerFS + ": " + r.OS + " has no Landlock: " + fix,
			layerSeccomp + ": " + r.OS + " has no seccomp: " + fix,
			layerGate + ": " + r.OS + " has no seccomp to route connect(2) through: " + fix,
		}
	}
	var out []string
	switch {
	case r.LandlockABI == 0:
		out = append(out, layerFS+": "+orUnavailable(r.LandlockErr))
	case r.LandlockABI < MinLandlockABI:
		out = append(out, fmt.Sprintf("%s: ABI v%d does not mediate truncate(2), so a body can still empty "+
			"any file this uid may write: run Linux 6.2 or newer for ABI v%d", layerFS, r.LandlockABI, MinLandlockABI))
	}
	if !r.Seccomp {
		out = append(out, layerSeccomp+": "+orUnavailable(r.SeccompErr))
	}
	if !r.ConnectGate {
		switch {
		case r.ConnectGateErr != "":
			entry := layerGate + ": " + r.ConnectGateErr
			switch r.ConnectGateErrno {
			case syscall.EPERM, syscall.EACCES:
				entry += ": " + connectGateFix
			case syscall.ENOSYS:
				entry += ": " + connectGateKernelFix
			}
			out = append(out, entry)
		case r.Err != nil:
			out = append(out, layerGate+": not probed: "+r.Err.Error())
		default:
			out = append(out, layerGate+": unavailable")
		}
	}
	return out
}

// orUnavailable stands in for a reason a hand-built Report left empty: the
// probe always writes one, and an entry with no reason at all would read as a
// bug in the line rather than in the kernel.
func orUnavailable(reason string) string {
	if reason == "" {
		return "unavailable"
	}
	return reason
}

// String is the one line an operator reads at boot.
func (r Report) String() string {
	if !r.Supported() {
		return r.OS + " has no landlock and no seccomp: function bodies cannot be confined on this platform"
	}
	fs := "unavailable"
	if r.LandlockABI > 0 {
		fs = fmt.Sprintf("landlock ABI v%d", r.LandlockABI)
		if r.LandlockABI < MinLandlockABI {
			fs += fmt.Sprintf(" (below v%d: truncate(2) is not mediated)", MinLandlockABI)
		}
	}
	sec := "unavailable"
	if r.Seccomp {
		sec = "available"
	}
	gate := "available"
	if !r.ConnectGate {
		gate = "unavailable"
		switch {
		case r.ConnectGateErr != "":
			gate += " (" + r.ConnectGateErr + ")"
		case r.Err != nil:
			gate += " (not probed: " + r.Err.Error() + ")"
		}
	}
	// Signal scope is not a layer Degraded counts: below SignalScopeABI the
	// syscall filter still keeps a body off the substrate's pid, and enforce
	// refusing every body on a kernel older than 6.12 would be the larger
	// outage. The line says which half applies instead.
	signals := "unscoped"
	switch {
	case r.SignalScope():
		signals = "scoped to the body"
	case r.Seccomp:
		signals = fmt.Sprintf("the substrate's pid and group only (landlock ABI v%d scopes the rest)", SignalScopeABI)
	}
	return fmt.Sprintf("filesystem: %s, syscall filter: %s, connect gate: %s, signals: %s", fs, sec, gate, signals)
}

// Confiner applies a policy to children. Build it once with New.
type Confiner struct {
	mode   Mode
	report Report
	// confinerOS is the platform's half: the connect gate's state on Linux,
	// the no-op wrap and serve elsewhere. A field only Linux reads, declared
	// here, is an unused field in every other build.
	confinerOS
}

// Gate is a served connect gate: the closer that stops it, and its record of
// the connects it refused by policy. One gate serves every invocation a body
// process runs, so a caller takes RefusalMark before an exchange and reads
// RefusedSince after it to learn which refusals the body process drew in
// between. That is not attribution to the exchange: a thread an earlier
// invocation left running can connect in the window, and its refusal is read
// with the rest.
type Gate interface {
	io.Closer
	// RefusalMark is the sequence number of the newest policy refusal so
	// far, zero before the first.
	RefusalMark() uint64
	// RefusedSince returns the policy refusals recorded after mark, one per
	// destination, oldest first. The gate keeps only its newest few, so a
	// body that loops on a refused connect cannot grow the record.
	RefusedSince(mark uint64) []Refusal
}

// Refusal is one connect the connect gate refused by policy: a well-formed
// destination in a range egress.Blocked marks as the deployment's own, which no
// SUBSTRATE_SANDBOX_EGRESS_ALLOW prefix covers. A connect refused because its
// target could not be read or parsed is not a Refusal: that one says nothing
// about the allowlist.
type Refusal struct {
	ProxyOnly bool
	// Confined marks a refusal outside a policy's EgressOnly, which no
	// allowlist lifts.
	Confined bool
	// Addr is the destination, IPv4-mapped addresses unmapped, so its address
	// is the value the allowlist takes.
	Addr netip.AddrPort
}

// String names the gate and the variable that would admit the destination.
// The server's own dials obey SUBSTRATE_EGRESS_ALLOW instead, and an operator
// who sets the wrong one restarts the server for nothing (issue #886).
func (r Refusal) String() string {
	if r.ProxyOnly {
		return fmt.Sprintf("the sandbox refused direct connection to %s: outside code must use its declared-host proxy", r.Addr)
	}
	if r.Confined {
		return fmt.Sprintf("the sandbox's connect gate refused %s: this process confines a body's egress (sandbox.Policy.EgressOnly)", r.Addr)
	}
	return fmt.Sprintf("the sandbox's connect gate refused %s; allow it with %s=%s", r.Addr, EgressAllowVar, r.Addr.Addr())
}

// EgressAllowVar is the operator's allowlist for a network body's connects.
const EgressAllowVar = "SUBSTRATE_SANDBOX_EGRESS_ALLOW"

// noopGate is what Serve returns when a command has no connect gate.
type noopGate struct{}

func (noopGate) Close() error                  { return nil }
func (noopGate) RefusalMark() uint64           { return 0 }
func (noopGate) RefusedSince(uint64) []Refusal { return nil }

// Serve starts the connect-destination supervisor for a command Wrap set up,
// and must be called AFTER the command has started: the stub sends the seccomp
// listener descriptor back during startup, and Serve receives it and services
// notifications until the returned gate is closed (or the body exits). A
// command with no connect gate (no network, or a platform without the filter)
// returns a no-op gate. The caller closes it when the child is torn down.
func (c *Confiner) Serve(cmd *exec.Cmd) (Gate, error) { return c.serve(cmd) }

// Mode is the configured mode.
func (c *Confiner) Mode() Mode { return c.mode }

// Report is what the kernel offered.
func (c *Confiner) Report() Report { return c.report }

// Degraded reports whether the configured mode is doing less than it says: the
// state an operator must be told about rather than left to infer.
func (c *Confiner) Degraded() bool { return c.report.Degraded(c.mode) }

// Wrap rewrites cmd to run under the policy. It never mutates cmd on failure,
// so a caller that ignores the error still launches an unconfined child rather
// than a broken one, which is why ModeEnforce returns the error instead of
// relying on the caller to notice.
func (c *Confiner) Wrap(cmd *exec.Cmd, p Policy) error {
	if p.Worker {
		if c.mode != ModeEnforce || p.NotifyConnect != p.Network || (p.Network && len(p.Hosts) == 0) {
			return fmt.Errorf("sandbox: function workers require enforcement and a proxy for every network grant")
		}
		p.Outside, p.UnconfinedOutside = true, false
	}
	if p.IsolatedScript {
		if c.mode == ModeOff || !c.report.FS() || !c.report.Seccomp {
			return fmt.Errorf("sandbox: isolated scripts require Landlock and seccomp")
		}
		if p.Network || p.NotifyConnect || p.Outside || p.ProxyOnly {
			return fmt.Errorf("sandbox: isolated scripts must be offline")
		}
	}
	if p.Outside && !p.UnconfinedOutside && (c.mode == ModeOff || !c.report.FS() || !c.report.Seccomp || !c.report.ConnectGate) {
		return fmt.Errorf("sandbox: outside code requires confinement")
	}
	if len(p.EgressOnly) > 0 {
		if err := c.EgressConfinable(p.Network || p.NotifyConnect || p.Outside || p.ProxyOnly); err != nil {
			return err
		}
	}
	if c.mode == ModeOff {
		return nil
	}
	if c.mode == ModeEnforce && (!c.report.FS() || !c.report.Seccomp) {
		return fmt.Errorf("sandbox: SUBSTRATE_SANDBOX=enforce, but %s: "+
			"set SUBSTRATE_SANDBOX=best-effort to run bodies unconfined anyway", c.report)
	}
	// Destination filtering is the contract a network grant is issued under
	// (0035-a-network-body-connect-is-filtered-by-destination): `network:`
	// means the internet, not whatever the substrate's own network routes to.
	// So a gate that cannot be serviced refuses the body in EVERY mode but
	// off, rather than best-effort running it unfiltered: reaching the
	// deployment's Postgres is not a degradation of that contract, it is its
	// opposite. A body that asks for no network is untouched by this.
	//
	// An unsupported platform is excluded because there is nothing to fail
	// open FROM: macOS applies no layer at all and the boot line says so, and
	// refusing there would mean no function that declares network runs on a
	// developer laptop.
	if c.report.Supported() && (p.Network || p.NotifyConnect || p.ProxyOnly) && !c.report.ConnectGate {
		return c.connectGateRefusal()
	}
	return c.wrap(cmd, p)
}

// connectGateRefusal is the error a network policy gets when the gate cannot
// be serviced. It names the syscall that refused where the kernel answered,
// and the probe's own failure where it could not ask: a transient probe
// failure must not read as a missing capability, and neither may quietly widen
// what a body reaches.
func (c *Confiner) connectGateRefusal() error {
	if c.report.ConnectGateErr != "" {
		return fmt.Errorf("sandbox: the connect gate cannot run here: %s; %s",
			c.report.ConnectGateErr, ConnectGateRemedy)
	}
	if c.report.Err != nil {
		return fmt.Errorf("sandbox: the connect gate could not be probed at boot (%w), so a body that declares "+
			"network is refused rather than run with its destinations unfiltered", c.report.Err)
	}
	return fmt.Errorf("sandbox: the connect gate is unavailable on this platform, so a body that declares " +
		"network is refused rather than run with its destinations unfiltered")
}

// EgressConfinable answers why this confiner cannot hold a child to a
// policy's EgressOnly, or nil when it can. Every child needs the syscall
// filter, which denies an internet socket to a child granted no network; a
// child granted network needs the connect gate too, which filters where it
// connects.
func (c *Confiner) EgressConfinable(network bool) error {
	switch {
	case c.mode == ModeOff:
		return fmt.Errorf("sandbox: egress is confined, and SUBSTRATE_SANDBOX=off applies no filter to hold a child to it")
	case !c.report.Supported() || !c.report.Seccomp:
		return fmt.Errorf("sandbox: egress is confined, and this host has no syscall filter to hold a child to it: %s", c.report)
	case network && !c.report.ConnectGate:
		return fmt.Errorf("sandbox: egress is confined, and this host cannot run the connect gate that filters a network child's destinations: %s", c.report)
	}
	return nil
}

// Cancel releases startup resources when a wrapped command could not start.
func (c *Confiner) Cancel(cmd *exec.Cmd) { c.cancel(cmd) }
