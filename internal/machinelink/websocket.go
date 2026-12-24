package machinelink

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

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
		began := time.Now()
		conn, err := dialServer(ctx, address, token)
		if err == nil {
			slog.Info("connected to the server", "server", server)
			serveConn(ctx, conn, handler)
			err = errors.New("the connection ended")
		}
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrTokenRefused) {
			return err
		}
		// A connection that held shows that the server is there.
		if time.Since(began) > longestWait {
			wait = firstWait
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
		_ = resp.Body.Close()
	}
	if err == nil {
		return &socketConn{Conn: conn}, nil
	}
	if errors.Is(err, websocket.ErrBadHandshake) && resp != nil {
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, ErrTokenRefused
		}
		return nil, errors.New("the server answered " + resp.Status)
	}
	return nil, err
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
