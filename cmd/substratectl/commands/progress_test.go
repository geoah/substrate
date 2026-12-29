package commands

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

func (f *fakeSubstrate) handleVocabularyProgress(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.progress) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "no route", nil)
		return
	}
	now := f.progress[0]
	if len(f.progress) > 1 {
		f.progress = f.progress[1:]
	}
	writeJSON(w, http.StatusOK, now)
}

func (f *fakeSubstrate) say(progress ...substrate.DeclarationProgress) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.progress = progress
}

const personKind = "ada.example.com/people/person"

// building is a build under way that waits for a read of two hours.
func building(number, of int) substrate.DeclarationProgress {
	since := testNow.Add(-2 * time.Hour)
	return substrate.DeclarationProgress{Indexes: &substrate.IndexProgress{
		Pending: of - number + 1, Kinds: []string{personKind},
		Building: &substrate.IndexBuild{
			Kind: personKind, Number: number, Of: of, StartedAt: testNow.Add(-5 * time.Minute),
			WaitingFor: &substrate.SessionWait{Application: "a yearly report", Since: &since},
		},
	}}
}

// An apply that is held says what the server is at and whom it waits for.
func TestAHeldApplySaysWhatTheServerWaitsFor(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	file := writeProgressBatch(t)
	since := testNow.Add(-2 * time.Hour)
	h.fake.say(substrate.DeclarationProgress{Apply: &substrate.ApplyProgress{
		Step: "waiting for the repository's other writes to finish", StartedAt: testNow,
		WaitingFor: &substrate.SessionWait{Application: "an import", Since: &since, Writes: true},
	}})
	h.fake.holdVocabulary(300 * time.Millisecond)
	var errOut lockedBuffer
	if _, err := h.runProgress(10*time.Millisecond, &errOut, "apply", "-f", file); err != nil {
		t.Fatal(err)
	}
	want := " elapsed: waiting for the repository's other writes to finish, waiting for a write that started 2h ago (an import)"
	if !strings.Contains(errOut.String(), want) {
		t.Fatalf("the held apply printed\n%s\nwant a line with %q", errOut.String(), want)
	}
}

// The indexes an apply leaves to the server are told on stderr after it, and
// not at all where there are none.
func TestAnApplySaysWhichIndexesAreLeft(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	file := writeProgressBatch(t)
	h.fake.say(substrate.DeclarationProgress{})
	if _, stderr := h.mustRun("apply", "-f", file); stderr != "" {
		t.Fatalf("an apply that leaves no index printed %q", stderr)
	}
	h.fake.say(building(3, 14))
	_, stderr := h.mustRun("apply", "-f", file)
	if want := "the server builds 12 indexes for " + personKind + " in the background"; !strings.HasPrefix(stderr, want) {
		t.Fatalf("the apply printed %q, want %q", stderr, want)
	}
}

func TestIndexesSaysWhereTheBuildsStand(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	line := "building index 3 of 14 for " + personKind + ", 5m elapsed, waiting for a read that started 2h ago (a yearly report); 12 indexes left to build for " + personKind
	done := "every index this repository's kinds have use for is built"

	h.fake.say(building(3, 14))
	if out, _ := h.mustRun("indexes"); strings.TrimSpace(out) != line {
		t.Fatalf("indexes printed %q, want %q", out, line)
	}
	others := building(3, 14)
	others.Indexes.Pending, others.Indexes.Kinds, others.Indexes.Building.Kind = 0, nil, ""
	h.fake.say(others)
	if out, _ := h.mustRun("indexes"); !strings.HasPrefix(out, "building index 3 of 14, 5m elapsed") {
		t.Fatalf("a build for another repository reads %q", out)
	}
	h.fake.say(building(13, 14), building(14, 14), substrate.DeclarationProgress{})
	out, err := h.runProgress(time.Millisecond, &lockedBuffer{}, "indexes", "--wait")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "building index 14 of 14") || lines[2] != done {
		t.Fatalf("indexes --wait printed %q", lines)
	}
}
