package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
)

type workspaceArgs struct {
	Scope      string  `json:"_scope"`
	Task       string  `json:"task"`
	Revision   int     `json:"revision"`
	Repository string  `json:"repository"`
	Base       string  `json:"base"`
	SHA        string  `json:"sha"`
	Goal       string  `json:"goal"`
	Criteria   string  `json:"criteria"`
	Completed  string  `json:"completed"`
	Next       string  `json:"next"`
	Evidence   string  `json:"evidence"`
	Path       string  `json:"path"`
	Content    *string `json:"content"`
	Replace    *string `json:"replace"`
	Delete     bool    `json:"delete"`
	Executable *bool   `json:"executable"`
	Offset     int     `json:"offset"`
	Command    string  `json:"command"`
	Image      string  `json:"image"`
	Review     string  `json:"review"`
	Title      string  `json:"title"`
	Body       string  `json:"body"`
}

func workInput(required, optional string) map[string]any {
	props := map[string]any{}
	for _, field := range strings.Fields(required + " " + optional) {
		kind := "string"
		switch field {
		case "revision", "offset":
			kind = "integer"
		case "executable", "delete":
			kind = "boolean"
		}
		props[field] = map[string]any{"type": kind}
	}
	input := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if required != "" {
		input["required"] = strings.Fields(required)
	}
	return input
}

func (s *workspaceStore) tools() []mcp.Tool {
	var out []mcp.Tool
	add := func(name, description, required, optional string, read bool) {
		input := workInput(required, optional)
		out = append(out, mcp.Tool{
			Name: name, Title: strings.ReplaceAll(name, "_", " "), Description: description, Input: input, Hints: mcp.Hints{ReadOnly: read, Idempotent: read},
			Run: func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				var a workspaceArgs
				if err := strictjson.DecodeBytes(raw, &a, false); err != nil {
					return nil, err
				}
				return s.call(ctx, name, a)
			},
		})
	}
	const current = "task revision"
	add("workspace_status", "Resume this conversation's saved task. Returns the configured project, check command and image, task id, current revision, progress, verification and publication status.", "", "", true)
	add("workspace_open", "Start a private 24-hour workspace at the configured GitHub branch's exact head SHA. Specify the goal and acceptance criteria. Use workspace_status first.", "repository base sha goal criteria", "", false)
	add("workspace_read", "Read a UTF-8 file, or list paths when path is omitted. Supply nextOffset as offset to continue.", current, "path offset", true)
	add("workspace_edit", "Set one file to content, optionally replacing one exact unique substring named replace. Or pass delete=true. Each edit increments revision and invalidates verification.", current+" path", "content replace delete executable", false)
	add("workspace_checkpoint", "Save the complete progress summary, next action and evidence references for a later run. Use the returned revision.", current+" completed next evidence", "", false)
	add("workspace_check", "Run the configured build and tests in a fresh, offline guest. Copy command and image from status. Read status after interruption. A failed check invalidates earlier verification.", current+" command image", "", false)
	add("workspace_diff", "Inspect the exact patch and base for a review. Page with nextOffset as offset.", current, "offset", true)
	if s.config.AllowPullRequests {
		if s.config.Actor != nil {
			add("workspace_ci", "Read GitHub check runs for this task's published branch and commit. Reports pending checks and failures.", current, "", true)
		}
		add("workspace_publish", "Open one GitHub pull request from a verified task. The server attaches the exact diff to the approval. Reconcile uncertain publication with identical arguments.", current+" title body", "", false)
	}
	add("workspace_close", "Discard this task's private workspace, progress and artifacts. The remote pull request remains.", current, "", false)
	return out
}

func (s *workspaceStore) call(ctx context.Context, name string, a workspaceArgs) (any, error) {
	if !scopePattern.MatchString(a.Scope) {
		return nil, errors.New("missing worker scope")
	}
	if !s.mu.TryLock() {
		return nil, errors.New("workspace worker busy")
	}
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, err := s.load(a.Scope)
	if err != nil {
		return nil, err
	}
	if w != nil && w.retired != nil {
		switch name {
		case "workspace_status", "workspace_read", "workspace_diff", "workspace_ci", "workspace_close":
		default:
			return nil, errors.New("this task uses a retired template. Inspect its checks or request a new workspace in another conversation")
		}
	}
	switch name {
	case "workspace_status":
		status := map[string]any{"repository": s.config.Repository, "base": s.config.Base, "command": s.config.Check, "image": s.image, "artifactPath": s.config.ArtifactPath, "publishing": s.config.AllowPullRequests}
		if cfg := s.config.Actor; cfg != nil {
			status["sha"] = cfg.SHA
			status["directory"] = cfg.Directory
			status["runtime"] = "agent-substrate"
		}
		if w != nil {
			if w.retired != nil {
				status["image"] = w.retired.Image
				status["sha"] = w.retired.SHA
				status["readOnly"] = true
				status["publishing"] = false
			}
			status["checkpoint"] = w.checkpoint
			status["lastCheck"] = w.LastCheck
		}
		return status, nil
	case "workspace_open":
		return s.open(ctx, a, w)
	}
	if w == nil || a.Task != w.Task || a.Revision != w.Revision {
		return nil, errStale
	}
	switch name {
	case "workspace_read":
		if a.Path == "" {
			return page(strings.Join(slices.Sorted(maps.Keys(w.Files)), "\n"), a.Offset)
		}
		file, ok := w.Files[a.Path]
		if !ok || !agentgithub.TextFile(file.Data) {
			return nil, errors.New("file missing or not UTF-8 text")
		}
		return page(string(file.Data), a.Offset)
	case "workspace_diff":
		review, err := s.review(w)
		if err != nil {
			return nil, err
		}
		return page(review, a.Offset)
	case "workspace_close":
		return map[string]bool{"discarded": true}, s.disk.Remove(a.Scope + ".task")
	case "workspace_ci":
		if s.config.Actor == nil || w.PublishIntent == "" {
			return nil, errors.New("no publication to check")
		}
		return map[string]string{"task": w.Task, "sha": w.SHA}, nil
	case "workspace_publish":
		return s.publish(ctx, a, w)
	}
	if w.PublishIntent != "" {
		return nil, errors.New("publication started. This patch is frozen")
	}
	switch name {
	case "workspace_edit":
		if cfg := s.config.Actor; cfg != nil && !strings.HasPrefix(a.Path, cfg.Directory+"/") {
			return nil, errors.New("edit outside configured directory")
		}
		if err := w.edit(a); err != nil {
			return nil, err
		}
	case "workspace_checkpoint":
		if !bounded(a.Completed, 1536) || !bounded(a.Next, 1024) || !bounded(a.Evidence, 1024) {
			return nil, errors.New("provide bounded completed, next and evidence text")
		}
		w.Completed, w.Next, w.Evidence = a.Completed, a.Next, a.Evidence
	case "workspace_check":
		return s.check(ctx, a, w)
	default:
		return nil, errors.New("unknown workspace operation")
	}
	w.Revision++
	return w.checkpoint, s.save(a.Scope, w)
}

func (w *workspace) edit(a workspaceArgs) error {
	if w.Edits >= maxEdits || !agentgithub.ValidPath(a.Path) {
		return errors.New("edit limit reached or invalid relative file path")
	}
	f, exists := w.Files[a.Path]
	if exists && !agentgithub.TextFile(f.Data) {
		return errors.New("only UTF-8 text can be changed")
	}
	if a.Delete {
		if !exists || a.Content != nil || a.Replace != nil || a.Executable != nil {
			return errors.New("delete requires an existing path alone")
		}
		delete(w.Files, a.Path)
	} else {
		if a.Content == nil || len(*a.Content) > maxScript || !agentgithub.TextFile([]byte(*a.Content)) {
			return errors.New("supply up to 64 KiB of text")
		}
		next := []byte(*a.Content)
		if a.Replace != nil {
			old := []byte(*a.Replace)
			if len(old) == 0 || !bytes.Contains(f.Data, old) || bytes.Index(f.Data, old) != bytes.LastIndex(f.Data, old) {
				return errors.New("replace must occur exactly once")
			}
			next = bytes.Replace(f.Data, old, next, 1)
		}
		f.Data = next
		if a.Executable != nil {
			f.Executable = *a.Executable
		}
		w.Files[a.Path] = f
	}
	if err := agentgithub.Validate(w.Files); err != nil {
		return err
	}
	w.Edits++
	w.Phase = "edited"
	w.invalidate()
	return nil
}

func page(text string, offset int) (map[string]any, error) {
	if offset < 0 || offset > len(text) {
		return nil, errors.New("invalid byte offset")
	}
	rest := text[offset:]
	if len(rest) > 0 && !utf8.RuneStart(rest[0]) {
		return nil, errors.New("offset must start a UTF-8 character")
	}
	size := min(len(rest), 8192)
	for size < len(rest) && !utf8.RuneStart(rest[size]) {
		size--
	}
	out := map[string]any{"chunk": rest[:size], "bytes": len(text)}
	if size < len(rest) {
		out["nextOffset"] = offset + size
	}
	return out, nil
}

func (s *workspaceStore) patch(w *workspace) agentgithub.Patch {
	return agentgithub.Patch{Repository: s.config.Repository, Base: s.config.Base, SHA: w.SHA, Task: w.Task, Revision: w.Revision, Verified: w.Verified, OutputDigest: w.OutputDigest, Original: w.Original, Files: w.Files}
}

func (s *workspaceStore) review(w *workspace) (string, error) {
	return s.patch(w).Review()
}
