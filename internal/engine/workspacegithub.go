package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const githubAccountKind = "providers.substrate.reamde.dev/github/account"

// A server operator can bind a single worker to one owner's existing
// GitHub account. A matching tool name or MCP preset alone grants nothing.
type workspaceGrant struct {
	RepositoryID    string `json:"repositoryID"`
	Person          string `json:"person"`
	Agent           string `json:"agent"`
	Server          string `json:"server"`
	URL             string `json:"url"`
	Account         string `json:"account"`
	Project         string `json:"project"`
	Base            string `json:"base"`
	Directory       string `json:"directory"`
	fromEnvironment bool
}

func WithWorkspaceGitHub(raw string) (Option, error) {
	var g workspaceGrant
	if err := strictjson.DecodeBytes([]byte(raw), &g, false); err != nil {
		return nil, err
	}
	u, err := url.Parse(g.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!strings.HasPrefix(g.RepositoryID, "rnd-") || !strings.HasPrefix(g.Person, "idn-") || g.Agent == "" || g.Server == "" || g.Account == "" ||
		!agentgithub.ValidEditableScope(g.Directory) || agentgithub.ValidateProject(g.Project, g.Base) != nil {
		return nil, errors.New("invalid SUBSTRATE_WORKSPACE_GITHUB binding")
	}
	return func(o *options) { o.workspaceGitHub = &g }, nil
}

func (l *agentLoop) accountAllowed(kind, id string) bool {
	if !l.in.accountsRestricted {
		return true
	}
	return slices.Contains(l.in.accounts, vocabulary.RecordPath(kind, id))
}

func (l *agentLoop) githubGrant(ctx context.Context, row *erow) *workspaceGrant {
	if l.ds == nil || row == nil || propString(row, "preset") != "sandbox" || !substrate.IsPerson(substrate.OnBehalfOfFrom(ctx)) {
		return nil
	}
	if env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: row.ID}); err == nil &&
		env != nil && env.DeletedAt == nil && env.Props["enabled"] == true && propString(env, "lifecycle") == "ondemand" {
		if _, err = l.ds.liveSandboxCatalog(ctx, env); err != nil {
			return nil
		}
		acct := propString(env, "githubAccount")
		repo := propString(env, "repository")
		base := propString(env, "base")
		dir := propString(env, "directory")
		serverURL := propString(row, "url")
		if acct != "" && repo != "" && base != "" && dir != "" && serverURL != "" &&
			agentgithub.ValidateProject(repo, base) == nil && agentgithub.ValidEditableScope(dir) {
			if !l.accountAllowed(githubAccountKind, acct) {
				return nil
			}
			return &workspaceGrant{
				RepositoryID:    l.ds.info.ID,
				Person:          l.ds.turnPerson(ctx),
				Agent:           l.ag.Identity(),
				Server:          row.ID,
				URL:             serverURL,
				Account:         acct,
				Project:         repo,
				Base:            base,
				Directory:       dir,
				fromEnvironment: true,
			}
		}
		if propRefID(env.Props["environmentProvider"]) != "" {
			return nil
		}
	}
	g := l.ds.svc.workspaceGitHub
	if g == nil || row.ID != g.Server || propString(row, "url") != g.URL ||
		l.ds.info.ID != g.RepositoryID || l.ds.turnPerson(ctx) != g.Person || l.ag.Identity() != g.Agent ||
		!l.accountAllowed(githubAccountKind, g.Account) {
		return nil
	}
	return g
}

// publishRefusal says why no pull request can come from a sandbox, nil where
// one can or where only the worker knows: one that its owner set up can hold a
// credential of its own.
func (l *agentLoop) publishRefusal(ctx context.Context, server *erow) error {
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: server.ID})
	if err != nil {
		return err
	}
	if env == nil || env.DeletedAt != nil {
		return nil
	}
	name, account := rowLabel(env), propString(env, "githubAccount")
	if account == "" {
		if !machine.IsURL(propString(server, "url")) {
			return nil
		}
		return fmt.Errorf("the environment %q has no GitHub account, so no pull request can be opened from it. The owner chooses one under Sandboxes, Environments, %s, at Pull requests, and then starts a new conversation", name, name)
	}
	if !l.accountAllowed(githubAccountKind, account) {
		return fmt.Errorf("the environment %q opens pull requests with the GitHub account %q, which this conversation may not use. The owner chooses the accounts of a conversation when starting it", name, account)
	}
	if g := l.githubGrant(ctx, server); g != nil {
		if _, err := g.account(ctx, l.ds); err != nil {
			return fmt.Errorf("the environment %q opens pull requests with the GitHub account %q, which is not connected or may not write to repositories. The owner connects it again under Providers", name, account)
		}
	}
	return nil
}

var errAccountUnavailable = errors.New("the bound GitHub account is unavailable, changed or lacks repository access")

func (g *workspaceGrant) account(ctx context.Context, ds *dataset) (string, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: githubAccountKind, ID: g.Account})
	if err != nil || row == nil || row.DeletedAt != nil || propString(row, propTokenStatus) != tokenStatusConnected || propString(row, propTokenRef) == "" ||
		!slices.Contains(splitScopes(anyStrings(row.Props[propGrantedScopes]), nil), "repo") {
		return "", errAccountUnavailable
	}
	return propString(row, propTokenRef), nil
}

func (g *workspaceGrant) stamp(ctx context.Context, ds *dataset) (string, error) {
	if g.fromEnvironment {
		env, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: g.Server})
		if err != nil || env == nil || env.DeletedAt != nil || env.Props["enabled"] != true ||
			propString(env, "lifecycle") != "ondemand" || propString(env, "githubAccount") != g.Account ||
			propString(env, "repository") != g.Project || propString(env, "base") != g.Base ||
			propString(env, "directory") != g.Directory {
			return "", errAccountUnavailable
		}
		if _, err = ds.liveSandboxCatalog(ctx, env); err != nil {
			return "", errAccountUnavailable
		}
	}
	ref, err := g.account(ctx, ds)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal([]any{g, ref})
	return fmt.Sprintf("%s (%x)", g.Account, sha256.Sum256(raw)), nil
}

// The credential stays in this process. Recheck the exact connection
// before every GitHub request, including the final branch and PR writes.
func (g *workspaceGrant) broker(ctx context.Context, ds *dataset, stamp string) (*agentgithub.Client, error) {
	ref, err := g.account(ctx, ds)
	if err != nil {
		return nil, err
	}
	client, err := agentgithub.NewBroker(g.Project, g.Base, func(ctx context.Context) (string, error) {
		current, err := g.stamp(ctx, ds)
		if err != nil || stamp != current {
			return "", errAccountUnavailable
		}
		tok, owner, _, err := ds.getCredential(ctx, ref)
		if err != nil || tok == nil || owner != (eref{Kind: githubAccountKind, ID: g.Account}) || !tok.Valid() {
			return "", errAccountUnavailable
		}
		return tok.AccessToken, nil
	})
	if err != nil {
		return nil, err
	}
	client.WithTransport(ds.svc.githubTransport)
	return client, nil
}

// githubReader is the client that reads a worker's pull requests between its
// calls.
func (l *agentLoop) githubReader(ctx context.Context, row *erow) (*agentgithub.Client, error) {
	g := l.githubGrant(ctx, row)
	if g == nil {
		return nil, errAccountUnavailable
	}
	stamp, err := g.stamp(ctx, l.ds)
	if err != nil {
		return nil, err
	}
	return g.broker(ctx, l.ds, stamp)
}

func (l *agentLoop) finishWorkspace(ctx context.Context, mcpClient *mcp.Client, row *erow, tool *resolvedMCPTool, args map[string]any, content string) (string, error) {
	if propString(row, "preset") != "sandbox" || (tool.remoteName != "workspace_publish" && tool.remoteName != "workspace_ci") {
		return content, nil
	}
	var response struct {
		Delta          *agentgithub.Delta       `json:"githubDelta"`
		Proposal       *agentgithub.Patch       `json:"githubProposal"`
		PullRequest    *agentgithub.PullRequest `json:"pullRequest"`
		Task           string                   `json:"task"`
		SHA            string                   `json:"sha"`
		IncludeReviews bool                     `json:"includeReviews"`
		ExpectedHead   string                   `json:"expectedHead"`
		PublishedBase  string                   `json:"publishedBase"`
		Note           string                   `json:"note"`
	}
	if json.Unmarshal([]byte(content), &response) != nil {
		return "", errors.New("missing workspace broker response")
	}
	// The worker's receipt of a PR that has the revision already.
	var receipt *agentgithub.PullRequest
	if tool.remoteName == "workspace_publish" && response.Delta == nil && response.Proposal == nil {
		if _, bound := args["githubAccount"]; !bound {
			return content, nil // A self-contained worker returns its own PR receipt.
		}
		if json.Unmarshal([]byte(content), &receipt) != nil || receipt == nil || receipt.Number <= 0 {
			return "", errors.New("missing workspace broker response")
		}
	}
	g := l.githubGrant(ctx, row)
	if tool.remoteName == "workspace_ci" && g == nil && response.PullRequest != nil {
		return content, nil // A self-contained worker returns its own CI check result.
	}
	if g == nil {
		if err := l.publishRefusal(ctx, row); err != nil {
			return "", err
		}
		return "", errors.New("no GitHub grant for this worker and agent")
	}
	var result any
	var err error
	if tool.remoteName == "workspace_ci" {
		if response.Task != args["task"] {
			return "", errors.New("wrong workspace task")
		}
		stamp, e := g.stamp(ctx, l.ds)
		if e != nil {
			return "", e
		}
		client, e := g.broker(ctx, l.ds, stamp)
		if e != nil {
			return "", e
		}
		result, err = client.ChecksDetailed(ctx, response.Task, response.SHA, agentgithub.Detail{Reviews: response.IncludeReviews, Logs: true})
		if err == nil {
			if m, ok := result.(map[string]any); ok {
				if pr, ok := m["pullRequest"].(agentgithub.PullRequest); ok {
					// A CI read may repair a lost publish receipt only for
					// the worker's frozen patch. Legacy CI responses remain
					// readable but cannot unlock a pending publication.
					confirmed := false
					if d := response.Delta; d != nil {
						if d.Task != response.Task || d.SHA != response.SHA || d.Revision != intFrom(args["revision"]) || d.BaseUpdate != nil && d.BaseUpdate.Number != pr.Number {
							return "", errors.New("publication receipt does not match the requested revision")
						}
						if e := client.VerifyPublishedDelta(ctx, g.Directory, *d, response.ExpectedHead, pr.Commit); e != nil {
							return "", e
						}
						_, confirmed = confirmWorkspace(ctx, mcpClient, args, pr)
					} else if response.ExpectedHead != "" {
						if response.ExpectedHead != pr.Commit {
							return "", errors.New("pull request head changed outside the workspace")
						}
						confirmWorkspace(ctx, mcpClient, args, pr)
						confirmed = true
					}
					// What a watch reads GitHub with from here on.
					if confirmed {
						m["publishedBase"] = response.SHA
					}
				}
			}
		}
	} else {
		if tool.approval != vocabulary.FunctionApprovalRequired {
			return "", errors.New("proposal does not match approved task")
		}
		stamp, _ := args["githubAccount"].(string)
		client, e := g.broker(ctx, l.ds, stamp)
		if e != nil {
			return "", e
		}
		task, _ := args["task"].(string)
		review, _ := args["review"].(string)
		title, _ := args["title"].(string)
		body, _ := args["body"].(string)
		var pr agentgithub.PullRequest
		var base, until, note string
		switch {
		case response.Delta != nil:
			delta := *response.Delta
			base = delta.SHA
			if delta.Task != args["task"] || delta.Revision != intFrom(args["revision"]) {
				return "", errors.New("proposal does not match approved task")
			}
			if response.ExpectedHead != "" {
				pr, err = client.UpdateDirectoryDelta(ctx, g.Directory, delta, response.ExpectedHead, review, title)
			} else {
				pr, err = client.PublishDirectoryDelta(ctx, g.Directory, delta, review, title, body)
			}
		case response.Proposal != nil:
			patch := *response.Proposal
			base = patch.SHA
			if patch.Task != args["task"] || patch.Revision != intFrom(args["revision"]) {
				return "", errors.New("proposal does not match approved task")
			}
			pr, err = client.PublishDirectory(ctx, g.Directory, patch, review, title, body)
		default:
			// Nothing is left to publish, and GitHub says whether that is so.
			base, note = response.PublishedBase, response.Note
			pr, err = client.PublishedPullRequest(ctx, task, *receipt)
		}
		if err == nil && receipt == nil {
			// A confirmed publication renews the draft. The answer
			// carries the new deadline into the task's record, and the
			// base a watch reads GitHub with.
			var confirmed bool
			if until, confirmed = confirmWorkspace(ctx, mcpClient, args, pr); !confirmed {
				base = ""
			}
		}
		// Last, so that a retry finds the commit there and has only this to do.
		// A PR that this publication opened has the words already.
		if err == nil && args["retitle"] == true && (receipt != nil || response.ExpectedHead != "") {
			described, e := client.DescribePullRequest(ctx, task, pr, title, body)
			switch {
			case e == nil:
				pr, note = described, ""
			case receipt != nil:
				err = e
			default:
				note = "The commit is published. Giving the pull request its title and body failed: " + e.Error() + "."
			}
		}
		result = struct {
			agentgithub.PullRequest
			ExpiresAt     string `json:"expiresAt,omitempty"`
			PublishedBase string `json:"publishedBase,omitempty"`
			Note          string `json:"note,omitempty"`
		}{pr, until, base, note}
	}
	if err != nil {
		return "", err
	}
	return toolJSON(result), nil
}

// confirmWorkspace tells the worker its publication landed. It answers when
// the draft now expires, or "" when the worker does not say, and whether the
// worker took the confirmation.
func confirmWorkspace(ctx context.Context, mcpClient *mcp.Client, args map[string]any, pr agentgithub.PullRequest) (expiresAt string, ok bool) {
	if mcpClient == nil || pr.Number <= 0 || pr.Commit == "" {
		return "", false
	}
	confirmCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := mcpClient.CallTool(confirmCtx, "workspace_confirm", map[string]any{
		"_scope":      args["_scope"],
		"task":        args["task"],
		"revision":    intFrom(args["revision"]),
		"pullRequest": pr,
	})
	if err != nil || res.IsError {
		return "", false
	}
	var draft struct{ ExpiresAt time.Time }
	if json.Unmarshal([]byte(res.Content), &draft) != nil || draft.ExpiresAt.IsZero() {
		return "", true
	}
	return draft.ExpiresAt.UTC().Format(time.RFC3339Nano), true
}
