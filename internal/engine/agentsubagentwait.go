package engine

// A SUB-AGENT THAT GOES ON BY ITSELF (decision record 0372). A sub-agent's
// run ends when it has nothing left to do now, though what it started may
// still be open: a call that waits for the owner's approval, a check a
// sandbox runs, a job of its own. The call that started the sub-agent has not
// ended then. It is a job of its conversation (agentjobs.go) from there on,
// whether it was made in the background or not: its tool row says `working`,
// the job follows the sub-agent's thread, runs it again once nothing is open
// and the thread holds a row no run has read, and ends the call when nothing
// is left. So every outcome goes into the thread that asked for it, and the
// caller hears once.
//
// `followed` names each sub-agent's thread whose call has not ended. Nothing
// else resumes such a thread: resumeNotifiedThread and the sweep tell its
// call. A restart finds the call by its tool row, whose `subagentWrites`
// names the thread from the moment it opens (settleInterruptedJobs).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// maxSubagentJobs is how many sub-agents of one conversation work or wait in
// the background at once.
const maxSubagentJobs = 4

// followRecheck is how long a call that waits goes without looking at its
// sub-agent's thread again when nothing told it to: what it waits for may
// have been deleted, and a spend cap ends without a word.
const followRecheck = 2 * time.Minute

// statusWaiting is the `status` of a sub-agent call whose sub-agent goes on
// by itself.
const statusWaiting = "waiting"

// followedChild is a sub-agent's thread whose call has not ended.
type followedChild struct {
	thread string
	// caller is the thread that made the call.
	caller string
	// news holds a value once the thread may hold something new.
	news chan struct{}
	// kept is set once a job follows the thread. Without one, the run that
	// made the call lets go of it as it ends.
	kept bool
}

// follow notes that caller's call runs the sub-agent's thread, and answers nil
// where another call of it has not ended.
func (r *agentJobs) follow(thread, caller string, kept bool) *followedChild {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.followed[thread] != nil {
		return nil
	}
	if r.followed == nil {
		r.followed = map[string]*followedChild{}
	}
	f := &followedChild{thread: thread, caller: caller, kept: kept, news: make(chan struct{}, 1)}
	r.followed[thread] = f
	return f
}

func (r *agentJobs) unfollow(f *followedChild) {
	if f == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.followed[f.thread] == f {
		delete(r.followed, f.thread)
	}
}

// follows reports whether the call that runs the thread has not ended.
func (r *agentJobs) follows(thread string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.followed[thread] != nil
}

// tell has the call that runs the thread look at it again, false where none
// does.
func (r *agentJobs) tell(thread string) bool {
	r.mu.Lock()
	f := r.followed[thread]
	r.mu.Unlock()
	if f == nil {
		return false
	}
	select {
	case f.news <- struct{}{}:
	default:
	}
	return true
}

func errStillFollowed(thread string) error {
	return fmt.Errorf("thread %s has not finished the call it was given: it goes on by itself, and its result comes as a toolCompleted message", thread)
}

// accept keeps a place among the conversation's background sub-agents for p,
// false where they are all taken. startJob gives it to the job.
func (r *agentJobs) accept(p *pendingJob) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, other := range r.accepted {
		if other.root == p.root {
			n++
		}
	}
	for _, jobs := range r.byThread {
		for _, j := range jobs {
			if j.root == p.root && j.sub && !j.ended() {
				n++
			}
		}
	}
	if n >= maxSubagentJobs {
		return false
	}
	r.accepted = append(r.accepted, p)
	return true
}

// letGo drops what a run of caller took and gave to no job.
func (r *agentJobs) letGo(caller string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.accepted = slices.DeleteFunc(r.accepted, func(p *pendingJob) bool { return p.caller == caller })
	for thread, f := range r.followed {
		if f.caller == caller && !f.kept {
			delete(r.followed, thread)
		}
	}
}

// waitsForOwner says how many calls of the job's sub-agent wait for the
// owner's decision, and gives a channel that closes when that changes.
func (r *agentJobs) waitsForOwner(j *agentJob) (int, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j.changed == nil {
		j.changed = make(chan struct{})
	}
	return j.asked, j.changed
}

func (r *agentJobs) setWaitsForOwner(j *agentJob, n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j.asked == n {
		return
	}
	j.asked = n
	if j.changed != nil {
		close(j.changed)
		j.changed = nil
	}
}

// childStands is how a sub-agent's settled thread stands.
type childStands struct {
	row *erow
	// asked are its calls that wait for the owner's decision. open counts
	// everything of it that has yet to report into the thread.
	asked, open int
	// unread is the first row a run of it has yet to read, "" for none.
	unread string
}

// childStands reads how the sub-agent's thread stands. What is open is read
// before what is unread: a report ends the one in the transaction that writes
// the other.
func (ds *dataset) childStands(ctx context.Context, thread string) (childStands, error) {
	var s childStands
	if ds.jobs.working(thread) {
		s.open++
	}
	count := func(kind, property, where string, into ...any) error {
		b := &builder{}
		arg := b.arg(kind)
		names, err := recordsNamingThread(ctx, ds.db, b, "e", []string{kind}, property, thread)
		if err != nil {
			return err
		}
		return ds.db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE e.states->>'`+propApprovalState+`' = `+b.arg(approvalPending)+`)
			FROM records e WHERE e.kind = `+arg+` AND e.deleted_at IS NULL AND `+names+` AND `+where, b.args...).Scan(into...)
	}
	var approvals, watches, none int
	if err := count(vocabulary.KindLLMApproval, "requestedIn", `NOT (e.props ? 'reportedAt')`, &approvals, &s.asked); err != nil {
		return s, err
	}
	if err := count(vocabulary.KindLLMWatch, msgRelThread, `e.props->>'state' = '`+watchStateActive+`' AND e.props->>'kind' <> '`+watchKindGitHubCI+`'`, &watches, &none); err != nil {
		return s, err
	}
	s.open += approvals + watches
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
	if err != nil || row == nil || row.DeletedAt != nil {
		return s, err
	}
	s.row = row
	s.unread, err = ds.dueResolution(ctx, row)
	return s, err
}

// goesOnByItself reports whether a sub-agent whose run settled with status has
// more to do.
func (s childStands) goesOnByItself(status string) bool {
	return s.row != nil && (status == threadOK || status == threadOverBudget) && (s.open > 0 || s.unread != "")
}

// waitingResult is the answer of a sub-agent call that has not ended: what
// the sub-agent said so far, and what the caller does with it.
func waitingResult(sub *vocabulary.Agent, res *substrate.AgentResult, s childStands, writes map[string]any) map[string]any {
	out := map[string]any{"status": statusWaiting, "thread": res.Thread, "saidSoFar": res.Reply}
	if writes != nil {
		out["writes"] = writes
	}
	what := "work that it started"
	if s.asked > 0 {
		out["waitingForOwner"] = s.asked
		what = "the owner's decision on " + waitingCalls(s.asked)
	}
	out["note"] = fmt.Sprintf("%s has not finished. It waits for %s and goes on by itself. Its result comes later as a toolCompleted message for this call. Do not call it again and do not do its part yourself.", sub.Name, what)
	return out
}

func waitingCalls(n int) string {
	if n == 1 {
		return "1 call"
	}
	return fmt.Sprintf("%d calls", n)
}

// followChild ends the call of a job whose sub-agent goes on by itself: it
// waits until nothing of the sub-agent's thread is open, runs it again, and
// answers the call's result once nothing is left. raw is the job's context
// before anyone holds it: each run is held to the rows it starts from, as a
// conversation's is.
func (ds *dataset) followChild(raw, held context.Context, j *agentJob, jl *agentLoop, p *pendingJob) (string, bool) {
	f := p.child
	defer ds.jobs.setWaitsForOwner(j, 0)
	for {
		s, err := ds.childStands(held, f.thread)
		switch {
		case held.Err() != nil:
			return "", false
		case err != nil:
			ds.svc.log.Warn("substrate: how a sub-agent's thread stands was not read", "thread", f.thread, "error", err)
		case s.row == nil:
			return toolError(p.sub.Name + " did not finish: its thread was deleted"), false
		case ds.threadGone(held, j.thread) || ds.threadGone(held, j.root):
			return toolError("the conversation was deleted"), false
		case propString(s.row, "status") != threadRunning && !s.goesOnByItself(propString(s.row, "status")):
			return ds.childResult(held, j, p, s)
		case ds.lostRun(s.row):
			// Settled as interrupted, as the sweep settles it, and read again.
			if err := ds.settleLostThreads(raw); err == nil {
				continue
			} else if raw.Err() == nil {
				ds.svc.log.Warn("substrate: a sub-agent's lost run was not settled", "thread", f.thread, "error", err)
			}
		case s.open > 0 || propString(s.row, "status") == threadRunning:
			// A person may write to the sub-agent: that run tells the call as it
			// ends (agentLoop.run).
			ds.jobs.setWaitsForOwner(j, s.asked)
			ds.rollJob(held, j, jl)
		default:
			ds.jobs.setWaitsForOwner(j, 0)
			ran, err := ds.continueChild(raw, j, jl, p, s)
			if err != nil {
				ds.endFollowed(context.WithoutCancel(held), f.thread, err)
				return toolJSON(map[string]any{"error": err.Error(), "thread": f.thread}), false
			}
			if ran {
				continue
			}
		}
		select {
		case <-f.news:
		case <-held.Done():
		case <-time.After(followRecheck):
		}
	}
}

// lostRun reports whether the thread says `running` past its lease, and no run
// of this process holds it.
func (ds *dataset) lostRun(row *erow) bool {
	if propString(row, "status") != threadRunning || !leaseExpired(propString(row, "leaseUntil"), nowUTC()) {
		return false
	}
	_, live := ds.runningThreads.Load(row.ID)
	return !live
}

// endFollowed settles a sub-agent's thread that cannot go on, so that no sweep
// starts it once its call has ended. A run that failed settled it already.
func (ds *dataset) endFollowed(ctx context.Context, thread string, why error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
	if err == nil && row != nil && propString(row, "status") != threadError {
		err = ds.endConversation(ctx, thread, why)
	}
	if err != nil {
		ds.svc.log.Warn("substrate: a sub-agent that cannot go on was not settled", "thread", thread, "error", err)
	}
}

func (ds *dataset) threadGone(ctx context.Context, thread string) bool {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
	return err == nil && (row == nil || row.DeletedAt != nil)
}

// continueChild runs the sub-agent's thread once more, from its first unread
// row: held to whom that row and the others it reads name, stopped with its
// conversation, and paid for by it. ran is false where it has to wait, for a
// spend cap, the hourly resume budget or another run of the thread. An error
// ends the call.
func (ds *dataset) continueChild(raw context.Context, j *agentJob, jl *agentLoop, p *pendingJob, s childStands) (ran bool, err error) {
	later := func(why string, err error) (bool, error) {
		if raw.Err() == nil {
			ds.svc.log.Warn("substrate: a sub-agent does not go on yet", "thread", s.row.ID, "why", why, "error", err)
		}
		return false, nil
	}
	defer func() {
		if r := recover(); r != nil {
			ds.svc.log.Error("substrate: a sub-agent that went on panicked", "thread", s.row.ID, "panic", fmt.Sprint(r))
			ran, err = false, errors.New("the job failed inside the server")
		}
	}()
	if hook := ds.beforeGoingOn; hook != nil {
		hook(raw)
	}
	ctx, err := ds.heldBy(raw, typeMessage, s.unread)
	if err != nil {
		return later("whom it acts for was not read", err)
	}
	ctx, since, err := ds.heldToWaiting(ctx, s.row, s.unread)
	if err != nil {
		return later("whom the waiting rows act for was not read", err)
	}
	sub, err := ds.registry().ResolveAgent(referenceID(s.row.Props["agent"]))
	if err != nil {
		return false, err
	}
	rootRow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: j.root})
	if err != nil || rootRow == nil {
		return later("its conversation was not read", err)
	}
	root, err := ds.registry().ResolveAgent(referenceID(rootRow.Props["agent"]))
	if err != nil {
		return false, err
	}
	if !ds.admitResume(ctx, s.row.ID, "") {
		return false, nil
	}
	ds.spend.expireCap()
	hold, err := ds.spendHold(ctx, root, j.root)
	if err == nil && hold.text == "" {
		hold, err = ds.allowanceHold(ctx, sub, s.row.ID)
	}
	if err != nil {
		return later("whether a limit holds it was not read", err)
	}
	if hold.text != "" {
		// The sweep tells the call once the limit lets it. The conversation
		// says so too: it is what its person reads.
		for _, thread := range []string{s.row.ID, j.root} {
			if err := ds.pauseThread(ctx, thread, hold); err != nil {
				ds.svc.log.Warn("substrate: a held sub-agent's thread does not say so", "thread", thread, "error", err)
			}
		}
		return false, nil
	}
	ctx, release, err := ds.admitCallable(withSpendAdmitted(ctx, root), sub.Package, sub.Identity())
	if err != nil {
		return false, err
	}
	defer release()
	ds.rollJob(ctx, j, jl)
	jl.in.tally = &agentTally{effects: map[string]int{}, spend: ds.spend.open(root.Identity(), j.root)}
	outcome := &subagentOutcome{}
	res, err := ds.runAgent(ctx, sub, agentInvocation{
		mode: agentModeSubagent, threadID: s.row.ID, resume: true, reportsSince: since,
		parent: j.thread, root: j.root, stopHub: j.hub, tally: jl.in.tally, outcome: outcome,
		causedBy: jl.in.causedBy, causalDepth: jl.in.causalDepth, callStack: jl.in.callStack,
	})
	switch {
	case raw.Err() != nil || j.hub.stopper() != "":
		return true, nil
	case errors.Is(err, substrate.ErrConflict):
		return later("another run holds it", err)
	case err != nil:
		return false, err
	}
	p.last, p.outcome = res, outcome
	return true, nil
}

// childResult is the result of a call whose sub-agent has nothing left to do,
// read back from its rows where its last run was not the call's: another
// process's, or one that a person started in the sub-agent's thread.
func (ds *dataset) childResult(ctx context.Context, j *agentJob, p *pendingJob, s childStands) (string, bool) {
	res, outcome := p.last, p.outcome
	if res == nil || outcome == nil || outcome.finishedAt != propString(s.row, "finishedAt") {
		outcome = nil
		res = &substrate.AgentResult{
			Thread: s.row.ID, Status: propString(s.row, "status"),
			Reason: propString(s.row, "reason"), Cause: propString(s.row, "cause"),
		}
		rows, err := ds.threadRows(ctx, s.row.ID)
		if err != nil {
			return toolJSON(map[string]any{"error": err.Error(), "thread": s.row.ID}), false
		}
		for _, r := range slices.Backward(rows) {
			if r.props["role"] == "assistant" {
				res.Reply, _ = r.props["content"].(string)
				break
			}
		}
	}
	entries, held, err := ds.childAccount(ctx, s.row.ID, p.since, 0)
	if err != nil {
		ds.svc.log.Warn("substrate: what a sub-agent wrote was not read", "thread", s.row.ID, "error", err)
	} else {
		p.run.writes = subagentWrites(s.row.ID, entries)
	}
	j.heldAlso = append(held, heldOf(s.row.Props[propHeldTo]))
	return toolJSON(subagentResult(p.sub, res, outcome, p.run.writes)), res.Status != threadError
}

// childAccount reads what a sub-agent's thread wrote since, and the threads of
// the agents it called with it, and whom the rows it was told are held to.
func (ds *dataset) childAccount(ctx context.Context, thread string, since time.Time, depth int) (entries []changeEntry, held []map[string]any, err error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	of, err := threadMessagesWhere(ctx, ds.db, b, "e", thread)
	if err != nil {
		return nil, nil, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT e.props - 'content' FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+of+`
		  AND e.props->>'role' IN ('tool', `+b.arg(msgRoleSystem)+`) AND e.created_at >= `+b.arg(since)+`
		ORDER BY e.created_at, e.id`, b.args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	var called []string
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, nil, err
		}
		props := map[string]any{}
		if err := json.Unmarshal(raw, &props); err != nil {
			return nil, nil, err
		}
		for _, c := range listOf(props["changes"]) {
			entry, _ := c.(map[string]any)
			kind, _ := entry["kind"].(string)
			id, _ := entry["id"].(string)
			if kind == typeThread {
				continue // what a run's end writes of its own thread
			}
			entries = append(entries, changeEntry{kind: kind, id: id})
		}
		if w, _ := props["subagentWrites"].(map[string]any); w != nil {
			called = append(called, referenceID(w["thread"]))
		}
		if h := heldOf(props[propHeldTo]); h != nil && props["role"] == msgRoleSystem {
			held = append(held, h)
		}
	}
	if err := rows.Err(); err != nil || depth >= vocabulary.MaxAgentDepth {
		return entries, held, err
	}
	for _, id := range called {
		more, _, err := ds.childAccount(ctx, id, since, depth+1)
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, more...)
	}
	return entries, held, nil
}

// rollJob puts what a job has spent onto its conversation's thread before it
// waits, so that a wait of days, or a restart, loses none of it.
func (ds *dataset) rollJob(ctx context.Context, j *agentJob, jl *agentLoop) {
	tally := jl.in.tally
	jl.in.tally = &agentTally{effects: map[string]int{}}
	if tally.spend == nil {
		return
	}
	defer ds.spend.finish(tally.spend)
	if !tally.spent() {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentSettleTimeout)
	defer cancel()
	var total float64
	var rolled bool
	err := ds.runRecordTx(ctx, jl.actor, exemptConversation, func(t *txn) error {
		var err error
		total, rolled, err = t.rollJobSpend(tally.spend.thread, tally)
		return err
	})
	if err != nil {
		ds.svc.log.Warn("substrate: a job's spend was not put on its conversation", "thread", j.root, "call", j.callID, "error", err)
		return
	}
	if rolled {
		ds.spend.commit(tally.spend, total)
	}
}

func (t *agentTally) spent() bool { return t.cost > 0 || t.prompt > 0 || t.completion > 0 }

// interruptedCall is a working tool row a restart left, with the sub-agent's
// thread it runs.
type interruptedCall struct {
	id     string
	props  map[string]any
	child  string
	thread string
}

// stoppedByHand reports whether a stop somebody asked for ended the thread's
// work, and not a shutdown.
func stoppedByHand(row *erow) bool {
	return propString(row, "status") == threadStopped && propString(row, propThreadCause) == substrate.CauseRequested
}

// followInterrupted takes up a sub-agent call that a restart found working:
// where its sub-agent's thread settled, the call goes on as it would have.
// It answers what starts the job, which waits until every interrupted call was
// taken up or settled: one sub-agent may wait for another. Nil leaves the call
// to be settled as interrupted: the restart ended a run, or, where stopped is
// true, came between a stop of the conversation and the end of the call.
func (ds *dataset) followInterrupted(ctx context.Context, c interruptedCall, started time.Time) (start func(), stopped bool, err error) {
	if c.child == "" || c.thread == "" {
		return nil, false, nil
	}
	child, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: c.child})
	if err != nil || child == nil || child.DeletedAt != nil {
		return nil, false, err
	}
	if status := propString(child, "status"); status != threadOK && status != threadOverBudget {
		return nil, false, nil
	}
	if ds.jobs.follows(c.child) {
		return func() {}, false, nil
	}
	if ds.svc.operator {
		// An operator's process runs no agent: the call waits for the server,
		// and what is reported meanwhile goes into the sub-agent's thread.
		ds.jobs.follow(c.child, c.thread, true)
		return func() {}, false, nil
	}
	caller, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: c.thread})
	if err != nil || caller == nil || caller.DeletedAt != nil {
		return nil, false, err
	}
	sub, serr := ds.registry().ResolveAgent(referenceID(child.Props["agent"]))
	ag, aerr := ds.registry().ResolveAgent(referenceID(caller.Props["agent"]))
	if serr != nil || aerr != nil {
		return nil, false, nil
	}
	root := caller
	stopped = stoppedByHand(caller)
	for range vocabulary.MaxAgentDepth {
		parent := referenceID(root.Props[threadRelPare])
		if parent == "" {
			break
		}
		if root, err = ds.loadRowDB(ctx, eref{Kind: typeThread, ID: parent}); err != nil || root == nil {
			return nil, false, err
		}
		stopped = stopped || stoppedByHand(root)
	}
	if stopped {
		return nil, true, nil
	}
	callID, _ := c.props["toolCallId"].(string)
	name, _ := c.props["name"].(string)
	callable, _ := c.props["callable"].(string)
	turn, _ := anyFloat(c.props["turn"])
	since := started
	if ran, _ := c.props["ran"].(map[string]any); ran != nil {
		if at, ok := parseWatchTime(ran["startedAt"]); ok && at.Before(since) {
			since = at
		}
	}
	j := &agentJob{
		thread: c.thread, root: root.ID, sub: true, callID: callID, tool: name, callable: callable,
		turn: int(turn), row: c.id, startedAt: started, hub: newTurnHub(), done: make(chan struct{}),
	}
	jl := &agentLoop{
		ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: c.thread, replyTurn: -1,
		in: agentInvocation{root: root.ID, stopHub: j.hub, tally: &agentTally{effects: map[string]int{}}},
	}
	p := &pendingJob{run: &toolRun{}, sub: sub, since: since, child: ds.jobs.follow(c.child, c.thread, true)}
	ds.jobs.add(j)
	return func() { ds.spawnJob(j, jl, p) }, false, nil
}
