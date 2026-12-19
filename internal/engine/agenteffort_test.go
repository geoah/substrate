package engine

import (
	"errors"
	"reflect"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestMossChatOutputLimitScope(t *testing.T) {
	t.Parallel()
	const limit = 16000
	for _, tc := range []struct {
		name, mode, agent string
		wire              llm.Wire
		operator          *operatordefaults.LLM
		want              int
	}{
		{"azure", agentModeChat, "moss", llm.WireAzure, nil, 0},
		{"required", agentModeChat, "moss", llm.WireAnthropic, nil, limit},
		{"operator", agentModeChat, "moss", llm.WireOpenAI, &operatordefaults.LLM{MaxOutputTokens: 64}, limit},
		{"direct call", "call", "moss", llm.WireOpenAI, nil, limit},
		{"background", agentModeSubagent, "librarian", llm.WireOpenAI, nil, limit},
		{"other chat", agentModeChat, "coder", llm.WireOpenAI, nil, limit},
	} {
		l := agentLoop{
			ag:       &vocabulary.Agent{Package: vocabulary.PackageAssistant, Name: tc.agent},
			in:       agentInvocation{mode: tc.mode},
			provider: &providerConfig{wire: tc.wire, operator: tc.operator},
			params:   llm.Params{MaxTokens: limit},
		}
		if got := l.turnRequest(nil, true, false).Params.MaxTokens; got != tc.want || l.params.MaxTokens != limit {
			t.Errorf("%s: request limit %d, want %d, run limit %d", tc.name, got, tc.want, l.params.MaxTokens)
		}
		if tc.mode == agentModeChat {
			req := l.turnRequest(nil, false, true)
			if req.Params.MaxTokens != tc.want || !req.DisableTools {
				t.Errorf("%s: continue limit %d, want %d with tools disabled", tc.name, req.Params.MaxTokens, tc.want)
			}
		}
	}
}

func TestChatEffortOnlyChangesWorkLimits(t *testing.T) {
	t.Parallel()
	declared := vocabulary.AgentBudgets{
		MaxTurns: 32, MaxToolCalls: 96, DeadlineSeconds: 600, Depth: 2, MaxParallelTools: 4,
		HighEffortMaxTurns: 64, HighEffortMaxToolCalls: 256, SpendCentsPerDay: new(300),
	}
	ag := &vocabulary.Agent{Budgets: declared, Params: map[string]any{"reasoningEffort": "low"}, Emit: []string{"~/notes/note"}}
	for _, tc := range []struct {
		effort                string
		turns, calls, seconds int
	}{
		{"", 32, 96, 600},
		{"low", 4, 12, 120},
		{"medium", 16, 48, 600},
		{"high", 64, 256, 600},
	} {
		got, err := chatEffort(ag, tc.effort)
		want := *ag
		want.Budgets.MaxTurns, want.Budgets.MaxToolCalls, want.Budgets.DeadlineSeconds = tc.turns, tc.calls, tc.seconds
		if err != nil || !reflect.DeepEqual(got, &want) || ag.Budgets != declared {
			t.Fatalf("effort %q = %+v, error %v, original %+v", tc.effort, got, err, ag.Budgets)
		}
	}
	ag.Budgets = vocabulary.AgentBudgets{MaxTurns: 1, MaxToolCalls: 2, DeadlineSeconds: 30}
	for _, effort := range []string{"low", "medium", "high"} {
		if got, err := chatEffort(ag, effort); err != nil || got.Budgets != ag.Budgets {
			t.Fatalf("%s widened a limit without an explicit grant: %+v, %v", effort, got, err)
		}
	}
	if _, err := chatEffort(ag, "unlimited"); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("unrecognized effort: %v", err)
	}
}
