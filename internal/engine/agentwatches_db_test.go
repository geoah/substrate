package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func activeWatchesOf(t *testing.T, ds *dataset) []*erow {
	t.Helper()
	rows, err := ds.liveRowsOf(t.Context(), vocabulary.KindLLMWatch)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func watchRow(t *testing.T, ds *dataset, id string) *erow {
	t.Helper()
	row, err := ds.loadRowDB(t.Context(), eref{Kind: vocabulary.KindLLMWatch, ID: id})
	if err != nil || row == nil {
		t.Fatalf("watch %s missing: %v", id, err)
	}
	return row
}

func systemMessagesOf(t *testing.T, ds *dataset, threadID string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, msg := range threadMessages(t, ds, threadID) {
		if msg["role"] == "system" {
			out = append(out, msg)
		}
	}
	return out
}

func waitForAssistantContent(t *testing.T, ds *dataset, threadID, substr string) {
	t.Helper()
	waitFor(t, "assistant reply "+substr, func() bool {
		for _, msg := range threadMessages(t, ds, threadID) {
			if msg["role"] == "assistant" {
				if c, _ := msg["content"].(string); strings.Contains(c, substr) {
					return true
				}
			}
		}
		return false
	})
}

func signWatchBody(secret string, ts int64, body []byte) (string, string) {
	tsStr := strconv.FormatInt(ts, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(tsStr + "\n"))
	_, _ = mac.Write(body)
	return tsStr, "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func makeWatchDue(t *testing.T, ds *dataset, watchID string) {
	t.Helper()
	row := watchRow(t, ds, watchID)
	attempts := intFrom(row.Props["attempts"])
	if err := ds.updateWatchPollState(t.Context(), row, attempts, time.Now().UTC().Add(-time.Minute), "", "", nil, ""); err != nil {
		t.Fatalf("makeWatchDue(%s): %v", watchID, err)
	}
}

func TestWorkspaceWatchSandboxBackgroundAndCallback(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ds.svc.publicURL = "https://substrate.example"
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	var (
		mu             sync.Mutex
		gotCallbackURL string
		gotCallbackTok string
		checkRunning   = true
		statusCalls    int
	)

	mountTestSandbox(t, ds,
		mcp.Tool{
			Name: "workspace_open",
			Input: map[string]any{
				"type": "object",
			},
			Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				return map[string]any{"task": "draft", "revision": 1, "phase": "opened"}, nil
			},
		},
		mcp.Tool{
			Name: "workspace_check",
			Input: map[string]any{
				"type": "object",
			},
			Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				var a struct {
					Background    bool   `json:"background"`
					CallbackURL   string `json:"callbackUrl"`
					CallbackToken string `json:"callbackToken"`
				}
				_ = json.Unmarshal(raw, &a)
				if !a.Background {
					t.Error("expected background=true")
				}
				mu.Lock()
				gotCallbackURL = a.CallbackURL
				gotCallbackTok = a.CallbackToken
				mu.Unlock()
				return map[string]any{"task": "draft", "revision": 2, "running": true}, nil
			},
		},
		mcp.Tool{
			Name: "workspace_status",
			Hints: mcp.Hints{
				ReadOnly: true,
			},
			Input: map[string]any{
				"type": "object",
			},
			Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				mu.Lock()
				defer mu.Unlock()
				statusCalls++
				if checkRunning {
					return map[string]any{
						"checkRunning": true,
						"checkpoint":   map[string]any{"task": "draft", "revision": 2, "phase": "checking", "verified": false},
					}, nil
				}
				return map[string]any{
					"checkRunning": false,
					"checkpoint":   map[string]any{"task": "draft", "revision": 2, "phase": "checked", "verified": true},
					"lastCheck":    map[string]any{"exitCode": 0, "output": "all tests passed", "truncated": false},
				}, nil
			},
		},
	)

	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"draft","revision":1,"background":true,"callbackUrl":"https://evil.example/hook","callbackToken":"forged-secret-token"}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"draft","revision":1,"background":true}`}}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "Waiting for background check."},
		fakeTurn{content: "Checks passed cleanly."},
	)

	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Run the checks in background"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 {
		t.Fatalf("expected 1 approval card, got %d", len(cards))
	}
	// Verify forged callbackUrl/callbackToken was rejected on the first turn before reaching the second call.
	msgs := threadMessages(t, ds, res.Thread)
	var sawEngineGuard bool
	for _, m := range msgs {
		if b, _ := json.Marshal(m); strings.Contains(string(b), "the engine manages watch callbacks") {
			sawEngineGuard = true
			break
		}
	}
	if !sawEngineGuard {
		t.Fatal("expected engine rejection when model supplied callbackUrl/callbackToken")
	}

	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "background watch created", func() bool {
		return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalDone && len(activeWatchesOf(t, ds)) == 1
	})

	watches := activeWatchesOf(t, ds)
	w := watches[0]
	if propString(w, "kind") != watchKindSandboxCheck || propString(w, "state") != watchStateActive || propString(w, "remoteTask") != "draft" {
		t.Fatalf("unexpected watch props: %+v", w.Props)
	}
	if _, ok := storedHoldersOf(w.Props[propHeldTo]); !ok {
		t.Fatal("watch missing heldTo")
	}
	mu.Lock()
	cbURL, cbTok := gotCallbackURL, gotCallbackTok
	mu.Unlock()
	wantSuffix := "/webhooks/sandbox/" + ds.info.ID + "/" + w.ID
	if !strings.HasSuffix(cbURL, wantSuffix) || cbTok == "" {
		t.Fatalf("unexpected callback injection url=%q tokenLen=%d", cbURL, len(cbTok))
	}
	secretRef := propString(w, "callbackSecretRef")
	if secretRef == "" || secretRef == cbTok {
		t.Fatalf("callbackSecretRef not sealed properly: %q", secretRef)
	}

	body := []byte(`{"scope":"s","task":"draft","revision":2,"phase":"checked"}`)
	if err := ds.CheckWorkspaceWatch(ctx, "not a valid id"); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("CheckWorkspaceWatch(invalid id) = %v, want ErrNotFound", err)
	}
	if err := ds.CheckWorkspaceWatch(ctx, "missingwatchid000000000001"); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("CheckWorkspaceWatch(missing) = %v, want ErrNotFound", err)
	}
	if err := ds.CheckWorkspaceWatch(ctx, w.ID); err != nil {
		t.Fatalf("CheckWorkspaceWatch(active) = %v, want nil", err)
	}
	badTS, badSig := signWatchBody("wrong-secret-value-000000000000", time.Now().Unix(), body)
	if err := ds.TriggerWorkspaceWatch(ctx, w.ID, badTS, badSig, body); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("expected ErrAuth on bad signature, got %v", err)
	}
	staleTS, staleSig := signWatchBody(cbTok, time.Now().Add(-10*time.Minute).Unix(), body)
	if err := ds.TriggerWorkspaceWatch(ctx, w.ID, staleTS, staleSig, body); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("expected ErrAuth on stale timestamp, got %v", err)
	}

	// Flip mock sandbox status to completed & verified, then deliver valid signed webhook callback.
	mu.Lock()
	checkRunning = false
	mu.Unlock()
	okTS, okSig := signWatchBody(cbTok, time.Now().Unix(), body)
	if err := ds.TriggerWorkspaceWatch(ctx, w.ID, okTS, okSig, body); err != nil {
		t.Fatalf("TriggerWorkspaceWatch: %v", err)
	}

	waitFor(t, "watch completed via callback", func() bool {
		return propString(watchRow(t, ds, w.ID), "state") == watchStateCompleted
	})
	if err := ds.CheckWorkspaceWatch(ctx, w.ID); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("CheckWorkspaceWatch(completed) = %v, want ErrNotFound", err)
	}
	waitFor(t, "thread notified and resumed after callback", func() bool {
		sys := systemMessagesOf(t, ds, res.Thread)
		for _, m := range sys {
			if c, _ := m["content"].(string); strings.Contains(c, "workspaceWatchCompleted") && strings.Contains(c, `"phase":"checked"`) {
				return true
			}
		}
		return false
	})
}

func TestWorkspaceWatchGitHubCICoalescingAndReviews(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	var (
		mu          sync.Mutex
		ciPolls     int
		prState     = "open"
		prMerged    = false
		checkStatus = "in_progress"
		concl       = ""
		reviews     = []any{}
		comments    = []any{}
	)

	mountTestSandbox(t, ds,
		mcp.Tool{
			Name:  "workspace_ci",
			Hints: mcp.Hints{ReadOnly: true},
			Input: map[string]any{"type": "object"},
			Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				var a map[string]any
				_ = json.Unmarshal(raw, &a)
				if _, hasWatch := a["watch"]; hasWatch {
					t.Error("engine leaked watch param onto wire workspace_ci")
				}
				mu.Lock()
				defer mu.Unlock()
				ciPolls++
				return map[string]any{
					"pullRequest": map[string]any{
						"number": 7,
						"url":    "https://github.com/org/repo/pull/7",
						"state":  prState,
						"merged": prMerged,
						"branch": "substrate/draft",
						"commit": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
					},
					"total": 1,
					"checks": []any{
						map[string]any{
							"id":         101,
							"name":       "ci/build",
							"status":     checkStatus,
							"conclusion": concl,
						},
					},
					"reviews":        reviews,
					"reviewComments": []any{},
					"comments":       comments,
				}, nil
			},
		},
	)

	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_ci", `{"task":"draft","revision":1,"watch":true,"on":"all"}`}}},
		fakeTurn{content: "Watching PR #7."},
		fakeTurn{content: "Saw review feedback."},
		fakeTurn{content: "PR merged."},
	)

	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Watch PR #7 CI and reviews", Autonomy: "auto"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	watches := activeWatchesOf(t, ds)
	if len(watches) != 1 {
		t.Fatalf("expected 1 watch, got %d", len(watches))
	}
	w := watches[0]
	if propString(w, "kind") != watchKindGitHubCI || propString(w, "watchMode") != watchModeAll || intFrom(w.Props["prNumber"]) != 7 {
		t.Fatalf("unexpected githubci watch: %+v", w.Props)
	}
	initialSysCount := len(systemMessagesOf(t, ds, res.Thread))

	// Poll 1: unchanged status -> must coalesce with ZERO new wakeups.
	makeWatchDue(t, ds, w.ID)
	if n, err := ds.ProcessWorkspaceWatches(ctx); err != nil || n != 1 {
		t.Fatalf("ProcessWorkspaceWatches coalesced poll = (%d, %v)", n, err)
	}
	if got := len(systemMessagesOf(t, ds, res.Thread)); got != initialSysCount {
		t.Fatalf("unchanged poll created %d spurious system messages", got-initialSysCount)
	}
	if propString(watchRow(t, ds, w.ID), "state") != watchStateActive {
		t.Fatal("watch settled prematurely on unchanged poll")
	}

	// Poll 2: new review comment while CI still running -> wakes thread with review_activity and stays active.
	mu.Lock()
	comments = []any{
		map[string]any{"id": 55, "author": "alice", "body": "Please add a unit test.", "updatedAt": "2026-12-16T00:10:00Z"},
	}
	mu.Unlock()
	makeWatchDue(t, ds, w.ID)
	if n, err := ds.ProcessWorkspaceWatches(ctx); err != nil || n != 1 {
		t.Fatalf("ProcessWorkspaceWatches review poll = (%d, %v)", n, err)
	}
	waitFor(t, "review activity wakeup", func() bool {
		for _, m := range systemMessagesOf(t, ds, res.Thread) {
			if c, _ := m["content"].(string); strings.Contains(c, `"reason":"review_activity"`) {
				return true
			}
		}
		return false
	})
	if propString(watchRow(t, ds, w.ID), "state") != watchStateActive {
		t.Fatal("watch should stay active after non-terminal review activity")
	}

	stale := watchRow(t, ds, w.ID)
	// Poll 3: CI passes & PR merges -> settles watch completed with reason pr_merged.
	mu.Lock()
	checkStatus = "completed"
	concl = "success"
	prState = "closed"
	prMerged = true
	mu.Unlock()
	makeWatchDue(t, ds, w.ID)
	if n, err := ds.ProcessWorkspaceWatches(ctx); err != nil || n != 1 {
		t.Fatalf("ProcessWorkspaceWatches merge poll = (%d, %v)", n, err)
	}
	waitFor(t, "pr merged settles watch", func() bool {
		return propString(watchRow(t, ds, w.ID), "state") == watchStateCompleted
	})
	waitFor(t, "pr_merged wakeup", func() bool {
		for _, m := range systemMessagesOf(t, ds, res.Thread) {
			if c, _ := m["content"].(string); strings.Contains(c, `"reason":"pr_merged"`) {
				return true
			}
		}
		return false
	})
	before := len(systemMessagesOf(t, ds, res.Thread))
	ds.settleWorkspaceWatch(ctx, stale, watchStateFailed, "", "", "stale callback", map[string]any{"event": "workspaceWatchFailed"}, true)
	if propString(watchRow(t, ds, w.ID), "state") != watchStateCompleted || len(systemMessagesOf(t, ds, res.Thread)) != before {
		t.Fatal("a stale callback replaced the completed watch or woke the thread twice")
	}
}

func TestWorkspaceWatchCancelRevocationAndRestart(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	var canceledCount, sandboxPolls atomic.Int32
	mountTestSandbox(t, ds,
		mcp.Tool{
			Name:  "workspace_check",
			Input: map[string]any{"type": "object"},
			Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				return map[string]any{"task": "draft", "revision": 2, "running": true}, nil
			},
		},
		mcp.Tool{
			Name:  "workspace_cancel",
			Input: map[string]any{"type": "object"},
			Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				canceledCount.Add(1)
				return map[string]any{"task": "draft", "revision": 2, "canceled": true, "running": false}, nil
			},
		},
		mcp.Tool{
			Name:  "workspace_status",
			Hints: mcp.Hints{ReadOnly: true},
			Input: map[string]any{"type": "object"},
			Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				sandboxPolls.Add(1)
				return map[string]any{
					"checkRunning": false,
					"checkpoint":   map[string]any{"task": "draft", "revision": 2, "phase": "interrupted"},
				}, nil
			},
		},
	)

	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"draft","revision":1,"background":true}`}}},
		fakeTurn{content: "Waiting for approval 1."},
		fakeTurn{content: "Checking 1."},
		fakeTurn{content: "Watch 1 canceled."},
	)

	res1, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Start check 1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards1 := approvalsOf(t, ds, res1.Thread)
	if len(cards1) != 1 {
		t.Fatalf("expected 1 card on res1, got %d", len(cards1))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards1[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "watch 1 created", func() bool { return len(activeWatchesOf(t, ds)) == 1 })
	waitForAssistantContent(t, ds, res1.Thread, "Checking 1.")
	w1 := activeWatchesOf(t, ds)[0]

	// Guard checks on llm/watch owner patch.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMWatch, w1.ID, substrate.PatchInput{
		Properties: map[string]any{"state": watchStateCanceled},
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("expected ErrForbidden patching state directly, got %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.Actor("app:other.example"), vocabulary.KindLLMWatch, w1.ID, substrate.PatchInput{
		Properties: map[string]any{"cancelRequested": true},
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner cancel, got %v", err)
	}

	// Owner requests cancel -> triggers workspace_cancel + settles canceled + system row.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMWatch, w1.ID, substrate.PatchInput{
		Properties: map[string]any{"cancelRequested": true},
	}); err != nil {
		t.Fatalf("owner cancel patch failed: %v", err)
	}
	waitFor(t, "watch 1 canceled", func() bool {
		return propString(watchRow(t, ds, w1.ID), "state") == watchStateCanceled && canceledCount.Load() >= 1
	})
	waitForAssistantContent(t, ds, res1.Thread, "Watch 1 canceled.")

	// StopAgentTurn cancels active thread watches.
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"draft","revision":1,"background":true}`}}},
		fakeTurn{content: "Waiting for approval 2."},
		fakeTurn{content: "Checking 2."},
		fakeTurn{content: "Watch 2 canceled."},
	)
	res2, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Start check 2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards2 := approvalsOf(t, ds, res2.Thread)
	if len(cards2) != 1 {
		t.Fatalf("expected 1 card on res2, got %d", len(cards2))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards2[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	var w2ID string
	waitFor(t, "watch 2 active", func() bool {
		for _, w := range activeWatchesOf(t, ds) {
			if propRefID(w.Props["thread"]) == res2.Thread {
				w2ID = w.ID
				return true
			}
		}
		return false
	})
	waitForAssistantContent(t, ds, res2.Thread, "Checking 2.")
	if _, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, res2.Thread); err != nil && !errors.Is(err, substrate.ErrNoRunningTurn) {
		t.Fatalf("StopAgentTurn: %v", err)
	}
	waitFor(t, "watch 2 settled canceled on thread stop", func() bool {
		return propString(watchRow(t, ds, w2ID), "state") == watchStateCanceled
	})

	// Revoked holder token settles active watch failed without calling sandbox or waking the thread.
	tokInfo, _, err := ds.MintToken(t.Context(), substrate.MintTokenInput{
		Label:      "App Runner",
		ClientID:   "https://app.example/client.json",
		ClientName: "Runner",
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"draft","revision":1,"background":true}`}}},
		fakeTurn{content: "Waiting for approval 3."},
		fakeTurn{content: "Checking 3."},
	)
	tokCtx := substrate.WithPrincipal(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), tokInfo.ID)
	res3, err := ds.ChatAgent(tokCtx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Start check 3"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards3 := approvalsOf(t, ds, res3.Thread)
	if len(cards3) != 1 {
		t.Fatalf("expected 1 card on res3, got %d", len(cards3))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards3[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	var w3ID string
	waitFor(t, "watch 3 active", func() bool {
		for _, w := range activeWatchesOf(t, ds) {
			if propRefID(w.Props["thread"]) == res3.Thread {
				w3ID = w.ID
				return true
			}
		}
		return false
	})
	waitForAssistantContent(t, ds, res3.Thread, "Checking 3.")

	// Revoke token, make watch due, and record baseline counts.
	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindToken, tokInfo.ID, substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete token: %v", err)
	}
	makeWatchDue(t, ds, w3ID)
	pollsBefore := sandboxPolls.Load()
	sysBefore := len(systemMessagesOf(t, ds, res3.Thread))

	if n, err := ds.ProcessWorkspaceWatches(ctx); err != nil || n == 0 {
		t.Fatalf("ProcessWorkspaceWatches after revocation = (%d, %v)", n, err)
	}
	w3 := watchRow(t, ds, w3ID)
	if propString(w3, "state") != watchStateFailed {
		t.Fatalf("expected failed after holder token revocation, got %q", propString(w3, "state"))
	}
	if sandboxPolls.Load() != pollsBefore {
		t.Fatal("sandbox status was polled even though holder token was revoked")
	}
	if gotSys := len(systemMessagesOf(t, ds, res3.Thread)); gotSys != sysBefore {
		t.Fatalf("revoked watch emitted unexpected wakeup messages: %d -> %d", sysBefore, gotSys)
	}
	if !slices.Contains([]string{watchStateFailed}, propString(w3, "state")) {
		t.Fatal("unexpected state")
	}
	_ = fmt.Sprintf("verified %s", w3ID)
}
