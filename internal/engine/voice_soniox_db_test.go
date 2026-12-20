package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type fakeSonioxPosReport struct {
	playedMs int
	playing  bool
}

type fakeSonioxLiveSession struct {
	*fakeLiveSession
	ctrlMu     sync.Mutex
	sysEvents  []string
	stopCalls  []int
	posReports []fakeSonioxPosReport
}

func newFakeSonioxLiveSession(cfg live.Config) *fakeSonioxLiveSession {
	return &fakeSonioxLiveSession{
		fakeLiveSession: &fakeLiveSession{
			cfg:    cfg,
			events: make(chan live.Event, 32),
		},
	}
}

func (s *fakeSonioxLiveSession) SendSystemEvent(_ context.Context, text string) error {
	s.ctrlMu.Lock()
	defer s.ctrlMu.Unlock()
	s.sysEvents = append(s.sysEvents, text)
	return nil
}

func (s *fakeSonioxLiveSession) StopAgentOutput(_ context.Context, playedMs int) error {
	s.ctrlMu.Lock()
	defer s.ctrlMu.Unlock()
	s.stopCalls = append(s.stopCalls, playedMs)
	return nil
}

func (s *fakeSonioxLiveSession) ReportPlaybackPosition(_ context.Context, playedMs int, playing bool) error {
	s.ctrlMu.Lock()
	defer s.ctrlMu.Unlock()
	s.posReports = append(s.posReports, fakeSonioxPosReport{playedMs: playedMs, playing: playing})
	return nil
}

func TestVoiceSonioxOmnioConfigOverrideAndSession(t *testing.T) {
	ctx := context.Background()
	const (
		providerKind = vocabulary.PackageLLM + "/provider"
		modelKind    = vocabulary.PackageLLM + "/model"
		agentKind    = vocabulary.PackageCore + "/agent"
	)

	var dialedMu sync.Mutex
	var dialed []*fakeSonioxLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		fs := newFakeSonioxLiveSession(cfg)
		dialedMu.Lock()
		dialed = append(dialed, fs)
		dialedMu.Unlock()
		return fs, nil
	}

	ds := openInternalDataset(t,
		WithLLMProviderSeed(true),
		WithRecordSeed(true),
		WithTestLiveDialer(dialer),
	)

	// Give gemini a key too so default & session-override fallback tests work.
	mustPatchInternal(t, ds, providerKind, "gemini", map[string]any{
		"apiKey": "gemini-test-key",
	})

	// Add Soniox provider and omnio-v1 live model.
	mustPutInternal(t, ds, substrate.PutInput{
		Kind: providerKind,
		ID:   "soniox",
		Properties: map[string]any{
			"label":       "Soniox",
			"wire":        "openai",
			"baseURL":     "https://api.soniox.com/v1",
			"liveWire":    "sonioxomnio",
			"liveBaseURL": "wss://interactions-rt.soniox.com/v1/interactions-websocket",
			"apiKey":      "soniox-test-key",
		},
	})
	mustPutInternal(t, ds, substrate.PutInput{
		Kind: modelKind,
		ID:   "soniox:omnio-v1",
		Properties: map[string]any{
			"provider": map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(providerKind, "soniox")},
			"model":    "omnio-v1",
			"label":    "Omnio v1",
			"live":     true,
		},
	})

	caps, err := ds.VoiceCapabilities(ctx)
	if err != nil {
		t.Fatalf("VoiceCapabilities: %v", err)
	}
	var foundSoniox bool
	for _, p := range caps.Providers {
		if p.ID == "soniox" {
			foundSoniox = true
			if p.Wire != substrate.VoiceWireSonioxOmnio || !p.Ready {
				t.Fatalf("unexpected soniox provider capability: %+v", p)
			}
			if len(p.Models) == 0 || p.Models[0] != "omnio-v1" {
				t.Fatalf("soniox models = %v, want [omnio-v1]", p.Models)
			}
		}
	}
	if !foundSoniox {
		t.Fatalf("expected soniox in VoiceCapabilities.Providers, got %+v", caps.Providers)
	}

	// Default moss remains on gemini before override.
	for _, a := range caps.Agents {
		if a.Agent == mossID {
			if a.Provider != "gemini" || a.Wire != "geminilive" || a.Source != "owner" {
				t.Fatalf("initial moss capability = %+v", a)
			}
		}
	}

	keyProviderRow(t, ds, "anthropic")
	// The chat preference is separate from the voice provider and model.
	mossRef := vocabulary.RecordPath(agentKind, mossID)
	sonioxRef := vocabulary.RecordPath(providerKind, "soniox")
	created, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride,
		Properties: map[string]any{
			"agent":         map[string]any{vocabulary.ReferenceValueKey: mossRef},
			"voiceProvider": map[string]any{vocabulary.ReferenceValueKey: sonioxRef},
			"model":         "anthropic:claude-sonnet-5-5",
			"voiceModel":    "omnio-v1",
			"voice":         "Emma",
			"voiceMode":     "dualbrain",
		},
	})
	if err != nil {
		t.Fatalf("put llm/agentoverride: %v", err)
	}

	// Second override for the same agent must fail with ErrConflict.
	_, dupErr := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride,
		Properties: map[string]any{
			"agent": map[string]any{vocabulary.ReferenceValueKey: mossRef},
			"voice": "Aoede",
		},
	})
	if !errors.Is(dupErr, substrate.ErrConflict) {
		t.Fatalf("duplicate agentoverride err = %v, want ErrConflict", dupErr)
	}

	// Capabilities now reflect override on moss.
	caps, err = ds.VoiceCapabilities(ctx)
	if err != nil {
		t.Fatalf("VoiceCapabilities after override: %v", err)
	}
	var mossCap substrate.VoiceAgentCapability
	for _, a := range caps.Agents {
		if a.Agent == mossID {
			mossCap = a
		}
	}
	if mossCap.Provider != "soniox" || mossCap.Wire != substrate.VoiceWireSonioxOmnio ||
		mossCap.Model != "omnio-v1" || mossCap.Voice != "Emma" ||
		mossCap.Source != "owner" || !mossCap.Ready {
		t.Fatalf("overridden moss capability = %+v", mossCap)
	}

	// Open session without request overrides -> uses Soniox Omnio override.
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{
		Timezone:    "Europe/Amsterdam",
		Environment: noSandbox,
	})
	if err != nil {
		t.Fatalf("OpenVoiceSession(soniox): %v", err)
	}
	ready := sess.Ready()
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: ready.ThreadID})
	if err != nil || row == nil || threadEnvironment(row) != noSandbox || propString(row, "defaultModelRecord") != "anthropic:claude-sonnet-5-5" {
		_ = sess.Close()
		t.Fatalf("voice chat did not retain the chat model and sandbox selection: %v, %v", row, err)
	}
	if ready.Provider != "soniox" || ready.Wire != substrate.VoiceWireSonioxOmnio ||
		ready.Model != "omnio-v1" || ready.Voice != "Emma" {
		_ = sess.Close()
		t.Fatalf("ready = %+v", ready)
	}

	dialedMu.Lock()
	fs := dialed[len(dialed)-1]
	dialedMu.Unlock()
	if fs.cfg.Wire != live.WireSonioxOmnio || fs.cfg.Timezone != "Europe/Amsterdam" || fs.cfg.MaxDuration <= 0 {
		_ = sess.Close()
		t.Fatalf("dialed live.Config = %+v", fs.cfg)
	}

	// Test Replace transcript resets partial buffer, barge_in -> StopAgentOutput, playback.position -> ReportPlaybackPosition.
	fs.push(live.Event{Kind: live.EventInputTranscript, Text: "hel", Final: false, Replace: true})
	readClientEventsUntil(t, sess.Events(), 2*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["text"] == "hel"
	})
	fs.push(live.Event{Kind: live.EventInputTranscript, Text: "hello", Final: false, Replace: true})
	events := readClientEventsUntil(t, sess.Events(), 2*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["final"] == false && ev["text"] != "hel"
	})
	if got, _ := events[len(events)-1]["text"].(string); got != "hello" {
		_ = sess.Close()
		t.Fatalf("expected replaced transcript.user = %q, got %q", "hello", got)
	}
	fs.push(live.Event{Kind: live.EventInputTranscript, Text: "", Final: false, Replace: true})
	events = readClientEventsUntil(t, sess.Events(), 2*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["final"] == false && ev["text"] == ""
	})
	if len(events) == 0 {
		_ = sess.Close()
		t.Fatal("expected empty non-final transcript.user event to clear partial caption")
	}

	if err := sess.SendControl(map[string]any{"type": "barge_in", "epoch": 1, "playedMs": 320}); err != nil {
		_ = sess.Close()
		t.Fatalf("SendControl(barge_in): %v", err)
	}
	if err := sess.SendControl(map[string]any{"type": "playback.position", "epoch": 1, "playedMs": 450, "playing": true}); err != nil {
		_ = sess.Close()
		t.Fatalf("SendControl(playback.position): %v", err)
	}
	if err := sess.SendAudio(substrate.FrameKindPCM16, []byte{1, 2, 3, 4}); err != nil {
		_ = sess.Close()
		t.Fatalf("SendAudio: %v", err)
	}
	_ = sess.Close()

	fs.ctrlMu.Lock()
	stopCalls := append([]int(nil), fs.stopCalls...)
	posReports := append([]fakeSonioxPosReport(nil), fs.posReports...)
	fs.ctrlMu.Unlock()
	if len(stopCalls) != 1 || stopCalls[0] != 320 {
		t.Fatalf("StopAgentOutput calls = %v, want [320]", stopCalls)
	}
	if len(posReports) != 1 || posReports[0].playedMs != 450 || !posReports[0].playing {
		t.Fatalf("ReportPlaybackPosition calls = %+v, want [{450 true}]", posReports)
	}

	// Per-session provider override selects Gemini without modifying the persistent override.
	sessGem, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{
		Provider: "gemini",
	})
	if err != nil {
		t.Fatalf("OpenVoiceSession(gemini override): %v", err)
	}
	readyGem := sessGem.Ready()
	_ = sessGem.Close()
	if readyGem.Provider != "gemini" || readyGem.Wire != "geminilive" {
		t.Fatalf("per-session gemini override ready = %+v", readyGem)
	}

	// Removing override restores default Gemini capability.
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentOverride, created.ID, substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete agentoverride: %v", err)
	}
	caps, err = ds.VoiceCapabilities(ctx)
	if err != nil {
		t.Fatalf("VoiceCapabilities after delete: %v", err)
	}
	for _, a := range caps.Agents {
		if a.Agent == mossID && (a.Provider != "gemini" || a.Source != "owner") {
			t.Fatalf("restored moss capability = %+v, want default gemini", a)
		}
	}
}
