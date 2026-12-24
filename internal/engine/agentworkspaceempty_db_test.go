package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// In Auto an agent ends a draft that holds nothing without a card. Whatever
// the worker does not confirm waits for the owner, as in any other review.
func TestAnEmptyDraftClosesWithoutACardInAuto(t *testing.T) {
	overrides := func(tool string) map[string]any {
		return map[string]any{"mode": "readwrite", "toolOverrides": []any{map[string]any{"tool": tool, "approval": vocabulary.FunctionApprovalRequired}}}
	}
	for name, tc := range map[string]struct {
		review    string         // instead of auto
		app       bool           // an app sends the message
		names     map[string]any // what the agent sends, over the draft's own
		draft     map[string]any // the checkpoint, over an empty draft's
		status    map[string]any // the rest of the status
		statusErr bool           // the worker does not say how the draft is
		nothing   bool           // it has no draft
		old       bool           // it does not know idleOnly
		automatic []any          // instead of opening and running commands
		tools     []any          // instead of all of them
		policy    map[string]any // the connection's
		refuses   bool           // the worker does not close it
		answer    map[string]any // what it says to the close
		asked     int            // how often it was asked to close
		closed    bool
	}{
		"empty":                             {asked: 1, closed: true},
		"after a check":                     {draft: map[string]any{"checks": 1, "phase": "verified", "verified": true}, status: map[string]any{"checkRunning": false}, asked: 1, closed: true},
		"after a failed command":            {draft: map[string]any{"phase": "failed", "executions": 2}, asked: 1, closed: true},
		"with a claim that it is idle":      {names: map[string]any{"idleOnly": false}, asked: 1, closed: true},
		"review default":                    {review: "default"},
		"review before writes":              {review: autonomyRead},
		"review each time":                  {review: autonomyAsk},
		"an app's message":                  {app: true},
		"an edit":                           {draft: map[string]any{"edits": 1, "phase": "edited"}},
		"an edit, then a check":             {draft: map[string]any{"edits": 1, "phase": "verified"}},
		"edits unknown":                     {draft: map[string]any{"edits": nil}},
		"a pull request":                    {draft: map[string]any{"phase": "published", "pullRequest": map[string]any{"number": 7, "state": "open"}}},
		"a publication that was tried":      {draft: map[string]any{"publishAttempts": 1}},
		"a published head":                  {status: map[string]any{"publishedHead": strings.Repeat("7", 40)}},
		"something runs":                    {status: map[string]any{"checkRunning": true}},
		"another revision":                  {names: map[string]any{"revision": 3}},
		"no revision":                       {names: map[string]any{"revision": nil}},
		"another task":                      {names: map[string]any{"task": strings.Repeat("a", 32)}},
		"no draft":                          {nothing: true},
		"no answer":                         {statusErr: true},
		"a worker from before":              {old: true},
		"opening needs the owner":           {automatic: []any{"workspace_exec"}},
		"no right to read the draft":        {tools: []any{"workspace_open", "workspace_close"}},
		"policy reviews every close":        {policy: overrides("workspace_close")},
		"policy reviews every opening":      {policy: overrides("workspace_open")},
		"policy reviews the status":         {policy: overrides("workspace_status")},
		"the worker refuses":                {refuses: true, asked: 1},
		"the worker does not confirm":       {answer: map[string]any{"discarded": false}, asked: 1},
		"the worker has not finished":       {answer: map[string]any{"discarded": true, "actorCleanupPending": true}, asked: 1},
		"the worker says something unknown": {answer: map[string]any{}, asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake, _ := provisionMCPAgent(t)
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			var mu sync.Mutex
			var closes []map[string]any
			properties := map[string]any{}
			if !tc.old {
				properties["idleOnly"] = map[string]any{"type": "boolean"}
			}
			tool := func(name string, input map[string]any, run func(args map[string]any) (any, error)) mcp.Tool {
				return mcp.Tool{Name: name, Input: input, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
					var args map[string]any
					if err := json.Unmarshal(raw, &args); err != nil {
						return nil, err
					}
					return run(args)
				}}
			}
			object := map[string]any{"type": "object"}
			mountTestSandbox(
				t, ds,
				tool("workspace_open", object, func(map[string]any) (any, error) {
					return map[string]any{"task": closeTestRemote, "revision": 4, "phase": "opened", "edits": 0, "expiresAt": nowUTC().Add(time.Hour)}, nil
				}),
				tool("workspace_exec", object, func(map[string]any) (any, error) { return map[string]any{}, nil }),
				tool("workspace_status", object, func(map[string]any) (any, error) {
					if tc.statusErr {
						return nil, errors.New("unavailable")
					}
					out := map[string]any{"repository": "example/kitchen"}
					maps.Copy(out, tc.status)
					if !tc.nothing {
						draft := map[string]any{"task": closeTestRemote, "revision": 4, "phase": "opened", "edits": 0}
						maps.Copy(draft, tc.draft)
						out["checkpoint"] = draft
					}
					return out, nil
				}),
				tool("workspace_close", map[string]any{"type": "object", "properties": properties}, func(args map[string]any) (any, error) {
					mu.Lock()
					defer mu.Unlock()
					closes = append(closes, args)
					if tc.refuses {
						return nil, errors.New("the draft is in use")
					}
					if tc.answer != nil {
						return tc.answer, nil
					}
					return map[string]any{"discarded": true}, nil
				}),
			)
			if tc.policy != nil {
				mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{"policy": tc.policy})
			}
			if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
				"label": "Coding", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
			}}); err != nil {
				t.Fatal(err)
			}
			tools, automatic := tc.tools, tc.automatic
			if tools == nil {
				tools = []any{"workspace_open", "workspace_exec", "workspace_status", "workspace_close"}
			}
			if automatic == nil {
				automatic = []any{"workspace_open"}
			}
			if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "coding", Properties: map[string]any{
				"provider": "demo", "agent": mcpTestPackage + "/helper", "binding": reviewedConnection(t, ds), "tools": tools, "automatic": automatic,
			}}); err != nil {
				t.Fatal(err)
			}

			args := map[string]any{"task": closeTestRemote, "revision": 4}
			maps.Copy(args, tc.names)
			in := substrate.ChatInput{Message: "End the draft", Environment: "demo", Autonomy: autonomyAuto}
			if tc.review != "" {
				in.Autonomy = tc.review
			}
			sender := ctx
			if tc.app {
				// The conversation is on Auto by its owner's choice.
				fake.script("mcp", fakeTurn{content: "Hello."})
				first, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Hello", Environment: "demo", Autonomy: autonomyAuto}, nil)
				if err != nil {
					t.Fatal(err)
				}
				token, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "client", ClientID: "https://client.example.test/app", ClientName: "client"})
				if err != nil {
					t.Fatal(err)
				}
				sender = substrate.WithPrincipal(ctx, token.ID)
				in = substrate.ChatInput{Thread: first.Thread, Message: "End the draft"}
			}
			fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_close", toolJSON(args)}}}, fakeTurn{content: "Done."})
			res, err := ds.ChatAgent(sender, substrate.ActorPerson, mcpTestPackage+"/helper", in, nil)
			if err != nil {
				t.Fatal(err)
			}

			cards := approvalsOf(t, ds, res.Thread)
			mu.Lock()
			defer mu.Unlock()
			if len(closes) != tc.asked {
				t.Fatalf("the worker was asked to close %d times, want %d", len(closes), tc.asked)
			}
			for _, got := range closes {
				if len(got) != 4 || len(got["_scope"].(string)) != 64 || got["task"] != closeTestRemote || got["revision"] != 4.0 || got["idleOnly"] != true {
					t.Errorf("the worker was asked %v", got)
				}
			}
			transcript := toolJSON(threadMessages(t, ds, res.Thread))
			history, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.closed {
				if len(cards) != 1 || propString(cards[0], "tool") != "mcp_demo_workspace_close" || len(history) != 0 {
					t.Fatalf("%d cards, %d tasks: %.900s", len(cards), len(history), transcript)
				}
				if saved, _ := cards[0].Props["arguments"].(map[string]any); saved["_scope"] != nil || toolJSON(saved) != toolJSON(args) {
					t.Fatalf("the card holds %v, want %v", saved, args)
				}
				return
			}
			if len(cards) != 0 || !strings.Contains(transcript, "discarded") {
				t.Fatalf("%d cards: %.900s", len(cards), transcript)
			}
			if len(history) != 1 || propString(history[0], "phase") != draftClosed {
				t.Fatalf("the history holds %d tasks", len(history))
			}
		})
	}
}
