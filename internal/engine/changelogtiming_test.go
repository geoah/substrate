package engine

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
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
		tt.timing.report(slog.New(slog.NewTextHandler(&buf, nil)), "test", nil)
		line := buf.String()
		if tt.want == "" && line != "" || tt.want != "" && (!strings.Contains(line, tt.want) || !strings.Contains(line, "operation=TestChangelogTiming")) {
			t.Errorf("%s: %q", tt.name, line)
		}
	}
}

// The line of a slow write says whose work held the lock and how much of it,
// and no record's id or contents.
func TestASlowWriteSaysWhatItWrote(t *testing.T) {
	t.Parallel()
	now := time.Now()
	timing := changelogTiming{waiting: now, acquired: now, finished: now.Add(2 * time.Second)}
	line := func(tx *txn) string {
		var buf bytes.Buffer
		timing.report(slog.New(slog.NewTextHandler(&buf, nil)), "test", tx)
		return buf.String()
	}
	fn := &vocabulary.Function{Package: "example.com/chat", Name: "sync"}
	called := &vocabulary.Function{Package: "example.com/chat", Name: "stamp"}
	page := []effect{
		{Type: "example.com/chat/user", ID: "secret-user", by: fn},
		{Type: "example.com/chat/message", ID: "secret-message", by: fn, Properties: map[string]any{"text": "secret-text"}},
		// The last effect is one of a function the body called.
		{Type: "example.com/chat/message", ID: "secret-other", by: called},
	}
	got := line(&txn{
		ctx: context.Background(), trigger: pagedKindFire, applied: [][]effect{page},
		pending: []pendingEntry{{Kind: "example.com/chat/message", RecordID: "secret-message", PayloadText: []byte(`{"text":"secret-text"}`)}},
	})
	for _, want := range []string{
		`function="` + fn.Identity() + `, 1 more"`, "trigger=fire", `kinds="example.com/chat/message, example.com/chat/user"`,
		"effects=3 entries=1 bytes=22",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("a function's page logs no %s: %s", want, got)
		}
	}
	if strings.Contains(got, "secret") || strings.Contains(got, "route=") {
		t.Errorf("a function's page logs %s", got)
	}
	got = line(&txn{
		ctx:     substrate.WithRoute(context.Background(), "/api/v1/{a1}/{a2}/{a3}/{a4}"),
		pending: []pendingEntry{{Kind: "a"}, {Kind: "b"}, {Kind: "b"}, {Kind: "c"}, {Kind: "d"}, {Kind: "e"}, {Kind: "f"}, {Kind: "g"}},
	})
	if want := `route=/api/v1/{a1}/{a2}/{a3}/{a4} kinds="b, a, c, d, e, 2 more" effects=0 entries=8 bytes=0`; !strings.Contains(got, want) {
		t.Errorf("a request's write logs %s, want %s", got, want)
	}
}
