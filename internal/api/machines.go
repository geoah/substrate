package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
)

func (h *handler) postMachineToken(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	// The request's own Host may name another server than the machine reaches.
	if h.publicURL == "" {
		writeSubstrateError(w, r, fmt.Errorf("%w: this server does not know its own address. Set SUBSTRATE_PUBLIC_URL, so that a machine can connect to it", substrate.ErrValidation))
		return
	}
	token, err := DatasetFrom(r.Context()).NewMachineToken(r.Context(), ActorFrom(r.Context()), provider)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, substrate.MachineToken{
		Provider: provider, Token: token,
		Command: "curl -fsSL " + h.publicURL + "/agent/install.sh | sh -s -- --token " + token,
	})
}

func (h *handler) postMachineConnect(w http.ResponseWriter, r *http.Request) {
	out, err := DatasetFrom(r.Context()).ConnectMachine(r.Context(), ActorFrom(r.Context()), chi.URLParam(r, "provider"))
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) postEnvironmentPrepare(w http.ResponseWriter, r *http.Request) {
	out, err := DatasetFrom(r.Context()).PrepareEnvironment(r.Context(), ActorFrom(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// getMachineConnect takes the connection of a machine's agent and holds it for
// as long as it lasts. The token it comes with is a machine's alone: it reads
// and writes nothing, and no other route knows it.
func (h *handler) getMachineConnect(w http.ResponseWriter, r *http.Request) {
	token := bearerSecret(r)
	repository, _, ok := machine.ParseToken(token)
	ds, err := h.machineDataset(r, repository, token, ok)
	switch {
	case errors.Is(err, errLookupPaced):
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(h.bearerRate.interval/bearerPeerBurst)))
		writeError(w, http.StatusTooManyRequests, codeRateLimited, "too many authentication attempts")
		return
	case errors.Is(err, substrate.ErrAuth), errors.Is(err, substrate.ErrNotFound):
		writeError(w, http.StatusUnauthorized, codeAuth, "invalid machine token")
		return
	case err != nil:
		writeSubstrateError(w, r, err)
		return
	case h.acceptMachine == nil:
		writeUnavailable(w, time.Minute, "this server takes no connections from machines")
		return
	}
	link, err := h.acceptMachine(w, r)
	if err != nil {
		return // it has answered
	}
	if err := ds.AcceptMachine(r.Context(), token, link); err != nil {
		return // it has closed the link, and the agent tries again
	}
	select {
	case <-link.Done():
	case <-h.draining:
	}
	_ = link.Close()
}

func (h *handler) machineDataset(r *http.Request, repository, token string, ok bool) (ds substrate.Dataset, err error) {
	if h.authPeerLimits {
		key := bearerPeerKey + peerIP(r)
		if !h.bearerRate.reserve(costRequest, key) {
			return nil, errLookupPaced
		}
		defer func() {
			h.bearerRate.release(costRequest, key, errors.Is(err, substrate.ErrAuth) || errors.Is(err, substrate.ErrNotFound))
		}()
	}
	if !ok {
		return nil, substrate.ErrAuth
	}
	if ds, err = h.svc.Dataset(r.Context(), repository); err != nil {
		return nil, err
	}
	return ds, ds.CheckMachineToken(r.Context(), token)
}
