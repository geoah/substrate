package providertest

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

const (
	chatKind    = beeperPackage + "/chat"
	messageKind = beeperPackage + "/message"
)

func liveStep(t *testing.T, ds substrate.Dataset, base string, props map[string]any, ids ...string) *stepper {
	t.Helper()
	s := newStepper(t, ds, beeperSyncFn, beeperConfig(base, props))
	body, err := json.Marshal(map[string]any{"version": 1, "chatID": "room", "ids": append([]string{}, ids...)})
	if err != nil {
		t.Fatal(err)
	}
	s.setEnvelope(map[string]any{"request": map[string]any{"body": map[string]any{"text": string(body)}}})
	return s
}

func TestBeeperLiveRefresh(t *testing.T) {
	ds := newBeeper(t)
	props := beeperProps(map[string]any{"liveUpdates": true, "messageIdsSince": "2026-01-01T00:00:00Z"})
	var revision atomic.Int32
	var points atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) || r.Method != http.MethodGet {
			t.Error("expected authenticated GET")
			return
		}
		rev := revision.Load()
		chat := map[string]any{"id": "room", "accountID": "network", "unreadCount": 3, "isMuted": true, "isArchived": false, "lastActivity": "2026-01-01T00:02:00Z"}
		msg := map[string]any{"id": "new", "chatID": "room", "accountID": "network", "senderID": "sender", "text": "new", "timestamp": "2026-01-01T00:02:00Z", "sortKey": "20"}
		old := maps.Clone(msg)
		old["id"], old["text"], old["sortKey"], old["timestamp"] = "old", "earlier", "10", "2026-01-01T00:01:00Z"
		if rev >= 1 {
			msg["text"], msg["editedTimestamp"] = "edited", "2026-01-01T00:03:00Z"
			chat["unreadCount"], chat["isMuted"], chat["isArchived"] = 0, false, true
		}
		switch r.URL.Path {
		case "/v1/chats":
			chat["preview"] = msg
			writeJSON(w, map[string]any{"items": []any{chat}})
		case "/v1/chats/room":
			if rev == 3 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeJSON(w, chat)
		case "/v1/chats/room/messages":
			items := []any{msg, old}
			if rev >= 2 {
				items = items[1:]
			}
			writeJSON(w, map[string]any{"items": items})
		case "/v1/chats/room/messages/new":
			w.WriteHeader(http.StatusNotFound)
		case "/v1/chats/room/messages/deep":
			points.Add(1)
			old["id"], old["text"], old["editedTimestamp"] = "deep", "old edit", "2026-01-01T01:00:00Z"
			old["sortKey"], old["timestamp"] = "5", "2026-01-01T00:00:30Z"
			writeJSON(w, old)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	refresh := func(ids ...string) {
		s := liveStep(t, ds, api.URL, props, ids...)
		effects, _, cur := s.step(nil)
		if len(effects) == 0 || cur != nil {
			t.Fatal("expected a single transactional refresh")
		}
		s.apply()
	}
	getChat := func() *substrate.Record {
		rows := listLive(t, ds, chatKind)
		if len(rows) != 1 {
			t.Fatalf("chat count %d", len(rows))
		}
		return rows[0]
	}
	preview := func(c *substrate.Record) *substrate.Record {
		refs := refIDs(c, "preview")
		if len(refs) != 1 {
			t.Fatal("missing preview")
		}
		return mustGet(t, ds, messageKind, refs[0])
	}
	refresh("new", "deep", "deep")
	c := getChat()
	m := preview(c)
	if m.Properties["text"] != "new" || c.Properties["isMuted"] != true || points.Load() != 1 ||
		len(listLive(t, ds, messageKind)) != 3 || len(refIDs(m, "sender")) != 1 || len(refIDs(m, "chatAccount")) != 1 ||
		!slices.Equal(refIDs(m, "chatAccount"), refIDs(c, "chatAccount")) || !slices.Equal(refIDs(m, "account"), []string{beeperAccount}) {
		t.Fatalf("wrong live rows: chat %v message %v", c.Properties, m.Properties)
	}
	mustGet(t, ds, beeperPackage+"/user", refIDs(m, "sender")[0])
	mustGet(t, ds, beeperPackage+"/chataccount", refIDs(m, "chatAccount")[0])
	refresh("new")
	if getChat().Version != c.Version || preview(getChat()).Version != m.Version {
		t.Fatal("redelivery rewrote unchanged mirror records")
	}

	// A poll and an older HTTP refresh both finish after the edit.
	poll := newStepper(t, ds, beeperSyncFn, beeperConfig(api.URL, props))
	poll.step(map[string]any{"account": beeperAccount, "phase": "chats", "startedAt": time.Now().Unix(), "calls": 0})
	late := liveStep(t, ds, api.URL, props, "new")
	late.step(nil)
	revision.Store(1)
	refresh("new")
	poll.apply()
	var conflict *substrate.VersionConflictError
	if err := late.s.Apply(t.Context()); !errors.As(err, &conflict) {
		t.Fatalf("stale response must lose its version guard: %v", err)
	}
	c = getChat()
	if c.Properties["isMuted"] != false || c.Properties["isArchived"] != true || preview(c).Properties["text"] != "edited" || c.Properties["unreadCount"] == nil {
		t.Fatalf("stale chat or edit %v %v", c.Properties, preview(c).Properties)
	}
	revision.Store(2)
	refresh() // the deletion event was missed
	c = getChat()
	deleted := mustGet(t, ds, messageKind, m.ID)
	if preview(c).Properties["messageId"] != "old" || deleted.Properties["isDeleted"] != true || deleted.Properties["text"] != nil {
		t.Fatal("missing deletion or replacement preview")
	}
	revision.Store(3)
	refresh()
	c = getChat()
	if c.Properties["isDeleted"] != true || c.Properties["preview"] != nil || len(listLive(t, ds, messageKind)) != 3 {
		t.Fatal("lost chat history or stale preview after removal")
	}
	st := listLive(t, ds, beeperChatsync)[0].Properties
	if st["liveReadAt"] == nil || st["newestCursor"] != nil || st["oldestCursor"] != nil || st["backfillComplete"] != nil {
		t.Fatal("live refresh moved history")
	}
}

func TestBeeperLiveGuards(t *testing.T) {
	ds := newBeeper(t)
	api := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected upstream read") }))
	defer api.Close()
	for _, extra := range []map[string]any{{"liveUpdates": false}, {"enabledMessages": false}, {"syncPaused": true}, {"retryNotBefore": "2099-01-01T00:00:00Z"}} {
		props := beeperProps(map[string]any{"liveUpdates": true, "messageIdsSince": "2026-01-01T00:00:00Z"})
		maps.Copy(props, extra)
		effects, _, more := liveStep(t, ds, api.URL, props).step(nil)
		if len(effects) != 0 || more != nil {
			t.Fatal("disabled or throttled account changed")
		}
	}
}

func TestBeeperHistoryCreatesChatAndPreview(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chats" || !bearer(w, r) {
			t.Error("unexpected chat list request")
			return
		}
		writeJSON(w, map[string]any{"items": []any{map[string]any{
			"id": "room", "title": "Example",
			"preview": map[string]any{"id": "first", "text": "hello", "timestamp": "2026-01-01T00:02:00Z"},
		}}})
	}))
	t.Cleanup(api.Close)
	for name, live := range map[string]bool{"polling": false, "live": true} {
		t.Run(name, func(t *testing.T) {
			ds := newBeeper(t)
			props := beeperProps(map[string]any{"liveUpdates": live})
			s := newStepper(t, ds, beeperSyncFn, beeperConfig(api.URL, props))
			s.step(map[string]any{"account": beeperAccount, "phase": "chats", "startedAt": time.Now().Unix(), "calls": 0})
			s.apply()
			chats, messages := listLive(t, ds, chatKind), listLive(t, ds, messageKind)
			if len(chats) != 1 || len(messages) != 1 ||
				!slices.Equal(refIDs(chats[0], "preview"), []string{messages[0].ID}) ||
				!slices.Equal(refIDs(messages[0], "chat"), []string{chats[0].ID}) {
				t.Fatalf("missing chat or preview link with liveUpdates=%t", live)
			}
		})
	}
}

func TestBeeperLiveThroughWebhook(t *testing.T) {
	requireUV(t)
	t.Parallel()
	svc, ds := newCoreDataset(t)
	install(t, ds, beeperDir, nil)
	var removed atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		switch r.URL.Path {
		case "/v1/chats/room":
			if removed.Load() {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeJSON(w, map[string]any{"id": "room", "lastActivity": "2026-01-01T00:02:00Z"})
		case "/v1/chats/room/messages":
			writeJSON(w, map[string]any{"items": []any{map[string]any{"id": "m", "chatID": "room", "timestamp": "2026-01-01T00:02:00Z"}}})
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	mustPut(t, ds, substrate.PutInput{Kind: beeperPackage + "/config", ID: "default", Properties: map[string]any{"apiBase": api.URL, "accessToken": fakeToken}})
	mustPut(t, ds, substrate.PutInput{Kind: beeperAccountKind, ID: beeperAccount, Properties: beeperProps(map[string]any{"liveUpdates": true})})
	const key = "example-key-for-local-test"
	mustPut(t, ds, substrate.PutInput{Kind: "substrate.reamde.dev/core/trigger", ID: "beeper-live", Properties: map[string]any{
		"enabled": true, "label": "Beeper live", "source": map[string]any{"webhook": map[string]any{"key": key}},
		"callable": "substrate.reamde.dev/core/function/" + beeperSyncFn,
	}})
	send := func(body string) {
		t.Helper()
		req := substrate.WebhookRequest{Method: http.MethodPost, ContentType: "application/json", Body: []byte(body)}
		if _, err := svc.ReceiveWebhook(t.Context(), ds.Repository().ID, "beeper-live", "", req); !errors.Is(err, substrate.ErrNotFound) {
			t.Fatalf("unkeyed request: %v", err)
		}
		if _, err := svc.ReceiveWebhook(t.Context(), ds.Repository().ID, "beeper-live", key, req); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			rows := listLive(t, ds, chatKind)
			if len(rows) == 1 && rows[0].Properties["isDeleted"] == removed.Load() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		status, _ := ds.TriggerStatuses(t.Context())
		for _, s := range status {
			if s.ID == "beeper-live" {
				t.Errorf("webhook failed: %s", s.LastParkedError)
			}
		}
		t.Fatal("webhook did not update the stored chat")
	}
	send(`{"version":1,"chatID":"room"}`)
	removed.Store(true)
	send(`{"version":1,"inventory":[]}`)
}

func TestBeeperMergedMemberEvent(t *testing.T) {
	ds := newBeeper(t)
	props := beeperProps(map[string]any{"liveUpdates": true, "messageIdsSince": "2026-01-01T00:00:00Z"})
	var deleted atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		msg := map[string]any{"id": "new", "chatID": "member", "accountID": "network", "senderID": "sender", "timestamp": "2026-01-01T00:01:00Z"}
		switch r.URL.Path {
		case "/v1/chats/member":
			writeJSON(w, map[string]any{"id": "member", "mergedIntoChatID": "room"})
		case "/v1/chats/room":
			writeJSON(w, map[string]any{"id": "room", "merge": map[string]any{"chatIDs": []string{"member"}}, "unreadCount": 2})
		case "/v1/chats/room/messages":
			items := []any{msg}
			if deleted.Load() {
				items = []any{}
			}
			writeJSON(w, map[string]any{"items": items})
		case "/v1/chats/member/messages/new":
			w.WriteHeader(http.StatusNotFound)
		case "/v1/chats/room/messages/deep":
			msg["id"] = "deep"
			writeJSON(w, msg)
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	refresh := func() {
		s := newStepper(t, ds, beeperSyncFn, beeperConfig(api.URL, props))
		s.setEnvelope(map[string]any{"request": map[string]any{"body": map[string]any{"text": `{"version":1,"chatID":"member","ids":["new"],"event":true}`}}})
		s.step(nil)
		s.apply()
	}
	refresh()
	var parent, member *substrate.Record
	for _, c := range listLive(t, ds, chatKind) {
		if c.Properties["chatId"] == "room" {
			parent = c
		} else if c.Properties["chatId"] == "member" {
			member = c
		}
	}
	if parent == nil || member == nil || len(refIDs(parent, "preview")) != 1 || !slices.Equal(refIDs(member, "mergedIntoChat"), []string{parent.ID}) {
		t.Fatal("missing parent, member or preview")
	}
	message := mustGet(t, ds, messageKind, refIDs(parent, "preview")[0])
	if !slices.Equal(refIDs(message, "chat"), []string{member.ID}) || len(refIDs(message, "chatAccount")) != 1 {
		t.Fatal("the preview lost its source")
	}
	repair := liveStep(t, ds, api.URL, props, "deep")
	repair.step(nil)
	repair.apply()
	if len(listLive(t, ds, messageKind)) != 2 {
		t.Fatal("point read from the parent did not preserve member identity")
	}
	deleted.Store(true)
	refresh()
	if mustGet(t, ds, messageKind, message.ID).Properties["isDeleted"] != true || mustGet(t, ds, chatKind, parent.ID).Properties["preview"] != nil {
		t.Fatal("missing member message persisted in the merged conversation")
	}
}

func TestBeeperMergedRepairAfterMissedDelete(t *testing.T) {
	ds := newBeeper(t)
	props := beeperProps(map[string]any{"liveUpdates": true, "messageIdsSince": "2026-01-01T00:00:00Z"})
	var deleted, checked atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chats/room":
			writeJSON(w, map[string]any{"id": "room", "merge": map[string]any{"chatIDs": []string{"left", "right"}}})
		case "/v1/chats/room/messages":
			// Message IDs need only be unique within their source chat.
			items := []any{
				map[string]any{"id": "same", "chatID": "left", "timestamp": "2026-01-01T00:02:00Z", "text": "removed"},
				map[string]any{"id": "same", "chatID": "right", "timestamp": "2026-01-01T00:01:00Z", "text": "kept"},
			}
			if deleted.Load() {
				items = items[1:]
			}
			writeJSON(w, map[string]any{"items": items})
		case "/v1/chats/left/messages/same":
			checked.Store(true)
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	repair := func() {
		s := liveStep(t, ds, api.URL, props)
		s.step(nil)
		s.apply()
	}
	repair()
	deleted.Store(true)
	repair()
	if !checked.Load() {
		t.Fatal("repair did not check the missing message in its member chat")
	}
	var removed, kept int
	for _, row := range listLive(t, ds, messageKind) {
		if row.Properties["isDeleted"] == true && row.Properties["text"] == nil {
			removed++
		} else if row.Properties["text"] == "kept" {
			kept++
		}
	}
	if removed != 1 || kept != 1 {
		t.Fatalf("want one deleted and one remaining message, got %d and %d", removed, kept)
	}
}

func TestBeeperEventWithOversizedPage(t *testing.T) {
	ds := newBeeper(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chats/room":
			writeJSON(w, map[string]any{"id": "room"})
		case "/v1/chats/room/messages":
			if r.URL.Query().Get("limit") != "3" {
				t.Error("unbounded event read")
			}
			var items []any
			for _, id := range []string{"first", "second", "third", "untouched", "edited"} {
				items = append(items, map[string]any{"id": id, "chatID": "room", "timestamp": "2026-01-01T00:00:00Z"})
			}
			writeJSON(w, map[string]any{"items": items, "hasMore": true})
		default:
			t.Error("unnecessary point read")
		}
	}))
	defer api.Close()
	s := newStepper(t, ds, beeperSyncFn, beeperConfig(api.URL, beeperProps(map[string]any{"liveUpdates": true})))
	s.setEnvelope(map[string]any{"request": map[string]any{"body": map[string]any{"text": `{"version":1,"chatID":"room","event":true,"ids":["edited"]}`}}})
	s.step(nil)
	s.apply()
	rows := listLive(t, ds, messageKind)
	if len(rows) != 4 {
		t.Fatalf("got %d messages for one event, want the head and one edit", len(rows))
	}
	for _, row := range rows {
		if row.Properties["messageId"] == "untouched" {
			t.Error("restaged an unrelated message")
		}
	}
}
