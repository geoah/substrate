package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/machine"
)

func TestPacketSize(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ route, docker, want int }{
		{1500, 1500, 0},
		{9000, 1500, 0},
		{0, 1500, 0},       // The way out is not known.
		{1450, 1400, 0},    // Docker's settings fit already.
		{1450, 1500, 1450}, // An overlay network of a cloud.
		{1420, 1500, 1420}, // A tunnel.
		{576, 1500, 1280},
		{576, 1200, 1200},
	} {
		if got := packetSize(c.route, c.docker); got != c.want {
			t.Errorf("a way out of %d and Docker's %d make %d, not %d", c.route, c.docker, got, c.want)
		}
	}
}

func TestDefaultInterface(t *testing.T) {
	t.Parallel()
	const head = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	for want, table := range map[string]string{
		"ens3": head +
			"docker0\t000011AC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" +
			"wlan0\t00000000\t0100A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
			"ens3\t00000000\t0100000A\t0003\t0\t0\t100\t00000000\t0\t0\t0\n",
		"": head + "docker0\t000011AC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n",
	} {
		if got, err := defaultInterface(strings.NewReader(table)); got != want || (err == nil) != (want != "") {
			t.Errorf("the table leads to %q, %v, not %q", got, err, want)
		}
	}
}

// networks adds networks to agentDocker.
type networks struct {
	*agentDocker
	made map[string][]string
}

func (n *networks) docker(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	if args[0] != "network" {
		return n.agentDocker.docker(ctx, env, stdin, stdout, stderr, args...)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	last := args[len(args)-1]
	switch args[1] {
	case "inspect":
		if last != dockerBridge && n.made[last] == nil {
			return fakeExit(1)
		}
		for _, option := range flagValues(n.made[last], "--opt") {
			if size, ok := strings.CutPrefix(option, dockerPacketLabel+"="); ok {
				fmt.Fprintln(stdout, size)
				return nil
			}
		}
		fmt.Fprintln(stdout)
	case "create":
		n.made[last] = args
	case "ls":
		for name, by := range n.made {
			if slices.Contains(flagValues(by, "--label"), strings.TrimPrefix(flagValues(args, "--filter")[0], "label=")) {
				fmt.Fprintln(stdout, name)
			}
		}
	case "rm":
		delete(n.made, last)
	}
	return nil
}

func TestAgentMakesANetworkForSmallPackets(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		route int
		want  string
	}{{1500, "bridge"}, {1450, "substrate-%s-mtu1450"}} {
		t.Run(fmt.Sprint(c.route), func(t *testing.T) {
			t.Parallel()
			d := &networks{agentDocker: newAgentDocker(t), made: map[string][]string{"another": {"--label=x=y"}}}
			d.lacks = "user" // so that an image is built
			f := newAgentFixture(t, d.agentDocker, func(f *agentFixture) { f.networks, f.route = d, c.route })
			want := c.want
			if strings.Contains(want, "%s") {
				want = fmt.Sprintf(want, f.agent.network.owner)
			}
			e := demoEnvironment()
			e.Network, e.Packages, e.Image = true, []string{"make"}, "registry.example.com/tools:1"
			f.put("demo", e)
			f.until("demo", machine.StateReady)
			draft := f.must("demo", "workspace_open", workspaceArgs{Goal: "g", Criteria: "c"})
			f.run("demo", "workspace_exec", workspaceArgs{Task: draft["task"].(string), Revision: int(draft["revision"].(float64)), Command: "true"})
			var used []string
			d.mu.Lock()
			for _, call := range d.calls {
				if network := flagValues(call, "--network"); call[0] == "run" && len(network) == 1 && network[0] != "none" {
					used = append(used, network[0])
				}
			}
			d.mu.Unlock()
			// The build of the image, the preparation and the command.
			if !slices.Equal(used, []string{want, want, want}) {
				t.Errorf("the containers use the networks %q, not %s", used, want)
			}
			f.do("DELETE", machine.PathEnvironments+"/demo", nil)
			d.mu.Lock()
			defer d.mu.Unlock()
			if len(d.made) != 1 || d.made["another"] == nil {
				t.Errorf("after the removal the networks are %v", d.made)
			}
		})
	}
}
