package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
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
	// tokenUseRetry is how long a use that could not be written waits for the
	// next try.
	tokenUseRetry = time.Minute
	// tokenUseRound bounds one round of tries, which a shutdown waits out.
	tokenUseRound = 5 * time.Second
	// tokenUsesMax bounds the noted uses held in memory; past it they start
	// again, which costs each token one read.
	tokenUsesMax = 4096
)

// tokenUses remembers the last use token_uses holds of each token, so a
// request on a token whose use is noted costs no query.
type tokenUses struct {
	mu    sync.Mutex
	noted map[tokenUseKey]time.Time
	// held are the uses the table does not have yet, being written or
	// refused. The token list reads them over the table, so a use it lacks is
	// never listed as none, and one pass a repository writes the refused ones
	// (writeHeldTokenUses).
	held map[tokenUseKey]time.Time
}

type tokenUseKey struct{ repository, token string }

// claim answers whether a use at now is to be written, and takes it: of the
// requests that arrive together, one writes. The use is held until it is
// written, so what the others did is not listed as no use meanwhile.
func (u *tokenUses) claim(key tokenUseKey, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if at, ok := u.noted[key]; ok && now.Sub(at) < tokenUseEvery {
		return false
	}
	if u.noted == nil || len(u.noted) >= tokenUsesMax {
		u.noted = map[tokenUseKey]time.Time{}
	}
	if u.held == nil {
		u.held = map[tokenUseKey]time.Time{}
	}
	u.noted[key], u.held[key] = now, now
	return true
}

// wrote says the table holds a use of the token at at.
func (u *tokenUses) wrote(key tokenUseKey, at time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.noted[key] = at
	delete(u.held, key)
}

// heldIn answers the uses held for a repository's tokens.
func (u *tokenUses) heldIn(repository string) map[tokenUseKey]time.Time {
	u.mu.Lock()
	defer u.mu.Unlock()
	held := map[tokenUseKey]time.Time{}
	for key, at := range u.held {
		if key.repository == repository {
			held[key] = at
		}
	}
	return held
}

func (u *tokenUses) forget(key tokenUseKey) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.noted, key)
}

// noteTokenUse records that the token authenticated a request at now, at most
// once in tokenUseEvery. It never fails the request: a use that could not be
// written is held and written later.
func (ds *dataset) noteTokenUse(ctx context.Context, token string, now time.Time) {
	uses, key := &ds.svc.tokenUses, tokenUseKey{ds.scope.Repository, token}
	if !uses.claim(key, now) {
		return
	}
	// The client going away does not unmake the use.
	ctx = context.WithoutCancel(ctx)
	if err := ds.storeTokenUse(ctx, key, now); err != nil {
		slog.WarnContext(ctx, "substrate: a token's use was not recorded, and is tried again",
			"repository", key.repository, "token", token, "error", err)
		ds.tokenUsePass.start(ds, "token uses", ds.writeHeldTokenUses)
	}
}

// writeHeldTokenUses writes the repository's held uses once the database
// takes them. The dataset closing is its last try, made before the pool goes.
func (ds *dataset) writeHeldTokenUses(ctx context.Context) {
	uses := &ds.svc.tokenUses
	for {
		select {
		case <-ctx.Done():
		case <-time.After(tokenUseRetry):
		}
		stopping := ctx.Err() != nil
		// One token's locked row does not hold up the others.
		round, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenUseRound)
		var refused []error
		for key, at := range uses.heldIn(ds.scope.Repository) {
			if err := ds.storeTokenUse(round, key, at); err != nil {
				refused = append(refused, fmt.Errorf("token %s: %w", key.token, err))
			}
		}
		cancel()
		if len(refused) == 0 {
			return
		}
		if stopping {
			ds.svc.log.Error("substrate: tokens' uses were lost: the database did not take them before the repository closed",
				"repository", ds.scope.Repository, "error", errors.Join(refused...))
			return
		}
	}
}

// storeTokenUse is writeTokenUse under its time limit, its answer noted.
func (ds *dataset) storeTokenUse(ctx context.Context, key tokenUseKey, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, tokenUseTimeout)
	defer cancel()
	at, err := ds.writeTokenUse(ctx, key.token, now)
	if err != nil {
		return err
	}
	ds.svc.tokenUses.wrote(key, at)
	return nil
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

// beginTokenUse gives a token its row in the transaction that mints it. The
// row says so itself (since_mint), and "never used" is read from that alone: a
// clock set back between two servers could make any other row look as old as
// its token.
func (t *txn) beginTokenUse(token string) error {
	if _, err := t.exec(`
		INSERT INTO token_uses (token_id, recorded_from, since_mint) VALUES ($1, $2, true)
		ON CONFLICT DO NOTHING`, token, nowUTC()); err != nil {
		return fmt.Errorf("begin recording the token's use: %w", err)
	}
	return nil
}

// settleTokenUses gives live tokens a row, recorded from now, and takes out
// those of tokens that ended: of the tokens named, or of every one where ids
// is nil. now is the wall clock and never a transaction's, which a replay sets
// to its entries' times.
func settleTokenUses(ctx context.Context, x dbx, ids []string, now time.Time) error {
	if _, err := x.ExecContext(ctx, `
		DELETE FROM token_uses u WHERE ($2::text[] IS NULL OR u.token_id = ANY($2)) AND NOT EXISTS (
			SELECT 1 FROM records r WHERE r.kind = $1 AND r.id = u.token_id AND r.deleted_at IS NULL)`,
		kindToken, ids); err != nil {
		return fmt.Errorf("take out the uses of ended tokens: %w", err)
	}
	if _, err := x.ExecContext(ctx, `
		INSERT INTO token_uses (token_id, recorded_from)
		SELECT r.id, $3 FROM records r
		WHERE r.kind = $1 AND r.deleted_at IS NULL AND ($2::text[] IS NULL OR r.id = ANY($2))
		ON CONFLICT DO NOTHING`, kindToken, ids, now); err != nil {
		return fmt.Errorf("begin recording the uses of tokens: %w", err)
	}
	return nil
}

// settleTokenUses is the end of a transaction that moved a token.
func (t *txn) settleTokenUses() error {
	if len(t.tokensMoved) == 0 {
		return nil
	}
	return settleTokenUses(t.ctx, t.tx, slices.Sorted(maps.Keys(t.tokensMoved)), nowUTC())
}

// checkTokenUses settles every token at the open: the ones this table never
// met were minted before it, or came with a restore.
func (ds *dataset) checkTokenUses(ctx context.Context) error {
	return settleTokenUses(ctx, ds.db, nil, nowUTC())
}
