package engine_test

import (
	"context"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	mailboxType = fnPackage + "/mailbox"
	mailType    = fnPackage + "/mail"
	receiptType = fnPackage + "/receipt"
)

// mailHand is the mailbox's own sync.
var mailHand = substrate.FunctionActor("widgets.test.dev", "widgets", "mail")

// newMailboxDataset declares a synced account that says when its newest item
// is from, the mail it brings, and the receipt of a delivery.
func newMailboxDataset(t *testing.T, opts ...engine.Option) (substrate.Dataset, *engine.TestClock) {
	t.Helper()
	clock := &engine.TestClock{}
	_, ds := newDataset(t, append([]engine.Option{engine.WithHealthFailingAfter(failingWindow), engine.WithTestHealthClock(clock.Now)}, opts...)...)
	props := syncProps()
	props["newestItemAt"] = map[string]any{"type": "datetime", "writer": []any{"function", "agent"}}
	ofMailbox := map[string]any{
		"account": map[string]any{"type": "reference", "kind": mailboxType, "required": true},
	}
	m := fnConnector(nil)
	m.Manifests = append(m.Manifests,
		vocabulary.KindManifest(fnPackage, map[string]any{"singular": "mailbox"}, map[string]any{
			"traits": []any{"substrate.reamde.dev/core/sync"}, "displayTemplate": "{name}", "properties": props,
		}),
		vocabulary.KindManifest(fnPackage, map[string]any{"singular": "mail"}, map[string]any{
			"traits": []any{"substrate.reamde.dev/core/temporal(point)"}, "properties": ofMailbox,
		}),
		vocabulary.KindManifest(fnPackage, map[string]any{"singular": "receipt"}, map[string]any{
			"traits": []any{"substrate.reamde.dev/core/temporal(point)"}, "properties": ofMailbox, "purpose": "internal",
		}))
	if err := enginetest.Install(context.Background(), ds, owner, m); err != nil {
		t.Fatalf("install the mailbox: %v", err)
	}
	return ds, clock
}

func putMailbox(t *testing.T, ds substrate.Dataset, id string) {
	t.Helper()
	mustPut(t, ds, mailHand, substrate.PutInput{Kind: mailboxType, ID: id, Properties: map[string]any{
		"name": id, "lastSyncedAt": time.Now().UTC().Format(time.RFC3339),
	}})
}

func putMail(t *testing.T, ds substrate.Dataset, actor substrate.Actor, mailbox string, at time.Time) {
	t.Helper()
	mustPut(t, ds, actor, substrate.PutInput{Kind: mailType, Properties: map[string]any{
		"account": mailbox, "at": at.UTC().Format(time.RFC3339Nano),
	}})
}

func mailboxStatus(t *testing.T, ds substrate.Dataset, id string) substrate.SyncStatus {
	t.Helper()
	statuses, err := ds.SyncStatuses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range statuses {
		if st.Kind == mailboxType && st.ID == id {
			return st
		}
	}
	t.Fatalf("no status of %s among %+v", id, statuses)
	return substrate.SyncStatus{}
}

// nextHealthPass runs a pass past the read's once-a-minute bound.
func nextHealthPass(t *testing.T, ds substrate.Dataset, clock *engine.TestClock) {
	t.Helper()
	clock.Advance(2 * time.Minute)
	process(t, ds)
}

func wantNewest(t *testing.T, ds substrate.Dataset, mailbox string, want time.Time) {
	t.Helper()
	got := mailboxStatus(t, ds, mailbox).NewestItemAt
	if got == nil || got.Sub(want).Abs() > time.Minute {
		t.Fatalf("newest item of %s = %v, want %s", mailbox, got, want)
	}
}

// TestAnAccountSaysWhenItsNewestItemIsFrom: the item's own time, whatever order
// the items come in; its arrival for one about the future; and for an account
// from before the property existed, what a pass looks up.
func TestAnAccountSaysWhenItsNewestItemIsFrom(t *testing.T) {
	t.Parallel()
	ds, clock := newMailboxDataset(t)
	now := time.Now()

	putMailbox(t, ds, "home")
	if got := mailboxStatus(t, ds, "home").NewestItemAt; got != nil {
		t.Fatalf("an account with no items names one from %s", got)
	}
	putMail(t, ds, mailHand, "home", now.Add(-48*time.Hour))
	putMail(t, ds, mailHand, "home", now.Add(-72*time.Hour))
	wantNewest(t, ds, "home", now.Add(-48*time.Hour))
	putMail(t, ds, mailHand, "home", now.Add(48*time.Hour))
	wantNewest(t, ds, "home", now)

	// A person's writes are not the sync's, so nothing says it until the pass.
	putMailbox(t, ds, "before")
	putMail(t, ds, owner, "before", now.Add(-30*time.Hour))
	putMail(t, ds, owner, "before", now.Add(-60*time.Hour))
	if got := mailboxStatus(t, ds, "before").NewestItemAt; got != nil {
		t.Fatalf("the newest item was said before the pass: %s", got)
	}
	// Its owner stopped this one: it brings nothing new, and still has items.
	putMailbox(t, ds, "stopped")
	putMail(t, ds, owner, "stopped", now.Add(-40*time.Hour))
	if _, err := ds.Patch(context.Background(), owner, mailboxType, "stopped",
		substrate.PatchInput{Properties: map[string]any{"syncPaused": true}}); err != nil {
		t.Fatal(err)
	}
	nextHealthPass(t, ds, clock)
	wantNewest(t, ds, "before", now.Add(-30*time.Hour))
	wantNewest(t, ds, "stopped", now.Add(-40*time.Hour))
}

// TestNoTriggerWaitsForTheLookUpOfANewestItem: a server's pass returns while
// the newest item of an account is looked up beside it, and the pass after it
// starts no second look-up.
func TestNoTriggerWaitsForTheLookUpOfANewestItem(t *testing.T) {
	t.Parallel()
	gate := engine.NewStatementGate("SELECT max(at) FROM (")
	ds, clock := newMailboxDataset(t, engine.WithTestQueryTracer(gate))
	at := time.Now().Add(-30 * time.Hour)
	putMailbox(t, ds, "before")
	putMail(t, ds, owner, "before", at)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for range 2 {
		clock.Advance(2 * time.Minute)
		if _, err := ds.DispatchTriggers(ctx); err != nil {
			t.Fatalf("a pass waited for the look-up: %v", err)
		}
		gate.Wait(ctx)
	}
	if n := gate.Held(); n != 1 {
		t.Fatalf("%d look-ups run, want one", n)
	}
	if got := mailboxStatus(t, ds, "before").NewestItemAt; got != nil {
		t.Fatalf("the newest item was said before it was looked up: %s", got)
	}
	gate.Open()
	for mailboxStatus(t, ds, "before").NewestItemAt == nil {
		if ctx.Err() != nil {
			t.Fatal("the look-up never ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
	wantNewest(t, ds, "before", at)
}

// TestWhatCountsAsAnItem: mail another package's function delivers does, and
// the receipt of a delivery, whose kind is internal, does not.
func TestWhatCountsAsAnItem(t *testing.T) {
	t.Parallel()
	ds, clock := newMailboxDataset(t)
	now := time.Now()
	putMailbox(t, ds, "home")
	putMail(t, ds, mailHand, "home", now.Add(-72*time.Hour))
	receive := func() {
		mustPut(t, ds, mailHand, substrate.PutInput{Kind: receiptType, Properties: map[string]any{
			"account": "home", "at": now.UTC().Format(time.RFC3339Nano),
		}})
	}
	receive()
	wantNewest(t, ds, "home", now.Add(-72*time.Hour))
	putMail(t, ds, substrate.FunctionActor("widgets.test.dev", "mailpush", "deliver"), "home", now.Add(-24*time.Hour))
	wantNewest(t, ds, "home", now.Add(-24*time.Hour))

	// The look-up of an account from before the property existed agrees.
	putMailbox(t, ds, "before")
	mustPut(t, ds, owner, substrate.PutInput{Kind: receiptType, Properties: map[string]any{
		"account": "before", "at": now.UTC().Format(time.RFC3339Nano),
	}})
	putMail(t, ds, owner, "before", now.Add(-50*time.Hour))
	nextHealthPass(t, ds, clock)
	wantNewest(t, ds, "before", now.Add(-50*time.Hour))
}

// TestASourceThatWentSilentHasAWarning: one that brought something every day
// and nothing for four has a warning, which ends when an item comes; one its
// owner resolved does not come back for the same silence; and a paused account
// is not expected to bring anything.
func TestASourceThatWentSilentHasAWarning(t *testing.T) {
	t.Parallel()
	ds, clock := newMailboxDataset(t)
	now := time.Now()
	daily := func(mailbox string, last int) {
		putMailbox(t, ds, mailbox)
		for day := last + 6; day >= last; day-- {
			putMail(t, ds, mailHand, mailbox, now.Add(-time.Duration(day)*24*time.Hour))
		}
	}
	daily("silent", 4)
	daily("lively", 1)
	daily("dismissed", 4)
	daily("paused", 4)
	// What a person put back, such as a restore's, counts before a warning opens.
	daily("restored", 4)
	putMail(t, ds, owner, "restored", now.Add(-2*time.Hour))
	putMailbox(t, ds, "unknown")
	putMail(t, ds, mailHand, "unknown", now.Add(-20*24*time.Hour))
	pause := func(on bool) {
		if _, err := ds.Patch(context.Background(), owner, mailboxType, "paused",
			substrate.PatchInput{Properties: map[string]any{"syncPaused": on}}); err != nil {
			t.Fatal(err)
		}
	}
	pause(true)

	quiet := func() map[string]bool {
		out := map[string]bool{}
		for _, id := range []string{"silent", "lively", "dismissed", "paused", "restored", "unknown"} {
			if mailboxStatus(t, ds, id).QuietSince != nil {
				out[id] = true
			}
		}
		return out
	}
	nextHealthPass(t, ds, clock)
	if got := quiet(); len(got) != 2 || !got["silent"] || !got["dismissed"] {
		t.Fatalf("quiet accounts = %v, want the two that went silent", got)
	}
	wantNewest(t, ds, "restored", now.Add(-2*time.Hour))

	alerts, err := ds.List(context.Background(), substrate.Query{Filter: substrate.Filter{Kinds: []string{alertKind}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range alerts.Records {
		if a.Properties["level"] != "warning" {
			t.Fatalf("alert %v is a %v, want a warning", a.Properties["key"], a.Properties["level"])
		}
		if a.Properties["key"] == "sync.quiet/"+mailboxType+"/dismissed" {
			if _, err := ds.Patch(context.Background(), owner, alertKind, a.ID,
				substrate.PatchInput{Properties: map[string]any{"state": "resolved"}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	putMail(t, ds, mailHand, "silent", now.Add(-time.Hour))
	nextHealthPass(t, ds, clock)
	if got := quiet(); len(got) != 0 {
		t.Fatalf("quiet accounts = %v, want none: one brought an item, the other was seen", got)
	}
	// Two more silent days are the same silence.
	clock.Advance(48 * time.Hour)
	process(t, ds)
	if got := quiet(); len(got) != 1 || !got["lively"] {
		t.Fatalf("quiet accounts = %v, want the lively one, silent for three days", got)
	}
}
