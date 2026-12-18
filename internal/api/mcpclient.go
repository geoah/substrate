package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/substrate"
)

func (h *handler) getMCPPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, substrate.Listed(catalog.MCPPresets()))
}

func (h *handler) postMCPServerRefresh(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "mcp server id is required")
		return
	}
	res, err := ds.RefreshMCPServer(r.Context(), ActorFrom(r.Context()), id)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) postMCPOAuthStart(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "mcp server id is required")
		return
	}
	ctx := oauthStartContext(r)
	out, err := ds.StartMCPOAuth(ctx, ActorFrom(r.Context()), id)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	setOAuthProof(w, r, ctx, out.AuthorizeURL)
	writeJSON(w, http.StatusOK, out)
}
