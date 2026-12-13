package main

import (
	"os"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
)

func TestCheckedDirectory(t *testing.T) {
	t.Parallel()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("outside", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := install(root, "src", agentgithub.Files{"src/file": {Data: []byte("ok")}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"outside", "src/../outside", "src/.git/config"} {
		if install(root, "src", agentgithub.Files{name: {}}) == nil {
			t.Fatalf("wrote %s", name)
		}
	}
	files, err := readFiles(root, "src")
	if err != nil || string(files["src/file"].Data) != "ok" {
		t.Fatalf("%v %v", files, err)
	}
	if err := root.Symlink("../outside", "src/link"); err != nil {
		t.Fatal(err)
	}
	if _, err := readFiles(root, "src"); err == nil {
		t.Fatal("followed symlink")
	}
}
