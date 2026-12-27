package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScreenshotWires(t *testing.T) {
	shot := Message{Role: RoleTool, ToolCallID: "call-a", Content: "receipt", ScreenshotPNG: []byte("pixels")}
	other := Message{Role: RoleTool, ToolCallID: "call-b", Content: "other"}
	wire := func(v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, failed := range []bool{false, true} {
		shot.Failed = failed
		_, blocks := anthropicBlocks(shot)
		msgs := []Message{shot, other}
		chat, _ := openaiMessages(Request{Messages: msgs})
		if !failed && (len(chat) != 3 || chat[1].ToolCallID != "call-b" || chat[2].Role != RoleUser) {
			t.Fatal("image interrupted parallel tool responses")
		}
		for _, v := range []any{responsesInput(msgs), blocks, chat} {
			s := wire(v)
			if strings.Contains(s, "cGl4ZWxz") == failed || !strings.Contains(s, "receipt") {
				t.Fatalf("bad screenshot wire %s", s)
			}
		}
		if strings.Contains(wire(shot), "cGl4ZWxz") {
			t.Fatal("image persisted on neutral message")
		}
	}
}
