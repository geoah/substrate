package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/vocabulary"
)

type functionRunner interface {
	Warm(context.Context, runner.Spec) error
	Invoke(context.Context, runner.Spec, runner.Input, runner.Backend) (*runner.Result, error)
	Reconcile(context.Context, string, []runner.Spec)
}

type functionWorkers struct {
	client       *runner.Worker
	repositories map[string]bool
}

// WithFunctionWorkers selects a worker by immutable repository id. A change
// of authority cannot move a repository back into the server process.
func WithFunctionWorkers(directory string, repositories []string) (Option, error) {
	if !filepath.IsAbs(directory) || strings.ContainsRune(directory, 0) || len(repositories) == 0 {
		return nil, errors.New("SUBSTRATE_FUNCTION_WORKER_DIR must be an absolute directory and SUBSTRATE_FUNCTION_WORKER_REPOSITORIES must select repositories")
	}
	selected := make(map[string]bool, len(repositories))
	for _, raw := range repositories {
		id := strings.TrimSpace(raw)
		all := id == "*" && len(repositories) == 1
		if selected[id] || !all && !vocabulary.ValidRepositoryID(id) {
			return nil, errors.New("SUBSTRATE_FUNCTION_WORKER_REPOSITORIES must contain distinct repository ids or * alone")
		}
		selected[id] = true
	}
	return func(o *options) {
		o.workers = functionWorkers{client: &runner.Worker{Directory: directory}, repositories: selected}
	}, nil
}

func (ds *dataset) usesFunctionWorker() bool {
	selected := ds.svc.workers.repositories
	return selected["*"] || selected[ds.info.ID]
}

// Admission, nested calls, background work and retirement must all take
// the same route. A failed worker request never changes that decision.
func (ds *dataset) functionRunner() functionRunner {
	if ds.usesFunctionWorker() {
		return ds.svc.workers.client
	}
	return runner.Shared
}

// workerGrant covers what the installation key alone cannot distinguish,
// including a change to where effects can land or which inputs get injected.
// Hash declarations only. A resolved credential never enters a grant.
func workerGrant(fn *vocabulary.Function, reg *vocabulary.Registry, spec runner.Spec) (string, error) {
	pkg, ok := reg.PackageByName(fn.Package)
	if !ok {
		return "", runner.ErrRetired
	}
	grant := struct {
		Installation string
		Source       string
		Function     vocabulary.Function
		Inputs       map[string]vocabulary.BundleInput
		OAuth2       *vocabulary.BundleOAuth2
	}{Installation: spec.Key(), Source: pkg.Source, Function: *fn}
	// Source and modules already enter the installation key. Definition
	// duplicates the parsed function fields, including the source.
	grant.Function.Source = ""
	grant.Function.Definition = nil
	if b := pkg.Bundle; b != nil {
		grant.Inputs, grant.OAuth2 = b.Inputs, b.OAuth2
	}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(grant); err != nil {
		return "", fmt.Errorf("encode function grant: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CheckWorkerGrant runs after the worker client has registered this call
// for cancellation, before the worker sees source or input. A publish that
// retired the grant earlier is visible here. A later one cancels the call
// through Reconcile, even if the function's source did not change.
func (b *callBackend) CheckWorkerGrant(spec runner.Spec) error {
	ds := b.inv.ds
	if spec.Repository != ds.info.ID || spec.Function != b.fn.Identity() || spec.Grant == "" {
		return runner.ErrRetired
	}
	reg := ds.registry()
	if err := ds.unsettledErr(); err != nil {
		return err
	}
	fn, err := reg.ResolveFunction(spec.Function)
	if err == nil {
		live := ds.runnerSpecIn(fn, reg)
		if live.Refusal == nil && live.Grant == spec.Grant {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", runner.ErrRetired, spec.Function)
}

// The server pins both the request and its credential before the body gets
// control. A child call receives a fresh backend with its own reservation.
func (b *callBackend) bindWorkerRequest(charge *operatorCharge, args any) {
	if charge != nil && charge.workerKey != "" {
		b.operatorRequest = func(ctx context.Context) (any, error) {
			return b.workerOperator(ctx, args, charge.workerKey)
		}
	}
}

// OperatorRequest consumes the grant on the first attempt, even on error.
// The host-call loop serves requests serially.
func (b *callBackend) OperatorRequest(ctx context.Context) (any, error) {
	request := b.operatorRequest
	if request == nil {
		return nil, runner.ErrCallForbidden
	}
	b.operatorRequest = nil
	return request(ctx)
}
