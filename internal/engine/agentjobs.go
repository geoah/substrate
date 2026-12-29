package engine

// Background jobs (decision record 0200). A function declaring
// `execution: background`, or a `tools:` or `subagents:` entry setting
// `background: true`, does not hold the loop: the call answers at once with
// its handle, its tool row carries `job: {state: working}`, and the work runs
// on the service's background context, bounded by the function's own timeout
// or the sub-agent's own budgets and never by the run that started it.
//
// Its end is one transaction: the tool row's `job` moves to where it ended
// and a `system` row `{event: toolCompleted, …}` lands in the thread. Delivery
// is the decision loop's (agentdecision.go): a loop still running on the
// thread reads the row after its next batch of tool results, a settled
// thread resumes under the resume budget and `resume: never`, and the
// resolution sweep is the retry. A job lives in this process alone: a stop
// cancels it, and one a restart interrupted settles `failed` at the next open
// (settleInterruptedJobs), but for a sub-agent's that only waited
// (agentsubagentwait.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A job's states, as the message kind's `job.state` spells them.
const (
	jobWorking   = "working"
	jobCompleted = "completed"
	jobFailed    = "failed"
	jobCanceled  = "canceled"
)

// eventToolCompleted is the `event` of the system row a job's end writes.
const eventToolCompleted = "toolCompleted"

// jobInterrupted is the error a job a restart ended reports.
const jobInterrupted = "interrupted: the server stopped during the job — call the tool again if you still need it"

// jobRetention is how long a finished job stays in memory for `wait`: past
// it, the toolCompleted row in the thread is where its result is read.
const jobRetention = 10 * time.Minute

// agentJob is one background call this process runs or ran lately.
type agentJob struct {
	thread   string
	callID   string
	tool     string
	callable string
	// line is how the call reads, sent again when the job ends.
	line substrate.ToolLine
	turn int
	// root is the conversation the job belongs to, thread's own at the root,
	// and sub says that the call runs a sub-agent.
	root string
	sub  bool
	// row is the call's tool row, whose `job` the end moves.
	row       string
	startedAt time.Time
	// hub is the job's stop: a thread's stop cancels it through stop, the
	// shutdown through the background context, and a sub-agent the job runs
	// settles `stopped` on its own bounded writes, as under a chat turn.
	hub  *turnHub
	done chan struct{}
	// asked is how many calls of the job's sub-agent wait for the owner's
	// decision, and changed closes when that changes. Both under the
	// registry's mu.
	asked   int
	changed chan struct{}
	// heldAlso are the holders of what the job's sub-agent was told since it
	// began: the end is held to them beside its tool row's.
	heldAlso []map[string]any

	// Set before done closes.
	state      string
	ok         bool
	output     string
	systemRow  string
	finishedAt time.Time
}

func (j *agentJob) ended() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

// agentJobs is the dataset's registry of jobs, by thread and call id.
type agentJobs struct {
	mu       sync.Mutex
	byThread map[string]map[string]*agentJob
	// accepted are the background sub-agent calls whose job has yet to
	// start, and followed the sub-agents' threads whose call has not ended,
	// by thread (agentsubagentwait.go).
	accepted []*pendingJob
	followed map[string]*followedChild
}

func (r *agentJobs) add(j *agentJob) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byThread == nil {
		r.byThread = map[string]map[string]*agentJob{}
	}
	if r.byThread[j.thread] == nil {
		r.byThread[j.thread] = map[string]*agentJob{}
	}
	r.byThread[j.thread][j.callID] = j
}

// start is add for a job of the call p: it takes the place p was accepted for
// and the sub-agent's thread p follows.
func (r *agentJobs) start(j *agentJob, p *pendingJob) {
	r.add(j)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.accepted = slices.DeleteFunc(r.accepted, func(other *pendingJob) bool { return other == p })
	if p.child != nil {
		p.child.kept = true
	}
}

func (r *agentJobs) remove(j *agentJob) {
	r.mu.Lock()
	defer r.mu.Unlock()
	jobs := r.byThread[j.thread]
	if jobs[j.callID] == j {
		delete(jobs, j.callID)
	}
	if len(jobs) == 0 {
		delete(r.byThread, j.thread)
	}
}

func (r *agentJobs) get(thread, callID string) *agentJob {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byThread[thread][callID]
}

// working reports whether a job of the thread still runs.
func (r *agentJobs) working(thread string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.byThread[thread] {
		if !j.ended() {
			return true
		}
	}
	return false
}

// stop cancels every working job of a thread, and of the sub-agents of a
// conversation it is the root of, on behalf of actor, and reports how many it
// reached.
func (r *agentJobs) stop(thread string, actor substrate.Actor) int {
	r.mu.Lock()
	var working []*agentJob
	for _, jobs := range r.byThread {
		for _, j := range jobs {
			if (j.thread == thread || j.root == thread) && !j.ended() {
				working = append(working, j)
			}
		}
	}
	r.mu.Unlock()
	for _, j := range working {
		j.hub.stop(actor)
	}
	return len(working)
}

// pendingJob is a background call the current dispatch accepted: the loop
// stamps its tool row `working` and starts it once the row has landed.
type pendingJob struct {
	tool agentTool
	args map[string]any
	// run is the call as the job dispatches it: the accepting call's
	// identity and budget ordinal (so its idempotency key is the one a
	// foreground call would carry), and where the dispatch reports what it
	// wrote.
	run *toolRun
	// caller and root are the thread that made the call and its conversation.
	caller, root string
	// child is set on a sub-agent call whose sub-agent ran and goes on by
	// itself: the job follows its thread (agentsubagentwait.go). since is
	// when the call began, and last and outcome its newest run's.
	child   *followedChild
	sub     *vocabulary.Agent
	since   time.Time
	last    *substrate.AgentResult
	outcome *subagentOutcome
}

// jobDelivery is a finished job's system row, posted to the loop running on
// its thread for the next batch of tool results.
type jobDelivery struct {
	row     string
	content string
}

// background reports whether a call of the tool runs as a job.
func (t agentTool) runsInBackground(ag *vocabulary.Agent) bool {
	switch {
	case t.builtin != "":
		return false
	case t.sub != nil:
		return ag.BackgroundSubagents[t.sub.Identity()]
	case t.fn != nil:
		return t.background || t.fn.Background()
	}
	return false
}

// dispatchBackground accepts a background call: the checks a caller can
// answer at once run here, so a call that can never run fails as a tool
// error now rather than as a toolCompleted row later.
func (l *agentLoop) dispatchBackground(c *toolRun) (string, bool) {
	tool, args := c.tool, c.args
	switch {
	case tool.sub != nil:
		if depth := l.in.depth + 1; depth > l.ag.Budgets.Depth {
			return toolError(fmt.Sprintf("agent depth cap: %s would run at depth %d (cap %d)", tool.sub.Identity(), depth, l.ag.Budgets.Depth)), false
		}
		if input, _ := args["input"].(string); input == "" {
			return toolError("input is required — the task for the sub-agent"), false
		}
		if thread, _ := args["thread"].(string); l.ds.jobs.follows(thread) {
			return toolError(errStillFollowed(thread).Error()), false
		}
	case tool.fn.Input != nil:
		var input any
		if args != nil {
			input = args
		}
		if err := vocabulary.CheckValue(tool.fn.Input, input); err != nil {
			return toolError("input: " + err.Error()), false
		}
	}
	job := &pendingJob{
		tool: tool, args: args, caller: l.threadID, root: l.rootThread(),
		run: &toolRun{call: c.call, turn: c.turn, seq: c.seq, tool: tool, args: args},
	}
	if tool.sub != nil && !l.ds.jobs.accept(job) {
		return toolError(fmt.Sprintf("%d sub-agents of this conversation already work or wait. This call started nothing: make it once one of them has reported", maxSubagentJobs)), false
	}
	c.job = job
	return toolJSON(map[string]any{"job": c.call.ID, "status": jobWorking}), true
}

// jobProps is a tool row's `job` value.
func jobProps(state string, started, finished time.Time) map[string]any {
	props := map[string]any{"state": state, "startedAt": started.Format(time.RFC3339Nano)}
	if !finished.IsZero() {
		props["finishedAt"] = finished.Format(time.RFC3339Nano)
	}
	return props
}

// jobLoop is the loop a job dispatches through: this loop's identity, grants
// and call path, with the ordinal of the call that started it (so its
// idempotency key is the one a foreground call would carry), and nothing a
// later turn of this loop touches. Its tally is its own: a sub-agent job's
// spend is opened on the root thread's agent and thread, so it counts against
// the root's caps, and its end rolls the cost onto the root thread row.
func (l *agentLoop) jobLoop(hub *turnHub, sub bool) *agentLoop {
	in := l.in
	in.complete, in.onThread = nil, nil
	in.emit, in.hub, in.stopHub = nil, nil, hub
	in.notAfter = time.Time{}
	in.tally = &agentTally{effects: map[string]int{}}
	if root := l.in.tally.spend; sub && root != nil {
		in.tally.spend = l.ds.spend.open(root.agent, root.thread)
	}
	// A job is bounded by its function's own timeout, never by the
	// foreground cap a turn's calls take (decision record 0200).
	ag := *l.ag
	ag.Budgets.ToolTimeoutSeconds = 0
	return &agentLoop{
		ds: l.ds, ag: &ag, provider: l.provider, model: l.model, params: l.params,
		client: l.client, in: in, actor: l.actor, threadID: l.threadID,
		emit: l.emit, byName: l.byName, toolCalls: l.toolCalls, replyTurn: -1,
	}
}

// startJob runs a job the loop accepted, once its tool row (row) landed.
func (l *agentLoop) startJob(c *toolRun, row string, started time.Time) {
	p := c.job
	j := &agentJob{
		thread: l.threadID, callID: c.call.ID, tool: c.call.Name, callable: p.tool.callable(), line: c.line,
		root: l.rootThread(), sub: p.tool.sub != nil,
		turn: c.turn, row: row, startedAt: started,
		hub: newTurnHub(), done: make(chan struct{}),
	}
	jl := l.jobLoop(j.hub, p.tool.sub != nil)
	jl.jobRow = row
	ds := l.ds
	ds.jobs.start(j, p)
	// A stop of the turn that read the thread's jobs before this add missed
	// this one; it stopped the turn first, so the job takes it from there.
	if h := l.in.stopHub; h != nil {
		if actor := h.stopper(); actor != "" {
			j.hub.stop(actor)
		}
	}
	ds.spawnJob(j, jl, p)
}

func (ds *dataset) spawnJob(j *agentJob, jl *agentLoop, p *pendingJob) {
	if !ds.spawn("agent background job", func(bg context.Context) { ds.runJob(bg, j, jl, p) }) {
		// The shutdown began: the row stays `working`, and the next open
		// takes it up or settles it as interrupted. A sub-agent's thread stays
		// followed, so that what is still reported goes into it.
		ds.jobs.remove(j)
		ds.spend.finish(jl.in.tally.spend)
	}
}

// runJob is the job's goroutine: the call, then its end.
func (ds *dataset) runJob(bg context.Context, j *agentJob, jl *agentLoop, p *pendingJob) {
	if hook := ds.beforeJob; hook != nil {
		hook()
	}
	// The job and its end are held to its tool row's `heldTo` (heldto.go),
	// never the thread's. Unread, nothing is written for no one: the row
	// stays `working` for the next open.
	raw, cancel := context.WithCancel(bg)
	defer cancel()
	jctx, err := ds.heldBy(raw, typeMessage, j.row)
	if err != nil {
		ds.svc.log.Error("substrate: a background job did not start", "thread", j.thread, "call", j.callID, "error", err)
		if bg.Err() == nil {
			// The server goes on, and no job follows the sub-agent's thread:
			// what is reported goes to the conversation.
			ds.jobs.unfollow(p.child)
		}
		ds.spend.finish(jl.in.tally.spend)
		ds.jobs.remove(j)
		close(j.done)
		return
	}
	j.hub.setRun(jctx, cancel)
	jl.runCtx = jctx
	// A job stopped before it started does no work: it settles canceled.
	var out string
	ok := false
	if j.hub.stopper() == "" && p.child == nil {
		out, ok = ds.runJobCall(jctx, jl, p)
		if goesOn := p.run.job; goesOn != nil {
			p = goesOn
		}
	}
	if j.hub.stopper() == "" && p.child != nil {
		out, ok = ds.followChild(raw, jctx, j, jl, p)
	}
	state := jobCompleted
	if !ok {
		state = jobFailed
	}
	if actor := j.hub.stopper(); actor != "" {
		state, ok, out = jobCanceled, false, toolError(reasonStoppedBy(actor))
		if p.child != nil {
			// Stopped with its call: no sweep and no late decision starts it.
			if _, err := ds.stopIdleThread(context.WithoutCancel(jctx), actor, p.child.thread); err != nil && !errors.Is(err, substrate.ErrNotFound) {
				ds.svc.log.Warn("substrate: a stopped sub-agent's thread does not say so", "thread", p.child.thread, "error", err)
			}
		}
	} else if bg.Err() != nil {
		// The shutdown: nothing is written on a closing pool, and the next
		// open takes the row up or settles it as interrupted. A sub-agent's
		// thread stays followed: an approved call may still end and report.
		ds.spend.finish(jl.in.tally.spend)
		ds.jobs.remove(j)
		close(j.done)
		return
	}
	ds.jobs.unfollow(p.child)
	ds.endJob(jctx, j, jl, p.run, state, ok, jl.capToolResult(out))
}

// runJobCall is the call itself, on the job's own lifecycle lease: the
// run that started it may have released its own. A panic is the job's
// failure, so the row still ends.
func (ds *dataset) runJobCall(ctx context.Context, jl *agentLoop, p *pendingJob) (out string, ok bool) {
	if err := ds.checkRunTokens(ctx); err != nil {
		return toolError(err.Error()), false
	}
	defer func() {
		if r := recover(); r != nil {
			ds.svc.log.Error("substrate: a background job panicked", "thread", jl.threadID, "panic", fmt.Sprint(r))
			out, ok = toolError("the job failed inside the server"), false
		}
	}()
	pkg, ident := "", ""
	if p.tool.sub != nil {
		pkg, ident = p.tool.sub.Package, p.tool.sub.Identity()
	} else {
		pkg, ident = p.tool.fn.Package, p.tool.fn.Identity()
	}
	actx, release, err := ds.admitCallable(ctx, pkg, ident)
	if err != nil {
		return toolError(err.Error()), false
	}
	defer release()
	if p.tool.sub != nil {
		return jl.dispatchSubAgent(actx, p.run, p.tool.sub, p.args)
	}
	return jl.dispatchFunction(actx, p.run, p.tool.fn, p.args)
}

// endJob writes the job's end in one transaction: the tool row's `job`, what
// the call wrote, a sub-agent's spend rolled onto the root thread, and the
// toolCompleted row. Then it delivers: to the loop running on the thread, or
// as a resume of the settled thread.
func (ds *dataset) endJob(bg context.Context, j *agentJob, jl *agentLoop, run *toolRun, state string, ok bool, out string) {
	defer ds.jobs.retire(j)
	finished := nowUTC()
	tally := jl.in.tally
	ctx, cancel := context.WithTimeout(context.WithoutCancel(bg), agentSettleTimeout)
	defer cancel()
	env := map[string]any{
		"event": eventToolCompleted, "toolCallId": j.callID, "name": j.tool, "ok": ok, "output": out,
	}
	if j.callable != "" {
		env["callable"] = j.callable
	}
	var systemRow string
	var rootCost float64
	var rolled bool
	err := ds.runRecordTx(ctx, jl.actor, exemptConversation, func(t *txn) error {
		rolled = false
		t.causedBy = jl.in.causedBy
		props := map[string]any{"job": jobProps(state, j.startedAt, finished)}
		if len(run.changes) > 0 {
			props["changes"] = changeProps(run.changes)
		}
		if run.writes != nil {
			props["subagentWrites"] = run.writes
		}
		if _, err := t.patch(eref{Kind: typeMessage, ID: j.row}, substrate.PatchInput{Properties: props}); err != nil {
			return err
		}
		if tally.spend != nil && tally.spent() {
			var err error
			if rootCost, rolled, err = t.rollJobSpend(tally.spend.thread, tally); err != nil {
				return err
			}
		}
		tool, err := t.loadRow(eref{Kind: typeMessage, ID: j.row}, false)
		if err != nil {
			return err
		}
		var held map[string]any
		if tool != nil {
			held = heldOf(tool.Props[propHeldTo])
		}
		for _, also := range j.heldAlso {
			if ids, ok := storedHoldersOf(also); ok && held != nil {
				held = alsoHeldTo(held, ids)
			}
		}
		systemRow, err = t.putThreadSystemRowID(j.thread, env, run.changes, held)
		return err
	})
	if tally.spend != nil {
		if err == nil && rolled {
			ds.spend.commit(tally.spend, rootCost)
		}
		ds.spend.finish(tally.spend)
	}
	if err != nil {
		// The row stays `working`; the next open settles it as interrupted.
		ds.svc.log.Warn("substrate: a background job's end was not written", "thread", j.thread, "call", j.callID, "error", err)
		close(j.done)
		return
	}
	j.state, j.ok, j.output, j.systemRow, j.finishedAt = state, ok, out, systemRow, finished
	close(j.done)
	ds.deliverJob(j, toolJSON(env))
}

// rollJobSpend adds a sub-agent job's tally to the root thread's counters,
// under the row lock as a settle does, and answers the row's new cost. A
// deleted thread takes none.
func (t *txn) rollJobSpend(thread string, tally *agentTally) (total float64, rolled bool, err error) {
	if err := t.lockRegistryDepShared(); err != nil {
		return 0, false, err
	}
	ref := eref{Kind: typeThread, ID: thread}
	if err := t.lockRecord(ref); err != nil {
		return 0, false, err
	}
	row, err := t.loadRow(ref, true)
	if err != nil || row == nil || row.DeletedAt != nil {
		return 0, false, err
	}
	base := func(key string) int {
		v, _ := anyFloat(row.Props[key])
		return int(v)
	}
	total, _ = anyFloat(row.Props["costUSD"])
	total += tally.cost
	_, err = t.patch(ref, substrate.PatchInput{Properties: map[string]any{
		"promptTokens":     base("promptTokens") + tally.prompt,
		"completionTokens": base("completionTokens") + tally.completion,
		"totalTokens":      base("totalTokens") + tally.prompt + tally.completion,
		"cacheReadTokens":  base("cacheReadTokens") + tally.cacheRead,
		"cacheWriteTokens": base("cacheWriteTokens") + tally.cacheWrite,
		"costUSD":          total,
	}})
	return total, err == nil, err
}

// retire forgets a finished job after jobRetention.
func (r *agentJobs) retire(j *agentJob) {
	time.AfterFunc(jobRetention, func() { r.remove(j) })
}

// deliverJob hands a finished job to its thread: the loop running on it reads
// the row after its next batch of tool results, and a thread with none
// resumes. A loop that settles before reading it finds the row in its
// settle-time re-check, and a resume lost after that is the sweep's.
func (ds *dataset) deliverJob(j *agentJob, content string) {
	if v, ok := ds.runningThreads.Load(j.thread); ok {
		if l, _ := v.(*agentLoop); l != nil {
			if !l.postJob(jobDelivery{row: j.systemRow, content: content}) {
				// The loop is past its settle-time re-check.
				ds.resumeNotifiedThread(j.thread, "", j.systemRow)
				return
			}
			if l.hub != nil {
				okv := j.ok
				started, finished := j.startedAt, j.finishedAt
				l.hub.publish(substrate.AgentEvent{
					Kind: substrate.AgentEventToolFinished, ID: j.callID, Tool: j.tool, Callable: j.callable,
					OK: &okv, Output: j.output, Line: &j.line, Turn: j.turn, Job: j.state,
					StartedAt: &started, FinishedAt: &finished,
				})
			}
			return
		}
	}
	ds.resumeNotifiedThread(j.thread, "", j.systemRow)
}

// postJob queues a delivery for the loop's next batch, and reports false
// once the loop closed its inbox.
func (l *agentLoop) postJob(d jobDelivery) bool {
	l.jobMu.Lock()
	defer l.jobMu.Unlock()
	if l.jobsClosed {
		return false
	}
	l.jobInbox = append(l.jobInbox, d)
	return true
}

// closeJobs closes the inbox and answers the first row it held that the run
// never handed the model, "" when none. A job that ends after it is
// delivered as a resume.
func (l *agentLoop) closeJobs() string {
	l.jobMu.Lock()
	defer l.jobMu.Unlock()
	l.jobsClosed = true
	seen := map[string]bool{}
	for _, id := range l.consumed {
		seen[id] = true
	}
	left := ""
	for _, d := range l.jobInbox {
		if !seen[d.row] && left == "" {
			left = d.row
		}
	}
	l.jobInbox = nil
	return left
}

// consume marks a system row this run handed the model, so the settle-time
// re-check does not resume the thread for it again.
func (l *agentLoop) consume(row string) {
	l.jobMu.Lock()
	defer l.jobMu.Unlock()
	l.consumed = append(l.consumed, row)
}

// consumedRows is every system row this run handed the model.
func (l *agentLoop) consumedRows() []string {
	l.jobMu.Lock()
	defer l.jobMu.Unlock()
	return append([]string(nil), l.consumed...)
}

// deliverJobs appends the jobs that finished since the last batch to the
// run's messages, after its tool results, as the replay would hand their rows
// over: user content carrying the envelope.
func (l *agentLoop) deliverJobs(messages []llm.Message) []llm.Message {
	l.jobMu.Lock()
	inbox := l.jobInbox
	l.jobInbox = nil
	seen := map[string]bool{}
	for _, id := range l.consumed {
		seen[id] = true
	}
	for _, d := range inbox {
		if seen[d.row] {
			continue
		}
		seen[d.row] = true
		l.consumed = append(l.consumed, d.row)
		messages = append(messages, llm.Message{Role: llm.RoleUser, Content: d.content, ImageDigests: approvalImages(d.content)})
	}
	l.jobMu.Unlock()
	return messages
}

// waitJobBound is how long a `wait` call may hold the loop: what it asked
// for, inside what is left of the run less the reserve the run's last turn
// keeps.
func waitJobBound(asked time.Duration, deadline, now time.Time) time.Duration {
	if deadline.IsZero() {
		return max(asked, 0)
	}
	left := deadline.Sub(now)
	bound := left - deadlineReserve(left)
	if asked > 0 {
		bound = min(bound, asked)
	}
	return max(bound, 0)
}

// dispatchWait is the `wait` host function: it holds the loop on the named
// jobs of this thread until each finished, the bound passed or the run ended,
// and answers what finished and what is still working. A job it answers is
// consumed: its toolCompleted row is not handed over again.
func (l *agentLoop) dispatchWait(ctx context.Context, args map[string]any) (string, bool) {
	raw, _ := args["jobs"].([]any)
	var ids []string
	for _, v := range raw {
		if s, _ := v.(string); s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) == 0 {
		return toolError("jobs is required — the job ids background calls answered with"), false
	}
	asked := time.Duration(0)
	if f, ok := anyFloat(args["timeoutSeconds"]); ok && f > 0 {
		asked = time.Duration(f * float64(time.Second))
	}
	deadline, _ := ctx.Deadline()
	timer := time.NewTimer(waitJobBound(asked, deadline, nowUTC()))
	defer timer.Stop()
	completed := []any{}
	working := []string{}
	waiting := []any{}
	var unknown []string
	expired := false
	for _, id := range ids {
		j := l.ds.jobs.get(l.threadID, id)
		if j == nil {
			unknown = append(unknown, id)
			continue
		}
		asked, changed := l.ds.jobs.waitsForOwner(j)
		for asked == 0 && !expired && !j.ended() {
			select {
			case <-j.done:
			case <-changed:
				asked, changed = l.ds.jobs.waitsForOwner(j)
			case <-timer.C:
				expired = true
			case <-ctx.Done():
				expired = true
			}
		}
		if !j.ended() {
			if asked > 0 {
				// The owner may take days, so nothing waits for them here.
				waiting = append(waiting, map[string]any{"job": id, "waitingForOwner": asked})
				continue
			}
			working = append(working, id)
			continue
		}
		if j.state == "" {
			// Its end was not written: the next open reports it.
			working = append(working, id)
			continue
		}
		l.consume(j.systemRow)
		completed = append(completed, map[string]any{"job": id, "ok": j.ok, "state": j.state, "output": j.output})
	}
	out := map[string]any{"completed": completed, "working": working}
	var notes []string
	if len(waiting) > 0 {
		out["waiting"] = waiting
		notes = append(notes, "a waiting job goes on by itself once the owner has decided on its calls, and its result comes as a toolCompleted message: do not wait for it and do not do its part yourself")
	}
	if len(unknown) > 0 {
		out["unknown"] = unknown
		notes = append(notes, "an unknown job is not running in this thread now: a finished one's result is its toolCompleted message")
	}
	if len(notes) > 0 {
		out["note"] = strings.Join(notes, ". ")
	}
	return toolJSON(out), true
}

// stopIdleThread is a stop of a thread with no running turn, whose jobs it
// canceled or whose work was to go on by itself: the thread settles
// `stopped`, so nothing resumes it until its owner writes again.
func (ds *dataset) stopIdleThread(ctx context.Context, actor substrate.Actor, threadID string) (*substrate.AgentResult, error) {
	res := &substrate.AgentResult{Thread: threadID, Status: threadStopped, Reason: reasonStoppedBy(actor), Cause: substrate.CauseRequested}
	err := ds.inTx(ctx, actor, true, func(t *txn) error {
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		ref := eref{Kind: typeThread, ID: threadID}
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		row, err := t.loadRow(ref, true)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return fmt.Errorf("%w: thread %s", substrate.ErrNotFound, threadID)
		}
		if status, _ := row.Props["status"].(string); status == threadRunning {
			// A continuation holds it: the jobs are stopped, the run is its own.
			res.Status, res.Reason, res.Cause = status, "", ""
			return nil
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: ds.withCause(map[string]any{
			"status": threadStopped, "reason": res.Reason, "finishedAt": t.now.Format(time.RFC3339Nano),
		}, turnFailure{cause: substrate.CauseRequested})})
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// settleInterruptedJobs ends every tool row a stopped writer left `working`:
// at open no job of this repository runs, so each one's work was lost, but
// for a sub-agent whose thread had settled (followInterrupted). The row moves to `failed` and its toolCompleted row says so, which the sweep
// then delivers like any other.
func (ds *dataset) settleInterruptedJobs(ctx context.Context) error {
	rows, err := ds.db.QueryContext(ctx, `
		SELECT id, props FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND props->'job'->>'state' = $2
		ORDER BY id`, typeMessage, jobWorking)
	if err != nil {
		return err
	}
	var found []interruptedCall
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			_ = rows.Close()
			return err
		}
		props := map[string]any{}
		if err := json.Unmarshal(raw, &props); err != nil {
			_ = rows.Close()
			return err
		}
		writes, _ := props["subagentWrites"].(map[string]any)
		found = append(found, interruptedCall{
			id: id, props: props, thread: referenceID(props[msgRelThread]), child: referenceID(writes["thread"]),
		})
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var followed []func()
	for _, f := range found {
		thread := f.thread
		callID, _ := f.props["toolCallId"].(string)
		name, _ := f.props["name"].(string)
		started := nowUTC()
		if job, _ := f.props["job"].(map[string]any); job != nil {
			if s, _ := job["startedAt"].(string); s != "" {
				if at, perr := time.Parse(time.RFC3339Nano, s); perr == nil {
					started = at
				}
			}
		}
		start, stopped, err := ds.followInterrupted(ctx, f, started)
		if err != nil {
			return fmt.Errorf("take up interrupted job %s: %w", f.id, err)
		}
		if start != nil {
			followed = append(followed, start)
			continue
		}
		out := toolError(jobInterrupted)
		if f.child != "" {
			out = toolJSON(map[string]any{"error": jobInterrupted, "thread": f.child})
		}
		env := map[string]any{"event": eventToolCompleted, "toolCallId": callID, "name": name, "ok": false, "output": out}
		if callable, _ := f.props["callable"].(string); callable != "" {
			env["callable"] = callable
		}
		// The settlement is the job's: held to its tool row's holders, unless
		// they are no longer there (heldto.go).
		jctx, err := ds.settlingHeld(ctx, typeMessage, f.id)
		if err != nil {
			return fmt.Errorf("settle interrupted job %s: %w", f.id, err)
		}
		if stopped {
			// No late decision and no sweep starts the sub-agent.
			if _, err := ds.stopIdleThread(jctx, substrate.ActorSystem, f.child); err != nil {
				return fmt.Errorf("stop the sub-agent of job %s: %w", f.id, err)
			}
		}
		err = ds.inTx(jctx, substrate.ActorSystem, true, func(t *txn) error {
			if _, err := t.patch(eref{Kind: typeMessage, ID: f.id}, substrate.PatchInput{Properties: map[string]any{
				"job": jobProps(jobFailed, started, t.now),
			}}); err != nil {
				return err
			}
			if thread == "" {
				return nil
			}
			_, err := t.putThreadSystemRowID(thread, env, nil, heldOf(f.props[propHeldTo]))
			return err
		})
		if err != nil {
			return fmt.Errorf("settle interrupted job %s: %w", f.id, err)
		}
		ds.svc.log.Warn("substrate: a background job was interrupted by a stop, marked failed",
			"thread", thread, "call", strings.TrimSpace(callID))
	}
	for _, start := range followed {
		start()
	}
	return nil
}
