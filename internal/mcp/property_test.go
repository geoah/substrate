package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestQueryPagesOversizedProperties(t *testing.T) {
	for _, value := range []string{
		"[" + strings.Repeat(`"猫",`, 20000) + `9007199254740993]`,
		`{"one":"` + strings.Repeat("🌱", 12000) + `"}`,
		`"` + strings.Repeat("<", 16000) + `"`,
	} {
		raw := []byte(`{"kind":"~/notes/note","id":"x","version":1,"properties":{"body":` + value + "}}")
		var joined strings.Builder
		for offset := 0; ; {
			text, failed := call(t, &fakeAPI{answers: []Response{{Status: 200, Body: raw}}}, "query",
				fmt.Sprintf(`{"kind":"~/notes/note","id":"x","property":"body","offset":%d}`, offset))
			var part struct {
				Value, Encoding string
				Offset, Next    int
			}
			if failed || len(text) > MaxResult || json.Unmarshal([]byte(text), &part) != nil || part.Offset != offset || (part.Encoding == "json") != (value[0] != '"') {
				t.Fatalf("offset %d: %.200s", offset, text)
			}
			joined.WriteString(part.Value)
			if part.Next == 0 {
				break
			}
			if part.Next <= offset {
				t.Fatal("no progress")
			}
			offset = part.Next
		}
		if joined.String() != strings.Trim(value, `"`) {
			t.Fatal("property did not round trip")
		}
	}
}
