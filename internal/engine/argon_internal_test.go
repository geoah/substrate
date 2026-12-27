package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countArgon swaps the derivation for one that records how many run at once
// and holds each long enough for the callers to pile up. Not parallel: it
// replaces a package variable.
func countArgon(t *testing.T) (peak *atomic.Int32) {
	t.Helper()
	var running atomic.Int32
	peak = new(atomic.Int32)
	derive := argonIDKey
	argonIDKey = func(password, salt []byte, times, memory uint32, threads uint8, keyLen uint32) []byte {
		n := running.Add(1)
		defer running.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		return make([]byte, keyLen)
	}
	t.Cleanup(func() { argonIDKey = derive })
	return peak
}

// A burst of logins, registrations and password changes runs at most
// cap(argonSlots) argon2id derivations at once, whichever path each takes:
// the hash a registration writes and the check a login runs, against a real
// hash or the unknown repository's dummy, share one bound.
func TestArgonDerivationsShareOneBound(t *testing.T) {
	dummy := mustDummyHash(t)
	peak := countArgon(t)
	ctx := context.Background()
	const callers = 16
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			if i%2 == 0 {
				if _, err := hashPassword(ctx, "a-good-passphrase"); err != nil {
					t.Errorf("hash: %v", err)
				}
				return
			}
			verifyPassword(ctx, dummy, "a-good-passphrase")
		})
	}
	wg.Wait()
	limit := int32(cap(argonSlots))
	if got := peak.Load(); got > limit {
		t.Fatalf("%d argon2id derivations ran at once, the bound is %d", got, limit)
	}
	if limit < 1 || limit > 4 {
		t.Fatalf("the bound is %d, want 1 to 4", limit)
	}
}

// A caller that leaves while every slot is taken derives nothing: the hash
// answers its context's error and the check verifies false.
func TestArgonWaitEndsWithTheCaller(t *testing.T) {
	dummy := mustDummyHash(t)
	countArgon(t)
	for range cap(argonSlots) {
		argonSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(argonSlots) {
			<-argonSlots
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := hashPassword(ctx, "a-good-passphrase"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hash with every slot taken: err = %v, want the context's", err)
	}
	if verifyPassword(ctx, dummy, "anything") {
		t.Fatal("a check that never ran verified true")
	}
}

// mustDummyHash derives the timing equalizer's hash with the real argon2id,
// before a test swaps the derivation.
func mustDummyHash(t *testing.T) string {
	t.Helper()
	h, err := dummyPasswordHash()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Importing the engine derives no argon2id: the timing equalizer's hash is
// made on first use, so a substratectl process that serves no login does not
// spend 64 MiB and a fifth of a second on it at start. The test binary is
// run again with nothing to test and its init allocations read from the
// runtime's trace; an eager hash puts argon2id's 64 MiB in the engine's line.
func TestImportingTheEngineDerivesNoPasswordHash(t *testing.T) {
	if os.Getenv("SUBSTRATE_TEST_INITTRACE_CHILD") != "" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestImportingTheEngineDerivesNoPasswordHash$")
	cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1", "SUBSTRATE_TEST_INITTRACE_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run the test binary again: %v\n%s", err, out)
	}
	// init github.com/geoah/substrate/internal/engine @12 ms, 172 ms clock, 68012345 bytes, 900 allocs
	line := regexp.MustCompile(`(?m)^init github\.com/geoah/substrate/internal/engine @.*?, (\d+) bytes,`).FindSubmatch(out)
	if line == nil {
		t.Fatalf("no init trace line for the engine in:\n%s", out)
	}
	bytes, err := strconv.ParseInt(string(line[1]), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if bytes >= int64(argonMemory)*1024/2 {
		t.Fatalf("the engine's init allocated %d bytes, an argon2id derivation is %d", bytes, int64(argonMemory)*1024)
	}
}
