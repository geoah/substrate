package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// unfinishedDataset is a repository whose budgeter, an agent of two turns,
// runs on every widget created.
func unfinishedDataset(t *testing.T) (*dataset, *fakeLLM, string, *TestClock) {
	t.Helper()
	clock := &TestClock{}
	ds := openInternalDataset(t, WithHealthFailingAfter(healthWindow), WithTestHealthClock(clock.Now))
	fake := provisionAgents(t, ds)
	return ds, fake, putBudgeterTrigger(t, ds, "", true), clock
}

func putBudgeterTrigger(t *testing.T, ds *dataset, id string, enabled bool) string {
	t.Helper()
	tr, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: typeTrigger, ID: id,
		Properties: map[string]any{
			"source":   map[string]any{"record": map[string]any{"kinds": []any{crewPackage + "/widget"}, "ops": []any{"create"}}},
			"callable": vocabulary.RecordPath(kindAgent, crewPackage+"/budgeter"),
			"enabled":  enabled,
		},
	})
	if err != nil {
		t.Fatalf("put the budgeter's trigger: %v", err)
	}
	return tr.ID
}

// unfinishedRun delivers one widget to the budgeter, whose two turns both
// call a tool, and reads the health behind it.
func unfinishedRun(t *testing.T, ds *dataset, fake *fakeLLM, clock *TestClock, widget string) {
	t.Helper()
	call := fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("task-"+widget) + `"}`}}}
	fake.script("budget", call, call)
	budgeterPass(t, ds, clock, widget)
}

func finishedRun(t *testing.T, ds *dataset, fake *fakeLLM, clock *TestClock, widget string) {
	t.Helper()
	fake.script("budget", fakeTurn{content: "done"})
	budgeterPass(t, ds, clock, widget)
}

func budgeterPass(t *testing.T, ds *dataset, clock *TestClock, widget string) {
	t.Helper()
	putCrewWidget(t, ds, fid(widget))
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
}

func requireUnfinished(t *testing.T, ds *dataset, triggerID, want string) *substrate.Record {
	t.Helper()
	a := alertOf(t, ds, unfinishedAlertKey(triggerID))
	switch {
	case a == nil && want != "":
		t.Fatalf("no alert about the unfinished runs, want it %s", want)
	case a != nil && a.Properties["state"] != want:
		t.Fatalf("the alert about the unfinished runs is %v, want %q", a.Properties, want)
	}
	health := substrate.HealthOK
	if want == alertStateOpen {
		health = substrate.HealthFailing
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != health {
		t.Fatalf("the trigger reads %q, want %q", st.Health, health)
	}
	return a
}

// Two runs a limit ended tell nobody anything. The third opens one alert that
// names the limit and what to change, a fourth leaves it alone, and a run
// that finishes closes it.
func TestAnAgentWhoseRunsNeverFinishRaisesOneAlertUntilOneDoes(t *testing.T) {
	t.Parallel()
	ds, fake, triggerID, clock := unfinishedDataset(t)
	unfinishedRun(t, ds, fake, clock, "w1")
	unfinishedRun(t, ds, fake, clock, "w2")
	requireUnfinished(t, ds, triggerID, "")
	unfinishedRun(t, ds, fake, clock, "w3")

	a := requireUnfinished(t, ds, triggerID, alertStateOpen)
	if summary, _ := a.Properties["summary"].(string); !strings.Contains(summary, crewPackage+"/budgeter") || !strings.Contains(summary, "last 3 runs") {
		t.Fatalf("the summary %q names neither the agent nor the runs", summary)
	}
	if detail, _ := a.Properties["detail"].(string); !strings.Contains(detail, "used up its 2 turns") || !strings.Contains(detail, "`maxTurns`") {
		t.Fatalf("the detail %q says neither the limit nor what to change", detail)
	}
	oks := runsOf(t, ds, triggerID, runStatusOK)
	if st := triggerStatusOf(t, ds, triggerID); st.FailingSince == nil || !st.FailingSince.Equal(oks[0].at) {
		t.Fatalf("failing since %v, want the first of the runs %v", st.FailingSince, oks[0].at)
	}
	newest := refPath(mustGetInternal(t, ds, typeTriggerRun, oks[2].id), "thread")
	about := refPaths(a, "about")
	if len(about) != 3 || newest == "" || about[2] != newest {
		t.Fatalf("the alert is about %v, want the newest run's thread %v last", about, newest)
	}

	unfinishedRun(t, ds, fake, clock, "w4")
	if again := requireUnfinished(t, ds, triggerID, alertStateOpen); again.Version != a.Version {
		t.Fatalf("a fourth run right behind it rewrote the alert: version %d -> %d", a.Version, again.Version)
	}
	finishedRun(t, ds, fake, clock, "w5")
	requireUnfinished(t, ds, triggerID, alertStateResolved)
	unfinishedRun(t, ds, fake, clock, "w6")
	unfinishedRun(t, ds, fake, clock, "w7")
	requireUnfinished(t, ds, triggerID, alertStateResolved)
	unfinishedRun(t, ds, fake, clock, "w8")
	requireUnfinished(t, ds, triggerID, alertStateOpen)
}

// A run that somebody continues and that then finishes is a run that
// finished, before the alert and while it is open.
func TestAContinuedRunThatFinishesEndsTheUnfinishedStreak(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake, triggerID, clock := unfinishedDataset(t)
	finish := func() {
		t.Helper()
		oks := runsOf(t, ds, triggerID, runStatusOK)
		path := refPath(mustGetInternal(t, ds, typeTriggerRun, oks[len(oks)-1].id), "thread")
		fake.script("budget", fakeTurn{content: "done"})
		res, err := ds.ContinueAgentTurn(ctx, substrate.ActorPerson, strings.TrimPrefix(path, typeThread+"/"), func(substrate.AgentEvent) {})
		if err != nil || res.Status != threadOK {
			t.Fatalf("continue the run: %+v, %v", res, err)
		}
	}
	unfinishedRun(t, ds, fake, clock, "w1")
	unfinishedRun(t, ds, fake, clock, "w2")
	finish()
	unfinishedRun(t, ds, fake, clock, "w3")
	unfinishedRun(t, ds, fake, clock, "w4")
	requireUnfinished(t, ds, triggerID, "")
	unfinishedRun(t, ds, fake, clock, "w5")
	requireUnfinished(t, ds, triggerID, alertStateOpen)
	finish()
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	requireUnfinished(t, ds, triggerID, alertStateResolved)
}

// The owner's own resolve stands until three more runs, and a trigger that is
// disabled or deleted holds no alert open.
func TestAnUnfinishedAlertEndsWithTheOwnerOrItsTrigger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake, triggerID, clock := unfinishedDataset(t)
	three := func(prefix string) *substrate.Record {
		t.Helper()
		for _, n := range []string{"1", "2", "3"} {
			unfinishedRun(t, ds, fake, clock, prefix+n)
		}
		return requireUnfinished(t, ds, triggerID, alertStateOpen)
	}
	a := three("a")
	if _, err := ds.Patch(ctx, substrate.ActorPerson, kindAlert, a.ID, substrate.PatchInput{
		Properties: map[string]any{"state": alertStateResolved},
	}); err != nil {
		t.Fatalf("resolve the alert by hand: %v", err)
	}
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	requireUnfinished(t, ds, triggerID, alertStateResolved)

	three("b")
	putBudgeterTrigger(t, ds, triggerID, false)
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	requireUnfinished(t, ds, triggerID, alertStateResolved)

	putBudgeterTrigger(t, ds, triggerID, true)
	three("c")
	if _, err := ds.Delete(ctx, substrate.ActorPerson, typeTrigger, triggerID, substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete the trigger: %v", err)
	}
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	if a := alertOf(t, ds, unfinishedAlertKey(triggerID)); a.Properties["state"] != alertStateResolved {
		t.Fatalf("the alert of a deleted trigger is %v, want resolved", a.Properties["state"])
	}
}

// A job that runs once a week is heard of at its first unfinished run: its
// third is two weeks later. The next run that finishes closes the alert.
func TestTheFirstUnfinishedRunOfAWeeklyJobRaisesItsAlert(t *testing.T) {
	t.Parallel()
	ds, fake, triggerID, clock := unfinishedDataset(t)
	now := nowUTC()
	if _, err := ds.Patch(context.Background(), substrate.ActorPerson, typeTrigger, triggerID, substrate.PatchInput{
		Properties: map[string]any{"source": map[string]any{"schedule": map[string]any{
			"recurrence": "FREQ=WEEKLY", "startsAt": now.Add(-10 * week).Format(time.RFC3339),
		}}},
	}); err != nil {
		t.Fatalf("make the budgeter a weekly job: %v", err)
	}
	fire := func(turns ...fakeTurn) {
		t.Helper()
		fake.script("budget", turns...)
		rewindSchedule(t, ds, triggerID, now.Add(-week-time.Hour))
		clock.Advance(2 * time.Minute)
		healthPass(t, ds)
	}
	call := fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("task-weekly") + `"}`}}}
	fire(call, call)
	a := requireUnfinished(t, ds, triggerID, alertStateOpen)
	if summary, _ := a.Properties["summary"].(string); !strings.Contains(summary, "the last run of agent") {
		t.Fatalf("the summary is %q, want it to say one run", summary)
	}
	fire(fakeTurn{content: "done"})
	requireUnfinished(t, ds, triggerID, alertStateResolved)
}

func TestUnfinishedAdviceNamesTheLimitAndWhatToChange(t *testing.T) {
	t.Parallel()
	b := vocabulary.AgentBudgets{MaxTurns: 8, MaxToolCalls: 20, DeadlineSeconds: 600}
	for cause, want := range map[string][]string{
		substrate.CauseTurnLimit:     {"8 turns", "`maxTurns`"},
		substrate.CauseToolCallLimit: {"20 tool calls", "`maxToolCalls`"},
		substrate.CauseDeadline:      {"its time, 10m", "`deadlineSeconds`"},
		substrate.CauseOutputLimit:   {"output limit", "another model"},
	} {
		got := unfinishedAdvice(cause, b)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q does not say %q", cause, got, w)
			}
		}
	}
}
