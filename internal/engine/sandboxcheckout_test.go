package engine

import "testing"

func TestCheckoutRuntimeMatches(t *testing.T) {
	for _, tc := range []struct {
		meta          map[string]any
		docker, actor bool
	}{
		{map[string]any{}, true, false},
		{map[string]any{"runtime": "docker"}, true, false},
		{map[string]any{"runtime": "agentsubstrate"}, false, true},
		{map[string]any{"runtime": nil}, false, false},
		{map[string]any{"runtime": "other"}, false, false},
		{map[string]any{"runtime": []string{"docker"}}, false, false},
	} {
		if checkoutRuntimeMatches(tc.meta, "docker") != tc.docker || checkoutRuntimeMatches(tc.meta, "agentsubstrate") != tc.actor || checkoutRuntimeMatches(tc.meta, "other") {
			t.Errorf("unexpected runtime match: %v", tc.meta)
		}
	}
}
