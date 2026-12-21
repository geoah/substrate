package engine

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestChangelogTiming(t *testing.T) {
	t.Parallel()
	start := time.Now()
	for _, tt := range []struct {
		name   string
		timing changelogTiming
		want   string
	}{
		{"not locked", changelogTiming{}, ""},
		{"quick", changelogTiming{start, start, start.Add(time.Millisecond)}, ""},
		{"wait", changelogTiming{start, start.Add(time.Second), start.Add(time.Second)}, "lockWait=1s lockHeld=0s acquired=true"},
		{"writer", changelogTiming{start, start, start.Add(2 * time.Second)}, "lockWait=0s lockHeld=2s acquired=true"},
		{"canceled", changelogTiming{waiting: start, finished: start.Add(3 * time.Second)}, "lockWait=3s lockHeld=0s acquired=false"},
	} {
		var buf bytes.Buffer
		tt.timing.report(slog.New(slog.NewTextHandler(&buf, nil)), "test")
		line := buf.String()
		if tt.want == "" && line != "" || tt.want != "" && (!strings.Contains(line, tt.want) || !strings.Contains(line, "operation=TestChangelogTiming")) {
			t.Errorf("%s: %q", tt.name, line)
		}
	}
}
