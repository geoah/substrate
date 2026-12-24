package api

import (
	"net/http"

	"github.com/geoah/substrate/internal/substrate"
)

// The owner's secrets (decision 0360). Both routes answer the secret's
// record, whose value no answer carries.

func (h *handler) postSecretMove(w http.ResponseWriter, r *http.Request) {
	var req substrate.SecretMove
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	ctx := r.Context()
	rec, err := DatasetFrom(ctx).MoveSecret(ctx, ActorFrom(ctx), req)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *handler) postSecretSSHKey(w http.ResponseWriter, r *http.Request) {
	var req substrate.SSHKeyCreate
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	ctx := r.Context()
	rec, err := DatasetFrom(ctx).CreateSSHKey(ctx, ActorFrom(ctx), req)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}
