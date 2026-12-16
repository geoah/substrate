package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

func TestActorAssignmentSurvivesRootFSRestore(t *testing.T) {
	g := taskGuest{work: t.TempDir(), state: t.TempDir(), sha: strings.Repeat("a", 40)}
	if err := os.Mkdir(filepath.Join(g.work, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.work, "src", "file"), []byte("body"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := guestHandler(&g, "src", "make test", false)
	for path, want := range map[string]int{"/ready": 204, "/wakeup": 200} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatal(path, rec.Code)
		}
	}
	call := func(req agentguest.Request, ok bool) {
		t.Helper()
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/run", bytes.NewReader(raw)))
		if (rec.Code == http.StatusOK) != ok {
			t.Fatal(rec.Code, rec.Body)
		}
		if ok {
			var out agentguest.Response
			if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Binding != req.Binding || string(out.Files["src/file"].Data) != "body" {
				t.Fatal(rec.Body)
			}
		}
	}
	a := agentguest.Request{Binding: agentguest.Binding{Task: strings.Repeat("1", 32), Revision: 1}, SHA: g.sha, Directory: "src", Initialize: true}
	bad := a
	bad.Check = "other"
	call(bad, false)
	bad = a
	bad.SHA = strings.Repeat("b", 40)
	call(bad, false)
	call(a, true)
	restored := taskGuest{work: g.work, state: g.state, sha: g.sha}
	handler = guestHandler(&restored, "src", "make test", false)
	call(a, false)
	a.Initialize = false
	if restored.bind(a) == nil {
		t.Fatal("accepted replay")
	}
	a.Revision = 3
	bad = a
	bad.Task = strings.Repeat("2", 32)
	if restored.bind(bad) == nil {
		t.Fatal("changed task")
	}
	if err := restored.bind(a); err != nil {
		t.Fatal(err)
	}
	a.Revision--
	if restored.bind(a) == nil {
		t.Fatal("accepted older request")
	}
	if _, err := os.Stat(filepath.Join(g.state, "binding.pending")); !os.IsNotExist(err) {
		t.Fatal("left temporary binding.pending behind")
	}
}

func TestGuestAllowExecGateAndRootScope(t *testing.T) {
	work := t.TempDir()
	state := t.TempDir()
	headSHA, wantTree := initTestGitRepo(t, work, map[string]string{
		".github/workflows/ci.yml": "name: ci\n",
		"README.md":                "base\n",
	})
	g := taskGuest{work: work, state: state, sha: headSHA}
	doReq := func(h http.Handler, req agentguest.Request) (int, agentguest.Response) {
		body, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/run", bytes.NewReader(body)))
		var out agentguest.Response
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	disabled := guestHandler(&g, ".", "true", false)
	initReq := agentguest.Request{
		Binding: agentguest.Binding{Task: strings.Repeat("3", 32), Revision: 1},
		SHA:     headSHA, Directory: ".", Initialize: true,
	}
	code, initResp := doReq(disabled, initReq)
	if code != http.StatusOK || initResp.TreeSHA != wantTree || len(initResp.Files) != 1 || initResp.Files[".github/workflows/ci.yml"].Data != nil {
		t.Fatalf("root init: code=%d resp=%+v", code, initResp)
	}

	execReq := agentguest.Request{
		Binding: agentguest.Binding{Task: initReq.Task, Revision: 2},
		SHA:     headSHA, Directory: ".", Command: "echo exec-ok", DeltaOnly: true,
	}
	if code, _ := doReq(disabled, execReq); code != http.StatusBadRequest {
		t.Fatalf("disabled allowExec code = %d, want 400", code)
	}
	disposable := guestHandler(nil, ".", "true", true)
	if code, _ := doReq(disposable, agentguest.Request{Directory: ".", Command: "echo nope"}); code != http.StatusBadRequest {
		t.Fatalf("disposable guest allowed Command: code=%d", code)
	}

	enabled := guestHandler(&g, ".", "true", true)
	both := execReq
	both.Check = "true"
	if code, _ := doReq(enabled, both); code != http.StatusBadRequest {
		t.Fatalf("accepted request with both Check and Command: code=%d", code)
	}
	execReq.Revision = 3
	execReq.Files = agentgithub.Files{"README.md": {Data: []byte("live-edit\n")}}
	execReq.Command = "cat README.md && echo exec-ok"
	code, execResp := doReq(enabled, execReq)
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		if code != http.StatusOK || execResp.ExitCode != 0 || execResp.Output != "live-edit\nexec-ok\n" {
			t.Fatalf("root exec with allowExec: code=%d resp=%+v", code, execResp)
		}
		return
	}
	// Non-Linux (and unprivileged test processes) cannot switch UID for stateful checks,
	// so verify guestHandler admitted the request and installed the root delta before runCheck.
	if code != http.StatusInternalServerError {
		t.Fatalf("expected stateful guest runCheck rejection on non-root/non-linux, got code=%d resp=%+v", code, execResp)
	}
	if raw, err := os.ReadFile(filepath.Join(work, "README.md")); err != nil || string(raw) != "live-edit\n" {
		t.Fatalf("installRoot did not apply delta before runCheck: %q, %v", raw, err)
	}
	res, err := runCheck(t.Context(), work, execReq.Command, false)
	if err != nil || res.ExitCode != 0 || res.Output != "live-edit\nexec-ok\n" {
		t.Fatalf("runCheck on installed root: %+v, %v", res, err)
	}
}
