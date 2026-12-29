package substrate

import "time"

// The words a `sync`-trait record's syncState carries. A plain string on the
// record, not a state machine (decision 0085): the dispatcher and the sync
// function both write it, and no move between the five is illegal.
const (
	SyncStateNever     = "never"
	SyncStateRunning   = "running"
	SyncStateOK        = "ok"
	SyncStateErroring  = "erroring"
	SyncStateThrottled = "throttled"
)

// SyncStatus is one `sync`-trait record's synchronization as `GET
// /api/v1/sync/status` lists it: the trait's own properties read off the
// record, the OAuth facility's sign-in beside them, joined with the status
// of every record-sourced trigger whose source names the record's kind.
// Nothing here is stored beyond the record; the triggers half is the same
// computation `…/trigger/status` answers.
type SyncStatus struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// Title is the record's rendered title, the account's own name.
	Title string `json:"title,omitempty"`
	// State is syncState, or `never` when the record carries none.
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
	Paused  bool   `json:"paused"`
	// TokenStatus is the OAuth facility's `tokenStatus` on the same record
	// (`connected`, `erroring`, or a bundle's seeded `pending`), absent on a
	// kind that carries none (a provider that signs in with a pasted key) and
	// on an account that has not finished its first consent. TokenError is
	// the last refresh failure's first line and TokenErrorAt when that reason
	// first appeared, as the facility stamps them on a kind that declares
	// both (docs/bundles.md, the OAuth facility); absent while the sign-in
	// works. `erroring` means the last refresh failed: a refusal (a 4xx such
	// as invalid_grant) needs a reconnect, and a 5xx or a timeout clears on
	// the next good refresh.
	TokenStatus  string     `json:"tokenStatus,omitempty"`
	TokenError   string     `json:"tokenError,omitempty"`
	TokenErrorAt *time.Time `json:"tokenErrorAt,omitempty"`
	// The last run: when it finished, when it started and how long it took.
	LastSyncedAt       *time.Time `json:"lastSyncedAt,omitempty"`
	LastSyncStartedAt  *time.Time `json:"lastSyncStartedAt,omitempty"`
	LastSyncDurationMs int64      `json:"lastSyncDurationMs,omitempty"`
	// NewestItemAt is when the newest item the account brought is from: its
	// own time, or its arrival where that is earlier, to within five minutes.
	// Absent on a kind that does not declare `newestItemAt`, and until an item
	// came. QuietSince is when a warning was raised that nothing new came for
	// much longer than usual for the account; absent while there is none.
	NewestItemAt *time.Time `json:"newestItemAt,omitempty"`
	QuietSince   *time.Time `json:"quietSince,omitempty"`
	// The request pair: the owner stamps RequestedAt, the sync answers with
	// RequestedAck equal to it once the requested run has finished.
	RequestedAt  *time.Time `json:"requestedAt,omitempty"`
	RequestedAck *time.Time `json:"requestedAck,omitempty"`
	// Progress is the bounded drain the body reports, absent when it reports
	// none.
	Progress *SyncProgress `json:"progress,omitempty"`
	Error    string        `json:"error,omitempty"`
	ErrorAt  *time.Time    `json:"errorAt,omitempty"`
	// Streams is the per-stream slice a multi-stream provider reports, keyed
	// by the stream's name.
	Streams map[string]SyncStream `json:"streams,omitempty"`
	// Parked counts the parked deliveries of this record's sync: those on
	// the record triggers of its kind that name THIS record, plus those no
	// record owns (a schedule fire, a webhook wake) on any trigger that fires
	// a callable one of those record triggers fires. A trigger's own
	// `parked` counts every record's.
	Parked int64 `json:"parked"`
	// LastParkedError is the newest of those parked deliveries' error: its
	// first line, cut at 500 bytes. LastParkedAt is when it parked. Both are
	// absent while Parked is 0.
	LastParkedError string     `json:"lastParkedError,omitempty"`
	LastParkedAt    *time.Time `json:"lastParkedAt,omitempty"`
	// Health is `failing` when any trigger whose parks Parked counts is
	// failing (TriggerStatus.Health), and `ok` otherwise. FailingSince is the
	// oldest of those triggers' FailingSince, absent while Health is `ok`;
	// LastOkAt is the newest of their LastOkAt.
	Health       string     `json:"health"`
	FailingSince *time.Time `json:"failingSince,omitempty"`
	LastOkAt     *time.Time `json:"lastOkAt,omitempty"`
	// Triggers is every trigger whose record source matches the kind, with
	// its cursor, lag, parked and pending counts; a schedule trigger that
	// fires the same callable is not tied to a kind and is not here, though
	// its parked deliveries count in Parked.
	Triggers []TriggerStatus `json:"triggers"`
}

// SyncProgress is the trait's `syncProgress` object: a bounded drain's phase
// and its counts. Zero counts are written, because a progress bar reads
// `done` against `total`.
type SyncProgress struct {
	Phase   string `json:"phase,omitempty"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Pending int64  `json:"pending"`
}

// SyncStream is one entry of the trait's `syncStreams` map: the stream's
// cursor (whatever shape the provider keeps), when it last drained, what it
// still holds, and its own state, message and request acknowledgement where
// the body reports them per stream.
type SyncStream struct {
	Cursor       any        `json:"cursor,omitempty"`
	LastAt       *time.Time `json:"lastAt,omitempty"`
	Pending      int64      `json:"pending"`
	State        string     `json:"state,omitempty"`
	Message      string     `json:"message,omitempty"`
	RequestedAck *time.Time `json:"requestedAck,omitempty"`
}
