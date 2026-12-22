package engine

// A token minted on another's word stands on that token: once it is
// revoked, or its person signed out everywhere, a request it authenticated
// before mints nothing, whenever its mint reaches the transaction.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

func TestAMintStandsOnTheTokenThatAskedForIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := newRaceDataset(t)
	mint := func(ctx context.Context, label string) (substrate.TokenInfo, error) {
		info, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: label})
		return info, err
	}
	asker, err := mint(ctx, "asker")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	onAsker := substrate.WithPrincipal(ctx, asker.ID)
	if _, err := mint(onAsker, "while it stands"); err != nil {
		t.Fatalf("a mint on a standing token: %v", err)
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindToken, asker.ID, substrate.DeleteInput{}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := mint(onAsker, "after the revoke"); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("a mint on a revoked token = %v, want ErrAuth", err)
	}

	other, err := mint(ctx, "other")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if _, err := ds.endTokens(ctx, substrate.PersonOf(ctx, ds.scope.Repository), nil); err != nil {
		t.Fatalf("sign out everywhere: %v", err)
	}
	if _, err := mint(substrate.WithPrincipal(ctx, other.ID), "after the sign-out"); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("a mint on a token a sign-out ended = %v, want ErrAuth", err)
	}
}

// A full-access app's token cannot make access that outlives it: what it
// mints, for itself, for an assistant or for another app it approves, and
// what those mint in turn, carries its deadline and ends with its revoke. A
// person's own token, and what it mints, is untouched (decision 0344).
func TestWhatAnAppsTokenMintsEndsWithIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	ds := newRaceDataset(t)
	type made struct {
		substrate.TokenInfo
		secret string
	}
	mint := func(on string, in substrate.MintTokenInput) made {
		t.Helper()
		ctx := ctx
		if on != "" {
			ctx = substrate.WithPrincipal(ctx, on)
		}
		info, secret, err := ds.MintToken(ctx, in)
		if err != nil {
			t.Fatalf("mint %s: %v", in.Label, err)
		}
		return made{info, secret}
	}
	const client = "https://console.example.test/client.json"
	deadline := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
	sooner, later := deadline.Add(-24*time.Hour), deadline.Add(24*time.Hour)

	person := mint("", substrate.MintTokenInput{Label: "browser"})
	script := mint(person.ID, substrate.MintTokenInput{Label: "script"})
	// A caller names no parent: what a mint stands on says it.
	forged := mint(person.ID, substrate.MintTokenInput{Label: "forged", MintedUnder: script.ID})
	app := mint(person.ID, substrate.MintTokenInput{Label: "app", ClientID: client, ExpiresAt: &deadline})
	sameApp := mint(person.ID, substrate.MintTokenInput{Label: "app on a phone", ClientID: client})
	for _, tok := range []made{person, script, forged, app, sameApp} {
		if tok.MintedUnder != "" {
			t.Errorf("%s is minted under %s, want nothing", tok.Label, tok.MintedUnder)
		}
	}

	open := mint(app.ID, substrate.MintTokenInput{Label: "open-ended"})
	past := mint(app.ID, substrate.MintTokenInput{Label: "past the app", ExpiresAt: &later})
	short := mint(app.ID, substrate.MintTokenInput{Label: "short", ExpiresAt: &sooner})
	assistant := mint(app.ID, substrate.MintTokenInput{Label: "assistant", Scopes: []string{"mcp"}})
	second := mint(app.ID, substrate.MintTokenInput{Label: "second app", ClientID: "https://other.example.test/client.json"})
	nested := mint(open.ID, substrate.MintTokenInput{Label: "nested", ExpiresAt: &later})
	under := map[string]made{app.ID: open, open.ID: nested}
	for parent, tok := range under {
		if tok.MintedUnder != parent {
			t.Errorf("%s is minted under %q, want %q", tok.Label, tok.MintedUnder, parent)
		}
	}
	for _, tok := range []made{open, past, assistant, second, nested} {
		if tok.ExpiresAt == nil || !tok.ExpiresAt.Equal(deadline) {
			t.Errorf("%s expires at %v, want the app's %v", tok.Label, tok.ExpiresAt, deadline)
		}
	}
	if short.ExpiresAt == nil || !short.ExpiresAt.Equal(sooner) {
		t.Errorf("a sooner expiry became %v, want %v", short.ExpiresAt, sooner)
	}

	// It reads as the app's wherever a person's own sign-in is asked for,
	// from the record and from the bearer alike.
	for _, tok := range []made{open, nested, second} {
		if ds.personalControl(substrate.WithPrincipal(ctx, tok.ID), ds.db, substrate.ActorPerson) {
			t.Errorf("%s has the person's own control", tok.Label)
		}
		_, read, err := ds.svc.Authenticate(ctx, tok.secret)
		if err != nil || read.MintedUnder != tok.MintedUnder || !read.AppHeld() {
			t.Errorf("%s authenticates as %+v (%v), want it held by an app", tok.Label, read, err)
		}
	}
	if !ds.personalControl(substrate.WithPrincipal(ctx, script.ID), ds.db, substrate.ActorPerson) {
		t.Error("a script's token minted by the person lost their control")
	}

	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindToken, app.ID, substrate.DeleteInput{}); err != nil {
		t.Fatalf("revoke the app: %v", err)
	}
	for _, tok := range []made{app, open, past, short, assistant, second, nested} {
		if _, _, err := ds.svc.Authenticate(ctx, tok.secret); !errors.Is(err, substrate.ErrAuth) {
			t.Errorf("%s after the app's revoke = %v, want ErrAuth", tok.Label, err)
		}
		if _, err := ds.appGrants(ctx, ds.db, []string{tok.ID}); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("work started by %s after the revoke = %v, want ErrForbidden", tok.Label, err)
		}
	}
	for _, tok := range []made{person, script, forged, sameApp} {
		if _, _, err := ds.svc.Authenticate(ctx, tok.secret); err != nil {
			t.Errorf("%s ended with an app it does not stand on: %v", tok.Label, err)
		}
	}
	if live, err := ds.Tokens(ctx); err != nil || len(live) != 4 {
		t.Errorf("%d tokens live after the revoke (%v), want 4", len(live), err)
	}
}
