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
	liveBase := advancedBase
	a.after = afterRoot
	a.fault = func(r *http.Request, key string) (int, any) {
		switch key {
		case "GET /git/ref/heads/main":
			return 200, reference{Ref: "refs/heads/main", Object: object{SHA: liveBase, Type: "commit"}}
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
			pr.Base.SHA = liveBase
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
	if _, err := c.PublishDirectoryDelta(t.Context(), dir, delta, wantReview, "change", "reviewed"); err == nil {
		t.Fatal("accepted changed base branch")
	}
	liveBase = baseSHA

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

func testRawTreeSHA(files Files) (rootSHA string, dirs map[string][]entry) {
	dirs = map[string][]entry{}
	var build func(prefix string) string
	build = func(prefix string) string {
		raw := map[string]rawTreeEntry{}
		list := []entry{}
		subDirs := map[string]bool{}
		for name, f := range files {
			rest, ok := name, prefix == ""
			if prefix != "" {
				rest, ok = strings.CutPrefix(name, prefix+"/")
			}
			if !ok {
				continue
			}
			seg, _, nested := strings.Cut(rest, "/")
			if !nested {
				id := objectID("blob", f.Data)
				raw[seg] = rawTreeEntry{name: seg, mode: f.mode(), sha: id}
				list = append(list, entry{Path: seg, Type: "blob", Mode: f.mode(), SHA: hex.EncodeToString(id), Size: new(len(f.Data))})
			} else if !subDirs[seg] {
				subDirs[seg] = true
				subPrefix := seg
				if prefix != "" {
					subPrefix = prefix + "/" + seg
				}
				subHex := build(subPrefix)
				subID, _ := hex.DecodeString(subHex)
				raw[seg] = rawTreeEntry{name: seg, mode: "40000", sha: subID}
				list = append(list, entry{Path: seg, Type: "tree", Mode: "040000", SHA: subHex})
			}
		}
		sha := hex.EncodeToString(treeHashEntries(raw))
		dirs[sha] = list
		return sha
	}
	rootSHA = build("")
	return rootSHA, dirs
}

func TestPublishRootDirectoryDeltaWithoutRecursiveAndBlocksWorkflows(t *testing.T) {
	c, a := setup(t)
	baseSHA := strings.Repeat("1", 40)
	headSHA := a.head().SHA
	baseTreeFiles := Files{
		".github/workflows/ci.yml": {Data: []byte("name: ci\n")},
		"README.md":                {Data: []byte("# Repo\n")},
		"old.txt":                  {Data: []byte("remove me\n")},
		"src/app.go":               {Data: []byte("package app\nconst v = 1\n")},
		"src/keep.txt":             {Data: []byte("untouched\n")},
	}
	afterTreeFiles := Files{
		".github/workflows/ci.yml": {Data: []byte("name: ci\n")},
		"README.md":                {Data: []byte("# Repo\n")},
		"src/app.go":               {Data: []byte("package app\nconst v = 2\n")},
		"src/keep.txt":             {Data: []byte("untouched\n")},
		"bin/tool":                 {Data: []byte("#!/bin/sh\n"), Executable: true},
	}
	rootBefore, treeEntries := testRawTreeSHA(baseTreeFiles)
	rootAfter, _ := testRawTreeSHA(afterTreeFiles)

	patch := Patch{
		Repository:   repository,
		Base:         "main",
		SHA:          baseSHA,
		Task:         "0123456789abcdef0123456789abcdef",
		Revision:     3,
		Verified:     true,
		OutputDigest: strings.Repeat("d", 64),
		Original: Files{
			"README.md":    baseTreeFiles["README.md"],
			"old.txt":      baseTreeFiles["old.txt"],
			"src/app.go":   baseTreeFiles["src/app.go"],
			"src/keep.txt": baseTreeFiles["src/keep.txt"],
		},
		Files: Files{
			"README.md":    afterTreeFiles["README.md"],
			"src/app.go":   afterTreeFiles["src/app.go"],
			"src/keep.txt": afterTreeFiles["src/keep.txt"],
			"bin/tool":     afterTreeFiles["bin/tool"],
		},
		OriginalTreeSHA: rootBefore,
	}
	delta, err := patch.Delta("")
	if err != nil {
		t.Fatal(err)
	}
	review, err := patch.Review()
	if err != nil {
		t.Fatal(err)
	}

	// Reject any .github edit in root delta mode before contacting GitHub.
	evilPatch := patch
	evilPatch.Files = Files{"src/app.go": afterTreeFiles["src/app.go"], ".github/workflows/evil.yml": {Data: []byte("x\n")}}
	evilDelta, err := evilPatch.Delta("")
	if err != nil {
		t.Fatal(err)
	}
	evilReview, _ := evilDelta.Review()
	if _, err := c.PublishDirectoryDelta(t.Context(), ".", evilDelta, evilReview, "Evil", "Body"); err == nil {
		t.Fatal("accepted .github edit in root delta mode")
	}

	a.after = afterTreeFiles
	a.fault = func(r *http.Request, key string) (int, any) {
		if r.URL.Query().Get("recursive") == "1" {
			a.t.Fatalf("unexpected recursive=1 tree fetch for root scope: %s", r.URL.String())
		}
		switch {
		case key == "GET /git/commits/"+baseSHA:
			return 200, commit{SHA: baseSHA, Tree: object{SHA: rootBefore}}
		case strings.HasPrefix(key, "GET /git/trees/"):
			sha := strings.TrimPrefix(key, "GET /git/trees/")
			if entries, ok := treeEntries[sha]; ok {
				return 200, map[string]any{"sha": sha, "tree": entries}
			}
		case key == "POST /git/trees":
			a.checkBody(r, map[string]any{
				"base_tree": rootBefore,
				"tree": []any{
					map[string]any{"path": "bin/tool", "type": "blob", "mode": "100755", "content": "#!/bin/sh\n"},
					map[string]any{"path": "src/app.go", "type": "blob", "mode": "100644", "content": "package app\nconst v = 2\n"},
					map[string]any{"path": "old.txt", "type": "blob", "mode": "100644", "sha": nil},
				},
			})
			return 201, object{SHA: rootAfter}
		case key == "POST /git/commits":
			return 201, commit{SHA: headSHA, Tree: object{SHA: rootAfter}, Parents: []object{{SHA: baseSHA}}}
		case key == "POST /pulls":
			p := a.pull("open")
			p.Head.SHA = headSHA
			a.pulls = []pull{p}
			return 201, p
		}
		return -1, nil
	}

	pr, err := c.PublishDirectoryDelta(t.Context(), ".", delta, review, "Root fix", "Body")
	if err != nil || pr.Number != 23 {
		t.Fatalf("PublishDirectoryDelta(\".\") = %+v, %v", pr, err)
	}
	for key := range a.counts {
		if strings.Contains(key, "/blobs/") {
			t.Fatalf("unexpected blob read %s", key)
		}
	}
}

func TestUpdatePullRequestAndDirectoryDelta(t *testing.T) {
	c, a := setup(t)
	baseSHA := strings.Repeat("1", 40)
	taskID := "0123456789abcdef0123456789abcdef"
	branch := "substrate/" + taskID
	head1 := strings.Repeat("4", 40)
	head2 := strings.Repeat("5", 40)
	foreignHead := strings.Repeat("9", 40)

	origFiles := source()
	files1 := Files{"src/file": {Data: []byte("v1\n")}}
	files2 := Files{"src/file": {Data: []byte("v2\n")}}
	treeBase, _ := testRawTreeSHA(origFiles)
	tree1, _ := testRawTreeSHA(files1)
	tree2, treeEntries2 := testRawTreeSHA(files2)
	_, _ = treeBase, treeEntries2

	branchHead := head1
	prState := "open"
	patchAttempt := 0
	foreignMove := false
	a.after = files2
	a.fault = func(r *http.Request, key string) (int, any) {
		switch {
		case key == "GET /pulls":
			p := a.pull(prState)
			p.Head.SHA = branchHead
			return 200, []pull{p}
		case key == "GET /git/ref/heads/"+branch:
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: branchHead, Type: "commit"}}
		case key == "GET /compare/"+baseSHA+"..."+head1:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case key == "GET /compare/"+baseSHA+"..."+head2:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case key == "GET /git/commits/"+baseSHA:
			return 200, commit{SHA: baseSHA, Tree: object{SHA: treeBase}}
		case key == "GET /git/commits/"+head1:
			return 200, commit{SHA: head1, Tree: object{SHA: tree1}, Parents: []object{{SHA: baseSHA}}}
		case key == "GET /git/commits/"+head2:
			return 200, commit{SHA: head2, Tree: object{SHA: tree2}, Parents: []object{{SHA: head1}}}
		case key == "GET /git/commits/"+foreignHead:
			return 200, commit{SHA: foreignHead, Tree: object{SHA: tree1}, Parents: []object{{SHA: baseSHA}}}
		case key == "POST /git/trees":
			return 201, object{SHA: tree2}
		case key == "POST /git/commits":
			return 201, commit{SHA: head2, Tree: object{SHA: tree2}, Parents: []object{{SHA: head1}}}
		case key == "PATCH /git/refs/heads/"+branch:
			patchAttempt++
			a.checkBody(r, map[string]any{"sha": head2, "force": false})
			branchHead = head2
			if patchAttempt == 1 {
				// Simulate transient error after the ref already moved remotely -> next call reconciles idempotently.
				return 500, map[string]string{"message": "boom"}
			}
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: head2, Type: "commit"}}
		case key == "GET /git/trees/"+treeBase:
			return 200, map[string]any{"sha": treeBase, "tree": []entry{{Path: "src", Type: "tree", Mode: "040000", SHA: strings.Repeat("a", 40)}}}
		}
		if foreignMove {
			return -1, nil
		}
		return -1, nil
	}

	// Idempotent reconciliation when ref advanced after server write error.
	pr, err := c.UpdatePullRequest(t.Context(), taskID, baseSHA, head1, origFiles, files2, "Follow up")
	if err != nil || pr.Commit != head2 || pr.Number != 23 {
		t.Fatalf("UpdatePullRequest commit 2 = %+v, %v", pr, err)
	}
	// Repeating identical UpdatePullRequest reconciles the already-landed commit cleanly.
	pr2, err := c.UpdatePullRequest(t.Context(), taskID, baseSHA, head1, origFiles, files2, "Follow up")
	if err != nil || pr2.Commit != head2 {
		t.Fatalf("UpdatePullRequest idempotent retry = %+v, %v", pr2, err)
	}

	// Reject update when PR is no longer open, branch moved outside task, or tree matches head.
	prState = "closed"
	if _, err := c.UpdatePullRequest(t.Context(), taskID, baseSHA, head2, origFiles, files1, "Closed"); err == nil {
		t.Fatal("updated closed PR")
	}
	prState = "open"
	branchHead = foreignHead
	foreignMove = true
	if _, err := c.UpdatePullRequest(t.Context(), taskID, baseSHA, head1, origFiles, files2, "Moved"); err == nil {
		t.Fatal("updated moved branch")
	}
	branchHead = head1
	if _, err := c.UpdatePullRequest(t.Context(), taskID, baseSHA, head1, origFiles, files1, "No-op"); err == nil {
		t.Fatal("accepted empty follow-up commit matching expectedHead tree")
	}

	// Verify UpdateDirectoryDelta in "." root mode appends commit 2.
	c2, a2 := setup(t)
	baseTreeRoot, baseTreeMap := testRawTreeSHA(origFiles)
	nextFiles := Files{"src/file": {Data: []byte("v3\n")}}
	tree3, _ := testRawTreeSHA(nextFiles)
	p := Patch{
		Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 4, Verified: true,
		OutputDigest: strings.Repeat("e", 64), Original: origFiles, Files: nextFiles, OriginalTreeSHA: baseTreeRoot,
	}
	delta, err := p.Delta("")
	if err != nil {
		t.Fatal(err)
	}
	review, err := p.Review()
	if err != nil {
		t.Fatal(err)
	}
	branchHead2 := head1
	a2.fault = func(r *http.Request, key string) (int, any) {
		switch {
		case key == "GET /pulls":
			p := a2.pull("open")
			p.Head.SHA = branchHead2
			return 200, []pull{p}
		case key == "GET /git/commits/"+baseSHA:
			return 200, commit{SHA: baseSHA, Tree: object{SHA: baseTreeRoot}}
		case key == "GET /git/commits/"+head1:
			return 200, commit{SHA: head1, Tree: object{SHA: tree1}, Parents: []object{{SHA: baseSHA}}}
		case key == "GET /git/ref/heads/"+branch:
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: branchHead2, Type: "commit"}}
		case key == "GET /compare/"+baseSHA+"..."+head1:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case strings.HasPrefix(key, "GET /git/trees/"):
			sha := strings.TrimPrefix(key, "GET /git/trees/")
			if entries, ok := baseTreeMap[sha]; ok {
				return 200, map[string]any{"sha": sha, "tree": entries}
			}
		case key == "POST /git/trees":
			return 201, object{SHA: tree3}
		case key == "POST /git/commits":
			return 201, commit{SHA: head2, Tree: object{SHA: tree3}, Parents: []object{{SHA: head1}}}
		case key == "PATCH /git/refs/heads/"+branch:
			a2.checkBody(r, map[string]any{"sha": head2, "force": false})
			branchHead2 = head2
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: head2, Type: "commit"}}
		}
		return -1, nil
	}
	prDelta, err := c2.UpdateDirectoryDelta(t.Context(), ".", delta, head1, review, "Follow-up delta")
	if err != nil || prDelta.Commit != head2 {
		t.Fatalf("UpdateDirectoryDelta = %+v, %v", prDelta, err)
	}
}

func TestChecksDetailedMultiCommitAndReviews(t *testing.T) {
	c, a := setup(t)
	baseSHA := strings.Repeat("1", 40)
	taskID := "0123456789abcdef0123456789abcdef"
	branch := "substrate/" + taskID
	head1 := strings.Repeat("4", 40)
	head2 := strings.Repeat("5", 40)
	longSummary := strings.Repeat("s", 1100)
	longComment := strings.Repeat("c", 1200)

	a.fault = func(_ *http.Request, key string) (int, any) {
		switch key {
		case "GET /git/ref/heads/" + branch:
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: head2, Type: "commit"}}
		case "GET /git/commits/" + head2:
			return 200, commit{SHA: head2, Tree: object{SHA: strings.Repeat("3", 40)}, Parents: []object{{SHA: head1}}}
		case "GET /compare/" + baseSHA + "..." + head2:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case "GET /pulls":
			p := a.pull("open")
			p.Head.SHA = head2
			return 200, []pull{p}
		case "GET /commits/" + head2 + "/check-runs":
			return 200, map[string]any{
				"total_count": 1,
				"check_runs": []checkRun{{
					Name: "ci/test", Status: "completed", Conclusion: "failure", SHA: head2,
					Output: &checkRunOutput{Title: "Failed", Summary: longSummary},
				}},
			}
		case "GET /commits/" + head2 + "/status":
			return 200, map[string]any{
				"state":    "failure",
				"statuses": []commitStatusEntry{{Context: "build", State: "failure", Description: "broken"}},
			}
		case "GET /pulls/23/reviews":
			return 200, []map[string]any{{
				"user": map[string]string{"login": "reviewer"}, "state": "CHANGES_REQUESTED", "body": longComment, "submitted_at": "2026-12-01T00:00:00Z",
			}}
		case "GET /pulls/23/comments":
			return 200, []map[string]any{{
				"user": map[string]string{"login": "reviewer"}, "path": "src/file", "line": 12, "body": longComment, "created_at": "2026-12-01T00:01:00Z",
			}}
		case "GET /issues/23/comments":
			return 200, []map[string]any{{
				"user": map[string]string{"login": "maintainer"}, "body": longComment, "created_at": "2026-12-01T00:02:00Z",
			}}
		}
		return -1, nil
	}

	raw, err := c.ChecksDetailed(t.Context(), taskID, baseSHA, true)
	if err != nil {
		t.Fatalf("ChecksDetailed: %v", err)
	}
	res := raw.(map[string]any)
	runs := res["checks"].([]checkRun)
	if len(runs) != 1 || runs[0].SHA != "" || len(runs[0].Output.Summary) != 1024 {
		t.Fatalf("unexpected check runs: %+v", runs)
	}
	reviews := res["reviews"].([]prReview)
	if len(reviews) != 1 || reviews[0].Author != "reviewer" || reviews[0].State != "CHANGES_REQUESTED" || len(reviews[0].Body) != 1024 {
		t.Fatalf("unexpected reviews: %+v", reviews)
	}
	inline := res["reviewComments"].([]prComment)
	if len(inline) != 1 || inline[0].Path != "src/file" || inline[0].Line != 12 || len(inline[0].Body) != 1024 {
		t.Fatalf("unexpected reviewComments: %+v", inline)
	}
	issue := res["comments"].([]prComment)
	if len(issue) != 1 || issue[0].Author != "maintainer" || len(issue[0].Body) != 1024 {
		t.Fatalf("unexpected comments: %+v", issue)
	}
	st := res["status"].(map[string]any)
	if st["state"] != "failure" {
		t.Fatalf("unexpected commit status: %+v", st)
	}
}

func TestChecksDetailedReportsMergedPullWhenBranchDeleted(t *testing.T) {
	for _, merged := range []bool{true, false} {
		c, a := setup(t)
		baseSHA := strings.Repeat("1", 40)
		taskID := "0f1e2d3c4b5a69780f1e2d3c4b5a6978"
		branch := "substrate/" + taskID
		head := strings.Repeat("7", 40)

		a.fault = func(_ *http.Request, key string) (int, any) {
			switch key {
			case "GET /git/ref/heads/" + branch:
				return 404, map[string]string{"message": "Not Found"}
			case "GET /pulls":
				p := a.pull("closed")
				p.Merged = merged
				p.Base.SHA = baseSHA
				p.Head.Ref = branch
				p.Head.SHA = head
				return 200, []pull{p}
			}
			return -1, nil
		}

		raw, err := c.ChecksDetailed(t.Context(), taskID, baseSHA, true)
		if err != nil {
			t.Fatalf("merged=%v: ChecksDetailed: %v", merged, err)
		}
		res := raw.(map[string]any)
		pr := res["pullRequest"].(PullRequest)
		if pr.State != "closed" || pr.Merged != merged || pr.Number != 23 {
			t.Fatalf("merged=%v: unexpected PR: %+v", merged, pr)
		}
		if res["branchDeleted"] != true {
			t.Fatalf("expected branchDeleted: %+v", res)
		}
	}
}

func TestChecksDetailedDecodesWatchMetadata(t *testing.T) {
	c, a := setup(t)
	baseSHA := strings.Repeat("1", 40)
	taskID := "abcdef0123456789abcdef0123456789"
	branch := "substrate/" + taskID
	head := strings.Repeat("6", 40)

	a.fault = func(_ *http.Request, key string) (int, any) {
		switch key {
		case "GET /git/ref/heads/" + branch:
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: head, Type: "commit"}}
		case "GET /git/commits/" + head:
			return 200, commit{SHA: head, Tree: object{SHA: strings.Repeat("3", 40)}, Parents: []object{{SHA: baseSHA}}}
		case "GET /compare/" + baseSHA + "..." + head:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case "GET /pulls":
			p := a.pull("closed")
			p.Merged = true
			p.Base.SHA = baseSHA
			p.Head.Ref = branch
			p.Head.SHA = head
			return 200, []pull{p}
		case "GET /commits/" + head + "/check-runs":
			return 200, map[string]any{
				"total_count": 1,
				"check_runs": []map[string]any{{
					"id":           444,
					"name":         "ci/unit",
					"status":       "completed",
					"conclusion":   "success",
					"head_sha":     head,
					"completed_at": "2026-12-02T00:05:00Z",
				}},
			}
		case "GET /commits/" + head + "/status":
			return 200, map[string]any{"state": "success", "statuses": []any{}}
		case "GET /pulls/23/reviews":
			return 200, []map[string]any{{
				"id": 777, "user": map[string]string{"login": "reviewer"}, "state": "APPROVED", "body": "LGTM", "submitted_at": "2026-12-02T00:06:00Z",
			}}
		case "GET /pulls/23/comments":
			return 200, []map[string]any{{
				"id": 888, "user": map[string]string{"login": "reviewer"}, "path": "src/a.go", "line": 4, "body": "nit", "created_at": "2026-12-02T00:01:00Z", "updated_at": "2026-12-02T00:02:00Z",
			}}
		case "GET /issues/23/comments":
			return 200, []map[string]any{{
				"id": 999, "user": map[string]string{"login": "maintainer"}, "body": "merged!", "created_at": "2026-12-02T00:03:00Z", "updated_at": "2026-12-02T00:04:00Z",
			}}
		}
		return -1, nil
	}

	raw, err := c.ChecksDetailed(t.Context(), taskID, baseSHA, true)
	if err != nil {
		t.Fatalf("ChecksDetailed: %v", err)
	}
	res := raw.(map[string]any)
	pr := res["pullRequest"].(PullRequest)
	if !pr.Merged || pr.State != "closed" || pr.Number != 23 {
		t.Fatalf("unexpected PR metadata: %+v", pr)
	}
	runs := res["checks"].([]checkRun)
	if len(runs) != 1 || runs[0].ID != 444 || runs[0].CompletedAt != "2026-12-02T00:05:00Z" {
		t.Fatalf("unexpected checkRun metadata: %+v", runs)
	}
	reviews := res["reviews"].([]prReview)
	if len(reviews) != 1 || reviews[0].ID != 777 {
		t.Fatalf("unexpected review metadata: %+v", reviews)
	}
	inline := res["reviewComments"].([]prComment)
	if len(inline) != 1 || inline[0].ID != 888 || inline[0].UpdatedAt != "2026-12-02T00:02:00Z" {
		t.Fatalf("unexpected inline comment metadata: %+v", inline)
	}
	issue := res["comments"].([]prComment)
	if len(issue) != 1 || issue[0].ID != 999 || issue[0].UpdatedAt != "2026-12-02T00:04:00Z" {
		t.Fatalf("unexpected issue comment metadata: %+v", issue)
	}
}

func TestRootDeltaPreservesSymlinksAndSubmodules(t *testing.T) {
	c, a := setup(t)
	baseSHA := strings.Repeat("1", 40)
	head1 := strings.Repeat("4", 40)
	head2 := strings.Repeat("5", 40)
	taskID := "fedcba9876543210fedcba9876543210"
	branch := "substrate/" + taskID

	linkSHA := objectID("blob", []byte("docs/real.md"))
	subSHA, _ := hex.DecodeString(strings.Repeat("a", 40))
	subLinkSHA := objectID("blob", []byte("../README.md"))
	appV0 := File{Data: []byte("package app\nconst v = 0\n")}
	appV1 := File{Data: []byte("package app\nconst v = 1\n")}
	appV2 := File{Data: []byte("package app\nconst v = 2\n")}
	readme := File{Data: []byte("# Repo\n")}

	makeTrees := func(app File) (string, map[string][]entry) {
		srcMap := map[string]rawTreeEntry{
			"app.go":   {name: "app.go", mode: "100644", sha: objectID("blob", app.Data)},
			"link.txt": {name: "link.txt", mode: "120000", sha: subLinkSHA},
		}
		srcHash := treeHashEntries(srcMap)
		srcSHA := hex.EncodeToString(srcHash)
		rootMap := map[string]rawTreeEntry{
			"README.md": {name: "README.md", mode: "100644", sha: objectID("blob", readme.Data)},
			"LINK":      {name: "LINK", mode: "120000", sha: linkSHA},
			"submod":    {name: "submod", mode: "160000", sha: subSHA},
			"src":       {name: "src", mode: "40000", sha: srcHash},
		}
		rootSHA := hex.EncodeToString(treeHashEntries(rootMap))
		srcEntries := []entry{
			{Path: "app.go", Mode: "100644", Type: "blob", SHA: hex.EncodeToString(objectID("blob", app.Data))},
			{Path: "link.txt", Mode: "120000", Type: "blob", SHA: hex.EncodeToString(subLinkSHA)},
		}
		rootEntries := []entry{
			{Path: "LINK", Mode: "120000", Type: "blob", SHA: hex.EncodeToString(linkSHA)},
			{Path: "README.md", Mode: "100644", Type: "blob", SHA: hex.EncodeToString(objectID("blob", readme.Data))},
			{Path: "src", Mode: "040000", Type: "tree", SHA: srcSHA},
			{Path: "submod", Mode: "160000", Type: "commit", SHA: hex.EncodeToString(subSHA)},
		}
		return rootSHA, map[string][]entry{rootSHA: rootEntries, srcSHA: srcEntries}
	}

	root0, trees0 := makeTrees(appV0)
	root1, trees1 := makeTrees(appV1)
	root2, _ := makeTrees(appV2)
	trees := map[string][]entry{}
	maps.Copy(trees, trees0)
	maps.Copy(trees, trees1)

	currentHead := head1
	currentRoot := root1
	var openPR *pull
	a.fault = func(r *http.Request, key string) (int, any) {
		switch {
		case key == "GET /git/commits/"+baseSHA:
			return 200, commit{SHA: baseSHA, Tree: object{SHA: root0}}
		case key == "GET /git/commits/"+head1:
			return 200, commit{SHA: head1, Tree: object{SHA: root1}, Parents: []object{{SHA: baseSHA}}}
		case key == "GET /git/commits/"+head2:
			return 200, commit{SHA: head2, Tree: object{SHA: root2}, Parents: []object{{SHA: head1}}}
		case key == "GET /git/ref/heads/main":
			return 200, reference{Ref: "refs/heads/main", Object: object{SHA: baseSHA, Type: "commit"}}
		case key == "GET /git/ref/heads/"+branch:
			if openPR == nil {
				return 404, map[string]string{"message": "Not Found"}
			}
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: openPR.Head.SHA, Type: "commit"}}
		case key == "GET /compare/"+baseSHA+"..."+head1:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case key == "GET /pulls":
			if openPR == nil {
				return 200, []pull{}
			}
			return 200, []pull{*openPR}
		case strings.HasPrefix(key, "GET /git/trees/"):
			sha := strings.TrimPrefix(key, "GET /git/trees/")
			if entries, ok := trees[sha]; ok {
				return 200, map[string]any{"sha": sha, "tree": entries}
			}
		case key == "POST /git/trees":
			return 201, object{SHA: currentRoot}
		case key == "POST /git/commits":
			parent := baseSHA
			if currentHead == head2 {
				parent = head1
			}
			return 201, commit{SHA: currentHead, Tree: object{SHA: currentRoot}, Parents: []object{{SHA: parent}}}
		case key == "POST /git/refs":
			p := a.pull("open")
			p.Head.Ref = branch
			p.Head.SHA = head1
			openPR = &p
			return 201, reference{Ref: "refs/heads/" + branch, Object: object{SHA: head1, Type: "commit"}}
		case key == "PATCH /git/refs/heads/"+branch:
			openPR.Head.SHA = head2
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: head2, Type: "commit"}}
		case key == "POST /pulls":
			return 201, *openPR
		}
		return -1, nil
	}

	delta1 := Delta{
		Repository:      repository,
		Base:            "main",
		SHA:             baseSHA,
		Task:            taskID,
		Revision:        2,
		Verified:        true,
		OutputDigest:    strings.Repeat("d", 64),
		OriginalTreeSHA: root0,
		OriginalChanged: Files{"src/app.go": appV0},
		Changed:         Files{"src/app.go": appV1},
	}
	review1, err := delta1.Review()
	if err != nil {
		t.Fatal(err)
	}
	pr1, err := c.PublishDirectoryDelta(t.Context(), ".", delta1, review1, "Update app", "Preserves symlink and submodule")
	if err != nil || pr1.Commit != head1 {
		t.Fatalf("PublishDirectoryDelta = %+v, %v", pr1, err)
	}

	currentHead, currentRoot = head2, root2
	delta2 := Delta{
		Repository:      repository,
		Base:            "main",
		SHA:             baseSHA,
		Task:            taskID,
		Revision:        4,
		Verified:        true,
		OutputDigest:    strings.Repeat("e", 64),
		OriginalTreeSHA: root0,
		OriginalChanged: Files{"src/app.go": appV0},
		Changed:         Files{"src/app.go": appV2},
	}
	review2, err := delta2.Review()
	if err != nil {
		t.Fatal(err)
	}
	pr2, err := c.UpdateDirectoryDelta(t.Context(), ".", delta2, head1, review2, "Follow-up")
	if err != nil || pr2.Commit != head2 {
		t.Fatalf("UpdateDirectoryDelta = %+v, %v", pr2, err)
	}

	// Refuse modifying, overwriting, or deleting a symlink or submodule.
	refused := []struct {
		name  string
		delta Delta
	}{
		{
			name: "modify symlink",
			delta: Delta{
				Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 2,
				Verified: true, OutputDigest: strings.Repeat("d", 64), OriginalTreeSHA: root0,
				OriginalChanged: Files{"LINK": {Data: []byte("docs/real.md")}},
				Changed:         Files{"LINK": {Data: []byte("other.md")}},
			},
		},
		{
			name: "overwrite symlink without preimage",
			delta: Delta{
				Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 2,
				Verified: true, OutputDigest: strings.Repeat("d", 64), OriginalTreeSHA: root0,
				Changed: Files{"src/link.txt": {Data: []byte("replaced\n")}},
			},
		},
		{
			name: "delete submodule",
			delta: Delta{
				Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 2,
				Verified: true, OutputDigest: strings.Repeat("d", 64), OriginalTreeSHA: root0,
				OriginalChanged: Files{"submod": {Data: []byte("")}},
				Deleted:         []string{"submod"},
			},
		},
		{
			name: "traverse through symlink",
			delta: Delta{
				Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 2,
				Verified: true, OutputDigest: strings.Repeat("d", 64), OriginalTreeSHA: root0,
				Changed: Files{"LINK/child.txt": {Data: []byte("escape\n")}},
			},
		},
	}
	for _, tc := range refused {
		rev, err := tc.delta.Review()
		if err != nil {
			t.Fatalf("%s: review error: %v", tc.name, err)
		}
		if _, err := c.PublishDirectoryDelta(t.Context(), ".", tc.delta, rev, "Bad", "Should fail"); err == nil {
			t.Fatalf("%s: expected refusal", tc.name)
		}
	}
}

func TestChecksMovedBaseValidatesLivePullBeforeReportingConflict(t *testing.T) {
	c, a := setup(t)
	current := strings.Repeat("e", 40)
	pr := a.pull("open")
	pr.Base.SHA = current
	detail := pr
	a.fault = func(_ *http.Request, key string) (int, any) {
		switch key {
		case "GET /git/ref/heads/" + branch:
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: headSHA, Type: "commit"}}
		case "GET /git/commits/" + headSHA:
			return 200, commit{SHA: headSHA, Tree: object{SHA: strings.Repeat("3", 40)}, Parents: []object{{SHA: baseSHA}}}
		case "GET /pulls":
			return 200, []pull{pr}
		case "GET /pulls/23":
			return 200, detail
		case "GET /commits/" + headSHA + "/check-runs":
			return 200, map[string]any{"total_count": 1, "check_runs": []any{map[string]any{"head_sha": headSHA, "name": "build", "status": "completed", "conclusion": "success"}}}
		}
		return -1, nil
	}
	for _, mergeable := range []*bool{nil, new(false), new(true)} {
		detail.Mergeable = mergeable
		raw, err := c.Checks(t.Context(), taskID, baseSHA)
		if err != nil {
			t.Fatal(err)
		}
		got := raw.(map[string]any)
		conflict, known := got["conflict"]
		if got["baseMoved"] != true || got["testedBase"] != baseSHA || got["currentBase"] != current || known != (mergeable != nil) || known && conflict != !*mergeable {
			t.Fatalf("bad base warning: %v", got)
		}
	}
	for _, mutate := range []func(*pull){func(p *pull) { p.Head.SHA = current }, func(p *pull) { p.Base.SHA = baseSHA }, func(p *pull) { p.Number++ }, func(p *pull) { p.Head.Repo.FullName = "other/project" }} {
		detail = pr
		mutate(&detail)
		if _, err := c.Checks(t.Context(), taskID, baseSHA); err == nil {
			t.Fatal("accepted a changed pull request")
		}
	}
}

func TestUpdateReviewedBaseAndReconcile(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	oldBase, newHead := strings.Repeat("7", 40), strings.Repeat("8", 40)
	files := source()
	after := source()
	after["pkg.txt"] = File{Data: []byte("resolved\n")}
	baseTree, trees := testRawTreeSHA(files)
	tree, _ := testRawTreeSHA(after)
	delta, err := (Patch{Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 8, Verified: true, OutputDigest: strings.Repeat("f", 64), Original: files, Files: after, OriginalTreeSHA: baseTree}).Delta("")
	if err != nil {
		t.Fatal(err)
	}
	delta.BaseUpdate = &BaseUpdate{Number: 23, PreviousBase: oldBase, Head: headSHA}
	review, err := delta.Review()
	if err != nil {
		t.Fatal(err)
	}
	a.after = after
	live := headSHA
	parents := []object{{SHA: headSHA}, {SHA: baseSHA}}
	diverged := true
	a.fault = func(r *http.Request, key string) (int, any) {
		switch {
		case key == "GET /pulls":
			p := a.pull("open")
			p.Head.SHA = live
			return 200, []pull{p}
		case key == "GET /git/ref/heads/"+branch:
			return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: live, Type: "commit"}}
		case key == "GET /compare/"+oldBase+"..."+baseSHA && diverged:
			return 200, map[string]any{"status": "diverged", "behind_by": 1}
		case key == "GET /compare/"+oldBase+"..."+headSHA || key == "GET /compare/"+oldBase+"..."+baseSHA:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case key == "GET /git/commits/"+baseSHA:
			return 200, commit{SHA: baseSHA, Tree: object{SHA: baseTree}}
		case key == "GET /git/commits/"+headSHA:
			return 200, commit{SHA: headSHA, Tree: object{SHA: strings.Repeat("3", 40)}, Parents: []object{{SHA: oldBase}}}
		case key == "GET /git/commits/"+newHead:
			return 200, commit{SHA: newHead, Tree: object{SHA: tree}, Parents: parents}
		case strings.HasPrefix(key, "GET /git/trees/"):
			sha := strings.TrimPrefix(key, "GET /git/trees/")
			return 200, map[string]any{"sha": sha, "tree": trees[sha]}
		case key == "POST /git/trees":
			return 201, object{SHA: tree}
		case key == "POST /git/commits":
			a.checkBody(r, map[string]any{"tree": tree, "message": "Resolve", "parents": []string{headSHA, baseSHA}})
			return 201, commit{SHA: newHead, Tree: object{SHA: tree}, Parents: parents}
		case key == "PATCH /git/refs/heads/"+branch:
			a.checkBody(r, map[string]any{"sha": newHead, "force": false})
			live = newHead
			return 0, nil // GitHub accepted it, but the response was lost.
		}
		return -1, nil
	}
	update := func(head, review string) (PullRequest, error) {
		return c.UpdateDirectoryDelta(t.Context(), ".", delta, head, review, "Resolve")
	}
	if _, err = c.PublishDirectoryDelta(t.Context(), ".", delta, review, "Title", "Body"); err == nil {
		t.Fatal("created a new PR from a base update")
	}
	if _, err = update(headSHA, review); err == nil {
		t.Fatal("accepted rewritten base")
	}
	diverged = false
	if _, err = update(strings.Repeat("9", 40), review); err == nil {
		t.Fatal("accepted wrong head")
	}
	if _, err = update(headSHA, review+"stale"); err == nil {
		t.Fatal("accepted stale approval")
	}
	if a.counts["POST /git/commits"] != 0 {
		t.Fatal("wrote before validating history")
	}
	for range 2 {
		got, err := update(headSHA, review)
		if err != nil || got.Number != 23 || got.Commit != newHead {
			t.Fatalf("update %+v %v", got, err)
		}
	}
	if a.counts["PATCH /git/refs/heads/"+branch] != 1 || a.counts["POST /git/commits"] != 1 {
		t.Fatal("duplicate remote write")
	}
	if err = c.VerifyPublishedDelta(t.Context(), ".", delta, headSHA, newHead); err != nil {
		t.Fatal(err)
	}
	parents[1].SHA = oldBase
	if err = c.VerifyPublishedDelta(t.Context(), ".", delta, headSHA, newHead); err == nil {
		t.Fatal("accepted a different second parent")
	}
	if _, err = update(headSHA, review); err == nil {
		t.Fatal("replayed over an unexpected merge")
	}
}
