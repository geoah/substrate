package speech

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/egress"
)

// The live endpoints each vendor's session opens. They are the vendor's own
// and never move, whatever Client.Base says.
const (
	openaiLiveURL     = "wss://api.openai.com/v1/realtime?intent=transcription"
	elevenlabsLiveURL = "wss://api.elevenlabs.io/v1/speech-to-text/realtime"
	sonioxLiveURL     = "wss://stt-rt.soniox.com/transcribe-websocket"
)

// The PCM rate each vendor's live session is opened at: OpenAI's realtime
// audio is 24 kHz only, and the other two are asked for 16 kHz.
const (
	openaiLiveRate     = 24000
	elevenlabsLiveRate = 16000
	sonioxLiveRate     = 16000
)

// openaiSecretSeconds is how long an OpenAI client secret opens a session
// for; the session, once open, runs on.
const openaiSecretSeconds = 60

// elevenlabsTokenLife is how long an ElevenLabs single-use token lives, as
// the vendor states it; its answer carries no expiry.
const elevenlabsTokenLife = 15 * time.Minute

// sonioxKeySeconds is how long a Soniox temporary key opens a session for.
const sonioxKeySeconds = 60

// form is a multipart body of one audio file and text fields, in order.
func form(fields [][2]string, wav []byte) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		if f[1] == "" {
			continue
		}
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	part, err := w.CreateFormFile("file", "audio.wav")
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(wav); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

func formRequest(ctx context.Context, target string, fields [][2]string, wav []byte) (*http.Request, error) {
	body, contentType, err := form(fields, wav)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	return req, nil
}

// --- OpenAI -----------------------------------------------------------------

func (c *Client) openaiTranscribe(ctx context.Context, key, model string, wav []byte, lang string) (string, error) {
	req, err := formRequest(ctx, c.base(OpenAI)+"/v1/audio/transcriptions",
		[][2]string{{"model", model}, {"response_format", "json"}, {"language", lang}}, wav)
	if err != nil {
		return "", egress.Unprocessed(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	body, err := c.once(call{vendor: OpenAI, key: key, req: req})
	if err != nil {
		return "", err
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := decode(OpenAI, body, &out); err != nil {
		return "", err
	}
	if out.Text == nil {
		return "", fmt.Errorf("speech: %s answered no text", OpenAI)
	}
	return *out.Text, nil
}

// openaiTurnDetection is the turn detection an OpenAI transcription session
// opens with: the server's voice detection, closing a turn after half a
// second of silence, except on the models that take none.
func openaiTurnDetection(model string) any {
	if strings.HasPrefix(model, "gpt-live-transcribe") || strings.HasPrefix(model, "gpt-realtime-whisper") {
		return nil
	}
	return map[string]any{"type": "server_vad", "silence_duration_ms": 500}
}

func (c *Client) openaiMint(ctx context.Context, key, model, lang string) (Session, error) {
	transcription := map[string]any{"model": model}
	if lang != "" {
		transcription["language"] = lang
	}
	req, err := jsonRequest(ctx, c.base(OpenAI)+"/v1/realtime/client_secrets", map[string]any{
		"expires_after": map[string]any{"anchor": "created_at", "seconds": openaiSecretSeconds},
		"session": map[string]any{
			"type": "transcription",
			"audio": map[string]any{"input": map[string]any{
				"format":         map[string]any{"type": "audio/pcm", "rate": openaiLiveRate},
				"transcription":  transcription,
				"turn_detection": openaiTurnDetection(model),
			}},
		},
	})
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	body, _, err := c.do(call{vendor: OpenAI, key: key, req: req})
	if err != nil {
		return Session{}, err
	}
	var out struct {
		Value     string `json:"value"`
		ExpiresAt int64  `json:"expires_at"`
	}
	if err := decode(OpenAI, body, &out); err != nil {
		return Session{}, err
	}
	if out.Value == "" {
		return Session{}, fmt.Errorf("speech: %s answered no client secret", OpenAI)
	}
	expires := time.Unix(out.ExpiresAt, 0).UTC()
	if out.ExpiresAt == 0 {
		expires = c.now().Add(openaiSecretSeconds * time.Second).UTC()
	}
	return Session{URL: openaiLiveURL, Token: out.Value, ExpiresAt: expires, SampleRate: openaiLiveRate, Model: model}, nil
}

// --- ElevenLabs ---------------------------------------------------------------

func (c *Client) elevenlabsTranscribe(ctx context.Context, key, model string, wav []byte, lang string) (string, error) {
	req, err := formRequest(ctx, c.base(ElevenLabs)+"/v1/speech-to-text",
		[][2]string{{"model_id", model}, {"language_code", lang}}, wav)
	if err != nil {
		return "", egress.Unprocessed(err)
	}
	req.Header.Set("xi-api-key", key)
	body, err := c.once(call{vendor: ElevenLabs, key: key, req: req})
	if err != nil {
		return "", err
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := decode(ElevenLabs, body, &out); err != nil {
		return "", err
	}
	if out.Text == nil {
		return "", fmt.Errorf("speech: %s answered no text", ElevenLabs)
	}
	return *out.Text, nil
}

func (c *Client) elevenlabsMint(ctx context.Context, key, model, lang string, maxSeconds int) (Session, error) {
	q := url.Values{"max_session_duration_seconds": {strconv.Itoa(maxSeconds)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base(ElevenLabs)+"/v1/single-use-token/realtime_scribe?"+q.Encode(), nil)
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("xi-api-key", key)
	body, _, err := c.do(call{vendor: ElevenLabs, key: key, req: req})
	if err != nil {
		return Session{}, err
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := decode(ElevenLabs, body, &out); err != nil {
		return Session{}, err
	}
	if out.Token == "" {
		return Session{}, fmt.Errorf("speech: %s answered no token", ElevenLabs)
	}
	live := url.Values{
		"model_id":        {model},
		"token":           {out.Token},
		"audio_format":    {"pcm_" + strconv.Itoa(elevenlabsLiveRate)},
		"commit_strategy": {"vad"},
	}
	if lang != "" {
		live.Set("language_code", lang)
	}
	return Session{
		URL: elevenlabsLiveURL + "?" + live.Encode(), Token: out.Token,
		ExpiresAt: c.now().Add(elevenlabsTokenLife).UTC(), SampleRate: elevenlabsLiveRate, Model: model,
	}, nil
}

// --- Soniox -------------------------------------------------------------------

// sonioxCleanupTimeout bounds the deletes that follow a transcription, which
// run whether or not the caller is still waiting.
const sonioxCleanupTimeout = 10 * time.Second

// sonioxTranscribe uploads the file, asks for its transcription, waits for it
// and reads its text, then deletes both at the vendor. Only the upload and
// the request for the transcription can fail unbilled: once the vendor
// accepted the transcription it may have done the work.
func (c *Client) sonioxTranscribe(ctx context.Context, key, model string, wav []byte, lang string) (string, error) {
	auth := func(req *http.Request) *http.Request {
		req.Header.Set("Authorization", "Bearer "+key)
		return req
	}
	base := c.base(Soniox)
	up, err := formRequest(ctx, base+"/v1/files", nil, wav)
	if err != nil {
		return "", egress.Unprocessed(err)
	}
	body, err := c.once(call{vendor: Soniox, key: key, req: auth(up)})
	if err != nil {
		return "", err
	}
	var file struct {
		ID string `json:"id"`
	}
	if err := decode(Soniox, body, &file); err != nil || file.ID == "" {
		return "", egress.Unprocessed(fmt.Errorf("speech: %s answered the upload with no file id", Soniox))
	}
	defer c.sonioxDelete(ctx, key, base+"/v1/files/"+url.PathEscape(file.ID))

	create := map[string]any{"model": model, "file_id": file.ID}
	if lang != "" {
		create["language_hints"] = []string{lang}
	}
	req, err := jsonRequest(ctx, base+"/v1/transcriptions", create)
	if err != nil {
		return "", egress.Unprocessed(err)
	}
	body, err = c.once(call{vendor: Soniox, key: key, req: auth(req)})
	if err != nil {
		return "", err
	}
	var tr struct {
		ID           string `json:"id"`
		Status       string `json:"status"`
		ErrorMessage string `json:"error_message"`
	}
	if err := decode(Soniox, body, &tr); err != nil {
		return "", err
	}
	if tr.ID == "" {
		return "", fmt.Errorf("speech: %s answered the transcription with no id", Soniox)
	}
	at := base + "/v1/transcriptions/" + url.PathEscape(tr.ID)
	defer c.sonioxDelete(ctx, key, at)

	poll := c.Poll
	if poll <= 0 {
		poll = time.Second
	}
	for tr.Status != "completed" {
		if tr.Status == "error" {
			msg := strings.Join(strings.Fields(tr.ErrorMessage), " ")
			if len(msg) > maxDetail {
				msg = msg[:maxDetail] + "…"
			}
			return "", fmt.Errorf("speech: %s could not transcribe the audio: %s", Soniox, msg)
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("speech: %s: waiting for the transcription: %w", Soniox, ctx.Err())
		case <-time.After(poll):
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
		if err != nil {
			return "", err
		}
		body, _, err := c.do(call{vendor: Soniox, key: key, req: auth(req)})
		if err != nil {
			return "", err
		}
		if err := decode(Soniox, body, &tr); err != nil {
			return "", err
		}
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, at+"/transcript", nil)
	if err != nil {
		return "", err
	}
	body, _, err = c.do(call{vendor: Soniox, key: key, req: auth(req)})
	if err != nil {
		return "", err
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := decode(Soniox, body, &out); err != nil {
		return "", err
	}
	if out.Text == nil {
		return "", fmt.Errorf("speech: %s answered no text", Soniox)
	}
	return *out.Text, nil
}

// sonioxDelete deletes one resource at the vendor, best effort: a leftover
// file or transcription costs the operator storage, never a refusal here.
func (c *Client) sonioxDelete(ctx context.Context, key, target string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sonioxCleanupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if _, _, err := c.do(call{vendor: Soniox, key: key, req: req}); err != nil {
		return
	}
}

// sonioxMint takes no language: a Soniox client names its language hints in
// its own first message on the socket.
func (c *Client) sonioxMint(ctx context.Context, key, model string, maxSeconds int) (Session, error) {
	req, err := jsonRequest(ctx, c.base(Soniox)+"/v1/auth/temporary-api-key", map[string]any{
		"usage_type":                   "transcribe_websocket",
		"expires_in_seconds":           sonioxKeySeconds,
		"single_use":                   true,
		"max_session_duration_seconds": maxSeconds,
	})
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	body, _, err := c.do(call{vendor: Soniox, key: key, req: req})
	if err != nil {
		return Session{}, err
	}
	var out struct {
		APIKey    string    `json:"api_key"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := decode(Soniox, body, &out); err != nil {
		return Session{}, err
	}
	if out.APIKey == "" {
		return Session{}, fmt.Errorf("speech: %s answered no temporary key", Soniox)
	}
	expires := out.ExpiresAt.UTC()
	if out.ExpiresAt.IsZero() {
		expires = c.now().Add(sonioxKeySeconds * time.Second).UTC()
	}
	return Session{URL: sonioxLiveURL, Token: out.APIKey, ExpiresAt: expires, SampleRate: sonioxLiveRate, Model: model}, nil
}
