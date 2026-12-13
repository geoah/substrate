// Command substrate-guest runs inside a disposable, network-denied actor.
// Its immutable image contains a bare clone at /source. Never run this
// endpoint on a worker host or expose its listener outside the actor.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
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
	var started atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /run", func(w http.ResponseWriter, r *http.Request) {
		var req agentguest.Request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 24<<20)).Decode(&req) != nil ||
			!agentgithub.ValidPath(req.Directory) || req.Directory != os.Getenv("WORKSPACE_DIRECTORY") ||
			(req.Check != "" && req.Check != os.Getenv("WORKSPACE_CHECK")) || !started.CompareAndSwap(false, true) {
			http.Error(w, "invalid or reused guest", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		out, err := checkout(ctx, req)
		if err != nil {
			http.Error(w, "cannot prepare pinned checkout", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	server := http.Server{Addr: ":80", Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 15 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		os.Exit(1)
	}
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
	for dir := req.Directory; dir != "."; dir = path.Dir(dir) {
		stat, err := root.Lstat(dir)
		if err != nil || !stat.IsDir() {
			return out, errors.New("expected a directory without symlinks")
		}
	}
	if req.Check == "" {
		out.Files, err = readFiles(root, req.Directory)
		return out, err
	}
	if err := install(root, req.Directory, req.Files); err != nil {
		return out, err
	}
	// The request only selects whether to check. The executable command
	// comes exclusively from the immutable, operator-provisioned template.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-ec", os.Getenv("WORKSPACE_CHECK")) //nolint:gosec // G204: only the immutable template supplies this build command.
	cmd.Dir = work
	cmd.Env = []string{"PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "GOCACHE=/tmp/build-cache", "GOPROXY=off", "GOTOOLCHAIN=local", "GOMAXPROCS=4", "CGO_ENABLED=0"}
	var capture output
	cmd.Stdout, cmd.Stderr = &capture, &capture
	cmd.WaitDelay = time.Second
	err = cmd.Run()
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
	if err := root.RemoveAll(dir); err != nil {
		return err
	}
	for name, f := range files {
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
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

type output struct {
	buf       bytes.Buffer
	truncated bool
}

func (o *output) Write(p []byte) (int, error) {
	n := min(len(p), (12<<10)-o.buf.Len())
	o.truncated = o.truncated || n < len(p)
	_, err := o.buf.Write(p[:n])
	return len(p), err
}
