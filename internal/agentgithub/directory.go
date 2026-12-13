package agentgithub

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ValidDirectory limits a grant to one existing directory, outside
// GitHub's workflow and repository settings.
func ValidDirectory(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return ValidPath(name) && !strings.EqualFold(first, ".github") && strings.Count(name, "/") < 8
}

// PublishDirectory binds a proposal to the approval shown in chat. Both
// snapshots must cover exactly the granted subtree. Everything outside
// that subtree is retained, including symlinks and submodules.
func (c *Client) PublishDirectory(ctx context.Context, dir string, p Patch, review, title, body string) (PullRequest, error) {
	if !ValidDirectory(dir) || p.Repository != c.repository || p.Base != c.base || !p.Verified || len(p.Original) == 0 || len(p.Files) == 0 || len(p.OutputDigest) != 64 {
		return PullRequest{}, errors.New("invalid or unverified GitHub proposal")
	}
	if _, err := hex.DecodeString(p.OutputDigest); err != nil {
		return PullRequest{}, errors.New("invalid check digest")
	}
	relative := func(src Files) (Files, error) {
		out := Files{}
		for name, file := range src {
			local, ok := strings.CutPrefix(name, dir+"/")
			if !ok || !ValidPath(name) {
				return nil, errors.New("path outside GitHub grant")
			}
			out[local] = file
		}
		return out, Validate(out)
	}
	before, err := relative(p.Original)
	if err != nil {
		return PullRequest{}, err
	}
	after, err := relative(p.Files)
	if err != nil {
		return PullRequest{}, err
	}
	if expected, err := p.Review(); err != nil || review != expected {
		return PullRequest{}, errors.New("GitHub proposal differs from the approved patch")
	}
	return c.publish(ctx, p.Task, p.SHA, before, after, title, body, dir)
}

// Work up from the edited directory, hashing only the direct children
// along its ancestry. GitHub returns tree entries in Git's canonical order.
// Verify that order and every sibling by rebuilding each original tree.
func (c *Client) replaceDirectory(ctx context.Context, root, dir, before, after string) (string, error) {
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []entry
	}
	if err := c.request(ctx, "/git/trees/"+root, nil, &tree); err != nil {
		return "", err
	}
	name, rest, nested := strings.Cut(dir, "/")
	var old, next bytes.Buffer
	found := false
	bad := errors.New("GitHub checkout does not match the pinned directory")
	if tree.Truncated || tree.SHA != root {
		return "", bad
	}
	for _, e := range tree.Tree {
		id, err := hex.DecodeString(e.SHA)
		if err != nil || len(id) != 20 || strings.ContainsAny(e.Path, "/\x00") {
			return "", bad
		}
		mode := strings.TrimPrefix(e.Mode, "0")
		fmt.Fprintf(&old, "%s %s\x00", mode, e.Path)
		old.Write(id)
		if e.Path == name {
			if found || e.Type != "tree" || mode != "40000" {
				return "", bad
			}
			found = true
			if nested {
				after, err = c.replaceDirectory(ctx, e.SHA, rest, before, after)
				if err != nil {
					return "", err
				}
			} else if e.SHA != before {
				return "", bad
			}
			id, _ = hex.DecodeString(after)
		}
		fmt.Fprintf(&next, "%s %s\x00", mode, e.Path)
		next.Write(id)
	}
	if !found || hex.EncodeToString(objectID("tree", old.Bytes())) != root {
		return "", bad
	}
	return hex.EncodeToString(objectID("tree", next.Bytes())), nil
}

type checkRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	SHA        string `json:"head_sha,omitempty"`
}

// Checks follows the actual task branch, never a model-supplied URL or ref.
func (c *Client) Checks(ctx context.Context, task, base string) (any, error) {
	if !taskName.MatchString(task) || !commitID.MatchString(base) {
		return nil, errors.New("invalid task or base")
	}
	branch := "substrate/" + task
	head, err := c.branch(ctx, branch)
	if err != nil {
		return nil, err
	}
	got, err := c.getCommit(ctx, head)
	if err != nil {
		return nil, err
	}
	if len(got.Parents) != 1 || got.Parents[0].SHA != base {
		return nil, errors.New("unexpected task branch history")
	}
	pr, err := c.findPull(ctx, publication{branch: branch, parent: base, tree: got.Tree.SHA})
	if err != nil {
		return nil, err
	}
	if pr.Number == 0 || pr.Commit != head {
		return nil, errors.New("no matching published pull request")
	}
	var runs struct {
		Total int        `json:"total_count"`
		Runs  []checkRun `json:"check_runs"`
	}
	if err := c.request(ctx, "/commits/"+head+"/check-runs?per_page=100", nil, &runs); err != nil {
		return nil, err
	}
	if runs.Runs == nil || runs.Total < len(runs.Runs) {
		return nil, errors.New("invalid check response")
	}
	for i, r := range runs.Runs {
		if r.SHA != head || r.Name == "" || r.Status == "" {
			return nil, errors.New("invalid check run")
		}
		runs.Runs[i].SHA = ""
	}
	return map[string]any{"pullRequest": pr, "checks": runs.Runs, "total": runs.Total, "partial": len(runs.Runs) < runs.Total}, nil
}
