package api

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
)

// speechWAV is a RIFF/WAVE file of 16-bit mono PCM silence, seconds long at
// 16 kHz.
func speechWAV(seconds int) []byte {
	data := 16000 * 2 * seconds
	b := make([]byte, 44+data)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], uint32(36+data))
	copy(b[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:20], 16)
	binary.LittleEndian.PutUint16(b[20:22], 1)
	binary.LittleEndian.PutUint16(b[22:24], 1)
	binary.LittleEndian.PutUint32(b[24:28], 16000)
	binary.LittleEndian.PutUint32(b[28:32], 32000)
	binary.LittleEndian.PutUint16(b[32:34], 2)
	binary.LittleEndian.PutUint16(b[34:36], 16)
	copy(b[36:40], "data")
	binary.LittleEndian.PutUint32(b[40:44], uint32(data))
	return b
}

// speechVendor stands in for OpenAI's transcription and Soniox's temporary
// key: a transcription answers "hello" unless refuse is set, when it answers
// a 400, and a temporary key asked with a 30-second session limit answers a
// fixed one.
func speechVendor(t *testing.T, refuse *atomic.Bool, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer operator-speech-fixture" {
			http.Error(w, `{"error":{"message":"no key"}}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			if refuse.Load() {
				http.Error(w, `{"error":{"message":"audio too short"}}`, http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"text":"hello"}`)
		case "/v1/auth/temporary-api-key":
			var body struct {
				MaxSessionDurationSeconds int `json:"max_session_duration_seconds"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.MaxSessionDurationSeconds != 30 {
				http.Error(w, `{"message":"want a 30-second session limit"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"api_key":"temp:fixture","expires_at":"2026-11-30T10:01:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// transcribe posts a recording as the body.
func (e *dbEnv) transcribe(t *testing.T, token, query string, wav []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/speech/transcriptions"+query, bytes.NewReader(wav))
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "audio/wav")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// speechSpend is the day's allowance spend under the speech slot.
func (e *dbEnv) speechSpend(t *testing.T) int64 {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/operator/defaults", e.token, nil)
	wantStatus(t, rec, http.StatusOK)
	got := decodeJSON[substrate.OperatorDefaults](t, rec)
	if got.Operator == nil || got.Operator.Allowance == nil {
		t.Fatalf("operator = %+v", got.Operator)
	}
	for _, s := range got.Operator.Allowance.BySlot {
		if s.Slot == substrate.SlotSpeech {
			return s.Cents
		}
	}
	return 0
}

// A recording is transcribed on the operator's key and charged at its length;
// a live session is charged at its longest, which the vendor is asked to
// close it at; a recording the vendor refused costs nothing; a session on a
// vendor that cannot be told to end one is never minted; and a call past the
// allowance is refused with `quota` before the vendor sees it.
//
// Serial: the fake vendor is on loopback, which the server's dial gate
// refuses unless the process environment allows it, and t.Setenv is
// process-wide.
func TestSpeechChargesTheOperatorsAllowance(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.0/8,::1/128")
	var refuse atomic.Bool
	var calls atomic.Int32
	srv := speechVendor(t, &refuse, &calls)
	cfg := &operatordefaults.Config{
		Speech: map[string]*operatordefaults.Speech{
			// A live model the file would refuse on this vendor, which a
			// hand-built Config may still name.
			"openai": {
				ID: "openai", APIKey: operatordefaults.NewSecret("operator-speech-fixture"),
				BatchModel: "gpt-4o-mini-transcribe", LiveModel: "gpt-4o-transcribe",
				// A cent a second, so the charges read as seconds.
				CentsPerMinute: "60", MaxLiveSeconds: 30, BaseURL: srv.URL,
			},
			"soniox": {
				ID: "soniox", APIKey: operatordefaults.NewSecret("operator-speech-fixture"),
				BatchModel: "stt-async-v5", LiveModel: "stt-rt-v5",
				CentsPerMinute: "60", MaxLiveSeconds: 30, BaseURL: srv.URL,
			},
			"elevenlabs": {
				ID: "elevenlabs", APIKey: operatordefaults.NewSecret("operator-speech-fixture"),
				BatchModel: "scribe_v2", CentsPerMinute: "0.67", MaxLiveSeconds: 600, BaseURL: srv.URL,
			},
		},
		Budget: operatordefaults.Budget{CentsPerDay: 40},
	}
	env := newDBEnv(t,
		withEngine(engine.WithOperatorDefaults(cfg, "Example")),
		withConfig(func(c *Config) { c.OperatorDefaults = true }))

	rec := env.do(t, http.MethodGet, "/api/v1/speech", env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	list := decodeJSON[substrate.SpeechProviders](t, rec)
	if len(list.Providers) != 3 ||
		list.Providers[0] != (substrate.SpeechProvider{ID: "elevenlabs", BatchModel: "scribe_v2"}) ||
		list.Providers[1] != (substrate.SpeechProvider{ID: "openai", BatchModel: "gpt-4o-mini-transcribe"}) ||
		list.Providers[2] != (substrate.SpeechProvider{ID: "soniox", BatchModel: "stt-async-v5", LiveModel: "stt-rt-v5", MaxLiveSeconds: 30}) {
		t.Fatalf("providers = %+v", list.Providers)
	}

	rec = env.transcribe(t, env.token, "?provider=openai&language=en-GB", speechWAV(3))
	wantStatus(t, rec, http.StatusOK)
	if got := decodeJSON[substrate.Transcription](t, rec); got != (substrate.Transcription{
		Text: "hello", Provider: "openai", Model: "gpt-4o-mini-transcribe", Seconds: 3,
	}) {
		t.Fatalf("transcription = %+v", got)
	}
	if spent := env.speechSpend(t); spent != 3 {
		t.Fatalf("spent %d cents, want the recording's 3 seconds", spent)
	}

	// A refusal before the vendor accepted the work costs nothing.
	refuse.Store(true)
	rec = env.transcribe(t, env.token, "?provider=openai", speechWAV(5))
	wantErrorCode(t, rec, http.StatusUnprocessableEntity, codeValidation)
	if spent := env.speechSpend(t); spent != 3 {
		t.Fatalf("spent %d cents after a refused recording, want 3", spent)
	}
	refuse.Store(false)

	// OpenAI's session runs on past any length the server charged, so none
	// is minted on it, and the refusal says why.
	before := calls.Load()
	rec = env.do(t, http.MethodPost, "/api/v1/speech/sessions", env.token, map[string]any{"provider": "openai", "language": "en"})
	wantErrorCode(t, rec, http.StatusUnprocessableEntity, codeValidation)
	if msg := decodeJSON[substrate.ErrorEnvelope](t, rec).Error.Message; !strings.Contains(msg, "cannot be told to end a session") {
		t.Fatalf("refusal = %q, want the reason", msg)
	}
	if calls.Load() != before {
		t.Fatal("the vendor was called for a session it cannot bound")
	}
	if spent := env.speechSpend(t); spent != 3 {
		t.Fatalf("spent %d cents after a refused session, want 3", spent)
	}

	rec = env.do(t, http.MethodPost, "/api/v1/speech/sessions", env.token, map[string]any{"provider": "soniox", "language": "en"})
	wantStatus(t, rec, http.StatusCreated)
	session := decodeJSON[substrate.SpeechSession](t, rec)
	if session.Token != "temp:fixture" || session.URL != "wss://stt-rt.soniox.com/transcribe-websocket" ||
		session.MaxSeconds != 30 || session.SampleRate != 16000 || session.Model != "stt-rt-v5" || session.ExpiresAt.IsZero() {
		t.Fatalf("session = %+v", session)
	}
	if cc := rec.Header().Get("Cache-Control"); cc == "" {
		t.Fatal("a session's credential was answered storable")
	}
	if spent := env.speechSpend(t); spent != 33 {
		t.Fatalf("spent %d cents, want 3 plus the session's 30", spent)
	}

	// 33 of 40: the next session's 30 does not fit, and the vendor is not
	// asked.
	before = calls.Load()
	rec = env.do(t, http.MethodPost, "/api/v1/speech/sessions", env.token, map[string]any{"provider": "soniox"})
	wantStatus(t, rec, http.StatusForbidden)
	if p := decodeJSON[substrate.ErrorEnvelope](t, rec).Error; p.Code != codeGuard || p.Reason != substrate.ReasonQuota ||
		p.LimitKind != substrate.LimitRepositorySpend || !strings.HasSuffix(p.RetryAt, "T00:00:00Z") {
		t.Fatalf("refusal = %+v, want guard with quota", p)
	}
	if calls.Load() != before {
		t.Fatal("the vendor was called past the allowance")
	}

	rec = env.do(t, http.MethodPost, "/api/v1/speech/sessions", env.token, map[string]any{"provider": "elevenlabs"})
	wantErrorCode(t, rec, http.StatusUnprocessableEntity, codeValidation)
	rec = env.do(t, http.MethodPost, "/api/v1/speech/sessions", env.token, map[string]any{"provider": "deepgram"})
	wantErrorCode(t, rec, http.StatusNotFound, codeNotFound)
	rec = env.transcribe(t, env.token, "?provider=openai", []byte("ID3 not a wav file"))
	wantErrorCode(t, rec, http.StatusUnprocessableEntity, codeValidation)
}

// A scoped app token is refused at every speech route, and a full-access one
// reads the list as the owner does: empty, on a deployment with no defaults
// file.
func TestSpeechRefusesAScopedAppToken(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	const client = "https://notes.example.org/client.json"
	scoped := env.mint(t, substrate.MintTokenInput{
		Label: "notes", ClientID: client, ClientName: "Notes",
		Scopes: []string{"read:" + env.repository + "/notes/note"},
	})
	wantErrorCode(t, env.do(t, http.MethodGet, "/api/v1/speech", scoped, nil), http.StatusForbidden, codeForbidden)
	wantErrorCode(t, env.transcribe(t, scoped, "?provider=openai", speechWAV(1)), http.StatusForbidden, codeForbidden)
	wantErrorCode(t, env.do(t, http.MethodPost, "/api/v1/speech/sessions", scoped, map[string]any{"provider": "openai"}),
		http.StatusForbidden, codeForbidden)

	full := env.mint(t, substrate.MintTokenInput{Label: "notes", ClientID: client, ClientName: "Notes"})
	rec := env.do(t, http.MethodGet, "/api/v1/speech", full, nil)
	wantStatus(t, rec, http.StatusOK)
	if got := decodeJSON[substrate.SpeechProviders](t, rec); got.Providers == nil || len(got.Providers) != 0 {
		t.Fatalf("a deployment with no defaults file answered %+v", got)
	}
	wantErrorCode(t, env.transcribe(t, full, "?provider=openai", speechWAV(1)), http.StatusNotFound, codeNotFound)
}

func TestSpeechGlobalRequestLimitIncludesFreeCalls(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.0/8,::1/128")
	var calls atomic.Int32
	srv := speechVendor(t, &atomic.Bool{}, &calls)
	cfg := &operatordefaults.Config{
		Speech: map[string]*operatordefaults.Speech{
			"openai": {
				ID: "openai", APIKey: operatordefaults.NewSecret("operator-speech-fixture"),
				BatchModel: "gpt-4o-mini-transcribe", CentsPerMinute: "0", BaseURL: srv.URL,
			},
		},
		Budget: operatordefaults.Budget{CentsPerDay: 40, Global: &operatordefaults.GlobalBudget{
			CentsPerDay: 98765, RequestsPerDay: 1, TokensPerDay: 0, MaxConcurrent: 1,
		}},
	}
	env := newDBEnv(t, withEngine(engine.WithOperatorDefaults(cfg, "Example")),
		withConfig(func(c *Config) { c.OperatorDefaults = true }))
	wav := speechWAV(1)
	wantStatus(t, env.transcribe(t, env.token, "?provider=openai", wav), http.StatusOK)
	rec := env.transcribe(t, env.token, "?provider=openai", wav)
	wantStatus(t, rec, http.StatusForbidden)
	if p := decodeJSON[substrate.ErrorEnvelope](t, rec).Error; p.Code != codeGuard || p.Reason != substrate.ReasonQuota ||
		p.LimitKind != substrate.LimitSharedRequests || !strings.HasSuffix(p.RetryAt, "T00:00:00Z") || strings.Contains(p.Message, "98765") {
		t.Fatalf("global refusal = %+v, want quota without shared amounts", p)
	}
	if calls.Load() != 1 || env.speechSpend(t) != 0 {
		t.Fatal("the refused transcription reached the vendor or cost the repository money")
	}
}
