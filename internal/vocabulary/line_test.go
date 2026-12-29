package vocabulary_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
	"github.com/geoah/substrate/samples"
)

// lineCases is the shared cases file: what each rule of a tool line gives, for
// this package, the engine and the clients. It lives in the chat package, so
// that it travels in the tarball other clients install.
type lineCases struct {
	Icons      []string `json:"icons"`
	PlainNames []string `json:"plainNames"`
	Limits     struct {
		Value, Line, Form, Number, ArgumentsBytes int
	} `json:"limits"`
	Render []struct {
		Name, Tool, Title, Callable, Arguments string
		Line                                   map[string]any
		Input                                  map[string]any
		Want                                   substrate.ToolLine
	} `json:"render"`
	Plain []struct {
		Name, Tool, Title, Callable, Arguments, Want string
		Input                                        map[string]any
	} `json:"plain"`
	Address []struct{ Name, Text, Want string } `json:"address"`
	Kinds   []struct{ Name, Singular, Plural string }
}

// lineInput is the input schema of a case, nil where the case has none.
func lineInput(properties map[string]any) map[string]any {
	if properties == nil {
		return nil
	}
	return map[string]any{"properties": properties}
}

func readLineCases(t *testing.T) lineCases {
	t.Helper()
	raw, err := os.ReadFile("../../apps/kit/web/chat/cases/tool-lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases lineCases
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Render) == 0 || len(cases.Plain) == 0 {
		t.Fatal("the cases file has no render or no plain cases")
	}
	return cases
}

func TestLineLimitsMatchTheCases(t *testing.T) {
	cases := readLineCases(t)
	if !slices.Equal(cases.Icons, vocabulary.LineIcons) {
		t.Errorf("icons %v, the code's are %v", cases.Icons, vocabulary.LineIcons)
	}
	if !slices.Equal(cases.PlainNames, vocabulary.LinePlainNames) {
		t.Errorf("plainNames %v, the code's are %v", cases.PlainNames, vocabulary.LinePlainNames)
	}
	got := [5]int{cases.Limits.Value, cases.Limits.Line, cases.Limits.Form, cases.Limits.Number, cases.Limits.ArgumentsBytes}
	want := [5]int{vocabulary.LineValueMax, vocabulary.LineMax, vocabulary.LineFormMax, vocabulary.LineNumberMax, vocabulary.LineArgumentsMax}
	if got != want {
		t.Errorf("limits %v, the code's are %v", got, want)
	}
}

func TestLineCasesRender(t *testing.T) {
	for _, c := range readLineCases(t).Render {
		t.Run(c.Name, func(t *testing.T) {
			line, err := vocabulary.ParseLine(c.Line)
			if err != nil {
				t.Fatal(err)
			}
			got := line.Render(vocabulary.LineCall{
				Name: c.Tool, Title: c.Title, Callable: c.Callable, Arguments: c.Arguments,
				Input: lineInput(c.Input),
			})
			if got != c.Want {
				t.Fatalf("got  %+v\nwant %+v", got, c.Want)
			}
		})
	}
}

func TestLineCasesPlain(t *testing.T) {
	for _, c := range readLineCases(t).Plain {
		t.Run(c.Name, func(t *testing.T) {
			got := vocabulary.PlainLine(vocabulary.LineCall{
				Name: c.Tool, Title: c.Title, Callable: c.Callable, Arguments: c.Arguments,
				Input: lineInput(c.Input),
			})
			if want := (substrate.ToolLine{Icon: "tool", Action: c.Want, Doing: c.Want, Done: c.Want}); got != want {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestLineCasesAddress(t *testing.T) {
	cases := readLineCases(t).Address
	if len(cases) == 0 {
		t.Fatal("the cases file has no address cases")
	}
	for _, c := range cases {
		if got := vocabulary.LineText(c.Text); got != c.Want {
			t.Errorf("%s: %q shows as %q, want %q", c.Name, c.Text, got, c.Want)
		}
	}
}

func TestLineCasesKinds(t *testing.T) {
	cases := readLineCases(t).Kinds
	if len(cases) == 0 {
		t.Fatal("the cases file has no kinds cases")
	}
	for _, c := range cases {
		if one, many := vocabulary.KindWords(c.Name); one != c.Singular || many != c.Plural {
			t.Errorf("%s reads %q and %q, want %q and %q", c.Name, one, many, c.Singular, c.Plural)
		}
	}
}

// A schema that is cleaned for a model loses `writeOnly`, so discovery keeps
// the names of the secret arguments from the one the server sent.
func TestLineSecretsAreReadFromTheSchemaAsSent(t *testing.T) {
	var sent map[string]any
	if err := json.Unmarshal([]byte(`{
		"properties": {
			"url": {"type": "string", "writeOnly": true},
			"pin": {"anyOf": [{"type": "string", "format": "password"}, {"type": "null"}]},
			"name": {"type": "string"},
			"size": {"anyOf": [{"type": "integer"}, {"type": "null"}]}
		},
		"allOf": [{"properties": {"title": {"format": "password"}}}]
	}`), &sent); err != nil {
		t.Fatal(err)
	}
	if got, want := vocabulary.LineSecrets(sent), []string{"pin", "title", "url"}; !slices.Equal(got, want) {
		t.Fatalf("secrets %v, want %v", got, want)
	}
	if got := vocabulary.LineSecrets(nil); got == nil || len(got) != 0 {
		t.Fatalf("secrets of no schema %#v, want an empty list that says so", got)
	}
}

// lineFn is a function whose `line` is the given YAML, over arguments of
// every type a declaration has.
func lineFn(line string) string {
	return `  description: finds pages
  runtime: python
  source: "def main(input, host): return {}"
  arguments:
    - {name: query, type: string, required: true}
    - {name: limit, type: int}
    - {name: ratio, type: float}
    - {name: sort, type: enum, values: [new, old]}
    - {name: strict, type: bool, required: true}
    - {name: filter, type: json, required: true}
    - {name: tags, type: string, repeated: true, required: true}
` + line
}

const goodLine = `  line:
    icon: web
    action: Search the web for “{query}”[, {limit} at most][, {ratio}][ by {sort}]
    doing: Searching the web for “{query}”
    done: Searched the web for “{query}”
`

func TestFunctionDeclaresALine(t *testing.T) {
	r, err := loadFnAuthority(t, lineFn(goodLine))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	fn, err := r.ResolveFunction("fn.example.com/fn/mirror")
	if err != nil {
		t.Fatal(err)
	}
	if fn.Line == nil || fn.Line.Icon != "web" || fn.Line.Doing != "Searching the web for “{query}”" {
		t.Fatalf("line %+v", fn.Line)
	}
	if g, _ := r.PackageByName("fn.example.com/fn"); g.NeedsDialect != 10 {
		t.Fatalf("the package needs dialect %d, want 10", g.NeedsDialect)
	}

	r, err = loadFnAuthority(t, lineFn(""))
	if err != nil {
		t.Fatalf("load without a line: %v", err)
	}
	if fn, _ = r.ResolveFunction("fn.example.com/fn/mirror"); fn.Line != nil {
		t.Fatalf("line %+v, want none", fn.Line)
	}
}

func TestAPackageThatStatesAnOlderDialectMayNotDeclareALine(t *testing.T) {
	body := strings.Replace(fnAuthority(lineFn(goodLine)), "  version: 1\n", "  version: 1\n  dialect: 9\n", 1)
	_, err := vocabulary.LoadFS(fstest.MapFS{"a.yaml": &fstest.MapFile{Data: []byte(body)}})
	wantContains(t, err, "the package states dialect 9")
	wantContains(t, err, "which dialect 10 introduced")
}

func TestFunctionLineIsCheckedAtApply(t *testing.T) {
	// form is a line whose three forms are one text, which each refusal is
	// about.
	form := func(text string) string {
		quoted, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("  line: {action: %s, doing: %s, done: %s}\n", quoted, quoted, quoted)
	}
	for _, tc := range []struct{ name, line, want string }{
		{"no map", "  line: Search the web\n", "a map of icon, action, doing and done"},
		{"an unknown key", "  line: {action: Search, doing: Searching, done: Searched, failed: Failed}\n", `unknown key "failed"`},
		{"a missing form", "  line: {action: Search, doing: Searching}\n", "done: required"},
		{"an empty form", form(""), "action: 0 characters"},
		{"a form over the bound", form(strings.Repeat("a", 101)), "action: 101 characters"},
		{"two lines", form("Search\nthe web"), "one line of plain text"},
		{"a control character", form("Search\u0007 the web"), "one line of plain text"},
		{"a character that turns the text", form("Search \u202ethe web"), "one line of plain text"},
		{"a space at the end", form("Search the web "), "no space at the start or the end"},
		{"an unknown icon", "  line: {icon: globe, action: Search, doing: Searching, done: Searched}\n", "icon: globe is not one of web, records"},
		{"no such argument", form("Search {nope}"), "{nope} is not a declared argument"},
		{"true or false", form("Search {strict}"), "{strict} is not text or a number"},
		{"any value", form("Search {filter}"), "{filter} is not text or a number"},
		{"a list", form("Search {tags}"), "{tags} is not text or a number"},
		{"an optional argument outside brackets", form("Search {limit}"), "{limit} is optional, so its phrase goes in [brackets]"},
		{"optional alternatives outside brackets", form("Search {limit|sort}"), "{limit|sort} is optional"},
		{"nested brackets", form("Search[ for {query}[ by {sort}]]"), "does not hold another"},
		{"a bracket without a placeholder", form("Search[ the web]"), "places an argument"},
		{"an open bracket", form("Search[ for {query}"), "a [ without its ]"},
		{"a closing bracket", form("Search] for {query}"), "a ] without its ["},
		{"an open brace", form("Search {query"), "a { without its }"},
		{"a closing brace", form("Search query}"), "a } without its {"},
		{"a name that is no argument", form("Search {input.query}"), "a placeholder names an argument"},
		{"nothing but a placeholder", form("{query}"), "say what the tool does"},
		{"nothing but an optional phrase", form("“{query}”[ by {sort}]"), "say what the tool does"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadFnAuthority(t, lineFn(tc.line))
			wantContains(t, err, "function fn.example.com/fn/mirror: data.line")
			wantContains(t, err, tc.want)
		})
	}
	// One required alternative is enough: the phrase then never has a hole.
	if _, err := loadFnAuthority(t, lineFn(form("Search {sort|query}"))); err != nil {
		t.Errorf("an optional argument beside a required one: %v", err)
	}
}

// A line's icon is checked twice: by the loader's list, and by the kind's enum
// on the stored row.
func TestTheDeclarationKindsListTheLineIcons(t *testing.T) {
	r, err := vocabulary.LoadFS(kinds.Seed())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{vocabulary.DocFunction, vocabulary.DocAgent} {
		kind, err := r.Resolve(vocabulary.CoreKind(name))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range kind.Props["line"].Fields["icon"].Values {
			got = append(got, v.Value)
		}
		if !slices.Equal(got, vocabulary.LineIcons) {
			t.Errorf("the %s kind admits %v, the loader %v", name, got, vocabulary.LineIcons)
		}
	}
}

// Whatever a model writes, a line is one short line of plain text.
func FuzzLineHoldsItsBounds(f *testing.F) {
	line, err := vocabulary.ParseLine(map[string]any{
		"icon": "files", "action": "Copy `{from}`[ to `{to|name}`]", "doing": "Copying `{from}`", "done": "Copied `{from}`",
	})
	if err != nil {
		f.Fatal(err)
	}
	for _, v := range []string{
		"", "short", strings.Repeat("x", 500), strings.Repeat("a word ", 50), "one\r\ntwo\u2028three\u0085four",
		"\u202e\u2066\u200b\x00\x1b[31mred", "https://" + strings.Repeat("a", 300) + "/path", "see https://ada:pw@www.example.com:8443/x?y",
		strings.Repeat("\u00e9\u4e16", 80), "\xff\xfe", "\u00a0\u3000",
	} {
		f.Add(v, "copyFile", v)
		f.Add("a", v, "")
	}
	f.Fuzz(func(t *testing.T, value, tool, title string) {
		args, err := json.Marshal(map[string]any{"from": value, "to": map[string]any{"deep": value}, "name": value, "query": value})
		if err != nil {
			t.Skip()
		}
		for _, raw := range []string{string(args), value, `{"from": 12345678901234567890123}`} {
			call := vocabulary.LineCall{Name: tool, Title: title, Arguments: raw}
			for _, got := range []substrate.ToolLine{line.Render(call), vocabulary.PlainLine(call)} {
				for _, form := range []string{got.Action, got.Doing, got.Done} {
					n := utf8.RuneCountInString(form)
					if n < 1 || n > vocabulary.LineMax {
						t.Errorf("%d characters: %q", n, form)
					}
					if strings.ContainsFunc(form, func(r rune) bool {
						return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
					}) {
						t.Errorf("a control character or a line break: %q", form)
					}
				}
			}
		}
	})
}

// Every tool an agent is shipped with, or that a package offers to agents,
// says how a call of it reads.
func TestEveryShippedToolOfAnAgentDeclaresALine(t *testing.T) {
	worded, tools := map[string]bool{}, map[string]string{}
	for _, tree := range []fs.FS{kinds.All(), samples.Samples()} {
		err := fs.WalkDir(tree, ".", func(file string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || path.Ext(file) != ".yaml" {
				return err
			}
			raw, err := fs.ReadFile(tree, file)
			if err != nil {
				return err
			}
			docs, err := vocabulary.ParseStream(raw)
			if err != nil {
				return nil // a bundle's delivery wiring, not a declaration
			}
			for _, doc := range docs {
				switch doc.Kind {
				case vocabulary.DocFunction:
					worded[doc.ID] = doc.Data["line"] != nil
					offer, _ := doc.Data["offer"].(map[string]any)
					if doc.Data["runtime"] == "host" || offer["agents"] == true {
						tools[doc.ID] = file
					}
				case vocabulary.DocAgent:
					list, _ := doc.Data["tools"].([]any)
					for _, item := range list {
						if tool, _ := item.(map[string]any); tool["function"] != nil {
							tools[fmt.Sprint(tool["function"])] = file
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(tools) < 36 {
		t.Fatalf("found only %d tools of the shipped agents", len(tools))
	}
	for id, file := range tools {
		if !worded[id] {
			t.Errorf("%s: %s declares no line", file, id)
		}
	}
}
