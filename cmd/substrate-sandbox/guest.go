package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
)

// Commands of a draft run in a container that has the repository as an
// ordinary checkout: a branch at the base commit with the draft staged. The
// container has no network and nothing of the host mounted, so the draft goes
// in as a Git pack over stdin, and what a command changed comes out the same way.

const (
	// The time that a call keeps after its command, to read what it changed
	// and to stop the container.
	guestGrace = 20 * time.Second
	startLimit = time.Minute

	maxChangeList  = 1 << 20
	maxHistoryEnds = 1 << 10
)

// guestInit makes an empty checkout in the working directory, for the
// repository at $1 without the folders that follow. Git treats a file that was
// left out as one that it could still fetch, so a command that needs it fails.
// The files of an image get other inodes in its copies, which must not make
// Git read every file again.
const guestInit = `set -eu
git init -q -b substrate/draft .
git config remote.origin.url "$1"
git config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'
git config gc.auto 0
git config maintenance.auto false
git config core.checkStat minimal
git config core.trustctime false
mkdir -p .git/info .git/substrate
shift
if [ $# -gt 0 ]; then
  git config core.repositoryformatversion 1
  git config extensions.partialClone origin
  git config remote.origin.promisor true
  git config remote.origin.partialclonefilter blob:none
  git config core.sparseCheckout true
  git config core.sparseCheckoutCone false
  echo '/*' > .git/info/sparse-checkout
  for folder; do echo "!/$folder/" >> .git/info/sparse-checkout; done
fi
cp .git/config .git/substrate/config
cp -R .git/info .git/substrate/info`

// guestSync brings the checkout to the draft $1 on base $2 of branch $3,
// whatever a command left behind, with a pack on stdin if $4 says so. The
// history ends at the commits that follow, where the mirror's does. Files that
// Git ignores stay, among them build output. The index is the last sync's, as
// a command can tell its own to overlook a file.
const guestSync = `set -eu
rm -rf .git/*.lock .git/substrate/*.lock .git/refs/heads/substrate/*.lock .git/refs/remotes/origin/*.lock \
  .git/rebase-merge .git/rebase-apply .git/sequencer .git/objects/pack/tmp_* .git/info
cp .git/substrate/config .git/config
cp -R .git/substrate/info .git/info
if [ -f .git/substrate/index ]; then cp -p .git/substrate/index .git/index; fi
if [ "$4" = pack ]; then git index-pack --stdin >/dev/null; fi
draft=$1 base=$2 branch=$3
shift 4
if [ $# -gt 0 ]; then
  touch .git/shallow
  printf '%s\n' "$@" | sort -u - .git/shallow > .git/substrate/shallow
  mv .git/substrate/shallow .git/shallow
fi
git update-ref "refs/remotes/origin/$branch" "$base"
git -c core.hooksPath=/dev/null checkout -q -f --detach "$draft"
git clean -ffdq
git update-ref refs/heads/substrate/draft "$base"
git symbolic-ref HEAD refs/heads/substrate/draft
cp -p .git/index .git/substrate/index`

// guestChanges lists what differs from the draft $1. It starts from the index
// of the last sync, since a command may have changed the checkout's own. The
// copies keep the index's time, by which Git tells a file that changed in the
// second of the checkout.
const guestChanges = `set -eu
cp -p .git/substrate/index .git/substrate/changed
export GIT_INDEX_FILE=.git/substrate/changed
git add --all --sparse
tree=$(git write-tree)
git diff-tree -r -z --no-renames --raw "$1" "$tree"`

const guestBlobs = `exec git cat-file --batch`

// guestStart runs the start command $1. A service that it leaves running can
// hold on to its output for good, so that goes to a file.
const guestStart = `code=0
/bin/sh -ec "$1" > .git/substrate/start 2>&1 < /dev/null || code=$?
tail -c 2048 .git/substrate/start
exit $code`

// agentShell runs an agent's command $1 the way people run theirs: in bash
// where the image has it, and on past a step that fails. The commands of the
// profile, the check among them, end at their first failure.
const agentShell = `if command -v bash >/dev/null; then exec bash -c "$1"; fi
exec /bin/sh -c "$1"`

type guestCall struct {
	scope      string
	draft      agentgithub.Delta
	command    string
	background bool
	// check runs the command in a new copy of the image, so that no earlier
	// command has a part in its result.
	check bool
	// keep reads the files that the command changed.
	keep bool
}

// draftChange is a file that a command left different from the draft. Its data
// is there only for a call that keeps changes.
type draftChange struct {
	name string
	mode string // Git's, 000000 for a file that is gone
	id   string
	data []byte
}

func (c draftChange) deleted() bool { return c.mode == "000000" }

// command runs one command over a draft.
func (g *preparedGuests) command(ctx context.Context, c guestCall) (out result, err error) {
	began, cfg := time.Now(), g.store.config.Worktree
	limit := time.Duration(cfg.foregroundTimeout()) * time.Second
	if c.background {
		limit = time.Duration(cfg.backgroundTimeout()) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, limit+guestGrace)
	defer cancel()
	select {
	case g.run <- struct{}{}:
		defer func() { <-g.run }()
	case <-ctx.Done():
		return result{}, ctx.Err()
	}
	image, stale, err := g.imageFor(ctx, c.draft.SHA)
	if err != nil {
		return result{}, err
	}
	if g.short(guestFloor) {
		return result{}, errDisk
	}
	ctx, stop := g.watchDisk(ctx)
	defer stop()
	defer stopReason(ctx, &err)

	name := g.name(checkScope)
	if c.check {
		defer g.cleanup(ctx, name, g.remove)
	} else {
		name = g.name(c.scope)
		defer g.cleanup(ctx, name, g.kill)
		g.mu.Lock()
		g.used[c.scope] = g.store.now()
		g.mu.Unlock()
	}
	draft, err := g.ready(ctx, name, image, c)
	if err != nil {
		return result{}, err
	}
	var said excerpt
	left, from := limit-time.Since(began), time.Now()
	if left < time.Second {
		return result{}, errors.New("getting the sandbox ready took all the time of this call. Run it again with background=true")
	}
	run := []string{agentShell, c.command}
	if c.check {
		run = run[1:]
	}
	code, err := g.shell(ctx, name, left, run[0], &said, run[1:]...)
	if err != nil {
		return result{}, err
	}
	out.ExitCode = code
	out.Output, out.Truncated = said.text()
	if code == 128+9 {
		switch {
		case time.Since(from) < left-time.Second:
			out.note("The command was killed, most likely for using more than " + cfg.memory() + " of memory. Do less at once.")
		case c.background:
			out.note(fmt.Sprintf("The command was stopped after %s. Do less at once.", left.Round(time.Second)))
		default:
			out.note(fmt.Sprintf("The command was stopped after %s. Do less at once, or pass background=true for up to %d minutes.", left.Round(time.Second), cfg.backgroundTimeout()/60))
		}
	}
	out.changes, err = g.changes(ctx, name, draft, c.keep && code == 0)
	switch {
	case ctx.Err() != nil:
		return result{}, context.Cause(ctx)
	case err != nil && code == 0 && (c.check || c.keep):
		return result{}, errors.New("what the command changed cannot be read, so its result does not count")
	case err != nil:
		out.note("What the command changed could not be read.")
	}
	if stale != "" {
		out.note(stale)
	}
	return out, nil
}

// ready puts the draft into a running container, runs the start command there
// and answers with the draft's commit. What an earlier command left can be in
// the way of the start command, which then gets a new container.
func (g *preparedGuests) ready(ctx context.Context, name string, image preparedImage, c guestCall) (string, error) {
	for {
		draft, again, err := g.place(ctx, name, image, c)
		if err != nil || g.profile().Start == "" {
			return draft, err
		}
		var said excerpt
		code, err := g.shell(ctx, name, startLimit, guestStart, &said, g.profile().Start)
		switch {
		case err != nil:
			return "", err
		case code == 0:
			return draft, nil
		case !again:
			return "", fmt.Errorf("the sandbox's start command ended with exit code %d. Tell the owner: %s", code, said.last(2<<10))
		}
		g.remove(ctx, name)
	}
}

// place puts the draft into a running container and answers with its commit,
// and whether an earlier command ran in there.
func (g *preparedGuests) place(ctx context.Context, name string, image preparedImage, c guestCall) (draft string, again bool, err error) {
	dir, err := os.MkdirTemp(g.store.config.Directory, runPrefix+"*")
	if err != nil {
		return "", false, errSandbox
	}
	defer func() { _ = os.RemoveAll(dir) }()
	repository, draft, err := g.commitDraft(ctx, dir, c.draft)
	if err != nil {
		return "", false, err
	}
	pack := filepath.Join(dir, "pack")
	if err := g.writePack(ctx, repository, draft, image.commit, pack); err != nil {
		return "", false, err
	}
	scope := checkScope
	if !c.check {
		scope = c.scope
		// A command may have left a checkout that Git cannot repair.
		if g.resume(ctx, name, image.id) && g.sync(ctx, name, pack, draft, c.draft.SHA) == nil {
			return draft, true, nil
		}
	}
	g.remove(ctx, name)
	// The container ends by itself if the worker does not end it.
	life := time.Duration(g.store.config.Worktree.backgroundTimeout())*time.Second + 10*time.Minute
	if err := g.create(ctx, name, scope, image.id, "none", life); err != nil {
		return "", false, err
	}
	return draft, false, g.sync(ctx, name, pack, draft, c.draft.SHA)
}

// commitDraft writes the draft as a commit on its base, into a repository in
// dir that borrows the mirror's objects. A draft without edits is its base.
func (g *preparedGuests) commitDraft(ctx context.Context, dir string, d agentgithub.Delta) (repository, commit string, err error) {
	failed := errors.New("cannot copy the draft for the sandbox")
	repository = filepath.Join(dir, "draft.git")
	if err := gitCmd(ctx, nil, "init", "-q", "--bare", "--template=", "--", repository).Run(); err != nil {
		return "", "", failed
	}
	objects := filepath.Join(repository, "objects", "info")
	if err := os.MkdirAll(objects, 0o700); err != nil {
		return "", "", failed
	}
	if err := os.WriteFile(filepath.Join(objects, "alternates"), []byte(filepath.Join(g.store.config.Worktree.Mirror, "objects")+"\n"), 0o600); err != nil {
		return "", "", failed
	}
	if ends, err := g.historyEnds(); err != nil {
		return "", "", failed
	} else if len(ends) > 0 {
		if err := os.WriteFile(filepath.Join(repository, "shallow"), []byte(strings.Join(ends, "\n")+"\n"), 0o600); err != nil {
			return "", "", failed
		}
	}
	if len(d.Changed) == 0 && len(d.Deleted) == 0 {
		return repository, d.SHA, nil
	}
	var in bytes.Buffer
	quote := func(name string) string { return `"` + strings.ReplaceAll(name, `"`, `\"`) + `"` }
	// The time is fixed: the same draft gives the same commit.
	fmt.Fprintf(&in, "commit refs/heads/draft\ncommitter Substrate <draft@localhost> 0 +0000\ndata 0\nfrom %s\n", d.SHA)
	for _, name := range d.Deleted {
		fmt.Fprintf(&in, "D %s\n", quote(name))
	}
	for _, name := range slices.Sorted(maps.Keys(d.Changed)) {
		file, mode := d.Changed[name], "100644"
		if file.Executable {
			mode = "100755"
		}
		fmt.Fprintf(&in, "M %s inline %s\ndata %d\n%s\n", mode, quote(name), len(file.Data), file.Data)
	}
	in.WriteString("\ndone\n")
	cmd := gitCmd(ctx, nil, "--git-dir="+repository, "fast-import", "--quiet", "--done")
	cmd.Stdin = &in
	if err := cmd.Run(); err != nil {
		return "", "", failed
	}
	raw, err := gitCmd(ctx, nil, "--git-dir="+repository, "rev-parse", "--verify", "--quiet", "refs/heads/draft^{commit}").Output()
	if commit = strings.TrimSpace(string(raw)); err != nil || !commitPattern.MatchString(commit) {
		return "", "", failed
	}
	return repository, commit, nil
}

// historyEnds lists the commits whose parents a shallow mirror lacks.
func (g *preparedGuests) historyEnds() ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(g.store.config.Worktree.Mirror, "shallow"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	ends := strings.Fields(string(raw))
	if err != nil || len(ends) > maxHistoryEnds {
		return nil, errors.New("cannot read where the mirror's history ends")
	}
	return ends, nil
}

// writePack writes to file the history of commit want, without what a reader
// that holds commit have knows already. Files in the excluded folders are left
// out, and their folders stay.
func (g *preparedGuests) writePack(ctx context.Context, repository, want, have, file string) error {
	failed := errors.New("cannot read the repository for the sandbox")
	git := func(args ...string) ([]byte, error) {
		return gitCmd(ctx, nil, append([]string{"--git-dir=" + repository}, args...)...).Output()
	}
	revisions := []string{want}
	if have != "" {
		// The base branch may have been rewritten since.
		if _, err := git("cat-file", "-e", have+"^{commit}"); err != nil {
			have = ""
		} else {
			revisions = append(revisions, "^"+have)
		}
	}
	ids, err := git(append([]string{"rev-list", "--objects", "--filter=blob:none", "--no-object-names"}, revisions...)...)
	if err != nil {
		return failed
	}
	list := bytes.NewBuffer(ids)
	add := func(id, name string) {
		if !g.profile().excludes(name) {
			list.WriteString(id + "\n")
		}
	}
	all, err := git(append([]string{"rev-list", "--objects"}, revisions...)...)
	if err != nil {
		return failed
	}
	for line := range strings.Lines(string(all)) {
		id, name, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		add(id, name)
	}
	// Git lists an object once, by the first path it meets. A file that an
	// excluded folder has too may be listed by its path in there, or not at all
	// because the reader is thought to have it. The files of want itself have to
	// be there.
	if have != "" {
		raw, err := git("diff-tree", "-r", "-z", "--no-renames", "--raw", have, want)
		if err != nil {
			return failed
		}
		changes, err := parseChanges(raw)
		if err != nil {
			return failed
		}
		for _, c := range changes {
			if !c.deleted() && c.mode != "160000" {
				add(c.id, c.name)
			}
		}
	} else {
		files, err := git("ls-tree", "-r", "-z", want)
		if err != nil {
			return failed
		}
		for entry := range strings.SplitSeq(string(files), "\x00") {
			meta, name, ok := strings.Cut(entry, "\t")
			if f := strings.Fields(meta); ok && len(f) == 3 && f[1] == "blob" {
				add(f[2], name)
			}
		}
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return failed
	}
	cmd := gitCmd(ctx, nil, "--git-dir="+repository, "pack-objects", "-q", "--stdout")
	cmd.Stdin, cmd.Stdout = list, out
	err = cmd.Run()
	if cerr := out.Close(); err != nil || cerr != nil {
		return failed
	}
	return nil
}

// parseChanges reads what git diff-tree --raw -z prints.
func parseChanges(raw []byte) ([]draftChange, error) {
	fields := strings.Split(string(raw), "\x00")
	var out []draftChange
	for i := 0; i+1 < len(fields); i += 2 {
		// :100644 100755 <id before> <id after> M
		f := strings.Fields(fields[i])
		if len(f) != 5 {
			return nil, errors.New("unexpected answer from git diff-tree")
		}
		out = append(out, draftChange{name: fields[i+1], mode: f[1], id: f[3]})
	}
	return out, nil
}

// changes reads what a command left different from the draft.
func (g *preparedGuests) changes(ctx context.Context, name, draft string, contents bool) ([]draftChange, error) {
	var raw bytes.Buffer
	if err := g.script(ctx, name, nil, &limitedBuffer{buf: &raw, limit: maxChangeList}, guestChanges, draft); err != nil {
		return nil, err
	}
	if raw.Len() == maxChangeList {
		return nil, errors.New("too many changes")
	}
	all, err := parseChanges(raw.Bytes())
	if err != nil || !contents {
		return all, err
	}
	var want []int
	var ids strings.Builder
	for i, c := range all {
		if c.mode == "100644" || c.mode == "100755" {
			want = append(want, i)
			ids.WriteString(c.id + "\n")
		}
	}
	if len(want) == 0 {
		return all, nil
	}
	var blobs bytes.Buffer
	if err := g.script(ctx, name, strings.NewReader(ids.String()), &limitedBuffer{buf: &blobs, limit: agentgithub.MaxTotalBytes + maxChangeList}, guestBlobs); err != nil {
		return nil, err
	}
	r := bufio.NewReader(&blobs)
	for _, i := range want {
		var id string
		var size int
		head, err := r.ReadString('\n')
		if err != nil {
			return nil, errors.New("the changes are too large")
		}
		if n, _ := fmt.Sscanf(head, "%40s blob %d", &id, &size); n != 2 || id != all[i].id || size < 0 || size > blobs.Len()+r.Buffered() {
			return nil, errors.New("the changes are too large")
		}
		all[i].data = make([]byte, size)
		if _, err := io.ReadFull(r, all[i].data); err != nil {
			return nil, err
		}
		if _, err := r.Discard(1); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// create starts a container that idles until a command runs in it. Its first
// process reaps what a command leaves behind. No process ever holds
// SYS_PTRACE, as none runs as root or gains a privilege. Docker's system call
// filter reads from it that a process may look into others of its own user,
// which debuggers and tests of process sandboxes do.
func (g *preparedGuests) create(ctx context.Context, name, scope, image, network string, life time.Duration) error {
	cfg := g.store.config.Worktree
	args := []string{
		"run", "--detach", "--pull=never", "--name=" + name,
		"--label=" + guestWorkerLabel + "=" + g.id, "--label=" + guestScopeLabel + "=" + scope, "--label=" + guestImageLabel + "=" + image,
		"--network=" + network, "--no-healthcheck", "--init",
		"--cap-drop=ALL", "--cap-add=SYS_PTRACE", "--security-opt=no-new-privileges", "--user=65532:65532",
		"--cpus=" + cfg.cpus(), "--memory=" + cfg.memory(), "--memory-swap=" + cfg.memory(), "--pids-limit=" + strconv.Itoa(cfg.pidsLimit()),
		"--shm-size=" + cfg.memory(), "--log-driver=none", "--workdir=/workspace",
	}
	// Docker can inject proxy credentials from its client configuration.
	for _, proxy := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "FTP_PROXY"} {
		args = append(args, "--env="+proxy+"=", "--env="+strings.ToLower(proxy)+"=")
	}
	args = append(args, "--entrypoint=/bin/sleep", image, strconv.Itoa(int(life.Seconds())))
	var said excerpt
	if err := g.docker(ctx, nil, io.Discard, &said, args...); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		slog.Error("cannot start a sandbox container", "error", err, "output", said.last(1<<10))
		return errSandbox
	}
	return nil
}

// resume starts a draft's container again, if it has one of this image.
func (g *preparedGuests) resume(ctx context.Context, name, image string) bool {
	var out bytes.Buffer
	if g.docker(ctx, nil, &out, io.Discard, "container", "inspect", `--format={{index .Config.Labels "`+guestImageLabel+`"}}`, name) != nil ||
		strings.TrimSpace(out.String()) != image {
		return false
	}
	g.kill(ctx, name) // What an earlier command started must not go on.
	return g.docker(ctx, nil, io.Discard, io.Discard, "start", name) == nil
}

func (g *preparedGuests) kill(ctx context.Context, name string) {
	_ = g.docker(ctx, nil, io.Discard, io.Discard, "kill", name)
}

func (g *preparedGuests) remove(ctx context.Context, name string) {
	_ = g.docker(ctx, nil, io.Discard, io.Discard, "rm", "--force", "--volumes", name)
}

// cleanup ends a container even when the call's own time is over.
func (g *preparedGuests) cleanup(ctx context.Context, name string, end func(context.Context, string)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	end(ctx, name)
}

type guestContainer struct {
	name, scope, image string
	used               time.Time
}

func (g *preparedGuests) list(ctx context.Context) ([]guestContainer, error) {
	var out bytes.Buffer
	if g.docker(ctx, nil, &out, io.Discard, "ps", "--all", "--no-trunc", "--filter=label="+guestWorkerLabel+"="+g.id,
		`--format={{.Names}} {{.Label "`+guestScopeLabel+`"}} {{.Label "`+guestImageLabel+`"}}`) != nil {
		return nil, errSandbox
	}
	var all []guestContainer
	g.mu.Lock()
	defer g.mu.Unlock()
	for line := range strings.Lines(out.String()) {
		if f := strings.Fields(line); len(f) == 3 {
			all = append(all, guestContainer{name: f[0], scope: f[1], image: f[2], used: g.used[f[1]]})
		}
	}
	return all, nil
}

func (g *preparedGuests) sync(ctx context.Context, name, pack, draft, base string) error {
	ends, err := g.historyEnds()
	if err != nil {
		return err
	}
	args := append([]string{draft, base, g.store.config.Base, ""}, ends...)
	if pack == "" {
		return g.script(ctx, name, nil, nil, guestSync, args...)
	}
	in, err := os.Open(pack)
	if err != nil {
		return errSandbox
	}
	defer in.Close()
	args[3] = "pack"
	return g.script(ctx, name, in, nil, guestSync, args...)
}

// script runs one of the worker's own scripts in a container.
func (g *preparedGuests) script(ctx context.Context, name string, stdin io.Reader, stdout io.Writer, script string, args ...string) error {
	run := []string{"exec"}
	if stdin != nil {
		run = append(run, "--interactive")
	}
	var said excerpt
	if stdout == nil {
		stdout = &said
	}
	err := g.docker(ctx, stdin, stdout, &said, append(append(run, name, "/bin/sh", "-c", script, "sandbox"), args...)...)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		slog.Error("a sandbox script failed", "error", err, "output", said.last(1<<10))
		return errSandbox
	}
	return nil
}

// shell runs a command of the profile or of the agent in a container and
// answers with its exit code.
func (g *preparedGuests) shell(ctx context.Context, name string, limit time.Duration, command string, said *excerpt, args ...string) (int, error) {
	run := []string{"exec", name, "/usr/bin/timeout", "-s", "KILL", strconv.Itoa(max(int(limit.Seconds()), 1)), "/bin/sh", "-ec", command}
	if len(args) > 0 {
		run = append(append(run, "sandbox"), args...)
	}
	err := g.docker(ctx, nil, said, said, run...)
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	if err == nil {
		return 0, nil
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	return 0, errSandbox
}

const (
	excerptHead = 8 << 10
	excerptTail = 24 << 10
)

// excerpt keeps the beginning and the end of what a command prints: tools say
// last what failed. It reads on past its limit, so that nothing blocks on a
// full pipe.
type excerpt struct {
	head, tail []byte
	cut        int
}

func (e *excerpt) Write(p []byte) (int, error) {
	n := min(excerptHead-len(e.head), len(p))
	e.head = append(e.head, p[:n]...)
	e.tail = append(e.tail, p[n:]...)
	if len(e.tail) > 4*excerptTail {
		e.trim()
	}
	return len(p), nil
}

func (e *excerpt) trim() {
	if over := len(e.tail) - excerptTail; over > 0 {
		e.cut += over
		e.tail = append(e.tail[:0], e.tail[over:]...)
	}
}

// text is what was printed, and whether some of it is missing.
func (e *excerpt) text() (string, bool) {
	e.trim()
	middle := ""
	if e.cut > 0 {
		middle = fmt.Sprintf("\n[sandbox] %d bytes are left out here.\n", e.cut)
	}
	return strings.ToValidUTF8(string(e.head)+middle+string(e.tail), "?"), e.cut > 0
}

// last is the end of what was printed, for an error.
func (e *excerpt) last(size int) string {
	all := append(slices.Clone(e.head), e.tail...)
	return strings.TrimSpace(strings.ToValidUTF8(string(all[max(len(all)-size, 0):]), "?"))
}

// note adds a line of the worker's own under what a command printed.
func (r *result) note(text string) {
	if r.Output != "" && !strings.HasSuffix(r.Output, "\n") {
		r.Output += "\n"
	}
	r.Output += "[sandbox] " + text + "\n"
}
