package engine

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// A repeated reference of more than a thousand entries is reported once a day
// while it is written, by its kind and property and by no id.
func TestALongRepeatedReferenceIsReportedOnceADay(t *testing.T) {
	t.Parallel()
	var logs lockedBuffer
	ds, target, pointer := refIndexDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	items := make([]any, longRefEntries+2)
	for i := range items {
		items[i] = target + "/" + fid(fmt.Sprintf("item%04d", i))
	}
	write := func(id string, n int) int {
		t.Helper()
		if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
			Kind: pointer, ID: fid(id), Properties: map[string]any{"alsoSeen": items[:n:n]},
		}); err != nil {
			t.Fatal(err)
		}
		return strings.Count(logs.String(), "long repeated reference")
	}
	for i, step := range []struct {
		id   string
		n    int
		want int
	}{
		{"long", longRefEntries, 0},
		{"long", longRefEntries + 1, 1},
		{"long", longRefEntries + 2, 1},
		{"other", longRefEntries + 1, 2},
		{"other", 1, 2},
	} {
		if got := write(step.id, step.n); got != step.want {
			t.Fatalf("write %d, of %d entries to %s: %d reports so far, want %d", i, step.n, step.id, got, step.want)
		}
	}
	for line := range strings.Lines(logs.String()) {
		if !strings.Contains(line, "long repeated reference") {
			continue
		}
		if want := fmt.Sprintf("kind=%s property=alsoSeen entries=%d", pointer, longRefEntries+1); !strings.Contains(line, want) {
			t.Errorf("the report is %s, want %s", line, want)
		}
		if strings.Contains(line, fid("long")) || strings.Contains(line, fid("other")) {
			t.Errorf("the report names a record: %s", line)
		}
	}
	ref, now := eref{pointer, fid("long")}, time.Now()
	if ds.longRefs.due(ref, "alsoSeen", now) || !ds.longRefs.due(ref, "alsoSeen", now.Add(longRefEvery+time.Minute)) {
		t.Error("the list is due again before a day has passed, or not after it")
	}
}

// References inside an object or a list of objects are reported as one at the
// top is, by the dotted path of their property.
func TestALongRepeatedReferenceInsideAnObjectIsReported(t *testing.T) {
	t.Parallel()
	var logs lockedBuffer
	ds := mappedDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	plain, rows := make([]any, longRefEntries+1), make([]any, longRefEntries+1)
	for i := range plain {
		plain[i] = mappedPerson + "/" + fid(fmt.Sprintf("item%04d", i))
		rows[i] = map[string]any{"about": plain[i]}
	}
	put := func(props map[string]any) {
		t.Helper()
		if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{Kind: mappedTeam, ID: fid("team"), Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	put(map[string]any{"deep": map[string]any{"people": plain[1:]}, "rows": rows[1:]})
	if got := logs.String(); strings.Contains(got, "long repeated reference") {
		t.Fatalf("%d entries are reported: %s", longRefEntries, got)
	}
	put(map[string]any{"deep": map[string]any{"people": plain}, "rows": rows})
	for _, property := range []string{"deep.people", "rows.about"} {
		if want := fmt.Sprintf("kind=%s property=%s entries=%d", mappedTeam, property, longRefEntries+1); strings.Count(logs.String(), want) != 1 {
			t.Errorf("%s is not reported once: %s", property, logs.String())
		}
	}
}
