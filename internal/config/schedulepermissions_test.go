package config

import (
	"strings"
	"testing"
)

func TestSchedulePermissionsRejectsUnknownPolicy(t *testing.T) {
	for _, value := range []string{"off", "Enforce", "true"} {
		if err := (Config{SchedulePermissions: value}).Validate(); err == nil || !strings.Contains(err.Error(), "SUBSTRATE_SCHEDULE_PERMISSIONS") {
			t.Fatalf("policy %q = %v", value, err)
		}
	}
}
