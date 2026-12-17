package providertest

import (
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func TestGoogleCalendarOmitVersions(t *testing.T) {
	requirePython(t)
	t.Parallel()
	_, ds := newCoreDataset(t)
	install(t, ds, googleDir, nil)
	const account = "work"
	mustPut(t, ds, substrate.PutInput{
		Kind: googleAccountKind, ID: account, Properties: map[string]any{"enabledCalendar": true},
	})
	var fake fakeAPI
	mux := http.NewServeMux()
	mux.HandleFunc("/calendar/v3/users/me/calendarList", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []any{map[string]any{
			"id": "work", "accessRole": "owner", "timeZone": "UTC",
		}}})
	})
	mux.HandleFunc("/calendar/v3/calendars/work/events", func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("syncToken") + "x"
		event := map[string]any{
			"id": "event", "summary": "Lunch", "status": "confirmed",
			"etag": token, "updated": "2026-10-01T10:00:00Z",
			"start": map[string]any{"dateTime": "2026-11-01T12:00:00Z"},
			"end":   map[string]any{"dateTime": "2026-11-01T13:00:00Z"},
		}
		if token == "xxx" {
			event["updated"] = "2026-10-02T10:00:00Z"
		}
		if token == "xxxx" {
			event["summary"] = "Dinner"
		}
		writeJSON(w, map[string]any{"items": []any{event}, "nextSyncToken": token})
	})
	fake.serve(t, mux)
	sync := func(settings map[string]any) *substrate.Record {
		t.Helper()
		props := syncProps(settings, "enabledCalendar")
		props["backfillDepth"] = "all"
		cfg := stepConfig(googleAccountKind, account, props)
		cfg["inputs"] = map[string]any{"client": map[string]any{"properties": map[string]any{"apiBase": fake.ts.URL}}}
		effects := newStepper(t, ds, googlePackage+"/synccalendar", cfg).drainApplying(nil)
		if stamp := accountStamp(t, effects, googleAccountKind, account); stamp["calendarSyncState"] != "ok" {
			t.Fatalf("sync failed: %v", stamp)
		}
		events := listLive(t, ds, googlePackage+"/calendarevent")
		if len(events) != 1 {
			t.Fatalf("got %d events, want one", len(events))
		}
		return events[0]
	}

	if first := sync(nil); first.Properties["etag"] != "x" || first.Properties["updated"] == nil {
		t.Fatalf("default mirror lost the version fields: %v", first.Properties)
	}
	settings := map[string]any{"calendarVersions": "omit"}
	cleared := sync(settings)
	if cleared.Properties["etag"] != nil || cleared.Properties["updated"] != nil {
		t.Fatalf("full read left version fields: %v", cleared.Properties)
	}
	if same := sync(settings); same.Version != cleared.Version {
		t.Fatalf("a change to etag and updated alone moved version %d to %d", cleared.Version, same.Version)
	}
	if changed := sync(settings); changed.Version != cleared.Version+1 || changed.Properties["summary"] != "Dinner" {
		t.Fatalf("lost a real edit: %v", changed)
	}
}

func TestGoogleGmailOmitPayload(t *testing.T) {
	requirePython(t)
	t.Parallel()
	_, ds := newCoreDataset(t)
	install(t, ds, googleDir, nil)
	const account = "work"
	mustPut(t, ds, substrate.PutInput{
		Kind: googleAccountKind, ID: account, Properties: map[string]any{"enabledGmail": true},
	})
	fake := &fakeGmailBoxes{boxes: map[string]*gmailBox{
		fakeToken: {historyID: "200", added: []string{"m-1"}, prefix: "m"},
	}}
	fake.start(t)
	props := syncProps(map[string]any{"gmailHistoryId": "100"}, "enabledGmail")
	sync := func() *substrate.Record {
		t.Helper()
		cfg := stepConfig(googleAccountKind, account, props)
		cfg["inputs"] = map[string]any{"client": map[string]any{"properties": map[string]any{"apiBase": fake.ts.URL}}}
		newStepper(t, ds, googleGmailSyncFn, cfg).drainApplying(nil)
		return mustGet(t, ds, googleGmailMsgKind, message(t, ds, "m-1"))
	}

	if first := sync(); first.Properties["payload"] == nil {
		t.Fatal("default mirror lost the MIME tree")
	}
	props["gmailPayload"] = "omit"
	lean := sync().Properties
	if lean["payload"] != nil || lean["subject"] != "subject m-1" || lean["body"] != "body of m-1" || lean["headers"] == nil {
		t.Fatalf("full read should clear only the MIME tree: %v", lean)
	}
	props["gmailPayload"] = "keep"
	if restored := sync(); restored.Properties["payload"] == nil {
		t.Fatal("the next full read should restore the MIME tree")
	}
}
