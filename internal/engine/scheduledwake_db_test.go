package engine

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const wakeAgent = followupPkg + "/narrow"

// wakeChat opens a chat with the agent that schedules, and answers its
// thread.
func wakeChat(t *testing.T, ds *dataset, fake *fakeLLM) string {
	t.Helper()
	fake.script("narrow", fakeTurn{content: "I will ask later."})
	ctx := substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, wakeAgent, substrate.ChatInput{Message: "Ask me about dinner later."}, nil)
	if err != nil {
		t.Fatalf("open the chat: %v", err)
	}
	return res.Thread
}

// wakeLater stores a follow-up that is due now and asks for the chat it came
// from.
func wakeLater(t *testing.T, ds *dataset, id, thread string, more map[string]any) {
	t.Helper()
	props := map[string]any{
		"label": id, "state": schedStateScheduled, "enabled": true, "notifyPolicy": "onfailure",
		"runAt":          nowUTC().Add(-time.Minute).Format(time.RFC3339Nano),
		"createdByAgent": wakeAgent, "writes": []any{}, "heldTo": map[string]any{},
		"originThread": vocabulary.RecordPath(typeThread, thread),
		"action": map[string]any{"followup": map[string]any{
			"agent": wakeAgent, "prompt": "Is dinner decided?", "sameThread": true,
		}},
	}
	maps.Copy(props, more)
	if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) error {
		tx.scheduleTool = true
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindCoreScheduledAction, ID: id, Properties: props})
		return err
	}); err != nil {
		t.Fatalf("schedule %s: %v", id, err)
	}
}

// systemEvents are the envelopes of one event the thread holds.
func systemEvents(t *testing.T, ds *dataset, thread, event string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range threadMessages(t, ds, thread) {
		if m["role"] != msgRoleSystem {
			continue
		}
		env := map[string]any{}
		if c, _ := m["content"].(string); json.Unmarshal([]byte(c), &env) == nil && env["event"] == event {
			out = append(out, env)
		}
	}
	return out
}

func threadsOfRepository(t *testing.T, ds *dataset) int {
	t.Helper()
	rows, err := ds.liveRowsOf(context.Background(), typeThread)
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

func narrowRequests(fake *fakeLLM) int { return len(fake.requestsOf("narrow")) }

// A follow-up that asked for its chat goes back to it as an approval's outcome
// does: a system row that says the schedule spoke, with its label, and one
// more turn of the same chat, which sees the prompt. No second thread opens,
// and `always` adds no report beside it.
func TestAScheduledFollowupWakesItsChat(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	wakeLater(t, ds, "dinner", chat, map[string]any{"notifyPolicy": "always"})
	fake.script("narrow", fakeTurn{content: "Dinner is rice."})

	startSchedules(t, ds, 1)
	followupsEnd(t, ds)
	waitFor(t, "the chat's second turn", func() bool { return narrowRequests(fake) == 2 })
	time.Sleep(300 * time.Millisecond)

	rows := systemEvents(t, ds, chat, eventScheduledFollowup)
	if len(rows) != 1 || rows[0]["label"] != "dinner" || !strings.Contains(toolJSON(rows[0]), "Is dinner decided?") {
		t.Errorf("the chat holds %v, want one row of the schedule with its label and prompt", rows)
	}
	if n := len(systemEvents(t, ds, chat, eventScheduledAction)); n != 0 {
		t.Errorf("the chat was also told the run ended, %d times", n)
	}
	if !strings.Contains(toolJSON(lastRequestMessages(t, fake, "narrow")), "Is dinner decided?") {
		t.Error("the turn did not read the prompt")
	}
	if n := narrowRequests(fake); n != 2 {
		t.Errorf("%d model calls, want the chat's two", n)
	}
	if n := threadsOfRepository(t, ds); n != 1 {
		t.Errorf("%d threads, want the chat alone", n)
	}
	if got := propRefID(scheduleRow(t, ds, "dinner").Props["lastThread"]); got != chat {
		t.Errorf("the run says it was in %q, want the chat %q", got, chat)
	}
}

// A chat that is mid-turn gets the row in that turn, once: no thread without
// the plan opens, and the turn answers it after its own.
func TestAScheduledFollowupReachesABusyChat(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	arrived, answer := make(chan struct{}), make(chan struct{})
	fake.script("narrow",
		fakeTurn{content: "Working on it.", arrived: arrived, release: answer},
		fakeTurn{content: "And the schedule says dinner."})
	log := newEventLog()
	ctx := substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson)
	chatted := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, wakeAgent, substrate.ChatInput{Message: "Plan dinner."}, log.emit)
		chatted <- err
	}()
	waitArrived(t, arrived, "the chat's turn")
	log.waitFor(t, substrate.AgentEventThread)
	chat := log.thread()

	wakeLater(t, ds, "busy", chat, nil)
	startSchedules(t, ds, 1)
	followupsEnd(t, ds)
	close(answer)
	if err := <-chatted; err != nil {
		t.Fatalf("chat: %v", err)
	}
	waitFor(t, "the same turn to answer the row", func() bool { return narrowRequests(fake) == 2 })
	time.Sleep(300 * time.Millisecond)

	if n := narrowRequests(fake); n != 2 {
		t.Errorf("%d model calls, want 2", n)
	}
	if n := len(systemEvents(t, ds, chat, eventScheduledFollowup)); n != 1 {
		t.Errorf("the chat holds %d rows of the schedule, want 1", n)
	}
	if n := threadsOfRepository(t, ds); n != 1 {
		t.Errorf("%d threads, want the chat alone", n)
	}
}

// A chat its owner stopped stays stopped, and one woken as often as an hour
// allows waits as for any other continuation: the row lands in both, and
// nothing runs.
func TestAScheduledFollowupDoesNotWakeAStoppedOrOverworkedChat(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(t *testing.T, ds *dataset, chat string){
		"stopped": func(t *testing.T, ds *dataset, chat string) {
			if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) error {
				_, err := tx.patch(eref{Kind: typeThread, ID: chat}, substrate.PatchInput{Properties: map[string]any{"status": threadStopped}})
				return err
			}); err != nil {
				t.Fatalf("stop the chat: %v", err)
			}
		},
		"woken too often": func(t *testing.T, ds *dataset, chat string) {
			for range resumeBudgetPerHour + 1 {
				if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) error {
					return tx.putThreadSystemRow(chat, map[string]any{"event": "recordResolved"}, nil, map[string]any{})
				}); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := followupRepository(t)
			chat := wakeChat(t, ds, fake)
			prepare(t, ds, chat)
			wakeLater(t, ds, "held", chat, nil)
			fake.script("narrow", fakeTurn{content: "It should not come to this."})

			startSchedules(t, ds, 1)
			followupsEnd(t, ds)
			time.Sleep(500 * time.Millisecond)

			if n := narrowRequests(fake); n != 1 {
				t.Errorf("%d model calls, want the first alone", n)
			}
			if n := len(systemEvents(t, ds, chat, eventScheduledFollowup)); n != 1 {
				t.Errorf("the chat holds %d rows of the schedule, want 1", n)
			}
			if n := threadsOfRepository(t, ds); n != 1 {
				t.Errorf("%d threads, want the chat alone", n)
			}
		})
	}
}

// A chat that was deleted ends the schedule with an error that says so, a
// repeating one too, and opens no chat in its place.
func TestAScheduledFollowupEndsWhenItsChatIsDeleted(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	wakeLater(t, ds, "gone", chat, map[string]any{"recurrence": map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 20}})
	if _, err := ds.Delete(context.Background(), substrate.ActorPerson, typeThread, chat, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}

	startSchedules(t, ds, 1)
	followupsEnd(t, ds)

	row := scheduleRow(t, ds, "gone")
	if got := row.States["state"]; got != schedStateFailed || row.Props["enabled"] != false {
		t.Errorf("the schedule is %v, enabled %v, want it failed and off", got, row.Props["enabled"])
	}
	if msg := propString(row, "lastError"); !strings.Contains(msg, "deleted") {
		t.Errorf("its error reads %q, want it to say the chat was deleted", msg)
	}
	if n := threadsOfRepository(t, ds); n != 0 {
		t.Errorf("%d threads, want none", n)
	}
	if n := narrowRequests(fake); n != 1 {
		t.Errorf("%d model calls, want the first alone", n)
	}
}

// Only a chat asks for its own conversation. What it asks for is stored as a
// flag, held to the people who asked, and the wake is one row of the chat held
// to the same people: no thread id rides in the follow-up.
func TestOnlyAChatAsksForItsConversation(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	args, err := json.Marshal(map[string]any{
		"op": "create", "label": "later", "runAt": nowUTC().Add(time.Hour).Format(time.RFC3339Nano),
		"followup": map[string]any{"agent": wakeAgent, "prompt": "Carry on.", "sameThread": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	ask := fakeTurn{calls: []fakeCall{{name: "schedule", args: string(args)}}}

	// A call of the agent is no chat.
	fake.script("narrow", ask, fakeTurn{content: "Done."})
	called, err := ds.CallAgent(context.Background(), wakeAgent, "schedule it")
	if err != nil {
		t.Fatal(err)
	}
	rows := toolRowsByTurn(t, ds, called.Thread)
	if len(rows) != 1 || !strings.Contains(toolJSON(rows[0]), "only be asked for in a chat") {
		t.Fatalf("a call of the agent was answered %v, want a refusal", rows)
	}
	if n := liveSchedules(t, ds); n != 0 {
		t.Fatalf("%d schedules stored after a refusal", n)
	}

	// A chat is.
	fake.script("narrow", ask, fakeTurn{content: "Done."})
	ctx := substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, wakeAgent, substrate.ChatInput{Message: "Ask me later."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	schedules, err := ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil || len(schedules) != 1 {
		t.Fatalf("a chat stored %d schedules (%v), want 1", len(schedules), err)
	}
	sched := schedules[0]
	fm, _ := sched.Props["action"].(map[string]any)["followup"].(map[string]any)
	if fm["sameThread"] != true || fm["thread"] != nil {
		t.Errorf("the follow-up is %v, want the flag and no thread id", fm)
	}
	if got := propRefID(sched.Props["originThread"]); got != res.Thread {
		t.Errorf("it came from %q, want the chat %q", got, res.Thread)
	}

	// Due now, it speaks in the chat held to whoever asked.
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		tx.scheduleTool = true
		_, err := tx.patch(eref{Kind: vocabulary.KindCoreScheduledAction, ID: sched.ID}, substrate.PatchInput{
			Properties: map[string]any{"runAt": nowUTC().Add(-time.Minute).Format(time.RFC3339Nano)},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	fake.script("narrow", fakeTurn{content: "Back."})
	startSchedules(t, ds, 1)
	followupsEnd(t, ds)
	waitFor(t, "the wake's turn", func() bool { return len(systemEvents(t, ds, res.Thread, eventScheduledFollowup)) == 1 })
	var held any
	for _, m := range threadMessages(t, ds, res.Thread) {
		if c, _ := m["content"].(string); m["role"] == msgRoleSystem && strings.Contains(c, eventScheduledFollowup) {
			held = m[propHeldTo]
		}
	}
	if held == nil || !jsonEqual(held, sched.Props[propHeldTo]) {
		t.Errorf("the row is held to %v, want the schedule's %v", held, sched.Props[propHeldTo])
	}
}

// A chat that holds its calls for review asks for its own conversation as
// well: the call runs after the owner approves it, in a loop that has no mode,
// and is still known for a chat by its stored thread.
func TestAnApprovedScheduleCallStillAsksForItsChat(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	args, err := json.Marshal(map[string]any{
		"op": "create", "label": "later", "runAt": nowUTC().Add(time.Hour).Format(time.RFC3339Nano),
		"followup": map[string]any{"agent": wakeAgent, "prompt": "Carry on.", "sameThread": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.script("narrow",
		fakeTurn{calls: []fakeCall{{name: "schedule", args: string(args)}}},
		fakeTurn{content: "It is waiting for your approval."},
		fakeTurn{content: "Scheduled."})
	ctx := substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, wakeAgent, substrate.ChatInput{Message: "Ask me later.", Autonomy: autonomyAsk}, nil)
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 || liveSchedules(t, ds) != 0 {
		t.Fatalf("%d approvals and %d schedules before the decision, want 1 and 0", len(held), liveSchedules(t, ds))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatalf("approve: %v", err)
	}
	waitFor(t, "the approved call's schedule", func() bool { return liveSchedules(t, ds) == 1 })
	schedules, err := ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil || len(schedules) != 1 {
		t.Fatalf("%d schedules (%v), want 1", len(schedules), err)
	}
	fm, _ := schedules[0].Props["action"].(map[string]any)["followup"].(map[string]any)
	if fm["sameThread"] != true || propRefID(schedules[0].Props["originThread"]) != res.Thread {
		t.Errorf("the approved call stored %v from %v, want the flag and the chat %q", fm, schedules[0].Props["originThread"], res.Thread)
	}
}

// sameThread is a switch, and it is for the agent that asks: a value that is
// neither true nor false, and a request that names another agent (one this
// agent may schedule), are refused when scheduled, and nothing is stored.
func TestASameThreadFollowupIsRefusedWhenItIsNotThisAgentsSwitch(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	ask := func(followup map[string]any) fakeCall {
		args, err := json.Marshal(map[string]any{
			"op": "create", "label": "later", "runAt": nowUTC().Add(time.Hour).Format(time.RFC3339Nano),
			"followup": followup,
		})
		if err != nil {
			t.Fatal(err)
		}
		return fakeCall{name: "schedule", args: string(args)}
	}
	fake.script("narrow",
		fakeTurn{calls: []fakeCall{
			ask(map[string]any{"agent": wakeAgent, "prompt": "Carry on.", "sameThread": "yes"}),
			ask(map[string]any{"agent": followupPkg + "/declared", "prompt": "Carry on.", "sameThread": true}),
		}},
		fakeTurn{content: "Refused."})
	ctx := substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, wakeAgent, substrate.ChatInput{Message: "Ask me later."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := toolRowsByTurn(t, ds, res.Thread)
	if len(rows) != 2 {
		t.Fatalf("%d tool results for 2 calls", len(rows))
	}
	if got := toolJSON(rows[0]); !strings.Contains(got, "must be true or false") {
		t.Errorf("a sameThread of %q was answered %s, want a refusal", "yes", got)
	}
	if got := toolJSON(rows[1]); !strings.Contains(got, "needs agent to be this agent") {
		t.Errorf("a sameThread for another agent was answered %s, want a refusal", got)
	}
	if n := liveSchedules(t, ds); n != 0 {
		t.Errorf("%d schedules stored after two refusals", n)
	}
}

// The schedule's subject reaches the chat in the row of the wake, a field of
// its own beside the prompt.
func TestAScheduledFollowupCarriesItsSubjectToItsChat(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	subject := vocabulary.RecordPath(typeThread, chat)
	wakeLater(t, ds, "subj", chat, map[string]any{"subject": subject})
	fake.script("narrow", fakeTurn{content: "Rice."})
	startSchedules(t, ds, 1)
	followupsEnd(t, ds)
	waitFor(t, "the wake's row", func() bool { return len(systemEvents(t, ds, chat, eventScheduledFollowup)) == 1 })
	rows := systemEvents(t, ds, chat, eventScheduledFollowup)
	if rows[0]["subject"] != subject {
		t.Errorf("the row's subject is %v, want %q", rows[0]["subject"], subject)
	}
	if rows[0]["prompt"] != "Is dinner decided?" {
		t.Errorf("the row's prompt is %v, want it as written", rows[0]["prompt"])
	}
}

func liveSchedules(t *testing.T, ds *dataset) int {
	t.Helper()
	rows, err := ds.liveRowsOf(context.Background(), vocabulary.KindCoreScheduledAction)
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// A run made again after a restart finds the row it wrote and writes none, and
// hands nothing over a second time.
func TestAScheduledFollowupIsToldToItsChatOnce(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	wakeLater(t, ds, "once", chat, nil)
	fake.script("narrow", fakeTurn{content: "Dinner is rice."}, fakeTurn{content: "Again."})
	startSchedules(t, ds, 1)
	followupsEnd(t, ds)
	waitFor(t, "the chat's second turn", func() bool { return narrowRequests(fake) == 2 })

	// The settle was lost with the server, so the run is made again: the
	// same run of the same action, as a restart would make it.
	row := scheduleRow(t, ds, "once")
	out := ds.wakeScheduledChat(context.Background(), row, followupOf(row), intFrom(row.Props["runs"]))
	if out.failed {
		t.Fatalf("the run made again failed: %s", out.errMsg)
	}
	time.Sleep(500 * time.Millisecond)

	if n := len(systemEvents(t, ds, chat, eventScheduledFollowup)); n != 1 {
		t.Errorf("the chat holds %d rows of the schedule, want 1", n)
	}
	if n := narrowRequests(fake); n != 2 {
		t.Errorf("%d model calls, want 2: the second run answered the row again", n)
	}
}
