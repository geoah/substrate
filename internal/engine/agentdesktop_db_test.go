package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestDesktopStop(t *testing.T) {
	for _, scenario := range []string{"owner retry and restart", "server changed", "stop denied", "agent stop", "unmanaged agent stop", "paused", "grant edited", "grant revoked"} {
		t.Run(scenario, func(t *testing.T) {
			ds, fake, _ := provisionMCPAgent(t)
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			session := rand.Text()
			expires := nowUTC().Add(10 * time.Minute)
			var starts, stops atomic.Int32
			var scope atomic.Value
			handler := func(name string) mcp.Tool {
				return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
					var args map[string]any
					if json.Unmarshal(raw, &args) != nil || len(args) != 2 {
						return nil, errors.New("unexpected worker arguments")
					}
					key, _ := args["_scope"].(string)
					if name == "desktop_start" {
						starts.Add(1)
						if args["app"] != "editor" || len(key) != 64 {
							return nil, errors.New("wrong app or missing scope")
						}
						scope.Store(key)
						return map[string]any{"app": "editor", "expiresAt": expires, "session": session}, nil
					}
					n := stops.Add(1)
					if args["session"] != session || key != scope.Load() {
						t.Error("stop was sent to the wrong session or scope")
						return nil, errors.New("wrong session or scope")
					}
					return map[string]bool{"stopped": scenario != "owner retry and restart" || n > 1}, nil
				}}
			}
			mountTestSandbox(t, ds, handler("desktop_start"), handler("desktop_stop"))
			if scenario != "unmanaged agent stop" {
				if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
					"provider": "demo", "label": "Desktop", "lifecycle": "ondemand", "enabled": true,
				}}); err != nil {
					t.Fatal(err)
				}
				if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "desktop", Properties: map[string]any{
					"binding": reviewedConnection(t, ds), "provider": "demo", "agent": mcpTestPackage + "/helper", "tools": []any{"desktop_start", "desktop_stop"},
				}}); err != nil {
					t.Fatal(err)
				}
			}
			fake.script("mcp",
				fakeTurn{calls: []fakeCall{{"mcp_demo_desktop_start", `{"app":"editor"}`}}},
				fakeTurn{content: "Waiting for approval."}, fakeTurn{content: "Started."})
			res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Open the editor"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			cards := approvalsOf(t, ds, res.Thread)
			if len(cards) != 1 || starts.Load() != 0 {
				t.Fatalf("cards %d, starts %d before approval", len(cards), starts.Load())
			}
			id := cards[0].ID
			request := substrate.PatchInput{Properties: map[string]any{propDesktopStop: desktopStopRequested}}
			patch := func(ctx context.Context, actor substrate.Actor, input substrate.PatchInput) error {
				_, err := ds.Patch(ctx, actor, vocabulary.KindLLMApproval, id, input)
				return err
			}
			if patch(ctx, substrate.ActorPerson, request) == nil {
				t.Fatal("stop accepted before approval")
			}
			if err := decideApproval(t, ds, substrate.ActorPerson, id, approvalApproved); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "desktop start", func() bool { return approvalRow(t, ds, id).States[propApprovalState] == approvalDone })
			row := approvalRow(t, ds, id)
			actual, err := time.Parse(time.RFC3339Nano, propString(row, propDesktopExpiresAt))
			if err != nil || !actual.Equal(expires) || starts.Load() != 1 {
				t.Fatalf("expiry %v, want %v after one start, got %d: %v", actual, expires, starts.Load(), err)
			}
			if patch(substrate.WithScopes(ctx, []string{vocabulary.KindLLMApproval}), substrate.ActorPerson, request) == nil ||
				patch(ctx, substrate.AgentActor("mcptest.example.dev", "mcp", "helper"), request) == nil ||
				patch(ctx, substrate.AppActor("example.test"), request) == nil ||
				patch(ctx, substrate.PersonActor("someone-else"), request) == nil {
				t.Fatal("stop accepted from a different person, agent, app or scoped token")
			}
			for _, props := range []map[string]any{
				{propDesktopStop: desktopStopped},
				{propDesktopStop: desktopStopFailed},
				{propDesktopExpiresAt: expires.Add(time.Hour).Format(time.RFC3339Nano)},
				{propDesktopStop: desktopStopRequested, "output": "another session"},
			} {
				if patch(ctx, substrate.ActorPerson, substrate.PatchInput{Properties: props}) == nil {
					t.Fatalf("owner could forge %v", props)
				}
			}
			status := func() string { return propString(approvalRow(t, ds, id), propDesktopStop) }
			switch scenario {
			case "agent stop", "unmanaged agent stop":
				ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
				if err != nil {
					t.Fatal(err)
				}
				l := &agentLoop{ds: ds, ag: ag, threadID: res.Thread, in: agentInvocation{tally: &agentTally{effects: map[string]int{}}}}
				server, stop, err := l.liveMCPTool(ctx, "demo", "desktop_stop")
				if err != nil {
					t.Fatal(err)
				}
				l.noteDesktopStop(ctx, server, "wrong")
				if status() != "" {
					t.Fatal("stopped an unrelated session")
				}
				if _, ok := l.dispatchMCPTool(ctx, &toolRun{}, stop, map[string]any{"session": session}); !ok || status() != desktopStopped || stops.Load() != 1 {
					t.Fatalf("agent stop %t, status %q, worker stops %d", ok, status(), stops.Load())
				}
			case "owner retry and restart":
				if err := patch(ctx, substrate.ActorPerson, request); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "unconfirmed stop", func() bool { return status() == desktopStopFailed })
				// Commit the owner's retry but interrupt before its callback.
				if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
					_, err := tx.patch(eref{Kind: vocabulary.KindLLMApproval, ID: id}, request)
					tx.afterCommit = nil
					return err
				}); err != nil {
					t.Fatal(err)
				}
				if err := patch(ctx, substrate.ActorPerson, request); err != nil {
					t.Fatal(err)
				}
				if err := ds.settleInterruptedApprovals(ctx); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "recovered owner stop", func() bool { return status() == desktopStopped })
				if starts.Load() != 1 || stops.Load() != 2 || patch(ctx, substrate.ActorPerson, request) == nil {
					t.Fatalf("replayed launch or stop, starts %d stops %d", starts.Load(), stops.Load())
				}
			case "paused", "grant edited", "grant revoked":
				switch scenario {
				case "paused":
					_, err = ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "demo", substrate.PatchInput{Properties: map[string]any{"enabled": false}})
				case "grant edited":
					_, err = ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "desktop", substrate.PatchInput{Properties: map[string]any{"binding": reviewedConnection(t, ds), "tools": []any{"desktop_start"}}})
				case "grant revoked":
					_, err = ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "desktop", substrate.DeleteInput{})
				}
				if err != nil {
					t.Fatal(err)
				}
				ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
				if err != nil {
					t.Fatal(err)
				}
				l := agentLoop{ds: ds, ag: ag, threadID: res.Thread}
				if _, _, err := l.liveMCPTool(ctx, "demo", "desktop_stop"); err == nil {
					t.Fatal("agent kept permission after revocation")
				}
				if err := patch(ctx, substrate.ActorPerson, request); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "owner stop after access change", func() bool { return status() == desktopStopped })
				if stops.Load() != 1 {
					t.Fatalf("worker stops = %d", stops.Load())
				}
			case "server changed", "stop denied":
				change := map[string]any{"url": "https://other.example.test/mcp"}
				if scenario == "stop denied" {
					change = map[string]any{"policy": map[string]any{"mode": "readwrite", "deniedTools": []any{"desktop_stop"}}}
				}
				mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", change)
				if err := patch(ctx, substrate.ActorPerson, request); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "failed closed after permission change", func() bool { return status() == desktopStopFailed })
				if stops.Load() != 0 {
					t.Fatal("dialed a changed or denied stop target")
				}
			}
		})
	}
}
