package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestConsolidateAgentOverrides(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _, id := runsOnChatFixture(t)
	ag, err := ds.registry().ResolveAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	id = ag.Identity()
	legacy := []substrate.PutInput{
		{Kind: vocabulary.KindLLMAgentVoice, Properties: map[string]any{"model": "audio", "provider": "first", "mode": "direct", "voice": "Emma"}},
		{Kind: vocabulary.KindLLMAgentBudget, Properties: map[string]any{"spendCentsPerDay": 0, "voiceMinutesPerDay": 20}},
		{Kind: vocabulary.KindLLMAgentModel, Properties: map[string]any{"model": "second:m2"}},
	}
	for _, in := range legacy {
		in.Properties["agent"] = map[string]any{"ref": vocabulary.RecordPath(kindAgent, id)}
		if _, err := ds.putInternal(ctx, substrate.ActorPerson, in); err != nil {
			t.Fatal(err)
		}
	}
	if err := ds.consolidateAgentOverrides(ctx); err != nil {
		t.Fatal(err)
	}
	for _, in := range legacy {
		if rows, err := ds.liveRowsOf(ctx, in.Kind); err != nil || len(rows) != 0 {
			t.Fatalf("old %s rows %v: %v", in.Kind, rows, err)
		}
		if _, err := ds.Put(ctx, substrate.ActorPerson, in); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("retired %s write: %v", in.Kind, err)
		}
	}
	row, err := ds.agentOverride(ctx, id)
	if err != nil || row == nil {
		t.Fatalf("override: %v, %v", row, err)
	}
	if voiceAnyInt(row.Props["voiceMinutesPerDay"]) != 20 {
		t.Fatal(row.Props)
	}
	ov, err := ds.loadAgentVoiceOverride(ctx, id)
	if err != nil || ov != (agentVoiceOverride{provider: "first", model: "audio", mode: "direct", voice: "Emma"}) {
		t.Fatalf("voice: %+v, %v", ov, err)
	}
	caps, err := ds.ownerSpendCaps(ctx)
	if err != nil || caps[id].id != row.ID || caps[id].cents != 0 {
		t.Fatalf("caps: %v, %v", caps, err)
	}
	if choice, err := ds.chooseRunsOn(ctx, ag, ""); err != nil || choice.entry != "second:m2" {
		t.Fatalf("model: %+v, %v", choice, err)
	}
	mustPatchInternal(t, ds, row.Kind, row.ID, map[string]any{"voiceModel": nil, "spendCentsPerDay": nil})
	if err := ds.consolidateAgentOverrides(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := ds.agentOverride(ctx, id)
	if err != nil || after == nil || after.ID != row.ID || after.Props["voiceModel"] != nil || after.Props["spendCentsPerDay"] != nil || after.Props["voice"] != "Emma" || vocabulary.ReferentID(after.Props["model"], typeModel) != "second:m2" {
		t.Fatalf("after reset: %+v, %v", after, err)
	}
}
