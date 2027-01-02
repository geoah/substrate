package engine

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/bridge"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	propThreadBridge   = "bridge"
	propThreadTarget   = "target"
	propThreadExternal = "external"

	bridgeStatusWaiting   = "waiting"
	bridgeStatusConnected = "connected"
	bridgeStatusOffline   = "offline"

	interactionDeliveryPending   = "pending"
	interactionDeliveryDelivered = "delivered"
	interactionDeliveryFailed    = "failed"

	bridgeCallTimeout = 30 * time.Second
	maxExternalDepth  = 3
)

// activeTurn is stored in dataset.runningThreads for both native agentLoop
// runs and external bridge turns so AttachAgentTurn never assumes *agentLoop.
type activeTurn interface {
	turnHub() *turnHub
	isExternal() bool
}

// externalTurn tracks an active external session's in-memory turnHub and live
// event sequence deduplication. It never holds a native chatTurns slot.
type externalTurn struct {
	threadID string
	bridgeID string
	h        *turnHub

	mu      sync.Mutex
	runID   string
	lastSeq int64
}

func newExternalTurn(threadID, bridgeID string) *externalTurn {
	return &externalTurn{
		threadID: threadID,
		bridgeID: bridgeID,
		h:        newTurnHub(),
	}
}

func (e *externalTurn) turnHub() *turnHub { return e.h }
func (e *externalTurn) isExternal() bool  { return true }

func (e *externalTurn) acceptSeq(runID string, seq int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if runID != "" && runID != e.runID {
		e.runID = runID
		e.lastSeq = 0
	}
	if seq <= e.lastSeq {
		return false
	}
	e.lastSeq = seq
	return true
}

// bridgeLinks tracks live WebSocket connections for external agent bridges.
type bridgeLinks struct {
	ds *dataset

	mu     sync.Mutex
	closed bool
	conns  map[string]bridge.Conn
}

func newBridgeLinks(ds *dataset) *bridgeLinks {
	return &bridgeLinks{ds: ds, conns: map[string]bridge.Conn{}}
}

func (b *bridgeLinks) close() {
	b.mu.Lock()
	b.closed = true
	conns := b.conns
	b.conns = map[string]bridge.Conn{}
	b.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
	// Detach every live external turnHub without settling its remote thread.
	var detach []*externalTurn
	b.ds.runningThreads.Range(func(k, v any) bool {
		if et, ok := v.(*externalTurn); ok {
			detach = append(detach, et)
			b.ds.runningThreads.Delete(k)
		}
		return true
	})
	for _, et := range detach {
		et.h.finish(nil, nil)
	}
}

func (b *bridgeLinks) set(bridgeID string, conn bridge.Conn) (prev bridge.Conn, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, false
	}
	prev = b.conns[bridgeID]
	b.conns[bridgeID] = conn
	return prev, true
}

func (b *bridgeLinks) remove(bridgeID string, conn bridge.Conn) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conns[bridgeID] != conn {
		return false
	}
	delete(b.conns, bridgeID)
	return true
}

func (b *bridgeLinks) get(bridgeID string) (bridge.Conn, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	conn, ok := b.conns[bridgeID]
	return conn, ok
}

func (b *bridgeLinks) disconnect(bridgeID string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	conn := b.conns[bridgeID]
	delete(b.conns, bridgeID)
	b.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	b.ds.detachExternalTurns(bridgeID)
}

func (b *bridgeLinks) call(ctx context.Context, bridgeID, op string, payload, out any) error {
	conn, ok := b.get(bridgeID)
	if !ok {
		return fmt.Errorf("%w: bridge %s is offline", substrate.ErrUnavailable, bridgeID)
	}
	cctx, cancel := context.WithTimeout(ctx, bridgeCallTimeout)
	defer cancel()
	if err := conn.Call(cctx, op, payload, out); err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: bridge %s %s: %w", substrate.ErrUnavailable, bridgeID, op, err)
		}
		return err
	}
	return nil
}

func isExternalThread(row *erow) bool {
	return row != nil && propRefID(row.Props[propThreadBridge]) != ""
}

func (ds *dataset) detachExternalTurns(bridgeID string) {
	var detach []*externalTurn
	ds.runningThreads.Range(func(k, v any) bool {
		if et, ok := v.(*externalTurn); ok && et.bridgeID == bridgeID {
			detach = append(detach, et)
			ds.runningThreads.Delete(k)
		}
		return true
	})
	for _, et := range detach {
		et.h.finish(nil, nil)
	}
}

func (ds *dataset) ownerPersonCtx(ctx context.Context) context.Context {
	return substrate.WithOnBehalfOf(ctx, substrate.ActorPerson)
}

func (ds *dataset) setBridgeStatus(ctx context.Context, bridgeID, status, detail string) {
	rctx := ds.ownerPersonCtx(ctx)
	_ = ds.runRecordTx(rctx, substrate.ActorSystem, exemptBridge, func(t *txn) error {
		ref := eref{Kind: vocabulary.KindLLMAgentBridge, ID: bridgeID}
		row, err := t.loadRow(ref, true)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		if propString(row, "status") == status && propString(row, "statusDetail") == detail {
			return nil
		}
		props := map[string]any{
			"status":   status,
			"lastSeen": t.now.Format(time.RFC3339Nano),
		}
		if detail != "" {
			props["statusDetail"] = detail
		} else if row.Props["statusDetail"] != nil {
			props["statusDetail"] = nil
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: props})
		return err
	})
}

// NewBridgeToken mints a per-bridge sbr_ token, stores its SHA-256 hash on the
// llm/agentbridge record, and drops any active link using the old token.
func (ds *dataset) NewBridgeToken(ctx context.Context, actor substrate.Actor, bridgeID string) (string, error) {
	if !ds.personalControl(ctx, ds.db, actor) {
		return "", fmt.Errorf("%w: only the owner may mint a bridge token", substrate.ErrForbidden)
	}
	if !vocabulary.ValidID(bridgeID) {
		return "", fmt.Errorf("%w: bridge %q is not a valid id", substrate.ErrValidation, bridgeID)
	}
	token := bridge.NewToken(ds.info.ID, bridgeID)
	hash := bridge.TokenHash(token)
	var oldConn bridge.Conn
	err := ds.runRecordTx(ds.ownerPersonCtx(ctx), substrate.ActorSystem, exemptBridge, func(t *txn) error {
		ref := eref{Kind: vocabulary.KindLLMAgentBridge, ID: bridgeID}
		row, err := t.loadRow(ref, true)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return fmt.Errorf("%w: bridge %s", substrate.ErrNotFound, bridgeID)
		}
		ag, err := t.declarations().ResolveAgent(propRefID(row.Props["agent"]))
		if err != nil || !ag.IsExternal() {
			return fmt.Errorf("%w: bridge %s must reference a runtime:external agent", substrate.ErrValidation, bridgeID)
		}
		props := map[string]any{"tokenHash": hash}
		if propString(row, "status") == "" {
			props["status"] = bridgeStatusWaiting
		}
		if _, err := t.patch(ref, substrate.PatchInput{Properties: props}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if ds.bridges != nil {
		if prev, ok := ds.bridges.get(bridgeID); ok {
			oldConn = prev
		}
	}
	if oldConn != nil {
		_ = oldConn.Close()
	}
	return token, nil
}

// CheckBridgeToken validates an sbr_ bearer token against its live, enabled
// llm/agentbridge record and returns the bridge record id.
func (ds *dataset) CheckBridgeToken(ctx context.Context, token string) (string, error) {
	repo, bridgeID, ok := bridge.ParseToken(token)
	if !ok || repo != ds.info.ID || !vocabulary.ValidID(bridgeID) {
		return "", substrate.ErrAuth
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMAgentBridge, ID: bridgeID})
	if err != nil {
		return "", err
	}
	if row == nil || row.DeletedAt != nil {
		return "", substrate.ErrAuth
	}
	stored := propString(row, "tokenHash")
	if stored == "" || subtle.ConstantTimeCompare([]byte(stored), []byte(bridge.TokenHash(token))) != 1 {
		return "", substrate.ErrAuth
	}
	if row.Props["enabled"] != true {
		return "", fmt.Errorf("%w: bridge %s is disabled", substrate.ErrUnavailable, bridgeID)
	}
	return bridgeID, nil
}

// AcceptBridge registers a live JSON-over-WebSocket bridge connection and holds
// it until the connection closes or the dataset shuts down.
func (ds *dataset) AcceptBridge(ctx context.Context, token string, conn bridge.Conn) error {
	bridgeID, err := ds.CheckBridgeToken(ctx, token)
	if err != nil {
		_ = conn.Close()
		return err
	}
	prev, ok := ds.bridges.set(bridgeID, conn)
	if !ok {
		_ = conn.Close()
		return fmt.Errorf("%w: server is shutting down", substrate.ErrUnavailable)
	}
	if prev != nil {
		_ = prev.Close()
	}
	ds.setBridgeStatus(ctx, bridgeID, bridgeStatusConnected, "")
	detachCtx := context.WithoutCancel(ctx)
	ds.spawn("bridge flush interactions", func(bgCtx context.Context) {
		ds.flushPendingInteractions(bgCtx, bridgeID)
	})
	ds.spawn("bridge watch disconnect", func(context.Context) {
		<-conn.Done()
		if ds.bridges.remove(bridgeID, conn) {
			ds.detachExternalTurns(bridgeID)
			ds.setBridgeStatus(detachCtx, bridgeID, bridgeStatusOffline, "")
		}
	})
	return nil
}

func (ds *dataset) loadEnabledBridge(ctx context.Context, bridgeID string) (*erow, *vocabulary.Agent, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMAgentBridge, ID: bridgeID})
	if err != nil {
		return nil, nil, err
	}
	if row == nil || row.DeletedAt != nil {
		return nil, nil, fmt.Errorf("%w: bridge %s", substrate.ErrNotFound, bridgeID)
	}
	if row.Props["enabled"] != true {
		return nil, nil, fmt.Errorf("%w: bridge %s is disabled", substrate.ErrUnavailable, bridgeID)
	}
	ag, err := ds.registry().ResolveAgent(propRefID(row.Props["agent"]))
	if err != nil || !ag.IsExternal() {
		return nil, nil, fmt.Errorf("%w: bridge %s agent is not a live external agent", substrate.ErrValidation, bridgeID)
	}
	return row, ag, nil
}

func bridgeTargetID(bridgeID, externalID string) string {
	sum := sha256.Sum256([]byte(bridgeID + "\x00" + externalID))
	return "btgt-" + hex.EncodeToString(sum[:10])
}

func externalThreadID(bridgeID, externalSessionID string) string {
	bSum := sha256.Sum256([]byte(bridgeID))
	sSum := sha256.Sum256([]byte(externalSessionID))
	return "ext-" + hex.EncodeToString(bSum[:4]) + "-" + hex.EncodeToString(sSum[:12])
}

func externalMessageID(threadID, externalItemID string) string {
	sum := sha256.Sum256([]byte(threadID + "\x00" + externalItemID))
	return "extm-" + hex.EncodeToString(sum[:12])
}

func externalInteractionID(threadID, externalRequestID string) string {
	sum := sha256.Sum256([]byte(threadID + "\x00" + externalRequestID))
	return "exti-" + hex.EncodeToString(sum[:12])
}

func bridgeModelsProps(models []bridge.Model) []any {
	if len(models) == 0 {
		return nil
	}
	out := make([]any, 0, len(models))
	for _, m := range models {
		if m.ID == "" {
			continue
		}
		label := m.Label
		if label == "" {
			label = m.ID
		}
		item := map[string]any{"id": m.ID, "label": label}
		if m.Provider != "" {
			item["provider"] = m.Provider
		}
		if m.ProviderLabel != "" {
			item["providerLabel"] = m.ProviderLabel
		}
		if m.Default {
			item["default"] = true
		}
		if m.Options != "" {
			item["options"] = m.Options
		}
		out = append(out, item)
	}
	return out
}

func bridgeModesProps(modes []bridge.Mode) []any {
	if len(modes) == 0 {
		return nil
	}
	out := make([]any, 0, len(modes))
	for _, m := range modes {
		if m.ID == "" {
			continue
		}
		label := m.Label
		if label == "" {
			label = m.ID
		}
		item := map[string]any{"id": m.ID, "label": label}
		if m.Default {
			item["default"] = true
		}
		out = append(out, item)
	}
	return out
}

// SyncBridgeCatalog upserts a bridge's capabilities, models, modes, and
// selectable llm/agenttarget rows while preserving owner enabled toggles.
func (ds *dataset) SyncBridgeCatalog(ctx context.Context, bridgeID string, payload bridge.CatalogPayload) error {
	_, ag, err := ds.loadEnabledBridge(ctx, bridgeID)
	if err != nil {
		return err
	}
	bridgePath := vocabulary.RecordPath(vocabulary.KindLLMAgentBridge, bridgeID)
	agentPath := vocabulary.RecordPath(kindAgent, ag.Identity())
	rctx := ds.ownerPersonCtx(ctx)
	return ds.runRecordTx(rctx, substrate.ActorSystem, exemptBridge, func(t *txn) error {
		bref := eref{Kind: vocabulary.KindLLMAgentBridge, ID: bridgeID}
		brow, err := t.loadRow(bref, true)
		if err != nil || brow == nil || brow.DeletedAt != nil || brow.Props["enabled"] != true {
			return fmt.Errorf("%w: bridge %s is unavailable", substrate.ErrUnavailable, bridgeID)
		}
		bpatch := map[string]any{}
		setIfChanged := func(key string, val any) {
			if val == nil {
				if brow.Props[key] != nil {
					bpatch[key] = nil
				}
				return
			}
			if !jsonEqual(brow.Props[key], val) {
				bpatch[key] = val
			}
		}
		if payload.ProtocolVersion > 0 {
			setIfChanged("protocolVersion", int64(payload.ProtocolVersion))
		}
		if payload.BridgeVersion != "" {
			setIfChanged("bridgeVersion", payload.BridgeVersion)
		}
		if len(payload.Capabilities) > 0 {
			caps := make([]any, 0, len(payload.Capabilities))
			for _, c := range payload.Capabilities {
				caps = append(caps, c)
			}
			setIfChanged("capabilities", caps)
		} else {
			setIfChanged("capabilities", nil)
		}
		setIfChanged("models", bridgeModelsProps(payload.Models))
		setIfChanged("modes", bridgeModesProps(payload.Modes))
		if len(bpatch) > 0 {
			if _, err := t.patch(bref, substrate.PatchInput{Properties: bpatch}); err != nil {
				return err
			}
		}

		seen := map[string]bool{}
		for _, tgt := range payload.Targets {
			if strings.TrimSpace(tgt.ExternalID) == "" || strings.TrimSpace(tgt.Label) == "" {
				continue
			}
			id := bridgeTargetID(bridgeID, tgt.ExternalID)
			seen[id] = true
			tref := eref{Kind: vocabulary.KindLLMAgentTarget, ID: id}
			existing, err := t.loadRow(tref, true)
			if err != nil {
				return err
			}
			props := map[string]any{
				"bridge":     referenceValueOf(bridgePath),
				"agent":      referenceValueOf(agentPath),
				"label":      tgt.Label,
				"externalId": tgt.ExternalID,
				"available":  true,
			}
			if tgt.EnvironmentLabel != "" {
				props["environmentLabel"] = tgt.EnvironmentLabel
			}
			if tgt.Repository != "" {
				props["repository"] = tgt.Repository
			}
			if tgt.WorkspaceRoot != "" {
				props["workspaceRoot"] = tgt.WorkspaceRoot
			}
			if tgt.DefaultBranch != "" {
				props["defaultBranch"] = tgt.DefaultBranch
			}
			if tgt.DefaultMode != "" {
				props["defaultMode"] = tgt.DefaultMode
			}
			if tgt.DefaultModel != "" {
				props["defaultModel"] = tgt.DefaultModel
			}
			if modes := bridgeModesProps(tgt.Modes); modes != nil {
				props["modes"] = modes
			}
			if tgt.Pinned {
				props["pinned"] = true
			}
			if existing == nil || existing.DeletedAt != nil {
				props["enabled"] = true
				if _, err := t.put(substrate.PutInput{Kind: vocabulary.KindLLMAgentTarget, ID: id, Properties: props}); err != nil {
					return err
				}
				continue
			}
			// Preserve owner enabled toggle on existing targets.
			props["enabled"] = existing.Props["enabled"] == true
			diff := map[string]any{}
			for k, v := range props {
				if !jsonEqual(existing.Props[k], v) {
					diff[k] = v
				}
			}
			if len(diff) > 0 {
				if _, err := t.patch(tref, substrate.PatchInput{Properties: diff}); err != nil {
					return err
				}
			}
		}

		// Mark targets owned by this bridge that disappeared as unavailable.
		existingTargets, err := t.ds.liveRowsOn(t.ctx, t.tx, vocabulary.KindLLMAgentTarget)
		if err != nil {
			return err
		}
		for _, row := range existingTargets {
			if propRefID(row.Props["bridge"]) != bridgeID || seen[row.ID] || row.Props["available"] != true {
				continue
			}
			if _, err := t.patch(eref{Kind: vocabulary.KindLLMAgentTarget, ID: row.ID}, substrate.PatchInput{
				Properties: map[string]any{"available": false},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (t *txn) findExternalThread(bridgeID, extSessionID string) (*erow, error) {
	if row, err := t.loadRow(eref{Kind: typeThread, ID: externalThreadID(bridgeID, extSessionID)}, true); err != nil {
		return nil, err
	} else if row != nil && row.DeletedAt == nil && propRefID(row.Props[propThreadBridge]) == bridgeID {
		return row, nil
	}
	bridgePath := vocabulary.RecordPath(vocabulary.KindLLMAgentBridge, bridgeID)
	probe, err := json.Marshal(map[string]any{
		propThreadBridge:   referenceValueOf(bridgePath),
		propThreadExternal: map[string]any{"sessionId": extSessionID},
	})
	if err != nil {
		return nil, err
	}
	var id string
	err = t.row(`
		SELECT id FROM records
		WHERE kind = $1 AND deleted_at IS NULL
		  AND props @> $2::jsonb
		ORDER BY created_at ASC LIMIT 1`,
		typeThread, string(probe)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return t.loadRow(eref{Kind: typeThread, ID: id}, true)
}

// SyncBridgeData is the single durable idempotent write path for mirrored
// external threads, messages, interactions, and backfill read marks.
func (ds *dataset) SyncBridgeData(ctx context.Context, bridgeID string, payload bridge.SyncPayload) (bridge.SyncResult, error) {
	if len(payload.Threads) > bridge.MaxSyncThreads ||
		len(payload.Messages) > bridge.MaxSyncMessages ||
		len(payload.Interactions) > bridge.MaxSyncInteractions {
		return bridge.SyncResult{}, fmt.Errorf("%w: sync batch exceeds protocol bounds", substrate.ErrValidation)
	}
	_, ag, err := ds.loadEnabledBridge(ctx, bridgeID)
	if err != nil {
		return bridge.SyncResult{}, err
	}
	bridgePath := vocabulary.RecordPath(vocabulary.KindLLMAgentBridge, bridgeID)
	agentPath := vocabulary.RecordPath(kindAgent, ag.Identity())
	var res bridge.SyncResult
	type termNotice struct {
		threadID string
		status   string
		reason   string
		cause    string
	}
	var finished []termNotice
	rctx := ds.ownerPersonCtx(ctx)
	ownerActor := ds.personActorFor(rctx, substrate.ActorPerson)

	err = ds.runRecordTx(rctx, substrate.ActorSystem, exemptBridge, func(t *txn) error {
		t.bridgeBackfill = payload.Backfill
		brow, err := t.loadRow(eref{Kind: vocabulary.KindLLMAgentBridge, ID: bridgeID}, true)
		if err != nil || brow == nil || brow.DeletedAt != nil || brow.Props["enabled"] != true {
			return fmt.Errorf("%w: bridge %s is unavailable", substrate.ErrUnavailable, bridgeID)
		}
		threadMap := map[string]*erow{}
		disabledTargets := map[string]bool{}
		touchedRunning := map[string]bool{}
		backfillRoots := map[string]bool{}
		targetEnabled := func(extTargetID string) (string, bool, error) {
			if extTargetID == "" {
				return "", true, nil
			}
			tid := bridgeTargetID(bridgeID, extTargetID)
			if dis, ok := disabledTargets[tid]; ok {
				return tid, !dis, nil
			}
			row, err := t.loadRow(eref{Kind: vocabulary.KindLLMAgentTarget, ID: tid}, false)
			if err != nil {
				return "", false, err
			}
			if row == nil || row.DeletedAt != nil {
				return "", true, nil
			}
			disabled := row.Props["enabled"] != true
			disabledTargets[tid] = disabled
			return tid, !disabled, nil
		}
		resolveThread := func(extSessionID string) (*erow, error) {
			if row, ok := threadMap[extSessionID]; ok {
				return row, nil
			}
			row, err := t.findExternalThread(bridgeID, extSessionID)
			if err != nil {
				return nil, err
			}
			if row != nil {
				threadMap[extSessionID] = row
			}
			return row, nil
		}

		// 1. Upsert threads (roots/forks first, then subagents so parent depths resolve).
		ordered := slices.Clone(payload.Threads)
		slices.SortStableFunc(ordered, func(a, b bridge.SyncThread) int {
			ar, br := a.Relationship == "subagent", b.Relationship == "subagent"
			if ar == br {
				return 0
			}
			if !ar {
				return -1
			}
			return 1
		})
		for _, st := range ordered {
			if strings.TrimSpace(st.ExternalSessionID) == "" {
				res.Skipped++
				continue
			}
			tgtID, ok, err := targetEnabled(st.TargetExternalID)
			if err != nil {
				return err
			}
			if !ok {
				res.Skipped++
				continue
			}
			existing, err := resolveThread(st.ExternalSessionID)
			if err != nil {
				return err
			}
			if existing == nil && st.SubstrateThreadID != "" && vocabulary.ValidID(st.SubstrateThreadID) {
				candidate, err := t.loadRow(eref{Kind: typeThread, ID: st.SubstrateThreadID}, true)
				if err != nil {
					return err
				}
				if candidate != nil && candidate.DeletedAt == nil && propRefID(candidate.Props[propThreadBridge]) == bridgeID {
					extMap, _ := candidate.Props[propThreadExternal].(map[string]any)
					existingSess, _ := extMap["sessionId"].(string)
					if existingSess == "" || existingSess == st.ExternalSessionID {
						existing = candidate
					}
				}
			}
			if existing != nil && st.TargetExternalID == "" {
				if existingTgt := propRefID(existing.Props[propThreadTarget]); existingTgt != "" {
					trow, err := t.loadRow(eref{Kind: vocabulary.KindLLMAgentTarget, ID: existingTgt}, false)
					if err == nil && trow != nil && trow.DeletedAt == nil && trow.Props["enabled"] != true {
						res.Skipped++
						continue
					}
				}
			}

			rel := st.Relationship
			if rel == "" {
				rel = "root"
			}
			mode := agentModeChat
			var parentPath string
			var depth int64
			if rel == "subagent" && st.ParentSessionID != "" {
				mode = agentModeSubagent
				if prow, err := resolveThread(st.ParentSessionID); err != nil {
					return err
				} else if prow != nil {
					pDepth := int64(0)
					if d, ok := anyFloat(prow.Props["agentDepth"]); ok {
						pDepth = int64(d)
					}
					if pDepth >= maxExternalDepth {
						// Clamp depth 4+ under the depth-2 ancestor while preserving external.parentSessionId.
						depth = maxExternalDepth
						if gp := referencePathOf(prow.Props[threadRelPare]); gp != "" {
							parentPath = gp
						} else {
							parentPath = vocabulary.RecordPath(typeThread, prow.ID)
						}
					} else {
						depth = pDepth + 1
						parentPath = vocabulary.RecordPath(typeThread, prow.ID)
					}
				} else {
					depth = 1
				}
			}

			extObj := map[string]any{
				"sessionId":    st.ExternalSessionID,
				"relationship": rel,
			}
			if existing != nil {
				if oldExt, ok := existing.Props[propThreadExternal].(map[string]any); ok {
					for k, v := range oldExt {
						if _, set := extObj[k]; !set && k != "waiting" {
							extObj[k] = v
						}
					}
				}
			}
			if st.ParentSessionID != "" {
				extObj["parentSessionId"] = st.ParentSessionID
			}
			if st.URL != "" {
				extObj["url"] = st.URL
			}
			if st.Branch != "" {
				extObj["branch"] = st.Branch
			}
			if st.Workspace != "" {
				extObj["workspace"] = st.Workspace
			}
			if st.Origin != "" {
				extObj["origin"] = st.Origin
			} else if extObj["origin"] == nil {
				extObj["origin"] = "external"
			}
			if st.Metadata != "" {
				extObj["metadata"] = st.Metadata
			}
			if st.SettledAt != nil {
				extObj["settledAt"] = st.SettledAt.UTC().Format(time.RFC3339Nano)
			}
			if st.Waiting != nil && st.Waiting.Kind != "" {
				w := map[string]any{"kind": st.Waiting.Kind}
				if st.Waiting.Label != "" {
					w["label"] = st.Waiting.Label
				}
				extObj["waiting"] = w
			} else {
				delete(extObj, "waiting")
			}

			status := st.Status
			switch status {
			case threadRunning, threadOK, threadError, threadStopped:
			default:
				status = threadOK
			}
			if status == threadRunning {
				touchedRunning[st.ExternalSessionID] = true
			}
			provider := st.Provider
			if provider == "" {
				provider = propString(brow, "harness")
			}
			if provider == "" {
				provider = "external"
			}
			model := st.Model
			if model == "" {
				model = "unknown"
			}

			props := map[string]any{
				"agent":            referenceValueOf(agentPath),
				"bridge":           referenceValueOf(bridgePath),
				"provider":         provider,
				"model":            model,
				"mode":             mode,
				"status":           status,
				"agentDepth":       depth,
				propThreadExternal: extObj,
			}
			if tgtID != "" {
				props["target"] = referenceValueOf(vocabulary.RecordPath(vocabulary.KindLLMAgentTarget, tgtID))
			}
			if parentPath != "" {
				props[threadRelPare] = referenceValueOf(parentPath)
			}
			if st.Subject != "" {
				props["subject"] = st.Subject
			}
			if st.LastReply != "" {
				props["lastReply"] = st.LastReply
			}
			if st.Cause != "" {
				props["cause"] = st.Cause
			}
			if st.Reason != "" {
				props["reason"] = st.Reason
			}
			if st.StartedAt != nil {
				props["startedAt"] = st.StartedAt.UTC().Format(time.RFC3339Nano)
			}
			if st.FinishedAt != nil {
				props["finishedAt"] = st.FinishedAt.UTC().Format(time.RFC3339Nano)
			}

			if existing == nil {
				id := externalThreadID(bridgeID, st.ExternalSessionID)
				if props["startedAt"] == nil {
					props["startedAt"] = t.now.Format(time.RFC3339Nano)
				}
				rec, err := t.put(substrate.PutInput{Kind: typeThread, ID: id, Properties: props})
				if err != nil {
					return err
				}
				existing, err = t.loadRow(eref{Kind: typeThread, ID: rec.ID}, true)
				if err != nil {
					return err
				}
				res.Accepted++
			} else {
				prevStatus := propString(existing, "status")
				wasLast := referenceTargetOf(existing, propThreadLastMessage)
				diff := map[string]any{}
				for k, v := range props {
					if !jsonEqual(existing.Props[k], v) {
						diff[k] = v
					}
				}
				if len(diff) > 0 {
					if _, err := t.patch(eref{Kind: typeThread, ID: existing.ID}, substrate.PatchInput{Properties: diff}); err != nil {
						return err
					}
					existing, err = t.loadRow(eref{Kind: typeThread, ID: existing.ID}, true)
					if err != nil {
						return err
					}
					res.Accepted++
					if prevStatus == threadRunning && status != threadRunning {
						finished = append(finished, termNotice{threadID: existing.ID, status: status, reason: st.Reason, cause: st.Cause})
						if !payload.Backfill && (status == threadOK || status == threadError) && mode == agentModeChat && extObj["origin"] == "substrate" {
							startedAt, _ := time.Parse(time.RFC3339Nano, propString(existing, "startedAt"))
							if err := t.signalSettle(existing.ID, status, wasLast, startedAt, nil); err != nil {
								return err
							}
						}
					}
				} else {
					res.Skipped++
				}
			}
			threadMap[st.ExternalSessionID] = existing
			res.Mappings = append(res.Mappings, bridge.ThreadMapping{ExternalSessionID: st.ExternalSessionID, ThreadID: existing.ID})
			if payload.Backfill && mode == agentModeChat {
				backfillRoots[st.ExternalSessionID] = true
			}
		}

		// 2. Upsert messages with Substrate-assigned monotonic turn ordinals.
		nextTurns := map[string]int64{}
		allocTurn := func(threadID string) (int64, error) {
			if next, ok := nextTurns[threadID]; ok {
				nextTurns[threadID] = next + 1
				return next, nil
			}
			next, err := t.storedNextTurn(threadID)
			if err != nil {
				return 0, err
			}
			nextTurns[threadID] = next + 1
			return next, nil
		}

		for _, sm := range payload.Messages {
			if strings.TrimSpace(sm.ExternalSessionID) == "" || strings.TrimSpace(sm.ExternalItemID) == "" {
				res.Skipped++
				continue
			}
			trow, err := resolveThread(sm.ExternalSessionID)
			if err != nil {
				return err
			}
			if trow == nil {
				res.Skipped++
				continue
			}
			msgID := externalMessageID(trow.ID, sm.ExternalItemID)
			if sm.SubstrateMsgID != "" && vocabulary.ValidID(sm.SubstrateMsgID) {
				if candidate, err := t.loadRow(eref{Kind: typeMessage, ID: sm.SubstrateMsgID}, true); err != nil {
					return err
				} else if candidate != nil && candidate.DeletedAt == nil && propRefID(candidate.Props[msgRelThread]) == trow.ID {
					msgID = candidate.ID
				}
			}
			existing, err := t.loadRow(eref{Kind: typeMessage, ID: msgID}, true)
			if err != nil {
				return err
			}
			props := map[string]any{
				msgRelThread: referenceValueOf(vocabulary.RecordPath(typeThread, trow.ID)),
				"role":       sm.Role,
			}
			if sm.Content != "" {
				props["content"] = sm.Content
			}
			if sm.Reasoning != "" {
				props["reasoning"] = sm.Reasoning
			}
			if len(sm.ToolCalls) > 0 {
				tcs := make([]any, 0, len(sm.ToolCalls))
				for _, tc := range sm.ToolCalls {
					obj := map[string]any{"id": tc.ID, "name": tc.Name}
					if tc.Callable != "" {
						obj["callable"] = tc.Callable
					}
					if tc.Arguments != "" {
						obj["arguments"] = tc.Arguments
					}
					if tc.Line != nil {
						obj["line"] = map[string]any{
							"icon":   tc.Line.Icon,
							"action": tc.Line.Action,
							"doing":  tc.Line.Doing,
							"done":   tc.Line.Done,
						}
					}
					tcs = append(tcs, obj)
				}
				props["toolCalls"] = tcs
			}
			if sm.ToolCallID != "" {
				props["toolCallId"] = sm.ToolCallID
			}
			if sm.Name != "" {
				props["name"] = sm.Name
			} else if sm.Author != "" && sm.Author != "user" && sm.Author != "human" {
				props["name"] = sm.Author
			}
			if sm.Callable != "" {
				props["callable"] = sm.Callable
			}
			if sm.OK != nil {
				props["ok"] = *sm.OK
			}
			if sm.CutBy != "" {
				props["cutBy"] = sm.CutBy
			}
			if sm.Job != nil && sm.Job.State != "" {
				job := map[string]any{"state": sm.Job.State}
				if sm.Job.StartedAt != nil {
					job["startedAt"] = sm.Job.StartedAt.UTC().Format(time.RFC3339Nano)
				}
				if sm.Job.FinishedAt != nil {
					job["finishedAt"] = sm.Job.FinishedAt.UTC().Format(time.RFC3339Nano)
				}
				props["job"] = job
			}
			if sm.ChildSessionID != "" {
				if child, err := resolveThread(sm.ChildSessionID); err != nil {
					return err
				} else if child != nil {
					props["subagentWrites"] = map[string]any{
						"thread":  referenceValueOf(vocabulary.RecordPath(typeThread, child.ID)),
						"records": int64(0),
						"kinds":   []any{},
					}
				}
			}
			if existing == nil {
				turn, err := allocTurn(trow.ID)
				if err != nil {
					return err
				}
				props["turn"] = turn
				if _, err := t.put(substrate.PutInput{Kind: typeMessage, ID: msgID, Properties: props}); err != nil {
					return err
				}
				if payload.Backfill && propString(trow, "mode") == agentModeChat {
					backfillRoots[sm.ExternalSessionID] = true
				}
				res.Accepted++
				continue
			}
			// Preserve existing turn ordinal on updates.
			diff := map[string]any{}
			for k, v := range props {
				if !jsonEqual(existing.Props[k], v) {
					diff[k] = v
				}
			}
			if len(diff) > 0 {
				if _, err := t.patch(eref{Kind: typeMessage, ID: msgID}, substrate.PatchInput{Properties: diff}); err != nil {
					return err
				}
				if payload.Backfill && propString(trow, "mode") == agentModeChat {
					backfillRoots[sm.ExternalSessionID] = true
				}
				res.Accepted++
			} else {
				res.Skipped++
			}
		}

		// 3. Upsert harness-originated interactions with t.bridgeOrigin so no echo loop occurs.
		for _, si := range payload.Interactions {
			if strings.TrimSpace(si.ExternalSessionID) == "" || strings.TrimSpace(si.ExternalRequestID) == "" {
				res.Skipped++
				continue
			}
			trow, err := resolveThread(si.ExternalSessionID)
			if err != nil {
				return err
			}
			if trow == nil {
				res.Skipped++
				continue
			}
			iid := externalInteractionID(trow.ID, si.ExternalRequestID)
			iref := eref{Kind: vocabulary.KindLLMInteraction, ID: iid}
			existing, err := t.loadRow(iref, true)
			if err != nil {
				return err
			}
			if existing == nil {
				qs := make([]any, 0, len(si.Questions))
				for _, q := range si.Questions {
					item := map[string]any{"id": q.ID, "prompt": q.Prompt}
					if q.Multi {
						item["multi"] = true
					}
					if len(q.Options) > 0 {
						opts := make([]any, 0, len(q.Options))
						for _, o := range q.Options {
							op := map[string]any{"value": o.Value}
							if o.Label != "" {
								op["label"] = o.Label
							}
							if o.Description != "" {
								op["description"] = o.Description
							}
							opts = append(opts, op)
						}
						item["options"] = opts
					}
					qs = append(qs, item)
				}
				props := map[string]any{
					msgRelThread:        referenceValueOf(vocabulary.RecordPath(typeThread, trow.ID)),
					"questions":         qs,
					"externalRequestId": si.ExternalRequestID,
					"state":             interactionPending,
				}
				wasThread, wasOrigin := t.interactionThread, t.bridgeOrigin
				t.interactionThread, t.bridgeOrigin = true, true
				_, putErr := t.put(substrate.PutInput{Kind: vocabulary.KindLLMInteraction, ID: iid, Properties: props})
				t.interactionThread, t.bridgeOrigin = wasThread, wasOrigin
				if putErr != nil {
					return putErr
				}
				existing, err = t.loadRow(iref, true)
				if err != nil {
					return err
				}
				res.Accepted++
			}
			if existing != nil && existing.States[propInteractionState] == interactionPending && (si.State == interactionAnswered || si.State == interactionDismissed) {
				patchProps := map[string]any{propInteractionState: si.State}
				if si.State == interactionAnswered && len(si.Answers) > 0 {
					ans := make([]any, 0, len(si.Answers))
					for _, a := range si.Answers {
						sel := make([]any, 0, len(a.Selected))
						for _, s := range a.Selected {
							sel = append(sel, s)
						}
						ans = append(ans, map[string]any{"question": a.Question, "selected": sel})
					}
					patchProps["answers"] = ans
				}
				wasOrigin := t.bridgeOrigin
				t.bridgeOrigin = true
				_, pErr := t.patch(iref, substrate.PatchInput{Properties: patchProps, IfVersion: &existing.Version})
				t.bridgeOrigin = wasOrigin
				if pErr != nil {
					return pErr
				}
				res.Accepted++
			} else if existing != nil && si.State == interactionPending {
				res.Skipped++
			}
		}

		// 4. Optional reconnect reconciliation for previously running threads no longer active.
		if payload.ActiveSessionIDs != nil {
			active := map[string]bool{}
			for _, id := range *payload.ActiveSessionIDs {
				active[id] = true
			}
			probe, err := json.Marshal(map[string]any{
				"status":         threadRunning,
				propThreadBridge: referenceValueOf(bridgePath),
			})
			if err != nil {
				return err
			}
			rows, err := t.query(`
				SELECT id FROM records
				WHERE kind = $1 AND deleted_at IS NULL
				  AND props @> $2::jsonb`,
				typeThread, string(probe))
			if err != nil {
				return err
			}
			var staleIDs []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					_ = rows.Close()
					return err
				}
				staleIDs = append(staleIDs, id)
			}
			_ = rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, id := range staleIDs {
				row, err := t.loadRow(eref{Kind: typeThread, ID: id}, true)
				if err != nil || row == nil {
					continue
				}
				extMap, _ := row.Props[propThreadExternal].(map[string]any)
				extID, _ := extMap["sessionId"].(string)
				if extID == "" || active[extID] || touchedRunning[extID] {
					continue
				}
				reason := "session no longer active on bridge"
				if _, err := t.patch(eref{Kind: typeThread, ID: id}, substrate.PatchInput{
					Properties: map[string]any{
						"status":     threadStopped,
						"cause":      substrate.CauseInterrupted,
						"reason":     reason,
						"finishedAt": t.now.Format(time.RFC3339Nano),
					},
				}); err != nil {
					return err
				}
				res.Settled++
				finished = append(finished, termNotice{threadID: id, status: threadStopped, reason: reason, cause: substrate.CauseInterrupted})
			}
		}

		// 5. Backfill seeds initial read marks (and archived when settledAt is set) so no unread burst fires.
		if payload.Backfill && len(backfillRoots) > 0 {
			ownerID := actorID(ownerActor)
			if err := t.asActor(ownerActor, func() error {
				for extID := range backfillRoots {
					trow := threadMap[extID]
					if trow == nil {
						continue
					}
					markID := trow.ID + "." + ownerID
					mref := eref{Kind: typeThreadMark, ID: markID}
					if existing, err := t.loadRow(mref, false); err != nil {
						return err
					} else if existing != nil && existing.DeletedAt == nil {
						lastMsgID, err := t.newestMessage(trow.ID)
						if err != nil {
							return err
						}
						if lastMsgID != "" && referenceTargetOf(existing, propMarkReadThrough).ID != lastMsgID {
							if _, err := t.patch(mref, substrate.PatchInput{
								Properties: map[string]any{
									propMarkReadThrough: referenceValueOf(vocabulary.RecordPath(typeMessage, lastMsgID)),
								},
							}); err != nil {
								return err
							}
						}
						continue
					}
					lastMsgID, err := t.newestMessage(trow.ID)
					if err != nil {
						return err
					}
					mprops := map[string]any{
						propMarkThread: referenceValueOf(vocabulary.RecordPath(typeThread, trow.ID)),
						propMarkReadBy: referenceValueOf(vocabulary.RecordPath(kindActor, ownerID)),
					}
					if lastMsgID != "" {
						mprops[propMarkReadThrough] = referenceValueOf(vocabulary.RecordPath(typeMessage, lastMsgID))
					}
					if extMap, ok := trow.Props[propThreadExternal].(map[string]any); ok && extMap["settledAt"] != nil {
						mprops[propMarkArchived] = true
					}
					if _, err := t.put(substrate.PutInput{Kind: typeThreadMark, ID: markID, Properties: mprops}); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return bridge.SyncResult{}, err
	}

	for _, f := range finished {
		if v, loaded := ds.runningThreads.LoadAndDelete(f.threadID); loaded {
			if et, ok := v.(*externalTurn); ok {
				et.h.finish(&substrate.AgentResult{
					Thread: f.threadID,
					Status: f.status,
					Reason: f.reason,
					Cause:  f.cause,
				}, nil)
			}
		}
	}
	return res, nil
}

// PushBridgeEvents routes ephemeral live events to an active external turnHub
// without writing to the changelog or records table.
func (ds *dataset) PushBridgeEvents(ctx context.Context, bridgeID string, payload bridge.EventsPayload) error {
	if len(payload.Events) > bridge.MaxEventsBatch {
		return fmt.Errorf("%w: events batch exceeds %d", substrate.ErrValidation, bridge.MaxEventsBatch)
	}
	if _, _, err := ds.loadEnabledBridge(ctx, bridgeID); err != nil {
		return err
	}
	if strings.TrimSpace(payload.ExternalSessionID) == "" {
		return fmt.Errorf("%w: externalSessionId is required", substrate.ErrValidation)
	}
	bridgePath := vocabulary.RecordPath(vocabulary.KindLLMAgentBridge, bridgeID)
	probe, err := json.Marshal(map[string]any{
		propThreadBridge:   referenceValueOf(bridgePath),
		propThreadExternal: map[string]any{"sessionId": payload.ExternalSessionID},
	})
	if err != nil {
		return err
	}
	var threadID, status string
	err = ds.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(props->>'status', '') FROM records
		WHERE kind = $1 AND deleted_at IS NULL
		  AND props @> $2::jsonb
		ORDER BY created_at ASC LIMIT 1`,
		typeThread, string(probe)).Scan(&threadID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: unknown external session %s", substrate.ErrNotFound, payload.ExternalSessionID)
	}
	if err != nil {
		return err
	}
	if status != threadRunning {
		return nil
	}
	et := ds.getOrCreateExternalTurn(threadID, bridgeID)
	for _, ev := range payload.Events {
		if !et.acceptSeq(payload.RunID, ev.Seq) {
			continue
		}
		switch ev.Kind {
		case bridge.EventDone:
			ds.runningThreads.CompareAndDelete(threadID, et)
			et.h.finish(&substrate.AgentResult{
				Thread: threadID,
				Status: ev.Status,
				Reason: ev.Reason,
				Cause:  ev.Cause,
			}, nil)
			return nil
		case bridge.EventError:
			ds.runningThreads.CompareAndDelete(threadID, et)
			msg := ev.Error
			if msg == "" {
				msg = "external run failed"
			}
			et.h.finish(nil, &substrate.AgentFailure{
				Cause: ev.Cause,
				Err:   errors.New(msg),
			})
			return nil
		case bridge.EventDelta, bridge.EventReasoning, bridge.EventToolStart, bridge.EventToolEnd:
			kind := ev.Kind
			switch ev.Kind {
			case bridge.EventDelta:
				kind = substrate.AgentEventDelta
			case bridge.EventReasoning:
				kind = substrate.AgentEventReasoning
			case bridge.EventToolStart:
				kind = substrate.AgentEventToolStarted
			case bridge.EventToolEnd:
				kind = substrate.AgentEventToolFinished
			}
			var at *int
			if ev.At != 0 || kind == substrate.AgentEventDelta || kind == substrate.AgentEventReasoning {
				v := ev.At
				at = &v
			}
			aev := substrate.AgentEvent{
				Kind:     kind,
				Thread:   threadID,
				Turn:     ev.Turn,
				At:       at,
				Text:     ev.Text,
				ID:       ev.ID,
				Tool:     ev.Tool,
				Callable: ev.Callable,
				Args:     ev.Args,
				OK:       ev.OK,
				Output:   ev.Output,
				Error:    ev.Error,
				Code:     ev.Code,
				Cause:    ev.Cause,
			}
			if ev.Line != nil {
				aev.Line = &substrate.ToolLine{
					Icon:   ev.Line.Icon,
					Action: ev.Line.Action,
					Doing:  ev.Line.Doing,
					Done:   ev.Line.Done,
				}
			}
			et.h.publish(aev)
		default:
			// Ignore bridge.EventStatus and unknown ephemeral kinds.
		}
	}
	return nil
}

func (ds *dataset) getOrCreateExternalTurn(threadID, bridgeID string) *externalTurn {
	if v, ok := ds.runningThreads.Load(threadID); ok {
		if et, ok := v.(*externalTurn); ok {
			return et
		}
	}
	fresh := newExternalTurn(threadID, bridgeID)
	fresh.h.publish(substrate.AgentEvent{Kind: substrate.AgentEventThread, Thread: threadID})
	actual, _ := ds.runningThreads.LoadOrStore(threadID, fresh)
	if et, ok := actual.(*externalTurn); ok {
		return et
	}
	return fresh
}

func (ds *dataset) chatExternalAgent(ctx context.Context, actor substrate.Actor, ag *vocabulary.Agent, in substrate.ChatInput, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
	if !ds.personalControl(ctx, ds.db, actor) {
		return nil, fmt.Errorf("%w: only the owner may start or message an external agent", substrate.ErrForbidden)
	}
	if in.Environment != "" || in.Model != "" || in.ReasoningEffort != "" || in.Effort != "" ||
		in.Autonomy != "" || len(in.Accounts) > 0 || in.HandoffFrom != "" || len(in.Images) > 0 {
		return nil, fmt.Errorf("%w: native chat options are not supported on external agents; use external", substrate.ErrValidation)
	}
	if strings.TrimSpace(in.Message) == "" {
		return nil, fmt.Errorf("%w: a chat turn needs a message", substrate.ErrValidation)
	}
	if in.MessageID != "" {
		if !vocabulary.ValidID(in.MessageID) {
			return nil, fmt.Errorf("%w: messageId %q is not a record id", substrate.ErrValidation, in.MessageID)
		}
		thread, err := ds.sentMessage(ctx, actor, ag, in)
		if err != nil {
			return nil, err
		}
		if thread != "" {
			return ds.answerRepeatedSend(ctx, thread, emit)
		}
	}
	msgID := in.MessageID
	if msgID == "" {
		var err error
		if msgID, err = newID(); err != nil {
			return nil, err
		}
	}
	if in.RepliesTo != "" && (in.Thread == "" || in.MessageID == "" || !vocabulary.ValidID(in.RepliesTo)) {
		return nil, fmt.Errorf("%w: repliesTo needs thread, messageId and a valid interaction id", substrate.ErrValidation)
	}

	var bridgeID, targetID, targetExtID, extSessionID, chosenModel, chosenMode string
	var chosenOpts map[string]any
	if in.Thread == "" {
		var err error
		targetID, targetExtID, bridgeID, chosenModel, chosenMode, err = ds.resolveExternalStartTarget(ctx, ag, in.External)
		if err != nil {
			return nil, err
		}
		if in.External != nil {
			chosenOpts = maps.Clone(in.External.Options)
		}
	} else {
		trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: in.Thread})
		if err != nil {
			return nil, err
		}
		if trow == nil || trow.DeletedAt != nil || trow.Kind != typeThread {
			return nil, fmt.Errorf("%w: thread %s", substrate.ErrNotFound, in.Thread)
		}
		if propRefID(trow.Props["agent"]) != ag.Identity() {
			return nil, fmt.Errorf("%w: thread %s belongs to another agent", substrate.ErrValidation, in.Thread)
		}
		bridgeID = propRefID(trow.Props[propThreadBridge])
		if bridgeID == "" {
			return nil, fmt.Errorf("%w: thread %s has no external bridge", substrate.ErrValidation, in.Thread)
		}
		extMap, _ := trow.Props[propThreadExternal].(map[string]any)
		extSessionID, _ = extMap["sessionId"].(string)
		if extSessionID == "" {
			return nil, fmt.Errorf("%w: thread %s has no external session id yet", substrate.ErrConflict, in.Thread)
		}
	}

	brow, _, err := ds.loadEnabledBridge(ctx, bridgeID)
	if err != nil {
		return nil, err
	}
	if _, online := ds.bridges.get(bridgeID); !online {
		label := propString(brow, "label")
		if label == "" {
			label = bridgeID
		}
		return nil, fmt.Errorf("%w: %s is offline", substrate.ErrUnavailable, label)
	}

	var threadID string
	var repliesToExtID string
	rctx := substrate.WithOnBehalfOf(ctx, ds.personActorFor(ctx, actor))
	err = ds.runRecordTx(rctx, substrate.ActorSystem, exemptBridge, func(t *txn) error {
		if in.Thread == "" {
			var e error
			if threadID, e = newID(); e != nil {
				return e
			}
			provider := propString(brow, "harness")
			if provider == "" {
				provider = "external"
			}
			model := chosenModel
			if model == "" {
				model = "default"
			}
			props := map[string]any{
				"agent":      referenceValueOf(vocabulary.RecordPath(kindAgent, ag.Identity())),
				"bridge":     referenceValueOf(vocabulary.RecordPath(vocabulary.KindLLMAgentBridge, bridgeID)),
				"target":     referenceValueOf(vocabulary.RecordPath(vocabulary.KindLLMAgentTarget, targetID)),
				"provider":   provider,
				"model":      model,
				"mode":       agentModeChat,
				"status":     threadRunning,
				"agentDepth": int64(0),
				"startedAt":  t.now.Format(time.RFC3339Nano),
				propThreadExternal: map[string]any{
					"origin":       "substrate",
					"relationship": "root",
				},
			}
			if _, err := t.put(substrate.PutInput{Kind: typeThread, ID: threadID, Properties: props}); err != nil {
				return err
			}
			if _, err := t.put(substrate.PutInput{Kind: typeMessage, ID: msgID, Properties: map[string]any{
				msgRelThread: referenceValueOf(vocabulary.RecordPath(typeThread, threadID)),
				"role":       "user",
				"turn":       int64(0),
				"content":    in.Message,
			}}); err != nil {
				return err
			}
			return nil
		}
		threadID = in.Thread
		trow, err := t.loadRow(eref{Kind: typeThread, ID: threadID}, true)
		if err != nil {
			return err
		}
		if trow == nil || trow.DeletedAt != nil {
			return fmt.Errorf("%w: thread %s", substrate.ErrNotFound, threadID)
		}
		var replyVersion *int64
		if in.RepliesTo != "" {
			if replyVersion, err = t.pendingQuestion(threadID, in.RepliesTo); err != nil {
				return err
			}
			if qrow, err := t.loadRow(eref{Kind: vocabulary.KindLLMInteraction, ID: in.RepliesTo}, false); err == nil && qrow != nil {
				repliesToExtID = propString(qrow, "externalRequestId")
			}
		}
		turn, err := t.storedNextTurn(threadID)
		if err != nil {
			return err
		}
		if _, err := t.put(substrate.PutInput{Kind: typeMessage, ID: msgID, Properties: map[string]any{
			msgRelThread: referenceValueOf(vocabulary.RecordPath(typeThread, threadID)),
			"role":       "user",
			"turn":       turn,
			"content":    in.Message,
		}}); err != nil {
			return err
		}
		if replyVersion != nil {
			if err := t.replyToInteraction(in.RepliesTo, msgID, replyVersion, actor); err != nil {
				return err
			}
		}
		if propString(trow, "status") != threadRunning {
			if _, err := t.patch(eref{Kind: typeThread, ID: threadID}, substrate.PatchInput{
				Properties: map[string]any{"status": threadRunning},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	et := ds.getOrCreateExternalTurn(threadID, bridgeID)
	if in.Thread == "" {
		var startRes bridge.StartResult
		if err := ds.bridges.call(ctx, bridgeID, bridge.OpStart, bridge.StartCommand{
			SubstrateThreadID: threadID,
			ClientRequestID:   msgID,
			MessageID:         msgID,
			TargetExternalID:  targetExtID,
			Message:           in.Message,
			Model:             chosenModel,
			Mode:              chosenMode,
			Options:           chosenOpts,
		}, &startRes); err != nil {
			ds.settleExternalStartFailure(threadID, et, err)
			return nil, err
		}
		if startRes.ExternalSessionID != "" {
			_ = ds.runRecordTx(ds.ownerPersonCtx(context.Background()), substrate.ActorSystem, exemptBridge, func(t *txn) error {
				ref := eref{Kind: typeThread, ID: threadID}
				row, e := t.loadRow(ref, true)
				if e != nil || row == nil {
					return e
				}
				ext := map[string]any{}
				if old, ok := row.Props[propThreadExternal].(map[string]any); ok {
					maps.Copy(ext, old)
				}
				ext["sessionId"] = startRes.ExternalSessionID
				if startRes.URL != "" {
					ext["url"] = startRes.URL
				}
				if startRes.Branch != "" {
					ext["branch"] = startRes.Branch
				}
				if startRes.Workspace != "" {
					ext["workspace"] = startRes.Workspace
				}
				patch := map[string]any{propThreadExternal: ext}
				if startRes.Provider != "" {
					patch["provider"] = startRes.Provider
				}
				if startRes.Model != "" {
					patch["model"] = startRes.Model
				}
				_, e = t.patch(ref, substrate.PatchInput{Properties: patch})
				return e
			})
		}
	} else {
		var sendRes bridge.SendResult
		if err := ds.bridges.call(ctx, bridgeID, bridge.OpSend, bridge.SendCommand{
			SubstrateThreadID: threadID,
			ExternalSessionID: extSessionID,
			ClientRequestID:   msgID,
			MessageID:         msgID,
			Message:           in.Message,
			RepliesTo:         repliesToExtID,
		}, &sendRes); err != nil {
			return nil, err
		}
	}
	return et.h.attach(ctx, emit)
}

func (ds *dataset) settleExternalStartFailure(threadID string, et *externalTurn, cause error) {
	_ = ds.runRecordTx(ds.ownerPersonCtx(context.Background()), substrate.ActorSystem, exemptBridge, func(t *txn) error {
		_, err := t.patch(eref{Kind: typeThread, ID: threadID}, substrate.PatchInput{
			Properties: map[string]any{
				"status":     threadError,
				"reason":     cause.Error(),
				"finishedAt": t.now.Format(time.RFC3339Nano),
			},
		})
		return err
	})
	ds.runningThreads.CompareAndDelete(threadID, et)
	et.h.finish(nil, cause)
}

func (ds *dataset) resolveExternalStartTarget(ctx context.Context, ag *vocabulary.Agent, ext *substrate.ExternalChatInput) (targetID, targetExtID, bridgeID, model, mode string, err error) {
	targets, err := ds.liveRowsOf(ctx, vocabulary.KindLLMAgentTarget)
	if err != nil {
		return "", "", "", "", "", err
	}
	var matching []*erow
	wantTarget := ""
	if ext != nil {
		wantTarget = ext.Target
		model = ext.Model
		mode = ext.Mode
	}
	for _, row := range targets {
		if propRefID(row.Props["agent"]) != ag.Identity() || row.Props["enabled"] != true || row.Props["available"] != true {
			continue
		}
		if wantTarget == "" || row.ID == wantTarget {
			matching = append(matching, row)
		}
	}
	if len(matching) == 0 {
		if wantTarget != "" {
			return "", "", "", "", "", fmt.Errorf("%w: target %q is unavailable or disabled", substrate.ErrValidation, wantTarget)
		}
		return "", "", "", "", "", fmt.Errorf("%w: no enabled target is registered for %s", substrate.ErrValidation, ag.Identity())
	}
	if len(matching) > 1 {
		return "", "", "", "", "", fmt.Errorf("%w: select a target for %s", substrate.ErrValidation, ag.Identity())
	}
	tgt := matching[0]
	if model == "" {
		model = propString(tgt, "defaultModel")
	}
	if mode == "" {
		mode = propString(tgt, "defaultMode")
	}
	return tgt.ID, propString(tgt, "externalId"), propRefID(tgt.Props["bridge"]), model, mode, nil
}

func (ds *dataset) stopExternalTurn(ctx context.Context, actor substrate.Actor, row *erow) (*substrate.AgentResult, error) {
	if !ds.personalControl(ctx, ds.db, actor) {
		return nil, fmt.Errorf("%w: only the owner may stop an external agent turn", substrate.ErrForbidden)
	}
	bridgeID := propRefID(row.Props[propThreadBridge])
	extMap, _ := row.Props[propThreadExternal].(map[string]any)
	extSessionID, _ := extMap["sessionId"].(string)
	if extSessionID == "" {
		return nil, fmt.Errorf("%w: thread %s has no external session id", substrate.ErrConflict, row.ID)
	}
	var out bridge.StopResult
	if err := ds.bridges.call(ctx, bridgeID, bridge.OpStop, bridge.StopCommand{
		ExternalSessionID: extSessionID,
	}, &out); err != nil {
		return nil, err
	}
	return &substrate.AgentResult{Thread: row.ID, Status: threadStopped}, nil
}

func (t *txn) stampExternalDelivery(ty *vocabulary.Kind, row, before *erow, accepted []string) []string {
	if ty.Identity != vocabulary.KindLLMInteraction || before == nil || t.bridgeOrigin {
		return accepted
	}
	if before.States[propInteractionState] != interactionPending {
		return accepted
	}
	cur := row.States[propInteractionState]
	if cur != interactionAnswered && cur != interactionDismissed {
		return accepted
	}
	if propString(row, "externalRequestId") == "" {
		return accepted
	}
	if _, declared := ty.Prop("deliveryState"); !declared {
		return accepted
	}
	row.Props["deliveryState"] = interactionDeliveryPending
	if !slices.Contains(accepted, "deliveryState") {
		accepted = append(accepted, "deliveryState")
	}
	return accepted
}

func (ds *dataset) dispatchExternalInteractionResponse(interactionID string) {
	ctx := ds.ownerPersonCtx(context.Background())
	irow, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMInteraction, ID: interactionID})
	if err != nil || irow == nil || irow.DeletedAt != nil {
		return
	}
	state := irow.States[propInteractionState]
	if state != interactionAnswered && state != interactionDismissed {
		return
	}
	extReqID := propString(irow, "externalRequestId")
	if extReqID == "" {
		return
	}
	threadID := propRefID(irow.Props[msgRelThread])
	trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil || trow == nil || !isExternalThread(trow) {
		return
	}
	bridgeID := propRefID(trow.Props[propThreadBridge])
	extMap, _ := trow.Props[propThreadExternal].(map[string]any)
	extSessionID, _ := extMap["sessionId"].(string)
	if extSessionID == "" {
		return
	}
	var answers []bridge.InteractionAnswer
	if state == interactionAnswered {
		for _, a := range objectRows(irow.Props["answers"]) {
			qid, _ := a["question"].(string)
			answers = append(answers, bridge.InteractionAnswer{
				Question: qid,
				Selected: anyStrings(a["selected"]),
			})
		}
	}
	var out bridge.RespondResult
	callErr := ds.bridges.call(ctx, bridgeID, bridge.OpRespond, bridge.RespondCommand{
		ExternalSessionID: extSessionID,
		ExternalRequestID: extReqID,
		State:             state,
		Answers:           answers,
	}, &out)
	_ = ds.runRecordTx(ctx, substrate.ActorSystem, exemptBridge, func(t *txn) error {
		props := map[string]any{"deliveryState": interactionDeliveryDelivered, "deliveryError": nil}
		if callErr != nil {
			props["deliveryState"] = interactionDeliveryPending
			props["deliveryError"] = callErr.Error()
		}
		_, e := t.patch(eref{Kind: vocabulary.KindLLMInteraction, ID: interactionID}, substrate.PatchInput{Properties: props})
		return e
	})
}

func (ds *dataset) flushPendingInteractions(baseCtx context.Context, bridgeID string) {
	ctx := ds.ownerPersonCtx(baseCtx)
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMInteraction)
	if err != nil {
		return
	}
	for _, row := range rows {
		if propString(row, "deliveryState") != interactionDeliveryPending || propString(row, "externalRequestId") == "" {
			continue
		}
		trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: propRefID(row.Props[msgRelThread])})
		if err != nil || trow == nil || propRefID(trow.Props[propThreadBridge]) != bridgeID {
			continue
		}
		ds.dispatchExternalInteractionResponse(row.ID)
	}
}
