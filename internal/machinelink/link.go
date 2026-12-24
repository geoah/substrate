// Package machinelink makes the channels between the server and the agents of
// its machines. Either the agent opens a WebSocket to the server (Connect and
// Accept), or the server signs in over SSH, installs the agent and reaches its
// Unix socket through that connection (Open).
//
// Both carry one HTTP/2 connection with the agent as its HTTP server. That
// gives many requests at a time over one channel, flow control, a request that
// ends on the machine when the server gives it up, and pings: they keep a proxy
// from closing a silent channel, and either side finds out that the other is
// gone. An intermediary only ever sees bytes, so it needs no HTTP/2 itself.
package machinelink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// A side that hears nothing for pingAfter asks, and gives the channel up when
// no answer comes within pingWait. Together they stay below the minute after
// which proxies end a silent connection. Tests shorten them.
var (
	pingAfter = 20 * time.Second
	pingWait  = 20 * time.Second
)

// maxFrame is the smallest that HTTP/2 allows. A frame is one message of a
// WebSocket, which has to be through within WriteByteTimeout, and a side that
// waits for the rest of one hears nothing. At a mebibyte, the usual size, both
// ended a connection over a slow line.
const maxFrame = 16 << 10

func http2Config() *http.HTTP2Config {
	return &http.HTTP2Config{
		SendPingTimeout: pingAfter, PingTimeout: pingWait, WriteByteTimeout: pingWait, MaxReadFrameSize: maxFrame,
	}
}

// Answers on their way stand in the buffers of the agent's kernel and of the
// proxies. The reply to a ping waits behind them, and Linux lets a writer go on
// only when a third of a full buffer has left. Both have to happen within
// pingWait, so the agent may send only this much that the server has not read.
// HTTP/2 adds 64 KiB to the first, and all of it gets through in time at
// 20 KiB a second. One answer may take less than all of them, so that one that
// nobody reads does not hold up the others. It is also the most that one answer
// gets through in a round trip.
const (
	maxAnswers = 256 << 10
	maxAnswer  = 128 << 10
)

// An agent's handler that leaves the body of a request unread must not hold up
// the other requests, so all of them together may have much more on the way
// than one. The first is the most that net/http documents. It needs no limit
// like maxAnswers: only some sixteen large requests at a time come to it.
const (
	maxUnread        = 4<<20 - 1
	maxUnreadRequest = 256 << 10
)

// maxResponseHeader is far more than an agent says about an answer. A machine
// that sends more costs the server no memory.
const maxResponseHeader = 64 << 10

// closingConn tells when a connection was closed. HTTP/2 closes it on every
// error.
type closingConn struct {
	net.Conn
	once sync.Once
	done chan struct{}
	also func() error // closes what carries the connection
}

func newClosingConn(conn net.Conn, also func() error) *closingConn {
	return &closingConn{Conn: conn, done: make(chan struct{}), also: also}
}

func (c *closingConn) Close() error {
	var err error
	c.once.Do(func() {
		close(c.done)
		if c.also != nil {
			// What carries the connection goes first: closing a channel of a
			// carrier that hangs would wait for it.
			err = c.also()
		}
		_ = c.Conn.Close()
	})
	return err
}

// link is the server's end of a channel.
type link struct {
	conn *closingConn
	http *http.ClientConn
}

var _ machine.Link = (*link)(nil)

// newLink takes conn over, also when it fails.
func newLink(ctx context.Context, conn net.Conn, also func() error) (*link, error) {
	closing := newClosingConn(conn, also)
	transport := &http.Transport{
		DialContext:            func(context.Context, string, string) (net.Conn, error) { return closing, nil },
		HTTP2:                  http2Config(),
		Protocols:              new(http.Protocols),
		MaxResponseHeaderBytes: maxResponseHeader,
	}
	transport.HTTP2.MaxReceiveBufferPerConnection = maxAnswers
	transport.HTTP2.MaxReceiveBufferPerStream = maxAnswer
	transport.Protocols.SetUnencryptedHTTP2(true)
	client, err := transport.NewClientConn(ctx, "http", "machine:80")
	if err != nil {
		_ = closing.Close()
		return nil, err
	}
	return &link{conn: closing, http: client}, nil
}

func (l *link) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.http.RoundTrip(r)
	if err != nil {
		return nil, l.lost(r.Context(), err)
	}
	resp.Body = &answer{ReadCloser: resp.Body, link: l, ctx: r.Context()}
	return resp, nil
}

// lost makes err a machine.ErrLost where the channel ended under a request.
// HTTP/2 tells its requests of an error just before it closes the connection,
// so that is waited for.
func (l *link) lost(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-l.conn.done:
		return fmt.Errorf("%w: %w", machine.ErrLost, err)
	case <-ctx.Done():
	case <-timer.C:
	}
	return err
}

// answer is the body of an answer, whose end may be lost as well.
type answer struct {
	io.ReadCloser
	link *link
	ctx  context.Context
}

func (a *answer) Read(p []byte) (int, error) {
	n, err := a.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = a.link.lost(a.ctx, err)
	}
	return n, err
}

func (l *link) Done() <-chan struct{} { return l.conn.done }

func (l *link) Close() error {
	err := l.conn.Close()
	_ = l.http.Close()
	return err
}

// info asks the agent about its machine.
func (l *link) info(ctx context.Context) (machine.Info, error) {
	var info machine.Info
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://machine"+machine.PathInfo, http.NoBody)
	if err != nil {
		return info, err
	}
	resp, err := l.RoundTrip(req)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return info, fmt.Errorf("the agent answered %d", resp.StatusCode)
	}
	return info, json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info)
}

// NewServer is the HTTP server that an agent serves its handler with, so that
// Links hold over its connections. It also takes HTTP/1.
func NewServer(handler http.Handler) *http.Server {
	srv := &http.Server{
		Handler: handler, HTTP2: http2Config(), Protocols: new(http.Protocols),
		// No limit for a whole request or a silent connection: a call lasts
		// minutes, and the pings end what is dead.
		ReadHeaderTimeout: 10 * time.Second,
	}
	srv.HTTP2.MaxReceiveBufferPerConnection = maxUnread
	srv.HTTP2.MaxReceiveBufferPerStream = maxUnreadRequest
	srv.Protocols.SetHTTP1(true)
	srv.Protocols.SetUnencryptedHTTP2(true)
	return srv
}

// serveConn serves the handler on one connection until it or ctx ends.
func serveConn(ctx context.Context, conn net.Conn, handler http.Handler) {
	closing := newClosingConn(conn, nil)
	end := context.AfterFunc(ctx, func() { _ = closing.Close() })
	defer end()
	defer closing.Close()
	srv := NewServer(handler)
	srv.Protocols.SetHTTP1(false)
	_ = srv.Serve(&oneConn{conn: closing})
}

// oneConn is a listener that hands out one connection and ends with it.
type oneConn struct {
	conn  *closingConn
	given bool
}

func (l *oneConn) Accept() (net.Conn, error) {
	if !l.given {
		l.given = true
		return l.conn, nil
	}
	<-l.conn.done
	return nil, net.ErrClosed
}

func (l *oneConn) Close() error   { return nil }
func (l *oneConn) Addr() net.Addr { return l.conn.LocalAddr() }

// Error is a failure in words for the owner. Err is the cause, for the log.
type Error struct {
	Text string
	Err  error
}

func (e *Error) Error() string { return e.Text }
func (e *Error) Unwrap() error { return e.Err }

func failed(err error, format string, args ...any) error {
	return &Error{Text: fmt.Sprintf(format, args...), Err: err}
}

// asError keeps an error that has words for the owner already.
func asError(err error, format string, args ...any) error {
	if e := new(Error); errors.As(err, &e) {
		return err
	}
	return failed(err, format, args...)
}
