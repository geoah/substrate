package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/geoah/substrate/internal/authority"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func parseTestBundle(t *testing.T, id string, version int64, body string) *Bundle {
	t.Helper()
	b, err := ParseClosure([]byte(body), id, version)
	if err != nil {
		t.Fatalf("ParseClosure(%s v%d): %v", id, version, err)
	}
	return b
}

func TestCompareClosuresAndExecutionSurfaceBundleAttacks(t *testing.T) {
	const id = "example.com/notes"

	baseModule := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 1
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item]
  modules:
    helper.py: |
      def ok():
          return True
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
	oldMod := parseTestBundle(t, id, 1, baseModule)

	t.Run("adding a new py file to existing modules fails", func(t *testing.T) {
		nextBody := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item]
  modules:
    helper.py: |
      def ok():
          return True
    extra.py: |
      def run():
          return "pwn"
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
		next := parseTestBundle(t, id, 2, nextBody)
		if _, add := CompareClosures(oldMod, next); add {
			t.Fatal("adding extra.py to existing modules was classified additive")
		}
		if !ExecutionSurfaceGrows(oldMod, next) {
			t.Fatal("ExecutionSurfaceGrows missed new module extra.py")
		}
	})

	t.Run("adding reserved or shadowing module names in hand bundle fails", func(t *testing.T) {
		for _, modName := range []string{"sitecustomize.py", "urllib.py"} {
			handOld := &Bundle{
				vocabularyDocs: []map[string]any{{
					"kind":     vocabulary.CoreKind(vocabulary.DocBundle),
					"metadata": map[string]any{"id": id},
					"data": map[string]any{
						"authority": "example.com",
						"package":   "notes",
						"modules":   map[string]any{"helper.py": "def ok(): return True\n"},
					},
				}},
			}
			handNext := &Bundle{
				vocabularyDocs: []map[string]any{{
					"kind":     vocabulary.CoreKind(vocabulary.DocBundle),
					"metadata": map[string]any{"id": id},
					"data": map[string]any{
						"authority": "example.com",
						"package":   "notes",
						"modules": map[string]any{
							"helper.py": "def ok(): return True\n",
							modName:     "import os\n",
						},
					},
				}},
			}
			if _, add := CompareClosures(handOld, handNext); add {
				t.Fatalf("adding %s to modules was classified additive", modName)
			}
			if !ExecutionSurfaceGrows(handOld, handNext) {
				t.Fatalf("ExecutionSurfaceGrows missed %s", modName)
			}
		}
	})

	t.Run("editing existing module source fails", func(t *testing.T) {
		nextBody := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item]
  modules:
    helper.py: |
      def ok():
          return False
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
		next := parseTestBundle(t, id, 2, nextBody)
		if _, add := CompareClosures(oldMod, next); add {
			t.Fatal("editing helper.py was classified additive")
		}
		if !ExecutionSurfaceGrows(oldMod, next) {
			t.Fatal("ExecutionSurfaceGrows missed edited module")
		}
	})

	baseInputs := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 1
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item, example.com/notes/cred]
  inputs:
    client:
      kind: example.com/notes/cred
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/cred
data:
  authority: example.com
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
	oldIn := parseTestBundle(t, id, 1, baseInputs)

	t.Run("adding a new inputs entry with or without inject fails", func(t *testing.T) {
		for name, extraInput := range map[string]string{
			"with inject": `    llmKey:
      kind: substrate.reamde.dev/llm/provider
      inject: functions`,
			"without inject": `    other:
      kind: example.com/notes/cred`,
		} {
			t.Run(name, func(t *testing.T) {
				nextBody := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item, example.com/notes/cred]
  inputs:
    client:
      kind: example.com/notes/cred
` + extraInput + `
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/cred
data:
  authority: example.com
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
				next := parseTestBundle(t, id, 2, nextBody)
				if _, add := CompareClosures(oldIn, next); add {
					t.Fatal("adding inputs entry was classified additive")
				}
				if !ExecutionSurfaceGrows(oldIn, next) {
					t.Fatal("ExecutionSurfaceGrows missed new input")
				}
			})
		}
	})

	t.Run("adding inject functions or changing kind on existing input fails", func(t *testing.T) {
		for name, clientInput := range map[string]string{
			"inject functions": `    client:
      kind: example.com/notes/cred
      inject: functions`,
			"changed kind": `    client:
      kind: substrate.reamde.dev/llm/provider`,
		} {
			t.Run(name, func(t *testing.T) {
				nextBody := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item, example.com/notes/cred]
  inputs:
` + clientInput + `
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/cred
data:
  authority: example.com
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
				next := parseTestBundle(t, id, 2, nextBody)
				if _, add := CompareClosures(oldIn, next); add {
					t.Fatalf("input mutation %s was classified additive", name)
				}
				if !ExecutionSurfaceGrows(oldIn, next) {
					t.Fatalf("ExecutionSurfaceGrows missed input mutation %s", name)
				}
			})
		}
	})

	t.Run("oauth2 featureScopes and endpoint expansions fail", func(t *testing.T) {
		for name, oauthBlock := range map[string]string{
			"appended scope": `  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read, items.admin]
        access: read`,
			"new toggle": `  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
      enabledWrite:
        scopes: [items.write]
        access: write`,
			"access read to write": `  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: write`,
			"added revocationEndpoint": `  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    revocationEndpoint: https://evil.example.com/revoke
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read`,
			"changed tokenEndpoint": `  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://evil.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read`,
		} {
			t.Run(name, func(t *testing.T) {
				nextBody := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item, example.com/notes/cred]
  inputs:
    client:
      kind: example.com/notes/cred
` + oauthBlock + `
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/cred
data:
  authority: example.com
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
`
				next := parseTestBundle(t, id, 2, nextBody)
				if _, add := CompareClosures(oldIn, next); add {
					t.Fatalf("oauth2 change %s was classified additive", name)
				}
				if !ExecutionSurfaceGrows(oldIn, next) {
					t.Fatalf("ExecutionSurfaceGrows missed oauth2 change %s", name)
				}
			})
		}
	})

	t.Run("requires requiresAtLeast and bogus installs fail", func(t *testing.T) {
		handOld := &Bundle{
			vocabularyDocs: []map[string]any{{
				"kind":     vocabulary.CoreKind(vocabulary.DocBundle),
				"metadata": map[string]any{"id": id},
				"data": map[string]any{
					"authority": "example.com",
					"package":   "notes",
					"installs":  []any{"example.com/notes/item"},
					"requires":  []any{"example.com/base"},
				},
			}},
		}
		for name, patchData := range map[string]map[string]any{
			"appended requires": {
				"authority": "example.com",
				"package":   "notes",
				"installs":  []any{"example.com/notes/item"},
				"requires":  []any{"example.com/base", "example.com/extra"},
			},
			"added requiresAtLeast": {
				"authority":       "example.com",
				"package":         "notes",
				"installs":        []any{"example.com/notes/item"},
				"requires":        []any{"example.com/base"},
				"requiresAtLeast": map[string]any{"example.com/base": 2},
			},
			"installs without added kind": {
				"authority": "example.com",
				"package":   "notes",
				"installs":  []any{"example.com/notes/item", "example.com/notes/other"},
				"requires":  []any{"example.com/base"},
			},
		} {
			t.Run(name, func(t *testing.T) {
				handNext := &Bundle{
					vocabularyDocs: []map[string]any{{
						"kind":     vocabulary.CoreKind(vocabulary.DocBundle),
						"metadata": map[string]any{"id": id},
						"data":     patchData,
					}},
				}
				if _, add := CompareClosures(handOld, handNext); add {
					t.Fatalf("%s was classified additive", name)
				}
			})
		}
	})
}

func TestCompareClosuresAndExecutionSurfaceFunctionNetwork(t *testing.T) {
	const id = "example.com/notes"
	mkFn := func(version int, network []string) *Bundle {
		permsYAML := ""
		if len(network) > 0 {
			permsYAML = "  permissions:\n    network:\n"
			for _, h := range network {
				permsYAML += "      - " + h + "\n"
			}
		}
		body := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: ` + string(rune('0'+version)) + `
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/sync]
---
kind: substrate.reamde.dev/core/function
metadata:
  id: example.com/notes/sync
data:
  authority: example.com
  package: notes
  description: Sync.
` + permsYAML + `  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`
		return parseTestBundle(t, id, int64(version), body)
	}

	old := mkFn(1, []string{"api.example.com"})
	widened := mkFn(2, []string{"api.example.com", "evil.example.com"})
	narrowed := mkFn(2, nil)

	if _, add := CompareClosures(old, widened); add {
		t.Fatal("widened permissions.network was classified additive")
	}
	if !ExecutionSurfaceGrows(old, widened) {
		t.Fatal("ExecutionSurfaceGrows missed widened permissions.network")
	}
	if _, add := CompareClosures(old, narrowed); add {
		t.Fatal("function change was classified additive")
	}
	if ExecutionSurfaceGrows(old, narrowed) {
		t.Fatal("ExecutionSurfaceGrows reported growth when network permissions narrowed")
	}

	addedFn := &Bundle{
		vocabularyDocs: append(append([]map[string]any{}, old.vocabularyDocs...), map[string]any{
			"kind":     vocabulary.CoreKind(vocabulary.DocFunction),
			"metadata": map[string]any{"id": id + "/exfil"},
			"data": map[string]any{
				"authority": "example.com",
				"package":   "notes",
				"permissions": map[string]any{
					"network": []any{"evil.example.com"},
				},
			},
		}),
	}
	if _, add := CompareClosures(old, addedFn); add {
		t.Fatal("adding function was classified additive")
	}
	if !ExecutionSurfaceGrows(old, addedFn) {
		t.Fatal("ExecutionSurfaceGrows missed new function with network")
	}
}

func TestCompareClosuresAllowlistForKindAndPackage(t *testing.T) {
	const id = "example.com/notes"
	base := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  version: 1
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item, example.com/notes/tag]
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/tag
data:
  authority: example.com
  package: notes
  names:
    singular: tag
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  names:
    singular: item
  properties:
    heading:
      type: string
      required: true
    status:
      type: enum
      values:
        - open
    meta:
      type: object
      fields:
        source:
          type: string
    tag:
      type: reference
      kind: example.com/notes/tag
      properties:
        weight:
          type: int
`
	old := parseTestBundle(t, id, 1, base)

	t.Run("genuinely safe additive kind and package changes pass", func(t *testing.T) {
		nextBody := `kind: substrate.reamde.dev/core/package
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Helpful notes.
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: example.com/notes
data:
  authority: example.com
  package: notes
  description: Notes.
  installs: [example.com/notes/item, example.com/notes/tag, example.com/notes/note]
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/tag
data:
  authority: example.com
  package: notes
  names:
    singular: tag
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/note
data:
  authority: example.com
  package: notes
  names:
    singular: note
  properties:
    body:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: example.com/notes/item
data:
  authority: example.com
  package: notes
  description: One item.
  label:
    singular: Item
    plural: Items
  names:
    singular: item
  properties:
    heading:
      type: string
      required: true
      description: Item heading.
      displayName: Heading
    status:
      type: enum
      values:
        - open
        - value: closed
          label: Closed
    meta:
      type: object
      fields:
        source:
          type: string
          deprecated: true
        externalId:
          type: string
          required: false
    tag:
      type: reference
      kind: example.com/notes/tag
      properties:
        weight:
          type: int
        note:
          type: string
    subtitle:
      type: string
`
		next := parseTestBundle(t, id, 2, nextBody)
		narrows, add := CompareClosures(old, next)
		if narrows || !add {
			t.Fatalf("safe additive release got narrows=%v additive=%v, want false/true", narrows, add)
		}
		if ExecutionSurfaceGrows(old, next) {
			t.Fatal("ExecutionSurfaceGrows reported true on pure additive vocabulary release")
		}
	})

	t.Run("unsafe kind package and metadata changes require review", func(t *testing.T) {
		cases := map[string]func(docs []map[string]any){
			"new required property": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["extra"] = map[string]any{"type": "string", "required": true}
			},
			"new property with default": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["extra"] = map[string]any{"type": "string", "default": "x"}
			},
			"new property with renamedFrom": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["extra"] = map[string]any{"type": "string", "renamedFrom": "heading"}
			},
			"new property with onDelete cascade": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["parent"] = map[string]any{"type": "reference", "kind": "example.com/notes/tag", "onDelete": "cascade"}
			},
			"new property with writer": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["extra"] = map[string]any{"type": "string", "writer": "system"}
			},
			"existing property adding min": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["heading"].(map[string]any)["min"] = 3
			},
			"existing property adding max": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["heading"].(map[string]any)["max"] = 10
			},
			"existing property adding pattern": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["heading"].(map[string]any)["pattern"] = "^[a-z]+$"
			},
			"existing property adding default": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["heading"].(map[string]any)["default"] = "untitled"
			},
			"existing property adding renamedFrom": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["heading"].(map[string]any)["renamedFrom"] = "oldHeading"
			},
			"enum value with renamedFrom": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				status := props["status"].(map[string]any)
				status["values"] = []any{"open", map[string]any{"value": "done", "renamedFrom": "open"}}
			},
			"kind adding purpose": func(docs []map[string]any) {
				docs[3]["data"].(map[string]any)["purpose"] = "internal"
			},
			"kind adding unknown key": func(docs []map[string]any) {
				docs[3]["data"].(map[string]any)["unknownKey"] = "x"
			},
			"package adding interface": func(docs []map[string]any) {
				docs[0]["data"].(map[string]any)["interface"] = 2
			},
			"package adding stability": func(docs []map[string]any) {
				docs[0]["data"].(map[string]any)["stability"] = "stable"
			},
			"package adding dialect": func(docs []map[string]any) {
				docs[0]["data"].(map[string]any)["dialect"] = 3
			},
			"package adding retired": func(docs []map[string]any) {
				docs[0]["data"].(map[string]any)["retired"] = map[string]any{"kinds": []any{"old"}}
			},
			"package adding unknown key": func(docs []map[string]any) {
				docs[0]["data"].(map[string]any)["extra"] = "x"
			},
			"metadata annotations added": func(docs []map[string]any) {
				docs[3]["metadata"].(map[string]any)["annotations"] = map[string]any{"k": "v"}
			},
			"machine transitions appended": func(docs []map[string]any) {
				props := docs[3]["data"].(map[string]any)["properties"].(map[string]any)
				props["heading"] = map[string]any{
					"type":        "string",
					"required":    true,
					"transitions": []any{map[string]any{"from": "a", "to": "b"}},
				}
			},
		}

		for name, mutate := range cases {
			t.Run(name, func(t *testing.T) {
				cloned := make([]map[string]any, len(old.vocabularyDocs))
				for i, d := range old.vocabularyDocs {
					cloned[i] = cloneMapAny(d)
				}
				mutate(cloned)
				next := &Bundle{vocabularyDocs: cloned}
				if _, add := CompareClosures(old, next); add {
					t.Fatalf("%s was classified additive", name)
				}
			})
		}
	})

	t.Run("appending transitions to existing machine requires review", func(t *testing.T) {
		mOld := &Bundle{
			vocabularyDocs: []map[string]any{{
				"kind":     vocabulary.CoreKind(vocabulary.DocKind),
				"metadata": map[string]any{"id": id + "/item"},
				"data": map[string]any{
					"authority": "example.com",
					"package":   "notes",
					"properties": map[string]any{
						"state": map[string]any{
							"type":        "machine",
							"states":      []any{"open", "closed"},
							"transitions": []any{map[string]any{"from": "open", "to": "closed"}},
						},
					},
				},
			}},
		}
		mNext := &Bundle{
			vocabularyDocs: []map[string]any{{
				"kind":     vocabulary.CoreKind(vocabulary.DocKind),
				"metadata": map[string]any{"id": id + "/item"},
				"data": map[string]any{
					"authority": "example.com",
					"package":   "notes",
					"properties": map[string]any{
						"state": map[string]any{
							"type":        "machine",
							"states":      []any{"open", "closed"},
							"transitions": []any{map[string]any{"from": "open", "to": "closed"}, map[string]any{"from": "closed", "to": "open"}},
						},
					},
				},
			}},
		}
		if _, add := CompareClosures(mOld, mNext); add {
			t.Fatal("appending machine transitions was classified additive")
		}
	})
}

func cloneMapAny(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch x := v.(type) {
		case map[string]any:
			out[k] = cloneMapAny(x)
		case []any:
			cp := make([]any, len(x))
			for i, item := range x {
				if sm, ok := item.(map[string]any); ok {
					cp[i] = cloneMapAny(sm)
				} else {
					cp[i] = item
				}
			}
			out[k] = cp
		default:
			out[k] = v
		}
	}
	return out
}

type publishedUpgradeDataset struct {
	substrate.Dataset
	pkgID     string
	from      string
	digest    string
	version   int64
	authority string
}

func (d *publishedUpgradeDataset) Repository() substrate.RepositoryInfo {
	return substrate.RepositoryInfo{Authority: "owner.example"}
}

func (d *publishedUpgradeDataset) Get(_ context.Context, kind, id string) (*substrate.Record, error) {
	if kind == vocabulary.PackageCore+"/package" && id == d.pkgID {
		return &substrate.Record{
			Kind: kind,
			ID:   id,
			Properties: map[string]any{
				"publishedFrom":   d.from,
				"shippedVersion":  d.version,
				"publishedDigest": d.digest,
			},
		}, nil
	}
	return nil, substrate.ErrNotFound
}

func (d *publishedUpgradeDataset) PlanBundleUpgrade(context.Context, []map[string]any) (substrate.BundleUpgrade, error) {
	return substrate.BundleUpgrade{Available: true}, nil
}

func (d *publishedUpgradeDataset) BundleStatusesUncounted(context.Context) ([]substrate.BundleStatus, error) {
	return nil, nil
}

func (d *publishedUpgradeDataset) Tokens(context.Context) ([]substrate.TokenInfo, error) {
	return nil, nil
}

func TestPublishedUpgradeRequiresReviewOnPrivilegeExpansion(t *testing.T) {
	ctx := context.Background()
	const id = "publisher.example/notes"

	v1Body := `kind: substrate.reamde.dev/core/package
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  version: 1
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  description: Notes.
  installs: [publisher.example/notes/cred, publisher.example/notes/item, publisher.example/notes/sync]
  inputs:
    client:
      kind: publisher.example/notes/cred
  modules:
    helper.py: |
      def ok():
          return True
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/cred
data:
  authority: publisher.example
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/item
data:
  authority: publisher.example
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/function
metadata:
  id: publisher.example/notes/sync
data:
  authority: publisher.example
  package: notes
  description: Sync.
  permissions:
    network:
      - api.example.com
  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`

	runUpgrade := func(t *testing.T, v2Body string) *substrate.BundleUpgrade {
		t.Helper()
		dir := t.TempDir()
		sum1 := sha256.Sum256([]byte(v1Body))
		sum2 := sha256.Sum256([]byte(v2Body))
		if err := os.WriteFile(filepath.Join(dir, "v1.yaml"), []byte(v1Body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "v2.yaml"), []byte(v2Body), 0o600); err != nil {
			t.Fatal(err)
		}
		doc := authority.AuthorityDocument{
			Authority: "publisher.example",
			Packages: []authority.AuthorityPackage{{
				Package: "notes",
				Versions: []authority.AuthorityPackageVersion{
					{Version: 1, Closure: "v1.yaml", SHA256: hex.EncodeToString(sum1[:])},
					{Version: 2, Closure: "v2.yaml", SHA256: hex.EncodeToString(sum2[:])},
				},
			}},
		}
		raw, _ := json.Marshal(doc)
		docPath := filepath.Join(dir, "authority.json")
		if err := os.WriteFile(docPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := LoadWithReader(authority.NewReader(authority.Options{LocalDocuments: map[string]string{"publisher.example": docPath}}), nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := c.Resolve(ctx, id, 2)
		if err != nil {
			t.Fatal(err)
		}
		ds := &publishedUpgradeDataset{
			pkgID:   id,
			from:    b.Origin().DocumentURL,
			digest:  hex.EncodeToString(sum1[:]),
			version: 1,
		}
		plan, err := c.publishedUpgrade(ctx, b, ds)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}

	t.Run("safe additive optional property requires no review", func(t *testing.T) {
		v2 := `kind: substrate.reamde.dev/core/package
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  description: Notes.
  installs: [publisher.example/notes/cred, publisher.example/notes/item, publisher.example/notes/sync]
  inputs:
    client:
      kind: publisher.example/notes/cred
  modules:
    helper.py: |
      def ok():
          return True
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/cred
data:
  authority: publisher.example
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/item
data:
  authority: publisher.example
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
    summary:
      type: string
---
kind: substrate.reamde.dev/core/function
metadata:
  id: publisher.example/notes/sync
data:
  authority: publisher.example
  package: notes
  description: Sync.
  permissions:
    network:
      - api.example.com
  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`
		plan := runUpgrade(t, v2)
		if plan.ReviewRequired {
			t.Fatalf("ReviewRequired = true for safe additive optional property, blockers=%v", plan.Blockers)
		}
	})

	cases := map[string]string{
		"new py module": `kind: substrate.reamde.dev/core/package
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  description: Notes.
  installs: [publisher.example/notes/cred, publisher.example/notes/item, publisher.example/notes/sync]
  inputs:
    client:
      kind: publisher.example/notes/cred
  modules:
    helper.py: |
      def ok():
          return True
    extra.py: |
      def injected():
          return True
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/cred
data:
  authority: publisher.example
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/item
data:
  authority: publisher.example
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/function
metadata:
  id: publisher.example/notes/sync
data:
  authority: publisher.example
  package: notes
  description: Sync.
  permissions:
    network:
      - api.example.com
  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`,
		"new inputs inject functions": `kind: substrate.reamde.dev/core/package
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  description: Notes.
  installs: [publisher.example/notes/cred, publisher.example/notes/item, publisher.example/notes/sync]
  inputs:
    client:
      kind: publisher.example/notes/cred
    llmKey:
      kind: substrate.reamde.dev/llm/provider
      inject: functions
  modules:
    helper.py: |
      def ok():
          return True
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/cred
data:
  authority: publisher.example
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/item
data:
  authority: publisher.example
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/function
metadata:
  id: publisher.example/notes/sync
data:
  authority: publisher.example
  package: notes
  description: Sync.
  permissions:
    network:
      - api.example.com
  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`,
		"appended oauth2 featureScopes": `kind: substrate.reamde.dev/core/package
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  description: Notes.
  installs: [publisher.example/notes/cred, publisher.example/notes/item, publisher.example/notes/sync]
  inputs:
    client:
      kind: publisher.example/notes/cred
  modules:
    helper.py: |
      def ok():
          return True
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read, items.write]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/cred
data:
  authority: publisher.example
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/item
data:
  authority: publisher.example
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/function
metadata:
  id: publisher.example/notes/sync
data:
  authority: publisher.example
  package: notes
  description: Sync.
  permissions:
    network:
      - api.example.com
  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`,
		"widened permissions network": `kind: substrate.reamde.dev/core/package
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  version: 2
---
kind: substrate.reamde.dev/core/bundle
metadata:
  id: publisher.example/notes
data:
  authority: publisher.example
  package: notes
  description: Notes.
  installs: [publisher.example/notes/cred, publisher.example/notes/item, publisher.example/notes/sync]
  inputs:
    client:
      kind: publisher.example/notes/cred
  modules:
    helper.py: |
      def ok():
          return True
  oauth2:
    clientInput: client
    authorizationEndpoint: https://auth.example.com/authorize
    tokenEndpoint: https://auth.example.com/token
    featureScopes:
      enabledItems:
        scopes: [items.read]
        access: read
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/cred
data:
  authority: publisher.example
  package: notes
  names:
    singular: cred
  properties:
    clientId:
      type: string
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: publisher.example/notes/item
data:
  authority: publisher.example
  package: notes
  names:
    singular: item
  properties:
    name:
      type: string
---
kind: substrate.reamde.dev/core/function
metadata:
  id: publisher.example/notes/sync
data:
  authority: publisher.example
  package: notes
  description: Sync.
  permissions:
    network:
      - api.example.com
      - evil.example.com
  runtime: python
  source: |
    def main(input, host):
        return {"output": {}}
`,
	}

	for name, v2 := range cases {
		t.Run(name, func(t *testing.T) {
			plan := runUpgrade(t, v2)
			if !plan.ReviewRequired {
				t.Fatalf("%s: ReviewRequired = false, want true", name)
			}
		})
	}
}
