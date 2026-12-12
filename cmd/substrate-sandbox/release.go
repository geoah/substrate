package main

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentlambda"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
)

// The release broker is optional. Neither a model nor a build can supply
// credentials, choose the destination or upload bytes to this interface.
type releaseConfig struct {
	Environment     string `json:"environment"`
	FunctionARN     string `json:"functionArn"`
	Alias           string `json:"alias"`
	CredentialsFile string `json:"credentialsFile"`
}

type releaseTarget interface {
	Alias(context.Context) (agentlambda.Alias, error)
	Version(context.Context, string) (agentlambda.Version, error)
	Publish(context.Context, string, []byte) (agentlambda.Version, error)
	Switch(context.Context, string, string) (agentlambda.Alias, error)
	Healthy(context.Context, string, string) error
}

var environmentName = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9._-]{0,62}$")

func (p project) releaseTarget() (releaseTarget, error) {
	c := p.Release
	if c == nil {
		return nil, nil
	}
	if p.ArtifactPath == "" || !environmentName.MatchString(c.Environment) {
		return nil, errors.New("release requires an artifact path and named environment")
	}
	target, err := agentlambda.New(c.FunctionARN, c.Alias, c.CredentialsFile)
	if err != nil {
		return nil, err
	}
	return target, nil
}

// The owner sees all fields of a release plan. Only the engine adds the
// private scope and the time limit. The worker reconstructs the entire
// plan before making a change, including immutable version digests.
type releasePlan struct {
	Task             string `json:"task"`
	Revision         int    `json:"revision"`
	Environment      string `json:"environment"`
	FunctionARN      string `json:"functionArn"`
	Alias            string `json:"alias"`
	Artifact         string `json:"artifact"`
	PreviousVersion  string `json:"previousVersion"`
	PreviousDigest   string `json:"previousDigest"`
	AliasRevision    string `json:"aliasRevision"`
	LatestRevision   string `json:"latestRevision,omitempty"`
	CandidateVersion string `json:"candidateVersion,omitempty"`
}

type releaseArgs struct {
	releasePlan
	Scope     string    `json:"_scope"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type releaseEvent struct {
	At    time.Time `json:"at"`
	Phase string    `json:"phase"`
}

type releaseReceipt struct {
	Plan             releasePlan    `json:"plan"`
	ExpiresAt        time.Time      `json:"expiresAt"`
	Candidate        string         `json:"candidateVersion,omitempty"`
	ActiveRevision   string         `json:"activeRevision,omitempty"`
	RestoredRevision string         `json:"restoredRevision,omitempty"`
	Phase            string         `json:"phase"`
	History          []releaseEvent `json:"history"`
}

func (s *workspaceStore) releaseTools() []mcp.Tool {
	const common = "task revision environment functionArn alias artifact previousVersion previousDigest aliasRevision"
	tool := func(name, description, fields string) mcp.Tool {
		read := name == "release_status"
		return mcp.Tool{
			Name: name, Title: strings.ReplaceAll(name, "_", " "), Description: description,
			Hints: mcp.Hints{ReadOnly: read, Idempotent: read}, Input: workInput(fields, ""),
			Run: func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				var a releaseArgs
				if err := strictjson.DecodeBytes(raw, &a, false); err != nil {
					return nil, err
				}
				return s.release(ctx, name, a)
			},
		}
	}
	return []mcp.Tool{
		tool("release_status", "Read the live Lambda alias and saved receipt. Copy deploy or rollback fields exactly for a new approval. A saved phase is historical. Check the live version for drift.", "task revision"),
		tool("release_deploy", "Request approval to publish this verified ZIP and move the configured alias after a health check. Failed live health triggers conditional rollback. Inspect release_status after interruption.", common+" latestRevision"),
		tool("release_rollback", "Request approval to restore this deployment's previous immutable version and verify the alias. Copy rollback from release_status.", common+" candidateVersion"),
	}
}

type releaseStatus struct {
	Live     agentlambda.Alias    `json:"live"`
	Serving  agentlambda.Version  `json:"serving"`
	Latest   *agentlambda.Version `json:"latest,omitempty"`
	Deploy   *releasePlan         `json:"deploy,omitempty"`
	Rollback *releasePlan         `json:"rollback,omitempty"`
	Receipt  *releaseReceipt      `json:"receipt,omitempty"`
}

func (s *workspaceStore) releaseStatus(ctx context.Context, w *workspace) (releaseStatus, error) {
	r := w.Release
	out := releaseStatus{Receipt: r}
	alias, err := s.lambda.Alias(ctx)
	if err != nil {
		return out, err
	}
	out.Live = alias
	current, err := s.lambda.Version(ctx, alias.Version)
	if err != nil {
		return out, err
	}
	out.Serving = current
	if r != nil {
		plan := r.Plan
		// A restart between Switch and checkpoint may leave the new
		// revision unknown. Only a fresh, explicit rollback can use it.
		if r.Candidate != "" && alias.Version == r.Candidate && current.Digest == plan.Artifact &&
			(r.ActiveRevision == "" || alias.Revision == r.ActiveRevision) && r.RestoredRevision == "" &&
			(r.Phase == "switching" || r.Phase == "deployed" || r.Phase == "rollingBack" || r.Phase == "unhealthy" || r.Phase == "rollbackUnverified") {
			plan.AliasRevision, plan.LatestRevision, plan.CandidateVersion = alias.Revision, "", r.Candidate
			out.Rollback = &plan
		}
		// A known immutable candidate may finish readiness checks after
		// the first request timed out. Continuing never publishes again.
		if r.Phase == "candidate" && alias.Version == plan.PreviousVersion && alias.Revision == plan.AliasRevision && current.Digest == plan.PreviousDigest && current.Ready {
			out.Deploy = &plan
		}
		if r.Phase != "publishing" {
			return out, nil
		}
	}
	latest, err := s.lambda.Version(ctx, "")
	if err != nil {
		return out, err
	}
	out.Latest = &latest
	if r == nil && current.Ready && latest.Ready && w.Verified && w.Artifact != "" && len(w.Build) > 0 && digest(w.Build) == w.Artifact {
		cfg := s.config.Release
		out.Deploy = &releasePlan{
			Task: w.Task, Revision: w.Revision, Environment: cfg.Environment, FunctionARN: cfg.FunctionARN, Alias: cfg.Alias,
			Artifact: w.Artifact, PreviousVersion: alias.Version, PreviousDigest: current.Digest, AliasRevision: alias.Revision, LatestRevision: latest.Revision,
		}
	}
	return out, nil
}

var errReleaseChanged = errors.New("release expired, unavailable or changed. Read release_status before requesting approval")

func (s *workspaceStore) release(ctx context.Context, name string, a releaseArgs) (any, error) {
	if !scopePattern.MatchString(a.Scope) || s.lambda == nil {
		return nil, errReleaseChanged
	}
	if !s.mu.TryLock() {
		return nil, errors.New("workspace worker busy")
	}
	defer s.mu.Unlock()
	w, err := s.load(a.Scope)
	if err != nil {
		return nil, err
	}
	if w == nil || w.Task != a.Task || w.Revision != a.Revision {
		return nil, errStale
	}
	if name != "release_status" {
		now := s.now()
		if !a.ExpiresAt.After(now) || a.ExpiresAt.After(now.Add(10*time.Minute)) {
			return nil, errReleaseChanged
		}
		// Bound the request even if the worker clock or client deadline
		// differs from the engine's. Recovery after a confirmed switch
		// has its own short deadline.
		ctx, cancel := context.WithTimeout(ctx, min(a.ExpiresAt.Sub(now), w.ExpiresAt.Sub(now)))
		defer cancel()
		return s.changeRelease(ctx, name, w, a)
	}
	return s.releaseStatus(ctx, w)
}

func (s *workspaceStore) changeRelease(ctx context.Context, name string, w *workspace, a releaseArgs) (any, error) {
	status, err := s.releaseStatus(ctx, w)
	if err != nil {
		return nil, err
	}
	op := releaseOperation{workspaceStore: s, w: w, a: a}
	switch name {
	case "release_deploy":
		if status.Deploy == nil || *status.Deploy != a.releasePlan || !w.Verified || len(w.Build) == 0 || digest(w.Build) != a.Artifact {
			return nil, errReleaseChanged
		}
		err = op.deploy(ctx)
	case "release_rollback":
		if status.Rollback == nil || *status.Rollback != a.releasePlan {
			return nil, errReleaseChanged
		}
		err = op.restore(ctx, status.Live)
	default:
		return nil, errReleaseChanged
	}
	if err != nil {
		return nil, err
	}
	return w.Release, nil
}
