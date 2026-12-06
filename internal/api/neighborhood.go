package api

import (
	"net/http"

	"github.com/geoah/substrate/internal/substrate"
)

const neighborhoodRoute = "/neighborhood"

// postNeighborhood returns the 1- or 2-hop temporally filtered subgraph around
// explicit seed records or a bounded search query.
func (h *handler) postNeighborhood(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ds := DatasetFrom(ctx)
	raw, ok := readBody(w, r, jsonBody)
	if !ok {
		return
	}
	var in substrate.NeighborhoodInput
	if err := decodeStrictBytes(raw, &in, false); err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	if len(in.Kinds) > 0 {
		kinds, ok := h.resolveKinds(w, r, ds, in.Kinds)
		if !ok {
			return
		}
		in.Kinds = kinds
	}
	res, err := ds.Neighborhood(ctx, in)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
