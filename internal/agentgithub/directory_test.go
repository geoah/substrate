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
