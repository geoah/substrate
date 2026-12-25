package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

type closeWorkspaceStub struct {
	stubDataset
	id      string
	version int64
	refusal error
}

func (s *closeWorkspaceStub) CloseAgentWorkspace(_ context.Context, actor substrate.Actor, taskID string, version int64) error {
	if actor != substrate.ActorPerson {
		return substrate.ErrForbidden
	}
	s.id, s.version = taskID, version
	return s.refusal
}

func TestWorkspaceCloseRefusesInPlainWords(t *testing.T) {
	for want, refusal := range map[int]error{http.StatusConflict: substrate.ErrConflict, http.StatusForbidden: substrate.ErrForbidden, http.StatusServiceUnavailable: substrate.ErrUnavailable} {
		env := newStubEnv(t, &closeWorkspaceStub{refusal: fmt.Errorf("%w: wait for the helper", refusal)})
		res := env.do(t, http.MethodPost, "/api/v1/substrate.reamde.dev/llm/task/draft/close", stubToken, map[string]any{"ifVersion": 7})
		wantStatus(t, res, want)
		var out substrate.ErrorEnvelope
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || out.Error.Message != "wait for the helper" {
			t.Errorf("%d says %q, %v", want, out.Error.Message, err)
		}
	}
}

func TestWorkspaceCloseRequiresExactVersionAndOnlyVersion(t *testing.T) {
	const path = "/api/v1/substrate.reamde.dev/llm/task/draft/close"
	stub := new(closeWorkspaceStub)
	env := newStubEnv(t, stub)
	body := map[string]any{"ifVersion": 7}
	wantStatus(t, env.do(t, http.MethodPost, path, "", body), http.StatusUnauthorized)
	wantStatus(t, env.do(t, http.MethodPost, path+"?revision=4", stubToken, body), http.StatusBadRequest)
	for _, invalid := range []map[string]any{
		{},
		{"ifVersion": 0},
		{"ifVersion": -1},
		{"ifVersion": nil},
		{"ifversion": 7},
		{"ifVersion": 7, "task": "substitute"},
		{"ifVersion": 7, "_scope": "somebody"},
		{"ifVersion": 7, "revision": 3},
		{"ifVersion": 7, "idleOnly": false},
	} {
		wantStatus(t, env.do(t, http.MethodPost, path, stubToken, invalid), http.StatusBadRequest)
	}
	if stub.id != "" {
		t.Fatal("invalid request reached the worker action")
	}
	res := env.do(t, http.MethodPost, path, stubToken, body)
	wantStatus(t, res, http.StatusOK)
	var out substrate.WorkspaceCloseResult
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || !out.Discarded || stub.id != "draft" || stub.version != 7 {
		t.Fatalf("wrong draft or receipt: %s, version %d, %s", stub.id, stub.version, res.Body.String())
	}
}
