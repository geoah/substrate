package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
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
	// Each is a yes by itself.
	approvePhrases = []string{
		"yes",
		"yeah",
		"yep",
		"yup",
		"approve",
		"approve it",
		"approved",
		"confirm",
		"confirm it",
		"confirmed",
		"go ahead",
		"go ahead and do it",
		"go ahead and send it",
		"do it",
		"send it",
	}
	// politePhrases change nothing about an answer, and are none by themselves.
	politePhrases = []string{
		"please",
		"thanks",
		"thank you",
		"ok",
		"okay",
		"sure",
		"sounds good",
		"moss",
	}
	// choicePhrases stand around an option that somebody names.
	choicePhrases = []string{
		"the",
		"one",
		"option",
		"id like",
		"i would like",
		"ill take",
		"i will take",
		"lets go with",
		"go with",
		"take",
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
		case r == '\'' || r == '’':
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
	switch {
	case hasApprove && hasDeny:
		return DecisionUnclear
	case hasDeny:
		// A no holds nothing up that cannot be asked for again.
		return DecisionDeny
	case saysOnly(norm, approvePhrases, politePhrases):
		return DecisionApprove
	default:
		return DecisionUnclear
	}
}

// saysNo says that the whole sentence is a no. "No idea, what is that?" is
// none, and answers no question.
func saysNo(utterance string) bool {
	return saysOnly(normalizeSpokenUtterance(utterance), denyPhrases, politePhrases)
}

// saysOnly says that a sentence is made of these phrases, once or more, and of
// nothing else than the words that may stand around them. "Approve what?" and
// "never do it" hold a yes, and are none.
func saysOnly(norm string, phrases []string, around ...[]string) bool {
	tokens := strings.Fields(norm)
	// said[i] is true where the first i words are used up, and answered[i] where
	// one of the phrases is among them.
	said, answered := make([]bool, len(tokens)+1), make([]bool, len(tokens)+1)
	said[0] = true
	next := func(i int, list []string, answers bool) {
		for _, phrase := range list {
			words := strings.Fields(phrase)
			end := i + len(words)
			if len(words) == 0 || end > len(tokens) || !slices.Equal(tokens[i:end], words) {
				continue
			}
			said[end] = true
			answered[end] = answered[end] || answered[i] || answers
		}
	}
	for i := range tokens {
		if !said[i] {
			continue
		}
		next(i, phrases, true)
		for _, list := range around {
			next(i, list, false)
		}
	}
	return answered[len(tokens)]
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
	kind    string
	id      string
	version int64
	tool    string
	summary string
	// card says that only the card shows the whole request, so that a spoken yes
	// must not approve it.
	card bool
	// A reply must begin after the request reached the model. An interruption
	// sends the full request again, even if the provider had already finished.
	told, reading, repeat bool
	// heardAt is set at the end of an uninterrupted reply with audio.
	heardAt time.Time
	// announced is a snapshot taken when the person starts speaking.
	announced bool
}

// voiceApprovalGate tracks pending llm/approval and llm/interaction records
// raised in the active voice session's thread so only previously announced
// requests can be resolved by explicit spoken confirmation.
type voiceApprovalGate struct {
	mu      sync.Mutex
	now     func() time.Time
	repeat  chan struct{}
	order   []string
	pending map[string]*pendingVoiceItem
}

func newVoiceApprovalGate(now func() time.Time) *voiceApprovalGate {
	return &voiceApprovalGate{now: now, repeat: make(chan struct{}, 1), pending: map[string]*pendingVoiceItem{}}
}

func (g *voiceApprovalGate) upsert(item pendingVoiceItem) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if existing := g.pending[item.id]; existing != nil && existing.version >= item.version {
		return
	}
	// A new version needs a reading of its own.
	g.order = slices.DeleteFunc(g.order, func(id string) bool { return id == item.id })
	g.pending[item.id] = &item
	g.order = append(g.order, item.id)
}

func (g *voiceApprovalGate) tell(item pendingVoiceItem) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if it := g.pending[item.id]; it != nil && it.version == item.version {
		it.told, it.repeat = true, false
	}
}

// Freeze which requests this reply could be about on its first words or audio.
// A note still being sent at that moment must wait for the next reply.
func (g *voiceApprovalGate) replyBegan() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, it := range g.pending {
		it.reading = it.told && it.heardAt.IsZero()
	}
}

func (g *voiceApprovalGate) replyEnded(playsUntil time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, it := range g.pending {
		if it.reading {
			it.reading, it.heardAt = false, playsUntil
		}
	}
}

func (g *voiceApprovalGate) interrupted(at time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	repeat := false
	for _, it := range g.pending {
		if it.reading || it.heardAt.After(at) {
			it.reading, it.told, it.repeat = false, false, true
			it.heardAt = time.Time{}
			repeat = true
		}
	}
	return repeat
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
	// A yes during the newest request cannot answer an older one either.
	if len(g.order) != 0 {
		it := *g.pending[g.order[len(g.order)-1]]
		if !it.heardAt.IsZero() && !it.heardAt.After(g.now()) {
			it.announced = true
			return it, true
		}
	}
	return pendingVoiceItem{}, false
}

func (g *voiceApprovalGate) list() []pendingVoiceItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]pendingVoiceItem, 0, len(g.order))
	now := g.now()
	for _, id := range g.order {
		if it, ok := g.pending[id]; ok {
			item := *it
			item.announced = !it.heardAt.IsZero() && !it.heardAt.After(now)
			out = append(out, item)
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
		if approve && target.card {
			return target, "", false, fmt.Errorf("%w: %s", substrate.ErrForbidden, target.summary)
		}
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

const (
	voiceScriptReview = "Review the full action on its card in chat. You can approve it there or decline it by voice."
	voiceLongReview   = "This request is too long to read out. " + voiceScriptReview
	// voiceReadable is how many bytes of arguments are read out. An owner who
	// hears a part of a request must not approve the whole.
	voiceReadable = 400
)

// A script is never read out. Check the immutable remote operation, since the
// agent's alias may be different on each server.
func voiceScriptApproval(props map[string]any) bool {
	target, _ := props["mcp"].(map[string]any)
	name, _ := target["tool"].(string)
	return name == "run_script" || strings.HasPrefix(name, "workspace_") ||
		target["sandbox"] == true && strings.HasPrefix(name, "desktop_")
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
		if saysNo(utterance) {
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
		if saysNo(utterance) {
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
		if saysOnly(norm, []string{valNorm, labelNorm}, choicePhrases, politePhrases) {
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
	if !hasYes || !hasNo {
		return ""
	}
	var wanted []string
	switch {
	case ClassifySpokenDecision(utterance) == DecisionApprove:
		wanted = []string{"yes", "true", "approve"}
	case saysNo(utterance):
		wanted = []string{"no", "false", "deny"}
	}
	for _, opt := range opts {
		val, _ := opt["value"].(string)
		if slices.Contains(wanted, normalizeSpokenUtterance(val)) {
			return val
		}
	}
	return ""
}

// describeApproval says what a request asks for. card is true where that is not
// all of it, and the owner has to look at the card.
func describeApproval(props map[string]any) (summary string, card bool) {
	if voiceScriptApproval(props) {
		return voiceScriptReview, true
	}
	tool, _ := props["tool"].(string)
	args, err := json.Marshal(props["arguments"])
	if err != nil || tool == "" || len(args) > voiceReadable {
		return voiceLongReview, true
	}
	return fmt.Sprintf("Approve %s (%s)?", tool, args), false
}
