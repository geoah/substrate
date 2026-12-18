package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// Timestamped fires use an id derived from the repository, trigger and
// decoded MAC. The spool index can recover it from a filename alone, even
// before the first drain after a restart. Neither the MAC nor a credential
// is stored in the name or the idempotency table.
const signedWebhookPrefix = webhookFirePrefix + "s-"

// claimSignedWebhook returns true for a repeat. The single repository
// writer reserves the id before consulting Postgres. Check the spool first:
// its file disappears only after the drain commits the idempotency row, so
// no handoff can leave a duplicate looking in two empty places.
func (ds *dataset) claimSignedWebhook(ctx context.Context, fid string, at time.Time) (bool, error) {
	sp := &ds.spool
	sp.mu.Lock()
	if err := ds.loadSpoolLocked(); err != nil {
		sp.mu.Unlock()
		return false, err
	}
	if stored, ok := sp.signed[fid]; ok {
		sp.mu.Unlock()
		if !stored {
			return false, errWebhookReplayInFlight
		}
		return true, nil
	}
	sp.signed[fid] = false
	sp.mu.Unlock()

	row, err := idempotencyRead(ctx, ds.db, idemWebhook, fid, at)
	if err != nil || row != nil {
		ds.releaseSignedWebhook(fid)
	}
	if err != nil {
		return false, fmt.Errorf("%w: could not check the webhook receipt", substrate.ErrUnavailable)
	}
	return row != nil, nil
}

func (ds *dataset) releaseSignedWebhook(fid string) {
	ds.spool.mu.Lock()
	delete(ds.spool.signed, fid)
	ds.spool.mu.Unlock()
}

// Even a timestamp an hour ahead of receipt, followed by an edit widening
// maxSkew to its ceiling, is stale after two hours. The skew check includes
// the last instant, while the idempotency table excludes its expiry.
func (t *txn) rememberSignedWebhook(fid string, at time.Time) error {
	res, err := t.exec(`
		INSERT INTO idempotency_keys (operation, key, fingerprint, owner, settled_at, expires_at)
		VALUES ($1, $2, $2, $2, $3, $4)
		ON CONFLICT (repository, operation, key) DO UPDATE
		   SET settled_at = EXCLUDED.settled_at, expires_at = EXCLUDED.expires_at
		 WHERE idempotency_keys.expires_at <= $3`,
		string(idemWebhook), fid, at, at.Add(2*maxWebhookMaxSkew+time.Microsecond))
	if err != nil {
		return fmt.Errorf("record the webhook receipt: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errWebhookRecorded
	}
	return nil
}
