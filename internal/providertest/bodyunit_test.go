package providertest

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/sandbox"
	"github.com/geoah/substrate/internal/sandboxtest"
	"github.com/geoah/substrate/internal/vocabulary"
)

// TestBodyHelpersGoogle runs internal/providertest/py/test_google_trait.py
// over the shipped google sync bodies: the account-patch rules a body alone
// decides (the sync trait's rollup, the request's answer) in seconds, with no
// database and no uv, so the short suite holds them. The bodies are written
// from the parsed bundle.yaml, exactly the source the runner registers.
func TestBodyHelpersGoogle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written := writeBodies(t, providersDir+"/google/bundle.yaml", dir, func(name string) bool {
		return strings.HasPrefix(name, "sync")
	})
	if written != 4 {
		t.Fatalf("wrote %d google sync bodies, want the four streams' (contacts, gmail, calendar, drive)", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_google_trait.py", dir)
}

// TestBodyHelpersGoogleGmail runs internal/providertest/py/test_google_gmail.py
// over the shipped syncgmail body: which header addresses become hub rows,
// so a relay address never reaches a contact.
func TestBodyHelpersGoogleGmail(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written := writeBodies(t, providersDir+"/google/bundle.yaml", dir, func(name string) bool {
		return name == "syncgmail"
	})
	if written != 1 {
		t.Fatalf("wrote %d google bodies, want syncgmail alone", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_google_gmail.py", dir)
}

// TestBodyHelpersGoogleTools runs internal/providertest/py/test_google_api.py
// over the shipped google_api module the tools share: the origins a token
// may go to, which account a call acts as, and the mail and calendar shapes
// it builds.
func TestBodyHelpersGoogleTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if written := writeModules(t, providersDir+"/google/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d google modules, want google_api.py alone", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_google_api.py", dir)
}

// TestBodyHelpersBeeper runs internal/providertest/py/test_beeper_offline.py
// over the shipped beeper messagessync body: which failures mean Beeper
// Desktop is not reachable, and the throttled stamp that pauses the sync
// instead of failing it (decision 0183).
func TestBodyHelpersBeeper(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written := writeBodies(t, providersDir+"/beeper/bundle.yaml", dir, func(name string) bool {
		return name == "messagessync"
	})
	if written != 1 {
		t.Fatalf("wrote %d beeper bodies, want messagessync alone", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_beeper_offline.py", dir)
}

// TestBodyHelpersBeeperSend runs internal/providertest/py/test_beeper_send.py
// over the shipped sendmessage body and the beeper_api module it sends
// through: one POST, the read-back that follows it and what each `sendStatus`
// is reported as, on a clock the cases move.
func TestBodyHelpersBeeperSend(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if written := writeModules(t, beeperDir+"/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d beeper modules, want beeper_api.py alone", written)
	}
	written := writeBodies(t, beeperDir+"/bundle.yaml", dir, func(name string) bool {
		return name == "messagessync" || name == "sendmessage"
	})
	if written != 2 {
		t.Fatalf("wrote %d beeper bodies, want messagessync and sendmessage", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_beeper_send.py", dir)
}

// TestBodyHelpersSlack runs internal/providertest/py/test_slack_post.py over
// the shipped slack postmessage body: the post goes out before the
// workspace's row is read for the permalink, that read carries a bound of
// its own, and a read that fails, is not answered in time or would start too
// late costs the answer its link and never its channel and ts.
func TestBodyHelpersSlack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written := writeBodies(t, providersDir+"/slack/bundle.yaml", dir, func(name string) bool {
		return name == "postmessage"
	})
	if written != 1 {
		t.Fatalf("wrote %d slack bodies, want postmessage alone", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_slack_post.py", dir)
}

// TestBodyHelpersNotion runs internal/providertest/py/test_notion_blocks.py
// over the shipped notionsync body: a block payload declared as an object is
// written in the shapes its declaration admits, a decimal as a string, and an
// integration nothing is shared with fails its sync with what to do.
func TestBodyHelpersNotion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written := writeBodies(t, providersDir+"/notion/bundle.yaml", dir, func(name string) bool {
		return name == "notionsync"
	})
	if written != 1 {
		t.Fatalf("wrote %d notion bodies, want notionsync alone", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_notion_blocks.py", dir)
}

// TestBodyHelpersBeeperWrites runs internal/providertest/py/test_beeper_writes.py
// over the shipped beeper_api module and the seven write bodies: the request
// each one sends, that its output holds to its declared returns, that the
// token reaches a private origin alone and never through a redirect, and that
// Beeper's refusal reaches the caller. Each function's compiled arguments and
// returns go beside the bodies as schemas.json, as the engine checks a call.
func TestBodyHelpersBeeperWrites(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if written := writeModules(t, beeperDir+"/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d beeper modules, want beeper_api.py alone", written)
	}
	written := writeBodies(t, beeperDir+"/bundle.yaml", dir, func(name string) bool {
		_, write := beeperWrites[name]
		return write
	})
	if written != len(beeperWrites) {
		t.Fatalf("wrote %d beeper write bodies, want %d", written, len(beeperWrites))
	}
	schemas := map[string]any{}
	for _, fn := range bundleRegistry(t, beeperDir).Functions() {
		if _, write := beeperWrites[fn.Name]; write && fn.Package == beeperPackage {
			schemas[fn.Name] = map[string]any{"arguments": fn.Input, "returns": fn.Output}
		}
	}
	raw, err := json.Marshal(schemas)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schemas.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_beeper_writes.py", dir)
}

// TestBodyHelpersFirecrawl runs internal/providertest/py/test_firecrawl_api.py
// over the shipped firecrawl_api module: the origin the key may go to, that
// a call with no baseUrl (what the operator's key arrives with) goes to the
// pinned origin, and that the opener refuses every redirect.
func TestBodyHelpersFirecrawl(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if written := writeModules(t, firecrawlDir+"/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d firecrawl modules, want firecrawl_api.py alone", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_firecrawl_api.py", dir)
}

// TestBodyHelpersGitHub runs two files over the shipped githubsync body.
// test_github_pulls_open.py: open PR reconciliation (`pullsOpen`) enqueues open
// records without duplicating search hits and respects the page and recheck
// cap. test_github_refused.py: an organization that refuses the account is
// named with what to do, and its records say since when they are not refreshed.
func TestBodyHelpersGitHub(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written := writeBodies(t, providersDir+"/github/bundle.yaml", dir, func(name string) bool {
		return name == "githubsync"
	})
	if written != 1 {
		t.Fatalf("wrote %d github bodies, want githubsync alone", written)
	}
	python := bodyPython(t, dir)
	runBodyCases(t, python, "py/test_github_pulls_open.py", dir)
	runBodyCases(t, python, "py/test_github_refused.py", dir)
}

// TestBodyHelpersProviderOrigins runs internal/providertest/py/test_provider_origins.py
// across every shipped provider bundle that enforces origin pinning or builds
// urllib openers, ensuring non-HTTP(S) schemes and private/Funnel bypasses are refused.
func TestBodyHelpersProviderOrigins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if written := writeModules(t, providersDir+"/google/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d google modules, want 1", written)
	}
	if written := writeModules(t, providersDir+"/whoop/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d whoop modules, want 1", written)
	}
	if written := writeModules(t, firecrawlDir+"/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d firecrawl modules, want 1", written)
	}
	if written := writeModules(t, synciDir+"/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d synci modules, want 1", written)
	}
	if written := writeModules(t, beeperDir+"/bundle.yaml", dir); written != 1 {
		t.Fatalf("wrote %d beeper modules, want 1", written)
	}
	targets := map[string][]string{
		"beeper":    {"messagessync"},
		"google":    {"synccontacts", "syncgmail", "synccalendar", "syncdrive"},
		"github":    {"githubsync", "submitreview", "githubfetchurl"},
		"linear":    {"linearsync", "linearfetchurl"},
		"notion":    {"notionsync"},
		"slack":     {"slacksync", "postmessage", "readmessages"},
		"slacklive": {"slackevents"},
	}
	for pkg, want := range targets {
		written := writeBodies(t, providersDir+"/"+pkg+"/bundle.yaml", dir, func(name string) bool {
			return slices.Contains(want, name)
		})
		if written != len(want) {
			t.Fatalf("wrote %d %s bodies, want %d (%v)", written, pkg, len(want), want)
		}
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_provider_origins.py", dir)
}

// TestBodyHelpersSynci runs internal/providertest/py/test_synci.py against the
// shared module and the four function bodies of the Synci bundle.
func TestBodyHelpersSynci(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if mods := writeModules(t, providersDir+"/synci/bundle.yaml", dir); mods != 1 {
		t.Fatalf("wrote %d synci modules, want synci_api.py alone", mods)
	}
	written := writeBodies(t, providersDir+"/synci/bundle.yaml", dir, func(name string) bool {
		return name == "synciportal" || name == "syncisync" || name == "synciwebhook" || name == "adaptsynci"
	})
	if written != 4 {
		t.Fatalf("wrote %d synci bodies, want 4", written)
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_synci.py", dir)
}

// TestBodyHelpersDue runs internal/providertest/py/test_due.py over every
// shipped body that checks its own cadence (`_due`): the tick a period after
// the last one runs, though the last run's stamp is a little younger.
func TestBodyHelpersDue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	modules := filepath.Join(dir, "modules")
	if err := os.Mkdir(modules, 0o700); err != nil {
		t.Fatal(err)
	}
	bodies := map[string][]string{
		"beeper": {"messagessync"},
		"github": {"githubsync"},
		"google": {"synccontacts", "syncgmail", "synccalendar", "syncdrive"},
		"linear": {"linearsync"},
		"notion": {"notionsync"},
		"slack":  {"slacksync"},
		"synci":  {"syncisync"},
		"whoop":  {"whoopsync"},
	}
	for provider, names := range bodies {
		bundle := providersDir + "/" + provider + "/bundle.yaml"
		writeModules(t, bundle, modules)
		if written := writeBodies(t, bundle, dir, func(name string) bool {
			return slices.Contains(names, name)
		}); written != len(names) {
			t.Fatalf("wrote %d %s bodies, want %v", written, provider, names)
		}
	}
	runBodyCases(t, bodyPython(t, dir), "py/test_due.py", dir)
}

// writeModules writes every shared module the bundle document ships into dir
// under its own file name, and returns how many.
func writeModules(t *testing.T, bundle, dir string) int {
	t.Helper()
	written := 0
	for _, d := range loadDocs(t, bundle) {
		if d["kind"] != vocabulary.CoreKind(vocabulary.DocBundle) {
			continue
		}
		data, _ := d["data"].(map[string]any)
		modules, _ := data["modules"].(map[string]any)
		for name, src := range modules {
			text, _ := src.(string)
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			written++
		}
	}
	return written
}

// bodyPython is an interpreter every body written into dir runs on. A body
// with no PEP 723 block runs on the deployment's own python3, which may be as
// old as the host's floor (.ruff.toml), so python3 is the one to test it on. A
// block's requires-python may ask for more than the python3 on PATH has:
// beeper's asks for >=3.11, whose datetime.fromisoformat reads the one-digit
// fraction of a second 3.9's refuses. uv picks an installed interpreter every
// floor admits, and never downloads one. CI's short suite sets the sandbox
// gate, and there a missing interpreter is a failure rather than a skip.
func bodyPython(t *testing.T, dir string) string {
	t.Helper()
	bodies, err := filepath.Glob(filepath.Join(dir, "*.py"))
	if err != nil {
		t.Fatal(err)
	}
	var floors []string
	for _, body := range bodies {
		src, err := os.ReadFile(body)
		if err != nil {
			t.Fatal(err)
		}
		if floor := requiresPython(t, body, string(src)); floor != "" {
			floors = append(floors, floor)
		}
	}
	if len(floors) == 0 {
		python, err := exec.LookPath("python3")
		if err != nil {
			sandboxtest.Unavailablef(t, "python3 not on PATH: the body helpers run under it")
		}
		return python
	}
	slices.Sort(floors)
	spec := strings.Join(slices.Compact(floors), ",")
	uv, err := exec.LookPath("uv")
	if err != nil {
		sandboxtest.Unavailablef(t, "uv not on PATH: it finds the Python %s the bodies require", spec)
	}
	var stderr bytes.Buffer
	find := exec.Command(uv, "python", "find", spec)
	find.Stderr = &stderr
	out, err := find.Output()
	if err != nil {
		sandboxtest.Unavailablef(t, "no installed Python satisfies %s, which the bodies require (uv python install '%s' adds one): uv python find: %v\n%s",
			spec, spec, err, stderr.String())
	}
	return strings.TrimSpace(string(out))
}

// realPython is the interpreter python runs as, sys.executable rather than
// what PATH found: a version manager's shim re-execs it and writes its own
// state, which the confined helper run is not granted.
func realPython(t *testing.T, python string) string {
	t.Helper()
	out, err := exec.Command(python, "-I", "-c", "import sys; print(sys.executable)").Output()
	if err != nil {
		t.Fatalf("%s: ask for sys.executable: %v", python, err)
	}
	return strings.TrimSpace(string(out))
}

// scriptBlockRe is the pattern PEP 723 gives for a metadata block, as
// internal/runner/pep723.go reads it.
var scriptBlockRe = regexp.MustCompile(`(?m)^# /// (?P<type>[a-zA-Z0-9-]+)$\s(?P<content>(^#(| .*)$\s)+)^# ///$`)

// requiresPythonRe is a script block's requires-python in the spelling every
// shipped body uses: a TOML basic string on a line of its own.
var requiresPythonRe = regexp.MustCompile(`(?m)^# requires-python = "([^"]*)"$`)

// requiresPython is the requires-python of the body's PEP 723 script block,
// or "" where it declares none. PEP 723 allows one script block.
func requiresPython(t *testing.T, body, src string) string {
	t.Helper()
	for _, m := range scriptBlockRe.FindAllStringSubmatch(src, -1) {
		if m[1] != "script" {
			continue
		}
		if floor := requiresPythonRe.FindStringSubmatch(m[2]); floor != nil {
			return floor[1]
		}
		// A spelling the pattern misses would run the body under python3,
		// whatever it asks for.
		if strings.Contains(m[2], "requires-python") {
			t.Fatalf("%s: its script block names a requires-python this test cannot read:\n%s", body, m[0])
		}
		return ""
	}
	return ""
}

// writeBodies writes the source of every function in the bundle whose last
// id segment `want` accepts into dir as <name>.py, and returns how many.
func writeBodies(t *testing.T, bundle, dir string, want func(name string) bool) int {
	t.Helper()
	written := 0
	for _, d := range loadDocs(t, bundle) {
		if d["kind"] != vocabulary.CoreKind(vocabulary.DocFunction) {
			continue
		}
		meta, _ := d["metadata"].(map[string]any)
		id, _ := meta["id"].(string)
		data, _ := d["data"].(map[string]any)
		src, _ := data["source"].(string)
		name := id[strings.LastIndex(id, "/")+1:]
		if !want(name) || src == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name+".py"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		written++
	}
	return written
}

// runBodyCases runs one helper suite, rel, over the bodies written into dir.
// The interpreter runs with no internet socket at all: the sandbox's syscall
// filter refuses AF_INET and AF_INET6, so a case that a regression sends past
// its stubbed opener fails at socket(2) instead of reaching the provider. A
// host that cannot apply the filter fails the test rather than run the cases
// with the network open.
func runBodyCases(t *testing.T, python, rel, dir string) {
	t.Helper()
	script, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(realPython(t, python), "-I", script)
	tmp := t.TempDir()
	cmd.Env = append(os.Environ(), "SUBSTRATE_BODIES_DIR="+dir, "TMPDIR="+tmp)
	confiner := runner.Shared.Sandbox()
	if err := confiner.EgressConfinable(false); err != nil {
		t.Fatalf("the helper cases would run with internet sockets open: %v", err)
	}
	// Read and execute anywhere, write only the bodies' directory and the
	// scratch: the filesystem is not what this confinement is for. No
	// Network grant, so no internet socket; EgressOnly makes the child
	// refuse to run where the syscall filter does not install.
	if err := confiner.Wrap(cmd, sandbox.Policy{
		ReadExec:   []string{"/"},
		ReadWrite:  []string{dir, tmp, "/dev/null"},
		EgressOnly: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	}); err != nil {
		t.Fatalf("confine the helper cases: %v", err)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s -I %s: %v\n%s", python, script, err, out.String())
	}
	// unittest exits 0 on a run of no tests too, which would hold nothing.
	if !strings.Contains(out.String(), "\nOK") || strings.Contains(out.String(), "Ran 0 tests") {
		t.Fatalf("the python cases did not run:\n%s", out.String())
	}
	t.Logf("%s -I %s:\n%s", python, rel, out.String())
}
