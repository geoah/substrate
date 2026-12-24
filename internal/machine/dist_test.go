package machine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func writeProgram(t *testing.T, dir, system, content string) string {
	t.Helper()
	path := filepath.Join(dir, system, ProgramName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProgramsAreFoundWithTheirHash(t *testing.T) {
	dir := t.TempDir()
	path := writeProgram(t, dir, "linux-arm64", "one")
	writeProgram(t, dir, "linux-amd64", "other")
	if err := os.MkdirAll(filepath.Join(dir, "linux-riscv64"), 0o755); err != nil {
		t.Fatal(err)
	}
	programs := NewPrograms(dir)

	check := func(content string) {
		t.Helper()
		program, err := programs.Program("linux", "arm64")
		if err != nil {
			t.Fatal(err)
		}
		body, err := program.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer body.Close()
		got, err := io.ReadAll(body)
		sum := sha256.Sum256([]byte(content))
		if err != nil || string(got) != content || program.Size != int64(len(content)) || program.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("got %q (%v), size %d, hash %s, want %q", got, err, program.Size, program.SHA256, content)
		}
	}
	check("one")
	writeProgram(t, dir, "linux-arm64", "two")
	if err := os.Chtimes(path, time.Time{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	check("two")

	if got := programs.Systems(); !slices.Equal(got, []string{"linux-amd64", "linux-arm64"}) {
		t.Errorf("systems %v", got)
	}
}

func TestAMissingProgramIsNamed(t *testing.T) {
	dir := t.TempDir()
	writeProgram(t, dir, "linux-arm64", "one")
	for name, programs := range map[string]*Programs{
		"another system": NewPrograms(dir),
		"no folder":      NewPrograms(filepath.Join(dir, "missing")),
		"not set":        NewPrograms(""),
		"nil":            nil,
	} {
		_, err := programs.Program("linux", "riscv64")
		var none *NoProgramError
		if !errors.As(err, &none) || err.Error() != "This server has no agent program for linux/riscv64." {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewPrograms(filepath.Join(dir, "linux-arm64")).Program("..", "arm64"); err == nil {
		t.Error("a path was taken for a system")
	}
	if got := NewPrograms(filepath.Join(dir, "missing")).Systems(); len(got) != 0 {
		t.Errorf("systems %v", got)
	}
}
