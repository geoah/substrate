package engine

import (
	"encoding/json"
	"strings"
	"testing"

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
		if out, err := l.finishWorkspace(ctx, server, tool, args, content); err == nil || out != "" {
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
