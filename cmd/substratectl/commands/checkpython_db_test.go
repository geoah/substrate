package commands

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/testenv"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestDatabaseCheckPythonFindsStoredFunctions(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv not on PATH")
	}
	if rep := runner.Shared.Sandbox().Report(); rep.Supported() && !rep.ConnectGate {
		t.Skip("uv needs the connect gate")
	}
	h := newHarness(t)
	e := testenv.Start(t)
	const pkg = "~/checks"
	fn := func(name, header string) map[string]any {
		return vocabulary.FunctionManifest(pkg, name, map[string]any{
			"runtime": vocabulary.RuntimePython, "description": "checks the operator report",
			"source": header + "def main(input, host):\n    return {'output': 'still here'}\n",
		})
	}
	e.ApplyVocabulary(vocabulary.PackageManifest(pkg, 1), fn("plain", ""),
		fn("wheel", "# /// script\n# dependencies = []\n# ///\n"))

	// Simulate an unavailable target toolchain after a successful install.
	// The report must still name only the function that needs uv.
	t.Setenv("PATH", t.TempDir())
	out, report, err := h.run("database", "check-python", "--dsn", e.DSN)
	if err == nil || !strings.Contains(out, "Python environments checked 1, failures 1") ||
		!strings.Contains(report, pkg+"/wheel") || strings.Contains(report, pkg+"/plain") ||
		strings.Contains(report, "still here") {
		t.Fatalf("wheel check: %q, %q, %v", out, report, err)
	}
	if got := e.MustCallFunction(pkg+"/wheel", nil); got != "still here" {
		t.Fatalf("function after failed preflight: %v", got)
	}
}
