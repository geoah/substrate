package engine

import (
	"strings"
	"testing"
)

func TestWatchBaseChangePrecedesPassingCI(t *testing.T) {
	ci := map[string]any{
		"pullRequest": map[string]any{"number": 1732, "state": "open", "commit": strings.Repeat("a", 40)},
		"checks":      []any{map[string]any{"name": "go test", "status": "completed", "conclusion": "success"}},
		"total":       1,
	}
	green := analyzeGitHubCISnapshot(ci, false)
	ci["baseMoved"] = true
	ci["testedBase"] = strings.Repeat("b", 40)
	ci["currentBase"] = strings.Repeat("c", 40)
	for _, scenario := range []struct {
		conflict bool
		reason   string
	}{{false, "base_changed"}, {true, "pr_conflict"}} {
		ci["conflict"] = scenario.conflict
		cur := analyzeGitHubCISnapshot(ci, false)
		if cur.fingerprint == green.fingerprint || !strings.Contains(cur.summary, "fresh approval") || strings.Contains(cur.summary, "merge conflict") != scenario.conflict {
			t.Fatalf("stale summary: %s", cur.summary)
		}
		for _, mode := range []string{watchModeAll, watchModeReviews, watchModeCI} {
			wake, end, reason := shouldWakeGitHubWatch(mode, green.checksMap(), green.fingerprint, cur)
			if !wake || !end || reason != scenario.reason {
				t.Fatalf("%s: wake=%t end=%t reason=%s", mode, wake, end, reason)
			}
		}
	}
	delete(ci, "baseMoved")
	ci["total"] = 2
	ci["partial"] = true
	cur := analyzeGitHubCISnapshot(ci, false)
	if wake, end, reason := shouldWakeGitHubWatch(watchModeCI, nil, "", cur); wake || end || reason != "" || cur.pending != 1 {
		t.Fatalf("missing check reported as passed: %+v", cur)
	}
}
