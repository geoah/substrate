package engine

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestWorkspaceGrantIsNarrowAndFailsClosed(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "thread"}
	server := &erow{ID: "sandbox", Props: map[string]any{"preset": "sandbox", "url": "https://sandbox.example/mcp"}}
	g := workspaceGrant{RepositoryID: ds.info.ID, Person: ds.turnPerson(ctx), Agent: ag.Identity(), Server: server.ID, URL: propString(server, "url"), Account: "owner", Project: "org/project", Base: "main", Directory: "src"}
	ds.svc.workspaceGitHub = &g
	if l.githubGrant(ctx, server) == nil {
		t.Fatal("matching owner denied")
	}
	for _, field := range []*string{&g.RepositoryID, &g.Person, &g.Agent, &g.Server, &g.URL} {
		old := *field
		*field = "different"
		if l.githubGrant(ctx, server) != nil {
			t.Fatal("grant escaped its binding")
		}
		*field = old
	}
	if _, err := g.stamp(ctx, ds); err == nil {
		t.Fatal("stamp issued for a missing account")
	}
	tool := &resolvedMCPTool{remoteName: "workspace_publish", approval: vocabulary.FunctionApprovalRequired}
	args := map[string]any{"task": "a", "revision": 3, "githubAccount": "grant"}
	for _, content := range []string{`{"number":1}`, `{"githubProposal":{"Task":"b","Revision":3}}`, `{"githubProposal":{"Task":"a","Revision":3}}`} {
		if out, err := l.finishWorkspace(ctx, nil, server, tool, args, content); err == nil || out != "" {
			t.Fatal("accepted unbound or forged response")
		}
	}
	g.Person = "idn-test"
	raw, _ := json.Marshal(g)
	if _, err := WithWorkspaceGitHub(string(raw)); err != nil {
		t.Fatal(err)
	}
	// Whole values: three letters alone can stand in the repository's id too.
	for _, bad := range []string{strings.Replace(string(raw), "https:", "http:", 1), strings.Replace(string(raw), `"src"`, `".github/workflows"`, 1), strings.Replace(string(raw), `"src"`, `"../"`, 1)} {
		if _, err := WithWorkspaceGitHub(bad); err == nil {
			t.Fatalf("invalid grant accepted: %s", bad)
		}
	}
}

func gitObjectSHA(kind string, body []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "%s %d\x00", kind, len(body))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func gitTreeSHA(entries []struct {
	mode, name, sha string
},
) string {
	var b bytes.Buffer
	for _, e := range entries {
		id, _ := hex.DecodeString(e.sha)
		fmt.Fprintf(&b, "%s %s\x00", e.mode, e.name)
		b.Write(id)
	}
	return gitObjectSHA("tree", b.Bytes())
}

func TestFinishWorkspaceDeltaLargePayloadAndBaseAdvance(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		{
			"kind":     kindPackage,
			"metadata": map[string]any{"id": "providers.substrate.reamde.dev/github"},
			"data":     map[string]any{"authority": "providers.substrate.reamde.dev", "package": "github", "version": 1},
		},
		{
			"kind":     kindKind,
			"metadata": map[string]any{"id": githubAccountKind},
			"data": map[string]any{
				"authority": "providers.substrate.reamde.dev", "package": "github",
				"names":           map[string]any{"singular": "account"},
				"displayTemplate": "{label}",
				"properties": map[string]any{
					"label":         map[string]any{"type": "string"},
					"tokenRef":      map[string]any{"type": "secret", "writer": "system"},
					"tokenStatus":   map[string]any{"type": "string", "writer": "system"},
					"grantedScopes": map[string]any{"type": "string", "repeated": true, "writer": "system"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorSystem, substrate.PutInput{
		Kind: githubAccountKind, ID: "owner", Properties: map[string]any{"label": "GitHub", "grantedScopes": []any{"read:user,repo"}},
	}); err != nil {
		t.Fatal(err)
	}
	acct := eref{Kind: githubAccountKind, ID: "owner"}
	if err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
		ref, err := newID()
		if err != nil {
			return err
		}
		if err := t.putCredential(ref, acct, &oauth2.Token{AccessToken: "gh-secret", Expiry: time.Now().Add(time.Hour)}); err != nil {
			return err
		}
		_, err = t.patch(acct, substrate.PatchInput{Properties: map[string]any{propTokenRef: ref, propTokenStatus: tokenStatusConnected}})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	const (
		taskID      = "0123456789abcdef0123456789abcdef"
		baseSHA     = "1111111111111111111111111111111111111111"
		advancedSHA = "3333333333333333333333333333333333333333"
		headSHA     = "2222222222222222222222222222222222222222"
	)
	bigData := []byte(strings.Repeat("large\n", 10<<10))
	oldApp := []byte("old line\n")
	newApp := []byte("new line\n")
	p := agentgithub.Patch{
		Repository: "org/project", Base: "main", SHA: baseSHA, Task: taskID, Revision: 3, Verified: true, OutputDigest: strings.Repeat("5", 64),
		Original: agentgithub.Files{"src/app": {Data: oldApp}, "src/big": {Data: bigData}},
		Files:    agentgithub.Files{"src/app": {Data: newApp}, "src/big": {Data: bigData}},
	}
	review, err := p.Review()
	if err != nil {
		t.Fatal(err)
	}
	delta, err := p.Delta("src")
	if err != nil {
		t.Fatal(err)
	}
	bigSHA := gitObjectSHA("blob", bigData)
	oldAppSHA := gitObjectSHA("blob", oldApp)
	newAppSHA := gitObjectSHA("blob", newApp)
	origSrcTree := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app", oldAppSHA}, {"100644", "big", bigSHA}})
	nextSrcTree := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app", newAppSHA}, {"100644", "big", bigSHA}})
	rootOrigTree := gitTreeSHA([]struct{ mode, name, sha string }{{"40000", "src", origSrcTree}})
	rootNextTree := gitTreeSHA([]struct{ mode, name, sha string }{{"40000", "src", nextSrcTree}})

	var blobReads atomic.Int32
	var branchHead string
	liveBase, compared := advancedSHA, map[string]any{"status": "diverged", "behind_by": 1}
	ds.svc.githubTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/org/project")
		if strings.Contains(key, "/blobs/") {
			blobReads.Add(1)
		}
		reply := func(code int, v any) (*http.Response, error) {
			b, _ := json.Marshal(v)
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), Request: r}, nil
		}
		switch key {
		case "GET /pulls":
			return reply(200, []any{})
		case "GET /git/commits/" + baseSHA:
			return reply(200, map[string]any{"sha": baseSHA, "tree": map[string]string{"sha": rootOrigTree}})
		case "GET /git/trees/" + rootOrigTree:
			return reply(200, map[string]any{"sha": rootOrigTree, "tree": []map[string]any{{"path": "src", "mode": "040000", "type": "tree", "sha": origSrcTree}}})
		case "GET /git/trees/" + origSrcTree:
			return reply(200, map[string]any{"sha": origSrcTree, "tree": []map[string]any{
				{"path": "app", "mode": "100644", "type": "blob", "sha": oldAppSHA, "size": len(oldApp)},
				{"path": "big", "mode": "100644", "type": "blob", "sha": bigSHA, "size": len(bigData)},
			}})
		case "GET /git/ref/heads/main":
			return reply(200, map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "commit", "sha": liveBase}})
		case "GET /compare/" + baseSHA + "..." + advancedSHA:
			return reply(200, compared)
		case "GET /git/ref/heads/substrate/" + taskID:
			if branchHead == "" {
				return reply(404, map[string]string{"message": "Not Found"})
			}
			return reply(200, map[string]any{"ref": "refs/heads/substrate/" + taskID, "object": map[string]string{"type": "commit", "sha": branchHead}})
		case "POST /git/trees":
			var body struct {
				BaseTree string `json:"base_tree"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.BaseTree == "" {
				return reply(201, map[string]string{"sha": nextSrcTree})
			}
			return reply(201, map[string]string{"sha": rootNextTree})
		case "POST /git/commits":
			return reply(201, map[string]any{"sha": headSHA, "tree": map[string]string{"sha": rootNextTree}, "parents": []map[string]string{{"sha": baseSHA}}})
		case "POST /git/refs":
			branchHead = headSHA
			return reply(201, map[string]any{"ref": "refs/heads/substrate/" + taskID, "object": map[string]string{"type": "commit", "sha": headSHA}})
		case "GET /git/commits/" + headSHA:
			return reply(200, map[string]any{"sha": headSHA, "tree": map[string]string{"sha": rootNextTree}, "parents": []map[string]string{{"sha": baseSHA}}})
		case "POST /pulls":
			return reply(201, map[string]any{
				"number": 88, "state": "open",
				"base": map[string]any{"ref": "main", "sha": liveBase, "repo": map[string]string{"full_name": "org/project"}},
				"head": map[string]any{"ref": "substrate/" + taskID, "sha": headSHA, "repo": map[string]string{"full_name": "org/project"}},
			})
		}
		t.Fatalf("unexpected GitHub request %s", key)
		return nil, nil
	})

	server := &erow{ID: "sandbox", Props: map[string]any{"preset": "sandbox", "url": "https://sandbox.example/mcp"}}
	g := workspaceGrant{RepositoryID: ds.info.ID, Person: ds.turnPerson(ctx), Agent: ag.Identity(), Server: server.ID, URL: propString(server, "url"), Account: "owner", Project: "org/project", Base: "main", Directory: "src"}
	ds.svc.workspaceGitHub = &g
	l := agentLoop{ds: ds, ag: ag, threadID: "thread"}

	// Confirm the delta survives mcp.NewToolServer without summary mangling (> 50 KiB payload).
	padding := strings.Repeat("p", 50<<10)
	worker := mcp.NewToolServer("worker", "1", []mcp.Tool{{
		Name: "workspace_publish", Input: map[string]any{"type": "object"},
		Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return mcp.LargeResult{Value: map[string]any{"githubDelta": delta, "note": padding}}, nil
		},
	}})
	reqBody, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "workspace_publish", "arguments": map[string]any{}}})
	status, rawResp := worker.Handle(ctx, nil, reqBody, "")
	var rpc struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if status != http.StatusOK || json.Unmarshal(rawResp, &rpc) != nil || rpc.Result.IsError || !strings.Contains(rpc.Result.Content[0].Text, padding) {
		t.Fatalf("LargeResult mangled by MCP server: status=%d err=%v len=%d", status, rpc.Result.IsError, len(rpc.Result.Content))
	}
	stamp, err := g.stamp(ctx, ds)
	if err != nil {
		t.Fatal(err)
	}
	tool := &resolvedMCPTool{remoteName: "workspace_publish", approval: vocabulary.FunctionApprovalRequired}
	// It opens with these words, so there is nothing to change about them.
	args := map[string]any{"task": taskID, "revision": 3, "review": review, "title": "Fix app", "body": "Verified", "retitle": true, "githubAccount": stamp}
	out, err := l.finishWorkspace(ctx, nil, server, tool, args, rpc.Result.Content[0].Text)
	if err == nil || !strings.Contains(err.Error(), "base branch was rewritten") || branchHead != "" {
		t.Fatalf("published onto a base branch without the draft's commit: %q, %v", out, err)
	}
	// A base that only moved on needs no other test and no other approval.
	compared = map[string]any{"status": "ahead", "behind_by": 0}
	out, err = l.finishWorkspace(ctx, nil, server, tool, args, rpc.Result.Content[0].Text)
	if err != nil || !strings.Contains(out, `"number":88`) || strings.Contains(out, "note") || blobReads.Load() != 0 {
		t.Fatalf("finishWorkspace delta = %q, err=%v, blobReads=%d", out, err, blobReads.Load())
	}

	// Verify Docker-mode workspace_ci pass-through when no broker grant is set.
	ds.svc.workspaceGitHub = nil
	ciTool := &resolvedMCPTool{remoteName: "workspace_ci"}
	ciBody := `{"pullRequest":{"number":7},"checks":[]}`
	if got, err := l.finishWorkspace(ctx, nil, server, ciTool, map[string]any{"task": taskID}, ciBody); err != nil || got != ciBody {
		t.Fatalf("Docker workspace_ci pass-through = %q, %v", got, err)
	}
}

func TestWithWorkspaceGitHubRootAndFinishUpdateDeltaConfirm(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		{
			"kind":     kindPackage,
			"metadata": map[string]any{"id": "providers.substrate.reamde.dev/github"},
			"data":     map[string]any{"authority": "providers.substrate.reamde.dev", "package": "github", "version": 1},
		},
		{
			"kind":     kindKind,
			"metadata": map[string]any{"id": githubAccountKind},
			"data": map[string]any{
				"authority": "providers.substrate.reamde.dev", "package": "github",
				"names":           map[string]any{"singular": "account"},
				"displayTemplate": "{label}",
				"properties": map[string]any{
					"label":         map[string]any{"type": "string"},
					"tokenRef":      map[string]any{"type": "secret", "writer": "system"},
					"tokenStatus":   map[string]any{"type": "string", "writer": "system"},
					"grantedScopes": map[string]any{"type": "string", "repeated": true, "writer": "system"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorSystem, substrate.PutInput{
		Kind: githubAccountKind, ID: "owner", Properties: map[string]any{"label": "GitHub", "grantedScopes": []any{"repo"}},
	}); err != nil {
		t.Fatal(err)
	}
	acct := eref{Kind: githubAccountKind, ID: "owner"}
	if err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
		ref, err := newID()
		if err != nil {
			return err
		}
		if err := t.putCredential(ref, acct, &oauth2.Token{AccessToken: "gh-secret", Expiry: time.Now().Add(time.Hour)}); err != nil {
			return err
		}
		_, err = t.patch(acct, substrate.PatchInput{Properties: map[string]any{propTokenRef: ref, propTokenStatus: tokenStatusConnected}})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	server := &erow{ID: "sandbox", Props: map[string]any{"preset": "sandbox", "url": "https://sandbox.example/mcp"}}
	g := workspaceGrant{
		RepositoryID: ds.info.ID, Person: ds.turnPerson(ctx), Agent: ag.Identity(),
		Server: server.ID, URL: propString(server, "url"), Account: "owner",
		Project: "org/project", Base: "main", Directory: ".",
	}
	wg := g
	wg.Person = "idn-test"
	rawGrant, _ := json.Marshal(wg)
	if _, err := WithWorkspaceGitHub(string(rawGrant)); err != nil {
		t.Fatalf("WithWorkspaceGitHub(\".\") rejected: %v", err)
	}
	for _, bad := range []string{
		strings.Replace(string(rawGrant), `"directory":"."`, `"directory":".github/workflows"`, 1),
		strings.Replace(string(rawGrant), `"directory":"."`, `"directory":"../secret"`, 1),
	} {
		if _, err := WithWorkspaceGitHub(bad); err == nil {
			t.Fatalf("invalid grant accepted: %s", bad)
		}
	}
	ds.svc.workspaceGitHub = &g
	l := agentLoop{ds: ds, ag: ag, threadID: "thread"}

	const (
		taskID  = "0123456789abcdef0123456789abcdef"
		baseSHA = "1111111111111111111111111111111111111111"
		head1   = "2222222222222222222222222222222222222222"
		head2   = "3333333333333333333333333333333333333333"
	)
	oldApp := []byte("old\n")
	newApp := []byte("v2\n")
	oldBlob := gitObjectSHA("blob", oldApp)
	newBlob := gitObjectSHA("blob", newApp)
	rootBefore := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app.txt", oldBlob}})
	tree1 := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app.txt", gitObjectSHA("blob", []byte("v1\n"))}})
	tree2 := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app.txt", newBlob}})

	p := agentgithub.Patch{
		Repository: "org/project", Base: "main", SHA: baseSHA, Task: taskID, Revision: 4,
		Verified: true, OutputDigest: strings.Repeat("5", 64), OriginalTreeSHA: rootBefore,
		Original: agentgithub.Files{"app.txt": {Data: oldApp}},
		Files:    agentgithub.Files{"app.txt": {Data: newApp}},
	}
	review, err := p.Review()
	if err != nil {
		t.Fatal(err)
	}
	delta, err := p.Delta("")
	if err != nil {
		t.Fatal(err)
	}

	branchHead := head1
	prTitle, prBody := "Fix v1", "Opened with this"
	unanswered, behind := false, false
	var requests, reviewFetch, commentFetch, issueFetch, statusFetch, patchRefCount, patchPullCount atomic.Int32
	ds.svc.githubTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/org/project")
		reply := func(code int, v any) (*http.Response, error) {
			b, _ := json.Marshal(v)
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), Request: r}, nil
		}
		listed := branchHead
		if behind {
			listed = head1
		}
		pull := map[string]any{
			"number": 88, "state": "open", "title": prTitle, "body": prBody,
			"base": map[string]any{"ref": "main", "sha": baseSHA, "repo": map[string]string{"full_name": "org/project"}},
			"head": map[string]any{"ref": "substrate/" + taskID, "sha": listed, "repo": map[string]string{"full_name": "org/project"}},
		}
		switch key {
		case "GET /pulls":
			return reply(200, []map[string]any{pull})
		case "GET /pulls/88":
			pull["comments"], pull["review_comments"] = 1, 1
			return reply(200, pull)
		case "PATCH /pulls/88":
			patchPullCount.Add(1)
			var in struct{ Title, Body string }
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				return nil, err
			}
			if unanswered {
				return nil, errors.New("connection lost")
			}
			prTitle, prBody = in.Title, in.Body
			return reply(200, pull)
		case "GET /git/ref/heads/main":
			return reply(200, map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "commit", "sha": baseSHA}})
		case "GET /compare/" + baseSHA + "..." + head1, "GET /compare/" + baseSHA + "..." + head2:
			return reply(200, map[string]any{"status": "ahead", "behind_by": 0})
		case "GET /git/commits/" + baseSHA:
			return reply(200, map[string]any{"sha": baseSHA, "tree": map[string]string{"sha": rootBefore}})
		case "GET /git/commits/" + head1:
			return reply(200, map[string]any{"sha": head1, "tree": map[string]string{"sha": tree1}, "parents": []map[string]string{{"sha": baseSHA}}})
		case "GET /git/commits/" + head2:
			return reply(200, map[string]any{"sha": head2, "tree": map[string]string{"sha": tree2}, "parents": []map[string]string{{"sha": head1}}})
		case "GET /git/ref/heads/substrate/" + taskID:
			return reply(200, map[string]any{"ref": "refs/heads/substrate/" + taskID, "object": map[string]string{"type": "commit", "sha": branchHead}})
		case "GET /git/trees/" + rootBefore:
			return reply(200, map[string]any{"sha": rootBefore, "tree": []map[string]any{{"path": "app.txt", "mode": "100644", "type": "blob", "sha": oldBlob, "size": len(oldApp)}}})
		case "POST /git/trees":
			return reply(201, map[string]string{"sha": tree2})
		case "POST /git/commits":
			return reply(201, map[string]any{"sha": head2, "tree": map[string]string{"sha": tree2}, "parents": []map[string]string{{"sha": head1}}})
		case "PATCH /git/refs/heads/substrate/" + taskID:
			patchRefCount.Add(1)
			branchHead = head2
			return reply(200, map[string]any{"ref": "refs/heads/substrate/" + taskID, "object": map[string]string{"type": "commit", "sha": head2}})
		case "GET /commits/" + head2 + "/check-runs":
			return reply(200, map[string]any{"total_count": 0, "check_runs": []any{}})
		case "GET /commits/" + head2 + "/status":
			statusFetch.Add(1)
			return reply(200, map[string]any{"state": "success", "statuses": []any{}})
		case "GET /pulls/88/reviews":
			reviewFetch.Add(1)
			return reply(200, []map[string]any{{"user": map[string]string{"login": "alice"}, "state": "APPROVED", "body": "LGTM"}})
		case "GET /pulls/88/comments":
			commentFetch.Add(1)
			return reply(200, []any{})
		case "GET /issues/88/comments":
			issueFetch.Add(1)
			return reply(200, []any{})
		}
		t.Fatalf("unexpected GitHub request %s", key)
		return nil, nil
	})

	var confirmedCommits []string
	refuses := false
	worker := mcp.NewToolServer("worker", "1", []mcp.Tool{{
		Name: "workspace_confirm", Input: map[string]any{"type": "object"},
		Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			if refuses {
				return nil, errors.New("busy")
			}
			var in struct {
				Task        string                  `json:"task"`
				Revision    int                     `json:"revision"`
				PullRequest agentgithub.PullRequest `json:"pullRequest"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			confirmedCommits = append(confirmedCommits, fmt.Sprintf("%s:%d:%s", in.Task, in.Revision, in.PullRequest.Commit))
			return map[string]any{"phase": "published", "expiresAt": "2031-06-13T11:00:00Z"}, nil
		},
	}})
	mcpClient, err := mcp.NewClient(mcp.ClientConfig{
		URL: "https://sandbox.example/mcp",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			code, resp := worker.Handle(r.Context(), nil, raw, "")
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(resp)), Request: r}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}

	stamp, err := g.stamp(ctx, ds)
	if err != nil {
		t.Fatal(err)
	}
	pubTool := &resolvedMCPTool{remoteName: "workspace_publish", approval: vocabulary.FunctionApprovalRequired}
	pubArgs := map[string]any{"_scope": "scope", "task": taskID, "revision": 4, "review": review, "title": "Fix v2", "body": "Update", "githubAccount": stamp}
	pubOut, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, toolJSON(map[string]any{"githubDelta": delta, "expectedHead": head1}))
	if err != nil || !strings.Contains(pubOut, head2) || patchRefCount.Load() != 1 {
		t.Fatalf("finishWorkspace expectedHead = %q, err=%v patch=%d", pubOut, err, patchRefCount.Load())
	}
	// The task's record takes the renewed deadline from this answer.
	if !strings.Contains(pubOut, `"expiresAt":"2031-06-13T11:00:00Z"`) {
		t.Fatalf("publication lost the draft's new deadline: %s", pubOut)
	}
	// Once the worker has confirmed, a watch may read GitHub without it.
	const confirmed = `"publishedBase":"` + baseSHA + `"`
	if !strings.Contains(pubOut, confirmed) {
		t.Fatalf("a confirmed publication does not name its base: %s", pubOut)
	}

	ciTool := &resolvedMCPTool{remoteName: "workspace_ci"}
	ciArgs := map[string]any{"_scope": "scope", "task": taskID, "revision": 4}
	ciOut, err := l.finishWorkspace(ctx, mcpClient, server, ciTool, ciArgs, toolJSON(map[string]any{"task": taskID, "sha": baseSHA, "includeReviews": true, "githubDelta": delta, "expectedHead": head1}))
	if err != nil || !strings.Contains(ciOut, `"LGTM"`) || reviewFetch.Load() != 1 || commentFetch.Load() != 1 || issueFetch.Load() != 1 || statusFetch.Load() != 1 {
		t.Fatalf("finishWorkspace ci includeReviews = %q, err=%v", ciOut, err)
	}
	pending := toolJSON(map[string]any{"task": taskID, "sha": baseSHA, "githubDelta": delta, "expectedHead": head1})
	published := toolJSON(map[string]any{"task": taskID, "sha": baseSHA, "expectedHead": head2})
	for _, c := range []struct {
		answer  string
		refuses bool
		want    bool
	}{{pending, false, true}, {pending, true, false}, {published, true, true}} {
		refuses = c.refuses
		got, err := l.finishWorkspace(ctx, mcpClient, server, ciTool, ciArgs, c.answer)
		if err != nil || strings.Contains(got, confirmed) != c.want {
			t.Fatalf("refuses %t: base named = %t, want %t: %s, %v", c.refuses, !c.want, c.want, got, err)
		}
	}
	refuses, confirmedCommits = false, confirmedCommits[:2]
	// A conflicting tree on a valid task branch cannot reconcile the
	// interrupted submission. It must leave the worker frozen.
	delta.Changed["app.txt"] = agentgithub.File{Data: []byte("different content")}
	if got, e := l.finishWorkspace(ctx, mcpClient, server, ciTool, ciArgs, toolJSON(map[string]any{"task": taskID, "sha": baseSHA, "githubDelta": delta, "expectedHead": head1})); e == nil || got != "" {
		t.Fatalf("accepted a different tree: %q %v", got, e)
	}
	if len(confirmedCommits) != 2 || confirmedCommits[0] != taskID+":4:"+head2 || confirmedCommits[1] != taskID+":4:"+head2 {
		t.Fatalf("workspace_confirm callbacks = %v", confirmedCommits)
	}

	// The pull request has the revision now, and the worker answers with its
	// receipt. Publishing it again writes nothing, whatever it says, unless the
	// pull request is to get these words for its own.
	says := func(title, body string, edits, commits int32) {
		t.Helper()
		if prTitle != title || prBody != body || patchPullCount.Load() != edits || patchRefCount.Load() != commits {
			t.Fatalf("the pull request says %q, %q after %d edits and %d commits, want %q, %q after %d and %d",
				prTitle, prBody, patchPullCount.Load(), patchRefCount.Load(), title, body, edits, commits)
		}
	}
	says("Fix v1", "Opened with this", 0, 1)
	receipt := map[string]any{
		"number": 88, "url": "https://example.com/", "state": "open", "branch": "substrate/" + taskID, "commit": head2,
		"publishedBase": baseSHA, "note": "It keeps its title.",
	}
	for _, title := range []string{"Fix v2", "fix: app v2"} {
		pubArgs["title"] = title
		got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, toolJSON(receipt))
		if err != nil || !strings.Contains(got, `"url":"https://github.com/org/project/pull/88"`) || !strings.Contains(got, confirmed) || !strings.Contains(got, `"note":"It keeps its title."`) {
			t.Fatalf("published revision again = %q, %v", got, err)
		}
		says("Fix v1", "Opened with this", 0, 1)
	}
	pubArgs["body"], pubArgs["retitle"] = "Why and how", true
	unanswered = true
	if got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, toolJSON(receipt)); err == nil || !strings.Contains(err.Error(), "title and body unconfirmed, publish again") {
		t.Fatalf("a lost answer = %q, %v", got, err)
	}
	says("Fix v1", "Opened with this", 1, 1)
	unanswered = false
	for range 2 {
		got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, toolJSON(receipt))
		if err != nil || !strings.Contains(got, `"number":88`) || !strings.Contains(got, head2) || !strings.Contains(got, confirmed) || strings.Contains(got, "note") {
			t.Fatalf("retitled = %q, %v", got, err)
		}
		says("fix: app v2", "Why and how", 2, 1)
	}
	// GitHub knows no pull request like the ones in these receipts.
	pubArgs["title"] = "fix: something else"
	for _, forged := range []map[string]any{{"number": 88, "commit": head1}, {"number": 87, "commit": head2}} {
		for _, retitle := range []bool{false, true} {
			pubArgs["retitle"] = retitle
			if got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, toolJSON(forged)); err == nil || !strings.Contains(err.Error(), "moved outside this task") {
				t.Fatalf("retitle %t took the receipt %v: %q, %v", retitle, forged, got, err)
			}
		}
	}
	sent := requests.Load()
	for _, answer := range []string{`{}`, `null`, `{"number":0}`, `{"number":"88"}`} {
		if got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, answer); err == nil || !strings.Contains(err.Error(), "missing workspace broker response") {
			t.Fatalf("%s was taken for a receipt: %q, %v", answer, got, err)
		}
	}
	unreviewed := *pubTool
	unreviewed.approval = ""
	if got, err := l.finishWorkspace(ctx, mcpClient, server, &unreviewed, pubArgs, toolJSON(receipt)); err == nil {
		t.Fatalf("retitled without an approval: %q", got)
	}
	// A worker that has its own GitHub token has done it by itself.
	delete(pubArgs, "githubAccount")
	if got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, toolJSON(receipt)); err != nil || got != toolJSON(receipt) {
		t.Fatalf("a self-contained worker's receipt = %q, %v", got, err)
	}
	if requests.Load() != sent || len(confirmedCommits) != 2 {
		t.Fatalf("%d more requests to GitHub, and the worker confirmed %v", requests.Load()-sent, confirmedCommits)
	}
	says("fix: app v2", "Why and how", 2, 1)

	// A commit brings new words along where the agent asks for it. It is
	// published all the same where GitHub does not answer about the words.
	pubArgs["githubAccount"] = stamp
	if delta, err = p.Delta(""); err != nil {
		t.Fatal(err)
	}
	branchHead, unanswered = head1, true
	update := toolJSON(map[string]any{"githubDelta": delta, "expectedHead": head1, "note": "not a receipt's"})
	got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, update)
	if err != nil || !strings.Contains(got, head2) || !strings.Contains(got, confirmed) ||
		!strings.Contains(got, `"note":"The commit is published. Giving the pull request its title and body failed: pull request title and body unconfirmed, publish again`) {
		t.Fatalf("a commit without its words = %q, %v", got, err)
	}
	says("fix: app v2", "Why and how", 3, 2)
	if len(confirmedCommits) != 3 || confirmedCommits[2] != taskID+":4:"+head2 {
		t.Fatalf("workspace_confirm callbacks = %v", confirmedCommits)
	}
	// GitHub lists the pull request with the commit before for a moment.
	branchHead, unanswered, behind = head1, false, true
	got, err = l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, update)
	if err != nil || !strings.Contains(got, head2) || !strings.Contains(got, `"expiresAt":"2031-06-13T11:00:00Z"`) || !strings.Contains(got, confirmed) || strings.Contains(got, "note") {
		t.Fatalf("a commit with new words = %q, %v", got, err)
	}
	says("fix: something else", "Why and how", 4, 3)

	// A watch reads GitHub through a worker that did not take the
	// confirmation, so the answer names no base.
	branchHead, refuses = head1, true
	if got, err := l.finishWorkspace(ctx, mcpClient, server, pubTool, pubArgs, update); err != nil || !strings.Contains(got, head2) || strings.Contains(got, confirmed) {
		t.Fatalf("an unconfirmed publication = %q, %v", got, err)
	}
	says("fix: something else", "Why and how", 4, 4)
}

func TestRecordBackedMultiRepoEnvironmentPublishing(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		{
			"kind":     kindPackage,
			"metadata": map[string]any{"id": "providers.substrate.reamde.dev/github"},
			"data":     map[string]any{"authority": "providers.substrate.reamde.dev", "package": "github", "version": 1},
		},
		{
			"kind":     kindKind,
			"metadata": map[string]any{"id": githubAccountKind},
			"data": map[string]any{
				"authority": "providers.substrate.reamde.dev", "package": "github",
				"names":           map[string]any{"singular": "account"},
				"displayTemplate": "{label}",
				"properties": map[string]any{
					"label":         map[string]any{"type": "string"},
					"tokenRef":      map[string]any{"type": "secret", "writer": "system"},
					"tokenStatus":   map[string]any{"type": "string", "writer": "system"},
					"grantedScopes": map[string]any{"type": "string", "repeated": true, "writer": "system"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	addAccount := func(id, secret string) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorSystem, substrate.PutInput{
			Kind: githubAccountKind, ID: id, Properties: map[string]any{"label": id, "grantedScopes": []any{"repo"}},
		}); err != nil {
			t.Fatal(err)
		}
		acct := eref{Kind: githubAccountKind, ID: id}
		if err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
			ref, err := newID()
			if err != nil {
				return err
			}
			if err := t.putCredential(ref, acct, &oauth2.Token{AccessToken: secret, Expiry: time.Now().Add(time.Hour)}); err != nil {
				return err
			}
			_, err = t.patch(acct, substrate.PatchInput{Properties: map[string]any{propTokenRef: ref, propTokenStatus: tokenStatusConnected}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	addAccount("gh-alpha", "secret-alpha")
	addAccount("gh-beta", "secret-beta")

	emptySrv := mcp.NewToolServer("sandbox", "1", nil)
	ds.svc.mcpHTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			code, resp := emptySrv.Handle(r.Context(), nil, raw, "")
			hdr := http.Header{"Content-Type": {"application/json"}, "MCP-Session-Id": {"s1"}}
			return &http.Response{StatusCode: code, Header: hdr, Body: io.NopCloser(bytes.NewReader(resp)), Request: r}, nil
		}),
	}
	addSandboxServer := func(id, url string) *erow {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindLLMMCPServer,
			ID:   id,
			Properties: map[string]any{
				"label":        id,
				"preset":       "sandbox",
				"enabled":      true,
				"transport":    "streamablehttp",
				"url":          url,
				"toolPrefix":   strings.ReplaceAll(id, "-", "_"),
				"auth":         map[string]any{"type": "none"},
				"requireGrant": true,
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, id); err != nil {
			t.Fatal(err)
		}
		row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	srvAlpha := addSandboxServer("env-alpha", "https://alpha.example/mcp")
	srvBeta := addSandboxServer("env-beta", "https://beta.example/mcp")

	// Guard checks on llm/environment repository/base/directory/runtime/githubAccount.
	badCases := []map[string]any{
		{"label": "Bad Repo", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true, "repository": "not-a-repo", "base": "main"},
		{"label": "Bad Base", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true, "repository": "team/alpha", "base": "bad..ref"},
		{"label": "Bad Dir", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true, "directory": ".github/workflows"},
		{"label": "Bad Runtime", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true, "runtime": "kubernetes"},
		{"label": "Incomplete GH", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true, "githubAccount": "gh-alpha", "repository": "team/alpha", "base": "main"},
		{"label": "Missing GH", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true, "githubAccount": "missing", "repository": "team/alpha", "base": "main", "directory": "."},
	}
	for _, props := range badCases {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindLLMEnvironment, ID: "env-alpha", Properties: props,
		}); err == nil {
			t.Fatalf("expected guardEnvironmentWrite error for %+v", props)
		}
	}

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMEnvironment,
		ID:   "env-alpha",
		Properties: map[string]any{
			"label": "Alpha", "provider": "env-alpha", "lifecycle": "ondemand", "enabled": true,
			"repository": "team/alpha", "base": "main", "directory": ".", "githubAccount": "gh-alpha", "runtime": "agentsubstrate",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMEnvironment,
		ID:   "env-beta",
		Properties: map[string]any{
			"label": "Beta", "provider": "env-beta", "lifecycle": "ondemand", "enabled": true,
			"repository": "team/beta", "base": "release", "directory": "pkg/app", "githubAccount": "gh-beta", "runtime": "docker",
		},
	}); err != nil {
		t.Fatal(err)
	}

	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	// ds.svc.workspaceGitHub stays nil: publishing must resolve solely from llm/environment.
	l := agentLoop{ds: ds, ag: ag, threadID: "thread-multi"}
	gAlpha := l.githubGrant(ctx, srvAlpha)
	gBeta := l.githubGrant(ctx, srvBeta)
	if gAlpha == nil || gAlpha.Project != "team/alpha" || gAlpha.Account != "gh-alpha" || gAlpha.Directory != "." {
		t.Fatalf("unexpected alpha grant: %+v", gAlpha)
	}
	if gBeta == nil || gBeta.Project != "team/beta" || gBeta.Base != "release" || gBeta.Account != "gh-beta" || gBeta.Directory != "pkg/app" {
		t.Fatalf("unexpected beta grant: %+v", gBeta)
	}

	// Accounts allowlist hides env-alpha when only gh-beta is allowed.
	scoped := agentLoop{
		ds: ds, ag: ag, threadID: "thread-scoped",
		in: agentInvocation{accountsRestricted: true, accounts: []string{vocabulary.RecordPath(githubAccountKind, "gh-beta")}},
	}
	if scoped.githubGrant(ctx, srvAlpha) != nil || scoped.githubGrant(ctx, srvBeta) == nil {
		t.Fatal("accounts allowlist did not filter githubGrant")
	}

	const (
		taskAlpha = "0123456789abcdef0123456789abcde1"
		taskBeta  = "0123456789abcdef0123456789abcde2"
		baseSHA   = "1111111111111111111111111111111111111111"
		headAlpha = "2222222222222222222222222222222222222221"
		headBeta  = "2222222222222222222222222222222222222222"
	)
	oldData := []byte("v1\n")
	newData := []byte("v2\n")
	oldBlob := gitObjectSHA("blob", oldData)
	newBlob := gitObjectSHA("blob", newData)

	alphaTreeOrig := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app.txt", oldBlob}})
	alphaTreeNext := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "app.txt", newBlob}})
	betaAppOrig := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "mod.go", oldBlob}})
	betaAppNext := gitTreeSHA([]struct{ mode, name, sha string }{{"100644", "mod.go", newBlob}})
	betaPkgOrig := gitTreeSHA([]struct{ mode, name, sha string }{{"40000", "app", betaAppOrig}})
	betaPkgNext := gitTreeSHA([]struct{ mode, name, sha string }{{"40000", "app", betaAppNext}})
	betaRootOrig := gitTreeSHA([]struct{ mode, name, sha string }{{"40000", "pkg", betaPkgOrig}})
	betaRootNext := gitTreeSHA([]struct{ mode, name, sha string }{{"40000", "pkg", betaPkgNext}})

	patchAlpha := agentgithub.Patch{
		Repository: "team/alpha", Base: "main", SHA: baseSHA, Task: taskAlpha, Revision: 1, Verified: true, OutputDigest: strings.Repeat("a", 64),
		Original: agentgithub.Files{"app.txt": {Data: oldData}},
		Files:    agentgithub.Files{"app.txt": {Data: newData}},
	}
	patchBeta := agentgithub.Patch{
		Repository: "team/beta", Base: "release", SHA: baseSHA, Task: taskBeta, Revision: 1, Verified: true, OutputDigest: strings.Repeat("b", 64),
		Original: agentgithub.Files{"pkg/app/mod.go": {Data: oldData}},
		Files:    agentgithub.Files{"pkg/app/mod.go": {Data: newData}},
	}
	reviewAlpha, err := patchAlpha.Review()
	if err != nil {
		t.Fatal(err)
	}
	deltaAlpha, err := patchAlpha.Delta("")
	if err != nil {
		t.Fatal(err)
	}
	reviewBeta, err := patchBeta.Review()
	if err != nil {
		t.Fatal(err)
	}
	deltaBeta, err := patchBeta.Delta("pkg/app")
	if err != nil {
		t.Fatal(err)
	}

	var alphaPub, betaPub atomic.Int32
	var alphaBranchHead, betaBranchHead string
	ds.svc.githubTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		reply := func(code int, v any) (*http.Response, error) {
			b, _ := json.Marshal(v)
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), Request: r}, nil
		}
		auth := r.Header.Get("Authorization")
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/team/alpha"):
			if auth != "Bearer secret-alpha" {
				t.Fatalf("alpha request used wrong token %q", auth)
			}
			key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/team/alpha")
			switch key {
			case "GET /pulls":
				return reply(200, []any{})
			case "GET /git/commits/" + baseSHA:
				return reply(200, map[string]any{"sha": baseSHA, "tree": map[string]string{"sha": alphaTreeOrig}})
			case "GET /git/trees/" + alphaTreeOrig:
				return reply(200, map[string]any{"sha": alphaTreeOrig, "tree": []map[string]any{{"path": "app.txt", "mode": "100644", "type": "blob", "sha": oldBlob, "size": len(oldData)}}})
			case "GET /git/ref/heads/main":
				return reply(200, map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "commit", "sha": baseSHA}})
			case "GET /compare/" + baseSHA + "..." + baseSHA:
				return reply(200, map[string]any{"status": "identical", "behind_by": 0})
			case "GET /git/ref/heads/substrate/" + taskAlpha:
				if alphaBranchHead == "" {
					return reply(404, map[string]string{"message": "Not Found"})
				}
				return reply(200, map[string]any{"ref": "refs/heads/substrate/" + taskAlpha, "object": map[string]string{"type": "commit", "sha": alphaBranchHead}})
			case "POST /git/trees":
				return reply(201, map[string]string{"sha": alphaTreeNext})
			case "POST /git/commits":
				return reply(201, map[string]any{"sha": headAlpha, "tree": map[string]string{"sha": alphaTreeNext}, "parents": []map[string]string{{"sha": baseSHA}}})
			case "POST /git/refs":
				alphaBranchHead = headAlpha
				return reply(201, map[string]any{"ref": "refs/heads/substrate/" + taskAlpha, "object": map[string]string{"type": "commit", "sha": headAlpha}})
			case "GET /git/commits/" + headAlpha:
				return reply(200, map[string]any{"sha": headAlpha, "tree": map[string]string{"sha": alphaTreeNext}, "parents": []map[string]string{{"sha": baseSHA}}})
			case "POST /pulls":
				alphaPub.Add(1)
				return reply(201, map[string]any{
					"number": 11, "state": "open",
					"base": map[string]any{"ref": "main", "sha": baseSHA, "repo": map[string]string{"full_name": "team/alpha"}},
					"head": map[string]any{"ref": "substrate/" + taskAlpha, "sha": headAlpha, "repo": map[string]string{"full_name": "team/alpha"}},
				})
			}
		case strings.HasPrefix(r.URL.Path, "/repos/team/beta"):
			if auth != "Bearer secret-beta" {
				t.Fatalf("beta request used wrong token %q", auth)
			}
			key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/team/beta")
			switch key {
			case "GET /pulls":
				return reply(200, []any{})
			case "GET /git/commits/" + baseSHA:
				return reply(200, map[string]any{"sha": baseSHA, "tree": map[string]string{"sha": betaRootOrig}})
			case "GET /git/trees/" + betaRootOrig:
				return reply(200, map[string]any{"sha": betaRootOrig, "tree": []map[string]any{{"path": "pkg", "mode": "040000", "type": "tree", "sha": betaPkgOrig}}})
			case "GET /git/trees/" + betaPkgOrig:
				return reply(200, map[string]any{"sha": betaPkgOrig, "tree": []map[string]any{{"path": "app", "mode": "040000", "type": "tree", "sha": betaAppOrig}}})
			case "GET /git/trees/" + betaAppOrig:
				return reply(200, map[string]any{"sha": betaAppOrig, "tree": []map[string]any{{"path": "mod.go", "mode": "100644", "type": "blob", "sha": oldBlob, "size": len(oldData)}}})
			case "GET /git/ref/heads/release":
				return reply(200, map[string]any{"ref": "refs/heads/release", "object": map[string]string{"type": "commit", "sha": baseSHA}})
			case "GET /compare/" + baseSHA + "..." + baseSHA:
				return reply(200, map[string]any{"status": "identical", "behind_by": 0})
			case "GET /git/ref/heads/substrate/" + taskBeta:
				if betaBranchHead == "" {
					return reply(404, map[string]string{"message": "Not Found"})
				}
				return reply(200, map[string]any{"ref": "refs/heads/substrate/" + taskBeta, "object": map[string]string{"type": "commit", "sha": betaBranchHead}})
			case "POST /git/trees":
				var body struct {
					BaseTree string `json:"base_tree"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				switch body.BaseTree {
				case "":
					return reply(201, map[string]string{"sha": betaAppNext})
				case betaRootOrig:
					return reply(201, map[string]string{"sha": betaRootNext})
				default:
					return reply(201, map[string]string{"sha": betaPkgNext})
				}
			case "POST /git/commits":
				return reply(201, map[string]any{"sha": headBeta, "tree": map[string]string{"sha": betaRootNext}, "parents": []map[string]string{{"sha": baseSHA}}})
			case "POST /git/refs":
				betaBranchHead = headBeta
				return reply(201, map[string]any{"ref": "refs/heads/substrate/" + taskBeta, "object": map[string]string{"type": "commit", "sha": headBeta}})
			case "GET /git/commits/" + headBeta:
				return reply(200, map[string]any{"sha": headBeta, "tree": map[string]string{"sha": betaRootNext}, "parents": []map[string]string{{"sha": baseSHA}}})
			case "POST /pulls":
				betaPub.Add(1)
				return reply(201, map[string]any{
					"number": 22, "state": "open",
					"base": map[string]any{"ref": "release", "sha": baseSHA, "repo": map[string]string{"full_name": "team/beta"}},
					"head": map[string]any{"ref": "substrate/" + taskBeta, "sha": headBeta, "repo": map[string]string{"full_name": "team/beta"}},
				})
			}
		}
		t.Fatalf("unexpected GitHub request %s %s", r.Method, r.URL.Path)
		return nil, nil
	})

	stampAlpha, err := gAlpha.stamp(ctx, ds)
	if err != nil {
		t.Fatal(err)
	}
	stampBeta, err := gBeta.stamp(ctx, ds)
	if err != nil {
		t.Fatal(err)
	}
	pubTool := &resolvedMCPTool{remoteName: "workspace_publish", approval: vocabulary.FunctionApprovalRequired}

	outAlpha, err := l.finishWorkspace(ctx, nil, srvAlpha, pubTool,
		map[string]any{"task": taskAlpha, "revision": 1, "review": reviewAlpha, "title": "Alpha PR", "body": "Body", "githubAccount": stampAlpha},
		toolJSON(map[string]any{"githubDelta": deltaAlpha}))
	if err != nil || !strings.Contains(outAlpha, `"number":11`) || alphaPub.Load() != 1 {
		t.Fatalf("alpha finishWorkspace = %q, err=%v pub=%d", outAlpha, err, alphaPub.Load())
	}

	outBeta, err := l.finishWorkspace(ctx, nil, srvBeta, pubTool,
		map[string]any{"task": taskBeta, "revision": 1, "review": reviewBeta, "title": "Beta PR", "body": "Body", "githubAccount": stampBeta},
		toolJSON(map[string]any{"githubDelta": deltaBeta}))
	if err != nil || !strings.Contains(outBeta, `"number":22`) || betaPub.Load() != 1 {
		t.Fatalf("beta finishWorkspace = %q, err=%v pub=%d", outBeta, err, betaPub.Load())
	}

	// Editing env-alpha repository or disabling env-beta must invalidate old stamps.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "env-alpha", substrate.PatchInput{
		Properties: map[string]any{"repository": "team/other"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := gAlpha.stamp(ctx, ds); err == nil {
		t.Fatal("expected gAlpha.stamp to fail after repository change")
	}
	if _, err := l.finishWorkspace(ctx, nil, srvAlpha, pubTool,
		map[string]any{"task": taskAlpha, "revision": 1, "review": reviewAlpha, "title": "Alpha PR", "body": "Body", "githubAccount": stampAlpha},
		toolJSON(map[string]any{"githubDelta": deltaAlpha})); err == nil {
		t.Fatal("expected finishWorkspace to reject stale stamp after repository change")
	}

	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "env-beta", substrate.PatchInput{
		Properties: map[string]any{"enabled": false},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := gBeta.stamp(ctx, ds); err == nil {
		t.Fatal("expected gBeta.stamp to fail after environment disabled")
	}
}
