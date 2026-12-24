package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

const (
	// linePatience is how long a run waits in line. A server from v0.145.0 on
	// gives a run up two hours and two minutes after the answer at the latest,
	// which has to hold this, the longest run and the minute around it. One from
	// before does so after 17 minutes, whatever the answer says.
	linePatience = time.Hour
	// lineLook is how often the line is looked at without a place that got free:
	// for a sandbox that is ready by now, and for runs that waited too long.
	lineLook = 5 * time.Second
)

const (
	lineCanceled  = "It was taken out of the line with workspace_cancel."
	lineRestarted = "The program that runs the commands stopped while it waited in line."
	lineClosed    = "Its draft was closed while it waited in line."
	lineChanged   = "The environment's commands were changed while it waited in line, and the secret variables of its call are not for the new ones."
)

// errNotDue holds until the line is looked at with the new settings.
var errNotDue = errors.New("the sandbox is not prepared with the new settings yet")

// waiter is one that waits for a place: a run in the background, or without a
// job a call that waits itself.
type waiter struct{ job *pendingCheck }

// queuedRun marks a draft whose run waits in line, and keeps what the run must
// not change until it starts.
type queuedRun struct {
	Check bool   `json:"check,omitempty"`
	Phase string `json:"phase"`
}

// unstarted is a run that never left the line.
type unstarted struct {
	Check  bool   `json:"check,omitempty"`
	Reason string `json:"reason"`
}

// answer takes the place of the run's result in workspace_status. A server
// takes a result without an exit code for an interrupted run, and hands its
// output to the conversation.
func (u *unstarted) answer() (key string, result map[string]any) {
	key, what := "lastExec", "command"
	if u.Check {
		key, what = "lastCheck", "check"
	}
	return key, map[string]any{
		"notRun": true,
		"output": "This " + what + " did not run. " + u.Reason + " The draft is as it was, and this counts as no attempt. Start it again if it is still needed.",
	}
}

// linesUp tells whether a run in the background waits for a place. A worker for
// a single project and one with a baked checkout refuse it.
func (s *workspaceStore) linesUp() bool {
	return s.capacity != nil && s.config.Worktree != nil && s.config.Worktree.Actor == nil
}

// enqueueLocked puts a run in line. Until it starts, the draft keeps its phase,
// its results and its count of attempts in the record.
func (s *workspaceStore) enqueueLocked(ctx context.Context, job *pendingCheck, w *workspace) (any, error) {
	if len(s.line) >= maxWaiting {
		return nil, fmt.Errorf("%d commands of other drafts wait in line already, and no more can. Read and edit this draft meanwhile, and try again in a few minutes", len(s.line))
	}
	w.Queued = &queuedRun{Check: !job.isExec, Phase: w.Phase}
	w.NotRun = nil
	w.Phase = job.phase()
	w.Revision++
	if err := s.save(job.scope, w); err != nil {
		return nil, err
	}
	job.ctx, job.waiting = context.WithoutCancel(ctx), true
	job.task, job.revision, job.until, job.work = w.Task, w.Revision, s.now().Add(linePatience), s.config.work
	if w.ExpiresAt.Before(job.until) {
		job.until = w.ExpiresAt
	}
	limit := min(linePatience+s.backgroundTimeout()+time.Minute, w.ExpiresAt.Sub(s.now()))
	s.addJobLocked(job)
	s.line = append(s.line, &waiter{job})
	s.tellWaitingLocked()
	s.followLocked()
	return map[string]any{
		"task": w.Task, "revision": w.Revision, "running": true, "limitSeconds": int(limit.Seconds()), "waiting": s.waitingLocked(job.scope),
	}, nil
}

// waitingLocked says that a draft's run waits in line, or nothing.
func (s *workspaceStore) waitingLocked(scope string) string {
	job := s.jobs[scope]
	if job == nil || !job.waiting {
		return ""
	}
	what, before := "command", "It is the next one."
	if !job.isExec {
		what = "check"
	}
	switch n := slices.IndexFunc(s.line, func(w *waiter) bool { return w.job == job }); n {
	case 0:
	case 1:
		before = "1 other waits before it."
	default:
		before = fmt.Sprintf("%d others wait before it.", n)
	}
	return fmt.Sprintf("This %s waits in line for a place. %s It starts by itself, at the latest in an hour or not at all, and you are told when it ends. Until then the draft can be read but not changed. workspace_cancel takes it out of the line.", what, before)
}

func (s *workspaceStore) leaveLineLocked(w *waiter) {
	s.line = slices.DeleteFunc(s.line, func(other *waiter) bool { return other == w })
	s.tellWaitingLocked()
}

// forgetLocked takes a run that waits out of the line. It leaves the record.
func (s *workspaceStore) forgetLocked(job *pendingCheck) {
	s.line = slices.DeleteFunc(s.line, func(w *waiter) bool { return w.job == job })
	delete(s.jobs, job.scope)
	job.waiting = false
	close(job.done)
	s.tellWaitingLocked()
}

// dropLocked ends a run that waits, and says why it did not run.
func (s *workspaceStore) dropLocked(job *pendingCheck, reason string) {
	s.forgetLocked(job)
	w, _, err := s.loadUnlockedCheck(job.scope)
	if err == nil && w != nil && w.Task == job.task && w.Revision == job.revision {
		w.notStarted(reason)
		if err = s.save(job.scope, w); err != nil {
			if s.unsaid == nil {
				s.unsaid = map[string]string{}
			}
			s.unsaid[job.scope] = reason
		}
		if job.callbackURL != "" {
			go s.postWatchCallback(job.callbackURL, job.callbackToken, job.scope, w.Task, w.Revision, w.Phase)
		}
	}
	if err != nil {
		slog.Error("cannot note that a command did not run", "error", err)
	}
}

// notStarted gives a draft back what it was before its run got in line.
func (w *workspace) notStarted(reason string) {
	if w.Queued == nil {
		return
	}
	w.NotRun = &unstarted{Check: w.Queued.Check, Reason: reason}
	w.Phase = w.Queued.Phase
	if w.Phase == "verified" && !w.Verified {
		w.Phase = "edited"
	}
	w.Queued = nil
}

// followLocked has the line looked after as long as there is a run in it.
func (s *workspaceStore) followLocked() {
	if s.following {
		return
	}
	s.following = true
	go func() {
		ctx := context.Background()
		for {
			away := s.guests.reachable(ctx)
			allow := s.allowed(ctx)
			elsewhere := allow.in.changes()
			s.mu.Lock()
			s.advanceLocked(ctx, allow, away)
			if !slices.ContainsFunc(s.line, func(w *waiter) bool { return w.job != nil }) {
				s.following = false
				s.mu.Unlock()
				return
			}
			freed := s.freedLocked()
			s.mu.Unlock()
			select {
			case <-freed:
			case <-elsewhere:
			case <-time.After(lineLook):
			}
		}
	}()
}

// advanceLocked starts the runs in line that there is a place for, first come,
// first served. One whose sandbox is not ready lets the next one pass.
func (s *workspaceStore) advanceLocked(ctx context.Context, allow allowance, away error) {
	calls := 0 // that wait themselves and come before
	for _, w := range slices.Clone(s.line) {
		job := w.job
		if job == nil {
			calls++
			continue
		}
		if !s.now().Before(job.until) {
			reason := "It waited in line for an hour, and no place got free."
			if job.blocked != nil {
				reason = "It waited in line for an hour, and at the end the sandbox could not take it: " + sentence(job.blocked.Error())
			}
			s.dropLocked(job, reason)
			continue
		}
		full := s.held || len(s.placed)+calls >= allow.most
		if full && job.blocked == nil {
			continue
		}
		before := job.blocked
		if job.blocked = away; away == nil {
			job.blocked = s.startQueuedLocked(ctx, job, allow, calls, full)
		}
		if before == nil && job.blocked != nil {
			s.tellWaitingLocked()
		}
	}
}

// aheadLocked counts those in line before one of them, or all. A run whose
// sandbox is not ready keeps nobody waiting.
func (s *workspaceStore) aheadLocked(me *waiter) (n int) {
	for _, w := range s.line {
		if w == me {
			break
		}
		if w.job == nil || w.job.blocked == nil {
			n++
		}
	}
	return n
}

// startQueuedLocked starts a run that waited, over the revision that was
// accepted, and counts it, if there is room for it now. After an error it stays
// in line. Without any room, full, it only learns whether the sandbox is ready.
func (s *workspaceStore) startQueuedLocked(ctx context.Context, job *pendingCheck, allow allowance, ahead int, full bool) error {
	w, _, err := s.loadUnlockedCheck(job.scope)
	if err != nil {
		return err
	}
	if w == nil || w.Queued == nil || w.Task != job.task || w.Revision != job.revision {
		if job.waiting {
			s.forgetLocked(job)
		}
		return nil
	}
	if err := s.guests.usable(ctx, w.SHA); err != nil {
		return err
	}
	if job.adopted {
		if err := s.guests.due(ctx); err != nil {
			return err
		}
	}
	if full || !s.placeLocked(job.scope, allow, ahead) {
		return nil
	}
	job.prevPhase = w.Queued.Phase
	w.Queued = nil
	w.begin(job)
	if err := s.save(job.scope, w); err != nil {
		// It would be tried again at each end of another command.
		s.leavePlaceLocked(job.scope)
		s.dropLocked(job, "The draft could not be saved: "+sentence(err.Error()))
		return nil
	}
	s.line = slices.DeleteFunc(s.line, func(w *waiter) bool { return w.job == job })
	job.waiting = false
	s.launchLocked(job.ctx, job, w)
	return nil
}

// takeLine hands over the runs that wait, for the store that follows this one.
func (s *workspaceStore) takeLine() []*pendingCheck {
	s.mu.Lock()
	defer s.mu.Unlock()
	var jobs []*pendingCheck
	for _, w := range s.line {
		if w.job != nil {
			jobs = append(jobs, w.job)
			delete(s.jobs, w.job.scope)
		}
	}
	s.line = nil
	s.tellWaitingLocked()
	return jobs
}

// adoptLine lets the runs that waited in the store before this one go on
// waiting here, where the new settings hold. One that brought secrets ends, if
// what gets them is not what they were opened for.
func (s *workspaceStore) adoptLine(jobs []*pendingCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range jobs {
		job.adopted, job.blocked = true, errNotDue
		s.addJobLocked(job)
		s.line = append(s.line, &waiter{job})
		if job.work != s.config.work && variablesFrom(job.ctx).secret() {
			s.dropLocked(job, lineChanged)
		}
	}
	if len(s.line) > 0 {
		s.followLocked()
	}
}
