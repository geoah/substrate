package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func TestWindowPassagesSkipComputedOccurrences(t *testing.T) {
	t.Parallel()
	env, dose, _ := windowEnv(t)
	filter := substrate.Filter{
		Kinds:  []string{dose},
		Search: "Levothyroxine",
		Properties: map[string]substrate.Cond{
			"at": {Gte: "2026-07-04T00:00:00Z", Lt: "2026-07-06T00:00:00Z"},
		},
	}
	// Editing the series changes the computed text at the same id and version.
	for _, name := range []string{"Levothyroxine morning", "Levothyroxine evening"} {
		env.put(t, dose, "levo", map[string]any{"name": name})
		for _, mode := range []string{"passages=1", "passages=all"} {
			rec := env.do(t, http.MethodGet, filterPath(t, filter, "select=name", mode), env.token, nil)
			wantStatus(t, rec, http.StatusOK)
			page := decodeJSON[substrate.Page](t, rec)
			if len(page.Records) != 2 {
				t.Fatalf("want a stored override and a computed occurrence, got %s", rec.Body)
			}
			stored, computed := page.Records[0], page.Records[1]
			if !computed.Computed || computed.Version != 0 || computed.ID != "levo_20260705T060000Z" || computed.Properties["name"] != name {
				t.Fatalf("computed occurrence after series edit: %+v", computed)
			}
			if !page.PassagesIncomplete || len(page.Passages[dose+"/"+computed.ID]) != 0 {
				t.Fatalf("%s must skip the computed occurrence and mark the page incomplete: %s", mode, rec.Body)
			}
			hits := page.Passages[dose+"/"+stored.ID]
			if stored.Computed || stored.Version == 0 || len(hits) == 0 || hits[0].Version != stored.Version {
				t.Fatalf("%s lost the stored override's versioned preview: %s", mode, rec.Body)
			}
		}
	}

	// With no stored rows to preview, the page still explains the omission.
	filter.Properties["at"] = substrate.Cond{Gte: "2026-07-05T00:00:00Z", Lt: "2026-07-06T00:00:00Z"}
	rec := env.do(t, http.MethodGet, filterPath(t, filter, "passages=1"), env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.Page](t, rec)
	if len(page.Records) != 1 || !page.Records[0].Computed || !page.PassagesIncomplete || len(page.Passages) != 0 {
		t.Fatalf("computed-only window: %s", rec.Body)
	}
}

func TestSearchPassagesRespectSelection(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	env.declare(t, `
kind: substrate.reamde.dev/core/package
metadata:
  id: ~/notes
data:
  authority: "~"
  package: notes
  version: 1
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: ~/notes/note
data:
  authority: "~"
  package: notes
  names:
    singular: note
  displayTemplate: "{name}"
  properties:
    name:
      type: string
    body:
      type: text
      fts: true
    other:
      type: string
      fts: false
`)
	const kind = "~/notes/note"
	body := strings.Repeat("猫 🌱 ", 3000) + "José designed buildings"
	env.put(t, kind, "abc", map[string]any{"name": "Plans", "body": body, "other": "José"})
	for _, q := range []string{"jose", "buil*", "design"} {
		for _, ranked := range []bool{true, false} {
			f := substrate.Filter{Kinds: []string{kind}}
			mode := "select=name"
			if ranked {
				mode += "&q=" + q + "&mode=lexical"
			} else {
				f.Search = q
			}
			rec := env.do(t, http.MethodGet, filterPath(t, f, mode, "passages=all"), env.token, nil)
			wantStatus(t, rec, http.StatusOK)
			page := decodeJSON[substrate.Page](t, rec)
			p := page.Passages[kind+"/abc"]
			if len(p) != 1 || p[0].Version != page.Records[0].Version || p[0].Property != "body" || p[0].Offset < 10000 || !strings.HasPrefix(string([]rune(body)[p[0].Offset:]), p[0].Text) || !strings.Contains(p[0].Text, "José designed") || page.Records[0].Properties["body"] != nil {
				t.Fatalf("%s ranked %t: %.600s", q, ranked, rec.Body.String())
			}
		}
	}
	rec := env.do(t, http.MethodGet, recordsOf(t, kind, "q=design", "select=name", "passages=1"), env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	if page := decodeJSON[substrate.RankedPage](t, rec); len(page.Passages) != 0 || len(page.Records) != 1 {
		t.Fatal("excerpt from an omitted property")
	}
	for _, bad := range []string{"passages=all", "q=design&passages=true", "q=design&mode=semantic&passages=1"} {
		rec := env.do(t, http.MethodGet, recordsOf(t, kind, bad), env.token, nil)
		wantStatus(t, rec, http.StatusBadRequest)
	}
}

func TestScopedSearchReturnsAtMostThreePassages(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withSamples("people"))
	env.put(t, personKind, "ada", map[string]any{"name": "Ada Lovelace", "details": strings.Repeat("needle in a haystack ", 80)})
	tok := appScopedToken(t, env, "read:"+personKind)
	path := recordsOf(t, personKind, "q=needle", "mode=lexical", "passages=all", "select=name")
	rec := appScopedDo(t, env, http.MethodGet, path, tok, nil, "")
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.RankedPage](t, rec)
	hits := page.Passages[personKind+"/ada"]
	if !page.PassagesIncomplete || len(hits) != 3 || len(page.Records) != 1 || page.Records[0].Properties["details"] != nil {
		t.Fatalf("scoped page: %.500s", rec.Body.String())
	}
	for _, p := range hits {
		if p.Property != "details" || !strings.Contains(p.Text, "needle") || len([]rune(p.Text)) > 192 {
			t.Fatalf("passage: %+v", p)
		}
	}
}

func TestPassageNeedsTheWholeConjunction(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withSamples("people"))
	env.put(t, personKind, "ada", map[string]any{"name": "Rack", "details": "Layout"})
	f := substrate.Filter{Kinds: []string{personKind}, Search: "rack layout"}
	rec := env.do(t, http.MethodGet, filterPath(t, f, "passages=1"), env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.Page](t, rec)
	if len(page.Records) != 1 || len(page.Passages) != 0 {
		t.Fatalf("split query: %.600s", rec.Body.String())
	}
}

func TestPassageDoesNotRepeatOneHitInOverlappingSlices(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withSamples("people"))
	body := strings.Repeat("🌱 ", 75) + "needle " + strings.Repeat("🌱 ", 100)
	env.put(t, personKind, "ada", map[string]any{"name": "Ada", "details": body})
	path := recordsOf(t, personKind, "q=needle", "mode=lexical", "passages=1")
	rec := env.do(t, http.MethodGet, path, env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.RankedPage](t, rec)
	if len(page.Passages[personKind+"/ada"]) != 1 || page.PassagesIncomplete {
		t.Fatalf("overlap: %.600s", rec.Body)
	}
}
