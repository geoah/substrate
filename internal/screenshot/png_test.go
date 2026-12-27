package screenshot

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestScreenshotBoundsAndDigest(t *testing.T) {
	encode := func(w, h int) []byte {
		t.Helper()
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		im.SetNRGBA(0, 0, color.NRGBA{R: 130, A: 193})
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	original := encode(3, 5)
	tagged := append(bytes.Clone(original), []byte("trailing metadata")...)
	p, err := Normalize(tagged)
	if err != nil || !bytes.Equal(p, original) || !Check(p, Digest(p)) || Check(p, "wrong") || Check(tagged, Digest(tagged)) {
		t.Fatalf("invalid normalization or digest: %v", err)
	}
	for _, bad := range [][]byte{nil, original[:20], encode(2561, 1), encode(2001, 2000), make([]byte, MaxBytes+1)} {
		if _, err := Normalize(bad); err == nil {
			t.Fatal("accepted invalid or oversized screenshot")
		}
	}
}
