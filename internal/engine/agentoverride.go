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
	if t.decidesStartingReview(sp) && !t.personalAgentDecision() {
		return errOwnersReview
	}
	path := referencePathOf(sp.props[propOverrideAgent])
	if _, named := sp.props[propOverrideAgent]; !named && sp.existing != nil {
		path = referencePathOf(sp.existing.Props[propOverrideAgent])
	}
	if path == "" {
		return nil
	}
	if _, agentID, ok := vocabulary.SplitRecordPath(path); ok {
		if ag, err := t.declarations().ResolveAgent(agentID); err == nil && ag.IsExternal() {
			return fmt.Errorf("%w: %s is an external agent and does not accept %s", substrate.ErrValidation, path, kind)
		}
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

var errOwnersReview = fmt.Errorf("%w: only the owner chooses the tool review an agent's chats start with", substrate.ErrForbidden)

// decidesStartingReview reports whether a write changes the review some
// agent's new chats start with: the review itself, the agent a stored one is
// for, or a deleted one coming back.
func (t *txn) decidesStartingReview(sp *applySpec) bool {
	var was any
	if sp.existing != nil {
		was = sp.existing.Props["autonomy"]
	}
	review, named := sp.props["autonomy"]
	if !named {
		review = was
	}
	if sp.existing == nil || sp.existing.DeletedAt != nil {
		return review != nil
	}
	if !jsonEqual(review, was) {
		return true
	}
	agent, named := sp.props[propOverrideAgent]
	return review != nil && named && referencePathOf(agent) != referencePathOf(sp.existing.Props[propOverrideAgent])
}

// guardAgentOverrideDelete keeps an agent's chats from falling back to a
// weaker review than the one their owner chose.
func (t *txn) guardAgentOverrideDelete(kind string, row *erow) error {
	if kind != vocabulary.KindLLMAgentOverride || t.internal || row.DeletedAt != nil || row.Props["autonomy"] == nil || t.personalAgentDecision() {
		return nil
	}
	return errOwnersReview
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
