package engine

import (
	"slices"
	"testing"
)

func TestSplitScopes(t *testing.T) {
	for _, tc := range []struct {
		name           string
		entries, known []string
		want           []string
	}{
		{"the standard's spaces", []string{"read:user repo"}, nil, []string{"read:user", "repo"}},
		{"GitHub's commas", []string{"read:user,repo"}, nil, []string{"read:user", "repo"}},
		{"already apart", []string{"read:user", "repo"}, nil, []string{"read:user", "repo"}},
		{"a scope with a comma that was asked for", []string{"area:a,b other"}, []string{"area:a,b"}, []string{"area:a,b", "other"}},
		{"nothing granted", []string{""}, nil, []string{}},
	} {
		if got := splitScopes(tc.entries, tc.known); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
