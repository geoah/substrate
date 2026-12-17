package commands

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testenv"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Measure dead space independently of the command's report, including the
// primary index. Rolling the fixture back leaves no extra logical data.
func TestReclaimReturnsSpaceWithoutChangingHistory(t *testing.T) {
	h := newHarness(t)
	e := testenv.Start(t)
	t.Setenv(dsnEnv, e.DSN)
	t.Setenv(dataRootEnv, "")
	db, err := sql.Open("pgx", e.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	files := func() (size, file, historyFile int64, history string) {
		t.Helper()
		if err := db.QueryRow(`
			SELECT pg_total_relation_size('refs'), pg_relation_filenode('refs'), pg_relation_filenode('changelog'),
			       md5(string_agg(c::text, '' ORDER BY c.repository, c.seq)) FROM changelog c`).Scan(&size, &file, &historyFile, &history); err != nil {
			t.Fatal(err)
		}
		return
	}
	out, _ := h.mustRun("database", "reclaim")
	if !strings.Contains(out, "changelog") || !strings.Contains(out, "No changes made") {
		t.Fatal(out)
	}
	if _, _, err := h.run("database", "reclaim", "--apply"); !errors.Is(err, engine.ErrDatabaseHasAnotherWriter) {
		t.Fatalf("reclaim beside a server: %v", err)
	}
	e.Stop()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`
		INSERT INTO refs(repository, src_kind, src, property, dst_kind, dst)
		SELECT id, '~/fixture/item', i::text, 'parent', '~/fixture/item', 'one'
		FROM repositories CROSS JOIN generate_series(1, 20000) i`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	before, file, historyFile, history := files()
	h.mustRun("database", "reclaim", "--table", "refs")
	if _, _, err := h.run("database", "reclaim", "--apply", "--table", "repositories"); err == nil {
		t.Fatal("rewrote a table outside the list")
	}
	if _, previewFile, _, _ := files(); previewFile != file {
		t.Fatal("preview or refusal rewrote refs")
	}
	out, _ = h.mustRun("database", "reclaim", "--apply", "--table", "refs")
	after, newFile, unchanged, got := files()
	t.Logf("%s", out)
	if after >= before || file == newFile || unchanged != historyFile || history != got {
		t.Fatalf("refs %d -> %d, files %d -> %d, changelog %d -> %d, same history %t", before, after, file, newFile, historyFile, unchanged, got == history)
	}
	out, _ = h.mustRun("database", "reclaim", "--apply")
	_, _, rewritten, got := files()
	if rewritten == historyFile || history != got || !strings.Contains(out, "completed") {
		t.Fatalf("reclaim all: %s, history unchanged %t", out, history == got)
	}
}

func TestOfflineRetentionUsesTheRepositoryPolicy(t *testing.T) {
	h := newHarness(t)
	root, key := t.TempDir(), testenv.MintCredentialKey()
	const repo = "space.example.com"
	e := testenv.Start(t, testenv.WithRepository(repo), testenv.WithDataRoot(root), testenv.WithCredentialKey(key),
		testenv.WithEngineOptions(engine.WithRecordSeed(false)))
	t.Setenv(dsnEnv, e.DSN)
	t.Setenv(dataRootEnv, root)
	t.Setenv(credentialKeyEnv, key)
	t.Setenv("SUBSTRATE_DELETIONS_KEPT", "0")
	t.Setenv("SUBSTRATE_COMPACTION_INTERVAL", "off")
	const pkg = repo + "/items"
	docs := []map[string]any{vocabulary.PackageManifest(pkg, 1)}
	for _, kind := range []string{"brief", "forever"} {
		docs = append(docs, vocabulary.KindManifest(pkg, map[string]any{"singular": kind},
			map[string]any{"properties": map[string]any{"note": map[string]any{"type": "string"}}}))
	}
	e.ApplyVocabulary(docs...)
	put := func(path string, props map[string]any) {
		t.Helper()
		e.MustJSON(http.MethodPut, "/api/v1/"+path, map[string]any{"properties": props}, nil)
	}
	put("substrate.reamde.dev/core/retention/brief", map[string]any{
		"appliesTo": map[string]any{"ref": "substrate.reamde.dev/core/kind/~/items/brief"},
		"retention": "none",
	})
	const (
		brief   = pkg + "/brief/00000000000000000000000001"
		forever = pkg + "/forever/00000000000000000000000002"
	)
	const view = "substrate.reamde.dev/console/collectionview"
	const removed = "memory-retired"
	// An owner made and deleted this view before the seed shipped it.
	// No package ever wrote it, so its id in the seed is the only guard
	// against losing the owner's deletion on an offline pass.
	put(view+"/"+removed, map[string]any{
		"appliesTo": map[string]any{"ref": "substrate.reamde.dev/core/kind/substrate.reamde.dev/llm/memory"},
		"name":      "Archived memories",
	})
	e.MustJSON(http.MethodDelete, "/api/v1/"+view+"/"+removed, nil, nil)
	ds, err := e.Service.Dataset(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.RunGC(t.Context()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("pgx", e.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	checkDeletion := func(want int) {
		t.Helper()
		var lines, purges, records int
		if err := db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE op='gc'),
			(SELECT count(*) FROM records WHERE kind=$1 AND id=$2)
			FROM changelog WHERE kind=$1 AND record_id=$2`, view, removed).Scan(&lines, &purges, &records); err != nil {
			t.Fatal(err)
		}
		if lines != want || purges != 1 || records != 0 {
			t.Fatalf("deleted shipped view: got %d lines, %d purges and %d records, want %d, 1, 0", lines, purges, records, want)
		}
	}
	checkDeletion(3)
	// One page of candidate ids spans several committed batches.
	for i := range 30 {
		deleted := fmt.Sprintf("%s/forever/%026d", pkg, i+3)
		put(deleted, map[string]any{"note": "gone"})
		e.MustJSON(http.MethodDelete, "/api/v1/"+deleted+"?purge=true", nil, nil)
	}
	for _, path := range []string{brief, forever} {
		put(path, map[string]any{"note": strings.Repeat("compressible", 1000)})
		put(path, map[string]any{"note": "present"})
	}
	history := func() (map[string]engine.HistoryKind, engine.CompactionStatus) {
		t.Helper()
		out, _ := h.mustRun("repository", "history", repo, "-o", "json")
		var r struct {
			Kinds      []engine.HistoryKind
			Compaction engine.CompactionStatus
		}
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err)
		}
		kinds := map[string]engine.HistoryKind{}
		for _, k := range r.Kinds {
			kinds[k.Kind] = k
		}
		return kinds, r.Compaction
	}
	t.Setenv(credentialKeyEnv, "")
	if _, _, err := h.run("repository", "apply-retention", repo); err == nil || !strings.Contains(err.Error(), credentialKeyEnv) {
		t.Fatalf("missing key should refuse before taking the writer lock: %v", err)
	}
	t.Setenv(credentialKeyEnv, key)
	before, _ := history()
	b := before["~/items/brief"]
	if b.Retention != "none" || b.Entries != 2 || b.StoredBytes <= 0 || b.StoredBytes >= b.Bytes || before["~/items/forever"].Retention != "all" {
		t.Fatalf("wrong retention or size: %+v, %+v", b, before["~/items/forever"])
	}
	if _, _, err := h.run("repository", "apply-retention", repo); !errors.Is(err, engine.ErrDatabaseHasAnotherWriter) {
		t.Fatalf("apply retention beside a server: %v", err)
	}
	e.Stop()
	h.mustRun("repository", "apply-retention", repo)
	after, status := history()
	if after["~/items/brief"].Entries != 1 || after["~/items/forever"].Entries != before["~/items/forever"].Entries || status.Horizon != 0 || !status.ForeignDone || status.LastPass == nil {
		t.Fatalf("after a pass: %+v, %+v, %+v", after["~/items/brief"], after["~/items/forever"], status)
	}
	t.Setenv("SUBSTRATE_DELETIONS_KEPT", "-1s")
	if _, _, err := h.run("repository", "apply-retention", repo); err == nil {
		t.Fatal("accepted negative deletion retention")
	}
	t.Setenv("SUBSTRATE_DELETIONS_KEPT", "1ns")
	h.mustRun("repository", "apply-retention", repo)
	after, status = history()
	if after["~/items/forever"].Entries != 2 || status.Horizon == 0 {
		t.Fatalf("after opting into forgetting: %+v, %+v", after["~/items/forever"], status)
	}
	horizon := status.Horizon
	h.mustRun("repository", "apply-retention", repo)
	after, status = history()
	if after["~/items/forever"].Entries != 2 || status.Horizon != horizon {
		t.Fatalf("unstable on repeat: %+v, %+v", after["~/items/forever"], status)
	}
	checkDeletion(1)
	h.mustRun("repository", "rebuild", repo)
	reopened := testenv.Start(t, testenv.WithDSN(e.DSN), testenv.WithDataRoot(root), testenv.WithCredentialKey(key), testenv.WithoutRegistration())
	ds, err = reopened.Service.Dataset(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Get(t.Context(), view, removed); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("the server seeded the deleted view again after offline retention: %v", err)
	}
	if rec, err := ds.Get(t.Context(), "~/items/brief", "00000000000000000000000001"); err != nil || rec.Properties["note"] != "present" {
		t.Fatalf("rebuilt latest record: %+v, %v", rec, err)
	}
}
