package agentguest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

const (
	MaxSnapshotWireBytes    = 256 << 20
	MaxSnapshotUncompressed = 512 << 20
	MaxSnapshotEntries      = 50_000
	MaxSnapshotFileBytes    = 64 << 20
	MaxSnapshotControlFile  = 32 << 10
	SnapshotControlFile     = "request.json"
)

// ExtractSnapshot reads a gzip tar worktree snapshot into a new directory.
// The first member must be a regular request.json; all remaining paths are
// repository-relative source entries. The caller must provide an empty root.
func ExtractSnapshot(src io.Reader, directory string) (Request, error) {
	var req Request
	root, err := os.OpenRoot(directory)
	if err != nil {
		return req, err
	}
	defer root.Close()
	if err := root.Chmod(".", 0o755); err != nil {
		return req, fmt.Errorf("prepare snapshot root: %w", err)
	}
	wire := &snapshotLimitReader{r: src, remaining: MaxSnapshotWireBytes}
	gz, err := gzip.NewReader(wire)
	if err != nil {
		return req, fmt.Errorf("open snapshot gzip: %w", err)
	}
	defer gz.Close()
	plain := &snapshotLimitReader{r: gz, remaining: MaxSnapshotUncompressed}
	tr := tar.NewReader(plain)
	first, err := tr.Next()
	if err != nil || first.Name != SnapshotControlFile || first.Typeflag != tar.TypeReg || first.Size < 0 || first.Size > MaxSnapshotControlFile {
		return req, errors.New("snapshot must start with a bounded regular request.json")
	}
	raw, err := io.ReadAll(tr)
	if err != nil {
		return req, fmt.Errorf("read snapshot request: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return req, errors.New("snapshot request must be a JSON object")
	}
	for name := range fields {
		// Request.SHA currently lacks omitempty, so encoding/json emits its
		// empty value for a valid worktree request. Keep that one empty field
		// compatible while rejecting any pinned revision.
		if name != "check" && name != "command" && name != "directory" && name != "background" && name != "sha" {
			return req, errors.New("request contains fields outside the worktree protocol")
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return req, fmt.Errorf("decode snapshot request: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return req, errors.New("snapshot request has trailing data")
	}
	if req.Binding != (Binding{}) || req.SHA != "" || req.Initialize || req.DeltaOnly || len(req.Files) != 0 || len(req.Deleted) != 0 ||
		(req.Check == "") == (req.Command == "") || req.Directory == "" {
		return req, errors.New("request contains fields outside the worktree protocol")
	}

	entries := 1
	seen := map[string]byte{SnapshotControlFile: tar.TypeReg}
	archiveSeen := map[string]bool{SnapshotControlFile: true}
	total := int64(len(raw))
	var links []tar.Header
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return req, fmt.Errorf("read snapshot tar: %w", err)
		}
		name := h.Name
		if h.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
		}
		entries++
		if entries > MaxSnapshotEntries || !validSnapshotPath(name) || name == SnapshotControlFile || archiveSeen[name] {
			return req, errors.New("invalid snapshot entry path or count")
		}
		archiveSeen[name] = true
		if h.Size < 0 {
			return req, errors.New("invalid snapshot entry size")
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if h.Size != 0 {
				return req, errors.New("directory entry has content")
			}
			seen[name] = h.Typeflag
			if err := root.MkdirAll(name, 0o755); err != nil {
				return req, err
			}
			if err := root.Chmod(name, 0o755); err != nil {
				return req, err
			}
		case tar.TypeReg:
			if h.Size > MaxSnapshotFileBytes || total+h.Size > MaxSnapshotUncompressed {
				return req, errors.New("snapshot source exceeds size limit")
			}
			total += h.Size
			seen[name] = tar.TypeReg
			if err := ensureSnapshotParents(root, name, seen); err != nil {
				return req, err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return req, err
			}
			_, copyErr := io.CopyN(f, tr, h.Size)
			modeErr := f.Chmod(mode)
			closeErr := f.Close()
			if copyErr != nil {
				return req, copyErr
			}
			if modeErr != nil {
				return req, modeErr
			}
			if closeErr != nil {
				return req, closeErr
			}
		case tar.TypeSymlink:
			if h.Size != 0 || !validSnapshotLink(name, h.Linkname) {
				return req, errors.New("unsafe snapshot symlink")
			}
			seen[name] = h.Typeflag
			copy := *h
			copy.Name = name
			links = append(links, copy)
		default:
			return req, errors.New("unsupported snapshot entry type")
		}
	}
	for name, typ := range seen {
		if typ == tar.TypeSymlink {
			continue
		}
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if seen[parent] == tar.TypeSymlink {
				return req, errors.New("snapshot entry traverses a symlink")
			}
		}
	}
	for _, h := range links {
		if err := ensureSnapshotParents(root, h.Name, seen); err != nil {
			return req, err
		}
		if err := root.Symlink(h.Linkname, h.Name); err != nil {
			return req, err
		}
	}
	// Validate the final graph too. A relative target that looks safe in
	// isolation might traverse a second link before a ".." component.
	for _, h := range links {
		if _, err := root.Stat(h.Name); err != nil {
			return req, errors.New("unresolved or escaping snapshot symlink")
		}
	}
	if _, err := io.Copy(io.Discard, plain); err != nil {
		return req, fmt.Errorf("finish snapshot payload: %w", err)
	}
	if err := gz.Close(); err != nil {
		return req, fmt.Errorf("finish snapshot gzip: %w", err)
	}
	if wire.exceeded {
		return req, errors.New("snapshot exceeds compressed size limit")
	}
	return req, nil
}

// snapshotLimitReader allows one byte beyond the limit to distinguish an
// exactly bounded stream from a larger one without unbounded buffering.
type snapshotLimitReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

func (r *snapshotLimitReader) Read(p []byte) (int, error) {
	if r.remaining < 0 {
		r.exceeded = true
		return 0, errors.New("snapshot size limit exceeded")
	}
	if int64(len(p)) > r.remaining+1 {
		p = p[:r.remaining+1]
	}
	n, err := r.r.Read(p)
	r.remaining -= int64(n)
	if r.remaining < 0 {
		r.exceeded = true
		return n, errors.New("snapshot size limit exceeded")
	}
	return n, err
}

func validSnapshotPath(name string) bool {
	if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || path.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func validSnapshotLink(name, target string) bool {
	if !validSnapshotPath(name) || target == "" || strings.ContainsRune(target, 0) || strings.Contains(target, "\\") || path.IsAbs(target) {
		return false
	}
	resolved := path.Clean(path.Join(path.Dir(name), target))
	if resolved == ".." || strings.HasPrefix(resolved, "../") || !validSnapshotPath(resolved) {
		return false
	}
	return true
}

func ensureSnapshotParents(root *os.Root, name string, seen map[string]byte) error {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		if seen[parent] != 0 && seen[parent] != tar.TypeDir {
			return errors.New("snapshot parent is not a directory")
		}
		if seen[parent] == tar.TypeDir {
			continue
		}
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return err
		}
		if err := root.Chmod(parent, 0o755); err != nil {
			return err
		}
		seen[parent] = tar.TypeDir
	}
	return nil
}
