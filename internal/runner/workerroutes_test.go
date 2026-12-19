package runner

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/sandbox"
)

func TestWorkerRoutePins(t *testing.T) {
	s := Spec{Repository: workerB, Function: "~/tasks/relay", Source: "pass", Modules: map[string]string{"lib.py": "pass"}, Network: []string{"localhost", "127.0.0.1"}}
	id := WorkerRouteID(s)
	const alias = "10.0.0.1:8080"
	entry := id + "=" + alias
	for _, bad := range []string{entry + "," + entry, "a=web", strings.ToUpper(id) + "=web", id + "=8.8.8.8:443", id + "=10.0.0.1:0", id + "=unix:/tmp/test", id + "=tls:10.0.0.1", id + "=tls:*.example.com", id + "=localhost:80", id + "=169.254.169.254:80"} {
		if _, err := parseWorkerRoutes(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	routes, err := parseWorkerRoutes(entry)
	if err != nil {
		t.Fatal(err)
	}
	got, err := routes.route(s)
	if err != nil || got.Alias != alias || got.Socket != "/run/relays/"+id+".sock" || got.PublicWeb {
		t.Fatal(got, err)
	}
	for _, change := range []func(*Spec){
		func(v *Spec) { v.Repository = workerA }, func(v *Spec) { v.Function += "x" }, func(v *Spec) { v.Source += "\n" },
		func(v *Spec) { v.Modules = nil }, func(v *Spec) { v.Network = []string{alias} }, func(v *Spec) { v.Beeper = true },
	} {
		v := s
		change(&v)
		if grant, err := routes.route(v); err != nil || grant != (sandbox.WorkerRoute{}) {
			t.Fatal("grant survived change", grant, err)
		}
	}
	s.Network = []string{"example.com"}
	tls, err := parseWorkerRoutes(WorkerRouteID(s) + "=tls:example.com")
	if err != nil {
		t.Fatal(err)
	}
	if route, err := tls.route(s); err != nil || route.TLSHost != "example.com" {
		t.Fatal(route, err)
	}
	for _, target := range []string{alias, "web", "tls:other.example.com"} {
		s.Network = []string{"example.com"}
		if _, err := (workerRoutes{WorkerRouteID(s): target}).route(s); err == nil {
			t.Fatal("undeclared destination granted")
		}
	}
}

// The test driver owns these Unix sockets. The supervisor has a read-only
// mount, and each confined body can see only its own loopback listener.
func workerRouteFixtures() []Spec {
	const source = `
import urllib.request, urllib.error, socket, http.client, os
def main(input, host):
    address = "10.0.0.1:23373"
    try:
        result = urllib.request.urlopen("http://"+address+"/v1/info",timeout=2).read()
    except urllib.error.HTTPError as e:
        return {"output": e.code}
    assert result == b"accepted"
    try:
        os.listdir("/run/relays")
    except PermissionError:
        pass
    else:
        raise RuntimeError("relay mount exposed")
    for url in ["http://10.0.0.2:23373/v1/info","http://10.0.0.1:23374/v1/info"]:
        try:
            urllib.request.urlopen(url,timeout=2)
        except OSError:
            continue
        raise RuntimeError("wrong target accepted")
    client = http.client.HTTPConnection(address,timeout=2)
    client.request("POST","/v1/chats/one/messages",body=b"fixture")
    status = client.getresponse().status
    if input["args"] == "sync":
        assert status == 403
        return {"output":"sync"}
    assert status == 200
    with socket.socket() as sock:
        sock.settimeout(2)
        sock.connect(("10.0.0.1",23373))
        sock.sendall(b"GET /v1/ws HTTP/1.1\r\nHost: 10.0.0.1:23373\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
        assert sock.makefile("rb").readline().startswith(b"HTTP/1.1 101")
    return {"output":"relay"}
`
	relay := Spec{Repository: workerB, Function: "~/tasks/relay", Runtime: "python", Source: source, Network: []string{"10.0.0.1:23373"}}
	sync := relay
	sync.Function = "providers.substrate.reamde.dev/beeper/messagessync"
	sync.Beeper = true
	sync.Network = []string{"localhost", "127.0.0.1"}
	web := Spec{Repository: workerB, Function: "~/tasks/fetch", Runtime: "python", Network: []string{"0.0.0.0/0", "::/0"}, Source: `
import urllib.request, urllib.error
def main(input,host):
    for address in ("control.example.com:443","private.example.com:443","192.31.196.251:443","provider.example.com:8000"):
        try:
            urllib.request.urlopen("http://"+address+"/",timeout=2)
        except urllib.error.HTTPError as e:
            assert e.code in (403,502)
        else:
            raise RuntimeError("protected address or port accepted")
    try:
        return {"output":urllib.request.urlopen("http://provider.example.com:443/",timeout=2).read().decode()}
    except urllib.error.HTTPError as e:
        return {"output":e.code}
`}
	return []Spec{relay, sync, web}
}

func TestWorkerRouteFixture(t *testing.T) {
	if os.Getenv("SUBSTRATE_TEST_WORKER_PINS") != "1" {
		t.Skip("run mise run test:workers")
	}
	specs := workerRouteFixtures()
	fmt.Printf("routes=%s=10.0.0.1:23373,%s=10.0.0.1:23373,%s=web\n", WorkerRouteID(specs[0]), WorkerRouteID(specs[1]), WorkerRouteID(specs[2]))
}

func testWorkerRoutes(t *testing.T, w *Worker) {
	for i, s := range workerRouteFixtures() {
		name := []string{"relay", "sync", "web"}[i]
		t.Run(name, func(t *testing.T) {
			var network, address string
			want := name
			if name == "web" {
				network, address = "tcp4", "0.0.0.0:443"
				want = "accepted"
			} else {
				network, address = "unix", "/run/relays/"+WorkerRouteID(s)+".sock"
			}
			ln, err := net.Listen(network, address)
			if err != nil {
				t.Fatal(err)
			}
			srv := &http.Server{ReadHeaderTimeout: 3 * time.Second, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if name == "web" && (r.Host != "provider.example.com:443" || r.Context().Value(http.LocalAddrContextKey).(net.Addr).String() != "192.31.196.251:443") ||
					name != "web" && r.Host != "10.0.0.1:23373" || name == "sync" && (r.Method != http.MethodGet || r.URL.Path != "/v1/info") {
					t.Error("unexpected upstream request", r.Host, r.URL)
					rw.WriteHeader(http.StatusForbidden)
					return
				}
				if r.URL.Path == "/v1/ws" {
					rw.Header().Set("Connection", "Upgrade")
					rw.Header().Set("Upgrade", "websocket")
					rw.WriteHeader(http.StatusSwitchingProtocols)
					return
				}
				_, _ = io.WriteString(rw, "accepted")
			})}
			go func() { _ = srv.Serve(ln) }()
			defer srv.Close()
			check := func(spec Spec, expected any) {
				t.Helper()
				res, err := w.Invoke(t.Context(), spec, Input{Mode: ModeCall, Args: name}, nil)
				if err != nil || fmt.Sprint(res.Output) != fmt.Sprint(expected) {
					t.Fatalf("want %v got %+v %v", expected, res, err)
				}
			}
			check(s, want)
			other := s
			other.Source += "\n"
			check(other, 403)
			other = s
			other.Repository = workerA
			check(other, 403)
			if name != "web" {
				_ = srv.Close()
				check(s, 502)
			}
		})
	}
}
