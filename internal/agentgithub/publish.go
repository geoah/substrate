package agentgithub

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

type PullRequest struct {
	URL    string `json:"url"`
	State  string `json:"state"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Number int    `json:"number"`
}

type pullBranch struct {
	Ref, SHA string
	Repo     struct {
		FullName string `json:"full_name"`
	}
}

type pull struct {
	Number int
	State  string
	Base   pullBranch
	Head   pullBranch
}

type publication struct {
	branch, parent, tree string
	directory, baseTree  string
}

func (p publication) matches(got commit) bool {
	return got.Tree.SHA == p.tree && len(got.Parents) == 1 && got.Parents[0].SHA == p.parent
}

// Publish creates one new branch and pull request for an approved change.
// A retry reconciles both resources, including a closed PR whose branch
// was deleted. The worker never updates refs, merges, or reopens a PR.
func (c *Client) Publish(ctx context.Context, taskID, sha string, before, after Files, title, body string) (PullRequest, error) {
	return c.publish(ctx, taskID, sha, before, after, title, body, "")
}

func (c *Client) publish(ctx context.Context, taskID, sha string, before, after Files, title, body, directory string) (PullRequest, error) {
	if err := c.validatePublishInputs(taskID, sha, title, body); err != nil {
		return PullRequest{}, err
	}
	if err := Validate(before); err != nil {
		return PullRequest{}, err
	}
	if err := Validate(after); err != nil {
		return PullRequest{}, err
	}
	p := publication{branch: "substrate/" + taskID, parent: sha, tree: treeID(after)}
	parent, err := c.getCommit(ctx, sha)
	if err != nil {
		return PullRequest{}, err
	}
	original := treeID(before)
	if directory != "" {
		p.directory, p.baseTree = directory, parent.Tree.SHA
		p.tree, err = c.replaceDirectory(ctx, parent.Tree.SHA, directory, original, p.tree)
		if err != nil {
			return PullRequest{}, err
		}
		original = parent.Tree.SHA
	}
	if parent.Tree.SHA != original || parent.Tree.SHA == p.tree {
		return PullRequest{}, errors.New("the reviewed change is empty or starts from a different Git tree")
	}
	entries := make([]treeSpec, 0, len(after))
	for _, name := range slices.Sorted(maps.Keys(after)) {
		file := after[name]
		old, had := before[name]
		entries = append(entries, treeSpec{
			path:       name,
			mode:       file.mode(),
			unchanged:  had && slices.Equal(old.Data, file.Data),
			existingID: hex.EncodeToString(objectID("blob", file.Data)),
			file:       file,
		})
	}
	return c.publishTree(ctx, sha, p, treeID(after), entries, title, body)
}

type treeSpec struct {
	path       string
	mode       string
	unchanged  bool
	existingID string
	file       File
}

func (c *Client) validatePublishInputs(taskID, sha, title, body string) error {
	if !taskName.MatchString(taskID) || !commitID.MatchString(sha) || c.base == "substrate/"+taskID {
		return errors.New("invalid task, base branch or commit")
	}
	if strings.TrimSpace(title) == "" || len(title) > 256 || strings.ContainsAny(title, "\r\n\x00") ||
		len(body) > 32<<10 || !utf8.ValidString(title) || !utf8.ValidString(body) {
		return errors.New("invalid GitHub pull request title or body")
	}
	return nil
}

func (c *Client) publishTree(ctx context.Context, sha string, p publication, subtreeSHA string, entries []treeSpec, title, body string) (PullRequest, error) {
	if prior, err := c.findPull(ctx, p); err != nil || prior.Number != 0 {
		return prior, err
	}
	if _, err := c.checkBaseAncestor(ctx, sha); err != nil {
		return PullRequest{}, err
	}
	head, err := c.branch(ctx, p.branch)
	if errors.Is(err, errMissing) {
		head, err = c.createBranch(ctx, p, subtreeSHA, entries, title)
	}
	if err != nil {
		return PullRequest{}, err
	}
	if err := c.verifyHead(ctx, p, head); err != nil {
		return PullRequest{}, err
	}
	baseHead, err := c.checkBaseAncestor(ctx, sha)
	if err != nil {
		return PullRequest{}, err
	}

	input := map[string]string{"head": p.branch, "base": c.base, "title": title, "body": body}
	var created pull
	if err := c.request(ctx, "/pulls", input, &created); err != nil {
		// A failed response can follow a successful POST. Only read back
		// the task's branch here. Never retry a write on an ambiguous result.
		if prior, lookupErr := c.findPull(ctx, p); lookupErr == nil && prior.Number != 0 {
			return prior, nil
		}
		return PullRequest{}, fmt.Errorf("GitHub PR unconfirmed, reconcile this task before retrying: %w", err)
	}
	if created.Head.SHA != head || created.Base.Ref != c.base {
		return PullRequest{}, errors.New("a GitHub branch moved during PR creation, inspect the task branch")
	}
	if created.Base.SHA != baseHead && created.Base.SHA != sha {
		if err := c.requireAncestor(ctx, sha, created.Base.SHA); err != nil {
			return PullRequest{}, errors.New("a GitHub branch moved during PR creation, inspect the task branch")
		}
	}
	return c.result(p, created)
}

func (c *Client) verifyHead(ctx context.Context, p publication, head string) error {
	got, err := c.getCommit(ctx, head)
	if err != nil {
		return err
	}
	if !p.matches(got) {
		return errors.New("existing task branch has a different parent or tree")
	}
	return nil
}

func (c *Client) findPull(ctx context.Context, p publication) (PullRequest, error) {
	owner, _, _ := strings.Cut(c.repository, "/")
	var results []pull
	if err := c.request(ctx, "/pulls?state=all&per_page=2&head="+url.QueryEscape(owner+":"+p.branch), nil, &results); err != nil {
		return PullRequest{}, err
	}
	if results == nil || len(results) > 1 {
		return PullRequest{}, errors.New("ambiguous GitHub PR history for this task")
	}
	if len(results) == 0 {
		return PullRequest{}, nil
	}
	if err := c.verifyHead(ctx, p, results[0].Head.SHA); err != nil {
		return PullRequest{}, err
	}
	return c.result(p, results[0])
}

func (c *Client) result(p publication, got pull) (PullRequest, error) {
	if got.Number <= 0 || (got.State != "open" && got.State != "closed") ||
		got.Head.Ref != p.branch || got.Base.Ref != c.base ||
		!strings.EqualFold(got.Head.Repo.FullName, c.repository) || !strings.EqualFold(got.Base.Repo.FullName, c.repository) {
		return PullRequest{}, errors.New("unexpected GitHub pull request, inspect the task branch")
	}
	return PullRequest{
		URL:   fmt.Sprintf("https://github.com/%s/pull/%d", c.repository, got.Number),
		State: got.State, Branch: p.branch, Commit: got.Head.SHA, Number: got.Number,
	}, nil
}

func (c *Client) createBranch(ctx context.Context, p publication, subtreeSHA string, specs []treeSpec, title string) (string, error) {
	// Build the full tree. Omitting a deleted path removes it, including
	// when the change replaces a directory with a single file.
	entries := make([]map[string]string, 0, len(specs))
	for _, spec := range specs {
		entry := map[string]string{"path": spec.path, "type": "blob", "mode": spec.mode}
		if spec.unchanged {
			entry["sha"] = spec.existingID
		} else if utf8.Valid(spec.file.Data) {
			entry["content"] = string(spec.file.Data)
		} else {
			var blob object
			input := map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString(spec.file.Data)}
			if err := c.request(ctx, "/git/blobs", input, &blob); err != nil {
				return "", err
			}
			if blob.SHA != spec.existingID {
				return "", errors.New("GitHub created an unexpected blob")
			}
			entry["sha"] = spec.existingID
		}
		entries = append(entries, entry)
	}
	var tree object
	if err := c.request(ctx, "/git/trees", map[string]any{"tree": entries}, &tree); err != nil {
		return "", err
	}
	if p.directory != "" {
		if tree.SHA != subtreeSHA {
			return "", errors.New("unexpected GitHub subtree")
		}
		entry := map[string]string{"path": p.directory, "mode": "040000", "type": "tree", "sha": tree.SHA}
		if err := c.request(ctx, "/git/trees", map[string]any{"base_tree": p.baseTree, "tree": []any{entry}}, &tree); err != nil {
			return "", err
		}
	}
	if tree.SHA != p.tree {
		return "", errors.New("GitHub created a tree that differs from the reviewed change")
	}
	var got commit
	input := map[string]any{"message": title, "tree": p.tree, "parents": []string{p.parent}}
	if err := c.request(ctx, "/git/commits", input, &got); err != nil {
		return "", err
	}
	if !commitID.MatchString(got.SHA) || !p.matches(got) {
		return "", errors.New("GitHub created an unexpected commit")
	}
	if _, err := c.checkBaseAncestor(ctx, p.parent); err != nil {
		return "", err
	}
	ref := map[string]string{"ref": "refs/heads/" + p.branch, "sha": got.SHA}
	var created reference
	writeErr := c.request(ctx, "/git/refs", ref, &created)
	// Resolve even after a conflict or lost response. A concurrent retry
	// may have created a different commit with the same parent and tree.
	head, err := c.branch(ctx, p.branch)
	if err != nil && writeErr != nil {
		return "", fmt.Errorf("GitHub task branch unconfirmed: %w", writeErr)
	}
	return head, err
}
