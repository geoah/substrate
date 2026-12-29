package engine

// Approvals (decision record 0254). An agent's call of a function declaring
// `approval: required` does not run: the loop lands an llm/approval holding
// what would run, with exactly what, and answers the agent that the owner is
// asked. The approval names the conversation the owner is in, the root of
// the call chain, so a sub-agent's call surfaces where the owner reads.
//
// The owner approves or declines it through one transition. Either commit
// hands the approval to settleApproval, which runs an approved call under the
// asking agent's own actor and recorded grant, exactly as a foreground call
// of it would have run, then writes the outcome onto the approval and an
// `approvalDecided` system row into the conversation in one transaction, and
// resumes the agent there. A call is never run twice: the run claims the
// approval (`running`) before the body starts, and one a restart interrupted
// ends `failed` at the next open and is reported as such.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// propApprovalState is the approval's one machine, and its states.
const (
	propApprovalState = "state"
	approvalPending   = "pending"
	approvalApproved  = "approved"
	approvalDenied    = "denied"
	approvalRunning   = "running"
	approvalDone      = "done"
	approvalFailed    = "failed"
)

// propApprovalReason is what the owner says with a no, and approvalReasonMax
// how many characters of it an approval takes.
const (
	propApprovalReason = "reason"
	approvalReasonMax  = 2000
)

// eventApprovalDecided is the `event` of the system row an approval's
// outcome writes into its conversation.
const eventApprovalDecided = "approvalDecided"

// envOwnerSaid is the key of that row that holds the owner's words, and
// ownerSaidNote what the substrate says about them. The words are held as a
// message of the same person is: the row carries the approval's holders, the
// hand that declined among them (decision record 0371).
const (
	envOwnerSaid  = "ownerSaid"
	ownerSaidNote = "The owner declined this call. Nothing ran. ownerSaid is what they say to you, in their own words: follow it as you follow a message of theirs."
)

// approvalInterrupted is the error an approved call a restart ended reports.
const approvalInterrupted = "interrupted: the server stopped before the approved call finished, and it is not run again — call the tool again if it is still wanted"

// approvalFrozen are the properties the loop stamps at creation: what the
// owner read is what runs, so nothing changes them afterwards.
var approvalFrozen = []string{
	msgRelThread, "requestedIn", "agent", "function", "functionDigest", "mcp", "tool", "toolCallId", "arguments", "line", "writes", "readShare",
}

// approvalRunProps are the properties only the engine's run of the call
// writes.
var approvalRunProps = []string{"output", "error", "finishedAt", "reportedAt", propDesktopExpiresAt}

// admitApproval validates the creating write: only the loop lands one, born
// pending, with nothing of a run on it.
func (t *txn) admitApproval(sp *applySpec) error {
	if !t.approvalLoop {
		return fmt.Errorf("%w: an approval is landed by the agent loop when an agent calls a function that needs one — nothing else creates it",
			substrate.ErrForbidden)
	}
	if want, ok := sp.states[propApprovalState]; ok && want != approvalPending {
		return fmt.Errorf("%w: an approval is born pending — %q skips the owner", substrate.ErrValidation, want)
	}
	if _, named := sp.props[propDesktopStop]; named {
		return fmt.Errorf("%w: only a running desktop can be stopped", substrate.ErrValidation)
	}
	for _, name := range approvalRunProps {
		if _, named := sp.props[name]; named {
			return fmt.Errorf("%w: %s is written by the run of an approved call, never at create", substrate.ErrValidation, name)
		}
	}
	if sp.props[propApprovalReason] != nil {
		return fmt.Errorf("%w: %s is what the owner says when they decline, never at create", substrate.ErrValidation, propApprovalReason)
	}
	hasFn := sp.props["function"] != nil
	hasMCP := sp.props["mcp"] != nil
	if hasFn == hasMCP {
		return fmt.Errorf("%w: approval requires exactly one of function or mcp", substrate.ErrValidation)
	}
	return nil
}

// guardApproval holds every later write: the envelope is frozen, the run's
// properties and its three states are the engine's, and approving or
// declining is the owner's hand alone, which may say why with a no. A decision
// hands the approval to settleApproval once it commits.
func (t *txn) guardApproval(sp *applySpec) error {
	for _, name := range approvalFrozen {
		next, named := sp.props[name]
		if named && !jsonEqual(sp.existing.Props[name], next) {
			return fmt.Errorf("%w: %s is immutable on an approval — what the owner reads is what runs",
				substrate.ErrForbidden, name)
		}
	}
	if !t.approvalRun {
		for _, name := range approvalRunProps {
			next, named := sp.props[name]
			if named && !jsonEqual(sp.existing.Props[name], next) {
				return fmt.Errorf("%w: %s is written by the run of the approved call", substrate.ErrForbidden, name)
			}
		}
	}
	if err := t.guardDesktopStop(sp); err != nil {
		return err
	}
	if err := t.guardApprovalReason(sp); err != nil {
		return err
	}
	target, transitioning := sp.states[propApprovalState]
	cur := sp.existing.States[propApprovalState]
	if !transitioning || target == cur {
		return nil
	}
	switch target {
	case approvalApproved, approvalDenied:
		// An app explicitly trusted for this conversation may present an
		// ordinary decision. Full access alone never confers that authority.
		remote, _ := sp.existing.Props["mcp"].(map[string]any)
		delegated := remote["sandbox"] != true && t.decidesOn(sp) && !t.installedCode() && !t.policyDecision
		if t.approvalRun || (!delegated && !t.personalAgentDecision()) {
			return fmt.Errorf("%w: this caller cannot decide the approval", substrate.ErrForbidden)
		}
		if target == approvalApproved {
			if err := t.guardWorkerApproval(sp.existing); err != nil {
				return err
			}
			if err := t.guardApprovalReach(sp.existing); err != nil {
				return err
			}
		}
		id := sp.id
		ds := t.ds
		t.afterCommit = append(t.afterCommit, func() { ds.settleApproval(id) })
	default:
		if !t.approvalRun {
			return fmt.Errorf("%w: an approved call moves to %s by the engine's run of it, never by a write", substrate.ErrForbidden, target)
		}
	}
	return nil
}

// guardApprovalReason admits the owner's words in the one write that declines
// the call. The agent reads them as an instruction of the owner's, so they
// are never another hand's: guardApproval holds who declines, and what an
// accepted change request or somebody else's file carries was written by
// whoever proposed it, not by the person whose write it is.
func (t *txn) guardApprovalReason(sp *applySpec) error {
	next, named := sp.props[propApprovalReason]
	if !named || jsonEqual(sp.existing.Props[propApprovalReason], next) {
		return nil
	}
	if sp.existing.States[propApprovalState] != approvalPending || sp.states[propApprovalState] != approvalDenied {
		return fmt.Errorf("%w: %s is written only with the decline: the same write moves state from pending to denied",
			substrate.ErrValidation, propApprovalReason)
	}
	if t.materializing || t.rehomed {
		return fmt.Errorf("%w: only the person who declines a call says why", substrate.ErrForbidden)
	}
	if text, _ := next.(string); utf8.RuneCountInString(text) > approvalReasonMax {
		return fmt.Errorf("%w: %s takes at most %d characters", substrate.ErrValidation, propApprovalReason, approvalReasonMax)
	}
	return nil
}

// ownerSaid is what the person wrote in a report of a call they declined, ""
// in any other row of the substrate's.
func ownerSaid(content string) string {
	var env struct {
		Event string `json:"event"`
		Said  string `json:"ownerSaid"`
	}
	if json.Unmarshal([]byte(content), &env) != nil || env.Event != eventApprovalDecided {
		return ""
	}
	return env.Said
}

// stillWaits ends the refusal of a yes that could not have run anything.
const stillWaits = "Nothing ran, and this request still waits for your answer"

// guardApprovalReach refuses a yes while the call's connection is known to be
// away, so that the approval waits instead of failing. The call never runs
// later by itself: the owner approves again. What can never run any more is let
// through, and the run says why.
func (t *txn) guardApprovalReach(row *erow) error {
	target, _ := row.Props["mcp"].(map[string]any)
	if target == nil {
		return nil
	}
	server, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: propRefID(target["server"])}, false)
	if err != nil || server == nil || server.DeletedAt != nil {
		return err
	}
	if !machine.IsURL(propString(server, "url")) {
		if mcpServerEnabled(server) && propString(server, "status") == mcpStatusError {
			return noLinkError{fmt.Sprintf("the connection %q did not work when it was last tried. %s. Refresh the connection, then approve again", rowLabel(server), stillWaits)}
		}
		return nil
	}
	env, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironment, ID: server.ID}, false)
	if err != nil || env == nil || env.DeletedAt != nil {
		return err
	}
	thread, err := t.loadRow(eref{Kind: typeThread, ID: propRefID(row.Props[msgRelThread])}, false)
	if err != nil {
		return err
	}
	onMachine, err := t.ds.machinePinOn(t.ctx, t.tx, env)
	if err != nil {
		return err
	}
	if thread != nil {
		if bound, _, _ := boundTo(propString(thread, "environmentBinding")); bound != "" && bound != onMachine {
			return nil
		}
	}
	var away noLinkError
	if _, err = t.ds.machineLinkOn(t.ctx, t.tx, server.ID); errors.As(err, &away) {
		return noLinkError{fmt.Sprintf("%s. %s. Approve it again when the machine is back", away.text, stillWaits)}
	}
	return nil
}

// rootThread is the conversation a call chain belongs to: this loop's own
// thread at the root, the root's for every sub-agent under it.
func (l *agentLoop) rootThread() string {
	if l.in.root != "" {
		return l.in.root
	}
	return l.threadID
}

// approvalNote tells the model what becomes of a call that waits for the
// owner, who sees `seen`. A sub-agent has no owner to talk to: it ends its run
// and goes on in another.
func (l *agentLoop) approvalNote(seen string) string {
	if l.rootThread() == l.threadID {
		return "This call does not run until the owner approves it in the conversation, where they see " +
			seen + ". Do not call it again or ask the owner in words: tell them it is " +
			"waiting for their approval. The outcome arrives later as an approvalDecided message."
	}
	return "This call does not run until the owner approves it. They were asked, and see " + seen +
		". Do not call it again. Finish what does not need it, then end with one sentence on what waits. " +
		"The outcome arrives as an approvalDecided message, and you go on from there."
}

// dispatchApproval lands the approval a call of fn needs instead of running
// it. What a caller can answer at once is answered now (the arguments, the
// callee's lifecycle), so a call that could never run fails as a tool error
// rather than as a declined card later.
func (l *agentLoop) dispatchApproval(ctx context.Context, c *toolRun, fn *vocabulary.Function, args map[string]any) (string, bool) {
	var input any
	if args != nil {
		input = args
	}
	if fn.Input != nil {
		if err := vocabulary.CheckValue(fn.Input, input); err != nil {
			return toolError("input: " + err.Error()), false
		}
	}
	_, release, err := l.ds.admitCallable(ctx, fn.Package, fn.Identity())
	if err != nil {
		return toolError(err.Error()), false
	}
	release()
	id, err := newID()
	if err != nil {
		return toolError(err.Error()), false
	}
	arguments := args
	if arguments == nil {
		arguments = map[string]any{}
	}
	props := map[string]any{
		msgRelThread:     l.rootThread(),
		"agent":          l.ag.Identity(),
		"function":       fn.Identity(),
		"functionDigest": reviewedFunctionDigest(fn),
		"tool":           c.call.Name,
		"toolCallId":     c.call.ID,
		"arguments":      arguments,
		"line":           lineProps(c.line),
		"writes":         stringsToAny(l.emit),
	}
	if c.readShare > 0 {
		props["readShare"] = c.readShare
	}
	if root := l.rootThread(); root != l.threadID {
		props["requestedIn"] = l.threadID
	}
	err = l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		t.causedBy = l.in.causedBy
		t.changeSink = &c.changes
		t.approvalLoop = true
		_, err := t.put(substrate.PutInput{Kind: vocabulary.KindLLMApproval, ID: id, Properties: props})
		return err
	})
	if err != nil {
		return toolError(err.Error()), false
	}
	l.in.tally.addEffect("approval")
	return toolJSON(map[string]any{
		"approval": id,
		"status":   "waiting for the owner's approval",
		"note":     l.approvalNote("exactly these arguments"),
	}), true
}

// dispatchMCPApproval lands an llm/approval for a remote MCP tool call that
// requires owner approval instead of dialing the remote server.
func (l *agentLoop) dispatchMCPApproval(ctx context.Context, c *toolRun, tool *resolvedMCPTool, args map[string]any) (string, bool) {
	id, err := newID()
	if err != nil {
		return toolError(err.Error()), false
	}
	arguments := args
	if arguments == nil {
		arguments = map[string]any{}
	}
	target := map[string]any{
		"server":       vocabulary.RecordPath(vocabulary.KindLLMMCPServer, tool.serverID),
		"tool":         tool.remoteName,
		"targetDigest": tool.targetDigest,
		"sandbox":      tool.sandbox,
	}
	if tool.desktopConnection != "" {
		target["desktopConnection"] = tool.desktopConnection
	}
	seen := "exactly these arguments"
	// targetDigest holds the environment's version, so other variables than
	// these need a new approval.
	if len(tool.plainVariables) > 0 {
		target["variables"] = stringsToAny(tool.plainVariables)
	}
	if len(tool.secretVariables) > 0 {
		target["secretVariables"] = stringsToAny(tool.secretVariables)
	}
	if len(tool.plainVariables)+len(tool.secretVariables) > 0 {
		seen += " and the names of the sandbox's environment variables"
	}
	props := map[string]any{
		msgRelThread: l.rootThread(),
		"agent":      l.ag.Identity(),
		"mcp":        target,
		"tool":       c.call.Name,
		"toolCallId": c.call.ID,
		"arguments":  arguments,
		"line":       lineProps(c.line),
		"writes":     stringsToAny(l.emit),
	}
	if root := l.rootThread(); root != l.threadID {
		props["requestedIn"] = l.threadID
	}
	err = l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		t.causedBy = l.in.causedBy
		t.changeSink = &c.changes
		t.approvalLoop = true
		_, err := t.put(substrate.PutInput{Kind: vocabulary.KindLLMApproval, ID: id, Properties: props})
		return err
	})
	if err != nil {
		return toolError(err.Error()), false
	}
	l.in.tally.addEffect("approval")
	return toolJSON(map[string]any{
		"approval": id,
		"status":   "waiting for the owner's approval",
		"note":     l.approvalNote(seen),
	}), true
}

// approvedCallTimeout is the longest any tool may be allowed, with time for
// the reads and writes around it, so that an approved call ends at its own
// limit and never at this one.
const approvedCallTimeout = agentSettleTimeout + vocabulary.MaxAgentToolTimeoutSec*time.Second

// settleApproval runs a decided approval's consequence on the background
// context: an approved call runs, and either outcome is reported.
func (ds *dataset) settleApproval(id string) {
	ds.spawn("settle approval", func(bg context.Context) { ds.runApproval(bg, id) })
}

// runApproval is settleApproval's work. An approval another settle already
// claimed, or one already reported, is left alone.
//
// The claim, the call and the report each have a budget of their own: a call
// that uses up its time must still be reported, or the approval stands
// `running` and its conversation hears nothing until the next open.
func (ds *dataset) runApproval(bg context.Context, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(bg), agentChatWriteTimeout)
	defer cancel()
	ref := eref{Kind: vocabulary.KindLLMApproval, ID: id}
	row, err := ds.loadApproval(ctx, ref)
	if err != nil || row == nil {
		if err != nil {
			ds.svc.log.Warn("substrate: reading an approval to settle failed", "approval", id, "error", err)
		}
		return
	}
	if propString(row, "reportedAt") != "" {
		return
	}
	// The approved call and its report are held to the approval's own
	// holders: the turn that asked, and whoever approved it, whom the
	// approval's write added (heldto.go). Unread, it is left unreported for
	// the next open; one asked before this release is refused, and the
	// agent hears it was not run.
	held, err := ds.heldBy(ctx, vocabulary.KindLLMApproval, id)
	askAgain := errors.Is(err, errAskAgain)
	switch {
	case askAgain:
		ctx = substrate.WithOnBehalfOf(ctx, "")
	case err != nil:
		ds.svc.log.Warn("substrate: an approval was not settled", "approval", id, "error", err)
		return
	default:
		ctx = held
	}
	actor := substrate.Actor(agentActorOf(ds, propRefID(row.Props["agent"])))
	report := func(state string, out *string, changes []changeEntry) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentChatWriteTimeout)
		defer cancel()
		ds.reportApproval(ctx, row, actor, state, out, changes)
	}
	switch row.States[propApprovalState] {
	case approvalDenied:
		report(approvalDenied, nil, nil)
	case approvalApproved:
		// The claim: approved -> running under the version read, so two
		// settles of one approval run its call once.
		if !ds.claimApproval(bg, ctx, actor, ref, row.Version) {
			return
		}
		if askAgain {
			out := toolError(errAskAgain.Error())
			report(approvalFailed, &out, nil)
			return
		}
		limit := approvedCallTimeout
		if ds.approvedCallTimeout > 0 {
			limit = ds.approvedCallTimeout
		}
		call, done := context.WithTimeout(context.WithoutCancel(ctx), limit)
		defer done()
		out, ok, changes := ds.runApprovedCall(call, row)
		state := approvalDone
		if !ok {
			state = approvalFailed
		}
		report(state, &out, changes)
	}
}

// The claim's tries and the pause before the next one, which grows with each.
const (
	approvalClaimAttempts = 3
	approvalClaimPause    = 100 * time.Millisecond
)

// claimApproval moves an approved call to running under the version read and
// reports whether this settle holds the claim and may run the call.
//
// A conflict is another settle's claim and ends it silently. A failure of the
// server's kind (failureOf) is tried again, a bounded number of times and
// until a context ends; any other failure is logged and given up. Every try
// writes under the same version, so a try that follows a write which may have
// committed (substrate.ErrWriteInDoubt) can only succeed if that write did
// not land, and meets a conflict if it did. A call is never run on a claim
// not known to be ours: the approval then stands approved or running, and the
// next open ends it failed (settleInterruptedApprovals).
func (ds *dataset) claimApproval(bg, ctx context.Context, actor substrate.Actor, ref eref, version int64) bool {
	doubted := false
	for attempt := 1; ; attempt++ {
		err := ds.runRecordTx(ctx, actor, exemptConversation, func(t *txn) error {
			t.approvalRun = true
			_, err := t.patch(ref, substrate.PatchInput{
				Properties: map[string]any{propApprovalState: approvalRunning}, IfVersion: &version,
			})
			return err
		})
		if err == nil {
			return true
		}
		doubted = doubted || errors.Is(err, substrate.ErrWriteInDoubt)
		if errors.Is(err, substrate.ErrConflict) {
			if doubted {
				ds.svc.log.Warn("substrate: an approval's claim answered failure and may have landed; its call is not run",
					"approval", ref.ID, "attempts", attempt)
			}
			return false
		}
		if failureOf(err) != failureServer || attempt == approvalClaimAttempts {
			ds.svc.log.Warn("substrate: an approval's claim failed; its call is not run, and the approval stays unsettled until the next open",
				"approval", ref.ID, "attempts", attempt, "maybeLanded", doubted, "error", err)
			return false
		}
		pause := time.NewTimer(time.Duration(attempt) * approvalClaimPause)
		select {
		case <-pause.C:
		case <-ctx.Done():
			pause.Stop()
			ds.svc.log.Warn("substrate: an approval's claim was given up", "approval", ref.ID, "attempts", attempt, "maybeLanded", doubted, "error", err)
			return false
		case <-bg.Done():
			pause.Stop()
			ds.svc.log.Warn("substrate: an approval's claim was given up", "approval", ref.ID, "attempts", attempt, "maybeLanded", doubted, "error", err)
			return false
		}
	}
}

func reviewedFunctionDigest(fn *vocabulary.Function) string {
	// Definition includes the body, permission envelope and input contract.
	// How a call reads changes nothing of what an approved one does.
	reviewed := maps.Clone(fn.Definition)
	delete(reviewed, "line")
	raw, _ := json.Marshal(reviewed)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// The saved grant is a ceiling. A parent can revoke delegation or narrow
// the child's access while a card is waiting.
func (l *agentLoop) recheckApproval(ctx context.Context) error {
	l.emit = effectiveEmit(l.ag.Emit, l.emit, true)
	if l.threadID == l.in.root {
		return nil
	}
	load := func(id string) (*erow, error) {
		return l.ds.loadRowDB(ctx, eref{Kind: typeThread, ID: id})
	}
	child, err := load(l.threadID)
	if err != nil {
		return err
	}
	root := l.in.root
	l.in.root = ""
	if child == nil || child.DeletedAt != nil || propRefID(child.Props["agent"]) != l.ag.Identity() {
		return fmt.Errorf("%w: asking conversation unavailable", substrate.ErrForbidden)
	}
	if err := l.inheritReview(propRefID(child.Props[threadRelPare]), load); err != nil {
		return err
	}
	if root != l.in.root {
		return fmt.Errorf("%w: approval belongs to another conversation", substrate.ErrForbidden)
	}
	// The owner has already made the decision for this specific call.
	l.in.autonomy = ""
	return nil
}

// runApprovedCall runs the call an approval holds, as the asking agent's
// foreground call would have run: under its actor, its recorded grant and
// the function's own lifecycle admission, with the idempotency key the
// approval names.
func (ds *dataset) runApprovedCall(ctx context.Context, row *erow) (out string, ok bool, changes []changeEntry) {
	if err := ds.checkRunTokens(ctx); err != nil {
		return toolError(err.Error()), false, nil
	}
	defer func() {
		if r := recover(); r != nil {
			ds.svc.log.Error("substrate: an approved call panicked", "approval", row.ID, "panic", fmt.Sprint(r))
			out, ok = toolError("the approved call failed inside the server"), false
		}
	}()
	reg := ds.registry()
	ag, err := reg.ResolveAgent(propRefID(row.Props["agent"]))
	if err != nil {
		return toolError("the agent that asked is gone: " + err.Error()), false, nil
	}
	args, _ := row.Props["arguments"].(map[string]any)
	thread := propRefID(row.Props["requestedIn"])
	if thread == "" {
		thread = propRefID(row.Props[msgRelThread])
	}
	l := &agentLoop{
		ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: thread,
		emit: anyStrings(row.Props["writes"]), replyTurn: -1,
		in: agentInvocation{
			root:     propRefID(row.Props[msgRelThread]),
			delivery: "approval/" + row.ID,
			tally:    &agentTally{effects: map[string]int{}},
		},
	}
	if rootID := l.rootThread(); rootID != "" {
		if rootRow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: rootID}); err != nil {
			return toolError("cannot read thread configuration: " + err.Error()), false, nil
		} else if rootRow != nil && rootRow.DeletedAt == nil {
			l.in.environment = threadEnvironment(rootRow)
			l.in.environmentBinding = propString(rootRow, "environmentBinding")
			l.in.accounts = normalizeAccounts(anyStrings(rootRow.Props["accounts"]))
			l.in.accountsRestricted = len(l.in.accounts) > 0
		}
	}
	if err := l.recheckApproval(ctx); err != nil {
		return toolError(err.Error()), false, nil
	}
	if fnID := propRefID(row.Props["function"]); fnID == "" {
		if mcpObj, ok := row.Props["mcp"].(map[string]any); ok {
			out, ok = l.runApprovedMCPCall(ctx, mcpObj, args)
			return out, ok, nil
		}
		return toolError("approval carries neither function nor mcp target"), false, nil
	}
	fn, err := reg.ResolveFunction(propRefID(row.Props["function"]))
	if err != nil {
		return toolError("the function is gone: " + err.Error()), false, nil
	}
	actx, release, err := ds.admitCallable(ctx, fn.Package, fn.Identity())
	if err != nil {
		return toolError(err.Error()), false, nil
	}
	defer release()
	// Use the same explicit, offered and implicit aliases as a new turn.
	if err := l.buildTools(actx); err != nil {
		return toolError(err.Error()), false, nil
	}
	tool := l.byName[propString(row, "tool")]
	if tool.fn == nil || tool.fn.Identity() != fn.Identity() || reviewedFunctionDigest(tool.fn) != propString(row, "functionDigest") {
		return toolError("Function or agent access changed. Request a new approval."), false, nil
	}
	if tool.fn.IsHost() {
		return l.runReviewedBuiltin(actx, row, tool, args)
	}
	run := &toolRun{}
	out, ok = l.dispatchFunction(actx, run, tool.fn, args)
	return out, ok, run.changes
}

func (l *agentLoop) runApprovedMCPCall(ctx context.Context, mcpObj, args map[string]any) (string, bool) {
	serverID := propRefID(mcpObj["server"])
	remoteTool, _ := mcpObj["tool"].(string)
	if mcpObj["sandbox"] == true && remoteTool == "workspace_publish" {
		// The account can be gone by now, which also changes the target.
		server, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: serverID})
		if err == nil && server != nil {
			err = l.publishRefusal(ctx, server)
		}
		if err != nil {
			return toolError(err.Error()), false
		}
	}
	row, tool, err := l.liveMCPTool(ctx, serverID, remoteTool)
	if err != nil {
		return toolError(err.Error()), false
	}
	// Old cards have no verifiable destination. Ask for a fresh call.
	if target, _ := mcpObj["targetDigest"].(string); target != tool.targetDigest {
		if tool.sandbox {
			return toolError("something about this environment changed since this was asked, so it did not run. Propose it again, and the owner gets a new request"), false
		}
		return toolError("MCP target or policy changed after the approval was requested. Request a new approval."), false
	}
	return l.callMCPTool(ctx, row, tool, args)
}

// reportApproval writes an approval's outcome in one transaction: its end
// state and what the call answered, and the approvalDecided row in its
// conversation. Then it delivers the row as a background job's end is: to a
// loop running on the conversation, or as a resume of it.
func (ds *dataset) reportApproval(ctx context.Context, row *erow, actor substrate.Actor, state string, out *string, changes []changeEntry) {
	ref := eref{Kind: vocabulary.KindLLMApproval, ID: row.ID}
	thread := propRefID(row.Props[msgRelThread])
	decision := approvalApproved
	if state == approvalDenied {
		decision = approvalDenied
	}
	callable := propRefID(row.Props["function"])
	if callable == "" {
		if mcpObj, ok := row.Props["mcp"].(map[string]any); ok {
			tname, _ := mcpObj["tool"].(string)
			callable = "mcp:" + propRefID(mcpObj["server"]) + "/" + tname
		}
	}
	env := map[string]any{
		"event":    eventApprovalDecided,
		"approval": vocabulary.RecordPath(vocabulary.KindLLMApproval, row.ID),
		"decision": decision,
		"tool":     propString(row, "tool"),
		"callable": callable,
		"agent":    propRefID(row.Props["agent"]),
	}
	// Several helpers can request the same tool on the same root thread.
	// Identify the requesting thread without replaying its arguments.
	if child := propRefID(row.Props["requestedIn"]); child != "" {
		env["requestedIn"] = child
		if ds.jobs.follows(child) {
			// The sub-agent that asked reads it and goes on in its call.
			thread = child
		} else {
			env["subAgent"] = subAgentEnded
		}
	}
	if said := strings.TrimSpace(propString(row, propApprovalReason)); said != "" && state == approvalDenied {
		env[envOwnerSaid], env["note"] = said, ownerSaidNote
	}
	props := map[string]any{"reportedAt": nowUTC().Format(time.RFC3339Nano)}
	if out != nil {
		var parsed map[string]any
		_ = json.Unmarshal([]byte(*out), &parsed)
		ok := state == approvalDone
		env["ok"] = ok
		props["finishedAt"] = props["reportedAt"]
		if ok {
			output := parsed["output"]
			if parsed["truncated"] == true {
				// The result cap replaces the entire output envelope.
				output = parsed
			}
			stampImages(env, resultImages(*out))
			env["output"] = output
			props["output"] = output
			if launch, ok := savedDesktop(row.Props, output); ok {
				props[propDesktopExpiresAt] = launch.ExpiresAt.UTC().Format(time.RFC3339Nano)
			}
		} else {
			msg, _ := parsed["error"].(string)
			if msg == "" {
				msg = *out
			}
			env["error"] = msg
			props["error"] = msg
		}
	}
	var systemRow string
	err := ds.runRecordTx(ctx, actor, exemptConversation, func(t *txn) error {
		t.approvalRun = true
		if cur := row.States[propApprovalState]; state != cur && state != approvalDenied {
			props[propApprovalState] = state
		}
		if _, err := t.patch(ref, substrate.PatchInput{Properties: props}); err != nil {
			return err
		}
		var err error
		systemRow, err = t.putThreadSystemRowID(thread, env, changes, heldOf(row.Props[propHeldTo]))
		return err
	})
	if err != nil {
		// Left unreported: the next open reports it (settleInterruptedApprovals).
		ds.svc.log.Warn("substrate: an approval's outcome was not written", "approval", row.ID, "error", err)
		return
	}
	ds.deliverSystemRow(thread, systemRow, toolJSON(env))
}

// subAgentEnded tells a conversation of a decision that its sub-agent does not
// read: the call that ran it has ended.
const subAgentEnded = "The sub-agent that asked has ended and does not go on by itself. To have it go on, call it with requestedIn as its thread."

// deliverSystemRow hands a system row written outside a running turn to its
// thread: the loop running on it reads the row after its next batch of tool
// results, and a thread with none resumes. A loop that settles first finds
// the row in its settle-time re-check, and a resume lost after that is the
// resolution sweep's.
func (ds *dataset) deliverSystemRow(thread, row, content string) {
	if !ds.postToRun(thread, row, content) {
		ds.resumeNotifiedThread(thread, "", row)
	}
}

// postToRun hands a system row to the loop running on its thread, false when
// there is none.
func (ds *dataset) postToRun(thread, row, content string) bool {
	v, _ := ds.runningThreads.Load(thread)
	l, _ := v.(*agentLoop)
	return l != nil && l.postJob(jobDelivery{row: row, content: content})
}

// loadApproval reads one approval row, nil when it is gone.
func (ds *dataset) loadApproval(ctx context.Context, ref eref) (*erow, error) {
	var row *erow
	err := ds.inTx(ctx, substrate.ActorPerson, true, func(t *txn) error {
		r, err := t.loadRow(ref, false)
		if err == nil && r != nil && r.DeletedAt == nil {
			row = r
		}
		return err
	})
	return row, err
}

// settleInterruptedApprovals is the approvals' open-time sweep, beside the
// jobs': no run of this repository is in flight at open, so a call left
// approved or running was cut off by the last writer's stop. It ends failed
// and is never run again, since nothing tells whether its body already sent;
// every decided approval not yet reported is reported. The resolution sweep
// resumes the conversations these rows land in.
func (ds *dataset) settleInterruptedApprovals(ctx context.Context) error {
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMApproval)
	if err != nil {
		return err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	for _, row := range rows {
		// A stop only discards this session. It is safe to retry after a
		// restart, even when the launch was reported before the stop.
		if propString(row, propDesktopStop) == desktopStopRequested {
			ds.queueDesktopStop(row.ID)
		}
		if propString(row, "reportedAt") != "" {
			continue
		}
		// The report is the approval's: held to its holders, unless they are
		// no longer there (heldto.go settlingHeld).
		ctx, err := ds.settlingHeld(ctx, vocabulary.KindLLMApproval, row.ID)
		if err != nil {
			return fmt.Errorf("settle interrupted approval %s: %w", row.ID, err)
		}
		actor := substrate.Actor(agentActorOf(ds, propRefID(row.Props["agent"])))
		switch state := row.States[propApprovalState]; state {
		case approvalApproved, approvalRunning:
			out := toolError(approvalInterrupted)
			ds.reportApproval(ctx, row, actor, approvalFailed, &out, nil)
		case approvalDenied:
			ds.reportApproval(ctx, row, actor, approvalDenied, nil, nil)
		case approvalDone, approvalFailed:
			var out string
			if state == approvalDone {
				out = toolJSON(map[string]any{"output": row.Props["output"]})
			} else {
				out = toolError(propString(row, "error"))
			}
			ds.reportApproval(ctx, row, actor, state, &out, nil)
		}
	}
	return nil
}

// agentActorOf is an agent's actor by identity, or the agent actor its
// identity spells when the agent is no longer declared.
func agentActorOf(ds *dataset, ident string) string {
	if ag, err := ds.registry().ResolveAgent(ident); err == nil {
		return ag.Actor()
	}
	authority, pkg, name := vocabulary.SplitKindRef(ident)
	if authority == "" {
		return string(substrate.ActorPerson)
	}
	return string(substrate.AgentActor(authority, pkg, name))
}

// propRefID is the referent's id of a stored reference value, either shape.
func propRefID(v any) string {
	ref, _, ok := splitReferenceValue(v)
	if !ok {
		return ""
	}
	return ref.ID
}
