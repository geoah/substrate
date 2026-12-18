package config

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTokenMaxAge(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/substrate")
	t.Setenv("SUBSTRATE_DATA_ROOT", t.TempDir())
	t.Setenv("SUBSTRATE_CREDENTIAL_KEY", base64.StdEncoding.EncodeToString(mustRandom(t, 32)))
	const name = "SUBSTRATE_TOKEN_MAX_AGE"
	for _, tc := range []struct {
		value string
		want  time.Duration
		bad   bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"12h", 12 * time.Hour, false},
		{"-1h", 0, true},
		{"12", 0, true},
	} {
		t.Setenv(name, tc.value)
		if tc.value == "" {
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := Load()
		if err == nil {
			err = cfg.Validate()
		}
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%q: want a refusal naming %s, got %v", tc.value, name, err)
			}
		} else if err != nil || cfg.TokenMaxAge != tc.want {
			t.Errorf("%q: age %v, err %v, want %v", tc.value, cfg.TokenMaxAge, err, tc.want)
		}
	}
}
