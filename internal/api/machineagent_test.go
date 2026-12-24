package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/geoah/substrate/internal/machine"
)

const agentServer = "https://substrate.example.com"

// agentBuilds is a folder with a build for two systems.
func agentBuilds(t *testing.T) (*machine.Programs, map[string]string) {
	t.Helper()
	dir, sums := t.TempDir(), map[string]string{}
	for _, system := range []string{"linux-amd64", "linux-arm64"} {
		path := filepath.Join(dir, system, machine.ProgramName)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		content := []byte("#!/bin/sh\n# the agent for " + system + "\n")
		if err := os.WriteFile(path, content, 0o755); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(content)
		sums[system] = hex.EncodeToString(sum[:])
	}
	return machine.NewPrograms(dir), sums
}

func getAgent(t *testing.T, cfg Config, path string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	cfg.Service = &stubService{}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://evil.example.net"+path, nil)
	r.Header = header
	w := httptest.NewRecorder()
	New(cfg).ServeHTTP(w, r)
	return w
}

func TestAMachineDownloadsTheAgentWithoutAToken(t *testing.T) {
	programs, sums := agentBuilds(t)
	cfg := Config{PublicURL: agentServer, AgentPrograms: programs}
	program := getAgent(t, cfg, "/agent/linux-arm64/substrate-sandbox", nil)
	sum := sha256.Sum256(program.Body.Bytes())
	etag := `"` + sums["linux-arm64"] + `"`
	if program.Code != http.StatusOK || hex.EncodeToString(sum[:]) != sums["linux-arm64"] || program.Header().Get("ETag") != etag ||
		program.Header().Get("Cache-Control") != "no-cache" || program.Header().Get("Content-Length") == "" {
		t.Fatalf("%d %v", program.Code, program.Header())
	}
	if again := getAgent(t, cfg, "/agent/linux-arm64/substrate-sandbox", http.Header{"If-None-Match": {etag}}); again.Code != http.StatusNotModified {
		t.Errorf("an unchanged program answers %d", again.Code)
	}
	if got := getAgent(t, cfg, "/agent/linux-amd64/substrate-sandbox.sha256", nil).Body.String(); got != sums["linux-amd64"]+"  substrate-sandbox\n" {
		t.Errorf("the hash is %q", got)
	}
	for _, path := range []string{"/agent/linux-riscv64/substrate-sandbox", "/agent/linux-riscv64/substrate-sandbox.sha256"} {
		w := getAgent(t, cfg, path, nil)
		wantErrorCode(t, w, http.StatusNotFound, codeNotFound)
		if !strings.Contains(w.Body.String(), "This server has no agent program for linux/riscv64.") {
			t.Errorf("%s: %s", path, w.Body)
		}
	}
	wantErrorCode(t, getAgent(t, Config{}, "/agent/linux-arm64/substrate-sandbox", nil), http.StatusNotFound, codeNotFound)
}

// Whoever makes a request chooses its Host. A machine sends its token to the
// address in the script, so that address is the configured one or none.
func TestTheInstallScriptNamesOnlyTheConfiguredAddress(t *testing.T) {
	programs, sums := agentBuilds(t)
	w := getAgent(t, Config{PublicURL: agentServer + "/", AgentPrograms: programs}, "/agent/install.sh", http.Header{"X-Forwarded-Host": {"evil.example.net"}})
	script := w.Body.String()
	if w.Code != http.StatusOK || !strings.HasPrefix(script, "#!/bin/sh\n") {
		t.Fatalf("%d %.80q", w.Code, script)
	}
	for _, line := range []string{
		"\nserver='" + agentServer + "'\n", "\nversion='dev'\n",
		"\nprograms='linux-amd64=" + sums["linux-amd64"] + " linux-arm64=" + sums["linux-arm64"] + "'\n",
	} {
		if !strings.Contains(script, line) {
			t.Errorf("the script lacks %q", line)
		}
	}
	if strings.Contains(script, "evil") {
		t.Error("the script names the address of the request")
	}

	for _, address := range []string{"", "https://a.example.com'; touch /tmp/x; '"} {
		w := getAgent(t, Config{PublicURL: address, AgentPrograms: programs}, "/agent/install.sh", nil)
		out, err := exec.CommandContext(t.Context(), "sh", "-c", w.Body.String()).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "SUBSTRATE_PUBLIC_URL") {
			t.Errorf("with the address %q the script says %q (%v)", address, out, err)
		}
	}
}

// agentHome is the home of a user on an invented machine. The script finds
// only the programs there that the test gave the machine: the usual ones of a
// system, and stand-ins that answer for the machine, for systemd and for curl.
type agentHome struct {
	home, bin, script string
}

var agentStandIns = map[string]string{
	"uname": `case $1 in -s) echo Linux ;; -m) echo "${MACHINE:-aarch64}" ;; esac`,
	"id":    `case $1 in -u) echo "${AS:-1000}" ;; *) echo ana ;; esac`,
	"git":   `echo "git version ${GIT:-2.39.5}"`,
	// The server's answer, from a file: https://…/agent/linux-arm64/… .
	"curl":      `for url; do :; done; cat "$SERVED/${url#*/agent/}"`,
	"loginctl":  `echo "loginctl $*" >>"$HOME/said"`,
	"useradd":   `echo "useradd $*" >>"$HOME/said"`,
	"usermod":   `:`,
	"userdel":   `echo "userdel $*" >>"$HOME/said"`,
	"chown":     `:`,
	"systemctl": `echo "$*" >>"$HOME/systemctl"; case $* in *ExecMainStatus*) echo "ExecMainStatus=${EXIT:-0}" ;; *is-active*) [ "${EXIT:-0}" = 0 ] ;; esac`,
}

func newAgentHome(t *testing.T) *agentHome {
	t.Helper()
	programs, _ := agentBuilds(t)
	served := t.TempDir()
	for _, system := range programs.Systems() {
		w := getAgent(t, Config{AgentPrograms: programs}, "/agent/"+system+"/substrate-sandbox", nil)
		path := filepath.Join(served, system, machine.ProgramName)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, w.Body.Bytes(), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	a := &agentHome{home: t.TempDir(), bin: t.TempDir()}
	a.script = getAgent(t, Config{PublicURL: agentServer, AgentPrograms: programs}, "/agent/install.sh", nil).Body.String()
	for name, body := range agentStandIns {
		if err := os.WriteFile(filepath.Join(a.bin, name), []byte("#!/bin/sh\nSERVED='"+served+"'\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"cat", "chmod", "cut", "grep", "mkdir", "mktemp", "mv", "readlink", "rm", "rmdir", "sleep", "sha256sum", "shasum"} {
		if path, err := exec.LookPath(name); err == nil {
			if err := os.Symlink(path, filepath.Join(a.bin, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return a
}

// says runs the script and wants these words, with a status that goes with ok.
func (a *agentHome) says(t *testing.T, ok bool, want, script string, env []string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/bin/sh", append([]string{"-s", "--"}, args...)...)
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append([]string{"HOME=" + a.home, "PATH=" + a.bin}, env...)
	// Without a session of its own the script could ask whoever runs the tests.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	if (err == nil) != ok || !strings.Contains(string(out), want) {
		t.Fatalf("%v %v says %q (%v), want %q", env, args, out, err, want)
	}
	if strings.Contains(string(out), "made-up") {
		t.Errorf("the output has the token: %s", out)
	}
}

func TestTheScriptInstallsUpdatesAndRemovesTheAgent(t *testing.T) {
	a := newAgentHome(t)
	folder := filepath.Join(a.home, ".local/share/substrate-agent")
	program := filepath.Join(folder, "bin/substrate-sandbox")

	a.says(t, true, "for "+agentServer, a.script, []string{"SUBSTRATE_AGENT_TOKEN=sbm_a.b.made-up-1", "HTTPS_PROXY=http://proxy.example.com:3128"})
	for name, want := range map[string]string{
		"token": "sbm_a.b.made-up-1", "server": agentServer + " sbm_a.b", "environment": `HTTPS_PROXY="http://proxy.example.com:3128"`,
	} {
		got, err := os.ReadFile(filepath.Join(folder, name))
		info, statErr := os.Stat(filepath.Join(folder, name))
		if err := errors.Join(err, statErr); err != nil {
			t.Fatal(err)
		}
		if strings.TrimRight(string(got), "\n") != want || info.Mode().Perm() != 0o600 {
			t.Errorf("%s holds %q with mode %v", name, got, info.Mode())
		}
	}
	if err := os.WriteFile(program, []byte("an older one"), 0o700); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "for "+agentServer, a.script, nil)
	if got, err := os.ReadFile(program); err != nil || !strings.Contains(string(got), "the agent for linux-arm64") {
		t.Errorf("an update leaves %q (%v)", got, err)
	}

	// An agent never goes over to another server or another machine there.
	a.says(t, true, "for "+agentServer, a.script, nil, "--token", "sbm_a.b.made-up-2")
	a.says(t, false, "belongs to another machine in the Console", a.script, nil, "--token=sbm_a.c.made-up-3")
	a.says(t, false, "belongs to "+agentServer, strings.ReplaceAll(a.script, agentServer, "https://other.example.com"), nil)
	a.says(t, true, "substrate-agent@second", a.script, nil, "--token", "sbm_a.c.made-up-3", "--name", "second")

	draft := filepath.Join(folder, "state/environments/e/tasks/wt-1")
	if err := os.MkdirAll(draft, 0o700); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "because they hold drafts: 1", a.script, nil, "--uninstall")
	if _, err := os.Stat(draft); err != nil {
		t.Fatalf("the draft is gone: %v", err)
	}
	for _, path := range []string{program, filepath.Join(folder, "token")} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there (%v)", path, err)
		}
	}
	if err := os.Remove(draft); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "removed", a.script, nil, "--uninstall")
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder is still there (%v)", err)
	}
	a.says(t, false, "There is no such agent here", a.script, nil, "--uninstall")
	if _, err := os.Stat(folder + "@second/bin/substrate-sandbox"); err != nil {
		t.Errorf("the second agent went with the first: %v", err)
	}
}

// Root installs for a user that never signs in. The limits of commands that run
// directly on the machine come from that user's own systemd.
func TestTheScriptGivesTheUserOfRootASystemdOfItsOwn(t *testing.T) {
	a := newAgentHome(t)
	for _, place := range []string{"/var/lib/", "/usr/local/bin/", "/etc/systemd/", "/run/systemd/", "/run/user/"} {
		a.script = strings.ReplaceAll(a.script, place, a.home+place)
	}
	a.script = strings.ReplaceAll(a.script, "program=/usr/local/bin", "program="+a.home+"/usr/local/bin")
	if err := os.MkdirAll(filepath.Join(a.home, "run/systemd/system"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "The agent runs", a.script, []string{"AS=0"}, "--token", "sbm_a.b.made-up")
	a.says(t, true, "removed", a.script, []string{"AS=0"}, "--uninstall")
	said, err := os.ReadFile(filepath.Join(a.home, "said"))
	if err != nil {
		t.Fatal(err)
	}
	at := 0
	for _, want := range []string{"loginctl enable-linger substrate-agent", "loginctl disable-linger substrate-agent", "loginctl terminate-user substrate-agent", "userdel substrate-agent"} {
		i := strings.Index(string(said)[at:], want+"\n")
		if i < 0 {
			t.Fatalf("%q does not come in its turn in:\n%s", want, said)
		}
		at += i
	}
}

func TestTheScriptSaysWhyItInstallsNothing(t *testing.T) {
	a := newAgentHome(t)
	token := []string{"--token", "sbm_a.b.made-up"}
	a.says(t, false, "This needs the token", a.script, nil)
	a.says(t, false, "characters that no token has", a.script, nil, "--token", "sbm_a.b.c;made")
	a.says(t, false, "no agent program for linux/riscv64", a.script, []string{"MACHINE=riscv64"}, token...)
	a.says(t, false, "needs Git 2.34 or newer. This machine has 2.30.2", a.script, []string{"GIT=2.30.2"}, token...)
	a.says(t, false, "A name has only", a.script, nil, "--name", "../x")
	wrong := regexp.MustCompile(`linux-arm64=[0-9a-f]+`).ReplaceAllString(a.script, "linux-arm64="+strings.Repeat("0", 64))
	a.says(t, false, "The program is not what the server announced", wrong, nil, token...)
	left, err := filepath.Glob(filepath.Join(a.home, ".local/share/substrate-agent/bin/*"))
	hidden, _ := filepath.Glob(filepath.Join(a.home, ".local/share/substrate-agent/bin/.s*"))
	if err != nil || len(left)+len(hidden) != 0 {
		t.Errorf("a refused program stays: %v %v", left, hidden)
	}
	if err := os.Remove(filepath.Join(a.bin, "git")); err != nil {
		t.Fatal(err)
	}
	a.says(t, false, "This machine lacks: git", a.script, nil, token...)

	// A download that was cut short does nothing at all.
	b := newAgentHome(t)
	b.says(t, true, "", b.script[:strings.LastIndex(b.script, "main \"$@\"")], nil, token...)
	if entries, err := os.ReadDir(b.home); err != nil || len(entries) != 0 {
		t.Errorf("half a script left %v (%v)", entries, err)
	}
}
