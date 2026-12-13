package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
)

func evidenceOutput(t *testing.T, raw string) (map[string]any, string) {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	output, _ := env["output"].(string)
	_, rest, ok := strings.Cut(output, "\n")
	text, wrapped := strings.CutSuffix(rest, "\n</mcp-tool-result>")
	if !ok || !wrapped || !strings.HasPrefix(output, "<mcp-tool-result ") {
		t.Fatalf("unwrapped evidence %s", raw)
	}
	return env, text
}

func TestMCPEvidenceTextAndLiteralMatches(t *testing.T) {
	t.Parallel()
	data := strings.Repeat("café 🍃\n<&\\", 200) + "needle first" + strings.Repeat("X", 1300) + "needle last"
	p := evidencePage{left: evidenceSource{server: "one", tool: "list", content: data}, limit: 1024, cursor: "next"}
	var full strings.Builder
	for offset := 0; ; {
		raw, next, err := p.read(evidenceQuery{}, offset)
		if err != nil || len(raw) > p.limit {
			t.Fatalf("page len=%d, err=%v", len(raw), err)
		}
		env, text := evidenceOutput(t, raw)
		if intFrom(env["offset"]) != offset || (env["nextCursor"] == p.cursor) != (next > 0) {
			t.Fatalf("bad page offsets: %s", raw)
		}
		full.WriteString(text)
		if next == 0 {
			break
		}
		if next <= offset {
			t.Fatal("page did not advance")
		}
		offset = next
	}
	if full.String() != data {
		t.Fatal("escaped or multibyte text changed across pages")
	}
	q := evidenceQuery{Find: "needle"}
	raw, next, err := p.read(q, 0)
	if err != nil || !strings.Contains(raw, "needle first") || next == 0 {
		t.Fatalf("first match = %q, %v", raw, err)
	}
	raw, next, err = p.read(q, next)
	if err != nil || !strings.Contains(raw, "needle last") || next != 0 {
		t.Fatalf("last match = %q, %v", raw, err)
	}
}

func TestMCPEvidenceProjectionAndJoin(t *testing.T) {
	t.Parallel()
	left := evidenceSource{server: "demo", tool: "issues", content: `{"items":[{"id":9007199254740993,"title":"one","omit":"x"},{"id":2,"title":"skip"},{"id":"9007199254740993","title":"other"}]}`}
	right := evidenceSource{server: "source", tool: "reviews", content: `[{"id":9007199254740993,"author":"ada","omit":"secret"}]`}
	p := evidencePage{left: left, right: &right, limit: 1024}
	q := evidenceQuery{Fields: []string{"title", "author"}, Find: "9007199254740993", Array: "items", Key: "id"}
	raw, next, err := p.read(q, 0)
	if err != nil || next != 0 {
		t.Fatalf("join = %s, %v", raw, err)
	}
	env, text := evidenceOutput(t, raw)
	if env["joinSource"] != "mcp:source/reviews" || text != `[{"index":0,"match":{"index":0,"value":{"author":"ada"}},"value":{"title":"one"}},{"index":2,"match":null,"value":{"title":"other"}}]` {
		t.Fatalf("join output = %s", raw)
	}
	for _, invalid := range []string{
		`[{"id":"x"},{"id":"x"}]`, `[{"id":null}]`, `[{"id":1}`, `[{"key":"missing"}]`, `[1]`, `{}`,
		strings.Repeat(" ", mcp.MaxResultTextLen) + "[]",
	} {
		right.content = invalid
		if _, _, err := p.read(q, 0); err == nil {
			t.Errorf("accepted malformed, incomplete or ambiguous join source of length %d", len(invalid))
		}
	}
}

func TestMCPEvidencePagesRows(t *testing.T) {
	t.Parallel()
	var rows []map[string]any
	for i := range 85 {
		rows = append(rows, map[string]any{"i": i, "large": strings.Repeat("X", 1400)})
	}
	p := evidencePage{left: evidenceSource{content: toolJSON(rows)}, limit: 1024, cursor: "next"}
	if _, _, err := p.read(evidenceQuery{Fields: []string{"large"}}, 0); err == nil {
		t.Fatal("quietly dropped an oversized row")
	}
	seen := 0
	for {
		out, next, err := p.read(evidenceQuery{Fields: []string{"i"}}, seen)
		if err != nil || len(out) > p.limit {
			t.Fatalf("page len=%d, err=%v", len(out), err)
		}
		_, text := evidenceOutput(t, out)
		var page []evidenceMatch
		if err := json.Unmarshal([]byte(text), &page); err != nil || len(page) == 0 {
			t.Fatalf("empty or malformed page %q", text)
		}
		for _, row := range page {
			if row.Index != seen || string(row.Value["i"]) != fmt.Sprint(seen) {
				t.Fatalf("row %d = %+v", seen, row)
			}
			seen++
		}
		if next == 0 {
			break
		}
		if next != seen {
			t.Fatalf("cursor skipped a row, next %d, want %d", next, seen)
		}
	}
	if seen != len(rows) {
		t.Fatalf("saw %d rows of %d", seen, len(rows))
	}
}

func TestMCPEvidenceCaptureBoundAndAlias(t *testing.T) {
	t.Parallel()
	l := &agentLoop{byName: map[string]agentTool{mcpEvidenceBuiltin: {builtin: "other"}}}
	l.evidence = newMCPEvidence(l.byName)
	l.publishEvidenceReader()
	if len(l.defs) != 0 {
		t.Fatal("offered reader before any oversized read")
	}
	data := strings.Repeat("z", 128<<10)
	source := &resolvedMCPTool{serverID: "demo", remoteName: "list", targetDigest: "digest"}
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			raw := l.evidence.capture(source, data, 1024)
			if len(raw) > 1024 {
				t.Errorf("oversized preview len %d", len(raw))
			}
		})
	}
	wg.Wait()
	if l.evidence.stored != evidenceStoreLimit || len(l.evidence.sources) != evidenceStoreLimit/len(data) || l.evidence.capture(source, data, 1024) != "" {
		t.Fatalf("unexpected stored bytes %d, retained handles %d", l.evidence.stored, len(l.evidence.sources))
	}
	before := l.byName
	l.publishEvidenceReader()
	l.publishEvidenceReader()
	if len(l.defs) != 1 || l.defs[0].Name != mcpEvidenceBuiltin+"_2" || len(before) != 1 || l.toolConcurrentSafe(l.defs[0].Name) {
		t.Fatal("reader was duplicated, concurrent, or rewrote the previous request")
	}
}

func TestMCPEvidenceQueryValidation(t *testing.T) {
	t.Parallel()
	for _, v := range []map[string]any{
		nil,
		{"handle": 7},
		{"handle": "h", "fields": "name"},
		{"handle": "h", "find": 4},
		{"handle": "h", "fields": []string{}},
		{"handle": "h", "joinHandle": "r"},
		{"handle": "h", "key": "id"},
		{"handle": "h", "find": strings.Repeat("x", 129)},
		{"handle": "h", "unknown": true},
	} {
		if _, err := parseEvidenceQuery(v); err == nil {
			t.Errorf("accepted %v", v)
		}
	}
}
