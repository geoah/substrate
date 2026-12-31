package engine

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	// tokenUseEvery is how old a token's noted use must be before another is
	// written: a day tells a token in use from one left behind, and it keeps
	// a busy token at one small write a day.
	tokenUseEvery = 24 * time.Hour
	// tokenUseTimeout bounds what noting a use may add to a request.
	tokenUseTimeout = 2 * time.Second
	// tokenUsesMax bounds the noted uses held in memory; past it they start
	// again, which costs each token one read.
	tokenUsesMax = 4096
)

// tokenUses remembers the last use token_uses holds of each token, so a
// request on a token whose use is noted costs no query.
type tokenUses struct {
	mu    sync.Mutex
	noted map[tokenUseKey]time.Time
}

type tokenUseKey struct{ repository, token string }

// claim answers whether a use at now is to be written, and takes it: of the
// requests that arrive together, one writes.
func (u *tokenUses) claim(key tokenUseKey, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if at, ok := u.noted[key]; ok && now.Sub(at) < tokenUseEvery {
		return false
	}
	if u.noted == nil || len(u.noted) >= tokenUsesMax {
		u.noted = map[tokenUseKey]time.Time{}
	}
	u.noted[key] = now
	return true
}

func (u *tokenUses) set(key tokenUseKey, at time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.noted[key] = at
}

func (u *tokenUses) forget(key tokenUseKey) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.noted, key)
}

// noteTokenUse records that the token authenticated a request at now, at most
// once in tokenUseEvery. It never fails the request: a use that could not be
// written is logged, and the token's next request tries again.
func (ds *dataset) noteTokenUse(ctx context.Context, token string, now time.Time) {
	uses, key := &ds.svc.tokenUses, tokenUseKey{ds.scope.Repository, token}
	if !uses.claim(key, now) {
		return
	}
	// The client going away does not unmake the use.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenUseTimeout)
	defer cancel()
	at, err := ds.writeTokenUse(ctx, token, now)
	if err != nil {
		uses.forget(key)
		slog.WarnContext(ctx, "substrate: a token's use was not recorded",
			"repository", ds.scope.Repository, "token", token, "error", err)
		return
	}
	uses.set(key, at)
}

// writeTokenUse moves the token's last use to now where the stored one is
// tokenUseEvery old, and answers the use stored after it. A process that has
// just started learns the stored one here: held as now instead, the next
// write would come up to a day late.
//
// It only updates. The row comes with the mint and goes with the token
// (beginTokenUse, settleTokenUses), so a use noted while its token is revoked
// leaves nothing behind.
func (ds *dataset) writeTokenUse(ctx context.Context, token string, now time.Time) (time.Time, error) {
	res, err := ds.db.ExecContext(ctx, `
		UPDATE token_uses SET last_used_at = $2
		WHERE token_id = $1 AND (last_used_at IS NULL OR last_used_at <= $3)`,
		token, now, now.Add(-tokenUseEvery))
	if err != nil {
		return time.Time{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return now, err
	}
	var stored sql.NullTime
	err = ds.db.QueryRowContext(ctx, `SELECT max(last_used_at) FROM token_uses WHERE token_id = $1`, token).Scan(&stored)
	if err != nil || !stored.Valid {
		return now, err
	}
	return stored.Time, nil
}

// beginTokenUse gives a token its row in the transaction that mints it,
// recorded from its very creation: a token whose row begins no later than it
// does, and holds no use, was never used.
func (t *txn) beginTokenUse(token string, created time.Time) error {
	if _, err := t.exec(`INSERT INTO token_uses (token_id, recorded_from) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		token, created); err != nil {
		return fmt.Errorf("begin recording the token's use: %w", err)
	}
	return nil
}

// settleTokenUses gives every live token a row, recorded from now, and takes
// out those of tokens that ended. It runs at the open, for the tokens this
// table never met (minted before it, or restored), and at the end of every
// transaction that moved a token. now is the wall clock and never a
// transaction's, which a replay sets to its entries' times.
func settleTokenUses(ctx context.Context, x dbx, now time.Time) error {
	if _, err := x.ExecContext(ctx, `
		DELETE FROM token_uses u WHERE NOT EXISTS (
			SELECT 1 FROM records r WHERE r.kind = $1 AND r.id = u.token_id AND r.deleted_at IS NULL)`, kindToken); err != nil {
		return fmt.Errorf("take out the uses of ended tokens: %w", err)
	}
	if _, err := x.ExecContext(ctx, `
		INSERT INTO token_uses (token_id, recorded_from)
		SELECT r.id, $2 FROM records r WHERE r.kind = $1 AND r.deleted_at IS NULL
		ON CONFLICT DO NOTHING`, kindToken, now); err != nil {
		return fmt.Errorf("begin recording the uses of tokens: %w", err)
	}
	return nil
}

// settleTokenUses is the end of a transaction that moved a token.
func (t *txn) settleTokenUses() error {
	if !t.tokensMoved {
		return nil
	}
	return settleTokenUses(t.ctx, t.tx, nowUTC())
}

// checkTokenUses is settleTokenUses at the open.
func (ds *dataset) checkTokenUses(ctx context.Context) error {
	return settleTokenUses(ctx, ds.db, nowUTC())
}
