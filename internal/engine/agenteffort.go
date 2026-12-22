package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The registry's agent is shared by concurrent runs. Only the copy that
// starts a new chat run takes these limits. Queues, automatic resumes,
// calls, triggers and child agents keep their existing budget rules.
func chatEffort(ag *vocabulary.Agent, effort string) (*vocabulary.Agent, error) {
	if effort == "" {
		return ag, nil
	}
	run := *ag
	b := &run.Budgets
	switch effort {
	case "low":
		b.MaxTurns = min(b.MaxTurns, 4)
		b.MaxToolCalls = min(b.MaxToolCalls, 12)
		b.DeadlineSeconds = min(b.DeadlineSeconds, 120)
	case "medium":
		b.MaxTurns = min(b.MaxTurns, 16)
		b.MaxToolCalls = min(b.MaxToolCalls, 48)
	case "high":
		b.MaxTurns = max(b.MaxTurns, b.HighEffortMaxTurns)
		b.MaxToolCalls = max(b.MaxToolCalls, b.HighEffortMaxToolCalls)
	default:
		return nil, fmt.Errorf("%w: effort must be low, medium or high", substrate.ErrValidation)
	}
	return &run, nil
}

// sandboxLimits gives a chat's run in a sandbox its agent's high-effort
// limits. Reading, changing and testing a repository outlasts the ordinary
// ones. An effort its person chose for the request stays a ceiling, also for
// a run that resumes it.
func (l *agentLoop) sandboxLimits() {
	if l.in.mode != agentModeChat || l.in.environmentBinding == "" {
		return
	}
	effort := l.in.turnContext.effort
	if l.in.resume || l.in.continued {
		for _, row := range slices.Backward(l.rows) {
			if row.role() == "user" {
				effort, _ = row.props["effort"].(string)
				break
			}
		}
	}
	if effort == "low" || effort == "medium" {
		return
	}
	l.limits.MaxTurns = max(l.limits.MaxTurns, l.limits.HighEffortMaxTurns)
	l.limits.MaxToolCalls = max(l.limits.MaxToolCalls, l.limits.HighEffortMaxToolCalls)
}

// Keep effort beside the message that chose it, outside the shared system
// prefix. Only the opening message instructs the model about this run.
func (tc turnContext) withRunBudget(ag *vocabulary.Agent) turnContext {
	if tc.effort == "" || !ag.EngineGuidance() {
		return tc
	}
	var direction string
	switch tc.effort {
	case "low":
		direction = "Take the shortest useful path. Report gaps instead of pursuing speculative leads."
	case "medium":
		direction = "Break the task into steps, follow relevant leads and check the result."
	case "high":
		direction = "Work through the task end to end. Plan, test assumptions, change approach when blocked and verify outcomes. Stop when done or when progress needs the owner."
	}
	b := ag.Budgets
	tc.text = strings.TrimSuffix(tc.text, turnContextEnd) + fmt.Sprintf(
		"effort for this run only: %s (%d model turns, %d tool calls, %d seconds). %s Reserve a turn to report results and remaining work.\n",
		tc.effort, b.MaxTurns, b.MaxToolCalls, b.DeadlineSeconds, direction) + turnContextEnd
	return tc
}
