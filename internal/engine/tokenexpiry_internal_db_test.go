package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

// No token write is needed at rollout. Reopen the database first with a
// limit, then without one, then with a limit shorter than every token's age.
func TestTokenMaxAgeAppliesToExistingTokens(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dsn, root, name := MigratedDSN(t), t.TempDir(), testdb.Repository(t)
	var svc substrate.Service
	openAt := func(age time.Duration) {
		t.Helper()
		if svc != nil {
			if err := svc.Close(); err != nil {
				t.Fatal(err)
			}
		}
		next, err := OpenForTest(t, ctx, dsn, WithDataRoot(root), WithTokenMaxAge(age))
		if err != nil {
			t.Fatal(err)
		}
		svc = next
	}
	openAt(0)
	t.Cleanup(func() { _ = svc.Close() })
	reg, err := svc.Register(ctx, substrate.RegisterInput{Identity: name, Password: peoplePassword, SkipTOTP: true})
	if err != nil || reg.Token.ExpiresAt != nil {
		t.Fatalf("registration with no limit: expiry %v, error %v", reg.Token.ExpiresAt, err)
	}
	ds, _, err := svc.Authenticate(ctx, reg.Secret)
	if err != nil {
		t.Fatal(err)
	}
	late := reg.Token.Created.Add(24 * time.Hour)
	app, appSecret, err := ds.MintToken(substrate.WithPrincipal(ctx, reg.Token.ID), substrate.MintTokenInput{
		Label: "notes", ClientID: "https://notes.example.com/client.json", ExpiresAt: &late,
		AppPackages: map[string]int64{"notes.example.com/notes": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, independent, err := ds.MintToken(substrate.WithPrincipal(ctx, reg.Token.ID), substrate.MintTokenInput{Label: "independent"})
	if err != nil {
		t.Fatal(err)
	}
	if _, got, err := svc.Authenticate(ctx, independent); err != nil || got.ExpiresAt != nil {
		t.Fatalf("without a policy a sign-in's mint has its own lifetime: %v, %v", got.ExpiresAt, err)
	}

	const age = time.Hour
	openAt(age)
	want := reg.Token.Created.Add(age)
	for range 2 {
		var got substrate.TokenInfo
		ds, got, err = svc.Authenticate(ctx, reg.Secret)
		if err != nil || got.ExpiresAt == nil || !got.ExpiresAt.Equal(want) {
			t.Fatalf("effective deadline %v, want %v, error %v", got.ExpiresAt, want, err)
		}
	}
	tokens, err := ds.Tokens(ctx)
	if err != nil || len(tokens) != 3 {
		t.Fatalf("listed %d tokens, error %v", len(tokens), err)
	}
	for _, tok := range tokens {
		if tok.ExpiresAt == nil || !tok.ExpiresAt.Equal(tok.Created.Add(age)) {
			t.Fatalf("%s: expiry %v, want %v", tok.Label, tok.ExpiresAt, tok.Created.Add(age))
		}
	}
	parent := substrate.WithPrincipal(ctx, reg.Token.ID)
	child, secret, err := ds.MintToken(parent, substrate.MintTokenInput{Label: "bounded"})
	if err != nil || child.ExpiresAt == nil || !child.ExpiresAt.Equal(want) {
		t.Fatalf("inherited deadline %v, want %v, error %v", child.ExpiresAt, want, err)
	}
	openAt(0)
	if _, got, err := svc.Authenticate(ctx, secret); err != nil || got.ExpiresAt == nil || !got.ExpiresAt.Equal(want) {
		t.Fatalf("stored deadline %v, want %v, error %v", got.ExpiresAt, want, err)
	}

	openAt(time.Nanosecond)
	for _, bearer := range []string{reg.Secret, appSecret, independent, secret} {
		if _, _, err := svc.Authenticate(ctx, bearer); !errors.Is(err, substrate.ErrAuth) {
			t.Fatalf("existing token past maximum age: %v", err)
		}
	}
	ds, err = svc.Dataset(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ds.MintToken(parent, substrate.MintTokenInput{Label: "late"}); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("mint on a sign-in past its maximum age: %v", err)
	}
	d := ds.(*dataset)
	for _, id := range []string{reg.Token.ID, app.ID} {
		wantWorkRefused(t, d, id)
	}
	if err := d.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		if err := tx.requireAddonConsent(app.ID); !errors.Is(err, substrate.ErrForbidden) {
			t.Errorf("expired consent: %v", err)
		}
		return tx.checkPublishedHolders("notes.example.com/notes", 2)
	}); err != nil {
		t.Fatalf("expired app still holds an upgrade: %v", err)
	}
}

func wantWorkRefused(t *testing.T, ds *dataset, id string) {
	t.Helper()
	ctx := withRunHolders(t.Context(), nil, id)
	if _, err := ds.runReads(ctx); !errors.Is(err, substrate.ErrNotPermitted) {
		t.Fatalf("held read: %v", err)
	}
	if err := ds.verifyScheduledHolders(ctx, (holders{tokens: []string{id}}).value()); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("scheduled work: %v", err)
	}
	client := tokenCheckedClient{ds: ds}
	if _, err := client.Complete(ctx, llm.Request{}, nil); !errors.Is(err, substrate.ErrNotPermitted) {
		t.Fatalf("model call: %v", err)
	}
}

func TestTokenMaxAgeIsOptInForAnExistingSchedule(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	ds := newRaceDataset(t)
	past := nowUTC().Add(-time.Hour)
	tok, secret, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "scheduled", ExpiresAt: &past})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ds.svc.Authenticate(ctx, secret); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("expired bearer: %v", err)
	}
	held := (holders{tokens: []string{tok.ID}}).value()
	if err := ds.verifyScheduledHolders(ctx, held); err != nil {
		t.Fatalf("pre-existing schedule without server policy: %v", err)
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindToken, tok.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if err := ds.verifyScheduledHolders(ctx, held); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("revoked schedule without server policy: %v", err)
	}
}

func TestTokenMaxAgeStopsCachedAndDeferredAccess(t *testing.T) {
	t.Parallel()
	ds := newRaceDataset(t, WithTokenMaxAge(time.Hour))
	ctx := context.Background()
	tok, secret, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "session"})
	if err != nil {
		t.Fatal(err)
	}
	held := withRunHolders(ctx, nil, tok.ID)
	if err := ds.checkRunTokens(held); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ds.svc.Authenticate(ctx, secret); err != nil {
		t.Fatal(err)
	}
	if err := ds.svc.RevokeToken(ctx, secret, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ds.svc.Authenticate(ctx, secret); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("revoked sign-in: %v", err)
	}
	wantWorkRefused(t, ds, tok.ID)
}

// The first model request is already in flight when this sign-in ends.
// Its tool call must not start a second request under that sign-in.
func TestTokenMaxAgeStopsTheNextModelTurnAfterRevocation(t *testing.T) {
	t.Parallel()
	ds, fake, _ := restartableAgentDataset(t, WithTokenMaxAge(time.Hour))
	tok, secret, err := ds.MintToken(t.Context(), substrate.MintTokenInput{Label: "session"})
	if err != nil {
		t.Fatal(err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	fake.script("recall",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"t-prefix"}`}}, arrived: arrived, release: release},
		fakeTurn{content: "done"},
	)
	ctx := substrate.WithPrincipal(t.Context(), tok.ID)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/recaller", substrate.ChatInput{Message: "go"}, nil)
	}()
	select {
	case <-arrived:
	case <-done:
		t.Fatal("the turn ended before reaching the model")
	case <-time.After(30 * time.Second):
		close(release)
		t.Fatal("the first model request did not arrive")
	}
	err = ds.svc.RevokeToken(ctx, secret, "")
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if got := len(fake.requestsOf("recall")); got != 1 {
		t.Fatalf("model requests across revocation: %d, want 1", got)
	}
}
