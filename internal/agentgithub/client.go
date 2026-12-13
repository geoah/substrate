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

func ValidateProject(repository, base string) error {
	_, repo, _ := strings.Cut(repository, "/")
	if !repoName.MatchString(repository) || repo == "." || repo == ".." ||
		!baseName.MatchString(base) || !ValidPath(base) || strings.Contains(base, "..") {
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
// in errors returned to the model.
func (c *Client) request(ctx context.Context, route string, in, out any) error {
	method, status := http.MethodGet, http.StatusOK
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return errors.New("cannot encode GitHub request")
		}
		method, status, body = http.MethodPost, http.StatusCreated, bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com/repos/"+c.repository+route, body)
	if err != nil {
		return errors.New("invalid GitHub request")
	}
	var token string
	if c.credential != nil {
		token, err = c.credential(ctx)
	} else {
		token, err = c.token()
	}
	if err != nil {
		return err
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
			return ctx.Err()
		}
		return errors.New("GitHub request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return errMissing
	}
	if res.StatusCode != status {
		return fmt.Errorf("GitHub %s returned HTTP %d", method, res.StatusCode)
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return errors.New("invalid or oversized GitHub response")
	}
	return nil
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
		return errors.New("GitHub base branch moved, refresh and review the workspace")
	}
	return nil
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

// Fetch reads one whole pinned commit. Reject a partial tree, symlink or
// submodule before downloading any file. No git hooks or filters run.
func (c *Client) Fetch(ctx context.Context, sha string) (Files, error) {
	if !commitID.MatchString(sha) {
		return nil, errors.New("expected a full Git commit SHA")
	}
	if err := c.checkBase(ctx, sha); err != nil {
		return nil, err
	}
	parent, err := c.getCommit(ctx, sha)
	if err != nil {
		return nil, err
	}
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []entry
	}
	if err := c.request(ctx, "/git/trees/"+parent.Tree.SHA+"?recursive=1", nil, &tree); err != nil {
		return nil, err
	}
	if tree.Truncated || tree.Tree == nil || tree.SHA != parent.Tree.SHA {
		return nil, errors.New("incomplete GitHub source tree")
	}
	files := Files{}
	var blobs []entry
	total := 0
	for _, item := range tree.Tree {
		if !ValidPath(item.Path) || !commitID.MatchString(item.SHA) {
			return nil, errors.New("invalid GitHub tree entry")
		}
		if item.Type == "tree" && item.Mode == "040000" {
			continue
		}
		if item.Type != "blob" || (item.Mode != "100644" && item.Mode != "100755") {
			return nil, errors.New("workspaces accept regular files only")
		}
		if _, exists := files[item.Path]; exists || item.Size == nil || *item.Size < 0 || *item.Size > MaxFileBytes ||
			len(files) >= MaxFiles || total+*item.Size > MaxTotalBytes {
			return nil, errors.New("duplicate or oversized GitHub tree entry")
		}
		total += *item.Size
		files[item.Path] = File{Executable: item.Mode == "100755"}
		blobs = append(blobs, item)
	}
	if err := Validate(files); err != nil {
		return nil, err
	}
	// A bounded batch limits concurrent downloads, memory and work after a
	// failed read. The outer MCP call supplies the deadline for the whole job.
	for batch := range slices.Chunk(blobs, 4) {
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
	if treeID(files) != parent.Tree.SHA {
		return nil, errors.New("downloaded files do not match the pinned Git tree")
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
