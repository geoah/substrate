package api

import (
	"net/http"
	"time"

	"github.com/geoah/substrate/internal/speech"
	"github.com/geoah/substrate/internal/substrate"
)

// Speech to text the operator pays for (docs/speech.md). The routes sit
// behind requireAuth: the operator's allowance is the owner's to spend, so a
// scoped app token is refused before a handler runs, and a full-access one
// spends it as the owner does.
const (
	speechRoute               = "/speech"
	speechTranscriptionsRoute = "/speech/transcriptions"
	speechSessionsRoute       = "/speech/sessions"
)

// speechAudioBody is one recording sent whole: the vendors' own bound, and
// long enough to send it on a slow uplink.
var speechAudioBody = bodyLimit{bytes: speech.MaxAudioBytes, deadline: 5 * time.Minute}

// getSpeech serves GET /api/v1/speech: the vendors the operator pays for.
func (h *handler) getSpeech(w http.ResponseWriter, r *http.Request) {
	if bad := unsupportedParam(r); bad != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, bad)
		return
	}
	out, err := DatasetFrom(r.Context()).SpeechProviders(r.Context())
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	if out.Providers == nil {
		out.Providers = []substrate.SpeechProvider{}
	}
	writeJSON(w, http.StatusOK, out)
}

// postSpeechTranscription serves POST
// /api/v1/speech/transcriptions?provider=…&language=…: the body is the WAV
// recording itself.
func (h *handler) postSpeechTranscription(w http.ResponseWriter, r *http.Request) {
	if bad := unsupportedParam(r, "provider", "language"); bad != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, bad)
		return
	}
	provider := r.URL.Query().Get("provider")
	if provider == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "provider is required: one of the ids GET /api/v1/speech lists")
		return
	}
	audio, ok := readBody(w, r, speechAudioBody)
	if !ok {
		return
	}
	out, err := DatasetFrom(r.Context()).Transcribe(r.Context(), provider, r.URL.Query().Get("language"), audio)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// postSpeechSession serves POST /api/v1/speech/sessions: a live session the
// client opens with the vendor itself. The answer carries a credential, so
// no copy of it may be stored.
func (h *handler) postSpeechSession(w http.ResponseWriter, r *http.Request) {
	if bad := unsupportedParam(r); bad != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, bad)
		return
	}
	var in substrate.SpeechSessionInput
	if !readJSON(w, r, &in, jsonBody) {
		return
	}
	if in.Provider == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "provider is required: one of the ids GET /api/v1/speech lists")
		return
	}
	out, err := DatasetFrom(r.Context()).OpenSpeechSession(r.Context(), in)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}
