package engine_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
)

// The console's recipe-plans.test.ts checks this stream against the actual
// preview. Apply each package as a batch, then its create-only trigger.
func applyGettingStartedPlans(t *testing.T, ds substrate.Dataset) {
	t.Helper()
	raw, err := os.ReadFile("testdata/getting_started.yaml.golden")
	if err != nil {
		t.Fatal(err)
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	var batch []map[string]any
	apply := func() {
		t.Helper()
		if len(batch) == 0 {
			return
		}
		if _, err := ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, batch); err != nil {
			t.Fatalf("apply %v: %v", batch[0]["metadata"], err)
		}
		batch = nil
	}
	for {
		var doc map[string]any
		if err := d.Decode(&doc); errors.Is(err, io.EOF) {
			apply()
			return
		} else if err != nil {
			t.Fatal(err)
		}
		switch doc["kind"] {
		case vocabulary.CoreKind("package"):
			apply()
		case vocabulary.CoreKind("trigger"):
			apply()
			meta := doc["metadata"].(map[string]any)
			if meta["ifVersion"] != 0 {
				t.Fatal("trigger must be create-only")
			}
			mustPut(t, ds, substrate.ActorPerson, substrate.PutInput{
				Kind: vocabulary.CoreKind("trigger"), ID: meta["id"].(string), IfVersion: ptr[int64](0),
				Properties: doc["data"].(map[string]any)["properties"].(map[string]any),
			})
			continue
		}
		batch = append(batch, doc)
	}
}

func TestGettingStartedPlans(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, ds := newCoreDataset(t, engine.WithRecordSeed(true))
	c, err := catalog.Load(catalog.ProviderRoot(kinds.Providers()), catalog.PublishedRoot(kinds.Catalogues()))
	if err != nil {
		t.Fatal(err)
	}
	const google = "providers.substrate.reamde.dev/google"
	if _, _, err := c.Install(ctx, substrate.ActorPerson, google, ds); err != nil {
		t.Fatal(err)
	}
	applyGettingStartedPlans(t, ds)
	mustGet(t, ds, vocabulary.CoreKind("agent"), "~/writing/coach")
	out, effects, err := ds.CallFunction(ctx, substrate.ActorPerson, "~/tidy/cleanlist", map[string]any{
		"text": " z A. \r\n A. \n\n z A.\na?\na.",
	})
	if err != nil || effects != 0 || out.(map[string]any)["text"] != "A.\na.\nz A." {
		t.Fatalf("clean list: output %v, effects %d, error %v", out, effects, err)
	}

	const (
		place     = "~/trips/place"
		follow    = "~/watchlist/followup"
		snapshot  = "~/snapshots/snapshot"
		mail      = google + "/gmailmessage"
		bill      = "~/bills/followup"
		shortlist = "~/readingqueue/shortlistentry"
	)
	// Only synthetic provider records. No account or sync is configured.
	message := func(id, subject, body string) *substrate.Record {
		t.Helper()
		return mustPut(t, ds, substrate.ActorPerson, substrate.PutInput{
			Kind: mail, ID: fid(id), Properties: map[string]any{
				"messageId": id, "account": google + "/account/mock", "thread": google + "/gmailthread/" + id,
				"subject": subject, "body": body, "at": "2026-10-07T07:20:00Z",
			},
		})
	}
	check := func(kind string, want int) {
		t.Helper()
		if got := countKind(t, ds, kind); got != want {
			t.Fatalf("%s: %d records, want %d", kind, got, want)
		}
	}
	first := mustPut(t, ds, substrate.ActorPerson, substrate.PutInput{
		Kind: place, ID: fid("tower"), Properties: map[string]any{"name": "Watchtower", "reason": "View"},
	})
	second := mustPut(t, ds, substrate.ActorPerson, substrate.PutInput{
		Kind: place, ID: fid("garden"), Properties: map[string]any{"name": "Garden"},
	})
	const link = "https://example.org/read"
	message("skip", "Facebook booking ébook invoices", link)
	book := message("book", "Re: [BOOK] club", link+" "+link+" http://example.org/other")
	late := message("late", "Book", "")
	invoice := message("bill", "INVOICE for April", "")
	drainTriggers(t, ds)
	check(follow, 1)
	check(snapshot, 1)
	check(bill, 1)
	check(shortlist, 1)
	followup := listAll(t, ds, bill)[0]
	if refPathValue(followup, "source") != mail+"/"+invoice.ID {
		t.Fatal("invoice should link to its message")
	}
	entry := listAll(t, ds, shortlist)[0]
	if refPathValue(entry, "source") != mail+"/"+book.ID || fmt.Sprint(entry.Properties["links"]) != "["+link+"]" {
		t.Fatalf("shortlist entry: %+v", entry.Properties)
	}

	// A changed field, a late body and two quick edits before delivery.
	patch := func(r *substrate.Record, key, value string) {
		t.Helper()
		mustPatch(t, ds, substrate.ActorPerson, r.Kind, r.ID, substrate.PatchInput{Properties: map[string]any{key: value}})
	}
	patch(second, "name", "Clock tower")
	patch(first, "reason", "Walk")
	patch(first, "reason", "Sunset")
	patch(late, "body", link)
	if _, err := ds.Delete(ctx, substrate.ActorPerson, bill, followup.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	patch(invoice, "snippet", "Unread")
	drainTriggers(t, ds)
	check(follow, 2)
	check(snapshot, 2)
	check(shortlist, 2)
	check(bill, 0)
	for version, value := range map[string]string{"1": "View", "3": "Sunset"} {
		path := place + "/" + first.ID
		row := mustGet(t, ds, snapshot, vocabulary.DerivedMintedID(path, version))
		if refPathValue(row, "source") != path || fmt.Sprint(row.Properties["sourceVersion"]) != version || row.Properties["text"] != value || row.Version != 1 {
			t.Fatalf("snapshot of version %s: %+v", version, row)
		}
	}
}
