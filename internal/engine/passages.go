package engine

import (
	"context"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Passages sees only the records already cut to the caller's access.
// Re-reading by id here would risk quoting a hidden value or a later edit.
func (ds *dataset) Passages(ctx context.Context, q string, records []*substrate.Record, started time.Time) (map[string][]substrate.Passage, bool, error) {
	// Spend only what remains of the search budget.
	bounded, cancel := context.WithDeadline(ctx, started.Add(ds.svc.searchBudget))
	defer cancel()
	hits, incomplete, err := ds.matchPassages(bounded, q, records)
	if err != nil && ctx.Err() == nil {
		if !deadlineErr(err, bounded, ctx) {
			ds.svc.log.Warn("search preview extraction failed", "error", err)
		}
		return hits, true, nil
	}
	return hits, incomplete, err
}

type passageCandidate struct {
	path    string
	excerpt substrate.Passage
}

func (ds *dataset) matchPassages(ctx context.Context, q string, records []*substrate.Record) (map[string][]substrate.Passage, bool, error) {
	plan := parseSearch(q)
	// Keep conjunctions intact. A negative-only alternative would select
	// arbitrary text even in a record with no positive match.
	plan.groups = slices.DeleteFunc(plan.groups, func(group []searchOperand) bool {
		return !slices.ContainsFunc(group, func(op searchOperand) bool { return !op.negated })
	})
	// An edit to a series can change an occurrence's text while its version
	// stays zero. Keep the occurrence in the page but never quote it.
	computed := func(r *substrate.Record) bool { return r.Computed }
	incomplete := slices.ContainsFunc(records, computed)
	if incomplete {
		records = slices.DeleteFunc(slices.Clone(records), computed)
	}
	if plan.empty() || len(records) == 0 {
		return nil, incomplete, nil
	}
	// Split one bounded SQL batch across the page so the first long body
	// cannot starve later records.
	const maxSlices = 2048
	var batch []passageCandidate
	reg := ds.registry()
	for i, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		if i >= maxSlices {
			incomplete = true
			break
		}
		kind, ok := reg.ByIdentity(rec.Kind)
		if !ok {
			continue
		}
		path := vocabulary.RecordPath(rec.Kind, rec.ID)
		available := max(1, maxSlices/len(records))
		for _, name := range append([]string{substrate.PropTitle}, kind.PropOrder...) {
			if name != substrate.PropTitle {
				p := kind.Props[name]
				if !p.FTS || p.Sensitive() {
					continue
				}
			}
			value, _ := rec.Properties[name].(string)
			if value == "" {
				continue
			}
			if available == 0 {
				incomplete = true
				break
			}
			parts, used, cut := passageSlices(value, available)
			available -= used
			incomplete = incomplete || cut
			for _, part := range parts {
				part.Property = name
				part.Version = rec.Version
				batch = append(batch, passageCandidate{path, part})
			}
		}
	}
	if len(batch) == 0 {
		return nil, incomplete, nil
	}
	texts := make([]string, len(batch))
	for i, c := range batch {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		texts[i] = searchText(c.excerpt.Text)
	}
	b := &builder{}
	expr := plan.expr(b, false)
	sql := `SELECT n FROM unnest(` + b.textArray(texts) + `) WITH ORDINALITY AS snippets(body,n)
 WHERE to_tsvector('english',body) @@ ` + expr + ` ORDER BY n`
	rows, err := ds.db.QueryContext(ctx, sql, b.args...)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()
	out := map[string][]substrate.Passage{}
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return out, true, err
		}
		c := batch[n-1]
		// A single match can occur in both overlapping slices. Keep
		// disjoint previews so that it consumes only one result slot.
		if slices.ContainsFunc(out[c.path], func(previous substrate.Passage) bool {
			return previous.Property == c.excerpt.Property && c.excerpt.Offset < previous.Offset+utf8.RuneCountInString(previous.Text)
		}) {
			continue
		}
		if len(out[c.path]) >= 3 {
			incomplete = true
			continue
		}
		out[c.path] = append(out[c.path], c.excerpt)
	}
	return out, incomplete, rows.Err()
}

func passageSlices(value string, available int) (parts []substrate.Passage, used int, cut bool) {
	const width, stride = 192, 128
	// Decode only the prefix we can inspect, plus one character
	// to distinguish the end of the value from a mid-word cut.
	limit := (available-1)*stride + width + 1
	runes := make([]rune, 0, min(len(value), limit))
	for _, r := range value {
		runes = append(runes, r)
		if len(runes) == limit {
			break
		}
	}
	for start := 0; start < len(runes) && used < available; start += stride {
		used++
		lo, hi := start, min(start+width, len(runes))
		// A cut inside a word must not turn part of it into a match.
		for lo > 0 && lo < hi && !unicode.IsSpace(runes[lo-1]) {
			lo++
		}
		for hi < len(runes) && hi > lo && !unicode.IsSpace(runes[hi]) {
			hi--
		}
		if hi > lo {
			parts = append(parts, substrate.Passage{Offset: lo, Text: string(runes[lo:hi])})
		} else {
			cut = true
		}
		if hi == len(runes) {
			return parts, used, cut
		}
	}
	return parts, used, true
}
