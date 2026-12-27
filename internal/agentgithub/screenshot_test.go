package agentgithub

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/screenshot"
)

func TestScreenshotApprovalBindsPixels(t *testing.T) {
	shot := func(red uint8) []byte {
		t.Helper()
		im := image.NewNRGBA(image.Rect(0, 0, 4, 4))
		im.SetNRGBA(0, 0, color.NRGBA{R: red, A: 255})
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	const name = "app/screenshots/example.png"
	data := shot(1)
	d := Delta{Changed: Files{name: {Data: data}}}
	review, err := d.Review()
	if err != nil || !strings.Contains(review, screenshot.Digest(data)) {
		t.Fatalf("missing digest: %s, %v", review, err)
	}
	d.Changed[name] = File{Data: shot(2)}
	if other, err := d.Review(); err != nil || other == review {
		t.Fatal("pixel change did not change the review")
	}
	for _, bad := range []Delta{
		{Changed: Files{name: {Data: data, Executable: true}}},
		{Changed: Files{name: {Data: append(bytes.Clone(data), 1)}}},
		{Changed: Files{"other.png": {Data: data}}},
		{Changed: Files{"screenshots/not a name.png": {Data: data}}},
		{Changed: Files{".github/screenshots/a.png": {Data: data}}},
		{Changed: d.Changed, OriginalChanged: Files{name: {Data: data}}},
		{Deleted: []string{name}, OriginalChanged: Files{name: {Data: data}}},
	} {
		if _, err := bad.Review(); err == nil {
			t.Fatal("accepted unreviewable binary change")
		}
	}
}
