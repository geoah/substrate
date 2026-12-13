package engine

import (
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestAutonomyReview(t *testing.T) {
	for _, tc := range []struct {
		choice      string
		read, write bool
	}{{"", false, false}, {"default", false, false}, {"ask", true, true}, {"read", false, true}, {"auto", false, false}} {
		if needsReview(tc.choice, true, false) != tc.read || needsReview(tc.choice, false, false) != tc.write || !needsReview(tc.choice, true, true) || !needsReview(tc.choice, false, true) {
			t.Errorf("unexpected review for %q", tc.choice)
		}
	}
	s := agentMCPServer{environment: &erow{}, grant: &erow{Props: map[string]any{"automatic": []any{"run_script", "workspace_publish"}}}}
	if !s.automatic("run_script") || s.automatic("workspace_publish") {
		t.Fatal("unsafe automatic actions")
	}
	s.policy = map[string]any{"toolOverrides": []any{map[string]any{"tool": "run_script", "approval": vocabulary.FunctionApprovalRequired}}}
	if s.automatic("run_script") {
		t.Fatal("standing consent overrode a required review")
	}
	loop := agentLoop{ds: &dataset{}, in: agentInvocation{autonomy: autonomyAuto}}
	tool := resolvedMCPTool{sandbox: true, automatic: true, remoteName: "run_script", approval: vocabulary.FunctionApprovalRequired}
	if !loop.reviewRemoteCall(t.Context(), &tool) || loop.reviewRemoteCall(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), &tool) {
		t.Fatal("standing consent requires a person")
	}
}
