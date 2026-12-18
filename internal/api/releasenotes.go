package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/geoah/substrate/internal/build"
	"github.com/geoah/substrate/internal/substrate"
)

// The last release before acknowledgements. A person already on the server
// starts here even if the first upgrade skips several releases.
const firstSeenRelease = "0.140.1"

// A release tag, or the last tag in the latest image's git describe.
var serverTag = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)(-[0-9]+-g[0-9a-f]+)?$`)

// ReadReleaseNotes reads the reviewed user notes shipped with the console
// once at boot. A bundled app gets the server's notes regardless of its own age.
func ReadReleaseNotes(webDir string) []substrate.ServerRelease {
	tag := serverTag.FindStringSubmatch(build.Version())
	if webDir == "" || tag == nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(webDir, "release-notes.json"))
	if err != nil {
		slog.Warn("release notes unavailable", "error", err)
		return nil
	}
	releases := parseReleaseNotes(data, tag[1])
	if len(releases) == 0 {
		slog.Warn("release notes do not cover the running server", "version", tag[1])
	}
	return releases
}

// Empty releases still mark range boundaries. Source references and omitted
// changes stay in the reviewed file and never enter the identity response.
func parseReleaseNotes(data []byte, current string) []substrate.ServerRelease {
	var releases []substrate.ServerRelease
	if err := json.Unmarshal(data, &releases); err != nil {
		return nil
	}
	start := slices.IndexFunc(releases, func(rel substrate.ServerRelease) bool { return rel.Version == current })
	if start < 0 {
		return nil
	}
	return releases[start:]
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
