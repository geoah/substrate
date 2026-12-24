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
	"github.com/geoah/substrate/internal/tmpfstest"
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

// agentHome is an invented machine with one user. The script finds only the
// programs there that the test gave the machine: the usual ones of a system, and
// stand-ins that answer for the machine, for systemd and for curl. Where it
// names a folder of the system it gets one below root, and its terminal is the
// file answer there, if a test writes one.
type agentHome struct {
	root, home, bin, script string
}

var agentStandIns = map[string]string{
	"uname": `case $1 in -s) echo Linux ;; -m) echo "${MACHINE:-aarch64}" ;; esac`,
	"id": `case $1 in
-u) echo "${AS:-1000}" ;;
-un) echo ana ;;
-nG) cat "$ROOT/groups" ;;
*) [ -e "$ROOT/groups" ] ;;
esac`,
	"useradd": `echo substrate-agent >"$ROOT/groups"`,
	"usermod": `echo "substrate-agent docker" >"$ROOT/groups"`,
	"userdel": `echo "userdel $*" >>"$ROOT/log"; rm "$ROOT/groups"`,
	"chown":   `echo "chown $*" >>"$ROOT/log"`,
	"git":     `echo "git version ${GIT:-2.39.5}"`,
	// The server's answer, from a file: https://…/agent/linux-arm64/… .
	"curl":     `for url; do :; done; cat "$ROOT/served/${url#*/agent/}"`,
	"loginctl": `echo "loginctl $*" >>"$ROOT/log"`,
	"sleep":    `:`,
	"stty":     `:`,
	// A service runs while its file is in active. NOSTART is what a program
	// says that does not stay up.
	"systemctl": `echo "$*" >>"$ROOT/log"
if [ "$1" = --user ] && [ "$XDG_RUNTIME_DIR" != /run/user/1000 ]; then exit 1; fi
for unit; do :; done
active="$ROOT/active/$unit"
case " $* " in
*" ${FAIL:-nothing} "*) exit 1 ;;
*" restart "*)
  rm -f "$active"
  program=$(grep ^ExecStart= "$(cat "$ROOT/units")/$unit") && program=${program#*=} && program=${program%% *}
  case $program in %h/*) program=$HOME/${program#%h/} ;; esac
  if [ "${EXIT:-0}" = 0 ] && ! grep -q "${NOSTART:-nothing}" "$program"; then : >"$active"; fi
  ;;
*" stop "*) rm -f "$active" ;;
*" is-active "*) [ -e "$active" ] ;;
*" ExecMainStatus "*) echo "ExecMainStatus=${EXIT:-0}" ;;
*" ActiveState "*) if [ -e "$active" ]; then echo ActiveState=active; else echo ActiveState=inactive; fi ;;
esac`,
}

func newAgentHome(t *testing.T) *agentHome {
	t.Helper()
	programs, _ := agentBuilds(t)
	dir := tmpfstest.ProgramDir(t)
	a := &agentHome{root: filepath.Join(dir, "root"), home: filepath.Join(dir, "home"), bin: filepath.Join(dir, "bin")}
	for _, dir := range []string{a.home, a.bin} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"active", "etc", "run/systemd/system", "usr/local/bin", "usr/sbin", "var/lib/systemd/linger"} {
		if err := os.MkdirAll(filepath.Join(a.root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a.write(t, filepath.Join(a.root, "etc/group"), "root:x:0:\n")
	a.write(t, filepath.Join(a.root, "units"), a.home+"/.config/systemd/user")
	for _, system := range programs.Systems() {
		w := getAgent(t, Config{AgentPrograms: programs}, "/agent/"+system+"/substrate-sandbox", nil)
		path := filepath.Join(a.root, "served", system, machine.ProgramName)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		a.write(t, path, w.Body.String())
	}
	a.script = getAgent(t, Config{PublicURL: agentServer, AgentPrograms: programs}, "/agent/install.sh", nil).Body.String()
	for _, dir := range []string{"/etc/", "/run/systemd/", "/usr/local/bin/", "/var/lib/"} {
		a.script = strings.ReplaceAll(a.script, dir, a.root+dir)
	}
	a.script = strings.ReplaceAll(a.script, ":/usr/sbin:/sbin", ":"+a.root+"/usr/sbin")
	a.script = strings.ReplaceAll(a.script, "</dev/tty", "<"+a.root+"/answer")
	a.script = strings.ReplaceAll(a.script, ">/dev/tty", ">>"+a.root+"/asked")
	for name, body := range agentStandIns {
		path := filepath.Join(a.bin, name)
		a.write(t, path, "#!/bin/sh\nROOT='"+a.root+"'\n"+body+"\n")
		if err := os.Chmod(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"cat", "chmod", "cut", "flock", "grep", "ln", "mkdir", "mktemp", "mv", "readlink", "rm", "rmdir", "sha256sum", "shasum"} {
		if path, err := exec.LookPath(name); err == nil {
			if err := os.Symlink(path, filepath.Join(a.bin, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return a
}

func (a *agentHome) write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (a *agentHome) read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(raw), "\n")
}

// says runs the script and wants these words, with a status that goes with ok.
// It returns how often that started the service.
func (a *agentHome) says(t *testing.T, ok bool, want, script string, env []string, args ...string) int {
	t.Helper()
	log := filepath.Join(a.root, "log")
	a.write(t, log, "")
	cmd := exec.CommandContext(t.Context(), "/bin/sh", append([]string{"-s", "--"}, args...)...)
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append([]string{"HOME=" + a.home, "PATH=" + a.bin}, env...)
	// Without a session of its own the script could ask whoever runs the tests.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	if (err == nil) != ok || !strings.Contains(string(out), want) {
		t.Fatalf("%v %v says %q (%v), want %q", env, args, out, err, want)
	}
	calls := a.read(t, log)
	if strings.Contains(string(out)+calls, "made-up") {
		t.Errorf("the output or a command has the token: %s\n%s", out, calls)
	}
	return strings.Count(calls, "restart ")
}

// called wants these commands of the last run, in this order.
func (a *agentHome) called(t *testing.T, commands ...string) {
	t.Helper()
	all := a.read(t, filepath.Join(a.root, "log")) + "\n"
	left := all
	for _, want := range commands {
		_, after, ok := strings.Cut(left, want+"\n")
		if !ok {
			t.Fatalf("%q does not come in its turn in:\n%s", want, all)
		}
		left = after
	}
}

func TestTheScriptInstallsUpdatesAndRemovesTheAgent(t *testing.T) {
	a := newAgentHome(t)
	folder := filepath.Join(a.home, ".local/share/substrate-agent")
	program := filepath.Join(folder, "bin/substrate-sandbox")
	unit := filepath.Join(a.home, ".config/systemd/user/substrate-agent.service")

	// What a plain su leaves of the user before must not matter.
	a.says(t, true, ": XDG_RUNTIME_DIR=/run/user/1000 systemctl --user status substrate-agent\n", a.script, []string{
		"SUBSTRATE_AGENT_TOKEN=sbm_a.b.made-up-1", "HTTPS_PROXY=http://proxy.example.com:3128", "XDG_RUNTIME_DIR=/run/user/7",
	})
	for name, want := range map[string]string{
		"token": "sbm_a.b.made-up-1", "server": agentServer + " sbm_a.b", "environment": `HTTPS_PROXY="http://proxy.example.com:3128"`,
	} {
		info, err := os.Stat(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := a.read(t, filepath.Join(folder, name)); got != want || info.Mode().Perm() != 0o600 {
			t.Errorf("%s holds %q with mode %v", name, got, info.Mode())
		}
	}
	if got := a.read(t, unit); !strings.Contains(got, "--connect "+agentServer+" --token-file %h/.local/share/substrate-agent/token\n") ||
		!strings.Contains(got, "\nRestartPreventExitStatus=78\n") || strings.Contains(got, "made-up") {
		t.Errorf("the service is %s", got)
	}

	if n := a.says(t, true, "up to date", a.script, nil); n != 0 {
		t.Errorf("without a change the agent was started %d times", n)
	}
	a.write(t, program, "an older one")
	if n := a.says(t, true, "The agent runs. ", a.script, nil); n != 1 {
		t.Errorf("an update started the agent %d times", n)
	}
	if got := a.read(t, program); !strings.Contains(got, "the agent for linux-arm64") {
		t.Errorf("an update leaves %q", got)
	}

	// An update that was cut off is made good by the next run.
	a.write(t, program, "an older one")
	a.says(t, false, "", a.script, []string{"FAIL=daemon-reload"})
	if n := a.says(t, true, "The agent runs. ", a.script, nil); n != 1 {
		t.Errorf("after an update that was cut off the agent was started %d times", n)
	}
	// One whose program does not run is taken back.
	a.write(t, program, "an older one")
	if n := a.says(t, false, "The older one was put back", a.script, []string{"NOSTART=the agent for"}); n != 2 {
		t.Errorf("a program that does not run was started %d times with the one before it", n)
	}
	if got := a.read(t, program); got != "an older one" {
		t.Errorf("a program that does not run leaves %q", got)
	}
	a.says(t, true, "The agent runs. ", a.script, nil)
	if files, err := os.ReadDir(filepath.Dir(program)); err != nil || len(files) != 1 {
		t.Errorf("beside the program are %v (%v)", files, err)
	}
	a.says(t, true, ": systemctl --user status substrate-agent\n", a.script, []string{"XDG_RUNTIME_DIR=/run/user/1000"}, "--token", "sbm_a.b.made-up-2")

	// Another machine of the Console may take over until there is something to
	// lose, so that a wrong token does not block the right one.
	a.says(t, false, "The server refused the token", a.script, []string{"EXIT=78"}, "--token=sbm_a.c.made-up-3")
	// The next run does not take that one again.
	a.says(t, false, "This needs the token", a.script, nil)
	a.says(t, true, "The agent runs. ", a.script, nil, "--token", "sbm_a.b.made-up-2")
	draft := filepath.Join(folder, "state/environments/e/tasks/wt-1")
	if err := os.MkdirAll(draft, 0o700); err != nil {
		t.Fatal(err)
	}
	a.says(t, false, "the token that this machine had", a.script, []string{"EXIT=78"}, "--token=sbm_a.b.made-up-5")
	a.says(t, true, "The agent runs. ", a.script, nil, "--token", "sbm_a.b.made-up-2")
	a.says(t, false, "belong to another machine in the Console", a.script, nil, "--token=sbm_a.c.made-up-3")
	other := strings.ReplaceAll(a.script, agentServer, "https://other.example.com")
	a.says(t, false, "belong to another machine in the Console, at\n"+agentServer, other, nil, "--moved", "--token=sbm_a.c.made-up-3")
	a.says(t, true, "substrate-agent@second", a.script, nil, "--token", "sbm_a.c.made-up-3", "--name", "second")

	// Without its file nobody could stop a service any more.
	a.says(t, false, "systemd does not stop the agent", a.script, []string{"FAIL=stop"}, "--uninstall")
	for _, path := range []string{unit, program} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a removal that cannot stop the agent: %v", err)
		}
	}
	// The same machine at another address goes on if the owner says so.
	answer := filepath.Join(a.root, "answer")
	a.says(t, false, "with --moved", other, nil)
	a.write(t, answer, "n\n")
	a.says(t, false, "with --moved", other, nil)
	if got := a.read(t, filepath.Join(folder, "server")); got != agentServer+" sbm_a.b" {
		t.Errorf("without the owner's word the agent belongs to %q", got)
	}
	a.write(t, answer, "y\n")
	if n := a.says(t, true, "The agent runs. ", other, nil); n != 1 || !strings.Contains(a.read(t, unit), "--connect https://other.example.com ") {
		t.Errorf("after a move the agent was started %d times", n)
	}
	if asked := a.read(t, filepath.Join(a.root, "asked")); !strings.Contains(asked, "come from "+agentServer) {
		t.Errorf("the owner was asked %q", asked)
	}
	if err := os.Remove(answer); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "The agent runs. ", a.script, nil, "--moved")

	a.says(t, true, "because they hold drafts: 1", a.script, []string{"XDG_RUNTIME_DIR=/run/user/7"}, "--uninstall")
	if _, err := os.Stat(draft); err != nil {
		t.Fatalf("the draft is gone: %v", err)
	}
	for _, path := range []string{unit, program} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there (%v)", path, err)
		}
	}
	// The removed agent goes on with them, also at another address. Only with
	// its old token do the chats find their drafts again.
	info, err := os.Stat(filepath.Join(folder, "token"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the token that stays has mode %v", info.Mode())
	}
	a.says(t, false, "with --moved", other, nil)
	a.says(t, true, "The agent runs. ", other, nil, "--moved")
	if got := a.read(t, filepath.Join(folder, "token")); got != "sbm_a.b.made-up-2" {
		t.Errorf("the agent comes back with the token %q", got)
	}
	if _, err := os.Stat(draft); err != nil {
		t.Fatalf("the draft is gone: %v", err)
	}
	a.write(t, answer, "y\n")
	a.says(t, true, "are removed", a.script, nil, "--uninstall")
	if err := os.Remove(answer); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder is still there (%v)", err)
	}
	a.says(t, false, "There is no such agent here", a.script, nil, "--uninstall")
	if _, err := os.Stat(folder + "@second/bin/substrate-sandbox"); err != nil {
		t.Errorf("the second agent went with the first: %v", err)
	}
}

// The agent that root installs belongs to a user of its own, who cannot change
// what root reads or starts.
func TestTheScriptAsRootGivesTheAgentAUser(t *testing.T) {
	a := newAgentHome(t)
	units, folder, groups := filepath.Join(a.root, "etc/systemd/system"), filepath.Join(a.root, "var/lib/substrate-agent"), filepath.Join(a.root, "etc/group")
	a.write(t, filepath.Join(a.root, "units"), units)
	// A plain su to root has a PATH without the folder that these are in.
	for _, name := range []string{"useradd", "usermod"} {
		if err := os.Rename(filepath.Join(a.bin, name), filepath.Join(a.root, "usr/sbin", name)); err != nil {
			t.Fatal(err)
		}
	}
	root := []string{"AS=0"}
	a.says(t, true, "The agent runs. ", a.script, root, "--token", "sbm_a.b.made-up")
	if got := a.read(t, filepath.Join(units, "substrate-agent.service")); !strings.Contains(got, "\nUser=substrate-agent\n") || strings.Contains(got, "made-up") {
		t.Errorf("the service is %s", got)
	}
	info, err := os.Stat(filepath.Join(folder, "token"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Errorf("the token has mode %v", info.Mode())
	}
	// The limits of commands that run directly on the machine come from the
	// user's own systemd, though that user never signs in.
	a.called(t, "chown root:substrate-agent "+folder+"/token", "loginctl enable-linger substrate-agent")

	// Docker came after the agents. A service gets a new group with a start, and
	// they have one user.
	a.says(t, true, "The agent runs. ", a.script, root, "--token", "sbm_a.c.made-up", "--name", "second")
	a.write(t, groups, "root:x:0:\ndocker:x:998:\n")
	if n := a.says(t, true, "The agent runs. ", a.script, root); n != 1 || !strings.Contains(a.read(t, filepath.Join(a.root, "groups")), "docker") {
		t.Errorf("for Docker the agent was started %d times", n)
	}
	if n := a.says(t, true, "up to date", a.script, root); n != 0 {
		t.Errorf("without a change the agent was started %d times", n)
	}
	if n := a.says(t, true, "The agent runs. ", a.script, root, "--name", "second"); n != 1 {
		t.Errorf("for Docker the second agent was started %d times", n)
	}
	// What belongs to an agent with a longer name stays.
	for _, name := range []string{"substrate-agent@a-b.older", "substrate-agent@a-.older"} {
		a.write(t, filepath.Join(a.root, "usr/local/bin", "."+name), "the older one")
	}
	a.says(t, true, "The agent runs. ", a.script, root, "--token", "sbm_a.d.made-up", "--name", "a")
	for _, name := range []string{"substrate-agent@a-b.older", "substrate-agent@a-.older"} {
		a.read(t, filepath.Join(a.root, "usr/local/bin", "."+name))
	}
	a.says(t, true, "removed", a.script, root, "--uninstall", "--name", "a")
	a.says(t, true, "removed", a.script, root, "--uninstall", "--name", "second")

	left := filepath.Join(a.root, "usr/local/bin/.substrate-agent-abcdef")
	a.write(t, left, "half a program")
	a.says(t, true, "removed", a.script, root, "--uninstall")
	a.called(t, "loginctl disable-linger substrate-agent", "loginctl terminate-user substrate-agent", "userdel substrate-agent")
	for _, path := range []string{left, folder, filepath.Join(a.root, "groups"), filepath.Join(a.root, "usr/local/bin/substrate-agent")} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there (%v)", path, err)
		}
	}
}

// Two runs at once would take each other's files away.
func TestTheScriptRunsOnceAtATime(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("this system has no flock, so the script does without it")
	}
	a := newAgentHome(t)
	folder := filepath.Join(a.home, ".local/share/substrate-agent")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Create(filepath.Join(folder, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	a.says(t, false, "Another run of this command is not finished yet.", a.script, nil, "--token", "sbm_a.b.made-up")
	if _, err := os.Stat(filepath.Join(folder, "token")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the second run wrote its files (%v)", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "The agent runs. ", a.script, nil, "--token", "sbm_a.b.made-up")
}

func TestTheScriptSaysWhyItInstallsNothing(t *testing.T) {
	a := newAgentHome(t)
	token := []string{"--token", "sbm_a.b.made-up"}
	a.says(t, false, "This needs the token", a.script, nil)
	a.says(t, false, "characters that no token has", a.script, nil, "--token", "sbm_a.b.c;made")
	for _, part := range []string{"sbm_a.b", "sbm_a.b.", "bm_a.b.c", "sbm_a..c", "sbm_a.b.c.d"} {
		a.says(t, false, "The token is not complete", a.script, nil, "--token", part)
	}
	a.says(t, false, "no agent program for linux/riscv64", a.script, []string{"MACHINE=riscv64"}, token...)
	a.says(t, false, "needs Git 2.34 or newer. This machine has 2.30.2", a.script, []string{"GIT=2.30.2"}, token...)
	a.says(t, false, "A name has only", a.script, nil, "--name", "../x")
	wrong := regexp.MustCompile(`linux-arm64=[0-9a-f]+`).ReplaceAllString(a.script, "linux-arm64="+strings.Repeat("0", 64))
	a.says(t, false, "The program is not what the server announced", wrong, nil, token...)
	if left, err := os.ReadDir(filepath.Join(a.home, ".local/share/substrate-agent/bin")); err != nil || len(left) != 0 {
		t.Errorf("a refused program stays: %v (%v)", left, err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "run/systemd")); err != nil {
		t.Fatal(err)
	}
	a.says(t, true, "This machine has no systemd", a.script, nil, token...)
	if err := os.Remove(filepath.Join(a.bin, "git")); err != nil {
		t.Fatal(err)
	}
	a.says(t, false, "This machine lacks: git", a.script, nil, token...)

	// A download that was cut short does nothing at all, wherever that was.
	b := newAgentHome(t)
	end := strings.TrimSuffix(b.script, "\n")
	for n := strings.LastIndex(end, "\n"); n < len(end); n++ {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-s", "--", "--uninstall")
		cmd.Stdin, cmd.Env = strings.NewReader(end[:n]), []string{"HOME=" + b.home, "PATH=" + b.bin, "SUBSTRATE_AGENT_TOKEN=" + token[1]}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		out, _ := cmd.CombinedOutput()
		if entries, err := os.ReadDir(b.home); err != nil || len(entries) != 0 {
			t.Fatalf("a script that ends in %q left %v (%v) and says %s", end[n-10:n], entries, err, out)
		}
	}
}
