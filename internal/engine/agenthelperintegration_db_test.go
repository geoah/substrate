package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The parent model's next request must contain the bounded write summary,
// not only the helper's prose, so it can reconcile parallel helper work.
func TestParentReceivesHelperWriteEvidence(t *testing.T) {
	t.Parallel()
	ds, fake := provisionRollupAgents(t)
	fake.script("rlead",
		fakeTurn{calls: []fakeCall{{"worker", toolArgs(t, map[string]any{"input": "write a task"})}}},
		fakeTurn{content: "I reviewed the helper's result."},
	)
	fake.script("rworker",
		fakeTurn{calls: []fakeCall{{"write", writeArgs(t, "put", rollupTask, fid("integration-task"), map[string]any{"name": "from helper"})}}},
		fakeTurn{content: "Task written."},
	)
	res, err := ds.CallAgent(context.Background(), rollupPackage+"/lead", "delegate")
	if err != nil {
		t.Fatalf("call: %v", err)
	}

	requests := fake.requestsOf("rlead")
	if len(requests) < 2 {
		t.Fatalf("parent requests = %d, want follow-up request", len(requests))
	}
	messages, _ := requests[1]["messages"].([]any)
	var evidence string
	for _, raw := range messages {
		message, _ := raw.(map[string]any)
		if message["role"] == "tool" && message["name"] == "worker" {
			evidence, _ = message["content"].(string)
		}
	}
	if evidence == "" || !strings.Contains(evidence, `"writes"`) || !strings.Contains(evidence, `"records":1`) || !strings.Contains(evidence, rollupTask) {
		t.Fatalf("parent tool result lacks child write evidence: %q", evidence)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(evidence), &result); err != nil {
		t.Fatalf("tool result is not JSON: %v", err)
	}
	if result["status"] != threadOK || result["reply"] != "Task written." {
		t.Fatalf("helper answer/status lost: %v", result)
	}
	if res.Status != threadOK {
		t.Fatalf("parent result: %+v", res)
	}
}
