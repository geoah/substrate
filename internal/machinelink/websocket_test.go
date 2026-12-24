package machinelink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
)

func TestMain(m *testing.M) {
	// The tests of an installation use this binary as the agent.
	if len(os.Args) > 1 && os.Args[1] == "agent" {
		if err := runTestAgent(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	pingAfter, pingWait = time.Second, 2*time.Second
	firstWait, longestWait = 10*time.Millisecond, 50*time.Millisecond
	replaceLook = 100 * time.Millisecond
	os.Exit(m.Run())
}

const testToken = "a-token-of-this-test"

// fakeServer accepts agents as the server does.
type fakeServer struct {
	*httptest.Server
	links chan machine.Link
	asked atomic.Int32
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	s := &fakeServer{links: make(chan machine.Link, 8)}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.asked.Add(1)
		if r.URL.Path != ConnectPath || r.Header.Get("Authorization") != "Bearer "+testToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		l, err := Accept(w, r)
		if err != nil {
			return
		}
		s.links <- l
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *fakeServer) link(t *testing.T) machine.Link {
	t.Helper()
	select {
	case l := <-s.links:
		t.Cleanup(func() { _ = l.Close() })
		return l
	case <-time.After(10 * time.Second):
		t.Fatal("no agent connected")
		return nil
	}
}

// agentHandler echoes at /echo, answers 3 MiB at /large, holds /wait until its
// caller gives up, does not read what /ignore gets, and has too much to say in
// the header of /header.
func agentHandler(ended chan<- struct{}) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+machine.PathInfo, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"protocol":1,"hostname":"example"}`)
	})
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(w, r.Body) })
	mux.HandleFunc("GET /large", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("0123456789abcdef"), 3<<16))
	})
	mux.HandleFunc("POST /ignore", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	mux.HandleFunc("GET /header", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Example", strings.Repeat("x", 2*maxResponseHeader))
	})
	mux.HandleFunc("GET /wait", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
		ended <- struct{}{}
	})
	return mux
}

func connect(t *testing.T, server string, handler http.Handler) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Connect(ctx, server, testToken, handler) }()
	stop = sync.OnceValue(func() error { cancel(); return <-done })
	t.Cleanup(func() { _ = stop() })
	return stop
}

func get(ctx context.Context, l machine.Link, path string) (string, error) {
	return send(ctx, l, http.MethodGet, path, "")
}

func send(ctx context.Context, l machine.Link, method, path, body string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, method, "https://machines.invalid"+path, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Transport: l}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("status %d: %s", resp.StatusCode, raw)
	}
	return string(raw), err
}

// checkLink proves what every Link promises, whatever carries it.
func checkLink(t *testing.T, l machine.Link, ended <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var calls sync.WaitGroup
	for i := range 50 {
		calls.Go(func() {
			body := strings.Repeat(fmt.Sprintf("call %d,", i), 4000)
			if got, err := send(ctx, l, http.MethodPost, "/echo", body); err != nil || got != body {
				t.Errorf("call %d: %d bytes, %v", i, len(got), err)
			}
		})
		calls.Go(func() {
			if got, err := get(ctx, l, "/large"); err != nil || len(got) != 3<<20 {
				t.Errorf("large answer %d: %d bytes, %v", i, len(got), err)
			}
		})
	}
	calls.Wait()

	one, giveUp := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(one, http.MethodGet, "https://machines.invalid/wait", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := l.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	giveUp()
	waitFor(t, ended, "the request that was given up goes on at the agent")
	if _, err := get(ctx, l, machine.PathInfo); err != nil {
		t.Errorf("after a request that was given up: %v", err)
	}
}

func waitFor(t *testing.T, c <-chan struct{}, otherwise string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(10 * time.Second):
		t.Fatal(otherwise)
	}
}

func TestAnAgentThatConnectsServesManyCalls(t *testing.T) {
	server, ended := newFakeServer(t), make(chan struct{}, 1)
	stop := connect(t, server.URL, agentHandler(ended))
	l := server.link(t)
	checkLink(t, l, ended)
	// Silence is no reason to end.
	time.Sleep(pingAfter + pingWait + pingAfter)
	if _, err := get(t.Context(), l, machine.PathInfo); err != nil {
		t.Errorf("after a silence: %v", err)
	}
	if err := stop(); err != nil {
		t.Errorf("Connect ended with %v", err)
	}
	waitFor(t, l.Done(), "the server does not see that the agent stopped")
}

func TestAnAgentComesBack(t *testing.T) {
	server := newFakeServer(t)
	connect(t, server.URL, agentHandler(nil))
	for range 3 {
		l := server.link(t)
		if _, err := get(t.Context(), l, machine.PathInfo); err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, l.Done(), "a closed link is not done")
	}
}

// A server that ends each connection at once is left alone for longer and
// longer. One that held a connection and restarts gets its machines back soon.
func TestOnlyAConnectionThatHeldEndsTheLongWaits(t *testing.T) {
	first, longest, held := firstWait, longestWait, steady
	t.Cleanup(func() { firstWait, longestWait, steady = first, longest, held })
	firstWait, longestWait, steady = 20*time.Millisecond, time.Minute, 200*time.Millisecond
	server := newFakeServer(t)
	connect(t, server.URL, agentHandler(nil))
	again := func(hold time.Duration) time.Duration {
		l := server.link(t)
		time.Sleep(hold)
		_ = l.Close()
		began := time.Now()
		server.links <- server.link(t)
		return time.Since(began)
	}
	var wait time.Duration
	for range 6 {
		wait = again(0)
	}
	if wait < 320*time.Millisecond {
		t.Errorf("after six short connections the agent waits %s", wait)
	}
	if wait = again(2 * steady); wait > 320*time.Millisecond {
		t.Errorf("after a connection that held the agent waits %s", wait)
	}
}

func TestATokenThatTheServerRefusesEndsTheAgent(t *testing.T) {
	server := newFakeServer(t)
	err := Connect(t.Context(), server.URL, "another-token", http.NotFoundHandler())
	if !errors.Is(err, ErrTokenRefused) || server.asked.Load() != 1 {
		t.Fatalf("%v after %d attempts", err, server.asked.Load())
	}
}

func TestOtherAnswersAreTriedAgain(t *testing.T) {
	var asked atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 4 {
			cancel()
		}
		http.Error(w, "starting", http.StatusBadGateway)
	}))
	defer server.Close()
	if err := Connect(ctx, server.URL, testToken, http.NotFoundHandler()); err != nil || asked.Load() < 4 {
		t.Fatalf("%v after %d attempts", err, asked.Load())
	}
}

// The log of an agent is all that says why it does not get in.
func TestTheServersReasonIsKept(t *testing.T) {
	for _, test := range []struct {
		status     int
		body, want string
	}{
		{http.StatusConflict, `{"error":{"code":"conflict","message":"another agent is connected"}}`, "the server answered 409: another agent is connected"},
		{http.StatusServiceUnavailable, `{"error":{"message":"the machine\n\u001b[2J is\u202e paused"}}`, "the server answered 503: the machine [2J is paused"},
		{http.StatusForbidden, `{"error":{"message":"no Bearer ` + testToken + ` here"}}`, "the server answered 403: no Bearer [token] here"},
		{http.StatusBadGateway, "<html>starting</html>", "the server answered 502 Bad Gateway"},
		{http.StatusBadGateway, `{"error":"starting"}`, "the server answered 502 Bad Gateway"},
		{http.StatusConflict, `{"error":{"message":"` + strings.Repeat("x", 2<<10) + `"}}`, "the server answered 409 Conflict"},
		{http.StatusUnauthorized, `{"error":{"message":"invalid machine token"}}`, ErrTokenRefused.Error() + " (the server says: invalid machine token)"},
		{http.StatusUnauthorized, "", ErrTokenRefused.Error()},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		}))
		address, err := connectAddress(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		_, err = dialServer(t.Context(), address, testToken)
		server.Close()
		if err == nil || err.Error() != test.want || errors.Is(err, ErrTokenRefused) != (test.status == http.StatusUnauthorized) {
			t.Errorf("%d %s:\n%v, want\n%s", test.status, test.body, err, test.want)
		}
	}
}

// A call that loses its connection says so, before its answer has begun and
// after. One that its caller gives up does not.
func TestACallThatLosesItsConnection(t *testing.T) {
	server := newFakeServer(t)
	asked := make(chan struct{}, 1)
	handler := http.NewServeMux()
	handler.HandleFunc("GET /silent", func(_ http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done()
	})
	handler.HandleFunc("GET /begun", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "begun")
		_ = http.NewResponseController(w).Flush()
		asked <- struct{}{}
		<-r.Context().Done()
	})
	for _, path := range []string{"/silent", "/begun"} {
		stop := connect(t, server.URL, handler)
		l := server.link(t)
		for _, cut := range []bool{false, true} {
			ctx, giveUp := context.WithCancel(t.Context())
			ended := make(chan error, 1)
			go func() {
				_, err := get(ctx, l, path)
				ended <- err
			}()
			waitFor(t, asked, "the call does not reach the agent")
			if cut {
				_ = stop()
			} else {
				giveUp()
			}
			err := <-ended
			giveUp()
			if err == nil || errors.Is(err, machine.ErrLost) != cut {
				t.Errorf("%s, connection cut %t: %v", path, cut, err)
			}
		}
	}
}

func TestAToolThatLosesItsConnectionSaysWhatThatMeans(t *testing.T) {
	server := newFakeServer(t)
	asked := make(chan struct{}, 1)
	stop := connect(t, server.URL, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&call)
		if call.Method == "tools/call" {
			asked <- struct{}{}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": map[string]any{"protocolVersion": "2025-11-25"}})
	}))
	client, err := mcp.NewClient(mcp.ClientConfig{
		URL: machine.URL("example"), Timeout: time.Minute,
		HTTPClient: &http.Client{Transport: machine.Transport(server.link(t), "example")},
	})
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := client.CallTool(t.Context(), "workspace_exec", nil)
		ended <- err
	}()
	waitFor(t, asked, "the call does not reach the agent")
	_ = stop()
	if err := <-ended; err == nil || err.Error() != machine.ErrCallLost.Error() {
		t.Errorf("the call ended with: %v", err)
	}
	if _, err := client.Discover(t.Context()); err == nil || err.Error() != machine.ErrLost.Error() {
		t.Errorf("the next question ended with: %v", err)
	}
}

func TestAPageInABrowserIsNoAgent(t *testing.T) {
	server := newFakeServer(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+ConnectPath, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"Authorization": "Bearer " + testToken, "Origin": server.URL, "Connection": "Upgrade", "Upgrade": "websocket",
		"Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
	} {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("answered %d", resp.StatusCode)
	}
}

func TestUnreadRequestsDoNotHoldUpOthers(t *testing.T) {
	server := newFakeServer(t)
	connect(t, server.URL, agentHandler(nil))
	l := server.link(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var calls sync.WaitGroup
	defer calls.Wait()
	unread, giveUp := context.WithCancel(ctx)
	defer giveUp()
	for range 8 {
		calls.Go(func() { _, _ = send(unread, l, http.MethodPost, "/ignore", strings.Repeat("x", 2<<20)) })
	}
	time.Sleep(500 * time.Millisecond)
	body := strings.Repeat("x", 100<<10)
	if got, err := send(ctx, l, http.MethodPost, "/echo", body); err != nil || got != body {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}

func TestAnAnswerHasALimitForItsHeader(t *testing.T) {
	server := newFakeServer(t)
	connect(t, server.URL, agentHandler(nil))
	l := server.link(t)
	if _, err := get(t.Context(), l, "/header"); err == nil {
		t.Error("a header of any size is taken")
	}
	// That may cost the connection, but not the agent.
	if _, err := get(t.Context(), l, machine.PathInfo); err != nil {
		if _, err = get(t.Context(), server.link(t), machine.PathInfo); err != nil {
			t.Errorf("afterwards: %v", err)
		}
	}
}

func TestUnreadAnswersDoNotHoldUpOthers(t *testing.T) {
	server := newFakeServer(t)
	connect(t, server.URL, agentHandler(nil))
	l := server.link(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for range 2 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://machines.invalid/large", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := l.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
	}
	time.Sleep(500 * time.Millisecond)
	if got, err := get(ctx, l, "/large"); err != nil || len(got) != 3<<20 {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}

// What the agent sends ahead stands before the reply to a ping, however slow
// the line is.
func TestAnAgentSendsLittleAhead(t *testing.T) {
	server := newFakeServer(t)
	line := newLine(t, server.Listener.Addr().String(), 0)
	const calls = 8
	asked, begin := make(chan struct{}, calls), make(chan struct{})
	connect(t, "http://"+line.address, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked <- struct{}{}
		<-begin
		_, _ = w.Write(make([]byte, 3<<20))
	}))
	l := server.link(t)
	var ended sync.WaitGroup
	defer ended.Wait()
	for range calls {
		ended.Go(func() { _, _ = get(t.Context(), l, "/") })
	}
	for range calls {
		waitFor(t, asked, "a call does not reach the agent")
	}
	line.stalled.Store(true)
	close(begin)
	waitFor(t, line.ended, "the agent does not give up")
	// HTTP/2's own 64 KiB, and some for the headers of the frames.
	if sent := line.swallowed.Load(); sent == 0 || sent > maxAnswers+64<<10+8<<10 {
		t.Errorf("the agent sent %d bytes that nobody took", sent)
	}
}

func TestALargeAnswerComesOverASlowLine(t *testing.T) {
	server := newFakeServer(t)
	line := newLine(t, server.Listener.Addr().String(), 300<<10)
	connect(t, "http://"+line.address, agentHandler(nil))
	l := server.link(t)
	if got, err := get(t.Context(), l, "/large"); err != nil || len(got) != 3<<20 {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}

// line passes bytes on between agents and a server until it is stalled. Then it
// swallows them, as a network that is gone does.
type line struct {
	address   string
	stalled   atomic.Bool
	swallowed atomic.Int64  // of the agents' bytes
	ended     chan struct{} // gets one when an agent closes a stalled connection
}

// newLine makes one that lets through this many bytes a second each way, or any
// number if it is 0.
func newLine(t *testing.T, target string, rate int) *line {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	l := &line{address: listener.Addr().String(), ended: make(chan struct{}, 8)}
	pass := func(to, from net.Conn, swallow func(n int), end func()) {
		buffer := make([]byte, 32<<10)
		free := time.Now() // when the line has passed on what it got
		for {
			n, err := from.Read(buffer)
			if l.stalled.Load() {
				swallow(n)
				if err != nil {
					end()
					return
				}
				continue
			}
			if err != nil {
				_ = to.Close()
				return
			}
			if rate > 0 {
				// A line that a busy computer woke late catches up. One that had
				// nothing to do has saved up no time.
				if now := time.Now(); free.Before(now.Add(-time.Second)) {
					free = now
				}
				free = free.Add(time.Duration(n) * time.Second / time.Duration(rate))
				time.Sleep(time.Until(free))
			}
			_, _ = to.Write(buffer[:n])
		}
	}
	go func() {
		for {
			agent, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", target)
			if err != nil {
				_ = agent.Close()
				continue
			}
			go pass(server, agent, func(n int) { l.swallowed.Add(int64(n)) }, func() { l.ended <- struct{}{} })
			go pass(agent, server, func(int) {}, func() {})
		}
	}()
	return l
}

func TestBothSidesNoticeADeadConnection(t *testing.T) {
	server, ended := newFakeServer(t), make(chan struct{}, 1)
	line := newLine(t, server.Listener.Addr().String(), 0)
	connect(t, "http://"+line.address, agentHandler(ended))
	l := server.link(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://machines.invalid/wait", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := l.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line.stalled.Store(true)
	waitFor(t, l.Done(), "the server does not notice")
	waitFor(t, ended, "the agent does not notice")
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Error("a call of a dead connection ended well")
	}
}

func TestTheServersAddress(t *testing.T) {
	for given, want := range map[string]string{
		"https://substrate.example.com":                    "wss://substrate.example.com" + ConnectPath,
		"https://substrate.example.com/":                   "wss://substrate.example.com" + ConnectPath,
		"https://substrate.example.com:8443" + ConnectPath: "wss://substrate.example.com:8443" + ConnectPath,
		"http://127.0.0.1:8080":                            "ws://127.0.0.1:8080" + ConnectPath,
		"http://localhost:8080":                            "ws://localhost:8080" + ConnectPath,
		"http://substrate.example.com":                     "",
		"https://user@substrate.example.com":               "",
		"substrate.example.com":                            "",
		"":                                                 "",
	} {
		got, err := connectAddress(given)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", given, got, err)
		}
	}
}
