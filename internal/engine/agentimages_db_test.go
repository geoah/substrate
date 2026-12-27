package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
)

const chatTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func TestChatImagesSurviveReplay(t *testing.T) {
	ds, fake := openAgentDataset(t)
	log := logRequests(ds)
	ctx := context.Background()
	fake.script("chat", fakeTurn{content: "first"}, fakeTurn{content: "second"})
	data, err := base64.StdEncoding.DecodeString(chatTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	info, err := ds.PutBlob(ctx, substrate.ActorPerson, substrate.BlobUpload{}, data, "")
	if err != nil {
		t.Fatal(err)
	}
	in := substrate.ChatInput{MessageID: "chatimages", Images: []string{info.Digest}}
	bad, err := ds.PutBlob(ctx, substrate.ActorPerson, substrate.BlobUpload{MediaType: "image/png"}, []byte("not a picture"), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, images := range [][]string{{bad.Digest}, {info.Digest, info.Digest, info.Digest, info.Digest, info.Digest}} {
		if _, _, err := sendChat(ds, substrate.ChatInput{Message: "Bad", Images: images}); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("invalid images accepted: %v", err)
		}
	}
	res, _, err := sendChat(ds, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Images = []string{info.Digest, info.Digest}
	if _, _, err = sendChat(ds, in); !errors.Is(err, substrate.ErrMessageIDTaken) {
		t.Fatalf("reused id with different images: %v", err)
	}
	if _, _, err = sendChat(ds, substrate.ChatInput{Thread: res.Thread, Message: "Again", Images: []string{}}); err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf("chat")
	if len(reqs) != 2 {
		t.Fatalf("got %d requests", len(reqs))
	}
	messages := log.all()[1].Messages
	if last := messages[len(messages)-1]; last.Content != "Again" || last.ImageDigests != nil {
		t.Fatal("a text-only follow-up with an empty image list must match its replay")
	}
	for _, req := range reqs {
		body, _ := json.Marshal(req)
		if !strings.Contains(string(body), chatTestPNG) {
			t.Fatalf("no image in %s", body)
		}
	}
}

func TestToolImageStoredOutsideTranscriptText(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	data, err := base64.StdEncoding.DecodeString(chatTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	mountTestSandbox(t, ds, mcp.Tool{Name: "workspace_status", Hints: mcp.Hints{ReadOnly: true}, Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
		return mcp.LargeResult{Value: map[string]any{"exitCode": 0}, PNG: data}, nil
	}})
	fake.script("mcp", fakeTurn{calls: []fakeCall{{name: "mcp_demo_workspace_status", args: "{}"}}}, fakeTurn{content: "Here."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Take a screenshot"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := threadMessages(t, ds, res.Thread)
	encoded, _ := json.Marshal(rows)
	if strings.Contains(string(encoded), chatTestPNG) || !strings.Contains(string(encoded), blobDigest(data)) {
		t.Fatalf("wrong transcript: %s", encoded)
	}
	reqs := fake.requestsOf("mcp")
	last, _ := json.Marshal(reqs[len(reqs)-1])
	if !strings.Contains(string(last), chatTestPNG) {
		t.Fatalf("no screenshot in %s", last)
	}
}

func TestQueuedChatPicture(t *testing.T) {
	ds, fake := openAgentDataset(t)
	data, err := base64.StdEncoding.DecodeString(chatTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	info, err := ds.PutBlob(t.Context(), substrate.ActorPerson, substrate.BlobUpload{}, data, "")
	if err != nil {
		t.Fatal(err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	fake.script("lib", fakeTurn{calls: []fakeCall{{"query", listWidgets}}, arrived: arrived, release: release}, fakeTurn{content: "done"})
	turn := startChat(ds, librarian, substrate.ChatInput{Message: "list widgets", MessageID: "m0"})
	waitArrived(t, arrived, "the first call")
	thread := turn.log.waitFor(t, substrate.AgentEventThread).Thread
	queued := startChat(ds, librarian, substrate.ChatInput{Thread: thread, MessageID: "pic1", Images: []string{info.Digest}})
	ev := queued.log.waitFor(t, substrate.AgentEventMessageQueued)
	close(release)
	if len(ev.Images) != 1 || ev.Images[0] != info.Digest {
		t.Fatalf("queued event: %+v", ev)
	}
	if _, err := turn.wait(t); err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf("lib")
	body, _ := json.Marshal(reqs[len(reqs)-1])
	if !strings.Contains(string(body), chatTestPNG) {
		t.Fatalf("missing queued picture: %s", body)
	}
}

// A foreground screenshot may finish after the owner approves workspace_exec.
// The resumed turn must see both the PNG and the digest it can show the owner.
func TestApprovedWorkspaceScreenshot(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	data, err := base64.StdEncoding.DecodeString(chatTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	mountTestSandbox(t, ds, mcp.Tool{
		Name: "workspace_exec", Input: map[string]any{"type": "object"},
		Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return mcp.LargeResult{Value: map[string]any{"revision": 2, "exitCode": 0, "output": "passed"}, PNG: data}, nil
		},
	})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_exec", `{"task":"first","revision":1,"command":"node check.js $SUBSTRATE_SCREENSHOT"}`}}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "Here is the screenshot."},
	)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Take a screenshot"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("expected a pending approval, got %d", len(held))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed chat after workspace approval", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Here is the screenshot."
	})
	reqs := fake.requestsOf("mcp")
	last := toolJSON(reqs[len(reqs)-1]["messages"])
	if !strings.Contains(last, chatTestPNG) || !strings.Contains(last, blobDigest(data)) || !strings.Contains(last, "passed") {
		t.Fatalf("missing screenshot, digest or command output after approval: %s", last)
	}
}
