package main

import (
	"context"
	"errors"
	"time"

	"github.com/geoah/substrate/internal/agentlambda"
)

// Persist intent before every remote mutation. The receipt and the
// immutable build share a single atomic workspace checkpoint.
type releaseOperation struct {
	*workspaceStore
	w *workspace
	a releaseArgs
}

func (op releaseOperation) record(phase string) error {
	r := op.w.Release
	r.Phase = phase
	r.History = append(r.History, releaseEvent{At: op.now(), Phase: phase})
	return op.save(op.a.Scope, op.w)
}

func (op releaseOperation) fail(phase, message string) error {
	if err := op.record(phase); err != nil {
		return err
	}
	return errors.New(message)
}

func (op releaseOperation) authorized(ctx context.Context) bool {
	now := op.now()
	return ctx.Err() == nil && now.Before(op.a.ExpiresAt) && now.Before(op.w.ExpiresAt)
}

func (op releaseOperation) deploy(ctx context.Context) error {
	a := op.a
	if !op.authorized(ctx) || op.lambda.Healthy(ctx, a.Alias, a.PreviousVersion) != nil {
		return errors.New("current alias health unverified. Deployment refused")
	}
	if op.w.Release == nil {
		op.w.Release = &releaseReceipt{Plan: a.releasePlan, ExpiresAt: a.ExpiresAt}
		if err := op.record("publishing"); err != nil {
			return err
		}
		if !op.authorized(ctx) {
			return op.fail("blocked", "approval expired before publication")
		}
		candidate, err := op.lambda.Publish(ctx, a.LatestRevision, op.w.Build)
		if err != nil {
			// A timeout can mean the version was created. Without a known
			// immutable version we cannot safely promote or publish again.
			return errors.New("publication uncertain. Inspect release_status and the function's published versions before starting a new task")
		}
		if candidate.Digest != a.Artifact || candidate.Number == "" || candidate.Number == a.PreviousVersion {
			return op.fail("blocked", "published version does not match the approved artifact")
		}
		op.w.Release.Candidate = candidate.Number
		if err := op.record("candidate"); err != nil {
			return err
		}
	}
	r := op.w.Release
	r.ExpiresAt = a.ExpiresAt
	if err := op.ready(ctx); err != nil {
		return err
	}
	if op.lambda.Healthy(ctx, r.Candidate, r.Candidate) != nil {
		return op.fail("unhealthy", "candidate health unverified. Alias unchanged")
	}
	if err := op.record("switching"); err != nil {
		return err
	}
	if !op.authorized(ctx) {
		return op.fail("blocked", "approval expired before alias switch")
	}
	active, err := op.move(ctx, a.AliasRevision, r.Candidate)
	if err != nil {
		return err
	}
	r.ActiveRevision = active.Revision

	// Once the switch has been sent, disconnecting a caller must not
	// prevent verification and the already approved compensating action.
	recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	if op.healthyAlias(recoverCtx, active) {
		return op.record("deployed")
	}
	if err := op.record("unhealthy"); err != nil {
		return err
	}
	if err := op.restore(recoverCtx, active); err != nil {
		return err
	}
	return errors.New("live health failed. Previous version restored and verified")
}

func (op releaseOperation) ready(ctx context.Context) error {
	// Publishing an immutable version may return while it is pending.
	// A known version can be checked again with a fresh approval.
	r := op.w.Release
	for attempt := range 10 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		candidate, err := op.lambda.Version(ctx, r.Candidate)
		if err != nil {
			return err
		}
		if candidate.Number != r.Candidate || candidate.Digest != op.a.Artifact {
			return op.fail("blocked", "candidate changed. Alias unchanged")
		}
		if candidate.Ready {
			return nil
		}
	}
	return errors.New("candidate is pending. Read release_status before resuming")
}

// Never resend an ambiguous switch. Read back the live version and
// revision, then probe the alias and verify that it still has that revision.
func (op releaseOperation) move(ctx context.Context, revision, target string) (agentlambda.Alias, error) {
	active, err := op.lambda.Switch(ctx, revision, target)
	if err != nil {
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		active, err = op.lambda.Alias(readCtx)
	}
	if err != nil || active.Version != target || active.Revision == revision || active.Revision == "" {
		return agentlambda.Alias{}, errors.New("alias switch unconfirmed. Inspect release_status before proceeding")
	}
	return active, nil
}

func (op releaseOperation) healthyAlias(ctx context.Context, expected agentlambda.Alias) bool {
	if op.lambda.Healthy(ctx, op.a.Alias, expected.Version) != nil {
		return false
	}
	observed, err := op.lambda.Alias(ctx)
	return err == nil && observed == expected
}

func (op releaseOperation) restore(ctx context.Context, active agentlambda.Alias) error {
	r := op.w.Release
	previous, err := op.lambda.Version(ctx, r.Plan.PreviousVersion)
	if err != nil || previous.Digest != r.Plan.PreviousDigest || !previous.Ready {
		return op.fail("rollbackUnverified", "rollback target unavailable. Check the live service")
	}
	// Only a deployment we still own may be reversed. Check the
	// revision immediately before the conditional write as well.
	current, err := op.lambda.Alias(ctx)
	if err != nil || current != active || current.Version != r.Candidate {
		return op.fail("rollbackUnverified", "alias changed or unavailable. No rollback sent")
	}
	if op.a.CandidateVersion != "" && !op.authorized(ctx) {
		return errReleaseChanged
	}
	r.ActiveRevision = active.Revision
	r.ExpiresAt = op.a.ExpiresAt
	if err := op.record("rollingBack"); err != nil {
		return err
	}
	if ctx.Err() != nil || (op.a.CandidateVersion != "" && !op.authorized(ctx)) {
		return errReleaseChanged
	}
	restored, err := op.move(ctx, active.Revision, r.Plan.PreviousVersion)
	if err != nil {
		return op.fail("rollbackUnverified", "rollback unconfirmed. Check the live service")
	}
	r.RestoredRevision = restored.Revision
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if !op.healthyAlias(verifyCtx, restored) {
		return op.fail("rollbackUnverified", "previous version selected but live health unverified. Check the service")
	}
	return op.record("rolledBack")
}
