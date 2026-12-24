package machinelink

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/machine"
)

// runTestAgent is a stand-in for `substrate-sandbox agent`. It answers with the
// handler of these tests. In its user's home the file commands says how many
// commands it runs, the file slow keeps it from answering, broken has it answer
// an error, and lingers has it take a while to stop.
func runTestAgent(args []string) error {
	flags := flag.NewFlagSet("agent", flag.ContinueOnError)
	state := flags.String("state", "", "")
	socket := flags.String("socket", "", "")
	server := flags.String("connect", "", "")
	token := flags.String("token-file", "", "")
	proxy := flags.String("stdio-proxy", "", "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *proxy != "" {
		return ProxyStdio(context.Background(), *proxy, os.Stdin, os.Stdout)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	started := fmt.Sprintf("%d at %d", os.Getpid(), time.Now().UnixNano())
	version, err := ownVersion()
	if err != nil {
		return err
	}
	inner := agentHandler(make(chan struct{}, 1024))
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	go func() {
		// Its test is over when the folder is gone.
		for range time.Tick(time.Second) {
			if _, err := os.Stat(home); err != nil {
				os.Exit(0)
			}
		}
	}()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/crash" {
			os.Exit(1)
		}
		if r.URL.Path != machine.PathInfo {
			inner.ServeHTTP(w, r)
			return
		}
		if _, err := os.Stat(filepath.Join(home, "slow")); err == nil {
			<-r.Context().Done()
			return
		}
		if _, err := os.Stat(filepath.Join(home, "broken")); err == nil {
			http.Error(w, "try later", http.StatusServiceUnavailable)
			return
		}
		raw, _ := os.ReadFile(filepath.Join(home, "commands"))
		commands, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
		_ = json.NewEncoder(w).Encode(machine.Info{Protocol: machine.Protocol, Version: version, Hostname: started, Commands: commands})
	})
	if *server != "" {
		raw, err := os.ReadFile(*token)
		if err != nil {
			return err
		}
		return Connect(ctx, *server, strings.TrimSpace(string(raw)), handler)
	}
	if err := os.MkdirAll(*state, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(*state, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("another agent uses %s", *state)
	}
	defer func() {
		if _, err := os.Stat(filepath.Join(home, "lingers")); err == nil {
			time.Sleep(2 * time.Second)
		}
	}()
	_ = os.Remove(*socket) // One that died left it.
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", *socket)
	if err != nil {
		return err
	}
	srv := NewServer(handler)
	defer context.AfterFunc(ctx, func() { _ = srv.Close() })()
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// versionMark comes before the version at the end of a test agent's file.
const versionMark = "\x00version of the test agent:"

// ownVersion is what testAgent wrote behind this program.
func ownVersion() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(self)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Seek(-64, io.SeekEnd); err != nil {
		return "", err
	}
	end, err := io.ReadAll(f)
	_, version, _ := strings.Cut(string(end), versionMark)
	return version, err
}

var ownProgram = sync.OnceValues(func() ([]byte, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(self)
})

// testAgent is an agent of some version for this very computer. It is a copy
// of this program, since an installation knows an agent by its program's file.
func testAgent(t *testing.T, version string) Programs {
	t.Helper()
	self, err := ownProgram()
	if err != nil {
		t.Fatal(err)
	}
	return programOf(slices.Concat(self, []byte(versionMark+version)))
}

type seekNopCloser struct{ io.ReadSeeker }

func (seekNopCloser) Close() error { return nil }

func programOf(content []byte) Programs {
	return func(string, string) (machine.Program, error) {
		sum := sha256.Sum256(content)
		return machine.Program{
			SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)),
			Open: func() (io.ReadSeekCloser, error) { return seekNopCloser{bytes.NewReader(content)}, nil },
		}, nil
	}
}

func newKey(t *testing.T) (private []byte, signer ssh.Signer) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	if signer, err = ssh.NewSignerFromKey(key); err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block), signer
}

// fakeMachine is an SSH server that runs its commands on this computer, in a
// home folder of its own and without its services.
type fakeMachine struct {
	home      string
	uid       string
	noForward bool
	noFlock   bool   // it has no flock, as macOS
	shell     string // what the user's shell prints at its start
	endless   bool   // it goes on doing that, without a line end
	printed   atomic.Int64
	config    SSHConfig
	asked     atomic.Int32 // how often a client named or used a key
	last      atomic.Pointer[net.Conn]
}

func newFakeMachine(t *testing.T, change func(*fakeMachine)) *fakeMachine {
	t.Helper()
	// A socket's path is short, and a test's own folder is not.
	home, err := os.MkdirTemp("/tmp", "sml-") //nolint:usetesting // see above
	if err != nil {
		t.Fatal(err)
	}
	private, own := newKey(t)
	_, host := newKey(t)
	m := &fakeMachine{home: home, uid: "1000"}
	if change != nil {
		change(m)
	}
	bin := filepath.Join(home, "without-services")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	// The tests may run as root, whom an installation refuses.
	for name, does := range map[string]string{
		"systemctl": "exit 1", "loginctl": "exit 1", "journalctl": "exit 1", "id": "echo " + m.uid,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+does+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	server := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		m.asked.Add(1)
		if !bytes.Equal(key.Marshal(), own.PublicKey().Marshal()) {
			return nil, errors.New("unknown key")
		}
		return &ssh.Permissions{}, nil
	}}
	server.AddHostKey(host)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go m.serve(conn, server)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		_ = os.RemoveAll(home)
	})
	m.config = SSHConfig{
		Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "worker", PrivateKey: private,
		HostKey: publicKeyLine(host.PublicKey()), Dial: (&net.Dialer{}).DialContext,
	}
	return m
}

func (m *fakeMachine) serve(conn net.Conn, config *ssh.ServerConfig) {
	m.last.Store(&conn)
	over, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer over.Close()
	go ssh.DiscardRequests(requests)
	for asked := range channels {
		switch asked.ChannelType() {
		case "session":
			channel, requests, err := asked.Accept()
			if err != nil {
				return
			}
			go m.session(channel, requests)
		case "direct-streamlocal@openssh.com":
			var to struct {
				Path, Reserved string
				Port           uint32
			}
			_ = ssh.Unmarshal(asked.ExtraData(), &to)
			agent, err := (&net.Dialer{}).DialContext(context.Background(), "unix", to.Path)
			if m.noForward || err != nil {
				_ = asked.Reject(ssh.ConnectionFailed, "open failed")
				continue
			}
			channel, requests, err := asked.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(requests)
			go func() { _, _ = io.Copy(channel, agent); _ = channel.Close() }()
			go func() { _, _ = io.Copy(agent, channel); _ = agent.Close() }()
		default:
			_ = asked.Reject(ssh.UnknownChannelType, "")
		}
	}
}

func (m *fakeMachine) session(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()
	for r := range requests {
		if r.Type != "exec" {
			_ = r.Reply(false, nil)
			continue
		}
		_ = r.Reply(true, nil)
		var command struct{ Text string }
		_ = ssh.Unmarshal(r.Payload, &command)
		if m.noFlock {
			command.Text = strings.ReplaceAll(command.Text, "command -v flock", "command -v no-flock")
		}
		_, _ = io.WriteString(channel, m.shell)
		for m.endless && m.printed.Load() < 64<<20 {
			n, err := channel.Write(make([]byte, 32<<10))
			if m.printed.Add(int64(n)); err != nil {
				return
			}
		}
		cmd := exec.CommandContext(context.Background(), "sh", "-c", command.Text)
		cmd.Env = []string{"HOME=" + m.home, "PATH=" + filepath.Join(m.home, "without-services") + ":" + os.Getenv("PATH"), "XDG_RUNTIME_DIR=/nowhere"}
		cmd.Stdout, cmd.Stderr = channel, channel.Stderr()
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return
		}
		go func() { _, _ = io.Copy(stdin, channel); _ = stdin.Close() }()
		status := struct{ Code uint32 }{}
		if err := cmd.Run(); err != nil {
			status.Code = 1
		}
		_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(status))
		return
	}
}

func (m *fakeMachine) open(t *testing.T, programs Programs) machine.Link {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	l, err := Open(ctx, m.config, "test", programs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func version(t *testing.T, l machine.Link) string {
	t.Helper()
	raw, err := get(t.Context(), l, machine.PathInfo)
	if err != nil {
		t.Fatal(err)
	}
	var info machine.Info
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	return info.Version
}

func (m *fakeMachine) pid(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.home, ".substrate-agent", "test", "pid"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func (m *fakeMachine) programs(t *testing.T) int {
	t.Helper()
	files, err := os.ReadDir(filepath.Join(m.home, ".substrate-agent", "test", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

func TestTheServerInstallsAnAgentOverSSH(t *testing.T) {
	for name, noForward := range map[string]bool{"forwarded socket": false, "forwarding is off": true} {
		t.Run(name, func(t *testing.T) {
			m := newFakeMachine(t, func(m *fakeMachine) {
				m.noForward = noForward
				m.shell = "Welcome to example!\nno newline at the end"
			})
			l := m.open(t, testAgent(t, "one"))
			checkLinkCalls(t, l)
			first := m.pid(t)

			// The agent outlives the connection, and the same one is used again.
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}
			waitFor(t, l.Done(), "a closed link is not done")
			l = m.open(t, testAgent(t, "one"))
			if got := m.pid(t); got != first {
				t.Errorf("agent %s runs instead of %s", got, first)
			}

			// It comes back after it died, and its end ends the link.
			if _, err := get(t.Context(), l, "/crash"); err == nil {
				t.Fatal("the agent did not end")
			}
			waitFor(t, l.Done(), "the link does not end with the agent")
			l = m.open(t, testAgent(t, "one"))
			if got := version(t, l); got != "one" {
				t.Errorf("version %q", got)
			}
		})
	}
}

// The end of the SSH connection is the link's, long before a ping is missed.
func TestALinkEndsWithItsSSHConnection(t *testing.T) {
	after, wait := pingAfter, pingWait
	t.Cleanup(func() { pingAfter, pingWait = after, wait })
	pingAfter, pingWait = time.Hour, time.Hour
	for _, noForward := range []bool{false, true} {
		m := newFakeMachine(t, func(m *fakeMachine) { m.noForward = noForward })
		l := m.open(t, testAgent(t, "one"))
		_ = (*m.last.Load()).Close()
		waitFor(t, l.Done(), "the link does not end with its connection")
	}
}

func checkLinkCalls(t *testing.T, l machine.Link) {
	t.Helper()
	ended := make(chan struct{}, 1)
	ended <- struct{}{} // The agent's end is in another process.
	checkLink(t, l, ended)
}

func TestANewerAgentWaitsForRunningCommands(t *testing.T) {
	m := newFakeMachine(t, nil)
	l := m.open(t, testAgent(t, "one"))
	_ = l.Close()

	busy := filepath.Join(m.home, "commands")
	if err := os.WriteFile(busy, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l = m.open(t, testAgent(t, "two"))
	if got := version(t, l); got != "one" {
		t.Fatalf("version %q took over while a command ran", got)
	}
	select {
	case <-l.Done():
		t.Fatal("the link ended while a command ran")
	case <-time.After(5 * replaceLook):
	}
	if err := os.Remove(busy); err != nil {
		t.Fatal(err)
	}
	waitFor(t, l.Done(), "the link does not end for the newer agent")
	l = m.open(t, testAgent(t, "two"))
	if got := version(t, l); got != "two" {
		t.Errorf("version %q", got)
	}
	if got := m.programs(t); got != 1 {
		t.Errorf("%d programs are left", got)
	}
}

func TestAnAgentThatIsSlowIsNotReplaced(t *testing.T) {
	m := newFakeMachine(t, nil)
	_ = m.open(t, testAgent(t, "one")).Close()
	first := m.pid(t)
	if err := os.WriteFile(filepath.Join(m.home, "slow"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func(before time.Duration) { startLimit = before }(startLimit)
	startLimit = 2 * time.Second
	_, err := Open(t.Context(), m.config, "test", testAgent(t, "two"))
	if err == nil || !strings.Contains(err.Error(), "does not answer in time") {
		t.Errorf("got %v", err)
	}
	if m.pid(t) != first {
		t.Error("the agent was replaced")
	}
}

// A start ends the commands that an agent runs, so only an agent that is gone
// gets one, whatever else goes wrong.
func TestAnAgentThatAnswersAnErrorIsNotReplaced(t *testing.T) {
	m := newFakeMachine(t, func(m *fakeMachine) { m.noForward = true })
	_ = m.open(t, testAgent(t, "one")).Close()
	first := m.pid(t)
	broken := filepath.Join(m.home, "broken")
	if err := os.WriteFile(broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), m.config, "test", testAgent(t, "two")); err == nil || !strings.Contains(err.Error(), "the agent answered 503") {
		t.Errorf("after an error: %v", err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	// The new program cannot even join the streams to the socket.
	if _, err := Open(t.Context(), m.config, "test", programOf([]byte("#!/bin/sh\necho no room for me >&2\nexit 1\n"))); err == nil || !strings.Contains(err.Error(), "no room for me") {
		t.Errorf("without a way to the socket: %v", err)
	}
	if got := m.pid(t); got != first {
		t.Errorf("agent %s took the place of %s", got, first)
	}
	if got := version(t, m.open(t, testAgent(t, "one"))); got != "one" {
		t.Errorf("version %q", got)
	}
}

// The script that starts an agent goes on when its server went away.
func TestStartsOfAnAgentTakeTurns(t *testing.T) {
	m := newFakeMachine(t, nil)
	_ = m.open(t, testAgent(t, "one")).Close()
	if err := os.WriteFile(filepath.Join(m.home, "lingers"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	running := filepath.Join(m.home, ".substrate-agent", "test", "start.lock")
	if _, err := exec.LookPath("flock"); err != nil {
		running = strings.TrimSuffix(running, "lock") + "pid"
	}
	_ = os.Remove(running)
	ctx, cancel := context.WithCancel(t.Context())
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if l, err := Open(ctx, m.config, "test", testAgent(t, "two")); err == nil {
			_ = l.Close()
		}
	}()
	for range 1000 {
		if _, err := os.Stat(running); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // The first agent stops now, and takes a while.
	cancel()
	<-gone
	l := m.open(t, testAgent(t, "two"))
	if got := version(t, l); got != "two" {
		t.Errorf("version %q", got)
	}
	_ = l.Close()
	first := m.pid(t)
	if err := syscall.Kill(atoi(t, first), 0); err != nil {
		t.Errorf("the agent that is noted down does not run: %v", err)
	}
	if got := version(t, m.open(t, testAgent(t, "two"))); got != "two" || m.pid(t) != first {
		t.Errorf("version %q, agent %s after %s", got, m.pid(t), first)
	}

	// An agent that nothing knows about any more makes room as well.
	for _, file := range []string{"pid", "agent.sock"} {
		if err := os.Remove(filepath.Join(m.home, ".substrate-agent", "test", file)); err != nil {
			t.Fatal(err)
		}
	}
	if got := version(t, m.open(t, testAgent(t, "two"))); got != "two" || m.pid(t) == first {
		t.Errorf("version %q, agent %s", got, m.pid(t))
	}
}

// Two connections that find an old agent both want to replace it. Without turns
// the second start takes the socket away from the agent of the first.
func TestTwoStartsAtOnceLeaveOneAgent(t *testing.T) {
	for name, noFlock := range map[string]bool{"flock": false, "no flock": true} {
		t.Run(name, func(t *testing.T) {
			m := newFakeMachine(t, func(m *fakeMachine) { m.noFlock = noFlock })
			_ = m.open(t, testAgent(t, "one")).Close()
			if err := os.WriteFile(filepath.Join(m.home, "lingers"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			newer := testAgent(t, "two")
			type opened struct {
				link machine.Link
				err  error
			}
			second := make(chan opened, 1)
			go func() {
				time.Sleep(300 * time.Millisecond)
				l, err := Open(t.Context(), m.config, "test", newer)
				second <- opened{l, err}
			}()
			first, err := Open(t.Context(), m.config, "test", newer)
			other := <-second
			if err != nil || other.err != nil {
				t.Fatalf("got %v and %v", err, other.err)
			}
			defer first.Close()
			defer other.link.Close()
			time.Sleep(3 * time.Second)
			for _, l := range []machine.Link{first, other.link} {
				if got := version(t, l); got != "two" {
					t.Errorf("version %q", got)
				}
			}
		})
	}
}

// Other processes name the agent's files as well: an editor, a shell, and the
// containers that an agent started and that are left when it crashed.
func TestOnlyTheAgentCountsAsTheAgent(t *testing.T) {
	m := newFakeMachine(t, nil)
	_ = m.open(t, testAgent(t, "one")).Close()
	folder := filepath.Join(m.home, ".substrate-agent", "test")
	others := map[string]chan error{}
	for _, path := range []string{"/bin/", "/bin/substrate-sandbox", "/state", "/state/environments"} {
		// It waits for input that never comes.
		cmd := exec.CommandContext(t.Context(), "sh", "-c", "read -r line; : agent --state "+folder+path)
		if _, err := cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan error, 1)
		go func() { ended <- cmd.Wait() }()
		others[path] = ended
	}
	check := func(after string) {
		t.Helper()
		for path, ended := range others {
			select {
			case err := <-ended:
				t.Errorf("%s ended a shell that names %s: %v", after, path, err)
			default:
			}
		}
	}
	l := m.open(t, testAgent(t, "two"))
	if got := version(t, l); got != "two" {
		t.Errorf("version %q", got)
	}
	check("an update")
	if _, err := get(t.Context(), l, "/crash"); err == nil {
		t.Fatal("the agent did not end")
	}
	if _, err := os.Stat(filepath.Join(folder, "agent.sock")); err != nil {
		t.Fatalf("a crash leaves the socket: %v", err)
	}
	defer func(before time.Duration) { startLimit = before }(startLimit)
	startLimit = 5 * time.Second
	if got := version(t, m.open(t, testAgent(t, "two"))); got != "two" {
		t.Errorf("version %q after a crash", got)
	}
	check("a start after a crash")
}

func atoi(t *testing.T, text string) int {
	t.Helper()
	n, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAMachineThatNeverEndsALineIsGivenUp(t *testing.T) {
	m := newFakeMachine(t, func(m *fakeMachine) { m.endless = true })
	s, err := DialSSH(t.Context(), m.config)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.proxy(t.Context(), "/nowhere/program", "/nowhere/socket"); err == nil || !strings.Contains(err.Error(), "prints too much") {
		t.Errorf("got %v", err)
	}
	// SSH itself has two mebibytes on the way.
	if got := m.printed.Load(); got > 8<<20 {
		t.Errorf("the server took %d bytes", got)
	}
}

func TestRootIsRefused(t *testing.T) {
	m := newFakeMachine(t, func(m *fakeMachine) { m.uid = "0" })
	if _, err := Open(t.Context(), m.config, "test", testAgent(t, "one")); err == nil || !strings.Contains(err.Error(), "ordinary user") {
		t.Fatalf("got %v", err)
	}
	if got := m.programs(t); got != 0 {
		t.Errorf("%d programs were installed", got)
	}
}

func TestADamagedProgramIsNotUsed(t *testing.T) {
	m := newFakeMachine(t, nil)
	program, _ := programOf([]byte("#!/bin/sh\necho another\n"))("", "")
	program.SHA256 = strings.Repeat("0", 64)
	_, err := Open(t.Context(), m.config, "test", func(string, string) (machine.Program, error) { return program, nil })
	if err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("got %v", err)
	}
	if got := m.programs(t); got != 0 {
		t.Errorf("%d programs are left", got)
	}
}

func TestAnAgentThatDoesNotStartSaysWhy(t *testing.T) {
	defer func(before time.Duration) { startLimit = before }(startLimit)
	startLimit = 2 * time.Second
	m := newFakeMachine(t, nil)
	_, err := Open(t.Context(), m.config, "test", programOf([]byte("#!/bin/sh\necho no room for me >&2\nexit 1\n")))
	if err == nil || !strings.Contains(err.Error(), "no room for me") {
		t.Fatalf("got %v", err)
	}
}

func TestOnlyTheConfirmedHostKeyIsAccepted(t *testing.T) {
	m := newFakeMachine(t, nil)
	right := m.config.HostKey

	m.config.HostKey = ""
	_, err := DialSSH(t.Context(), m.config)
	var unknown *HostKeyError
	if !errors.As(err, &unknown) || unknown.Offered != right || unknown.Confirmed != "" {
		t.Fatalf("without a confirmed key: %v", err)
	}
	_, other := newKey(t)
	m.config.HostKey = publicKeyLine(other.PublicKey())
	if _, err = DialSSH(t.Context(), m.config); !errors.As(err, &unknown) || unknown.Offered != right || unknown.Confirmed == "" {
		t.Fatalf("with another key: %v", err)
	}
	// The machine has no key of the type that was confirmed.
	m.config.HostKey = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBGsX0fLhLEJH+Lzm5WOkQPJ3A32BLeszoPShOUXYmMKWT+NC4v4af5uO5+tKfA+eFivOM1drMV7Oy7ZAaDe/UfU="
	if _, err = DialSSH(t.Context(), m.config); !errors.As(err, &unknown) || unknown.Offered != right || unknown.Confirmed == "" {
		t.Fatalf("with a key of another type: %v", err)
	}
	if n := m.asked.Load(); n != 0 {
		t.Errorf("the owner's key was used %d times before the machine was known", n)
	}
	m.config.HostKey = right
	s, err := DialSSH(t.Context(), m.config)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
}

func TestWhatGoesWrongIsSaidToTheOwner(t *testing.T) {
	m := newFakeMachine(t, nil)
	listen := func(answer string) int {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				if answer != "" {
					_, _ = io.WriteString(c, answer)
					_ = c.Close()
				}
			}
		}()
		return l.Addr().(*net.TCPAddr).Port
	}
	stranger, strangers := newKey(t)
	closed := func() int {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}()
	for name, c := range map[string]struct {
		change func(*SSHConfig)
		want   []string
	}{
		"no such name": {func(c *SSHConfig) {
			c.Host = "machine.example"
			c.Dial = func(context.Context, string, string) (net.Conn, error) {
				return nil, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "machine.example"}}
			}
		}, []string{"the name machine.example was not found"}},
		"closed port": {func(c *SSHConfig) { c.Port = closed }, []string{"nothing listens on port"}},
		"no answer":   {func(c *SSHConfig) { c.Port = listen("") }, []string{"in time"}},
		"no SSH":      {func(c *SSHConfig) { c.Port = listen("HTTP/1.1 400 Bad Request\r\n\r\n") }, []string{"is its SSH server"}},
		"another key": {func(c *SSHConfig) { c.PrivateKey = stranger }, []string{
			"the user worker", "~/.ssh/authorized_keys", publicKeyLine(strangers.PublicKey()),
		}},
		"no key": {func(c *SSHConfig) { c.PrivateKey = []byte("hunter2") }, []string{"no private key"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			config := m.config
			c.change(&config)
			_, err := DialSSH(ctx, config)
			if err == nil {
				t.Fatal("signed in")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q does not say %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%q holds the secret", err)
			}
		})
	}
}

func TestAPrivateKeyHoldsWithoutItsLastLineEnd(t *testing.T) {
	private, signer := newKey(t)
	line, err := PublicKey(bytes.TrimSpace(private))
	if err != nil || line != publicKeyLine(signer.PublicKey()) {
		t.Errorf("%q, %v", line, err)
	}
}

func TestTheSystemsThatAnAgentRunsOn(t *testing.T) {
	for given, want := range map[string]string{
		"Linux x86_64": "linux amd64", "Linux aarch64": "linux arm64", "Darwin arm64": "darwin arm64",
		"Linux armv7l": " ", "FreeBSD amd64": " ", " ": " ",
	} {
		system, processor, _ := strings.Cut(given, " ")
		goos, goarch, err := platform(system, processor)
		if goos+" "+goarch != want || (err == nil) != (want != " ") {
			t.Errorf("%s: %s %s, %v", given, goos, goarch, err)
		}
	}
}
