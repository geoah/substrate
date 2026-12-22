package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// propOverrideAgent is the reference naming the agent an override is for.
const propOverrideAgent = "agent"

type agentVoiceOverride struct {
	provider string
	model    string
	voice    string
	mode     string
}

// A repository has one writer. Check the canonical agent after applying a
// possible change of target, in the same transaction as the write.
func (t *txn) guardAgentOverrideWrite(sp *applySpec) error {
	kind := sp.ty.Identity
	switch kind {
	case vocabulary.KindLLMAgentOverride:
	case vocabulary.KindLLMAgentBudget, vocabulary.KindLLMAgentVoice, vocabulary.KindLLMAgentModel:
		if !t.internal {
			return fmt.Errorf("%w: %s has retired, use %s", substrate.ErrValidation, kind, vocabulary.KindLLMAgentOverride)
		}
		return nil
	default:
		return nil
	}
	if review, ok := sp.props["autonomy"]; ok && !t.personalAgentDecision() {
		if sp.existing == nil && review != nil || sp.existing != nil && !jsonEqual(review, sp.existing.Props["autonomy"]) {
			return fmt.Errorf("%w: only the owner chooses the tool review an agent's chats start with", substrate.ErrForbidden)
		}
	}
	path := referencePathOf(sp.props[propOverrideAgent])
	if _, named := sp.props[propOverrideAgent]; !named && sp.existing != nil {
		path = referencePathOf(sp.existing.Props[propOverrideAgent])
	}
	if path == "" {
		return nil
	}
	var other string
	err := t.tx.QueryRowContext(t.ctx, `
		SELECT id FROM records
		 WHERE kind = $1 AND deleted_at IS NULL AND id <> $2 AND props->$3->>$4 = $5
		 ORDER BY id LIMIT 1`,
		kind, sp.id, propOverrideAgent, vocabulary.ReferenceValueKey, path).Scan(&other)
	if err == nil {
		return fmt.Errorf("%w: the settings of %s are already overridden by %s: change that record, or delete it first",
			substrate.ErrConflict, path, vocabulary.RecordPath(kind, other))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (ds *dataset) loadAgentVoiceOverride(ctx context.Context, agentIdentity string) (agentVoiceOverride, error) {
	row, err := ds.agentOverride(ctx, agentIdentity)
	if err != nil || row == nil {
		return agentVoiceOverride{}, err
	}
	var ov agentVoiceOverride
	ov.provider = vocabulary.ReferentID(row.Props["voiceProvider"], typeProvider)
	ov.model, _ = row.Props["voiceModel"].(string)
	ov.voice, _ = row.Props["voice"].(string)
	ov.mode, _ = row.Props["voiceMode"].(string)
	return ov, nil
}

func (ds *dataset) queryOne(ctx context.Context, query string, args ...any) (*erow, error) {
	rows, err := ds.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	row, err := scanRecord(rows)
	if err != nil {
		return nil, err
	}
	return row, rows.Err()
}

func (ds *dataset) agentOverride(ctx context.Context, agentIdentity string) (*erow, error) {
	const kind = vocabulary.KindLLMAgentOverride
	if _, err := ds.resolveType(kind); err != nil {
		return nil, nil
	}
	return ds.queryOne(ctx, `
		SELECT `+recordCols+` FROM records
		 WHERE kind = $1 AND deleted_at IS NULL AND props->$2->>$3 = $4
		 ORDER BY id LIMIT 1`,
		kind, propOverrideAgent, vocabulary.ReferenceValueKey, vocabulary.RecordPath(kindAgent, agentIdentity))
}
