package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
)

// Git starts the running program as its ssh command, which is the test binary
// here.
func init() {
	if len(os.Args) > 1 && os.Args[1] == gitSSHArgument {
		os.Exit(runGitSSH(os.Args[2:]))
	}
}

// deployKey makes a key: as the header has it, as its owner has it, and its
// public half.
func deployKey(t *testing.T) (header, text string, public ssh.PublicKey) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	text = string(pem.EncodeToMemory(block))
	if header, err = machine.EncodeCheckout(text); err != nil {
		t.Fatal(err)
	}
	signer, err := machine.CheckoutSigner(header)
	if err != nil {
		t.Fatal(err)
	}
	return header, text, signer.PublicKey()
}

// sshHost is an SSH server with real Git behind it.
type sshHost struct {
	address  string
	hostKey  string
	git      string // the folder of the repository, "" for one that it does not show
	says     string // instead of showing the repository
	knows    ssh.PublicKey
	atLogin  func()
	mu       sync.Mutex
	reached  int
	offered  int
	commands []string
	protocol []string
	logins   []string
}

func newSSHHost(t *testing.T, git string, knows ssh.PublicKey) *sshHost {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	h := &sshHost{address: listener.Addr().String(), hostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), git: git, knows: knows}
	config := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		h.mu.Lock()
		h.offered++
		h.logins = append(h.logins, meta.User())
		knows := h.knows
		h.mu.Unlock()
		if h.atLogin != nil {
			h.atLogin()
		}
		if knows == nil || !bytes.Equal(key.Marshal(), knows.Marshal()) {
			return nil, errors.New("unknown")
		}
		return &ssh.Permissions{}, nil
	}}
	config.AddHostKey(signer)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			h.mu.Lock()
			h.reached++
			h.mu.Unlock()
			go h.serve(conn, config)
		}
	}()
	return h
}

func (h *sshHost) serve(conn net.Conn, config *ssh.ServerConfig) {
	defer func() { _ = conn.Close() }()
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for offered := range channels {
		if offered.ChannelType() != "session" {
			_ = offered.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		channel, asked, err := offered.Accept()
		if err != nil {
			return
		}
		go h.session(channel, asked)
	}
}

func (h *sshHost) session(channel ssh.Channel, asked <-chan *ssh.Request) {
	defer func() { _ = channel.Close() }()
	protocol := ""
	for r := range asked {
		switch r.Type {
		case "env":
			var pair struct{ Name, Value string }
			if ssh.Unmarshal(r.Payload, &pair) == nil && pair.Name == "GIT_PROTOCOL" {
				protocol = pair.Value
			}
			_ = r.Reply(true, nil)
		case "exec":
			var run struct{ Command string }
			_ = ssh.Unmarshal(r.Payload, &run)
			_ = r.Reply(true, nil)
			h.mu.Lock()
			h.commands, h.protocol = append(h.commands, run.Command), append(h.protocol, protocol)
			h.mu.Unlock()
			code := uint32(1)
			if h.git == "" {
				_, _ = io.WriteString(channel.Stderr(), cmp.Or(h.says, "ERROR: Repository not found.")+"\n")
			} else {
				cmd := exec.Command("git", "upload-pack", h.git) //nolint:noctx // The test's own repository, for as long as the client stays.
				cmd.Env = append(os.Environ(), "GIT_PROTOCOL="+protocol, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
				cmd.Stdout, cmd.Stderr = channel, channel.Stderr()
				in, err := cmd.StdinPipe()
				if err == nil && cmd.Start() == nil {
					go func() { _, _ = io.Copy(in, channel); _ = in.Close() }()
					if cmd.Wait() == nil {
						code = 0
					}
				}
			}
			_, _ = channel.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, code))
			return
		default:
			_ = r.Reply(false, nil)
		}
	}
}

func (h *sshHost) endpoint() *sshEndpoint {
	return &sshEndpoint{Addresses: []string{h.address}, HostKeys: []string{h.hostKey}}
}

// learn makes key the one that the host takes.
func (h *sshHost) learn(key ssh.PublicKey) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.knows = key
}

// seen is how often the host was reached, and how often a key was offered.
func (h *sshHost) seen() (reached, offered int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reached, h.offered
}

// keyedFixture is a worker whose repository is private: nothing but the host
// has it.
func keyedFixture(t *testing.T) (*worktreeFixture, string) {
	t.Helper()
	f := newWorktreeFixture(t, true, ".")
	c := testCatalog(f)
	b := c.Bindings["demo"]
	b.Publish, b.AllowCheckoutToken = true, true
	c.Bindings["demo"] = b
	cfg, _, err := c.resolve("personal", "demo")
	if err != nil {
		t.Fatal(err)
	}
	f.store.config = cfg
	return f, f.advance("src/app.go", "package src\n")
}

func (f *worktreeFixture) fetchWith(header string, at *sshEndpoint) (string, error) {
	f.t.Helper()
	f.store.config.Worktree.endpoint = at
	return f.store.liveBase(context.WithValue(f.t.Context(), checkoutTokenKey{}, header))
}

// closedAddress is one where nobody listens.
func closedAddress(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// The key reads exactly this repository, whatever the user, the mirror and the
// environment say about SSH, and is nowhere that somebody else could read it.
func TestFetchWithADeployKey(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(before)

	f, next := keyedFixture(t)
	header, text, public := deployKey(t)
	host := newSSHHost(t, f.remote, public)
	secrets := append(machine.CheckoutTexts(text, header), strings.Split(text, "\n")[2])
	leaks := func(raw []byte) bool {
		return slices.ContainsFunc(secrets, func(secret string) bool { return bytes.Contains(raw, []byte(secret)) })
	}

	// Each of these would send the key or the fetch somewhere else.
	trap := filepath.Join(f.dir, "trap")
	script := "#!/bin/sh\necho \"$0 $*\" >> " + trap + ".log\nexit 1\n"
	if err := os.WriteFile(trap, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		".ssh/config": "Host *\n  ProxyCommand " + trap + "\n  HostName example.com\n",
		".gitconfig":  "[core]\n\tsshCommand = " + trap + "\n[url \"ssh://git@example.com/\"]\n\tinsteadOf = ssh://git@github.com/\n",
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	for name, value := range map[string]string{
		"GIT_SSH": trap, "GIT_SSH_COMMAND": trap, "GIT_SSH_VARIANT": "simple", "SSH_AUTH_SOCK": filepath.Join(f.dir, "agent"),
		"GIT_PROXY_COMMAND": trap, "GIT_TRACE": "1", "GIT_CONFIG_GLOBAL": filepath.Join(home, ".gitconfig"),
	} {
		t.Setenv(name, value)
	}
	for name, value := range map[string]string{
		"core.sshCommand": trap, "ssh.variant": "simple", "core.gitProxy": trap, "protocol.ssh.allow": "never",
		"remote.origin.uploadpack":                            trap,
		"remote." + checkoutSSHURL("team/project") + ".proxy": "http://" + closedAddress(t),
	} {
		runTestGit(t, f.mirror, "config", name, value)
	}

	if err := os.MkdirAll(filepath.Join(f.mirror, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(trap, filepath.Join(f.mirror, "hooks", "reference-transaction")); err != nil {
		t.Fatal(err)
	}

	processes := 0
	host.atLogin = func() {
		// Git and its ssh command wait for this answer.
		dirs, _ := filepath.Glob("/proc/[0-9]*")
		for _, dir := range dirs {
			argv, err := os.ReadFile(filepath.Join(dir, "cmdline"))
			if err != nil {
				continue
			}
			if bytes.Contains(argv, []byte(gitSSHArgument)) {
				processes++
			}
			env, _ := os.ReadFile(filepath.Join(dir, "environ"))
			if leaks(argv) || leaks(env) {
				t.Errorf("the key is in the arguments or the environment of a process")
			}
		}
	}

	base, err := f.fetchWith(header, host.endpoint())
	if said, _ := os.ReadFile(trap + ".log"); len(said) != 0 {
		t.Errorf("another program had a say: %s", said)
	}
	if err != nil || base != next {
		t.Fatalf("the fetch gave %q, %v: %s", base, err, log.String())
	}
	if runtime.GOOS == "linux" && processes == 0 {
		t.Error("the look at the processes missed Git's ssh command")
	}
	if !slices.Equal(host.commands, []string{"git-upload-pack '/team/project.git'"}) || !slices.Equal(host.logins, slices.Repeat([]string{"git"}, host.offered)) {
		t.Errorf("the host was asked for %q by %q", host.commands, host.logins)
	}
	if !slices.Equal(host.protocol, []string{"version=2"}) {
		t.Errorf("Git spoke %q", host.protocol)
	}
	if leaks(log.Bytes()) {
		t.Error("the key is in the log")
	}
	err = filepath.WalkDir(f.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err == nil && leaks(raw) {
			t.Errorf("the key is in %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A mirror's own rewrites end the fetch before anybody is asked.
func TestDeployKeyGoesNowhereElse(t *testing.T) {
	t.Parallel()
	f, _ := keyedFixture(t)
	header, _, public := deployKey(t)
	host := newSSHHost(t, f.remote, public)
	runTestGit(t, f.mirror, "config", "url.ssh://git@example.com/.insteadOf", "ssh://git@github.com/")
	if _, err := f.fetchWith(header, host.endpoint()); err == nil || !strings.Contains(err.Error(), "checkout destination changed") {
		t.Errorf("a rewritten destination gives %v", err)
	}
	if reached, _ := host.seen(); reached != 0 {
		t.Error("the host was reached all the same")
	}
	runTestGit(t, f.mirror, "config", "--unset", "url.ssh://git@example.com/.insteadOf")
	command := "remote." + checkoutSSHURL("team/project") + ".uploadpack"
	runTestGit(t, f.mirror, "config", command, "git-receive-pack")
	if _, err := f.fetchWith(header, host.endpoint()); err == nil {
		t.Error("the mirror chose what runs on the host")
	}
	runTestGit(t, f.mirror, "config", "--unset", command)
	if reached, _ := host.seen(); reached != 0 {
		t.Error("the host was reached for another command")
	}
	f.store.config.allowCheckoutToken = false
	if _, err := f.fetchWith(header, host.endpoint()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("a worker that takes no credential gives %v", err)
	}
	if reached, _ := host.seen(); reached != 0 {
		t.Error("a worker that takes no credential used it")
	}
}

// Whoever has another host key learns nothing, not even which key it is.
func TestDeployKeyIsForGitHubAlone(t *testing.T) {
	t.Parallel()
	f, _ := keyedFixture(t)
	header, _, public := deployKey(t)
	other, real := newSSHHost(t, f.remote, public), newSSHHost(t, f.remote, public)
	_, err := f.fetchWith(header, &sshEndpoint{Addresses: []string{other.address, real.address}, HostKeys: []string{real.hostKey}})
	var failed fetchError
	if !errors.As(err, &failed) || !failed.foreign() || failed.denied() || failed.away() || !strings.Contains(err.Error(), "not GitHub") {
		t.Errorf("another host key gives %v", err)
	}
	if reached, offered := other.seen(); reached != 1 || offered != 0 {
		t.Errorf("the other host was reached %d times and offered %d keys", reached, offered)
	}
	if reached, _ := real.seen(); reached != 0 {
		t.Error("the fetch went on to the next address")
	}
}

func TestGitHubsOwnHostKeys(t *testing.T) {
	t.Parallel()
	if want := []string{"github.com:22", "ssh.github.com:443"}; !slices.Equal(githubSSH.Addresses, want) {
		t.Errorf("the addresses are %q", githubSSH.Addresses)
	}
	// As GitHub's documentation lists them.
	want := []string{
		"SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU",
		"SHA256:p2QAMXNIC1TJYWeIOttrVc98/R1BUFWu3/LiyKgUfQM",
		"SHA256:uNiVztksCsDhcc0u9e8BujQXVUpKZIDTMczCvj3tD2s",
	}
	for i, line := range githubSSH.HostKeys {
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || i >= len(want) || ssh.FingerprintSHA256(key) != want[i] {
			t.Errorf("host key %d is not GitHub's: %v", i, err)
		}
	}
}

// A network that closes port 22 leaves the second address.
func TestDeployKeyTakesTheSecondAddress(t *testing.T) {
	t.Parallel()
	f, next := keyedFixture(t)
	header, _, public := deployKey(t)
	host := newSSHHost(t, f.remote, public)
	at := host.endpoint()
	at.Addresses = []string{closedAddress(t), host.address}
	if base, err := f.fetchWith(header, at); err != nil || base != next {
		t.Errorf("the second address gave %q, %v", base, err)
	}
}

// Some firewalls take a connection and never say a word on it.
func TestDeployKeyLeavesASilentAddress(t *testing.T) {
	t.Parallel()
	f, next := keyedFixture(t)
	header, _, public := deployKey(t)
	host := newSSHHost(t, f.remote, public)
	// The system takes connections for a listener that nobody serves.
	silent, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = silent.Close() }()
	at := host.endpoint()
	at.Addresses, at.Patience = []string{silent.Addr().String(), host.address}, 3*time.Second
	f.store.config.Worktree.endpoint = at
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), checkoutTokenKey{}, header), 40*time.Second)
	defer cancel()
	if base, err := f.store.liveBase(ctx); err != nil || base != next {
		t.Errorf("the address after a silent one gave %q, %v", base, err)
	}
}

// What went wrong decides what the owner does, so each has words of its own.
func TestWhyADeployKeyCannotFetch(t *testing.T) {
	t.Parallel()
	header, _, public := deployKey(t)
	_, _, another := deployKey(t)
	for name, one := range map[string]struct {
		change                func(t *testing.T, f *worktreeFixture, h *sshHost, at *sshEndpoint)
		denied, away, nothing bool
		says, owner           string
	}{
		"GitHub does not know the key": {
			change: func(_ *testing.T, _ *worktreeFixture, h *sshHost, _ *sshEndpoint) { h.knows = another },
			denied: true, says: "deploy keys", owner: "GitHub does not take the SSH key for it. On GitHub, open the repository's Settings, Deploy keys",
		},
		"the key is another repository's": {
			change: func(_ *testing.T, _ *worktreeFixture, h *sshHost, _ *sshEndpoint) { h.git = "" },
			denied: true, says: "deploy keys", owner: "add the public half of the key",
		},
		"GitHub says why": {
			change: func(_ *testing.T, _ *worktreeFixture, h *sshHost, _ *sshEndpoint) {
				h.git, h.says = "", "ERROR: The owner of this repository lets in no such address."
			},
			says: "cannot fetch base branch from remote", owner: "Git said: The owner of this repository lets in no such address.",
		},
		"no such branch": {
			change: func(t *testing.T, f *worktreeFixture, _ *sshHost, _ *sshEndpoint) {
				runTestGit(t, f.remote, "branch", "-m", "main", "aside")
			},
			denied: true, nothing: true, says: "its branch and the SSH key or token that reads it", owner: "It has no such branch.",
		},
		"nobody answers": {
			change: func(t *testing.T, _ *worktreeFixture, _ *sshHost, at *sshEndpoint) {
				at.Addresses = []string{closedAddress(t), closedAddress(t)}
			},
			away: true, says: "cannot fetch base branch from remote", owner: "This machine cannot reach GitHub: failed to connect to GitHub over SSH",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := keyedFixture(t)
			host := newSSHHost(t, f.remote, public)
			at := host.endpoint()
			one.change(t, f, host, at)
			_, err := f.fetchWith(header, at)
			var failed fetchError
			if !errors.As(err, &failed) {
				t.Fatalf("the fetch gave %v", err)
			}
			if failed.denied() != one.denied || failed.away() != one.away || failed.noBranch() != one.nothing || failed.foreign() {
				t.Errorf("it is told as %+v", failed)
			}
			if !strings.Contains(err.Error(), one.says) {
				t.Errorf("a conversation reads %q", err)
			}
			if got := (&hosted{store: f.store}).unread(err); !strings.Contains(got, one.owner) || !strings.HasSuffix(got, askAgain) {
				t.Errorf("the owner reads %q", got)
			}
		})
	}
}

// Git's ssh command runs one command on GitHub, and for its own agent alone.
func TestGitSSHRunsNothingElse(t *testing.T) {
	t.Parallel()
	header, _, public := deployKey(t)
	host := newSSHHost(t, t.TempDir(), public)
	good := keyedFetch{Repository: "team/project", Key: header, Endpoint: *host.endpoint()}
	for name, args := range map[string][]string{
		"another repository": {"git@github.com", "git-upload-pack '/team/other.git'"},
		"a push":             {"git@github.com", "git-receive-pack '/team/project.git'"},
		"another host":       {"git@example.com", good.fetchCommand()},
		"another port":       {"-p", "2222", "git@github.com", good.fetchCommand()},
		"an option":          {"-o", "ProxyCommand=true", "git@github.com", good.fetchCommand()},
		"no command":         {"git@github.com"},
	} {
		if out, err := runGitSSHWith(t, good, args...); err == nil || !strings.Contains(out, "checkout destination changed") {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
	// Without the pipe, as somebody would start it who found it.
	cmd := exec.CommandContext(t.Context(), os.Args[0], gitSSHArgument, "git@github.com", good.fetchCommand())
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "for the agent's own fetches") {
		t.Errorf("without a key: %v %s", err, out)
	}
	if reached, _ := host.seen(); reached != 0 {
		t.Error("the host was reached")
	}
}

func runGitSSHWith(t *testing.T, fetch keyedFetch, args ...string) (string, error) {
	t.Helper()
	pipe, err := keyPipe(fetch)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pipe.Close() }()
	cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{gitSSHArgument}, args...)...)
	cmd.ExtraFiles = []*os.File{pipe}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// A machine whose way out is a proxy reaches GitHub's SSH through it.
func TestDeployKeyGoesThroughTheProxy(t *testing.T) {
	f, next := keyedFixture(t)
	header, _, public := deployKey(t)
	host := newSSHHost(t, f.remote, public)
	var mu sync.Mutex
	var asked []string
	var credentials []string
	refuse := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked, credentials = append(asked, r.Method+" "+r.Host), append(credentials, r.Header.Get("Proxy-Authorization"))
		no := refuse
		mu.Unlock()
		if no {
			http.Error(w, "not that way", http.StatusForbidden)
			return
		}
		out, err := (&net.Dialer{}).DialContext(r.Context(), "tcp", host.address)
		if err != nil {
			t.Error(err)
			return
		}
		in, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(in, "HTTP/1.1 200 Connection established\r\n\r\n")
		go func() { _, _ = io.Copy(out, bufio.NewReader(buffered)); _ = out.Close() }()
		_, _ = io.Copy(in, out)
		_ = in.Close()
	}))
	defer proxy.Close()
	for _, name := range []string{"https_proxy", "http_proxy", "all_proxy", "no_proxy"} {
		t.Setenv(name, "")
		t.Setenv(strings.ToUpper(name), "")
	}
	at := &sshEndpoint{Addresses: []string{"github.invalid:22"}, HostKeys: []string{host.hostKey}}
	for _, name := range []string{"HTTPS_PROXY", "all_proxy"} {
		t.Setenv("HTTPS_PROXY", "")
		t.Setenv(name, strings.Replace(proxy.URL, "http://", "http://user:invented@", 1))
		if base, err := f.fetchWith(header, at); err != nil || base != next {
			t.Fatalf("with %s the fetch gave %q, %v", name, base, err)
		}
		mu.Lock()
		if !slices.Equal(asked, []string{"CONNECT github.invalid:22"}) || !slices.Equal(credentials, []string{"Basic dXNlcjppbnZlbnRlZA=="}) {
			t.Errorf("with %s the proxy saw %q", name, asked)
		}
		asked, credentials = nil, nil
		mu.Unlock()
	}
	mu.Lock()
	refuse = true
	mu.Unlock()
	_, err := f.fetchWith(header, at)
	if got := (&hosted{store: f.store}).unread(err); !strings.Contains(got, "This machine cannot reach GitHub") || !strings.Contains(got, "the proxy refuses a connection to github.invalid:22 with 403") {
		t.Errorf("a proxy that refuses reads %q", got)
	}
	t.Setenv("all_proxy", "socks5://127.0.0.1:1")
	_, err = f.fetchWith(header, at)
	if got := (&hosted{store: f.store}).unread(err); !strings.Contains(got, "only a proxy for HTTP") {
		t.Errorf("another kind of proxy reads %q", got)
	}
}

// An environment's key comes with its settings, prepares it and is not kept.
func TestAgentReadsARepositoryWithADeployKey(t *testing.T) {
	// The looks without the key do not leave this machine.
	t.Setenv("https_proxy", "http://"+closedAddress(t))
	t.Setenv("HTTPS_PROXY", "")
	header, text, public := deployKey(t)
	var host *sshHost
	f := newAgentFixture(t, newAgentDocker(t), func(f *agentFixture) {
		host = newSSHHost(t, f.repo.remote, public)
		f.ssh = host.endpoint()
	})
	e := demoEnvironment()
	pin := agentgithub.CheckoutPin(e.Repository, e.Base, e.Directory)
	path := machine.PathEnvironments + "/demo"
	for name, headers := range map[string][]string{
		"another pin": {checkoutHeader, header, checkoutPinHeader, agentgithub.CheckoutPin("team/other", e.Base, e.Directory)},
		"no pin":      {checkoutHeader, header},
		"no key":      {checkoutHeader, header[:len(header)-9], checkoutPinHeader, pin},
	} {
		if code, said := f.do(http.MethodPut, path, e, headers...); code != http.StatusBadRequest || strings.Contains(said, header) {
			t.Errorf("%s answers %d %s", name, code, said)
		}
	}
	if reached, _ := host.seen(); reached != 0 {
		t.Error("a refused key was used")
	}
	f.put("demo", e, checkoutHeader, header, checkoutPinHeader, pin)
	f.until("demo", machine.StateReady)
	if len(host.commands) == 0 {
		t.Error("the repository came from somewhere else")
	}
	var info machine.Info
	_, said := f.do(http.MethodGet, machine.PathInfo, nil)
	if f.decode(said, &info); !info.CheckoutKey {
		t.Error("the agent does not say that it takes a key")
	}
	secrets := append(machine.CheckoutTexts(text, header), strings.Split(text, "\n")[2])
	err := filepath.WalkDir(f.state, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil //nolint:nilerr // The agent works on, and its files come and go.
		}
		raw, _ := os.ReadFile(path)
		for _, secret := range secrets {
			if bytes.Contains(raw, []byte(secret)) {
				t.Errorf("the key is in %s", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The agent has the key for one fetch. What it learns later without it must not
// take the place of what the key's own fetch said.
func TestAgentKeepsWhyADeployKeyFailed(t *testing.T) {
	t.Setenv("https_proxy", "http://"+closedAddress(t))
	t.Setenv("HTTPS_PROXY", "")
	header, _, public := deployKey(t)
	var host *sshHost
	f := newAgentFixture(t, newAgentDocker(t), func(f *agentFixture) {
		host = newSSHHost(t, f.repo.remote, nil)
		f.ssh = host.endpoint()
	})
	e := demoEnvironment()
	with := []string{checkoutHeader, header, checkoutPinHeader, agentgithub.CheckoutPin(e.Repository, e.Base, e.Directory)}
	f.put("demo", e, with...)
	first := f.until("demo", machine.StateFailed)
	if !strings.Contains(first.Detail, "add the public half of the key") || !strings.HasSuffix(first.Detail, askAgain) {
		t.Fatalf("the owner reads %q", first.Detail)
	}
	h := f.agent.get("demo")
	h.mu.Lock()
	h.failed.at = h.failed.at.Add(-time.Hour)
	h.wakeLocked()
	h.mu.Unlock()
	waitFor(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.failed.count == 2
	})
	if st := f.status("demo"); st.State != machine.StateFailed || st.Detail != first.Detail {
		t.Errorf("after the next look the environment is %s: %q", st.State, st.Detail)
	}
	if _, offered := host.seen(); offered != 1 {
		t.Errorf("the key was offered %d times", offered)
	}

	// Without a key at all, the reason is no longer the key's.
	f.put("demo", e)
	waitFor(t, func() bool {
		st := f.status("demo")
		return st.State == machine.StateFailed && strings.Contains(st.Detail, "cannot reach GitHub") && strings.Contains(st.Detail, "tries again")
	})

	host.learn(public)
	if code, said := f.do(http.MethodPost, machine.PathEnvironments+"/demo"+machine.PathPrepare, nil, with...); code != http.StatusOK {
		t.Fatalf("a preparation by hand answers %d %s", code, said)
	}
	f.until("demo", machine.StateReady)
}
