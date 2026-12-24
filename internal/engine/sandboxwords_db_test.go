package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A machine asks for a new check once the commands or the tools of an
// environment are others, and its drafts' records say the same at once.
func TestOtherSettingsTakeAPassedCheckBack(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	putMachineRecords(t, ds)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMCodeRepository, ID: "same", Properties: map[string]any{
		"label": "The same recipes", "repository": "example/recipes", "base": "main", "directory": ".", "checkCommand": "make other",
	}})
	for _, id := range []string{"kitchen", "pantry"} {
		mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: id, Properties: onBuilder(nil)})
	}
	patchKitchen(t, ds, map[string]any{"runtime": "docker"})
	phase := func(draft string) string {
		return propString(machineRow(t, ds, vocabulary.KindLLMTask, draft), "phase")
	}
	repository := func(props map[string]any) func() error {
		return func() error { return patchAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes", props) }
	}
	environment := func(props map[string]any) func() error {
		return func() error { return patchAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen", props) }
	}
	for _, c := range []struct {
		name        string
		change      func() error
		draft, next string // in the kitchen, and in the pantry
	}{
		{"a label", repository(map[string]any{"label": "Old recipes"}), "checked", "checked"},
		{"guidance", repository(map[string]any{"instructions": "Be brief."}), "checked", "checked"},
		{"a size", environment(map[string]any{"cpus": 2}), "checked", "checked"},
		{"the network", environment(map[string]any{"network": true}), "checked", "checked"},
		{"another check", repository(map[string]any{"checkCommand": "make taste"}), "edited", "edited"},
		{"another setup", repository(map[string]any{"setupCommand": "make pans"}), "edited", "edited"},
		{"a start command", repository(map[string]any{"startCommand": "make oven"}), "edited", "edited"},
		{"packages", environment(map[string]any{"packages": []any{"jq"}}), "edited", "checked"},
		{"an image", environment(map[string]any{"image": "registry.example.com/tools:1"}), "edited", "checked"},
		{"another repository record", environment(map[string]any{"codeRepository": vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "same")}), "edited", "checked"},
		{"a runtime", environment(map[string]any{"runtime": "host", "image": nil}), "edited", "checked"},
	} {
		putDraft(t, ds, "soup", "kitchen", map[string]any{"phase": "checked"})
		putDraft(t, ds, "jam", "pantry", map[string]any{"phase": "checked"})
		putDraft(t, ds, "stew", "kitchen", map[string]any{"phase": "published"})
		if err := c.change(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if soup, jam := phase("soup"), phase("jam"); soup != c.draft || jam != c.next || phase("stew") != "published" {
			t.Errorf("after %s the drafts are %s and %s, not %s and %s, and the published one is %s", c.name, soup, jam, c.draft, c.next, phase("stew"))
		}
	}
}

// kitchenRun has a command that goes on in the background, and its watch.
func kitchenRun(t *testing.T) (ds *dataset, m *testMachine, thread, watch string) {
	t.Helper()
	object := map[string]any{"type": "object"}
	ds, fake, m := connectedKitchen(t, nil,
		mcp.Tool{Name: "workspace_exec", Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{"task": "soup", "revision": 2, "running": true}, nil
		}},
		mcp.Tool{Name: "workspace_status", Hints: mcp.Hints{ReadOnly: true}, Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{"checkRunning": true, "checkpoint": map[string]any{"task": "soup", "revision": 2}}, nil
		}})
	grantKitchen(t, ds, []any{"workspace_exec", "workspace_status"}, []any{"workspace_exec"})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_exec", `{"task":"soup","revision":1,"command":"make soup","background":true}`}}},
		fakeTurn{content: "It cooks."}, fakeTurn{content: "It is over."})
	res, err := ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, mcpTestPackage+"/helper",
		substrate.ChatInput{Message: "Soup, please", Environment: "kitchen", Autonomy: "auto"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	watches := activeWatchesOf(t, ds)
	if len(watches) != 1 {
		t.Fatalf("%d watches: %v", len(watches), threadMessages(t, ds, res.Thread))
	}
	return ds, m, res.Thread, watches[0].ID
}

// An environment that was removed does not come back, so nobody waits for what
// ran there. A machine that is away does.
func TestAWatchEndsWithItsEnvironment(t *testing.T) {
	t.Parallel()
	ds, m, thread, watch := kitchenRun(t)
	m.away.Store(true)
	_ = m.last.Load().Close()
	waitMachine(t, ds, machineError)
	if w := pollWatch(t, ds, watch); propString(w, "state") != watchStateActive || intFrom(w.Props["failures"]) != 1 {
		t.Fatalf("while the machine is away the watch is %v", w.Props)
	}
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	if w := pollWatch(t, ds, watch); propString(w, "state") != watchStateFailed || propString(w, "lastSummary") != "Its environment was removed" {
		t.Fatalf("without its environment the watch is %v", w.Props)
	}
	events := watchEventsOf(t, ds, thread)
	if len(events) != 1 {
		t.Fatalf("the conversation was told %v", events)
	}
	if said, _ := events[0]["error"].(string); events[0]["state"] != watchStateFailed || !strings.Contains(said, "the environment of this conversation was removed") {
		t.Errorf("the conversation was told %v", events[0])
	}
}

// Whoever waits for a run that was cut off is told what that leaves to do.
func TestARunThatWasCutOffSaysWhatToDo(t *testing.T) {
	for name, tc := range map[string]struct {
		tool      string
		gone      bool
		says, not string
	}{
		"command": {tool: "workspace_exec", says: "look at what is there before you start it again", not: "check"},
		"check":   {tool: "workspace_check", says: "It says nothing about the draft. Start it again.", not: "command"},
		"draft":   {tool: "workspace_exec", gone: true, says: "Its draft is no longer there.", not: "start it again"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := openPullWatchTest(t,
				mcp.Tool{Name: tc.tool, Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
					return map[string]any{"task": pullTestTask, "revision": 2, "running": true}, nil
				}},
				pullTool("workspace_status", func(map[string]any) (any, error) {
					if tc.gone {
						return map[string]any{"checkRunning": false}, nil
					}
					return map[string]any{"checkRunning": false, "checkpoint": map[string]any{"task": pullTestTask, "revision": 2, "phase": "interrupted"}}, nil
				}),
			)
			_, tool, err := p.loop.mcpTool(p.ctx, "demo", tc.tool, true)
			if err != nil {
				t.Fatal(err)
			}
			if out, ok := p.loop.callMCPTool(p.ctx, p.server, tool, map[string]any{"task": pullTestTask, "revision": 1, "command": "make", "background": true}); !ok {
				t.Fatal(out)
			}
			p.pollWorkspaceWatch(t.Context(), activeWatchesOf(t, p.dataset)[0].ID)
			events := watchEventsOf(t, p.dataset, p.thread)
			if len(events) != 1 {
				t.Fatalf("the conversation was told %v", events)
			}
			next, _ := events[0]["next"].(string)
			if !strings.Contains(next, "was cut off before its end") || !strings.Contains(next, tc.says) || strings.Contains(next, tc.not) {
				t.Errorf("the conversation was told %q", next)
			}
		})
	}
}

// A conversation is told which environment refused it and why. An agent that
// only names one learns nothing.
func TestARefusedEnvironmentIsNamed(t *testing.T) {
	const missing = "selected environment is unavailable"
	enabled := func(kind, id string) func(*testing.T, *dataset) {
		return func(t *testing.T, ds *dataset) { mustPatchInternal(t, ds, kind, id, map[string]any{"enabled": false}) }
	}
	for name, tc := range map[string]struct {
		change      func(*testing.T, *dataset)
		says, guess string
	}{
		"paused":         {enabled(vocabulary.KindLLMEnvironment, "kitchen"), `the environment "Kitchen" is paused. The owner can resume it on its page under Sandboxes`, missing},
		"paused machine": {enabled(vocabulary.KindLLMEnvironmentProvider, "builder"), `"Builder", where the environment "Kitchen" runs, is paused`, "the environment provider is paused"},
		"removed": {func(t *testing.T, ds *dataset) {
			if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
				t.Fatal(err)
			}
		}, "the environment of this conversation was removed", missing},
		"no grant": {func(t *testing.T, ds *dataset) {
			if err := deleteAs(t, ds, vocabulary.KindLLMGrant, "cook"); err != nil {
				t.Fatal(err)
			}
		}, `may not use the environment "Kitchen". The owner can allow it on the environment's page under Sandboxes`, "sandbox access revoked"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, _ := connectedKitchen(t, nil)
			grantKitchen(t, ds, []any{"run_script"}, []any{})
			fake.script("mcp", fakeTurn{content: "Hello."})
			thread := inKitchen(t, ds, "").Thread
			tc.change(t, ds)

			ctx, agent := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), mcpTestPackage+"/helper"
			for of, in := range map[string]substrate.ChatInput{
				"new": {Message: "Soup", Environment: "kitchen"}, "same": {Message: "More soup", Thread: thread},
			} {
				says := tc.says
				if of == "new" && name == "removed" {
					says = `there is no environment "kitchen"`
				}
				_, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil)
				if err == nil || !strings.Contains(err.Error(), says) || !errors.Is(err, substrate.ErrValidation) && !errors.Is(err, substrate.ErrForbidden) {
					t.Errorf("the %s conversation was told %v", of, err)
				}
			}
			ag, err := ds.registry().ResolveAgent(agent)
			if err != nil {
				t.Fatal(err)
			}
			l := &agentLoop{ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), model: "mcp", provider: &providerConfig{id: "mcpllm"}, in: agentInvocation{mode: agentModeChat}}
			token, _, err := ds.MintToken(t.Context(), substrate.MintTokenInput{Label: "app", ClientID: "https://app.example/client.json", Scopes: []string{"read:" + typeThread}})
			if err != nil {
				t.Fatal(err)
			}
			refused := fmt.Errorf("%w: no", substrate.ErrForbidden)
			if err := ds.namedRefusal(substrate.WithPrincipal(ctx, token.ID), agentInvocation{environment: "kitchen"}, ag, refused); !errors.Is(err, refused) || strings.Contains(err.Error(), "Kitchen") {
				t.Errorf("an app that may not read environments was told %v", err)
			}
			if _, _, err := l.admitSandbox(ctx, "kitchen", nil); err == nil || !strings.HasSuffix(err.Error(), tc.guess) || strings.Contains(err.Error(), "Kitchen") {
				t.Errorf("a guess was told %v", err)
			}
		})
	}
}

// What the owner let agents do in an environment goes with it, and does not
// come back with another one of the same id.
func TestGrantsGoWithTheirEnvironment(t *testing.T) {
	t.Parallel()
	ds, _, _ := connectedKitchen(t, nil)
	grantKitchen(t, ds, []any{"run_script"}, []any{})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "pantry", Properties: onBuilder(nil)})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "keeper", Properties: map[string]any{
		"binding":  propString(machineRow(t, ds, vocabulary.KindLLMMCPServer, "pantry"), "grantBinding"),
		"provider": "pantry", "agent": mcpTestPackage + "/helper", "tools": []any{"run_script"}, "automatic": []any{},
	}})
	live := func(id string) bool {
		row := machineRow(t, ds, vocabulary.KindLLMGrant, id)
		return row.ID != "" && row.DeletedAt == nil
	}
	if _, err := ds.Delete(t.Context(), substrate.AgentActor("example.test", "sample", "helper"), vocabulary.KindLLMEnvironment, "kitchen", substrate.DeleteInput{}); err == nil || !live("cook") {
		t.Fatalf("an agent removed an environment: %v", err)
	}
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	if live("cook") || !live("keeper") {
		t.Fatalf("the grant of the removed environment is there: %v, the other one: %v", live("cook"), live("keeper"))
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	if live("cook") {
		t.Error("another environment with the same id brought the grant back")
	}
}

// The first step of a preparation shows at once, and those after it now and then.
func TestTheFirstStepOfAPreparationDoesNotWait(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	putMachineRecords(t, ds)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	ds.machines.times.detail = time.Hour
	pass := &machineWorker{links: ds.machines, ds: ds, id: "builder", reach: machineReach(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder")), details: map[string]time.Time{}}
	for _, step := range []struct{ says, shows string }{
		{"Starting.", "Starting."}, {"The setup is running.", "The setup is running."}, {"Tidying up.", "The setup is running."},
	} {
		env := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen")
		if err := pass.noteEnvironment(t.Context(), env, machine.Status{State: machine.StatePreparing, Detail: step.says}, nil); err != nil {
			t.Fatal(err)
		}
		if got := propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"), "statusDetail"); got != step.shows {
			t.Errorf("at %q the record says %q", step.says, got)
		}
	}
}
