package engine

import (
	"strings"
	"testing"
)

func TestPassageScanBudget(t *testing.T) {
	text := strings.Repeat("rack layout ", 10000)
	parts, used, cut := passageSlices(text, 1024)
	if cut || used > 1024 || len(parts) == 0 || !strings.HasSuffix(text, parts[len(parts)-1].Text) {
		t.Fatal("missed end of 120,000 character property")
	}
	if _, used, cut = passageSlices(text, 10); !cut || used != 10 {
		t.Fatal("did not flag slice limit")
	}
	if parts, _, cut = passageSlices(strings.Repeat("猫", 400), 5); !cut || len(parts) != 0 {
		t.Fatal("split a word")
	}
}
