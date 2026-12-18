package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func TestPasswordCountsCodePoints(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"🦊🐻🐱🐶🐢🐬🐟", strings.Repeat("aé", 513), "Password123!", "passwordpassword", strings.Repeat("😃", 15)} {
		if err := validPassword(p); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("weak or overlong password: %v", err)
		}
	}
	for _, p := range []string{"🦊🐻🐱🐶🐢🐬🐟🐨", strings.Repeat("aé", 512), "password123! inside a longer phrase"} {
		if err := validPassword(p); err != nil {
			t.Errorf("valid password: %v", err)
		}
	}
}

func TestRequiredTOTPRefusesDisabledVerification(t *testing.T) {
	t.Parallel()
	_, err := Open(t.Context(), "", WithRequiredTOTP(), WithInsecureDisableTOTP())
	if err == nil || !strings.Contains(err.Error(), "required and disabled") {
		t.Fatalf("conflicting TOTP options: %v", err)
	}
}
