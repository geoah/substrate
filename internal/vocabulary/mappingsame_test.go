package vocabulary_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/geoah/substrate/internal/vocabulary"
)

const sameBehaviourPackage = `kind: substrate.reamde.dev/core/package
metadata: {id: x.example.com/x}
data: {authority: x.example.com, package: x, version: 1}
---
kind: substrate.reamde.dev/core/kind
metadata: {id: x.example.com/x/person}
data:
  authority: x.example.com
  package: x
  names: {singular: person}
  properties:
    name: {type: string}
---
kind: substrate.reamde.dev/core/kind
metadata: {id: x.example.com/x/rec}
data:
  authority: x.example.com
  package: x
  names: {singular: rec}
  properties:
    name: {type: string}
    count: {type: int}
    person:
      type: reference
      kind: x.example.com/x/person
      subject: true
---
kind: substrate.reamde.dev/core/recordmapping
metadata: {id: x.example.com/x/recperson}
data:
  authority: x.example.com
  package: x
  from: x.example.com/x/rec
  to: x.example.com/x/person
  property: person
  description: a number and a list in the authored data
  match:
    - {from: name, to: name}
  where:
    count: {gt: 1}
`

func loadSameBehaviour(t *testing.T, src string) *vocabulary.Mapping {
	t.Helper()
	reg, err := vocabulary.LoadFS(fstest.MapFS{"x.example.com/x/all.yaml": {Data: []byte(src)}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	ms := reg.Mappings()
	if len(ms) != 1 {
		t.Fatalf("mappings = %d, want 1", len(ms))
	}
	return ms[0]
}

// A mapping a repository stores and reads back is the same mapping the shipped
// tree declares, though its authored data map comes back through JSON (a
// number as float64, a list as []any). The boot upgrade relinked the sources of
// every such mapping because the two compared unequal.
func TestMappingSameBehaviourIgnoresStoredTypes(t *testing.T) {
	shipped := loadSameBehaviour(t, sameBehaviourPackage)
	stored := loadSameBehaviour(t, sameBehaviourPackage)

	raw, err := json.Marshal(stored.Definition)
	if err != nil {
		t.Fatal(err)
	}
	var def map[string]any
	if err := json.Unmarshal(raw, &def); err != nil {
		t.Fatal(err)
	}
	stored.Definition = def

	if !stored.SameBehaviour(shipped) {
		t.Fatal("a mapping read back from storage differs from the one it was stored from")
	}
}

func TestMappingSameBehaviourSeesRealChanges(t *testing.T) {
	base := loadSameBehaviour(t, sameBehaviourPackage)
	for name, src := range map[string]string{
		"onAmbiguous": strings.Replace(sameBehaviourPackage, "  match:\n", "  onAmbiguous: oldest\n  match:\n", 1),
		"where":       strings.Replace(sameBehaviourPackage, "{gt: 1}", "{gt: 2}", 1),
		"match":       strings.Replace(sameBehaviourPackage, "to: name}", "to: name, fold: case}", 1),
	} {
		if base.SameBehaviour(loadSameBehaviour(t, src)) {
			t.Errorf("%s changed and the mappings still compare the same", name)
		}
	}
	if base.SameBehaviour(nil) {
		t.Error("a mapping compares the same as none")
	}
}
