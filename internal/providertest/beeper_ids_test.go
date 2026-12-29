package providertest

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
)

// Beeper Desktop numbers the messages it holds, and counts from one again when
// its local data is rebuilt. These tests hold that a number handed out again
// never makes one message of two, or two of one (decision record 0388).

// beeperHand writes a row as the sync does.
var beeperHand = substrate.FunctionActor(providersAuthority, "beeper", "messagessync")

// said is one message as Beeper's servers hold it: its place in the order, its
// time and its text stay the same whichever Desktop asks.
type said struct {
	chat    string
	order   int
	at      string
	text    string
	answers int // the order of the message it answers
	numbers int // its number in the Desktop in use, handed out by rebuild
	extra   map[string]any
}

// numberedDesktop is a Beeper Desktop over those messages. merged names the
// members of the one merged conversation, "room".
type numberedDesktop struct {
	fakeAPI
	messages []*said
	next     int
	merged   []string
	// openEnded says there is more on every page: the Desktop has not read the
	// whole history of the chat back.
	openEnded bool
}

func newNumberedDesktop(t *testing.T, messages ...*said) *numberedDesktop {
	t.Helper()
	f := &numberedDesktop{messages: messages}
	f.rebuild(500)
	f.serve(t, http.HandlerFunc(f.handle))
	return f
}

// rebuild is a Desktop whose local data is gone: it reads the messages again,
// newest first, and numbers them after last in the order it reads them.
func (f *numberedDesktop) rebuild(last int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next = last
	slices.SortFunc(f.messages, func(a, b *said) int { return cmp.Compare(b.order, a.order) })
	for _, m := range f.messages {
		f.next++
		m.numbers = f.next
	}
}

func (f *numberedDesktop) say(m *said) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	m.numbers = f.next
	f.messages = append([]*said{m}, f.messages...)
}

func (f *numberedDesktop) wire(m *said) map[string]any {
	out := map[string]any{
		"id": strconv.Itoa(m.numbers), "chatID": m.chat, "accountID": "network", "senderID": "@avery:example",
		"sortKey": strconv.Itoa(m.order), "timestamp": m.at, "text": m.text, "type": "TEXT",
	}
	for _, other := range f.messages {
		if m.answers != 0 && other.order == m.answers {
			out["linkedMessageID"] = strconv.Itoa(other.numbers)
		}
	}
	maps.Copy(out, m.extra)
	return out
}

func (f *numberedDesktop) in(chat string) []*said {
	var out []*said
	for _, m := range f.messages {
		if m.chat == chat || (chat == "room" && slices.Contains(f.merged, m.chat)) {
			out = append(out, m)
		}
	}
	return out
}

func (f *numberedDesktop) handle(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	if !bearer(w, r) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	chat := func() map[string]any {
		out := map[string]any{"id": "room", "accountID": "network", "title": "Garden club"}
		if len(f.merged) > 0 {
			out["merge"] = map[string]any{"chatIDs": f.merged}
		}
		return out
	}
	id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/chats/"), "/")
	switch {
	case r.URL.Path == "/v1/info":
		writeJSON(w, map[string]any{"app": map[string]any{"version": "4.0.0"}})
	case r.URL.Path == "/v1/accounts", r.URL.Path == "/v1/labels":
		writeJSON(w, []any{})
	case r.URL.Path == "/v1/bridges":
		writeJSON(w, map[string]any{"items": []any{}})
	case r.URL.Path == "/v1/chats":
		out := chat()
		if ms := f.in("room"); len(ms) > 0 {
			preview := f.wire(ms[0])
			// Beeper answers a merged conversation's preview under its own id.
			preview["chatID"] = "room"
			out["preview"] = preview
		}
		writeJSON(w, map[string]any{"items": []any{out}, "hasMore": false})
	case rest == "" && id == "room":
		writeJSON(w, chat())
	case rest == "messages":
		// The cursor is a sort key, as Beeper's is, and a page holds two.
		cursor, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
		var page []*said
		for _, m := range f.in(id) {
			if cursor == 0 || (r.URL.Query().Get("direction") == "before") == (m.order < cursor) && m.order != cursor {
				page = append(page, m)
			}
		}
		more := len(page) > 2
		if more && r.URL.Query().Get("direction") == "after" {
			page = page[len(page)-2:]
		} else if more {
			page = page[:2]
		}
		items := []any{}
		out := map[string]any{"hasMore": more || f.openEnded}
		for _, m := range page {
			items = append(items, f.wire(m))
		}
		if len(page) > 0 {
			out["newestCursor"], out["oldestCursor"] = strconv.Itoa(page[0].order), strconv.Itoa(page[len(page)-1].order)
		}
		out["items"] = items
		writeJSON(w, out)
	case strings.HasPrefix(rest, "messages/"):
		for _, m := range f.in(id) {
			if strconv.Itoa(m.numbers) == strings.TrimPrefix(rest, "messages/") {
				writeJSON(w, f.wire(m))
				return
			}
		}
		fallthrough
	default:
		w.WriteHeader(http.StatusNotFound)
		writeJSON(w, map[string]any{"message": "not found"})
	}
}

// walk runs one sync to its end the way the dispatcher does: the account is
// read again for every page.
func (f *numberedDesktop) walk(t *testing.T, ds substrate.Dataset, envelope map[string]any) {
	t.Helper()
	s := newStepper(t, ds, beeperSyncFn, nil)
	s.setEnvelope(envelope)
	var resume any
	for range 40 {
		s.setConfig(beeperConfig(f.ts.URL, beeperStored(t, ds)))
		_, _, cur := s.step(resume)
		s.apply()
		if cur == nil {
			return
		}
		resume = cur
	}
	t.Fatal("the walk did not end in 40 pages")
}

func (f *numberedDesktop) sync(t *testing.T, ds substrate.Dataset) {
	t.Helper()
	f.walk(t, ds, map[string]any{"record": map[string]any{"kind": beeperAccountKind, "id": beeperAccount}})
}

func (f *numberedDesktop) hint(t *testing.T, ds substrate.Dataset, body string) {
	t.Helper()
	f.walk(t, ds, map[string]any{"request": map[string]any{"body": map[string]any{"text": body}}})
}

// requireStored holds that each of the Desktop's messages is stored once, with
// its text, its number in use and what it answers, and answers the rows by order.
func (f *numberedDesktop) requireStored(t *testing.T, ds substrate.Dataset) map[string]*substrate.Record {
	t.Helper()
	rows := map[string]*substrate.Record{}
	for _, row := range listLive(t, ds, messageKind) {
		order, _ := row.Properties["sortKey"].(string)
		if rows[order] != nil {
			t.Fatalf("message %s is stored twice", order)
		}
		rows[order] = row
	}
	if len(rows) != len(f.messages) {
		t.Fatalf("%d messages stored, want %d", len(rows), len(f.messages))
	}
	for _, m := range f.messages {
		row := rows[strconv.Itoa(m.order)]
		if row == nil {
			t.Fatalf("message %d (%s) is not stored", m.order, m.text)
		}
		if row.Properties["text"] != m.text || row.Properties["messageId"] != strconv.Itoa(m.numbers) || row.Properties["isDeleted"] == true {
			t.Fatalf("message %d is stored as %v, want %q numbered %d", m.order, row.Properties, m.text, m.numbers)
		}
		want := []string{}
		if m.answers != 0 {
			want = append(want, rows[strconv.Itoa(m.answers)].ID)
		}
		if got := refIDs(row, "linkedMessage"); !slices.Equal(got, want) {
			t.Fatalf("message %d answers %v, want %v", m.order, got, want)
		}
	}
	return rows
}

func club() []*said {
	return []*said{
		{chat: "room", order: 101, at: "2026-03-01T10:00:00Z", text: "who brings the seeds"},
		{chat: "room", order: 102, at: "2026-03-01T10:01:00Z", text: "I do", answers: 101},
		{chat: "room", order: 103, at: "2026-03-02T09:00:00Z", text: "thank you", answers: 101},
	}
}

// THE FAULT. A Desktop rebuilt counts from one again, so the next message gets
// a number an old one is stored under. Both are kept, a message read again
// keeps its record, and a reply points at the message its new number names.
func TestBeeperANumberHandedOutAgainMakesANewMessage(t *testing.T) {
	ds := newBeeper(t)
	f := newNumberedDesktop(t, club()...)
	f.sync(t, ds)
	before := f.requireStored(t, ds)

	f.messages = f.messages[:1] // the rebuilt Desktop has read back one message so far
	f.rebuild(500)              // and the next number was message 102's
	f.say(&said{chat: "room", order: 104, at: "2026-03-05T08:00:00Z", text: "the seeds are up", answers: 103})
	f.sync(t, ds)
	f.sync(t, ds)

	rows := listLive(t, ds, messageKind)
	if len(rows) != 4 {
		t.Fatalf("%d messages stored, want the three of before and the new one", len(rows))
	}
	for order, was := range before {
		if now := mustGet(t, ds, messageKind, was.ID); now.Properties["text"] != was.Properties["text"] {
			t.Fatalf("message %s now reads %v, want %v", order, now.Properties["text"], was.Properties["text"])
		}
	}
	for _, row := range rows {
		if row.Properties["sortKey"] == "104" && !slices.Equal(refIDs(row, "linkedMessage"), []string{before["103"].ID}) {
			t.Fatalf("the new message answers %v, want message 103", refIDs(row, "linkedMessage"))
		}
	}
}

// legacyRow stores a message the way version 36 did: under an id of its chat
// and number.
func legacyRow(t *testing.T, ds substrate.Dataset, m *said, number int) string {
	t.Helper()
	chat := runner.ExternalID("beeper", beeperAccount, "chat/"+m.chat)
	mustPutAs(t, ds, beeperHand, substrate.PutInput{Kind: chatKind, ID: chat, Properties: map[string]any{
		"account": beeperAccount, "chatId": m.chat,
	}})
	id := runner.ExternalID("beeper", beeperAccount, fmt.Sprintf("message/%s/%d", m.chat, number))
	mustPutAs(t, ds, beeperHand, substrate.PutInput{Kind: messageKind, ID: id, Properties: map[string]any{
		"account": beeperAccount, "chat": chat, "messageId": strconv.Itoa(number),
		"sortKey": strconv.Itoa(m.order), "at": m.at, "text": m.text,
	}})
	return id
}

// Rows from before keep their ids whatever number their message has now, and an
// edit read later lands on them. Nothing is imported a second time.
func TestBeeperMessagesFromBeforeKeepTheirRecords(t *testing.T) {
	ds := newBeeper(t)
	messages := club()
	kept := map[string]string{
		"101": legacyRow(t, ds, messages[0], 7),  // another number now
		"103": legacyRow(t, ds, messages[2], 1),  // the same number
		"102": legacyRow(t, ds, messages[1], 88), // another number now
	}
	messages[1].text = "I do, on Sunday"
	messages[1].extra = map[string]any{"editedTimestamp": "2026-03-01T10:05:00Z"}
	f := newNumberedDesktop(t, messages...)
	f.sync(t, ds)
	for order, row := range f.requireStored(t, ds) {
		if row.ID != kept[order] {
			t.Errorf("message %s moved to %s, want it to stay at %s", order, row.ID, kept[order])
		}
	}
}

// The one command after the upgrade: `rereadMessagesFrom` on the account brings
// back the messages a repeated number replaced, clears what the newer message
// kept of the older one, and ends once every chat has been read.
func TestBeeperRereadBringsReplacedMessagesBack(t *testing.T) {
	ds := newBeeper(t)
	messages := club()
	// What version 36 left: message 103 written over message 101, whose
	// attachment stayed.
	kept := legacyRow(t, ds, messages[2], 1)
	mustPutAs(t, ds, beeperHand, substrate.PutInput{Kind: messageKind, ID: kept, Properties: map[string]any{
		"attachments": []any{map[string]any{"fileName": "seeds.pdf"}},
	}})
	chat := runner.ExternalID("beeper", beeperAccount, "chat/room")
	mustPutAs(t, ds, beeperHand, substrate.PutInput{
		Kind: beeperChatsync, ID: runner.ExternalID("beeper", beeperAccount, "chatsync/room"),
		Properties: map[string]any{"chat": chat, "backfillComplete": true, "newestCursor": "103", "oldestCursor": "101"},
	})
	f := newNumberedDesktop(t, messages...)
	f.sync(t, ds)
	if n := len(listLive(t, ds, messageKind)); n != 1 {
		t.Fatalf("an ordinary walk left %d messages, want the one it started with", n)
	}

	mustPut(t, ds, substrate.PutInput{
		Kind: beeperAccountKind, ID: beeperAccount,
		Properties: map[string]any{"rereadMessagesFrom": "2026-02-01T00:00:00Z"},
	})
	f.sync(t, ds)
	if st := beeperStored(t, ds); st["rereadMessagesFrom"] == nil || st["rereadMessagesDone"] != st["rereadMessagesFrom"] {
		t.Fatalf("the re-read is answered %v, want %v", st["rereadMessagesDone"], st["rereadMessagesFrom"])
	}
	row := f.requireStored(t, ds)["103"]
	if row.ID != kept || row.Properties["attachments"] != nil {
		t.Fatalf("message 103 is %s with %v, want its record kept and the attachment gone", row.ID, row.Properties["attachments"])
	}
	asked := len(f.seen())
	f.sync(t, ds)
	again := strings.Join(f.seen()[asked:], "\n")
	if strings.Contains(again, "direction=before") || !strings.Contains(again, "cursor=103") {
		t.Fatalf("an answered re-read ran again:\n%s", again)
	}
}

// After a rebuild the reconcile does not ask for old messages by their old
// numbers: the 404 it got for them marked them deleted and wiped their text.
func TestBeeperANewDesktopDeletesNothing(t *testing.T) {
	ds := newBeeperLive(t)
	f := newNumberedDesktop(t, club()...)
	f.sync(t, ds)
	f.requireStored(t, ds)

	gone := f.messages[2]
	f.messages = f.messages[:2]
	stale := strconv.Itoa(gone.numbers)
	f.rebuild(0)
	f.hint(t, ds, `{"version":1,"chatID":"room"}`)
	f.hint(t, ds, `{"version":1,"chatID":"room","event":true,"ids":["`+stale+`"]}`)
	if lost := deletedMessages(t, ds); len(lost) > 0 {
		t.Fatalf("messages %v were marked deleted", lost)
	}

	// Once its message has been read again the number is one of this Desktop's,
	// and a deletion is believed.
	f.say(gone)
	f.hint(t, ds, `{"version":1,"chatID":"room"}`)
	f.requireStored(t, ds)
	f.messages = f.messages[1:]
	f.hint(t, ds, `{"version":1,"chatID":"room"}`)
	if lost := deletedMessages(t, ds); !slices.Equal(lost, []string{"101"}) {
		t.Fatalf("messages %v are deleted, want the one Beeper no longer has", lost)
	}
}

func newBeeperLive(t *testing.T) substrate.Dataset {
	t.Helper()
	ds := newBeeper(t)
	mustPut(t, ds, substrate.PutInput{
		Kind: beeperAccountKind, ID: beeperAccount,
		Properties: map[string]any{"liveUpdates": true},
	})
	return ds
}

// deletedMessages is the sort keys of the messages marked deleted or without
// their text.
func deletedMessages(t *testing.T, ds substrate.Dataset) (lost []string) {
	t.Helper()
	for _, row := range listLive(t, ds, messageKind) {
		if row.Properties["isDeleted"] == true || row.Properties["text"] == nil {
			lost = append(lost, fmt.Sprint(row.Properties["sortKey"]))
		}
	}
	slices.Sort(lost)
	return lost
}

// rebuiltEmpty is a repository with the club's messages, and a rebuilt Desktop
// that has read none of them back and numbers after last.
func rebuiltEmpty(t *testing.T, last int) (*numberedDesktop, substrate.Dataset) {
	t.Helper()
	ds := newBeeperLive(t)
	f := newNumberedDesktop(t, club()...) // 103 is number 501, 102 is 502, 101 is 503
	f.sync(t, ds)
	f.requireStored(t, ds)
	f.messages = nil
	f.rebuild(last)
	return f, ds
}

const liveHint = `{"version":1,"chatID":"room"}`

func deletedHint(m *said) string {
	return `{"version":1,"chatID":"room","event":true,"ids":["` + strconv.Itoa(m.numbers) + `"]}`
}

// The rebuilt Desktop holds no message that is stored, so nothing shows that its
// numbers are new ones. Its 404 for the old numbers is not believed.
func TestBeeperANewDesktopThatHoldsNoOldMessageDeletesNothing(t *testing.T) {
	for name, tc := range map[string]struct{ new, openEnded bool }{
		"no message":                            {},
		"no message, more to come":              {openEnded: true},
		"only a new message":                    {new: true},
		"only a new message, with more to come": {new: true, openEnded: true},
	} {
		t.Run(name, func(t *testing.T) {
			f, ds := rebuiltEmpty(t, 0)
			f.openEnded = tc.openEnded
			if tc.new {
				f.say(&said{chat: "room", order: 104, at: "2026-03-05T08:00:00Z", text: "the seeds are up"})
			}
			f.hint(t, ds, liveHint)
			f.hint(t, ds, liveHint)
			if lost := deletedMessages(t, ds); len(lost) > 0 {
				t.Fatalf("messages %v were marked deleted, though Beeper still has them", lost)
			}
		})
	}
}

// Someone deletes a message whose number an old message is stored under: the
// old one stays, whether the new one was ever stored or not.
func TestBeeperADeletedNumberIsItsLastHolders(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(*numberedDesktop, substrate.Dataset, *said)
		want   []string
	}{
		"never stored": {before: func(*numberedDesktop, substrate.Dataset, *said) {}},
		"stored by an event": {
			before: func(f *numberedDesktop, ds substrate.Dataset, m *said) { f.hint(t, ds, deletedHint(m)) },
			want:   []string{"105"},
		},
		"stored by a walk": {
			// The walk writes it first, as the chat's preview. Nothing written
			// no later vouches for its number, so it stays too.
			before: func(f *numberedDesktop, ds substrate.Dataset, _ *said) { f.sync(t, ds) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, ds := rebuiltEmpty(t, 500)
			f.say(&said{chat: "room", order: 104, at: "2026-03-05T08:00:00Z", text: "the seeds are up"})
			gone := &said{chat: "room", order: 105, at: "2026-03-05T08:01:00Z", text: "wrong chat, sorry"}
			f.say(gone) // number 502, as 102 was
			tc.before(f, ds, gone)
			f.messages = f.messages[1:]
			f.hint(t, ds, deletedHint(gone))
			if lost := deletedMessages(t, ds); !slices.Equal(lost, tc.want) {
				t.Fatalf("messages %v are deleted, want %v", lost, tc.want)
			}
		})
	}
}

// A deletion no row beside it vouches for is believed after one more read: here
// every message of the chat is gone, and the witness is in another.
func TestBeeperAWholeChatThatWasClearedIsDeleted(t *testing.T) {
	ds := newBeeperLive(t)
	f := newNumberedDesktop(t, append(club(), &said{
		chat: "other", order: 90, at: "2026-02-01T10:00:00Z", text: "see you there",
	})...)
	legacyRow(t, ds, f.messages[3], f.messages[3].numbers)
	f.sync(t, ds)
	f.messages = f.messages[3:]
	f.hint(t, ds, liveHint)
	if lost := deletedMessages(t, ds); !slices.Equal(lost, []string{"101", "102", "103"}) {
		t.Fatalf("messages %v are deleted, want the three of the chat", lost)
	}
}

// A reply names a number an old message is stored under too. It links to the
// message the number names now, stored or not.
func TestBeeperAReplyLinksToTheMessageOfTheNewNumber(t *testing.T) {
	for name, stored := range map[string]bool{"stored": true, "not stored yet": false} {
		for _, live := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, live %t", name, live), func(t *testing.T) {
				f, ds := rebuiltEmpty(t, 501)
				read := func() {
					if live {
						f.hint(t, ds, liveHint)
					} else {
						f.sync(t, ds)
					}
				}
				f.say(&said{chat: "room", order: 104, at: "2026-03-05T08:00:00Z", text: "the seeds are up"}) // 502, as 102 was
				if stored {
					read()
				}
				f.say(&said{chat: "room", order: 105, at: "2026-03-05T08:30:00Z", text: "how nice"})
				f.say(&said{chat: "room", order: 106, at: "2026-03-05T09:00:00Z", text: "lovely", answers: 104})
				read()
				f.sync(t, ds)
				rows := map[string]*substrate.Record{}
				for _, row := range listLive(t, ds, messageKind) {
					rows[fmt.Sprint(row.Properties["sortKey"])] = row
				}
				if got := refIDs(rows["106"], "linkedMessage"); !slices.Equal(got, []string{rows["104"].ID}) {
					t.Fatalf("the reply to 104 links to %v, want %s and not 102, %s", got, rows["104"].ID, rows["102"].ID)
				}
			})
		}
	}
}

// The owner's own message gets the network's time and place when it is
// confirmed, however late and on whatever attempt. It stays one message.
func TestBeeperAnOwnMessageConfirmedLateIsOneMessage(t *testing.T) {
	for name, tc := range map[string]struct{ first, at string }{
		"confirmed in a minute":            {"PENDING", "2026-03-05T08:01:00Z"},
		"failed and sent again":            {"FAIL_RETRIABLE", "2026-03-05T08:01:00Z"},
		"given up on and sent again later": {"FAIL_PERMANENT", "2026-03-06T10:00:00Z"},
		"offline for two hours":            {"PENDING", "2026-03-05T10:00:00Z"},
	} {
		t.Run(name, func(t *testing.T) {
			ds := newBeeperLive(t)
			f := newNumberedDesktop(t, club()...)
			f.sync(t, ds)
			sent := func(status string) map[string]any {
				return map[string]any{"isSender": true, "sendStatus": map[string]any{"status": status}}
			}
			own := &said{chat: "room", order: 104, at: "2026-03-05T08:00:00Z", text: "I bring the pots", extra: sent(tc.first)}
			f.say(own)
			f.hint(t, ds, liveHint)
			own.order, own.at, own.extra = 110, tc.at, sent("SUCCESS")
			f.hint(t, ds, liveHint)
			f.sync(t, ds)
			f.requireStored(t, ds)
		})
	}
}

// A failed message's number, handed out again by a rebuilt Desktop, makes a new
// message all the same.
func TestBeeperAnotherOwnMessageOnAFailedOnesNumberIsNew(t *testing.T) {
	ds := newBeeperLive(t)
	f := newNumberedDesktop(t, club()...)
	f.sync(t, ds)
	failed := &said{chat: "room", order: 104, at: "2026-03-05T08:00:00Z", text: "I bring the pots", extra: map[string]any{
		"isSender": true, "sendStatus": map[string]any{"status": "FAIL_PERMANENT"},
	}}
	f.say(failed)
	f.hint(t, ds, liveHint)
	f.messages = nil
	f.rebuild(failed.numbers - 1)
	f.say(&said{chat: "room", order: 120, at: "2026-04-01T08:00:00Z", text: "who has a spade", extra: map[string]any{"isSender": true}})
	f.hint(t, ds, liveHint)
	texts := []string{}
	for _, row := range listLive(t, ds, messageKind) {
		texts = append(texts, fmt.Sprint(row.Properties["text"]))
	}
	if len(texts) != 5 || !slices.Contains(texts, failed.text) || !slices.Contains(texts, "who has a spade") {
		t.Fatalf("stored %q, want the failed message and the new one", texts)
	}
}

// A re-read brings back what was stored once. What the chat's first walk left
// out, because the account's backfill depth ended before it, stays out.
func TestBeeperRereadStopsWhereTheChatWasReadTo(t *testing.T) {
	ds := newBeeper(t)
	mustPut(t, ds, substrate.PutInput{
		Kind: beeperAccountKind, ID: beeperAccount,
		Properties: map[string]any{"backfillDepth": "last30d"},
	})
	day := func(n int) string {
		return time.Now().UTC().AddDate(0, 0, -n).Truncate(time.Second).Format(time.RFC3339)
	}
	// A page holds two, so the walk stops at the page that reaches the depth.
	f := newNumberedDesktop(t,
		&said{chat: "room", order: 101, at: day(200), text: "one"},
		&said{chat: "room", order: 102, at: day(190), text: "two"},
		&said{chat: "room", order: 103, at: day(180), text: "three"},
		&said{chat: "room", order: 104, at: day(170), text: "four"},
		&said{chat: "room", order: 105, at: day(2), text: "five"},
		&said{chat: "room", order: 106, at: day(1), text: "six"},
	)
	f.sync(t, ds)
	before := len(listLive(t, ds, messageKind))
	mustPut(t, ds, substrate.PutInput{
		Kind: beeperAccountKind, ID: beeperAccount,
		Properties: map[string]any{"rereadMessagesFrom": day(300)},
	})
	f.sync(t, ds)
	if after := len(listLive(t, ds, messageKind)); before != 4 || after != before {
		t.Fatalf("%d messages before the re-read and %d after, want 4 and 4", before, after)
	}
	if st := beeperStored(t, ds); st["rereadMessagesDone"] != st["rereadMessagesFrom"] {
		t.Fatalf("the re-read is answered %v, want %v", st["rereadMessagesDone"], st["rereadMessagesFrom"])
	}
}

// A merged conversation's preview is the message its member holds, not a copy
// of it under the conversation.
func TestBeeperAMergedPreviewIsOneMessage(t *testing.T) {
	ds := newBeeper(t)
	messages := club()
	for _, m := range messages {
		m.chat = "member"
	}
	f := newNumberedDesktop(t, messages...)
	f.merged = []string{"member"}
	f.sync(t, ds)
	f.sync(t, ds)
	rows := f.requireStored(t, ds)
	for _, chat := range listLive(t, ds, chatKind) {
		if chat.Properties["chatId"] == "room" && !slices.Equal(refIDs(chat, "preview"), []string{rows["103"].ID}) {
			t.Fatalf("the conversation's preview is %v, want message 103", refIDs(chat, "preview"))
		}
	}
}
