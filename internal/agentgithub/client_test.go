package agentgithub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const (
	taskID     = "0123456789abcdef0123456789abcdef"
	branch     = "substrate/" + taskID
	baseSHA    = "1111111111111111111111111111111111111111"
	headSHA    = "2222222222222222222222222222222222222222"
	repository = "org/project"
	prefix     = "/repos/" + repository
)

func source() Files {
	return Files{
		".env.sample": {Data: []byte{}},
		"pkg.txt":     {Data: []byte("abc")},
		"pkg/run":     {Data: []byte("echo ok\n"), Executable: true},
	}
}

func TestGitTreeAndWorkspaceLimits(t *testing.T) {
	t.Parallel()
	// Computed with git hash-object on each nested tree. Git sorts
	// pkg.txt before pkg/ even though "pkg" alone sorts before "pkg.txt".
	if got := treeID(source()); got != "22b0ae04e39b0230aa17e35ab9ffb638592a1094" {
		t.Fatalf("git tree = %s", got)
	}
	if err := Validate(Files{}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".", "", "a//b", "a/../b", "/file", "x\\y", "file:stream", "a\x00b", ".GiT/HEAD", "x/.git/a", "x/ .git", "a\r", "b\u202efile", "d/.", strings.Repeat("a", 256)} {
		if ValidPath(p) {
			t.Errorf("accepted %q", p)
		}
	}
	if !ValidPath("λ/.example/pkg.txt") {
		t.Error("rejected an ordinary path")
	}
	many := Files{}
	for i := range MaxFiles + 1 {
		many[fmt.Sprintf("file-%d", i)] = File{}
	}
	large := Files{}
	data := make([]byte, MaxFileBytes)
	for i := range MaxTotalBytes/MaxFileBytes + 1 {
		large[fmt.Sprintf("file-%d", i)] = File{Data: data}
	}
	for _, files := range []Files{many, large, {"x": {Data: make([]byte, MaxFileBytes+1)}}, {"a": {}, "a/b/c": {}}} {
		if err := Validate(files); err == nil {
			t.Error("accepted a conflicting or oversized workspace")
		}
	}
}

// api records writes and can lose their responses independently of the
// resulting server state. It never opens a network connection.
type api struct {
	mu         sync.Mutex
	t          *testing.T
	wantToken  string
	files      Files
	after      Files
	counts     map[string]int
	remoteHead string
	title      string // what a publication calls its commit and pull request
	pulls      []pull
	fault      func(*http.Request, string) (int, any)
	link       string // the next answer's Link header
}

func setup(t *testing.T) (*Client, *api) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "access")
	if err := os.WriteFile(file, []byte("test-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := New(repository, "main", file)
	if err != nil {
		t.Fatal(err)
	}
	api := &api{
		t: t, files: source(), counts: map[string]int{}, pulls: []pull{}, wantToken: "test-token", title: "change",
		after: Files{
			"pkg.txt": {Data: []byte("abc"), Executable: true},
			"pkg/run": {Data: []byte("echo changed\n"), Executable: true},
			"image":   {Data: []byte{0xff, 0}},
		},
	}
	client.http.Transport = api
	return client, api
}

func (a *api) RoundTrip(r *http.Request) (*http.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" || !strings.HasPrefix(r.URL.Path, prefix+"/") ||
		r.Header.Get("Authorization") != "Bearer "+a.wantToken || r.Header.Get("X-GitHub-Api-Version") == "" {
		a.t.Error("request destination, token or GitHub API version was wrong")
	}
	key := r.Method + " " + strings.TrimPrefix(r.URL.Path, prefix)
	a.counts[key]++
	code, data := a.respond(r, key)
	if code == 0 {
		return nil, fmt.Errorf("lost response, %s", a.wantToken)
	}
	body, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	res := &http.Response{
		StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), Request: r,
	}
	if code == http.StatusFound {
		res.Header.Set("Location", "https://another.example/test")
	}
	if a.link != "" {
		res.Header.Set("Link", a.link)
		a.link = ""
	}
	return res, nil
}

func (a *api) respond(r *http.Request, key string) (int, any) {
	if a.fault != nil {
		if code, value := a.fault(r, key); code >= 0 {
			return code, value
		}
	}
	switch key {
	case "GET /git/ref/heads/main":
		return 200, reference{Ref: "refs/heads/main", Object: object{SHA: baseSHA, Type: "commit"}}
	case "GET /git/commits/" + baseSHA:
		return 200, commit{SHA: baseSHA, Tree: object{SHA: treeID(a.files)}}
	case "GET /git/trees/" + treeID(a.files):
		if r.URL.Query().Get("recursive") != "1" {
			a.t.Error("missing recursive tree query")
		}
		entries := []entry{{Type: "tree", Mode: "040000", Path: "pkg", SHA: "a45290815127e6d2dc05aad30c75e4ae16006752"}}
		for path, f := range a.files {
			entries = append(entries, entry{Type: "blob", Path: path, Mode: f.mode(), SHA: hex.EncodeToString(objectID("blob", f.Data)), Size: new(len(f.Data))})
		}
		return 200, map[string]any{"sha": treeID(a.files), "tree": entries, "truncated": false}
	case "GET /pulls":
		want := url.Values{"head": {"org:" + branch}, "state": {"all"}, "per_page": {"2"}}
		if !reflect.DeepEqual(r.URL.Query(), want) {
			a.t.Errorf("wrong lookup query %v", r.URL.Query())
		}
		return 200, a.pulls
	case "GET /pulls/23":
		return 200, a.pulls[0]
	case "PATCH /pulls/23":
		var in map[string]string
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in) != 2 {
			a.t.Errorf("wrong pull request edit %v, %v", in, err)
		}
		a.pulls[0].Title, a.pulls[0].Body = in["title"], in["body"]
		return 200, a.pulls[0]
	case "GET /commits/" + headSHA + "/status":
		return 200, map[string]any{"statuses": []any{}}
	case "GET /git/ref/heads/" + branch:
		if a.remoteHead == "" {
			return 404, nil
		}
		return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: a.remoteHead, Type: "commit"}}
	case "GET /git/commits/" + headSHA:
		return 200, a.head()
	case "POST /git/blobs":
		a.checkBody(r, map[string]string{"content": "/wA=", "encoding": "base64"})
		return 201, object{SHA: hex.EncodeToString(objectID("blob", a.after["image"].Data))}
	case "POST /git/trees":
		a.checkBody(r, map[string]any{"tree": []map[string]string{
			{"path": "image", "type": "blob", "mode": "100644", "sha": hex.EncodeToString(objectID("blob", a.after["image"].Data))},
			{"path": "pkg.txt", "type": "blob", "mode": "100755", "sha": "f2ba8f84ab5c1bce84a7b441cb1959cfc7093b7f"},
			{"path": "pkg/run", "type": "blob", "mode": "100755", "content": "echo changed\n"},
		}})
		return 201, object{SHA: treeID(a.after)}
	case "POST /git/commits":
		a.checkBody(r, map[string]any{"message": a.title, "tree": treeID(a.after), "parents": []string{baseSHA}})
		return 201, a.head()
	case "POST /git/refs":
		a.checkBody(r, map[string]string{"ref": "refs/heads/" + branch, "sha": headSHA})
		a.remoteHead = headSHA
		return 201, reference{Ref: "refs/heads/" + branch, Object: object{SHA: headSHA, Type: "commit"}}
	case "POST /pulls":
		a.checkBody(r, map[string]string{"head": branch, "base": "main", "title": a.title, "body": "reviewed"})
		a.pulls = []pull{a.pull("open")}
		a.pulls[0].Title, a.pulls[0].Body = a.title, "reviewed"
		return 201, a.pulls[0]
	}
	for _, file := range a.files {
		sha := hex.EncodeToString(objectID("blob", file.Data))
		if key == "GET /git/blobs/"+sha {
			return 200, map[string]string{"sha": sha, "content": base64.StdEncoding.EncodeToString(file.Data), "encoding": "base64"}
		}
	}
	a.t.Errorf("unexpected GitHub operation %q", key)
	return 500, nil
}

func (a *api) checkBody(r *http.Request, want any) {
	a.t.Helper()
	var got, expected any
	raw, err := json.Marshal(want)
	if err != nil || json.Unmarshal(raw, &expected) != nil || json.NewDecoder(r.Body).Decode(&got) != nil || !reflect.DeepEqual(got, expected) {
		a.t.Errorf("request to %s = %v, want %v", r.URL.Path, got, expected)
	}
}

func (a *api) head() commit {
	return commit{SHA: headSHA, Tree: object{SHA: treeID(a.after)}, Parents: []object{{SHA: baseSHA}}}
}

func (a *api) pull(state string) pull {
	p := pull{Number: 23, State: state}
	p.Base.Ref, p.Base.SHA, p.Base.Repo.FullName = "main", baseSHA, repository
	p.Head.Ref, p.Head.SHA, p.Head.Repo.FullName = branch, headSHA, repository
	return p
}

func TestPinnedCheckoutAndReviewedPull(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	ctx := t.Context()
	files, err := c.Fetch(ctx, baseSHA, "")
	if err != nil || !reflect.DeepEqual(files, a.files) {
		t.Fatalf("fetch = %v, %v", files, err)
	}
	a.wantToken = "rotated"
	if err := os.WriteFile(c.tokenFile, []byte(a.wantToken), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"open", "open", "closed"} {
		if state == "closed" {
			a.pulls[0].State, a.remoteHead = state, ""
		}
		got, err := c.Publish(ctx, taskID, baseSHA, files, a.after, "change", "reviewed")
		want := PullRequest{State: state, Number: 23, URL: "https://github.com/org/project/pull/23", Branch: branch, Commit: headSHA}
		if err != nil || got != want {
			t.Fatalf("pull = %+v, %v", got, err)
		}
	}
	// One that was merged or closed meanwhile keeps its words.
	if got, err := c.Publish(ctx, taskID, baseSHA, files, a.after, "other", "reviewed"); err != nil || got.State != "closed" {
		t.Fatalf("a closed pull = %+v, %v", got, err)
	}
	if a.counts["POST /git/refs"] != 1 || a.counts["POST /pulls"] != 1 || a.counts["PATCH /pulls/23"] != 0 {
		t.Fatalf("duplicated a write %v", a.counts)
	}
}

func TestPublishReconcilesLostAnswers(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	a.fault = func(_ *http.Request, key string) (int, any) {
		switch key {
		case "POST /git/refs":
			a.remoteHead = headSHA
			return 0, nil
		case "POST /pulls":
			a.pulls = []pull{a.pull("open")}
			return 0, nil
		}
		return -1, nil
	}
	if got, err := c.Publish(t.Context(), taskID, baseSHA, a.files, a.after, "change", "reviewed"); err != nil || got.Number != 23 ||
		a.counts["POST /git/refs"] != 1 || a.counts["POST /pulls"] != 1 {
		t.Fatalf("reconciliation = %+v, %v, calls %v", got, err, a.counts)
	}
}

// cutAt stops whoever publishes at request n, as a server that ends does.
// Nothing after that request reaches GitHub, and the request itself only where
// taken is set, without its answer. resume ends the cut. made counts what
// GitHub did, before the cut and after.
func (a *api) cutAt(n int, taken bool) (made map[string]int, resume func()) {
	made = map[string]int{}
	requests, cut, inner := 0, true, a.fault
	var answer func(*http.Request, string) (int, any)
	answer = func(r *http.Request, key string) (int, any) {
		if requests++; cut && (requests > n || requests == n && !taken) {
			return 0, nil
		}
		a.fault = inner
		code, value := a.respond(r, key)
		a.fault = answer
		if made[key]++; cut && requests == n {
			return 0, nil
		}
		return code, value
	}
	a.fault = answer
	return made, func() { cut = false }
}

// A try that gives the pull request of an earlier one its words may be cut off
// as well. The next one goes on from there, and the last words count.
func TestAPublicationCutTwiceIsFinishedByTheThird(t *testing.T) {
	t.Parallel()
	for _, taken := range []bool{false, true} {
		for n := 1; ; n++ {
			c, a := setup(t)
			made, _ := a.cutAt(1000, false)
			try := func(title string) error {
				a.title = title
				_, err := c.Publish(t.Context(), taskID, baseSHA, a.files, a.after, title, "reviewed")
				return err
			}
			// The pull request opens, and its opener never hears of it.
			if err := try("change"); err != nil {
				t.Fatal(err)
			}
			a.pulls[0].Body = "somebody added to it"
			a.fault = nil
			again, resume := a.cutAt(n, taken)
			if err := try("fix: change"); err == nil {
				if again["PATCH /pulls/23"] != 1 {
					t.Errorf("a second try took %d requests: %v", n-1, again)
				}
				break
			}
			resume()
			if err := try("fix: the change"); err != nil || made["POST /pulls"] != 1 || again["POST /pulls"]+again["POST /git/refs"] != 0 {
				t.Fatalf("cut again at request %d, taken %t: %v after %v and %v", n, taken, err, made, again)
			}
			if p := a.pulls[0]; p.Title != "fix: the change" || p.Body != "reviewed" {
				t.Fatalf("cut again at request %d, taken %t: the pull request says %q, %q", n, taken, p.Title, p.Body)
			}
		}
	}
}

// The server may stop at any request of a publication, before GitHub has it or
// after. The publication is asked for again, maybe in other words, and ends with
// one branch and one pull request in those words.
func TestAPublicationCutAtAnyRequestIsFinishedByTheNext(t *testing.T) {
	t.Parallel()
	want := PullRequest{State: "open", Number: 23, URL: "https://github.com/org/project/pull/23", Branch: branch, Commit: headSHA}
	for _, taken := range []bool{false, true} {
		for n := 1; ; n++ {
			c, a := setup(t)
			made, resume := a.cutAt(n, taken)
			publish := func() (PullRequest, error) {
				return c.Publish(t.Context(), taskID, baseSHA, a.files, a.after, a.title, "reviewed")
			}
			if _, err := publish(); err == nil {
				if n < 12 || made["POST /pulls"] != 1 {
					t.Errorf("a publication took %d requests: %v", n-1, made)
				}
				break
			}
			resume()
			a.title = "fix: change"
			if got, err := publish(); err != nil || got != want || made["POST /git/refs"] != 1 || made["POST /pulls"] != 1 {
				t.Fatalf("cut at request %d, taken %t: %+v, %v after %v", n, taken, got, err, made)
			}
			if p := a.pulls[0]; p.Title != a.title || p.Body != "reviewed" {
				t.Fatalf("cut at request %d, taken %t: the pull request says %q, %q", n, taken, p.Title, p.Body)
			}
		}
	}
}

// The same holds for the commit that a later revision adds to it.
func TestAFollowUpCutAtAnyRequestIsFinishedByTheNext(t *testing.T) {
	t.Parallel()
	next := strings.Repeat("8", 40)
	want := PullRequest{State: "open", Number: 23, URL: "https://github.com/org/project/pull/23", Branch: branch, Commit: next}
	for _, taken := range []bool{false, true} {
		for n := 1; ; n++ {
			c, a := setup(t)
			live := headSHA
			followUp := commit{SHA: next, Tree: object{SHA: treeID(a.after)}, Parents: []object{{SHA: headSHA}}}
			a.fault = func(r *http.Request, key string) (int, any) {
				switch key {
				case "GET /pulls":
					p := a.pull("open")
					p.Head.SHA = live
					return 200, []pull{p}
				case "GET /git/ref/heads/" + branch:
					return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: live, Type: "commit"}}
				case "GET /compare/" + baseSHA + "..." + headSHA:
					return 200, map[string]any{"status": "ahead", "behind_by": 0}
				case "GET /git/commits/" + headSHA:
					return 200, commit{SHA: headSHA, Tree: object{SHA: strings.Repeat("3", 40)}, Parents: []object{{SHA: baseSHA}}}
				case "GET /git/commits/" + next:
					return 200, followUp
				case "POST /git/commits":
					a.checkBody(r, map[string]any{"message": a.title, "tree": treeID(a.after), "parents": []string{headSHA}})
					return 201, followUp
				case "PATCH /git/refs/heads/" + branch:
					a.checkBody(r, map[string]any{"sha": next, "force": false})
					live = next
					return 200, reference{Ref: "refs/heads/" + branch, Object: object{SHA: next, Type: "commit"}}
				}
				return -1, nil
			}
			made, resume := a.cutAt(n, taken)
			publish := func() (PullRequest, error) {
				return c.UpdatePullRequest(t.Context(), taskID, baseSHA, headSHA, a.files, a.after, a.title)
			}
			if _, err := publish(); err == nil {
				if n < 10 || made["PATCH /git/refs/heads/"+branch] != 1 {
					t.Errorf("a follow-up took %d requests: %v", n-1, made)
				}
				break
			}
			resume()
			a.title = "fix: change"
			if got, err := publish(); err != nil || got != want || made["PATCH /git/refs/heads/"+branch] != 1 {
				t.Fatalf("cut at request %d, taken %t: %+v, %v after %v", n, taken, got, err, made)
			}
		}
	}
}

func TestDescribePullRequest(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	a.pulls, a.remoteHead = []pull{a.pull("open")}, headSHA
	a.pulls[0].Title, a.pulls[0].Body = "change", "reviewed"
	published := PullRequest{State: "open", Number: 23, URL: "https://github.com/org/project/pull/23", Branch: branch, Commit: headSHA}
	// GitHub lists the commit before for a moment after a push.
	a.pulls[0].Head.SHA = baseSHA
	if got, err := c.PublishedPullRequest(t.Context(), taskID, published); err != nil || got != published {
		t.Fatalf("published = %+v, %v", got, err)
	}
	edits := 0
	for _, w := range []struct {
		title, body string
		writes      int
	}{
		{"fix: change", "Checked", 1},
		// A retry, also with the spaces that GitHub drops, writes nothing.
		{"fix: change", "Checked", 0},
		{" fix: change ", "Checked", 0},
		{"fix: change", "Checked twice", 1},
		{"fix: the change", "Checked twice", 1},
	} {
		got, err := c.DescribePullRequest(t.Context(), taskID, published, w.title, w.body)
		edits += w.writes
		if err != nil || got != published || a.counts["PATCH /pulls/23"] != edits {
			t.Fatalf("%q, %q = %+v, %v after %d edits, want %d", w.title, w.body, got, err, a.counts["PATCH /pulls/23"], edits)
		}
		if p := a.pulls[0]; p.Title != strings.TrimSpace(w.title) || p.Body != w.body {
			t.Fatalf("the pull request says %q, %q, want %q, %q", p.Title, p.Body, w.title, w.body)
		}
	}
	// A merged one that says so already is no fault either. Its branch is gone.
	a.pulls[0].State, a.pulls[0].MergedAt, a.pulls[0].Head.SHA, a.remoteHead = "closed", "2026-06-13T10:00:00Z", headSHA, ""
	receipt := published
	published.State, published.Merged = "closed", true
	if got, err := c.DescribePullRequest(t.Context(), taskID, receipt, "fix: the change", "Checked twice"); err != nil || got != published {
		t.Fatalf("the retry after the merge = %+v, %v", got, err)
	}
	if got, err := c.PublishedPullRequest(t.Context(), taskID, receipt); err != nil || got != published {
		t.Fatalf("published = %+v, %v", got, err)
	}
	if a.counts["PATCH /pulls/23"] != edits {
		t.Fatalf("%d edits, want %d", a.counts["PATCH /pulls/23"], edits)
	}
}

func TestDescribePullRequestReconcilesALostAnswer(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	a.pulls, a.remoteHead = []pull{a.pull("open")}, headSHA
	a.fault = func(_ *http.Request, key string) (int, any) {
		if key != "PATCH /pulls/23" {
			return -1, nil
		}
		a.pulls[0].Title, a.pulls[0].Body = "fix: change", "Checked"
		return 0, nil
	}
	published := PullRequest{Number: 23, Commit: headSHA}
	if _, err := c.DescribePullRequest(t.Context(), taskID, published, "fix: change", "Checked"); err == nil || !strings.Contains(err.Error(), "publish again") {
		t.Fatalf("a lost answer = %v", err)
	}
	if got, err := c.DescribePullRequest(t.Context(), taskID, published, "fix: change", "Checked"); err != nil || got.Number != 23 || a.counts["PATCH /pulls/23"] != 1 {
		t.Fatalf("the retry = %+v, %v after %d edits", got, err, a.counts["PATCH /pulls/23"])
	}
}

func TestDescribePullRequestLeavesOthersAlone(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*api){
		"none":           func(a *api) { a.pulls = []pull{} },
		"two":            func(a *api) { a.pulls = append(a.pulls, a.pull("closed")) },
		"another commit": func(a *api) { a.remoteHead = baseSHA },
		"no branch":      func(a *api) { a.remoteHead = "" },
		"another number": func(a *api) { a.pulls[0].Number = 24 },
		"a fork's":       func(a *api) { a.pulls[0].Head.Repo.FullName = "fork/project" },
		"another base":   func(a *api) { a.pulls[0].Base.Ref = "other" },
		"closed":         func(a *api) { a.pulls[0].State = "closed" },
		"closed, moved":  func(a *api) { a.pulls[0].State, a.pulls[0].Head.SHA = "closed", baseSHA },
	} {
		t.Run(name, func(t *testing.T) {
			c, a := setup(t)
			a.pulls, a.remoteHead = []pull{a.pull("open")}, headSHA
			change(a)
			receipt := PullRequest{Number: 23, Commit: headSHA}
			if got, err := c.DescribePullRequest(t.Context(), taskID, receipt, "fix: change", "Checked"); err == nil {
				t.Errorf("described %+v", got)
			}
			if got, err := c.PublishedPullRequest(t.Context(), taskID, receipt); (err == nil) != (name == "closed") {
				t.Errorf("published = %+v, %v", got, err)
			}
			if a.counts["PATCH /pulls/23"] != 0 || a.counts["PATCH /pulls/24"] != 0 {
				t.Errorf("requests %v", a.counts)
			}
		})
	}
	c, a := setup(t)
	for _, title := range []string{"", " ", "two\nlines", strings.Repeat("x", 257)} {
		if _, err := c.DescribePullRequest(t.Context(), taskID, PullRequest{Number: 23, Commit: headSHA}, title, "Checked"); err == nil {
			t.Errorf("accepted the title %q", title)
		}
	}
	if _, err := c.PublishedPullRequest(t.Context(), "../main", PullRequest{Number: 23, Commit: headSHA}); err == nil {
		t.Error("accepted a task that is none")
	}
	if len(a.counts) != 0 {
		t.Errorf("requests %v for what nobody can have", a.counts)
	}
}

func TestPublishRefusesDifferentChange(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"moved", "parent", "tree", "other repo", "retargeted", "tampered before", "ambiguous history", "unchanged"} {
		t.Run(which, func(t *testing.T) {
			c, a := setup(t)
			a.remoteHead = headSHA
			original := maps.Clone(a.files)
			after := a.after
			switch which {
			case "tampered before":
				delete(original, "pkg.txt")
			case "other repo":
				a.pulls = []pull{a.pull("open")}
				a.pulls[0].Head.Repo.FullName = "fork/project"
			case "retargeted":
				a.pulls = []pull{a.pull("open")}
				a.pulls[0].Base.Ref = "other"
			case "ambiguous history":
				a.pulls = []pull{a.pull("open"), a.pull("closed")}
			case "unchanged":
				after = original
			}
			a.fault = func(_ *http.Request, key string) (int, any) {
				if which == "moved" && key == "GET /git/ref/heads/main" {
					return 200, reference{Ref: "refs/heads/main", Object: object{SHA: headSHA, Type: "commit"}}
				}
				if which == "moved" && key == "GET /compare/"+baseSHA+"..."+headSHA {
					return 200, map[string]any{"status": "diverged", "behind_by": 1}
				}
				if key == "GET /git/commits/"+headSHA {
					h := a.head()
					switch which {
					case "parent":
						h.Parents = append(h.Parents, object{SHA: headSHA})
					case "tree":
						h.Tree.SHA = treeID(a.files)
					}
					return 200, h
				}
				return -1, nil
			}
			if _, err := c.Publish(t.Context(), taskID, baseSHA, original, after, "change", "reviewed"); err == nil {
				t.Fatal("unexpectedly approved a mismatched publication")
			}
			for call := range a.counts {
				if strings.HasPrefix(call, "POST") {
					t.Errorf("unexpected write %s", call)
				}
			}
		})
	}
}

func TestFetchRefusesPartialOrUnsafeSources(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"truncated", "symlink", "submodule", "unsafe", "duplicate", "size", "blob", "redirect", "server error"} {
		t.Run(which, func(t *testing.T) {
			c, a := setup(t)
			a.fault = func(_ *http.Request, key string) (int, any) {
				switch which {
				case "redirect":
					return http.StatusFound, nil
				case "server error":
					return 500, a.wantToken
				case "blob":
					if strings.HasPrefix(key, "GET /git/blobs/") {
						return 200, map[string]string{"encoding": "base64", "content": "aA=="}
					}
					return -1, nil
				}
				if !strings.HasPrefix(key, "GET /git/trees/") {
					return -1, nil
				}
				item := entry{Path: "file", Mode: "100644", Type: "blob", SHA: baseSHA, Size: new(0)}
				switch which {
				case "symlink":
					item.Mode = "120000"
				case "submodule":
					item.Mode, item.Type = "160000", "commit"
				case "unsafe":
					item.Path = "../secret"
				case "size":
					item.Size = new(MaxFileBytes + 1)
				}
				entries := []entry{item}
				if which == "duplicate" {
					entries = append(entries, item)
				}
				return 200, map[string]any{"sha": treeID(a.files), "tree": entries, "truncated": which == "truncated"}
			}
			if _, err := c.Fetch(t.Context(), baseSHA, ""); err == nil || strings.Contains(err.Error(), a.wantToken) {
				t.Fatalf("unsafe response produced %v", err)
			}
		})
	}
}

func TestRejectsUntrustedConfiguration(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{{"https://other.example", "main"}, {"org/..", "main"}, {"org/repo", "../base"}, {"org/repo", "x.lock"}, {"org/repo", "dev?foo"}} {
		if _, err := New(pair[0], pair[1], "/one/token"); err == nil {
			t.Fatal("accepted", pair)
		}
	}
	c, a := setup(t)
	if _, err := c.Fetch(t.Context(), "main", ""); err == nil || len(a.counts) != 0 {
		t.Fatal("contacted GitHub for an unpinned reference")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a.fault = func(_ *http.Request, _ string) (int, any) { return 0, nil }
	if _, err := c.Fetch(ctx, baseSHA, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
}

func TestContainsFollowsTheHistoryOfAHead(t *testing.T) {
	t.Parallel()
	c, a := setup(t)
	a.fault = func(_ *http.Request, key string) (int, any) {
		switch key {
		case "GET /compare/" + baseSHA + "..." + headSHA:
			return 200, map[string]any{"status": "ahead", "behind_by": 0}
		case "GET /compare/" + headSHA + "..." + baseSHA:
			return 200, map[string]any{"status": "behind", "behind_by": 1}
		}
		return 404, nil
	}
	if !c.Contains(t.Context(), headSHA, baseSHA) {
		t.Error("the head does not have the commit that it was added to")
	}
	for _, not := range [][2]string{{baseSHA, headSHA}, {headSHA, strings.Repeat("3", 40)}, {headSHA, ""}, {"main", baseSHA}} {
		if c.Contains(t.Context(), not[0], not[1]) {
			t.Errorf("%q has %q", not[0], not[1])
		}
	}
	if len(a.counts) != 3 {
		t.Errorf("GitHub was asked for %v", a.counts)
	}
}

// The base branch may move on while a person reads the request. The pull request
// starts at the change's commit all the same, unless the branch has lost it.
func TestPublishNeedsTheTestedCommitOnTheBase(t *testing.T) {
	t.Parallel()
	live := strings.Repeat("3", 40)
	for status, behind := range map[string]int{"ahead": 0, "behind": 1, "diverged": 2} {
		for _, when := range []int{1, 2, 3} {
			c, a := setup(t)
			reads := 0
			a.fault = func(r *http.Request, key string) (int, any) {
				switch key {
				case "GET /git/ref/heads/main":
					if reads++; reads >= when {
						return 200, reference{Ref: "refs/heads/main", Object: object{SHA: live, Type: "commit"}}
					}
				case "GET /compare/" + baseSHA + "..." + live:
					if r.URL.RawQuery != "per_page=1&page=2" {
						t.Errorf("the comparison asks for %q and gets every changed file", r.URL.RawQuery)
					}
					return 200, map[string]any{"status": status, "behind_by": behind}
				case "POST /pulls":
					opened := a.pull("open")
					opened.Base.SHA = live
					a.pulls = []pull{opened}
					return 201, opened
				}
				return -1, nil
			}
			got, err := c.Publish(t.Context(), taskID, baseSHA, a.files, a.after, "change", "reviewed")
			if status == "ahead" {
				if err != nil || got.Number != 23 || got.Commit != headSHA {
					t.Errorf("the base moved on at read %d: %+v, %v", when, got, err)
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), "base branch was rewritten") || got.Number != 0 || len(a.pulls) != 0 {
				t.Errorf("the base is %s at read %d: %+v, %v", status, when, got, err)
			}
		}
	}
	// The branch is rewritten between the last look and the pull request.
	c, a := setup(t)
	a.fault = func(_ *http.Request, key string) (int, any) {
		switch key {
		case "GET /compare/" + baseSHA + "..." + live:
			return 200, map[string]any{"status": "diverged", "behind_by": 1}
		case "POST /pulls":
			opened := a.pull("open")
			opened.Base.SHA = live
			a.pulls = []pull{opened}
			return 201, opened
		}
		return -1, nil
	}
	if got, err := c.Publish(t.Context(), taskID, baseSHA, a.files, a.after, "change", "reviewed"); err == nil || !strings.Contains(err.Error(), "inspect pull request 23") || !strings.Contains(err.Error(), "rewritten") || got.Number != 0 {
		t.Errorf("a pull request on a rewritten base: %+v, %v", got, err)
	}
	// A comparison that fails says nothing about the branch.
	c, a = setup(t)
	a.fault = func(_ *http.Request, key string) (int, any) {
		if key == "GET /git/ref/heads/main" {
			return 200, reference{Ref: "refs/heads/main", Object: object{SHA: live, Type: "commit"}}
		}
		if strings.HasPrefix(key, "GET /compare/") {
			return 502, nil
		}
		return -1, nil
	}
	if _, err := c.Publish(t.Context(), taskID, baseSHA, a.files, a.after, "change", "reviewed"); err == nil || !strings.Contains(err.Error(), "cannot compare") || !strings.Contains(err.Error(), "502") {
		t.Errorf("a failed comparison: %v", err)
	}
	// A checkout of files starts at the head of the branch alone.
	if _, err := c.Fetch(t.Context(), baseSHA, ""); err == nil || !strings.Contains(err.Error(), "base branch moved") {
		t.Errorf("fetched an older commit: %v", err)
	}
}
