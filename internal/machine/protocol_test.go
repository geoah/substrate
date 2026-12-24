package machine_test

import (
	"testing"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
)

func TestTheConnectionOfAMachinesEnvironment(t *testing.T) {
	raw := machine.URL("tools-main")
	if raw != "https://machines.invalid/tools-main/mcp" || !machine.IsURL(raw) {
		t.Fatalf("URL: %s", raw)
	}
	if _, err := mcp.ValidateServerURL(raw); err != nil {
		t.Fatalf("a connection takes the address: %v", err)
	}
	for _, other := range []string{"http://machines.invalid/a/mcp", "https://machines.invalid.example.com/a/mcp", "https://user@example.com/machines.invalid", "", "::"} {
		if machine.IsURL(other) {
			t.Errorf("%q is not a machine's", other)
		}
	}
}

func TestARevisionFollowsTheContent(t *testing.T) {
	one := machine.Environment{Runtime: machine.RuntimeHost, Repository: "acme/tools", Base: "main", Directory: ".", Packages: []string{"make"}}
	two := one
	if one.Revision() != two.Revision() || len(one.Revision()) != 64 {
		t.Fatal("the same environment has one revision")
	}
	two.Packages = []string{"make", "gcc"}
	if one.Revision() == two.Revision() {
		t.Fatal("another package is another revision")
	}
}
