package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"

	"github.com/geoah/substrate/internal/bridge"
	"github.com/geoah/substrate/internal/substrate"
)

var bridgeWSUpgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool { return true },
}

func (h *handler) postBridgeToken(w http.ResponseWriter, r *http.Request) {
	bridgeID := chi.URLParam(r, "id")
	token, err := DatasetFrom(r.Context()).NewBridgeToken(r.Context(), ActorFrom(r.Context()), bridgeID)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, substrate.BridgeToken{Bridge: bridgeID, Token: token})
}

func (h *handler) resolveBridgeAuth(w http.ResponseWriter, r *http.Request) (substrate.Dataset, string, string, bool) {
	token := bearerSecret(r)
	repo, _, parsed := bridge.ParseToken(token)
	var err error
	if h.authPeerLimits {
		key := bearerPeerKey + peerIP(r)
		if !h.bearerRate.reserve(costRequest, key) {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(h.bearerRate.interval/bearerPeerBurst)))
			writeError(w, http.StatusTooManyRequests, codeRateLimited, "too many authentication attempts")
			return nil, "", "", false
		}
		defer func() {
			h.bearerRate.release(costRequest, key, errors.Is(err, substrate.ErrAuth) || errors.Is(err, substrate.ErrNotFound))
		}()
	}
	if !parsed {
		err = substrate.ErrAuth
		writeError(w, http.StatusUnauthorized, codeAuth, "invalid bridge token")
		return nil, "", "", false
	}
	ds, err := h.svc.Dataset(r.Context(), repo)
	if err != nil {
		if errors.Is(err, substrate.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, codeAuth, "invalid bridge token")
			return nil, "", "", false
		}
		writeSubstrateError(w, r, err)
		return nil, "", "", false
	}
	bridgeID, err := ds.CheckBridgeToken(r.Context(), token)
	if err != nil {
		if errors.Is(err, substrate.ErrAuth) || errors.Is(err, substrate.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, codeAuth, "invalid bridge token")
			return nil, "", "", false
		}
		writeSubstrateError(w, r, err)
		return nil, "", "", false
	}
	return ds, bridgeID, token, true
}

func (h *handler) getBridgeConnect(w http.ResponseWriter, r *http.Request) {
	ds, _, token, ok := h.resolveBridgeAuth(w, r)
	if !ok {
		return
	}
	ws, err := bridgeWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn := bridge.NewWSConn(ws)
	if err := ds.AcceptBridge(r.Context(), token, conn); err != nil {
		return
	}
	select {
	case <-conn.Done():
	case <-h.draining:
	}
	_ = conn.Close()
}

func (h *handler) postBridgeCatalog(w http.ResponseWriter, r *http.Request) {
	ds, bridgeID, _, ok := h.resolveBridgeAuth(w, r)
	if !ok {
		return
	}
	var payload bridge.CatalogPayload
	if err := decodeBridgeBody(w, r, bridge.MaxSyncBodyBytes, &payload); err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, err.Error())
		return
	}
	if err := ds.SyncBridgeCatalog(r.Context(), bridgeID, payload); err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) postBridgeSync(w http.ResponseWriter, r *http.Request) {
	ds, bridgeID, _, ok := h.resolveBridgeAuth(w, r)
	if !ok {
		return
	}
	var payload bridge.SyncPayload
	if err := decodeBridgeBody(w, r, bridge.MaxSyncBodyBytes, &payload); err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, err.Error())
		return
	}
	res, err := ds.SyncBridgeData(r.Context(), bridgeID, payload)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) postBridgeEvents(w http.ResponseWriter, r *http.Request) {
	ds, bridgeID, _, ok := h.resolveBridgeAuth(w, r)
	if !ok {
		return
	}
	var payload bridge.EventsPayload
	if err := decodeBridgeBody(w, r, bridge.MaxEventsBodyBytes, &payload); err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, err.Error())
		return
	}
	if err := ds.PushBridgeEvents(r.Context(), bridgeID, payload); err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func decodeBridgeBody(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}
