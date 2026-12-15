package agentgithub

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"net/http"
	"strings"
	"testing"
)

func TestReviewedDirectoryKeepsSiblingsAndReadsChecks(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	a.after = maps.Clone(a.files)
	a.after["pkg/run"] = File{Data: []byte("changed")}
	p := Patch{
		Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 3, Verified: true, OutputDigest: strings.Repeat("5", 64),
		Original: Files{"pkg/run": a.files["pkg/run"]}, Files: Files{"pkg/run": a.after["pkg/run"]},
	}
	root := treeID(a.files)
	blob := func(name string) entry {
		f := a.files[name]
		return entry{Path: name, Type: "blob", Mode: f.mode(), SHA: hex.EncodeToString(objectID("blob", f.Data))}
	}
	next := treeID(Files{"run": a.after["pkg/run"]})
	wrongHead := false
	a.fault = func(r *http.Request, key string) (int, any) {
		switch key {
		case "GET /git/trees/" + root:
			return 200, map[string]any{"sha": root, "tree": []entry{blob(".env.sample"), blob("pkg.txt"), {Type: "tree", Mode: "040000", Path: "pkg", SHA: treeID(Files{"run": a.files["pkg/run"]})}}}
		case "POST /git/trees":
			if a.counts[key] == 1 {
				a.checkBody(r, map[string]any{"tree": []any{map[string]string{"type": "blob", "mode": "100644", "path": "run", "content": "changed"}}})
				return 201, object{SHA: next}
			}
			a.checkBody(r, map[string]any{"base_tree": root, "tree": []any{map[string]string{"type": "tree", "mode": "040000", "path": "pkg", "sha": next}}})
			return 201, object{SHA: treeID(a.after)}
		case "GET /commits/" + headSHA + "/check-runs":
			head := headSHA
			if wrongHead {
				head = baseSHA
			}
			return 200, map[string]any{"total_count": 1, "check_runs": []checkRun{{Name: "test", SHA: head, Status: "in_progress"}}}
		}
		return -1, nil
	}
	approved, err := p.Review()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{".github", "pkg/../pkg", "other"} {
		if _, err := c.PublishDirectory(t.Context(), bad, p, approved, "change", "reviewed"); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := c.PublishDirectory(t.Context(), "pkg", p, approved+"forged", "change", "reviewed"); err == nil {
		t.Fatal("accepted different review")
	}
	if len(a.counts) != 0 {
		t.Fatal("used GitHub before checking approval")
	}
	altered := p
	altered.Original = Files{"pkg/run": {Data: []byte("wrong")}}
	fake, _ := altered.Review()
	if _, err := c.PublishDirectory(t.Context(), "pkg", altered, fake, "change", "reviewed"); err == nil || a.counts["POST /git/trees"] != 0 {
		t.Fatal("changed preimage was accepted")
	}
	for range 2 {
		pr, err := c.PublishDirectory(t.Context(), "pkg", p, approved, "change", "reviewed")
		if err != nil || pr.Commit != headSHA {
			t.Fatalf("pr %+v: %v", pr, err)
		}
	}
	if a.counts["POST /pulls"] != 1 {
		t.Fatal("duplicated PR")
	}
	if _, err := c.Checks(t.Context(), taskID, baseSHA); err != nil {
		t.Fatal(err)
	}
	wrongHead = true
	if _, err := c.Checks(t.Context(), taskID, baseSHA); err == nil {
		t.Fatal("wrong check head")
	}
}

func TestBrokerRevocation(t *testing.T) {
	t.Parallel()
	_, a := setup(t)
	revoked := errors.New("disconnected")
	c, err := NewBroker(repository, "main", func(context.Context) (string, error) { return "", revoked })
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = a
	if _, err := c.Checks(t.Context(), taskID, baseSHA); !errors.Is(err, revoked) || len(a.counts) > 0 {
		t.Fatal("revoked grant sent traffic")
	}
}

func TestDirectoryPreflightAndFetch(t *testing.T) {
	t.Parallel()
	const dir = "services/parser"
	c, a := setup(t)
	run := a.files["pkg/run"]
	a.files = Files{dir + "/run": run, "services/private": {Data: []byte("unrelated")}, "docs/reference": {}}
	root := treeID(a.files)
	services := treeID(Files{"parser/run": run, "private": a.files["services/private"]})
	parser := treeID(Files{"run": run})
	tree := func(name, id string) entry {
		return entry{Path: name, Mode: "040000", Type: "tree", SHA: id}
	}
	blob := func(name string, f File) entry {
		return entry{Path: name, Mode: f.mode(), Type: "blob", SHA: hex.EncodeToString(objectID("blob", f.Data)), Size: new(len(f.Data))}
	}
	var fault string
	a.fault = func(r *http.Request, key string) (int, any) {
		if key == "GET /git/ref/heads/main" && fault == "moved" {
			return 200, reference{Ref: "refs/heads/main", Object: object{SHA: headSHA, Type: "commit"}}
		}
		id, ok := strings.CutPrefix(key, "GET /git/trees/")
		if !ok {
			return -1, nil
		}
		if (r.URL.Query().Get("recursive") == "1") != (id == parser) {
			t.Errorf("wrong recursive request for %s", id)
		}
		var entries []entry
		switch id {
		case root:
			entries = []entry{tree("docs", treeID(Files{"reference": {}})), tree("services", services)}
			if fault == "tamper" {
				entries[0].SHA = headSHA
			}
		case services:
			entries = []entry{tree("parser", parser), blob("private", a.files["services/private"])}
			if fault == "link" {
				entries[0].Mode = "120000"
			}
		case parser:
			entries = []entry{blob("run", run)}
			if fault == "wrong file" {
				entries[0].Path = "moved"
			}
		default:
			t.Fatal("read outside selected directory")
		}
		return 200, map[string]any{"sha": id, "tree": entries, "truncated": fault == "truncated"}
	}
	for _, bad := range []string{"../path", ".github/actions", "/services"} {
		if _, err := c.Preflight(t.Context(), bad); err == nil {
			t.Fatal(bad)
		}
		if _, err := c.Fetch(t.Context(), baseSHA, bad); err == nil {
			t.Fatal(bad)
		}
	}
	if len(a.counts) != 0 {
		t.Fatal("invalid directory used GitHub")
	}
	info, err := c.Preflight(t.Context(), dir)
	if err != nil || info != (SourceInfo{SHA: baseSHA, Files: 1, Bytes: len(run.Data)}) {
		t.Fatalf("preflight = %+v, %v", info, err)
	}
	for _, fault = range []string{"moved", "truncated", "link", "tamper"} {
		if _, err := c.Fetch(t.Context(), info.SHA, dir); err == nil {
			t.Fatal(fault)
		}
	}
	for key := range a.counts {
		if strings.Contains(key, "/blobs/") {
			t.Fatal("downloaded a blob before validating the listing")
		}
	}
	fault = "wrong file"
	if _, err := c.Fetch(t.Context(), info.SHA, dir); err == nil {
		t.Fatal("accepted forged subtree")
	}
	fault = ""
	got, err := c.Fetch(t.Context(), info.SHA, dir)
	if err != nil || len(got) != 1 || !got[dir+"/run"].Executable || string(got[dir+"/run"].Data) != string(run.Data) {
		t.Fatalf("checkout = %v, %v", got, err)
	}
	for key := range a.counts {
		if strings.Contains(key, "/blobs/") && key != "GET /git/blobs/"+blob("run", run).SHA {
			t.Fatal("downloaded sibling contents")
		}
	}
}

func TestDeltaAndPublishDirectoryDelta(t *testing.T) {
	t.Parallel()
	const dir = "pkg"
	c, a := setup(t)
	large := File{Data: []byte(strings.Repeat("x", 64<<10))}
	a.files = Files{
		"README.md":         {Data: []byte("root\n")},
		dir + "/big.txt":    large,
		dir + "/drop.txt":   {Data: []byte("drop\n")},
		dir + "/change.txt": {Data: []byte("line1\nold\nline3\n")},
	}
	origSubtree := Files{
		"big.txt":    large,
		"drop.txt":   a.files[dir+"/drop.txt"],
		"change.txt": a.files[dir+"/change.txt"],
	}
	origPkgSHA := treeID(origSubtree)
	rootSHA := treeID(a.files)
	afterPkg := Files{
		"big.txt":    large,
		"change.txt": {Data: []byte("line1\nnew\nline3\n")},
		"added.txt":  {Data: []byte("added\n"), Executable: true},
	}
	nextPkgSHA := treeID(afterPkg)
	afterRoot := Files{
		"README.md":         a.files["README.md"],
		dir + "/big.txt":    large,
		dir + "/change.txt": afterPkg["change.txt"],
		dir + "/added.txt":  afterPkg["added.txt"],
	}
	afterRootSHA := treeID(afterRoot)
	p := Patch{
		Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 4, Verified: true, OutputDigest: strings.Repeat("5", 64),
		Original: Files{
			dir + "/big.txt":    large,
			dir + "/drop.txt":   a.files[dir+"/drop.txt"],
			dir + "/change.txt": a.files[dir+"/change.txt"],
		},
		Files: Files{
			dir + "/big.txt":    large,
			dir + "/change.txt": afterPkg["change.txt"],
			dir + "/added.txt":  afterPkg["added.txt"],
		},
	}
	delta, err := p.Delta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if delta.OriginalTreeSHA != origPkgSHA || len(delta.Changed) != 2 || len(delta.OriginalChanged) != 2 || len(delta.Deleted) != 1 {
		t.Fatalf("unexpected delta: %+v", delta)
	}
	if _, hasBig := delta.Changed[dir+"/big.txt"]; hasBig {
		t.Fatal("delta carried unchanged 64 KiB file")
	}
	wantReview, err := p.Review()
	if err != nil {
		t.Fatal(err)
	}
	gotReview, err := delta.Review()
	if err != nil || gotReview != wantReview {
		t.Fatalf("delta review mismatch:\ngot:\n%s\nwant:\n%s\nerr=%v", gotReview, wantReview, err)
	}

	const advancedBase = "4444444444444444444444444444444444444444"
	blobEntry := func(name string, f File) entry {
		return entry{Path: name, Type: "blob", Mode: f.mode(), SHA: hex.EncodeToString(objectID("blob", f.Data)), Size: new(len(f.Data))}
	}
	compareStatus := "ahead"
	compareBehind := 0
	a.after = afterRoot
	a.fault = func(r *http.Request, key string) (int, any) {
		switch key {
		case "GET /git/ref/heads/main":
			return 200, reference{Ref: "refs/heads/main", Object: object{SHA: advancedBase, Type: "commit"}}
		case "GET /compare/" + baseSHA + "..." + advancedBase:
			return 200, map[string]any{"status": compareStatus, "behind_by": compareBehind}
		case "GET /git/trees/" + rootSHA:
			return 200, map[string]any{"sha": rootSHA, "tree": []entry{
				blobEntry("README.md", a.files["README.md"]),
				{Type: "tree", Mode: "040000", Path: dir, SHA: origPkgSHA},
			}}
		case "GET /git/trees/" + origPkgSHA:
			if r.URL.Query().Get("recursive") != "1" {
				a.t.Error("expected recursive=1 on subtree")
			}
			return 200, map[string]any{"sha": origPkgSHA, "tree": []entry{
				blobEntry("big.txt", large),
				blobEntry("drop.txt", a.files[dir+"/drop.txt"]),
				blobEntry("change.txt", a.files[dir+"/change.txt"]),
			}}
		case "POST /git/trees":
			if a.counts[key] == 1 {
				a.checkBody(r, map[string]any{"tree": []any{
					map[string]string{"path": "added.txt", "type": "blob", "mode": "100755", "content": "added\n"},
					map[string]string{"path": "big.txt", "type": "blob", "mode": "100644", "sha": hex.EncodeToString(objectID("blob", large.Data))},
					map[string]string{"path": "change.txt", "type": "blob", "mode": "100644", "content": "line1\nnew\nline3\n"},
				}})
				return 201, object{SHA: nextPkgSHA}
			}
			a.checkBody(r, map[string]any{"base_tree": rootSHA, "tree": []any{map[string]string{"type": "tree", "mode": "040000", "path": dir, "sha": nextPkgSHA}}})
			return 201, object{SHA: afterRootSHA}
		case "POST /git/commits":
			return 201, commit{SHA: headSHA, Tree: object{SHA: afterRootSHA}, Parents: []object{{SHA: baseSHA}}}
		case "POST /pulls":
			pr := a.pull("open")
			pr.Base.SHA = advancedBase
			a.pulls = []pull{pr}
			return 201, pr
		}
		return -1, nil
	}

	// Reject tampered preimage or OriginalTreeSHA before mutating anything.
	badDelta := delta
	badDelta.OriginalTreeSHA = strings.Repeat("9", 40)
	if _, err := c.PublishDirectoryDelta(t.Context(), dir, badDelta, wantReview, "change", "reviewed"); err == nil {
		t.Fatal("accepted wrong OriginalTreeSHA")
	}
	compareStatus, compareBehind = "diverged", 1
	if _, err := c.PublishDirectoryDelta(t.Context(), dir, delta, wantReview, "change", "reviewed"); err == nil {
		t.Fatal("accepted diverged base branch")
	}
	compareStatus, compareBehind = "ahead", 0

	pr, err := c.PublishDirectoryDelta(t.Context(), dir, delta, wantReview, "change", "reviewed")
	if err != nil || pr.Number != 23 {
		t.Fatalf("PublishDirectoryDelta = %+v, %v", pr, err)
	}
	for key := range a.counts {
		if strings.Contains(key, "/blobs/") {
			t.Fatalf("unexpected blob request %s", key)
		}
	}
}
