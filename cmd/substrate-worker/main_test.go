package main

import (
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/runner"
)

func TestWorkerRouteID(t *testing.T) {
	var out strings.Builder
	const raw = `{"Repository":"rnd-00000000000000000000000001","Function":"~/tasks/probe","Network":["example.com"],"Source":"raise Exception()","Modules":{"lib.py":"pass"}}`
	err := printRouteID(strings.NewReader(raw), &out)
	want := runner.WorkerRouteID(runner.Spec{Repository: "rnd-00000000000000000000000001", Function: "~/tasks/probe", Network: []string{"example.com"}, Source: "raise Exception()", Modules: map[string]string{"lib.py": "pass"}})
	if err != nil || out.String() != want+"\n" {
		t.Fatalf("route id %q, %v", out.String(), err)
	}
	for _, bad := range []string{"{}", raw + raw, strings.Replace(raw, "rnd-", "", 1)} {
		out.Reset()
		if printRouteID(strings.NewReader(bad), &out) == nil || out.Len() != 0 {
			t.Fatal("accepted invalid spec")
		}
	}
}
