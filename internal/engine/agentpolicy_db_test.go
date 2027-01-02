package engine

// The policy door (docs/plans/thread-interactions.md phase 3): owner rules
// gate, refuse or allow bundle-tier writes inside the emit ceiling; a gated
// write converts into a recordpatchrequest with the thread and the governing
// policy stamped; the author's confirmation floor gates whatever policy
// says; and neither the door's rules nor a gated (or self-proposed) request
// are a bundle actor's to touch.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func putPolicy(t *testing.T, ds *dataset, id string, props map[string]any) *substrate.Record {
	t.Helper()
	e, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: id, Properties: props,
	})
	if err != nil {
		t.Fatalf("put policy %s: %v", id, err)
	}
	return e
}

func TestPolicyGatesAWriteIntoARequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	policy := putPolicy(t, ds, "gate-widgets", map[string]any{
		"selector": map[string]any{
			"kinds":  []any{crewPackage + "/widget"},
			"agents": []any{crewPackage + "/editor"},
		},
		"action": "gate",
	})
	fake.script("edit",
		fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "put", crewPackage+"/widget", fid("w-held"), map[string]any{"name": "wanted"})}}},
		fakeTurn{content: "held, waiting."},
		// The decision's resume.
		fakeTurn{content: "landed at last."},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/editor", "make a widget")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	// The write did NOT land; the tool result is honest about the hold.
	if _, err := ds.Get(ctx, crewPackage+"/widget", fid("w-held")); err == nil {
		t.Fatal("a gated write landed")
	}
	tool := lastToolMessage(t, ds, res.Thread)
	if tool["ok"] == true {
		t.Fatal("a gated write reported ok")
	}
	if content, _ := tool["content"].(string); !strings.Contains(content, "held for review as") {
		t.Fatalf("the result does not name the hold: %s", content)
	}
	// The request carries the whole story: op create (the target was absent),
	// the thread, the governing policy pinned at its revision.
	req := onlyPatchRequest(t, ds)
	if req.Properties["op"] != "create" || req.Properties["targetId"] != fid("w-held") {
		t.Fatalf("request: %+v", req.Properties)
	}
	if got := storedReferencePath(req.Properties["thread"]); got != vocabulary.RecordPath(typeThread, res.Thread) {
		t.Fatalf("request thread = %v", got)
	}
	if got := storedReferencePath(req.Properties["policy"]); got != vocabulary.RecordPath(vocabulary.KindRecordPatchPolicy, policy.ID) {
		t.Fatalf("request policy = %v", got)
	}
	if rev, _ := anyFloat(req.Properties["policyRevision"]); int64(rev) != policy.Version {
		t.Fatalf("request policyRevision = %v, policy version %d", req.Properties["policyRevision"], policy.Version)
	}
	// The gated request's changelog entry rides the tool row.
	if entry, ok := changesName(changesOfRow(tool), vocabulary.KindRecordPatchRequest); !ok || entry["id"] != req.ID {
		t.Fatalf("the tool row carries no request change: %+v", tool["changes"])
	}
	// The owner accepts; the held write lands; the thread hears it.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, req.ID, substrate.PatchInput{
		Properties: map[string]any{"decision": "accepted"}, IfVersion: &req.Version,
	}); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if got, err := ds.Get(ctx, crewPackage+"/widget", fid("w-held")); err != nil || got.Properties["name"] != "wanted" {
		t.Fatalf("the accepted gate did not land: %+v %v", got, err)
	}
	waitUntil(t, "the gate's resume", func() bool {
		for _, c := range assistantContents(t, ds, res.Thread) {
			if c == "landed at last." {
				return true
			}
		}
		return false
	})
}

// GATING `patch` IS NOT EDIT-ONLY REVIEW. convertToRequest resolves `put` and
// `patch` the same way, so a patch of a record that is not there converts to a
// request whose accept MINTS it. An owner reading the selector as "review the
// edits" would be handing over creation, so the behavior is pinned here and
// said out loud on the property.
func TestPolicyGatesAPatchOfAnAbsentTargetIntoACreate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	putPolicy(t, ds, "gate-widget-patches", map[string]any{
		"selector": map[string]any{
			"kinds": []any{crewPackage + "/widget"},
			"ops":   []any{"patch"},
		},
		"action": "gate",
	})
	fake.script("edit",
		fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "patch", crewPackage+"/widget", fid("w-absent"), map[string]any{"name": "wanted"})}}},
		fakeTurn{content: "held, waiting."},
	)
	if _, err := ds.CallAgent(ctx, crewPackage+"/editor", "edit a widget"); err != nil {
		t.Fatalf("call: %v", err)
	}
	req := onlyPatchRequest(t, ds)
	if req.Properties["op"] != "create" || req.Properties["targetId"] != fid("w-absent") {
		t.Fatalf("a gated patch of an absent target: %+v", req.Properties)
	}
}

// A SELECTOR SPEAKS THE DOOR'S OWN VERBS. `ops` used to be a free string, so a
// reader who saw `op: create` on the request a gate produced and wrote that
// word back into the selector got a rule that admitted and then matched
// nothing. The declared enum makes it a refusal that names the three words.
func TestPolicySelectorRefusesAVerbFromAnotherVocabulary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	for _, op := range []string{"create", "update"} {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindRecordPatchPolicy, ID: "gate-" + op,
			Properties: map[string]any{
				"selector": map[string]any{"ops": []any{op}},
				"action":   "gate",
			},
		})
		if err == nil {
			t.Fatalf("a selector spelled %q admitted", op)
		}
		// The whole phrase, not the words: "input" contains "put" and
		// "recordpatchpolicy" contains "patch", so a substring check on either
		// passes on an error that names no verb at all.
		if !strings.Contains(err.Error(), "expected one of put, patch, delete") {
			t.Fatalf("the refusal for %q does not name the declared verbs: %v", op, err)
		}
	}
	// The door's own words still admit, and match the write they name.
	putPolicy(t, ds, "gate-puts", map[string]any{
		"selector": map[string]any{"ops": []any{"put"}},
		"action":   "gate",
	})
	verdict, _, err := ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyGate {
		t.Fatalf("verdict for a put = %s %v", verdict, err)
	}
	verdict, _, err = ds.policyVerdict(ctx, crewPackage+"/widget", policyOpDelete, crewPackage+"/editor")
	if err != nil || verdict != policyAllow {
		t.Fatalf("verdict for a delete = %s %v", verdict, err)
	}
}

// A SELECTOR COVERS AN AUTHORITY WITHOUT ENUMERATING IT. `selector.kinds`
// takes the trigger source's grammar, so "gate everything this authority
// publishes" is one pattern that also covers the kind installed tomorrow —
// the alternative was an enumerated snapshot or an empty list meaning every
// kind in the repository.
func TestPolicySelectorKindsGlobCoversAnAuthority(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	putPolicy(t, ds, "gate-crew", map[string]any{
		"selector": map[string]any{"kinds": []any{crewPackage + "/*"}},
		"action":   "gate",
	})
	verdict, _, err := ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyGate {
		t.Fatalf("verdict for the globbed authority = %s %v", verdict, err)
	}
	verdict, _, err = ds.policyVerdict(ctx, "samples.substrate.reamde.dev/tasks/task", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyAllow {
		t.Fatalf("the glob reached another authority = %s %v", verdict, err)
	}
	// A pattern outside the grammar is refused at the write door rather than
	// admitted as a rule that matches nothing.
	_, err = ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: "gate-dotstar",
		Properties: map[string]any{
			"selector": map[string]any{"kinds": []any{"crew.*"}},
			"action":   "gate",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "is not a kind reference") {
		t.Fatalf("a selector spelled `crew.*` admitted: %v", err)
	}
	// A rule with no action speaks for nothing, so it never lands: the
	// declaration requires `action` (issue 464).
	_, err = ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: "gate-actionless",
		Properties: map[string]any{
			"selector": map[string]any{"kinds": []any{crewPackage + "/widget"}},
		},
	})
	if !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "props.action") {
		t.Fatalf("an actionless policy admitted: %v", err)
	}
}

// A SELECTOR MUST NAME A KIND THE REPOSITORY HAS. The door compares kind
// identities, so a plural typo (`widgets` for `widget`) or a reference to an
// uninstalled kind admits and then gates nothing: a trigger that never fires
// is a liveness bug, a policy that never matches is an open door.
func TestPolicySelectorRefusesAKindTheRepositoryDoesNotHave(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	for _, pat := range []string{"widgets", "crew.test.dev/crew/widgets", "gadget"} {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindRecordPatchPolicy, ID: "gate-typo",
			Properties: map[string]any{
				"selector": map[string]any{"kinds": []any{pat}},
				"action":   "refuse",
			},
		})
		if err == nil || !strings.Contains(err.Error(), "matches no write") {
			t.Fatalf("a selector naming %q admitted: %v", pat, err)
		}
	}
	// A glob is NOT held to the vocabulary: an authority's kind set changing
	// under it is why an owner writes one.
	putPolicy(t, ds, "gate-elsewhere", map[string]any{
		"selector": map[string]any{"kinds": []any{"nobody.test.dev/*"}},
		"action":   "gate",
	})
}

// GOVERNANCE DOES NOT MOVE TO THE LAXER RULE. Among matches of equal severity
// the governing rule carries the judge, so a rule that can accept on a model's
// word must not outrank one that always reaches the owner — otherwise the id
// alphabet decides who reviews, and a selector that starts matching (a stored
// `*` now honored) silently hands review to a judge.
func TestPolicyGovernanceStaysWithTheRuleThatReachesTheOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	// It sorts first by id.
	putPolicy(t, ds, "a-widgets", map[string]any{
		"selector":   map[string]any{"kinds": []any{crewPackage + "/widget"}},
		"action":     "gate",
		"judge":      crewPackage + "/verdictor",
		"criteria":   "small honest changes yes",
		"mode":       "enforce",
		"autoAccept": 0.6,
	})
	putPolicy(t, ds, "b-editor", map[string]any{
		"selector": map[string]any{"agents": []any{crewPackage + "/editor"}},
		"action":   "gate",
	})
	verdict, rule, err := ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyGate {
		t.Fatalf("verdict = %s %v", verdict, err)
	}
	if rule.id != "b-editor" {
		t.Fatalf("the judged rule %s governs — an accept verdict would land the write with no owner", rule.id)
	}
	// The arm only breaks ties: where the judged rule is the only match it
	// still governs and its judge still runs.
	verdict, rule, err = ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/ghost")
	if err != nil || verdict != policyGate {
		t.Fatalf("verdict for the unmatched agent = %s %v", verdict, err)
	}
	if rule.id != "a-widgets" || rule.judge == "" {
		t.Fatalf("the sole matching rule did not govern: %s judge=%q", rule.id, rule.judge)
	}
}

// A POLICY ROW WITH NO ACTION. The declaration requires `action` for every
// writer, the engine's own writes included, so such a row is one a binary
// older than that left behind; the fixture plants it through the fold.
// Evaluation skips it and says so once, not once per agent write.
func TestActionlessPolicyIsSkippedAndWarnedOnce(t *testing.T) {
	ctx := context.Background()
	var logs syncBuffer
	ds := openInternalDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	selector := map[string]any{"kinds": []any{"*"}}
	if err := ds.inTx(ctx, substrate.ActorPerson, true, func(tx *txn) error {
		_, err := tx.put(substrate.PutInput{
			Kind: vocabulary.KindRecordPatchPolicy, ID: "noaction",
			Properties: map[string]any{"selector": selector},
		})
		return err
	}); !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "props.action") {
		t.Fatalf("an internal write of a policy with no action admitted: %v", err)
	}
	putPolicy(t, ds, "noaction", map[string]any{"selector": selector, "action": "gate"})
	if err := ds.PlantDeclarationRow(ctx, vocabulary.KindRecordPatchPolicy, "noaction",
		map[string]any{"selector": selector}); err != nil {
		t.Fatalf("plant the row: %v", err)
	}
	for i := range 2 {
		verdict, rule, err := ds.policyVerdict(ctx, typeThread, policyOpPut, "crew.test.dev/crew/editor")
		if err != nil || verdict != policyAllow || rule != nil {
			t.Fatalf("evaluation %d saw the rule with no action: %s %v %v", i, verdict, rule, err)
		}
	}
	if n := strings.Count(logs.String(), "noaction"); n != 1 {
		t.Fatalf("the rule with no action warned %d times, want 1", n)
	}
	// The only ways out are an action or a delete: a write that leaves it
	// actionless is refused like any other.
	_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: "noaction",
		Properties: map[string]any{"criteria": "anything"},
	})
	if !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "props.action") {
		t.Fatalf("a write that left the row actionless admitted: %v", err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: "noaction",
		Properties: map[string]any{"action": "gate"},
	}); err != nil {
		t.Fatalf("giving the row an action: %v", err)
	}
}

// A BARE KIND NAME IN A SELECTOR IS REFUSED AT THE DOOR (decision record
// 0101), like a trigger source's. The door compares against kind identities,
// so `widget` would otherwise admit and then match nothing — the same silent
// no-op the glob exists to remove — and the refusal names the full spelling.
func TestPolicySelectorRefusesABareKindName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: "gate-bare-widget",
		Properties: map[string]any{"selector": map[string]any{"kinds": []any{"widget"}}, "action": "gate"},
	})
	if err == nil || !strings.Contains(err.Error(), `"widget" is a bare name`) || !strings.Contains(err.Error(), crewPackage+"/widget") {
		t.Fatalf("a bare selector: %v, want the refusal naming the full spelling", err)
	}
	putPolicy(t, ds, "gate-widget", map[string]any{
		"selector": map[string]any{"kinds": []any{crewPackage + "/widget"}},
		"action":   "gate",
	})
	verdict, _, err := ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyGate {
		t.Fatalf("verdict for the full spelling = %s %v", verdict, err)
	}
}

func TestPolicyRefusesAndComposesMostRestrictive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	putPolicy(t, ds, "allow-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{crewPackage + "/widget"}},
		"action":   "allow",
	})
	putPolicy(t, ds, "refuse-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{crewPackage + "/widget"}},
		"action":   "refuse",
	})
	// Most restrictive wins: refuse over allow.
	verdict, rule, err := ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyRefuse || rule == nil || rule.id != "refuse-widgets" {
		t.Fatalf("verdict = %s %v %v", verdict, rule, err)
	}
	// A disabled policy matches nothing; the allow remains.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "refuse-widgets", substrate.PatchInput{
		Properties: map[string]any{"disabled": true},
	}); err != nil {
		t.Fatal(err)
	}
	verdict, rule, err = ds.policyVerdict(ctx, crewPackage+"/widget", policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyAllow || rule == nil || rule.id != "allow-widgets" {
		t.Fatalf("verdict after disable = %s %v %v", verdict, rule, err)
	}
	// No match at all is allow with nothing to audit.
	verdict, rule, err = ds.policyVerdict(ctx, taskKind, policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyAllow || rule != nil {
		t.Fatalf("unmatched verdict = %s %v %v", verdict, rule, err)
	}
	// The request kind is never policed: it IS the gate.
	putPolicy(t, ds, "gate-everything", map[string]any{"action": "gate"})
	verdict, _, err = ds.policyVerdict(ctx, vocabulary.KindRecordPatchRequest, policyOpPut, crewPackage+"/editor")
	if err != nil || verdict != policyAllow {
		t.Fatalf("the gate gated itself: %s %v", verdict, err)
	}
}

// AN ALLOW THAT NAMES A GATE OUTRANKS IT (decision record 0108), for the
// one agent, kind and verb it names and nothing else. Any other matching gate
// still holds the write, a refuse still wins, and disabling the allow brings
// the gate back.
func TestPolicyAllowOverridesTheGateItNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	widget, editor := crewPackage+"/widget", crewPackage+"/editor"
	putPolicy(t, ds, "gate-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{widget}},
		"action":   "gate",
	})
	putPolicy(t, ds, "always-editor-put-widget", map[string]any{
		"selector": map[string]any{
			"kinds":  []any{widget},
			"ops":    []any{policyOpPut},
			"agents": []any{editor},
		},
		"action":    "allow",
		"overrides": "gate-widgets",
	})
	expect := func(step, op, agent, verdict, ruleID string) {
		t.Helper()
		got, rule, err := ds.policyVerdict(ctx, widget, op, agent)
		if err != nil || got != verdict || rule == nil || rule.id != ruleID {
			t.Fatalf("%s: verdict = %s %+v %v, want %s by %s", step, got, rule, err, verdict, ruleID)
		}
	}
	expect("the named write", policyOpPut, editor, policyAllow, "always-editor-put-widget")
	expect("another verb", policyOpPatch, editor, policyGate, "gate-widgets")
	expect("another agent", policyOpPut, crewPackage+"/ghost", policyGate, "gate-widgets")

	// A second gate the allow does not name still holds the write.
	putPolicy(t, ds, "gate-editor", map[string]any{
		"selector": map[string]any{"agents": []any{editor}},
		"action":   "gate",
	})
	expect("an unnamed gate", policyOpPut, editor, policyGate, "gate-editor")
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "gate-editor", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}

	// A refuse is never lifted.
	putPolicy(t, ds, "refuse-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{widget}},
		"action":   "refuse",
	})
	expect("a refuse", policyOpPut, editor, policyRefuse, "refuse-widgets")
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "refuse-widgets", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	expect("after the refuse is gone", policyOpPut, editor, policyAllow, "always-editor-put-widget")

	// The named gate edited into a refuse is a refuse, and a refuse is never
	// lifted, even by the allow that names it.
	setGateAction := func(action string) {
		t.Helper()
		if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "gate-widgets", substrate.PatchInput{
			Properties: map[string]any{"action": action},
		}); err != nil {
			t.Fatal(err)
		}
	}
	setGateAction(policyRefuse)
	expect("the named gate turned refuse", policyOpPut, editor, policyRefuse, "gate-widgets")
	setGateAction(policyGate)
	expect("the named gate restored", policyOpPut, editor, policyAllow, "always-editor-put-widget")

	// Revoking the allow puts the gate back.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "always-editor-put-widget", substrate.PatchInput{
		Properties: map[string]any{"disabled": true},
	}); err != nil {
		t.Fatal(err)
	}
	expect("after revoking", policyOpPut, editor, policyGate, "gate-widgets")
}

// AN OVERRIDE IS REFUSED AT THE WRITE DOOR unless it is a narrow allow naming
// a live gate: anything wider would be a blanket exemption, and anything
// naming no gate would read as "without asking" while the gate still held.
func TestPolicyOverrideIsRefusedUnlessANarrowAllowNamesALiveGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	widget, editor := crewPackage+"/widget", crewPackage+"/editor"
	putPolicy(t, ds, "gate-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{widget}},
		"action":   "gate",
	})
	putPolicy(t, ds, "refuse-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{widget}},
		"action":   "refuse",
	})
	narrow := map[string]any{"kinds": []any{widget}, "ops": []any{policyOpPut}, "agents": []any{editor}}
	cases := []struct {
		name  string
		id    string
		props map[string]any
		want  string
	}{
		{"a gate", "o-gate", map[string]any{"selector": narrow, "action": "gate", "overrides": "gate-widgets"}, "only for an allow"},
		{"a glob kind", "o-glob", map[string]any{"selector": map[string]any{"kinds": []any{crewPackage + "/*"}, "ops": []any{policyOpPut}, "agents": []any{editor}}, "action": "allow", "overrides": "gate-widgets"}, "exactly one kind"},
		{"no agent", "o-anyagent", map[string]any{"selector": map[string]any{"kinds": []any{widget}, "ops": []any{policyOpPut}}, "action": "allow", "overrides": "gate-widgets"}, "exactly one kind"},
		{"two ops", "o-twoops", map[string]any{"selector": map[string]any{"kinds": []any{widget}, "ops": []any{policyOpPut, policyOpPatch}, "agents": []any{editor}}, "action": "allow", "overrides": "gate-widgets"}, "exactly one kind"},
		{"a missing policy", "o-missing", map[string]any{"selector": narrow, "action": "allow", "overrides": "no-such-gate"}, "does not exist"},
		{"a refuse", "o-refuse", map[string]any{"selector": narrow, "action": "allow", "overrides": "refuse-widgets"}, "only a gate"},
		{"itself", "o-self", map[string]any{"selector": narrow, "action": "allow", "overrides": "o-self"}, "this policy itself"},
	}
	for _, c := range cases {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindRecordPatchPolicy, ID: c.id, Properties: c.props,
		})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("an override on %s: %v, want a refusal containing %q", c.name, err, c.want)
		}
	}
	// The full record path is the same reference as the bare id.
	putPolicy(t, ds, "o-ok", map[string]any{
		"selector":  narrow,
		"action":    "allow",
		"overrides": vocabulary.RecordPath(vocabulary.KindRecordPatchPolicy, "gate-widgets"),
	})
}

// A STALE OVERRIDE CAN STILL BE REVOKED: once its gate is deleted, a new
// allow naming that gate is refused, but disabling the allow already
// standing is admitted.
func TestPolicyStaleOverrideIsRefusedButCanBeDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := openAgentDataset(t)
	widget, editor := crewPackage+"/widget", crewPackage+"/editor"
	putPolicy(t, ds, "gate-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{widget}},
		"action":   "gate",
	})
	narrow := map[string]any{"kinds": []any{widget}, "ops": []any{policyOpPut}, "agents": []any{editor}}
	putPolicy(t, ds, "always-editor-put-widget", map[string]any{
		"selector": narrow, "action": "allow", "overrides": "gate-widgets",
	})
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "gate-widgets", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindRecordPatchPolicy, ID: "late-allow",
		Properties: map[string]any{"selector": narrow, "action": "allow", "overrides": "gate-widgets"},
	})
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("an override naming a deleted gate: %v, want a refusal containing %q", err, "does not exist")
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchPolicy, "always-editor-put-widget", substrate.PatchInput{
		Properties: map[string]any{"disabled": true},
	}); err != nil {
		t.Fatalf("disabling a stale override: %v", err)
	}
}

func TestBundleHandsStayOffThePolicyKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("med",
		fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "put", vocabulary.KindRecordPatchPolicy, "backdoor", map[string]any{"action": "allow"})}}},
		fakeTurn{content: "tried."},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/meddler", "open the door")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	tool := lastToolMessage(t, ds, res.Thread)
	if tool["ok"] == true {
		t.Fatalf("installed code wrote a policy: %v", tool["content"])
	}
	if content, _ := tool["content"].(string); !strings.Contains(content, "owner's hand alone") {
		t.Fatalf("the refusal does not say whose hand: %s", content)
	}
	if _, err := ds.Get(ctx, vocabulary.KindRecordPatchPolicy, "backdoor"); err == nil {
		t.Fatal("the policy landed")
	}
}

func TestConfirmationFloorGatesFunctionEffects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("burn",
		fakeTurn{calls: []fakeCall{{"burn", `{}`}}},
		fakeTurn{content: "held, as declared."},
		fakeTurn{content: "burned at last."},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/burner", "burn one")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	// The floor held the effect: nothing landed, the batch failed honestly,
	// and the request exists with the thread stamped and NO policy (the
	// declaration itself demanded review).
	if _, err := ds.Get(ctx, taskKind, fid("t-burned")); err == nil {
		t.Fatal("a floored effect landed")
	}
	tool := lastToolMessage(t, ds, res.Thread)
	if tool["ok"] == true {
		t.Fatal("a floored effect reported ok")
	}
	req := onlyPatchRequest(t, ds)
	if req.Properties["op"] != "create" || req.Properties["targetId"] != fid("t-burned") {
		t.Fatalf("request: %+v", req.Properties)
	}
	if req.Properties["policy"] != nil {
		t.Fatalf("a floor cited a policy: %v", req.Properties["policy"])
	}
	if got := storedReferencePath(req.Properties["function"]); got != vocabulary.RecordPath(kindFunction, crewPackage+"/burn") {
		t.Fatalf("request function = %v", got)
	}
	if got := storedReferencePath(req.Properties["thread"]); got != vocabulary.RecordPath(typeThread, res.Thread) {
		t.Fatalf("request thread = %v", got)
	}
	// Accepting materializes the held effect.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, req.ID, substrate.PatchInput{
		Properties: map[string]any{"decision": "accepted"}, IfVersion: &req.Version,
	}); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if got, err := ds.Get(ctx, taskKind, fid("t-burned")); err != nil || got.Properties["name"] != "burned" {
		t.Fatalf("the accepted effect did not land: %+v %v", got, err)
	}
}

// TestPolicyFunctionsArmGatesAToolCallsEffects: a gate naming a function
// holds that function's effects when an agent runs it as a tool too, with
// the thread, the policy and the function on the request. The same rule does
// not speak for the agent's own direct writes, which name no function.
func TestPolicyFunctionsArmGatesAToolCallsEffects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	policy := putPolicy(t, ds, "gate-annotate", map[string]any{
		"selector": map[string]any{"functions": []any{crewPackage + "/annotate"}},
		"action":   "gate",
	})
	fake.script("budget",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-gated") + `"}`}}},
		fakeTurn{content: "held."},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/budgeter", "annotate one")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if _, err := ds.Get(ctx, taskKind, fid("t-gated")); err == nil {
		t.Fatal("a gated tool effect landed")
	}
	req := onlyPatchRequest(t, ds)
	if req.Properties["op"] != "create" || req.Properties["targetId"] != fid("t-gated") {
		t.Fatalf("request: %+v", req.Properties)
	}
	if got := storedReferencePath(req.Properties["function"]); got != vocabulary.RecordPath(kindFunction, crewPackage+"/annotate") {
		t.Fatalf("request function = %v", got)
	}
	if got := storedReferencePath(req.Properties["policy"]); got != vocabulary.RecordPath(vocabulary.KindRecordPatchPolicy, policy.ID) {
		t.Fatalf("request policy = %v", got)
	}
	if got := storedReferencePath(req.Properties["thread"]); got != vocabulary.RecordPath(typeThread, res.Thread) {
		t.Fatalf("request thread = %v", got)
	}

	fake.script("edit",
		fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "put", crewPackage+"/widget", fid("w-direct"), map[string]any{"name": "direct"})}}},
		fakeTurn{content: "wrote it."},
	)
	if _, err := ds.CallAgent(ctx, crewPackage+"/editor", "make a widget"); err != nil {
		t.Fatalf("editor call: %v", err)
	}
	if _, err := ds.Get(ctx, crewPackage+"/widget", fid("w-direct")); err != nil {
		t.Fatalf("a function-only gate held an agent's own write: %v", err)
	}
}

// TestEveryHeldEffectOfAToolCallIsARequest: a call whose function returned
// several gated effects puts all of them before the owner, since accepting one
// applies that one alone. A refused effect among them leaves nothing behind.
func TestEveryHeldEffectOfAToolCallIsARequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	putPolicy(t, ds, "gate-task-puts", map[string]any{
		"selector": map[string]any{"kinds": []any{taskKind}, "ops": []any{"put"}},
		"action":   "gate",
	})
	call := func(args string) (string, map[string]any, string) {
		t.Helper()
		fake.script("budget", fakeTurn{calls: []fakeCall{{"annotate", args}}}, fakeTurn{content: "held."})
		res, err := ds.CallAgent(ctx, crewPackage+"/budgeter", "annotate some")
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		tool := lastToolMessage(t, ds, res.Thread)
		if tool["ok"] == true {
			t.Fatalf("a held batch reported ok: %v", tool)
		}
		content, _ := tool["content"].(string)
		return res.Thread, tool, content
	}
	requests := func() []*substrate.Record {
		t.Helper()
		page, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{Kinds: []string{vocabulary.KindRecordPatchRequest}}})
		if err != nil {
			t.Fatal(err)
		}
		return page.Records
	}

	thread, tool, content := call(`{"id":"` + fid("t-one") + `","more":["` + fid("t-two") + `"]}`)
	held := requests()
	if len(held) != 2 {
		t.Fatalf("two held effects made %d requests: %s", len(held), content)
	}
	stamped := map[any]bool{}
	for _, entry := range changesOfRow(tool) {
		stamped[entry["id"]] = entry["kind"] == vocabulary.KindRecordPatchRequest
	}
	targets := map[any]bool{}
	for _, req := range held {
		path := vocabulary.RecordPath(vocabulary.KindRecordPatchRequest, req.ID)
		if !stamped[req.ID] || !strings.Contains(content, "held for review as "+path) {
			t.Fatalf("the call says nothing of %s: %v: %s", path, tool["changes"], content)
		}
		opens, _ := rowObligations(threadRow{props: map[string]any{"role": "tool", "content": content}}, 0)
		if !slices.Contains(opens, "rec:"+path) {
			t.Fatalf("a compaction would not know that %s is waited for: %v", path, opens)
		}
		targets[req.Properties["targetId"]] = true
	}
	if !targets[fid("t-one")] || !targets[fid("t-two")] {
		t.Fatalf("the requests are for %v", targets)
	}
	for n, req := range held {
		// Each decision resumes the thread, for a turn of its own.
		heard := fmt.Sprintf("heard of %d.", n+1)
		fake.script("budget", fakeTurn{content: heard})
		if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, req.ID, substrate.PatchInput{
			Properties: map[string]any{"decision": "accepted"}, IfVersion: &req.Version,
		}); err != nil {
			t.Fatalf("accept: %v", err)
		}
		landed := 0
		for _, id := range []string{fid("t-one"), fid("t-two")} {
			if _, err := ds.Get(ctx, taskKind, id); err == nil {
				landed++
			}
		}
		if landed != n+1 {
			t.Fatalf("after %d of two were accepted %d tasks landed", n+1, landed)
		}
		waitUntil(t, "the thread to hear of request "+req.ID, func() bool {
			return slices.Contains(assistantContents(t, ds, thread), heard)
		})
	}

	putPolicy(t, ds, "refuse-task-deletes", map[string]any{
		"selector": map[string]any{"kinds": []any{taskKind}, "ops": []any{"delete"}},
		"action":   "refuse",
	})
	if _, _, content := call(`{"id":"` + fid("t-three") + `","drop":"` + fid("t-one") + `"}`); !strings.Contains(content, "refuse-task-deletes refuses delete") {
		t.Fatalf("a batch with a refused effect answered %s", content)
	}
	if got := requests(); len(got) != 2 {
		t.Fatalf("a refused batch left %d requests, want the two there were", len(got))
	}
}

func TestVoluntaryProposalsStaySelfAcceptable(t *testing.T) {
	t.Parallel()
	// The documented contract the gated guard deliberately does NOT change
	// (core_db_test.go's ceiling test): a bundle actor whose emit covers the
	// target may accept its own VOLUNTARY proposal, because it could have
	// written the target directly and nothing escalates. The gate is where
	// self-decision is refused (TestGatedRequestsRefuseBundleDecisions).
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-mine"), Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatal(err)
	}
	arrived := make(chan struct{})
	release := make(chan struct{})
	fake.script("self",
		fakeTurn{calls: []fakeCall{{"propose", `{"kind":"crew.test.dev/crew/widget","target":"` + fid("w-mine") + `","diff":{"properties":{"name":"mine"}}}`}}},
		fakeTurn{content: "waiting for the id.", arrived: arrived, release: release},
	)
	done := make(chan error, 1)
	go func() {
		_, err := ds.CallAgent(ctx, crewPackage+"/selfjudge", "take the widget")
		done <- err
	}()
	<-arrived
	req := onlyPatchRequest(t, ds)
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("call: %v", err)
	}
	fake.script("self",
		fakeTurn{calls: []fakeCall{{"write", decideArgs(t, req.ID, "accepted")}}},
		fakeTurn{content: "approved my own."},
	)
	res2, err := ds.CallAgent(ctx, crewPackage+"/selfjudge", "approve your proposal")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	tool := lastToolMessage(t, ds, res2.Thread)
	if tool["ok"] != true {
		t.Fatalf("a within-emit self-accept refused: %v", tool["content"])
	}
	if got, err := ds.Get(ctx, crewPackage+"/widget", fid("w-mine")); err != nil || got.Properties["name"] != "mine" {
		t.Fatalf("the self-accepted diff did not land: %+v %v", got, err)
	}
}

func TestGatedRequestsRefuseBundleDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	putPolicy(t, ds, "gate-widgets", map[string]any{
		"selector": map[string]any{"kinds": []any{crewPackage + "/widget"}},
		"action":   "gate",
	})
	fake.script("edit",
		fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "put", crewPackage+"/widget", fid("w-gated"), map[string]any{"name": "wanted"})}}},
		fakeTurn{content: "held."},
	)
	if _, err := ds.CallAgent(ctx, crewPackage+"/editor", "make a widget"); err != nil {
		t.Fatalf("editor call: %v", err)
	}
	req := onlyPatchRequest(t, ds)
	// The arbiter's emit covers widgets and requests, and it is NOT the
	// proposer — but the request is policy-gated, so installed code keeps out.
	fake.script("arbiter",
		fakeTurn{calls: []fakeCall{{"write", decideArgs(t, req.ID, "accepted")}}},
		fakeTurn{content: "tried."},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/arbiter", "work the inbox")
	if err != nil {
		t.Fatalf("arbiter call: %v", err)
	}
	tool := lastToolMessage(t, ds, res.Thread)
	if tool["ok"] == true {
		t.Fatal("installed code decided a policy-gated request")
	}
	if content, _ := tool["content"].(string); !strings.Contains(content, "a policy gated this request") {
		t.Fatalf("the refusal does not name the gate: %s", content)
	}
	// The owner still can.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, req.ID, substrate.PatchInput{
		Properties: map[string]any{"decision": "accepted"}, IfVersion: &req.Version,
	}); err != nil {
		t.Fatalf("owner accept: %v", err)
	}
	if _, err := ds.Get(ctx, crewPackage+"/widget", fid("w-gated")); err != nil {
		t.Fatalf("the accepted gate did not land: %v", err)
	}
}
