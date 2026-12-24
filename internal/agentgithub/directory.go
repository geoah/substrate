package agentgithub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ValidDirectory limits a grant to one existing directory, outside
// GitHub's workflow and repository settings.
func ValidDirectory(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return ValidPath(name) && !strings.EqualFold(first, ".github") && strings.Count(name, "/") < 8
}

// ValidEditablePath permits regular paths outside `.github`.
func ValidEditablePath(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return ValidPath(name) && !strings.EqualFold(first, ".github")
}

// NormalizeEditableScope maps "." to "" (repository root scope).
func NormalizeEditableScope(dir string) string {
	if dir == "." {
		return ""
	}
	return dir
}

// CheckoutPin binds a per-request credential to the checkout reviewed
// during discovery. A worker can be reconfigured at the same endpoint.
func CheckoutPin(repository, base, directory string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(repository+"\x00"+base+"\x00"+NormalizeEditableScope(directory))))
}

// ValidEditableScope accepts "" / "." (full repository) or a valid subdirectory.
func ValidEditableScope(dir string) bool {
	norm := NormalizeEditableScope(dir)
	return norm == "" || ValidDirectory(norm)
}

// validCheck reports whether a proposal says plainly what its check came to: a
// passed one names its output, a failed one does too, and one that no check
// has finished on names none.
func validCheck(verified bool, outputDigest string) bool {
	if outputDigest == "" {
		return !verified
	}
	raw, err := hex.DecodeString(outputDigest)
	return err == nil && len(raw) == sha256.Size
}

// PublishDirectory binds a proposal to the approval shown in chat. Both
// snapshots must cover exactly the granted subtree. Everything outside
// that subtree is retained, including symlinks and submodules.
func (c *Client) PublishDirectory(ctx context.Context, dir string, p Patch, review, title, body string) (PullRequest, error) {
	if !ValidDirectory(dir) || p.Repository != c.repository || p.Base != c.base || len(p.Original) == 0 || len(p.Files) == 0 {
		return PullRequest{}, errors.New("invalid GitHub proposal")
	}
	if !validCheck(p.Verified, p.OutputDigest) {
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

// PublishDirectoryDelta applies a reviewed Delta against dir (or "" / "." for
// full repository root) without requiring unchanged files in the broker payload.
func (c *Client) PublishDirectoryDelta(ctx context.Context, dir string, d Delta, review, title, body string) (PullRequest, error) {
	if d.BaseUpdate != nil {
		return PullRequest{}, errors.New("a base update requires an existing pull request")
	}
	if err := c.validatePublishInputs(d.Task, d.SHA, title, body); err != nil {
		return PullRequest{}, err
	}
	p, subtreeSHA, specs, err := c.deltaPublication(ctx, dir, d, review)
	if err != nil {
		return PullRequest{}, err
	}
	return c.publishTree(ctx, d.SHA, p, subtreeSHA, specs, title, body)
}

// UpdateDirectoryDelta appends one commit from a reviewed Delta to the open PR.
func (c *Client) UpdateDirectoryDelta(ctx context.Context, dir string, d Delta, expectedHead, review, message string) (PullRequest, error) {
	if err := c.validateUpdateInputs(d.Task, d.SHA, expectedHead, message); err != nil {
		return PullRequest{}, err
	}
	normDir, rootAfter, baseTree, subtreeSHA, specs, err := c.prepareDeltaPublication(ctx, dir, d, review)
	if err != nil {
		return PullRequest{}, err
	}
	return c.updateBranchTree(ctx, d.Task, d.SHA, expectedHead, normDir, baseTree, rootAfter, subtreeSHA, specs, message, d.BaseUpdate)
}

// VerifyPublishedDelta reconciles a lost response without issuing any
// writes. An unrelated descendant, even with a matching branch name, is
// insufficient evidence that GitHub accepted the reviewed revision.
func (c *Client) VerifyPublishedDelta(ctx context.Context, dir string, d Delta, parent, head string) error {
	if parent == "" {
		parent = d.SHA
	}
	if !commitID.MatchString(parent) || !commitID.MatchString(head) || !commitID.MatchString(d.SHA) {
		return errors.New("invalid publication receipt")
	}
	review, err := d.Review()
	if err != nil {
		return err
	}
	p, _, _, err := c.deltaPublication(ctx, dir, d, review)
	if err != nil {
		return err
	}
	p.parent = parent
	if d.BaseUpdate != nil {
		if d.BaseUpdate.Head != parent {
			return errors.New("wrong parent for base update")
		}
		p.mergeParent = d.SHA
	}
	return c.verifyHead(ctx, p, head)
}

func (c *Client) deltaPublication(ctx context.Context, dir string, d Delta, review string) (publication, string, []treeSpec, error) {
	normDir, rootAfter, baseTree, subtreeSHA, specs, err := c.prepareDeltaPublication(ctx, dir, d, review)
	if err != nil {
		return publication{}, "", nil, err
	}
	return publication{branch: "substrate/" + d.Task, parent: d.SHA, tree: rootAfter, directory: normDir, baseTree: baseTree}, subtreeSHA, specs, nil
}

func (c *Client) prepareDeltaPublication(ctx context.Context, dir string, d Delta, review string) (normDir, rootAfter, baseTree, subtreeSHA string, specs []treeSpec, err error) {
	normDir = NormalizeEditableScope(dir)
	if !ValidEditableScope(normDir) || d.Repository != c.repository || d.Base != c.base || !commitID.MatchString(d.OriginalTreeSHA) ||
		(len(d.Changed) == 0 && len(d.Deleted) == 0) {
		return "", "", "", "", nil, errors.New("invalid GitHub proposal")
	}
	if !validCheck(d.Verified, d.OutputDigest) {
		return "", "", "", "", nil, errors.New("invalid check digest")
	}
	if expected, err := d.Review(); err != nil || review != expected {
		return "", "", "", "", nil, errors.New("GitHub proposal differs from the approved patch")
	}
	if normDir == "" {
		return c.prepareRootDelta(ctx, d)
	}
	return c.prepareScopedDelta(ctx, normDir, d)
}

func (c *Client) prepareScopedDelta(ctx context.Context, dir string, d Delta) (normDir, rootAfter, baseTree, subtreeSHA string, specs []treeSpec, err error) {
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
		return "", "", "", "", nil, err
	}
	changed, err := strip(d.Changed)
	if err != nil {
		return "", "", "", "", nil, err
	}
	deleted := make([]string, 0, len(d.Deleted))
	for _, name := range d.Deleted {
		local, ok := strings.CutPrefix(name, dir+"/")
		if !ok || !ValidPath(name) {
			return "", "", "", "", nil, errors.New("path outside GitHub grant")
		}
		deleted = append(deleted, local)
	}
	parent, err := c.getCommit(ctx, d.SHA)
	if err != nil {
		return "", "", "", "", nil, err
	}
	dirTree, err := c.directoryTreeSHA(ctx, parent.Tree.SHA, dir)
	if err != nil {
		return "", "", "", "", nil, err
	}
	if dirTree != d.OriginalTreeSHA {
		return "", "", "", "", nil, errors.New("GitHub checkout does not match the pinned directory")
	}
	baseLeaves, baseSizes, err := c.recursiveTreeLeaves(ctx, d.OriginalTreeSHA, dir+"/")
	if err != nil {
		return "", "", "", "", nil, err
	}
	for local, orig := range origChanged {
		baseLeaf, ok := baseLeaves[local]
		if !ok || baseLeaf.mode != orig.mode() || !bytes.Equal(baseLeaf.blobSHA, objectID("blob", orig.Data)) {
			return "", "", "", "", nil, errors.New("GitHub checkout does not match the reviewed preimage")
		}
	}
	afterLeaves := maps.Clone(baseLeaves)
	afterSizes := maps.Clone(baseSizes)
	for _, local := range deleted {
		if _, ok := afterLeaves[local]; !ok {
			return "", "", "", "", nil, errors.New("deleted file missing in GitHub checkout")
		}
		delete(afterLeaves, local)
		delete(afterSizes, local)
	}
	for local, file := range changed {
		if _, had := origChanged[local]; !had {
			if _, exists := baseLeaves[local]; exists {
				return "", "", "", "", nil, errors.New("changed file missing preimage")
			}
		}
		afterLeaves[local] = treeLeaf{mode: file.mode(), blobSHA: objectID("blob", file.Data)}
		afterSizes[local] = len(file.Data)
	}
	if len(afterLeaves) == 0 || len(afterLeaves) > MaxFiles {
		return "", "", "", "", nil, errors.New("invalid or empty workspace tree")
	}
	totalBytes := 0
	for local, size := range afterSizes {
		totalBytes += size
		if size > MaxFileBytes || totalBytes > MaxTotalBytes {
			return "", "", "", "", nil, errors.New("workspace exceeds the file or total byte limit")
		}
		for ancestor := path.Dir(local); ancestor != "."; ancestor = path.Dir(ancestor) {
			if _, conflict := afterLeaves[ancestor]; conflict {
				return "", "", "", "", nil, errors.New("file and directory paths overlap")
			}
		}
	}
	afterSubtree := treeIDLeaves(afterLeaves)
	if afterSubtree == d.OriginalTreeSHA {
		return "", "", "", "", nil, errors.New("the reviewed change is empty")
	}
	specs = make([]treeSpec, 0, len(afterLeaves))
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
	rootAfter, err = c.replaceDirectory(ctx, parent.Tree.SHA, dir, d.OriginalTreeSHA, afterSubtree)
	if err != nil {
		return "", "", "", "", nil, err
	}
	return dir, rootAfter, parent.Tree.SHA, afterSubtree, specs, nil
}

func validateEditableFiles(files Files) error {
	if err := Validate(files); err != nil {
		return err
	}
	for name := range files {
		if !ValidEditablePath(name) {
			return errors.New("path outside GitHub grant")
		}
	}
	return nil
}

func (c *Client) prepareRootDelta(ctx context.Context, d Delta) (normDir, rootAfter, baseTree, subtreeSHA string, specs []treeSpec, err error) {
	if err := validateEditableFiles(d.OriginalChanged); err != nil {
		return "", "", "", "", nil, err
	}
	if err := validateEditableFiles(d.Changed); err != nil {
		return "", "", "", "", nil, err
	}
	if len(d.Deleted) > MaxFiles {
		return "", "", "", "", nil, errors.New("too many deleted files")
	}
	deletedSet := make(map[string]bool, len(d.Deleted))
	for _, name := range d.Deleted {
		if !ValidEditablePath(name) || deletedSet[name] {
			return "", "", "", "", nil, errors.New("invalid deleted path in GitHub grant")
		}
		deletedSet[name] = true
		if _, has := d.Changed[name]; has {
			return "", "", "", "", nil, errors.New("deleted file also present in changed files")
		}
		if _, had := d.OriginalChanged[name]; !had {
			return "", "", "", "", nil, errors.New("deleted file missing preimage")
		}
	}
	parent, err := c.getCommit(ctx, d.SHA)
	if err != nil {
		return "", "", "", "", nil, err
	}
	if parent.Tree.SHA != d.OriginalTreeSHA {
		return "", "", "", "", nil, errors.New("GitHub checkout does not match the pinned directory")
	}

	treeCache := map[string]map[string]rawTreeEntry{}
	readDir := func(treeSHA string) (map[string]rawTreeEntry, error) {
		if cached, ok := treeCache[treeSHA]; ok {
			return cached, nil
		}
		entries, err := c.readDirEntries(ctx, treeSHA)
		if err != nil {
			return nil, err
		}
		treeCache[treeSHA] = entries
		return entries, nil
	}

	// Verify every preimage and ensure added paths do not overwrite existing blobs or dirs.
	for name, orig := range d.OriginalChanged {
		leaf, found, err := lookupTreeEntry(parent.Tree.SHA, name, readDir)
		if err != nil {
			return "", "", "", "", nil, err
		}
		if !found || leaf.mode != orig.mode() || !bytes.Equal(leaf.sha, objectID("blob", orig.Data)) {
			return "", "", "", "", nil, errors.New("GitHub checkout does not match the reviewed preimage")
		}
	}
	for name := range d.Changed {
		if _, had := d.OriginalChanged[name]; had {
			continue
		}
		_, found, err := lookupTreeEntry(parent.Tree.SHA, name, readDir)
		if err != nil {
			return "", "", "", "", nil, err
		}
		if found {
			return "", "", "", "", nil, errors.New("changed file missing preimage")
		}
	}

	afterHash, err := applySparseDelta(parent.Tree.SHA, d.Changed, d.Deleted, readDir)
	if err != nil {
		return "", "", "", "", nil, err
	}
	if len(afterHash) == 0 {
		return "", "", "", "", nil, errors.New("invalid or empty workspace tree")
	}
	rootAfter = hex.EncodeToString(afterHash)
	if rootAfter == parent.Tree.SHA {
		return "", "", "", "", nil, errors.New("the reviewed change is empty")
	}

	for _, name := range slices.Sorted(maps.Keys(d.Changed)) {
		file := d.Changed[name]
		orig, had := d.OriginalChanged[name]
		blobSHA := objectID("blob", file.Data)
		specs = append(specs, treeSpec{
			path:       name,
			mode:       file.mode(),
			unchanged:  had && bytes.Equal(objectID("blob", orig.Data), blobSHA),
			existingID: hex.EncodeToString(blobSHA),
			file:       file,
		})
	}
	for _, name := range slices.Sorted(slices.Values(d.Deleted)) {
		specs = append(specs, treeSpec{path: name, deleted: true})
	}
	return "", rootAfter, parent.Tree.SHA, "", specs, nil
}

func (c *Client) readDirEntries(ctx context.Context, treeSHA string) (map[string]rawTreeEntry, error) {
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []entry
	}
	if err := c.request(ctx, "/git/trees/"+treeSHA, nil, &tree); err != nil {
		return nil, err
	}
	bad := errors.New("GitHub checkout does not match the pinned directory")
	if tree.Truncated || tree.SHA != treeSHA {
		return nil, bad
	}
	entries := make(map[string]rawTreeEntry, len(tree.Tree))
	for _, e := range tree.Tree {
		id, err := hex.DecodeString(e.SHA)
		if err != nil || !commitID.MatchString(e.SHA) || strings.ContainsAny(e.Path, "/\x00") || len(id) != 20 {
			return nil, bad
		}
		mode := strings.TrimPrefix(e.Mode, "0")
		switch {
		case e.Type == "tree" && mode == "40000":
		case e.Type == "blob" && (mode == "100644" || mode == "100755" || mode == "120000"):
		case e.Type == "commit" && mode == "160000":
		default:
			return nil, errors.New("workspaces accept regular files only")
		}
		if _, dup := entries[e.Path]; dup {
			return nil, bad
		}
		entries[e.Path] = rawTreeEntry{name: e.Path, mode: mode, sha: id}
	}
	if hex.EncodeToString(treeHashEntries(entries)) != treeSHA {
		return nil, bad
	}
	return entries, nil
}

func lookupTreeEntry(rootSHA, relPath string, readDir func(string) (map[string]rawTreeEntry, error)) (rawTreeEntry, bool, error) {
	cur := rootSHA
	rest := relPath
	for {
		seg, tail, nested := strings.Cut(rest, "/")
		entries, err := readDir(cur)
		if err != nil {
			return rawTreeEntry{}, false, err
		}
		item, ok := entries[seg]
		if !ok {
			return rawTreeEntry{}, false, nil
		}
		if !nested {
			if item.mode == "40000" {
				return rawTreeEntry{}, false, errors.New("file and directory paths overlap")
			}
			return item, true, nil
		}
		if item.mode != "40000" {
			return rawTreeEntry{}, false, errors.New("file and directory paths overlap")
		}
		cur = hex.EncodeToString(item.sha)
		rest = tail
	}
}

type sparseChange struct {
	file    File
	deleted bool
}

func applySparseDelta(rootSHA string, changed Files, deleted []string, readDir func(string) (map[string]rawTreeEntry, error)) ([]byte, error) {
	ops := map[string]sparseChange{}
	for name, file := range changed {
		ops[name] = sparseChange{file: file}
	}
	for _, name := range deleted {
		ops[name] = sparseChange{deleted: true}
	}
	return updateSparseTreeNode(rootSHA, ops, readDir)
}

func updateSparseTreeNode(baseSHA string, ops map[string]sparseChange, readDir func(string) (map[string]rawTreeEntry, error)) ([]byte, error) {
	var entries map[string]rawTreeEntry
	if baseSHA != "" {
		base, err := readDir(baseSHA)
		if err != nil {
			return nil, err
		}
		entries = maps.Clone(base)
	} else {
		entries = make(map[string]rawTreeEntry)
	}
	subOps := make(map[string]map[string]sparseChange)
	for name, op := range ops {
		seg, tail, nested := strings.Cut(name, "/")
		if !nested {
			if existing, ok := entries[seg]; ok {
				if existing.mode == "40000" {
					return nil, errors.New("file and directory paths overlap")
				}
				if existing.mode == "120000" || existing.mode == "160000" {
					return nil, errors.New("workspaces accept regular files only")
				}
			}
			if op.deleted {
				delete(entries, seg)
			} else {
				entries[seg] = rawTreeEntry{name: seg, mode: op.file.mode(), sha: objectID("blob", op.file.Data)}
			}
			continue
		}
		if existing, ok := entries[seg]; ok && existing.mode != "40000" {
			return nil, errors.New("file and directory paths overlap")
		}
		if subOps[seg] == nil {
			subOps[seg] = make(map[string]sparseChange)
		}
		subOps[seg][tail] = op
	}
	for _, dir := range slices.Sorted(maps.Keys(subOps)) {
		var childBase string
		if existing, ok := entries[dir]; ok {
			childBase = hex.EncodeToString(existing.sha)
		}
		childSHA, err := updateSparseTreeNode(childBase, subOps[dir], readDir)
		if err != nil {
			return nil, err
		}
		if len(childSHA) == 0 {
			delete(entries, dir)
		} else {
			entries[dir] = rawTreeEntry{name: dir, mode: "40000", sha: childSHA}
		}
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return treeHashEntries(entries), nil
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

type checkRunOutput struct {
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type checkRun struct {
	ID          int64           `json:"id,omitempty"`
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	Conclusion  string          `json:"conclusion"`
	HTMLURL     string          `json:"html_url,omitempty"`
	CompletedAt string          `json:"completedAt,omitempty"`
	Output      *checkRunOutput `json:"output,omitempty"`
	SHA         string          `json:"head_sha,omitempty"`
	// Log is the part of a failed job's log that says why, and LogError why
	// that could not be read.
	Log      string `json:"log,omitempty"`
	LogError string `json:"logError,omitempty"`

	job bool // GitHub Actions ran it, so its id is the job's
}

// Detail is what a CI read answers with beside the state of the checks.
type Detail struct {
	Reviews  bool // the pull request's newest reviews and comments
	Logs     bool // what failed jobs of GitHub Actions say in their logs
	LastLogs bool // the same, once the pull request is merged or closed
}

// What a pull request's reviews and comments say of their authors: how GitHub
// relates each to the repository (author_association), and whether it is an app.
type prReview struct {
	ID          int64  `json:"id,omitempty"`
	Author      string `json:"author,omitempty"`
	Association string `json:"association,omitempty"`
	Bot         bool   `json:"bot,omitempty"`
	State       string `json:"state"`
	Body        string `json:"body,omitempty"`
	SubmittedAt string `json:"submittedAt,omitempty"`
}

type prComment struct {
	ID          int64  `json:"id,omitempty"`
	Author      string `json:"author,omitempty"`
	Association string `json:"association,omitempty"`
	Bot         bool   `json:"bot,omitempty"`
	Path        string `json:"path,omitempty"`
	Line        int    `json:"line,omitempty"`
	Body        string `json:"body"`
	CreatedAt   string `json:"createdAt,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

type commitStatusEntry struct {
	Context     string `json:"context"`
	State       string `json:"state"`
	Description string `json:"description,omitempty"`
}

func clampUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

// Checks reads the PR state and check runs for the task branch.
func (c *Client) Checks(ctx context.Context, task, base string) (any, error) {
	return c.ChecksDetailed(ctx, task, base, Detail{})
}

// maxPages bounds how much of one list a CI read pages through, and the
// newest* how many reviews and comments it answers with.
const (
	maxPages       = 10
	newestReviews  = 30
	newestLines    = 50
	newestComments = 30
)

// ChecksDetailed reads a task's pull request with the check runs and commit
// statuses of its head, and what detail asks for. An open pull request that
// conflicts with its base says so. A merged or closed one whose checks could
// not be read says why in checksError.
func (c *Client) ChecksDetailed(ctx context.Context, task, base string, detail Detail) (any, error) {
	if !taskName.MatchString(task) || !commitID.MatchString(base) {
		return nil, errors.New("invalid task or base")
	}
	branch := "substrate/" + task
	head, err := c.branch(ctx, branch)
	// GitHub deletes the branch on merge. The pull request is still the
	// truth, so a merged or closed one is read without it.
	gone := errors.Is(err, errMissing)
	if err != nil && !gone {
		return nil, err
	}
	if !gone {
		got, err := c.getCommit(ctx, head)
		if err != nil {
			return nil, err
		}
		if len(got.Parents) == 0 {
			return nil, errors.New("unexpected task branch history")
		}
		if len(got.Parents) != 1 || got.Parents[0].SHA != base {
			if err := c.requireAncestor(ctx, base, head); err != nil {
				return nil, errors.New("unexpected task branch history")
			}
		}
	}
	listed, err := c.lookupTaskPull(ctx, branch)
	switch {
	case err != nil:
		return nil, err
	case gone && (listed.Number == 0 || listed.State != "closed"):
		return nil, errMissing
	case gone:
		head = listed.Head.SHA
	case listed.Number == 0 || listed.Head.SHA != head:
		return nil, errors.New("no matching published pull request")
	}
	// The list has no mergeability and no comment counts. Its base commit is
	// the one the branch was last pushed on, so it never tells that the base
	// branch moved on.
	var whole pull
	if err := c.request(ctx, "/pulls/"+strconv.Itoa(listed.Number), nil, &whole); err != nil {
		return nil, err
	}
	pr, err := c.result(publication{branch: branch}, whole)
	if err != nil {
		return nil, err
	}
	if pr.Number != listed.Number || pr.Commit != head {
		return nil, errors.New("pull request changed during CI read, check again")
	}

	out := map[string]any{"pullRequest": pr, "checks": []checkRun{}, "total": 0, "partial": false}
	if gone {
		out["branchDeleted"] = true
	}
	if pr.State == "open" {
		if err := c.readChecks(ctx, head, detail.Logs, out); err != nil {
			return nil, err
		}
	} else if err := c.readLastChecks(ctx, head, detail, out); err != nil {
		// The end of the pull request is told whatever became of its checks.
		if ctx.Err() != nil {
			return nil, err
		}
		out["checksError"] = err.Error()
	}
	// GitHub works out in the background whether an open pull request still
	// merges, and answers null until it has.
	if pr.State == "open" && whole.Mergeable != nil {
		out["conflict"] = !*whole.Mergeable
		if !*whole.Mergeable {
			out["actionRequired"] = "Refresh the draft onto the current base, resolve the conflict, run its checks and publish the update."
		}
	}
	if detail.Reviews {
		if err := c.readTalk(ctx, whole, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// readChecks adds the check runs and commit statuses of head to out, all of
// them or none.
func (c *Client) readChecks(ctx context.Context, head string, logs bool, out map[string]any) error {
	checks, total, err := c.checkRuns(ctx, head)
	if err != nil {
		return err
	}
	statuses, partial, err := c.commitStatuses(ctx, head)
	if err != nil {
		return err
	}
	if logs {
		if unread := c.readLogs(ctx, checks); unread > 0 {
			out["logsUnread"] = unread
		}
	}
	out["checks"], out["total"], out["partial"] = checks, total, partial || len(checks) < total
	if statuses != nil {
		out["status"] = statuses
	}
	return nil
}

// readLastChecks is readChecks for a merged or closed pull request. It takes at
// most half of the time that is left, so the end can still be told.
func (c *Client) readLastChecks(ctx context.Context, head string, detail Detail, out map[string]any) error {
	if end, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(end)/2)
		defer cancel()
	}
	return c.readChecks(ctx, head, detail.Logs || detail.LastLogs, out)
}

func (c *Client) checkRuns(ctx context.Context, head string) (checks []checkRun, total int, err error) {
	const size = 100
	checks = []checkRun{}
	for page := 1; page <= maxPages; page++ {
		var got struct {
			Total int `json:"total_count"`
			Runs  []struct {
				ID          int64           `json:"id"`
				Name        string          `json:"name"`
				Status      string          `json:"status"`
				Conclusion  string          `json:"conclusion"`
				HTMLURL     string          `json:"html_url"`
				CompletedAt string          `json:"completed_at"`
				Output      *checkRunOutput `json:"output"`
				SHA         string          `json:"head_sha"`
				App         struct {
					Slug string `json:"slug"`
				} `json:"app"`
			} `json:"check_runs"`
		}
		if err := c.request(ctx, fmt.Sprintf("/commits/%s/check-runs?per_page=%d&page=%d", head, size, page), nil, &got); err != nil {
			return nil, 0, err
		}
		if got.Runs == nil || got.Total < len(checks)+len(got.Runs) {
			return nil, 0, errors.New("invalid check response")
		}
		for _, r := range got.Runs {
			if r.SHA != head || r.Name == "" || r.Status == "" {
				return nil, 0, errors.New("invalid check run")
			}
			if r.Output != nil {
				r.Output.Title = clampUTF8(r.Output.Title, 256)
				r.Output.Summary = clampUTF8(r.Output.Summary, 1024)
				if *r.Output == (checkRunOutput{}) {
					r.Output = nil
				}
			}
			checks = append(checks, checkRun{
				ID: r.ID, Name: r.Name, Status: r.Status, Conclusion: r.Conclusion,
				HTMLURL: r.HTMLURL, CompletedAt: r.CompletedAt, Output: r.Output, job: r.App.Slug == "github-actions",
			})
		}
		total = got.Total
		if len(got.Runs) < size || len(checks) == total {
			break
		}
	}
	return checks, total, nil
}

// commitStatuses reads what services report on a commit beside its check
// runs, nil when there are none. partial says that there are more.
func (c *Client) commitStatuses(ctx context.Context, head string) (status map[string]any, partial bool, err error) {
	const size = 100
	var state string
	var statuses []commitStatusEntry
	for page := 1; ; page++ {
		if page > maxPages {
			partial = true
			break
		}
		var got struct {
			State    string              `json:"state"`
			Statuses []commitStatusEntry `json:"statuses"`
		}
		err := c.request(ctx, fmt.Sprintf("/commits/%s/status?per_page=%d&page=%d", head, size, page), nil, &got)
		if errors.Is(err, errMissing) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("read the commit statuses: %w", err)
		}
		state = got.State
		for _, s := range got.Statuses {
			if s.Context != "" {
				statuses = append(statuses, commitStatusEntry{
					Context: clampUTF8(s.Context, 256), State: clampUTF8(s.State, 64), Description: clampUTF8(s.Description, 256),
				})
			}
		}
		if len(got.Statuses) < size {
			break
		}
	}
	if len(statuses) == 0 {
		return nil, false, nil
	}
	return map[string]any{"state": state, "statuses": statuses}, partial, nil
}

// readTalk adds the pull request's newest reviews and comments to out, each
// list oldest first, and how many there are.
func (c *Client) readTalk(ctx context.Context, pr pull, out map[string]any) error {
	type written struct {
		ID   int64 `json:"id"`
		User struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"user"`
		Association string `json:"author_association"`
		State       string `json:"state"`
		Path        string `json:"path"`
		Line        int    `json:"line"`
		Body        string `json:"body"`
		SubmittedAt string `json:"submitted_at"`
		CreatedAt   string `json:"created_at"`
		UpdatedAt   string `json:"updated_at"`
	}
	comment := func(w written) prComment {
		return prComment{
			ID: w.ID, Author: clampUTF8(w.User.Login, 128), Association: clampUTF8(w.Association, 64), Bot: w.User.Type == "Bot",
			Path: clampUTF8(w.Path, MaxPathBytes), Line: w.Line, Body: clampUTF8(w.Body, 1024),
			CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		}
	}

	// GitHub lists these oldest first and gives no count of them, so the first
	// page tells which is the last, and that one and the one before it hold
	// the newest.
	page := func(n int) (got []written, pages int, err error) {
		pages, err = c.requestPage(ctx, fmt.Sprintf("/pulls/%d/reviews?per_page=%d&page=%d", pr.Number, newestReviews, n), &got)
		return got, pages, err
	}
	first, pages, err := page(1)
	if err != nil {
		return err
	}
	newest, count := first, len(first)
	if pages > 1 {
		if newest, _, err = page(pages); err != nil {
			return err
		}
		count = (pages-1)*newestReviews + len(newest)
		before := first
		if pages > 2 {
			if before, _, err = page(pages - 1); err != nil {
				return err
			}
		}
		newest = slices.Concat(before, newest)
	}
	reviews := []prReview{}
	for _, r := range newest {
		// GitHub shows a review that is not submitted yet to its author, who
		// may be the account that reads here.
		if r.State == "PENDING" {
			count--
			continue
		}
		reviews = append(reviews, prReview{
			ID: r.ID, Author: clampUTF8(r.User.Login, 128), Association: clampUTF8(r.Association, 64), Bot: r.User.Type == "Bot",
			State: clampUTF8(r.State, 64), Body: clampUTF8(r.Body, 1024), SubmittedAt: r.SubmittedAt,
		})
	}
	out["reviewCount"], out["reviews"] = count, reviews[max(len(reviews)-newestReviews, 0):]

	lines := []prComment{}
	if pr.ReviewComments > 0 {
		var got []written
		if err := c.request(ctx, fmt.Sprintf("/pulls/%d/comments?sort=created&direction=desc&per_page=%d", pr.Number, newestLines), nil, &got); err != nil {
			return err
		}
		for _, w := range slices.Backward(got) {
			lines = append(lines, comment(w))
		}
	}
	out["reviewComments"] = lines

	// GitHub lists these oldest first and sorts them no other way, so the
	// newest are on the last page and the one before it.
	comments := []prComment{}
	for page := (pr.Comments + newestComments - 1) / newestComments; page > 0 && len(comments) < newestComments; page-- {
		var got []written
		if err := c.request(ctx, fmt.Sprintf("/issues/%d/comments?per_page=%d&page=%d", pr.Number, newestComments, page), nil, &got); err != nil {
			return err
		}
		older := make([]prComment, 0, len(got)+len(comments))
		for _, w := range got {
			older = append(older, comment(w))
		}
		comments = append(older, comments...)
	}
	out["comments"] = comments[max(len(comments)-newestComments, 0):]
	out["commentCount"] = pr.Comments + pr.ReviewComments
	return nil
}
