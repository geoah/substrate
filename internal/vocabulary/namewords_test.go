package vocabulary

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// The chat package words calls of its own by the same lists, and its test
// reads the same file.
func TestNameWordsMatchTheCases(t *testing.T) {
	raw, err := os.ReadFile("../../apps/kit/web/chat/cases/tool-lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Names struct {
			Words, Verbs      string
			Spelling, Plurals map[string]string
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if want := strings.Fields(file.Names.Words); !slices.Equal(slices.Sorted(maps.Keys(nameWords)), want) {
		t.Errorf("words %v, the file's are %v", slices.Sorted(maps.Keys(nameWords)), want)
	}
	if want := strings.Fields(file.Names.Verbs); !slices.Equal(nameVerbs, want) {
		t.Errorf("verbs %v, the file's are %v", nameVerbs, want)
	}
	if !maps.Equal(nameSpelling, file.Names.Spelling) {
		t.Errorf("spelling %v, the file's is %v", nameSpelling, file.Names.Spelling)
	}
	if !maps.Equal(namePlurals, file.Names.Plurals) {
		t.Errorf("plurals %v, the file's are %v", namePlurals, file.Names.Plurals)
	}
}

func TestLowerLabelKeepsWhatHasItsOwnSpelling(t *testing.T) {
	for label, want := range map[string]string{
		"":                      "",
		"Channel":               "channel",
		"Address books":         "address books",
		"PR review":             "PR review",
		"API keys":              "API keys",
		"Gmail messages":        "Gmail messages",
		"Drives":                "Drives",
		"Apple Health accounts": "Apple Health accounts",
		"Apple watches":         "apple watches",
		"Élève":                 "élève",
	} {
		if got := LowerLabel(label); got != want {
			t.Errorf("%q reads %q, want %q", label, got, want)
		}
	}
}
