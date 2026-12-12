package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// SpokenDecision classifies an owner's spoken utterance toward a pending
// approval or yes/no confirmation without trusting the live voice model to
// authorize state transitions.
type SpokenDecision int

const (
	DecisionUnclear SpokenDecision = iota
	DecisionApprove
	DecisionDeny
)

// String returns a readable label for diagnostics and logs.
func (d SpokenDecision) String() string {
	switch d {
	case DecisionApprove:
		return "approve"
	case DecisionDeny:
		return "deny"
	default:
		return "unclear"
	}
}

var (
	hedgePhrases = []string{
		"not yet",
		"wait a second",
		"hold on",
		"one second",
		"let me think",
		"maybe",
		"not sure",
		"i am not sure",
		"im not sure",
		"dont approve",
		"do not approve",
		"dont confirm",
		"do not confirm",
		"do not go ahead",
		"dont go ahead",
		"dont do it",
		"do not do it",
		"never mind",
		"nevermind",
	}
	denyPhrases = []string{
		"no",
		"nope",
		"nah",
		"deny",
		"deny it",
		"decline",
		"decline it",
		"reject",
		"reject it",
		"cancel",
		"cancel it",
		"stop",
		"dont",
		"do not",
		"no thanks",
		"no thank you",
		"no deny",
		"no cancel",
	}
	approvePhrases = []string{
		"yes",
		"yeah",
		"yep",
		"yup",
		"yes please",
		"yes approve",
		"yes approve it",
		"approve",
		"approve it",
		"approved",
		"confirm",
		"confirm it",
		"confirmed",
		"go ahead",
		"yes go ahead",
		"do it",
		"yes do it",
		"sounds good approve",
		"sounds good go ahead",
		"please approve",
	}
)

func normalizeSpokenUtterance(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastSpace = false
		case r == '\'':
			// Collapse apostrophes inside contractions ("don't" -> "dont").
			continue
		default:
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// ClassifySpokenDecision deterministically classifies whether a spoken user
// utterance explicitly confirms, explicitly denies, or is unclear/hedged.
func ClassifySpokenDecision(utterance string) SpokenDecision {
	norm := normalizeSpokenUtterance(utterance)
	if norm == "" {
		return DecisionUnclear
	}
	for _, h := range hedgePhrases {
		if norm == h || strings.Contains(" "+norm+" ", " "+h+" ") {
			return DecisionUnclear
		}
	}
	tokens := strings.Fields(norm)
	hasApprove := matchesAnyPhrase(norm, tokens, approvePhrases)
	hasDeny := matchesAnyPhrase(norm, tokens, denyPhrases)
	if hasApprove && hasDeny {
		return DecisionUnclear
	}
	if hasDeny {
		return DecisionDeny
	}
	if hasApprove {
		return DecisionApprove
	}
	return DecisionUnclear
}

func matchesAnyPhrase(norm string, tokens, phrases []string) bool {
	if len(tokens) > 8 {
		// Long multi-clause sentences are ambiguous as a spoken approval trigger
		// unless exact phrase match; require concise explicit confirmation.
		for _, p := range phrases {
			if norm == p {
				return true
			}
		}
		return false
	}
	padded := " " + norm + " "
	for _, p := range phrases {
		if norm == p || strings.Contains(padded, " "+p+" ") {
			return true
		}
	}
	return false
}

type pendingVoiceItem struct {
	kind      string
	id        string
	version   int64
	tool      string
	summary   string
	announced bool
}

// voiceApprovalGate tracks pending llm/approval and llm/interaction records
// raised in the active voice session's thread so only previously announced
// requests can be resolved by explicit spoken confirmation.
type voiceApprovalGate struct {
	mu      sync.Mutex
	order   []string
	pending map[string]*pendingVoiceItem
}

func newVoiceApprovalGate() *voiceApprovalGate {
	return &voiceApprovalGate{pending: map[string]*pendingVoiceItem{}}
}

func (g *voiceApprovalGate) upsert(item pendingVoiceItem) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if existing, ok := g.pending[item.id]; ok {
		existing.version = item.version
		if item.tool != "" {
			existing.tool = item.tool
		}
		if item.summary != "" {
			existing.summary = item.summary
		}
		if item.announced {
			existing.announced = true
		}
		return
	}
	cp := item
	g.pending[item.id] = &cp
	g.order = append(g.order, item.id)
}

func (g *voiceApprovalGate) markAnnounced(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if it, ok := g.pending[id]; ok {
		it.announced = true
	}
}

func (g *voiceApprovalGate) remove(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pending, id)
	filtered := g.order[:0]
	for _, oid := range g.order {
		if oid != id {
			filtered = append(filtered, oid)
		}
	}
	g.order = filtered
}

func (g *voiceApprovalGate) newestAnnounced() (pendingVoiceItem, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := len(g.order) - 1; i >= 0; i-- {
		it, ok := g.pending[g.order[i]]
		if ok && it.announced {
			return *it, true
		}
	}
	return pendingVoiceItem{}, false
}

func (g *voiceApprovalGate) list() []pendingVoiceItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]pendingVoiceItem, 0, len(g.order))
	for _, id := range g.order {
		if it, ok := g.pending[id]; ok {
			out = append(out, *it)
		}
	}
	return out
}

// resolveFromUtterance inspects a finalized user speech utterance against the
// newest announced pending request. Returns the resolved item and action if one
// transitioned, or ok=false if the utterance did not match an explicit decision.
func (ds *dataset) resolveFromUtterance(ctx context.Context, personActor substrate.Actor, gate *voiceApprovalGate, announced pendingVoiceItem, utterance string) (item pendingVoiceItem, action string, resolved bool, err error) {
	// Do not retarget an answer if an asynchronous tool requested another
	// approval while the owner was speaking or the message was committing.
	target, ok := gate.newestAnnounced()
	if !ok || target != announced {
		return pendingVoiceItem{}, "", false, nil
	}
	switch target.kind {
	case vocabulary.KindLLMApproval:
		decision := ClassifySpokenDecision(utterance)
		if decision == DecisionUnclear {
			return target, "", false, nil
		}
		approve := decision == DecisionApprove
		if err := ds.decideApprovalFromVoice(ctx, personActor, target.id, approve); err != nil {
			return target, "", false, err
		}
		gate.remove(target.id)
		if approve {
			return target, approvalApproved, true, nil
		}
		return target, approvalDenied, true, nil
	case vocabulary.KindLLMInteraction:
		action, ok, err := ds.resolveInteractionFromVoice(ctx, personActor, target.id, utterance)
		if err != nil {
			return target, "", false, err
		}
		if !ok {
			return target, "", false, nil
		}
		gate.remove(target.id)
		return target, action, true, nil
	default:
		return target, "", false, nil
	}
}

const voiceScriptReview = "Review the full action on its card in chat. You can approve it there or decline it by voice."

// Voice reads only a short summary. Check the immutable remote operation,
// since the agent's alias may be different on each server.
func voiceScriptApproval(props map[string]any) bool {
	target, _ := props["mcp"].(map[string]any)
	name, _ := target["tool"].(string)
	return name == "run_script" || strings.HasPrefix(name, "workspace_") ||
		target["sandbox"] == true && (strings.HasPrefix(name, "desktop_") || strings.HasPrefix(name, "release_"))
}

func (ds *dataset) decideApprovalFromVoice(ctx context.Context, personActor substrate.Actor, id string, approve bool) error {
	if !substrate.IsPerson(personActor) && personActor != substrate.ActorPerson {
		return fmt.Errorf("%w: spoken approval requires a person actor", substrate.ErrForbidden)
	}
	rec, err := ds.Get(ctx, vocabulary.KindLLMApproval, id)
	if err != nil {
		return err
	}
	curState, _ := rec.Properties[propApprovalState].(string)
	if curState != approvalPending {
		return fmt.Errorf("%w: approval %s is %s, not pending", substrate.ErrConflict, id, curState)
	}
	nextState := approvalDenied
	if approve {
		if voiceScriptApproval(rec.Properties) {
			return fmt.Errorf("%w: %s", substrate.ErrForbidden, voiceScriptReview)
		}
		nextState = approvalApproved
	}
	ver := rec.Version
	_, err = ds.Patch(ctx, personActor, vocabulary.KindLLMApproval, id, substrate.PatchInput{
		IfVersion: &ver,
		Properties: map[string]any{
			propApprovalState: nextState,
			"approvedVia":     "voice",
		},
	})
	return err
}

func (ds *dataset) resolveInteractionFromVoice(ctx context.Context, personActor substrate.Actor, id, utterance string) (action string, resolved bool, err error) {
	if !substrate.IsPerson(personActor) && personActor != substrate.ActorPerson {
		return "", false, fmt.Errorf("%w: spoken interaction reply requires a person actor", substrate.ErrForbidden)
	}
	rec, err := ds.Get(ctx, vocabulary.KindLLMInteraction, id)
	if err != nil {
		return "", false, err
	}
	curState, _ := rec.Properties["state"].(string)
	if curState != "pending" {
		return "", false, nil
	}
	questions := objectRows(rec.Properties["questions"])
	if len(questions) != 1 {
		// Multi-question interactions cannot be safely bound from one short phrase
		// unless explicitly dismissed.
		if ClassifySpokenDecision(utterance) == DecisionDeny {
			ver := rec.Version
			if _, err := ds.Patch(ctx, personActor, vocabulary.KindLLMInteraction, id, substrate.PatchInput{
				IfVersion:  &ver,
				Properties: map[string]any{"state": "dismissed"},
			}); err != nil {
				return "", false, err
			}
			return "dismissed", true, nil
		}
		return "", false, nil
	}
	q := questions[0]
	qid, _ := q["id"].(string)
	opts := objectRows(q["options"])
	selected := matchInteractionOption(utterance, opts)
	if selected == "" {
		if ClassifySpokenDecision(utterance) == DecisionDeny {
			ver := rec.Version
			if _, err := ds.Patch(ctx, personActor, vocabulary.KindLLMInteraction, id, substrate.PatchInput{
				IfVersion:  &ver,
				Properties: map[string]any{"state": "dismissed"},
			}); err != nil {
				return "", false, err
			}
			return "dismissed", true, nil
		}
		return "", false, nil
	}
	ver := rec.Version
	_, err = ds.Patch(ctx, personActor, vocabulary.KindLLMInteraction, id, substrate.PatchInput{
		IfVersion: &ver,
		Properties: map[string]any{
			"state": "answered",
			"answers": []map[string]any{
				{"question": qid, "selected": []string{selected}},
			},
		},
	})
	if err != nil {
		return "", false, err
	}
	return "answered", true, nil
}

func matchInteractionOption(utterance string, opts []map[string]any) string {
	norm := normalizeSpokenUtterance(utterance)
	if norm == "" || len(opts) == 0 {
		return ""
	}
	var matched string
	for _, opt := range opts {
		val, _ := opt["value"].(string)
		label, _ := opt["label"].(string)
		valNorm := normalizeSpokenUtterance(val)
		labelNorm := normalizeSpokenUtterance(label)
		if (valNorm != "" && (norm == valNorm || strings.Contains(" "+norm+" ", " "+valNorm+" "))) ||
			(labelNorm != "" && (norm == labelNorm || strings.Contains(" "+norm+" ", " "+labelNorm+" "))) {
			if matched != "" && matched != val {
				// Ambiguous: multiple options matched.
				return ""
			}
			matched = val
		}
	}
	if matched != "" {
		return matched
	}
	// If the question is standard yes/no, map ClassifySpokenDecision cleanly.
	hasYes, hasNo := false, false
	for _, opt := range opts {
		val, _ := opt["value"].(string)
		switch normalizeSpokenUtterance(val) {
		case "yes", "true", "approve":
			hasYes = true
		case "no", "false", "deny":
			hasNo = true
		}
	}
	if hasYes && hasNo {
		switch ClassifySpokenDecision(utterance) {
		case DecisionApprove:
			for _, opt := range opts {
				val, _ := opt["value"].(string)
				switch normalizeSpokenUtterance(val) {
				case "yes", "true", "approve":
					return val
				}
			}
		case DecisionDeny:
			for _, opt := range opts {
				val, _ := opt["value"].(string)
				switch normalizeSpokenUtterance(val) {
				case "no", "false", "deny":
					return val
				}
			}
		}
	}
	return ""
}

func formatApprovalSummary(rec *substrate.Record) string {
	if rec == nil {
		return "Pending approval"
	}
	if voiceScriptApproval(rec.Properties) {
		return voiceScriptReview
	}
	tool, _ := rec.Properties["tool"].(string)
	argsRaw, _ := json.Marshal(rec.Properties["arguments"])
	if len(argsRaw) > 160 {
		argsRaw = append(argsRaw[:157], '.', '.', '.')
	}
	if tool == "" {
		return "Pending action approval"
	}
	return fmt.Sprintf("Approve %s (%s)?", tool, string(argsRaw))
}
