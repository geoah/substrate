package substrate

import "time"

// Speech to text the operator pays for (docs/speech.md): a recording sent
// whole is transcribed by the server on the operator's key, and a live
// session is a short-lived credential the client streams to the vendor with,
// so the operator's key never reaches the client and the server never
// handles live audio. Both are charged to the repository's allowance.

// SlotSpeech is the allowance slot speech is charged under.
const SlotSpeech = "speech"

// SpeechProviders is `GET /api/v1/speech`: the vendors the operator pays
// for, empty where it pays for none.
type SpeechProviders struct {
	Providers []SpeechProvider `json:"providers"`
}

// SpeechProvider is one vendor the operator pays for.
type SpeechProvider struct {
	// ID is the vendor: openai, elevenlabs or soniox.
	ID string `json:"id"`
	// BatchModel transcribes a recording sent whole.
	BatchModel string `json:"batchModel"`
	// LiveModel serves live sessions; absent where the operator offers
	// none on this vendor.
	LiveModel string `json:"liveModel,omitempty"`
	// MaxLiveSeconds is the longest live session, absent with LiveModel.
	MaxLiveSeconds int `json:"maxLiveSeconds,omitempty"`
}

// Transcription is `POST /api/v1/speech/transcriptions`: the text of one
// recording.
type Transcription struct {
	Text     string `json:"text"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Seconds is the recording's length, read from its header, which is what
	// the allowance was charged for.
	Seconds float64 `json:"seconds"`
}

// SpeechSessionInput is the body of `POST /api/v1/speech/sessions`.
type SpeechSessionInput struct {
	Provider string `json:"provider"`
	// Language is a BCP 47 tag, or empty for the vendor's own detection.
	Language string `json:"language,omitempty"`
}

// SpeechSession is a live session the client opens with the vendor itself.
type SpeechSession struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// URL is the WebSocket the client opens, as given.
	URL string `json:"url"`
	// Token is the vendor's short-lived credential; how it is presented is
	// the vendor's (docs/speech.md).
	Token string `json:"token"`
	// ExpiresAt is when an unused Token stops opening a session.
	ExpiresAt time.Time `json:"expiresAt"`
	// MaxSeconds is the longest the session may run, and what it was
	// charged for.
	MaxSeconds int `json:"maxSeconds"`
	// SampleRate is the rate, in Hz, of the 16-bit mono PCM the session
	// takes.
	SampleRate int `json:"sampleRate"`
}
