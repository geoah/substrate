package engine

// WHO PAYS FOR A RUN. A provider row's calls are charged to its key, or used
// from the monthly credits of a plan. A run that starts on a plan is never
// moved to anything else: not when the credits are spent, not for a title, a
// summary or an agent it calls. It stops and says so. A row that declares no
// billingMode is a key row and takes none of these paths.

import (
	"context"
	"errors"
	"fmt"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	billingModePlanCredits = "plancredits"
	billingModeMetered     = "apikey"
)

func providerBillingMode(row *erow) string {
	if row != nil {
		if s := propString(row, "billingMode"); s != "" {
			return s
		}
	}
	return billingModeMetered
}

// planBilled reports whether mode is paid by a plan rather than by the call.
func planBilled(mode string) bool {
	return mode == billingModePlanCredits
}

// planPaid is the plan pc's calls are paid by, or "" for a row paid by its
// own key or the operator's.
func (pc *providerConfig) planPaid() string {
	if pc == nil || pc.operator != nil || !planBilled(pc.billingMode) {
		return ""
	}
	return pc.billingMode
}

// billingPin is the plan a chain of work runs on.
type billingPin struct {
	provider, model, mode string
}

type billingPinKey struct{}

func withBillingPin(ctx context.Context, pin billingPin) context.Context {
	if pin.provider == "" {
		return ctx
	}
	return context.WithValue(ctx, billingPinKey{}, pin)
}

func billingPinFrom(ctx context.Context) billingPin {
	pin, _ := ctx.Value(billingPinKey{}).(billingPin)
	return pin
}

// threadBillingPin is the plan a stored thread ran on, or none.
func threadBillingPin(thread *erow) billingPin {
	mode, provider := propString(thread, "billingMode"), propString(thread, "provider")
	if !planBilled(mode) || provider == "" {
		return billingPin{}
	}
	return billingPin{provider: provider, model: propString(thread, "model"), mode: mode}
}

// resolvePinned opens the plan a chain is pinned to, or refuses. It never
// answers another row.
func (ds *dataset) resolvePinned(ctx context.Context, pin billingPin) (*providerConfig, string, error) {
	reason, err := ds.modelAvailable(ctx, pin.provider, pin.model)
	if err != nil {
		return nil, "", err
	}
	if reason == "" {
		provider, err := ds.resolveProvider(ctx, pin.provider)
		if err != nil {
			return nil, "", err
		}
		if provider.planPaid() == pin.mode {
			return provider, pin.model, nil
		}
		reason = fmt.Sprintf("llm/provider row %q no longer bills as %s", pin.provider, pin.mode)
	}
	return nil, "", fmt.Errorf("%w: this work runs on a plan that cannot run it now (%s); nothing else is charged for it, so start a new thread to run on another model",
		substrate.ErrValidation, reason)
}

// planEntryUnavailable refuses a run whose chosen llm/model record is on a
// plan that cannot run it, where an entry on a key would be passed over for
// the next one: passing over a plan would charge a key nobody chose to spend.
func (ds *dataset) planEntryUnavailable(ctx context.Context, providerID, reason string) error {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: providerID})
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil || !planBilled(providerBillingMode(row)) {
		return nil
	}
	return fmt.Errorf("%w: %s; no other model is charged in its place", substrate.ErrValidation, reason)
}

// planRefusal is a call a plan row refused before it was sent.
type planRefusal struct {
	cause string
	err   error
}

func (e *planRefusal) Error() string { return e.err.Error() }
func (e *planRefusal) Unwrap() error { return e.err }

// planRowOf is the plan-billed row a run of ag would run on, or nil: for one
// on a key, and for one that resolves to nothing, whose own check refuses it.
func (ds *dataset) planRowOf(ctx context.Context, ag *vocabulary.Agent, threadID string) (*erow, error) {
	id := billingPinFrom(ctx).provider
	if id == "" {
		var err error
		if id, _, err = ds.agentRowAndModel(ctx, ag, threadID); err != nil {
			return nil, nil //nolint:nilerr // the run's own resolution refuses it, in its words
		}
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil || row == nil || row.DeletedAt != nil || !planBilled(providerBillingMode(row)) {
		return nil, err
	}
	return row, nil
}

// admitProviderBilling holds an llm/provider row's billing fields to the
// combinations that can keep what they say.
func (t *txn) admitProviderBilling(id string, props map[string]any) error {
	row := &erow{ID: id, Props: props}
	refuse := func(format string, args ...any) error {
		return fmt.Errorf("%w: llm/provider row %q "+format, append([]any{substrate.ErrValidation, id}, args...)...)
	}
	mode, wire := providerBillingMode(row), propString(row, "wire")
	if mode == billingModePlanCredits {
		extra, _ := props["allowExtraUsage"].(bool)
		switch {
		case wire != string(llm.WireAnthropic):
			// The ceiling counts messages. Nothing counts embeddings or live
			// voice, and only this wire sells neither.
			return refuse("with billingMode %s must use wire %s", billingModePlanCredits, llm.WireAnthropic)
		case propString(row, "liveWire") != "":
			return refuse("with billingMode %s cannot carry live voice", billingModePlanCredits)
		case props["creditCeilingCents"] == nil && !extra:
			return refuse("with billingMode %s needs creditCeilingCents, or allowExtraUsage: true to accept that purchased credit pays once the plan's is spent", billingModePlanCredits)
		}
	} else {
		for _, name := range []string{"creditCeilingCents", "allowExtraUsage"} {
			if props[name] != nil {
				return refuse("declares %s, which only billingMode %s reads", name, billingModePlanCredits)
			}
		}
	}
	return nil
}

// planFailure is the cause and the words of a refusal a plan row made.
func planFailure(err error) (turnFailure, string, bool) {
	var refusal *planRefusal
	if !errors.As(err, &refusal) {
		return turnFailure{}, "", false
	}
	return turnFailure{cause: refusal.cause}, refusal.Error(), true
}
