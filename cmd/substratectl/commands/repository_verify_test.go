package commands

import (
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
)

func TestVerifyFailure(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		report engine.VerifyReport
		want   string
	}{
		"verified":    {engine.VerifyReport{OK: true}, ""},
		"archive off": {engine.VerifyReport{OK: true, Archive: ""}, ""},
		"finding":     {engine.VerifyReport{Findings: []string{"a gap"}}, "does not verify: 1 finding(s)"},
		"unverified archive with no finding": {
			engine.VerifyReport{OK: true, ArchiveUnverified: "a compaction rewrote lines"},
			"the archive is not verified: a compaction rewrote lines",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := verifyFailure(c.report)
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("error %v, want none", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}
