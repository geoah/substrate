// Package agentgithub is the sandbox worker's broker for a single repository.
// The trusted publisher owns the credential. A guest sees only regular file contents.
package agentgithub

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/pjbgf/sha1cd"
)

const (
	MaxFiles      = 512
	MaxFileBytes  = 1 << 20
	MaxTotalBytes = 16 << 20
	MaxPathBytes  = 512
)

// File is one regular Git blob and its executable bit.
type File struct {
	Data       []byte `json:"data"`
	Executable bool   `json:"executable,omitempty"`
}

type Files map[string]File

// ValidPath accepts relative slash-separated names. Reject ambiguous names
// before either building a tree for Git or supplying paths to a guest.
func ValidPath(name string) bool {
	if len(name) > MaxPathBytes || !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	for part := range strings.SplitSeq(name, "/") {
		if len(part) > 255 || strings.EqualFold(part, ".git") || strings.HasSuffix(part, ".") ||
			strings.TrimSpace(part) != part {
			return false
		}
	}
	return true
}

// Validate also rejects a file that is another file's parent.
func Validate(files Files) error {
	if len(files) > MaxFiles {
		return errors.New("too many workspace files")
	}
	total := 0
	for name, file := range files {
		if !ValidPath(name) {
			return errors.New("unsafe workspace path")
		}
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if _, conflict := files[parent]; conflict {
				return errors.New("file and directory paths overlap")
			}
		}
		total += len(file.Data)
		if len(file.Data) > MaxFileBytes || total > MaxTotalBytes {
			return errors.New("workspace exceeds the file or total byte limit")
		}
	}
	return nil
}

func (f File) mode() string {
	if f.Executable {
		return "100755"
	}
	return "100644"
}

// Match Git's object names without writing a checkout or invoking git.
// This verifies the complete before and after snapshots, including deleted
// files, executable bits and nested paths, with a single commit lookup.
func objectID(kind string, data []byte) []byte {
	// GitHub requires Git object IDs. Use collision detection so a crafted
	// input cannot reuse the object ID of a different reviewed snapshot.
	h := sha1cd.New()
	fmt.Fprintf(h, "%s %d\x00", kind, len(data))
	h.Write(data)
	return h.Sum(nil)
}

func treeID(files Files) string {
	return hex.EncodeToString(treeHash(files))
}

func treeHash(files Files) []byte {
	// Git sorts a directory as if its name ended with '/', then encodes
	// just the basename in the tree object.
	dirs := make(map[string]Files)
	entries := make(map[string]File)
	for name, file := range files {
		dir, rest, nested := strings.Cut(name, "/")
		if !nested {
			entries[name] = file
			continue
		}
		key := dir + "/"
		if dirs[key] == nil {
			dirs[key] = Files{}
			entries[key] = File{}
		}
		dirs[key][rest] = file
	}
	var out bytes.Buffer
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		if sub := dirs[key]; sub != nil {
			fmt.Fprintf(&out, "40000 %s\x00", strings.TrimSuffix(key, "/"))
			out.Write(treeHash(sub))
		} else {
			file := entries[key]
			fmt.Fprintf(&out, "%s %s\x00", file.mode(), key)
			out.Write(objectID("blob", file.Data))
		}
	}
	return objectID("tree", out.Bytes())
}
