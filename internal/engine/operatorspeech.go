package engine

// SPEECH THE OPERATOR PAYS FOR (docs/speech.md). The defaults file's `speech`
// entries are vendor keys the server spends and never hands out: a recording
// sent whole is transcribed here, and a live session is a short-lived
// credential the vendor mints, which the client streams to the vendor with.
// Both reserve against the repository's allowance before the vendor is
// called, under SlotSpeech, as every operator-paid call does
// (operatorspend.go):
//
//   - a transcription reserves the recording's length, read exactly from its
//     WAV header before the call, at the entry's centsPerMinute, rounded up
//     to a whole cent, and settles at that same cost once the vendor may
//     have done the work, at nothing where it cannot have (settleCall);
//   - a live session reserves its longest length, maxLiveSeconds, and
//     SETTLES AT THAT CEILING once the vendor minted the credential, because
//     the server never sees the session's audio and cannot learn how long it
//     ran. The ledger overcounts, as it always may. A mint that failed
//     settles at nothing: no credential reached the client, so no audio can
//     have been streamed on it. The ceiling holds only because the vendor
//     closes the session at it, so a session is minted only on a vendor whose
//     mint takes that length (speech.LiveVendors), whatever a hand-built
//     Config names.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/speech"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	// speechTranscribeTimeout bounds one transcription, the vendor's
	// asynchronous wait included: the longest recording MaxAudioBytes holds
	// is about thirteen minutes of 16 kHz mono.
	speechTranscribeTimeout = 5 * time.Minute
	// speechMintTimeout bounds one live session's mint.
	speechMintTimeout = 30 * time.Second
)

// speechClient is the vendor client for entry: every request on a client
// that follows no redirect and dials only what the server's dial gate admits.
func speechClient(entry *operatordefaults.Speech) *speech.Client {
	return &speech.Client{HTTP: egress.CredentialClient(egress.Transport(), 0), Base: entry.BaseURL}
}

// speechEntry is the operator's entry for provider, or ErrNotFound naming
// the ones it pays for.
func (ds *dataset) speechEntry(provider string) (*operatordefaults.Speech, error) {
	var entries map[string]*operatordefaults.Speech
	if op := ds.svc.operatorDefaults; op != nil {
		entries = op.Speech
	}
	if e := entries[provider]; e != nil {
		return e, nil
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%w: %s pays for no speech to text", substrate.ErrNotFound, ds.siteName())
	}
	return nil, fmt.Errorf("%w: %s pays for no speech to text on %q; it pays for %s",
		substrate.ErrNotFound, ds.siteName(), provider, joinQuoted(slices.Sorted(maps.Keys(entries))))
}

func joinQuoted(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ", "
		}
		out += strconv.Quote(id)
	}
	return out
}

// speechCents is what seconds of audio cost on entry, in cents rounded up to
// a whole one.
func speechCents(entry *operatordefaults.Speech, seconds float64) float64 {
	// Load held the price to non-negative decimal digits, so this parses.
	perMinute, err := strconv.ParseFloat(entry.CentsPerMinute, 64)
	if err != nil || perMinute < 0 {
		return math.Inf(1)
	}
	return math.Ceil(seconds/60*perMinute - allowanceEpsilon)
}

// offersLive reports whether entry serves live sessions: it names a live
// model, on a vendor that closes a session at the length its mint asks.
func offersLive(entry *operatordefaults.Speech) bool {
	return entry.LiveModel != "" && slices.Contains(speech.LiveVendors(), entry.ID)
}

// SpeechProviders answers the vendors the operator pays for, sorted.
func (ds *dataset) SpeechProviders(context.Context) (substrate.SpeechProviders, error) {
	out := substrate.SpeechProviders{Providers: []substrate.SpeechProvider{}}
	op := ds.svc.operatorDefaults
	if op == nil {
		return out, nil
	}
	for _, id := range slices.Sorted(maps.Keys(op.Speech)) {
		e := op.Speech[id]
		p := substrate.SpeechProvider{ID: id, BatchModel: e.BatchModel}
		if offersLive(e) {
			p.LiveModel, p.MaxLiveSeconds = e.LiveModel, e.MaxLiveSeconds
		}
		out.Providers = append(out.Providers, p)
	}
	return out, nil
}

// Transcribe transcribes one recording on the operator's key.
func (ds *dataset) Transcribe(ctx context.Context, provider, language string, wav []byte) (*substrate.Transcription, error) {
	entry, err := ds.speechEntry(provider)
	if err != nil {
		return nil, err
	}
	audio, err := speech.ParseWAV(wav)
	if err != nil {
		return nil, speechError(err)
	}
	cost := speechCents(entry, audio.Seconds)
	r, err := ds.reserveOperator(ctx, substrate.SlotSpeech, cost)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, speechTranscribeTimeout)
	defer cancel()
	res, err := speechClient(entry).Transcribe(callCtx, entry.ID, entry.APIKey.Value(), entry.BatchModel, wav, language)
	// A failure reports no cost: settleCall then charges nothing where the
	// vendor cannot have billed, and the ceiling, the same cost, elsewhere.
	settled := 0.0
	if err == nil {
		settled = cost
	}
	ds.settleCall(ctx, r, err, operatorUsage{cents: settled}, err == nil)
	if err != nil {
		return nil, speechError(err)
	}
	return &substrate.Transcription{Text: res.Text, Provider: entry.ID, Model: entry.BatchModel, Seconds: res.Seconds}, nil
}

// OpenSpeechSession mints a live session on the operator's key.
func (ds *dataset) OpenSpeechSession(ctx context.Context, in substrate.SpeechSessionInput) (*substrate.SpeechSession, error) {
	entry, err := ds.speechEntry(in.Provider)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(speech.LiveVendors(), entry.ID) {
		return nil, fmt.Errorf("%w: %s pays for no live sessions on %q, only for recordings sent whole: the vendor cannot be told to end a session, so one would run on the operator's key without a bound",
			substrate.ErrValidation, ds.siteName(), entry.ID)
	}
	if entry.LiveModel == "" {
		return nil, fmt.Errorf("%w: %s pays for no live sessions on %q, only for recordings sent whole",
			substrate.ErrValidation, ds.siteName(), entry.ID)
	}
	ceiling := speechCents(entry, float64(entry.MaxLiveSeconds))
	r, err := ds.reserveOperator(ctx, substrate.SlotSpeech, ceiling)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, speechMintTimeout)
	defer cancel()
	s, err := speechClient(entry).MintLive(callCtx, entry.ID, entry.APIKey.Value(), entry.LiveModel, in.Language, entry.MaxLiveSeconds)
	if err != nil {
		ds.settleOperator(ctx, r, 0)
		return nil, speechError(err)
	}
	ds.settleOperator(ctx, r, ceiling)
	return &substrate.SpeechSession{
		Provider: entry.ID, Model: s.Model, URL: s.URL, Token: s.Token, ExpiresAt: s.ExpiresAt,
		MaxSeconds: entry.MaxLiveSeconds, SampleRate: s.SampleRate,
	}, nil
}

// speechError classifies a speech failure for the API: what the caller sent
// is ErrValidation, a key the vendor refused ErrKeyRefused, and the vendor's
// own state (credit, rate, an outage, no answer) ErrUnavailable. A caller's
// own cancellation stays itself.
func speechError(err error) error {
	var in *speech.InputError
	if errors.As(err, &in) {
		return fmt.Errorf("%w: %s", substrate.ErrValidation, in.Message)
	}
	var ve *speech.VendorError
	if errors.As(err, &ve) {
		switch {
		case ve.KeyRefused():
			return fmt.Errorf("%w: %w", substrate.ErrKeyRefused, err)
		case ve.InputRefused():
			return fmt.Errorf("%w: %w", substrate.ErrValidation, err)
		}
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf("%w: %w", substrate.ErrUnavailable, err)
}
