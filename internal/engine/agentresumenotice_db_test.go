package engine

// A thread the hourly resume budget holds back says so in the chat, once per
// wait, in words the owner reads; the notice starts no run, counts against no
// budget and never reaches the model (agentresumenotice.go).

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// resumeNoticesOf are the thread's notices that its resume waits.
func resumeNoticesOf(t *testing.T, ds *dataset, thread string) []string {
	t.Helper()
	var out []string
	for _, m := range threadMessages(t, ds, thread) {
		if isResumeNotice(m) {
			out = append(out, m["content"].(string))
		}
	}
	return out
}

func TestResumeBudgetWaitSaysSoInTheChatOnce(t *testing.T) {
	ds, fake := provisionJobAgents(t)
	ctx := context.Background()
	fake.script("jlead", fakeTurn{content: "all done"})
	lead, err := ds.CallAgent(ctx, jobsPackage+"/lead", "hello")
	if err != nil {
		t.Fatal(err)
	}
	// The hour's budget, spent, and two rows past it: the third oldest row is
	// the one that has to age out.
	spend := func(rows int) {
		for range rows {
			if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
				return tx.putThreadSystemRow(lead.Thread, map[string]any{"event": "recordResolved"}, nil, map[string]any{})
			}); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	spend(2)
	before := nowUTC()
	spend(1)
	after := nowUTC()
	spend(resumeBudgetPerHour)
	frees, err := ds.resumeFreesAt(ctx, lead.Thread, nowUTC().Add(-time.Hour), resumeBudgetPerHour+3)
	if err != nil || frees.Before(before.Add(time.Hour)) || frees.After(after.Add(time.Hour)) {
		t.Fatalf("frees at %v (%v), want an hour after the third row, between %v and %v", frees, err, before, after)
	}
	since := nowUTC().Add(-time.Hour)
	spent, err := ds.systemRowsSince(ctx, lead.Thread, since)
	if err != nil {
		t.Fatal(err)
	}

	// Every sweep and retry is refused, and the chat says so once.
	for range 3 {
		if ds.admitResume(ctx, lead.Thread, "") {
			t.Fatal("a thread over its budget was admitted")
		}
	}
	notices := resumeNoticesOf(t, ds, lead.Thread)
	if len(notices) != 1 {
		t.Fatalf("%d notices, want exactly 1: %q", len(notices), notices)
	}
	for _, want := range []string{"This chat is waiting", "within the last hour", "at about"} {
		if !strings.Contains(notices[0], want) {
			t.Errorf("notice %q lacks %q", notices[0], want)
		}
	}
	if strings.HasPrefix(notices[0], "{") {
		t.Errorf("notice %q is an envelope, not plain words", notices[0])
	}

	// It counts against no budget, and starts no run.
	if n, err := ds.systemRowsSince(ctx, lead.Thread, since); err != nil || n != spent {
		t.Fatalf("system rows %d (%v), want %d: the notice counted", n, err, spent)
	}
	rows, err := ds.threadRows(ctx, lead.Thread)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if isResumeNotice(r.props) {
			t.Fatal("the notice is among the rows the agent replays")
		}
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(fake.requestsOf("jlead")); n != 1 {
		t.Fatalf("lead: %d model calls, want 1: the notice started a run", n)
	}
}

func TestResumeBudgetWaitOfASubAgentSaysSoInItsConversation(t *testing.T) {
	ds, fake := provisionJobAgents(t)
	ctx := context.Background()
	fake.script("jlead",
		fakeTurn{calls: []fakeCall{{name: "digger", args: `{"input":"dig"}`}}},
		fakeTurn{content: "started"},
		fakeTurn{content: "done"},
	)
	held, release := heldTurn(t)
	defer release()
	fake.script("jdig", fakeTurn{content: "found", release: held})
	lead, err := ds.CallAgent(ctx, jobsPackage+"/lead", "hello")
	if err != nil {
		t.Fatal(err)
	}
	// The job runs in the background, so its thread may not stand yet.
	var child string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		err := ds.db.QueryRowContext(ctx, `SELECT id FROM records WHERE kind = $1 AND props->>'mode' = $2`,
			typeThread, agentModeSubagent).Scan(&child)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the sub-agent's thread: %v", err)
		}
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: child})
	if err != nil {
		t.Fatal(err)
	}
	for range resumeBudgetPerHour + 1 {
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
			return tx.putThreadSystemRow(child, map[string]any{"event": "recordResolved"}, nil, map[string]any{})
		}); err != nil {
			t.Fatal(err)
		}
	}
	ds.noteResumeWait(ctx, row, nowUTC().Add(-time.Hour), resumeBudgetPerHour+1)
	notices := resumeNoticesOf(t, ds, lead.Thread)
	if len(notices) != 1 || !strings.Contains(notices[0], "a sub-agent working for it") {
		t.Fatalf("conversation notices %q, want one naming the sub-agent", notices)
	}
}
