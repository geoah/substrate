package api

import (
	"context"
	"testing"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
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
