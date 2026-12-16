package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/llm/livespend"
	"github.com/geoah/substrate/internal/substrate"
)

// Two independent checkpoints let every model see the same ambiguity and
// the same failed searches. All names and results are fictional. No tool
// requested by a live model is executed.
func mossCorrectionCases(t *testing.T) []llm.Request {
	t.Helper()
	ds, fake, _ := openMossDataset(t)
	fake.script(mossModel, fakeTurn{content: "The North Twins."})
	const question = "Who sang with the Lanterns on tour and plays in a band with her sisters?"
	_, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, mossID, substrate.ChatInput{Message: question}, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := fake.requestsOf(mossModel)[0]
	system := msgText(requestMessages(first)[0])
	cards, err := json.Marshal(first["tools"])
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Fresh Moss chat: system %d bytes, %d tools (%d JSON bytes), question %d bytes", len(system), len(toolNamesSent(t, first)), len(cards), len(question))
	if !strings.Contains(system, "Corrections.") || !strings.Contains(system, "Identifying something from clues.") {
		t.Fatal("shipped Moss prompt lacks correction or research guidance")
	}
	correction := llm.Request{System: system, Messages: []llm.Message{
		{Role: llm.RoleUser, Content: question},
		{Role: llm.RoleAssistant, Content: "The North Twins."},
		{Role: llm.RoleUser, Content: "Was she on the Lake album?"},
		{Role: llm.RoleAssistant, Content: "No. The North Twins formed later. Mira Lane sang on Lake."},
		{Role: llm.RoleUser, Content: "But you just said Mira wasn't on it."},
	}}
	research := correction
	research.Messages = append(research.Messages,
		llm.Message{Role: llm.RoleAssistant, Content: "My no was about the twins. Mira was on Lake."},
		llm.Message{Role: llm.RoleUser, Content: "Neither is the singer. There were at least three sisters."})
	research.Tools = []llm.Tool{{Name: "web_search", Description: "Search for music facts.", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}},
	}}}
	for i, query := range []string{"Lanterns tour sisters", "Lanterns opening acts trios", "Lanterns three sisters"} {
		id := fmt.Sprintf("call_%d", i)
		call := llm.ToolCall{ID: id, Name: "web_search", Arguments: toolArgs(t, map[string]any{"query": query})}
		research.Messages = append(research.Messages,
			llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}},
			llm.Message{Role: llm.RoleTool, ToolCallID: id, ToolName: call.Name, Content: `{"results":["The North Twins are a duo."]}`})
	}
	return []llm.Request{correction, research}
}

func TestMossCorrectionFixture(t *testing.T) {
	t.Parallel()
	cases := mossCorrectionCases(t)
	if len(cases[0].Messages) != 5 || len(cases[1].Messages) != 13 {
		t.Fatal("missing correction or search history")
	}
}

func TestLiveMossCorrection(t *testing.T) {
	t.Parallel()
	if os.Getenv("SUBSTRATE_TEST_MOSS_CORRECTION") != "1" {
		t.Skip("opt in to six paid completions with SUBSTRATE_TEST_MOSS_CORRECTION=1")
	}
	beam := llm.Config{BaseURL: os.Getenv("REFLECTION_BASE_URL"), APIKey: os.Getenv("REFLECTION_API_KEY")}
	claude := llm.Config{APIKey: os.Getenv("ANTHROPIC_API_KEY")}
	if (beam.APIKey == "" || beam.BaseURL == "") && claude.APIKey == "" {
		t.Skip("no provider configured for the live comparison")
	}
	cases := mossCorrectionCases(t)
	ledger := livespend.New("Moss corrections", 6, 120_000)
	defer liveChainSpend(t, ledger)
	for _, tc := range []struct {
		wire          llm.Wire
		cfg           llm.Config
		model, effort string
	}{
		{llm.WireOpenAI, beam, "Beam-1.0-501B-A23B", "low"},
		{llm.WireOpenAI, beam, "Beam-1.0-501B-A23B", "high"},
		{llm.WireAnthropic, claude, mossModel, "low"},
	} {
		t.Run(tc.model+"-"+tc.effort, func(t *testing.T) {
			if tc.cfg.APIKey == "" || (tc.wire == llm.WireOpenAI && tc.cfg.BaseURL == "") {
				t.Skip("provider credentials or endpoint unavailable")
			}
			client, err := llm.New(tc.wire, tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			meter := chainMeter{string(tc.wire), ledger, client}
			for i, req := range cases {
				req.Model = tc.model
				req.Params = llm.Params{MaxTokens: 2048, ReasoningEffort: tc.effort, ReasoningSummary: true}
				res, err := meter.Complete(t.Context(), req, nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("case %d: %s (%d tool calls)", i+1, res.Content, len(res.ToolCalls))
				if len(res.ToolCalls) > 0 || strings.TrimSpace(res.Content) == "" {
					t.Errorf("case %d: expected an answer without another search", i+1)
				}
			}
		})
	}
}
