package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// outsideTree is a directory a body has no grant on, holding one of
// everything a followed link could damage, and a check that it is untouched.
func outsideTree(t *testing.T) (dir string, untouched func()) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "outside")
	for _, d := range []string{dir, filepath.Join(dir, "sub")} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"helper.py", "host.py", "tmp", "sub/file"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("raise RuntimeError('followed')\n"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() string {
		t.Helper()
		var out string
		err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := os.Lstat(path)
			if err != nil {
				return err
			}
			var data []byte
			if fi.Mode().IsRegular() {
				if data, err = os.ReadFile(path); err != nil {
					return err
				}
			}
			out += fmt.Sprintf("%s %s %s %q\n", path, fi.Mode(), fi.ModTime(), data)
			return nil
		})
		if err != nil {
			t.Fatalf("outside tree: %v", err)
		}
		return out
	}
	before := snapshot()
	return dir, func() {
		t.Helper()
		if after := snapshot(); after != before {
			t.Fatalf("the outside tree changed\nbefore:\n%s\nafter:\n%s", before, after)
		}
	}
}

// waitGone waits for a finished process's directory to be removed.
func waitGone(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		_, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s survived its process: %v", dir, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// What the server does after a body ran is remove its directory. The body
// chooses what is in there, so removal follows no link, whatever a tree's
// depth it costs a few descriptors, and a directory its owner cannot list
// goes too.
func TestRemoveTree(t *testing.T) {
	outside, untouched := outsideTree(t)
	dir := filepath.Join(t.TempDir(), "run")
	if err := os.MkdirAll(filepath.Join(dir, "work", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"top", "work/link", "work/nested/link"} {
		if err := os.Symlink(outside, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "sub/file"), filepath.Join(dir, "work/file")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "work/pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 2*removeBatch + 1 {
		if err := os.WriteFile(filepath.Join(dir, "work", fmt.Sprint("f", i)), nil, 0o400); err != nil {
			t.Fatal(err)
		}
	}
	for _, blind := range []string{"blind", "work/blind", "work/nested/blind"} {
		blind = filepath.Join(dir, blind)
		if err := os.MkdirAll(filepath.Join(blind, "inner"), 0o700); err != nil {
			t.Fatal(err)
		}
		for path, mode := range map[string]os.FileMode{filepath.Join(blind, "inner"): 0, blind: 0o300} {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Deeper than the descriptors the process may open while removing it.
	const limit = 512
	deep, err := os.OpenRoot(filepath.Join(dir, "work"))
	if err != nil {
		t.Fatal(err)
	}
	for range 4 * limit {
		if err := deep.Mkdir("d", 0o700); err != nil {
			t.Fatal(err)
		}
		next, err := deep.OpenRoot("d")
		if err != nil {
			t.Fatal(err)
		}
		_ = deep.Close()
		deep = next
	}
	_ = deep.Close()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &old); err != nil {
		t.Fatal(err)
	}
	low := old
	low.Cur = limit
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &low); err != nil {
		t.Fatal(err)
	}
	err = removeTree(dir)
	if restore := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &old); restore != nil {
		t.Fatal(restore)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("tree survived: %v", err)
	}
	untouched()
	if err := removeTree(dir); err != nil {
		t.Fatalf("a tree already gone: %v", err)
	}
}
