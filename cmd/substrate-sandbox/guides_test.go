package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
)

// guideReader is an agent at work in one draft, and what it was handed.
type guideReader struct {
	t     *testing.T
	f     *worktreeFixture
	scope string
	cp    checkpoint
}

func readsGuides(t *testing.T, f *worktreeFixture, scope string) (*guideReader, *repoGuides) {
	t.Helper()
	opened := openGoal(t, f, scope)
	return &guideReader{t: t, f: f, scope: scope, cp: opened.checkpoint}, opened.Guides
}

// does makes one call and answers the part of a guide that came with it, nil
// for none.
func (r *guideReader) does(name string, a workspaceArgs) *guidePart {
	r.t.Helper()
	a.Task, a.Revision = r.cp.Task, r.cp.Revision
	raw, err := r.f.call(r.scope, name, a)
	if err != nil {
		r.t.Fatalf("%s %+v: %v", name, a, err)
	}
	large, isLarge := raw.(mcp.LargeResult)
	if isLarge {
		raw = large.Value
		if size := encodedTwice(raw); size >= 44<<10 {
			r.t.Fatalf("%s answers %d bytes encoded twice", name, size)
		}
	}
	var part *guidePart
	switch answer := raw.(type) {
	case map[string]any:
		if answer["chunk"] == nil {
			r.t.Fatalf("%s lost its own answer: %v", name, answer)
		}
		part, _ = answer["guide"].(*guidePart)
	case editedDraft:
		part, r.cp = answer.Guide, answer.checkpoint
	case checkpoint:
		r.cp = answer
	}
	if (part != nil) != isLarge {
		r.t.Fatalf("%s answers %T with the guide %v", name, raw, part)
	}
	return part
}

func (r *guideReader) reads(name string) *guidePart {
	r.t.Helper()
	return r.does("workspace_read", workspaceArgs{Path: name})
}

// A root guide that the answer to workspace_open had to cut comes whole with
// the next answers, whatever they are about.
func TestTheRestOfALongGuideFollows(t *testing.T) {
	t.Parallel()
	rules := strings.Repeat("Use \"<tag>\" and \\ here.\n", 45)
	var b strings.Builder
	b.WriteString("# Guide\n")
	for i := range 90 {
		fmt.Fprintf(&b, "## Part %d\n%s", i, rules)
	}
	t.Run("in sections", func(t *testing.T) {
		t.Parallel()
		restFollows(t, map[string]string{"AGENTS.md": b.String()}, "AGENTS.md", "## Part ")
	})
	t.Run("in one section", func(t *testing.T) {
		t.Parallel()
		restFollows(t, map[string]string{"AGENTS.md": "# Guide\n## All of it\n" + strings.Repeat(rules, 90)}, "AGENTS.md", "Use ")
	})
	t.Run("beside one that is no text", func(t *testing.T) {
		t.Parallel()
		restFollows(t, map[string]string{"AGENTS.md": "a\fb\n", "CLAUDE.md": b.String()}, "CLAUDE.md", "## Part ")
	})
}

func restFollows(t *testing.T, files map[string]string, root, start string) {
	f := newWorktreeFixture(t, true, ".")
	guide := files[root]
	files["src/AGENTS.md"], files["wide.txt"] = "src rules\n", strings.Repeat("\"<wide>\" \\ line\n", 2000)
	f.commit(files)
	r, opened := readsGuides(t, f, strings.Repeat("a", 64))
	if len(opened.Rest) == 0 {
		t.Fatal("the guide was not cut")
	}
	text := opened.Text
	turns := []func() *guidePart{
		func() *guidePart { return r.reads("src/app.go") },
		func() *guidePart {
			return r.does("workspace_edit", workspaceArgs{Path: "README.md", Content: strPtr("edited\n")})
		},
		func() *guidePart { return r.does("workspace_read", workspaceArgs{}) },
		func() *guidePart { return r.does("workspace_read", workspaceArgs{Path: "wide.txt", StartLine: 1}) },
		func() *guidePart { return r.does("workspace_search", workspaceArgs{Query: "needle"}) },
	}
	total := strings.Count(guide, "\n")
	for i := 0; text != guide; i++ {
		part := turns[i%len(turns)]()
		if part == nil {
			t.Fatalf("nothing came after line %d of %d", strings.Count(text, "\n"), total)
		}
		next := strings.Count(text, "\n") + 1
		if part.Path != root || part.StartLine != next || part.EndLine != next+strings.Count(part.Text, "\n")-1 ||
			part.TotalLines != total || part.Note != guidePartNote || !strings.HasPrefix(part.Text, start) {
			t.Fatalf("after line %d came %s, lines %d to %d of %d: %.40q", next-1, part.Path, part.StartLine, part.EndLine, part.TotalLines, part.Text)
		}
		text += part.Text
		if !strings.HasPrefix(guide, text) {
			t.Fatalf("the parts do not join at line %d", next)
		}
		if i > 3*len(turns) {
			t.Fatal("the parts are too small")
		}
	}
	if part := r.reads("src/app.go"); part == nil || part.Path != "src/AGENTS.md" {
		t.Fatalf("after the root guide came %+v, want the folder's", part)
	}
	if part := r.reads("src/app.go"); part != nil {
		t.Fatalf("%s came again", part.Path)
	}
}

// A folder's guide comes with the first answer about the folder, outermost
// first, one with each answer and each once.
func TestAFoldersGuideComesOnce(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	f.commit(map[string]string{
		"AGENTS.md":              "# Guide\nBe brief.\n",
		"src/AGENTS.md":          "src rules\n",
		"src/web/CLAUDE.md":      "web rules\n",
		"src/web/page/AGENTS.md": "page rules\n",
		"src/web/page/a.txt":     "needle\n",
		"docs/AGENTS.md":         "# Docs\ndocs rules without a line break",
		"docs/a.txt":             "needle\n",
		"api/AGENTS.md":          "# API\napi rules\n## Names\nname rules\n",
		"api/a.txt":              "needle\n",
		"lib/AGENTS.md":          "lib rules\n",
		"lib/a.txt":              "needle\n",
		"cli/AGENTS.md":          "cli rules\n",
		"cli/CLAUDE.md":          "shadowed\n",
		"cli/a.txt":              "needle\n",
	})
	scope := strings.Repeat("a", 64)
	r, _ := readsGuides(t, f, scope)
	search := func(name string) *guidePart {
		return r.does("workspace_search", workspaceArgs{Query: "needle", Path: name})
	}
	edit := func(name string) *guidePart {
		return r.does("workspace_edit", workspaceArgs{Path: name, Content: strPtr("edited\n")})
	}
	for _, step := range []struct {
		what string
		part *guidePart
		want string
	}{
		{"a file under no guide but the root's", r.reads("README.md"), ""},
		{"a list of files", r.does("workspace_read", workspaceArgs{}), ""},
		{"a search in every file", search(""), ""},
		{"a search in a folder", search("lib"), "lib/AGENTS.md"},
		{"a search in a folder inside another", search("src/web"), "src/AGENTS.md"},
		{"an edit below it", edit("src/web/page/new.txt"), "src/web/CLAUDE.md"},
		{"a file of the outer folder", r.reads("src/app.go"), ""},
		{"a file of the inner one", r.reads("src/web/page/a.txt"), "src/web/page/AGENTS.md"},
		{"the same file", r.reads("src/web/page/a.txt"), ""},
		{"a guide itself", r.reads("docs/AGENTS.md"), ""},
		{"a file under the guide that was read", r.reads("docs/a.txt"), ""},
		{"an edit first", edit("api/a.txt"), "api/AGENTS.md"},
		{"a folder with both names", r.reads("cli/a.txt"), "cli/AGENTS.md"},
	} {
		got := ""
		if step.part != nil {
			got = step.part.Path
			if step.part.StartLine != 1 || step.part.EndLine != step.part.TotalLines {
				t.Errorf("%s: %+v is not the whole guide", step.what, step.part)
			}
		}
		if got != step.want {
			t.Errorf("%s came with %q, want %q", step.what, got, step.want)
		}
	}

	// Another conversation has read nothing.
	other, _ := readsGuides(t, f, strings.Repeat("b", 64))
	if part := other.reads("docs/a.txt"); part == nil || part.Path != "docs/AGENTS.md" {
		t.Errorf("another draft was handed %+v", part)
	}
	// Neither has the next draft of the same one.
	r.does("workspace_close", workspaceArgs{})
	r, _ = readsGuides(t, f, scope)
	if part := r.reads("cli/a.txt"); part == nil || part.Path != "cli/AGENTS.md" {
		t.Errorf("the next draft was handed %+v", part)
	}
}

// What an agent reads of a guide by itself does not come again, and what it
// passes over still comes.
func TestAGuideTheAgentReadsGoesOn(t *testing.T) {
	t.Parallel()
	section := "## A part\n" + strings.Repeat("A rule of this repository.\n", 40)
	root, folder := "# Guide\n"+strings.Repeat(section, 44), "# Folder\n"+strings.Repeat(section, 12)
	f := newWorktreeFixture(t, true, ".")
	f.commit(map[string]string{
		"AGENTS.md": root, "src/AGENTS.md": folder,
		"src/web/AGENTS.md": "web rules\n", "src/web/a.txt": "a\n",
	})
	lines := func(text string) int { return strings.Count(text, "\n") }
	_, opened := readsGuides(t, f, strings.Repeat("f", 64))
	cut := lines(opened.Text)
	if len(opened.Rest) == 0 || len(root)-len(opened.Text) > 12<<10 {
		t.Fatalf("the guide was cut at line %d of %d", cut, lines(root))
	}
	for i, tc := range []struct {
		what  string
		read  workspaceArgs
		start int // of what comes along, 0 for the folder's guide
	}{
		{"its first page once more", workspaceArgs{Path: "AGENTS.md"}, cut + 1},
		{"a later page", workspaceArgs{Path: "AGENTS.md", Offset: 8192}, cut + 1},
		{"the lines that follow", workspaceArgs{Path: "AGENTS.md", StartLine: cut + 1, EndLine: cut + 20}, cut + 21},
		{"lines it has and some that follow", workspaceArgs{Path: "AGENTS.md", StartLine: cut - 5, EndLine: cut + 7}, cut + 8},
		{"lines it has", workspaceArgs{Path: "AGENTS.md", StartLine: 1, EndLine: 9}, cut + 1},
		{"lines after a gap", workspaceArgs{Path: "AGENTS.md", StartLine: cut + 2, EndLine: cut + 20}, cut + 1},
		{"the end after a gap", workspaceArgs{Path: "AGENTS.md", StartLine: cut + 2}, cut + 1},
		{"all that follows", workspaceArgs{Path: "AGENTS.md", StartLine: cut + 1}, 0},
	} {
		r, _ := readsGuides(t, f, strings.Repeat(string(rune('0'+i)), 64))
		part := r.does("workspace_read", tc.read)
		if tc.start == 0 {
			if part != nil {
				t.Errorf("%s came with %s from line %d", tc.what, part.Path, part.StartLine)
			}
			part = r.reads("src/app.go")
			if part == nil || part.Path != "src/AGENTS.md" || part.Text != folder {
				t.Errorf("after %s came %+v", tc.what, part)
			}
			continue
		}
		if part == nil || part.Path != "AGENTS.md" || part.StartLine != tc.start || !strings.HasSuffix(root, part.Text) {
			t.Errorf("%s came with %+v, want line %d on", tc.what, part, tc.start)
		}
	}

	// The last page of a folder's guide says nothing of the pages before it.
	r, _ := readsGuides(t, f, strings.Repeat("e", 64))
	r.does("workspace_read", workspaceArgs{Path: "AGENTS.md", StartLine: cut + 1})
	if part := r.does("workspace_read", workspaceArgs{Path: "src/AGENTS.md", Offset: 8192}); part == nil || part.Text != folder {
		t.Errorf("the last page of a folder's guide came with %+v", part)
	}
	// Its first page comes with the rest of it, and the next answer has the
	// guide below.
	r, _ = readsGuides(t, f, strings.Repeat("9", 64))
	r.does("workspace_read", workspaceArgs{Path: "AGENTS.md", StartLine: cut + 1})
	page := lines(folder[:8192])
	if part := r.reads("src/AGENTS.md"); part == nil || part.Path != "src/AGENTS.md" || part.StartLine != page+1 || part.EndLine != lines(folder) {
		t.Errorf("a folder's guide came with %+v, want line %d on", part, page+1)
	}
	if part := r.reads("src/web/a.txt"); part == nil || part.Path != "src/web/AGENTS.md" {
		t.Errorf("then came %+v", part)
	}

	// What it reads of its own version says nothing of the guide.
	r, _ = readsGuides(t, f, strings.Repeat("8", 64))
	r.does("workspace_edit", workspaceArgs{Path: "src/web/AGENTS.md", Content: strPtr("a\nb\nc\nd\n")})
	r.reads("src/app.go")
	if part := r.does("workspace_read", workspaceArgs{Path: "src/web/AGENTS.md", StartLine: 1, EndLine: 3}); part == nil || part.Text != "web rules\n" {
		t.Errorf("the draft's version of the guide came with %+v", part)
	}
}

// A guide that changed with the base is a new one, the root's too, whether it
// was out whole or not.
func TestANewBaseBringsItsGuides(t *testing.T) {
	t.Parallel()
	const newer = "# Guide\nBe kind.\n"
	for what, older := range map[string]string{
		"whole": "# Guide\nBe brief.\n",
		"cut":   "# Guide\n" + strings.Repeat("## A part\n"+strings.Repeat("A rule of this repository.\n", 40), 60),
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newWorktreeFixture(t, true, ".")
			f.commit(map[string]string{"AGENTS.md": older})
			r, opened := readsGuides(t, f, strings.Repeat("a", 64))
			if part := r.reads("README.md"); (part == nil) != (len(opened.Rest) == 0) || (what == "cut") != (part != nil) {
				t.Fatalf("the first read came with %+v", part)
			}
			r.does("workspace_edit", workspaceArgs{RefreshBase: f.advance("AGENTS.md", newer)})
			if part := r.reads("README.md"); part == nil || part.Path != "AGENTS.md" || part.StartLine != 1 || part.Text != newer {
				t.Fatalf("after the base changed came %+v", part)
			}
			if part := r.reads("README.md"); part != nil {
				t.Fatalf("then came %+v", part)
			}
		})
	}
}

// Where a draft covers one folder, a call that names no path is about it. A
// guide outside, which the agent may not read, stays away from what it may.
func TestAScopedDraftGetsItsFoldersGuide(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, "src/web")
	f.commit(map[string]string{
		"AGENTS.md": "# Guide\nBe brief.\n", "src/AGENTS.md": "src rules\n", "src/web/page.go": "package web\n\nconst Version = 1\n",
		"skills/AGENTS.md": "skill rules\n", "skills/adr/SKILL.md": "---\nname: adr\ndescription: Records a decision.\n---\n",
	})
	for i, a := range []struct {
		call string
		args workspaceArgs
	}{
		{"workspace_read", workspaceArgs{}},
		{"workspace_search", workspaceArgs{Query: "Version"}},
	} {
		r, _ := readsGuides(t, f, strings.Repeat(string(rune('a'+i)), 64))
		if part := r.does(a.call, a.args); part == nil || part.Path != "src/AGENTS.md" {
			t.Errorf("%s came with %+v", a.call, part)
		}
	}
	r, _ := readsGuides(t, f, strings.Repeat("c", 64))
	if part := r.reads("skills/adr/SKILL.md"); part != nil {
		t.Errorf("a skill came with %+v", part)
	}
	if _, err := f.call(r.scope, "workspace_read", workspaceArgs{Task: r.cp.Task, Revision: r.cp.Revision, Path: "skills/AGENTS.md"}); err == nil {
		t.Error("the agent may read the guide that was kept back")
	}
}

// A call that fails uses nothing up, and a guide that changed with the base is
// a new one.
func TestAFoldersGuideIsNotLost(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	f.commit(map[string]string{"src/AGENTS.md": "src rules\n"})
	r, _ := readsGuides(t, f, strings.Repeat("a", 64))
	if _, err := f.call(r.scope, "workspace_read", workspaceArgs{Task: r.cp.Task, Revision: r.cp.Revision, Path: "src/missing.go"}); err == nil {
		t.Fatal("read a file that does not exist")
	}
	if part := r.reads("src/app.go"); part == nil || part.Text != "src rules\n" {
		t.Fatalf("after a call that failed came %+v", part)
	}
	// Nor does an edit read the guide, whatever else it names.
	other, _ := readsGuides(t, f, strings.Repeat("b", 64))
	if part := other.does("workspace_edit", workspaceArgs{Path: "src/AGENTS.md", Content: strPtr("a\n"), StartLine: 99}); part == nil || part.Text != "src rules\n" {
		t.Fatalf("an edit of the guide came with %+v", part)
	}
	// What the agent makes of the guide in its draft is no guidance.
	r.does("workspace_edit", workspaceArgs{Path: "src/AGENTS.md", Content: strPtr("edited rules\n")})
	if part := r.reads("src/app.go"); part != nil {
		t.Fatalf("the draft's own guide came: %+v", part)
	}
	r.does("workspace_edit", workspaceArgs{Path: "src/AGENTS.md", Content: strPtr("src rules\n")})
	head := f.advance("src/AGENTS.md", "newer rules\n")
	r.does("workspace_edit", workspaceArgs{RefreshBase: head})
	if part := r.reads("src/app.go"); part == nil || part.Text != "newer rules\n" {
		t.Fatalf("after the base changed the guide came %+v", part)
	}
}

// A line that no answer has room for is left out, and what follows it comes.
func TestAGuideThatCannotFitIsPassedOver(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	f.commit(map[string]string{
		"AGENTS.md":         strings.Repeat("<", 60<<10),
		"src/AGENTS.md":     "before\n" + strings.Repeat("\"", 60<<10) + "\nafter\n",
		"src/web/AGENTS.md": "web rules\n",
		"src/web/a.txt":     "a\n",
	})
	r, _ := readsGuides(t, f, strings.Repeat("a", 64))
	for _, want := range []guidePart{
		{Path: "src/AGENTS.md", StartLine: 1, EndLine: 1, TotalLines: 3, Text: "before\n"},
		{Path: "src/AGENTS.md", StartLine: 3, EndLine: 3, TotalLines: 3, Text: "after\n"},
		{Path: "src/web/AGENTS.md", StartLine: 1, EndLine: 1, TotalLines: 1, Text: "web rules\n"},
	} {
		want.Note = guidePartNote
		if part := r.reads("src/web/a.txt"); part == nil || *part != want {
			t.Fatalf("came with %+v, want %+v", part, want)
		}
	}
	if part := r.reads("src/web/a.txt"); part != nil {
		t.Fatalf("came with %s again", part.Path)
	}
}

// A guide that has no room in one answer lets another through and comes with
// the next that has it.
func TestAGuideWaitsForRoom(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	long := strings.Repeat("a", 24<<10) + "\n"
	f.commit(map[string]string{
		"src/AGENTS.md": long, "src/web/AGENTS.md": "web rules\n",
		"src/web/wide.txt": strings.Repeat("\"<wide>\" \\ line\n", 2000),
	})
	r, _ := readsGuides(t, f, strings.Repeat("a", 64))
	if part := r.does("workspace_read", workspaceArgs{Path: "src/web/wide.txt", StartLine: 1, EndLine: 500}); part == nil || part.Path != "src/web/AGENTS.md" {
		t.Fatalf("a long answer came with %+v", part)
	}
	if part := r.reads("src/app.go"); part == nil || part.Path != "src/AGENTS.md" || part.Text != long {
		t.Fatalf("a short answer came with %+v", part)
	}

	// The one it lets through goes on after what the answer itself holds of it.
	f = newWorktreeFixture(t, true, ".")
	f.commit(map[string]string{
		"src/AGENTS.md": long, "src/web/a.txt": "a\n",
		"src/web/AGENTS.md": strings.Repeat("Use \"<tag>\" and \\ here.\n", 600),
	})
	r, _ = readsGuides(t, f, strings.Repeat("b", 64))
	if part := r.does("workspace_read", workspaceArgs{Path: "src/web/AGENTS.md", StartLine: 1, EndLine: 500}); part == nil || part.Path != "src/web/AGENTS.md" || part.StartLine != 501 {
		t.Fatalf("500 lines of a guide came with %.200v", part)
	}
}

// What was handed out is forgotten with the worker, so the guides come once
// more, the root's from its first line.
func TestARestartedWorkerHandsTheGuidesOut(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	guide := "# Guide\n" + strings.Repeat("## A part\n"+strings.Repeat("A rule of this repository.\n", 40), 60)
	f.commit(map[string]string{"AGENTS.md": guide, "src/AGENTS.md": "src rules\n"})
	r, opened := readsGuides(t, f, strings.Repeat("a", 64))
	if len(opened.Rest) == 0 {
		t.Fatal("the guide was not cut")
	}
	f.restart()
	got := map[string]string{}
	for range 5 {
		if part := r.reads("src/app.go"); part != nil {
			got[part.Path] += part.Text
		}
	}
	if len(got) != 2 || got["AGENTS.md"] != guide || got["src/AGENTS.md"] != "src rules\n" {
		t.Fatalf("after a restart came %d and %d bytes of %d guides", len(got["AGENTS.md"]), len(got["src/AGENTS.md"]), len(got))
	}
}
