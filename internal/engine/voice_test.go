package engine

import (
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
