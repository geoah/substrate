package engine

// The judge: when a policy that gated a request (or matched a voluntary
// propose) names one, the ENGINE runs it and the ENGINE decides; the judge
// only ever recommends. It is an ordinary agent run TOOL-LESS over a typed
// projection of exactly what a human reviewer reads (the frozen envelope, the
// proposer's identity, the policy's criteria, and — only where the policy
// opted in — the proposing thread's recent turns under `context: thread` and
// the records the diff points at under `expandReferents`, both delimited as
// data). Its whole contract is the structured reply {verdict, confidence,
// rationale}, and the ENGINE STATES THAT CONTRACT: every judge run carries
// judgeReplyContract under the agent's own prompt, because the shape is the
// engine's to parse and no judge author should have to rediscover it from a
// runtime error.
//
// Routing fails closed at every gap: sub-threshold confidence, an escalate
// verdict, malformed output, transport failure, a request that moved under
// the judging (the decision CAS's on the version read before the judge ran)
// — all leave the request PROPOSED for the owner, the verdict riding it as a
// recommendation. Only `enforce` mode with confidence past the owner's own
// thresholds decides, and the decision runs under the POLICY's actor,
// bounded by this request's target kind — never by the judge's emit, which
// stays empty: a judge is advice, the policy is the grant.
//
// Every invocation, failures included, writes its verdict onto the request
// as the engine-owned `policy/verdict` annotation; the changelog versions
// annotation writes immutably, and the judge's own thread is the run record
// with its cost tallied, so the audit is complete with no extra kind.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// annPolicyVerdict is the engine-owned audit annotation on a judged request.
const annPolicyVerdict = "policy/verdict"

// The verdict vocabulary a judge replies with.
const (
	judgeVerdictAccept   = "accept"
	judgeVerdictReject   = "reject"
	judgeVerdictEscalate = "escalate"
)

// The audit outcomes.
const (
	judgedAccepted  = "accepted"
	judgedRejected  = "rejected"
	judgedEscalated = "escalated"
	judgedAdvised   = "advised"
	judgedError     = "error"
)

// judgeContextTurns bounds how much thread the `context: thread` dial hands
// the judge: the most recent prose turns, as data.
const judgeContextTurns = 6

// judgeReplyContract is the ENGINE's half of a judge's system prompt: the
// reply shape decodeJudgeVerdict itself enforces, appended to the agent's own
// prompt on every judge run. The policy author writes the criteria; the shape
// is never theirs to guess, and stating it here is the only way the two
// cannot drift apart.
const judgeReplyContract = `Reply with exactly one JSON object and nothing else: ` +
	`{"verdict": "accept" | "reject" | "escalate", "confidence": <a number between 0 and 1>, ` +
	`"rationale": "<one or two sentences>"}. ` +
	`All three fields are required. No prose before or after the object, and no code fence.`

// judgeVerdict is the judge's structured reply, decoded strictly.
type judgeVerdict struct {
	Verdict    string  `json:"verdict"`
	Confidence float64 `json:"confidence"`
	Rationale  string  `json:"rationale"`
}

// judgeReply is the reply as it arrives on the wire, every field a POINTER so
// a missing one is told apart from a zero: the strict decode refuses an
// unknown key but says nothing about presence, and a reply without
// `confidence` would otherwise route as a confident-at-zero verdict.
type judgeReply struct {
	Verdict    *string  `json:"verdict"`
	Confidence *float64 `json:"confidence"`
	Rationale  *string  `json:"rationale"`
}

// maybeJudge schedules the judge over a fresh request when the governing
// rule names one. Called after the creating transaction committed (the gate
// conversion, and a voluntary propose a judge-bearing policy matched).
func (ds *dataset) maybeJudge(requestID string, rule *policyRule) {
	if rule == nil || rule.judge == "" {
		return
	}
	snapshot := *rule
	ds.spawn("judge", func(ctx context.Context) {
		ds.judgeRequest(ctx, requestID, &snapshot)
	})
}

// routeVerdict turns one judge reply into an audit outcome, and is where
// `autoAccept` and `autoRefuse` meet.
//
// THE VERDICT PICKS THE THRESHOLD. `autoAccept` is read only against an
// `accept` verdict and `autoRefuse` only against a `reject` one. One reply
// carries one verdict, so the two floors never contend and a policy declaring
// both is declaring two independent rules, not a band around one score.
//
// Everything else escalates to the owner, which is every gap: an `escalate`
// verdict, confidence under the floor, a threshold the policy never declared,
// `advise` mode, and a judge that failed. The reject arm is tested first so
// that a verdict vocabulary which ever stopped being exclusive would fail
// toward refusing, but no reply reaches both arms today.
func routeVerdict(rule *policyRule, verdict judgeVerdict, jerr error) (outcome, note string) {
	switch {
	case jerr != nil:
		return judgedError, jerr.Error()
	case rule.mode != "enforce":
		return judgedAdvised, ""
	case verdict.Verdict == judgeVerdictReject && rule.autoRefuse != nil && verdict.Confidence >= *rule.autoRefuse:
		return judgedRejected, ""
	case verdict.Verdict == judgeVerdictAccept && rule.autoAccept != nil && verdict.Confidence >= *rule.autoAccept:
		return judgedAccepted, ""
	}
	return judgedEscalated, ""
}

// judgeRequest runs one evaluation: read the request at a version, run the
// judge, route, audit. Idempotent by construction — the decision CAS's on
// the read version and a decided request is left alone — so a duplicate
// invocation converges.
func (ds *dataset) judgeRequest(ctx context.Context, requestID string, rule *policyRule) {
	// The judge's work is the request's: it acts for whom the line that wrote
	// the request names.
	ctx, err := ds.actingFor(ctx, vocabulary.KindRecordPatchRequest, requestID)
	if err != nil {
		ds.svc.log.Warn("substrate: judge: whom the request acts for was not read", "request", requestID, "error", err)
		return
	}
	req, err := ds.Get(ctx, vocabulary.KindRecordPatchRequest, requestID)
	if err != nil {
		// A canceled context is the shutdown, not a request that went missing:
		// the judge is idempotent and the request is still proposed, so the
		// next invocation is the retry.
		if ctx.Err() != nil {
			return
		}
		ds.svc.log.Warn("substrate: judge: request does not resolve", "request", requestID, "error", err)
		return
	}
	if decision, _ := req.Properties["decision"].(string); decision != "" && decision != "proposed" {
		return
	}
	verdict, judgeThread, jerr := ds.runJudge(ctx, req, rule)
	outcome, note := routeVerdict(rule, verdict, jerr)
	if outcome == judgedAccepted || outcome == judgedRejected {
		if err := ds.decideAsPolicy(ctx, req, rule, outcome); err != nil {
			// The decision lost (the request moved, the apply conflicted):
			// fail closed into review, with the loss on the record.
			outcome, note = judgedEscalated, err.Error()
		}
	}
	audit := map[string]any{
		"policy":         vocabulary.RecordPath(vocabulary.KindRecordPatchPolicy, rule.id),
		"policyRevision": rule.version,
		"judge":          rule.judge,
		"outcome":        outcome,
		"requestVersion": req.Version,
	}
	if judgeThread != "" {
		audit["thread"] = vocabulary.RecordPath(typeThread, judgeThread)
	}
	if jerr == nil {
		audit["verdict"] = verdict.Verdict
		audit["confidence"] = verdict.Confidence
		audit["rationale"] = verdict.Rationale
	}
	if note != "" {
		audit["note"] = note
	}
	// The audit rides the request as an engine-owned annotation; the
	// changelog entry beside it is what makes the write immutable history.
	if aerr := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		if _, err := t.putAnnotation(eref{Kind: vocabulary.KindRecordPatchRequest, ID: req.ID}, annPolicyVerdict, audit); err != nil {
			return err
		}
		return t.appendChange(substrate.ActorSystem, substrate.OpPatch, req.ID,
			vocabulary.KindRecordPatchRequest, map[string]any{"policyVerdict": audit})
	}); aerr != nil && ctx.Err() == nil {
		ds.svc.log.Warn("substrate: judge: the audit write failed", "request", requestID, "error", aerr)
	}
}

// runJudge invokes the judge agent over the typed projection and decodes its
// structured reply. The judge must be TOOL-LESS: a judge that could write
// while judging would be an authorization surface with hands.
func (ds *dataset) runJudge(ctx context.Context, req *substrate.Record, rule *policyRule) (judgeVerdict, string, error) {
	var v judgeVerdict
	ag, err := ds.registry().ResolveAgent(rule.judge)
	if err != nil {
		return v, "", fmt.Errorf("judge %s does not resolve: %w", rule.judge, err)
	}
	if ag.IsExternal() {
		return v, "", fmt.Errorf("judge %s is an external agent — judges run in the native loop", rule.judge)
	}
	if len(ag.Tools) > 0 || len(ag.ToolsFrom) > 0 || len(ag.Subagents) > 0 {
		return v, "", fmt.Errorf("judge %s carries tools — a judge reads the envelope and replies, nothing else", rule.judge)
	}
	envelope := map[string]any{
		"event":   "judgeRequest",
		"request": vocabulary.RecordPath(vocabulary.KindRecordPatchRequest, req.ID),
		"op":      requestOp(req.Properties),
		"diff":    req.Properties["diff"],
	}
	if rationale, _ := req.Properties["rationale"].(string); rationale != "" {
		envelope["rationale"] = rationale
	}
	if tk, _ := req.Properties["targetKind"].(string); tk != "" {
		envelope["targetKind"] = tk
		envelope["targetId"] = req.Properties["targetId"]
	}
	if target := referencePathOf(req.Properties[propTarget]); target != "" {
		envelope["target"] = target
	}
	if rule.criteria != "" {
		envelope["criteria"] = rule.criteria
	}
	// The owner's second dial, orthogonal to `context`: the records the diff
	// points at, so a judge asked whether a proposal matches its evidence can
	// read the evidence. Tool-less still — this is data in the envelope, not a
	// hop the judge takes.
	if rule.expandReferents {
		referents, err := ds.judgeReferents(ctx, req)
		if err != nil {
			return v, "", err
		}
		if len(referents) > 0 {
			envelope["referents"] = referents
		}
	}
	// A function's held effect names the function as its proposer. Where an
	// agent ran that function as a tool, the thread's agent below replaces it.
	if fn := referenceID(req.Properties[propHeldFunction]); fn != "" {
		envelope["proposer"] = fn
	}
	threadID := referenceID(req.Properties["thread"])
	if threadID != "" {
		agentID, err := ds.threadAgent(ctx, threadID)
		if err == nil && agentID != "" {
			envelope["proposer"] = agentID
		}
		// The owner's dial: thread context is more signal AND more injection
		// surface, so it travels only where the policy opted in — as data.
		if rule.context == "thread" {
			turns, err := ds.recentProseTurns(ctx, threadID, judgeContextTurns)
			if err == nil && len(turns) > 0 {
				envelope["thread"] = turns
			}
		}
	}
	user, err := json.Marshal(envelope)
	if err != nil {
		return v, "", err
	}
	ctx, release, err := ds.admitCallable(ctx, ag.Package, ag.Identity())
	if err != nil {
		return v, "", err
	}
	defer release()
	res, err := ds.runAgent(ctx, ag, agentInvocation{
		mode: "judge", user: string(user), systemSuffix: judgeReplyContract,
	})
	if err != nil {
		return v, "", err
	}
	if res.Status != threadOK {
		return v, res.Thread, fmt.Errorf("the judge's run settled %s (%s)", res.Status, res.Reason)
	}
	if err := decodeJudgeVerdict(res.Reply, &v); err != nil {
		return v, res.Thread, err
	}
	return v, res.Thread, nil
}

// judgeReferents loads every record the diff points at, one hop, as the
// `referents` half of the envelope: `expandReferents: true` on the policy. A
// judge is tool-less, so evidence it cannot be handed is evidence it cannot
// check (#556) — the summary against the message the summary claims.
//
// THE DECLARATION DECIDES WHAT A POINTER IS. deriveRefs walks the target
// kind's declared reference sites over the diff's own properties, so an
// authored string that merely looks like a record path is not followed and
// every declared shape (repeated, keyed, nested in an object) is. The rows
// come back through the ordinary read projection, which REDACTS every
// sensitive property: a judge never sees a secret. Live rows only, capped at
// maxExpanded like a page's expansion.
func (ds *dataset) judgeReferents(ctx context.Context, req *substrate.Record) (map[string]any, error) {
	diff, _ := req.Properties["diff"].(map[string]any)
	props, _ := diff["properties"].(map[string]any)
	if len(props) == 0 {
		return nil, nil
	}
	targetKind, err := ds.requestTargetKind(ctx, req)
	if err != nil {
		return nil, err
	}
	ty, err := ds.resolveType(targetKind)
	if err != nil {
		return nil, err
	}
	// A stored diff keeps the AUTHORED property shapes, so coercing first is
	// what makes the bare-id short form under a pinned reference resolvable
	// here — the same completion the accept would do. A diff the declaration
	// no longer coerces is read as stored instead, because deriveRefs reads
	// both stored shapes anyway.
	if coerced, cerr := coerceProps(ty, props); cerr == nil && coerced != nil {
		props = coerced
	}
	rows := deriveRefs(ty, props)
	paths := make([]string, 0, len(rows))
	for _, row := range rows {
		paths = append(paths, vocabulary.RecordPath(row.Dst.Kind, row.Dst.ID))
	}
	loaded, err := ds.loadReferents(ctx, ds.db, paths)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(loaded))
	for path, rec := range loaded {
		out[path] = map[string]any{"kind": rec.Kind, "id": rec.ID, "properties": rec.Properties}
	}
	return out, nil
}

// decodeJudgeVerdict reads the judge's reply STRICTLY: one JSON object, all
// three fields present, a declared verdict, confidence in [0,1]. A model that
// padded its answer with prose fails here and the request escalates — never a
// lenient parse that guesses what an authorization surface meant.
//
// The one normalisation before the strict decode is stripOneFence, and it is
// PRESENTATION, not parsing: a fenced block is the same object in the dress
// every chat model puts JSON in (#555 — Haiku fences it after being told not
// to), so unwrapping it changes nothing about what is then required. Prose
// around the object, a second fence, trailing text and an unknown key all
// still fail closed.
func decodeJudgeVerdict(reply string, v *judgeVerdict) error {
	var got judgeReply
	if err := strictjson.DecodeBytes([]byte(stripOneFence(strings.TrimSpace(reply))), &got, false); err != nil {
		return fmt.Errorf("the judge's reply is not the verdict object: %w", err)
	}
	var missing []string
	for _, f := range []struct {
		name    string
		present bool
	}{
		{"verdict", got.Verdict != nil},
		{"confidence", got.Confidence != nil},
		{"rationale", got.Rationale != nil},
	} {
		if !f.present {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the judge's reply leaves out %s — the verdict object carries verdict, confidence and rationale",
			strings.Join(missing, ", "))
	}
	v.Verdict, v.Confidence, v.Rationale = *got.Verdict, *got.Confidence, *got.Rationale
	switch v.Verdict {
	case judgeVerdictAccept, judgeVerdictReject, judgeVerdictEscalate:
	default:
		return fmt.Errorf("the judge's verdict %q is not accept, reject or escalate", v.Verdict)
	}
	if v.Confidence < 0 || v.Confidence > 1 {
		return fmt.Errorf("the judge's confidence %v is outside [0,1]", v.Confidence)
	}
	return nil
}

// stripOneFence unwraps ONE Markdown code fence that holds the WHOLE reply:
// the opening fence on the first line (its info string, ```json most often,
// is ignored), the closing fence last, nothing after it. One, and never in a
// loop: a reply still starting with a fence after this reaches the strict
// decode as the malformed text it is, so a nested fence fails rather than
// peeling. Anything that is not exactly this shape is returned untouched, for
// the decode to refuse.
func stripOneFence(reply string) string {
	if !strings.HasPrefix(reply, "```") {
		return reply
	}
	// The info string runs to the end of the opening line; without a line
	// break there is no fenced block, only text that begins with backticks.
	nl := strings.IndexByte(reply, '\n')
	if nl < 0 {
		return reply
	}
	body := reply[nl+1:]
	end := strings.LastIndex(body, "```")
	if end < 0 || strings.TrimSpace(body[end+3:]) != "" {
		return reply
	}
	return strings.TrimSpace(body[:end])
}

// decideAsPolicy performs the engine's decision under the POLICY's actor:
// bounded by THIS request's target kind (the policy governed this request;
// the grant is the match), CAS'd on the version the judge read, and marked
// policyDecision so the gated-request guard admits exactly this hand.
func (ds *dataset) decideAsPolicy(ctx context.Context, req *substrate.Record, rule *policyRule, outcome string) error {
	decision := decisionRejected
	if outcome == judgedAccepted {
		decision = decisionAccepted
	}
	targetKind, err := ds.requestTargetKind(ctx, req)
	if err != nil {
		return err
	}
	version := req.Version
	// The rationale rides the policy/verdict audit the engine writes beside
	// this decision; the decision itself carries only the transition, CAS'd
	// on the version the judge read.
	in := substrate.PatchInput{
		Properties: map[string]any{propDecision: decision},
		IfVersion:  &version,
	}
	actor := substrate.Actor("policy:" + rule.id)
	_, err = ds.patchBounded(ctx, actor, vocabulary.KindRecordPatchRequest, req.ID, in,
		&effectCeiling{emit: []string{targetKind}, policyDecision: true})
	return err
}

// requestTargetKind resolves the kind an accept would write: targetKind on a
// create, the kind the `target` reference names otherwise.
func (ds *dataset) requestTargetKind(ctx context.Context, req *substrate.Record) (string, error) {
	if tk, _ := req.Properties["targetKind"].(string); tk != "" {
		return tk, nil
	}
	if kind, _, ok := vocabulary.SplitRecordPath(referencePathOf(req.Properties[propTarget])); ok {
		return kind, nil
	}
	return "", fmt.Errorf("%w: the request names no target to bound the decision by", substrate.ErrValidation)
}

// threadAgent reads which agent a thread belongs to.
func (ds *dataset) threadAgent(ctx context.Context, threadID string) (string, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil || row == nil {
		return "", err
	}
	return referenceID(row.Props["agent"]), nil
}

// recentProseTurns reads a thread's last prose turns (user and assistant
// content, never tool payloads) as data for the judge's envelope.
func (ds *dataset) recentProseTurns(ctx context.Context, threadID string, limit int) ([]map[string]any, error) {
	b := &builder{}
	kind := b.arg(typeMessage)
	thread, err := threadMessagesWhere(ctx, ds.db, b, "e", threadID)
	if err != nil {
		return nil, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT e.props->>'role', e.props->>'content' FROM records e
		WHERE e.kind = `+kind+` AND e.deleted_at IS NULL AND `+thread+`
		  AND e.props->>'role' IN ('user', 'assistant')
		  AND coalesce(e.props->>'content', '') <> ''
		ORDER BY e.created_at DESC, e.id DESC LIMIT `+b.arg(limit),
		b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []map[string]any
	for rows.Next() {
		var role, content string
		if err := rows.Scan(&role, &content); err != nil {
			return nil, err
		}
		// Newest-first from the query, oldest-first for the reader.
		out = append([]map[string]any{{"role": role, "content": content}}, out...)
	}
	return out, rows.Err()
}
