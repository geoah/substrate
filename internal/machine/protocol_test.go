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

func TestWorkIsWhatCommandsSee(t *testing.T) {
	one := machine.Environment{Runtime: machine.RuntimeDocker, Repository: "acme/tools", Base: "main", Directory: "."}
	for name, change := range map[string]func(*machine.Environment){
		"the guidance":     func(e *machine.Environment) { e.Guidance = "Run make." },
		"the instructions": func(e *machine.Environment) { e.Instructions = "Keep it short." },
		"no packages":      func(e *machine.Environment) { e.Packages = []string{} },
	} {
		other := one
		if change(&other); other.Work() != one.Work() {
			t.Errorf("%s is other work", name)
		}
	}
	for name, change := range map[string]func(*machine.Environment){
		"the runtime":    func(e *machine.Environment) { e.Runtime = machine.RuntimeHost },
		"the repository": func(e *machine.Environment) { e.Repository = "acme/theirs" },
		"the branch":     func(e *machine.Environment) { e.Base = "theirs" },
		"the folder":     func(e *machine.Environment) { e.Directory = "theirs" },
		"the image":      func(e *machine.Environment) { e.Image = "theirs" },
		"the packages":   func(e *machine.Environment) { e.Packages = []string{"theirs"} },
		"the network":    func(e *machine.Environment) { e.Network = true },
		"the setup":      func(e *machine.Environment) { e.Setup = "make theirs" },
		"the start":      func(e *machine.Environment) { e.Start = "make theirs" },
		"the check":      func(e *machine.Environment) { e.Check = "make theirs" },
		"the cluster":    func(e *machine.Environment) { e.AgentSubstrate = &machine.AgentSubstrate{Context: "theirs"} },
	} {
		other := one
		if change(&other); other.Work() == one.Work() {
			t.Errorf("%s is the same work", name)
		}
	}
}
