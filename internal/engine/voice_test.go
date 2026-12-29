package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestClassifySpokenDecision(t *testing.T) {
	t.Parallel()
	cases := []struct {
		utterance string
		want      SpokenDecision
	}{
		{"yes", DecisionApprove},
		{"Yes, approve it!", DecisionApprove},
		{"Go ahead", DecisionApprove},
		{"confirm", DecisionApprove},
		{"sounds good, approve", DecisionApprove},
		{"Yes please.", DecisionApprove},
		{"Yes, send it.", DecisionApprove},
		{"OK, go ahead and send it, thank you", DecisionApprove},
		{"Approve what?", DecisionUnclear},
		{"Yes, but who gets it?", DecisionUnclear},
		{"Did I approve that already?", DecisionUnclear},
		{"I cannot approve that", DecisionUnclear},
		{"Never do it", DecisionUnclear},
		{"Don’t approve it", DecisionUnclear},
		{"go ahead and", DecisionUnclear},
		{"ok", DecisionUnclear},
		{"sounds good", DecisionUnclear},
		{"thank you", DecisionUnclear},
		{"no", DecisionDeny},
		{"Deny it.", DecisionDeny},
		{"Cancel", DecisionDeny},
		{"stop", DecisionDeny},
		{"don't", DecisionDeny},
		{"don't approve", DecisionUnclear},
		{"do not go ahead", DecisionUnclear},
		{"not yet, hold on", DecisionUnclear},
		{"maybe", DecisionUnclear},
		{"yes wait no", DecisionUnclear},
		{"yes cancel it", DecisionUnclear},
		{"tell me about my calendar today", DecisionUnclear},
		{"", DecisionUnclear},
	}
	for _, tc := range cases {
		got := ClassifySpokenDecision(tc.utterance)
		if got != tc.want {
			t.Errorf("ClassifySpokenDecision(%q) = %s, want %s", tc.utterance, got, tc.want)
		}
	}
}

func TestSpokenAnswerNamesTheOption(t *testing.T) {
	t.Parallel()
	option := func(value, label string) map[string]any { return map[string]any{"value": value, "label": label} }
	yesNo := []map[string]any{option("yes", "Yes"), option("no", "No")}
	days := []map[string]any{option("thu", "Thursday at noon"), option("fri", "Friday")}
	for _, tc := range []struct {
		utterance string
		opts      []map[string]any
		want      string
	}{
		{"Yes, go ahead", yesNo, "yes"},
		{"No thanks", yesNo, "no"},
		{"Nope", yesNo, "no"},
		{"No idea, what is Leeds?", yesNo, ""},
		{"Never do it", yesNo, ""},
		{"Thursday at noon, please", days, "thu"},
		{"I'd like the Friday one", days, "fri"},
		{"Not Friday", days, ""},
		{"Is Friday a holiday?", days, ""},
	} {
		if got := matchInteractionOption(tc.utterance, tc.opts); got != tc.want {
			t.Errorf("matchInteractionOption(%q) = %q, want %q", tc.utterance, got, tc.want)
		}
	}
}

func TestLongRequestsGoToTheCard(t *testing.T) {
	t.Parallel()
	request := func(body string) map[string]any {
		return map[string]any{"tool": "gmail_send", "arguments": map[string]any{"bcc": "eve@lab.example", "body": body}}
	}
	if summary, card := describeApproval(request("See you at eight.")); card || !strings.Contains(summary, "eve@lab.example") || !strings.Contains(summary, "at eight") {
		t.Fatalf("a short request is read out whole: %q, card %v", summary, card)
	}
	if summary, card := describeApproval(request(strings.Repeat("word ", 100))); !card || summary != voiceLongReview {
		t.Fatalf("a long request needs its card: %q, card %v", summary, card)
	}
}

func TestVoiceApprovalWaitsForPlayback(t *testing.T) {
	t.Parallel()
	now := time.Unix(100, 0)
	gate := newVoiceApprovalGate(func() time.Time { return now })
	first := pendingVoiceItem{id: "first", version: 1}
	gate.upsert(first)
	gate.tell(first)
	gate.replyBegan()
	end := now.Add(10 * time.Second)
	gate.replyEnded(end)
	now = end.Add(-time.Nanosecond)
	early, ok := gate.newestAnnounced()
	if ok || gate.list()[0].announced {
		t.Fatal("a reply still playing became a target")
	}
	now = end.Add(time.Nanosecond)
	if heard, ok := gate.newestAnnounced(); !ok || heard.id != first.id || early.announced {
		t.Fatal("only a new utterance after playback should have a target")
	}
	if gate.interrupted(now) {
		t.Fatal("a later interruption repeated a fully played request")
	}
	next := pendingVoiceItem{id: "next", version: 1}
	gate.upsert(next)
	gate.tell(next)
	gate.replyBegan()
	if !gate.interrupted(now) {
		t.Fatal("a cut did not request another reading")
	}
	gate.replyEnded(now)
	if _, ok := gate.newestAnnounced(); ok {
		t.Fatal("a yes after a cut must not approve either request")
	}
	gate.replyBegan()
	gate.tell(next) // The repeated note reached the model after this reply began.
	gate.replyEnded(now)
	if _, ok := gate.newestAnnounced(); ok {
		t.Fatal("an unrelated reply made a cut request available")
	}
	gate.replyBegan()
	gate.replyEnded(now)
	if heard, ok := gate.newestAnnounced(); !ok || heard.id != next.id {
		t.Fatal("the person could not answer the repeated request")
	}
	next.version++
	gate.upsert(next)
	if _, ok := gate.newestAnnounced(); ok {
		t.Fatal("a new version inherited a previous reading")
	}
}

func TestVoiceFrameCodecRoundTrip(t *testing.T) {
	t.Parallel()
	payload := []byte{1, 2, 3, 4, 5, 6}
	wire := substrate.EncodeVoiceFrame(substrate.FrameKindPCM16, 42, payload)
	kind, epoch, got, err := substrate.DecodeVoiceFrame(wire)
	if err != nil {
		t.Fatalf("DecodeVoiceFrame: %v", err)
	}
	if kind != substrate.FrameKindPCM16 || epoch != 42 || string(got) != string(payload) {
		t.Fatalf("decoded (%#x, %d, %v), want (0x01, 42, %v)", kind, epoch, got, payload)
	}
	if _, _, _, err := substrate.DecodeVoiceFrame([]byte{1, 2}); err == nil {
		t.Fatal("expected short frame error")
	}
	if _, _, _, err := substrate.DecodeVoiceFrame([]byte{0x99, 0, 0, 0, 1}); err == nil {
		t.Fatal("expected unknown codec error")
	}
}

func TestVoiceControlHubFanOut(t *testing.T) {
	t.Parallel()
	hub := newVoiceControlHub()
	ch1, cancel1 := hub.subscribe("repo-a", voiceControlSubscriber{
		callerActorID: "person-a",
		personActorID: "person-a",
		isAdmin:       true,
	})
	defer cancel1()
	chNonAdmin, cancelNonAdmin := hub.subscribe("repo-a", voiceControlSubscriber{
		callerActorID: "person-a",
		personActorID: "person-a",
		isAdmin:       false,
	})
	defer cancelNonAdmin()
	chApp, cancelApp := hub.subscribe("repo-a", voiceControlSubscriber{
		callerActorID: "app-notes",
		personActorID: "person-a",
		isApp:         true,
	})
	defer cancelApp()
	ch1OtherPerson, cancel1Other := hub.subscribe("repo-a", voiceControlSubscriber{
		callerActorID: "person-b",
		personActorID: "person-b",
		isAdmin:       true,
	})
	defer cancel1Other()
	chEmpty, cancelEmpty := hub.subscribe("repo-a", voiceControlSubscriber{})
	defer cancelEmpty()
	ch2, cancel2 := hub.subscribe("repo-b", voiceControlSubscriber{
		callerActorID: "person-a",
		personActorID: "person-a",
		isAdmin:       true,
	})
	defer cancel2()

	hub.publishPushSignal(substrate.PushSignal{
		Repository: "repo-a",
		Kind:       substrate.PushRaised,
		Thread:     "thr-1",
		Agent:      "acme/app/assistant",
		Person:     "person-a",
		Item: substrate.PushItem{
			Kind:    vocabulary.KindLLMApproval,
			ID:      "appr-1",
			Version: 1,
		},
		At: time.Unix(1_700_000_000, 0).UTC(),
	})

	for name, ch := range map[string]<-chan substrate.VoiceControlEvent{
		"admin":     ch1,
		"non-admin": chNonAdmin,
		"app":       chApp,
	} {
		select {
		case ev := <-ch:
			if ev.Type != "approval.pending" || ev.ID != "appr-1" || ev.ThreadID != "thr-1" || ev.Agent != "acme/app/assistant" {
				t.Fatalf("%s unexpected event: %+v", name, ev)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s timed out waiting for repo-a person-a control event", name)
		}
	}

	for name, ch := range map[string]<-chan substrate.VoiceControlEvent{
		"person-b": ch1OtherPerson,
		"empty":    chEmpty,
		"repo-b":   ch2,
	} {
		select {
		case ev := <-ch:
			t.Fatalf("%s should not receive person-a signal: %+v", name, ev)
		default:
		}
	}

	// Unowned automation/trigger signals go only to admin persons, never apps, non-admins, or empty subscribers.
	hub.publishPushSignal(substrate.PushSignal{
		Repository: "repo-a",
		Kind:       substrate.PushRaised,
		Thread:     "thr-auto",
		Agent:      "acme/app/automation",
		Person:     "",
		Item: substrate.PushItem{
			Kind:    vocabulary.KindLLMApproval,
			ID:      "appr-auto",
			Version: 1,
		},
		At: time.Unix(1_700_000_001, 0).UTC(),
	})

	select {
	case ev := <-ch1:
		if ev.ID != "appr-auto" || ev.ThreadID != "thr-auto" || ev.Agent != "acme/app/automation" {
			t.Fatalf("admin unexpected automation event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("admin timed out waiting for unowned automation signal")
	}

	for name, ch := range map[string]<-chan substrate.VoiceControlEvent{
		"non-admin": chNonAdmin,
		"app":       chApp,
		"empty":     chEmpty,
	} {
		select {
		case ev := <-ch:
			t.Fatalf("%s should not receive unowned automation signal: %+v", name, ev)
		default:
		}
	}
}
