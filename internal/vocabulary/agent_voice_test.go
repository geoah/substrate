package vocabulary_test

import (
	"testing"

	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
)

func TestMossVoiceManifestLoads(t *testing.T) {
	r, err := vocabulary.LoadFS(kinds.Seed())
	if err != nil {
		t.Fatalf("LoadFS(Seed): %v", err)
	}
	moss, err := r.ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil {
		t.Fatalf("ResolveAgent(moss): %v", err)
	}
	if moss.Voice == nil {
		t.Fatal("moss.Voice is nil")
	}
	if moss.Voice.Provider != "gemini" ||
		moss.Voice.Model != "gemini-2.5-flash-native-audio-preview" ||
		moss.Voice.Voice != "Aoede" ||
		moss.Voice.Mode != vocabulary.AgentVoiceModeDualBrain ||
		moss.Voice.IdleTimeoutSeconds != 60 ||
		moss.Voice.MaxSessionSeconds != 1800 ||
		moss.Voice.StoreAudio ||
		!moss.Voice.Proactive {
		t.Fatalf("moss.Voice = %+v", moss.Voice)
	}
	if len(moss.Voice.FastTools) != 2 || moss.Voice.FastTools[0] != "query" || moss.Voice.FastTools[1] != "neighborhood" {
		t.Fatalf("moss.Voice.FastTools = %v", moss.Voice.FastTools)
	}
}

func TestAgentVoiceValidation(t *testing.T) {
	_, err := loadAgAuthority(t, agAuthority(`  description: voice validation
  prompt: voice prompt
  provider: default
  model: claude-opus-5
  voice:
    mode: bogus
`))
	if err == nil {
		t.Fatal("expected invalid voice.mode to fail")
	}
}
