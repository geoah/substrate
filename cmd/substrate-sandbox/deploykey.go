package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/strictjson"
)

// A repository's deploy key reads it over SSH (decision record 0374). Git
// starts this program as its ssh command, and the key comes through a pipe that
// Git only passes on. So no key is on the disk, in an argument or in an
// environment, and nothing of the user's own SSH has a say in where it goes.

const (
	// gitSSHArgument runs this program as Git's ssh command.
	gitSSHArgument = "git-ssh"
	// gitSSHPipe is the first file that a command has beside the usual three.
	gitSSHPipe = 3
	// githubLogin is the user and the host of every repository on GitHub.
	githubLogin = "git@github.com"
	// githubPatience is for one address, until GitHub has let the key in.
	githubPatience = 15 * time.Second
	maxKeyedFetch  = 32 << 10
)

// sshEndpoint is where a fetch with a key goes: the addresses in the order to
// try them, and the only keys that the host there may have.
type sshEndpoint struct {
	Addresses []string `json:"addresses"`
	HostKeys  []string `json:"hostKeys"`
	// Patience, where it is set, takes the place of githubPatience.
	Patience time.Duration `json:"patience,omitempty"`
}

// githubSSH has GitHub's second address too, for networks that close port 22.
// The keys are those of https://api.github.com/meta, which
// https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/githubs-ssh-key-fingerprints
// explains. Both addresses have them.
var githubSSH = sshEndpoint{
	Addresses: []string{"github.com:22", "ssh.github.com:443"},
	HostKeys: []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl",
		"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBEmKSENjQEezOmxkZMy7opKgwFB9nkt5YRrYMjNuG5N87uRgg6CLrbo5wAdT/y6v0mKV0U2w0WZ2YB/++Tpockg=",
		"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQCj7ndNxQowgcQnjshcLrqPEiiphnt+VTTvDP6mHBL9j1aNUkY4Ue1gvwnGLVlOhGeYrnZaMgRK6+PKCUXaDbC7qtbW8gIkhL7aGCsOr/C56SJMy/BCZfxd1nWzAOxSDPgVsmerOBYfNqltV9/hWCqBywINIR+5dIg6JTJ72pcEpEjcYgXkE2YEFXV1JHnsKgbLWNlhScqb2UmyRkQyytRLtL+38TGxkxCflmO+5Z8CSSNY7GidjMIZ7Q4zMjA2n1nGrlTDkzwDCsw+wqFPGQA179cnfGWOWRVruj16z6XyvxvjJwbz0wQZ75XK5tKSb7FNyeIEs4TT4jk+S4dhPeAUC5y+bDYirYgM4GC7uEnztnZyaVWQ7B381AK4Qdrwt51ZqExKbQpTUNn+EjqoTwvqNj4kqx5QUCI0ThS/YkOxJCXmPUWZbhjpCg56i+2aB6CmK2JGhn57K5mj0MNdBXA4/WnwH6XoPWJzK5Nyu2zB3nAZp+S5hpQs+p1vN1/wsjk=",
	},
}

// keyedFetch is what the ssh command of one fetch reads from its pipe.
type keyedFetch struct {
	Repository string      `json:"repository"`
	Key        string      `json:"key"` // as in the header of a checkout credential
	Endpoint   sshEndpoint `json:"endpoint"`
}

// fetchCommand is what Git asks the host to run, and the only thing that is
// run there.
func (f keyedFetch) fetchCommand() string {
	return "git-upload-pack '/" + f.Repository + ".git'"
}

func checkoutSSHURL(repository string) string {
	return "ssh://" + githubLogin + "/" + repository + ".git"
}

// fetchKey is the key that came with a call to read the repository, if one did
// and it is no token.
func fetchKey(ctx context.Context) (string, bool) {
	header, _ := ctx.Value(checkoutTokenKey{}).(string)
	return header, machine.IsCheckoutKey(header)
}

// keyedFetch prepares a fetch with a key: from where, with which environment,
// and the pipe that holds the key, which the caller closes.
func (s *workspaceStore) keyedFetch(ctx context.Context, key string) (remote string, env []string, pipe *os.File, err error) {
	if !s.config.acceptsCheckoutToken() {
		return "", nil, nil, errors.New("checkout credential refused")
	}
	// A mirror's URL rewrites must never redirect a fetch with a credential.
	remote = checkoutSSHURL(s.config.Repository)
	target, err := gitCmd(ctx, nil, "--git-dir="+s.config.Worktree.Mirror, "ls-remote", "--get-url", "--", remote).Output()
	if err != nil || strings.TrimSpace(string(target)) != remote {
		return "", nil, nil, errors.New("checkout destination changed")
	}
	self, err := os.Executable()
	if err != nil {
		return "", nil, nil, errors.New("the agent cannot find its own program")
	}
	fetch := keyedFetch{Repository: s.config.Repository, Key: key, Endpoint: githubSSH}
	if s.config.Worktree.endpoint != nil {
		fetch.Endpoint = *s.config.Worktree.endpoint
	}
	if pipe, err = keyPipe(fetch); err != nil {
		return "", nil, nil, errors.New("the SSH key cannot be handed to Git")
	}
	return remote, []string{
		"GIT_ALLOW_PROTOCOL=ssh",
		// These two come before core.sshCommand and ssh.variant of the mirror.
		"GIT_SSH_COMMAND='" + strings.ReplaceAll(self, "'", `'\''`) + "' " + gitSSHArgument,
		"GIT_SSH_VARIANT=ssh",
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=core.hooksPath",
		"GIT_CONFIG_VALUE_0=/dev/null",
		"GIT_CONFIG_KEY_1=fetch.recurseSubmodules",
		"GIT_CONFIG_VALUE_1=false",
	}, pipe, nil
}

// keyPipe holds a fetch and its key for one reader.
func keyPipe(fetch keyedFetch) (*os.File, error) {
	raw, err := json.Marshal(fetch)
	if err != nil {
		return nil, err
	}
	out, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	go func() {
		// A pipe can hold less than this. Where nobody reads it, the write ends
		// with the last one who could.
		_, _ = in.Write(raw)
		_ = in.Close()
	}()
	return out, nil
}

// What a fetch with a key says when it fails. Git repeats it, and fetchError
// tells the three apart by it.
var (
	errNotGitHub       = errors.New("the server that answered has a host key that is not GitHub's")
	errKeyUnknown      = errors.New("GitHub does not know this SSH key")
	errGitHubNotAtHome = errors.New("failed to connect to GitHub over SSH")
)

// runGitSSH is Git's ssh command for one fetch. It returns the exit code.
func runGitSSH(args []string) int {
	said := func(err error) int {
		// The first line that begins so is the reason that the owner reads.
		fmt.Fprintln(os.Stderr, "fatal: "+err.Error())
		return 128
	}
	pipe := os.NewFile(gitSSHPipe, "key")
	if pipe == nil {
		return said(errors.New("this command is for the agent's own fetches"))
	}
	raw, err := io.ReadAll(io.LimitReader(pipe, maxKeyedFetch))
	_ = pipe.Close()
	var fetch keyedFetch
	if err != nil || strictjson.DecodeBytes(raw, &fetch, false) != nil {
		return said(errors.New("this command is for the agent's own fetches"))
	}
	// Git's own way to ask for its newer protocol, the host and the command.
	if len(args) == 4 && args[0] == "-o" && args[1] == "SendEnv=GIT_PROTOCOL" {
		args = args[2:]
	}
	if !slices.Equal(args, []string{githubLogin, fetch.fetchCommand()}) {
		return said(errors.New("checkout destination changed"))
	}
	signer, err := machine.CheckoutSigner(fetch.Key)
	if err != nil {
		return said(err)
	}
	client, err := fetch.Endpoint.signIn(context.Background(), signer)
	if err != nil {
		return said(err)
	}
	defer func() { _ = client.Close() }()
	code, err := uploadPack(client, fetch.fetchCommand())
	if err != nil {
		return said(fmt.Errorf("%w: %w", errGitHubNotAtHome, err))
	}
	return code
}

// uploadPack runs command on the host with this process's own input and output.
func uploadPack(client *ssh.Client, command string) (int, error) {
	session, err := client.NewSession()
	if err != nil {
		return 0, err
	}
	defer func() { _ = session.Close() }()
	if version := os.Getenv("GIT_PROTOCOL"); version != "" {
		// A host that does not take it speaks the older protocol.
		_ = session.Setenv("GIT_PROTOCOL", version)
	}
	// Session.Stdin would make Wait wait for Git, which waits for this process.
	in, err := session.StdinPipe()
	if err != nil {
		return 0, err
	}
	session.Stdout, session.Stderr = os.Stdout, os.Stderr
	if err := session.Start(command); err != nil {
		return 0, err
	}
	go func() {
		_, _ = io.Copy(in, os.Stdin)
		_ = in.Close()
	}()
	err = session.Wait()
	if exit := new(ssh.ExitError); errors.As(err, &exit) {
		return max(exit.ExitStatus(), 1), nil
	}
	return 0, err
}

// signIn tries the addresses in turn. The next one is for a network that keeps
// this program from the first, so whoever answers ends it: a wrong host key and
// a refused key are the same at every address.
func (e sshEndpoint) signIn(ctx context.Context, signer ssh.Signer) (*ssh.Client, error) {
	err := errors.New("no address")
	for _, address := range e.Addresses {
		var client *ssh.Client
		if client, err = e.signInAt(ctx, address, signer); err == nil || errors.Is(err, errNotGitHub) || errors.Is(err, errKeyUnknown) {
			return client, err
		}
	}
	return nil, fmt.Errorf("%w: %w", errGitHubNotAtHome, err)
}

func (e sshEndpoint) signInAt(ctx context.Context, address string, signer ssh.Signer) (*ssh.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(e.Patience, githubPatience))
	defer cancel()
	conn, err := dialOut(ctx, address)
	if err != nil {
		return nil, err
	}
	by, _ := ctx.Deadline()
	_ = conn.SetDeadline(by)
	known, foreign := false, false
	login, _, _ := strings.Cut(githubLogin, "@")
	c, channels, requests, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{
		User: login, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256},
		// It runs before the key is offered.
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			known = slices.Contains(e.HostKeys, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))))
			if foreign = !known; foreign {
				return errNotGitHub
			}
			return nil
		},
	})
	if err != nil {
		_ = conn.Close()
		switch {
		case foreign:
			return nil, errNotGitHub
		case known && strings.Contains(err.Error(), "unable to authenticate"):
			return nil, errKeyUnknown
		}
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, channels, requests), nil
}

// dialOut connects to address as Git does over HTTPS: through the proxy that
// this process was given, if one is for it.
func dialOut(ctx context.Context, address string) (net.Conn, error) {
	if os.Getenv("https_proxy") == "" && os.Getenv("HTTPS_PROXY") == "" {
		// Git takes this one for everything, and Go does not know it.
		for _, name := range []string{"ALL_PROXY", "all_proxy"} {
			if v := os.Getenv(name); v != "" {
				_ = os.Setenv("HTTPS_PROXY", v)
			}
		}
	}
	proxy, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: address}})
	if err != nil {
		return nil, errors.New("the proxy's address cannot be read")
	}
	var dialer net.Dialer
	if proxy == nil {
		return dialer.DialContext(ctx, "tcp", address)
	}
	port := map[string]string{"http": "80", "https": "443"}[proxy.Scheme]
	if port == "" {
		return nil, errors.New("only a proxy for HTTP can carry SSH here. A GitHub token needs no SSH")
	}
	if proxy.Port() != "" {
		port = proxy.Port()
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(proxy.Hostname(), port))
	if err != nil {
		return nil, fmt.Errorf("the proxy does not answer: %w", err)
	}
	if by, set := ctx.Deadline(); set {
		_ = conn.SetDeadline(by)
	}
	if proxy.Scheme == "https" {
		conn = tls.Client(conn, &tls.Config{ServerName: proxy.Hostname(), MinVersion: tls.VersionTLS12})
	}
	request := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: address}, Host: address, Header: http.Header{}}
	if user := proxy.User; user != nil {
		password, _ := user.Password()
		request.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user.Username()+":"+password)))
	}
	reader := bufio.NewReader(conn)
	err = request.Write(conn)
	if err == nil {
		var answer *http.Response
		if answer, err = http.ReadResponse(reader, request); err == nil { //nolint:bodyclose // A tunnel has no body, and conn is closed.
			if answer.StatusCode == http.StatusOK {
				return &bufferedConn{conn, reader}, nil
			}
			err = fmt.Errorf("the proxy refuses a connection to %s with %d", address, answer.StatusCode)
		}
	}
	_ = conn.Close()
	return nil, err
}
