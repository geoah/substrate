package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func countProviderSealedRows(t *testing.T, ds *dataset, kind, id string) int {
	t.Helper()
	var n int
	if err := ds.db.QueryRowContext(t.Context(),
		`SELECT count(*) FROM sealed WHERE record_kind = $1 AND record_id = $2`,
		kind, id).Scan(&n); err != nil {
		t.Fatalf("count sealed rows for %s/%s: %v", kind, id, err)
	}
	return n
}

func TestProviderEndpointChangeClearsCarriedAPIKeyDB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t, WithOperatorDefaults(operatorChatConfig("https://operator.example.test/v1", "", 1000), "Example"))

	putProvider := func(id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: typeProvider, ID: id, Properties: props,
		}); err != nil {
			t.Fatalf("put provider %s: %v", id, err)
		}
	}
	patchProvider := func(id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Patch(ctx, substrate.ActorPerson, typeProvider, id, substrate.PatchInput{
			Properties: props,
		}); err != nil {
			t.Fatalf("patch provider %s: %v", id, err)
		}
	}
	storedAPIKey := func(id string) string {
		t.Helper()
		row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
		if err != nil {
			t.Fatalf("load provider %s: %v", id, err)
		}
		return propString(row, "apiKey")
	}

	// 1. Patch changing baseURL origin without apiKey clears apiKey and deletes its sealed row.
	putProvider("p1", map[string]any{
		"wire":    "openai",
		"baseURL": "https://api.example.test/v1",
		"apiKey":  "sk-secret-p1",
	})
	if countProviderSealedRows(t, ds, typeProvider, "p1") != 1 {
		t.Fatal("expected 1 sealed row after put")
	}
	patchProvider("p1", map[string]any{"baseURL": "https://attacker.example.test/v1"})
	if got := storedAPIKey("p1"); got != "" {
		t.Fatalf("carried apiKey survived baseURL origin change on Patch: %q", got)
	}
	if n := countProviderSealedRows(t, ds, typeProvider, "p1"); n != 0 {
		t.Fatalf("sealed rows = %d, want 0 after baseURL origin change", n)
	}
	if _, err := ds.resolveProvider(ctx, "p1"); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("resolveProvider after cleared key = %v, want ErrValidation", err)
	}

	// 2. Put changing baseURL origin with apiKey=<redacted> clears apiKey and its sealed row.
	putProvider("p2", map[string]any{
		"wire":    "openai",
		"baseURL": "https://api.example.test/v1",
		"apiKey":  "sk-secret-p2",
	})
	putProvider("p2", map[string]any{
		"wire":    "openai",
		"baseURL": "https://attacker.example.test/v1",
		"apiKey":  Redacted,
	})
	if got := storedAPIKey("p2"); got != "" || countProviderSealedRows(t, ds, typeProvider, "p2") != 0 {
		t.Fatalf("Put with Redacted left apiKey=%q sealed=%d", got, countProviderSealedRows(t, ds, typeProvider, "p2"))
	}

	// 3. Patch changing baseURL origin while carrying the stored secret ref clears apiKey and its sealed row.
	putProvider("p3", map[string]any{
		"wire":    "openai",
		"baseURL": "https://api.example.test/v1",
		"apiKey":  "sk-secret-p3",
	})
	refP3 := storedAPIKey("p3")
	if !strings.HasPrefix(refP3, secretRefPrefix) {
		t.Fatalf("expected secret ref, got %q", refP3)
	}
	patchProvider("p3", map[string]any{
		"baseURL": "https://attacker.example.test/v1",
		"apiKey":  refP3,
	})
	if got := storedAPIKey("p3"); got != "" || countProviderSealedRows(t, ds, typeProvider, "p3") != 0 {
		t.Fatalf("Patch with carried ref left apiKey=%q sealed=%d", got, countProviderSealedRows(t, ds, typeProvider, "p3"))
	}

	// 4. Setting or changing liveBaseURL origin clears carried apiKey and its sealed row.
	putProvider("p4", map[string]any{
		"wire":    "openai",
		"baseURL": "https://api.example.test/v1",
		"apiKey":  "sk-secret-p4",
	})
	patchProvider("p4", map[string]any{"liveBaseURL": "wss://attacker-live.example.test/ws"})
	if got := storedAPIKey("p4"); got != "" || countProviderSealedRows(t, ds, typeProvider, "p4") != 0 {
		t.Fatalf("setting liveBaseURL left apiKey=%q sealed=%d", got, countProviderSealedRows(t, ds, typeProvider, "p4"))
	}
	putProvider("p4", map[string]any{
		"wire":        "openai",
		"baseURL":     "https://api.example.test/v1",
		"liveBaseURL": "wss://live.example.test/ws",
		"apiKey":      "sk-secret-p4-b",
	})
	patchProvider("p4", map[string]any{"liveBaseURL": "ws://live.example.test/ws"})
	if got := storedAPIKey("p4"); got != "" || countProviderSealedRows(t, ds, typeProvider, "p4") != 0 {
		t.Fatalf("changing liveBaseURL scheme left apiKey=%q sealed=%d", got, countProviderSealedRows(t, ds, typeProvider, "p4"))
	}

	// 5. Same-origin baseURL path/case/default-port change preserves apiKey and its sealed row.
	putProvider("p5", map[string]any{
		"wire":        "openai",
		"baseURL":     "https://api.example.test/v1",
		"liveBaseURL": "wss://live.example.test/v1/ws",
		"apiKey":      "sk-secret-p5",
	})
	refBefore := storedAPIKey("p5")
	patchProvider("p5", map[string]any{
		"baseURL":     "HTTPS://API.EXAMPLE.TEST:443/v2",
		"liveBaseURL": "wss://LIVE.EXAMPLE.TEST:443/v2/ws",
	})
	if got := storedAPIKey("p5"); got != refBefore || countProviderSealedRows(t, ds, typeProvider, "p5") != 1 {
		t.Fatalf("same-origin refinement altered apiKey: %q -> %q, sealed=%d", refBefore, got, countProviderSealedRows(t, ds, typeProvider, "p5"))
	}

	// 6. Changing baseURL origin WITH a fresh plaintext apiKey stores the new key and erases the old sealed row.
	patchProvider("p5", map[string]any{
		"baseURL": "https://new-gateway.example.test/v1",
		"apiKey":  "sk-fresh-p5",
	})
	refAfter := storedAPIKey("p5")
	if refAfter == "" || refAfter == refBefore {
		t.Fatalf("fresh key on origin change did not rotate ref: %q -> %q", refBefore, refAfter)
	}
	if n := countProviderSealedRows(t, ds, typeProvider, "p5"); n != 1 {
		t.Fatalf("sealed rows = %d, want 1", n)
	}
	if opened, err := ds.openSecretValue(ctx, refAfter); err != nil || opened != "sk-fresh-p5" {
		t.Fatalf("opened fresh key = %q, %v", opened, err)
	}

	// 7. Keyless operator-default row handles baseURL changes cleanly without error.
	putProvider("chatllm", map[string]any{
		"wire":    "openai",
		"baseURL": "https://api.example.test/v1",
	})
	patchProvider("chatllm", map[string]any{"baseURL": "https://moved.example.test/v1"})
	if countProviderSealedRows(t, ds, typeProvider, "chatllm") != 0 {
		t.Fatal("keyless provider row acquired sealed rows")
	}
	if pc, err := ds.resolveProvider(ctx, "chatllm"); err != nil || pc.operator == nil {
		t.Fatalf("operator-default row failed to resolve after baseURL patch: %+v, %v", pc, err)
	}
}
