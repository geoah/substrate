package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
)

const (
	secretWord = `s3cret "word" & more`
	secretKey  = "-----BEGIN KEY-----\nAAAAbbbbCCCCddddEEEEffff\nGGGGhhhhIIIIjjjjKKKKllll\nnpm_config_yes=true\n-----END KEY-----\n"
)

func testVariables() []machine.Variable {
	return []machine.Variable{
		{Name: "MODE", Value: "it's a test"},
		{Name: "WORD", Value: secretWord, Secret: true},
		{Name: "KEY", Value: secretKey, Secret: true},
	}
}

func TestVariablesAreRedactedAcrossWrites(t *testing.T) {
	t.Parallel()
	v := newVariables(append(testVariables(), machine.Variable{Name: "LONGER", Value: secretWord + " and a tail", Secret: true}))
	escaped, err := json.Marshal(map[string]string{"word": secretWord})
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"it's a test":                        "it's a test",
		"a " + secretWord + ".\n":            "a [WORD].\n",
		secretWord + secretWord:              "[WORD][WORD]",
		secretWord + " and a tail":           "[LONGER]",
		secretWord + " and a turn":           "[WORD] and a turn",
		"s3cret s3cret \"wor":                "s3cret s3cret \"wor",
		"s3cret " + secretWord:               "s3cret [WORD]",
		string(escaped):                      `{"word":"[WORD]"}`,
		"<" + secretKey + ">":                "<[KEY]\n>",
		"line: GGGGhhhhIIIIjjjjKKKKllll":     "line: [KEY]",
		"-----BEGIN KEY-----\nanother one":   "-----BEGIN KEY-----\nanother one",
		"npm_config_yes=true":                "npm_config_yes=true",
		strings.Repeat("s3cret ", 3) + "end": strings.Repeat("s3cret ", 3) + "end",
	} {
		for size := 1; size <= len(text); size++ {
			var out bytes.Buffer
			w := v.writer(&out)
			for part := range slices.Chunk([]byte(text), size) {
				if n, err := w.Write(part); n != len(part) || err != nil {
					t.Fatal(n, err)
				}
			}
			w.flush()
			if out.String() != want {
				t.Fatalf("%q in writes of %d bytes gave %q, want %q", text, size, out.String(), want)
			}
		}
	}
	if err := v.redactError(io.EOF); err != io.EOF { //nolint:errorlint // The very same error.
		t.Fatalf("an error without a secret became %v", err)
	}
}

func TestVariablesReachAPlainContainerThroughItsInput(t *testing.T) {
	t.Parallel()
	list := append(testVariables(), machine.Variable{Name: "PATH", Value: "/nowhere"}, machine.Variable{Name: "ODD", Value: "'$(exit 3)'\\\n`x`\n"})
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-ec", variablesShell, "sandbox", `printf '%s|' "$MODE" "$WORD" "$KEY" "$ODD" "$PATH"; read -r x || printf end`)
	cmd.Stdin = strings.NewReader(newVariables(list).assignments())
	out, err := cmd.CombinedOutput()
	if want := "it's a test|" + secretWord + "|" + secretKey + "|'$(exit 3)'\\\n`x`\n|/nowhere|end"; err != nil || string(out) != want {
		t.Fatalf("the command saw %q, %v", out, err)
	}
}

// variablesWorker answers calls of a worker like the catalog's, whose commands
// run in the fake Docker.
func variablesWorker(f *guestFixture) func(name string, args workspaceArgs, headers ...string) (int, string) {
	f.store.config.binding = "a binding"
	srv := toolHandler("worker", f.store.tools(), f.store)
	return func(name string, args workspaceArgs, headers ...string) (int, string) {
		f.t.Helper()
		args.Scope = strings.Repeat("a", 64)
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			f.t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer worker")
		for _, h := range headers {
			req.Header.Add(machine.VariablesHeader, h)
		}
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, req)
		return res.Code, res.Body.String()
	}
}

// waitIdle waits for the commands in the background.
func (f *guestFixture) waitIdle() {
	f.t.Helper()
	f.store.mu.Lock()
	jobs := slices.Collect(maps.Values(f.store.jobs))
	f.store.mu.Unlock()
	for _, job := range jobs {
		<-job.done
	}
}

func encoded(t *testing.T, list []machine.Variable) string {
	t.Helper()
	header, err := machine.EncodeVariables(list)
	if err != nil {
		t.Fatal(err)
	}
	return header
}

func TestWorkerTakesVariablesForItsCommandsAlone(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	for _, tool := range f.store.tools() {
		if tool.Input[machine.VariablesKey] != nil {
			t.Fatalf("%s of a worker without a catalog takes variables", tool.Name)
		}
	}
	call := variablesWorker(f)
	cp := f.ready(strings.Repeat("a", 64))
	var takes []string
	for _, tool := range f.store.tools() {
		if tool.Input[machine.VariablesKey] == true {
			takes = append(takes, tool.Name)
		}
	}
	if want := []string{"workspace_check", "workspace_exec", "workspace_publish"}; !slices.Equal(takes, want) {
		t.Fatalf("variables go to %v", takes)
	}
	good := encoded(t, testVariables())
	run := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}
	for name, headers := range map[string][]string{
		"two headers": {good, good}, "an empty one": {""}, "no base64": {"s3cret"}, "a broken one": {good[:len(good)-4]},
	} {
		if code, text := call("workspace_exec", run, headers...); code != http.StatusBadRequest || strings.Contains(text, "s3cret") {
			t.Errorf("%s: %d %s", name, code, text)
		}
	}
	for _, tool := range []string{"workspace_status", "workspace_read", "workspace_open", "workspace_edit"} {
		if code, _ := call(tool, workspaceArgs{Task: cp.Task, Revision: cp.Revision}, good); code != http.StatusBadRequest {
			t.Errorf("%s took variables: %d", tool, code)
		}
	}
	if code, text := call("workspace_exec", run, good); code != http.StatusOK || !strings.Contains(text, `\"exitCode\":0`) {
		t.Fatalf("a command with variables answered %d %s", code, text)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer worker")
	req.Header.Set(machine.VariablesHeader, good)
	res := httptest.NewRecorder()
	workerHandler("worker", "", nil).ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("a worker without a catalog answered %d", res.Code)
	}
}

// noSecrets fails if one of the test's secrets is in a file below dir.
func noSecrets(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if name := newVariables(testVariables()).in(data); name != "" {
			t.Errorf("%s holds %s", path, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A draft can change a file whose path the base has, and add none.
func TestVariablesLeaveTheBasesNamesAlone(t *testing.T) {
	t.Parallel()
	v := newVariables([]machine.Variable{{Name: "DATABASE", Value: "example-db", Secret: true}})
	files := func(text string) agentgithub.Files {
		return agentgithub.Files{"src/example-db/open.go": {Data: []byte(text)}}
	}
	if err := v.keepOut(files("new"), files("old")); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"a new path": v.keepOut(files("new"), nil),
		"a value":    v.keepOut(files("example-db"), files("old")),
	} {
		if err == nil || !strings.Contains(err.Error(), "src/[DATABASE]/open.go holds the secret value of DATABASE") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPreparedCommandsHaveVariables(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + `; echo "${MODE-none}" > cache/prepared`, Start: `echo "$WORD" > ~/started`})
	scope := strings.Repeat("a", 64)
	call, header := variablesWorker(f), encoded(t, testVariables())
	cp := f.ready(scope)
	step := func(name string, args workspaceArgs) (map[string]any, string) {
		t.Helper()
		args.Task, args.Revision = cp.Task, cp.Revision
		code, text := call(name, args, header)
		if v := newVariables(testVariables()); code != http.StatusOK || v.in([]byte(text)) != "" || strings.Contains(text, "hhhhIIII") {
			t.Fatalf("%s answered %d %s", name, code, text)
		}
		var res struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if err := json.Unmarshal([]byte(text), &res); err != nil {
			t.Fatal(err)
		}
		if res.Result.IsError {
			return nil, res.Result.Content[0].Text
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Result.Content[0].Text), &out); err != nil {
			t.Fatal(err)
		}
		if n, ok := out["revision"].(float64); ok {
			cp.Revision = int(n)
		}
		output, _ := out["output"].(string)
		return out, output
	}

	// A command has them, and what it prints of them is gone before the middle
	// of a long output is.
	_, got := step("workspace_exec", workspaceArgs{Command: `echo "$MODE, $WORD"; echo "$KEY" >&2; cat cache/prepared; test "$(cat ~/started)" = "$WORD" && echo same`})
	if got != "it's a test, [WORD]\n[KEY]\n\nnone\nsame\n" {
		t.Fatalf("the command answered %q", got)
	}
	_, got = step("workspace_exec", workspaceArgs{Command: `head -c 8180 /dev/zero | tr '\0' x; printf '%s' "$WORD"; head -c 60000 /dev/zero | tr '\0' x; printf '%s' "$WORD"; head -c 24570 /dev/zero | tr '\0' y`})
	if !strings.Contains(got, "x[WORD]") || strings.Contains(got, "s3cret") || strings.Contains(got, "more") {
		t.Fatal("a secret at the cut was printed in part")
	}
	if out, _ := step("workspace_exec", workspaceArgs{Command: `test "$WORD" = nothing`}); out["exitCode"] != 1.0 {
		t.Fatalf("the command answered %v", out)
	}

	// So does one in the background.
	step("workspace_exec", workspaceArgs{Command: `echo "later: $WORD"`, Background: true})
	f.waitIdle()
	if last := f.status(scope).LastExec; last == nil || last.Output != "later: [WORD]\n" {
		t.Fatalf("the background command answered %+v", last)
	}

	// What a command leaves is not kept if a secret is in it.
	_, got = step("workspace_exec", workspaceArgs{Command: `echo "word: $WORD" > src/word.txt`, Keep: true})
	if want := "[sandbox] Nothing was taken into the draft: src/word.txt holds the secret value of WORD. Take it out: the value must not leave with the draft. The command changed src/word.txt.\n"; got != want {
		t.Fatalf("keep answered %q", got)
	}
	_, got = step("workspace_exec", workspaceArgs{Command: `echo x > "src/$WORD.txt"`, Keep: true})
	if !strings.Contains(got, "Nothing was taken into the draft: the name of the file ") || !strings.Contains(got, "[WORD]") {
		t.Fatalf("keep answered %q", got)
	}
	if d := f.delta(scope); len(d.Changed) != 0 {
		t.Fatalf("the draft holds %v", d.Changed)
	}

	// Nor does one leave that an edit brought in.
	cp = f.edit(scope, cp, "src/check.sh", "test \"$MODE\" = \"it's a test\" && echo \"checked with $WORD\"\n")
	if out, got := step("workspace_check", workspaceArgs{Command: f.store.config.Check, Image: f.image}); out["exitCode"] != 0.0 || got != "checked with [WORD]\n" {
		t.Fatalf("the check answered %v", out)
	}
	noSecrets(t, f.stateDir)
	noSecrets(t, f.docker.images[f.store.guests.images[0].id].dir)
	for _, call := range f.docker.calls {
		if newVariables(testVariables()).in([]byte(strings.Join(call, "\x00"))) != "" {
			t.Fatalf("Docker was told a secret: %q", call)
		}
	}
	review := func() string {
		t.Helper()
		d := f.delta(scope)
		text, err := d.Review()
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	publish := workspaceArgs{Title: "fix: words", Body: "It is " + secretWord + ".", Review: review()}
	if _, got := step("workspace_publish", publish); !strings.Contains(got, "the title or the body holds the secret value of WORD") {
		t.Fatalf("a body with a secret answered %q", got)
	}
	publish.Body = "Words."
	cp = f.edit(scope, cp, "src/key.txt", "GGGGhhhhIIIIjjjjKKKKllll\n")
	publish.Review = review()
	if _, got := step("workspace_publish", publish); got != "src/key.txt holds the secret value of KEY. Take it out: the value must not leave with the draft" {
		t.Fatalf("a draft with a secret answered %q", got)
	}
	cp = f.edit(scope, cp, "src/key.txt", "a key\n")
	publish.Review = review()
	if out, got := step("workspace_publish", publish); out["githubDelta"] == nil {
		t.Fatalf("a clean draft answered %q", got)
	}
}

func TestStartCommandFailsWithoutItsSecret(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools, Start: `test -z "$WORD" || { head -c 3000 /dev/zero | tr '\0' x; echo "no $WORD"; exit 7; }`})
	call := variablesWorker(f)
	cp := f.ready(strings.Repeat("a", 64))
	code, text := call("workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}, encoded(t, testVariables()))
	if code != http.StatusOK || !strings.Contains(text, "exit code 7") || !strings.Contains(text, "xx") || !strings.Contains(text, `no [WORD]`) {
		t.Fatalf("the call answered %d %s", code, text)
	}
}

func TestHostCommandsHaveVariables(t *testing.T) {
	f, _ := newHostFixture(t, preparation{Command: preparedTools, Start: `echo "$WORD" > cache/started`})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	ctx := withVariables(t.Context(), newVariables(testVariables()))
	raw, err := f.store.call(ctx, "workspace_exec", workspaceArgs{
		Scope: scope, Task: cp.Task, Revision: cp.Revision, Command: `echo "$MODE, $WORD"; test "$(cat cache/started)" = "$WORD" && echo same`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out := plainAnswer(raw); out["exitCode"] != 0 || out["output"] != "it's a test, [WORD]\nsame\n" {
		t.Fatalf("the command answered %v", out)
	}
}

// The other tests have a stand-in for Docker. This one looks for the values
// where a real daemon could show them.
func TestVariablesDocker(t *testing.T) {
	image := os.Getenv("SUBSTRATE_TEST_PREPARED_IMAGE")
	if image == "" {
		t.Skip("set SUBSTRATE_TEST_PREPARED_IMAGE to the ID of a local image with Git, for user 65532")
	}
	scope := strings.Repeat("a", 64)
	for _, prepared := range []bool{true, false} {
		t.Run(map[bool]string{true: "prepared", false: "plain"}[prepared], func(t *testing.T) {
			f := &guestFixture{worktreeFixture: newWorktreeFixture(t, true, ".")}
			f.image = image
			// A busy computer starts containers slowly.
			patient := func(cfg *project) { cfg.Worktree.TimeoutSeconds, cfg.Worktree.BackgroundSeconds = 120, 300 }
			var cp checkpoint
			if prepared {
				f.prepare(preparation{Command: preparedTools, Start: `echo "$WORD" > ~/started`})
				f.configure(patient)
				g := f.store.guests
				t.Cleanup(func() {
					ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
					defer cancel()
					for _, name := range []string{g.name(scope), g.name(prepareScope), g.checkName(scope)} {
						g.rooms.remove(ctx, name)
					}
					if err := g.load(ctx); err != nil {
						t.Error(err)
					}
					for _, i := range g.images {
						_ = runDocker(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", i.id)
					}
				})
				cp = f.ready(scope)
			} else {
				f.configure(patient)
				cp = f.open(scope)
				f.store.runWorktree = f.store.execWorktreeDocker
			}
			ctx := withVariables(t.Context(), newVariables(testVariables()))
			docker := func(args ...string) string {
				t.Helper()
				var out, said bytes.Buffer
				if err := runDocker(t.Context(), nil, nil, &out, &said, args...); err != nil {
					t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, said.String())
				}
				return out.String()
			}
			exec := func(command string, background bool) map[string]any {
				t.Helper()
				out, err := f.store.call(ctx, "workspace_exec", workspaceArgs{Scope: scope, Task: cp.Task, Revision: cp.Revision, Command: command, Background: background})
				if err != nil {
					t.Fatal(err)
				}
				cp.Revision = plainAnswer(out)["revision"].(int)
				return plainAnswer(out)
			}

			// The digest shows that the value is right without showing it.
			out := exec(`printf '%s' "$WORD$KEY$MODE" | sha256sum | cut -c1-64; echo "$WORD"`, false)
			if want := digest([]byte(secretWord+secretKey+"it's a test")) + "\n[WORD]\n"; out["exitCode"] != 0 || out["output"] != want {
				t.Fatalf("the command answered %v, want %q", out, want)
			}
			if raw, err := json.Marshal(out); err != nil || newVariables(testVariables()).in(raw) != "" {
				t.Fatal("the answer holds a secret")
			}

			exec(`echo "$WORD"; sleep 15; echo "$WORD"`, true)
			filter := "--filter=ancestor=" + image
			if prepared {
				filter = "--filter=label=" + guestWorkerLabel + "=" + f.store.guests.id
			}
			var name, running string
			waitFor(t, func() bool {
				if name = strings.TrimSpace(docker("ps", filter, "--filter=status=running", "--format={{.Names}}")); name == "" {
					return false
				}
				// The container may be on its way to a new start.
				var out bytes.Buffer
				_ = runDocker(t.Context(), nil, nil, &out, io.Discard, "top", name, "-eo", "pid,args")
				running = out.String()
				return strings.Contains(running, "sleep 15\n")
			})
			host, err := processes(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for what, text := range map[string]string{
				"docker top": running, "docker inspect": docker("inspect", name), "the host's processes": host,
			} {
				if secret := newVariables(testVariables()).in([]byte(text)); secret != "" {
					t.Errorf("%s shows %s", what, secret)
				}
			}
			f.waitIdle()
			if last := f.status(scope).LastExec; last == nil || last.Output != "[WORD]\n[WORD]\n" {
				t.Fatalf("the background command answered %+v", last)
			}
			noSecrets(t, f.stateDir)
			if prepared {
				for _, i := range f.store.guests.images {
					if text := docker("image", "inspect", i.id) + docker("history", "--no-trunc", i.id); newVariables(testVariables()).in([]byte(text)) != "" {
						t.Error("the prepared image holds a secret")
					}
				}
			}
		})
	}
}

func processes(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "ps", "-axww", "-o", "args").Output()
	return string(out), err
}
