package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// prepared is how many images were made, which is how often the prepare
// command passed.
func (f *guestFixture) prepared() int { return f.docker.count("commit") }

// opened is an open draft of another conversation.
func (f *guestFixture) opened(scope string) checkpoint {
	f.t.Helper()
	return openGoal(f.t, f.worktreeFixture, scope).checkpoint
}

func (f *guestFixture) close(scope string, cp checkpoint) {
	f.t.Helper()
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		f.t.Fatal(err)
	}
}

func TestPreparationPolicy(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		p     preparation
		scope string
		ok    bool
	}{
		"a command alone":              {preparation{Command: "make deps"}, ".", true},
		"everything":                   {preparation{Command: "make deps", Inputs: []string{"go.sum", "web"}, Exclude: []string{"media/raw"}, Start: "service up", Minutes: 180}, "src", true},
		"no command":                   {preparation{}, ".", false},
		"a long command":               {preparation{Command: strings.Repeat("a", 8<<10+1)}, ".", false},
		"a long start command":         {preparation{Command: "true", Start: strings.Repeat("a", 4<<10+1)}, ".", false},
		"more than three hours":        {preparation{Command: "true", Minutes: 181}, ".", false},
		"a negative time":              {preparation{Command: "true", Minutes: -1}, ".", false},
		"an input outside":             {preparation{Command: "true", Inputs: []string{"../go.sum"}}, ".", false},
		"an absolute folder":           {preparation{Command: "true", Exclude: []string{"/media"}}, ".", false},
		"a pattern":                    {preparation{Command: "true", Exclude: []string{"media*"}}, ".", false},
		"the folder that drafts edit":  {preparation{Command: "true", Exclude: []string{"src"}}, "src", false},
		"a folder above it":            {preparation{Command: "true", Exclude: []string{"src"}}, "src/app", false},
		"a folder with a similar name": {preparation{Command: "true", Exclude: []string{"src"}}, "src2", true},
		"too many folders":             {preparation{Command: "true", Exclude: slices.Repeat([]string{"a"}, 17)}, ".", false},
		"too many inputs":              {preparation{Command: "true", Inputs: slices.Repeat([]string{"a"}, 65)}, ".", false},
		"a network":                    {preparation{Command: "true", Network: "filtered_egress-1.2"}, ".", true},
		"no network":                   {preparation{Command: "true", Network: "none"}, ".", true},
		"the host's network":           {preparation{Command: "true", Network: "host"}, ".", false},
		"a container's network":        {preparation{Command: "true", Network: "container:db"}, ".", false},
		"a network with a flag":        {preparation{Command: "true", Network: "-x"}, ".", false},
	} {
		if err := c.p.validate(c.scope); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := (&preparation{}).limit(); got != 30*time.Minute {
		t.Errorf("a preparation without a limit has %s", got)
	}
	// The worker refuses at its start what it could never prepare.
	f := newWorktreeFixture(t, true, ".")
	for want, change := range map[string]func(*worktreeConfig){
		"prepare takes a command": func(c *worktreeConfig) { c.Prepare = &preparation{} },
		"prepare requires Docker": func(c *worktreeConfig) {
			c.Prepare = &preparation{Command: "true"}
			c.Actor = &actorConfig{CLI: "/bin/true", TokenFile: "/private/api-token", Space: "builds", Context: "kind-kind", Template: "go", Image: f.image}
		},
	} {
		c := *f.store.config.Worktree
		change(&c)
		if err := c.validate(f.store.config, f.image); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the worker starts with %+v: %v", c.Prepare, err)
		}
	}
}

// What an image holds is no part of a draft. A new prepare command must not
// orphan the drafts that are open.
func TestPreparationIsNoPartOfADraft(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "src/app.go", "package src // next\n")
	before := projectDigest(f.store.config, f.image)
	f.configure(func(cfg *project) {
		cfg.Worktree.Prepare = &preparation{Command: "mkdir -p cache && echo other > cache/tools", Exclude: []string{"media"}, Minutes: 5}
	})
	if projectDigest(f.store.config, f.image) != before {
		t.Fatal("another prepare command makes another project")
	}
	f.look()
	if got := f.must(scope, &cp, "cat cache/tools; git status --porcelain"); got != "other\nM  src/app.go\n" {
		t.Fatalf("the draft continued as %q", got)
	}
	// An image serves what it was prepared from, down to the folders it lacks.
	f.configure(func(cfg *project) { cfg.Worktree.Prepare.Exclude = nil })
	f.look()
	if got := f.prepared(); got != 3 {
		t.Fatalf("other excluded folders gave %d images", got)
	}
	f.configure(func(cfg *project) { cfg.Worktree.Prepare = nil })
	if projectDigest(f.store.config, f.image) != before {
		t.Fatal("a project without a prepare command is another one")
	}

	resolve := func(prepare *preparation) project {
		t.Helper()
		cfg, _, err := workspaceCatalog{
			Environments: map[string]workerEnvironment{"go": {Image: f.image, Realm: "personal", Repositories: []string{"team/project"}}},
			Repositories: map[string]repositoryProfile{"team/project": {
				Realm: "personal", Base: "main", Scope: ".", Check: "true", Setup: "Go", Instructions: "Read the guide", Review: "Read the output",
				Environments: []string{"go"}, Prepare: prepare,
			}},
			Bindings: map[string]workerBinding{"project": {Environment: "go", Repository: "team/project", Directory: "/work", Mirror: "/mirror.git", TokenFile: "/token", Exec: true}},
		}.resolve("personal", "project")
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	plain, with := resolve(nil), resolve(&preparation{Command: "make deps"})
	if with.Worktree.Prepare == nil || with.binding != plain.binding || projectDigest(with, f.image) != projectDigest(plain, f.image) {
		t.Fatalf("a prepare command in the catalog makes another project: %+v", with.Worktree)
	}
}

// What a preparation leaves untracked stays and is no part of a draft, and what
// Git tracks comes from the repository, on every runtime.
func TestPreparationKeepsWhatItLeft(t *testing.T) {
	t.Parallel()
	const command = `mkdir -p .venv/bin 'odd [x]*?\y ' src/made data empty
echo 'echo tool' > .venv/bin/tool; echo odd > 'odd [x]*?\y /file'; echo made > src/made/file; echo local > "$(printf 'new\nline ')"
echo data > data/file; git init -q nested; echo other > nested/file
mkdir -p asked; echo asked > asked/file; echo '// setup' >> src/app.go; git add src/made`
	const look = `sh .venv/bin/tool; cat 'odd [x]*?\y /file' src/made/file "$(printf 'new\nline ')" data/file nested/file; ls -d empty; ls asked 2>&1 | wc -l | tr -d ' '; git status --porcelain`
	const found = "tool\nodd\nmade\nlocal\ndata\nother\nempty\n1\n"
	const undone = "The setup changed files that Git tracks. They are again as they are on the branch: src/app.go. " +
		"The setup made files that the repository's .gitignore asks Git to see. They were removed: asked/."
	for name, fixture := range map[string]func(*testing.T, preparation) *guestFixture{
		"docker":         func(t *testing.T, p preparation) *guestFixture { return newGuestFixture(t, ".", p) },
		"host":           func(t *testing.T, p preparation) *guestFixture { f, _ := newHostFixture(t, p); return f },
		"agentsubstrate": func(t *testing.T, p preparation) *guestFixture { return newActorFixture(t, p) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := fixture(t, preparation{Command: command})
			f.baseSHA = f.commit(map[string]string{".gitignore": "/cache/\n!/asked/\n", "src/check.sh": "sh .venv/bin/tool && test ! -e .venv/more && git status --porcelain\n"})
			scope := strings.Repeat("a", 64)
			cp := f.ready(scope)
			if s := f.status(scope).Prepared; !s.Ready || s.Note != undone {
				t.Fatalf("the preparation says %+v", s)
			}
			if got := f.must(scope, &cp, look); got != found {
				t.Fatalf("a command found:\n%s", got)
			}
			// Nothing in there is a change, whatever the command does to Git's
			// settings.
			if code, out := f.run(scope, &cp, "echo more > .venv/more; echo > .git/info/exclude; echo '// next' >> src/app.go", true); code != 0 || out != "[sandbox] Taken into the draft: src/app.go.\n" {
				t.Fatalf("keep answered %d %q", code, out)
			}
			if got := f.must(scope, &cp, look); got != found+"M  src/app.go\n" {
				t.Fatalf("after a change a command found:\n%s", got)
			}
			// A file that a draft adds in there is a part of it, like any other.
			cp = f.edit(scope, cp, ".venv/bin/tool", "echo mine\n")
			if got := f.must(scope, &cp, "sh .venv/bin/tool; git status --porcelain"); got != "mine\nA  .venv/bin/tool\nM  src/app.go\n" {
				t.Fatalf("after a new file a command found:\n%s", got)
			}
			if code, out := f.run(scope, &cp, "echo 'echo yours' > .venv/bin/tool", true); code != 0 || out != "[sandbox] Taken into the draft: .venv/bin/tool.\n" {
				t.Fatalf("a change of it answered %d %q", code, out)
			}
			cp = f.check(scope, cp)
			if w, err := f.store.load(scope); err != nil || w.LastCheck == nil || w.LastCheck.ExitCode != 0 || w.LastCheck.Output != "yours\nA  .venv/bin/tool\nM  src/app.go\n" {
				t.Fatalf("the check answered %+v, %v", w.LastCheck, err)
			}
			// The base moves on, and has what the setup had made.
			f.commit(map[string]string{"src/made/file": "tracked\n", "data": "a file\n"})
			f.look()
			next := strings.Repeat("b", 64)
			cp = f.opened(next)
			if got := f.must(next, &cp, "sh .venv/bin/tool; cat src/made/file data; git status --porcelain"); got != "tool\ntracked\na file\n" {
				t.Fatalf("on the next base a command found:\n%s", got)
			}
		})
	}
}

func TestPreparedImageFollowsTheBase(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; cat deps.lock >> cache/tools 2>/dev/null || true", Inputs: []string{"deps.lock", "no/such/file"}})
	f.store.config.draftLifetime = 72 * time.Hour
	scope := strings.Repeat("a", 64)
	cp := f.opened(scope)

	// A command that has nothing to run in is refused before it counts.
	const early = "The worker has yet to look at the base branch. Allow it a minute."
	if s := f.status(scope).Prepared; s == nil || s.Ready || !strings.HasPrefix(s.Note, early) {
		t.Fatalf("status before the first look: %+v", s)
	}
	for _, tool := range []string{"workspace_exec", "workspace_check"} {
		command := "true"
		if tool == "workspace_check" {
			command = f.store.config.Check
		}
		if _, err := f.call(scope, tool, workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command, Image: f.image}); err == nil || !strings.HasPrefix(err.Error(), early) {
			t.Fatalf("%s before the first look: %v", tool, err)
		}
	}
	if w, err := f.store.load(scope); err != nil || w.Executions != 0 || w.Checks != 0 || w.Revision != cp.Revision {
		t.Fatalf("a refused call was counted: %+v, %v", w.checkpoint, err)
	}

	f.look()
	first := f.status(scope).Prepared
	if first == nil || !first.Ready || first.Commit != f.baseSHA || first.At == nil || !first.At.Equal(f.now.Truncate(time.Second)) || first.Note != "" {
		t.Fatalf("status with an image: %+v", first)
	}
	// The same base needs no other image, however old it gets.
	f.now = f.now.Add(25 * time.Hour)
	f.look()
	if got := f.prepared(); got != 1 {
		t.Fatalf("one base gave %d images", got)
	}
	// Neither do other files, until the image is a day old.
	f.now = f.now.Add(-24 * time.Hour)
	f.commit(map[string]string{"src/other.go": "package src\n"})
	f.look()
	if got := f.prepared(); got != 1 {
		t.Fatalf("a commit on the base gave image %d within a day", got)
	}
	f.now = f.now.Add(23 * time.Hour)
	f.look()
	if got := f.prepared(); got != 2 {
		t.Fatalf("a day later there are %d images", got)
	}
	if len(f.docker.images) != 2 { // The environment's own and the newest.
		t.Fatalf("the image that was replaced is still there: %d", len(f.docker.images))
	}
	// Another input calls for an image at once.
	f.commit(map[string]string{"deps.lock": "one\n"})
	f.look()
	if got := f.prepared(); got != 3 {
		t.Fatalf("another input gave %d images", got)
	}

	other := strings.Repeat("b", 64)
	next := f.opened(other)
	if got := f.must(other, &next, "cat cache/tools"); got != "ready\none\n" {
		t.Fatalf("a new draft has the tools %q", got)
	}
	// And so does another image of the environment.
	f.docker.images["sha256:"+strings.Repeat("d", 64)] = f.docker.images[f.image]
	f.image = "sha256:" + strings.Repeat("d", 64)
	f.restart()
	f.look()
	if got := f.prepared(); got != 4 {
		t.Fatalf("another environment gave %d images", got)
	}
}

// The base goes on while an image serves. A draft on the newer base has its
// whole history, whatever was committed between.
func TestPreparedCommandSeesTheNewerBase(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.look()
	f.commit(map[string]string{"src/app.go": "package src // one\n"})
	f.baseSHA = f.commit(map[string]string{"src/app.go": "package src // two\n", "src/new.go": "package src\n"})
	scope := strings.Repeat("a", 64)
	cp := f.opened(scope)
	if s := f.status(scope).Prepared; s == nil || !s.Ready || s.Commit == f.baseSHA || s.Note != "" {
		t.Fatalf("the image's commit is not the draft's base, but fits: %+v", s)
	}
	got := f.must(scope, &cp, "git rev-parse HEAD; git status --porcelain; cat src/app.go cache/tools; git log --format=%s -p -- src/app.go | grep '^[-+]package'")
	want := f.baseSHA + "\npackage src // two\nready\n-package src // one\n+package src // two\n-package src\n+package src // one\n+package src\n"
	if got != want {
		t.Fatalf("the checkout on the newer base:\n%s\nwant:\n%s", got, want)
	}

	// The base branch may also be rewritten.
	runTestGit(t, f.remote, "reset", "--hard", "HEAD~2")
	runTestGit(t, f.remote, "commit", "--amend", "-m", "Rewritten")
	f.baseSHA = f.commit(map[string]string{"src/app.go": "package src // rewritten\n"})
	other := strings.Repeat("b", 64)
	next := f.opened(other)
	const look = "git rev-parse HEAD origin/main; git status --porcelain; cat src/app.go; ls src"
	want = f.baseSHA + "\n" + f.baseSHA + "\npackage src // rewritten\napp.go\ncheck.sh\nrun.sh\n"
	if got := f.must(other, &next, look); got != want {
		t.Fatalf("the checkout on a rewritten base:\n%s", got)
	}
	// Some day Git forgets the commit that the image was made from.
	f.close(scope, cp)
	mirror := f.store.config.Worktree.Mirror
	runTestGit(t, mirror, "worktree", "prune")
	runTestGit(t, mirror, "reflog", "expire", "--expire=now", "--all")
	runTestGit(t, mirror, "gc", "--quiet", "--prune=now")
	if out, err := exec.CommandContext(t.Context(), "git", "-C", mirror, "cat-file", "-e", f.store.guests.images[0].commit).CombinedOutput(); err == nil {
		t.Fatalf("the mirror still has the image's commit %s", out)
	}
	if got := f.must(other, &next, look); got != want {
		t.Fatalf("the checkout without the image's commit:\n%s", got)
	}
}

func TestPreparationSaysHowItEnded(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		minutes, code int
		took          time.Duration
		want          string
	}{
		{1, 7, time.Minute, "ended with exit code 7"},
		{1, 137, time.Minute, "did not end within 1 minute and was stopped. Give it more time in the repository's settings, or look at what it waits for"},
		{0, 137, 30 * time.Minute, "did not end within 30 minutes and was stopped. Give it more time in the repository's settings, or look at what it waits for"},
		{0, 137, time.Minute, "was killed, most likely for using more than 4g of memory. Give it more memory, or let it do less at once"},
	} {
		if got := (&preparation{Minutes: tc.minutes}).ended(tc.code, tc.took, "4g"); got != tc.want {
			t.Errorf("exit code %d after %s of %d minutes %q, want %q", tc.code, tc.took, tc.minutes, got, tc.want)
		}
	}
}

func TestPreparationThatFails(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: "echo fetching; echo no such package >&2; exit 7", Inputs: []string{"deps.lock"}})
	scope := strings.Repeat("a", 64)
	cp := f.opened(scope)
	try := func() error { return f.store.guests.update(t.Context(), true) }
	err := try()
	if err == nil || err.Error() != "the prepare command ended with exit code 7: fetching\nno such package" {
		t.Fatalf("a prepare command that fails: %v", err)
	}
	if names := f.docker.names(); len(names) != 0 || f.prepared() != 0 {
		t.Fatalf("a failed preparation left %v and %d images", names, f.prepared())
	}
	note := f.status(scope).Prepared.Note
	if want := "The sandbox could not be prepared at " + f.now.Format("15:04 MST") + ", and the worker tries again after " + f.now.Add(15*time.Minute).Format("15:04 MST") +
		". Tell the owner. The error was: the prepare command ended with exit code 7: fetching\nno such package."; !strings.HasPrefix(note, want) {
		t.Fatalf("the status says %q, want %q", note, want)
	}
	// The wait doubles after each failure, up to six hours.
	runs := func() int { return f.docker.count("run") }
	for i, wait := range []time.Duration{15, 30, 60, 120, 240, 360, 360} {
		before := runs()
		f.now = f.now.Add(wait*time.Minute - time.Second)
		if err := try(); err != nil || runs() != before {
			t.Fatalf("try %d came before %d minutes: %v", i+2, wait, err)
		}
		f.now = f.now.Add(time.Second)
		if err := try(); err == nil || runs() != before+1 {
			t.Fatalf("try %d did not come after %d minutes: %v", i+2, wait, err)
		}
	}
	// Other inputs may work, so they are tried at once, and their failure
	// waits for a quarter of an hour again.
	f.commit(map[string]string{"deps.lock": "one\n"})
	before := runs()
	if err := try(); err == nil || runs() != before+1 {
		t.Fatalf("other inputs waited: %v", err)
	}
	f.now = f.now.Add(15*time.Minute - time.Second)
	if err := try(); err != nil || runs() != before+1 {
		t.Fatalf("their failure did not wait: %v", err)
	}
	f.now = f.now.Add(time.Second)
	if err := try(); err == nil || runs() != before+2 {
		t.Fatalf("their failure waited longer than the first of its kind: %v", err)
	}
	f.store.guests.profile().Command = preparedTools
	if err := try(); err != nil || f.prepared() != 1 {
		t.Fatalf("a preparation that works again: %v", err)
	}
	if s := f.status(scope).Prepared; !s.Ready || !strings.HasSuffix(s.Note, "this draft's base or the environment's settings ask for others. If a command lacks something, refresh the draft to the current base.") {
		t.Fatalf("a draft on an older base reads %+v", s)
	}
	if got := f.must(scope, &cp, "cat cache/tools"); !strings.HasPrefix(got, "ready\n[sandbox] The tools and dependencies here were prepared for commit ") {
		t.Fatalf("the command found %q", got)
	}
	if f.store.guests.failed != (preparationFailure{}) {
		t.Fatalf("a failure outlived the success: %+v", f.store.guests.failed)
	}
}

// While the image for a base is missing, a draft uses the newest there is, and
// every answer says so.
func TestPreparedImageStandsIn(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; test ! -e deps.lock", Inputs: []string{"deps.lock"}})
	f.look()
	first := f.baseSHA
	f.commit(map[string]string{"deps.lock": "one\n"})
	if err := f.store.guests.update(t.Context(), true); err == nil {
		t.Fatal("the second preparation passed")
	}
	scope := strings.Repeat("a", 64)
	cp := f.opened(scope)
	want := "The tools and dependencies here were prepared for commit " + first[:12] + ", and this draft's base or the environment's settings ask for others. The sandbox could not be prepared at "
	if s := f.status(scope).Prepared; !s.Ready || s.Commit != first || !strings.HasPrefix(s.Note, want) {
		t.Fatalf("the status hides the older image: %+v", s)
	}
	if code, out := f.run(scope, &cp, "cat cache/tools deps.lock", false); code != 0 || !strings.HasPrefix(out, "ready\none\n[sandbox] "+want) {
		t.Fatalf("the answer hides the older image: %d %q", code, out)
	}
}

// A draft keeps the image that its base asks for until it ends.
func TestPreparedImageStaysForADraft(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; cat deps.lock >> cache/tools", Inputs: []string{"deps.lock"}})
	f.commit(map[string]string{"deps.lock": "one\n"})
	scope, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "echo built > cache/output")
	f.commit(map[string]string{"deps.lock": "two\n"})
	next := f.ready(other)
	if got := f.must(other, &next, "cat cache/tools"); got != "ready\ntwo\n" {
		t.Fatalf("the new draft has the tools %q", got)
	}
	if got := f.must(scope, &cp, "cat cache/tools cache/output deps.lock"); got != "ready\none\nbuilt\none\n" {
		t.Fatalf("the older draft has the tools %q", got)
	}
	f.store.guests.tidy(t.Context())
	if len(f.docker.names()) != 2 || len(f.docker.images) != 3 {
		t.Fatalf("a draft lost its sandbox: %v and %d images", f.docker.names(), len(f.docker.images))
	}
	f.close(scope, cp)
	f.store.guests.tidy(t.Context())
	if names := f.docker.names(); len(names) != 1 || names[0] != f.store.guests.name(other) || len(f.docker.images) != 2 {
		t.Fatalf("an ended draft kept its sandbox: %v and %d images", names, len(f.docker.images))
	}
}

// Two images at most stay, and only drafts that still live keep the older one.
func TestPreparedImagesAreFew(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; cat deps.lock >> cache/tools", Inputs: []string{"deps.lock"}})
	scopes, points := make([]string, 3), make([]checkpoint, 3)
	for i, word := range []string{"one", "two", "three"} {
		f.commit(map[string]string{"deps.lock": word + "\n"})
		scopes[i] = strings.Repeat(string(rune('a'+i)), 64)
		points[i] = f.ready(scopes[i])
	}
	if images := f.store.guests.images; len(images) != 2 || len(f.docker.images) != 3 {
		t.Fatalf("drafts on three bases keep the images %+v", images)
	}
	if got := f.must(scopes[1], &points[1], "cat cache/tools"); got != "ready\ntwo\n" {
		t.Fatalf("the second draft has the tools %q", got)
	}
	// The first draft goes on in the newest image, and hears of it.
	if got := f.must(scopes[0], &points[0], "cat cache/tools"); !strings.HasPrefix(got, "ready\nthree\n[sandbox] The tools and dependencies here were prepared for commit ") {
		t.Fatalf("the first draft has the tools %q", got)
	}
	// A draft that ended by itself is no reason to keep anything.
	f.now = points[1].ExpiresAt.Add(time.Minute)
	f.store.guests.tidy(t.Context())
	if images := f.store.guests.images; len(images) != 1 || len(f.docker.names()) != 0 {
		t.Fatalf("expired drafts keep the images %+v and the containers %v", images, f.docker.names())
	}
}

// A mirror may hold no more than the newest commit. The checkout then has the
// history that the mirror has, and no command trips over what is missing.
func TestPreparedCheckoutOfAShallowMirror(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.startOver()
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.ready(scope), "src/app.go", "package src // next\n")
	const look = "git rev-list --count HEAD; git status --porcelain; git fsck --connectivity-only --no-dangling 2>&1; git log -1 --format=%s"
	if got := f.must(scope, &cp, look); got != "1\nM  src/app.go\nAdd files\n" {
		t.Fatalf("a checkout of one commit: %q", got)
	}
	// What came to the base since is there, up to the same end.
	f.commit(map[string]string{"src/new.go": "package src\n"})
	other := strings.Repeat("b", 64)
	next := f.edit(other, f.opened(other), "src/app.go", "package src // other\n")
	if got := f.must(other, &next, look); got != "2\nM  src/app.go\nAdd files\n" {
		t.Fatalf("a checkout of two commits: %q", got)
	}
	// The mirror may get its history later. The containers go on, and the next
	// image has all of it.
	runTestGit(t, f.mirror, "fetch", "-q", "--unshallow", "origin")
	if got := f.must(scope, &cp, look); got != "1\nM  src/app.go\nAdd files\n" {
		t.Fatalf("an older checkout after the history came: %q", got)
	}
	f.store.guests.profile().Command = "mkdir -p cache && echo second > cache/tools"
	f.look()
	if got := f.must(other, &next, look+"; cat cache/tools"); got != "3\nM  src/app.go\nAdd files\nsecond\n" {
		t.Fatalf("a checkout with the whole history: %q", got)
	}
	// Each end is an argument of a command, so there is a limit to them.
	for n, fine := range map[int]bool{maxHistoryEnds: true, maxHistoryEnds + 1: false} {
		if err := os.WriteFile(filepath.Join(f.mirror, "shallow"), []byte(strings.Repeat(f.baseSHA+"\n", n)), 0o600); err != nil {
			t.Fatal(err)
		}
		if ends, err := f.store.guests.historyEnds(); fine != (err == nil) || fine && len(ends) != n {
			t.Fatalf("a history with %d ends: %d, %v", n, len(ends), err)
		}
	}
}

// startOver makes the mirror again, with nothing but the newest commit.
func (f *guestFixture) startOver() {
	f.t.Helper()
	if err := os.RemoveAll(f.mirror); err != nil {
		f.t.Fatal(err)
	}
	runTestGit(f.t, f.dir, "clone", "-q", "--bare", "--depth=1", "file://"+f.remote, f.mirror)
	runTestGit(f.t, f.mirror, "remote", "set-url", "origin", f.remote)
	f.restart()
}

// An operator may start the mirror over. It then lacks the commit of the image,
// and what comes before its own newest one.
func TestPreparedCheckoutOfAMirrorThatStartedOver(t *testing.T) {
	t.Parallel()
	for name, shallow := range map[string]bool{"with its history before": false, "without": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newGuestFixture(t, ".", preparation{Command: preparedTools})
			if shallow {
				f.startOver()
			}
			f.look()
			f.baseSHA = f.commit(map[string]string{"src/new.go": "package src\n"})
			f.startOver()
			scope := strings.Repeat("a", 64)
			cp := f.edit(scope, f.opened(scope), "src/app.go", "package src // next\n")
			const look = "git rev-list --count HEAD; git status --porcelain; git fsck --connectivity-only --no-dangling 2>&1; cat src/new.go cache/tools"
			if got := f.must(scope, &cp, look); got != "1\nM  src/app.go\npackage src\nready\n" {
				t.Fatalf("the checkout: %q", got)
			}
		})
	}
}

func TestPreparedExcludedFolders(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; test ! -e media/raw && test -f media/index.txt", Exclude: []string{"media/raw", "old"}})
	f.commit(map[string]string{
		"media/raw/film.txt": "a long film\n", "media/index.txt": "index\n", "old/app.txt": "old\n",
		// One content in both places: Git lists it once, by either path.
		"media/raw/shared.txt": "shared\n", "z/shared.txt": "shared\n",
	})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	if s := f.status(scope).Prepared; !slices.Equal(s.Excluded, []string{"media/raw", "old"}) {
		t.Fatalf("the status hides what was left out: %+v", s)
	}
	cp = f.edit(scope, cp, "src/app.go", "package src // next\n")
	got := f.must(scope, &cp, "git status --porcelain; ls media; test ! -e old; cat z/shared.txt; git ls-files | grep -c -e '^media/raw' -e '^old'")
	if got != "M  src/app.go\nindex.txt\nshared\n3\n" {
		t.Fatalf("the checkout without the folders: %q", got)
	}
	// What was left out never came into the container at all.
	if code, out := f.run(scope, &cp, "git cat-file -p HEAD:media/raw/film.txt", false); code == 0 || strings.Contains(out, "a long film") {
		t.Fatalf("an excluded file reached the sandbox: %d %q", code, out)
	}
	// A command that keeps its changes does not delete them.
	if code, out := f.run(scope, &cp, "echo '// more' >> src/app.go; git add --all", true); code != 0 || !strings.Contains(out, "Taken into the draft: src/app.go.") {
		t.Fatalf("keep answered %d %q", code, out)
	}
	if d := f.delta(scope); len(d.Changed) != 1 || len(d.Deleted) != 0 {
		t.Fatalf("the draft lost what was left out: %v, %v", d.Changed, d.Deleted)
	}
	// Nothing would check a change in there.
	if code, out := f.run(scope, &cp, "mkdir -p media/raw && echo new > media/raw/new.txt", true); code != 0 ||
		!strings.Contains(out, "Nothing was taken into the draft: media/raw/new.txt is in a folder that the sandbox leaves out, so no check would cover it.") {
		t.Fatalf("a new file in an excluded folder: %d %q", code, out)
	}
	for _, name := range []string{"media/raw/film.txt", "media/raw/new.txt"} {
		if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Content: strPtr("x\n")}); err == nil || !strings.Contains(err.Error(), "leaves this folder out") {
			t.Fatalf("an edit of %s: %v", name, err)
		}
	}
	cp = f.edit(scope, cp, "media/raw.txt", "beside it\n")
	// Changes in an excluded folder on the base do not matter, and a file that
	// leaves it arrives.
	f.commit(map[string]string{"old/app.txt": "older\n", "y/film.txt": "a long film\n"})
	other := strings.Repeat("b", 64)
	next := f.opened(other)
	if got := f.must(other, &next, "git status --porcelain; cat y/film.txt; test ! -e old"); got != "a long film\n" {
		t.Fatalf("the checkout on a newer base: %q", got)
	}
}

// A folder can be left out after a draft was edited in there.
func TestPreparedCheckOfAnEditItCannotSee(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.commit(map[string]string{"media/film.txt": "a film\n", "media/index.txt": "index\n"})
	scopes := []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}
	first := f.edit(scopes[0], f.ready(scopes[0]), "media/film.txt", "another film\n")
	second := f.opened(scopes[1])
	raw, err := f.call(scopes[1], "workspace_edit", workspaceArgs{Task: second.Task, Revision: second.Revision, Path: "media/index.txt", Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	second = raw.(checkpoint)
	f.configure(func(cfg *project) { cfg.Worktree.Prepare.Exclude = []string{"media"} })
	f.look()
	for i, c := range []struct {
		cp   checkpoint
		name string
	}{{first, "media/film.txt"}, {second, "media/index.txt"}} {
		_, err := f.call(scopes[i], "workspace_check", workspaceArgs{Task: c.cp.Task, Revision: c.cp.Revision, Command: f.store.config.Check, Image: f.image})
		if err == nil || !strings.HasPrefix(err.Error(), "the sandbox leaves out "+c.name+", so no check covers its edit.") {
			t.Fatalf("a check of %s: %v", c.name, err)
		}
		if w, err := f.store.load(scopes[i]); err != nil || w.Verified {
			t.Fatalf("the draft counts as verified: %+v, %v", w.checkpoint, err)
		}
	}
	if d := f.delta(scopes[0]); string(d.Changed["media/film.txt"].Data) != "another film\n" {
		t.Fatalf("the draft lost its edit: %+v", d)
	}
}

// Docker holds all there is to know, so a restart costs no preparation.
func TestPreparedImagesOutliveTheWorker(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	half := filepath.Join(f.stateDir, runPrefix+"half")
	if err := os.MkdirAll(half, 0o700); err != nil {
		t.Fatal(err)
	}
	// Another worker on this host has images and containers of its own.
	f.docker.images["sha256:"+strings.Repeat("d", 64)] = &fakeGuest{labels: map[string]string{guestWorkerLabel: "other"}}
	f.docker.containers["substrate-other-a"] = &fakeGuest{labels: map[string]string{guestWorkerLabel: "other"}}
	// An image that says nothing of itself is not used.
	f.docker.images["sha256:"+strings.Repeat("e", 64)] = &fakeGuest{labels: map[string]string{guestWorkerLabel: f.store.guests.id}}

	f.restart()
	if images := f.store.guests.images; len(images) != 1 || images[0].commit != f.baseSHA {
		t.Errorf("after a restart the worker knows the images %+v", images)
	}
	if _, err := os.Stat(half); err == nil {
		t.Error("a half-made pack outlived the restart")
	}
	if names := f.docker.names(); !slices.Equal(names, []string{"substrate-other-a"}) {
		t.Errorf("after a restart there are the containers %v", names)
	}
	f.look()
	if got := f.prepared(); got != 1 {
		t.Errorf("a restart prepared image %d", got)
	}
	if got := f.must(scope, &cp, "cat cache/tools"); got != "ready\n" {
		t.Errorf("after a restart the command found %q", got)
	}
	if f.docker.images["sha256:"+strings.Repeat("d", 64)] == nil {
		t.Error("another worker's image is gone")
	}
}

func TestPreparedContainersAreTidied(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.store.config.draftLifetime = 72 * time.Hour
	g := f.store.guests
	f.look()
	scopes, points := make([]string, 6), make([]checkpoint, 6)
	for i := range scopes {
		scopes[i] = strings.Repeat(string(rune('a'+i)), 64)
		points[i] = f.opened(scopes[i])
		f.now = f.now.Add(time.Minute)
		f.must(scopes[i], &points[i], "true")
	}
	has := func(want ...int) {
		t.Helper()
		var names []string
		for _, i := range want {
			names = append(names, g.name(scopes[i]))
		}
		if got := f.docker.names(); !slices.Equal(got, slices.Sorted(slices.Values(names))) {
			t.Fatalf("there are the containers %v, want %v", got, names)
		}
	}
	has(0, 1, 2, 3, 4, 5)
	// Nothing goes while a command runs.
	g.run <- struct{}{}
	g.tidy(t.Context())
	<-g.run
	has(0, 1, 2, 3, 4, 5)
	f.store.tend(t.Context())
	has(2, 3, 4, 5)
	// A draft that lost its container gets another one.
	f.must(scopes[0], &points[0], "true")
	g.tidy(t.Context())
	has(0, 3, 4, 5)
	f.close(scopes[4], points[4])
	g.tidy(t.Context())
	has(0, 3, 5)
	f.now = f.now.Add(guestIdle - time.Second)
	f.must(scopes[3], &points[3], "true")
	f.now = f.now.Add(time.Second)
	g.tidy(t.Context())
	has(3)
	if len(g.used) > 5 || !g.used[scopes[4]].IsZero() {
		t.Fatalf("an ended draft is still remembered: %v", g.used)
	}

	// A new image replaces the container of the older one: when the worker
	// tidies, or at the latest when the draft runs its next command.
	g.profile().Command = "mkdir -p cache && echo second > cache/tools"
	f.look()
	has()
	if len(f.docker.images) != 2 {
		t.Fatalf("there are %d images", len(f.docker.images))
	}
	if got := f.must(scopes[3], &points[3], "cat cache/tools"); got != "second\n" {
		t.Fatalf("the command found %q", got)
	}
	g.profile().Command = "mkdir -p cache && echo third > cache/tools"
	g.run <- struct{}{}
	f.look()
	<-g.run
	has(3)
	if got := f.must(scopes[3], &points[3], "cat cache/tools"); got != "third\n" {
		t.Fatalf("the command found %q in the older container", got)
	}
}

// A command that is over before the worker looks at the disk leaves it full.
// The draft must be saved then, and the next command must run.
func TestPreparedSandboxesMakeSpace(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	if look := newPreparedGuests(f.store).look; look > time.Second {
		t.Fatalf("the worker looks at the disk every %s", look)
	}
	// What containers hold is what fills the disk.
	var full atomic.Bool
	f.store.guests.look = time.Minute // A look while the command runs would stop it.
	f.store.guests.free = func(string) (uint64, error) {
		if full.Load() && len(f.docker.names()) > 0 {
			return guestFloor - 1, nil
		}
		full.Store(false)
		return 100 << 30, nil
	}
	scope, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	cp, second := f.ready(scope), f.ready(other)
	f.must(other, &second, "true")
	f.must(scope, &cp, "true")

	wrote := filepath.Join(t.TempDir(), "wrote")
	go func() {
		for ; t.Context().Err() == nil; time.Sleep(time.Millisecond) {
			if _, err := os.Stat(wrote); err == nil {
				full.Store(true)
				_ = os.Remove(wrote)
				return
			}
		}
	}()
	code, said := f.run(scope, &cp, "echo x >> src/app.go; touch "+wrote+"; while [ -e "+wrote+" ]; do sleep 0.01; done", true)
	if code != 0 || !strings.Contains(said, "The machine's disk was full at the end of this command. What it and earlier commands left in the sandboxes was removed, build output too. Run one that writes less.") {
		t.Fatalf("a quick command that fills the disk ended with %d and said %q", code, said)
	}
	if names := f.docker.names(); len(names) != 0 {
		t.Fatalf("on a full disk there still are %v", names)
	}
	if d := f.delta(scope); len(d.Changed) != 1 {
		t.Fatalf("the draft has %v", d.Changed)
	}

	// Something fills it while no command runs.
	f.must(scope, &cp, "true")
	full.Store(true)
	if code, said = f.run(scope, &cp, "true", false); code != 0 || !strings.Contains(said, "The machine's disk was full before this command, so what earlier commands left in the sandboxes was removed") {
		t.Fatalf("a command on a disk that was full ended with %d and said %q", code, said)
	}
	if _, said = f.run(scope, &cp, "true", false); strings.Contains(said, "disk") {
		t.Fatalf("the next one says it again: %q", said)
	}
	full.Store(true)
	f.close(scope, cp)
	if full.Load() || len(f.docker.names()) != 0 {
		t.Fatalf("closing a draft made no space: %v", f.docker.names())
	}
}

// What cannot be saved for want of space says so.
func TestUnsavedDraftSaysTheDiskIsFull(t *testing.T) {
	t.Parallel()
	if err := unsaved(&fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, "other"); !errors.Is(err, errUnsaved) {
		t.Errorf("a full disk gives %v", err)
	}
	if err := unsaved(&fs.PathError{Op: "write", Path: "x", Err: syscall.EACCES}, "other"); err.Error() != "other" {
		t.Errorf("a missing right gives %v", err)
	}
}

func TestPreparedSandboxesLeaveDiskSpace(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.free.Store(prepareFloor - 1)
	if err := f.store.guests.update(t.Context(), true); !errors.Is(err, errDisk) || f.docker.count("run") != 0 {
		t.Fatalf("prepared an image on a full disk: %v", err)
	}
	f.now = f.now.Add(15 * time.Minute)
	f.free.Store(prepareFloor)
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.free.Store(guestFloor - 1)
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}); !errors.Is(err, errDisk) || len(f.docker.names()) != 0 {
		t.Fatalf("ran a command on a full disk: %v", err)
	}
	cp.Revision++
	// A command that fills the disk is stopped, and gives nothing.
	f.free.Store(guestFloor)
	wrote := filepath.Join(t.TempDir(), "wrote")
	go func() {
		for ; t.Context().Err() == nil; time.Sleep(time.Millisecond) {
			if _, err := os.Stat(wrote); err == nil {
				f.free.Store(guestFloor - 1)
				return
			}
		}
	}()
	_, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "echo x >> src/app.go; touch " + wrote + "; sleep 20; touch " + wrote + ".out", Keep: true})
	if _, late := os.Stat(wrote + ".out"); !errors.Is(err, errDisk) || late == nil {
		t.Fatalf("a command that fills the disk: %v", err)
	}
	if d := f.delta(scope); len(d.Changed) != 0 {
		t.Fatalf("it changed the draft: %v", d.Changed)
	}
	name := f.store.guests.name(scope)
	if f.docker.containers[name] != nil {
		t.Fatal("what it wrote is still there")
	}
	cp.Revision++
	f.free.Store(100 << 30)

	// It can also fill while the draft or the base branch is being copied.
	f.looks.Store(2)
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}); !errors.Is(err, errDisk) {
		t.Fatalf("the disk filled before the command ran: %v", err)
	}
	cp.Revision++
	f.free.Store(100 << 30)
	f.store.guests.profile().Command += " # again"
	f.now = f.now.Add(time.Minute)
	f.looks.Store(2)
	if err := f.store.guests.update(t.Context(), true); !errors.Is(err, errDisk) {
		t.Fatalf("the disk filled before the preparation ran: %v", err)
	}
	f.free.Store(100 << 30)

	// Docker may keep its containers on another disk than the drafts.
	f.dockerFree.Store(guestFloor - 1)
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}); !errors.Is(err, errDisk) || !strings.Contains(err.Error(), "what commands left in the sandboxes was removed. Try once more") {
		t.Fatalf("ran a command on Docker's full disk: %v", err)
	}
	cp.Revision++
	f.dockerFree.Store(100 << 30)
	f.must(scope, &cp, "true")
	f.store.guests.profile().Command += " # changed"
	f.now = f.now.Add(time.Minute)
	f.dockerFree.Store(prepareFloor - 1)
	if err := f.store.guests.update(t.Context(), true); !errors.Is(err, errDisk) {
		t.Fatalf("prepared an image on Docker's full disk: %v", err)
	}
	// A resting container is not worth the space that a preparation needs.
	if f.docker.containers[name] == nil {
		t.Fatal("the container went before the worker tidied")
	}
	f.store.guests.tidy(t.Context())
	if names := f.docker.names(); len(names) != 0 {
		t.Fatalf("on a full disk there still are %v", names)
	}
	f.dockerFree.Store(prepareFloor)
	f.must(scope, &cp, "true")
	f.store.guests.tidy(t.Context())
	if names := f.docker.names(); !slices.Equal(names, []string{name}) {
		t.Fatalf("with enough space there are %v", names)
	}
}

// The prepare command has the network and nothing of a draft or of the host.
func TestPreparationRunsApart(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; git status --porcelain > cache/status; git rev-parse HEAD > cache/head; echo changed >> README.md; echo x > stray; sleep 5 &", Minutes: 7})
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.opened(scope), "src/app.go", "package src // private\n")
	f.look()
	var run []string
	for _, call := range f.docker.calls {
		if call[0] == "run" {
			run = call
		}
	}
	if !slices.Contains(run, "--network=bridge") || !slices.Contains(run, "--user=65532:65532") || !slices.Contains(run, "--cap-drop=ALL") || run[len(run)-1] != "1020" ||
		flagValues(run, "--name")[0] != f.store.guests.name(prepareScope) || strings.Contains(strings.Join(run, " "), f.dir) {
		t.Fatalf("the preparation ran as %q", run)
	}
	if names := f.docker.names(); len(names) != 0 {
		t.Fatalf("the preparation left %v", names)
	}
	// The image holds a clean checkout of the base, before any draft is synced.
	folder := filepath.Join(f.docker.images[f.store.guests.images[0].id].dir, "workspace")
	if raw, err := os.ReadFile(filepath.Join(folder, "README.md")); err != nil || strings.Contains(string(raw), "changed") {
		t.Fatalf("the image keeps what the command changed: %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "stray")); err != nil {
		t.Fatalf("the image lacks a file that the command left: %v", err)
	}
	other := strings.Repeat("b", 64)
	next := f.opened(other)
	if got := f.must(other, &next, "cat cache/status cache/head; git status --porcelain; cat src/app.go stray"); got != f.baseSHA+"\npackage src\n\nconst Version = \"v1\"\nx\n" {
		t.Fatalf("the image holds %q", got)
	}
	if got := f.must(scope, &cp, "cat src/app.go"); got != "package src // private\n" {
		t.Fatalf("the draft holds %q", got)
	}

	// Tidying leaves a preparation alone, and one that a killed worker left in
	// the way goes.
	left := f.store.guests.name(prepareScope)
	f.docker.containers[left] = &fakeGuest{dir: t.TempDir(), labels: map[string]string{guestWorkerLabel: f.store.guests.id, guestScopeLabel: prepareScope}}
	f.store.guests.profile().Command = "echo > cache/waits 2>/dev/null || mkdir cache; while test ! -e cache/go; do sleep 0.05; done; " + preparedTools
	done := make(chan error, 1)
	go func() { done <- f.store.guests.update(t.Context(), false) }()
	var c *fakeGuest
	running := func() bool {
		f.docker.mu.Lock()
		defer f.docker.mu.Unlock()
		c = f.docker.containers[left]
		return c != nil && c.running
	}
	waitFor(t, running)
	f.store.guests.tidy(t.Context())
	if !running() {
		t.Fatal("a tidy removed the container of a preparation")
	}
	// Until it is over the older image serves, and the answers say why.
	if s := f.status(scope).Prepared; !s.Ready || !strings.HasSuffix(s.Note, "The sandbox has been in preparation since "+f.now.Format("15:04 MST")+". Allow it 7 minutes.") {
		t.Fatalf("the status during a preparation: %+v", s)
	}
	waitFor(t, func() bool { return os.WriteFile(filepath.Join(c.dir, "workspace", "cache", "go"), nil, 0o600) == nil })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s := f.status(scope).Prepared; !s.Ready || s.Note != "" {
		t.Fatalf("the status after a preparation: %+v", s)
	}
}

// An operator can fence what the prepare command reaches.
func TestPreparationNetwork(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools, Network: "fenced"})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	var networks []string
	for _, call := range f.docker.calls {
		if call[0] == "run" {
			networks = append(networks, flagValues(call, "--network")...)
		}
	}
	if !slices.Equal(networks, []string{"fenced", "none"}) {
		t.Fatalf("the preparation and the draft have the networks %v", networks)
	}
}

// One preparation runs at a time over all the repositories of a worker, and one
// that the worker's own end cut short did not fail.
func TestPreparationsTakeTurnsAndStop(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools + "; touch cache/started; sleep 60"})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	preparationTurn <- struct{}{}
	g := f.store.guests
	go func() { done <- g.update(ctx, true) }()
	waitFor(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.waits && g.making.IsZero()
	})
	time.Sleep(200 * time.Millisecond)
	runs := f.docker.count("run")
	<-preparationTurn
	if runs != 0 {
		t.Error("a preparation did not wait for another one")
	}
	waitFor(t, func() bool {
		f.docker.mu.Lock()
		defer f.docker.mu.Unlock()
		c := f.docker.containers[g.name(prepareScope)]
		if c == nil {
			return false
		}
		_, err := os.Stat(filepath.Join(c.dir, "workspace", "cache", "started"))
		return err == nil
	})
	stop()
	if err := <-done; err == nil {
		t.Fatal("a preparation passed after its worker had ended")
	}
	if g.failed != (preparationFailure{}) || !g.making.IsZero() || len(f.docker.names()) != 0 {
		t.Fatalf("a preparation cut short left %+v, %v and %v", g.failed, g.making, f.docker.names())
	}
}

func TestPreparedLoopLooksAfterAFetch(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools, Inputs: []string{"deps.lock"}})
	g := f.store.guests
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.store.reap(ctx) }()
	waitFor(t, func() bool { return f.prepared() == 1 })
	// It fetched first: the base had moved since the mirror was made.
	waitFor(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return len(g.images) == 1 && g.images[0].commit == f.baseSHA
	})
	f.commit(map[string]string{"deps.lock": "one\n"})
	// Opening a draft fetches, and the loop looks again without waiting for
	// its next minute.
	scope := strings.Repeat("a", 64)
	cp := f.opened(scope)
	waitFor(t, func() bool { return f.prepared() == 2 })
	waitFor(t, func() bool { s := f.status(scope).Prepared; return s.Ready && s.Note == "" })
	if got := f.must(scope, &cp, "cat cache/tools"); got != "ready\n" {
		t.Fatalf("the command found %q", got)
	}
	cancel()
	<-done
}

// Docker may be away for a while. The worker says so, and comes back by itself.
func TestPreparedSandboxWithoutDocker(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.docker.refuse = func([]string) error { return errors.New("cannot connect to the Docker daemon") }
	if err := f.store.guests.update(t.Context(), true); !errors.Is(err, errSandbox) {
		t.Fatalf("a look without Docker: %v", err)
	}
	// The same call works once Docker is back, as nothing of this one is noted.
	for _, background := range []bool{false, true} {
		_, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true", Background: background})
		if err == nil || !strings.HasPrefix(err.Error(), "the command did not run, and the draft is kept as it is. ") || !strings.Contains(err.Error(), "Docker is installed, but it ") {
			t.Fatalf("a command without Docker: %v", err)
		}
	}
	if w, err := f.store.load(scope); err != nil || w.Revision != cp.Revision || w.Executions != 0 {
		t.Fatalf("a command that did not run left %+v, %v", w, err)
	}
	// A docker command that was killed has no exit code. It is not the draft's.
	f.docker.refuse = func(args []string) error {
		if slices.Contains(args, "/usr/bin/timeout") {
			return fakeExit(-1)
		}
		return nil
	}
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "true"}); !errors.Is(err, errSandbox) {
		t.Fatalf("a command whose docker call was killed: %v", err)
	}
	cp.Revision++
	f.docker.refuse = nil
	f.look()
	if got := f.must(scope, &cp, "cat cache/tools"); got != "ready\n" || f.prepared() != 1 {
		t.Fatalf("after Docker came back the command found %q in image %d", got, f.prepared())
	}
	// A container that could not be stopped is stopped before its next command.
	f.docker.refuse = func(args []string) error {
		if args[0] == "kill" {
			return errors.New("busy")
		}
		return nil
	}
	f.must(scope, &cp, "true")
	f.docker.refuse = nil
	before := f.docker.count("kill")
	f.must(scope, &cp, "true")
	if got := f.docker.count("kill") - before; got != 2 {
		t.Fatalf("the next command stopped the container %d times, want before and after it", got)
	}
}

func TestPreparedAnswerNamesTheImage(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.look()
	raw, err := json.Marshal(openGoal(t, f.worktreeFixture, strings.Repeat("a", 64)))
	if err != nil {
		t.Fatal(err)
	}
	var answer guestStatus
	if err := json.Unmarshal(raw, &answer); err != nil || answer.Prepared == nil || !answer.Prepared.Ready || answer.Prepared.Commit != f.baseSHA {
		t.Fatalf("workspace_open answered %s, %v", raw, err)
	}
}
