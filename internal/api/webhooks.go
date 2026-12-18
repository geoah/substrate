package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The bounds on one public webhook delivery. A non-multipart body is held in
// memory whole and rides the envelope whole into the callable, so it is held
// to the trigger's inline bound: substrate.WebhookInlineDefault, 1 MiB, unless
// the trigger declares `source.webhook.maxBody`, up to
// substrate.WebhookInlineMax (a day of minute-grouped Health Auto Export
// samples passes 1 MiB). The door learns the bound from CheckWebhook before
// it reads a byte, so a sender that names no trigger, or a keyed trigger
// without its key, never gets the larger one. A multipart request may carry
// files, which the engine spools to the blob store, so its total is bounded
// below the blob store's own cap while its inline parts share the inline
// bound.
const (
	maxWebhookBody        = 32 << 20
	maxWebhookHeaderBytes = 16 << 10
	// maxConcurrentWebhooks bounds in-flight deliveries process-wide, the
	// PUT /blobs pattern: a burst past it is answered 503 with Retry-After
	// rather than buffered.
	maxConcurrentWebhooks = 8
)

// A sender has this long from its headers to the end of its body, so one
// that stalls mid-body cannot hold a delivery slot. The inline deadline is
// per started MiB of the trigger's bound (30 s for the 1 MiB default, 4 min
// for 8 MiB), so a larger bound keeps the rate the default asks for and a
// trigger that declares none holds a slot no longer than before.
var (
	webhookInlineDeadline    = 30 * time.Second
	webhookMultipartDeadline = 2 * time.Minute
)

// inlineDeadline is the inline deadline for a trigger's inline bound.
func inlineDeadline(maxBody int64) time.Duration {
	mib := (maxBody + 1<<20 - 1) >> 20
	if mib < 1 {
		mib = 1
	}
	return time.Duration(mib) * webhookInlineDeadline
}

// sizeText names a byte bound the way a 413 says it: whole MiB where it is
// one, bytes otherwise.
func sizeText(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}

var webhookSem = make(chan struct{}, maxConcurrentWebhooks)

// The headers a delivery never carries into a callable: whatever credential
// the sender used to reach this door is the door's business. `set-cookie` is
// a response header, listed so a request that carries one anyway is treated
// the same way; the engine refuses a trigger that declares any of the four
// (decision 0097).
var webhookHeaderDenylist = map[string]bool{
	"authorization": true, "cookie": true, "proxy-authorization": true, "set-cookie": true,
}

// postWebhook is POST /webhooks/{repository}/{trigger}[/{key}]: the public door
// (decision 0045). The path names the repository by id or name (decision
// 0261) and the trigger. A key travels in a bearer header or, when the host
// permits it, in the URL. An app's bearer stands in for it under `webhook:`
// (webhookGranted). The
// request is read into transport facts here and handed to the service, which
// answers 404 for every refusal alike, 401 for a request that carried a keyed
// trigger's key and that the trigger's declared signature refuses (decision
// 0164), and 202 with the fire id once the delivery is on its way; the
// callable's output is never a response.
//
// The service's checks run before the door takes a slot or reads a byte, so
// a request for no such webhook holds neither: eight of them with bodies that
// never finish would otherwise hold every slot and close the door for every
// repository.
func (h *handler) postWebhook(w http.ResponseWriter, r *http.Request) {
	// The deadline runs from the start and stays set on every refusal, so
	// net/http's drain of a refused request's unread body ends with it too.
	start := time.Now()
	multipartBody := false
	deadline := webhookInlineDeadline
	if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType == "multipart/form-data" {
		multipartBody = true
		deadline = webhookMultipartDeadline
	}
	clear := bodyDeadline(w, deadline)
	if h.requireWebhookAuth && (pathParam(r, "key") != "" || r.URL.Query().Has("key")) {
		w.Header().Set("Connection", "close")
		refuseUnread(w, r, substrate.ErrNotFound)
		return
	}
	named, trigger, key := pathParam(r, "repository"), pathParam(r, "trigger"), webhookKey(r)
	ctx := r.Context()
	// The path's name becomes an id here, once (decision record 0287): the
	// token, the grant and the engine all see the id, so a name that changes
	// hands meanwhile cannot carry one repository's token to another's.
	repository, err := h.svc.RepositoryIDOf(ctx, named)
	if err != nil {
		w.Header().Set("Connection", "close")
		refuseUnread(w, r, err)
		return
	}
	tok, granted := h.webhookGranted(r, repository, trigger, key)
	bearer := key
	if granted {
		ctx = substrate.WithWebhookGrant(ctx, repository, trigger)
		// The delivery acts for the token's person, and its run is held to
		// their roles (decision 0276).
		ctx = substrate.WithOnBehalfOf(substrate.WithIdentity(ctx, tok.Identity), substrate.ActorPerson)
		key = ""
	}
	target, err := h.svc.CheckWebhook(ctx, repository, trigger, key)
	if err != nil {
		// net/http reads the rest of a body before it answers, unless the
		// answer closes the connection: a refusal reads none of it.
		w.Header().Set("Connection", "close")
		refuseUnread(w, r, err)
		return
	}
	// A signed trigger refuses a multipart request whatever it carries (the
	// door keeps no raw bytes to check a MAC over), so the body is not read.
	if target.SignatureOnly && multipartBody {
		w.Header().Set("Connection", "close")
		refuseUnread(w, r, substrate.ErrNotFound)
		return
	}
	maxBody := target.MaxBody
	if maxBody <= 0 {
		maxBody = substrate.WebhookInlineDefault
	}
	if !multipartBody {
		if d := inlineDeadline(maxBody); d > deadline {
			clear = bodyDeadline(w, d-time.Since(start))
		}
	}
	select {
	case webhookSem <- struct{}{}:
		defer func() { <-webhookSem }()
	default:
		w.Header().Set("Connection", "close")
		writeUnavailable(w, time.Second, "webhook door is busy, retry")
		return
	}
	req, status, err := readWebhookRequest(w, r, maxBody)
	if err != nil {
		if target.SignatureOnly {
			w.Header().Set("Connection", "close")
			writeWebhookError(w, r, substrate.ErrNotFound)
			return
		}
		writeError(w, status, codeBadRequest, err.Error())
		return
	}
	clear()
	// The body may take minutes: a token revoked or lapsed meanwhile no
	// longer delivers, and is refused as a wrong key is.
	if _, still := h.webhookGranted(r, repository, trigger, bearer); granted && !still {
		writeWebhookError(w, r, substrate.ErrNotFound)
		return
	}
	fid, err := h.svc.ReceiveWebhook(ctx, repository, trigger, key, req)
	if err != nil {
		writeWebhookError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, substrate.WebhookAccepted{Fire: fid})
}

const (
	maxSandboxWatchWebhookBody = 8 << 10
	sandboxWatchCallbackSkew   = 5 * time.Minute
	sandboxWatchRateInterval   = 10 * time.Second
	sandboxWatchRateBurst      = 16
	maxSandboxWatchPerRepo     = 2
	maxSandboxWatchGlobal      = 16
)

// sandboxWatchDeadline bounds reading a small (<=8 KiB) sandbox watch callback body.
var sandboxWatchDeadline = 5 * time.Second

// watchRateLimiter is a self-contained bounded token bucket for sandbox watch
// webhooks so per-IP/per-repository throttling stays isolated from auth rate limits.
type watchRateLimiter struct {
	interval  time.Duration
	allowance float64
	now       func() time.Time

	mu           sync.Mutex
	buckets      map[string]*watchBucket
	overflow     *watchBucket
	nextSweep    time.Time
	hasNextSweep bool
}

type watchBucket struct {
	units float64
	seen  time.Time
}

func newWatchRateLimiter(interval time.Duration, allowance float64, now func() time.Time) *watchRateLimiter {
	return &watchRateLimiter{
		interval:  interval,
		allowance: allowance,
		now:       now,
		buckets:   map[string]*watchBucket{},
	}
}

func (l *watchRateLimiter) unitsAt(b *watchBucket, now time.Time) float64 {
	if b == nil {
		return l.allowance
	}
	if elapsed := now.Sub(b.seen); elapsed > 0 && l.interval > 0 {
		return math.Min(l.allowance, b.units+l.allowance*elapsed.Seconds()/l.interval.Seconds())
	}
	return b.units
}

func (l *watchRateLimiter) waitFor(cost int, units float64) time.Duration {
	if short := float64(cost) - units; short > 1e-9 {
		return time.Duration(short / l.allowance * float64(l.interval))
	}
	return 0
}

func (l *watchRateLimiter) sweepLocked(now time.Time) {
	if len(l.buckets) < maxLimiterEntries {
		l.hasNextSweep = false
		return
	}
	if l.hasNextSweep && now.Before(l.nextSweep) {
		return
	}
	var minFull time.Time
	haveMin := false
	for k, b := range l.buckets {
		units := l.unitsAt(b, now)
		if units >= l.allowance-1e-9 {
			delete(l.buckets, k)
			continue
		}
		if l.interval > 0 {
			rem := l.allowance - units
			fullAt := now.Add(time.Duration(math.Ceil(rem / l.allowance * float64(l.interval))))
			if !haveMin || fullAt.Before(minFull) {
				minFull = fullAt
				haveMin = true
			}
		}
	}
	if haveMin {
		l.nextSweep = minFull
		l.hasNextSweep = true
	} else {
		l.hasNextSweep = false
	}
}

func (l *watchRateLimiter) checkLocked(cost int, now time.Time, keys ...string) time.Duration {
	var wait time.Duration
	unseen := 0
	for i, key := range keys {
		if slices.Contains(keys[:i], key) {
			continue
		}
		var units float64
		if b, ok := l.buckets[key]; ok {
			units = l.unitsAt(b, now)
		} else {
			unseen++
			units = l.allowance
		}
		if w := l.waitFor(cost, units); w > wait {
			wait = w
		}
	}
	if wait > 0 {
		return wait
	}
	if unseen > 0 && len(l.buckets)+unseen > maxLimiterEntries {
		l.sweepLocked(now)
		if len(l.buckets)+unseen > maxLimiterEntries {
			if w := l.waitFor(cost, l.unitsAt(l.overflow, now)); w > 0 {
				return w
			}
		}
	}
	return 0
}

func (l *watchRateLimiter) allow(cost int, keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if wait := l.checkLocked(cost, now, keys...); wait > 0 {
		return false, wait
	}
	chargedOverflow := false
	for i, key := range keys {
		if slices.Contains(keys[:i], key) {
			continue
		}
		if b, ok := l.buckets[key]; ok {
			b.units = l.unitsAt(b, now) - float64(cost)
			b.seen = now
			continue
		}
		if len(l.buckets) < maxLimiterEntries {
			l.buckets[key] = &watchBucket{units: l.allowance - float64(cost), seen: now}
			continue
		}
		if !chargedOverflow {
			units := l.unitsAt(l.overflow, now) - float64(cost)
			if l.overflow == nil {
				l.overflow = &watchBucket{units: units, seen: now}
			} else {
				l.overflow.units = units
				l.overflow.seen = now
			}
			chargedOverflow = true
		}
	}
	return true, 0
}

// repoSlots bounds in-flight sandbox watch callbacks per repository and globally
// so one repository cannot starve another repository's watches or regular webhooks.
type repoSlots struct {
	mu      sync.Mutex
	perRepo int
	global  int
	total   int
	counts  map[string]int
}

func newRepoSlots(perRepo, global int) *repoSlots {
	return &repoSlots{perRepo: perRepo, global: global, counts: map[string]int{}}
}

func (s *repoSlots) acquire(repo string) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total >= s.global || s.counts[repo] >= s.perRepo {
		return nil, false
	}
	s.total++
	s.counts[repo]++
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.total--
			if n := s.counts[repo] - 1; n <= 0 {
				delete(s.counts, repo)
			} else {
				s.counts[repo] = n
			}
		})
	}, true
}

func (s *repoSlots) full(repo string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total >= s.global || s.counts[repo] >= s.perRepo
}

func (s *repoSlots) globalFull() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total >= s.global
}

func limiterWebhookRepository(name string) string {
	if vocabulary.ValidRepositoryID(name) || vocabulary.ValidRepositoryAuthority(name) {
		return name
	}
	return "-"
}

func validSandboxWatchHeaders(tsRaw, sigRaw string, now time.Time) bool {
	tsTrim := strings.TrimSpace(tsRaw)
	if tsTrim == "" || len(tsTrim) > 32 {
		return false
	}
	ts, err := strconv.ParseInt(tsTrim, 10, 64)
	if err != nil {
		return false
	}
	maxSkew := int64(sandboxWatchCallbackSkew.Seconds())
	nowUnix := now.Unix()
	if ts < nowUnix-maxSkew || ts > nowUnix+maxSkew {
		return false
	}
	hexSig, ok := strings.CutPrefix(strings.TrimSpace(sigRaw), "sha256=")
	if !ok || len(hexSig) != sha256.Size*2 {
		return false
	}
	_, err = hex.DecodeString(hexSig)
	return err == nil
}

func writeSandboxWatchNotFound(w http.ResponseWriter) {
	w.Header().Set("Connection", "close")
	writeError(w, http.StatusNotFound, codeNotFound, "no such webhook")
}

func (h *handler) refuseSandboxWatchUnread(w http.ResponseWriter, repository string) {
	if (repository == "" && h.sandboxWatchSlots.globalFull()) || (repository != "" && h.sandboxWatchSlots.full(repository)) {
		w.Header().Set("Connection", "close")
		writeUnavailable(w, time.Second, "webhook door is busy, retry")
		return
	}
	writeSandboxWatchNotFound(w)
}

func (h *handler) postSandboxWatchWebhook(w http.ResponseWriter, r *http.Request) {
	clear := bodyDeadline(w, sandboxWatchDeadline)
	named, watchID := pathParam(r, "repository"), pathParam(r, "watch")
	if ok, wait := h.sandboxWatchRate.allow(1, "ip|"+sourceOf(r), "repo|"+limiterWebhookRepository(named)); !ok {
		w.Header().Set("Connection", "close")
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(wait)))
		writeError(w, http.StatusTooManyRequests, codeRateLimited, "too many requests")
		return
	}
	ts := r.Header.Get("X-Substrate-Watch-Timestamp")
	sig := r.Header.Get("X-Substrate-Watch-Signature")
	if named == "" || !vocabulary.ValidID(watchID) ||
		r.ContentLength > maxSandboxWatchWebhookBody ||
		!validSandboxWatchHeaders(ts, sig, h.now()) {
		writeSandboxWatchNotFound(w)
		return
	}
	ctx := r.Context()
	repository, err := h.svc.RepositoryIDOf(ctx, named)
	if err != nil {
		if errors.Is(err, substrate.ErrNotFound) {
			h.refuseSandboxWatchUnread(w, "")
			return
		}
		w.Header().Set("Connection", "close")
		writeSubstrateError(w, r, err)
		return
	}
	ds, err := h.svc.Dataset(ctx, repository)
	if err != nil {
		if errors.Is(err, substrate.ErrNotFound) {
			h.refuseSandboxWatchUnread(w, "")
			return
		}
		w.Header().Set("Connection", "close")
		writeSubstrateError(w, r, err)
		return
	}
	if err := ds.CheckWorkspaceWatch(ctx, watchID); err != nil {
		if errors.Is(err, substrate.ErrNotFound) || errors.Is(err, substrate.ErrAuth) {
			h.refuseSandboxWatchUnread(w, repository)
			return
		}
		w.Header().Set("Connection", "close")
		writeSubstrateError(w, r, err)
		return
	}
	release, ok := h.sandboxWatchSlots.acquire(repository)
	if !ok {
		w.Header().Set("Connection", "close")
		writeUnavailable(w, time.Second, "webhook door is busy, retry")
		return
	}
	defer release()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSandboxWatchWebhookBody+1))
	if err != nil || len(body) > maxSandboxWatchWebhookBody {
		writeSandboxWatchNotFound(w)
		return
	}
	clear()
	if err := ds.TriggerWorkspaceWatch(ctx, watchID, ts, sig, body); err != nil {
		if errors.Is(err, substrate.ErrNotFound) || errors.Is(err, substrate.ErrAuth) {
			writeSandboxWatchNotFound(w)
			return
		}
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

// refuseUnread answers a refusal the door makes before it takes a slot. While
// every slot is held, a 404 here answers as the busy door does: a keyless
// signed trigger reaches the slot and gets the busy 503, so a missing one
// answering 404 at the same moment would tell the two apart.
func refuseUnread(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, substrate.ErrNotFound) && len(webhookSem) == cap(webhookSem) {
		writeUnavailable(w, time.Second, "webhook door is busy, retry")
		return
	}
	writeWebhookError(w, r, err)
}

// writeWebhookError answers a service refusal as the door's one 404, a
// declared signature's refusal as a terse 401, and anything else as the
// error it is. Every 404 closes the connection, the one the door makes before
// it reads the body and the one a keyless signed trigger's signature check
// makes after it, so neither the headers nor the connection's reuse tell a
// missing trigger from a signed one.
func writeWebhookError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, substrate.ErrNotFound) {
		w.Header().Set("Connection", "close")
		writeError(w, http.StatusNotFound, codeNotFound, "no such webhook")
		return
	}
	// The trigger's declared signature refused the request (decision 0164).
	// The reason stays in the server: the sender is unauthenticated, and
	// which check failed helps a forger.
	if errors.Is(err, substrate.ErrAuth) {
		writeError(w, http.StatusUnauthorized, codeAuth, "webhook signature refused")
		return
	}
	writeSubstrateError(w, r, err)
}

// webhookKey reads the credential from wherever the sender could put it: the
// trailing path segment, the `key` query parameter, or a bearer header. A
// sender that cannot set headers (a provider's webhook form) uses the URL;
// one that can keeps the URL clean.
func webhookKey(r *http.Request) string {
	if k := pathParam(r, "key"); k != "" {
		return k
	}
	if k := r.URL.Query().Get("key"); k != "" {
		return k
	}
	if auth := r.Header.Get("Authorization"); len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// webhookGranted reports whether the bearer, the request's only credential,
// is an app's token that delivers to this trigger in the repository with id
// repository (`webhook:`, docs/plans/app-setup.md), which the engine then
// takes in place of the trigger's key, and answers the token. Its person must
// hold a role in the repository now: a token acts for its person, and one
// whose person holds none delivers nothing (decision 0275). Anything short of that, a revoked or lapsed token, a
// full-access one, one of another repository or one without the scope, stays
// the key the bearer always was, so it is refused exactly as a wrong key is
// and the answer tells a sender nothing about the token.
//
// The door takes no bearer, so a token lookup is a database read anybody can
// ask for: one that finds no token is charged to its source, and a source
// that spent its pace is looked up no more until it refills, its bearer the
// wrong key it then is.
func (h *handler) webhookGranted(r *http.Request, repository, trigger, key string) (substrate.TokenInfo, bool) {
	var none substrate.TokenInfo
	secret := bearerSecret(r)
	if secret == "" || secret != key || !strings.HasPrefix(secret, substrate.TokenSecretPrefix) {
		return none, false
	}
	pace := sourceOf(r) + "|webhook-token"
	if !h.parkRate.spare(costPaired, pace) {
		return none, false
	}
	ds, tok, err := h.svc.Authenticate(r.Context(), secret)
	if errors.Is(err, substrate.ErrAuth) {
		h.parkRate.allow(costPaired, pace)
	}
	if err != nil || !tok.Scoped() {
		return none, false
	}
	if exp := tok.ExpiresAt; exp != nil && !h.now().Before(*exp) {
		return none, false
	}
	grant, err := scope.NewGrant(tok.Scopes)
	if err != nil || !grant.Delivers(trigger) || ds.Repository().ID != repository {
		return none, false
	}
	held, err := ds.PersonRoles(substrate.WithIdentity(r.Context(), tok.Identity))
	if err != nil || len(held) == 0 {
		return none, false
	}
	return tok, true
}

// readWebhookRequest turns the HTTP request into the seam's transport facts,
// or names the HTTP status that refuses it: 431 for headers past the cap, 413
// for a body past its bound (maxInline for a non-multipart body and for the
// inline parts of a multipart one), 400 for multipart the reader cannot parse
// or a body that did not arrive within its deadline.
func readWebhookRequest(w http.ResponseWriter, r *http.Request, maxInline int64) (substrate.WebhookRequest, int, error) {
	req := substrate.WebhookRequest{Method: r.Method, Headers: map[string]string{}, Query: map[string][]string{}}
	size := 0
	for name, values := range r.Header {
		lower := strings.ToLower(name)
		if webhookHeaderDenylist[lower] {
			continue
		}
		joined := strings.Join(values, ", ")
		size += len(lower) + len(joined)
		if size > maxWebhookHeaderBytes {
			return req, http.StatusRequestHeaderFieldsTooLarge, errors.New("webhook headers exceed 16 KiB")
		}
		req.Headers[lower] = joined
	}
	for name, values := range r.URL.Query() {
		if name == "key" {
			continue
		}
		req.Query[name] = values
	}
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	req.ContentType = mediaType
	if mediaType == "multipart/form-data" {
		parts, status, err := readWebhookParts(w, r, params["boundary"], maxInline)
		if err != nil {
			return req, status, err
		}
		req.Parts = parts
		return req, 0, nil
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxInline))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return req, http.StatusRequestEntityTooLarge, fmt.Errorf("webhook body exceeds %s; a larger payload must arrive as multipart/form-data file parts", sizeText(maxInline))
		}
		return req, http.StatusBadRequest, errors.New("webhook body unreadable")
	}
	if len(body) > 0 {
		req.Body = body
	}
	return req, 0, nil
}

// Go's multipart reader ignores name*=, but the webhook must reject a NUL
// in any decoded name, even when the sender also supplied a plain name.
// Keep the multipart reader's choice of fields for the delivery itself.
func webhookPartHasNUL(p *multipart.Part) bool {
	if strings.IndexByte(p.FormName(), 0) >= 0 || strings.IndexByte(p.FileName(), 0) >= 0 {
		return true
	}
	disposition := p.Header.Get("Content-Disposition")
	if !strings.Contains(disposition, "*") {
		return false
	}
	_, params, _ := mime.ParseMediaType(disposition)
	return strings.IndexByte(params["name"], 0) >= 0 || strings.IndexByte(params["filename"], 0) >= 0
}

// readWebhookParts walks a multipart body. A part is a FILE when it declares a
// filename or a media type outside text/*: a ring's `audio` part arrives as
// audio/mp4 with no filename, and it is still bytes for the blob store, not a
// value for the envelope. Inline parts share the inline budget; the request
// as a whole is held to the multipart bound.
func readWebhookParts(w http.ResponseWriter, r *http.Request, boundary string, maxInline int64) ([]substrate.WebhookPart, int, error) {
	if boundary == "" {
		return nil, http.StatusBadRequest, errors.New("multipart/form-data without a boundary")
	}
	body := http.MaxBytesReader(w, r.Body, maxWebhookBody)
	mr := multipart.NewReader(body, boundary)
	var parts []substrate.WebhookPart
	var inline int64
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return nil, http.StatusRequestEntityTooLarge, errors.New("webhook multipart body exceeds 32 MiB")
			}
			return nil, http.StatusBadRequest, errors.New("webhook multipart body unreadable")
		}
		if webhookPartHasNUL(p) {
			return nil, http.StatusBadRequest, errors.New("webhook multipart part name or filename carries a NUL")
		}
		partType, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		isFile := p.FileName() != "" || (partType != "" && !strings.HasPrefix(partType, "text/"))
		data, err := io.ReadAll(p)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return nil, http.StatusRequestEntityTooLarge, errors.New("webhook multipart body exceeds 32 MiB")
			}
			return nil, http.StatusBadRequest, errors.New("webhook multipart body unreadable")
		}
		part := substrate.WebhookPart{Name: p.FormName(), Filename: p.FileName(), MediaType: partType}
		if isFile {
			if data == nil {
				data = []byte{}
			}
			part.Data = data
		} else {
			inline += int64(len(data))
			if inline > maxInline {
				return nil, http.StatusRequestEntityTooLarge, fmt.Errorf("webhook inline parts exceed %s", sizeText(maxInline))
			}
			part.Value = string(data)
		}
		parts = append(parts, part)
	}
	// The closing boundary need not end the body. Whatever follows it is read
	// here, under the deadline, rather than left to net/http's drain before
	// the answer, which has none once the caller clears it.
	if _, err := io.Copy(io.Discard, body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, http.StatusRequestEntityTooLarge, errors.New("webhook multipart body exceeds 32 MiB")
		}
		return nil, http.StatusBadRequest, errors.New("webhook multipart body unreadable")
	}
	if parts == nil {
		parts = []substrate.WebhookPart{}
	}
	return parts, 0, nil
}
