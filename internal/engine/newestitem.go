package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The newest item of a synced account (decision 0390). `lastSyncedAt` says that
// a sync ran, not that it brought anything: a source that answers with nothing
// new for a month, because a session ended or a phone stopped exporting, reads
// as healthy. So an account whose kind declares `newestItemAt` says there when
// its newest item is from, and a source that stays silent for much longer than
// it used to has a warning, `sync.quiet/<account's record path>`.
//
// An item is a record of the account's package with a time that references the
// account, whichever installed function or agent writes it: messages may arrive
// through another package than the one that syncs. A kind whose purpose is
// `internal`, such as the receipt of a delivery, holds no items. An item is from
// its `at`, or from when it arrived where that is earlier: a meeting next week
// is news of today.

// propNewestItemAt is no part of the `sync` trait's contract, which refuses
// every installed kind that lacks a property (decision 0154): a kind declares
// it or goes without.
const propNewestItemAt = "newestItemAt"

// newestItemStep is how much newer an item has to be before the account's row
// is written again, so a live source does not write it with every message.
const newestItemStep = 5 * time.Minute

const alertKeySyncQuiet = "sync.quiet/"

// How long a source is silent before it counts as quiet: quietFactor times the
// longest pause in the quietHistory days before its newest item, never under
// quietMin nor over quietMax. With fewer days of items than quietDays its usual
// pause is not known, and quietMax holds.
const (
	quietFactor  = 3
	quietDays    = 5
	quietHistory = 90 * 24 * time.Hour
	quietMin     = 3 * 24 * time.Hour
	quietMax     = 30 * 24 * time.Hour
)

// quietAfter is how long a source whose items are from these days, in order,
// may bring nothing.
func quietAfter(days []time.Time) time.Duration {
	if len(days) < quietDays {
		return quietMax
	}
	var longest time.Duration
	for i := 1; i < len(days); i++ {
		longest = max(longest, days[i].Sub(days[i-1]))
	}
	return min(max(quietFactor*longest, quietMin), quietMax)
}

// noteNewestItem takes a record the transaction wrote as an item of its
// account, for settleNewestItems.
func (t *txn) noteNewestItem(ty *vocabulary.Kind, row *erow) {
	if row.At == nil || row.DeletedAt != nil || !holdsItems(ty) || !t.installedCode() {
		return
	}
	account, ok := t.syncAccountOf(ty, row.Props)
	if !ok {
		return
	}
	at := row.CreatedAt
	if row.At.Before(at) {
		at = *row.At
	}
	if t.newestItems == nil {
		t.newestItems = map[eref]time.Time{}
	}
	if at.After(t.newestItems[account]) {
		t.newestItems[account] = at
	}
}

// syncAccountOf is the account of the kind's own package a record references,
// where that account says when its newest item is from.
func (t *txn) syncAccountOf(ty *vocabulary.Kind, props map[string]any) (eref, bool) {
	for _, name := range ty.PropOrder {
		p := ty.Props[name]
		if p.Datatype != vocabulary.DatatypeReference || p.Repeated {
			continue
		}
		kind, id, ok := vocabulary.SplitRecordPath(referencePathOf(props[name]))
		if !ok {
			continue
		}
		account, ok := t.declarations().ByIdentity(kind)
		if ok && account.Package == ty.Package && saysNewestItem(account) {
			return eref{Kind: kind, ID: id}, true
		}
	}
	return eref{}, false
}

// holdsItems reports whether a kind's records are items, not bookkeeping.
func holdsItems(ty *vocabulary.Kind) bool { return ty.Purpose != vocabulary.PurposeInternal }

func saysNewestItem(ty *vocabulary.Kind) bool {
	_, declared := ty.Prop(propNewestItemAt)
	return declared && ty.Implements(vocabulary.TraitSyncCore)
}

// settleNewestItems writes the newest item of each account the transaction
// brought one for, in the same commit as the item.
func (t *txn) settleNewestItems() error {
	accounts := make([]eref, 0, len(t.newestItems))
	for ref := range t.newestItems {
		accounts = append(accounts, ref)
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].less(accounts[j]) })
	for _, ref := range accounts {
		if err := t.raiseNewestItem(ref, t.newestItems[ref]); err != nil {
			return err
		}
	}
	return nil
}

// raiseNewestItem writes at as the account's newest item, unless it holds one
// as new. The write is the engine's own, so a function that stores an item needs
// no permission to write the account.
func (t *txn) raiseNewestItem(ref eref, at time.Time) error {
	prevInternal := t.internal
	t.internal = true
	defer func() { t.internal = prevInternal }()
	return t.asSyncWriter(t.actor, func() error {
		row, err := t.loadRow(ref, false)
		if err != nil || row == nil || row.DeletedAt != nil {
			return err
		}
		if had := syncTime(row.Props, propNewestItemAt); had != nil && at.Sub(*had) < newestItemStep {
			return nil
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: map[string]any{
			propNewestItemAt: at.UTC().Format(time.RFC3339Nano),
		}})
		return err
	})
}

// quietAccount is what the health pass reads of an account.
type quietAccount struct {
	ref    eref
	title  string
	newest time.Time // zero while it says none
	// off is an account its owner stopped, by a pause or by its frequency, and
	// one that never synced: nothing is expected of it.
	off bool
}

func (a quietAccount) path() string { return vocabulary.RecordPath(a.ref.Kind, a.ref.ID) }

// settleQuietAlerts is the health pass's reading of every account that says
// when its newest item is from: one that does not say it yet is looked up, a
// stopped one too, one that is quiet has its warning raised, and a warning ends
// when an item came, or when the account was stopped or is gone. An account
// whose read was stopped at its limit holds back none after it, and the pass
// after healthStoppedPause reads it again.
func (ds *dataset) settleQuietAlerts(ctx context.Context, now time.Time) (err error) {
	if now.UnixNano() < ds.quietReadAt.Load() {
		return nil
	}
	defer func() {
		if errors.Is(err, errSweepStopped) {
			ds.quietReadAt.Store(now.Add(healthStoppedPause).UnixNano())
		}
	}()
	var kinds []*vocabulary.Kind
	for _, ty := range ds.registry().Kinds() {
		if saysNewestItem(ty) {
			kinds = append(kinds, ty)
		}
	}
	open, err := ds.alertsOpen(ctx, alertKeySyncQuiet)
	if err != nil || len(kinds)+len(open) == 0 {
		return err
	}
	var errs []error
	for _, ty := range kinds {
		accounts, err := ds.quietAccounts(ctx, ty)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, a := range accounts {
			_, raised := open[a.path()]
			delete(open, a.path())
			if err := ds.settleQuietAlert(ctx, ty, a, raised, now); err != nil {
				errs = append(errs, fmt.Errorf("account %s: %w", a.path(), err))
				if ctx.Err() != nil {
					return errors.Join(errs...)
				}
			}
		}
	}
	// What is left is about accounts that are gone.
	for path := range open {
		errs = append(errs, ds.resolveQuietAlert(ctx, path))
	}
	return errors.Join(errs...)
}

func (ds *dataset) settleQuietAlert(ctx context.Context, ty *vocabulary.Kind, a quietAccount, raised bool, now time.Time) error {
	if _, seeded := ds.newestSeeded.Load(a.ref); a.newest.IsZero() && !seeded {
		var err error
		if a.newest, err = ds.lookUpNewestItem(ctx, ty, a); err != nil {
			return err
		}
		ds.newestSeeded.Store(a.ref, true)
	}
	pause, quiet, err := ds.quiet(ctx, ty, a, now)
	switch {
	case err != nil:
		return err
	case quiet && !raised && !pause.said:
		// An item written by a hand nothing counts, a restore's or a person's,
		// is an item all the same.
		newest, err := ds.lookUpNewestItem(ctx, ty, a)
		if err != nil || newest.After(a.newest) {
			return err
		}
		if err := ds.raiseQuietAlert(ctx, a, pause.after); err != nil {
			return err
		}
		pause.said = true
		ds.quietPauses.Store(a.ref, pause)
	case !quiet && raised:
		return ds.resolveQuietAlert(ctx, a.path())
	}
	return nil
}

func (ds *dataset) resolveQuietAlert(ctx context.Context, path string) error {
	return ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		return t.resolveAlert(substrate.ActorSystem, alertKeySyncQuiet+path, nil)
	})
}

func (ds *dataset) quietAccounts(ctx context.Context, ty *vocabulary.Kind) ([]quietAccount, error) {
	var out []quietAccount
	err := ds.sweepRows(ctx, "quiet account sweep", func(rows *sql.Rows) error {
		a := quietAccount{ref: eref{Kind: ty.Identity}}
		var newest sql.NullTime
		if err := rows.Scan(&a.ref.ID, &a.title, &newest, &a.off); err != nil {
			return err
		}
		a.newest = newest.Time.UTC()
		if !newest.Valid {
			a.newest = time.Time{}
		}
		out = append(out, a)
		return nil
	}, `
		SELECT id, title, (props->>$2)::timestamptz,
		       coalesce(props->>$3, '') = 'true' OR coalesce(props->>'syncFrequency', '') = 'off' OR props->>$4 IS NULL
		FROM records WHERE kind = $1 AND deleted_at IS NULL ORDER BY id`,
		ty.Identity, propNewestItemAt, propSyncPaused, propLastSyncedAt)
	return out, err
}

// accountItemsSQL is when each stored item of the account $1/$2 is from, over
// the item kinds in $3.
const accountItemsSQL = `
	SELECT least(item.at, item.created_at) AS at
	FROM refs JOIN records item ON item.kind = refs.src_kind AND item.id = refs.src
	WHERE refs.dst_kind = $1 AND refs.dst = $2
	  AND refs.src_kind IN (SELECT jsonb_array_elements_text($3::jsonb))
	  AND item.at IS NOT NULL AND item.deleted_at IS NULL`

// itemKinds is the kinds of the account's package that hold its items.
func (ds *dataset) itemKinds(account *vocabulary.Kind) (string, error) {
	kinds := []string{}
	for _, ty := range ds.registry().Kinds() {
		if ty.Package == account.Package && ty.Identity != account.Identity && holdsItems(ty) {
			kinds = append(kinds, ty.Identity)
		}
	}
	raw, err := json.Marshal(kinds)
	return string(raw), err
}

// lookUpNewestItem reads the newest item stored for the account, and writes it
// where the account names none as new. It answers what the account names then.
func (ds *dataset) lookUpNewestItem(ctx context.Context, ty *vocabulary.Kind, a quietAccount) (time.Time, error) {
	kinds, err := ds.itemKinds(ty)
	if err != nil {
		return time.Time{}, err
	}
	var stored sql.NullTime
	err = ds.sweepRows(ctx, "newest item sweep", func(rows *sql.Rows) error { return rows.Scan(&stored) },
		`SELECT max(at) FROM (`+accountItemsSQL+`) items`, a.ref.Kind, a.ref.ID, kinds)
	if err != nil || !stored.Valid || stored.Time.Sub(a.newest) < newestItemStep {
		return a.newest, err
	}
	return stored.Time.UTC(), ds.inTx(ctx, substrate.ActorSystem, false, func(t *txn) error {
		return t.raiseNewestItem(a.ref, stored.Time)
	})
}

// quietPause is the pause an account may make, as of its newest item: while it
// is silent the item stays the same, and the days before it are read once. said
// is set once the warning about this silence was raised, or found resolved.
type quietPause struct {
	newest time.Time
	after  time.Duration
	said   bool
}

// quiet reports whether the account has brought nothing for longer than it may,
// and how long that is.
func (ds *dataset) quiet(ctx context.Context, ty *vocabulary.Kind, a quietAccount, now time.Time) (quietPause, bool, error) {
	silent := now.Sub(a.newest)
	if a.off || a.newest.IsZero() || silent < quietMin {
		return quietPause{}, false, nil
	}
	if had, ok := ds.quietPauses.Load(a.ref); ok && had.(quietPause).newest.Equal(a.newest) {
		pause := had.(quietPause)
		return pause, silent >= pause.after, nil
	}
	kinds, err := ds.itemKinds(ty)
	if err != nil {
		return quietPause{}, false, err
	}
	var days []time.Time
	if err := ds.sweepRows(ctx, "item day sweep", func(rows *sql.Rows) error {
		var day time.Time
		if err := rows.Scan(&day); err != nil {
			return err
		}
		days = append(days, day)
		return nil
	}, `SELECT DISTINCT date_trunc('day', at, 'UTC') AS day FROM (`+accountItemsSQL+`) items
		WHERE at BETWEEN $4 AND $5 ORDER BY day`, a.ref.Kind, a.ref.ID, kinds, a.newest.Add(-quietHistory), a.newest.Add(newestItemStep)); err != nil {
		return quietPause{}, false, err
	}
	pause := quietPause{newest: a.newest, after: quietAfter(days)}
	ds.quietPauses.Store(a.ref, pause)
	return pause, silent >= pause.after, nil
}

// raiseQuietAlert opens the account's warning. One its owner resolved since the
// newest item came stays resolved: they have seen this silence.
func (ds *dataset) raiseQuietAlert(ctx context.Context, a quietAccount, after time.Duration) error {
	key := alertKeySyncQuiet + a.path()
	name := a.title
	if name == "" {
		name = a.path()
	}
	return ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		row, err := t.loadRow(eref{Kind: kindAlert, ID: alertID(key)}, false)
		if err != nil {
			return err
		}
		if row != nil && row.DeletedAt == nil && row.UpdatedAt.After(a.newest.Add(after)) {
			return nil
		}
		return t.raiseAlert(substrate.ActorSystem, alertRaise{
			key:     key,
			level:   alertLevelWarning,
			summary: fmt.Sprintf("%s has brought nothing new since %s", name, a.newest.Format(time.DateOnly)),
			detail: fmt.Sprintf("Nothing new for %d days is much longer than usual for this account. Its syncs may still end well: "+
				"check at the source that items are there and that this account may read them.",
				int(math.Round(after.Hours()/24))),
			about: []string{a.path()},
			count: 1,
		})
	})
}
