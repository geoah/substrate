package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

// The stronger minimum applies only when setting a password. Seed a
// shorter password under the old minimum and keep its session across boot.
func TestPasswordOnlyMinimumPreservesExistingSignIns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, dsn := newService(t, engine.WithInsecureDisableTOTP())
	name := testdb.Repository(t)
	const password = "an-eight"
	old, err := svc.Register(ctx, substrate.RegisterInput{Identity: name, Password: password, SkipTOTP: true})
	if err != nil {
		t.Fatal(err)
	}
	root := engine.DataRootOf(svc)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc = mustReopen(t, dsn, root)
	if _, token, err := svc.Authenticate(ctx, old.Secret); err != nil || token.Identity != old.Token.Identity {
		t.Fatalf("existing session: %v", err)
	}
	if _, err := svc.Login(ctx, substrate.LoginInput{Identity: name, Password: password}); err != nil {
		t.Fatalf("existing password: %v", err)
	}
}

func TestRequiredTOTPMigrationAndRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, dsn := newService(t)
	name := testdb.Repository(t)
	old, err := svc.Register(ctx, substrate.RegisterInput{Identity: name, Password: testPassword, SkipTOTP: true})
	if err != nil {
		t.Fatal(err)
	}
	already, _, legacy := registerUser(t, svc, "enrolled.example.com")
	root := engine.DataRootOf(svc)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc = reopenWith(t, dsn, root, engine.WithRequiredTOTP())
	refused := func(secret string) {
		t.Helper()
		if _, _, err := svc.Authenticate(ctx, secret); !errors.Is(err, substrate.ErrAuth) {
			t.Fatalf("expected an authentication refusal, got %v", err)
		}
	}
	refused(old.Secret)
	refused(legacy)
	signIn := substrate.LoginInput{Identity: name, Password: testPassword}
	if _, err := svc.Login(ctx, signIn); !errors.Is(err, substrate.ErrAuth) || errors.Is(err, substrate.ErrTOTPRequired) {
		t.Fatalf("password-only login after migration: %v", err)
	}
	if _, err := svc.BeginTOTPReenrollment(ctx, signIn); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("password-only enrollment after migration: %v", err)
	}
	if _, err := svc.ChangePassword(ctx, signIn, "a-long-enough-new-password"); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("password-only credential change: %v", err)
	}
	if _, err := svc.Login(ctx, substrate.LoginInput{Identity: already.repository, Password: testPassword, TOTPCode: already.code(t)}); err != nil {
		t.Fatalf("existing enrollment: %v", err)
	}

	// The reset uses the operator's own connection, with no HTTP policy or
	// access to the server's token cache.
	op := reopenWith(t, dsn, root, engine.WithDirectoryReadOnly()).(engine.Operator)
	signIn.Password = "a-reset-by-the-operator"
	reset, err := op.ResetUser(ctx, name, signIn.Password, "")
	if err != nil {
		t.Fatal(err)
	}
	refused(old.Secret)
	if _, err := svc.Login(ctx, signIn); !errors.Is(err, substrate.ErrTOTPRequired) {
		t.Fatalf("password alone after recovery: %v", err)
	}
	user := authUser{seed: reset.Secret}
	signIn.TOTPCode = user.code(t)
	fresh, err := svc.Login(ctx, signIn)
	if err != nil {
		t.Fatal(err)
	}
	ds, _, err := svc.Authenticate(ctx, fresh.Secret)
	if err != nil {
		t.Fatal(err)
	}
	mint := func(parent string) (string, error) {
		_, secret, err := ds.MintToken(substrate.WithPrincipal(ctx, parent), substrate.MintTokenInput{Label: "script"})
		return secret, err
	}
	if _, err := mint(old.Token.ID); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("legacy approval minted an access token: %v", err)
	}
	child, err := mint(fresh.Token.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, child); err != nil {
		t.Fatal(err)
	}
	if _, err := op.ResetUser(ctx, name, "a-second-reset-by-the-operator", ""); err != nil {
		t.Fatal(err)
	}
	refused(fresh.Secret)
	refused(child)
	if _, err := mint(fresh.Token.ID); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("pre-reset approval minted an access token: %v", err)
	}
}

func TestRequiredTOTPReplacementKeepsTheFactor(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _ := newService(t, engine.WithRequiredTOTP())
	name := testdb.Repository(t)
	user, _, token := registerUser(t, svc, name)
	in := substrate.LoginInput{Identity: name, Password: testPassword, TOTPCode: user.code(t)}
	if err := svc.ReenrollTOTP(ctx, in, "", ""); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("empty replacement: %v", err)
	}
	seed, err := engine.NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	next := authUser{seed: seed}
	if err := svc.ReenrollTOTP(ctx, in, seed, next.code(t)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, token); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("token issued before replacement: %v", err)
	}
	in.TOTPCode = ""
	if _, err := svc.Login(ctx, in); !errors.Is(err, substrate.ErrTOTPRequired) {
		t.Fatalf("login lost the factor: %v", err)
	}
	in.TOTPCode = next.code(t)
	if _, err := svc.Login(ctx, in); err != nil {
		t.Fatal(err)
	}
}

func TestRequiredTOTPRegistrationSurvivesRestartUntilPasswordChange(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, dsn := newService(t, engine.WithRequiredTOTP())
	name := testdb.Repository(t)
	user, info, token := registerUser(t, svc, name)
	if err := svc.AcknowledgeRelease(ctx, info.Identity, "0.145.0"); err != nil {
		t.Fatal(err)
	}
	root := engine.DataRootOf(svc)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc = reopenWith(t, dsn, root, engine.WithRequiredTOTP())
	if _, _, err := svc.Authenticate(ctx, token); err != nil {
		t.Fatalf("registration token after restart: %v", err)
	}
	in := substrate.LoginInput{Identity: name, Password: testPassword, TOTPCode: user.code(t)}
	const next = "🦊🐻🐱🐶🐢🐬🐟🐨"
	if _, err := svc.ChangePassword(ctx, in, next); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, token); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("token issued before password change: %v", err)
	}
	waitStep(t)
	in.Password, in.TOTPCode = next, user.code(t)
	if _, err := svc.Login(ctx, in); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordOnlyMinimumAppliesToChanges(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _ := newService(t)
	name := testdb.Repository(t)
	short := "an-eight"
	if _, err := svc.Register(ctx, substrate.RegisterInput{Identity: name, Password: short, SkipTOTP: true}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("short password-only registration: %v", err)
	}
	if _, err := svc.Register(ctx, substrate.RegisterInput{Identity: name, Password: testPassword, SkipTOTP: true}); err != nil {
		t.Fatal(err)
	}
	in := substrate.LoginInput{Identity: name, Password: testPassword}
	if _, err := svc.ChangePassword(ctx, in, short); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("short password-only change: %v", err)
	}
	if _, err := svc.SignOutEverywhere(ctx, in, short); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("short password-only change with sign-out: %v", err)
	}
}

func TestAuthPoliciesPropagateToSuccessors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _ := newService(t, engine.WithRequiredTOTP(), engine.WithTokenMaxAge(time.Hour), engine.WithRequiredWebhookAuth(true))
	name := testdb.Repository(t)
	user, parent, secret := registerUser(t, svc, name)
	ds, _, err := svc.Authenticate(ctx, secret)
	if err != nil || parent.ExpiresAt == nil {
		t.Fatalf("bounded sign-in: %v, %v", parent.ExpiresAt, err)
	}
	approval := substrate.WithPrincipal(ctx, parent.ID)
	child, childSecret, err := ds.MintToken(approval, substrate.MintTokenInput{Label: "script"})
	if err != nil || child.ExpiresAt == nil || !child.ExpiresAt.Equal(*parent.ExpiresAt) {
		t.Fatalf("inherited deadline: %v, %v", child.ExpiresAt, err)
	}
	if _, _, err := svc.Authenticate(ctx, childSecret); err != nil {
		t.Fatalf("inherited factor proof: %v", err)
	}
	if _, _, err := ds.MintToken(approval, substrate.MintTokenInput{Label: "other", Identity: "other.example.com"}); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("mint for another person: %v", err)
	}
	in := substrate.LoginInput{Identity: name, Password: testPassword, TOTPCode: user.code(t)}
	ended, err := svc.ChangePassword(ctx, in, "a-new-long-test-password")
	if err != nil || ended == nil || *ended != 2 {
		t.Fatalf("password change did not revoke both tokens: %v, %v", ended, err)
	}
	for _, bearer := range []string{secret, childSecret} {
		if _, _, err := svc.Authenticate(ctx, bearer); !errors.Is(err, substrate.ErrAuth) {
			t.Fatalf("token still usable after password change: %v", err)
		}
	}
	if _, _, err := ds.MintToken(approval, substrate.MintTokenInput{Label: "late"}); !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("late exchange after password change: %v", err)
	}
}
