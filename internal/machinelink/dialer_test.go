package machinelink

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

func TestTheDialerOpensLinks(t *testing.T) {
	m := newFakeMachine(t, nil)
	to := machine.SSH{Host: m.config.Host, Port: m.config.Port, User: m.config.User, Key: string(m.config.PrivateKey), Agent: "sb-0123456789abcdef"}
	_, err := Dialer(m.config.Dial, testAgent(t, "1"))(t.Context(), to)
	var unknown *machine.HostKeyError
	if !errors.As(err, &unknown) || unknown.Offered != m.config.HostKey {
		t.Fatalf("without a confirmed key: %v", err)
	}
	if want := Fingerprint(m.config.HostKey); unknown.Fingerprint() != want {
		t.Fatalf("the fingerprint is %s, not %s", unknown.Fingerprint(), want)
	}
	to.HostKey = unknown.Offered
	const none = "This server has no agent program for this system."
	_, err = Dialer(m.config.Dial, func(string, string) (machine.Program, error) { return machine.Program{}, &Error{Text: none} })(t.Context(), to)
	if err == nil || err.Error() != none {
		t.Fatalf("without a program: %v", err)
	}
	link, err := Dialer(m.config.Dial, testAgent(t, "1"))(t.Context(), to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = link.Close() })
	if v := version(t, link); v != "1" {
		t.Fatalf("the agent's version is %q", v)
	}
}

func TestAMachineThatSaysNothingIsGivenUpSoon(t *testing.T) {
	was := signInLimit
	signInLimit = 500 * time.Millisecond
	t.Cleanup(func() { signInLimit = was })
	private, _ := newKey(t)
	server, silent := net.Pipe()
	t.Cleanup(func() { _ = silent.Close() })
	go func() { _, _ = io.Copy(io.Discard, silent) }()
	dial := func(context.Context, string, string) (net.Conn, error) { return server, nil }
	_, err := Dialer(dial, testAgent(t, "1"))(t.Context(), machine.SSH{Host: "builder.example.test", User: "agent", Key: string(private), Agent: "test"})
	if err == nil || !strings.Contains(err.Error(), "did not finish signing in") {
		t.Fatalf("got %v", err)
	}

	// An upload has the time that the caller gives it.
	signInLimit = 5 * time.Second
	m := newFakeMachine(t, nil)
	slow := func(goos, goarch string) (machine.Program, error) {
		program, err := testAgent(t, "1")(goos, goarch)
		open := program.Open
		program.Open = func() (io.ReadSeekCloser, error) { time.Sleep(6 * time.Second); return open() }
		return program, err
	}
	link, err := Dialer(m.config.Dial, slow)(t.Context(), machine.SSH{Host: m.config.Host, Port: m.config.Port, User: m.config.User, Key: string(m.config.PrivateKey), HostKey: m.config.HostKey, Agent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	_ = link.Close()
}
