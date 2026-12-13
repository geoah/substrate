package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func mountTestSandbox(t *testing.T, ds *dataset, tools ...mcp.Tool) {
	t.Helper()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"preset": "sandbox"})
	worker := mcp.NewToolServer("worker", "1", tools)
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		input, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		status, output := worker.Handle(req.Context(), nil, input, req.Header.Get("MCP-Protocol-Version"))
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(output))}, nil
	})
	if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, ref.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMCPWorkspaceApprovalBindsFullWorkerReview(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	const review = "Base main at a pinned SHA\n+ reviewed"
	var published atomic.Int32
	var scope atomic.Value
	handler := func(name string) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args struct {
				Scope  string `json:"_scope"`
				Offset int
				Review string
			}
			if json.Unmarshal(raw, &args) != nil || len(args.Scope) != 64 {
				t.Errorf("worker missing scope")
				return nil, io.ErrUnexpectedEOF
			}
			if scope.Load() == nil {
				scope.Store(args.Scope)
			}
			if scope.Load() != args.Scope {
				t.Error("scope changed between preview and execution")
			}
			if name == "workspace_publish" {
				if args.Review != review {
					t.Errorf("published review %q", args.Review)
				}
				published.Add(1)
				return map[string]int{"number": 1}, nil
			}
			if args.Offset == 0 {
				return map[string]any{"chunk": review[:6], "nextOffset": 6, "bytes": len(review)}, nil
			}
			return map[string]any{"chunk": review[6:], "bytes": len(review)}, nil
		}}
	}
	mountTestSandbox(t, ds, handler("workspace_diff"), handler("workspace_publish"))
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_publish", `{"task":"draft","revision":2,"title":"PR","body":"Fix","review":"forged"}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_publish", `{"task":"draft","revision":2,"title":"PR","body":"Fix"}`}}},
		fakeTurn{content: "Ready to review."}, fakeTurn{content: "Published."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Open a PR"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 || published.Load() != 0 {
		t.Fatalf("pending %d published %d", len(cards), published.Load())
	}
	args, _ := cards[0].Props["arguments"].(map[string]any)
	if args["review"] != review || args["_scope"] != nil {
		t.Fatal("approval must carry the whole worker review and no private scope")
	}
	if err := ds.decideApprovalFromVoice(ctx, substrate.ActorPerson, cards[0].ID, true); err == nil {
		t.Fatal("voice approved a diff")
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reviewed pull request", func() bool { return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalDone })
	if published.Load() != 1 {
		t.Fatal("approved patch did not publish once")
	}
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	loop := agentLoop{ds: ds, ag: ag, threadID: "other"}
	other, err := loop.workerScope(ctx, row)
	if err != nil || other == scope.Load() {
		t.Fatal("different conversation shared workspace")
	}
	if _, err := loop.workerScope(t.Context(), row); err == nil {
		t.Fatal("personless job accessed workspace")
	}
	if strings.Contains(toolJSON(fake.requestsOf("mcp")), scope.Load().(string)) {
		t.Fatal("private scope in model input")
	}
}
