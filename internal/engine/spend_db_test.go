package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// spendPackage carries the spend cap's agents: one capped, one capped at
// zero, one with no cap of its own, and one on a provider row with no price.
const spendPackage = "spend.test.dev/spend"

// openSpendDataset provisions a repository for the spend cap: two provider
// rows on a fake server, and spendPackage with capped's cap at 150 cents.
// The fake reports 10 prompt and 5 completion tokens a turn (promptTokens
// moves the first), and pricedllm charges 100000 USD per million prompt
// tokens and nothing for completions, so a default turn costs exactly 1 USD:
// 100 cents.
func openSpendDataset(t *testing.T, opts ...Option) (*dataset, *fakeLLM) {
	t.Helper()
	ctx := context.Background()
	ds := openInternalDataset(t, opts...)
	// A chat's title call would spend a scripted turn and a priced one.
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	fake := newFakeLLM(t)
	priced := []any{}
	for _, model := range []string{"capped", "zero", "open"} {
		priced = append(priced, map[string]any{"model": model, "inputPer1M": "100000", "outputPer1M": "0"})
	}
	for id, props := range map[string]map[string]any{
		"pricedllm": {"pricing": priced},
		// No pricing at all: every model on this row is unpriced.
		"freellm": {},
	} {
		props["wire"], props["baseURL"], props["apiKey"] = "openai", fake.srv.URL, "row-key-"+id
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeProvider, ID: id, Properties: props}); err != nil {
			t.Fatalf("put llm/provider row %s: %v", id, err)
		}
	}
	applySpendPackage(t, ds, 150)
	return ds, fake
}

// applySpendPackage installs spendPackage with capped's cap at cappedCents.
// Applying it again is how a test raises the cap.
func applySpendPackage(t *testing.T, ds *dataset, cappedCents int) {
	t.Helper()
	agent := func(name string, data map[string]any) map[string]any {
		data["description"] = name + " under test"
		data["prompt"] = "You are " + name + "."
		return vocabulary.AgentManifest(spendPackage, name, data)
	}
	docs := []map[string]any{
		vocabulary.PackageManifest(spendPackage, 0),
		vocabulary.KindManifest(spendPackage, map[string]any{"singular": "widget"},
			map[string]any{"properties": map[string]any{"name": map[string]any{"type": "string"}}}),
		agent("capped", map[string]any{
			"provider": "pricedllm", "model": "capped",
			"budgets": map[string]any{"spendCentsPerDay": cappedCents},
		}),
		agent("zero", map[string]any{
			"provider": "pricedllm", "model": "zero",
			"budgets": map[string]any{"spendCentsPerDay": 0},
		}),
		agent("open", map[string]any{"provider": "pricedllm", "model": "open"}),
		agent("unpriced", map[string]any{
			"provider": "freellm", "model": "free",
			"budgets": map[string]any{"spendCentsPerDay": 1},
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install %s: %v", spendPackage, err)
	}
}

// putSpendTrigger points a record trigger on widget creates at one agent.
func putSpendTrigger(t *testing.T, ds *dataset, agent string) string {
	t.Helper()
	rec, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: typeTrigger,
		Properties: map[string]any{
			"source":   map[string]any{"record": map[string]any{"kinds": []any{spendPackage + "/widget"}, "ops": []any{"create"}}},
			"callable": vocabulary.RecordPath(kindAgent, spendPackage+"/"+agent),
		},
	})
	if err != nil {
		t.Fatalf("put trigger for %s: %v", agent, err)
	}
	return rec.ID
}

// putSpendWidget creates one widget and returns the seq of its change.
func putSpendWidget(t *testing.T, ds *dataset, id string) int64 {
	t.Helper()
	ctx := context.Background()
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: spendPackage + "/widget", ID: id, Properties: map[string]any{"name": id},
	}); err != nil {
		t.Fatalf("put widget %s: %v", id, err)
	}
	var seq int64
	if err := ds.db.QueryRowContext(ctx,
		`SELECT max(seq) FROM changelog WHERE kind = $1 AND record_id = $2`, spendPackage+"/widget", id).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	return seq
}

func spendPass(t *testing.T, ds *dataset) {
	t.Helper()
	if _, err := ds.ProcessTriggers(context.Background()); err != nil {
		t.Fatalf("process: %v", err)
	}
}

func spendStatusOf(t *testing.T, ds *dataset, trigger string) substrate.TriggerStatus {
	t.Helper()
	statuses, err := ds.TriggerStatuses(context.Background())
	if err != nil {
		t.Fatalf("trigger statuses: %v", err)
	}
	for _, st := range statuses {
		if st.ID == trigger {
			return st
		}
	}
	t.Fatalf("no status for trigger %s", trigger)
	return substrate.TriggerStatus{}
}

func spendCursorOf(t *testing.T, ds *dataset, trigger string) int64 {
	t.Helper()
	var seq int64
	if err := ds.db.QueryRowContext(context.Background(),
		`SELECT seq FROM trigger_cursors WHERE trigger_id = $1`, trigger).Scan(&seq); err != nil {
		t.Fatalf("cursor of %s: %v", trigger, err)
	}
	return seq
}

func spendRunsOf(t *testing.T, ds *dataset, trigger string) int {
	t.Helper()
	var n int
	if err := ds.db.QueryRowContext(context.Background(), `
		SELECT count(*) FROM records WHERE kind = $1 AND `+referencePathSQL("props", "trigger")+` = $2`,
		typeTriggerRun, vocabulary.RecordPath(typeTrigger, trigger)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// withoutEnd is a hold's words without the time it ends at, which the clock
// of the test decides.
func withoutEnd(said string) string {
	said, _, _ = strings.Cut(said, "; a run may start again at ")
	return said
}

// heldAt is the hold an agent of spendPackage reads at its own cap, without
// the time it ends at.
func heldAt(agent string, spent, capCents int) string {
	return fmt.Sprintf("spend cap reached: agent %s/%s spent %d of its %d cents in the last 24 hours (budgets.spendCentsPerDay)",
		spendPackage, agent, spent, capCents)
}

// putAgentBudget writes the owner's override of one agent of spendPackage,
// setting its daily cap, and returns the record's id.
func putAgentBudget(t *testing.T, ds *dataset, agent string, cents int) string {
	t.Helper()
	rec, err := ds.Put(context.Background(), substrate.ActorPerson, agentBudgetInput(agent, map[string]any{"spendCentsPerDay": cents}))
	if err != nil {
		t.Fatalf("put the owner's budgets of %s: %v", agent, err)
	}
	return rec.ID
}

// agentBudgetInput is a create of an llm/agentoverride naming one agent of
// spendPackage, with props beside the reference.
func agentBudgetInput(agent string, props map[string]any) substrate.PutInput {
	props["agent"] = map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kindAgent, spendPackage+"/"+agent)}
	return substrate.PutInput{Kind: vocabulary.KindLLMAgentOverride, Properties: props}
}

// heldAtOwnersCap is the hold an agent of spendPackage reads at the cap the
// owner's llm/agentoverride id sets.
func heldAtOwnersCap(agent, id string, spent, capCents int) string {
	return fmt.Sprintf("spend cap reached: agent %s/%s spent %d of its %d cents in the last 24 hours (%s %s)",
		spendPackage, agent, spent, capCents, vocabulary.KindLLMAgentOverride, id)
}

// The owner's override of an agent's budgets replaces the cap the agent
// declares: it raises a declared zero and lowers a declared 150, and deleting
// it brings the declared cap back (decision 0314).
func TestAnOwnersAgentBudgetReplacesTheDeclaredCap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	fake.script("zero", fakeTurn{content: "one"})
	fake.script("capped", fakeTurn{content: "one"})
	held := func(agent, want string) {
		t.Helper()
		_, err := ds.CallAgent(ctx, spendPackage+"/"+agent, "go")
		if !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
			t.Fatalf("%s: %v, want held with %q", agent, err, want)
		}
	}

	raised := putAgentBudget(t, ds, "zero", 100)
	if _, err := ds.CallAgent(ctx, spendPackage+"/zero", "go"); err != nil {
		t.Fatalf("a call under the owner's cap of a declared zero: %v", err)
	}
	held("zero", heldAtOwnersCap("zero", raised, 100, 100))

	lowered := putAgentBudget(t, ds, "capped", 50)
	if _, err := ds.CallAgent(ctx, spendPackage+"/capped", "go"); err != nil {
		t.Fatalf("a call under the owner's lowered cap: %v", err)
	}
	held("capped", heldAtOwnersCap("capped", lowered, 100, 50))

	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentOverride, raised, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	held("zero", heldAt("zero", 100, 0))
}

// An agent has one live override of its budgets: a second is refused, the
// first changes in place, one that sets no daily cap leaves the declared cap
// holding, and a cap past what an int property holds exactly is refused.
func TestAnAgentHasOneBudgetOverride(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openSpendDataset(t)

	bare, err := ds.Put(ctx, substrate.ActorPerson, agentBudgetInput("zero", map[string]any{}))
	if err != nil {
		t.Fatalf("an override that sets no limit: %v", err)
	}
	if _, err := ds.CallAgent(ctx, spendPackage+"/zero", "go"); !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), heldAt("zero", 0, 0)) {
		t.Fatalf("a declared zero under an override that sets no cap: %v", err)
	}

	_, err = ds.Put(ctx, substrate.ActorPerson, agentBudgetInput("zero", map[string]any{"spendCentsPerDay": 500}))
	if !errors.Is(err, substrate.ErrConflict) || !strings.Contains(err.Error(), vocabulary.RecordPath(vocabulary.KindLLMAgentOverride, bare.ID)) {
		t.Fatalf("a second override of one agent = %v, want a conflict naming the first", err)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMAgentOverride, bare.ID, map[string]any{"spendCentsPerDay": 0})
	_, err = ds.CallAgent(ctx, spendPackage+"/zero", "go")
	if want := heldAtOwnersCap("zero", bare.ID, 0, 0); !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
		t.Fatalf("after the override changed in place: %v, want %q", err, want)
	}

	_, err = ds.Put(ctx, substrate.ActorPerson, agentBudgetInput("open", map[string]any{"spendCentsPerDay": int64(vocabulary.MaxAgentSpendCentsPerDay) + 1}))
	if !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("a cap past 2^53-1 = %v, want a validation refusal", err)
	}

	// A patch that moves another agent's override onto this one is held as
	// a second create is.
	other := putAgentBudget(t, ds, "capped", 400)
	_, err = ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentOverride, other, substrate.PatchInput{Properties: map[string]any{
		"agent": map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kindAgent, spendPackage+"/zero")},
	}})
	if !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("moving an override onto an agent that has one = %v, want a conflict", err)
	}

	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentOverride, bare.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	putAgentBudget(t, ds, "zero", 300)
}

// Two creates of an override of one agent at once: writes to a repository
// take one lock, so one lands and the other meets the first.
func TestTwoOverridesOfOneAgentAtOnceLandOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openSpendDataset(t)
	errs := make(chan error, 2)
	for _, cents := range []int{100, 200} {
		go func() {
			_, err := ds.Put(ctx, substrate.ActorPerson, agentBudgetInput("open", map[string]any{"spendCentsPerDay": cents}))
			errs <- err
		}()
	}
	landed, conflicts := 0, 0
	for range 2 {
		switch err := <-errs; {
		case err == nil:
			landed++
		case errors.Is(err, substrate.ErrConflict):
			conflicts++
		default:
			t.Fatalf("a create racing another: %v", err)
		}
	}
	if landed != 1 || conflicts != 1 {
		t.Fatalf("landed %d and conflicted %d, want one of each", landed, conflicts)
	}
}

// An agent of the repository's own namespace is named by the override in
// either spelling of `~`, the repository's full name included, and the
// override holds the agent the engine runs (decision 0259).
func TestAnOwnersBudgetNamesALocalAgentByEitherSpelling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openSpendDataset(t)
	pkg := ds.name() + "/budgeted"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "penny", map[string]any{
			"description": "penny under test", "prompt": "You are penny.",
			"provider": "pricedllm", "model": "open",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	rec, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride,
		Properties: map[string]any{
			"agent":            map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kindAgent, pkg+"/penny")},
			"spendCentsPerDay": 0,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("spend cap reached: agent ~/budgeted/penny spent 0 of its 0 cents in the last 24 hours (%s %s)",
		vocabulary.KindLLMAgentOverride, rec.ID)
	_, err = ds.CallAgent(ctx, "~/budgeted/penny", "go")
	if !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
		t.Fatalf("a local agent under an override written with the full name: %v, want %q", err, want)
	}
	_, err = ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride,
		Properties: map[string]any{
			"agent":            map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kindAgent, "~/budgeted/penny")},
			"spendCentsPerDay": 500,
		},
	})
	if !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("a second override spelled ~ = %v, want a conflict with the full-name one", err)
	}
}

// A capped agent stops after its cap: the trigger reads held with the cap's
// reason, the cursor stays on the change still owed, nothing parks, no run
// row is written, the hold is logged once, and raising the cap delivers the
// change at the next pass (#880).
func TestASpendCapHoldsAnAgentTriggerUntilTheCapIsRaised(t *testing.T) {
	t.Parallel()
	var logs syncBuffer
	ds, fake := openSpendDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	trigger := putSpendTrigger(t, ds, "capped")
	fake.script("capped", fakeTurn{content: "one"}, fakeTurn{content: "two"}, fakeTurn{content: "three"})

	// 100 cents a run: the second is admitted at 100 of 150.
	for _, id := range []string{fid("w1"), fid("w2")} {
		putSpendWidget(t, ds, id)
		spendPass(t, ds)
	}
	if n := threadCountOf(t, ds, spendPackage+"/capped"); n != 2 {
		t.Fatalf("threads before the cap: %d, want 2", n)
	}

	// At 200 of 150 the third delivery is held, pass after pass.
	owed := putSpendWidget(t, ds, fid("w3"))
	spendPass(t, ds)
	spendPass(t, ds)
	if n := threadCountOf(t, ds, spendPackage+"/capped"); n != 2 {
		t.Fatalf("a held trigger ran: %d threads", n)
	}
	if n := len(fake.requestsOf("capped")); n != 2 {
		t.Fatalf("model calls: %d, want 2", n)
	}
	st := spendStatusOf(t, ds, trigger)
	if want := heldAt("capped", 200, 150); withoutEnd(st.Held) != want {
		t.Fatalf("held %q, want %q", st.Held, want)
	}
	if st.Parked != 0 || st.InFlight != 0 {
		t.Fatalf("a hold parked or claimed: %+v", st)
	}
	if cursor := spendCursorOf(t, ds, trigger); cursor >= owed {
		t.Fatalf("the cursor %d moved past the held change %d", cursor, owed)
	}
	if runs := spendRunsOf(t, ds, trigger); runs != 2 {
		t.Fatalf("run rows: %d, want 2; a hold writes none", runs)
	}
	if n := strings.Count(logs.String(), "held at a spend cap"); n != 1 {
		t.Fatalf("the hold logged %d times over two passes, want once", n)
	}

	// Raised to 500, the held change is delivered at the next pass.
	applySpendPackage(t, ds, 500)
	spendPass(t, ds)
	if n := threadCountOf(t, ds, spendPackage+"/capped"); n != 3 {
		t.Fatalf("threads after raising the cap: %d, want 3", n)
	}
	if st := spendStatusOf(t, ds, trigger); st.Held != "" || st.Parked != 0 {
		t.Fatalf("after raising the cap: %+v", st)
	}
	if cursor := spendCursorOf(t, ds, trigger); cursor < owed {
		t.Fatalf("the cursor %d stayed before the delivered change %d", cursor, owed)
	}
	if !strings.Contains(logs.String(), "under its spend cap again") {
		t.Fatal("the resume was not logged")
	}
}

// A zero cap holds every run: a call, a chat, a hand's wake and a trigger
// delivery, before any model call and before any thread opens.
func TestAZeroSpendCapHoldsEveryRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	want := heldAt("zero", 0, 0)
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, substrate.ErrSpendCap) || !errors.Is(err, substrate.ErrGuard) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
			t.Fatalf("%s at a zero cap: %v", what, err)
		}
	}
	_, err := ds.CallAgent(ctx, spendPackage+"/zero", "hello")
	refused("a call", err)
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, spendPackage+"/zero", substrate.ChatInput{Message: "hello"}, nil)
	refused("a chat", err)

	trigger := putSpendTrigger(t, ds, "zero")
	putSpendWidget(t, ds, fid("w1"))
	_, err = ds.WakeTrigger(ctx, trigger)
	refused("a wake", err)
	spendPass(t, ds)
	if st := spendStatusOf(t, ds, trigger); st.Held != want || st.Parked != 0 {
		t.Fatalf("status at a zero cap: %+v", st)
	}
	if n := threadCountOf(t, ds, spendPackage+"/zero"); n != 0 {
		t.Fatalf("threads at a zero cap: %d", n)
	}
	if n := len(fake.requestsOf("zero")); n != 0 {
		t.Fatalf("model calls at a zero cap: %d", n)
	}
}

// The repository's setting caps every agent's runs together, an agent under
// its own cap included; a hand's entry reads a raised value at once; and a
// value that is not a whole number holds every run, saying why.
func TestARepositorySpendCapHoldsEveryAgent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	fake.script("open", fakeTurn{content: "one"}, fakeTurn{content: "two"})
	setCap := func(value, typ string) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: kindSetting, ID: spendSettingID,
			Properties: map[string]any{"value": value, "type": typ},
		}); err != nil {
			t.Fatalf("put the repository cap %q: %v", value, err)
		}
	}
	setCap("50", "int")
	if _, err := ds.CallAgent(ctx, spendPackage+"/open", "go"); err != nil {
		t.Fatalf("a call under the repository cap: %v", err)
	}
	want := "spend cap reached: the repository spent 100 of its 50 cents in the last 24 hours (setting substrate.reamde.dev/llm/spendCentsPerDay)"
	for _, agent := range []string{"open", "capped"} {
		_, err := ds.CallAgent(ctx, spendPackage+"/"+agent, "go")
		if !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
			t.Fatalf("%s at the repository cap: %v", agent, err)
		}
	}
	setCap("1000", "int")
	if _, err := ds.CallAgent(ctx, spendPackage+"/open", "go"); err != nil {
		t.Fatalf("a call after raising the repository cap: %v", err)
	}

	// A row written before the write refused a bad value still holds every
	// run, and says why.
	if _, err := ds.db.ExecContext(ctx, `
		UPDATE records SET props = jsonb_set(props, '{value}', '"lots"') WHERE kind = $1 AND id = $2`,
		kindSetting, spendSettingID); err != nil {
		t.Fatal(err)
	}
	_, err := ds.CallAgent(ctx, spendPackage+"/open", "go")
	if !errors.Is(err, substrate.ErrSpendCap) || !strings.Contains(err.Error(), `spend cap unreadable: setting substrate.reamde.dev/llm/spendCentsPerDay holds "lots"`) {
		t.Fatalf("a call under an unreadable repository cap: %v", err)
	}
}

// The repository cap is held to what the engine reads it as, on put and on
// patch: type int and a whole number of cents from 0 to 2^53-1. An empty
// value is no cap and is admitted.
func TestARepositorySpendCapRefusesAValueItCouldNotRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openSpendDataset(t)
	put := func(props map[string]any) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kindSetting, ID: spendSettingID, Properties: props})
		return err
	}
	for _, props := range []map[string]any{
		{"value": "-1", "type": "int"},
		{"value": "9007199254740992", "type": "int"},
		{"value": "500", "type": "string"},
		{"value": "lots", "type": "string"},
		{"value": "500"},
	} {
		if err := put(props); !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), spendSettingID) {
			t.Errorf("put %v: %v, want a validation error naming the setting", props, err)
		}
	}
	if err := put(map[string]any{"value": "", "type": "int"}); err != nil {
		t.Fatalf("an empty cap: %v", err)
	}
	if err := put(map[string]any{"value": "9007199254740991", "type": "int"}); err != nil {
		t.Fatalf("the largest cap: %v", err)
	}
	for _, props := range []map[string]any{{"value": "-1"}, {"value": "1.5"}, {"type": "string"}} {
		_, err := ds.Patch(ctx, substrate.ActorPerson, kindSetting, spendSettingID, substrate.PatchInput{Properties: props})
		if !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("patch %v: %v, want a validation error", props, err)
		}
	}
	// A setting under another id keeps the ordinary int rule.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: "spend.test.dev/spend/offset", Properties: map[string]any{"value": "-1", "type": "int"},
	}); err != nil {
		t.Fatalf("another int setting at -1: %v", err)
	}
}

// A run still in flight counts: its charges are not on any settled thread
// yet, and two admissions made while it runs past the cap are both refused.
// Once it settles, the thread row carries the whole cost.
func TestASpendCapCountsARunStillInFlight(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	trigger := putSpendTrigger(t, ds, "capped")
	arrived, release := make(chan struct{}), make(chan struct{})
	// A failure below must not leave the fake's handler blocked: the server's
	// own cleanup, registered earlier and so run later, waits for it.
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	fake.script("capped",
		// 20 prompt tokens: 200 cents, charged when the turn returns. The
		// tool does not exist, so the model reads an error and goes on.
		fakeTurn{calls: []fakeCall{{"lookup", `{}`}}, promptTokens: 20},
		fakeTurn{content: "done", arrived: arrived, release: release},
	)
	first := make(chan error, 1)
	go func() {
		_, err := ds.CallAgent(ctx, spendPackage+"/capped", "first")
		first <- err
	}()
	select {
	case <-arrived:
	case <-time.After(30 * time.Second):
		t.Fatal("the first run never reached its second turn")
	}

	want := heldAt("capped", 200, 150)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = ds.CallAgent(ctx, spendPackage+"/capped", "second") })
	}
	wg.Wait()
	for i, err := range errs {
		if !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
			t.Errorf("admission %d while the first run is in flight: %v", i, err)
		}
	}
	putSpendWidget(t, ds, fid("w1"))
	spendPass(t, ds)
	if st := spendStatusOf(t, ds, trigger); withoutEnd(st.Held) != want {
		t.Fatalf("held %q while the first run is in flight, want %q", st.Held, want)
	}

	unblock()
	if err := <-first; err != nil {
		t.Fatalf("the first run: %v", err)
	}
	// A pass reads the settled sum again: the thread row's 300 cents, counted
	// once.
	spendPass(t, ds)
	if st := spendStatusOf(t, ds, trigger); withoutEnd(st.Held) != heldAt("capped", 300, 150) {
		t.Fatalf("held %q after the first run settled", st.Held)
	}
	if n := threadCountOf(t, ds, spendPackage+"/capped"); n != 1 {
		t.Fatalf("threads: %d, want 1", n)
	}
}

// A model the provider row has no price for spends 0 against a cap, so a
// cap of one cent never holds it.
func TestAnUnpricedModelSpendsNothingAgainstACap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	fake.script("free", fakeTurn{content: "one"}, fakeTurn{content: "two"}, fakeTurn{content: "three"})
	for i := range 3 {
		res, err := ds.CallAgent(ctx, spendPackage+"/unpriced", "go")
		if err != nil {
			t.Fatalf("unpriced run %d: %v", i, err)
		}
		if res.CostUSD != 0 || res.TotalTokens == 0 {
			t.Fatalf("unpriced run %d: cost %v over %d tokens", i, res.CostUSD, res.TotalTokens)
		}
	}
	ag, err := ds.registry().ResolveAgent(spendPackage + "/unpriced")
	if err != nil {
		t.Fatal(err)
	}
	ds.spend.expire()
	if held, err := ds.spendHold(ctx, ag, ""); err != nil || held.text != "" {
		t.Fatalf("an unpriced agent reads held %q (%v)", held.text, err)
	}
}

// The snapshot is over root threads by the hours that cost something. One
// from before the hours were kept counts its whole cost when it last finished:
// one that finished before the window counts nothing, a running one nothing
// yet, and a sub-agent's thread is already on its root's.
func TestSpendSumsRootThreadsByTheHour(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openSpendDataset(t)
	clock := &TestClock{}
	ds.spend.now = clock.Now
	now := nowUTC()
	ago := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339Nano) }
	hour := func(d time.Duration, usd float64) map[string]any {
		return map[string]any{"hour": now.Add(-d).Truncate(time.Hour).Format(time.RFC3339), "costUSD": usd}
	}
	put := func(id, agent string, props map[string]any) {
		t.Helper()
		props["agent"] = spendPackage + "/" + agent
		props["provider"], props["model"] = "pricedllm", agent
		for name, value := range map[string]any{"mode": "call", "agentDepth": 0, "status": threadOK} {
			if _, ok := props[name]; !ok {
				props[name] = value
			}
		}
		// The loop owns the parent link that keeps a child's spend on its root.
		if err := ds.runRecordTx(ctx, substrate.ActorPerson, exemptConversation, func(tx *txn) error {
			_, err := tx.put(substrate.PutInput{Kind: typeThread, ID: id, Properties: props})
			return err
		}); err != nil {
			t.Fatalf("put thread %s: %v", id, err)
		}
	}
	// before drops the hours the put stamped, as on a thread that has spent
	// nothing since they are kept.
	before := func(id string) {
		t.Helper()
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
			_, err := tx.patch(eref{Kind: typeThread, ID: id}, substrate.PatchInput{Properties: map[string]any{propThreadHourlyCost: nil}})
			return err
		}); err != nil {
			t.Fatalf("drop the hours of thread %s: %v", id, err)
		}
	}
	hours := func(id string, stored ...any) {
		t.Helper()
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
			_, err := tx.patch(eref{Kind: typeThread, ID: id}, substrate.PatchInput{Properties: map[string]any{propThreadHourlyCost: stored}})
			return err
		}); err != nil {
			t.Fatalf("write the hours of thread %s: %v", id, err)
		}
	}
	put("t-long", "open", map[string]any{"startedAt": ago(48 * time.Hour), "finishedAt": ago(time.Hour), "costUSD": 9.0})
	hours("t-long", hour(30*time.Hour, 6), hour(3*time.Hour, 1), hour(time.Hour, 2))
	put("t-before", "open", map[string]any{"startedAt": ago(48 * time.Hour), "finishedAt": ago(2 * time.Hour), "costUSD": 4.0})
	before("t-before")
	put("t-old", "open", map[string]any{"startedAt": ago(30 * time.Hour), "finishedAt": ago(26 * time.Hour), "costUSD": 5.0})
	before("t-old")
	put("t-running", "open", map[string]any{"startedAt": ago(time.Hour), "costUSD": 7.0, "status": threadRunning})
	before("t-running")
	put("t-child", "capped", map[string]any{
		"startedAt": ago(time.Hour), "finishedAt": ago(time.Hour), "costUSD": 3.0,
		"agentDepth": 1, "mode": agentModeSubagent, "parent": "t-long",
	})
	if got := threadProps(t, ds, "t-child")[propThreadHourlyCost]; got != nil {
		t.Errorf("a sub-agent's thread keeps the hours of its cost: %v", got)
	}
	put("t-capped", "capped", map[string]any{"startedAt": ago(2 * time.Hour), "finishedAt": ago(time.Hour), "costUSD": 0.5})

	sums, err := ds.querySpendSums(ctx)
	if err != nil {
		t.Fatal(err)
	}
	near := func(got hourlySpend, want float64) bool { return math.Abs(got.at(now)-want) < 1e-9 }
	if got := sums.byAgent[spendPackage+"/open"]; !near(got, 7) {
		t.Errorf("open spent %v, want the 3 of t-long's last hours and the 4 of t-before", got)
	}
	if got := sums.byAgent[spendPackage+"/capped"]; !near(got, 0.5) {
		t.Errorf("capped spent %v, want 0.5: its root thread and not the sub-agent's", got)
	}
	if !near(sums.all, 7.5) {
		t.Errorf("the repository spent %v, want 7.5", sums.all)
	}
	// The snapshot keeps each thread's cost, so the ledger can tell which of
	// the runs it holds the snapshot was read before.
	if sums.threads["t-long"] != 9 || sums.threads["t-capped"] != 0.5 {
		t.Errorf("snapshot threads %+v, want t-long at 9 and t-capped at 0.5", sums.threads)
	}

	// An hour counts until its end is a day old, and nothing may have written
	// its thread for longer than a day by then.
	put("t-late", "open", map[string]any{"startedAt": ago(time.Hour), "finishedAt": ago(0), "costUSD": 2.0})
	hours("t-late", hour(-30*time.Minute, 2))
	clock.Advance(spendWindow + 30*time.Minute)
	if sums, err = ds.querySpendSums(ctx); err != nil {
		t.Fatal(err)
	}
	now = clock.Now()
	if got := sums.byAgent[spendPackage+"/open"]; !near(got, 2) {
		t.Errorf("a day and half an hour later open spent %v, want the 2 of t-late's hour", got)
	}
}

// Every write that raises a root thread's cost says which hour it spent in,
// and the hours that left the window go.
func TestAThreadKeepsWhatEachHourCost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	// A minute into an hour a day and an hour ago, so the last turn is one of
	// the hour the test runs in.
	begin := nowUTC().Truncate(time.Hour).Add(-25 * time.Hour)
	clock := &TestClock{}
	clock.Advance(time.Until(begin.Add(time.Minute)))
	ds.spend.now = clock.Now
	open := spendPackage + "/open"
	fake.script("open", fakeTurn{content: "one"}, fakeTurn{content: "two", promptTokens: 20}, fakeTurn{content: "three"}, fakeTurn{content: "four"})
	thread := ""
	say := func(want ...any) {
		t.Helper()
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, open, substrate.ChatInput{Thread: thread, Message: "go"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		thread = res.Thread
		if got := threadProps(t, ds, thread)[propThreadHourlyCost]; !jsonEqual(got, want) {
			t.Fatalf("hourly cost %v, want %v", got, want)
		}
	}
	hour := func(after int, usd float64) map[string]any {
		return map[string]any{"hour": begin.Add(time.Duration(after) * time.Hour).Format(time.RFC3339), "costUSD": usd}
	}
	say(hour(0, 1))
	say(hour(0, 3))
	clock.Advance(3 * time.Hour)
	say(hour(0, 3), hour(3, 1))
	clock.Advance(22 * time.Hour)
	say(hour(3, 1), hour(25, 1))
	if got := spentOf(t, ds, "open", true); got != 200 {
		t.Fatalf("spent %d cents, want the 200 of the two hours inside the window", got)
	}
	// Who watches the thread hears of the hours beside the cost.
	changes, err := ds.Changes(ctx, 0, substrate.ChangeFilter{Kinds: []string{typeThread}}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	costs := 0
	for _, c := range changes {
		names, _ := c.Payload["properties"].([]any)
		if cost := slices.Contains(names, any("costUSD")); cost != slices.Contains(names, any(propThreadHourlyCost)) {
			t.Errorf("change %d names %v", c.Seq, names)
		} else if cost {
			costs++
		}
	}
	if costs != 4 {
		t.Errorf("%d changes name the cost, want one of each turn", costs)
	}
}

// A chat from before the hours were kept counts its whole cost when it last
// finished. Its first write since keeps that, also one that costs nothing and
// moves the finish: otherwise what it cost days ago would count as today's.
func TestAnOldChatCountsItsCostWhenItSpentIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	turn := func(ds *dataset, thread string) error {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, spendPackage+"/open", substrate.ChatInput{Thread: thread, Message: "go"}, nil)
		return err
	}
	for name, first := range map[string]struct {
		usd   float64
		write func(ds *dataset, fake *fakeLLM, thread string) error
	}{
		"a turn": {1, func(ds *dataset, fake *fakeLLM, thread string) error {
			fake.script("open", fakeTurn{content: "today"})
			return turn(ds, thread)
		}},
		"a turn that fails": {0, func(ds *dataset, fake *fakeLLM, thread string) error {
			fake.script("open", fakeTurn{status: 400})
			if turn(ds, thread) == nil {
				return errors.New("the turn did not fail")
			}
			return nil
		}},
		"a stop": {0, func(ds *dataset, _ *fakeLLM, thread string) error {
			_, err := ds.stopIdleThread(ctx, substrate.ActorPerson, thread)
			return err
		}},
		"the end of a run that a restart lost": {0, func(ds *dataset, _ *fakeLLM, thread string) error {
			if _, err := ds.db.ExecContext(ctx, `
				UPDATE records SET props = props || jsonb_build_object('status', $3::text) WHERE kind = $1 AND id = $2`,
				typeThread, thread, threadRunning); err != nil {
				return err
			}
			return ds.settleInterruptedThreads(ctx)
		}},
	} {
		for ago, counts := range map[time.Duration]float64{2 * time.Hour: 6, 30 * time.Hour: 0} {
			t.Run(fmt.Sprintf("%s, %.0f hours later", name, ago.Hours()), func(t *testing.T) {
				t.Parallel()
				ds, fake := openSpendDataset(t)
				clock := &testClock{now: nowUTC()}
				ds.spend.now = clock.Now
				fake.script("open", fakeTurn{content: "long ago", promptTokens: 60})
				chat, err := ds.ChatAgent(ctx, substrate.ActorPerson, spendPackage+"/open", substrate.ChatInput{Message: "hi"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				ended := clock.Now().Add(-ago)
				if _, err := ds.db.ExecContext(ctx, `
					UPDATE records SET props = props - $3::text || jsonb_build_object('finishedAt', $4::text) WHERE kind = $1 AND id = $2`,
					typeThread, chat.Thread, propThreadHourlyCost, ended.Format(time.RFC3339Nano)); err != nil {
					t.Fatal(err)
				}
				if err := first.write(ds, fake, chat.Thread); err != nil {
					t.Fatal(err)
				}
				want := []any{}
				for _, spent := range []struct {
					at  time.Time
					usd float64
				}{{ended, counts}, {clock.Now(), first.usd}} {
					if spent.usd > 0 {
						want = append(want, map[string]any{"hour": spent.at.Truncate(time.Hour).Format(time.RFC3339), "costUSD": spent.usd})
					}
				}
				if got := threadProps(t, ds, chat.Thread)[propThreadHourlyCost]; !jsonEqual(got, want) {
					t.Errorf("hourly cost %v, want %v", got, want)
				}
				if got := spentOf(t, ds, "open", true); got != int64(100*(counts+first.usd)) {
					t.Errorf("spent %d cents, want %v", got, 100*(counts+first.usd))
				}
			})
		}
	}
}

// A kind move carries a thread as it is: what each hour cost, and what its
// next run waits for.
func TestAMovedThreadKeepsWhatItSaysOfItsRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openSpendDataset(t)
	ended := nowUTC().Truncate(time.Hour).AddDate(0, -2, 0)
	carried := map[string]any{
		propThreadHourlyCost: []any{map[string]any{"hour": ended.Format(time.RFC3339), "costUSD": 2.0}},
		propThreadPaused:     map[string]any{"limitKind": substrate.LimitAgentCap, "reason": "spend cap reached"},
		propThreadUnread:     ended.Format(time.RFC3339Nano),
	}
	props := map[string]any{
		"agent": spendPackage + "/open", "provider": "pricedllm", "model": "open", "mode": agentModeChat, "agentDepth": 0,
		"status": threadOverBudget, "startedAt": ended.Format(time.RFC3339Nano), "finishedAt": ended.Format(time.RFC3339Nano), "costUSD": 5.0,
	}
	maps.Copy(props, carried)
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		tx.movingRecords, tx.movedFrom, tx.idAdmitted = true, "moves.example.com/old/thread", true
		_, err := tx.put(substrate.PutInput{Kind: typeThread, ID: "t-moved", Properties: props})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got := threadProps(t, ds, "t-moved")
	for name, want := range carried {
		if !jsonEqual(got[name], want) {
			t.Errorf("%s = %v, want %v", name, got[name], want)
		}
	}
}

// Where both caps hold a run, it can start once the later of them ends, so
// that is the one the person is told of.
func TestARunAtBothCapsIsToldOfTheOneThatEndsLast(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		agentCents      int
		repositoryCents string
		// spent is the agent that spent a dollar in each hour.
		spent []string
		want  string
	}{
		{100, "100", []string{"capped", "open"}, substrate.LimitRepositoryCap},
		{50, "150", []string{"capped", "capped"}, substrate.LimitAgentCap},
	} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			ds, _ := openSpendDataset(t)
			applySpendPackage(t, ds, tc.agentCents)
			putRepositoryCap(t, ds, tc.repositoryCents)
			begin := nowUTC().Truncate(time.Hour)
			clock := &testClock{now: begin}
			ds.spend.now = clock.Now
			for i, agent := range tc.spent {
				clock.Set(begin.Add(time.Duration(i) * time.Hour))
				run := ds.spend.open(spendPackage+"/"+agent, fmt.Sprintf("t-%d", i))
				ds.spend.charge(run, 1)
				ds.spend.finish(run)
			}
			ag, err := ds.registry().ResolveAgent(spendPackage + "/capped")
			if err != nil {
				t.Fatal(err)
			}
			want := substrate.AllowanceLimit{LimitKind: tc.want, RetryAt: hourLeaves(spendHour(clock.Now())).Format(time.RFC3339)}
			if hold, err := ds.personSpendHold(ctx, ag); err != nil || hold.limit != want {
				t.Fatalf("held at %+v (%q, %v), want %+v", hold.limit, hold.text, err, want)
			}
		})
	}
}

// spentOf reads what one agent of spendPackage spent in the window, in
// cents; fresh drops the cached snapshot first, as a dispatcher pass does.
func spentOf(t *testing.T, ds *dataset, agent string, fresh bool) int64 {
	t.Helper()
	if fresh {
		ds.spend.expire()
	}
	ag, err := ds.registry().ResolveAgent(spendPackage + "/" + agent)
	if err != nil {
		t.Fatal(err)
	}
	spent, _, err := ds.spendOf(context.Background(), ag)
	if err != nil {
		t.Fatal(err)
	}
	return spentCents(spent.at(ds.spend.clock()))
}

// panicOnSecond panics on its second completion: a loop that dies after one
// charged turn.
type panicOnSecond struct {
	llm.Client
	calls int
}

func (p *panicOnSecond) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	p.calls++
	if p.calls == 2 {
		panic("the second completion panics")
	}
	return p.Client.Complete(ctx, req, onDelta)
}

// A run whose settle never committed keeps its charges counted: no row will
// ever carry them. A context that ends (a stop) fails the settle, a panic
// skips it, and a thread deleted mid-run takes a settle that writes nothing.
// Each of the three charged 200 cents before it ended, and each stays
// counted after a fresh snapshot.
func TestASpendCapCountsARunWhoseSettleNeverCommitted(t *testing.T) {
	t.Parallel()
	ds, fake := openSpendDataset(t)
	open := spendPackage + "/open"
	// 20 prompt tokens: 200 cents. The tool does not exist, so the loop goes
	// on to a second turn.
	charged := fakeTurn{calls: []fakeCall{{"lookup", `{}`}}, promptTokens: 20}

	// A stop: the context ends while the second turn is out.
	arrived, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	fake.script("open", charged, fakeTurn{content: "never", arrived: arrived, release: release})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := ds.CallAgent(ctx, open, "go")
		done <- err
	}()
	select {
	case <-arrived:
	case <-time.After(30 * time.Second):
		t.Fatal("the run never reached its second turn")
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a run whose context ended settled")
	}
	unblock()
	if got := spentOf(t, ds, "open", true); got != 200 {
		t.Fatalf("after a stop: %d cents, want 200", got)
	}

	// A panic: the second completion never returns.
	ds.mu.Lock()
	ds.wrapLLMClient = func(_ llm.Wire, c llm.Client) llm.Client { return &panicOnSecond{Client: c} }
	ds.mu.Unlock()
	fake.script("open", charged)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the loop did not panic")
			}
		}()
		_, _ = ds.CallAgent(context.Background(), open, "go")
	}()
	ds.mu.Lock()
	ds.wrapLLMClient = nil
	ds.mu.Unlock()
	if got := spentOf(t, ds, "open", true); got != 400 {
		t.Fatalf("after a panic: %d cents, want 400", got)
	}

	// A deleted thread: the continuation's settle finds a tombstone and
	// writes nothing. The thread's first turn (100 cents) is on its row,
	// which a tombstone keeps counted; the continuation's 200 are on none.
	fake.script("open", fakeTurn{content: "first"})
	first, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, open, substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	arrived2, release2 := make(chan struct{}), make(chan struct{})
	unblock2 := sync.OnceFunc(func() { close(release2) })
	t.Cleanup(unblock2)
	fake.script("open", fakeTurn{content: "second", arrived: arrived2, release: release2, promptTokens: 20})
	go func() {
		_, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, open, substrate.ChatInput{Thread: first.Thread, Message: "more"}, nil)
		done <- err
	}()
	<-arrived2
	if _, err := ds.Delete(context.Background(), substrate.ActorPerson, typeThread, first.Thread, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	unblock2()
	if err := <-done; err != nil {
		t.Fatalf("the turn on a deleted thread: %v", err)
	}
	if got := spentOf(t, ds, "open", true); got != 700 {
		t.Fatalf("after a settle that wrote nothing: %d cents, want 700", got)
	}
	// A background job's end finds the same, and must not say it wrote.
	rolled := true
	if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) (err error) {
		_, rolled, err = tx.rollJobSpend(first.Thread, &agentTally{cost: 1})
		return err
	}); err != nil || rolled {
		t.Fatalf("a job's cost on a deleted thread: written %v, %v", rolled, err)
	}
}

// Between a settle's commit and the run leaving the running state, a fresh
// snapshot already holds the thread: the run counts once, not twice.
func TestASpendCapCountsARunOnceBetweenItsCommitAndItsEnd(t *testing.T) {
	t.Parallel()
	ds, fake := openSpendDataset(t)
	fake.script("open", fakeTurn{content: "one"})
	var between int64
	ds.spend.finishing = func(*spendRun) { between = spentOf(t, ds, "open", true) }
	if _, err := ds.CallAgent(context.Background(), spendPackage+"/open", "go"); err != nil {
		t.Fatal(err)
	}
	ds.spend.finishing = nil
	if between != 100 {
		t.Fatalf("between the commit and the end: %d cents, want 100", between)
	}
	if got := spentOf(t, ds, "open", false); got != 100 {
		t.Fatalf("after the end, on the same snapshot: %d cents, want 100", got)
	}
}

// A continued chat counts what its new turn spends, never what the chat cost
// before the window: an admission right after the settle reads the same on the
// snapshot read before it and on a fresh one.
func TestASpendCapCountsOnlyTheNewTurnOfAnOldChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	capped := spendPackage + "/capped"
	fake.script("capped", fakeTurn{content: "long ago", promptTokens: 60}, fakeTurn{content: "today"}, fakeTurn{content: "and once more"})
	clock := &TestClock{}
	clock.Advance(-30 * time.Hour)
	ds.spend.now = clock.Now
	first, err := ds.ChatAgent(ctx, substrate.ActorPerson, capped, substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := spentOf(t, ds, "capped", true); got != 600 {
		t.Fatalf("after the first turn: %d cents, want 600", got)
	}
	clock.Advance(30 * time.Hour)
	if got := spentOf(t, ds, "capped", true); got != 0 {
		t.Fatalf("before the continuation: %d cents, want 0", got)
	}

	// Between the continuation's settle and its loop's return, a check on the
	// snapshot read before it already sees the turn.
	var between int64 = -1
	ds.spend.finishing = func(*spendRun) { between = spentOf(t, ds, "capped", false) }
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, capped, substrate.ChatInput{Thread: first.Thread, Message: "again"}, nil); err != nil {
		t.Fatalf("the continuation, admitted at 0 of 150: %v", err)
	}
	ds.spend.finishing = nil
	if between != 100 {
		t.Fatalf("between the settle and the loop's return, on the cached snapshot: %d cents, want 100", between)
	}
	if got := spentOf(t, ds, "capped", true); got != 100 {
		t.Fatalf("on a fresh snapshot: %d cents, want 100", got)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, capped, substrate.ChatInput{Thread: first.Thread, Message: "again"}, nil); err != nil {
		t.Fatalf("a turn admitted at 100 of 150: %v", err)
	}
	want := heldAt("capped", 200, 150)
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, capped, substrate.ChatInput{Thread: first.Thread, Message: "and again"}, nil)
	if !errors.Is(err, substrate.ErrSpendCap) || !strings.HasSuffix(withoutEnd(err.Error()), want) {
		t.Fatalf("an admission right after the settle: %v, want %q", err, want)
	}
	if usd := anyFloat2(threadProps(t, ds, first.Thread)["costUSD"]); usd != 8 {
		t.Fatalf("the thread's own cost is %v, want its three turns' 8", usd)
	}
}

// A cap lets runs through again once what it counted leaves the window, with
// no run in between to end and prune anything: a 50-cent repository cap
// admits a 100-cent run, holds the next, and 25 hours later admits again.
// Both a settled run and one whose settle never committed expire.
func TestASpendCapForgetsSpendThatLeftTheWindow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	clock := &TestClock{}
	ds.spend.now = clock.Now
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID, Properties: map[string]any{"value": "50", "type": "int"},
	}); err != nil {
		t.Fatal(err)
	}
	open := spendPackage + "/open"

	// A settled run of 100 cents, and a lost one of 200: its context ends
	// while its second turn is out.
	fake.script("open", fakeTurn{content: "one"})
	if _, err := ds.CallAgent(ctx, open, "go"); err != nil {
		t.Fatalf("a call under the cap: %v", err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	// Raised for the lost run only, so it is admitted; lowered again below.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID, Properties: map[string]any{"value": "1000", "type": "int"},
	}); err != nil {
		t.Fatal(err)
	}
	fake.script("open", fakeTurn{calls: []fakeCall{{"lookup", `{}`}}, promptTokens: 20},
		fakeTurn{content: "never", arrived: arrived, release: release})
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := ds.CallAgent(runCtx, open, "go")
		done <- err
	}()
	<-arrived
	cancel()
	<-done
	unblock()
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID, Properties: map[string]any{"value": "50", "type": "int"},
	}); err != nil {
		t.Fatal(err)
	}
	_, err := ds.CallAgent(ctx, open, "go")
	if !errors.Is(err, substrate.ErrSpendCap) || !strings.Contains(err.Error(), "the repository spent 300 of its 50 cents") {
		t.Fatalf("a call at the cap: %v", err)
	}

	// 25 hours on, nothing ran and nothing ended: both have left the window.
	clock.Advance(25 * time.Hour)
	if got := spentOf(t, ds, "open", false); got != 0 {
		t.Fatalf("25 hours later: %d cents, want 0", got)
	}
	fake.script("open", fakeTurn{content: "again"})
	if _, err := ds.CallAgent(ctx, open, "go"); err != nil {
		t.Fatalf("a call 25 hours later: %v", err)
	}
}

// GC keeps a tombstoned thread that spent inside the window: the row is the
// durable copy of what it cost. A continuation whose thread is deleted mid-run
// and collected keeps both the thread's earlier settled cost and the run's own
// lost charges counted, after the ledger's copy of the settle has aged out. A
// thread that spent only before the window is collected as before.
func TestGCKeepsAThreadThatSpentInsideTheSpendWindow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openSpendDataset(t)
	clock := &TestClock{}
	ds.spend.now = clock.Now
	open := spendPackage + "/open"

	fake.script("open", fakeTurn{content: "first"})
	first, err := ds.ChatAgent(ctx, substrate.ActorPerson, open, substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	fake.script("open", fakeTurn{content: "second", arrived: arrived, release: release, promptTokens: 20})
	done := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, open, substrate.ChatInput{Thread: first.Thread, Message: "more"}, nil)
		done <- err
	}()
	<-arrived
	if _, err := ds.Delete(ctx, substrate.ActorPerson, typeThread, first.Thread, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	unblock()
	if err := <-done; err != nil {
		t.Fatalf("the turn on a deleted thread: %v", err)
	}

	// An old thread, whose one turn ran 30 hours ago, is collectable.
	clock.Advance(-30 * time.Hour)
	fake.script("open", fakeTurn{content: "old"})
	old, err := ds.ChatAgent(ctx, substrate.ActorPerson, open, substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(30 * time.Hour)
	if _, err := ds.Delete(ctx, substrate.ActorPerson, typeThread, old.Thread, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}

	// Past the ledger's two minutes for a settled run, so only the row can
	// carry the first turn's cost.
	clock.Advance(3 * spendViewMaxAge)
	if _, err := ds.RunGC(ctx); err != nil {
		t.Fatal(err)
	}
	if row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: first.Thread}); err != nil || row == nil || row.DeletedAt == nil {
		t.Fatalf("the thread that spent in the window: %+v %v, want its tombstone kept", row, err)
	}
	if row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: old.Thread}); err != nil || row != nil {
		t.Fatalf("the thread that spent before the window: %+v %v, want it collected", row, err)
	}
	// 100 cents on the kept row, 200 lost by the continuation; the old
	// thread's 100 left the window with it.
	if got := spentOf(t, ds, "open", true); got != 300 {
		t.Fatalf("after GC, on a fresh snapshot: %d cents, want 300", got)
	}
}

// lostLeasePair opens two chat runs of open on one thread: a, whose lease
// expired, and b, which claimed the thread after it. Neither has run yet.
func lostLeasePair(t *testing.T) (ds *dataset, fake *fakeLLM, ca context.Context, a *agentLoop, cb context.Context, b *agentLoop) {
	t.Helper()
	ds, fake = openSpendDataset(t)
	ag, err := ds.registry().ResolveAgent(spendPackage + "/open")
	if err != nil {
		t.Fatal(err)
	}
	ca, a, err = ds.prepareAgentRun(context.Background(), ag, agentInvocation{mode: agentModeChat, user: "first"})
	if err != nil {
		t.Fatal(err)
	}
	a.leaseAt = nowUTC().Add(-time.Minute)
	if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(t *txn) error {
		_, err := t.patch(eref{Kind: typeThread, ID: a.threadID}, substrate.PatchInput{Properties: map[string]any{
			"leaseUntil": a.leaseAt.Format(time.RFC3339Nano),
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cb, b, err = ds.prepareAgentRun(context.Background(), ag, agentInvocation{mode: agentModeChat, threadID: a.threadID, user: "second"})
	if err != nil {
		t.Fatal(err)
	}
	return ds, fake, ca, a, cb, b
}

// A run that lost its lease puts its cost on the row of a thread another run
// holds, and the snapshot reads it there once the ledger has let go of it
// (#1051 review: the spend fell to nothing and a cap it had reached let runs
// through).
func TestASpendCapCountsALostLeaseSettleWhileAnotherRunHoldsTheThread(t *testing.T) {
	t.Parallel()
	ds, fake, ca, a, cb, b := lostLeasePair(t)
	fake.script("open", fakeTurn{content: "late", promptTokens: 20}, fakeTurn{content: "newer"})
	if _, err := a.run(ca); err != nil {
		t.Fatal(err)
	}
	if got := spentOf(t, ds, "open", true); got != 200 {
		t.Fatalf("spend after the late settle = %d cents, want 200", got)
	}
	if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID, Properties: map[string]any{"value": "150", "type": "int"},
	}); err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(spendPackage + "/open")
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2*spendViewMaxAge + time.Second)
	ds.spend.now = func() time.Time { return later }
	if got := spentOf(t, ds, "open", true); got != 200 {
		t.Errorf("spend two minutes on, the newer claim still running = %d cents, want 200", got)
	}
	if held, err := ds.spendHold(context.Background(), ag, ""); err != nil || held.text == "" {
		t.Errorf("the repository cap of 150 cents: hold %q (%v), want held", held.text, err)
	}
	if _, err := b.run(cb); err != nil {
		t.Fatal(err)
	}
	if got := spentOf(t, ds, "open", true); got != 300 {
		t.Errorf("spend after the newer claim settled = %d cents, want 300", got)
	}
}

// The charges of the run that claimed a thread add to what a run that lost
// its lease committed on it, never hide under it (#1051 review: the most
// either said counted, not both).
func TestASpendCapCountsTheNewerClaimsChargesOverALostLeaseSettle(t *testing.T) {
	t.Parallel()
	ds, fake, ca, a, cb, b := lostLeasePair(t)
	fake.script("open", fakeTurn{content: "late", promptTokens: 20}, fakeTurn{content: "newer"})
	// The terminal write fails, so the late cost lands through the settle
	// after a failed write.
	ds.agentRowWrite = func(context.Context, map[string]any) error { return errors.New("the reply write fails") }
	if _, err := a.run(ca); err == nil {
		t.Fatal("the late run: want its failed write")
	}
	ds.agentRowWrite = nil
	b.charge(&llm.Usage{PromptTokens: 10, CompletionTokens: 5})
	if got := spentOf(t, ds, "open", true); got != 300 {
		t.Errorf("200 cents committed late and 100 charged by the newer claim: spend = %d cents, want 300", got)
	}
	if _, err := b.run(cb); err != nil {
		t.Fatal(err)
	}
	if got := spentOf(t, ds, "open", true); got != 400 {
		t.Errorf("spend after the newer claim settled = %d cents, want 400", got)
	}
}
