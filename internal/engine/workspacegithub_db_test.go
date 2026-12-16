package engine

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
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
	for _, bad := range []string{strings.Replace(string(raw), "https:", "http:", 1), strings.Replace(string(raw), "src", ".github/workflows", 1), strings.Replace(string(raw), "src", "../", 1)} {
		if _, err := WithWorkspaceGitHub(bad); err == nil {
			t.Fatal("invalid grant accepted")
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
			return reply(200, map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "commit", "sha": advancedSHA}})
		case "GET /compare/" + baseSHA + "..." + advancedSHA:
			return reply(200, map[string]any{"status": "ahead", "behind_by": 0})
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
				"base": map[string]any{"ref": "main", "sha": advancedSHA, "repo": map[string]string{"full_name": "org/project"}},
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
	args := map[string]any{"task": taskID, "revision": 3, "review": review, "title": "Fix app", "body": "Verified", "githubAccount": stamp}
	out, err := l.finishWorkspace(ctx, nil, server, tool, args, rpc.Result.Content[0].Text)
	if err != nil || !strings.Contains(out, `"number":88`) || blobReads.Load() != 0 {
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
	var reviewFetch, commentFetch, issueFetch, statusFetch, patchRefCount atomic.Int32
	ds.svc.githubTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/org/project")
		reply := func(code int, v any) (*http.Response, error) {
			b, _ := json.Marshal(v)
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), Request: r}, nil
		}
		switch key {
		case "GET /pulls":
			return reply(200, []map[string]any{{
				"number": 88, "state": "open",
				"base": map[string]any{"ref": "main", "sha": baseSHA, "repo": map[string]string{"full_name": "org/project"}},
				"head": map[string]any{"ref": "substrate/" + taskID, "sha": branchHead, "repo": map[string]string{"full_name": "org/project"}},
			}})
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
	worker := mcp.NewToolServer("worker", "1", []mcp.Tool{{
		Name: "workspace_confirm", Input: map[string]any{"type": "object"},
		Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var in struct {
				Task        string                  `json:"task"`
				Revision    int                     `json:"revision"`
				PullRequest agentgithub.PullRequest `json:"pullRequest"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			confirmedCommits = append(confirmedCommits, fmt.Sprintf("%s:%d:%s", in.Task, in.Revision, in.PullRequest.Commit))
			return map[string]any{"phase": "published"}, nil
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

	ciTool := &resolvedMCPTool{remoteName: "workspace_ci"}
	ciArgs := map[string]any{"_scope": "scope", "task": taskID, "revision": 4}
	ciOut, err := l.finishWorkspace(ctx, mcpClient, server, ciTool, ciArgs, toolJSON(map[string]any{"task": taskID, "sha": baseSHA, "includeReviews": true}))
	if err != nil || !strings.Contains(ciOut, `"LGTM"`) || reviewFetch.Load() != 1 || commentFetch.Load() != 1 || issueFetch.Load() != 1 || statusFetch.Load() != 1 {
		t.Fatalf("finishWorkspace ci includeReviews = %q, err=%v", ciOut, err)
	}
	if len(confirmedCommits) != 2 || confirmedCommits[0] != taskID+":4:"+head2 || confirmedCommits[1] != taskID+":4:"+head2 {
		t.Fatalf("workspace_confirm callbacks = %v", confirmedCommits)
	}
}
