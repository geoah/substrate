package runner

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/sandbox"
	"github.com/geoah/substrate/internal/sandboxtest"
)

func TestPackageHosts(t *testing.T) {
	for raw, want := range map[string]struct {
		hosts      []string
		restricted bool
	}{
		"":                                 {nil, false},
		"  ":                               {nil, false},
		"pypi.org, files.pythonhosted.org": {pypiHosts, true},
		// A list that names nothing is a mistake, not a request for every host.
		",": {nil, true},
	} {
		t.Setenv(PackageHostsVar, raw)
		if hosts, restricted := packageHosts(); !slices.Equal(hosts, want.hosts) || restricted != want.restricted {
			t.Errorf("%q: %v, %t", raw, hosts, restricted)
		}
		p := provisionPolicy("/work", "/cache")
		if p.ProxyOnly != want.restricted || !slices.Equal(p.Hosts, want.hosts) {
			t.Errorf("%q: policy %t, %v", raw, p.ProxyOnly, p.Hosts)
		}
	}
}

func TestOtherPackageHosts(t *testing.T) {
	block := func(lines string) string {
		return "# /// script\n# " + strings.ReplaceAll(lines, "\n", "\n# ") + "\n# ///\n"
	}
	for source, want := range map[string][]string{
		"URL = 'https://api.example.com'":                                                                                                     nil,
		block(`dependencies = ["requests==2.34.2"]`):                                                                                          nil,
		block(`dependencies = ["x @ https://files.pythonhosted.org/x-1-py3-none-any.whl"]`):                                                   nil,
		block(`dependencies = ["x @ https://reader:hunter2@Packages.example.com:8443/x.whl"]`):                                                {"packages.example.com"},
		block(`dependencies = ["x @ git+https://git.example.com/x", "y @ git+ssh://git@git.example.com/y"]`):                                  {"git.example.com"},
		block("dependencies = []\n[[tool.uv.index]]\nurl = 'https://a.example.com/simple'\n[tool.uv]\nfind-links = ['HTTP://b.example.com']"): {"a.example.com", "b.example.com"},
		block(`dependencies = ["x @ file:///tmp/x.whl"]`):                                                                                     {"local files"},
		block(`dependencies = ["x @ http://[2001:db8::1]:80/x.whl"]`):                                                                         {"[2001:db8::1]:80"},
	} {
		if got := OtherPackageHosts(source); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", source, got, want)
		}
	}
}

// Real uv, a real index and the real proxy: a listed host serves the wheel,
// and an unlisted one is never contacted, whichever way the block names it.
func TestUVInstallsOnlyFromListedHosts(t *testing.T) {
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	r := New()
	if err := r.sandbox.EgressConfinable(true); err != nil {
		sandboxtest.Unavailablef(t, "%v", err)
	}
	// The index is on loopback, which the proxy refuses unless it is listed.
	t.Setenv(sandbox.EgressAllowVar, "127.0.0.1")
	var wheel bytes.Buffer
	z := zip.NewWriter(&wheel)
	for name, data := range map[string]string{
		"fixture-1.dist-info/METADATA": "Metadata-Version: 2.1\nName: fixture\nVersion: 1\n",
		"fixture-1.dist-info/WHEEL":    "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
		"fixture-1.dist-info/RECORD":   "fixture-1.dist-info/METADATA,,\nfixture-1.dist-info/WHEEL,,\nfixture-1.dist-info/RECORD,,\n",
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	const file = "fixture-1-py3-none-any.whl"
	var requests atomic.Int64
	index := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if strings.HasSuffix(req.URL.Path, file) {
			_, _ = w.Write(wheel.Bytes())
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<a href="/%s">%s</a>`, file, file)
	}))
	defer index.Close()
	_, port, err := net.SplitHostPort(index.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	base := "http://localhost:" + port
	python, err := pythonInterpreter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, block := range map[string]string{
		"direct URL": "# /// script\n# dependencies = [\"fixture @ " + base + "/" + file + "\"]\n# ///",
		"index": "# /// script\n# dependencies = [\"fixture\"]\n# [[tool.uv.index]]\n# url = \"" + base +
			"/simple\"\n# default = true\n# ///",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(PackageHostsVar, strings.Join(pypiHosts, ","))
			requests.Store(0)
			if _, err := r.provisionUV(t.Context(), "", t.TempDir(), block, python, 0); !errors.Is(err, ErrPackageHosts) {
				t.Fatalf("an unlisted host: %v", err)
			}
			if n := requests.Load(); n != 0 {
				t.Fatalf("an unlisted host was asked %d times", n)
			}
			t.Setenv(PackageHostsVar, "localhost")
			dir, err := r.provisionUV(t.Context(), "", t.TempDir(), block, python, 0)
			if err != nil {
				t.Fatal(err)
			}
			installed, err := filepath.Glob(filepath.Join(dir, "venv", "lib", "python*", "site-packages", "fixture-1.dist-info"))
			if err != nil || len(installed) != 1 {
				t.Fatalf("not installed: %v, %v", installed, err)
			}
		})
	}
}

// A list that cannot be held refuses the install: running it open would be
// the opposite of what the operator set.
func TestPackageHostsNeedTheSandbox(t *testing.T) {
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	r := &Runner{sandbox: sandbox.New(sandbox.ModeOff)}
	python, err := pythonInterpreter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(PackageHostsVar, "pypi.org")
	if _, err := r.provisionUV(t.Context(), "", t.TempDir(), emptyScript, python, 0); err == nil || !strings.Contains(err.Error(), PackageHostsVar) {
		t.Fatalf("an unenforceable list: %v", err)
	}
}
