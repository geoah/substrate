package engine

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestMCPReleaseApprovalExpiryAndScope(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	var calls atomic.Int32
	var seen atomic.Value
	handler := func(name string) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var a struct {
				ExpiresAt string `json:"expiresAt"`
				Scope     string `json:"_scope"`
			}
			if name != "release_deploy" || json.Unmarshal(raw, &a) != nil || len(a.Scope) != 64 {
				t.Errorf("unexpected call to %s or missing worker scope", name)
			}
			seen.Store(a.ExpiresAt)
			calls.Add(1)
			return map[string]string{"phase": "deployed"}, nil
		}}
	}
	mountTestSandbox(t, ds, handler("release_status"), handler("release_deploy"), handler("release_rollback"))
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_release_deploy", `{"expiresAt":"2099-01-01T00:00:00Z"}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_release_deploy", `{"task":"example","artifact":"verified"}`}}},
		fakeTurn{content: "Review the release."}, fakeTurn{content: "Deployment verified."})
	start := time.Now()
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Deploy this build"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 || calls.Load() != 0 {
		t.Fatalf("cards %d calls %d", len(cards), calls.Load())
	}
	if !voiceScriptApproval(cards[0].Props) {
		t.Fatal("release was not marked as a sandbox approval")
	}
	args, _ := cards[0].Props["arguments"].(map[string]any)
	expiry, _ := args["expiresAt"].(string)
	at, err := time.Parse(time.RFC3339, expiry)
	if err != nil || at.Before(start.Add(9*time.Minute)) || at.After(time.Now().Add(10*time.Minute)) || args["artifact"] != "verified" || args["_scope"] != nil {
		t.Fatalf("bad approval arguments %+v", args)
	}
	for _, actor := range []substrate.Actor{substrate.PersonActor("someone-else"), substrate.AppActor("example.test")} {
		if err := decideApproval(t, ds, actor, cards[0].ID, approvalApproved); err == nil {
			t.Fatalf("accepted release approval from %v", actor)
		}
	}
	scoped := substrate.WithScopes(ctx, []string{vocabulary.KindLLMApproval})
	if _, err := ds.Patch(scoped, substrate.ActorPerson, vocabulary.KindLLMApproval, cards[0].ID, substrate.PatchInput{Properties: map[string]any{propApprovalState: approvalApproved}}); err == nil {
		t.Fatal("scoped approval accepted")
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "deployment", func() bool { return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalDone })
	if calls.Load() != 1 || seen.Load() != expiry {
		t.Fatal("settling an approval must preserve the original expiry")
	}
}
