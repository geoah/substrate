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
	ch1, cancel1 := hub.subscribe("repo-a", "person-a")
	defer cancel1()
	ch1OtherPerson, cancel1Other := hub.subscribe("repo-a", "person-b")
	defer cancel1Other()
	ch2, cancel2 := hub.subscribe("repo-b", "")
	defer cancel2()

	hub.publishPushSignal(substrate.PushSignal{
		Repository: "repo-a",
		Kind:       substrate.PushRaised,
		Thread:     "thr-1",
		Person:     "person-a",
		Item: substrate.PushItem{
			Kind:    vocabulary.KindLLMApproval,
			ID:      "appr-1",
			Version: 1,
		},
		At: time.Unix(1_700_000_000, 0).UTC(),
	})

	select {
	case ev := <-ch1:
		if ev.Type != "approval.pending" || ev.ID != "appr-1" || ev.ThreadID != "thr-1" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for repo-a person-a control event")
	}

	select {
	case ev := <-ch1OtherPerson:
		t.Fatalf("person-b should not receive person-a signal: %+v", ev)
	default:
	}

	select {
	case ev := <-ch2:
		t.Fatalf("repo-b should not receive repo-a signal: %+v", ev)
	default:
	}
}
