package api

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type voiceRequestCaptureDataset struct {
	*voiceStubDataset
	capturedReq substrate.VoiceSessionRequest
	called      bool
}

func (v *voiceRequestCaptureDataset) OpenVoiceSession(ctx context.Context, actor substrate.Actor, name string, req substrate.VoiceSessionRequest) (substrate.VoiceSession, error) {
	v.called = true
	v.capturedReq = req
	return v.voiceStubDataset.OpenVoiceSession(ctx, actor, name, req)
}

func TestScopedOpenVoiceSessionStripsProviderAndModel(t *testing.T) {
	t.Parallel()
	const moss = "substrate.reamde.dev/assistant/moss"
	inner := &voiceRequestCaptureDataset{
		voiceStubDataset: &voiceStubDataset{
			session: newFakeVoiceSession(moss, "thr-1"),
		},
	}
	grant, err := scope.NewGrant([]string{"agents:" + moss})
	if err != nil {
		t.Fatal(err)
	}
	sd := &scopedDataset{
		inner:        inner,
		grant:        appReach{grant},
		actor:        substrate.Actor("app:notes.example.org"),
		agentCovered: map[string]bool{moss: true},
	}
	sess, err := sd.OpenVoiceSession(t.Context(), substrate.ActorPerson, moss, substrate.VoiceSessionRequest{
		Provider: "soniox",
		Model:    "omnio-v1",
		Voice:    "Emma",
	})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	_ = sess.Close()
	if !inner.called {
		t.Fatal("expected inner OpenVoiceSession to be called")
	}
	if inner.capturedReq.Provider != "" || inner.capturedReq.Model != "" {
		t.Fatalf("scoped OpenVoiceSession kept provider=%q model=%q, want empty",
			inner.capturedReq.Provider, inner.capturedReq.Model)
	}
	if inner.capturedReq.Voice != "Emma" {
		t.Fatalf("scoped OpenVoiceSession voice=%q, want Emma", inner.capturedReq.Voice)
	}
}

type voiceControlStubDataset struct {
	*voiceStubDataset
	kindsList    []substrate.KindInfo
	records      map[string]*substrate.Record
	unsubscribed atomic.Bool
}

func (v *voiceControlStubDataset) Kinds(context.Context) ([]substrate.KindInfo, error) {
	return v.kindsList, nil
}

func (v *voiceControlStubDataset) Get(_ context.Context, kind, id string) (*substrate.Record, error) {
	if rec, ok := v.records[vocabulary.RecordPath(kind, id)]; ok {
		return rec, nil
	}
	return nil, fmt.Errorf("%w: %s/%s", substrate.ErrNotFound, kind, id)
}

func (v *voiceControlStubDataset) SubscribeVoiceControl(context.Context, substrate.Actor, string) (<-chan substrate.VoiceControlEvent, func(), error) {
	return v.ctrlCh, func() { v.unsubscribed.Store(true) }, nil
}

func TestScopedVoiceControlFiltersEventsAndCleansUp(t *testing.T) {
	t.Parallel()
	const (
		moss     = "substrate.reamde.dev/assistant/moss"
		other    = "acme.example.org/app/other"
		noteKind = "acme.example.org/app/note"
	)

	// 1. Grant without agents: must be refused.
	noTalkGrant, err := scope.NewGrant([]string{"read:" + noteKind})
	if err != nil {
		t.Fatal(err)
	}
	sdNoTalk := newScopedDataset(&voiceStubDataset{ctrlCh: make(chan substrate.VoiceControlEvent)}, noTalkGrant, substrate.Actor("app:notes.example.org"))
	if _, _, err := sdNoTalk.SubscribeVoiceControl(t.Context(), substrate.ActorPerson, ""); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("expected ErrForbidden without agents scope, got %v", err)
	}

	// 2. Grant with agents:moss + read:noteKind streams only moss/thr-moss events.
	inner := &voiceControlStubDataset{
		voiceStubDataset: &voiceStubDataset{
			ctrlCh: make(chan substrate.VoiceControlEvent, 16),
		},
		kindsList: []substrate.KindInfo{
			{Identity: kindAgent},
			{Identity: kindThread},
			{Identity: kindRequest},
			{Identity: noteKind},
		},
		records: map[string]*substrate.Record{
			vocabulary.RecordPath(kindAgent, moss): {
				Kind: kindAgent,
				ID:   moss,
				Properties: map[string]any{
					"permissions": map[string]any{
						"reads": map[string]any{"kinds": []any{noteKind}},
					},
				},
			},
			vocabulary.RecordPath(kindAgent, other): {
				Kind: kindAgent,
				ID:   other,
				Properties: map[string]any{
					"permissions": map[string]any{
						"reads": map[string]any{"kinds": []any{noteKind}},
					},
				},
			},
			vocabulary.RecordPath(kindThread, "thr-moss"): {
				Kind:       kindThread,
				ID:         "thr-moss",
				Properties: map[string]any{"agent": map[string]any{"ref": vocabulary.RecordPath(kindAgent, moss)}},
			},
			vocabulary.RecordPath(kindThread, "thr-other"): {
				Kind:       kindThread,
				ID:         "thr-other",
				Properties: map[string]any{"agent": map[string]any{"ref": vocabulary.RecordPath(kindAgent, other)}},
			},
		},
	}

	grant, err := scope.NewGrant([]string{"agents:" + moss, "read:" + noteKind})
	if err != nil {
		t.Fatal(err)
	}
	sd := newScopedDataset(inner, grant, substrate.Actor("app:notes.example.org"))

	ch, cancel, err := sd.SubscribeVoiceControl(t.Context(), substrate.ActorPerson, "dev-1")
	if err != nil {
		t.Fatalf("SubscribeVoiceControl: %v", err)
	}

	// Disallowed agent -> dropped.
	inner.ctrlCh <- substrate.VoiceControlEvent{Type: "approval.pending", ID: "drop-other-agent", ThreadID: "thr-other", Agent: other}
	// Thread belonging to disallowed agent even with empty Agent -> dropped.
	inner.ctrlCh <- substrate.VoiceControlEvent{Type: "approval.pending", ID: "drop-other-thread", ThreadID: "thr-other"}
	// Spoofed Agent with disallowed ThreadID -> dropped.
	inner.ctrlCh <- substrate.VoiceControlEvent{Type: "approval.pending", ID: "drop-spoofed-agent", ThreadID: "thr-other", Agent: moss}
	// Unattributed event -> dropped.
	inner.ctrlCh <- substrate.VoiceControlEvent{Type: "proactive.prompt", ID: "drop-empty"}
	// Patch request without decide: or read:KindRecordPatchRequest -> dropped.
	inner.ctrlCh <- substrate.VoiceControlEvent{Type: "approval.pending", Kind: kindRequest, ID: "drop-req", ThreadID: "thr-moss", Agent: moss}
	// Allowed event for moss/thr-moss -> delivered.
	inner.ctrlCh <- substrate.VoiceControlEvent{Type: "approval.pending", Kind: vocabulary.KindLLMApproval, ID: "keep-moss", ThreadID: "thr-moss", Agent: moss}

	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("channel closed unexpectedly")
		}
		if ev.ID != "keep-moss" {
			t.Fatalf("received disallowed event %+v, want keep-moss", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for allowed event")
	}

	// Ensure no disallowed events remain queued.
	select {
	case ev, ok := <-ch:
		if ok {
			t.Fatalf("unexpected extra event %+v", ev)
		}
	case <-time.After(50 * time.Millisecond):
	}

	cancel()
	if !inner.unsubscribed.Load() {
		t.Fatal("expected cancel to call inner unsubscribe")
	}
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected channel to close after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for channel close after cancel")
	}
}
