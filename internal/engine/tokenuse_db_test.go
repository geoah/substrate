package engine

// The owner's token list says when each token was last used, without an
// authentication ever reaching the changelog.

import (
	"context"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

func listedToken(t *testing.T, ds *dataset, id string) substrate.TokenInfo {
	t.Helper()
	tokens, err := ds.Tokens(context.Background())
	if err != nil {
		t.Fatalf("list the tokens: %v", err)
	}
	for _, info := range tokens {
		if info.ID == id {
			return info
		}
	}
	t.Fatalf("token %s is not listed", id)
	return substrate.TokenInfo{}
}

func TestATokensLastUseIsRecordedOutsideTheChangelog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t)
	tok, secret, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "laptop"})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if got := listedToken(t, ds, tok.ID); !got.NeverUsed || got.LastUsedAt != nil {
		t.Fatalf("a token just minted lists never used %v, last used %v: want never used", got.NeverUsed, got.LastUsedAt)
	}

	head := func() (seq int64) {
		t.Helper()
		if err := ds.db.QueryRowContext(ctx, `SELECT max(seq) FROM changelog`).Scan(&seq); err != nil {
			t.Fatal(err)
		}
		return seq
	}
	before, started := head(), time.Now()
	mustAuthenticate(t, ds, secret, "its first use")
	used := listedToken(t, ds, tok.ID)
	first := used.LastUsedAt
	if used.NeverUsed || first == nil || first.Before(started.Add(-time.Second)) || first.After(time.Now().Add(time.Second)) {
		t.Fatalf("last used %v, want about %v", first, started)
	}
	mustAuthenticate(t, ds, secret, "its second use")
	if again := listedToken(t, ds, tok.ID).LastUsedAt; !again.Equal(*first) {
		t.Fatalf("a second use the same day moved the last use from %v to %v", first, again)
	}
	if after := head(); after != before {
		t.Fatalf("authenticating moved the changelog from %d to %d", before, after)
	}

	// A process that has just started, over a stored use of each age.
	restart := func(age time.Duration) time.Time {
		t.Helper()
		at := nowUTC().Add(-age).Truncate(time.Microsecond)
		if _, err := ds.db.ExecContext(ctx, `UPDATE token_uses SET last_used_at = $2 WHERE token_id = $1`, tok.ID, at); err != nil {
			t.Fatal(err)
		}
		ds.svc.tokenUses.forget(tokenUseKey{ds.scope.Repository, tok.ID})
		return at
	}
	young := restart(23 * time.Hour)
	mustAuthenticate(t, ds, secret, "a use inside the day")
	if got := listedToken(t, ds, tok.ID).LastUsedAt; !got.Equal(young) {
		t.Fatalf("a use inside the day moved the last use from %v to %v", young, got)
	}
	// The process holds the stored use and not its own first look at it, so
	// the next write is due a day after the stored one.
	ds.noteTokenUse(ctx, tok.ID, young.Add(tokenUseEvery))
	if got := listedToken(t, ds, tok.ID).LastUsedAt; !got.Equal(young.Add(tokenUseEvery)) {
		t.Fatalf("a day after the stored use the last use is %v, want %v", got, young.Add(tokenUseEvery))
	}
	old := restart(25 * time.Hour)
	mustAuthenticate(t, ds, secret, "a use after a day")
	if got := listedToken(t, ds, tok.ID).LastUsedAt; !got.After(old.Add(tokenUseEvery)) {
		t.Fatalf("a use after a day left the last use at %v", got)
	}

	if _, err := ds.svc.RebuildRepository(ctx, ds.scope.Repository); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if got := listedToken(t, ds, tok.ID); got.LastUsedAt == nil || got.NeverUsed || !got.UsesRecordedFrom.Equal(*used.UsesRecordedFrom) {
		t.Fatalf("a rebuild left the use at %v, recorded from %v", got.LastUsedAt, got.UsesRecordedFrom)
	}
}

// A token this table never met is one that may have been used before anybody
// looked, and the list must not call it unused.
func TestATokenFromBeforeUsesWereRecordedIsNotListedAsNeverUsed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t)
	tok, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "old"})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if _, err := ds.db.ExecContext(ctx, `DELETE FROM token_uses`); err != nil {
		t.Fatal(err)
	}
	if got := listedToken(t, ds, tok.ID); got.NeverUsed {
		t.Fatal("a token with no row is listed as never used")
	}
	if err := ds.checkTokenUses(ctx); err != nil {
		t.Fatalf("the open's step: %v", err)
	}
	// The opening server's clock may be behind the one that minted the token,
	// which must not make the recording look as old as the token.
	if _, err := ds.db.ExecContext(ctx, `UPDATE token_uses SET recorded_from = $1`, tok.Created.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	got := listedToken(t, ds, tok.ID)
	if got.UsesRecordedFrom == nil || got.NeverUsed || got.LastUsedAt != nil {
		t.Fatalf("after the open it lists %v recorded from %v, created %v", got.LastUsedAt, got.UsesRecordedFrom, got.Created)
	}
	// A later token's mint settles the table and leaves this one's start.
	if _, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "new"}); err != nil {
		t.Fatalf("mint: %v", err)
	}
	if later := listedToken(t, ds, tok.ID); !later.UsesRecordedFrom.Equal(*got.UsesRecordedFrom) {
		t.Fatalf("a mint moved the start of another token's record from %v to %v", got.UsesRecordedFrom, later.UsesRecordedFrom)
	}
}

func TestARevokedTokenLeavesNoUseBehind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openCoreDataset(t)
	tok, secret, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "spent"})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	mustAuthenticate(t, ds, secret, "before the revoke")
	if err := ds.svc.RevokeToken(ctx, secret, ""); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	mustNotAuthenticate(t, ds, secret, "after the revoke")
	// A use that was on its way while the token ended.
	ds.svc.tokenUses.forget(tokenUseKey{ds.scope.Repository, tok.ID})
	ds.noteTokenUse(ctx, tok.ID, nowUTC())
	var rows int
	if err := ds.db.QueryRowContext(ctx, `SELECT count(*) FROM token_uses WHERE token_id = $1`, tok.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("a revoked token left %d rows", rows)
	}
}

// A use the database would not take is listed all the same, and written
// before the repository closes.
func TestAUseTheDatabaseRefusedIsNeverListedAsNone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open, closeSvc := reopenableWidgetDataset(t)
	ds := open()
	tok, secret, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "yearly"})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	// Reads pass this lock and writes wait for it, past the write's limit.
	lock, err := ds.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback() }()
	if _, err := lock.ExecContext(ctx, `LOCK TABLE token_uses IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	// Two requests together: the second does not wait for the first's write,
	// and what it did is a use from then on.
	first := make(chan error, 1)
	go func() {
		_, _, err := ds.svc.Authenticate(ctx, secret)
		first <- err
	}()
	claimed := time.Now().Add(10 * time.Second)
	for len(ds.svc.tokenUses.heldIn(ds.scope.Repository)) == 0 {
		if time.Now().After(claimed) {
			t.Fatal("the first request never claimed the token's use")
		}
		time.Sleep(time.Millisecond)
	}
	mustAuthenticate(t, ds, secret, "beside the first")
	if got := listedToken(t, ds, tok.ID); got.LastUsedAt == nil || got.NeverUsed {
		t.Fatalf("a use being written lists as never used %v, last used %v", got.NeverUsed, got.LastUsedAt)
	}
	if err := <-first; err != nil {
		t.Fatalf("authenticate while its use cannot be written: %v", err)
	}
	stored := func(ds *dataset) (uses int) {
		t.Helper()
		if err := ds.db.QueryRowContext(ctx, `SELECT count(last_used_at) FROM token_uses WHERE token_id = $1`, tok.ID).Scan(&uses); err != nil {
			t.Fatal(err)
		}
		return uses
	}
	if n := stored(ds); n != 0 {
		t.Fatal("the use was written: the test proves nothing")
	}
	held := listedToken(t, ds, tok.ID)
	if held.LastUsedAt == nil || held.NeverUsed {
		t.Fatalf("a use the database refused lists as never used %v, last used %v", held.NeverUsed, held.LastUsedAt)
	}
	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	closeSvc()
	ds = open()
	if got := listedToken(t, ds, tok.ID); got.LastUsedAt == nil || got.NeverUsed || stored(ds) != 1 {
		t.Fatalf("after a restart the token lists never used %v, last used %v", got.NeverUsed, got.LastUsedAt)
	}
}
