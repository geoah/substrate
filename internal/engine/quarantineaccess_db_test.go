package engine_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The CLI opens as the sole writer, with no shipped vocabulary upgrade.
func recoveryOperator(t *testing.T, dsn, root string, extra ...engine.Option) engine.Operator {
	t.Helper()
	opts := []engine.Option{
		engine.WithDataRoot(root), engine.WithCredentialKey(engine.TestCredentialKey),
		engine.WithRegistry(vocabulary.NewRegistry()), engine.WithTestTOTPClock(engine.ClockOf(t).Now),
	}
	op, err := engine.OpenOperator(context.Background(), dsn, append(opts, extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = op.Close() })
	return op
}

func TestRecoveryQuarantine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, _ := newService(t, engine.WithArchiveInterval(time.Hour))
	ada, adaToken, oldToken := registerUser(t, svc, "ada.example.com")
	bo, boToken, deletedToken := registerUser(t, svc, "bo.example.com")
	if err := svc.(engine.Operator).AddPerson(ctx, bo.repository, ada.repository, scope.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	ds := mustDataset(t, svc, ada.repository)
	_, grant, err := ds.MintToken(ctx, substrate.MintTokenInput{
		Label: "notes", Identity: boToken.Identity, ClientID: "https://notes.example.com/client.json",
		Scopes: []string{"read:substrate.reamde.dev/core/contact"},
	})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, repo := range []substrate.Dataset{ds, mustDataset(t, svc, bo.repository)} {
		mustArchivePass(t, repo)
		copyArchive(t, engine.DataRootOf(svc), root, repositoryIDOf(t, repo))
	}
	before := ada.password
	if err := svc.RevokeToken(ctx, oldToken, ""); err != nil {
		t.Fatal(err)
	}
	changePassword(t, svc, ada, "ada's password after the backup")
	if err := svc.DeleteRepository(ctx, substrate.LoginInput{
		Identity: bo.repository, Repository: bo.repository, Password: bo.password, TOTPCode: bo.code(t),
	}); err != nil {
		t.Fatal(err)
	}
	_ = svc.Close()

	dsn := engine.MigratedDSN(t)
	op := recoveryOperator(t, dsn, root)
	report, err := op.QuarantineAccess(ctx)
	if err != nil || report != (engine.QuarantineReport{Repositories: 2, Identities: 2, Tokens: 3}) {
		t.Fatalf("quarantine: %+v, %v", report, err)
	}
	if _, err := op.RebuildRepository(ctx, ada.repository); err != nil {
		t.Fatal(err)
	}
	_ = op.Close()

	restored := mustReopen(t, dsn, root)
	checkTokens := func() {
		t.Helper()
		for what, secret := range map[string]string{"sign-in": oldToken, "app": grant, "deleted repository": deletedToken} {
			if _, _, err := restored.Authenticate(ctx, secret); !errors.Is(err, substrate.ErrAuth) {
				t.Fatalf("%s token: %v, want refused", what, err)
			}
		}
	}
	checkTokens()
	if _, err := signIn(t, restored, ada, ada.repository, before); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("backup factors: %v, want refused", err)
	}
	if _, err := signIn(t, restored, bo, bo.repository, bo.password); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("unverified person: %v, want refused", err)
	}
	// Independently verify and reset just one person, leaving the other
	// quarantined even in the repository they both belonged to.
	const fresh = "ada's new recovery password"
	enrollment, err := restored.(engine.Operator).ResetUser(ctx, ada.repository, fresh, "")
	if err != nil {
		t.Fatal(err)
	}
	ada.seed, ada.step = enrollment.Secret, 0
	minted, err := signIn(t, restored, ada, ada.repository, fresh)
	if err != nil || minted.Token.Identity != adaToken.Identity {
		t.Fatalf("sign-in after reset: identity %q, %v", minted.Token.Identity, err)
	}
	if _, _, err := restored.Authenticate(ctx, minted.Secret); err != nil {
		t.Fatalf("new token: %v", err)
	}
	checkTokens()
	if _, err := signIn(t, restored, bo, ada.repository, bo.password); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("the other person's factors after reset: %v, want refused", err)
	}
}

func TestRecoveryQuarantineRequiresEveryRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, dsn := newService(t)
	_, _, token := registerUser(t, svc, "ada.example.com")
	registerUser(t, svc, "bo.example.com")
	bo := repositoryIDByName(t, svc, "bo.example.com")
	root := engine.DataRootOf(svc)
	_ = svc.Close()

	op := recoveryOperator(t, dsn, root, engine.WithArchive(unreachableStore{}))
	if _, err := op.QuarantineAccess(ctx); !errors.Is(err, engine.ErrArchiveUnlisted) {
		t.Fatalf("quarantine without an archive listing: %v", err)
	}
	_ = op.Close()
	op = recoveryOperator(t, dsn, root, engine.WithTestPeopleFault(func(id string) error {
		if id == bo {
			return errors.New("cannot read this repository's people")
		}
		return nil
	}))
	if _, err := op.QuarantineAccess(ctx); !errors.Is(err, substrate.ErrSetAside) {
		t.Fatalf("quarantine with one repository set aside: %v", err)
	}
	if _, _, err := op.Authenticate(ctx, token); err != nil {
		t.Fatalf("preflight changed a token: %v", err)
	}
	_ = op.Close()
	op = recoveryOperator(t, dsn, root)
	if report, err := op.QuarantineAccess(ctx); err != nil || report.Tokens != 2 || report.Identities != 2 {
		t.Fatalf("quarantine over existing database: %+v, %v", report, err)
	}
	if report, err := op.QuarantineAccess(ctx); err != nil || report.Tokens != 0 || report.Identities != 2 {
		t.Fatalf("repeat quarantine: %+v, %v", report, err)
	}
}

func TestRecoveryQuarantineLeavesProviderAccountsForReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// Only the account and its client are needed. The drill must also run
	// on a recovery host with no function sandbox.
	provider := newFakeProvider(t)
	svc, ds := newOAuthDataset(t, engine.WithOAuth("test-state-key", "https://example.com/callback", provider.ts.Client()))
	docs := mbDocs(nil, mbConfigTypeDoc(), mbAccountTypeDoc())
	mbPointOAuthAt(docs, provider.ts.URL)
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, docs); err != nil {
		t.Fatal(err)
	}
	mustPut(t, ds, owner, substrate.PutInput{Kind: mbConfigType, Properties: provider.configProps()})
	account := mustPut(t, ds, owner, substrate.PutInput{
		Kind: mbAccountType, Properties: map[string]any{"address": "mail@example.com", "enabledMail": true},
	})
	connectOAuthAccount(t, svc, ds, account)
	mustArchivePass(t, ds)
	root := t.TempDir()
	id := repositoryIDOf(t, ds)
	copyArchive(t, engine.DataRootOf(svc), root, id)
	if _, err := ds.Delete(ctx, owner, account.Kind, account.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if n, err := ds.ProcessOAuthFinalizers(ctx); err != nil || n != 1 {
		t.Fatalf("disconnect: %d, %v", n, err)
	}
	_ = svc.Close()

	op := recoveryOperator(t, engine.MigratedDSN(t), root)
	if _, err := op.QuarantineAccess(ctx); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, mustDataset(t, op, id), account.Kind, account.ID)
	if got.Properties["tokenStatus"] != "connected" || got.Properties["tokenRef"] != "<redacted>" {
		t.Fatal("quarantine changed the provider account")
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.revoked) != 1 || provider.exchanges != 1 || provider.refreshCalls != 0 {
		t.Fatalf("unexpected provider work: %d revocations, %d exchanges, %d refreshes", len(provider.revoked), provider.exchanges, provider.refreshCalls)
	}
}
