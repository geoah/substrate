package engine

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/screenshot"
)

func TestScreenshotReceipt(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 2))); err != nil {
		t.Fatal(err)
	}
	id := screenshot.Digest(b.Bytes())
	args := map[string]any{"screenshot": id}
	reply := map[string]any{"screenshotPNG": b.Bytes()}
	for _, raw := range []string{toolJSON(reply), toolJSON(map[string]any{"answer": reply})} {
		var call toolRun
		out, ok := call.acceptScreenshot(args, raw)
		if !ok || !bytes.Equal(call.png, b.Bytes()) || !strings.Contains(out, id) || strings.Contains(out, base64.StdEncoding.EncodeToString(b.Bytes())) {
			t.Fatalf("unexpected receipt %q", out)
		}
	}
	for _, raw := range []string{"not a screenshot", toolJSON(map[string]any{"output": reply}), toolJSON(map[string]any{"screenshotPNG": "invalid"})} {
		var call toolRun
		if _, ok := call.acceptScreenshot(args, raw); ok || call.png != nil {
			t.Fatal("accepted invalid screenshot")
		}
	}
}
