package speech

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
)

// testKey is a fixture, never a real key.
const testKey = "sk-speech-fixture-key"

// wavFile is a RIFF/WAVE file of 16-bit PCM holding seconds of silence.
func wavFile(rate, channels int, seconds float64) []byte {
	data := int(float64(rate*channels*2) * seconds)
	b := make([]byte, 44+data)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], uint32(36+data))
	copy(b[8:12], "WAVE")
	copy(b[12:16], "fmt ")
	binary.LittleEndian.PutUint32(b[16:20], 16)
	binary.LittleEndian.PutUint16(b[20:22], 1)
	binary.LittleEndian.PutUint16(b[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(b[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:32], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(b[32:34], uint16(channels*2))
	binary.LittleEndian.PutUint16(b[34:36], 16)
	copy(b[36:40], "data")
	binary.LittleEndian.PutUint32(b[40:44], uint32(data))
	return b
}

func client(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{HTTP: egress.CredentialClient(http.DefaultTransport, 0), Base: srv.URL, Poll: time.Millisecond}
}

func TestParseWAVReadsTheLength(t *testing.T) {
	for _, tc := range []struct {
		rate, channels int
		seconds        float64
	}{{16000, 1, 2.5}, {44100, 2, 1}, {24000, 1, 0.5}} {
		a, err := ParseWAV(wavFile(tc.rate, tc.channels, tc.seconds))
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		if a.SampleRate != tc.rate || a.Channels != tc.channels || math.Abs(a.Seconds-tc.seconds) > 1e-9 {
			t.Fatalf("%+v: read %+v", tc, a)
		}
	}
	// A streaming writer's placeholder size reads the bytes present.
	b := wavFile(16000, 1, 1)
	binary.LittleEndian.PutUint32(b[40:44], 0xFFFFFFFF)
	if a, err := ParseWAV(b); err != nil || a.Seconds != 1 {
		t.Fatalf("placeholder size: %+v %v", a, err)
	}
}

func TestParseWAVRefuses(t *testing.T) {
	float := wavFile(16000, 1, 1)
	binary.LittleEndian.PutUint16(float[20:22], 3)
	eight := wavFile(16000, 1, 1)
	binary.LittleEndian.PutUint16(eight[34:36], 8)
	six := wavFile(16000, 1, 1)
	binary.LittleEndian.PutUint16(six[22:24], 6)
	for name, tc := range map[string]struct {
		b    []byte
		want string
	}{
		"not RIFF":     {[]byte("ID3\x03 an mp3 file, say"), "is not a RIFF/WAVE file"},
		"float":        {float, "is not PCM (format tag 3)"},
		"8-bit":        {eight, "has 8-bit samples"},
		"six channels": {six, "has 6 channels"},
		"no samples":   {wavFile(16000, 1, 0), "holds no samples"},
		"no data":      {wavFile(16000, 1, 1)[:36], "has no data chunk"},
		"too large":    {make([]byte, MaxAudioBytes+1), "past the limit"},
	} {
		_, err := ParseWAV(tc.b)
		var in *InputError
		if !errors.As(err, &in) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an InputError saying %q", name, err, tc.want)
		}
	}
}

// readForm reads a multipart request's fields and the file's length.
func readForm(t *testing.T, r *http.Request) (map[string]string, int) {
	t.Helper()
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		t.Errorf("multipart: %v", err)
		return nil, 0
	}
	fields := map[string]string{}
	for k, v := range r.MultipartForm.Value {
		fields[k] = v[0]
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		t.Errorf("file: %v", err)
		return fields, 0
	}
	raw, _ := io.ReadAll(f)
	return fields, len(raw)
}

func TestOpenAITranscribes(t *testing.T) {
	wav := wavFile(16000, 1, 3)
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("%s %s auth %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		fields, n := readForm(t, r)
		if fields["model"] != "gpt-4o-mini-transcribe" || fields["language"] != "en" || fields["response_format"] != "json" || n != len(wav) {
			t.Errorf("fields %v, file %d bytes", fields, n)
		}
		_, _ = io.WriteString(w, `{"text":" Buy milk. "}`)
	}))
	res, err := c.Transcribe(t.Context(), OpenAI, testKey, "gpt-4o-mini-transcribe", wav, "en-GB")
	if err != nil || res.Text != "Buy milk." || res.Seconds != 3 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestElevenLabsTranscribes(t *testing.T) {
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/speech-to-text" || r.Header.Get("xi-api-key") != testKey {
			t.Errorf("%s key %q", r.URL.Path, r.Header.Get("xi-api-key"))
		}
		fields, _ := readForm(t, r)
		if fields["model_id"] != "scribe_v2" || fields["language_code"] != "" {
			t.Errorf("fields %v", fields)
		}
		_, _ = io.WriteString(w, `{"text":"hello","language_code":"en"}`)
	}))
	res, err := c.Transcribe(t.Context(), ElevenLabs, testKey, "scribe_v2", wavFile(16000, 1, 1), "")
	if err != nil || res.Text != "hello" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSonioxTranscribesAndCleansUp(t *testing.T) {
	var polls, deletedFile, deletedTranscription atomic.Int32
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("%s %s without the key", r.Method, r.URL.Path)
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/files":
			if _, n := readForm(t, r); n == 0 {
				t.Error("an empty upload")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"f1"}`)
		case "POST /v1/transcriptions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] != "stt-async-v5" || body["file_id"] != "f1" || len(body["language_hints"].([]any)) != 1 {
				t.Errorf("create %v", body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"t1","status":"queued"}`)
		case "GET /v1/transcriptions/t1":
			status := "processing"
			if polls.Add(1) > 1 {
				status = "completed"
			}
			_, _ = io.WriteString(w, `{"id":"t1","status":"`+status+`"}`)
		case "GET /v1/transcriptions/t1/transcript":
			_, _ = io.WriteString(w, `{"id":"t1","text":"hola","tokens":[]}`)
		case "DELETE /v1/files/f1":
			deletedFile.Add(1)
		case "DELETE /v1/transcriptions/t1":
			deletedTranscription.Add(1)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	res, err := c.Transcribe(t.Context(), Soniox, testKey, "stt-async-v5", wavFile(16000, 1, 1), "es")
	if err != nil || res.Text != "hola" {
		t.Fatalf("%+v %v", res, err)
	}
	if polls.Load() != 2 || deletedFile.Load() != 1 || deletedTranscription.Load() != 1 {
		t.Fatalf("polls %d, file deletes %d, transcription deletes %d", polls.Load(), deletedFile.Load(), deletedTranscription.Load())
	}
}

// A Soniox transcription that fails after the vendor accepted it may have
// been billed; one refused at its creation cannot have been.
func TestSonioxMarksOnlyTheUnbilledFailures(t *testing.T) {
	var refuseCreate atomic.Bool
	refuseCreate.Store(true)
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/files":
			_, _ = io.WriteString(w, `{"id":"f1"}`)
		case "POST /v1/transcriptions":
			if refuseCreate.Load() {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error_message":"unknown model"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"t1","status":"error","error_message":"audio is silent"}`)
		}
	}))
	_, err := c.Transcribe(t.Context(), Soniox, testKey, "nope", wavFile(16000, 1, 1), "")
	var ve *VendorError
	if !errors.Is(err, egress.ErrUnprocessed) || !errors.As(err, &ve) || !ve.InputRefused() || !strings.Contains(err.Error(), "unknown model") {
		t.Fatalf("a refused creation: %v", err)
	}
	refuseCreate.Store(false)
	_, err = c.Transcribe(t.Context(), Soniox, testKey, "stt-async-v5", wavFile(16000, 1, 1), "")
	if err == nil || errors.Is(err, egress.ErrUnprocessed) || !strings.Contains(err.Error(), "audio is silent") {
		t.Fatalf("a failed transcription: %v", err)
	}
}

func TestVendorRefusalsAreOneLineWithoutTheKey(t *testing.T) {
	for _, tc := range []struct {
		status      int
		body        string
		want        string
		unprocessed bool
	}{
		{http.StatusUnauthorized, `{"error":{"message":"Incorrect API key provided: ` + testKey + `"}}`, "refused the operator's key (401)", true},
		{http.StatusPaymentRequired, `{"detail":{"message":"quota exceeded"}}`, "out of credit (402): quota exceeded", true},
		{http.StatusTooManyRequests, `{}`, "rate limiting", true},
		{http.StatusBadRequest, `{"error":{"message":"bad audio near ` + testKey + `"}}`, "bad audio near [key]", true},
		{http.StatusBadGateway, `upstream`, "is failing (Bad Gateway)", false},
		{http.StatusFound, ``, "follows no redirect", true},
	} {
		c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.status == http.StatusFound {
				w.Header().Set("Location", "https://elsewhere.example.com/")
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		_, err := c.Transcribe(t.Context(), OpenAI, testKey, "m", wavFile(8000, 1, 1), "")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%d: %v, want one line with %q and no key", tc.status, err, tc.want)
		}
		if errors.Is(err, egress.ErrUnprocessed) != tc.unprocessed {
			t.Errorf("%d: unprocessed = %v, want %v", tc.status, !tc.unprocessed, tc.unprocessed)
		}
	}
}

func TestTranscribeRefusesBeforeTheVendor(t *testing.T) {
	var calls atomic.Int32
	c := client(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	for _, tc := range []struct {
		wav  []byte
		lang string
	}{{[]byte("not audio"), ""}, {wavFile(16000, 1, 1), "english please"}} {
		_, err := c.Transcribe(t.Context(), OpenAI, testKey, "m", tc.wav, tc.lang)
		var in *InputError
		if !errors.As(err, &in) || !errors.Is(err, egress.ErrUnprocessed) {
			t.Errorf("%q: %v", tc.lang, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("the vendor was called %d times", calls.Load())
	}
}

func TestOpenAIMintsAClientSecret(t *testing.T) {
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/realtime/client_secrets" || r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("%s", r.URL.Path)
		}
		var body struct {
			ExpiresAfter struct {
				Anchor  string `json:"anchor"`
				Seconds int    `json:"seconds"`
			} `json:"expires_after"`
			Session struct {
				Type  string `json:"type"`
				Audio struct {
					Input struct {
						Format struct {
							Type string `json:"type"`
							Rate int    `json:"rate"`
						} `json:"format"`
						Transcription struct {
							Model    string `json:"model"`
							Language string `json:"language"`
						} `json:"transcription"`
						TurnDetection *struct {
							Type string `json:"type"`
						} `json:"turn_detection"`
					} `json:"input"`
				} `json:"audio"`
			} `json:"session"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		in := body.Session.Audio.Input
		if body.ExpiresAfter.Anchor != "created_at" || body.ExpiresAfter.Seconds != 60 || body.Session.Type != "transcription" ||
			in.Format.Type != "audio/pcm" || in.Format.Rate != 24000 || in.Transcription.Model != "gpt-4o-transcribe" ||
			in.Transcription.Language != "de" || in.TurnDetection == nil || in.TurnDetection.Type != "server_vad" {
			t.Errorf("body %+v", body)
		}
		_, _ = io.WriteString(w, `{"value":"ek_fixture","expires_at":1893456000,"session":{}}`)
	}))
	s, err := c.MintLive(t.Context(), OpenAI, testKey, "gpt-4o-transcribe", "de-AT", 600)
	if err != nil {
		t.Fatal(err)
	}
	if s.Token != "ek_fixture" || s.URL != "wss://api.openai.com/v1/realtime?intent=transcription" ||
		s.SampleRate != 24000 || !s.ExpiresAt.Equal(time.Unix(1893456000, 0)) || s.Model != "gpt-4o-transcribe" {
		t.Fatalf("%+v", s)
	}
}

func TestElevenLabsMintsASingleUseToken(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/single-use-token/realtime_scribe" ||
			r.URL.Query().Get("max_session_duration_seconds") != "300" || r.Header.Get("xi-api-key") != testKey {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"token":"sutkn_fixture"}`)
	}))
	c.Now = func() time.Time { return now }
	s, err := c.MintLive(t.Context(), ElevenLabs, testKey, "scribe_v2_realtime", "fr", 300)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "wss" || u.Host != "api.elevenlabs.io" || u.Path != "/v1/speech-to-text/realtime" {
		t.Fatalf("url %s", s.URL)
	}
	q := u.Query()
	if q.Get("model_id") != "scribe_v2_realtime" || q.Get("token") != "sutkn_fixture" || q.Get("audio_format") != "pcm_16000" ||
		q.Get("commit_strategy") != "vad" || q.Get("language_code") != "fr" {
		t.Fatalf("query %v", q)
	}
	if s.Token != "sutkn_fixture" || s.SampleRate != 16000 || !s.ExpiresAt.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("%+v", s)
	}
}

func TestSonioxMintsATemporaryKey(t *testing.T) {
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/temporary-api-key" || r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("%s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["usage_type"] != "transcribe_websocket" || body["expires_in_seconds"] != 60.0 ||
			body["single_use"] != true || body["max_session_duration_seconds"] != 600.0 {
			t.Errorf("body %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"api_key":"temp:fixture","expires_at":"2026-11-30T10:01:00Z"}`)
	}))
	s, err := c.MintLive(t.Context(), Soniox, testKey, "stt-rt-v5", "", 600)
	if err != nil {
		t.Fatal(err)
	}
	if s.Token != "temp:fixture" || s.URL != "wss://stt-rt.soniox.com/transcribe-websocket" || s.SampleRate != 16000 ||
		!s.ExpiresAt.Equal(time.Date(2026, 11, 30, 10, 1, 0, 0, time.UTC)) {
		t.Fatalf("%+v", s)
	}
}

func TestMintRefusalNamesNoKey(t *testing.T) {
	c := client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"invalid key `+testKey+`"}`)
	}))
	_, err := c.MintLive(t.Context(), Soniox, testKey, "stt-rt-v5", "", 600)
	var ve *VendorError
	if !errors.As(err, &ve) || !ve.KeyRefused() || strings.Contains(err.Error(), testKey) {
		t.Fatalf("%v", err)
	}
}
