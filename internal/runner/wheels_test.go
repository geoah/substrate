package runner

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const emptyScript = "# /// script\n# dependencies = []\n# ///\n"

func TestCheckPythonWheels(t *testing.T) {
	if ok, err := CheckPythonWheels(t.Context(), "raise Exception()"); ok || err != nil {
		t.Fatalf("plain function: %t, %v", ok, err)
	}
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	ok, err := CheckPythonWheels(t.Context(), emptyScript+"raise Exception('must never start')")
	rep := Shared.Sandbox().Report()
	if !rep.FS() || !rep.Seccomp || !rep.ConnectGate {
		if !ok || err == nil || !strings.Contains(err.Error(), "sandbox") {
			t.Fatalf("check ran without confinement: %t, %v", ok, err)
		}
		return
	}
	if !ok || err != nil {
		t.Fatalf("body-free check: %t, %v", ok, err)
	}
	// A malformed requirement fails locally. uv's error echoes the input.
	ok, err = CheckPythonWheels(t.Context(), "# /// script\n# dependencies = [private-detail]\n# ///")
	if !ok || err == nil || strings.Contains(err.Error(), "private-detail") {
		t.Fatalf("expected a private failure report: %t, %v", ok, err)
	}
}

func TestUVEnvironmentIsReadOnly(t *testing.T) {
	r := New()
	requireSandbox(t, r)
	requireConnectGate(t, r)
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	spec := Spec{
		Repository: "first", Function: "env.readonly.test", Runtime: "python",
		Source: emptyScript + `
import pathlib, sys
def main(input, host):
    env = pathlib.Path(sys.prefix)
    try:
        (env / "marker").write_text("changed")
        return {"output": "writable environment"}
    except PermissionError:
        pass
    try:
        list((env.parent.parent / "cache").iterdir())
        return {"output": "readable cache"}
    except PermissionError:
        return {"output": "private"}
`,
	}
	defer r.Reconcile(t.Context(), spec.Repository, nil)
	res, err := r.Invoke(t.Context(), spec, testInput(), nil)
	if err != nil || res.Output != "private" {
		t.Fatalf("environment access: %v, %v", res.Output, err)
	}
}

// The wheel's startup hook would have permission to write the cache if uv
// ever ran its interpreter during provisioning. Both starts use real uv and
// a local wheel without contacting an index.
func TestUVNeverProbesAnInstalledEnvironment(t *testing.T) {
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	r := New()
	requireConnectGate(t, r)
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(cache, "hook-ran")
	wheel := filepath.Join(cache, "fixture-1-py3-none-any.whl")
	file, err := os.Create(wheel)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for name, data := range map[string]string{
		"fixture-1.dist-info/METADATA": "Metadata-Version: 2.1\nName: fixture\nVersion: 1\n",
		"fixture-1.dist-info/WHEEL":    "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
		"fixture-1.dist-info/RECORD":   "fixture.pth,,\nfixture-1.dist-info/METADATA,,\nfixture-1.dist-info/WHEEL,,\nfixture-1.dist-info/RECORD,,\n",
		"fixture.pth":                  fmt.Sprintf("import pathlib; pathlib.Path(%q).touch()\n", marker),
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(z.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	python, err := pythonInterpreter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	block := "# /// script\n# dependencies = [\"fixture @ file://" + wheel + "\"]\n# ///"
	for range 2 {
		dir, err := r.provisionUV(t.Context(), "", root, block, python, 0)
		if err != nil {
			t.Fatal(err)
		}
		matches, err := filepath.Glob(filepath.Join(dir, "venv", "lib", "python*", "site-packages", "fixture.pth"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("startup hook not installed: %v, %v", matches, err)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("provisioning ran the installed hook: %v", err)
		}
	}
}

// A suite with a wheel cache of its own asks no index for anything.
func TestWheelsFromUsesItsCacheAlone(t *testing.T) {
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	r := New()
	requireConnectGate(t, r)
	python, err := pythonInterpreter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	root, wheels := filepath.Join(t.TempDir(), "installation"), filepath.Join(t.TempDir(), "wheels")
	r.WheelsFrom(wheels)
	if _, err := r.provisionUV(t.Context(), "", root, emptyScript, python, 0); err != nil {
		t.Fatal(err)
	}
	if held, err := os.ReadDir(wheels); err != nil || len(held) == 0 {
		t.Fatalf("its cache holds %v, %v", held, err)
	}
	if _, err := os.Stat(filepath.Join(root, "cache")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the installation has a cache too: %v", err)
	}
	block := "# /// script\n# dependencies = ['six']\n# ///"
	if _, err := r.provisionUV(t.Context(), "", root, block, python, 0); err == nil || !strings.Contains(err.Error(), "network was disabled") {
		t.Fatalf("a package that the cache does not hold: %v", err)
	}
}

func TestUVHonorsPythonRequirementAndCancellation(t *testing.T) {
	if !hasUV() {
		t.Skip("uv not on PATH")
	}
	r := New()
	requireConnectGate(t, r)
	python, err := pythonInterpreter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	block := "# /// script\n# requires-python = '>=999'\n# dependencies = []\n# ///"
	if _, err := r.provisionUV(t.Context(), "", root, block, python, 0); err == nil {
		t.Fatal("incompatible Python accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.provisionUV(ctx, "", root, emptyScript, python, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled provision: %v", err)
	}
	if runs, err := filepath.Glob(filepath.Join(root, "run-*")); err != nil || len(runs) != 0 {
		t.Fatalf("failed provision left environments: %v, %v", runs, err)
	}
}
