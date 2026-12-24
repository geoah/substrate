package machinelink

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// The other tests have a stand-in for the machine. This one signs in to a real
// one, for what only that shows: OpenSSH, its forwarding and systemd. The agent
// is this package's test binary, built for that machine with `go test -c`.
func TestOpenOverOpenSSH(t *testing.T) {
	address, key, program := os.Getenv("SUBSTRATE_TEST_SSH_ADDRESS"), os.Getenv("SUBSTRATE_TEST_SSH_KEY"), os.Getenv("SUBSTRATE_TEST_SSH_AGENT")
	if address == "" || key == "" || program == "" {
		t.Skip("set SUBSTRATE_TEST_SSH_ADDRESS to user@host:port, SUBSTRATE_TEST_SSH_KEY to a key file of that user and SUBSTRATE_TEST_SSH_AGENT to a test binary for that machine")
	}
	user, address, _ := strings.Cut(address, "@")
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	config := SSHConfig{Host: host, User: user, Dial: (&net.Dialer{}).DialContext}
	if config.Port, err = strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}
	if config.PrivateKey, err = os.ReadFile(key); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DialSSH(t.Context(), config); err == nil {
		t.Fatal("signed in to a machine that nobody confirmed")
	}
	var unknown *HostKeyError
	if !errors.As(err, &unknown) {
		t.Fatal(err)
	}
	config.HostKey = unknown.Offered
	t.Logf("the machine shows %s", unknown)

	open := func(content []byte) machine.Link {
		t.Helper()
		began := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		l, err := Open(ctx, config, "test", programOf(content))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		t.Logf("open after %s", time.Since(began).Round(time.Millisecond))
		return l
	}
	started := func(l machine.Link) string {
		t.Helper()
		raw, err := get(t.Context(), l, machine.PathInfo)
		if err != nil {
			t.Fatal(err)
		}
		var info machine.Info
		if err := json.Unmarshal([]byte(raw), &info); err != nil {
			t.Fatal(err)
		}
		return info.Hostname
	}
	l := open(content)
	checkLinkCalls(t, l)
	first := started(l)
	_ = l.Close()
	time.Sleep(3 * time.Second)
	if l = open(content); started(l) != first {
		t.Error("the agent did not outlive the connection")
	}
	// Another build takes over, since nothing runs.
	newer := open(append(content, '\n'))
	waitFor(t, l.Done(), "the replaced agent still answers")
	if started(newer) == first {
		t.Error("the earlier program still runs")
	}
	// It is there again after a crash.
	second := started(newer)
	if _, err := get(t.Context(), newer, "/crash"); err == nil {
		t.Fatal("the agent did not end")
	}
	if started(open(append(content, '\n'))) == second {
		t.Error("the crashed agent still runs")
	}
}
