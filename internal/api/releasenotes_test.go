package api

import (
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

const releaseFile = `[
  {"version":"0.146.0","date":"2026-12-25","added":[{"scope":"Chat","text":"Future release"}]},
  {"version":"0.145.0","date":"2026-12-24",
   "added":[{"scope":"Console","text":"List changes","sources":["#123@abcd123"]}],
   "fixed":[{"scope":"General","text":"History: Show older changes"}]},
  {"version":"0.144.0","date":"2026-12-23","omitted":["#124@abc1234"]},
  {"version":"0.141.0","date":"2026-12-20","fixed":[{"scope":"Console","text":"Keep the sidebar open"}]},
  {"version":"0.140.1","date":"2026-12-17"}
]`

func TestReleaseNotes(t *testing.T) {
	t.Parallel()
	got := parseReleaseNotes([]byte(releaseFile), "0.145.0")
	want := []substrate.ServerRelease{
		{Version: "0.145.0", Date: "2026-12-24", Added: []substrate.ReleaseChange{{Scope: "Console", Text: "List changes"}}, Fixed: []substrate.ReleaseChange{{Scope: "General", Text: "History: Show older changes"}}},
		{Version: "0.144.0", Date: "2026-12-23"},
		{Version: "0.141.0", Date: "2026-12-20", Fixed: []substrate.ReleaseChange{{Scope: "Console", Text: "Keep the sidebar open"}}},
		{Version: firstSeenRelease, Date: "2026-12-17"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed releases = %+v, want %+v", got, want)
	}
	if got := parseReleaseNotes([]byte(releaseFile), "0.147.0"); got != nil {
		t.Fatalf("notes for an unknown build: %+v", got)
	}
	if got := parseReleaseNotes([]byte("invalid"), firstSeenRelease); got != nil {
		t.Fatal("accepted malformed notes")
	}
	data, err := os.ReadFile("../../release-notes.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := parseReleaseNotes(data, firstSeenRelease); len(got) != 1 {
		t.Fatal("missing baseline in the shipped release notes")
	}
}

func TestReleaseNotesNeedAPersonalToken(t *testing.T) {
	t.Parallel()
	for _, scopes := range [][]string{nil, {"read:" + personKind}} {
		env := newStubEnvOn(t, &stubService{ds: stubDataset{}, info: substrate.TokenInfo{
			ID: "app1", Identity: "ada", ClientID: appClientID, Scopes: scopes,
		}})
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			wantStatus(t, env.do(t, method, "/identity/release-notes", stubToken, nil), http.StatusForbidden)
		}
	}
}
