package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// chooseStartingReview writes the owner's review for an agent's new chats.
func chooseStartingReview(t *testing.T, ds *dataset, agent string, review any) {
	t.Helper()
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMAgentOverride, ID: "review", Properties: map[string]any{
			"agent": map[string]any{"ref": vocabulary.RecordPath(kindAgent, agent)}, "autonomy": review,
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestNewChatStartsWithTheReviewItsOwnerChose(t *testing.T) {
	ds, fake, id := runsOnChatFixture(t)
	person := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	token, _, err := ds.MintToken(person, substrate.MintTokenInput{Label: "client", ClientID: "https://client.example.test/app", ClientName: "client"})
	if err != nil {
		t.Fatal(err)
	}
	app := substrate.WithPrincipal(person, token.ID)
	chat := func(ctx context.Context, in substrate.ChatInput, want string) string {
		t.Helper()
		in.Message = "hello"
		fake.script("m1", fakeTurn{content: "ok"})
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, id, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := threadProps(t, ds, res.Thread)["autonomy"].(string); got != want {
			t.Fatalf("%+v reviews %q, want %q", in, got, want)
		}
		return res.Thread
	}

	older := chat(person, substrate.ChatInput{}, "")
	chooseStartingReview(t, ds, id, autonomyAsk)
	asked := chat(person, substrate.ChatInput{}, autonomyAsk)
	chat(person, substrate.ChatInput{Autonomy: "default"}, "default")
	chat(person, substrate.ChatInput{Thread: older}, "")
	chat(app, substrate.ChatInput{}, autonomyAsk)

	chooseStartingReview(t, ds, id, autonomyAuto)
	chat(person, substrate.ChatInput{}, autonomyAuto)
	chat(person, substrate.ChatInput{Thread: asked}, autonomyAsk)
	chat(app, substrate.ChatInput{}, "")

	fake.script("m1", fakeTurn{content: "ok"})
	res, err := ds.CallAgent(t.Context(), id, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if got := threadProps(t, ds, res.Thread)["autonomy"]; got != nil {
		t.Fatalf("a call reviews %v", got)
	}
}

func TestOnlyTheOwnerChoosesTheStartingReview(t *testing.T) {
	ds, _, id := runsOnChatFixture(t)
	person := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	token, _, err := ds.MintToken(person, substrate.MintTokenInput{Label: "client", ClientID: "https://client.example.test/app", ClientName: "client"})
	if err != nil {
		t.Fatal(err)
	}
	app := substrate.WithPrincipal(person, token.ID)
	agent := map[string]any{"ref": vocabulary.RecordPath(kindAgent, id)}
	create := func(ctx context.Context, name string, review any) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMAgentOverride, ID: name, Properties: map[string]any{"agent": agent, "autonomy": review}})
		return err
	}
	if err := create(app, "review", autonomyAuto); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an app created the choice: %v", err)
	}
	if err := create(person, "review", autonomyPlan); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("every chat would only plan: %v", err)
	}
	if err := create(person, "review", autonomyAsk); err != nil {
		t.Fatal(err)
	}
	patch := func(ctx context.Context, props map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentOverride, "review", substrate.PatchInput{Properties: props})
		return err
	}
	for _, review := range []any{autonomyAuto, nil} {
		if err := patch(app, map[string]any{"autonomy": review}); !errors.Is(err, substrate.ErrForbidden) {
			t.Fatalf("an app changed the choice to %v: %v", review, err)
		}
	}
	if err := patch(app, map[string]any{"autonomy": autonomyAsk, "spendCentsPerDay": 100}); err != nil {
		t.Fatalf("an app cannot set a cap beside an unchanged choice: %v", err)
	}

	// Moving, deleting or restoring the record decides the review as much as
	// writing it does.
	other := id[:strings.LastIndex(id, "/")] + "/listener"
	if _, err := ds.ApplyVocabularyDocuments(person, substrate.ActorPerson, []map[string]any{
		vocabulary.AgentManifest(id[:strings.LastIndex(id, "/")], "listener", map[string]any{"description": "Listens.", "prompt": "Listen.", "runsOn": []any{"first:m1"}}),
	}); err != nil {
		t.Fatal(err)
	}
	moved := map[string]any{"agent": map[string]any{"ref": vocabulary.RecordPath(kindAgent, other)}}
	remove := func(ctx context.Context) error {
		_, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMAgentOverride, "review", substrate.DeleteInput{})
		return err
	}
	restore := func(ctx context.Context) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMAgentOverride, ID: "review", Properties: map[string]any{"agent": agent}})
		return err
	}
	if err := patch(app, moved); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an app moved the choice to another agent: %v", err)
	}
	if err := remove(app); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an app deleted the choice: %v", err)
	}
	if err := patch(person, moved); err != nil {
		t.Fatal(err)
	}
	if err := patch(person, map[string]any{"agent": agent}); err != nil {
		t.Fatal(err)
	}
	if err := remove(person); err != nil {
		t.Fatal(err)
	}
	if err := restore(app); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an app brought the choice back: %v", err)
	}
	if err := restore(person); err != nil {
		t.Fatal(err)
	}
	if err := patch(person, map[string]any{"autonomy": nil}); err != nil {
		t.Fatal(err)
	}
	// Without a review the record is an app's to move and delete again.
	if err := patch(app, moved); err != nil {
		t.Fatal(err)
	}
	if err := remove(app); err != nil {
		t.Fatal(err)
	}
}

func TestVoiceChatStartsWithTheReviewItsOwnerChose(t *testing.T) {
	ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
		return newFakeLiveSession(cfg), nil
	}))
	if _, err := ds.Patch(t.Context(), substrate.ActorPerson, typeProvider, "gemini", substrate.PatchInput{Properties: map[string]any{"apiKey": "owner-gemini-key"}}); err != nil {
		t.Fatal(err)
	}
	const moss = "substrate.reamde.dev/assistant/moss"
	person := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	token, _, err := ds.MintToken(person, substrate.MintTokenInput{Label: "client", ClientID: "https://client.example.test/app", ClientName: "client"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		review string
		want   any
	}{
		{"a person's", person, autonomyRead, autonomyRead},
		{"a person's", person, autonomyAuto, autonomyAuto},
		{"an app's", substrate.WithPrincipal(person, token.ID), autonomyAuto, nil},
	} {
		chooseStartingReview(t, ds, moss, tc.review)
		sess, err := ds.OpenVoiceSession(tc.ctx, substrate.ActorPerson, moss, substrate.VoiceSessionRequest{NewThread: true})
		if err != nil {
			t.Fatal(err)
		}
		got := threadProps(t, ds, sess.Ready().ThreadID)["autonomy"]
		if err := sess.Close(); err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("%s voice chat under %s reviews %v", tc.name, tc.review, got)
		}
	}
}
