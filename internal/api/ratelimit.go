package api

import (
	"hash/maphash"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/peer"
	"github.com/geoah/substrate/internal/vocabulary"
)

// defaultAuthInterval is the spacing the unauthenticated auth endpoints —
// registration, login and the two credential changes — allow per (client IP,
// repository), per repository and GLOBALLY: one ATTEMPT per interval. The
// global key is what makes a distributed attempt on many repositories cost the same as
// an attempt on one.
const defaultAuthInterval = 5 * time.Second

// An attempt is spelled in units so that a two-call GESTURE still costs one
// attempt. authAllowance is both the per-(IP,repository) bucket's ceiling and
// what one interval refills; an ordinary request spends the whole of it, while
// the two calls of the registration gesture (`/register/enroll` then
// `/register`, one human action) spend half each. So the pair fires back to
// back — the console and substratectl do exactly that — while a SECOND gesture still
// waits the full interval, and login, the password change and the TOTP change
// keep the unchanged one-per-interval pacing. Loosening the pair is safe: the
// enroll call verifies the invite code and writes nothing.
const (
	authAllowance = 2
	costRequest   = authAllowance
	costPaired    = authAllowance / 2
)

// The GLOBAL bucket is a different animal from the per-(IP, repository) ones.
// It exists to bound a DISTRIBUTED brute force — a spray across many repositories
// from many IPs, each of which slips past its own per-key bucket — so it must
// hold MANY attempts, not one. Sizing it at a single request's cost (the old
// `authAllowance`) made the whole substrate a one-attempt-per-interval funnel:
// two honest users logging in within 5s collided, and a poller could sit on
// the sole slot. So the global bucket's ceiling and refill are scaled up
// (globalAllowance) while a single request still costs `costRequest`: the
// spray is capped at globalBurst attempts per interval substrate-wide, and
// ordinary concurrent logins fit under it.
//
// A deployment that can identify client addresses can also cap a
// single address across names. The global bucket remains necessary
// for a distributed spray.
const (
	globalKey       = "global"
	globalBurst     = 32
	globalAllowance = authAllowance * globalBurst
	// An address can spend at most a quarter of the global burst across
	// names. Bearer lookups have a separate budget. A successful lookup
	// immediately returns its credit so ordinary requests stay on the
	// existing per-person pace.
	authPeerKey     = "auth-peer|"
	authPeerBurst   = globalBurst / 4
	bearerPeerKey   = "bearer-peer|"
	bearerPeerBurst = 64
	// A sandbox's callbacks are paced per source and per repository named.
	watchKey = "watch|"
	// What a token may list and revoke of its person's tokens once the
	// person's own requests for that are spent (personrate.go).
	revokeKey   = "revoke|"
	revokeBurst = 20
)

// revokeInterval is what revokeBurst refills in.
const revokeInterval = 10 * time.Second

// allowanceFor is a key's bucket ceiling and per-interval refill.
func allowanceFor(key string) float64 {
	switch {
	case key == globalKey:
		return globalAllowance
	case strings.HasPrefix(key, authPeerKey):
		return authAllowance * authPeerBurst
	case strings.HasPrefix(key, bearerPeerKey):
		return authAllowance * bearerPeerBurst
	case strings.HasPrefix(key, watchKey):
		return sandboxWatchRateBurst
	case strings.HasPrefix(key, revokeKey):
		return revokeBurst
	}
	return authAllowance
}

// The rate limiter's table: a key has one cell in every row, at places a
// seeded hash of the key picks. 1 MiB in all, whoever calls.
const (
	limiterRows  = 4
	limiterWidth = 1 << 15
)

// rateLimiter is a token bucket per key: a key holds allowanceFor(key) units
// and refills that many per interval.
//
// Its keys embed what an unauthenticated caller typed, so it keeps none of
// them. A bucket is one instant, when it is full again, and a full bucket
// needs no remembering. The instant is written to the key's cell in every
// row and read back as the EARLIEST of them, and a cell only ever moves
// later. So two properties hold whatever the keys are:
//   - a key that spent its pace waits for it: another key can push a shared
//     cell later, never earlier, and there is nothing to evict;
//   - a key nobody spent is refused only when other keys spent all of its
//     cells, which takes tens of thousands of them inside one interval. The
//     seed is the process's own, so nobody can aim at a key's cells.
type rateLimiter struct {
	interval time.Duration
	now      func() time.Time
	start    time.Time
	seed     maphash.Seed

	mu sync.Mutex
	// full is when each cell's bucket is full again, since start.
	full [limiterRows][limiterWidth]time.Duration
	// held is what calls still running have reserved, by key. It has an
	// entry only while one of them runs.
	held map[string]time.Duration
}

func newRateLimiter(interval time.Duration, now func() time.Time) *rateLimiter {
	return &rateLimiter{
		interval: interval, now: now, start: now(), seed: maphash.MakeSeed(),
		held: map[string]time.Duration{},
	}
}

// allow charges cost units to EVERY key as one unit of work: either every key
// could pay (and every one is charged) or none is. The second return is how
// long the caller must wait when refused. A refusal writes nothing.
func (l *rateLimiter) allow(cost int, keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now().Sub(l.start)
	if wait := l.waitLocked(now, cost, keys...); wait > 0 {
		return false, wait
	}
	for _, key := range keys {
		l.chargeLocked(now, cost, key)
	}
	return true, 0
}

// spare reports whether every key could pay cost now, charging none: a door
// that charges only what fails asks first, so a key that has spent its pace
// costs nothing more.
func (l *rateLimiter) spare(cost int, keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.waitLocked(l.now().Sub(l.start), cost, keys...) == 0
}

// reserve holds cost units of key while the caller finds out whether to
// charge them, so calls that run at once cannot together pass the pace. A
// caller told true calls release exactly once.
func (l *rateLimiter) reserve(cost int, key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.waitLocked(l.now().Sub(l.start), cost, key) > 0 {
		return false
	}
	l.held[key] += l.refill(cost, key)
	return true
}

// release ends a reservation, charging it to the key or giving it back.
func (l *rateLimiter) release(cost int, key string, charge bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[key] -= l.refill(cost, key); l.held[key] <= 0 {
		delete(l.held, key)
	}
	if charge {
		l.chargeLocked(l.now().Sub(l.start), cost, key)
	}
}

// refill is how long key takes to earn cost units.
func (l *rateLimiter) refill(cost int, key string) time.Duration {
	return time.Duration(float64(cost) / allowanceFor(key) * float64(l.interval))
}

// waitLocked is how long until every key can pay cost, zero for now.
func (l *rateLimiter) waitLocked(now time.Duration, cost int, keys ...string) time.Duration {
	var wait time.Duration
	for _, key := range keys {
		empty := now + l.interval
		wait = max(wait, l.fullLocked(now, key)+l.held[key]+l.refill(cost, key)-empty)
	}
	return wait
}

// fullLocked is when key's bucket is full again, now for one that is.
func (l *rateLimiter) fullLocked(now time.Duration, key string) time.Duration {
	at := l.cells(key)
	first := l.full[0][at[0]]
	for row := 1; row < limiterRows; row++ {
		first = min(first, l.full[row][at[row]])
	}
	return max(first, now)
}

// chargeLocked takes cost units from key. A cell another key moved later
// than this one needs stays where it is.
func (l *rateLimiter) chargeLocked(now time.Duration, cost int, key string) {
	full := min(l.fullLocked(now, key)+l.refill(cost, key), now+l.interval)
	for row, at := range l.cells(key) {
		l.full[row][at] = max(l.full[row][at], full)
	}
}

// cells is the key's place in each row, from 16 bits of one hash each.
func (l *rateLimiter) cells(key string) [limiterRows]int {
	sum := maphash.String(l.seed, key)
	var at [limiterRows]int
	for row := range at {
		at[row] = int(sum >> (16 * row) & (limiterWidth - 1))
	}
	return at
}

func retryAfterSeconds(d time.Duration) int {
	s := int(math.Ceil(d.Seconds()))
	if s < 1 {
		s = 1
	}
	return s
}

// peerIP uses the client selected by peerAddress, falling back to the
// transport address if no middleware ran.
func peerIP(r *http.Request) string {
	addr, _ := r.Context().Value(ctxKeyPeer).(string)
	if addr == "" {
		addr = r.RemoteAddr
	}
	return peer.Host(addr)
}

// limiterRepository keys a bucket by repository name. Only a name a
// repository could actually own gets its own bucket; every other spelling
// shares one, so they buy no extra attempts.
func limiterRepository(name string) string {
	if vocabulary.ValidRepositoryAuthority(name) {
		return name
	}
	return "-"
}
