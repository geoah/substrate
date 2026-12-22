package main

import (
	"context"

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

// editedDraft names the nested guides that cover an edited file.
type editedDraft struct {
	checkpoint
	Guides []string `json:"guides"`
}

// opened builds the answer to workspace_open. Call it without holding mu.
func (s *workspaceStore) opened(ctx context.Context, c checkpoint) any {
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
	return mcp.LargeResult{Value: out}
}
