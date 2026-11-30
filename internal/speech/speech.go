// Package speech turns audio into text on a vendor's speech-to-text API, and
// mints the short-lived credential a client streams live audio to a vendor
// with. It knows each vendor's wire and nothing about who pays: the engine
// chooses the key and charges the call (docs/speech.md).
//
// Every request carries a key, so every one goes out on a client that
// follows no redirect (egress.CredentialClient), and a refusal is told back
// in one line that never quotes the key.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/egress"
)

// The vendors this package speaks, by the id the operator's file keys them
// under.
const (
	OpenAI     = "openai"
	ElevenLabs = "elevenlabs"
	Soniox     = "soniox"
)

// Vendors lists every vendor id, sorted.
func Vendors() []string { return []string{ElevenLabs, OpenAI, Soniox} }

// LiveVendors lists the vendors a live session is minted on, sorted: those
// whose mint takes a length the vendor itself closes the session at. OpenAI
// is not one: its client secret bounds only when a session may open, and the
// session it opens runs on, so a credential minted on a key the client does
// not pay for could stream on it without end.
func LiveVendors() []string { return []string{ElevenLabs, Soniox} }

// The REST origin of each vendor. A Client's Base replaces it for a test.
var origins = map[string]string{
	OpenAI:     "https://api.openai.com",
	ElevenLabs: "https://api.elevenlabs.io",
	Soniox:     "https://api.soniox.com",
}

// maxAnswer bounds a vendor's JSON answer: a transcript of the longest
// recording MaxAudioBytes holds is far under it.
const maxAnswer = 4 << 20

// Result is a finished transcription.
type Result struct {
	Text string
	// Seconds is the recording's length, read from its header.
	Seconds float64
}

// Session is what a client needs to stream live audio to the vendor itself.
type Session struct {
	// URL is the WebSocket the client opens, as given.
	URL string
	// Token is the short-lived credential; how the client presents it is
	// the vendor's (docs/speech.md).
	Token string
	// ExpiresAt is when an unused Token stops opening a session.
	ExpiresAt time.Time
	// SampleRate is the PCM rate, in Hz, the session expects: 16-bit
	// little-endian mono.
	SampleRate int
	Model      string
}

// Client makes the vendor calls.
type Client struct {
	// HTTP is the client every request goes out on. It must follow no
	// redirect: the engine hands egress.CredentialClient.
	HTTP *http.Client
	// Base replaces the vendor's REST origin; empty is the vendor's own. The
	// WebSocket URL a session answers is never moved by it.
	Base string
	// Poll is how often an asynchronous transcription is asked whether it
	// finished; zero is a second.
	Poll time.Duration
	// Now is the clock a session's expiry is read against; nil is
	// time.Now.
	Now func() time.Time
}

func (c *Client) base(vendor string) string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return origins[vendor]
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Transcribe turns a WAV recording (ParseWAV) into text on vendor's batch
// model. language is a BCP 47 tag or empty for the vendor's own detection.
//
// A failure is marked egress.ErrUnprocessed where the vendor cannot have
// billed it: no request left, or it refused the work with a redirect or a
// 4xx before accepting it.
func (c *Client) Transcribe(ctx context.Context, vendor, key, model string, wav []byte, language string) (Result, error) {
	audio, err := ParseWAV(wav)
	if err != nil {
		return Result{}, egress.Unprocessed(err)
	}
	lang, err := primaryLanguage(language)
	if err != nil {
		return Result{}, egress.Unprocessed(err)
	}
	var text string
	switch vendor {
	case OpenAI:
		text, err = c.openaiTranscribe(ctx, key, model, wav, lang)
	case ElevenLabs:
		text, err = c.elevenlabsTranscribe(ctx, key, model, wav, lang)
	case Soniox:
		text, err = c.sonioxTranscribe(ctx, key, model, wav, lang)
	default:
		return Result{}, egress.Unprocessed(fmt.Errorf("speech: %q is not a vendor this binary speaks", vendor))
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Text: strings.TrimSpace(text), Seconds: audio.Seconds}, nil
}

// MintLive mints a credential for one live session on vendor's live model,
// valid for its first connection only where the vendor can say so, which
// the vendor closes after maxSeconds. A vendor that cannot be told to close
// it (one not in LiveVendors) and a length under a second are refused before
// any vendor is called: both vendors read an absent length as none. Minting
// costs nothing at the vendor; the session's audio does.
func (c *Client) MintLive(ctx context.Context, vendor, key, model, language string, maxSeconds int) (Session, error) {
	if !slices.Contains(LiveVendors(), vendor) {
		if slices.Contains(Vendors(), vendor) {
			return Session{}, fmt.Errorf("speech: %s cannot be told to end a live session, so none is minted on it", vendor)
		}
		return Session{}, fmt.Errorf("speech: %q is not a vendor this binary speaks", vendor)
	}
	if maxSeconds < 1 {
		return Session{}, fmt.Errorf("speech: a live session's length is %d seconds; it is at least 1", maxSeconds)
	}
	lang, err := primaryLanguage(language)
	if err != nil {
		return Session{}, err
	}
	if vendor == ElevenLabs {
		return c.elevenlabsMint(ctx, key, model, lang, maxSeconds)
	}
	return c.sonioxMint(ctx, key, model, maxSeconds)
}

// reLanguage is a BCP 47 tag's shape, loosely: a primary language subtag
// and any subtags after it.
var reLanguage = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// primaryLanguage is the primary subtag of a BCP 47 tag, lower case, which is
// the one every vendor here reads (`en` of `en-GB`); empty for none.
func primaryLanguage(tag string) (string, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return "", nil
	}
	if !reLanguage.MatchString(tag) {
		return "", &InputError{Message: fmt.Sprintf("language %q is not a BCP 47 tag such as en or en-GB", tag)}
	}
	primary, _, _ := strings.Cut(tag, "-")
	return strings.ToLower(primary), nil
}

// InputError is a request this package refuses before any vendor sees it:
// audio it cannot read, a language that is no tag.
type InputError struct{ Message string }

func (e *InputError) Error() string { return "speech: " + e.Message }

// VendorError is a vendor's refusal or failure, in words that never quote the
// key.
type VendorError struct {
	Vendor string
	// Status is the HTTP status the vendor answered.
	Status int
	// Detail is the vendor's own words where they cannot carry the key;
	// empty where they might.
	Detail string
}

func (e *VendorError) Error() string {
	what := "answered " + http.StatusText(e.Status)
	switch {
	case e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden:
		what = "refused the operator's key"
	case e.Status == http.StatusPaymentRequired:
		what = "says the operator's account is out of credit"
	case e.Status == http.StatusTooManyRequests:
		what = "is rate limiting the operator's key; try again shortly"
	case e.Status >= http.StatusInternalServerError:
		what = "is failing (" + http.StatusText(e.Status) + "); try again later"
	}
	msg := fmt.Sprintf("speech: %s %s (%d)", e.Vendor, what, e.Status)
	if e.Detail != "" {
		msg += ": " + e.Detail
	}
	return msg
}

// KeyRefused reports whether the vendor refused the key itself.
func (e *VendorError) KeyRefused() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

// InputRefused reports whether the vendor refused what was sent rather than
// who sent it or its own state: a 4xx other than the key, credit and rate
// refusals.
func (e *VendorError) InputRefused() bool {
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusPaymentRequired, http.StatusTooManyRequests:
		return false
	}
	return e.Status >= 400 && e.Status < 500
}

// call is one vendor request and what came of it.
type call struct {
	vendor string
	key    string
	req    *http.Request
}

// do sends one request and answers its body. A failure says whether the
// request may have reached the vendor's work: sent is false where no
// request wrote its headers, and a redirect or a 4xx is a refusal before
// any work (egress.RefusedStatus). The caller decides what that means for
// the bill.
func (c *Client) do(cl call) (body []byte, unprocessed bool, err error) {
	ctx, watch := egress.WatchSends(cl.req.Context())
	res, err := c.HTTP.Do(cl.req.WithContext(ctx))
	if err != nil {
		if egress.IsRedirect(err) {
			return nil, true, fmt.Errorf("speech: %s: %w", cl.vendor, scrub(err, cl.key))
		}
		return nil, !watch.Sent(), fmt.Errorf("speech: %s: %w", cl.vendor, scrub(err, cl.key))
	}
	defer func() { _ = res.Body.Close() }()
	body, rerr := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		ve := &VendorError{Vendor: cl.vendor, Status: res.StatusCode}
		if !ve.KeyRefused() {
			ve.Detail = vendorDetail(body, cl.key)
		}
		return nil, egress.RefusedStatus(res.StatusCode), ve
	}
	if rerr != nil {
		return nil, false, fmt.Errorf("speech: %s: reading the answer: %w", cl.vendor, rerr)
	}
	if len(body) > maxAnswer {
		return nil, false, fmt.Errorf("speech: %s answered more than %d bytes", cl.vendor, maxAnswer)
	}
	return body, false, nil
}

// once is do for a call that is the whole of the vendor's billable work: a
// failure the vendor cannot have billed is marked egress.ErrUnprocessed.
func (c *Client) once(cl call) ([]byte, error) {
	body, unprocessed, err := c.do(cl)
	if err != nil && unprocessed {
		return nil, egress.Unprocessed(err)
	}
	return body, err
}

// decode reads a vendor's JSON answer into v.
func decode(vendor string, body []byte, v any) error {
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("speech: %s answered something that is not its JSON: %w", vendor, err)
	}
	return nil
}

// jsonRequest builds a JSON POST.
func jsonRequest(ctx context.Context, url string, v any) (*http.Request, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// maxDetail bounds the vendor's words a refusal carries.
const maxDetail = 300

// vendorDetail is the message a vendor's error body carries, in the shapes
// these vendors answer (`error.message`, `detail.message`, `message`,
// `error_message`, `detail` as text), cut short and with the key scrubbed;
// empty where none reads.
func vendorDetail(body []byte, key string) string {
	var shape struct {
		Error        json.RawMessage `json:"error"`
		Detail       json.RawMessage `json:"detail"`
		Message      string          `json:"message"`
		ErrorMessage string          `json:"error_message"`
	}
	if json.Unmarshal(body, &shape) != nil {
		return ""
	}
	msg := shape.ErrorMessage
	if msg == "" {
		msg = shape.Message
	}
	for _, raw := range []json.RawMessage{shape.Error, shape.Detail} {
		if msg != "" || len(raw) == 0 {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil {
			msg = text
			continue
		}
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			msg = obj.Message
		}
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "[key]")
	}
	if len(msg) > maxDetail {
		msg = msg[:maxDetail] + "…"
	}
	return msg
}

// scrub drops the key from a transport error's text, which quotes the
// request's URL.
func scrub(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[key]"))
}
