package agentguest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type snapshotMember struct {
	name     string
	typeflag byte
	mode     int64
	link     string
	body     []byte
}

func makeSnapshot(t *testing.T, req string, members ...snapshotMember) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	add := func(m snapshotMember) {
		t.Helper()
		typeflag := m.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		h := &tar.Header{Name: m.name, Typeflag: typeflag, Mode: m.mode, Size: int64(len(m.body)), Linkname: m.link}
		if typeflag == tar.TypeDir || typeflag == tar.TypeSymlink {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if len(m.body) != 0 {
			if _, err := tw.Write(m.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(snapshotMember{name: SnapshotControlFile, body: []byte(req), mode: 0o600})
	for _, m := range members {
		add(m)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestExtractSnapshot(t *testing.T) {
	reqRaw, err := json.Marshal(Request{Check: "go test ./...", Directory: ".", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	archive := makeSnapshot(t, string(reqRaw),
		snapshotMember{name: "AGENTS.md", body: []byte("rules"), mode: 0o644},
		snapshotMember{name: "CLAUDE.md", typeflag: tar.TypeSymlink, link: "AGENTS.md"},
		snapshotMember{name: "bin/tool", body: []byte("#!/bin/sh\n"), mode: 0o755},
	)
	req, err := ExtractSnapshot(bytes.NewReader(archive), root)
	if err != nil {
		t.Fatal(err)
	}
	if req.Check != "go test ./..." || req.Directory != "." || !req.Background {
		t.Fatalf("request = %+v", req)
	}
	if st, err := os.Stat(filepath.Join(root, "AGENTS.md")); err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("AGENTS.md mode = %v, %v", st, err)
	}
	if st, err := os.Stat(filepath.Join(root, "bin/tool")); err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("bin/tool mode = %v, %v", st, err)
	}
	if link, err := os.Readlink(filepath.Join(root, "CLAUDE.md")); err != nil || link != "AGENTS.md" {
		t.Fatalf("CLAUDE.md link = %q, %v", link, err)
	}
}

func TestExtractSnapshotRejectsUnsafeArchives(t *testing.T) {
	req := `{"check":"make test","directory":"."}`
	tests := map[string][]snapshotMember{
		"traversal":        {{name: "../outside", body: []byte("bad")}},
		"absolute":         {{name: "/tmp/outside", body: []byte("bad")}},
		"git metadata":     {{name: "src/.git/config", body: []byte("bad")}},
		"duplicate":        {{name: "src/a", body: []byte("one")}, {name: "src/a", body: []byte("two")}},
		"special":          {{name: "src/fifo", typeflag: tar.TypeFifo}},
		"escaping symlink": {{name: "src/link", typeflag: tar.TypeSymlink, link: "../../outside"}},
		"file parent":      {{name: "src/file", body: []byte("x")}, {name: "src/file/child", body: []byte("y")}},
		"symlink parent":   {{name: "src/link", typeflag: tar.TypeSymlink, link: "target"}, {name: "src/link/child", body: []byte("y")}},
	}
	for name, members := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			archive := makeSnapshot(t, req, members...)
			if _, err := ExtractSnapshot(bytes.NewReader(archive), root); err == nil {
				t.Fatal("accepted unsafe snapshot")
			}
		})
	}
}

func TestExtractSnapshotRequestMustBeFirstAndStrict(t *testing.T) {
	good := `{"check":"make test","directory":"."}`
	badArchives := [][]byte{
		makeSnapshot(t, good), // used below only to ensure a normal archive parses
		makeSnapshot(t, `{"check":"make test","directory":".","sha":"abc"}`),
		makeSnapshot(t, `{"check":"make test","directory":".","files":{}}`),
		makeSnapshot(t, `{"check":"make test","directory":"."} {}`),
	}
	if _, err := ExtractSnapshot(bytes.NewReader(badArchives[0]), t.TempDir()); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	for _, archive := range badArchives[1:] {
		if _, err := ExtractSnapshot(bytes.NewReader(archive), t.TempDir()); err == nil {
			t.Fatal("accepted request with extra protocol data")
		}
	}
	// An archive whose first path is not request.json must be rejected.
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "source", Typeflag: tar.TypeReg, Mode: 0o644}); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	if _, err := ExtractSnapshot(bytes.NewReader(b.Bytes()), t.TempDir()); err == nil {
		t.Fatal("accepted archive without leading request.json")
	}
}
