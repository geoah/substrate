package engine

// WHO PAYS FOR A RUN. A provider row bills one of three ways, and a run that
// starts on a plan (a subscription, or a plan's monthly credits) is never
// moved to anything else: not when the plan is spent, not when its sign-in
// ends, not for a title, a summary or an agent it calls. It stops and says
// so. A row that declares neither field is an API key row and takes none of
// these paths.

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	authTypeAPIKey = "apikey"
	authTypeOAuth2 = "oauth2"

	billingModeSubscription = "subscription"
	billingModePlanCredits  = "plancredits"
	billingModeMetered      = "apikey"
)

func providerAuthType(row *erow) string {
	if row != nil {
		if s := propString(row, "authType"); s != "" {
			return s
		}
	}
	return authTypeAPIKey
}

func providerBillingMode(row *erow) string {
	if row != nil {
		if s := propString(row, "billingMode"); s != "" {
			return s
		}
	}
	if providerAuthType(row) == authTypeOAuth2 {
		return billingModeSubscription
	}
	return billingModeMetered
}

// planBilled reports whether mode is paid by a plan rather than by the call.
func planBilled(mode string) bool {
	return mode == billingModeSubscription || mode == billingModePlanCredits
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

// checkSubscriptionHolder holds a subscription to the person who signed in.
// Everyone who may write in the repository can name the row, and a plan is
// one person's: the run is refused when anyone else started it, continued it
// or joined it. Work nobody started (a trigger's, a schedule's) runs only
// while that person is the repository's only one, since otherwise it may be
// somebody else's.
func (ds *dataset) checkSubscriptionHolder(ctx context.Context, row *erow) error {
	sess, _ := row.Props["oauthSession"].(map[string]any)
	holder := propRefID(sess["connectedBy"])
	refuse := func(why string) error {
		return &planRefusal{
			cause: substrate.CauseProviderRejected,
			err: fmt.Errorf("%w: the subscription on llm/provider %q serves only the person who signed in to it: %s",
				substrate.ErrForbidden, row.ID, why),
		}
	}
	if holder == "" {
		return refuse("nobody is named as having done so; sign in again on Providers")
	}
	// Those who joined are stored under their own actors (heldto.go); only a
	// request's own person is named by its identity.
	persons := slices.Clone(heldPersons(ctx))
	if p := substrate.OnBehalfOfFrom(ctx); substrate.IsPerson(p) {
		if stored, _ := ctx.Value(heldBehalfKey{}).(substrate.Actor); stored != p {
			p = ds.personActorFor(ctx, p)
		}
		persons = append(persons, p)
	}
	if len(persons) == 0 {
		actors, err := personActorsOf(ctx, ds.db, ds.info.ID)
		if err != nil {
			return err
		}
		if len(actors) != 1 || actorID(actors[0].key) != holder {
			return refuse("this run was started by nobody, in a repository other people use")
		}
		return nil
	}
	if slices.ContainsFunc(persons, func(p substrate.Actor) bool {
		return actorID(p) != holder
	}) {
		return refuse("somebody else started or joined this run")
	}
	return nil
}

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

// newProviderClient opens the client a run's calls go out on.
func (ds *dataset) newProviderClient(pc *providerConfig) (llm.Client, error) {
	if pc.authType == authTypeOAuth2 {
		return &oauthLLMClient{ds: ds, providerID: pc.id, baseCfg: pc.cfg}, nil
	}
	return llm.New(pc.wire, pc.cfg)
}

// admitProviderBilling holds an llm/provider row's sign-in and billing fields
// to the combinations that can keep what they say.
func (t *txn) admitProviderBilling(id string, props map[string]any) error {
	row := &erow{ID: id, Props: props}
	refuse := func(format string, args ...any) error {
		return fmt.Errorf("%w: llm/provider row %q "+format, append([]any{substrate.ErrValidation, id}, args...)...)
	}
	mode, wire := providerBillingMode(row), propString(row, "wire")
	if providerAuthType(row) == authTypeOAuth2 {
		switch {
		case wire != string(llm.WireOpenAIResponses):
			return refuse("with authType %s must use wire %s", authTypeOAuth2, llm.WireOpenAIResponses)
		case mode != billingModeSubscription:
			return refuse("with authType %s must use billingMode %s", authTypeOAuth2, billingModeSubscription)
		case propString(row, "apiKey") != "":
			return refuse("with authType %s must not store an apiKey", authTypeOAuth2)
		case len(objectRows(props["headers"])) > 0:
			// A header could carry another key beside the sign-in.
			return refuse("with authType %s takes no headers", authTypeOAuth2)
		}
		if base := propString(row, "baseURL"); base != "" {
			if err := validateProviderSIWCBaseURL(base, t.ds.siwcAPIHost(), t.ds.siwcAllowHTTP()); err != nil {
				return refuse("%w", err)
			}
		}
	} else {
		if mode == billingModeSubscription {
			return refuse("with billingMode %s must use authType %s", billingModeSubscription, authTypeOAuth2)
		}
		if propString(row, "oauthAccessToken") != "" || propString(row, "oauthRefreshToken") != "" {
			return refuse("is signed in to a subscription: disconnect it before the row uses a key")
		}
	}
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
