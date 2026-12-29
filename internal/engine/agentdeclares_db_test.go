package engine

// An archive pass that pauses for the agents in flight holds its snapshot
// meanwhile (archivepace.go), and an index build waits for every older
// snapshot. While a declaration built its indexes itself, an agent's waited
// for the pass that waited for the agent, until its deadline (#1496). No
// declaration waits for a build any more (indexkeep.go), so the agent's ends
// while the pass still pauses.

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

func TestAnArchitectsDeclarationEndsWhileAnArchivePassPausesForAgents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The pass is run by hand at the step below; the interval keeps the
	// ticker's own out of the way. armed marks that pass's first line, where
	// it pauses for the agents in flight with its snapshot held.
	var armed atomic.Bool
	var first sync.Once
	pausing := make(chan struct{})
	ds, fake, repo := openMossDataset(t,
		WithArchiveInterval(time.Hour),
		WithTestArchiveYieldAt(1),
		WithTestArchivePaceHook(func(string, int64) {
			if armed.Load() {
				first.Do(func() { close(pausing) })
			}
		}),
	)
	pad := repo + "/scratch/pad"
	note := repo + "/garden/note"
	docs := []any{
		map[string]any{
			"kind":     kindPackage,
			"metadata": map[string]any{"id": repo + "/garden"},
			"data":     map[string]any{"authority": repo, "package": "garden"},
		},
		map[string]any{
			"kind":     kindKind,
			"metadata": map[string]any{"id": note},
			"data": map[string]any{
				"authority": repo, "package": "garden",
				"description":     "A note about the garden, written on a pad.",
				"names":           map[string]any{"singular": "note"},
				"displayTemplate": "{name}",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "what the note is about"},
					"pad":  map[string]any{"type": "reference", "kind": pad, "description": "the pad it is written on"},
				},
			},
		},
	}

	asked, answer := make(chan struct{}), make(chan struct{})
	// Released on every way out: a model call still held blocks the fake's
	// server at cleanup.
	release := sync.OnceFunc(func() { close(answer) })
	defer release()
	fake.script(mossModel,
		fakeTurn{calls: []fakeCall{{"architect", toolArgs(t, map[string]any{
			"input": "The owner asked to keep garden notes, each on a pad. The owner asked for this.",
		})}}},
		// The architect's model call waits here while the pass starts, so
		// both loops are in flight when it does.
		fakeTurn{arrived: asked, release: answer, calls: []fakeCall{{"vocabulary", toolArgs(t, map[string]any{"documents": docs})}}},
		fakeTurn{content: "Applied " + note + "."},
		fakeTurn{content: "Your garden notes have a home."},
	)
	type chatted struct {
		res *substrate.AgentResult
		err error
	}
	chat := make(chan chatted, 1)
	go func() {
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mossID, substrate.ChatInput{Message: "keep garden notes for me, each on one of my pads"}, nil)
		chat <- chatted{res, err}
	}()
	select {
	case <-asked:
	case <-time.After(30 * time.Second):
		t.Fatal("the architect never called its model")
	}

	// A pass over what the registration and the turn wrote, taken while
	// Moss and its architect run: it pauses at its first line, its snapshot
	// held.
	armed.Store(true)
	passed := make(chan error, 1)
	go func() { passed <- ds.ArchivePass(ctx) }()
	select {
	case <-pausing:
	case err := <-passed:
		t.Fatalf("the archive pass ended before it copied a line: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the archive pass never reached a line to copy")
	}

	// The architect applies the kind beside the paused pass.
	release()
	var got chatted
	select {
	case got = <-chat:
	case <-time.After(45 * time.Second):
		t.Fatal("the architect's declaration did not finish")
	}
	if got.err != nil {
		t.Fatalf("chat: %v", got.err)
	}
	if got.res.Status != threadOK {
		t.Fatalf("Moss settled %q (%s), want ok", got.res.Status, got.res.Reason)
	}
	if _, err := ds.resolveType(note); err != nil {
		t.Fatalf("the architect's kind is not declared: %v", err)
	}
	select {
	case err := <-passed:
		if err != nil {
			t.Fatalf("archive pass: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the archive pass did not finish after the agents returned")
	}
}
