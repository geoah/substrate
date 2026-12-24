package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

// The worker keeps a check that it starts for a turn that ends meanwhile. A
// turn that is stopped cancels the check, and one out of time follows it.
func TestATurnThatEndsWhileItsCheckStarts(t *testing.T) {
	const agent = mcpTestPackage + "/helper"
	start := func(t *testing.T, budgets map[string]any) (*dataset, *chatRun, string, chan struct{}, *atomic.Int32) {
		t.Helper()
		ds, fake, _ := provisionMCPAgent(t)
		ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
		if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
			vocabulary.PackageManifest(mcpTestPackage, 0),
			vocabulary.AgentManifest(mcpTestPackage, "helper", map[string]any{
				"description": "MCP test agent", "prompt": "Use demo MCP tools.", "provider": "mcpllm", "model": "mcp",
				"toolsFrom": []any{map[string]any{"mcp": "demo"}}, "budgets": budgets,
			}),
		}); err != nil {
			t.Fatal(err)
		}
		called, answer, cancels := make(chan struct{}, 1), make(chan struct{}), &atomic.Int32{}
		mountTestSandbox(t, ds,
			mcp.Tool{Name: "workspace_check", Input: map[string]any{"type": "object"}, Run: func(ctx context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				called <- struct{}{}
				select {
				case <-answer:
					return map[string]any{"task": "draft", "revision": 2, "running": true}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}},
			mcp.Tool{Name: "workspace_cancel", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				cancels.Add(1)
				return map[string]any{"task": "draft", "revision": 2, "canceled": true, "running": false}, nil
			}},
			mcp.Tool{Name: "workspace_status", Hints: mcp.Hints{ReadOnly: true}, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
				return map[string]any{"checkRunning": cancels.Load() == 0, "checkpoint": map[string]any{"task": "draft", "revision": 2}}, nil
			}},
		)
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
			"label": "Build", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "checks", Properties: map[string]any{
			"binding": reviewedConnection(t, ds), "provider": "demo", "agent": agent,
			"tools": []any{"workspace_check", "workspace_cancel", "workspace_status"}, "automatic": []any{"workspace_check"},
		}}); err != nil {
			t.Fatal(err)
		}
		fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"draft","revision":1,"background":true}`}}})
		turn := startChatOn(ctx, ds, agent, substrate.ChatInput{Message: "Check the draft", Autonomy: "auto"})
		waitArrived(t, called, "the worker to be asked")
		return ds, turn, turn.log.waitFor(t, substrate.AgentEventThread).Thread, answer, cancels
	}

	t.Run("stopped", func(t *testing.T) {
		ds, turn, thread, answer, cancels := start(t, nil)
		// The stop looks for watches and then waits for the turn, which waits
		// for the worker.
		ctx, giveUp := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer giveUp()
		if _, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, thread); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("the stop answered %v before the worker did", err)
		}
		close(answer)
		if res, err := turn.wait(t); err != nil || res.Status != threadStopped {
			t.Fatalf("the turn ended with %+v, %v", res, err)
		}
		waitFor(t, "the check to be canceled", func() bool {
			watches := activeWatchesOf(t, ds)
			return len(watches) == 1 && propString(watches[0], "state") == watchStateCanceled && cancels.Load() == 1
		})
	})

	t.Run("out of time", func(t *testing.T) {
		ds, turn, thread, answer, cancels := start(t, map[string]any{"deadlineSeconds": 2})
		time.Sleep(2100 * time.Millisecond)
		close(answer)
		res, err := turn.wait(t)
		if err != nil {
			t.Fatal(err)
		}
		watches := activeWatchesOf(t, ds)
		if len(watches) != 1 || propRefID(watches[0].Props["thread"]) != thread || propString(watches[0], "state") != watchStateActive ||
			watches[0].Props["cancelRequested"] == true || cancels.Load() != 0 {
			t.Errorf("the check of a turn that ended %s is followed by %v after %d cancels, want one active watch", res.Status, watches, cancels.Load())
		}
	})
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
	if err := ds.persistWorkspaceWatch(t.Context(), watchID, true, map[string]any{"nextCheckAt": watchTime(time.Now().Add(-time.Minute))}); err != nil {
		t.Fatalf("makeWatchDue(%s): %v", watchID, err)
	}
}

// pollWatches runs one pass, which has this many polls to start, and waits for
// them.
func pollWatches(t *testing.T, ds *dataset, want int) {
	t.Helper()
	if n, err := ds.ProcessWorkspaceWatches(t.Context()); err != nil || n != want {
		t.Fatalf("the pass started %d polls, %v, want %d", n, err, want)
	}
	waitFor(t, "the watch polls", func() bool {
		idle := true
		ds.runningWatches.Range(func(_, _ any) bool {
			idle = false
			return false
		})
		return idle
	})
}

// pollWatch polls one watch now.
func pollWatch(t *testing.T, ds *dataset, watchID string) *erow {
	t.Helper()
	makeWatchDue(t, ds, watchID)
	pollWatches(t, ds, 1)
	return watchRow(t, ds, watchID)
}

// watchEventsOf is what the watches told a conversation, oldest first.
func watchEventsOf(t *testing.T, ds *dataset, threadID string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range systemMessagesOf(t, ds, threadID) {
		content, _ := m["content"].(string)
		if ev, _, _ := decodeWorkspaceResult(content); ev["watch"] != nil {
			out = append(out, ev)
		}
	}
	return out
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

// A command that failed says why at the end of its output. Its report holds
// that end and names where more of it is.
func TestABackgroundReportHoldsTheEndOfTheOutput(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	started := func(context.Context, mcp.API, json.RawMessage) (any, error) {
		return map[string]any{"task": "draft", "revision": 2, "running": true}, nil
	}
	output := map[string]string{
		"lastCheck": "first line\n" + strings.Repeat("noise\n", 4000) + "FAIL the reason\n",
		"lastExec":  "short\n",
	}
	object := map[string]any{"type": "object"}
	mountTestSandbox(t, ds,
		mcp.Tool{Name: "workspace_check", Input: object, Run: started},
		mcp.Tool{Name: "workspace_exec", Input: object, Run: started},
		mcp.Tool{Name: "workspace_status", Hints: mcp.Hints{ReadOnly: true}, Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			answer := map[string]any{"checkRunning": false, "checkpoint": map[string]any{"task": "draft", "revision": 2, "phase": "check failed"}}
			for name, text := range output {
				answer[name] = map[string]any{"exitCode": 1, "output": text, "truncated": name == "lastExec"}
			}
			return answer, nil
		}},
	)
	report := func(tool string) map[string]any {
		t.Helper()
		fake.script("mcp",
			fakeTurn{calls: []fakeCall{{"mcp_demo_" + tool, `{"task":"draft","revision":1,"command":"make","background":true}`}}},
			fakeTurn{content: "Waiting for approval."},
			fakeTurn{content: "It runs."},
			fakeTurn{content: "It failed."},
		)
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Run it"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := decideApproval(t, ds, substrate.ActorPerson, approvalsOf(t, ds, res.Thread)[0].ID, approvalApproved); err != nil {
			t.Fatal(err)
		}
		waitForAssistantContent(t, ds, res.Thread, "It runs.")
		for _, w := range activeWatchesOf(t, ds) {
			if propString(w, "state") == watchStateActive {
				pollWatch(t, ds, w.ID)
			}
		}
		waitForAssistantContent(t, ds, res.Thread, "It failed.")
		events := watchEventsOf(t, ds, res.Thread)
		if len(events) != 1 {
			t.Fatalf("%s: %d reports", tool, len(events))
		}
		return events[0]
	}
	long := report("workspace_check")
	text, _ := long["output"].(string)
	if long["truncated"] != true || !strings.HasPrefix(text, "first line\nnoise\n") || !strings.HasSuffix(text, "\nnoise\nFAIL the reason\n") ||
		!strings.Contains(text, "\n[the middle of the output is left out here]\n") || long["next"] != "workspace_status has more of the output, in lastCheck." {
		t.Errorf("the report of a long output: %.80q, truncated %v, next %v", text, long["truncated"], long["next"])
	}
	if short := report("workspace_exec"); short["output"] != "short\n" || short["truncated"] != true || short["next"] != nil {
		t.Errorf("the report of a short output, which the worker cut: %+v", short)
	}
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
				if a["includeReviews"] != true {
					t.Error("a watch on everything left out the reviews")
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
	pollWatch(t, ds, w.ID)
	if got := len(systemMessagesOf(t, ds, res.Thread)); got != initialSysCount {
		t.Fatalf("unchanged poll created %d spurious system messages", got-initialSysCount)
	}
	if propString(watchRow(t, ds, w.ID), "state") != watchStateActive {
		t.Fatal("watch settled prematurely on unchanged poll")
	}

	// Polls 2 and 3: a new comment while CI still runs, and nothing after it -> wakes thread with review_activity and stays active.
	mu.Lock()
	comments = []any{
		map[string]any{"id": 55, "author": "alice", "body": "Please add a unit test.", "updatedAt": "2026-12-16T00:10:00Z"},
	}
	mu.Unlock()
	pollWatch(t, ds, w.ID)
	pollWatch(t, ds, w.ID)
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
	// Poll 4: CI passes & PR merges -> settles watch completed with reason pr_merged.
	mu.Lock()
	checkStatus = "completed"
	concl = "success"
	prState = "closed"
	prMerged = true
	mu.Unlock()
	pollWatch(t, ds, w.ID)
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
	ds.settleWatch(ctx, stale, watchStateFailed, "", "stale callback", map[string]any{"event": "workspaceWatchFailed"})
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
	// Once the run is over: a run that is stopped starts no other.
	settledOn(t, ds, res2.Thread, threadOK, "Checking 2.")
	if _, err := ds.StopAgentTurn(ctx, substrate.ActorPerson, res2.Thread); err != nil && !errors.Is(err, substrate.ErrNoRunningTurn) {
		t.Fatalf("StopAgentTurn: %v", err)
	}
	waitFor(t, "watch 2 settled canceled on thread stop", func() bool {
		return propString(watchRow(t, ds, w2ID), "state") == watchStateCanceled
	})
	waitForAssistantContent(t, ds, res2.Thread, "Watch 2 canceled.")

	// Revoked holder token settles active watch failed without calling sandbox or starting a run.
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
	pollsBefore, callsBefore := sandboxPolls.Load(), len(fake.requestsOf("mcp"))
	sysBefore := len(systemMessagesOf(t, ds, res3.Thread))

	w3 := pollWatch(t, ds, w3ID)
	if propString(w3, "state") != watchStateFailed {
		t.Fatalf("expected failed after holder token revocation, got %q", propString(w3, "state"))
	}
	if sandboxPolls.Load() != pollsBefore {
		t.Fatal("sandbox status was polled even though holder token was revoked")
	}
	// The person reads what became of it with their next message.
	if _, held := reportRow(t, ds, res3.Thread, "workspaceWatchCompleted"); held != nil || len(systemMessagesOf(t, ds, res3.Thread)) != sysBefore+1 {
		t.Fatalf("the notice is held to %v, %d rows after %d", held, len(systemMessagesOf(t, ds, res3.Thread)), sysBefore)
	}
	if n, err := ds.SweepResolutions(ctx); err != nil || n != 0 || len(fake.requestsOf("mcp")) != callsBefore {
		t.Fatalf("a revoked watch started a run: the sweep resumed %d, %v, %d calls after %d", n, err, len(fake.requestsOf("mcp")), callsBefore)
	}
}

// A run may wait in line at its worker, longer than any run takes, and may never
// start. Its conversation is told why.
// A worker can answer a call that did not ask for the background with a run
// that goes on there. It has no address for the end of it.
func TestACommandThatOutlastsItsCallIsFollowed(t *testing.T) {
	const goesOn = "This command takes longer than a call can wait. It goes on in the background."
	for _, c := range []struct{ tool, last, kind string }{
		{"workspace_exec", "lastExec", watchKindSandboxExec},
		{"workspace_check", "lastCheck", watchKindSandboxCheck},
	} {
		t.Run(c.tool, func(t *testing.T) {
			ds, fake, _ := provisionMCPAgent(t)
			ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
			var over, asked atomic.Bool
			object := map[string]any{"type": "object"}
			mountTestSandbox(t, ds,
				mcp.Tool{Name: c.tool, Input: object, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
					asked.Store(strings.Contains(string(raw), "callback"))
					return map[string]any{"task": "draft", "revision": 2, "running": true, "limitSeconds": 3570, "background": goesOn}, nil
				}},
				mcp.Tool{Name: "workspace_status", Hints: mcp.Hints{ReadOnly: true}, Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
					if !over.Load() {
						return map[string]any{"checkRunning": true, "checkpoint": map[string]any{"task": "draft", "revision": 2, "phase": "checking"}}, nil
					}
					return map[string]any{
						"checkRunning": false, "checkpoint": map[string]any{"task": "draft", "revision": 2, "phase": "completed"},
						c.last: map[string]any{"exitCode": 0, "output": "made"},
					}, nil
				}},
			)
			fake.script("mcp",
				fakeTurn{calls: []fakeCall{{"mcp_demo_" + c.tool, `{"task":"draft","revision":1,"command":"make"}`}}},
				fakeTurn{content: "Waiting for approval."},
				fakeTurn{content: "It goes on."},
				fakeTurn{content: "It is made."},
			)
			res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Run it"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			if err := decideApproval(t, ds, substrate.ActorPerson, approvalsOf(t, ds, res.Thread)[0].ID, approvalApproved); err != nil {
				t.Fatal(err)
			}
			waitForAssistantContent(t, ds, res.Thread, "It goes on.")
			if asked.Load() {
				t.Errorf("%s was given an address to call", c.tool)
			}
			watches := activeWatchesOf(t, ds)
			if len(watches) != 1 || propString(watches[0], "kind") != c.kind {
				t.Fatalf("%s is followed by %d watches", c.tool, len(watches))
			}
			if until, ok := parseWatchTime(watches[0].Props["expiresAt"]); !ok || until.Before(began.Add(3570*time.Second)) {
				t.Errorf("the watch gives up at %s, before the run has to be over", until)
			}
			if w := pollWatch(t, ds, watches[0].ID); propString(w, "state") != watchStateActive {
				t.Errorf("while it goes on, the run is %s", propString(w, "state"))
			}
			over.Store(true)
			pollWatch(t, ds, watches[0].ID)
			waitForAssistantContent(t, ds, res.Thread, "It is made.")
			events := watchEventsOf(t, ds, res.Thread)
			if len(events) != 1 || events[0]["phase"] != "completed" || events[0]["output"] != "made" {
				t.Errorf("the conversation was told %v", events)
			}
		})
	}
}

func TestARunThatWaitsInLineIsFollowed(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const reason = "This command did not run. It waited in line for an hour, and no place got free."
	var over atomic.Bool
	object := map[string]any{"type": "object"}
	mountTestSandbox(t, ds,
		mcp.Tool{Name: "workspace_exec", Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{"task": "draft", "revision": 2, "running": true, "limitSeconds": 7260, "waiting": "It is the next one."}, nil
		}},
		mcp.Tool{Name: "workspace_status", Hints: mcp.Hints{ReadOnly: true}, Input: object, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			if !over.Load() {
				return map[string]any{"checkRunning": true, "waiting": "It is the next one.", "checkpoint": map[string]any{"task": "draft", "revision": 2, "phase": "checking"}}, nil
			}
			return map[string]any{
				"checkRunning": false, "checkpoint": map[string]any{"task": "draft", "revision": 2, "phase": "opened"},
				"lastExec": map[string]any{"notRun": true, "output": reason},
			}, nil
		}},
	)
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_exec", `{"task":"draft","revision":1,"command":"make","background":true}`}}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "It waits."},
		fakeTurn{content: "It did not run."},
	)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Run it"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if err := decideApproval(t, ds, substrate.ActorPerson, approvalsOf(t, ds, res.Thread)[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitForAssistantContent(t, ds, res.Thread, "It waits.")
	watches := activeWatchesOf(t, ds)
	if len(watches) != 1 {
		t.Fatalf("%d watches", len(watches))
	}
	if until, ok := parseWatchTime(watches[0].Props["expiresAt"]); !ok || until.Before(began.Add(7260*time.Second)) {
		t.Errorf("the watch gives up at %s, before the run has to be over", until)
	}
	if w := pollWatch(t, ds, watches[0].ID); propString(w, "state") != watchStateActive || !strings.HasPrefix(propString(w, "lastSummary"), "Waiting in line (poll ") {
		t.Errorf("a run in line is %s: %s", propString(w, "state"), propString(w, "lastSummary"))
	}
	over.Store(true)
	if w := pollWatch(t, ds, watches[0].ID); propString(w, "state") != watchStateFailed || propString(w, "lastSummary") != "Did not run" {
		t.Errorf("a run that never started is %s: %s", propString(w, "state"), propString(w, "lastSummary"))
	}
	waitForAssistantContent(t, ds, res.Thread, "It did not run.")
	events := watchEventsOf(t, ds, res.Thread)
	if len(events) != 1 || events[0]["state"] != watchStateFailed || events[0]["phase"] != "interrupted" || events[0]["output"] != reason || events[0]["exitCode"] != nil {
		t.Errorf("the conversation was told %v", events)
	}
}

// An agent that stops its own run has the worker's answer, so the end of the
// run is no news. Any other end is.
func TestAStoppedRunWakesNobodyWhoStoppedIt(t *testing.T) {
	for name, tc := range map[string]struct {
		canceled bool // what the worker answers
		fails    bool // it does not
		exits    bool // the run had ended by itself
		other    bool // another thread stops it
		early    bool // the run's end is polled before the worker answers
		state    string
		told     int
	}{
		"stopped":                             {canceled: true, state: watchStateCanceled},
		"stopped, its end known first":        {canceled: true, early: true, state: watchStateCanceled},
		"over before the call":                {exits: true, state: watchStateCompleted, told: 1},
		"over as the call came":               {canceled: true, exits: true, early: true, state: watchStateCompleted, told: 1},
		"lost, with nothing to stop":          {state: watchStateFailed, told: 1},
		"lost, with nothing to stop, at once": {early: true, state: watchStateFailed, told: 1},
		"the worker did not answer":           {fails: true, state: watchStateFailed, told: 1},
		"stopped by another thread":           {canceled: true, other: true, state: watchStateFailed, told: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			arrived, answer := make(chan struct{}, 1), make(chan struct{})
			p := openPullWatchTest(t,
				mcp.Tool{Name: "workspace_exec", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
					return map[string]any{"task": pullTestTask, "revision": 2, "running": true}, nil
				}},
				mcp.Tool{Name: "workspace_cancel", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
					arrived <- struct{}{}
					<-answer
					if tc.fails {
						return nil, errors.New("away")
					}
					return map[string]any{"task": pullTestTask, "revision": 2, "canceled": tc.canceled, "running": false}, nil
				}},
				pullTool("workspace_status", func(map[string]any) (any, error) {
					status := map[string]any{"checkRunning": false, "checkpoint": map[string]any{"task": pullTestTask, "revision": 2, "phase": "interrupted"}}
					if tc.exits {
						status["lastExec"] = map[string]any{"exitCode": 0, "output": "done"}
					}
					return status, nil
				}),
			)
			tool := func(name string) *resolvedMCPTool {
				_, found, err := p.loop.mcpTool(p.ctx, "demo", name, true)
				if err != nil {
					t.Fatal(err)
				}
				return found
			}
			if out, ok := p.loop.callMCPTool(p.ctx, p.server, tool("workspace_exec"), map[string]any{"task": pullTestTask, "revision": 1, "command": "make", "background": true}); !ok {
				t.Fatal(out)
			}
			id := activeWatchesOf(t, p.dataset)[0].ID

			by := p.loop
			if tc.other {
				by = &agentLoop{ds: p.dataset, ag: p.loop.ag, actor: p.loop.actor, threadID: "another", in: agentInvocation{root: p.thread}}
			}
			cancel, called := tool("workspace_cancel"), make(chan struct{})
			go func() {
				defer close(called)
				by.callMCPTool(p.ctx, p.server, cancel, map[string]any{"task": pullTestTask, "revision": 2})
			}()
			waitArrived(t, arrived, "the worker to be asked")
			polled := make(chan struct{})
			poll := func() {
				defer close(polled)
				p.pollWorkspaceWatch(t.Context(), id)
			}
			if tc.early {
				go poll()
				if !tc.exits {
					select {
					case <-polled:
						t.Error("the poll did not wait for what the call comes to")
					case <-time.After(300 * time.Millisecond):
					}
				}
			}
			close(answer)
			<-called
			if !tc.early {
				poll()
			}
			<-polled
			if w := watchRow(t, p.dataset, id); propString(w, "state") != tc.state || w.Props["finishedAt"] == nil || propString(w, "lastSummary") == "" {
				t.Errorf("the watch ended as %v", w.Props)
			}
			if events := watchEventsOf(t, p.dataset, p.thread); len(events) != tc.told {
				t.Errorf("the conversation was told %v", events)
			}
			p.runStops.Range(func(watch, _ any) bool {
				t.Errorf("the stop of %v is still known", watch)
				return true
			})
		})
	}
}
