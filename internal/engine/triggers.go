package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/cel-go/cel"
	rrule "github.com/teambition/rrule-go"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Triggers are DATA RECORDS (substrate.reamde.dev/core): one source bound to one
// callable, console-editable, changelog-visible. The engine's half is here —
// write-time admission (a trigger row that cannot dispatch never lands), the
// parse the dispatcher runs on, and the compiled-guard cache. The cursors,
// parked failures and schedule fire state stay engine tables (0007), never
// records, so no `*` subscription can match the bookkeeping; they are folded
// from the delivery ledger (delivery.go), so a restore brings them back.

const (
	typeTrigger    = "substrate.reamde.dev/core/trigger"
	typeTriggerRun = "substrate.reamde.dev/core/triggerrun"
)

// The callable kinds a trigger may name. The property is an open string on
// purpose, but a kind this build cannot dispatch is refused at write time
// rather than parked forever. `function` runs in the shared runner;
// `agent` runs the LLM loop (agentloop.go) — same sources, same cursor,
// same retries and park.
const (
	callableKindFunction = "function"
	callableKindAgent    = "agent"
)

// trigger is one parsed trigger record, dispatch-ready.
type trigger struct {
	ID      string
	Enabled bool
	// Version is the trigger record's version when it was loaded: the scan
	// advance a pass makes is fenced on it (functions.go advanceCursor), so a
	// pass that loaded the trigger before an edit cannot move the cursor the
	// edit pinned.
	Version int64

	// Exactly one source arm is set.
	Record   *recordSource
	Schedule *scheduleSource
	Webhook  bool
	// WebhookKey is the credential the public endpoint checks; empty means
	// the endpoint is open.
	WebhookKey string
	// WebhookHeaders is what `source.webhook.headers` declared, lowercased:
	// the names this trigger's callable reads, and the only ones a fire
	// carries beside the body-describing set (decision 0097). Nil declares
	// nothing, which is a fire with the body's headers alone.
	WebhookHeaders map[string]bool
	// WebhookSignature is what `source.webhook.signature` declared: the
	// provider signature the door checks before it stores anything (decision
	// 0164). Nil declares none, and the key, when set, is the one gate.
	WebhookSignature *webhookSignature
	// WebhookMaxBody is what `source.webhook.maxBody` declared: the inline
	// bytes a delivery may carry, read by the door before the body. Zero
	// declares none, which is substrate.WebhookInlineDefault.
	WebhookMaxBody int64

	CallableKind string
	CallableID   string
	// Arguments is the trigger's `arguments`: the named arguments every fire
	// hands the callable as `input["args"]`, held to the function's declared
	// `arguments:` at write time and again at fire time (decision 0110). Only
	// a schedule source to a function carries them. Nil declares none, which
	// is a fire with no args.
	Arguments map[string]any
	// Exactly one of Callable/Agent is set once resolution succeeds; both
	// nil when the id no longer resolves (the callable was uninstalled after
	// the trigger was written) — the dispatcher skips the trigger, loudly,
	// without moving its cursor.
	Callable *vocabulary.Function
	Agent    *vocabulary.Agent
}

// webhookMaxBody is the inline bytes a delivery to this trigger may carry:
// its declared `maxBody`, else the door's default.
func (t *trigger) webhookMaxBody() int64 {
	if t.WebhookMaxBody > 0 {
		return t.WebhookMaxBody
	}
	return substrate.WebhookInlineDefault
}

// runnable reports whether the trigger's callable resolved.
func (t *trigger) runnable() bool { return t.Callable != nil || t.Agent != nil }

// open describes the stored declaration, independent of the host's policy.
func (t *trigger) open() bool {
	return t.Webhook && t.Enabled && t.WebhookKey == "" && t.WebhookSignature == nil
}

// A body-only signature has no freshness bound, so it needs a separate
// credential on a host that requires authentication.
func (t *trigger) hasWebhookAuth() bool {
	return t.WebhookKey != "" || (t.WebhookSignature != nil && t.WebhookSignature.TimestampHeader != "")
}

// callablePath is the callable's RECORD path — the value a reference at the
// function or agent row stores. CallableKind is the LOCAL name parseTrigger
// kept; only two are dispatchable, so the mapping back to the full kind
// reference is total.
func (t *trigger) callablePath() string {
	kind := kindFunction
	if t.CallableKind == callableKindAgent {
		kind = kindAgent
	}
	return vocabulary.RecordPath(kind, t.CallableID)
}

// callableActor is the attribution the callable's writes carry — the
// self-exclusion key and the effects actor.
func (t *trigger) callableActor() string {
	switch {
	case t.Agent != nil:
		return t.Agent.Actor()
	case t.Callable != nil:
		return t.Callable.Actor()
	default:
		return ""
	}
}

// selfActors is the id of every actor whose writes this trigger never delivers: the
// callable's own, and for a function the actors of the agents it may run
// under `permissions.agents` (record 0121). A callee function's effects
// commit under the caller's actor, but an agent's thread, messages and tool
// effects commit under the agent's, so without this a function watching a
// kind its agent writes would wake again on every row the agent wrote. The
// cost: the function also misses those agents' writes from their other runs.
func (t *trigger) selfActors(reg *vocabulary.Registry) map[string]bool {
	self := map[string]bool{actorID(substrate.Actor(t.callableActor())): true}
	if t.Callable == nil {
		return self
	}
	for _, id := range t.Callable.Caps.Agents {
		if ag, err := reg.ResolveAgent(id); err == nil {
			self[actorID(substrate.Actor(ag.Actor()))] = true
		}
	}
	return self
}

// resolveCallable fills the resolved half from the registry, kind-aware.
func (t *trigger) resolveCallable(reg *vocabulary.Registry) {
	switch t.CallableKind {
	case callableKindAgent:
		if ag, err := reg.ResolveAgent(t.CallableID); err == nil {
			t.Agent = ag
		}
	default:
		if fn, err := reg.ResolveFunction(t.CallableID); err == nil {
			t.Callable = fn
		}
	}
}

// refreshCallable RE-RESOLVES the callable against the live registry, in the
// moment before it runs (issue #576).
//
// A pass resolves every trigger once, at loadTriggers, and a pass is LONG: a
// paged drain, the retry backoffs and a repository's whole trigger set are all
// inside one. An apply that lands mid-pass publishes a new registry, and every
// delivery still holding the pointer from the load would run the body of the
// apply BEFORE it — "one apply behind", which is exactly how Mneme v6 saw it:
// a sync re-applied against a fresh mock port kept reaching the previous run's
// port, and the invocation after it was fine. The registry pointer is swapped
// whole at commit (commitAndPublish), so reading it again here costs one
// RLock and is always the published closure.
//
// A callable that stopped resolving in that window is errCallableGone: the
// delivery does not run and the cursor stands still, the same answer the pass
// gives a trigger whose callable was already gone when it loaded. The bundle
// LIFECYCLE is not re-read here — admitCallable holds that fence for the
// delivery and re-checks under it.
func (ds *dataset) refreshCallable(tr *trigger) error {
	reg := ds.registry()
	switch tr.CallableKind {
	case callableKindAgent:
		ag, err := reg.ResolveAgent(tr.CallableID)
		if err != nil {
			return callableGone(tr)
		}
		tr.Agent = ag
	default:
		fn, err := reg.ResolveFunction(tr.CallableID)
		if err != nil {
			return callableGone(tr)
		}
		tr.Callable = fn
	}
	return nil
}

// callableGone is the refusal, carrying BOTH classifications: the sentinel the
// dispatcher reads to stand still, and the validation class a hand's run or
// wake is answered with.
func callableGone(tr *trigger) error {
	return fmt.Errorf("%w: %w: trigger %s names %s", substrate.ErrValidation, errCallableGone, tr.ID, tr.CallableID)
}

// recordSource is a changelog subscription: type globs, ops, an optional CEL
// guard and opt-in coalescing.
type recordSource struct {
	Kinds    []string
	Ops      []string
	When     string
	Coalesce bool
	// FromStart is `source.record.fromStart`: the trigger's cursor starts at
	// the changelog's start when the trigger is created, so it delivers the
	// matching changes already written as well as those that follow.
	FromStart bool
	// program is the compiled guard, filled from the dataset's cache at
	// load; nil when no guard is declared.
	program cel.Program
}

// matches reports whether a change to the given type identity with the given
// op fires this source.
func (s *recordSource) matches(typeIdent, op string) bool {
	okOp := false
	for _, o := range s.Ops {
		if o == op {
			okOp = true
			break
		}
	}
	if !okOp {
		return false
	}
	for _, pat := range s.Kinds {
		if vocabulary.MatchTypeGlob(pat, typeIdent) {
			return true
		}
	}
	return false
}

// scheduleSource is an RRULE recurrence. Occurrences anchor at StartsAt when
// declared, else at the trigger record's creation — a STABLE anchor, so fire
// ids are stable across dispatcher passes and restarts.
type scheduleSource struct {
	Recurrence string
	Timezone   string
	StartsAt   *time.Time
	// Missed is what a pass does with occurrences the trigger missed:
	// scheduleMissedLatest (the default) fires the newest due one alone,
	// scheduleMissedAll fires each, oldest first (decision 0267).
	Missed string
}

// The values of a schedule's `missed`.
const (
	scheduleMissedLatest = "latest"
	scheduleMissedAll    = "all"
)

// rule compiles the recurrence against the anchor. createdAt is the trigger
// row's creation time, the anchor of last resort. The due occurrences are
// read through the trigger's cursor (schedulecursor.go dueFires), which
// walks the rule from here once and resumes after.
func (s *scheduleSource) rule(createdAt time.Time) (*rrule.RRule, error) {
	loc := time.UTC
	if s.Timezone != "" {
		l, err := time.LoadLocation(s.Timezone)
		if err != nil {
			return nil, fmt.Errorf("timezone %q: %w", s.Timezone, err)
		}
		loc = l
	}
	opt, err := rrule.StrToROption(s.Recurrence)
	if err != nil {
		return nil, fmt.Errorf("recurrence: %w", err)
	}
	anchor := createdAt
	if s.StartsAt != nil {
		anchor = *s.StartsAt
	}
	opt.Dtstart = anchor.In(loc)
	return rrule.NewRRule(*opt)
}

// fireID is the stable identity of one schedule occurrence.
func fireID(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// --- parsing and admission ------------------------------------------------------

// triggerSourceKeys is the source's key set: the three arms, one of which is
// present. The arm present names the source; there is no separate
// discriminator to agree or disagree with it.
var triggerSourceKeys = map[string]bool{
	"record": true, "schedule": true, "webhook": true,
}

// triggerSourceArms are the source keys that carry an arm.
var triggerSourceArms = map[string]bool{"record": true, "schedule": true, "webhook": true}

var triggerRecordKeys = map[string]bool{"kinds": true, "ops": true, "when": true, "coalesce": true, "fromStart": true}

var triggerScheduleKeys = map[string]bool{"recurrence": true, "timezone": true, "startsAt": true, "missed": true}

// parseTrigger reads one trigger record's properties into the dispatch
// shape. Pure validation — the callable resolves separately, because the
// registry may legitimately have moved since the row was written.
func parseTrigger(id string, props map[string]any) (*trigger, error) {
	t := &trigger{ID: id, Enabled: true}
	if raw, has := props["enabled"]; has {
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("enabled: a boolean, got %T", raw)
		}
		t.Enabled = b
	}

	// callable is a reference: ONE record path naming a
	// substrate.reamde.dev/core/function or substrate.reamde.dev/core/agent.
	// Dispatch keys on the LOCAL name of that kind — `function` or `agent` —
	// beside the id.
	callable := storedReferencePath(props["callable"])
	if callable == "" {
		return nil, fmt.Errorf(`callable is required: a "<kind>/<id>" reference to a function or agent`)
	}
	callableRef, callableID, ok := vocabulary.SplitRecordPath(callable)
	if !ok {
		return nil, fmt.Errorf(`callable %q is not a "<kind>/<id>" record path`, callable)
	}
	t.CallableKind = vocabulary.KindName(callableRef)
	t.CallableID = callableID
	if t.CallableKind != callableKindFunction && t.CallableKind != callableKindAgent {
		return nil, fmt.Errorf("callable kind %q is not dispatchable — substrate.reamde.dev/core/function or substrate.reamde.dev/core/agent", callableRef)
	}

	if raw, has := props["arguments"]; has && raw != nil {
		args, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("arguments: a map of argument name to value, got %T", raw)
		}
		// An agent reads its fire as the envelope, marshaled into the turn's
		// user message, and declares no `arguments:` to hold a value to, so
		// arguments bound to one would be a promise nothing checks.
		if t.CallableKind == callableKindAgent {
			return nil, fmt.Errorf("arguments: an agent takes no arguments; the callable must be a substrate.reamde.dev/core/function")
		}
		t.Arguments = args
	}

	source, ok := props["source"].(map[string]any)
	if !ok || len(source) == 0 {
		return nil, fmt.Errorf("source is required: exactly one of record, schedule, webhook")
	}
	var arms []string
	for k := range source {
		if !triggerSourceKeys[k] {
			return nil, fmt.Errorf("source: unknown key %q — record, schedule or webhook", k)
		}
		if triggerSourceArms[k] {
			arms = append(arms, k)
		}
	}
	if len(arms) != 1 {
		sort.Strings(arms)
		return nil, fmt.Errorf("source carries exactly one arm, got %s", strings.Join(arms, "+"))
	}

	switch arms[0] {
	case "record":
		src, err := parseRecordSource(source["record"])
		if err != nil {
			return nil, err
		}
		t.Record = src
	case "schedule":
		src, err := parseScheduleSource(source["schedule"])
		if err != nil {
			return nil, err
		}
		t.Schedule = src
	case "webhook":
		m, isMap := source["webhook"].(map[string]any)
		if source["webhook"] != nil && !isMap {
			return nil, fmt.Errorf("source.webhook: a map, optionally carrying key, headers and signature")
		}
		for k := range m {
			if k != "key" && k != "headers" && k != "signature" && k != "maxBody" {
				return nil, fmt.Errorf("source.webhook: unknown key %q; key, headers, signature and maxBody are the fields", k)
			}
		}
		if raw, has := m["maxBody"]; has && raw != nil {
			n, err := asInt(raw)
			if err != nil || n < 1 || n > substrate.WebhookInlineMax {
				return nil, fmt.Errorf("source.webhook.maxBody: the inline bytes a delivery may carry, 1 to %d (8 MiB)", substrate.WebhookInlineMax)
			}
			t.WebhookMaxBody = n
		}
		if raw, has := m["key"]; has && raw != nil {
			key, ok := raw.(string)
			if !ok || !webhookKeyPattern.MatchString(key) {
				return nil, fmt.Errorf("source.webhook.key: 16 to 128 URL-safe characters ([A-Za-z0-9_-])")
			}
			t.WebhookKey = key
		}
		headers, err := parseWebhookHeaders(m["headers"])
		if err != nil {
			return nil, err
		}
		t.WebhookHeaders = headers
		sig, err := parseWebhookSignature(m["signature"])
		if err != nil {
			return nil, err
		}
		t.WebhookSignature = sig
		t.Webhook = true
	}
	// A record delivery and a webhook fire already hand the body its input,
	// the changed record or the request; only a schedule fire arrives empty,
	// so it is the one source arguments are admitted on (decision 0110).
	if t.Arguments != nil && t.Schedule == nil {
		return nil, fmt.Errorf("arguments: only a schedule source passes arguments; a %s source hands the callable its envelope", arms[0])
	}
	return t, nil
}

// webhookKeyPattern is the key alphabet: URL-safe, so a key sits in a path
// segment or a query value without escaping, and long enough that a key is a
// credential rather than a guess. The kind declares the same pattern.
var webhookKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// webhookHeaderPattern is the header-name alphabet, RFC 9110's token narrowed
// to what a real header uses, and the kind declares it too. A fire carries a
// declared name only if the door produced it, and the door lowercases every
// name it forwards, so the comparison is over lowercased names alone.
var webhookHeaderPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// maxWebhookHeaderNames bounds one trigger's declaration. A callable that
// reads more than 32 headers is not reading headers, and the cap keeps the
// record, the fire and the parked copy small.
const maxWebhookHeaderNames = 32

// webhookUndeliverableHeaders are the names no fire can carry, so declaring
// one is refused at write time rather than silently ignored: the record must
// never promise a header the callable cannot receive (decision 0097). The
// credentials are the door's business and internal/api/webhooks.go drops them
// before the service sees a request (`set-cookie` is a response header,
// listed for the same reason); `host` and `transfer-encoding` are consumed by
// Go's HTTP server itself and never reach a handler.
var webhookUndeliverableHeaders = map[string]bool{
	"authorization": true, "proxy-authorization": true, "cookie": true, "set-cookie": true,
	"host": true, "transfer-encoding": true,
}

// parseWebhookHeaders reads `source.webhook.headers`: the header names this
// trigger's callable reads, lowercased so the compare against the door's
// lowercased names is exact (decision 0097). The body-describing set arrives
// whatever the record says, so declaring one of those names is admitted and
// changes nothing.
func parseWebhookHeaders(raw any) (map[string]bool, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("source.webhook.headers: a list of header names")
	}
	if len(list) > maxWebhookHeaderNames {
		return nil, fmt.Errorf("source.webhook.headers: at most %d names, got %d", maxWebhookHeaderNames, len(list))
	}
	names := make(map[string]bool, len(list))
	for i, v := range list {
		name, ok := v.(string)
		if !ok || !webhookHeaderPattern.MatchString(name) {
			return nil, fmt.Errorf("source.webhook.headers[%d]: a header name, 1 to 64 characters of [A-Za-z0-9-]", i)
		}
		lower := strings.ToLower(name)
		if webhookUndeliverableHeaders[lower] {
			return nil, fmt.Errorf("source.webhook.headers[%d]: %q never reaches a callable (a credential the door keeps, or a header the server consumes), so no fire can carry it", i, lower)
		}
		if names[lower] {
			return nil, fmt.Errorf("source.webhook.headers[%d]: %q is declared twice", i, lower)
		}
		names[lower] = true
	}
	if len(names) == 0 {
		return nil, nil
	}
	return names, nil
}

func parseRecordSource(raw any) (*recordSource, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("source.record: a map with types/ops/when/coalesce")
	}
	for k := range m {
		if !triggerRecordKeys[k] {
			return nil, fmt.Errorf("source.record: unknown key %q", k)
		}
	}
	src := &recordSource{}
	types, _ := m["kinds"].([]any)
	for i, tv := range types {
		pat := fmt.Sprint(tv)
		if !vocabulary.ValidTypeGlob(pat) {
			return nil, fmt.Errorf("source.record.kinds[%d]: %q is not a kind reference, `<authority>/*` or `*`", i, pat)
		}
		// A bare word is refused at admission (decision record 0101): the
		// matcher compares against identities, so a source spelled bare would
		// validate and then never fire. A row stored bare before this rule
		// was rewritten once by repository migration 2.
		if pat != "*" && !strings.HasSuffix(pat, "/*") && !vocabulary.Qualified(pat) {
			return nil, fmt.Errorf("source.record.kinds[%d]: %q is a bare name, and a kind is named in full as <authority>/<package>/<name>", i, pat)
		}
		src.Kinds = append(src.Kinds, pat)
	}
	if len(src.Kinds) == 0 {
		return nil, fmt.Errorf("source.record.kinds is required — a trigger watches something")
	}
	ops, _ := m["ops"].([]any)
	for i, ov := range ops {
		op := fmt.Sprint(ov)
		if !vocabulary.ValidFunctionOp(op) {
			return nil, fmt.Errorf("source.record.ops[%d]: %q is not an op — create, update or delete", i, op)
		}
		src.Ops = append(src.Ops, op)
	}
	if len(src.Ops) == 0 {
		src.Ops = []string{vocabulary.FunctionOpCreate, vocabulary.FunctionOpUpdate, vocabulary.FunctionOpDelete}
	}
	if raw, has := m["when"]; has {
		s, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("source.record.when: a CEL expression string")
		}
		src.When = s
	}
	if raw, has := m["coalesce"]; has {
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("source.record.coalesce: a boolean")
		}
		src.Coalesce = b
	}
	if raw, has := m["fromStart"]; has && raw != nil {
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("source.record.fromStart: a boolean")
		}
		src.FromStart = b
	}
	return src, nil
}

func parseScheduleSource(raw any) (*scheduleSource, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("source.schedule: a map with recurrence/timezone/startsAt/missed")
	}
	for k := range m {
		if !triggerScheduleKeys[k] {
			return nil, fmt.Errorf("source.schedule: unknown key %q", k)
		}
	}
	src := &scheduleSource{}
	src.Recurrence, _ = m["recurrence"].(string)
	if src.Recurrence == "" {
		return nil, fmt.Errorf("source.schedule.recurrence is required — an RRULE")
	}
	src.Timezone, _ = m["timezone"].(string)
	src.Missed = scheduleMissedLatest
	if raw, has := m["missed"]; has {
		v, _ := raw.(string)
		if v != scheduleMissedLatest && v != scheduleMissedAll {
			return nil, fmt.Errorf("source.schedule.missed: %q is not %q or %q — %q fires the newest occurrence the trigger missed, %q fires each",
				fmt.Sprint(raw), scheduleMissedLatest, scheduleMissedAll, scheduleMissedLatest, scheduleMissedAll)
		}
		src.Missed = v
	}
	if raw, has := m["startsAt"]; has {
		s, _ := raw.(string)
		ts, err := substrate.ParseInstant(s)
		if err != nil {
			return nil, fmt.Errorf("source.schedule.startsAt: %w", err)
		}
		ts = ts.UTC()
		src.StartsAt = &ts
	}
	// Compile now so a bad recurrence or timezone is a write error, not a
	// dispatcher log.
	if _, err := src.rule(time.Now().UTC()); err != nil {
		return nil, fmt.Errorf("source.schedule: %w", err)
	}
	return src, nil
}

// validateTriggerRow is the write-time admission every trigger put/patch
// runs through: the parse must succeed, the guard must compile and the
// callable must resolve — a trigger row that cannot dispatch never lands.
// The callable resolves against the given registry — the live one for
// ordinary writes, the CANDIDATE for a bundle installation whose triggers may
// name functions the same batch installs. The callable check is skipped on
// INTERNAL writes: a substrate path may write a trigger before the installed
// registry has rebuilt, and a system write vouching for a callable is the
// dispatcher's skip-loudly problem, never a wedge.
func (ds *dataset) validateTriggerRow(reg *vocabulary.Registry, id string, props map[string]any, checkCallable bool) error {
	t, err := parseTrigger(id, props)
	if err != nil {
		return fmt.Errorf("%w: trigger: %w", substrate.ErrValidation, err)
	}
	if t.Record != nil && t.Record.When != "" {
		if _, err := ds.whenProgram(t.Record.When); err != nil {
			return fmt.Errorf("%w: trigger source.record.when: %w", substrate.ErrValidation, err)
		}
	}
	if checkCallable {
		switch t.CallableKind {
		case callableKindAgent:
			ag, err := reg.ResolveAgent(t.CallableID)
			if err != nil {
				return fmt.Errorf("%w: trigger callable: %w", substrate.ErrValidation, err)
			}
			if err := checkWebhookSecretSource(reg, t, ag.Package); err != nil {
				return fmt.Errorf("%w: trigger %w", substrate.ErrValidation, err)
			}
		default:
			fn, err := reg.ResolveFunction(t.CallableID)
			if err != nil {
				return fmt.Errorf("%w: trigger callable: %w", substrate.ErrValidation, err)
			}
			if err := checkWebhookSecretSource(reg, t, fn.Package); err != nil {
				return fmt.Errorf("%w: trigger %w", substrate.ErrValidation, err)
			}
			// A HOST FUNCTION IS NOT A DELIVERY TARGET. The engine runs one under
			// the grants of whoever called it, and a delivery has no caller to
			// borrow from: nothing would scope `query`'s reads or `mutate`'s
			// writes. The shape that works is an agent carrying the tool, so the
			// refusal names it rather than leaving the row to park forever.
			if fn.IsHost() {
				return fmt.Errorf("%w: trigger callable: %s is a built-in — the engine runs it under a CALLER's grants, and a delivery has none: declare an agent carrying it as a tool and target the agent",
					substrate.ErrValidation, fn.Identity())
			}
			if err := checkTriggerArguments(t, fn); err != nil {
				return fmt.Errorf("%w: trigger %w", substrate.ErrValidation, err)
			}
			ds.warnDiscardedOutput(t, fn)
		}
	}
	return nil
}

// errTriggerArguments marks a fire whose declared arguments the callable's
// live `arguments:` refuses. Retrying reproduces it, so the fire parks at once
// rather than burning its attempts.
var errTriggerArguments = errors.New("trigger arguments refused")

// checkTriggerArguments holds a trigger's `arguments` to the function's
// declared `arguments:`, the same check a direct call's args meet. Arguments
// bound to a function that declares none are refused: nothing in the body's
// declaration says it reads them. A trigger declaring no arguments is not
// checked, so a function with required arguments fires with none, as it did
// before the property existed.
func checkTriggerArguments(t *trigger, fn *vocabulary.Function) error {
	if t.Arguments == nil {
		return nil
	}
	if fn.Input == nil {
		return fmt.Errorf("arguments: %s declares no arguments", fn.Identity())
	}
	if err := vocabulary.CheckValue(fn.Input, t.Arguments); err != nil {
		return fmt.Errorf("arguments: %s: %w", fn.Identity(), err)
	}
	return nil
}

// warnDiscardedOutput says so when a trigger names a callable whose work cannot
// leave it. A delivery DISCARDS the output — only the effects are applied — so a
// body that declares no `emit:`, no `call:` and no `network:` can change nothing
// anywhere: the row admits (a pure function is legal, and `emit:` is optional
// now), but firing it forever is almost certainly not what was meant.
//
// A warning, never a refusal: the declaration may be mid-edit, and a trigger the
// engine refused would have to be re-created rather than fixed.
func (ds *dataset) warnDiscardedOutput(t *trigger, fn *vocabulary.Function) {
	if len(fn.Caps.Emit) > 0 || len(fn.Caps.Call) > 0 || len(fn.Caps.Agents) > 0 || len(fn.Caps.Network) > 0 {
		return
	}
	// The ids are user-authored strings from record rows: logged only after
	// the id grammar re-admits them (no control characters can pass it), so
	// a crafted id cannot forge log lines and no secret-shaped value — the
	// scanner taints every props-map read alike — reaches the log.
	ds.svc.log.Warn("substrate: trigger fires a function whose output is discarded — it declares no emit, no call and no network, so a delivery can change nothing; call it instead, or give it the grant it needs",
		"repository", logSafeID(ds.info.ID), "trigger", logSafeID(t.ID), "function", logSafeID(fn.Identity()))
}

// Check the merged row, after an install or upgrade carries over the owner's
// key. A repository migration must still be able to open old history. The
// door and the delivery path independently enforce the host policy on it.
func (t *txn) refuseOpenWebhook(tr *trigger) error {
	if t.ds.svc.requireWebhookAuth && !t.migrating && tr.Webhook && tr.Enabled && !tr.hasWebhookAuth() {
		return fmt.Errorf("%w: trigger %s: this server requires source.webhook.key or a source.webhook.signature with a signed timestamp. Set one or disable the trigger", substrate.ErrValidation, tr.ID)
	}
	// Even on a private host, a publisher may never enable an open
	// endpoint (decision 0248).
	if !tr.open() {
		return nil
	}
	pkg := publisherOf(t.declarations(), t.actor)
	if pkg == "" && !t.internal {
		var err error
		if pkg, err = shippedBy(t.ctx, t.tx, t.declarations(), tr.ID); err != nil {
			return err
		}
	}
	if pkg == "" {
		return nil
	}
	return fmt.Errorf("%w: trigger %s: %s ships this webhook trigger, so it is enabled only with a key, or anyone who reaches this server could run it: set source.webhook.key (16 to 128 characters of [A-Za-z0-9_-]) in the same write, or approve the app that sets it up",
		substrate.ErrValidation, tr.ID, pkg)
}

// shippedBy is the package that shipped trigger id while the repository does
// not own it: the first builtin or published package whose hand
// (`bundle:<authority>:<package>`) wrote the trigger, at its install or an
// upgrade. "" when none did. The history keeps every hand that ever wrote
// the id, a compaction's state entries included (recordHands), so deleting
// the shipped trigger and writing it again by hand does not make it the
// owner's: the next upgrade would write the shipped one over it anyway.
func shippedBy(ctx context.Context, q dbx, reg *vocabulary.Registry, id string) (string, error) {
	ref := eref{Kind: typeTrigger, ID: id}
	hands, err := recordHandsOf(ctx, q, []eref{ref})
	if err != nil {
		return "", err
	}
	actors := make([]string, 0, len(hands[ref]))
	for _, h := range hands[ref] {
		actors = append(actors, h.actor)
	}
	slices.Sort(actors)
	for _, hand := range slices.Compact(actors) {
		if pkg := publisherOf(reg, actorKeyIn(ctx, q, hand)); pkg != "" {
			return pkg, nil
		}
	}
	return "", nil
}

// publisherOf is the package a bundle hand writes for when the repository
// does not own that package, because it is builtin or published, and "" for
// any other hand. The seed's hand is the builtin core's. A package reg does
// not hold is not consulted.
func publisherOf(reg *vocabulary.Registry, hand substrate.Actor) string {
	rest, ok := strings.CutPrefix(string(substrate.CanonicalActor(hand)), substrate.BundleActorPrefix)
	authority, name, split := strings.Cut(rest, ":")
	if !ok || !split {
		return ""
	}
	pkg := vocabulary.PackageRef(authority, name)
	g, held := reg.PackageByName(pkg)
	if !held || (g.Source != vocabulary.SourceBuiltin && g.Source != vocabulary.SourcePublished) {
		return ""
	}
	return pkg
}

// Inventory by id only. A failure to report never prevents opening the
// repository or changes the checks at the door.
func (ds *dataset) reportOpenWebhooks(ctx context.Context) error {
	open, err := ds.openWebhooks(ctx)
	if err != nil {
		ds.svc.log.Warn("substrate: could not look for open webhook triggers", "repository", logSafeID(ds.info.ID))
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(open)) {
		if ds.svc.requireWebhookAuth {
			ds.svc.log.Warn("substrate: webhook blocked by SUBSTRATE_REQUIRE_WEBHOOK_AUTH, set a key or a timestamped signature or turn it off",
				"repository", logSafeID(ds.info.ID), "trigger", logSafeID(id))
			continue
		}
		ds.svc.log.Warn("substrate: a webhook trigger a package shipped is enabled with no key and no signature, so it runs for anyone who reaches the server; set its source.webhook.key or turn it off (decision 0248)",
			"repository", logSafeID(ds.info.ID), "trigger", logSafeID(id), "package", logSafeID(open[id]))
	}
	return nil
}

// A host requiring authentication reports every blocked endpoint. Other
// hosts warn only about a publisher's legacy open endpoints (decision 0248).
func (ds *dataset) openWebhooks(ctx context.Context) (map[string]string, error) {
	rows, err := ds.db.QueryContext(ctx, `SELECT id, props FROM records WHERE kind = $1 AND deleted_at IS NULL ORDER BY id`, typeTrigger)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			_ = rows.Close()
			return nil, err
		}
		var props map[string]any
		if err := json.Unmarshal(raw, &props); err != nil {
			continue
		}
		if tr, err := parseTrigger(id, props); err == nil && tr.Webhook && tr.Enabled &&
			(tr.open() || ds.svc.requireWebhookAuth && !tr.hasWebhookAuth()) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	out := map[string]string{}
	for _, id := range ids {
		if ds.svc.requireWebhookAuth {
			out[id] = ""
			continue
		}
		pkg, err := shippedBy(ctx, ds.db, ds.registry(), id)
		if err != nil {
			return nil, err
		}
		if pkg != "" {
			out[id] = pkg
		}
	}
	return out, nil
}

// logSafeText is logSafeID for PROSE: an admission error or a quarantine
// reason carries text a declaration supplied, so a control character in it
// would end the log line and start a second one. The text is repaired rather
// than discarded, because it is the whole diagnostic an operator has, and
// capped, so one stored value cannot flood the log.
func logSafeText(s string) string {
	const maxLen = 2000
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= maxLen {
			break
		}
		if r < 0x20 || r == 0x7f {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// logSafeID admits a value into a log line only when the id grammar does: a
// record id, a kind reference and a repository name are all built from the
// same charset, which admits no control character. Anything else logs as a
// fixed placeholder rather than as itself.
func logSafeID(s string) string {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "(unloggable id)"
		}
	}
	// A no-op after the loop, which already refused every control character:
	// it is the newline replacement a static scanner recognizes as the
	// log-injection sanitizer, where the loop above is only what makes the
	// value safe.
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n", ""), "\r", "")
}

// --- loading ---------------------------------------------------------------------

// loadTriggers reads every live trigger record, parsed and resolved, ordered
// by id. A row that no longer parses or resolves is carried with its error
// so callers can report it instead of silently skipping.
type loadedTrigger struct {
	*trigger
	CreatedAt time.Time
	Err       error
}

func (ds *dataset) loadTriggers(ctx context.Context) ([]loadedTrigger, error) {
	// One bundle-lifecycle read serves the whole pass: a blocked bundle's
	// callables load unresolved, so its triggers skip and cursors stand still.
	// It runs BEFORE the rows open: a read made while they hold a connection
	// needs a second one, and under a saturated shared pool every pass
	// holding one and waiting for another is the whole process stuck.
	states, err := ds.bundleStates(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := ds.db.QueryContext(ctx, `
		SELECT id, props, created_at, version FROM records
		WHERE kind = $1 AND deleted_at IS NULL ORDER BY id`, typeTrigger)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []loadedTrigger
	for rows.Next() {
		var id string
		var raw []byte
		var createdAt time.Time
		var version int64
		if err := rows.Scan(&id, &raw, &createdAt, &version); err != nil {
			return nil, err
		}
		var props map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &props); err != nil {
				out = append(out, loadedTrigger{trigger: &trigger{ID: id}, Err: err})
				continue
			}
		}
		lt := loadedTrigger{CreatedAt: createdAt.UTC()}
		t, err := parseTrigger(id, props)
		if err != nil {
			lt.trigger, lt.Err = &trigger{ID: id}, err
			out = append(out, lt)
			continue
		}
		t.Version = version
		lt.trigger = t
		if t.Record != nil && t.Record.When != "" {
			prog, err := ds.whenProgram(t.Record.When)
			if err != nil {
				lt.Err = err
				out = append(out, lt)
				continue
			}
			t.Record.program = prog
		}
		t.resolveCallable(ds.registry())
		ds.blockBundledCallable(t, states)
		out = append(out, lt)
	}
	return out, rows.Err()
}

// triggerByID loads and resolves one trigger record.
func (ds *dataset) triggerByID(ctx context.Context, id string) (*trigger, time.Time, error) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeTrigger, ID: id})
	if err != nil {
		return nil, time.Time{}, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeTrigger {
		return nil, time.Time{}, fmt.Errorf("%w: trigger %s", substrate.ErrNotFound, id)
	}
	t, err := parseTrigger(id, row.Props)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("%w: trigger %s: %w", substrate.ErrValidation, id, err)
	}
	t.Version = row.Version
	if t.Record != nil && t.Record.When != "" {
		prog, err := ds.whenProgram(t.Record.When)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("%w: trigger %s: when: %w", substrate.ErrValidation, id, err)
		}
		t.Record.program = prog
	}
	t.resolveCallable(ds.registry())
	states, err := ds.bundleStates(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	ds.blockBundledCallable(t, states)
	return t, row.CreatedAt.UTC(), nil
}

// --- the compiled-guard cache ----------------------------------------------------

// whenPrograms caches compiled `when:` guards by source text, per dataset:
// triggers re-parse every dispatcher pass, and CEL compilation is the only
// expensive part. Bounded by eviction-on-size — guard sources are small and
// few, this is belt and braces.
type whenCache struct {
	mu       sync.Mutex
	programs map[string]cel.Program
}

const whenCacheMax = 512

func (ds *dataset) whenProgram(src string) (cel.Program, error) {
	c := &ds.whens
	c.mu.Lock()
	if p, ok := c.programs[src]; ok {
		c.mu.Unlock()
		return p, nil
	}
	c.mu.Unlock()
	p, err := vocabulary.CompileWhen(src)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.programs == nil || len(c.programs) >= whenCacheMax {
		c.programs = map[string]cel.Program{}
	}
	c.programs[src] = p
	c.mu.Unlock()
	return p, nil
}

// --- bookkeeping hooks (the write path calls these) ------------------------------

// initTriggerBookkeeping runs inside the transaction that creates (or
// restores) a trigger row: the cursor initializes AT the creation's own
// changelog seq — the trigger reacts to what happens next, and a write
// between creation and the first dispatch is never skipped — and a schedule
// source's fire state initializes at now, so the first fire is the next
// occurrence. A record source that declares `fromStart` initializes its
// cursor at 0 instead, the position a replay from 0 sets, so an adapter
// imported after the rows it reads were written converts them without a
// hand. Both are ledger effects on a delivery entry of their own, so a
// restore brings the trigger back at the position it started from.
func (t *txn) initTriggerBookkeeping(id string, props map[string]any) error {
	seq := t.maxSeq
	src, _ := props["source"].(map[string]any)
	if rec, _ := src["record"].(map[string]any); rec != nil && rec["fromStart"] == true {
		seq = 0
	}
	if err := t.setCursorTx(id, seq); err != nil {
		return err
	}
	if src != nil {
		if _, has := src["schedule"]; has {
			if err := t.setScheduleTx(id, t.now); err != nil {
				return err
			}
		}
	}
	return t.settleDelivery(id)
}

// initEditedSchedule gives a trigger an edit makes a schedule its fire state
// at the edit, as initTriggerBookkeeping gives one created with a schedule:
// the first fire is the next occurrence. Without it the next pass gives the
// fire state, or, for a trigger disabled before one ran, the repository's
// next open (ensureScheduleState), and the occurrences between the edit and
// that open would be owed by nobody. A trigger that has a fire state keeps
// it: an edit never moves one.
func (t *txn) initEditedSchedule(id string, props map[string]any) error {
	src, _ := props["source"].(map[string]any)
	if _, has := src["schedule"]; !has {
		return nil
	}
	var at time.Time
	err := t.row(`SELECT fired_at FROM trigger_schedule WHERE trigger_id = $1`, id).Scan(&at)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := t.setScheduleTx(id, t.now); err != nil {
		return err
	}
	return t.settleDelivery(id)
}

// dropTriggerBookkeeping runs inside the transaction that tombstones a
// trigger row: cursor, parked failures, fire state and any in-flight paged
// cursors die with it, as one ledger effect on a delivery entry of its own.
// A restore re-initializes at its own moment.
func (t *txn) dropTriggerBookkeeping(id string) error {
	if err := t.forgetTx(id); err != nil {
		return err
	}
	return t.settleDelivery(id)
}
