package providertest

// The google bundle's `syncgmail` over a scheduled queue of TWO accounts,
// stepped against a loopback Gmail that serves one mailbox per token (#651).
// One account is resuming a long backfill; the other only owes a history
// delta. A scheduled run must stamp both, and the account holding the
// backfill must mirror the mail that arrived since that walk began.

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

const (
	googleDir          = providersDir + "/google"
	googlePackage      = "providers.substrate.reamde.dev/google"
	googleAccountKind  = googlePackage + "/account"
	googleGmailMsgKind = googlePackage + "/gmailmessage"
	googleGmailSyncFn  = googlePackage + "/syncgmail"
	gmailBackfillPages = 30
	gmailListPage      = 100
)

// gmailBox is one account's mailbox: the profile's historyId, the ids a
// history delta reports as added, and a paged messages.list. Every
// messages.get for an id the box names answers a parseable message.
type gmailBox struct {
	historyID string
	added     []string
	pages     int
	prefix    string
}

func (b *gmailBox) page(n int) []string {
	ids := make([]string, 0, gmailListPage)
	for i := range gmailListPage {
		ids = append(ids, fmt.Sprintf("%s-p%02d-%03d", b.prefix, n, i))
	}
	return ids
}

// fakeGmailBoxes routes each request to the mailbox its bearer names and logs
// the calls per mailbox in order, so a test can say which came first.
type fakeGmailBoxes struct {
	fakeAPI
	boxes map[string]*gmailBox

	mu    sync.Mutex
	calls map[string][]string
}

func (f *fakeGmailBoxes) log(token, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string][]string{}
	}
	f.calls[token] = append(f.calls[token], call)
}

func (f *fakeGmailBoxes) callsOf(token string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls[token]...)
}

func (f *fakeGmailBoxes) start(t *testing.T) {
	t.Helper()
	box := func(w http.ResponseWriter, r *http.Request) (string, *gmailBox) {
		f.record(r)
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		b, ok := f.boxes[token]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return "", nil
		}
		return token, b
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/gmail/v1/users/me/profile", func(w http.ResponseWriter, r *http.Request) {
		token, b := box(w, r)
		if b == nil {
			return
		}
		f.log(token, "profile")
		writeJSON(w, map[string]any{"emailAddress": b.prefix + "@example.com", "historyId": b.historyID})
	})
	mux.HandleFunc("/gmail/v1/users/me/labels", func(w http.ResponseWriter, r *http.Request) {
		if _, b := box(w, r); b == nil {
			return
		}
		writeJSON(w, map[string]any{"labels": []any{}})
	})
	mux.HandleFunc("/gmail/v1/users/me/history", func(w http.ResponseWriter, r *http.Request) {
		token, b := box(w, r)
		if b == nil {
			return
		}
		f.log(token, "history:"+r.URL.Query().Get("startHistoryId"))
		var records []any
		for _, id := range b.added {
			records = append(records, map[string]any{
				"id": b.historyID,
				"messagesAdded": []any{map[string]any{
					"message": map[string]any{"id": id, "threadId": "t-" + id},
				}},
			})
		}
		writeJSON(w, map[string]any{"history": records, "historyId": b.historyID})
	})
	mux.HandleFunc("/gmail/v1/users/me/messages", func(w http.ResponseWriter, r *http.Request) {
		token, b := box(w, r)
		if b == nil {
			return
		}
		tok := r.URL.Query().Get("pageToken")
		f.log(token, "list:"+tok)
		n := 0
		if tok != "" {
			v, err := strconv.Atoi(strings.TrimPrefix(tok, "p"))
			if err != nil || v < 1 || v >= b.pages {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			n = v
		}
		var items []any
		for _, id := range b.page(n) {
			items = append(items, map[string]any{"id": id, "threadId": "t-" + id})
		}
		out := map[string]any{"messages": items}
		if n+1 < b.pages {
			out["nextPageToken"] = fmt.Sprintf("p%d", n+1)
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/gmail/v1/users/me/messages/", func(w http.ResponseWriter, r *http.Request) {
		_, b := box(w, r)
		if b == nil {
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/messages/")
		if !strings.HasPrefix(id, b.prefix+"-") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, gmailMessage(id, b.prefix))
	})
	// threads.get is left unanswered: a 404 keeps every thread thin, which
	// the body tolerates, and nothing here asserts on threads.
	f.serve(t, mux)
}

// gmailMessage is one messages.get payload the body parses.
func gmailMessage(id, owner string) map[string]any {
	body := "body of " + id
	return map[string]any{
		"id": id, "threadId": "t-" + id, "historyId": "100",
		"internalDate": millisAgo(2 * time.Hour), "snippet": "snip " + id,
		"sizeEstimate": 1234, "labelIds": []any{"INBOX"},
		"payload": map[string]any{
			"mimeType": "text/plain",
			"headers": []any{
				map[string]any{"name": "Subject", "value": "subject " + id},
				map[string]any{"name": "From", "value": "sender@example.com"},
				map[string]any{"name": "To", "value": owner + "@example.com"},
				map[string]any{"name": "Message-ID", "value": "<" + id + "@example.com>"},
			},
			"body": map[string]any{"data": b64url(body), "size": len(body)},
		},
	}
}

func b64url(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	var out strings.Builder
	data := []byte(s)
	for i := 0; i < len(data); i += 3 {
		var chunk [3]byte
		n := copy(chunk[:], data[i:])
		out.WriteByte(alphabet[chunk[0]>>2])
		out.WriteByte(alphabet[(chunk[0]&0x03)<<4|chunk[1]>>4])
		if n > 1 {
			out.WriteByte(alphabet[(chunk[1]&0x0f)<<2|chunk[2]>>6])
		}
		if n > 2 {
			out.WriteByte(alphabet[chunk[2]&0x3f])
		}
	}
	return out.String()
}

// gmailMessageIDs is the Gmail message ids of every mirrored message.
func gmailMessageIDs(t *testing.T, ds substrate.Dataset) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, row := range listLive(t, ds, googleGmailMsgKind) {
		if id, ok := row.Properties["messageId"].(string); ok {
			out[id] = true
		}
	}
	return out
}

// TestGoogleGmailScheduledRunServesEveryAccount is #651: one scheduled run
// over two due accounts, the first resuming a 30-page backfill at page 3 and
// the second owing only a history delta. Before the fix the first account
// spent the chain's twelve invocations on its walk and the second met the
// budget at `plan`, unstamped; and the first resumed its walk before the
// history delta, so the mail that arrived since the walk began stayed
// unmirrored until the walk finished.
func TestGoogleGmailScheduledRunServesEveryAccount(t *testing.T) {
	requirePython(t)
	t.Parallel()
	_, ds := newCoreDataset(t)
	install(t, ds, googleDir, nil)

	fake := &fakeGmailBoxes{boxes: map[string]*gmailBox{
		"at-a": {historyID: "5000", added: []string{"a-new"}, pages: gmailBackfillPages, prefix: "a"},
		"at-b": {historyID: "7000", added: []string{"b-new"}, pages: 1, prefix: "b"},
	}}
	fake.start(t)

	for _, id := range []string{"acct-a", "acct-b"} {
		mustPut(t, ds, substrate.PutInput{
			Kind: googleAccountKind, ID: id,
			Properties: map[string]any{"enabledGmail": true},
		})
	}
	base := map[string]any{
		"enabledGmail": true, "syncFrequency": "hourly", "backfillDepth": "all",
		"gmailLastSyncedAt": ago(3 * time.Hour), "gmailBackfillAnchorAt": ago(48 * time.Hour),
	}
	propsA := syncProps(base)
	propsA["gmailHistoryId"] = "4000"
	propsA["gmailBackfillResume"] = map[string]any{
		"pageToken": "p3", "historyId": "4500", "generation": "g-a",
	}
	propsB := syncProps(base)
	propsB["gmailHistoryId"] = "6000"
	config := func(a map[string]any) map[string]any {
		return map[string]any{
			"accounts": []any{
				map[string]any{"id": "acct-a", "type": googleAccountKind, "properties": a, "token": "at-a"},
				map[string]any{"id": "acct-b", "type": googleAccountKind, "properties": propsB, "token": "at-b"},
			},
			"inputs": map[string]any{"client": map[string]any{
				"properties": map[string]any{"apiBase": fake.ts.URL},
			}},
		}
	}

	// No envelope: the scheduled path, which queues every due account.
	s := newStepper(t, ds, googleGmailSyncFn, config(propsA))
	effects := s.drainApplying(nil)

	stampB := stampOf(effects, "acct-b")
	if stampB == nil {
		t.Fatalf("acct-b was never stamped: the first account spent the run (calls %v)",
			fake.callsOf("at-b"))
	}
	if stampB["gmailLastSyncedAt"] == nil || stampB["gmailHistoryId"] != "7000" {
		t.Fatalf("acct-b stamp = %v, want gmailLastSyncedAt and gmailHistoryId 7000", stampB)
	}

	callsA := fake.callsOf("at-a")
	if len(callsA) < 2 || callsA[1] != "history:4500" {
		t.Fatalf("acct-a calls = %v, want the history delta from the walk's watermark 4500 before its listing", callsA)
	}
	mirrored := gmailMessageIDs(t, ds)
	for _, id := range []string{"a-new", "b-new"} {
		if !mirrored[id] {
			t.Fatalf("message %s is not mirrored; acct-a calls %v", id, callsA)
		}
	}

	stampA := stampOf(effects, "acct-a")
	if stampA == nil {
		t.Fatal("acct-a was never stamped")
	}
	if stampA["gmailLastSyncedAt"] != nil {
		t.Fatalf("acct-a stamped gmailLastSyncedAt with its walk still owed: %v", stampA)
	}
	resume, _ := stampA["gmailBackfillResume"].(map[string]any)
	if resume["pageToken"] == nil || resume["pageToken"] == "p3" || resume["historyId"] != "4500" {
		t.Fatalf("acct-a resume = %v, want the walk moved past p3 under its watermark 4500", resume)
	}
	if resume["deltaHistoryId"] != "5000" {
		t.Fatalf("acct-a resume = %v, want deltaHistoryId 5000 (this run's profile read)", resume)
	}

	// The next run starts the delta where this one ended, not at the walk's
	// watermark again. The stored row is what the injected config carries.
	row := mustGet(t, ds, googleAccountKind, "acct-a")
	next := syncProps(base)
	next["gmailHistoryId"] = "4000"
	next["gmailBackfillResume"] = row.Properties["gmailBackfillResume"]
	fake.boxes["at-a"].historyID = "5100"
	before := len(fake.callsOf("at-a"))
	s2 := newStepper(t, ds, googleGmailSyncFn, config(next))
	s2.drainApplying(nil)
	callsA = fake.callsOf("at-a")[before:]
	if len(callsA) < 2 || callsA[1] != "history:5000" {
		t.Fatalf("second run acct-a calls = %v, want the delta from 5000", callsA)
	}
}

// slowGmail is one mailbox whose history delta names a few messages, one of
// which answers `messages.get?format=full` only after `slowFor`, past the
// body's socket timeout, and a metadata read of it at once; and one whose
// body is `bigBody` bytes of HTML. It logs the format of every get.
type slowGmail struct {
	fakeAPI
	historyID string
	ids       []string
	slow      string
	slowFor   time.Duration
	big       string
	bigBody   int

	mu   sync.Mutex
	gets []string
}

func (f *slowGmail) start(t *testing.T) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/gmail/v1/users/me/profile", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		writeJSON(w, map[string]any{"emailAddress": "slow@example.com", "historyId": f.historyID})
	})
	mux.HandleFunc("/gmail/v1/users/me/labels", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		writeJSON(w, map[string]any{"labels": []any{}})
	})
	mux.HandleFunc("/gmail/v1/users/me/history", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		var records []any
		for _, id := range f.ids {
			records = append(records, map[string]any{
				"id": f.historyID,
				"messagesAdded": []any{map[string]any{
					"message": map[string]any{"id": id, "threadId": "t-" + id},
				}},
			})
		}
		writeJSON(w, map[string]any{"history": records, "historyId": f.historyID})
	})
	mux.HandleFunc("/gmail/v1/users/me/messages/", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/messages/")
		format := r.URL.Query().Get("format")
		f.mu.Lock()
		f.gets = append(f.gets, id+":"+format)
		f.mu.Unlock()
		if id == f.slow && format == "full" {
			select {
			case <-time.After(f.slowFor):
			case <-r.Context().Done():
				return
			}
		}
		msg := gmailMessage(id, "slow")
		if format == "metadata" {
			// Gmail's metadata read: the headers, no body.
			payload := msg["payload"].(map[string]any)
			delete(payload, "body")
		} else if id == f.big {
			html := "<html><body>" + strings.Repeat("<p>a paragraph of the large message</p>", f.bigBody/40) + "</body></html>"
			msg["payload"] = map[string]any{
				"mimeType": "text/html",
				"headers":  msg["payload"].(map[string]any)["headers"],
				"body":     map[string]any{"data": b64url(html), "size": len(html)},
			}
		}
		writeJSON(w, msg)
	})
	f.serve(t, mux)
}

func (f *slowGmail) getsOf() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.gets...)
}

// TestGoogleGmailASlowMessageDoesNotHoldTheAccount is the 2026-10-04
// production finding: one `messages.get` past the body's socket timeout put
// every hourly fire past its minute, with nothing persisted, no message id
// in the log and the status still `ok`. Now a fire whose fetch times out
// returns well inside the minute with the messages before it stored, the
// slow one and the rest parked on the account with the failure counted, and
// the fire after the third failure reads it with `format=metadata` and
// moves on; a message with a 5 MB body is stored inside the same bound.
func TestGoogleGmailASlowMessageDoesNotHoldTheAccount(t *testing.T) {
	requirePython(t)
	t.Parallel()
	_, ds := newCoreDataset(t)
	install(t, ds, googleDir, nil)

	fake := &slowGmail{
		historyID: "9000", ids: []string{"s-first", "s-big", "s-slow", "s-last"},
		slow: "s-slow", slowFor: 30 * time.Second, big: "s-big", bigBody: 5 << 20,
	}
	fake.start(t)
	mustPut(t, ds, substrate.PutInput{
		Kind: googleAccountKind, ID: "acct-slow", Properties: map[string]any{"enabledGmail": true},
	})
	base := map[string]any{
		"enabledGmail": true, "syncFrequency": "hourly", "backfillDepth": "all",
		"gmailLastSyncedAt": ago(3 * time.Hour), "gmailBackfillAnchorAt": ago(48 * time.Hour),
		"gmailHistoryId": "8000",
	}
	config := func(props map[string]any) map[string]any {
		cfg := stepConfig(googleAccountKind, "acct-slow", props)
		cfg["inputs"] = map[string]any{"client": map[string]any{
			"properties": map[string]any{"apiBase": fake.ts.URL},
		}}
		return cfg
	}
	// The slow message has failed twice already: this fire's full read is
	// the third failure, and the next fire reads it thin.
	props := syncProps(base)
	props["gmailBackfillResume"] = map[string]any{"fetching": "s-slow", "fetchFailures": 2}

	s := newStepper(t, ds, googleGmailSyncFn, config(props))
	began := time.Now()
	effects := s.drainApplying(nil)
	took := time.Since(began)
	if took > 60*time.Second {
		t.Fatalf("the fire took %s, past the function's minute", took)
	}
	if took < fake.slowFor-10*time.Second {
		t.Fatalf("the fire took %s; the slow fetch should have run to the body's socket timeout", took)
	}
	mirrored := gmailMessageIDs(t, ds)
	for _, id := range []string{"s-first", "s-big", "s-last"} {
		if !mirrored[id] {
			t.Fatalf("message %s is not mirrored after the first fire; gets %v, mirrored %v", id, fake.getsOf(), mirrored)
		}
	}
	if mirrored["s-slow"] {
		t.Fatalf("the slow message was mirrored by a fetch that timed out; gets %v", fake.getsOf())
	}
	stamp := stampOf(effects, "acct-slow")
	if stamp == nil {
		t.Fatal("the account was never stamped")
	}
	resume, _ := stamp["gmailBackfillResume"].(map[string]any)
	if resume["fetching"] != "s-slow" || fmt.Sprint(resume["fetchFailures"]) != "3" {
		t.Fatalf("resume = %v, want the slow message held with its third failure", resume)
	}
	if pending, _ := resume["pending"].([]any); len(pending) != 1 || pending[0] != "s-slow" {
		t.Fatalf("resume = %v, want the slow message alone pending", resume)
	}
	if stamp["gmailHistoryId"] != nil {
		t.Fatalf("the watermark moved past a message that was not stored: %v", stamp)
	}
	status := fmt.Sprint(stamp["gmailSyncStatus"])
	if !strings.Contains(status, "1 pending") || !strings.Contains(status, "s-slow failed 3 fetch") {
		t.Fatalf("gmailSyncStatus = %q, want the pending count and the deferred message", status)
	}

	// The next fire: the thin read lands the message with its headers and
	// no body, the pending list empties, and the watermark advances.
	row := mustGet(t, ds, googleAccountKind, "acct-slow")
	next := syncProps(base)
	next["gmailBackfillResume"] = row.Properties["gmailBackfillResume"]
	s2 := newStepper(t, ds, googleGmailSyncFn, config(next))
	began = time.Now()
	effects = s2.drainApplying(nil)
	if took := time.Since(began); took > 15*time.Second {
		t.Fatalf("the second fire took %s; the thin read should be immediate", took)
	}
	gets := fake.getsOf()
	if !slices.Contains(gets, "s-slow:metadata") {
		t.Fatalf("no metadata read of the slow message; gets %v", gets)
	}
	slow := mustGet(t, ds, googleGmailMsgKind, message(t, ds, "s-slow"))
	if slow.Properties["subject"] != "subject s-slow" || slow.Properties["body"] != nil || slow.Properties["payload"] != nil {
		t.Fatalf("the thin row = %v, want its subject and no body or payload", slow.Properties)
	}
	stamp = stampOf(effects, "acct-slow")
	if stamp == nil || stamp["gmailHistoryId"] != "9000" {
		t.Fatalf("second stamp = %v, want the watermark at 9000", stamp)
	}
	if resume, _ := stamp["gmailBackfillResume"].(map[string]any); len(resume) != 0 {
		t.Fatalf("second resume = %v, want nothing owed", resume)
	}
}

// message is the row id of a mirrored Gmail message.
func message(t *testing.T, ds substrate.Dataset, id string) string {
	t.Helper()
	for _, row := range listLive(t, ds, googleGmailMsgKind) {
		if row.Properties["messageId"] == id {
			return row.ID
		}
	}
	t.Fatalf("message %s is not mirrored", id)
	return ""
}

// TestGoogleGmailFifteenMinuteCadence verifies syncFrequency: "every15m" is skipped
// 5 minutes after syncing and due 15 minutes after syncing.
func TestGoogleGmailFifteenMinuteCadence(t *testing.T) {
	requirePython(t)
	t.Parallel()
	_, ds := newCoreDataset(t)
	install(t, ds, googleDir, nil)
	fake := &fakeGmailBoxes{boxes: map[string]*gmailBox{
		"tok-15m": {historyID: "9000", prefix: "m"},
	}}
	fake.start(t)
	mustPut(t, ds, substrate.PutInput{
		Kind: googleAccountKind, ID: "acct-15m", Properties: map[string]any{"enabledGmail": true},
	})
	config := func(props map[string]any) map[string]any {
		cfg := stepConfig(googleAccountKind, "acct-15m", props)
		cfg["inputs"] = map[string]any{"client": map[string]any{
			"properties": map[string]any{"apiBase": fake.ts.URL},
		}}
		return cfg
	}

	// 5 minutes since last sync: not due yet, makes zero API calls.
	baseRecent := syncProps(map[string]any{
		"enabledGmail": true, "syncFrequency": "every15m", "backfillDepth": "all",
		"gmailLastSyncedAt": ago(5 * time.Minute), "gmailBackfillAnchorAt": ago(48 * time.Hour),
		"gmailHistoryId": "9000", "tokenRef": "tok-15m",
	})
	newStepper(t, ds, googleGmailSyncFn, config(baseRecent)).drain(nil)
	if len(fake.callsOf("tok-15m")) != 0 {
		t.Fatalf("calls after 5m = %v, want none", fake.callsOf("tok-15m"))
	}

	// 15 minutes since last sync: due and syncs cleanly.
	baseDue := syncProps(map[string]any{
		"enabledGmail": true, "syncFrequency": "every15m", "backfillDepth": "all",
		"gmailLastSyncedAt": ago(15 * time.Minute), "gmailBackfillAnchorAt": ago(48 * time.Hour),
		"gmailHistoryId": "9000", "tokenRef": "tok-15m",
	})
	newStepper(t, ds, googleGmailSyncFn, config(baseDue)).drain(nil)
	if len(fake.callsOf("tok-15m")) == 0 {
		t.Fatal("calls after 15m = none, want scheduled sync to run")
	}
}
