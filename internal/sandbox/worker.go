package sandbox

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/geoah/substrate/internal/egress"
)

// WorkerEgressDeny adds the deployment's publicly addressed infrastructure
// to the private ranges workers can never dial. A malformed exclusion would
// open the gate, so both worker startup and proxy creation fail on one.
func WorkerEgressDeny() ([]netip.Prefix, error) {
	const key = "SUBSTRATE_WORKER_EGRESS_DENY"
	deny, dropped := egress.ParseAllow(os.Getenv(key))
	if len(dropped) != 0 {
		return nil, fmt.Errorf("sandbox: invalid address or prefix in %s", key)
	}
	for i, p := range deny {
		if p.Addr().Is4In6() {
			deny[i] = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
	}
	return deny, nil
}

// The proxy checks the address of each candidate socket. Only native
// global IPv6 unicast is eligible. Transition ranges can embed a different
// IPv4 address, bypassing an operator's IPv4 exclusions.
var workerReserved = []netip.Prefix{
	netip.MustParsePrefix("168.63.129.16/32"), // cloud platform services
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var workerGlobalIPv6 = netip.MustParsePrefix("2000::/3")

func workerBlocked(addr netip.Addr, deny []netip.Prefix) bool {
	addr = addr.Unmap().WithZone("")
	return egress.Blocked(addr) || (addr.Is6() && !workerGlobalIPv6.Contains(addr)) ||
		egressConfinedTo(workerReserved, addr) || egressConfinedTo(deny, addr)
}

// Like outside code, a worker only reaches declared DNS names, never raw
// addresses. A port on a declaration limits that grant to that port. A
// CONNECT service name must not be resolved against the worker's /etc/services.
func workerDestination(host, port string, hosts []string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strings.ContainsAny(host, ":%") {
		return false
	}
	if declaredHost(host, hosts) {
		return true
	}
	for _, entry := range hosts {
		h, p, err := net.SplitHostPort(entry)
		if err == nil && p == port && declaredHost(host, []string{h}) {
			return true
		}
	}
	return false
}

// The two loopback spellings are labels for one relay. Neither grants
// network access to the worker's loopback interface.
func (p Policy) beeperDestination(host, port string) bool {
	if !p.Worker || !p.Beeper || !p.Network || !p.NotifyConnect || p.Provision || len(p.EgressOnly) != 0 {
		return false
	}
	return port == "23373" && (host == "localhost" || host == "127.0.0.1") &&
		(slices.Contains(p.Hosts, host) || slices.Contains(p.Hosts, host+":"+port))
}

// Only the HTTP routes used by the shipped Desktop sync and send functions
// reach the relay. CONNECT or a protocol upgrade would bypass these checks.
func (p Policy) beeperRequest(r *http.Request) bool {
	if r.Header.Get("Upgrade") != "" || r.URL.User != nil ||
		path.Clean(r.URL.Path) != r.URL.Path || strings.Contains(r.URL.Path, "\\") {
		return false
	}
	parts := strings.Split(r.URL.EscapedPath(), "/")
	if len(parts) < 3 || parts[0] != "" || parts[1] != "v1" {
		return false
	}
	if r.Method == http.MethodPost {
		return p.BeeperSend && len(parts) == 5 && parts[2] == "chats" && parts[4] == "messages"
	}
	if p.BeeperSend || r.Method != http.MethodGet {
		return false
	}
	switch parts[2] {
	case "info", "bridges", "labels":
		return len(parts) == 3
	case "accounts":
		return len(parts) == 3 || (len(parts) == 6 && parts[4] == "contacts" && parts[5] == "list")
	case "chats":
		return len(parts) <= 4 || (len(parts) <= 6 && parts[4] == "messages")
	}
	return false
}
