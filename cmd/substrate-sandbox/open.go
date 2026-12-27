package main

import (
	"context"
	"maps"
	"path"

	"github.com/geoah/substrate/internal/mcp"
)

// openedDraft is workspace_open's answer in worktree mode: the checkpoint at
// the top level, where the server reads it, and what a run would otherwise
// call workspace_status for.
type openedDraft struct {
	checkpoint
	Repository             string          `json:"repository"`
	Base                   string          `json:"base"`
	Command                string          `json:"command"`
	Image                  string          `json:"image"`
	AllowExec              bool            `json:"allowExec"`
	AllowedExecPrefixes    []string        `json:"allowedExecPrefixes,omitempty"`
	BackgroundCheckSeconds int             `json:"backgroundCheckSeconds"`
	Instructions           string          `json:"instructions,omitempty"`
	Setup                  string          `json:"setup,omitempty"`
	Review                 string          `json:"review,omitempty"`
	MaxExecutions          int             `json:"maxExecutions,omitempty"`
	Prepared               *preparedStatus `json:"prepared,omitempty"`
	Guides                 *repoGuides     `json:"guides,omitempty"`
}

// editedDraft names the nested guides that cover an edited file, and holds the
// next part of what no answer has given yet.
type editedDraft struct {
	checkpoint
	ScreenshotMarkdown string     `json:"screenshotMarkdown,omitempty"`
	Guides             []string   `json:"guides,omitempty"`
	Guide              *guidePart `json:"guide,omitempty"`
}

// edited builds the answer to an edit.
func (s *workspaceStore) edited(ctx context.Context, w *workspace, a workspaceArgs) any {
	out := editedDraft{checkpoint: w.checkpoint}
	if a.Screenshot != "" {
		out.ScreenshotMarkdown = s.screenshotMarkdown(w, a.Path)
	}
	guides := s.guidesFor(ctx, w.SHA, a.Path)
	for _, f := range guides {
		if path.Dir(f.path) != "." {
			out.Guides = append(out.Guides, f.path)
		}
	}
	out.Guide = s.handGuide(ctx, a, nil, guides, func(part *guidePart) bool {
		out.Guide = part
		return encodedTwice(out) < maxOpenedBytes
	})
	switch {
	case out.Guide != nil:
		return mcp.LargeResult{Value: out}
	case len(out.Guides) > 0 || out.ScreenshotMarkdown != "":
		return out
	}
	return w.checkpoint
}

// lookedAt adds the next part of a guide to the answer that a read or a search
// gave about file, which need not exist where the call is about a folder.
func (s *workspaceStore) lookedAt(ctx context.Context, w *workspace, a workspaceArgs, file string, answer any, err error) (any, error) {
	out, ok := answer.(map[string]any)
	if err != nil || !ok {
		return answer, err
	}
	part := s.handGuide(ctx, a, maps.Clone(out), s.guidesFor(ctx, w.SHA, file), func(part *guidePart) bool {
		out["guide"] = part
		return encodedTwice(out) < maxOpenedBytes
	})
	if part == nil {
		delete(out, "guide")
		return out, nil
	}
	return mcp.LargeResult{Value: out}, nil
}

// opened builds the answer to workspace_open. Call it without holding mu.
func (s *workspaceStore) opened(ctx context.Context, scope string, c checkpoint) any {
	cfg := s.config.Worktree
	if cfg == nil {
		return c
	}
	out := openedDraft{
		checkpoint: c, Repository: s.config.Repository, Base: s.config.Base,
		Command: s.config.Check, Image: s.image,
		AllowExec: s.config.AllowExec, AllowedExecPrefixes: s.config.AllowedExecPrefixes,
		BackgroundCheckSeconds: cfg.backgroundTimeout(),
		Prepared:               s.guests.status(ctx, c.SHA),
	}
	if p := s.config.Profile; p != nil {
		out.Instructions, out.Setup, out.Review, out.MaxExecutions = p.Instructions, p.Setup, p.Review, p.MaxExecutions
	}
	if out.Guides = s.repoGuides(ctx, c.SHA); out.Guides != nil {
		out.Guides.fit(&out)
	}
	s.mu.Lock()
	s.beginGuides(scope, out.Guides)
	s.mu.Unlock()
	return mcp.LargeResult{Value: out}
}
