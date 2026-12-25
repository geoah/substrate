package engine

// An approved call is claimed (approved -> running) before it runs. These tests
// hold what the claim does when its write does not land: a failure of the
// server's kind is logged and tried again a bounded number of times, a claim
// another settle won is silent, and a call is never run on a claim that is not
// known to be ours.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// claimFixture is a dataset holding one approved send of "hello" that nothing
// has settled yet, with the log it writes kept.
type claimFixture struct {
	ds   *dataset
	logs *syncBuffer
	id   string
}

func approvedSend(t *testing.T) *claimFixture {
	t.Helper()
	logs := &syncBuffer{}
	ds := openInternalDataset(t, WithLogger(slog.New(slog.NewTextHandler(logs, nil))))
	fake := provisionAgents(t, ds)
	installApprovalAgents(t, ds, fake)
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"hello"}`}}},
		fakeTurn{content: "It is waiting for your approval."},
		fakeTurn{content: "Sent."},
	)
	res, err := ds.CallAgent(context.Background(), apprPackage+"/mailer", "send hello")
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("approvals = %d, want 1", len(held))
	}
	// Approved the way a decision leaves it, without the settle that follows
	// the decision's commit: the test is the one settle.
	if _, err := ds.db.ExecContext(context.Background(), `UPDATE records SET states = jsonb_set(states, '{state}', to_jsonb($3::text)) WHERE kind = $1 AND id = $2`,
		vocabulary.KindLLMApproval, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	return &claimFixture{ds: ds, logs: logs, id: held[0].ID}
}

func (f *claimFixture) ref() eref { return eref{Kind: vocabulary.KindLLMApproval, ID: f.id} }

// commitsBefore counts the commits at stage that fn makes.
func commitsBefore(ds *dataset, stage string, fn func()) int64 {
	var n atomic.Int64
	ds.svc.testCommitFault = func(at string) error {
		if at == stage {
			n.Add(1)
		}
		return nil
	}
	defer func() { ds.svc.testCommitFault = nil }()
	fn()
	return n.Load()
}

// failClaim fails, with err at stage, the n commits that follow the first skip
// ones, and counts the commits after the skipped. A settle reads the approval
// in transactions of its own before it claims, and those commit through the
// same seam: skip is how many of them come first. The returned stop takes the
// seam out again, so the test can read what the settle left.
func failClaim(ds *dataset, stage string, skip, n int64, err error) (tries *atomic.Int64, stop func()) {
	var seen, counted atomic.Int64
	ds.svc.testCommitFault = func(at string) error {
		if at != stage {
			return nil
		}
		k := seen.Add(1) - skip
		if k <= 0 {
			return nil
		}
		counted.Store(k)
		if k <= n {
			return err
		}
		return nil
	}
	return &counted, func() { ds.svc.testCommitFault = nil }
}

// readsBeforeClaim is how many commits at stage runApproval makes before the
// claim: the reads of the approval and of who holds it.
func readsBeforeClaim(t *testing.T, f *claimFixture, stage string) int64 {
	t.Helper()
	ctx := context.Background()
	return commitsBefore(f.ds, stage, func() {
		if _, err := f.ds.loadApproval(ctx, f.ref()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.ds.heldBy(ctx, vocabulary.KindLLMApproval, f.id); err != nil {
			t.Fatal(err)
		}
	})
}

var errClaimBusy = fmt.Errorf("%w: the pool is busy", substrate.ErrUnavailable)

func TestApprovalClaimIsTriedAgainAfterATransientFailure(t *testing.T) {
	f := approvedSend(t)
	_, stop := failClaim(f.ds, commitBeforeCommit, readsBeforeClaim(t, f, commitBeforeCommit), 2, errClaimBusy)

	f.ds.runApproval(context.Background(), f.id)
	stop()

	row := approvalRow(t, f.ds, f.id)
	if row.States[propApprovalState] != approvalDone || propString(row, "reportedAt") == "" {
		t.Fatalf("approval after a claim that failed twice: %v %v, want it done and reported", row.States, row.Props)
	}
	if !sentLive(t, f.ds, "hello") {
		t.Fatal("the approved call did not run after its claim was tried again")
	}
}

func TestApprovalClaimThatKeepsFailingIsLoggedAndGivenUp(t *testing.T) {
	f := approvedSend(t)
	tries, stop := failClaim(f.ds, commitBeforeCommit, readsBeforeClaim(t, f, commitBeforeCommit), 1000, errClaimBusy)

	f.ds.runApproval(context.Background(), f.id)
	stop()

	if got := tries.Load(); got != approvalClaimAttempts {
		t.Fatalf("the claim was written %d times, want %d", got, approvalClaimAttempts)
	}
	if sentLive(t, f.ds, "hello") {
		t.Fatal("the call ran without a claim")
	}
	if state := approvalRow(t, f.ds, f.id).States[propApprovalState]; state != approvalApproved {
		t.Fatalf("approval state = %q, want approved: the next open ends it", state)
	}
	if logs := f.logs.String(); !strings.Contains(logs, "an approval's claim failed") || !strings.Contains(logs, f.id) {
		t.Fatalf("the failed claim was not logged:\n%s", logs)
	}
}

// A claim another settle won is the normal end of a second settle: nothing to
// log and nothing to try again.
func TestApprovalClaimLostToAnotherSettleIsSilent(t *testing.T) {
	f := approvedSend(t)
	row := approvalRow(t, f.ds, f.id)
	actor := substrate.Actor(agentActorOf(f.ds, propRefID(row.Props["agent"])))
	tries, stop := failClaim(f.ds, commitBeforeCommit, 0, 1000, errClaimBusy)
	defer stop()
	logged := f.logs.String()

	ctx := context.Background()
	if f.ds.claimApproval(ctx, ctx, actor, f.ref(), row.Version-1) {
		t.Fatal("a claim under a stale version was won")
	}

	if got := tries.Load(); got != 0 {
		t.Fatalf("a lost claim was written again: %d commits", got)
	}
	if after := f.logs.String(); after != logged {
		t.Fatalf("a lost claim logged:\n%s", strings.TrimPrefix(after, logged))
	}
}

// A claim whose commit answered failure after it landed must not run the call
// a second time: the try that follows meets the version it moved and stands
// down, and the call is not run on a claim that may be another's.
func TestApprovalClaimThatMayHaveLandedNeverRunsTheCall(t *testing.T) {
	f := approvedSend(t)
	tries, stop := failClaim(f.ds, commitInDoubt, readsBeforeClaim(t, f, commitInDoubt), 1, fmt.Errorf("the answer was lost"))

	f.ds.runApproval(context.Background(), f.id)
	stop()

	if got := tries.Load(); got != 1 {
		t.Fatalf("the claim committed %d times, want once", got)
	}
	if sentLive(t, f.ds, "hello") {
		t.Fatal("the call ran on a claim whose commit was in doubt")
	}
	if state := approvalRow(t, f.ds, f.id).States[propApprovalState]; state != approvalRunning {
		t.Fatalf("approval state = %q, want running: the claim landed", state)
	}
	if logs := f.logs.String(); !strings.Contains(logs, "may have landed") {
		t.Fatalf("a claim that may have landed was not logged:\n%s", logs)
	}
}

func TestApprovalClaimStopsTryingWhenItsContextEnds(t *testing.T) {
	f := approvedSend(t)
	row := approvalRow(t, f.ds, f.id)
	actor := substrate.Actor(agentActorOf(f.ds, propRefID(row.Props["agent"])))
	tries, stop := failClaim(f.ds, commitBeforeCommit, 0, 1000, errClaimBusy)
	defer stop()

	bg, cancel := context.WithCancel(context.Background())
	cancel()
	if f.ds.claimApproval(bg, context.Background(), actor, f.ref(), row.Version) {
		t.Fatal("a claim that failed was won")
	}

	if got := tries.Load(); got != 1 {
		t.Fatalf("the claim was written %d times after its context ended, want once", got)
	}
	if logs := f.logs.String(); !strings.Contains(logs, "given up") {
		t.Fatalf("a claim given up was not logged:\n%s", logs)
	}
}
