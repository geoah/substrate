package engine

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The turn context (decision 0196): the block after a turn's text, stored on
// its row and replayed verbatim.

// messageParts is a wire user message's text parts: one for a plain string,
// one per part for a message carrying a turn context.
func messageParts(m map[string]any) []string {
	switch c := m["content"].(type) {
	case string:
		return []string{c}
	case []any:
		var out []string
		for _, p := range c {
			pm, _ := p.(map[string]any)
			s, _ := pm["text"].(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}

// userMessagesOf is a request's user messages, in order.
func userMessagesOf(req map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range requestMessages(req) {
		if m["role"] == "user" {
			out = append(out, m)
		}
	}
	return out
}

func putTimezoneSetting(t *testing.T, ds *dataset, zone string) error {
	t.Helper()
	_, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: timezoneSettingID, Properties: map[string]any{"value": zone},
	})
	return err
}

func TestTurnContextRidesTheUserMessageAndReplaysVerbatim(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	widget := crewPackage + "/widget"
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: widget, ID: fid("w1"), Properties: map[string]any{"name": "the <blue> widget"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}
	fake.script("lib", fakeTurn{content: "it is blue"}, fakeTurn{content: "still blue"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/librarian", substrate.ChatInput{
		Message: "what color is this?", Timezone: "Europe/London",
		Context: []string{vocabulary.RecordPath(widget, fid("w1")), vocabulary.RecordPath(widget, fid("w1"))},
	}, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	reqs := fake.requestsOf("lib")
	users := userMessagesOf(reqs[0])
	first := messageParts(users[len(users)-1])
	if len(first) != 2 || first[0] != "what color is this?" {
		t.Fatalf("the user message is not the text then the context: %q", first)
	}
	block := first[1]
	now := regexp.MustCompile(`(?m)^now: \d{4}-\d\d-\d\dT\d\d:\d\d:00[+-]\d\d:\d\d \([A-Z][a-z]+day\), Europe/London$`)
	if !strings.HasPrefix(block, "<turn_context>\n") || !strings.HasSuffix(block, "\n</turn_context>") || !now.MatchString(block) {
		t.Fatalf("the block's frame or clock line is wrong:\n%s", block)
	}
	about := "about: substrate://" + vocabulary.RecordPath(widget, fid("w1"))
	if strings.Count(block, about) != 1 || !strings.Contains(block, `"name":"the <blue> widget"`) {
		t.Fatalf("the block does not render the record once, unescaped:\n%s", block)
	}

	// The row keeps the block and the records it names.
	var row map[string]any
	for _, r := range threadMessages(t, ds, res.Thread) {
		if r["role"] == "user" {
			row = r
		}
	}
	if row[propMsgContext] != block {
		t.Fatalf("the user row's context = %v, want the block sent", row[propMsgContext])
	}
	wantRefs := []any{map[string]any{"kind": widget, "id": fid("w1")}}
	if !reflect.DeepEqual(row[propMsgContextRecords], wantRefs) {
		t.Fatalf("contextRecords = %v, want %v", row[propMsgContextRecords], wantRefs)
	}

	// A continuation replays the stored block, byte for byte, and the new
	// turn carries its own.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/librarian", substrate.ChatInput{
		Thread: res.Thread, Message: "and now?",
	}, nil); err != nil {
		t.Fatalf("chat 2: %v", err)
	}
	reqs = fake.requestsOf("lib")
	replayed := userMessagesOf(reqs[1])
	if len(replayed) != 2 || !reflect.DeepEqual(replayed[0], users[len(users)-1]) {
		t.Fatalf("the replayed turn is not the bytes first sent:\n%v\n%v", replayed, users)
	}
	second := messageParts(replayed[1])
	if len(second) != 2 || second[0] != "and now?" || strings.Contains(second[1], "about:") || !strings.Contains(second[1], ", UTC\n") {
		t.Fatalf("the second turn's context = %q, want the clock alone in the repository's zone", second)
	}
}

func TestTurnContextZoneIsTheRequestsThenTheSettingThenUTC(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	chat := func(zone string) (string, error) {
		t.Helper()
		fake.script("chat", fakeTurn{content: "ok"})
		before := len(fake.requestsOf("chat"))
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi", Timezone: zone}, nil); err != nil {
			return "", err
		}
		users := userMessagesOf(fake.requestsOf("chat")[before])
		parts := messageParts(users[len(users)-1])
		return parts[len(parts)-1], nil
	}
	zoneOfBlock := func(block string) string {
		line := regexp.MustCompile(`(?m)^now: .*, (.+)$`).FindStringSubmatch(block)
		if line == nil {
			t.Fatalf("no clock line in:\n%s", block)
		}
		return line[1]
	}

	if block, err := chat(""); err != nil || zoneOfBlock(block) != "UTC" {
		t.Fatalf("no zone anywhere: %v, %q", err, block)
	}
	if err := putTimezoneSetting(t, ds, "Asia/Tokyo"); err != nil {
		t.Fatalf("put the zone setting: %v", err)
	}
	if block, err := chat(""); err != nil || zoneOfBlock(block) != "Asia/Tokyo" || !strings.Contains(block, "+09:00 (") {
		t.Fatalf("the setting's zone: %v, %q", err, block)
	}
	if block, err := chat("America/New_York"); err != nil || zoneOfBlock(block) != "America/New_York" {
		t.Fatalf("the request's zone: %v, %q", err, block)
	}

	// A zone nobody can load is refused at both doors, and the chat opens
	// no thread.
	for _, zone := range []string{"Mars/Olympus_Mons", "Local"} {
		if err := putTimezoneSetting(t, ds, zone); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("setting %q: err = %v, want ErrValidation", zone, err)
		}
		n := len(fake.requestsOf("chat"))
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi", Timezone: zone}, nil); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("request %q: err = %v, want ErrValidation", zone, err)
		}
		if len(fake.requestsOf("chat")) != n {
			t.Fatalf("a refused zone reached the model")
		}
	}
	if err := putTimezoneSetting(t, ds, ""); err != nil {
		t.Fatalf("an empty zone is UTC and stays admitted: %v", err)
	}
}

func TestTurnContextRefusesARecordTheAgentDoesNotRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	widget := crewPackage + "/widget"
	paths := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = vocabulary.RecordPath(widget, "w1")
		}
		return out
	}
	for _, tc := range []struct {
		name    string
		agent   string
		context []string
		want    error
	}{
		{"a kind outside the grant", "librarian", []string{vocabulary.RecordPath(typeThread, "t1")}, substrate.ErrValidation},
		{"an agent with no reads", "chatter", []string{vocabulary.RecordPath(widget, "w1")}, substrate.ErrValidation},
		{"a record that does not exist", "librarian", []string{vocabulary.RecordPath(widget, "nope")}, substrate.ErrNotFound},
		{"not a record path", "librarian", []string{"widget/w1"}, substrate.ErrValidation},
		{"too many records", "librarian", paths(substrate.MaxChatContextRecords + 1), substrate.ErrValidation},
	} {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/"+tc.agent, substrate.ChatInput{Message: "look", Context: tc.context}, nil)
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if n := len(fake.requestsOf("lib")) + len(fake.requestsOf("chat")); n != 0 {
		t.Fatalf("a refused turn reached the model %d times", n)
	}
	if threads := agentThreadsOf(t, ds, "librarian"); len(threads) != 0 {
		t.Fatalf("a refused turn opened %d threads", len(threads))
	}
}

// msgText is a wire message's own text, ahead of any turn context.
func msgText(m map[string]any) string {
	if parts := messageParts(m); len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// The repository's zone setting is held where a write names it to a name
// the IANA database holds, spelled as it spells it, as every timezone
// value is: a file of a host's tzdata (`posixrules`) and another case are
// refused, whatever this host loads. A stored value a write leaves out is
// left as it is (finding 2 of step 33's second review).
func TestTheZoneSettingIsHeldToTheIANASpellingWhereAWriteNamesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	for _, zone := range []string{"posixrules", "europe/Athens", "Europe/athens"} {
		err := putTimezoneSetting(t, ds, zone)
		if !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "spelled as the IANA database spells it") {
			t.Fatalf("setting %q: err = %v, want a validation refusal naming the spelling", zone, err)
		}
	}
	if err := putTimezoneSetting(t, ds, "Europe/Athens"); err != nil {
		t.Fatalf("setting Europe/Athens: %v", err)
	}
	// A value an earlier release admitted, folded as it folded it.
	if err := ds.inTx(ctx, substrate.ActorPerson, true, func(tx *txn) error {
		if _, err := tx.fold(foldOp{Kind: foldRecord, Ref: kindSetting, ID: timezoneSettingID, Delta: &rowDelta{
			Set: map[string]any{"value": "posixrules"},
		}}); err != nil {
			return err
		}
		return tx.appendChange(substrate.ActorPerson, substrate.OpPatch, timezoneSettingID, kindSetting, nil)
	}); err != nil {
		t.Fatalf("fold an earlier release's zone: %v", err)
	}
	patched, err := ds.Patch(ctx, substrate.ActorPerson, kindSetting, timezoneSettingID, substrate.PatchInput{
		Properties: map[string]any{"description": "where the owner lives"},
	})
	if err != nil {
		t.Fatalf("a write that leaves the stored zone out: %v", err)
	}
	if patched.Properties["value"] != "posixrules" {
		t.Fatalf("the stored zone became %v, want it left as it was", patched.Properties["value"])
	}
}

func TestTurnContextResolvesComputedRecurringOccurrence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	const timelinePkg = "turnctx.example.com/timeline"
	const seriesKind = timelinePkg + "/series"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(timelinePkg, 1),
		{
			"kind":     "substrate.reamde.dev/core/kind",
			"metadata": map[string]any{"id": seriesKind},
			"data": map[string]any{
				"authority": "turnctx.example.com",
				"package":   "timeline",
				"names":     map[string]any{"singular": "series"},
				"traits": []any{
					"substrate.reamde.dev/core/temporal(range)",
					"substrate.reamde.dev/core/recurring",
				},
				"properties": map[string]any{
					"name":       map[string]any{"type": "string"},
					"recurrence": map[string]any{"type": "recurrence"},
					"rdates":     map[string]any{"type": "datetime", "repeated": true},
					"exdates":    map[string]any{"type": "datetime", "repeated": true},
					"timezone":   map[string]any{"type": "timezone"},
				},
			},
		},
		vocabulary.AgentManifest(timelinePkg, "calendarreader", map[string]any{
			"description": "reads calendar series under test",
			"prompt":      "You are calendarreader.",
			"provider":    "libllm",
			"model":       "lib",
			"permissions": map[string]any{"reads": map[string]any{"kinds": []any{seriesKind}}},
		}),
	}); err != nil {
		t.Fatalf("declare recurring kind & agent: %v", err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: seriesKind, ID: fid("standup"),
		Properties: map[string]any{
			"name": "Weekly Standup", "recurrence": "RRULE:FREQ=WEEKLY", "timezone": "UTC",
			"at": "2026-07-01T08:00:00Z", "endsAt": "2026-07-01T08:30:00Z",
		},
	}); err != nil {
		t.Fatalf("put series: %v", err)
	}

	occID := fid("standup") + "_20260708T080000Z"
	occPath := vocabulary.RecordPath(seriesKind, occID)

	// An agent that does not read the recurring kind is still refused.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/librarian", substrate.ChatInput{
		Message: "what is this?", Context: []string{occPath},
	}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("librarian err = %v, want ErrValidation", err)
	}

	// A slot the series does not produce returns not found.
	missingPath := vocabulary.RecordPath(seriesKind, fid("standup")+"_20260702T080000Z")
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, timelinePkg+"/calendarreader", substrate.ChatInput{
		Message: "what is this?", Context: []string{missingPath},
	}, nil); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("non-occurrence slot err = %v, want ErrNotFound", err)
	}

	fake.script("lib", fakeTurn{content: "that is the weekly standup"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, timelinePkg+"/calendarreader", substrate.ChatInput{
		Message: "what should I cover here?", Timezone: "Europe/London", Context: []string{occPath},
	}, nil)
	if err != nil {
		t.Fatalf("chat about computed occurrence: %v", err)
	}
	reqs := fake.requestsOf("lib")
	users := userMessagesOf(reqs[len(reqs)-1])
	parts := messageParts(users[len(users)-1])
	if len(parts) != 2 {
		t.Fatalf("user parts = %q, want text + turn_context", parts)
	}
	block := parts[1]
	wantAbout := "about: substrate://" + occPath
	if !strings.Contains(block, wantAbout) || !strings.Contains(block, `"name":"Weekly Standup"`) || !strings.Contains(block, `"at":"2026-07-08T08:00:00Z"`) {
		t.Fatalf("turn_context missing computed occurrence:\n%s", block)
	}
	var userRow map[string]any
	for _, r := range threadMessages(t, ds, res.Thread) {
		if r["role"] == "user" {
			userRow = r
		}
	}
	wantRefs := []any{map[string]any{"kind": seriesKind, "id": occID}}
	if !reflect.DeepEqual(userRow[propMsgContextRecords], wantRefs) {
		t.Fatalf("contextRecords = %v, want %v", userRow[propMsgContextRecords], wantRefs)
	}
}
