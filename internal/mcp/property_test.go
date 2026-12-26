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

func TestJSONChunksIdentifyTheSerializedValue(t *testing.T) {
	part := func(body string, offset int) any {
		raw := json.RawMessage(`{"version":1,"properties":{"body":` + body + `}}`)
		chunk, err := propertyChunk(raw, "body", offset)
		if err != nil || chunk["representation"] == nil {
			t.Fatalf("chunk: %v", err)
		}
		return chunk["representation"]
	}
	a := `"a":"` + strings.Repeat("猫", 20000) + `"`
	x, y := "{"+a+`,"b":1}`, `{"b":1,`+a+"}"
	if part(x, 0) != part(x, 8192) || part(x, 0) == part(y, 8192) {
		t.Fatal("the representation must identify the bytes across pages")
	}
}

func TestQueryRestartsWhenAChunkedPropertyShrinks(t *testing.T) {
	raw := json.RawMessage(`{"version":2,"properties":{"body":[1]}}`)
	if _, err := propertyChunk(raw, "body", 8192); err == nil || !strings.Contains(err.Error(), "restart") {
		t.Fatal("silently discarded a continuation")
	}
}

func TestQueryNamesLargestPropertyWhenRecordCannotFit(t *testing.T) {
	raw := []byte(`{"version":1,"properties":{"body":[` + strings.Repeat("1,", 20000) + `2],"name":"hello"}}`)
	msg, failed := call(t, &fakeAPI{answers: []Response{{Status: 200, Body: raw}}}, "query", `{"kind":"~/notes/note","id":"x"}`)
	if !failed || !strings.Contains(msg, `"body"`) {
		t.Fatalf("missing property in %.100s", msg)
	}
}
