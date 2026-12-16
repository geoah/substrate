package agentgithub

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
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

// PublishDirectoryDelta applies a reviewed Delta against dir without requiring
// unchanged files in the broker payload.
func (c *Client) PublishDirectoryDelta(ctx context.Context, dir string, d Delta, review, title, body string) (PullRequest, error) {
	if !ValidDirectory(dir) || d.Repository != c.repository || d.Base != c.base || !d.Verified ||
		len(d.OutputDigest) != 64 || !commitID.MatchString(d.OriginalTreeSHA) ||
		(len(d.Changed) == 0 && len(d.Deleted) == 0) {
		return PullRequest{}, errors.New("invalid or unverified GitHub proposal")
	}
	if _, err := hex.DecodeString(d.OutputDigest); err != nil {
		return PullRequest{}, errors.New("invalid check digest")
	}
	if err := c.validatePublishInputs(d.Task, d.SHA, title, body); err != nil {
		return PullRequest{}, err
	}
	if expected, err := d.Review(); err != nil || review != expected {
		return PullRequest{}, errors.New("GitHub proposal differs from the approved patch")
	}
	strip := func(src Files) (Files, error) {
		out := make(Files, len(src))
		for name, file := range src {
			local, ok := strings.CutPrefix(name, dir+"/")
			if !ok || !ValidPath(name) {
				return nil, errors.New("path outside GitHub grant")
			}
			out[local] = file
		}
		return out, Validate(out)
	}
	origChanged, err := strip(d.OriginalChanged)
	if err != nil {
		return PullRequest{}, err
	}
	changed, err := strip(d.Changed)
	if err != nil {
		return PullRequest{}, err
	}
	deleted := make([]string, 0, len(d.Deleted))
	for _, name := range d.Deleted {
		local, ok := strings.CutPrefix(name, dir+"/")
		if !ok || !ValidPath(name) {
			return PullRequest{}, errors.New("path outside GitHub grant")
		}
		deleted = append(deleted, local)
	}
	parent, err := c.getCommit(ctx, d.SHA)
	if err != nil {
		return PullRequest{}, err
	}
	dirTree, err := c.directoryTreeSHA(ctx, parent.Tree.SHA, dir)
	if err != nil {
		return PullRequest{}, err
	}
	if dirTree != d.OriginalTreeSHA {
		return PullRequest{}, errors.New("GitHub checkout does not match the pinned directory")
	}
	baseLeaves, baseSizes, err := c.recursiveTreeLeaves(ctx, d.OriginalTreeSHA, dir+"/")
	if err != nil {
		return PullRequest{}, err
	}
	for local, orig := range origChanged {
		baseLeaf, ok := baseLeaves[local]
		if !ok || baseLeaf.mode != orig.mode() || !bytes.Equal(baseLeaf.blobSHA, objectID("blob", orig.Data)) {
			return PullRequest{}, errors.New("GitHub checkout does not match the reviewed preimage")
		}
	}
	afterLeaves := maps.Clone(baseLeaves)
	afterSizes := maps.Clone(baseSizes)
	for _, local := range deleted {
		if _, ok := afterLeaves[local]; !ok {
			return PullRequest{}, errors.New("deleted file missing in GitHub checkout")
		}
		delete(afterLeaves, local)
		delete(afterSizes, local)
	}
	for local, file := range changed {
		if _, had := origChanged[local]; !had {
			if _, exists := baseLeaves[local]; exists {
				return PullRequest{}, errors.New("changed file missing preimage")
			}
		}
		afterLeaves[local] = treeLeaf{mode: file.mode(), blobSHA: objectID("blob", file.Data)}
		afterSizes[local] = len(file.Data)
	}
	if len(afterLeaves) == 0 || len(afterLeaves) > MaxFiles {
		return PullRequest{}, errors.New("invalid or empty workspace tree")
	}
	totalBytes := 0
	for local, size := range afterSizes {
		totalBytes += size
		if size > MaxFileBytes || totalBytes > MaxTotalBytes {
			return PullRequest{}, errors.New("workspace exceeds the file or total byte limit")
		}
		for ancestor := path.Dir(local); ancestor != "."; ancestor = path.Dir(ancestor) {
			if _, conflict := afterLeaves[ancestor]; conflict {
				return PullRequest{}, errors.New("file and directory paths overlap")
			}
		}
	}
	afterSubtree := treeIDLeaves(afterLeaves)
	if afterSubtree == d.OriginalTreeSHA {
		return PullRequest{}, errors.New("the reviewed change is empty")
	}
	specs := make([]treeSpec, 0, len(afterLeaves))
	for _, local := range slices.Sorted(maps.Keys(afterLeaves)) {
		leaf := afterLeaves[local]
		file, edited := changed[local]
		if !edited {
			specs = append(specs, treeSpec{path: local, mode: leaf.mode, unchanged: true, existingID: hex.EncodeToString(leaf.blobSHA)})
			continue
		}
		orig, hadBase := baseLeaves[local]
		unchangedBytes := hadBase && bytes.Equal(orig.blobSHA, leaf.blobSHA)
		specs = append(specs, treeSpec{
			path:       local,
			mode:       leaf.mode,
			unchanged:  unchangedBytes,
			existingID: hex.EncodeToString(leaf.blobSHA),
			file:       file,
		})
	}
	rootAfter, err := c.replaceDirectory(ctx, parent.Tree.SHA, dir, d.OriginalTreeSHA, afterSubtree)
	if err != nil {
		return PullRequest{}, err
	}
	p := publication{
		branch: "substrate/" + d.Task, parent: d.SHA, tree: rootAfter,
		directory: dir, baseTree: parent.Tree.SHA,
	}
	return c.publishTree(ctx, d.SHA, p, afterSubtree, specs, title, body)
}

func (c *Client) directoryTreeSHA(ctx context.Context, root, dir string) (string, error) {
	cur := root
	for name := range strings.SplitSeq(dir, "/") {
		child, err := c.childDirectory(ctx, cur, name)
		if err != nil {
			return "", err
		}
		cur = child.sha
	}
	return cur, nil
}

func (c *Client) recursiveTreeLeaves(ctx context.Context, root, prefix string) (map[string]treeLeaf, map[string]int, error) {
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []entry
	}
	if err := c.request(ctx, "/git/trees/"+root+"?recursive=1", nil, &tree); err != nil {
		return nil, nil, err
	}
	if tree.Truncated || tree.Tree == nil || tree.SHA != root {
		return nil, nil, errors.New("incomplete GitHub source tree")
	}
	leaves := make(map[string]treeLeaf)
	sizes := make(map[string]int)
	total := 0
	for _, item := range tree.Tree {
		if !ValidPath(prefix+item.Path) || !commitID.MatchString(item.SHA) {
			return nil, nil, errors.New("invalid GitHub tree entry")
		}
		if item.Type == "tree" && item.Mode == "040000" {
			continue
		}
		if item.Type != "blob" || (item.Mode != "100644" && item.Mode != "100755") {
			return nil, nil, errors.New("workspaces accept regular files only")
		}
		blobID, err := hex.DecodeString(item.SHA)
		if err != nil {
			return nil, nil, errors.New("invalid GitHub tree entry")
		}
		if _, exists := leaves[item.Path]; exists || item.Size == nil || *item.Size < 0 || *item.Size > MaxFileBytes ||
			len(leaves) >= MaxFiles || total+*item.Size > MaxTotalBytes {
			return nil, nil, errors.New("duplicate or oversized GitHub tree entry")
		}
		total += *item.Size
		leaves[item.Path] = treeLeaf{mode: item.Mode, blobSHA: blobID}
		sizes[item.Path] = *item.Size
	}
	if len(leaves) == 0 || treeIDLeaves(leaves) != root {
		return nil, nil, errors.New("GitHub checkout does not match the pinned directory")
	}
	return leaves, sizes, nil
}

// A directory lookup and a publication must agree on the exact child
// reached from the pinned commit. Keep the original parent bytes so a
// replacement changes just that child's object id.
type directoryEntry struct {
	sha    string
	parent []byte
	offset int
}

func (c *Client) childDirectory(ctx context.Context, root, name string) (directoryEntry, error) {
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []entry
	}
	if err := c.request(ctx, "/git/trees/"+root, nil, &tree); err != nil {
		return directoryEntry{}, err
	}
	var old bytes.Buffer
	var child directoryEntry
	bad := errors.New("GitHub checkout does not match the pinned directory")
	if tree.Truncated || tree.SHA != root {
		return directoryEntry{}, bad
	}
	for _, e := range tree.Tree {
		id, err := hex.DecodeString(e.SHA)
		if err != nil || !commitID.MatchString(e.SHA) || strings.ContainsAny(e.Path, "/\x00") {
			return directoryEntry{}, bad
		}
		mode := strings.TrimPrefix(e.Mode, "0")
		fmt.Fprintf(&old, "%s %s\x00", mode, e.Path)
		if e.Path == name {
			if child.sha != "" || e.Type != "tree" || mode != "40000" {
				return directoryEntry{}, bad
			}
			child.sha, child.offset = e.SHA, old.Len()
		}
		old.Write(id)
	}
	if child.sha == "" || hex.EncodeToString(objectID("tree", old.Bytes())) != root {
		return directoryEntry{}, bad
	}
	child.parent = old.Bytes()
	return child, nil
}

func (c *Client) replaceDirectory(ctx context.Context, root, dir, before, after string) (string, error) {
	name, rest, nested := strings.Cut(dir, "/")
	child, err := c.childDirectory(ctx, root, name)
	if err != nil {
		return "", err
	}
	if nested {
		after, err = c.replaceDirectory(ctx, child.sha, rest, before, after)
		if err != nil {
			return "", err
		}
	} else if child.sha != before {
		return "", errors.New("GitHub checkout does not match the pinned directory")
	}
	id, _ := hex.DecodeString(after)
	copy(child.parent[child.offset:], id)
	return hex.EncodeToString(objectID("tree", child.parent)), nil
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
