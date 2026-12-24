package engine

// A sub-agent whose calls wait for the owner goes on by itself in the call that
// started it, and its conversation hears once (decision record 0372,
// agentsubagentwait.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

// waitingCrew is a conversation of the approvals package's agents.
type waitingCrew struct {
	ds     *dataset
	fake   *fakeLLM
	thread string
}

// asks is a mailer's run that asks for each text and ends.
func (c *waitingCrew) asks(texts ...string) {
	calls := make([]fakeCall, len(texts))
	for i, text := range texts {
		calls[i] = fakeCall{name: "send", args: `{"text":"` + text + `"}`}
	}
	c.fake.script("amail", fakeTurn{calls: calls}, fakeTurn{content: "It waits."})
}

// starts has agent call the mailer once, and waits until the mailer asked.
func (c *waitingCrew) starts(t *testing.T, agent, model string, texts ...string) {
	t.Helper()
	c.asks(texts...)
	c.fake.script(model, fakeTurn{calls: []fakeCall{{name: "mailer", args: `{"input":"send it"}`}}}, fakeTurn{content: "It works on it."})
	res, err := c.ds.CallAgent(context.Background(), apprPackage+"/"+agent, "go")
	if err != nil || res.Status != threadOK {
		t.Fatalf("the first run: %+v %v", res, err)
	}
	c.thread = res.Thread
	c.waitsFor(t, "call_0", len(texts))
}

// waitsFor waits until the job waits for the owner's decision on n calls.
func (c *waitingCrew) waitsFor(t *testing.T, callID string, n int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("%s to wait for %d decisions", callID, n), func() bool {
		j := c.ds.jobs.get(c.thread, callID)
		if j == nil {
			return false
		}
		asked, _ := c.ds.jobs.waitsForOwner(j)
		return asked == n
	})
}

// decides decides the open call with that text.
func (c *waitingCrew) decides(t *testing.T, text, state string) {
	t.Helper()
	if err := decideApproval(t, c.ds, substrate.ActorPerson, c.card(t, text), state); err != nil {
		t.Fatalf("decide %s: %v", text, err)
	}
}

// declines says no to the call that sends text, with the owner's words.
func (c *waitingCrew) declines(t *testing.T, text, words string) {
	t.Helper()
	if _, err := c.ds.Patch(context.Background(), substrate.ActorPerson, vocabulary.KindLLMApproval, c.card(t, text), substrate.PatchInput{Properties: declined(words)}); err != nil {
		t.Fatalf("decline %s: %v", text, err)
	}
}

func (c *waitingCrew) card(t *testing.T, text string) string {
	t.Helper()
	for _, a := range approvalsOf(t, c.ds, c.thread) {
		if args, _ := a.Props["arguments"].(map[string]any); args["text"] == text {
			return a.ID
		}
	}
	t.Fatalf("no call to send %q waits", text)
	return ""
}

// child is the sub-agent's thread that a call of the conversation runs.
func (c *waitingCrew) child(t *testing.T, callID string) string {
	t.Helper()
	w, _ := jobToolRow(t, c.ds, c.thread, callID)["subagentWrites"].(map[string]any)
	id := referenceID(w["thread"])
	if id == "" {
		t.Fatalf("the tool row of %s names no thread", callID)
	}
	return id
}

func (c *waitingCrew) replied(t *testing.T, thread, reply string) {
	t.Helper()
	waitFor(t, "the reply "+reply, func() bool {
		_, props := threadStatusOf(t, c.ds, thread)
		return props[propThreadLastReply] == reply && props["status"] == threadOK
	})
}

// idle fails when anything of the repository still says it works.
func (c *waitingCrew) idle(t *testing.T) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	var working int
	if err := c.ds.db.QueryRowContext(context.Background(), `SELECT count(*) FROM records WHERE deleted_at IS NULL
		AND (kind = $1 AND props->'job'->>'state' = 'working' OR kind = $2 AND props->>'status' = 'running')`,
		typeMessage, typeThread).Scan(&working); err != nil || working != 0 {
		t.Fatalf("%d calls or threads still work (%v)", working, err)
	}
	c.ds.jobs.mu.Lock()
	defer c.ds.jobs.mu.Unlock()
	if len(c.ds.jobs.followed) != 0 || len(c.ds.jobs.accepted) != 0 {
		t.Fatalf("calls that ended are still followed: %v, accepted: %v", c.ds.jobs.followed, c.ds.jobs.accepted)
	}
}

func outputOf(t *testing.T, content any) map[string]any {
	t.Helper()
	text, _ := content.(string)
	out := map[string]any{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("output %q: %v", text, err)
	}
	return out
}

func newWaitingCrew(t *testing.T) *waitingCrew {
	t.Helper()
	ds, fake := provisionApprovalAgents(t)
	return &waitingCrew{ds: ds, fake: fake}
}

// Two helpers started in one turn both ask and both get their yes. Both go on
// at the same time, each reads its own outcome alone, and their conversation
// gets both results and nothing else.
func TestTwoHelpersGoOnAfterTheirApprovals(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	both, let := make(chan struct{}), make(chan struct{})
	first := fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"one"}`}}, arrived: make(chan struct{}), release: let}
	second := fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"two"}`}}, arrived: make(chan struct{}), release: let}
	c.fake.script("amail", first, second, fakeTurn{content: "It waits."}, fakeTurn{content: "It waits."})
	c.fake.script("achief",
		fakeTurn{calls: []fakeCall{{name: "mailer", args: `{"input":"send one"}`}, {name: "mailer", args: `{"input":"send two"}`}}},
		fakeTurn{content: "Both work on it."},
		fakeTurn{content: "Noted."}, fakeTurn{content: "Noted."},
	)
	res, err := c.ds.CallAgent(context.Background(), apprPackage+"/chief", "send one and two")
	if err != nil || res.Reply != "Both work on it." {
		t.Fatalf("the first run %+v %v", res, err)
	}
	c.thread = res.Thread
	<-first.arrived
	<-second.arrived
	close(let)
	c.waitsFor(t, "call_0", 1)
	c.waitsFor(t, "call_1", 1)
	if n := len(c.fake.requestsOf("achief")); n != 2 {
		t.Fatalf("the conversation ran %d turns while its helpers wait, want 2", n)
	}

	third := fakeTurn{content: "Sent.", arrived: make(chan struct{}), release: both}
	fourth := fakeTurn{content: "Sent.", arrived: make(chan struct{}), release: both}
	c.fake.script("amail", third, fourth)
	c.decides(t, "one", approvalApproved)
	c.decides(t, "two", approvalApproved)
	<-third.arrived
	<-fourth.arrived
	close(both)
	c.replied(t, c.thread, "Noted.")
	waitFor(t, "both results", func() bool { return len(toolCompletedRows(t, c.ds, c.thread)) == 2 })
	c.replied(t, c.thread, "Noted.")
	waitFor(t, "the conversation to have read both", func() bool {
		reqs := c.fake.requestsOf("achief")
		last := reqs[len(reqs)-1]
		_, live := c.ds.runningThreads.Load(c.thread)
		return !live && requestCarries(last, c.child(t, "call_0")) && requestCarries(last, c.child(t, "call_1"))
	})
	if n := len(c.fake.requestsOf("achief")); n != 3 && n != 4 {
		t.Fatalf("the conversation ran %d turns, want both results read in one or two", n)
	}
	for _, id := range []string{"call_0", "call_1"} {
		child := c.child(t, id)
		row := jobToolRow(t, c.ds, c.thread, id)
		if jobStateOf(row) != jobCompleted {
			t.Fatalf("job %v", row["job"])
		}
		if w, _ := row["subagentWrites"].(map[string]any); fmt.Sprint(w["records"]) != "2" || !slices.Contains(anyStrings(w["kinds"]), apprSent) {
			t.Fatalf("%s wrote %v, want its approval and what the approved call sent", id, w)
		}
		if envs := decidedRows(t, c.ds, child); len(envs) != 1 || envs[0]["ok"] != true || envs[0]["requestedIn"] != child {
			t.Fatalf("%s was told %v, want its own outcome", id, envs)
		}
		if n := len(threadsOfAgent(t, c.ds, apprPackage+"/mailer")); n != 2 {
			t.Fatalf("%d mailer threads, want 2", n)
		}
	}
	for _, env := range toolCompletedRows(t, c.ds, c.thread) {
		if out := outputOf(t, env["output"]); env["ok"] != true || out["reply"] != "Sent." || out["status"] != threadOK || out["thread"] == nil || out["writes"] == nil {
			t.Fatalf("result %v", env)
		}
	}
	if envs := decidedRows(t, c.ds, c.thread); len(envs) != 0 {
		t.Fatalf("the conversation was told of the decisions too: %v", envs)
	}
	if !sentLive(t, c.ds, "one") || !sentLive(t, c.ds, "two") {
		t.Fatal("an approved call did not run")
	}
	// Six turns of the mailer at 0.015 each.
	_, props := threadStatusOf(t, c.ds, c.thread)
	if cost, _ := anyFloat(props["costUSD"]); cost < 0.0899 || cost > 0.0901 {
		t.Fatalf("the conversation cost %v, want its helpers' six turns once", cost)
	}
	c.idle(t)
}

// A foreground call whose sub-agent waits says so in a field and in words, its
// tool row works on, and a decline goes to the sub-agent like an approval.
func TestAWaitingCallSaysWhatItWaitsForAndADeclineGoesIn(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.starts(t, "boss", "aboss", "one", "two")
	row := jobToolRow(t, c.ds, c.thread, "call_0")
	out := outputOf(t, row["content"])
	if out["status"] != statusWaiting || fmt.Sprint(out["waitingForOwner"]) != "2" || out["reply"] != nil || out["thread"] == nil {
		t.Fatalf("the waiting call answered %v", out)
	}
	note, _ := out["note"].(string)
	for _, want := range []string{"mailer has not finished", "the owner's decision on 2 calls", "goes on by itself", "Do not call it again and do not do its part yourself"} {
		if !strings.Contains(note, want) {
			t.Errorf("the note lacks %q: %s", want, note)
		}
	}
	if jobStateOf(row) != jobWorking {
		t.Fatalf("job %v, want working", row["job"])
	}
	child := c.child(t, "call_0")
	for _, m := range threadMessages(t, c.ds, child) {
		if m["role"] == "tool" {
			note, _ := outputOf(t, m["content"])["note"].(string)
			if strings.Contains(note, "tell them") || !strings.Contains(note, "you go on from there") {
				t.Fatalf("a sub-agent was told %q", note)
			}
		}
	}

	// One of two cards decided: it waits on.
	c.declines(t, "one", "Not this week.")
	c.waitsFor(t, "call_0", 1)
	time.Sleep(300 * time.Millisecond)
	if n := len(c.fake.requestsOf("amail")); n != 2 {
		t.Fatalf("the sub-agent ran %d turns with a card open, want 2", n)
	}
	c.fake.script("amail", fakeTurn{content: "Only two is sent."})
	c.fake.script("aboss", fakeTurn{content: "One was declined."})
	c.decides(t, "two", approvalApproved)
	c.replied(t, c.thread, "One was declined.")
	reqs := c.fake.requestsOf("amail")
	if last := reqs[len(reqs)-1]; len(reqs) != 3 || !requestCarries(last, `"decision":"denied"`) || !requestCarries(last, `"decision":"approved"`) {
		t.Fatalf("the sub-agent went on in %d turns without both decisions", len(reqs)-2)
	}
	if last := reqs[len(reqs)-1]; !requestCarries(last, `"ownerSaid":"Not this week."`) || !requestCarries(last, ownerSaidNote) {
		t.Fatal("the sub-agent does not read what the owner said with the no")
	}
	if n := len(decidedRows(t, c.ds, c.thread)); n != 0 {
		t.Fatalf("the conversation was told of %d decisions of its sub-agent's calls", n)
	}
	if sentLive(t, c.ds, "one") {
		t.Fatal("a declined call ran")
	}
	c.idle(t)
}

// The server is told to stop while the approved call runs. Its outcome goes to
// the helper all the same, which goes on in the next process.
func TestAShutdownDuringTheApprovedCallOfAHelper(t *testing.T) {
	t.Parallel()
	ds, fake, restart := restartableAgentDataset(t)
	installApprovalAgents(t, ds, fake)
	// A function's digest is of its definition as its row holds it.
	c := &waitingCrew{ds: restart(), fake: fake}
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	fake.script("amail", fakeTurn{content: "The helper went on."}, fakeTurn{content: "The helper went on."})
	fake.script("achief", fakeTurn{content: "It is done."}, fakeTurn{content: "It is done."})
	c.decides(t, "one", approvalApproved)
	waitFor(t, "the approved call to start", func() bool {
		return approvalRow(t, c.ds, c.card(t, "one")).States[propApprovalState] != approvalApproved
	})
	c.ds = restart()
	c.replied(t, c.thread, "It is done.")
	if in, out := decidedRows(t, c.ds, child), decidedRows(t, c.ds, c.thread); len(in) != 1 || len(out) != 0 {
		t.Fatalf("the helper was told %v and its conversation %v, want the outcome in the helper's thread alone", in, out)
	}
	done := toolCompletedRows(t, c.ds, c.thread)
	if len(done) != 1 {
		t.Fatalf("the conversation was told %v", done)
	}
	c.idle(t)
}

// A person writes into a helper's thread while its call waits: the call goes on
// waiting, and its conversation gets the answer of the run that was the last,
// also where that run was the person's.
func TestAPersonWritesToAHelperThatWaits(t *testing.T) {
	t.Parallel()
	for name, readByThem := range map[string]bool{"and the helper goes on after it": false, "and that run reads the outcome": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newWaitingCrew(t)
			c.starts(t, "chief", "achief", "one")
			child := c.child(t, "call_0")
			held, release := heldTurn(t)
			turn := fakeTurn{content: "Shorter, and it waits.", arrived: make(chan struct{}), release: held}
			if readByThem {
				// After its next call, the run reads what was reported meanwhile.
				turn = fakeTurn{calls: []fakeCall{{name: "relay", args: `{"text":"x"}`}}, arrived: make(chan struct{}), release: held}
			}
			c.fake.script("amail", turn, fakeTurn{content: "Sent, and shorter."})
			c.fake.script("achief", fakeTurn{content: "It is sent."})
			done := make(chan error, 1)
			go func() {
				_, err := c.ds.ChatAgent(context.Background(), substrate.ActorPerson, apprPackage+"/mailer", substrate.ChatInput{Thread: child, Message: "Make it shorter."}, nil)
				done <- err
			}()
			<-turn.arrived
			if readByThem {
				c.decides(t, "one", approvalApproved)
				waitFor(t, "the outcome", func() bool { return len(decidedRows(t, c.ds, child)) == 1 })
			}
			c.ds.jobs.tell(child) // what the look every two minutes does
			time.Sleep(300 * time.Millisecond)
			if !c.ds.jobs.follows(child) || len(toolCompletedRows(t, c.ds, c.thread)) != 0 {
				t.Fatal("the call ended while a run of its helper went on")
			}
			release()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if !readByThem {
				c.waitsFor(t, "call_0", 1)
				c.decides(t, "one", approvalApproved)
			}
			c.replied(t, c.thread, "It is sent.")
			envs := toolCompletedRows(t, c.ds, c.thread)
			if len(envs) != 1 || outputOf(t, envs[0]["output"])["reply"] != "Sent, and shorter." {
				t.Fatalf("the conversation was told %v", envs)
			}
			c.idle(t)
		})
	}
}

// A helper that spent its hour's runs waits, and its call with it.
func TestAWaitingHelperKeepsToItsHourlyRuns(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	tried := make(chan struct{})
	c.ds.beforeGoingOn = func(ctx context.Context) {
		// After the decision, which starts the count anew.
		for range resumeBudgetPerHour + 1 {
			if err := c.ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
				return tx.putThreadSystemRow(child, map[string]any{"event": "recordResolved"}, nil, map[string]any{})
			}); err != nil {
				t.Error(err)
			}
		}
		close(tried)
	}
	c.decides(t, "one", approvalApproved)
	<-tried
	time.Sleep(500 * time.Millisecond)
	if n := len(c.fake.requestsOf("amail")); n != 2 || !c.ds.jobs.follows(child) || len(toolCompletedRows(t, c.ds, c.thread)) != 0 {
		t.Fatalf("the helper ran %d turns, want 2 and a call that waits", n)
	}
}

// A run of the helper's thread that died without settling ends the call, with no
// sweep and no restart.
func TestALostRunEndsAWaitingHelpersCall(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	c.fake.script("achief", fakeTurn{content: "It was cut off."})
	if err := c.ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: typeThread, ID: child}, substrate.PatchInput{Properties: map[string]any{
			"status": threadRunning, "leaseUntil": nowUTC().Add(-time.Minute).Format(time.RFC3339Nano),
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.ds.jobs.tell(child) // what the look every two minutes does
	c.replied(t, c.thread, "It was cut off.")
	envs := toolCompletedRows(t, c.ds, c.thread)
	if len(envs) != 1 || envs[0]["ok"] != false || outputOf(t, envs[0]["output"])["cause"] != substrate.CauseInterrupted {
		t.Fatalf("the conversation was told %v", envs)
	}
	c.idle(t)
}

// A job that cannot read whom it is held to follows nothing: the decision goes
// to the conversation, which goes on.
func TestAHelperWhoseJobDidNotStartIsNotFollowed(t *testing.T) {
	t.Parallel()
	var fails atomic.Bool
	ds, fake, _ := restartableAgentDataset(t, WithTestRulesFault(func(what string) error {
		if what == "holders" && fails.CompareAndSwap(true, false) {
			return errRulesFault
		}
		return nil
	}))
	installApprovalAgents(t, ds, fake)
	settled := make(chan struct{})
	ds.beforeJob = func() {
		<-settled
		fails.Store(true)
	}
	c := &waitingCrew{ds: ds, fake: fake}
	c.asks("one")
	fake.script("aboss", fakeTurn{calls: []fakeCall{{name: "mailer", args: `{"input":"send it"}`}}}, fakeTurn{content: "It works on it."})
	res, err := ds.CallAgent(context.Background(), apprPackage+"/boss", "go")
	close(settled)
	if err != nil {
		t.Fatal(err)
	}
	c.thread = res.Thread
	waitFor(t, "the job to end", func() bool { return ds.jobs.get(c.thread, "call_0") == nil })
	if fails.Load() || ds.jobs.follows(c.child(t, "call_0")) {
		t.Fatal("the helper's thread is followed, and no job does")
	}
	fake.script("aboss", fakeTurn{content: "It is sent."})
	c.decides(t, "one", approvalApproved)
	c.replied(t, c.thread, "It is sent.")
	if envs := decidedRows(t, ds, c.thread); len(envs) != 1 || envs[0]["ok"] != true {
		t.Fatalf("the conversation was told %v", envs)
	}
}

// A panic of a run that goes on ends its call, and nothing is left working.
func TestAHelpersRunThatPanicsEndsItsCall(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.ds.beforeGoingOn = func(context.Context) { panic("a fault") }
	c.starts(t, "chief", "achief", "one")
	c.fake.script("achief", fakeTurn{content: "It failed."})
	c.decides(t, "one", approvalApproved)
	c.replied(t, c.thread, "It failed.")
	if envs := toolCompletedRows(t, c.ds, c.thread); len(envs) != 1 || envs[0]["ok"] != false {
		t.Fatalf("the conversation was told %v", envs)
	}
	c.idle(t)
}

// An operator's process that opens the repository runs no helper and ends no
// call: the server's next start takes it up.
func TestAnOperatorsProcessLeavesAWaitingHelper(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := MigratedDSN(t)
	root, created := t.TempDir(), false
	open := func(extra ...Option) (substrate.Service, *dataset) {
		t.Helper()
		svc, err := OpenForTest(t, ctx, dsn, append([]Option{WithDataRoot(root), WithKindsFS(SeedKinds), WithCredentialKey(TestCredentialKey)}, extra...)...)
		if err != nil {
			t.Fatal(err)
		}
		if !created {
			if _, err := svc.CreateRepository(ctx, testdb.Repository(t)); err != nil {
				t.Fatal(err)
			}
			created = true
		}
		d, err := svc.Dataset(ctx, testdb.Repository(t))
		if err != nil {
			t.Fatal(err)
		}
		return svc, d.(*dataset)
	}
	svc, ds := open()
	importVocabulary(t, ds, "tasks")
	fake := provisionAgents(t, ds)
	installApprovalAgents(t, ds, fake)
	_ = svc.Close()
	svc, ds = open()
	reached := make(chan struct{})
	ds.beforeGoingOn = func(ctx context.Context) { close(reached); <-ctx.Done() }
	c := &waitingCrew{ds: ds, fake: fake}
	c.starts(t, "chief", "achief", "one")
	c.decides(t, "one", approvalApproved)
	<-reached
	_ = svc.Close()

	fake.script("amail", fakeTurn{content: "Sent."})
	fake.script("achief", fakeTurn{content: "It is sent."})
	turns := len(fake.requestsOf("amail"))
	svc, c.ds = open(WithTestOperator())
	time.Sleep(500 * time.Millisecond)
	if n := len(fake.requestsOf("amail")); n != turns || jobStateOf(jobToolRow(t, c.ds, c.thread, "call_0")) != jobWorking {
		t.Fatalf("the operator's process ran %d turns of the helper, want none and a call that waits", n-turns)
	}
	_ = svc.Close()
	svc, c.ds = open()
	defer func() { _ = svc.Close() }()
	c.replied(t, c.thread, "It is sent.")
	if envs := toolCompletedRows(t, c.ds, c.thread); len(envs) != 1 || envs[0]["ok"] != true {
		t.Fatalf("the conversation was told %v", envs)
	}
}

// A helper's yes survives a restart, whether it came before or after it: the
// next process goes on by itself, with no sweep, and the conversation hears
// once.
func TestAWaitingHelperSurvivesARestart(t *testing.T) {
	t.Parallel()
	for name, decideFirst := range map[string]bool{"between the yes and the next run": true, "while it waits": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, restart := restartableAgentDataset(t)
			installApprovalAgents(t, ds, fake)
			// A function's digest is of its definition as its row holds it.
			ds = restart()
			reached := make(chan struct{})
			ds.beforeGoingOn = func(ctx context.Context) {
				close(reached)
				<-ctx.Done()
			}
			c := &waitingCrew{ds: ds, fake: fake}
			c.starts(t, "chief", "achief", "one")
			child := c.child(t, "call_0")
			if decideFirst {
				c.decides(t, "one", approvalApproved)
				<-reached
				// The sweep leaves it to its call.
				if _, err := ds.SweepResolutions(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if n := len(fake.requestsOf("amail")); n != 2 {
				t.Fatalf("%d turns of the helper before the restart, want 2", n)
			}
			fake.script("amail", fakeTurn{content: "Sent."})
			fake.script("achief", fakeTurn{content: "It is sent."})
			c.ds = restart()
			if !decideFirst {
				c.waitsFor(t, "call_0", 1)
				c.decides(t, "one", approvalApproved)
			}
			c.replied(t, c.thread, "It is sent.")
			if envs := decidedRows(t, c.ds, child); len(envs) != 1 || envs[0]["ok"] != true || !sentLive(t, c.ds, "one") {
				t.Fatalf("the helper was told %v, want that its call ran", envs)
			}
			row := jobToolRow(t, c.ds, c.thread, "call_0")
			done := toolCompletedRows(t, c.ds, c.thread)
			if jobStateOf(row) != jobCompleted || len(done) != 1 || done[0]["ok"] != true {
				t.Fatalf("job %v, toolCompleted %v", row["job"], done)
			}
			if out := outputOf(t, done[0]["output"]); out["reply"] != "Sent." || out["thread"] != child {
				t.Fatalf("result %v", out)
			}
			if w, _ := row["subagentWrites"].(map[string]any); fmt.Sprint(w["records"]) != "2" {
				t.Fatalf("writes %v, want its approval and what was sent before the restart", w)
			}
			// Three turns of the helper: the two before the restart count too.
			_, props := threadStatusOf(t, c.ds, c.thread)
			if cost, _ := anyFloat(props["costUSD"]); cost < 0.0449 || cost > 0.0451 {
				t.Fatalf("the conversation cost %v, want the helper's three turns", cost)
			}
			c.idle(t)
		})
	}
}

// The process ends between the stop of a conversation and the end of its call:
// the next one ends the call, and a later yes starts nothing.
func TestARestartDoesNotTakeUpAStoppedConversationsHelper(t *testing.T) {
	t.Parallel()
	ds, fake, restart := restartableAgentDataset(t)
	installApprovalAgents(t, ds, fake)
	c := &waitingCrew{ds: restart(), fake: fake}
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	if _, err := c.ds.stopIdleThread(context.Background(), substrate.ActorPerson, c.thread); err != nil {
		t.Fatal(err)
	}
	c.ds = restart()
	if state := jobStateOf(jobToolRow(t, c.ds, c.thread, "call_0")); state != jobFailed {
		t.Fatalf("job %s, want failed", state)
	}
	if status, _ := threadStatusOf(t, c.ds, child); status != threadStopped {
		t.Fatalf("the helper's thread is %s, want stopped", status)
	}
	c.decides(t, "one", approvalApproved)
	waitFor(t, "the outcome", func() bool { return len(decidedRows(t, c.ds, c.thread)) == 1 })
	if _, err := c.ds.SweepResolutions(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.idle(t)
	if n := len(fake.requestsOf("amail")); n != 2 {
		t.Fatalf("the helper of a stopped conversation ran %d turns, want 2", n)
	}
}

// A restart in the middle of a helper's run ends its call, once, and names the
// thread to go on in.
func TestARestartDuringAHelpersRunEndsItsCall(t *testing.T) {
	t.Parallel()
	ds, fake, restart := restartableAgentDataset(t)
	installApprovalAgents(t, ds, fake)
	c := &waitingCrew{ds: ds, fake: fake}
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	held, release := heldTurn(t)
	next := fakeTurn{content: "never read", arrived: make(chan struct{}), release: held}
	fake.script("amail", next)
	c.decides(t, "one", approvalApproved)
	<-next.arrived
	// The stop writes nothing for the run: as a crash leaves it.
	ds.agentRowWrite = func(context.Context, map[string]any) error { return context.Canceled }
	c.ds = restart()
	release()
	fake.script("achief", fakeTurn{content: "It was cut off."})
	if _, err := c.ds.SweepResolutions(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.replied(t, c.thread, "It was cut off.")
	done := toolCompletedRows(t, c.ds, c.thread)
	if len(done) != 1 || done[0]["ok"] != false {
		t.Fatalf("toolCompleted %v", done)
	}
	if out := outputOf(t, done[0]["output"]); out["thread"] != child || !strings.Contains(fmt.Sprint(out["error"]), "interrupted") {
		t.Fatalf("result %v, want the thread to go on in", out)
	}
	c.idle(t)
}

// A stop of the conversation ends a helper that waits and one that works, and
// a decision after it starts nothing: the outcome waits in the conversation for
// its person.
func TestAStopEndsAWaitingHelper(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, working := range map[string]bool{"waiting": false, "working": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newWaitingCrew(t)
			c.starts(t, "chief", "achief", "one", "two")
			child := c.child(t, "call_0")
			turns := 2
			if working {
				held, _ := heldTurn(t)
				next := fakeTurn{content: "never", arrived: make(chan struct{}), release: held}
				c.fake.script("amail", next)
				c.decides(t, "one", approvalApproved)
				c.decides(t, "two", approvalApproved)
				<-next.arrived
				turns = 3
			}
			stopped, err := c.ds.StopAgentTurn(ctx, substrate.ActorPerson, c.thread)
			if err != nil || stopped.Status != threadStopped {
				t.Fatalf("stop %+v %v", stopped, err)
			}
			waitFor(t, "the job's cancel", func() bool {
				return jobStateOf(jobToolRow(t, c.ds, c.thread, "call_0")) == jobCanceled
			})
			if status, _ := threadStatusOf(t, c.ds, child); status != threadStopped {
				t.Fatalf("the helper's thread is %s, want stopped", status)
			}
			if !working {
				c.decides(t, "one", approvalApproved)
				waitFor(t, "the outcome in the conversation", func() bool { return len(decidedRows(t, c.ds, c.thread)) == 1 })
				if note, _ := decidedRows(t, c.ds, c.thread)[0]["subAgent"].(string); !strings.Contains(note, "does not go on by itself") {
					t.Fatalf("the conversation was told %v", decidedRows(t, c.ds, c.thread))
				}
			}
			if _, err := c.ds.SweepResolutions(ctx); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)
			if n, m := len(c.fake.requestsOf("achief")), len(c.fake.requestsOf("amail")); n != 2 || m != turns {
				t.Fatalf("%d turns of the conversation and %d of the helper after the stop, want 2 and %d", n, m, turns)
			}
			if status, _ := threadStatusOf(t, c.ds, c.thread); status != threadStopped || len(toolCompletedRows(t, c.ds, c.thread)) != 1 {
				t.Fatalf("the conversation is %s and was told %v", status, toolCompletedRows(t, c.ds, c.thread))
			}
			c.idle(t)
		})
	}
}

// While a helper waits, nobody else runs its thread, `wait` answers that it
// waits for the owner instead of holding the run, and a fifth sub-agent starts
// nothing.
func TestWhatACallerCanDoWhileItsHelpersWait(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	mailer := func(input string) fakeCall { return fakeCall{name: "mailer", args: `{"input":"` + input + `"}`} }
	held, release := heldTurn(t)
	for range 3 {
		c.fake.script("amail", fakeTurn{content: "Done.", release: held})
	}
	c.fake.script("achief",
		fakeTurn{calls: []fakeCall{
			{name: "mailer", args: `{"input":"go on","thread":"` + child + `"}`},
			mailer("a"), mailer("b"), mailer("c"), mailer("d"),
		}},
		fakeTurn{calls: []fakeCall{{name: "wait", args: `{"jobs":["call_0"],"timeoutSeconds":60}`}}},
		fakeTurn{content: "One waits, three work."},
	)
	// The first call's id is taken: the jobs of this run have others.
	j := c.ds.jobs.get(c.thread, "call_0")
	start := time.Now()
	res, err := c.ds.ChatAgent(context.Background(), substrate.ActorPerson, apprPackage+"/chief", substrate.ChatInput{Thread: c.thread, Message: "more"}, nil)
	if err != nil || res.Reply != "One waits, three work." {
		t.Fatalf("the second run %+v %v", res, err)
	}
	if time.Since(start) > 15*time.Second {
		t.Fatal("wait held the run for the owner's decision")
	}
	if c.ds.jobs.get(c.thread, "call_0") != j {
		t.Fatal("the refused call took the place of the waiting one")
	}
	var rows []map[string]any
	for _, m := range threadMessages(t, c.ds, c.thread) {
		if m["role"] == "tool" {
			rows = append(rows, m)
		}
	}
	rows = rows[1:]
	if said := fmt.Sprint(rows[0]["content"]); rows[0]["ok"] != false || !strings.Contains(said, "has not finished the call it was given") {
		t.Fatalf("a call that names the waiting thread answered %s", said)
	}
	for i, row := range rows[1:5] {
		if i < 3 && jobStateOf(row) != jobWorking {
			t.Fatalf("call %d %v", i, row)
		}
		if i == 3 && (row["ok"] != false || row["job"] != nil || !strings.Contains(fmt.Sprint(row["content"]), "4 sub-agents of this conversation")) {
			t.Fatalf("the fifth sub-agent answered %v", row)
		}
	}
	waited := outputOf(t, rows[5]["content"])
	list, _ := waited["waiting"].([]any)
	if len(list) != 1 || !strings.Contains(fmt.Sprint(waited["note"]), "goes on by itself") {
		t.Fatalf("wait answered %v", waited)
	}
	c.fake.script("achief", fakeTurn{content: "ok"}, fakeTurn{content: "ok"}, fakeTurn{content: "ok"})
	release()
	waitFor(t, "a place to be free", func() bool {
		p := &pendingJob{root: c.thread, caller: "test"}
		defer c.ds.jobs.letGo("test")
		return c.ds.jobs.accept(p)
	})
}

// A caller that is a sub-agent itself waits with the one it called: the outcome
// climbs one call at a time, and the conversation hears once.
func TestAHelpersHelperGoesOnAndTheConversationHearsOnce(t *testing.T) {
	t.Parallel()
	ds, fake, restart := restartableAgentDataset(t)
	installApprovalAgents(t, ds, fake)
	c := &waitingCrew{ds: ds, fake: fake}
	c.asks("one")
	fake.script("aboss", fakeTurn{calls: []fakeCall{{name: "mailer", args: `{"input":"send one"}`}}}, fakeTurn{content: "The mailer waits."})
	fake.script("ahead", fakeTurn{calls: []fakeCall{{name: "boss", args: `{"input":"have one sent"}`}}}, fakeTurn{content: "The boss works on it."})
	res, err := ds.CallAgent(context.Background(), apprPackage+"/head", "go")
	if err != nil {
		t.Fatal(err)
	}
	c.thread = res.Thread
	waitFor(t, "the approval", func() bool { return len(approvalsOf(t, ds, c.thread)) == 1 })
	boss := threadsOfAgent(t, ds, apprPackage+"/boss")[0]
	waitFor(t, "the boss to wait", func() bool {
		_, props := threadStatusOf(t, ds, boss)
		return props[propThreadLastReply] == "The mailer waits." && ds.jobs.follows(boss)
	})
	// Both calls are taken up again, whichever row is read first.
	c.ds = restart()
	fake.script("amail", fakeTurn{content: "Sent."})
	fake.script("aboss", fakeTurn{content: "The mailer sent it."})
	fake.script("ahead", fakeTurn{content: "All sent."})
	c.decides(t, "one", approvalApproved)
	c.replied(t, c.thread, "All sent.")
	if done := toolCompletedRows(t, c.ds, c.thread); len(done) != 1 || outputOf(t, done[0]["output"])["reply"] != "The mailer sent it." {
		t.Fatalf("the conversation was told %v", done)
	}
	if done := toolCompletedRows(t, c.ds, boss); len(done) != 1 || outputOf(t, done[0]["output"])["reply"] != "Sent." {
		t.Fatalf("the boss was told %v", done)
	}
	c.idle(t)
}

// A helper runs under its conversation's cap: at it, both threads say that they
// are paused and it goes on once the cap lets it.
func TestAWaitingHelperPausesAtItsConversationsCap(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	p := &pausable{ds: c.ds, fake: c.fake, clock: &testClock{now: time.Now()}, agent: apprPackage + "/chief", model: "achief", thread: c.thread}
	p.capped(t)
	c.decides(t, "one", approvalApproved)
	for _, thread := range []string{child, c.thread} {
		waitFor(t, "a pause", func() bool {
			_, props := threadStatusOf(t, c.ds, thread)
			return props[propThreadPaused] != nil
		})
	}
	if n := len(c.fake.requestsOf("amail")); n != 2 {
		t.Fatalf("the helper ran past the cap: %d turns", n)
	}
	c.fake.script("amail", fakeTurn{content: "Sent."})
	c.fake.script("achief", fakeTurn{content: "It is sent."})
	p.cap(t, 100000)
	p.sweeps(t)
	c.replied(t, c.thread, "It is sent.")
	for _, thread := range []string{child, c.thread} {
		if _, props := threadStatusOf(t, c.ds, thread); props[propThreadPaused] != nil {
			t.Fatalf("thread %s still says it is paused", thread)
		}
	}
	c.idle(t)
}

// A helper whose thread, or whose conversation, was deleted ends its call
// without another run.
func TestAWaitingHelpersCallEndsWithItsThread(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"helper", "conversation"} {
		t.Run(which, func(t *testing.T) {
			t.Parallel()
			c := newWaitingCrew(t)
			c.starts(t, "chief", "achief", "one")
			child := c.child(t, "call_0")
			gone := child
			if which == "conversation" {
				gone = c.thread
			} else {
				c.fake.script("achief", fakeTurn{content: "It is gone."})
			}
			if _, err := c.ds.Delete(context.Background(), substrate.ActorPerson, typeThread, gone, substrate.DeleteInput{}); err != nil {
				t.Fatal(err)
			}
			c.ds.jobs.tell(child)
			waitFor(t, "the call's end", func() bool { return !c.ds.jobs.working(c.thread) })
			if which == "helper" {
				c.replied(t, c.thread, "It is gone.")
				if done := toolCompletedRows(t, c.ds, c.thread); len(done) != 1 || !strings.Contains(fmt.Sprint(done[0]["output"]), "its thread was deleted") {
					t.Fatalf("toolCompleted %v", done)
				}
			}
			if n := len(c.fake.requestsOf("amail")); n != 2 {
				t.Fatalf("the helper ran %d turns, want 2", n)
			}
		})
	}
}

// An agent that never resumes is not followed: its call ends with its run, and
// the outcome goes to the conversation.
func TestASubAgentThatNeverResumesEndsItsCall(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.fake.script("aonce", fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"one"}`}}}, fakeTurn{content: "It waits."})
	c.fake.script("aquiet", fakeTurn{calls: []fakeCall{{name: "oncemailer", args: `{"input":"send one"}`}}},
		fakeTurn{content: "It is asked."}, fakeTurn{content: "It is sent."})
	res, err := c.ds.CallAgent(context.Background(), apprPackage+"/quiet", "go")
	if err != nil {
		t.Fatal(err)
	}
	c.thread = res.Thread
	if row := jobToolRow(t, c.ds, c.thread, "call_0"); row["job"] != nil || outputOf(t, row["content"])["reply"] != "It waits." {
		t.Fatalf("tool row %v", row)
	}
	c.decides(t, "one", approvalApproved)
	c.replied(t, c.thread, "It is sent.")
	c.idle(t)
}

// A check that a sandbox still runs keeps a sub-agent's call going too.
func TestARunningCheckKeepsASubAgentsCallGoing(t *testing.T) {
	t.Parallel()
	c := newWaitingCrew(t)
	c.starts(t, "chief", "achief", "one")
	child := c.child(t, "call_0")
	if err := c.ds.persistWorkspaceWatch(substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson), "check-of-a-helper", false, map[string]any{
		"thread": child, "rootThread": c.thread, "agent": apprPackage + "/mailer", "kind": watchKindSandboxCheck,
		"remoteTask": "0123456789abcdef0123456789abcdef", "revision": 1, "state": watchStateActive,
		"expiresAt": nowUTC().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	c.decides(t, "one", approvalDenied)
	waitFor(t, "the decision", func() bool { return len(decidedRows(t, c.ds, child)) == 1 })
	time.Sleep(300 * time.Millisecond)
	s, err := c.ds.childStands(context.Background(), child)
	if err != nil || s.open != 1 || s.asked != 0 || s.unread == "" {
		t.Fatalf("the sub-agent stands %+v %v, want the check open and the decision unread", s, err)
	}
	if n := len(c.fake.requestsOf("amail")); n != 2 {
		t.Fatalf("the sub-agent went on in %d turns while its check runs", n-2)
	}
}

// The run after a decision is held to whoever decided beside the sub-agent's
// own people, as a conversation's is, and so is the result its caller reads.
func TestAHelpersNextRunIsHeldToWhoDecided(t *testing.T) {
	t.Parallel()
	t.Run("a yes", func(t *testing.T) {
		t.Parallel()
		aHelpersNextRunIsHeld(t, map[string]any{propApprovalState: approvalApproved})
	})
	t.Run("a no with words", func(t *testing.T) {
		t.Parallel()
		aHelpersNextRunIsHeld(t, declined("Name it first."))
	})
}

func aHelpersNextRunIsHeld(t *testing.T, decision map[string]any) {
	t.Helper()
	r := newRunsRepository(t)
	r.fake.script("setter", fakeTurn{calls: []fakeCall{{"setprovider", `{}`}}}, fakeTurn{content: "it waits."}, fakeTurn{content: "it is set."})
	thread, _ := r.chat(t, r.adaCtx(), substrate.ActorPerson, "delegator", "",
		fakeTurn{calls: []fakeCall{{"setter", toolArgs(t, map[string]any{"input": "set it"})}}}, fakeTurn{content: "started."}, fakeTurn{content: "done."})
	id := approvalsOf(t, r.ds, thread)[0].ID
	if _, err := r.ds.Patch(r.person(r.boID, substrate.PersonActor(r.boID)), substrate.ActorPerson, vocabulary.KindLLMApproval, id, substrate.PatchInput{Properties: decision}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the conversation to have heard", func() bool {
		_, props := threadStatusOf(t, r.ds, thread)
		return props[propThreadLastReply] == "done."
	})
	ada, bo := actorID(substrate.ActorPerson), actorID(substrate.PersonActor(r.boID))
	child := threadsOfAgent(t, r.ds, r.pkg+"/setter")[0]
	rows, err := r.ds.threadRows(context.Background(), child)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(rows, func(row threadRow) bool { return row.role() == msgRoleSystem })
	if words, _ := decision[propApprovalReason].(string); at < 0 || rows[at].personWords() != words {
		t.Fatalf("the sub-agent's thread holds no outcome with the words %q", words)
	}
	var end string
	if err := r.ds.db.QueryRowContext(context.Background(), `SELECT id FROM records WHERE kind = $1 AND props->>'role' = 'system' AND props->>'content' LIKE '%toolCompleted%'`,
		typeMessage).Scan(&end); err != nil {
		t.Fatal(err)
	}
	for what, h := range map[string]storedHolders{
		"the outcome":                    holdersIn(t, r.ds, typeMessage, rows[at].id),
		"the sub-agent's next run":       holdersIn(t, r.ds, typeThread, child),
		"the result":                     holdersIn(t, r.ds, typeMessage, end),
		"the conversation that reads it": holdersIn(t, r.ds, typeThread, thread),
	} {
		if h.onBehalfOf != ada || !slices.Equal(h.continuedBy, []string{bo}) {
			t.Errorf("%s is held to %+v, want ada and bo", what, h)
		}
	}
}

// A sub-agent a trigger's run called goes on too, and wakes that run's thread.
func TestAHelperOfATriggersRunGoesOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := newWaitingCrew(t)
	tr, err := c.ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeTrigger, Properties: map[string]any{
		"source": map[string]any{"webhook": map[string]any{}}, "callable": vocabulary.RecordPath(kindAgent, apprPackage+"/chief"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	c.asks("one")
	c.fake.script("achief", fakeTurn{calls: []fakeCall{{name: "mailer", args: `{"input":"send one"}`}}}, fakeTurn{content: "It works on it."}, fakeTurn{content: "It is sent."})
	if _, err := c.ds.svc.receiveWebhook(ctx, c.ds.Repository().Authority, tr.ID, "", substrate.WebhookRequest{
		Method: "POST", ContentType: "application/json", Body: []byte(`{"say":"go"}`),
	}, webhookFireInline); err != nil {
		t.Fatal(err)
	}
	c.thread = threadsOfAgent(t, c.ds, apprPackage+"/chief")[0]
	c.waitsFor(t, "call_0", 1)
	c.fake.script("amail", fakeTurn{content: "Sent."})
	c.decides(t, "one", approvalApproved)
	c.replied(t, c.thread, "It is sent.")
	c.idle(t)
}
