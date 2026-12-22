package runner

import (
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"syscall"
)

// removeBatch is how many names one directory listing holds in memory: a body
// chooses how many files it leaves.
const removeBatch = 1024

// removeTree removes a directory the runner made for untrusted code, after
// that code ran. dir itself is the runner's: its parent is never writable to
// the child. Everything under it is hostile. A child can leave links, a
// directory its owner may not list, and a tree of any depth, and a
// descendant that outlived the process can still be swapping names.
//
// os.RemoveAll follows no link either, but it holds one open descriptor per
// level, so a deep enough tree exhausts the server's descriptors, and it
// gives up on a directory it cannot list. Here every operation goes through
// one os.Root, which refuses a name that leads outside dir, and a nested
// directory moves up to dir before its contents are visited, so two
// descriptors do for any depth.
func removeTree(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return gone(err)
	}
	defer func() { _ = root.Close() }()
	// A name that failed is not tried again: a surviving descendant could
	// otherwise keep this running.
	failed := map[string]error{}
	for {
		entries, err := listSome(root, ".", removeBatch+len(failed))
		if err != nil {
			return gone(err)
		}
		tried := false
		for _, e := range entries {
			name := e.Name()
			if failed[name] != nil {
				continue
			}
			tried = true
			if e.IsDir() {
				err = flatten(root, name)
			}
			if err = errors.Join(err, gone(root.Remove(name))); err != nil {
				failed[name] = err
			}
		}
		if !tried {
			break
		}
	}
	if err := gone(os.Remove(dir)); err != nil {
		for _, cause := range failed {
			return cause
		}
		return err
	}
	return nil
}

// flatten removes the files of one directory directly under root and moves
// its subdirectories up beside it. One entry's failure leaves the rest to go.
func flatten(root *os.Root, name string) error {
	if err := root.Chmod(name, 0o700); err != nil {
		return gone(err)
	}
	for {
		entries, err := listSome(root, name, removeBatch)
		if err != nil {
			return gone(err)
		}
		var failed error
		for _, e := range entries {
			child := path.Join(name, e.Name())
			if e.IsDir() {
				err = lift(root, child)
			} else {
				err = gone(root.Remove(child))
			}
			if err != nil {
				failed = err
			}
		}
		if failed != nil || len(entries) < removeBatch {
			return failed
		}
	}
}

// lift moves a nested directory to a name of its own directly under root.
func lift(root *os.Root, child string) error {
	// Moving a directory rewrites its "..", which needs write access to the
	// directory itself.
	if err := root.Chmod(child, 0o700); err != nil {
		return gone(err)
	}
	// Random, so the child cannot have taken the name.
	return gone(root.Rename(child, rand.Text()))
}

// gone is err unless it says the name is no longer there.
func gone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// listSome lists at most limit entries. It opens the directory each time,
// because removing entries can reorder a listing in progress.
func listSome(root *os.Root, name string, limit int) ([]fs.DirEntry, error) {
	// O_DIRECTORY, so a pipe swapped in for the directory cannot block.
	d, err := root.OpenFile(name, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	entries, err := d.ReadDir(limit)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return entries, err
}
