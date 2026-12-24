package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A sample file applied with --as lands under the authority named, not the
// placeholder it is authored under: the client-side half of a sample import
// (decision record 0048). The rehome is the server's own walk, so it reaches
// the id, the declared authority, the reference pin, `installs` and the
// authority a data record names inside its properties.
func TestApplyAsRehomesTheInput(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	dir := t.TempDir()
	file := filepath.Join(dir, "tasks.yaml")
	doc := `kind: substrate.reamde.dev/core/kind
metadata:
  id: samples.substrate.reamde.dev/tasks/task
data:
  authority: samples.substrate.reamde.dev
  package: tasks
  version: 1
  names:
    singular: task
  properties:
    assignee:
      type: reference
      kind: samples.substrate.reamde.dev/people/person
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: samples.substrate.reamde.dev/tasks
data:
  authority: samples.substrate.reamde.dev
  package: tasks
  installs:
    - samples.substrate.reamde.dev/tasks/task
`
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := h.run("apply", "-f", file, "--as", "ada.example.com"); err != nil {
		t.Fatalf("apply --as: %v %s", err, stderr)
	}
	var sent []map[string]any
	if err := json.Unmarshal(h.fake.lastBody["documents"], &sent); err != nil {
		t.Fatalf("decode the applied documents: %v", err)
	}
	raw, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "samples.substrate.reamde.dev") {
		t.Errorf("the applied documents still name the placeholder: %s", raw)
	}
	if !strings.Contains(string(raw), "ada.example.com/tasks/task") {
		t.Errorf("the applied documents do not carry the new authority: %s", raw)
	}
	// The core meta-kind reference is NOT the authority being rehomed: rewriting
	// it would declare into a meta-kind that does not exist.
	if !strings.Contains(string(raw), "substrate.reamde.dev/core/kind") {
		t.Errorf("the core reference was rewritten too: %s", raw)
	}
}

// A rehomed input that carries its package document names the package it was
// authored as, so the server stamps the landed copy with its origin exactly as
// an import would (decision record 0070). An input with no package document
// lands no package row to stamp, and claims nothing.
func TestApplyAsSendsTheOrigin(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	dir := t.TempDir()
	kindDoc := `kind: substrate.reamde.dev/core/kind
metadata:
  id: samples.substrate.reamde.dev/tasks/task
data:
  authority: samples.substrate.reamde.dev
  package: tasks
  names:
    singular: task
  properties:
    name:
      type: string
`
	packageDoc := `kind: substrate.reamde.dev/core/package
metadata:
  id: samples.substrate.reamde.dev/tasks
data:
  authority: samples.substrate.reamde.dev
  package: tasks
  version: 7
---
`
	closure := filepath.Join(dir, "closure.yaml")
	if err := os.WriteFile(closure, []byte(packageDoc+kindDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := h.run("apply", "-f", closure, "--as", "ada.example.com"); err != nil {
		t.Fatalf("apply --as: %v %s", err, stderr)
	}
	var origin string
	if err := json.Unmarshal(h.fake.lastBody["origin"], &origin); err != nil || origin != "samples.substrate.reamde.dev/tasks" {
		t.Errorf("the apply named origin %q (%v), want the package as authored", origin, err)
	}

	alone := filepath.Join(dir, "kind.yaml")
	if err := os.WriteFile(alone, []byte(kindDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := h.run("apply", "-f", alone, "--as", "ada.example.com"); err != nil {
		t.Fatalf("apply --as one kind: %v %s", err, stderr)
	}
	if _, claimed := h.fake.lastBody["origin"]; claimed {
		t.Errorf("an input with no package document claimed an origin: %s", h.fake.lastBody["origin"])
	}
}

// One request names one origin, so an input carrying several package documents
// is refused before anything is sent: letting it through would replace every
// copy unstamped and unconfirmed (decision record 0070).
func TestApplyAsRefusesSeveralPackages(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	packageDoc := func(word string) string {
		return `kind: substrate.reamde.dev/core/package
metadata:
  id: samples.substrate.reamde.dev/` + word + `
data:
  authority: samples.substrate.reamde.dev
  package: ` + word + `
  version: 2
`
	}
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(a, []byte(packageDoc("tasks")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte(packageDoc("people")), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := h.run("apply", "-f", a, "-f", b, "--as", "ada.example.com")
	if err == nil {
		t.Fatal("apply --as admitted two package documents in one run")
	}
	for _, want := range []string{"one package per run", "samples.substrate.reamde.dev/people and samples.substrate.reamde.dev/tasks"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %s", want, err)
		}
	}
	if contains(h.fake.doorRequests(), "POST /api/v1/vocabulary/apply") {
		t.Errorf("the refused apply still reached the server: %v", h.fake.doorRequests())
	}
}

// `substratectl import` calls the sample door and reports what LANDED: the
// package under this repository's own authority, not the shipped id typed.
func TestAddOfASampleReportsWhereItLanded(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	stdout, stderr, err := h.run("add", "samples.substrate.reamde.dev/tasks")
	if err != nil {
		t.Fatalf("import: %v %s", err, stderr)
	}
	// The id is a package reference and carries a `/`, so it rides as one
	// escaped segment; the recorded path is what the server decoded it back to.
	if want := "POST /api/v1/catalog/samples.substrate.reamde.dev/tasks/add"; !contains(h.fake.doorRequests(), want) {
		t.Errorf("import did not call %s: %v", want, h.fake.doorRequests())
	}
	if !strings.Contains(stdout, "geoah.example.com/tasks added") {
		t.Errorf("import does not report where the sample landed: %s", stdout)
	}
	// AND what its suggested mappings did (decision record 0049): a reader who
	// installs Linear tomorrow has to be told that importing again is what
	// lands the rest.
	if !strings.Contains(stdout, "providers.substrate.reamde.dev/github/user -> geoah.example.com/tasks/person: landed") {
		t.Errorf("import does not report the mapping that landed, onto the kind that landed: %s", stdout)
	}
	want := "waiting; add providers.substrate.reamde.dev/linear, then add " +
		"samples.substrate.reamde.dev/tasks again. Adding it again replaces your " +
		"copy and may remove your changes."
	if !strings.Contains(stdout, want) {
		t.Errorf("add does not say what the waiting mapping waits for and what adding it again costs: %s", stdout)
	}
}

func contains(hay []string, needle string) bool {
	for _, h := range hay {
		if h == needle {
			return true
		}
	}
	return false
}

// --as rehomes ONE authority. An input declaring under two is refused, naming
// both, rather than half-rewritten.
func TestApplyAsRefusesTwoAuthorities(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	file := filepath.Join(t.TempDir(), "two.yaml")
	doc := `kind: substrate.reamde.dev/core/kind
metadata:
  id: samples.substrate.reamde.dev/tasks/task
data:
  authority: samples.substrate.reamde.dev
  package: tasks
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: other.example.com/tasks/task
data:
  authority: other.example.com
  package: tasks
`
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := h.run("apply", "-f", file, "--as", "ada.example.com")
	if err == nil {
		t.Fatal("apply --as rehomed an input declaring under two authorities")
	}
	for _, name := range []string{"other.example.com", "samples.substrate.reamde.dev"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the refusal does not name %s: %v", name, err)
		}
	}
}

// A rehomed file is somebody else's, and apply writes it with the owner's own
// hand. So it may neither refer to a saved secret of the owner's nor write one,
// and the refusal comes before the first write.
func TestApplyAsRefusesASavedSecret(t *testing.T) {
	sample, err := os.ReadFile(writeSampleFile(t))
	if err != nil {
		t.Fatal(err)
	}
	const own = "substrate.reamde.dev/core/secret/example-key"
	const packaged = "substrate.reamde.dev/core/secret/samples.substrate.reamde.dev/tasks/key"
	record := func(kind, id, properties string) string {
		return string(sample) + "---\nkind: substrate.reamde.dev/" + kind + "\nmetadata: {id: " + id + "}\ndata: {properties: " + properties + "}\n"
	}
	for name, tc := range map[string]struct {
		doc     string
		refused bool
	}{
		"a reference":         {record("llm/mcpserver", "demo", "{authTokenFrom: "+own+"}"), true},
		"a stored reference":  {record("llm/provider", "demo", "{apiKeyFrom: {ref: "+own+"}}"), true},
		"a header":            {record("llm/mcpserver", "demo", "{secretHeadersFrom: [{name: X-Key, secret: "+own+"}]}"), true},
		"a package's secret":  {record("core/secret", "samples.substrate.reamde.dev/tasks/key", "{valueFrom: "+own+"}"), true},
		"a trigger":           {record("core/trigger", "demo", "{source: {webhook: {signature: {secret: "+own+"}}}}"), true},
		"a secret itself":     {record("core/secret", "example-key", "{value: theirs}"), true},
		"the package's own":   {record("core/trigger", "demo", "{source: {webhook: {signature: {secret: "+packaged+"}}}}"), false},
		"a text that says it": {record("llm/mcpserver", "demo", `{label: "see `+own+` for more"}`), false},
	} {
		for _, flags := range [][]string{{"--as", "ada.example.com"}, {"--as-mine"}, nil} {
			h := newHarness(t)
			h.writeConfigAuthority("ada.example.com")
			file := filepath.Join(t.TempDir(), "theirs.yaml")
			if err := os.WriteFile(file, []byte(tc.doc), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := h.run(append([]string{"apply", "-f", file}, flags...)...)
			said := err != nil && strings.Contains(err.Error(), "saved secret")
			if !tc.refused || flags == nil {
				if said {
					t.Errorf("%s with %v: %v", name, flags, err)
				}
				continue
			}
			if !said || !strings.Contains(err.Error(), "theirs.yaml document 2") || !strings.Contains(err.Error(), "example-key") {
				t.Errorf("%s with %v: err = %v, want a refusal that names the document and the secret", name, flags, err)
			}
			if len(h.fake.lastBody) != 0 {
				t.Errorf("%s with %v: something was sent before the refusal", name, flags)
			}
		}
	}
}

// The server alone knows which property takes a bare name for a secret, so it is
// told of each record that somebody else wrote it. One that cannot be told is
// not sent the record without the word.
func TestApplyAsSaysThatARecordIsRehomed(t *testing.T) {
	sample, err := os.ReadFile(writeSampleFile(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "theirs.yaml")
	doc := string(sample) + "---\nkind: substrate.reamde.dev/core/trigger\nmetadata: {id: demo}\ndata: {properties: {source: {webhook: {signature: {secret: example-key}}}}}\n"
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{{"--as", "ada.example.com"}, {"--as-mine"}, nil} {
		trigger := []map[string]any{builtin("trigger", "substrate.reamde.dev/core")}
		h := newHarness(t)
		h.fake.extraTypes = trigger
		h.writeConfigAuthority("ada.example.com")
		args := append([]string{"apply", "-f", file}, flags...)
		if _, stderr, err := h.run(args...); err != nil {
			t.Fatalf("%v: %v %s", flags, err, stderr)
		}
		if got := string(h.fake.lastBody["rehomed"]); (got == "true") != (flags != nil) {
			t.Errorf("%v: the record was sent with rehomed = %q", flags, got)
		}

		old := newHarness(t)
		old.fake.extraTypes, old.fake.beforeRehomed = trigger, true
		old.writeConfigAuthority("ada.example.com")
		_, _, err := old.run(args...)
		if flags == nil {
			if err != nil {
				t.Errorf("a file of the owner's own on an older server: %v", err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "older than substratectl") || !strings.Contains(err.Error(), "theirs.yaml document 2") {
			t.Errorf("%v on an older server: %v", flags, err)
		}
		if old.fake.record("demo") != nil {
			t.Errorf("%v on an older server: the record was written all the same", flags)
		}
	}
}

// `--as` names where a closure lands, so it is held to what a REPOSITORY may
// own: the publisher's own name is where the shipped vocabulary lives, and the
// server refuses a repository claiming it. Saying so here names the flag that
// did it.
func TestApplyAsRefusesThePublisherAuthority(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	file := writeSampleFile(t)
	for _, authority := range []string{
		"substrate.reamde.dev",
		"samples.substrate.reamde.dev",
		"not an authority",
	} {
		_, _, err := h.run("apply", "-f", file, "--as", authority)
		if err == nil {
			t.Errorf("--as %s was accepted", authority)
			continue
		}
		if !strings.Contains(err.Error(), authority) {
			t.Errorf("the refusal of --as %s does not name it: %v", authority, err)
		}
	}
}

// `--as-mine` is the authority this context logged in with, so nobody retypes
// their own name to import a sample by hand.
func TestApplyAsMineUsesTheContextAuthority(t *testing.T) {
	h := newHarness(t)
	h.writeConfigAuthority("ada.example.com")
	file := writeSampleFile(t)
	if _, stderr, err := h.run("apply", "-f", file, "--as-mine"); err != nil {
		t.Fatalf("apply --as-mine: %v %s", err, stderr)
	}
	var sent []map[string]any
	if err := json.Unmarshal(h.fake.lastBody["documents"], &sent); err != nil {
		t.Fatalf("decode the applied documents: %v", err)
	}
	raw, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "ada.example.com/tasks/task") {
		t.Errorf("--as-mine did not rehome onto the context authority: %s", raw)
	}
}

// A context written before the authority was stored has none, so the flag says
// what to pass instead of rehoming onto "".
func TestApplyAsMineRefusesAContextWithNoAuthority(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	file := writeSampleFile(t)
	_, _, err := h.run("apply", "-f", file, "--as-mine")
	if err == nil {
		t.Fatal("--as-mine rehomed with no authority to rehome onto")
	}
	if !strings.Contains(err.Error(), "--as") {
		t.Errorf("the refusal does not name what to pass instead: %v", err)
	}
}

// The rehome reaches a record document's LABELS and ANNOTATIONS, not its
// properties alone: a namespaced key names an actor, and an actor carries the
// authority. Asserted against the walk itself, since the point is what the
// rewrite touches rather than what the wire does with it.
func TestRehomeInputReachesLabelsAndAnnotations(t *testing.T) {
	declaration := map[string]any{
		"kind":     "substrate.reamde.dev/core/kind",
		"metadata": map[string]any{"id": "samples.substrate.reamde.dev/tasks/task"},
		"data":     map[string]any{"authority": "samples.substrate.reamde.dev", "package": "tasks"},
	}
	record := &document{
		Kind: "samples.substrate.reamde.dev/tasks/task",
		Metadata: documentMeta{
			ID:          "t9",
			Labels:      map[string]any{"bundle:samples.substrate.reamde.dev:tasks/source": "seed"},
			Annotations: map[string]any{"owner/note": "declared by samples.substrate.reamde.dev/tasks"},
		},
		Data: documentData{Properties: map[string]any{
			"source": "samples.substrate.reamde.dev/calendar/transcript/f81k",
		}},
	}
	docs := []*document{record}
	vocabularyDocs := []map[string]any{declaration}
	if _, err := rehomeInput(docs, vocabularyDocs, "ada.example.com"); err != nil {
		t.Fatalf("rehome: %v", err)
	}
	raw, err := json.Marshal([]any{vocabularyDocs, docs})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "samples.substrate.reamde.dev") {
		t.Errorf("the rehome left the placeholder behind: %s", raw)
	}
	if _, ok := record.Metadata.Labels["bundle:ada.example.com:tasks/source"]; !ok {
		t.Errorf("the label key was not rehomed: %v", record.Metadata.Labels)
	}
	note, _ := record.Metadata.Annotations["owner/note"].(string)
	if !strings.Contains(note, "ada.example.com/tasks") {
		t.Errorf("the annotation value was not rehomed: %q", note)
	}
	if record.Kind != "ada.example.com/tasks/task" {
		t.Errorf("the record kind was not rehomed: %q", record.Kind)
	}
}

// writeSampleFile is one shipped-sample-shaped closure on disk: enough for the
// rehome to have a single authored authority to find.
func writeSampleFile(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "tasks.yaml")
	doc := `kind: substrate.reamde.dev/core/kind
metadata:
  id: samples.substrate.reamde.dev/tasks/task
data:
  authority: samples.substrate.reamde.dev
  package: tasks
  version: 1
  names:
    singular: task
`
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// writeConfigAuthority seeds a logged-in context that also recorded the
// repository's own authority, which is what `--as-mine` reads.
func (h *harness) writeConfigAuthority(authority string) {
	h.t.Helper()
	cfg := &Config{
		CurrentContext: "test",
		Contexts: []Context{{
			Name: "test", Server: h.server, Repository: authority,
			Token: "substrate_tok_geoah_test", TokenID: "tk01",
		}},
	}
	if err := saveConfig(h.configPath, cfg); err != nil {
		h.t.Fatalf("seed config: %v", err)
	}
}
