package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/bridge"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type fakeBridgeConn struct {
	mu      sync.Mutex
	calls   []fakeBridgeCall
	closed  bool
	done    chan struct{}
	once    sync.Once
	onStart func(bridge.StartCommand) (bridge.StartResult, error)
	onSend  func(bridge.SendCommand) (bridge.SendResult, error)
	onStop  func(bridge.StopCommand) (bridge.StopResult, error)
	onResp  func(bridge.RespondCommand) (bridge.RespondResult, error)
}

type fakeBridgeCall struct {
	Op      string
	Payload any
}

func newFakeBridgeConn() *fakeBridgeConn {
	return &fakeBridgeConn{done: make(chan struct{})}
}

func (c *fakeBridgeConn) Done() <-chan struct{} { return c.done }

func (c *fakeBridgeConn) Close() error {
	c.once.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		close(c.done)
	})
	return nil
}

func (c *fakeBridgeConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *fakeBridgeConn) recorded() []fakeBridgeCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.calls)
}

func (c *fakeBridgeConn) Call(_ context.Context, op string, payload, out any) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("closed")
	}
	c.calls = append(c.calls, fakeBridgeCall{Op: op, Payload: payload})
	c.mu.Unlock()

	encode := func(v any) error {
		if out == nil {
			return nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}

	switch op {
	case bridge.OpStart:
		cmd := payload.(bridge.StartCommand)
		if c.onStart != nil {
			res, err := c.onStart(cmd)
			if err != nil {
				return err
			}
			return encode(res)
		}
		return encode(bridge.StartResult{ExternalSessionID: "sess-" + cmd.ClientRequestID})
	case bridge.OpSend:
		cmd := payload.(bridge.SendCommand)
		if c.onSend != nil {
			res, err := c.onSend(cmd)
			if err != nil {
				return err
			}
			return encode(res)
		}
		return encode(bridge.SendResult{Accepted: true, Status: "running"})
	case bridge.OpStop:
		cmd := payload.(bridge.StopCommand)
		if c.onStop != nil {
			res, err := c.onStop(cmd)
			if err != nil {
				return err
			}
			return encode(res)
		}
		return encode(bridge.StopResult{Stopped: true, Status: "stopped"})
	case bridge.OpRespond:
		cmd := payload.(bridge.RespondCommand)
		if c.onResp != nil {
			res, err := c.onResp(cmd)
			if err != nil {
				return err
			}
			return encode(res)
		}
		return encode(bridge.RespondResult{OK: true})
	default:
		return fmt.Errorf("unexpected op %s", op)
	}
}

type recordingPushSink struct {
	mu      sync.Mutex
	signals []substrate.PushSignal
}

func (s *recordingPushSink) PushSignal(sig substrate.PushSignal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.signals = append(s.signals, sig)
}

func (s *recordingPushSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.signals)
}

const extTestPkg = "ext.test.dev/ext"

func installExternalTestAgents(t *testing.T, ds *dataset) {
	t.Helper()
	ctx := context.Background()
	docs := []map[string]any{
		vocabulary.PackageManifest(extTestPkg, 0),
		vocabulary.KindManifest(extTestPkg, map[string]any{"singular": "item"}, map[string]any{
			"properties": map[string]any{"name": map[string]any{"type": "string"}},
		}),
		vocabulary.AgentManifest(extTestPkg, "t3", map[string]any{
			"description": "T3 external harness",
			"runtime":     vocabulary.AgentRuntimeExternal,
		}),
		vocabulary.AgentManifest(extTestPkg, "pi", map[string]any{
			"description": "Pi external harness",
			"runtime":     vocabulary.AgentRuntimeExternal,
		}),
		vocabulary.AgentManifest(extTestPkg, "native", map[string]any{
			"description": "native helper",
			"prompt":      "You are native.",
			"provider":    "chatllm",
			"model":       "chat",
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install external test agents: %v", err)
	}
}

func putBridgeRecord(t *testing.T, ds *dataset, id, agentID, harness string, enabled bool) {
	t.Helper()
	if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentBridge,
		ID:   id,
		Properties: map[string]any{
			"label":   id,
			"agent":   vocabulary.RecordPath(kindAgent, agentID),
			"harness": harness,
			"enabled": enabled,
		},
	}); err != nil {
		t.Fatalf("put bridge %s: %v", id, err)
	}
}

func changelogCount(t *testing.T, ds *dataset) int64 {
	t.Helper()
	var n int64
	if err := ds.db.QueryRowContext(context.Background(), `SELECT count(*) FROM changelog`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func putExternalTestProvider(t *testing.T, ds *dataset) {
	t.Helper()
	if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider,
		ID:   "chatllm",
		Properties: map[string]any{
			"wire":    "openai",
			"baseURL": "http://127.0.0.1:1",
			"apiKey":  "unused-key",
			"pricing": []any{map[string]any{"model": "chat", "inputPer1M": "1", "outputPer1M": "5"}},
		},
	}); err != nil {
		t.Fatalf("put test provider: %v", err)
	}
}

func TestExternalAgentBridgeGuardsTokensAndCatalog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	putExternalTestProvider(t, ds)
	installExternalTestAgents(t, ds)

	// Guard: bridge rejects native agent.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentBridge,
		ID:   "bad-native",
		Properties: map[string]any{
			"label":   "Bad",
			"agent":   vocabulary.RecordPath(kindAgent, extTestPkg+"/native"),
			"harness": "t3",
			"enabled": true,
		},
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("bridge on native agent = %v, want ErrValidation", err)
	}

	// Owner-only write check: app/agent actors cannot create or modify bridges.
	if _, err := ds.Put(ctx, substrate.Actor("agent:"+extTestPkg+":native"), substrate.PutInput{
		Kind: vocabulary.KindLLMAgentBridge,
		ID:   "bad-actor",
		Properties: map[string]any{
			"label":   "Bad",
			"agent":   vocabulary.RecordPath(kindAgent, extTestPkg+"/t3"),
			"harness": "t3",
			"enabled": true,
		},
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("agent actor put bridge = %v, want ErrForbidden", err)
	}

	putBridgeRecord(t, ds, "b-t3", extTestPkg+"/t3", "t3", true)
	putBridgeRecord(t, ds, "b-pi", extTestPkg+"/pi", "fake-pi", true)

	// Guard: agent cannot be rebound after create.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentBridge, "b-t3", substrate.PatchInput{
		Properties: map[string]any{"agent": vocabulary.RecordPath(kindAgent, extTestPkg+"/pi")},
	}); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("rebind bridge agent = %v, want ErrConflict", err)
	}

	// App token cannot mint bridge tokens.
	if _, err := ds.NewBridgeToken(ctx, substrate.Actor("app:demo"), "b-t3"); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("app token NewBridgeToken = %v, want ErrForbidden", err)
	}

	tok1, err := ds.NewBridgeToken(ctx, substrate.ActorPerson, "b-t3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok1, "sbr_") {
		t.Fatalf("token = %q, want sbr_ prefix", tok1)
	}
	if got, err := ds.CheckBridgeToken(ctx, tok1); err != nil || got != "b-t3" {
		t.Fatalf("CheckBridgeToken(tok1) = %q, %v", got, err)
	}

	// Token rotation invalidates old token and drops live connection.
	conn1 := newFakeBridgeConn()
	if err := ds.AcceptBridge(ctx, tok1, conn1); err != nil {
		t.Fatal(err)
	}
	tok2, err := ds.NewBridgeToken(ctx, substrate.ActorPerson, "b-t3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.CheckBridgeToken(ctx, tok1); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("rotated old token = %v, want ErrAuth", err)
	}
	waitUntil(t, "conn1 closed on rotation", conn1.isClosed)
	if got, err := ds.CheckBridgeToken(ctx, tok2); err != nil || got != "b-t3" {
		t.Fatalf("CheckBridgeToken(tok2) = %q, %v", got, err)
	}

	// Catalog sync creates targets, preserves owner enabled:false, marks vanished unavailable.
	cat := bridge.CatalogPayload{
		ProtocolVersion: bridge.ProtocolVersion,
		BridgeVersion:   "0.1.0",
		Capabilities:    []string{"sync", "start", "send", "stop", "respond"},
		Models:          []bridge.Model{{ID: "m1", Label: "Model One", Default: true}},
		Modes:           []bridge.Mode{{ID: "worktree", Label: "Worktree", Default: true}},
		Targets: []bridge.Target{
			{ExternalID: "proj-a", Label: "Repo A", EnvironmentLabel: "workstation"},
			{ExternalID: "proj-b", Label: "Repo B", EnvironmentLabel: "workstation"},
		},
	}
	if err := ds.SyncBridgeCatalog(ctx, "b-t3", cat); err != nil {
		t.Fatal(err)
	}
	idA := bridgeTargetID("b-t3", "proj-a")
	idB := bridgeTargetID("b-t3", "proj-b")
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentTarget, idB, substrate.PatchInput{
		Properties: map[string]any{"enabled": false},
	}); err != nil {
		t.Fatal(err)
	}
	cat.Targets = []bridge.Target{{ExternalID: "proj-b", Label: "Repo B Renamed", EnvironmentLabel: "workstation"}}
	if err := ds.SyncBridgeCatalog(ctx, "b-t3", cat); err != nil {
		t.Fatal(err)
	}
	recA, err := ds.Get(ctx, vocabulary.KindLLMAgentTarget, idA)
	if err != nil {
		t.Fatal(err)
	}
	if recA.Properties["available"] != false {
		t.Fatalf("vanished target available = %v, want false", recA.Properties["available"])
	}
	recB, err := ds.Get(ctx, vocabulary.KindLLMAgentTarget, idB)
	if err != nil {
		t.Fatal(err)
	}
	if recB.Properties["enabled"] != false || recB.Properties["available"] != true || recB.Properties["label"] != "Repo B Renamed" {
		t.Fatalf("target B after resync = %+v", recB.Properties)
	}

	// Disabled target blocks sync and start.
	syncRes, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{
		Threads: []bridge.SyncThread{{ExternalSessionID: "blocked-s", TargetExternalID: "proj-b", Status: threadOK}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if syncRes.Accepted != 0 || syncRes.Skipped != 1 {
		t.Fatalf("disabled target sync = %+v, want accepted=0 skipped=1", syncRes)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, extTestPkg+"/t3", substrate.ChatInput{
		Message:   "hi",
		MessageID: "dis-1",
		External:  &substrate.ExternalChatInput{Target: idB},
	}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("start on disabled target = %v, want ErrValidation", err)
	}

	// Disable bridge disconnects active conn and blocks token check.
	conn2 := newFakeBridgeConn()
	if err := ds.AcceptBridge(ctx, tok2, conn2); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentBridge, "b-t3", substrate.PatchInput{
		Properties: map[string]any{"enabled": false},
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "conn2 closed on disable", conn2.isClosed)
	if _, err := ds.CheckBridgeToken(ctx, tok2); !errors.Is(err, substrate.ErrUnavailable) {
		t.Fatalf("disabled bridge token check = %v, want ErrUnavailable", err)
	}

	// Cross-bridge isolation: b-pi token validates only b-pi.
	tokPi, err := ds.NewBridgeToken(ctx, substrate.ActorPerson, "b-pi")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ds.CheckBridgeToken(ctx, tokPi); err != nil || got != "b-pi" {
		t.Fatalf("CheckBridgeToken(tokPi) = %q, %v", got, err)
	}

	// Delete bridge disconnects active connection.
	connPi := newFakeBridgeConn()
	if err := ds.AcceptBridge(ctx, tokPi, connPi); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentBridge, "b-pi", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "connPi closed on delete", connPi.isClosed)
}

func TestExternalAgentSyncDepthOrdinalsAndTwoHarnesses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	putExternalTestProvider(t, ds)
	installExternalTestAgents(t, ds)

	sink := &recordingPushSink{}
	origSink := ds.svc.pushSink
	ds.svc.pushSink = sink
	t.Cleanup(func() { ds.svc.pushSink = origSink })

	putBridgeRecord(t, ds, "b-t3", extTestPkg+"/t3", "t3", true)
	putBridgeRecord(t, ds, "b-pi", extTestPkg+"/pi", "fake-pi", true)

	for _, b := range []struct{ id, extID, label string }{
		{"b-t3", "demo", "demo-repo"},
		{"b-pi", "notes", "notes-repo"},
	} {
		if err := ds.SyncBridgeCatalog(ctx, b.id, bridge.CatalogPayload{
			ProtocolVersion: bridge.ProtocolVersion,
			Targets:         []bridge.Target{{ExternalID: b.extID, Label: b.label, EnvironmentLabel: "workstation"}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	settledAt := time.Now().UTC().Add(-time.Hour)
	backfill := bridge.SyncPayload{
		Backfill: true,
		Threads: []bridge.SyncThread{
			{ExternalSessionID: "root-0", TargetExternalID: "demo", Relationship: "root", Subject: "Root session", Status: threadOK, SettledAt: &settledAt},
			{ExternalSessionID: "child-1", ParentSessionID: "root-0", TargetExternalID: "demo", Relationship: "subagent", Status: threadOK},
			{ExternalSessionID: "child-2", ParentSessionID: "child-1", TargetExternalID: "demo", Relationship: "subagent", Status: threadOK},
			{ExternalSessionID: "child-3", ParentSessionID: "child-2", TargetExternalID: "demo", Relationship: "subagent", Status: threadOK},
			{ExternalSessionID: "child-4", ParentSessionID: "child-3", TargetExternalID: "demo", Relationship: "subagent", Status: threadOK},
			{ExternalSessionID: "fork-1", ParentSessionID: "root-0", TargetExternalID: "demo", Relationship: "fork", Subject: "Forked", Status: threadOK},
		},
		Messages: []bridge.SyncMessage{
			{ExternalSessionID: "root-0", ExternalItemID: "u-0", Role: "user", Content: "Hello", Author: "human"},
			{ExternalSessionID: "root-0", ExternalItemID: "u-agent", Role: "user", Content: "Subagent brief", Author: "agent"},
			{ExternalSessionID: "root-0", ExternalItemID: "tc-missing", Role: "assistant", Content: "delegating", ChildSessionID: "remote-missing"},
		},
	}
	res, err := ds.SyncBridgeData(ctx, "b-t3", backfill)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted == 0 {
		t.Fatalf("expected accepted writes, got %+v", res)
	}

	// Backfill emits zero push signals and seeds read mark (+ archived for settledAt).
	if got := sink.count(); got != 0 {
		t.Fatalf("backfill push signals = %d, want 0", got)
	}
	rootID := externalThreadID("b-t3", "root-0")
	markID := threadMarkID(rootID, actorID(substrate.ActorPerson))
	mark, err := ds.Get(ctx, typeThreadMark, markID)
	if err != nil {
		t.Fatalf("backfill read mark missing: %v", err)
	}
	if mark.Properties[propMarkArchived] != true {
		t.Fatalf("backfill mark archived = %v, want true", mark.Properties[propMarkArchived])
	}

	// Idempotent repeat sync writes zero changelog entries.
	before := changelogCount(t, ds)
	res2, err := ds.SyncBridgeData(ctx, "b-t3", backfill)
	if err != nil {
		t.Fatal(err)
	}
	after := changelogCount(t, ds)
	if res2.Accepted != 0 || after != before {
		t.Fatalf("repeat sync accepted=%d changelog delta=%d, want 0/0", res2.Accepted, after-before)
	}

	// Depth clamping: depth 4 attaches under depth-2 ancestor while preserving true parentSessionId.
	c2ID := externalThreadID("b-t3", "child-2")
	c4ID := externalThreadID("b-t3", "child-4")
	c4, err := ds.Get(ctx, typeThread, c4ID)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := anyFloat(c4.Properties["agentDepth"]); int(d) != 3 {
		t.Fatalf("child-4 agentDepth = %v, want 3", c4.Properties["agentDepth"])
	}
	if p := propRefID(c4.Properties[threadRelPare]); p != c2ID {
		t.Fatalf("child-4 parent = %q, want depth-2 ancestor %q", p, c2ID)
	}
	ext4, _ := c4.Properties[propThreadExternal].(map[string]any)
	if ext4["parentSessionId"] != "child-3" {
		t.Fatalf("child-4 external.parentSessionId = %v, want child-3", ext4["parentSessionId"])
	}

	// Forks are root mode:chat threads.
	forkRec, err := ds.Get(ctx, typeThread, externalThreadID("b-t3", "fork-1"))
	if err != nil {
		t.Fatal(err)
	}
	if forkRec.Properties["mode"] != agentModeChat {
		t.Fatalf("fork mode = %v, want chat", forkRec.Properties["mode"])
	}
	if forkRec.Properties[threadRelPare] != nil {
		t.Fatalf("fork should have no parent, got %v", forkRec.Properties[threadRelPare])
	}

	// Missing child omits subagentWrites cleanly; Author marker preserved.
	agentMsg, err := ds.Get(ctx, typeMessage, externalMessageID(rootID, "u-agent"))
	if err != nil {
		t.Fatal(err)
	}
	if agentMsg.Properties["name"] != "agent" {
		t.Fatalf("agent-authored user message name = %v, want agent", agentMsg.Properties["name"])
	}
	missingChildMsg, err := ds.Get(ctx, typeMessage, externalMessageID(rootID, "tc-missing"))
	if err != nil {
		t.Fatal(err)
	}
	if missingChildMsg.Properties["subagentWrites"] != nil {
		t.Fatalf("missing child wrote subagentWrites: %v", missingChildMsg.Properties["subagentWrites"])
	}

	// Multi-batch monotonic turn ordering past 10,000-style synthetic IDs without collision.
	seenTurns := map[int64]bool{}
	for batch := range 2 {
		var msgs []bridge.SyncMessage
		for i := range 120 {
			idx := batch*120 + i
			msgs = append(msgs, bridge.SyncMessage{
				ExternalSessionID: "root-0",
				ExternalItemID:    fmt.Sprintf("run1-seq-%d", 10000+idx),
				Role:              "assistant",
				Content:           fmt.Sprintf("item %d", idx),
			})
		}
		if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{Messages: msgs}); err != nil {
			t.Fatalf("batch %d: %v", batch, err)
		}
	}
	for i := range 240 {
		m, err := ds.Get(ctx, typeMessage, externalMessageID(rootID, fmt.Sprintf("run1-seq-%d", 10000+i)))
		if err != nil {
			t.Fatal(err)
		}
		tf, ok := anyFloat(m.Properties["turn"])
		if !ok {
			t.Fatalf("message %d missing turn", i)
		}
		turn := int64(tf)
		if seenTurns[turn] {
			t.Fatalf("duplicate turn ordinal %d at message %d", turn, i)
		}
		seenTurns[turn] = true
	}

	// Second distinct harness ("fake-pi") runs the exact same protocol.
	piRes, err := ds.SyncBridgeData(ctx, "b-pi", bridge.SyncPayload{
		Threads:  []bridge.SyncThread{{ExternalSessionID: "pi-1", TargetExternalID: "notes", Status: threadOK, Subject: "Pi session"}},
		Messages: []bridge.SyncMessage{{ExternalSessionID: "pi-1", ExternalItemID: "pi-m1", Role: "assistant", Content: "from fake-pi"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if piRes.Accepted != 2 {
		t.Fatalf("fake-pi sync accepted = %d, want 2", piRes.Accepted)
	}
}

func TestExternalAgentLifecycleSweepsConcurrencyAndInteractions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	putExternalTestProvider(t, ds)
	installExternalTestAgents(t, ds)

	putBridgeRecord(t, ds, "b-t3", extTestPkg+"/t3", "t3", true)
	tok, err := ds.NewBridgeToken(ctx, substrate.ActorPerson, "b-t3")
	if err != nil {
		t.Fatal(err)
	}
	conn := newFakeBridgeConn()
	if err := ds.AcceptBridge(ctx, tok, conn); err != nil {
		t.Fatal(err)
	}
	if err := ds.SyncBridgeCatalog(ctx, "b-t3", bridge.CatalogPayload{
		ProtocolVersion: bridge.ProtocolVersion,
		Targets: []bridge.Target{
			{ExternalID: "t1", Label: "One", EnvironmentLabel: "workstation"},
			{ExternalID: "t2", Label: "Two", EnvironmentLabel: "workstation"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tgt1 := bridgeTargetID("b-t3", "t1")
	tgt2 := bridgeTargetID("b-t3", "t2")

	// Start via ChatAgent, verify idempotency and target mismatch refusal.
	var startedThreadID string
	startedCh := make(chan string, 1)
	conn.onStart = func(cmd bridge.StartCommand) (bridge.StartResult, error) {
		startedThreadID = cmd.SubstrateThreadID
		startedCh <- cmd.SubstrateThreadID
		return bridge.StartResult{ExternalSessionID: "ext-live-1", Branch: "feat/x"}, nil
	}

	chatCtx, cancelChat := context.WithCancel(ctx)
	doneChat := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(chatCtx, substrate.ActorPerson, extTestPkg+"/t3", substrate.ChatInput{
			Message:   "Start work",
			MessageID: "start-m1",
			External:  &substrate.ExternalChatInput{Target: tgt1},
		}, nil)
		doneChat <- err
	}()
	select {
	case <-startedCh:
	case err := <-doneChat:
		t.Fatalf("ChatAgent returned before OpStart: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for OpStart")
	}
	cancelChat()
	<-doneChat

	// Repeat start with same messageId and target succeeds without calling OpStart again.
	callsBefore := len(conn.recorded())
	repCtx, repCancel := context.WithTimeout(ctx, 200*time.Millisecond)
	_, _ = ds.ChatAgent(repCtx, substrate.ActorPerson, extTestPkg+"/t3", substrate.ChatInput{
		Message:   "Start work",
		MessageID: "start-m1",
		External:  &substrate.ExternalChatInput{Target: tgt1},
	}, nil)
	repCancel()
	if got := len(conn.recorded()); got != callsBefore {
		t.Fatalf("retried start made extra bridge calls: %d -> %d", callsBefore, got)
	}

	// Repeat start with different target fails ErrMessageIDTaken.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, extTestPkg+"/t3", substrate.ChatInput{
		Message:   "Start work",
		MessageID: "start-m1",
		External:  &substrate.ExternalChatInput{Target: tgt2},
	}, nil); !errors.Is(err, substrate.ErrMessageIDTaken) {
		t.Fatalf("mismatched target retry = %v, want ErrMessageIDTaken", err)
	}

	// Sync matching by SubstrateThreadID reuses the Substrate-created thread row.
	if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{
		Threads: []bridge.SyncThread{{
			SubstrateThreadID: startedThreadID,
			ExternalSessionID: "ext-live-1",
			TargetExternalID:  "t1",
			Status:            threadRunning,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	trec, err := ds.Get(ctx, typeThread, startedThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if trec.Properties["status"] != threadRunning {
		t.Fatalf("started thread status = %v, want running", trec.Properties["status"])
	}

	// Sweeps ignore running external threads even with no leaseUntil.
	if err := ds.settleLostThreads(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ds.settleInterruptedThreads(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ds.unansweredThreads(ctx); err != nil {
		t.Fatal(err)
	}
	if resIDs, err := ds.unconsumedResolutions(ctx); err != nil {
		t.Fatal(err)
	} else if slices.Contains(resIDs, startedThreadID) {
		t.Fatalf("external thread appeared in unconsumedResolutions: %v", resIDs)
	}
	if got, _ := ds.Get(ctx, typeThread, startedThreadID); got.Properties["status"] != threadRunning {
		t.Fatalf("native sweeps changed external thread status to %v", got.Properties["status"])
	}

	// Concurrency isolation: 6 running external threads never take native chatTurns slots.
	for i := range 6 {
		extID := fmt.Sprintf("conc-%d", i)
		if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{
			Threads: []bridge.SyncThread{{ExternalSessionID: extID, TargetExternalID: "t1", Status: threadRunning}},
		}); err != nil {
			t.Fatal(err)
		}
		ds.getOrCreateExternalTurn(externalThreadID("b-t3", extID), "b-t3")
	}
	if !ds.chatTurns.take(ds.turnPerson(ctx), maxRunningChatTurns) {
		t.Fatal("external threads consumed native chatTurns slots")
	}
	ds.chatTurns.give(ds.turnPerson(ctx))

	// bridges.close() detaches active external turns without changing thread status.
	ds.bridges.close()
	if got, _ := ds.Get(ctx, typeThread, startedThreadID); got.Properties["status"] != threadRunning {
		t.Fatalf("bridges.close settled external thread to %v", got.Properties["status"])
	}

	// Reconnect for interaction lifecycle tests.
	conn = newFakeBridgeConn()
	ds.bridges = newBridgeLinks(ds)
	if err := ds.AcceptBridge(ctx, tok, conn); err != nil {
		t.Fatal(err)
	}

	// 1. Bridge-originated resolution causes ZERO echo back to bridge.
	respCount := func() int {
		n := 0
		for _, c := range conn.recorded() {
			if c.Op == bridge.OpRespond {
				n++
			}
		}
		return n
	}
	q1 := bridge.SyncInteraction{
		ExternalSessionID: "ext-live-1",
		ExternalRequestID: "req-echo",
		State:             interactionPending,
		Questions:         []bridge.InteractionQuestion{{ID: "q1", Prompt: "Proceed?"}},
	}
	if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{Interactions: []bridge.SyncInteraction{q1}}); err != nil {
		t.Fatal(err)
	}
	q1.State = interactionAnswered
	q1.Answers = []bridge.InteractionAnswer{{Question: "q1", Selected: []string{"yes"}}}
	if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{Interactions: []bridge.SyncInteraction{q1}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if got := respCount(); got != 0 {
		t.Fatalf("bridgeOrigin resolution echoed %d OpRespond calls, want 0", got)
	}

	// 2. Owner answer while offline stays pending and flushes on reconnect.
	ds.bridges.disconnect("b-t3")
	q2 := bridge.SyncInteraction{
		ExternalSessionID: "ext-live-1",
		ExternalRequestID: "req-outbox",
		State:             interactionPending,
		Questions:         []bridge.InteractionQuestion{{ID: "q1", Prompt: "Ship it?"}},
	}
	if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{Interactions: []bridge.SyncInteraction{q2}}); err != nil {
		t.Fatal(err)
	}
	q2ID := externalInteractionID(startedThreadID, "req-outbox")
	q2Rec, err := ds.Get(ctx, vocabulary.KindLLMInteraction, q2ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMInteraction, q2ID, substrate.PatchInput{
		Properties: map[string]any{
			"state":   interactionAnswered,
			"answers": []any{map[string]any{"question": "q1", "selected": []any{"yes"}}},
		},
		IfVersion: &q2Rec.Version,
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "q2 pending while offline", func() bool {
		rec, err := ds.Get(ctx, vocabulary.KindLLMInteraction, q2ID)
		return err == nil && rec.Properties["deliveryState"] == interactionDeliveryPending
	})
	conn2 := newFakeBridgeConn()
	if err := ds.AcceptBridge(ctx, tok, conn2); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "q2 flushed on reconnect", func() bool {
		rec, err := ds.Get(ctx, vocabulary.KindLLMInteraction, q2ID)
		return err == nil && rec.Properties["deliveryState"] == interactionDeliveryDelivered
	})

	// 3. repliesTo forwards via OpSend.RepliesTo with zero OpRespond.
	q3 := bridge.SyncInteraction{
		ExternalSessionID: "ext-live-1",
		ExternalRequestID: "req-words",
		State:             interactionPending,
		Questions:         []bridge.InteractionQuestion{{ID: "q1", Prompt: "Which color?"}},
	}
	if _, err := ds.SyncBridgeData(ctx, "b-t3", bridge.SyncPayload{Interactions: []bridge.SyncInteraction{q3}}); err != nil {
		t.Fatal(err)
	}
	q3ID := externalInteractionID(startedThreadID, "req-words")
	gotRepliesTo := make(chan string, 1)
	conn2.onSend = func(cmd bridge.SendCommand) (bridge.SendResult, error) {
		gotRepliesTo <- cmd.RepliesTo
		return bridge.SendResult{Accepted: true}, nil
	}
	rCtx, rCancel := context.WithCancel(ctx)
	go func() {
		_, _ = ds.ChatAgent(rCtx, substrate.ActorPerson, extTestPkg+"/t3", substrate.ChatInput{
			Thread:    startedThreadID,
			Message:   "teal",
			MessageID: "reply-m1",
			RepliesTo: q3ID,
		}, nil)
	}()
	select {
	case rt := <-gotRepliesTo:
		if rt != "req-words" {
			t.Fatalf("OpSend.RepliesTo = %q, want req-words", rt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for OpSend")
	}
	rCancel()
	for _, c := range conn2.recorded() {
		if c.Op == bridge.OpRespond && c.Payload.(bridge.RespondCommand).ExternalRequestID == "req-words" {
			t.Fatal("repliesTo unexpectedly triggered OpRespond")
		}
	}

	// Refusals: CallAgent, ContinueAgentTurn, override, trigger, judge.
	if _, err := ds.CallAgent(ctx, extTestPkg+"/t3", "hi"); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("CallAgent(external) = %v, want ErrValidation", err)
	}
	if _, err := ds.ContinueAgentTurn(ctx, substrate.ActorPerson, startedThreadID, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("ContinueAgentTurn(external) = %v, want ErrValidation", err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride,
		ID:   "ext-ov",
		Properties: map[string]any{
			"agent": vocabulary.RecordPath(kindAgent, extTestPkg+"/t3"),
		},
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("agentoverride(external) = %v, want ErrValidation", err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		maps.Clone(map[string]any{
			"kind":     "substrate.reamde.dev/core/trigger",
			"metadata": map[string]any{"id": extTestPkg + "/bad-trig"},
			"data": map[string]any{
				"authority": "ext.test.dev",
				"package":   "ext",
				"on":        map[string]any{"kind": extTestPkg + "/item", "ops": []any{"put"}},
				"callable":  map[string]any{"agent": extTestPkg + "/t3"},
			},
		}),
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("trigger targeting external agent = %v, want ErrValidation", err)
	}
	if _, _, err := ds.runJudge(ctx, &substrate.Record{ID: "r1", Properties: map[string]any{}}, &policyRule{judge: extTestPkg + "/t3"}); err == nil || !strings.Contains(err.Error(), "external") {
		t.Fatalf("runJudge(external) = %v, want external refusal", err)
	}
}

func TestExternalAgentBackfillReadThroughAcrossBatches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	putExternalTestProvider(t, ds)
	installExternalTestAgents(t, ds)
	putBridgeRecord(t, ds, "b-bf", extTestPkg+"/t3", "t3", true)
	if _, err := ds.NewBridgeToken(ctx, substrate.ActorPerson, "b-bf"); err != nil {
		t.Fatal(err)
	}

	// 1. Thread batch alone creates the threadmark without readThrough.
	res, err := ds.SyncBridgeData(ctx, "b-bf", bridge.SyncPayload{
		Backfill: true,
		Threads: []bridge.SyncThread{{
			ExternalSessionID: "bf-root",
			Status:            threadOK,
			Subject:           "Backfill root",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Mappings) != 1 {
		t.Fatalf("expected 1 mapping, got %d", len(res.Mappings))
	}
	rootID := res.Mappings[0].ThreadID
	ownerID := actorID(ds.personActorFor(ds.ownerPersonCtx(ctx), substrate.ActorPerson))
	markID := rootID + "." + ownerID

	// 2. Subsequent message batch advances readThrough to the newest assistant message.
	if _, err := ds.SyncBridgeData(ctx, "b-bf", bridge.SyncPayload{
		Backfill: true,
		Messages: []bridge.SyncMessage{
			{ExternalSessionID: "bf-root", ExternalItemID: "i1", Role: "user", Content: "hi"},
			{ExternalSessionID: "bf-root", ExternalItemID: "i2", Role: "assistant", Content: "hello"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	mark, err := ds.Get(ctx, typeThreadMark, markID)
	if err != nil {
		t.Fatalf("get threadmark: %v", err)
	}
	wantMsg := externalMessageID(rootID, "i2")
	if got := propRefID(mark.Properties[propMarkReadThrough]); got != wantMsg {
		t.Fatalf("threadmark readThrough = %q, want %q", got, wantMsg)
	}

	// 3. A second message batch advances readThrough further.
	if _, err := ds.SyncBridgeData(ctx, "b-bf", bridge.SyncPayload{
		Backfill: true,
		Messages: []bridge.SyncMessage{
			{ExternalSessionID: "bf-root", ExternalItemID: "i3", Role: "assistant", Content: "follow-up"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	mark2, err := ds.Get(ctx, typeThreadMark, markID)
	if err != nil {
		t.Fatalf("get threadmark after second batch: %v", err)
	}
	wantMsg2 := externalMessageID(rootID, "i3")
	if got := propRefID(mark2.Properties[propMarkReadThrough]); got != wantMsg2 {
		t.Fatalf("threadmark readThrough = %q, want %q", got, wantMsg2)
	}
}
