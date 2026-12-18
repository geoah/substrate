package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type fakeLiveSession struct {
	mu       sync.Mutex
	cfg      live.Config
	audioIn  [][]byte
	textsIn  []string
	toolResp []live.ToolResponse
	closed   bool
	events   chan live.Event
}

func newFakeLiveSession(cfg live.Config) *fakeLiveSession {
	ch := make(chan live.Event, 32)
	ch <- live.Event{Kind: live.EventReady}
	return &fakeLiveSession{
		cfg:    cfg,
		events: ch,
	}
}

func (s *fakeLiveSession) SendAudio(_ context.Context, pcm16 []byte) error {
	s.mu.Lock()
	s.audioIn = append(s.audioIn, append([]byte(nil), pcm16...))
	s.mu.Unlock()
	return nil
}

func (s *fakeLiveSession) SendAudioEnd(context.Context) error { return nil }

func (s *fakeLiveSession) SendText(_ context.Context, text string, _ bool) error {
	s.mu.Lock()
	s.textsIn = append(s.textsIn, text)
	s.mu.Unlock()
	return nil
}

func (s *fakeLiveSession) SendToolResponse(_ context.Context, resp live.ToolResponse) error {
	s.mu.Lock()
	s.toolResp = append(s.toolResp, resp)
	s.mu.Unlock()
	return nil
}

func (s *fakeLiveSession) Events() <-chan live.Event { return s.events }

func (s *fakeLiveSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.events)
	}
	return nil
}

func (s *fakeLiveSession) push(ev live.Event) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if !closed {
		s.events <- ev
	}
}

func (s *fakeLiveSession) toolResponses() []live.ToolResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]live.ToolResponse(nil), s.toolResp...)
}

func (s *fakeLiveSession) texts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.textsIn...)
}

func readClientEventsUntil(t *testing.T, ch <-chan substrate.VoiceServerFrame, timeout time.Duration, pred func(ev map[string]any) bool) []map[string]any {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	var seen []map[string]any
	for {
		select {
		case f, ok := <-ch:
			if !ok {
				t.Fatalf("voice session event channel closed before condition; seen=%v", seen)
			}
			if f.Binary {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal(f.JSON, &m); err != nil {
				continue
			}
			seen = append(seen, m)
			if pred(m) {
				return seen
			}
		case <-deadline.C:
			t.Fatalf("timed out after %v waiting for client event; seen=%v", timeout, seen)
		}
	}
}

func TestVoiceDailyRollingThreadAndTextContinuation(t *testing.T) {
	sessions := make(chan *fakeLiveSession, 3)
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		fs := newFakeLiveSession(cfg)
		sessions <- fs
		return fs, nil
	}

	fake := newFakeLLM(t)
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()

	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	}); err != nil {
		t.Fatalf("patch gemini: %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "anthropic", substrate.PatchInput{
		Properties: map[string]any{
			"wire":    "openai",
			"baseURL": fake.srv.URL,
			"apiKey":  "owner-anthropic-key",
		},
	}); err != nil {
		t.Fatalf("patch anthropic: %v", err)
	}

	mossAg, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil {
		t.Fatalf("resolve moss: %v", err)
	}
	primaryPC, primaryModel, err := ds.resolveAgentProvider(ctx, mossAg, "")
	if err != nil {
		t.Fatalf("resolve moss primary provider: %v", err)
	}

	putInstruction(t, ds, mossAg.Identity(), "Use short date formats.", nil)
	// Open session 1: should create daily voice thread preserving Moss's primary text model.
	s1, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.VoiceSessionRequest{
		Timezone: "America/New_York",
	})
	if err != nil {
		t.Fatalf("OpenVoiceSession 1: %v", err)
	}
	ready1 := s1.Ready()
	if ready1.Resumed {
		t.Fatalf("first session should not be resumed")
	}
	if ready1.Voice != "Aoede" {
		t.Fatalf("ready1.Voice = %q, want Aoede", ready1.Voice)
	}

	up1 := <-sessions

	if up1.cfg.Model != "gemini-4-live" || !strings.Contains(up1.cfg.SystemPrompt, "Use short date formats.") || !strings.Contains(up1.cfg.SystemPrompt, engineGuidance) ||
		!strings.Contains(up1.cfg.SystemPrompt, "America/New_York") || !strings.Contains(up1.cfg.SystemPrompt, "ask_moss") ||
		!strings.Contains(up1.cfg.SystemPrompt, kindsCatalogue(ds.registry().Kinds(), mossAg.Reads.Kinds)) {
		t.Fatal("live configuration is missing Moss context or voice guidance")
	}
	for _, decl := range up1.cfg.Tools {
		if !decl.NonBlocking {
			t.Fatalf("blocking voice tool: %s", decl.Name)
		}
	}
	for _, part := range []string{"Mor", "ning", " Moss", " Moss"} {
		up1.push(live.Event{Kind: live.EventInputTranscript, Text: part})
	}
	up1.push(live.Event{Kind: live.EventInputTranscript, Final: true})
	up1.push(live.Event{Kind: live.EventOutputTranscript, Text: "Good morning! How can I help?", Final: true})
	up1.push(live.Event{Kind: live.EventTurnComplete})
	readClientEventsUntil(t, s1.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "turn.complete"
	})
	up1.push(live.Event{Kind: live.EventGoAway})
	select {
	case next := <-sessions:
		if len(next.cfg.History) != 2 || next.cfg.History[1].Text != "Good morning! How can I help?" {
			t.Fatal("fresh connection lost the turns committed during this session")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no fresh connection after goAway")
	}
	_ = s1.Close()

	th := threadProps(t, ds, ready1.ThreadID)
	if th["mode"] != agentModeChat {
		t.Fatalf("thread mode = %v, want chat", th["mode"])
	}
	if th["provider"] != primaryPC.id || th["model"] != primaryModel {
		t.Fatalf("thread primary provider/model = (%v, %v), want (%s, %s)", th["provider"], th["model"], primaryPC.id, primaryModel)
	}
	if th["liveProvider"] != "gemini" || th["liveModel"] != defaultGeminiLiveAudioModel || th["liveVoice"] != "Aoede" {
		t.Fatalf("thread live metadata unexpected: %+v", th)
	}
	if th["voiceDate"] == "" {
		t.Fatal("thread voiceDate missing")
	}

	// Open session 2 same day with empty ThreadID: should reuse same ThreadID.
	s2, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.VoiceSessionRequest{
		Timezone: "America/New_York",
	})
	if err != nil {
		t.Fatalf("OpenVoiceSession 2: %v", err)
	}
	ready2 := s2.Ready()
	if !ready2.Resumed || ready2.ThreadID != ready1.ThreadID {
		t.Fatalf("second session = (%v, %s), want resumed %s", ready2.Resumed, ready2.ThreadID, ready1.ThreadID)
	}
	up2 := <-sessions
	if len(up2.cfg.History) < 2 {
		t.Fatalf("expected hydrated history on reopened voice session, got %+v", up2.cfg.History)
	}
	if !strings.HasPrefix(up2.cfg.History[0].Text, "Morning Moss Moss\n\n<turn_context>") {
		t.Fatalf("transcript chunks corrupted: %q", up2.cfg.History[0].Text)
	}
	_ = s2.Close()

	// Continue the SAME thread in text chat via ChatAgent!
	fake.scripts[primaryModel] = []fakeTurn{{content: "Sure, picking up right where we left off."}}
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.ChatInput{
		Thread:  ready1.ThreadID,
		Message: "Follow up in text",
	}, nil)
	if err != nil {
		t.Fatalf("ChatAgent follow-up on voice thread: %v", err)
	}
	if res.Thread != ready1.ThreadID || !strings.Contains(res.Reply, "picking up right where we left off") {
		t.Fatalf("unexpected ChatAgent result: %+v", res)
	}
}

func TestVoiceAskMossDualBrain(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	fake := newFakeLLM(t)
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()

	ctx := context.Background()
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	})
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "anthropic", substrate.PatchInput{
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "owner-anth-key"},
	})

	mossAg, _ := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	_, primaryModel, err := ds.resolveAgentProvider(ctx, mossAg, "")
	if err != nil {
		t.Fatalf("resolve primary model: %v", err)
	}
	fake.scripts[primaryModel] = []fakeTurn{{content: "Analysis complete: three tasks due."}}

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	up.push(live.Event{
		Kind: live.EventToolCall,
		Calls: []live.ToolCall{{
			ID:   "call-moss-1",
			Name: "ask_moss",
			Args: map[string]any{"task": "Check my tasks", "summary": "Checking tasks"},
		}},
	})

	seen := readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "moss.done"
	})
	var sawWorking bool
	for _, ev := range seen {
		if ev["type"] == "moss.working" {
			sawWorking = true
		}
	}
	if !sawWorking {
		t.Fatalf("expected moss.working event, got %v", seen)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resps := up.toolResponses()
		if len(resps) > 0 {
			if resps[0].Scheduling != live.ScheduleWhenIdle || resps[0].CallID != "call-moss-1" {
				t.Fatalf("unexpected tool response: %+v", resps[0])
			}
			reply, _ := resps[0].Output["reply"].(string)
			if !strings.Contains(reply, "Analysis complete") {
				t.Fatalf("unexpected ask_moss output reply: %+v", resps[0].Output)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for upstream ask_moss tool response")
}

func TestVoiceSpokenApprovalAndDenial(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ctx := context.Background()
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	})

	mossAg, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil {
		t.Fatalf("resolve moss: %v", err)
	}

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()
	threadID := sess.Ready().ThreadID
	threadPath := vocabulary.RecordPath(typeThread, threadID)

	landApproval := func(id, note string) {
		t.Helper()
		txCtx := substrate.WithOnBehalfOf(ctx, substrate.ActorPerson)
		err := ds.runRecordTx(txCtx, substrate.Actor(mossAg.Actor()), exemptConversation, func(t *txn) error {
			t.approvalLoop = true
			_, err := t.put(substrate.PutInput{
				Kind: vocabulary.KindLLMApproval,
				ID:   id,
				Properties: map[string]any{
					msgRelThread: threadPath,
					"agent":      vocabulary.RecordPath(kindAgent, mossAg.Identity()),
					"function":   vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionWrite),
					"tool":       "write",
					"toolCallId": "tc-" + id,
					"arguments": map[string]any{
						"action":     "put",
						"kind":       "substrate.reamde.dev/llm/memory",
						"id":         "mem-" + id,
						"properties": map[string]any{"title": "Voice test memory", "body": note},
					},
				},
			})
			return err
		})
		if err != nil {
			t.Fatalf("land approval %s: %v", id, err)
		}
	}

	// Land first pending approval -> client receives approval.pending.
	landApproval("voice-appr-1", "Remember dentist at 3pm")
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.pending" && ev["id"] == "voice-appr-1"
	})

	// A partial transcript flushed by a boundary is not consent.
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Yes"})
	up.push(live.Event{Kind: live.EventTurnComplete})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "turn.complete" })
	if approvalRow(t, ds, "voice-appr-1").States[propApprovalState] != approvalPending {
		t.Fatal("partial speech approved a request")
	}

	// Unclear phrase must NOT approve!
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "maybe hold on a second", Final: true})
	up.push(live.Event{Kind: live.EventTurnComplete})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "turn.complete"
	})
	if st := approvalRow(t, ds, "voice-appr-1").States[propApprovalState]; st != approvalPending {
		t.Fatalf("unclear phrase moved approval state to %q, want pending", st)
	}

	// Explicit spoken approval transitions llm/approval with approvedVia: "voice".
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Yes, approve it!", Final: true})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.resolved" && ev["id"] == "voice-appr-1" && ev["via"] == "voice"
	})
	row1 := approvalRow(t, ds, "voice-appr-1")
	if row1.Props["approvedVia"] != "voice" {
		t.Fatalf("approval 1 approvedVia = %v, want voice", row1.Props["approvedVia"])
	}
	if row1.States[propApprovalState] == approvalPending || row1.States[propApprovalState] == approvalDenied {
		t.Fatalf("approval 1 unexpected state %q", row1.States[propApprovalState])
	}

	// The owner starts a sentence before the next request is announced.
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Yes"})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "transcript.user" && ev["final"] == false })
	landApproval("voice-appr-2", "Never mind this one")
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.pending" && ev["id"] == "voice-appr-2"
	})
	up.push(live.Event{Kind: live.EventInputTranscript, Final: true})
	up.push(live.Event{Kind: live.EventTurnComplete})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "turn.complete" })
	if approvalRow(t, ds, "voice-appr-2").States[propApprovalState] != approvalPending {
		t.Fatal("existing utterance approved a new request")
	}
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "No, deny it.", Final: true})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.resolved" && ev["id"] == "voice-appr-2" && ev["to"] == approvalDenied
	})
	row2 := approvalRow(t, ds, "voice-appr-2")
	if row2.States[propApprovalState] != approvalDenied || row2.Props["approvedVia"] != "voice" {
		t.Fatalf("approval 2 = (state=%q, approvedVia=%v), want (denied, voice)", row2.States[propApprovalState], row2.Props["approvedVia"])
	}
}

func TestVoiceBargeInPersistsCutByAndSpokenMs(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ctx := context.Background()
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	})

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, "substrate.reamde.dev/assistant/moss", substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Stream long transcript and 48,000 bytes (1000ms at 24kHz PCM16).
	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "one two three four five six seven eight nine ten"})
	up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 48000), SampleRate: 24000})

	// Wait for binary frame to arrive at client.
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case f := <-sess.Events():
			if f.Binary && f.Epoch == 1 {
				goto sendBargeIn
			}
		case <-deadline.C:
			t.Fatal("timed out waiting for binary epoch-1 audio")
		}
	}

sendBargeIn:
	if err := sess.SendControl(map[string]any{"type": "barge_in", "playedMs": 500}); err != nil {
		t.Fatalf("SendControl barge_in: %v", err)
	}
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "turn.interrupted" && ev["epoch"] == float64(2) && ev["playedMs"] == float64(500)
	})

	// Late samples from the interrupted response must not be tagged as
	// the new response, but the first samples after the boundary must play.
	up.push(live.Event{Kind: live.EventAudioOut, PCM: []byte{1, 1}})
	up.push(live.Event{Kind: live.EventTurnComplete})
	up.push(live.Event{Kind: live.EventAudioOut, PCM: []byte{2, 2}})
	for {
		select {
		case f := <-sess.Events():
			if !f.Binary {
				continue
			}
			if f.Epoch != 2 || f.Payload[0] != 2 {
				t.Fatalf("stale audio: %+v", f)
			}
		case <-deadline.C:
			t.Fatal("missing audio after interruption")
		}
		break
	}

	rows, err := ds.threadRows(ctx, sess.Ready().ThreadID)
	if err != nil {
		t.Fatalf("threadRows: %v", err)
	}
	var found bool
	for _, r := range rows {
		if r.props["role"] == "assistant" && r.props["modality"] == "voice" {
			found = true
			if r.props["cutBy"] != "bargein" {
				t.Fatalf("cutBy = %v, want bargein", r.props["cutBy"])
			}
			if voiceAnyInt(r.props["spokenMs"]) != 500 {
				t.Fatalf("spokenMs = %v, want 500", r.props["spokenMs"])
			}
			content, _ := r.props["content"].(string)
			if content == "" || strings.Contains(content, "ten") {
				t.Fatalf("expected truncated transcript at ~50%%, got %q", content)
			}
		}
	}
	if !found {
		t.Fatal("expected interrupted assistant voice message in thread")
	}
}

func TestVoiceOperatorBillingSlotVoice(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	cfg := &operatordefaults.Config{
		LLM: map[string]*operatordefaults.LLM{
			"gemini": {
				ID:          "gemini",
				Wire:        llm.WireOpenAI,
				LiveWire:    substrate.VoiceWireGeminiLive,
				LiveBaseURL: "wss://example.invalid/live",
				APIKey:      operatordefaults.NewSecret(operatorTestKey),
				Models: []operatordefaults.Model{{
					Model:            defaultGeminiLiveAudioModel,
					Live:             true,
					InputPer1M:       "0.50",
					OutputPer1M:      "2.00",
					InputAudioPer1M:  "10.00",
					OutputAudioPer1M: "20.00",
				}},
				MaxLiveSeconds: 300,
			},
		},
		Budget: operatordefaults.Budget{CentsPerDay: 1000},
	}

	ds := openInternalDataset(t,
		WithLLMProviderSeed(true),
		WithRecordSeed(true),
		WithOperatorDefaults(cfg, "ExampleVoice"),
		WithTestLiveDialer(dialer),
	)
	clock := &testClock{now: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)}
	ds.svc.operatorNow = clock.Now

	ctx := context.Background()
	caps, err := ds.VoiceCapabilities(ctx)
	if err != nil {
		t.Fatalf("VoiceCapabilities: %v", err)
	}
	var mossCap *substrate.VoiceAgentCapability
	for i := range caps.Agents {
		if caps.Agents[i].Agent == "substrate.reamde.dev/assistant/moss" {
			mossCap = &caps.Agents[i]
			break
		}
	}
	if mossCap == nil || !mossCap.Ready || mossCap.Source != "operator" {
		t.Fatalf("moss capability = %+v, want ready operator source", mossCap)
	}

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossCap.Agent, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession operator: %v", err)
	}
	// Open reservation should exist under SlotVoice.
	openLedger := operatorLedger(t, ds)
	if len(openLedger) != 1 || openLedger[0].slot != substrate.SlotVoice || openLedger[0].settled != -1 {
		t.Fatalf("open operator ledger = %+v, want 1 open SlotVoice reservation", openLedger)
	}

	// 100,000 audio input tokens ($1.00 = 100 cents) + 100,000 audio output tokens ($2.00 = 200 cents) = 300 cents.
	up.push(live.Event{
		Kind:  live.EventUsage,
		Usage: &live.Usage{InputAudioTokens: 100000, OutputAudioTokens: 100000, InputTokens: 100000, OutputTokens: 100000},
	})
	time.Sleep(50 * time.Millisecond)
	_ = sess.Close()

	settledLedger := operatorLedger(t, ds)
	if len(settledLedger) != 1 || settledLedger[0].slot != substrate.SlotVoice || settledLedger[0].settled < 299 || settledLedger[0].settled > 301 {
		t.Fatalf("settled operator ledger = %+v, want SlotVoice ~300 cents", settledLedger)
	}
	globalTotals(t, ds.db, clock.Now(), 300, 1, 200000)
}

func TestVoiceFastQueryPersistsNativeToolRows(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ctx := context.Background()
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	})

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, "substrate.reamde.dev/assistant/moss", substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Unfinalized spoken input followed directly by a tool call must flush user turn first.
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "List my providers", Final: false})
	time.Sleep(30 * time.Millisecond)
	up.push(live.Event{
		Kind: live.EventToolCall,
		Calls: []live.ToolCall{{
			ID:   "call-q-1",
			Name: "query",
			Args: map[string]any{"kind": "substrate.reamde.dev/llm/provider", "first": 5},
		}},
	})

	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["final"] == true && ev["messageId"] != nil
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(up.toolResponses()) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(up.toolResponses()) == 0 {
		t.Fatal("timed out waiting for query tool response")
	}

	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "You have Gemini configured.", Final: true})
	up.push(live.Event{Kind: live.EventTurnComplete})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "turn.complete"
	})

	rows, err := ds.threadRows(ctx, sess.Ready().ThreadID)
	if err != nil {
		t.Fatalf("threadRows: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("expected 4 persisted rows (user, assistant toolCall, tool, assistant), got %d", len(rows))
	}
	if rows[0].props["role"] != "user" || rows[0].props["content"] != "List my providers" || rows[0].props["modality"] != "voice" {
		t.Fatalf("row[0] = %+v, want user voice row first", rows[0].props)
	}
	calls := objectRows(rows[1].props["toolCalls"])
	wantCallable := vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionQuery)
	if rows[1].props["role"] != "assistant" || rows[1].props["modality"] != "voice" || len(calls) != 1 ||
		calls[0]["id"] != "call-q-1" || calls[0]["name"] != "query" || calls[0]["callable"] != wantCallable {
		t.Fatalf("row[1] = %+v, want native toolCalls row with callable %s", rows[1].props, wantCallable)
	}
	if rows[2].props["role"] != "tool" || rows[2].props["modality"] != "voice" ||
		rows[2].props["toolCallId"] != "call-q-1" || rows[2].props["ok"] != true ||
		rows[2].props["callable"] != wantCallable || rows[2].props["ran"] == nil {
		t.Fatalf("row[2] = %+v, want tool result row", rows[2].props)
	}
	if rows[3].props["role"] != "assistant" || rows[3].props["content"] != "You have Gemini configured." {
		t.Fatalf("row[3] = %+v, want final spoken reply", rows[3].props)
	}
	th := threadProps(t, ds, sess.Ready().ThreadID)
	if voiceAnyInt(th["toolCalls"]) != 1 {
		t.Fatalf("thread toolCalls = %v, want 1", th["toolCalls"])
	}

	// Changing tool review in the same chat also applies to the live session.
	if err := ds.runRecordTx(ctx, substrate.ActorPerson, exemptConversation, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: typeThread, ID: sess.Ready().ThreadID}, substrate.PatchInput{Properties: map[string]any{"autonomy": "ask"}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{{ID: "call-q-2", Name: "query", Args: map[string]any{"kind": typeProvider}}}})
	waitFor(t, "voice review refusal", func() bool { return len(up.toolResponses()) >= 2 })
	if got := up.toolResponses()[1].Output; got["error"] == nil || voiceAnyInt(threadProps(t, ds, sess.Ready().ThreadID)["toolCalls"]) != 1 {
		t.Fatalf("voice bypassed review: %v", got)
	}
}

func TestVoiceAskMossContinuesWithoutDuplicateUserRow(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	fake := newFakeLLM(t)
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()

	ctx := context.Background()
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	})
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "anthropic", substrate.PatchInput{
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "owner-anth-key"},
	})

	mossAg, _ := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	_, primaryModel, err := ds.resolveAgentProvider(ctx, mossAg, "")
	if err != nil {
		t.Fatalf("resolve primary model: %v", err)
	}
	fake.scripts[primaryModel] = []fakeTurn{{content: "Three items due today."}}

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Summarize open items", Final: true})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["final"] == true
	})

	up.push(live.Event{
		Kind: live.EventToolCall,
		Calls: []live.ToolCall{{
			ID:   "call-moss-cont",
			Name: "ask_moss",
			Args: map[string]any{"task": "Summarize open items", "summary": "Checking open items"},
		}},
	})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "moss.done"
	})

	rows, err := ds.threadRows(ctx, sess.Ready().ThreadID)
	if err != nil {
		t.Fatalf("threadRows: %v", err)
	}
	userCount := 0
	var sawMossReply bool
	for _, r := range rows {
		if r.props["role"] == "user" {
			userCount++
		}
		if r.props["role"] == "assistant" && strings.Contains(r.content(), "Three items due today.") {
			sawMossReply = true
		}
	}
	if userCount != 1 {
		t.Fatalf("expected exactly 1 user message row after ContinueAgentTurn, got %d", userCount)
	}
	if !sawMossReply {
		t.Fatal("expected assistant reply from ContinueAgentTurn on voice thread")
	}
}

func TestVoiceApprovalResolvedViaUI(t *testing.T) {
	var up *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}

	fake := newFakeLLM(t)
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	ctx := context.Background()
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	})
	_, _ = ds.Patch(ctx, substrate.ActorPerson, typeProvider, "anthropic", substrate.PatchInput{
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "owner-anth-key"},
	})

	mossAg, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil {
		t.Fatalf("resolve moss: %v", err)
	}
	_, primaryModel, err := ds.resolveAgentProvider(ctx, mossAg, "")
	if err != nil {
		t.Fatalf("resolve primary model: %v", err)
	}
	fake.scripts[primaryModel] = []fakeTurn{{content: "Saved that memory."}}

	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossAg.Identity(), substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("OpenVoiceSession: %v", err)
	}
	defer func() { _ = sess.Close() }()
	threadPath := vocabulary.RecordPath(typeThread, sess.Ready().ThreadID)

	txCtx := substrate.WithOnBehalfOf(ctx, substrate.ActorPerson)
	if err := ds.runRecordTx(txCtx, substrate.Actor(mossAg.Actor()), exemptConversation, func(t *txn) error {
		t.approvalLoop = true
		_, err := t.put(substrate.PutInput{
			Kind: vocabulary.KindLLMApproval,
			ID:   "voice-appr-ui",
			Properties: map[string]any{
				msgRelThread: threadPath,
				"agent":      vocabulary.RecordPath(kindAgent, mossAg.Identity()),
				"function":   vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionWrite),
				"tool":       "write",
				"toolCallId": "tc-voice-appr-ui",
				"arguments": map[string]any{
					"op":         "put",
					"kind":       "substrate.reamde.dev/llm/memory",
					"id":         "mem-voice-ui",
					"properties": map[string]any{"text": "Approved in UI"},
				},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("land approval: %v", err)
	}

	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.pending" && ev["id"] == "voice-appr-ui"
	})

	ver := approvalRow(t, ds, "voice-appr-ui").Version
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMApproval, "voice-appr-ui", substrate.PatchInput{
		IfVersion: &ver,
		Properties: map[string]any{
			propApprovalState: approvalApproved,
		},
	}); err != nil {
		t.Fatalf("approve via UI patch: %v", err)
	}

	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		to, _ := ev["to"].(string)
		return ev["type"] == "approval.resolved" && ev["id"] == "voice-appr-ui" && ev["via"] == "ui" &&
			(to == approvalApproved || to == approvalRunning || to == approvalDone)
	})

	deadline := time.Now().Add(2 * time.Second)
	var sawUpstreamNote bool
	for time.Now().Before(deadline) {
		for _, txt := range up.texts() {
			if strings.Contains(txt, "voice-appr-ui") && strings.Contains(txt, "via UI") {
				sawUpstreamNote = true
				break
			}
		}
		if sawUpstreamNote {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !sawUpstreamNote {
		t.Fatalf("expected upstream note notifying UI resolution, got %v", up.texts())
	}
}

func TestVoiceAudioBeforeTranscriptCommit(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "test-gemini"}}); err != nil {
		t.Fatal(err)
	}
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	blocked := make(chan struct{})
	release := sync.OnceFunc(func() { close(blocked) })
	defer release()
	vs := sess.(*voiceSession)
	vs.turnStateMu.Lock()
	vs.userWriteDone = blocked
	vs.turnStateMu.Unlock()
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Hi", Final: true})
	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "Hel"})
	up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 480)})
	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "lo!", Final: true})
	up.push(live.Event{Kind: live.EventTurnComplete})
	deadline := time.After(2 * time.Second)
	for {
		select {
		case f := <-sess.Events():
			if !f.Binary {
				if strings.Contains(string(f.JSON), "transcript.assistant") {
					t.Fatal("text shown before sound")
				}
				continue
			}
		case <-deadline:
			t.Fatal("transcript storage blocked first audio")
		}
		break
	}
	release()
	events := readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "turn.complete" })
	finals := 0
	for _, ev := range events {
		if ev["type"] == "transcript.assistant" && ev["final"] == true {
			finals++
			if ev["text"] != "Hello!" || ev["messageId"] == nil {
				t.Fatalf("incomplete final: %+v", ev)
			}
		}
	}
	if finals != 1 {
		t.Fatalf("got %d final events", finals)
	}
	// The client may interrupt buffered playback after the response was
	// committed. This must not append a second, empty assistant row.
	if err := sess.SendControl(map[string]any{"type": "barge_in", "playedMs": 5}); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendControl(map[string]any{"type": "text", "text": "Typed follow-up"}); err != nil {
		t.Fatal(err)
	}
	rows, err := ds.threadRows(ctx, sess.Ready().ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[2].props["modality"] != "text" || rows[2].content() != "Typed follow-up" {
		t.Fatal("typed follow-up must be one text message on the same thread")
	}
}

func TestVoiceCanceledHandoffNeverStarts(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "test-gemini"}}); err != nil {
		t.Fatal(err)
	}
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	vs := sess.(*voiceSession)
	blocked := make(chan struct{})
	release := sync.OnceFunc(func() { close(blocked) })
	defer release()
	vs.turnStateMu.Lock()
	vs.userWriteDone = blocked
	vs.turnStateMu.Unlock()
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Check my tasks", Final: true})
	up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{{ID: "cancel", Name: "ask_moss", Args: map[string]any{"task": "Check my tasks"}}}})
	up.push(live.Event{Kind: live.EventToolCallCancel, CancelIDs: []string{"cancel"}})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "tool.cancel" })
	release()
	up.push(live.Event{Kind: live.EventTurnComplete})
	events := readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "turn.complete" })
	for _, ev := range events {
		if ev["type"] == "moss.working" {
			t.Fatal("canceled handoff started")
		}
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if len(up.toolResponses()) != 0 {
		t.Fatal("canceled handoff answered")
	}
}

func TestVoiceOperatorKeepsPreviousMossModel(t *testing.T) {
	const prior = "gemini-2.5-flash-native-audio-latest"
	cfg := &operatordefaults.Config{LLM: map[string]*operatordefaults.LLM{"gemini": {
		ID: "gemini", Wire: llm.WireOpenAI, LiveWire: substrate.VoiceWireGeminiLive,
		APIKey: operatordefaults.NewSecret(operatorTestKey),
		Models: []operatordefaults.Model{{Model: prior, Live: true, InputAudioPer1M: "3", OutputAudioPer1M: "12"}},
	}}, Budget: operatordefaults.Budget{CentsPerDay: 1000}}
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithOperatorDefaults(cfg, "ExampleVoice"))
	moss, err := ds.registry().ResolveAgent(mossID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ds.resolveVoiceConfig(context.Background(), moss)
	if err != nil || !got.ready || got.model != prior || got.source != "operator" {
		t.Fatalf("operator model=%q ready=%v, err=%v", got.model, got.ready, err)
	}
}

func TestVoiceConcurrentDeviceCallsAndCancellation(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "test-gemini"}}); err != nil {
		t.Fatal(err)
	}
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{
		ClientTools: []substrate.VoiceClientTool{{Name: "show_card"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{
		{ID: "a", Name: "show_card"}, {ID: "b", Name: "show_card"},
	}})
	started, delivered, finished := map[string]bool{}, map[string]bool{}, map[string]bool{}
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		id, _ := ev["callId"].(string)
		switch ev["type"] {
		case "moss.progress":
			if ev["state"] != "started" || ev["toolCallId"] != id || started[id] {
				t.Fatalf("bad start: %v", ev)
			}
			started[id] = true
		case "tool.call":
			if !started[id] {
				t.Fatalf("device called without start: %v", ev)
			}
			delivered[id] = true
		}
		return delivered["a"] && delivered["b"]
	})
	up.push(live.Event{Kind: live.EventToolCallCancel, CancelIDs: []string{"a"}})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		if ev["type"] == "moss.progress" {
			if ev["state"] != "finished" || ev["ok"] != false || ev["toolCallId"] != "a" {
				t.Fatalf("bad cancellation: %v", ev)
			}
			finished["a"] = true
		}
		return ev["type"] == "tool.cancel"
	})
	// A late device response cannot revive the canceled call or settle b.
	for _, id := range []string{"a", "b"} {
		if err := sess.SendControl(map[string]any{"type": "tool.result", "callId": id, "output": map[string]any{"shown": true}}); err != nil {
			t.Fatal(err)
		}
	}
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		if ev["type"] != "moss.progress" {
			return false
		}
		id, _ := ev["toolCallId"].(string)
		if ev["state"] != "finished" || ev["ok"] != (id == "b") || finished[id] {
			t.Fatalf("bad finish: %v", ev)
		}
		finished[id] = true
		return finished["a"] && finished["b"]
	})
	deadline := time.Now().Add(2 * time.Second)
	for len(up.toolResponses()) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := up.toolResponses(); len(got) != 1 || got[0].CallID != "b" || got[0].Scheduling != live.ScheduleWhenIdle {
		t.Fatalf("provider responses: %+v", got)
	}
	rows, err := ds.threadRows(ctx, sess.Ready().ThreadID)
	if err != nil || len(rows) != 4 {
		t.Fatalf("got %d persisted rows, want both exchanges: %v", len(rows), err)
	}
	for _, row := range rows {
		if row.role() == "tool" && row.props["ok"] != (row.props["toolCallId"] == "b") {
			t.Fatalf("persisted wrong outcome: %v", row.props)
		}
	}
}

func TestVoiceProactiveSpeechIsSessionLocal(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "test-gemini"}}); err != nil {
		t.Fatal(err)
	}
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	vs := sess.(*voiceSession)
	if !sess.Ready().Proactive || sess.Ready().ProactiveSpeech {
		t.Fatalf("unexpected initial policy: %+v", sess.Ready())
	}
	alert := func(id string) {
		vs.handleControlHubEvent(substrate.VoiceControlEvent{
			Type: "approval.pending", ThreadID: "elsewhere", ID: id, Summary: "private details",
		})
	}
	alert("first")
	if len(up.texts()) != 0 {
		t.Fatal("spoke without opt-in")
	}
	if err := sess.SendControl(map[string]any{"type": "session.preferences", "proactiveSpeech": "yes"}); err == nil {
		t.Fatal("accepted a non-boolean permission")
	}
	for _, enabled := range []bool{true, false} {
		if err := sess.SendControl(map[string]any{"type": "session.preferences", "proactiveSpeech": enabled}); err != nil {
			t.Fatal(err)
		}
		readClientEventsUntil(t, sess.Events(), time.Second, func(ev map[string]any) bool {
			return ev["type"] == "session.preferences" && ev["proactiveSpeech"] == enabled
		})
		if enabled {
			alert("first")
			alert("second")
			alert("second")
		} else {
			alert("third")
		}
	}
	if notes := up.texts(); len(notes) != 1 || strings.Contains(notes[0], "private details") || strings.Contains(notes[0], "elsewhere") {
		t.Fatalf("unexpected cross-thread announcements: %v", notes)
	}
	if _, ok := vs.gate.newestAnnounced(); ok {
		t.Fatal("a generic alert became a spoken approval target")
	}
	err = sess.SendControl(map[string]any{"type": "approval.decide", "id": "second", "decision": "approve"})
	if !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("expected the device decision to be refused before accessing another thread, got %v", err)
	}
	for range 2 {
		if err := sess.SendControl(map[string]any{"type": "barge_in", "epoch": 1}); err != nil {
			t.Fatal(err)
		}
	}
	if vs.epoch.Load() != 2 {
		t.Fatal("duplicate stop advanced the new reply")
	}
}

func TestVoiceOnlyAnnouncesNewJobCompletionsOnce(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "test-gemini"}}); err != nil {
		t.Fatal(err)
	}
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{ProactiveSpeech: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	vs := sess.(*voiceSession)
	// Both rows are written now. Only one job actually finished while
	// this device was connected, even though both started earlier.
	for _, job := range []struct {
		id       string
		finished time.Time
	}{
		{"old", vs.startedAt.Add(-time.Minute)},
		{"new", ds.svc.now()},
	} {
		err := vs.voiceToolTx(func(_ context.Context, tx *txn, threadPath string, turn int64) error {
			_, err := tx.put(substrate.PutInput{Kind: typeMessage, ID: job.id, Properties: map[string]any{
				"thread": threadPath, "turn": turn, "role": "tool", "toolCallId": job.id,
				"name": "query", "ok": true, "content": "{}",
				"job": jobProps(jobCompleted, vs.startedAt.Add(-time.Hour), job.finished),
			}})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		vs.scanCompletedJobs(ctx)
	}
	vs.scanCompletedJobs(ctx)
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		if ev["type"] != "job.completed" {
			return false
		}
		if ev["id"] != "new" || ev["status"] != jobCompleted {
			t.Fatalf("unexpected job completion: %v", ev)
		}
		return true
	})
	deadline := time.Now().Add(time.Second)
	for len(up.texts()) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if notes := up.texts(); len(notes) != 1 || !strings.Contains(notes[0], "finished") {
		t.Fatalf("wanted one new completion, got %v", notes)
	}
}

func TestVoiceAgentEndsSessionAfterSignOff(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "test-gemini"}}); err != nil {
		t.Fatal(err)
	}
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{
		ClientTools: []substrate.VoiceClientTool{{Name: "end_session", Description: "client tool"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	count := 0
	for _, decl := range up.cfg.Tools {
		if decl.Name == "end_session" {
			count++
			if decl.Description == "client tool" {
				t.Fatal("client shadowed session control")
			}
		}
	}
	if count != 1 || !strings.Contains(up.cfg.SystemPrompt, "end_session") {
		t.Fatal("missing sign-off tool or guidance")
	}
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Okay, thank you.", Final: true})
	up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{{ID: "bye", Name: "end_session"}}})
	up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 480)})
	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "You're welcome!", Final: true})
	up.push(live.Event{Kind: live.EventTurnComplete})
	events := readClientEventsUntil(t, sess.Events(), 4*time.Second, func(ev map[string]any) bool { return ev["type"] == "session.ended" })
	var last string
	for _, ev := range events {
		if ev["type"] == "transcript.assistant" && ev["final"] == true {
			last, _ = ev["messageId"].(string)
		}
	}
	if err := sess.SendAudio(substrate.FrameKindPCM16, []byte{1, 2}); !errors.Is(err, substrate.ErrVoiceSessionClosed) {
		t.Fatalf("audio after goodbye: %v", err)
	}
	thread := sess.Ready().ThreadID
	rows, err := ds.threadRows(ctx, thread)
	if err != nil || len(rows) != 2 || rows[0].content() != "Okay, thank you." || rows[1].content() != "You're welcome!" {
		t.Fatalf("incomplete goodbye transcript: %v, %v", rows, err)
	}
	props := threadProps(t, ds, thread)
	if last == "" || referenceID(props["lastMessage"]) != last || props["finishedAt"] == nil {
		t.Fatalf("thread did not settle at %q: %+v", last, props)
	}
}

func TestVoiceScriptApprovalNeedsChat(t *testing.T) {
	var up *fakeLiveSession
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	}))
	ctx := t.Context()
	mustPatchInternal(t, ds, typeProvider, "gemini", map[string]any{"apiKey": "test-gemini"})
	mustPutInternal(t, ds, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer, ID: "worker", Properties: map[string]any{"url": "https://example.com/mcp", "preset": "sandbox"},
	})
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	ag, err := ds.registry().ResolveAgent(mossID)
	if err != nil {
		t.Fatal(err)
	}
	loop := &agentLoop{
		ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: sess.Ready().ThreadID,
		in: agentInvocation{tally: &agentTally{effects: map[string]int{}}},
	}
	call := &toolRun{call: llm.ToolCall{Name: "mcp_worker_run_script_2", ID: "script"}}
	tool := &resolvedMCPTool{serverID: "worker", remoteName: "run_script", targetDigest: "test"}
	out, ok := loop.dispatchMCPApproval(substrate.WithOnBehalfOf(ctx, substrate.ActorPerson), call, tool,
		map[string]any{"script": strings.Repeat("echo private\n", 30)})
	if !ok {
		t.Fatal(out)
	}
	var id string
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		if ev["type"] != "approval.pending" {
			return false
		}
		if ev["summary"] != voiceScriptReview {
			t.Fatalf("voice should direct the owner to chat without reading the script: %v", ev)
		}
		id, _ = ev["id"].(string)
		return true
	})
	waitFor(t, "script review announcement", func() bool {
		item, ok := sess.(*voiceSession).gate.newestAnnounced()
		return ok && item.id == id
	})
	if notes := strings.Join(up.texts(), " "); !strings.Contains(notes, voiceScriptReview) || strings.Contains(notes, "echo private") || strings.Contains(notes, "yes to approve") {
		t.Fatalf("unexpected script announcement: %s", notes)
	}
	err = sess.SendControl(map[string]any{"type": "approval.decide", "id": id, "decision": "approve"})
	if !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("approval through the voice control socket: %v", err)
	}
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Yes, approve it", Final: true})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		msg, _ := ev["message"].(string)
		return ev["type"] == "error" && strings.Contains(msg, voiceScriptReview)
	})
	if approvalRow(t, ds, id).States[propApprovalState] != approvalPending {
		t.Fatal("a voice decision approved a script")
	}
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "No, deny it", Final: true})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.resolved" && ev["id"] == id && ev["to"] == approvalDenied
	})
}

func TestVoiceOperatorLimitUsesTheVoiceKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := &operatordefaults.Config{
		LLM: map[string]*operatordefaults.LLM{
			"anthropic": {
				ID: "anthropic", Wire: llm.WireAnthropic, APIKey: operatordefaults.NewSecret(operatorTestKey),
				Models: []operatordefaults.Model{{Model: "claude-opus-5-5", InputPer1M: "0", OutputPer1M: "0"}}, MaxOutputTokens: 64,
			},
			"gemini": {
				ID: "gemini", Wire: llm.WireOpenAI, LiveWire: substrate.VoiceWireGeminiLive, APIKey: operatordefaults.NewSecret(operatorTestKey),
				Models: []operatordefaults.Model{{Model: defaultGeminiLiveAudioModel, Live: true, InputPer1M: "0", OutputPer1M: "0"}},
			},
		},
		Budget: operatordefaults.Budget{CentsPerDay: 1000, Global: &operatordefaults.GlobalBudget{
			CentsPerDay: 1000, RequestsPerDay: 0, TokensPerDay: 100000, MaxConcurrent: 1,
		}},
	}
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithOperatorDefaults(cfg, "Example"),
		WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
			return newFakeLiveSession(cfg), nil
		}))
	var refusal *substrate.AllowanceError
	if _, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{}); !errors.Is(err, substrate.ErrAllowance) ||
		!errors.As(err, &refusal) || refusal.LimitKind != substrate.LimitPaused || refusal.RetryAt != "" {
		t.Fatalf("operator voice with requests paused: %v", err)
	}
	mustPatchInternal(t, ds, typeProvider, "gemini", map[string]any{"apiKey": "owner-gemini-fixture"})
	sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("own voice key with operator text paused: %v", err)
	}
	_ = sess.Close()
	if n := len(operatorLedger(t, ds)); n != 0 {
		t.Fatalf("own voice key left %d operator reservations", n)
	}
}
