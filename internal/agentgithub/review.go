package agentgithub

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Patch is returned only to the publisher. The engine reconstructs the
// same lossless review and verifies the preimage against GitHub.
type Patch struct {
	Repository, Base, SHA, Task string
	Revision                    int
	Verified                    bool
	OutputDigest                string
	Original, Files             Files
}

func TextFile(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexFunc(data, func(r rune) bool {
		return (unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r') || unicode.Is(unicode.Bidi_Control, r)
	}) < 0
}

// A deterministic, lossless review. Quote paths and individual lines so a
// carriage return or a file named like a diff header cannot hide an edit.
// One contiguous hunk per file trades a little context for bounded work.
func (w Patch) Review() (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Repository %s\nBase %s at %s\nBranch substrate/%s\nRevision %d\n", w.Repository, w.Base, w.SHA, w.Task, w.Revision)
	fmt.Fprintf(&b, "Verified %t\nCheck output SHA-256 %s\n", w.Verified, w.OutputDigest)
	paths := maps.Clone(w.Original)
	maps.Copy(paths, w.Files)
	changed := false
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		before, had := w.Original[path]
		after, has := w.Files[path]
		if had == has && before.Executable == after.Executable && bytes.Equal(before.Data, after.Data) {
			continue
		}
		changed = true
		if !TextFile(before.Data) || !TextFile(after.Data) {
			return "", errors.New("binary changes cannot be reviewed")
		}
		mode := func(exists, exec bool) string {
			if !exists {
				return "absent"
			}
			if exec {
				return "100755"
			}
			return "100644"
		}
		fmt.Fprintf(&b, "\nFile %q (%s to %s)\n", path, mode(had, before.Executable), mode(has, after.Executable))
		left, right := strings.Split(string(before.Data), "\n"), strings.Split(string(after.Data), "\n")
		line := 1
		for len(left) > 0 && len(right) > 0 && left[0] == right[0] {
			left, right = left[1:], right[1:]
			line++
		}
		for len(left) > 0 && len(right) > 0 && left[len(left)-1] == right[len(right)-1] {
			left, right = left[:len(left)-1], right[:len(right)-1]
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", line, len(left), line, len(right))
		for i, lines := range [][]string{left, right} {
			for _, text := range lines {
				fmt.Fprintf(&b, "%c %q\n", "-+"[i], text)
				if b.Len() > 192<<10 {
					return "", errors.New("patch exceeds review limit. Split the task into smaller changes")
				}
			}
		}
	}
	if !changed {
		return "", errors.New("no changes to review")
	}
	return b.String(), nil
}
