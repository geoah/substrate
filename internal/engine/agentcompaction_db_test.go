package engine

// Compaction against a database: the compactor agent chats on the one
// provider row that declares a context window (1000 tokens, reserve 200, keep
// 60), the fake server reports whatever context size a turn scripts, and the
// summarizer is the next turn scripted for the same model.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const compactor = crewPackage + "/compactor"

// hundred is a message of about 29 estimated tokens.
var hundred = strings.Repeat("h", 100)

func compactionRows(t *testing.T, ds *dataset, thread string) []threadRow {
	t.Helper()
	rows, err := (&agentLoop{ds: ds, threadID: thread}).loadThreadRows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func summaryRows(rows []threadRow) []threadRow {
	var out []threadRow
	for _, r := range rows {
		if r.role() == msgRoleSummary {
			out = append(out, r)
		}
	}
	return out
}

func rowIDWithContent(t *testing.T, rows []threadRow, role, content string) string {
	t.Helper()
	for _, r := range rows {
		if r.role() == role && r.content() == content {
			return r.id
		}
	}
	t.Fatalf("no %s row with content %.20q", role, content)
	return ""
}

func requestMessages(req map[string]any) []map[string]any {
	raw, _ := req["messages"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, m := range raw {
		mm, _ := m.(map[string]any)
		out = append(out, mm)
	}
	return out
}

func isSummarizerRequest(req map[string]any) bool {
	msgs := requestMessages(req)
	if len(msgs) == 0 {
		return false
	}
	system, _ := msgs[0]["content"].(string)
	return strings.HasPrefix(system, "You are a context summarization assistant")
}

func chat(t *testing.T, ds *dataset, thread, text string) (*substrate.AgentResult, []substrate.AgentEvent) {
	t.Helper()
	var events []substrate.AgentEvent
	res, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, compactor, substrate.ChatInput{Thread: thread, Message: text}, func(ev substrate.AgentEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("chat %.20q: %v", text, err)
	}
	return res, events
}

func TestCompactionAtSettleWritesSummaryAndReplaysIt(t *testing.T) {
	t.Parallel()
	ds, fake := openAgentDataset(t)
	q1, q2, q3 := "q1"+hundred, "q2"+hundred, "q3"+hundred
	r1, r2, r3 := "r1"+hundred, "r2"+hundred, "r3"+hundred

	// The first run crosses the threshold with nothing to fold yet: one run
	// is all tail.
	fake.script("compact", fakeTurn{content: r1, promptTokens: 900})
	res, events := chat(t, ds, "", q1)
	thread := res.Thread
	for _, ev := range events {
		if ev.Kind == substrate.AgentEventCompacted {
			t.Fatal("a one-run thread compacted")
		}
	}
	if n := len(fake.requestsOf("compact")); n != 1 {
		t.Fatalf("requests after run 1: %d", n)
	}

	fake.script("compact", fakeTurn{content: r2, promptTokens: 900}, fakeTurn{content: "SUMMARY ONE", promptTokens: 77})
	_, events = chat(t, ds, thread, q2)
	reqs := fake.requestsOf("compact")
	if len(reqs) != 3 || !isSummarizerRequest(reqs[2]) {
		t.Fatalf("run 2 made %d requests, the last a summarizer: %v", len(reqs), len(reqs) == 3 && isSummarizerRequest(reqs[2]))
	}
	summarizer := reqs[2]
	if _, ok := summarizer["tools"]; ok {
		t.Fatalf("the summarizer request carried tools: %v", summarizer["tools"])
	}
	if _, ok := reqs[1]["tools"]; !ok {
		t.Fatal("the chat request carried no tools, so the check above proves nothing")
	}
	msgs := requestMessages(summarizer)
	if len(msgs) != 2 || msgs[1]["role"] != "user" || !strings.Contains(msgs[1]["content"].(string), "<conversation>") {
		t.Fatalf("summarizer messages: %v", msgs)
	}
	if summarizer["max_completion_tokens"] != float64(compactionMinOutput) {
		t.Fatalf("summarizer ceiling = %v", summarizer["max_completion_tokens"])
	}
	var compacted *substrate.AgentEvent
	for i := range events {
		if events[i].Kind == substrate.AgentEventCompacted {
			compacted = &events[i]
		}
	}
	// tokensBefore is the size that fired the trigger: the measured context
	// of run 2's first completion plus the reply that landed after it.
	wantBefore := 900 + messageTokens(llm.Message{Content: r2})
	if compacted == nil || compacted.Thread != thread || compacted.TokensBefore != wantBefore || compacted.Covered != 2 {
		t.Fatalf("compacted event: %+v (want tokensBefore %d)", compacted, wantBefore)
	}
	if last := events[len(events)-1]; last.Kind != substrate.AgentEventDone {
		t.Fatalf("the stream did not end with done: %+v", last)
	}

	rows := compactionRows(t, ds, thread)
	summaries := summaryRows(rows)
	if len(summaries) != 1 {
		t.Fatalf("summary rows: %d", len(summaries))
	}
	s := summaries[0]
	covers, _ := s.props["covers"].(map[string]any)
	if covers["from"] != rowIDWithContent(t, rows, "user", q1) || covers["through"] != rowIDWithContent(t, rows, "assistant", r1) {
		t.Fatalf("covers = %v", covers)
	}
	if intProp(s.props, "tokensBefore") != wantBefore || s.props["model"] != "compact" || intProp(s.props, "promptTokens") != 77 {
		t.Fatalf("summary row: %+v", s.props)
	}
	// What the person wrote there follows in their own words.
	one := "SUMMARY ONE" + requestHeading + "[User]: " + q1
	if s.content() != one {
		t.Fatalf("summary content = %q", s.content())
	}
	th := agentThreadsOf(t, ds, "compactor")[0]
	// Two runs at 900 and the summarizer's 77.
	if intProp(th, "promptTokens") != 900+900+77 || th["status"] != threadOK {
		t.Fatalf("thread tally: promptTokens %v status %v", th["promptTokens"], th["status"])
	}
	// The covered rows stay: the summary replaces them in replay alone.
	if len(rows) != 5 {
		t.Fatalf("thread rows: %d", len(rows))
	}

	// The next continuation replays the summary where the range began, then
	// the kept tail, then the new turn. Its own settle folds the first
	// summary into a second one.
	fake.script("compact", fakeTurn{content: r3, promptTokens: 900}, fakeTurn{content: "SUMMARY TWO"})
	chat(t, ds, thread, q3)
	reqs = fake.requestsOf("compact")
	msgs = requestMessages(reqs[3])
	var roles, heads []string
	for _, m := range msgs {
		roles = append(roles, m["role"].(string))
		c := msgText(m)
		heads = append(heads, c[:min(len(c), 12)])
	}
	if strings.Join(roles, ",") != "system,user,user,assistant,user" {
		t.Fatalf("continuation roles: %v (%v)", roles, heads)
	}
	framing, _ := msgs[1]["content"].(string)
	if !strings.Contains(framing, "<summary>\n"+one+"\n</summary>") ||
		msgText(msgs[2]) != q2 || msgText(msgs[3]) != r2 || msgText(msgs[4]) != q3 {
		t.Fatalf("continuation messages: %v", heads)
	}
	if !isSummarizerRequest(reqs[4]) || !strings.Contains(requestMessages(reqs[4])[1]["content"].(string), "<previous-summary>\nSUMMARY ONE\n</previous-summary>") {
		t.Fatal("the second compaction did not fold the first summary in, without the words it repeats")
	}
	rows = compactionRows(t, ds, thread)
	summaries = summaryRows(rows)
	if len(summaries) != 2 {
		t.Fatalf("summary rows: %d", len(summaries))
	}
	covers, _ = summaries[1].props["covers"].(map[string]any)
	if covers["from"] != rowIDWithContent(t, rows, "user", q1) || covers["through"] != rowIDWithContent(t, rows, "assistant", r2) {
		t.Fatalf("the folded summary's covers = %v", covers)
	}
	if got := summaries[1].content(); got != "SUMMARY TWO"+requestHeading+"[User]: "+q1+"\n[User]: "+q2 {
		t.Fatalf("the folded summary = %q", got)
	}
}

func TestCompactionAtOpenUsesTheEstimate(t *testing.T) {
	t.Parallel()
	ds, fake := openAgentDataset(t)
	log := logRequests(ds)
	// Long questions, short replies, and the fake's default context size: no
	// settle check fires, while the replayed history estimates past 800.
	long1, long2 := "L1"+strings.Repeat("l", 2000), "L2"+strings.Repeat("l", 2000)
	fake.script("compact", fakeTurn{content: "ok one"})
	res, _ := chat(t, ds, "", long1)
	fake.script("compact", fakeTurn{content: "ok two"})
	chat(t, ds, res.Thread, long2)
	if n := len(summaryRows(compactionRows(t, ds, res.Thread))); n != 0 {
		t.Fatalf("summary rows before the third run: %d", n)
	}

	fake.script("compact", fakeTurn{content: "OPEN SUMMARY"}, fakeTurn{content: "ok three"})
	_, events := chat(t, ds, res.Thread, "short question")
	reqs := fake.requestsOf("compact")
	if len(reqs) != 4 || !isSummarizerRequest(reqs[2]) {
		t.Fatalf("the continuation's first request was not the summarizer (%d requests)", len(reqs))
	}
	msgs := requestMessages(reqs[3])
	if len(msgs) != 5 || !strings.Contains(msgs[1]["content"].(string), "OPEN SUMMARY") ||
		msgText(msgs[2]) != long2 || msgText(msgs[4]) != "short question" {
		t.Fatalf("the completion after the open-time compaction: %d messages", len(msgs))
	}
	// The new message is stored too, after the history that was compacted.
	if sent := log.all(); !slices.Equal(sent[len(sent)-1].Cache.Ends, []int{1, 3}) {
		t.Fatalf("the cache ends at %v", sent[len(sent)-1].Cache.Ends)
	}
	if events[0].Kind != substrate.AgentEventThread {
		t.Fatalf("the stream did not start with the thread: %+v", events[0])
	}
	seen := false
	for _, ev := range events {
		seen = seen || ev.Kind == substrate.AgentEventCompacted
	}
	if !seen {
		t.Fatal("no compacted event")
	}
	rows := compactionRows(t, ds, res.Thread)
	summaries := summaryRows(rows)
	if len(summaries) != 1 {
		t.Fatalf("summary rows: %d", len(summaries))
	}
	covers, _ := summaries[0].props["covers"].(map[string]any)
	if covers["from"] != rowIDWithContent(t, rows, "user", long1) {
		t.Fatalf("covers = %v", covers)
	}
	// A summary has to shrink the history, so the words it repeats take at
	// most a quarter of the 800 tokens this window leaves.
	if got := summaries[0].content(); got != "OPEN SUMMARY"+requestHeading+"[User]: "+long1[:800] {
		t.Fatalf("the summary repeats %d characters of the long message", len(got)-len("OPEN SUMMARY"+requestHeading+"[User]: "))
	}
	// The new user row was written once.
	n := 0
	for _, r := range rows {
		if r.content() == "short question" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the new user row landed %d times", n)
	}
}

func TestCompactionKeepsAPendingAskRaw(t *testing.T) {
	t.Parallel()
	ds, fake := openAgentDataset(t)
	fake.script("compact", fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, fakeTurn{content: "asked."})
	res, _ := chat(t, ds, "", "pick a color for me")
	thread := res.Thread
	if onlyInteraction(t, ds).Properties["state"] != interactionPending {
		t.Fatal("the ask is not pending")
	}
	q2, q3 := "q2"+hundred, "q3"+hundred
	fake.script("compact", fakeTurn{content: "r2" + hundred})
	chat(t, ds, thread, q2)
	fake.script("compact", fakeTurn{content: "r3" + hundred, promptTokens: 900}, fakeTurn{content: "TAIL SUMMARY"})
	chat(t, ds, thread, q3)

	rows := compactionRows(t, ds, thread)
	summaries := summaryRows(rows)
	if len(summaries) != 1 {
		t.Fatalf("the pending ask stalled compaction: %d summary rows", len(summaries))
	}
	covers, _ := summaries[0].props["covers"].(map[string]any)
	if covers["from"] != rowIDWithContent(t, rows, "user", q2) {
		t.Fatalf("covers.from = %v, want the run after the ask", covers["from"])
	}

	fake.script("compact", fakeTurn{content: "r4"})
	chat(t, ds, thread, "q4")
	reqs := fake.requestsOf("compact")
	msgs := requestMessages(reqs[len(reqs)-1])
	var contents []string
	for _, m := range msgs[1:] {
		c := msgText(m)
		contents = append(contents, c)
	}
	// The blocked head replays raw, the ask's call and its answer included.
	if len(contents) < 6 || contents[0] != "pick a color for me" || msgs[2]["tool_calls"] == nil ||
		msgs[3]["role"] != "tool" || contents[3] != "asked." ||
		!strings.Contains(contents[4], "TAIL SUMMARY") {
		t.Fatalf("the ask's run was not replayed raw ahead of the summary: %.40q", contents)
	}
}

func TestCompactionRejectsATruncatedSummary(t *testing.T) {
	t.Parallel()
	var logs syncBuffer
	ds := openInternalDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	fake := provisionAgents(t, ds)
	fake.script("compact", fakeTurn{content: "r1" + hundred})
	res, _ := chat(t, ds, "", "q1"+hundred)
	fake.script("compact", fakeTurn{content: "r2" + hundred, promptTokens: 900},
		fakeTurn{content: "HALF A SUMM", finish: "length"})
	res2, events := chat(t, ds, res.Thread, "q2"+hundred)
	if res2.Status != threadOK {
		t.Fatalf("status = %s", res2.Status)
	}
	for _, ev := range events {
		if ev.Kind == substrate.AgentEventCompacted {
			t.Fatal("a truncated summary emitted compacted")
		}
	}
	if n := len(summaryRows(compactionRows(t, ds, res.Thread))); n != 0 {
		t.Fatalf("a truncated summary landed: %d rows", n)
	}
	if !strings.Contains(logs.String(), "compaction at settle failed") || !strings.Contains(logs.String(), "output ceiling") {
		t.Fatalf("no warning logged: %s", logs.String())
	}
	th := agentThreadsOf(t, ds, "compactor")[0]
	// The refused call was still billed, so it is still charged.
	if th["status"] != threadOK || intProp(th, "promptTokens") != 10+900+10 {
		t.Fatalf("thread: status %v promptTokens %v", th["status"], th["promptTokens"])
	}
}

const overflowBody = `{"error":{"message":"This model's maximum context length is 1000 tokens. However, your messages resulted in 1400 tokens.","type":"invalid_request_error","code":"context_length_exceeded"}}`

func TestCompactionOnOverflowRetriesOnce(t *testing.T) {
	t.Parallel()
	ds, fake := openAgentDataset(t)
	log := logRequests(ds)
	seed := func() string {
		fake.script("compact", fakeTurn{content: "r1"})
		res, _ := chat(t, ds, "", "q1"+strings.Repeat("o", 200))
		fake.script("compact", fakeTurn{content: "r2"})
		chat(t, ds, res.Thread, "q2"+strings.Repeat("o", 200))
		return res.Thread
	}

	thread := seed()
	before := len(fake.requestsOf("compact"))
	fake.script("compact",
		fakeTurn{status: 400, errBody: overflowBody},
		fakeTurn{content: "OVERFLOW SUMMARY"},
		fakeTurn{content: "fits now"})
	res, _ := chat(t, ds, thread, "q3")
	if res.Status != threadOK || res.Reply != "fits now" {
		t.Fatalf("result: %+v", res)
	}
	reqs := fake.requestsOf("compact")[before:]
	if len(reqs) != 3 || !isSummarizerRequest(reqs[1]) {
		t.Fatalf("requests: %d", len(reqs))
	}
	retry := requestMessages(reqs[2])
	if len(retry) != 5 || !strings.Contains(retry[1]["content"].(string), "OVERFLOW SUMMARY") || msgText(retry[4]) != "q3" {
		t.Fatalf("the retry's messages: %d", len(retry))
	}
	// A later run replays the summary and what it left, so that is what the
	// retry asks the provider to keep.
	if sent := log.all(); !slices.Equal(sent[len(sent)-1].Cache.Ends, []int{1, 2}) {
		t.Fatalf("the retry's cache ends at %v", sent[len(sent)-1].Cache.Ends)
	}
	if n := len(summaryRows(compactionRows(t, ds, thread))); n != 1 {
		t.Fatalf("summary rows: %d", n)
	}

	// A second refusal on the retry settles the thread as an error.
	thread = seed()
	fake.script("compact",
		fakeTurn{status: 400, errBody: overflowBody},
		fakeTurn{content: "ANOTHER SUMMARY"},
		fakeTurn{status: 400, errBody: overflowBody})
	if _, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, compactor, substrate.ChatInput{Thread: thread, Message: "q3"}, func(substrate.AgentEvent) {}); err == nil {
		t.Fatal("a second overflow did not fail the run")
	}
	for _, th := range agentThreadsOf(t, ds, "compactor") {
		if th["__id"] == thread && th["status"] != threadError {
			t.Fatalf("status = %v", th["status"])
		}
	}
}

func TestCompactionOverflowRetriesOnTheLastTurn(t *testing.T) {
	t.Parallel()
	// compactorone has maxTurns 1. The provider refuses the one completion
	// the run may spend; compaction hands that turn back, so the compacted
	// retry still goes out instead of the run settling overbudget.
	ds, fake := openAgentDataset(t)
	one := crewPackage + "/compactorone"
	chatOne := func(thread, text string) *substrate.AgentResult {
		res, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, one, substrate.ChatInput{Thread: thread, Message: text}, func(substrate.AgentEvent) {})
		if err != nil {
			t.Fatalf("chat %.20q: %v", text, err)
		}
		return res
	}
	fake.script("compact", fakeTurn{content: "r1"})
	thread := chatOne("", "q1"+strings.Repeat("o", 200)).Thread
	fake.script("compact", fakeTurn{content: "r2"})
	chatOne(thread, "q2"+strings.Repeat("o", 200))

	before := len(fake.requestsOf("compact"))
	fake.script("compact",
		fakeTurn{status: 400, errBody: overflowBody},
		fakeTurn{content: "LAST TURN SUMMARY"},
		fakeTurn{content: "fits now"})
	res := chatOne(thread, "q3")
	if res.Status != threadOK || res.Reply != "fits now" || res.Turns != 1 {
		t.Fatalf("result: %+v", res)
	}
	reqs := fake.requestsOf("compact")[before:]
	if len(reqs) != 3 || !isSummarizerRequest(reqs[1]) {
		t.Fatalf("requests: %d", len(reqs))
	}
	if n := len(summaryRows(compactionRows(t, ds, thread))); n != 1 {
		t.Fatalf("summary rows: %d", n)
	}
}

// A completion retried after an answer that broke past its usage reports
// both attempts' prompts added up, which is no measure of the context the
// thread holds: the settle-time check estimates it instead, so a thread well
// under its window is not compacted because one of its calls was retried.
// The retry happens on a one-shot completion, which the resumed run of a
// thread that is no chat makes: a chat thread's resumed run streams (decision
// 0317), and a stream that breaks is not made again.
func TestARetriedCompletionsSummedPromptDoesNotCompactTheThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	head := `{"id":"msg_1","type":"message","role":"assistant","model":"compact","content":[{"type":"text","text":"rc` + hundred + `"}],"stop_reason":"end_turn"`
	stream := strings.Join([]string{
		`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"msg_0","type":"message","role":"assistant","model":"compact","content":[],"usage":{"input_tokens":100,"output_tokens":1}}}`,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"r` + hundred + `"}}`,
		`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
		`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
		`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
	}, "\n\n") + "\n\n"
	var mu sync.Mutex
	var oneShots, streams, summaries int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		summarizer := strings.Contains(string(body), "You are a context summarization assistant")
		streamed := strings.Contains(string(body), `"stream":true`)
		switch {
		case summarizer:
			summaries++
		case streamed:
			streams++
		default:
			oneShots++
		}
		n := oneShots
		mu.Unlock()
		switch {
		case summarizer:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"id":"msg_s","type":"message","role":"assistant","model":"compact","content":[{"type":"text","text":"SUMMARY"}],"stop_reason":"end_turn","usage":{"input_tokens":50,"output_tokens":5}}`)
		case streamed:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, stream)
		case n == 1:
			// The resumed run's first attempt: 500 prompt tokens reported,
			// then the body breaks. Its retry reports the same 500 again.
			conn, buf, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			partial := head + `,"usage":{"input_tokens":1000,"output_tokens":5}`
			_, _ = fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nRetry-After-Ms: 0\r\nContent-Length: %d\r\n\r\n%s",
				len(partial)+1000, partial)
			_ = buf.Flush()
			_ = conn.Close()
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, head+`,"usage":{"input_tokens":1000,"output_tokens":5}}`)
		}
	}))
	t.Cleanup(srv.Close)
	// Leave room for the tool definitions. A single 1000-token attempt
	// fits below the 1800-token threshold. Their sum still exceeds it.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "compactllm",
		Properties: map[string]any{
			"wire": "anthropic", "baseURL": srv.URL, "apiKey": "row-key-compactllm",
			"pricing": []any{map[string]any{"model": "compact", "inputPer1M": "1", "outputPer1M": "5", "contextWindow": 2000}},
		},
	}); err != nil {
		t.Fatalf("put llm/provider row compactllm: %v", err)
	}
	// Two chat runs give the thread a history a compaction could fold.
	res, _ := chat(t, ds, "", "q1"+hundred)
	chat(t, ds, res.Thread, "q2"+hundred)
	// A resume starts from the resolution row that reports into the thread,
	// and is held to whom that row names (heldto.go): here, nobody. The
	// thread is made a call's first, so its resumed run does not stream and
	// the history is still the two runs'.
	var resolution string
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		if _, err := tx.patch(eref{Kind: typeThread, ID: res.Thread}, substrate.PatchInput{Properties: map[string]any{"mode": "call"}}); err != nil {
			return err
		}
		var err error
		resolution, err = tx.putThreadSystemRowID(res.Thread, map[string]any{"event": "recordResolved"}, nil, map[string]any{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ds.continueThreadFrom(ctx, deferredResume{thread: res.Thread, resolution: resolution}, nil)
	mu.Lock()
	defer mu.Unlock()
	if streams != 2 || oneShots != 2 {
		t.Fatalf("the endpoint saw %d streamed and %d one-shot requests, want the chats' two streams, the resumed run's dropped attempt and its retry", streams, oneShots)
	}
	if summaries != 0 {
		t.Fatalf("the thread compacted (%d summarizer requests) on a summed prompt", summaries)
	}
	if rows := summaryRows(compactionRows(t, ds, res.Thread)); len(rows) != 0 {
		t.Fatalf("the thread holds %d summary rows, want none", len(rows))
	}
}

const researcher = "pressure.example.dev/research/helper"

// openPressureDataset installs the researcher, whose model has a window of
// 10000 tokens with 2000 in reserve, and a contact for it to read.
func openPressureDataset(t *testing.T) (*dataset, *fakeLLM) {
	t.Helper()
	ctx := context.Background()
	ds := openInternalDataset(t)
	ds.skipThreadTitles = true
	fake := newFakeLLM(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "pressurellm", Properties: map[string]any{
			"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-pressurellm",
			"pricing": []any{map[string]any{"model": "pressure", "inputPer1M": "1", "outputPer1M": "5", "contextWindow": 10000}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	const pkg = "pressure.example.dev/research"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "helper", map[string]any{
			"description": "research", "prompt": "Read the contacts.", "provider": "pressurellm", "model": "pressure",
			"tools":       []any{map[string]any{"function": vocabulary.HostFunctionQuery}},
			"permissions": map[string]any{"reads": map[string]any{"kinds": []any{vocabulary.KindContact}}},
			"budgets":     map[string]any{"maxTurns": 3, "maxToolCalls": 2},
			"compaction":  map[string]any{"reserveTokens": 2000, "keepRecentTokens": 40},
		}),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindContact, Properties: map[string]any{"name": "Lea " + hundred},
	}); err != nil {
		t.Fatal(err)
	}
	return ds, fake
}

// An agent on its first user turn has no history to summarize. Both the
// proactive check and the one overflow retry can still make room, without
// dropping a tool pair, paying for a summary or re-running a read.
func TestCompactionDuringToolRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openPressureDataset(t)
	query := []fakeCall{{"query", `{"first":1}`}}
	for _, overflow := range []bool{false, true} {
		before := len(fake.requestsOf("pressure"))
		fake.script("pressure", fakeTurn{calls: query})
		wantRequests := 3
		if overflow {
			fake.script("pressure", fakeTurn{calls: query}, fakeTurn{status: 400, errBody: overflowBody})
			wantRequests++
		} else {
			fake.script("pressure", fakeTurn{calls: query, promptTokens: 7999})
		}
		fake.script("pressure", fakeTurn{content: "done"})
		res, err := ds.CallAgent(ctx, researcher, "research")
		if err != nil || res.Status != threadOK || res.Turns != 3 || res.ToolCalls != 2 {
			t.Fatalf("overflow=%v: result %+v, err %v", overflow, res, err)
		}
		reqs := fake.requestsOf("pressure")[before:]
		if len(reqs) != wantRequests {
			t.Fatalf("overflow=%v: got %d requests, want %d", overflow, len(reqs), wantRequests)
		}
		first := requestMessages(reqs[1])
		last := requestMessages(reqs[len(reqs)-1])
		rows := toolRowsOf(t, ds, res.Thread)
		if len(first) != 4 || len(last) != 6 || len(rows) != 2 || rows[0]["ok"] != true || rows[1]["ok"] != true ||
			first[3]["content"] != rows[0]["content"] || last[3]["content"] != omittedReadResult ||
			last[5]["content"] != rows[1]["content"] || !strings.Contains(msgText(first[3]), "Lea") {
			t.Fatalf("overflow=%v: first %v, final %v, rows %v", overflow, first, last, rows)
		}
	}
}

// researches sends the researcher a message, and returns its thread and the
// requests that made.
func researches(t *testing.T, ds *dataset, fake *fakeLLM, thread, text string, script ...fakeTurn) (string, []map[string]any) {
	t.Helper()
	before := len(fake.requestsOf("pressure"))
	fake.script("pressure", script...)
	res, err := ds.ChatAgent(context.Background(), substrate.ActorPerson, researcher, substrate.ChatInput{Thread: thread, Message: text}, nil)
	if err != nil || res.Status != threadOK {
		t.Fatalf("chat %q: %+v, %v", text, res, err)
	}
	return res.Thread, fake.requestsOf("pressure")[before:]
}

// The history a refusal compacts can be the small part of the request, and a
// run gets no second retry.
func TestCompactionOnOverflowLeavesReadsOutToo(t *testing.T) {
	t.Parallel()
	ds, fake := openPressureDataset(t)
	thread, _ := researches(t, ds, fake, "", "hi", fakeTurn{content: "hello", promptTokens: 3000})
	researches(t, ds, fake, thread, "again "+hundred, fakeTurn{content: "hello " + hundred, promptTokens: 3000})
	query := []fakeCall{{"query", `{"first":1}`}}
	_, reqs := researches(t, ds, fake, thread, "research", fakeTurn{calls: query, promptTokens: 4000}, fakeTurn{calls: query, promptTokens: 5000},
		fakeTurn{status: 400, errBody: overflowBody}, fakeTurn{content: "SUMMARY"}, fakeTurn{content: "done", promptTokens: 4000})
	if len(reqs) != 5 || !isSummarizerRequest(reqs[3]) {
		t.Fatalf("%d requests, want a summary after the third", len(reqs))
	}
	var reads []string
	for _, m := range requestMessages(reqs[4]) {
		if m["role"] == "tool" {
			reads = append(reads, msgText(m))
		}
	}
	if !requestCarries(reqs[4], "SUMMARY") || len(reads) != 2 || reads[0] != omittedReadResult || !strings.Contains(reads[1], "Lea") {
		t.Fatalf("the retry sent the reads %q", reads)
	}
}

// The next run replays what this one left out of its requests, so the settle
// counts it as the provider did. Four characters to a token is far too few for
// code and JSON: by that estimate the chat fits, and every run after it sends
// the whole conversation once and then leaves the same results out again. The
// chat has one message of the person, so the cut falls inside the run.
func TestAChatThatLeftReadsOutCompactsAtSettle(t *testing.T) {
	t.Parallel()
	ds, fake := openPressureDataset(t)
	query := []fakeCall{{"query", `{"first":1}`}}
	over := []fakeTurn{{calls: query, promptTokens: 7999}}
	for name, tc := range map[string]struct {
		earlier string // a question answered before, which is a cut that keeps the whole run
		second  []fakeTurn
	}{
		"over the limit": {second: over},
		"refused":        {second: []fakeTurn{{calls: query, promptTokens: 5000}, {status: 400, errBody: overflowBody}}},
		"asked before":   {earlier: "who is Lea", second: over},
	} {
		thread, asked, words := "", 0, requestHeading+"[User]: research"
		if tc.earlier != "" {
			thread, _ = researches(t, ds, fake, "", tc.earlier, fakeTurn{content: "a contact", promptTokens: 1000})
			asked, words = 2, requestHeading+"[User]: "+tc.earlier+"\n[User]: research"
		}
		thread, reqs := researches(t, ds, fake, thread, "research", slices.Concat([]fakeTurn{{calls: query, promptTokens: 4000}}, tc.second,
			[]fakeTurn{{content: "done", promptTokens: 5000}, {content: "SUMMARY"}})...)
		at := len(reqs) - 1
		if at != len(tc.second)+2 || !isSummarizerRequest(reqs[at]) {
			t.Fatalf("%s: %d requests, want one for a summary at the settle", name, len(reqs))
		}
		if last := requestMessages(reqs[at-1]); last[asked+3]["content"] != omittedReadResult {
			t.Fatalf("%s: the last request kept the first read, so this proves nothing: %v", name, last[asked+3])
		}
		rows := compactionRows(t, ds, thread)
		summaries := summaryRows(rows)
		if len(summaries) != 1 || intProp(summaries[0].props, "tokensBefore") < 8000 ||
			!reflect.DeepEqual(summaries[0].props["covers"], map[string]any{"from": rows[0].id, "through": rows[asked+4].id}) {
			t.Fatalf("%s: summaries %+v of %v", name, summaries, rowIDs(rows))
		}

		_, reqs = researches(t, ds, fake, thread, "go on", fakeTurn{content: "more", promptTokens: 1500})
		next := requestMessages(reqs[0])
		if len(reqs) != 1 || len(next) != 4 || !strings.Contains(msgText(next[1]), "SUMMARY"+words) ||
			next[2]["content"] != "done" || next[3]["role"] != "user" {
			t.Fatalf("%s: the next run sent %d requests, the first with %v", name, len(reqs), next)
		}
	}
}
