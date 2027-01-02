package engine

// The resolution primitive. A transition declared with `notifies: <prop>`
// (vocabulary.Transition.Notifies, a reference property pinned to llm/thread)
// reports itself into that thread: the same transaction writes ONE `system`
// llm/message — the kind's envelope plus the transition's changelog entries —
// and, after commit, the thread RESUMES so the agent's next turn reacts to
// it. The marker is declared, never hardcoded per kind. The message is an
// ordinary record: any reader of the thread (the console, the records route, the
// watch stream) sees the resolution without this package's help, and the loop's
// history replay hands it to the model as context.
//
// Resume is BOUNDED, because a resume is a paid agent turn: the agent's own
// `resume: never` withholds it (the row still lands), a transition performed
// by the thread's own agent never resumes that thread (the self-actor
// exclusion precedent), a question dismissed while a chat turn already
// answers its person's later message starts no turn of its own
// (dismissedAfterTheirWord), and a per-thread hourly budget caps how often
// any thread wakes. Delivery is at-least-once, not fire-and-forget: a resume
// that loses the lease mid-turn is recovered by the loop's settle-time
// re-check (agentloop.go), and a resume lost to a restart by the sweep
// (SweepResolutions), both keyed on rows the records already hold.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// msgRoleSystem is the substrate's own turn in a thread. The other roles are
// the chat wire's (agentloop.go); this one never travels to a provider as a
// system message — history replay hands it over as user content, because the
// wire's system slot belongs to the agent's prompt.
const msgRoleSystem = "system"

// The two verdicts, as the request declaration spells its states.
const (
	decisionAccepted = "accepted"
	decisionRejected = "rejected"
)

// resumeBudgetPerHour caps how often one thread wakes on resolutions with no
// word of a person between them (lastWord, decision 0358): past it the rows
// still land and the sweep or the next continuation picks them up, but nothing
// turns a transition cycle into a token pump.
const resumeBudgetPerHour = 20

// resolutionNote is the marker transition apply performed: which reference
// property names the thread, which machine moved, and where it landed.
type resolutionNote struct {
	prop    string
	machine string
	state   string
}

// recordResolution writes the resolution's system message into the thread
// the marker names, inside the resolving transaction — the transition and
// its report land together or not at all. `wrote` is the transaction's own
// changelog entries: the record's transition, and whatever the transition's
// onEnter applied. The row carries the resolved item's holders, the
// continuer among them (itemHolders), so the resume it starts is held to
// the item's work and to whoever continued it.
func (t *txn) recordResolution(ty *vocabulary.Kind, rec *erow, note *resolutionNote, wrote []changeEntry) error {
	threadID := referenceID(rec.Props[note.prop])
	if threadID == "" {
		return nil
	}
	trow, err := t.loadRow(eref{Kind: typeThread, ID: threadID}, false)
	if err != nil {
		return err
	}
	if isExternalThread(trow) {
		if !t.bridgeOrigin && ty.Identity == vocabulary.KindLLMInteraction &&
			(note.state == interactionAnswered || note.state == interactionDismissed) &&
			propString(rec, "externalRequestId") != "" {
			ds, iid := t.ds, rec.ID
			t.afterCommit = append(t.afterCommit, func() {
				ds.spawn("external interaction response", func(context.Context) {
					ds.dispatchExternalInteractionResponse(iid)
				})
			})
		}
		return nil
	}
	env, err := t.resolutionEnvelope(ty, rec, note)
	if err != nil {
		return err
	}
	held, err := t.itemHolders(ty, rec)
	if err != nil {
		return err
	}
	row, err := t.putThreadSystemRowID(threadID, env, wrote, held)
	if err != nil {
		return err
	}
	if quiet, err := t.dismissedAfterTheirWord(ty, rec, note, threadID, row); err != nil || quiet {
		return err
	}
	ds, decider := t.ds, t.actor
	t.afterCommit = append(t.afterCommit, func() { ds.resumeNotifiedThread(threadID, decider, row) })
	return nil
}

// dismissedAfterTheirWord reports whether this resolution is a question
// dismissed while a chat turn runs on its thread and after its person sent a
// message there since it was asked (decision record 0327): a client from
// before a message could name its question sends the person's words and then
// dismisses the card. The words are what the running turn, or the one
// before it, answers; a turn for the dismissal alone would be a second reply
// nobody asked for. So the row, already written, starts nothing: the loop is
// told it needs no turn of its own (consume), and the next turn's replay
// reads it. Told inside the transaction, before the commit a settle-time
// re-check could otherwise see first; a rollback leaves the loop skipping a
// row that does not exist.
//
// Only a dismissal: an answer, a decision and an approval carry what the
// agent acts on. Only a chat turn: there every `user` row is a person's. And
// only while one runs: a dismissal into a settled thread resumes it as
// before, since nothing else would tell the agent.
func (t *txn) dismissedAfterTheirWord(ty *vocabulary.Kind, rec *erow, note *resolutionNote, threadID, row string) (bool, error) {
	if ty.Identity != vocabulary.KindLLMInteraction || note.machine != propInteractionState || note.state != interactionDismissed {
		return false, nil
	}
	v, _ := t.ds.runningThreads.Load(threadID)
	l, _ := v.(*agentLoop)
	if l == nil || l.hub == nil || l.in.mode != agentModeChat {
		return false, nil
	}
	// The loop stays registered until its run returns, past its settle and
	// its re-check: only a thread the stored row still says is running has a
	// turn whose settle is yet to come. Writes are serialized, so that
	// settle commits after this transaction, and its re-check after that.
	thread, err := t.loadRow(eref{Kind: typeThread, ID: threadID}, false)
	if err != nil {
		return false, err
	}
	if thread == nil || thread.DeletedAt != nil || thread.Props["status"] != threadRunning {
		return false, nil
	}
	b := &builder{}
	kind := b.arg(typeMessage)
	ofThread, err := threadMessagesWhere(t.ctx, t.tx, b, "e", threadID)
	if err != nil {
		return false, err
	}
	var spoke bool
	if err := t.row(`
		SELECT EXISTS (SELECT 1 FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+ofThread+`
		  AND e.props->>'role' = 'user' AND e.created_at > `+b.arg(rec.CreatedAt)+`)`,
		b.args...).Scan(&spoke); err != nil || !spoke {
		return false, err
	}
	l.consume(row)
	return true, nil
}

// resolutionEnvelope is the system row's content: self-describing JSON,
// exactly like a trigger delivery's user message, so the model and any other
// reader parse the same bytes. The only universal key is `event`; the rest
// is the kind's own contract: the request and the interaction kinds carry
// their own enrichment, and a kind without one gets the generic form.
func (t *txn) resolutionEnvelope(ty *vocabulary.Kind, rec *erow, note *resolutionNote) (map[string]any, error) {
	if ty.Identity == vocabulary.KindRecordPatchRequest && note.machine == propDecision {
		return t.proposalDecisionEnvelope(rec, note.state)
	}
	if ty.Identity == vocabulary.KindLLMInteraction && note.machine == propInteractionState {
		env := map[string]any{
			"event":       "interactionDismissed",
			"interaction": vocabulary.RecordPath(ty.Identity, rec.ID),
		}
		if note.state == interactionAnswered {
			// The answers ride the envelope verbatim, so the model reads them
			// without a second query.
			env["event"] = "interactionAnswered"
			env["answers"] = rec.Props["answers"]
		}
		return env, nil
	}
	return map[string]any{
		"event":   "recordResolved",
		"record":  vocabulary.RecordPath(ty.Identity, rec.ID),
		"machine": note.machine,
		"state":   note.state,
	}, nil
}

// proposalDecisionEnvelope is the request kind's enrichment: the verdict,
// the target, and — after an accepted apply — the version the accept
// produced, which is what the agent quotes back.
func (t *txn) proposalDecisionEnvelope(req *erow, verdict string) (map[string]any, error) {
	op := requestOp(req.Props)
	env := map[string]any{
		"event":    "proposalDecision",
		"request":  vocabulary.RecordPath(vocabulary.KindRecordPatchRequest, req.ID),
		"decision": verdict,
		"op":       op,
	}
	// An owner who adjusted the values before accepting tells the proposer
	// what was applied, which is no longer its own diff.
	if verdict == decisionAccepted {
		if adj, ok := req.Props[propAdjustedDiff]; ok && adj != nil {
			env[propAdjustedDiff] = adj
		}
	}
	target, err := t.requestTarget(req)
	if err != nil {
		return nil, err
	}
	if target.ID != "" {
		env["target"] = vocabulary.RecordPath(target.Kind, target.ID)
		if verdict == decisionAccepted {
			if op == opDelete {
				env["deleted"] = true
			} else if fresh, err := t.loadRow(target, false); err != nil {
				return nil, err
			} else if fresh != nil {
				env["version"] = fresh.Version
			}
		}
	}
	return env, nil
}

// recordProposalConflict reports a FAILED accept back to the proposing
// thread: the transition rolled back (the diff no longer applies, most often
// because the target moved), the request stays proposed, and without this
// row the agent that was told "held for review" waits on a request that can
// never land as reviewed. Called from the conflict-annotation transaction
// (write.go patchWith), so the annotation and the report commit together.
func (t *txn) recordProposalConflict(req *erow, reason string) error {
	threadID := referenceID(req.Props["thread"])
	if threadID == "" {
		return nil
	}
	env := map[string]any{
		"event":   "proposalConflicted",
		"request": vocabulary.RecordPath(vocabulary.KindRecordPatchRequest, req.ID),
		"op":      requestOp(req.Props),
		"reason":  reason,
	}
	if target, err := t.requestTarget(req); err != nil {
		return err
	} else if target.ID != "" {
		env["target"] = vocabulary.RecordPath(target.Kind, target.ID)
	}
	held, err := t.requestHolders(req)
	if err != nil {
		return err
	}
	row, err := t.putThreadSystemRowID(threadID, env, t.entries, held)
	if err != nil {
		return err
	}
	ds, decider := t.ds, t.actor
	t.afterCommit = append(t.afterCommit, func() { ds.resumeNotifiedThread(threadID, decider, row) })
	return nil
}

// requestTarget resolves what a request would change: the `target` reference on a
// patch/delete, the named identity on a create.
func (t *txn) requestTarget(req *erow) (eref, error) {
	if requestOp(req.Props) == opCreate {
		targetKind, _ := req.Props["targetKind"].(string)
		targetID, _ := req.Props["targetId"].(string)
		if targetKind != "" && targetID != "" {
			return eref{Kind: targetKind, ID: targetID}, nil
		}
		return eref{}, nil
	}
	return referenceTargetOf(req, propTarget), nil
}

// putThreadSystemRow writes one `system` llm/message into a thread: the
// envelope as content, the resolution's changelog entries as `changes`, the
// next stored turn ordinal. The writer is the resolving actor — an owner
// decision writes under the owner's hand, a judge's under the policy's — so
// the row says who resolved.
func (t *txn) putThreadSystemRow(threadID string, env map[string]any, wrote []changeEntry, held map[string]any) error {
	_, err := t.putThreadSystemRowID(threadID, env, wrote, held)
	return err
}

// putThreadSystemRowID is putThreadSystemRow answering the row's id. The row
// reports an item, and carries held, that item's holders, whatever hand's
// transaction writes it: the resume it starts is the item's work (decision
// 0276). None is an item asked before this release: the row carries no
// `heldTo`, so no resume runs from it, and it says so.
func (t *txn) putThreadSystemRowID(threadID string, env map[string]any, wrote []changeEntry, held map[string]any) (string, error) {
	id, err := newID()
	if err != nil {
		return "", err
	}
	return t.putThreadSystemRowAs(threadID, id, env, wrote, held)
}

// putThreadSystemRowAs is putThreadSystemRowID under an id the caller names,
// for a report a retry must not write twice.
func (t *txn) putThreadSystemRowAs(threadID, id string, env map[string]any, wrote []changeEntry, held map[string]any) (string, error) {
	if held == nil {
		if _, said := env["error"]; !said {
			env["error"] = errAskAgain.Error()
		}
	}
	content, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	return t.putThreadSystemContent(threadID, id, string(content), wrote, held)
}

// putThreadSystemContent writes the system row putThreadSystemRowAs describes
// with its content as given: an envelope there, plain words for a notice
// (agentresumenotice.go).
func (t *txn) putThreadSystemContent(threadID, id, content string, wrote []changeEntry, held map[string]any) (string, error) {
	turn, err := t.nextThreadTurn(threadID)
	if err != nil {
		return "", err
	}
	props := map[string]any{
		"role": msgRoleSystem, "content": content,
		"turn": turn, msgRelThread: threadID,
	}
	stampImages(props, approvalImages(content))
	if len(wrote) > 0 {
		props["changes"] = changeProps(wrote)
	}
	// The resume this row starts reads the time it landed (decision 0196).
	renderTurnContext(nowUTC(), zoneOf(t.loadRow(eref{Kind: kindSetting, ID: timezoneSettingID}, false)), nil).stamp(props)
	if err := t.requireThreadKinds(); err != nil {
		return "", err
	}
	// The row is the run's record of the resolution, whichever hand's
	// transaction writes it.
	was, wasReport := t.exempt, t.report
	t.exempt, t.report = exemptConversation, &reportHolders{held: held}
	_, err = t.put(substrate.PutInput{Kind: typeMessage, ID: id, Properties: props})
	t.exempt, t.report = was, wasReport
	if err != nil {
		return "", err
	}
	return id, nil
}

// requireThreadKinds refuses a thread write on a repository whose boot upgrade
// has not landed the agent runtime's kinds. The loop addresses them by
// constant, so writing "somewhere else" would put a turn into a dormant kind
// under ordinals nothing else counts. A `notifies:` transition is the one write
// that can reach here before the upgrade, and it must say what is missing
// rather than land half of itself (records 0077, 0078).
func (t *txn) requireThreadKinds() error {
	reg := t.declarations()
	for _, ident := range []string{typeThread, typeMessage} {
		if _, ok := reg.ByIdentity(ident); !ok {
			return fmt.Errorf("%w: this repository does not declare %s: the shipped vocabulary upgrade that moves the agent runtime's kinds has not landed here, and a thread cannot be written to until it does",
				substrate.ErrValidation, ident)
		}
	}
	return nil
}

// nextThreadTurn is the thread's next message ordinal: the max stored
// `turn` plus one, or, while a loop of this process runs on the thread, an
// ordinal it reserves past every one it has drawn. Replay orders by
// creation; the ordinal is what a client pairs streamed events with rows by,
// so it is unique within a thread.
func (t *txn) nextThreadTurn(threadID string) (int64, error) {
	next, err := t.storedNextTurn(threadID)
	if err != nil {
		return 0, err
	}
	// A loop running on the thread holds ordinals no row carries yet (the
	// reply it is streaming, the tool call it is running): the row takes one
	// past them, so no two rows of a thread share an ordinal.
	if v, ok := t.ds.runningThreads.Load(threadID); ok {
		if l, _ := v.(*agentLoop); l != nil {
			next = int64(l.reserveTurnAfter(int(next)))
		}
	}
	return next, nil
}

// storedNextTurn is the ordinal after the highest one a stored row of the
// thread carries.
func (t *txn) storedNextTurn(threadID string) (int64, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(t.ctx, t.tx, b, "e", threadID)
	if err != nil {
		return 0, err
	}
	var next int64
	err = t.row(`
		SELECT coalesce(max((e.props->>'turn')::bigint), -1) + 1 FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread,
		b.args...).Scan(&next)
	return next, err
}

// resumeNotifiedThread continues the thread a resolution just reported into,
// after the resolving transaction committed: the system message (row) is
// already a row, so the continuation's history replays it and the agent's
// next turn is its reaction. The invocation carries NO user message — the
// resolution row is the turn — and runs under the thread's own lease
// (claimThread), so a thread that is mid-turn refuses cleanly; the loop's
// settle-time re-check is what then picks the resolution up. The channel it
// answers closes once the turn holds the thread, or will not for now.
func (ds *dataset) resumeNotifiedThread(threadID string, decider substrate.Actor, row string) <-chan struct{} {
	opened := make(chan struct{})
	signal := sync.OnceFunc(func() { close(opened) })
	if ds.jobs.tell(threadID) {
		// A sub-agent's thread goes on in the job of its call.
		signal()
		return opened
	}
	if !ds.spawn("resume notified thread", func(ctx context.Context) {
		defer signal()
		if ds.admitResume(ctx, threadID, decider) {
			ds.continueThreadFrom(ctx, deferredResume{thread: threadID, resolution: row}, signal)
		}
	}) {
		signal()
	}
	return opened
}

// admitResume applies the resume bounds: the agent's own `resume: never`,
// the self-exclusion (a thread's own agent resolving something never wakes
// its own thread — it is already awake, or chose to settle), and the hourly
// per-thread budget, which starts anew at a person's last word.
func (ds *dataset) admitResume(ctx context.Context, threadID string, decider substrate.Actor) bool {
	// Shutdown reaches here as a canceled context. Every query below would then
	// fail and be logged as a thread that does not resolve, which is a false
	// alarm: the resume is dropped, and the sweep recovers it after the restart.
	if ctx.Err() != nil {
		return false
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil || row == nil || row.DeletedAt != nil {
		ds.svc.log.Warn("substrate: resume: thread does not resolve", "thread", threadID, "error", err)
		return false
	}
	// A stopped thread holds until its owner writes again, whoever resolved
	// what: the owner's next message replays the resolution rows. One the
	// server's shutdown stopped holds for nobody.
	if status, _ := row.Props["status"].(string); status == threadStopped && !stoppedByShutdown(row) {
		return false
	}
	agentID := referenceID(row.Props["agent"])
	ag, err := ds.registry().ResolveAgent(agentID)
	if err != nil {
		ds.svc.log.Warn("substrate: resume: agent does not resolve", "thread", threadID, "agent", agentID, "error", err)
		return false
	}
	if ag.Resume == vocabulary.AgentResumeNever {
		return false
	}
	if decider != "" && string(decider) == ag.Actor() {
		return false
	}
	since := nowUTC().Add(-time.Hour)
	n, err := ds.systemRowsSince(ctx, threadID, since)
	if err == nil && n > resumeBudgetPerHour {
		if since, err = ds.lastWord(ctx, row, since); err == nil {
			n, err = ds.systemRowsSince(ctx, threadID, since)
		}
	}
	if err != nil {
		ds.svc.log.Warn("substrate: resume: budget query failed", "thread", threadID, "error", err)
		return false
	}
	if n > resumeBudgetPerHour {
		ds.svc.log.Warn("substrate: resume: the thread's hourly resume budget is spent — the sweep will retry",
			"thread", threadID, "resolutions", n)
		ds.noteResumeWait(ctx, row, since, n)
		return false
	}
	return true
}

// systemRowsSince approximates the thread's resume pressure: every
// resolution writes exactly one system row, so counting them bounds how
// often a transition cycle can wake the agent.
func (ds *dataset) systemRowsSince(ctx context.Context, threadID string, since time.Time) (int, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, ds.db, b, "e", threadID)
	if err != nil {
		return 0, err
	}
	var n int
	err = ds.db.QueryRowContext(ctx, `
		SELECT count(*) FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' = `+b.arg(msgRoleSystem)+` AND e.created_at > `+b.arg(since)+`
		  AND `+notResumeNotice(b),
		b.args...).Scan(&n)
	return n, err
}

// lastWord is when a person last had a say on the thread after since: a
// message into the chat, or a call of it, or of the sub-agent whose thread it
// is, that they approved or declined (guardApproval). since itself where
// nobody had one. Outside a chat a `user` row is the caller's, which may be an
// agent.
func (ds *dataset) lastWord(ctx context.Context, thread *erow, since time.Time) (time.Time, error) {
	b := &builder{}
	from := b.arg(since) + `::timestamptz`
	names := msgRelThread
	if propString(thread, "mode") == agentModeSubagent {
		names = "requestedIn"
	}
	approvals, err := recordsNamingThread(ctx, ds.db, b, "a", []string{vocabulary.KindLLMApproval}, names, thread.ID)
	if err != nil {
		return since, err
	}
	words := `, (SELECT max((a.props->>'decidedAt')::timestamptz) FROM records a
		WHERE a.kind = ` + b.arg(vocabulary.KindLLMApproval) + ` AND a.deleted_at IS NULL AND ` + approvals + ` AND a.updated_at > ` + from + `)`
	if propString(thread, "mode") == agentModeChat {
		messages, err := threadMessagesWhere(ctx, ds.db, b, "e", thread.ID)
		if err != nil {
			return since, err
		}
		words += `, (SELECT max(e.created_at) FROM records e
		WHERE e.kind = ` + b.arg(typeMessage) + ` AND e.deleted_at IS NULL AND ` + messages + `
		  AND e.props->>'role' = ` + b.arg("user") + ` AND e.created_at > ` + from + `)`
	}
	err = ds.db.QueryRowContext(ctx, `SELECT greatest(`+from+words+`)`, b.args...).Scan(&since)
	return since, err
}

// continueThreadFrom runs one continuation of a settled thread: no user
// message, the stored rows are the whole context. Fire-and-forget by design —
// a refusal (mid-turn lease, disabled bundle) is logged, and the settle-time
// re-check or the sweep is the retry; a limit that refuses it pauses the
// thread (agentpause.go). opened, when set, is called once the turn holds the
// thread.
func (ds *dataset) continueThreadFrom(ctx context.Context, r deferredResume, opened func()) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: r.thread})
	if err != nil || row == nil || row.DeletedAt != nil || isExternalThread(row) {
		return
	}
	err = ds.continueThread(ctx, row, r, opened)
	switch {
	case err == nil, errors.Is(err, errResumeStopped), errors.Is(err, errResumeWaits), errors.Is(err, errNothingUnanswered):
		return
	case r.sent && errors.Is(err, substrate.ErrThreadBusy):
		// Another turn took the thread first, and replays the message.
		return
	case ctx.Err() != nil:
		// A canceled context is the shutdown taking the turn down, not a
		// continuation that failed on its own; the sweep is the retry.
		return
	}
	ds.svc.log.Warn("substrate: resume: the continuation failed", "thread", r.thread, "agent", referenceID(row.Props["agent"]), "error", err)
	if errors.Is(err, errDestinationChanged) {
		if err := ds.endConversation(ctx, r.thread, err); err != nil {
			ds.svc.log.Warn("substrate: resume: a conversation that cannot go on was not settled", "thread", r.thread, "error", err)
		}
		return
	}
	if row.Props[propThreadPaused] == nil || !refusal(err) || errors.Is(err, substrate.ErrConflict) {
		return
	}
	// No limit holds this run, and the next sweep would be refused as well. A
	// conflict (a turn that runs, a sandbox that is closing) passes.
	if err := ds.endPause(ctx, r.thread); err != nil {
		ds.svc.log.Warn("substrate: resume: the thread still says that a limit holds it", "thread", r.thread, "error", err)
	}
}

// continueThread is the continuation r names of the thread as row reads. It is
// held to whom the resolution row that starts the turn names in its `heldTo`,
// or the message for one sent while the last turn ran (r.sent, agentqueue.go),
// and to those the other rows it is the first to read name.
//
// A chat thread's continuation runs as a detached chat turn does (decision
// 0317, resumeChatTurn): it streams into a hub, so an attach shows it and a
// stop stops it, and it holds one of its person's chat-turn slots.
func (ds *dataset) continueThread(ctx context.Context, row *erow, r deferredResume, opened func()) error {
	ctx, err := ds.heldBy(ctx, typeMessage, r.resolution)
	if err != nil {
		return fmt.Errorf("whom the turn acts for: %w", err)
	}
	// The turn reads every message and every report that waits, so it is held
	// to each one's holders, from before its first read (its pinned context)
	// on.
	report := r.resolution
	if r.sent {
		report = ""
	}
	var since time.Time
	ctx, unanswered, err := ds.heldToUnanswered(ctx, row.ID)
	if err == nil {
		ctx, since, err = ds.heldToWaiting(ctx, row, report)
	}
	if err != nil {
		return fmt.Errorf("whom the waiting rows act for: %w", err)
	}
	ag, err := ds.registry().ResolveAgent(referenceID(row.Props["agent"]))
	if err != nil {
		return err
	}
	ctx, release, err := ds.admitCallable(ctx, ag.Package, ag.Identity())
	if err != nil {
		return err
	}
	defer release()
	ds.spend.expireCap()
	hold, err := ds.spendHold(ctx, ag, row.ID)
	if err != nil {
		return fmt.Errorf("whether a limit holds the turn: %w", err)
	}
	if hold.text != "" {
		// Nobody waits for this run's answer, so the thread says what holds it.
		return ds.pauseThread(ctx, row.ID, hold)
	}
	ctx = withSpendAdmitted(ctx, ag)
	mode := propString(row, "mode")
	in := agentInvocation{mode: mode, threadID: row.ID, resume: true, reportsSince: since, unanswered: r.sent}
	if r.sent {
		in.startsFrom = unanswered
	}
	if mode == agentModeChat {
		return ds.resumeChatTurn(ctx, ag, in, r, opened)
	}
	_, err = ds.runAgent(ctx, ag, in)
	return err
}

// errResumeWaits ends a chat thread's continuation that found its person's
// chat-turn slots all taken: nothing was claimed, and the resume is kept
// with the slots (personSlots.takeOrWait) to be started again when one of
// that person's turns settles, or at the next sweep.
var errResumeWaits = errors.New("the person's chat turns are all running: the resume waits for one to settle")

// resumeChatTurn runs a chat thread's continuation as a detached chat turn
// (decision 0317): the loop publishes into a hub the thread's attaches and
// stops reach, runs on a context a stop and the shutdown cancel, and writes
// and settles past that cancellation, so a stop or a shutdown settles it
// `stopped` with what it streamed kept, as a sent turn's does. It holds one
// of its person's chat-turn slots from before the claim to after the settle;
// with none free it runs nothing and waits for one (errResumeWaits): from
// names the row the turn starts from, kept to start it again. opened, when
// set, is called once the turn holds the thread. It returns when the turn
// has settled: the caller is already a background task of the service.
//
// The wait is kept in memory, as the settle-time re-check is: a resume that
// waits when the process stops is one the sweep finds again by the rows no run
// has read (unreadSince).
func (ds *dataset) resumeChatTurn(ctx context.Context, ag *vocabulary.Agent, in agentInvocation, from deferredResume, opened func()) error {
	person, limit := ds.turnPerson(ctx), ds.svc.chatTurnsPerPerson
	if !ds.chatTurns.takeOrWait(person, limit, from) {
		ds.svc.log.Info("substrate: resume: the person's chat turns are all running, the resume waits for one to settle",
			"thread", in.threadID, "limit", limit)
		return errResumeWaits
	}
	defer func() { ds.resumeWaiting(ds.chatTurns.give(person)) }()
	hub := newTurnHub()
	in.hub = hub
	runCtx, l, err := ds.prepareAgentRun(ctx, ag, in)
	if err != nil {
		hub.finish(nil, err)
		return err
	}
	if opened != nil {
		opened()
	}
	// The run keeps the context's values (whom it is held to, the fence's
	// lease, the spend admission) and drops its cancellation.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(runCtx))
	defer cancel()
	hub.setRun(runCtx, cancel)
	defer context.AfterFunc(ds.svc.bg.ctx, cancel)()
	res, err := (*substrate.AgentResult)(nil), errors.New("the resumed chat turn ended without settling")
	defer func() { hub.finish(res, err) }()
	res, err = l.run(runCtx)
	return err
}

// resumeWaiting starts again the resumes that waited for a chat-turn slot,
// each through the admission every resume passes: a thread stopped
// meanwhile stays stopped, and one whose person's turns are still all
// running waits again.
func (ds *dataset) resumeWaiting(waited []deferredResume) {
	for _, w := range waited {
		ds.resumeDeferred(w)
	}
}

// resumeDeferred starts one run the engine put off. The channel it answers
// closes once the run holds the thread, or will not for now.
func (ds *dataset) resumeDeferred(r deferredResume) <-chan struct{} {
	if r.sent {
		// A person's message starts it: no resume bound applies.
		return ds.startQueuedTurn(r.thread, r.resolution)
	}
	return ds.resumeNotifiedThread(r.thread, "", r.resolution)
}

// turnPerson is the person whose chat-turn slots a turn on ctx counts
// under: the identity a request's token acts for, and for work with no
// request behind it (a resumed turn) the person it is held to, which is the
// same key that person's own sends count under. Work no person stands
// behind counts under the repository.
func (ds *dataset) turnPerson(ctx context.Context) string {
	if id := substrate.IdentityFrom(ctx); id != "" {
		return id
	}
	switch behalf := substrate.OnBehalfOfFrom(ctx); {
	case behalf == substrate.ActorPerson:
		if first, _ := ds.firstPerson.Load().(string); first != "" {
			return first
		}
	case strings.HasPrefix(string(behalf), substrate.PersonActorPrefix):
		return strings.TrimPrefix(string(behalf), substrate.PersonActorPrefix)
	}
	return ds.scope.Repository
}

// SweepResolutions resumes settled threads holding a resolution row that no
// run has read (unreadSince) — the resumes a restart or a lost lease
// dropped — and those a limit paused, once it lets them run (dueRun). All of
// it is already on records, so the sweep is one query
// (unconsumedResolutions); it runs on its own background cadence
// (cmd/substrated resumeInterval). N unconsumed resolutions on one thread
// coalesce into the one continuation, which replays them all.
//
// It settles the threads a lost run left `running` first
// (settleLostThreads), so the sweep is the one recovery pass for both.
func (ds *dataset) SweepResolutions(ctx context.Context) (int, error) {
	if err := ds.settleLostThreads(ctx); err != nil {
		// A failed settle must not hold back the resumes below.
		ds.svc.log.Error("substrate: settling lost agent threads failed", "error", err)
	}
	// Once per open: a chat thread a restart left with a message no turn
	// answered gets the turn the message asked for (agentqueue.go).
	started := ds.startUnansweredTurns(ctx)
	threads, err := ds.unconsumedResolutions(ctx)
	if err != nil {
		return started, err
	}
	resumed := started
	for _, id := range threads {
		if ds.jobs.tell(id) {
			continue
		}
		row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: id})
		if err != nil || row == nil || row.DeletedAt != nil {
			ds.svc.log.Warn("substrate: resume: thread does not resolve", "thread", id, "error", err)
			continue
		}
		due, ok, err := ds.dueRun(ctx, row)
		if err != nil {
			ds.svc.log.Warn("substrate: resume: whether a run of the thread is due was not read", "thread", id, "error", err)
			continue
		}
		if !ok || !due.sent && !ds.admitResume(ctx, id, "") {
			continue
		}
		resumed++
		if propString(row, "mode") != agentModeChat {
			ds.continueThreadFrom(ctx, due, nil)
			continue
		}
		// A chat's turn may be long work, and its person's slots bound how
		// many run: the sweep goes on once this one holds its thread.
		select {
		case <-ds.resumeDeferred(due):
		case <-time.After(queuedTurnOpenWait):
		}
	}
	// The resumes that wait for a slot are tried again here too: the give
	// that would start them comes only when one of their person's turns
	// settles, and a slot can also free by a limit that was raised.
	ds.resumeWaiting(ds.chatTurns.drainWaiting())
	return resumed, nil
}

// firstResolution is the oldest live system row of the thread written after
// `after` and not among consumed that a run may start from, so one that says
// whom it is held to, and when it was written: the first record of the turn a
// continuation runs. "" when there is none.
func (t *txn) firstResolution(threadID string, after time.Time, consumed []string) (id string, at time.Time, err error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(t.ctx, t.tx, b, "e", threadID)
	if err != nil {
		return "", time.Time{}, err
	}
	err = t.row(`
		SELECT e.id, e.created_at FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' = `+b.arg(msgRoleSystem)+` AND e.created_at > `+b.arg(after)+`
		  AND e.props->'`+propHeldTo+`' IS NOT NULL
		  AND NOT (e.id = ANY(`+b.textArray(consumed)+`))
		ORDER BY e.created_at, e.id LIMIT 1`,
		b.args...).Scan(&id, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return id, at, err
}

// unconsumedResolutions lists, in id order, the settled threads holding a
// live system row no run has read: one written after they settled, or after
// their `unreadSince`.
//
// It must stay linear in the rows. Under row level security no index reaches
// the thread pointer on a message's `props`, because `->` and `->>` are not
// leakproof (refs.go refsAtSiteSQL), so matching messages to threads on it
// leaves the planner a nested loop that reads every message once per thread,
// which it takes whenever it underestimates the two sides: on a repository of
// 23k threads and 118k messages that was a quarter of an hour per pass, and
// every concurrent index build (indices.go) waited out its snapshot. The
// threads are matched to their messages through refs instead, whose columns
// are plain text with exact statistics, and each message is read by primary
// key. The message is a scalar subquery because Postgres never flattens one:
// as a join, the created_at comparison becomes an index condition on
// records_created_at_idx and the planner drives each thread from every record
// written after it settled. The comparison is in the subquery's select list
// and not in its WHERE for the same reason: there it may still become an
// index condition, on records_kind_created_idx, and the lookup of one message
// walks every message of the kind written after its thread settled (a sweep
// of 50k threads and 300k messages took up to an hour and a half that way).
// The times are cast once per thread in the CTE, and a message whose
// created_at fails the comparison never has its properties read.
//
// While a re-derivation of the messages' `thread` refs rows is owed, only
// the rows' own properties say where they point: the kind's system rows are
// read once, grouped by thread, and each thread is looked up by primary key.
//
// A chat thread that something outside its work ended is among them for the
// longest wait a provider may ask for and nextRunWindow after it, and so is
// every paused thread, whose next run may start from a message instead of a
// system row. dueRun says which are due.
func (ds *dataset) unconsumedResolutions(ctx context.Context) ([]string, error) {
	pending, err := refsPending(ctx, ds.db, []string{typeMessage}, msgRelThread)
	if err != nil {
		return nil, err
	}
	// $3 to $6 are bound where the query is chosen, the rest below.
	resumable := `(t.props->>'status' IN ($3, $4) OR t.props ? '` + propThreadPaused + `' OR (
		    t.props->>'status' IN ($7, $8) AND t.props->>'cause' = ANY($9::text[])
		    AND t.props->>'mode' = $10 AND (t.props->>'finishedAt')::timestamptz > $11))`
	unread := `least((t.props->>'finishedAt')::timestamptz, (t.props->>'` + propThreadUnread + `')::timestamptz)`
	query, args := `
		WITH settled AS MATERIALIZED (
		  SELECT t.id, `+unread+` AS unread_since, t.props ? '`+propThreadPaused+`' AS paused
		  FROM records t
		  WHERE t.kind = $1 AND t.deleted_at IS NULL AND t.props->>'bridge' IS NULL AND `+resumable+`
		)
		SELECT s.id FROM settled s
		WHERE s.paused OR EXISTS (
		  SELECT 1 FROM refs r
		  WHERE r.dst_kind = $1 AND r.dst = s.id AND r.src_kind = $2
		    AND r.property = $6 AND r.path = '' AND r.ord = 0
		    AND (SELECT m.created_at > s.unread_since AND m.props->>'role' = $5
		         FROM records m
		         WHERE m.kind = $2 AND m.id = r.src AND m.deleted_at IS NULL)
		)
		ORDER BY s.id`,
		[]any{typeThread, typeMessage, threadOK, threadOverBudget, msgRoleSystem, msgRelThread}
	if pending {
		query, args = `
		WITH resolved AS MATERIALIZED (
		  SELECT substr(m.thread, length($6::text) + 1) AS id, max(m.created_at) AS newest
		  FROM (
		    SELECT `+referencePathSQL("props", msgRelThread)+` AS thread, created_at
		    FROM records
		    WHERE kind = $2 AND deleted_at IS NULL AND props->>'role' = $5
		  ) m
		  WHERE starts_with(m.thread, $6::text)
		  GROUP BY 1
		)
		SELECT t.id FROM resolved r
		JOIN records t ON t.kind = $1 AND t.id = r.id
		WHERE t.deleted_at IS NULL AND t.props->>'bridge' IS NULL AND `+resumable+`
		  AND r.newest > `+unread+`
		ORDER BY t.id`,
			[]any{typeThread, typeMessage, threadOK, threadOverBudget, msgRoleSystem, vocabulary.RecordPath(typeThread, "")}
	}
	causes := append([]string{substrate.CauseShutdown, substrate.CauseInterrupted}, outages...)
	args = append(args, threadStopped, threadError, causes, agentModeChat, nowUTC().Add(-2*nextRunWindow))
	var threads []string
	err = ds.sweepRows(ctx, "resolution sweep", func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		threads = append(threads, id)
		return nil
	}, query, args...)
	return threads, err
}
