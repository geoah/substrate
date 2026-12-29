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
		!strings.Contains(up1.cfg.SystemPrompt, kindsCatalogue(ds.registry().Kinds(), mossAg.Reads.Kinds, true)) {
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

	if th["subject"] != "Morning Moss Moss" {
		t.Fatalf("thread subject = %v, want the first thing said", th["subject"])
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

// A voice thread is named by the first thing said in it, typed or spoken,
// and neither a later line nor a later call renames it. A name the owner gave
// before anything was said holds.
func TestVoiceThreadIsNamedByTheFirstThingSaid(t *testing.T) {
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		return newFakeLiveSession(cfg), nil
	}
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ctx := context.Background()
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{
		Properties: map[string]any{"apiKey": "owner-gemini-key"},
	}); err != nil {
		t.Fatalf("patch gemini: %v", err)
	}
	moss, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil {
		t.Fatalf("resolve moss: %v", err)
	}
	open := func(req substrate.VoiceSessionRequest) (string, func(string)) {
		t.Helper()
		s, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, moss.Identity(), req)
		if err != nil {
			t.Fatalf("OpenVoiceSession: %v", err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s.Ready().ThreadID, func(text string) {
			t.Helper()
			if err := s.SendControl(map[string]any{"type": "text", "text": text}); err != nil {
				t.Fatalf("send %q: %v", text, err)
			}
		}
	}
	thread := func(id string) *substrate.Record {
		t.Helper()
		rec, err := ds.Get(ctx, typeThread, id)
		if err != nil {
			t.Fatalf("get thread %s: %v", id, err)
		}
		return rec
	}
	wantSubject := func(id, want string) {
		t.Helper()
		if got := thread(id).Properties[propThreadSubject]; got != want {
			t.Fatalf("subject = %v, want %q", got, want)
		}
	}

	id, say := open(substrate.VoiceSessionRequest{NewThread: true})
	if got, _ := thread(id).Properties[propThreadSubject].(string); !strings.HasPrefix(got, voiceSubjectPrefix) {
		t.Fatalf("subject before anything was said = %q, want the placeholder", got)
	}
	say("What is on **tomorrow**?")
	wantSubject(id, "What is on tomorrow?")
	if by, want := subjectManager(thread(id)), actorID(substrate.Actor(moss.Actor())); by != want {
		t.Fatalf("subject set by %q, want the agent %q", by, want)
	}
	say("And the day after?")
	wantSubject(id, "What is on tomorrow?")
	_, again := open(substrate.VoiceSessionRequest{ThreadID: id})
	again("One more thing")
	wantSubject(id, "What is on tomorrow?")

	id, say = open(substrate.VoiceSessionRequest{NewThread: true})
	const owners = voiceSubjectPrefix + "with the plumber"
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeThread, id, substrate.PatchInput{
		Properties: map[string]any{propThreadSubject: owners},
	}); err != nil {
		t.Fatalf("rename: %v", err)
	}
	say("The tap still leaks")
	wantSubject(id, owners)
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

func spokenApprovalSession(t *testing.T, dialer live.DialFactory) (*dataset, *voiceSession, func(string, string)) {
	t.Helper()
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(dialer))
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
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
	t.Cleanup(func() { _ = sess.Close() })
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
	return ds, sess.(*voiceSession), landApproval
}

func TestVoiceSpokenApprovalAndDenial(t *testing.T) {
	var up *fakeLiveSession
	ds, sess, landApproval := spokenApprovalSession(t, func(_ context.Context, cfg live.Config) (live.Session, error) {
		up = newFakeLiveSession(cfg)
		return up, nil
	})

	// The assistant says something, and ends.
	says := func(text string) {
		t.Helper()
		up.push(live.Event{Kind: live.EventOutputTranscript, Text: text})
		up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 480), SampleRate: 24000})
		up.push(live.Event{Kind: live.EventTurnComplete})
		readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "turn.complete" })
	}

	// A request that lands while the assistant asks something else is not what a
	// yes answers, until a reply has read it out.
	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "Shall I look "})
	up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 480), SampleRate: 24000})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "transcript.assistant" })
	landApproval("voice-appr-1", "Remember dentist at 3pm")
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.pending" && ev["id"] == "voice-appr-1"
	})
	waitFor(t, "the request to reach the model", func() bool { return strings.Contains(strings.Join(up.texts(), " "), "dentist at 3pm") })
	says("it up?")
	up.push(live.Event{Kind: live.EventInputTranscript, Text: "Yes", Final: true})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "transcript.user" && ev["final"] == true })
	says("I found it. Shall I save the dentist at 3pm?")
	waitFor(t, "the first request to finish playing", func() bool { _, ok := sess.gate.newestAnnounced(); return ok })
	if approvalRow(t, ds, "voice-appr-1").States[propApprovalState] != approvalPending {
		t.Fatal("a yes to another question approved the request")
	}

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
	waitFor(t, "the second request to reach the model", func() bool { return strings.Contains(strings.Join(up.texts(), " "), "Never mind this one") })
	up.push(live.Event{Kind: live.EventInputTranscript, Final: true})
	says("Shall I save this one?")
	waitFor(t, "the second request to finish playing", func() bool { _, ok := sess.gate.newestAnnounced(); return ok })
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
	if said := row2.Props[propApprovalReason]; said != nil {
		t.Fatalf("a spoken no carries the words %v", said)
	}
}

type delayedVoiceNote struct {
	*fakeLiveSession
	sending, release chan struct{}
}

func (s *delayedVoiceNote) SendSystemEvent(ctx context.Context, note string, _ bool) error {
	if strings.Contains(note, "System approval request") {
		select {
		case s.sending <- struct{}{}:
		default:
		}
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.SendText(ctx, note, true)
}

func TestVoiceApprovalMustFinishPlaying(t *testing.T) {
	for _, when := range []string{"client cut", "provider cut", "buffered cut", "delayed send"} {
		t.Run(when, func(t *testing.T) {
			up := &delayedVoiceNote{sending: make(chan struct{}, 1), release: make(chan struct{})}
			ds, sess, land := spokenApprovalSession(t, func(_ context.Context, cfg live.Config) (live.Session, error) {
				up.fakeLiveSession = newFakeLiveSession(cfg)
				return up, nil
			})
			event := func(name string) {
				t.Helper()
				readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool { return ev["type"] == name })
			}
			spoken := func(text string, ms int) {
				t.Helper()
				up.push(live.Event{Kind: live.EventOutputTranscript, Text: text})
				up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 48*ms), SampleRate: 24000})
				event("transcript.assistant")
			}
			complete := func() {
				t.Helper()
				up.push(live.Event{Kind: live.EventTurnComplete})
				event("turn.complete")
			}
			requests := func(n int) {
				t.Helper()
				waitFor(t, "the full request to reach the provider", func() bool {
					items := sess.gate.list()
					return len(items) == 1 && items[0].told && strings.Count(strings.Join(up.texts(), " "), "Collect the parcel") == n
				})
			}
			earlyYes := func() {
				t.Helper()
				up.push(live.Event{Kind: live.EventInputTranscript, Text: "yes", Final: true})
				complete() // The boundary waits for the user's turn, including any decision.
				if row := approvalRow(t, ds, "voice-cut"); row.States[propApprovalState] != approvalPending {
					t.Fatalf("an early yes moved the request to %q", row.States[propApprovalState])
				}
			}
			land("voice-cut", "Collect the parcel")
			select {
			case <-up.sending:
			case <-time.After(5 * time.Second):
				t.Fatal("the request was never sent")
			}
			if when == "delayed send" {
				spoken("Shall I look it up?", 10)
			}
			close(up.release)
			requests(1)
			if when == "delayed send" {
				complete()
			} else {
				spoken("Shall I save a reminder to collect the parcel?", 10000)
				if when == "buffered cut" {
					complete()
					earlyYes() // The provider finished, but the device has ten seconds queued.
				}
				if when == "provider cut" {
					up.push(live.Event{Kind: live.EventInterrupted, HasPlayedMs: true, PlayedMs: 100})
				} else if err := sess.SendControl(map[string]any{"type": "barge_in", "playedMs": 100}); err != nil {
					t.Fatal(err)
				}
				event("turn.interrupted")
				if when != "buffered cut" {
					complete()
				}
			}
			earlyYes()
			if when != "delayed send" {
				requests(2)
			}
			spoken("Shall I save a reminder to collect the parcel?", 10)
			complete()
			waitFor(t, "the whole request to play", func() bool { _, ok := sess.gate.newestAnnounced(); return ok })
			up.push(live.Event{Kind: live.EventInputTranscript, Text: "yes", Final: true})
			event("approval.resolved")
			if row := approvalRow(t, ds, "voice-cut"); row.Props["approvedVia"] != "voice" {
				t.Fatal("the later yes did not approve the repeated request")
			}
		})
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

// Work that goes on by itself after a provider's outage is not told as
// failed, which would have the person ask for it again.
func TestVoiceAskMossSaysThatInterruptedWorkGoesOn(t *testing.T) {
	for name, tc := range map[string]struct {
		turns  []fakeTurn
		status string
	}{
		"with a plan":    {[]fakeTurn{savesPlan("working"), {status: 503}}, threadRunning},
		"without a plan": {[]fakeTurn{{status: 503}}, threadError},
	} {
		t.Run(name, func(t *testing.T) {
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
			mustPatchInternal(t, ds, typeProvider, "gemini", map[string]any{"apiKey": "owner-gemini-key"})
			mustPatchInternal(t, ds, typeProvider, "anthropic", map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "owner-anth-key"})
			moss, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
			if err != nil {
				t.Fatal(err)
			}
			_, model, err := ds.resolveAgentProvider(ctx, moss, "")
			if err != nil {
				t.Fatal(err)
			}
			fake.scripts[model] = tc.turns
			sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, moss.Identity(), substrate.VoiceSessionRequest{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = sess.Close() }()
			up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{{
				ID: "call-moss", Name: "ask_moss", Args: map[string]any{"task": "Plan dinner", "summary": "Planning dinner"},
			}}})
			readClientEventsUntil(t, sess.Events(), 10*time.Second, func(ev map[string]any) bool {
				if ev["type"] == "moss.done" && ev["status"] != tc.status {
					t.Errorf("the client is told %v, want %s", ev["status"], tc.status)
				}
				return ev["type"] == "moss.done"
			})
			waitUntil(t, "the voice model to hear of the call", func() bool { return len(up.toolResponses()) > 0 })
			out := up.toolResponses()[0].Output
			if out["status"] != tc.status || (out["error"] == nil) != (tc.status == threadRunning) {
				t.Fatalf("the voice model is told %v", out)
			}
		})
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
	vs.lastWrite = blocked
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
	vs.lastWrite = blocked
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

// A muted caller sends nothing, so the agent's work and an answer still being
// heard keep a call open, and a bill does not.
func TestVoiceIdleTimeoutWaitsForWorkAndNotForUsage(t *testing.T) {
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
	vs := sess.(*voiceSession)
	quietSince := func(ago time.Duration) time.Time {
		at := time.Now().Add(-ago)
		vs.turnStateMu.Lock()
		vs.lastActivityAt = at
		vs.turnStateMu.Unlock()
		return at
	}
	up.push(live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{{ID: "card", Name: "show_card"}}})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool { return ev["type"] == "tool.call" })
	was := quietSince(time.Hour)
	waitDeadline := time.Now().Add(5 * time.Second)
	for {
		vs.turnStateMu.Lock()
		last := vs.lastActivityAt
		vs.turnStateMu.Unlock()
		if last.After(was) {
			break
		}
		if time.Now().After(waitDeadline) || vs.sessionCtx.Err() != nil {
			t.Fatal("work in progress did not count as activity")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := sess.SendControl(map[string]any{"type": "tool.result", "callId": "card", "output": map[string]any{"ok": true}}); err != nil {
		t.Fatal(err)
	}
	for vs.toolsRunning() {
		if time.Now().After(waitDeadline) {
			t.Fatal("the tool never settled")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Ninety seconds of answer, sent at once, are heard long after the last
	// of them arrived.
	up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 90*2*defaultLiveOutputSampleRate)})
	for audio := false; !audio; {
		select {
		case f := <-sess.Events():
			audio = f.Binary
		case <-time.After(3 * time.Second):
			t.Fatal("no audio reached the client")
		}
	}
	quietSince(time.Hour)
	select {
	case <-vs.sessionCtx.Done():
		t.Fatal("the call ended while its answer was being heard")
	case <-time.After(2500 * time.Millisecond):
	}
	if err := sess.SendControl(map[string]any{"type": "barge_in", "playedMs": 100}); err != nil {
		t.Fatal(err)
	}
	quietSince(time.Hour)
	up.push(live.Event{Kind: live.EventUsage, Usage: &live.Usage{Seconds: 1}})
	readClientEventsUntil(t, sess.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["reason"] == "idle_timeout" && ev["message"] != nil
	})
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
	waitFor(t, "the note about the script", func() bool { return len(up.texts()) > 0 })
	up.push(live.Event{Kind: live.EventOutputTranscript, Text: "Please look at the card."})
	up.push(live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 480), SampleRate: 24000})
	up.push(live.Event{Kind: live.EventTurnComplete})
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

type voiceRolesFixture struct {
	*rolesRepository
	fake      *fakeLLM
	pkg, note string
}

func newVoiceRolesFixture(t *testing.T) *voiceRolesFixture {
	t.Helper()
	ctx := context.Background()
	rr := newRolesRepository(t)
	ds := rr.ds
	fake := newFakeLLM(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	if _, err := ds.Put(rr.as(rr.adaID), substrate.ActorPerson, substrate.PutInput{
		Kind:       typeProvider,
		ID:         "runsllm",
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-runsllm"},
	}); err != nil {
		t.Fatal(err)
	}
	pkg := ds.Repository().Authority + "/voiceroles"
	note := pkg + "/note"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "note"}, map[string]any{
			"properties": map[string]any{"name": map[string]any{"type": "string"}},
		}),
		vocabulary.AgentManifest(pkg, "scribe", map[string]any{
			"description": "scribe under test",
			"prompt":      "You are scribe.",
			"provider":    "runsllm",
			"model":       "scribe",
			"tools": []any{
				map[string]any{"function": vocabulary.HostFunctionQuery},
				map[string]any{"function": vocabulary.HostFunctionWrite},
				map[string]any{"function": vocabulary.HostFunctionAsk},
			},
			"permissions": map[string]any{
				"reads":  map[string]any{"kinds": []any{note}},
				"writes": []any{note, vocabulary.KindLLMInteraction},
			},
		}),
		vocabulary.AgentManifest(pkg, "keeper", map[string]any{
			"description": "keeper under test",
			"prompt":      "You are keeper.",
			"provider":    "runsllm",
			"model":       "keeper",
			"tools":       []any{map[string]any{"function": vocabulary.HostFunctionAsk}},
			"permissions": map[string]any{
				"reads":  map[string]any{"kinds": []any{typeProvider}},
				"writes": []any{vocabulary.KindLLMInteraction},
			},
		}),
	}); err != nil {
		t.Fatalf("install voice roles package: %v", err)
	}
	return &voiceRolesFixture{rolesRepository: rr, fake: fake, pkg: pkg, note: note}
}

func (f *voiceRolesFixture) app(t *testing.T, client string, scopes ...string) (substrate.Actor, context.Context, string) {
	t.Helper()
	info, _, err := f.ds.MintToken(f.as(f.adaID), substrate.MintTokenInput{
		Label: client, Scopes: scopes, ClientID: "https://" + client + "/client.json", ClientName: client,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := substrate.WithPrincipal(substrate.WithOnBehalfOf(f.as(f.adaID), substrate.ActorPerson), info.ID)
	return substrate.Actor("app:" + client), ctx, info.ID
}

func (f *voiceRolesFixture) person(identity string, key substrate.Actor) context.Context {
	return substrate.WithOnBehalfOf(f.as(identity), key)
}

func (f *voiceRolesFixture) chat(t *testing.T, ctx context.Context, actor substrate.Actor, agent, thread string, script ...fakeTurn) (string, []map[string]any) {
	t.Helper()
	f.fake.script(agent, script...)
	res, err := f.ds.ChatAgent(ctx, actor, f.pkg+"/"+agent, substrate.ChatInput{Message: "go", Thread: thread}, nil)
	if err != nil {
		t.Fatalf("chat with %s: %v", agent, err)
	}
	return res.Thread, toolRows(t, f.ds, res.Thread)
}

func TestVoiceControlIdentityAndAuthorization(t *testing.T) {
	r := newVoiceRolesFixture(t)
	ctx := context.Background()

	voicePkg := r.ds.Repository().Authority + "/voicectrl"
	if _, err := r.ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(voicePkg, 0),
		vocabulary.AgentManifest(voicePkg, "voiceag", map[string]any{
			"description": "Voice control test agent",
			"prompt":      "You are voiceag.",
			"provider":    "runsllm",
			"model":       "voiceag",
			"permissions": map[string]any{
				"reads":  map[string]any{"kinds": []any{r.note}},
				"writes": []any{r.note, vocabulary.KindLLMInteraction},
			},
			"voice": map[string]any{
				"provider": "gemini",
				"mode":     "dualbrain",
			},
		}),
	}); err != nil {
		t.Fatalf("install voice control package: %v", err)
	}

	adaHTTP := substrate.WithOnBehalfOf(r.as(r.adaID), substrate.ActorPerson)
	boHTTP := substrate.WithOnBehalfOf(r.as(r.boID), substrate.ActorPerson)
	appActor, appHTTP, _ := r.app(t, "voiceapp.example.org", "agents:"+voicePkg+"/voiceag", "read:"+r.note)

	thrVoiceAda, _ := r.chat(t, r.person(r.adaID, substrate.ActorPerson), substrate.ActorPerson, "scribe", "", fakeTurn{content: "ada scribe"})
	thrScribeBo, _ := r.chat(t, r.person(r.boID, substrate.PersonActor(r.boID)), substrate.PersonActor(r.boID), "scribe", "", fakeTurn{content: "bo scribe"})
	r.fake.script("voiceag", fakeTurn{content: "ada voiceag"})
	voiceRes, err := r.ds.ChatAgent(r.person(r.adaID, substrate.ActorPerson), substrate.ActorPerson, voicePkg+"/voiceag", substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatalf("chat voiceag: %v", err)
	}
	thrVoiceAgAda := voiceRes.Thread

	// Also build a keeper thread held to Bo so we verify non-admin role filtering on agent reads.
	boKeeperThr := fid("bo-keeper-thr")
	if err := r.ds.inTx(r.person(r.boID, substrate.PersonActor(r.boID)), substrate.ActorSystem, true, func(tx *txn) error {
		_, err := tx.put(substrate.PutInput{
			Kind: typeThread,
			ID:   boKeeperThr,
			Properties: map[string]any{
				"agent":      r.pkg + "/keeper",
				"provider":   "runsllm",
				"model":      "keeper",
				"mode":       agentModeChat,
				"status":     threadOK,
				"agentDepth": 0,
				"startedAt":  nowUTC().Format(time.RFC3339Nano),
				"heldTo":     map[string]any{"onBehalfOf": vocabulary.ActorRef(actorID(substrate.PersonActor(r.boID)))},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("put bo keeper thread: %v", err)
	}

	adaCh, adaCancel, err := r.ds.SubscribeVoiceControl(adaHTTP, substrate.ActorPerson, "dev-ada")
	if err != nil {
		t.Fatalf("ada SubscribeVoiceControl: %v", err)
	}
	defer adaCancel()

	boCh, boCancel, err := r.ds.SubscribeVoiceControl(boHTTP, substrate.ActorPerson, "dev-bo")
	if err != nil {
		t.Fatalf("bo SubscribeVoiceControl: %v", err)
	}
	defer boCancel()

	appCh, appCancel, err := r.ds.SubscribeVoiceControl(appHTTP, appActor, "dev-app")
	if err != nil {
		t.Fatalf("app SubscribeVoiceControl: %v", err)
	}
	defer appCancel()

	adaActorID := actorID(substrate.ActorPerson)
	boActorID := actorID(substrate.PersonActor(r.boID))

	// 1. Event for Ada on scribe: Ada receives it; Bo (different person) and App (scribe not in scope) must NOT.
	r.ds.svc.voiceHub.publishPushSignal(substrate.PushSignal{
		Repository: r.repo,
		Kind:       substrate.PushRaised,
		Thread:     thrVoiceAda,
		Agent:      r.pkg + "/scribe",
		Person:     adaActorID,
		Item:       substrate.PushItem{Kind: vocabulary.KindLLMApproval, ID: "appr-ada-scribe", Version: 1},
		At:         nowUTC(),
	})

	// 2. Unowned automation event (Person == ""): only admin Ada receives it; non-admin Bo and App must NOT.
	r.ds.svc.voiceHub.publishPushSignal(substrate.PushSignal{
		Repository: r.repo,
		Kind:       substrate.PushRaised,
		Thread:     thrVoiceAgAda,
		Agent:      voicePkg + "/voiceag",
		Person:     "",
		Item:       substrate.PushItem{Kind: vocabulary.KindLLMApproval, ID: "appr-unowned", Version: 1},
		At:         nowUTC(),
	})

	// 3. Event for Ada on voiceag (in app's agents: scope): both Ada and App receive it; Bo must NOT.
	r.ds.svc.voiceHub.publishPushSignal(substrate.PushSignal{
		Repository: r.repo,
		Kind:       substrate.PushRaised,
		Thread:     thrVoiceAgAda,
		Agent:      voicePkg + "/voiceag",
		Person:     adaActorID,
		Item:       substrate.PushItem{Kind: vocabulary.KindLLMApproval, ID: "appr-ada-voiceag", Version: 1},
		At:         nowUTC(),
	})

	// 4. Event for Bo on keeper (keeper reads control kind typeProvider, outside editor's role): Bo must NOT receive it.
	r.ds.svc.voiceHub.publishPushSignal(substrate.PushSignal{
		Repository: r.repo,
		Kind:       substrate.PushRaised,
		Thread:     boKeeperThr,
		Agent:      r.pkg + "/keeper",
		Person:     boActorID,
		Item:       substrate.PushItem{Kind: vocabulary.KindLLMApproval, ID: "appr-bo-keeper", Version: 1},
		At:         nowUTC(),
	})

	// 5. Event for Bo on scribe (covered by Bo's editor role): Bo receives it; Ada and App must NOT.
	r.ds.svc.voiceHub.publishPushSignal(substrate.PushSignal{
		Repository: r.repo,
		Kind:       substrate.PushRaised,
		Thread:     thrScribeBo,
		Agent:      r.pkg + "/scribe",
		Person:     boActorID,
		Item:       substrate.PushItem{Kind: vocabulary.KindLLMApproval, ID: "appr-bo-scribe", Version: 1},
		At:         nowUTC(),
	})

	collectIDs := func(ch <-chan substrate.VoiceControlEvent, wantCount int) []string {
		t.Helper()
		var got []string
		deadline := time.After(2 * time.Second)
		for len(got) < wantCount {
			select {
			case ev := <-ch:
				got = append(got, ev.ID)
			case <-deadline:
				t.Fatalf("timed out waiting for %d events, got %v", wantCount, got)
			}
		}
		select {
		case extra := <-ch:
			t.Fatalf("unexpected extra event %+v (already got %v)", extra, got)
		case <-time.After(100 * time.Millisecond):
		}
		return got
	}

	adaIDs := collectIDs(adaCh, 3)
	if !strings.Contains(strings.Join(adaIDs, ","), "appr-ada-scribe") ||
		!strings.Contains(strings.Join(adaIDs, ","), "appr-unowned") ||
		!strings.Contains(strings.Join(adaIDs, ","), "appr-ada-voiceag") {
		t.Fatalf("ada got unexpected events: %v", adaIDs)
	}
	boIDs := collectIDs(boCh, 1)
	if len(boIDs) != 1 || boIDs[0] != "appr-bo-scribe" {
		t.Fatalf("bo got %v, want [appr-bo-scribe]", boIDs)
	}
	appIDs := collectIDs(appCh, 1)
	if len(appIDs) != 1 || appIDs[0] != "appr-ada-voiceag" {
		t.Fatalf("app got %v, want [appr-ada-voiceag]", appIDs)
	}
}

func TestVoiceSessionPreservesAppActorAndIsolatesDailyThreads(t *testing.T) {
	var sessionsMu sync.Mutex
	var lastSession *fakeLiveSession
	dialer := func(_ context.Context, cfg live.Config) (live.Session, error) {
		fs := newFakeLiveSession(cfg)
		sessionsMu.Lock()
		lastSession = fs
		sessionsMu.Unlock()
		return fs, nil
	}
	latestSession := func() *fakeLiveSession {
		sessionsMu.Lock()
		defer sessionsMu.Unlock()
		return lastSession
	}

	r := newVoiceRolesFixture(t)
	r.ds.svc.testLiveDialer = dialer
	ctx := context.Background()

	if _, err := r.ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind:       typeProvider,
		ID:         "gemini",
		Properties: map[string]any{"wire": "openai", "baseURL": "https://generativelanguage.googleapis.com/v1beta/openai", "apiKey": "owner-gemini-key"},
	}); err != nil {
		t.Fatalf("put gemini provider: %v", err)
	}

	voicePkg := r.ds.Repository().Authority + "/voicesess"
	voiceAgent := voicePkg + "/voiceag"
	if _, err := r.ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(voicePkg, 0),
		vocabulary.AgentManifest(voicePkg, "voiceag", map[string]any{
			"description": "Voice session test agent",
			"prompt":      "You are voiceag.",
			"provider":    "runsllm",
			"model":       "voiceag",
			"permissions": map[string]any{
				"reads":  map[string]any{"kinds": []any{r.note}},
				"writes": []any{r.note, vocabulary.KindLLMInteraction},
			},
			"voice": map[string]any{
				"provider": "gemini",
				"mode":     "dualbrain",
			},
		}),
	}); err != nil {
		t.Fatalf("install voice session package: %v", err)
	}

	adaHTTP := substrate.WithOnBehalfOf(r.as(r.adaID), substrate.ActorPerson)
	boHTTP := substrate.WithOnBehalfOf(r.as(r.boID), substrate.ActorPerson)
	appActor, appHTTP, appTokID := r.app(t, "voiceclient.example.org", "agents:"+voiceAgent, "read:"+r.note)

	changelogEntryActor := func(kind, id string) (actor, onBehalf string) {
		t.Helper()
		if err := r.ds.db.QueryRowContext(ctx,
			`SELECT actor, on_behalf_of FROM changelog WHERE kind = $1 AND record_id = $2 ORDER BY seq LIMIT 1`,
			kind, id).Scan(&actor, &onBehalf); err != nil {
			t.Fatalf("query changelog for %s/%s: %v", kind, id, err)
		}
		return actor, onBehalf
	}

	// 1. Owner Ada opens daily voice session.
	sAda, err := r.ds.OpenVoiceSession(adaHTTP, substrate.ActorPerson, voiceAgent, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("ada OpenVoiceSession: %v", err)
	}
	tAda := sAda.Ready().ThreadID
	if sAda.Ready().Resumed {
		t.Fatal("ada initial session should not be resumed")
	}
	_ = sAda.Close()

	// 2. Non-admin member Bo (with HTTP-shaped OnBehalfOf=ActorPerson, Identity=boID) opens daily voice session.
	// Must get a distinct thread and attribute Bo's messages to PersonActor(boID).
	sBo, err := r.ds.OpenVoiceSession(boHTTP, substrate.ActorPerson, voiceAgent, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("bo OpenVoiceSession: %v", err)
	}
	tBo := sBo.Ready().ThreadID
	if sBo.Ready().Resumed || tBo == tAda {
		t.Fatalf("bo hijacked or resumed ada daily thread: tBo=%s tAda=%s resumed=%v", tBo, tAda, sBo.Ready().Resumed)
	}
	upBo := latestSession()
	upBo.push(live.Event{Kind: live.EventInputTranscript, Text: "Hello from Bo", Final: true})
	upBo.push(live.Event{Kind: live.EventTurnComplete})
	boEvs := readClientEventsUntil(t, sBo.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["final"] == true
	})
	var boMsgID string
	for _, ev := range boEvs {
		if ev["type"] == "transcript.user" && ev["final"] == true {
			boMsgID, _ = ev["messageId"].(string)
		}
	}
	if boMsgID == "" {
		t.Fatal("missing bo user messageId")
	}
	if gotActor, _ := changelogEntryActor(typeMessage, boMsgID); gotActor != actorID(substrate.PersonActor(r.boID)) {
		t.Fatalf("bo message actor = %q, want %q", gotActor, actorID(substrate.PersonActor(r.boID)))
	}
	_ = sBo.Close()

	// 3. Scoped app opens daily voice session without ThreadID.
	// Must NOT hijack Ada's daily thread and must attribute user turns to app:<host>.
	sApp, err := r.ds.OpenVoiceSession(appHTTP, appActor, voiceAgent, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("app OpenVoiceSession: %v", err)
	}
	defer func() { _ = sApp.Close() }()
	tApp := sApp.Ready().ThreadID
	if sApp.Ready().Resumed || tApp == tAda || tApp == tBo {
		t.Fatalf("app hijacked personal daily thread: tApp=%s tAda=%s tBo=%s resumed=%v", tApp, tAda, tBo, sApp.Ready().Resumed)
	}
	upApp := latestSession()
	upApp.push(live.Event{Kind: live.EventInputTranscript, Text: "Hello from app", Final: true})
	upApp.push(live.Event{Kind: live.EventTurnComplete})
	appEvs := readClientEventsUntil(t, sApp.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "transcript.user" && ev["final"] == true
	})
	var appMsgID string
	for _, ev := range appEvs {
		if ev["type"] == "transcript.user" && ev["final"] == true {
			appMsgID, _ = ev["messageId"].(string)
		}
	}
	if appMsgID == "" {
		t.Fatal("missing app user messageId")
	}
	gotAppActor, gotOnBehalf := changelogEntryActor(typeMessage, appMsgID)
	if gotAppActor != actorID(appActor) {
		t.Fatalf("app message actor = %q, want %q (not person %q)", gotAppActor, actorID(appActor), actorID(substrate.ActorPerson))
	}
	if gotOnBehalf != actorID(substrate.ActorPerson) {
		t.Fatalf("app message onBehalfOf = %q, want %q", gotOnBehalf, actorID(substrate.ActorPerson))
	}

	// 4. Scoped app cannot resolve approvals or interactions via voice control (must not impersonate person).
	voiceAg, err := r.ds.registry().ResolveAgent(voiceAgent)
	if err != nil {
		t.Fatalf("resolve voiceag: %v", err)
	}
	threadPath := vocabulary.RecordPath(typeThread, tApp)
	holdCtx := substrate.WithPrincipal(substrate.WithOnBehalfOf(ctx, substrate.ActorPerson), appTokID)
	if err := r.ds.runRecordTx(holdCtx, substrate.Actor(voiceAg.Actor()), exemptConversation, func(tx *txn) error {
		tx.approvalLoop = true
		_, err := tx.put(substrate.PutInput{
			Kind: vocabulary.KindLLMApproval,
			ID:   "app-appr-1",
			Properties: map[string]any{
				msgRelThread: threadPath,
				"agent":      vocabulary.RecordPath(kindAgent, voiceAgent),
				"function":   vocabulary.RecordPath(kindFunction, vocabulary.HostFunctionWrite),
				"tool":       "write",
				"toolCallId": "tc-app-1",
				"arguments":  map[string]any{"action": "put", "kind": r.note, "properties": map[string]any{"name": "x"}},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("land app approval: %v", err)
	}
	if err := r.ds.runRecordTx(holdCtx, substrate.Actor(voiceAg.Actor()), exemptAsk, func(tx *txn) error {
		tx.interactionThread = true
		_, err := tx.put(substrate.PutInput{
			Kind: vocabulary.KindLLMInteraction,
			ID:   "app-inter-1",
			Properties: map[string]any{
				msgRelThread: threadPath,
				"questions": []any{
					map[string]any{
						"id":     "q1",
						"prompt": "Continue?",
						"options": []any{
							map[string]any{"value": "yes", "label": "Yes"},
							map[string]any{"value": "no", "label": "No"},
						},
					},
				},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("land app interaction: %v", err)
	}

	readClientEventsUntil(t, sApp.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "approval.pending" && ev["id"] == "app-appr-1"
	})
	readClientEventsUntil(t, sApp.Events(), 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "interaction.pending" && ev["id"] == "app-inter-1"
	})

	if err := sApp.SendControl(map[string]any{
		"type":     "approval.decide",
		"kind":     vocabulary.KindLLMApproval,
		"id":       "app-appr-1",
		"decision": "approve",
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("scoped app approval.decide (approval) = %v, want ErrForbidden", err)
	}
	if err := sApp.SendControl(map[string]any{
		"type":     "approval.decide",
		"kind":     vocabulary.KindLLMInteraction,
		"id":       "app-inter-1",
		"decision": "approve",
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("scoped app approval.decide (interaction) = %v, want ErrForbidden", err)
	}
	if row := approvalRow(t, r.ds, "app-appr-1"); row.States[propApprovalState] != approvalPending {
		t.Fatalf("approval state mutated to %q", row.States[propApprovalState])
	}
	interRow, err := r.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMInteraction, ID: "app-inter-1"})
	if err != nil || interRow.States[propInteractionState] != interactionPending {
		t.Fatalf("interaction state mutated to %v (err=%v)", interRow, err)
	}
	_ = sApp.Close()

	// 5. Ada reopens daily voice session -> resumes tAda (not tBo or tApp).
	sAda2, err := r.ds.OpenVoiceSession(adaHTTP, substrate.ActorPerson, voiceAgent, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("ada reopen OpenVoiceSession: %v", err)
	}
	if !sAda2.Ready().Resumed || sAda2.Ready().ThreadID != tAda {
		t.Fatalf("ada reopen = (resumed=%v, thread=%s), want (true, %s)", sAda2.Ready().Resumed, sAda2.Ready().ThreadID, tAda)
	}
	_ = sAda2.Close()

	// 6. App reopens daily voice session -> resumes tApp.
	sApp2, err := r.ds.OpenVoiceSession(appHTTP, appActor, voiceAgent, substrate.VoiceSessionRequest{})
	if err != nil {
		t.Fatalf("app reopen OpenVoiceSession: %v", err)
	}
	if !sApp2.Ready().Resumed || sApp2.Ready().ThreadID != tApp {
		t.Fatalf("app reopen = (resumed=%v, thread=%s), want (true, %s)", sApp2.Ready().Resumed, sApp2.Ready().ThreadID, tApp)
	}
	_ = sApp2.Close()

	// 7. App explicitly passing ThreadID=tAda is permitted when mayContinue passes.
	sAppExplicit, err := r.ds.OpenVoiceSession(appHTTP, appActor, voiceAgent, substrate.VoiceSessionRequest{ThreadID: tAda})
	if err != nil {
		t.Fatalf("app explicit ThreadID OpenVoiceSession: %v", err)
	}
	if !sAppExplicit.Ready().Resumed || sAppExplicit.Ready().ThreadID != tAda {
		t.Fatalf("app explicit = (resumed=%v, thread=%s), want (true, %s)", sAppExplicit.Ready().Resumed, sAppExplicit.Ready().ThreadID, tAda)
	}
	_ = sAppExplicit.Close()
}
