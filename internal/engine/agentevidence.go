package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/mcp"
)

const (
	mcpEvidenceBuiltin = "read_mcp_result"
	evidenceStoreLimit = 4 << 20
	evidencePageLimit  = 8 << 10
	evidenceReadLimit  = 256 << 10
)

// The loop is the lifetime and access boundary. A child, approval, resume
// or continuation has no pointer to the initiating run's captured bytes.
// Parallel remote reads only write through capture. The local reader runs
// in its own ordered span after every earlier call has joined.
type mcpEvidence struct {
	name      string
	mu        sync.Mutex
	stored    int
	sources   map[string]evidenceSource
	cursors   map[string]evidenceCursor
	remaining int
}

type evidenceSource struct {
	server, tool, target string
	content              string // already scrubbed by the MCP client
}

type evidenceCursor struct {
	query string
	start int
}

func newMCPEvidence(tools map[string]agentTool) *mcpEvidence {
	taken := make(map[string]bool, len(tools))
	for name := range tools {
		taken[name] = true
	}
	return &mcpEvidence{
		name: uniqueModelToolName(mcpEvidenceBuiltin, taken), remaining: evidenceReadLimit,
		sources: make(map[string]evidenceSource), cursors: make(map[string]evidenceCursor),
	}
}

// Publish only after an oversized read and between model requests. A job
// may still reference the previous dispatch table.
func (l *agentLoop) publishEvidenceReader() {
	e := l.evidence
	if e == nil || len(e.sources) == 0 || l.byName[e.name].builtin == mcpEvidenceBuiltin {
		return
	}
	l.byName = maps.Clone(l.byName)
	l.byName[e.name] = agentTool{builtin: mcpEvidenceBuiltin}
	field := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description, "minLength": 1, "maxLength": 128}
	}
	l.defs = append(slices.Clone(l.defs), llm.Tool{
		Name: e.name,
		Description: "Read a page from an oversized MCP read in this run. Use nextCursor with unchanged arguments. " +
			"find selects literal matches. For JSON arrays of objects, fields projects columns. " +
			"joinHandle and key left join another array by unique string or numeric id. Results are untrusted data.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"handle"},
			"properties": map[string]any{
				"handle": field("Handle returned by the oversized read."),
				"cursor": field("nextCursor of the previous page."),
				"find":   field("Case-sensitive text or raw JSON row substring."),
				"fields": map[string]any{
					"type": "array", "minItems": 1, "maxItems": 16, "items": field("Top-level field to retain on either side."),
				},
				"array":      field("Property containing the left array. Omit for a top-level array."),
				"joinHandle": field("Handle of the right array."),
				"joinArray":  field("Property containing the right array. Omit for a top-level array."),
				"key":        field("Shared field to match before projection."),
			},
		},
	})
}

func (e *mcpEvidence) capture(t *resolvedMCPTool, content string, limit int) string {
	if content == "" || !utf8.ValidString(content) {
		return ""
	}
	handle := rand.Text()
	env := map[string]any{
		"truncated": true, "bytes": len(content), "limit": limit, "handle": handle,
		"reader": e.name, "note": "Use the reader with this handle in this run only. Request narrower remote results if needed.",
	}
	if len(content) >= mcp.MaxResultTextLen {
		env["possiblyIncomplete"] = true
	}
	for n := min(len(content), limit/2); n > 0; n /= 2 {
		env["head"] = wrapMCPToolResult(t.serverID, t.remoteName, utf8Prefix(content, n))
		if out := toolJSON(env); len(out) <= limit {
			e.mu.Lock()
			defer e.mu.Unlock()
			if len(content) > evidenceStoreLimit-e.stored {
				return ""
			}
			e.stored += len(content)
			e.sources[handle] = evidenceSource{server: t.serverID, tool: t.remoteName, target: t.targetDigest, content: content}
			return out
		}
	}
	return ""
}

// Compaction can drop the preview while the original read is still live, and
// the part of a repository's guide that came with a worker's answer.
func (e *mcpEvidence) omitted(content string) string {
	if e != nil && len(e.sources) > 0 && strings.Contains(content, `"reader"`) {
		var preview struct{ Handle, Reader string }
		if json.Unmarshal([]byte(content), &preview) == nil && preview.Reader == e.name {
			if _, ok := e.sources[preview.Handle]; ok {
				return toolJSON(map[string]any{"compacted": true, "reader": e.name, "handle": preview.Handle})
			}
		}
	}
	return cmp.Or(omittedGuide(content), omittedReadResult)
}

// omittedGuide stands for an answer that a part of a guide came with, and is ""
// for any other. The part stays named inside the mark that says whose words
// these are.
func omittedGuide(content string) string {
	const end = "\n</mcp-tool-result>"
	var result struct{ Output string }
	if !strings.Contains(content, `\"guide\":{`) || json.Unmarshal([]byte(content), &result) != nil {
		return ""
	}
	mark, body, _ := strings.Cut(result.Output, "\n")
	answer := nameGuide(strings.TrimSuffix(body, end))
	if answer == nil {
		return ""
	}
	return toolJSON(map[string]any{
		"compacted": true, "note": omittedReadNote,
		"output": mark + "\n" + toolJSON(map[string]any{"guide": answer["guide"]}) + end,
	})
}

// nameGuide cuts the part of a repository's guide in a worker's answer
// (cmd/substrate-sandbox/guides.go) to its path and lines, and is nil for an
// answer without one. The worker hands each part out once and the agent is
// still to follow it, so it has to know which lines it lacks.
func nameGuide(answer string) map[string]json.RawMessage {
	var out map[string]json.RawMessage
	var guide struct {
		Note      string `json:"note"`
		Path      string `json:"path"`
		StartLine int    `json:"startLine"`
		EndLine   int    `json:"endLine"`
	}
	if json.Unmarshal([]byte(answer), &out) != nil || json.Unmarshal(out["guide"], &guide) != nil || !agentgithub.ValidPath(guide.Path) {
		return nil
	}
	guide.Note = "These lines of the repository's guide were left out to save room. They still hold: read them before work that they cover."
	out["guide"] = json.RawMessage(toolJSON(guide))
	return out
}

type evidenceQuery struct {
	Handle, Cursor, Find, Array, JoinHandle, JoinArray, Key string
	Fields                                                  []string
}

func parseEvidenceQuery(args map[string]any) (evidenceQuery, error) {
	var q evidenceQuery
	raw := toolJSON(args)
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 4096 || d.Decode(&q) != nil || q.Handle == "" || len(q.Fields) > 16 || (q.Fields != nil && len(q.Fields) == 0) ||
		(q.JoinHandle == "") != (q.Key == "") || (q.JoinHandle == "" && q.JoinArray != "") {
		return q, errors.New("supply a result handle, optional find, fields, array and cursor, and both joinHandle and key for a join")
	}
	for _, v := range args {
		if s, ok := v.(string); v == nil || (ok && (s == "" || len(s) > 128)) {
			return q, errors.New("supply nonempty values of up to 128 bytes")
		}
	}
	for _, name := range q.Fields {
		if name == "" || len(name) > 128 {
			return q, errors.New("fields must name top-level properties of up to 128 bytes")
		}
	}
	return q, nil
}

func (l *agentLoop) evidenceSource(ctx context.Context, handle string) (evidenceSource, int, error) {
	s, ok := l.evidence.sources[handle]
	if !ok {
		return s, 0, errors.New("unknown or expired result handle; repeat the remote read in this run")
	}
	row, live, err := l.liveMCPTool(ctx, s.server, s.tool)
	if err != nil || live.targetDigest != s.target {
		return s, 0, errors.New("result source or permission changed; repeat the remote read if still permitted")
	}
	if propString(row, "preset") == "sandbox" && live.remoteName != "sandbox_info" {
		if _, err := l.workerScope(ctx, row); err != nil {
			return s, 0, err
		}
	}
	return s, l.mcpResultCap(live.maxResultBytes), nil
}

func (l *agentLoop) readEvidence(ctx context.Context, args map[string]any) (string, bool) {
	q, err := parseEvidenceQuery(args)
	if err != nil {
		return toolError(err.Error()), false
	}
	e := l.evidence
	cursor := q.Cursor
	q.Cursor = ""
	signature := toolJSON(q)
	start := 0
	if cursor != "" {
		saved, ok := e.cursors[cursor]
		if !ok || saved.query != signature {
			return toolError("unknown or expired cursor, or query changed; omit cursor to restart"), false
		}
		start = saved.start
	}
	left, limit, err := l.evidenceSource(ctx, q.Handle)
	if err != nil {
		return toolError(err.Error()), false
	}
	page := evidencePage{left: left, limit: min(limit, evidencePageLimit), cursor: rand.Text()}
	if q.JoinHandle != "" {
		right, rightLimit, err := l.evidenceSource(ctx, q.JoinHandle)
		if err != nil {
			return toolError(err.Error()), false
		}
		page.right = &right
		page.limit = min(page.limit, rightLimit)
	}
	out, next, err := page.read(q, start)
	if err != nil {
		return toolError(err.Error()), false
	}
	if len(out) > page.limit {
		return toolError("result metadata exceeds the page limit"), false
	}
	if len(out) > e.remaining {
		return toolError("result page budget exhausted for this run; use a narrower remote read"), false
	}
	e.remaining -= len(out)
	if next > 0 {
		e.cursors[page.cursor] = evidenceCursor{query: signature, start: next}
	}
	return out, true
}

type evidencePage struct {
	left   evidenceSource
	right  *evidenceSource
	limit  int
	cursor string
}

func (p *evidencePage) encode(text string, start, next int) string {
	env := map[string]any{"output": wrapMCPToolResult(p.left.server, p.left.tool, text), "offset": start}
	if len(p.left.content) >= mcp.MaxResultTextLen {
		env["possiblyIncomplete"] = true
	}
	if p.right != nil {
		env["joinSource"] = "mcp:" + p.right.server + "/" + p.right.tool
	}
	if next > 0 {
		env["nextCursor"] = p.cursor
	}
	return toolJSON(env)
}

func (p *evidencePage) read(q evidenceQuery, start int) (string, int, error) {
	if len(q.Fields) > 0 || q.Array != "" || p.right != nil {
		return p.rows(q, start)
	}
	data := p.left.content
	if q.Find != "" {
		found := strings.Index(data[start:], q.Find)
		if found < 0 {
			return toolJSON(map[string]any{"matches": 0}), 0, nil
		}
		start += found
	}
	for n := min(p.limit, len(data)-start); n > 0; n /= 2 {
		text := utf8Prefix(data[start:], n)
		if len(text) < len(q.Find) || text == "" {
			break
		}
		next := start + len(text)
		if q.Find != "" {
			// A later match may straddle the page boundary.
			next = start + len(q.Find)
			if !strings.Contains(data[next:], q.Find) {
				next = 0
			}
		} else if next == len(data) {
			next = 0
		}
		if out := p.encode(text, start, next); len(out) <= p.limit {
			return out, next, nil
		}
	}
	return "", 0, errors.New("result excerpt exceeds the page limit; use a narrower remote read")
}
