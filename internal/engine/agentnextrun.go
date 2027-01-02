package engine

// THE NEXT RUN (decision record 0346). A chat's run has limits of its own:
// turns, tool calls and a deadline. Work larger than one run ended there and
// waited for its person to press Continue. Where the agent keeps a plan with
// steps it can still do, the run now ends without a last reply: its settle
// writes a `system` row that names the plan (`workContinued`), and the
// thread resumes from that row as it does from an approval's outcome
// (agentdecision.go). A stop, `resume: never`, the hourly resume budget, the
// spend caps and the sweep after a restart hold for it as for any resume.
//
// A run that something outside the work ended goes on the same way: the
// server's restart, or a provider that was busy or away. The sweep starts
// the run after one of those, so a provider has time to come back.
//
// The plan is the condition and the brake. Without one, or with none of its
// steps left for the agent, a run ends as it did: with a last reply.
// maxContinuations bounds how far one message of the person goes, and
// maxIdleRuns ends work whose plan no longer moves.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// eventWorkContinued is the `event` of the row that starts the next run.
const eventWorkContinued = "workContinued"

const (
	// maxContinuations is how often work goes on by itself after one message
	// of the person: with a ten minute deadline, about two hours.
	maxContinuations = 12
	// maxIdleRuns is how many runs in a row may leave the plan as they found
	// it before the work stops for the person.
	maxIdleRuns = 3
)

// savePlanNudge follows a run's last notice where a current plan is all the
// work lacks to go on. It is never stored, as the notices are not.
const savePlanNudge = "If the request needs more work than this, use this turn to save or update its plan with every step and its status. " +
	"The work then goes on by itself in a new run."

// The words the next run opens with.
const (
	nextRunAfterLimit = "The last run reached its limit before the work was finished, and this run goes on with it. "
	nextRunAfterStop  = "The server restarted during the last run, and this run goes on with its work. " +
		"A call that was running then may have taken effect, so check before you make it again. "
	nextRunAfterOutage = "The model's provider failed during the last run, and this run goes on with its work. "
	nextRunWork        = "Do the open steps of the plan and keep it current. Do not repeat what is done. " +
		"Reply when the request is finished, or when only the person can unblock it."
	// nextRunReply stands for nextRunWork where the last turn left the plan
	// no step to do and the request no reply.
	nextRunReply = "Its plan has no step left that you can do now. " +
		"Reply to the person: say what was done, and what still waits and for whom."
)

// nextRunWindow is how long after the next run of a thread's work was due
// the sweep still starts it. Past it the thread waits for its person, whose
// approval or answer still resumes it. A provider that asks for a longer
// wait than this leaves the work to its person at once.
const nextRunWindow = time.Hour

// outages are the failures of a provider that a later call may not meet.
var outages = []string{
	substrate.CauseProviderRateLimited, substrate.CauseProviderOverloaded, substrate.CauseProviderUnavailable,
}

// unfinished reports whether a settle with this status and cause left its
// work to a next run: a limit of the run's own, the server's stop, or a
// provider's outage.
func unfinished(status, cause string) bool {
	switch status {
	case threadOverBudget:
		return true
	case threadStopped:
		return cause == substrate.CauseShutdown
	case threadError:
		return slices.Contains(outages, cause)
	}
	return false
}

// nextRunReserve is how much of a run's window is left when work that goes
// on moves to its next run. It is wider than deadlineReserve because a call
// the deadline cuts is one the next run makes again.
func nextRunReserve(window time.Duration) time.Duration {
	return min(2*time.Minute, window/4)
}

// nextRun is what a run whose work goes on leaves to the one after it.
type nextRun struct {
	// plan is the path of the llm/task the work follows, and planSteps a
	// digest of its steps as this run left them. The rest of a plan is what
	// the agent says of the work, new words for work that stands still too.
	plan      string
	planSteps string
	// openSteps counts the steps that are neither done nor skipped, 0 for a
	// run that only gives the reply.
	openSteps int
	// continuation counts how often the work went on by itself since the
	// person's last word, this time included.
	continuation int
	// cause is what ended the run before, on a row read back.
	cause string
}

func (n *nextRun) envelope(cause string) map[string]any {
	next := nextRunAfterLimit
	switch {
	case cause == substrate.CauseShutdown || cause == substrate.CauseInterrupted:
		next = nextRunAfterStop
	case slices.Contains(outages, cause):
		next = nextRunAfterOutage
	}
	if n.openSteps > 0 {
		next += nextRunWork
	} else {
		next += nextRunReply
	}
	return map[string]any{
		"event": eventWorkContinued, "reason": cause, "next": next,
		"plan": n.plan, "planSteps": n.planSteps, "openSteps": n.openSteps,
		"continuation": n.continuation,
	}
}

// workContinuedRow is the envelope of a row that started a run by itself.
func workContinuedRow(role, content string) (*nextRun, bool) {
	if role != msgRoleSystem {
		return nil, false
	}
	var env struct {
		Event        string `json:"event"`
		Reason       string `json:"reason"`
		Plan         string `json:"plan"`
		PlanSteps    string `json:"planSteps"`
		OpenSteps    int    `json:"openSteps"`
		Continuation int    `json:"continuation"`
	}
	if json.Unmarshal([]byte(content), &env) != nil || env.Event != eventWorkContinued {
		return nil, false
	}
	return &nextRun{plan: env.Plan, planSteps: env.PlanSteps, openSteps: env.OpenSteps, continuation: env.Continuation, cause: env.Reason}, true
}

// goesOn decides whether the run's work goes on in a next run. planless says
// that only a plan kept since the person's last word is missing, which the
// agent can still save. A read that fails ends the run as before.
func (l *agentLoop) goesOn(ctx context.Context) (next *nextRun, planless bool) {
	// A low or medium effort is a ceiling its person chose.
	effort := l.in.turnContext.effort
	if l.turns == 0 || l.hub == nil || l.in.mode != agentModeChat || l.in.parent != "" ||
		l.in.autonomy == autonomyPlan || l.ag.Resume == vocabulary.AgentResumeNever ||
		effort == "low" || effort == "medium" || !l.offersThreadTask() || l.stopRequested() != "" {
		return nil, false
	}
	next, planless, err := l.ds.planNextRun(ctx, l.threadID, l.ag.Identity(), l.in.continued, false)
	if err != nil {
		if ctx.Err() == nil {
			l.ds.svc.log.Warn("substrate: whether a run's work goes on was not read", "thread", l.threadID, "error", err)
		}
		return nil, false
	}
	return next, planless
}

// goesOnAfterCrash is goesOn for a chat's run that no process is left to
// decide for.
func (ds *dataset) goesOnAfterCrash(ctx context.Context, threadID string) *nextRun {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil || row == nil || isExternalThread(row) || propString(row, "mode") != agentModeChat || propString(row, "autonomy") == autonomyPlan {
		return nil
	}
	ag, err := ds.registry().ResolveAgent(referenceID(row.Props["agent"]))
	if err != nil || ag.Resume == vocabulary.AgentResumeNever {
		return nil
	}
	next, _, err := ds.planNextRun(ctx, threadID, ag.Identity(), false, true)
	if err != nil {
		ds.svc.log.Warn("substrate: whether an interrupted run's work goes on was not read", "thread", threadID, "error", err)
		return nil
	}
	return next
}

// planNextRun reads whether the thread's plan lets its work go on. continued
// is a run the person's Continue started, crashed one the server did not end
// itself.
func (ds *dataset) planNextRun(ctx context.Context, threadID, agent string, continued, crashed bool) (next *nextRun, planless bool, err error) {
	said, effort, went, err := ds.sinceTheirWord(ctx, threadID)
	if err != nil || effort == "low" || effort == "medium" {
		return nil, false, err
	}
	// The person's Continue is their word too, and writes no row.
	if continued {
		went = nil
	}
	count := 0
	if len(went) > 0 {
		count = went[0].continuation
		// The second crash in a row may be the work's own doing.
		if crashed && went[0].cause == substrate.CauseInterrupted {
			return nil, false, nil
		}
	}
	if count >= maxContinuations {
		return nil, false, nil
	}
	next, planless, err = ds.openPlan(ctx, threadID, agent, said)
	if err != nil || next == nil {
		return nil, planless, err
	}
	idle := 0
	for i, was := range went {
		if was.plan != next.plan || was.planSteps != next.planSteps || was.continuation != count-i {
			break
		}
		idle++
	}
	if idle >= maxIdleRuns {
		return nil, false, nil
	}
	next.continuation = count + 1
	return next, false, nil
}

// sinceTheirWord reads when the person's last message landed, the effort it
// asked for, and the rows that started a run by themselves since, newest
// first.
func (ds *dataset) sinceTheirWord(ctx context.Context, threadID string) (said time.Time, effort string, went []*nextRun, err error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, ds.db, b, "e", threadID)
	if err != nil {
		return time.Time{}, "", nil, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT e.props->>'role', e.created_at, coalesce(e.props->>'effort', ''),
		       CASE WHEN e.props->>'role' = `+b.arg(msgRoleSystem)+` THEN coalesce(e.props->>'content', '') ELSE '' END
		FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' IN ('user', `+b.arg(msgRoleSystem)+`)
		ORDER BY e.created_at DESC, e.id DESC`, b.args...)
	if err != nil {
		return time.Time{}, "", nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var role, content string
		if err := rows.Scan(&role, &said, &effort, &content); err != nil {
			return time.Time{}, "", nil, err
		}
		if role == "user" {
			return said, effort, went, nil
		}
		if was, ok := workContinuedRow(role, content); ok {
			went = append(went, was)
		}
	}
	if err := rows.Err(); err != nil {
		return time.Time{}, "", nil, err
	}
	return time.Time{}, "", nil, fmt.Errorf("thread %s holds no message of a person", threadID)
}

// openPlan is the newest plan the agent saved in the thread since said that
// has a step it can do now. planless is a thread with no plan saved since:
// an older one is work of an earlier request, which this run does not
// resume.
func (ds *dataset) openPlan(ctx context.Context, threadID, agent string, said time.Time) (next *nextRun, planless bool, err error) {
	b := &builder{}
	thread, err := threadRecordsWhere(ctx, ds.db, b, "t", []string{vocabulary.KindLLMTask}, threadID)
	if err != nil {
		return nil, false, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT t.id, t.props->>'phase' = 'active', coalesce(t.props->'steps', '[]')
		FROM records t
		WHERE t.kind = `+b.arg(vocabulary.KindLLMTask)+` AND t.deleted_at IS NULL AND `+thread+`
		  AND t.props->'agent'->>'ref' = `+b.arg(vocabulary.RecordPath(kindAgent, agent))+`
		  AND t.props->>'operation' = 'plan' AND t.updated_at > `+b.arg(said)+`
		ORDER BY t.updated_at DESC, t.id`, b.args...)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	planless = true
	for rows.Next() {
		planless = false
		var id string
		var active bool
		var raw []byte
		if err := rows.Scan(&id, &active, &raw); err != nil {
			return nil, false, err
		}
		var steps []struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(raw, &steps); err != nil {
			return nil, false, err
		}
		doable, open := 0, 0
		for _, step := range steps {
			switch step.Status {
			case "pending", "working":
				doable++
				open++
			case "waiting", "blocked":
				open++
			}
		}
		if next == nil && active && doable > 0 {
			next = &nextRun{
				plan: vocabulary.RecordPath(vocabulary.KindLLMTask, id), planSteps: fmt.Sprintf("%.6x", sha256.Sum256(raw)), openSteps: open,
			}
		}
	}
	return next, planless, rows.Err()
}

// startedByItself reports whether the newest thing in the thread that asks
// for a reply is the row of a run whose work went on. That run takes the
// agent's high-effort limits: its work has shown it needs them.
func startedByItself(rows []threadRow) bool {
	for i := len(rows) - 1; i >= 0; i-- {
		if role := rows[i].role(); role == "assistant" || role == "user" {
			return false
		}
		if _, ok := workContinuedRow(rows[i].role(), rows[i].content()); ok {
			return true
		}
	}
	return false
}

// continueWork writes the row the next run starts from, inside the
// transaction that settles the thread, and answers its id and when the thread
// settled: just before the row, so that the sweep finds it where this process
// ends before that run starts.
func (t *txn) continueWork(threadID string, next *nextRun, cause string, held map[string]any) (id string, settled time.Time, err error) {
	id, err = t.putThreadSystemRowID(threadID, next.envelope(cause), nil, held)
	return id, t.now.Add(-time.Microsecond), err
}

// waitingRow is a system row a settled thread holds that no run has read.
type waitingRow struct {
	id string
	// startsWork is a row that starts a run by itself.
	startsWork bool
	// held is the row's `heldTo`.
	held any
}

// waitingRows lists, oldest first, the live system rows of the thread
// written after since.
func (ds *dataset) waitingRows(ctx context.Context, threadID string, since time.Time) ([]waitingRow, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, ds.db, b, "e", threadID)
	if err != nil {
		return nil, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT e.id, coalesce(e.props->>'content', ''), coalesce(e.props->'`+propHeldTo+`', 'null') FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' = `+b.arg(msgRoleSystem)+` AND e.created_at > `+b.arg(since)+`
		ORDER BY e.created_at, e.id`, b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []waitingRow
	for rows.Next() {
		var r waitingRow
		var content string
		var held []byte
		if err := rows.Scan(&r.id, &content, &held); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(held, &r.held); err != nil {
			return nil, err
		}
		_, r.startsWork = workContinuedRow(msgRoleSystem, content)
		out = append(out, r)
	}
	return out, rows.Err()
}

// heldToWaiting is ctx with the holders of every system row the turn is the
// first to read added to whom it is held to: those no run has read
// (unreadSince), and first, which starts the turn, with those after it. first
// is "" for a turn a message starts. Work that goes on waits as one of these
// rows, so a job's end or a decision that starts the next run in its place
// holds that run to the last one's persons and apps too. It answers the time
// after which those rows were written.
func (ds *dataset) heldToWaiting(ctx context.Context, thread *erow, first string) (context.Context, time.Time, error) {
	since, settled := unreadSince(thread)
	if first != "" {
		row, err := ds.loadRowDB(ctx, eref{Kind: typeMessage, ID: first})
		if err != nil {
			return ctx, since, err
		}
		if row != nil {
			if before := row.CreatedAt.Add(-time.Microsecond); !settled || before.Before(since) {
				since = before
			}
		}
	}
	ctx, _ = withRunJoiners(ctx)
	return ctx, since, ds.joinWaiting(ctx, thread.ID, since)
}

// joinWaiting adds the holders of the thread's system rows written after since
// to the joiners ctx carries.
func (ds *dataset) joinWaiting(ctx context.Context, threadID string, since time.Time) error {
	rows, err := ds.waitingRows(ctx, threadID, since)
	if err != nil {
		return err
	}
	_, joiners := withRunJoiners(ctx)
	for _, r := range rows {
		persons, tokens, err := ds.storedHolders(ctx, r.held)
		if err != nil {
			return err
		}
		joiners.add(persons, tokens...)
	}
	return nil
}

// settledAt is when the thread last settled, false for one that never has.
func settledAt(row *erow) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339Nano, propString(row, "finishedAt"))
	return at, err == nil
}

// propThreadUnread is when the system rows begin that a settled thread's last
// run left unread, where one of them is older than the settle.
const propThreadUnread = "unreadSince"

// unreadSince is the time after which a settled thread may hold system rows no
// run has read, false for one that has never settled.
func unreadSince(row *erow) (time.Time, bool) {
	at, ok := settledAt(row)
	if from, err := time.Parse(time.RFC3339Nano, propString(row, propThreadUnread)); err == nil && (!ok || from.Before(at)) {
		return from, true
	}
	return at, ok
}

// dueResolution is the row the sweep starts a run of a settled thread from,
// "" where none is due. What a person or a job reported resumes a thread at
// any time. Work that goes on by itself is due once the wait its provider
// asked for is over, and for nextRunWindow, and nothing else resumes a chat
// that something outside its work ended. What a limit held back is due
// whenever the limit lets it (dueRun). A row that is held to nobody starts no
// run (errAskAgain): it waits for the person's next message.
func (ds *dataset) dueResolution(ctx context.Context, row *erow) (string, error) {
	settled, ok := settledAt(row)
	if !ok {
		return "", nil
	}
	since, _ := unreadSince(row)
	rows, err := ds.waitingRows(ctx, row.ID, since)
	rows = slices.DeleteFunc(rows, func(r waitingRow) bool { return r.held == nil })
	if err != nil || len(rows) == 0 {
		return "", err
	}
	if row.Props[propThreadPaused] != nil {
		return rows[0].id, nil
	}
	startsWork := func(r waitingRow) bool { return r.startsWork }
	status := propString(row, "status")
	reported := slices.ContainsFunc(rows, func(r waitingRow) bool { return !r.startsWork })
	if reported && (status == threadOK || status == threadOverBudget) {
		return rows[0].id, nil
	}
	wait, _ := anyFloat(row.Props[propThreadRetryAfter])
	due := settled.Add(time.Duration(wait) * time.Second)
	if now := nowUTC(); !slices.ContainsFunc(rows, startsWork) || now.Before(due) || now.After(due.Add(nextRunWindow)) {
		return "", nil
	}
	return rows[0].id, nil
}

// awaitsNextRun reports whether the thread's work goes on in a run that has
// not settled: the row that starts it was written as the thread settled, and
// the thread has not settled since. A paused thread awaits one too.
func (ds *dataset) awaitsNextRun(ctx context.Context, threadID string) (bool, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil || row == nil || row.DeletedAt != nil {
		return false, err
	}
	if row.Props[propThreadPaused] != nil {
		return true, nil
	}
	settled, ok := settledAt(row)
	if !ok {
		return false, nil
	}
	rows, err := ds.waitingRows(ctx, threadID, settled)
	return slices.ContainsFunc(rows, func(r waitingRow) bool { return r.startsWork }), err
}

// stopNextRun is a stop of work that goes on by itself which no run took: it
// came between two runs, or as one settled. The thread settles `stopped`, or
// the run that began meanwhile takes the stop, whose outcome it answers. took
// is false for a thread whose work does not go on.
func (ds *dataset) stopNextRun(ctx context.Context, actor substrate.Actor, threadID string) (res *substrate.AgentResult, took bool, err error) {
	deadline := time.Now().Add(repeatedSendWait)
	for {
		waits, werr := ds.awaitsNextRun(ctx, threadID)
		if werr != nil {
			return nil, true, werr
		}
		if !waits {
			return res, took, err
		}
		hub, herr := ds.runningTurn(ctx, threadID)
		if herr == nil {
			// That run may settle before the stop reaches it too.
			hub.stop(actor)
			took = true
			if res, err = hub.wait(ctx); ctx.Err() != nil {
				return res, took, err
			}
			continue
		}
		if !errors.Is(herr, substrate.ErrNoRunningTurn) {
			return nil, true, herr
		}
		stopped, serr := ds.stopIdleThread(ctx, actor, threadID)
		if serr != nil || stopped.Status != threadRunning {
			return stopped, true, serr
		}
		// A run holds the thread and is not reachable yet.
		if !time.Now().Before(deadline) {
			return nil, true, herr
		}
		select {
		case <-ctx.Done():
			return nil, true, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
