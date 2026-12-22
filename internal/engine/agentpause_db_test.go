package engine

// A run nobody sends a message for has nobody to read its refusal, so at a
// spend cap the thread says that it is paused, and the sweep starts the run
// once the cap lets it (decision record 0349, agentpause.go).

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// pausable is a dataset whose spend ledger reads a clock of the test's.
type pausable struct {
	ds    *dataset
	fake  *fakeLLM
	clock *testClock
	// agent and model are the agent whose threads pause, and what it calls.
	agent, model string
	thread       string
	// budget is the record that caps the agent.
	budget string
}

func openPausable(t *testing.T) *pausable {
	t.Helper()
	ds, fake := openPlannerDataset(t, map[string]any{"maxTurns": 3})
	p := &pausable{ds: ds, fake: fake, clock: &testClock{now: time.Now()}, agent: planner, model: "cbuyer"}
	ds.spend.now = p.clock.Now
	return p
}

// spend has another thread of the agent spend that much now, in a run whose
// settle never committed: the ledger alone counts it.
func (p *pausable) spend(t *testing.T, usd float64) {
	t.Helper()
	ag, err := p.ds.registry().ResolveAgent(p.agent)
	if err != nil {
		t.Fatal(err)
	}
	run := p.ds.spend.open(ag.Identity(), "another thread")
	p.ds.spend.charge(run, usd)
	p.ds.spend.finish(run)
}

// cap sets the agent's daily cap, in cents.
func (p *pausable) cap(t *testing.T, cents int) {
	t.Helper()
	ctx := context.Background()
	if p.budget != "" {
		mustPatchInternal(t, p.ds, vocabulary.KindLLMAgentOverride, p.budget, map[string]any{"spendCentsPerDay": cents})
	} else {
		rec, err := p.ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMAgentOverride, Properties: map[string]any{
			"agent": map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kindAgent, p.agent)}, "spendCentsPerDay": cents,
		}})
		if err != nil {
			t.Fatal(err)
		}
		p.budget = rec.ID
	}
	p.ds.spend.expireCap()
}

// ends is when what was spent at the clock's time stops counting.
func (p *pausable) ends() string {
	return hourLeaves(spendHour(p.clock.Now())).Format(time.RFC3339)
}

func (p *pausable) calls() int { return len(p.fake.requestsOf(p.model)) }

func (p *pausable) row(t *testing.T) *substrate.Record {
	t.Helper()
	rec, err := p.ds.Get(context.Background(), typeThread, p.thread)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// sweeps runs the sweep and answers how many runs it started.
func (p *pausable) sweeps(t *testing.T) int {
	t.Helper()
	n, err := p.ds.SweepResolutions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// waits is until the thread says that it is paused, and how.
func (p *pausable) waits(t *testing.T) map[string]any {
	t.Helper()
	waitUntil(t, "the thread to pause", func() bool {
		_, live := p.ds.runningThreads.Load(p.thread)
		return !live && threadProps(t, p.ds, p.thread)[propThreadPaused] != nil
	})
	return threadProps(t, p.ds, p.thread)[propThreadPaused].(map[string]any)
}

// quiet fails unless sweeps start nothing and write nothing.
func (p *pausable) quiet(t *testing.T, what string) {
	t.Helper()
	calls, version := p.calls(), p.row(t).Version
	for range 3 {
		if n := p.sweeps(t); n != 0 {
			t.Fatalf("%s: a sweep started %d runs", what, n)
		}
	}
	if got, now := p.calls(), p.row(t); got != calls || now.Version != version {
		t.Fatalf("%s: %d model calls and version %d, want %d and %d", what, got, now.Version, calls, version)
	}
}

// goesOn has one sweep start the thread's run, which replies.
func (p *pausable) goesOn(t *testing.T, reply string, script ...fakeTurn) {
	t.Helper()
	p.fake.script(p.model, append(script, fakeTurn{content: reply})...)
	if n := p.sweeps(t); n != 1 {
		t.Fatalf("the sweep started %d runs, want 1", n)
	}
	settledOn(t, p.ds, p.thread, threadOK, reply)
	if paused := threadProps(t, p.ds, p.thread)[propThreadPaused]; paused != nil {
		t.Fatalf("the thread that went on is still paused: %v", paused)
	}
	p.quiet(t, "after the run")
}

// work leaves a chat whose plan is not done and whose next run the agent's
// cap refused. meanwhile runs during the last turn, before the cap is met.
func (p *pausable) work(t *testing.T, meanwhile func()) {
	t.Helper()
	held, release := heldTurn(t)
	last := readsPlans
	last.arrived, last.release = make(chan struct{}), held
	p.fake.script(p.model, savesPlan("working"), readsPlans, last)
	turn := startChat(p.ds, p.agent, substrate.ChatInput{Message: "Plan dinner", MessageID: "m0"})
	waitArrived(t, last.arrived, "the first run")
	p.thread = turn.log.snapshot()[0].Thread
	if meanwhile != nil {
		meanwhile()
	}
	p.spend(t, 2)
	p.cap(t, 100)
	release()
	if res, err := turn.wait(t); err != nil || res.Status != threadOverBudget || res.Continues != (meanwhile == nil) {
		t.Fatalf("the first run = %+v, %v", res, err)
	}
}

// tell writes a report into the thread as a job's end does, and starts its
// run.
func (p *pausable) tell(t *testing.T) {
	t.Helper()
	tellThread(t, p.ds, p.thread)
	rows := systemMessageIDs(t, p.ds, p.thread)
	<-p.ds.resumeNotifiedThread(p.thread, "", rows[len(rows)-1])
}

// systemMessageIDs are the ids of the thread's system rows, oldest first.
func systemMessageIDs(t *testing.T, ds *dataset, thread string) []string {
	t.Helper()
	rows, err := ds.waitingRows(context.Background(), thread, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.id
	}
	return ids
}

// Work that goes on meets the cap between two runs. The thread says which cap
// and when it ends, the sweep leaves both the thread and the log alone while
// it holds, and starts the run once it does not, however long that took.
func TestWorkPausesAtASpendCapAndGoesOn(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(t *testing.T, p *pausable){
		"once the spend has left the day": func(t *testing.T, p *pausable) {
			p.clock.Set(hourLeaves(spendHour(p.clock.Now())).Add(-time.Second))
			p.quiet(t, "a second before the end")
			p.clock.Set(p.clock.Now().Add(time.Second))
		},
		"once the cap is raised": func(t *testing.T, p *pausable) { p.cap(t, 201) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := openPausable(t)
			p.work(t, nil)
			paused := p.waits(t)
			said, _ := paused["reason"].(string)
			if paused["limitKind"] != substrate.LimitAgentCap || paused["retryAt"] != p.ends() ||
				!strings.HasPrefix(said, "spend cap reached: agent "+planner+" spent 200 of its 100 cents") || !strings.HasSuffix(said, p.ends()) {
				t.Fatalf("the thread says %v, want the agent's cap until %s", paused, p.ends())
			}
			props := threadProps(t, p.ds, p.thread)
			if props["status"] != threadOverBudget || props[propThreadCause] != substrate.CauseTurnLimit {
				t.Fatalf("the paused thread settled %v", props)
			}
			p.quiet(t, "at the cap")
			// The hour that bounds work nothing else holds is no bound here.
			settledAs(t, p.ds, p.thread, 3*nextRunWindow, map[string]any{"cause": substrate.CauseTurnLimit})
			end(t, p)
			p.goesOn(t, "Dinner is planned.", savesPlan("done"))
			if !requestCarries(p.fake.requestsOf(p.model)[3], nextRunAfterLimit+nextRunWork) {
				t.Fatal("the run after the pause does not read that the work goes on")
			}
		})
	}
}

// What else starts a run by itself waits at the cap the same: a report, and a
// message sent while the last turn ran.
func TestAReportAndAQueuedMessagePauseAtASpendCap(t *testing.T) {
	t.Parallel()
	t.Run("a report", func(t *testing.T) {
		t.Parallel()
		p := openPausable(t)
		p.fake.script(p.model, fakeTurn{content: "It runs."})
		res, err := p.ds.ChatAgent(context.Background(), substrate.ActorPerson, p.agent, substrate.ChatInput{Message: "Run it"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		p.thread = res.Thread
		p.spend(t, 2)
		p.cap(t, 100)
		p.tell(t)
		if paused := p.waits(t); paused["limitKind"] != substrate.LimitAgentCap || paused["retryAt"] != p.ends() {
			t.Fatalf("the thread says %v", paused)
		}
		p.quiet(t, "at the cap")
		p.cap(t, 300)
		p.goesOn(t, "It is done.")
	})
	t.Run("a queued message", func(t *testing.T) {
		t.Parallel()
		p := openPausable(t)
		p.work(t, func() { queue(t, p.ds, p.agent, p.thread, "q1", "No meat, please") })
		p.waits(t)
		if went := nextRuns(t, p.ds, p.thread); len(went) != 0 {
			t.Fatalf("the work went on beside the message: %+v", went)
		}
		p.quiet(t, "at the cap")
		// A report meanwhile takes nothing from the message: one run reads
		// both, and says that it took the message.
		p.tell(t)
		p.quiet(t, "at the cap, told of a job's end")
		p.cap(t, 300)
		p.goesOn(t, "Fish it is.")
		reqs := p.fake.requestsOf(p.model)
		if len(reqs) != 4 || !requestCarries(reqs[3], "No meat, please") || !requestCarries(reqs[3], "toolCompleted") {
			t.Fatalf("the %d calls: the last read %v", len(reqs), conversation(t, reqs[len(reqs)-1]))
		}
	})
}

// A run that starts at the cap's end from a report reads the messages that
// wait beside it, so it is held to their senders too.
func TestARunAfterAPauseIsHeldToEverySenderItReads(t *testing.T) {
	t.Parallel()
	r := newRunsRepository(t)
	scribe := r.pkg + "/scribe"
	p := &pausable{ds: r.ds, fake: r.fake, clock: &testClock{now: time.Now()}, agent: scribe, model: "scribe"}
	r.ds.spend.now = p.clock.Now
	ada := r.person(r.adaID, substrate.ActorPerson)
	hold, release := heldTurn(t)
	r.fake.script("scribe", fakeTurn{pieces: []string{"partial ", "reply"}, hold: hold})
	turn := startChatOn(ada, r.ds, scribe, substrate.ChatInput{Message: "go", MessageID: "m0"})
	turn.log.waitFor(t, substrate.AgentEventDelta)
	p.thread = turn.log.snapshot()[0].Thread
	// An app that may talk to the agent and write nothing.
	app, appCtx, _ := r.app(t, "reader.example.org", "agents:"+r.pkg+"/*", "read:"+r.note)
	sent := newEventLog()
	go func() {
		_, _ = r.ds.ChatAgent(appCtx, app, scribe, substrate.ChatInput{Thread: p.thread, Message: "write it", MessageID: "q1"}, sent.emit)
	}()
	waitUntil(t, "the app's message to be queued", func() bool { return eventOf(sent, substrate.AgentEventMessageQueued, "q1") != nil })
	p.spend(t, 2)
	p.cap(t, 100)
	release()
	if _, err := turn.wait(t); err != nil {
		t.Fatal(err)
	}
	p.waits(t)
	p.cap(t, 300)
	// The report starts the run before a sweep does.
	r.fake.script("scribe", fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "put", r.note, "", map[string]any{"name": "x"})}}}, fakeTurn{content: "done."})
	p.tell(t)
	settledOn(t, r.ds, p.thread, threadOK, "done.")
	if rows := toolRows(t, r.ds, p.thread); len(rows) != 1 || !refusedRow(rows[0]) || r.notes(t) != 0 {
		t.Fatalf("the run's write = %v with %d notes: want it refused by the app's grant", rows, r.notes(t))
	}
}

// A person decides over a pause as over any thread: a stop ends it for good,
// and a message starts their turn, which reads what waited.
func TestAPersonEndsAPause(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("by a stop", func(t *testing.T) {
		t.Parallel()
		p := openPausable(t)
		p.work(t, nil)
		p.waits(t)
		if res, err := p.ds.StopAgentTurn(ctx, substrate.ActorPerson, p.thread); err != nil || res.Status != threadStopped || res.Cause != substrate.CauseRequested {
			t.Fatalf("the stop = %+v, %v", res, err)
		}
		if props := threadProps(t, p.ds, p.thread); props["status"] != threadStopped || props[propThreadPaused] != nil {
			t.Fatalf("the stopped thread = %v", props)
		}
		p.quiet(t, "stopped at the cap")
		p.cap(t, 300)
		p.quiet(t, "stopped, with the cap raised")
		p.tell(t)
		p.quiet(t, "stopped, told of a job's end")
		if _, err := p.ds.StopAgentTurn(ctx, substrate.ActorPerson, p.thread); !errors.Is(err, substrate.ErrNoRunningTurn) {
			t.Fatalf("a second stop = %v", err)
		}
	})
	t.Run("by a message", func(t *testing.T) {
		t.Parallel()
		p := openPausable(t)
		p.work(t, nil)
		p.waits(t)
		say := substrate.ChatInput{Thread: p.thread, Message: "Skip the soup", MessageID: "m1"}
		_, err := p.ds.ChatAgent(ctx, substrate.ActorPerson, p.agent, say, nil)
		var refused *substrate.SpendCapError
		if !errors.As(err, &refused) || refused.LimitKind != substrate.LimitAgentCap || refused.RetryAt != p.ends() {
			t.Fatalf("a message at the cap = %#v", err)
		}
		if said := rolesByTurn(t, p.ds, p.thread); slices.Contains(said, "user:Skip the soup") {
			t.Fatalf("the refused message is in the thread: %v", said)
		}
		p.quiet(t, "after a refused message")

		p.cap(t, 300)
		held, release := heldTurn(t)
		reply := fakeTurn{content: "No soup.", arrived: make(chan struct{}), release: held}
		p.fake.script(p.model, reply)
		turn := startChat(p.ds, p.agent, say)
		waitArrived(t, reply.arrived, "the message's turn")
		if props := threadProps(t, p.ds, p.thread); props["status"] != threadRunning || props[propThreadPaused] != nil {
			t.Fatalf("the thread of a running turn = %v", props)
		}
		release()
		if res, err := turn.wait(t); err != nil || res.Reply != "No soup." {
			t.Fatalf("the turn = %+v, %v", res, err)
		}
		if req := p.fake.requestsOf(p.model)[3]; !requestCarries(req, nextRunAfterLimit+nextRunWork) {
			t.Fatalf("the turn does not read what waited: %v", conversation(t, req))
		}
		p.quiet(t, "after the message's turn")
	})
}

// A run that something else refuses once the cap lets it ends the pause: the
// thread must not say for good that a cap holds it. A failure that says
// nothing of the run leaves it to the next sweep.
func TestAPauseEndsWithARunThatIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	unpaused := func(t *testing.T, p *pausable) {
		t.Helper()
		calls := p.calls()
		p.sweeps(t)
		waitUntil(t, "the pause to end", func() bool { return threadProps(t, p.ds, p.thread)[propThreadPaused] == nil })
		if status := threadProps(t, p.ds, p.thread)["status"]; status != threadOverBudget || p.calls() != calls {
			t.Fatalf("the refused run left the thread %v after %d calls", status, p.calls()-calls)
		}
	}
	paused := func(t *testing.T) *pausable {
		t.Helper()
		p := openPausable(t)
		p.work(t, nil)
		p.waits(t)
		p.cap(t, 300)
		return p
	}
	t.Run("for want of its provider", func(t *testing.T) {
		t.Parallel()
		p := paused(t)
		if _, err := p.ds.Delete(ctx, substrate.ActorPerson, typeProvider, "cataloguellm", substrate.DeleteInput{}); err != nil {
			t.Fatal(err)
		}
		unpaused(t, p)
	})
	t.Run("for want of its agent", func(t *testing.T) {
		t.Parallel()
		p := paused(t)
		if _, err := p.ds.db.ExecContext(ctx, `UPDATE records SET props = jsonb_set(props, '{agent,ref}', to_jsonb($3::text)) WHERE kind = $1 AND id = $2`,
			typeThread, p.thread, vocabulary.RecordPath(kindAgent, shopPackage+"/gone")); err != nil {
			t.Fatal(err)
		}
		unpaused(t, p)
	})
	t.Run("for a word that is gone", func(t *testing.T) {
		t.Parallel()
		p := paused(t)
		if _, err := p.ds.db.ExecContext(ctx, `DELETE FROM records WHERE kind = $1 AND id = ANY($2)`, typeMessage, systemMessageIDs(t, p.ds, p.thread)); err != nil {
			t.Fatal(err)
		}
		unpaused(t, p)
	})
	t.Run("not for a read that failed", func(t *testing.T) {
		t.Parallel()
		r := newRunsRepository(t)
		scribe := r.pkg + "/scribe"
		p := &pausable{ds: r.ds, fake: r.fake, clock: &testClock{now: time.Now()}, agent: scribe, model: "scribe"}
		r.ds.spend.now = p.clock.Now
		r.fake.script("scribe", fakeTurn{content: "It runs."})
		res, err := r.ds.ChatAgent(r.adaCtx(), substrate.ActorPerson, scribe, substrate.ChatInput{Message: "Run it"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		p.thread = res.Thread
		p.spend(t, 2)
		p.cap(t, 100)
		p.tell(t)
		p.waits(t)
		p.cap(t, 300)
		r.fail("holders")
		p.sweeps(t)
		holdFor(t, "the pause", func() bool { return threadProps(t, p.ds, p.thread)[propThreadPaused] != nil })
		r.heal()
		p.goesOn(t, "It is done.")
	})
}

// The pause is written once and again only for another end, which a cap of 0
// does not have.
func TestAPauseSaysWhenItEnds(t *testing.T) {
	t.Parallel()
	p := openPausable(t)
	p.work(t, nil)
	p.waits(t)
	version := p.row(t).Version

	// An hour later the agent spent more elsewhere: the first two dollars
	// leaving is not enough any longer.
	p.clock.Set(p.clock.Now().Add(time.Hour))
	p.spend(t, 1.5)
	if n := p.sweeps(t); n != 0 {
		t.Fatalf("a sweep started %d runs", n)
	}
	if paused, row := p.waits(t), p.row(t); paused["retryAt"] != p.ends() || row.Version != version+1 {
		t.Fatalf("after more spending the thread says %v at version %d, want until %s at %d", paused, row.Version, p.ends(), version+1)
	}
	p.quiet(t, "at the later end")

	p.cap(t, 0)
	if n := p.sweeps(t); n != 0 {
		t.Fatalf("a sweep started %d runs", n)
	}
	paused := p.waits(t)
	if _, ends := paused["retryAt"]; ends || paused["limitKind"] != substrate.LimitAgentCap {
		t.Fatalf("at a cap of 0 the thread says %v", paused)
	}
	p.quiet(t, "at a cap of 0")
	p.clock.Set(p.clock.Now().Add(48 * time.Hour))
	p.quiet(t, "two days on")

	// The repository's own cap, once the agent has none that holds.
	p.cap(t, 1000)
	putRepositoryCap(t, p.ds, "0")
	if n := p.sweeps(t); n != 0 {
		t.Fatalf("a sweep started %d runs", n)
	}
	if paused := p.waits(t); paused["limitKind"] != substrate.LimitRepositoryCap {
		t.Fatalf("at the repository's cap the thread says %v", paused)
	}
	putRepositoryCap(t, p.ds, "")
	p.goesOn(t, "Dinner is planned.", savesPlan("done"))
}

// putRepositoryCap writes the repository's daily cap.
func putRepositoryCap(t *testing.T, ds *dataset, value string) {
	t.Helper()
	if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID, Properties: map[string]any{propSettingValue: value, "type": "int"},
	}); err != nil {
		t.Fatal(err)
	}
	ds.spend.expireCap()
}

// Only a settled thread waits: one a run holds, or its person stopped, is
// never marked, and one the server's restart stopped is.
func TestOnlyASettledThreadPauses(t *testing.T) {
	t.Parallel()
	p := openPausable(t)
	p.fake.script(p.model, fakeTurn{content: "It runs."})
	res, err := p.ds.ChatAgent(context.Background(), substrate.ActorPerson, p.agent, substrate.ChatInput{Message: "Run it"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.thread = res.Thread
	hold := spendHold{text: "held", limit: substrate.AllowanceLimit{LimitKind: substrate.LimitAgentCap}}
	for _, tc := range []struct {
		status, cause string
		pauses        bool
	}{
		{threadRunning, "", false},
		{threadStopped, substrate.CauseRequested, false},
		{threadStopped, substrate.CauseShutdown, true},
		{threadError, substrate.CauseProviderOverloaded, true},
		{threadOverBudget, substrate.CauseTurnLimit, true},
		{threadOK, "", true},
	} {
		props := map[string]any{"status": tc.status, propThreadPaused: nil}
		if tc.cause != "" {
			props["cause"] = tc.cause
		}
		settledAs(t, p.ds, p.thread, time.Minute, props)
		if err := p.ds.pauseThread(context.Background(), p.thread, hold); err != nil {
			t.Fatal(err)
		}
		if paused := threadProps(t, p.ds, p.thread)[propThreadPaused] != nil; paused != tc.pauses {
			t.Fatalf("a thread that is %s (%s) pauses: %v, want %v", tc.status, tc.cause, paused, tc.pauses)
		}
	}
	if err := p.ds.pauseThread(context.Background(), "gone", hold); err != nil {
		t.Fatalf("the pause of a thread that is gone = %v", err)
	}
}

// A thread of an agent called outside a chat waits and goes on the same.
func TestACalledAgentsThreadPausesAtASpendCap(t *testing.T) {
	t.Parallel()
	p := openPausable(t)
	p.fake.script(p.model, fakeTurn{content: "It runs."})
	res, err := p.ds.CallAgent(context.Background(), p.agent, "Run it")
	if err != nil {
		t.Fatal(err)
	}
	p.thread = res.Thread
	if mode := threadProps(t, p.ds, p.thread)["mode"]; mode == agentModeChat {
		t.Fatalf("a called agent's thread is a %v", mode)
	}
	p.spend(t, 2)
	p.cap(t, 100)
	p.tell(t)
	p.waits(t)
	p.quiet(t, "at the cap")
	p.cap(t, 300)
	p.goesOn(t, "It is done.")
}

// The operator's allowance pauses a thread as a person's cap does, and so does
// a service that is busy: the sweep tries again.
func TestAThreadPausesAtTheOperatorsAllowance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, rows, op, clock := openOperatorDataset(t, func(url string) *operatordefaults.Config {
		cfg := operatorChatConfig(url, "", 100)
		cfg.Budget.Global = &operatordefaults.GlobalBudget{CentsPerDay: 1000, RequestsPerDay: 1000, TokensPerDay: 1 << 30, MaxConcurrent: 2}
		return cfg
	})
	emptyTheChatRow(t, ds, rows.srv.URL)
	p := &pausable{ds: ds, fake: op, clock: clock, agent: crewPackage + "/chatter", model: "chat"}
	op.script("chat", fakeTurn{content: "It runs."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, p.agent, substrate.ChatInput{Message: "Run it"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.thread = res.Thread

	ds.svc.operatorActive.Add(2)
	p.tell(t)
	if paused := p.waits(t); paused["limitKind"] != substrate.LimitConcurrent || paused["retryAt"] != nil {
		t.Fatalf("at a busy service the thread says %v", paused)
	}
	p.quiet(t, "at a busy service")
	ds.svc.operatorActive.Add(-2)

	// The day's allowance is used up.
	r, err := ds.reserveUsage(ctx, substrate.SlotLLM, operatorUsage{cents: 99.99})
	if err != nil {
		t.Fatal(err)
	}
	ds.settleUsage(ctx, r, operatorUsage{cents: 99.99})
	if n := p.sweeps(t); n != 0 {
		t.Fatalf("a sweep started %d runs", n)
	}
	if paused := p.waits(t); paused["limitKind"] != substrate.LimitRepositorySpend || paused["retryAt"] != "2026-11-07T00:00:00Z" {
		t.Fatalf("at the allowance the thread says %v", paused)
	}
	p.quiet(t, "at the allowance")
	clock.Set(clock.Now().Add(12 * time.Hour))
	p.goesOn(t, "It is done.")
}
