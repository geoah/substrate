package commands

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Every spelling the envelope replaced is refused BY NAME, because the fix is
// a rename and the message is the rename. A document written in the old
// envelope carries several of them at once, so the checks run before the
// envelope's own keys are looked for: being told what `kind` is now beats
// being told the document has no `kind`.
func TestApplyNamesTheReplacementForEveryRenamedKey(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{
			"apiVersion",
			"apiVersion: samples.substrate.reamde.dev/tasks/v1alpha1\nkind: task\nmetadata: {name: t1}\nspec: {}\n",
			"writes `apiVersion`, which is gone",
		},
		{
			"group",
			"group: substrate.reamde.dev/core\nkind: samples.substrate.reamde.dev/tasks/task\nmetadata: {id: t1}\ndata: {}\n",
			"which are one key now: `kind`",
		},
		{
			"type",
			"type: task\nmetadata: {id: t1}\ndata: {}\n",
			"which are one key now: `kind`",
		},
		{
			"spec",
			"kind: samples.substrate.reamde.dev/tasks/task\nmetadata: {id: t1}\nspec: {}\n",
			"writes `spec`, which is `data`",
		},
		{
			"data.edges",
			"kind: samples.substrate.reamde.dev/tasks/task\nmetadata: {id: t1}\ndata:\n  edges:\n    - rel: source\n      to: {id: f81k}\n",
			"writes `data.edges`, which is gone",
		},
		{
			"data.value",
			"kind: substrate.reamde.dev/core/secret\nmetadata: {id: example-key}\ndata:\n  value: s3cret\n",
			"writes `data.value`, which no record has:\na record's own keys are its properties, so write `data.properties.value`",
		},
		{
			"a key beside data.properties",
			"kind: substrate.reamde.dev/core/secret\nmetadata: {id: example-key}\ndata:\n  properties: {}\n  value: s3cret\n",
			"writes `data.value`",
		},
		{
			"metadata.name",
			"kind: samples.substrate.reamde.dev/tasks/task\nmetadata: {name: t1}\ndata: {}\n",
			"writes `metadata.name`, which is `metadata.id`",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.writeConfig()
			h.stdin.WriteString(tc.doc)
			_, _, err := h.run("apply", "-f", "-")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to name %s", err, tc.want)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Fatalf("the refusal repeats a value: %v", err)
			}
			if len(h.fake.requests) > 0 {
				t.Fatalf("nothing may be written, saw %v", h.fake.requests)
			}
		})
	}
}

// The envelope carries ONE kind reference: the split `group:`/`type:` pair is
// the pre-envelope document's shape and is named as such.
func TestApplyKeepsTheAuthorityInTheKind(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	h.stdin.WriteString("group: substrate.reamde.dev/core\ntype: task\nmetadata: {id: t1}\ndata: {}\n")
	_, _, err := h.run("apply", "-f", "-")
	if err == nil || !strings.Contains(err.Error(), "which are one key now: `kind`") {
		t.Fatalf("err = %v, want the one-key error", err)
	}
}

// A top-level `id:` under the envelope is two answers to one question, and the
// one that gets dropped silently is the id someone meant to keep.
func TestApplyRefusesAFlatIDUnderTheEnvelope(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	h.stdin.WriteString("kind: samples.substrate.reamde.dev/tasks/task\nid: t1\nmetadata: {id: t2}\ndata: {}\n")
	_, _, err := h.run("apply", "-f", "-")
	if err == nil || !strings.Contains(err.Error(), "mixes the envelope with the pre-envelope key `id`") {
		t.Fatalf("err = %v", err)
	}
	if len(h.fake.requests) > 0 {
		t.Fatalf("nothing may be written, saw %v", h.fake.requests)
	}
}

// The last segment of `kind` is the kind's NAME (decision 0033), so a word no
// kind in the package carries is refused by name and nothing is written.
func TestApplyRefusesAKindNoPackageDeclares(t *testing.T) {
	h := newHarness(t)
	h.writeConfig()
	h.stdin.WriteString("kind: samples.substrate.reamde.dev/tasks/tasks\nmetadata: {id: t1}\ndata: {}\n")
	_, _, err := h.run("apply", "-f", "-")
	if err == nil || !strings.Contains(err.Error(), `unknown kind "samples.substrate.reamde.dev/tasks/tasks"`) {
		t.Fatalf("err = %v, want the unknown-kind error", err)
	}
	for _, req := range h.fake.requests {
		if strings.HasPrefix(req, "PUT") || strings.HasPrefix(req, "POST") {
			t.Fatalf("nothing may be written, saw %v", h.fake.requests)
		}
	}
}

// yamlBlock is a fenced YAML example of a guide.
var yamlBlock = regexp.MustCompile("(?ms)^[ ]*```ya?ml\n(.*?)^[ ]*```")

// Every document that the repository shows or ships reads as one: apply
// refuses keys it does not know, and an example must not hold one. A plan is
// a record of its time and is left out.
func TestEveryExampleDocumentIsRead(t *testing.T) {
	read := 0
	for _, root := range []string{"docs", "kinds", "samples", "cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join("../../..", root), func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() && e.Name() == "plans" {
				return filepath.SkipDir
			}
			ext := filepath.Ext(path)
			if e.IsDir() || ext != ".yaml" && ext != ".yml" && ext != ".md" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			texts := []string{string(raw)}
			if ext == ".md" {
				texts = nil
				for _, m := range yamlBlock.FindAllStringSubmatch(string(raw), -1) {
					texts = append(texts, m[1])
				}
			}
			for _, text := range texts {
				dec := yaml.NewDecoder(strings.NewReader(text))
				for {
					var node yaml.Node
					if err := dec.Decode(&node); errors.Is(err, io.EOF) {
						break
					} else if err != nil {
						// A guide shortens some of its examples.
						if ext != ".md" {
							t.Errorf("%s: %v", path, err)
						}
						break
					}
					body := unwrapNode(&node)
					if !hasKey(body, "kind") || !hasKey(body, "data") || isSchemaDocument(body) {
						continue
					}
					read++
					if _, err := nodeDocument(body, path); err != nil {
						t.Errorf("%v\n%s", err, text)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("read %d documents", read)
	if read < 20 {
		t.Errorf("found %d documents in the repository, so the search is broken", read)
	}
}
