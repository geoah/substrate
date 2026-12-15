package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// propAgentVoiceAgent is the reference naming the agent an override is for.
const propAgentVoiceAgent = "agent"

type agentVoiceOverride struct {
	provider string
	model    string
	voice    string
	mode     string
}

// guardAgentVoiceWrite holds llm/agentvoice to one live record per agent,
// mirroring guardAgentBudgetWrite so changing an agent's live voice settings
// is a single authoritative record.
func (t *txn) guardAgentVoiceWrite(sp *applySpec) error {
	if sp.ty.Identity != vocabulary.KindLLMAgentVoice {
		return nil
	}
	path := referencePathOf(sp.props[propAgentVoiceAgent])
	if _, named := sp.props[propAgentVoiceAgent]; !named && sp.existing != nil {
		path = referencePathOf(sp.existing.Props[propAgentVoiceAgent])
	}
	if path == "" {
		return nil
	}
	var other string
	err := t.tx.QueryRowContext(t.ctx, `
		SELECT id FROM records
		 WHERE kind = $1 AND deleted_at IS NULL AND id <> $2 AND props->$3->>$4 = $5
		 ORDER BY id LIMIT 1`,
		vocabulary.KindLLMAgentVoice, sp.id, propAgentVoiceAgent, vocabulary.ReferenceValueKey, path).Scan(&other)
	if err == nil {
		return fmt.Errorf("%w: the live voice settings of %s are already overridden by %s: change that record, or delete it first",
			substrate.ErrConflict, path, vocabulary.RecordPath(vocabulary.KindLLMAgentVoice, other))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (ds *dataset) loadAgentVoiceOverride(ctx context.Context, agentIdentity string) (agentVoiceOverride, error) {
	if _, err := ds.resolveType(vocabulary.KindLLMAgentVoice); err != nil {
		return agentVoiceOverride{}, nil
	}
	agentPath := vocabulary.RecordPath(kindAgent, agentIdentity)
	row, err := ds.queryOne(ctx, `
		SELECT `+recordCols+` FROM records
		 WHERE kind = $1 AND deleted_at IS NULL AND props->$2->>$3 = $4
		 ORDER BY id LIMIT 1`,
		vocabulary.KindLLMAgentVoice, propAgentVoiceAgent, vocabulary.ReferenceValueKey, agentPath)
	if err != nil {
		return agentVoiceOverride{}, err
	}
	if row == nil {
		return agentVoiceOverride{}, nil
	}
	var ov agentVoiceOverride
	ov.provider = vocabulary.ReferentID(row.Props["provider"], typeProvider)
	ov.model, _ = row.Props["model"].(string)
	ov.voice, _ = row.Props["voice"].(string)
	ov.mode, _ = row.Props["mode"].(string)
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
