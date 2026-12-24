package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func patchKitchen(t *testing.T, ds *dataset, props map[string]any) {
	t.Helper()
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", props)
}

// The owner ends a draft that its conversation cannot reach any more, and
// nobody else does.
func TestTheOwnerEndsADraftOfAChangedMachine(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*testing.T, *dataset, *testMachine)
		away   bool
	}{
		"nothing changed": {func(*testing.T, *dataset, *testMachine) {}, false},
		"another host key": {func(t *testing.T, ds *dataset, _ *testMachine) {
			overSSH(t, ds, map[string]any{"hostKey": testHostKey("n")})
		}, false},
		"another runtime": {func(t *testing.T, ds *dataset, _ *testMachine) {
			patchKitchen(t, ds, map[string]any{"runtime": "docker"})
		}, false},
		"another user": {func(t *testing.T, ds *dataset, _ *testMachine) { overSSH(t, ds, map[string]any{"user": "other"}) }, false},
		"away": {func(t *testing.T, ds *dataset, m *testMachine) {
			m.away.Store(true)
			_ = m.last.Load().Close()
			waitMachine(t, ds, machineError)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var closes atomic.Int32
			tool := func(name string, properties, answer map[string]any) mcp.Tool {
				return mcp.Tool{Name: name, Input: map[string]any{"type": "object", "properties": properties}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
					if name == "workspace_close" {
						closes.Add(1)
					}
					return answer, nil
				}}
			}
			ds, fake, m := connectedKitchen(t, nil,
				tool("workspace_open", nil, map[string]any{"task": closeTestRemote, "revision": 3, "phase": "opened", "evidence": "saved"}),
				tool("workspace_status", nil, map[string]any{}),
				tool("workspace_close", map[string]any{"idleOnly": map[string]any{"type": "boolean"}}, map[string]any{"discarded": true}))
			grantKitchen(t, ds, []any{"workspace_open", "workspace_status"}, []any{"workspace_open"})
			fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_open", `{"goal":"More salt","repository":"example/recipes","base":"main","sourceDirectory":"."}`}}}, fakeTurn{content: "Opened."})
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Soup", Environment: "kitchen", Autonomy: "auto"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			tasks, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
			if err != nil || len(tasks) != 1 {
				t.Fatalf("%d drafts, %v: %v", len(tasks), err, threadMessages(t, ds, res.Thread))
			}
			tc.change(t, ds, m)
			if !tc.away {
				waitFor(t, "the machine", func() bool { _, err := ds.machineLink(ctx, "kitchen"); return err == nil })
			}
			draft := machineRow(t, ds, vocabulary.KindLLMTask, tasks[0].ID)
			if err := ds.CloseAgentWorkspace(ctx, substrate.AgentActor("example.test", "sample", "helper"), draft.ID, draft.Version); !errors.Is(err, substrate.ErrForbidden) {
				t.Errorf("an agent ended the draft: %v", err)
			}
			err = ds.CloseAgentWorkspace(ctx, substrate.ActorPerson, draft.ID, draft.Version)
			phase := propString(machineRow(t, ds, vocabulary.KindLLMTask, draft.ID), "phase")
			if tc.away {
				if !errors.Is(err, substrate.ErrUnavailable) || !strings.Contains(err.Error(), `"Builder" is not connected`) || phase != "opened" {
					t.Fatalf("closed on a machine that is away: %v, %s", err, phase)
				}
				return
			}
			if err != nil || phase != draftClosed || closes.Load() != 1 {
				t.Fatalf("%v, %s, %d calls", err, phase, closes.Load())
			}
		})
	}
}

// A conversation that its environment left behind is told once, and goes on
// after a change back.
func TestAConversationLeftBehindIsSettledOnce(t *testing.T) {
	ds, fake, _ := connectedKitchen(t, nil)
	grantKitchen(t, ds, []any{"run_script"}, []any{})
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", soupCommand}}}, fakeTurn{content: "Waiting."})
	thread := inKitchen(t, ds, "").Thread
	patchKitchen(t, ds, map[string]any{"runtime": "docker"})
	failedCard(t, ds, oneCard(t, ds, thread))
	waitFor(t, "the conversation to end", func() bool {
		row := machineRow(t, ds, typeThread, thread)
		return propString(row, "status") == threadError && strings.Contains(propString(row, "reason"), `where commands of the environment "Kitchen" run was changed`)
	})
	ended := machineRow(t, ds, typeThread, thread)
	if n, err := ds.SweepResolutions(t.Context()); err != nil || n != 0 {
		t.Errorf("the sweep started %d runs, %v", n, err)
	}
	if again := machineRow(t, ds, typeThread, thread); again.Version != ended.Version {
		t.Error("the conversation was tried again")
	}

	patchKitchen(t, ds, map[string]any{"runtime": "host"})
	waitFor(t, "its tools", func() bool {
		return matchesWorker(machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"), machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"))
	})
	fake.script("mcp", fakeTurn{content: "It did not run."})
	if res := inKitchen(t, ds, thread); res.Status != threadOK {
		t.Fatalf("after a change back: %+v", res)
	}
	reqs := fake.requestsOf("mcp")
	if sent := toolJSON(reqs[len(reqs)-1]); !strings.Contains(sent, eventApprovalDecided) {
		t.Error("the run after the change back was not told of the decision")
	}
}
