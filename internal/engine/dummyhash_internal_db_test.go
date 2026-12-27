package engine

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// A serving engine derives the login timing equalizer's hash while it opens,
// so the first login for an unknown user runs one argon2id derivation, the
// check, as a login for a known user does. A hash derived inside that login
// would be a second derivation and an existence oracle. Not parallel: it
// replaces package variables.
func TestAServingEngineDerivesTheTimingHashBeforeALogin(t *testing.T) {
	ctx := context.Background()
	dsn := MigratedDSN(t)
	saved := dummyPasswordHash
	dummyPasswordHash = newDummyPasswordHash()
	t.Cleanup(func() { dummyPasswordHash = saved })
	var derived atomic.Int32
	derive := argonIDKey
	argonIDKey = func(password, salt []byte, times, memory uint32, threads uint8, keyLen uint32) []byte {
		derived.Add(1)
		return make([]byte, keyLen)
	}
	t.Cleanup(func() { argonIDKey = derive })

	svc, err := OpenForTest(t, ctx, dsn, WithDataRoot(t.TempDir()), WithCredentialKey(TestCredentialKey), WithKindsFS(SeedKinds))
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	if got := derived.Load(); got != 1 {
		t.Fatalf("the open ran %d argon2id derivations, want 1 (the timing hash)", got)
	}

	derived.Store(0)
	_, err = svc.Login(ctx, substrate.LoginInput{Identity: "nobody.example.com", Password: "a-good-passphrase", Label: "probe"})
	if !errors.Is(err, substrate.ErrAuth) {
		t.Fatalf("login for an unknown identity: %v, want ErrAuth", err)
	}
	if got := derived.Load(); got != 1 {
		t.Fatalf("a login for an unknown identity ran %d argon2id derivations, want 1", got)
	}
}

// The operator hat serves no login, so its open derives nothing.
func TestAnOperatorOpenDerivesNoTimingHash(t *testing.T) {
	ctx := context.Background()
	dsn := MigratedDSN(t)
	saved := dummyPasswordHash
	dummyPasswordHash = newDummyPasswordHash()
	t.Cleanup(func() { dummyPasswordHash = saved })
	var derived atomic.Int32
	derive := argonIDKey
	argonIDKey = func(password, salt []byte, times, memory uint32, threads uint8, keyLen uint32) []byte {
		derived.Add(1)
		return make([]byte, keyLen)
	}
	t.Cleanup(func() { argonIDKey = derive })

	op, err := OpenOperator(ctx, dsn, WithDataRoot(t.TempDir()), WithCredentialKey(TestCredentialKey), WithKindsFS(SeedKinds))
	if err != nil {
		t.Fatalf("open operator: %v", err)
	}
	t.Cleanup(func() { _ = op.Close() })
	if got := derived.Load(); got != 0 {
		t.Fatalf("the operator's open ran %d argon2id derivations, want 0", got)
	}
}
