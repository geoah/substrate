package engine

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestVoiceOpenAILiveIsTheOpenAIRowsLiveWire(t *testing.T) {
	ctx := context.Background()
	const (
		providerKind = vocabulary.PackageLLM + "/provider"
		agentKind    = vocabulary.PackageCore + "/agent"
	)

	var dialedMu sync.Mutex
	var dialed []*fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		fs := newFakeLiveSession(cfg)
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
	mustPatchInternal(t, ds, providerKind, "openai", map[string]any{"apiKey": "openai-test-key"})

	caps, err := ds.VoiceCapabilities(ctx)
	if err != nil {
		t.Fatalf("VoiceCapabilities: %v", err)
	}
	idx := slices.IndexFunc(caps.Providers, func(p substrate.VoiceProviderCapability) bool { return p.ID == "openai" })
	if idx < 0 {
		t.Fatalf("openai is not a live provider: %+v", caps.Providers)
	}
	p := caps.Providers[idx]
	if p.Wire != substrate.VoiceWireOpenAILive || !p.Ready || p.DefaultModel != "gpt-live-1.2" || p.DefaultVoice != "marin" {
		t.Fatalf("openai capability = %+v", p)
	}
	if !slices.Contains(p.Models, "gpt-live-1.2") || !slices.Contains(p.Models, "gpt-live-1.1") {
		t.Errorf("openai live models = %v", p.Models)
	}
	if len(p.Voices) != len(live.OpenAILiveVoices) || p.Voices[0] != "marin" {
		t.Errorf("openai voices = %v", p.Voices)
	}
	for _, other := range caps.Providers {
		if other.Wire == substrate.VoiceWireGeminiLive && len(other.Voices) != 0 {
			t.Errorf("gemini lists voices it was never given: %v", other.Voices)
		}
	}

	// Moss declares Gemini and Aoede; pointing its voice at the openai row
	// takes the row's model and voice, not Gemini's.
	mossRef := vocabulary.RecordPath(agentKind, mossID)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride,
		Properties: map[string]any{
			"agent":         map[string]any{vocabulary.ReferenceValueKey: mossRef},
			"voiceProvider": map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(providerKind, "openai")},
		},
	}); err != nil {
		t.Fatalf("put llm/agentoverride: %v", err)
	}
	caps, err = ds.VoiceCapabilities(ctx)
	if err != nil {
		t.Fatalf("VoiceCapabilities after override: %v", err)
	}
	var moss substrate.VoiceAgentCapability
	for _, a := range caps.Agents {
		if a.Agent == mossID {
			moss = a
		}
	}
	if moss.Provider != "openai" || moss.Wire != substrate.VoiceWireOpenAILive ||
		moss.Model != "gpt-live-1.2" || moss.Voice != "marin" || !moss.Ready {
		t.Fatalf("moss on openai = %+v", moss)
	}

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{Timezone: "Europe/Amsterdam"})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()
	ready := sess.Ready()
	if ready.Wire != substrate.VoiceWireOpenAILive || ready.Model != "gpt-live-1.2" || ready.Voice != "marin" {
		t.Fatalf("ready = %+v", ready)
	}
	dialedMu.Lock()
	fs := dialed[len(dialed)-1]
	dialedMu.Unlock()
	if fs.cfg.Wire != live.WireOpenAILive || fs.cfg.APIKey != "openai-test-key" {
		t.Fatalf("dialed %+v", fs.cfg)
	}
	// The live model calls no functions, so its guidance names none.
	if strings.Contains(fs.cfg.SystemPrompt, "end_session") || strings.Contains(fs.cfg.SystemPrompt, "ask_moss") ||
		!strings.Contains(fs.cfg.SystemPrompt, "Delegate anything") {
		t.Errorf("system prompt does not describe delegation:\n%s", fs.cfg.SystemPrompt)
	}
	if !slices.ContainsFunc(fs.cfg.Tools, func(d live.ToolDecl) bool { return d.Name == "ask_moss" }) {
		t.Errorf("dual-brain session has no delegate tool: %+v", fs.cfg.Tools)
	}

	// Billed seconds are priced by the minute.
	fs.push(live.Event{Kind: live.EventUsage, Usage: &live.Usage{Seconds: 90}})
	vs := sess.(*voiceSession)
	deadline := time.Now().Add(2 * time.Second)
	for {
		vs.turnStateMu.Lock()
		cost := vs.totalCostUSD
		vs.turnStateMu.Unlock()
		if math.Abs(cost-0.075) < 1e-9 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("90 billed seconds cost $%v, want $0.075", cost)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
