package machinelink

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// The other tests have no proxy that knows WebSockets. This one goes through a
// real one in a container, with the pauses of production.
func TestConnectThroughAProxy(t *testing.T) {
	proxy, backend, container := os.Getenv("SUBSTRATE_TEST_PROXY_URL"), os.Getenv("SUBSTRATE_TEST_PROXY_BACKEND"), os.Getenv("SUBSTRATE_TEST_PROXY_CONTAINER")
	if proxy == "" || backend == "" || container == "" {
		t.Skip("set SUBSTRATE_TEST_PROXY_URL to a proxy on this computer, SUBSTRATE_TEST_PROXY_CONTAINER to its container and SUBSTRATE_TEST_PROXY_BACKEND to the local address that it passes everything to")
	}
	defer func(after, wait time.Duration) { pingAfter, pingWait = after, wait }(pingAfter, pingWait)
	pingAfter, pingWait = 20*time.Second, 20*time.Second
	server := newFakeServer(t)
	listen := func() *httptest.Server {
		t.Helper()
		listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", backend)
		if err != nil {
			t.Fatal(err)
		}
		s := &httptest.Server{Listener: listener, Config: &http.Server{Handler: server.Config.Handler, ReadHeaderTimeout: time.Minute}}
		s.Start()
		return s
	}
	first := listen()
	ended := make(chan struct{}, 1)
	connect(t, proxy, agentHandler(ended))
	l := server.link(t)
	checkLink(t, l, ended)

	silence := 75 * time.Second
	time.Sleep(silence)
	if _, err := get(t.Context(), l, machine.PathInfo); err != nil {
		t.Errorf("after %s of silence: %v", silence, err)
	}

	if out, err := exec.CommandContext(t.Context(), "docker", "restart", container).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	waitFor(t, l.Done(), "the server does not notice that the proxy went away")
	l = server.link(t)
	checkLink(t, l, ended)

	// The server restarts: its connections end with it.
	first.Listener.Close()
	_ = l.Close()
	time.Sleep(time.Second)
	defer listen().Close()
	checkLink(t, server.link(t), ended)
}
