package api

import (
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

const releaseFile = `# Changelog
## [0.146.0](compare) (2026-12-25)
### Added
* Future release
## [0.145.0](compare) (2026-12-24)
### ⚠ BREAKING CHANGES
* Instructions for the operator
### Added
* **console:** List changes ([#123](https://github.com/geoah/substrate/issues/123)) ([abcd123](https://github.com/geoah/substrate/commit/abcd123))
### Fixed
* History: Show older changes
### Documentation
* Another unrelated change
## [0.144.0](compare) (2026-12-23)
### ⚠ BREAKING CHANGES
* Skip this whole release
## [0.141.0](compare) (2026-12-20)
### Fixed
* Keep the sidebar open
## [0.140.1](compare) (2026-12-17)
### Fixed
* Already read
`

func TestReleaseNotes(t *testing.T) {
	t.Parallel()
	got := parseReleaseNotes(releaseFile, "0.145.0")
	want := []substrate.ServerRelease{
		{Version: "0.145.0", Date: "2026-12-24", Added: []substrate.ReleaseChange{{Scope: "console", Text: "List changes"}}, Fixed: []substrate.ReleaseChange{{Text: "History: Show older changes"}}},
		{Version: "0.144.0", Date: "2026-12-23"},
		{Version: "0.141.0", Date: "2026-12-20", Fixed: []substrate.ReleaseChange{{Text: "Keep the sidebar open"}}},
		{Version: firstSeenRelease, Date: "2026-12-17"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed releases = %+v, want %+v", got, want)
	}
	if got := parseReleaseNotes(releaseFile, "0.147.0"); got != nil {
		t.Fatalf("notes for an unknown build: %+v", got)
	}
	// Hold the parser to release-please's actual format, including the
	// baseline every later range needs.
	data, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := parseReleaseNotes(string(data), firstSeenRelease); len(got) != 1 {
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
