package machinelink

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// SSHConfig is where and as whom the server signs in.
type SSHConfig struct {
	Host string
	Port int // 22 when it is 0
	User string
	// PrivateKey is the owner's key, in PEM and without a passphrase.
	PrivateKey []byte
	// HostKey is the confirmed key of the machine, as `<type> <base64>`. Empty
	// means that nobody confirmed one: DialSSH then ends with a HostKeyError
	// that carries the key, before it proves who it is.
	HostKey string
	// Dial opens the connection. It is required, so that no caller goes around
	// its own rules about where to connect.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// HostKeyError says that the machine showed a key that the owner has not
// confirmed.
type HostKeyError struct {
	Offered   string // as `<type> <base64>`
	Confirmed string // empty when there was none
}

func (e *HostKeyError) Error() string {
	if e.Confirmed == "" {
		return "confirm the machine's key first: " + Fingerprint(e.Offered)
	}
	return fmt.Sprintf("the machine shows another key than the one you confirmed: %s. Confirm it only if you set the machine up anew. Otherwise somebody may stand between it and the server", Fingerprint(e.Offered))
}

// Fingerprint is a host key's short form, which `ssh-keygen -lf` prints on the
// machine too.
func Fingerprint(hostKey string) string {
	key, err := parseHostKey(hostKey)
	if err != nil {
		return "a key that cannot be read"
	}
	return ssh.FingerprintSHA256(key)
}

func parseHostKey(text string) (ssh.PublicKey, error) {
	kind, encoded, ok := strings.Cut(strings.TrimSpace(text), " ")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil {
		return nil, errors.New("the confirmed key must look like `ssh-ed25519 AAAA…`")
	}
	key, err := ssh.ParsePublicKey(raw)
	if err != nil || key.Type() != kind {
		return nil, errors.New("the confirmed key must look like `ssh-ed25519 AAAA…`")
	}
	return key, nil
}

// publicKeyLine is a public key as authorized_keys and SSHConfig hold it.
func publicKeyLine(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

// PublicKey is the line that belongs in ~/.ssh/authorized_keys on the machine
// for a private key. Its error holds nothing of the key.
func PublicKey(privateKey []byte) (string, error) {
	signer, err := parsePrivateKey(privateKey)
	if err != nil {
		return "", err
	}
	return publicKeyLine(signer.PublicKey()), nil
}

func parsePrivateKey(raw []byte) (ssh.Signer, error) {
	// A key that came through a form may have lost its last line end, which
	// the format wants.
	raw = slices.Concat(bytes.TrimSpace(raw), []byte("\n"))
	signer, err := ssh.ParsePrivateKey(raw)
	if missing := new(ssh.PassphraseMissingError); errors.As(err, &missing) {
		return nil, failed(nil, "the private key has a passphrase. Use a key without one, made for this machine alone")
	}
	if err != nil {
		// The parser's own words can quote what it was given.
		return nil, failed(nil, "the secret holds no private key. It must begin with -----BEGIN OPENSSH PRIVATE KEY-----")
	}
	key := signer.PublicKey()
	if public, ok := key.(ssh.CryptoPublicKey); ok {
		if key, ok := public.CryptoPublicKey().(*rsa.PublicKey); ok && key.N.BitLen() < 2048 {
			return nil, failed(nil, "the private key is too short. Make a new one with `ssh-keygen -t ed25519`")
		}
	}
	if !slices.Contains([]string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSA}, key.Type()) {
		return nil, failed(nil, "private keys of type %s are not supported. Make a new one with `ssh-keygen -t ed25519`", key.Type())
	}
	return signer, nil
}

// hostKeyAlgorithms are the signatures that a host proves itself with, best
// first, or those of one type of key.
func hostKeyAlgorithms(kind string) []string {
	switch kind {
	case "":
		return []string{
			ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
			ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
		}
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	default:
		return []string{kind}
	}
}

// SSH is a signed-in connection to a machine.
type SSH struct {
	client *ssh.Client
	user   string
}

// Close ends the connection and everything over it.
func (s *SSH) Close() error { return s.client.Close() }

// DialSSH signs in. ctx bounds the attempt, not the connection.
func DialSSH(ctx context.Context, c SSHConfig) (*SSH, error) {
	if c.Dial == nil {
		return nil, errors.New("machinelink: SSHConfig.Dial is not set")
	}
	signer, err := parsePrivateKey(c.PrivateKey)
	if err != nil {
		return nil, err
	}
	var confirmed ssh.PublicKey
	kind := ""
	if c.HostKey != "" {
		if confirmed, err = parseHostKey(c.HostKey); err != nil {
			return nil, failed(err, "%s", err)
		}
		kind = confirmed.Type()
	}
	client, err := c.signIn(ctx, signer, confirmed, hostKeyAlgorithms(kind))
	// The machine has no key of the confirmed type any more. Look at what it
	// has instead, without a chance to sign in.
	if other := new(ssh.AlgorithmNegotiationError); confirmed != nil && errors.As(err, &other) && other.What == "host key" {
		_, err = c.signIn(ctx, signer, nil, hostKeyAlgorithms(""))
		if shown := new(HostKeyError); errors.As(err, &shown) {
			shown.Confirmed = c.HostKey
		}
	}
	if err != nil {
		return nil, err
	}
	return &SSH{client: client, user: c.User}, nil
}

func (c SSHConfig) signIn(ctx context.Context, signer ssh.Signer, confirmed ssh.PublicKey, hostKeys []string) (*ssh.Client, error) {
	port := c.Port
	if port == 0 {
		port = 22
	}
	address := net.JoinHostPort(strings.Trim(c.Host, "[]"), strconv.Itoa(port))
	conn, err := c.Dial(ctx, "tcp", address)
	if err != nil {
		return nil, c.dialError(ctx, port, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	modern := ssh.SupportedAlgorithms()
	var unknown *HostKeyError
	config := &ssh.ClientConfig{
		Config: ssh.Config{
			KeyExchanges: []string{ssh.KeyExchangeMLKEM768X25519, ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP256, ssh.KeyExchangeECDHP384, ssh.KeyExchangeECDHP521, ssh.KeyExchangeDH16SHA512},
			Ciphers:      modern.Ciphers,
			MACs:         []string{ssh.HMACSHA256ETM, ssh.HMACSHA512ETM, ssh.HMACSHA256, ssh.HMACSHA512},
		},
		User: c.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyAlgorithms: hostKeys,
		// This runs before the first signature of the owner's key.
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if confirmed != nil && bytes.Equal(key.Marshal(), confirmed.Marshal()) {
				return nil
			}
			unknown = &HostKeyError{Offered: publicKeyLine(key), Confirmed: c.HostKey}
			return unknown
		},
	}
	over, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err == nil && !stop() {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		if unknown != nil {
			return nil, unknown
		}
		return nil, c.signInError(ctx, port, signer, err)
	}
	return ssh.NewClient(over, channels, requests), nil
}

func (c SSHConfig) dialError(ctx context.Context, port int, err error) error {
	var name *net.DNSError
	var network net.Error
	switch {
	case errors.As(err, &name):
		return failed(err, "the name %s was not found. Check the machine's address", c.Host)
	case errors.Is(err, syscall.ECONNREFUSED):
		return failed(err, "%s answers, but nothing listens on port %d. Is its SSH server running?", c.Host, port)
	case ctx.Err() != nil, errors.As(err, &network) && network.Timeout(), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, os.ErrDeadlineExceeded):
		return failed(err, "%s does not answer on port %d. Is it on, and can the server reach it?", c.Host, port)
	}
	return failed(err, "cannot connect to %s on port %d: %s", c.Host, port, err)
}

func (c SSHConfig) signInError(ctx context.Context, port int, signer ssh.Signer, err error) error {
	negotiation := new(ssh.AlgorithmNegotiationError)
	switch {
	case ctx.Err() != nil:
		return failed(err, "%s did not finish signing in on port %d in time", c.Host, port)
	// The library has no type for this one.
	case strings.Contains(err.Error(), "unable to authenticate"):
		return failed(err, "the machine does not accept the key for the user %s. Add this line to ~/.ssh/authorized_keys of that user on the machine: %s", c.User, publicKeyLine(signer.PublicKey()))
	case errors.As(err, &negotiation):
		return failed(err, "the machine's SSH server is too old: it offers no safe %s. Update it", negotiation.What)
	case strings.Contains(err.Error(), "version string"), errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return failed(err, "%s ended the connection before anybody could sign in. Check that port %d is its SSH server. After failed attempts it may refuse this server for some minutes", c.Host, port)
	}
	return failed(err, "cannot sign in on %s: %s", c.Host, err)
}

// ran is what a command left.
type ran struct {
	values map[string]string // its lines `name=value`
	stderr string
	err    error // an *ssh.ExitError when the command failed by itself
}

// begins marks where a program's own output starts, since the start files of
// the user's shell may print something before it.
const begins = "substrate-agent-begins"

// absent is what the stand-in for a forwarded socket says instead, when no
// agent listens on it.
const absent = "substrate-agent-absent"

// errNoAgent is the one failure that shows that no agent runs. After any other
// it may, with commands of its own.
var errNoAgent = errors.New("no agent listens on its socket")

const maxCommandOutput = 64 << 10

// run runs a shell script with arguments on the machine. The user's own shell,
// which can be any, only starts it.
func (s *SSH) run(ctx context.Context, stdin io.Reader, script string, args ...string) (ran, error) {
	session, err := s.client.NewSession()
	if err != nil {
		return ran{}, failed(err, "the machine opens no session for the user %s: %s", s.user, err)
	}
	defer session.Close()
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer stop()
	var stdout, stderr limitedBuffer
	session.Stdin, session.Stdout, session.Stderr = stdin, &stdout, &stderr
	command := "sh -c " + quoteShell("echo; echo "+begins+"\n"+script) + " sh"
	for _, arg := range args {
		command += " " + quoteShell(arg)
	}
	err = session.Run(command)
	if ctx.Err() != nil {
		return ran{}, failed(ctx.Err(), "the machine did not finish in time")
	}
	out := ran{values: map[string]string{}, stderr: strings.TrimSpace(stderr.String())}
	if exit := new(ssh.ExitError); errors.As(err, &exit) {
		out.err = err
	} else if err != nil {
		return ran{}, failed(err, "the connection to the machine ended: %s", err)
	}
	_, text, ok := strings.Cut(stdout.String(), "\n"+begins+"\n")
	if !ok {
		return ran{}, failed(err, "the user %s cannot run commands over SSH. It needs an ordinary shell", s.user)
	}
	for line := range strings.Lines(text) {
		if name, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "="); ok {
			out.values[name] = value
		}
	}
	return out, nil
}

func quoteShell(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }

// limitedBuffer keeps the beginning of what a command prints.
type limitedBuffer struct{ kept bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	_, _ = b.kept.Write(p[:min(len(p), max(0, maxCommandOutput-b.kept.Len()))])
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.kept.String() }

// open reaches the agent's socket through the connection. program can stand in
// for a machine that forwards no sockets.
func (s *SSH) open(ctx context.Context, program, socket string, also func() error) (*link, error) {
	conn, err := s.client.DialContext(ctx, "unix", socket)
	if err != nil {
		// An SSH server says the same whether it forbids the forwarding or
		// nobody listens, so the second way decides.
		if refused := new(ssh.OpenChannelError); !errors.As(err, &refused) {
			return nil, err
		}
		if conn, err = s.proxy(ctx, program, socket); err != nil {
			return nil, err
		}
	}
	l, err := newLink(ctx, conn, also)
	if err != nil {
		return nil, err
	}
	if _, err := l.info(ctx); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

// proxy runs `program agent --stdio-proxy socket`, whose standard streams are
// the connection.
func (s *SSH) proxy(ctx context.Context, program, socket string) (net.Conn, error) {
	session, err := s.client.NewSession()
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer stop()
	stdin, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr limitedBuffer
	session.Stderr = &stderr
	if err := session.Start("exec " + quoteShell(program) + " agent --stdio-proxy " + quoteShell(socket)); err != nil {
		_ = session.Close()
		return nil, err
	}
	reader := bufio.NewReader(stdout)
	atStart := true // of a line
	for read := 0; ; {
		// A line that never ends comes in parts, and all of them count.
		line, err := reader.ReadSlice('\n')
		part := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && !part {
			// Its errors are there in full once it has ended.
			_ = session.Wait()
			_ = session.Close()
			return nil, errors.Join(ctx.Err(), fmt.Errorf("%s", orText(stderr.String(), err.Error())))
		}
		text := strings.TrimRight(string(line), "\r\n")
		if atStart && text == begins {
			break
		}
		if atStart && text == absent {
			_ = session.Close()
			return nil, errNoAgent
		}
		atStart = !part
		if read += len(line); read > maxCommandOutput {
			_ = session.Close()
			return nil, errors.New("the user's shell prints too much at its start")
		}
	}
	return &sessionConn{Reader: reader, Writer: stdin, session: session, address: s.client.LocalAddr()}, nil
}

func orText(text, otherwise string) string {
	if text = strings.TrimSpace(text); text != "" {
		return text
	}
	return otherwise
}

// sessionConn is a session's standard streams as a connection. Deadlines do
// nothing: the pings of HTTP/2 end what is dead.
type sessionConn struct {
	io.Reader
	io.Writer
	session *ssh.Session
	address net.Addr
}

func (c *sessionConn) Close() error                     { return c.session.Close() }
func (c *sessionConn) LocalAddr() net.Addr              { return c.address }
func (c *sessionConn) RemoteAddr() net.Addr             { return c.address }
func (c *sessionConn) SetDeadline(time.Time) error      { return nil }
func (c *sessionConn) SetReadDeadline(time.Time) error  { return nil }
func (c *sessionConn) SetWriteDeadline(time.Time) error { return nil }

// ProxyStdio joins a program's standard streams to an agent's socket. It is the
// machine's side of proxy.
func ProxyStdio(ctx context.Context, socket string, stdin io.Reader, stdout io.Writer) error {
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "unix", socket)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		_, _ = io.WriteString(stdout, "\n"+absent+"\n")
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := io.WriteString(stdout, "\n"+begins+"\n"); err != nil {
		return err
	}
	go func() {
		_, _ = io.Copy(conn, stdin)
		_ = conn.Close()
	}()
	if _, err := io.Copy(stdout, conn); err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}
