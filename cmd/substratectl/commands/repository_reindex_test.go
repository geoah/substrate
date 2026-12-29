package commands

import (
	"strings"
	"testing"
)

// reindex names the index it re-derives, and refuses without one, or with
// both, before it reads the DSN or opens anything.
func TestRepositoryReindexNamesTheIndex(t *testing.T) {
	h := newHarness(t)
	t.Setenv("SUBSTRATE_DATA_ROOT", t.TempDir())
	for _, c := range []struct {
		flags   []string
		refused bool
	}{{nil, true}, {[]string{"--observed", "--references"}, true}, {[]string{"--observed"}, false}, {[]string{"--references"}, false}} {
		_, _, err := h.run(append([]string{"repository", "reindex", "ada", "--dsn", "postgres://u@127.0.0.1:1/none?sslmode=disable"}, c.flags...)...)
		if err == nil || strings.Contains(err.Error(), "--observed or --references") != c.refused {
			t.Errorf("reindex %v: err = %v, want a refusal that names both flags: %v", c.flags, err, c.refused)
		}
	}
}
