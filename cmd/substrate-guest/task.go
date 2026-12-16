package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentguest"
)

// The image contains a clean root-owned checkout. The builder can read
// it, but only this process installs drafts. ROOTFS restores restart the
// process, so the task fence must be in the snapshot, outside the checkout.
type taskGuest struct {
	work  string
	state string
	sha   string
}

var (
	shaPattern  = regexp.MustCompile("^[0-9a-f]{40}$")
	taskPattern = regexp.MustCompile("^[0-9a-f]{32}$")
)

func (g *taskGuest) prepare(directory string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "HEAD")
	cmd.Dir = g.work
	head, err := cmd.Output()
	if err != nil || !shaPattern.MatchString(g.sha) || strings.TrimSpace(string(head)) != g.sha {
		return errors.New("wrong guest revision")
	}
	root, err := os.OpenRoot(g.work)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := checkDirectory(root, directory); err != nil {
		return err
	}
	return os.MkdirAll(g.state, 0o700)
}

func (g *taskGuest) bind(req agentguest.Request) error {
	if !taskPattern.MatchString(req.Task) || req.Revision < 1 || req.SHA != g.sha {
		return errors.New("invalid task binding")
	}
	dir, err := os.OpenRoot(g.state)
	if err != nil {
		return err
	}
	defer dir.Close()
	var last agentguest.Binding
	raw, err := dir.ReadFile("binding")
	if req.Initialize {
		if !errors.Is(err, fs.ErrNotExist) {
			return errors.New("actor already assigned")
		}
	} else if err != nil || json.Unmarshal(raw, &last) != nil || last.Task != req.Task || req.Revision <= last.Revision {
		return errors.New("missing, stale or mismatched actor assignment")
	}
	// Record acceptance atomically before starting any command. A dropped
	// response must never allow the same revision to execute twice.
	raw, err = json.Marshal(req.Binding)
	if err != nil {
		return err
	}
	const tmp = "binding.pending"
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Remove(tmp) }()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := dir.Rename(tmp, "binding"); err != nil {
		return err
	}
	d, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (g *taskGuest) handle(ctx context.Context, req agentguest.Request, check string) (agentguest.Response, error) {
	out := agentguest.Response{Binding: req.Binding}
	if err := g.bind(req); err != nil {
		return out, err
	}
	root, err := os.OpenRoot(g.work)
	if err != nil {
		return out, err
	}
	defer root.Close()
	if err := checkDirectory(root, req.Directory); err != nil {
		return out, err
	}
	if req.Check == "" {
		if !req.Initialize || req.Revision != 1 || len(req.Files) != 0 {
			return out, errors.New("only a new task may read the initial directory")
		}
		out.Files, err = readFiles(root, req.Directory)
		return out, err
	}
	if len(req.Files) == 0 || req.Revision < 2 || req.Check != check {
		return out, errors.New("missing draft or mismatched check")
	}
	if err := install(root, req.Directory, req.Files); err != nil {
		return out, err
	}
	out, err = runCheck(ctx, g.work, check, true)
	out.Binding = req.Binding
	return out, err
}
