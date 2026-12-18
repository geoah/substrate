package api

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/build"
	"github.com/geoah/substrate/internal/substrate"
)

// The last release before acknowledgements. A person already on the server
// starts here even if the first upgrade skips several releases.
const firstSeenRelease = "0.140.1"

var (
	// A release tag, or the last tag in the latest image's git describe.
	serverTag      = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)(-[0-9]+-g[0-9a-f]+)?$`)
	releaseHeading = regexp.MustCompile(`^## \[([0-9]+\.[0-9]+\.[0-9]+)\]\([^)]*\) \(([0-9-]+)\)$`)
	changeLinks    = regexp.MustCompile(`( \(\[(#[0-9]+|[a-f0-9]+)\]\(https://github\.com/[^)]+\)\))+$`)
)

// ReadReleaseNotes reads the release-please file shipped with the console
// once at boot. A bundled app gets the server's notes regardless of its own age.
func ReadReleaseNotes(webDir string) []substrate.ServerRelease {
	tag := serverTag.FindStringSubmatch(build.Version())
	if webDir == "" || tag == nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(webDir, "CHANGELOG.md"))
	if err != nil {
		slog.Warn("release notes unavailable", "error", err)
		return nil
	}
	releases := parseReleaseNotes(string(data), tag[1])
	if len(releases) == 0 {
		slog.Warn("release notes do not cover the running server", "version", tag[1])
	}
	return releases
}

// The file is newest first. Keep the headings of releases without user-facing
// changes too: they can be either end of the interval. Never show a release
// ahead of the running server or guess a range if a boundary is missing.
func parseReleaseNotes(data, current string) []substrate.ServerRelease {
	var releases []substrate.ServerRelease
	var entries *[]substrate.ReleaseChange
	for line := range strings.Lines(data) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "## "):
			entries = nil
			m := releaseHeading.FindStringSubmatch(line)
			if m == nil || (len(releases) == 0 && m[1] != current) {
				continue
			}
			releases = append(releases, substrate.ServerRelease{Version: m[1], Date: m[2]})
			if m[1] == firstSeenRelease {
				return releases
			}
		case len(releases) == 0:
			continue
		case strings.HasPrefix(line, "### "):
			entries = nil
			last := &releases[len(releases)-1]
			switch line {
			case "### Added":
				entries = &last.Added
			case "### Fixed":
				entries = &last.Fixed
			}
		case entries != nil && strings.HasPrefix(line, "* "):
			change := changeLinks.ReplaceAllString(line[2:], "")
			// Only release-please's bold prefix denotes a scope. An
			// unscoped subject can itself contain a colon.
			var scope string
			if rest, ok := strings.CutPrefix(change, "**"); ok {
				if name, text, found := strings.Cut(rest, ":** "); found {
					scope, change = name, text
				}
			}
			*entries = append(*entries, substrate.ReleaseChange{Scope: scope, Text: strings.ReplaceAll(change, "**", "")})
		}
	}
	return nil
}

func (h *handler) currentRelease() string {
	if len(h.releases) == 0 {
		return ""
	}
	return h.releases[0].Version
}

// Even a full-access app cannot acknowledge updates for its user.
func releaseNotesIdentity(w http.ResponseWriter, r *http.Request) string {
	tok, _ := tokenFrom(r.Context())
	if tok.ClientID != "" {
		writeError(w, http.StatusForbidden, codeForbidden, "release notes require a personal token")
		return ""
	}
	if tok.Identity == "" {
		writeError(w, http.StatusNotFound, codeNotFound, "this token acts for no person")
	}
	return tok.Identity
}

func (h *handler) getReleaseNotes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := releaseNotesIdentity(w, r)
	if id == "" {
		return
	}
	seen, err := h.svc.SeenRelease(ctx, id)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	if seen == "" {
		seen = firstSeenRelease
	}
	out := substrate.ReleaseNotes{Since: seen, Through: h.currentRelease(), Releases: []substrate.ServerRelease{}}
	end := slices.IndexFunc(h.releases, func(rel substrate.ServerRelease) bool { return rel.Version == seen })
	if end > 0 {
		for _, rel := range h.releases[:end] {
			if len(rel.Added)+len(rel.Fixed) > 0 {
				out.Releases = append(out.Releases, rel)
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) postReleaseNotes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := releaseNotesIdentity(w, r)
	if id == "" {
		return
	}
	var req substrate.ReleaseAcknowledgement
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	if !slices.ContainsFunc(h.releases, func(rel substrate.ServerRelease) bool { return rel.Version == req.Version }) {
		writeError(w, http.StatusBadRequest, codeBadRequest, "expected a version from this server's release notes")
		return
	}
	if err := h.svc.AcknowledgeRelease(ctx, id, req.Version); err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
