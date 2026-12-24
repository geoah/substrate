package engine

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// A conversation is told the beginning of a long output and more of its end,
// in whole characters.
func TestWatchOutputKeepsBothEnds(t *testing.T) {
	const limit = watchOutputHead + watchOutputTail
	for _, s := range []string{"", "ok\n", strings.Repeat("a", limit)} {
		if got, cut := watchOutput(s); got != s || cut {
			t.Errorf("%d bytes came out as %d, cut %t", len(s), len(got), cut)
		}
	}
	parts := regexp.MustCompile(`(?s)^(first .*)\n\[the middle of the output is left out here\]\n(.* last)$`)
	for _, char := range []string{"a", "é", "日", "🙂"} {
		s := "first " + strings.Repeat(char, limit) + " last"
		got, cut := watchOutput(s)
		m := parts.FindStringSubmatch(got)
		if !cut || !utf8.ValidString(got) || m == nil {
			t.Fatalf("%s: cut %t, %.40q", char, cut, got)
		}
		if !strings.HasPrefix(s, m[1]) || !strings.HasSuffix(s, m[2]) ||
			len(m[1]) > watchOutputHead || len(m[1]) <= watchOutputHead-utf8.UTFMax || len(m[2]) > watchOutputTail || len(m[2]) <= watchOutputTail-utf8.UTFMax {
			t.Errorf("%s: kept %d and %d bytes", char, len(m[1]), len(m[2]))
		}
	}
}
