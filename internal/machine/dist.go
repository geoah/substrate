package machine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ProgramName is the file name of the agent's program.
const ProgramName = "substrate-sandbox"

// Program is a build of the agent for one system.
type Program struct {
	SHA256 string // lowercase hex
	Size   int64
	Open   func() (io.ReadSeekCloser, error)
}

// Programs are the builds of the agent that a server has for its machines, in
// a folder with one folder for each system: linux-arm64/substrate-sandbox.
type Programs struct {
	dir string

	mu   sync.Mutex
	sums map[string]programSum
}

// programSum is the hash of a file that had this size and time.
type programSum struct {
	size   int64
	at     time.Time
	sha256 string
}

// NoProgramError says that a server has no build of the agent for a system.
type NoProgramError struct{ OS, Arch string }

func (e *NoProgramError) Error() string {
	return fmt.Sprintf("This server has no agent program for %s/%s.", e.OS, e.Arch)
}

// NewPrograms takes the folder's path. Without one there are no builds.
func NewPrograms(dir string) *Programs {
	return &Programs{dir: dir, sums: map[string]programSum{}}
}

var systemWord = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

// Program finds the build for a system, by Go's names for them. The error is a
// *NoProgramError if there is none.
func (p *Programs) Program(goos, goarch string) (Program, error) {
	if p == nil || p.dir == "" || !systemWord.MatchString(goos) || !systemWord.MatchString(goarch) {
		return Program{}, &NoProgramError{goos, goarch}
	}
	path := filepath.Join(p.dir, goos+"-"+goarch, ProgramName)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return Program{}, &NoProgramError{goos, goarch}
	}
	if err != nil {
		return Program{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	sum := p.sums[path]
	if sum.sha256 == "" || sum.size != info.Size() || !sum.at.Equal(info.ModTime()) {
		sum = programSum{size: info.Size(), at: info.ModTime()}
		if sum.sha256, err = hashFile(path); err != nil {
			return Program{}, err
		}
		p.sums[path] = sum
	}
	return Program{SHA256: sum.sha256, Size: sum.size, Open: func() (io.ReadSeekCloser, error) { return os.Open(path) }}, nil
}

// Systems lists the systems that there are builds for, as linux-arm64.
func (p *Programs) Systems() []string {
	if p == nil || p.dir == "" {
		return nil
	}
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return nil
	}
	var systems []string
	for _, entry := range entries {
		goos, goarch, _ := strings.Cut(entry.Name(), "-")
		if _, err := p.Program(goos, goarch); err == nil {
			systems = append(systems, entry.Name())
		}
	}
	return systems
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
