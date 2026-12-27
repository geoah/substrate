package agentgithub

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"path"
	"regexp"
	"strings"

	"github.com/geoah/substrate/internal/screenshot"
)

var screenshotName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}\.png$`)

// ScreenshotPath allows one simple filename under the draft's screenshots
// folder. The worker checks the exact grant as well.
func ScreenshotPath(name string) bool {
	return ValidEditablePath(name) && path.Base(path.Dir(name)) == "screenshots" && screenshotName.MatchString(path.Base(name))
}

func ValidScreenshot(name string, data []byte) bool {
	return ScreenshotPath(name) && len(data) <= screenshot.MaxBytes && screenshot.Check(data, screenshot.Digest(data))
}

// Only new, non-executable, canonical PNGs have a binary review. Keep the
// digest outside text hunks so no ordinary file can mimic the evidence.
func appendScreenshot(b *strings.Builder, name string, data []byte) error {
	if !ValidScreenshot(name, data) {
		return errors.New("binary changes cannot be reviewed")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	fmt.Fprintf(b, "\nFile %q (absent to 100644)\nScreenshot PNG %dx%d, %d bytes, SHA-256 %s\n", name, cfg.Width, cfg.Height, len(data), screenshot.Digest(data))
	if b.Len() > 192<<10 {
		return errors.New("patch exceeds review limit. Split the task into smaller changes")
	}
	return nil
}
