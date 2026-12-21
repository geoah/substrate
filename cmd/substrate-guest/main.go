// Command substrate-guest runs inside a network-denied actor. Never run this
// endpoint on a worker host or expose its listener outside the actor.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

func main() {
	var task *taskGuest
	worktree := os.Getenv("WORKSPACE_WORKTREE") == "true"
	if !worktree {
		if sha := os.Getenv("WORKSPACE_SHA"); sha != "" {
			task = &taskGuest{work: "/opt/substrate-source", state: "/var/lib/substrate-guest", sha: sha}
			if err := task.prepare(os.Getenv("WORKSPACE_DIRECTORY")); err != nil {
				slog.Error("cannot prepare workspace", "error", err)
				os.Exit(1)
			}
		}
	}
	allowExec := os.Getenv("WORKSPACE_ALLOW_EXEC") == "true"
	server := http.Server{Addr: ":80", Handler: guestHandler(task, os.Getenv("WORKSPACE_DIRECTORY"), os.Getenv("WORKSPACE_CHECK"), allowExec, worktree), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Minute, WriteTimeout: agentguest.BackgroundTimeout + time.Minute, IdleTimeout: 15 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		os.Exit(1)
	}
}

func guestHandler(task *taskGuest, directory, check string, allowExec bool, worktreeMode ...bool) http.Handler {
	worktree := len(worktreeMode) > 0 && worktreeMode[0]
	if worktree && directory == "" {
		directory = "."
	}
	var started atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	if task != nil || worktree {
		// Agent Substrate's wakeup probe requires exactly 200. The old
		// worker polls /ready for 204 even for disposable guests.
		mux.HandleFunc("GET /wakeup", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	}
	if worktree {
		mux.HandleFunc("POST /worktree", func(w http.ResponseWriter, r *http.Request) {
			if !started.CompareAndSwap(false, true) {
				http.Error(w, "guest already used", http.StatusBadRequest)
				return
			}
			defer r.Body.Close()
			work, err := os.MkdirTemp("", "substrate-worktree-")
			if err != nil {
				http.Error(w, "cannot prepare worktree", http.StatusInternalServerError)
				return
			}
			defer os.RemoveAll(work)
			limited := http.MaxBytesReader(w, r.Body, agentguest.MaxSnapshotWireBytes+1)
			req, err := agentguest.ExtractSnapshot(limited, work)
			if err != nil || !validWorktreeRequest(req, directory, check, allowExec) {
				http.Error(w, "invalid worktree snapshot request", http.StatusBadRequest)
				return
			}
			selected := check
			if req.Command != "" {
				selected = req.Command
			}
			limit := 90 * time.Second
			if req.Background {
				limit = agentguest.BackgroundTimeout
			}
			ctx, cancel := context.WithTimeout(r.Context(), limit)
			defer cancel()
			out, err := runCheck(ctx, work, selected, true)
			if err != nil {
				http.Error(w, "cannot run worktree check", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)
		})
		// Worktree actors accept only the snapshot protocol.
		mux.HandleFunc("POST /run", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "worktree actor requires /worktree", http.StatusBadRequest)
		})
		return mux
	}
	mux.HandleFunc("POST /run", func(w http.ResponseWriter, r *http.Request) {
		var req agentguest.Request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, agentguest.MaxPayload)).Decode(&req) != nil ||
			(req.Check != "" && req.Command != "") ||
			(req.Command != "" && (task == nil || !allowExec || len(req.Command) > 16<<10 || strings.ContainsRune(req.Command, 0))) ||
			(req.Background && (task == nil || (req.Check == "" && req.Command == ""))) ||
			!agentgithub.ValidEditableScope(req.Directory) || req.Directory != directory ||
			(req.Check != "" && req.Check != check) || !started.CompareAndSwap(false, true) {
			http.Error(w, "invalid or reused guest", http.StatusBadRequest)
			return
		}
		limit := 90 * time.Second
		if req.Background {
			limit = agentguest.BackgroundTimeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), limit)
		defer cancel()
		var out agentguest.Response
		var err error
		if task != nil {
			defer started.Store(false)
			out, err = task.handle(ctx, req, check)
		} else if req.Binding != (agentguest.Binding{}) || req.Initialize || req.Command != "" || req.DeltaOnly || len(req.Deleted) != 0 {
			http.Error(w, "expected disposable request", http.StatusBadRequest)
			return
		} else {
			out, err = checkout(ctx, req)
		}
		if err != nil {
			http.Error(w, "cannot prepare pinned checkout", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	return mux
}

func validWorktreeRequest(req agentguest.Request, directory, check string, allowExec bool) bool {
	if req.Binding != (agentguest.Binding{}) || req.SHA != "" || req.Initialize || req.DeltaOnly || len(req.Files) != 0 || len(req.Deleted) != 0 ||
		!agentgithub.ValidEditableScope(req.Directory) || req.Directory != directory || (req.Check == "") == (req.Command == "") ||
		(req.Check != "" && req.Check != check) || (req.Command != "" && (!allowExec || len(req.Command) > 16<<10 || strings.ContainsRune(req.Command, 0))) {
		return false
	}
	return true
}

func checkout(ctx context.Context, req agentguest.Request) (agentguest.Response, error) {
	var out agentguest.Response
	work, err := os.MkdirTemp("", "checkout-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(work)
	clone := exec.CommandContext(ctx, "git", "-c", "safe.directory=/source", "clone", "--local", "--no-hardlinks", "--quiet", "--", "/source", work)
	if err := clone.Run(); err != nil {
		return out, err
	}
	head, err := exec.CommandContext(ctx, "git", "-C", work, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(head)) != req.SHA {
		return out, errors.New("wrong guest revision")
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		return out, err
	}
	defer root.Close()
	if err := checkDirectory(root, req.Directory); err != nil {
		return out, err
	}
	if req.Check == "" {
		out.Files, err = readFiles(root, req.Directory)
		return out, err
	}
	if err := install(root, req.Directory, req.Files); err != nil {
		return out, err
	}
	return runCheck(ctx, work, os.Getenv("WORKSPACE_CHECK"), false)
}

func checkDirectory(root *os.Root, name string) error {
	if name == "." {
		stat, err := root.Lstat(".")
		if err != nil || !stat.IsDir() {
			return errors.New("expected a directory without symlinks")
		}
		return nil
	}
	if !agentgithub.ValidDirectory(name) {
		return errors.New("invalid editable directory")
	}
	for dir := name; dir != "."; dir = path.Dir(dir) {
		stat, err := root.Lstat(dir)
		if err != nil || !stat.IsDir() {
			return errors.New("expected a directory without symlinks")
		}
	}
	return nil
}

func runCheck(ctx context.Context, work, check string, stateful bool) (agentguest.Response, error) {
	var out agentguest.Response
	// The request only selects whether to check. The executable command
	// comes exclusively from the immutable, operator-provisioned template.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-ec", check) //nolint:gosec // G204: only the immutable template supplies this build command.
	cmd.Dir = work
	cmd.Env = checkEnv(os.Environ(), stateful)
	if err := configureCheckCmd(cmd, stateful); err != nil {
		return out, err
	}
	var capture output
	cmd.Stdout, cmd.Stderr = &capture, &capture
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return out, err
	}
	out.ExitCode = cmd.ProcessState.ExitCode()
	out.Output = strings.ToValidUTF8(capture.buf.String(), "?")
	out.Truncated = capture.truncated
	return out, nil
}

// Preserve container toolchain variables (GOPATH, GOMODCACHE, BAZEL_*, etc.)
// while stripping guest control/proxy variables and applying safe offline defaults.
func checkEnv(base []string, stateful bool) []string {
	env := make(map[string]string, len(base)+8)
	var keys []string
	set := func(k, v string) {
		if _, ok := env[k]; !ok {
			keys = append(keys, k)
		}
		env[k] = v
	}
	for _, pair := range base {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || strings.HasPrefix(k, "WORKSPACE_") {
			continue
		}
		switch strings.ToUpper(k) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "FTP_PROXY":
			continue
		}
		set(k, v)
	}
	p := env["PATH"]
	switch {
	case p == "":
		set("PATH", "/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin")
	case !strings.Contains(":"+p+":", ":/usr/local/go/bin:"):
		set("PATH", "/usr/local/go/bin:"+p)
	}
	for k, v := range map[string]string{
		"GOPROXY":     "off",
		"GOTOOLCHAIN": "local",
		"GOMAXPROCS":  "4",
		"CGO_ENABLED": "0",
	} {
		if _, ok := env[k]; !ok {
			set(k, v)
		}
	}
	if stateful {
		set("HOME", "/var/cache/substrate")
		set("GOCACHE", "/var/cache/substrate/go-build")
	} else {
		set("HOME", "/tmp")
		set("GOCACHE", "/tmp/build-cache")
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+env[k])
	}
	return out
}

func readFiles(root *os.Root, dir string) (agentgithub.Files, error) {
	out := agentgithub.Files{}
	total := 0
	err := fs.WalkDir(root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > agentgithub.MaxFileBytes || len(out) >= agentgithub.MaxFiles {
			return errors.New("unsupported file")
		}
		total += int(info.Size())
		if total > agentgithub.MaxTotalBytes {
			return errors.New("checkout too large")
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		out[name] = agentgithub.File{Data: data, Executable: info.Mode()&0o111 != 0}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, agentgithub.Validate(out)
}

func install(root *os.Root, dir string, files agentgithub.Files) error {
	if err := agentgithub.Validate(files); err != nil {
		return err
	}
	for name := range files {
		if !strings.HasPrefix(name, dir+"/") {
			return errors.New("file outside writable directory")
		}
	}
	stage := path.Join(path.Dir(dir), ".substrate-stage-"+strings.ReplaceAll(dir, "/", "_"))
	_ = root.RemoveAll(stage)
	defer func() { _ = root.RemoveAll(stage) }()
	if err := root.MkdirAll(stage, 0o755); err != nil {
		return err
	}
	for name, f := range files {
		rel := strings.TrimPrefix(name, dir+"/")
		dst := path.Join(stage, rel)
		if err := root.MkdirAll(path.Dir(dst), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := root.WriteFile(dst, f.Data, mode); err != nil {
			return err
		}
	}
	if err := root.RemoveAll(dir); err != nil {
		return err
	}
	return root.Rename(stage, dir)
}

type output struct {
	buf       bytes.Buffer
	truncated bool
}

func readRootFiles(ctx context.Context, work string, root *os.Root) (agentgithub.Files, string, error) {
	treeOut, err := exec.CommandContext(ctx, "git", "-C", work, "rev-parse", "HEAD^{tree}").Output()
	if err != nil {
		return nil, "", err
	}
	treeSHA := strings.TrimSpace(string(treeOut))
	listed, err := exec.CommandContext(ctx, "git", "-C", work, "ls-files", "-z").Output()
	if err != nil {
		return nil, "", err
	}
	out := agentgithub.Files{}
	total := 0
	for item := range bytes.SplitSeq(listed, []byte{0}) {
		if len(item) == 0 {
			continue
		}
		name := string(item)
		if !agentgithub.ValidEditablePath(name) {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil {
			return nil, "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if info.Size() > agentgithub.MaxFileBytes || len(out) >= agentgithub.MaxFiles {
			return nil, "", errors.New("unsupported file")
		}
		total += int(info.Size())
		if total > agentgithub.MaxTotalBytes {
			return nil, "", errors.New("checkout too large")
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return nil, "", err
		}
		out[name] = agentgithub.File{Data: data, Executable: info.Mode()&0o111 != 0}
	}
	return out, treeSHA, agentgithub.Validate(out)
}

func installRoot(ctx context.Context, root, stateRoot *os.Root, workDir string, changed agentgithub.Files, deleted []string) error {
	if err := agentgithub.Validate(changed); err != nil {
		return err
	}
	for name := range changed {
		if !agentgithub.ValidEditablePath(name) {
			return errors.New("path outside editable scope")
		}
	}
	for _, name := range deleted {
		if !agentgithub.ValidEditablePath(name) {
			return errors.New("path outside editable scope")
		}
		if _, dup := changed[name]; dup {
			return errors.New("deleted file also present in changed files")
		}
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", workDir, "checkout", "--", ".").CombinedOutput(); err != nil {
		return errors.New("cannot reset tracked files: " + string(out))
	}
	if prevRaw, err := stateRoot.ReadFile("added.json"); err == nil {
		var prevAdded []string
		if json.Unmarshal(prevRaw, &prevAdded) == nil {
			for _, name := range prevAdded {
				if agentgithub.ValidEditablePath(name) {
					_ = root.Remove(name)
				}
			}
		}
	}
	var added []string
	for name := range changed {
		if _, err := root.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			added = append(added, name)
		}
	}
	addedRaw, err := json.Marshal(added)
	if err != nil {
		return err
	}
	if err := atomicWrite(stateRoot, "added.json", addedRaw); err != nil {
		return err
	}
	for _, name := range deleted {
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for name, f := range changed {
		if parent := path.Dir(name); parent != "." {
			if err := root.MkdirAll(parent, 0o755); err != nil {
				return err
			}
		}
		mode := fs.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := root.WriteFile(name, f.Data, mode); err != nil {
			return err
		}
	}
	return nil
}

func (o *output) Write(p []byte) (int, error) {
	n := min(len(p), agentguest.MaxOutput-o.buf.Len())
	o.truncated = o.truncated || n < len(p)
	_, err := o.buf.Write(p[:n])
	return len(p), err
}
