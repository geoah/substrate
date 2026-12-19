package runner

import (
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/sandbox"
	"github.com/geoah/substrate/internal/vocabulary"
)

// WorkerRouteID pins an operator grant to exactly the installation the
// worker sees. The API never accepts a route or a socket from a function.
func WorkerRouteID(spec Spec) string {
	return workerBody("", spec).spec().workID()
}

type workerRoutes map[string]string

// Only a supervisor setting can bind a private address to a relay. The
// address is a label for a Unix socket and is never passed to a TCP dialer.
func parseWorkerRoutes(raw string) (workerRoutes, error) {
	routes := workerRoutes{}
	if raw == "" {
		return routes, nil
	}
	for entry := range strings.SplitSeq(raw, ",") {
		id, target, ok := strings.Cut(entry, "=")
		decoded, err := hex.DecodeString(id)
		if !ok || err != nil || len(decoded) != 16 || id != strings.ToLower(id) || routes[id] != "" {
			return nil, errors.New("worker routes need unique lowercase installation ids")
		}
		if host, ok := strings.CutPrefix(target, "tls:"); ok {
			if _, err := netip.ParseAddr(host); err == nil || !vocabulary.ValidRepositoryAuthority(host) {
				return nil, errors.New("worker TLS relay requires a DNS name")
			}
		} else if target != "web" {
			addr, err := netip.ParseAddrPort(target)
			if err != nil || !addr.Addr().Is4() || !addr.Addr().IsPrivate() || addr.Port() == 0 || addr.String() != target {
				return nil, errors.New("worker route needs web, a TLS service name or a private IPv4 address and port")
			}
		}
		routes[id] = target
	}
	return routes, nil
}

func (routes workerRoutes) route(spec Spec) (sandbox.WorkerRoute, error) {
	if len(routes) == 0 {
		return sandbox.WorkerRoute{}, nil
	}
	id := WorkerRouteID(spec)
	target := routes[id]
	socket := "/run/relays/" + id + ".sock"
	if name, ok := strings.CutPrefix(target, "tls:"); ok && !spec.Beeper && (slices.Contains(spec.Network, name) || slices.Contains(spec.Network, name+":443")) {
		return sandbox.WorkerRoute{TLSHost: name, Socket: socket}, nil
	}
	switch target {
	case "":
		return sandbox.WorkerRoute{}, nil
	case "web":
		// An existing declaration of both default routes means public
		// web only when the operator independently approves this body.
		if !spec.Beeper && slices.Contains(spec.Network, "0.0.0.0/0") && slices.Contains(spec.Network, "::/0") {
			return sandbox.WorkerRoute{PublicWeb: true}, nil
		}
	default:
		// Local connector declarations use a loopback placeholder even
		// when an operator hosts their service at a private address.
		if strings.HasPrefix(target, "tls:") {
			break
		}
		local := len(spec.Network) == 2 && slices.Contains(spec.Network, "localhost") && slices.Contains(spec.Network, "127.0.0.1")
		if slices.Contains(spec.Network, target) || local {
			return sandbox.WorkerRoute{Alias: target, Socket: socket}, nil
		}
	}
	return sandbox.WorkerRoute{}, errors.New("worker route does not match the function's network declaration")
}
