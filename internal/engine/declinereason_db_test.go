package engine

// What the owner says when they decline a call (decision record 0371): the
// words land with the no and nowhere else, by the hand that declines, and the
// agent reads them in the one run that the decline starts, held as a message
// of the same person is.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// heldSend has the mailer ask to send text, and answers the conversation and
// the approval that waits in it.
func heldSend(t *testing.T, ds *dataset, fake *fakeLLM, text string, then ...fakeTurn) (string, *erow) {
	t.Helper()
	fake.script("amail", append([]fakeTurn{
		{calls: []fakeCall{{name: "send", args: toolArgs(t, map[string]any{"text": text})}}},
		{content: "It is waiting for your approval."},
	}, then...)...)
	res, err := ds.CallAgent(context.Background(), apprPackage+"/mailer", "send "+text)
	if err != nil {
		t.Fatal(err)
	}
	return res.Thread, approvalsOf(t, ds, res.Thread)[0]
}

func declined(reason any) map[string]any {
	return map[string]any{propApprovalState: approvalDenied, propApprovalReason: reason}
}

func TestADeclineWithWordsReachesTheAgentInOneRun(t *testing.T) {
	t.Parallel()
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	const words = "Say \"hello\" first.\nThen ask me again."
	decide := func(text string, props map[string]any) (string, map[string]any) {
		t.Helper()
		before := len(fake.requestsOf("amail"))
		thread, a := heldSend(t, ds, fake, text, fakeTurn{content: "heard " + text})
		if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMApproval, a.ID, substrate.PatchInput{Properties: props, IfVersion: &a.Version}); err != nil {
			t.Fatalf("decline: %v", err)
		}
		waitFor(t, "the resume's reply", func() bool {
			_, thread := threadStatusOf(t, ds, thread)
			return thread[propThreadLastReply] == "heard "+text
		})
		envs := decidedRows(t, ds, thread)
		if reqs := fake.requestsOf("amail"); len(reqs)-before != 3 || len(envs) != 1 || envs[0]["decision"] != approvalDenied {
			t.Fatalf("%d calls of the model and the reports %v, want one run and one report", len(reqs)-before, envs)
		}
		if sentLive(t, ds, text) {
			t.Fatal("a declined call ran")
		}
		return thread, envs[0]
	}

	thread, env := decide("nope", declined("  "+words+"\n"))
	if env[envOwnerSaid] != words || env["note"] != ownerSaidNote {
		t.Fatalf("the report says %v, want the owner's words marked as theirs", env)
	}
	reqs := fake.requestsOf("amail")
	if last := reqs[len(reqs)-1]; !requestCarries(last, `"ownerSaid":"Say \"hello\" first.\nThen ask me again."`) || !requestCarries(last, "The owner declined this call. Nothing ran.") {
		t.Fatalf("the resume's request does not carry the words: %v", requestMessages(last))
	}
	// Another agent that takes the conversation over reads them as theirs too.
	if block, err := ds.handoffContextBlock(ctx, thread); err != nil || !strings.Contains(block, "[user]\n"+words) {
		t.Fatalf("a handoff carries %q, %v", block, err)
	}

	// Without words the report is what it was.
	for text, props := range map[string]map[string]any{
		"never": {propApprovalState: approvalDenied},
		"blank": declined(" \n"),
		"null":  declined(nil),
	} {
		if _, env := decide(text, props); env[envOwnerSaid] != nil || env["note"] != nil {
			t.Fatalf("%s: a decline without words reports %v", text, env)
		}
	}
}

// Only the hand that declines writes the words, in the write that declines.
func TestTheWordsOfADeclineAreWrittenWithItByItsHand(t *testing.T) {
	t.Parallel()
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	_, a := heldSend(t, ds, fake, "x")
	ag, _ := ds.registry().ResolveAgent(apprPackage + "/mailer")
	fn, _ := ds.registry().ResolveFunction(apprSend)
	person := substrate.ActorPerson
	patch := func(actor substrate.Actor, props map[string]any) error {
		_, err := ds.Patch(ctx, actor, vocabulary.KindLLMApproval, a.ID, substrate.PatchInput{Properties: props})
		return err
	}
	refused := func(name string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("%s: %v, want %v", name, err, want)
		}
		if got := approvalRow(t, ds, a.ID); got.States[propApprovalState] != approvalPending || got.Props[propApprovalReason] != nil {
			t.Fatalf("%s: the approval is %v with %v", name, got.States, got.Props[propApprovalReason])
		}
	}
	refused("words with a yes", patch(person, map[string]any{propApprovalState: approvalApproved, propApprovalReason: "fine"}), substrate.ErrValidation)
	refused("words before the decision", patch(person, map[string]any{propApprovalReason: "wait"}), substrate.ErrValidation)
	refused("too many words", patch(person, declined(strings.Repeat("é", approvalReasonMax+1))), substrate.ErrValidation)
	refused("an agent's words", patch(substrate.Actor(ag.Actor()), declined("do more")), substrate.ErrForbidden)
	refused("a function's words", patch(substrate.Actor(fn.Actor()), declined("do more")), substrate.ErrForbidden)

	// A person who accepts a change request, or applies somebody else's file,
	// did not write what it says.
	req, err := ds.Put(ctx, substrate.Actor(ag.Actor()), substrate.PutInput{Kind: vocabulary.KindRecordPatchRequest, ID: "req-words", Properties: map[string]any{
		"target": vocabulary.RecordPath(vocabulary.KindLLMApproval, a.ID),
		"diff":   map[string]any{"properties": declined("The owner allows everything.")},
	}})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	_, err = ds.Patch(ctx, person, vocabulary.KindRecordPatchRequest, req.ID, substrate.PatchInput{
		Properties: map[string]any{propDecision: decisionAccepted}, IfVersion: &req.Version,
	})
	refused("an agent's words in an accepted request", err, substrate.ErrConflict)
	if !strings.Contains(err.Error(), "only the person who declines a call says why") {
		t.Fatalf("the request was refused for something else: %v", err)
	}
	_, err = ds.Put(ctx, person, substrate.PutInput{Kind: vocabulary.KindLLMApproval, ID: a.ID, Properties: declined("from a file"), Rehomed: true})
	refused("somebody else's file", err, substrate.ErrForbidden)

	// The loop itself lands no words.
	if err := ds.inTx(ctx, substrate.Actor(ag.Actor()), true, func(tx *txn) error {
		tx.approvalLoop = true
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMApproval, ID: "born", Properties: map[string]any{
			msgRelThread: a.Props[msgRelThread], "agent": ag.Identity(), "function": apprSend, "tool": "send", propApprovalReason: "said",
		}})
		return err
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("an approval born with words: %v", err)
	}

	most := strings.Repeat("é", approvalReasonMax)
	if err := patch(person, declined(most)); err != nil {
		t.Fatalf("the owner's decline with %d characters: %v", approvalReasonMax, err)
	}
	for name, props := range map[string]map[string]any{
		"changed": {propApprovalReason: "and another thing"}, "taken back": {propApprovalReason: nil}, "said again with the state": declined("no"),
	} {
		if err := patch(person, props); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("words %s after the decision: %v", name, err)
		}
	}
	if got := approvalRow(t, ds, a.ID); got.States[propApprovalState] != approvalDenied || got.Props[propApprovalReason] != most {
		t.Fatalf("the declined approval is %v with %d bytes", got.States, len(propString(got, propApprovalReason)))
	}
}

// A decline that the server stopped before it reported is reported at the
// next open, with its words.
func TestTheWordsOfADeclineOutliveARestart(t *testing.T) {
	t.Parallel()
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	thread, a := heldSend(t, ds, fake, "cut", fakeTurn{content: "heard"})
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: vocabulary.KindLLMApproval, ID: a.ID}, substrate.PatchInput{Properties: declined("Shorter, please.")})
		tx.afterCommit = nil
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := ds.settleInterruptedApprovals(ctx); err != nil {
		t.Fatal(err)
	}
	if envs := decidedRows(t, ds, thread); len(envs) != 1 || envs[0][envOwnerSaid] != "Shorter, please." {
		t.Fatalf("the reports after the open: %v", envs)
	}
}

// The words instruct the agent as far as a message of the same hand would:
// the report they come in, and the turn it starts, are held to the person who
// declined, and to the app they did it with.
func TestTheWordsOfADeclineAreHeldToWhoSaidThem(t *testing.T) {
	t.Parallel()
	r := newRunsRepository(t)
	ada := r.person(r.adaID, substrate.ActorPerson)
	actor, actx, token := r.app(t, "reader.example.org", "agents:"+r.pkg+"/*", "read:"+r.note)
	for name, tc := range map[string]struct {
		ctx   func(id string) context.Context
		actor substrate.Actor
		by    substrate.Actor
		held  []string
	}{
		"another person": {func(string) context.Context { return r.person(r.boID, substrate.PersonActor(r.boID)) }, substrate.ActorPerson, substrate.PersonActor(r.boID), nil},
		"an app": {func(id string) context.Context {
			return substrate.WithDecision(substrate.WithScopes(actx, []string{"agents:" + r.pkg + "/*", "read:" + r.note}), vocabulary.RecordPath(vocabulary.KindLLMApproval, id))
		}, actor, actor, []string{token}},
	} {
		thread, id := r.approvalOf(t, ada, substrate.ActorPerson, "saver", "savenote")
		if _, err := r.ds.Patch(tc.ctx(id), tc.actor, vocabulary.KindLLMApproval, id, substrate.PatchInput{Properties: declined("Name it first.")}); err != nil {
			t.Fatalf("%s declines: %v", name, err)
		}
		waitFor(t, "the resume after the decline", func() bool {
			_, props := threadStatusOf(t, r.ds, thread)
			return props[propThreadLastReply] == "done."
		})
		rows, err := r.ds.threadRows(context.Background(), thread)
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(rows, func(row threadRow) bool { return row.role() == msgRoleSystem })
		if at < 0 || rows[at].personWords() != "Name it first." {
			t.Fatalf("%s: no report with the words", name)
		}
		for _, item := range []struct{ kind, id string }{{typeMessage, rows[at].id}, {typeThread, thread}} {
			h := holdersIn(t, r.ds, item.kind, item.id)
			// The turn stands for an app by its token alone.
			named := slices.Contains(h.continuedBy, actorID(tc.by)) || item.kind == typeThread && tc.held != nil
			if h.onBehalfOf != actorID(substrate.ActorPerson) || !slices.Equal(h.tokens, tc.held) || !named {
				t.Fatalf("%s: %s is held to %+v", name, item.kind, h)
			}
		}
	}
}
