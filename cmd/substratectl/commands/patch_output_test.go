package commands

import (
	"fmt"
	"strings"
	"testing"
)

const patchTaskKind = "samples.substrate.reamde.dev/tasks/task"

func TestPatchOutputPrintsTheRecordAsGetDoes(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			h := newHarness(t)
			h.writeConfig()
			seedTask(h)
			out, _ := h.mustRun("patch", patchTaskKind, "t9", "--prop", "detail=cold aisle", "-o", format)
			want, _ := h.mustRun("get", patchTaskKind, "t9", "-o", format)
			if out != want {
				t.Fatalf("patch -o %s:\n%s\nwant what get prints:\n%s", format, out, want)
			}
			if !strings.Contains(out, "cold aisle") {
				t.Fatalf("the record printed is not the one after the patch:\n%s", out)
			}
		})
	}
}

func TestPatchWithoutOutputPrintsTheShortLines(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	seedTask(h)
	out, _ := h.mustRun("patch", patchTaskKind, "t9", "--state", "lifecycle=done")
	// The fake counts the patch as a write, so the version is read off it.
	want := fmt.Sprintf("%s/t9 patched (version %d)\n  states: lifecycle=done\n",
		patchTaskKind, h.fake.record("t9").Version)
	if out != want {
		t.Fatalf("patch output = %q, want %q", out, want)
	}
}

func TestPatchRefusesAnUnknownOutputBeforeWriting(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	seedTask(h)
	_, _, err := h.run("patch", patchTaskKind, "t9", "--prop", "detail=cold aisle", "-o", "table")
	if err == nil || !strings.Contains(err.Error(), "use yaml or json") {
		t.Fatalf("err = %v, want the format refused", err)
	}
	if got := h.fake.record("t9").Properties["detail"]; got != "rack layout" {
		t.Fatalf("detail = %v: the patch was sent despite the refusal", got)
	}
}
