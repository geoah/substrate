package config

import (
	"strings"
	"testing"
)

func TestOutsideCodeRejectsUnknownPolicy(t *testing.T) {
	for _, value := range []string{"deny", "ALLOW", "false"} {
		if err := (Config{OutsideCode: value}).Validate(); err == nil || !strings.Contains(err.Error(), "SUBSTRATE_OUTSIDE_CODE") {
			t.Fatalf("%s: %v", value, err)
		}
	}
}

func TestLocalFunctionsPolicy(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/substrate")
	t.Setenv("SUBSTRATE_DATA_ROOT", t.TempDir())
	for _, value := range []string{"allow", "refuse", "deny"} {
		t.Setenv("SUBSTRATE_LOCAL_FUNCTIONS", value)
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.LocalFunctions != value {
			t.Fatalf("policy = %q, want %q", c.LocalFunctions, value)
		}
		err = c.Validate()
		if invalid := err != nil && strings.Contains(err.Error(), "SUBSTRATE_LOCAL_FUNCTIONS"); invalid != (value == "deny") {
			t.Fatalf("policy %q: %v", value, err)
		}
	}
}
