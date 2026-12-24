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
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/geoah/substrate/internal/egress"
)

var (
	repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)
	baseName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]{0,239}$`)
	commitID = regexp.MustCompile(`^[a-f0-9]{40}$`)
	taskName = regexp.MustCompile(`^[a-f0-9]{32}$`)

	errMissing = errors.New("GitHub object is missing or inaccessible")
)

// Client has no guest-controlled endpoint or credential selector.
type Client struct {
	repository string
	base       string
	tokenFile  string
	credential func(context.Context) (string, error)
	http       *http.Client
	logs       logMemory
}

// New pins the operator's owner/repo and base branch. Supply an absolute
// path to a short-lived installation token rotated by the operator.
func New(repository, base, tokenFile string) (*Client, error) {
	if !filepath.IsAbs(tokenFile) {
		return nil, errors.New("expected an absolute GitHub token path")
	}
	if err := ValidateProject(repository, base); err != nil {
		return nil, err
	}
	return &Client{repository: repository, base: base, tokenFile: tokenFile, http: egress.ConfinedClient()}, nil
}

// NewBroker asks the server to resolve the bound account on each request.
func NewBroker(repository, base string, credential func(context.Context) (string, error)) (*Client, error) {
	if err := ValidateProject(repository, base); err != nil {
		return nil, err
	}
	if credential == nil {
		return nil, errors.New("a credential source is required")
	}
	return &Client{repository: repository, base: base, credential: credential, http: egress.ConfinedClient()}, nil
}

// WithTransport overrides the underlying HTTP transport (for tests).
func (c *Client) WithTransport(rt http.RoundTripper) {
	if rt != nil {
		c.http.Transport = rt
	}
}

func ValidRepository(repository string) bool {
	_, repo, _ := strings.Cut(repository, "/")
	return repoName.MatchString(repository) && repo != "." && repo != ".."
}

func ValidateProject(repository, base string) error {
	if !ValidRepository(repository) || !baseName.MatchString(base) || !ValidPath(base) || strings.Contains(base, "..") {
		return errors.New("expected owner/repo and a valid base branch")
	}
	for part := range strings.SplitSeq(base, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return errors.New("invalid GitHub base branch")
		}
	}
	return nil
}

func (c *Client) token() (string, error) {
	unavailable := errors.New("GitHub installation token unavailable")
	f, err := os.Open(c.tokenFile)
	if err != nil {
		return "", unavailable
	}
	defer f.Close()
	const limit = 8 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	token := strings.TrimSpace(string(data))
	if err != nil || len(data) > limit || token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", unavailable
	}
	return token, nil
}

// Use only fixed REST paths and validated identifiers. Do not follow URLs
// from GitHub payloads or include response bodies, credentials or file paths
// in errors returned to the model. The address of a job's log is the one that
// is followed (jobLog).
func (c *Client) request(ctx context.Context, route string, in, out any) error {
	method, status := http.MethodGet, http.StatusOK
	if in != nil {
		method, status = http.MethodPost, http.StatusCreated
	}
	return c.requestMethod(ctx, method, status, route, in, out)
}

func (c *Client) patch(ctx context.Context, route string, in, out any) error {
	return c.requestMethod(ctx, http.MethodPatch, http.StatusOK, route, in, out)
}

func (c *Client) requestMethod(ctx context.Context, method string, status int, route string, in, out any) error {
	_, err := c.send(ctx, method, status, route, in, out)
	return err
}

// requestPage reads one page of a list and answers how many there are.
func (c *Client) requestPage(ctx context.Context, route string, out any) (pages int, err error) {
	header, err := c.send(ctx, http.MethodGet, http.StatusOK, route, nil, out)
	if err != nil {
		return 0, err
	}
	// GitHub names the last page on every page before it.
	if m := lastPageLink.FindStringSubmatch(header.Get("Link")); m != nil {
		pages, _ = strconv.Atoi(m[1])
	}
	return pages, nil
}

var lastPageLink = regexp.MustCompile(`[?&]page=([0-9]{1,9})[^>]*>; rel="last"`)

func (c *Client) send(ctx context.Context, method string, status int, route string, in, out any) (http.Header, error) {
	res, err := c.do(ctx, method, route, in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errMissing
	}
	if res.StatusCode != status {
		return nil, fmt.Errorf("GitHub %s returned HTTP %d", method, res.StatusCode)
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return nil, errors.New("invalid or oversized GitHub response")
	}
	return res.Header, nil
}

// do sends one request with the credential, and leaves the answer to its
// caller.
func (c *Client) do(ctx context.Context, method, route string, in any) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return nil, errors.New("cannot encode GitHub request")
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com/repos/"+c.repository+route, body)
	if err != nil {
		return nil, errors.New("invalid GitHub request")
	}
	var token string
	if c.credential != nil {
		token, err = c.credential(ctx)
	} else {
		token, err = c.token()
	}
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("GitHub request failed")
	}
	return res, nil
}

type object struct {
	SHA  string `json:"sha"`
	Type string `json:"type"`
}

type reference struct {
	Ref    string
	Object object
}

type commit struct {
	SHA     string
	Tree    object
	Parents []object
}

func (c *Client) branch(ctx context.Context, name string) (string, error) {
	var ref reference
	if err := c.request(ctx, "/git/ref/heads/"+name, nil, &ref); err != nil {
		return "", err
	}
	if ref.Ref != "refs/heads/"+name || ref.Object.Type != "commit" || !commitID.MatchString(ref.Object.SHA) {
		return "", errors.New("unexpected GitHub branch")
	}
	return ref.Object.SHA, nil
}

func (c *Client) checkBase(ctx context.Context, sha string) error {
	head, err := c.branch(ctx, c.base)
	if err != nil {
		return err
	}
	if head != sha {
		return errors.New("GitHub base branch moved, refresh the checkout")
	}
	return nil
}

// checkBaseCommit confirms that the base branch still has the commit that a
// change stands on. The branch may have moved on since. The pull request
// starts at that commit. GitHub runs its checks on the merge, or shows the
// conflict and runs none.
func (c *Client) checkBaseCommit(ctx context.Context, sha string) error {
	head, err := c.branch(ctx, c.base)
	if err != nil || head == sha {
		return err
	}
	return c.requireAncestor(ctx, sha, head)
}

func (c *Client) requireAncestor(ctx context.Context, ancestor, target string) error {
	var cmp struct {
		Status   string `json:"status"`
		BehindBy int    `json:"behind_by"`
	}
	// The first page lists the changed files with their patches, which can be
	// larger than an answer may be.
	if err := c.request(ctx, "/compare/"+ancestor+"..."+target+"?per_page=1&page=2", nil, &cmp); err != nil {
		return fmt.Errorf("cannot compare the GitHub base branch with the change's commit: %w", err)
	}
	if (cmp.Status != "ahead" && cmp.Status != "identical") || cmp.BehindBy != 0 {
		return errors.New("GitHub base branch was rewritten and no longer has the change's commit. Apply the patch in a new task, run the check and request fresh approval")
	}
	return nil
}

// Contains says whether a commit is in the history of head.
func (c *Client) Contains(ctx context.Context, head, sha string) bool {
	return commitID.MatchString(head) && commitID.MatchString(sha) && c.requireAncestor(ctx, sha, head) == nil
}

func (c *Client) getCommit(ctx context.Context, sha string) (commit, error) {
	var got commit
	if !commitID.MatchString(sha) {
		return got, errors.New("expected a full Git commit SHA")
	}
	if err := c.request(ctx, "/git/commits/"+sha, nil, &got); err != nil {
		return got, err
	}
	if got.SHA != sha || !commitID.MatchString(got.Tree.SHA) {
		return got, errors.New("unexpected GitHub commit")
	}
	return got, nil
}

type entry struct {
	Path, Mode, Type, SHA string
	Size                  *int
}

// SourceInfo describes the live branch's file listing. Only opening a
// workspace downloads blobs and verifies their contents.
type SourceInfo struct {
	SHA   string `json:"sha"`
	Files int    `json:"files"`
	Bytes int    `json:"bytes"`
}

type manifest struct {
	root  string
	blobs []entry
	bytes int
}

func (c *Client) Preflight(ctx context.Context, dir string) (SourceInfo, error) {
	if dir != "" && !ValidDirectory(dir) {
		return SourceInfo{}, errors.New("invalid source directory")
	}
	sha, err := c.branch(ctx, c.base)
	if err != nil {
		return SourceInfo{}, err
	}
	m, err := c.manifest(ctx, sha, dir)
	if err != nil {
		return SourceInfo{}, err
	}
	return SourceInfo{SHA: sha, Files: len(m.blobs), Bytes: m.bytes}, nil
}

// Walk only immediate ancestors before requesting a recursive listing.
// An unrelated large directory, symlink or submodule outside the grant
// must neither enter the snapshot nor disqualify it.
func (c *Client) manifest(ctx context.Context, sha, dir string) (manifest, error) {
	parent, err := c.getCommit(ctx, sha)
	if err != nil {
		return manifest{}, err
	}
	root, prefix := parent.Tree.SHA, ""
	if dir != "" {
		prefix = dir + "/"
		for name := range strings.SplitSeq(dir, "/") {
			child, err := c.childDirectory(ctx, root, name)
			if err != nil {
				return manifest{}, err
			}
			root = child.sha
		}
	}
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []entry
	}
	if err := c.request(ctx, "/git/trees/"+root+"?recursive=1", nil, &tree); err != nil {
		return manifest{}, err
	}
	if tree.Truncated || tree.Tree == nil || tree.SHA != root {
		return manifest{}, errors.New("incomplete GitHub source tree")
	}
	files := Files{}
	var blobs []entry
	total := 0
	for _, item := range tree.Tree {
		if !ValidPath(prefix+item.Path) || !commitID.MatchString(item.SHA) {
			return manifest{}, errors.New("invalid GitHub tree entry")
		}
		if item.Type == "tree" && item.Mode == "040000" {
			continue
		}
		if item.Type != "blob" || (item.Mode != "100644" && item.Mode != "100755") {
			return manifest{}, errors.New("workspaces accept regular files only")
		}
		if _, exists := files[item.Path]; exists || item.Size == nil || *item.Size < 0 || *item.Size > MaxFileBytes ||
			len(files) >= MaxFiles || total+*item.Size > MaxTotalBytes {
			return manifest{}, errors.New("duplicate or oversized GitHub tree entry")
		}
		total += *item.Size
		files[item.Path] = File{Executable: item.Mode == "100755"}
		blobs = append(blobs, item)
	}
	if err := Validate(files); err != nil {
		return manifest{}, err
	}
	if dir != "" && len(blobs) == 0 {
		return manifest{}, errors.New("no files in configured directory")
	}
	return manifest{root: root, blobs: blobs, bytes: total}, nil
}

// Fetch verifies the branch again even if a preflight just succeeded.
// Paths in the guest and in the review stay relative to the repository.
func (c *Client) Fetch(ctx context.Context, sha, dir string) (Files, error) {
	if !commitID.MatchString(sha) || dir != "" && !ValidDirectory(dir) {
		return nil, errors.New("expected a full Git commit SHA and valid source directory")
	}
	if err := c.checkBase(ctx, sha); err != nil {
		return nil, err
	}
	m, err := c.manifest(ctx, sha, dir)
	if err != nil {
		return nil, err
	}
	files := Files{}
	// A bounded batch limits concurrent downloads, memory and work after a
	// failed read. The outer MCP call supplies the deadline for the whole job.
	for batch := range slices.Chunk(m.blobs, 4) {
		var wg sync.WaitGroup
		result := make([]File, len(batch))
		errs := make([]error, len(batch))
		for i, item := range batch {
			wg.Go(func() {
				result[i], errs[i] = c.blob(ctx, item)
			})
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				return nil, err
			}
			files[batch[i].Path] = result[i]
		}
	}
	if treeID(files) != m.root {
		return nil, errors.New("downloaded files do not match the pinned Git tree")
	}
	if dir != "" {
		scoped := make(Files, len(files))
		for path, file := range files {
			scoped[dir+"/"+path] = file
		}
		return scoped, nil
	}
	return files, nil
}

func (c *Client) blob(ctx context.Context, item entry) (File, error) {
	var blob struct {
		SHA, Encoding, Content string
	}
	if err := c.request(ctx, "/git/blobs/"+item.SHA, nil, &blob); err != nil {
		return File{}, err
	}
	data, err := base64.StdEncoding.DecodeString(blob.Content)
	if err != nil || blob.SHA != item.SHA || blob.Encoding != "base64" || len(data) != *item.Size ||
		hex.EncodeToString(objectID("blob", data)) != item.SHA {
		return File{}, errors.New("GitHub blob does not match the pinned tree")
	}
	return File{Data: data, Executable: item.Mode == "100755"}, nil
}
