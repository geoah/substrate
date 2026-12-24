package engine

import (
	"reflect"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/vocabulary"
)

func TestTextBlobsReadsBlobAddresses(t *testing.T) {
	t.Parallel()
	a, b := "blob-sha256-"+strings.Repeat("a", 64), "blob-sha256-"+strings.Repeat("b", 64)
	at := "substrate://" + kindBlob + "/"
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"none":            {"plain text", nil},
		"a picture":       {"before\n\n![a cat](" + at + a + ")\n\nafter", []string{a}},
		"a file":          {"see [plan.pdf](" + at + b + ")", []string{b}},
		"twice and two":   {"![](" + at + b + ") ![](" + at + a + ") ![](" + at + b + ")", []string{b, a}},
		"another record":  {"[x](substrate://substrate.reamde.dev/core/contact/" + a + ")", nil},
		"a bare digest":   {a, nil},
		"a short digest":  {"![](" + at + "blob-sha256-abc)", nil},
		"an external url": {"![](https://example.com/" + a + ")", nil},
	} {
		if got := textBlobs(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: textBlobs = %v, want %v", name, got, c.want)
		}
	}
}

func TestDeriveRefsReadsMarkdownText(t *testing.T) {
	t.Parallel()
	a, b := "blob-sha256-"+strings.Repeat("a", 64), "blob-sha256-"+strings.Repeat("b", 64)
	pic := func(d string) string { return "![](substrate://" + kindBlob + "/" + d + ")" }
	md := func() *vocabulary.Property { return &vocabulary.Property{Datatype: vocabulary.DatatypeMarkdown} }
	repeated := md()
	repeated.Repeated = true
	kind := &vocabulary.Kind{PropOrder: []string{"card", "notes", "pages", "plain"}, Props: map[string]*vocabulary.Property{
		"notes": md(),
		"pages": repeated,
		"card":  {Datatype: vocabulary.DatatypeObject, Fields: map[string]*vocabulary.Property{"text": md()}},
		"plain": {Datatype: vocabulary.DatatypeText},
	}}
	rows := deriveRefs(kind, map[string]any{
		"notes": pic(a) + pic(b),
		"pages": []any{"nothing", pic(b)},
		"card":  map[string]any{"text": pic(a)},
		"plain": pic(a),
	})
	got := map[string]string{}
	for _, r := range rows {
		if r.Dst.Kind != kindBlob {
			t.Errorf("a text row points at kind %q", r.Dst.Kind)
		}
		got[strings.Join([]string{r.Property, r.Path, string(rune('0' + r.Ord))}, "|")] = r.Dst.ID
	}
	t.Logf("rows: %v", got)
	if len(got) != 4 || len(rows) != 4 {
		t.Fatalf("deriveRefs = %+v, want four rows at four addresses", rows)
	}
}
