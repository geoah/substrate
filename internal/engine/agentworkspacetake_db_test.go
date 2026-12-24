package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const takeTestHelperTask = "fedcba9876543210fedcba9876543210"

// takenDraft is a chat with Moss that has a draft, and a helper of it that
// answered and has one too.
type takenDraft struct {
	*dataset
	ctx            context.Context
	fake           *fakeLLM
	thread, helper string
	own, theirs    string // the scopes of their drafts

	mu     sync.Mutex
	taken  []map[string]any
	answer string // the worker's, an error where it starts with "!"
}

func (d *takenDraft) takes() []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.taken)
}

func (d *takenDraft) say(t *testing.T, autonomy string, turns ...fakeTurn) {
	t.Helper()
	d.fake.script(mossModel, turns...)
	in := substrate.ChatInput{Thread: d.thread, Message: "Go on", Autonomy: autonomy}
	if d.thread == "" {
		in.Environment = "demo"
	}
	res, err := d.ChatAgent(d.ctx, substrate.ActorPerson, mossID, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.thread = res.Thread
}

// asksHelper is the turns of Moss that call a helper, which works in the
// background, and wait for its answer in the same run.
func asksHelper(input string) []fakeTurn {
	return []fakeTurn{
		{calls: []fakeCall{{"helper", toolJSON(map[string]any{"input": input})}}},
		{calls: []fakeCall{{"wait", `{"jobs":["call_0"],"timeoutSeconds":120}`}}},
	}
}

func takeCall(thread string, more map[string]any) fakeTurn {
	args := map[string]any{"task": closeTestRemote, "revision": 3, "thread": thread}
	for k, v := range more {
		args[k] = v
	}
	return fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_take", toolJSON(args)}}}
}

// row is the history of a draft.
func (d *takenDraft) row(t *testing.T, scope, remote string) *erow {
	t.Helper()
	row, err := d.loadRowDB(d.ctx, eref{Kind: vocabulary.KindLLMTask, ID: workerTaskID(workerWorkspaceID(scope), remote)})
	if err != nil || row == nil {
		t.Fatalf("no history of the draft: %v", err)
	}
	return row
}

func (d *takenDraft) connection(t *testing.T) *erow {
	t.Helper()
	row, err := d.loadRowDB(d.ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil || row == nil {
		t.Fatalf("no connection: %v", err)
	}
	return row
}

func (d *takenDraft) loop(t *testing.T, agent, thread string) *agentLoop {
	t.Helper()
	ag, err := d.registry().ResolveAgent(agent)
	if err != nil {
		t.Fatal(err)
	}
	return &agentLoop{ds: d.dataset, ag: ag, threadID: thread, in: agentInvocation{root: thread, environment: "demo"}}
}

func openTakenDraft(t *testing.T) *takenDraft {
	t.Helper()
	ds, fake, _ := provisionMCPAgent(t, WithRecordSeed(true))
	d := &takenDraft{
		dataset: ds, fake: fake, ctx: substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson),
		answer: `{"task":"` + closeTestRemote + `","revision":4,"phase":"edited","expiresAt":"2031-06-13T10:00:00Z","helperTask":"` + takeTestHelperTask + `","files":["rice.txt"],"note":"Check the whole."}`,
	}
	object := map[string]any{"type": "object"}
	mountTestSandbox(t, ds,
		mcp.Tool{Name: "workspace_open", Input: object, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args struct {
				Scope string `json:"_scope"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			task := closeTestRemote
			if d.own == "" {
				d.own = args.Scope
			} else {
				d.theirs, task = args.Scope, takeTestHelperTask
			}
			return map[string]any{"task": task, "revision": 3, "phase": "opened", "expiresAt": "2031-06-13T10:00:00Z"}, nil
		}},
		mcp.Tool{Name: "workspace_edit", Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return json.RawMessage(`{"task":"` + closeTestRemote + `","revision":4}`), nil
		}},
		mcp.Tool{Name: "workspace_take", Input: object, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args map[string]any
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			d.taken = append(d.taken, args)
			if refusal, ok := strings.CutPrefix(d.answer, "!"); ok {
				return nil, errors.New(refusal)
			}
			return json.RawMessage(d.answer), nil
		}},
	)
	put := func(kind, id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(d.ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	put(typeProvider, "anthropic", map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "demo"})
	put(vocabulary.KindLLMEnvironment, "demo", map[string]any{"label": "Recipes", "provider": "demo", "enabled": true, "lifecycle": "ondemand"})
	for id, agent := range map[string]string{"moss": mossID, "helper": helperAgent} {
		put(vocabulary.KindLLMGrant, id, map[string]any{
			"provider": "demo", "agent": agent, "binding": reviewedConnection(t, ds),
			"tools": []any{"workspace_open", "workspace_edit", "workspace_take"}, "automatic": []any{"workspace_open"},
		})
	}
	open := fakeCall{"mcp_demo_workspace_open", `{"goal":"Cook rice"}`}
	fake.script("claude-sonnet-5-5", fakeTurn{calls: []fakeCall{open}}, fakeTurn{content: "Rice is written."})
	d.say(t, "auto", slices.Concat([]fakeTurn{{calls: []fakeCall{open}}}, asksHelper("Write the rice"), []fakeTurn{{content: "Ready."}})...)
	threads, err := ds.liveRowsOf(d.ctx, typeThread)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range threads {
		if propRefID(row.Props["agent"]) == helperAgent {
			d.helper = row.ID
		}
	}
	if d.helper == "" || d.own == "" || d.theirs == "" || d.own == d.theirs {
		t.Fatalf("helper %q with draft %.8s beside %.8s", d.helper, d.theirs, d.own)
	}
	return d
}

func TestMossTakesTheDraftOfItsHelper(t *testing.T) {
	t.Parallel()
	for _, autonomy := range []string{"default", autonomyAuto} {
		t.Run(autonomy, func(t *testing.T) {
			t.Parallel()
			d := openTakenDraft(t)
			d.say(t, autonomy, takeCall(d.helper, nil), fakeTurn{content: "Taken."})
			takes := d.takes()
			if len(takes) != 1 || len(approvalsOf(t, d.dataset, d.thread)) != 0 {
				t.Fatalf("the worker got %v, with %d cards: %.1500s", takes, len(approvalsOf(t, d.dataset, d.thread)), toolJSON(threadMessages(t, d.dataset, d.thread)))
			}
			// Neither the thread nor anything else but these four.
			if got := takes[0]; len(got) != 4 || got["_scope"] != d.own || got["_from"] != d.theirs || got["task"] != closeTestRemote || got["revision"] != 3.0 {
				t.Errorf("the worker got %v", got)
			}
			if own := d.row(t, d.own, closeTestRemote); propString(own, "phase") != "edited" || intFrom(own.Props["revision"]) != 4 {
				t.Errorf("the draft's history says %v", own.Props)
			}
			if theirs := d.row(t, d.theirs, takeTestHelperTask); propString(theirs, "phase") != draftClosed {
				t.Errorf("the helper's draft did not end in the history: %v", theirs.Props)
			}
			// The shipped helper declares its tools, and this is none of them.
			for _, req := range d.fake.requestsOf("claude-sonnet-5-5") {
				if slices.Contains(toolNamesSent(t, req), "mcp_demo_workspace_take") {
					t.Error("a helper is offered to take a draft")
				}
			}
		})
	}
}

// A take waits for the owner where an edit does.
func TestATakeIsReviewedAsAnEditIs(t *testing.T) {
	t.Parallel()
	for _, autonomy := range []string{autonomyAsk, autonomyRead} {
		t.Run(autonomy, func(t *testing.T) {
			t.Parallel()
			d := openTakenDraft(t)
			edit := fakeCall{"mcp_demo_workspace_edit", `{"task":"` + closeTestRemote + `","revision":3,"path":"a.txt","content":"a"}`}
			d.say(t, autonomy, fakeTurn{calls: append(takeCall(d.helper, nil).calls, edit)}, fakeTurn{content: "They wait."}, fakeTurn{content: "Done."}, fakeTurn{content: "Done."})
			cards := approvalsOf(t, d.dataset, d.thread)
			if len(cards) != 2 || len(d.takes()) != 0 {
				t.Fatalf("%d cards, and the worker got %v", len(cards), d.takes())
			}
			for _, card := range cards {
				if propString(card, "tool") != "mcp_demo_workspace_take" {
					continue
				}
				if saved := toolJSON(card.Props["arguments"]); strings.Contains(saved, d.theirs) || strings.Contains(saved, d.own) || !strings.Contains(saved, d.helper) {
					t.Errorf("the card holds %s", saved)
				}
				if err := decideApproval(t, d.dataset, substrate.ActorPerson, card.ID, approvalApproved); err != nil {
					t.Fatal(err)
				}
			}
			waitFor(t, "the approved take", func() bool { return len(d.takes()) == 1 })
			if got := d.takes()[0]; got["_scope"] != d.own || got["_from"] != d.theirs || got["thread"] != nil {
				t.Errorf("the worker got %v", got)
			}
		})
	}
	d := openTakenDraft(t)
	d.say(t, autonomyPlan, fakeTurn{content: "A plan."})
	reqs := d.fake.requestsOf(mossModel)
	if names := toolNamesSent(t, reqs[len(reqs)-1]); slices.Contains(names, "mcp_demo_workspace_take") {
		t.Errorf("a run that only plans is offered %v", names)
	}
}

// The engine alone says whose draft it is. Everything a model can name beside
// its own helper's thread is refused before the worker hears of it.
func TestOnlyTheDraftOfItsOwnHelperIsTaken(t *testing.T) {
	t.Parallel()
	d := openTakenDraft(t)
	row, moss := d.connection(t), d.loop(t, mossID, d.thread)
	args := func(l *agentLoop, thread any) (map[string]any, error) {
		return l.workerArgs(d.ctx, row, workspaceTake, map[string]any{"task": closeTestRemote, "revision": 3, "thread": thread})
	}
	if got, err := args(moss, d.helper); err != nil || got["_from"] != d.theirs || got["_scope"] != d.own {
		t.Fatalf("its own helper: %v, %v", got, err)
	}
	refused := func(name, says string, l *agentLoop, thread any) {
		t.Helper()
		if got, err := args(l, thread); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, %v; want %q", name, got, err, says)
		}
	}

	// A helper of another conversation, of the same person in the same sandbox.
	first := d.thread
	d.thread = ""
	d.fake.script("claude-sonnet-5-5", fakeTurn{content: "Done."})
	d.say(t, "auto", append(asksHelper("Write the soup"), fakeTurn{content: "Ready."})...)
	refused("another conversation's helper", "not opened from this conversation", d.loop(t, mossID, d.thread), d.helper)
	d.thread = first
	// A reviewer it called has no draft but this one.
	d.fake.script("claude-sonnet-5-5", fakeTurn{content: "Fine."})
	d.say(t, "auto", fakeTurn{calls: []fakeCall{{"reviewer", `{"input":"Look at it"}`}}}, fakeTurn{content: "Ready."})
	threads, err := d.liveRowsOf(d.ctx, typeThread)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(threads, func(r *erow) bool { return propRefID(r.Props["agent"]) == reviewerAgent })
	refused("a reviewer", "only a helper has a draft", moss, threads[i].ID)

	refused("its own thread", "not opened from this conversation", moss, d.thread)
	refused("no thread", "name the thread", moss, nil)
	refused("a thread that is no text", "name the thread", moss, 7)
	refused("an unknown thread", "not opened from this conversation", moss, "nothread")
	refused("a scope", "not opened from this conversation", moss, d.theirs)
	refused("a helper that takes", "a helper works on its own draft", d.loop(t, helperAgent, d.helper), d.helper)
	refused("a reviewer that takes", "a review only reads", d.loop(t, reviewerAgent, d.thread), d.helper)

	stranger := substrate.WithOnBehalfOf(t.Context(), substrate.Actor(substrate.PersonActorPrefix+"another"))
	if _, _, err := moss.takenScope(stranger, row, map[string]any{"thread": d.helper}); err == nil || !strings.Contains(err.Error(), "for somebody else") {
		t.Errorf("another person: %v", err)
	}
	other := *row
	other.ID = "other"
	if _, _, err := moss.takenScope(d.ctx, &other, map[string]any{"thread": d.helper}); err == nil || !strings.Contains(err.Error(), "in another sandbox") {
		t.Errorf("another sandbox: %v", err)
	}

	d.runningThreads.Store(d.helper, &agentLoop{})
	refused("a helper that runs", "still running", moss, d.helper)
	d.runningThreads.Delete(d.helper)
	// Its call for the owner's decision is open, and it goes on after it.
	waits := d.jobs.follow(d.helper, d.thread, true)
	refused("a helper that waits for the owner", "waits for the owner's decision", moss, d.helper)
	d.jobs.unfollow(waits)
	set := func(props map[string]any) {
		t.Helper()
		if err := d.runRecordTx(d.ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
			_, err := tx.patch(eref{Kind: typeThread, ID: d.helper}, substrate.PatchInput{Properties: props})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(map[string]any{"status": threadRunning, "leaseUntil": nowUTC().Add(time.Hour).Format(time.RFC3339Nano)})
	refused("a helper that runs elsewhere", "still running", moss, d.helper)
	set(map[string]any{"status": threadOK})
	if _, err := args(moss, d.helper); err != nil {
		t.Errorf("a helper that has answered: %v", err)
	}

	// The model sends what only the engine may say, or names a stranger's thread.
	for name, turn := range map[string]fakeTurn{
		"supplied by the engine":            takeCall(d.helper, map[string]any{"_from": d.theirs}),
		"supplied by the engine, for it":    takeCall(d.helper, map[string]any{"_scope": d.own}),
		"not opened from this conversation": takeCall("nothread", nil),
	} {
		d.say(t, "auto", turn, fakeTurn{content: "It was refused."})
		says, _, _ := strings.Cut(name, ",")
		rows := toolRows(t, d.dataset, d.thread)
		if last := toolJSON(rows[len(rows)-1]); !strings.Contains(last, says) {
			t.Errorf("%s: %s", name, last)
		}
	}
	if takes := d.takes(); len(takes) != 0 {
		t.Errorf("the worker heard of %v", takes)
	}
	if _, err := d.Delete(d.ctx, substrate.ActorPerson, typeThread, d.helper, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	refused("a deleted thread", "not opened from this conversation", moss, d.helper)
}

// The history follows what the worker did, and nothing else.
func TestTheHistoryOfATake(t *testing.T) {
	t.Parallel()
	d := openTakenDraft(t)
	own, theirs := d.row(t, d.own, closeTestRemote).Version, d.row(t, d.theirs, takeTestHelperTask).Version
	d.answer = "!nothing was taken: rice.txt"
	d.say(t, "auto", takeCall(d.helper, nil), fakeTurn{content: "It does not fit."})
	if d.row(t, d.own, closeTestRemote).Version != own || d.row(t, d.theirs, takeTestHelperTask).Version != theirs {
		t.Error("a take that the worker refused is in the history")
	}
	// Also where the helper changed nothing, or the first answer was lost.
	d.answer = `{"task":"` + closeTestRemote + `","revision":3,"phase":"opened","helperTask":"` + takeTestHelperTask + `","files":[]}`
	for range 2 {
		d.say(t, "auto", takeCall(d.helper, nil), fakeTurn{content: "Nothing to take."})
		if d.row(t, d.own, closeTestRemote).Version != own {
			t.Error("a take without a change is in the draft's history")
		}
		if row := d.row(t, d.theirs, takeTestHelperTask); propString(row, "phase") != draftClosed || row.Version != theirs+1 {
			t.Errorf("the helper's draft is %v", row.Props)
		}
	}
	if len(d.takes()) != 3 {
		t.Errorf("the worker got %v", d.takes())
	}
}
