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
	Merged bool   `json:"merged,omitempty"`
}

type pullBranch struct {
	Ref, SHA string
	Repo     struct {
		FullName string `json:"full_name"`
	}
}

type pull struct {
	Number   int
	State    string
	Title    string
	Body     string
	Merged   bool
	MergedAt string `json:"merged_at"`
	Base     pullBranch
	Head     pullBranch
	// Only the read of one pull request has these.
	Mergeable      *bool `json:"mergeable"`
	Comments       int   `json:"comments"`
	ReviewComments int   `json:"review_comments"`
}

type publication struct {
	branch, parent, tree string
	mergeParent          string
	directory, baseTree  string
}

func (p publication) matches(got commit) bool {
	if got.Tree.SHA != p.tree || len(got.Parents) == 0 || got.Parents[0].SHA != p.parent {
		return false
	}
	if p.mergeParent != "" {
		return len(got.Parents) == 2 && got.Parents[1].SHA == p.mergeParent
	}
	return len(got.Parents) == 1
}

// Publish creates one new branch and pull request for an approved change.
// A retry reconciles both resources, including a closed PR whose branch
// was deleted, and gives an open PR its own title and body, whatever the PR
// says by then: they are what was approved last. The worker never updates
// refs, merges, or reopens a PR.
func (c *Client) Publish(ctx context.Context, taskID, sha string, before, after Files, title, body string) (PullRequest, error) {
	return c.publish(ctx, taskID, sha, before, after, title, body, "")
}

// UpdatePullRequest adds one follow-up commit to an open task PR.
func (c *Client) UpdatePullRequest(ctx context.Context, taskID, baseSHA, expectedHead string, before, after Files, message string) (PullRequest, error) {
	if err := c.validateUpdateInputs(taskID, baseSHA, expectedHead, message); err != nil {
		return PullRequest{}, err
	}
	if err := Validate(before); err != nil {
		return PullRequest{}, err
	}
	if err := Validate(after); err != nil {
		return PullRequest{}, err
	}
	parent, err := c.getCommit(ctx, baseSHA)
	if err != nil {
		return PullRequest{}, err
	}
	afterTree := treeID(after)
	if parent.Tree.SHA != treeID(before) || parent.Tree.SHA == afterTree {
		return PullRequest{}, errors.New("the reviewed change is empty or starts from a different Git tree")
	}
	entries := blobTreeSpecs(after, func(name string, f File) (bool, string) {
		old, had := before[name]
		return had && slices.Equal(old.Data, f.Data), hex.EncodeToString(objectID("blob", f.Data))
	})
	return c.updateBranchTree(ctx, taskID, baseSHA, expectedHead, "", "", afterTree, "", entries, message, nil)
}

// PublishedPullRequest answers with the task PR that a receipt names, as GitHub
// has it. A PR that has other commits by now is refused.
func (c *Client) PublishedPullRequest(ctx context.Context, taskID string, receipt PullRequest) (PullRequest, error) {
	pr, _, err := c.published(ctx, taskID, receipt)
	return pr, err
}

func (c *Client) published(ctx context.Context, taskID string, receipt PullRequest) (PullRequest, pull, error) {
	if !taskName.MatchString(taskID) {
		return PullRequest{}, pull{}, errors.New("invalid task")
	}
	p := publication{branch: "substrate/" + taskID}
	got, err := c.lookupTaskPull(ctx, p.branch)
	if err != nil {
		return PullRequest{}, pull{}, err
	}
	pr, err := c.result(p, got)
	if err != nil {
		return PullRequest{}, pull{}, err
	}
	if pr.State == "open" {
		// For a moment after a push a PR still shows the commit before.
		if pr.Commit, err = c.branch(ctx, p.branch); err != nil {
			return PullRequest{}, pull{}, err
		}
	}
	if pr.Number != receipt.Number || pr.Commit != receipt.Commit {
		return PullRequest{}, pull{}, errors.New("pull request moved outside this task, inspect GitHub before updating")
	}
	return pr, got, nil
}

// DescribePullRequest gives an open task PR another title and body. receipt is
// of the revision that was reviewed with them.
func (c *Client) DescribePullRequest(ctx context.Context, taskID string, receipt PullRequest, title, body string) (PullRequest, error) {
	if err := c.validatePublishInputs(taskID, receipt.Commit, title, body); err != nil {
		return PullRequest{}, err
	}
	pr, got, err := c.published(ctx, taskID, receipt)
	if err != nil {
		return PullRequest{}, err
	}
	return c.describe(ctx, pr, got, title, body)
}

func (c *Client) describe(ctx context.Context, pr PullRequest, got pull, title, body string) (PullRequest, error) {
	// A retry finds what it asked for and writes nothing. GitHub keeps no
	// space around a title.
	title = strings.TrimSpace(title)
	if got.Title == title && got.Body == body {
		return pr, nil
	}
	if pr.State != "open" {
		return PullRequest{}, errors.New("pull request is no longer open")
	}
	if err := c.patch(ctx, fmt.Sprintf("/pulls/%d", pr.Number), map[string]string{"title": title, "body": body}, new(pull)); err != nil {
		return PullRequest{}, fmt.Errorf("pull request title and body unconfirmed, publish again: %w", err)
	}
	return pr, nil
}

func blobTreeSpecs(after Files, match func(string, File) (bool, string)) []treeSpec {
	entries := make([]treeSpec, 0, len(after))
	for _, name := range slices.Sorted(maps.Keys(after)) {
		file := after[name]
		unchanged, id := match(name, file)
		entries = append(entries, treeSpec{
			path:       name,
			mode:       file.mode(),
			unchanged:  unchanged,
			existingID: id,
			file:       file,
		})
	}
	return entries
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
	entries := blobTreeSpecs(after, func(name string, f File) (bool, string) {
		old, had := before[name]
		return had && slices.Equal(old.Data, f.Data), hex.EncodeToString(objectID("blob", f.Data))
	})
	return c.publishTree(ctx, sha, p, treeID(after), entries, title, body)
}

type treeSpec struct {
	path       string
	mode       string
	unchanged  bool
	deleted    bool
	existingID string
	file       File
}

func (c *Client) validateUpdateInputs(taskID, baseSHA, expectedHead, message string) error {
	if !taskName.MatchString(taskID) || !commitID.MatchString(baseSHA) || !commitID.MatchString(expectedHead) || c.base == "substrate/"+taskID {
		return errors.New("invalid task, base branch, commit or PR head")
	}
	if strings.TrimSpace(message) == "" || len(message) > 256 || strings.ContainsAny(message, "\r\n\x00") || !utf8.ValidString(message) {
		return errors.New("invalid commit message")
	}
	return nil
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
	if prior, err := c.findPull(ctx, p, title, body); err != nil || prior.Number != 0 {
		return prior, err
	}
	if err := c.checkTestedBase(ctx, sha); err != nil {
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
	if err := c.checkTestedBase(ctx, sha); err != nil {
		return PullRequest{}, err
	}

	input := map[string]string{"head": p.branch, "base": c.base, "title": title, "body": body}
	var created pull
	if err := c.request(ctx, "/pulls", input, &created); err != nil {
		// A failed response can follow a successful POST. Only read back
		// the task's branch here. Never retry a write on an ambiguous result.
		if prior, lookupErr := c.findPull(ctx, p, title, body); lookupErr == nil && prior.Number != 0 {
			return prior, nil
		}
		return PullRequest{}, fmt.Errorf("GitHub PR unconfirmed, reconcile this task before retrying: %w", err)
	}
	if created.Head.SHA != head || created.Base.Ref != c.base {
		return PullRequest{}, errors.New("a GitHub branch moved during PR creation, inspect the task branch")
	}
	if created.Base.SHA != sha {
		if err := c.requireAncestor(ctx, sha, created.Base.SHA); err != nil {
			return PullRequest{}, fmt.Errorf("inspect pull request %d, it is open: %w", created.Number, err)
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

func (c *Client) lookupTaskPull(ctx context.Context, branchName string) (pull, error) {
	owner, _, _ := strings.Cut(c.repository, "/")
	var results []pull
	if err := c.request(ctx, "/pulls?state=all&per_page=2&head="+url.QueryEscape(owner+":"+branchName), nil, &results); err != nil {
		return pull{}, err
	}
	if results == nil || len(results) > 1 {
		return pull{}, errors.New("ambiguous GitHub PR history for this task")
	}
	if len(results) == 0 {
		return pull{}, nil
	}
	return results[0], nil
}

// findPull answers with the task's pull request, or none where there is none.
// One that a try before this one opened gets the words of this one.
func (c *Client) findPull(ctx context.Context, p publication, title, body string) (PullRequest, error) {
	got, err := c.lookupTaskPull(ctx, p.branch)
	if err != nil || got.Number == 0 {
		return PullRequest{}, err
	}
	if err := c.verifyHead(ctx, p, got.Head.SHA); err != nil {
		return PullRequest{}, err
	}
	pr, err := c.result(p, got)
	if err != nil || pr.State != "open" {
		return pr, err
	}
	return c.describe(ctx, pr, got, title, body)
}

func (c *Client) updateBranchTree(ctx context.Context, taskID, baseSHA, expectedHead, directory, baseTree, rootAfter, subtreeSHA string, specs []treeSpec, message string, update *BaseUpdate) (PullRequest, error) {
	branchName := "substrate/" + taskID
	pr, err := c.lookupTaskPull(ctx, branchName)
	if err != nil {
		return PullRequest{}, err
	}
	if pr.Number == 0 || pr.State != "open" || pr.Head.Ref != branchName || pr.Base.Ref != c.base ||
		!strings.EqualFold(pr.Head.Repo.FullName, c.repository) || !strings.EqualFold(pr.Base.Repo.FullName, c.repository) {
		return PullRequest{}, errors.New("no open matching pull request to update")
	}
	want := publication{tree: rootAfter, parent: expectedHead}
	parents := []string{expectedHead}
	if update != nil {
		if update.Number != pr.Number || update.Head != expectedHead {
			return PullRequest{}, errors.New("pull request differs from the reviewed base update")
		}
		want.mergeParent = baseSHA
		parents = append(parents, baseSHA)
	}
	head, err := c.branch(ctx, branchName)
	if err != nil {
		return PullRequest{}, err
	}
	if head != expectedHead {
		got, err := c.getCommit(ctx, head)
		if err == nil && want.matches(got) {
			if pr.Head.SHA == head {
				return c.result(publication{branch: branchName}, pr)
			}
			return PullRequest{
				URL:   fmt.Sprintf("https://github.com/%s/pull/%d", c.repository, pr.Number),
				State: pr.State, Branch: branchName, Commit: head, Number: pr.Number,
			}, nil
		}
		return PullRequest{}, errors.New("existing PR branch moved outside this task, inspect GitHub before updating")
	}
	// Reading back an already accepted update is safe whatever the base is.
	// A new write must be against a commit that the base branch still has.
	if err := c.checkTestedBase(ctx, baseSHA); err != nil {
		return PullRequest{}, err
	}
	if update != nil {
		// Only advance a known task branch and a fast-forwarded base. The
		// reviewed tree is built from the new base, never the old PR tree.
		if pr.Head.SHA != expectedHead || c.requireAncestor(ctx, update.PreviousBase, expectedHead) != nil || c.requireAncestor(ctx, update.PreviousBase, baseSHA) != nil {
			return PullRequest{}, errors.New("pull request or base history changed since the reviewed checkout")
		}
	} else if expectedHead != baseSHA {
		if err := c.requireAncestor(ctx, baseSHA, expectedHead); err != nil {
			return PullRequest{}, errors.New("existing PR branch has unexpected ancestry")
		}
	}
	expectedCommit, err := c.getCommit(ctx, expectedHead)
	if err != nil {
		return PullRequest{}, err
	}
	if update == nil && expectedCommit.Tree.SHA == rootAfter {
		return PullRequest{}, errors.New("no new changes relative to the current pull request commit")
	}
	treeSHA, err := c.buildGitHubTree(ctx, directory, baseTree, subtreeSHA, specs)
	if err != nil {
		return PullRequest{}, err
	}
	if treeSHA != rootAfter {
		return PullRequest{}, errors.New("GitHub created a tree that differs from the reviewed change")
	}
	var got commit
	input := map[string]any{"message": message, "tree": rootAfter, "parents": parents}
	if err := c.request(ctx, "/git/commits", input, &got); err != nil {
		return PullRequest{}, err
	}
	if !commitID.MatchString(got.SHA) || !want.matches(got) {
		return PullRequest{}, errors.New("GitHub created an unexpected commit")
	}
	if err := c.checkTestedBase(ctx, baseSHA); err != nil {
		return PullRequest{}, err
	}
	var updated reference
	writeErr := c.patch(ctx, "/git/refs/heads/"+branchName, map[string]any{"sha": got.SHA, "force": false}, &updated)
	liveHead, err := c.branch(ctx, branchName)
	if err != nil || liveHead != got.SHA {
		if writeErr != nil {
			return PullRequest{}, fmt.Errorf("GitHub task branch update unconfirmed: %w", writeErr)
		}
		return PullRequest{}, errors.New("GitHub branch did not advance to the new commit")
	}
	return PullRequest{
		URL:   fmt.Sprintf("https://github.com/%s/pull/%d", c.repository, pr.Number),
		State: "open", Branch: branchName, Commit: got.SHA, Number: pr.Number,
	}, nil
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
		Merged: got.Merged || got.MergedAt != "",
	}, nil
}

func (c *Client) buildGitHubTree(ctx context.Context, directory, baseTree, subtreeSHA string, specs []treeSpec) (string, error) {
	// Build the tree. For deleted paths when updating baseTree, pass sha: nil.
	entries := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		if spec.deleted {
			entries = append(entries, map[string]any{"path": spec.path, "mode": "100644", "type": "blob", "sha": nil})
			continue
		}
		entry := map[string]any{"path": spec.path, "type": "blob", "mode": spec.mode}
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
	req := map[string]any{"tree": entries}
	if directory == "" && baseTree != "" {
		req["base_tree"] = baseTree
	}
	var tree object
	if err := c.request(ctx, "/git/trees", req, &tree); err != nil {
		return "", err
	}
	if directory != "" {
		if tree.SHA != subtreeSHA {
			return "", errors.New("unexpected GitHub subtree")
		}
		entry := map[string]string{"path": directory, "mode": "040000", "type": "tree", "sha": tree.SHA}
		if err := c.request(ctx, "/git/trees", map[string]any{"base_tree": baseTree, "tree": []any{entry}}, &tree); err != nil {
			return "", err
		}
	}
	return tree.SHA, nil
}

func (c *Client) createBranch(ctx context.Context, p publication, subtreeSHA string, specs []treeSpec, title string) (string, error) {
	treeSHA, err := c.buildGitHubTree(ctx, p.directory, p.baseTree, subtreeSHA, specs)
	if err != nil {
		return "", err
	}
	if treeSHA != p.tree {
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
	if err := c.checkTestedBase(ctx, p.parent); err != nil {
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
