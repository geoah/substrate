package engine

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// machineConnectWait is how long a person waits for a machine to be tried.
const machineConnectWait = 45 * time.Second

func setCheckoutHeaders(headers http.Header, env *erow, token string) {
	headers.Set("X-Substrate-Checkout-Token", token)
	headers.Set("X-Substrate-Checkout-Pin", agentgithub.CheckoutPin(propString(env, "repository"), propString(env, "base"), propString(env, "directory")))
}

// ownersMachine refuses everybody but a person's own hand, and answers with the
// machine they mean.
func (ds *dataset) ownersMachine(ctx context.Context, actor substrate.Actor, id string) (*erow, error) {
	ty, err := ds.resolveType(vocabulary.KindLLMEnvironmentProvider)
	if err != nil {
		return nil, err
	}
	actor = ds.personActorFor(ctx, actor)
	if !ds.personalControl(ctx, ds.db, actor) {
		return nil, fmt.Errorf("%w: only the owner controls machines", substrate.ErrForbidden)
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return nil, err
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: ty.Identity, ID: id})
	if err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil {
		return nil, fmt.Errorf("%w: environmentprovider %s", substrate.ErrNotFound, id)
	}
	if !isMachine(row) {
		return nil, fmt.Errorf("%w: this provider is reached by the addresses of its workers", substrate.ErrValidation)
	}
	return row, nil
}

// NewMachineToken makes the token that a machine's agent connects with. It ends
// the one before and the link that was opened with it.
func (ds *dataset) NewMachineToken(ctx context.Context, actor substrate.Actor, provider string) (string, error) {
	row, err := ds.ownersMachine(ctx, actor, provider)
	if err != nil {
		return "", err
	}
	token := machine.NewToken(ds.info.ID, row.ID)
	err = ds.inTx(ctx, actor, false, func(t *txn) error {
		if !t.personalAgentDecision() {
			return fmt.Errorf("%w: only the owner controls machines", substrate.ErrForbidden)
		}
		live, err := t.loadRow(row.ref(), false)
		if err != nil {
			return err
		}
		if !isMachine(live) || propString(live, "connect") != connectAgent {
			return fmt.Errorf("%w: only a machine with an installed agent connects with a token", substrate.ErrValidation)
		}
		before := live.clone()
		if err := t.noteMachine(live, map[string]any{
			"tokenHash": machine.TokenHash(token), "status": machineWaiting,
			"statusDetail": nil, "machine": nil, "lastSeen": nil,
		}); err != nil {
			return err
		}
		if live, err = t.loadRow(row.ref(), false); err != nil {
			return err
		}
		return t.unbindMachine(before, live)
	})
	if err != nil {
		return "", err
	}
	ds.machines.drop(row.ID)
	ds.machines.changed()
	return token, nil
}

// CheckMachineToken refuses a token that is not its machine's current one, and
// one of a machine that is paused. While an agent answers on the machine's link,
// no other gets in: two that hold one token would end each other's link by turns.
func (ds *dataset) CheckMachineToken(ctx context.Context, token string) error {
	row, err := ds.machineOfToken(ctx, token)
	if err != nil {
		return err
	}
	if worker := ds.machines.worker(row.ID); worker != nil && worker.reach == machineReach(row) && worker.held(ctx) {
		return fmt.Errorf("%w: another agent is connected as this machine. Stop that one, or make a new token for this one", substrate.ErrConflict)
	}
	return nil
}

func (ds *dataset) machineOfToken(ctx context.Context, token string) (*erow, error) {
	repository, provider, ok := machine.ParseToken(token)
	if !ok || repository != ds.info.ID {
		return nil, substrate.ErrAuth
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: provider})
	if err != nil {
		return nil, err
	}
	if !isMachine(row) || propString(row, "connect") != connectAgent ||
		subtle.ConstantTimeCompare([]byte(propString(row, "tokenHash")), []byte(machine.TokenHash(token))) != 1 {
		return nil, substrate.ErrAuth
	}
	if row.Props["enabled"] != true {
		return nil, fmt.Errorf("%w: the machine is paused", substrate.ErrUnavailable)
	}
	return row, nil
}

// AcceptMachine takes over the link that a machine's agent opened with token.
// Where it answers an error, the link is closed.
func (ds *dataset) AcceptMachine(ctx context.Context, token string, link substrate.MachineLink) error {
	row, err := ds.machineOfToken(ctx, token)
	if err == nil {
		// An agent is back before the first pass after a boot.
		err = ds.KeepMachines(ctx)
	}
	if err == nil {
		err = fmt.Errorf("%w: the machine cannot be taken up yet", substrate.ErrUnavailable)
		if worker := ds.machines.workerFor(ctx, row); worker != nil && worker.offer(link) {
			return nil
		}
	}
	_ = link.Close()
	return err
}

// ConnectMachine tries a machine now and answers with how it stands then.
func (ds *dataset) ConnectMachine(ctx context.Context, actor substrate.Actor, provider string) (*substrate.MachineStatus, error) {
	row, err := ds.ownersMachine(ctx, actor, provider)
	if err != nil {
		return nil, err
	}
	if row.Props["enabled"] != true {
		return nil, fmt.Errorf("%w: resume the machine first", substrate.ErrValidation)
	}
	if err := ds.KeepMachines(ctx); err != nil {
		return nil, err
	}
	if worker := ds.machines.workerFor(ctx, row); worker != nil {
		worker.retry(ctx)
	}
	if row, err = ds.loadRowDB(ctx, row.ref()); err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil {
		return nil, fmt.Errorf("%w: environmentprovider %s", substrate.ErrNotFound, provider)
	}
	out := &substrate.MachineStatus{
		Provider: row.ID, Status: propString(row, "status"),
		StatusDetail: propString(row, "statusDetail"), OfferedHostKey: propString(row, "offeredHostKey"),
	}
	out.LastSeen = timeOf(row, "lastSeen")
	return out, nil
}

func timeOf(row *erow, prop string) *time.Time {
	at, err := time.Parse(time.RFC3339Nano, propString(row, prop))
	if err != nil {
		return nil
	}
	return &at
}

// retry has the worker try now, and returns once it has or the wait is over.
func (w *machineWorker) retry(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, machineConnectWait)
	defer cancel()
	tried := make(chan struct{})
	select {
	case w.retries <- tried:
	case <-w.done:
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-tried:
	case <-w.done:
	case <-ctx.Done():
	}
}

// PrepareEnvironment prepares an environment on a machine anew.
func (ds *dataset) PrepareEnvironment(ctx context.Context, actor substrate.Actor, id string) (*substrate.EnvironmentStatus, error) {
	ref := eref{Kind: vocabulary.KindLLMEnvironment, ID: id}
	env, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		return nil, err
	}
	if env == nil || env.DeletedAt != nil {
		return nil, fmt.Errorf("%w: environment %s", substrate.ErrNotFound, id)
	}
	provider := propRefID(env.Props["environmentProvider"])
	if _, err := ds.ownersMachine(ctx, actor, provider); err != nil {
		if errors.Is(err, substrate.ErrNotFound) {
			return nil, fmt.Errorf("%w: this environment runs on no machine", substrate.ErrValidation)
		}
		return nil, err
	}
	if env.Props["enabled"] != true {
		return nil, fmt.Errorf("%w: resume the environment first", substrate.ErrValidation)
	}
	if _, err := ds.machineLink(ctx, id); err != nil {
		return nil, err
	}
	status := machine.Status{}
	err = errMachineAway
	if worker := ds.machines.worker(provider); worker != nil {
		status, err = worker.prepare(ctx, id)
	}
	if errors.Is(err, errMachineAway) {
		return nil, noLinkError{"the machine does not answer"}
	}
	if err != nil {
		return nil, err
	}
	return &substrate.EnvironmentStatus{
		Environment: id, Status: string(status.State), StatusDetail: ownersText(status.Detail, 2000), StatusAt: timeOf(env, "statusAt"),
	}, nil
}

var errEnvironmentMoved = fmt.Errorf("%w: the environment changed meanwhile, try again", substrate.ErrConflict)

// prepareAnswer is what became of an owner's word to prepare an environment.
type prepareAnswer struct {
	status machine.Status
	err    error
}

// prepare has the worker prepare an environment anew in its next pass, and
// returns what the machine says of it. Only the worker sends secrets for a
// preparation: it alone knows which commands the machine has.
func (w *machineWorker) prepare(ctx context.Context, id string) (machine.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, machineConnectWait)
	defer cancel()
	answer := make(chan prepareAnswer, 1)
	w.mu.Lock()
	if w.asked == nil {
		w.asked = map[string][]chan prepareAnswer{}
	}
	w.asked[id] = append(w.asked[id], answer)
	w.mu.Unlock()
	w.wake()
	select {
	case got := <-answer:
		return got.status, got.err
	case <-w.done:
	case <-ctx.Done():
		w.mu.Lock()
		w.asked[id] = slices.DeleteFunc(w.asked[id], func(c chan prepareAnswer) bool { return c == answer })
		w.mu.Unlock()
	}
	return machine.Status{}, errMachineAway
}

// takeAsked are the environments that an owner asked to prepare, each once.
func (w *machineWorker) takeAsked() map[string][]chan prepareAnswer {
	w.mu.Lock()
	defer w.mu.Unlock()
	asked := w.asked
	w.asked = map[string][]chan prepareAnswer{}
	return asked
}

func answerAsked(waiting []chan prepareAnswer, status machine.Status, err error) {
	for _, c := range waiting {
		c <- prepareAnswer{status, err}
	}
}

// noLinkError says why a machine cannot be used now, in words that an agent
// passes on.
type noLinkError struct{ text string }

func (e noLinkError) Error() string { return e.text }

func (noLinkError) Unwrap() error { return substrate.ErrUnavailable }
