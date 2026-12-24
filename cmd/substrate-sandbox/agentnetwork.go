package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Docker's own network has packets of 1500 bytes unless its settings say
// otherwise. On a machine whose way out takes less, as in many clouds and
// tunnels, large answers never arrive and a download hangs.

const (
	dockerBridge      = "bridge"
	dockerPacket      = 1500
	dockerPacketLabel = "com.docker.network.driver.mtu"
	// smallestPacket is what every way of IPv6 has to take.
	smallestPacket = 1280
)

// packetSize is the size that a network of the agent's own needs, or 0 where
// Docker's fits.
func packetSize(route, docker int) int {
	if route <= 0 || route >= docker {
		return 0
	}
	return max(route, min(smallestPacket, docker))
}

// machineNetwork is what containers with network use. It leaves Docker's
// settings alone.
type machineNetwork struct {
	owner  string
	docker func() dockerCLI
	route  func() int // the packet size of the machine's way out, 0 if unknown

	mu sync.Mutex
}

// name is the network to start a container in. The agent's own one is made
// when it is needed, as somebody may have removed it.
func (n *machineNetwork) name(ctx context.Context) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	route := n.route()
	if route == 0 {
		return dockerBridge, nil
	}
	size := packetSize(route, n.packet(ctx, dockerBridge))
	if size == 0 {
		return dockerBridge, nil
	}
	name := n.prefix() + strconv.Itoa(size)
	if n.packet(ctx, name) == size {
		return name, nil
	}
	var said excerpt
	err := n.docker()(ctx, nil, nil, io.Discard, &said, "network", "create", "--driver=bridge", "--label="+baseAgentLabel+"="+n.owner,
		"--opt="+dockerPacketLabel+"="+strconv.Itoa(size),
		// Containers of two environments have nothing to say to each other.
		"--opt=com.docker.network.bridge.enable_icc=false", name)
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if err != nil {
		return "", fmt.Errorf("Docker cannot make a network for this machine's packets of %d bytes: %s", size, lastLine(said.last(1<<10))) //nolint:staticcheck,revive // ST1005: a name.
	}
	return name, nil
}

func (n *machineNetwork) prefix() string { return "substrate-" + n.owner + "-mtu" }

// packet reads a network's size, 0 if there is no such network.
func (n *machineNetwork) packet(ctx context.Context, name string) int {
	var out bytes.Buffer
	if n.docker()(ctx, nil, nil, &out, io.Discard, "network", "inspect", `--format={{index .Options "`+dockerPacketLabel+`"}}`, name) != nil {
		return 0
	}
	if size, err := strconv.Atoi(strings.TrimSpace(out.String())); err == nil && size > 0 {
		return size
	}
	return dockerPacket
}

// remove takes the agent's own networks away. Docker keeps one that a
// container uses.
func (n *machineNetwork) remove(ctx context.Context) {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out bytes.Buffer
	if n.docker()(ctx, nil, nil, &out, io.Discard, "network", "ls", "--quiet", "--filter=label="+baseAgentLabel+"="+n.owner) != nil {
		return
	}
	for _, id := range strings.Fields(out.String()) {
		_ = n.docker()(ctx, nil, nil, io.Discard, io.Discard, "network", "rm", id)
	}
}

// routePacketSize is the packet size of the interface that leads to the
// internet, 0 where this cannot be read, as on a Mac. Docker there runs in a
// machine of its own.
func routePacketSize() int {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return 0
	}
	defer f.Close()
	name, err := defaultInterface(f)
	if err != nil {
		return 0
	}
	i, err := net.InterfaceByName(name)
	if err != nil {
		return 0
	}
	return i.MTU
}

// defaultInterface reads Linux's table of routes.
func defaultInterface(table io.Reader) (name string, err error) {
	least := 0
	for lines := bufio.NewScanner(table); lines.Scan(); {
		// Iface Destination Gateway Flags RefCnt Use Metric Mask
		f := strings.Fields(lines.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		if metric, err := strconv.Atoi(f[6]); err == nil && (name == "" || metric < least) {
			name, least = f[0], metric
		}
	}
	if name == "" {
		return "", errors.New("no default route")
	}
	return name, nil
}
