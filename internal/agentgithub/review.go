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

// ErrNoChanges refuses the review of a draft that is the same as its base.
var ErrNoChanges = errors.New("no changes to review")

// Patch is the full before/after directory snapshot used by self-contained
// workers and small drafts.
type Patch struct {
	Repository, Base, SHA, Task string
	Revision                    int
	Verified                    bool
	OutputDigest                string
	OriginalTreeSHA             string `json:"originalTreeSHA,omitempty"`
	Original, Files             Files
}

// BaseUpdate pins both the existing pull request and the shared base
// when an approved update needs to incorporate a newer base commit.
type BaseUpdate struct {
	Number       int    `json:"number"`
	Head         string `json:"head"`
	PreviousBase string `json:"previousBase"`
}

// Delta carries only modified, added and deleted paths plus the pinned base
// tree SHA, keeping brokered publication payloads compact for large directories.
type Delta struct {
	BaseUpdate      *BaseUpdate `json:"baseUpdate,omitempty"`
	Repository      string      `json:"repository"`
	Base            string      `json:"base"`
	SHA             string      `json:"sha"`
	Task            string      `json:"task"`
	Revision        int         `json:"revision"`
	Verified        bool        `json:"verified"`
	OutputDigest    string      `json:"outputDigest"`
	OriginalTreeSHA string      `json:"originalTreeSHA"`
	OriginalChanged Files       `json:"originalChanged,omitempty"`
	Changed         Files       `json:"changed,omitempty"`
	Deleted         []string    `json:"deleted,omitempty"`
}

func TextFile(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexFunc(data, func(r rune) bool {
		return (unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r') || unicode.Is(unicode.Bidi_Control, r)
	}) < 0
}

// Delta extracts the minimal set of changed and deleted files from p relative
// to dir (or the repository root when dir is empty), pinning the base Git tree.
func (p Patch) Delta(dir string) (Delta, error) {
	if err := Validate(p.Original); err != nil {
		return Delta{}, err
	}
	if err := Validate(p.Files); err != nil {
		return Delta{}, err
	}
	subtree := p.Original
	if dir != "" {
		subtree = make(Files, len(p.Original))
		for name, file := range p.Original {
			local, ok := strings.CutPrefix(name, dir+"/")
			if !ok {
				return Delta{}, errors.New("path outside GitHub grant")
			}
			subtree[local] = file
		}
	}
	origTree := treeID(subtree)
	if dir == "" && p.OriginalTreeSHA != "" {
		origTree = p.OriginalTreeSHA
	}
	d := Delta{
		Repository:      p.Repository,
		Base:            p.Base,
		SHA:             p.SHA,
		Task:            p.Task,
		Revision:        p.Revision,
		Verified:        p.Verified,
		OutputDigest:    p.OutputDigest,
		OriginalTreeSHA: origTree,
	}
	paths := maps.Clone(p.Original)
	maps.Copy(paths, p.Files)
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		before, had := p.Original[path]
		after, has := p.Files[path]
		if had == has && before.Executable == after.Executable && bytes.Equal(before.Data, after.Data) {
			continue
		}
		if had {
			if d.OriginalChanged == nil {
				d.OriginalChanged = Files{}
			}
			d.OriginalChanged[path] = before
		}
		if !has {
			d.Deleted = append(d.Deleted, path)
			continue
		}
		if d.Changed == nil {
			d.Changed = Files{}
		}
		d.Changed[path] = after
	}
	if len(d.Changed) == 0 && len(d.Deleted) == 0 {
		return Delta{}, ErrNoChanges
	}
	return d, nil
}

// Review returns a deterministic, lossless diff over the patch.
func (w Patch) Review() (string, error) {
	var b strings.Builder
	writeReviewHeader(&b, w.Repository, w.Base, w.SHA, w.Task, w.Revision, w.Verified, w.OutputDigest)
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
		if err := appendFileReview(&b, path, before, had, after, has); err != nil {
			return "", err
		}
	}
	if !changed {
		return "", ErrNoChanges
	}
	return b.String(), nil
}

// Review returns the exact same review format over a Delta payload.
func (d Delta) Review() (string, error) {
	if len(d.Deleted) > MaxFiles {
		return "", errors.New("too many deleted files")
	}
	deleted := map[string]bool{}
	for _, path := range d.Deleted {
		if _, had := d.OriginalChanged[path]; !had {
			return "", errors.New("deleted file missing preimage")
		}
		if _, has := d.Changed[path]; has {
			return "", errors.New("deleted file also present in changed files")
		}
		deleted[path] = true
	}
	for path := range d.OriginalChanged {
		if !deleted[path] {
			if _, has := d.Changed[path]; !has {
				return "", errors.New("preimage present for unchanged file")
			}
		}
	}
	var b strings.Builder
	writeReviewHeader(&b, d.Repository, d.Base, d.SHA, d.Task, d.Revision, d.Verified, d.OutputDigest)
	if u := d.BaseUpdate; u != nil {
		if u.Number < 1 || !commitID.MatchString(u.Head) || !commitID.MatchString(u.PreviousBase) || !commitID.MatchString(d.SHA) || u.PreviousBase == d.SHA || u.Head == d.SHA {
			return "", errors.New("invalid pull request base update")
		}
		fmt.Fprintf(&b, "Update PR #%d at %s, merging base %s (previous base %s)\n", u.Number, u.Head, d.SHA, u.PreviousBase)
	}
	paths := maps.Clone(d.OriginalChanged)
	if paths == nil {
		paths = Files{}
	}
	maps.Copy(paths, d.Changed)
	changed := false
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		before, had := d.OriginalChanged[path]
		after, has := d.Changed[path]
		if deleted[path] {
			has = false
			after = File{}
		}
		if had == has && before.Executable == after.Executable && bytes.Equal(before.Data, after.Data) {
			continue
		}
		changed = true
		if !had && has && !after.Executable && !TextFile(after.Data) {
			if err := appendScreenshot(&b, path, after.Data); err != nil {
				return "", err
			}
			continue
		}
		if err := appendFileReview(&b, path, before, had, after, has); err != nil {
			return "", err
		}
	}
	if !changed {
		return "", ErrNoChanges
	}
	return b.String(), nil
}

func writeReviewHeader(b *strings.Builder, repository, base, sha, task string, revision int, verified bool, outputDigest string) {
	fmt.Fprintf(b, "Repository %s\nBase %s at %s\nBranch substrate/%s\nRevision %d\n", repository, base, sha, task, revision)
	fmt.Fprintf(b, "Verified %t\nCheck output SHA-256 %s\n", verified, outputDigest)
}

func fileModeLabel(exists, exec bool) string {
	if !exists {
		return "absent"
	}
	if exec {
		return "100755"
	}
	return "100644"
}

func splitReviewLines(f File, exists bool) []string {
	if !exists || len(f.Data) == 0 {
		return nil
	}
	return strings.Split(string(f.Data), "\n")
}

// appendFileReview quotes paths and individual lines so carriage returns or
// crafted text cannot forge diff headers, emitting context-bounded hunks.
func appendFileReview(b *strings.Builder, path string, before File, had bool, after File, has bool) error {
	if !TextFile(before.Data) || !TextFile(after.Data) {
		return errors.New("binary changes cannot be reviewed")
	}
	fmt.Fprintf(b, "\nFile %q (%s to %s)\n", path, fileModeLabel(had, before.Executable), fileModeLabel(has, after.Executable))
	left := splitReviewLines(before, had)
	right := splitReviewLines(after, has)
	const maxReviewBytes = 192 << 10
	for _, hunk := range buildReviewHunks(left, right, 3) {
		fmt.Fprintf(b, "@@ -%d,%d +%d,%d @@\n", hunkPos(hunk.oldStart, hunk.oldCount), hunk.oldCount, hunkPos(hunk.newStart, hunk.newCount), hunk.newCount)
		for _, op := range hunk.ops {
			fmt.Fprintf(b, "%c %q\n", op.kind, op.text)
			if b.Len() > maxReviewBytes {
				return errors.New("patch exceeds review limit. Split the task into smaller changes")
			}
		}
	}
	return nil
}

func hunkPos(start, count int) int {
	if count == 0 {
		return start
	}
	return start + 1
}

type diffOp struct {
	kind   byte // ' ', '-', '+'
	text   string
	oldIdx int
	newIdx int
}

type diffHunk struct {
	oldStart int
	oldCount int
	newStart int
	newCount int
	ops      []diffOp
}

func buildReviewHunks(left, right []string, context int) []diffHunk {
	ops := diffLines(left, right)
	var changeIndices []int
	for i, op := range ops {
		if op.kind != ' ' {
			changeIndices = append(changeIndices, i)
		}
	}
	if len(changeIndices) == 0 {
		return nil
	}
	var hunks []diffHunk
	groupStart := max(changeIndices[0]-context, 0)
	prevChange := changeIndices[0]
	for _, idx := range changeIndices[1:] {
		if idx-prevChange <= 2*context+1 {
			prevChange = idx
			continue
		}
		hunks = append(hunks, sliceHunk(ops, groupStart, min(prevChange+context+1, len(ops))))
		groupStart = max(idx-context, 0)
		prevChange = idx
	}
	hunks = append(hunks, sliceHunk(ops, groupStart, min(prevChange+context+1, len(ops))))
	return hunks
}

func sliceHunk(ops []diffOp, start, end int) diffHunk {
	slice := ops[start:end]
	var h diffHunk
	h.ops = slice
	oldSet, newSet := false, false
	for _, op := range slice {
		if op.kind == ' ' || op.kind == '-' {
			if !oldSet {
				h.oldStart = op.oldIdx
				oldSet = true
			}
			h.oldCount++
		}
		if op.kind == ' ' || op.kind == '+' {
			if !newSet {
				h.newStart = op.newIdx
				newSet = true
			}
			h.newCount++
		}
	}
	if !oldSet && start > 0 {
		h.oldStart = ops[start-1].oldIdx + 1
	}
	if !newSet && start > 0 {
		h.newStart = ops[start-1].newIdx + 1
	}
	return h
}

// diffLines trims common prefix/suffix, then runs Myers O((N+M)*D) on the middle
// region with a deterministic single-hunk fallback for very large rewrites.
func diffLines(left, right []string) []diffOp {
	prefix := 0
	for prefix < len(left) && prefix < len(right) && left[prefix] == right[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(left)-prefix && suffix < len(right)-prefix && left[len(left)-1-suffix] == right[len(right)-1-suffix] {
		suffix++
	}
	var ops []diffOp
	for i := range prefix {
		ops = append(ops, diffOp{kind: ' ', text: left[i], oldIdx: i, newIdx: i})
	}
	midLeft := left[prefix : len(left)-suffix]
	midRight := right[prefix : len(right)-suffix]
	midOps := myersDiff(midLeft, midRight, prefix, prefix)
	ops = append(ops, midOps...)
	tailOld := len(left) - suffix
	tailNew := len(right) - suffix
	for i := range suffix {
		ops = append(ops, diffOp{kind: ' ', text: left[tailOld+i], oldIdx: tailOld + i, newIdx: tailNew + i})
	}
	return ops
}

const (
	maxMyersLines = 16000
	maxMyersD     = 1024
)

func myersDiff(a, b []string, oldBase, newBase int) []diffOp {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 || m == 0 || n > maxMyersLines || m > maxMyersLines || n+m > maxMyersLines {
		return fallbackDiff(a, b, oldBase, newBase)
	}
	limit := min(n+m, maxMyersD)
	const offset = maxMyersD
	v := make([]int, 2*maxMyersD+1)
	for i := range v {
		v[i] = -1
	}
	s := 0
	for s < n && s < m && a[s] == b[s] {
		s++
	}
	v[offset] = s
	if s == n && s == m {
		var ops []diffOp
		for i := range s {
			ops = append(ops, diffOp{kind: ' ', text: a[i], oldIdx: oldBase + i, newIdx: newBase + i})
		}
		return ops
	}
	var trace [][]int
	for d := 1; d <= limit; d++ {
		trace = append(trace, slices.Clone(v))
		prev := trace[d-1]
		for k := -d; k <= d; k += 2 {
			canDown := k != d && prev[offset+k+1] >= 0 && prev[offset+k+1]-k <= m
			canRight := k != -d && prev[offset+k-1] >= 0 && prev[offset+k-1]+1 <= n
			if !canDown && !canRight {
				v[offset+k] = -1
				continue
			}
			var x int
			if canDown && (!canRight || prev[offset+k-1]+1 <= prev[offset+k+1]) {
				x = prev[offset+k+1]
			} else {
				x = prev[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x == n && y == m {
				return backtrackMyers(a, b, oldBase, newBase, trace, offset, d)
			}
		}
	}
	return fallbackDiff(a, b, oldBase, newBase)
}

func backtrackMyers(a, b []string, oldBase, newBase int, trace [][]int, offset, finalD int) []diffOp {
	n, m := len(a), len(b)
	x, y := n, m
	var rev []diffOp
	for d := finalD; d > 0; d-- {
		prev := trace[d-1]
		k := x - y
		canDown := k != d && prev[offset+k+1] >= 0 && prev[offset+k+1]-k <= m
		canRight := k != -d && prev[offset+k-1] >= 0 && prev[offset+k-1]+1 <= n
		var prevK int
		down := canDown && (!canRight || prev[offset+k-1]+1 <= prev[offset+k+1])
		if down {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, diffOp{kind: ' ', text: a[x], oldIdx: oldBase + x, newIdx: newBase + y})
		}
		if down {
			y--
			rev = append(rev, diffOp{kind: '+', text: b[y], newIdx: newBase + y})
		} else {
			x--
			rev = append(rev, diffOp{kind: '-', text: a[x], oldIdx: oldBase + x})
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		rev = append(rev, diffOp{kind: ' ', text: a[x], oldIdx: oldBase + x, newIdx: newBase + y})
	}
	slices.Reverse(rev)
	return rev
}

func fallbackDiff(a, b []string, oldBase, newBase int) []diffOp {
	var ops []diffOp
	for i, text := range a {
		ops = append(ops, diffOp{kind: '-', text: text, oldIdx: oldBase + i})
	}
	for i, text := range b {
		ops = append(ops, diffOp{kind: '+', text: text, newIdx: newBase + i})
	}
	return ops
}
