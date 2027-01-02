package bridge

import (
	"strings"
	"testing"
)

func TestTokenRoundTrip(t *testing.T) {
	tok := NewToken("rnd-0vrkvsgbs6bnz2sjy4196kccck", "t3-workstation")
	if !strings.HasPrefix(tok, "sbr_") {
		t.Fatalf("token = %q, want sbr_ prefix", tok)
	}
	repo, id, ok := ParseToken(tok)
	if !ok || repo != "rnd-0vrkvsgbs6bnz2sjy4196kccck" || id != "t3-workstation" {
		t.Fatalf("ParseToken = (%q, %q, %v)", repo, id, ok)
	}
	if h := TokenHash(tok); len(h) != 64 {
		t.Fatalf("TokenHash length = %d, want 64", len(h))
	}
	for _, bad := range []string{"", "sbm_a.b.c", "sbr_only.two", "sbr_!.!.!"} {
		if _, _, ok := ParseToken(bad); ok {
			t.Fatalf("ParseToken(%q) succeeded, want false", bad)
		}
	}
}
