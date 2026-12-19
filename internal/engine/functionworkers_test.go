package engine

import (
	"errors"
	"testing"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestFunctionWorkerSelection(t *testing.T) {
	t.Parallel()
	const a, b = "rnd-00000000000000000000000001", "rnd-00000000000000000000000002"
	dir := t.TempDir()
	for _, bad := range []struct {
		dir string
		ids []string
	}{
		{"", []string{a}},
		{"relative", []string{a}},
		{dir, nil},
		{dir, []string{""}},
		{dir, []string{"owner.example.com"}},
		{dir, []string{"../" + a}},
		{dir, []string{"*", a}},
		{dir, []string{a, ""}},
		{dir, []string{a, " " + a}},
	} {
		if _, err := WithFunctionWorkers(bad.dir, bad.ids); err == nil {
			t.Errorf("accepted directory %q and selection %q", bad.dir, bad.ids)
		}
	}
	for _, ids := range [][]string{{" " + a}, {a, " " + b}, {"*"}} {
		option, err := WithFunctionWorkers(dir, ids)
		if err != nil {
			t.Fatal(err)
		}
		var o options
		option(&o)
		s := &service{workers: o.workers}
		for _, id := range []string{a, b} {
			ds := &dataset{svc: s, info: substrate.RepositoryInfo{ID: id}}
			if id == b && len(ids) == 1 && ids[0] != "*" {
				if ds.functionRunner() != runner.Shared {
					t.Fatal("the unselected repository lost its local runner")
				}
				continue
			}
			if ds.functionRunner() != s.workers.client || s.workers.client.Directory != dir {
				t.Fatalf("repository %s selected the wrong runner under %q", id, ids)
			}
			if err := ds.admitOutsideBodies(); err != nil {
				t.Fatalf("the API host's kernel decided worker admission: %v", err)
			}
		}
		s.outsideCode = "refuse"
		ds := &dataset{svc: s, info: substrate.RepositoryInfo{ID: a}}
		if err := ds.admitOutsideBodies(); !errors.Is(err, substrate.ErrGuard) {
			t.Fatalf("worker bypassed outside code policy: %v", err)
		}
	}
}

func TestFunctionWorkerRejectsRetiredGrantsBeforeDial(t *testing.T) {
	t.Parallel()
	option, err := WithFunctionWorkers(t.TempDir(), []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	var o options
	option(&o)
	ds := &dataset{
		svc: &service{workers: o.workers}, reg: registryWithOneFunction(t),
		info: substrate.RepositoryInfo{ID: "rnd-00000000000000000000000001"},
	}
	fn := ds.reg.Functions()[0]
	backend := &callBackend{inv: &invocation{ds: ds}, fn: fn}
	spec := ds.runnerSpec(fn)
	ds.reg = registryWithOneFunction(t)
	if err := backend.CheckWorkerGrant(spec); err != nil {
		t.Fatalf("an equivalent registry reload retired the grant: %v", err)
	}
	for name, change := range map[string]func(*vocabulary.Function){
		"effects": func(f *vocabulary.Function) { f.Caps.Emit = []string{"~/orders/entry"} },
		"calls":   func(f *vocabulary.Function) { f.Caps.Call = []string{"~/orders/add"} },
		"reads":   func(f *vocabulary.Function) { f.Caps.Reads = &vocabulary.FunctionReads{Calls: 1} },
		"network": func(f *vocabulary.Function) { f.Caps.Network = []string{"api.example.com"} },
		"body":    func(f *vocabulary.Function) { f.Source += "\n" },
	} {
		stale := *fn
		change(&stale)
		backend.fn = &stale
		_, err := ds.functionRunner().Invoke(t.Context(), ds.runnerSpec(&stale), runner.Input{}, backend)
		if !errors.Is(err, runner.ErrRetired) || !errors.Is(err, runner.ErrNotStarted) {
			t.Errorf("stale %s: got %v, want retirement before contacting a worker", name, err)
		}
	}
	wrong := spec
	wrong.Repository = "rnd-00000000000000000000000002"
	if err := backend.CheckWorkerGrant(wrong); !errors.Is(err, runner.ErrRetired) {
		t.Fatalf("another repository's spec was admitted: %v", err)
	}
	ds.reg.Remove(fn.Package)
	if err := backend.CheckWorkerGrant(spec); !errors.Is(err, runner.ErrRetired) {
		t.Fatalf("a removed function was admitted: %v", err)
	}
}
