package machinelink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/machine"
)

// ConnectPath is the server's route that takes an agent's connection.
const ConnectPath = "/api/v1/machines/connect"

// ErrTokenRefused is the end of Connect: the server does not know the token.
var ErrTokenRefused = errors.New("the server does not accept this machine's token. Make a new install command in the Console and run it here")

// Waits between two attempts of Connect. Tests shorten them.
var (
	firstWait   = time.Second
	longestWait = time.Minute
	// A connection that lasts this long shows that the server is there. One that
	// the server ends sooner does not: it may still be starting, or a copy of
	// this machine with the same token takes the connection away each time.
	steady = 10 * time.Second
)

// Accept takes the connection of an agent whose token the caller has checked.
// It has answered the request when it fails.
func Accept(w http.ResponseWriter, r *http.Request) (machine.Link, error) {
	upgrader := websocket.Upgrader{
		HandshakeTimeout: 10 * time.Second,
		// An agent names no origin. A page in a browser does.
		CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil, err
	}
	return newLink(context.WithoutCancel(r.Context()), &socketConn{Conn: conn}, nil)
}

// Connect keeps a connection to the server open and serves handler on it. It
// returns nil when ctx ends and an error when trying again cannot help.
// server is its address, with or without ConnectPath.
func Connect(ctx context.Context, server, token string, handler http.Handler) error {
	address, err := connectAddress(server)
	if err != nil {
		return err
	}
	wait := firstWait
	for {
		conn, err := dialServer(ctx, address, token)
		if err == nil {
			began := time.Now()
			slog.Info("connected to the server", "server", server)
			serveConn(ctx, conn, handler)
			err = errors.New("the connection ended")
			if time.Since(began) >= steady {
				wait = firstWait
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrTokenRefused) {
			return err
		}
		// Every machine of a server that restarts comes back at another moment.
		pause := wait/2 + rand.N(wait/2+1) //nolint:gosec // G404: only spreads attempts.
		slog.Warn("not connected to the server", "server", server, "error", err, "again", pause.Round(time.Second/10))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
		wait = min(2*wait, longestWait)
	}
}

func connectAddress(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the server's address must look like https://substrate.example.com")
	}
	switch u.Scheme {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		// The token and everything after it would be readable on the way.
		if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", errors.New("the server's address must begin with https://")
		}
		u.Scheme = "ws"
	default:
		return "", errors.New("the server's address must begin with https://")
	}
	if u.Path = strings.TrimRight(u.Path, "/"); u.Path == "" {
		u.Path = ConnectPath
	}
	return u.String(), nil
}

func dialServer(ctx context.Context, address, token string) (net.Conn, error) {
	dialer := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 30 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, address, http.Header{"Authorization": {"Bearer " + token}})
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err == nil {
		return &socketConn{Conn: conn}, nil
	}
	if errors.Is(err, websocket.ErrBadHandshake) && resp != nil {
		reason := refusalReason(resp.Body, token)
		switch {
		case resp.StatusCode == http.StatusUnauthorized && reason != "":
			return nil, fmt.Errorf("%w (the server says: %s)", ErrTokenRefused, reason)
		case resp.StatusCode == http.StatusUnauthorized:
			return nil, ErrTokenRefused
		case reason != "":
			return nil, fmt.Errorf("the server answered %d: %s", resp.StatusCode, reason)
		}
		return nil, errors.New("the server answered " + resp.Status)
	}
	return nil, err
}

// refusalReason is the message of the server's error as one line for the log,
// "" where the answer is not the server's, as a proxy's page is not.
func refusalReason(body io.Reader, token string) string {
	raw, _ := io.ReadAll(io.LimitReader(body, 1<<10))
	var answer struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &answer) != nil {
		return ""
	}
	// What stands before the server may repeat the header it was sent.
	text := answer.Error.Message
	if token != "" {
		text = strings.ReplaceAll(text, token, "[token]")
	}
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
}

// socketConn is the stream of a WebSocket's binary messages.
type socketConn struct {
	*websocket.Conn
	message io.Reader
}

func (c *socketConn) Read(p []byte) (int, error) {
	for {
		if c.message == nil {
			_, message, err := c.NextReader()
			if err != nil {
				return 0, err
			}
			c.message = message
		}
		n, err := c.message.Read(p)
		if errors.Is(err, io.EOF) {
			c.message, err = nil, nil
		}
		if n > 0 || err != nil {
			return n, err
		}
	}
}

func (c *socketConn) Write(p []byte) (int, error) {
	if err := c.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *socketConn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}
