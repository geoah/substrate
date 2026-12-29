package providertest

import (
	"fmt"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Every shipped kind that binds `sync` declares `newestItemAt`: the trait
// cannot ask for it (decision 0923), and an account without it looks healthy
// however long ago its source stopped.
func TestEverySyncedAccountSaysWhenItsNewestItemIsFrom(t *testing.T) {
	bundles, err := filepath.Glob(providersDir + "/*/bundle.yaml")
	if err != nil {
		t.Fatalf("list the provider bundles: %v", err)
	}
	synced := 0
	for _, path := range bundles {
		dir := filepath.Dir(path)
		identity := providersAuthority + "/" + filepath.Base(dir)
		for _, ty := range bundleRegistry(t, dir).Kinds() {
			if ty.Package != identity || !ty.Implements(vocabulary.TraitSyncCore) {
				continue
			}
			synced++
			if p, ok := ty.Prop("newestItemAt"); !ok || p.Datatype != vocabulary.DatatypeDatetime {
				t.Errorf("%s binds sync and declares no newestItemAt datetime", ty.Identity)
			}
		}
	}
	if synced == 0 {
		t.Fatal("no shipped kind binds sync")
	}
}

// A function an agent reads a link with stores an item of an account and names
// no account among its writes. The item is stored, and the account says so.
func TestAFetchedLinkIsAnAccountsNewestItem(t *testing.T) {
	for pkg, c := range map[string]struct {
		fn, kind string
		props    map[string]any
	}{
		"github": {"githubfetchurl", "repository", map[string]any{"fullName": "acme/app"}},
		"google": {"googlefetchurl", "drivefile", map[string]any{"fileId": "file-1"}},
		"linear": {"linearfetchurl", "issue", nil},
	} {
		t.Run(pkg, func(t *testing.T) {
			t.Parallel()
			_, ds := newCoreDataset(t)
			install(t, ds, providersDir+"/"+pkg, nil)
			identity := providersAuthority + "/" + pkg
			mustPut(t, ds, substrate.PutInput{Kind: identity + "/account", ID: "acct", Properties: map[string]any{}})
			props := map[string]any{"account": "acct", "at": "2026-03-01T10:00:00Z"}
			maps.Copy(props, c.props)
			mustPutAs(t, ds, substrate.FunctionActor(providersAuthority, pkg, c.fn), substrate.PutInput{
				Kind: identity + "/" + c.kind, ID: "fetched", Properties: props,
			})
			if got := mustGet(t, ds, identity+"/account", "acct").Properties["newestItemAt"]; got != "2026-03-01T10:00:00Z" {
				t.Fatalf("newestItemAt = %v, want the fetched item's time", got)
			}
		})
	}
}

// Messages that the live events bundle stores move the account's newest item:
// the walk that meets them later finds nothing to change.
func TestSlackLiveMessagesAreNewestItems(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	now := time.Now().UTC().Truncate(time.Second)
	ts := func(days int) string { return fmt.Sprintf("%d.000100", now.AddDate(0, 0, -days).Unix()) }
	f.channels = []map[string]any{slackChannel("C1")}
	f.history["C1"] = []map[string]any{slackMessage(ts(4), slackOwner)}
	slackLiveSetup(t, ds, f)
	slackRun(t, ds, f, nil)
	live := slackMessage(ts(1), slackOwner)
	f.history["C1"] = append([]map[string]any{live}, f.history["C1"]...)
	event := map[string]any{"channel": "C1", "event_ts": ts(1), "channel_type": "channel"}
	maps.Copy(event, live)
	slackEvents(t, ds, f, slackCallback("Ev1", slackTeam, event))
	got, _ := mustGet(t, ds, slackAccountKind, slackAccountID).Properties["newestItemAt"].(string)
	at, err := time.Parse(time.RFC3339, got)
	if err != nil || at.Sub(now.AddDate(0, 0, -1)).Abs() > time.Minute {
		t.Fatalf("newestItemAt = %q, want yesterday's live message", got)
	}
}

// A phone that posts the same measurements again brought nothing, though each
// delivery leaves a receipt with the time it came.
func TestAnAppleHealthReceiptIsNoItem(t *testing.T) {
	_, ds := newAppleHealth(t, "iphone")
	req := ahMetricRequest(t, "minutes", "heart_rate", "count/min", heartRows("2026-10-01 09:05:00 +0000"))
	newest := func() any { return mustGet(t, ds, ahAccount, "iphone").Properties["newestItemAt"] }
	deliverAHAt(t, ds, req, "hook-first", "2026-10-01T10:00:00Z")
	first := newest()
	deliverAHAt(t, ds, req, "hook-again", "2026-11-20T10:00:00Z")
	if first == nil || newest() != first {
		t.Fatalf("newestItemAt = %v, want %v, the newest measurement's", newest(), first)
	}
}
