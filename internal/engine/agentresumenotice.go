package engine

// WHAT A CONVERSATION SAYS WHILE THE HOURLY RESUME BUDGET HOLDS IT BACK. The
// budget (resumeBudgetPerHour, agentdecision.go) refuses a resume the thread's
// own reports asked for, and the refusal used to reach the server's log alone:
// the owner saw a chat that stood still. The thread now says so itself, in a
// `system` llm/message of plain words, which every client already shows as
// the substrate's own turn.
//
// The row is no report: it carries no `heldTo`, so no run starts from it
// (dueResolution), and it is kept out of everything the agent and the budget
// read. threadRows drops it, which keeps it from the replay, the compaction
// and the queue, and systemRowsSince does not count it. Said once per wait: a
// wait ends when the thread settles again, so the notice is written only where
// none stands after the thread's last settle. That is read from the stored
// rows, so a sweep, a retry or a restart finds it again and writes no second.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// resumeNoticePrefix opens the text of every notice, which is how the rows are
// told from the reports beside them. The text is plain words, never an
// envelope, so a client that decodes no event shows it as it stands.
const resumeNoticePrefix = "This chat is waiting"

// isResumeNotice reports whether a stored message is a notice of a wait.
func isResumeNotice(props map[string]any) bool {
	content, _ := props["content"].(string)
	return props["role"] == msgRoleSystem && strings.HasPrefix(content, resumeNoticePrefix)
}

// notResumeNotice is the predicate that leaves the notices out of a read of the
// thread's messages aliased e.
func notResumeNotice(b *builder) string {
	return `coalesce(e.props->>'content', '') NOT LIKE ` + b.arg(resumeNoticePrefix+"%")
}

// resumeNoticeText says that the chat waits, and until about when. now fixes
// the day: a time that is not today's names its date. More reports move the
// time later and the notice is said once, so the time is the earliest one.
// resumes says that the sweep picks the reports up by itself: it does not for
// a thread that ended in an error or that shutdown stopped. sub says that the
// one held is a sub-agent of the chat the notice stands in.
func resumeNoticeText(until, now time.Time, zone *time.Location, chat, resumes, sub bool) string {
	until, now = until.In(zone), now.In(zone)
	when := until.Format("15:04 MST")
	if uy, um, ud := until.Date(); uy != now.Year() || um != now.Month() || ud != now.Day() {
		when += until.Format(" on 2 January")
	}
	held := "it"
	if sub {
		held = "a sub-agent working for it"
	}
	text := fmt.Sprintf("%s: more than %d reports (answers, approvals, finished jobs and the like) reached %s within the last hour, which is as many as an agent answers in an hour. ",
		resumeNoticePrefix, resumeBudgetPerHour, held)
	if resumes {
		text += fmt.Sprintf("They can be picked up again at about %s at the earliest, later if more arrive.", when)
	} else {
		text += fmt.Sprintf("The limit lifts at about %s at the earliest, later if more arrive, but the work may not carry on by itself then.", when)
	}
	// A message to the chat does not start a sub-agent's thread.
	if chat && !sub {
		text += " A message from you starts it."
	}
	return text
}

// resumeFreesAt is when the thread's budget has room again: when the oldest of
// the rows that put it over has been counted for an hour. n is the count read
// and since the start of the window it was read over.
func (ds *dataset) resumeFreesAt(ctx context.Context, threadID string, since time.Time, n int) (time.Time, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, ds.db, b, "e", threadID)
	if err != nil {
		return time.Time{}, err
	}
	var at time.Time
	err = ds.db.QueryRowContext(ctx, `
		SELECT e.created_at FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' = `+b.arg(msgRoleSystem)+` AND e.created_at > `+b.arg(since)+`
		  AND `+notResumeNotice(b)+`
		ORDER BY e.created_at, e.id OFFSET `+b.arg(n-resumeBudgetPerHour-1)+` LIMIT 1`,
		b.args...).Scan(&at)
	return at.Add(time.Hour), err
}

// noteResumeWait writes the thread's notice that its resume waits for the
// budget, unless this wait has one. A failure is logged and changes nothing:
// the budget holds the resume back whether or not the owner is told.
func (ds *dataset) noteResumeWait(ctx context.Context, thread *erow, since time.Time, n int) {
	until, err := ds.resumeFreesAt(ctx, thread.ID, since, n)
	if err != nil {
		// No row is a budget that has room again meanwhile.
		if !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrNoRows) {
			ds.svc.log.Warn("substrate: resume: when the thread's budget has room was not read", "thread", thread.ID, "error", err)
		}
		return
	}
	status := propString(thread, "status")
	resumes := status == threadOK || status == threadOverBudget || thread.Props[propThreadPaused] != nil
	zone := ds.repositoryZone(ctx)
	sub := propString(thread, "mode") == agentModeSubagent
	ds.sayResumeWait(ctx, thread.ID, resumeNoticeText(until, nowUTC(), zone,
		propString(thread, "mode") == agentModeChat, resumes, false))
	if !sub {
		return
	}
	// The conversation at the top is what its person reads.
	root := thread
	for parent := referenceID(root.Props[threadRelPare]); parent != ""; parent = referenceID(root.Props[threadRelPare]) {
		row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: parent})
		if err != nil || row == nil {
			ds.svc.log.Warn("substrate: resume: a held sub-agent's conversation was not read", "thread", thread.ID, "error", err)
			return
		}
		root = row
	}
	if root != thread {
		ds.sayResumeWait(ctx, root.ID, resumeNoticeText(until, nowUTC(), zone, false, true, true))
	}
}

// sayResumeWait writes the notice into one thread, unless it is running or
// holds one since it last settled.
func (ds *dataset) sayResumeWait(ctx context.Context, threadID, text string) {
	err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		ref := eref{Kind: typeThread, ID: threadID}
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		row, err := t.loadRow(ref, true)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		// A run that holds the thread settles and looks again.
		if propString(row, "status") == threadRunning {
			return nil
		}
		after, ok := settledAt(row)
		if !ok {
			after = time.Unix(0, 0)
		}
		said, err := t.resumeNoticeAfter(threadID, after)
		if err != nil || said {
			return err
		}
		id, err := newID()
		if err != nil {
			return err
		}
		_, err = t.putThreadSystemContent(threadID, id, text, nil, nil)
		return err
	})
	if err != nil {
		ds.svc.log.Warn("substrate: resume: the thread was not told that its resume waits", "thread", threadID, "error", err)
	}
}

// resumeNoticeAfter reports whether the thread holds a notice of a wait
// written after the time given.
func (t *txn) resumeNoticeAfter(threadID string, after time.Time) (bool, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	ofThread, err := threadMessagesWhere(t.ctx, t.tx, b, "e", threadID)
	if err != nil {
		return false, err
	}
	var said bool
	err = t.row(`
		SELECT EXISTS (SELECT 1 FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+ofThread+`
		  AND e.props->>'role' = `+b.arg(msgRoleSystem)+` AND e.created_at > `+b.arg(after)+`
		  AND e.props->>'content' LIKE `+b.arg(resumeNoticePrefix+"%")+`)`,
		b.args...).Scan(&said)
	return said, err
}
