package kinds_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/vocabulary"
)

type recordedWrite struct {
	Op         string         `json:"op"`
	Kind       string         `json:"kind"`
	ID         string         `json:"id"`
	IfAbsent   bool           `json:"if_absent,omitempty"`
	Properties map[string]any `json:"properties"`
}

type pyCallResult struct {
	OK     bool            `json:"ok"`
	Error  string          `json:"error,omitempty"`
	Output map[string]any  `json:"output,omitempty"`
	Writes []recordedWrite `json:"writes,omitempty"`
}

const fetchURLHarnessPy = `
import importlib.util
import json
import os
import sys

def _load_ids():
    host_path = os.path.abspath(os.path.join("..", "internal", "runner", "host.py"))
    spec = importlib.util.spec_from_file_location("substrate_runner_host", host_path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.Ids()

class _Effects:
    def __init__(self, writes):
        self._writes = writes

    def put(self, kind, rid, properties=None, if_absent=False):
        self._writes.append({
            "op": "put",
            "kind": kind,
            "id": rid,
            "if_absent": bool(if_absent),
            "properties": properties or {},
        })

    def patch(self, kind, rid, properties=None):
        self._writes.append({
            "op": "patch",
            "kind": kind,
            "id": rid,
            "properties": properties or {},
        })

class _Host:
    def __init__(self, writes):
        self.ids = _load_ids()
        self.effects = _Effects(writes)

def main():
    mod_dir, source_path, input_json = sys.argv[1], sys.argv[2], sys.argv[3]
    if mod_dir:
        sys.path.insert(0, mod_dir)
    with open(source_path, "r", encoding="utf-8") as fh:
        source = fh.read()
    payload = json.loads(input_json)
    writes = []
    ns = {}
    try:
        exec(compile(source, source_path, "exec"), ns)
        res = ns["main"](payload, _Host(writes))
        out = (res or {}).get("output") if isinstance(res, dict) else res
        print(json.dumps({"ok": True, "output": out, "writes": writes}))
    except Exception as exc:
        print(json.dumps({"ok": False, "error": str(exc), "writes": writes}))

if __name__ == "__main__":
    main()
`

func loadInstalledFunction(t *testing.T, pkgID, fnID string) (*vocabulary.Function, map[string]string) {
	t.Helper()
	reg := loadSeed(t)
	cat := shippedCatalog(t)
	byPkg := bundlesByID(cat)
	b := shippedBundle(t, cat, pkgID)
	if err := installClosure(reg, byPkg, b, map[string]bool{}); err != nil {
		t.Fatalf("install closure %s: %v", pkgID, err)
	}
	fn, err := reg.ResolveFunction(fnID)
	if err != nil {
		t.Fatalf("resolve %s: %v", fnID, err)
	}
	vb, ok := reg.BundleOf(pkgID)
	if !ok {
		t.Fatalf("bundle %s missing after install", pkgID)
	}
	return fn, vb.Modules
}

func runBundledFetchURL(t *testing.T, fn *vocabulary.Function, modules map[string]string, input map[string]any) pyCallResult {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH")
	}
	dir := t.TempDir()
	modDir := filepath.Join(dir, "modules")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatalf("mkdir modules: %v", err)
	}
	for name, body := range modules {
		if err := os.WriteFile(filepath.Join(modDir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write module %s: %v", name, err)
		}
	}
	harnessPath := filepath.Join(dir, "harness.py")
	if err := os.WriteFile(harnessPath, []byte(fetchURLHarnessPy), 0o600); err != nil {
		t.Fatalf("write harness: %v", err)
	}
	srcPath := filepath.Join(dir, "fn.py")
	if err := os.WriteFile(srcPath, []byte(fn.Source), 0o600); err != nil {
		t.Fatalf("write source: %v", err)
	}
	rawIn, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	out, err := exec.Command(python, harnessPath, modDir, srcPath, string(rawIn)).CombinedOutput()
	if err != nil {
		t.Fatalf("python harness failed (%v): %s", err, string(out))
	}
	var res pyCallResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("decode harness output %q: %v", string(out), err)
	}
	return res
}

func hasWrite(writes []recordedWrite, op, kind, id string) bool {
	for _, w := range writes {
		if w.Op == op && w.Kind == kind && w.ID == id {
			return true
		}
	}
	return false
}

func TestFetchURLGitHub(t *testing.T) {
	const (
		pkg = "providers.substrate.reamde.dev/github"
		aid = "acct-gh-1"
	)
	fn, modules := loadInstalledFunction(t, pkg, pkg+"/githubfetchurl")

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer gh-secret-tok" {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		repo := map[string]any{
			"id": 100, "node_id": "R_100", "name": "widgets", "full_name": "acme/widgets",
			"private": false, "description": "Widgets", "default_branch": "main",
			"visibility": "public", "html_url": "https://github.com/acme/widgets",
			"url":        "https://api.github.com/repos/acme/widgets",
			"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-02T00:00:00Z",
			"owner": map[string]any{"id": 1, "node_id": "U_1", "login": "acme", "type": "Organization"},
		}
		author := map[string]any{"id": 2, "node_id": "U_2", "login": "ada", "type": "User"}
		switch r.URL.Path {
		case "/repos/acme/widgets":
			_ = json.NewEncoder(w).Encode(repo)
		case "/repos/acme/widgets/pulls/42":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 20042, "node_id": "PR_20042", "number": 42, "title": "Fix widget sync",
				"state": "open", "body": "Adds parity check.", "html_url": "https://github.com/acme/widgets/pull/42",
				"user": author, "draft": false, "merged": false, "additions": 10, "deletions": 2, "changed_files": 1,
				"created_at": "2026-01-02T00:00:00Z", "updated_at": "2026-01-03T00:00:00Z",
				"head": map[string]any{"label": "ada:fix", "ref": "fix", "sha": "abc123", "user": author, "repo": repo},
				"base": map[string]any{"label": "acme:main", "ref": "main", "sha": "def456", "user": repo["owner"], "repo": repo},
			})
		case "/repos/acme/widgets/pulls/42/reviews":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 901, "node_id": "RV_901", "state": "APPROVED", "body": "LGTM", "user": author,
					"html_url": "https://github.com/acme/widgets/pull/42#pullrequestreview-901", "submitted_at": "2026-01-03T01:00:00Z",
				},
			})
		case "/repos/acme/widgets/commits/abc123/check-runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"check_runs": []map[string]any{{"name": "ci", "status": "completed", "conclusion": "success"}},
			})
		case "/repos/acme/widgets/issues/7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 30007, "node_id": "I_30007", "number": 7, "title": "Track bug",
				"state": "open", "body": "Details here.", "html_url": "https://github.com/acme/widgets/issues/7",
				"user": author, "created_at": "2026-01-02T00:00:00Z", "updated_at": "2026-01-03T00:00:00Z",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := func(base string) map[string]any {
		return map[string]any{
			"inputs": map[string]any{
				"client": map[string]any{"properties": map[string]any{"apiBase": base}},
			},
			"accounts": []map[string]any{
				{"id": aid, "token": "gh-secret-tok", "properties": map[string]any{"enabledPullRequests": true}},
			},
		}
	}

	// 1. PR URL + ID parity against githubsync's runner.ExternalID formulas.
	prRes := runBundledFetchURL(t, fn, modules, map[string]any{
		"args":   map[string]any{"url": "https://github.com/acme/widgets/pull/42?w=1"},
		"config": cfg(srv.URL),
	})
	if !prRes.OK {
		t.Fatalf("PR fetch failed: %s", prRes.Error)
	}
	wantPullID := runner.ExternalID("github", aid, "pull/20042")
	wantRepoID := runner.ExternalID("github", aid, "repo/100")
	wantUserID := runner.ExternalID("github", aid, "user/2")
	wantReviewID := runner.ExternalID("github", aid, "review/901")
	if got := prRes.Output["id"]; got != wantPullID {
		t.Fatalf("PR id = %v, want %s (githubsync pull/<id> parity)", got, wantPullID)
	}
	if prRes.Output["ref"] != pkg+"/pullrequest/"+wantPullID {
		t.Fatalf("PR ref = %v", prRes.Output["ref"])
	}
	if prRes.Output["reviewsSummary"] != "ada: APPROVED" {
		t.Fatalf("reviewsSummary = %v, want ada: APPROVED", prRes.Output["reviewsSummary"])
	}
	if prRes.Output["checksSummary"] != "all 1 check(s) passed" {
		t.Fatalf("checksSummary = %v", prRes.Output["checksSummary"])
	}
	for _, w := range []struct{ kind, id string }{
		{pkg + "/repository", wantRepoID},
		{pkg + "/user", wantUserID},
		{pkg + "/pullrequest", wantPullID},
		{pkg + "/review", wantReviewID},
	} {
		if !hasWrite(prRes.Writes, "put", w.kind, w.id) {
			t.Fatalf("missing put(%s, %s)", w.kind, w.id)
		}
	}

	// 2. Issue URL + ID parity.
	issueRes := runBundledFetchURL(t, fn, modules, map[string]any{
		"args":   map[string]any{"url": "https://github.com/acme/widgets/issues/7"},
		"config": cfg(srv.URL),
	})
	if !issueRes.OK {
		t.Fatalf("issue fetch failed: %s", issueRes.Error)
	}
	wantIssueID := runner.ExternalID("github", aid, "issue/30007")
	if issueRes.Output["id"] != wantIssueID || issueRes.Output["ref"] != pkg+"/issue/"+wantIssueID {
		t.Fatalf("issue output mismatch: %v (want id %s)", issueRes.Output, wantIssueID)
	}

	// 3. Invalid URL and origin-pinning refusal before any HTTP call.
	beforeHits := hits.Load()
	for _, tc := range []struct {
		name, url, apiBase, wantSub string
	}{
		{"wrong-host", "https://evil.example/acme/widgets/pull/42", srv.URL, "Not a github.com URL"},
		{"non-item-path", "https://github.com/acme/widgets/blob/main/README.md", srv.URL, "URL must name"},
		{"non-loopback-apiBase", "https://github.com/acme/widgets/pull/42", "https://evil.example", "refused origin"},
		{"creds-in-apiBase", "https://github.com/acme/widgets/pull/42", "http://u:p@127.0.0.1:8080", "credentials"},
	} {
		res := runBundledFetchURL(t, fn, modules, map[string]any{
			"args":   map[string]any{"url": tc.url},
			"config": cfg(tc.apiBase),
		})
		if res.OK || !strings.Contains(res.Error, tc.wantSub) {
			t.Fatalf("%s: got ok=%v err=%q, want substring %q", tc.name, res.OK, res.Error, tc.wantSub)
		}
	}
	if hits.Load() != beforeHits {
		t.Fatalf("expected 0 HTTP requests on invalid URL / origin refusal, got %d", hits.Load()-beforeHits)
	}
}

func TestFetchURLLinear(t *testing.T) {
	const (
		pkg = "providers.substrate.reamde.dev/linear"
		aid = "acct-lin-1"
	)
	fn, modules := loadInstalledFunction(t, pkg, pkg+"/linearfetchurl")

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "lin-secret-key" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var req struct {
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if req.Variables["id"] != "ENG-123" {
			http.Error(w, "unexpected issue id", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"issue": map[string]any{
					"id": "lin-issue-uuid", "number": 123, "identifier": "ENG-123",
					"title": "Ship SOC 2 evidence", "description": "Collect logs.",
					"url": "https://linear.app/acme/issue/ENG-123/ship-soc-2-evidence", "priority": 2,
					"createdAt": "2026-01-01T00:00:00Z", "updatedAt": "2026-01-02T00:00:00Z",
					"team":     map[string]any{"id": "lin-team-uuid", "name": "Engineering", "key": "ENG"},
					"state":    map[string]any{"id": "lin-state-uuid", "name": "In Progress", "type": "started"},
					"assignee": map[string]any{"id": "lin-user-uuid", "name": "Chris Example", "displayName": "Chris"},
					"project":  map[string]any{"id": "lin-proj-uuid", "name": "SOC 2 Compliance"},
				},
			},
		})
	}))
	defer srv.Close()

	cfg := func(base string) map[string]any {
		return map[string]any{
			"inputs": map[string]any{
				"connector": map[string]any{"properties": map[string]any{"apiKey": "lin-secret-key", "apiBase": base}},
			},
			"accounts": []map[string]any{
				{"id": aid, "properties": map[string]any{"enabledIssues": true}},
			},
		}
	}

	res := runBundledFetchURL(t, fn, modules, map[string]any{
		"args":   map[string]any{"url": "https://linear.app/acme/issue/ENG-123/ship-soc-2-evidence"},
		"config": cfg(srv.URL),
	})
	if !res.OK {
		t.Fatalf("linear fetch failed: %s", res.Error)
	}
	wantIssueID := runner.ExternalID("linear", aid, "issue/lin-issue-uuid")
	wantTeamID := runner.ExternalID("linear", aid, "team/lin-team-uuid")
	wantStateID := runner.ExternalID("linear", aid, "workflowstate/lin-state-uuid")
	wantUserID := runner.ExternalID("linear", aid, "user/lin-user-uuid")
	if res.Output["id"] != wantIssueID || res.Output["ref"] != pkg+"/issue/"+wantIssueID {
		t.Fatalf("linear output id/ref = %v/%v, want %s", res.Output["id"], res.Output["ref"], wantIssueID)
	}
	if res.Output["project"] != "SOC 2 Compliance" || res.Output["assignee"] != "Chris Example" {
		t.Fatalf("unexpected linear output: %v", res.Output)
	}
	for _, w := range []struct{ kind, id string }{
		{pkg + "/team", wantTeamID},
		{pkg + "/workflowstate", wantStateID},
		{pkg + "/user", wantUserID},
		{pkg + "/issue", wantIssueID},
	} {
		if !hasWrite(res.Writes, "put", w.kind, w.id) {
			t.Fatalf("missing put(%s, %s)", w.kind, w.id)
		}
	}

	beforeHits := hits.Load()
	for _, tc := range []struct {
		name, url, apiBase, wantSub string
	}{
		{"wrong-host", "https://evil.example/acme/issue/ENG-123", srv.URL, "Not a linear.app URL"},
		{"bad-path", "https://linear.app/acme/project/soc2", srv.URL, "URL must name"},
		{"non-loopback-apiBase", "https://linear.app/acme/issue/ENG-123", "https://evil.example", "non-Linear origin"},
	} {
		bad := runBundledFetchURL(t, fn, modules, map[string]any{
			"args":   map[string]any{"url": tc.url},
			"config": cfg(tc.apiBase),
		})
		if bad.OK || !strings.Contains(bad.Error, tc.wantSub) {
			t.Fatalf("%s: got ok=%v err=%q, want %q", tc.name, bad.OK, bad.Error, tc.wantSub)
		}
	}
	if hits.Load() != beforeHits {
		t.Fatalf("expected 0 HTTP requests on invalid URL / origin refusal")
	}
}

func TestFetchURLGoogle(t *testing.T) {
	const (
		pkg = "providers.substrate.reamde.dev/google"
		aid = "acct-g-1"
		me  = "ada@example.com"
	)
	fn, modules := loadInstalledFunction(t, pkg, pkg+"/googlefetchurl")

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer g-tok-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/drive/v3/files/doc-123":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "doc-123", "name": "SOC 2 Spec",
				"mimeType":     "application/vnd.google-apps.document",
				"modifiedTime": "2026-01-03T00:00:00Z",
				"webViewLink":  "https://docs.google.com/document/d/doc-123/edit",
				"owners":       []map[string]any{{"emailAddress": me, "displayName": "Ada Example", "me": true}},
			})
		case "/drive/v3/files/doc-123/export":
			w.Header().Set("Content-Type", "text/markdown")
			_, _ = w.Write([]byte("# SOC 2 Plan\nKey milestone.\n"))
		case "/drive/v3/files/bin-789":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "bin-789", "name": "Evidence.pdf",
				"mimeType":     "application/pdf",
				"modifiedTime": "2026-01-03T00:00:00Z",
				"webViewLink":  "https://drive.google.com/file/d/bin-789/view",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := func(base string) map[string]any {
		return map[string]any{
			"inputs": map[string]any{
				"client": map[string]any{"properties": map[string]any{"apiBase": base}},
			},
			"accounts": []map[string]any{{
				"id":    aid,
				"token": "g-tok-test",
				"properties": map[string]any{
					"email":         me,
					"enabledDrive":  true,
					"grantedScopes": []string{"https://www.googleapis.com/auth/drive.readonly"},
				},
			}},
		}
	}

	// 1. Google Doc URL with /edit query -> exported markdown + syncdrive ID parity.
	docRes := runBundledFetchURL(t, fn, modules, map[string]any{
		"args":   map[string]any{"url": "https://docs.google.com/document/d/doc-123/edit?usp=sharing"},
		"config": cfg(srv.URL),
	})
	if !docRes.OK {
		t.Fatalf("google doc fetch failed: %s", docRes.Error)
	}
	wantFileID := runner.ExternalID("gdrive-file", aid, "doc-123")
	wantAddrID := runner.ExternalID("google-address", aid, me)
	if docRes.Output["id"] != wantFileID || docRes.Output["ref"] != pkg+"/drivefile/"+wantFileID {
		t.Fatalf("google doc id/ref = %v/%v, want %s", docRes.Output["id"], docRes.Output["ref"], wantFileID)
	}
	if !strings.Contains(docRes.Output["content"].(string), "SOC 2 Plan") {
		t.Fatalf("unexpected doc content: %v", docRes.Output["content"])
	}
	if !hasWrite(docRes.Writes, "put", pkg+"/drivefile", wantFileID) {
		t.Fatalf("missing drivefile write %s", wantFileID)
	}
	if !hasWrite(docRes.Writes, "put", pkg+"/emailaddress", wantAddrID) {
		t.Fatalf("missing emailaddress write %s", wantAddrID)
	}

	// 2. Drive ?id= URL for binary mime returns note without failing.
	binRes := runBundledFetchURL(t, fn, modules, map[string]any{
		"args":   map[string]any{"url": "https://drive.google.com/open?id=bin-789"},
		"config": cfg(srv.URL),
	})
	if !binRes.OK || binRes.Output["note"] == nil {
		t.Fatalf("expected metadata-only note for binary drive file, got ok=%v out=%v err=%s", binRes.OK, binRes.Output, binRes.Error)
	}

	// 3. Invalid URLs & non-loopback apiBase refusal before sending requests.
	beforeHits := hits.Load()
	for _, tc := range []struct {
		name, url, apiBase, wantSub string
	}{
		{"wrong-host", "https://evil.example/document/d/doc-123/edit", srv.URL, "Not a Google Docs/Drive URL"},
		{"missing-id", "https://drive.google.com/drive/my-drive", srv.URL, "Could not extract Google file id"},
		{"non-loopback-apiBase", "https://docs.google.com/document/d/doc-123/edit", "https://evil.example", "only a loopback host"},
	} {
		bad := runBundledFetchURL(t, fn, modules, map[string]any{
			"args":   map[string]any{"url": tc.url},
			"config": cfg(tc.apiBase),
		})
		if bad.OK || !strings.Contains(bad.Error, tc.wantSub) {
			t.Fatalf("%s: got ok=%v err=%q, want %q", tc.name, bad.OK, bad.Error, tc.wantSub)
		}
	}
	if hits.Load() != beforeHits {
		t.Fatalf("expected 0 HTTP requests on invalid URL / origin refusal")
	}
}
