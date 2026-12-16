package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	handler := guestHandler(&g, "src", "make test")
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
	handler = guestHandler(&restored, "src", "make test")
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
