package providertest

// The Slack bundle's two callables against the loopback Slack: `readmessages`,
// which reads one conversation or thread at the moment of the call, and the
// permalink `postmessage` answers. Where a read needs the mirror (a name,
// whose token it is) the case runs one sync first.

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

const (
	slackReadFn      = slackPackage + "/readmessages"
	slackPostFn      = slackPackage + "/postmessage"
	slackMessageKind = slackPackage + "/message"
)

// slackReplyBy is one reply in the thread under parent, by the given user.
func slackReplyBy(ts, user, parent string) map[string]any {
	m := slackMessage(ts, user)
	m["thread_ts"] = parent
	return m
}

// slackRoot is a thread's first message as Slack marks one: its thread_ts is
// its own ts.
func slackRoot(ts, user string) map[string]any {
	return slackReplyBy(ts, user, ts)
}

// scriptThread answers conversations.replies for one thread the way Slack
// does: the first message at the head, then the replies later than `oldest`,
// oldest first, and a reply's own ts answers that one message. page bounds
// how many replies one answer carries (0 for all); what is left is behind a
// cursor when cursors is true, else behind `has_more` alone.
func scriptThread(f *fakeSlack, channel string, thread []map[string]any, page int, cursors bool) {
	root := thread[0]["ts"].(string)
	f.script["conversations.replies"] = func(w http.ResponseWriter, q url.Values) bool {
		if q.Get("channel") != channel {
			return false
		}
		if ts := q.Get("ts"); ts != root {
			var one []map[string]any
			for _, m := range thread {
				if m["ts"] == ts {
					one = append(one, m)
				}
			}
			if one == nil {
				writeJSON(w, map[string]any{"ok": false, "error": "thread_not_found"})
				return true
			}
			writeJSON(w, map[string]any{"ok": true, "has_more": false, "messages": one})
			return true
		}
		var replies []map[string]any
		for _, m := range thread[1:] {
			if m["ts"].(string) > q.Get("oldest") {
				replies = append(replies, m)
			}
		}
		start, _ := strconv.Atoi(q.Get("cursor"))
		start = min(start, len(replies))
		end := len(replies)
		if page > 0 {
			end = min(start+page, len(replies))
		}
		out := map[string]any{
			"ok": true, "has_more": end < len(replies),
			"messages": append([]map[string]any{thread[0]}, replies[start:end]...),
		}
		if cursors && end < len(replies) {
			out["response_metadata"] = map[string]any{"next_cursor": strconv.Itoa(end)}
		}
		writeJSON(w, out)
		return true
	}
}

// scriptWindowedThread answers conversations.replies as a Slack that holds
// EVERY message to `oldest` would, the thread's first message and a reply
// asked for by its own ts included. The function is written to answer right
// against either reading of the parameter, and this is the stricter one.
func scriptWindowedThread(f *fakeSlack, channel string, thread []map[string]any) {
	root := thread[0]["ts"].(string)
	f.script["conversations.replies"] = func(w http.ResponseWriter, q url.Values) bool {
		if q.Get("channel") != channel {
			return false
		}
		msgs := []map[string]any{}
		for _, m := range thread {
			ts := m["ts"].(string)
			if (q.Get("ts") == root || q.Get("ts") == ts) && ts > q.Get("oldest") {
				msgs = append(msgs, m)
			}
		}
		if limit, err := strconv.Atoi(q.Get("limit")); err == nil && limit < len(msgs) {
			msgs = msgs[:limit]
		}
		writeJSON(w, map[string]any{"ok": true, "has_more": false, "messages": msgs})
		return true
	}
}

// scriptHistory answers conversations.history for one channel the way Slack
// does: newest first, inside (oldest, latest), `limit` at most. page bounds an
// answer below the limit asked (0 for none), which Slack says it may do; what
// is left is behind a cursor when cursors is true, else behind `has_more`.
func scriptHistory(f *fakeSlack, channel string, msgs []map[string]any, page int, cursors bool) {
	f.script["conversations.history"] = func(w http.ResponseWriter, q url.Values) bool {
		if q.Get("channel") != channel {
			return false
		}
		var in []map[string]any
		for _, m := range msgs {
			ts := m["ts"].(string)
			if o := q.Get("oldest"); o != "" && ts <= o {
				continue
			}
			if l := q.Get("latest"); l != "" && ts >= l {
				continue
			}
			in = append(in, m)
		}
		slices.SortFunc(in, func(a, b map[string]any) int {
			return strings.Compare(b["ts"].(string), a["ts"].(string))
		})
		start, _ := strconv.Atoi(q.Get("cursor"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit <= 0 {
			limit = 100
		}
		if page > 0 {
			limit = min(limit, page)
		}
		start = min(start, len(in))
		end := min(start+limit, len(in))
		out := map[string]any{"ok": true, "has_more": end < len(in), "messages": in[start:end]}
		if cursors && end < len(in) {
			out["response_metadata"] = map[string]any{"next_cursor": strconv.Itoa(end)}
		}
		writeJSON(w, out)
		return true
	}
}

// slackRead calls readmessages, which may write nothing, and returns its
// answer.
func slackRead(t *testing.T, ds substrate.Dataset, input map[string]any) map[string]any {
	t.Helper()
	out, applied, err := ds.CallFunction(context.Background(), substrate.ActorPerson, slackReadFn, input)
	if err != nil {
		t.Fatalf("readmessages %v: %v", input, err)
	}
	if applied != 0 {
		t.Fatalf("readmessages %v applied %d effects; it writes none", input, applied)
	}
	answer, _ := out.(map[string]any)
	if _, ok := answer["through"].(string); !ok {
		t.Fatalf("readmessages %v answered no `through`: %v", input, out)
	}
	return answer
}

// readMessages is an answer's messages, in order.
func readMessages(t *testing.T, answer map[string]any) []map[string]any {
	t.Helper()
	list, ok := answer["messages"].([]any)
	if !ok {
		t.Fatalf("the answer holds no messages list: %v", answer)
	}
	out := make([]map[string]any, len(list))
	for i, m := range list {
		out[i], _ = m.(map[string]any)
	}
	return out
}

// readTS is the ts of each message an answer holds, in order.
func readTS(t *testing.T, answer map[string]any) []string {
	t.Helper()
	var out []string
	for _, m := range readMessages(t, answer) {
		ts, _ := m["ts"].(string)
		out = append(out, ts)
	}
	return out
}

// wantRead holds an answer to the ts it should carry, in order, and to its
// `more`.
func wantRead(t *testing.T, what string, answer map[string]any, more bool, ts ...string) {
	t.Helper()
	if got := readTS(t, answer); !slices.Equal(got, ts) {
		t.Fatalf("%s: messages %v, want %v", what, got, ts)
	}
	if answer["more"] != more {
		t.Fatalf("%s: more is %v, want %v", what, answer["more"], more)
	}
}

// lastQuery is the query of the last call the fake served for one method.
func (f *fakeSlack) lastQuery(method string) url.Values {
	f.fakeAPI.mu.Lock()
	defer f.fakeAPI.mu.Unlock()
	for i := len(f.paths) - 1; i >= 0; i-- {
		if f.paths[i] == "/api/"+method {
			q, _ := url.ParseQuery(f.queries[i])
			return q
		}
	}
	return nil
}

// TestSlackReadMessagesReadsAThreadFromSlack: a thread whose replies the
// mirror never held (a first reply to a parent the walk saw without any) is
// read whole from Slack, oldest first, each message with its author's
// mirrored name and whether the token's user wrote it. `after` cuts by a ts
// or by the instant the mirror prints for it, the thread's first message
// goes with what is not later, and the limit keeps the newest.
func TestSlackReadMessagesReadsAThreadFromSlack(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	const parent, mine, theirs = "1700000000.000100", "1700000060.000200", "1700000120.000300"
	f.users = []map[string]any{slackUser("U1")}
	f.channels = []map[string]any{slackChannel("C1")}
	root := slackRoot(parent, "U1")
	f.history["C1"] = []map[string]any{root}
	scriptThread(f, "C1", []map[string]any{root, slackReplyBy(mine, slackOwner, parent), slackReplyBy(theirs, "U1", parent)}, 0, false)
	slackSetup(t, ds, f)
	slackRun(t, ds, f, nil)
	if n := countLive(t, ds, slackMessageKind); n != 1 {
		t.Fatalf("the walk mirrored %d messages, want the parent alone: the replies must come from Slack", n)
	}

	whole := slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent})
	wantRead(t, "the whole thread", whole, false, parent, mine, theirs)
	msgs := readMessages(t, whole)
	for i, want := range []map[string]any{
		{"at": "2023-11-14T22:13:20.0001Z", "mine": false, "id": "U1", "name": "User U1"},
		{"at": "2023-11-14T22:14:20.0002Z", "mine": true, "id": slackOwner, "name": "User " + slackOwner},
		{"at": "2023-11-14T22:15:20.0003Z", "mine": false, "id": "U1", "name": "User U1"},
	} {
		who, _ := msgs[i]["user"].(map[string]any)
		if msgs[i]["at"] != want["at"] || msgs[i]["mine"] != want["mine"] || who["id"] != want["id"] || who["name"] != want["name"] {
			t.Fatalf("message %d is %v, want %v", i, msgs[i], want)
		}
		if msgs[i]["threadTs"] != parent || msgs[i]["text"] != "message "+msgs[i]["ts"].(string) {
			t.Fatalf("message %d carries thread %v and text %q", i, msgs[i]["threadTs"], msgs[i]["text"])
		}
	}
	if whole["through"] != "2023-11-14T22:15:20.0003Z" {
		t.Fatalf("through is %v, want the newest message's instant", whole["through"])
	}
	if q := f.lastQuery("conversations.replies"); q.Get("ts") != parent || q.Has("oldest") {
		t.Fatalf("the whole thread was asked for with %v", q)
	}

	// Later than the owner's reply, by its ts and by the instant the engine
	// prints for it: one message, and the thread's first message left out.
	for _, after := range []string{mine, "2023-11-14T22:14:20.0002Z", "2023-11-15T00:14:20.000200+02:00"} {
		since := slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "after": after})
		wantRead(t, "after "+after, since, false, theirs)
		if q := f.lastQuery("conversations.replies"); q.Get("oldest") != mine {
			t.Fatalf("after %s asked Slack for oldest=%q, want %s", after, q.Get("oldest"), mine)
		}
	}

	// Nothing later than the newest: no message, and a `through` that is
	// what was asked after, which is all an empty read knows.
	quiet := slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "after": theirs})
	wantRead(t, "after the newest", quiet, false)
	if quiet["through"] != "2023-11-14T22:15:20.0003Z" {
		t.Fatalf("an empty read's through is %v, want `after` itself as an instant", quiet["through"])
	}

	// The limit keeps the newest and says what it cut.
	wantRead(t, "limit 1", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "limit": 1}), true, theirs)
	wantRead(t, "limit 2 after the parent", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "after": parent, "limit": 2}), false, mine, theirs)

	// A reply's ts reads the thread the reply is in, not that one message.
	wantRead(t, "a reply's ts", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": mine}), false, parent, mine, theirs)
	wantRead(t, "a reply's ts, after itself", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": mine, "after": mine}), false, theirs)

	// A Slack that holds the asked message to `oldest` too answers a reply's
	// ts with nothing once `after` reaches it. One call without the window
	// says it is a reply, and its thread is read.
	scriptWindowedThread(f, "C1", []map[string]any{root, slackReplyBy(mine, slackOwner, parent), slackReplyBy(theirs, "U1", parent)})
	wantRead(t, "windowed: the thread after a reply", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "after": mine}), false, theirs)
	before := f.callsTo("conversations.replies")
	wantRead(t, "windowed: a reply's ts, after itself", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": mine, "after": mine}), false, theirs)
	if n := f.callsTo("conversations.replies") - before; n != 3 {
		t.Fatalf("a reply's ts the window left out took %d calls, want the read, the one that says what it is, and its thread's", n)
	}
	wantRead(t, "windowed: a reply's ts, after the newest", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": mine, "after": theirs}), false)
	wantRead(t, "windowed: the whole thread", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent}), false, parent, mine, theirs)

	if n := countLive(t, ds, slackMessageKind); n != 1 {
		t.Fatalf("the reads left %d mirrored messages, want the 1 the walk wrote", n)
	}
}

// TestSlackReadMessagesWalksAThreadToItsEnd: Slack answers a thread oldest
// first, so the newest replies are behind every page. The read follows a
// cursor, and a `has_more` with no cursor by window from the newest reply the
// page carried.
func TestSlackReadMessagesWalksAThreadToItsEnd(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	const parent = "1700000000.000100"
	thread := []map[string]any{slackRoot(parent, "U1")}
	var want []string
	for i := 1; i <= 5; i++ {
		ts := "17000000" + strconv.Itoa(10*i) + ".000100"
		thread = append(thread, slackReplyBy(ts, "U1", parent))
		want = append(want, ts)
	}
	slackSetup(t, ds, f)
	for _, cursors := range []bool{true, false} {
		scriptThread(f, "C1", thread, 2, cursors)
		before := f.callsTo("conversations.replies")
		all := slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "after": parent})
		wantRead(t, "five replies two a page", all, false, want...)
		if n := f.callsTo("conversations.replies") - before; n != 3 {
			t.Fatalf("cursors=%v: the thread took %d calls, want 3 pages", cursors, n)
		}
		wantRead(t, "the newest two of five", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "limit": 2}), true, want[3:]...)
	}
}

// TestSlackReadMessagesNeverMovesAThreadsWindowBack: a Slack that says
// `has_more` with no cursor on a thread's last page too answers the window
// after it with the thread's first message alone, which heads every answer.
// The read ends there with every reply. The unfixed body took that first
// message for the newest the page carried, moved its window back to the
// start of the thread, read all of it again and refused at its page limit.
func TestSlackReadMessagesNeverMovesAThreadsWindowBack(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	const parent = "1700000000.000100"
	thread := []map[string]any{slackRoot(parent, "U1")}
	var want []string
	for i := 1; i <= 5; i++ {
		ts := "17000000" + strconv.Itoa(10*i) + ".000100"
		thread = append(thread, slackReplyBy(ts, "U1", parent))
		want = append(want, ts)
	}
	slackSetup(t, ds, f)
	// Two replies a page behind the window, and `has_more` on every answer.
	f.script["conversations.replies"] = func(w http.ResponseWriter, q url.Values) bool {
		var replies []map[string]any
		for _, m := range thread[1:] {
			if m["ts"].(string) > q.Get("oldest") {
				replies = append(replies, m)
			}
		}
		replies = replies[:min(2, len(replies))]
		writeJSON(w, map[string]any{
			"ok": true, "has_more": true,
			"messages": append([]map[string]any{thread[0]}, replies...),
		})
		return true
	}
	before := f.callsTo("conversations.replies")
	wantRead(t, "a thread whose every page says has_more", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent, "after": parent}), false, want...)
	if n := f.callsTo("conversations.replies") - before; n != 4 {
		t.Fatalf("the thread took %d calls, want the three pages of replies and the one that held nothing later", n)
	}
	if q := f.lastQuery("conversations.replies"); q.Get("oldest") != want[4] {
		t.Fatalf("the last window started at %q, want the newest reply %s", q.Get("oldest"), want[4])
	}
	wantRead(t, "the whole thread, has_more on every page", slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": parent}), false, append([]string{parent}, want...)...)
}

// TestSlackReadMessagesReadsAConversationNewestFirst: with no thread the
// conversation's own messages are read, newest first and with no `oldest`, so
// one page holds the newest however many are later than `after`; one message
// past the limit is what says there are more. A page shorter than asked is
// followed, by cursor or by window.
func TestSlackReadMessagesReadsAConversationNewestFirst(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	ts := []string{"1700000010.000100", "1700000020.000100", "1700000030.000100", "1700000040.000100", "1700000050.000100"}
	var msgs []map[string]any
	for i, at := range ts {
		user := "U1"
		if i == 3 {
			user = slackOwner
		}
		msgs = append(msgs, slackMessage(at, user))
	}
	slackSetup(t, ds, f)

	scriptHistory(f, "D1", msgs, 0, false)
	wantRead(t, "every message", slackRead(t, ds, map[string]any{"channel": "D1"}), false, ts...)
	newest := slackRead(t, ds, map[string]any{"channel": "D1", "limit": 2})
	wantRead(t, "the newest two", newest, true, ts[3:]...)
	if q := f.lastQuery("conversations.history"); q.Get("limit") != "3" || q.Has("oldest") {
		t.Fatalf("the newest two were asked for with %v, want limit=3 and no oldest", q)
	}
	if got := readMessages(t, newest); got[0]["mine"] != true || got[1]["mine"] != false {
		t.Fatalf("mine is %v then %v, want the owner's message alone", got[0]["mine"], got[1]["mine"])
	}
	if newest["through"] != "2023-11-14T22:14:10.0001Z" {
		t.Fatalf("through is %v, want the newest message's instant", newest["through"])
	}
	wantRead(t, "after the third", slackRead(t, ds, map[string]any{"channel": "D1", "after": ts[2]}), false, ts[3:]...)
	wantRead(t, "after the first, two at most", slackRead(t, ds, map[string]any{"channel": "D1", "after": ts[0], "limit": 2}), true, ts[3:]...)
	wantRead(t, "after the newest", slackRead(t, ds, map[string]any{"channel": "D1", "after": ts[4]}), false)

	// No walk has run, so the account names no user: Slack said whose token
	// it is, and with no mirror a name is the id.
	if n := f.callsTo("auth.test"); n == 0 {
		t.Fatal("no walk has run and auth.test was never asked whose token this is")
	}
	if who, _ := readMessages(t, newest)[1]["user"].(map[string]any); who["id"] != "U1" || who["name"] != "U1" {
		t.Fatalf("an author the mirror does not hold is %v, want the id for both", who)
	}

	for _, cursors := range []bool{true, false} {
		scriptHistory(f, "D1", msgs, 1, cursors)
		before := f.callsTo("conversations.history")
		wantRead(t, "one message a page", slackRead(t, ds, map[string]any{"channel": "D1", "limit": 2}), true, ts[3:]...)
		if n := f.callsTo("conversations.history") - before; n != 3 {
			t.Fatalf("cursors=%v: two of five, one a page, took %d calls, want 3", cursors, n)
		}
		wantRead(t, "one a page, after the third", slackRead(t, ds, map[string]any{"channel": "D1", "after": ts[2]}), false, ts[3:]...)
	}
}

// TestSlackReadMessagesSaysHowFarAnEmptyReadReached: a read that finds nothing
// answers a `through` it can stand behind. With `after` given it is `after`
// itself, as an instant, so it is never earlier than `after` and never later
// than what the read knows. With none it is the `Date` of Slack's answer less
// five seconds, and an answer that carries no `Date` is refused: this
// machine's clock is never the answer. The unfixed body answered the `Date`
// whole in both cases, and its own clock, read as a float, where there was
// none.
func TestSlackReadMessagesSaysHowFarAnEmptyReadReached(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	const parent, reply = "1700000000.000100", "1700000060.000200"
	slackSetup(t, ds, f)
	root := slackRoot(parent, "U1")
	scriptThread(f, "C1", []map[string]any{root, slackReplyBy(reply, "U1", parent)}, 0, false)
	scriptHistory(f, "C1", []map[string]any{root}, 0, false)
	for _, tc := range []struct{ after, through string }{
		{reply, "2023-11-14T22:14:20.0002Z"},
		{"2023-11-14T22:14:20.0002Z", "2023-11-14T22:14:20.0002Z"},
		{"2024-01-01T00:00:00Z", "2024-01-01T00:00:00Z"},
		{"2024-01-01T02:00:00.5+02:00", "2024-01-01T00:00:00.5Z"},
		// Later than this machine's clock: still `after`, never "now".
		{"2099-01-01T00:00:00Z", "2099-01-01T00:00:00Z"},
	} {
		for _, input := range []map[string]any{{"channel": "C1", "threadTs": parent}, {"channel": "C1"}} {
			input["after"] = tc.after
			quiet := slackRead(t, ds, input)
			wantRead(t, "nothing later", quiet, false)
			if quiet["through"] != tc.through {
				t.Fatalf("%v found nothing and answered through %v, want `after` itself as an instant, %s", input, quiet["through"], tc.through)
			}
		}
	}

	// A conversation that holds nothing, read with no `after`: all the read
	// has is when Slack answered, by Slack's clock.
	stamped := map[string][]string{"D9": {"Wed, 02 Dec 2026 11:42:07 GMT"}, "D8": nil}
	history := f.script["conversations.history"]
	f.script["conversations.history"] = func(w http.ResponseWriter, q url.Values) bool {
		date, empty := stamped[q.Get("channel")]
		if !empty {
			return history(w, q)
		}
		// A nil value is how a handler tells Go's server to send no Date.
		w.Header()["Date"] = date
		writeJSON(w, map[string]any{"ok": true, "has_more": false, "messages": []any{}})
		return true
	}
	empty := slackRead(t, ds, map[string]any{"channel": "D9"})
	wantRead(t, "an empty conversation", empty, false)
	if empty["through"] != "2026-12-02T11:42:02Z" {
		t.Fatalf("an empty conversation read with no `after` answered through %v, want five seconds before the Date of Slack's answer", empty["through"])
	}
	if out := slackRead(t, ds, map[string]any{"channel": "D8", "after": parent}); out["through"] != "2023-11-14T22:13:20.0001Z" {
		t.Fatalf("with `after` given, an answer with no Date read through %v", out["through"])
	}
	_, _, err := ds.CallFunction(context.Background(), substrate.ActorPerson, slackReadFn, map[string]any{"channel": "D8"})
	if err == nil || !strings.Contains(err.Error(), "did not say when it answered") {
		t.Fatalf("an empty read with no `after` and no Date answered %v, want a refusal: this machine's clock is not Slack's", err)
	}
}

// TestSlackReadMessagesAsksSlackWhoseTokenItIs: `mine` is decided by the user
// Slack says the token is, asked on every read. The mirrored account names
// the user of its last walk, which after a token is changed is somebody else
// until the next one: the unfixed body trusted it, and read the owner's own
// message, the one just posted, as another person's.
func TestSlackReadMessagesAsksSlackWhoseTokenItIs(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	f.users = []map[string]any{slackUser("U1")}
	f.channels = []map[string]any{slackChannel("C1")}
	slackSetup(t, ds, f)
	slackRun(t, ds, f, nil)
	const theirs, mine = "1700000010.000100", "1700000020.000100"
	scriptHistory(f, "C1", []map[string]any{slackMessage(theirs, slackOwner), slackMessage(mine, "U0NEXT")}, 0, false)

	// The walk left the account naming the token's user as it was then.
	before := f.callsTo("auth.test")
	msgs := readMessages(t, slackRead(t, ds, map[string]any{"channel": "C1"}))
	if msgs[0]["mine"] != true || msgs[1]["mine"] != false {
		t.Fatalf("with the token the walk ran on, mine is %v then %v", msgs[0]["mine"], msgs[1]["mine"])
	}

	// The token is changed for another user's, and no walk has run since.
	f.script["auth.test"] = func(w http.ResponseWriter, _ url.Values) bool {
		writeJSON(w, map[string]any{"ok": true, "team_id": slackTeam, "user_id": "U0NEXT", "url": "https://example.slack.com/"})
		return true
	}
	msgs = readMessages(t, slackRead(t, ds, map[string]any{"channel": "C1"}))
	if msgs[0]["mine"] != false || msgs[1]["mine"] != true {
		t.Fatalf("after the token changed, mine is %v then %v: want it to follow the user Slack names, not the account's", msgs[0]["mine"], msgs[1]["mine"])
	}
	if n := f.callsTo("auth.test") - before; n != 2 {
		t.Fatalf("two reads asked auth.test %d times, want once each: the account's user is as old as its last walk", n)
	}
	thread := []map[string]any{slackRoot(theirs, slackOwner), slackReplyBy(mine, "U0NEXT", theirs)}
	scriptThread(f, "C1", thread, 0, false)
	msgs = readMessages(t, slackRead(t, ds, map[string]any{"channel": "C1", "threadTs": theirs}))
	if msgs[0]["mine"] != false || msgs[1]["mine"] != true {
		t.Fatalf("in a thread, mine is %v then %v", msgs[0]["mine"], msgs[1]["mine"])
	}

	// A token Slack no longer takes fails the read in its own words, and a
	// Slack that does not say whose the token is names nobody's messages.
	ctx := context.Background()
	f.script["auth.test"] = func(w http.ResponseWriter, _ url.Values) bool {
		writeJSON(w, map[string]any{"ok": false, "error": "token_revoked"})
		return true
	}
	if _, _, err := ds.CallFunction(ctx, substrate.ActorPerson, slackReadFn, map[string]any{"channel": "C1"}); err == nil ||
		!strings.Contains(err.Error(), "The Slack token was revoked.") || !strings.Contains(err.Error(), "slack auth.test refused: token_revoked") {
		t.Fatalf("a revoked token read as %v", err)
	}
	f.script["auth.test"] = func(w http.ResponseWriter, _ url.Values) bool {
		writeJSON(w, map[string]any{"ok": true, "team_id": slackTeam})
		return true
	}
	if _, _, err := ds.CallFunction(ctx, substrate.ActorPerson, slackReadFn, map[string]any{"channel": "C1"}); err == nil ||
		!strings.Contains(err.Error(), "did not say whose it is") {
		t.Fatalf("an auth.test with no user read as %v", err)
	}
}

// TestSlackReadMessagesReadsTagsAndLinksAsNames: the text answers Slack's tags
// and links as their names, so what a person typed reads as they typed it: a
// mirrored person and channel by their mirrored names, anything else by the
// label Slack sent, and the three entities Slack escapes unescaped last. An
// author the mirror lacks takes the name Slack inlines on the message, and a
// bot post the name it carried.
func TestSlackReadMessagesReadsTagsAndLinksAsNames(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	f.users = []map[string]any{slackUser("U1")}
	f.channels = []map[string]any{slackChannel("C1")}
	slackSetup(t, ds, f)
	slackRun(t, ds, f, nil)

	tagged := slackMessage("1700000010.000100", "U7")
	tagged["text"] = "<@U1> and <@U9|nine>: see <https://example.com/doc|the doc>, <https://example.com/plain>, " +
		"<#C1|>, <#C2|ops>, <!here> <!subteam^S1|@leads> <!subteam^S2> &amp; &lt;done&gt; &amp;lt;"
	tagged["user_profile"] = map[string]any{"display_name": "", "real_name": "Ada Inline"}
	bot := map[string]any{"type": "message", "subtype": "bot_message", "bot_id": "B1", "username": "Deploys", "ts": "1700000020.000100", "text": "shipped"}
	// Two with no text of their own: a shared message, and an upload.
	shared := slackMessage("1700000030.000100", "U1")
	shared["text"] = ""
	shared["attachments"] = []any{map[string]any{"fallback": "<@U1> wrote: ship it &amp; rest", "text": "ignored"}}
	upload := slackMessage("1700000040.000100", "U1")
	upload["text"] = ""
	upload["files"] = []any{map[string]any{"id": "F1", "title": "plan.pdf"}, map[string]any{"id": "F2", "name": "notes.txt"}}
	scriptHistory(f, "C1", []map[string]any{tagged, bot, shared, upload}, 0, false)

	msgs := readMessages(t, slackRead(t, ds, map[string]any{"channel": "C1"}))
	want := "@User U1 and @nine: see the doc, https://example.com/plain, #c1, #ops, @here @leads @S2 & <done> &lt;"
	if msgs[0]["text"] != want {
		t.Fatalf("the text reads\n  %q\nwant\n  %q", msgs[0]["text"], want)
	}
	if msgs[2]["text"] != "@User U1 wrote: ship it & rest" || msgs[3]["text"] != "plan.pdf, notes.txt" {
		t.Fatalf("messages with no text of their own read %q and %q", msgs[2]["text"], msgs[3]["text"])
	}
	if who, _ := msgs[0]["user"].(map[string]any); who["id"] != "U7" || who["name"] != "Ada Inline" {
		t.Fatalf("an author named only on the message is %v", who)
	}
	who, _ := msgs[1]["user"].(map[string]any)
	if who["id"] != "B1" || who["name"] != "Deploys" || msgs[1]["mine"] != false || msgs[1]["subtype"] != "bot_message" {
		t.Fatalf("a bot post is %v", msgs[1])
	}

	// Beside the decoded text, each message carries `raw`: its text exactly
	// as Slack holds it, tags, labels and entities untouched. A message with
	// no text of its own holds none, whatever `text` reads from what it
	// carries.
	if msgs[0]["raw"] != tagged["text"] || msgs[1]["raw"] != "shipped" {
		t.Fatalf("raw is %q and %q, want each message's text as Slack sent it", msgs[0]["raw"], msgs[1]["raw"])
	}
	for i := 2; i < 4; i++ {
		if raw, ok := msgs[i]["raw"].(string); !ok || raw != "" {
			t.Fatalf("message %d has no text of its own and its raw is %#v, want an empty string", i, msgs[i]["raw"])
		}
	}

	// Why a caller cannot know its own post by the decoded text: a tag and
	// the same words typed read alike, and a link with a label loses its address.
	tag := slackMessage("1700000050.000100", "U1")
	tag["text"] = "<@U1> see <https://example.com/doc|the doc>"
	typed := slackMessage("1700000060.000100", "U1")
	typed["text"] = "@User U1 see the doc"
	scriptHistory(f, "C1", []map[string]any{tag, typed}, 0, false)
	msgs = readMessages(t, slackRead(t, ds, map[string]any{"channel": "C1"}))
	if msgs[0]["text"] != msgs[1]["text"] {
		t.Fatalf("a tag and the same words typed decode to %q and %q; the case needs them alike", msgs[0]["text"], msgs[1]["text"])
	}
	if msgs[0]["raw"] != tag["text"] || msgs[1]["raw"] != typed["text"] {
		t.Fatalf("raw is %q and %q, want what tells the two apart", msgs[0]["raw"], msgs[1]["raw"])
	}
}

// TestSlackReadMessagesSaysSlacksRefusal: a refusal fails the read with a
// sentence and Slack's own code, a `missing_scope` with the scopes beside it,
// a 429 with how long to wait; an `after` that is no time, and an API base
// off Slack, refuse before any request.
func TestSlackReadMessagesSaysSlacksRefusal(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	slackSetup(t, ds, f)
	ctx := context.Background()
	refused := func(what string, input map[string]any, words ...string) {
		t.Helper()
		_, applied, err := ds.CallFunction(ctx, substrate.ActorPerson, slackReadFn, input)
		if err == nil || applied != 0 {
			t.Fatalf("%s: err=%v applied=%d, want a refusal", what, err, applied)
		}
		for _, w := range words {
			if !strings.Contains(err.Error(), w) {
				t.Fatalf("%s: the refusal does not say %q:\n%v", what, w, err)
			}
		}
	}
	thread := map[string]any{"channel": "C1", "threadTs": "1700000000.000100"}

	f.refuse["conversations.replies C1"] = "thread_not_found"
	refused("a thread that is gone", thread, "The thread no longer exists in Slack.", "slack conversations.replies refused: thread_not_found")
	delete(f.refuse, "conversations.replies C1")
	f.refuse["conversations.history C1"] = "channel_not_found"
	refused("a conversation Slack cannot find", map[string]any{"channel": "C1"}, "Slack cannot find this conversation", "channel_not_found")

	f.script["conversations.replies"] = func(w http.ResponseWriter, _ url.Values) bool {
		writeJSON(w, map[string]any{"ok": false, "error": "missing_scope", "needed": "channels:history", "provided": "chat:write"})
		return true
	}
	refused("a token without the scope", thread, "missing a permission", "missing_scope (needed channels:history, provided chat:write)")
	f.script["conversations.replies"] = func(w http.ResponseWriter, _ url.Values) bool {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	refused("a rate limit", thread, "Try again in 7 seconds.", "rate limited")

	before := len(f.seenPaths())
	refused("an after that is no time", map[string]any{"channel": "C1", "after": "yesterday"}, "neither a Slack ts")
	refused("an instant with no offset", map[string]any{"channel": "C1", "after": "2026-12-02T11:42:07"}, "neither a Slack ts")
	mustPut(t, ds, substrate.PutInput{Kind: slackConfigKind, ID: "default", Properties: map[string]any{
		"userToken": fakeToken, "apiBase": "https://slack.example.com",
	}})
	refused("an API base off Slack", thread, "not a pinned origin")
	if n := len(f.seenPaths()) - before; n != 0 {
		t.Fatalf("%d requests reached Slack from calls that refuse unsent", n)
	}
}

// TestSlackPostMessageAnswersThePermalinkTheSyncWrites: `postmessage` answers
// the posted message's permalink once the workspace's row is mirrored, and it
// is the link the sync writes on the message when it reads it back. Before
// any walk there is no address to compose one from, and the post goes out
// without it.
func TestSlackPostMessageAnswersThePermalinkTheSyncWrites(t *testing.T) {
	requireUV(t)
	t.Parallel()
	ds, _ := slackDataset(t)
	f := newFakeSlack(t)
	const parent, reply = "1700000000.000100", "1700000060.000200"
	f.channels = []map[string]any{slackChannel("C1")}
	f.history["C1"] = []map[string]any{slackMessage(parent, slackOwner)}
	team := map[string]any{"id": slackTeam, "name": "Example", "domain": "example"}
	f.script["team.info"] = func(w http.ResponseWriter, _ url.Values) bool {
		writeJSON(w, map[string]any{"ok": true, "team": team})
		return true
	}
	var sent []url.Values
	f.script["chat.postMessage"] = func(w http.ResponseWriter, q url.Values) bool {
		sent = append(sent, q)
		msg := map[string]any{"type": "message", "user": slackOwner, "text": q.Get("text"), "ts": reply}
		if q.Get("thread_ts") != "" {
			msg["thread_ts"] = q.Get("thread_ts")
		}
		writeJSON(w, map[string]any{"ok": true, "channel": q.Get("channel"), "ts": reply, "message": msg})
		return true
	}
	slackSetup(t, ds, f)
	post := func(input map[string]any) map[string]any {
		t.Helper()
		out, applied, err := ds.CallFunction(context.Background(), substrate.ActorPerson, slackPostFn, input)
		if err != nil || applied != 0 {
			t.Fatalf("postmessage %v: err=%v applied=%d", input, err, applied)
		}
		answer, _ := out.(map[string]any)
		if answer["channel"] != "C1" || answer["ts"] != reply {
			t.Fatalf("postmessage %v answered %v", input, out)
		}
		return answer
	}
	threaded := map[string]any{"channel": "C1", "text": "On it.", "threadTs": parent}

	if out := post(threaded); len(out) != 2 {
		t.Fatalf("before any walk the answer is %v, want the channel and the ts alone", out)
	}

	// The workspace's row names its subdomain alone, then its address too.
	want := "https://example.slack.com/archives/C1/p1700000060000200"
	slackRun(t, ds, f, nil)
	if out := post(threaded); out["permalink"] != want+"?thread_ts="+parent {
		t.Fatalf("with the subdomain mirrored the permalink is %v", out["permalink"])
	}
	team["url"] = "https://example.slack.com/"
	slackRun(t, ds, f, nil)
	link := post(threaded)["permalink"]
	if link != want+"?thread_ts="+parent {
		t.Fatalf("with the address mirrored the permalink is %v", link)
	}
	if out := post(map[string]any{"channel": "C1", "text": "At the top."}); out["permalink"] != want {
		t.Fatalf("a top-level post's permalink is %v, want %s", out["permalink"], want)
	}
	if len(sent) != 4 || sent[2].Get("thread_ts") != parent || sent[3].Has("thread_ts") {
		t.Fatalf("Slack was sent %v", sent)
	}

	// The walk reads the reply back and writes the same link on its row.
	root := slackRoot(parent, slackOwner)
	root["reply_count"], root["latest_reply"] = 1, reply
	f.history["C1"] = []map[string]any{root}
	f.replies["C1 "+parent] = []map[string]any{root, slackReply(reply, parent)}
	slackRun(t, ds, f, nil)
	if mirrored := slackMessageRow(t, ds, reply).Properties["permalink"]; mirrored != link {
		t.Fatalf("the mirror links the reply at %v and postmessage answered %v", mirrored, link)
	}
}
