package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/geoah/substrate/internal/mcp"
)

// Decode one object at a time so a large array of scalars cannot inflate
// into an unbounded interface tree. A malformed source never yields a
// plausible partial join.
func (s evidenceSource) rows(array string) ([]json.RawMessage, error) {
	if len(s.content) >= mcp.MaxResultTextLen || !json.Valid([]byte(s.content)) {
		return nil, errors.New("source may be incomplete or is not JSON; omit fields and join to read text")
	}
	raw := []byte(s.content)
	if array != "" {
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil || obj[array] == nil {
			return nil, errors.New("array property missing")
		}
		raw = obj[array]
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if first, err := d.Token(); err != nil || first != json.Delim('[') {
		return nil, errors.New("expected an array of objects; use array or joinArray to select one")
	}
	var rows []json.RawMessage
	for d.More() {
		if len(rows) == 4096 {
			return nil, errors.New("array exceeds 4096 rows; request a smaller source page")
		}
		var row json.RawMessage
		if d.Decode(&row) != nil || len(row) == 0 || row[0] != '{' {
			return nil, fmt.Errorf("source row %d is not an object", len(rows))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

type evidenceObject map[string]json.RawMessage

func (q evidenceQuery) project(raw json.RawMessage) (evidenceObject, any, error) {
	var obj evidenceObject
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, nil, errors.New("invalid JSON row")
	}
	var key any
	if q.Key != "" {
		// Preserve exact numeric ids and distinguish them from strings.
		d := json.NewDecoder(bytes.NewReader(obj[q.Key]))
		d.UseNumber()
		if d.Decode(&key) != nil {
			return nil, nil, errors.New("missing join key")
		}
		switch key.(type) {
		case string, json.Number:
		default:
			return nil, nil, errors.New("join key must be a string or number")
		}
	}
	if len(q.Fields) == 0 {
		return obj, key, nil
	}
	selected := make(evidenceObject)
	for _, name := range q.Fields {
		if value, ok := obj[name]; ok {
			selected[name] = value
		}
	}
	return selected, key, nil
}

type evidenceMatch struct {
	Index int            `json:"index"`
	Value evidenceObject `json:"value"`
}

func (p *evidencePage) rows(q evidenceQuery, start int) (string, int, error) {
	rows, err := p.left.rows(q.Array)
	if err != nil {
		return "", 0, err
	}
	index := map[any]*evidenceMatch{}
	if p.right != nil {
		right, err := p.right.rows(q.JoinArray)
		if err != nil {
			return "", 0, fmt.Errorf("join source: %w", err)
		}
		for i, raw := range right {
			row, id, err := q.project(raw)
			if err != nil {
				return "", 0, fmt.Errorf("join source row %d: %w", i, err)
			}
			if index[id] != nil {
				return "", 0, fmt.Errorf("duplicate join key in rows %d and %d of join source; narrow the source", index[id].Index, i)
			}
			index[id] = &evidenceMatch{Index: i, Value: row}
		}
	}
	page := make([]map[string]any, 0, 32)
	next := 0
	for i := start; i < len(rows); i++ {
		if q.Find != "" && !strings.Contains(string(rows[i]), q.Find) {
			continue
		}
		row, id, err := q.project(rows[i])
		if err != nil {
			return "", 0, fmt.Errorf("source row %d: %w", i, err)
		}
		item := map[string]any{"index": i, "value": row}
		if p.right != nil {
			item["match"] = index[id] // null preserves the unmatched left row
		}
		if len(page) == cap(page) || len(p.encode(toolJSON(append(page, item)), start, i+1)) > p.limit {
			if len(page) == 0 {
				return "", 0, fmt.Errorf("row %d exceeds the page limit; select fewer fields or read text", i)
			}
			next = i
			break
		}
		page = append(page, item)
	}
	return p.encode(toolJSON(page), start, next), next, nil
}
