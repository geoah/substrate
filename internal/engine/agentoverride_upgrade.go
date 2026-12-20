package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Run after the shipped upgrade declares agentoverride. The normal record
// writes and tombstones land together in the changelog. Reopening or replaying
// a converted repository finds no old rows, even after the owner resets a field.
func (ds *dataset) consolidateAgentOverrides(ctx context.Context) error {
	if ds.svc.readOnly {
		return nil
	}
	if _, ok := ds.registry().ByIdentity(vocabulary.KindLLMAgentOverride); !ok {
		return nil
	}
	const pending = `SELECT EXISTS (SELECT 1 FROM records WHERE kind IN ($1,$2,$3) AND deleted_at IS NULL)`
	var found bool
	err := ds.db.QueryRowContext(ctx, pending, vocabulary.KindLLMAgentBudget, vocabulary.KindLLMAgentVoice, vocabulary.KindLLMAgentModel).Scan(&found)
	if err != nil || !found {
		return err
	}
	return ds.inTx(ctx, substrate.ActorSeed, true, func(t *txn) error {
		return t.mergeAgentOverrides()
	})
}

func (t *txn) mergeAgentOverrides() error {
	const target = vocabulary.KindLLMAgentOverride
	byAgent := map[string][]*erow{}
	for _, kind := range []string{vocabulary.KindLLMAgentBudget, vocabulary.KindLLMAgentVoice, vocabulary.KindLLMAgentModel, target} {
		rows, err := t.liveRowsOf(kind)
		if err != nil {
			return err
		}
		for _, r := range rows {
			id := vocabulary.ReferentID(r.Props["agent"], kindAgent)
			byAgent[id] = append(byAgent[id], r)
		}
	}
	for _, agent := range slices.Sorted(maps.Keys(byAgent)) {
		group := byAgent[agent]
		if group[0].Kind == target {
			continue
		}
		// A removed agent can leave an orphan. Keep its old settings until
		// the agent exists again rather than blocking the repository's open.
		row, err := t.loadRow(eref{Kind: kindAgent, ID: agent}, false)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			continue
		}
		props := map[string]any{"agent": group[0].Props["agent"]}
		var id string
		for _, r := range group {
			if r.Kind == target {
				id = r.ID
				for k := range r.Props {
					delete(props, k)
				}
				continue
			}
			copyAgentSettings(props, r)
		}
		if len(props) > 0 {
			if _, err := t.put(substrate.PutInput{Kind: target, ID: id, Properties: props}); err != nil {
				return err
			}
		}
		for _, r := range group {
			if r.Kind != target {
				if _, err := t.softDelete(r.ref()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func copyAgentSettings(dst map[string]any, row *erow) {
	fields := map[string]string{}
	switch row.Kind {
	case vocabulary.KindLLMAgentBudget:
		fields = map[string]string{"spendCentsPerDay": "spendCentsPerDay", "voiceMinutesPerDay": "voiceMinutesPerDay"}
	case vocabulary.KindLLMAgentModel:
		fields = map[string]string{"model": "model"}
	case vocabulary.KindLLMAgentVoice:
		fields = map[string]string{"provider": "voiceProvider", "model": "voiceModel", "voice": "voice", "mode": "voiceMode"}
	}
	for old, key := range fields {
		value, ok := row.Props[old]
		if !ok {
			continue
		}
		// Imports may contain duplicates. Keep the first voice and model, and
		// the lowest daily spend cap just as the old readers did.
		if prev, exists := dst[key]; exists && (key != "spendCentsPerDay" || voiceAnyInt(prev) <= voiceAnyInt(value)) {
			continue
		}
		dst[key] = value
	}
}
