package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The engine's agent plumbing around the loop (agentloop.go): the well-known
// llm/provider row, and the two direct entry points — the call API and chat.
// Trigger dispatch enters through functions.go's deliver/deliverFire, which
// branch on the trigger's callable kind.

// deliverToAgent runs one record delivery through the loop (deliver()'s
// agent branch, after the guard passed): the delivery is CLAIMED first
// (settlement.claim: the cursor's compare-and-swap and the delivery recorded
// as in flight, one transaction), then the envelope becomes the first user
// message and the loop's writes land incrementally under the agent's actor
// with caused_by stamped, and the claim is COMPLETED inside the transaction
// that settles the thread (agentloop.go settle, agentInvocation.complete):
// the thread's terminal status, the claim's retirement, the delivery entry
// and the run record are one commit. A concurrent dispatcher's duplicate
// loses the claim's swap and runs nothing. A loop error rides the ordinary
// retries, which find the claim, and parks by rewriting it. A crash mid-loop
// leaves the claim, which the next open parks as interrupted
// (settleInterruptedAgentRuns) and that open's first dispatcher pass reruns
// once (rerunInterruptedAgentRuns): the loop's effects are never committed
// without a recorded delivery state, and a run interrupted again waits for a
// person.
func (ds *dataset) deliverToAgent(ctx context.Context, tr *trigger, ch substrate.Change, depth int, envelope map[string]any, mode string, advance bool, settle *settlement) (deliverResult, error) {
	var res deliverResult
	claim, err := ds.claimAgentDelivery(ctx, settle)
	if err != nil {
		return res, err
	}
	user, err := json.Marshal(envelope)
	if err != nil {
		return res, err
	}
	// The run's own time is the change's, so a retried delivery renders
	// the same block (decision 0196).
	at := ch.TS
	if at.IsZero() {
		at = nowUTC()
	}
	ares, err := ds.runAgent(ctx, tr.Agent, agentInvocation{
		mode: mode, user: string(user),
		turnContext: renderTurnContext(at, ds.repositoryZone(ctx), nil),
		causedBy:    ch.Seq, causalDepth: depth,
		// The stable delivery identity (the function-trigger key shape):
		// tool idempotency keys derive from it, so a RETRIED delivery — a
		// fresh thread by construction — reproduces the same keys.
		delivery: fmt.Sprintf("%s/%s/%d", ds.info.ID, tr.ID, ch.Seq),
		complete: agentCompletion(settle, claim, advance),
	})
	if err != nil {
		return res, err
	}
	return agentResult(advance, ares), nil
}

// claimAgentDelivery writes an agent delivery's claim in its own transaction
// (settlement.claim); nil settles nothing and claims nothing.
func (ds *dataset) claimAgentDelivery(ctx context.Context, settle *settlement) (int64, error) {
	if settle == nil {
		return 0, nil
	}
	var claim int64
	err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		id, err := settle.claim(t)
		claim = id
		return err
	})
	if err != nil {
		// A claim the transaction took and rolled back is given back. A
		// retry's hold is the caller's (RetryTriggerFailure, deliverFire on a
		// pending webhook request) and outlives this attempt.
		if settle.retire == 0 {
			settle.release()
		}
		return 0, err
	}
	if settle.retire == 0 {
		settle.claimed = claim
	}
	// A pending webhook request's row now reads as in flight; the rewrite
	// committed, so a later attempt of the same fire does not repeat it.
	settle.pending = nil
	return claim, nil
}

// agentCompletion is the hook the loop runs inside the thread's settling
// transaction (agentloop.go settle): the claim retires with the run record
// there. nil when nothing settles.
func agentCompletion(settle *settlement, claim int64, advance bool) func(t *txn, ares *substrate.AgentResult) error {
	if settle == nil {
		return nil
	}
	return func(t *txn, ares *substrate.AgentResult) error {
		return settle.complete(t, claim, agentResult(advance, ares))
	}
}

// agentResult is a settled agent delivery's outcome: ran when the loop
// applied any effect, moved when the dispatch owned the cursor.
func agentResult(advance bool, ares *substrate.AgentResult) deliverResult {
	res := deliverResult{moved: advance, effects: ares.EffectsByAction, thread: ares.Thread}
	if ares.Effects > 0 {
		res.ran = 1
	}
	return res
}

// agentFire runs one schedule/webhook fire through the loop, deliverFire's
// agent branch, under the same claim-then-complete protocol as
// deliverToAgent: the fire state moves with the claim before the loop, so a
// concurrent dispatcher's duplicate loses the swap there and runs nothing.
func (ds *dataset) agentFire(ctx context.Context, tr *trigger, mode, fid string, at time.Time, envelope map[string]any, settle *settlement) (int, error) {
	// Before the claim, so a refused request parks as itself rather than as
	// an interrupted run.
	if err := ds.checkStoredWebhook(ctx, tr, fid, envelope, settle.retire); err != nil {
		return 0, err
	}
	env, err := ds.fireEnvelope(ctx, envelope, fid, at)
	if err != nil {
		return 0, err
	}
	// The door's bound for an agent holds here too: a request admitted while
	// the trigger called a function rides up to the function's 8 MiB, and a
	// retry, a resume or a rerun runs it through the callable the trigger
	// names now.
	if n := deliveredInlineBytes(env); n > maxAgentWebhookInline {
		return 0, fmt.Errorf("%w: the request carries %d inline bytes, and an agent callable reads at most 1 MiB", errAgentWebhookTooLarge, n)
	}
	// Admission under the lifecycle fence, held through the claim, the
	// loop's writes and the completion below (bundles.go).
	ctx, release, err := ds.admitCallable(ctx, tr.Agent.Package, tr.Agent.Identity())
	if err != nil {
		return 0, err
	}
	defer release()
	claim, err := ds.claimAgentDelivery(ctx, settle)
	if err != nil {
		return 0, err
	}
	user, err := json.Marshal(env)
	if err != nil {
		return 0, err
	}
	ares, err := ds.runAgent(ctx, tr.Agent, agentInvocation{
		mode: mode, user: string(user),
		turnContext: renderTurnContext(at, ds.repositoryZone(ctx), nil),
		// Stable per occurrence: a retried fire reuses the fire id, so tool
		// keys survive the retry (the functionFire key shape).
		delivery: fmt.Sprintf("%s/%s/%s", ds.info.ID, tr.ID, fid),
		complete: agentCompletion(settle, claim, false),
	})
	if err != nil {
		return 0, err
	}
	return agentResult(false, ares).ran, nil
}

// The callable lifecycle gate for agents is callableGroupBlocked (bundles.go),
// generic to functions and agents alike and re-checked under the held fence by
// admitCallable: a disabled or uninstalled bundle's agent refuses invocation on
// EVERY entry — the call API, chat, and sub-agent dispatch. Trigger dispatch
// additionally blocks bundled callables of both kinds at load
// (blockBundledCallable) and re-admits under the fence at delivery.

// CallAgent is the callable invocation API's agent half (`mode: call`):
// arbitrary input becomes the first user message, the loop runs to
// settlement, and the final reply returns with the thread id — the durable
// trace is the thread, so unlike a function call something IS minted.
func (ds *dataset) CallAgent(ctx context.Context, name string, input any) (*substrate.AgentResult, error) {
	// The request's Idempotency-Key first, before the agent is resolved or
	// admitted (idempotency.go): a stored outcome answers a repeat even after
	// the agent was disabled or uninstalled, because the first attempt ran.
	call, stored, err := ds.beginIdempotent(ctx, idemAgentCall, agentCallInput{Name: name, Input: input})
	if err != nil {
		return nil, err
	}
	if stored != nil {
		var replayed substrate.AgentResult
		if err := json.Unmarshal(stored, &replayed); err != nil {
			return nil, fmt.Errorf("decode the stored outcome: %w", err)
		}
		return &replayed, nil
	}
	// The key is consumed: the loop, its tools and its sub-agents run
	// without one, so a mutate tool's create never inherits it.
	ctx = substrate.WithoutIdempotencyKey(ctx)
	res, err := ds.callAgentOnce(ctx, name, input, call)
	if err != nil {
		// Nothing settled. The reservation goes unless the attempt opened a
		// thread, whose effects may have committed (attachThread).
		call.release(ctx)
		return nil, err
	}
	return res, nil
}

// callAgentOnce is CallAgent's one attempt: admission, the loop, and the
// idempotency reservation bound to the thread as it opens and settled in the
// thread's settling transaction, the completion hook a trigger delivery uses
// for the same reason.
func (ds *dataset) callAgentOnce(ctx context.Context, name string, input any, call *idempotentCall) (*substrate.AgentResult, error) {
	ag, err := ds.registry().ResolveAgent(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", callableRefusal(name), err)
	}
	if ag.IsExternal() {
		return nil, fmt.Errorf("%w: external agent %s does not support call mode", substrate.ErrValidation, ag.Identity())
	}
	// Admission under the lifecycle fence, held through the whole loop's writes
	// (thread, every message, settlement) — a disable draining this call waits
	// for the thread to settle before it returns (bundles.go).
	ctx, release, err := ds.admitCallable(ctx, ag.Package, ag.Identity())
	if err != nil {
		return nil, err
	}
	defer release()
	user, err := agentUserContent(input)
	if err != nil {
		return nil, err
	}
	// The reservation's lease follows the agent's own deadline from here;
	// attachThread extends it to the retention window once the thread opens.
	if err := call.extendLease(ctx, nowUTC().Add(time.Duration(ag.Budgets.DeadlineSeconds)*time.Second)); err != nil {
		return nil, err
	}
	inv := agentInvocation{mode: "call", user: user}
	if call != nil {
		inv.onThread = call.attachThread
		inv.complete = func(t *txn, res *substrate.AgentResult) error { return call.settleIn(t, res) }
		// The delivery identity the loop derives its tool keys from is the
		// client's key, not a per-call mint (runAgent's default): an external
		// effect under this call presents a downstream key that names the
		// client's attempt, so two attempts under one key are one effect to a
		// provider that honors it, and two keys are two.
		inv.delivery = call.downstreamKey(ag.Identity())
	}
	res, err := ds.runAgent(ctx, ag, inv)
	if err != nil {
		return nil, agentEntryError(err)
	}
	return res, nil
}

// agentCallInput is what an agent call's idempotency fingerprint covers: the
// agent addressed and the input as decoded.
type agentCallInput struct {
	Name  string `json:"name"`
	Input any    `json:"input"`
}

// agentEntryError shapes a loop error for the direct entries: a run that
// failed with a cause, and a sentinel the engine already classified (a lease
// conflict, a missing thread, a guard, a key the vendor refused), pass
// through; anything else, a refusal before the run began, reads as a
// validation failure of the invocation.
func agentEntryError(err error) error {
	// A run that failed after its thread opened carries its cause, which the
	// API answers by (substrate.AgentFailure).
	var failure *substrate.AgentFailure
	if errors.As(err, &failure) {
		return err
	}
	for _, sentinel := range []error{substrate.ErrConflict, substrate.ErrNotFound, substrate.ErrGuard, substrate.ErrForbidden, substrate.ErrKeyRefused, substrate.ErrValidation} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %w", substrate.ErrValidation, err)
}

// ChatAgent is the same loop with a live client attached: open or continue a
// thread against any agent with a user message, the assistant turns
// streaming through emit. No trigger, no cursor: the thread is ordinary
// data the console renders.
//
// The turn runs detached from ctx (decision 0169). Every refusal (a hidden
// agent, the fence, the spend cap, a running turn, a missing thread) comes
// back before the first event, under ctx; after that the loop runs as a
// background task of the service and ctx only carries this caller's attach,
// so a client that leaves gets ctx.Err() and the turn runs on to its settle.
//
// A message that names its own id (in.MessageID, decision 0312) is sent at
// most once: a request that repeats the id writes nothing and runs nothing,
// and is answered as an attach to the message's thread is. Such a message
// sent to a thread a chat turn runs on is not refused: it joins that turn
// (decision 0318, agentqueue.go).
//
// A message may name the pending question it answers in the person's own
// words (in.RepliesTo, decision 0327): the transaction that writes the
// message resolves the question, on either path, and nothing else resumes
// the thread for it.
func (ds *dataset) ChatAgent(ctx context.Context, actor substrate.Actor, name string, in substrate.ChatInput, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
	ag, err := ds.registry().ResolveAgent(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", callableRefusal(name), err)
	}
	if ag.HiddenFromChat {
		// The declaration's own word: an agent hidden from chat (an llm-as-judge)
		// exists to be called by other agents, and the chat surface says so
		// instead of opening a thread the console would never have offered.
		return nil, fmt.Errorf("%w: agent %s is hidden from chat: call it from another agent, or drop data.hiddenFromChat from its declaration",
			substrate.ErrValidation, ag.Identity())
	}
	if ag.IsExternal() {
		return ds.chatExternalAgent(ctx, actor, ag, in, emit)
	}
	if err := ds.validateAutonomy(ctx, actor, in.Autonomy); err != nil {
		return nil, err
	}
	normAccounts, err := ds.validateSessionChat(ctx, actor, ag, in)
	if err != nil {
		return nil, err
	}
	ag, err = chatEffort(ag, in.Effort)
	if err != nil {
		return nil, err
	}
	// A message into a thread continues its run: admitted where the hand
	// could have started it (run.go).
	if in.Thread != "" {
		if err := ds.mayContinue(ctx, actor, in.Thread, false); err != nil {
			return nil, err
		}
	}
	if in.RepliesTo != "" {
		// The question is resolved in the transaction that writes the
		// message, which only a message that names its id is written in: a
		// repeat then finds the row and resolves nothing twice.
		switch {
		case in.Thread == "":
			return nil, fmt.Errorf("%w: repliesTo names a question of a thread: send it with thread", substrate.ErrValidation)
		case in.MessageID == "":
			return nil, fmt.Errorf("%w: repliesTo needs messageId: the answer is written with the message, so the message names its id", substrate.ErrValidation)
		case !vocabulary.ValidID(in.RepliesTo):
			return nil, fmt.Errorf("%w: repliesTo %q is not a record id", substrate.ErrValidation, in.RepliesTo)
		}
	}
	if in.MessageID != "" {
		if !vocabulary.ValidID(in.MessageID) {
			return nil, fmt.Errorf("%w: messageId %q is not a record id: letters, digits and . _ ~ : @ / -, starting with a letter or a digit, at most %d characters",
				substrate.ErrValidation, in.MessageID, vocabulary.MaxIDLen)
		}
		thread, err := ds.sentMessage(ctx, actor, ag, in)
		if err != nil {
			return nil, err
		}
		if thread != "" {
			return ds.answerRepeatedSend(ctx, thread, emit)
		}
	}
	if err := ds.validateChatImages(ctx, in.Images); err != nil {
		return nil, err
	}
	if len(in.Images) == 0 {
		// stampImages omits empty lists, so replay will read nil.
		in.Images = nil
	}
	var hub *turnHub
	for attempt := 1; ; attempt++ {
		// A message that names its id joins the chat turn running on its
		// thread (decision 0318, agentqueue.go): its row is written at once
		// and this request is answered as an attach to that turn is.
		if in.Thread != "" && in.MessageID != "" {
			hub, err = ds.queueMessage(ctx, actor, ag, in)
			if hub != nil {
				return hub.attach(ctx, emit)
			}
			if err != nil && !errors.Is(err, errQueueClosed) {
				break
			}
		}
		hub, err = ds.startChatTurn(ctx, actor, ag, func(ctx context.Context) (agentInvocation, error) {
			if in.Message == "" && len(in.Images) == 0 {
				return agentInvocation{}, fmt.Errorf("%w: a chat turn needs a message", substrate.ErrValidation)
			}
			turnCtx, err := ds.chatTurnContext(ctx, ag, in, nowUTC())
			if err != nil {
				return agentInvocation{}, err
			}
			return agentInvocation{
				user: in.Message, images: in.Images, userActor: actor, messageID: in.MessageID, repliesTo: in.RepliesTo,
				turnContext: turnCtx.withRunBudget(ag), threadID: in.Thread,
				modelRecord: in.Model, reasoningEffort: in.ReasoningEffort, environment: in.Environment,
				accounts: normAccounts, accountsRestricted: len(normAccounts) > 0, handoffFrom: in.HandoffFrom,
			}, nil
		})
		// A turn took the thread between the two steps (the one an earlier
		// message started, or another send's): this message joins it. A
		// message with no id, and a thread no chat turn of this process
		// holds, are refused as busy.
		if !errors.Is(err, substrate.ErrThreadBusy) || in.Thread == "" || in.MessageID == "" || attempt == queueAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	if err != nil {
		if in.MessageID != "" {
			// A copy of this request may have landed the message since the
			// read above: the row is written in the transaction that claims
			// or opens the thread, so whichever copy lost that race is
			// refused here (a running turn, the row's own id, a cap the
			// first copy filled) and finds the row now.
			thread, rerr := ds.sentMessage(ctx, actor, ag, in)
			if rerr == nil && thread != "" {
				return ds.answerRepeatedSend(ctx, thread, emit)
			}
			if errors.Is(rerr, substrate.ErrMessageIDTaken) {
				return nil, rerr
			}
		}
		return nil, err
	}
	return hub.attach(ctx, emit)
}

// ContinueAgentTurn runs a continuation of a thread with no user message
// (decision 0312): the stored rows are the whole context, on the path a
// resolution's resume takes. It is the person's word, so unlike that resume
// it takes up a thread its owner stopped. A thread a turn runs on refuses it
// (ErrThreadBusy), and so does one whose last turn finished
// (ErrNothingToContinue, claimThread).
func (ds *dataset) ContinueAgentTurn(ctx context.Context, actor substrate.Actor, threadID string, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeThread {
		return nil, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, threadID)
	}
	if isExternalThread(row) {
		return nil, fmt.Errorf("%w: external thread %s does not support continue", substrate.ErrValidation, threadID)
	}
	agentID := referenceID(row.Props["agent"])
	ag, err := ds.registry().ResolveAgent(agentID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", callableRefusal(agentID), err)
	}
	if ag.HiddenFromChat {
		return nil, fmt.Errorf("%w: agent %s is hidden from chat, and so is continuing its thread: call it from another agent",
			substrate.ErrValidation, ag.Identity())
	}
	if err := ds.mayContinue(ctx, actor, threadID, false); err != nil {
		return nil, err
	}
	hub, err := ds.startChatTurn(ctx, actor, ag, func(context.Context) (agentInvocation, error) {
		return agentInvocation{threadID: threadID, continued: true}, nil
	})
	if err != nil {
		return nil, err
	}
	return hub.attach(ctx, emit)
}

// startChatTurn starts one detached chat turn and answers its hub: admission
// under the lifecycle fence, a slot among the person's running turns, the
// thread claimed or opened, and the loop spawned as a background task of the
// service. invocation builds what the turn runs, on the admitted context;
// the mode and the hub are set here. Every refusal comes back as an error,
// with nothing left held.
func (ds *dataset) startChatTurn(ctx context.Context, actor substrate.Actor, ag *vocabulary.Agent,
	invocation func(context.Context) (agentInvocation, error),
) (*turnHub, error) {
	// Admission under the lifecycle fence, held through the whole chat turn's
	// writes (thread claim/mint, every message, settlement): the detached
	// task releases it, so a bundle disable waits for the turn as it did
	// while the turn ran under its request.
	ctx, release, err := ds.admitCallable(ctx, ag.Package, ag.Identity())
	if err != nil {
		return nil, err
	}
	detached := false
	defer func() {
		if !detached {
			release()
		}
	}()
	in, err := invocation(ctx)
	if err != nil {
		return nil, err
	}
	if ds.svc.bg.stopping() {
		// A shutdown never opens a thread it will not run.
		return nil, fmt.Errorf("%w: the server is shutting down: send the message again once it is back", substrate.ErrUnavailable)
	}
	// A slot among the person's running chat turns, held until the turn
	// settles: a detached turn outlives its client, so nothing else bounds
	// how many a client can leave running.
	person, limit := ds.turnPerson(ctx), ds.svc.chatTurnsPerPerson
	if !ds.chatTurns.take(person, limit) {
		return nil, substrate.WithReason(fmt.Errorf("%w: %d chat turns are already running for this person: wait for one to finish, or stop one",
			substrate.ErrConflict, limit), substrate.ReasonTurnCap)
	}
	slotHeld := true
	defer func() {
		if slotHeld {
			ds.resumeWaiting(ds.chatTurns.give(person))
		}
	}()
	hub := newTurnHub()
	in.mode, in.hub = agentModeChat, hub
	runCtx, l, err := ds.prepareAgentRun(ctx, ag, in)
	if err != nil {
		err = agentEntryError(err)
		// A client may have attached while the thread was being opened.
		hub.finish(nil, err)
		return nil, err
	}
	// The run keeps the request's values (the fence's lease, the spend
	// admission) and drops its cancellation; a stop and the service
	// shutdown are what cancel it.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(runCtx))
	hub.setRun(runCtx, cancel)
	stopOnShutdown := context.AfterFunc(ds.svc.bg.ctx, cancel)
	slotHeld = false
	turn := func() {
		// A resume that waited for one of this person's turns starts now.
		defer func() { ds.resumeWaiting(ds.chatTurns.give(person)) }()
		defer stopOnShutdown()
		defer cancel()
		res, err := (*substrate.AgentResult)(nil), errors.New("the chat turn ended without settling")
		defer func() { hub.finish(res, err) }()
		res, err = l.run(runCtx)
		if err != nil {
			err = agentEntryError(err)
		}
	}
	detached = ds.spawn("chat turn", func(context.Context) {
		defer release()
		turn()
	})
	if !detached {
		// The shutdown began after the check above and the thread is open:
		// run it out on a canceled context, which settles it `stopped`.
		cancel()
		turn()
		return nil, fmt.Errorf("%w: the server is shutting down: send the message again once it is back", substrate.ErrUnavailable)
	}
	return hub, nil
}

// sentMessage answers the thread a send's messageId already landed on, ""
// when no record has the id. The stored row must be this request's own
// message: a user row of the thread the request names (or, for a request
// that opens a chat, the row that opened its thread), of the agent it
// addresses, holding the text it sends. Anything else under the id is
// refused with ErrMessageIDTaken after ErrConflict, as a reused
// Idempotency-Key is: the id exists and this request is not the one that may
// use it.
//
// The hand is held to the row's thread before anything about the row is
// said, as a message into that thread is (mayContinue): a request that
// names no thread, or names another, would otherwise learn from the refusal
// which thread a guessed id is on, whose agent it went to and whether its
// text matches. A hand that may not continue the thread is told only that
// the id is taken, which a put at the id would tell it too.
func (ds *dataset) sentMessage(ctx context.Context, actor substrate.Actor, ag *vocabulary.Agent, in substrate.ChatInput) (string, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeMessage, ID: in.MessageID})
	if err != nil {
		return "", err
	}
	if row == nil {
		return "", nil
	}
	taken := func(why string) (string, error) {
		if why != "" {
			why = " " + why
		}
		return "", fmt.Errorf("%w: %w: messageId %q%s: send the message under a new id", substrate.ErrConflict, substrate.ErrMessageIDTaken, in.MessageID, why)
	}
	thread := referenceID(row.Props[msgRelThread])
	if role, _ := row.Props["role"].(string); row.DeletedAt != nil || role != "user" || thread == "" {
		return taken("")
	}
	trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
	if err != nil {
		return "", err
	}
	if trow == nil || trow.DeletedAt != nil {
		return taken("")
	}
	if err := ds.mayContinue(ctx, actor, thread, false); err != nil {
		if errors.Is(err, substrate.ErrForbidden) {
			return taken("")
		}
		return "", err
	}
	// The model and the reasoning effort are not compared: both change between
	// a thread's turns, so the thread cannot say what the first send asked for.
	switch {
	case in.Thread != "" && in.Thread != thread:
		return taken("is a message of another thread")
	case in.Thread == "":
		// A request that opens a chat repeats only the message its thread
		// opened with: the same id later in some thread is another request.
		if turn, ok := anyFloat(row.Props["turn"]); !ok || turn != 0 {
			return taken("is a message of thread " + thread + ", which it did not open")
		}
	}
	if agent := referenceID(trow.Props["agent"]); agent != ag.Identity() {
		return taken("was sent to agent " + agent)
	}
	if !slices.Equal(anyStrings(row.Props["images"]), in.Images) {
		return taken("was sent with different images")
	}
	if content, _ := row.Props["content"].(string); content != in.Message {
		return taken("was sent with another text")
	}
	if propString(row, "autonomy") != in.Autonomy {
		return taken("was sent with another autonomy choice")
	}
	if propString(row, "effort") != in.Effort {
		return taken("was sent with another effort")
	}
	if in.Thread == "" {
		if isExternalThread(trow) {
			if in.External != nil && in.External.Target != "" && in.External.Target != propRefID(trow.Props[propThreadTarget]) {
				return taken("was sent with another target")
			}
		} else {
			asked := threadEnvironment(trow)
			if trow.Props[propSandboxByAgent] == true {
				asked = ""
			}
			if in.Environment != asked {
				return taken("was sent with another environment")
			}
		}
		if !slices.Equal(normalizeAccounts(in.Accounts), normalizeAccounts(anyStrings(trow.Props["accounts"]))) {
			return taken("was sent with another account selection")
		}
		if in.HandoffFrom != propRefID(trow.Props["handedOffFrom"]) {
			return taken("was sent with another handoff")
		}
	} else {
		if in.Environment != "" && in.Environment != threadEnvironment(trow) {
			return taken("was sent with another environment")
		}
		if len(in.Accounts) > 0 && !slices.Equal(normalizeAccounts(in.Accounts), normalizeAccounts(anyStrings(trow.Props["accounts"]))) {
			return taken("was sent with another account selection")
		}
		if in.HandoffFrom != "" {
			return taken("was sent with another handoff")
		}
	}
	return thread, nil
}

func normalizeAccounts(accounts []string) []string {
	if len(accounts) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, raw := range accounts {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	slices.Sort(out)
	return out
}

func (ds *dataset) validateSessionChat(ctx context.Context, actor substrate.Actor, ag *vocabulary.Agent, in substrate.ChatInput) ([]string, error) {
	if !ag.IsExternal() && in.External != nil {
		return nil, fmt.Errorf("%w: external options are only valid on runtime:external agents", substrate.ErrValidation)
	}
	if in.Model != "" || in.ReasoningEffort != "" || in.Environment != "" || len(in.Accounts) > 0 {
		if !ds.personalControl(ctx, ds.db, actor) {
			return nil, fmt.Errorf("%w: only a person chooses session model, reasoning effort, environment or accounts", substrate.ErrForbidden)
		}
	}
	if in.ReasoningEffort != "" && !slices.Contains(vocabulary.AgentReasoningEfforts, in.ReasoningEffort) {
		return nil, fmt.Errorf("%w: unsupported reasoningEffort %q", substrate.ErrValidation, in.ReasoningEffort)
	}
	if in.Model != "" {
		if _, err := ds.resolveModelRecord(ctx, in.Model); err != nil {
			return nil, err
		}
	}
	if in.Environment != "" && in.Environment != noSandbox {
		if !vocabulary.ValidID(in.Environment) {
			return nil, fmt.Errorf("%w: environment %q is not a valid id", substrate.ErrValidation, in.Environment)
		}
		refused := func(err error) error {
			return ds.namedRefusal(ctx, agentInvocation{environment: in.Environment}, ag, err)
		}
		env, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: in.Environment})
		if err != nil {
			return nil, err
		}
		if env == nil || env.DeletedAt != nil {
			return nil, fmt.Errorf("%w: there is no environment %q. Choose another one", substrate.ErrValidation, in.Environment)
		}
		if env.Props["enabled"] != true || propString(env, "lifecycle") != "ondemand" {
			return nil, refused(fmt.Errorf("%w: environment %q is unavailable or disabled", substrate.ErrValidation, in.Environment))
		}
		srv, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: in.Environment})
		if err != nil {
			return nil, err
		}
		if srv == nil || srv.DeletedAt != nil || !mcpServerEnabled(srv) || propString(srv, "preset") != "sandbox" {
			return nil, refused(fmt.Errorf("%w: environment %q sandbox connection is unavailable", substrate.ErrValidation, in.Environment))
		}
		binding := propString(srv, "grantBinding")
		grants, err := ds.liveRowsOf(ctx, vocabulary.KindLLMGrant)
		if err != nil {
			return nil, err
		}
		hasGrant := false
		for _, g := range grants {
			if propRefID(g.Props["provider"]) == in.Environment && propRefID(g.Props["agent"]) == ag.Identity() &&
				binding != "" && propString(g, "binding") == binding {
				hasGrant = true
				break
			}
		}
		if !hasGrant {
			return nil, refused(fmt.Errorf("%w: %w", substrate.ErrValidation, errSandboxAccess))
		}
	}
	normAccounts := normalizeAccounts(in.Accounts)
	if len(normAccounts) > 16 {
		return nil, fmt.Errorf("%w: at most 16 accounts may be bound to a session", substrate.ErrValidation)
	}
	for _, path := range normAccounts {
		kind, id, ok := vocabulary.SplitRecordPath(path)
		if !ok {
			return nil, fmt.Errorf("%w: account %q is not a record path, <kind>/<id>", substrate.ErrValidation, path)
		}
		ty, err := ds.resolveType(kind)
		if err != nil || !ty.Implements(vocabulary.TraitAccountConfigCore) {
			return nil, fmt.Errorf("%w: account %q is not a connected provider account", substrate.ErrValidation, path)
		}
		row, err := ds.loadRowDB(ctx, eref{Kind: ty.Identity, ID: id})
		if err != nil {
			return nil, err
		}
		if row == nil || row.DeletedAt != nil {
			return nil, fmt.Errorf("%w: account %q does not exist", substrate.ErrValidation, path)
		}
	}
	if in.HandoffFrom != "" {
		if in.Thread != "" {
			return nil, fmt.Errorf("%w: handoffFrom only opens a new thread", substrate.ErrValidation)
		}
		if !vocabulary.ValidID(in.HandoffFrom) {
			return nil, fmt.Errorf("%w: handoffFrom %q is not a valid thread id", substrate.ErrValidation, in.HandoffFrom)
		}
		if err := ds.heldReads(ctx, typeThread, typeMessage); err != nil {
			return nil, err
		}
		src, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: in.HandoffFrom})
		if err != nil {
			return nil, err
		}
		if src == nil || src.DeletedAt != nil || src.Kind != typeThread {
			return nil, fmt.Errorf("%w: source thread %s", substrate.ErrNotFound, in.HandoffFrom)
		}
	}
	return normAccounts, nil
}

// repeatedSendWait bounds how long a repeated send waits for the turn its
// first copy started to become attachable: the row commits a moment before
// the loop is reachable through runningThreads.
const repeatedSendWait = 2 * time.Second

// answerRepeatedSend answers a send whose message already landed on thread:
// the stream of the turn running there, which opens with the thread event,
// or the thread event and the one idle line an attach answers. Nothing is
// written and nothing runs.
func (ds *dataset) answerRepeatedSend(ctx context.Context, thread string, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
	if emit == nil {
		emit = func(substrate.AgentEvent) {}
	}
	deadline := time.Now().Add(repeatedSendWait)
	for {
		hub, err := ds.runningTurn(ctx, thread)
		if err == nil {
			return hub.attach(ctx, emit)
		}
		if !errors.Is(err, substrate.ErrNoRunningTurn) {
			return nil, err
		}
		row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
		if err != nil {
			return nil, err
		}
		if row == nil || row.DeletedAt != nil {
			return nil, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, thread)
		}
		status, _ := row.Props["status"].(string)
		if status == threadRunning && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(25 * time.Millisecond):
			}
			continue
		}
		emit(substrate.AgentEvent{Kind: substrate.AgentEventThread, Thread: thread})
		emit(substrate.AgentEvent{Kind: substrate.AgentEventIdle, Thread: thread, Status: status})
		return nil, nil
	}
}

// maxRunningChatTurns is how many detached chat turns one person runs at once
// unless the server sets another number (WithChatTurnsPerPerson). Each holds
// a model call, the lifecycle fence's read lock and up to
// agentTurnReplayBytes of replay, and none ends when its client leaves.
const maxRunningChatTurns = 4

// runningTurn is the hub of the detached chat turn this process runs on
// threadID. With none it answers ErrNoRunningTurn for a thread that exists
// and ErrNotFound for one that does not.
func (ds *dataset) runningTurn(ctx context.Context, threadID string) (*turnHub, error) {
	if v, ok := ds.runningThreads.Load(threadID); ok {
		if at, _ := v.(activeTurn); at != nil && at.turnHub() != nil {
			return at.turnHub(), nil
		}
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeThread {
		return nil, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, threadID)
	}
	return nil, fmt.Errorf("%w: thread %s has no running chat turn", substrate.ErrNoRunningTurn, threadID)
}

// AttachAgentTurn streams the running detached chat turn of a thread: what
// it emitted so far, then live events, then done.
func (ds *dataset) AttachAgentTurn(ctx context.Context, threadID string, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
	hub, err := ds.runningTurn(ctx, threadID)
	if err != nil {
		return nil, err
	}
	return hub.attach(ctx, emit)
}

// StopAgentTurn cancels the running detached chat turn of a thread and waits
// for its settle: the result is the turn's own, `stopped` unless it settled
// first. Work that goes on by itself (agentnextrun.go) stops whether a run
// does it now or the next one has yet to start. A triggered run is not
// stoppable: it ends within its own budget.
func (ds *dataset) StopAgentTurn(ctx context.Context, actor substrate.Actor, threadID string) (*substrate.AgentResult, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeThread {
		return nil, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, threadID)
	}
	// A stop continues the run: it settles the turn and its jobs, which are
	// the run's work. A person or an app stops only a run it could have
	// started itself (run.go mayContinue), as it answers or approves one.
	if err := ds.mayContinue(ctx, actor, threadID, false); err != nil {
		return nil, err
	}
	if isExternalThread(row) {
		return ds.stopExternalTurn(ctx, actor, row)
	}
	hub, err := ds.runningTurn(ctx, threadID)
	// The turn is stopped before its jobs are read: a job the turn registers
	// after that read takes the stop from the turn (startJob).
	if err == nil {
		hub.stop(actor)
	}
	// A stop of the thread stops its background jobs too, turn or none
	// (decision record 0200).
	stopped := ds.jobs.stop(threadID, actor)
	ds.cancelThreadWatches(ctx, threadID)
	var res *substrate.AgentResult
	if err == nil {
		res, err = hub.wait(ctx)
	}
	if ctx.Err() != nil {
		return res, err
	}
	// A turn that settled before the stop reached it may have left its work to
	// a next run, and so may one that settled earlier: the stop is for that
	// work, whichever run does it.
	if next, took, nerr := ds.stopNextRun(ctx, actor, threadID); took {
		return next, nerr
	}
	if errors.Is(err, substrate.ErrNoRunningTurn) && stopped > 0 {
		return ds.stopIdleThread(ctx, actor, threadID)
	}
	return res, err
}

// agentUserContent renders a call input as the first user message: a string
// passes through, anything else travels as JSON. An EMPTY string is refused
// exactly like a nil one — a wire that rejects an empty user text block
// (anthropic 400s on it) would otherwise settle the thread on an error after
// its rows had already landed.
func agentUserContent(input any) (string, error) {
	switch v := input.(type) {
	case nil:
		return "", fmt.Errorf("%w: a call needs an input", substrate.ErrValidation)
	case string:
		if v == "" {
			return "", fmt.Errorf("%w: a call needs an input", substrate.ErrValidation)
		}
		return v, nil
	default:
		buf, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("%w: input: %w", substrate.ErrValidation, err)
		}
		return string(buf), nil
	}
}

// interruptedThreadReason is the reason a thread a stopped writer left
// `running` settles with (settleInterruptedAgentRuns).
const interruptedThreadReason = "interrupted: the server stopped during the run"

// settleInterruptedAgentRuns is the agent runs' open-time sweep, beside
// settleInterruptedSyncs: at open no loop of this repository is running (0083:
// one writer per repository, and open runs before the dataset is published),
// so every claim still stored and every thread still `running` belongs to a
// run the last writer's stop ended. A claim becomes an ordinary parked
// failure naming the stop, so the listing and a replay stop treating it as a
// live run; the first dispatcher pass reruns it once
// (rerunInterruptedAgentRuns, decision 0151), and a hand may retry or forget
// it before that. A thread settles to `error` naming the stop.
func (ds *dataset) settleInterruptedAgentRuns(ctx context.Context) error {
	if ds.svc.readOnly {
		return nil
	}
	if err := ds.settleInterruptedClaims(ctx); err != nil {
		return err
	}
	if err := ds.settleInterruptedThreads(ctx); err != nil {
		return err
	}
	if err := ds.settleInterruptedJobs(ctx); err != nil {
		return err
	}
	return ds.settleInterruptedApprovals(ctx)
}

// settleInterruptedClaims rewrites every stored claim to interruptedAgentError,
// one ledger entry per trigger, so a rebuild and a restore agree. A row an
// earlier binary parked as interrupted, in the words it wrote, is rewritten
// the same way, so it is rerun too.
func (ds *dataset) settleInterruptedClaims(ctx context.Context) error {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT id, trigger_id, seq, fire_id, record_id, attempts, parked_at, payload
		FROM trigger_failures WHERE last_error IN ($1, $2, $3) ORDER BY trigger_id, id`,
		inFlightError, legacyInFlightError, legacyInterruptedAgentError)
	if err != nil {
		return err
	}
	byTrigger := map[string][]foldFailure{}
	var order []string
	for rows.Next() {
		var f foldFailure
		var trigger string
		var payload []byte
		if err := rows.Scan(&f.ID, &trigger, &f.Seq, &f.FireID, &f.RecordID, &f.Attempts, &f.ParkedAt, &payload); err != nil {
			_ = rows.Close()
			return err
		}
		f.ParkedAt = f.ParkedAt.UTC()
		f.Payload = json.RawMessage(payload)
		f.LastError = interruptedAgentError
		// The interrupted run was one attempt.
		f.Attempts = max(f.Attempts, 1)
		if _, seen := byTrigger[trigger]; !seen {
			order = append(order, trigger)
		}
		byTrigger[trigger] = append(byTrigger[trigger], f)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, trigger := range order {
		failures := byTrigger[trigger]
		err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
			for _, f := range failures {
				if err := t.lockFailure(trigger, int64(f.ID)); err != nil {
					return err
				}
				if err := t.parkTx(trigger, f); err != nil {
					return err
				}
			}
			if err := t.settleDelivery(trigger); err != nil {
				return err
			}
			// The newest claim names the record, as a dispatched park does.
			return t.raiseInterruptedAlert(trigger, int64(failures[len(failures)-1].Seq))
		})
		if err != nil {
			return fmt.Errorf("settle interrupted agent deliveries of trigger %s: %w", trigger, err)
		}
		ds.svc.log.Warn("substrate: agent deliveries interrupted by a stop, parked for the first trigger pass to rerun once",
			"trigger", logSafeID(trigger), "deliveries", len(failures))
	}
	return nil
}

// The stages of an open's one walk over the agent deliveries the last stop
// interrupted (dataset.interruptedRerun).
const (
	rerunNotStarted int32 = iota
	rerunWalking
	rerunWalked
)

// rerunInterruptedAgentRuns reruns, once per open and from the first
// dispatcher pass (ProcessTriggers), every agent delivery the open-time sweep
// parked as interrupted after one attempt (settleInterruptedAgentRuns),
// decision 0151. That includes a function body's agent claim (decision
// 0121), whose rerun runs the body again from its start. A rerun is a retry
// by hand that the server runs: it delivers the parked change or fire to the
// trigger as the trigger stands at the rerun, callable and arguments
// included, so a trigger edited since the claim reruns its new callable. It
// runs where resumeWebhooks runs, for the same reason: only the
// server dispatches, so an operator's process (a rebuild, a reset) opens the
// repository and reruns nothing, and a read-only process appends nothing.
// The walk is one detached task that reruns one delivery at a time, so a slow
// loop does not hold the pass. A walk that could not read its rows, or that
// panicked, is started again by the next pass; the rows it already reran no
// longer qualify.
func (ds *dataset) rerunInterruptedAgentRuns() {
	if ds.svc.readOnly || !ds.interruptedRerun.CompareAndSwap(rerunNotStarted, rerunWalking) {
		return
	}
	if !ds.spawn("interrupted agent rerun", func(ctx context.Context) {
		stage := rerunNotStarted
		defer func() { ds.interruptedRerun.Store(stage) }()
		if ds.runInterruptedAgentReruns(ctx) {
			stage = rerunWalked
		}
	}) {
		ds.interruptedRerun.Store(rerunNotStarted)
	}
}

// runInterruptedAgentReruns is the walk: every row carrying
// interruptedAgentError at attempt 1, oldest first. It reports false when it
// could not read them. Rows a shutdown kept it from reaching keep their
// error, and the next open reruns them.
func (ds *dataset) runInterruptedAgentReruns(ctx context.Context) bool {
	type interrupted struct {
		trigger string
		id      int64
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT trigger_id, id FROM trigger_failures
		WHERE last_error = $1 AND attempts = 1 ORDER BY id`, interruptedAgentError)
	if err != nil {
		if ctx.Err() == nil {
			ds.svc.log.Error("substrate: interrupted agent deliveries could not be read for their rerun",
				"repository", ds.info.ID, "error", err)
		}
		return false
	}
	var found []interrupted
	for rows.Next() {
		var r interrupted
		if err := rows.Scan(&r.trigger, &r.id); err != nil {
			_ = rows.Close()
			return false
		}
		found = append(found, r)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return false
	}
	for _, r := range found {
		if ctx.Err() != nil {
			break
		}
		ds.rerunInterruptedAgentRun(ctx, r.trigger, r.id)
	}
	return true
}

// The fixed words a rerun's log line carries beside the webhook fire's
// (webhookFireOutcome), for the cases a fire does not have.
const (
	rerunOutcomeOK     = "ok"     // the rerun settled and the row retired
	rerunOutcomeParked = "parked" // the rerun failed and the row holds its error at attempt 2
	rerunOutcomeHeld   = "held"   // the trigger is disabled or its callable does not resolve
	rerunOutcomeCapped = "capped" // the trigger's agent is at a spend cap
)

// rerunInterruptedAgentRun reruns one interrupted agent delivery, the row
// failureID of triggerID. The order is what makes it at most once: the
// in-process claim first (settlement.acquire), so a hand already retrying or
// forgetting the row keeps it and a hand arriving later answers conflict;
// then, under that claim and the row lock, the row is checked again and
// rewritten to attempt 2 and rerunAgentError in its own ledger entry
// (markRerun); then the delivery runs through the retry's own body
// (retryHeldFailure); then the claim is released. One log line per delivery
// names the trigger, the failure, the callable the trigger names now (the
// one the rerun runs) and the outcome as a fixed word, never the error,
// which may quote the request or the model.
func (ds *dataset) rerunInterruptedAgentRun(ctx context.Context, triggerID string, failureID int64) {
	attrs := []any{"repository", ds.info.ID, "trigger", logSafeID(triggerID), "failure", failureID}
	skipped := func(outcome string, extra ...any) {
		ds.svc.log.Warn("substrate: agent delivery a restart interrupted was not rerun, it stays parked",
			append(append(attrs, "outcome", outcome), extra...)...)
	}
	settle := &settlement{ds: ds, trigger: triggerID}
	if err := settle.acquire(failureID); err != nil {
		ds.svc.log.Info("substrate: agent delivery a restart interrupted was not rerun, a hand holds it",
			append(attrs, "outcome", fireOutcomeRunning)...)
		return
	}
	defer settle.release()
	tr, _, err := ds.triggerByID(ctx, triggerID)
	if err == nil {
		attrs = append(attrs, "callable", logSafeID(tr.callablePath()))
	}
	if err != nil || !tr.Enabled || !tr.runnable() {
		skipped(rerunOutcomeHeld)
		return
	}
	// An agent at a spend cap is checked before the rewrite, as a hand's
	// retry is checked before its hold: rerun, it would be refused inside
	// its loop and parked at attempt 2, its one rerun spent on nothing. Its
	// row stays as the sweep left it, for a hand or the next open. A
	// function body that runs an agent meets the cap inside the body, as a
	// dispatched delivery does.
	if tr.Agent != nil {
		if ctx, err = ds.refuseAtSpendCap(ctx, tr.Agent, ""); err != nil {
			if errors.Is(err, substrate.ErrSpendCap) {
				skipped(rerunOutcomeCapped)
			} else {
				skipped(webhookFireOutcome(err), "error", err)
			}
			return
		}
	}
	f, err := ds.markRerun(ctx, triggerID, failureID)
	if err != nil {
		skipped(webhookFireOutcome(err), "error", err)
		return
	}
	if f == nil {
		ds.svc.log.Info("substrate: agent delivery a restart interrupted was not rerun, a hand ended it",
			append(attrs, "outcome", fireOutcomeRetired)...)
		return
	}
	// f is the row as it stood, at attempt 1: a rerun that fails parks at
	// attempt 2, the attempt the rewrite already names.
	_, err = ds.retryHeldFailure(ctx, tr, *f, settle)
	outcome := rerunOutcomeOK
	switch {
	case err == nil:
	case errors.Is(err, substrate.ErrParked):
		outcome = rerunOutcomeParked
	default:
		outcome = webhookFireOutcome(err)
	}
	attrs = append(attrs, "outcome", outcome)
	if outcome == rerunOutcomeOK {
		ds.svc.log.Info("substrate: reran an agent delivery a restart interrupted", attrs...)
		return
	}
	ds.svc.log.Warn("substrate: reran an agent delivery a restart interrupted, it stays parked for a hand", attrs...)
}

// markRerun rewrites an interrupted agent delivery's row before its rerun
// runs: attempt 2 and rerunAgentError, on a delivery entry of its own, so a
// stop during the rerun leaves a row the next open neither rewrites nor
// reruns. It returns the row as it stood, or nil when the row is gone or no
// longer an interrupted run at attempt 1 (a hand retried or forgot it before
// the claim was taken).
func (ds *dataset) markRerun(ctx context.Context, triggerID string, failureID int64) (*foldFailure, error) {
	var before *foldFailure
	err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		before = nil
		if err := t.lockFailure(triggerID, failureID); err != nil {
			if errors.Is(err, errFailureRetired) {
				return nil
			}
			return err
		}
		f, err := scanFailure(t.row(failureRowSQL, failureID, triggerID), triggerID, failureID)
		if err != nil {
			return err
		}
		if f.LastError != interruptedAgentError || f.Attempts != 1 {
			return nil
		}
		rerun := f
		rerun.LastError = rerunAgentError
		rerun.Attempts = 2
		rerun.ParkedAt = t.now
		if err := t.parkTx(triggerID, rerun); err != nil {
			return err
		}
		if err := t.settleDelivery(triggerID); err != nil {
			return err
		}
		before = &f
		return nil
	})
	if err != nil {
		return nil, err
	}
	return before, nil
}

// lostThreadReason is the reason a thread settles with when the run that
// held it ended inside a live process without settling it: a panic, a
// canceled context, a write that failed on the way out.
const lostThreadReason = "interrupted: the agent run holding this thread stopped without settling it, and its lease expired at "

// settleLostThreads settles a `running` thread whose lease expired and whose
// loop this process does not run (runningThreads) to `error`, naming the
// lost run. The lease is the loop's deadline plus slack (agentloop.go
// leaseUntil), so no live loop outlives it. Only the thread settles: a
// claim the run left already lists as interrupted (presentFailure), and the
// sweep reruns nothing (decision 0064). The next open parks that claim as
// interrupted, and its first pass reruns it once (decision 0151).
func (ds *dataset) settleLostThreads(ctx context.Context) error {
	if ds.svc.readOnly {
		return nil
	}
	var ids, running []string
	now := nowUTC()
	if err := ds.sweepRows(ctx, "lost thread sweep", func(rows *sql.Rows) error {
		var id, lease string
		if err := rows.Scan(&id, &lease); err != nil {
			return err
		}
		running = append(running, id)
		if leaseExpired(lease, now) {
			ids = append(ids, id)
		}
		return nil
	}, `
		SELECT id, COALESCE(props->>'leaseUntil', '') FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND props->>'status' = $2
		  AND props->>'bridge' IS NULL
		ORDER BY id`, typeThread, threadRunning); err != nil {
		return err
	}
	ds.pruneLostRuns(running)
	for _, id := range ids {
		if _, live := ds.runningThreads.Load(id); live {
			continue
		}
		// The settlement is the lost run's, a turn cut short: held to the
		// thread's holders, its turn's (heldto.go), unless they are no
		// longer there.
		rctx, err := ds.settlingHeld(ctx, typeThread, id)
		if err != nil {
			return fmt.Errorf("settle lost thread %s: %w", id, err)
		}
		var settled bool
		err = ds.inTx(rctx, substrate.ActorSystem, true, func(t *txn) error {
			settled = false
			if err := t.lockRegistryDepShared(); err != nil {
				return err
			}
			ref := eref{Kind: typeThread, ID: id}
			if err := t.lockRecord(ref); err != nil {
				return err
			}
			// Re-read under the row lock: a continuation may have claimed
			// the thread with a fresh lease since the scan.
			row, err := t.loadRow(ref, true)
			if err != nil || row == nil || row.DeletedAt != nil {
				return err
			}
			status, _ := row.Props["status"].(string)
			lease, _ := row.Props["leaseUntil"].(string)
			if status != threadRunning || isExternalThread(row) || !leaseExpired(lease, t.now) {
				return nil
			}
			reason := lostThreadReason + lease
			if lease == "" {
				reason = lostThreadReason + "an unknown time"
			}
			if lost := ds.lostRunReason(id); lost != "" {
				reason += "; the run failed with: " + lost
			}
			if _, err := t.patch(ref, substrate.PatchInput{Properties: ds.withCause(map[string]any{
				"status":     threadError,
				"reason":     reason,
				"finishedAt": t.now.Format(time.RFC3339Nano),
				"leaseUntil": nil,
			}, turnFailure{cause: substrate.CauseInterrupted})}); err != nil {
				return err
			}
			settled = true
			return nil
		})
		if err != nil {
			return fmt.Errorf("settle lost thread %s: %w", id, err)
		}
		ds.clearLostRun(id)
		if settled {
			ds.svc.log.Warn("substrate: agent thread lost its run, marked error", "thread", id)
		}
	}
	return nil
}

// noteLostRun keeps reason for settleLostThreads while l still holds its
// thread in runningThreads. A loop that opened the thread since replaced l
// there, and the reason is not its run's, so nothing is kept. clearLostRun
// takes the same lock after that loop registers, so the check and the store
// cannot straddle it.
func (ds *dataset) noteLostRun(l *agentLoop, reason string) {
	ds.lostMu.Lock()
	defer ds.lostMu.Unlock()
	if v, ok := ds.runningThreads.Load(l.threadID); !ok || v != l {
		return
	}
	if ds.lostRuns == nil {
		ds.lostRuns = map[string]string{}
	}
	ds.lostRuns[l.threadID] = reason
}

func (ds *dataset) lostRunReason(id string) string {
	ds.lostMu.Lock()
	defer ds.lostMu.Unlock()
	return ds.lostRuns[id]
}

func (ds *dataset) clearLostRun(id string) {
	ds.lostMu.Lock()
	defer ds.lostMu.Unlock()
	delete(ds.lostRuns, id)
}

// pruneLostRuns drops every kept reason whose thread is no longer `running`
// (running lists the ids that are) and has no loop of this process: the
// thread was deleted or settled by another path, and the reaper will never
// read the reason.
func (ds *dataset) pruneLostRuns(running []string) {
	ds.lostMu.Lock()
	defer ds.lostMu.Unlock()
	for id := range ds.lostRuns {
		if slices.Contains(running, id) {
			continue
		}
		if _, live := ds.runningThreads.Load(id); live {
			continue
		}
		delete(ds.lostRuns, id)
	}
}

// leaseExpired reports whether a thread's `leaseUntil` lies before now. A
// missing or unreadable lease is expired, as claimThread reads it.
func leaseExpired(lease string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, lease)
	return err != nil || !now.Before(at)
}

// settleInterruptedThreads settles every `running` thread to `error`. A
// chat's work that can go on by itself does, once (agentnextrun.go).
func (ds *dataset) settleInterruptedThreads(ctx context.Context) error {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT id FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND props->>'status' = $2
		  AND props->>'bridge' IS NULL
		ORDER BY id`, typeThread, threadRunning)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		// The settlement is the interrupted run's, a turn cut short: held to
		// the thread's holders, its turn's (heldto.go), unless they are no
		// longer there.
		rctx, err := ds.settlingHeld(ctx, typeThread, id)
		if err != nil {
			return fmt.Errorf("settle interrupted thread %s: %w", id, err)
		}
		next := ds.goesOnAfterCrash(rctx, id)
		err = ds.inTx(rctx, substrate.ActorSystem, true, func(t *txn) error {
			ref, settled := eref{Kind: typeThread, ID: id}, t.now
			if next != nil {
				row, err := t.loadRow(ref, true)
				if err != nil || row == nil {
					return err
				}
				held, err := t.crashedHolders(row)
				if err != nil {
					return err
				}
				if _, settled, err = t.continueWork(id, next, substrate.CauseInterrupted, held); err != nil {
					return err
				}
			}
			_, err := t.patch(ref, substrate.PatchInput{Properties: ds.withCause(map[string]any{
				"status":     threadError,
				"reason":     interruptedThreadReason,
				"finishedAt": settled.Format(time.RFC3339Nano),
				"leaseUntil": nil,
			}, turnFailure{cause: substrate.CauseInterrupted})})
			return err
		})
		if err != nil {
			return fmt.Errorf("settle interrupted thread %s: %w", id, err)
		}
		ds.svc.log.Warn("substrate: agent thread interrupted by a stop, marked error", "thread", id, "goesOn", next != nil)
	}
	return nil
}
