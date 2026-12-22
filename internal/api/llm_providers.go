package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/geoah/substrate/internal/substrate"
)

func (h *handler) postLLMProviderVerify(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "provider id is required")
		return
	}
	var in substrate.LLMProviderVerifyInput
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, codeBadRequest, "invalid JSON body")
			return
		}
	}
	out, err := ds.VerifyLLMProvider(r.Context(), ActorFrom(r.Context()), id, in)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
