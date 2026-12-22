package engine

// A RUN THAT WAITS FOR A SPEND CAP (decision record 0349). A thread's next run
// may be one nobody sends a message for: work that goes on (agentnextrun.go),
// an approval's outcome, a job's end (agentdecision.go), or a message sent
// while the last turn ran (agentqueue.go). At a spend cap, or with the
// operator's allowance used up, that run is refused as any run is, and there
// is nobody to read the refusal. So the thread says which limit it waits at
// (`paused`), and the sweep starts the run once the limit lets it, however
// long that takes. The thread's next `status` ends the pause, whether a run, a
// person's message or a stop writes it.

import (
	"context"
	"fmt"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// propThreadPaused is the limit a thread's next run waits at.
const propThreadPaused = "paused"

func pausedValue(hold spendHold) map[string]any {
	v := map[string]any{"limitKind": hold.limit.LimitKind, "reason": hold.text}
	if hold.limit.RetryAt != "" {
		v["retryAt"] = hold.limit.RetryAt
	}
	return v
}

// pauseThread writes on a settled thread that its next run waits at hold. One
// that already says so is written again only when the limit or when it ends is
// another. since is when the reports the refused run was to read begin
// (heldToWaiting), zero where the thread itself says it: a report whose write
// waited behind the settle is older than the settle, and the run that starts
// once the limit lets it must find it all the same.
func (ds *dataset) pauseThread(ctx context.Context, threadID string, hold spendHold, since time.Time) error {
	return ds.patchSettled(ctx, threadID, func(row *erow) (map[string]any, bool) {
		props, value := map[string]any{}, pausedValue(hold)
		if was, ok := row.Props[propThreadPaused].(map[string]any); !ok ||
			was["limitKind"] != value["limitKind"] || was["retryAt"] != value["retryAt"] {
			props[propThreadPaused] = value
		}
		if at, ok := unreadSince(row); ok && !since.IsZero() && since.Before(at) {
			props[propThreadUnread] = since.UTC().Format(time.RFC3339Nano)
		}
		return props, len(props) > 0
	})
}

// endPause drops the pause of a thread that no limit holds and whose run does
// not start all the same.
func (ds *dataset) endPause(ctx context.Context, threadID string) error {
	return ds.patchSettled(ctx, threadID, func(row *erow) (map[string]any, bool) {
		return map[string]any{propThreadPaused: nil}, row.Props[propThreadPaused] != nil
	})
}

// patchSettled patches a thread with what change answers for its row, unless a
// run holds the thread or its person stopped it.
func (ds *dataset) patchSettled(ctx context.Context, threadID string, change func(*erow) (map[string]any, bool)) error {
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
		if status := propString(row, "status"); status == threadRunning || status == threadStopped && !stoppedByShutdown(row) {
			return nil
		}
		props, changed := change(row)
		if !changed {
			return nil
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: props})
		return err
	})
	if err != nil {
		return fmt.Errorf("write whether thread %s is paused: %w", threadID, err)
	}
	return nil
}

// stampNextRun has the write that names a thread's next status drop what the
// thread said of the run it waited for: the limit that held it, and since when
// it had reports to read. A settle says the latter anew (txn.unread).
func (t *txn) stampNextRun(sp *applySpec, row *erow, accepted []string, deleted map[string]bool) []string {
	if sp.ty.Identity != typeThread || t.movingRecords {
		return accepted
	}
	if _, named := sp.props["status"]; !named {
		return accepted
	}
	drop := func(name string) {
		if row.Props[name] != nil {
			delete(row.Props, name)
			accepted, deleted[name] = append(accepted, name), true
		}
	}
	drop(propThreadPaused)
	if t.unread.IsZero() || sp.ty.Props[propThreadUnread] == nil {
		drop(propThreadUnread)
		return accepted
	}
	row.Props[propThreadUnread] = t.unread.UTC().Format(time.RFC3339Nano)
	return append(accepted, propThreadUnread)
}

// dueRun is the run the sweep starts on a settled thread, and false where none
// is due. On a paused thread it is the one the limit held back, once the limit
// lets it: the turn of the messages nothing answered, as a settle starts it
// first (agentloop.go run), else the run of what the thread was told.
func (ds *dataset) dueRun(ctx context.Context, row *erow) (due deferredResume, ok bool, err error) {
	none := deferredResume{}
	if row.Props[propThreadPaused] == nil {
		first, err := ds.dueResolution(ctx, row)
		return deferredResume{thread: row.ID, resolution: first}, first != "", err
	}
	ag, err := ds.registry().ResolveAgent(referenceID(row.Props["agent"]))
	if err != nil {
		return none, false, ds.endPause(ctx, row.ID)
	}
	hold, err := ds.spendHold(ctx, ag, row.ID)
	if err != nil {
		return none, false, err
	}
	if hold.text != "" {
		return none, false, ds.pauseThread(ctx, row.ID, hold, time.Time{})
	}
	// Messages start a turn of a thread that settled so (claimThread).
	if status := propString(row, "status"); status == threadOK || status == threadOverBudget {
		rows, err := ds.threadRows(ctx, row.ID)
		if err != nil {
			return none, false, err
		}
		if waiting := unansweredRows(rows); len(waiting) > 0 {
			return deferredResume{thread: row.ID, resolution: waiting[0].id, sent: true}, true, nil
		}
	}
	first, err := ds.dueResolution(ctx, row)
	if err == nil && first == "" {
		err = ds.endPause(ctx, row.ID)
	}
	return deferredResume{thread: row.ID, resolution: first}, first != "", err
}
