// Package screenshot bounds the still images a draft may show.
package screenshot

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
)

// Leave room for base64, the tool envelope and a machine's reply in a
// 512 KiB MCP result. Bound pixels independently of compressed size.
const MaxBytes = 360 << 10

var errPNG = errors.New("use a PNG up to 360 KiB, 2560 pixels per side and 4 megapixels; crop it if needed")

// Normalize strips ancillary chunks, trailing bytes and palette data.
// The encoded pixels alone are what the digest identifies.
func Normalize(data []byte) ([]byte, error) {
	if len(data) > MaxBytes {
		return nil, errPNG
	}
	c, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width > 2560 || c.Height > 2560 || c.Width*c.Height > 4_000_000 {
		return nil, errPNG
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errPNG
	}
	dst := image.NewNRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, image.Point{}, draw.Src)
	var out bytes.Buffer
	if png.Encode(&out, dst) != nil || out.Len() > MaxBytes {
		return nil, errPNG
	}
	return out.Bytes(), nil
}

func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Check verifies the exact representation, including at a remote boundary.
func Check(data []byte, id string) bool {
	if len(data) > MaxBytes || Digest(data) != id {
		return false
	}
	p, err := Normalize(data)
	return err == nil && bytes.Equal(data, p)
}
